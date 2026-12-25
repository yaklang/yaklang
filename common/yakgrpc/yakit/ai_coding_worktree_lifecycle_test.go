package yakit

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func managedCodingTestTree(t *testing.T) (*gorm.DB, *schema.AICodingWorktree) {
	t.Helper()
	t.Setenv("YAKIT_HOME", t.TempDir())
	db, root := codingTestDB(t), codingTestRepo(t)
	workspace, err := newCodingTestWorkspace(db, "project", root)
	require.NoError(t, err)
	params := &ypb.AIStartParams{AgentMode: ypb.AgentModeCoding, WorkSpaceId: int64(workspace.ID), CodingCreateWorktree: true}
	require.NoError(t, ResolveCodingSessionBinding(context.Background(), db, db, "owner", params))
	tree, err := GetAICodingWorktree(db, fmt.Sprint(workspace.ID), params.CodingWorktreeID, "")
	require.NoError(t, err)
	return db, tree
}

func TestCodingWorktreeDefaultMatchesBranchPicker(t *testing.T) {
	for _, selected := range []string{"upstream", "remote-head", "explicit-head", "local-only"} {
		t.Run(selected, func(t *testing.T) {
			t.Setenv("YAKIT_HOME", t.TempDir())
			ctx, db, root := context.Background(), codingTestDB(t), codingTestRepo(t)
			base := codingTestGit(t, root, "rev-parse", "HEAD")
			if selected != "local-only" {
				codingTestGit(t, root, "remote", "add", "origin", "https://example.invalid/repo.git")
				codingTestGit(t, root, "update-ref", "refs/remotes/origin/main", base)
				codingTestGit(t, root, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
			}
			codingTestGit(t, root, "checkout", "-b", "temporary")
			codingTestGit(t, root, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-m", "local-only")
			localHead := codingTestGit(t, root, "rev-parse", "HEAD")
			ref := "refs/remotes/origin/main"
			if selected == "upstream" {
				ref = "refs/remotes/origin/release"
				codingTestGit(t, root, "update-ref", ref, base)
				codingTestGit(t, root, "branch", "--set-upstream-to=origin/release")
			}
			workspace, err := newCodingTestWorkspace(db, "project", root)
			require.NoError(t, err)
			params := &ypb.AIStartParams{AgentMode: ypb.AgentModeCoding, WorkSpaceId: int64(workspace.ID), CodingCreateWorktree: true}
			if selected == "explicit-head" {
				params.CodingWorktreeBaseRef = "HEAD"
			}
			if selected == "explicit-head" || selected == "local-only" {
				ref, base = "HEAD", localHead
			}
			require.NoError(t, ResolveCodingSessionBinding(ctx, db, db, "owner", params))
			tree, err := GetAICodingWorktree(db, fmt.Sprint(workspace.ID), params.CodingWorktreeID, "")
			require.NoError(t, err)
			require.Equal(t, ref, tree.BaseRef)
			require.Equal(t, base, tree.BaseCommit)
			require.Equal(t, base, codingTestGit(t, tree.Path, "rev-parse", "HEAD"))
			require.Equal(t, localHead, codingTestGit(t, root, "rev-parse", "HEAD"))
		})
	}
}

func TestCodingWorktreeRecoversInterruptedCreation(t *testing.T) {
	for _, state := range []string{"empty-directory", "partial-directory", "missing-checkout", "missing-backlink", "missing-administration", "no-checkout", "complete"} {
		t.Run(state, func(t *testing.T) {
			db, tree := managedCodingTestTree(t)
			require.NoError(t, db.Model(tree).Update("state", "creating").Error)
			switch state {
			case "empty-directory", "partial-directory", "no-checkout":
				codingTestGit(t, tree.RepositoryRoot, "worktree", "remove", tree.Path)
				if state == "no-checkout" {
					codingTestGit(t, tree.RepositoryRoot, "worktree", "add", "--detach", "--no-checkout", tree.Path, tree.BaseCommit)
				} else {
					require.NoError(t, os.MkdirAll(tree.Path, 0700))
					if state == "partial-directory" {
						require.NoError(t, os.WriteFile(filepath.Join(tree.Path, "partial"), []byte("interrupted"), 0600))
					}
				}
			case "missing-checkout":
				require.NoError(t, os.RemoveAll(tree.Path))
			case "missing-backlink":
				require.NoError(t, os.Remove(filepath.Join(tree.Path, ".git")))
			case "missing-administration":
				admin := codingTestGit(t, tree.Path, "rev-parse", "--path-format=absolute", "--git-dir")
				require.NoError(t, os.RemoveAll(admin))
			case "complete":
				require.NoError(t, os.WriteFile(filepath.Join(tree.Path, "app", "source.txt"), []byte("preserve changes"), 0600))
			}
			codingTestGit(t, tree.RepositoryRoot, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-m", "moved HEAD")
			retry := &ypb.AIStartParams{}
			require.NoError(t, ResolveCodingSessionBinding(context.Background(), db, db, "owner", retry))
			require.Equal(t, tree.WorktreeID, retry.CodingWorktreeID)
			require.Equal(t, tree.BaseCommit, codingTestGit(t, tree.Path, "rev-parse", "HEAD"))
			content, err := os.ReadFile(filepath.Join(tree.Path, "app", "source.txt"))
			require.NoError(t, err)
			if state == "complete" {
				require.Equal(t, "preserve changes", string(content))
			} else {
				require.Equal(t, "first", string(content))
			}
			updated, err := GetAICodingWorktree(db, tree.WorkspaceID, tree.WorktreeID, "")
			require.NoError(t, err)
			require.Equal(t, "ready", updated.State)
			require.Empty(t, updated.LastError)
		})
	}
}

func dirtyCodingTestTree(t *testing.T, tree *schema.AICodingWorktree) func() {
	t.Helper()
	files := map[string]string{"app/source.txt": "edited tracked file", "uncommitted.txt": "untracked work"}
	for path, content := range files {
		require.NoError(t, os.WriteFile(filepath.Join(tree.Path, path), []byte(content), 0600))
	}
	return func() {
		t.Helper()
		for path, content := range files {
			got, err := os.ReadFile(filepath.Join(tree.Path, path))
			require.NoError(t, err)
			require.Equal(t, content, string(got))
		}
		require.Contains(t, codingTestGit(t, tree.RepositoryRoot, "worktree", "list", "--porcelain"), tree.Path)
	}
}

func TestCodingWorktreeCleanupPreservesSharedCheckout(t *testing.T) {
	db, tree := managedCodingTestTree(t)
	ctx := context.Background()
	id, err := strconv.ParseInt(tree.WorkspaceID, 10, 64)
	require.NoError(t, err)
	params := &ypb.AIStartParams{AgentMode: ypb.AgentModeCoding, WorkSpaceId: id, CodingWorktreeID: tree.WorktreeID}
	require.NoError(t, ResolveCodingSessionBinding(ctx, db, db, "other-project-session", params))
	// Existing profile databases can have NULL in a later-added tombstone field.
	require.NoError(t, db.Model(&schema.AICodingSession{}).Where("session_id = ?", "other-project-session").Update("session_deleted_at", nil).Error)
	checkFiles := dirtyCodingTestTree(t, tree)
	deleteHistory := func() error { return nil }
	first, err := DeleteCodingSessions(ctx, db, []string{"owner"}, deleteHistory)
	require.NoError(t, err)
	require.EqualValues(t, 1, first.DeletedSessions)
	require.EqualValues(t, 0, first.DeletedWorktrees)
	require.EqualValues(t, 1, first.RetainedWorktrees)
	checkFiles()
	retained, err := GetAICodingWorktree(db, tree.WorkspaceID, tree.WorktreeID, "")
	require.NoError(t, err)
	require.Equal(t, "other-project-session", retained.OwnerSessionID)
	second, err := DeleteCodingSessions(ctx, db, []string{"other-project-session"}, deleteHistory)
	require.NoError(t, err)
	require.Zero(t, second.DeletedWorktrees)
	require.EqualValues(t, 1, second.RetainedWorktrees)
	checkFiles()
	retained, err = GetAICodingWorktree(db, tree.WorkspaceID, tree.WorktreeID, "")
	require.NoError(t, err)
	require.Empty(t, retained.OwnerSessionID)
	require.Equal(t, "ready", retained.State)
	reuse := &ypb.AIStartParams{AgentMode: ypb.AgentModeCoding, WorkSpaceId: id, CodingWorktreeID: tree.WorktreeID}
	require.NoError(t, ResolveCodingSessionBinding(ctx, db, db, "reopened", reuse))
	retained, err = GetAICodingWorktree(db, tree.WorkspaceID, tree.WorktreeID, "")
	require.NoError(t, err)
	require.Equal(t, "reopened", retained.OwnerSessionID)
	checkFiles()
}

func TestCodingWorktreeBatchDeletionRetainsMultipleUnownedCheckouts(t *testing.T) {
	db, tree := managedCodingTestTree(t)
	ctx := context.Background()
	id, err := strconv.ParseInt(tree.WorkspaceID, 10, 64)
	require.NoError(t, err)
	params := &ypb.AIStartParams{AgentMode: ypb.AgentModeCoding, WorkSpaceId: id, CodingCreateWorktree: true}
	require.NoError(t, ResolveCodingSessionBinding(ctx, db, db, "second", params))
	require.NoError(t, db.Exec("CREATE UNIQUE INDEX uix_ai_coding_worktrees_owner_session_id ON ai_coding_worktrees(owner_session_id)").Error)
	require.NoError(t, migrateCodingWorktreeOwners(db))
	require.NoError(t, migrateCodingWorktreeOwners(db))
	require.ErrorContains(t, db.Model(tree).Update("owner_session_id", "second").Error, "UNIQUE")
	result, err := DeleteCodingSessions(ctx, db, []string{"owner", "second"}, func() error { return nil })
	require.NoError(t, err)
	require.EqualValues(t, 2, result.RetainedWorktrees)
	trees, err := ListAICodingWorktrees(db, tree.WorkspaceID)
	require.NoError(t, err)
	require.Len(t, trees, 2)
	for _, retained := range trees {
		require.Empty(t, retained.OwnerSessionID)
		require.DirExists(t, retained.Path)
		require.NoError(t, DeleteAICodingWorktree(ctx, db, &ypb.DeleteAICodingWorktreeRequest{WorkspaceID: tree.WorkspaceID, WorktreeID: retained.WorktreeID}))
		require.NoDirExists(t, retained.Path)
	}
}

func TestCodingWorktreeExplicitCleanup(t *testing.T) {
	ctx := context.Background()
	t.Run("live session is protected", func(t *testing.T) {
		db, tree := managedCodingTestTree(t)
		require.ErrorContains(t, DeleteAICodingWorktree(ctx, db, &ypb.DeleteAICodingWorktreeRequest{WorkspaceID: tree.WorkspaceID, WorktreeID: tree.WorktreeID}), "associated sessions first")
		require.DirExists(t, tree.Path)
	})
	t.Run("failed reservation without session history", func(t *testing.T) {
		db, tree := managedCodingTestTree(t)
		codingTestGit(t, tree.RepositoryRoot, "worktree", "remove", tree.Path)
		require.NoError(t, os.Mkdir(tree.Path, 0700))
		require.NoError(t, os.WriteFile(filepath.Join(tree.Path, "partial"), []byte("incomplete"), 0600))
		require.NoError(t, db.Model(tree).Update("state", "failed").Error)
		require.NoError(t, DeleteAICodingWorktree(ctx, db, &ypb.DeleteAICodingWorktreeRequest{WorkspaceID: tree.WorkspaceID, WorktreeID: tree.WorktreeID, DiscardChanges: true}))
		require.NoDirExists(t, tree.Path)
		_, err := GetAICodingSession(db, "owner")
		require.True(t, gorm.IsRecordNotFoundError(err))
		require.NoError(t, DeleteAICodingWorktree(ctx, db, &ypb.DeleteAICodingWorktreeRequest{WorkspaceID: tree.WorkspaceID, WorktreeID: tree.WorktreeID}))
	})
	t.Run("orphaned ready checkout", func(t *testing.T) {
		db, tree := managedCodingTestTree(t)
		require.NoError(t, db.Unscoped().Where("session_id = ?", "owner").Delete(&schema.AICodingSession{}).Error)
		codingTestGit(t, tree.RepositoryRoot, "worktree", "lock", tree.Path)
		checkFiles := dirtyCodingTestTree(t, tree)
		require.NoError(t, DeleteAICodingWorktree(ctx, db, &ypb.DeleteAICodingWorktreeRequest{WorkspaceID: "other-workspace", WorktreeID: tree.WorktreeID}))
		req := &ypb.DeleteAICodingWorktreeRequest{WorkspaceID: tree.WorkspaceID, WorktreeID: tree.WorktreeID, DiscardChanges: true}
		require.ErrorContains(t, DeleteAICodingWorktree(ctx, db, req), "locked")
		checkFiles()
		codingTestGit(t, tree.RepositoryRoot, "worktree", "unlock", tree.Path)
		req.DiscardChanges = false
		require.ErrorContains(t, DeleteAICodingWorktree(ctx, db, req), "local changes")
		checkFiles()
		current, err := GetAICodingWorktree(db, tree.WorkspaceID, tree.WorktreeID, "")
		require.NoError(t, err)
		require.Equal(t, "ready", current.State)
		req.DiscardChanges = true
		require.NoError(t, DeleteAICodingWorktree(ctx, db, req))
		require.NoDirExists(t, tree.Path)
		require.DirExists(t, tree.RepositoryRoot)
		require.NotContains(t, codingTestGit(t, tree.RepositoryRoot, "worktree", "list", "--porcelain"), tree.Path)
		require.NoError(t, DeleteAICodingWorktree(ctx, db, req))
	})
	t.Run("ignored files require confirmation", func(t *testing.T) {
		db, tree := managedCodingTestTree(t)
		_, err := DeleteCodingSessions(ctx, db, []string{"owner"}, func() error { return nil })
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(tree.GitCommonDir, "info", "exclude"), []byte("ignored.txt\n"), 0600))
		ignored := filepath.Join(tree.Path, "ignored.txt")
		require.NoError(t, os.WriteFile(ignored, []byte("local settings"), 0600))
		require.Empty(t, codingTestGit(t, tree.Path, "status", "--porcelain"))
		req := &ypb.DeleteAICodingWorktreeRequest{WorkspaceID: tree.WorkspaceID, WorktreeID: tree.WorktreeID}
		require.ErrorContains(t, DeleteAICodingWorktree(ctx, db, req), "local changes")
		require.FileExists(t, ignored)
	})
	t.Run("finish interrupted deletion", func(t *testing.T) {
		db, tree := managedCodingTestTree(t)
		require.NoError(t, db.Model(tree).Update("state", "deleting").Error)
		require.NoError(t, os.RemoveAll(tree.Path))
		require.NoError(t, DeleteAICodingWorktree(ctx, db, &ypb.DeleteAICodingWorktreeRequest{WorkspaceID: tree.WorkspaceID, WorktreeID: tree.WorktreeID}))
		_, err := GetAICodingSession(db, "owner")
		require.True(t, gorm.IsRecordNotFoundError(err))
		require.NotContains(t, codingTestGit(t, tree.RepositoryRoot, "worktree", "list", "--porcelain"), tree.Path)
	})
}

func TestCodingSourceSessionDeletionNeverRemovesSource(t *testing.T) {
	db, root, ctx := codingTestDB(t), codingTestRepo(t), context.Background()
	workspace, err := newCodingTestWorkspace(db, "source", root)
	require.NoError(t, err)
	params := &ypb.AIStartParams{AgentMode: ypb.AgentModeCoding, WorkSpaceId: int64(workspace.ID)}
	require.NoError(t, ResolveCodingSessionBinding(ctx, db, db, "source-session", params))
	result, err := DeleteCodingSessions(ctx, db, []string{"source-session"}, func() error { return nil })
	require.NoError(t, err)
	require.EqualValues(t, 1, result.DeletedSessions)
	require.Zero(t, result.DeletedWorktrees)
	require.FileExists(t, filepath.Join(root, "app", "source.txt"))
}

func TestCodingWorktreeDeleteRetryAfterHistoryFailure(t *testing.T) {
	db, tree := managedCodingTestTree(t)
	ctx := context.Background()
	checkFiles := dirtyCodingTestTree(t, tree)
	_, err := DeleteCodingSessions(ctx, db, []string{"owner"}, func() error { return errors.New("history failure") })
	require.ErrorContains(t, err, "history failure")
	checkFiles()
	current, err := GetAICodingWorktree(db, tree.WorkspaceID, tree.WorktreeID, "")
	require.NoError(t, err)
	require.Equal(t, "owner", current.OwnerSessionID)
	require.Equal(t, "ready", current.State)
	require.NoError(t, ResolveCodingSessionBinding(ctx, db, db, "owner", &ypb.AIStartParams{}))
	result, err := DeleteCodingSessions(ctx, db, []string{"owner"}, func() error { return nil })
	require.NoError(t, err)
	require.Zero(t, result.DeletedWorktrees)
	require.EqualValues(t, 1, result.RetainedWorktrees)
	checkFiles()
	_, err = GetAICodingSession(db, "owner")
	require.True(t, gorm.IsRecordNotFoundError(err))
}

func TestCodingWorktreeLookupScopeAndReverseLookup(t *testing.T) {
	db, tree := managedCodingTestTree(t)
	for _, path := range []string{tree.Path, filepath.Join(tree.Path, "app", "not-yet-created.txt")} {
		for _, scope := range []string{"", tree.WorkspaceID} {
			found, err := GetAICodingWorktree(db, scope, "", path)
			require.NoError(t, err)
			require.Equal(t, tree.WorktreeID, found.WorktreeID)
		}
		_, err := GetAICodingWorktree(db, "another-workspace", "", path)
		require.True(t, gorm.IsRecordNotFoundError(err))
	}
	_, err := GetAICodingWorktree(db, "another-workspace", tree.WorktreeID, "")
	require.True(t, gorm.IsRecordNotFoundError(err))
	_, err = GetAICodingWorktree(db, "", "", tree.Path+"-sibling")
	require.True(t, gorm.IsRecordNotFoundError(err))
}

func TestCodingWorktreeCleanupRejectsReplacedPaths(t *testing.T) {
	for _, replacement := range []string{"foreign-repository", "symlink-bucket"} {
		t.Run(replacement, func(t *testing.T) {
			db, tree := managedCodingTestTree(t)
			codingTestGit(t, tree.RepositoryRoot, "worktree", "remove", tree.Path)
			foreign := codingTestRepo(t)
			if replacement == "foreign-repository" {
				require.NoError(t, os.Rename(foreign, tree.Path))
				foreign = tree.Path
			} else {
				require.NoError(t, os.Remove(filepath.Dir(tree.Path)))
				require.NoError(t, os.Symlink(filepath.Dir(foreign), filepath.Dir(tree.Path)))
			}
			_, err := DeleteCodingSessions(context.Background(), db, []string{"owner"}, func() error { return nil })
			require.NoError(t, err)
			require.Error(t, DeleteAICodingWorktree(context.Background(), db, &ypb.DeleteAICodingWorktreeRequest{WorkspaceID: tree.WorkspaceID, WorktreeID: tree.WorktreeID}))
			require.FileExists(t, filepath.Join(foreign, "app", "source.txt"))
		})
	}
}

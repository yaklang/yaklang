package yakgrpc

import (
	"context"
	"fmt"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestCodingWorkspaceRPC(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.AutoMigrate(&schema.AIWorkSpace{}, &schema.AICodingSession{}, &schema.AICodingWorktree{}).Error)
	server := &Server{profileDatabase: db}
	ctx := context.Background()
	workspace, err := server.CreateAIWorkSpace(ctx, &ypb.AIWorkSpace{Name: "project", Directories: []string{t.TempDir()}})
	require.NoError(t, err)
	list, err := server.QueryAIWorkSpace(ctx, &ypb.QueryAIWorkSpaceRequest{})
	require.NoError(t, err)
	require.Len(t, list.Data, 1)
	require.Equal(t, workspace.CreateID, list.Data[0].Id)
	trees, err := server.ListAICodingWorktrees(ctx, &ypb.AICodingWorkspaceRequest{WorkspaceID: fmt.Sprint(workspace.CreateID)})
	require.NoError(t, err)
	require.Empty(t, trees.Data)
	_, err = server.ListAICodingWorktrees(ctx, &ypb.AICodingWorkspaceRequest{WorkspaceID: "missing"})
	require.Error(t, err)
}

func TestCodingWorkspaceRejectsRebinding(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.AutoMigrate(&schema.AIWorkSpace{}, &schema.AICodingSession{}, &schema.AISession{}).Error)
	server := &Server{profileDatabase: db, projectDatabase: db}
	ctx := context.Background()
	source, err := server.CreateAIWorkSpace(ctx, &ypb.AIWorkSpace{Name: "source", Directories: []string{t.TempDir()}})
	require.NoError(t, err)
	target, err := server.CreateAIWorkSpace(ctx, &ypb.AIWorkSpace{Name: "target"})
	require.NoError(t, err)
	params := &ypb.AIStartParams{AgentMode: ypb.AgentModeCoding, WorkSpaceId: source.CreateID}
	require.NoError(t, yakit.ResolveCodingSessionBinding(ctx, db, db, "coding", params))
	_, err = yakit.CreateOrUpdateAISessionMetaOnStart(db, "coding", params, time.Now())
	require.NoError(t, err)
	_, err = yakit.CreateOrUpdateAISessionMetaOnStart(db, "ordinary", &ypb.AIStartParams{WorkSpaceId: source.CreateID}, time.Now())
	require.NoError(t, err)

	req := &ypb.MoveAISessionWorkSpaceRequest{SessionID: "coding", ExpectedWorkSpaceId: source.CreateID}
	for _, id := range []int64{0, target.CreateID} {
		req.Target = &ypb.MoveAISessionWorkSpaceRequest_WorkSpaceId{WorkSpaceId: id}
		_, err = server.MoveAISessionWorkSpace(ctx, req)
		require.ErrorContains(t, err, "fixed workspace snapshot")
	}
	req.Target = &ypb.MoveAISessionWorkSpaceRequest_NewWorkSpace{NewWorkSpace: &ypb.AIWorkSpace{Name: "unused"}}
	_, err = server.MoveAISessionWorkSpace(ctx, req)
	require.ErrorContains(t, err, "fixed workspace snapshot")
	_, err = server.DeleteAIWorkSpace(ctx, &ypb.DeleteAIWorkSpaceRequest{
		Filter: &ypb.AIWorkSpaceFilter{Id: []int64{source.CreateID}}, KeepAISessions: true,
	})
	require.ErrorContains(t, err, "cannot detach coding sessions")
	list, err := server.QueryAIWorkSpace(ctx, &ypb.QueryAIWorkSpaceRequest{})
	require.NoError(t, err)
	require.Len(t, list.Data, 2)
	for _, id := range []string{"coding", "ordinary"} {
		require.Equal(t, source.CreateID, yakit.ResolveAISessionWorkSpaceID(db, id, 0))
	}
	req.SessionID = "ordinary"
	req.Target = &ypb.MoveAISessionWorkSpaceRequest_WorkSpaceId{WorkSpaceId: target.CreateID}
	_, err = server.MoveAISessionWorkSpace(ctx, req)
	require.NoError(t, err)
	require.Equal(t, target.CreateID, yakit.ResolveAISessionWorkSpaceID(db, "ordinary", 0))
}

func TestCodingManagedWorktreeRPCOwnershipAndAvailability(t *testing.T) {
	t.Setenv("YAKIT_HOME", t.TempDir())
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.AutoMigrate(&schema.AIWorkSpace{}, &schema.AICodingSession{}, &schema.AICodingWorktree{}, &schema.AISession{}).Error)
	server, ctx := &Server{profileDatabase: db}, context.Background()
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	for _, args := range [][]string{{"init"}, {"-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-m", "initial"}} {
		out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	secondary, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	workspace, err := server.CreateAIWorkSpace(ctx, &ypb.AIWorkSpace{Name: "two roots", Directories: []string{root, secondary}})
	require.NoError(t, err)

	branches, err := server.ListAICodingBranches(ctx, &ypb.AICodingWorkspaceRequest{WorkspaceID: fmt.Sprint(workspace.CreateID)})
	require.NoError(t, err)
	require.Len(t, branches.Data, 1)
	require.NotEmpty(t, branches.CurrentCommit)
	_, err = server.ListAICodingBranches(ctx, &ypb.AICodingWorkspaceRequest{WorkspaceID: "missing"})
	require.Error(t, err)
	params := &ypb.AIStartParams{AgentMode: ypb.AgentModeCoding, WorkSpaceId: workspace.CreateID, CodingCreateWorktree: true}
	require.NoError(t, yakit.ResolveCodingSessionBinding(ctx, db, db, "owner", params))
	reuse := &ypb.AIStartParams{AgentMode: ypb.AgentModeCoding, WorkSpaceId: workspace.CreateID, CodingWorktreeID: params.CodingWorktreeID}
	require.NoError(t, yakit.ResolveCodingSessionBinding(ctx, db, db, "linked", reuse))
	list, err := server.ListAICodingWorktrees(ctx, &ypb.AICodingWorkspaceRequest{WorkspaceID: fmt.Sprint(workspace.CreateID)})
	require.NoError(t, err)
	require.Len(t, list.Data, 1)
	tree := list.Data[0]
	require.Equal(t, "ready", tree.State)
	require.Equal(t, "owner", tree.OwnerSessionID)
	require.Equal(t, []string{"owner", "linked"}, tree.SessionIDs)
	require.Equal(t, fmt.Sprint(workspace.CreateID), tree.WorkspaceID)
	require.True(t, tree.Detached)
	require.NotEmpty(t, tree.Head)
	lookup, err := server.GetAICodingWorktree(ctx, &ypb.GetAICodingWorktreeRequest{Path: filepath.Join(tree.Path, "file-not-yet-created")})
	require.NoError(t, err)
	require.Equal(t, "clean", lookup.ChangeState)
	require.Equal(t, tree.ID, lookup.ID)
	_, err = server.GetAICodingWorktree(ctx, &ypb.GetAICodingWorktreeRequest{WorkspaceID: "another-workspace", WorktreeID: tree.ID})
	require.Error(t, err)
	_, err = server.GetAICodingWorktree(ctx, &ypb.GetAICodingWorktreeRequest{WorkspaceID: "another-workspace", Path: tree.Path})
	require.Error(t, err)
	_, err = server.DeleteAICodingWorktree(ctx, &ypb.DeleteAICodingWorktreeRequest{WorkspaceID: fmt.Sprint(workspace.CreateID), WorktreeID: tree.ID})
	require.ErrorContains(t, err, "associated sessions first")
	sessions, err := server.ListAICodingSessions(ctx, &ypb.AICodingWorkspaceRequest{WorkspaceID: fmt.Sprint(workspace.CreateID)})
	require.NoError(t, err)
	require.Len(t, sessions.Data, 2)
	_, err = server.UpdateAIWorkSpace(ctx, &ypb.AIWorkSpace{Id: workspace.CreateID, Name: "updated", Directories: []string{secondary, root}})
	require.NoError(t, err)
	next := &ypb.AIStartParams{AgentMode: ypb.AgentModeCoding, WorkSpaceId: workspace.CreateID}
	require.NoError(t, yakit.ResolveCodingSessionBinding(ctx, db, db, "after-edit", next))
	require.Equal(t, secondary, next.CodingWorkingDirectory)
	restored := &ypb.AIStartParams{}
	require.NoError(t, yakit.ResolveCodingSessionBinding(ctx, db, db, "owner", restored))
	require.Equal(t, tree.WorkingDirectory, restored.CodingWorkingDirectory)
	require.Equal(t, []string{root, secondary}, restored.CodingSourceRoots)
	out, err := exec.Command("git", "-C", root, "worktree", "remove", tree.Path).CombinedOutput()
	require.NoError(t, err, string(out))
	lookup, err = server.GetAICodingWorktree(ctx, &ypb.GetAICodingWorktreeRequest{WorktreeID: tree.ID})
	require.NoError(t, err)
	require.Equal(t, "unavailable", lookup.State)
	require.NotEmpty(t, lookup.LastError)
	require.Equal(t, fmt.Sprint(workspace.CreateID), lookup.WorkspaceID, "ownership survives a missing checkout")
	// An orphan with only a stale Git registration can be explicitly cleaned up.
	require.NoError(t, db.Unscoped().Where("worktree_id = ?", tree.ID).Delete(&schema.AICodingSession{}).Error)
	_, err = server.DeleteAICodingWorktree(ctx, &ypb.DeleteAICodingWorktreeRequest{WorkspaceID: fmt.Sprint(workspace.CreateID), WorktreeID: tree.ID})
	require.NoError(t, err)
	_, err = server.GetAICodingWorktree(ctx, &ypb.GetAICodingWorktreeRequest{WorktreeID: tree.ID})
	require.Error(t, err)
}

func TestCodingSessionDeletionRetainsExclusiveWorktrees(t *testing.T) {
	for _, deleteAll := range []bool{false, true} {
		t.Run(fmt.Sprint(deleteAll), func(t *testing.T) {
			t.Setenv("YAKIT_HOME", t.TempDir())
			profile, err := utils.CreateTempTestDatabaseInMemory()
			require.NoError(t, err)
			defer profile.Close()
			project, err := utils.CreateTempTestDatabaseInMemory()
			require.NoError(t, err)
			defer project.Close()
			require.NoError(t, profile.AutoMigrate(&schema.AIWorkSpace{}, &schema.AICodingSession{}, &schema.AICodingWorktree{}).Error)
			require.NoError(t, project.AutoMigrate(&schema.AISession{}, &schema.AIAgentRuntime{}, &schema.AiCheckpoint{}, &schema.AiOutputEvent{}, &schema.AiProcessAndAiEvent{}).Error)
			root := t.TempDir()
			for _, args := range [][]string{{"init"}, {"-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-m", "initial"}} {
				out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput()
				require.NoError(t, err, string(out))
			}
			server := &Server{profileDatabase: profile, projectDatabase: project}
			workspace, err := server.CreateAIWorkSpace(context.Background(), &ypb.AIWorkSpace{Name: "project", Directories: []string{root}})
			require.NoError(t, err)
			params := &ypb.AIStartParams{AgentMode: ypb.AgentModeCoding, WorkSpaceId: workspace.CreateID, CodingCreateWorktree: true}
			require.NoError(t, yakit.ResolveCodingSessionBinding(context.Background(), profile, project, "deleted-chat", params))
			_, err = yakit.CreateOrUpdateAISessionMeta(project, "deleted-chat", "Preserved chat title")
			require.NoError(t, err)
			require.NoError(t, profile.Create(&schema.AICodingSession{SessionID: "other-project-chat", WorkspaceID: fmt.Sprint(workspace.CreateID)}).Error)
			marker := filepath.Join(params.CodingWorkingDirectory, "uncommitted.txt")
			require.NoError(t, os.WriteFile(marker, []byte("keep this work"), 0600))
			deleted, err := server.DeleteAISession(context.Background(), &ypb.DeleteAISessionRequest{DeleteAll: deleteAll, Filter: &ypb.DeleteAISessionFilter{SessionID: []string{"deleted-chat"}}})
			require.NoError(t, err)
			sessions, err := server.ListAICodingSessions(context.Background(), &ypb.AICodingWorkspaceRequest{WorkspaceID: fmt.Sprint(workspace.CreateID)})
			require.NoError(t, err)
			require.Len(t, sessions.Data, 1)
			require.Equal(t, "other-project-chat", sessions.Data[0].SessionID)
			trees, err := server.ListAICodingWorktrees(context.Background(), &ypb.AICodingWorkspaceRequest{WorkspaceID: fmt.Sprint(workspace.CreateID)})
			require.NoError(t, err)
			require.Len(t, trees.Data, 1)
			require.Empty(t, trees.Data[0].SessionIDs)
			require.Empty(t, trees.Data[0].OwnerSessionID)
			require.Equal(t, "ready", trees.Data[0].State)
			content, err := os.ReadFile(marker)
			require.NoError(t, err)
			require.Equal(t, "keep this work", string(content))
			require.DirExists(t, root)
			require.Contains(t, deleted.ExtraMessage, "deleted_coding_sessions=1")
			require.Contains(t, deleted.ExtraMessage, "deleted_coding_worktrees=0")
			require.Contains(t, deleted.ExtraMessage, "retained_coding_worktrees=1")
			var count int
			require.NoError(t, profile.Unscoped().Model(&schema.AICodingSession{}).Where("session_id = ?", "deleted-chat").Count(&count).Error)
			require.Zero(t, count, "hard delete must not leave a soft-deleted binding")
			require.NoError(t, profile.Unscoped().Model(&schema.AICodingWorktree{}).Count(&count).Error)
			require.Equal(t, 1, count)

			ctx := context.Background()
			lookup := &ypb.GetAICodingWorktreeRequest{WorkspaceID: trees.Data[0].WorkspaceID, WorktreeID: trees.Data[0].ID}
			info, err := server.GetAICodingWorktree(ctx, lookup)
			require.NoError(t, err)
			require.Equal(t, "dirty", info.ChangeState)
			require.False(t, info.Locked)
			req := &ypb.DeleteAICodingWorktreeRequest{WorkspaceID: info.WorkspaceID, WorktreeID: info.ID}
			_, err = server.DeleteAICodingWorktree(ctx, req)
			require.ErrorContains(t, err, "local changes")
			require.FileExists(t, marker)
			req.DiscardChanges = true
			require.NoError(t, exec.Command("git", "-C", root, "worktree", "lock", info.Path).Run())
			locked, err := server.GetAICodingWorktree(ctx, lookup)
			require.NoError(t, err)
			require.True(t, locked.Locked)
			_, err = server.DeleteAICodingWorktree(ctx, req)
			require.ErrorContains(t, err, "locked")
			require.FileExists(t, marker)
			require.NoError(t, exec.Command("git", "-C", root, "worktree", "unlock", info.Path).Run())
			_, err = server.DeleteAICodingWorktree(ctx, req)
			require.NoError(t, err)
			require.NoDirExists(t, info.Path)
			require.DirExists(t, root)
		})
	}
}

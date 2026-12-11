package yakit

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp/httptrace"
)

func TestCleanupAISpaceWorkDirsForSessions_RemovesReferencedDirs(t *testing.T) {
	t.Setenv("YAKIT_HOME", t.TempDir())
	projectDB, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { _ = projectDB.Close() })
	require.NoError(t, projectDB.AutoMigrate(&schema.AIAgentRuntime{}).Error)

	sessionID := "sess-" + uuid.NewString()
	workDir := filepath.Join(consts.GetDefaultAISpaceDir(), "test-delete-"+uuid.NewString())
	require.NoError(t, os.MkdirAll(workDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(workDir, "artifact.txt"), []byte("x"), 0o644))
	t.Cleanup(func() { _ = os.RemoveAll(workDir) })

	require.NoError(t, projectDB.Create(&schema.AIAgentRuntime{
		Uuid:              uuid.NewString(),
		PersistentSession: sessionID,
		WorkDir:           workDir,
	}).Error)

	removed, err := CleanupAISpaceWorkDirsForSessions(projectDB, []string{sessionID})
	require.NoError(t, err)
	require.Equal(t, 1, removed)
	_, statErr := os.Stat(workDir)
	require.True(t, os.IsNotExist(statErr))
}

func TestRemoveAISpaceWorkDirs_SkipsUnsafePaths(t *testing.T) {
	t.Setenv("YAKIT_HOME", t.TempDir())
	unsafeDir := t.TempDir()
	require.NoError(t, os.MkdirAll(unsafeDir, 0o755))
	t.Cleanup(func() { _ = os.RemoveAll(unsafeDir) })

	removed := RemoveAISpaceWorkDirs([]string{unsafeDir})
	require.Equal(t, 0, removed)
	_, err := os.Stat(unsafeDir)
	require.NoError(t, err)
}

func TestRemoveAISpaceWorkDirs_DedupesPaths(t *testing.T) {
	t.Setenv("YAKIT_HOME", t.TempDir())
	workDir := filepath.Join(consts.GetDefaultAISpaceDir(), "test-dedupe-"+uuid.NewString())
	require.NoError(t, os.MkdirAll(workDir, 0o755))
	t.Cleanup(func() { _ = os.RemoveAll(workDir) })

	removed := RemoveAISpaceWorkDirs([]string{workDir, workDir})
	require.Equal(t, 1, removed)
	_, err := os.Stat(workDir)
	require.True(t, os.IsNotExist(err))
}

func TestRemoveAISpaceWorkDirsPreservesNetworkDebugRoot(t *testing.T) {
	t.Setenv("YAKIT_HOME", t.TempDir())
	require.False(t, isDeletableAISpaceWorkDir(httptrace.DefaultDirectory()))
	require.False(t, isDeletableAISpaceWorkDir(filepath.Join(httptrace.DefaultDirectory(), "session-bucket")))
	require.Zero(t, RemoveAISpaceWorkDirs([]string{httptrace.DefaultDirectory()}))
}

func TestRemoveAISpaceWorkDirsRejectsSharedRootsAndFiles(t *testing.T) {
	t.Setenv("YAKIT_HOME", t.TempDir())
	base := consts.GetDefaultAISpaceDir()
	date := filepath.Join(base, "2026-12-10")
	keep := filepath.Join(date, "other-session", "keep.txt")
	require.NoError(t, os.MkdirAll(filepath.Dir(keep), 0700))
	require.NoError(t, os.WriteFile(keep, []byte("keep"), 0600))
	outside := filepath.Join(base+"-other", "keep.txt")
	require.NoError(t, os.MkdirAll(filepath.Dir(outside), 0700))
	require.NoError(t, os.WriteFile(outside, []byte("keep"), 0600))
	traversal := filepath.Join(base, "missing") + string(filepath.Separator) + ".." + string(filepath.Separator) + filepath.Base(date)
	for _, path := range []string{"", ".", "2026-12-10", base, date, keep, filepath.Dir(outside), traversal} {
		require.Zero(t, RemoveAISpaceWorkDirs([]string{path}), "unsafe path: %q", path)
		require.FileExists(t, keep)
		require.FileExists(t, outside)
	}
}

func TestRemoveAISpaceWorkDirsRejectsSymlinkTraversal(t *testing.T) {
	for _, internal := range []bool{false, true} {
		t.Run(map[bool]string{false: "outside_aispace", true: "another_session"}[internal], func(t *testing.T) {
			t.Setenv("YAKIT_HOME", t.TempDir())
			base := consts.GetDefaultAISpaceDir()
			target := t.TempDir()
			if internal {
				target = filepath.Join(base, "another-session")
			}
			keep := filepath.Join(target, "nested", "keep.txt")
			require.NoError(t, os.MkdirAll(filepath.Dir(keep), 0700))
			require.NoError(t, os.WriteFile(keep, []byte("keep"), 0600))
			link := filepath.Join(base, "linked-session")
			if err := os.Symlink(target, link); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			require.Zero(t, RemoveAISpaceWorkDirs([]string{filepath.Join(link, "nested")}))
			require.Zero(t, RemoveAISpaceWorkDirs([]string{link}))
			require.FileExists(t, keep)
			linked, err := os.Readlink(link)
			require.NoError(t, err, "a rejected symlink must remain untouched")
			require.Equal(t, target, linked)
		})
	}
}

func TestRemoveAISpaceWorkDirsRejectsRedirectedRoot(t *testing.T) {
	for _, symlink := range []bool{false, true} {
		t.Run(map[bool]string{false: "temp_fallback", true: "symlink_root"}[symlink], func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("YAKIT_HOME", home)
			root := filepath.Join(home, "aispace")
			outside := t.TempDir()
			if symlink {
				if err := os.Symlink(outside, root); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			} else {
				require.NoError(t, os.WriteFile(root, []byte("blocks aispace creation"), 0600))
			}
			directory := filepath.Join(consts.GetDefaultAISpaceDir(), "session")
			require.NoError(t, os.MkdirAll(directory, 0700))
			keep := filepath.Join(directory, "keep.txt")
			require.NoError(t, os.WriteFile(keep, []byte("keep"), 0600))
			require.Zero(t, RemoveAISpaceWorkDirs([]string{directory}))
			require.FileExists(t, keep)
		})
	}
}

func TestRemoveAISpaceWorkDirsDoesNotFollowContainedSymlinks(t *testing.T) {
	t.Setenv("YAKIT_HOME", t.TempDir())
	directory := filepath.Join(consts.GetDefaultAISpaceDir(), "session")
	require.NoError(t, os.MkdirAll(directory, 0700))
	outside := t.TempDir()
	keep := filepath.Join(outside, "keep.txt")
	require.NoError(t, os.WriteFile(keep, []byte("keep"), 0600))
	if err := os.Symlink(outside, filepath.Join(directory, "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	require.Equal(t, 1, RemoveAISpaceWorkDirs([]string{directory}))
	require.NoDirExists(t, directory)
	require.FileExists(t, keep)
}

func TestCleanupAISpaceWorkDirsProtectsOtherSessions(t *testing.T) {
	for _, relation := range []string{"same", "child", "parent", "symlink", "unbound_runtime", "sibling"} {
		t.Run(relation, func(t *testing.T) {
			t.Setenv("YAKIT_HOME", t.TempDir())
			db, err := utils.CreateTempTestDatabaseInMemory()
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })
			require.NoError(t, db.AutoMigrate(&schema.AIAgentRuntime{}).Error)
			base := consts.GetDefaultAISpaceDir()
			target := filepath.Join(base, "shared", "session")
			other := target
			switch relation {
			case "child":
				other = filepath.Join(target, "sub-forge")
			case "parent":
				other = filepath.Dir(target)
			case "sibling":
				other = target + "-other"
			}
			for _, path := range []string{target, other} {
				require.NoError(t, os.MkdirAll(path, 0700))
				require.NoError(t, os.WriteFile(filepath.Join(path, "keep.txt"), []byte("keep"), 0600))
			}
			if relation == "symlink" {
				other = filepath.Join(t.TempDir(), "reference")
				if err := os.Symlink(target, other); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			}
			otherSession := "other"
			if relation == "unbound_runtime" {
				otherSession = ""
			}
			for session, dir := range map[string]string{"target": target, otherSession: other} {
				require.NoError(t, db.Create(&schema.AIAgentRuntime{
					Uuid: uuid.NewString(), PersistentSession: session, WorkDir: dir,
				}).Error)
			}
			removed, err := CleanupAISpaceWorkDirsForSessions(db, []string{"target"})
			require.NoError(t, err)
			if relation == "sibling" {
				require.Equal(t, 1, removed)
				require.NoDirExists(t, target)
			} else {
				require.Zero(t, removed)
				require.FileExists(t, filepath.Join(target, "keep.txt"))
			}
			require.FileExists(t, filepath.Join(other, "keep.txt"))
		})
	}
}

func TestCollectOrphanAISpaceWorkDirsMixedLayouts(t *testing.T) {
	t.Setenv("YAKIT_HOME", t.TempDir())
	base := consts.GetDefaultAISpaceDir()
	oldActive := filepath.Join(base, "old-flat-active")
	oldChild := filepath.Join(base, "old-flat-child", "sub-forge")
	oldOrphan := filepath.Join(base, "old-flat-orphan")
	date := filepath.Join(base, "2026-12-09")
	active := filepath.Join(date, "active")
	child := filepath.Join(date, "child", "sub-forge")
	orphan := filepath.Join(date, "active-orphan") // A common prefix is not a reference.
	otherDate := filepath.Join(base, "2026-12-08")
	otherOrphan := filepath.Join(otherDate, "orphan")
	emptyDate := filepath.Join(base, "2026-12-07")
	for _, directory := range []string{oldActive, oldChild, oldOrphan, active, child, orphan, otherOrphan, emptyDate} {
		require.NoError(t, os.MkdirAll(directory, 0700))
	}
	rootFile := filepath.Join(base, "artifact.txt")
	dateFile := filepath.Join(date, "artifact.txt")
	for _, path := range []string{rootFile, dateFile} {
		require.NoError(t, os.WriteFile(path, []byte("keep"), 0600))
	}

	refs := []string{"", "  ", oldActive, oldChild, "  " + active + "  ", child}
	orphans, err := collectOrphanAISpaceWorkDirs(base, refs)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{oldOrphan, orphan, otherOrphan}, orphans)
	// Parent references protect all children, including a legacy WorkDir that
	// happens to name a date bucket or the aispace root itself.
	protected, err := collectOrphanAISpaceWorkDirs(base, append(refs, date))
	require.NoError(t, err)
	require.ElementsMatch(t, []string{oldOrphan, otherOrphan}, protected)
	protected, err = collectOrphanAISpaceWorkDirs(base, []string{base})
	require.NoError(t, err)
	require.Empty(t, protected)

	require.Equal(t, 3, RemoveAISpaceWorkDirs(orphans))
	for _, directory := range []string{oldOrphan, orphan, otherOrphan} {
		require.NoDirExists(t, directory)
	}
	for _, directory := range []string{oldActive, oldChild, active, child, date, otherDate, emptyDate} {
		require.DirExists(t, directory)
	}
	for _, path := range []string{rootFile, dateFile} {
		require.FileExists(t, path)
	}
	orphans, err = collectOrphanAISpaceWorkDirs(base, refs)
	require.NoError(t, err)
	require.Empty(t, orphans, "repeating cleanup preserves active sessions and empty date buckets")
}

func TestCleanupAISpaceWorkDirsMixedLayouts(t *testing.T) {
	for _, all := range []bool{false, true} {
		t.Run(map[bool]string{false: "selected_sessions", true: "all_sessions"}[all], func(t *testing.T) {
			t.Setenv("YAKIT_HOME", t.TempDir())
			db, err := utils.CreateTempTestDatabaseInMemory()
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })
			require.NoError(t, db.AutoMigrate(&schema.AIAgentRuntime{}).Error)
			base := consts.GetDefaultAISpaceDir()
			date := filepath.Join(base, "2026-12-09")
			targets := []string{filepath.Join(base, "old-target"), filepath.Join(date, "target")}
			others := []string{filepath.Join(base, "old-other"), filepath.Join(date, "other")}
			for sessionID, directories := range map[string][]string{"target": targets, "other": others} {
				for _, directory := range directories {
					require.NoError(t, os.MkdirAll(directory, 0700))
					require.NoError(t, os.WriteFile(filepath.Join(directory, "artifact.txt"), []byte("keep"), 0600))
					require.NoError(t, db.Create(&schema.AIAgentRuntime{
						Uuid: uuid.NewString(), PersistentSession: sessionID, WorkDir: directory,
					}).Error)
				}
			}
			var removed int
			if all {
				removed, err = CleanupAISpaceWorkDirsForAllSessions(db)
				require.Equal(t, 4, removed)
			} else {
				removed, err = CleanupAISpaceWorkDirsForSessions(db, []string{"target"})
				require.Equal(t, 2, removed)
			}
			require.NoError(t, err)
			for _, directory := range targets {
				require.NoDirExists(t, directory)
			}
			for _, directory := range others {
				if all {
					require.NoDirExists(t, directory)
				} else {
					require.FileExists(t, filepath.Join(directory, "artifact.txt"))
				}
			}
			require.DirExists(t, date, "session cleanup never deletes the shared date parent")
		})
	}
}

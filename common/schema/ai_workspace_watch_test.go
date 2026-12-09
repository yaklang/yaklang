package schema

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
)

func waitAIWorkSpaceWatchEvent(t *testing.T, changes <-chan struct{}) {
	t.Helper()
	select {
	case <-changes:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for AI workspace model hook")
	}
}

func TestAIWorkSpaceModelHooksWaitForCommit(t *testing.T) {
	for _, rollback := range []bool{false, true} {
		t.Run(map[bool]string{false: "commit", true: "rollback"}[rollback], func(t *testing.T) {
			db, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "workspace-commit.db"))
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })
			require.NoError(t, db.AutoMigrate(&AIWorkSpace{}).Error)
			workspace := &AIWorkSpace{Name: "transaction"}
			workspace.SetDirectories([]string{"/before"})
			require.NoError(t, db.Create(workspace).Error)
			changes, unsubscribe := SubscribeAIWorkSpaceChanges()
			t.Cleanup(unsubscribe)
			var notifiedBeforeCommit bool
			db.Callback().Update().After("gorm:after_update").Before("gorm:commit_or_rollback_transaction").Register("test:workspace_commit_boundary", func(scope *gorm.Scope) {
				select {
				case <-changes:
					notifiedBeforeCommit = true
				default:
				}
				if rollback {
					scope.Err(fmt.Errorf("rollback workspace edit"))
				}
			})
			err = db.Model(&AIWorkSpace{}).Where("id = ?", workspace.ID).Update("directories", `["/after"]`).Error
			require.False(t, notifiedBeforeCommit, "a monitor must not consume the only wakeup before the row is committed")
			var stored AIWorkSpace
			require.NoError(t, db.First(&stored, workspace.ID).Error)
			if rollback {
				require.ErrorContains(t, err, "rollback workspace edit")
				require.Equal(t, []string{"/before"}, stored.GetDirectories())
				select {
				case <-changes:
					t.Fatal("rolled-back edits must not publish committed state")
				default:
				}
			} else {
				require.NoError(t, err)
				waitAIWorkSpaceWatchEvent(t, changes)
				require.Equal(t, []string{"/after"}, stored.GetDirectories())
			}
		})
	}
}

func TestAIWorkSpaceModelHooksPublishCreateUpdateDelete(t *testing.T) {
	db, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "workspace-hooks.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&AIWorkSpace{}).Error)

	changes, unsubscribe := SubscribeAIWorkSpaceChanges()
	t.Cleanup(unsubscribe)

	workspace := &AIWorkSpace{Name: "hook-workspace"}
	workspace.SetDirectories([]string{"/hook/a"})
	require.NoError(t, db.Create(workspace).Error)
	waitAIWorkSpaceWatchEvent(t, changes)

	updated := *workspace
	updated.SetDirectories([]string{"/hook/a", "/hook/b"})
	require.NoError(t, db.Model(&AIWorkSpace{}).Where("id = ?", workspace.ID).Updates(map[string]any{
		"directories": updated.Directories,
	}).Error)
	waitAIWorkSpaceWatchEvent(t, changes)

	require.NoError(t, db.Unscoped().Delete(&AIWorkSpace{}, workspace.ID).Error)
	waitAIWorkSpaceWatchEvent(t, changes)
}

func TestAIWorkSpaceExplicitTransactionNotification(t *testing.T) {
	for _, commit := range []bool{false, true} {
		t.Run(map[bool]string{false: "rollback", true: "commit"}[commit], func(t *testing.T) {
			db, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "workspace-outer-tx.db"))
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })
			require.NoError(t, db.AutoMigrate(&AIWorkSpace{}).Error)
			workspace := &AIWorkSpace{Name: "outer-transaction"}
			workspace.SetDirectories([]string{"/before"})
			require.NoError(t, db.Create(workspace).Error)
			changes, unsubscribe := SubscribeAIWorkSpaceChanges()
			t.Cleanup(unsubscribe)
			assertNoEvent := func() {
				t.Helper()
				select {
				case <-changes:
					t.Fatal("outer transaction must own the commit notification")
				default:
				}
			}
			tx := db.Begin()
			require.NoError(t, tx.Error)
			t.Cleanup(func() { tx.Rollback() })
			require.NoError(t, tx.Model(workspace).Update("directories", `["/after"]`).Error)
			assertNoEvent()
			if commit {
				require.NoError(t, tx.Commit().Error)
				NotifyAIWorkSpaceChanged()
				waitAIWorkSpaceWatchEvent(t, changes)
			} else {
				require.NoError(t, tx.Rollback().Error)
				assertNoEvent()
			}
			var stored AIWorkSpace
			require.NoError(t, db.First(&stored, workspace.ID).Error)
			require.Equal(t, map[bool][]string{false: {"/before"}, true: {"/after"}}[commit], stored.GetDirectories())
			// Statements that touch no workspace rows must not wake monitors.
			require.NoError(t, db.Model(&AIWorkSpace{}).Where("id = ?", workspace.ID+1).Update("name", "absent").Error)
			assertNoEvent()
		})
	}
}

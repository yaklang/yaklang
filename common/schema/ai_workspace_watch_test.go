package schema

import (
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
			waitAIWorkSpaceWatchEvent(t, changes) // model hooks invalidate inside the transaction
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
			// Model hooks also invalidate when no rows match; readers reload state.
			require.NoError(t, db.Model(&AIWorkSpace{}).Where("id = ?", workspace.ID+1).Update("name", "absent").Error)
			waitAIWorkSpaceWatchEvent(t, changes) // a hint need not imply affected rows
		})
	}
}

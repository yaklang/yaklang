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

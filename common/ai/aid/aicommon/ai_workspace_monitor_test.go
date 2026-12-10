package aicommon

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
)

func newAIWorkSpaceMonitorTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "workspace-monitor.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.AIWorkSpace{}).Error)
	return db
}

func waitForAIWorkSpaceTimeline(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for AI workspace Timeline update")
}

func TestAIWorkSpaceMonitorFollowsDatabaseChanges(t *testing.T) {
	db := newAIWorkSpaceMonitorTestDB(t)
	workspace := &schema.AIWorkSpace{Name: "monitored-workspace"}
	workspace.SetDirectories([]string{"/workspace/a"})
	require.NoError(t, db.Create(workspace).Error)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg := NewTestConfig(ctx,
		WithAIWorkSpaceID(int64(workspace.ID)),
		WithAIWorkSpaceMonitorDB(func() *gorm.DB { return db }),
	)
	require.True(t, cfg.StartAIWorkSpaceMonitor())
	require.False(t, cfg.StartAIWorkSpaceMonitor(), "starting twice is a no-op")
	t.Cleanup(cfg.StopAIWorkSpaceMonitor)

	waitForAIWorkSpaceTimeline(t, 2*time.Second, func() bool {
		return strings.Contains(RenderTimelineFrozenOpen(cfg.Timeline).Open, "workspace_initial")
	})
	blocks := RenderTimelineFrozenOpen(cfg.Timeline)
	require.Contains(t, blocks.Open, "/workspace/a")
	initialItems := countActiveAIWorkSpaceItems(cfg.Timeline)

	workspace.Name = "monitored-workspace-renamed"
	workspace.SetDirectories([]string{"/workspace/a", "/workspace/b"})
	require.NoError(t, db.Model(&schema.AIWorkSpace{}).Where("id = ?", workspace.ID).Updates(map[string]any{
		"name":        workspace.Name,
		"directories": workspace.Directories,
	}).Error)

	waitForAIWorkSpaceTimeline(t, 2*time.Second, func() bool {
		return strings.Contains(RenderTimelineFrozenOpen(cfg.Timeline).Open, "/workspace/b")
	})
	blocks = RenderTimelineFrozenOpen(cfg.Timeline)
	require.Contains(t, blocks.Open, "workspace_delta")
	require.Contains(t, blocks.Open, "renamed_from: monitored-workspace")
	require.Greater(t, countActiveAIWorkSpaceItems(cfg.Timeline), initialItems)

	// A duplicate wakeup that observes the same row must not append another mutation.
	stableItems := countActiveAIWorkSpaceItems(cfg.Timeline)
	time.Sleep(50 * time.Millisecond)
	require.Equal(t, stableItems, countActiveAIWorkSpaceItems(cfg.Timeline))

	require.NoError(t, db.Unscoped().Delete(&schema.AIWorkSpace{}, workspace.ID).Error)
	waitForAIWorkSpaceTimeline(t, 2*time.Second, func() bool {
		return strings.Contains(RenderTimelineFrozenOpen(cfg.Timeline).Open, "TOMBSTONE")
	})
	require.Nil(t, cfg.Timeline.CurrentAIWorkSpaceSnapshot())
}

func TestAIWorkSpaceMonitorStopsWithConfigContext(t *testing.T) {
	db := newAIWorkSpaceMonitorTestDB(t)
	workspace := &schema.AIWorkSpace{Name: "stoppable-workspace"}
	workspace.SetDirectories([]string{"/workspace/a"})
	require.NoError(t, db.Create(workspace).Error)

	ctx, cancel := context.WithCancel(context.Background())
	cfg := NewTestConfig(ctx,
		WithAIWorkSpaceID(int64(workspace.ID)),
		WithAIWorkSpaceMonitorDB(func() *gorm.DB { return db }),
	)
	require.True(t, cfg.StartAIWorkSpaceMonitor())
	waitForAIWorkSpaceTimeline(t, 2*time.Second, func() bool {
		return strings.Contains(RenderTimelineFrozenOpen(cfg.Timeline).Open, "workspace_initial")
	})

	cancel()
	cfg.StopAIWorkSpaceMonitor()

	workspace.SetDirectories([]string{"/workspace/after-stop"})
	require.NoError(t, db.Model(&schema.AIWorkSpace{}).Where("id = ?", workspace.ID).Updates(map[string]any{
		"directories": workspace.Directories,
	}).Error)
	time.Sleep(50 * time.Millisecond)
	require.NotContains(t, RenderTimelineFrozenOpen(cfg.Timeline).Open, "/workspace/after-stop")
}

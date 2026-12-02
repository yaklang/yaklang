package aireact

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

func TestNewReActStartsAIWorkSpaceMonitor(t *testing.T) {
	db, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "react-workspace-monitor.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.AIWorkSpace{}).Error)

	workspace := &schema.AIWorkSpace{Name: "react-monitor-workspace"}
	workspace.SetDirectories([]string{"/workspace/a"})
	require.NoError(t, db.Create(workspace).Error)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	react, err := NewReAct(
		aicommon.WithContext(ctx),
		aicommon.WithAIWorkSpaceID(int64(workspace.ID)),
		aicommon.WithAIWorkSpaceMonitorDB(func() *gorm.DB { return db }),
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisableMemoryTriage(true),
		aicommon.WithDisableToolUse(true),
		aicommon.WithDisallowMCPServers(true),
	)
	require.NoError(t, err)
	t.Cleanup(func() {
		if cfg, ok := react.GetConfig().(*aicommon.Config); ok {
			cfg.StopAIWorkSpaceMonitor()
		}
	})

	wait := func(condition func() bool) {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if condition() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("timed out waiting for workspace Timeline state")
	}
	cfg := react.GetConfig().(*aicommon.Config)
	wait(func() bool {
		return strings.Contains(aicommon.RenderTimelineFrozenOpen(cfg.Timeline).Open, "workspace_initial")
	})

	workspace.SetDirectories([]string{"/workspace/a", "/workspace/b"})
	require.NoError(t, db.Model(&schema.AIWorkSpace{}).Where("id = ?", workspace.ID).Updates(map[string]any{
		"directories": workspace.Directories,
	}).Error)
	wait(func() bool {
		return strings.Contains(aicommon.RenderTimelineFrozenOpen(cfg.Timeline).Open, "/workspace/b")
	})
}

func TestNewReActBindsDefaultAIWorkSpace(t *testing.T) {
	db, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "react-default-workspace.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.AIWorkSpace{}).Error)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	react, err := NewReAct(
		aicommon.WithContext(ctx),
		aicommon.WithPersistentSessionId("default-workspace-session"),
		aicommon.WithAIWorkSpaceMonitorDB(func() *gorm.DB { return db }),
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisableMemoryTriage(true),
		aicommon.WithDisableToolUse(true),
		aicommon.WithDisallowMCPServers(true),
	)
	require.NoError(t, err)
	t.Cleanup(func() {
		if cfg, ok := react.GetConfig().(*aicommon.Config); ok {
			cfg.StopAIWorkSpaceMonitor()
		}
	})

	cfg := react.GetConfig().(*aicommon.Config)
	require.Greater(t, cfg.GetAIWorkSpaceID(), int64(0))
	workspace, err := yakit.GetAIWorkSpaceByID(db, cfg.GetAIWorkSpaceID())
	require.NoError(t, err)
	require.Equal(t, yakit.DefaultAIWorkSpaceName, workspace.Name)
	expectedDir := filepath.Join(consts.GetDefaultYakitBaseDir(), yakit.DefaultAIWorkSpaceDirName)
	require.Equal(t, []string{expectedDir}, workspace.GetDirectories())

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(aicommon.RenderTimelineFrozenOpen(cfg.Timeline).Open, expectedDir) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("default workspace did not enter the session Timeline")
}

package sessionruntime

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
	"github.com/yaklang/yaklang/common/ai/aid/aimem"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestResolveSessionStartParamsKeepsAIWorkSpaceBindingWithoutCachedConfig(t *testing.T) {
	db, err := consts.CreateProjectDatabase(filepath.Join(t.TempDir(), "workspace-resolve.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	_, err = yakit.CreateOrUpdateAISessionMetaStartParams(db, "workspace-resolve", &ypb.AIStartParams{
		TimelineSessionID: "workspace-resolve",
		WorkSpaceId:       11,
	})
	require.NoError(t, err)

	resolved, err := ResolveSessionStartParams(db, "workspace-resolve", &ypb.AIStartParams{WorkSpaceId: 22}, false)
	require.NoError(t, err)
	require.EqualValues(t, 11, resolved.GetWorkSpaceId(),
		"workspace identity must remain sticky even when cached config is not preferred")
}

func TestReActSessionRuntimeProvidesProfileDBToWorkspaceMonitor(t *testing.T) {
	projectDB, err := consts.CreateProjectDatabase(filepath.Join(t.TempDir(), "workspace-runtime-project.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projectDB.Close() })

	profileDB, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "workspace-runtime-profile.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = profileDB.Close() })
	require.NoError(t, profileDB.AutoMigrate(&schema.AIWorkSpace{}).Error)

	workspace := &schema.AIWorkSpace{Name: "runtime-monitor-workspace"}
	workspace.SetDirectories([]string{"/runtime/a"})
	require.NoError(t, profileDB.Create(workspace).Error)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	runtime := New(func() *gorm.DB { return projectDB }, WithProfileDatabase(func() *gorm.DB { return profileDB })).(*reActSessionRuntime)
	options := []aicommon.ConfigOption{
		aicommon.WithMemoryTriage(aimem.NewMockMemoryTriage()),
		aicommon.WithDisallowMCPServers(true),
		aicommon.WithDisableSessionTitleGeneration(true),
		aicommon.WithDisableIntentRecognition(true),
		aicommon.WithDisablePerception(true),
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithGenerateReport(false),
		aicommon.WithDisableDynamicPlanning(true),
		aicommon.WithPeriodicVerificationInterval(0),
		aicommon.WithDisableIncreaseIteration(true),
		aicommon.WithDisableToolUse(true),
	}
	connection, err := runtime.connectWithOptions(ctx, ConnectRequest{StartParams: &ypb.AIStartParams{
		TimelineSessionID:    "runtime-ai-workspace-monitor",
		WorkSpaceId:          int64(workspace.ID),
		DisableAISearchForge: true,
	}}, nil, false, options...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = connection.Close() })

	cfg := connection.(*reActConnection).react.GetConfig().(*aicommon.Config)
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
	wait(func() bool {
		return strings.Contains(aicommon.RenderTimelineFrozenOpen(cfg.Timeline).Open, "workspace_initial")
	})

	workspace.SetDirectories([]string{"/runtime/a", "/runtime/b"})
	require.NoError(t, profileDB.Model(&schema.AIWorkSpace{}).Where("id = ?", workspace.ID).Updates(map[string]any{
		"directories": workspace.Directories,
	}).Error)
	wait(func() bool {
		return strings.Contains(aicommon.RenderTimelineFrozenOpen(cfg.Timeline).Open, "/runtime/b")
	})
}

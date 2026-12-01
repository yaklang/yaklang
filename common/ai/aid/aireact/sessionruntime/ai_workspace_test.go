package sessionruntime

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aimem"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestReActSessionRuntimeNotifiesBoundAIWorkSpace(t *testing.T) {
	db, err := consts.CreateProjectDatabase(filepath.Join(t.TempDir(), "workspace-runtime.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	runtime := New(func() *gorm.DB { return db }).(*reActSessionRuntime)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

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
		aicommon.WithAIWorkSpaceSnapshot(&aicommon.AIWorkSpaceSnapshot{
			ID:          42,
			Name:        "runtime-workspace",
			Directories: []string{"/runtime/a"},
			Revision:    1,
		}),
	}
	const sessionID = "runtime-ai-workspace"
	params := &ypb.AIStartParams{
		TimelineSessionID:    sessionID,
		WorkSpaceId:          42,
		DisableAISearchForge: true,
	}
	connection, err := runtime.connectWithOptions(ctx, ConnectRequest{StartParams: params}, nil, false, options...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = connection.Close() })

	react := connection.(*reActConnection).react
	cfg := react.GetConfig().(*aicommon.Config)
	require.EqualValues(t, 42, cfg.GetAIWorkSpaceID())
	blocks := aicommon.RenderTimelineFrozenOpen(cfg.Timeline)
	require.Contains(t, blocks.Open, "workspace_initial")
	require.Contains(t, blocks.Open, "/runtime/a")

	changed := runtime.NotifyAIWorkSpaceUpdated(42, &aicommon.AIWorkSpaceSnapshot{
		ID:          42,
		Name:        "runtime-workspace",
		Directories: []string{"/runtime/a", "/runtime/b"},
		Revision:    2,
	})
	require.Equal(t, 1, changed)
	blocks = aicommon.RenderTimelineFrozenOpen(cfg.Timeline)
	require.Contains(t, blocks.Open, "workspace_delta")
	require.Contains(t, blocks.Open, "/runtime/b")

	require.Zero(t, runtime.NotifyAIWorkSpaceUpdated(99, &aicommon.AIWorkSpaceSnapshot{
		ID: 99, Name: "other", Directories: []string{"/other"},
	}), "sessions bound to another workspace are not touched")

}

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

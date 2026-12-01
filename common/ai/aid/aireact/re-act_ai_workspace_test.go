package aireact

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
)

func TestReActApplyAIWorkSpaceUpdateUsesTimelineDelta(t *testing.T) {
	cfg := aicommon.NewConfig(context.Background(),
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisableMemoryTriage(true),
		aicommon.WithDisableToolUse(true),
		aicommon.WithAIWorkSpaceSnapshot(&aicommon.AIWorkSpaceSnapshot{
			ID:          12,
			Name:        "react-workspace",
			Directories: []string{"/a"},
			Revision:    1,
		}),
	)
	require.EqualValues(t, 12, cfg.GetAIWorkSpaceID())
	require.True(t, cfg.InitializeAIWorkSpaceContext())
	react := &ReAct{config: cfg}

	blocks := aicommon.RenderTimelineFrozenOpen(cfg.Timeline)
	require.Contains(t, blocks.Open, "workspace_initial")
	require.Contains(t, blocks.Open, "/a")

	require.True(t, react.ApplyAIWorkSpaceUpdate(12, &aicommon.AIWorkSpaceSnapshot{
		ID:          12,
		Name:        "react-workspace",
		Directories: []string{"/a", "/b"},
		Revision:    2,
	}))
	blocks = aicommon.RenderTimelineFrozenOpen(cfg.Timeline)
	require.Contains(t, blocks.Open, "workspace_delta")
	require.Contains(t, blocks.Open, "/b")

	require.False(t, react.ApplyAIWorkSpaceUpdate(99, &aicommon.AIWorkSpaceSnapshot{
		ID: 99, Name: "other", Directories: []string{"/other"},
	}), "a running ReAct must ignore another workspace identity")

	require.True(t, react.ApplyAIWorkSpaceUpdate(12, nil))
	blocks = aicommon.RenderTimelineFrozenOpen(cfg.Timeline)
	require.Contains(t, blocks.Open, "TOMBSTONE")
}

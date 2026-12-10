package aicommon

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestApplyCompressionSelection_UsesActiveLiveConfigWhenPersistedTurnCanceled(t *testing.T) {
	timeline := NewTimeline(nil, nil)

	turn1Ctx, cancelTurn1 := context.WithCancel(context.Background())
	turn1Cfg := NewConfig(turn1Ctx)
	timeline.SoftBindConfig(turn1Cfg, nil)
	require.True(t, timeline.RegisterSessionMemoryCallbackOnce("memory.persist", func(TimelineMemoryEvent) {}))

	// Turn 1 finishes and its context is canceled, while the session Timeline is reused by Turn 2.
	cancelTurn1()

	turn2Ctx, cancelTurn2 := context.WithCancel(context.Background())
	defer cancelTurn2()
	turn2Cfg := NewConfig(turn2Ctx)
	timeline.SoftBindConfig(turn2Cfg, nil)

	timeline.PushText(1, "turn 1 item")
	timeline.PushText(2, "turn 2 item")
	through, ids := timeline.CompressionBoundary()
	require.Equal(t, []int64{1, 2}, ids)

	// Should pick Turn 2's live config rather than Turn 1's stale canceled persistenceConfig.
	require.Same(t, turn2Cfg, timeline.compressionCallerConfig())

	res, err := timeline.ApplyCompressionSelection(&TimelineCompressionSelection{
		ThroughID:   &through,
		ObservedIDs: ids,
		RetainedIDs: []int64{2},
		Summary:     "turn 1 summarized",
	}, "")
	require.NoError(t, err)
	require.NotNil(t, res)
}

func TestCompressionCallerConfig_KeepsLivePersistedOwnerOverCanceledNestedConfig(t *testing.T) {
	timeline := NewTimeline(nil, nil)

	ownerCtx, cancelOwner := context.WithCancel(context.Background())
	defer cancelOwner()
	ownerCfg := NewConfig(ownerCtx)
	timeline.SoftBindConfig(ownerCfg, nil)
	require.True(t, timeline.RegisterSessionMemoryCallbackOnce("memory.persist", func(TimelineMemoryEvent) {}))

	nestedCtx, cancelNested := context.WithCancel(context.Background())
	cancelNested()
	nestedCfg := NewConfig(nestedCtx)
	timeline.SoftBindConfig(nestedCfg, nil)

	// Original design preserved: live owning persistenceConfig wins over shorter canceled nested config.
	require.Same(t, ownerCfg, timeline.compressionCallerConfig())
}

func TestApplyCompressionSelection_ReturnsCanceledWhenBothPersistedAndActiveCanceled(t *testing.T) {
	timeline := NewTimeline(nil, nil)

	turn1Ctx, cancelTurn1 := context.WithCancel(context.Background())
	turn1Cfg := NewConfig(turn1Ctx)
	timeline.SoftBindConfig(turn1Cfg, nil)
	require.True(t, timeline.RegisterSessionMemoryCallbackOnce("memory.persist", func(TimelineMemoryEvent) {}))
	cancelTurn1()

	turn2Ctx, cancelTurn2 := context.WithCancel(context.Background())
	turn2Cfg := NewConfig(turn2Ctx)
	timeline.SoftBindConfig(turn2Cfg, nil)
	cancelTurn2()

	timeline.PushText(1, "item")
	through, ids := timeline.CompressionBoundary()

	_, err := timeline.ApplyCompressionSelection(&TimelineCompressionSelection{
		ThroughID:   &through,
		ObservedIDs: ids,
		RetainedIDs: ids,
		Summary:     "should fail",
	}, "")
	require.ErrorIs(t, err, context.Canceled)
}

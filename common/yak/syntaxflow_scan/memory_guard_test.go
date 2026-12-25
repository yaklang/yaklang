package syntaxflow_scan

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func newTestScanMemoryGuard(managed *uint64, now *time.Time, reclaims *int) *scanMemoryGuard {
	return &scanMemoryGuard{
		interval:             time.Second,
		warning:              100,
		critical:             200,
		criticalSamples:      2,
		sampler:              func() uint64 { return *managed },
		reclaim:              func() { *reclaims++ },
		now:                  func() time.Time { return *now },
		emergencyCooldown:    time.Second,
		escalationGrace:      2 * time.Second,
		reclaimCooldown:      10 * time.Second,
		predictionWindow:     10 * time.Second,
		minGrowthBytesPerSec: 1 << 30,
		active:               make(map[uint64]*guardedScanRule),
		stopCh:               make(chan struct{}),
		doneCh:               make(chan struct{}),
	}
}

func TestScanMemoryGuardWarningReclaimsOncePerCooldown(t *testing.T) {
	managed := uint64(150)
	now := time.Unix(1000, 0)
	reclaims := 0
	guard := newTestScanMemoryGuard(&managed, &now, &reclaims)

	guard.check(now)
	require.Equal(t, 1, reclaims)
	_, warnings, _ := guard.stats()
	require.Equal(t, 1, warnings)

	// Within the cooldown the guard must not trigger repeated GC storms.
	now = now.Add(time.Second)
	guard.check(now)
	require.Equal(t, 1, reclaims)

	// After the cooldown another high sample reclaims again.
	now = now.Add(10 * time.Second)
	guard.check(now)
	require.Equal(t, 2, reclaims)

	// Below the warning threshold nothing happens.
	managed = 50
	now = now.Add(20 * time.Second)
	guard.check(now)
	require.Equal(t, 2, reclaims)
}

func TestScanMemoryGuardCriticalNeedsConsecutiveSamplesAndKeepsVictim(t *testing.T) {
	managed := uint64(50)
	now := time.Unix(1000, 0)
	reclaims := 0
	guard := newTestScanMemoryGuard(&managed, &now, &reclaims)

	ctx1, cancel1 := context.WithCancelCause(context.Background())
	defer cancel1(nil)
	ctx2, cancel2 := context.WithCancelCause(context.Background())
	defer cancel2(nil)
	ctx3, cancel3 := context.WithCancelCause(context.Background())
	defer cancel3(nil)

	untrack1 := guard.Track(cancel1, "prog", "rule-1")
	untrack2 := guard.Track(cancel2, "prog", "rule-2")
	untrack3 := guard.Track(cancel3, "prog", "rule-3")
	defer untrack1()
	defer untrack2()
	defer untrack3()

	// An untracked rule must never be selected even though it was started first.
	ctxDone, cancelDone := context.WithCancelCause(context.Background())
	defer cancelDone(nil)
	untrackDone := guard.Track(cancelDone, "prog", "rule-done")
	untrackDone()

	// One critical sample is debounced: no rule is cancelled yet.
	managed = 250
	guard.check(now)
	require.NoError(t, context.Cause(ctx1))

	// A second consecutive critical sample cancels the oldest active rule.
	now = now.Add(500 * time.Millisecond)
	guard.check(now)
	require.ErrorIs(t, context.Cause(ctx1), errScanMemoryPressure)
	require.NoError(t, context.Cause(ctx2))
	require.NoError(t, context.Cause(ctx3))
	require.NoError(t, context.Cause(ctxDone))
	cancels, _, escalations := guard.stats()
	require.Equal(t, 1, cancels)
	require.Zero(t, escalations)

	// The victim remains tracked. While inside the grace window the guard
	// waits instead of immediately cancelling another rule.
	now = now.Add(500 * time.Millisecond)
	guard.check(now)
	require.NoError(t, context.Cause(ctx2))

	// If memory stays critical past the grace period, escalation cancels all
	// remaining active rules and reports it to the scan.
	escalated := false
	guard.onEscalate = func() { escalated = true }
	now = now.Add(2 * time.Second)
	guard.check(now)
	require.ErrorIs(t, context.Cause(ctx2), errScanMemoryPressure)
	require.ErrorIs(t, context.Cause(ctx3), errScanMemoryPressure)
	require.ErrorIs(t, context.Cause(ctx1), errScanMemoryPressure, "victim stays cancelled with the original cause")
	require.True(t, escalated)
	require.True(t, guard.Escalated())

	cancels, _, escalations = guard.stats()
	require.Equal(t, 3, cancels)
	require.Equal(t, 1, escalations)
}

func TestScanMemoryGuardPredictsCriticalFromGrowthRate(t *testing.T) {
	managed := uint64(105)
	now := time.Unix(1000, 0)
	reclaims := 0
	guard := newTestScanMemoryGuard(&managed, &now, &reclaims)
	// 10 bytes/s would cross critical=200 in 10s from 115.
	guard.minGrowthBytesPerSec = 5

	ctx1, cancel1 := context.WithCancelCause(context.Background())
	defer cancel1(nil)
	untrack := guard.Track(cancel1, "prog", "growing-rule")
	defer untrack()

	guard.check(now)
	now = now.Add(time.Second)
	managed = 115
	guard.check(now)
	require.NoError(t, context.Cause(ctx1), "first predicted-critical sample is debounced")

	now = now.Add(time.Second)
	managed = 125
	guard.check(now)
	require.ErrorIs(t, context.Cause(ctx1), errScanMemoryPressure)
	cancels, _, _ := guard.stats()
	require.Equal(t, 1, cancels)
}

func TestScanMemoryGuardBelowWarningResetsCriticalStreak(t *testing.T) {
	managed := uint64(250)
	now := time.Unix(1000, 0)
	reclaims := 0
	guard := newTestScanMemoryGuard(&managed, &now, &reclaims)

	ctx1, cancel1 := context.WithCancelCause(context.Background())
	defer cancel1(nil)
	untrack := guard.Track(cancel1, "prog", "rule-1")
	defer untrack()

	guard.check(now)
	require.NoError(t, context.Cause(ctx1))

	// A recovery sample resets debounce before another critical sample.
	now = now.Add(500 * time.Millisecond)
	managed = 50
	guard.check(now)
	now = now.Add(500 * time.Millisecond)
	managed = 250
	guard.check(now)
	require.NoError(t, context.Cause(ctx1))
	now = now.Add(500 * time.Millisecond)
	guard.check(now)
	require.ErrorIs(t, context.Cause(ctx1), errScanMemoryPressure)
}

func TestScanMemoryGuardTrackAfterEscalationCancelsImmediately(t *testing.T) {
	managed := uint64(250)
	now := time.Unix(1000, 0)
	reclaims := 0
	guard := newTestScanMemoryGuard(&managed, &now, &reclaims)

	victimCtx, cancelVictim := context.WithCancelCause(context.Background())
	defer cancelVictim(nil)
	untrackVictim := guard.Track(cancelVictim, "prog", "victim")
	defer untrackVictim()

	guard.check(now)
	guard.check(now.Add(500 * time.Millisecond))
	require.ErrorIs(t, context.Cause(victimCtx), errScanMemoryPressure)
	guard.check(now.Add(3 * time.Second))
	require.True(t, guard.Escalated())

	lateCtx, cancelLate := context.WithCancelCause(context.Background())
	defer cancelLate(nil)
	untrackLate := guard.Track(cancelLate, "prog", "late-rule")
	defer untrackLate()

	require.ErrorIs(t, context.Cause(lateCtx), errScanMemoryPressure,
		"a rule registered after escalation must be cancelled immediately")
	guard.mu.Lock()
	active := len(guard.active)
	guard.mu.Unlock()
	require.Equal(t, 1, active, "late registration must not join the active set")
}

func TestScanMemoryGuardStartStop(t *testing.T) {
	managed := uint64(0)
	now := time.Unix(1000, 0)
	reclaims := 0
	guard := newTestScanMemoryGuard(&managed, &now, &reclaims)
	guard.interval = time.Millisecond

	guard.Start()
	guard.Start()
	guard.Stop()
	guard.Stop()
}

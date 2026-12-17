package syntaxflow_scan

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func newTestScanMemoryGuard(managed *uint64, now *time.Time, reclaims *int) *scanMemoryGuard {
	return &scanMemoryGuard{
		interval:          time.Second,
		warning:           100,
		critical:          200,
		sampler:           func() uint64 { return *managed },
		reclaim:           func() { *reclaims++ },
		now:               func() time.Time { return *now },
		emergencyCooldown: time.Second,
		reclaimCooldown:   10 * time.Second,
		active:            make(map[uint64]*guardedScanRule),
		stopCh:            make(chan struct{}),
		doneCh:            make(chan struct{}),
	}
}

func TestScanMemoryGuardWarningReclaimsOncePerCooldown(t *testing.T) {
	managed := uint64(150)
	now := time.Unix(1000, 0)
	reclaims := 0
	guard := newTestScanMemoryGuard(&managed, &now, &reclaims)

	guard.check(now)
	require.Equal(t, 1, reclaims)
	_, warnings := guard.stats()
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

func TestScanMemoryGuardCriticalCancelsOldestActiveRule(t *testing.T) {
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

	managed = 250
	guard.check(now)
	require.ErrorIs(t, context.Cause(ctx1), errScanMemoryPressure)
	require.NoError(t, context.Cause(ctx2))
	require.NoError(t, context.Cause(ctx3))
	require.NoError(t, context.Cause(ctxDone))

	// One cancellation per cooldown; a second rule is not aborted until the
	// cooldown elapses and memory is still critical.
	now = now.Add(500 * time.Millisecond)
	guard.check(now)
	require.NoError(t, context.Cause(ctx2))

	now = now.Add(time.Second)
	guard.check(now)
	require.ErrorIs(t, context.Cause(ctx2), errScanMemoryPressure)
	require.NoError(t, context.Cause(ctx3))

	cancels, _ := guard.stats()
	require.Equal(t, 2, cancels)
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

package dbcache

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// newClosedSaver returns a saver whose context is already cancelled and whose
// background goroutine has exited, which is the state a timed-out scan leaves
// behind: producers still call Save, no consumer remains.
func newClosedSaver(t *testing.T, ctx context.Context) *Save[int] {
	t.Helper()
	saved := make([]int, 0, 8)
	var mu sync.Mutex
	saver := NewSaveWithConfig(func(items []int) error {
		mu.Lock()
		saved = append(saved, items...)
		mu.Unlock()
		return nil
	}, NewConfig(
		WithName("drop-accounting-test"),
		WithContext(ctx),
		WithInitialBufferSize(16),
		WithSaveSize(1000),
		WithSaveTimeout(time.Hour),
	))
	require.NotNil(t, saver)
	require.NoError(t, saver.Close())
	return saver
}

func TestSaveAfterCloseDropsWithoutPanicking(t *testing.T) {
	saver := newClosedSaver(t, context.Background())

	require.NotPanics(t, func() {
		for i := 0; i < 100; i++ {
			saver.Save(i)
		}
	})

	stats := saver.Stats()
	require.EqualValues(t, 100, stats.Dropped, "every rejected item must be counted")
	require.Zero(t, stats.Pending, "rejected items were never queued, so Pending stays zero")
}

func TestSaveDropLogIsRateLimited(t *testing.T) {
	previous := dropLogInterval
	dropLogInterval = 5 * time.Millisecond
	t.Cleanup(func() { dropLogInterval = previous })

	saver := newClosedSaver(t, context.Background())

	const drops = 500
	for i := 0; i < drops; i++ {
		saver.Save(i)
	}
	stats := saver.Stats()
	require.EqualValues(t, drops, stats.Dropped)
	require.EqualValues(t, 1, stats.DropLogEvents,
		"500 drops inside one interval must produce one log line, not 500")

	time.Sleep(2 * dropLogInterval)
	saver.Save(drops)
	stats = saver.Stats()
	require.EqualValues(t, drops+1, stats.Dropped)
	require.EqualValues(t, 2, stats.DropLogEvents, "the next interval admits one more line")

	require.Contains(t, stats.String(), "dropped=501")
	require.Contains(t, stats.String(), "drop_logs=2")
}

func TestSaveWhileCancelledDropsWithoutBlocking(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	saver := NewSaveWithConfig(func(items []int) error { return nil }, NewConfig(
		WithName("drop-cancel-test"),
		WithContext(ctx),
		WithInitialBufferSize(16),
		WithSaveSize(1000),
		WithSaveTimeout(time.Hour),
	))
	require.NotNil(t, saver)
	cancel()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 1000; i++ {
			saver.Save(i)
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Save blocked after the saver context was cancelled")
	}
	require.NoError(t, saver.Close())
	require.EqualValues(t, 1000, saver.Stats().Dropped)
	require.Zero(t, saver.Stats().Pending)
}

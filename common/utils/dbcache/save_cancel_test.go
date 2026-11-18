package dbcache

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestSaveAfterContextCancelDoesNotBlock covers a deadlock that stalled any
// scan rule which exceeded its budget. The saver derives its worker context
// from the caller's rule context. Cancelling that context stops both the batch
// goroutine and the buffer reader, but the buffer's input channel stays open
// and holding no free slot, so a Save that still blocks for backpressure waits
// forever. The rule's result-saving walk runs after cancellation, so the hang
// was reachable from the production timeout path, not only from a test.
func TestSaveAfterContextCancelDoesNotBlock(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	saved := make(chan int, 64)
	saver := NewSave(func(items []int) error {
		for _, item := range items {
			saved <- item
		}
		return nil
	},
		WithContext(ctx),
		WithInitialBufferSize(1),
		WithSaveSize(1),
	)
	require.NotNil(t, saver)

	// Cancel first, then let the worker observe it. Saving through a saver
	// whose context is already done is exactly the timeout-path order.
	cancel()
	t.Cleanup(func() { _ = saver.Close() })

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 1000; i++ {
			saver.Save(i)
		}
	}()

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Save blocked after the saver context was cancelled")
	}
}

// TestSaveKeepsBlockingBackpressureWhileRunning makes sure the cancellation
// escape hatch did not turn the queue into a silent dropper: with a live
// context every item still reaches the save callback.
func TestSaveKeepsBlockingBackpressureWhileRunning(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var got int
	saver := NewSave(func(items []int) error {
		got += len(items)
		return nil
	},
		WithContext(ctx),
		WithInitialBufferSize(1),
		WithSaveSize(4),
	)
	require.NotNil(t, saver)

	const total = 500
	for i := 0; i < total; i++ {
		saver.Save(i)
	}
	require.NoError(t, saver.Close())
	require.Equal(t, total, got, "every item must reach the save callback while the saver runs")
}

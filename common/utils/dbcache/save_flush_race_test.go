package dbcache

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestFlushAfterWorkerExitReturns guards the shutdown race where the buffer is
// closed (so processBuffer exits) before Close cancels the context. Flush used
// to wait forever for a flush receiver that no longer existed.
func TestFlushAfterWorkerExitReturns(t *testing.T) {
	saver := NewSave(func(items []int) error { return nil })
	saver.buffer.Close()
	select {
	case <-saver.done:
	case <-time.After(5 * time.Second):
		t.Fatal("processBuffer did not exit after buffer close")
	}
	done := make(chan error, 1)
	go func() { done <- saver.Flush() }()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("Flush blocked after processBuffer exited")
	}
	saver.cancel()
}

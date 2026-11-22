package dbcache_test

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/dbcache"
)

// A suspended saver must not start a background batch on its own: during the
// final SaveToDatabase sequence the caller holds the SQLite write lock, and a
// timer batch that started inside that window is what aborted the flush with
// "database is locked". Flush still drains, because it runs in the saver
// goroutine and cannot overlap another batch.
func TestSuspendSaverStopsTimerSavesAndFlushStillDrains(t *testing.T) {
	var mu sync.Mutex
	var saved atomic.Int64
	batchCalls := atomic.Int64{}

	saver := dbcache.NewSave(func(items []int) error {
		batchCalls.Add(1)
		for range items {
			saved.Add(1)
		}
		return nil
	}, dbcache.WithSaveTimeout(10*time.Millisecond), dbcache.WithSaveSize(1000))

	saver.SuspendSaver()
	for i := 0; i < 25; i++ {
		saver.Save(i)
	}
	time.Sleep(150 * time.Millisecond)

	mu.Lock()
	got := saved.Load()
	calls := batchCalls.Load()
	mu.Unlock()
	require.Zero(t, got, "suspended saver must not save on the timer")
	require.Zero(t, calls)

	saver.ResumeSaver()
	require.NoError(t, saver.Flush())
	require.EqualValues(t, 25, saved.Load(), "flush must drain everything buffered while suspended")

	saver.Close()
}

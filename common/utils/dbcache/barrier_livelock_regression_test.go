package dbcache

import (
	"context"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils"
)

type barrierTestItem struct {
	id int64
}

func (i *barrierTestItem) GetId() int64   { return i.id }
func (i *barrierTestItem) SetId(id int64) { i.id = id }

// TestSaveIdleFlushDoesNotReallocateBatchSlice reproduces the CPU/GC storm from
// yaklang#5648: when Barrier polls Save.Flush() on an empty saver configured
// with largeProjectInstructionSave (16384), clearBatch() reallocated two
// 16384-element slices (256 KiB) per call (~256 MB/s at 1ms intervals).
func TestSaveIdleFlushDoesNotReallocateBatchSlice(t *testing.T) {
	saver := NewSave(
		func([]*barrierTestItem) error { return nil },
		WithSaveSize(16384),
		WithSaveTimeout(time.Hour),
		WithName("idle-flush-alloc-test"),
	)
	t.Cleanup(func() {
		_ = saver.Close()
	})

	// Warm up one empty flush.
	require.NoError(t, saver.Flush())

	const rounds = 64
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for i := 0; i < rounds; i++ {
		require.NoError(t, saver.Flush())
	}
	runtime.ReadMemStats(&after)

	bytesPerFlush := float64(after.TotalAlloc-before.TotalAlloc) / rounds
	require.Less(t, bytesPerFlush, 4096.0,
		"idle Save.Flush() must not reallocate empty saveSize slices (allocated %.0f B/flush)", bytesPerFlush)
}

// TestCacheCancelledEnqueueRejectsAndBalancesPending reproduces the silent drop
// accounting leak from yaklang#5648: when enqueuePersist cannot deliver a
// request into marshalPipe (e.g. context canceled), it must return false so
// ResidencyCache calls RejectPersist instead of permanently leaking PendingCount.
func TestCacheCancelledEnqueueRejectsAndBalancesPending(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var settled atomic.Int64
	cache := NewCache[*barrierTestItem, int64](
		0, 0,
		func(item *barrierTestItem, _ utils.EvictionReason) (int64, error) {
			return item.id, nil
		},
		func(items []int64) error { return nil },
		nil,
		WithContext(ctx),
		WithSaveSize(16),
		WithSaveTimeout(time.Hour),
	)
	cache.SetSettlementCallback(func(key int64, generation uint64, outcome PersistOutcome) {
		settled.Add(1)
	})
	t.Cleanup(func() {
		cancel()
		cache.CloseWithoutSave()
	})

	cache.Set(&barrierTestItem{id: 1})
	cache.Set(&barrierTestItem{id: 2})

	cancel()
	cache.MarkDirtyAsync([]int64{1, 2}, utils.EvictionReasonCapacityReached)

	require.Zero(t, cache.resident.PendingCount(),
		"failed enqueue into canceled marshalPipe must reject and roll back PendingCount")
	require.Equal(t, int64(2), settled.Load(),
		"every rejected item must emit a terminal settlement callback")
}

// TestCacheBarrierExitsPromptlyOnContextCancel reproduces the infinite spin in
// Cache.Barrier() when items remain pending after context cancellation.
func TestCacheBarrierExitsPromptlyOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	enteredSave := make(chan struct{})
	releaseSave := make(chan struct{})
	var enterOnce, releaseOnce sync.Once
	t.Cleanup(func() {
		cancel()
		releaseOnce.Do(func() { close(releaseSave) })
	})

	cache := NewCache[*barrierTestItem, int64](
		0, 0,
		func(item *barrierTestItem, _ utils.EvictionReason) (int64, error) {
			return item.id, nil
		},
		func(items []int64) error {
			enterOnce.Do(func() { close(enteredSave) })
			<-releaseSave
			return nil
		},
		nil,
		WithContext(ctx),
		WithSaveSize(1),
		WithSaveTimeout(10*time.Millisecond),
		WithMarshalLimit(2),
	)
	t.Cleanup(func() {
		releaseOnce.Do(func() { close(releaseSave) })
		cache.CloseWithoutSave()
	})

	ids := make([]int64, 16)
	for i := range ids {
		ids[i] = int64(i + 1)
		cache.Set(&barrierTestItem{id: ids[i]})
	}
	cache.MarkDirtyAsync(ids, utils.EvictionReasonCapacityReached)

	select {
	case <-enteredSave:
	case <-time.After(3 * time.Second):
		t.Fatal("save callback was not entered")
	}

	barrierDone := make(chan error, 1)
	go func() {
		barrierDone <- cache.Barrier()
	}()

	cancel()

	select {
	case err := <-barrierDone:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(2 * time.Second):
		t.Fatal("Cache.Barrier() hung after context cancellation")
	}
}

// TestCacheFlushKeysAndCloseExitOnContextCancel verifies FlushKeys and Close do
// not hang when the cache context is canceled while writes are blocked.
func TestCacheFlushKeysAndCloseExitOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	enteredSave := make(chan struct{})
	releaseSave := make(chan struct{})
	var enterOnce, releaseOnce sync.Once
	t.Cleanup(func() {
		cancel()
		releaseOnce.Do(func() { close(releaseSave) })
	})

	cache := NewCache[*barrierTestItem, int64](
		0, 0,
		func(item *barrierTestItem, _ utils.EvictionReason) (int64, error) {
			return item.id, nil
		},
		func(items []int64) error {
			enterOnce.Do(func() { close(enteredSave) })
			<-releaseSave
			return nil
		},
		nil,
		WithContext(ctx),
		WithSaveSize(1),
		WithSaveTimeout(10*time.Millisecond),
		WithMarshalLimit(2),
	)

	cache.Set(&barrierTestItem{id: 1})
	cache.Set(&barrierTestItem{id: 2})
	cache.Set(&barrierTestItem{id: 3})

	flushDone := make(chan struct{})
	go func() {
		cache.FlushKeys([]int64{1, 2, 3}, utils.EvictionReasonCapacityReached)
		close(flushDone)
	}()

	select {
	case <-enteredSave:
	case <-time.After(3 * time.Second):
		t.Fatal("save callback was not entered")
	}

	cancel()

	select {
	case <-flushDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Cache.FlushKeys() hung after context cancellation")
	}

	// Unblock the in-flight save callback so saver goroutine can finish cleanly,
	// then ensure Close() completes without hanging on resident.Wait() for
	// abandoned canceled requests.
	releaseOnce.Do(func() { close(releaseSave) })

	closeDone := make(chan error, 1)
	go func() {
		closeDone <- cache.Close()
	}()

	select {
	case err := <-closeDone:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(2 * time.Second):
		t.Fatal("Cache.Close() hung after context cancellation")
	}
}

// TestCacheMarkDirtyBackpressureExitsOnContextCancel verifies MarkDirty's
// persistLimit backpressure loop exits promptly when ctx is canceled.
func TestCacheMarkDirtyBackpressureExitsOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	enteredSave := make(chan struct{})
	releaseSave := make(chan struct{})
	var enterOnce, releaseOnce sync.Once
	t.Cleanup(func() {
		cancel()
		releaseOnce.Do(func() { close(releaseSave) })
	})

	cache := NewCache[*barrierTestItem, int64](
		0, 0,
		func(item *barrierTestItem, _ utils.EvictionReason) (int64, error) {
			return item.id, nil
		},
		func(items []int64) error {
			enterOnce.Do(func() { close(enteredSave) })
			<-releaseSave
			return nil
		},
		nil,
		WithContext(ctx),
		WithSaveSize(1),
		WithPersistLimit(2),
		WithSaveTimeout(10*time.Millisecond),
	)
	t.Cleanup(func() {
		releaseOnce.Do(func() { close(releaseSave) })
		cache.CloseWithoutSave()
	})

	for id := int64(1); id <= 6; id++ {
		cache.Set(&barrierTestItem{id: id})
	}
	cache.MarkDirty([]int64{1, 2, 3}, utils.EvictionReasonCapacityReached)

	select {
	case <-enteredSave:
	case <-time.After(3 * time.Second):
		t.Fatal("save callback was not entered")
	}

	markDone := make(chan struct{})
	go func() {
		cache.MarkDirty([]int64{4, 5, 6}, utils.EvictionReasonCapacityReached)
		close(markDone)
	}()

	time.Sleep(20 * time.Millisecond)
	cancel()

	select {
	case <-markDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Cache.MarkDirty() hung in persistLimit backpressure after context cancel")
	}
}

package dbcache_test

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/dbcache"
)

type closeFlushItem struct{ id int64 }

func TestResidencyCacheDeleteIfSettled(t *testing.T) {
	cache := dbcache.NewResidencyCacheWithKey[int, string](0, 0, nil, nil)
	cache.Set(1, "persisted")
	require.True(t, cache.DeleteIfSettled(1))
	_, ok := cache.GetResident(1)
	require.False(t, ok)

	cache.Set(2, "in-flight")
	requests := cache.MarkPending([]int{2}, utils.EvictionReasonCapacityReached)
	require.Len(t, requests, 1)
	_, ok = cache.SnapshotForPersist(2, requests[0].Generation)
	require.True(t, ok)
	require.False(t, cache.DeleteIfSettled(2), "an in-flight update must not be discarded")
	_, ok = cache.GetResident(2)
	require.True(t, ok)
	cache.FinishPersist(2, requests[0].Generation, true)
	_, ok = cache.GetResident(2)
	require.False(t, ok)
}

func (i *closeFlushItem) GetId() int64   { return i.id }
func (i *closeFlushItem) SetId(id int64) { i.id = id }

func TestResidencyCache(t *testing.T) {
	database := utils.NewSafeMapWithKey[int, string]()
	ttl := 80 * time.Millisecond

	var cache *dbcache.ResidencyCacheWithKey[int, string]
	cache = dbcache.NewResidencyCacheWithKey[int, string](
		ttl,
		0,
		func(key int, generation uint64, reason utils.EvictionReason) bool {
			value, ok := cache.SnapshotForPersist(key, generation)
			if ok {
				database.Set(key, value)
			}
			cache.FinishPersist(key, generation, true)
			return true
		},
		func(key int) (string, error) {
			if value, ok := database.Get(key); ok {
				return value, nil
			}
			return "", utils.Errorf("missing key")
		},
	)

	cache.Set(1, "1")
	cache.Set(2, "2")

	time.Sleep(2 * ttl)

	value1, ok := database.Get(1)
	require.True(t, ok)
	require.Equal(t, "1", value1)

	value2, ok := database.Get(2)
	require.True(t, ok)
	require.Equal(t, "2", value2)

	_, ok = cache.GetResident(1)
	require.False(t, ok)

	loaded, ok := cache.Get(1)
	require.True(t, ok)
	require.Equal(t, "1", loaded)
}

func TestResidencyCache_GetDoesNotCancelFlush(t *testing.T) {
	cache := dbcache.NewResidencyCacheWithKey[int, string](0, 0, nil, nil)
	cache.Set(1, "flush-me")
	requests := cache.MarkPending([]int{1}, utils.EvictionReasonCapacityReached)
	require.Len(t, requests, 1)
	_, ok := cache.GetResident(1)
	require.True(t, ok)
	value, ok := cache.SnapshotForPersist(1, requests[0].Generation)
	require.True(t, ok, "a read must not cancel a capacity flush")
	require.Equal(t, "flush-me", value)
	cache.FinishPersist(1, requests[0].Generation, true)
	_, ok = cache.GetResident(1)
	require.False(t, ok, "a flush queued before the read must still delete the resident entry")
}

func TestResidencyCache_GetReactivatesPendingEntry(t *testing.T) {
	database := utils.NewSafeMapWithKey[int, string]()
	ttl := 50 * time.Millisecond

	var cache *dbcache.ResidencyCacheWithKey[int, string]
	cache = dbcache.NewResidencyCacheWithKey[int, string](
		ttl,
		0,
		func(key int, generation uint64, reason utils.EvictionReason) bool {
			go func() {
				time.Sleep(40 * time.Millisecond)
				if value, ok := cache.SnapshotForPersist(key, generation); ok {
					database.Set(key, value)
				}
				cache.FinishPersist(key, generation, true)
			}()
			return true
		},
		func(key int) (string, error) {
			if value, ok := database.Get(key); ok {
				return value, nil
			}
			return "", utils.Errorf("missing key")
		},
	)

	cache.Set(1, "hot")
	time.Sleep(ttl + 10*time.Millisecond)

	value, ok := cache.Get(1)
	require.True(t, ok)
	require.Equal(t, "hot", value)

	time.Sleep(60 * time.Millisecond)
	_, ok = cache.GetResident(1)
	require.True(t, ok, "reactivated entry should stay resident after old save ack")
}

func TestResidencyCache_DeleteWithoutSave(t *testing.T) {
	database := utils.NewSafeMapWithKey[int, string]()
	ttl := 50 * time.Millisecond

	var cache *dbcache.ResidencyCacheWithKey[int, string]
	cache = dbcache.NewResidencyCacheWithKey[int, string](
		ttl,
		0,
		func(key int, generation uint64, reason utils.EvictionReason) bool {
			go func() {
				time.Sleep(40 * time.Millisecond)
				if value, ok := cache.SnapshotForPersist(key, generation); ok {
					database.Set(key, value)
				}
				cache.FinishPersist(key, generation, true)
			}()
			return true
		},
		func(key int) (string, error) {
			if value, ok := database.Get(key); ok {
				return value, nil
			}
			return "", utils.Errorf("missing key")
		},
	)

	cache.Set(1, "drop-me")
	time.Sleep(ttl + 10*time.Millisecond)
	cache.DeleteWithoutSave(1)
	time.Sleep(60 * time.Millisecond)

	_, ok := database.Get(1)
	require.False(t, ok)
	_, ok = cache.GetResident(1)
	require.False(t, ok)
}

func TestResidencyCache_WithCapacity(t *testing.T) {
	database := utils.NewSafeMapWithKey[int, string]()

	var cache *dbcache.ResidencyCacheWithKey[int, string]
	cache = dbcache.NewResidencyCacheWithKey[int, string](
		0,
		1,
		func(key int, generation uint64, reason utils.EvictionReason) bool {
			value, ok := cache.SnapshotForPersist(key, generation)
			if ok {
				database.Set(key, value)
			}
			cache.FinishPersist(key, generation, true)
			return true
		},
		func(key int) (string, error) {
			if value, ok := database.Get(key); ok {
				return value, nil
			}
			return "", utils.Errorf("missing key")
		},
	)

	cache.Set(1, "1")
	cache.Set(2, "2")

	require.Eventually(t, func() bool {
		_, ok := database.Get(1)
		return ok
	}, time.Second, 20*time.Millisecond)
}

func TestResidencyCache_DisableEnableSave(t *testing.T) {
	log.SetLevel(log.DebugLevel)
	database := utils.NewSafeMapWithKey[int, string]()
	ttl := 50 * time.Millisecond

	var cache *dbcache.ResidencyCacheWithKey[int, string]
	cache = dbcache.NewResidencyCacheWithKey[int, string](
		ttl,
		0,
		func(key int, generation uint64, reason utils.EvictionReason) bool {
			value, ok := cache.SnapshotForPersist(key, generation)
			if ok {
				database.Set(key, value)
			}
			cache.FinishPersist(key, generation, true)
			return true
		},
		func(key int) (string, error) {
			if value, ok := database.Get(key); ok {
				return value, nil
			}
			return "", utils.Errorf("missing key")
		},
	)

	cache.DisableSave()
	cache.Set(1, "keep")
	time.Sleep(2 * ttl)

	_, ok := database.Get(1)
	require.False(t, ok)
	_, ok = cache.GetResident(1)
	require.True(t, ok)

	cache.EnableSave()
	require.Eventually(t, func() bool {
		value, exists := database.Get(1)
		return exists && value == "keep"
	}, time.Second, 20*time.Millisecond)
}

func TestResidencyCache_ZeroTTLZeroMaxKeepsItemsUntilClose(t *testing.T) {
	database := utils.NewSafeMapWithKey[int, string]()

	var cache *dbcache.ResidencyCacheWithKey[int, string]
	cache = dbcache.NewResidencyCacheWithKey[int, string](
		0,
		0,
		func(key int, generation uint64, reason utils.EvictionReason) bool {
			value, ok := cache.SnapshotForPersist(key, generation)
			if ok {
				database.Set(key, value)
			}
			cache.FinishPersist(key, generation, true)
			return true
		},
		func(key int) (string, error) {
			if value, ok := database.Get(key); ok {
				return value, nil
			}
			return "", utils.Errorf("missing key")
		},
	)

	cache.Set(1, "1")
	time.Sleep(100 * time.Millisecond)

	_, ok := database.Get(1)
	require.False(t, ok)
	_, ok = cache.GetResident(1)
	require.True(t, ok)

	require.NoError(t, cache.Close())
	value, ok := database.Get(1)
	require.True(t, ok)
	require.Equal(t, "1", value)
}

func TestResidencyCache_QueueKeysPersistsOnlySelectedItems(t *testing.T) {
	database := utils.NewSafeMapWithKey[int, string]()

	var cache *dbcache.ResidencyCacheWithKey[int, string]
	cache = dbcache.NewResidencyCacheWithKey[int, string](
		0,
		0,
		func(key int, generation uint64, reason utils.EvictionReason) bool {
			value, ok := cache.SnapshotForPersist(key, generation)
			if ok {
				database.Set(key, value)
			}
			cache.FinishPersist(key, generation, true)
			return true
		},
		func(key int) (string, error) {
			if value, ok := database.Get(key); ok {
				return value, nil
			}
			return "", utils.Errorf("missing key")
		},
	)

	cache.Set(1, "keep")
	cache.Set(2, "evict")
	cache.QueueKeys([]int{2}, utils.EvictionReasonDeleted)

	require.Eventually(t, func() bool {
		value, ok := database.Get(2)
		return ok && value == "evict"
	}, time.Second, 20*time.Millisecond)

	_, ok := cache.GetResident(1)
	require.True(t, ok)
	_, ok = cache.GetResident(2)
	require.False(t, ok)
}

func TestResidencyCache_CoolDownKeysExpiresSooner(t *testing.T) {
	database := utils.NewSafeMapWithKey[int, string]()

	var cache *dbcache.ResidencyCacheWithKey[int, string]
	cache = dbcache.NewResidencyCacheWithKey[int, string](
		10*time.Second,
		0,
		func(key int, generation uint64, reason utils.EvictionReason) bool {
			value, ok := cache.SnapshotForPersist(key, generation)
			if ok {
				database.Set(key, value)
			}
			cache.FinishPersist(key, generation, true)
			return true
		},
		func(key int) (string, error) {
			if value, ok := database.Get(key); ok {
				return value, nil
			}
			return "", utils.Errorf("missing key")
		},
	)

	cache.Set(1, "hot")
	cache.Set(2, "cold")
	cache.CoolDownKeys([]int{2}, 50*time.Millisecond)

	require.Eventually(t, func() bool {
		value, ok := database.Get(2)
		return ok && value == "cold"
	}, time.Second, 20*time.Millisecond)

	_, ok := cache.GetResident(1)
	require.True(t, ok)
}

func TestResidencyCache_SkipEvictionKeepsHotItemsResidentUntilClose(t *testing.T) {
	database := utils.NewSafeMapWithKey[int, string]()
	ttl := 40 * time.Millisecond

	var cache *dbcache.ResidencyCacheWithKey[int, string]
	cache = dbcache.NewResidencyCacheWithKey[int, string](
		ttl,
		1,
		func(key int, generation uint64, reason utils.EvictionReason) bool {
			value, ok := cache.SnapshotForPersist(key, generation)
			if ok {
				database.Set(key, value)
			}
			cache.FinishPersist(key, generation, true)
			return true
		},
		func(key int) (string, error) {
			if value, ok := database.Get(key); ok {
				return value, nil
			}
			return "", utils.Errorf("missing key")
		},
		func(value string) bool {
			return value == "hot"
		},
	)

	cache.Set(1, "hot")
	cache.Set(2, "cold")
	time.Sleep(3 * ttl)

	_, ok := cache.GetResident(1)
	require.True(t, ok, "hot items should stay resident across TTL expiration")
	_, ok = cache.GetResident(2)
	require.False(t, ok, "non-hot items should still be evicted")

	_, ok = database.Get(1)
	require.False(t, ok, "hot items should not be persisted during runtime eviction")
	value, ok := database.Get(2)
	require.True(t, ok)
	require.Equal(t, "cold", value)

	require.NoError(t, cache.Close())
	value, ok = database.Get(1)
	require.True(t, ok, "hot items must still flush on close")
	require.Equal(t, "hot", value)
}

func TestResidencyCacheCloseReportsUnpersistedItems(t *testing.T) {
	var cache *dbcache.ResidencyCacheWithKey[int, string]
	cache = dbcache.NewResidencyCacheWithKey[int, string](
		0,
		0,
		func(key int, generation uint64, reason utils.EvictionReason) bool {
			cache.FinishPersist(key, generation, false)
			return true
		},
		func(key int) (string, error) {
			return "", utils.Errorf("missing key")
		},
	)

	cache.Set(1, "keep")

	err := cache.Close()
	require.Error(t, err)
	require.Contains(t, err.Error(), "dbcache: 1 resident items were not persisted on close")
}

func TestCacheCloseFlushesWithoutTimeout(t *testing.T) {
	saved := 0
	cache := dbcache.NewCache[*closeFlushItem, int](
		10*time.Second,
		0,
		func(item *closeFlushItem, _ utils.EvictionReason) (int, error) {
			return int(item.id), nil
		},
		func(items []int) error {
			saved += len(items)
			return nil
		},
		nil,
		dbcache.WithSaveTimeout(5*time.Second),
	)

	cache.Set(&closeFlushItem{id: 1})
	cache.Set(&closeFlushItem{id: 2})

	start := time.Now()
	require.NoError(t, cache.Close())
	require.Less(t, time.Since(start), time.Second)
	require.Equal(t, 2, saved)
}

func TestCacheCloseReportsMarshalError(t *testing.T) {
	cache := dbcache.NewCache[*closeFlushItem, int](
		10*time.Second,
		0,
		func(item *closeFlushItem, _ utils.EvictionReason) (int, error) {
			return 0, utils.Errorf("marshal failed for %d", item.id)
		},
		func(items []int) error {
			return nil
		},
		nil,
		dbcache.WithSaveTimeout(5*time.Second),
	)

	cache.Set(&closeFlushItem{id: 7})

	err := cache.Close()
	require.Error(t, err)
	require.Contains(t, err.Error(), "marshal failed for 7")
	require.Contains(t, err.Error(), "dbcache: 1 resident items were not persisted on close")
}

func TestCacheCloseFlushesLateSetDuringMarshal(t *testing.T) {
	saved := make(map[int64]int)
	var mu sync.Mutex

	var cache *dbcache.Cache[*closeFlushItem, int]

	cache = dbcache.NewCache[*closeFlushItem, int](
		10*time.Second,
		0,
		func(item *closeFlushItem, _ utils.EvictionReason) (int, error) {
			if item.id == 1 {
				cache.Set(&closeFlushItem{id: 2})
			}
			return int(item.id), nil
		},
		func(items []int) error {
			mu.Lock()
			defer mu.Unlock()
			for _, id := range items {
				saved[int64(id)]++
			}
			return nil
		},
		nil,
		dbcache.WithSaveTimeout(5*time.Second),
	)

	cache.Set(&closeFlushItem{id: 1})
	cache.Set(&closeFlushItem{id: 2})

	done := make(chan struct{})
	go func() {
		defer close(done)
		require.NoError(t, cache.Close())
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("cache.Close hung on stale pending request")
	}

	// Invariant under test: a Set issued from inside marshal during Close must
	// not be lost and must not hang Close. The late Set bumps item 2 to a fresh
	// generation; its stale queued generation is skipped, so item 2 is persisted
	// at least once with its final value. The exact save count depends on
	// marshal/save goroutine timing (1 or 2 persists of item 2 are both valid),
	// so assert the lossless invariant, not an exact count.
	mu.Lock()
	got := saved
	mu.Unlock()
	require.GreaterOrEqual(t, got[1], 1, "item 1 must be persisted")
	require.GreaterOrEqual(t, got[2], 1, "late-set item 2 must be persisted (no data loss)")
}

func TestCacheSetAfterCloseKeepsResidentWithoutPersisting(t *testing.T) {
	database := utils.NewSafeMapWithKey[int64, int64]()
	cache := dbcache.NewCache[*closeFlushItem, int64](
		0,
		0,
		func(item *closeFlushItem, _ utils.EvictionReason) (int64, error) {
			return item.id, nil
		},
		func(items []int64) error {
			for _, item := range items {
				database.Set(item, item)
			}
			return nil
		},
		func(id int64) (*closeFlushItem, error) {
			return &closeFlushItem{id: id}, nil
		},
		dbcache.WithSaveSize(1),
	)

	require.NoError(t, cache.Close())
	cache.Set(&closeFlushItem{id: 9})

	item, ok := cache.Get(9)
	require.True(t, ok)
	require.Equal(t, int64(9), item.id)
	_, persisted := database.Get(9)
	require.False(t, persisted, "set after close should only repopulate memory")
}

func TestCacheCloseFlushesAllItemsWithPersistLimit(t *testing.T) {
	const total = 12
	saved := make(map[int]struct{}, total)

	cache := dbcache.NewCache[*closeFlushItem, int](
		10*time.Second,
		0,
		func(item *closeFlushItem, _ utils.EvictionReason) (int, error) {
			return int(item.id), nil
		},
		func(items []int) error {
			for _, item := range items {
				saved[item] = struct{}{}
			}
			return nil
		},
		nil,
		dbcache.WithSaveTimeout(20*time.Millisecond),
		dbcache.WithSaveSize(2),
		dbcache.WithPersistLimit(3),
	)

	for i := 1; i <= total; i++ {
		cache.Set(&closeFlushItem{id: int64(i)})
	}

	require.NoError(t, cache.Close())

	require.Len(t, saved, total, "close should flush every resident item even when persistLimit forces batching")
}

func TestCacheCloseFlushesWhilePersistLimitAlreadyReached(t *testing.T) {
	var saved atomic.Int32
	saveStarted := make(chan struct{})
	releaseSave := make(chan struct{})
	var started atomic.Bool

	cache := dbcache.NewCache[*closeFlushItem, int](
		10*time.Millisecond,
		0,
		func(item *closeFlushItem, _ utils.EvictionReason) (int, error) {
			return int(item.id), nil
		},
		func(items []int) error {
			if started.CompareAndSwap(false, true) {
				close(saveStarted)
			}
			<-releaseSave
			saved.Add(int32(len(items)))
			return nil
		},
		nil,
		dbcache.WithSaveTimeout(10*time.Millisecond),
		dbcache.WithPersistLimit(1),
	)

	cache.Set(&closeFlushItem{id: 1})
	require.Eventually(t, func() bool {
		select {
		case <-saveStarted:
			return true
		default:
			return false
		}
	}, time.Second, 10*time.Millisecond)

	cache.Set(&closeFlushItem{id: 2})

	done := make(chan error, 1)
	go func() {
		done <- cache.Close()
	}()

	time.Sleep(20 * time.Millisecond)
	close(releaseSave)

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("cache.Close hung while flushing with a full persist limit")
	}
	require.Equal(t, int32(2), saved.Load())
}

func TestResidencyCache_RejectingPersistLeavesItemResident(t *testing.T) {
	ttl := 30 * time.Millisecond
	var rejected atomic.Int32

	cache := dbcache.NewResidencyCacheWithKey[int, string](
		ttl,
		0,
		func(key int, generation uint64, reason utils.EvictionReason) bool {
			rejected.Add(1)
			return false
		},
		func(key int) (string, error) {
			return "", utils.Errorf("missing key")
		},
	)

	cache.Set(1, "retry")

	require.Eventually(t, func() bool {
		return rejected.Load() == 1
	}, time.Second, 10*time.Millisecond)

	time.Sleep(4 * ttl)
	require.Equal(t, int32(1), rejected.Load(), "rejected persist should leave the item resident instead of immediately rearming eviction")

	value, ok := cache.GetResident(1)
	require.True(t, ok)
	require.Equal(t, "retry", value)
}

func TestResidencyCacheMarkAllPendingChunked(t *testing.T) {
	cache := dbcache.NewResidencyCacheWithKey[int, string](0, 0, nil, nil)
	const n = 5000
	for i := 0; i < n; i++ {
		cache.Set(i, "v")
	}

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				cache.GetResident(0)
				_ = cache.PendingCount()
			}
		}
	}()

	tasks := cache.MarkAllPending(utils.EvictionReasonCapacityReached)
	close(stop)
	wg.Wait()

	require.Len(t, tasks, n)
	require.EqualValues(t, n, cache.PendingCount())
	for _, task := range tasks {
		cache.FinishPersist(task.Key, task.Generation, true)
	}
	require.EqualValues(t, 0, cache.PendingCount())
}

func TestResidencyCacheMarkAllPendingSkipsAlreadyPending(t *testing.T) {
	cache := dbcache.NewResidencyCacheWithKey[int, string](0, 0, nil, nil)
	const n = 3000
	for i := 0; i < n; i++ {
		cache.Set(i, "v")
	}

	pre := make([]int, 0, n/2)
	for i := 0; i < n; i += 2 {
		pre = append(pre, i)
	}
	first := cache.MarkPending(pre, utils.EvictionReasonCapacityReached)
	require.Len(t, first, n/2)

	rest := cache.MarkAllPending(utils.EvictionReasonCapacityReached)
	require.Len(t, rest, n/2)
	require.EqualValues(t, n, cache.PendingCount())

	for _, task := range first {
		cache.FinishPersist(task.Key, task.Generation, true)
	}
	for _, task := range rest {
		cache.FinishPersist(task.Key, task.Generation, true)
	}
	require.EqualValues(t, 0, cache.PendingCount())
	require.Equal(t, 0, cache.Count())
}

func TestResidencyCachePassiveLRUEvictionAndSkip(t *testing.T) {
	const maxEntries = 32
	cache := dbcache.NewResidencyCacheWithKey[int, string](
		500*time.Millisecond,
		maxEntries,
		nil,
		nil,
		func(v string) bool { return v == "pinned" },
	)
	defer cache.CloseWithoutSave()

	cache.Set(0, "pinned")
	for i := 1; i <= 100; i++ {
		cache.Set(i, "evictable")
		// Keep key 1 hot so second-chance clock favors evicting colder keys.
		if i > 1 {
			_, _ = cache.GetResident(1)
		}
	}

	v, ok := cache.GetResident(0)
	require.True(t, ok, "pinned entry must stay resident across capacity evictions")
	require.Equal(t, "pinned", v)
	require.LessOrEqual(t, cache.Count(), maxEntries+1, "passive LRU must bound unpinned entries")

	// Concurrent passive read/write stress under -race.
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				k := (id*100 + i) % 128
				if i%5 == 0 {
					if k == 0 {
						cache.Set(k, "pinned")
					} else {
						cache.Set(k, "evictable")
					}
				} else {
					cache.GetResident(k)
				}
			}
		}(g)
	}
	wg.Wait()
	_, ok = cache.GetResident(0)
	require.True(t, ok)
}

func TestCacheBatchSaveSettlementAndRetry(t *testing.T) {
	const total = 600 // spans multiple finishChunkSize(256) chunks
	var mu sync.Mutex
	saved := make(map[int64]int)
	var updatedOnce atomic.Bool

	var cache *dbcache.Cache[*closeFlushItem, int64]
	cache = dbcache.NewCache[*closeFlushItem, int64](
		0,
		0,
		func(item *closeFlushItem, _ utils.EvictionReason) (int64, error) {
			return item.id, nil
		},
		func(items []int64) error {
			// Mutate one item in-flight to exercise updatedWhilePersisting retry
			// inside finishPersistBatchSuccess.
			if updatedOnce.CompareAndSwap(false, true) {
				cache.UpdateWhilePending(1, &closeFlushItem{id: 10001})
			}
			mu.Lock()
			for _, id := range items {
				saved[id]++
			}
			mu.Unlock()
			return nil
		},
		nil,
		dbcache.WithSaveSize(total),
		dbcache.WithSaveTimeout(20*time.Millisecond),
	)

	keys := make([]int64, total)
	for i := int64(1); i <= total; i++ {
		keys[i-1] = i
		cache.Set(&closeFlushItem{id: i})
	}
	cache.FlushKeys(keys, utils.EvictionReasonCapacityReached)
	require.NoError(t, cache.Barrier())
	require.NoError(t, cache.Close())

	mu.Lock()
	defer mu.Unlock()
	require.GreaterOrEqual(t, saved[10001], 1, "in-flight updated item must be retried and persisted")
	for i := int64(2); i <= total; i++ {
		require.Equal(t, 1, saved[i], "item %d must be saved exactly once", i)
	}
}

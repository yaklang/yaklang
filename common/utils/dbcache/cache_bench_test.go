package dbcache_test

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/dbcache"
)

func benchSplitmix64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// BenchmarkResidencyCachePassiveReadOnly models hot concurrent GetResident hits
// on a read-only passive ResidencyCache (ProgramCacheDBRead pattern).
// Control worker count explicitly with `go test -cpu=1,16`.
func BenchmarkResidencyCachePassiveReadOnly(b *testing.B) {
	const entries = 1024
	cache := dbcache.NewResidencyCacheWithKey[int64, int64](
		10*time.Second,
		entries,
		nil,
		nil,
	)
	for i := int64(1); i <= entries; i++ {
		cache.Set(i, i)
	}
	var workerSeq atomic.Uint64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		state := benchSplitmix64(workerSeq.Add(1))
		if state == 0 {
			state = 1
		}
		for pb.Next() {
			state ^= state >> 12
			state ^= state << 25
			state ^= state >> 27
			key := int64((state*0x2545F4914F6CDD1D)%entries) + 1
			cache.GetResident(key)
		}
	})
}

// BenchmarkResidencyCachePassiveMixed models ProgramCacheDBRead under mixed
// reads (90%) and capacity-evicting writes (10%) with a skipEviction predicate.
// Control worker count explicitly with `go test -cpu=1,16`.
func BenchmarkResidencyCachePassiveMixed(b *testing.B) {
	const maxEntries = 1024
	const keySpace = 2048
	cache := dbcache.NewResidencyCacheWithKey[int64, int64](
		10*time.Second,
		maxEntries,
		nil,
		nil,
		func(v int64) bool { return v%16 == 0 },
	)
	for i := int64(1); i <= maxEntries; i++ {
		cache.Set(i, i)
	}
	var workerSeq atomic.Uint64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		state := benchSplitmix64(workerSeq.Add(1))
		if state == 0 {
			state = 1
		}
		step := 0
		for pb.Next() {
			state ^= state >> 12
			state ^= state << 25
			state ^= state >> 27
			key := int64((state*0x2545F4914F6CDD1D)%keySpace) + 1
			step++
			if step%10 == 0 {
				cache.Set(key, key)
			} else {
				cache.GetResident(key)
			}
		}
	})
}

// BenchmarkResidencyCacheMarkAllPending measures MarkAllPending + settlement
// on a 50k-entry cache.
func BenchmarkResidencyCacheMarkAllPending(b *testing.B) {
	const entries = 50000
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		cache := dbcache.NewResidencyCacheWithKey[int, int](0, 0, nil, nil)
		for k := 0; k < entries; k++ {
			cache.Set(k, k)
		}
		b.StartTimer()
		tasks := cache.MarkAllPending(utils.EvictionReasonCapacityReached)
		b.StopTimer()
		for _, task := range tasks {
			cache.FinishPersist(task.Key, task.Generation, true)
		}
	}
}

type benchFlushItem struct{ id int64 }

func (i *benchFlushItem) GetId() int64   { return i.id }
func (i *benchFlushItem) SetId(id int64) { i.id = id }

// BenchmarkCacheFlushBatch measures FlushKeys + handleSaveBatch settlement on
// a 4096-item batch (models compile-unit flush + SQLite batch save settlement).
func BenchmarkCacheFlushBatch(b *testing.B) {
	const batchSize = 4096
	keys := make([]int64, batchSize)
	items := make([]*benchFlushItem, batchSize)
	for i := 0; i < batchSize; i++ {
		keys[i] = int64(i + 1)
		items[i] = &benchFlushItem{id: int64(i + 1)}
	}
	cache := dbcache.NewCache[*benchFlushItem, int64](
		0,
		0,
		func(item *benchFlushItem, _ utils.EvictionReason) (int64, error) {
			return item.id, nil
		},
		func(_ []int64) error {
			return nil
		},
		nil,
		dbcache.WithSaveSize(batchSize),
		dbcache.WithSaveTimeout(time.Second),
	)
	defer cache.CloseWithoutSave()

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		for _, item := range items {
			cache.Set(item)
		}
		b.StartTimer()
		cache.FlushKeys(keys, utils.EvictionReasonCapacityReached)
	}
}

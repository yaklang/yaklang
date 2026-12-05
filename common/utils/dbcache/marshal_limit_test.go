package dbcache_test

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/dbcache"
)

func TestMarshalLimitBackpressuresSerialization(t *testing.T) {
	const limit, total = 250, 1000
	var marshaled, saved atomic.Int64
	firstSave := make(chan struct{})
	unblock := make(chan struct{})
	var release sync.Once
	cache := dbcache.NewCache(
		0, 0,
		func(item *flushItem, _ utils.EvictionReason) (*flushItem, error) {
			marshaled.Add(1)
			return item, nil
		},
		func(batch []*flushItem) error {
			if saved.Load() == 0 {
				close(firstSave)
				<-unblock
			}
			saved.Add(int64(len(batch)))
			return nil
		},
		nil,
		dbcache.WithSaveSize(200),
		dbcache.WithMarshalLimit(limit),
	)
	t.Cleanup(func() {
		release.Do(func() { close(unblock) })
		cache.CloseWithoutSave()
	})
	ids := make([]int64, total)
	for i := range ids {
		ids[i] = int64(i + 1)
		cache.Set(&flushItem{id: ids[i]})
	}
	cache.MarkDirtyAsync(ids, utils.EvictionReasonCapacityReached)
	select {
	case <-firstSave:
	case <-time.After(5 * time.Second):
		t.Fatal("saver did not receive its first batch")
	}
	require.Eventually(t, func() bool { return marshaled.Load() == limit }, 5*time.Second, time.Millisecond)
	require.Never(t, func() bool { return marshaled.Load() > limit }, 50*time.Millisecond, time.Millisecond)
	release.Do(func() { close(unblock) })
	require.NoError(t, cache.Barrier())
	require.EqualValues(t, total, saved.Load())
}

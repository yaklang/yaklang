package ssaapi

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func assertValueTTLCacheHeapInvariants(t *testing.T, c *valueTTLCache) {
	t.Helper()
	for si := range c.shards {
		s := &c.shards[si]
		s.mu.Lock()
		if c.ttl > 0 {
			require.Equal(t, len(s.items), len(s.heap), "shard %d map/heap length mismatch", si)
		}
		for i, e := range s.heap {
			require.NotNil(t, e)
			require.Equal(t, i, e.heapIdx, "shard %d entry %s heapIdx mismatch", si, e.key)
			mapped, ok := s.items[e.key]
			require.True(t, ok, "shard %d heap entry %s missing from map", si, e.key)
			require.Same(t, e, mapped)
			require.LessOrEqual(t, e.heapExp, e.expiresAt.Load(), "shard %d entry %s heapExp > expiresAt", si, e.key)
			if i > 0 {
				parent := (i - 1) >> 1
				require.LessOrEqual(t, s.heap[parent].heapExp, e.heapExp, "shard %d min-heap violated at %d", si, i)
			}
		}
		s.mu.Unlock()
	}
}

func TestValueTTLCacheExpiryAndHeapIndices(t *testing.T) {
	c := newValueTTLCache(200 * time.Millisecond)
	now := time.Nanosecond
	c.clock = func() int64 { return int64(now) }
	for i := 0; i < 500; i++ {
		c.Set(fmt.Sprintf("k-%d", i), &Value{})
	}
	require.Equal(t, 500, c.Count())
	assertValueTTLCacheHeapInvariants(t, c)

	// Extend the first half via Get (lazy atomic refresh under RLock). The
	// second half must expire while the first half stays resident, exercising
	// sweepLocked re-heapify and eviction.
	now += 120 * time.Millisecond
	for i := 0; i < 250; i++ {
		_, ok := c.Get(fmt.Sprintf("k-%d", i))
		require.True(t, ok)
	}
	assertValueTTLCacheHeapInvariants(t, c)
	now += 130 * time.Millisecond

	require.Equal(t, 250, c.Count())
	assertValueTTLCacheHeapInvariants(t, c)
	all := c.GetAll()
	require.Len(t, all, 250)
	for i := 0; i < 250; i++ {
		require.Contains(t, all, fmt.Sprintf("k-%d", i))
	}
	for i := 250; i < 500; i++ {
		require.NotContains(t, all, fmt.Sprintf("k-%d", i))
	}

	now += 120 * time.Millisecond
	require.Equal(t, 0, c.Count())
	assertValueTTLCacheHeapInvariants(t, c)
}

func TestValueTTLCacheOverwriteExpiredBeforeSweep(t *testing.T) {
	c := newValueTTLCache(60 * time.Millisecond)
	now := time.Nanosecond
	c.clock = func() int64 { return int64(now) }
	v1 := &Value{}
	v2 := &Value{}
	c.Set("k", v1)
	now += 90 * time.Millisecond

	// Overwrite before any sweep runs; entry must become live again and keep
	// heap invariants intact.
	c.Set("k", v2)
	got, ok := c.Get("k")
	require.True(t, ok)
	require.Same(t, v2, got)
	require.Equal(t, 1, c.Count())
	assertValueTTLCacheHeapInvariants(t, c)
}

func TestValueTTLCacheDrainValues(t *testing.T) {
	c := newValueTTLCache(120 * time.Millisecond)
	now := time.Nanosecond
	c.clock = func() int64 { return int64(now) }
	for i := 0; i < 100; i++ {
		c.Set(fmt.Sprintf("old-%d", i), &Value{})
	}
	now += 80 * time.Millisecond
	for i := 0; i < 40; i++ {
		c.Set(fmt.Sprintf("fresh-%d", i), &Value{})
	}
	now += 60 * time.Millisecond

	drained := c.DrainValues()
	require.Len(t, drained, 40)
	require.Equal(t, 0, c.Count())
	require.Nil(t, c.DrainValues())
	assertValueTTLCacheHeapInvariants(t, c)
}

func TestValueTTLCacheShardDistribution(t *testing.T) {
	var counts [valueTTLCacheShards]int
	const total = 32000
	for i := 0; i < total; i++ {
		counts[valueTTLShardIndex(fmt.Sprintf("node-%d", i))]++
	}
	avg := total / valueTTLCacheShards
	for i, n := range counts {
		require.Greater(t, n, avg/2, "shard %d severely underfilled (%d vs avg %d)", i, n, avg)
		require.Less(t, n, avg*2, "shard %d severely overloaded (%d vs avg %d)", i, n, avg)
	}
}

func TestValueTTLCachePurgeAndNoTTL(t *testing.T) {
	c := newValueTTLCache(time.Minute)
	c.Set("a", &Value{})
	c.Set("b", &Value{})
	require.Equal(t, 2, c.Count())
	c.Purge()
	require.Equal(t, 0, c.Count())
	_, ok := c.Get("a")
	require.False(t, ok)
	c.Set("c", &Value{})
	require.Equal(t, 1, c.Count())

	noTTL := newValueTTLCache(0)
	noTTL.Set("x", &Value{})
	time.Sleep(10 * time.Millisecond)
	v, ok := noTTL.Get("x")
	require.True(t, ok)
	require.NotNil(t, v)
	require.Equal(t, 1, noTTL.Count())
}

func TestValueTTLCacheConcurrentAccess(t *testing.T) {
	c := newValueTTLCache(50 * time.Millisecond)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 2000; i++ {
				key := fmt.Sprintf("g-%d-k-%d", g, i%100)
				c.Set(key, &Value{})
				c.Get(key)
				if i%97 == 0 {
					c.Count()
					c.GetAll()
				}
				if i%401 == 0 {
					_ = c.DrainValues()
				}
			}
		}(g)
	}
	wg.Wait()
	require.LessOrEqual(t, c.Count(), 800)
	assertValueTTLCacheHeapInvariants(t, c)
	c.Purge()
	require.Equal(t, 0, c.Count())
}

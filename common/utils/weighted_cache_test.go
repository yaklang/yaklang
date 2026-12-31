package utils

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestWeightedCacheByteBoundUsesLRU(t *testing.T) {
	c := NewWeightedCache[string, string](time.Minute, 8, 0, func(v string) int64 { return int64(len(v)) })
	// A single oversized entry must not be cached or flush the cache.
	c.Set("huge", "0123456789")
	_, ok := c.Get("huge")
	require.False(t, ok)
	require.Zero(t, c.Bytes())

	c.Set("a", "aaaa")
	c.Set("b", "bbbb")
	c.Set("c", "cccc")
	entries, bytes, evictions, _ := c.Stats()
	require.Equal(t, 2, entries)
	require.LessOrEqual(t, bytes, int64(8))
	require.Equal(t, uint64(1), evictions)
	_, ok = c.Get("a")
	require.False(t, ok, "oldest entry should be evicted on byte pressure")
	_, ok = c.Get("b")
	require.True(t, ok)
	_, ok = c.Get("c")
	require.True(t, ok)
}

func TestWeightedCacheSegmentedLRUIsScanResistant(t *testing.T) {
	c := NewWeightedCache[string, int](time.Minute, 0, 4, nil)
	c.Set("hot", 1)
	// A second access promotes "hot" into the protected segment.
	_, ok := c.Get("hot")
	require.True(t, ok)

	for i := 0; i < 12; i++ {
		c.Set(fmt.Sprintf("cold-%d", i), i)
	}
	_, ok = c.Get("hot")
	require.True(t, ok, "protected hot entry must survive a one-pass cold scan")
	// The most recent probation entry is also retained.
	_, ok = c.Get("cold-11")
	require.True(t, ok)
	require.LessOrEqual(t, c.Count(), 4)
}

func TestWeightedCacheEntryBoundAndExpiry(t *testing.T) {
	now := time.Unix(1000, 0)
	c := NewWeightedCache[string, int](50*time.Millisecond, 0, 3, nil)
	c.now = func() time.Time { return now }

	for i := 0; i < 10; i++ {
		c.Set(fmt.Sprintf("k-%d", i), i)
	}
	require.Equal(t, 3, c.Count(), "entry bound must cap retained entries")
	_, ok := c.Get("k-9")
	require.True(t, ok)
	_, ok = c.Get("k-8")
	require.True(t, ok)
	_, ok = c.Get("k-7")
	require.True(t, ok)

	now = now.Add(40 * time.Millisecond)
	_, ok = c.Get("k-9")
	require.True(t, ok, "hit refreshes the TTL")

	now = now.Add(20 * time.Millisecond)
	_, ok = c.Get("k-8")
	require.False(t, ok, "unrefreshed entry expires")
	require.Equal(t, 1, c.Count(), "only the TTL-refreshed entry survives")
}

func TestWeightedCacheReplaceRemoveAndForEach(t *testing.T) {
	c := NewWeightedCache[string, int](time.Minute, 10, 0, func(v int) int64 { return int64(v) })
	c.Set("a", 4)
	c.Set("a", 6)
	require.Equal(t, int64(6), c.Bytes())
	c.Set("b", 4)
	require.Equal(t, int64(10), c.Bytes())

	visited := map[string]int{}
	c.ForEach(func(k string, v int) {
		visited[k] = v
		// Count must not deadlock from inside ForEach.
		_ = c.Count()
	})
	require.Equal(t, map[string]int{"a": 6, "b": 4}, visited)

	require.True(t, c.Remove("a"))
	require.False(t, c.Remove("a"))
	require.EqualValues(t, 1, c.Count())
	c.Purge()
	require.Zero(t, c.Count())
	require.Zero(t, c.Bytes())
}

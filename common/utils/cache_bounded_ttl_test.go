package utils

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestBoundedTTLCacheCapacityAndEviction(t *testing.T) {
	cache := NewTTLCacheWithCapacity[int](2, time.Hour)
	t.Cleanup(cache.Close)
	cache.Set("a", 1)
	cache.Set("b", 2)
	value, ok := cache.Get("a")
	require.True(t, ok)
	require.Equal(t, 1, value)
	cache.Set("c", 3)
	require.Equal(t, 2, cache.Count())
	_, ok = cache.Get("b")
	require.False(t, ok, "capacity eviction removes the least recently used entry")
	value, ok = cache.Get("c")
	require.True(t, ok)
	require.Equal(t, 3, value)
}

func TestBoundedTTLCacheExpiration(t *testing.T) {
	cache := NewBoundedTTLCacheWithKey[int, string](2, 20*time.Millisecond)
	t.Cleanup(cache.Close)
	cache.Set(1, "expired")
	require.Eventually(t, func() bool {
		_, ok := cache.Get(1)
		return !ok
	}, time.Second, 30*time.Millisecond)
	cache.Set(2, "current")
	value, ok := cache.Get(2)
	require.True(t, ok)
	require.Equal(t, "current", value)
}

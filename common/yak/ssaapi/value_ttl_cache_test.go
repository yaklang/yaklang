package ssaapi

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestValueTTLCacheExpiryAndHeapIndices(t *testing.T) {
	c := newValueTTLCache(200 * time.Millisecond)
	for i := 0; i < 500; i++ {
		c.Set(fmt.Sprintf("k-%d", i), &Value{})
	}
	require.Equal(t, 500, c.Count())

	// Extend the first half. The second half must expire while the first
	// half stays resident; this exercises heap.Fix through Get.
	time.Sleep(120 * time.Millisecond)
	for i := 0; i < 250; i++ {
		_, ok := c.Get(fmt.Sprintf("k-%d", i))
		require.True(t, ok)
	}
	time.Sleep(130 * time.Millisecond)

	require.Equal(t, 250, c.Count())
	all := c.GetAll()
	require.Len(t, all, 250)
	for i := 0; i < 250; i++ {
		require.Contains(t, all, fmt.Sprintf("k-%d", i))
	}
	for i := 250; i < 500; i++ {
		require.NotContains(t, all, fmt.Sprintf("k-%d", i))
	}

	time.Sleep(120 * time.Millisecond)
	require.Equal(t, 0, c.Count())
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
			}
		}(g)
	}
	wg.Wait()
	require.LessOrEqual(t, c.Count(), 800)
	c.Purge()
	require.Equal(t, 0, c.Count())
}

package ssaapi

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIncludeCacheRespectsEntryBound(t *testing.T) {
	cache := GetSFIncludeCache()
	cache.Purge()
	t.Cleanup(cache.Purge)

	// Fill past the configured entry bound with tiny results; every entry has a
	// small weight, so the entry count is what should evict here.
	for i := 0; i < includeCacheMaxEntries+64; i++ {
		cache.Set(fmt.Sprintf("bound-test-%d", i), Values{})
	}
	entries, bytes, evictions, _ := cache.Stats()
	require.LessOrEqual(t, entries, includeCacheMaxEntries)
	require.Greater(t, evictions, uint64(0))
	require.Greater(t, bytes, int64(0))
	require.Equal(t, entries, cache.Count())
}

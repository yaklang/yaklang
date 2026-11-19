package ssa

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDenseIDSetMembership(t *testing.T) {
	set := newDenseIDSet()
	require.Zero(t, set.Len())
	require.False(t, set.has(1))
	require.True(t, set.add(1))
	require.False(t, set.add(1), "a repeated add must report the id as present")
	require.True(t, set.has(1))
	require.Zero(t, set.add(0), "ids below one are not members")
	require.False(t, set.has(-5))

	set.remove(1)
	require.False(t, set.has(1))
	require.Zero(t, set.Len())
	require.Zero(t, set.Bytes(), "an emptied set releases its page")

	// Page boundaries: the last id of a page and the first of the next one.
	for _, id := range []int64{1<<denseIDPageShift - 1, 1 << denseIDPageShift, 3 << denseIDPageShift} {
		require.True(t, set.add(id), "id %d", id)
		require.True(t, set.has(id), "id %d", id)
	}
	require.Equal(t, 3, set.Len())
}

// The point of the bitmap is memory: a map[int64]struct{} costs ~50 bytes per
// entry, the bitmap one bit. Ten million ids must stay in a few megabytes.
func TestDenseIDSetIsCompact(t *testing.T) {
	set := newDenseIDSet()
	const n = 10_000_000
	for i := int64(1); i <= n; i++ {
		set.add(i)
	}
	require.Equal(t, n, set.Len())
	bytes := set.Bytes()
	// One bit per id is 1.25MB; allow the map of pages and slack.
	require.Less(t, bytes, int64(4<<20), "bitmap used %d bytes for %d ids", bytes, n)
	require.True(t, set.has(n))
	require.False(t, set.has(n+1))
}

func TestDenseIDSetConcurrentUse(t *testing.T) {
	set := newDenseIDSet()
	done := make(chan struct{})
	for w := 0; w < 4; w++ {
		go func(base int64) {
			defer func() { done <- struct{}{} }()
			for i := int64(0); i < 10000; i++ {
				id := base + i
				set.add(id)
				_ = set.has(id)
				if i%3 == 0 {
					set.remove(id)
				}
			}
		}(int64(w) * 1000000)
	}
	for w := 0; w < 4; w++ {
		<-done
	}
	// Every worker removes the ids where i%3 == 0: 3334 of 10000.
	require.Equal(t, 4*(10000-3334), set.Len(), "each worker leaves two of every three ids")
	_ = fmt.Sprint(set.Len())
}

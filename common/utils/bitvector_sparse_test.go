package utils

import (
	"math/rand"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
)

func collectBits(v *BitVector) []int {
	var out []int
	v.ForEach(func(i int) { out = append(out, i) })
	return out
}

func TestBitVectorSetsHighIndicesWithoutDenseGrowth(t *testing.T) {
	v := NewBitVector()
	v.Set(5_000_000)
	v.Set(3)
	require.True(t, v.Has(5_000_000))
	require.True(t, v.Has(3))
	require.False(t, v.Has(5_000_001))
	require.Equal(t, []int{3, 5_000_000}, collectBits(v))
	require.Equal(t, 2, v.Len())
	require.False(t, v.IsEmpty())
}

func TestBitVectorCloneSharesThenDetaches(t *testing.T) {
	base := NewBitVector()
	base.Set(10)
	base.Set(200_000)

	clone := base.Clone()
	require.True(t, clone.Has(10))
	require.True(t, clone.Has(200_000))

	clone.Set(300_000)
	require.True(t, clone.Has(300_000))
	require.False(t, base.Has(300_000), "clone mutation must not reach the source")
	require.Equal(t, []int{10, 200_000}, collectBits(base))
	require.Equal(t, []int{10, 200_000, 300_000}, collectBits(clone))
}

func TestBitVectorOrAndContainsAcrossPages(t *testing.T) {
	left := NewBitVector()
	left.Set(1)
	left.Set(70)
	right := NewBitVector()
	right.Set(70)
	right.Set(140)
	right.Set(4_000_000)

	require.False(t, left.Contains(right))
	left.Or(right)
	require.True(t, left.Contains(right))
	require.Equal(t, []int{1, 70, 140, 4_000_000}, collectBits(left))
}

func TestBitVectorEmptySemantics(t *testing.T) {
	v := NewBitVector()
	require.True(t, v.IsEmpty())
	require.Nil(t, collectBits(v))
	require.True(t, v.Contains(NewBitVector()))
	require.False(t, NewBitVector().Contains(mustBits(9)))
	require.True(t, (*BitVector)(nil).IsEmpty())
	require.False(t, (*BitVector)(nil).Has(1))
}

func TestBitVectorOrExtraPageMatchesInlinePage(t *testing.T) {
	left := mustBits(1)
	right := mustBits(70, 2) // page 0 is inline on the left, extra on the right
	original := left.Clone()
	left.Or(right)
	require.True(t, left.Has(2), "OR must not hide an extra page behind the inline page")
	require.Equal(t, []int{1, 2, 70}, collectBits(left))
	require.Equal(t, 3, left.Len())
	require.True(t, left.Contains(right))
	require.Equal(t, []int{1}, collectBits(original), "COW must also isolate the inline word")
	left.Or(left)
	require.Equal(t, []int{1, 2, 70}, collectBits(left), "self-union is idempotent")
}

func TestBitVectorRandomUnionsMatchSet(t *testing.T) {
	rng := rand.New(rand.NewSource(17))
	for trial := 0; trial < 100; trial++ {
		left, right := NewBitVector(), NewBitVector()
		expected := make(map[int]bool)
		for i := 0; i < 64; i++ {
			index := rng.Intn(512)
			if i%2 == 0 {
				left.Set(index)
			} else {
				right.Set(index)
			}
			expected[index] = true
		}
		before := collectBits(left)
		merged := left.Clone()
		merged.Or(right)
		want := make([]int, 0, len(expected))
		for index := range expected {
			want = append(want, index)
			require.True(t, merged.Has(index), "trial=%d index=%d", trial, index)
		}
		sort.Ints(want)
		require.Equal(t, want, collectBits(merged), "trial=%d", trial)
		require.Equal(t, len(expected), merged.Len())
		require.Equal(t, before, collectBits(left))
		require.True(t, merged.Contains(left))
		require.True(t, merged.Contains(right))
	}
}

func mustBits(indices ...int) *BitVector {
	v := NewBitVector()
	for _, i := range indices {
		v.Set(i)
	}
	return v
}

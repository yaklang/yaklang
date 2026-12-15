package ssa

import (
	"fmt"
	"math/rand"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResidentIndexPublication(t *testing.T) {
	for _, size := range []int{2, 63, 64, 65, 512, 4096} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			index := newResidentIndex()
			var ids []int64
			for i := 1; i <= size; i++ {
				x := int64(i%39 + 1)
				appendResidentIndex(index, "shared", x)
				ids = append(ids, x)
			}
			old, _ := index.Get("shared")
			before := slices.Clone(ids)
			for _, id := range []int64{1, 2, 8, 1, 30} {
				removeResidentIndex(index, "shared", id)
				ids = slices.DeleteFunc(ids, func(n int64) bool { return n == id })
				appendResidentIndex(index, "shared", id)
				ids = append(ids, id)
			}
			require.Equal(t, before, old)
			byName := index.ValuesMatching(func(k string) bool { return k == "shared" })
			require.Equal(t, [][]int64{ids}, byName)
			current, _ := index.Get("shared")
			require.Equal(t, ids, current)
			removeResidentIndex(index, "shared", 4000)
			unchanged, _ := index.Get("shared")
			require.Same(t, &current[0], &unchanged[0])
			removeResidentIndex(index, "shared", 30)
			appendResidentIndex(index, "shared", 70)
			require.Equal(t, ids, byName[0])
			live, _ := index.Get("shared")
			require.Equal(t, append(slices.Clone(ids[:len(ids)-1]), 70), live)
		})
	}
}

func TestResidentIndexWriteBursts(t *testing.T) {
	random := rand.New(rand.NewSource(17))
	ix := newResidentIndex()
	model := map[string][]int64{}
	for i := 0; i < 40000; i++ {
		key := string(rune('a' + random.Intn(3)))
		id := int64(random.Intn(400) + 1)
		if random.Intn(3) == 0 {
			removeResidentIndex(ix, key, id)
			model[key] = slices.DeleteFunc(model[key], func(x int64) bool { return x == id })
		} else {
			appendResidentIndex(ix, key, id)
			model[key] = append(model[key], id)
		}
		if i%1999 == 0 || i == 39999 {
			for name, want := range model {
				got, _ := ix.Get(name)
				require.True(t, slices.Equal(want, got), "after %d operations (%s)", i, name)
			}
		}
	}
}

func TestResidentIndexConcurrentSnapshots(t *testing.T) {
	index := newResidentIndex()
	for id := int64(1); id <= 256; id++ {
		appendResidentIndex(index, "x", id)
	}
	var wg sync.WaitGroup
	for j := 0; j < 4; j++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				ids, _ := index.Get("x")
				if len(ids) < 255 || len(ids) > 256 {
					t.Errorf("snapshot length %d", len(ids))
					return
				}
				var seen [257]bool
				for _, id := range ids {
					if id <= 0 || id > 256 || seen[id] {
						t.Errorf("bad ID %d", id)
						return
					}
					seen[id] = true
				}
			}
		}()
	}
	for i := 0; i < 2048; i++ {
		id := int64(1 + i%256)
		removeResidentIndex(index, "x", id)
		appendResidentIndex(index, "x", id)
	}
	wg.Wait()
	ids, _ := index.Get("x")
	require.Len(t, ids, 256)
	for i, id := range ids {
		require.Equal(t, int64(i+1), id)
	}
}

package ssa

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMemInstructionStoreDenseOverwriteDeleteSparseAndRace(t *testing.T) {
	store := newInstructionStore(nil, nil, ProgramCacheMemory, nil, 0)
	require.NotNil(t, store.memPages)

	ids := []int64{
		1,                     // page 0, slot 1
		4095,                  // page 0, last slot
		4096,                  // page 1, slot 0
		8193,                  // page 2, slot 1
		memInstMaxDense - 1,   // last dense slot
		memInstMaxDense,       // first sparse ID
		memInstMaxDense + 777, // deeper sparse ID
	}
	for _, id := range ids {
		c := NewConst(id)
		c.SetId(id)
		store.Set(c)
	}
	require.Equal(t, len(ids), store.Count())

	for _, id := range ids {
		got := store.Get(id)
		require.NotNil(t, got, "id=%d", id)
		require.Equal(t, id, got.GetId())
	}

	// Overwriting an initial in-page slot must box cleanly without double-counting.
	updated := NewConst(int64(999999))
	updated.SetId(1)
	store.Set(updated)
	require.Equal(t, len(ids), store.Count())
	got1, ok1 := ToConstInst(store.Get(1))
	require.True(t, ok1)
	require.EqualValues(t, int64(999999), got1.GetRawValue())

	// Delete across dense and sparse boundaries.
	store.Delete(4096)
	store.Delete(memInstMaxDense)
	require.Equal(t, len(ids)-2, store.Count())
	require.Nil(t, store.Get(4096))
	require.Nil(t, store.Get(memInstMaxDense))
	require.NotNil(t, store.Get(memInstMaxDense+777))

	// Concurrent Set/Get/Delete/Count across distinct pages + sparse keys under -race.
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		worker := int64(g)
		wg.Add(1)
		go func() {
			defer wg.Done()
			base := worker*memInstPageSize + 10
			sparseID := memInstMaxDense + 1000 + worker
			for iter := int64(0); iter < 32; iter++ {
				denseID := base + iter
				c := NewConst(denseID)
				c.SetId(denseID)
				store.Set(c)
				if iter%2 == 0 {
					c2 := NewConst(denseID + 1)
					c2.SetId(denseID)
					store.Set(c2)
				}
				_ = store.Get(denseID)

				sc := NewConst(sparseID + iter)
				sc.SetId(sparseID)
				store.Set(sc)
				_ = store.Get(sparseID)
				_ = store.Count()
			}
			store.Delete(base)
			store.Delete(sparseID)
		}()
	}
	wg.Wait()
}

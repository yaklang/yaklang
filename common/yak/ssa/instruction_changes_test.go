package ssa

import (
	"github.com/stretchr/testify/require"
	"sync"
	"testing"
)

func TestConcurrentInstructionChanges(t *testing.T) {
	var table instructionChanges[int64]
	var wg sync.WaitGroup
	const n = 24
	var results [n]int64
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := int64(i + 1)
			results[i] = table.remember(500, id)
			table.remember(id, id)
			table.Delete(id)
		}(i)
	}
	wg.Wait()
	first, ok := table.Load(500)
	require.True(t, ok)
	for _, r := range results {
		require.Equal(t, first, r)
	}
	require.Equal(t, []int64{500}, table.ids())
	table.Delete(500)
	require.EqualValues(t, -1, table.remember(500, -1))
	snapshot := table.ids()
	table.clear()
	require.Empty(t, table.ids())
	require.Equal(t, []int64{500}, snapshot)
	require.EqualValues(t, 48, table.remember(500, 48))
}
func BenchmarkInstructionChangesMixed(b *testing.B) {
	var table instructionChanges[struct{}]
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		id := int64(i%65536 + 1)
		if i%65536 == 0 {
			table.clear()
		}
		table.remember(id, struct{}{})
		table.Load(id + 1)
		table.Load(id)
		if i%4 == 0 {
			table.Delete(id)
		}
	}
}

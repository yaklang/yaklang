package sfvm

import (
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIncludeWorkBudgetConcurrentDistinctAdmissions(t *testing.T) {
	var canceled atomic.Int32
	root := NewScanWorkBudget(1, 0, func() { canceled.Add(1) })
	require.False(t, root.EnterDistinctWork("admitted"))
	child := root.BeginInclude(false, nil)
	require.False(t, child.EnterDistinctWork("admitted"))

	// An already charged key stays free at the boundary. A new key must
	// be rejected for every concurrent visitor, including the first.
	start := make(chan struct{})
	var admitted atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if !child.EnterDistinctWork("rejected") {
				admitted.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	require.Zero(t, admitted.Load())
	require.EqualValues(t, 1, canceled.Load())
	require.EqualValues(t, 1, root.Visited())
	require.Zero(t, root.IncludeWorkVisited())
	require.True(t, root.IncludeTruncated())
}

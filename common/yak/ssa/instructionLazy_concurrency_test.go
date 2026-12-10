package ssa

import (
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// Subprograms share one ProgramCache, so the compile-unit pipeline builds
// several libraries concurrently while resolving variables on the same lazy
// instruction. GetVariable restored and cached into a per-instruction map with
// no lock; concurrent misses wrote it at the same time and killed the engine
// with "fatal error: concurrent map writes" (apache/iotdb). Even without the
// fatal, every miss built its own Variable for the same name. Drive 32 callers
// through the miss path so both regressions surface.
func TestLazyInstructionGetVariableConcurrent(t *testing.T) {
	prog := newResidentDeltaProgram(t)
	builder := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	value := builder.EmitUndefined("shared")
	builder.Finish()

	store := prog.Cache.instructions
	require.NoError(t, store.residentCache.Flush(false))
	ir := ssadb.GetIrCodeItemById(ssadb.GetDB(), prog.Name, value.GetId())
	require.NotNil(t, ir)
	raw, err := NewLazyInstructionFromIrCode(ir, prog)
	require.NoError(t, err)
	lazy, ok := ToLazyInstruction(raw)
	require.True(t, ok)
	require.NotNil(t, lazy)

	const (
		workers   = 32
		perWorker = 8
	)
	start := make(chan struct{})
	variables := make([][]*Variable, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			<-start
			got := make([]*Variable, 0, perWorker)
			for j := 0; j < perWorker; j++ {
				// Every worker asks for the same names, so the first access
				// for each name is a cache miss that inserts into the map.
				got = append(got, lazy.GetVariable(fmt.Sprintf("field-%d", j)))
			}
			variables[worker] = got
		}(i)
	}
	close(start)
	wg.Wait()

	for worker, got := range variables {
		require.Len(t, got, perWorker, "worker %d", worker)
		for j, variable := range got {
			require.NotNil(t, variable, "worker %d variable %d", worker, j)
			require.Equal(t, fmt.Sprintf("field-%d", j), variable.GetName())
		}
	}
	// Every call for one name must observe the same restored variable. Without
	// the re-check under the write lock, concurrent misses each build their own
	// Variable and the last write wins, so callers disagree on the version.
	for j := 0; j < perWorker; j++ {
		first := variables[0][j]
		for worker := 1; worker < workers; worker++ {
			require.Same(t, first, variables[worker][j], "field-%d worker %d", j, worker)
		}
	}
}

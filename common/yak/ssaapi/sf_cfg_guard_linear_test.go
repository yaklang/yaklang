package ssaapi

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func newCfgGuardLinearTestProgram(t *testing.T) *ssa.Program {
	t.Helper()
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("cfg-guard-linear"))
	require.NoError(t, err)
	return ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, nil, "", 1)
}

// buildCfgGuardLinearTestFunction builds an in-memory function from block
// indexes. Succs and Preds are filled symmetrically because both the guard
// scan and the dominator algorithms read them.
func buildCfgGuardLinearTestFunction(t *testing.T, prog *ssa.Program, blockCount int, edges [][2]int) (*ssa.Function, []*ssa.BasicBlock) {
	t.Helper()
	fn := ssa.NewFunctionWithType("main", nil)
	fn.SetProgram(prog)
	prog.SetVirtualRegister(fn)

	blocks := make([]*ssa.BasicBlock, blockCount)
	for i := range blocks {
		blocks[i] = fn.NewBasicBlock(fmt.Sprintf("b%d", i))
	}
	for _, edge := range edges {
		from, to := blocks[edge[0]], blocks[edge[1]]
		from.Succs = append(from.Succs, to.GetId())
		to.Preds = append(to.Preds, from.GetId())
	}
	fn.EnterBlock = blocks[0].GetId()
	fn.ExitBlock = blocks[blockCount-1].GetId()
	return fn, blocks
}

func cfgGuardForwardReachable(fn *ssa.Function, from, to int64) bool {
	if fn == nil || from <= 0 || to <= 0 {
		return false
	}
	if from == to {
		return true
	}
	seen := map[int64]struct{}{from: {}}
	queue := []int64{from}
	for qi := 0; qi < len(queue); qi++ {
		block, ok := fn.GetBasicBlockByID(queue[qi])
		if !ok || block == nil {
			continue
		}
		for _, succ := range block.Succs {
			if succ <= 0 {
				continue
			}
			if succ == to {
				return true
			}
			if _, dup := seen[succ]; dup {
				continue
			}
			seen[succ] = struct{}{}
			queue = append(queue, succ)
		}
	}
	return false
}

// TestCfgGuardBlockIndexMatchesForwardReachability locks in that the one-pass
// reverse index answers exactly what the previous per-block BFS did. The CFG
// has a diamond, a loop back edge and a shared merge, which is the shape that
// made the old implementation quadratic.
func TestCfgGuardBlockIndexMatchesForwardReachability(t *testing.T) {
	prog := newCfgGuardLinearTestProgram(t)
	fn, blocks := buildCfgGuardLinearTestFunction(t, prog, 6, [][2]int{
		{0, 1}, {0, 2}, // entry diamond
		{1, 3}, {2, 3}, // merge
		{3, 4},
		{4, 3}, // loop back edge
		{4, 5}, // exit
	})

	for sink := range blocks {
		index := buildCfgGuardBlockIndex(fn, blocks[sink].GetId(), nil)
		for source := range blocks {
			got := index.reachesSink(blocks[source].GetId())
			want := cfgGuardForwardReachable(fn, blocks[source].GetId(), blocks[sink].GetId())
			require.Equalf(t, want, got, "sink=%d source=%d", sink, source)
		}
		require.False(t, index.reachesSink(0))
		require.False(t, index.reachesSink(-1))
	}

	index := buildCfgGuardBlockIndex(fn, blocks[5].GetId(), nil)
	for source := range blocks {
		got := index.reachesExit(blocks[source].GetId())
		want := cfgGuardForwardReachable(fn, blocks[source].GetId(), fn.ExitBlock)
		require.Equalf(t, want, got, "exit source=%d", source)
	}
}

func TestCfgGuardsLoopTargetsCached(t *testing.T) {
	prog := newCfgGuardLinearTestProgram(t)
	fn, blocks := buildCfgGuardLinearTestFunction(t, prog, 4, [][2]int{
		{0, 1}, {1, 2}, {2, 1}, {2, 3},
	})
	blocks[2].SetName(ssa.LoopExit + "-1")
	blocks[3].SetName(ssa.LoopLatch + "-1")

	apiProgram := &Program{Program: prog}
	exits, latches := cfgGuardsLoopBreakContinueTargetsCached(apiProgram, fn, nil)
	require.Contains(t, exits, blocks[2].GetId())
	require.Contains(t, latches, blocks[3].GetId())

	// The second call must serve the same immutable maps from the program cache.
	exits2, latches2 := cfgGuardsLoopBreakContinueTargetsCached(apiProgram, fn, nil)
	require.Equal(t, exits, exits2)
	require.Equal(t, latches, latches2)
}

// TestDomCachePostDominatorsLazyAndCancellable verifies two properties the
// moodle fix depends on: a dom cache build no longer pays for post-dominators,
// and a cancelled build is not published, so a later rule can retry.
func TestDomCachePostDominatorsLazyAndCancellable(t *testing.T) {
	prog := newCfgGuardLinearTestProgram(t)
	fn, _ := buildCfgGuardLinearTestFunction(t, prog, 5, [][2]int{
		{0, 1}, {0, 2}, {1, 3}, {2, 3}, {3, 4},
	})
	apiProgram := &Program{Program: prog}

	cache := loadOrBuildDomCache(apiProgram, fn.GetId())
	require.NotNil(t, cache.ensureIDom(apiProgram, fn.GetId(), nil))
	require.True(t, cache.idomDone)
	require.False(t, cache.postDone, "post-dominators must not be built by an idom-only query")

	require.NotNil(t, cache.ensurePostIDom(apiProgram, fn.GetId(), nil))
	require.True(t, cache.postDone)

	cancelled := &domCache{}
	calls := 0
	require.Nil(t, cancelled.ensureIDom(apiProgram, fn.GetId(), func() bool {
		calls++
		return calls > 2
	}))
	require.False(t, cancelled.idomDone, "a cancelled build must stay retryable")

	require.NotNil(t, cancelled.ensureIDom(apiProgram, fn.GetId(), nil))
	require.True(t, cancelled.idomDone)
}

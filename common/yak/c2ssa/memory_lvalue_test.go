package c2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestProjectionBaseUsesFirstLocalLoadAddress(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile)
	require.NoError(t, err)
	prog := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, nil, "", 1)
	b := &astbuilder{FunctionBuilder: prog.GetAndCreateFunctionBuilder("", string(ssa.MainFunctionName))}
	site := b.EmitConstInst(7)
	first := b.EmitUndefined("first")
	second := b.EmitUndefined("second")
	b.recordMemoryRead(site, first, site.GetType())
	b.recordMemoryRead(site, second, site.GetType())

	require.Same(t, first, b.projectionBase(site))
	ops := prog.MemFacts().OpsByKinds(ssadb.MemOpLoad)
	require.Len(t, ops, 2)
	require.Equal(t, first.GetId(), ops[0].TargetID)
	require.Equal(t, second.GetId(), ops[1].TargetID)

	// A different file builder must not consult the shared program's facts.
	other := &astbuilder{FunctionBuilder: b.FunctionBuilder}
	require.Same(t, site, other.projectionBase(site))
}

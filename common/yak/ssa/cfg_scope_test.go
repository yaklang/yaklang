package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa/ssautil"
)

type detachAfterHeadLookup struct {
	ScopeIF
	block *BasicBlock
}

func (s *detachAfterHeadLookup) GetHead() ssautil.ScopedVersionedTableIF[Value] {
	head := s.ScopeIF.GetHead()
	s.block.ScopeTable = nil
	return head
}

func TestFreeValueKeepsHeadScopeAcrossBlockDetach(t *testing.T) {
	prog := newDeferredBuildTestProgram(t, "free-value-head")
	builder := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	block := builder.CurrentBlock
	head := block.ScopeTable.GetHead()
	block.ScopeTable = &detachAfterHeadLookup{ScopeIF: block.ScopeTable, block: block}
	param := builder.BuildFreeValue("captured")
	require.NotNil(t, param)
	require.Same(t, param, head.ReadValue("captured"))
}

func TestBuildSyntaxBlockRestoresMissingEntryScope(t *testing.T) {
	prog := newDeferredBuildTestProgram(t, "missing-cfg-scope")
	builder := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	require.NotNil(t, builder.CurrentBlock)
	builder.CurrentBlock.ScopeTable = nil

	require.NotPanics(t, func() {
		builder.BuildSyntaxBlock(func() {})
	})
	require.NotNil(t, builder.CurrentBlock.ScopeTable)
}

func TestIfBuilderKeepsScopeAfterFinishedEntry(t *testing.T) {
	prog := newDeferredBuildTestProgram(t, "finished-if-entry")
	builder := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	require.NotNil(t, builder.CurrentBlock)
	builder.CurrentBlock.finish = true

	require.NotPanics(t, func() {
		builder.CreateIfBuilder().AppendItem(
			func() Value { return builder.EmitConstInst(true) },
			func() {},
		).Build()
	})
	require.NotNil(t, builder.CurrentBlock.ScopeTable)
}

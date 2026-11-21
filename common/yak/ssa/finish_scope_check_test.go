package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Finish asks whether a side effect's name is a local variable. A persisted
// value cannot answer that question: its scope table is not restored, so the
// lookup returns nil either way. Materializing the value only to read a nil
// scope turned one Go compile batch into a database round trip per side effect
// and crawled at about 745 IR rows per minute.
func TestBlockForScopeCheckDoesNotMaterialize(t *testing.T) {
	lazy := &LazyInstruction{}
	require.Nil(t, blockForScopeCheck(lazy))
	require.Nil(t, lazy.Instruction, "the scope check must not load the instruction")
}

func TestCachedBlockReadsMaterializedInstruction(t *testing.T) {
	prog := newSplitWriteProgram(t)
	builder := prog.NewFunction("cachedBlock").GetOrCreateBuilder()
	instruction := builder.EmitConstInst(1)
	block := builder.CurrentBlock
	require.NotNil(t, block)
	require.Same(t, block, (&LazyInstruction{Instruction: instruction}).CachedBlock())
}

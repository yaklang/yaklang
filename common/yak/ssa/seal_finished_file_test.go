package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A chunk boundary seals the functions that can no longer receive emissions,
// so the release walk may drop their bodies instead of waiting for the whole
// package to finish.
func TestSealFinishedFunctionsSkipsUnfinishedAndEntryPoints(t *testing.T) {
	prog := newSplitWriteProgram(t)

	finished := prog.NewFunction("finishedAtChunkBoundary")
	require.NotNil(t, finished.GetOrCreateBuilder().EmitConstInst(1))
	finished.Finish()

	unfinished := prog.NewFunction("stillBuilding")
	require.NotNil(t, unfinished.GetOrCreateBuilder().EmitConstInst(2))

	initFn := prog.NewFunction("init")
	require.NotNil(t, initFn.GetOrCreateBuilder().EmitConstInst(3))
	initFn.Finish()

	prog.SealFinishedFunctions()

	require.True(t, finished.IsCompileSealed())
	require.False(t, unfinished.IsCompileSealed(), "an unfinished function can still receive emissions")
	require.False(t, initFn.IsCompileSealed(), "init appends from several files of one package")
}

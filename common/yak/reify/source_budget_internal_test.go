package reify

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
)

func TestSourceBudgetDoesNotDisassembleParsedFunctions(t *testing.T) {
	ctx := context.Background()
	a := prefixedCallArtifact(t)
	defer a.Close()
	f, err := asm2lowir.Parse(ctx, a, asm2lowir.WithFunction("f"))
	require.NoError(t, err)
	g, err := asm2lowir.Parse(ctx, a, asm2lowir.WithFunction("g"))
	require.NoError(t, err)
	// As in caller/callee expansion, the second body was decoded separately.
	mergeLowIR(f.IR, g.IR)
	a.Parser = nil // No second decode is possible, even for the summary.
	result := &Result{Artifact: a}
	_, err = sourceBudget(ctx, result, f, Config{MaxInstructions: 1})
	var limit *InstructionLimitError
	require.ErrorAs(t, err, &limit)
	require.Equal(t, 2, limit.Count) // one prefixed CALL and one RET, not LowIR ops
	summarized, err := sourceBudget(ctx, result, f, Config{MaxInstructions: 1, SourceSummary: true})
	require.NoError(t, err)
	require.True(t, summarized)
	require.Equal(t, 2, result.Instructions)
	require.Len(t, result.Summary.Boundaries, 2)
}

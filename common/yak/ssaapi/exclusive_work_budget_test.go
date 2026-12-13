package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
)

func TestDataflowChargesInstructionOncePerCallContext(t *testing.T) {
	program, err := Parse("x = 1\ny = 2")
	require.NoError(t, err)
	value := program.Ref("x")[0]
	budget := sfvm.NewRuleWorkBudget(2, nil)
	analysis := NewAnalyzeContext(WithExclusiveWorkBudget(budget))
	require.False(t, analysis.exceedsWorkBudget(value))
	require.False(t, analysis.exceedsWorkBudget(value.NewValue(value.getValue())))
	otherDescent := NewAnalyzeContext(WithExclusiveWorkBudget(budget))
	require.False(t, otherDescent.exceedsWorkBudget(value))
	require.EqualValues(t, 1, budget.Visited())
	analysis.crossProcessStack.Push(crossProcessEdge{1, 2, 3, 4})
	require.False(t, analysis.exceedsWorkBudget(value))
	require.EqualValues(t, 2, budget.Visited())
	require.True(t, analysis.exceedsWorkBudget(program.Ref("y")[0]))
}

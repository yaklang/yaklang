package ssaapi

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// TestProgramWideSearchStopsAtWorkBudget locks the fix for program-wide name
// searches: `/regex/`, `name()` and `glob*` enumerate every instruction whose
// name matches, and on a large project that is the heaviest single opcode. The
// search must charge each admitted hit to the rule work budget and stop as soon
// as the budget is exhausted, so `--rule-work-limit` can bail before the value
// set (and the include result built from it) exhausts memory.
func TestProgramWideSearchStopsAtWorkBudget(t *testing.T) {
	program, err := Parse(
		`a1 = 1; a2 = 2; a3 = 3; a4 = 4; a5 = 5; a6 = 6;`,
		WithLanguage(ssaconfig.Yak),
	)
	require.NoError(t, err)

	const limit = 3
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	budget := sfvm.NewRuleWorkBudget(limit, cancel)
	ctx = sfvm.WithWorkBudgetContext(ctx, budget)

	_, values, err := program.RegexpMatch(ctx, ssadb.NameMatch, `a`)
	require.NoError(t, err)
	require.True(t, budget.Exceeded(), "a program-wide search must charge the rule work budget")
	require.LessOrEqual(t, sfvm.ValuesLen(values), limit)
	require.Greater(t, budget.Visited(), int64(limit))
}

// TestProgramWideSearchWithoutBudgetIsNotTruncated is the control: an
// unlimited query keeps returning every match.
func TestProgramWideSearchWithoutBudgetIsNotTruncated(t *testing.T) {
	program, err := Parse(
		`a1 = 1; a2 = 2; a3 = 3; a4 = 4; a5 = 5; a6 = 6;`,
		WithLanguage(ssaconfig.Yak),
	)
	require.NoError(t, err)

	_, values, err := program.RegexpMatch(context.Background(), ssadb.NameMatch, `a`)
	require.NoError(t, err)
	require.Greater(t, sfvm.ValuesLen(values), 3)
}

// TestProgramWideOpcodeScanStopsAtWorkBudget covers `*?{opcode: const}`-style
// fanout: it enumerates every instruction of an opcode in the program, which is
// hundreds of thousands of values on a large project. Those values must also be
// charged, or the budget cannot bound the scan.
func TestProgramWideOpcodeScanStopsAtWorkBudget(t *testing.T) {
	program, err := Parse(
		`a1 = 1; a2 = 2; a3 = 3; a4 = 4; a5 = 5; a6 = 6;`,
		WithLanguage(ssaconfig.Yak),
	)
	require.NoError(t, err)

	const limit = 2
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	budget := sfvm.NewRuleWorkBudget(limit, cancel)
	ctx = sfvm.WithWorkBudgetContext(ctx, budget)

	comparator := sfvm.NewOpcodeComparator(ctx)
	comparator.Opcodes = []ssa.Opcode{ssa.SSAOpcodeConstInst}
	values, _ := program.CompareOpcode(comparator)
	require.True(t, budget.Exceeded(), "an opcode-wide scan must charge the rule work budget")
	require.LessOrEqual(t, sfvm.ValuesLen(values), limit)
}

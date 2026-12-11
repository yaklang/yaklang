package syntaxflow_scan

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssabudget"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const scanTestGiB = int64(1) << 30

// scanBudgetTarget embeds the query interface so the budget only needs to see
// the size methods; the embedded nil is never called.
type scanBudgetTarget struct {
	ssaapi.SyntaxFlowQueryInstance
	ir       int
	lines    int
	language ssaconfig.Language
}

func (t *scanBudgetTarget) IRCount() int                    { return t.ir }
func (t *scanBudgetTarget) TotalLines() int                 { return t.lines }
func (t *scanBudgetTarget) GetLanguage() ssaconfig.Language { return t.language }
func (t *scanBudgetTarget) GetProgramName() string          { return "budget-target" }

func scanBudgetRules(heavy int64, heavyCount, lightCount int) []ssabudget.RuleCost {
	rules := make([]ssabudget.RuleCost, 0, heavyCount+lightCount)
	for i := 0; i < heavyCount; i++ {
		rules = append(rules, ssabudget.RuleCost{Class: ssabudget.RuleDataflowHeavy, Bytes: heavy})
	}
	for i := 0; i < lightCount; i++ {
		rules = append(rules, ssabudget.RuleCost{Class: ssabudget.RuleDataflowLight, Bytes: 600 << 20})
	}
	return rules
}

func scanBudgetMachine() ssabudget.Machine {
	return ssabudget.Machine{MemoryBytes: 21 * scanTestGiB, CPUCount: 12}
}

func TestScanWorkloadAggregatesEveryTarget(t *testing.T) {
	m := &scanManager{
		rulesCount: 10,
		ruleCosts:  scanBudgetRules(34*scanTestGiB/10, 1, 9),
	}
	targets := []ssaapi.SyntaxFlowQueryInstance{
		&scanBudgetTarget{ir: 3_975_502, lines: 1_482_045, language: ssaconfig.PHP},
		&scanBudgetTarget{ir: 1_000_000, lines: 400_000, language: ssaconfig.PHP},
	}
	w := m.scanWorkload(targets)
	require.Equal(t, int64(4_975_502), w.IRCount)
	require.Equal(t, int64(1_882_045), w.Lines)
	require.Equal(t, 20, w.TaskCount, "tasks are rules × targets")
	require.Equal(t, ssaconfig.PHP, ssaconfig.Language(w.Language))
	require.Len(t, w.Rules, 10)
}

func TestScanBudgetGoldenProjects(t *testing.T) {
	tests := []struct {
		name   string
		ir     int
		rules  []ssabudget.RuleCost
		want   int
		reason string
	}{
		{name: "moodle", ir: 3_975_502, rules: scanBudgetRules(34*scanTestGiB/10, 1, 9), want: 2, reason: "memory"},
		{name: "ambari", ir: 11_298_591, rules: scanBudgetRules(22*scanTestGiB/10, 1, 10), want: 1, reason: "memory"},
		{name: "dotcms", ir: 3_265_495, rules: scanBudgetRules(12*scanTestGiB, 1, 1), want: 1, reason: "memory"},
		{name: "joomla", ir: 894_428, rules: scanBudgetRules(600<<20, 0, 11), want: 11, reason: "cpu"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := &scanManager{rulesCount: int64(len(tt.rules)), ruleCosts: tt.rules}
			w := m.scanWorkload([]ssaapi.SyntaxFlowQueryInstance{
				&scanBudgetTarget{ir: tt.ir, lines: 1_000_000, language: ssaconfig.JAVA},
			})
			d := ssabudget.Resolve(scanBudgetMachine(), w)
			require.Equal(t, tt.want, d.Concurrency)
			require.Equal(t, tt.reason, d.Reason)
		})
	}
}

func TestScanExplicitConcurrencyPrecedence(t *testing.T) {
	cfg := &Config{Config: &ssaconfig.Config{
		SyntaxFlowScan: &ssaconfig.SyntaxFlowScanConfig{Concurrency: 2},
	}}
	m := &scanManager{Config: cfg}
	require.Equal(t, 2, m.explicitScanConcurrency())

	t.Setenv("YAK_SSA_SCAN_CONCURRENCY", "7")
	require.Equal(t, 2, m.explicitScanConcurrency(), "explicit config wins over the environment")

	m.Config = &Config{Config: &ssaconfig.Config{}}
	require.Equal(t, 7, m.explicitScanConcurrency())

	t.Setenv("YAK_SSA_SCAN_CONCURRENCY", "not-a-number")
	require.Zero(t, m.explicitScanConcurrency())
}

func TestScanBudgetDoesNotHardCodePHPFour(t *testing.T) {
	// The old PR returned 4 for any PHP target above one million lines. With a
	// small IR/rules footprint the formula must allow the CPU bound instead.
	m := &scanManager{rulesCount: 5, ruleCosts: scanBudgetRules(600<<20, 0, 5)}
	w := m.scanWorkload([]ssaapi.SyntaxFlowQueryInstance{
		&scanBudgetTarget{ir: 100_000, lines: 1_500_000, language: ssaconfig.PHP},
	})
	d := ssabudget.Resolve(scanBudgetMachine(), w)
	require.NotEqual(t, 4, d.Concurrency)
	require.Equal(t, 5, d.Concurrency, "five tasks bound the result")
}

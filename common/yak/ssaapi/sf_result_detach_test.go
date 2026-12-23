package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils/orderedmap"
)

// A struct scan streams risks through onRisk, so the result's frame and values
// are no longer needed. Detaching must still leave the summaries that stage
// metrics and post-scan lookups read, and GetValues must keep answering for the
// alert names.
func TestDetachExecutionGraphKeepsSummary(t *testing.T) {
	res := createEmptyResult()
	res.rule = &schema.SyntaxFlowRule{RuleName: "t"}
	summary := orderedmap.New()
	summary.Set("hit", 2)
	summary.Set("$source", 5)
	res.storeVariableSummary(&variableSummary{
		variable:      summary,
		alertVariable: []string{"hit"},
	})
	res.symbol.Set("hit", Values{})
	res.symbol.Set(unNameValueCacheKey, Values{})
	res.onRisk = []func(*schema.SSARisk, ...func(*gorm.DB) error){func(*schema.SSARisk, ...func(*gorm.DB) error) {}}
	res.riskMap["risk-1"] = &schema.SSARisk{Hash: "risk-1"}

	mem := sfvm.NewSFResult(res.rule, nil)
	mem.SymbolTable.Set("hit", sfvm.Values{})
	mem.SymbolTable.Set("$source", sfvm.Values{})
	mem.AlertSymbolTable.Set("hit", sfvm.Values{})
	res.memResult = mem

	require.True(t, res.DetachExecutionGraph())
	require.Zero(t, res.symbol.Count())
	require.Nil(t, res.onRisk)
	require.Nil(t, res.riskCountMap)
	require.Nil(t, res.riskPositions)

	require.Equal(t, []string{"hit"}, res.GetAlertVariables())
	require.Equal(t, 2, res.GetValueCount("hit"))
	require.Equal(t, 1, res.RiskCount())
	require.Equal(t, 2, res.GetValueCount("hit"))
	require.Zero(t, res.GetValueCount("$source"), "a trimmed summary reports no count for a variable it no longer serves")
	_, kept := res.memResult.SymbolTable.Get("hit")
	require.True(t, kept, "the alert name stays in the detached symbol table")
	_, dropped := res.memResult.SymbolTable.Get("$source")
	require.False(t, dropped, "non-alert symbols are released")
	require.Nil(t, res.GetValues("$source"))
	require.NotPanics(t, func() { res.GetValues("hit") })
	require.NotPanics(t, func() { res.GetUnNameValues() })
}

func TestDetachExecutionGraphDropsRiskFreeResult(t *testing.T) {
	res := createEmptyResult()
	require.False(t, res.DetachExecutionGraph(), "a result without risks can leave the scan")
}

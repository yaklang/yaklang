package sfreport

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
)

func sourceRuleRisk(t *testing.T, ruleID, title, solution, pattern string) *schema.SSARisk {
	t.Helper()
	rule := fmt.Sprintf(`desc(
  mode: "source"
  language: "general"
  title: %q
  title_zh: "规则 %s"
  level: "middle"
  rule_id: %q
  solution: %q
)
${/\.js$/}.pattern_regex(/%s/) as $hit
alert $hit for { title: "Marker found", level: "middle" }`, title, ruleID, ruleID, solution, pattern)
	target := ssaapi.NewSourceQueryTarget(t.Name(), map[string]string{
		"demo.js": "// " + pattern,
	})
	result, err := target.SyntaxFlowWithError(rule, ssaapi.QueryWithMemory())
	require.NoError(t, err)
	risks := result.GetRisks()
	require.Len(t, risks, 1)
	return risks[0]
}

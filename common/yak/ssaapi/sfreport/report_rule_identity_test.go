package sfreport

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
)

// Two independent rules may reuse one alert title. Their report identity must
// come from the rule, not from the alert text.
func TestReportKeepsRulesWithSharedAlertTitleApart(t *testing.T) {
	amber := sourceRuleRisk(t, "marker-amber", "Marker rule amber", "Review amber", "amber")
	violet := sourceRuleRisk(t, "marker-violet", "Marker rule violet", "Review violet", "violet")
	require.Equal(t, "marker-amber", amber.FromRule)
	require.Equal(t, "marker-violet", violet.FromRule)
	require.Equal(t, amber.Title, violet.Title)

	report := NewReport(IRifyReportType)
	require.NoError(t, report.ApplyRiskUpdate(schema.RiskUpdateItem{Mode: schema.RiskUpdateCreate, Risk: amber}))
	require.NoError(t, report.ApplyRiskUpdate(schema.RiskUpdateItem{Mode: schema.RiskUpdateCreate, Risk: violet}))

	require.Len(t, report.Rules, 2, "one report rule per source rule")
	require.Len(t, report.Risks, 2)
	require.Equal(t, "marker-amber", report.Risks[amber.Hash].RuleName)
	require.Equal(t, "marker-violet", report.Risks[violet.Hash].RuleName)
	require.Equal(t, "Review amber", report.Rules[0].Solution)
	require.Equal(t, "Review violet", report.Rules[1].Solution)
}

func TestSarifReportKeepsRulesWithSharedAlertTitleApart(t *testing.T) {
	amber := sourceRuleRisk(t, "marker-amber", "Marker rule amber", "Review amber", "amber")
	violet := sourceRuleRisk(t, "marker-violet", "Marker rule violet", "Review violet", "violet")
	require.Equal(t, "marker-amber", amber.FromRule)
	require.Equal(t, "marker-violet", violet.FromRule)

	report, err := NewSarifReport()
	require.NoError(t, err)
	require.NoError(t, report.ApplyRiskUpdate(schema.RiskUpdateItem{Mode: schema.RiskUpdateCreate, Risk: amber}))
	require.NoError(t, report.ApplyRiskUpdate(schema.RiskUpdateItem{Mode: schema.RiskUpdateCreate, Risk: violet}))

	require.Len(t, report.run.Results, 2)
	require.Len(t, report.driver.Rules, 2)
	require.Equal(t, "marker-amber", *report.run.Results[0].RuleID)
	require.Equal(t, "marker-violet", *report.run.Results[1].RuleID)
}

func TestSarifReportPreservesRiskRuleTags(t *testing.T) {
	report, err := NewSarifReport()
	require.NoError(t, err)
	require.NoError(t, report.ApplyRiskUpdate(schema.RiskUpdateItem{
		Mode: schema.RiskUpdateCreate,
		Risk: &schema.SSARisk{
			Hash: "risk", FromRule: "tagged-rule",
			RiskType: "category|first",
			Tags:     "first | second || cwe-79 | security",
			CWE:      schema.StringArray{"CWE-79", "89", "cwe-20|CWE-89"},
		},
	}))
	require.Len(t, report.driver.Rules, 1)
	require.Equal(t, []string{"security", "tagged-rule", "category", "first", "second", "CWE-79", "CWE-89", "CWE-20"},
		report.driver.Rules[0].Properties["tags"])
}

func TestSarifRuleTagsPreservesRuleMetadata(t *testing.T) {
	rule := &schema.SyntaxFlowRule{
		RuleName: "rule", Tag: "first|second|first|CWE-79",
		CWE: schema.StringArray{"cwe-79", "CWE-89"},
	}
	require.Equal(t, []string{"security", "rule", "first", "second", "CWE-79", "CWE-89"}, sarifRuleTags(rule, nil))
}

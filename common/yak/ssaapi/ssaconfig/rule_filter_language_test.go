package ssaconfig

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// TestGetRuleFilterLanguageSet covers the config contract the scan relies on:
// language groups and explicit language filters both contribute, aliases are
// canonicalized, and non-language groups (severity, OWASP taxonomy) do not.
func TestGetRuleFilterLanguageSet(t *testing.T) {
	cfg, err := New(ModeSyntaxFlowScan, WithRuleFilter(&ypb.SyntaxFlowRuleFilter{
		GroupNames: []string{"c", "cpp", "general", "critical", "OWASP 2021 A03:Injection"},
	}))
	require.NoError(t, err)
	require.Equal(t, map[Language]struct{}{C: {}, CPP: {}}, cfg.GetRuleFilterLanguageSet())

	cfg, err = New(ModeSyntaxFlowScan, WithRuleFilter(&ypb.SyntaxFlowRuleFilter{
		Language: []string{"c++", "javascript"},
	}))
	require.NoError(t, err)
	require.Equal(t, map[Language]struct{}{CPP: {}, TS: {}}, cfg.GetRuleFilterLanguageSet(),
		"a language filter is an explicit selection and aliases resolve to canonical values")

	cfg, err = New(ModeSyntaxFlowScan, WithRuleFilter(&ypb.SyntaxFlowRuleFilter{
		GroupNames: []string{"critical", "high"},
	}))
	require.NoError(t, err)
	require.Nil(t, cfg.GetRuleFilterLanguageSet(), "severity-only filters stay program-language based")

	cfg, err = New(ModeSyntaxFlowScan, WithRuleFilter(&ypb.SyntaxFlowRuleFilter{
		GroupNames: []string{"general"},
	}))
	require.NoError(t, err)
	require.Nil(t, cfg.GetRuleFilterLanguageSet(), "general is always allowed and is not an allowlist entry")

	cfg, err = New(ModeSyntaxFlowScan)
	require.NoError(t, err)
	require.Nil(t, cfg.GetRuleFilterLanguageSet(), "no rule filter means no language allowlist")
}

package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// TestRuleLanguagesForDeclaredFrontends is the C/C++ configuration contract:
// every frontend declares at least its own language, a C program runs only C
// rules, and a C++ program additionally runs C rules. General rules are never
// part of the set because they run for every language.
func TestRuleLanguagesForDeclaredFrontends(t *testing.T) {
	for _, raw := range ssaconfig.GetAllSupportedLanguages() {
		language, err := ssaconfig.ValidateLanguage(raw)
		require.NoError(t, err)
		require.Contains(t, RuleLanguagesFor(language), language,
			"%s must declare at least its own rule language", raw)
		require.NotContains(t, RuleLanguagesFor(language), ssaconfig.General,
			"general rules must stay outside GetRuleLanguages")
	}

	require.Equal(t, map[ssaconfig.Language]struct{}{ssaconfig.C: {}},
		RuleLanguagesFor(ssaconfig.C), "a C program runs only C rules")

	require.Equal(t, map[ssaconfig.Language]struct{}{ssaconfig.C: {}, ssaconfig.CPP: {}},
		RuleLanguagesFor(ssaconfig.CPP), "a C++ program runs C and C++ rules")

	require.Equal(t, map[ssaconfig.Language]struct{}{ssaconfig.JAVA: {}},
		RuleLanguagesFor(ssaconfig.JAVA), "a frontend without extra declarations stays on its own language")

	require.Nil(t, RuleLanguagesFor(""), "an unknown language does not restrict rules")
}

package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// TestRuleLanguagesForDeclaredFrontends is the C/C++ configuration contract:
// a C program runs only C rules, a C++ program runs C and C++ rules, and every
// other frontend stays on its own language.
func TestRuleLanguagesForDeclaredFrontends(t *testing.T) {
	require.Equal(t, map[ssaconfig.Language]struct{}{ssaconfig.C: {}},
		RuleLanguagesFor(ssaconfig.C), "a C program runs only C rules")

	require.Equal(t, map[ssaconfig.Language]struct{}{ssaconfig.C: {}, ssaconfig.CPP: {}},
		RuleLanguagesFor(ssaconfig.CPP), "a C++ program runs C and C++ rules")

	require.Equal(t, map[ssaconfig.Language]struct{}{ssaconfig.JAVA: {}},
		RuleLanguagesFor(ssaconfig.JAVA), "a frontend without declarations stays on its own language")

	require.Nil(t, RuleLanguagesFor(""), "an unknown language does not restrict rules")
}

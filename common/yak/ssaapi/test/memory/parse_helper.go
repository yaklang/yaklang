// Package memory holds the cross-language memory-analysis corpus.
//
// Each language directory keeps its samples under samples/ and asserts them
// with ssaapi + SyntaxFlow. A sample file is parsed on its own, so every case
// stays independent of the others.
package memory

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

// LoadSample reads samples/<name> and fails the test when the file is missing.
// The path is relative on purpose: `go test` runs inside the language package.
func LoadSample(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join("samples", name)
	raw, err := os.ReadFile(path)
	require.NoErrorf(t, err, "read sample %s", path)
	require.NotEmpty(t, string(raw), "sample %s is empty", path)
	return string(raw)
}

// Query parses one sample and runs one SyntaxFlow rule on it, in memory only.
func Query(t *testing.T, code, rule string, language ssaconfig.Language) *ssaapi.SyntaxFlowResult {
	t.Helper()
	var result *ssaapi.SyntaxFlowResult
	ssatest.CheckWithNameOnlyInMemory("", t, code, func(prog *ssaapi.Program) error {
		res, err := prog.SyntaxFlowWithError(rule)
		require.NoErrorf(t, err, "syntaxflow rule: %s", rule)
		result = res
		return nil
	}, ssaapi.WithLanguage(language))
	require.NotNil(t, result, "no syntaxflow result for %s", language)
	return result
}

// ExpectHit asserts that the rule reports at least one value in $name.
func ExpectHit(t *testing.T, code, rule string, language ssaconfig.Language, name string) {
	t.Helper()
	res := Query(t, code, rule, language)
	require.Positivef(t, res.GetValues(name).Len(),
		"expected a hit for $%s\nrule: %s\nvalues: %s", name, rule, res.GetValues(name).String())
}

// ExpectClean asserts that the rule reports nothing in $name.
func ExpectClean(t *testing.T, code, rule string, language ssaconfig.Language, name string) {
	t.Helper()
	res := Query(t, code, rule, language)
	require.Zero(t, res.GetValues(name).Len(),
		"expected no hit for $%s\nrule: %s\nvalues: %s", name, rule, res.GetValues(name).String())
}

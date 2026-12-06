// Package memtest holds the cross-language memory sample runners.
//
// Every language has one rule-based test: the rule must report the error
// samples and stay clean on the normal samples.
package memtest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// LoadSample reads samples/<name> from the current language package.
func LoadSample(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("samples", name))
	require.NoErrorf(t, err, "read sample %s", name)
	require.NotEmpty(t, raw, "sample %s is empty", name)
	return string(raw)
}

// parse parses one sample into an in-memory SSA program.
func parse(t *testing.T, code string, language ssaconfig.Language) *ssaapi.Program {
	t.Helper()
	prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(language))
	require.NoErrorf(t, err, "parse %s sample", language)
	require.NotNil(t, prog)
	return prog
}

// ruleHits returns the number of values reported as $hit by one rule.
func ruleHits(t *testing.T, code, rule string, language ssaconfig.Language) int {
	t.Helper()
	result := parse(t, code, language)
	res, err := result.SyntaxFlowWithError(rule)
	require.NoErrorf(t, err, "run rule %s", rule)
	return res.GetValues("hit").Len()
}

// ExpectHit requires at least one $hit value.
func ExpectHit(t *testing.T, code, rule string, language ssaconfig.Language) {
	t.Helper()
	require.Positive(t, ruleHits(t, code, rule, language), "rule must hit an error sample")
}

// ExpectClean requires no $hit value.
func ExpectClean(t *testing.T, code, rule string, language ssaconfig.Language) {
	t.Helper()
	require.Zero(t, ruleHits(t, code, rule, language), "rule must not report a normal sample")
}

// Package memtest holds the cross-language memory sample runners.
//
// Every language has one rule-based test: the rule must report the error
// samples and stay clean on the normal samples. Each language also declares how
// every file under samples/ is used, so a new sample cannot stay untested.
package memtest

import (
	"os"
	"path/filepath"
	"sort"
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

// Parse parses one sample into an in-memory SSA program.
func Parse(t *testing.T, code string, language ssaconfig.Language) *ssaapi.Program {
	t.Helper()
	prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(language))
	require.NoErrorf(t, err, "parse %s sample", language)
	require.NotNil(t, prog)
	return prog
}

// ruleHits returns the number of values reported as $hit by one rule.
func ruleHits(t *testing.T, code, rule string, language ssaconfig.Language) int {
	t.Helper()
	res, err := Parse(t, code, language).SyntaxFlowWithError(rule)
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

// SamplePair is one error sample and the normal sample that must stay clean
// under the same rule. Normal is empty for an error-only case.
type SamplePair struct {
	Error  string
	Normal string
}

// RuleSpec is one memory rule and every sample pair it decides.
type RuleSpec struct {
	Name  string
	Rule  string
	Pairs []SamplePair
}

// RunRules runs every rule over its sample pairs. The rule must hit the error
// sample and stay clean on the normal sample.
func RunRules(t *testing.T, lang ssaconfig.Language, specs []RuleSpec) {
	t.Helper()
	for _, spec := range specs {
		spec := spec
		t.Run(spec.Name, func(t *testing.T) {
			for _, pair := range spec.Pairs {
				pair := pair
				t.Run(pair.Error, func(t *testing.T) {
					ExpectHit(t, LoadSample(t, pair.Error), spec.Rule, lang)
					if pair.Normal != "" {
						ExpectClean(t, LoadSample(t, pair.Normal), spec.Rule, lang)
					}
				})
			}
		})
	}
}

// SampleUse records how one sample is covered: by a rule test, or by an
// explicit documented gap.
type SampleUse struct {
	Name string
	Why  string
}

// RequireSampleCoverage fails when a file under samples/ is missing from used,
// when used names a file that does not exist, or when a name repeats.
func RequireSampleCoverage(t *testing.T, used []SampleUse) {
	t.Helper()
	entries, err := os.ReadDir("samples")
	require.NoError(t, err)

	declared := make(map[string]string, len(used))
	for _, use := range used {
		require.NotEmptyf(t, use.Why, "sample %s must say how it is covered", use.Name)
		_, dup := declared[use.Name]
		require.Falsef(t, dup, "sample %s is declared twice", use.Name)
		declared[use.Name] = use.Why
	}

	var missing []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if _, ok := declared[entry.Name()]; !ok {
			missing = append(missing, entry.Name())
		}
	}
	sort.Strings(missing)
	require.Emptyf(t, missing, "samples without a test or a documented gap: %v", missing)

	for name := range declared {
		_, err := os.Stat(filepath.Join("samples", name))
		require.NoErrorf(t, err, "declared sample %s does not exist", name)
	}
}

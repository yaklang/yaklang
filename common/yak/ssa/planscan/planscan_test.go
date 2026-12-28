package planscan_test

import (
	"bytes"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/minirehs"
	_ "github.com/yaklang/yaklang/common/yak/bash/bash2ssa"
	_ "github.com/yaklang/yaklang/common/yak/cfamily/cunit"
	_ "github.com/yaklang/yaklang/common/yak/csharp/csharp2ssa"
	_ "github.com/yaklang/yaklang/common/yak/go2ssa"
	_ "github.com/yaklang/yaklang/common/yak/java/java2ssa"
	_ "github.com/yaklang/yaklang/common/yak/kotlin/kotlin2ssa"
	_ "github.com/yaklang/yaklang/common/yak/lua/lua2ssa"
	_ "github.com/yaklang/yaklang/common/yak/objc/objc2ssa"
	_ "github.com/yaklang/yaklang/common/yak/php/php2ssa"
	_ "github.com/yaklang/yaklang/common/yak/python/python2ssa"
	_ "github.com/yaklang/yaklang/common/yak/rust/rust2ssa"
	_ "github.com/yaklang/yaklang/common/yak/scala/scala2ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	_ "github.com/yaklang/yaklang/common/yak/swift/swift2ssa"
	_ "github.com/yaklang/yaklang/common/yak/typescript/ts2ssa"
	_ "github.com/yaklang/yaklang/common/yak/yak2ssa"
)

func TestRuleSetPrefilterQuality(t *testing.T) {
	expected := []string{
		"go", "java", "csharp", "python", "typescript", "php", "cfamily",
		"kotlin", "scala", "rust", "lua", "bash", "yak", "objc", "swift",
	}
	byName := make(map[string]*planscan.RuleSet)
	for _, rs := range planscan.RuleSets() {
		byName[rs.Name()] = rs
	}
	for _, name := range expected {
		t.Run(name, func(t *testing.T) {
			rs, ok := byName[name]
			require.Truef(t, ok, "missing production RuleSet %q (registered: %v)", name, sortedRuleSetNames(planscan.RuleSets()))
			info, err := rs.Info()
			require.NoError(t, err)
			require.Zerof(t, info.NumAlwaysOn, "RuleSet %s has always-on rules: %+v", name, info)
			require.Greater(t, info.NumPatterns, 0)
		})
	}
}

func sortedRuleSetNames(sets []*planscan.RuleSet) []string {
	out := make([]string, 0, len(sets))
	for _, rs := range sets {
		out = append(out, rs.Name())
	}
	return out
}

func TestRuleSetModeIsolationAndReuse(t *testing.T) {
	const (
		ruleAlways minirehs.PatternID = 0
		ruleDep    minirehs.PatternID = 1
	)
	rs := planscan.MustRuleSet("test-modes",
		planscan.Rule{ID: ruleAlways, Expr: `\balways\b`},
		planscan.Rule{ID: ruleDep, Expr: `\bdepOnly\b`, DependencyOnly: true},
	)
	src := []byte("always\n depOnly\n")

	partOnly, err := planscan.OpenSession(rs, rs.Allowed(false))
	require.NoError(t, err)
	defer partOnly.Close()
	full, err := planscan.OpenSession(rs, rs.Allowed(true))
	require.NoError(t, err)
	defer full.Close()

	matches, err := partOnly.Scan(src)
	require.NoError(t, err)
	require.Len(t, matches, 1)
	require.Equal(t, ruleAlways, matches[0].ID)

	matches, err = full.Scan(src)
	require.NoError(t, err)
	require.Len(t, matches, 2)

	// Reusing the same sessions must not let one mode leak into the other.
	for i := 0; i < 5; i++ {
		matches, err = partOnly.Scan(src)
		require.NoError(t, err)
		require.Len(t, matches, 1)
		require.Equal(t, ruleAlways, matches[0].ID)

		matches, err = full.Scan(src)
		require.NoError(t, err)
		require.Len(t, matches, 2)
	}

	// A session with all rules disabled still scans cleanly.
	none, err := planscan.OpenSession(rs, rs.Allowed(false))
	require.NoError(t, err)
	require.NoError(t, none.Close())
	require.NoError(t, none.Close(), "Close must be idempotent")
}

func TestSessionConcurrentSharedRuleSet(t *testing.T) {
	rs := planscan.MustRuleSet("test-concurrent",
		planscan.Rule{ID: 0, Expr: `\bpackage\s+[A-Za-z_][A-Za-z0-9_]*`},
		planscan.Rule{ID: 1, Expr: `(?m)^[ \t]*import\s+[A-Za-z_][A-Za-z0-9_.]*`, DependencyOnly: true},
	)
	src := []byte("package a\nimport a.b\npackage b\n")
	before := runtime.NumGoroutine()
	var wg sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			session, err := planscan.OpenSession(rs, rs.Allowed(worker%2 == 1))
			if err != nil {
				t.Errorf("open session: %v", err)
				return
			}
			for i := 0; i < 50; i++ {
				matches, err := session.Scan(src)
				if err != nil {
					t.Errorf("scan: %v", err)
					return
				}
				want := 2
				if worker%2 == 1 {
					want = 3
				}
				if len(matches) != want {
					t.Errorf("worker %d mode %d iteration %d: matches=%d want %d", worker, worker%2, i, len(matches), want)
					return
				}
			}
			if err := session.Close(); err != nil {
				t.Errorf("close: %v", err)
			}
		}(worker)
	}
	wg.Wait()
	runtime.GC()
	require.LessOrEqual(t, runtime.NumGoroutine(), before+4)
}

func maskBlanksOnlyComments(t *testing.T, src string, family planscan.CommentFamily, cfg planscan.MaskConfig, comments, preserved []string) {
	t.Helper()
	raw := []byte(src)
	masked := planscan.MaskComments(raw, family, cfg)
	require.Len(t, masked, len(raw), "masking must preserve byte offsets")
	require.Equal(t, strings.Count(src, "\n"), bytes.Count(masked, []byte("\n")), "masking must preserve newlines")
	for _, c := range comments {
		require.NotContainsf(t, string(masked), c, "comment %q must be masked", c)
	}
	for _, s := range preserved {
		require.Containsf(t, string(masked), s, "string %q must be preserved", s)
	}

	code := planscan.MaskCommentsAndStrings(raw, family, cfg)
	require.Len(t, code, len(raw))
	for _, s := range preserved {
		require.NotContainsf(t, string(code), s, "string %q must be masked in code mask", s)
	}
}

func TestCommentAndStringMasking(t *testing.T) {
	t.Run("c-family", func(t *testing.T) {
		src := "" +
			"package app // don't break\n" +
			"/* block import fake.A */\n" +
			"/* nested /* inner */ still comment */\n" +
			"var a = \"http://example.com /* not comment */\"\n" +
			"var b = `line1\n// not a comment\nimport \"fake\"\n`\n" +
			"var c = \"\"\"triple /* not comment */\nstill string\"\"\"\n" +
			"let r = r##\"raw \" # not comment\nmod fake;\"##\n" +
			"let q = R\"(\n#include \"fake.hpp\"\n)\"\n"
		maskBlanksOnlyComments(t, src, planscan.CommentFamilyC,
			planscan.MaskConfig{NestedBlockComments: true, RustLifetimes: true},
			[]string{"don't break", "block import fake.A", "nested /* inner */ still comment"},
			[]string{
				"\"http://example.com /* not comment */\"",
				"`line1\n// not a comment\nimport \"fake\"\n`",
				"\"\"\"triple /* not comment */\nstill string\"\"\"",
				"r##\"raw \" # not comment\nmod fake;\"##",
				"R\"(\n#include \"fake.hpp\"\n)\"",
			},
		)
	})

	t.Run("hash-python", func(t *testing.T) {
		src := "# import comment_only\n" +
			"\"\"\"doc # not comment\nimport fake\n\"\"\"\n" +
			"'''single doc # not comment'''\n" +
			"s = \"# not comment\"\n"
		maskBlanksOnlyComments(t, src, planscan.CommentFamilyHash, planscan.MaskConfig{},
			[]string{"import comment_only"},
			[]string{"\"\"\"doc # not comment\nimport fake\n\"\"\"", "'''single doc # not comment'''", "\"# not comment\""},
		)
	})

	t.Run("hash-bash-heredoc", func(t *testing.T) {
		src := "# source comment_only.sh\n" +
			"echo \"source fake.sh\"\n" +
			"cat <<EOF\nsource heredoc_only.sh\n# heredoc body\nEOF\n"
		maskBlanksOnlyComments(t, src, planscan.CommentFamilyHash,
			planscan.MaskConfig{HashBoundaryOnly: true, BashHeredoc: true},
			[]string{"source comment_only.sh", "source heredoc_only.sh", "# heredoc body"},
			[]string{"\"source fake.sh\""},
		)
	})

	t.Run("lua", func(t *testing.T) {
		src := "-- require(\"line_comment_only\")\n" +
			"--[=[ long comment require(\"long_comment_only\") ]=]\n" +
			"local a = \"-- not comment\"\n" +
			"local b = [[ -- not comment require(\"fake\") ]]\n"
		maskBlanksOnlyComments(t, src, planscan.CommentFamilyLua, planscan.MaskConfig{},
			[]string{"line_comment_only", "long comment", "long_comment_only"},
			[]string{"\"-- not comment\"", "[[ -- not comment require(\"fake\") ]]"},
		)
	})
}

func TestMaskSwiftRawStrings(t *testing.T) {
	src := []byte("let a = #\"import Fake\"#\nlet b = #\"\"\"\nimport Fake\n\"\"\"#\nlet c = import Real\n")
	masked := planscan.MaskCommentsAndStrings(src, planscan.CommentFamilyC, planscan.MaskConfig{SwiftRawStrings: true})
	require.NotContains(t, string(masked), "import Fake")
	require.Contains(t, string(masked), "import Real")
	require.Len(t, masked, len(src))
	require.Equal(t, bytes.Count(src, []byte("\n")), bytes.Count(masked, []byte("\n")))
}

func TestMaskCSharpInactive(t *testing.T) {
	src := []byte("namespace App {\n#if false\nusing Fake;\nnamespace Fake { }\n#else\nusing Real;\n#endif\n#if DEBUG\nusing DebugOnly;\n#endif\n}\n")
	masked := planscan.MaskCSharpInactive(src)
	require.Equal(t, len(src), len(masked))
	require.Equal(t, bytes.Count(src, []byte("\n")), bytes.Count(masked, []byte("\n")))
	require.NotContains(t, string(masked), "using Fake")
	require.NotContains(t, string(masked), "namespace Fake")
	require.Contains(t, string(masked), "using Real")
	require.Contains(t, string(masked), "using DebugOnly")
}

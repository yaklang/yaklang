package planscan_test

import (
	"regexp"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	_ "github.com/yaklang/yaklang/common/yak/bash/bash2ssa"
	_ "github.com/yaklang/yaklang/common/yak/c2ssa"
	_ "github.com/yaklang/yaklang/common/yak/cpp/cpp2ssa"
	_ "github.com/yaklang/yaklang/common/yak/csharp/csharp2ssa"
	_ "github.com/yaklang/yaklang/common/yak/erlang/erlang2ssa"
	_ "github.com/yaklang/yaklang/common/yak/fortran/fortran2ssa"
	_ "github.com/yaklang/yaklang/common/yak/go2ssa"
	_ "github.com/yaklang/yaklang/common/yak/java/java2ssa"
	_ "github.com/yaklang/yaklang/common/yak/kotlin/kotlin2ssa"
	_ "github.com/yaklang/yaklang/common/yak/lua/lua2ssa"
	_ "github.com/yaklang/yaklang/common/yak/objc/objc2ssa"
	_ "github.com/yaklang/yaklang/common/yak/perl/perl2ssa"
	_ "github.com/yaklang/yaklang/common/yak/php/php2ssa"
	_ "github.com/yaklang/yaklang/common/yak/python/python2ssa"
	_ "github.com/yaklang/yaklang/common/yak/rlang"
	_ "github.com/yaklang/yaklang/common/yak/ruby/ruby2ssa"
	_ "github.com/yaklang/yaklang/common/yak/rust/rust2ssa"
	_ "github.com/yaklang/yaklang/common/yak/scala/scala2ssa"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	_ "github.com/yaklang/yaklang/common/yak/swift/swift2ssa"
	_ "github.com/yaklang/yaklang/common/yak/typescript/ts2ssa"
	_ "github.com/yaklang/yaklang/common/yak/yak2ssa"
)

func TestRuleSetRegistrationValidationAndConcurrency(t *testing.T) {
	require.Panics(t, func() {
		planscan.NewPlanner(planscan.PlannerConfig{
			Name: "bad-duplicate", Rules: []planscan.RuleSpec{{ID: 0, Expr: `a`}, {ID: 0, Expr: `b`}},
		})
	})
	require.Panics(t, func() {
		planscan.NewPlanner(planscan.PlannerConfig{
			Name: "bad-out-of-range", Rules: []planscan.RuleSpec{{ID: 3, Expr: `a`}},
		})
	})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			name := "concurrent-reg-" + string(rune('a'+i))
			rs := planscan.NewPlanner(planscan.PlannerConfig{
				Name: name, Rules: []planscan.RuleSpec{{ID: 0, Expr: `token`}},
			})
			require.NotNil(t, rs)
		}(i)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			_ = planscan.RuleSets()
		}
	}()
	wg.Wait()
}

func TestRuleSetPrefilterQuality(t *testing.T) {
	names := map[string]bool{}
	for _, rs := range planscan.RuleSets() {
		names[rs.Name()] = true
		info, err := rs.Info()
		require.NoError(t, err, rs.Name())
		require.Zero(t, info.NumAlwaysOn, "%s must not have always-on rules", rs.Name())
		require.Positive(t, info.NumPatterns, rs.Name())
	}
	for _, name := range []string{
		"bash", "cfamily", "csharp", "erlang", "fortran", "go", "java", "kotlin",
		"lua", "objc", "perl", "php", "python", "r", "ruby", "rust", "scala",
		"swift", "typescript", "yak",
	} {
		require.True(t, names[name], "missing production rule set %s", name)
	}
}

func TestPlannerConcurrentSharedRuleSet(t *testing.T) {
	vf := filesys.NewVirtualFs()
	require.NoError(t, vf.WriteFile("a.go", []byte("package main\nimport \"fmt\"\n"), 0o644))
	planner := planscan.NewPlanner(planscan.PlannerConfig{
		Name: "test-concurrent-plan", Extensions: []string{".go"},
		Rules: []planscan.RuleSpec{{ID: 0, Role: planscan.RolePackage,
			Expr:      `(?m)^package[ \t]+([A-Za-z_][A-Za-z0-9_]*)`,
			ExtractRe: regexp.MustCompile(`(?m)^package[ \t]+([A-Za-z_][A-Za-z0-9_]*)`)}},
	})
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			units, edges := planner.Plan(vf, []string{"a.go"}, ssa.UnitPlanOptions{IncludeDependencies: true})
			require.Len(t, units, 1)
			require.Empty(t, edges)
		}()
	}
	wg.Wait()
}

package planscan_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
)

func TestDynamicFallbackContainment(t *testing.T) {
	capture := func(src string) (imports []string, dynamic bool) {
		vf := filesys.NewVirtualFs()
		require.NoError(t, vf.WriteFile("a.yak", []byte(src), 0o644))
		planner := planscan.NewPlanner(planscan.PlannerConfig{
			Name: "layer1-contain", Extensions: []string{".yak"},
			Rules: []planscan.RuleSpec{
				{ID: 0, Role: planscan.RoleImport, EdgeKind: "include", DependencyOnly: true,
					Expr: `(?m)^[ \t]*include[ \t]+"[^"]+"`, Extract: planscan.ExtractQuoted},
				{ID: 1, Role: planscan.RoleDynamicFallback, DependencyOnly: true, Expr: `\binclude\b`},
			},
		})
		planner.PlanWithHooks(vf, []string{"a.yak"}, ssa.UnitPlanOptions{IncludeDependencies: true}, planscan.PlanHooks{
			ResolveExtra: func(_ fi.FileSystem, _ []*ssa.CompileUnit, facts map[string]*planscan.FileFacts, _ planscan.PlanIndex) []ssa.UnitRef {
				f := facts["a.yak"]
				require.NotNil(t, f)
				for _, imp := range f.Imports {
					imports = append(imports, imp.Raw)
				}
				dynamic = f.DynamicAll
				return nil
			},
		})
		return
	}
	imports, dynamic := capture("  include \"a.yak\"\n")
	require.False(t, dynamic)
	require.Equal(t, []string{"a.yak"}, imports)
	_, dynamic = capture("  include \"a.yak\"\n  include target\n")
	require.True(t, dynamic)
}

func TestDepOnlyExtensionsASTOnlyZeroReads(t *testing.T) {
	vf := filesys.NewVirtualFs()
	require.NoError(t, vf.WriteFile("app.kt", []byte("package app\n"), 0o644))
	require.NoError(t, vf.WriteFile("lib.kt", []byte("package lib\n"), 0o644))
	require.NoError(t, vf.WriteFile("run.kts", []byte("import lib\n"), 0o644))
	files := []string{"app.kt", "lib.kt", "run.kts"}
	reads := map[string]int{}
	planner := planscan.NewPlanner(planscan.PlannerConfig{
		Name: "layer1-deponly", Extensions: []string{".kt"}, DepOnlyExtensions: []string{".kts"},
		PartitionMode: planscan.PartitionByPackage, UnitKeyPrefix: "kotlin:",
		ResolveMode: planscan.ResolveByPackagePrefix,
		Rules: []planscan.RuleSpec{
			{ID: 0, Role: planscan.RolePackage, Expr: `(?m)^[ \t]*package[ \t]+[A-Za-z_][A-Za-z0-9_.]*`,
				ExtractRe: regexp.MustCompile(`(?m)^[ \t]*package[ \t]+([A-Za-z_][A-Za-z0-9_.]*)`)},
			{ID: 1, Role: planscan.RoleImport, EdgeKind: "import", DependencyOnly: true,
				Expr:      `(?m)^[ \t]*import[ \t]+[A-Za-z_][A-Za-z0-9_.]*`,
				ExtractRe: regexp.MustCompile(`(?m)^[ \t]*import[ \t]+([A-Za-z_][A-Za-z0-9_.]*)`)},
		},
	})
	hooks := planscan.PlanHooks{ReadFile: func(_ fi.FileSystem, file string) ([]byte, error) {
		reads[file]++
		return vf.ReadFile(file)
	}}
	units, edges := planner.PlanWithHooks(vf, files, ssa.UnitPlanOptions{IncludeDependencies: false}, hooks)
	require.Empty(t, edges)
	require.Zero(t, reads["run.kts"])
	var runUnit *ssa.CompileUnit
	for _, u := range units {
		for _, f := range u.Files {
			if f == "run.kts" {
				runUnit = u
			}
		}
	}
	require.NotNil(t, runUnit)
	require.Equal(t, "dir:.", runUnit.Key)
	reads = map[string]int{}
	_, edges = planner.PlanWithHooks(vf, files, ssa.UnitPlanOptions{IncludeDependencies: true}, hooks)
	require.Equal(t, 1, reads["run.kts"])
	require.Contains(t, edges, ssa.UnitRef{From: "dir:.", To: "kotlin:lib", Kind: "import", Raw: "lib"})
}

func TestProfileSyntaxEdgeCases(t *testing.T) {
	t.Run("cpp-raw-string", func(t *testing.T) {
		vf := filesys.NewVirtualFs()
		src := "const char *s = R\"(\n#include \"fake.h\"\n)\";\n#include \"real.h\"\n"
		require.NoError(t, vf.WriteFile("a.cpp", []byte(src), 0o644))
		var got []string
		planner := planscan.NewPlanner(planscan.PlannerConfig{
			Name: "layer1-cppraw", Extensions: []string{".cpp"}, Profile: planscan.ProfileC,
			Syntax: planscan.SyntaxOptions{CppRaw: true},
			Rules: []planscan.RuleSpec{{ID: 0, Role: planscan.RoleImport, DependencyOnly: true,
				Expr: `(?m)^[ \t]*#[ \t]*include[^\r\n]*`, Extract: planscan.ExtractQuoted}},
		})
		planner.PlanWithHooks(vf, []string{"a.cpp"}, ssa.UnitPlanOptions{IncludeDependencies: true}, planscan.PlanHooks{
			ResolveExtra: func(_ fi.FileSystem, _ []*ssa.CompileUnit, facts map[string]*planscan.FileFacts, _ planscan.PlanIndex) []ssa.UnitRef {
				for _, imp := range facts["a.cpp"].Imports {
					got = append(got, imp.Raw)
				}
				return nil
			},
		})
		require.Equal(t, []string{"real.h"}, got)
	})
	t.Run("rust-lifetimes", func(t *testing.T) {
		vf := filesys.NewVirtualFs()
		require.NoError(t, vf.WriteFile("a.rs", []byte("fn f<'a, 'b>(x: &'a str) -> &'b str { use real::x; }\n"), 0o644))
		var got []string
		planner := planscan.NewPlanner(planscan.PlannerConfig{
			Name: "layer1-rustlife", Extensions: []string{".rs"}, Profile: planscan.ProfileC,
			Syntax: planscan.SyntaxOptions{RustRaw: true},
			Rules: []planscan.RuleSpec{{ID: 0, Role: planscan.RoleImport, DependencyOnly: true,
				Expr: `\buse\s+([^;]+);`, ExtractRe: regexp.MustCompile(`\buse\s+([^;]+);`)}},
		})
		planner.PlanWithHooks(vf, []string{"a.rs"}, ssa.UnitPlanOptions{IncludeDependencies: true}, planscan.PlanHooks{
			ResolveExtra: func(_ fi.FileSystem, _ []*ssa.CompileUnit, facts map[string]*planscan.FileFacts, _ planscan.PlanIndex) []ssa.UnitRef {
				for _, imp := range facts["a.rs"].Imports {
					got = append(got, imp.Raw)
				}
				return nil
			},
		})
		require.Equal(t, []string{"real::x"}, got)
	})
	t.Run("erlang-char-and-atom", func(t *testing.T) {
		vf := filesys.NewVirtualFs()
		src := "f() -> $%, 'a%b', \"-include(\\\"fake.hrl\\\").\".\n-include(\"real.hrl\").\n"
		require.NoError(t, vf.WriteFile("a.erl", []byte(src), 0o644))
		var got []string
		planner := planscan.NewPlanner(planscan.PlannerConfig{
			Name: "layer1-erlang", Extensions: []string{".erl"}, Profile: planscan.ProfileErlang,
			Rules: []planscan.RuleSpec{{ID: 0, Role: planscan.RoleImport, DependencyOnly: true,
				Expr: `(?m)^[ \t]*-include[^\r\n]*`, Extract: planscan.ExtractQuoted}},
		})
		planner.PlanWithHooks(vf, []string{"a.erl"}, ssa.UnitPlanOptions{IncludeDependencies: true}, planscan.PlanHooks{
			ResolveExtra: func(_ fi.FileSystem, _ []*ssa.CompileUnit, facts map[string]*planscan.FileFacts, _ planscan.PlanIndex) []ssa.UnitRef {
				for _, imp := range facts["a.erl"].Imports {
					got = append(got, imp.Raw)
				}
				return nil
			},
		})
		require.Equal(t, []string{"real.hrl"}, got)
	})
	t.Run("fortran-comments-and-strings", func(t *testing.T) {
		vf := filesys.NewVirtualFs()
		src := "C     use fake_fixed\n* use fake_star\n! use fake_bang\n  character :: s = 'don''t use fake_str'\n  use real_mod\n"
		require.NoError(t, vf.WriteFile("a.f", []byte(src), 0o644))
		var got []string
		planner := planscan.NewPlanner(planscan.PlannerConfig{
			Name: "layer1-fortran", Extensions: []string{".f"}, Profile: planscan.ProfileFortran,
			Rules: []planscan.RuleSpec{{ID: 0, Role: planscan.RoleImport, DependencyOnly: true,
				Expr: `(?m)^[ \t]*use[ \t]+[a-z_][a-z0-9_]*`,
				Extract: func(s string) []string {
					fields := strings.Fields(s)
					return []string{fields[len(fields)-1]}
				}}},
		})
		planner.PlanWithHooks(vf, []string{"a.f"}, ssa.UnitPlanOptions{IncludeDependencies: true}, planscan.PlanHooks{
			ResolveExtra: func(_ fi.FileSystem, _ []*ssa.CompileUnit, facts map[string]*planscan.FileFacts, _ planscan.PlanIndex) []ssa.UnitRef {
				for _, imp := range facts["a.f"].Imports {
					got = append(got, imp.Raw)
				}
				return nil
			},
		})
		require.Equal(t, []string{"real_mod"}, got)
	})
}

func TestPlanFastPathFiltersStringsAndComments(t *testing.T) {
	vf := filesys.NewVirtualFs()
	src := "import real.One\n// import fake.Line\nvar s = \"import fake.String\"\nimport real.Two // tail\n"
	require.NoError(t, vf.WriteFile("a.txt", []byte(src), 0o644))
	var got []string
	planner := planscan.NewPlanner(planscan.PlannerConfig{
		Name: "layer1-fastpath", Extensions: []string{".txt"},
		Rules: []planscan.RuleSpec{{ID: 0, Role: planscan.RoleImport, DependencyOnly: true,
			Expr: `import [A-Za-z_][A-Za-z0-9_.]*`, Extract: func(s string) []string { return []string{s} }}},
	})
	hooks := planscan.PlanHooks{ResolveExtra: func(_ fi.FileSystem, _ []*ssa.CompileUnit, facts map[string]*planscan.FileFacts, _ planscan.PlanIndex) []ssa.UnitRef {
		for _, imp := range facts["a.txt"].Imports {
			got = append(got, imp.Raw)
		}
		return nil
	}}
	planner.PlanWithHooks(vf, []string{"a.txt"}, ssa.UnitPlanOptions{IncludeDependencies: true}, hooks)
	require.Equal(t, []string{"import real.One", "import real.Two"}, got)
	vf2 := filesys.NewVirtualFs()
	require.NoError(t, vf2.WriteFile("a.txt", []byte("import kept.Name\n"), 0o644))
	planner.PlanWithHooks(vf2, []string{"a.txt"}, ssa.UnitPlanOptions{IncludeDependencies: true}, hooks)
	require.Equal(t, []string{"import real.One", "import real.Two", "import kept.Name"}, got)
}

func TestPlanPrefixTruncationAndFullCode(t *testing.T) {
	vf := filesys.NewVirtualFs()
	tail := strings.Repeat("func filler() { x := 1 }\n", 5000)
	src := "/* header\ncomment */\nimport real.One\n" + tail
	require.NoError(t, vf.WriteFile("a.txt", []byte(src), 0o644))
	var maskedLen, codeLen int
	newPlanner := func(name string, qualified bool) *planscan.Planner {
		return planscan.NewPlanner(planscan.PlannerConfig{
			Name: name, Extensions: []string{".txt"}, QualifiedRefs: qualified,
			Rules: []planscan.RuleSpec{{ID: 0, Role: planscan.RoleImport, DependencyOnly: true,
				Expr: `import [A-Za-z_][A-Za-z0-9_.]*`, Extract: func(s string) []string { return []string{s} }}},
		})
	}
	hooks := planscan.PlanHooks{ExtractCustom: func(_ string, res planscan.ScanResult, _ *planscan.FileFacts) {
		maskedLen, codeLen = len(res.Masked), len(res.Code)
	}}
	newPlanner("layer1-prefix", false).PlanWithHooks(vf, []string{"a.txt"}, ssa.UnitPlanOptions{IncludeDependencies: true}, hooks)
	require.Less(t, maskedLen, len(src))
	require.Less(t, codeLen, len(src))
	newPlanner("layer1-full", true).PlanWithHooks(vf, []string{"a.txt"}, ssa.UnitPlanOptions{IncludeDependencies: true}, hooks)
	require.Equal(t, len(src), maskedLen)
	require.Equal(t, len(src), codeLen)
}

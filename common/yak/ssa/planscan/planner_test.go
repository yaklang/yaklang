package planscan_test

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/minirehs"
	"github.com/yaklang/yaklang/common/utils/filesys"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func pkgRule() planscan.RuleSpec {
	return planscan.RuleSpec{
		ID: 0, Role: planscan.RolePackage,
		Expr:      `(?m)^package[ \t]+([A-Za-z_][A-Za-z0-9_.]*)`,
		ExtractRe: regexp.MustCompile(`(?m)^package[ \t]+([A-Za-z_][A-Za-z0-9_.]*)`),
	}
}
func importRule(id int) planscan.RuleSpec {
	return planscan.RuleSpec{
		ID: minirehs.PatternID(id), Role: planscan.RoleImport, EdgeKind: "import", DependencyOnly: true,
		Expr:      `(?m)^import[ \t]+([A-Za-z_./][A-Za-z0-9_./]*)`,
		ExtractRe: regexp.MustCompile(`(?m)^import[ \t]+([A-Za-z_./][A-Za-z0-9_./]*)`),
	}
}
func TestPlannerPartitionModesAndSharding(t *testing.T) {
	vf := filesys.NewVirtualFs()
	require.NoError(t, vf.WriteFile("a/A.java", []byte("package alpha;\nclass A {}\n"), 0o644))
	require.NoError(t, vf.WriteFile("a/B.java", []byte("class B {}\n"), 0o644))
	require.NoError(t, vf.WriteFile("b/C.java", []byte("package beta;\nclass C {}\n"), 0o644))
	require.NoError(t, vf.WriteFile("web/index.jsp", []byte("hello\n"), 0o644))
	files := []string{"a/A.java", "a/B.java", "b/C.java", "web/index.jsp"}
	dirPlanner := planscan.NewPlanner(planscan.PlannerConfig{
		Name: "test-dir", Language: ssaconfig.JAVA, Extensions: []string{".java"},
		ResourcePrefix: "resource:", PartitionMode: planscan.PartitionByDirectory,
		Rules: []planscan.RuleSpec{pkgRule()},
	})
	units, _ := dirPlanner.Plan(vf, files, ssa.UnitPlanOptions{})
	byKey := map[string][]string{}
	for _, u := range units {
		byKey[u.Key] = u.Files
	}
	require.ElementsMatch(t, []string{"a/A.java", "a/B.java"}, byKey["dir:a"])
	require.ElementsMatch(t, []string{"b/C.java"}, byKey["dir:b"])
	require.ElementsMatch(t, []string{"web/index.jsp"}, byKey["resource:web"])

	pkgPlanner := planscan.NewPlanner(planscan.PlannerConfig{
		Name: "test-pkg", Language: ssaconfig.JAVA, Extensions: []string{".java"},
		ResourcePrefix: "resource:", PartitionMode: planscan.PartitionByPackage, UnitKeyPrefix: "java:",
		Rules: []planscan.RuleSpec{pkgRule()},
	})
	units, _ = pkgPlanner.Plan(vf, files, ssa.UnitPlanOptions{})
	byKey = map[string][]string{}
	for _, u := range units {
		byKey[u.Key] = u.Files
	}
	require.ElementsMatch(t, []string{"a/A.java"}, byKey["java:alpha"])
	require.ElementsMatch(t, []string{"a/B.java"}, byKey["dir:a"])
	require.ElementsMatch(t, []string{"b/C.java"}, byKey["java:beta"])
	require.ElementsMatch(t, []string{"web/index.jsp"}, byKey["resource:web"])

	filePlanner := planscan.NewPlanner(planscan.PlannerConfig{
		Name: "test-file", Language: ssaconfig.LUA, Extensions: []string{".lua"},
		PartitionMode: planscan.PartitionByFile, UnitKeyPrefix: "lua:", DeclaredLibrary: true,
	})
	vf2 := filesys.NewVirtualFs()
	require.NoError(t, vf2.WriteFile("x/a.lua", []byte("return 1\n"), 0o644))
	require.NoError(t, vf2.WriteFile("y/b.lua", []byte("return 2\n"), 0o644))
	units, _ = filePlanner.Plan(vf2, []string{"x/a.lua", "y/b.lua"}, ssa.UnitPlanOptions{})
	require.Len(t, units, 2)
	for _, u := range units {
		require.True(t, u.DeclaredLibrary)
		require.Len(t, u.Files, 1)
		require.Contains(t, []string{"lua:x/a.lua", "lua:y/b.lua"}, u.Key)
	}
	shardVf := filesys.NewVirtualFs()
	var shardFiles []string
	for i := 0; i < 70; i++ {
		name := "src/" + string(rune('A'+i/26)) + string(rune('a'+i%26)) + ".txt"
		shardFiles = append(shardFiles, name)
		require.NoError(t, shardVf.WriteFile(name, []byte("x"), 0o644))
	}
	shardPlanner := planscan.NewPlanner(planscan.PlannerConfig{
		Name: "test-shard", Extensions: []string{".txt"},
		PartitionMode: planscan.PartitionByDirectory, MaxFilesPerUnit: 64,
	})
	units, _ = shardPlanner.Plan(shardVf, shardFiles, ssa.UnitPlanOptions{})
	require.Len(t, units, 2)
	counts := map[string]int{}
	for _, u := range units {
		counts[u.Key] = len(u.Files)
	}
	require.Equal(t, 64, counts["dir:src"])
	require.Equal(t, 6, counts["dir:src/__shard2"])
}

func TestPlannerResolveModes(t *testing.T) {
	pkgVf := filesys.NewVirtualFs()
	require.NoError(t, pkgVf.WriteFile("a/A.java", []byte("package a;\nimport b.B;\nclass A {}\n"), 0o644))
	require.NoError(t, pkgVf.WriteFile("b/B.java", []byte("package b;\nclass B {}\n"), 0o644))
	require.NoError(t, pkgVf.WriteFile("c/C.java", []byte("package c;\nclass C {}\n"), 0o644))
	pkgPlanner := planscan.NewPlanner(planscan.PlannerConfig{
		Name: "test-resolve-pkg", Language: ssaconfig.JAVA, Extensions: []string{".java"},
		PartitionMode: planscan.PartitionByPackage, UnitKeyPrefix: "java:",
		ResolveMode: planscan.ResolveByPackagePrefix,
		Rules:       []planscan.RuleSpec{pkgRule(), importRule(1)},
	})
	_, edges := pkgPlanner.Plan(pkgVf, []string{"a/A.java", "b/B.java", "c/C.java"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "java:a", To: "java:b", Kind: "import", Raw: "b.B"})
	require.Len(t, edges, 1)
	relVf := filesys.NewVirtualFs()
	require.NoError(t, relVf.WriteFile("src/main.ts", []byte("import './lib';\n"), 0o644))
	require.NoError(t, relVf.WriteFile("src/lib/index.ts", []byte("export const x = 1\n"), 0o644))
	relPlanner := planscan.NewPlanner(planscan.PlannerConfig{
		Name: "test-resolve-rel", Language: ssaconfig.TS, Extensions: []string{".ts"},
		PartitionMode: planscan.PartitionByDirectory, ResolveMode: planscan.ResolveByRelativeFile,
		ResolveExts: []string{".ts"},
		Rules: []planscan.RuleSpec{{ID: 0, Role: planscan.RoleImport, EdgeKind: "import", DependencyOnly: true,
			Expr: `import\s+['"]([^'"]+)['"]`, ExtractRe: regexp.MustCompile(`import\s+['"]([^'"]+)['"]`)}},
	})
	_, edges = relPlanner.Plan(relVf, []string{"src/main.ts", "src/lib/index.ts"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "dir:src", To: "dir:src/lib", Kind: "import", Raw: "./lib"})
	modVf := filesys.NewVirtualFs()
	require.NoError(t, modVf.WriteFile("App/Main.swift", []byte("import Feature\n"), 0o644))
	require.NoError(t, modVf.WriteFile("Feature/Util.swift", []byte("struct Util {}\n"), 0o644))
	modPlanner := planscan.NewPlanner(planscan.PlannerConfig{
		Name: "test-resolve-mod", Language: ssaconfig.SWIFT, Extensions: []string{".swift"},
		PartitionMode: planscan.PartitionByDirectory, ResolveMode: planscan.ResolveByModulePath,
		Rules: []planscan.RuleSpec{{ID: 0, Role: planscan.RoleImport, EdgeKind: "import", DependencyOnly: true,
			Expr: `(?m)^import\s+([A-Za-z_][A-Za-z0-9_.]*)`, ExtractRe: regexp.MustCompile(`(?m)^import\s+([A-Za-z_][A-Za-z0-9_.]*)`)}},
	})
	_, edges = modPlanner.Plan(modVf, []string{"App/Main.swift", "Feature/Util.swift"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "dir:App", To: "dir:Feature", Kind: "import", Raw: "Feature"})
}

func TestPlannerHeaderStopGuardAndPartOnly(t *testing.T) {
	stop := regexp.MustCompile(`(?m)^func\b`)
	var gotImports []string
	planner := planscan.NewPlanner(planscan.PlannerConfig{
		Name: "test-go-header", Extensions: []string{".go"}, PartitionMode: planscan.PartitionByDirectory,
		HeaderStopRe: stop,
		Rules: []planscan.RuleSpec{
			{ID: 0, Role: planscan.RolePackage, Expr: `(?m)^package\s+(\w+)`, ExtractRe: regexp.MustCompile(`(?m)^package\s+(\w+)`)},
			{ID: 1, Role: planscan.RoleImport, EdgeKind: "import", DependencyOnly: true,
				Expr: `(?m)^import\s+"([^"]+)"`, ExtractRe: regexp.MustCompile(`(?m)^import\s+"([^"]+)"`)},
		},
	})
	hooks := planscan.PlanHooks{ExtractCustom: func(file string, res planscan.ScanResult, facts *planscan.FileFacts) {
		gotImports = gotImports[:0]
		for _, m := range res.Matches {
			if m.ID == 1 {
				raw := string(res.Masked[m.From:m.To])
				gotImports = append(gotImports, strings.TrimPrefix(raw, "import "))
			}
		}
	}}
	vf := filesys.NewVirtualFs()
	require.NoError(t, vf.WriteFile("main.go", []byte("package main\nimport \"real\"\nfunc body() {\nimport \"fake\"\n}\n"), 0o644))
	planner.PlanWithHooks(vf, []string{"main.go"}, ssa.UnitPlanOptions{IncludeDependencies: true}, hooks)
	gotImports = stripQuotes(gotImports)
	require.Equal(t, []string{"real"}, gotImports)
	commented := filesys.NewVirtualFs()
	require.NoError(t, commented.WriteFile("main.go", []byte("package main\n/* block */\nimport \"real\"\nfunc body() {\nimport \"fake\"\n}\n"), 0o644))
	planner.PlanWithHooks(commented, []string{"main.go"}, ssa.UnitPlanOptions{IncludeDependencies: true}, hooks)
	gotImports = stripQuotes(gotImports)
	require.Equal(t, []string{"real", "fake"}, gotImports)

	var pkgs []string
	type dummy struct{}
	partPlanner := planscan.NewPlanner(planscan.PlannerConfig{
		Name: "test-part-header", Extensions: []string{".java"}, PartitionMode: planscan.PartitionByDirectory,
		HeaderStopRe: regexp.MustCompile(`(?m)^class\b`), HeaderStopPartOnly: true,
		Rules: []planscan.RuleSpec{pkgRule()},
	})
	partHooks := planscan.PlanHooks{ExtractCustom: func(file string, _ planscan.ScanResult, facts *planscan.FileFacts) {
		pkgs = append([]string(nil), facts.CurrentPackages...)
	}}
	vf2 := filesys.NewVirtualFs()
	require.NoError(t, vf2.WriteFile("C.java", []byte("package a\nclass C {\npackage b\n}\n"), 0o644))
	partPlanner.PlanWithHooks(vf2, []string{"C.java"}, ssa.UnitPlanOptions{IncludeDependencies: false}, partHooks)
	require.Equal(t, []string{"a"}, pkgs)
	partPlanner.PlanWithHooks(vf2, []string{"C.java"}, ssa.UnitPlanOptions{IncludeDependencies: true}, partHooks)
	require.Equal(t, []string{"a", "b"}, pkgs)
	_ = dummy{}
}

func stripQuotes(xs []string) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = strings.Trim(x, `"`)
	}
	return out
}

func TestPlannerDualDatabaseIsolationAndBatchReadsOnce(t *testing.T) {
	vf := filesys.NewVirtualFs()
	var files []string
	for i := 0; i < 130; i++ {
		name := "pkg/file" + string(rune('A'+i/26)) + string(rune('a'+i%26)) + ".txt"
		require.NoError(t, vf.WriteFile(name, []byte("always\n deponly\n"), 0o644))
		files = append(files, name)
	}
	planner := planscan.NewPlanner(planscan.PlannerConfig{
		Name: "test-batch-dual", Extensions: []string{".txt"},
		Rules: []planscan.RuleSpec{
			{ID: 0, Role: planscan.RolePackage, Expr: `always`, Extract: func(string) []string { return []string{"always"} }},
			{ID: 1, Role: planscan.RoleImport, DependencyOnly: true, Expr: `deponly`, Extract: func(string) []string { return []string{"deponly"} }},
		},
	})
	reads := map[string]int{}
	callbacks := 0
	hooks := planscan.PlanHooks{
		ReadFile:      func(_ fi.FileSystem, file string) ([]byte, error) { reads[file]++; return vf.ReadFile(file) },
		ExtractCustom: func(_ string, _ planscan.ScanResult, _ *planscan.FileFacts) { callbacks++ },
	}
	_, astEdges := planner.PlanWithHooks(vf, files, ssa.UnitPlanOptions{IncludeDependencies: false}, hooks)
	require.Empty(t, astEdges)
	require.Len(t, reads, len(files))
	for _, n := range reads {
		require.Equal(t, 1, n)
	}
	reads = map[string]int{}
	callbacks = 0
	_, edges := planner.PlanWithHooks(vf, files, ssa.UnitPlanOptions{IncludeDependencies: true}, hooks)
	require.Empty(t, edges)
	require.Equal(t, len(files), callbacks)
	require.Len(t, reads, len(files))
	for _, n := range reads {
		require.Equal(t, 1, n)
	}
	// >4 MiB batch window: each file is 1 MiB and must still be read/scan once.
	bigFiles := []string{"big0.txt", "big1.txt", "big2.txt", "big3.txt", "big4.txt"}
	data := append([]byte("deponly\n"), bytes.Repeat([]byte("x"), (1<<20)-8)...)
	bigReads := map[string]int{}
	bigCallbacks := 0
	bigHooks := planscan.PlanHooks{
		ReadFile: func(_ fi.FileSystem, file string) ([]byte, error) { bigReads[file]++; return data, nil },
		ExtractCustom: func(_ string, _ planscan.ScanResult, facts *planscan.FileFacts) {
			bigCallbacks++
			require.True(t, facts.DynamicAll || len(facts.Imports) == 1)
		},
	}
	planner.PlanWithHooks(vf, bigFiles, ssa.UnitPlanOptions{IncludeDependencies: true}, bigHooks)
	require.Equal(t, len(bigFiles), bigCallbacks)
	for _, file := range bigFiles {
		require.Equal(t, 1, bigReads[file])
	}
}

func TestPlannerDepOnlyASTOnlyZeroReads(t *testing.T) {
	vf := filesys.NewVirtualFs()
	require.NoError(t, vf.WriteFile("main.sh", []byte("source ./other.sh\n"), 0o644))
	files := []string{"main.sh", "other.sh"}
	planner := planscan.NewPlanner(planscan.PlannerConfig{
		Name: "test-dep-only-ast", Extensions: []string{".sh"},
		Rules: []planscan.RuleSpec{{ID: 0, Role: planscan.RoleImport, DependencyOnly: true,
			Expr: `source[ \t]+[^ \t\r\n]+`, Extract: func(s string) []string { return []string{s} }}},
	})
	var reads int
	hooks := planscan.PlanHooks{ReadFile: func(_ fi.FileSystem, file string) ([]byte, error) {
		reads++
		return vf.ReadFile(file)
	}}
	_, edges := planner.PlanWithHooks(vf, files, ssa.UnitPlanOptions{IncludeDependencies: false}, hooks)
	require.Empty(t, edges)
	require.Zero(t, reads)
}

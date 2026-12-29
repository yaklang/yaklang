package planscan_test

import (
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
		ID:        0,
		Role:      planscan.RolePackage,
		Expr:      `(?m)^package[ \t]+([A-Za-z_][A-Za-z0-9_.]*)`,
		ExtractRe: regexp.MustCompile(`(?m)^package[ \t]+([A-Za-z_][A-Za-z0-9_.]*)`),
	}
}

func importRule(id int) planscan.RuleSpec {
	return planscan.RuleSpec{
		ID:             minirehs.PatternID(id),
		Role:           planscan.RoleImport,
		EdgeKind:       "import",
		Expr:           `(?m)^import[ \t]+([A-Za-z_./][A-Za-z0-9_./]*)`,
		ExtractRe:      regexp.MustCompile(`(?m)^import[ \t]+([A-Za-z_./][A-Za-z0-9_./]*)`),
		DependencyOnly: true,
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
	shardFiles := make([]string, 0, 70)
	var sb strings.Builder
	for i := 0; i < 70; i++ {
		name := "src/" + string(rune('A'+i/26)) + string(rune('a'+i%26)) + ".txt"
		shardFiles = append(shardFiles, name)
		sb.Reset()
		sb.WriteString("x")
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
		Rules: []planscan.RuleSpec{{
			ID: 0, Role: planscan.RoleImport, EdgeKind: "import",
			Expr: `import\s+['"]([^'"]+)['"]`, ExtractRe: regexp.MustCompile(`import\s+['"]([^'"]+)['"]`), DependencyOnly: true,
		}},
	})
	_, edges = relPlanner.Plan(relVf, []string{"src/main.ts", "src/lib/index.ts"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "dir:src", To: "dir:src/lib", Kind: "import", Raw: "./lib"})

	modVf := filesys.NewVirtualFs()
	require.NoError(t, modVf.WriteFile("App/Main.swift", []byte("import Feature\n"), 0o644))
	require.NoError(t, modVf.WriteFile("Feature/Util.swift", []byte("struct Util {}\n"), 0o644))
	modPlanner := planscan.NewPlanner(planscan.PlannerConfig{
		Name: "test-resolve-mod", Language: ssaconfig.SWIFT, Extensions: []string{".swift"},
		PartitionMode: planscan.PartitionByDirectory, ResolveMode: planscan.ResolveByModulePath,
		Rules: []planscan.RuleSpec{{
			ID: 0, Role: planscan.RoleImport, EdgeKind: "import",
			Expr: `(?m)^import\s+([A-Za-z_][A-Za-z0-9_.]*)`, ExtractRe: regexp.MustCompile(`(?m)^import\s+([A-Za-z_][A-Za-z0-9_.]*)`), DependencyOnly: true,
		}},
	})
	_, edges = modPlanner.Plan(modVf, []string{"App/Main.swift", "Feature/Util.swift"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "dir:App", To: "dir:Feature", Kind: "import", Raw: "Feature"})
}

func TestPlannerASTOnlyZeroReadAndSingleRead(t *testing.T) {
	vf := filesys.NewVirtualFs()
	files := []string{"a/one.txt", "a/two.txt", "b/three.txt"}
	for _, file := range files {
		require.NoError(t, vf.WriteFile(file, []byte("needle\n"), 0o644))
	}
	reads := map[string]int{}
	readFn := func(_ fi.FileSystem, file string) ([]byte, error) {
		reads[file]++
		return vf.ReadFile(file)
	}
	planner := planscan.NewPlanner(planscan.PlannerConfig{
		Name: "test-reads", Extensions: []string{".txt"}, PartitionMode: planscan.PartitionByDirectory,
		ReadFile: readFn,
		Rules: []planscan.RuleSpec{{
			ID: 0, Role: planscan.RoleImport, Expr: `needle`, ExtractRe: regexp.MustCompile(`(needle)`), DependencyOnly: true,
		}},
	})
	units, edges := planner.Plan(vf, files, ssa.UnitPlanOptions{IncludeDependencies: false})
	require.Len(t, units, 2)
	require.Empty(t, edges)
	require.Empty(t, reads)

	_, _ = planner.Plan(vf, files, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Len(t, reads, len(files))
	for _, file := range files {
		require.Equal(t, 1, reads[file])
	}
}

func TestPlannerEnclosingPackageAndDynamicAll(t *testing.T) {
	vf := filesys.NewVirtualFs()
	require.NoError(t, vf.WriteFile("a/A.scala", []byte("package a\n"), 0o644))
	require.NoError(t, vf.WriteFile("b/B.scala", []byte("package a.b\n"), 0o644))
	require.NoError(t, vf.WriteFile("c/C.scala", []byte("package a.b.c\n"), 0o644))
	planner := planscan.NewPlanner(planscan.PlannerConfig{
		Name: "test-enclosing", Language: ssaconfig.SCALA, Extensions: []string{".scala"},
		PartitionMode: planscan.PartitionByPackage, UnitKeyPrefix: "scala:", EnclosingPackage: true,
		Rules: []planscan.RuleSpec{pkgRule()},
	})
	_, edges := planner.Plan(vf, []string{"a/A.scala", "b/B.scala", "c/C.scala"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "scala:a.b.c", To: "scala:a.b", Kind: "enclosing-package", Raw: "a.b"})
	require.Contains(t, edges, ssa.UnitRef{From: "scala:a.b.c", To: "scala:a", Kind: "enclosing-package", Raw: "a"})
	require.Contains(t, edges, ssa.UnitRef{From: "scala:a.b", To: "scala:a", Kind: "enclosing-package", Raw: "a"})

	dynPlanner := planscan.NewPlanner(planscan.PlannerConfig{
		Name: "test-dynamic", Language: ssaconfig.PHP, Extensions: []string{".php"},
		PartitionMode: planscan.PartitionByDirectory,
		Rules: []planscan.RuleSpec{{
			ID: 0, Role: planscan.RoleDynamicAll, Expr: `dynamic`,
		}},
	})
	dynVf := filesys.NewVirtualFs()
	require.NoError(t, dynVf.WriteFile("x/x.php", []byte("dynamic\n"), 0o644))
	_, edges = dynPlanner.Plan(dynVf, []string{"x/x.php"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "dir:x", Kind: ssa.UnitRefKindDynamicAll, Raw: "x/x.php"})
}

func TestPlannerHeaderStopGuardAndPartOnly(t *testing.T) {
	vf := filesys.NewVirtualFs()
	src := []byte("package main\nimport \"real\"\nfunc body() {\nimport \"fake\"\n}\n")
	require.NoError(t, vf.WriteFile("main.go", src, 0o644))
	var gotImports []string
	stop := regexp.MustCompile(`(?m)^func\b`)
	planner := planscan.NewPlanner(planscan.PlannerConfig{
		Name: "test-planner-go-header", Extensions: []string{".go"},
		PartitionMode: planscan.PartitionByDirectory, HeaderStopRe: stop,
		Rules: []planscan.RuleSpec{
			{ID: 0, Role: planscan.RolePackage, Expr: `(?m)^package\s+(\w+)`, ExtractRe: regexp.MustCompile(`(?m)^package\s+(\w+)`)},
			{ID: 1, Role: planscan.RoleImport, Expr: `(?m)^import\s+"([^"]+)"`, ExtractRe: regexp.MustCompile(`(?m)^import\s+"([^"]+)"`), DependencyOnly: true},
		},
		ResolveExtra: func(_ fi.FileSystem, _ []*ssa.CompileUnit, facts map[string]*planscan.FileFacts, _ planscan.PlanIndex) []ssa.UnitRef {
			if f := facts["main.go"]; f != nil {
				gotImports = gotImports[:0]
				for _, imp := range f.Imports {
					gotImports = append(gotImports, imp.Raw)
				}
			}
			return nil
		},
	})
	_, _ = planner.Plan(vf, []string{"main.go"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Equal(t, []string{"real"}, gotImports)

	commented := []byte("package main\n/* block */\nimport \"real\"\nfunc body() {\nimport \"fake\"\n}\n")
	commentedVf := filesys.NewVirtualFs()
	require.NoError(t, commentedVf.WriteFile("main.go", commented, 0o644))
	_, _ = planner.Plan(commentedVf, []string{"main.go"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Equal(t, []string{"real", "fake"}, gotImports)

	// Java/Kotlin AST-only early stop must be disabled when dependencies run.
	space := []byte("package a\nclass C {\npackage b\n}\n")
	require.NoError(t, vf.WriteFile("C.java", space, 0o644))
	var pkgs []string
	partPlanner := planscan.NewPlanner(planscan.PlannerConfig{
		Name: "test-planner-part-header", Extensions: []string{".java"},
		PartitionMode: planscan.PartitionByDirectory, HeaderStopRe: regexp.MustCompile(`(?m)^class\b`),
		HeaderStopPartOnly: true,
		Rules:              []planscan.RuleSpec{pkgRule()},
		PostPartition: func(_ fi.FileSystem, units []*ssa.CompileUnit, facts map[string]*planscan.FileFacts) []*ssa.CompileUnit {
			pkgs = pkgs[:0]
			if f := facts["C.java"]; f != nil {
				pkgs = append(pkgs, f.CurrentPackages...)
			}
			return units
		},
	})
	_, _ = partPlanner.Plan(vf, []string{"C.java"}, ssa.UnitPlanOptions{IncludeDependencies: false})
	require.Equal(t, []string{"a"}, pkgs)
	_, _ = partPlanner.Plan(vf, []string{"C.java"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Equal(t, []string{"a", "b"}, pkgs)
}

package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// fakeEntryGraphBuilder answers the two UnitPartitioner questions the entry cut
// cares about. Only those methods are ever called; the embedded nil Builder
// keeps the fake small.
type fakeEntryGraphBuilder struct {
	ssa.Builder
	complete bool
}

func (f *fakeEntryGraphBuilder) PartitionCompileUnits(filesys_interface.FileSystem, []string) []*ssa.CompileUnit {
	return nil
}

func (f *fakeEntryGraphBuilder) CompileUnitDependencies(filesys_interface.FileSystem, []*ssa.CompileUnit) []ssa.UnitRef {
	return nil
}

func (f *fakeEntryGraphBuilder) CompileUnitDependencyGraphComplete() bool { return f.complete }

func newEntryCutConfig(t *testing.T, entries []string, complete bool) *Config {
	t.Helper()
	cfg, err := ssaconfig.New(ssaconfig.ModeProjectCompile, ssaconfig.WithCompileEntryFiles(entries...))
	require.NoError(t, err)
	return &Config{
		Config:          cfg,
		LanguageBuilder: &fakeEntryGraphBuilder{complete: complete},
	}
}

func entryCutPlan(units ...*CompileUnit) *UnitPlan {
	plan := &UnitPlan{Units: make(map[string]*CompileUnit, len(units))}
	for _, unit := range units {
		plan.Units[unit.Key] = unit
		plan.Order = append(plan.Order, []*CompileUnit{unit})
	}
	return plan
}

func entryTestUnit(key, unitPath string, files ...string) *CompileUnit {
	return &CompileUnit{Key: key, Path: unitPath, Files: files}
}

func requireFileSet(t *testing.T, files []string, want ...string) {
	t.Helper()
	got := make(map[string]struct{}, len(files))
	for _, file := range files {
		got[file] = struct{}{}
	}
	for _, file := range want {
		_, ok := got[file]
		require.True(t, ok, "expected %s in %v", file, files)
	}
	require.Len(t, got, len(want), "unexpected files: %v", files)
}

func TestEntryReachabilityForwardClosure(t *testing.T) {
	t.Setenv(compileEntryReachabilityEnv, "")
	fs := filesys.NewVirtualFs()
	plan := entryCutPlan(
		entryTestUnit("java:a", "a", "a/A.java"),
		entryTestUnit("java:b", "b", "b/B.java"),
		entryTestUnit("java:c", "c", "c/C.java"),
		entryTestUnit("java:d", "d", "d/D.java"),
	)
	plan.Edges = []ssa.UnitRef{
		{From: "java:a", To: "java:b", Kind: "import", Raw: "b.B"},
		{From: "java:b", To: "java:c", Kind: "import", Raw: "c.C"},
	}
	all := []string{"a/A.java", "b/B.java", "c/C.java", "d/D.java"}
	c := newEntryCutConfig(t, []string{"a/A.java"}, true)

	cut, err := c.restrictToEntryReachability(fs, plan, all, all)
	require.NoError(t, err)
	require.True(t, cut.Applied)
	require.Len(t, cut.Plan.Units, 3)
	require.Contains(t, cut.Plan.Units, "java:a")
	require.Contains(t, cut.Plan.Units, "java:b")
	require.Contains(t, cut.Plan.Units, "java:c")
	require.NotContains(t, cut.Plan.Units, "java:d")
	require.Equal(t, 1, cut.Seeds)
	require.Equal(t, 4, cut.UnitsBefore)
	require.Equal(t, 3, cut.UnitsAfter)
	requireFileSet(t, cut.HandlerFiles, "a/A.java", "b/B.java", "c/C.java")
	requireFileSet(t, cut.PreHandlerFiles, "a/A.java", "b/B.java", "c/C.java")
	// Edges outside the kept set are dropped from the plan log.
	require.Len(t, cut.Plan.Edges, 2)
}

func TestEntryReachabilityKeepsCycleMembers(t *testing.T) {
	t.Setenv(compileEntryReachabilityEnv, "")
	fs := filesys.NewVirtualFs()
	plan := entryCutPlan(
		entryTestUnit("a", "a", "a/A.java"),
		entryTestUnit("b", "b", "b/B.java"),
		entryTestUnit("c", "c", "c/C.java"),
	)
	plan.Edges = []ssa.UnitRef{
		{From: "a", To: "b"},
		{From: "b", To: "a"},
	}
	all := []string{"a/A.java", "b/B.java", "c/C.java"}
	c := newEntryCutConfig(t, []string{"a/A.java"}, true)

	cut, err := c.restrictToEntryReachability(fs, plan, all, all)
	require.NoError(t, err)
	require.Len(t, cut.Plan.Units, 2)
	require.Contains(t, cut.Plan.Units, "a")
	require.Contains(t, cut.Plan.Units, "b")
	require.NotContains(t, cut.Plan.Units, "c")
}

func TestEntryReachabilityDirectoryEntry(t *testing.T) {
	t.Setenv(compileEntryReachabilityEnv, "")
	fs := filesys.NewVirtualFs()
	plan := entryCutPlan(
		entryTestUnit("dir:app/web", "app/web", "app/web/web.go"),
		entryTestUnit("dir:app/core", "app/core", "app/core/core.go"),
		entryTestUnit("dir:lib", "lib", "lib/lib.go"),
	)
	plan.Edges = []ssa.UnitRef{{From: "dir:app/web", To: "dir:app/core"}}
	all := []string{"app/web/web.go", "app/core/core.go", "lib/lib.go"}
	c := newEntryCutConfig(t, []string{"app"}, true)

	cut, err := c.restrictToEntryReachability(fs, plan, all, all)
	require.NoError(t, err)
	require.Len(t, cut.Plan.Units, 2)
	require.NotContains(t, cut.Plan.Units, "dir:lib")
	requireFileSet(t, cut.HandlerFiles, "app/web/web.go", "app/core/core.go")
}

func TestEntryReachabilityPackageEntry(t *testing.T) {
	t.Setenv(compileEntryReachabilityEnv, "")
	fs := filesys.NewVirtualFs()
	plan := entryCutPlan(
		entryTestUnit("java:com.example.app", "com/example/app", "src/com/example/app/App.java"),
		entryTestUnit("java:com.example.lib", "com/example/lib", "src/com/example/lib/Lib.java"),
		entryTestUnit("java:com.other", "com/other", "src/com/other/Other.java"),
	)
	plan.Edges = []ssa.UnitRef{{From: "java:com.example.app", To: "java:com.example.lib"}}
	all := []string{"src/com/example/app/App.java", "src/com/example/lib/Lib.java", "src/com/other/Other.java"}
	c := newEntryCutConfig(t, []string{"com.example.app"}, true)

	cut, err := c.restrictToEntryReachability(fs, plan, all, all)
	require.NoError(t, err)
	require.Contains(t, cut.Plan.Units, "java:com.example.app")
	require.Contains(t, cut.Plan.Units, "java:com.example.lib")
	require.NotContains(t, cut.Plan.Units, "java:com.other")
}

func TestEntryReachabilityProgramPathRelativeEntry(t *testing.T) {
	t.Setenv(compileEntryReachabilityEnv, "")
	fs := filesys.NewVirtualFs()
	plan := entryCutPlan(
		entryTestUnit("java:a", "a", "src/a/A.java"),
		entryTestUnit("java:b", "b", "src/b/B.java"),
	)
	plan.Edges = []ssa.UnitRef{{From: "java:a", To: "java:b"}}
	all := []string{"src/a/A.java", "src/b/B.java"}
	c := newEntryCutConfig(t, []string{"a/A.java"}, true)
	c.programPath = "src"

	cut, err := c.restrictToEntryReachability(fs, plan, all, all)
	require.NoError(t, err)
	require.True(t, cut.Applied)
	requireFileSet(t, cut.HandlerFiles, "src/a/A.java", "src/b/B.java")
}

func TestEntryReachabilityUnknownEntry(t *testing.T) {
	t.Setenv(compileEntryReachabilityEnv, "")
	fs := filesys.NewVirtualFs()
	plan := entryCutPlan(entryTestUnit("a", "a", "a/A.java"))
	c := newEntryCutConfig(t, []string{"absent/A.java"}, true)

	_, err := c.restrictToEntryReachability(fs, plan, []string{"a/A.java"}, []string{"a/A.java"})
	require.ErrorIs(t, err, ErrNoFoundCompiledFile)
}

func TestEntryReachabilityNoCompilableFile(t *testing.T) {
	t.Setenv(compileEntryReachabilityEnv, "")
	fs := filesys.NewVirtualFs()
	plan := entryCutPlan(entryTestUnit("resource:web", "web", "web/index.jsp"))
	c := newEntryCutConfig(t, []string{"web/index.jsp"}, true)

	_, err := c.restrictToEntryReachability(fs, plan, []string{"a/A.java"}, []string{"web/index.jsp"})
	require.ErrorIs(t, err, ErrNoFoundCompiledFile)
}

func TestEntryReachabilityNoGraphKeepsAll(t *testing.T) {
	t.Setenv(compileEntryReachabilityEnv, "")
	fs := filesys.NewVirtualFs()
	plan := entryCutPlan(
		entryTestUnit("a", "a", "a/A.java"),
		entryTestUnit("b", "b", "b/B.java"),
	)
	all := []string{"a/A.java", "b/B.java"}
	c := newEntryCutConfig(t, []string{"a/A.java"}, false)

	cut, err := c.restrictToEntryReachability(fs, plan, all, all)
	require.NoError(t, err)
	require.False(t, cut.Applied)
	require.Same(t, plan, cut.Plan)
	requireFileSet(t, cut.HandlerFiles, all...)
	requireFileSet(t, cut.PreHandlerFiles, all...)
}

func TestEntryReachabilityEnvDisable(t *testing.T) {
	t.Setenv(compileEntryReachabilityEnv, "0")
	fs := filesys.NewVirtualFs()
	plan := entryCutPlan(
		entryTestUnit("a", "a", "a/A.java"),
		entryTestUnit("b", "b", "b/B.java"),
	)
	all := []string{"a/A.java", "b/B.java"}
	c := newEntryCutConfig(t, []string{"a/A.java"}, true)

	cut, err := c.restrictToEntryReachability(fs, plan, all, all)
	require.NoError(t, err)
	require.False(t, cut.Applied)
	require.Same(t, plan, cut.Plan)
	requireFileSet(t, cut.HandlerFiles, all...)
}

func TestEntryReachabilityDynamicAllEdge(t *testing.T) {
	t.Setenv(compileEntryReachabilityEnv, "")
	fs := filesys.NewVirtualFs()
	plan := entryCutPlan(
		entryTestUnit("php:a", "a", "a/a.php"),
		entryTestUnit("php:b", "b", "b/b.php"),
		entryTestUnit("php:c", "c", "c/c.php"),
	)
	plan.Edges = []ssa.UnitRef{
		{From: "php:a", Kind: ssa.UnitRefKindDynamicAll, Raw: "a/a.php"},
	}
	all := []string{"a/a.php", "b/b.php", "c/c.php"}
	c := newEntryCutConfig(t, []string{"a/a.php"}, true)

	cut, err := c.restrictToEntryReachability(fs, plan, all, all)
	require.NoError(t, err)
	require.Len(t, cut.Plan.Units, 3, "an unresolved dynamic include keeps every unit")
	requireFileSet(t, cut.HandlerFiles, all...)
}

func TestEntryReachabilityNoEntryKeepsPlan(t *testing.T) {
	t.Setenv(compileEntryReachabilityEnv, "")
	fs := filesys.NewVirtualFs()
	plan := entryCutPlan(
		entryTestUnit("a", "a", "a/A.java"),
		entryTestUnit("b", "b", "b/B.java"),
	)
	all := []string{"a/A.java", "b/B.java"}
	c := newEntryCutConfig(t, nil, true)

	cut, err := c.restrictToEntryReachability(fs, plan, all, all)
	require.NoError(t, err)
	require.False(t, cut.Applied)
	require.Same(t, plan, cut.Plan)
	requireFileSet(t, cut.HandlerFiles, all...)
}

func TestEntryReachabilityUnitKeyEntry(t *testing.T) {
	t.Setenv(compileEntryReachabilityEnv, "")
	fs := filesys.NewVirtualFs()
	plan := entryCutPlan(
		entryTestUnit("java:com.example.app", "com/example/app", "App.java"),
		entryTestUnit("java:com.example.lib", "com/example/lib", "Lib.java"),
	)
	plan.Edges = []ssa.UnitRef{{From: "java:com.example.app", To: "java:com.example.lib"}}
	all := []string{"App.java", "Lib.java"}
	c := newEntryCutConfig(t, []string{"java:com.example.app"}, true)

	cut, err := c.restrictToEntryReachability(fs, plan, all, all)
	require.NoError(t, err)
	require.Len(t, cut.Plan.Units, 2)
	requireFileSet(t, cut.HandlerFiles, all...)
}

func TestEntryReachabilityFiltersPlanOrder(t *testing.T) {
	units := entryCutPlan(
		entryTestUnit("a", "a", "a/A.java"),
		entryTestUnit("b", "b", "b/B.java"),
		entryTestUnit("c", "c", "c/C.java"),
	)
	keep := map[string]struct{}{"a": {}, "c": {}}
	filtered := filterUnitPlan(units, keep)
	require.Len(t, filtered.Units, 2)
	require.Len(t, filtered.Order, 2)
	require.Equal(t, "a", filtered.Order[0][0].Key)
	require.Equal(t, "c", filtered.Order[1][0].Key)
	require.Empty(t, filtered.Edges)
}

// The cut must not depend on the plan's SCC ordering, only on its edges.
func TestEntryReachabilityIgnoresSCCOrder(t *testing.T) {
	t.Setenv(compileEntryReachabilityEnv, "")
	fs := filesys.NewVirtualFs()
	plan := entryCutPlan(
		entryTestUnit("a", "a", "a/A.java"),
		entryTestUnit("b", "b", "b/B.java"),
	)
	plan.Edges = []ssa.UnitRef{{From: "a", To: "b"}}
	plan.Order = [][]*CompileUnit{{plan.Units["b"]}, {plan.Units["a"]}}
	all := []string{"a/A.java", "b/B.java"}
	c := newEntryCutConfig(t, []string{"a/A.java"}, true)

	cut, err := c.restrictToEntryReachability(fs, plan, all, all)
	require.NoError(t, err)
	requireFileSet(t, cut.HandlerFiles, all...)
}

// A Maven tree's entry is usually a source directory, not a package path.
func TestEntryReachabilitySourceDirectoryEntry(t *testing.T) {
	t.Setenv(compileEntryReachabilityEnv, "")
	fs := filesys.NewVirtualFs()
	plan := entryCutPlan(
		entryTestUnit("java:com.example.app", "com/example/app", "src/main/java/com/example/app/App.java"),
		entryTestUnit("java:com.example.lib", "com/example/lib", "src/main/java/com/example/lib/Lib.java"),
		entryTestUnit("java:com.other", "com/other", "src/main/java/com/other/Other.java"),
	)
	plan.Edges = []ssa.UnitRef{{From: "java:com.example.app", To: "java:com.example.lib"}}
	all := []string{
		"src/main/java/com/example/app/App.java",
		"src/main/java/com/example/lib/Lib.java",
		"src/main/java/com/other/Other.java",
	}
	c := newEntryCutConfig(t, []string{"src/main/java/com/example/app"}, true)

	cut, err := c.restrictToEntryReachability(fs, plan, all, all)
	require.NoError(t, err)
	require.Contains(t, cut.Plan.Units, "java:com.example.app")
	require.Contains(t, cut.Plan.Units, "java:com.example.lib")
	require.NotContains(t, cut.Plan.Units, "java:com.other")
}

// A module directory seeds both the resource unit whose Path is that directory
// and the Java package units that only match by file prefix. Short-circuiting
// the second lookup would keep only the pom and drop every source.
func TestEntryReachabilityModuleDirectorySeedsSources(t *testing.T) {
	t.Setenv(compileEntryReachabilityEnv, "")
	fs := filesys.NewVirtualFs()
	plan := entryCutPlan(
		entryTestUnit("resource:ruoyi-gateway", "ruoyi-gateway", "ruoyi-gateway/pom.xml"),
		entryTestUnit("java:com.ruoyi.gateway", "com/ruoyi/gateway", "ruoyi-gateway/src/main/java/com/ruoyi/gateway/App.java"),
		entryTestUnit("java:com.ruoyi.common.core", "com/ruoyi/common/core", "ruoyi-common/src/main/java/com/ruoyi/common/core/Core.java"),
		entryTestUnit("java:com.ruoyi.system", "com/ruoyi/system", "ruoyi-modules/src/main/java/com/ruoyi/system/Sys.java"),
	)
	plan.Edges = []ssa.UnitRef{{From: "java:com.ruoyi.gateway", To: "java:com.ruoyi.common.core"}}
	handlerFiles := []string{
		"ruoyi-gateway/src/main/java/com/ruoyi/gateway/App.java",
		"ruoyi-common/src/main/java/com/ruoyi/common/core/Core.java",
		"ruoyi-modules/src/main/java/com/ruoyi/system/Sys.java",
	}
	preHandlerFiles := append([]string{"ruoyi-gateway/pom.xml"}, handlerFiles...)
	c := newEntryCutConfig(t, []string{"ruoyi-gateway"}, true)

	cut, err := c.restrictToEntryReachability(fs, plan, handlerFiles, preHandlerFiles)
	require.NoError(t, err)
	require.Contains(t, cut.Plan.Units, "java:com.ruoyi.gateway")
	require.Contains(t, cut.Plan.Units, "java:com.ruoyi.common.core")
	require.NotContains(t, cut.Plan.Units, "java:com.ruoyi.system")
	requireFileSet(t, cut.HandlerFiles,
		"ruoyi-gateway/src/main/java/com/ruoyi/gateway/App.java",
		"ruoyi-common/src/main/java/com/ruoyi/common/core/Core.java",
	)
}

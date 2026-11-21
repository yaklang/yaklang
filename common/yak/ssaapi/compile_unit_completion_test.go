package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestCompileUnitCompletionTwoLibraries(t *testing.T) {
	app := newPipelineTestProgram(t, "left", "right")
	plan, batch := pipelineTestPlan([]string{"left", "right"}) // Two SCCs, one execution barrier.
	c := newCompileUnitCompletion(app, plan.Order)
	require.Equal(t, 2, c.complete(batch.unitKeys))
	for _, key := range batch.unitKeys {
		require.True(t, app.ProgramForCompileUnit(key).IsCompileSealed(), key)
	}
	require.False(t, app.IsCompileSealed())
	require.Zero(t, c.complete(batch.unitKeys), "replaying a barrier must not count a library twice")
}

func TestCompileUnitCompletionUnbuiltFuture(t *testing.T) {
	app := newPipelineTestProgram(t, "left")
	plan, _ := pipelineTestPlan([]string{"left", "future"})
	c := newCompileUnitCompletion(app, plan.Order)
	// Pre-handlers have not created future's Program at this barrier.
	require.Nil(t, app.ProgramForCompileUnit("java:future"))
	require.Equal(t, 1, c.complete([]string{"java:left"}))
	future := app.NewLibrary("future", nil)
	importOnly := app.NewLibrary("foreign", nil)
	require.Equal(t, 1, c.complete([]string{"java:future"}))
	require.True(t, future.IsCompileSealed())
	require.False(t, importOnly.IsCompileSealed())
	require.False(t, app.IsCompileSealed())
}

func TestCompileUnitCompletionSharedAndTestPackage(t *testing.T) {
	app := newPipelineTestProgram(t)
	a := &CompileUnit{Key: "dir:one", DeclaredLibrary: true, LibraryNames: []string{"common", "common_test"}}
	b := &CompileUnit{Key: "dir:two", DeclaredLibrary: true, LibraryName: "common"}
	app.CompileUnits = []*CompileUnit{a, b}
	common := app.NewLibrary("common", nil)
	testLib := app.NewLibrary("common_test", nil)
	// The registration owner of a Go directory is the application, not either body owner.
	require.Same(t, app, app.EnsureLibraryForCompileUnit(a.Key))
	c := newCompileUnitCompletion(app, [][]*CompileUnit{{a}, {b}})
	require.Equal(t, 1, c.complete([]string{a.Key}))
	require.True(t, testLib.IsCompileSealed())
	require.False(t, common.IsCompileSealed())
	require.False(t, app.IsCompileSealed())
	require.Equal(t, 1, c.complete([]string{b.Key}))
	require.True(t, common.IsCompileSealed())
	require.Equal(t, 2, c.sealed)
}

func TestCompileUnitCompletionSerialFrontend(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("a/A.java", "package a; class A { int f() { return 1; } }")
	vf.AddFile("b/B.java", "package b; class B { int f() { return 2; } }")
	cfg, err := DefaultConfig(WithFileSystem(vf), WithLanguage(ssaconfig.JAVA), WithMemory())
	require.NoError(t, err)
	// Expose only the base interface. Completion is not an opt-in feature of
	// ConcurrentUnitBuilder; both serial and parallel compiles have barriers.
	cfg.LanguageBuilder = struct{ ssa.Builder }{cfg.LanguageBuilder}
	_, err = cfg.parseProjectWithFSUnits(vf, func(float64, string, ...any) {})
	require.NoError(t, err)
	require.NotNil(t, cfg.unitCompletion)
	require.Equal(t, 2, cfg.unitCompletion.sealed)
}

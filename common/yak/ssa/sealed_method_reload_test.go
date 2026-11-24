package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// A released method table keeps only ids. Dispatch must reload the same
// function skeleton, so a call site resolves identically before and after the
// release.
func TestReleasedBlueprintMethodsReloadByID(t *testing.T) {
	t.Setenv("YAK_SSA_BLUEPRINT_METHOD_RELEASE", "1")
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("release-blueprint-method"))
	require.NoError(t, err)
	cfg.SetCompileUnitSplit(true)
	prog := NewProgram(cfg, ProgramCacheDBWrite, Application, nil, "", 1)

	prog.BeginCompileUnit("dir:pkg")
	builder := prog.GetAndCreateFunctionBuilder("", "Helper")
	class := builder.CreateBlueprintWithPkgName("Service")
	require.NotNil(t, class)

	normal := builder.NewFunc("service-normal")
	static := builder.NewFunc("service-static")
	class.RegisterNormalMethodExact("M", normal)
	class.RegisterStaticMethodExact("S", static)
	normalID, staticID := normal.GetId(), static.GetId()
	require.Positive(t, normalID)
	require.Positive(t, staticID)

	require.Same(t, normal, class.GetNormalMethod("M"), "resident lookup returns the registered function")
	builder.Finish()
	prog.EndCompileUnit()
	require.NoError(t, prog.Cache.SaveToDatabase())

	released := prog.ReleaseSealedMethodTables()
	require.Positive(t, released, "the sealed blueprint must release its method slots")
	require.Empty(t, class.NormalMethod, "the normal method table must be cleared")
	require.Empty(t, class.StaticMethod, "the static method table must be cleared")

	reloaded := class.GetNormalMethod("M")
	require.NotNil(t, reloaded, "a released normal method must reload")
	require.Equal(t, normalID, reloaded.GetId(), "reload must reuse the persisted id")

	prog.Cache.FlushInstructionSaver()
	reloadedStatic := class.GetStaticMethod("S")
	require.NotNil(t, reloadedStatic, "a released static method must reload")
	require.Equal(t, staticID, reloadedStatic.GetId(), "reload must reuse the persisted id")

	// The reloaded skeleton is published back into the table, so a second
	// lookup does not touch the database again.
	require.Same(t, reloaded, class.GetNormalMethod("M"))
}

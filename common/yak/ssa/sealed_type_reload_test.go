package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func newSealedReloadProgram(t *testing.T, name string) *Program {
	t.Helper()
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName(name))
	require.NoError(t, err)
	cfg.SetCompileUnitSplit(true)
	return NewProgram(cfg, ProgramCacheDBWrite, Application, nil, "", 1)
}

// A sealed unit also drops its named types. The id recorded when the blueprint
// was registered reloads the type from ir_types_v2, so method and field
// resolution keeps working after the object graph is gone.
func TestGetTypeReloadsSealedUnit(t *testing.T) {
	prog := newSealedReloadProgram(t, "reload-sealed-type")
	prog.BeginCompileUnit("dir:pkg")
	builder := prog.GetAndCreateFunctionBuilder("", "Helper")
	blueprint := builder.CreateBlueprintWithPkgName("Service")
	require.NotNil(t, blueprint)
	id := blueprint.GetId()
	require.Positive(t, id, "a registered blueprint must have an id")
	builder.Finish()
	prog.EndCompileUnit()
	require.NoError(t, prog.Cache.SaveToDatabase())

	prog.Blueprint.Delete("Service")
	typ := prog.GetTypeWithPkgName("Service", "")
	require.NotNil(t, typ, "a sealed type must reload by name")
	require.Equal(t, id, typ.GetId(), "reload must reuse the persisted type id")

	cached, ok := prog.Blueprint.Get("Service")
	require.True(t, ok, "the reloaded blueprint is re-registered")
	require.Equal(t, id, cached.GetId())
}

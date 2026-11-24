package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// A reloaded blueprint must still resolve members. The type row only carries
// the container id; the member values live in ir_offsets and load on demand,
// so dropping the object graph must not lose the class surface.
func TestReloadedBlueprintResolvesMembers(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("reload-blueprint-member"))
	require.NoError(t, err)
	cfg.SetCompileUnitSplit(true)
	prog := NewProgram(cfg, ProgramCacheDBWrite, Application, nil, "", 1)

	prog.BeginCompileUnit("dir:pkg")
	builder := prog.GetAndCreateFunctionBuilder("", "Helper")
	blueprint := builder.CreateBlueprintWithPkgName("Service")
	require.NotNil(t, blueprint)
	blueprint.RegisterStaticMember("Version", builder.EmitConstInst("1.0"), false)
	id := blueprint.GetId()
	builder.Finish()
	prog.EndCompileUnit()
	require.NoError(t, prog.Cache.SaveToDatabase())

	prog.Blueprint.Delete("Service")
	typ := prog.GetTypeWithPkgName("Service", "")
	require.NotNil(t, typ, "a sealed blueprint must reload by name")

	reloaded, ok := ToBluePrintType(typ)
	require.True(t, ok)
	require.Equal(t, id, reloaded.GetId())
	require.NotNil(t, reloaded.Container(), "the container id must survive the reload")
	require.NotNil(t, reloaded.GetStaticMember("Version"), "class members must resolve after the reload")
}

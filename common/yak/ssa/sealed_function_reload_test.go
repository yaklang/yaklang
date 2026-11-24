package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// A sealed unit drops its *Function objects so the whole body graph can leave
// memory. A later import must still resolve the name: the id recorded at
// creation time reloads the persisted row, and the reloaded skeleton is cached
// again for subsequent lookups.
func TestGetFunctionReloadsSealedUnit(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("reload-sealed"))
	require.NoError(t, err)
	cfg.SetCompileUnitSplit(true)
	prog := NewProgram(cfg, ProgramCacheDBWrite, Application, nil, "", 1)

	prog.BeginCompileUnit("dir:pkg")
	builder := prog.GetAndCreateFunctionBuilder("", "Helper")
	fn := builder.Function
	value := builder.EmitConstInst(11)
	builder.EmitReturn([]Value{value})
	builder.Finish()
	prog.EndCompileUnit()
	id := fn.GetId()
	require.NoError(t, prog.Cache.SaveToDatabase())

	prog.Funcs.Delete("Helper")
	reloaded := prog.GetFunctionEx("Helper", "")
	require.NotNil(t, reloaded, "a sealed function must reload by name")
	require.Equal(t, id, reloaded.GetId(), "reload must reuse the persisted id")
	require.Equal(t, "Helper", reloaded.GetName())

	cached, ok := prog.Funcs.Get("Helper")
	require.True(t, ok, "the reloaded function is re-registered for later lookups")
	require.Equal(t, id, cached.GetId())
}

package ssaapi

import (
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"testing"
)

func TestBodyCheckpointPreservesLiveTypeKeys(t *testing.T) {
	t.Setenv("YAK_SSA_FLUSH_COMPILE_UNIT_THRESHOLD", "1")
	t.Setenv("YAK_SSA_KEEP_OBJECT_TYPE_KEYS", "")
	name := uuid.NewString()
	t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), name) })
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName(name))
	require.NoError(t, err)
	cfg.SetCompileUnitSplit(true)
	p := ssa.NewProgram(cfg, ssa.ProgramCacheDBWrite, ssa.Application, filesys.NewVirtualFs(), "", 0)
	unit := &CompileUnit{Language: ssaconfig.GO, Bytes: 8 * defaultCompileUnitBatchMinBytes}
	task := compileBatchCleanup{program: p, batch: compileUnitExecutionBatch{units: []*CompileUnit{unit}}}
	unit.Bytes--
	require.Nil(t, task.bodyCheckpoint())
	unit.Bytes++
	task.holdSSAIR = true
	require.Nil(t, task.bodyCheckpoint())
	task.holdSSAIR = false
	task.incremental = true
	require.Nil(t, task.bodyCheckpoint())
	task.incremental = false
	checkpoint := task.bodyCheckpoint()
	require.NotNil(t, checkpoint)
	var keys []ssa.Value
	var types []*ssa.ObjectType
	for _, name := range []string{"Left", "Right", "双字"} {
		b := p.NewFunction("build" + name).GetOrCreateBuilder()
		key := b.EmitConstInst(name)
		typ := ssa.NewStructType()
		typ.AddField(key, ssa.NewPointerType())
		b.EmitEmptyContainer().SetType(typ)
		keys = append(keys, key)
		types = append(types, typ)
		b.Finish()
		checkpoint()
		for i, typ := range types {
			require.Same(t, keys[i], typ.Keys[0], "a later body still references the declaring field")
		}
	}
	require.GreaterOrEqual(t, p.DetachObjectTypeKeys(), len(keys))
	require.NoError(t, p.Cache.SaveToDatabase())
}

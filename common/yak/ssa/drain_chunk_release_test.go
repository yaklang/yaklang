package ssa

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// Check the two write backends. A checkpoint must do real local work,
// without changing a captured variable, the returned value or an open CFG.
func TestDrainDropsLocalAndKeepsSharedNames(t *testing.T) {
	for _, backend := range []string{"writer", "resident"} {
		t.Run(backend, func(t *testing.T) {
			var p *Program
			if backend == "resident" {
				p = newResidentDeltaProgram(t)
			} else {
				name := uuid.NewString()
				p = newProgramWithTTL(name, time.Hour, ProgramCacheDBWrite, filesys.NewVirtualFs())
				t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), name) })
			}
			fn, open := p.NewFunction("privateBody"), p.NewFunction("later")
			b := fn.GetOrCreateBuilder()
			scope := b.CurrentBlock.ScopeTable
			local := b.CreateLocalVariable("privateName")
			lv := b.EmitConstInst(17)
			b.AssignVariable(local, lv)
			shared := b.CreateLocalVariable("sharedName")
			sv := b.EmitConstInst(29)
			b.AssignVariable(shared, sv)
			noteCapturedByClosure(sv, shared.GetName())
			b.EmitReturn([]Value{sv})
			b.Finish()
			chunk := drainBodyChunk{prog: p, size: 1}
			require.NoError(t, chunk.addFinished(fn))
			require.True(t, p.Cache.instructions.isPersisted(lv.GetId()))
			require.False(t, p.Cache.hasResidentInstruction(lv.GetId()))
			require.Nil(t, local.Value)
			require.Equal(t, lv.GetId(), local.GetValue().GetId())
			require.Same(t, sv, scope.ReadValue("sharedName"))
			require.Same(t, scope, b.CurrentBlock.ScopeTable)
			require.False(t, p.Cache.instructions.isPersisted(open.EnterBlock))
			require.Same(t, open, p.Cache.GetInstruction(open.GetId()))
			require.NoError(t, p.Cache.SaveToDatabase())
		})
	}
}

// Both entry blocks exist before either body runs. Saving the entire program
// after the first body used to publish the second block as an empty block.
// Check the actual stored CFG, not a count or an in-memory builder pointer.
func TestDrainKeepsNextFunctionReturn(t *testing.T) {
	for _, size := range []string{"0", "1"} {
		t.Run("chunk="+size, func(t *testing.T) {
			t.Setenv("YAK_SSA_DRAIN_CHUNK", size)
			name := uuid.NewString()
			db := ssadb.GetDB()
			t.Cleanup(func() { ssadb.DeleteProgram(db, name) })
			p := newProgramWithTTL(name, time.Hour, ProgramCacheDBWrite, filesys.NewVirtualFs())
			a, z := p.NewFunction("a"), p.NewFunction("z")
			returns := map[*Function]int64{}
			for _, fn := range []*Function{a, z} {
				fn := fn
				fn.AddLazyBuilder(func() {
					b := fn.GetOrCreateBuilder()
					v := b.EmitConstInst(fn.GetName())
					returns[fn] = b.EmitReturn([]Value{v}).GetId()
					b.Finish()
				})
			}
			if size == "0" {
				p.LazyBuildCurrentProgram()
			} else {
				require.NoError(t, p.LazyBuildCurrentProgramChunked(DrainChunkSize()))
			}
			require.Len(t, returns, 2)
			require.NoError(t, p.Cache.SaveToDatabase())
			for _, fn := range []*Function{a, z} {
				fnRow := ssadb.GetIrCodeItemById(db, name, fn.GetId())
				require.NotNil(t, fnRow)
				loadedFn, err := NewLazyInstructionFromIrCode(fnRow, p)
				require.NoError(t, err)
				body, ok := ToFunction(loadedFn)
				require.True(t, ok)
				require.Contains(t, body.Blocks, fn.EnterBlock)
				row := ssadb.GetIrCodeItemById(db, name, fn.EnterBlock)
				require.NotNil(t, row)
				loaded, err := NewLazyInstructionFromIrCode(row, p)
				require.NoError(t, err)
				block, ok := ToBasicBlock(loaded)
				require.True(t, ok)
				require.Contains(t, block.Insts, returns[fn], "reloaded %s must reach its return", fn.GetName())
			}
		})
	}
}

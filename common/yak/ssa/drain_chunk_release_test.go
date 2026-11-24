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
			before := p.Cache.CountInstruction()
			require.NoError(t, chunk.addFinished(fn))
			require.Greater(t, before, p.Cache.CountInstruction(), "checkpoint must evict, not only persist")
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

// A checkpoint evicts rows that a later body may read again. The row alone is
// not enough: its type and its index entries live in the auxiliary stores, so
// a reload between checkpoints would see a partial value.
func TestDrainCheckpointKeepsReloadableCall(t *testing.T) {
	name := uuid.NewString()
	p := newProgramWithTTL(name, time.Hour, ProgramCacheDBWrite, filesys.NewVirtualFs())
	t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), name) })
	callee, _ := p.NewFunction("callee"), p.NewFunction("caller")
	b := callee.GetOrCreateBuilder()
	b.EmitReturn(nil)
	b.Finish()

	b = p.NewFunction("caller").GetOrCreateBuilder()
	a1, a2 := b.EmitConstInst(11), b.EmitConstInst(22)
	call := b.EmitCall(b.NewCall(callee, []Value{a1, a2}))
	b.EmitReturn([]Value{call})
	b.Finish()

	chunk := drainBodyChunk{prog: p, size: 1}
	require.NoError(t, chunk.addFinished(b.Function))
	require.True(t, p.Cache.instructions.isPersisted(call.GetId()))
	require.False(t, p.Cache.hasResidentInstruction(call.GetId()), "checkpoint must evict the call")

	reloaded, ok := ToCall(p.Cache.GetInstruction(call.GetId()))
	require.True(t, ok)
	require.Equal(t, []int64{a1.GetId(), a2.GetId()}, reloaded.Args)
	require.NotNil(t, reloaded.GetType(), "reloaded call keeps its type")
}

// A member value is reached through its owner's offset row. The checkpoint
// evicts it only after the auxiliary stores drained, so a reload keeps both
// the owner pair and the member's own row.
func TestDrainCheckpointKeepsReloadableMember(t *testing.T) {
	if !drainMemberRelease {
		t.Skip("member release disabled by YAK_SSA_DRAIN_MEMBERS=0")
	}
	name := uuid.NewString()
	p := newProgramWithTTL(name, time.Hour, ProgramCacheDBWrite, filesys.NewVirtualFs())
	t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), name) })
	fn := p.NewFunction("withMember")
	b := fn.GetOrCreateBuilder()
	obj := b.EmitUndefined("obj")
	member := b.EmitUndefined("obj.field")
	key := b.EmitConstInstPlaceholder("field")
	obj.AddMember(key, member)
	member.AddObjectKeyPair(obj, key)
	b.EmitReturn([]Value{member})
	b.Finish()

	chunk := drainBodyChunk{prog: p, size: 1}
	require.NoError(t, chunk.addFinished(fn))
	require.True(t, p.Cache.instructions.isPersisted(member.GetId()))
	require.False(t, p.Cache.hasResidentInstruction(member.GetId()), "checkpoint must evict the member")

	reloaded, ok := ToValue(p.Cache.GetInstruction(member.GetId()))
	require.True(t, ok)
	require.Equal(t, member.GetOpcode(), reloaded.GetOpcode())
	require.NotEmpty(t, reloaded.getAnValue().snapshotOwnerPairs(), "reloaded member keeps its owner pair")
}

// A reloaded value must still find the variable that pointed at it. That name
// lookup goes through ir_offsets, not the ir_codes row.
func TestDrainCheckpointKeepsVariableNameOnReload(t *testing.T) {
	name := uuid.NewString()
	p := newProgramWithTTL(name, time.Hour, ProgramCacheDBWrite, filesys.NewVirtualFs())
	t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), name) })
	fn := p.NewFunction("named")
	b := fn.GetOrCreateBuilder()
	variable := b.CreateLocalVariable("keptName")
	value := b.EmitConstInst(7)
	b.AssignVariable(variable, value)
	b.EmitReturn([]Value{value})
	b.Finish()

	chunk := drainBodyChunk{prog: p, size: 1}
	require.NoError(t, chunk.addFinished(fn))
	require.False(t, p.Cache.hasResidentInstruction(value.GetId()))

	reloaded, ok := ToValue(p.Cache.GetInstruction(value.GetId()))
	require.True(t, ok)
	require.NotNil(t, reloaded.GetVariable("keptName"), "reloaded value keeps its variable name")
}

// Draining a library empties today's queue; a later unit can add work to
// the same function. The second task must see the first task's binding and
// Finish must include its return. Check the persisted CFG, not only the flag.
// Default gate: a finished function's local binding survives a checkpoint, so
// a later builder added to the same function still sees it.
func TestLibraryDrainKeepsLaterBodyWork(t *testing.T) {
	for _, fnName := range []string{string(MainFunctionName), "staged"} {
		t.Run(fnName, func(t *testing.T) {
			name := uuid.NewString()
			db := ssadb.GetDB()
			t.Cleanup(func() { ssadb.DeleteProgram(db, name) })
			app := newProgramWithTTL(name, time.Hour, ProgramCacheDBWrite, filesys.NewVirtualFs())
			lib := app.NewLibrary("shared", nil)
			fn := lib.NewFunction(fnName)
			var initial, returned int64
			fn.AddLazyBuilder(func() {
				b := fn.GetOrCreateBuilder()
				v := b.EmitConstInst("from-first-unit")
				b.AssignVariable(b.CreateLocalVariable("carry"), v)
				initial = v.GetId()
			})
			require.NoError(t, lib.LazyBuildCurrentProgramChunked(1))
			require.Positive(t, initial)
			require.False(t, fn.hasPending())

			fn.AddLazyBuilder(func() {
				b := fn.GetOrCreateBuilder()
				if b.CurrentBlock.ScopeTable != nil {
					if v := b.PeekValue("carry"); v != nil {
						returned = b.EmitReturn([]Value{v}).GetId()
					}
				}
				b.Finish()
			})
			require.NoError(t, lib.LazyBuildCurrentProgramChunked(1))
			require.Positive(t, returned, "the later unit must still see the first unit's binding")
			require.True(t, fn.IsFinished())
			require.Equal(t, StringTypeKind, fn.Type.ReturnType.GetTypeKind())
			require.NoError(t, app.Cache.SaveToDatabase())
			load := func(id int64) Instruction {
				row := ssadb.GetIrCodeItemById(db, name, id)
				require.NotNil(t, row)
				inst, err := NewLazyInstructionFromIrCode(row, app)
				require.NoError(t, err)
				return inst
			}
			block, ok := ToBasicBlock(load(fn.EnterBlock))
			require.True(t, ok)
			require.Contains(t, block.Insts, returned)
			ret, ok := ToReturn(load(returned))
			require.True(t, ok)
			require.Equal(t, []int64{initial}, ret.Results)
		})
	}
}

// drainOpenEligibility treats "no pending lazy builder" as completion, but a
// function can still receive work after a checkpoint. The checkpoint has
// already dropped the name and the resident value, so the later builder sees
// nothing. This guard records why YAK_SSA_DRAIN_OPEN stays off: if it starts
// failing, the release learned to keep a reloadable binding and the flag can be
// re-measured on yaklang.
func TestDrainOpenDropsLaterBodyState(t *testing.T) {
	old := drainOpenEligibility
	drainOpenEligibility = true
	t.Cleanup(func() { drainOpenEligibility = old })
	name := uuid.NewString()
	db := ssadb.GetDB()
	t.Cleanup(func() { ssadb.DeleteProgram(db, name) })
	app := newProgramWithTTL(name, time.Hour, ProgramCacheDBWrite, filesys.NewVirtualFs())
	lib := app.NewLibrary("shared", nil)
	fn := lib.NewFunction("staged")
	var initial, returned int64
	fn.AddLazyBuilder(func() {
		b := fn.GetOrCreateBuilder()
		v := b.EmitConstInst("from-first-unit")
		b.AssignVariable(b.CreateLocalVariable("carry"), v)
		initial = v.GetId()
	})
	require.NoError(t, lib.LazyBuildCurrentProgramChunked(1))
	require.Positive(t, initial)
	require.True(t, fn.hasPending() == false)
	fn.AddLazyBuilder(func() {
		b := fn.GetOrCreateBuilder()
		if b.CurrentBlock.ScopeTable != nil {
			if v := b.PeekValue("carry"); v != nil {
				returned = b.EmitReturn([]Value{v}).GetId()
			}
		}
		b.Finish()
	})
	require.NoError(t, lib.LazyBuildCurrentProgramChunked(1))
	require.Zero(t, returned, "the open gate released a binding the later builder still needed")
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

package ssa

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func newResidentDeltaProgram(t *testing.T) *Program {
	t.Helper()
	name := uuid.NewString()
	t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), name) })
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName(name))
	require.NoError(t, err)
	cfg.SetCompileProjectBytes(fastPathProjectByteThreshold / 2)
	prog := NewProgram(cfg, ProgramCacheDBWrite, Application, filesys.NewVirtualFs(), "", 1)
	require.Equal(t, "resident-fast-path", prog.Cache.InstructionCacheMode())
	return prog
}

func TestFastPathFinalFlushSkipsUnchangedInstructions(t *testing.T) {
	prog := newResidentDeltaProgram(t)
	builder := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	inst := builder.EmitUndefined("unchanged")
	builder.Finish()
	store := prog.Cache.instructions
	require.NoError(t, store.residentCache.Flush(false))
	before := store.PersistenceStats()
	require.Greater(t, before.WriteOperations, int64(0))

	// Reject a real SQL UPDATE, rather than trusting only the save counters.
	trigger := "reject_unchanged_ir_" + strings.ReplaceAll(prog.Name, "-", "_")
	db := ssadb.GetDB()
	require.NoError(t, db.Exec(fmt.Sprintf(`CREATE TRIGGER %s BEFORE UPDATE ON ir_codes
		WHEN OLD.program_name = '%s' AND OLD.code_id = %d
		BEGIN SELECT RAISE(ABORT, 'unchanged IR must not be updated'); END`, trigger, prog.Name, inst.GetId())).Error)
	t.Cleanup(func() { require.NoError(t, db.Exec("DROP TRIGGER IF EXISTS "+trigger).Error) })

	require.NoError(t, store.Close(nil))
	require.NoError(t, store.Close(nil))
	require.Equal(t, before.WriteOperations, store.PersistenceStats().WriteOperations,
		"unchanged snapshots must not issue any additional database writes")
	require.False(t, prog.Cache.hasResidentInstruction(inst.GetId()), "saved anonymous values should be released")
	loaded := prog.Cache.GetInstruction(inst.GetId())
	require.NotNil(t, loaded)
	require.Equal(t, inst.GetId(), loaded.GetId())
	require.Equal(t, inst.GetOpcode(), loaded.GetOpcode())
	require.Equal(t, inst.GetName(), loaded.GetName())
	require.Equal(t, before.WriteOperations, store.PersistenceStats().WriteOperations, "clean reload must not requeue a database write")
}

func TestFastPathFinalFlushPersistsChangedAndNewInstructions(t *testing.T) {
	prog := newResidentDeltaProgram(t)
	builder := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	left := builder.EmitUndefined("left")
	right := builder.EmitUndefined("right")
	builder.EmitBinOp(OpAdd, left, right)
	otherUser := builder.EmitBinOp(OpAdd, right, right)
	left.SetExtern(true)
	builder.Finish()
	store := prog.Cache.instructions
	require.NoError(t, store.residentCache.Flush(false))

	// Exercise zero-valued flags and an in-place slice edit without Set/MarkDirty.
	left.SetExtern(false)
	require.Len(t, left.userList, 1)
	left.userList[0] = otherUser.GetId()
	lateBuilder := prog.GetAndCreateFunctionBuilder("", "late")
	late := lateBuilder.EmitUndefined("new_after_flush")
	lateBuilder.Finish()
	require.NoError(t, store.Close(nil))

	var got ssadb.IrCode
	require.NoError(t, ssadb.GetDB().Where("program_name = ? AND code_id = ?", prog.Name, left.GetId()).First(&got).Error)
	require.False(t, got.IsExternal)
	require.Equal(t, ssadb.Int64Slice{otherUser.GetId()}, got.Users)
	require.NotNil(t, ssadb.GetIrCodeItemById(ssadb.GetDB(), prog.Name, late.GetId()))
	before := store.PersistenceStats().WriteOperations
	require.NoError(t, store.Close(nil))
	require.Equal(t, before, store.PersistenceStats().WriteOperations,
		"a successfully saved new snapshot must be skipped on repeated final flush")
}

func TestFastPathFinalFlushRetriesFailedChanges(t *testing.T) {
	prog := newResidentDeltaProgram(t)
	builder := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	inst := builder.EmitUndefined("retry")
	builder.Finish()
	store := prog.Cache.instructions
	require.NoError(t, store.residentCache.Flush(false))
	before := store.PersistenceStats().WriteOperations
	inst.SetExtern(true)

	trigger := "reject_changed_ir_" + strings.ReplaceAll(prog.Name, "-", "_")
	db := ssadb.GetDB()
	require.NoError(t, db.Exec(fmt.Sprintf(`CREATE TRIGGER %s BEFORE UPDATE ON ir_codes
		WHEN NEW.program_name = '%s' AND NEW.code_id = %d AND NEW.is_external = 1
		BEGIN SELECT RAISE(ABORT, 'reject changed IR'); END`, trigger, prog.Name, inst.GetId())).Error)
	t.Cleanup(func() { require.NoError(t, db.Exec("DROP TRIGGER IF EXISTS "+trigger).Error) })
	require.ErrorContains(t, store.Close(nil), "reject changed IR")
	require.Equal(t, before, store.PersistenceStats().WriteOperations)
	var got ssadb.IrCode
	require.NoError(t, db.Where("program_name = ? AND code_id = ?", prog.Name, inst.GetId()).First(&got).Error)
	require.False(t, got.IsExternal)

	require.NoError(t, db.Exec("DROP TRIGGER "+trigger).Error)
	require.NoError(t, store.Close(nil))
	got = ssadb.IrCode{}
	require.NoError(t, db.Where("program_name = ? AND code_id = ?", prog.Name, inst.GetId()).First(&got).Error)
	require.True(t, got.IsExternal, "a failed save must not advance the persisted fingerprint")
	after := store.PersistenceStats().WriteOperations
	require.NoError(t, store.Close(nil))
	require.Equal(t, after, store.PersistenceStats().WriteOperations)
}

func TestResidentIRFingerprintUsesPersistedStrings(t *testing.T) {
	raw := &ssadb.IrCode{Name: "name\xff", Variable: ssadb.StringSlice{"var\x00"}}
	canonical := &ssadb.IrCode{Name: "name", Variable: ssadb.StringSlice{"var"}}
	rawFingerprint, err := irCodePersistenceFingerprint(raw)
	require.NoError(t, err)
	canonicalFingerprint, err := irCodePersistenceFingerprint(canonical)
	require.NoError(t, err)
	require.Equal(t, canonicalFingerprint, rawFingerprint,
		"equivalent payloads after the database write hook must not cause another UPDATE")
	require.Equal(t, "name\xff", raw.Name)
	require.Equal(t, ssadb.StringSlice{"var\x00"}, raw.Variable)

	literalReplacement := &ssadb.IrCode{Name: "name\ufffd", Variable: canonical.Variable}
	literalFingerprint, err := irCodePersistenceFingerprint(literalReplacement)
	require.NoError(t, err)
	require.NotEqual(t, rawFingerprint, literalFingerprint,
		"JSON replaces invalid UTF-8 with U+FFFD, but the database drops it; those writes differ")
}

func TestResidentIRFingerprintIncludesRelationPairs(t *testing.T) {
	for _, field := range []string{"members", "member_pairs", "owner_pairs"} {
		t.Run(field, func(t *testing.T) {
			makeRow := func(value int64) *ssadb.IrCode {
				var pairs ssadb.Int64Map
				pairs.Append(7, value)
				ir := &ssadb.IrCode{}
				switch field {
				case "members":
					ir.ObjectMembers = pairs
				case "member_pairs":
					ir.ObjectMemberPairs = pairs
				case "owner_pairs":
					ir.ObjectOwnerPairs = pairs
				}
				return ir
			}
			before, err := irCodePersistenceFingerprint(makeRow(11))
			require.NoError(t, err)
			after, err := irCodePersistenceFingerprint(makeRow(19))
			require.NoError(t, err)
			require.NotEqual(t, before, after,
				"Int64Map items have private fields; their SQL values, not empty JSON objects, must be compared")
		})
	}
}

func TestResidentIRFingerprintTreatsEmptySQLSlicesEqually(t *testing.T) {
	before, err := irCodePersistenceFingerprint(&ssadb.IrCode{})
	require.NoError(t, err)
	after, err := irCodePersistenceFingerprint(&ssadb.IrCode{
		Users: ssadb.Int64Slice{}, Variable: ssadb.StringSlice{}, ObjectMemberPairs: ssadb.Int64Map{},
	})
	require.NoError(t, err)
	require.Equal(t, before, after, "nil and empty custom slices both persist as an empty SQL string")
}

func TestFastPathDeletedInstructionStaysRemoved(t *testing.T) {
	for _, kind := range []string{"placeholder", "phi", "constant"} {
		t.Run(kind, func(t *testing.T) {
			prog := newResidentDeltaProgram(t)
			defer closeUnsavedFlushFixture(t, prog)()
			b := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
			live := b.EmitUndefined("live")
			var value Value
			switch kind {
			case "placeholder":
				value = b.EmitUndefined("pending")
			case "phi":
				value = b.EmitPhi("selected", Values{live, b.EmitConstInst(2)})
			case "constant":
				value = b.EmitConstInst("temporary")
			}
			id := value.GetId()
			require.Positive(t, id)
			DeleteInst(value)
			// Rebinding another member can still touch the old object.
			value.SetVerboseName("old owner")
			value.SetName("old slot")
			value.SetType(CreateNumberType())
			live.SetVerboseName("still referenced")
			_, found := prog.GetInstructionById(id)
			require.False(t, found)
			b.Finish()
			require.NoError(t, prog.Cache.instructions.residentCache.Flush(false))
			require.Nil(t, ssadb.GetIrCodeItemById(ssadb.GetDB(), prog.Name, id))
			require.NotNil(t, ssadb.GetIrCodeItemById(ssadb.GetDB(), prog.Name, live.GetId()))
		})
	}
}

func TestFastPathExplicitRegistrationAfterRemoval(t *testing.T) {
	prog := newResidentDeltaProgram(t)
	defer closeUnsavedFlushFixture(t, prog)()
	b := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	value := b.EmitUndefined("pending")
	prog.DeleteInstruction(value)
	prog.SetVirtualRegister(value)
	store := prog.Cache.instructions.residentCache
	require.NoError(t, store.Flush(false))
	value.SetName("ready")
	require.Positive(t, store.DirtyCount())
	require.NoError(t, store.Flush(false))
	row := ssadb.GetIrCodeItemById(ssadb.GetDB(), prog.Name, value.GetId())
	require.NotNil(t, row)
	require.Equal(t, "ready", row.Name)
}

func TestPublishedInstructionRemoval(t *testing.T) {
	for _, split := range []bool{false, true} {
		for _, op := range []string{"member", "arithmetic", "constant"} {
			t.Run(fmt.Sprintf("split=%t/%s", split, op), func(t *testing.T) {
				name := uuid.NewString()
				t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), name) })
				cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName(name))
				require.NoError(t, err)
				cfg.SetCompileProjectBytes(fastPathProjectByteThreshold / 2)
				cfg.SetCompileUnitSplit(split)
				p := NewProgram(cfg, ProgramCacheDBWrite, Application, filesys.NewVirtualFs(), "", 1)
				b := p.GetAndCreateFunctionBuilder("", "build")
				anchor := b.EmitUndefined("kept")
				var replaced Value
				switch op {
				case "member":
					replaced = b.EmitUndefined("oldSlot")
				case "arithmetic":
					replaced = b.EmitBinOp(OpAdd, anchor, b.EmitConstInst(3))
				case "constant":
					replaced = b.EmitConstInst("retired")
				}
				id := replaced.GetId()
				b.Finish()
				if split {
					p.Cache.FlushCompileUnit("first")
					p.Cache.FlushInstructionSaver()
				} else {
					require.NoError(t, p.Cache.instructions.residentCache.Flush(false))
				}
				db := ssadb.GetDB()
				require.NotNil(t, ssadb.GetIrCodeByIdFast(db, name, id))
				require.NotNil(t, p.Cache.GetInstruction(id))
				DeleteInst(replaced)
				require.Nil(t, p.Cache.GetInstruction(id))
				require.NoError(t, p.Cache.SaveToDatabase())
				require.Nil(t, ssadb.GetIrCodeItemById(db, name, id))
				require.Nil(t, ssadb.GetIrCodeByIdFast(db, name, id))
				kept := ssadb.GetIrCodeItemById(db, name, anchor.GetId())
				require.NotNil(t, kept)
				require.NotContains(t, kept.Users, id, "a retired instruction must disappear from its operands")
				require.False(t, p.Cache.instructions.isPersisted(id))
			})
		}
	}
}

func TestSpilledRelationsSurviveFinalDrain(t *testing.T) {
	for _, mid := range []string{"final", "flush", "evicted"} {
		for _, kind := range []string{"users", "occultation", "members", "read-only"} {
			t.Run(fmt.Sprintf("mid=%s/%s", mid, kind), func(t *testing.T) {
				name := uuid.NewString()
				t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), name) })
				cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName(name))
				require.NoError(t, err)
				cfg.SetCompileProjectBytes(fastPathProjectByteThreshold / 2)
				cfg.SetCompileUnitSplit(true)
				p := NewProgram(cfg, ProgramCacheDBWrite, Application, filesys.NewVirtualFs(), "", 1)
				b := p.GetAndCreateFunctionBuilder("", "first")
				origin := b.EmitUndefined("item")
				id := origin.GetId()
				b.Finish()
				p.Cache.FlushCompileUnit("first")
				p.Cache.FlushInstructionSaver()
				db := ssadb.GetDB()
				require.NotNil(t, ssadb.GetIrCodeItemById(db, name, id))
				reloaded, ok := p.Cache.GetInstruction(id).(*LazyInstruction)
				require.True(t, ok)
				if mid == "evicted" {
					p.Cache.FlushCompileUnit("idle")
					p.Cache.FlushInstructionSaver()
					p.ReleasePersistedOrdinaryValues()
					require.False(t, p.Cache.hasResidentInstruction(id))
				}
				second := p.GetAndCreateFunctionBuilder("", "second")
				other := second.EmitUndefined("peer")
				key := second.EmitConstInst("field")
				use := second.EmitBinOp(OpAdd, other, key)
				switch kind {
				case "users":
					reloaded.AddUser(use.(User))
				case "occultation":
					reloaded.AddOccultation(other)
				case "members":
					reloaded.AddMember(key, other)
				case "read-only":
					require.Empty(t, reloaded.GetUsers())
				}
				require.Equal(t, kind != "read-only", reloaded.ShouldSave())
				second.Finish()
				if mid != "final" {
					p.Cache.FlushCompileUnit("second")
					p.Cache.FlushInstructionSaver()
					p.ReleasePersistedOrdinaryValues()
					direct := ssadb.GetIrCodeItemById(db, name, id)
					cached := ssadb.GetIrCodeByIdFast(db, name, id)
					require.NotNil(t, cached)
					require.NotNil(t, direct)
					require.Equal(t, direct.IsObject, cached.IsObject)
					require.Equal(t, direct.Users, cached.Users)
					require.Equal(t, direct.Occulatation, cached.Occulatation)
				}
				require.NoError(t, p.Cache.SaveToDatabase())
				row := ssadb.GetIrCodeItemById(db, name, id)
				require.NotNil(t, row)
				switch kind {
				case "users":
					require.Contains(t, row.Users, use.GetId())
				case "occultation":
					require.Contains(t, row.Occulatation, other.GetId())
				case "members":
					require.True(t, row.IsObject)
				case "read-only":
					require.Empty(t, row.Users)
					require.False(t, row.IsObject)
				}
			})
		}
	}
}

func TestSpilledReturnEffectOperands(t *testing.T) {
	for _, reload := range []bool{false, true} {
		for _, kind := range []string{"parameter", "captured", "effect", "constant"} {
			t.Run(fmt.Sprintf("%s/reload=%t", kind, reload), func(t *testing.T) {
				p := newSplitWriteProgram(t)
				fn := p.NewFunction("producer")
				b := fn.GetOrCreateBuilder()
				argument := b.NewParam("arg")
				var operand Value
				switch kind {
				case "parameter":
					operand = argument
				case "captured":
					operand = b.BuildFreeValue("outer")
				case "effect":
					call := b.EmitCall(b.NewCall(b.EmitUndefined("convert"), []Value{argument}))
					operand = b.EmitSideEffect("output", call, argument)
				case "constant":
					operand = b.EmitConstInst(42)
				}
				b.Finish()
				if reload {
					p.Cache.FlushCompileUnit("producer")
					p.Cache.FlushInstructionSaver()
					row := ssadb.GetIrCodeItemById(ssadb.GetDB(), p.GetProgramName(), operand.GetId())
					require.NotNil(t, row)
					inst, err := NewLazyInstructionFromIrCode(row, p)
					require.NoError(t, err)
					operand = inst.(*LazyInstruction)
				}
				caller := p.NewFunction("caller").GetOrCreateBuilder()
				before := caller.EmitConstInst(1)
				slot := caller.CreateVariableForce("output")
				caller.CurrentBlock.ScopeTable.AssignVariable(slot, operand)
				caller.SideEffects = []*FunctionSideEffect{{Name: "output", Variable: slot, Modify: before.GetId(), Kind: NormalSideEffect, parameterMemberInner: &parameterMemberInner{MemberCallKind: NoMemberCall}}}
				caller.SetReturnSideEffects()
				got := caller.SideEffectsReturn[len(caller.SideEffectsReturn)-1][slot]
				require.NotNil(t, got)
				want := operand.GetId()
				if kind == "captured" || kind == "effect" {
					want = before.GetId()
				}
				require.Equal(t, want, got.Modify)
				caller.Finish()
				require.NoError(t, p.Cache.SaveToDatabase())
			})
		}
	}
}

func TestBoundMemberWithSpilledParameter(t *testing.T) {
	for _, key := range []string{"tag", "status"} {
		for _, reload := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/reload=%t", key, reload), func(t *testing.T) {
				p := newSplitWriteProgram(t)
				callee := p.NewFunction("update")
				body := callee.GetOrCreateBuilder()
				param := body.NewParam("arg")
				field := body.EmitConstInst(key)
				body.Finish()
				if reload {
					p.Cache.FlushCompileUnit("update")
					p.Cache.FlushInstructionSaver()
					p.ReleasePersistedOrdinaryValues()
					_, ok := p.Cache.GetInstruction(param.GetId()).(*LazyInstruction)
					require.True(t, ok)
				}
				b := p.NewFunction("apply").GetOrCreateBuilder()
				actual := b.EmitEmptyContainer()
				other := b.EmitEmptyContainer()
				c := b.EmitCall(b.NewCall(callee, []Value{b.EmitConstInst(22)}))
				c.ArgMember = []int64{actual.GetId()}
				effect := &FunctionSideEffect{Name: "nested", VerboseName: "nested." + key, Modify: param.GetId(), Kind: NormalSideEffect,
					parameterMemberInner: &parameterMemberInner{MemberCallKind: MoreParameterMember, MemberCallObjectIndex: 0, MemberCallKey: field.GetId()}}
				handleSideEffectBind(c, &FunctionType{SideEffects: []*FunctionSideEffect{effect}})
				slot, ok := GetLatestMemberByKeyString(actual, key)
				require.True(t, ok)
				write, ok := ToSideEffect(slot)
				require.True(t, ok)
				require.Equal(t, param.GetId(), write.Value)
				require.Empty(t, other.GetMembersByKeyString(key))
				b.Finish()
				require.NoError(t, p.Cache.SaveToDatabase())
			})
		}
	}
}

func TestSpillReadsConcurrentNames(t *testing.T) {
	input := NewUndefined("plain")
	input.SetVerboseName("")
	require.Equal(t, "plain", input.GetVerboseName())
	fn := NewFunctionWithType("declared", nil)
	fn.SetVerboseName("first")
	var wg sync.WaitGroup
	for _, name := range []string{"left", "right-hand alias"} {
		name := name
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 300; i++ {
				fn.SetVerboseName(name)
				input.SetVerboseName(name)
				input.SetExtern(i%2 == 0)
				_ = input.IsExtern()
				if got := input.GetVerboseName(); got != "left" && got != "right-hand alias" {
					t.Errorf("inconsistent name %q", got)
					return
				}
			}
		}()
	}
	wg.Wait()
	require.Equal(t, "first", fn.GetVerboseName())
	input.SetVerboseName("")
	require.Equal(t, "plain", input.GetVerboseName())
}

func TestSpilledValueCopies(t *testing.T) {
	for _, kind := range []string{"literal", "record", "slice", "merge"} {
		t.Run(kind, func(t *testing.T) {
			p := newSplitWriteProgram(t)
			b := p.GetAndCreateFunctionBuilder("", "first")
			var original Value
			switch kind {
			case "literal":
				original = b.EmitConstInst(27)
			case "record":
				original = b.InterfaceAddFieldBuild(1, func(int) Value { return b.EmitConstInstPlaceholder("width") }, func(int) Value { return b.EmitConstInst(2) })
			case "slice":
				original = b.EmitMakeBuildWithType(NewSliceType(CreateNumberType()), nil, nil)
			case "merge":
				original = b.EmitPhi("token", Values{b.EmitUndefined("before"), b.EmitUndefined("after")})
			}
			native := b.CopyValue(original)
			require.Equal(t, kind == "slice", native.GetId() == original.GetId())
			b.Finish()
			p.Cache.FlushCompileUnit("first")
			p.Cache.FlushInstructionSaver()
			row, ok := p.Cache.GetInstruction(original.GetId()).(*LazyInstruction)
			require.True(t, ok)
			use := p.GetAndCreateFunctionBuilder("", "second")
			copied := use.CopyValue(row)
			require.Equal(t, kind == "slice", copied.GetId() == row.GetId())
			require.Equal(t, native.GetOpcode(), copied.GetOpcode())
			if kind == "record" {
				member, ok := GetLatestMemberByKeyString(copied, "width")
				require.True(t, ok)
				require.Equal(t, "2", member.String())
			}
			if kind == "merge" {
				phi, ok := ToPhi(copied)
				require.True(t, ok)
				require.Equal(t, original.(*Phi).Edge, phi.Edge)
			}
			use.Finish()
			require.NoError(t, p.Cache.SaveToDatabase())
		})
	}
}

func TestSpilledMemberConstantSelection(t *testing.T) {
	for _, entry := range []struct {
		name                    string
		flag, replaced, escaped bool
	}{
		{"enabled", true, false, false}, {"disabled", false, false, false}, {"overwritten", false, true, false}, {"escaped", true, false, true},
	} {
		t.Run(entry.name, func(t *testing.T) {
			p := newSplitWriteProgram(t)
			b := p.GetAndCreateFunctionBuilder("", "fields")
			key := b.EmitConstInstPlaceholder("enabled")
			literal := b.EmitConstInst(entry.flag)
			object := b.InterfaceAddFieldBuild(1, func(int) Value { return key }, func(int) Value { return literal })
			if entry.replaced {
				b.AssignVariable(b.CreateMemberCallVariable(object, key), b.EmitConstInst(!entry.flag))
			}
			if entry.escaped {
				b.EmitCall(b.NewCall(b.EmitUndefined("consume"), Values{object}))
			}
			want := !entry.replaced && !entry.escaped
			flag, ok := ConstantBoolean(literal)
			require.Equal(t, want, ok)
			if ok {
				require.Equal(t, entry.flag, flag)
			}
			b.Finish()
			p.Cache.FlushCompileUnit("first")
			p.Cache.FlushInstructionSaver()
			row, ok := p.Cache.GetInstruction(literal.GetId()).(*LazyInstruction)
			require.True(t, ok)
			flag, ok = ConstantBoolean(row)
			require.Equal(t, want, ok)
			if ok {
				require.Equal(t, entry.flag, flag)
			}
			require.NoError(t, p.Cache.SaveToDatabase())
		})
	}
}

func TestScopeReloadSeesLatestInstruction(t *testing.T) {
	for _, kind := range []string{"unchanged", "rename", "type", "extern", "edges"} {
		t.Run(kind, func(t *testing.T) {
			p := newSplitWriteProgram(t)
			b := p.GetAndCreateFunctionBuilder("", "owner")
			first := b.EmitUndefined("unresolved")
			id := first.GetId()
			b.Finish()
			p.Cache.FlushCompileUnit("owner")
			p.Cache.FlushInstructionSaver()
			store := p.Cache.instructions
			row, ok := p.Cache.GetInstruction(id).(*LazyInstruction)
			require.True(t, ok)
			sibling := p.GetAndCreateFunctionBuilder("", "sibling")
			literal := sibling.EmitConstInst(17)
			use := sibling.EmitBinOp(OpAdd, literal, literal)
			check := func(v Instruction) {
				require.NotNil(t, v)
				switch kind {
				case "rename":
					require.Equal(t, "resolved", v.GetName())
					require.Equal(t, "resolved", v.GetShortVerboseName())
				case "type":
					require.Equal(t, StringTypeKind, v.(Value).GetType().GetTypeKind())
				case "extern":
					require.True(t, v.IsExtern())
				case "edges":
					require.Len(t, v.(Value).GetUsers(), 1)
				default:
					require.Equal(t, "unresolved", v.GetName())
				}
			}
			switch kind {
			case "rename":
				row.SetName("resolved")
			case "type":
				row.SetType(CreateStringType())
			case "extern":
				row.SetExtern(true)
			case "edges":
				row.AddUser(use.(User))
			}
			check(row)
			other := store.reloadPersistedInstruction(id)
			check(other)
			if kind != "unchanged" {
				other.SetVerboseName("second reference")
				check(p.Cache.GetInstruction(id))
			}
			sibling.Finish()
			p.Cache.FlushCompileUnit("sibling")
			p.Cache.FlushInstructionSaver()
			require.NoError(t, store.Close(nil))
			loaded, err := store.loadInstruction(id)
			require.NoError(t, err)
			check(loaded)
		})
	}
}

func TestSpilledUserReplacements(t *testing.T) {
	for _, kind := range []string{"unchanged", "call", "assert", "return", "binary"} {
		t.Run(kind, func(t *testing.T) {
			p := newSplitWriteProgram(t)
			b := p.GetAndCreateFunctionBuilder("", "caller")
			old := b.EmitUndefined("unlinked")
			next := b.EmitConstInst(17)
			var user User
			switch kind {
			case "call", "unchanged":
				user = b.EmitCall(b.NewCall(b.EmitUndefined("consumer"), Values{old, old}))
			case "assert":
				user = b.EmitAssert(old, nil, "condition")
			case "return":
				user = b.EmitReturn(Values{old})
			case "binary":
				user = b.EmitBinOp(OpAdd, old, next).(User)
			}
			id := user.GetId()
			b.Finish()
			p.Cache.FlushCompileUnit("caller")
			p.Cache.FlushInstructionSaver()
			inst, ok := p.Cache.GetInstruction(id).(*LazyInstruction)
			require.True(t, ok)
			wanted := old.GetId()
			require.Contains(t, inst.GetValues().GetIds(), wanted)
			if kind != "unchanged" {
				before, ok := b.GetValueById(old.GetId())
				require.True(t, ok)
				ReplaceAllValue(before, next)
				DeleteInst(before)
				wanted = next.GetId()
			}
			require.NoError(t, p.Cache.SaveToDatabase())
			row := ssadb.GetIrCodeItemById(ssadb.GetDB(), p.GetProgramName(), id)
			require.NotNil(t, row)
			loaded, err := NewLazyInstructionFromIrCode(row, p)
			require.NoError(t, err)
			switch x := loaded.Self().(type) {
			case *Call:
				require.Equal(t, []int64{wanted, wanted}, x.Args)
			case *Return:
				require.Equal(t, []int64{wanted}, x.Results)
			case *Assert:
				require.Equal(t, wanted, x.Cond)
			case *BinOp:
				require.Equal(t, wanted, x.X)
			default:
				t.Fatalf("unexpected user %T", x)
			}
		})
	}
}

func TestMemberReplacementPreservesSharedDefinitions(t *testing.T) {
	for _, reload := range []bool{false, true} {
		for _, kind := range []string{"placeholder", "object", "nonmember"} {
			t.Run(fmt.Sprintf("%s/reload=%t", kind, reload), func(t *testing.T) {
				p, b := newTestBuilder(t)
				if reload {
					p = newSplitWriteProgram(t)
					b = p.GetAndCreateFunctionBuilder("", "producer")
				}
				var shared Value
				if kind == "object" {
					shared = emitObject(b, "payload")
				} else {
					shared = b.EmitValueOnlyDeclare("field")
				}
				before := shared.GetName()
				valID := shared.GetId()
				peer := b.EmitCall(b.NewCall(b.EmitUndefined("peer"), Values{shared}))
				b.Finish()
				if reload {
					p.Cache.FlushCompileUnit("producer")
					p.Cache.FlushInstructionSaver()
					var ok bool
					shared, ok = b.GetValueById(valID)
					require.True(t, ok)
				}
				consumer := p.GetAndCreateFunctionBuilder("", "consumer")
				old := emitObject(consumer, "earlier")
				updated := emitObject(consumer, "later")
				key := consumer.EmitConstInst("value")
				if kind != "nonmember" {
					setMemberCallRelationship(old, key, shared)
				}
				ReplaceMemberCall(old, updated)
				current, found := b.GetValueById(valID)
				require.True(t, found)
				require.Equal(t, before, current.GetName())
				field, found := GetLatestMemberByKey(updated, key)
				require.Equal(t, kind != "nonmember", found)
				if found {
					require.Equal(t, valID, field.GetId())
				}
				consumer.Finish()
				if reload {
					require.NoError(t, p.Cache.SaveToDatabase())
					row := ssadb.GetIrCodeItemById(ssadb.GetDB(), p.GetProgramName(), valID)
					require.NotNil(t, row)
					require.Equal(t, before, row.Name)
					call, err := NewLazyInstructionFromIrCode(ssadb.GetIrCodeItemById(ssadb.GetDB(), p.GetProgramName(), peer.GetId()), p)
					require.NoError(t, err)
					peer = call.Self().(*Call)
				}
				require.Equal(t, []int64{valID}, peer.Args)
			})
		}
	}
}

func TestLateFormalMemberPublication(t *testing.T) {
	for _, reload := range []bool{false, true} {
		for _, nested := range []bool{false, true} {
			t.Run(fmt.Sprintf("reload=%t/nested=%t", reload, nested), func(t *testing.T) {
				p := newSplitWriteProgram(t)
				fn := p.NewFunction("read")
				b := fn.GetOrCreateBuilder()
				arg := b.NewParam("record")
				left, right := b.EmitConstInst("left"), b.EmitConstInst("right")
				first := b.NewParameterMember("first", arg, left)
				b.Finish()
				require.Len(t, fn.Type.LiveParameterMembers(), 1)
				var next *ParameterMember
				// Deferred call binding can reveal a field after the signature was built.
				if nested {
					next = b.NewMoreParameterMember("second", first, right)
				} else {
					next = b.NewParameterMember("second", arg, right)
				}
				require.Equal(t, 1, next.FormalParameterIndex)
				if reload {
					p.Cache.FlushCompileUnit("read")
					p.Cache.FlushInstructionSaver()
					p.ReleasePersistedOrdinaryValues()
					require.IsType(t, (*LazyInstruction)(nil), p.Cache.GetInstruction(first.GetId()))
				}
				for range 2 {
					inputs := fn.Type.LiveParameterMembers()
					require.Len(t, inputs, 2)
					require.Equal(t, first.GetId(), inputs[0].GetId())
					require.Equal(t, next.GetId(), inputs[1].GetId())
					require.Equal(t, right.GetId(), inputs[1].MemberCallKey)
					require.NotEqual(t, inputs[0].MemberCallKey, inputs[1].MemberCallKey)
				}
			})
		}
	}
}

func TestBindImportMembers(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		for _, reload := range []bool{false, true} {
			t.Run(fmt.Sprintf("mixed=%t/reload=%t", mixed, reload), func(t *testing.T) {
				p := newSplitWriteProgram(t)
				b := p.NewFunction("bind").GetOrCreateBuilder()
				namespace := b.EmitEmptyContainer()
				preserved := b.EmitConstInst(9)
				BindMemberRelation(namespace, preserved, b.EmitConstInst("Left"))
				count := 1
				if mixed {
					BindMemberRelation(namespace, preserved, b.EmitConstInst(2))
					count++
				}
				p.SetExportValue("Left", b.EmitConstInst(8))
				p.SetExportValue("hidden", b.EmitConstInst(7))
				for i := 0; i < 128; i++ {
					p.SetExportValue(fmt.Sprintf("Name%d", i), b.EmitConstInst(i+100))
				}
				for range 2 {
					b.BindImportMembers(namespace, p, func(name string) bool { return name != "hidden" })
					require.Len(t, GetMemberPairs(namespace), count+128)
				}
				id := namespace.GetId()
				b.Finish()
				var live Value = namespace
				if reload {
					p.Cache.FlushCompileUnit("bind")
					p.Cache.FlushInstructionSaver()
					p.ReleasePersistedOrdinaryValues()
					row := p.Cache.GetInstruction(id)
					require.IsType(t, (*LazyInstruction)(nil), row)
					live = row.(Value)
				}
				require.Len(t, GetMemberPairs(live), count+128)
				old, ok := GetLatestMemberByKeyString(live, "Left")
				require.True(t, ok)
				require.Equal(t, preserved.GetId(), old.GetId())
				_, ok = GetLatestMemberByKeyString(live, "hidden")
				require.False(t, ok)
				for _, name := range []string{"Name0", "Name61", "Name127"} {
					found, ok := GetLatestMemberByKeyString(live, name)
					require.True(t, ok)
					require.Equal(t, p.GetExportValue(name).GetId(), found.GetId())
					owners := GetObjectKeyPairs(found)
					require.Len(t, owners, 1)
					require.Equal(t, id, owners[0].Object.GetId())
					require.Equal(t, name, GetKeyString(owners[0].Key))
				}
			})
		}
	}
}

func TestFoldedLoopCaptureVersions(t *testing.T) {
	for _, depth := range []int{1, 2, 4} {
		for _, reload := range []bool{false, true} {
			t.Run(fmt.Sprintf("depth=%d/reload=%t", depth, reload), func(t *testing.T) {
				p := newSplitWriteProgram(t)
				fn := p.NewFunction("capture")
				b := fn.GetOrCreateBuilder()
				start, other := b.EmitConstInst(21), b.EmitConstInst(87)
				var header Value = start
				type loop struct {
					phi    *Phi
					origin Value
				}
				var loops []loop
				var captured []*Variable
				for range depth {
					phi := NewPhi(b.CurrentBlock, "state")
					b.CurrentBlock.Phis = append(b.CurrentBlock.Phis, phi.GetId())
					loops = append(loops, loop{phi, header})
					for range 3 {
						v := b.CreateVariable("state")
						b.AssignVariable(v, phi)
						captured = append(captured, v)
					}
					header = phi
				}
				// A different lexical binding of the same name is not a use of
				// the placeholder. Deleting a phi cannot change that binding.
				shadow := b.CreateLocalVariable("state")
				b.AssignVariable(shadow, other)
				for i := len(loops) - 1; i >= 0; i-- {
					l := loops[i]
					SpinHandle("state", l.phi, l.origin, l.phi)
					require.Nil(t, p.Cache.GetInstruction(l.phi.GetId()))
				}
				require.Equal(t, other.GetId(), shadow.GetValue().GetId())
				target := b.EmitUndefined("callback")
				call := b.NewCall(target, nil)
				call.Binding = make(map[string]int64)
				for i, v := range captured {
					require.Equal(t, start.GetId(), v.GetValue().GetId())
					call.Binding[fmt.Sprintf("input%d", i)] = v.GetValue().GetId()
				}
				b.EmitCall(call)
				b.Finish()
				id := call.GetId()
				if reload {
					p.Cache.FlushCompileUnit("capture")
					p.Cache.FlushInstructionSaver()
					p.ReleasePersistedOrdinaryValues()
					row := p.Cache.GetInstruction(id)
					require.IsType(t, (*LazyInstruction)(nil), row)
					var ok bool
					call, ok = ToCall(row)
					require.True(t, ok)
				}
				require.Len(t, call.Binding, 3*depth)
				for _, id := range call.Binding {
					value, ok := call.GetValueById(id)
					require.True(t, ok)
					require.Equal(t, start.GetId(), value.GetId())
				}
			})
		}
	}
}

func TestFinalReplacementsPreserveMemoryFacts(t *testing.T) {
	for _, mode := range []ProgramCacheKind{ProgramCacheMemory, ProgramCacheDBWrite} {
		t.Run(fmt.Sprint(mode), func(t *testing.T) {
			var p *Program
			if mode == ProgramCacheDBWrite {
				p = newResidentDeltaProgram(t)
			} else {
				p = newProgramWithTTL(uuid.NewString(), 0, mode, filesys.NewVirtualFs())
			}
			b := p.GetAndCreateFunctionBuilder("", string(MainFunctionName))
			a, c, d, base := b.EmitUndefined("early"), b.EmitUndefined("middle"), b.EmitUndefined("live"), b.EmitUndefined("base")
			facts := p.MemFacts()
			facts.RecordObject(ssadb.IrMemObject{ObjectID: base.GetId(), SizeValueID: c.GetId()})
			facts.RecordObject(ssadb.IrMemObject{ObjectID: a.GetId(), SizeValueID: base.GetId(), Flags: int64(ssadb.MemObjFlagPointerLike)})
			facts.RecordObject(ssadb.IrMemObject{ObjectID: d.GetId(), ConstSize: 32, Flags: int64(ssadb.MemObjFlagEscapedArg)})
			facts.RecordAliasEdge(ssadb.IrAliasEdge{SrcID: a.GetId(), DstID: base.GetId(), EdgeKind: 1, ByteWidth: 16, Flags: int64(ssadb.AliasEdgeFlagOffsetKnown)})
			facts.RecordAliasEdge(ssadb.IrAliasEdge{SrcID: d.GetId(), DstID: base.GetId(), EdgeKind: 1, FieldKey: "field"})
			facts.RecordAliasEdge(ssadb.IrAliasEdge{SrcID: a.GetId(), DstID: d.GetId(), EdgeKind: 1})
			for _, v := range []Value{a, c, d} {
				facts.RecordOp(ssadb.IrMemOp{SiteID: v.GetId(), OpKind: 7, TargetID: a.GetId(), AuxValueID: c.GetId(), ConstOffset: v.GetId()})
			}
			require.Len(t, facts.AliasEdgesBySrc(a.GetId()), 2)
			require.Len(t, facts.OpsByTarget(a.GetId()), 3)
			require.NoError(t, facts.Flush())
			retireFoldedValue(a, c)
			retireFoldedValue(c, d)
			b.Finish()
			store := p.Cache.instructions
			targets, err := store.finalReplacements()
			require.NoError(t, err)
			require.Equal(t, d.GetId(), targets[a.GetId()])
			require.Equal(t, d.GetId(), targets[c.GetId()])
			require.NoError(t, p.Cache.SaveToDatabase())
			require.Empty(t, facts.AliasEdgesBySrc(a.GetId()))
			edges := facts.AliasEdgesBySrc(d.GetId())
			require.Len(t, edges, 1)
			require.EqualValues(t, 16, edges[0].ByteWidth)
			require.EqualValues(t, ssadb.AliasEdgeFlagOffsetKnown, edges[0].Flags)
			require.Equal(t, "field", edges[0].FieldKey)
			require.Empty(t, facts.AliasEdgesByDst(d.GetId()))
			require.Empty(t, facts.OpsByTarget(a.GetId()))
			require.Len(t, facts.OpsByTarget(d.GetId()), 3)
			ops := facts.OpsBySite(d.GetId())
			require.Len(t, ops, 3)
			for i, op := range ops {
				require.Equal(t, []int64{d.GetId(), a.GetId(), c.GetId()}[i], op.ConstOffset)
				require.EqualValues(t, i, op.ArgOrdinal)
				require.Equal(t, d.GetId(), op.AuxValueID)
			}
			object, ok := facts.GetObject(base.GetId())
			require.True(t, ok)
			require.Equal(t, d.GetId(), object.SizeValueID)
			merged, ok := facts.GetObject(d.GetId())
			require.True(t, ok)
			require.EqualValues(t, 32, merged.ConstSize)
			require.EqualValues(t, ssadb.MemObjFlagPointerLike|ssadb.MemObjFlagEscapedArg, merged.Flags)
			require.Equal(t, base.GetId(), merged.SizeValueID)
			if mode == ProgramCacheDBWrite {
				before := store.PersistedCount()
				var count int
				require.NoError(t, p.Cache.DB().Model(&ssadb.IrCode{}).Where("program_name=?", p.GetProgramName()).Count(&count).Error)
				require.EqualValues(t, before, count)
				require.NoError(t, store.removePublishedRows())
				require.Equal(t, before, store.PersistedCount())
			}
		})
	}
}

func TestFinalReplacementsRejectCycle(t *testing.T) {
	var s instructionStore
	s.removedIDs.remember(1, 2)
	s.removedIDs.remember(2, 3)
	s.removedIDs.remember(3, 2)
	_, err := s.finalReplacements()
	require.ErrorContains(t, err, "cyclic SSA replacement")
}

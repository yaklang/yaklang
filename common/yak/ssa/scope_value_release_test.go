package ssa

import (
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func newSplitWriteProgram(t *testing.T) *Program {
	t.Helper()
	programName := uuid.NewString()
	t.Cleanup(func() {
		ssadb.DeleteProgram(ssadb.GetDB(), programName)
	})
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName(programName))
	require.NoError(t, err)
	cfg.SetCompileUnitSplit(true)
	return NewProgram(cfg, ProgramCacheDBWrite, Application, filesys.NewVirtualFs(), "", 0)
}

func assignLocal(t *testing.T, name string) (*Function, *Variable, Value) {
	t.Helper()
	prog := newSplitWriteProgram(t)
	fn := prog.NewFunction(name)
	builder := fn.GetOrCreateBuilder()
	value := builder.EmitConstInst(1)
	variable := builder.CreateVariable("local")
	builder.AssignVariable(variable, value)
	return fn, variable, value
}

func persistFinished(t *testing.T, fn *Function) {
	t.Helper()
	fn.Finish()
	fn.GetProgram().Cache.FlushCompileUnit("unit")
	fn.GetProgram().Cache.FlushInstructionSaver()
}

func TestReleasePersistedOrdinaryValueReloadsByID(t *testing.T) {
	fn, variable, value := assignLocal(t, "helper")
	persistFinished(t, fn)
	originalID := value.GetId()

	released := fn.GetProgram().ReleasePersistedOrdinaryValues()

	require.Greater(t, released, 0)
	require.Nil(t, variable.Value, "the scope must drop the strong value after a successful save barrier")
	reloaded := variable.GetValue()
	require.NotNil(t, reloaded)
	require.Equal(t, originalID, reloaded.GetId())
	require.False(t, reloaded == value, "reload must not resurrect the detached object")

	var wg sync.WaitGroup
	ids := make([]int64, 8)
	wg.Add(len(ids))
	for i := range ids {
		go func(i int) {
			defer wg.Done()
			got := variable.GetValue()
			if got != nil {
				ids[i] = got.GetId()
			}
		}(i)
	}
	wg.Wait()
	for _, id := range ids {
		require.Equal(t, originalID, id)
	}
}

func TestReleasePersistedOrdinaryValueVersions(t *testing.T) {
	prog := newSplitWriteProgram(t)
	fn := prog.NewFunction("helper")
	builder := fn.GetOrCreateBuilder()
	var variables []*Variable
	var ids []int64
	for i := 0; i < 3; i++ {
		value := builder.EmitConstInst(i)
		variable := builder.CreateVariableForce("local")
		builder.AssignVariable(variable, value)
		if i > 0 {
			require.NotSame(t, variables[i-1], variable, "fixture must create distinct lexical versions")
		}
		variables = append(variables, variable)
		ids = append(ids, value.GetId())
	}
	require.Len(t, builder.CurrentBlock.ScopeTable.GetAllVariablesByName("local", true), len(variables))
	persistFinished(t, fn)
	require.Equal(t, len(variables), prog.ReleasePersistedOrdinaryValues(), "release must visit every retained version, not only the newest")
	for _, variable := range variables {
		require.Nil(t, variable.Value, "older versions must not retain concrete IR through linkValues")
	}
	for i, variable := range variables {
		reloaded := variable.GetValue()
		require.NotNil(t, reloaded)
		require.Equal(t, ids[i], reloaded.GetId(), "historical variable lookup must keep its own saved instruction")
	}
	require.Nil(t, builder.CurrentBlock.ScopeTable, "a finished body with no closure capture must drop its scope table")
}

func TestReleaseTrimsSettledOrdinaryVersionChain(t *testing.T) {
	prog := newSplitWriteProgram(t)
	fn := prog.NewFunction("helper")
	builder := fn.GetOrCreateBuilder()
	var variables []*Variable
	var ids []int64
	for i := 0; i < 3; i++ {
		value := builder.EmitConstInst(i)
		variable := builder.CreateVariableForce("local")
		builder.AssignVariable(variable, value)
		variables = append(variables, variable)
		ids = append(ids, value.GetId())
	}
	capturedValue := builder.EmitConstInst("captured")
	captured := builder.CreateVariableForce("captured")
	builder.AssignVariable(captured, capturedValue)
	noteCapturedByClosure(capturedValue, "captured")
	persistFinished(t, fn)

	require.Equal(t, len(variables), prog.ReleasePersistedOrdinaryValues())
	remaining := builder.CurrentBlock.ScopeTable.GetAllVariablesByName("local", true)
	// The whole settled chain leaves the scope: every version was detached and
	// is reloadable by id. Keeping the lexical head would pin one versioned
	// entry per name of every finished capturing function until compile end.
	require.Empty(t, remaining, "persisted ordinary history must leave the scope chain")
	for i, variable := range variables {
		reloaded := variable.GetValue()
		require.NotNil(t, reloaded)
		require.Equal(t, ids[i], reloaded.GetId(), "a caller holding an older version still reloads that saved instruction")
	}
	capturedVersions := builder.CurrentBlock.ScopeTable.GetAllVariablesByName("captured", true)
	require.Len(t, capturedVersions, 1)
	require.Same(t, captured, capturedVersions[0], "a captured version stays in the scope chain")
	require.Same(t, capturedValue, captured.GetValue())
}

func TestReleaseKeepsCapturedHistoricalVersion(t *testing.T) {
	prog := newSplitWriteProgram(t)
	fn := prog.NewFunction("Helper")
	builder := fn.GetOrCreateBuilder()
	capturedValue := builder.EmitConstInst("captured")
	captured := builder.CreateVariable("local")
	builder.AssignVariable(captured, capturedValue)
	ordinaryValue := builder.EmitConstInst("ordinary")
	ordinary := builder.CreateVariableForce("local")
	builder.AssignVariable(ordinary, ordinaryValue)
	require.NotSame(t, captured, ordinary)
	noteCapturedByClosure(capturedValue, "local")
	persistFinished(t, fn)

	require.Equal(t, 1, prog.ReleasePersistedOrdinaryValues())
	require.Same(t, capturedValue, captured.GetValue(), "a historical closure binding keeps its concrete value")
	require.Nil(t, ordinary.Value, "an unrelated ordinary version can still be detached")
	require.Equal(t, ordinaryValue.GetId(), ordinary.GetValue().GetId())
}

func TestReleaseSavedLocalsFromResidentFastPath(t *testing.T) {
	prog := newResidentDeltaProgram(t)
	defer closeUnsavedFlushFixture(t, prog)()
	builder := prog.GetAndCreateFunctionBuilder("", "Helper")
	value := builder.EmitConstInst("local")
	variable := builder.CreateVariable("local")
	builder.AssignVariable(variable, value)
	builder.Finish()
	require.NotNil(t, prog.Cache.instructions.residentCache)
	require.NoError(t, prog.Cache.instructions.residentCache.Flush(false))
	require.True(t, prog.Cache.hasResidentInstruction(value.GetId()))

	require.Greater(t, prog.ReleasePersistedOrdinaryValues(), 0)
	require.Nil(t, variable.Value)
	require.False(t, prog.Cache.hasResidentInstruction(value.GetId()), "detaching the scope must also drop clean fast-path residency")
	require.Equal(t, value.GetId(), variable.GetValue().GetId())
	require.False(t, variable.GetValue() == value)
}

func TestReleaseDropsOffsetPointerAndReloadsByID(t *testing.T) {
	fn, variable, value := assignLocal(t, "helper")
	prog := fn.GetProgram()
	editor := memedit.NewMemEditor("local")
	prog.SetOffsetVariable(variable, editor.GetFullRange())
	persistFinished(t, fn)
	end := editor.GetFullRange().GetEndOffset()
	prog.offsetMu.RLock()
	item := prog.OffsetMap[end]
	prog.offsetMu.RUnlock()
	require.NotNil(t, item)

	released := prog.ReleasePersistedOrdinaryValues()
	require.Greater(t, released, 0)
	require.Nil(t, item.value, "the offset table must not keep the saved value object")
	reloaded := item.GetValue()
	require.NotNil(t, reloaded)
	require.Equal(t, value.GetId(), reloaded.GetId())
	require.False(t, reloaded == value)
}

func TestReleaseKeepsExportedAndCapturedValues(t *testing.T) {
	exportedFn, exportedVar, exportedValue := assignLocal(t, "Helper")
	param := exportedFn.builder.NewParam("arg")
	persistFinished(t, exportedFn)
	originalID := exportedValue.GetId()

	released := exportedFn.GetProgram().ReleasePersistedOrdinaryValues()
	require.Greater(t, released, 0, "a finished exported function must drop its saved ordinary locals")
	require.Nil(t, exportedVar.Value)
	reloaded := exportedVar.GetValue()
	require.NotNil(t, reloaded)
	require.Equal(t, originalID, reloaded.GetId())
	require.False(t, reloaded == exportedValue, "reload must not keep the detached local")
	require.Nil(t, exportedFn.builder, "a finished exported body must not keep its builder")
	if variable := param.GetLastVariable(); variable != nil {
		require.Nil(t, variable.GetScope(), "a kept parameter must not pin the finished body scope")
	}
	require.NotZero(t, exportedFn.EnterBlock)
	require.False(t, exportedFn.GetProgram().Cache.hasResidentInstruction(exportedFn.EnterBlock), "a finished exported body block must leave the resident cache")
	require.True(t, exportedFn.GetProgram().Cache.hasResidentInstruction(exportedFn.GetId()), "the function object stays resident for cross-unit calls")
	require.False(t, exportedFn.GetProgram().Cache.hasResidentInstruction(param.GetId()), "a finished exported parameter is reloaded by id")
	gotParam, ok := exportedFn.GetValueById(param.GetId())
	require.True(t, ok)
	require.Equal(t, param.GetId(), gotParam.GetId())

	capturedFn, capturedVar, capturedValue := assignLocal(t, "helper")
	noteCapturedByClosure(capturedValue, "local")
	persistFinished(t, capturedFn)
	require.Equal(t, 0, capturedFn.GetProgram().ReleasePersistedOrdinaryValues())
	require.True(t, capturedVar.GetValue() == capturedValue)

	draftFn, draftVar, draftValue := assignLocal(t, "helper")
	draftFn.GetProgram().Cache.FlushCompileUnit("unit")
	draftFn.GetProgram().Cache.FlushInstructionSaver()
	require.Equal(t, 0, draftFn.GetProgram().ReleasePersistedOrdinaryValues())
	require.True(t, draftVar.GetValue() == draftValue)
}

// A captured bit lives on the value. Loading that same value into another
// finished function must not keep the second function's scope.
func TestReleaseDropsScopeThatOnlyMentionsCapturedValue(t *testing.T) {
	prog := newSplitWriteProgram(t)
	owner := prog.NewFunction("owner")
	ownerB := owner.GetOrCreateBuilder()
	shared := ownerB.EmitConstInst("shared")
	ownerVar := ownerB.CreateVariable("shared")
	ownerB.AssignVariable(ownerVar, shared)
	noteCapturedByClosure(shared, "shared")

	other := prog.NewFunction("other")
	otherB := other.GetOrCreateBuilder()
	otherVar := otherB.CreateVariable("shared")
	otherB.AssignVariable(otherVar, shared)
	local := otherB.EmitConstInst("local")
	localVar := otherB.CreateVariable("local")
	otherB.AssignVariable(localVar, local)

	persistFinished(t, owner)
	persistFinished(t, other)
	require.Greater(t, prog.ReleasePersistedOrdinaryValues(), 0)
	require.True(t, ownerVar.GetValue() == shared, "the function that captured the value keeps it")
	require.Nil(t, otherB.CurrentBlock.ScopeTable, "loading a value captured elsewhere must not pin this scope")
}

func TestConstStringIsLazy(t *testing.T) {
	c := newConstCreate("hello")
	require.Empty(t, c.str)
	require.Equal(t, "hello", c.String())
	require.Equal(t, "nil", (&Const{}).String())
}

func TestReleaseDropsUncapturedNamesFromCapturingFunction(t *testing.T) {
	prog := newSplitWriteProgram(t)
	fn := prog.NewFunction("owner")
	b := fn.GetOrCreateBuilder()
	shared := b.EmitConstInst("shared")
	sharedVar := b.CreateVariable("shared")
	b.AssignVariable(sharedVar, shared)
	noteCapturedByClosure(shared, "shared")
	b.capturedNames.Set("shared", struct{}{})
	local := b.EmitConstInst("local")
	localVar := b.CreateVariable("local")
	b.AssignVariable(localVar, local)
	scope := b.CurrentBlock.ScopeTable
	persistFinished(t, fn)

	require.Greater(t, prog.ReleasePersistedOrdinaryValues(), 0)
	require.NotNil(t, b.CurrentBlock.ScopeTable, "a real capture keeps the scope")
	require.NotNil(t, scope.ReadVariable("shared"))
	require.Nil(t, scope.ReadVariable("local"), "uncaptured locals must leave the capturing scope")
}

// Package entry functions stay unfinished so a later batch can still emit.
// Their saved ordinary values must still leave the scope.
func TestReleaseDropsPersistedPackageEntryValues(t *testing.T) {
	prog := newSplitWriteProgram(t)
	fn := prog.NewFunction(string(MainFunctionName))
	builder := fn.GetOrCreateBuilder()
	value := builder.EmitConstInst(1)
	variable := builder.CreateVariable("pkgConst")
	builder.AssignVariable(variable, value)
	prog.Cache.FlushCompileUnit("unit")
	prog.Cache.FlushInstructionSaver()

	released := prog.ReleasePersistedOrdinaryValues()
	require.Greater(t, released, 0)
	require.NotNil(t, fn.builder, "an unfinished package function keeps its builder")
	require.Nil(t, variable.Value)
	reloaded := variable.GetValue()
	require.NotNil(t, reloaded)
	require.Equal(t, value.GetId(), reloaded.GetId())
	require.False(t, reloaded == value)
}

// Late import/member fixups call ReplaceAllValue on a placeholder retained
// outside the scope. Releasing the persisted value must keep the lexical
// binding attached to the placeholder, so the later replacement is visible
// through the variable instead of being dropped.
func TestReleasedBindingFollowsLateReplacement(t *testing.T) {
	for _, release := range []bool{false, true} {
		t.Run(map[bool]string{false: "keep", true: "release"}[release], func(t *testing.T) {
			prog := newResidentDeltaProgram(t)
			defer closeUnsavedFlushFixture(t, prog)()
			first := prog.GetAndCreateFunctionBuilder("", "First")
			placeholder := first.EmitUndefined("late_export")
			variable := first.CreateVariable("binding")
			first.AssignVariable(variable, placeholder)
			first.Finish()
			require.NoError(t, prog.Cache.instructions.residentCache.Flush(false))
			if release {
				require.Greater(t, prog.ReleasePersistedOrdinaryValues(), 0)
				require.Nil(t, variable.Value)
			}
			later := prog.GetAndCreateFunctionBuilder("", "Later")
			actual := later.EmitConstInst(42)
			ReplaceAllValue(placeholder, actual)
			got := variable.GetValue()
			require.NotNil(t, got)
			require.Equal(t, actual.GetId(), got.GetId(), "late replacement must also update the retained lexical binding")
		})
	}
}

func TestPendingClosureKeepsEnclosingScopes(t *testing.T) {
	for _, nested := range []bool{false, true} {
		prog := newSplitWriteProgram(t)
		parent := prog.NewFunction("host")
		outer := parent.GetOrCreateBuilder()
		outer.SupportClosure = true
		outer.AssignVariable(outer.CreateVariable("late"), outer.EmitConstInst(41))
		// A capture already known about must not justify pruning "late".
		known := outer.EmitConstInst(5)
		outer.AssignVariable(outer.CreateVariable("early"), known)
		noteCapturedByClosure(known, "early")
		outer.capturedNames.Set("early", struct{}{})
		b := outer
		if nested {
			b = outer.PushFunction(outer.NewFunc("middle"))
		}
		child := b.NewFunc("inner")
		var actual Value
		child.AddLazyBuilder(func() {
			c := b.PushFunction(child)
			actual, _ = c.getParentFunctionVariable("late")
			c.Finish()
		})
		if nested {
			b.Finish()
		}
		sibling := prog.NewFunction("unused")
		sibling.GetOrCreateBuilder().EmitConstInst(7)
		sibling.Finish()
		parent.Finish()
		prog.DetachFinishedFunctionBodyScopes()
		require.True(t, sibling.bodyScopesDetached)
		require.False(t, parent.bodyScopesDetached)
		prog.Cache.FlushCompileUnit("test")
		prog.Cache.FlushInstructionSaver()
		prog.ReleasePersistedOrdinaryValues()
		child.Build()
		require.NotNil(t, actual)
		require.Equal(t, "41", actual.String())
		// Once the body ran it made no capture edge for late. The next
		// barrier may prune it again; the early binding must still exist.
		prog.DetachFinishedFunctionBodyScopes()
		require.Nil(t, ReadVariableFromScope(outer.CurrentBlock.ScopeTable, "late"))
		require.NotNil(t, ReadVariableFromScope(outer.CurrentBlock.ScopeTable, "early"))
	}
}

func TestCallFieldAfterScopeRelease(t *testing.T) {
	for _, site := range []ParameterMemberCallKind{ParameterMemberCall, CallMemberCall} {
		for _, bind := range []bool{false, true} {
			prog := newSplitWriteProgram(t)
			fn := prog.NewFunction("produce")
			b := fn.GetOrCreateBuilder()
			b.NewParam("record")
			key := b.EmitConstInst("item")
			value := b.EmitConstInst(42)
			b.Finish()
			prog.DetachFinishedFunctionBodyScopes()
			require.Nil(t, value.GetBlock().ScopeTable)
			f := prog.NewFunction("consume").GetOrCreateBuilder()
			record := f.EmitEmptyContainer()
			other := f.EmitEmptyContainer()
			call := f.EmitCall(f.NewCall(fn, []Value{record}))
			require.NotNil(t, call)
			effect := &FunctionSideEffect{
				Name: "field", VerboseName: "record.item", Modify: value.GetId(), Kind: NormalSideEffect,
				parameterMemberInner: &parameterMemberInner{MemberCallKind: site, MemberCallObjectIndex: 0, MemberCallKey: key.GetId(), ObjectName: "record"},
			}
			typ := &FunctionType{SideEffects: []*FunctionSideEffect{effect}}
			if bind {
				handleSideEffectBind(call, typ)
			} else {
				handleSideEffect(call, typ, false)
			}
			var target Value = record
			if site == CallMemberCall {
				target = call
			}
			slot, ok := GetLatestMemberByKeyString(target, "item")
			require.True(t, ok)
			se, ok := ToSideEffect(slot)
			require.True(t, ok)
			require.Equal(t, value.GetId(), se.Value)
			require.Equal(t, "field", effect.Name)
			require.Empty(t, other.GetMembersByKeyString("item"))
			require.Empty(t, target.GetMembersByKeyString("sibling"))
		}
	}
}

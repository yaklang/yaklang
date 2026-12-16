package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestCallbackParameterThroughSpilledUsers(t *testing.T) {
	for _, kind := range []string{"phi", "side-effect", "unused"} {
		t.Run(kind, func(t *testing.T) {
			prog := newSplitWriteProgram(t)
			defer closeUnsavedFlushFixture(t, prog)()
			fn := prog.NewFunction("invoke")
			b := fn.GetOrCreateBuilder()
			cb := b.NewParam("cb")
			var alias Value
			switch kind {
			case "side-effect":
				call := b.EmitCall(b.NewCall(b.EmitUndefined("produce"), nil))
				alias = b.EmitSideEffect("alias", call, cb)
			default:
				// A fallback callback can replace the incoming argument.
				alias = b.EmitPhi("alias", Values{cb, b.EmitUndefined("fallback")})
			}
			want := paramCallMaybe
			if kind == "unused" {
				want = paramCallNever
			} else {
				b.EmitCall(b.NewCall(alias, nil))
			}
			b.EmitReturn(nil)
			b.Finish()
			require.Equal(t, want, analyzeParameterCallStatus(fn, 0))

			prog.Cache.FlushCompileUnit("invoke")
			prog.Cache.FlushInstructionSaver()
			prog.ReleasePersistedOrdinaryValues()
			loaded, ok := prog.GetInstructionById(alias.GetId())
			require.True(t, ok)
			require.True(t, loaded.IsLazy())
			require.Equal(t, want, analyzeParameterCallStatus(fn, 0))
		})
	}
}

// TestSSA04_HandleSideEffectUnresolvedModifyID verifies the stale-ok fix in
// handleSideEffect: when se.Modify cannot be resolved to a value, it must NOT
// silently substitute se.GetActualParam(c) (the target object) as the written
// value and must NOT silently drop the effect; it emits a conservative unknown
// write (MayWrite=true) preserving the prior value alongside Undefined.
func TestSSA04_HandleSideEffectUnresolvedModifyID(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("ssa04_unresolved_mod"))
	require.NoError(t, err)
	prog := NewProgram(cfg, ProgramCacheMemory, Application, nil, "", 0)
	callerFn := prog.NewFunction("caller")
	cb := callerFn.GetOrCreateBuilder()

	prior := cb.EmitConstInst(1234)
	argVar := cb.CreateVariableForce("target")
	cb.AssignVariable(argVar, prior)

	calleeVal := cb.EmitUndefined("mutator")
	call := cb.EmitCall(cb.NewCall(calleeVal, Values{prior}))
	require.NotNil(t, call)

	badModifyID := int64(99999999)
	funcTyp := NewFunctionType("mutator", nil, nil, false)
	funcTyp.SideEffects = []*FunctionSideEffect{
		{
			Name:        "target",
			VerboseName: "target",
			Modify:      badModifyID,
			Kind:        NormalSideEffect,
			parameterMemberInner: &parameterMemberInner{
				MemberCallKind:        ParameterCall,
				MemberCallObjectIndex: 0,
			},
		},
	}

	handleSideEffect(call, funcTyp, false)

	after := cb.ReadValue("target")
	require.NotNil(t, after)
	phi, ok := ToPhi(after)
	require.True(t, ok, "unresolved Modify must emit a weak update Phi preserving prior value, got %T (%v)", after, after)
	require.Len(t, phi.Edge, 2)

	var sawPrior, sawUnknownSE bool
	for _, eid := range phi.Edge {
		ev, ok := callerFn.GetValueById(eid)
		require.True(t, ok)
		if SameValue(ev, prior) {
			sawPrior = true
		}
		if se, isSE := ToSideEffect(ev); isSE && se != nil {
			inner, ok := callerFn.GetValueById(se.Value)
			require.True(t, ok)
			// Must be an Undefined unknown write, NOT the target object `prior`!
			_, isUndef := ToUndefined(inner)
			require.True(t, isUndef, "side effect payload must be Undefined unknown write, not substituted target object %v", inner)
			sawUnknownSE = true
		}
	}
	require.True(t, sawPrior, "weak unknown write must preserve prior value")
	require.True(t, sawUnknownSE, "weak unknown write must include conservative unknown SideEffect")
	cb.Finish()
}

// TestSSA04_ParameterCallStatus verifies the 3-state callback analysis:
// never, maybe (conditional/loop/empty normal exit/cycle), must (direct & transitive).
func TestSSA04_ParameterCallStatus(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("ssa04_param_status"))
	require.NoError(t, err)
	prog := NewProgram(cfg, ProgramCacheMemory, Application, nil, "", 0)

	// ignore(cb) { return 0 } -> paramCallNever & IsParameterNeverCalledOrEscaped == true
	ignoreFn := prog.NewFunction("ignore")
	ib := ignoreFn.GetOrCreateBuilder()
	_ = ib.NewParam("cb")
	ib.EmitReturn(Values{ib.EmitConstInst(0)})
	ib.Finish()
	require.Equal(t, paramCallNever, analyzeParameterCallStatus(ignoreFn, 0))
	require.True(t, IsParameterNeverCalledOrEscaped(ignoreFn, 0))

	// invoke(cb) { cb(); return 1 } -> paramCallMust
	invokeFn := prog.NewFunction("invoke")
	invb := invokeFn.GetOrCreateBuilder()
	cbParam := invb.NewParam("cb")
	invb.EmitCall(invb.NewCall(cbParam, nil))
	invb.EmitReturn(Values{invb.EmitConstInst(1)})
	invb.Finish()
	require.Equal(t, paramCallMust, analyzeParameterCallStatus(invokeFn, 0))
	require.False(t, IsParameterNeverCalledOrEscaped(invokeFn, 0))

	// relay(cb) { invoke(cb); return 1 } -> paramCallMust (transitive)
	relayFn := prog.NewFunction("relay")
	rb := relayFn.GetOrCreateBuilder()
	rcb := rb.NewParam("cb")
	rb.EmitCall(rb.NewCall(invokeFn, Values{rcb}))
	rb.EmitReturn(Values{rb.EmitConstInst(1)})
	rb.Finish()
	require.Equal(t, paramCallMust, analyzeParameterCallStatus(relayFn, 0))

	// maybe(cb, flag) { if flag { cb() }; return 1 } -> paramCallMaybe
	maybeFn := prog.NewFunction("maybe")
	mb := maybeFn.GetOrCreateBuilder()
	mcb := mb.NewParam("cb")
	mflag := mb.NewParam("flag")
	ifb := mb.CreateIfBuilder()
	ifb.AppendItem(func() Value { return mflag }, func() {
		mb.EmitCall(mb.NewCall(mcb, nil))
	})
	ifb.Build()
	mb.EmitReturn(Values{mb.EmitConstInst(1)})
	mb.Finish()
	require.Equal(t, paramCallMaybe, analyzeParameterCallStatus(maybeFn, 0))
	require.False(t, IsParameterNeverCalledOrEscaped(maybeFn, 0))

	// noReturn(cb) { panic("abort") } -> zero normal exits must NEVER prove paramCallMust
	noRetFn := prog.NewFunction("noReturn")
	nrb := noRetFn.GetOrCreateBuilder()
	_ = nrb.NewParam("cb")
	nrb.EmitTerminatingPanic(nrb.EmitConstInst("abort"))
	nrb.Finish()
	require.Equal(t, paramCallNever, analyzeParameterCallStatus(noRetFn, 0))

	// panicAfterCall(cb) { cb(); panic("abort") } -> zero normal exits degrades to paramCallMaybe, not Must
	panicAfterFn := prog.NewFunction("panicAfter")
	pab := panicAfterFn.GetOrCreateBuilder()
	pcb := pab.NewParam("cb")
	pab.EmitCall(pab.NewCall(pcb, nil))
	pab.EmitTerminatingPanic(pab.EmitConstInst("abort"))
	pab.Finish()
	require.Equal(t, paramCallMaybe, analyzeParameterCallStatus(panicAfterFn, 0))
}

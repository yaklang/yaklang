package go2ssa

import (
	"fmt"
	"go/token"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// T.M and (*T).M can parse as selectors on a constructor or on
// its captured declaration container. Prove the declaration identity
// before interpreting the selector. A local may shadow the type name.
func (b *astbuilder) capturedType(v ssa.Value) *ssa.Blueprint {
	if capture, ok := ssa.ToFreeValue(v); ok && b.GetProgram().Blueprint != nil {
		bp, ok := b.GetProgram().Blueprint.Get(capture.GetName())
		if !ok || bp == nil || utils.IsNil(bp.Container()) {
			return nil
		}
		for {
			def := capture.GetDefault()
			if utils.IsNil(def) || def.GetId() >= capture.GetId() {
				return nil
			}
			if ssa.SameValue(def, bp.Container()) {
				return bp
			}
			capture, ok = ssa.ToFreeValue(def)
			if !ok {
				return nil
			}
		}
	}
	return nil
}

func (b *astbuilder) methodExpression(v ssa.Value, name string) *ssa.Function {
	if bp := b.capturedType(v); bp != nil {
		v = bp.GetMagicMethod(ssa.Constructor, b.FunctionBuilder)
	}
	fn, ok := ssa.ToFunction(v)
	if !ok || fn == nil || fn.GetName() == "" || fn.GetName() != fn.GetMethodName() {
		return nil
	}
	t, ok := b.GetProgram().GetExportType(fn.GetName())
	if !ok || t == nil || t.GetMethod()[name] == nil || b.GetProgram().Blueprint == nil {
		return nil
	}
	bp, ok := b.GetProgram().Blueprint.Get(fn.GetName())
	if !ok || bp == nil {
		return nil
	}
	ctor := bp.GetMagicMethod(ssa.Constructor, b.FunctionBuilder)
	if utils.IsNil(ctor) || ctor.GetId() != fn.GetId() {
		return nil
	}
	return ssa.GetMethod(t, name)
}

// A method expression takes the receiver explicitly. For a bound method
// stored in a field, use its original receiver, not the container field.
func (b *astbuilder) emitGoCall(target ssa.Value, args []ssa.Value) *ssa.Call {
	if !utils.IsNil(target) {
		b.preparePackageCall(target, args)
		if fn, ok := ssa.ToFunction(target); ok && !fn.IsMethod() && !fn.IsExtern() && !fn.IsFinished() && fn.GetProgram() == b.GetProgram() {
			for _, arg := range args {
				if view, ok := ssa.ToMake(arg); ok && (view.GetParent() > 0 || b.channels[view.GetId()] != nil) {
					b.prepareReceiverFields(fn, arg)
					break
				}
			}
		}
		if fn, ok := ssa.ToFunction(target); ok && len(args) > 0 && fn.GetProgram() == b.GetProgram() && fn.IsFinished() && !fn.IsMethod() && !fn.IsExtern() {
			for i, arg := range args {
				if cb, ok := ssa.ToFunction(arg); ok && cb.GetProgram() == fn.GetProgram() && len(cb.FreeValues) > 0 && len(cb.ParameterMembers) > 0 {
					args[i] = b.bindLocalCallback(fn, i, cb)
				}
			}
		}
		if typ, ok := ssa.ToFunctionType(target.GetType()); ok && typ.HasReceiver() {
			if captured, ok := ssa.ToFreeValue(target); ok {
				def := captured.GetDefault()
				// A method expression already takes its receiver as the first
				// argument. A plain function stored in a field takes no receiver.
				if fn, ok := ssa.ToFunction(def); ok && fn.GetMethodName() != "" && len(args) != 0 {
					b.prepareReceiverFields(fn, args[0])
					return b.EmitCallWithReceiver(b.NewCall(target, args[1:]), args[0])
				}
				if typ.This != nil && typ.This.GetMethodName() == "" {
					return b.EmitCallWithExplicitArguments(b.NewCall(target, args))
				}
			}
			if phi, ok := ssa.ToPhi(target); ok && ssa.GetLatestObject(phi) == nil {
				if receiver := b.phiReceiver(phi); !utils.IsNil(receiver) {
					return b.EmitCallWithReceiver(b.NewCall(target, args), receiver)
				}
			}

			if fn, defined := ssa.ToFunction(target); defined && fn.GetMethodName() != "" && len(args) > 0 {
				b.prepareReceiverFields(typ.This, args[0])
				return b.EmitCallWithReceiver(b.NewCall(target, args[1:]), args[0])
			}
			if typ.This != nil {
				name := typ.This.GetMethodName()
				for _, p := range ssa.GetObjectKeyPairs(target) {
					if name != "" && !utils.IsNil(p.Key) && ssa.GetKeyString(p.Key) == name && !utils.IsNil(p.Object) {
						b.prepareReceiverFields(typ.This, p.Object)
						if alias, ok := ssa.ToAliasType(p.Object.GetType()); ok && typ.This.GetProgram() == b.GetProgram() && alias.GetMethod()[name] == typ.This {
							// Keep the selector as the callee so receiver-based rules
							// and method lookup see the same object after a reload.
							if target.IsUndefined() && target.GetReference() == nil {
								ssa.Point(target, typ.This)
							}
						}
						return b.EmitCallWithReceiver(b.NewCall(target, args), p.Object)
					}
				}
			}
		}
	}
	call := b.EmitCall(b.NewCall(target, args))
	if _, ok := ssa.ToFunction(target); ok {
		b.projectChannelCall(call)
	} else if call != nil && !utils.IsNil(target) && target.IsUndefined() && target.GetReference() == nil {
		b.observePointerWrites(call, args)
	}
	return call
}

// An unresolved call can populate a record through its address. A field's
// old constant is still a possible input, but it is no longer proof that
// the subsequent branch is unreachable. Version the field at the call so
// earlier reads, by-value copies and later explicit stores stay precise.
func (b *astbuilder) observePointerWrites(call *ssa.Call, args []ssa.Value) {
	for _, arg := range args {
		if utils.IsNil(arg) || arg.GetOpcode() != ssa.SSAOpcodeMake {
			continue
		}
		if typ := ssa.UnderlyingObjectType(arg.GetType()); typ == nil || typ.Kind != ssa.PointerKind {
			continue
		}
		obj := b.dereferenceGoSelector(arg)
		if utils.IsNil(obj) || obj.GetOpcode() != ssa.SSAOpcodeMake {
			continue
		}
		if typ := ssa.UnderlyingObjectType(obj.GetType()); typ == nil || typ.Kind != ssa.StructTypeKind {
			continue
		}
		for _, pair := range ssa.GetLastWinsMemberPairs(obj) {
			if !ssa.IsConstInst(pair.Key) || !token.IsExported(ssa.GetKeyString(pair.Key)) {
				continue
			}
			old := b.ReadMemberCallValue(obj, pair.Key)
			if !ssa.IsConstInst(old) {
				continue
			}
			field := b.CreateMemberCallVariable(obj, pair.Key)
			if field != nil {
				if effect := b.EmitSideEffect(field.GetName(), call, old); effect != nil {
					b.AssignVariable(field, effect)
				}
			}
		}
	}
}

// A package constant has a declaration and a distinct source range at
// every read, including reads in other files.
func (b *astbuilder) packageConstantUse(name string, v ssa.Value) ssa.Value {
	c, ok := ssa.ToConstInst(v)
	if !ok || c == nil {
		return v
	}
	p := b.GetProgram()
	if p.GlobalVariablesBlueprint == nil {
		return v
	}
	declared := p.GlobalVariablesBlueprint.GetConstMember(name)
	if utils.IsNil(declared) || declared.GetId() != v.GetId() {
		return v
	}
	use := b.EmitConstInst(c.GetRawValue())
	use.SetType(c.GetType())
	ssa.Point(use, v)
	p.SetInstructionWithName(name, use)
	return use
}

// Method values bind the instance when selected and expose a callable
// with the remaining parameters. A later indirect call (through a field
// or callback argument) does not supply a second receiver.
func (b *astbuilder) boundGoMethod(v, object ssa.Value, name string) ssa.Value {
	if utils.IsNil(v) || utils.IsNil(object) || (v.GetOpcode() != ssa.SSAOpcodeUndefined && v.GetOpcode() != ssa.SSAOpcodeParameterMember) {
		return v
	}
	typ, ok := ssa.ToFunctionType(v.GetType())
	if !ok || !typ.HasReceiver() || typ.This == nil || typ.This.GetMethodName() != name || typ.IsVariadic || len(typ.This.Params) == 0 {
		return v
	}
	receiver := ssa.GetLatestObject(v)
	if utils.IsNil(receiver) {
		return v
	}
	b.prepareReceiverFields(typ.This, receiver)
	// Go evaluates the receiver at method-value creation. A value
	// receiver observes the current fields even if the original is
	// overwritten before invocation. A pointer receiver retains its cell.
	pointer := ssa.IsPointerLike(typ.This.GetProgram(), typ.This.Params[0])
	if !pointer && receiver.GetOpcode() == ssa.SSAOpcodeMake {
		typ := ssa.UnderlyingObjectType(receiver.GetType())
		if typ != nil && typ.Kind == ssa.StructTypeKind {
			var budget ssa.AggregateCopyBudget
			if copy := b.copyRecord(receiver, typ, make(map[int64]bool), &budget); !utils.IsNil(copy) {
				receiver = copy
			}
		}
	}
	fn := b.NewFunc("")
	body := b.PushFunction(fn)
	if pointer {
		if variable := receiver.GetLastVariable(); variable != nil && variable.GetName() != "" {
			name := variable.GetName()
			// Taking a method through an address binds the addressed cell.
			// The temporary payload is not the lexical variable.
			if object.GetType() != nil && object.GetType().GetTypeKind() == ssa.PointerKind {
				if _, ok := ssa.GetLatestMemberByKeyString(object, "@pointer"); ok {
					name = b.GetOriginPointerName(object)
				}
			}
			if current := b.PeekValueInThisFunction(name); current != nil && current.GetId() == receiver.GetId() {
				body.SupportClosure = true
				if captured := body.ReadValue(name); !utils.IsNil(captured) {
					receiver = captured
				}
			}
		}
	}
	args := forwardingParameters(body, typ.This, 1)
	call := body.EmitCallWithReceiver(body.NewCall(v, args), receiver)
	if typ.ReturnType != nil && typ.ReturnType.GetTypeKind() != ssa.NullTypeKind {
		body.EmitReturn([]ssa.Value{call})
	}
	body.Finish()
	return fn
}

// Resolve local receiver fields before snapshotting a call. Never
// run an imported method on a different program's worker.
func (b *astbuilder) prepareReceiverFields(fn *ssa.Function, receiver ssa.Value) {
	if fn == nil || fn.GetProgram() != b.GetProgram() || fn == b.Function || fn.IsFinished() {
		return
	}
	// For a formal receiver there is no concrete store to snapshot.
	// Expanding it here recursively copies the entire reachable method
	// graph into its callers' parameter lists.
	if free, ok := ssa.ToParameter(receiver); ok && free.IsFreeValue {
		receiver = free.GetDefault()
	}
	if !utils.IsNil(receiver) && receiver.GetOpcode() == ssa.SSAOpcodeMake {
		fn.LazyBuilder.Build()
	}
}

// A direct, synchronous use of a function argument can read a captured
// record. Preserve the lexical bindings of that particular invocation.
// Escaping and opaque callbacks keep their original environment.
func (b *astbuilder) bindLocalCallback(consumer *ssa.Function, slot int, cb *ssa.Function) ssa.Value {
	if slot >= len(consumer.Params) || !cb.IsFinished() || cb.GetBlock() == nil || cb.GetBlock().GetFunc() != b.Function {
		return cb
	}
	typ, ok := ssa.ToFunctionType(cb.GetType())
	if !ok || typ.HasReceiver() || typ.IsVariadic || typ.ReturnType == nil || len(typ.SideEffects) != 0 {
		return cb
	}
	param, ok := consumer.GetValueById(consumer.Params[slot])
	if !ok {
		return cb
	}
	users := param.GetUsers()
	if len(users) != 1 {
		return cb
	}
	invoke, ok := ssa.ToCall(users[0])
	if !ok || invoke.Method != param.GetId() || invoke.GetFunc() != consumer || invoke.Async || invoke.GetBlock() == nil || invoke.GetBlock().GetId() == consumer.DeferBlock || len(consumer.SideEffects) > 0 {
		return cb
	}
	bound := make(map[string]int64)
	for _, id := range cb.FreeValues {
		raw, ok := cb.GetValueById(id)
		if !ok {
			return cb
		}
		free, ok := ssa.ToParameter(raw)
		if !ok || !free.IsFreeValue {
			return cb
		}
		value := b.PeekValueInThisFunction(free.GetName())
		if utils.IsNil(value) || value.GetOpcode() != ssa.SSAOpcodeMake {
			return cb
		}
		initial := free.GetDefault()
		if utils.IsNil(initial) {
			return cb
		}
		saved, live := initial.GetVariable(free.GetName()), value.GetVariable(free.GetName())
		if saved == nil || live == nil || saved.GetCaptured() != live.GetCaptured() {
			return cb
		}
		bound[free.GetName()] = value.GetId()
	}
	fn := b.NewFunc("")
	body := b.PushFunction(fn)
	args := forwardingParameters(body, cb, 0)
	site := body.NewCall(cb, args)
	site.Binding = bound
	call := body.EmitCall(site)
	if typ.ReturnType.GetTypeKind() != ssa.NullTypeKind {
		body.EmitReturn([]ssa.Value{call})
	}
	body.Finish()
	return fn
}

// Expose just the unbound parameters of a callable at the forwarding site.
func forwardingParameters(body *ssa.FunctionBuilder, fn *ssa.Function, start int) []ssa.Value {
	params := fn.Params[start:]
	args := make([]ssa.Value, 0, len(params))
	for i, id := range params {
		p := body.NewParam(fmt.Sprintf("arg%d", i))
		if formal, ok := fn.GetValueById(id); ok && !utils.IsNil(formal) {
			p.SetType(formal.GetType())
		}
		args = append(args, p)
	}
	return args
}

// Merge the receivers in the same order as the selected methods. A
// partially resolved join has no proven receiver.
func (b *astbuilder) phiReceiver(phi *ssa.Phi) ssa.Value {
	if len(phi.Edge) < 2 || phi.GetFunc() != b.Function || phi.GetBlock() == nil {
		return nil
	}
	var receivers ssa.Values
	same := true
	for _, id := range phi.Edge {
		method, ok := phi.GetValueById(id)
		if !ok || utils.IsNil(method) {
			return nil
		}
		receiver := ssa.GetLatestObject(method)
		if utils.IsNil(receiver) {
			return nil
		}
		if len(receivers) != 0 && receiver.GetId() != receivers[0].GetId() {
			same = false
		}
		receivers = append(receivers, receiver)
	}
	if same {
		return receivers[0]
	}
	restore := b.SetCurrent(phi)
	defer restore()
	merged := b.EmitPhi(b.nextGoStableName("method_receiver"), receivers)
	if merged != nil {
		merged.SelectBranch = phi.SelectBranch
		merged.CFGEntryBasicBlock = phi.CFGEntryBasicBlock
		merged.LoopCarriedEdges = append([]int64(nil), phi.LoopCarriedEdges...)
	}
	return merged
}

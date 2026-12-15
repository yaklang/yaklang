package java2ssa

import "github.com/yaklang/yaklang/common/yak/ssa"

// A returned object keeps the arguments of its own allocation, even
// through identity functions. Never give a formal one global receiver.
type javaFactoryPath []*ssa.Call

func javaAllocation(receiver ssa.Value) (ssa.Value, javaFactoryPath) {
	current := receiver
	var path javaFactoryPath
	// Stop specializing recursive factories or long chains. The original
	// calls and their ordinary value-flow edges remain in the graph.
	for i := 0; i < 32 && current != nil && !current.Masked(); i++ {
		if p, ok := ssa.ToParameter(current); ok && len(path) > 0 {
			call := path[len(path)-1]
			path = path[:len(path)-1]
			current = javaArgument(p, call)
			continue
		}
		call, ok := ssa.ToCall(current)
		if !ok || call.IsEllipsis || call.Async {
			break
		}
		if ref := call.GetReference(); len(call.Args) > 0 && ref != nil && ref.GetId() == call.Args[0] {
			return current, path
		}
		raw, _ := call.GetValueById(call.Method)
		fn, ok := ssa.ToFunction(raw)
		if !ok || !fn.IsFinished() || fn.IsExtern() || len(fn.Return) != 1 {
			break
		}
		current = fn.CommonReturnValue()
		path = append(path, call)
	}
	return receiver, nil
}

func javaArgument(p *ssa.Parameter, call *ssa.Call) ssa.Value {
	if p == nil || p.Masked() || p.IsFreeValue || p.GetFunc() == nil || p.GetFunc().GetId() != call.Method {
		return nil
	}
	index := p.FormalParameterIndex
	if index < 0 || index >= len(call.Args) || index >= len(p.GetFunc().Params) || p.GetFunc().Params[index] != p.GetId() {
		return nil
	}
	value, _ := call.GetValueById(call.Args[index])
	return value
}

func (path javaFactoryPath) capture(p *ssa.Parameter) ssa.Value {
	value := p.GetDefault()
	for i := len(path) - 1; i >= 0; i-- {
		arg, ok := ssa.ToParameter(value)
		if !ok {
			break
		}
		value = javaArgument(arg, path[i])
	}
	return value
}

func bindJavaFactory(call *ssa.Call, method *ssa.Function, path javaFactoryPath) {
	if call == nil || method == nil || len(path) == 0 {
		return
	}
	for _, id := range method.FreeValues {
		raw, _ := method.GetValueById(id)
		if p, ok := ssa.ToParameter(raw); ok && p.IsFreeValue {
			if value := path.capture(p); value != nil && value.GetFunc() == path[0].GetFunc() {
				call.BindInput(p.GetName(), value)
			}
		}
	}
}

// A returned invocation on an interface argument may have no concrete
// implementation inside the forwarding method. At a call with a proven
// receiver, project a single proven result through the original call.
// Never substitute one of multiple possible return definitions.
func (y *singleFileBuilder) bindForwardedResult(site *ssa.Call) {
	if site == nil || site.IsEllipsis || site.Async || len(site.ArgMember) == 0 {
		return
	}
	raw, _ := site.GetValueById(site.Method)
	fn, ok := ssa.ToFunction(raw)
	if !ok || !fn.IsFinished() || len(fn.Return) != 1 {
		return
	}
	invoke, ok := ssa.ToCall(fn.CommonReturnValue())
	if !ok || invoke.IsNonVirtual || invoke.Async || invoke.IsEllipsis || len(invoke.Args) == 0 {
		return
	}
	method, _ := invoke.GetValueById(invoke.Method)
	m, ok := ssa.ToParameterMember(method)
	if !ok || m.MemberCallKind != ssa.ParameterMemberCall || m.GetFunc() != fn {
		return
	}
	index := m.MemberCallObjectIndex
	if index < 0 || index >= len(fn.Params) || index >= len(site.Args) || invoke.Args[0] != fn.Params[index] {
		return
	}
	receiver, _ := site.GetValueById(site.Args[index])
	if receiver == nil {
		return
	}
	key, _ := m.GetValueById(m.MemberCallKey)
	if key == nil || key.GetOpcode() != ssa.SSAOpcodeConstInst {
		return
	}
	declared, _ := fn.GetValueById(fn.Params[index])
	if declared == nil {
		return
	}
	allocation, path := javaAllocation(receiver)
	args := invoke.GetValuesByIDs(invoke.Args[1:])
	target := y.allocatedMethod(declared, allocation, ssa.GetKeyString(key), args)
	if target == nil || !target.IsFinished() || target == fn || len(target.SideEffects) > 0 {
		return
	}
	var value ssa.Value
	ret := target.CommonReturnValue()
	if ret == nil || ret.Masked() {
		return
	}
	if capture, ok := ssa.ToParameter(ret); ok && capture.IsFreeValue {
		value = path.capture(capture)
	} else if field, ok := ssa.ToParameterMember(ret); ok && field.MemberCallKind == ssa.ParameterMemberCall && field.MemberCallObjectIndex == 0 && field.GetFunc() == target {
		// A getter may return a field of the object instead of a lexical
		// capture. Only use its current snapshot in a direct forwarder
		// which doesn't pass the receiver to another operation.
		if len(fn.SideEffects) > 0 || len(fn.ParameterMembers) != 1 {
			return
		}
		formal, ok := ssa.ToParameter(declared)
		if !ok {
			return
		}
		users, complete := formal.UsersWithinLimit(1)
		if !complete || len(users) != 1 || users[0].GetId() != invoke.GetId() {
			return
		}
		slot, _ := field.GetValueById(field.MemberCallKey)
		if !ssa.IsConstInst(slot) {
			return
		}
		value, _ = ssa.GetLatestMemberByKey(receiver, slot)
	}
	if value != nil && value.GetFunc() == site.GetFunc() && !value.Masked() {
		site.BindInput(ssa.ModeledResultBinding, value)
	}
}

package ssaapi

import (
	"slices"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A captured function can be forwarded through multiple lexical scopes.
// Cache only declaration links within this descent. A live call binding
// still takes precedence over the capture's declaration.
func (a *AnalyzeContext) lexicalFunction(raw ssa.Value) *ssa.Function {
	if fn, ok := ssa.ToFunction(raw); ok {
		return fn
	}
	var path []resolvedInstKey
	var result *ssa.Function
	for !utils.IsNil(raw) {
		p, ok := ssa.ToParameter(raw)
		if !ok || !p.IsFreeValue || p.Masked() || p.IsMember() {
			break
		}
		k := resolvedInstKey{p.GetProgram(), p.GetId()}
		if k.prog == nil || k.instID <= 0 {
			break
		}
		if cached, ok := a.capturedFunctions[k]; ok {
			result = cached
			break
		}
		if len(path) >= recursiveStackLimit {
			a.interrupted(DataflowVisitLimit)
			break
		}
		if a.capturedFunctions == nil {
			a.capturedFunctions = make(map[resolvedInstKey]*ssa.Function)
		}
		a.capturedFunctions[k] = nil
		path = append(path, k)
		raw = p.GetDefault()
		if fn, ok := ssa.ToFunction(raw); ok {
			result = fn
			break
		}
	}
	for _, key := range path {
		a.capturedFunctions[key] = result
	}
	return result
}

func (a *AnalyzeContext) lexicalCallee(c *ssa.Call) *ssa.Function {
	raw, ok := a.getResolvedValue(c, c.Method)
	if !ok {
		return nil
	}
	return a.lexicalFunction(raw)
}

// When the search starts in a callback, a call through a shared
// formal has no caller frame. Recover it only for a single proven
// binding: the callback has one supplier and that supplier invokes its
// parameter directly once. Otherwise retain the general call search.
func (a *AnalyzeContext) callbackInput(v *Value) (*Value, *Value) {
	if !v.IsParameter() || a.transfer != nil || !a.scalarSearch(v) || !a.config.AllowIgnoreCallStack || a.getLastCauseCall(TopDefAnalysis) != nil {
		return nil, nil
	}
	p, ok := ssa.ToParameter(v.getValue())
	if !ok || p.IsFreeValue || p.GetDefault() != nil || p.FormalParameterIndex < 0 {
		return nil, nil
	}
	owner := p.GetFunc()
	if owner == nil || len(owner.GetPointer()) != 0 || owner.GetReference() != nil || owner.VariadicParameterIndex() >= 0 {
		return nil, nil
	}
	users := owner.GetUsers()
	if len(users) != 1 {
		return nil, nil
	}
	provider, ok := ssa.ToCall(users[0])
	if !ok || provider.Method == owner.GetId() || provider.IsEllipsis {
		return nil, nil
	}
	idx := slices.Index(provider.Args, owner.GetId())
	if idx < 0 || slices.Contains(provider.Args[idx+1:], owner.GetId()) {
		return nil, nil
	}
	callee := a.lexicalCallee(provider)
	if callee == nil || callee.IsExtern() || idx >= len(callee.Params) || callee.VariadicParameterIndex() >= 0 {
		return nil, nil
	}
	slot, ok := a.getResolvedValue(callee, callee.Params[idx])
	if !ok || slot == nil || slot.Masked() || len(slot.GetPointer()) != 0 {
		return nil, nil
	}
	uses := slot.GetUsers()
	if len(uses) != 1 {
		return nil, nil
	}
	call, ok := ssa.ToCall(uses[0])
	if !ok || call.Method != slot.GetId() || call.IsEllipsis || call.GetFunc() != callee || p.FormalParameterIndex >= len(call.Args) {
		return nil, nil
	}
	input, ok := a.getResolvedValue(call, call.Args[p.FormalParameterIndex])
	if !ok || input == nil || input.GetFunc() != callee || provider.GetFunc() == callee {
		return nil, nil
	}
	return v.NewValue(provider), v.NewValue(input)
}

// A selector can forward a function passed at this specific call site.
// Do not infer a target from just one arm of a phi, a variadic pack or a
// method with virtual alternatives. An unresolved target keeps the normal
// conservative treatment of indirect calls.
func (a *AnalyzeContext) callbackResult(call *ssa.Call) ssa.Value {
	fn := a.lexicalCallee(call)
	if fn == nil || fn.IsExtern() || len(fn.Return) != 1 || fn.VariadicParameterIndex() >= 0 {
		return nil
	}
	if !call.IsNonVirtual && len(virtualImplementations(fn)) != 0 {
		return nil
	}
	raw, ok := a.getResolvedValue(fn, fn.Return[0])
	if !ok {
		return nil
	}
	ret, ok := ssa.ToReturn(raw)
	if !ok || len(ret.Results) != 1 {
		return nil
	}
	returned, ok := a.getResolvedValue(ret, ret.Results[0])
	if !ok || utils.IsNil(returned) || returned.Masked() {
		return nil
	}
	if direct, ok := ssa.ToFunction(returned); ok && len(direct.FreeValues) == 0 {
		return direct
	}
	formal, ok := ssa.ToParameter(returned)
	if !ok || formal.IsFreeValue || formal.IsMember() {
		return nil
	}
	index := formal.FormalParameterIndex
	if index < 0 || index >= len(fn.Params) || fn.Params[index] != formal.GetId() || index >= len(call.Args) {
		return nil
	}
	arg, _ := a.getResolvedValue(call, call.Args[index])
	return arg
}

// Follow nested selectors iteratively. Only cache declaration-stable links,
// keyed by the producing call, never by the function shared across callers.
func (a *AnalyzeContext) knownCallable(value ssa.Value) *ssa.Function {
	var path []resolvedInstKey
	var target *ssa.Function
	for !utils.IsNil(value) {
		call, ok := ssa.ToCall(value)
		if !ok {
			target = a.lexicalFunction(value)
			break
		}
		key := resolvedInstKey{call.GetProgram(), call.GetId()}
		if key.prog == nil || key.instID <= 0 || call.IsEllipsis || call.Masked() {
			break
		}
		if fn, ok := a.capturedFunctions[key]; ok {
			target = fn
			break
		}
		if a.getContext().Err() != nil {
			a.interrupted(DataflowCancelled)
			break
		}
		if len(path) >= recursiveStackLimit {
			a.interrupted(DataflowVisitLimit)
			break
		}
		if a.config != nil && a.config.workBudget != nil && a.config.workBudget.EnterWork() {
			a.interrupted(DataflowWorkLimit)
			a.reachedDepthLimited = true
			break
		}
		if a.capturedFunctions == nil {
			a.capturedFunctions = make(map[resolvedInstKey]*ssa.Function)
		}
		a.capturedFunctions[key] = nil
		path = append(path, key)
		value = a.callbackResult(call)
		if !utils.IsNil(value) && value.Masked() {
			break
		}
	}
	for _, k := range path {
		a.capturedFunctions[k] = target
	}
	return target
}

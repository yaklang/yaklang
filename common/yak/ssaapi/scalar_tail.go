package ssaapi

import (
	sf "github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Only a pure symbol search can discard a scalar subexpression's
// intermediate return set. Each continuation still runs the normal
// visitation, call-frame, cancellation, hook and work-budget checks.
func (a *AnalyzeContext) scalarSearch(v *Value) bool {
	c := a.config
	if c.symbolTargets == nil || c.programOverLay != nil || c.explicitDepth || len(c.HookEveryNode) != 0 || c.memoryAlias || c.structBound != nil || a.CurrentObjectStack() != nil {
		return false
	}
	// A branch or jump reached on the use side need not be a value.
	if v == nil || v.getValue() == nil || v.getValue().Masked() || v.IsObject() {
		return false
	}
	return !v.IsMember() || v.IsFunction() && !isPackageLevelObject(v.getValue().GetObject())
}

func (a *AnalyzeContext) scalarDefStep(v *Value, opt ...OperationOption) *Value {
	if !a.scalarSearch(v) {
		return nil
	}
	read := func(id int64) *Value {
		if raw, ok := a.getResolvedValue(v.getValue(), id); ok && raw != nil {
			return v.NewValue(raw)
		}
		return nil
	}
	switch x := v.getValue().(type) {
	case *ssa.UnOp:
		if x.Op == ssa.OpChan {
			return nil
		}
		return read(x.X)
	case *ssa.BinOp:
		return a.literalOperand(v)
	case *ssa.Call:
		// A modeled call can resolve to an ordinary local helper. Follow the
		// same snapshot as the full definition walk before entering its body.
		if id := x.Binding[ssa.ModeledResultBinding]; id > 0 && id != x.GetId() {
			return nil
		}
		if v.runtimeCtx != nil {
			if _, ok := v.GetContextValue(ANALYZE_RUNTIME_CTX_TOPDEF_CALL_ENTRY_TRACE_INDEX); ok {
				return nil
			}
		}
		raw, ok := a.getResolvedValue(x, x.Method)
		if !ok || raw == nil {
			return nil
		}
		fn := a.resolveCallable(x, raw)
		if fn == nil || fn.IsExtern() || len(fn.Return) == 0 {
			return nil
		}
		entry := v.NewValue(fn)
		entry.SetContextValue(ANALYZE_RUNTIME_CTX_TOPDEF_CALL_ENTRY, v)
		return entry
	case *ssa.Function:
		if len(x.Return) == 0 {
			return nil
		}
		if v.runtimeCtx != nil {
			if _, ok := v.GetContextValue(ANALYZE_RUNTIME_CTX_TOPDEF_CALL_ENTRY_TRACE_INDEX); ok {
				return nil
			}
		}
		site, ok := v.GetContextValue(ANALYZE_RUNTIME_CTX_TOPDEF_CALL_ENTRY)
		if !ok || site == nil {
			return nil
		}
		call, ok := ssa.ToCall(site.getValue())
		if !ok || !call.IsNonVirtual && len(virtualImplementations(x)) != 0 {
			return nil
		}
		// A final return continues in this frame. Keep the other
		// return sites on their own paths and restore their bindings.
		var next *Value
		for _, id := range x.Return {
			r, ok := a.getResolvedValue(x, id)
			if !ok {
				return nil
			}
			if a.excludedByGuard(r) {
				continue
			}
			ret, ok := ssa.ToReturn(r)
			if !ok || len(ret.Results) != 1 {
				return nil
			}
			if next != nil {
				next.getTopDefs(a, opt...)
				if a.foundAllSymbols() || a.reachedDepthLimited {
					return nil
				}
			}
			next = read(ret.Results[0])
			if next == nil {
				return nil
			}
		}
		if len(x.Return) == 1 && next != nil {
			if actual := a.literalProjection(site, call, x, next); actual != nil {
				return actual
			}
		}
		return next
	case *ssa.Parameter:
		if x.IsFreeValue || x.GetDefault() != nil || x.FormalParameterIndex < 0 || x.GetFunc() == nil {
			return nil
		}
		site := a.getLastCauseCall(TopDefAnalysis)
		if site == nil || a.transfer.resumesAt(a, site.GetId(), x.GetId()) {
			return nil
		}
		call, ok := ssa.ToCall(site.getValue())
		if !ok || call.Binding[ssa.VariadicArgsBinding] > 0 || x.FormalParameterIndex >= len(call.Args) || x.FormalParameterIndex == x.GetFunc().VariadicParameterIndex() {
			return nil
		}
		frame := a.crossProcessStack.Peek()
		if frame.toFunc != x.GetFunc().GetId() || frame.fromID != call.GetId() {
			return nil
		}
		actual, ok := a.getResolvedValue(call, call.Args[x.FormalParameterIndex])
		if !ok || actual == nil {
			return nil
		}
		next := v.NewValue(actual)
		if !a.needCrossProcess(v, next) {
			return nil
		}
		if call.Method != x.GetFunc().GetId() {
			a.saveCapturedArgument(site, call, next)
		}
		// Multiple return arms can read this very same formal. A
		// pure membership search through the same scalar binding is
		// independent of which arm led here. The frame, including this
		// memo, is suspended while the actual is being visited.
		if a.transfer == nil && a.scalarSearch(next) && !next.IsPhi() {
			if frame, ok := a.getCurrentIntraProcess(); ok {
				if frame.tracedFormals == nil {
					frame.tracedFormals = make(map[int64]bool)
				}
				frame.tracedFormals[x.GetId()] = true
			}
		}
		a.setRollBack()
		return next
	}
	return nil
}

func (a *AnalyzeContext) loneScalarUser(v *Value) *Value {
	if !a.scalarSearch(v) {
		return nil
	}
	users := v.bottomUseUsers()
	if len(users) != 1 {
		return nil
	}
	u := users[0]
	if u != nil && (u.IsCall() || u.IsBinOp() || u.IsUnOp() || u.IsReturn()) {
		a.traceUserFanout(1)
		return u
	}
	return nil
}

// Walk a unique use without a recursive Go call. The restoration
// closures are stacked in the same order as the ordinary DFS frames.
func (a *AnalyzeContext) scalarUseStep(v *Value) (*Value, func()) {
	if !a.scalarSearch(v) {
		return nil, nil
	}
	switch x := v.getValue().(type) {
	case *ssa.Parameter, *ssa.BinOp, *ssa.UnOp:
		next := a.loneScalarUser(v)
		if next != nil && next.IsBinOp() && a.transfer == nil {
			if use := a.literalConsumer(v, next); use != nil {
				a.pushNode(next)
				return use, func() { a.popNode() }
			}
		}
		return next, nil
	case *ssa.Call:
		prev := a.getLastRecursiveNode()
		var next *Value
		if ValueCompare(v, a.Self) || prev != nil && prev.IsReturn() && len(x.Args) == 0 {
			next = a.loneScalarUser(v)
		} else if prev != nil && prev.GetId() != x.Method && len(x.Args) > 0 && len(x.ArgMember) == 0 && !x.IsEllipsis && x.Binding[ssa.ModeledResultBinding] == 0 && x.Binding[ssa.VariadicArgsBinding] == 0 {
			idx := -1
			for i, id := range x.Args {
				if id == prev.GetId() {
					if idx >= 0 {
						return nil, nil
					}
					idx = i
				}
			}
			if idx < 0 {
				return nil, nil
			}
			for _, id := range x.Binding {
				if id == prev.GetId() {
					return nil, nil
				}
			}
			method, ok := a.getResolvedValue(x, x.Method)
			if !ok || method == nil {
				return nil, nil
			}
			fn := a.knownCallable(method)
			if p, formal := ssa.ToParameter(method); formal && (fn == nil || p.IsFreeValue) {
				caller := a.peekCall(0)
				if caller != nil && p.GetFunc() != nil && a.lexicalCallee(caller) == p.GetFunc() {
					if supplied := a.boundCallable(p, caller); supplied != nil {
						fn = a.knownCallable(supplied)
					}
				}
			}
			if fn == nil || fn.IsExtern() || len(fn.Params) != len(x.Args) || len(fn.ParameterMembers) != 0 || len(fn.SideEffects) != 0 || fn.VariadicParameterIndex() >= 0 || !x.IsNonVirtual && len(virtualImplementations(fn)) != 0 {
				return nil, nil
			}
			raw, ok := a.getResolvedValue(fn, fn.Params[idx])
			if !ok {
				return nil, nil
			}
			param, ok := ssa.ToParameter(raw)
			if !ok || param.IsFreeValue || param.Masked() || param.GetDefault() != nil || !param.HasUsers() {
				return nil, nil
			}
			next = v.NewValue(param)
		}
		if next != nil {
			a.pushCall(x)
			return next, func() { a.popCall() }
		}
	case *ssa.Return:
		fn := x.GetFunc()
		if fn == nil || len(x.Results) != 1 || a.excludedByGuard(x) {
			return nil, nil
		}
		site := a.getLastCauseCall(BottomUseAnalysis)
		if site == nil {
			called := v.NewValue(fn).GetCalledBy()
			if len(called) == 1 {
				return called[0], nil
			}
			return nil, nil
		}
		edge := a.crossProcessStack.Peek()
		if edge.fromID != site.GetId() || edge.toFunc != fn.GetId() || !enteredThroughParameter(fn, edge.toID) {
			return nil, nil
		}
		if t := a.transfer; t != nil && t.site == site.GetId() && t.callee == fn.GetId() {
			return nil, nil
		}
		active := a.peekCall(0)
		if active == nil || active.GetId() != site.GetId() {
			return nil, nil
		}
		next := a.loneScalarUser(site)
		if next == nil {
			return nil, nil
		}
		restore := a.suspendCallFrame()
		a.pushNode(site)
		a.popCall()
		return next, func() { a.pushCall(active); a.popNode(); restore() }
	}
	return nil, nil
}

func (a *AnalyzeContext) unmatchedLiteral(v *Value) bool {
	lit := v.getValue()
	if !ssa.IsConstInst(lit) || lit.IsMember() || lit.IsObject() || lit.Masked() || len(lit.GetPointer()) > 0 || lit.HasValues() {
		return false
	}
	key, ok := sf.InstructionKeyOf(v)
	if !ok {
		return false
	}
	if _, target := a.config.symbolTargets[key]; target {
		return false
	}
	return true
}

// Elide expanded scalar parameters only within their live invocation.
// A pending frame transition must always go through check first.
func (a *AnalyzeContext) tracedFormal(v *Value) bool {
	if !v.IsParameter() || a.needRollBack || a.transfer != nil || !a.scalarSearch(v) {
		return false
	}
	frame, ok := a.getCurrentIntraProcess()
	return ok && frame.tracedFormals[v.GetId()] && !a.needCrossProcess(a.peekNode(), v)
}

// Climb single-owner aggregate literals iteratively. No sibling or
// direct use can be skipped. Alias, projection and ambiguous write
// cases stay on the general member walk.
func (a *AnalyzeContext) containerParent(v *Value) *Value {
	if !v.IsMake() || !v.IsMember() || a.transfer != nil {
		return nil
	}
	c := a.config
	if c.symbolTargets == nil || c.programOverLay != nil || c.explicitDepth || len(c.HookEveryNode) != 0 || c.memoryAlias || c.structBound != nil {
		return nil
	}
	obj, key, member := a.getCurrentObject()
	if obj == nil || key == nil || member == nil || obj.GetId() != v.GetId() || key.GetConst() == nil || len(v.GetUsers()) != 0 {
		return nil
	}
	matched := resolveKeyedMembers(v, key)
	if len(matched) != 1 || !ValueCompare(matched[0], member) {
		return nil
	}
	pairs := ssa.GetObjectKeyPairs(v.getValue())
	if len(pairs) != 1 {
		return nil
	}
	owner, slot := v.GetObject(), v.GetKey()
	if owner == nil || !owner.IsMake() || slot == nil || slot.GetConst() == nil || a.needCrossProcess(v, owner) {
		return nil
	}
	if a.pushObject(owner, slot, v) != nil {
		return nil
	}
	return owner
}

// All feasible scalar exits of one invocation have the same caller
// continuation. Repeating that continuation for each base case of a
// recursive function would re-expand its entire chain of callers.
func (a *AnalyzeContext) tracedReturn(v *Value) bool {
	if !v.IsReturn() || a.transfer != nil || !a.scalarSearch(v) {
		return false
	}
	ret, ok := ssa.ToReturn(v.getValue())
	if !ok || len(ret.Results) != 1 || a.excludedByGuard(ret) {
		return false
	}
	fn := ret.GetFunc()
	site := a.getLastCauseCall(BottomUseAnalysis)
	if site == nil || fn == nil || !a.scalarSearch(site) {
		return false
	}
	frame := a.crossProcessStack.Peek()
	if frame.fromID != site.GetId() || frame.toFunc != fn.GetId() || !enteredThroughParameter(fn, frame.toID) {
		return false
	}
	active := a.peekCall(0)
	if active == nil || active.GetId() != site.GetId() {
		return false
	}
	raw, ok := a.getResolvedValue(ret, ret.Results[0])
	if !ok || raw == nil || raw.IsObject() || raw.IsMember() || raw.Masked() {
		return false
	}
	scope, ok := a.getCurrentIntraProcess()
	if !ok {
		return false
	}
	seen := scope.tracedResult
	scope.tracedResult = true
	return seen
}

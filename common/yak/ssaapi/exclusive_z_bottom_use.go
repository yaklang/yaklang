package ssaapi

import (
	"context"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func (v *Value) GetBottomUses(opt ...OperationOption) (ret Values) {
	defer func() {
		if r := recover(); r != nil {
			if r == errRecursiveDepth {
				log.Warnf("Value GetBottomUses recursive call too deep, stop it: %s", v.String())
				ret = nil
				return
			}
			if r == context.Canceled {
				log.Warnf("Value GetBottomUses context canceled, stop it: %s", v.String())
				ret = nil
				return
			}
			log.Errorf("Value GetBottomUses panic: %v", r)
			utils.PrintCurrentGoroutineRuntimeStack()
			ret = nil
		}
	}()
	actx := NewAnalyzeContext(opt...)
	actx.Self = v
	actx.direct = BottomUseAnalysis
	if actx.widen != nil {
		defer func() { lastWidenTrace.Store(actx.widen) }()
	}
	ret = v.getBottomUses(actx, opt...)
	if actx.HasUntilNode() {
		ret = actx.untilMatch
	}
	if ret.Count() > dataflowValueLimit {
		log.Warnf("Value BottomUse too many: %d:\n\t%s", ret.Count(), v.StringWithRange())
		if report := actx.widenReport(); report != "" {
			log.Warnf("Value BottomUse widening: %s", report)
		}
		return nil
	}
	ret = MergeValues(ret)
	return
}

func (v Values) GetBottomUses(opts ...OperationOption) Values {
	ret := make(Values, 0)
	for _, sub := range v {
		ret = append(ret, sub.GetBottomUses(opts...)...)
	}
	return MergeValues(ret)
}

// projectedUsers selects the returned member corresponding to the source
// currently being traced. Whole-result consumers and unresolved keys still
// need the normal user walk. This also covers a direct return of another call.
func (v *Value) projectedUsers(actx *AnalyzeContext, opt ...OperationOption) (Values, bool) {
	var source, owner *Value
	var multi *ssa.Return
	if v.IsCall() {
		prev := actx.nodeStack.PeekN(1)
		if prev == nil || !prev.IsReturn() {
			return nil, false
		}
		ret, ok := ssa.ToReturn(prev.getValue())
		if !ok {
			return nil, false
		}
		input := actx.nodeStack.PeekN(2)
		if input == nil {
			return nil, false
		}
		if len(ret.Results) > 1 {
			multi, source = ret, input
		} else if len(ret.Results) == 1 && ret.Results[0] == input.GetId() {
			obj, _, member := actx.getCurrentObject()
			if obj != nil && obj.IsMake() && (obj.GetId() == ret.Results[0] || input.IsCall()) {
				owner, source = obj, member
			}
		}
	} else if v.runtimeCtx != nil {
		if nested, ok := v.GetContextValue(ANALYZE_RUNTIME_CTX_BOTTOMUSE_RETURNED_MEMBER); ok {
			actx.foreachObjectStack(func(object, key, member *Value) bool {
				if !ValueCompare(object, nested) {
					return true
				}
				owner, source = object, member
				return false
			})
		}
	}
	if source == nil {
		return nil, false
	}
	var vals Values
	for _, pair := range ssa.GetLastWinsMemberPairs(v.getValue()) {
		if multi != nil {
			if slot, ok := v.returnSlot(pair.Key, len(multi.Results)); ok && multi.Results[slot] != source.GetId() {
				continue
			}
		} else if selected, ok := v.returnedMember(owner.getValue(), pair.Key); ok && selected.GetId() != source.GetId() {
			continue
		}
		m := v.NewValue(pair.Member)
		if source.IsMake() && m != nil && m.IsObject() {
			m.SetContextValue(ANALYZE_RUNTIME_CTX_BOTTOMUSE_RETURNED_MEMBER, source)
		}
		if err := actx.pushObject(v, v.NewValue(pair.Key), m); err == nil {
			vals = append(vals, m.getBottomUses(actx, opt...)...)
			actx.popObject()
		}
	}
	return vals, true
}

// A callee's write is shared by all its callers in the IR. When following
// an argument, only return to the effect instantiated at the active site.
func (v *Value) skipSiblingWrite(user *Value, actx *AnalyzeContext) bool {
	effect, ok := ssa.ToSideEffect(user.getValue())
	if !ok || effect.Value != v.GetId() {
		return false
	}
	active := actx.getLastCauseCall(BottomUseAnalysis)
	if active == nil {
		return false
	}
	if active.GetId() == effect.CallSite {
		// An instantiated write crosses back into the caller, as does a
		// return. Restore its caller context before following the write
		// through another layer of forwarding.
		actx.setRollBack()
		return false
	}
	site, _ := actx.getResolvedValue(effect, effect.CallSite)
	current, hasCurrent := ssa.ToCall(active.getValue())
	other, hasOther := ssa.ToCall(site)
	return hasCurrent && hasOther && current.Method == other.Method
}

// SetDefault records both a direct use and a pointer to the formal. Following
// that pointer's users directly bypasses argument binding, even at calls that
// override the default. Retain other pointer edges, including free values.
func (v *Value) bottomUseUsers() Values {
	users := v.GetUsers()
	for _, u := range users {
		if !u.IsParameter() || !v.isDeclaredDefaultFor(u.getValue()) {
			continue
		}
		raw := v.getValue()
		uses := make(Values, 0, len(users))
		appendUses := func(node ssa.Value) {
			for _, user := range node.GetUsers() {
				uses = append(uses, v.NewValue(user))
			}
		}
		appendUses(raw)
		for _, pointer := range raw.GetPointer() {
			if !v.isDeclaredDefaultFor(pointer) {
				appendUses(pointer)
			}
		}
		return uses
	}
	return users
}

func (v *Value) isDeclaredDefaultFor(value ssa.Value) bool {
	p, ok := ssa.ToParameter(value)
	if !ok || p.IsFreeValue {
		return false
	}
	d := p.GetDefault()
	return d != nil && d.GetId() == v.GetId()
}

// A default expression belongs to the defining scope. Enter the callee at
// each call omitting that argument, not at the expression that created it.
// Explicit arguments (including defaults materialized for keyword alignment)
// already have ordinary edges through Call.Args.
func (v *Value) defaultArgumentUses(user *Value, actx *AnalyzeContext, opt ...OperationOption) (Values, bool) {
	p, ok := ssa.ToParameter(user.getValue())
	if !ok || p.FormalParameterIndex < 0 || !v.isDeclaredDefaultFor(p) || p.GetFunc() == nil {
		return nil, false
	}
	calls := v.NewValue(p.GetFunc()).GetCalledBy()
	if len(calls) == 0 {
		return nil, false
	}
	var uses Values
	for index, site := range calls {
		if index >= dataflowValueLimit || actx.reachedDepthLimited {
			break
		}
		call, ok := ssa.ToCall(site.getValue())
		if !ok || p.FormalParameterIndex < len(call.Args) {
			continue
		}
		func() {
			// A synthetic stack entry supplies calling context only. The
			// result is visited if and when a return uses this formal.
			actx.pushCall(call)
			defer actx.popCall()
			actx.pushNode(site)
			defer actx.popNode()
			uses = append(uses, user.getBottomUses(actx, opt...)...)
		}()
	}
	return uses, true
}

func (v *Value) visitUserFallback(actx *AnalyzeContext, opt ...OperationOption) Values {
	var vals Values
	if v.IsObject() {
		// Keyed descent: the trace reached this object because some site read
		// `v.key`. Resolve that key directly -- with the whole-table walk every
		// sibling member is traced in turn and each of those traces can re-enter
		// the object, which is what makes a wide type explode on a large project.
		obj, key, member := actx.getCurrentObject()
		if projected, ok := v.projectedUsers(actx, opt...); ok {
			vals = append(vals, projected...)
			goto users
		}
		if obj != nil && obj.GetId() == v.GetId() {
			if matched := resolveKeyedMembers(v, key); len(matched) > 0 {
				for _, m := range matched {
					if utils.IsNil(m) || ValueCompare(m, member) {
						continue
					}
					// Two concrete stores to one slot are independent. A
					// later replacement is not a use of the previous value.
					if v.IsMake() && isCollectionLikeValue(v) && key.GetConst() != nil && !m.IsUndefined() {
						continue
					}
					if err := actx.pushObject(v, m.GetKey(), m); err != nil {
						continue
					}
					vals = append(vals, m.getBottomUses(actx, opt...)...)
					actx.popObject()
				}
				goto users
			}
		}
		exist := false
		actx.foreachObjectStack(func(obj *Value, key *Value, val *Value) bool {
			if obj.GetId() == v.GetId() {
				exist = true
				return false
			}
			return true
		})
		if !exist {
			members := v.GetAllMember()
			walked := 0
			members.ForEach(func(value *Value) {
				if callableMemberValue(value) {
					return
				}
				walked++
				_ = actx.pushObject(v, value.GetKey(), value)
				vals = append(vals, value.getBottomUses(actx, opt...)...)
				actx.popObject()
			})
			actx.traceObjectExpansion(walked)
		}
	}
users:
	if v.IsMember() {
		currentObject := v.GetObject()
		currentKey := v.GetKey()
		exist := false
		actx.foreachObjectStack(func(obj *Value, key *Value, value *Value) bool {
			if currentObject.GetId() == obj.GetId() && key.GetId() == currentKey.GetId() {
				exist = true
				return false
			}
			return true
		})
		if !exist {
			_ = actx.pushObject(currentObject, currentKey, v)
			vals = append(vals, currentObject.getBottomUses(actx, opt...)...)
			actx.popObject()
		}
	}
	users := v.bottomUseUsers()
	actx.traceUserFanout(len(users))
	users.ForEach(func(value *Value) {
		if value.IsSideEffect() && v.skipSiblingWrite(value, actx) {
			return
		}
		if value.IsParameter() {
			if uses, handled := v.defaultArgumentUses(value, actx, opt...); handled {
				vals = append(vals, uses...)
				return
			}
		}
		if ret := value.getBottomUses(actx, opt...); len(ret) > 0 {
			vals = append(vals, ret...)
		}
	})
	if actx.config != nil && actx.config.memoryAlias {
		if raw := v.getValue(); !utils.IsNil(raw) {
			if prog := raw.GetProgram(); prog != nil {
				traceAliasValue := func(id int64) {
					if id <= 0 || id == raw.GetId() {
						return
					}
					resolved, ok := actx.getResolvedValue(raw, id)
					if !ok || utils.IsNil(resolved) {
						return
					}
					aliasValue := v.NewValue(resolved)
					if aliasValue == nil {
						return
					}
					if ret := aliasValue.getBottomUses(actx, opt...); len(ret) > 0 {
						vals = append(vals, ret...)
					}
				}
				for _, derived := range ssa.MemDerivedPointers(prog, raw.GetId()) {
					traceAliasValue(derived)
				}
				for _, sibling := range ssa.MemAliasSiblings(prog, raw.GetId()) {
					traceAliasValue(sibling)
				}
				for _, edge := range prog.MemFacts().AliasEdgesBySrc(raw.GetId()) {
					if edge == nil || ssadb.AliasEdgeKind(edge.EdgeKind) != ssadb.AliasEdgeIndirectStore {
						continue
					}
					traceAliasValue(edge.DstID)
					for _, sibling := range ssa.MemAliasSiblings(prog, edge.DstID) {
						traceAliasValue(sibling)
					}
				}
			}
		}
	}
	if len(vals) == 0 {
		return Values{v}
	}
	return vals
}

func (v *Value) getBottomUses(actx *AnalyzeContext, opt ...OperationOption) (result Values) {

	if v == nil {
		return nil
	}
	if actx == nil {
		actx = NewAnalyzeContext(opt...)
	}
	actx.depth++
	defer func() {
		actx.depth--
	}()
	actx.traceNodeVisit()

	// if not shadow value return i self
	v = actx.CovertShadowValue(v)

	if !actx.structAllowValue(v) {
		return Values{}
	}

	shouldExit, recoverStack := actx.check(v)

	defer recoverStack()
	defer func() {
		actx.SavePath(result)
	}()

	if shouldExit {
		return Values{v}
	}
	err := actx.hook(v)
	if err != nil {
		return Values{v}
	}
	if actx.isUntilNode(v) {
		return Values{v}
	}

	switch inst := v.GetSSAInst().(type) {
	case *ssa.LazyInstruction:
		new := v.NewValue(v.getValue())
		return new.getBottomUses(actx, opt...)
	case *ssa.Phi:
		return v.visitUserFallback(actx, opt...)
	case *ssa.Call:
		// A receiver may still reach the call, but only the explicit
		// snapshot can flow through to consumers of its return value.
		if id := inst.Binding[ssa.ModeledResultBinding]; id > 0 && id != inst.GetId() && !ValueCompare(v, actx.Self) {
			if prev := actx.nodeStack.PeekN(1); prev != nil && prev.GetId() != id {
				if value, ok := actx.getResolvedValue(inst, id); ok && value != nil {
					return nil
				}
			}
		}
		method, ok := actx.getResolvedValue(inst, inst.Method)
		if !ok || method == nil {
			log.Infof("fallback: (call instruction 's method/func is not *Function) unknown caller, ")
			return v.visitUserFallback(actx, opt...)
		}
		actx.pushCall(inst)
		// getRealMethod walks the call stack upwards (peekCall(1) is the call
		// that invoked the current function) to bind a Parameter/ParameterMember
		// callee to the function it actually receives at that site. That lookup
		// is only meaningful while the stack holds the current nest of entered
		// calls: without a matching pop, every sibling call left its frame
		// behind, so a later call in the same body saw an unrelated earlier
		// sibling as its "parent" and bound parameters to the wrong arguments.
		// Pop on every exit from this call's subtree -- all of them return from
		// this function -- so the stack mirrors the live nest.
		defer actx.popCall()
		//分析的当前值相同，说明进来就是当前值
		if ValueCompare(v, actx.Self) {
			log.Debugf("value analysis: (call instruction) caller is self")
			return v.visitUserFallback(actx, opt...)
		}
		existed := map[int64]struct{}{}
		var vals Values

		existed[actx.nodeStack.PeekN(1).GetId()] = struct{}{}

		var getRealMethod func(ssa.Value, int) ssa.Value
		getRealMethod = func(method ssa.Value, callIndex int) ssa.Value {
			if _, isFunction := ssa.ToFunction(method); isFunction {
				return method
			}
			_, isparam := ssa.ToParameter(method)
			_, isParameterMember := ssa.ToParameterMember(method)
			if !(isParameterMember || isparam) {
				return method
			}
			methodId := method.GetId()
			call := actx.peekCall(callIndex)
			if utils.IsNil(call) {
				return method
			}
			function, ok := actx.getResolvedValue(call, call.Method)
			if !ok {
				return method
			}
			toFunction, isFunction := ssa.ToFunction(function)
			if !isFunction {
				return method
			}
			var val int64
			for index, arg := range toFunction.Params {
				if index >= len(call.Args) {
					continue
				}
				if arg == methodId {
					val = call.Args[index]
				}
			}
			for index, arg := range toFunction.ParameterMembers {
				if index >= len(call.ArgMember) {
					continue
				}
				if arg == methodId {
					val = call.ArgMember[index]
				}
			}
			if val <= 0 {
				return method
			}
			valValue, ok := actx.getResolvedValue(call, val)
			if !ok {
				return method
			}
			return getRealMethod(valValue, callIndex+1)
		}
		real := getRealMethod(method, 1)

		fun, isFunc := ssa.ToFunction(real)
		if !isFunc && method.GetReference() != nil {
			fun, isFunc = ssa.ToFunction(method.GetReference())
		}

		// 如果 real 不是函数，检查是否是 FreeValue Parameter
		// TypeScript 等语言会将闭包捕获的外部函数表示为 FreeValue
		if !isFunc {
			if param, ok := ssa.ToParameter(real); ok && param.IsFreeValue {
				// FreeValue 的 GetDefault() 返回实际捕获的值
				if defaultVal := param.GetDefault(); !utils.IsNil(defaultVal) {
					fun, isFunc = ssa.ToFunction(defaultVal)
				}
			}
		}

		if isFunc {
			for index, arg := range inst.Args {
				if index >= len(fun.Params) {
					continue
				}
				_, ok := existed[arg]
				if !ok {
					continue
				}
				paramValue, ok := actx.getResolvedValue(fun, fun.Params[index])
				if !ok || paramValue == nil {
					continue
				}
				val := v.NewValue(paramValue)
				if val != nil {
					vals = append(vals, val.getBottomUses(actx, opt...)...)
				}
			}
			for index, arg := range inst.ArgMember {
				if index >= len(fun.ParameterMembers) {
					continue
				}
				_, ok := existed[arg]
				if !ok {
					continue
				}
				memberValue, ok := actx.getResolvedValue(fun, fun.ParameterMembers[index])
				if !ok || memberValue == nil {
					continue
				}
				val := v.NewValue(memberValue)
				if val != nil {
					vals = append(vals, val.getBottomUses(actx, opt...)...)
				}
			}
		}
		if len(vals) > 0 {
			return vals
		} else {
			return v.visitUserFallback(actx, opt...)
		}

	case *ssa.Return:
		var vals Values
		function := inst.GetFunc()
		if function == nil {
			log.Errorf("BUG: (return instruction 's function is nil)")
			return nil
		}
		call := actx.getLastCauseCall(BottomUseAnalysis)
		if call == nil {
			callee := v.NewValue(function)
			called := callee.GetCalledBy()
			for index, call := range called {
				if index > dataflowValueLimit {
					break
				}
				val := call.getBottomUses(actx, opt...)
				vals = append(vals, val...)
			}

			// called.ForEach(func(value *Value) {
			// 	vals = append(vals, value.getBottomUses(actx, opt...)...)
			// })
			return vals
		}
		// Re-enter via the result so users of the entire result and
		// individual projections can both be reached.
		return v.NewValue(call.getValue()).getBottomUses(actx, opt...)
	}
	return v.visitUserFallback(actx, opt...)
}

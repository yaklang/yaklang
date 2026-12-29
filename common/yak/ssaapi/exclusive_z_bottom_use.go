package ssaapi

import (
	"context"
	"slices"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func (v *Value) GetBottomUses(opt ...OperationOption) (ret Values) {
	var actx *AnalyzeContext
	defer func() {
		if r := recover(); r != nil {
			if r == errRecursiveDepth {
				actx.interrupted(DataflowVisitLimit)
				log.Warnf("Value GetBottomUses recursive call too deep, stop it: %s", v.String())
				ret = nil
				return
			}
			if r == context.Canceled || r == context.DeadlineExceeded {
				actx.interrupted(DataflowCancelled)
				log.Warnf("Value GetBottomUses context canceled, stop it: %s", v.String())
				ret = nil
				return
			}
			actx.interrupted(DataflowFailure)
			log.Errorf("Value GetBottomUses panic: %v", r)
			utils.PrintCurrentGoroutineRuntimeStack()
			ret = nil
		}
	}()
	actx = NewAnalyzeContext(opt...)
	actx.Self = v
	actx.direct = BottomUseAnalysis
	if actx.widen != nil {
		defer func() { lastWidenTrace.Store(actx.widen) }()
	}
	// Both endpoints of a bounded flow query must be reachable.
	if actx.HasUntilNode() && v != nil && v.IsCall() && actx.excludedByGuard(v.getValue()) {
		return nil
	}
	ret = v.getBottomUses(actx, opt...)
	if actx.HasUntilNode() {
		ret = actx.untilMatch
	}
	if ret.Count() > dataflowValueLimit {
		actx.interrupted(DataflowFanoutLimit)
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
	var sequence bool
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
			if actx.HasUntilNode() && v.ParentProgram != nil && v.ParentProgram.GetLanguage() == ssaconfig.SCALA {
				if root, _, ok := ssa.ReturnedSequence(v.getValue(), 0); ok {
					actx.foreachObjectStack(func(o, k, m *Value) bool {
						if !ssa.SameValue(root, o.getValue()) {
							return true
						}
						owner, source, sequence = o, m, true
						return false
					})
				}
			}
			if owner == nil {
				owner, source = v.returnedPointee(actx)
			}
			if owner == nil {
				if obj != nil && (obj.IsMake() || sequenceCall(obj.getValue()) || returnedInstance(obj.getValue())) && (obj.GetId() == ret.Results[0] || input.IsCall()) {
					owner, source = obj, member
				} else if actx.HasUntilNode() {
					match := ssa.CommonPhiInput(input.getValue())
					if input.IsCall() && member != nil && member.IsParameterMember() {
						match = member.getValue()
					}
					if actual := actx.returnedArgument(match, v); actual != nil {
						if obj != nil && member != nil && obj.GetId() == match.GetId() && obj.IsParameter() {
							owner, source = obj, member
						}
						actx.foreachObjectStack(func(o, k, m *Value) bool {
							if o.GetId() != actual.GetId() {
								return true
							}
							owner, source = o, m
							return false
						})
					}
				}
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
	// A read before a later store still uses the returned member.
	// Following the final concrete store instead both loses that read and
	// invents a dependency of the replacement on the previous field.
	var pairs []ssa.MemberPair
	reads := (v.IsCall() || v.IsSideEffect() || v.IsUndefined() && !v.isAggregateCopy()) && multi == nil && actx.HasUntilNode()
	if reads {
		pairs = ssa.GetMemberPairs(v.getValue())
	} else {
		pairs = ssa.GetLastWinsMemberPairs(v.getValue())
	}
	for _, pair := range pairs {
		if reads && (!isReturnFieldRead(v.GetId(), pair.Member) || callableMemberValue(v.NewValue(pair.Member))) {
			continue
		}
		if multi != nil {
			if slot, ok := v.returnSlot(pair.Key, len(multi.Results)); ok && multi.Results[slot] != source.GetId() {
				continue
			}
		} else if sequence {
			if selected := v.returnedSequenceElement(owner.getValue(), pair.Key); selected != nil && selected.GetId() != source.GetId() {
				continue
			}
		} else if selected, ok := v.returnedMember(owner.getValue(), pair.Key); ok && selected.GetId() != source.GetId() {
			continue
		}
		m := v.NewValue(pair.Member)
		if m != nil && m.IsObject() {
			if reads && owner != nil && v.ParentProgram != nil && v.ParentProgram.GetLanguage() == ssaconfig.GO && ssa.GetKeyString(pair.Key) == "@value" {
				// An implicit dereference keeps the current record; it does not
				// consume the next field, even when that field is itself a record.
				m.SetContextValue(ANALYZE_RUNTIME_CTX_BOTTOMUSE_RETURNED_MEMBER, owner)
			} else if source.IsMake() || source.isAggregateCopy() {
				m.SetContextValue(ANALYZE_RUNTIME_CTX_BOTTOMUSE_RETURNED_MEMBER, source)
			}
		}
		if err := actx.pushObject(v, v.NewValue(pair.Key), m); err == nil {
			vals = append(vals, m.getBottomUses(actx, opt...)...)
			actx.popObject()
		}
	}
	return vals, true
}

// A field reaching a return may hold a formal, an expression, or a
// nested allocation. Preserve its key when passing the result onwards.
// For a direct formal the caller's argument supplies the concrete value.
func (v *Value) pushReturnedSlot(a *AnalyzeContext, obj, key, member *Value) bool {
	if !a.HasUntilNode() || obj == nil || key == nil || member == nil || key.GetConst() == nil || !a.returnedRecord(v.GetId(), obj, 0) {
		return false
	}
	selected := member
	if p, ok := ssa.ToParameter(member.getValue()); ok && !p.IsFreeValue && p.GetFunc() != nil {
		call, ok := ssa.ToCall(v.getValue())
		index := p.FormalParameterIndex
		if ok && p.GetFunc().GetId() == call.Method && index >= 0 && index < len(call.Args) && index < len(p.GetFunc().Params) && p.GetFunc().Params[index] == p.GetId() {
			if actual, ok := a.getResolvedValue(call, call.Args[index]); ok && actual != nil {
				selected = v.NewValue(actual)
			}
		}
	}
	return a.pushObject(v, key, selected) == nil
}

// A store to a fresh record may reach an earlier read, even if a later
// assignment replaces the same slot. Check that slot at the return edge
// only. Keep unresolved keys, branch merges, and distinct return sites.
func (v *Value) overwrittenReturnField(user *Value, a *AnalyzeContext) bool {
	if !a.HasUntilNode() || !v.IsMake() || !isRecordInstance(v) {
		return false
	}
	obj, key, member := a.getCurrentObject()
	if obj == nil || member == nil || key == nil || key.GetConst() == nil || obj.GetId() != v.GetId() {
		return false
	}
	ret, ok := ssa.ToReturn(user.getValue())
	if !ok || len(ret.Results) != 1 || ret.Results[0] != v.GetId() {
		return false
	}
	fn := ret.GetFunc()
	if fn == nil || len(fn.Return) != 1 || fn.Return[0] != ret.GetId() {
		return false
	}
	active, ok := ssa.GetLatestMemberByKey(v.getValue(), key.getValue())
	if !ok || active.GetId() == member.GetId() {
		return false
	}
	switch active.GetOpcode() {
	case ssa.SSAOpcodeConstInst, ssa.SSAOpcodeParameter:
		return true
	}
	return false
}

func isReturnFieldRead(call int64, field ssa.Value) bool {
	if u, ok := ssa.ToUndefined(field); ok {
		return u.Kind == ssa.UndefinedMemberValid || u.Kind == ssa.UndefinedMemberInValid
	}
	se, ok := ssa.ToSideEffect(field)
	return ok && se.CallSite == call
}

// A returned field store is reachable both as a member and as a direct
// user of the call. Apply the same selection to the direct call edge,
// including when a wrapper returns the result of another call.
func (v *Value) unrelatedReturnedStore(user *Value, actx *AnalyzeContext) bool {
	if prev := actx.nodeStack.PeekN(1); prev == nil || !prev.IsReturn() {
		return false
	}
	owner, _, source := actx.getCurrentObject()
	if owner == nil || !owner.IsMake() && !sequenceCall(owner.getValue()) && !returnedInstance(owner.getValue()) || source == nil {
		return false
	}
	mismatch := false
	for _, pair := range ssa.GetObjectKeyPairs(user.getValue()) {
		if pair.Object == nil || pair.Object.GetId() != v.GetId() {
			continue
		}
		selected, known := v.returnedMember(owner.getValue(), pair.Key)
		if !known || selected.GetId() == source.GetId() {
			return false
		}
		mismatch = true
	}
	return mismatch
}

func isProjectedReceiver(v *Value) bool {
	if v == nil || !v.IsCall() {
		return false
	}
	c, ok := ssa.ToCall(v.getValue())
	return ok && c.Binding[ssa.ProjectedReceiverBinding] > 0
}

func (v *Value) isAggregateCopy() bool {
	if !v.IsUndefined() {
		return false
	}
	obj, ok := ssa.ToUndefined(v.getValue())
	return ok && obj.Kind == ssa.UndefinedAggregateCopy
}

func (v *Value) projectedReceiverWrite(member *Value) bool {
	if member == nil || (!v.IsUndefined() && !v.IsCall()) {
		return false
	}
	effect, ok := ssa.ToSideEffect(member.getValue())
	if !ok {
		return false
	}
	if v.IsCall() {
		// An initializer can write a field of the result at the same call
		// site. A later write to that field does not read the initializer.
		return effect.CallSite == v.GetId()
	}
	raw, _ := effect.GetValueById(effect.CallSite)
	call, ok := ssa.ToCall(raw)
	return ok && call.Binding[ssa.ProjectedReceiverBinding] == v.GetId()
}

func (v *Value) receivedElement(prev *Value) bool {
	if prev == nil {
		return false
	}
	if v.GetTypeKind() == ssa.MapTypeKind && (prev.IsCall() || prev.IsMake()) {
		if call, ok := ssa.ToCall(v.getValue()); ok && slices.Contains(call.Args, prev.GetId()) {
			for _, member := range call.GetMemberPairs() {
				if ssa.IsMapEntryKey(member.Key) {
					return true
				}
			}
		}
	}
	if !prev.IsMember() {
		return false
	}
	for _, pair := range ssa.GetObjectKeyPairs(prev.getValue()) {
		if pair.Object != nil && pair.Object.GetId() == v.GetId() && pair.Key != nil && pair.Key.GetOpcode() == ssa.SSAOpcodeConstInst {
			return true
		}
	}
	return false
}

// A callee's write is shared by all its callers in the IR. When following
// an argument, only return to the effect instantiated at the active site.
func (v *Value) skipSiblingWrite(user *Value, actx *AnalyzeContext) bool {
	effect, ok := ssa.ToSideEffect(user.getValue())
	if !ok {
		return false
	}
	if effect.CallSite == v.GetId() && actx.HasUntilNode() {
		// A call owns both the result and any side effects, but a
		// constant write is independent of the call arguments.
		if effect.Value != v.GetId() && !ValueCompare(v, actx.Self) {
			if value, found := actx.getResolvedValue(effect, effect.Value); found && ssa.IsConstInst(value) {
				return true
			}
		}
		if !ValueCompare(v, actx.Self) && effect.Value != v.GetId() && isProjectedReceiver(v) {
			return true
		}
		if prev := actx.nodeStack.PeekN(1); prev != nil && prev.IsReturn() && effect.Value != v.GetId() && (effect.IsPackageWrite() || ssa.IsMapEntryKey(ssa.GetLatestKey(effect)) || v.formalFieldWrite(effect, actx)) {
			// A method can return the old value while storing a different one.
			// The write has its own data edge from the replacement value.
			return true
		}
		return v.unrelatedReturnedStore(user, actx)
	}
	if effect.Value != v.GetId() {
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
	if hasOther && slices.Contains(other.Args, v.GetId()) && v.getValue().GetFunc() == other.GetFunc() {
		return false
	}
	return hasCurrent && hasOther && current.Method == other.Method
}

// SetDefault records both a direct use and a pointer to the formal. Following
// that pointer's users directly bypasses argument binding, even at calls that
// override the default. Retain unrelated pointers and ordinary lexical free-value edges.
func (v *Value) bottomUseUsers() Values {
	users := v.GetUsers()
	for _, u := range users {
		if !u.isFormalOrFree() || !v.isDeclaredDefaultFor(u.getValue()) {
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

func (v *Value) isFormalOrFree() bool {
	switch v.getOpcode() {
	case ssa.SSAOpcodeParameter, ssa.SSAOpcodeFreeValue:
		return true
	}
	return false
}

// Go closures and Lua upvalues use lexical cells at invocation. The
// initial value is a fallback, as for an explicit reference capture.
// A Java factory captures the actual argument at creation. A default
// edge to the formal would leak other invocations into every object.
func boundAtInvocation(p *ssa.Parameter) bool {
	if p.IsFreeValue && p.GetProgram() != nil && p.GetProgram().Language == ssaconfig.JAVA {
		if arg, ok := ssa.ToParameter(p.GetDefault()); ok && !arg.IsFreeValue {
			return true
		}
	}
	return p.IsPackageInput() || p.IsReferenceCapture() || p.IsFreeValue && p.GetProgram() != nil && (p.GetProgram().Language == ssaconfig.LUA || p.GetProgram().Language == ssaconfig.GO)
}

func (v *Value) isDeclaredDefaultFor(value ssa.Value) bool {
	p, ok := ssa.ToParameter(value)
	if !ok || p.IsFreeValue && !boundAtInvocation(p) {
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
	if !ok || (!p.IsFreeValue && !p.IsPackageInput() && p.FormalParameterIndex < 0) || !v.isDeclaredDefaultFor(p) || p.GetFunc() == nil {
		return nil, false
	}
	calls := v.NewValue(p.GetFunc()).GetCalledBy()
	if len(calls) == 0 {
		return nil, false
	}
	var uses Values
	for index, site := range calls {
		if index >= dataflowValueLimit {
			actx.interrupted(DataflowFanoutLimit)
			break
		}
		if actx.reachedDepthLimited {
			break
		}
		call, ok := ssa.ToCall(site.getValue())
		if !ok {
			continue
		}
		if boundAtInvocation(p) {
			// The declaration is a fallback. A write before a specific
			// invocation supersedes it at that site only.
			if id := call.Binding[p.GetName()]; id > 0 {
				if id != v.GetId() || actx.replacedCapture(call, p) {
					continue
				}
				// When the receiver has an explicit user edge, that call supplies
				// the invocation's field projection. A second entry through the
				// declaration would join all fields before seeing that snapshot.
				if actx.HasUntilNode() && (v.IsMake() || v.isFormalOrFree()) && len(call.ArgMember) > 0 && ssa.HasUserID(v.getValue(), call.GetId()) {
					continue
				}
			}
		} else if p.FormalParameterIndex < len(call.Args) {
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
		if actx.HasUntilNode() && !ValueCompare(v, actx.Self) && isProjectedReceiver(v) {
			goto users
		}
		if projected, ok := v.projectedUsers(actx, opt...); ok {
			vals = append(vals, projected...)
			goto users
		}
		// Collection factories are both the users of their arguments and
		// the owners of the resulting elements. The direct user edge must
		// not re-enter every sibling after walking the element's member edge.
		// Keep whole-container users below, including return statements.
		if actx.HasUntilNode() && v.IsCall() && isCollectionLikeValue(v) && v.receivedElement(actx.nodeStack.PeekN(1)) {
			goto users
		}
		if obj != nil && obj.GetId() == v.GetId() {
			// Resolved map reads already use the live definition directly.
			// The ownership edge must not connect independent writes.
			if actx.HasUntilNode() && key != nil && ssa.IsMapEntryKey(key.getValue()) {
				goto users
			}
			vals = append(vals, v.indexedUses(actx, key, member, opt...)...)
			if matched := resolveKeyedMembers(v, key); len(matched) > 0 {
				for _, m := range matched {
					if utils.IsNil(m) || ValueCompare(m, member) {
						continue
					}
					if actx.HasUntilNode() && (v.distinctFormal(m, actx) || member != nil && v.distinctFormal(member, actx)) {
						continue
					}
					if actx.HasUntilNode() && member != nil && key.GetConst() != nil && returnedInstance(v.getValue()) && !isReturnFieldRead(v.GetId(), member.getValue()) {
						continue
					}
					if actx.HasUntilNode() && member != nil && key.GetConst() != nil && !isReturnFieldRead(v.GetId(), member.getValue()) {
						// An explicit write does not feed the initial projection or a
						// different store to this field. Uses of its SSA value (including
						// a read before a later overwrite) are followed via user edges.
						goResult := v.ParentProgram != nil && v.ParentProgram.GetLanguage() == ssaconfig.GO && (v.IsCall() || v.IsUndefined())
						if goResult && isRecordInstance(v) || (v.isAggregateCopy() || goResult) && isReturnFieldRead(v.GetId(), m.getValue()) {
							continue
						}
					}
					// Two concrete stores to one slot are independent. A
					// later replacement is not a use of the previous value.
					if actx.HasUntilNode() && member != nil && (v.IsParameter() || v.IsParameterMember()) && isRecordInstance(v) && (!m.IsParameterMember() || !member.IsParameterMember()) {
						continue
					}
					if actx.HasUntilNode() && member != nil && !member.IsParameterMember() && isPointerParameter(v) {
						continue
					}
					// A constructor's initial missing field is also an input to
					// its call. Later writes cannot supply that earlier argument.
					if actx.HasUntilNode() && v.IsMake() && isRecordInstance(v) && v.GetTypeKind() == ssa.ObjectTypeKind && key.GetConst() != nil && m.IsUndefined() && member != nil && !member.IsUndefined() {
						continue
					}
					if (v.IsMake() || actx.HasUntilNode() && (v.projectedReceiverWrite(member) || v.isAggregateCopy())) && key.GetConst() != nil && !m.IsUndefined() && (isCollectionLikeValue(v) || actx.HasUntilNode() && isRecordInstance(v)) {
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
				if actx.HasUntilNode() && v.IsUndefined() && v.ParentProgram != nil && v.ParentProgram.GetLanguage() == ssaconfig.GO && literalFieldStore(value.getValue()) && !ValueCompare(v, actx.Self) {
					return
				}
				if callableMemberValue(value) || actx.HasUntilNode() && isPointerParameter(v) && !value.IsParameterMember() {
					return
				}
				if actx.HasUntilNode() && (v.IsParameter() || v.IsParameterMember()) && literalFieldStore(value.getValue()) {
					// Traversing an object's fields can reach a new constant
					// written inside the callee. Its owning object is not its input.
					return
				}
				// A store from a different formal is not a read of
				// this record. The stored value has its own incoming edge.
				if actx.HasUntilNode() && v.distinctFormal(value, actx) {
					return
				}
				if actx.excludesOldPointee(value) || actx.excludesCapturedField(value) || actx.excludesVariadicMember(value) {
					return
				}
				walked++
				if err := actx.pushObject(v, value.GetKey(), value); err != nil {
					return
				}
				vals = append(vals, value.getBottomUses(actx, opt...)...)
				actx.popObject()
			})
			actx.traceObjectExpansion(walked)
		}
	}
users:
	var visitedSequences map[int64]bool
	if v.IsMember() {
		visit := func(currentObject, currentKey *Value) {
			if currentObject == nil || currentKey == nil {
				return
			}
			exist := false
			actx.foreachObjectStack(func(obj *Value, key *Value, value *Value) bool {
				if currentObject.GetId() == obj.GetId() && key.GetId() == currentKey.GetId() {
					exist = true
					return false
				}
				return true
			})
			if !exist && actx.pushObject(currentObject, currentKey, v) == nil {
				if actx.HasUntilNode() && sequenceCall(currentObject.getValue()) && currentKey.GetConst() != nil {
					if visitedSequences == nil {
						visitedSequences = make(map[int64]bool)
					}
					visitedSequences[currentObject.GetId()] = true
				}
				vals = append(vals, currentObject.getBottomUses(actx, opt...)...)
				actx.popObject()
			}
		}
		visit(v.GetObject(), v.GetKey())
		if actx.HasUntilNode() {
			pairs := ssa.GetObjectKeyPairs(v.getValue())
			for i := len(pairs) - 2; i >= 0; i-- {
				if actx.foundAllSymbols() || actx.reachedDepthLimited {
					break
				}
				p := pairs[i]
				if p.Object == nil || p.Key == nil || !ssa.IsConstInst(p.Key) {
					continue
				}
				if _, ok := ssa.ToMake(p.Object); !ok && !sequenceCall(p.Object) {
					continue
				}
				if active, ok := ssa.GetLatestMemberByKey(p.Object, p.Key); !ok || active.GetId() != v.GetId() {
					continue
				}
				visit(v.NewValue(p.Object), v.NewValue(p.Key))
			}
		}
	}
	users := v.bottomUseUsers()
	actx.traceUserFanout(len(users))
	var entered map[scalarInvocation]struct{}
	users.ForEach(func(value *Value) {
		if actx.foundAllSymbols() || len(users) > 1 && v.repeatedVoidCall(value, actx, &entered) {
			return
		}
		// A collection factory consumes the element both as a positional
		// member and as a call argument. Re-entering it on the second edge
		// loses the selected slot as soon as the collection is returned.
		if visitedSequences[value.GetId()] {
			return
		}
		// Keep a forward source search on the same feasible branch as the
		// reverse search. Test the incoming edge before visiting the join so
		// a rejected input cannot consume the other input's visit.
		if actx.skipPhiUse(v, value) {
			return
		}
		if value.IsReturn() && v.overwrittenReturnField(value, actx) {
			return
		}
		if value.IsSideEffect() && v.skipSiblingWrite(value, actx) {
			return
		}
		if actx.HasUntilNode() && value.IsSideEffect() && value.IsObject() {
			effect, _ := ssa.ToSideEffect(value.getValue())
			if effect != nil && effect.Value > 0 {
				actx.foreachObjectStack(func(o, k, m *Value) bool {
					if o == nil || !o.IsMake() || o.GetId() != effect.Value || k == nil || k.GetConst() == nil {
						return true
					}
					value.SetContextValue(ANALYZE_RUNTIME_CTX_BOTTOMUSE_RETURNED_MEMBER, o)
					return false
				})
			}
		}
		if value.isFormalOrFree() {
			if uses, handled := v.defaultArgumentUses(value, actx, opt...); handled {
				vals = append(vals, uses...)
				return
			}
		}
		// Only a call consuming this record as an actual needs the
		// caller's object identity. A second return and concrete stores
		// must retain the original object and its projected field.
		if value.IsCall() && v.IsCall() {
			obj, key, member := actx.getCurrentObject()
			if v.pushReturnedSlot(actx, obj, key, member) {
				defer actx.popObject()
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
	if actx.foundAllSymbols() {
		return nil
	}
	actx.depth++
	defer func() {
		actx.depth--
	}()
	for {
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

		// A call on an excluded path must not enter its callee. In
		// particular, the recursive step cannot run in the base case.
		if v.IsCall() && actx.HasUntilNode() && supportsLiteralControl(v.getValue().GetProgram()) && actx.excludedByGuard(v.getValue()) {
			return Values{v}
		}
		if next, values, ok := actx.linearCall(v, opt...); ok {
			if next == nil {
				return values
			}
			v = next
			continue
		}
		if actx.tracedReturn(v) {
			return Values{v}
		}
		if next, restore := actx.scalarUseStep(v); next != nil {
			// A value whose only use is excluded (e.g. by a branch guard)
			// is a leaf, not an unresolved argument. Preserve the fallback
			// result so its caller cannot follow the unrelated call result.
			if !v.IsReturn() && (!v.IsCall() || ValueCompare(v, actx.Self)) {
				defer func(leaf *Value) {
					if len(result) == 0 {
						result = Values{leaf}
					}
				}(v)
			}
			if restore != nil {
				defer restore()
			}
			v = next
			continue
		}
		if parent := actx.containerParent(v); parent != nil {
			defer actx.popObject()
			v = parent
			continue
		}
		next := actx.linearPhiUse(v, opt...)
		if next == nil {
			if actx.walkScalarRegion(v, opt...) {
				return Values{v}
			}
			break
		}
		v = next
	}
	switch inst := v.GetSSAInst().(type) {
	case *ssa.LazyInstruction:
		new := v.NewValue(v.getValue())
		return new.getBottomUses(actx, opt...)
	case *ssa.Phi:
		return v.visitUserFallback(actx, opt...)
	case *ssa.Call:
		// A fully projected store cannot carry prior contents into the
		// callee. Matching the call itself was handled before user traversal.
		if id := inst.Binding[ssa.WriteOnlyReceiverBinding]; id > 0 && actx.HasUntilNode() && !ValueCompare(v, actx.Self) {
			if prev := actx.nodeStack.PeekN(1); prev != nil && prev.GetId() == id {
				return nil
			}
		}
		// A receiver may still reach the call, but only the explicit
		// snapshot can flow through to consumers of its return value.
		if id := inst.Binding[ssa.ModeledResultBinding]; id > 0 && id != inst.GetId() && !ValueCompare(v, actx.Self) {
			if prev := actx.nodeStack.PeekN(1); prev != nil && prev.GetId() == id {
				return v.visitUserFallback(actx, opt...)
			} else if prev != nil {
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
		prev := actx.getLastRecursiveNode()
		if prev == nil {
			return v.visitUserFallback(actx, opt...)
		}
		incoming := prev.GetId()
		var vals Values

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
			// Match the reverse walk: a captured callable can be rebound
			// between declaration and this particular invocation.
			if p, ok := ssa.ToParameter(method); ok && p.IsFreeValue && actx.HasUntilNode() {
				if bound := actx.boundCallable(p, call); !utils.IsNil(bound) && bound.GetId() != methodId {
					return bound
				}
			}
			function, ok := actx.getResolvedValue(call, call.Method)
			if !ok {
				return method
			}
			toFunction := actx.lexicalFunction(function)
			if toFunction == nil {
				return method
			}
			var val int64
			for index, arg := range toFunction.Params {
				if index >= len(call.Args) {
					continue
				}
				if arg == methodId {
					val = call.Args[index]
					if target := call.Binding[ssa.CallableArgumentBinding(index)]; target > 0 {
						val = target
					}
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
		// A search can start in the middle of a callback's caller. With
		// no incoming frame use the same unique target as reverse analysis.
		if !isFunc && actx.HasUntilNode() && actx.getLastCauseCall(BottomUseAnalysis) == nil && real.GetId() == method.GetId() {
			if p, ok := ssa.ToParameter(real); ok && !p.IsFreeValue {
				if target, _ := actx.uniqueCallableArgument(p); target != nil && target.GetId() != p.GetFunc().GetId() {
					fun, isFunc = target, true
				}
			}
		}
		if !isFunc && method.GetReference() != nil {
			fun, isFunc = ssa.ToFunction(method.GetReference())
		}

		// 如果 real 不是函数，检查是否是 FreeValue Parameter
		// TypeScript 等语言会将闭包捕获的外部函数表示为 FreeValue
		if !isFunc {
			fun = actx.knownCallable(real)
			isFunc = fun != nil
		}
		if isFunc {
			if uses, solved := actx.recursiveReadUse(v, inst, incoming, opt...); solved {
				return uses
			}
			var handled bool
			vals, handled = v.callArgumentUses(actx, inst, fun, incoming, false, opt...)
			if !inst.IsNonVirtual && actx.HasUntilNode() {
				for _, target := range virtualImplementations(fun) {
					if actx.reachedDepthLimited {
						break
					}
					extra, bound := v.callArgumentUses(actx, inst, target, incoming, true, opt...)
					vals = append(vals, extra...)
					handled = handled || bound
				}
			}
			if handled {
				return vals
			}
		}
		if len(vals) > 0 {
			return vals
		} else {
			return v.visitUserFallback(actx, opt...)
		}

	case *ssa.Return:
		if actx.excludedByGuard(inst) {
			return nil
		}
		var vals Values
		function := inst.GetFunc()
		if function == nil {
			log.Errorf("BUG: (return instruction 's function is nil)")
			return nil
		}
		call := actx.getLastCauseCall(BottomUseAnalysis)
		edge := actx.crossProcessStack.Peek()
		viaCapture := false
		// A package initializer can feed a getter's return directly. The
		// producer did not invoke this function. Resume the actual callers.
		if call != nil && edge.fromID == call.GetId() && edge.toID == inst.GetId() && len(inst.Results) == 1 && inst.Results[0] == call.GetId() && call.getValue().GetFunc() != function {
			call = nil
		}
		if call != nil && edge.toFunc == function.GetId() && edge.fromID == call.GetId() {
			if param, ok := function.GetValueById(edge.toID); ok {
				if effect, ok := ssa.ToSideEffect(param); ok && effect.Value == call.GetId() && effect.CallSite != call.GetId() {
					// A call stored by a closure produced the written value;
					// it did not invoke the function containing the write.
					call = nil
				} else if p, ok := ssa.ToParameter(param); ok && (p.IsFreeValue || p.IsPackageInput()) {
					// A captured value may be produced by a call. Only a call that
					// entered this closure can supply the return continuation.
					active := actx.peekCall(0)
					if active == nil || active.GetId() != call.GetId() {
						call = nil
					} else {
						viaCapture = true
					}
				}
			}
		}
		if call == nil {
			callee := v.NewValue(function)
			called := callee.GetCalledBy()
			for index, call := range called {
				if index > dataflowValueLimit {
					actx.interrupted(DataflowFanoutLimit)
					break
				}
				val := call.getBottomUses(actx, opt...)
				vals = append(vals, val...)
			}

			return vals
		}
		if actx.HasUntilNode() && isProjectedReceiver(call) {
			obj, _, member := actx.getCurrentObject()
			if obj != nil && member != nil && len(inst.Results) == 1 {
				projected, _ := ssa.ToCall(call.getValue())
				if projected.Binding[ssa.ProjectedReceiverBinding] == obj.GetId() {
					if raw, ok := actx.getResolvedValue(inst, inst.Results[0]); ok {
						if cast, ok := ssa.ToTypeCast(raw); ok {
							source, _ := actx.getResolvedValue(cast, cast.Value)
							if param, ok := ssa.ToParameter(source); ok && !param.IsFreeValue {
								i := param.FormalParameterIndex
								if i >= 0 && i < len(projected.Args) && projected.Args[i] == obj.GetId() {
									return Values{v}
								}
							}
						}
					}
				}
				if inst.Results[0] == obj.GetId() {
					if obj.GetId() == projected.Binding[ssa.ProjectedReceiverBinding] || obj.IsParameter() && len(function.Params) > 0 && obj.GetId() == function.Params[0] {
						return Values{v}
					}
				}
			}
		}
		// Resume the caller's uses. A new descent from the return to the
		// call would leave the return as the cause of the next frame, so a
		// second return could fan out to unrelated invocations.
		if edge.fromID == call.GetId() && edge.toFunc == function.GetId() && (viaCapture || enteredThroughParameter(function, edge.toID)) {
			if t := actx.transfer; t != nil && t.site == call.GetId() && t.callee == function.GetId() {
				t.exits = append(t.exits, v)
				return Values{v}
			}
			// Keep the return directly below its call for slot selection.
			defer actx.suspendCallFrame()()
			actx.pushNode(call)
			defer actx.popNode()
			if active := actx.peekCall(0); active != nil && active.GetId() == call.GetId() {
				actx.popCall()
				defer actx.pushCall(active)
			}
			return call.visitUserFallback(actx, opt...)
		}
		return v.NewValue(call.getValue()).getBottomUses(actx, opt...)
	}
	return v.visitUserFallback(actx, opt...)
}

// A packed positional vector carries the actual value for each parameter
// member. Passing a field as argument zero does not pass the whole vector.
// Preserve direct uses of the list and keep each projection on its own slot.
func (v *Value) packedArgumentUses(call *ssa.Call, fn *ssa.Function, arg int64, ctx *AnalyzeContext, opt ...OperationOption) (Values, bool) {
	if len(fn.Params) == 0 || call.IsEllipsis {
		return nil, false
	}
	last := len(fn.Params) - 1
	vec, ok := call.PackedVariadic(last)
	if !ok {
		return nil, false
	}
	if _, ok := ssa.ToMake(vec); !ok {
		return nil, false
	}
	if slices.Index(call.Args, arg) < last {
		return nil, false
	}
	var uses Values
	for _, id := range fn.ParameterMembers {
		member, _ := ctx.getResolvedValue(fn, id)
		pm, ok := ssa.ToParameterMember(member)
		if !ok || pm.MemberCallKind != ssa.ParameterMemberCall || pm.MemberCallObjectIndex != last {
			continue
		}
		if actual, ok := pm.GetActualCallParam(call); ok && !utils.IsNil(actual) && actual.GetId() == arg {
			uses = append(uses, v.NewValue(pm).getBottomUses(ctx, opt...)...)
		}
	}
	if param, ok := ctx.getResolvedValue(fn, fn.Params[last]); ok && param.HasUsers() {
		uses = append(uses, v.NewValue(param).getBottomUses(ctx, opt...)...)
	}
	if len(uses) == 0 {
		return Values{v}, true
	}
	return uses, true
}

// A captured free value may also have a call as its producer. That call
// is not an invocation of this function.
func enteredThroughParameter(fn *ssa.Function, id int64) bool {
	v, ok := fn.GetValueById(id)
	if !ok {
		return false
	}
	if p, ok := ssa.ToParameter(v); ok {
		return !p.IsFreeValue
	}
	pm, ok := ssa.ToParameterMember(v)
	return ok && pm.MemberCallKind == ssa.ParameterMemberCall
}

func isPointerParameter(v *Value) bool {
	return v != nil && v.IsParameter() && v.GetTypeKind() == ssa.PointerKind
}

// For &record.field and nested projections, the selected member can be
// several levels down in the object stack. Only narrow at a concrete slot
// when all formal member reads have a corresponding caller-side snapshot.
func referencedSlot(ctx *AnalyzeContext, call *ssa.Call, fn *ssa.Function, arg int64, param ssa.Value) int64 {
	if !ctx.HasUntilNode() || ctx.CurrentObjectStack() == nil || len(fn.Blocks) == 0 {
		return 0
	}
	var selected int64
	ctx.foreachObjectStack(func(obj, key, member *Value) bool {
		if obj == nil || obj.GetId() != arg || key == nil || member == nil {
			return true
		}
		if ssa.IsMapEntryKey(key.getValue()) || isProjectedReceiver(obj) && key.GetConst() != nil {
			if !ssa.MapParameterUsesOnlySlots(param) {
				return true
			}
		} else {
			if len(call.ArgMember) != len(fn.ParameterMembers) || key.GetConst() == nil {
				return true
			}
			if !isRecordInstance(obj) && !isCollectionLikeValue(obj) {
				return true
			}
			// For a receiver passed on to a sibling method the formal
			// is the next call's actual. Only forward a concrete slot
			// when the corresponding read is present in the snapshot.
			if obj.IsParameter() {
				if !member.IsParameterMember() || !slices.Contains(call.ArgMember, member.GetId()) {
					return true
				}
			} else if !obj.IsMake() && !obj.IsCall() {
				return true
			}
			if param.HasUsers() && (len(fn.ParameterMembers) == 0 || !ssa.MapParameterUsesOnlySlots(param)) {
				return true
			}
		}
		// A dereferenced pointer may itself point to an aggregate.
		// The inner payload is not necessarily a second member of this
		// call. Its first projection may simply be forwarded to another call.
		if obj.GetTypeKind() == ssa.PointerKind && key.GetConstValue() == "@value" {
			if pm, ok := ssa.ToParameterMember(param); ok && pm.IsPointeeRead() && !pm.IsObject() && !slices.Contains(call.ArgMember, member.GetId()) {
				return true
			}
		}
		selected = member.GetId()
		return false
	})
	return selected
}

// Carry a concrete caller field across an intermediate record parameter.
// The callee may also forward the whole record to a second method before
// the second method has a member snapshot of its own.
func (v *Value) forwardedObjectUses(a *AnalyzeContext, arg int64, target ssa.Value, opt ...OperationOption) (Values, bool) {
	if !a.HasUntilNode() || a.CurrentObjectStack() == nil || !target.IsObject() {
		return nil, false
	}
	param := v.NewValue(target)
	if param.GetTypeKind() != ssa.StructTypeKind && param.GetTypeKind() != ssa.PointerKind && param.GetTypeKind() != ssa.AnyTypeKind {
		return nil, false
	}
	var owner, key, member *Value
	a.foreachObjectStack(func(o, k, m *Value) bool {
		if o == nil || o.GetId() != arg || k == nil || m == nil || k.GetConst() == nil || !(isRecordInstance(o) || isCollectionLikeValue(o) || o.isFormalOrFree() || o.IsParameterMember()) {
			return true
		}
		if o.GetTypeKind() == ssa.PointerKind && k.GetConstValue() == "@value" {
			arg = m.GetId()
			return true
		}
		owner, key, member = o, k, m
		return false
	})
	if key == nil || (!target.HasUsers() && owner.IsMake()) || a.pushObject(param, key, member) != nil {
		return nil, false
	}
	defer a.popObject()
	return param.getBottomUses(a, opt...), true
}

func (v *Value) callArgumentUses(actx *AnalyzeContext, inst *ssa.Call, fun *ssa.Function, incoming int64, dynamic bool, opt ...OperationOption) (Values, bool) {
	var vals Values
	if inst.Binding[ssa.VariadicArgsBinding] > 0 {
		if uses, handled := v.packedArgumentUses(inst, fun, incoming, actx, opt...); handled {
			return uses, true
		}
	}
	// Captures are inputs to the corresponding free parameter. They
	// need not be used by the body, and are not implicit return values.
	boundInput := false
	if actx.HasUntilNode() && len(inst.Binding) != 0 {
		// Treat the field snapshots for captured and package variables
		// like those for explicit arguments. Re-entering with the whole
		// record would let a sibling flow to the selected field.
		visitBinding := func(value ssa.Value) {
			boundInput = true
			if actx.hasFieldSnapshot(inst, fun, incoming, value) {
				return
			}
			if uses, ok := v.forwardedObjectUses(actx, incoming, value, opt...); ok {
				vals = append(vals, uses...)
				return
			}
			vals = append(vals, v.NewValue(value).getBottomUses(actx, opt...)...)
		}
		for _, key := range utils.GetSortedMapKeys(fun.PackageInputs) {
			if inst.Binding[key] != incoming {
				continue
			}
			if value, ok := actx.getResolvedValue(fun, fun.PackageInputs[key]); ok && value != nil {
				visitBinding(value)
			}
		}
		for _, id := range fun.FreeValues {
			value, ok := actx.getResolvedValue(fun, id)
			if !ok || value == nil || inst.Binding[value.GetName()] != incoming {
				continue
			}
			if actx.replacedCapture(inst, value) {
				boundInput = true
				continue
			}
			visitBinding(value)
		}
	}
	var projected int64
	late := dynamic || len(inst.ArgMember) != len(fun.ParameterMembers)
	for index, arg := range inst.Args {
		if incoming != arg && (len(inst.Binding) == 0 || inst.Binding[ssa.ChannelReceiveBinding(index)] != incoming) {
			continue
		}
		if index >= len(fun.Params) {
			// All values in the tail map to one variadic formal.
			// Fixed member projections are filtered on entry. An unread argument must not fall through
			// to the users of a constant result.
			index = fun.VariadicParameterIndex()
			if index < 0 || len(fun.Return) == 0 {
				continue
			}
		}
		paramValue, ok := actx.getResolvedValue(fun, fun.Params[index])
		if !ok || paramValue == nil {
			continue
		}
		if index == fun.VariadicParameterIndex() && !inst.IsEllipsis && len(fun.ParameterMembers) > 0 {
			// No matching constant index is a definite miss. Falling
			// back to the call's users would leak across sibling slots.
			boundInput = true
		}
		if late {
			if uses, ok := v.lateMemberUses(actx, inst, fun, index, paramValue, opt...); ok {
				vals = append(vals, uses...)
				boundInput = true
				continue
			}
		}
		// A call snapshots the fields it reads in ArgMember. When the
		// receiver has no whole-object uses, following it through every
		// field in the callee would also follow unrelated stores.
		if !late && actx.HasUntilNode() && len(fun.ParameterMembers) == 0 && paramValue.IsObject() && !paramValue.HasUsers() && inst.GetProgram() != nil && inst.GetProgram().Language == ssaconfig.GO {
			if owner, key, m := actx.getCurrentObject(); owner != nil && owner.IsMake() && key != nil && key.GetConst() != nil && m != nil {
				actual, _ := actx.getResolvedValue(inst, incoming)
				if root, _, ok := ssa.GoSliceElement(actual, 0); ok && ssa.SameValue(owner.getValue(), root) {
					boundInput = true
					continue
				}
			}
		}
		if !late && actx.hasFieldSnapshot(inst, fun, incoming, paramValue) {
			boundInput = true
			continue
		}
		if uses, ok := v.forwardedObjectUses(actx, incoming, paramValue, opt...); ok {
			vals = append(vals, uses...)
			boundInput = true
			continue
		}
		if selected := referencedSlot(actx, inst, fun, incoming, paramValue); selected > 0 {
			projected = selected
			continue
		}
		val := v.NewValue(paramValue)
		if val != nil {
			vals = append(vals, val.getBottomUses(actx, opt...)...)
		}
	}
	if !dynamic {
		for index, arg := range inst.ArgMember {
			if index >= len(fun.ParameterMembers) {
				continue
			}
			if incoming != arg && (projected == 0 || projected != arg) {
				continue
			}
			memberValue, ok := actx.getResolvedValue(fun, fun.ParameterMembers[index])
			if !ok || memberValue == nil {
				continue
			}
			if !late && actx.hasFieldSnapshot(inst, fun, arg, memberValue) {
				boundInput = true
				continue
			}
			if uses, ok := v.forwardedObjectUses(actx, arg, memberValue, opt...); ok {
				vals = append(vals, uses...)
				boundInput = true
				continue
			}
			if selected := referencedSlot(actx, inst, fun, arg, memberValue); selected > 0 {
				projected = selected
				continue
			}
			val := v.NewValue(memberValue)
			if val != nil {
				vals = append(vals, val.getBottomUses(actx, opt...)...)
			}
		}
	}
	if boundInput || projected > 0 {
		return vals, true
	}

	return vals, len(vals) > 0
}

// The owner of a projected dereference can be an address whose
// original payload was overwritten. Follow the actual member input
// captured by this call instead of the ownership edge from the formal.
func (a *AnalyzeContext) excludesOldPointee(member *Value) bool {
	if !a.HasUntilNode() || member == nil || !member.IsParameterMember() {
		return false
	}
	site := a.peekCall(0)
	if site == nil {
		return false
	}
	pm, ok := ssa.ToParameterMember(member.getValue())
	if !ok || pm.GetFunc() == nil || pm.GetFunc().GetId() != site.Method || !pm.IsPointeeRead() {
		return false
	}
	i := pm.FormalParameterIndex
	if i < 0 || i >= len(site.ArgMember) || site.ArgMember[i] <= 0 {
		return false
	}
	obj, ok := pm.GetActualParam(site)
	if !ok || utils.IsNil(obj) || site.ArgMember[i] == obj.GetId() {
		return false
	}
	// A forwarding function may export the very same dereference as
	// its own parameter member. Keep the field path intact in that case.
	if raw, ok := a.getResolvedValue(site, site.ArgMember[i]); ok {
		if input, ok := ssa.ToParameterMember(raw); ok && input.IsPointeeRead() {
			return false
		}
	}
	if typ := obj.GetType(); typ != nil && typ.GetTypeKind() == ssa.PointerKind {
		if initial, ok := ssa.GetLatestMemberByKeyString(obj, "@value"); ok && !utils.IsNil(initial) {
			return initial.GetId() != site.ArgMember[i]
		}
	}
	return true
}

// A side effect can wrap another call's write. Only a literal with no
// source expression is known to be independent of the incoming member.
func literalFieldStore(v ssa.Value) bool {
	for i := 0; i < 8 && v != nil; i++ {
		if c, ok := ssa.ToConstInst(v); ok {
			return c.Origin == 0 && !c.Masked() && !c.IsObject()
		}
		se, ok := ssa.ToSideEffect(v)
		if !ok || se.Value <= 0 {
			return false
		}
		v, _ = se.GetValueById(se.Value)
	}
	return false
}

// Follow the exact chain of forwarded returns on this path. The parent
// of a field can itself be an unrelated argument (e.g. a pointer stored
// in a container). Resolve the formal through each call's own snapshot.
func (v *Value) returnedPointee(a *AnalyzeContext) (*Value, *Value) {
	if !a.HasUntilNode() || a.CurrentObjectStack() == nil || v.ParentProgram == nil || v.ParentProgram.GetLanguage() != ssaconfig.GO {
		return nil, nil
	}
	typ := ssa.UnderlyingObjectType(v.getValue().GetType())
	if typ == nil || typ.Kind != ssa.StructTypeKind {
		return nil, nil
	}
	site := v.GetId()
	for depth := 0; depth+2 < a.nodeStack.Len(); depth += 2 {
		_, input := a.returnStep(site, depth)
		if input == nil {
			break
		}
		if input.IsCall() {
			site = input.GetId()
			continue
		}
		value := input.getValue()
		for i := 0; i < 8; i++ {
			tc, ok := ssa.ToTypeCast(value)
			if !ok || tc == nil || tc.Value <= 0 {
				break
			}
			inner, ok := a.getResolvedValue(tc, tc.Value)
			if !ok || utils.IsNil(inner) || inner.GetId() == value.GetId() {
				break
			}
			value = inner
		}
		for ; depth >= 0; depth -= 2 {
			call, ok := ssa.ToCall(a.nodeStack.PeekN(depth).getValue())
			if !ok || value == nil || value.GetFunc() == nil || value.GetFunc().GetId() != call.Method {
				return nil, nil
			}
			value = a.actualArgument(value, call)
		}
		target := goReturnedRecord(value, input.getValue(), v)
		if target == nil {
			break
		}
		var owner, source *Value
		a.foreachObjectStack(func(o, k, m *Value) bool {
			if o == nil || o.GetId() != target.GetId() {
				return true
			}
			owner, source = o, m
			return false
		})
		return owner, source
	}
	return nil, nil
}

func (v *Value) formalFieldWrite(effect *ssa.SideEffect, actx *AnalyzeContext) bool {
	if effect.Value <= 0 || !effect.IsMember() {
		return false
	}
	value, ok := actx.getResolvedValue(effect, effect.Value)
	if !ok {
		return false
	}
	p, ok := ssa.ToParameter(value)
	if !ok || p.IsFreeValue || p.GetFunc() == nil || p.FormalParameterIndex < 0 {
		return false
	}
	call, ok := ssa.ToCall(v.getValue())
	return ok && p.GetFunc().GetId() == call.Method && p.FormalParameterIndex < len(call.Args)
}

func (v *Value) distinctFormal(value *Value, a *AnalyzeContext) bool {
	if !v.IsParameter() || value == nil || value.GetId() == v.GetId() {
		return false
	}
	if value.IsParameter() {
		owner := v.getValue().GetFunc()
		return owner != nil && owner == value.getValue().GetFunc()
	}
	if !value.IsSideEffect() {
		return false
	}
	// The receiver owns the result of a store but is not an input to
	// an independent replacement. Walk the actual arguments on the
	// store's own call sites, including chains of forwarding methods.
	// Unknown targets, computed values and deeper chains still follow
	// the existing conservative traversal.
	var sites [8]*ssa.Call
	n := 0
	current := value.getValue()
	for {
		se, ok := ssa.ToSideEffect(current)
		if !ok {
			break
		}
		if n == len(sites) || se.CallSite <= 0 || se.Value <= 0 {
			return false
		}
		raw, _ := a.getResolvedValue(se, se.CallSite)
		call, ok := ssa.ToCall(raw)
		if !ok {
			return false
		}
		sites[n] = call
		n++
		current, _ = a.getResolvedValue(se, se.Value)
		if current == nil {
			return false
		}
	}
	for i := n - 1; i >= 0; i-- {
		arg, ok := ssa.ToParameter(current)
		if !ok || arg.IsFreeValue || arg.GetFunc() == nil || arg.GetFunc().GetId() != sites[i].Method {
			return false
		}
		current = a.actualArgument(arg, sites[i])
		if current == nil {
			return false
		}
	}
	arg, ok := ssa.ToParameter(current)
	return ok && !arg.IsFreeValue && arg.GetId() != v.GetId() && arg.GetFunc() != nil && arg.GetFunc() == v.getValue().GetFunc()
}

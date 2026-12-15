package ssaapi

import (
	"slices"
	"strconv"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Recover the projection from its owning function. Forward references
// and dynamic dispatch may have no matching member snapshot on the call.
// Keys are stored leaf first. The parent index addresses the declaration,
// not the (possibly shorter) member vector at a different call site.
func memberPath(fn *ssa.Function, pm *ssa.ParameterMember) (int, []ssa.Value) {
	slot, _, keys := projectionPath(fn, pm)
	return slot, keys
}

func projectionPath(fn *ssa.Function, pm *ssa.ParameterMember) (int, *ssa.Parameter, []ssa.Value) {
	var keys []ssa.Value
	for len(keys) < len(fn.ParameterMembers) {
		key, ok := pm.GetValueById(pm.MemberCallKey)
		if !ok || !ssa.IsConstInst(key) {
			break
		}
		keys = append(keys, key)
		if pm.MemberCallKind == ssa.FreeValueMemberCall {
			// Resolve the lexical binding by its owner edge. Looking up
			// a name in FreeValues can select another version of the capture.
			for _, pair := range ssa.GetObjectKeyPairs(pm) {
				if pair.Key.GetId() != key.GetId() {
					continue
				}
				if p, ok := ssa.ToParameter(pair.Object); ok && (p.IsFreeValue || p.IsPackageInput()) && p.GetFunc() == fn && p.GetName() == pm.MemberCallObjectName {
					return -1, p, keys
				}
			}
			break
		}
		i := pm.MemberCallObjectIndex
		if i < 0 {
			break
		}
		if pm.MemberCallKind == ssa.ParameterMemberCall && i < len(fn.Params) {
			return i, nil, keys
		}
		if pm.MemberCallKind != ssa.MoreParameterMember || i >= len(fn.ParameterMembers) {
			break
		}
		parent, _ := fn.GetValueById(fn.ParameterMembers[i])
		next, ok := ssa.ToParameterMember(parent)
		if !ok || next.FormalParameterIndex >= pm.FormalParameterIndex {
			break
		}
		pm = next
	}
	return -1, nil, nil
}

// A missing snapshot may only be recovered from a stable, single
// definition. The current value of a mutable slot is not its call-time value.
func (a *AnalyzeContext) stableMemberActual(pm *ssa.ParameterMember, call *ssa.Call) (ssa.Value, bool) {
	fn := pm.GetFunc()
	if fn == nil {
		return nil, false
	}
	slot, keys := memberPath(fn, pm)
	if slot < 0 || slot >= len(call.Args) {
		return nil, false
	}
	val, ok := call.GetValueById(call.Args[slot])
	if !ok {
		return nil, false
	}
	// A callee compiled before the field reader has no snapshot.
	// Resolve only unchanged inputs along this exact call path. The
	// relevant boundary is the caller that supplied the concrete object.
	before := call.GetId()
	for frame := 0; frame < a.causeStack.Len(); frame++ {
		p, isParam := ssa.ToParameter(val)
		if !isParam || p.IsFreeValue || p.IsObject() || p.Masked() || p.GetFunc() == nil || p.GetFunc() != call.GetFunc() {
			break
		}
		site := a.causeStack.PeekN(frame)
		if site == nil {
			break
		}
		if frame == 0 && site.GetId() == call.GetId() {
			continue
		}
		outer, ok := ssa.ToCall(site.getValue())
		pos := p.FormalParameterIndex
		if !ok || outer.Method != p.GetFunc().GetId() || pos < 0 || pos >= len(outer.Args) {
			break
		}
		val, ok = a.getResolvedValue(outer, outer.Args[pos])
		if !ok || val == nil {
			return nil, false
		}
		before = outer.GetId()
		call = outer
	}
	if len(keys) > 0 {
		if slot, ok := projectionIndex(keys[len(keys)-1]); ok {
			if _, _, ok := ssa.GoSliceElement(val, slot); ok {
				return readSnapshot(call, val, keys)
			}
		}
	}
	return stableProjection(val, keys, before)
}

// A callback passed to an unknown consumer has no call carrying a
// member snapshot. Its lexical environment can still identify a field
// of a locally constructed record.
func capturedProjection(pm *ssa.ParameterMember) (ssa.Value, []ssa.Value) {
	fn := pm.GetFunc()
	if fn == nil {
		return nil, nil
	}
	_, p, keys := projectionPath(fn, pm)
	if p == nil {
		return nil, nil
	}
	actual := p.GetDefault()
	if _, ok := ssa.ToMake(actual); !ok {
		return nil, nil
	}
	return actual, keys
}

func stableProjection(val ssa.Value, keys []ssa.Value, before int64) (ssa.Value, bool) {
	for i := len(keys) - 1; i >= 0; i-- {
		if _, ok := ssa.ToMake(val); !ok {
			return nil, false
		}
		// The C-family frontends model &x as a pointer with an
		// internal payload. A later declaration may project x.field
		// directly, omitting the implicit dereference in the formal path.
		if typ := val.GetType(); typ != nil && typ.GetTypeKind() == ssa.PointerKind && ssa.GetKeyString(keys[i]) != "@value" {
			if ptr := val.GetMembersByKeyString("@value"); len(ptr) == 1 && ptr[0] != nil && ptr[0].GetId() < before {
				if _, ok := ssa.ToMake(ptr[0]); ok {
					val = ptr[0]
				}
			}
		}
		name := ssa.GetKeyString(keys[i])
		if name == "@value" && i > 0 && ssa.IsPointerLike(val.GetProgram(), val.GetId()) && len(val.GetMembersByKeyString(name)) == 0 {
			continue
		}
		if slot, ok := projectionIndex(keys[i]); ok {
			if root, index, ok := ssa.GoSliceElement(val, slot); ok {
				val, name = root, strconv.FormatInt(index, 10)
			}
		}
		members := val.GetMembersByKeyString(name)
		if len(members) != 1 || members[0] == nil || members[0].GetId() >= before || members[0].IsUndefined() {
			return nil, false
		}
		val = members[0]
	}
	return val, true
}

// Follow the current argument's concrete field path through an override
// or a later declaration. Do not turn an unknown field into a negative.
func (a *AnalyzeContext) matchesProjection(arg int64, keys []ssa.Value) (matched, known bool) {
	dereferenced := false
	for i := len(keys) - 1; i >= 0; i-- {
		var owner, selected *Value
		var key *Value
		want := ssa.GetKeyString(keys[i])
		a.foreachObjectStack(func(obj, k, m *Value) bool {
			if obj == nil {
				return true
			}
			if obj.GetId() != arg && !a.returnedRecord(arg, obj, 1) {
				if !obj.IsMake() {
					return true
				}
				slot, ok := projectionIndex(keys[i])
				if !ok {
					return true
				}
				view, ok := a.getResolvedValue(obj.getValue(), arg)
				if !ok {
					return true
				}
				root, index, ok := ssa.GoSliceElement(view, slot)
				if !ok || !ssa.SameValue(obj.getValue(), root) {
					return true
				}
				want = strconv.FormatInt(index, 10)
			}
			owner, selected, key = obj, m, k
			return false
		})
		if selected == nil || key == nil || key.GetConst() == nil {
			return false, false
		}
		if ssa.GetKeyString(key.getValue()) != want {
			if want == "@value" && i > 0 && ssa.IsPointerLike(owner.getValue().GetProgram(), owner.GetId()) && len(owner.getValue().GetMembersByKeyString(want)) == 0 {
				continue
			}
			// Match a direct formal field against the actual object
			// underneath one synthetic pointer slot. A cycle or unknown
			// path is not a proof of absence.
			if owner.GetTypeKind() == ssa.PointerKind && key.GetConstValue() == "@value" {
				if dereferenced || selected.GetId() == arg {
					return false, false
				}
				dereferenced = true
				arg = selected.GetId()
				i++
				continue
			}
			return false, true
		}
		dereferenced = false
		arg = selected.GetId()
	}
	return true, true
}

func (v *Value) lateMemberUses(a *AnalyzeContext, call *ssa.Call, fn *ssa.Function, index int, param ssa.Value, opt ...OperationOption) (Values, bool) {
	if !a.HasUntilNode() || a.CurrentObjectStack() == nil || len(fn.ParameterMembers) == 0 {
		return nil, false
	}
	// Forwarding a record via the argument list does not by itself read all
	// of its fields. Only prune a direct forward if all slots are known.
	budget := 64
	if param.HasUsers() && !a.onlyProjectedReads(call, param, &budget) {
		return nil, false
	}
	arg := call.Args[index]
	// A wrapper with no local field reads has no member snapshot of
	// its own. Follow only unchanged formal-to-actual bindings on this stack.
	for depth := 1; depth < a.callStack.Len(); depth++ {
		raw, ok := a.getResolvedValue(call, arg)
		if !ok {
			break
		}
		p, ok := ssa.ToParameter(raw)
		if !ok || p.IsFreeValue || p.IsObject() || p.Masked() {
			break
		}
		outer := a.peekCall(depth)
		if outer == nil || p.GetFunc() == nil || outer.Method != p.GetFunc().GetId() || p.FormalParameterIndex < 0 || p.FormalParameterIndex >= len(outer.Args) {
			break
		}
		arg = outer.Args[p.FormalParameterIndex]
	}
	var selected Values
	handled := false
	for _, id := range fn.ParameterMembers {
		raw, ok := a.getResolvedValue(fn, id)
		if !ok {
			return nil, false
		}
		pm, ok := ssa.ToParameterMember(raw)
		if !ok {
			return nil, false
		}
		slot, keys := memberPath(fn, pm)
		if slot < 0 {
			return nil, false
		}
		if slot != index {
			continue
		}
		match, known := a.matchesProjection(arg, keys)
		if !known {
			return nil, false
		}
		handled = true
		// A forwarded prefix also appears as an argument to the next
		// call. Its projected children already have independent slots; do
		// not treat forwarding the prefix as reading all of its descendants.
		if match && pm.HasUsers() && !a.onlyProjectedReads(call, pm, &budget) {
			selected = append(selected, v.NewValue(pm))
		}
	}
	var vals Values
	for _, member := range selected {
		vals = append(vals, member.getBottomUses(a, opt...)...)
	}
	return vals, handled
}

// A path entering the captured record through a concrete store must
// not cross into the callback through an unrelated field. Whole records
// and dynamic keys retain the normal conservative traversal.
func (a *AnalyzeContext) excludesCapturedField(v *Value) bool {
	if !a.HasUntilNode() || a.CurrentObjectStack() == nil || !v.IsParameterMember() {
		return false
	}
	pm, ok := ssa.ToParameterMember(v.getValue())
	if !ok {
		return false
	}
	owner, keys := capturedProjection(pm)
	if owner == nil {
		return false
	}
	match, known := a.matchesProjection(owner.GetId(), keys)
	return known && !match
}

// A member of a flat rest parameter belongs only to the corresponding
// actual. Whole-list users and accesses by dynamic key remain visible.
func (a *AnalyzeContext) excludesVariadicMember(member *Value) bool {
	if !member.IsParameterMember() {
		return false
	}
	parent := a.nodeStack.PeekN(1)
	if parent == nil || !parent.IsCall() {
		return false
	}
	incoming := a.nodeStack.PeekN(2)
	if incoming == nil {
		return false
	}
	call, _ := ssa.ToCall(parent.getValue())
	pm, _ := ssa.ToParameterMember(member.getValue())
	if index, ok := call.FlatVariadicMember(pm); ok {
		return index < 0 || call.Args[index] != incoming.GetId()
	}
	return false
}

// A lexical capture can reach the invocation both through its declaration
// and through Call.Binding. If a call recorded the precise field read, an
// earlier write to that field must not bypass the snapshot via either path.
func (a *AnalyzeContext) replacedCapture(call *ssa.Call, free ssa.Value) bool {
	if !a.HasUntilNode() || a.CurrentObjectStack() == nil || len(call.ArgMember) == 0 {
		return false
	}
	owner, key, member := a.getCurrentObject()
	if owner == nil || member == nil || key == nil || key.GetConst() == nil || !owner.IsMake() {
		return false
	}
	p, ok := ssa.ToParameter(free)
	if !ok || !(p.IsFreeValue || p.IsPackageInput()) || call.Binding[p.GetName()] != owner.GetId() {
		return false
	}
	fn := p.GetFunc()
	if fn == nil || call.Method != fn.GetId() || len(fn.ParameterMembers) != len(call.ArgMember) {
		return false
	}
	hit := false
	for index, id := range fn.ParameterMembers {
		raw, ok := a.getResolvedValue(fn, id)
		if !ok {
			return false
		}
		pm, ok := ssa.ToParameterMember(raw)
		if !ok {
			return false
		}
		if pm.MemberCallKind != ssa.FreeValueMemberCall || pm.MemberCallObjectName != p.GetName() {
			continue
		}
		_, formal, keys := projectionPath(fn, pm)
		if formal == nil || formal.GetId() != p.GetId() || len(keys) != 1 {
			return false
		}
		if ssa.GetKeyString(keys[0]) != ssa.GetKeyString(key.getValue()) {
			continue
		}
		if call.ArgMember[index] <= 0 || call.ArgMember[index] == member.GetId() {
			return false
		}
		hit = true
	}
	return hit
}

// A record used only for field reads reaches each such read through
// the corresponding actual member's own user edge. Entering the formal
// through the whole object as well would connect a sibling field.
func (a *AnalyzeContext) hasFieldSnapshot(call *ssa.Call, fn *ssa.Function, actual int64, formal ssa.Value) bool {
	if !a.HasUntilNode() || a.CurrentObjectStack() == nil || call == nil || fn == nil || formal == nil || len(call.ArgMember) == 0 || len(call.ArgMember) != len(fn.ParameterMembers) || len(fn.Blocks) == 0 {
		return false
	}
	owner, key, member := a.getCurrentObject()
	// A call with nested projections consumes the parent record and
	// each materialized child. When entering a projected child the current
	// frame may name its parent. Match this exact operand in the older
	// frames before testing the child's own field snapshot.
	if formal.GetOpcode() == ssa.SSAOpcodeParameterMember && owner != nil && owner.GetId() != actual {
		a.foreachObjectStack(func(o, k, m *Value) bool {
			if o == nil || o.GetId() != actual {
				return true
			}
			owner, key, member = o, k, m
			return false
		})
	}
	if owner == nil || key == nil || member == nil || key.GetConst() == nil {
		return false
	}
	// A projected return may be passed directly as an argument. Its call
	// and its concrete snapshot name the same storage only when both
	// bindings identify the very same materialized value.
	projected := false
	pkg, named := ssa.ToParameter(formal)
	packageFormal := named && pkg.IsPackageInput()
	if formal.GetOpcode() == ssa.SSAOpcodeParameterMember || packageFormal {
		if raw, ok := a.getResolvedValue(call, actual); ok {
			if se, ok := ssa.ToSideEffect(raw); ok && se.CallSite > 0 {
				a.foreachObjectStack(func(o, k, m *Value) bool {
					if o == nil || !o.IsMake() || o.GetId() != se.Value || k == nil || k.GetConst() == nil || m == nil {
						return true
					}
					owner, key, member = o.NewValue(raw), k, m
					projected = true
					return false
				})
			}
		}
	}
	if owner.GetId() == actual && returnedInstance(owner.getValue()) {
		if bound, ok := ssa.GetLatestMemberByKey(owner.getValue(), key.getValue()); ok {
			projected = bound.GetId() == member.GetId()
			// A write by this very call can already have replaced the field
			// on the returned object. Use the pre-call snapshot to enter
			// the matching field instead of widening to the entire receiver.
			if write, ok := ssa.ToSideEffect(bound); !projected && ok && write.CallSite == call.GetId() {
				// An earlier write made by this call is likewise not an
				// input to it. The payload has its own use inside the method.
				earlier, effect := ssa.ToSideEffect(member.getValue())
				projected = (effect && earlier.CallSite == call.GetId()) || slices.Contains(call.ArgMember, member.GetId())
			}
		}
	}
	if (!projected && !owner.IsMake() && !(owner.IsCall() && a.returnedRecord(actual, nil, 1))) || owner.GetId() != actual {
		view, ok := a.getResolvedValue(call, actual)
		if !ok {
			return false
		}
		if projected, ok := ssa.ToCall(view); ok {
			value := projected.Binding[ssa.ModeledResultBinding]
			if value <= 0 || projected.Binding[ssa.ProjectedReceiverBinding] != value || (owner.GetId() != actual && owner.GetId() != value) {
				return false
			}
			snapshot, ok := a.getResolvedValue(projected, value)
			if !ok || snapshot == nil || snapshot.GetOpcode() != ssa.SSAOpcodeMake || snapshot.GetFunc() != call.GetFunc() {
				return false
			}
		} else if root, _, ok := ssa.GoSliceElement(view, 0); !ok || !owner.IsMake() || !ssa.SameValue(owner.getValue(), root) {
			return false
		}
	}
	// A receiver retained by a bound method lives outside the synthesized
	// wrapper. Its caller's user traversal cannot see the inner call's
	// individual argument uses in that frame. Follow the receiver as well.
	if actualOwner := owner.getValue().GetFunc(); actualOwner == nil || actualOwner != call.GetFunc() {
		return false
	}
	if owner.GetTypeKind() == ssa.PointerKind || ssa.IsMapEntryKey(key.getValue()) {
		return false
	}
	budget := 64
	if !a.onlyProjectedReads(call, formal, &budget) {
		return false
	}
	found := false
	for i, id := range fn.ParameterMembers {
		raw, ok := a.getResolvedValue(fn, id)
		if !ok {
			return false
		}
		pm, ok := ssa.ToParameterMember(raw)
		if !ok {
			return false
		}
		// A deeper read is a slot of the previous projection, not
		// of its root formal.
		if call.ArgMember[i] <= 0 {
			k, _ := pm.GetValueById(pm.MemberCallKey)
			if packageFormal && !pm.HasUsers() && k != nil && ssa.GetKeyString(k) == "@pointer" {
				continue
			}
			return false
		}
		var parents []int64
		switch pm.MemberCallKind {
		case ssa.FreeValueMemberCall:
			matches := packageFormal && fn.PackageInputs[pm.MemberCallObjectName] == formal.GetId()
			if !packageFormal && named && pkg.IsFreeValue && pkg.GetName() == pm.MemberCallObjectName && call.Binding[pm.MemberCallObjectName] == actual {
				matches = true
			}
			if matches {
				k, ok := pm.GetValueById(pm.MemberCallKey)
				if !ok || !ssa.IsConstInst(k) {
					return false
				}
				found = true
			}
			continue
		case ssa.ParameterMemberCall:
			parents = fn.Params
		case ssa.MoreParameterMember:
			parents = fn.ParameterMembers
		default:
			continue
		}
		ix := pm.MemberCallObjectIndex
		if ix < 0 || ix >= len(parents) {
			return false
		}
		if parents[ix] != formal.GetId() {
			continue
		}
		k, ok := pm.GetValueById(pm.MemberCallKey)
		if p, param := ssa.ToParameter(k); param && !p.IsFreeValue && p.GetFunc() == fn && p.FormalParameterIndex >= 0 && p.FormalParameterIndex < len(call.Args) {
			k, ok = a.getResolvedValue(call, call.Args[p.FormalParameterIndex])
		}
		if !ok || !ssa.IsConstInst(k) {
			return false
		}
		found = true
	}
	return found
}

// Follow only direct, non-escaping forwards. An unrelated field cannot
// reach a use of the entire record through this proof. Ambiguous targets,
// missing slots and cycles fall back to the ordinary dataflow traversal.
func (a *AnalyzeContext) onlyProjectedReads(caller *ssa.Call, value ssa.Value, budget *int) bool {
	for _, user := range value.GetUsers() {
		if *budget <= 0 {
			return false
		}
		*budget--
		if view, ok := ssa.ToMake(user); ok && view.GetParent() == value.GetId() && !view.HasUsers() && !view.IsObject() && !view.IsMember() {
			if base, _, ok := ssa.GoSliceElement(view, 0); ok && ssa.SameValue(base, value) {
				continue
			}
		}
		site, ok := ssa.ToCall(user)
		if !ok || site.Method == value.GetId() || site.IsEllipsis {
			return false
		}
		for _, bound := range site.Binding {
			if bound == value.GetId() {
				return false
			}
		}
		// A complete result snapshot already binds every field read.
		// Following the entire receiver here would include untouched siblings.
		if id := site.Binding[ssa.ModeledResultBinding]; id > 0 && id != site.GetId() && len(site.Args) == 1 && site.Args[0] == value.GetId() {
			if result, ok := a.getResolvedValue(site, id); ok && result != nil && result.GetFunc() == site.GetFunc() {
				continue
			}
		}
		raw, ok := a.getResolvedValue(site, site.Method)
		if !ok {
			return false
		}
		if p, free := ssa.ToParameter(raw); free && p.IsFreeValue {
			target := p.GetDefault()
			if target == nil || target.GetId() <= 0 || caller.Binding[p.GetName()] != target.GetId() {
				return false
			}
			raw = target
		}
		fn, ok := ssa.ToFunction(raw)
		if !ok && raw != nil && raw.IsUndefined() {
			fn, ok = ssa.ToFunction(raw.GetReference())
		}
		if !ok || fn.IsExtern() || len(fn.Blocks) == 0 || len(site.ArgMember) == 0 || len(site.ArgMember) != len(fn.ParameterMembers) {
			return false
		}
		for _, member := range site.ArgMember {
			if member <= 0 {
				return false
			}
		}
		found := false
		visit := func(actual, formal []int64) bool {
			for i, id := range actual {
				if id != value.GetId() {
					continue
				}
				if i >= len(formal) {
					return false
				}
				next, ok := a.getResolvedValue(fn, formal[i])
				if !ok || !a.onlyProjectedReads(site, next, budget) {
					return false
				}
				found = true
			}
			return true
		}
		if !visit(site.Args, fn.Params) || !visit(site.ArgMember, fn.ParameterMembers) || !found {
			return false
		}
	}
	return true
}

// A wrapper may return another call unchanged. Only follow the call
// and return edges on this traversal. Each hop must return exactly the
// input directly below it. No search through alternative callers.
func (a *AnalyzeContext) returnedRecord(site int64, owner *Value, depth int) bool {
	for ; depth+2 < a.nodeStack.Len(); depth += 2 {
		call, input := a.returnStep(site, depth)
		if input == nil {
			return false
		}
		if (owner == nil || input.GetId() == owner.GetId()) && (input.IsMake() || returnedInstance(input.getValue())) {
			return true
		}
		if input.IsParameter() {
			if actual := a.returnedArgument(input.getValue(), call); actual != nil && (owner == nil || owner.GetId() == actual.GetId()) {
				return true
			}
		}
		if !input.IsCall() {
			return false
		}
		site = input.GetId()
	}
	return false
}

// One hop must be a direct, single-result return into the very
// call being visited. In particular, do not pick a different invocation
// of a closure or a wrapper when the same function is called twice.
func (a *AnalyzeContext) returnStep(site int64, depth int) (*Value, *Value) {
	call, prev, input := a.nodeStack.PeekN(depth), a.nodeStack.PeekN(depth+1), a.nodeStack.PeekN(depth+2)
	if call == nil || prev == nil || input == nil || call.GetId() != site || !call.IsCall() || !prev.IsReturn() {
		return nil, nil
	}
	r, ok := ssa.ToReturn(prev.getValue())
	if !ok || len(r.Results) != 1 || r.GetFunc() == nil || r.Results[0] != input.GetId() {
		return nil, nil
	}
	target, ok := ssa.ToCall(call.getValue())
	if !ok {
		return nil, nil
	}
	if target.Method != r.GetFunc().GetId() {
		raw, ok := a.getResolvedValue(target, target.Method)
		if !ok {
			return nil, nil
		}
		p, ok := ssa.ToParameter(raw)
		if !ok || !p.IsFreeValue {
			return nil, nil
		}
		// Captured callable. Use the binding of this exact wrapper invocation.
		if depth < 2 {
			return nil, nil
		}
		parent := a.nodeStack.PeekN(depth - 2)
		if parent == nil || !parent.IsCall() {
			return nil, nil
		}
		outer, ok := ssa.ToCall(parent.getValue())
		if !ok || outer.Binding[p.GetName()] != r.GetFunc().GetId() {
			return nil, nil
		}
	}
	return call, input
}

// Project a late-bound read onto the producer itself, without returning
// through an arbitrary caller. A later concrete store makes this unsafe.
func (a *AnalyzeContext) lateReturnedField(pm *ssa.ParameterMember, site *ssa.Call) (ssa.Value, ssa.Value) {
	fn := pm.GetFunc()
	if fn == nil {
		return nil, nil
	}
	pos, keys := memberPath(fn, pm)
	if len(keys) != 1 || pos < 0 || pos >= len(site.Args) {
		return nil, nil
	}
	raw, ok := a.getResolvedValue(site, site.Args[pos])
	if !ok {
		return nil, nil
	}
	call, ok := ssa.ToCall(raw)
	if !ok || len(raw.GetMembersByKeyString(ssa.GetKeyString(keys[0]))) != 0 {
		return nil, nil
	}
	callee, ok := a.getResolvedValue(call, call.Method)
	if !ok {
		return nil, nil
	}
	f, ok := ssa.ToFunction(callee)
	if !ok || f.IsExtern() || len(f.Return) == 0 {
		return nil, nil
	}
	return call, keys[0]
}

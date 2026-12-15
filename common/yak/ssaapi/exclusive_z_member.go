package ssaapi

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// sortedMemberPairs keeps the shared recursion budget and result cap
// deterministic when the trace walks a whole object.
func sortedMemberPairs(pairs []ssa.MemberPair) []ssa.MemberPair {
	slices.SortFunc(pairs, func(a, b ssa.MemberPair) int {
		if order := cmp.Compare(a.Key.GetId(), b.Key.GetId()); order != 0 {
			return order
		}
		return cmp.Compare(a.Member.GetId(), b.Member.GetId())
	})
	return pairs
}

// isBlueprintValue reports whether a value is a class blueprint rather than a
// data instance. Blueprint members are keyed by the class name (plus companion
// keys such as "<Class>-destructor"), not by field name, so they are not
// candidates for field-wise resolution.
func isBlueprintValue(v *Value) bool {
	if utils.IsNil(v) {
		return false
	}
	typ := v.GetType()
	if utils.IsNil(typ) {
		return false
	}
	_, ok := ssa.ToBluePrintType(GetBareType(typ))
	return ok
}

// These values have distinct field stores, including a pointer's synthetic
// pointee. A class container can share the type of an instance but has no
// per-instance storage.
func isRecordInstance(v *Value) bool {
	typ := v.GetType()
	if utils.IsNil(typ) {
		return false
	}
	raw := GetBareType(typ)
	if !utils.IsNil(raw) {
		switch raw.GetTypeKind() {
		case ssa.ObjectTypeKind:
			return v.IsMake() && v.ParentProgram != nil && v.ParentProgram.GetLanguage() == ssaconfig.TS
		case ssa.PointerKind, ssa.TupleTypeKind, ssa.StructTypeKind:
			return true
		}
	}
	bp, ok := ssa.ToClassBluePrintType(raw)
	return ok && (utils.IsNil(bp.Container()) || bp.Container().GetId() != v.GetId())
}

// isCollectionLikeValue reports whether a value is an array/slice/map style
// container whose "members" are positional or keyed elements rather than named
// fields. A member read on such a value (e.g. `data.toString()` on a char[])
// still needs the whole element set followed, so these keep the enumeration
// path.
func isCollectionLikeValue(v *Value) bool {
	if utils.IsNil(v) {
		return false
	}
	typ := v.GetType()
	if utils.IsNil(typ) {
		return false
	}
	raw := GetBareType(typ)
	if utils.IsNil(raw) {
		return false
	}
	switch raw.GetTypeKind() {
	case ssa.SliceTypeKind, ssa.MapTypeKind, ssa.TupleTypeKind:
		return true
	}
	return false
}

// callableMemberValue reports whether an object member is a callable symbol
// (a method or a function-typed slot) rather than a data field.
//
// Such a member is reached as a callee: the call site that reads it passes the
// owner object in as the receiver, so the value flow the caller is looking for
// is already carried by the object's own uses. Walking it as if it were a data
// field makes bottom-use descend every call site of that method, and on a
// class blueprint that means every method of the class, each pulling in its
// own caller set -- the dominant source of the observed fan-out.
func callableMemberValue(v *Value) bool {
	if utils.IsNil(v) {
		return false
	}
	if v.IsFunction() || v.IsMethod() {
		return true
	}
	typ := v.GetType()
	if utils.IsNil(typ) {
		return false
	}
	_, ok := ssa.ToFunctionType(GetBareType(typ))
	return ok
}

// constKeyText returns the plain string content of a constant key. Member keys
// are rendered with surrounding quotes by the generic key accessors, which
// would defeat prefix comparison, so the constant content is read directly.
func constKeyText(key *Value) (string, bool) {
	if utils.IsNil(key) {
		return "", false
	}
	if raw, ok := key.GetConstValue().(string); ok {
		return raw, true
	}
	text := ssa.GetKeyString(key.getValue())
	if text == "" {
		return "", false
	}
	if unquoted, err := strconv.Unquote(text); err == nil {
		return unquoted, true
	}
	return text, true
}

// resolveKeyedMembers returns the members of an object that a keyed descent
// should follow.
//
// A descent that arrives with an (object, key) context does so because some
// site read `object.key`; the precise answer is that key's member set. Some
// languages additionally synthesise companion members under a key derived from
// it -- PHP registers the destructor as `<Class>-destructor` alongside the
// class member -- and rules rely on those, so derived keys are included too.
//
// Returning nil means the key resolves to nothing here, which tells the caller
// to fall back to walking the object's members.
func resolveKeyedMembers(object, key *Value) []*Value {
	if object == nil || key == nil {
		return nil
	}
	matched := object.GetMember(key)
	if len(matched) == 0 {
		return nil
	}
	// Companion symbols belong to a class blueprint. An ordinary object's
	// keys such as "foo" and "foo-other" are independent data fields.
	if !isBlueprintValue(object) {
		return matched
	}
	raw, ok := constKeyText(key)
	if !ok || raw == "" {
		return matched
	}
	seen := make(map[int64]struct{}, len(matched))
	for _, m := range matched {
		if !utils.IsNil(m) {
			seen[m.GetId()] = struct{}{}
		}
	}
	for _, pair := range ssa.GetMemberPairs(object.getValue()) {
		if utils.IsNil(pair.Key) || utils.IsNil(pair.Member) {
			continue
		}
		pairKey := object.NewValue(pair.Key)
		if utils.IsNil(pairKey) {
			continue
		}
		derived, ok := constKeyText(pairKey)
		if !ok {
			continue
		}
		if derived == raw || !strings.HasPrefix(derived, raw+"-") {
			continue
		}
		member := object.NewValue(pair.Member)
		if utils.IsNil(member) {
			continue
		}
		if _, ok := seen[member.GetId()]; ok {
			continue
		}
		seen[member.GetId()] = struct{}{}
		matched = append(matched, member)
	}
	return matched
}

// Synthetic tuple keys are stored inline. Existing JSON rows decode
// them as float64 even if the frontend emitted an int. Only interpret a
// placeholder as an index when the conversion is exact.
func projectionIndex(key ssa.Value) (int64, bool) {
	c, ok := ssa.ToConstInst(key)
	if !ok {
		return 0, false
	}
	if n, ok := c.Int64(); ok {
		return n, true
	}
	if f, ok := c.GetRawValue().(float64); ok && c.ConstType == ssa.ConstTypePlaceholder &&
		f > -(1<<53) && f < 1<<53 && f == float64(int64(f)) {
		return int64(f), true
	}
	return 0, false
}

func (v *Value) returnSlot(key ssa.Value, count int) (int, bool) {
	index, ok := projectionIndex(key)
	if !ok {
		return 0, false
	}
	if index < 0 && v.ParentProgram != nil && v.ParentProgram.GetLanguage() == ssaconfig.PYTHON {
		index += int64(count)
	}
	return int(index), index >= 0 && index < int64(count)
}

// Indexed factories remain visible calls with concrete positional
// members. A later read of an opaque result is not a factory element.
func sequenceCall(v ssa.Value) bool {
	call, ok := ssa.ToCall(v)
	return ok && call != nil && call.IsSequenceFactory
}

// A single aggregate occupies one return slot but can have many
// independent members. Resolve the member without conflating its index
// with the slot number. Negative offsets from the end are Python-specific.
func (v *Value) returnedMember(result, key ssa.Value) (ssa.Value, bool) {
	if sequenceCall(result) {
		if _, known := projectionIndex(key); !known {
			return nil, false
		}
		item, ok := ssa.GetLatestMemberByKey(result, key)
		if ok && !utils.IsNil(item) && !isReturnFieldRead(result.GetId(), item) {
			return item, true
		}
		return nil, false
	}
	if returnedInstance(result) && ssa.IsConstInst(key) {
		field, known := ssa.GetLatestMemberByKey(result, key)
		if known && !isReturnFieldRead(result.GetId(), field) {
			return field, true
		}
		return nil, false
	}
	seq, ok := ssa.ToMake(result)
	if !ok {
		return nil, false
	}
	if _, ok := ssa.ToConstInst(key); !ok {
		return nil, false
	}
	index, numeric := projectionIndex(key)
	if !numeric || index >= 0 || v.ParentProgram == nil || v.ParentProgram.GetLanguage() != ssaconfig.PYTHON ||
		seq.GetType() == nil || seq.GetType().GetTypeKind() != ssa.SliceTypeKind {
		return ssa.GetLatestMemberByKey(result, key)
	}
	// Make.Len describes the allocation. A list may have grown or
	// shrunk before the return, so count from the last live element.
	last := int64(-1)
	for _, pair := range ssa.GetLastWinsMemberPairs(seq) {
		if u, ok := ssa.ToUndefined(pair.Member); ok && u.Kind == ssa.UndefinedDeletedMember {
			continue
		}
		if _, ok := ssa.ToConstInst(pair.Key); !ok {
			return nil, false
		}
		if n, ok := projectionIndex(pair.Key); ok && n > last {
			last = n
		}
	}
	if last < 0 || last+index < -1 {
		return nil, false
	}
	return ssa.GetLatestMemberByKeyString(result, strconv.FormatInt(last+index+1, 10))
}

// The object stack for f()[i][j] holds the read of f()[i] on top of
// the read of its child. Only consume a child if the owners line up.
func (v *Value) projectedReturn(actx *AnalyzeContext, result ssa.Value, key *Value) *Value {
	typedResult := result
	for depth := 0; depth < 8; depth++ {
		tc, ok := ssa.ToTypeCast(result)
		if !ok || tc == nil || tc.Value <= 0 {
			break
		}
		inner, ok := actx.getResolvedValue(tc, tc.Value)
		if !ok || utils.IsNil(inner) || inner.GetId() == result.GetId() {
			break
		}
		result = inner
	}
	if actx.HasUntilNode() && v.runtimeCtx != nil {
		if site, ok := v.GetContextValue(ANALYZE_RUNTIME_CTX_TOPDEF_CALL_ENTRY); ok && site != nil {
			if selected := site.returnedSequenceElement(nil, key.getValue()); selected != nil {
				return v.NewValue(selected)
			}
			if actual := actx.returnedArgument(result, site); actual != nil {
				if target := goReturnedRecord(actual, typedResult, site); target != nil && ssa.GetKeyString(key.getValue()) != "@value" && ssa.GetKeyString(key.getValue()) != "@pointer" {
					result = target
				} else if _, present := v.returnedMember(actual, key.getValue()); present {
					if v.ParentProgram == nil || v.ParentProgram.GetLanguage() != ssaconfig.GO || actx._objectStack.Len() <= 1 {
						return v.NewValue(result)
					}
					result = actual
				}
			}
		}
	}
	if sequenceCall(result) {
		if selected, ok := v.returnedMember(result, key.getValue()); ok {
			return v.NewValue(selected)
		}
	}
	if call, ok := ssa.ToCall(result); ok {
		// Only forward the projection into a resolved wrapper. An opaque
		// call has no return slots and would join unrelated arguments.
		callee, ok := actx.getResolvedValue(call, call.Method)
		if !ok || utils.IsNil(callee) {
			return nil
		}
		if fn := actx.resolveCallable(call, callee); fn != nil && !fn.IsExtern() {
			return v.NewValue(call).SetContextValue(ANALYZE_RUNTIME_CTX_TOPDEF_CALL_ENTRY_TRACE_INDEX, key)
		}
		return nil
	}
	selected, ok := v.returnedMember(result, key.getValue())
	if !ok {
		return nil
	}
	parent := actx.CurrentObjectStack()
	for depth := 1; parent != nil && depth < actx._objectStack.Len() && (selected.GetOpcode() == ssa.SSAOpcodeMake || returnedInstance(selected)); depth++ {
		child := actx._objectStack.PeekN(depth)
		if child == nil || !ValueCompare(parent.member, child.object) {
			break
		}
		if ssa.GetKeyString(child.key.getValue()) == "@value" && ssa.IsPointerLike(selected.GetProgram(), selected.GetId()) && len(selected.GetMembersByKeyString("@value")) == 0 {
			parent = child
			continue
		}
		next, ok := v.returnedMember(selected, child.key.getValue())
		if !ok {
			break
		}
		selected, parent = next, child
	}
	return v.NewValue(selected)
}

// indexedReturns handles both a call returning a collection and a call
// returning several independent values. Propagate the same key into a
// wrapper before falling back to positional results or named object fields.
func (i *Value) indexedReturns(actx *AnalyzeContext, inst *ssa.Function, key *Value) Values {
	raw, numeric := projectionIndex(key.getValue())
	var name string
	if !numeric {
		name = fmt.Sprint(key.GetConstValue())
	}
	var traceRets Values
	for _, retID := range inst.Return {
		retInst, ok := actx.getResolvedValue(inst, retID)
		if !ok {
			continue
		}
		ret, ok := ssa.ToReturn(retInst)
		if !ok || actx.excludedByGuard(ret) {
			continue
		}
		if len(ret.Results) == 1 {
			if result, ok := actx.getResolvedValue(inst, ret.Results[0]); ok && result != nil {
				if selected := i.projectedReturn(actx, result, key); selected != nil {
					traceRets = append(traceRets, selected)
					continue
				}
			}
		}
		if numeric {
			if slot, ok := i.returnSlot(key.getValue(), len(ret.Results)); ok {
				if val, ok := actx.getResolvedValue(inst, ret.Results[slot]); ok && val != nil {
					traceRets = append(traceRets, i.NewValue(val))
				}
			}
			continue
		}
		for _, id := range ret.Results {
			result, ok := actx.getResolvedValue(inst, id)
			if !ok || result == nil {
				continue
			}
			if val, ok := result.GetStringMember(name); ok && val != nil {
				traceRets = append(traceRets, i.NewValue(val))
			}
		}
	}
	if numeric {
		targetIdx := int(raw)
		// Some frontends represent an out/ref fallback as call[index]. This
		// is especially useful for a forward local-function call, whose body
		// (and therefore pointer side effect) is completed only after the call
		// instruction was emitted. Resolve that indexed member against the
		// finished callee metadata at analysis time; this also survives a DB
		// reload because FunctionType.SideEffects is serialized.
		if functionType, ok := ssa.ToFunctionType(inst.GetType()); ok {
			for _, sideEffect := range functionType.SideEffects {
				if sideEffect == nil || sideEffect.Kind != ssa.PointerSideEffect ||
					sideEffect.MemberCallKind != ssa.ParameterCall || sideEffect.MemberCallObjectIndex != targetIdx {
					continue
				}
				if modified, ok := actx.getResolvedValue(inst, sideEffect.Modify); ok && !utils.IsNil(modified) {
					traceRets = append(traceRets, i.NewValue(modified))
				}
			}
		}

	}
	return traceRets
}

// Resolve a returned parameter through the current call snapshots only.
// A getter inside a wrapper can return a field of the wrapper's argument.
// Use this to choose a projection, but keep the formal in the trace.
func (a *AnalyzeContext) returnedArgument(result ssa.Value, site *Value) ssa.Value {
	index := 0
	if top := a.peekCause(); top != nil && top.GetId() == site.GetId() {
		index++
	}
	for site != nil && result != nil {
		call, ok := ssa.ToCall(site.getValue())
		if !ok {
			return nil
		}
		result = a.actualArgument(result, call)
		if result == nil {
			return nil
		}
		if _, ok := ssa.ToMake(result); ok || returnedInstance(result) {
			return result
		}
		if index >= a.causeStack.Len() {
			return nil
		}
		site = a.causeStack.PeekN(index)
		index++
	}
	return nil
}

func returnedInstance(raw ssa.Value) bool {
	if u, ok := ssa.ToUndefined(raw); ok && u != nil && u.Kind == ssa.UndefinedAggregateCopy {
		return true
	}
	return !utils.IsNil(raw) && raw.GetOpcode() == ssa.SSAOpcodeCall && raw.GetType() != nil && raw.GetType().GetTypeKind() == ssa.ClassBluePrintTypeKind
}

// Go may lower an implicit field selection on a returned pointer as
// a direct read. Walk only unique, pre-existing synthetic addresses.
// Ambiguous stores or cycles must not select an arbitrary pointee.
func goReturnedRecord(actual, result ssa.Value, site *Value) ssa.Value {
	if site == nil || site.ParentProgram == nil || site.ParentProgram.GetLanguage() != ssaconfig.GO || utils.IsNil(result) || utils.IsNil(actual) {
		return nil
	}
	shape := ssa.UnderlyingObjectType(result.GetType())
	if shape == nil || shape.Kind != ssa.StructTypeKind {
		return nil
	}
	val := actual
	for val.GetType() != nil && val.GetType().GetTypeKind() == ssa.PointerKind {
		if _, ok := ssa.ToMake(val); !ok {
			return nil
		}
		members := val.GetMembersByKeyString("@value")
		if len(members) != 1 || utils.IsNil(members[0]) || members[0].GetId() >= val.GetId() {
			return nil
		}
		val = members[0]
	}
	if _, ok := ssa.ToMake(val); ok && !ssa.SameValue(val, actual) {
		return val
	}
	return nil
}

func (a *AnalyzeContext) actualArgument(formal ssa.Value, call *ssa.Call) ssa.Value {
	if pm, ok := ssa.ToParameterMember(formal); ok {
		value, _ := pm.GetActualCallParam(call)
		return value
	}
	p, ok := ssa.ToParameter(formal)
	if !ok || p.IsFreeValue || p.FormalParameterIndex < 0 || p.FormalParameterIndex >= len(call.Args) {
		return nil
	}
	value, _ := a.getResolvedValue(call, call.Args[p.FormalParameterIndex])
	return value
}

func (v *Value) returnedSequenceElement(owner, key ssa.Value) ssa.Value {
	if v.ParentProgram == nil || v.ParentProgram.GetLanguage() != ssaconfig.SCALA {
		return nil
	}
	index, ok := projectionIndex(key)
	if !ok {
		return nil
	}
	root, slot, known := ssa.ReturnedSequence(v.getValue(), index)
	if !known || owner != nil && !ssa.SameValue(root, owner) {
		return nil
	}
	items := root.GetMembersByKeyString(strconv.FormatInt(slot, 10))
	if len(items) != 1 || items[0] == nil || items[0].GetId() >= v.GetId() || isReturnFieldRead(root.GetId(), items[0]) {
		return nil
	}
	return items[0]
}

package objc2ssa

import (
	"fmt"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// A C lvalue has two coordinates: its evaluated address for execution, and
// the scoped member variable for def-use, phis and parameter writeback. Do
// not use a fresh load as the scope key for a second access to the same field.
func reachingObject(v ssa.Value) ssa.Value {
	return v
}

func (b *astbuilder) memberAccess(base, key ssa.Value, arrow, wantPlace bool) (ssa.Value, *ssa.Variable) {
	if utils.IsNil(base) || utils.IsNil(key) {
		return nil, nil
	}
	owner := b.dereferenceMember(reachingObject(base), arrow)
	if utils.IsNil(owner) {
		return nil, nil
	}
	// Share the reaching definition only. The memory projection below
	// still records the actual source field, including its declared type.
	storageKey := key
	shape := ssa.UnderlyingObjectType(base.GetType())
	layout := shape
	if arrow && shape != nil && shape.Kind == ssa.PointerKind {
		layout = ssa.UnderlyingObjectType(shape.FieldType)
	}
	if layout == nil {
		layout = ssa.UnderlyingObjectType(owner.GetType())
	}
	if slots := b.unionKeys[layout]; slots != nil {
		if k := slots.byName[ssa.GetKeyString(key)]; k != nil {
			storageKey = k
		}
	}
	left := b.CreateMemberCallVariable(owner, storageKey)
	if left == nil {
		return nil, nil
	}

	blueprintBase, _ := ssa.ToBluePrintType(b.objcNormalizeType(base.GetType()))
	// Carry a pointer-formal writeback through the full member path (e.g.
	// outer->inner.x). A dot on a plain by-value struct cannot start one.
	// Objective-C object references already have reference semantics and
	// must not mark `self` as a C out-pointer: doing so would replace the
	// receiver variable with an untyped side effect after every message send.
	if blueprintBase == nil {
		if ref, ok := b.TakeRefParameter(owner.GetName()); ok {
			b.ReferenceParameter(left.GetName(), ref.Index, ref.Kind)
		} else if arrow || shape == nil || shape.Kind != ssa.StructTypeKind {
			if p, ok := ssa.ToParameter(owner); ok && !p.IsFreeValue {
				b.ReferenceParameter(left.GetName(), p.FormalParameterIndex, ssa.PointerSideEffect)
			} else if p, ok := ssa.ToParameterMember(owner); ok && (arrow || (shape != nil && shape.Kind == ssa.PointerKind)) {
				// An inline array within a by-value struct is not an array
				// formal. Only a pointer member starts a new indirect path.
				b.ReferenceParameter(left.GetName(), p.FormalParameterIndex, ssa.PointerSideEffect)
			}
		}
	}
	shape = layout
	var typ ssa.Type
	if blueprintBase != nil {
		if member := blueprintBase.GetNormalMember(ssa.GetKeyString(key)); member != nil {
			typ = member.GetType()
		}
	}
	if typ == nil && shape != nil {
		if shape.Kind == ssa.SliceTypeKind {
			typ = shape.FieldType
		} else {
			typ = shape.GetField(key)
		}
	}
	addr := b.fieldAddress(b.projectionBase(base), key, typ)
	if wantPlace {
		return addr, left
	}
	return b.readLvalue(addr, left), left
}

// projectionBase resolves a nested field access to the address recorded for
// the inner field, so the outer projection keeps the full path (s.origin.x).
func (b *astbuilder) projectionBase(base ssa.Value) ssa.Value {
	if utils.IsNil(base) {
		return base
	}
	if addr := b.loadAddress[base.GetId()]; addr != nil {
		return addr
	}
	return base
}

func (b *astbuilder) recordMemoryRead(site, addr ssa.Value, typ ssa.Type) {
	if utils.IsNil(site) || utils.IsNil(addr) || site.GetId() <= 0 || addr.GetId() <= 0 {
		return
	}
	ssa.RecordMemoryRead(site, addr, typ, false, b.EmitConstInst(int64(0)))
	if b.loadAddress == nil {
		b.loadAddress = make(map[int64]ssa.Value)
	}
	// A reused site still records every load; projections use the first one.
	if id := site.GetId(); b.loadAddress[id] == nil {
		b.loadAddress[id] = addr
	}
}

// fieldAddress creates the value that carries the projection coordinates. It
// is a native SSA value; the field/offset/index facts live in MemFactStore.
func (b *astbuilder) fieldAddress(base, key ssa.Value, typ ssa.Type) ssa.Value {
	if utils.IsNil(base) || utils.IsNil(key) {
		return nil
	}
	addr := b.EmitUndefined("fieldaddr")
	if addr == nil {
		return nil
	}
	if typ != nil {
		addr.SetType(typ)
	}
	ssa.RecordFieldProjection(addr, base, key, typ)
	return addr
}

// readLvalue performs the lvalue-to-rvalue conversion. Plain assignment and
// address-of never call it for their destination. A compound assignment calls
// it once and stores through the very same address.
func (b *astbuilder) readLvalue(addr ssa.Value, left *ssa.Variable) ssa.Value {
	if left == nil {
		return addr
	}
	if u, ok := ssa.ToUndefined(addr); ok && u.Kind == ssa.UndefinedGlobalObject {
		obj := b.fileObjects[u.GetName()]
		def := b.PeekValueInThisFunction(obj.slotName())
		if def == nil {
			def = obj.initial
		}
		if utils.IsNil(def) {
			// An extern declaration need not have a definition in this
			// translation unit. Load a typed unknown distinct from its
			// address. Subsequent stores update this same function's slot.
			value := b.EmitUndefined(u.GetName())
			value.SetType(addr.GetType())
			b.AssignVariable(b.CreateVariable(obj.slotName()), value)
			def = value
		}
		b.recordMemoryRead(def, addr, def.GetType())
		return def
	}
	if obj, key := left.GetMemberCall(); obj != nil && key != nil {
		value := b.ReadMemberCallValue(obj, key)
		if value != nil {
			b.recordMemoryRead(value, addr, value.GetType())
		}
		return value
	}
	if left.IsPointer() && !utils.IsNil(addr) {
		return b.materializeStarLoad(addr)
	}
	return b.ReadValue(left.GetName())
}

// fileObject is translation-unit local; a scoped SSA version tracks the
// reaching value within each function, never the address of the declaration.
type fileObject struct {
	address     *ssa.Undefined
	initial     ssa.Value
	initialized bool
}

func (obj *fileObject) slotName() string { return fmt.Sprintf("$file_%d", obj.address.GetId()) }

func (b *astbuilder) fileObject(name string) *fileObject {
	obj := b.fileObjects[name]
	if obj != nil {
		if local := ssa.ReadVariableFromScopeAndParent(b.CurrentBlock.ScopeTable, name); local != nil && local.GetValue() != nil && local.GetValue() != obj.address {
			return nil // a local or parameter shadows this declaration
		}
	}
	return obj
}

func (b *astbuilder) fileAddress(name string, typ ssa.Type) *fileObject {
	if obj := b.fileObjects[name]; obj != nil {
		return obj
	}
	if b.fileObjects == nil {
		b.fileObjects = make(map[string]*fileObject)
	}
	address := b.EmitUndefined(name)
	address.Kind = ssa.UndefinedGlobalObject
	address.SetType(typ)
	ssa.MarkObjectFact(address, ssadb.MemObjectGlobal, -1, 0, 0)
	obj := &fileObject{address: address}
	b.fileObjects[name] = obj
	return obj
}

// Struct assignment and call/return boundaries copy storage. Arrays passed
// as arguments keep their handle. Snapshot the member bindings too: a write
// to the new object must not redefine the source's member variable.
func (b *astbuilder) copyStruct(value ssa.Value) ssa.Value { return b.copyAggregate(value, false) }
func (b *astbuilder) copyReturn(value ssa.Value) ssa.Value {
	value = ssa.CommonPhiInput(value)
	if param, ok := ssa.ToParameter(value); ok && !param.IsFreeValue && !param.Masked() {
		// A by-value argument already has its own storage. The caller
		// copies this argument's concrete fields when binding the result.
		if typ := ssa.UnderlyingObjectType(param.GetType()); typ != nil && typ.Kind == ssa.StructTypeKind {
			changed := false
			for _, pair := range ssa.GetLastWinsMemberPairs(param) {
				if _, member := ssa.ToParameterMember(pair.Member); !member {
					changed = true
					break
				}
			}
			if !changed {
				return value
			}
		}
	}
	return b.copyAggregate(value, true)
}

func (b *astbuilder) copyAggregate(value ssa.Value, ret bool) ssa.Value {
	if utils.IsNil(value) {
		return value
	}
	typ := ssa.UnderlyingObjectType(value.GetType())
	if typ == nil || typ.Kind != ssa.StructTypeKind {
		return value
	}
	copy := b.EmitUndefined("")
	if copy == nil {
		return nil
	}
	copy.Kind = ssa.UndefinedAggregateCopy
	copy.SetType(value.GetType())
	ssa.MarkObjectFact(copy, ssadb.MemObjectAggregate, -1, 0, 0)
	b.snapshotMembers(copy, reachingObject(value), typ, nil, ret, new(ssa.AggregateCopyBudget))
	return copy
}

// aggregateSnapshotSource resolves a call result to the aggregate value the
// callee actually returned. Member bindings of a call result are not copied
// into the call instruction, so snapshotting the call value alone loses the
// fields (for example `struct t a = f(); a.c`).
func (b *astbuilder) aggregateSnapshotSource(value ssa.Value) ssa.Value {
	if utils.IsNil(value) {
		return value
	}
	call, ok := ssa.ToCall(value)
	if !ok || call == nil || call.Method <= 0 {
		return value
	}
	method, ok := call.GetValueById(call.Method)
	if !ok || method == nil {
		return value
	}
	fn, ok := ssa.ToFunction(method)
	if !ok || fn == nil {
		return value
	}
	if result := fn.CommonReturnValue(); !utils.IsNil(result) {
		return result
	}
	return value
}

// An aggregate copy owns its nested structs and arrays, but not the objects
// behind pointer fields. Bind known subobjects to loads from the *destination*
// after the snapshot; never attach a writable nested source object to the copy.
func (b *astbuilder) snapshotMembers(dst, src ssa.Value, typ *ssa.ObjectType, projection ssa.Value, ret bool, budget *ssa.AggregateCopyBudget) {
	result := b.aggregateSnapshotSource(src)
	members := ssa.GetLastWinsMemberPairs(result)
	if len(members) == 0 {
		members = b.memberPairsFromFacts(result)
	}
	if src != result {
		projection = src
		if param, ok := ssa.ToParameter(result); ok {
			if call, ok := ssa.ToCall(src); ok && param.GetFunc() != nil && call.Method == param.GetFunc().GetId() {
				pos := param.FormalParameterIndex
				if pos >= 0 && pos < len(call.Args) {
					if arg, ok := call.GetValueById(call.Args[pos]); ok && arg != nil && arg.GetId() != src.GetId() {
						members = ssa.GetLastWinsMemberPairs(arg)
						if len(members) == 0 {
							members = b.memberPairsFromFacts(arg)
						}
						projection = nil
					}
				}
			}
		}
	}
	if ret && !utils.IsNil(result) && (result.GetOpcode() == ssa.SSAOpcodeParameter || result.GetOpcode() == ssa.SSAOpcodeParameterMember) {
		if !budget.Reserve(b.FunctionBuilder, len(typ.Keys)) {
			return
		}
		members = nil
		for _, key := range typ.Keys {
			if !utils.IsNil(key) {
				if v := b.ReadMemberCallValue(result, key); !utils.IsNil(v) {
					members = append(members, ssa.MemberPair{Key: key, Member: v})
				}
			}
		}
	} else if !budget.Reserve(b.FunctionBuilder, len(members)) {
		return
	}
	for i, pair := range members {
		var slot ssa.Value
		if !utils.IsNil(projection) && !utils.IsNil(pair.Member) && !ssa.IsConstInst(pair.Member) {
			slot = b.ReadMemberCallValue(projection, pair.Key)
			if !utils.IsNil(slot) {
				members[i].Member = slot
			}
		}
		field := typ.GetField(pair.Key)
		if typ.Kind == ssa.SliceTypeKind {
			field = typ.FieldType
		}
		sub := ssa.UnderlyingObjectType(field)
		// A pointer field copies the address, independently of the new
		// record. An unchanged formal member is bound at this exact call.
		if sub != nil && sub.Kind == ssa.PointerKind && !utils.IsNil(projection) {
			if actual := returnedPointer(projection, pair.Member); !utils.IsNil(actual) {
				members[i].Member = actual
			}
		}

		if sub != nil && (sub.Kind == ssa.StructTypeKind || sub.Kind == ssa.SliceTypeKind) && !utils.IsNil(pair.Member) {
			addr := b.fieldAddress(dst, pair.Key, sub)
			child := b.EmitUndefined("")
			if child != nil {
				child.Kind = ssa.UndefinedAggregateCopy
				child.SetType(sub)
				b.recordMemoryRead(child, addr, sub)
				// Bind the new child's owner and field in the caller scope.
				// Nested parameter writeback must target this copy, not src.
				b.AssignVariable(b.CreateMemberCallVariable(dst, pair.Key), child)
				ssa.RecordAliasAssign(child, addr, ssadb.AliasEdgeReference)
				b.snapshotMembers(child, reachingObject(pair.Member), sub, slot, ret, budget)
				members[i].Member = child
			}
		} else if ret {
			// Give the returned field its own use and owner edges. Keeping the
			// input's owner is necessary when the source is itself a call read.
			val := members[i].Member
			if !utils.IsNil(val) && !ssa.IsConstInst(val) {
				if snapshot := b.EmitTypeCast(val, val.GetType()); !utils.IsNil(snapshot) {
					ssa.AddObjectKeyPair(snapshot, dst, pair.Key)
					members[i].Member = snapshot
				}
			}
		}
		if prog := b.GetProgram(); prog != nil && !utils.IsNil(pair.Member) && !utils.IsNil(members[i].Member) {
			if srcObj, ok := prog.MemFacts().GetObject(pair.Member.GetId()); ok && srcObj != nil &&
				(srcObj.Flags&int64(ssadb.MemObjFlagExplicitUninit)) != 0 {
				ssa.MarkUninitValue(members[i].Member)
			}
		}
	}
	ssa.SetMemberPairs(dst, members)
}

// memberPairsFromFacts rebuilds member bindings for an aggregate whose fields
// were written through the memory-fact channel and therefore have no SSA
// member pairs (for example a struct returned from another function).
func (b *astbuilder) memberPairsFromFacts(src ssa.Value) []ssa.MemberPair {
	if utils.IsNil(src) {
		return nil
	}
	prog := b.GetProgram()
	if prog == nil {
		return nil
	}
	var pairs []ssa.MemberPair
	for _, edge := range prog.MemFacts().AliasEdgesBySrc(src.GetId()) {
		if edge == nil || ssadb.AliasEdgeKind(edge.EdgeKind) != ssadb.AliasEdgeFieldAddr || edge.FieldKey == "" {
			continue
		}
		var stored ssa.Value
		for _, op := range prog.MemFacts().OpsByTarget(edge.DstID) {
			if op == nil || ssadb.MemOpKind(op.OpKind) != ssadb.MemOpStore || op.AuxValueID <= 0 {
				continue
			}
			if value, ok := prog.GetInstructionById(op.AuxValueID); ok {
				if v, ok := value.(ssa.Value); ok && v != nil {
					stored = v
				}
			}
		}
		if stored == nil {
			continue
		}
		key := b.EmitConstInst(edge.FieldKey)
		if key == nil {
			continue
		}
		pairs = append(pairs, ssa.MemberPair{Key: key, Member: stored})
	}
	return pairs
}

func (b *astbuilder) addressOf(variable *ssa.Variable) ssa.Value {
	ptr := b.EmitConstPointer(variable)
	if variable.IsMemberCall() && !utils.IsNil(ptr) {
		if b.arrayAddresses == nil {
			b.arrayAddresses = make(map[ssa.Value]*ssa.Variable)
		}
		b.arrayAddresses[ptr] = variable
	}
	return ptr
}

func (b *astbuilder) indexAccess(base, key ssa.Value, place bool) (ssa.Value, *ssa.Variable) {
	if obj, at := b.ArrayElement(base, key, b.arrayAddresses); obj != nil {
		base, key = obj, at
	}
	return b.memberAccess(base, key, false, place)
}

func returnedPointer(projection, member ssa.Value) ssa.Value {
	call, ok := ssa.ToCall(projection)
	if !ok {
		return nil
	}
	cast, ok := ssa.ToTypeCast(member)
	if !ok {
		return nil
	}
	src, ok := cast.GetValueById(cast.Value)
	if !ok {
		return nil
	}
	pm, ok := ssa.ToParameterMember(src)
	if !ok || pm.GetFunc() == nil || pm.GetFunc().GetId() != call.Method {
		return nil
	}
	if value, ok := pm.GetActualCallParam(call); ok {
		return value
	}
	return nil
}

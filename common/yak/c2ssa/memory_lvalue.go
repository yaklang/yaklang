package c2ssa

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
	left := b.CreateMemberCallVariable(owner, key)
	if left == nil {
		return nil, nil
	}
	shape := cStructObjectType(base.GetType())
	// Carry a pointer-formal writeback through the full member path (e.g.
	// outer->inner.x). A dot on a plain by-value struct cannot start one.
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
	if arrow && shape != nil && shape.Kind == ssa.PointerKind {
		shape = cStructObjectType(shape.FieldType)
	}
	if shape == nil {
		shape = cStructObjectType(owner.GetType())
	}
	var typ ssa.Type
	if shape != nil {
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
		if def != nil {
			b.recordMemoryRead(def, addr, def.GetType())
		}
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
	ssa.MarkObjectFact(address, ssadb.MemObjectGlobal, -1, 0, ssadb.MemObjFlagZeroInit)
	obj := &fileObject{address: address}
	b.fileObjects[name] = obj
	return obj
}

// Struct assignment and call/return boundaries copy storage. Arrays passed
// as arguments keep their handle. Snapshot the member bindings too: a write
// to the new object must not redefine the source's member variable.
func (b *astbuilder) copyStruct(value ssa.Value) ssa.Value {
	if utils.IsNil(value) {
		return value
	}
	typ := cStructObjectType(value.GetType())
	if typ == nil || typ.Kind != ssa.StructTypeKind {
		return value
	}
	copy := b.EmitUndefined("")
	if copy == nil {
		return nil
	}
	copy.SetType(value.GetType())
	ssa.MarkObjectFact(copy, ssadb.MemObjectAggregate, -1, 0, 0)
	b.snapshotMembers(copy, b.aggregateSnapshotSource(reachingObject(value)), typ)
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
	results := fn.ReturnValue()
	if len(results) == 0 || results[0] == nil {
		return value
	}
	return results[0]
}

// An aggregate copy owns its nested structs and arrays, but not the objects
// behind pointer fields. Bind known subobjects to loads from the *destination*
// after the snapshot; never attach a writable nested source object to the copy.
func (b *astbuilder) snapshotMembers(dst, src ssa.Value, typ *ssa.ObjectType) {
	members := ssa.GetLastWinsMemberPairs(src)
	if len(members) == 0 {
		members = b.memberPairsFromFacts(src)
	}
	for i, pair := range members {
		field := typ.GetField(pair.Key)
		if typ.Kind == ssa.SliceTypeKind {
			field = typ.FieldType
		}
		sub := cStructObjectType(field)
		if sub != nil && (sub.Kind == ssa.StructTypeKind || sub.Kind == ssa.SliceTypeKind) && !utils.IsNil(pair.Member) {
			addr := b.fieldAddress(dst, pair.Key, sub)
			child := b.EmitUndefined("")
			if child != nil {
				child.SetType(sub)
				b.recordMemoryRead(child, addr, sub)
				// Bind the new child's owner and field in the caller scope.
				// Nested parameter writeback must target this copy, not src.
				b.AssignVariable(b.CreateMemberCallVariable(dst, pair.Key), child)
				ssa.RecordAliasAssign(child, addr, ssadb.AliasEdgeReference)
				b.snapshotMembers(child, reachingObject(pair.Member), sub)
				members[i].Member = child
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

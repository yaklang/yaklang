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
	for {
		u, ok := ssa.ToUnOp(v)
		if !ok || u.Op != ssa.OpLoad || u.Reaching <= 0 {
			return v
		}
		def, ok := u.GetValueById(u.Reaching)
		if !ok || def == nil || def == v {
			return v
		}
		v = def
	}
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
	addr := b.EmitFieldAddr(base, key, typ)
	if wantPlace {
		return addr, left
	}
	return b.readLvalue(addr, left), left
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
		return b.emitObjectLoad(addr, def)
	}
	if field, ok := ssa.ToBinOp(addr); ok && field.Op == ssa.OpFieldAddr {
		obj, key := left.GetMemberCall()
		return b.emitObjectLoad(addr, b.ReadMemberCallValue(obj, key))
	}
	if left.IsPointer() && !utils.IsNil(addr) {
		return b.materializeStarLoad(addr)
	}
	return b.ReadValue(left.GetName())
}

func (b *astbuilder) emitObjectLoad(address, reaching ssa.Value) ssa.Value {
	load := b.EmitLoad(address, reaching)
	if load == nil {
		return nil
	}
	if typ := address.GetType(); typ != nil && typ.GetTypeKind() != ssa.AnyTypeKind {
		load.SetType(typ)
	}
	return load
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
	copy := b.EmitUnOp(ssa.OpValueCopy, value)
	if copy == nil {
		return nil
	}
	copy.SetType(value.GetType())
	ssa.MarkObjectFact(copy, ssadb.MemObjectAggregate, -1, 0, 0)
	b.snapshotMembers(copy, reachingObject(value), typ)
	return copy
}

// An aggregate copy owns its nested structs and arrays, but not the objects
// behind pointer fields. Bind known subobjects to loads from the *destination*
// after the snapshot; never attach a writable nested source object to the copy.
func (b *astbuilder) snapshotMembers(dst, src ssa.Value, typ *ssa.ObjectType) {
	members := ssa.GetLastWinsMemberPairs(src)
	for i, pair := range members {
		field := typ.GetField(pair.Key)
		if typ.Kind == ssa.SliceTypeKind {
			field = typ.FieldType
		}
		sub := cStructObjectType(field)
		if sub != nil && (sub.Kind == ssa.StructTypeKind || sub.Kind == ssa.SliceTypeKind) && !utils.IsNil(pair.Member) {
			addr := b.EmitFieldAddr(dst, pair.Key, sub)
			child := b.EmitLoad(addr, nil)
			if child != nil {
				child.SetType(sub)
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

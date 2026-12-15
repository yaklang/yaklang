package ssa

import (
	"sort"

	"github.com/yaklang/yaklang/common/utils"
)

// AggregateCopyBudget limits expansion of one record assignment. Repeated
// fields can turn even a short chain of type declarations into an enormous
// tree. Charge each level before creating any field instructions.
type AggregateCopyBudget struct {
	used int
}

func (q *AggregateCopyBudget) Reserve(b *FunctionBuilder, fields int) bool {
	if q.used < 0 {
		return false
	}
	if fields < 0 || fields > memberCallReadMaxNodes-q.used {
		q.used = -1
		b.reportMemberLimit("aggregate copy exceeded field budget")
		return false
	}
	q.used += fields
	return true
}

// A copied Go record does not need an instruction for each of its fields.
// Record the source and the number of the copy. Untouched assignments
// share this pair, so a chain does not create a chain of field reads.
type structCopies struct {
	object Value
	shape  *ObjectType
	from   copySource
	copies int
	fields map[string]*copyField
}

type copySource struct {
	parent *structCopies
	index  int
}

// On first access to a field after one or more assignments, capture its
// current value for all outstanding copies before a write can replace it.
// Only instantiate a field when that particular destination uses it.
type copyField struct {
	through int
	values  []fieldVersion
}

type fieldVersion struct {
	end    int
	value  Value
	nested copySource
}

func (b *FunctionBuilder) HasStructSnapshot(v Value) bool {
	if utils.IsNil(v) {
		return false
	}
	node := b.structCopies[v.GetId()]
	return node != nil && node.from.parent != nil
}

func (b *FunctionBuilder) copySource(source Value, shape *ObjectType) copySource {
	if b.structCopies == nil {
		b.structCopies = make(map[int64]*structCopies)
	}
	src := b.structCopies[source.GetId()]
	if src == nil {
		src = &structCopies{object: source, shape: shape}
		b.structCopies[source.GetId()] = src
	}
	if src.from.parent != nil && len(src.fields) == 0 {
		return src.from
	}
	src.copies++
	return copySource{src, src.copies}
}

func (b *FunctionBuilder) NewStructSnapshot(source Value, shape *ObjectType) *Make {
	if utils.IsNil(source) || shape == nil || shape.Kind != StructTypeKind {
		return nil
	}
	return b.makeSnapshot(b.copySource(source, shape))
}

func (b *FunctionBuilder) makeSnapshot(from copySource) *Make {
	target := b.EmitMakeWithoutType(nil, nil)
	if target == nil {
		return nil
	}
	typ := from.parent.shape
	target.SetTypeExact(typ)
	b.structCopies[target.GetId()] = &structCopies{object: target, shape: typ, from: from}
	return target
}

func (b *FunctionBuilder) snapshotField(object, key Value) {
	if utils.IsNil(object) || !IsConstInst(key) {
		return
	}
	node := b.structCopies[object.GetId()]
	if node == nil {
		return
	}
	fieldType := node.shape.GetField(key)
	if fieldType == nil {
		return
	}
	name := GetKeyString(key)
	shape := UnderlyingObjectType(fieldType)
	// Each entry is charged once, independently of the number of siblings.
	// Mark it before reentering the regular member APIs below.
	type pending struct {
		n          *structCopies
		initialize bool
	}
	var todo []pending
	var budget AggregateCopyBudget
	for n := node; n != nil; n = n.from.parent {
		field := n.fields[name]
		if field != nil && field.through == n.copies {
			break
		}
		if !budget.Reserve(b, 1) {
			return
		}
		first := field == nil
		if first {
			if n.fields == nil {
				n.fields = make(map[string]*copyField)
			}
			field = &copyField{}
			n.fields[name] = field
		}
		field.through = n.copies
		todo = append(todo, pending{n, first})
		if !first {
			break
		}
	}
	for i := len(todo) - 1; i >= 0; i-- {
		n := todo[i].n
		if todo[i].initialize && n.from.parent != nil {
			src := n.from.parent.fields[name]
			if src == nil {
				continue
			}
			versions := src.values
			j := sort.Search(len(versions), func(j int) bool { return versions[j].end >= n.from.index })
			if j == len(versions) {
				continue
			}
			selected := versions[j]
			v := selected.value
			if selected.nested.parent != nil {
				v = b.makeSnapshot(selected.nested)
			}
			if !utils.IsNil(v) {
				b.AssignVariable(b.CreateMemberCallVariable(n.object, key), v)
			}
		}
		if n.copies == 0 {
			continue
		}
		v := b.ReadMemberCallValue(n.object, key)
		saved := fieldVersion{end: n.copies, value: v}
		// Freeze symbolic loads before the source can be overwritten.
		// Delaying the load until a copy is read would make an unrelated
		// later store to a package variable appear to precede that load.
		if !utils.IsNil(v) && shape == nil && (v.GetOpcode() == SSAOpcodeUndefined || v.GetOpcode() == SSAOpcodeParameterMember) {
			if load := b.EmitTypeCast(v, v.GetType()); !utils.IsNil(load) {
				saved.value = load
			}
		}
		if !utils.IsNil(v) && shape != nil {
			if shape.Kind == PointerKind && v.GetOpcode() == SSAOpcodeUndefined {
				saved.value = b.snapshotPointee(v, shape, true)
			} else if shape.Kind == StructTypeKind && !IsPointerLike(b.GetProgram(), v.GetId()) {
				saved.nested = b.copySource(v, shape)
			}
		}
		f := n.fields[name]
		f.values = append(f.values, saved)
	}
}

// Copies of a pointer share its referent. Reads of an unresolved call
// need an addressable owner for subsequent writes. A formal already has
// one. Preserve that path for side effects until the result escapes.
func (b *FunctionBuilder) snapshotPointee(v Value, shape *ObjectType, bind bool) Value {
	target := UnderlyingObjectType(shape.FieldType)
	if target == nil || target.Kind != StructTypeKind {
		return v
	}
	address := b.GetOriginValue(v)
	if utils.IsNil(address) {
		return v
	}
	if address.GetType().GetTypeKind() == AnyTypeKind {
		address.SetType(target)
	}
	switch address.GetOpcode() {
	case SSAOpcodeMake:
		if IsPointerLike(b.GetProgram(), address.GetId()) {
			return address
		}
	case SSAOpcodeUndefined, SSAOpcodeParameterMember:
		if pointee := b.NewStructSnapshot(address, target); pointee != nil {
			MarkPointerLike(pointee)
			if v.GetOpcode() == SSAOpcodeParameterMember {
				pointee.GetProgram().AnalysisCache.Store(projectedPointer(pointee.GetId()), v.GetId())
			}
			if bind {
				b.AssignVariable(b.CreateMemberCallVariable(v, b.EmitConstInstPlaceholder("@value")), pointee)
			}
			return pointee
		}
	}
	return v
}

// Calls read their arguments through the normal member API. Returning a
// snapshot, or storing it in a package variable, can expose fields after
// its builder is gone. Materialize those by-value fields before escape.
func (b *FunctionBuilder) finishStructSnapshot(v Value) {
	if b.structCopies == nil || utils.IsNil(v) || !b.HasStructSnapshot(v) {
		return
	}
	var budget AggregateCopyBudget
	type path struct {
		v    Value
		prev *path
	}
	queue := []*path{{v: v}}
	for len(queue) > 0 {
		frame := queue[0]
		v, queue = frame.v, queue[1:]
		node := b.structCopies[v.GetId()]
		if !budget.Reserve(b, len(node.shape.Keys)) {
			return
		}
		for _, key := range node.shape.Keys {
			if utils.IsNil(key) {
				continue
			}
			b.snapshotField(v, key)
			child, ok := GetLatestMemberByKey(v, key)
			if !ok || utils.IsNil(child) {
				continue
			}
			if child.GetOpcode() == SSAOpcodeParameterMember {
				if t := UnderlyingObjectType(node.shape.GetField(key)); t != nil && t.Kind == PointerKind {
					if p := b.snapshotPointee(child, t, false); p.GetId() != child.GetId() {
						b.AssignVariable(b.CreateMemberCallVariable(v, key), p)
						child = p
					}
				}
			}
			if b.HasStructSnapshot(child) {
				next := b.structCopies[child.GetId()]
				loop := false
				for p := frame; p != nil; p = p.prev {
					if b.structCopies[p.v.GetId()].shape == next.shape {
						loop = true
						break
					}
				}
				if !loop {
					queue = append(queue, &path{v: child, prev: frame})
				}
			}
		}
	}
}

// The caller already receives its own Go result. If neither side has
// touched a field since a whole-record assignment, forwarding the original
// definition preserves the caller's path without enumerating the record.
func (b *FunctionBuilder) snapshotResult(v Value) Value {
	if b.structCopies == nil || utils.IsNil(v) {
		return v
	}
	for n := b.structCopies[v.GetId()]; n != nil && n.from.parent != nil && len(n.fields) == 0 && len(n.from.parent.fields) == 0; n = n.from.parent {
		v = n.from.parent.object
	}
	return v
}

package structrecover

import "github.com/yaklang/yaklang/common/yak/ssa"

// A word loaded from a record, then indexed with a full element stride,
// points at a separate array. Treating its element as a one-field record
// lets layout merging mistake that element for the record's first member.
func (r *recovery) indexedFields() map[int64]bool {
	var elements map[int64]bool
	for id, obj := range r.objects {
		if r.stopped() {
			break
		}
		if len(obj.fields) != 1 || len(obj.arrays) != 0 || r.fixedBases[id] || r.params[id] {
			continue
		}
		field := obj.fields[0]
		if field == nil || field.size != r.options.PointerSize || field.minSize != field.size || field.vector {
			continue
		}
		_, v := r.valueOf(id)
		sum, ok := ssa.ToBinOp(v)
		if !ok || sum.Op != ssa.OpAdd {
			continue
		}
		base, index := sum.X, sum.Y
		if !r.wordIndex(index) {
			if !r.wordIndex(base) {
				continue
			}
			base = index
		}
		ref, ok := r.singleFieldSource(base)
		if !ok || ref.base == id {
			continue
		}
		owner := r.objects[ref.base]
		if owner == nil || len(owner.fields) < 2 || owner.arrays[ref.offset] != nil {
			continue
		}
		src := owner.fields[ref.offset]
		if src == nil || src.size != r.options.PointerSize || src.minSize != src.size || src.vector {
			continue
		}
		src.pointer = true
		if elements == nil {
			elements = make(map[int64]bool)
		}
		elements[id] = true
	}
	return elements
}

func (r *recovery) wordIndex(id int64) bool {
	_, v := r.valueOf(id)
	op, ok := ssa.ToBinOp(v)
	if !ok || op.Op != ssa.OpMul && op.Op != ssa.OpShl {
		return false
	}
	_, x := r.valueOf(op.X)
	_, y := r.valueOf(op.Y)
	if _, ok := constOf(x); ok {
		if op.Op != ssa.OpMul {
			return false
		}
		x, y = y, x
	}
	if x == nil {
		return false
	}
	if _, ok := constOf(x); ok {
		return false
	}
	stride, ok := constOf(y)
	if !ok {
		return false
	}
	if op.Op == ssa.OpShl {
		return stride >= 0 && stride < 8 && 1<<stride == r.options.PointerSize
	}
	return stride == r.options.PointerSize
}

// Follow copies and loop back edges only if all live inputs are loads
// of the very same member. Bound the entire worklist, including cycles.
func (r *recovery) singleFieldSource(id int64) (fieldRef, bool) {
	var ref fieldRef
	found := false
	queue := []int64{id}
	seen := map[int64]bool{}
	budget := r.recursionLimit(32)
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if seen[id] {
			continue
		}
		seen[id] = true
		if source, ok := r.siteField[id]; ok {
			if found && source != ref {
				return fieldRef{}, false
			}
			ref, found = source, true
			continue
		}
		_, v := r.valueOf(id)
		switch val := v.(type) {
		case *ssa.TypeCast:
			if r.typeWidth(id) != r.options.PointerSize {
				return fieldRef{}, false
			}
			queue = append(queue, val.Value)
		case *ssa.Phi:
			if len(val.Edge) == 0 || len(val.Edge) > budget {
				return fieldRef{}, false
			}
			queue = append(queue, val.Edge...)
		default:
			return fieldRef{}, false
		}
		budget--
		if len(queue) > budget {
			return fieldRef{}, false
		}
	}
	return ref, found
}

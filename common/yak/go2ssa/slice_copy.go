package go2ssa

import (
	"math"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

func goSliceLength(v ssa.Value) (int64, bool) {
	var offset int64
	for {
		m, ok := ssa.ToMake(v)
		if !ok || m.Masked() || m.GetType() == nil {
			return 0, false
		}
		if !ssa.IsGoSliceType(m.GetType()) {
			return 0, false
		}
		get := func(id int64) (int64, bool) {
			n, ok := m.GetValueById(id)
			if !ok {
				return 0, false
			}
			c, ok := ssa.ToConstInst(n)
			if !ok || c.Masked() {
				return 0, false
			}
			return c.Int64()
		}
		if m.GetParent() <= 0 {
			if f, ok := m.GetProgram().MemFacts().GetObject(m.GetId()); ok && f.ConstSize >= 0 && f.ElemSize > 0 && f.ConstSize%f.ElemSize == 0 {
				n := f.ConstSize / f.ElemSize
				return n - offset, n >= offset
			}
			return 0, false
		}
		if id := m.GetLow(); id > 0 {
			n, ok := get(id)
			if !ok || n < 0 || n > math.MaxInt64-offset {
				return 0, false
			}
			offset += n
		}
		if id := m.GetHigh(); id > 0 {
			n, ok := get(id)
			return n - offset, ok && n >= offset
		}
		if m.GetParent() >= m.GetId() {
			return 0, false
		}
		v, ok = m.GetValueById(m.GetParent())
		if !ok {
			return 0, false
		}
	}
}

// Builtin copy reads a snapshot even when two slices overlap. Preserve
// the original call and model only the statically known prefix.
func (b *astbuilder) copySliceElements(dst, src ssa.Value) (int64, bool) {
	n, ok := goSliceLength(dst)
	if !ok {
		return 0, false
	}
	m, ok := goSliceLength(src)
	if !ok {
		return 0, false
	}
	if n > m {
		n = m
	}
	if n > 512 {
		b.GetProgram().RecordCompileDiagnostic("member_limit", "", "slice copy exceeds element budget")
		return 0, false
	}
	values := make([]ssa.Value, n)
	for i := range values {
		values[i] = b.ReadMemberCallValue(src, b.EmitConstInstPlaceholder(i))
	}
	for i, v := range values {
		if v != nil {
			variable := b.CreateMemberCallVariable(dst, b.EmitConstInstPlaceholder(i))
			b.AssignVariable(variable, v)
		}
	}
	return n, true
}

// Explicit indices reset the next position. The last element need not
// have the greatest index. An array literal can have implicit zeroes at
// the end, so its declared length takes precedence.
func literalStorageSize(elements []keyValue, declared int, stride int64) int64 {
	var length, next int64
	if declared > 0 {
		length = int64(declared)
	} else {
		for _, item := range elements {
			if item.key != nil {
				key, ok := ssa.ToConstInst(item.key)
				if !ok {
					return -1
				}
				index, ok := key.Int64()
				if !ok || index < 0 {
					return -1
				}
				next = index
			}
			if next == math.MaxInt64 {
				return -1
			}
			next++
			if next > length {
				length = next
			}
		}
	}
	if stride <= 0 || length > math.MaxInt64/stride {
		return -1
	}
	return length * stride
}

func goBuiltin(v ssa.Value, name string) bool {
	if v == nil || !v.IsUndefined() || v.IsMember() || v.GetName() != name {
		return false
	}
	u, ok := ssa.ToUndefined(v)
	return ok && u.Kind == ssa.UndefinedValueInValid
}

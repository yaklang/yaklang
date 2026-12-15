package ssa

import (
	"math"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// A Go slice is a view. Resolve element reads and writes against the
// same storage location, while leaving the view as a first-class value.
// Unknown offsets must not overwrite a specific element of the parent.
func (b *FunctionBuilder) sliceBackingIndex(object, key Value) (Value, Value) {
	if object == nil || (object.GetOpcode() != SSAOpcodeMake && object.GetOpcode() != SSAOpcodePhi && object.GetOpcode() != SSAOpcodeCall) || b.GetLanguage() != ssaconfig.GO {
		return nil, nil
	}
	if m, ok := ToMake(object); ok && m.GetParent() <= 0 {
		return nil, nil
	}
	pos, ok := sliceConstantIndex(key)
	if !ok {
		return nil, nil
	}
	budget := memberCallReadMaxNodes
	root, index, changed := sliceLocation(object, pos, false, &budget, true)
	if budget < 0 {
		b.reportMemberLimit("slice resolution exceeded member budget")
	}
	if !changed || root == nil {
		return nil, nil
	}
	if index != pos {
		key = b.EmitConstInstPlaceholder(index)
	}
	return root, key
}

// The high bound limits this view's length, but not the length of a
// later reslice. For the latter only the full slice's max limits capacity.
func sliceLocation(v Value, pos int64, bounded bool, budget *int, requireGoSlice bool) (Value, int64, bool) {
	changed := false
	for {
		*budget--
		if *budget < 0 || v == nil || v.Masked() {
			return nil, 0, false
		}
		if requireGoSlice && !IsGoSliceType(v.GetType()) {
			return nil, 0, false
		}
		if call, ok := ToCall(v); ok {
			arg, index, hasHigh := returnedSlice(call, pos, bounded, budget, !requireGoSlice)
			if arg == nil {
				return v, pos, changed
			}
			v, pos, bounded, changed = arg, index, hasHigh, true
			continue
		}
		if p, ok := ToPhi(v); ok {
			var root Value
			var slot int64
			for _, edge := range p.Edge {
				if edge <= 0 || edge >= p.GetId() {
					return nil, 0, false
				}
				child, ok := p.GetValueById(edge)
				if !ok {
					return nil, 0, false
				}
				location, i, view := sliceLocation(child, pos, bounded, budget, requireGoSlice)
				if location == nil || root != nil && (!SameValue(root, location) || i != slot) {
					return nil, 0, false
				}
				root, slot, changed = location, i, changed || view
			}
			return root, slot, changed
		}
		m, ok := ToMake(v)
		if !ok || m.GetParent() <= 0 {
			return v, pos, changed
		}
		pos, bounded, ok = translateSliceIndex(m, pos, bounded)
		if !ok {
			return nil, 0, false
		}
		if m.GetParent() >= m.GetId() {
			return nil, 0, false
		}
		v, ok = m.GetValueById(m.GetParent())
		if !ok {
			return nil, 0, false
		}
		changed = true
	}
}

func sliceConstantIndex(key Value) (int64, bool) {
	c, ok := ToConstInst(key)
	if !ok || c.Masked() || !c.IsInteger() {
		return 0, false
	}
	i, ok := c.Int64()
	return i, ok && i >= 0
}

// GoSliceElement returns the canonical address of an element in a Go slice
// view. The index is relative to the view, not to the original allocation.
func GoSliceElement(view Value, index int64) (Value, int64, bool) {
	if index < 0 || view == nil || view.GetOpcode() != SSAOpcodeMake || view.GetProgram() == nil || view.GetProgram().Language != ssaconfig.GO {
		return nil, 0, false
	}
	budget := memberCallReadMaxNodes
	return sliceLocation(view, index, false, &budget, true)
}

func translateSliceIndex(m *Make, pos int64, bounded bool) (int64, bool, bool) {
	if id := m.GetLow(); id > 0 {
		x, ok := m.GetValueById(id)
		if !ok {
			return 0, false, false
		}
		low, ok := sliceConstantIndex(x)
		if !ok || low > math.MaxInt64-pos {
			return 0, false, false
		}
		pos += low
	}
	bound := m.GetStep()
	if m.GetHigh() > 0 && !bounded {
		bound, bounded = m.GetHigh(), true
	}
	if bound > 0 {
		if x, found := m.GetValueById(bound); found {
			if n, ok := sliceConstantIndex(x); ok && pos >= n {
				return 0, false, false
			}
		}
	}

	return pos, bounded, true
}

// Follow only an unambiguous return of a slice view derived from a
// formal. Do not evaluate the method or walk a recursive call graph.
func returnedSlice(call *Call, pos int64, bounded bool, budget *int, identity bool) (Value, int64, bool) {
	if call.Async || call.IsEllipsis {
		return nil, 0, false
	}
	method, _ := call.GetValueById(call.Method)
	fn, ok := ToFunction(method)
	if !ok || (!fn.IsFinished() && !(identity && fn.IsFromDB())) || fn.IsExtern() || len(fn.Return) != 1 {
		return nil, 0, false
	}
	raw, _ := fn.GetValueById(fn.Return[0])
	ret, ok := ToReturn(raw)
	if !ok || len(ret.Results) != 1 {
		return nil, 0, false
	}
	result, _ := ret.GetValueById(ret.Results[0])
	if identity {
		if arg := returnedSequenceArgument(call, fn, result); arg != nil {
			return arg, pos, bounded
		}
	}
	view, ok := ToMake(result)
	for ok && view.GetParent() > 0 && view.GetParent() < view.GetId() && !view.Masked() {
		*budget--
		if *budget < 0 {
			return nil, 0, false
		}
		pos, bounded, ok = translateSliceIndex(view, pos, bounded)
		if !ok {
			return nil, 0, false
		}
		parent, _ := view.GetValueById(view.GetParent())
		if arg := returnedSequenceArgument(call, fn, parent); arg != nil {
			return arg, pos, bounded
		}
		view, ok = ToMake(parent)
	}
	return nil, 0, false
}

// IsGoSliceType recognizes ordinary and named slice types, including
// byte slices represented as the built-in bytes type.
func IsGoSliceType(t Type) bool {
	for depth := 0; t != nil && depth < memberCallReadMaxNodes; depth++ {
		switch typ := t.(type) {
		case *AliasType:
			if typ == nil {
				return false
			}
			t = typ.GetType()
		case *ObjectType:
			return typ != nil && typ.GetTypeKind() == SliceTypeKind
		case *BasicType:
			return typ != nil && typ.GetTypeKind() == BytesTypeKind
		default:
			return false
		}
	}
	return false
}

func returnedSequenceArgument(call *Call, fn *Function, result Value) Value {
	p, ok := ToParameter(result)
	if !ok || p.IsFreeValue || p.Masked() || p.GetFunc() == nil || p.GetFunc().GetId() != fn.GetId() {
		return nil
	}
	index := p.FormalParameterIndex
	if index < 0 || index >= len(call.Args) || call.Args[index] <= 0 || call.Args[index] >= call.GetId() {
		return nil
	}
	arg, _ := call.GetValueById(call.Args[index])
	return arg
}

// ReturnedSequence maps a position in a returned view to its concrete
// sequence factory. This is also available when its caller was compiled
// before the callee had a body.
func ReturnedSequence(view Value, index int64) (Value, int64, bool) {
	if _, ok := ToCall(view); !ok || index < 0 {
		return nil, 0, false
	}
	budget := memberCallReadMaxNodes
	root, slot, ok := sliceLocation(view, index, false, &budget, false)
	if !ok {
		return nil, 0, false
	}
	factory, ok := ToCall(root)
	if !ok || !factory.IsSequenceFactory {
		return nil, 0, false
	}
	return root, slot, true
}

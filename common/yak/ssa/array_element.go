package ssa

import (
	"math"

	"github.com/yaklang/yaklang/common/utils"
)

// ArrayElement resolves C and C++ pointer arithmetic to the original array
// and its element key. A nil index denotes *p. Only fold exact offsets from
// a known array or the address of one of its members. Keep the original
// address SSA intact, including operators with overloaded or unknown types.
func (b *FunctionBuilder) ArrayElement(base, index Value, addresses map[Value]*Variable) (Value, Value) {
	if utils.IsNil(base) {
		return nil, nil
	}
	array := func(v Value) bool {
		if utils.IsNil(v) {
			return false
		}
		t := UnderlyingObjectType(v.GetType())
		return t != nil && t.Kind == SliceTypeKind
	}
	// a[i] and i[a] use the same element.
	if !utils.IsNil(index) && !array(base) && array(index) {
		base, index = index, base
	}
	// Most subscripts already name their array. Keep the original key
	// (and its use range) without synthesizing an equivalent integer.
	if !utils.IsNil(index) && base.GetOpcode() != SSAOpcodeBinOp && array(base) {
		return base, index
	}
	var delta int64
	var symbol Value
	add := func(v Value, neg bool) bool {
		if c, ok := ToConstInst(v); ok {
			n, ok := c.Int64()
			if !ok || neg && n == math.MinInt64 {
				return false
			}
			if neg {
				n = -n
			}
			if (n > 0 && delta > math.MaxInt64-n) || (n < 0 && delta < math.MinInt64-n) {
				return false
			}
			delta += n
			return true
		}
		if neg || symbol != nil || utils.IsNil(v) {
			return false
		}
		symbol = v
		return true
	}
	if !utils.IsNil(index) && !add(index, false) {
		return nil, nil
	}
	var seen map[int64]bool
	for {
		if member := addresses[base]; member != nil {
			obj, key := member.GetMemberCall()
			if !array(obj) || !add(key, false) {
				return nil, nil
			}
			base = obj
			break
		}
		op, ok := ToBinOp(base)
		if !ok || op.Op != OpAdd && op.Op != OpSub {
			break
		}
		if seen == nil {
			seen = make(map[int64]bool)
		}
		if seen[op.GetId()] {
			return nil, nil
		}
		seen[op.GetId()] = true
		left, _ := op.GetValueById(op.X)
		right, _ := op.GetValueById(op.Y)
		if utils.IsNil(left) || utils.IsNil(right) {
			return nil, nil
		}
		if op.Op == OpAdd && (array(right) || addresses[right] != nil) && !array(left) && addresses[left] == nil {
			left, right = right, left
		}
		if !add(right, op.Op == OpSub) {
			return nil, nil
		}
		base = left
	}
	if !array(base) {
		return nil, nil
	}
	if symbol != nil {
		if delta != 0 {
			return nil, nil
		}
		return base, symbol
	}
	if c, ok := ToConstInst(index); ok {
		if n, ok := c.Int64(); ok && n == delta {
			return base, index
		}
	}
	return base, b.EmitConstInst(delta)
}

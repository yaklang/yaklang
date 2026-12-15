package cfamily

import "github.com/yaklang/yaklang/common/yak/ssa"

// ScalarCondition implements the integral subset of C scalar truth.
func ScalarCondition(v ssa.Value) (bool, bool) {
	c, ok := ssa.ReachingConstant(v)
	if !ok {
		return false, false
	}
	if truth, ok := c.GetRawValue().(bool); ok {
		return truth, true
	}
	if c.IsInteger() {
		_, isZero := c.IntInRange(0, 0)
		return !isZero, true
	}
	return false, false
}

// LogicalNot accepts integer operands as well as Boolean comparisons.
// Keep the dependency in the IR when the operand is known.
func LogicalNot(b *ssa.FunctionBuilder, v ssa.Value) ssa.Value {
	if c, ok := ssa.ReachingConstant(v); ok && c.IsInteger() {
		return b.EmitBinOp(ssa.OpEq, v, b.EmitConstInst(0))
	}
	return b.EmitUnOp(ssa.OpNot, v)
}

// Comparison applies integral promotion to Boolean operands. The generic
// SSA constant folder intentionally distinguishes true from the number 1.
func Comparison(b *ssa.FunctionBuilder, op ssa.BinaryOpcode, left, right ssa.Value) ssa.Value {
	switch op {
	case ssa.OpEq, ssa.OpNotEq, ssa.OpLt, ssa.OpLtEq, ssa.OpGt, ssa.OpGtEq:
		if a, ok := ssa.ToConstInst(left); ok && a != nil && a.IsBoolean() {
			return b.EmitBinOpWithConstantFold(op, left, right, compare)
		}
		if a, ok := ssa.ToConstInst(right); ok && a != nil && a.IsBoolean() {
			return b.EmitBinOpWithConstantFold(op, left, right, compare)
		}
	}
	return b.EmitBinOp(op, left, right)
}

func promote(c *ssa.ConstInst) *ssa.ConstInst {
	if c.IsBoolean() {
		if c.Boolean() {
			return ssa.NewConst(1)
		}
		return ssa.NewConst(0)
	}
	return c
}

func compare(a, b *ssa.ConstInst, op ssa.BinaryOpcode) *ssa.ConstInst {
	return ssa.CalcConstBinary(promote(a), promote(b), op)
}

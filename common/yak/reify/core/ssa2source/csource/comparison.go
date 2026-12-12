package csource

import (
	"fmt"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Branches already supply parentheses. Never expand a comparison whose
// value was saved earlier: its inputs need not still be available.
func (e *ssaEmitter) branchCondition(value ssa.Value, negate bool) string {
	id := value.GetId()
	var text string
	if integerComparison(value) && !e.readsComputedName(value) && e.aliasIDs[id] == 0 && !e.loadResultIDs[id] {
		op, _ := ssa.ToBinOp(value)
		left, _ := e.fn.GetValueById(op.X)
		right, _ := e.fn.GetValueById(op.Y)
		e.activeExpr[id]++
		text = e.comparison(op.Op, left, right, 0, negate)
		e.activeExpr[id]--
		if len(text) <= maxInlineExprBytes {
			return text
		}
		text = e.foldedExpression(value, "width")
	} else {
		text = e.expression(value)
	}
	if negate {
		return "!(" + text + ")"
	}
	return text
}

func (e *ssaEmitter) comparison(op ssa.BinaryOpcode, left, right ssa.Value, depth int, negate bool) string {
	left, right = e.comparisonLoad(left, right), e.comparisonLoad(right, left)
	a, b := e.expressionAt(left, depth+1), e.expressionAt(right, depth+1)
	if e.isVec128Value(left) {
		a = vecComparisonOperand(a, right, e)
	}
	if e.isVec128Value(right) {
		b = vecComparisonOperand(b, left, e)
	}
	x, y := e.exprCType(left), e.exprCType(right)
	equality := op == ssa.OpEq || op == ssa.OpNotEq
	// Null constants and compatible pointers can be compared directly.
	pointers := x != nil && y != nil && x.Kind == TypePointer && y.Kind == TypePointer && implicitConversion(x, y)
	if !equality || !(isNullPointerLiteral(a) || isNullPointerLiteral(b) || pointers) {
		a = e.integerOperandText(left, a)
		b = e.integerOperandText(right, b)
	}
	if !e.isSignedOperand(left) && !e.isSignedOperand(right) {
		leftC, leftConst := constInt(left)
		rightC, rightConst := constInt(right)
		if leftConst != rightConst {
			other, cval := left, rightC
			if leftConst {
				other, cval = right, leftC
			}
			otherT := e.valueType(other.GetId())
			if otherT == nil && other != nil && other.GetType() != nil {
				otherT = e.cType(other.GetType())
			}
			if otherT != nil && (otherT.Kind == TypeUInt || otherT.Kind == TypeInt) &&
				(otherT.Bits == 8 || otherT.Bits == 16 || otherT.Bits == 32) &&
				cval < 0 && cval >= -(int64(1)<<(otherT.Bits-1)) {
				mask := (uint64(1) << otherT.Bits) - 1
				masked := uint64(cval) & mask
				lit := "0"
				if masked != 0 {
					lit = fmt.Sprintf("0x%xU", masked)
				}
				if leftConst && uint64(leftC) != masked {
					a = lit
				} else if rightConst && uint64(rightC) != masked {
					b = lit
				}
			}
		}
	}
	if !equality && left != nil && right != nil && e.cType(left.GetType()).Signed && e.cType(right.GetType()).Signed {
		a = signedComparisonOperand(left, a)
		b = signedComparisonOperand(right, b)
	}
	return comparisonText(op, a, b, negate, integerCType(x) && integerCType(y))
}

func vecComparisonOperand(text string, other ssa.Value, e *ssaEmitter) string {
	var dt *CType
	if other != nil {
		if other.GetType() != nil {
			dt = e.cType(other.GetType())
		}
		if dt == nil {
			dt = e.exprCType(other)
		}
	}
	if dt != nil && dt.Kind == TypeFloat {
		if dt.Bits == 32 {
			return fmt.Sprintf("((%s).f32[0])", text)
		}
		return fmt.Sprintf("((%s).f64[0])", text)
	}
	return fmt.Sprintf("((%s).u64[0])", text)
}

func comparisonText(op ssa.BinaryOpcode, a, b string, negate, integers bool) string {
	operator := binaryOperator(op)
	if negate {
		// Unordered floating-point operands make both < and >= false.
		if !integers && op != ssa.OpEq && op != ssa.OpNotEq {
			return "!(" + a + " " + operator + " " + b + ")"
		}
		switch op {
		case ssa.OpEq:
			operator = "!="
		case ssa.OpNotEq:
			operator = "=="
		case ssa.OpLt:
			operator = ">="
		case ssa.OpGt:
			operator = "<="
		case ssa.OpLtEq:
			operator = ">"
		case ssa.OpGtEq:
			operator = "<"
		}
	}
	return a + " " + operator + " " + b
}

// A comparison with a nonnegative integer can use an unsigned load
// directly if its stored value already fits the narrowed operand.
func (e *ssaEmitter) comparisonLoad(v, other ssa.Value) ssa.Value {
	cast, ok := ssa.ToTypeCast(v)
	if !ok || !e.inlineIDs[v.GetId()] || e.aliasIDs[v.GetId()] != 0 {
		return v
	}
	t := e.cType(cast.GetType())
	if t.Kind != TypeUInt || t.Bits >= 64 {
		return v
	}
	if n, ok := constInt(other); !ok || n < 0 || e.renderedPointer(other) {
		return v
	}
	base := e.lowBitsSource(v, t.Bits)
	budget := maxInlineExprDepth
	if base != v && e.unsignedLoadFits(base, t.Bits, &budget) {
		return base
	}
	return v
}

// A register width alone says nothing about its upper bits. Follow
// unsigned copies through every incoming edge and check the actual
// loaded C type, which can differ from the memory effect's type.
func (e *ssaEmitter) unsignedLoadFits(v ssa.Value, bits int64, budget *int) bool {
	if v == nil || *budget <= 0 || e.aliasIDs[v.GetId()] != 0 {
		return false
	}
	*budget--
	if t := e.exprCType(v); t == nil || t.Kind != TypeUInt {
		return false
	}
	if load := e.loadResults[v.GetId()]; load != nil {
		if load.Signed || load.Width == 0 || int64(load.Width) > bits || load.Address == nil ||
			e.deadLoads[v.GetId()] || e.paramNames[v.GetId()] != "" {
			return false
		}
		info := e.analyze(load.Address, 0)
		if info.failed || info.isAbsolute {
			return false
		}
		t := e.lvalueType(info, e.effectType(load))
		return t != nil && t.Kind == TypeUInt && t.Bits <= bits
	}
	if cast, ok := ssa.ToTypeCast(v); ok && e.cType(cast.GetType()).Kind == TypeUInt {
		input, _ := e.fn.GetValueById(cast.Value)
		return e.unsignedLoadFits(input, bits, budget)
	}
	phi, ok := ssa.ToPhi(v)
	if !ok || len(phi.Edge) == 0 {
		return false
	}
	for _, id := range phi.Edge {
		input, _ := e.fn.GetValueById(id)
		if !e.unsignedLoadFits(input, bits, budget) {
			return false
		}
	}
	return true
}

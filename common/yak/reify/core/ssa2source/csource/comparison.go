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

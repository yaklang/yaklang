package python2ssa

import (
	"fmt"
	"math"
	"math/big"
	"strings"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (b *singleFileBuilder) pythonCondition(value ssa.Value) ssa.Value {
	constant, known := ssa.ReachingConstant(value)
	if !known {
		return value
	}
	// Use the literal's type: the string "0" is truthy, unlike numeric zero.
	switch literal := constant.GetRawValue().(type) {
	case bool:
		return value
	case nil:
		return b.EmitConstInst(false)
	case string:
		return b.EmitConstInst(literal != "")
	case float32, float64:
		return b.EmitConstInst(constant.Float() != 0)
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return b.EmitConstInst(constant.Number() != 0)
	default:
		return value
	}
}

func (b *singleFileBuilder) conditionalValue(condition ssa.Value, whenTrue, whenFalse func() ssa.Value) ssa.Value {
	condition = b.pythonCondition(condition)
	if constant, known := ssa.ConstantBoolean(condition); known {
		if constant {
			return whenTrue()
		}
		return whenFalse()
	}
	b.conditionalValues++
	name := fmt.Sprintf("$python.conditional.%d", b.conditionalValues)
	b.AssignVariable(b.CreateLocalVariable(name), b.EmitConstInstNil())
	assign := func(arm func() ssa.Value) func() {
		return func() { b.AssignVariable(b.CreateVariable(name), arm()) }
	}
	branch := b.CreateIfBuilder()
	branch.AppendItem(func() ssa.Value { return condition }, assign(whenTrue))
	branch.SetElse(assign(whenFalse))
	branch.Build()
	return b.ReadValue(name)
}

func (b *singleFileBuilder) EmitBinOp(op ssa.BinaryOpcode, left, right ssa.Value) ssa.Value {
	return b.EmitBinOpWithConstantFold(op, left, right, foldPythonBinary)
}

func pythonInteger(c *ssa.ConstInst) (int64, bool) {
	if c.IsNumber() {
		return c.Number(), true
	}
	if value, ok := c.GetRawValue().(bool); ok {
		if value {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

func foldPythonFloorDivision(x, y *ssa.ConstInst, _ ssa.BinaryOpcode) *ssa.ConstInst {
	left, leftInt := pythonInteger(x)
	right, rightInt := pythonInteger(y)
	if !leftInt || !rightInt || right == 0 || (left == math.MinInt64 && right == -1) {
		return nil
	}
	quotient, remainder := left/right, left%right
	if remainder != 0 && (remainder < 0) != (right < 0) {
		quotient--
	}
	return ssa.NewConst(quotient)
}

func foldPythonBinary(x, y *ssa.ConstInst, op ssa.BinaryOpcode) *ssa.ConstInst {
	if x.IsBoolean() && y.IsBoolean() && (op == ssa.OpLogicAnd || op == ssa.OpLogicOr) {
		return ssa.CalcConstBinary(x, y, op)
	}
	left, leftInt := pythonInteger(x)
	right, rightInt := pythonInteger(y)
	if leftInt && rightInt {
		switch op {
		case ssa.OpAdd, ssa.OpSub, ssa.OpMul:
			a, b := big.NewInt(left), big.NewInt(right)
			switch op {
			case ssa.OpAdd:
				a.Add(a, b)
			case ssa.OpSub:
				a.Sub(a, b)
			case ssa.OpMul:
				a.Mul(a, b)
			}
			if a.IsInt64() {
				return ssa.NewConst(a.Int64())
			}
			return nil
		case ssa.OpDiv:
			if right == 0 {
				return nil
			}
			value, _ := big.NewRat(left, right).Float64()
			return ssa.NewConst(value)
		case ssa.OpMod:
			if right == 0 {
				return nil
			}
			remainder := left % right
			if remainder != 0 && (remainder < 0) != (right < 0) {
				remainder += right
			}
			return ssa.NewConst(remainder)
		case ssa.OpPow, ssa.OpShl:
			return nil // The result may exceed the integer range of the IR.
		default:
			return ssa.CalcConstBinary(ssa.NewConst(left), ssa.NewConst(right), op)
		}
	}
	if x.IsString() && y.IsString() && ssa.IsCompareOpcode(op) {
		return comparePythonConstants(strings.Compare(x.VarString(), y.VarString()), op)
	}
	if ssa.IsCompareOpcode(op) && (leftInt || x.IsFloat()) && (rightInt || y.IsFloat()) {
		a := new(big.Rat).SetFloat64(x.Float())
		if leftInt {
			a = new(big.Rat).SetInt64(left)
		}
		b := new(big.Rat).SetFloat64(y.Float())
		if rightInt {
			b = new(big.Rat).SetInt64(right)
		}
		if a != nil && b != nil {
			return comparePythonConstants(a.Cmp(b), op)
		}
	}
	return ssa.CalcConstBinary(x, y, op)
}

func comparePythonConstants(cmp int, op ssa.BinaryOpcode) *ssa.ConstInst {
	switch op {
	case ssa.OpEq:
		return ssa.NewConst(cmp == 0)
	case ssa.OpNotEq:
		return ssa.NewConst(cmp != 0)
	case ssa.OpLt:
		return ssa.NewConst(cmp < 0)
	case ssa.OpLtEq:
		return ssa.NewConst(cmp <= 0)
	case ssa.OpGt:
		return ssa.NewConst(cmp > 0)
	case ssa.OpGtEq:
		return ssa.NewConst(cmp >= 0)
	default:
		return nil
	}
}

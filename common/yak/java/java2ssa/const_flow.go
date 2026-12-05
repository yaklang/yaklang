package java2ssa

import (
	"unicode/utf16"

	javaparser "github.com/yaklang/yaklang/common/yak/java/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (y *singleFileBuilder) EmitBinOp(op ssa.BinaryOpcode, left, right ssa.Value) ssa.Value {
	return y.FunctionBuilder.EmitBinOpWithConstantFold(op, left, right, foldJavaBinary)
}

func foldJavaBinary(x, y *ssa.ConstInst, op ssa.BinaryOpcode) *ssa.ConstInst {
	if x.IsNumber() && y.IsNumber() {
		_, leftLong := x.GetRawValue().(int64)
		_, rightLong := y.GetRawValue().(int64)
		result := ssa.CalcConstBinary(x, y, op)
		if result != nil && result.IsNumber() && !leftLong && !rightLong {
			return ssa.NewConst(int(int32(result.Number())))
		}
		return result
	}
	if (op == ssa.OpEq || op == ssa.OpNotEq) && x.IsString() && y.IsString() && (x.Origin != 0 || y.Origin != 0) {
		// A folded concatenation can represent a freshly allocated String.
		return nil
	}
	return ssa.CalcConstBinary(x, y, op)
}

func foldJavaShift(left, right *ssa.ConstInst, op ssa.BinaryOpcode, unsigned bool) *ssa.ConstInst {
	if !left.IsNumber() || !right.IsNumber() {
		return nil
	}
	if x, long := left.GetRawValue().(int64); long {
		count := right.Number() & 63
		if op == ssa.OpShl {
			return ssa.NewConst(x << count)
		}
		if unsigned {
			return ssa.NewConst(int64(uint64(x) >> count))
		}
		return ssa.NewConst(x >> count)
	}
	x := int32(left.Number())
	count := right.Number() & 31
	if op == ssa.OpShl {
		return ssa.NewConst(int(x << count))
	}
	if unsigned {
		return ssa.NewConst(int(int32(uint32(x) >> count)))
	}
	return ssa.NewConst(int(x >> count))
}

func (y *singleFileBuilder) EmitUnOp(op ssa.UnaryOpcode, value ssa.Value) ssa.Value {
	if constant, known := ssa.ReachingConstant(value); known && constant.IsNumber() {
		if result := ssa.CalcConstUnary(constant, op); result != nil && result.IsNumber() {
			if _, long := constant.GetRawValue().(int64); !long {
				return y.EmitConstInst(int(int32(result.Number())))
			}
		}
	}
	return y.FunctionBuilder.EmitUnOp(op, value)
}

func constantCharAt(receiver, index ssa.Value) (uint16, bool) {
	text, textKnown := ssa.ReachingConstant(receiver)
	position, indexKnown := ssa.ReachingConstant(index)
	if !textKnown || !text.IsString() || !indexKnown || !position.IsNumber() {
		return 0, false
	}
	units := utf16.Encode([]rune(text.VarString()))
	i := position.Number()
	if i < 0 || i >= int64(len(units)) {
		return 0, false
	}
	return units[i], true
}

func (y *singleFileBuilder) constantSwitchCase(condition ssa.Value, cases []javaparser.IExpressionListContext) (int, bool) {
	target, known := ssa.ReachingConstant(condition)
	if !known || (!target.IsNumber() && !target.IsString()) {
		return 0, false
	}
	// Only literal labels can be evaluated here without lowering code in a
	// different scope from the original switch builder.
	var labels [][]javaparser.IExpressionContext
	for _, raw := range cases {
		list, ok := raw.(*javaparser.ExpressionListContext)
		if !ok || list == nil {
			return 0, false
		}
		expressions := list.AllExpression()
		for _, expression := range expressions {
			primary, ok := expression.(*javaparser.PrimaryExpressionContext)
			if !ok || primary.Primary().(*javaparser.PrimaryContext).Literal() == nil {
				return 0, false
			}
		}
		labels = append(labels, expressions)
	}
	for index, expressions := range labels {
		for _, expression := range expressions {
			label, known := ssa.ReachingConstant(y.VisitExpression(expression))
			if !known {
				return 0, false
			}
			equal := ssa.CalcConstBinary(target, label, ssa.OpEq)
			if equal == nil {
				return 0, false
			}
			if equal.Boolean() {
				return index, true
			}
		}
	}
	return len(cases), true
}

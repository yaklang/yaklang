package java2ssa

import (
	"unicode/utf16"

	javaparser "github.com/yaklang/yaklang/common/yak/java/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (y *singleFileBuilder) EmitBinOp(op ssa.BinaryOpcode, left, right ssa.Value) ssa.Value {
	if op == ssa.OpEq || op == ssa.OpNotEq {
		if isJavaNull(left) && y.javaNonNull(right) || isJavaNull(right) && y.javaNonNull(left) {
			return y.EmitConstInst(op == ssa.OpNotEq)
		}
	}
	return y.FunctionBuilder.EmitBinOpWithConstantFold(op, left, right, foldJavaBinary)
}

// Record a fact about the SSA result on normal completion. The call remains
// in the program, including its operands and any exceptional control flow.
func (y *singleFileBuilder) recordNonNull(v ssa.Value) {
	if v == nil || v.GetId() <= 0 {
		return
	}
	if y.nonNullResults == nil {
		y.nonNullResults = make(map[int64]struct{})
	}
	y.nonNullResults[v.GetId()] = struct{}{}
}

func (y *singleFileBuilder) knownNonNullResult(v ssa.Value) bool {
	if v == nil || v.GetFunc() != y.Function || v.IsMember() {
		return false
	}
	_, ok := y.nonNullResults[v.GetId()]
	return ok
}

// Match the unresolved package-qualified JDK symbol. An instance variable,
// parameter, field or source-defined class can have the same spelling.
func qualifiedJavaSymbol(v ssa.Value, parts ...string) bool {
	for i := len(parts) - 1; i >= 0; i-- {
		u, ok := ssa.ToUndefined(v)
		if !ok {
			return false
		}
		if i == 0 {
			return !u.IsMember() && u.Kind == ssa.UndefinedValueInValid && u.GetName() == parts[0]
		}
		pairs := u.GetObjectKeyPairs()
		if len(pairs) != 1 {
			return false
		}
		key, ok := ssa.ToConstInst(pairs[0].Key)
		if !ok || key.GetRawValue() != parts[i] {
			return false
		}
		v = pairs[0].Object
	}
	return false
}

func isJavaNull(v ssa.Value) bool {
	c, ok := ssa.ReachingConstant(v)
	return ok && c.GetRawValue() == nil
}

// At a join following "if (x == null) x = ...", the old definition of x
// reaches the join only on the non-null edge. Check the actual branch target
// and operand identity before using that refinement.
func (y *singleFileBuilder) javaNonNull(v ssa.Value) bool {
	if y.knownNonNullResult(v) {
		return true
	}
	phi, ok := ssa.ToPhi(v)
	if !ok || phi.IsMember() || len(phi.Edge) != 2 || len(phi.LoopCarriedEdges) != 0 {
		return false
	}
	block := phi.GetBlock()
	if block == nil || len(block.Preds) != len(phi.Edge) {
		return false
	}
	for i, id := range phi.Edge {
		incoming, ok := phi.GetValueById(id)
		if !ok || incoming.IsMember() {
			return false
		}
		if c, known := ssa.ReachingConstant(incoming); known && c.GetRawValue() != nil {
			continue
		}
		if y.knownNonNullResult(incoming) {
			continue
		}
		predInst, _ := phi.GetValueById(block.Preds[i])
		pred, ok := ssa.ToBasicBlock(predInst)
		if !ok || len(pred.Insts) == 0 {
			return false
		}
		last, _ := phi.GetInstructionById(pred.Insts[len(pred.Insts)-1])
		branch, ok := ssa.ToIfInstruction(last)
		if !ok {
			return false
		}
		cond, _ := phi.GetValueById(branch.Cond)
		cmp, ok := ssa.ToBinOp(cond)
		if !ok || !(cmp.Op == ssa.OpEq && branch.False == block.GetId() ||
			cmp.Op == ssa.OpNotEq && branch.True == block.GetId()) {
			return false
		}
		lhs, _ := cmp.GetValueById(cmp.X)
		rhs, _ := cmp.GetValueById(cmp.Y)
		if !(cmp.X == id && isJavaNull(rhs) || cmp.Y == id && isJavaNull(lhs)) {
			return false
		}
	}
	return true
}

func foldJavaBinary(x, y *ssa.ConstInst, op ssa.BinaryOpcode) *ssa.ConstInst {
	if _, leftInt := x.Int64(); leftInt {
		if _, rightInt := y.Int64(); rightInt {
			_, leftLong := x.GetRawValue().(int64)
			_, rightLong := y.GetRawValue().(int64)
			result := ssa.CalcConstBinary(x, y, op)
			if result != nil && !leftLong && !rightLong {
				if n, ok := result.Int64(); ok {
					return ssa.NewConst(int(int32(n)))
				}
			}
			return result
		}
	}
	if (op == ssa.OpEq || op == ssa.OpNotEq) && x.IsString() && y.IsString() && (x.Origin != 0 || y.Origin != 0) {
		// A folded concatenation can represent a freshly allocated String.
		return nil
	}
	return ssa.CalcConstBinary(x, y, op)
}

func foldJavaShift(left, right *ssa.ConstInst, op ssa.BinaryOpcode, unsigned bool) *ssa.ConstInst {
	leftVal, leftOK := left.Int64()
	rightVal, rightOK := right.Int64()
	if !leftOK || !rightOK {
		return nil
	}
	if x, long := left.GetRawValue().(int64); long {
		count := rightVal & 63
		if op == ssa.OpShl {
			return ssa.NewConst(x << count)
		}
		if unsigned {
			return ssa.NewConst(int64(uint64(x) >> count))
		}
		return ssa.NewConst(x >> count)
	}
	x := int32(leftVal)
	count := rightVal & 31
	if op == ssa.OpShl {
		return ssa.NewConst(int(x << count))
	}
	if unsigned {
		return ssa.NewConst(int(int32(uint32(x) >> count)))
	}
	return ssa.NewConst(int(x >> count))
}

func (y *singleFileBuilder) EmitUnOp(op ssa.UnaryOpcode, value ssa.Value) ssa.Value {
	if constant, known := ssa.ReachingConstant(value); known && constant.IsInteger() {
		if result := ssa.CalcConstUnary(constant, op); result != nil {
			if n, ok := result.Int64(); ok {
				if _, long := constant.GetRawValue().(int64); !long {
					return y.EmitConstInst(int(int32(n)))
				}
			}
		}
	}
	return y.FunctionBuilder.EmitUnOp(op, value)
}

func constantCharAt(receiver, index ssa.Value) (uint16, bool) {
	text, textKnown := ssa.ReachingConstant(receiver)
	position, indexKnown := ssa.ReachingConstant(index)
	if !textKnown || !text.IsString() || !indexKnown {
		return 0, false
	}
	units := utf16.Encode([]rune(text.VarString()))
	i, ok := position.Index(len(units))
	if !ok {
		return 0, false
	}
	return units[i], true
}

func (y *singleFileBuilder) constantSwitchCase(condition ssa.Value, cases []javaparser.IExpressionListContext, nullCase int) (int, bool) {
	target, known := ssa.ReachingConstant(condition)
	if !known {
		return 0, false
	}
	if target.GetRawValue() == nil {
		return nullCase, nullCase >= 0
	}
	if !target.IsInteger() && !target.IsString() {
		return 0, false
	}
	for index, list := range cases {
		if index == nullCase {
			continue
		}
		if list == nil {
			return 0, false
		}
		for _, expr := range list.AllExpression() {
			primary, ok := expr.(*javaparser.PrimaryExpressionContext)
			if !ok {
				return 0, false
			}
			var value ssa.Value
			switch p := primary.Primary(); {
			case p.Literal() != nil:
				value = y.VisitLiteral(p.Literal())
			case p.Identifier() != nil:
				value = y.PeekValue(p.Identifier().GetText())
				if value == nil || value.IsMember() || value.GetFunc() != y.Function {
					return 0, false
				}
			default:
				return 0, false
			}
			label, ok := ssa.ReachingConstant(value)
			if !ok {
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

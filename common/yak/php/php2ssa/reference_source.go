package php2ssa

import (
	"github.com/yaklang/yaklang/common/utils"
	phpparser "github.com/yaklang/yaklang/common/yak/php/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Resolve a reference as an lvalue once. Replaying the expression to
// recover the key of an element could repeat an increment or a call.
func (y *builder) referenceSource(raw phpparser.IFlexiVariableContext) (ssa.Value, *referenceCell) {
	if name, ok := y.getSimpleFlexiVariableRawName(raw); ok {
		return y.VisitRightValue(raw), y.localCell(name)
	}
	v := y.VisitLeftVariable(raw)
	if v == nil {
		return y.VisitRightValue(raw), nil
	}
	if !v.IsMemberCall() {
		return y.ReadValue(v.GetName()), nil
	}
	owner, key := v.GetMemberCall()
	value := y.ReadMemberCallValue(owner, key)
	return value, y.slotCell(owner, key)
}

func (y *builder) slotCell(owner, key ssa.Value) *referenceCell {
	k, ok := phpSlotKey(owner, key)
	if !ok {
		return nil
	}
	cell := y.sharedCell(owner, key)
	if cell == nil {
		cell = &referenceCell{}
		y.attachCell(owner, key, k, cell)
	}
	return cell
}

func (y *builder) referenceExpression(expr phpparser.IExpressionContext) (ssa.Value, *referenceCell) {
	if v, ok := expr.(*phpparser.VariableExpressionContext); ok {
		return y.referenceSource(v.FlexiVariable())
	}
	return y.VisitExpression(expr), nil
}

func (y *builder) assignReference(left *ssa.Variable, value ssa.Value, cell *referenceCell) {
	if left == nil || utils.IsNil(value) {
		return
	}
	if left.IsMemberCall() {
		owner, key := left.GetMemberCall()
		if k, ok := phpSlotKey(owner, key); ok {
			y.attachCell(owner, key, k, cell)
		}
	}
	y.AssignVariable(left, value)
}

func referenceVariable(expr phpparser.IExpressionContext, chain phpparser.IChainContext) phpparser.IFlexiVariableContext {
	if chain != nil {
		return chain.FlexiVariable()
	}
	if v, ok := expr.(*phpparser.VariableExpressionContext); ok && v.Ampersand() != nil {
		return v.FlexiVariable()
	}
	return nil
}

package php2ssa

import (
	"github.com/yaklang/yaklang/common/log"
	phpparser "github.com/yaklang/yaklang/common/yak/php/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (y *builder) branchLevel(expr phpparser.IExpressionContext) int {
	if expr == nil {
		return 1
	}
	if n, ok := ssa.EvalConstIntValue(y.VisitExpression(expr)); ok && n > 0 && int64(int(n)) == n {
		return int(n)
	}
	return 0
}

func (y *builder) VisitBreakStatement(raw phpparser.IBreakStatementContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.BreakStatementContext)
	if i == nil {
		return nil
	}
	if !y.BreakLevel(y.branchLevel(i.Expression())) {
		// Keep the existing diagnostic tag for unqualified breaks.
		var tag ssa.ErrorTag = "break"
		if i.Expression() == nil {
			tag = "break statement not in loop or switch: raw %v"
		}
		y.NewError(ssa.Error, tag, "no matching target for %s", i.GetText())
	}
	return nil
}

func (y *builder) VisitReturnStatement(raw phpparser.IReturnStatementContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.ReturnStatementContext)
	if i == nil {
		return nil
	}
	if y.GetProgram().CurrentIncludingStack != nil && y.GetProgram().CurrentIncludingStack.Len() > 0 {
		log.Info("include stack length > 0,no emit return")
		return nil
	}
	if r := i.Expression(); r != nil {
		return y.EmitReturn([]ssa.Value{y.VisitExpression(r)})
	}
	return y.EmitReturn([]ssa.Value{y.EmitConstInstNil()})
}

func (y *builder) VisitYieldExpression(raw phpparser.IYieldExpressionContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.YieldExpressionContext)
	if i == nil {
		return nil
	}

	// Evaluate key and payload in source order. The value of the expression
	// comes from the resumer or the delegated generator's return.
	for _, expr := range i.AllExpression() {
		y.VisitExpression(expr)
	}
	return y.EmitUndefined("yield.result")
}

func (y *builder) VisitGotoStatement(raw phpparser.IGotoStatementContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.GotoStatementContext)
	if i == nil {
		return nil
	}

	return nil
}

func (y *builder) VisitEmptyStatement(raw phpparser.IEmptyStatement_Context) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.EmptyStatement_Context)
	if i == nil {
		return nil
	}

	return nil
}

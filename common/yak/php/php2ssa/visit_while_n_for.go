package php2ssa

import (
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/utils"
	phpparser "github.com/yaklang/yaklang/common/yak/php/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (y *builder) VisitWhileStatement(raw phpparser.IWhileStatementContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.WhileStatementContext)
	if i == nil {
		return nil
	}
	loopBuilder := y.CreateLoopBuilder()
	loopBuilder.SetCondition(func() ssa.Value {
		return y.VisitParentheses(i.Parentheses())
	})
	loopBuilder.SetBody(func() {
		if i.Colon() != nil {
			y.VisitInnerStatementList(i.InnerStatementList())
		} else {
			y.VisitStatement(i.Statement())
		}
	})
	loopBuilder.Finish()
	return nil
}

func (y *builder) VisitDoWhileStatement(raw phpparser.IDoWhileStatementContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.DoWhileStatementContext)
	if i == nil {
		return nil
	}
	loopBuilder := y.CreateLoopBuilder()
	loopBuilder.SetPostTest(true)
	loopBuilder.SetCondition(func() ssa.Value { return y.VisitParentheses(i.Parentheses()) })
	loopBuilder.SetBody(func() { y.VisitStatement(i.Statement()) })
	loopBuilder.Finish()
	return nil
}

func (y *builder) VisitForStatement(raw phpparser.IForStatementContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.ForStatementContext)
	if i == nil {
		return nil
	}
	loopBuilder := y.CreateLoopBuilder()
	if i.ForInit() != nil {
		loopBuilder.SetFirst(func() []ssa.Value {
			return y.VisitForInit(i.ForInit())
		})
	}
	// Evaluate the entire condition list for its effects. Only the last
	// expression controls entry, and an omitted condition is true.
	loopBuilder.SetCondition(func() ssa.Value {
		if exprs := i.ExpressionList(); exprs != nil {
			if values := y.VisitExpressionList(exprs); len(values) != 0 {
				return values[len(values)-1]
			}
		}
		return y.EmitConstInst(true)
	})
	if i.ForUpdate() != nil {
		loopBuilder.SetThird(func() []ssa.Value {
			return y.VisitForUpdate(i.ForUpdate())
		})
	}
	loopBuilder.SetBody(func() {
		if i.Statement() != nil {
			y.VisitStatement(i.Statement())
		} else {
			y.VisitInnerStatementList(i.InnerStatementList())
		}
	})
	loopBuilder.Finish()
	return nil
}

func (y *builder) VisitForInit(raw phpparser.IForInitContext) []ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.ForInitContext)
	if i == nil {
		return nil
	}
	return y.VisitExpressionList(i.ExpressionList())
}

func (y *builder) VisitForUpdate(raw phpparser.IForUpdateContext) []ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.ForUpdateContext)
	if i == nil {
		return nil
	}
	return y.VisitExpressionList(i.ExpressionList())
}

func (y *builder) VisitContinueStatement(raw phpparser.IContinueStatementContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.ContinueStatementContext)
	if i == nil {
		return nil
	}
	if !y.ContinueLevel(y.branchLevel(i.Expression())) {
		y.NewError(ssa.Error, "continue", "no matching target for %s", i.GetText())
	}
	return nil
}

func (y *builder) VisitForeachStatement(raw phpparser.IForeachStatementContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.ForeachStatementContext)
	if i == nil {
		return nil
	}
	loop := y.CreateLoopBuilder()
	var value ssa.Value
	if i.Expression() != nil {
		value = y.VisitExpression(i.Expression())
	} else if i.Chain() != nil {
		value = y.VisitChain(i.Chain())
	}
	staticKey, staticField := y.foreachSingleStaticPair(value)
	var unpack antlr.Tree
	switch {
	case i.ArrayDestructuring() != nil:
		unpack = i.ArrayDestructuring()
	case i.AssignmentList() != nil:
		unpack = i.AssignmentList()
	case i.ForeachValue() != nil:
		unpack = i.ForeachValue().ArrayDestructuring()
	case i.Assignable() != nil && i.Assignable().ArrayCreation() != nil:
		unpack = i.Assignable().ArrayCreation().ArrayItemList()
	}
	var selected []destructuredItem
	single := unpack != nil && y.isArray(value) && y.isArray(staticField) && !value.Masked() && !staticField.Masked()
	loop.SetFirst(func() []ssa.Value {
		// A single literal element is a snapshot. Reading its fields in
		// the unsealed loop condition would introduce temporary phi nodes,
		// obscuring the array shape of a nested slot during lowering.
		if single {
			selected = y.selectArrayItems(staticField, unpack.GetChildren())
		}
		return []ssa.Value{value}
	})
	loop.SetCondition(func() ssa.Value {
		// A nil iterable (e.g. an expression that failed to compile or an
		// undefined variable) must terminate the loop instead of panicking in
		// NewNext. See ssa.NewNext nil guard.
		if utils.IsNil(value) {
			return y.EmitConstInst(false)
		}
		// The first target is the key only when a keyed value follows it.
		// Both list(...) and [...] bind the individual fields of an element.
		var target, element *ssa.Variable
		if a := i.Assignable(); a != nil && a.Chain() != nil {
			target = y.VisitChainLeft(a.Chain())
		}
		if fv := i.ForeachValue(); fv != nil && fv.Chain() != nil {
			element = y.VisitChainLeft(fv.Chain())
		}
		keyed := target != nil && (element != nil || unpack != nil)
		var key, field, ok ssa.Value
		if keyed {
			key, field, ok = y.EmitNext(value, false)
		} else {
			field, ok = y.EmitNextField(value, false)
		}
		if !utils.IsNil(staticKey) && !utils.IsNil(staticField) {
			key, field = staticKey, staticField
		}
		if keyed {
			y.AssignVariable(target, key)
		} else {
			element = target
		}
		if single {
			y.assignArrayItems(selected)
		} else if unpack != nil {
			y.unpackArray(field, unpack.GetChildren())
		} else if element != nil {
			y.AssignVariable(element, field)
		}
		if utils.IsNil(ok) {
			ok = y.EmitConstInst(true)
			// b.NewError(ssa.Warn, TAG, "loop condition expression is nil, default is true")
		}
		return ok
	})
	loop.SetBody(func() {
		if i.Statement() != nil {
			y.VisitStatement(i.Statement())
		} else {
			y.VisitInnerStatementList(i.InnerStatementList())
		}
	})
	loop.Finish()
	return nil
}

func (y *builder) foreachSingleStaticPair(value ssa.Value) (ssa.Value, ssa.Value) {
	if utils.IsNil(value) {
		return nil, nil
	}
	pairs := ssa.GetLastWinsMemberPairs(value)
	if len(pairs) != 1 || utils.IsNil(pairs[0].Member) {
		return nil, nil
	}
	// A constructor can have indexed members as well as the original
	// argument list. Retain its provenance only for the original element;
	// an overwrite or unset severs that relationship.
	if call, ok := ssa.ToCall(value); ok && len(call.Args) == 1 && call.Args[0] == pairs[0].Member.GetId() && y.isArray(call) {
		pairs[0].Member.AddMask(value)
	}
	return pairs[0].Key, pairs[0].Member
}

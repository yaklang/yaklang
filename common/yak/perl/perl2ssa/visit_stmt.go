package perl2ssa

import (
	"fmt"
	"strings"

	perlparser "github.com/yaklang/yaklang/common/yak/perl/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (v *perlVisitor) conditionValue(op, cond string, condCtx perlparser.IExpressionContext) ssa.Value {
	val := v.nilValue(v.eval(condCtx))
	if strings.EqualFold(op, "unless") || strings.EqualFold(cond, "until") {
		return v.EmitUnOp(ssa.OpNot, val)
	}
	return val
}

func (v *perlVisitor) visitConditionalStatement(n *perlparser.Conditional_statementContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	op := ""
	if tok := n.GetOperator(); tok != nil {
		op = tok.GetText()
	}
	ib := v.CreateIfBuilder()
	ib.SetCondition(func() ssa.Value {
		return v.conditionValue(op, "", n.GetCondition())
	}, func() {
		v.evalBlock(n.GetBlock())
	})
	// An elsif predicate is only evaluated on the preceding false edge.
	// Keep its join separate, just as for an explicitly nested if.
	var fallback func()
	if ec, ok := n.Else_clause().(*perlparser.ElseContext); ok {
		fallback = func() { v.evalBlock(ec.GetBlock()) }
	}
	clauses := n.AllElsif_clause()
	for i := len(clauses) - 1; i >= 0; i-- {
		elsif, ok := clauses[i].(*perlparser.ElsifContext)
		if !ok {
			continue
		}
		next := fallback
		fallback = func() {
			branch := v.CreateIfBuilder()
			branch.SetCondition(func() ssa.Value { return v.eval(elsif.GetCondition()) }, func() { v.evalBlock(elsif.GetBlock()) })
			branch.SetElse(next)
			branch.Build()
		}
	}
	ib.SetElse(fallback)
	ib.Build()
	return v.EmitConstInstNil()
}

func (v *perlVisitor) visitGiven(n perlparser.IGiven_statementContext) {
	defer v.SetRange(n)()
	sw := v.BuildSwitch()
	sw.AutoBreak, sw.MatchLabels = true, true
	sw.BuildCondition(func() ssa.Value {
		subject := v.nilValue(v.eval(n.Expression()))
		v.AssignVariable(v.CreateLocalVariable("$_"), subject)
		return subject
	})
	arms := n.AllWhen_clause()
	sw.BuildCaseSize(len(arms))
	sw.SetCase(func(i int) []ssa.Value {
		arm := arms[i]
		defer v.SetRange(arm)()
		if arm.NUMBER() != nil {
			return []ssa.Value{v.numberValue(arm.NUMBER().GetText())}
		}
		return []ssa.Value{v.EmitConstInst(v.stringValue(arm.GetLabel().GetText()))}
	})
	sw.BuildBody(func(i int) { v.evalBlock(arms[i].Block_stmt()) })
	if body := n.Block_stmt(); body != nil {
		sw.BuildDefault(func() { v.evalBlock(body) })
	}
	sw.Finish()
}

func (v *perlVisitor) visitPostfixConditional(n *perlparser.Postfix_conditional_statementContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	cond := n.GetCondition()
	var body perlparser.IExpressionContext
	for _, expr := range n.AllExpression() {
		if expr != nil && expr != cond {
			body = expr
			break
		}
	}
	if body == nil {
		return v.EmitConstInstNil()
	}
	op := ""
	if tok := n.GetOperator(); tok != nil {
		op = tok.GetText()
	}
	tmp := fmt.Sprintf("__postcond_%d", n.GetSourceInterval().Start)
	v.AssignVariable(v.CreateVariable(tmp), v.EmitConstInstNil())
	ib := v.CreateIfBuilder()
	ib.SetCondition(func() ssa.Value {
		return v.conditionValue(op, "", cond)
	}, func() {
		v.assignName(tmp, v.eval(body))
	})
	ib.Build()
	return v.lookupTemp(tmp)
}

func (v *perlVisitor) visitLoop(n *perlparser.Loop_statementContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	until := n.UNTIL() != nil
	cond := n.GetCondition()
	body := n.GetBlock()
	lb := v.CreateLoopBuilder()
	lb.SetCondition(func() ssa.Value {
		val := v.nilValue(v.eval(cond))
		if until {
			return v.EmitUnOp(ssa.OpNot, val)
		}
		return val
	})
	lb.SetBody(func() { v.evalBlock(body) })
	lb.Finish()
	return v.EmitConstInstNil()
}

func (v *perlVisitor) visitCStyleFor(n *perlparser.Cstyle_for_statementContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	initCtx := n.GetInitialiser()
	condCtx := n.GetCondition()
	iterCtx := n.GetIterator()
	body := n.GetBlock()
	lb := v.CreateLoopBuilder()
	lb.SetFirst(func() []ssa.Value {
		if initCtx != nil {
			v.eval(initCtx)
		}
		return nil
	})
	lb.SetCondition(func() ssa.Value {
		if condCtx == nil {
			return v.EmitConstInst(true)
		}
		return v.nilValue(v.eval(condCtx))
	})
	lb.SetBody(func() { v.evalBlock(body) })
	lb.SetThird(func() []ssa.Value {
		if iterCtx != nil {
			v.eval(iterCtx)
		}
		return nil
	})
	lb.Finish()
	return v.EmitConstInstNil()
}

func (v *perlVisitor) visitForStatement(n *perlparser.For_statementContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	name := ""
	if n.GetVariable() != nil {
		names := v.collectDeclNames(n.GetVariable())
		if len(names) > 0 {
			name = names[0]
		}
	}
	listCtx := n.GetList()
	body := n.GetBlock()
	lb := v.CreateLoopBuilder()
	if listCtx != nil && len(listCtx.AllExpression()) == 1 {
		if b, ok := listCtx.AllExpression()[0].(*perlparser.Binary_expressionContext); ok && b != nil {
			op := ""
			if tok := b.GetOperator(); tok != nil {
				op = tok.GetText()
			}
			if op == ".." {
				start := v.nilValue(v.eval(b.GetLeft()))
				end := v.nilValue(v.eval(b.GetRight()))
				lb.SetIntegerRange(name, start, end, true)
				lb.SetBody(func() { v.evalBlock(body) })
				lb.Finish()
				return v.EmitConstInstNil()
			}
		}
	}
	iterable := v.nilValue(v.evalListValuesContext(listCtx))
	lb.SetIterator(name, iterable)
	lb.SetBody(func() { v.evalBlock(body) })
	lb.Finish()
	return v.EmitConstInstNil()
}

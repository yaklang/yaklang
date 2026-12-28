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
	for _, raw := range n.AllElsif_clause() {
		e, ok := raw.(*perlparser.ElsifContext)
		if !ok || e == nil {
			continue
		}
		elsif := e
		ib.SetCondition(func() ssa.Value {
			return v.nilValue(v.eval(elsif.GetCondition()))
		}, func() {
			v.evalBlock(elsif.GetBlock())
		})
	}
	if ec, ok := n.Else_clause().(*perlparser.ElseContext); ok && ec != nil {
		ib.SetElse(func() { v.evalBlock(ec.GetBlock()) })
	}
	ib.Build()
	return v.EmitConstInstNil()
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

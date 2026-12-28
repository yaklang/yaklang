package rlang

import (
	rparser "github.com/yaklang/yaklang/common/yak/rlang/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (v *rVisitor) visitFor(n *rparser.For_statementContext) {
	if n == nil {
		return
	}
	name := ""
	if n.GetVariable() != nil {
		name = n.GetVariable().GetText()
	}
	seq := n.GetSequence()
	body := n.GetBody()
	lb := v.CreateLoopBuilder()
	if bin, ok := seq.(*rparser.Binary_operatorContext); ok && tokenText(bin.GetOperator()) == ":" {
		start := v.nilValue(v.eval(bin.GetLhs()))
		end := v.nilValue(v.eval(bin.GetRhs()))
		lb.SetIntegerRange(name, start, end, true)
		lb.SetBody(func() {
			if body != nil {
				v.eval(body)
			}
		})
		lb.Finish()
		return
	}
	iterable := v.nilValue(v.eval(seq))
	lb.SetIterator(name, iterable)
	lb.SetBody(func() {
		if body != nil {
			v.eval(body)
		}
	})
	lb.Finish()
}

func (v *rVisitor) visitWhile(n *rparser.While_statementContext) {
	if n == nil {
		return
	}
	cond := n.GetCondition()
	body := n.GetBody()
	lb := v.CreateLoopBuilder()
	lb.SetCondition(func() ssa.Value {
		if c := v.eval(cond); c != nil {
			return c
		}
		return v.EmitConstInst(false)
	})
	lb.SetBody(func() {
		if body != nil {
			v.eval(body)
		}
	})
	lb.Finish()
}

func (v *rVisitor) visitRepeat(n *rparser.Repeat_statementContext) {
	if n == nil {
		return
	}
	body := n.GetBody()
	lb := v.CreateLoopBuilder()
	lb.SetCondition(func() ssa.Value { return v.EmitConstInst(true) })
	lb.SetBody(func() {
		if body != nil {
			v.eval(body)
		}
	})
	lb.Finish()
}

package ruby2ssa

import (
	"fmt"

	rubyparser "github.com/yaklang/yaklang/common/yak/ruby/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type rubyIfBranch struct {
	cond rubyparser.IExpressionContext
	body rubyparser.IBody_statementContext
}

func (v *rubyVisitor) collectElsifBranches(list []rubyparser.IElsif_branchContext, out *[]rubyIfBranch, elseBody *rubyparser.IBody_statementContext) {
	for _, raw := range list {
		e, ok := raw.(*rubyparser.Elsif_branchContext)
		if !ok || e == nil {
			continue
		}
		*out = append(*out, rubyIfBranch{cond: e.GetCondition(), body: e.GetConsequence()})
		if e.Else_branch() != nil {
			*elseBody = e.Else_branch().GetBody()
		}
		v.collectElsifBranches(e.AllElsif_branch(), out, elseBody)
	}
}

func (v *rubyVisitor) evalIf(n *rubyparser.IfContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	tmp := fmt.Sprintf("__if_%d", n.GetStart().GetStart())
	v.AssignVariable(v.CreateVariable(tmp), v.EmitConstInstNil())
	branches := []rubyIfBranch{{cond: n.GetCondition(), body: n.GetConsequence()}}
	var elseBody rubyparser.IBody_statementContext
	if n.Else_branch() != nil {
		elseBody = n.Else_branch().GetBody()
	}
	v.collectElsifBranches(n.AllElsif_branch(), &branches, &elseBody)
	v.emitIfBranches(tmp, branches, elseBody, 0)
	return v.lookupTemp(tmp)
}

func (v *rubyVisitor) emitIfBranches(tmp string, branches []rubyIfBranch, elseBody rubyparser.IBody_statementContext, index int) {
	if index >= len(branches) {
		if elseBody != nil {
			v.assignName(tmp, v.evalBody(elseBody))
		}
		return
	}
	branch := branches[index]
	ib := v.CreateIfBuilder()
	ib.SetCondition(func() ssa.Value {
		if c := v.eval(branch.cond); c != nil {
			return c
		}
		return v.EmitConstInst(false)
	}, func() {
		v.assignName(tmp, v.evalBody(branch.body))
	})
	if index+1 < len(branches) || elseBody != nil {
		ib.SetElse(func() { v.emitIfBranches(tmp, branches, elseBody, index+1) })
	}
	ib.Build()
}

func (v *rubyVisitor) lookupTemp(name string) ssa.Value {
	if val := v.ReadValue(name); val != nil {
		return val
	}
	return v.EmitUndefined(name)
}

func (v *rubyVisitor) evalUnless(n *rubyparser.UnlessContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	tmp := fmt.Sprintf("__unless_%d", n.GetStart().GetStart())
	v.AssignVariable(v.CreateVariable(tmp), v.EmitConstInstNil())
	ib := v.CreateIfBuilder()
	ib.SetCondition(func() ssa.Value {
		c := v.eval(n.GetCondition())
		if c == nil {
			c = v.EmitConstInstNil()
		}
		return v.EmitUnOp(ssa.OpNot, c)
	}, func() {
		v.assignName(tmp, v.evalBody(n.GetConsequence()))
	})
	if n.Else_branch() != nil {
		ib.SetElse(func() {
			v.assignName(tmp, v.evalBody(n.Else_branch().GetBody()))
		})
	}
	ib.Build()
	return v.lookupTemp(tmp)
}

func (v *rubyVisitor) visitWhile(n *rubyparser.WhileContext) {
	cond := n.GetCondition()
	body := n.GetBody()
	lb := v.CreateLoopBuilder()
	lb.SetCondition(func() ssa.Value {
		if c := v.eval(cond); c != nil {
			return c
		}
		return v.EmitConstInst(false)
	})
	lb.SetBody(func() { v.evalBody(body) })
	lb.Finish()
}

func (v *rubyVisitor) visitUntil(n *rubyparser.UntilContext) {
	cond := n.GetCondition()
	body := n.GetBody()
	lb := v.CreateLoopBuilder()
	lb.SetCondition(func() ssa.Value {
		c := v.eval(cond)
		if c == nil {
			c = v.EmitConstInstNil()
		}
		return v.EmitUnOp(ssa.OpNot, c)
	})
	lb.SetBody(func() { v.evalBody(body) })
	lb.Finish()
}

func (v *rubyVisitor) visitFor(n *rubyparser.ForContext) {
	name := ""
	if n.GetPattern() != nil {
		if p, ok := n.GetPattern().(*rubyparser.For_patternContext); ok && p != nil {
			if p.Ident() != nil {
				name = p.Ident().GetText()
			}
		}
	}
	var iterable ssa.Value
	if n.GetValue() != nil {
		if fv, ok := n.GetValue().(*rubyparser.For_valueContext); ok && fv != nil {
			expr := fv.Expression()
			if rg, ok := expr.(*rubyparser.RangeContext); ok && rg != nil {
				left := v.nilValue(v.eval(rg.GetLeft()))
				right := v.nilValue(v.eval(rg.GetRight()))
				inclusive := rg.DOTDOT() != nil
				start, startOK := ssa.EvalConstIntValue(left)
				end, endOK := ssa.EvalConstIntValue(right)
				if startOK && endOK && start <= end {
					lb := v.CreateLoopBuilder()
					lb.SetIntegerRange(name, left, right, inclusive)
					lb.SetBody(func() { v.evalBody(n.GetBody()) })
					lb.Finish()
					return
				}
			}
			iterable = v.eval(expr)
		}
	}
	lb := v.CreateLoopBuilder()
	lb.SetIterator(name, v.nilValue(iterable))
	lb.SetBody(func() { v.evalBody(n.GetBody()) })
	lb.Finish()
}

func (v *rubyVisitor) evalCase(n *rubyparser.CaseContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	tmp := fmt.Sprintf("__case_%d", n.GetStart().GetStart())
	v.AssignVariable(v.CreateVariable(tmp), v.EmitConstInstNil())
	var subject ssa.Value
	if n.GetCondition() != nil {
		subject = v.nilValue(v.eval(n.GetCondition()))
	}
	var branches []*rubyparser.When_branchContext
	for _, raw := range n.AllWhen_branch() {
		if b, ok := raw.(*rubyparser.When_branchContext); ok && b != nil {
			branches = append(branches, b)
		}
	}
	var inBranches []*rubyparser.In_branchContext
	for _, raw := range n.AllIn_branch() {
		if b, ok := raw.(*rubyparser.In_branchContext); ok && b != nil {
			inBranches = append(inBranches, b)
		}
	}
	var build func(index int)
	build = func(index int) {
		if index >= len(branches) {
			if n.Else_branch() != nil {
				v.assignName(tmp, v.evalBody(n.Else_branch().GetBody()))
			}
			return
		}
		branch := branches[index]
		ib := v.CreateIfBuilder()
		ib.SetCondition(func() ssa.Value {
			var cond ssa.Value
			for _, expr := range branch.AllExpression() {
				val := v.nilValue(v.eval(expr))
				var one ssa.Value
				if subject != nil {
					one = v.EmitBinOp(ssa.OpEq, subject, val)
				} else {
					one = val
				}
				if cond == nil {
					cond = one
				} else {
					cond = v.EmitBinOp(ssa.OpLogicOr, cond, one)
				}
			}
			if cond == nil {
				return v.EmitConstInst(false)
			}
			return cond
		}, func() {
			v.assignName(tmp, v.evalBody(branch.GetBody()))
		})
		if index+1 < len(branches) || n.Else_branch() != nil {
			ib.SetElse(func() { build(index + 1) })
		}
		ib.Build()
	}
	build(0)
	for _, branch := range inBranches {
		b := branch
		ib := v.CreateIfBuilder()
		ib.SetCondition(func() ssa.Value {
			if b.Expression() != nil {
				return v.nilValue(v.eval(b.Expression()))
			}
			return v.EmitConstInst(true)
		}, func() {
			v.assignName(tmp, v.evalBody(b.GetBody()))
		})
		ib.Build()
	}
	return v.lookupTemp(tmp)
}

func (v *rubyVisitor) evalRescuableBody(body rubyparser.IBody_statementContext, rescues []rubyparser.IRescue_clauseContext, ensureClause rubyparser.IEnsure_clauseContext) ssa.Value {
	if len(rescues) == 0 && ensureClause == nil {
		return v.evalBody(body)
	}
	tmp := fmt.Sprintf("__rescue_body_%d", func() int {
		if body != nil && body.GetStart() != nil {
			return body.GetStart().GetStart()
		}
		return 0
	}())
	v.AssignVariable(v.CreateVariable(tmp), v.EmitConstInstNil())
	tryBuilder := v.BuildTry()
	tryBuilder.BuildTryBlock(func() {
		v.assignName(tmp, v.evalBody(body))
	})
	for _, raw := range rescues {
		clause, ok := raw.(*rubyparser.Rescue_clauseContext)
		if !ok || clause == nil {
			continue
		}
		name := fmt.Sprintf("__exception_%d", clause.GetStart().GetStart())
		if clause.Ident() != nil {
			name = clause.Ident().GetText()
		}
		rescueClause := clause
		tryBuilder.BuildErrorCatch(func() string { return name }, func() {
			v.assignName(tmp, v.evalBody(rescueClause.GetBody()))
		}, func(val ssa.Value) {
			if val != nil {
				val.SetType(ssa.CreateErrorType())
			}
		})
	}
	if ensureClause != nil {
		ens := ensureClause
		tryBuilder.BuildFinally(func() {
			v.evalBody(ens.GetBody())
		})
	}
	tryBuilder.Finish()
	return v.lookupTemp(tmp)
}

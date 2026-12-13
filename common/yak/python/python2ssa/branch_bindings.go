package python2ssa

import (
	"github.com/yaklang/antlr/v4"
	pythonparser "github.com/yaklang/yaklang/common/yak/python/parser"
)

// Python suites don't introduce scopes for local names. SSA's branch merge
// expects a reaching declaration in the outer scope, otherwise a name first
// assigned by two sibling suites is discarded at their join. Only inspect
// binding targets here, without lowering a subscript, call, or branch body.
func (b *singleFileBuilder) prepareBranchBindings(root antlr.Tree) {
	var bind func(pythonparser.IExprContext, bool)
	bind = func(expr pythonparser.IExprContext, pattern bool) {
		if pattern && expr != nil && expr.OR_OP() != nil {
			bind(expr.Expr(0), true)
			bind(expr.Expr(1), true)
			return
		}
		if expr == nil || expr.Atom() == nil || expr.GetChildCount() != 1 {
			return
		}
		if group := expr.Atom().Testlist_comp(); group != nil {
			for _, item := range group.AllTest() {
				bind(testExpr(item), pattern)
			}
			for _, star := range group.AllStar_expr() {
				bind(star.Expr(), pattern)
			}
			return
		}
		if mapping := expr.Atom().Dictorsetmaker(); pattern && mapping != nil {
			for i, item := range mapping.AllTest() {
				if i%2 == 1 {
					bind(testExpr(item), true)
				}
			}
			for _, rest := range mapping.AllExpr() {
				bind(rest, true)
			}
			return
		}
		if expr.Atom().Name() == nil {
			return
		}
		name := expr.Atom().Name().GetText()
		if pattern && (name == "_" || name == "False" || name == "True") {
			return
		}
		if b.globalNames[name] || b.PeekValueInThisFunction(name) != nil {
			return
		}
		b.AssignVariable(b.CreateLocalVariable(name), b.unboundLocal(name))
	}
	targets := func(lhs pythonparser.ITestlist_star_exprContext) {
		if lhs == nil {
			return
		}
		tests := lhs.AllTest()
		if list := lhs.Testlist(); list != nil {
			tests = list.AllTest()
		}
		for _, test := range tests {
			bind(testExpr(test), false)
		}
		for _, star := range lhs.AllStar_expr() {
			bind(star.Expr(), false)
		}
	}
	var visit func(antlr.Tree)
	visit = func(tree antlr.Tree) {
		switch t := tree.(type) {
		case *pythonparser.FuncdefContext, *pythonparser.ClassdefContext, *pythonparser.TestContext, *pythonparser.ExprContext:
			return
		case *pythonparser.Case_patternContext:
			bind(testExpr(t.Test()), true)
			if star := t.Star_expr(); star != nil {
				bind(star.Expr(), true)
			}
			return
		case *pythonparser.Expr_stmtContext:
			if part := t.Assign_part(); part != nil {
				targets(t.Testlist_star_expr())
				rhs := part.AllTestlist_star_expr()
				for i := 0; i+1 < len(rhs); i++ {
					targets(rhs[i])
				}
			}
			return
		}
		for _, child := range tree.GetChildren() {
			visit(child)
		}
	}
	visit(root)
}

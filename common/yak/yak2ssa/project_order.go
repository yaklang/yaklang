package yak2ssa

import (
	"github.com/yaklang/antlr/v4"
	yak "github.com/yaklang/yaklang/common/yak/antlr4yak/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Project files without an explicit entry share the application scope.
// A file defining only functions may provide a function to an earlier
// script. Keep executable statements in order and leave includes alone.
func (*SSABuilder) FileBuildOrder(trees []ssa.FrontAST) []int {
	if len(trees) < 2 {
		return nil
	}
	providers := make(map[string]int)
	scripts := make([]yak.IStatementListContext, len(trees))
	exports := make([][]string, len(trees))
	for i, tree := range trees {
		program, ok := tree.(*yak.ProgramContext)
		if !ok || program == nil {
			return nil
		}
		body := program.StatementList()
		if body == nil {
			continue
		}
		scripts[i] = body
		pure := true
		for _, stmt := range body.AllStatement() {
			if stmt.Empty() != nil || stmt.LineCommentStmt() != nil {
				continue
			}
			if stmt.IncludeStmt() != nil {
				return nil
			}
			names, decl := statementBindings(stmt)
			pure = pure && decl
			for _, name := range names {
				if _, exists := providers[name]; exists {
					providers[name] = -1
				} else {
					providers[name] = i
				}
				exports[i] = append(exports[i], name)
			}
		}
		if !pure {
			exports[i] = nil
		}
	}
	// Do not move a file that also assigns another script's binding.
	available := false
	for i, names := range exports {
		for _, name := range names {
			if providers[name] != i {
				exports[i] = nil
				break
			}
		}
		if len(exports[i]) > 0 {
			available = true
		}
	}
	if !available {
		return nil
	}

	// Compute direct dependencies before walking the file graph. An
	// identifier in a string, comment or property name is not a reference.
	deps := make([][]int, len(trees))
	for i, body := range scripts {
		if body == nil {
			continue
		}
		files, ok := referencedFiles(body, i, providers, exports)
		if !ok {
			return nil
		}
		deps[i] = files
	}

	// Stable dependency-first order. A cycle is not enough information
	// to hoist a binding safely; preserve normal order in that case.
	order := make([]int, 0, len(trees))
	state := make([]uint8, len(trees))
	var visit func(int) bool
	visit = func(i int) bool {
		if state[i] != 0 {
			return state[i] == 2
		}
		state[i] = 1
		for _, next := range deps[i] {
			if !visit(next) {
				return false
			}
		}
		state[i] = 2
		order = append(order, i)
		return true
	}
	for i := range trees {
		if !visit(i) {
			return nil
		}
	}
	return order
}

func referencedFiles(body yak.IStatementListContext, index int, providers map[string]int, exports [][]string) ([]int, bool) {
	var files []int
	var walk func(antlr.Tree) bool
	walk = func(tree antlr.Tree) bool {
		switch node := tree.(type) {
		case *yak.IncludeStmtContext, *antlr.ErrorNodeImpl:
			return false
		case *yak.ExpressionContext:
			if node.GetChildCount() == 1 && node.GetStart() != nil && node.GetStart().GetTokenType() == yak.YaklangParserIdentifier {
				id := node.GetStart()
				target, found := providers[id.GetText()]
				if found && target >= 0 && target != index && len(exports[target]) > 0 {
					files = append(files, target)
				}
				return true
			}
		}
		for _, child := range tree.GetChildren() {
			if !walk(child) {
				return false
			}
		}
		return true
	}
	ok := walk(body)
	return files, ok
}

// Accept a single plain name per function assignment. Other assignments
// still count as competing definitions and prevent ambiguous reordering.
func statementBindings(stmt yak.IStatementContext) ([]string, bool) {
	var assignment assignlist
	if s := stmt.AssignExpressionStmt(); s != nil {
		assignment = s.AssignExpression()
		if a := s.AssignExpression(); a != nil && a.LeftExpression() != nil && a.LeftExpression().Identifier() != nil {
			return []string{a.LeftExpression().Identifier().GetText()}, false
		}
	} else if s := stmt.DeclareVariableExpressionStmt(); s != nil && s.DeclareVariableExpression() != nil {
		if decl := s.DeclareVariableExpression().DeclareVariableOnly(); decl != nil {
			var names []string
			for _, id := range decl.AllIdentifier() {
				names = append(names, id.GetText())
			}
			return names, false
		}
		assignment = s.DeclareVariableExpression().DeclareAndAssignExpression()
	} else if s := stmt.ExpressionStmt(); s != nil && s.Expression() != nil {
		if f := s.Expression().AnonymousFunctionDecl(); f != nil && f.FunctionNameDecl() != nil {
			return []string{f.FunctionNameDecl().GetText()}, true
		}
	}
	if assignment == nil || assignment.LeftExpressionList() == nil {
		return nil, false
	}
	var names []string
	lhs := assignment.LeftExpressionList().AllLeftExpression()
	for _, item := range lhs {
		if id := item.Identifier(); id != nil {
			names = append(names, id.GetText())
		}
	}
	if len(lhs) != 1 || len(names) != 1 || names[0] == "_" || assignment.ExpressionList() == nil {
		return names, false
	}
	rhs := assignment.ExpressionList().AllExpression()
	if len(rhs) != 1 {
		return names, false
	}
	fn := rhs[0].AnonymousFunctionDecl()
	return names, fn != nil && fn.FunctionNameDecl() == nil
}

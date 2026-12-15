package rust2ssa

import (
	rustparser "github.com/yaklang/yaklang/common/yak/rust/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (b *singleFileBuilder) visitBlockExpression(raw rustparser.IBlockExpressionContext, functionBody bool) ssa.Value {
	block, ok := raw.(*rustparser.BlockExpressionContext)
	if !ok || block == nil {
		return nil
	}
	statements := block.Statements()
	if statements == nil {
		return nil
	}
	return b.visitStatements(statements, functionBody)
}

func (b *singleFileBuilder) visitStatements(raw rustparser.IStatementsContext, functionBody bool) ssa.Value {
	statements, ok := raw.(*rustparser.StatementsContext)
	if !ok || statements == nil {
		return nil
	}
	// The grammar accepts a trailing block expression as an optional-
	// semicolon statement. Its value is the block result only when it
	// is the last statement and has no semicolon.
	list := statements.AllStatement()
	// An item import is in scope for its entire block, including uses
	// preceding the declaration, but not outside the block.
	var local moduleImports
	for _, st := range list {
		if item := st.Item(); item != nil && item.VisItem() != nil {
			if use := item.VisItem().UseDeclaration(); use != nil {
				local.declareUse(use.UseTree(), nil, "")
			}
		}
	}
	if len(local.aliases)+len(local.globs) > 0 {
		previous := b.localImports
		b.localImports = append(b.localImports, local)
		defer func() { b.localImports = previous }()
	}
	var value ssa.Value
	for i, rawStatement := range list {
		if expr := rawStatement.ExpressionStatement(); i == len(list)-1 && statements.Expression() == nil &&
			expr != nil && expr.SEMI() == nil && expr.ExpressionWithBlock() != nil {
			defer b.SetRange(expr)()
			value = b.visitExpressionWithBlock(expr.ExpressionWithBlock())
		} else {
			b.visitStatement(rawStatement)
		}
		if b.IsStop() || b.IsBlockFinish() {
			return nil
		}
	}
	if trailing := statements.Expression(); trailing != nil {
		value = b.VisitExpression(trailing)
	}
	if functionBody && value != nil && !b.IsBlockFinish() {
		b.EmitReturn([]ssa.Value{value})
	}
	return value
}

func (b *singleFileBuilder) visitStatement(raw rustparser.IStatementContext) {
	statement, ok := raw.(*rustparser.StatementContext)
	if !ok || statement == nil {
		return
	}
	recoverRange := b.SetRange(statement)
	defer recoverRange()

	switch {
	case statement.SEMI() != nil:
		return
	case statement.Item() != nil:
		b.visitItem(statement.Item())
	case statement.LetStatement() != nil:
		b.visitLet(statement.LetStatement())
	case statement.ExpressionStatement() != nil:
		b.visitExpressionStatement(statement.ExpressionStatement())
	case statement.MacroInvocationSemi() != nil:
		b.visitMacroStatement(statement.MacroInvocationSemi())
	}
}

func (b *singleFileBuilder) visitLet(raw rustparser.ILetStatementContext) {
	let, ok := raw.(*rustparser.LetStatementContext)
	if !ok || let == nil {
		return
	}
	pattern := let.PatternNoTopAlt()
	if pattern != nil && pattern.PatternWithoutRange() != nil && pattern.PatternWithoutRange().WildcardPattern() != nil {
		// Preserve effects of a discarded initializer without making a
		// parameter into a field of a tuple which can never be read.
		if tuple, ok := let.Expression().(*rustparser.TupleExpressionContext); ok && tuple.TupleElements() != nil {
			for _, item := range tuple.TupleElements().AllExpression() {
				b.VisitExpression(item)
			}
		} else if let.Expression() != nil {
			b.VisitExpression(let.Expression())
		}
		return
	}
	name := rustPatternNoTopAltName(pattern)
	var value ssa.Value = b.EmitConstInstNil()
	isMove := false
	if let.Expression() != nil {
		if name != "" && pattern.PatternWithoutRange().IdentifierPattern().KW_REF() != nil {
			if ptr := b.borrow(let.Expression()); ptr != nil {
				b.AssignVariable(b.CreateLocalVariable(name), ptr)
			}
			return
		}
		if _, ok := let.Expression().(*rustparser.PathExpression_Context); ok {
			isMove = true
		}
		if v := b.VisitExpression(let.Expression()); v != nil {
			value = v
		}
	}
	if name == "" {
		b.bindPattern(let.PatternNoTopAlt(), value)
		return
	}
	if isMove {
		value = b.copyAggregate(value)
	}
	// `let moved = original` moves a heap-owned value. Record an explicit
	// free site so a later use of the old binding is visible as UAF; Copy
	// scalars and non-heap values are left alone.
	if isMove && value != nil && value.GetId() > 0 {
		if obj, ok := b.GetProgram().MemFacts().GetObject(value.GetId()); ok && obj != nil && obj.Kind == 1 /* MemObjectHeap */ {
			move := b.EmitCall(b.NewCall(b.EmitUndefined("move"), []ssa.Value{value}))
			ssa.MarkMove(move, value)
			value = move
		}
	}
	b.AssignVariable(b.CreateLocalVariable(name), value)
}

func (b *singleFileBuilder) visitExpressionStatement(raw rustparser.IExpressionStatementContext) {
	statement, ok := raw.(*rustparser.ExpressionStatementContext)
	if !ok || statement == nil {
		return
	}
	if statement.Expression() != nil {
		b.VisitExpression(statement.Expression())
		return
	}
	if statement.ExpressionWithBlock() != nil {
		b.visitExpressionWithBlock(statement.ExpressionWithBlock())
	}
}

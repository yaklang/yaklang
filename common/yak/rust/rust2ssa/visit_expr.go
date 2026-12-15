package rust2ssa

import (
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/yaklang/antlr/v4"

	rustparser "github.com/yaklang/yaklang/common/yak/rust/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (b *singleFileBuilder) VisitExpression(raw rustparser.IExpressionContext) ssa.Value {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}
	recoverRange := b.SetRange(raw.(antlr.ParserRuleContext))
	defer recoverRange()

	switch expr := raw.(type) {
	case *rustparser.AttributedExpressionContext:
		return b.VisitExpression(expr.Expression())
	case *rustparser.LiteralExpression_Context:
		return b.visitLiteral(expr.LiteralExpression())
	case *rustparser.PathExpression_Context:
		return b.visitPath(expr.PathExpression())
	case *rustparser.CallExpressionContext:
		return b.visitCall(expr)
	case *rustparser.MethodCallExpressionContext:
		return b.visitMethodCall(expr)
	case *rustparser.FieldExpressionContext:
		return b.visitField(expr)
	case *rustparser.IndexExpressionContext:
		return b.visitIndex(expr)
	case *rustparser.AssignmentExpressionContext:
		return b.visitAssignment(expr)
	case *rustparser.CompoundAssignmentExpressionContext:
		return b.visitCompoundAssignment(expr)
	case *rustparser.ArithmeticOrLogicalExpressionContext:
		return b.visitArithmetic(expr)
	case *rustparser.ComparisonExpressionContext:
		return b.visitComparison(expr)
	case *rustparser.LazyBooleanExpressionContext:
		return b.visitLazyBoolean(expr)
	case *rustparser.NegationExpressionContext:
		return b.visitNegation(expr)
	case *rustparser.GroupedExpressionContext:
		return b.VisitExpression(expr.Expression())
	case *rustparser.BorrowExpressionContext:
		return b.borrow(expr.Expression())
	case *rustparser.DereferenceExpressionContext:
		return b.indirect(b.VisitExpression(expr.Expression()))
	case *rustparser.ReturnExpressionContext:
		return b.visitReturn(expr)
	case *rustparser.BreakExpressionContext:
		b.visitBreak(expr)
		return nil
	case *rustparser.ContinueExpressionContext:
		if id := expr.LIFETIME_OR_LABEL(); id != nil {
			b.ContinueWithLabelName(id.GetText())
		} else {
			b.ContinueLoop(1)
		}
		return nil
	case *rustparser.ErrorPropagationExpressionContext:
		return b.VisitExpression(expr.Expression())
	case *rustparser.ExpressionWithBlock_Context:
		return b.visitExpressionWithBlock(expr.ExpressionWithBlock())
	case *rustparser.MacroInvocationAsExpressionContext:
		return b.visitMacro(expr.MacroInvocation())
	case *rustparser.StructExpression_Context:
		return b.visitStructExpression(expr.StructExpression())
	case *rustparser.ClosureExpression_Context:
		return b.visitClosure(expr.ClosureExpression())
	case *rustparser.TypeCastExpressionContext:
		return b.visitTypeCast(expr)
	case *rustparser.ArrayExpressionContext:
		return b.visitArrayExpression(expr)
	case *rustparser.TupleExpressionContext:
		return b.visitTupleExpression(expr)
	case *rustparser.TupleIndexingExpressionContext:
		receiver := b.indirect(b.VisitExpression(expr.Expression()))
		return b.ReadMemberCallValue(receiver, b.tupleIndex(expr.TupleIndex()))
	case *rustparser.LetExpressionContext:
		// `if cond && let Some(x) = value { .. }`: the condition truthiness comes
		// from the scrutinee; pattern bindings are not tracked here.
		if inner := expr.Expression(); inner != nil {
			return b.VisitExpression(inner)
		}
		return b.EmitConstInst(false)
	default:
		// TODO(ssa-rust): unsupported expression forms are represented as Undefined instead of being lowered.
		return b.EmitUndefined(raw.GetText())
	}
}

func (b *singleFileBuilder) visitExpressionWithBlock(raw rustparser.IExpressionWithBlockContext) ssa.Value {
	ctx, ok := raw.(*rustparser.ExpressionWithBlockContext)
	if !ok || ctx == nil {
		return nil
	}
	switch {
	case ctx.ExpressionWithBlock() != nil:
		return b.visitExpressionWithBlock(ctx.ExpressionWithBlock())
	case ctx.BlockExpression() != nil || ctx.UnsafeBlockExpression() != nil:
		block := ctx.BlockExpression()
		if u := ctx.UnsafeBlockExpression(); u != nil {
			block = u.BlockExpression()
		}
		if id := ctx.LoopLabel(); id != nil && id.LIFETIME_OR_LABEL() != nil {
			return b.labeledValue(id.LIFETIME_OR_LABEL().GetText(), func() ssa.Value { return b.visitBlockExpression(block, false) })
		}
		var result ssa.Value
		b.BuildSyntaxBlock(func() { result = b.visitBlockExpression(block, false) })
		return result
	case ctx.IfExpression() != nil:
		if ifExpr, ok := ctx.IfExpression().(*rustparser.IfExpressionContext); ok {
			return b.visitIfExpression(ifExpr)
		}
	case ctx.IfLetExpression() != nil:
		return b.visitIfExpression(ctx.IfLetExpression())
	case ctx.LoopExpression() != nil:
		return b.visitLoop(ctx.LoopExpression())
	case ctx.MatchExpression() != nil:
		return b.visitMatch(ctx.MatchExpression())
	}
	return nil
}

var rustIfExpressionSeq atomic.Uint64

type conditionalExpression interface {
	Expression() rustparser.IExpressionContext
	BlockExpression(int) rustparser.IBlockExpressionContext
	IfExpression() rustparser.IIfExpressionContext
	IfLetExpression() rustparser.IIfLetExpressionContext
}

// Do not visit an unreachable return, jump or nested control-flow
// expression. It could add exits to the containing function or loop.
func armFallsThrough(tree antlr.Tree) bool {
	if tree == nil {
		return true
	}
	switch tree.(type) {
	case *rustparser.ReturnExpressionContext, *rustparser.BreakExpressionContext, *rustparser.ContinueExpressionContext, *rustparser.ErrorPropagationExpressionContext, *rustparser.ExpressionWithBlock_Context:
		return false
	}
	for _, child := range tree.GetChildren() {
		if !armFallsThrough(child) {
			return false
		}
	}
	return true
}

// Lower if and if let through the same branch builder. Bind a match
// only inside the successful arm, after evaluating its scrutinee.
func (b *singleFileBuilder) visitIfExpression(ctx conditionalExpression) ssa.Value {
	if ctx == nil || ctx.Expression() == nil {
		return nil
	}
	expr := ctx.Expression()
	var pattern rustparser.IPatternNoTopAltContext
	if cond, ok := ctx.(rustparser.IIfLetExpressionContext); ok {
		pattern = onlyPattern(cond.Pattern())
	} else if test, ok := expr.(*rustparser.LetExpressionContext); ok {
		pattern = test.PatternNoTopAlt()
		expr = test.Expression()
	}
	name := fmt.Sprintf("__rust_if_expr_%d", rustIfExpressionSeq.Add(1))
	b.AssignVariable(b.CreateLocalVariable(name), b.EmitConstInstNil())
	assign := func(value ssa.Value) {
		if b.IsBlockFinish() {
			return
		}
		if value == nil {
			value = b.EmitConstInstNil()
		}
		b.AssignVariable(b.CreateVariable(name), value)
	}
	var scrutinee ssa.Value
	branch := b.CreateIfBuilder()
	// A pattern test depends on the match, not on the truthiness of
	// the scrutinee. Only ordinary conditions can use Boolean pruning.
	branch.PruneConstantBranches = pattern == nil
	if pattern == nil && ctx.IfExpression() == nil && ctx.IfLetExpression() == nil && armFallsThrough(ctx.BlockExpression(0)) && armFallsThrough(ctx.BlockExpression(1)) {
		branch.PruneConstantBranches = false
		branch.SelectConstantInput = ssa.ConstantBoolean
	}
	branch.ExcludeTerminatedBranches = true
	branch.SetCondition(func() ssa.Value {
		scrutinee = b.VisitExpression(expr)
		if match, known := b.variantMatch(pattern, scrutinee); known {
			return b.EmitConstInst(match)
		}
		return scrutinee
	}, func() {
		b.bindPattern(pattern, scrutinee)
		assign(b.visitBlockExpression(ctx.BlockExpression(0), false))
	})
	switch {
	case ctx.IfExpression() != nil:
		branch.SetElse(func() { assign(b.visitIfExpression(ctx.IfExpression())) })
	case ctx.IfLetExpression() != nil:
		branch.SetElse(func() { assign(b.visitIfExpression(ctx.IfLetExpression())) })
	case ctx.BlockExpression(1) != nil:
		branch.SetElse(func() { assign(b.visitBlockExpression(ctx.BlockExpression(1), false)) })
	}
	branch.Build()
	return b.ReadValue(name)
}

func (b *singleFileBuilder) visitLiteral(raw rustparser.ILiteralExpressionContext) ssa.Value {
	literal, ok := raw.(*rustparser.LiteralExpressionContext)
	if !ok || literal == nil {
		return b.EmitConstInstNil()
	}
	switch {
	case literal.KW_TRUE() != nil:
		return b.EmitConstInst(true)
	case literal.KW_FALSE() != nil:
		return b.EmitConstInst(false)
	case literal.INTEGER_LITERAL() != nil:
		text := trimRustIntSuffix(literal.INTEGER_LITERAL().GetText())
		if value, err := strconv.ParseInt(text, 0, 64); err == nil {
			return b.EmitConstInst(value)
		}
		return b.EmitConstInst(text)
	case literal.FLOAT_LITERAL() != nil:
		text := trimRustFloatSuffix(literal.FLOAT_LITERAL().GetText())
		if value, err := strconv.ParseFloat(text, 64); err == nil {
			return b.EmitConstInst(value)
		}
		return b.EmitConstInst(text)
	case literal.STRING_LITERAL() != nil:
		return b.EmitConstInst(unquoteRustString(literal.STRING_LITERAL().GetText()))
	case literal.RAW_STRING_LITERAL() != nil:
		return b.EmitConstInst(unquoteRustString(literal.RAW_STRING_LITERAL().GetText()))
	case literal.BYTE_STRING_LITERAL() != nil:
		return b.EmitConstInst(unquoteRustString(literal.BYTE_STRING_LITERAL().GetText()))
	case literal.RAW_BYTE_STRING_LITERAL() != nil:
		return b.EmitConstInst(unquoteRustString(literal.RAW_BYTE_STRING_LITERAL().GetText()))
	case literal.CHAR_LITERAL() != nil:
		return b.EmitConstInst(strings.Trim(literal.CHAR_LITERAL().GetText(), "'"))
	case literal.BYTE_LITERAL() != nil:
		return b.EmitConstInst(strings.Trim(literal.BYTE_LITERAL().GetText(), "'"))
	}
	return b.EmitConstInstNil()
}

func (b *singleFileBuilder) visitPath(raw rustparser.IPathExpressionContext) ssa.Value {
	path, ok := raw.(*rustparser.PathExpressionContext)
	if !ok || path == nil {
		return b.EmitUndefined("path")
	}
	if q := path.QualifiedPathInExpression(); q != nil {
		if v := b.qualifiedMember(q); v != nil {
			return v
		}
		return b.EmitUndefined(q.GetText())
	}
	name := rustPathName(path)
	if name == "" {
		return b.EmitUndefined("path")
	}
	if b.module != nil && path.GetStart() != nil && path.GetStart().GetText() != "::" {
		segments := path.PathInExpression().AllPathExprSegment()
		if len(segments) == 2 && segments[0].PathIdentSegment() != nil {
			owner := segments[0].PathIdentSegment().GetText()
			if owner == "Self" {
				owner = b.owner.typ
			}
			if member := (receiverType{module: b.module, name: owner}).lookup(name, false); member != nil {
				return member
			}
		}
		target, known := b.resolve(segments[:len(segments)-1], name)
		if !target.empty() {
			if len(segments) == 1 {
				// Only unqualified paths can be shadowed by a local binding.
				if value := b.PeekValue(name); value != nil {
					return value
				}
			}
			if target.fn != nil {
				return target.fn
			}
			receiver := b.EmitEmptyContainer()
			if b.receivers == nil {
				b.receivers = make(map[int64]receiverType)
			}
			b.receivers[receiver.GetId()] = receiverType{module: target.scope, name: target.unit}
			return receiver
		}
		if len(segments) > 1 && (known || b.module.functions[name].fn != nil) {
			return b.EmitUndefined(path.GetText())
		}
	}
	value := b.ReadValue(name)
	if value == nil {
		value = b.EmitUndefined(name)
	}
	return value
}

func (b *singleFileBuilder) visitCall(ctx *rustparser.CallExpressionContext) ssa.Value {
	callee := b.VisitExpression(ctx.Expression())
	if callee == nil {
		callee = b.EmitUndefined("call")
	}
	args := b.visitCallParams(ctx.CallParams())
	call := b.EmitCall(b.NewCall(callee, args))
	if call == nil {
		return nil
	}
	name := ""
	if callee != nil {
		name = strings.ToLower(strings.TrimSpace(callee.GetName()))
	}
	if callee != nil && b.module != nil && b.module.tupleStructs[callee.GetName()] && callee.GetOpcode() == ssa.SSAOpcodeUndefined && !callee.IsMember() {
		b.bindElements(call, args, true)
		b.rememberReceiver(call, callee.GetName())
	}
	if ref := returnedReference(callee, args); ref != nil {
		return ref
	}
	if name == "drop" {
		ssa.MarkFree(call, args...)
	}
	// Rust allocation constructors are calls in the frontend; record the
	// returned handle so drop/leak queries see the same object.
	if name == "new" || name == "from" || name == "box" {
		ssa.MarkHeapAlloc(call)
	}
	return call
}

func (b *singleFileBuilder) visitMethodCall(ctx *rustparser.MethodCallExpressionContext) ssa.Value {
	base := b.VisitExpression(ctx.Expression())
	receiver := b.indirect(base)
	if receiver == nil {
		receiver = b.EmitUndefined("receiver")
	}
	name := ""
	if ctx.PathExprSegment() != nil {
		name = ctx.PathExprSegment().GetText()
	}
	// A formal reference has its own trait implementations and a typed
	// autoderef chain. Its synthetic pointee need not have type metadata.
	var method ssa.Value
	if base != nil {
		method = b.receivers[base.GetId()].lookup(name, true)
	}
	if method == nil && base != receiver {
		method = b.receivers[receiver.GetId()].lookup(name, true)
	}
	args := b.visitCallParams(ctx.CallParams())
	if fn, ok := ssa.ToFunction(method); ok {
		// Associated functions model self as their first formal parameter.
		return b.EmitCall(b.NewCall(fn, append([]ssa.Value{receiver}, args...)))
	}
	method = b.ReadMemberCallMethod(receiver, b.EmitConstInst(name))
	if method == nil {
		method = b.EmitUndefined(name)
	}
	call := b.EmitCall(b.NewCall(method, args))
	if call != nil && method != nil && method.GetOpcode() == ssa.SSAOpcodeUndefined {
		if selected := b.unwrap(receiver, name, args); selected != nil {
			return selected
		}
	}
	return call
}

func (b *singleFileBuilder) visitField(ctx *rustparser.FieldExpressionContext) ssa.Value {
	receiver := b.indirect(b.VisitExpression(ctx.Expression()))
	if receiver == nil {
		receiver = b.EmitUndefined("receiver")
	}
	name := ""
	if ctx.Identifier() != nil {
		name = ctx.Identifier().GetText()
	}
	return b.ReadMemberCallValue(receiver, b.EmitConstInst(name))
}

func (b *singleFileBuilder) visitIndex(ctx *rustparser.IndexExpressionContext) ssa.Value {
	receiver := b.indirect(b.VisitExpression(ctx.Expression(0)))
	if receiver == nil {
		receiver = b.EmitUndefined("receiver")
	}
	index := b.VisitExpression(ctx.Expression(1))
	if index == nil {
		index = b.EmitConstInstNil()
	}
	return b.readIndex(receiver, index)
}

func (b *singleFileBuilder) visitAssignment(ctx *rustparser.AssignmentExpressionContext) ssa.Value {
	left := ctx.Expression(0)
	value := b.VisitExpression(ctx.Expression(1))
	// A discard evaluates its RHS exactly once but introduces no binding.
	if _, discard := left.(*rustparser.UnderscoreExpressionContext); discard {
		return b.EmitConstInstNil()
	}
	if value == nil {
		value = b.EmitConstInstNil()
	}
	if _, ok := ctx.Expression(1).(*rustparser.PathExpression_Context); ok {
		value = b.copyAggregate(value)
	}
	switch left.(type) {
	case *rustparser.TupleExpressionContext, *rustparser.ArrayExpressionContext, *rustparser.StructExpression_Context:
		b.destructure(left, value)
		return b.EmitConstInstNil()
	}
	b.assignToExpression(left, value)
	return value
}

func (b *singleFileBuilder) visitCompoundAssignment(ctx *rustparser.CompoundAssignmentExpressionContext) ssa.Value {
	left := ctx.Expression(0)
	value := b.VisitExpression(ctx.Expression(1))
	if value == nil {
		value = b.EmitConstInstNil()
	}
	current := b.VisitExpression(left)
	if current == nil {
		current = b.EmitConstInstNil()
	}
	operator := ""
	if ctx.CompoundAssignOperator() != nil {
		operator = strings.TrimSuffix(ctx.CompoundAssignOperator().GetText(), "=")
	}
	result := b.EmitBinOp(rustBinaryOpcode(operator), current, value)
	b.assignToExpression(left, result)
	return result
}

func (b *singleFileBuilder) visitArithmetic(ctx *rustparser.ArithmeticOrLogicalExpressionContext) ssa.Value {
	left := b.VisitExpression(ctx.Expression(0))
	right := b.VisitExpression(ctx.Expression(1))
	if left == nil {
		left = b.EmitConstInstNil()
	}
	if right == nil {
		right = b.EmitConstInstNil()
	}
	operator := ""
	switch {
	case ctx.STAR() != nil:
		operator = "*"
	case ctx.SLASH() != nil:
		operator = "/"
	case ctx.PERCENT() != nil:
		operator = "%"
	case ctx.PLUS() != nil:
		operator = "+"
	case ctx.MINUS() != nil:
		operator = "-"
	case ctx.Shl() != nil:
		operator = "<<"
	case ctx.Shr() != nil:
		operator = ">>"
	case ctx.AND() != nil:
		operator = "&"
	case ctx.CARET() != nil:
		operator = "^"
	case ctx.OR() != nil:
		operator = "|"
	}
	return b.EmitBinOp(rustBinaryOpcode(operator), left, right)
}

func (b *singleFileBuilder) visitComparison(ctx *rustparser.ComparisonExpressionContext) ssa.Value {
	left := b.VisitExpression(ctx.Expression(0))
	right := b.VisitExpression(ctx.Expression(1))
	if left == nil {
		left = b.EmitConstInstNil()
	}
	if right == nil {
		right = b.EmitConstInstNil()
	}
	operator := ""
	if ctx.ComparisonOperator() != nil {
		operator = ctx.ComparisonOperator().GetText()
	}
	return b.EmitBinOp(rustBinaryOpcode(operator), left, right)
}

func (b *singleFileBuilder) visitLazyBoolean(ctx *rustparser.LazyBooleanExpressionContext) ssa.Value {
	return b.BuildShortCircuit(
		func() ssa.Value { return b.VisitExpression(ctx.Expression(0)) },
		func() ssa.Value { return b.VisitExpression(ctx.Expression(1)) },
		ctx.OROR() == nil,
	)
}

func (b *singleFileBuilder) visitNegation(ctx *rustparser.NegationExpressionContext) ssa.Value {
	value := b.VisitExpression(ctx.Expression())
	if value == nil {
		value = b.EmitConstInstNil()
	}
	if ctx.NOT() != nil {
		return b.EmitUnOp(ssa.OpNot, value)
	}
	return b.EmitUnOp(ssa.OpNeg, value)
}

func (b *singleFileBuilder) visitReturn(ctx *rustparser.ReturnExpressionContext) ssa.Value {
	values := []ssa.Value{}
	if ctx.Expression() != nil {
		if value := b.VisitExpression(ctx.Expression()); value != nil {
			values = append(values, value)
		}
	}
	b.EmitReturn(values)
	return nil
}

func (b *singleFileBuilder) visitLoop(raw rustparser.ILoopExpressionContext) ssa.Value {
	loopCtx, ok := raw.(*rustparser.LoopExpressionContext)
	if !ok || loopCtx == nil {
		return nil
	}
	var label string
	if id := loopCtx.LoopLabel(); id != nil && id.LIFETIME_OR_LABEL() != nil {
		label = id.LIFETIME_OR_LABEL().GetText()
	}
	target := &breakTarget{outer: b.breakTarget, fn: b.Function, label: label, loop: true}
	b.breakTarget = target
	defer func() { b.breakTarget = target.outer }()
	loop := b.CreateLoopBuilderWithLabelName(label)
	switch {
	case loopCtx.InfiniteLoopExpression() != nil:
		infinite, ok := loopCtx.InfiniteLoopExpression().(*rustparser.InfiniteLoopExpressionContext)
		if !ok || infinite == nil {
			return nil
		}
		target.result = fmt.Sprintf("$loop.%d", b.CurrentBlock.GetId())
		b.AssignVariable(b.CreateLocalVariable(target.result), b.EmitConstInstNil())
		loop.SetUnconditional()
		loop.SetBody(func() {
			b.visitBlockExpression(infinite.BlockExpression(), false)
		})
	case loopCtx.PredicateLoopExpression() != nil:
		predicate, ok := loopCtx.PredicateLoopExpression().(*rustparser.PredicateLoopExpressionContext)
		if !ok || predicate == nil {
			return nil
		}
		loop.SetCondition(func() ssa.Value {
			return b.VisitExpression(predicate.Expression())
		})
		loop.SetBody(func() {
			b.visitBlockExpression(predicate.BlockExpression(), false)
		})
	case loopCtx.IteratorLoopExpression() != nil:
		iterator, ok := loopCtx.IteratorLoopExpression().(*rustparser.IteratorLoopExpressionContext)
		if !ok || iterator == nil {
			return nil
		}
		name := rustPatternName(iterator.Pattern())
		if span, ok := iterator.Expression().(*rustparser.RangeExpressionContext); ok && len(span.AllExpression()) == 2 {
			first := b.VisitExpression(span.Expression(0))
			last := b.VisitExpression(span.Expression(1))
			loop.SetIntegerRange(name, first, last, span.DOTDOTEQ() != nil)
		} else {
			loop.SetIterator(name, b.VisitExpression(iterator.Expression()))
		}
		loop.SetBody(func() {
			b.visitBlockExpression(iterator.BlockExpression(), false)
		})
	default:
		return nil
	}
	loop.Finish()
	if target.result != "" && !b.IsBlockFinish() {
		return b.ReadValue(target.result)
	}
	return nil
}

func (b *singleFileBuilder) visitCallParams(raw rustparser.ICallParamsContext) []ssa.Value {
	params, ok := raw.(*rustparser.CallParamsContext)
	if !ok || params == nil {
		return nil
	}
	values := make([]ssa.Value, 0, len(params.AllExpression()))
	for _, expr := range params.AllExpression() {
		values = append(values, b.VisitExpression(expr))
	}
	return values
}

func (b *singleFileBuilder) assignToExpression(raw rustparser.IExpressionContext, value ssa.Value) {
	if value == nil {
		value = b.EmitConstInstNil()
	}
	switch left := raw.(type) {
	case *rustparser.PathExpression_Context:
		name := rustPathName(left.PathExpression())
		if name != "" {
			b.AssignVariable(b.CreateVariable(name), value)
		}
	case *rustparser.DereferenceExpressionContext:
		if dst := b.indirectTarget(b.VisitExpression(left.Expression())); dst != nil {
			b.AssignVariable(dst, value)
		}
	case *rustparser.FieldExpressionContext:
		object := b.indirect(b.VisitExpression(left.Expression()))
		key := ""
		if left.Identifier() != nil {
			key = left.Identifier().GetText()
		}
		if object != nil {
			b.AssignVariable(b.CreateMemberCallVariable(object, b.EmitConstInst(key)), value)
		}
	case *rustparser.IndexExpressionContext:
		object := b.indirect(b.VisitExpression(left.Expression(0)))
		index := b.VisitExpression(left.Expression(1))
		if object != nil && index != nil {
			b.indexed.Write(b.FunctionBuilder, object, index, value)
		}
	case *rustparser.TupleIndexingExpressionContext:
		if object := b.indirect(b.VisitExpression(left.Expression())); object != nil {
			b.AssignVariable(b.CreateMemberCallVariable(object, b.tupleIndex(left.TupleIndex())), value)
		}
	case *rustparser.GroupedExpressionContext:
		b.assignToExpression(left.Expression(), value)
	}
}

func rustPathName(raw rustparser.IPathExpressionContext) string {
	path, ok := raw.(*rustparser.PathExpressionContext)
	if !ok || path == nil || path.PathInExpression() == nil {
		return ""
	}
	inExpression, ok := path.PathInExpression().(*rustparser.PathInExpressionContext)
	if !ok || inExpression == nil || len(inExpression.AllPathExprSegment()) == 0 {
		return ""
	}
	segments := inExpression.AllPathExprSegment()
	last := segments[len(segments)-1]
	if last == nil || last.PathIdentSegment() == nil {
		return ""
	}
	return last.PathIdentSegment().GetText()
}

func rustBinaryOpcode(operator string) ssa.BinaryOpcode {
	switch operator {
	case "+":
		return ssa.OpAdd
	case "-":
		return ssa.OpSub
	case "*":
		return ssa.OpMul
	case "/":
		return ssa.OpDiv
	case "%":
		return ssa.OpMod
	case "<<":
		return ssa.OpShl
	case ">>":
		return ssa.OpShr
	case "&":
		return ssa.OpAnd
	case "|":
		return ssa.OpOr
	case "^":
		return ssa.OpXor
	case "==":
		return ssa.OpEq
	case "!=":
		return ssa.OpNotEq
	case "<":
		return ssa.OpLt
	case ">":
		return ssa.OpGt
	case "<=":
		return ssa.OpLtEq
	case ">=":
		return ssa.OpGtEq
	case "&&":
		return ssa.OpAnd
	case "||":
		return ssa.OpOr
	default:
		return ssa.OpAdd
	}
}

func trimRustIntSuffix(text string) string {
	text = strings.ReplaceAll(text, "_", "")
	for _, suffix := range []string{"isize", "usize", "i128", "u128", "i64", "u64", "i32", "u32", "i16", "u16", "i8", "u8"} {
		if strings.HasSuffix(text, suffix) {
			return strings.TrimSuffix(text, suffix)
		}
	}
	return text
}

func trimRustFloatSuffix(text string) string {
	text = strings.ReplaceAll(text, "_", "")
	for _, suffix := range []string{"f16", "f32", "f64", "f128"} {
		if strings.HasSuffix(text, suffix) {
			return strings.TrimSuffix(text, suffix)
		}
	}
	return text
}

func unquoteRustString(text string) string {
	text = strings.TrimPrefix(text, "c")
	text = strings.TrimPrefix(text, "b")
	text = strings.TrimPrefix(text, "r")
	text = strings.Trim(text, "#")
	text = strings.Trim(text, "\"")
	return text
}

func (b *singleFileBuilder) visitTypeCast(ctx *rustparser.TypeCastExpressionContext) ssa.Value {
	// TODO(ssa-rust): `as` has no runtime check; pointer/reference and user-defined casts collapse to TypeCast.
	value := b.VisitExpression(ctx.Expression())
	if value == nil {
		value = b.EmitConstInstNil()
	}
	typ := rustTypeFromText("")
	if ctx.TypeNoBounds() != nil {
		typ = rustTypeFromText(ctx.TypeNoBounds().GetText())
	}
	return b.EmitTypeCast(value, typ)
}

func rustTypeFromText(text string) ssa.Type {
	text = strings.TrimSpace(text)
	for strings.HasPrefix(text, "&") || strings.HasPrefix(text, "*") {
		text = strings.TrimSpace(strings.TrimLeft(text, "&*"))
	}
	switch text {
	case "f32", "f64":
		return ssa.CreateFloatType()
	case "i8", "i16", "i32", "i64", "i128", "isize",
		"u8", "u16", "u32", "u64", "u128", "usize":
		return ssa.CreateNumberType()
	case "bool":
		return ssa.CreateBooleanType()
	case "str", "String", "char":
		return ssa.CreateStringType()
	default:
		return ssa.CreateAnyType()
	}
}

func (b *singleFileBuilder) visitClosure(raw rustparser.IClosureExpressionContext) ssa.Value {
	ctx, ok := raw.(*rustparser.ClosureExpressionContext)
	if !ok || ctx == nil {
		return b.EmitConstInstNil()
	}
	previous := b.FunctionBuilder
	previousSupport := previous.SupportClosure
	previous.SupportClosure = true
	// TODO(ssa-rust): move/borrow capture, upvalue mutation, and lifetimes are not modeled.
	fn := previous.NewFunc("")
	b.FunctionBuilder = previous.PushFunction(fn)
	b.SupportClosure = true
	b.SetForceCapture(true)
	b.LoadGlobalVariable()
	if params := ctx.ClosureParameters(); params != nil {
		if list, ok := params.(*rustparser.ClosureParametersContext); ok && list != nil {
			for _, rawParam := range list.AllClosureParam() {
				param, ok := rawParam.(*rustparser.ClosureParamContext)
				if !ok || param == nil {
					continue
				}
				if name := rustPatternName(param.Pattern()); name != "" {
					b.NewParam(name)
				} else {
					b.NewParam("_")
				}
			}
		}
	}
	if ctx.Expression() != nil {
		if value := b.VisitExpression(ctx.Expression()); value != nil {
			b.EmitReturn([]ssa.Value{value})
		}
	} else if ctx.BlockExpression() != nil {
		if value := b.visitBlockExpression(ctx.BlockExpression(), false); value != nil {
			b.EmitReturn([]ssa.Value{value})
		}
	}
	b.Finish()
	b.SetForceCapture(false)
	b.FunctionBuilder = b.PopFunction()
	b.FunctionBuilder = previous
	previous.SupportClosure = previousSupport
	return fn
}

func (b *singleFileBuilder) visitMatch(raw rustparser.IMatchExpressionContext) ssa.Value {
	// TODO(ssa-rust): match exhaustiveness, enum variants, and destructuring patterns are not modeled.
	match, ok := raw.(*rustparser.MatchExpressionContext)
	if !ok || match == nil || match.MatchArms() == nil {
		return b.EmitConstInstNil()
	}
	subject := b.VisitExpression(match.Expression())
	if subject == nil {
		subject = b.EmitConstInstNil()
	}
	arms, ok := match.MatchArms().(*rustparser.MatchArmsContext)
	if !ok || arms == nil {
		return b.EmitConstInstNil()
	}
	allArms := arms.AllMatchArm()
	expressions := arms.AllMatchArmExpression()
	cases := make([]ssa.MatchCase, 0, len(allArms))
	for i, rawArm := range allArms {
		arm, ok := rawArm.(*rustparser.MatchArmContext)
		if !ok || arm == nil {
			continue
		}
		var guard func() ssa.Value
		if g, ok := arm.MatchArmGuard().(*rustparser.MatchArmGuardContext); ok && g != nil && g.Expression() != nil {
			guard = func() ssa.Value { return b.VisitExpression(g.Expression()) }
		}
		body := func() ssa.Value {
			if i < len(expressions) {
				if expr, ok := expressions[i].(*rustparser.MatchArmExpressionContext); ok && expr != nil {
					if expr.Expression() != nil {
						return b.VisitExpression(expr.Expression())
					}
					if expr.ExpressionWithBlock() != nil {
						return b.visitExpressionWithBlock(expr.ExpressionWithBlock())
					}
				}
			}
			if arms.Expression() != nil {
				return b.VisitExpression(arms.Expression())
			}
			return b.EmitConstInstNil()
		}
		cases = append(cases, b.NewPatternCase(subject, func() (ssa.Value, []string) {
			return b.rustPatternCondition(subject, arm.Pattern())
		}, guard, body))
	}
	return b.BuildMatchValue(cases, nil)
}

func (b *singleFileBuilder) rustPatternCondition(subject ssa.Value, raw rustparser.IPatternContext) (ssa.Value, []string) {
	pattern, ok := raw.(*rustparser.PatternContext)
	if !ok || pattern == nil || len(pattern.AllPatternNoTopAlt()) == 0 {
		return b.EmitConstInst(true), nil
	}
	var result ssa.Value
	var bindings []string
	for _, rawAlt := range pattern.AllPatternNoTopAlt() {
		alt, ok := rawAlt.(*rustparser.PatternNoTopAltContext)
		if !ok || alt == nil {
			continue
		}
		condition, names := b.rustPatternNoTopAltCondition(subject, alt)
		bindings = append(bindings, names...)
		if result == nil {
			result = condition
		} else {
			result = b.EmitBinOp(ssa.OpOr, result, condition)
		}
	}
	if result == nil {
		result = b.EmitConstInst(true)
	}
	return result, bindings
}

func (b *singleFileBuilder) rustPatternNoTopAltCondition(subject ssa.Value, alt *rustparser.PatternNoTopAltContext) (ssa.Value, []string) {
	if alt.RangePattern() != nil {
		return b.rustRangePatternCondition(subject, alt.RangePattern().GetText()), nil
	}
	without, ok := alt.PatternWithoutRange().(*rustparser.PatternWithoutRangeContext)
	if !ok || without == nil {
		return b.EmitConstInst(true), nil
	}
	switch {
	case without.WildcardPattern() != nil || without.RestPattern() != nil:
		return b.EmitConstInst(true), nil
	case without.LiteralPattern() != nil:
		if value := b.rustLiteralPatternValue(without.LiteralPattern()); value != nil {
			return b.EmitBinOp(ssa.OpEq, subject, value), nil
		}
		return b.EmitConstInst(true), nil
	case without.IdentifierPattern() != nil:
		identifier, ok := without.IdentifierPattern().(*rustparser.IdentifierPatternContext)
		if !ok || identifier == nil || identifier.Identifier() == nil {
			return b.EmitConstInst(true), nil
		}
		name := identifier.Identifier().GetText()
		if name == "_" {
			return b.EmitConstInst(true), nil
		}
		return b.EmitConstInst(true), []string{name}
	case without.GroupedPattern() != nil:
		grouped, ok := without.GroupedPattern().(*rustparser.GroupedPatternContext)
		if ok && grouped != nil {
			return b.rustPatternCondition(subject, grouped.Pattern())
		}
	case without.PathPattern() != nil:
		if strings.HasSuffix(without.PathPattern().GetText(), "None") {
			return b.EmitBinOp(ssa.OpEq, subject, b.EmitConstInstNil()), nil
		}
		// TODO(ssa-rust): non-None path patterns (enum variants/constants) become a catch-all arm.
		return b.EmitConstInst(true), nil
	case without.TupleStructPattern() != nil:
		text := without.TupleStructPattern().GetText()
		if strings.HasSuffix(strings.TrimSpace(strings.SplitN(text, "(", 2)[0]), "None") {
			return b.EmitBinOp(ssa.OpEq, subject, b.EmitConstInstNil()), nil
		}
		// TODO(ssa-rust): tuple/struct pattern fields are not destructured or bound.
		return b.EmitConstInst(true), nil
	}
	return b.EmitConstInst(true), nil
}

func (b *singleFileBuilder) rustRangePatternCondition(subject ssa.Value, text string) ssa.Value {
	// A missing bound means an open end. A symbolic bound is a
	// comparison with an unknown value, never a guaranteed match.
	lo, hi, ok := strings.Cut(text, "..")
	if !ok {
		return b.EmitUndefined(text)
	}
	inclusive := strings.HasPrefix(hi, "=") || strings.HasPrefix(hi, ".")
	if inclusive {
		hi = hi[1:]
	}
	compare := func(bound string, op ssa.BinaryOpcode) ssa.Value {
		var value ssa.Value
		if n, err := strconv.ParseInt(trimRustIntSuffix(bound), 0, 64); err == nil {
			value = b.EmitConstInst(n)
		} else {
			value = b.EmitUndefined(bound)
		}
		return b.EmitBinOp(op, subject, value)
	}
	if hi == "" {
		return compare(lo, ssa.OpGtEq)
	}
	var op ssa.BinaryOpcode = ssa.OpLt
	if inclusive {
		op = ssa.OpLtEq
	}
	upper := compare(hi, op)
	if lo == "" {
		return upper
	}
	return b.EmitBinOp(ssa.OpLogicAnd, compare(lo, ssa.OpGtEq), upper)
}

func (b *singleFileBuilder) rustLiteralPatternValue(raw rustparser.ILiteralPatternContext) ssa.Value {
	literal, ok := raw.(*rustparser.LiteralPatternContext)
	if !ok || literal == nil {
		return nil
	}
	negative := literal.MINUS() != nil
	switch {
	case literal.KW_TRUE() != nil:
		return b.EmitConstInst(true)
	case literal.KW_FALSE() != nil:
		return b.EmitConstInst(false)
	case literal.INTEGER_LITERAL() != nil:
		text := trimRustIntSuffix(literal.INTEGER_LITERAL().GetText())
		if value, err := strconv.ParseInt(text, 0, 64); err == nil {
			if negative {
				value = -value
			}
			return b.EmitConstInst(value)
		}
	case literal.FLOAT_LITERAL() != nil:
		text := trimRustFloatSuffix(literal.FLOAT_LITERAL().GetText())
		if value, err := strconv.ParseFloat(text, 64); err == nil {
			if negative {
				value = -value
			}
			return b.EmitConstInst(value)
		}
	case literal.STRING_LITERAL() != nil:
		return b.EmitConstInst(unquoteRustString(literal.STRING_LITERAL().GetText()))
	case literal.RAW_STRING_LITERAL() != nil:
		return b.EmitConstInst(unquoteRustString(literal.RAW_STRING_LITERAL().GetText()))
	case literal.CHAR_LITERAL() != nil:
		return b.EmitConstInst(strings.Trim(literal.CHAR_LITERAL().GetText(), "'"))
	}
	return nil
}

func (b *singleFileBuilder) visitStructExpression(raw rustparser.IStructExpressionContext) ssa.Value {
	expression, ok := raw.(*rustparser.StructExpressionContext)
	if !ok || expression == nil {
		return b.EmitUndefined("struct")
	}
	container := b.EmitEmptyContainer()
	container.SetType(ssa.NewStructType())
	if unit := expression.StructExprUnit(); unit != nil {
		if path := unit.PathInExpression(); path != nil {
			b.rememberReceiver(container, path.GetText())
		}
		return container
	}
	if tuple, ok := expression.StructExprTuple().(*rustparser.StructExprTupleContext); ok && tuple != nil {
		if path := tuple.PathInExpression(); path != nil {
			b.rememberReceiver(container, path.GetText())
		}
		for index, rawExpr := range tuple.AllExpression() {
			value := b.VisitExpression(rawExpr)
			if value == nil {
				value = b.EmitConstInstNil()
			}
			key := b.EmitConstInst(int64(index))
			b.AssignVariable(b.CreateMemberCallVariable(container, key), value)
		}
		return container
	}
	structExpr, ok := expression.StructExprStruct().(*rustparser.StructExprStructContext)
	if ok && structExpr != nil && structExpr.PathInExpression() != nil {
		b.rememberReceiver(container, structExpr.PathInExpression().GetText())
	}
	if !ok || structExpr == nil {
		return container
	}
	fields := structExpr.StructExprFields()
	if fields == nil {
		b.copyRemainingFields(container, structExpr.StructBase())
		return container
	}
	for _, rawField := range fields.AllStructExprField() {
		field, ok := rawField.(*rustparser.StructExprFieldContext)
		if !ok || field == nil {
			continue
		}
		name := ""
		if field.Identifier() != nil {
			name = field.Identifier().GetText()
		} else if field.TupleIndex() != nil {
			name = field.TupleIndex().GetText()
		}
		if name == "" {
			continue
		}
		value := ssa.Value(nil)
		if field.COLON() != nil && field.Expression() != nil {
			value = b.VisitExpression(field.Expression())
		} else {
			value = b.ReadValue(name)
		}
		if value == nil {
			value = b.EmitConstInstNil()
		}
		b.AssignVariable(b.CreateMemberCallVariable(container, b.EmitConstInst(name)), value)
	}
	b.copyRemainingFields(container, fields.StructBase())
	return container
}

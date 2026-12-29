package swift2ssa

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	"github.com/yaklang/yaklang/common/yak/ssa"
	swiftparser "github.com/yaklang/yaklang/common/yak/swift/parser"
)

type postfixState struct {
	value        ssa.Value
	typeRef      *declaration
	simpleName   string
	implicit     string
	methodFn     *ssa.Function
	methodRecv   ssa.Value
	methodStatic bool
}

func (b *swiftBuilder) buildExpression(raw swiftparser.IExpressionContext) ssa.Value {
	if raw == nil {
		return b.EmitConstInstNil()
	}
	return b.evalExpressionTree(raw)
}

func (b *swiftBuilder) evalExpressionTree(t antlr.Tree) ssa.Value {
	if t == nil {
		return b.EmitConstInstNil()
	}
	switch c := t.(type) {
	case *swiftparser.ExpressionContext:
		if c == nil || c.AssignmentExpression() == nil {
			return b.EmitConstInstNil()
		}
		return b.evalExpressionTree(c.AssignmentExpression())
	case *swiftparser.AssignmentExpressionContext:
		return b.evalAssignmentExpression(c)
	case *swiftparser.ConditionalExpressionContext:
		if c == nil || c.NilCoalescingExpression() == nil {
			return b.EmitConstInstNil()
		}
		cond := b.evalExpressionTree(c.NilCoalescingExpression())
		if c.QUESTION() != nil && c.Expression() != nil && c.ConditionalExpression() != nil {
			return b.buildTernary(cond, c.Expression(), c.ConditionalExpression())
		}
		return cond
	case *swiftparser.NilCoalescingExpressionContext:
		return b.evalNilCoalescing(c)
	case *swiftparser.LogicalOrExpressionContext:
		return b.evalLogicalOr(c)
	case *swiftparser.LogicalAndExpressionContext:
		return b.evalLogicalAnd(c)
	case *swiftparser.EqualityExpressionContext:
		return b.evalBinaryChain(c, func(child antlr.Tree) ssa.Value { return b.evalExpressionTree(child) })
	case *swiftparser.RelationalExpressionContext:
		return b.evalBinaryChain(c, func(child antlr.Tree) ssa.Value { return b.evalExpressionTree(child) })
	case *swiftparser.CastExpressionContext:
		return b.evalCastExpression(c)
	case *swiftparser.RangeExpressionContext:
		return b.evalRangeExpression(c)
	case *swiftparser.BitwiseExpressionContext:
		return b.evalBinaryChain(c, func(child antlr.Tree) ssa.Value { return b.evalExpressionTree(child) })
	case *swiftparser.ShiftExpressionContext:
		return b.evalBinaryChain(c, func(child antlr.Tree) ssa.Value { return b.evalExpressionTree(child) })
	case *swiftparser.MultiplicativeExpressionContext:
		return b.evalBinaryChain(c, func(child antlr.Tree) ssa.Value { return b.evalExpressionTree(child) })
	case *swiftparser.AdditiveExpressionContext:
		return b.evalBinaryChain(c, func(child antlr.Tree) ssa.Value { return b.evalExpressionTree(child) })
	case *swiftparser.UnaryExpressionContext:
		return b.evalUnaryExpression(c)
	case *swiftparser.PostfixExpressionContext:
		return b.evalPostfixExpression(c).value
	}
	// Some generated getters return helper contexts that wrap a single rule;
	// fall through to their only parser child when possible.
	if ctx, ok := t.(antlr.ParserRuleContext); ok {
		for i := 0; i < ctx.GetChildCount(); i++ {
			ch := ctx.GetChild(i)
			if _, terminal := ch.(antlr.TerminalNode); terminal {
				continue
			}
			if v := b.evalExpressionTree(ch); v != nil {
				return v
			}
		}
	}
	return b.EmitConstInstNil()
}

func swiftBinaryOpcode(op string) ssa.BinaryOpcode {
	switch strings.TrimSpace(op) {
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
	case "&&":
		return ssa.OpLogicAnd
	case "||":
		return ssa.OpLogicOr
	case "==", "===":
		return ssa.OpEq
	case "!=", "!==":
		return ssa.OpNotEq
	case "<":
		return ssa.OpLt
	case ">":
		return ssa.OpGt
	case "<=":
		return ssa.OpLtEq
	case ">=":
		return ssa.OpGtEq
	case "&":
		return ssa.OpAnd
	case "|":
		return ssa.OpOr
	case "^":
		return ssa.OpXor
	case "<<":
		return ssa.OpShl
	case ">>":
		return ssa.OpShr
	default:
		return ssa.OpAdd
	}
}

func (b *swiftBuilder) evalBinaryChain(ctx antlr.ParserRuleContext, eval func(antlr.Tree) ssa.Value) ssa.Value {
	if ctx == nil {
		return b.EmitConstInstNil()
	}
	var left ssa.Value
	op := ""
	for i := 0; i < ctx.GetChildCount(); i++ {
		ch := ctx.GetChild(i)
		if terminal, ok := ch.(antlr.TerminalNode); ok {
			text := terminal.GetText()
			if (op == "<" && text == "<") || (op == ">" && text == ">") {
				op += text
			} else {
				op = text
			}
			continue
		}
		right := eval(ch)
		if left == nil {
			left = right
			continue
		}
		if right == nil {
			right = b.EmitConstInstNil()
		}
		if left == nil {
			left = b.EmitConstInstNil()
		}
		// Two adjacent `<`/`>` tokens spell a shift operator in the grammar.
		if op == "<" || op == ">" {
			// Look ahead for the second half only if the child text leaves the
			// operator ambiguous; common arithmetic and comparisons are handled
			// by the token text directly.
		}
		left = b.EmitBinOp(swiftBinaryOpcode(op), left, right)
	}
	if left == nil {
		return b.EmitConstInstNil()
	}
	return left
}

func (b *swiftBuilder) evalNilCoalescing(ctx *swiftparser.NilCoalescingExpressionContext) ssa.Value {
	if ctx == nil || len(ctx.AllLogicalOrExpression()) == 0 {
		return b.EmitConstInstNil()
	}
	left := b.evalExpressionTree(ctx.LogicalOrExpression(0))
	for i := 1; i < len(ctx.AllLogicalOrExpression()); i++ {
		if left == nil {
			left = b.EmitConstInstNil()
		}
		if c, ok := ssa.ToConstInst(left); ok && c.ConstType == ssa.ConstTypeNormal && c.GetRawValue() == nil {
			left = b.evalExpressionTree(ctx.LogicalOrExpression(i))
			continue
		}
		rightCtx := ctx.LogicalOrExpression(i)
		// Evaluate the fallback only when the left side can be nil.
		if c, ok := ssa.ToConstInst(left); ok && c != nil && !(c.ConstType == ssa.ConstTypeNormal && c.GetRawValue() == nil) {
			continue
		}
		right := b.evalExpressionTree(rightCtx)
		name := swiftTempName("coalesce")
		b.AssignVariable(b.CreateLocalVariable(name), left)
		ib := b.CreateIfBuilder()
		ib.SetCondition(func() ssa.Value {
			return b.EmitBinOp(ssa.OpEq, b.ReadValue(name), b.EmitConstInstNil())
		}, func() {
			b.AssignVariable(b.CreateVariable(name), right)
		})
		ib.Build()
		left = b.ReadValue(name)
	}
	if left == nil {
		return b.EmitConstInstNil()
	}
	return left
}

func (b *swiftBuilder) evalLogicalOr(ctx *swiftparser.LogicalOrExpressionContext) ssa.Value {
	if ctx == nil || len(ctx.AllLogicalAndExpression()) == 0 {
		return b.EmitConstInstNil()
	}
	left := b.evalExpressionTree(ctx.LogicalAndExpression(0))
	for i := 1; i < len(ctx.AllLogicalAndExpression()); i++ {
		rightCtx := ctx.LogicalAndExpression(i)
		left = b.BuildShortCircuit(func() ssa.Value { return left }, func() ssa.Value {
			return b.evalExpressionTree(rightCtx)
		}, false)
	}
	return left
}

func (b *swiftBuilder) evalLogicalAnd(ctx *swiftparser.LogicalAndExpressionContext) ssa.Value {
	if ctx == nil || len(ctx.AllEqualityExpression()) == 0 {
		return b.EmitConstInstNil()
	}
	left := b.evalExpressionTree(ctx.EqualityExpression(0))
	for i := 1; i < len(ctx.AllEqualityExpression()); i++ {
		rightCtx := ctx.EqualityExpression(i)
		left = b.BuildShortCircuit(func() ssa.Value { return left }, func() ssa.Value {
			return b.evalExpressionTree(rightCtx)
		}, true)
	}
	return left
}

func (b *swiftBuilder) evalCastExpression(c *swiftparser.CastExpressionContext) ssa.Value {
	if c == nil || len(c.AllRangeExpression()) == 0 {
		return b.EmitConstInstNil()
	}
	left := b.evalExpressionTree(c.RangeExpression(0))
	if c.Type_() != nil {
		typ := b.resolveTypeText(c.Type_().GetText())
		if c.IS() != nil {
			return b.EmitBinOp(ssa.OpEq, b.EmitTypeValue(typ), left)
		}
		if c.AS() != nil {
			if typ != nil && left != nil {
				return b.EmitTypeCast(left, typ)
			}
		}
	}
	if len(c.AllRangeExpression()) > 1 {
		// Optional chained cast target is irrelevant for the value flow here.
		return b.evalExpressionTree(c.RangeExpression(0))
	}
	return left
}

func (b *swiftBuilder) evalRangeExpression(c *swiftparser.RangeExpressionContext) ssa.Value {
	if c == nil || len(c.AllBitwiseExpression()) == 0 {
		return b.EmitConstInstNil()
	}
	left := b.evalExpressionTree(c.BitwiseExpression(0))
	if len(c.AllBitwiseExpression()) == 1 {
		return left
	}
	right := b.evalExpressionTree(c.BitwiseExpression(1))
	if left == nil {
		left = b.EmitConstInstNil()
	}
	if right == nil {
		right = b.EmitConstInstNil()
	}
	inclusive := c.AllDOTDOTDOT() != nil && len(c.AllDOTDOTDOT()) > 0
	op := "..<"
	if inclusive {
		op = "..."
	}
	// Range values are represented by a call marker carrying the bounds; the
	// for-in lowering special-cases range syntax for integer loops.
	return b.EmitCall(b.NewCall(b.EmitUndefined("__swift_range_"+op), []ssa.Value{left, right}))
}

func (b *swiftBuilder) evalUnaryExpression(c *swiftparser.UnaryExpressionContext) ssa.Value {
	if c == nil {
		return b.EmitConstInstNil()
	}
	switch {
	case c.PrefixOperator() != nil:
		op := c.PrefixOperator().GetText()
		val := b.evalExpressionTree(c.UnaryExpression())
		if val == nil {
			val = b.EmitConstInstNil()
		}
		switch op {
		case "!":
			return b.EmitUnOp(ssa.OpNot, val)
		case "-":
			return b.EmitUnOp(ssa.OpNeg, val)
		case "+":
			return val
		case "~":
			return b.EmitUnOp(ssa.OpBitwiseNot, val)
		}
		return val
	case c.IDENTIFIER() != nil && c.UnaryExpression() != nil:
		// consume/copy/unsafe ownership and safety modifiers evaluate their
		// operand in place.
		return b.evalExpressionTree(c.UnaryExpression())
	case c.AMP() != nil:
		return b.evalExpressionTree(c.UnaryExpression())
	case c.TRY() != nil:
		return b.evalExpressionTree(c.UnaryExpression())
	case c.AwaitKeyword() != nil:
		return b.evalExpressionTree(c.UnaryExpression())
	case c.DOTDOTDOT() != nil || c.DOTDOTLT() != nil:
		if c.UnaryExpression() != nil {
			return b.evalExpressionTree(c.UnaryExpression())
		}
		return b.EmitConstInstNil()
	case c.PostfixExpression() != nil:
		if pe, ok := c.PostfixExpression().(*swiftparser.PostfixExpressionContext); ok && pe != nil {
			return b.evalPostfixExpression(pe).value
		}
	}
	return b.EmitConstInstNil()
}

func (b *swiftBuilder) evalAssignmentExpression(c *swiftparser.AssignmentExpressionContext) ssa.Value {
	if c == nil || c.ConditionalExpression() == nil {
		return b.EmitConstInstNil()
	}
	if c.AssignmentOperator() == nil || c.AssignmentExpression() == nil {
		return b.evalExpressionTree(c.ConditionalExpression())
	}
	rhs := b.evalExpressionTree(c.AssignmentExpression())
	if rhs == nil {
		rhs = b.EmitConstInstNil()
	}
	return b.assignTarget(c.ConditionalExpression(), rhs, c.AssignmentOperator().GetText())
}

func flattenLValue(raw antlr.Tree) *swiftparser.PostfixExpressionContext {
	if raw == nil {
		return nil
	}
	if p, ok := raw.(*swiftparser.PostfixExpressionContext); ok {
		return p
	}
	ctx, ok := raw.(antlr.ParserRuleContext)
	if !ok || ctx == nil {
		return nil
	}
	for i := 0; i < ctx.GetChildCount(); i++ {
		ch := ctx.GetChild(i)
		if _, terminal := ch.(antlr.TerminalNode); terminal {
			continue
		}
		if p := flattenLValue(ch); p != nil {
			return p
		}
	}
	return nil
}

func (b *swiftBuilder) assignTarget(raw antlr.Tree, rhs ssa.Value, op string) ssa.Value {
	postfix := flattenLValue(raw)
	if postfix == nil {
		return rhs
	}
	suffixes := postfix.AllPostfixSuffix()
	// Drop trailing force-unwraps from the lvalue path.
	for len(suffixes) > 0 {
		sc, ok := suffixes[len(suffixes)-1].(*swiftparser.PostfixSuffixContext)
		if !ok || sc == nil || sc.BANG() == nil {
			break
		}
		suffixes = suffixes[:len(suffixes)-1]
	}
	assignOp := strings.TrimSuffix(op, "=")
	apply := func(current ssa.Value) ssa.Value {
		if op == "=" || op == "" {
			return rhs
		}
		if current == nil {
			current = b.EmitConstInstNil()
		}
		if op == "??=" {
			return rhs
		}
		return b.EmitBinOp(swiftBinaryOpcode(assignOp), current, rhs)
	}
	if len(suffixes) == 0 {
		name := ""
		if id := postfix.PrimaryExpression(); id != nil {
			if p, ok := id.(*swiftparser.PrimaryExpressionContext); ok && p != nil && p.Identifier() != nil {
				name = p.Identifier().GetText()
			}
		}
		if name == "" || name == "_" {
			return rhs
		}
		if op != "=" && op != "" {
			current := b.lookupValue(name)
			rhs = apply(current)
		}
		b.assignIdentifier(name, rhs)
		return rhs
	}
	last, ok := suffixes[len(suffixes)-1].(*swiftparser.PostfixSuffixContext)
	if !ok || last == nil {
		return rhs
	}
	// Optional force suffix already stripped; handle member and subscript lvalues.
	if last.MemberName() != nil || last.DOT() != nil || last.DOUBLE_COLON() != nil {
		name := ""
		if last.MemberName() != nil {
			name = last.MemberName().GetText()
		}
		if name == "" {
			return rhs
		}
		state := b.evalPostfixParts(postfix.PrimaryExpression(), suffixes[:len(suffixes)-1])
		base := state.value
		if base == nil {
			base = b.EmitUndefined("receiver")
		}
		if op != "=" && op != "" {
			current := b.readMember(base, name, state.typeRef)
			rhs = apply(current)
		}
		b.assignMember(base, name, rhs)
		return rhs
	}
	if last.LBRACKET() != nil {
		state := b.evalPostfixParts(postfix.PrimaryExpression(), suffixes[:len(suffixes)-1])
		base := state.value
		if base == nil {
			base = b.EmitUndefined("collection")
		}
		key := b.firstArgumentValue(last.ArgumentList())
		if key == nil {
			key = b.EmitConstInst(int64(0))
		}
		if op != "=" && op != "" {
			current := b.subscriptRead(base, key)
			rhs = apply(current)
		}
		b.indexed.Write(b.FunctionBuilder, base, key, rhs)
		return rhs
	}
	return rhs
}

func (b *swiftBuilder) assignIdentifier(name string, val ssa.Value) {
	if name == "" || name == "_" || val == nil {
		return
	}
	if b.self != nil && b.currentOwner != nil && b.currentOwner.bp != nil && !b.localNames[name] {
		if b.currentOwner.bp.GetNormalMember(name) != nil {
			b.AssignVariable(b.CreateMemberCallVariable(b.self, b.EmitConstInst(name)), val)
			return
		}
	}
	b.localNames[name] = true
	b.AssignVariable(b.CreateVariable(name), val)
	if b.root != nil && b.FunctionBuilder == b.root {
		if prog := b.GetProgram(); prog != nil {
			prog.SetExportValue(name, val)
		}
	}
}

func (b *swiftBuilder) assignMember(base ssa.Value, name string, val ssa.Value) {
	if base == nil || name == "" || name == "self" || val == nil {
		return
	}
	if bp, ok := ssa.ToBluePrintType(base.GetType()); ok && bp != nil {
		if setter := bp.GetNormalMethod("set_" + name); setter != nil {
			if fn, ok := ssa.ToFunction(setter); ok && fn != nil {
				b.EmitCall(b.NewCall(fn, []ssa.Value{base, val}))
				return
			}
		}
	}
	key := b.EmitConstInst(name)
	if key == nil {
		return
	}
	b.AssignVariable(b.CreateMemberCallVariable(base, key), val)
}

func (b *swiftBuilder) readMember(base ssa.Value, name string, typeRef *declaration) ssa.Value {
	if name == "self" || name == "Type" {
		return base
	}
	key := b.EmitConstInst(name)
	if typeRef != nil && typeRef.bp != nil {
		bp := typeRef.bp
		if name == "init" {
			return b.instantiateType(typeRef, nil, nil)
		}
		if v := bp.GetStaticMember(name); v != nil {
			return v
		}
		if fn := bp.GetStaticMethod(name); fn != nil {
			return fn
		}
		if typeRef.enumValues != nil {
			if v := typeRef.enumValues[name]; v != nil {
				return v
			}
		}
		return b.EmitUndefined(name)
	}
	if base == nil {
		return b.EmitUndefined(name)
	}
	switch name {
	case "count":
		if n, ok := b.indexed.Length(base); ok {
			return b.EmitConstInst(int64(n))
		}
		if b.dictSizes != nil {
			if n, ok := b.dictSizes[base.GetId()]; ok {
				return b.EmitConstInst(int64(n))
			}
		}
	case "isEmpty":
		if n, ok := b.indexed.Length(base); ok {
			return b.EmitConstInst(n == 0)
		}
		if b.dictSizes != nil {
			if n, ok := b.dictSizes[base.GetId()]; ok {
				return b.EmitConstInst(n == 0)
			}
		}
	}
	if bp, ok := ssa.ToBluePrintType(base.GetType()); ok && bp != nil {
		if bp.GetNormalMember(name) != nil {
			return b.ReadMemberCallValue(base, key)
		}
		if getter := bp.GetNormalMethod(name); getter != nil {
			return b.EmitCall(b.NewCall(getter, []ssa.Value{base}))
		}
	}
	if v := b.ReadMemberCallValue(base, key); v != nil {
		return v
	}
	return b.EmitUndefined(name)
}

func (b *swiftBuilder) buildTernary(cond ssa.Value, thenCtx swiftparser.IExpressionContext, elseCtx swiftparser.IConditionalExpressionContext) ssa.Value {
	if cond == nil {
		cond = b.EmitConstInst(true)
	}
	name := swiftTempName("ternary")
	b.AssignVariable(b.CreateLocalVariable(name), b.EmitConstInstNil())
	ib := b.CreateIfBuilder()
	ib.SetCondition(func() ssa.Value { return cond }, func() {
		v := b.buildExpression(thenCtx)
		if v == nil {
			v = b.EmitConstInstNil()
		}
		b.AssignVariable(b.CreateVariable(name), v)
	})
	ib.SetElse(func() {
		v := b.evalExpressionTree(elseCtx)
		if v == nil {
			v = b.EmitConstInstNil()
		}
		b.AssignVariable(b.CreateVariable(name), v)
	})
	ib.Build()
	return b.ReadValue(name)
}

func (b *swiftBuilder) buildIfExpression(c *swiftparser.IfExpressionContext) ssa.Value {
	if c == nil {
		return b.EmitConstInstNil()
	}
	name := swiftTempName("ifexpr")
	b.AssignVariable(b.CreateLocalVariable(name), b.EmitConstInstNil())
	b.buildIfClause(c.ConditionList(), c.CodeBlock(), c.ElseClause(), func(v ssa.Value) {
		if v == nil {
			v = b.EmitConstInstNil()
		}
		b.AssignVariable(b.CreateVariable(name), v)
	})
	return b.ReadValue(name)
}

func (b *swiftBuilder) buildSwitchExpression(c *swiftparser.SwitchExpressionContext) ssa.Value {
	if c == nil {
		return b.EmitConstInstNil()
	}
	subject := b.buildExpression(c.Expression())
	if subject == nil {
		subject = b.EmitConstInstNil()
	}
	name := swiftTempName("switchexpr")
	b.AssignVariable(b.CreateLocalVariable(name), b.EmitConstInstNil())
	cases := c.AllSwitchCase()
	b.buildSwitchCases(subject, cases, func(v ssa.Value) {
		if v == nil {
			v = b.EmitConstInstNil()
		}
		b.AssignVariable(b.CreateVariable(name), v)
	})
	return b.ReadValue(name)
}

func (b *swiftBuilder) evalPostfixExpression(p *swiftparser.PostfixExpressionContext) postfixState {
	if p == nil {
		return postfixState{value: b.EmitConstInstNil()}
	}
	defer b.withRange(p)()
	return b.evalPostfixParts(p.PrimaryExpression(), p.AllPostfixSuffix())
}

func (b *swiftBuilder) evalPostfixParts(primary swiftparser.IPrimaryExpressionContext, suffixes []swiftparser.IPostfixSuffixContext) postfixState {
	state := b.evalPrimaryExpression(primary)
	for i := 0; i < len(suffixes); i++ {
		raw := suffixes[i]
		sc, ok := raw.(*swiftparser.PostfixSuffixContext)
		if !ok || sc == nil {
			continue
		}
		// Optional chaining suffix: ?.member, ?(args), ?[key]
		if sc.QUESTION() != nil && (sc.DOT() != nil || sc.LPAREN() != nil || sc.LBRACKET() != nil) {
			if sc.DOT() != nil && sc.MemberName() != nil {
				name := sc.MemberName().GetText()
				// A following call suffix turns this into an optional method call.
				if i+1 < len(suffixes) && isPostfixCallSuffix(suffixes[i+1]) {
					args, labels, next := b.consumePostfixCall(suffixes, i+1)
					state = b.callMember(state, name, args, labels)
					i = next
					continue
				}
				state = b.memberState(state, name)
				continue
			}
			if sc.LPAREN() != nil {
				var args []ssa.Value
				var labels []string
				if sc.ArgumentList() != nil {
					args, labels = b.evalArgumentList(sc.ArgumentList())
				}
				var next int
				args, labels, next = b.appendTrailingClosures(suffixes, i+1, args, labels)
				i = next
				state = b.invokeCall(state, args, labels)
				continue
			}
			if sc.LBRACKET() != nil {
				key := b.firstArgumentValue(sc.ArgumentList())
				if key == nil {
					key = b.EmitConstInst(int64(0))
				}
				if state.value != nil {
					state.value = b.subscriptRead(state.value, key)
				}
				state.typeRef = nil
				continue
			}
		}
		if sc.DOT() != nil || sc.DOUBLE_COLON() != nil {
			name := ""
			if sc.MemberName() != nil {
				name = sc.MemberName().GetText()
			} else if sc.IntegerLiteral() != nil {
				name = sc.IntegerLiteral().GetText()
			}
			if name == "" {
				continue
			}
			if i+1 < len(suffixes) && isPostfixCallSuffix(suffixes[i+1]) {
				args, labels, next := b.consumePostfixCall(suffixes, i+1)
				state = b.callMember(state, name, args, labels)
				i = next
				continue
			}
			state = b.memberState(state, name)
			continue
		}
		if sc.LPAREN() != nil {
			var args []ssa.Value
			var labels []string
			if sc.ArgumentList() != nil {
				args, labels = b.evalArgumentList(sc.ArgumentList())
			}
			var next int
			args, labels, next = b.appendTrailingClosures(suffixes, i+1, args, labels)
			i = next
			state = b.invokeCall(state, args, labels)
			continue
		}
		if sc.LBRACKET() != nil {
			key := b.firstArgumentValue(sc.ArgumentList())
			if key == nil {
				key = b.EmitConstInst(int64(0))
			}
			if state.value != nil {
				state.value = b.subscriptRead(state.value, key)
			}
			state.typeRef = nil
			continue
		}
		if sc.TrailingClosures() != nil {
			args, labels := b.evalTrailingClosures(sc.TrailingClosures())
			state = b.invokeCall(state, args, labels)
			continue
		}
		if sc.BANG() != nil {
			// Force unwrap preserves the dataflow value.
			continue
		}
		if sc.PLUS_PLUS() != nil || sc.MINUS_MINUS() != nil {
			if state.value != nil {
				if sc.PLUS_PLUS() != nil {
					state.value = b.EmitBinOp(ssa.OpAdd, state.value, b.EmitConstInst(int64(1)))
				} else {
					state.value = b.EmitBinOp(ssa.OpSub, state.value, b.EmitConstInst(int64(1)))
				}
			}
			continue
		}
	}
	if state.value == nil {
		state.value = b.EmitConstInstNil()
	}
	return state
}

func isPostfixCallSuffix(raw swiftparser.IPostfixSuffixContext) bool {
	sc, ok := raw.(*swiftparser.PostfixSuffixContext)
	if !ok || sc == nil {
		return false
	}
	if sc.TrailingClosures() != nil {
		return true
	}
	if sc.LPAREN() != nil && sc.QUESTION() == nil && sc.DOT() == nil && sc.LBRACKET() == nil {
		return true
	}
	return false
}

func (b *swiftBuilder) consumePostfixCall(suffixes []swiftparser.IPostfixSuffixContext, idx int) ([]ssa.Value, []string, int) {
	if idx >= len(suffixes) {
		return nil, nil, idx
	}
	sc, ok := suffixes[idx].(*swiftparser.PostfixSuffixContext)
	if !ok || sc == nil {
		return nil, nil, idx
	}
	var args []ssa.Value
	var labels []string
	next := idx + 1
	if sc.TrailingClosures() != nil {
		args, labels = b.evalTrailingClosures(sc.TrailingClosures())
	} else if sc.LPAREN() != nil {
		if sc.ArgumentList() != nil {
			args, labels = b.evalArgumentList(sc.ArgumentList())
		}
		args, labels, next = b.appendTrailingClosures(suffixes, next, args, labels)
	}
	return args, labels, next - 1
}

func (b *swiftBuilder) appendTrailingClosures(suffixes []swiftparser.IPostfixSuffixContext, idx int, args []ssa.Value, labels []string) ([]ssa.Value, []string, int) {
	for idx < len(suffixes) {
		sc, ok := suffixes[idx].(*swiftparser.PostfixSuffixContext)
		if !ok || sc == nil || sc.TrailingClosures() == nil {
			break
		}
		moreArgs, moreLabels := b.evalTrailingClosures(sc.TrailingClosures())
		args = append(args, moreArgs...)
		labels = append(labels, moreLabels...)
		idx++
	}
	return args, labels, idx - 1
}

func (b *swiftBuilder) evalPrimaryExpression(raw swiftparser.IPrimaryExpressionContext) postfixState {
	p, ok := raw.(*swiftparser.PrimaryExpressionContext)
	if !ok || p == nil {
		return postfixState{value: b.EmitConstInstNil()}
	}
	switch {
	case p.Literal() != nil:
		return postfixState{value: b.evalLiteral(p.Literal())}
	case p.SelfExpression() != nil:
		val := b.self
		if val == nil {
			val = b.lookupValue("self")
		}
		return postfixState{value: val}
	case p.SuperExpression() != nil:
		val := b.self
		if val == nil {
			val = b.lookupValue("super")
		}
		return postfixState{value: val}
	case p.ImplicitMemberExpression() != nil:
		im, ok := p.ImplicitMemberExpression().(*swiftparser.ImplicitMemberExpressionContext)
		name := ""
		if ok && im != nil && im.MemberName() != nil {
			name = im.MemberName().GetText()
		}
		return postfixState{value: b.EmitConstInst(name), implicit: name}
	case p.HashExpression() != nil:
		h, ok := p.HashExpression().(*swiftparser.HashExpressionContext)
		name := "#"
		if ok && h != nil && h.Identifier() != nil {
			name += h.Identifier().GetText()
		}
		return postfixState{value: b.EmitUndefined(name)}
	case p.ArrayLiteral() != nil:
		return postfixState{value: b.buildArrayLiteral(p.ArrayLiteral())}
	case p.DictionaryLiteral() != nil:
		return postfixState{value: b.buildDictionaryLiteral(p.DictionaryLiteral())}
	case p.EmptyDictLiteral() != nil:
		res := b.EmitCall(b.NewCall(b.EmitUndefined("__swift_dictionary__"), nil))
		b.indexed.BindMap(b.FunctionBuilder, res, nil, true)
		if b.dictSizes != nil && res != nil {
			b.dictSizes[res.GetId()] = 0
		}
		return postfixState{value: res}
	case p.TupleExpression() != nil:
		return postfixState{value: b.buildTupleExpression(p.TupleExpression())}
	case p.ClosureExpression() != nil:
		return postfixState{value: b.buildClosureExpression(p.ClosureExpression())}
	case p.IfExpression() != nil:
		if ife, ok := p.IfExpression().(*swiftparser.IfExpressionContext); ok {
			return postfixState{value: b.buildIfExpression(ife)}
		}
	case p.SwitchExpression() != nil:
		if sw, ok := p.SwitchExpression().(*swiftparser.SwitchExpressionContext); ok {
			return postfixState{value: b.buildSwitchExpression(sw)}
		}
	case p.TypeExpression() != nil:
		return postfixState{value: b.EmitUndefined(p.TypeExpression().GetText()), implicit: p.TypeExpression().GetText()}
	case p.FunctionTypeExpression() != nil:
		return postfixState{value: b.EmitUndefined("__swift_function_type__")}
	case p.CollectionTypeConstructor() != nil:
		var args []ssa.Value
		if c, ok := p.CollectionTypeConstructor().(*swiftparser.CollectionTypeConstructorContext); ok && c != nil && c.ArgumentList() != nil {
			args, _ = b.evalArgumentList(c.ArgumentList())
		}
		return postfixState{value: b.EmitCall(b.NewCall(b.EmitUndefined("__swift_collection_init__"), args))}
	case p.KeyPathExpression() != nil:
		return postfixState{value: b.EmitConstInst(p.KeyPathExpression().GetText())}
	case p.OperatorReference() != nil:
		return postfixState{value: b.EmitUndefined(p.OperatorReference().GetText())}
	case p.UNDERSCORE() != nil:
		return postfixState{value: b.EmitConstInstNil()}
	case p.DollarIdentifier() != nil:
		name := p.DollarIdentifier().GetText()
		if b.localNames[name] {
			return postfixState{value: b.ReadValue(name)}
		}
		return postfixState{value: b.lookupValue(name), simpleName: name}
	case p.Identifier() != nil:
		name := p.Identifier().GetText()
		if name == "nil" {
			return postfixState{value: b.EmitConstInstNil()}
		}
		if b.localNames[name] {
			return postfixState{value: b.ReadValue(name), simpleName: name}
		}
		if b.self != nil && b.currentOwner != nil && b.currentOwner.bp != nil {
			if f := b.currentOwner.fieldMap[name]; f != nil {
				if f.static {
					if b.currentOwner.bp.GetStaticMember(name) != nil {
						return postfixState{value: b.currentOwner.bp.GetStaticMember(name)}
					}
					if f.value != nil {
						return postfixState{value: f.value}
					}
					return postfixState{value: b.EmitUndefined(name)}
				}
				if f.computed && f.getter != nil && f.getter.fn != nil {
					return postfixState{value: b.EmitCall(b.NewCall(f.getter.fn, []ssa.Value{b.self}))}
				}
				return postfixState{value: b.ReadMemberCallValue(b.self, b.EmitConstInst(name))}
			}
			if md := b.currentOwner.findMethod(name); md != nil && md.fn != nil {
				if md.kind == declMethod && md.static {
					return postfixState{value: md.fn, simpleName: name, methodFn: md.fn, methodStatic: true}
				}
				return postfixState{value: md.fn, simpleName: name, methodFn: md.fn, methodRecv: b.self}
			}
			if m := b.currentOwner.bp.GetNormalMethod(name); m != nil {
				if fn, ok := ssa.ToFunction(m); ok && fn != nil {
					return postfixState{value: fn, simpleName: name, methodFn: fn, methodRecv: b.self}
				}
			}
			if m := b.currentOwner.bp.GetStaticMethod(name); m != nil {
				if fn, ok := ssa.ToFunction(m); ok && fn != nil {
					return postfixState{value: fn, simpleName: name, methodFn: fn, methodStatic: true}
				}
			}
		}
		if td := b.lookupTypeDecl(name); td != nil && td.bp != nil {
			return postfixState{typeRef: td}
		}
		return postfixState{value: b.lookupValue(name), simpleName: name}
	}
	return postfixState{value: b.EmitConstInstNil()}
}

func (b *swiftBuilder) callMember(state postfixState, name string, args []ssa.Value, labels []string) postfixState {
	if state.typeRef != nil {
		td := state.typeRef
		if name == "init" {
			v := b.instantiateType(td, args, labels)
			state.value = v
			state.typeRef = nil
			return state
		}
		if td.bp != nil {
			if fn := td.bp.GetStaticMethod(name); fn != nil {
				if f, ok := ssa.ToFunction(fn); ok && f != nil {
					state.value = b.EmitCall(b.NewCall(f, b.callArgsFor(f, args, labels)))
					state.typeRef = nil
					return state
				}
			}
		}
		if td.bp != nil {
			if member := td.bp.GetStaticMember(name); member != nil {
				if fn, ok := ssa.ToFunction(member); ok && fn != nil {
					state.value = b.EmitCall(b.NewCall(fn, b.callArgsFor(fn, args, labels)))
				} else if td.enumValues[name] != nil && len(args) > 0 {
					values := make([]ssa.Value, 0, len(args)+1)
					values = append(values, b.EmitConstInst(name))
					values = append(values, args...)
					enumVal := b.EmitCall(b.NewCall(b.EmitUndefined("__swift_enum__"), values))
					if enumVal != nil {
						b.indexed.Bind(b.FunctionBuilder, enumVal, values, true)
						enumVal.SetType(td.bp)
					}
					state.value = enumVal
				} else {
					state.value = member
					if td.enumValues[name] != nil {
						state.value.SetType(td.bp)
					}
				}
				state.typeRef = nil
				return state
			}
		}
		state.value = b.EmitUndefined(name)
		state.typeRef = nil
		return state
	}
	recv := state.value
	if recv == nil {
		recv = b.EmitUndefined("receiver")
	}
	state.value = b.callMemberValue(recv, name, args, labels)
	state.typeRef = nil
	state.implicit = ""
	return state
}

func (b *swiftBuilder) subscriptRead(recv ssa.Value, key ssa.Value) ssa.Value {
	if recv != nil && key != nil {
		if bp, ok := ssa.ToBluePrintType(recv.GetType()); ok && bp != nil {
			if fnVal := bp.GetNormalMethod("subscript"); fnVal != nil {
				if fn, ok := ssa.ToFunction(fnVal); ok && fn != nil {
					return b.EmitCall(b.NewCall(fn, []ssa.Value{recv, key}))
				}
			}
		}
		return b.indexed.Read(b.FunctionBuilder, recv, key)
	}
	return b.EmitConstInstNil()
}

func (b *swiftBuilder) pickInitializer(td *declaration, args []ssa.Value, labels []string) *declaration {
	if td == nil || len(td.inits) == 0 {
		return nil
	}
	var fallback *declaration
	for _, init := range td.inits {
		if init == nil || init.fn == nil {
			continue
		}
		params := init.params
		if fallback == nil {
			fallback = init
		}
		if len(args) > len(params) {
			continue
		}
		used := make([]bool, len(params))
		ok := true
		for i := range args {
			label := ""
			if i < len(labels) {
				label = labels[i]
			}
			if label == "" {
				continue
			}
			found := -1
			for pi, p := range params {
				if !used[pi] && p.label == label {
					found = pi
					break
				}
			}
			if found < 0 {
				ok = false
				break
			}
			used[found] = true
		}
		if !ok {
			continue
		}
		if len(args) == len(params) {
			return init
		}
		// Positional arguments fill leading parameters; omitted trailing
		// parameters must carry defaults (or be unlabelled).
		okDefault := true
		for i := len(args); i < len(params); i++ {
			if used[i] {
				continue
			}
			if !params[i].hasDefault {
				// A supplied labelled argument could still cover this slot.
				covered := false
				for j := range args {
					label := ""
					if j < len(labels) {
						label = labels[j]
					}
					if label != "" && params[i].label == label {
						covered = true
						break
					}
				}
				if !covered {
					okDefault = false
					break
				}
			}
		}
		if okDefault {
			return init
		}
	}
	return fallback
}

func (b *swiftBuilder) callMemberValue(recv ssa.Value, name string, args []ssa.Value, labels []string) ssa.Value {
	if name == "init" && recv != nil && b.symbols != nil {
		if bp, ok := ssa.ToBluePrintType(recv.GetType()); ok && bp != nil {
			if td := b.symbols.typeDeclaration(bp); td != nil {
				if init := b.pickInitializer(td, args, labels); init != nil && init.fn != nil {
					callArgs := append([]ssa.Value{recv}, b.callArgsFor(init.fn, args, labels)...)
					b.EmitCall(b.NewCall(init.fn, callArgs))
					return recv
				}
			}
		}
	}
	if bp, ok := ssa.ToBluePrintType(recv.GetType()); ok && bp != nil {
		if fnVal := bp.GetNormalMethod(name); fnVal != nil {
			if fn, ok := ssa.ToFunction(fnVal); ok && fn != nil {
				return b.EmitCall(b.NewCall(fn, append([]ssa.Value{recv}, b.callArgsFor(fn, args, labels)...)))
			}
		}
		if fnVal := bp.GetStaticMethod(name); fnVal != nil {
			if fn, ok := ssa.ToFunction(fnVal); ok && fn != nil {
				return b.EmitCall(b.NewCall(fn, b.callArgsFor(fn, args, labels)))
			}
		}
		if member := bp.GetNormalMember(name); member != nil {
			if fn, ok := ssa.ToFunction(member); ok && fn != nil {
				return b.EmitCall(b.NewCall(fn, args))
			}
		}
	}
	// Common collection methods over literal arrays/dictionaries.
	if name == "append" && len(args) == 1 {
		if n, ok := b.indexed.Length(recv); ok {
			key := b.EmitConstInst(int64(n))
			b.AssignVariable(b.CreateMemberCallVariable(recv, key), args[0])
			return args[0]
		}
	}
	if name == "count" && len(args) == 0 {
		if n, ok := b.indexed.Length(recv); ok {
			return b.EmitConstInst(int64(n))
		}
	}
	if name == "isEmpty" && len(args) == 0 {
		if n, ok := b.indexed.Length(recv); ok {
			return b.EmitConstInst(n == 0)
		}
	}
	key := b.EmitConstInst(name)
	if key != nil {
		if mem := b.ReadMemberCallValue(recv, key); mem != nil {
			if fn, ok := ssa.ToFunction(mem); ok && fn != nil {
				return b.EmitCall(b.NewCall(fn, args))
			}
		}
	}
	return b.EmitCall(b.NewCall(b.EmitUndefined(name), args))
}

func (b *swiftBuilder) memberState(state postfixState, name string) postfixState {
	if state.typeRef != nil {
		state.value = b.readMember(nil, name, state.typeRef)
		state.typeRef = nil
		return state
	}
	state.value = b.readMember(state.value, name, nil)
	state.simpleName = ""
	state.implicit = ""
	state.methodFn = nil
	state.methodRecv = nil
	return state
}

func (b *swiftBuilder) invokeCall(state postfixState, args []ssa.Value, labels []string) postfixState {
	if state.typeRef != nil {
		state.value = b.instantiateType(state.typeRef, args, labels)
		state.typeRef = nil
		return state
	}
	if state.methodFn != nil {
		callArgs := b.callArgsFor(state.methodFn, args, labels)
		if state.methodRecv != nil && !state.methodStatic {
			callArgs = append([]ssa.Value{state.methodRecv}, callArgs...)
		}
		state.value = b.EmitCall(b.NewCall(state.methodFn, callArgs))
		state.methodFn = nil
		state.methodRecv = nil
		state.simpleName = ""
		return state
	}
	if state.implicit != "" {
		// Implicit member constructing an enum case. Without payload it is a
		// bare tag used for comparisons; with payload it becomes a sequence
		// [tag, payload...] so switch patterns can bind associated values.
		if len(args) == 0 {
			state.value = b.EmitConstInst(state.implicit)
			state.implicit = ""
			return state
		}
		values := make([]ssa.Value, 0, len(args)+1)
		values = append(values, b.EmitConstInst(state.implicit))
		values = append(values, args...)
		enumVal := b.EmitCall(b.NewCall(b.EmitUndefined("__swift_enum__"), values))
		if enumVal != nil {
			b.indexed.Bind(b.FunctionBuilder, enumVal, values, true)
		}
		state.value = enumVal
		state.implicit = ""
		return state
	}
	callee := state.value
	if callee == nil {
		callee = b.EmitUndefined(state.simpleName)
	}
	if c, ok := ssa.ToConstInst(callee); ok && c != nil && c.IsString() {
		return state
	}
	if fn, ok := ssa.ToFunction(callee); ok && fn != nil {
		args = b.callArgsFor(fn, args, labels)
	}
	state.value = b.EmitCall(b.NewCall(callee, args))
	state.simpleName = ""
	return state
}

func (b *swiftBuilder) evalArgumentList(raw swiftparser.IArgumentListContext) ([]ssa.Value, []string) {
	al, ok := raw.(*swiftparser.ArgumentListContext)
	if !ok || al == nil {
		return nil, nil
	}
	out := make([]ssa.Value, 0, len(al.AllArgument()))
	labels := make([]string, 0, len(al.AllArgument()))
	for _, rawArg := range al.AllArgument() {
		arg, ok := rawArg.(*swiftparser.ArgumentContext)
		if !ok || arg == nil || arg.Expression() == nil {
			continue
		}
		label := ""
		if arg.ArgumentLabel() != nil {
			if alCtx, ok := arg.ArgumentLabel().(*swiftparser.ArgumentLabelContext); ok && alCtx != nil && alCtx.ParameterName() != nil {
				label = strings.Trim(strings.TrimSpace(alCtx.ParameterName().GetText()), "`")
				if label == "_" {
					label = ""
				}
			}
		}
		v := b.buildExpression(arg.Expression())
		if v == nil {
			v = b.EmitConstInstNil()
		}
		out = append(out, v)
		labels = append(labels, label)
	}
	return out, labels
}

func (b *swiftBuilder) firstArgumentValue(raw swiftparser.IArgumentListContext) ssa.Value {
	vals, _ := b.evalArgumentList(raw)
	if len(vals) == 0 {
		return nil
	}
	return vals[0]
}

func (b *swiftBuilder) evalTrailingClosures(raw swiftparser.ITrailingClosuresContext) ([]ssa.Value, []string) {
	tc, ok := raw.(*swiftparser.TrailingClosuresContext)
	if !ok || tc == nil {
		return nil, nil
	}
	closures := tc.AllClosureExpression()
	names := tc.AllParameterName()
	out := make([]ssa.Value, 0, len(closures))
	labels := make([]string, 0, len(closures))
	for i, rawClosure := range closures {
		c, ok := rawClosure.(*swiftparser.ClosureExpressionContext)
		if !ok || c == nil {
			continue
		}
		label := ""
		if i > 0 && i-1 < len(names) && names[i-1] != nil {
			label = strings.Trim(strings.TrimSpace(names[i-1].GetText()), "`")
			if label == "_" {
				label = ""
			}
		}
		out = append(out, b.buildClosureExpression(c))
		labels = append(labels, label)
	}
	return out, labels
}

// callArgsFor aligns call arguments with the indexed parameter list: labels
// select parameters, omitted parameters with defaults are evaluated, and
// unlabelled arguments fill remaining positions in order.
func (b *swiftBuilder) callArgsFor(fn *ssa.Function, args []ssa.Value, labels []string) []ssa.Value {
	if fn == nil || b.symbols == nil {
		return args
	}
	decl := b.symbols.functionDeclaration(fn)
	if decl == nil || len(decl.params) == 0 {
		return args
	}
	params := decl.params
	slots := make([]ssa.Value, len(params))
	usedParam := make([]bool, len(params))
	usedArg := make([]bool, len(args))
	for i, arg := range args {
		label := ""
		if i < len(labels) {
			label = labels[i]
		}
		idx := -1
		if label != "" {
			for pi, p := range params {
				if !usedParam[pi] && p.label == label {
					idx = pi
					break
				}
			}
			if idx < 0 {
				for pi, p := range params {
					if !usedParam[pi] && p.name == label {
						idx = pi
						break
					}
				}
			}
		} else {
			for pi, p := range params {
				if !usedParam[pi] && p.label == "" {
					idx = pi
					break
				}
			}
			if idx < 0 {
				for pi := range params {
					if !usedParam[pi] {
						idx = pi
						break
					}
				}
			}
		}
		if idx >= 0 {
			slots[idx] = arg
			usedParam[idx] = true
			usedArg[i] = true
		}
	}
	for pi, p := range params {
		if usedParam[pi] {
			continue
		}
		if p.hasDefault && strings.TrimSpace(p.defaultText) != "" {
			if def := b.buildProtectedSnippetExpression(p.defaultText); def != nil {
				slots[pi] = def
				usedParam[pi] = true
			}
		}
	}
	last := -1
	for i, v := range slots {
		if v != nil {
			last = i
		}
	}
	out := make([]ssa.Value, 0, len(params)+len(args))
	for i := 0; i <= last; i++ {
		if slots[i] != nil {
			out = append(out, slots[i])
		} else {
			out = append(out, b.EmitConstInstNil())
		}
	}
	for i, arg := range args {
		if !usedArg[i] {
			out = append(out, arg)
		}
	}
	return out
}

func (b *swiftBuilder) evalLiteral(raw swiftparser.ILiteralContext) ssa.Value {
	lit, ok := raw.(*swiftparser.LiteralContext)
	if !ok || lit == nil {
		return b.EmitConstInstNil()
	}
	switch {
	case lit.IntegerLiteral() != nil:
		text := strings.ReplaceAll(lit.IntegerLiteral().GetText(), "_", "")
		if n, err := strconv.ParseInt(text, 0, 64); err == nil {
			return b.EmitConstInst(n)
		}
		if u, err := strconv.ParseUint(text, 0, 64); err == nil {
			return b.EmitConstInst(u)
		}
		return b.EmitConstInst(text)
	case lit.FloatingLiteral() != nil:
		text := strings.ReplaceAll(lit.FloatingLiteral().GetText(), "_", "")
		if f, err := strconv.ParseFloat(text, 64); err == nil {
			return b.EmitConstInst(f)
		}
		return b.EmitConstInst(text)
	case lit.TRUE() != nil:
		return b.EmitConstInst(true)
	case lit.FALSE() != nil:
		return b.EmitConstInst(false)
	case lit.NIL() != nil:
		return b.EmitConstInstNil()
	case lit.StringLiteral() != nil:
		return b.buildStringLiteral(lit.StringLiteral().GetText())
	case lit.RawStringLiteral() != nil:
		return b.buildStringLiteral(lit.RawStringLiteral().GetText())
	case lit.ExtendedRegexLiteral() != nil:
		return b.EmitConstInst(lit.ExtendedRegexLiteral().GetText())
	}
	return b.EmitConstInstNil()
}

func (b *swiftBuilder) buildStringLiteral(token string) ssa.Value {
	info, exact := decodeSwiftStringLiteral(token)
	value := info.Value
	if !exact {
		value = token
	}
	if !info.Interpolated {
		return b.EmitConstInst(value)
	}
	return b.buildInterpolatedString(value)
}

func (b *swiftBuilder) buildInterpolatedString(value string) ssa.Value {
	var parts []ssa.Value
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			parts = append(parts, b.EmitConstInst(text.String()))
			text.Reset()
		}
	}
	appendConstString := func(v ssa.Value) bool {
		c, ok := ssa.ToConstInst(v)
		if !ok || c == nil || c.ConstType != ssa.ConstTypeNormal {
			return false
		}
		raw := c.GetRawValue()
		if raw == nil {
			text.WriteString("nil")
			return true
		}
		if str, ok := raw.(string); ok {
			text.WriteString(str)
		} else {
			text.WriteString(fmt.Sprintf("%v", raw))
		}
		return true
	}
	for i := 0; i < len(value); {
		idx := strings.Index(value[i:], `\(`)
		if idx < 0 {
			text.WriteString(value[i:])
			break
		}
		start := i + idx
		text.WriteString(value[i:start])
		depth := 1
		j := start + 2
		for j < len(value) && depth > 0 {
			switch value[j] {
			case '(':
				depth++
			case ')':
				depth--
			}
			j++
		}
		if depth != 0 {
			text.WriteString(value[start:])
			break
		}
		exprText := value[start+2 : j-1]
		exprVal := b.buildSnippetExpression(exprText)
		if exprVal == nil {
			text.WriteString(value[start:j])
		} else if !appendConstString(exprVal) {
			flush()
			if exprVal.GetType() == nil || exprVal.GetType().GetTypeKind() != ssa.StringTypeKind {
				exprVal = b.EmitTypeCast(exprVal, ssa.CreateStringType())
			}
			parts = append(parts, exprVal)
		}
		i = j
	}
	flush()
	if len(parts) == 0 {
		return b.EmitConstInst("")
	}
	for len(parts) > 1 {
		n := 0
		for i := 0; i < len(parts); i += 2 {
			v := parts[i]
			if i+1 < len(parts) {
				v = b.EmitBinOp(ssa.OpAdd, v, parts[i+1])
			}
			parts[n] = v
			n++
		}
		parts = parts[:n]
	}
	return parts[0]
}

func (b *swiftBuilder) buildSnippetExpression(src string) ssa.Value {
	return b.buildSnippetExpressionMode(src, true)
}

func (b *swiftBuilder) buildProtectedSnippetExpression(src string) ssa.Value {
	return b.buildSnippetExpressionMode(src, false)
}

func (b *swiftBuilder) buildSnippetExpressionMode(src string, protect bool) ssa.Value {
	if strings.TrimSpace(src) == "" {
		return nil
	}
	protected := src
	if protect {
		protected = protectSwiftStringLiterals(src)
	}
	decorate := func(source antlr.TokenSource) antlr.TokenSource {
		return &swiftSplitShiftTokenSource{TokenSource: source}
	}
	tree, err := antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		protected,
		swiftparser.NewSwiftLexer,
		swiftparser.NewSwiftParser,
		decorate,
		nil,
		nil,
		func(p *swiftparser.SwiftParser) swiftparser.IExpressionContext {
			return p.Expression()
		},
	)
	if err != nil || tree == nil {
		return nil
	}
	if p, ok := tree.GetParser().(*swiftparser.SwiftParser); ok && p != nil {
		defer p.ReleaseParseState()
	}
	oldSnippet := b.snippet
	b.snippet = true
	defer func() { b.snippet = oldSnippet }()
	return b.buildExpression(tree)
}

func (b *swiftBuilder) buildArrayLiteral(raw swiftparser.IArrayLiteralContext) ssa.Value {
	al, ok := raw.(*swiftparser.ArrayLiteralContext)
	if !ok || al == nil {
		return b.EmitCall(b.NewCall(b.EmitUndefined("__swift_array__"), nil))
	}
	var elements []ssa.Value
	if list := al.ArrayElementList(); list != nil {
		if elems, ok := list.(*swiftparser.ArrayElementListContext); ok && elems != nil {
			for _, rawExpr := range elems.AllExpression() {
				v := b.buildExpression(rawExpr)
				if v == nil {
					v = b.EmitConstInstNil()
				}
				elements = append(elements, v)
			}
		}
	}
	result := b.EmitCall(b.NewCall(b.EmitUndefined("__swift_array__"), elements))
	if result != nil && len(elements) > 0 {
		b.indexed.Bind(b.FunctionBuilder, result, elements, true)
	}
	return result
}

func (b *swiftBuilder) buildDictionaryLiteral(raw swiftparser.IDictionaryLiteralContext) ssa.Value {
	dl, ok := raw.(*swiftparser.DictionaryLiteralContext)
	if !ok || dl == nil {
		return b.EmitCall(b.NewCall(b.EmitUndefined("__swift_dictionary__"), nil))
	}
	var pairs [][2]ssa.Value
	var flat []ssa.Value
	for _, rawElem := range dl.AllDictionaryElement() {
		elem, ok := rawElem.(*swiftparser.DictionaryElementContext)
		if !ok || elem == nil || len(elem.AllExpression()) < 2 {
			continue
		}
		k := b.buildExpression(elem.Expression(0))
		v := b.buildExpression(elem.Expression(1))
		if k == nil {
			k = b.EmitConstInstNil()
		}
		if v == nil {
			v = b.EmitConstInstNil()
		}
		pairs = append(pairs, [2]ssa.Value{k, v})
		flat = append(flat, k, v)
	}
	result := b.EmitCall(b.NewCall(b.EmitUndefined("__swift_dictionary__"), flat))
	if result != nil {
		b.indexed.BindMap(b.FunctionBuilder, result, pairs, false)
		if b.dictSizes != nil {
			b.dictSizes[result.GetId()] = len(pairs)
		}
	}
	return result
}

func (b *swiftBuilder) buildTupleExpression(raw swiftparser.ITupleExpressionContext) ssa.Value {
	t, ok := raw.(*swiftparser.TupleExpressionContext)
	if !ok || t == nil {
		return b.EmitConstInstNil()
	}
	if t.Expression() != nil {
		return b.buildExpression(t.Expression())
	}
	var elements []ssa.Value
	if list := t.TupleExpressionElementList(); list != nil {
		if tl, ok := list.(*swiftparser.TupleExpressionElementListContext); ok && tl != nil {
			all := tl.AllTupleExpressionElement()
			if len(all) == 1 {
				if elem, ok := all[0].(*swiftparser.TupleExpressionElementContext); ok && elem != nil && elem.Expression() != nil && elem.COLON() == nil && elem.Identifier() == nil {
					return b.buildExpression(elem.Expression())
				}
			}
			for _, rawElem := range all {
				elem, ok := rawElem.(*swiftparser.TupleExpressionElementContext)
				if !ok || elem == nil || elem.Expression() == nil {
					continue
				}
				v := b.buildExpression(elem.Expression())
				if v == nil {
					v = b.EmitConstInstNil()
				}
				elements = append(elements, v)
			}
		}
	}
	result := b.EmitCall(b.NewCall(b.EmitUndefined("__swift_tuple__"), elements))
	if result != nil && len(elements) > 0 {
		b.indexed.Bind(b.FunctionBuilder, result, elements, true)
	}
	return result
}

type closureParamSpec struct {
	name string
	typ  ssa.Type
}

func maxDollarIndex(text string) int {
	max := -1
	for i := 0; i < len(text); i++ {
		if text[i] != '$' {
			continue
		}
		j := i + 1
		start := j
		for j < len(text) && text[j] >= '0' && text[j] <= '9' {
			j++
		}
		if j > start {
			if n, err := strconv.Atoi(text[start:j]); err == nil && n > max {
				max = n
			}
		}
		i = j - 1
	}
	return max
}

func (b *swiftBuilder) buildClosureExpression(raw swiftparser.IClosureExpressionContext) ssa.Value {
	ce, ok := raw.(*swiftparser.ClosureExpressionContext)
	if !ok || ce == nil {
		return b.EmitConstInstNil()
	}
	var params []closureParamSpec
	hasSignatureParams := false
	if sig := ce.ClosureSignature(); sig != nil {
		if cs, ok := sig.(*swiftparser.ClosureSignatureContext); ok && cs != nil && cs.ClosureParameterClause() != nil {
			hasSignatureParams = true
			clause, ok := cs.ClosureParameterClause().(*swiftparser.ClosureParameterClauseContext)
			if ok && clause != nil {
				if pcl := clause.ClosureParameterList(); pcl != nil {
					if list, ok := pcl.(*swiftparser.ClosureParameterListContext); ok && list != nil {
						for _, rawParam := range list.AllClosureParameter() {
							p, ok := rawParam.(*swiftparser.ClosureParameterContext)
							if !ok || p == nil {
								continue
							}
							label, internal := parameterNames(p.AllParameterName())
							_ = label
							if internal == "" {
								internal = fmt.Sprintf("param%d", len(params))
							}
							typ := ssa.CreateAnyType()
							if p.Type_() != nil {
								typ = b.resolveTypeText(p.Type_().GetText())
							}
							params = append(params, closureParamSpec{name: internal, typ: typ})
						}
					}
				} else {
					for i, rawParam := range clause.AllClosureShorthandParameter() {
						p, ok := rawParam.(*swiftparser.ClosureShorthandParameterContext)
						if !ok || p == nil {
							continue
						}
						name := ""
						if p.Identifier() != nil {
							name = p.Identifier().GetText()
						}
						if name == "" || name == "_" {
							name = fmt.Sprintf("param%d", i)
						}
						params = append(params, closureParamSpec{name: name, typ: ssa.CreateAnyType()})
					}
				}
			}
		}
	}
	if !hasSignatureParams {
		max := maxDollarIndex(ce.GetText())
		for i := 0; i <= max; i++ {
			params = append(params, closureParamSpec{name: fmt.Sprintf("$%d", i), typ: ssa.CreateAnyType()})
		}
	}
	fn := b.newClosureFunction()
	if fn == nil {
		return b.EmitConstInstNil()
	}
	paramTypes := make([]ssa.Type, 0, len(params))
	for _, p := range params {
		if p.typ == nil {
			paramTypes = append(paramTypes, ssa.CreateAnyType())
		} else {
			paramTypes = append(paramTypes, p.typ)
		}
	}
	fn.SetType(ssa.NewFunctionType("", paramTypes, ssa.CreateAnyType(), false))
	b.withClosure(fn, func() ssa.Value {
		for _, p := range params {
			param := b.NewParam(p.name)
			if param != nil && p.typ != nil {
				param.SetType(p.typ)
			}
			b.localNames[p.name] = true
		}
		var last ssa.Value
		for _, rawItem := range ce.AllBlockItem() {
			item, ok := rawItem.(*swiftparser.BlockItemContext)
			if !ok || item == nil {
				continue
			}
			if st := item.Statement(); st != nil {
				if es, ok := st.(*swiftparser.StatementContext); ok && es != nil && es.ExpressionStatement() != nil {
					if exprStmt, ok := es.ExpressionStatement().(*swiftparser.ExpressionStatementContext); ok && exprStmt != nil && exprStmt.Expression() != nil {
						last = b.buildExpression(exprStmt.Expression())
						continue
					}
				}
				b.buildStatement(st)
			} else if d := item.Declaration(); d != nil {
				b.buildDeclarationWithOwner(d, nil)
			}
		}
		return last
	})
	return fn
}

func (b *swiftBuilder) newClosureFunction() *ssa.Function {
	if b == nil || b.FunctionBuilder == nil {
		return nil
	}
	previous := b.FunctionBuilder
	prevSupport := previous.SupportClosure
	previous.SupportClosure = true
	fn := previous.NewFunc("")
	previous.SupportClosure = prevSupport
	return fn
}

func (b *swiftBuilder) instantiateType(td *declaration, args []ssa.Value, labels []string) ssa.Value {
	if td == nil {
		return b.EmitUndefined("type")
	}
	if td.bp == nil {
		return b.EmitUndefined(td.name)
	}
	obj := b.EmitEmptyContainer()
	if obj == nil {
		return b.EmitUndefined(td.name)
	}
	obj.SetType(td.bp)
	// Initialize stored fields from their declaration defaults.
	for _, f := range td.fields {
		if f == nil || f.computed {
			continue
		}
		key := b.EmitConstInst(f.name)
		if key == nil {
			continue
		}
		val := f.value
		if val == nil {
			val = b.EmitUndefined(f.name)
		}
		b.AssignVariable(b.CreateMemberCallVariable(obj, key), val)
	}
	// Explicit initializers run with the receiver prepended.
	if len(td.inits) > 0 {
		chosen := b.pickInitializer(td, args, labels)
		if chosen != nil && chosen.fn != nil {
			callArgs := append([]ssa.Value{obj}, b.callArgsFor(chosen.fn, args, labels)...)
			b.EmitCall(b.NewCall(chosen.fn, callArgs))
		}
		return obj
	}
	// Synthesized memberwise initializer for structs (or explicit field
	// binding for classes with no init declaration).
	if len(args) > 0 {
		stored := make([]*swiftField, 0, len(td.fields))
		for _, f := range td.fields {
			if f != nil && !f.computed && !f.static {
				stored = append(stored, f)
			}
		}
		for i, v := range args {
			if v == nil {
				continue
			}
			fieldName := ""
			if i < len(labels) && labels[i] != "" {
				fieldName = labels[i]
				found := false
				for _, f := range stored {
					if f != nil && f.name == fieldName {
						found = true
						break
					}
				}
				if !found {
					fieldName = ""
				}
			}
			if fieldName == "" && i < len(stored) && stored[i] != nil {
				fieldName = stored[i].name
			}
			if fieldName == "" {
				continue
			}
			b.AssignVariable(b.CreateMemberCallVariable(obj, b.EmitConstInst(fieldName)), v)
		}
	}
	return obj
}

// ensure utility import referenced on platforms where some helpers are only
// conditionally compiled.
var _ = utils.IsNil

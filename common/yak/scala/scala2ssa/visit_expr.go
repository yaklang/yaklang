package scala2ssa

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	scalaparser "github.com/yaklang/yaklang/common/yak/scala/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func scalaBinaryOpcode(op string) ssa.BinaryOpcode {
	switch op {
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
		return ssa.OpAnd
	case "||":
		return ssa.OpOr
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
	}
	return ssa.OpAdd
}

func (b *singleFileBuilder) visitPostfixExpr(raw scalaparser.IPostfixExprContext) ssa.Value {
	postfix, ok := raw.(*scalaparser.PostfixExprContext)
	if !ok || postfix == nil || postfix.InfixExpr() == nil {
		return b.EmitConstInstNil()
	}
	return b.visitInfixExpr(postfix.InfixExpr())
}

func (b *singleFileBuilder) visitInfixExpr(raw scalaparser.IInfixExprContext) ssa.Value {
	infix, ok := raw.(*scalaparser.InfixExprContext)
	if !ok || infix == nil {
		return b.EmitConstInstNil()
	}
	if infix.MatchClause() != nil {
		var subject ssa.Value
		if len(infix.AllInfixExpr()) > 0 {
			subject = b.visitInfixExpr(infix.InfixExpr(0))
		} else {
			subject = b.visitPrefixExpr(infix.PrefixExpr())
		}
		return b.visitMatchClause(subject, infix.MatchClause())
	}
	if len(infix.AllInfixExpr()) == 0 {
		return b.visitPrefixExpr(infix.PrefixExpr())
	}
	// The grammar puts every infix identifier at the same precedence.
	// Reassociate its left spine, keeping parentheses, match, and colon
	// arguments intact. Delay evaluation so && and || still short-circuit.
	if infix.InfixExpr(1) == nil || infix.Id() == nil {
		return b.visitInfixExpr(infix.InfixExpr(0))
	}
	var chain []scalaparser.IInfixExprContext
	for raw != nil && raw.Id() != nil && raw.InfixExpr(1) != nil {
		chain = append(chain, raw)
		raw = raw.InfixExpr(0)
	}
	type term struct {
		node scalaparser.IInfixExprContext
		eval func() ssa.Value
	}
	operand := func(expr scalaparser.IInfixExprContext) term {
		return term{node: expr, eval: func() ssa.Value { return b.visitInfixExpr(expr) }}
	}
	operands := []term{operand(raw)}
	var operators []string
	reduce := func() {
		n := len(operators) - 1
		if operators[n] == "::" {
			for n > 0 && operators[n-1] == "::" {
				n--
			}
			terms := append([]term(nil), operands[n:]...)
			operators = operators[:n]
			operands = operands[:n+1]
			operands[n] = term{eval: func() ssa.Value {
				// Operands are evaluated left to right before invoking methods
				// on their right-hand receivers.
				heads := make(ssa.Values, len(terms)-1)
				for i := range heads {
					heads[i] = terms[i].eval()
				}
				return b.prependList(heads, terms[len(heads)].eval())
			}}
			return
		}
		op, l, r := operators[n], operands[n], operands[n+1]
		operators = operators[:n]
		operands = operands[:n+1]
		operands[n] = term{eval: func() ssa.Value {
			if op == "&&" || op == "||" {
				return b.BuildShortCircuit(l.eval, r.eval, op == "&&")
			}
			if l.node != nil && scalaPrecedence(op) == 0 {
				if base, key := b.indexedTarget(l.node); base != nil && key != nil {
					current := b.indexed.ReadSlice(b.FunctionBuilder, base, key)
					result := b.EmitBinOp(scalaBinaryOpcode(strings.TrimSuffix(op, "=")), current, r.eval())
					b.indexed.Write(b.FunctionBuilder, base, key, result)
					return result
				}
			}
			left, right := l.eval(), r.eval()
			if op == "->" {
				return b.tupleValues(ssa.Values{left, right})
			}
			return b.EmitBinOp(scalaBinaryOpcode(op), left, right)
		}}
	}
	for i := len(chain) - 1; i >= 0; i-- {
		op := chain[i].Id().GetText()
		for len(operators) > 0 {
			prev := operators[len(operators)-1]
			prior, next := scalaPrecedence(prev), scalaPrecedence(op)
			if prior < next || prior == next && strings.HasSuffix(op, ":") {
				break
			}
			reduce()
		}
		operators = append(operators, op)
		operands = append(operands, operand(chain[i].InfixExpr(1)))
	}
	for len(operators) > 0 {
		reduce()
	}
	return operands[0].eval()
}

// Scala assigns precedence by the leading character except for assignments.
func scalaPrecedence(op string) int {
	switch op {
	case "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "<<=", ">>=", ">>>=":
		return 0
	case "":
		return 1
	}
	switch op[0] {
	case '|':
		return 2
	case '^':
		return 3
	case '&':
		return 4
	case '=', '!':
		return 5
	case '<', '>':
		return 6
	case ':':
		return 7
	case '+', '-':
		return 8
	case '*', '/', '%':
		return 9
	}
	r, _ := utf8.DecodeRuneInString(op)
	if unicode.IsLetter(r) || r == '_' || r == '$' || r == '`' {
		return 1
	}
	return 10
}

func (b *singleFileBuilder) visitPrefixExpr(raw scalaparser.IPrefixExprContext) ssa.Value {
	prefix, ok := raw.(*scalaparser.PrefixExprContext)
	if !ok || prefix == nil || prefix.SimpleExpr() == nil {
		return b.EmitConstInstNil()
	}
	value := b.visitSimpleExpr(prefix.SimpleExpr())
	if prefix.PrefixOperator() == nil {
		return value
	}
	switch prefix.PrefixOperator().GetText() {
	case "-":
		return b.EmitUnOp(ssa.OpNeg, value)
	case "+":
		return b.EmitUnOp(ssa.OpPlus, value)
	case "!":
		return b.EmitUnOp(ssa.OpNot, value)
	case "~":
		return b.EmitUnOp(ssa.OpBitwiseNot, value)
	}
	return value
}

func (b *singleFileBuilder) visitSimpleExpr(raw scalaparser.ISimpleExprContext) ssa.Value {
	simple, ok := raw.(*scalaparser.SimpleExprContext)
	if !ok || simple == nil || simple.SimpleExprPrimary() == nil {
		return b.EmitConstInstNil()
	}
	defer b.SetRange(simple)()
	return b.visitSimpleExprParts(simple.SimpleExprPrimary(), simple.AllSimpleExprSuffix())
}

func (b *singleFileBuilder) visitSimpleExprParts(primary scalaparser.ISimpleExprPrimaryContext, suffixes []scalaparser.ISimpleExprSuffixContext) ssa.Value {
	var value ssa.Value
	name, n := b.templatePath(primary, suffixes)
	rest := suffixes[n:]
	if v, k := b.caseClassApplication(name, rest); v != nil {
		value, suffixes = v, rest[k:]
	} else if m := b.methodTarget(name, rest); m.fn != nil {
		value, suffixes = b.lowerMethodCall(m, nil, rest)
	} else {
		value = b.visitSimpleExprPrimary(primary, len(suffixes) != 0)
	}
	for i := 0; i < len(suffixes); i++ {
		suffix, ok := suffixes[i].(*scalaparser.SimpleExprSuffixContext)
		if !ok || suffix == nil {
			continue
		}
		switch {
		case suffix.DOT() != nil && suffix.Id() != nil:
			name := suffix.Id().GetText()
			if name == "asInstanceOf" && i+1 < len(suffixes) {
				if next, ok := suffixes[i+1].(*scalaparser.SimpleExprSuffixContext); ok && next != nil && next.TypeArgs() != nil {
					typeName := next.TypeArgs().GetText()
					// TODO(ssa-scala): asInstanceOf has no runtime check; user-defined/generic types collapse to any.
					value = b.EmitTypeCast(value, scalaTypeFromText(typeName))
					i++
					continue
				}
			}
			if m, ok := b.instanceMethod(value, name, suffixes[i+1:]); ok {
				var tail []scalaparser.ISimpleExprSuffixContext
				value, tail = b.lowerMethodCall(m, value, suffixes[i+1:])
				i = len(suffixes) - len(tail) - 1
				continue
			}
			if value != nil && value.GetName() == "this" {
				if field := b.ReadValue(name); field != nil {
					value = field
					continue
				}
			}
			value = b.selectMember(value, name)
		case suffix.MatchClause() != nil:
			value = b.visitMatchClause(value, suffix.MatchClause())
		case suffix.TypeArgs() != nil || suffix.NamedTypeArgs() != nil:
			// type arguments only affect asInstanceOf, handled above
		case suffix.ArgumentExprs() != nil:
			args := b.visitArgumentExprs(suffix.ArgumentExprs())
			if len(args) == 1 && b.indexedValue(value) {
				value = b.indexed.ReadSlice(b.FunctionBuilder, value, args[0])
			} else {
				value = b.applyCall(value, args)
			}
		}
	}
	if call := b.extensionCall(value, nil, true); call != nil {
		return call
	}
	return value
}

// An application v(i) is a read for an indexed collection and a call for
// a function. Track the factory result itself so aliases keep that distinction.
func (b *singleFileBuilder) applyCall(callee ssa.Value, args []ssa.Value) ssa.Value {
	if call := b.extensionCall(callee, args, false); call != nil {
		return call
	}
	call := b.EmitCall(b.NewCall(callee, args))
	if call == nil {
		return nil
	}
	if result := b.yieldDefault(callee, args); result != nil {
		return result
	}
	if m, name, mutable := b.indexed.MapMethod(callee); m != nil {
		if value := b.mapCall(call, m, name, mutable, args); value != nil {
			return value
		}
		return call
	}
	if element := b.indexed.Accessor(b.FunctionBuilder, callee, args, "apply", "update"); element != nil {
		return element
	}
	if callee == nil || callee.GetOpcode() != ssa.SSAOpcodeUndefined {
		return call
	}
	companion := callee
	if callee.IsMember() {
		if pair, ok := ssa.GetLatestObjectKeyPair(callee); ok && ssa.GetKeyString(pair.Key) == "apply" {
			companion = pair.Object
		}
	}
	if name := sequenceCompanion(companion); name != "" {
		b.bindSequence(call, name, args)
		return call
	}
	if callee.IsMember() || callee.GetName() == "Map" || b.selectors != nil {
		b.bindMap(call, callee, args)
	}
	return call
}

func (b *singleFileBuilder) visitSimpleExprPrimary(raw scalaparser.ISimpleExprPrimaryContext, hasSuffix bool) ssa.Value {
	simple, ok := raw.(*scalaparser.SimpleExprPrimaryContext)
	if !ok || simple == nil {
		return b.EmitConstInstNil()
	}
	switch {
	case simple.NEW() != nil && len(simple.AllConstrApp()) > 0:
		return b.newInstance(simple.ConstrApp(0))
	case simple.SimpleRef() != nil:
		return b.visitSimpleRef(simple.SimpleRef())
	case simple.Literal() != nil:
		return b.visitLiteral(simple.Literal())
	case simple.ExprsInParens() != nil:
		if values, ok := simple.ExprsInParens().(*scalaparser.ExprsInParensContext); ok && values != nil && len(values.AllExprInParens()) > 0 {
			if items := values.AllExprInParens(); len(items) > 1 {
				return b.tuple(items)
			}
			return b.visitExprInParens(values.ExprInParens(0))
		}
	case simple.BlockExpr() != nil:
		if block, ok := simple.BlockExpr().(*scalaparser.BlockExprContext); ok && block != nil && block.Block() != nil {
			// A suffix consumes the block result even inside a statement-level if.
			if hasSuffix && b.suppressValueBlock {
				b.suppressValueBlock = false
				defer func() { b.suppressValueBlock = true }()
			}
			return b.blockValue(block.Block())
		}
	}
	return b.EmitConstInstNil()
}

func (b *singleFileBuilder) visitSimpleRef(raw scalaparser.ISimpleRefContext) ssa.Value {
	ref, ok := raw.(*scalaparser.SimpleRefContext)
	if !ok || ref == nil {
		return b.EmitConstInstNil()
	}
	if ref.THIS() != nil {
		return b.ReadValue("this")
	}
	if ref.SUPER() != nil {
		return b.EmitUndefined("super")
	}
	ids := ref.AllId()
	if len(ids) == 0 {
		return b.EmitConstInstNil()
	}
	value := b.ReadValue(ids[0].GetText())
	for i := 1; i < len(ids); i++ {
		value = b.selectMember(value, ids[i].GetText())
	}
	return value
}

func (b *singleFileBuilder) visitArgumentExprs(raw scalaparser.IArgumentExprsContext) []ssa.Value {
	args, ok := raw.(*scalaparser.ArgumentExprsContext)
	if !ok || args == nil {
		return nil
	}
	if args.BlockExpr() != nil {
		return []ssa.Value{b.visitBlockExprValue(args.BlockExpr())}
	}
	if args.ParArgumentExprs() == nil {
		return nil
	}
	par, ok := args.ParArgumentExprs().(*scalaparser.ParArgumentExprsContext)
	if !ok || par == nil {
		return nil
	}
	if par.ExprsInParens() == nil {
		return nil
	}
	expressions, ok := par.ExprsInParens().(*scalaparser.ExprsInParensContext)
	if !ok || expressions == nil {
		return nil
	}
	result := make([]ssa.Value, 0, len(expressions.AllExprInParens()))
	for _, rawExpression := range expressions.AllExprInParens() {
		result = append(result, b.visitExprInParens(rawExpression))
	}
	return result
}

func (b *singleFileBuilder) visitExprInParens(raw scalaparser.IExprInParensContext) ssa.Value {
	expr, ok := raw.(*scalaparser.ExprInParensContext)
	if !ok || expr == nil {
		return b.EmitConstInstNil()
	}
	if expr.Expr() != nil {
		return b.VisitExpr(expr.Expr())
	}
	if expr.PostfixExpr() != nil {
		value := b.visitPostfixExpr(expr.PostfixExpr())
		if expr.COLON() != nil && expr.Type_() != nil {
			value = b.EmitTypeCast(value, scalaTypeFromText(expr.Type_().GetText()))
		}
		return value
	}
	return b.EmitConstInstNil()
}

func (b *singleFileBuilder) visitLiteral(raw scalaparser.ILiteralContext) ssa.Value {
	literal, ok := raw.(*scalaparser.LiteralContext)
	if !ok || literal == nil {
		return b.EmitConstInstNil()
	}
	if literal.NullLiteral() != nil {
		return b.EmitConstInstNil()
	}
	if node := literal.InterpolatedStringLiteral(); node != nil {
		defer b.SetRange(literal)()
		return b.interpolate(node.GetSymbol())
	}
	if value := b.scalaSimpleLiteralValue(literal.SimpleLiteral()); value != nil {
		return value
	}
	return b.EmitConstInstNil()
}

// Remove the delimiters exactly once. Scala permits extra quotes before
// the final triple delimiter, and these quotes are part of the value.
func scalaStringBody(text string) string {
	width := 1
	if strings.HasPrefix(text, "\"\"\"") {
		width = 3
	}
	if len(text) < 2*width {
		return text
	}
	return text[width : len(text)-width]
}

func scalaTypeFromText(text string) ssa.Type {
	text = strings.TrimSpace(text)
	for strings.HasPrefix(text, "[") || strings.HasPrefix(text, "(") {
		text = strings.TrimSpace(text[1:])
	}
	for strings.HasSuffix(text, "]") || strings.HasSuffix(text, ")") {
		text = strings.TrimSpace(text[:len(text)-1])
	}
	if index := strings.IndexAny(text, "<[("); index >= 0 {
		text = text[:index]
	}
	switch text {
	case "Double", "Float":
		return ssa.CreateFloatType()
	case "Int", "Long", "Short", "Byte":
		return ssa.CreateNumberType()
	case "String", "Char":
		return ssa.CreateStringType()
	case "Boolean":
		return ssa.CreateBooleanType()
	default:
		return ssa.CreateAnyType()
	}
}

func (b *singleFileBuilder) visitBlockExprValue(raw scalaparser.IBlockExprContext) ssa.Value {
	expr, ok := raw.(*scalaparser.BlockExprContext)
	if !ok || expr == nil {
		return nil
	}
	if expr.Block() != nil {
		return b.blockValue(expr.Block())
	}
	return b.EmitConstInstNil()
}

// A nested lexical block introduces bindings but still yields the value
// of its last expression. A function body already has its own SSA scope.
func (b *singleFileBuilder) blockValue(block scalaparser.IBlockContext) ssa.Value {
	if b.blockDepth == 0 {
		return b.visitBlockResult(block)
	}
	for _, stmt := range block.AllBlockStat() {
		if stmt.Def_() != nil {
			var result ssa.Value
			b.BuildSyntaxBlock(func() { result = b.visitBlockResult(block) })
			return result
		}
	}
	return b.visitBlockResult(block)
}

func (b *singleFileBuilder) lambda(params scalaparser.IFunParamsContext, body func() ssa.Value) ssa.Value {
	var names []string
	if bindings := params.Bindings(); bindings != nil {
		for _, binding := range bindings.AllBinding() {
			if binding.Id() != nil {
				names = append(names, binding.Id().GetText())
			} else {
				names = append(names, "_")
			}
		}
	} else if params.Id() != nil {
		names = append(names, params.Id().GetText())
	} else if params.USCORE() != nil {
		names = append(names, "_")
	}
	defer b.SetRange(params)()
	return b.lambdaWithNames(names, body)
}
func (b *singleFileBuilder) lambdaWithNames(names []string, body func() ssa.Value) ssa.Value {
	defer b.enterFunction()()
	previousSuppress := b.suppressValueBlock
	b.suppressValueBlock = false
	defer func() { b.suppressValueBlock = previousSuppress }()
	previous := b.FunctionBuilder
	previousSupport := previous.SupportClosure
	previous.SupportClosure = true
	fn := previous.NewFunc("")
	b.FunctionBuilder = previous.PushFunction(fn)
	b.SupportClosure = true
	b.SetForceCapture(true)
	for _, name := range names {
		b.NewParam(name)
	}
	if value := body(); value != nil {
		b.EmitReturn([]ssa.Value{value})
	}
	b.Finish()
	b.SetForceCapture(false)
	b.FunctionBuilder = b.PopFunction()
	b.FunctionBuilder = previous
	previous.SupportClosure = previousSupport
	return fn
}

func (b *singleFileBuilder) visitMatchClause(subject ssa.Value, raw scalaparser.IMatchClauseContext) ssa.Value {
	// TODO(ssa-scala): user-defined extractors and match exhaustiveness are not modeled.
	clause, ok := raw.(*scalaparser.MatchClauseContext)
	if !ok || clause == nil || clause.CaseClauses() == nil {
		return b.EmitConstInstNil()
	}
	clauses, ok := clause.CaseClauses().(*scalaparser.CaseClausesContext)
	if !ok || clauses == nil {
		return b.EmitConstInstNil()
	}
	if subject == nil {
		subject = b.EmitConstInstNil()
	}
	cases := make([]ssa.MatchCase, 0, len(clauses.AllCaseClause()))
	for _, rawCase := range clauses.AllCaseClause() {
		caseClause, ok := rawCase.(*scalaparser.CaseClauseContext)
		if !ok || caseClause == nil {
			continue
		}
		var guard func() ssa.Value
		if g, ok := caseClause.Guard_().(*scalaparser.Guard_Context); ok && g != nil && g.PostfixExpr() != nil {
			guard = func() ssa.Value { return b.visitPostfixExpr(g.PostfixExpr()) }
		}
		cases = append(cases, b.NewBindingCase(func() (ssa.Value, []ssa.PatternBinding) {
			return b.scalaPatternCondition(subject, caseClause.Pattern())
		}, guard, func() ssa.Value {
			body := caseClause.Block()
			if body == nil {
				return b.EmitConstInstNil()
			}
			return b.visitBlockResult(body)
		}))
	}
	return b.BuildMatchValue(cases, nil)
}

func (b *singleFileBuilder) emitScalaIsType(value ssa.Value, typeName string) ssa.Value {
	if want := primitiveName(typeName); want != "" {
		if actual := primitiveName(b.shape(value).name); actual != "" {
			return b.EmitConstInst(actual == want)
		}
	}
	// Retain a dynamic test when erasure or the incoming value is unknown.
	if value == nil {
		value = b.EmitUndefined("value")
	}
	callee := b.ReadValue("is")
	if callee == nil {
		callee = b.EmitUndefined("is")
	}
	result := b.EmitCall(b.NewCall(callee, []ssa.Value{value, b.EmitConstInst(typeName)}))
	if result != nil {
		result.SetType(ssa.CreateBooleanType())
	}
	return result
}

func (b *singleFileBuilder) scalaSimpleLiteralValue(raw scalaparser.ISimpleLiteralContext) ssa.Value {
	simple, ok := raw.(*scalaparser.SimpleLiteralContext)
	if !ok || simple == nil {
		return nil
	}
	negative := simple.Negation() != nil
	switch {
	case simple.IntegerLiteral() != nil:
		text := strings.ReplaceAll(simple.IntegerLiteral().GetText(), "_", "")
		kind := "Int"
		if strings.HasSuffix(text, "L") || strings.HasSuffix(text, "l") {
			kind = "Long"
			text = text[:len(text)-1]
		}
		if value, err := strconv.ParseInt(text, 0, 64); err == nil {
			if negative {
				value = -value
			}
			v := b.EmitConstInst(value)
			b.recordShape(v, kind, false)
			return v
		}
	case simple.FloatingPointLiteral() != nil:
		text := strings.ReplaceAll(simple.FloatingPointLiteral().GetText(), "_", "")
		if value, err := strconv.ParseFloat(text, 64); err == nil {
			if negative {
				value = -value
			}
			return b.EmitConstInst(value)
		}
	case simple.BooleanLiteral() != nil:
		return b.EmitConstInst(simple.BooleanLiteral().GetText() == "true")
	case simple.CharacterLiteral() != nil:
		return b.EmitConstInst(strings.Trim(simple.CharacterLiteral().GetText(), "'"))
	case simple.StringLiteral() != nil:
		return b.EmitConstInst(scalaStringBody(simple.StringLiteral().GetText()))
	}
	return nil
}

func (b *singleFileBuilder) bindMap(result, callee ssa.Value, args []ssa.Value) {
	mutable := false
	if callee.IsMember() {
		pair, ok := ssa.GetLatestObjectKeyPair(callee)
		if !ok {
			return
		}
		key, ok := ssa.ToConstInst(pair.Key)
		if !ok || !key.IsString() {
			return
		}
		switch key.VarString() {
		case "HashMap", "LinkedHashMap", "Map":
		default:
			return
		}
		mutable = ssa.UnresolvedPath(pair.Object, "scala", "collection", "mutable")
		if !mutable && !ssa.UnresolvedPath(pair.Object, "scala", "collection", "immutable") {
			return
		}
	} else {
		path := b.lookupName(callee.GetName(), func(s string) bool { _, ok := scalaMapKind(s); return ok })
		var ok bool
		mutable, ok = scalaMapKind(path)
		if !ok || !ssa.UnresolvedPath(callee, callee.GetName()) {
			return
		}
	}
	pairs := make([][2]ssa.Value, len(args))
	for i, arg := range args {
		if arg == nil || arg.GetType() == nil || arg.GetType().GetTypeKind() != ssa.TupleTypeKind {
			return
		}
		key, ok := ssa.GetLatestMemberByKeyString(arg, "_1")
		if !ok {
			return
		}
		value, ok := ssa.GetLatestMemberByKeyString(arg, "_2")
		if !ok {
			return
		}
		if _, extra := ssa.GetLatestMemberByKeyString(arg, "_3"); extra {
			return
		}
		// A Scala pair is immutable. After the factory call the tuple
		// already has a user, so general member folding no longer applies.
		if k, ok := ssa.ToConstInst(key); ok && k.ConstType == ssa.ConstTypeNormal && !k.IsExtern() {
			key = b.EmitConstInst(k.GetRawValue())
		}
		pairs[i] = [2]ssa.Value{key, value}
	}
	b.indexed.BindMap(b.FunctionBuilder, result, pairs, mutable)
}

func scalaMapKind(s string) (mutable, known bool) {
	switch s {
	case "scala.collection.mutable.Map", "scala.collection.mutable.HashMap", "scala.collection.mutable.LinkedHashMap":
		return true, true
	case "Map", "scala.collection.immutable.Map", "scala.collection.immutable.HashMap":
		return false, true
	}
	return false, false
}

func (b *singleFileBuilder) mapCall(call ssa.Value, m *ssa.KnownMap, name string, mutable bool, args []ssa.Value) ssa.Value {
	switch {
	case name == "apply" && len(args) == 1:
		v, _ := m.Read(b.FunctionBuilder, args[0], nil)
		return v
	case name == "getOrElse" && len(args) == 2:
		v, _ := m.Read(b.FunctionBuilder, args[0], args[1])
		return v
	case name == "clear" && mutable && len(args) == 0:
		m.Clear(b.FunctionBuilder)
	case name == "update" && mutable && len(args) == 2:
		if _, ok := m.Put(b.FunctionBuilder, args[0], args[1]); !ok {
			m.Invalidate()
		}
	case name == "get" && len(args) == 1, mutable && name == "put" && len(args) == 2, mutable && name == "remove" && len(args) == 1:
		// These methods return an Option. put/remove return the old entry.
		v, known := m.Lookup(b.FunctionBuilder, args[0])
		if name == "put" {
			if _, ok := m.Put(b.FunctionBuilder, args[0], args[1]); !ok {
				m.Invalidate()
			}
		} else if name == "remove" {
			if _, ok := m.Remove(b.FunctionBuilder, args[0]); !ok {
				m.Invalidate()
			}
		}
		if known || v != nil {
			y := yieldValue{element: v, count: uncertain}
			if known {
				y.count = countOf(v != nil)
			}
			if b.yields == nil {
				b.yields = make(map[int64]yieldValue)
			}
			b.yields[call.GetId()] = y
		}
	}
	return nil
}

// A sequence returned by another function has an indexable type,
// even if this expression was not its original factory invocation.
func (b *singleFileBuilder) indexedValue(v ssa.Value) bool {
	return b.indexed.Contains(v) || b.sequenceValue(v)
}

func (b *singleFileBuilder) sequenceValue(v ssa.Value) bool {
	return v != nil && (v.GetType() != nil && v.GetType().GetTypeKind() == ssa.SliceTypeKind || sequenceType(b.parameterTypes[v.GetId()]))
}

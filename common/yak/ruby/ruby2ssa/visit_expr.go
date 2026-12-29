package ruby2ssa

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/yaklang/antlr/v4"
	rubyparser "github.com/yaklang/yaklang/common/yak/ruby/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func tokenText(t antlr.Token) string {
	if t == nil {
		return ""
	}
	return t.GetText()
}

func (v *rubyVisitor) evalInner(ctx rubyparser.IExpressionContext) ssa.Value {
	switch n := ctx.(type) {
	case *rubyparser.IntegerContext:
		return v.integerValue(n.GetText())
	case *rubyparser.FloatContext:
		return v.floatValue(n.GetText())
	case *rubyparser.String_exprContext:
		return v.EmitConstInst(v.stringValue(n.String_()))
	case *rubyparser.Simple_symbolContext:
		sym := strings.TrimPrefix(strings.TrimSpace(n.GetText()), ":")
		if len(sym) >= 2 && (sym[0] == '\'' || sym[0] == '"') && sym[len(sym)-1] == sym[0] {
			sym = sym[1 : len(sym)-1]
		}
		return v.EmitConstInst(sym)
	case *rubyparser.Char_literalContext:
		raw := strings.TrimSpace(n.GetText())
		raw = strings.TrimPrefix(raw, "?")
		if raw == "\n" {
			raw = "\n"
		} else if raw == "\t" {
			raw = "\t"
		} else if raw == "\r" {
			raw = "\r"
		}
		return v.EmitConstInst(raw)
	case *rubyparser.RegexContext:
		return v.EmitConstInst(n.GetText())
	case *rubyparser.IdentifierContext:
		return v.readIdentifier(n.GetText())
	case *rubyparser.ConstantContext:
		if n.Argument_list() != nil || n.Call_block() != nil {
			args := v.evalArgumentListArg(n.Argument_list())
			if n.Call_block() != nil {
				defer v.evalBlockOnce(n.Call_block())
			}
			name := ""
			if n.CONST() != nil {
				name = n.CONST().GetText()
			}
			return v.unqualifiedCall(name, args, nil)
		}
		if path := rubyConstantPath(n); path != "" {
			return v.readConstant(path)
		}
		return v.readConstant(n.GetText())
	case *rubyparser.Instance_variableContext:
		return v.readIVar(n.GetText())
	case *rubyparser.Global_variableContext, *rubyparser.Class_variableContext:
		return v.readIdentifier(n.GetText())
	case *rubyparser.TrueContext:
		return v.EmitConstInst(true)
	case *rubyparser.FalseContext:
		return v.EmitConstInst(false)
	case *rubyparser.NilContext:
		return v.EmitConstInstNil()
	case *rubyparser.Paren_expressionContext:
		return v.eval(n.Expression())
	case *rubyparser.Paren_multi_expressionContext:
		var last ssa.Value = v.EmitConstInstNil()
		for _, expr := range n.AllExpression() {
			last = v.eval(expr)
		}
		return last
	case *rubyparser.Paren_multiple_assignmentContext:
		return v.evalMultipleAssignment(n.Multiple_assignment())
	case *rubyparser.Tuple_expressionContext:
		container := v.EmitEmptyContainer()
		for i, expr := range n.AllExpression() {
			v.AssignVariable(v.CreateMemberCallVariable(container, v.EmitConstInst(int64(i))), v.nilValue(v.eval(expr)))
		}
		return container
	case *rubyparser.Array_exprContext:
		return v.evalArray(n)
	case *rubyparser.Hash_exprContext:
		return v.evalHash(n)
	case *rubyparser.BinaryContext:
		return v.evalBinary(n)
	case *rubyparser.UnaryContext:
		return v.evalUnary(n)
	case *rubyparser.AssignmentContext:
		return v.evalAssignment(n)
	case *rubyparser.Operator_assignmentContext:
		return v.evalOperatorAssignment(n)
	case *rubyparser.Element_referenceContext:
		return v.evalElementReference(n)
	case *rubyparser.CallContext:
		return v.evalCall(n)
	case *rubyparser.Call_receiverContext:
		return v.evalCallReceiver(n)
	case *rubyparser.Command_callContext:
		return v.evalCommandCall(n)
	case *rubyparser.Command_call_receiverContext:
		return v.evalCommandCallReceiver(n)
	case *rubyparser.Scoped_constantContext:
		var obj ssa.Value
		if n.GetObject() != nil {
			obj = v.eval(n.GetObject())
		}
		name := ""
		if n.Scoped_name() != nil {
			name = strings.TrimSpace(n.Scoped_name().GetText())
		}
		if n.Argument_list() != nil || n.Call_block() != nil {
			args := v.evalArgumentListArg(n.Argument_list())
			if n.Call_block() != nil {
				defer v.evalBlockOnce(n.Call_block())
			}
			return v.send(v.nilValue(obj), name, args)
		}
		if path := rubyConstantPath(n); path != "" {
			return v.readConstant(path)
		}
		if name != "" {
			return v.readConstant(name)
		}
		return v.EmitUndefined(n.GetText())
	case *rubyparser.TernaryContext:
		return v.evalTernary(n)
	case *rubyparser.LambdaContext:
		return v.evalLambda(n)
	case *rubyparser.RangeContext:
		return v.evalRange(n.GetLeft(), n.GetRight())
	case *rubyparser.Endless_rangeContext:
		return v.evalRange(n.GetLeft(), nil)
	case *rubyparser.Beginless_rangeContext:
		return v.evalRange(nil, n.GetRight())
	case *rubyparser.ModifierContext:
		return v.evalModifier(n)
	case *rubyparser.BeginContext:
		return v.evalBegin(n)
	case *rubyparser.IfContext:
		return v.evalIf(n)
	case *rubyparser.UnlessContext:
		return v.evalUnless(n)
	case *rubyparser.WhileContext:
		v.visitWhile(n)
		return v.EmitConstInstNil()
	case *rubyparser.UntilContext:
		v.visitUntil(n)
		return v.EmitConstInstNil()
	case *rubyparser.ForContext:
		v.visitFor(n)
		return v.EmitConstInstNil()
	case *rubyparser.CaseContext:
		return v.evalCase(n)
	case *rubyparser.ReturnContext:
		return v.evalReturn(n)
	case *rubyparser.Jump_modifierContext:
		return v.evalJumpModifier(n)
	case *rubyparser.Rescue_modifierContext:
		if n.GetBody() != nil {
			return v.eval(n.GetBody())
		}
		return v.eval(n.GetFallback())
	case *rubyparser.BreakContext:
		if n.Expression() != nil {
			v.eval(n.Expression())
		}
		v.Break()
		return v.EmitConstInstNil()
	case *rubyparser.NextContext:
		if n.Expression() != nil {
			v.eval(n.Expression())
		}
		v.Continue()
		return v.EmitConstInstNil()
	case *rubyparser.RedoContext, *rubyparser.RetryContext:
		v.Continue()
		return v.EmitConstInstNil()
	case *rubyparser.Block_exprContext:
		return v.evalBody(n.GetBody())
	case *rubyparser.Singleton_classContext:
		if n != nil {
			v.singletonDepth++
			v.evalBody(n.GetBody())
			v.singletonDepth--
		}
		return v.EmitConstInstNil()
	}
	return v.EmitConstInstNil()
}

func (v *rubyVisitor) readConstant(name string) ssa.Value {
	name = strings.TrimSpace(name)
	name = strings.TrimPrefix(name, "::")
	if name == "" {
		return v.EmitConstInstNil()
	}
	if bp := v.GetBluePrint(name); bp != nil {
		if container := bp.Container(); container != nil {
			return container
		}
	}
	if val := v.ReadValue(name); val != nil {
		return val
	}
	return v.EmitUndefined(name)
}

func (v *rubyVisitor) integerValue(text string) ssa.Value {
	cleaned := strings.ReplaceAll(strings.TrimSpace(text), "_", "")
	if i, err := strconv.ParseInt(cleaned, 0, 64); err == nil {
		return v.EmitConstInst(i)
	}
	if f, err := strconv.ParseFloat(cleaned, 64); err == nil {
		return v.EmitConstInst(f)
	}
	return v.EmitConstInst(cleaned)
}

func (v *rubyVisitor) floatValue(text string) ssa.Value {
	cleaned := strings.ReplaceAll(strings.TrimSpace(text), "_", "")
	if f, err := strconv.ParseFloat(cleaned, 64); err == nil {
		return v.EmitConstInst(f)
	}
	return v.EmitConstInst(cleaned)
}

func unquoteRubyEscape(seq string) string {
	if unquoted, err := strconv.Unquote(`"` + seq + `"`); err == nil {
		return unquoted
	}
	return seq
}

func writeRubyUnescaped(b *strings.Builder, text string) {
	if unquoted, err := strconv.Unquote(`"` + text + `"`); err == nil {
		b.WriteString(unquoted)
		return
	}
	b.WriteString(text)
}

func (v *rubyVisitor) stringValue(n rubyparser.IStringContext) string {
	s, ok := n.(*rubyparser.StringContext)
	if !ok || s == nil {
		return ""
	}
	if s.STRING_OPEN() == nil {
		raw := s.GetText()
		if strings.HasPrefix(raw, "'") && strings.HasSuffix(raw, "'") && len(raw) >= 2 {
			inner := raw[1 : len(raw)-1]
			inner = strings.ReplaceAll(inner, `\\`, `\`)
			inner = strings.ReplaceAll(inner, `\'`, `'`)
			return inner
		}
		if unquoted, err := strconv.Unquote(raw); err == nil {
			return unquoted
		}
		return strings.Trim(raw, "\"'`")
	}
	var b strings.Builder
	for _, raw := range s.GetChildren() {
		switch child := raw.(type) {
		case *rubyparser.String_contentContext:
			b.WriteString(child.GetText())
		case *rubyparser.Escape_sequenceContext:
			writeRubyUnescaped(&b, child.GetText())
		case *rubyparser.InterpolationContext:
			if child.Expression() != nil {
				b.WriteString(rubyValueString(v.eval(child.Expression())))
			}
		}
	}
	return b.String()
}

func (v *rubyVisitor) evalArray(n *rubyparser.Array_exprContext) ssa.Value {
	if n == nil || n.Array() == nil {
		return v.EmitEmptyContainer()
	}
	arr, ok := n.Array().(*rubyparser.ArrayContext)
	if !ok || arr == nil {
		return v.EmitEmptyContainer()
	}
	container := v.EmitMakeBuildWithType(ssa.NewSliceType(ssa.CreateAnyType()), nil, nil)
	idx := int64(0)
	for _, arg := range arr.AllArgument() {
		v.AssignVariable(v.CreateMemberCallVariable(container, v.EmitConstInst(idx)), v.nilValue(v.evalArgument(arg)))
		idx++
	}
	return container
}

func (v *rubyVisitor) evalPair(raw rubyparser.IPairContext) ssa.Value {
	container := v.EmitEmptyContainer()
	pair, ok := raw.(*rubyparser.PairContext)
	if ok && pair != nil {
		v.assignHashPair(container, pair)
	}
	return container
}

func (v *rubyVisitor) assignHashPair(container ssa.Value, pair *rubyparser.PairContext) {
	if pair == nil {
		return
	}
	exprs := pair.AllExpression()
	if pair.POW() != nil {
		if len(exprs) > 0 {
			v.eval(exprs[0])
		}
		return
	}
	var key ssa.Value
	var val ssa.Value
	switch {
	case pair.Hash_key_symbol() != nil:
		keyName := strings.TrimSpace(pair.Hash_key_symbol().GetText())
		key = v.EmitConstInst(keyName)
		if len(exprs) > 0 {
			val = v.eval(exprs[0])
		} else {
			val = v.readIdentifier(keyName)
		}
	case pair.String_() != nil && pair.COLON() != nil:
		key = v.EmitConstInst(v.stringValue(pair.String_()))
		if len(exprs) > 0 {
			val = v.eval(exprs[0])
		}
	case pair.COLON() != nil && len(exprs) >= 2:
		key = v.eval(exprs[0])
		val = v.eval(exprs[1])
	case len(exprs) >= 2:
		key = v.nilValue(v.eval(exprs[0]))
		val = v.eval(exprs[1])
	default:
		key = v.EmitConstInstNil()
		if len(exprs) > 0 {
			val = v.eval(exprs[0])
		}
	}
	v.AssignVariable(v.CreateMemberCallVariable(container, key), v.nilValue(val))
}

func rubyParameterName(p *rubyparser.ParameterContext) string {
	if p == nil {
		return ""
	}
	if p.Ident() != nil {
		return p.Ident().GetText()
	}
	if p.Keyword() != nil {
		return p.Keyword().GetText()
	}
	return ""
}

func rubyParameterNamesFromMethodParameters(raw rubyparser.IMethod_parametersContext) []string {
	mp, ok := raw.(*rubyparser.Method_parametersContext)
	if !ok || mp == nil {
		return nil
	}
	var names []string
	for _, rawParam := range mp.AllParameter() {
		p, ok := rawParam.(*rubyparser.ParameterContext)
		if !ok || p == nil {
			continue
		}
		if name := rubyParameterName(p); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func rubyParameterNamesFromBlockParameters(raw rubyparser.IBlock_parametersContext) []string {
	bp, ok := raw.(*rubyparser.Block_parametersContext)
	if !ok || bp == nil {
		return nil
	}
	var names []string
	for _, rawParam := range bp.AllParameter() {
		p, ok := rawParam.(*rubyparser.ParameterContext)
		if !ok || p == nil {
			continue
		}
		if name := rubyParameterName(p); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func (v *rubyVisitor) evalLambda(n *rubyparser.LambdaContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	name := "__lambda"
	if n.GetStart() != nil {
		name = fmt.Sprintf("__lambda_%d", n.GetStart().GetStart())
	}
	fn := v.NewFunc(name)
	prev := v.FunctionBuilder
	v.FunctionBuilder = v.PushFunction(fn)
	for _, pname := range rubyParameterNamesFromMethodParameters(n.GetParameters()) {
		if pname != "" {
			v.NewParam(pname)
		}
	}
	block := n.Call_block()
	if block != nil {
		if db, ok := block.(*rubyparser.Do_blockContext); ok && db != nil {
			for _, pname := range rubyParameterNamesFromBlockParameters(db.Block_parameters()) {
				if pname != "" {
					v.NewParam(pname)
				}
			}
		}
		if body := v.evalBlockBody(block); body != nil && !v.IsBlockFinish() && !v.IsStop() {
			v.EmitReturn([]ssa.Value{v.nilValue(body)})
		}
	}
	if !v.IsBlockFinish() && !v.IsStop() {
		v.EmitReturn([]ssa.Value{v.EmitConstInstNil()})
	}
	v.Finish()
	v.FunctionBuilder = prev
	return fn
}

func (v *rubyVisitor) evalHash(n *rubyparser.Hash_exprContext) ssa.Value {
	if n == nil || n.Hash() == nil {
		return v.EmitEmptyContainer()
	}
	h, ok := n.Hash().(*rubyparser.HashContext)
	if !ok || h == nil {
		return v.EmitEmptyContainer()
	}
	container := v.EmitMakeBuildWithType(ssa.NewMapType(ssa.CreateAnyType(), ssa.CreateAnyType()), nil, nil)
	for _, raw := range h.AllPair() {
		pair, ok := raw.(*rubyparser.PairContext)
		if !ok || pair == nil {
			continue
		}
		v.assignHashPair(container, pair)
	}
	return container
}

func (v *rubyVisitor) evalBinary(n *rubyparser.BinaryContext) ssa.Value {
	op := tokenText(n.GetOperator())
	leftNode := n.GetLeft()
	rightNode := n.GetRight()
	if op == "&&" || op == "||" || op == "and" || op == "or" {
		isAnd := op == "&&" || op == "and"
		return v.BuildShortCircuit(func() ssa.Value {
			return v.eval(leftNode)
		}, func() ssa.Value {
			return v.eval(rightNode)
		}, isAnd)
	}
	left := v.eval(leftNode)
	if v.IsBlockFinish() {
		return left
	}
	right := v.eval(rightNode)
	if v.IsBlockFinish() {
		return right
	}
	left = v.nilValue(left)
	right = v.nilValue(right)
	switch op {
	case "+":
		return v.EmitBinOp(ssa.OpAdd, left, right)
	case "-":
		return v.EmitBinOp(ssa.OpSub, left, right)
	case "*":
		return v.EmitBinOp(ssa.OpMul, left, right)
	case "/":
		return v.EmitBinOp(ssa.OpDiv, left, right)
	case "%":
		return v.EmitBinOp(ssa.OpMod, left, right)
	case "**":
		return v.EmitBinOp(ssa.OpPow, left, right)
	case "==", "===":
		return v.EmitBinOp(ssa.OpEq, left, right)
	case "!=":
		return v.EmitBinOp(ssa.OpNotEq, left, right)
	case "<":
		return v.EmitBinOp(ssa.OpLt, left, right)
	case "<=":
		return v.EmitBinOp(ssa.OpLtEq, left, right)
	case ">":
		return v.EmitBinOp(ssa.OpGt, left, right)
	case ">=":
		return v.EmitBinOp(ssa.OpGtEq, left, right)
	case "<=>":
		return v.EmitBinOp(ssa.OpEq, left, right)
	case "&":
		return v.EmitBinOp(ssa.OpAnd, left, right)
	case "|":
		return v.EmitBinOp(ssa.OpOr, left, right)
	case "^":
		return v.EmitBinOp(ssa.OpXor, left, right)
	case "<<":
		return v.EmitBinOp(ssa.OpShl, left, right)
	case ">>":
		return v.EmitBinOp(ssa.OpShr, left, right)
	case "=~":
		return v.EmitBinOp(ssa.OpEq, left, right)
	case "!~":
		return v.EmitBinOp(ssa.OpNotEq, left, right)
	case "in":
		return v.EmitBinOp(ssa.OpEq, left, right)
	}
	return v.EmitBinOp(ssa.OpAdd, left, right)
}

func (v *rubyVisitor) evalUnary(n *rubyparser.UnaryContext) ssa.Value {
	op := tokenText(n.GetOperator())
	if n.GetOperand() == nil {
		return v.EmitConstInstNil()
	}
	val := v.eval(n.GetOperand())
	switch op {
	case "!", "not":
		return v.EmitUnOp(ssa.OpNot, val)
	case "-":
		return v.EmitUnOp(ssa.OpNeg, val)
	case "~":
		return v.EmitUnOp(ssa.OpBitwiseNot, val)
	case "+", "*", "**":
		return val
	}
	return val
}

func (v *rubyVisitor) evalAssignment(n *rubyparser.AssignmentContext) ssa.Value {
	val := v.nilValue(v.eval(n.GetRight()))
	v.assignTarget(n.GetLeft(), val)
	return val
}

func (v *rubyVisitor) evalOperatorAssignment(n *rubyparser.Operator_assignmentContext) ssa.Value {
	op := strings.TrimSuffix(tokenText(n.GetOperator()), "=")
	cur := v.nilValue(v.eval(n.GetLeft()))
	rhs := v.nilValue(v.eval(n.GetRight()))
	var val ssa.Value
	switch op {
	case "+":
		val = v.EmitBinOp(ssa.OpAdd, cur, rhs)
	case "-":
		val = v.EmitBinOp(ssa.OpSub, cur, rhs)
	case "*":
		val = v.EmitBinOp(ssa.OpMul, cur, rhs)
	case "/":
		val = v.EmitBinOp(ssa.OpDiv, cur, rhs)
	case "%":
		val = v.EmitBinOp(ssa.OpMod, cur, rhs)
	case "||":
		val = v.BuildShortCircuit(func() ssa.Value { return cur }, func() ssa.Value { return rhs }, false)
	case "&&":
		val = v.BuildShortCircuit(func() ssa.Value { return cur }, func() ssa.Value { return rhs }, true)
	default:
		val = v.EmitBinOp(ssa.OpAdd, cur, rhs)
	}
	v.assignTarget(n.GetLeft(), val)
	return val
}

func rubyConstantPath(raw rubyparser.IExpressionContext) string {
	switch n := raw.(type) {
	case *rubyparser.ConstantContext:
		if n.Argument_list() != nil || n.Call_block() != nil || n.CONST() == nil {
			return ""
		}
		prefix := ""
		if n.COLONCOLON() != nil {
			prefix = "::"
		}
		return prefix + n.CONST().GetText()
	case *rubyparser.Scoped_constantContext:
		if n.Argument_list() != nil || n.Call_block() != nil || n.Scoped_name() == nil {
			return ""
		}
		base := rubyConstantPath(n.GetObject())
		if base == "" {
			return ""
		}
		return base + "::" + strings.TrimSpace(n.Scoped_name().GetText())
	}
	return ""
}

func (v *rubyVisitor) assignTarget(target rubyparser.IExpressionContext, val ssa.Value) {
	if target == nil {
		return
	}
	val = v.nilValue(val)
	switch n := target.(type) {
	case *rubyparser.IdentifierContext:
		v.assignName(n.GetText(), val)
	case *rubyparser.ConstantContext:
		v.assignName(n.GetText(), val)
	case *rubyparser.Instance_variableContext:
		v.assignIVar(n.GetText(), val)
	case *rubyparser.Global_variableContext, *rubyparser.Class_variableContext:
		v.assignName(n.GetText(), val)
	case *rubyparser.Paren_expressionContext:
		v.assignTarget(n.Expression(), val)
	case *rubyparser.UnaryContext:
		if n.GetOperand() != nil {
			v.assignTarget(n.GetOperand(), val)
		}
	case *rubyparser.Tuple_expressionContext:
		for i, expr := range n.AllExpression() {
			part := v.nilValue(val)
			if member := v.readRubyMember(val, v.EmitConstInst(int64(i))); member != nil {
				part = member
			}
			v.assignTarget(expr, part)
		}
	case *rubyparser.Element_referenceContext:
		obj := v.nilValue(v.eval(n.GetObject()))
		keys := v.evalIndexExpressions(n)
		if len(keys) == 1 {
			v.writeRubyMember(obj, keys[0], val)
		} else {
			args := append(append([]ssa.Value{}, keys...), val)
			v.send(obj, "[]=", args)
		}
	case *rubyparser.Call_receiverContext:
		recv := v.eval(n.GetReceiver())
		name := ""
		if n.GetMethod() != nil {
			name = strings.TrimSpace(n.GetMethod().GetText())
		}
		if recv != nil && name != "" {
			setter := name
			if !strings.HasSuffix(setter, "=") {
				setter += "="
			}
			var fn *ssa.Function
			if v.currentClass != nil {
				if raw := v.currentClass.GetNormalMethod(setter); raw != nil {
					if f, ok := ssa.ToFunction(raw); ok {
						fn = f
					}
				}
			}
			if fn == nil {
				if bp, ok := ssa.ToBluePrintType(recv.GetType()); ok && bp != nil {
					if raw := bp.GetNormalMethod(setter); raw != nil {
						if f, ok := ssa.ToFunction(raw); ok {
							fn = f
						}
					}
					if fn == nil {
						if raw := bp.GetStaticMethod(setter); raw != nil {
							if f, ok := ssa.ToFunction(raw); ok {
								fn = f
							}
						}
					}
				}
			}
			if fn != nil {
				v.EmitCallWithReceiver(v.NewCall(fn, []ssa.Value{val}), recv)
			} else {
				v.dynamicCall(recv, setter, []ssa.Value{val})
			}
		}
	}
}

func (v *rubyVisitor) assignTargetNode(raw rubyparser.ITargetContext, val ssa.Value) {
	if raw == nil {
		return
	}
	val = v.nilValue(val)
	switch n := raw.(type) {
	case *rubyparser.Target_identContext:
		if n.Ident() != nil {
			v.assignName(n.Ident().GetText(), val)
		}
	case *rubyparser.Target_constContext:
		v.assignName(n.GetText(), val)
	case *rubyparser.Target_ivarContext:
		v.assignIVar(n.GetText(), val)
	case *rubyparser.Target_gvarContext, *rubyparser.Target_cvarContext:
		v.assignName(n.GetText(), val)
	case *rubyparser.Target_splatContext:
		if n.Target() != nil {
			v.assignTargetNode(n.Target(), val)
		}
	case *rubyparser.Target_tupleContext:
		if tl, ok := n.Target_list().(*rubyparser.Target_listContext); ok && tl != nil {
			for i, target := range tl.AllTarget() {
				part := v.nilValue(val)
				if member := v.readRubyMember(val, v.EmitConstInst(int64(i))); member != nil {
					part = member
				}
				v.assignTargetNode(target, part)
			}
		}
	case *rubyparser.Target_indexContext:
		obj := v.nilValue(v.evalTargetValue(n.Target()))
		var keys []ssa.Value
		if il, ok := n.Index_list().(*rubyparser.Index_listContext); ok && il != nil {
			for _, arg := range il.AllArgument() {
				keys = append(keys, v.nilValue(v.evalArgument(arg)))
			}
		}
		if len(keys) == 1 {
			v.writeRubyMember(obj, keys[0], val)
		} else {
			args := append(append([]ssa.Value{}, keys...), val)
			v.send(obj, "[]=", args)
		}
	case *rubyparser.Target_attrContext:
		recv := v.evalTargetValue(n.Target())
		name := ""
		if n.Receiver_method_name() != nil {
			name = strings.TrimSpace(n.Receiver_method_name().GetText())
		}
		if recv != nil && name != "" {
			setter := name
			if !strings.HasSuffix(setter, "=") {
				setter += "="
			}
			var fn *ssa.Function
			if bp, ok := ssa.ToBluePrintType(recv.GetType()); ok && bp != nil {
				if raw := bp.GetNormalMethod(setter); raw != nil {
					if f, ok := ssa.ToFunction(raw); ok {
						fn = f
					}
				}
			}
			if fn != nil {
				v.EmitCallWithReceiver(v.NewCall(fn, []ssa.Value{val}), recv)
			} else {
				v.dynamicCall(recv, setter, []ssa.Value{val})
			}
		}
	}
}

func (v *rubyVisitor) evalTargetValue(raw rubyparser.ITargetContext) ssa.Value {
	if raw == nil {
		return nil
	}
	switch n := raw.(type) {
	case *rubyparser.Target_identContext:
		if n.Ident() != nil {
			return v.readIdentifier(n.Ident().GetText())
		}
	case *rubyparser.Target_constContext:
		return v.readIdentifier(n.GetText())
	case *rubyparser.Target_ivarContext:
		return v.readIVar(n.GetText())
	case *rubyparser.Target_gvarContext, *rubyparser.Target_cvarContext:
		return v.readIdentifier(n.GetText())
	case *rubyparser.Target_indexContext:
		obj := v.nilValue(v.evalTargetValue(n.Target()))
		var keys []ssa.Value
		if il, ok := n.Index_list().(*rubyparser.Index_listContext); ok && il != nil {
			for _, arg := range il.AllArgument() {
				keys = append(keys, v.nilValue(v.evalArgument(arg)))
			}
		}
		if len(keys) == 1 {
			return v.send(obj, "[]", []ssa.Value{keys[0]})
		}
		return v.send(obj, "[]", keys)
	case *rubyparser.Target_attrContext:
		recv := v.evalTargetValue(n.Target())
		if recv == nil || n.Receiver_method_name() == nil {
			return nil
		}
		return v.send(recv, strings.TrimSpace(n.Receiver_method_name().GetText()), nil)
	}
	return nil
}

func (v *rubyVisitor) evalIndexExpressions(n *rubyparser.Element_referenceContext) []ssa.Value {
	if n == nil || n.Index_list() == nil {
		return nil
	}
	var keys []ssa.Value
	if il, ok := n.Index_list().(*rubyparser.Index_listContext); ok && il != nil {
		for _, arg := range il.AllArgument() {
			keys = append(keys, v.nilValue(v.evalArgument(arg)))
		}
	}
	return keys
}

func (v *rubyVisitor) evalElementReference(n *rubyparser.Element_referenceContext) ssa.Value {
	obj := v.nilValue(v.eval(n.GetObject()))
	keys := v.evalIndexExpressions(n)
	if len(keys) == 1 {
		if v.canUseRubyMember(obj, keys[0]) {
			return v.readRubyMember(obj, keys[0])
		}
		return v.send(obj, "[]", []ssa.Value{keys[0]})
	}
	return v.send(obj, "[]", keys)
}

func (v *rubyVisitor) evalTernary(n *rubyparser.TernaryContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	tmp := fmt.Sprintf("__ternary_%d", n.GetStart().GetStart())
	v.AssignVariable(v.CreateVariable(tmp), v.EmitConstInstNil())
	ib := v.CreateIfBuilder()
	ib.SetCondition(func() ssa.Value {
		return v.nilValue(v.eval(n.GetCondition()))
	}, func() {
		v.assignName(tmp, v.eval(n.GetConsequent()))
	})
	if n.GetAlternative() != nil {
		ib.SetElse(func() {
			v.assignName(tmp, v.eval(n.GetAlternative()))
		})
	}
	ib.Build()
	return v.lookupTemp(tmp)
}

func (v *rubyVisitor) evalRange(leftCtx, rightCtx rubyparser.IExpressionContext) ssa.Value {
	left := v.nilValue(v.eval(leftCtx))
	right := v.nilValue(v.eval(rightCtx))
	if leftCtx == nil || rightCtx == nil {
		return v.callRuntime("__ruby_range__", []ssa.Value{left, right})
	}
	if start, ok := ssa.EvalConstIntValue(left); ok {
		if end, ok := ssa.EvalConstIntValue(right); ok {
			inclusive := true
			if rc, ok := rightCtx.GetParent().(*rubyparser.RangeContext); ok && rc != nil {
				inclusive = rc.DOTDOT() != nil
			}
			if inclusive {
				end++
			}
			if end >= start && end-start <= 10000 {
				container := v.EmitEmptyContainer()
				for i, idx := start, int64(1); i < end; i, idx = i+1, idx+1 {
					v.AssignVariable(v.CreateMemberCallVariable(container, v.EmitConstInst(idx)), v.EmitConstInst(i))
				}
				return container
			}
		}
	}
	if rc, ok := rightCtx.GetParent().(*rubyparser.RangeContext); ok && rc != nil && rc.DOTDOTDOT() != nil {
		return v.callRuntime("__ruby_exclusive_range__", []ssa.Value{left, right})
	}
	return v.callRuntime("__ruby_range__", []ssa.Value{left, right})
}

func (v *rubyVisitor) evalBegin(n *rubyparser.BeginContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	return v.evalRescuableBody(n.GetBody(), n.AllRescue_clause(), n.Ensure_clause())
}

func (v *rubyVisitor) evalModifier(n *rubyparser.ModifierContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	op := tokenText(n.GetModifier())
	switch op {
	case "while", "until":
		lb := v.CreateLoopBuilder()
		lb.SetCondition(func() ssa.Value {
			cond := v.nilValue(v.eval(n.GetCondition()))
			if op == "until" {
				return v.EmitUnOp(ssa.OpNot, cond)
			}
			return cond
		})
		lb.SetBody(func() {
			v.eval(n.GetBody())
		})
		lb.Finish()
		return v.EmitConstInstNil()
	case "if", "unless":
		tmp := fmt.Sprintf("__modifier_%d", n.GetStart().GetStart())
		v.AssignVariable(v.CreateVariable(tmp), v.EmitConstInstNil())
		ib := v.CreateIfBuilder()
		ib.SetCondition(func() ssa.Value {
			cond := v.nilValue(v.eval(n.GetCondition()))
			if op == "unless" {
				return v.EmitUnOp(ssa.OpNot, cond)
			}
			return cond
		}, func() {
			v.assignName(tmp, v.eval(n.GetBody()))
		})
		ib.Build()
		return v.lookupTemp(tmp)
	}
	return v.eval(n.GetBody())
}

func (v *rubyVisitor) evalReturn(n *rubyparser.ReturnContext) ssa.Value {
	if v.Function == v.root {
		return v.EmitConstInstNil()
	}
	var vals []ssa.Value
	if n.Expression_list() != nil {
		for _, expr := range n.Expression_list().AllExpression() {
			vals = append(vals, v.nilValue(v.eval(expr)))
		}
	}
	v.EmitReturn(vals)
	return v.EmitConstInstNil()
}

func (v *rubyVisitor) evalJumpModifier(n *rubyparser.Jump_modifierContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	op := strings.TrimSpace(tokenText(n.GetModifier()))
	cond := v.nilValue(v.eval(n.GetCondition()))
	emitJump := func() {
		switch op {
		case "return":
			v.EmitReturn([]ssa.Value{v.EmitConstInstNil()})
		case "break":
			v.Break()
		case "next":
			v.Continue()
		}
	}
	if op == "return" || op == "break" || op == "next" {
		ib := v.CreateIfBuilder()
		ib.SetCondition(func() ssa.Value { return cond }, emitJump)
		ib.Build()
	}
	return v.EmitConstInstNil()
}

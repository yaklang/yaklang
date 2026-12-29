package rlang

import (
	"strconv"
	"strings"

	"github.com/yaklang/antlr/v4"
	rparser "github.com/yaklang/yaklang/common/yak/rlang/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func tokenText(t antlr.Token) string {
	if t == nil {
		return ""
	}
	return t.GetText()
}

func (v *rVisitor) eval(ctx rparser.IExpressionContext) ssa.Value {
	if ctx == nil || v.IsStop() || v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	restore := v.SetRange(ctx)
	defer restore()
	return v.nilValue(v.evalInner(ctx))
}

func (v *rVisitor) evalInner(ctx rparser.IExpressionContext) ssa.Value {
	switch n := ctx.(type) {
	case *rparser.IdentifierContext:
		return v.readIdentifier(n)
	case *rparser.IntegerContext:
		return v.numberValue(n.GetText())
	case *rparser.FloatContext:
		return v.numberValue(n.GetText())
	case *rparser.StringContext:
		return v.EmitConstInst(unquoteRString(n.GetText()))
	case *rparser.TrueContext:
		return v.EmitConstInst(true)
	case *rparser.FalseContext:
		return v.EmitConstInst(false)
	case *rparser.NullContext:
		return v.EmitConstInstNil()
	case *rparser.Parenthesized_expressionContext:
		return v.eval(n.Expression())
	case *rparser.Braced_expressionContext:
		return v.evalBraced(n)
	case *rparser.Unary_operatorContext:
		return v.evalUnary(n)
	case *rparser.Binary_operatorContext:
		return v.evalBinary(n)
	case *rparser.CallContext:
		return v.evalCall(n)
	case *rparser.Extract_operatorContext:
		return v.evalExtract(n)
	case *rparser.Index_operatorContext:
		return v.evalIndex(n.GetObject(), n.GetIndex())
	case *rparser.Double_index_operatorContext:
		return v.evalIndex(n.GetObject(), n.GetIndex())
	case *rparser.Function_definitionContext:
		return v.evalFunction(n, "anonymous")
	case *rparser.If_statementContext:
		return v.evalIf(n)
	case *rparser.For_statementContext:
		v.visitFor(n)
		return v.EmitConstInstNil()
	case *rparser.While_statementContext:
		v.visitWhile(n)
		return v.EmitConstInstNil()
	case *rparser.Repeat_statementContext:
		v.visitRepeat(n)
		return v.EmitConstInstNil()
	case *rparser.BreakContext:
		v.Break()
		return v.EmitConstInstNil()
	case *rparser.NextContext:
		v.Continue()
		return v.EmitConstInstNil()
	}
	return v.EmitConstInstNil()
}

func (v *rVisitor) evalBraced(n *rparser.Braced_expressionContext) ssa.Value {
	var last ssa.Value
	for _, expr := range n.AllExpression() {
		if v.IsStop() || v.IsBlockFinish() {
			break
		}
		last = v.eval(expr)
	}
	return v.nilValue(last)
}

func (v *rVisitor) readIdentifier(n *rparser.IdentifierContext) ssa.Value {
	name := strings.TrimSpace(n.GetText())
	switch name {
	case "TRUE", "T":
		return v.EmitConstInst(true)
	case "FALSE", "F":
		return v.EmitConstInst(false)
	case "NULL":
		return v.EmitConstInstNil()
	case "NA", "NA_integer_", "NA_real_", "NA_character_":
		return v.EmitUndefined(name)
	}
	if val := v.ReadValue(name); val != nil {
		return val
	}
	return v.EmitUndefined(name)
}

func (v *rVisitor) numberValue(text string) ssa.Value {
	if n, ok := parseRInt(text); ok {
		return v.EmitConstInst(n)
	}
	cleaned := strings.TrimSuffix(strings.TrimSpace(text), "L")
	cleaned = strings.ReplaceAll(cleaned, "d", "e")
	cleaned = strings.ReplaceAll(cleaned, "D", "E")
	if f, err := strconv.ParseFloat(cleaned, 64); err == nil {
		return v.EmitConstInst(f)
	}
	return v.EmitConstInst(cleaned)
}

func unquoteRString(text string) string {
	if len(text) < 2 {
		return text
	}
	quote := text[0]
	if quote != '"' && quote != '\'' && quote != '`' {
		return text
	}
	inner := text[1 : len(text)-1]
	if quote == '`' {
		return inner
	}
	if quote == '"' {
		if unquoted, err := strconv.Unquote(text); err == nil {
			return unquoted
		}
	}
	var b strings.Builder
	for i := 0; i < len(inner); i++ {
		if inner[i] != '\\' || i+1 >= len(inner) {
			b.WriteByte(inner[i])
			continue
		}
		i++
		switch inner[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case '\\':
			b.WriteByte('\\')
		case '"':
			b.WriteByte('"')
		case '\'':
			b.WriteByte('\'')
		default:
			b.WriteByte(inner[i])
		}
	}
	return b.String()
}

func (v *rVisitor) evalUnary(n *rparser.Unary_operatorContext) ssa.Value {
	op := tokenText(n.GetOperator())
	val := v.eval(n.GetRhs())
	switch op {
	case "!":
		return v.EmitUnOp(ssa.OpNot, val)
	case "-":
		return v.EmitUnOp(ssa.OpNeg, val)
	case "~":
		return v.EmitUnOp(ssa.OpBitwiseNot, val)
	case "+":
		return val
	}
	return val
}

func (v *rVisitor) evalBinary(n *rparser.Binary_operatorContext) ssa.Value {
	op := tokenText(n.GetOperator())
	lhsNode := n.GetLhs()
	rhsNode := n.GetRhs()
	if op == "<-" || op == "<<-" || op == "=" {
		lhsName := ""
		if ident, ok := lhsNode.(*rparser.IdentifierContext); ok {
			lhsName = strings.TrimSpace(ident.GetText())
		}
		var val ssa.Value
		if fn, ok := rhsNode.(*rparser.Function_definitionContext); ok && lhsName != "" {
			val = v.evalFunction(fn, lhsName)
		} else {
			val = v.eval(rhsNode)
		}
		v.assignTarget(lhsNode, v.nilValue(val))
		return v.nilValue(val)
	}
	if op == "->" || op == "->>" {
		val := v.nilValue(v.eval(lhsNode))
		if ident, ok := rhsNode.(*rparser.IdentifierContext); ok {
			v.assignName(strings.TrimSpace(ident.GetText()), val)
		} else {
			v.assignTarget(rhsNode, val)
		}
		return val
	}
	if op == "&&" || op == "||" {
		isAnd := op == "&&"
		return v.BuildShortCircuit(func() ssa.Value {
			return v.eval(lhsNode)
		}, func() ssa.Value {
			return v.eval(rhsNode)
		}, isAnd)
	}
	lhs := v.eval(lhsNode)
	if v.IsBlockFinish() {
		return lhs
	}
	if op == "|>" || op == "%>%" {
		if call, ok := rhsNode.(*rparser.CallContext); ok {
			args := append([]namedValue{{val: lhs}}, v.namedArguments(call.Argument_list())...)
			return v.callWithArgs(call, args)
		}
	}
	rhs := v.eval(rhsNode)
	if v.IsBlockFinish() {
		return rhs
	}
	lhs = v.nilValue(lhs)
	rhs = v.nilValue(rhs)
	switch op {
	case "+":
		return v.EmitBinOp(ssa.OpAdd, lhs, rhs)
	case "-":
		return v.EmitBinOp(ssa.OpSub, lhs, rhs)
	case "*":
		return v.EmitBinOp(ssa.OpMul, lhs, rhs)
	case "/":
		return v.EmitBinOp(ssa.OpDiv, lhs, rhs)
	case "%%":
		return v.EmitBinOp(ssa.OpMod, lhs, rhs)
	case "^", "**":
		return v.EmitBinOp(ssa.OpPow, lhs, rhs)
	case "==":
		return v.EmitBinOp(ssa.OpEq, lhs, rhs)
	case "!=":
		return v.EmitBinOp(ssa.OpNotEq, lhs, rhs)
	case "<":
		return v.EmitBinOp(ssa.OpLt, lhs, rhs)
	case "<=":
		return v.EmitBinOp(ssa.OpLtEq, lhs, rhs)
	case ">":
		return v.EmitBinOp(ssa.OpGt, lhs, rhs)
	case ">=":
		return v.EmitBinOp(ssa.OpGtEq, lhs, rhs)
	case "&":
		return v.EmitBinOp(ssa.OpAnd, lhs, rhs)
	case "|":
		return v.EmitBinOp(ssa.OpOr, lhs, rhs)
	case "%in%":
		return v.EmitBinOp(ssa.OpIn, lhs, rhs)
	case ":":
		return v.callRuntime("range", []ssa.Value{lhs, rhs})
	}
	return v.EmitBinOp(ssa.OpAdd, lhs, rhs)
}

func (v *rVisitor) evalExtract(n *rparser.Extract_operatorContext) ssa.Value {
	op := tokenText(n.GetOperator())
	obj := v.eval(n.GetLhs())
	member := unquoteRString(tokenText(n.GetMember()))
	if obj == nil {
		return v.EmitConstInstNil()
	}
	if op == "::" || op == ":::" {
		if fn := v.ReadValue(member); fn != nil {
			return fn
		}
		return v.readIndex(obj, v.EmitConstInst(member))
	}
	key := v.EmitConstInst(member)
	if current := v.ReadMemberCallValueByName(obj, member); current != nil {
		return current
	}
	if obj.IsParameter() || obj.GetType().GetTypeKind() == ssa.NullTypeKind {
		return v.callRuntime(op, []ssa.Value{obj, key})
	}
	return v.readIndex(obj, key)
}

func (v *rVisitor) evalIndex(object rparser.IExpressionContext, list rparser.ISubscript_listContext) ssa.Value {
	obj := v.nilValue(v.eval(object))
	if list == nil {
		return v.readIndex(obj, v.EmitConstInst(int64(1)))
	}
	var keys []ssa.Value
	for _, raw := range list.AllArgument() {
		arg, ok := raw.(*rparser.ArgumentContext)
		if !ok || arg == nil {
			continue
		}
		keys = append(keys, v.nilValue(v.eval(arg.GetValue())))
	}
	if len(keys) == 0 {
		return v.readIndex(obj, v.EmitConstInst(int64(1)))
	}
	result := obj
	for _, key := range keys {
		result = v.readIndex(result, key)
		if v.IsBlockFinish() {
			return result
		}
	}
	return result
}

func (v *rVisitor) readIdentifierName(name string) ssa.Value {
	if val := v.ReadValue(name); val != nil {
		return val
	}
	return v.EmitUndefined(name)
}

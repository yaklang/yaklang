package r2ssa

import (
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/antlr4ast"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (v *rVisitor) text(n *antlr4ast.Node) string {
	if n == nil {
		return ""
	}
	return n.Text(v.src)
}

func (v *rVisitor) field(n *antlr4ast.Node, name string) *antlr4ast.Node {
	if n == nil {
		return nil
	}
	return n.ChildByFieldName(name, v.lang)
}

func (v *rVisitor) visitRoot() {
	for _, c := range antlr4ast.NamedChildren(v.ast.Root) {
		v.visitStmt(c)
	}
}

func (v *rVisitor) visitStmt(n *antlr4ast.Node) {
	if n == nil || v.IsStop() || v.IsBlockFinish() {
		return
	}
	antlr4ast.WithRange(v.FunctionBuilder, n, func() {
		switch n.Type(v.lang) {
		case "braced_expression":
			for _, s := range antlr4ast.ChildrenField(n, v.lang, "body") {
				v.visitStmt(s)
			}
		default:
			v.eval(n)
		}
	})
}

func (v *rVisitor) visitBody(n *antlr4ast.Node) {
	if n == nil {
		return
	}
	if n.Type(v.lang) == "braced_expression" {
		for _, s := range antlr4ast.ChildrenField(n, v.lang, "body") {
			v.visitStmt(s)
		}
		return
	}
	v.visitStmt(n)
}

func (v *rVisitor) eval(n *antlr4ast.Node) ssa.Value {
	if n == nil || v.IsStop() || v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	typ := n.Type(v.lang)
	switch typ {
	case "program", "braced_expression":
		for _, c := range antlr4ast.NamedChildren(n) {
			v.visitStmt(c)
		}
		return v.EmitConstInstNil()
	case "identifier", "ident":
		return v.readIdentifier(n)
	case "float", "integer":
		return v.numberValue(v.text(n))
	case "string":
		return v.EmitConstInst(v.rString(n))
	case "true":
		return v.EmitConstInst(true)
	case "false":
		return v.EmitConstInst(false)
	case "null":
		return v.EmitConstInstNil()
	case "binary_operator":
		return v.evalBinary(n)
	case "unary_operator":
		op := v.text(v.field(n, "operator"))
		val := v.eval(v.field(n, "rhs"))
		if val == nil {
			val = v.EmitConstInstNil()
		}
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
	case "call":
		return v.evalCall(n)
	case "function_definition":
		return v.evalFunction(n, "anonymous")
	case "if_statement":
		v.visitIf(n)
		return v.EmitConstInstNil()
	case "for_statement":
		v.visitFor(n)
		return v.EmitConstInstNil()
	case "while_statement":
		v.visitWhile(n)
		return v.EmitConstInstNil()
	case "repeat_statement":
		v.visitRepeat(n)
		return v.EmitConstInstNil()
	case "break":
		v.Break()
		return v.EmitConstInstNil()
	case "next":
		v.Continue()
		return v.EmitConstInstNil()
	case "parenthesized_expression":
		for _, c := range antlr4ast.NamedChildren(n) {
			if c.Type(v.lang) != "comment" {
				return v.eval(c)
			}
		}
	case "argument":
		if val := v.field(n, "value"); val != nil {
			return v.eval(val)
		}
	case "extract_operator":
		// x$name uses the literal name, not the variable named name.
		obj := v.eval(v.field(n, "lhs"))
		key := unquoteRString(v.text(v.field(n, "member")))
		if obj == nil || v.IsBlockFinish() {
			return v.EmitConstInstNil()
		}
		if current := v.ReadMemberCallValueByName(obj, key); current != nil {
			return current
		}
		// R extraction is a dynamic operation, not a requirement that every
		// caller supply a record containing all fields accessed by the callee.
		if obj.IsParameter() || obj.GetType().GetTypeKind() == ssa.NullTypeKind {
			return antlr4ast.Call(v.FunctionBuilder, v.text(v.field(n, "operator")), []ssa.Value{obj, v.EmitConstInst(key)})
		}
		return v.ReadMemberCallValue(obj, v.EmitConstInst(key))
	}
	// Fall back to the first meaningful named child so wrappers do not hide
	// an expression.
	for _, c := range antlr4ast.NamedChildren(n) {
		if c.Type(v.lang) == "comment" || c.Type(v.lang) == "comma" {
			continue
		}
		if c != n {
			return v.eval(c)
		}
	}
	return v.EmitConstInstNil()
}

func (v *rVisitor) readIdentifier(n *antlr4ast.Node) ssa.Value {
	name := v.text(n)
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
	text = strings.ReplaceAll(text, "_", "")
	if !strings.ContainsAny(text, ".eE") {
		if n, err := strconv.ParseInt(text, 0, 64); err == nil {
			return v.EmitConstInst(n)
		}
	}
	if f, err := strconv.ParseFloat(text, 64); err == nil {
		return v.EmitConstInst(f)
	}
	return v.EmitConstInst(text)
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
	// R accepts C-style escapes; use strconv for double quoted strings and
	// normalize single quotes to double quoting when possible.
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

func (v *rVisitor) rString(n *antlr4ast.Node) string {
	return unquoteRString(v.text(n))
}

func (v *rVisitor) evalBinary(n *antlr4ast.Node) ssa.Value {
	lhsNode := v.field(n, "lhs")
	opNode := v.field(n, "operator")
	rhsNode := v.field(n, "rhs")
	op := v.text(opNode)
	switch op {
	case "<-", "<<-", "=":
		name := v.text(lhsNode)
		if lhsNode != nil && !isRIdentifier(lhsNode, v.lang) {
			val := v.eval(rhsNode)
			v.assignTarget(lhsNode, val)
			return val
		}
		var val ssa.Value
		if rhsNode != nil && rhsNode.Type(v.lang) == "function_definition" {
			val = v.evalFunction(rhsNode, name)
		} else {
			val = v.eval(rhsNode)
		}
		if val == nil {
			val = v.EmitConstInstNil()
		}
		v.assignName(name, val)
		return val
	case "->", "->>":
		val := v.eval(lhsNode)
		name := v.text(rhsNode)
		v.assignName(name, val)
		return val
	}
	lhs := v.eval(lhsNode)
	if v.IsBlockFinish() {
		return lhs
	}
	if op == "&&" || op == "||" {
		return v.BuildShortCircuit(func() ssa.Value { return lhs }, func() ssa.Value { return v.eval(rhsNode) }, op == "&&")
	}
	if op == "|>" && rhsNode.Type(v.lang) == "call" {
		return v.callWithArgs(rhsNode, append([]ssa.Value{lhs}, v.callArgs(rhsNode)...))
	}
	rhs := v.eval(rhsNode)
	if v.IsBlockFinish() {
		return rhs
	}
	if lhs == nil {
		lhs = v.EmitConstInstNil()
	}
	if rhs == nil {
		rhs = v.EmitConstInstNil()
	}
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
		// A bare range has no single SSA value; represent its endpoints by a
		// call placeholder while for-loops special-case the range operator.
		return v.NewCallPlaceholder("range", []ssa.Value{lhs, rhs})
	}
	return v.EmitBinOp(ssa.OpAdd, lhs, rhs)
}

func (v *rVisitor) NewCallPlaceholder(name string, args []ssa.Value) ssa.Value {
	target := v.ReadValue(name)
	if target == nil {
		target = v.EmitUndefined(name)
	}
	return v.EmitCall(v.NewCall(target, args))
}

func (v *rVisitor) assignName(name string, val ssa.Value) {
	if name == "" {
		return
	}
	if val == nil {
		val = v.EmitConstInstNil()
	}
	v.AssignVariable(v.CreateVariable(name), val)
	if fn, ok := ssa.ToFunction(val); ok && fn != nil {
		v.GetProgram().SetExportValue(name, fn)
	}
}

func (v *rVisitor) assignTarget(n *antlr4ast.Node, val ssa.Value) {
	if n == nil {
		return
	}
	if isRIdentifier(n, v.lang) {
		v.assignName(v.text(n), val)
	} else if n.Type(v.lang) == "extract_operator" {
		base := v.field(n, "lhs")
		obj := v.eval(base)
		if obj != nil && !v.IsBlockFinish() {
			if obj.GetType().GetTypeKind() == ssa.NullTypeKind {
				// Assigning a field to NULL creates a list in R.
				obj = v.EmitEmptyContainer()
				v.assignTarget(base, obj)
			}
			key := v.EmitConstInst(unquoteRString(v.text(v.field(n, "member"))))
			v.AssignVariable(v.CreateMemberCallVariable(obj, key), val)
		}
	}
}

func (v *rVisitor) callArgs(call *antlr4ast.Node) []ssa.Value {
	argsNode := v.field(call, "arguments")
	if argsNode == nil {
		return nil
	}
	var args []ssa.Value
	for _, c := range antlr4ast.NamedChildren(argsNode) {
		if c.Type(v.lang) == "argument" {
			args = append(args, v.eval(v.field(c, "value")))
		}
	}
	return args
}

func (v *rVisitor) evalCall(n *antlr4ast.Node) ssa.Value {
	return v.callWithArgs(n, v.callArgs(n))
}

func (v *rVisitor) callWithArgs(n *antlr4ast.Node, args []ssa.Value) ssa.Value {
	// Evaluating an argument (including a braced expression) can terminate
	// the block. EmitCall would then return a typed nil *ssa.Call.
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	fnNode := v.field(n, "function")
	name := v.text(fnNode)
	if name == "return" && v.Function != v.root {
		if len(args) == 0 {
			v.EmitReturn(nil)
		} else {
			v.EmitReturn([]ssa.Value{args[0]})
		}
		return v.EmitConstInstNil()
	}
	if name == "print" || name == "cat" {
		var last ssa.Value
		for _, arg := range args {
			last = antlr4ast.Call(v.FunctionBuilder, "println", []ssa.Value{arg})
		}
		if last == nil {
			last = antlr4ast.Call(v.FunctionBuilder, "println", nil)
		}
		return last
	}
	if name == "println" {
		return antlr4ast.Call(v.FunctionBuilder, "println", args)
	}
	target := v.eval(fnNode)
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	if target == nil {
		target = v.EmitUndefined(name)
	}
	return v.EmitCall(v.NewCall(target, args))
}

func (v *rVisitor) evalFunction(n *antlr4ast.Node, name string) ssa.Value {
	if name == "" || name == "anonymous" {
		name = "anonymous"
	}
	fn := v.NewFunc(name)
	prev := v.FunctionBuilder
	v.FunctionBuilder = v.PushFunction(fn)
	paramsNode := v.field(n, "parameters")
	if paramsNode != nil {
		for _, c := range antlr4ast.NamedChildren(paramsNode) {
			if c.Type(v.lang) != "parameter" {
				continue
			}
			pn := v.field(c, "name")
			if pn == nil {
				continue
			}
			v.NewParam(v.text(pn))
		}
	}
	// R implicitly returns the last expression. Without it, callers see a
	// null result even when a function returns its (modified) argument.
	body := v.field(n, "body")
	exprs := []*antlr4ast.Node{body}
	if body.Type(v.lang) == "braced_expression" {
		exprs = antlr4ast.ChildrenField(body, v.lang, "body")
	}
	for i, expr := range exprs {
		if v.IsBlockFinish() || v.IsStop() {
			break
		}
		if i+1 < len(exprs) {
			v.visitStmt(expr)
			continue
		}
		antlr4ast.WithRange(v.FunctionBuilder, expr, func() {
			last := v.eval(expr)
			if !v.IsBlockFinish() && last != nil {
				v.EmitReturn([]ssa.Value{last})
			}
		})
	}
	v.Finish()
	v.FunctionBuilder = v.PopFunction()
	v.FunctionBuilder = prev
	return fn
}

func (v *rVisitor) visitIf(n *antlr4ast.Node) {
	cond := v.field(n, "condition")
	cons := v.field(n, "consequence")
	alt := v.field(n, "alternative")
	ib := v.CreateIfBuilder()
	ib.SetCondition(func() ssa.Value {
		if c := v.eval(cond); c != nil {
			return c
		}
		return v.EmitConstInst(false)
	}, func() {
		v.visitBody(cons)
	})
	if alt != nil {
		ib.SetElse(func() {
			v.visitBody(alt)
		})
	}
	ib.Build()
}

func (v *rVisitor) visitWhile(n *antlr4ast.Node) {
	cond := v.field(n, "condition")
	body := v.field(n, "body")
	lb := v.CreateLoopBuilder()
	lb.SetCondition(func() ssa.Value {
		if c := v.eval(cond); c != nil {
			return c
		}
		return v.EmitConstInst(false)
	})
	lb.SetBody(func() { v.visitBody(body) })
	lb.Finish()
}

func (v *rVisitor) visitRepeat(n *antlr4ast.Node) {
	body := v.field(n, "body")
	lb := v.CreateLoopBuilder()
	lb.SetCondition(func() ssa.Value { return v.EmitConstInst(true) })
	lb.SetBody(func() { v.visitBody(body) })
	lb.Finish()
}

func (v *rVisitor) visitFor(n *antlr4ast.Node) {
	varNode := v.field(n, "variable")
	seqNode := v.field(n, "sequence")
	body := v.field(n, "body")
	name := v.text(varNode)
	lb := v.CreateLoopBuilder()
	if seqNode != nil && seqNode.Type(v.lang) == "binary_operator" && v.text(v.field(seqNode, "operator")) == ":" {
		start := v.eval(v.field(seqNode, "lhs"))
		end := v.eval(v.field(seqNode, "rhs"))
		if start == nil {
			start = v.EmitConstInst(int64(1))
		}
		if end == nil {
			end = v.EmitConstInst(int64(0))
		}
		lb.SetFirst(func() []ssa.Value {
			v.assignName(name, start)
			return nil
		})
		lb.SetCondition(func() ssa.Value {
			cur := v.ReadValue(name)
			if cur == nil {
				cur = v.EmitConstInstNil()
			}
			return v.EmitBinOp(ssa.OpLtEq, cur, end)
		})
		lb.SetBody(func() { v.visitBody(body) })
		lb.SetThird(func() []ssa.Value {
			cur := v.ReadValue(name)
			if cur == nil {
				cur = v.EmitConstInstNil()
			}
			v.assignName(name, v.EmitBinOp(ssa.OpAdd, cur, v.EmitConstInst(int64(1))))
			return nil
		})
		lb.Finish()
		return
	}
	lb.SetFirst(func() []ssa.Value {
		v.assignName(name, v.EmitConstInstNil())
		return nil
	})
	lb.SetCondition(func() ssa.Value { return v.EmitConstInst(true) })
	lb.SetBody(func() { v.visitBody(body) })
	lb.Finish()
}

func isRIdentifier(n *antlr4ast.Node, lang *antlr4ast.Language) bool {
	if n == nil {
		return false
	}
	t := n.Type(lang)
	return t == "identifier" || t == "ident"
}

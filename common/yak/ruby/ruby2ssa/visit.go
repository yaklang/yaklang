package ruby2ssa

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/antlr4ast"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (v *rubyVisitor) text(n *antlr4ast.Node) string {
	if n == nil {
		return ""
	}
	return n.Text(v.src)
}

func (v *rubyVisitor) field(n *antlr4ast.Node, name string) *antlr4ast.Node {
	if n == nil {
		return nil
	}
	return n.ChildByFieldName(name, v.lang)
}

func (v *rubyVisitor) visitRoot() {
	for _, c := range antlr4ast.NamedChildren(v.ast.Root) {
		v.visitStmt(c)
	}
}

func (v *rubyVisitor) visitStmt(n *antlr4ast.Node) {
	if n == nil || v.IsStop() || v.IsBlockFinish() {
		return
	}
	antlr4ast.WithRange(v.FunctionBuilder, n, func() {
		switch n.Type(v.lang) {
		case "other_line", "body_extension":
			return
		case "statement":
			for _, c := range antlr4ast.NamedChildren(n) {
				v.visitStmt(c)
			}
		case "method":
			v.visitMethod(n)
		case "class", "module":
			// Visit the class/module body; methods become visible in the file
			// scope for basic call resolution.
			if body := v.field(n, "body"); body != nil {
				v.visitBodyNodes(body)
			} else {
				for _, c := range antlr4ast.NamedChildren(n) {
					if c.Type(v.lang) == "body_statement" {
						v.visitBodyNodes(c)
					}
				}
			}
		case "body_statement", "then", "else", "do", "begin", "ensure":
			v.visitBodyNodes(n)
		default:
			v.eval(n)
		}
	})
}

func (v *rubyVisitor) visitBodyNodes(n *antlr4ast.Node) {
	if n == nil {
		return
	}
	for _, c := range antlr4ast.NamedChildren(n) {
		if c.Type(v.lang) == "comment" || c.Type(v.lang) == "end" {
			continue
		}
		v.visitStmt(c)
	}
}

func (v *rubyVisitor) visitIf(n *antlr4ast.Node) {
	cond := v.field(n, "condition")
	cons := v.field(n, "consequence")
	ib := v.CreateIfBuilder()
	ib.SetCondition(func() ssa.Value {
		return v.eval(cond)
	}, func() {
		v.visitStmt(cons)
	})
	for _, c := range antlr4ast.NamedChildren(n) {
		switch c.Type(v.lang) {
		case "elsif_branch":
			branch := c
			ib.SetElse(func() { v.visitIf(branch) })
		case "else_branch":
			branch := c
			ib.SetElse(func() { v.visitStmt(branch) })
		}
	}
	ib.Build()
}

func (v *rubyVisitor) eval(n *antlr4ast.Node) ssa.Value {
	if n == nil || v.IsStop() || v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	var val ssa.Value
	antlr4ast.WithRange(v.FunctionBuilder, n, func() {
		val = v.evalInner(n)
	})
	return val
}

func (v *rubyVisitor) evalInner(n *antlr4ast.Node) ssa.Value {
	typ := n.Type(v.lang)
	switch typ {
	case "program", "body_statement", "then", "else", "do", "begin", "ensure", "block", "do_block":
		v.visitBodyNodes(n)
		return v.EmitConstInstNil()
	case "assignment":
		return v.evalAssignment(n)
	case "operator_assignment":
		return v.evalOperatorAssignment(n)
	case "binary":
		return v.evalBinary(n)
	case "unary":
		return v.evalUnary(n)
	case "identifier":
		return v.readIdentifier(v.text(n))
	case "instance_variable", "global_variable", "class_variable", "constant":
		return v.readIdentifier(v.text(n))
	case "integer":
		return v.integerValue(v.text(n))
	case "float":
		return v.floatValue(v.text(n))
	case "string":
		return v.EmitConstInst(v.stringValue(n))
	case "simple_symbol":
		return v.EmitConstInst(strings.TrimPrefix(v.text(n), ":"))
	case "symbol":
		return v.EmitConstInst(strings.TrimPrefix(v.text(n), ":"))
	case "array":
		return v.evalArray(n)
	case "hash":
		return v.evalHash(n)
	case "pair":
		children := antlr4ast.NamedChildren(n)
		if len(children) >= 2 {
			return v.eval(children[len(children)-1])
		}
	case "call":
		return v.evalCall(n)
	case "element_reference":
		return v.evalElementReference(n)
	case "if":
		v.visitIf(n)
		return v.EmitConstInstNil()
	case "unless":
		return v.evalUnless(n)
	case "while", "until":
		v.visitWhile(n, typ == "until")
		return v.EmitConstInstNil()
	case "for":
		v.visitFor(n)
		return v.EmitConstInstNil()
	case "if_modifier":
		ib := v.CreateIfBuilder()
		ib.SetCondition(func() ssa.Value { return v.eval(v.field(n, "condition")) }, func() {
			v.visitStmt(v.field(n, "body"))
		})
		ib.Build()
		return v.EmitConstInstNil()
	case "unless_modifier":
		ib := v.CreateIfBuilder()
		ib.SetCondition(func() ssa.Value {
			c := v.eval(v.field(n, "condition"))
			if c == nil {
				c = v.EmitConstInstNil()
			}
			return v.EmitUnOp(ssa.OpNot, c)
		}, func() {
			v.visitStmt(v.field(n, "body"))
		})
		ib.Build()
		return v.EmitConstInstNil()
	case "return":
		return v.evalReturn(n)
	case "break":
		v.Break()
		return v.EmitConstInstNil()
	case "next", "redo", "retry":
		v.Continue()
		return v.EmitConstInstNil()
	case "true":
		return v.EmitConstInst(true)
	case "false":
		return v.EmitConstInst(false)
	case "nil":
		return v.EmitConstInstNil()
	case "parenthesized_statements":
		var last ssa.Value
		for _, c := range antlr4ast.NamedChildren(n) {
			last = v.eval(c)
		}
		if last == nil {
			return v.EmitConstInstNil()
		}
		return last
	}
	// Wrappers such as argument_list/parenthesized nodes evaluate their first
	// meaningful child.
	for _, c := range antlr4ast.NamedChildren(n) {
		t := c.Type(v.lang)
		if t == "comment" || t == "comma" {
			continue
		}
		return v.eval(c)
	}
	return v.EmitConstInstNil()
}

func (v *rubyVisitor) readIdentifier(name string) ssa.Value {
	if name == "" {
		return v.EmitConstInstNil()
	}
	if name == "true" {
		return v.EmitConstInst(true)
	}
	if name == "false" {
		return v.EmitConstInst(false)
	}
	if name == "nil" {
		return v.EmitConstInstNil()
	}
	if val := v.ReadValue(name); val != nil {
		return val
	}
	return v.EmitUndefined(name)
}

func (v *rubyVisitor) integerValue(text string) ssa.Value {
	cleaned := strings.ReplaceAll(text, "_", "")
	if n, err := strconv.ParseInt(cleaned, 0, 64); err == nil {
		return v.EmitConstInst(n)
	}
	if f, err := strconv.ParseFloat(cleaned, 64); err == nil {
		return v.EmitConstInst(f)
	}
	return v.EmitConstInst(text)
}

func (v *rubyVisitor) floatValue(text string) ssa.Value {
	cleaned := strings.ReplaceAll(text, "_", "")
	if f, err := strconv.ParseFloat(cleaned, 64); err == nil {
		return v.EmitConstInst(f)
	}
	return v.EmitConstInst(text)
}

func unquoteRubyEscape(seq string) string {
	if unquoted, err := strconv.Unquote(`"` + seq + `"`); err == nil {
		return unquoted
	}
	return seq
}

func (v *rubyVisitor) stringValue(n *antlr4ast.Node) string {
	if n != nil && n.ChildCount() == 0 {
		raw := v.text(n)
		if strings.HasPrefix(raw, "'") && strings.HasSuffix(raw, "'") && len(raw) >= 2 {
			inner := raw[1 : len(raw)-1]
			inner = strings.ReplaceAll(inner, "\\'", "'")
			inner = strings.ReplaceAll(inner, "\\\\", "\\")
			return inner
		}
		if unq, err := strconv.Unquote(raw); err == nil {
			return unq
		}
		return strings.Trim(raw, "\"'")
	}
	var b strings.Builder
	var walk func(*antlr4ast.Node)
	walk = func(cur *antlr4ast.Node) {
		if cur == nil {
			return
		}
		switch cur.Type(v.lang) {
		case "string_content":
			if cur.ChildCount() == 0 {
				b.WriteString(cur.Text(v.src))
				return
			}
			for i := 0; i < cur.ChildCount(); i++ {
				ch := cur.Child(i)
				if ch == nil {
					continue
				}
				if ch.Type(v.lang) == "escape_sequence" {
					b.WriteString(unquoteRubyEscape(ch.Text(v.src)))
				} else {
					b.WriteString(ch.Text(v.src))
				}
			}
		case "escape_sequence":
			writeRubyUnescaped(&b, cur.Text(v.src))
		case "interpolation":
			for _, ch := range antlr4ast.NamedChildren(cur) {
				if ch.Type(v.lang) == "identifier" || ch.Type(v.lang) == "instance_variable" ||
					ch.Type(v.lang) == "binary" || ch.Type(v.lang) == "call" || ch.Type(v.lang) == "integer" ||
					ch.Type(v.lang) == "float" || ch.Type(v.lang) == "string" {
					b.WriteString(rubyValueString(v.eval(ch)))
					return
				}
			}
		default:
			for _, ch := range antlr4ast.NamedChildren(cur) {
				walk(ch)
			}
		}
	}
	walk(n)
	return b.String()
}

func writeRubyUnescaped(b *strings.Builder, text string) {
	if unquoted, err := strconv.Unquote(`"` + text + `"`); err == nil {
		b.WriteString(unquoted)
		return
	}
	b.WriteString(text)
}

func rubyValueString(val ssa.Value) string {
	if val == nil {
		return ""
	}
	if c, ok := ssa.ToConstInst(val); ok && c != nil {
		switch raw := c.GetRawValue().(type) {
		case string:
			return raw
		case bool:
			if raw {
				return "true"
			}
			return "false"
		case int64:
			return strconv.FormatInt(raw, 10)
		case int:
			return strconv.Itoa(raw)
		case float64:
			return strconv.FormatFloat(raw, 'f', -1, 64)
		default:
			return fmt.Sprint(raw)
		}
	}
	return val.String()
}

func (v *rubyVisitor) evalAssignment(n *antlr4ast.Node) ssa.Value {
	left := v.field(n, "left")
	right := v.field(n, "right")
	val := v.eval(right)
	if val == nil {
		val = v.EmitConstInstNil()
	}
	v.assignTarget(left, val)
	return val
}

func (v *rubyVisitor) evalOperatorAssignment(n *antlr4ast.Node) ssa.Value {
	left := v.field(n, "left")
	op := strings.TrimSuffix(v.text(v.field(n, "operator")), "=")
	cur := v.eval(left)
	rhs := v.eval(v.field(n, "right"))
	if cur == nil {
		cur = v.EmitConstInstNil()
	}
	if rhs == nil {
		rhs = v.EmitConstInstNil()
	}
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
	v.assignTarget(left, val)
	return val
}

func (v *rubyVisitor) assignTarget(n *antlr4ast.Node, val ssa.Value) {
	if n == nil {
		return
	}
	if val == nil {
		val = v.EmitConstInstNil()
	}
	switch n.Type(v.lang) {
	case "identifier", "instance_variable", "global_variable", "class_variable", "constant":
		name := v.text(n)
		v.AssignVariable(v.CreateVariable(name), val)
		if fn, ok := ssa.ToFunction(val); ok && fn != nil {
			v.GetProgram().SetExportValue(name, fn)
		}
	case "element_reference":
		objNode := v.field(n, "object")
		obj := v.eval(objNode)
		var key ssa.Value
		for _, c := range antlr4ast.NamedChildren(n) {
			if c == objNode {
				continue
			}
			key = v.eval(c)
			break
		}
		if obj != nil && key != nil && !v.IsBlockFinish() {
			if _, known := ssa.ToMake(obj); known {
				v.AssignVariable(v.CreateMemberCallVariable(obj, key), val)
			} else {
				v.send(obj, "[]=", []ssa.Value{key, val})
			}
		}
	}
}

func (v *rubyVisitor) evalBinary(n *antlr4ast.Node) ssa.Value {
	op := v.text(v.field(n, "operator"))
	left := v.eval(v.field(n, "left"))
	right := v.eval(v.field(n, "right"))
	if left == nil {
		left = v.EmitConstInstNil()
	}
	if right == nil {
		right = v.EmitConstInstNil()
	}
	switch op {
	case "&&":
		return v.BuildShortCircuit(func() ssa.Value { return left }, func() ssa.Value { return right }, true)
	case "||":
		return v.BuildShortCircuit(func() ssa.Value { return left }, func() ssa.Value { return right }, false)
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
	}
	return v.EmitBinOp(ssa.OpAdd, left, right)
}

func (v *rubyVisitor) evalUnary(n *antlr4ast.Node) ssa.Value {
	op := v.text(v.field(n, "operator"))
	val := v.eval(v.field(n, "operand"))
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
	}
	return val
}

func (v *rubyVisitor) evalArray(n *antlr4ast.Node) ssa.Value {
	container := v.EmitEmptyContainer()
	idx := int64(0)
	for _, c := range antlr4ast.NamedChildren(n) {
		if c.Type(v.lang) == "comment" || c.Type(v.lang) == "comma" {
			continue
		}
		val := v.eval(c)
		if val == nil {
			val = v.EmitConstInstNil()
		}
		key := v.EmitConstInst(idx)
		v.AssignVariable(v.CreateMemberCallVariable(container, key), val)
		idx++
	}
	return container
}

func (v *rubyVisitor) evalHash(n *antlr4ast.Node) ssa.Value {
	container := v.EmitEmptyContainer()
	for _, c := range antlr4ast.NamedChildren(n) {
		if c.Type(v.lang) != "pair" {
			continue
		}
		var keyNode, valNode *antlr4ast.Node
		children := antlr4ast.NamedChildren(c)
		if len(children) >= 2 {
			keyNode = children[0]
			valNode = children[1]
		}
		var key ssa.Value
		if keyNode != nil {
			switch keyNode.Type(v.lang) {
			case "hash_key_symbol", "simple_symbol":
				key = v.EmitConstInst(strings.TrimSuffix(strings.TrimPrefix(v.text(keyNode), ":"), ":"))
			default:
				key = v.eval(keyNode)
			}
		}
		val := v.eval(valNode)
		if key == nil {
			key = v.EmitUndefined("key")
		}
		if val == nil {
			val = v.EmitConstInstNil()
		}
		v.AssignVariable(v.CreateMemberCallVariable(container, key), val)
	}
	return container
}

func (v *rubyVisitor) evalElementReference(n *antlr4ast.Node) ssa.Value {
	objNode := v.field(n, "object")
	obj := v.eval(objNode)
	var key ssa.Value
	for _, c := range antlr4ast.NamedChildren(n) {
		if c == objNode || c.Type(v.lang) == "comment" || c.Type(v.lang) == "comma" {
			continue
		}
		switch c.Type(v.lang) {
		case "simple_symbol", "symbol":
			key = v.EmitConstInst(strings.TrimPrefix(v.text(c), ":"))
		default:
			key = v.eval(c)
		}
		break
	}
	if obj == nil {
		obj = v.EmitUndefined("object")
	}
	if key == nil {
		key = v.EmitConstInstNil()
	}
	if _, known := ssa.ToMake(obj); known {
		return v.ReadMemberCallValue(obj, key)
	}
	return v.send(obj, "[]", []ssa.Value{key})
}

// Ruby dispatches methods (including [] and []=) at runtime. Creating a
// formal field for such a send would require every caller to have a static
// record with that field. Keep the receiver as an explicit dataflow input.
func (v *rubyVisitor) send(receiver ssa.Value, name string, args []ssa.Value) ssa.Value {
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	target := v.ReadMemberCallValueByName(receiver, name)
	if target == nil {
		target = v.EmitUndefined(name)
	}
	return v.EmitCallWithReceiver(v.NewCall(target, args), receiver)
}

func (v *rubyVisitor) argNodes(n *antlr4ast.Node) []ssa.Value {
	if n == nil {
		return nil
	}
	if n.Type(v.lang) == "argument_list" || n.Type(v.lang) == "argument_list_with_parens" || n.Type(v.lang) == "arguments" || n.Type(v.lang) == "bare_arguments" {
		var args []ssa.Value
		for _, c := range antlr4ast.NamedChildren(n) {
			if c.Type(v.lang) == "comment" || c.Type(v.lang) == "comma" {
				continue
			}
			args = append(args, v.eval(c))
		}
		return args
	}
	if n.Type(v.lang) == "call_arguments" {
		for _, c := range antlr4ast.NamedChildren(n) {
			return v.argNodes(c)
		}
		return nil
	}
	if false {
		var args []ssa.Value
		for _, c := range antlr4ast.NamedChildren(n) {
			if c.Type(v.lang) == "comment" || c.Type(v.lang) == "comma" {
				continue
			}
			args = append(args, v.eval(c))
		}
		return args
	}
	return []ssa.Value{v.eval(n)}
}

func (v *rubyVisitor) callArgs(call *antlr4ast.Node) []ssa.Value {
	var out []ssa.Value
	for _, c := range antlr4ast.NamedChildren(call) {
		switch c.Type(v.lang) {
		case "argument_list", "bare_arguments", "call_arguments":
			out = append(out, v.argNodes(c)...)
		}
	}
	return out
}

func (v *rubyVisitor) callBlock(call *antlr4ast.Node) *antlr4ast.Node {
	for _, c := range antlr4ast.NamedChildren(call) {
		if c.Type(v.lang) == "do_block" || c.Type(v.lang) == "block" {
			return c
		}
	}
	return nil
}

func (v *rubyVisitor) evalCall(n *antlr4ast.Node) ssa.Value {
	methodNode := v.field(n, "method")
	if methodNode == nil {
		methodNode = v.field(n, "command")
	}
	name := v.text(methodNode)
	recvNode := v.field(n, "receiver")
	args := v.callArgs(n)
	if name == "puts" || name == "print" || name == "p" || name == "println" {
		var last ssa.Value
		for _, arg := range args {
			last = antlr4ast.Call(v.FunctionBuilder, "println", []ssa.Value{arg})
		}
		if last == nil {
			last = antlr4ast.Call(v.FunctionBuilder, "println", nil)
		}
		return last
	}
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	var res ssa.Value
	if recvNode != nil {
		res = v.send(v.eval(recvNode), name, args)
	} else {
		res = antlr4ast.Call(v.FunctionBuilder, name, args)
	}
	if block := v.callBlock(n); block != nil {
		v.visitStmt(block)
	}
	return res
}

func (v *rubyVisitor) evalReturn(n *antlr4ast.Node) ssa.Value {
	var vals []ssa.Value
	for _, c := range antlr4ast.NamedChildren(n) {
		if c.Type(v.lang) == "argument_list" {
			vals = v.argNodes(c)
			break
		}
		vals = append(vals, v.eval(c))
	}
	if v.Function != v.root {
		v.EmitReturn(vals)
	}
	return v.EmitConstInstNil()
}

func (v *rubyVisitor) evalUnless(n *antlr4ast.Node) ssa.Value {
	cond := v.eval(v.field(n, "condition"))
	if cond == nil {
		cond = v.EmitConstInstNil()
	}
	ib := v.CreateIfBuilder()
	ib.SetCondition(func() ssa.Value { return v.EmitUnOp(ssa.OpNot, cond) }, func() {
		v.visitStmt(v.field(n, "consequence"))
	})
	for _, c := range antlr4ast.NamedChildren(n) {
		if c.Type(v.lang) == "else_branch" {
			branch := c
			ib.SetElse(func() { v.visitStmt(branch) })
		}
	}
	ib.Build()
	return v.EmitConstInstNil()
}

func (v *rubyVisitor) visitWhile(n *antlr4ast.Node, negate bool) {
	condNode := v.field(n, "condition")
	body := v.field(n, "body")
	lb := v.CreateLoopBuilder()
	lb.SetCondition(func() ssa.Value {
		c := v.eval(condNode)
		if c == nil {
			c = v.EmitConstInstNil()
		}
		if negate {
			return v.EmitUnOp(ssa.OpNot, c)
		}
		return c
	})
	lb.SetBody(func() { v.visitStmt(body) })
	lb.Finish()
}

func (v *rubyVisitor) visitFor(n *antlr4ast.Node) {
	pattern := v.field(n, "pattern")
	name := v.text(pattern)
	valueNode := v.field(n, "value")
	var iterable ssa.Value
	if valueNode != nil {
		// `in` wraps the actual iterable expression.
		var inner *antlr4ast.Node
		for _, c := range antlr4ast.NamedChildren(valueNode) {
			inner = c
			break
		}
		if inner != nil {
			iterable = v.eval(inner)
		}
	}
	lb := v.CreateLoopBuilder()
	lb.SetIterator(name, iterable)
	lb.SetBody(func() { v.visitStmt(v.field(n, "body")) })
	lb.Finish()
}

func (v *rubyVisitor) visitMethod(n *antlr4ast.Node) {
	nameNode := v.field(n, "name")
	name := v.text(nameNode)
	if name == "" {
		name = "anonymous"
	}
	fn := v.NewFunc(name)
	prev := v.FunctionBuilder
	v.FunctionBuilder = v.PushFunction(fn)
	if params := v.field(n, "parameters"); params != nil {
		v.addMethodParams(params)
	}
	if body := v.field(n, "body"); body != nil {
		v.visitBodyNodes(body)
	}
	v.Finish()
	v.FunctionBuilder = v.PopFunction()
	v.FunctionBuilder = prev
	if name != "" && name != "anonymous" {
		v.AssignVariable(v.CreateVariable(name), fn)
		v.GetProgram().SetExportValue(name, fn)
	}
}

func (v *rubyVisitor) addMethodParams(params *antlr4ast.Node) {
	for _, c := range antlr4ast.NamedChildren(params) {
		switch c.Type(v.lang) {
		case "identifier", "ident":
			v.NewParam(v.text(c))
		case "optional_parameter":
			if nm := v.field(c, "name"); nm != nil {
				v.NewParam(v.text(nm))
			}
		case "keyword_parameter":
			if nm := v.field(c, "name"); nm != nil {
				v.NewParam(v.text(nm))
			}
		case "rest_parameter", "splat_parameter", "hash_splat_parameter", "block_parameter":
			for _, ch := range antlr4ast.NamedChildren(c) {
				if ch.Type(v.lang) == "identifier" {
					v.NewParam(v.text(ch))
					break
				}
			}
		}
	}
}

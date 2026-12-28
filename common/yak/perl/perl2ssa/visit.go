package perl2ssa

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/antlr4ast"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (v *perlVisitor) text(n *antlr4ast.Node) string {
	if n == nil {
		return ""
	}
	return n.Text(v.src)
}

func (v *perlVisitor) field(n *antlr4ast.Node, name string) *antlr4ast.Node {
	if n == nil {
		return nil
	}
	return n.ChildByFieldName(name, v.lang)
}

func (v *perlVisitor) fieldExpr(n *antlr4ast.Node, name string) *antlr4ast.Node {
	return antlr4ast.FieldExpr(n, name)
}

func (v *perlVisitor) nilValue(val ssa.Value) ssa.Value {
	if val == nil {
		return v.EmitConstInstNil()
	}
	return val
}

func (v *perlVisitor) visitRoot() {
	for _, c := range antlr4ast.NamedChildren(v.ast.Root) {
		v.visitStmt(c)
	}
}

func (v *perlVisitor) visitStmt(n *antlr4ast.Node) {
	if n == nil || v.IsStop() || v.IsBlockFinish() {
		return
	}
	antlr4ast.WithRange(v.FunctionBuilder, n, func() {
		switch n.Type(v.lang) {
		case "other_statement", "import_statement":
			return
		case "statement":
			for _, c := range antlr4ast.NamedChildren(n) {
				v.visitStmt(c)
			}
		case "expression_statement":
			for _, c := range antlr4ast.NamedChildren(n) {
				if c.Type(v.lang) == "comment" {
					continue
				}
				v.eval(c)
			}
		case "subroutine_declaration_statement":
			v.visitSubroutine(n)
		default:
			v.eval(n)
		}
	})
}

func (v *perlVisitor) visitBlock(n *antlr4ast.Node) {
	if n == nil {
		return
	}
	for _, c := range antlr4ast.NamedChildren(n) {
		if c.Type(v.lang) == "comment" {
			continue
		}
		v.visitStmt(c)
	}
}

func (v *perlVisitor) eval(n *antlr4ast.Node) ssa.Value {
	if n == nil || v.IsStop() || v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	var val ssa.Value
	antlr4ast.WithRange(v.FunctionBuilder, n, func() { val = v.evalInner(n) })
	return v.nilValue(val)
}

func (v *perlVisitor) evalInner(n *antlr4ast.Node) ssa.Value {
	typ := n.Type(v.lang)
	switch typ {
	case "source_file", "block", "block_stmt":
		v.visitBlock(n)
		return v.EmitConstInstNil()
	case "expression_statement":
		for _, c := range antlr4ast.NamedChildren(n) {
			if c.Type(v.lang) != "comment" {
				return v.eval(c)
			}
		}
		return v.EmitConstInstNil()
	case "assignment_expression":
		return v.evalAssignment(n)
	case "variable_declaration":
		return v.evalVariableDeclaration(n)
	case "scalar", "array", "hash", "container_variable":
		return v.readVariable(v.text(n))
	case "number":
		return v.numberValue(v.text(n))
	case "string_literal", "interpolated_string_literal", "string":
		return v.EmitConstInst(v.stringValue(n))
	case "bareword", "autoquoted_bareword":
		txt := v.text(n)
		if typ == "autoquoted_bareword" {
			return v.EmitConstInst(txt)
		}
		switch strings.ToLower(txt) {
		case "true":
			return v.EmitConstInst(true)
		case "false":
			return v.EmitConstInst(false)
		}
		return v.readVariable(txt)
	case "binary_expression", "equality_expression", "relational_expression":
		return v.evalBinary(n)
	case "unary_expression":
		op := v.text(v.field(n, "operator"))
		val := v.eval(v.fieldExpr(n, "operand"))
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
	case "function_call_expression", "ambiguous_function_call_expression":
		return v.evalCall(n, typ == "ambiguous_function_call_expression")
	case "method_call_expression":
		return v.evalMethodCall(n)
	case "conditional_expression":
		return v.evalConditional(n)
	case "conditional_statement":
		v.visitConditionalStatement(n)
		return v.EmitConstInstNil()
	case "postfix_conditional_expression":
		return v.evalPostfixConditional(n)
	case "postfix_conditional_statement":
		v.visitPostfixConditional(n)
		return v.EmitConstInstNil()
	case "loop_statement":
		v.visitLoop(n)
		return v.EmitConstInstNil()
	case "cstyle_for_statement":
		v.visitCStyleFor(n)
		return v.EmitConstInstNil()
	case "for_statement":
		v.visitForStatement(n)
		return v.EmitConstInstNil()
	case "loopex_expression":
		v.visitLoopEx(n)
		return v.EmitConstInstNil()
	case "return_expression":
		return v.evalReturn(n)
	case "postinc_expression", "postdec_expression", "preinc_expression", "predec_expression":
		return v.evalIncDec(n, typ)
	case "list_expression":
		return v.evalList(n)
	case "array_element_expression", "hash_element_expression":
		obj, key := v.element(n)
		return v.ReadMemberCallValue(obj, key)
	case "anonymous_hash_expression":
		return v.evalAnonymousHash(n)
	case "anonymous_array_expression":
		return v.evalList(n)
	case "parenthesized_expression":
		for _, c := range antlr4ast.NamedChildren(n) {
			if c.Type(v.lang) != "comment" {
				return v.eval(c)
			}
		}
	case "comma":
		return v.EmitConstInstNil()
	}
	// Walk wrapper nodes transparently.
	for _, c := range antlr4ast.NamedChildren(n) {
		t := c.Type(v.lang)
		if t == "comment" || t == "comma" {
			continue
		}
		return v.eval(c)
	}
	return v.EmitConstInstNil()
}

// $x{key} and $x[index] address %x and @x respectively. In particular,
// local $ENV{key} localizes a hash entry; it does not declare a nil $ENV.
func (v *perlVisitor) element(n *antlr4ast.Node) (ssa.Value, ssa.Value) {
	base, index := n.Child(0), n.Child(1)
	sigil := "@"
	if n.Type(nil) == "hash_element_expression" {
		sigil = "%"
	}
	var name string
	switch base.Type(nil) {
	case "scalar":
		name = v.text(base)
	case "variable_declaration":
		if vars := v.collectVarNames(base); len(vars) == 1 {
			name = vars[0]
		}
	}
	var obj ssa.Value
	if strings.HasPrefix(name, "$") {
		container := sigil + name[1:]
		obj = v.PeekValue(container)
		if obj == nil || obj.GetType().GetTypeKind() == ssa.NullTypeKind {
			obj = v.EmitEmptyContainer()
			v.assignName(container, obj)
		}
	} else {
		obj = v.eval(base)
	}
	if sigil == "%" && index.Type(nil) == "bareword" {
		return obj, v.EmitConstInst(v.text(index))
	}
	return obj, v.eval(index)
}

func (v *perlVisitor) readVariable(name string) ssa.Value {
	if name == "" {
		return v.EmitConstInstNil()
	}
	if val := v.ReadValue(name); val != nil {
		return val
	}
	// Array and scalar element lookups use different sigils in Perl; try the
	// un-sigiled spelling only for simple reads if it exists.
	if len(name) > 1 {
		if val := v.ReadValue(name[1:]); val != nil {
			return val
		}
	}
	return v.EmitUndefined(name)
}

func (v *perlVisitor) numberValue(text string) ssa.Value {
	cleaned := strings.ReplaceAll(text, "_", "")
	if !strings.ContainsAny(cleaned, ".eE") {
		if n, err := strconv.ParseInt(cleaned, 0, 64); err == nil {
			return v.EmitConstInst(n)
		}
	}
	if f, err := strconv.ParseFloat(cleaned, 64); err == nil {
		return v.EmitConstInst(f)
	}
	return v.EmitConstInst(cleaned)
}

func perlUnescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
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
		case '$':
			b.WriteByte('$')
		case '@':
			b.WriteByte('@')
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func (v *perlVisitor) valueString(val ssa.Value) string {
	if val == nil {
		return ""
	}
	if c, ok := ssa.ToConstInst(val); ok && c != nil {
		switch raw := c.GetRawValue().(type) {
		case string:
			return raw
		case bool:
			if raw {
				return "1"
			}
			return ""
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

func (v *perlVisitor) stringValue(n *antlr4ast.Node) string {
	if n == nil {
		return ""
	}
	raw := v.text(n)
	if len(raw) >= 2 {
		quote := raw[0]
		if raw[len(raw)-1] == quote {
			inner := raw[1 : len(raw)-1]
			if quote == '\'' {
				return unescapePerlSingle(inner)
			}
			if quote == '"' {
				return v.interpolatePerlDouble(inner)
			}
		}
	}
	return raw
}

func unescapePerlSingle(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && (s[i+1] == '\\' || s[i+1] == '\'') {
			b.WriteByte(s[i+1])
			i++
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func (v *perlVisitor) interpolatePerlDouble(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		c := s[i]
		if c == '\\' && i+1 < len(s) {
			b.WriteString(perlUnescape(s[i : i+2]))
			i += 2
			continue
		}
		if c == '$' && i+1 < len(s) {
			j := i + 1
			if s[j] == '{' {
				if k := strings.IndexByte(s[j+1:], '}'); k >= 0 {
					name := s[j+1 : j+1+k]
					b.WriteString(v.valueString(v.readVariable("$" + name)))
					i = j + 1 + k + 1
					continue
				}
			}
			if isPerlIdentStart(s[j]) {
				k := j + 1
				for k < len(s) && isPerlIdentChar(s[k]) {
					k++
				}
				b.WriteString(v.valueString(v.readVariable("$" + s[j:k])))
				i = k
				continue
			}
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

func (v *perlVisitor) collectVarNames(n *antlr4ast.Node) []string {
	var names []string
	var walk func(*antlr4ast.Node)
	walk = func(cur *antlr4ast.Node) {
		if cur == nil {
			return
		}
		switch cur.Type(v.lang) {
		case "scalar", "array", "hash", "container_variable":
			names = append(names, v.text(cur))
		case "decl_var":
			children := antlr4ast.NamedChildren(cur)
			if len(children) == 0 {
				txt := v.text(cur)
				if txt != "" && (txt[0] == '$' || txt[0] == '@' || txt[0] == '%') {
					names = append(names, txt)
				}
			} else {
				for _, c := range children {
					walk(c)
				}
			}
		default:
			for _, c := range antlr4ast.NamedChildren(cur) {
				walk(c)
			}
		}
	}
	if n == nil {
		return names
	}
	// Avoid descending into the right side or initializer expressions.
	for _, f := range []string{"variable", "variables"} {
		for _, c := range antlr4ast.ChildrenField(n, v.lang, f) {
			walk(c)
		}
	}
	return names
}

func (v *perlVisitor) evalVariableDeclaration(n *antlr4ast.Node) ssa.Value {
	names := v.collectVarNames(n)
	var last ssa.Value = v.EmitConstInstNil()
	for _, name := range names {
		v.AssignVariable(v.CreateVariable(name), v.EmitConstInstNil())
		last = v.ReadValue(name)
	}
	if last == nil {
		last = v.EmitConstInstNil()
	}
	return last
}

func (v *perlVisitor) evalAssignment(n *antlr4ast.Node) ssa.Value {
	left := v.fieldExpr(n, "left")
	op := v.text(v.field(n, "operator"))
	right := v.fieldExpr(n, "right")
	if left == nil {
		return v.eval(right)
	}
	if op != "=" && op != "//=" {
		// Compound assignment: x += y / .= etc.
		baseOp := strings.TrimSuffix(op, "=")
		var rhs ssa.Value
		if op == "//=" {
			rhs = v.eval(right)
		} else {
			rhs = v.eval(right)
		}
		names := v.collectVarNames(left)
		if len(names) == 0 && (left.Type(v.lang) == "scalar" || left.Type(v.lang) == "array" || left.Type(v.lang) == "hash") {
			names = []string{v.text(left)}
		}
		var last ssa.Value = rhs
		for _, name := range names {
			cur := v.readVariable(name)
			switch baseOp {
			case "+":
				last = v.EmitBinOp(ssa.OpAdd, cur, rhs)
			case "-":
				last = v.EmitBinOp(ssa.OpSub, cur, rhs)
			case "*":
				last = v.EmitBinOp(ssa.OpMul, cur, rhs)
			case "/":
				last = v.EmitBinOp(ssa.OpDiv, cur, rhs)
			case ".":
				last = v.EmitBinOp(ssa.OpAdd, cur, rhs)
			case "x":
				last = v.EmitBinOp(ssa.OpMul, cur, rhs)
			default:
				last = rhs
			}
			v.assignName(name, last)
		}
		return last
	}
	var val ssa.Value
	if right != nil && right.Type(v.lang) == "list_expression" {
		vals := v.evalListValues(right)
		names := v.collectVarNames(left)
		for i, name := range names {
			var item ssa.Value = v.EmitConstInstNil()
			if i < len(vals) && vals[i] != nil {
				item = vals[i]
			}
			v.assignName(name, item)
		}
		if len(vals) > 0 {
			val = vals[0]
		} else {
			val = v.EmitConstInstNil()
		}
	} else {
		val = v.eval(right)
		names := v.collectVarNames(left)
		if len(names) == 0 && left != nil {
			switch left.Type(v.lang) {
			case "scalar", "array", "hash", "container_variable":
				names = []string{v.text(left)}
			case "array_element_expression", "hash_element_expression":
				obj, key := v.element(left)
				v.AssignVariable(v.CreateMemberCallVariable(obj, key), val)
			}
		}
		for _, name := range names {
			v.assignName(name, val)
		}
	}
	if val == nil {
		val = v.EmitConstInstNil()
	}
	return val
}

func (v *perlVisitor) assignName(name string, val ssa.Value) {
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

func (v *perlVisitor) evalListValues(n *antlr4ast.Node) []ssa.Value {
	var vals []ssa.Value
	for _, c := range antlr4ast.NamedChildren(n) {
		t := c.Type(v.lang)
		if t == "comma" || t == "comment" {
			continue
		}
		vals = append(vals, v.eval(c))
	}
	return vals
}

func (v *perlVisitor) evalList(n *antlr4ast.Node) ssa.Value {
	vals := v.evalListValues(n)
	if len(vals) == 1 {
		return vals[0]
	}
	container := v.EmitEmptyContainer()
	for i, val := range vals {
		if val == nil {
			val = v.EmitConstInstNil()
		}
		key := v.EmitConstInst(int64(i))
		v.AssignVariable(v.CreateMemberCallVariable(container, key), val)
	}
	return container
}

func (v *perlVisitor) evalAnonymousHash(n *antlr4ast.Node) ssa.Value {
	container := v.EmitEmptyContainer()
	var list *antlr4ast.Node
	for _, c := range antlr4ast.NamedChildren(n) {
		if c.Type(v.lang) == "list_expression" {
			list = c
			break
		}
	}
	if list == nil {
		return container
	}
	vals := v.evalListValues(list)
	for i := 0; i+1 < len(vals); i += 2 {
		key := v.nilValue(vals[i])
		val := v.nilValue(vals[i+1])
		v.AssignVariable(v.CreateMemberCallVariable(container, key), val)
	}
	return container
}

func (v *perlVisitor) opcode(op string) ssa.BinaryOpcode {
	switch op {
	case "+", ".":
		return ssa.OpAdd
	case "-":
		return ssa.OpSub
	case "*", "x":
		return ssa.OpMul
	case "/":
		return ssa.OpDiv
	case "%":
		return ssa.OpMod
	case "**":
		return ssa.OpPow
	case "==":
		return ssa.OpEq
	case "!=":
		return ssa.OpNotEq
	case "<":
		return ssa.OpLt
	case "<=":
		return ssa.OpLtEq
	case ">":
		return ssa.OpGt
	case ">=":
		return ssa.OpGtEq
	case "eq", "=~", "<=>":
		return ssa.OpEq
	case "ne", "!~":
		return ssa.OpNotEq
	case "lt":
		return ssa.OpLt
	case "le":
		return ssa.OpLtEq
	case "gt":
		return ssa.OpGt
	case "ge":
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
	case "&&", "and":
		return ssa.OpLogicAnd
	case "||", "or", "//":
		return ssa.OpLogicOr
	}
	return ssa.OpAdd
}

func (v *perlVisitor) evalBinary(n *antlr4ast.Node) ssa.Value {
	op := v.text(v.field(n, "operator"))
	leftNode := v.fieldExpr(n, "left")
	rightNode := v.fieldExpr(n, "right")
	left := v.eval(leftNode)
	if op == "&&" || op == "and" || op == "||" || op == "or" {
		isAnd := op == "&&" || op == "and"
		right := v.eval(rightNode)
		return v.BuildShortCircuit(func() ssa.Value { return left }, func() ssa.Value { return right }, isAnd)
	}
	right := v.eval(rightNode)
	if left == nil {
		left = v.EmitConstInstNil()
	}
	if right == nil {
		right = v.EmitConstInstNil()
	}
	return v.EmitBinOp(v.opcode(op), left, right)
}

func (v *perlVisitor) callArgs(n *antlr4ast.Node) []ssa.Value {
	args := v.field(n, "arguments")
	if args == nil {
		return nil
	}
	switch args.Type(v.lang) {
	case "list_expression":
		return v.evalListValues(args)
	default:
		return []ssa.Value{v.eval(args)}
	}
}

func (v *perlVisitor) evalCall(n *antlr4ast.Node, ambiguous bool) ssa.Value {
	fnNode := v.field(n, "function")
	name := v.text(fnNode)
	args := v.callArgs(n)
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	if name == "print" || name == "say" || name == "println" {
		if len(args) == 0 {
			if arg := v.field(n, "arguments"); arg != nil {
				args = []ssa.Value{v.eval(arg)}
			}
		}
		var last ssa.Value
		for _, arg := range args {
			last = antlr4ast.Call(v.FunctionBuilder, "println", []ssa.Value{arg})
		}
		if last == nil {
			last = antlr4ast.Call(v.FunctionBuilder, "println", nil)
		}
		return last
	}
	if name == "return" {
		if len(args) > 0 {
			v.EmitReturn([]ssa.Value{args[0]})
		} else {
			v.EmitReturn(nil)
		}
		return v.EmitConstInstNil()
	}
	if (name == "exit" || name == "die") && v.Function != v.root {
		if len(args) > 0 {
			v.EmitReturn([]ssa.Value{args[0]})
		}
		return v.EmitConstInstNil()
	}
	var target ssa.Value
	if fnNode != nil && (fnNode.Type(v.lang) == "function" || fnNode.Type(v.lang) == "bareword" || fnNode.Type(v.lang) == "bareword_ref") {
		target = v.readVariable(name)
	} else {
		target = v.eval(fnNode)
	}
	if target == nil {
		target = v.EmitUndefined(name)
	}
	if args == nil {
		args = []ssa.Value{}
	}
	return v.EmitCall(v.NewCall(target, args))
}

func (v *perlVisitor) evalMethodCall(n *antlr4ast.Node) ssa.Value {
	inv := v.eval(v.fieldExpr(n, "invocant"))
	method := v.text(v.fieldExpr(n, "method"))
	args := v.callArgs(n)
	if inv == nil {
		inv = v.EmitUndefined("invocant")
	}
	target := v.ReadMemberCallValue(inv, v.EmitConstInst(method))
	if target == nil {
		target = v.EmitUndefined(method)
	}
	if args == nil {
		args = []ssa.Value{}
	}
	return v.EmitCallWithReceiver(v.NewCall(target, args), inv)
}

func (v *perlVisitor) evalReturn(n *antlr4ast.Node) ssa.Value {
	var vals []ssa.Value
	for _, c := range antlr4ast.NamedChildren(n) {
		if c.Type(v.lang) == "comment" {
			continue
		}
		if c.Type(v.lang) == "list_expression" {
			vals = append(vals, v.evalListValues(c)...)
		} else {
			vals = append(vals, v.eval(c))
		}
	}
	if v.Function != v.root {
		v.EmitReturn(vals)
	}
	return v.EmitConstInstNil()
}

func (v *perlVisitor) evalConditional(n *antlr4ast.Node) ssa.Value {
	cond := v.fieldExpr(n, "condition")
	cons := v.fieldExpr(n, "consequent")
	alt := v.fieldExpr(n, "alternative")
	tmp := fmt.Sprintf("__cond_%d", n.StartByte())
	ib := v.CreateIfBuilder()
	ib.SetCondition(func() ssa.Value { return v.eval(cond) }, func() {
		v.assignName(tmp, v.eval(cons))
	})
	if alt != nil {
		ib.SetElse(func() {
			v.assignName(tmp, v.eval(alt))
		})
	}
	ib.Build()
	return v.readVariable(tmp)
}

func (v *perlVisitor) visitConditionalStatement(n *antlr4ast.Node) {
	cond := v.fieldExpr(n, "condition")
	block := v.field(n, "block")
	ib := v.CreateIfBuilder()
	ib.SetCondition(func() ssa.Value { return v.condition(n, cond) }, func() { v.visitBlock(block) })
	// elsif / else are named child nodes without unique fields.
	var elseFn func()
	for _, c := range antlr4ast.NamedChildren(n) {
		if c == cond || c == block {
			continue
		}
		switch c.Type(v.lang) {
		case "elsif":
			c := c
			ib.SetCondition(func() ssa.Value { return v.eval(v.fieldExpr(c, "condition")) }, func() {
				v.visitBlock(v.field(c, "block"))
			})
		case "else", "else_clause":
			c := c
			b := v.field(c, "block")
			if b == nil {
				b = c.Child(0)
			}
			elseFn = func() { v.visitBlock(b) }
		}
	}
	if elseFn != nil {
		ib.SetElse(elseFn)
	}
	ib.Build()
}

func (v *perlVisitor) evalPostfixConditional(n *antlr4ast.Node) ssa.Value {
	cond := v.fieldExpr(n, "condition")
	var body *antlr4ast.Node
	for _, c := range antlr4ast.NamedChildren(n) {
		if c == cond || c.Type(v.lang) == "comment" {
			continue
		}
		body = c
		break
	}
	if body == nil {
		return v.EmitConstInstNil()
	}
	tmp := fmt.Sprintf("__postcond_%d", n.StartByte())
	ib := v.CreateIfBuilder()
	ib.SetCondition(func() ssa.Value { return v.eval(cond) }, func() {
		v.assignName(tmp, v.eval(body))
	})
	ib.Build()
	return v.readVariable(tmp)
}

func (v *perlVisitor) visitPostfixConditional(n *antlr4ast.Node) {
	cond := v.fieldExpr(n, "condition")
	var body *antlr4ast.Node
	for _, c := range antlr4ast.NamedChildren(n) {
		if c == cond || c.Type(v.lang) == "comment" {
			continue
		}
		body = c
		break
	}
	if body == nil {
		return
	}
	ib := v.CreateIfBuilder()
	ib.SetCondition(func() ssa.Value { return v.condition(n, cond) }, func() { v.visitStmt(body) })
	ib.Build()
}

func (v *perlVisitor) condition(stmt, cond *antlr4ast.Node) ssa.Value {
	val := v.eval(cond)
	if v.text(v.field(stmt, "operator")) == "unless" {
		return v.EmitUnOp(ssa.OpNot, val)
	}
	return val
}

func (v *perlVisitor) visitLoop(n *antlr4ast.Node) {
	condNode := v.fieldExpr(n, "condition")
	block := v.field(n, "block")
	if condNode == nil {
		return
	}
	negate := strings.Contains(strings.ToLower(v.text(n)), "until")
	lb := v.CreateLoopBuilder()
	lb.SetCondition(func() ssa.Value {
		c := v.eval(condNode)
		if negate {
			return v.EmitUnOp(ssa.OpNot, c)
		}
		return c
	})
	lb.SetBody(func() { v.visitBlock(block) })
	lb.Finish()
}

func (v *perlVisitor) visitCStyleFor(n *antlr4ast.Node) {
	initNode := v.fieldExpr(n, "initialiser")
	condNode := v.fieldExpr(n, "condition")
	iterNode := v.fieldExpr(n, "iterator")
	block := v.field(n, "block")
	lb := v.CreateLoopBuilder()
	lb.SetFirst(func() []ssa.Value {
		if initNode != nil {
			v.eval(initNode)
		}
		return nil
	})
	lb.SetCondition(func() ssa.Value {
		if condNode == nil {
			return v.EmitConstInst(true)
		}
		return v.eval(condNode)
	})
	lb.SetBody(func() { v.visitBlock(block) })
	lb.SetThird(func() []ssa.Value {
		if iterNode != nil {
			v.eval(iterNode)
		}
		return nil
	})
	lb.Finish()
}

func (v *perlVisitor) visitForStatement(n *antlr4ast.Node) {
	varNode := v.field(n, "variable")
	name := v.text(varNode)
	listNode := v.field(n, "list")
	block := v.field(n, "block")
	lb := v.CreateLoopBuilder()
	rangeText := v.text(listNode)
	if listNode != nil && strings.Contains(rangeText, "..") {
		parts := strings.SplitN(rangeText, "..", 2)
		start := v.numberValue(strings.TrimSpace(parts[0]))
		end := v.numberValue(strings.TrimSpace(parts[1]))
		lb.SetFirst(func() []ssa.Value {
			v.assignName(name, start)
			return nil
		})
		lb.SetCondition(func() ssa.Value {
			cur := v.readVariable(name)
			return v.EmitBinOp(ssa.OpLtEq, cur, end)
		})
		lb.SetBody(func() { v.visitBlock(block) })
		lb.SetThird(func() []ssa.Value {
			cur := v.readVariable(name)
			v.assignName(name, v.EmitBinOp(ssa.OpAdd, cur, v.EmitConstInst(int64(1))))
			return nil
		})
		lb.Finish()
		return
	}
	iterable := v.eval(listNode)
	lb.SetIterator(name, iterable)
	lb.SetBody(func() { v.visitBlock(block) })
	lb.Finish()
}

func (v *perlVisitor) visitLoopEx(n *antlr4ast.Node) {
	kw := v.text(v.field(n, "loopex"))
	switch kw {
	case "last":
		v.Break()
	case "next":
		v.Continue()
	case "redo":
		v.Continue()
	}
}

func (v *perlVisitor) evalIncDec(n *antlr4ast.Node, typ string) ssa.Value {
	operand := v.fieldExpr(n, "operand")
	name := v.text(operand)
	cur := v.readVariable(name)
	one := v.EmitConstInst(int64(1))
	var val ssa.Value
	if strings.Contains(typ, "inc") {
		val = v.EmitBinOp(ssa.OpAdd, cur, one)
	} else {
		val = v.EmitBinOp(ssa.OpSub, cur, one)
	}
	v.assignName(name, val)
	if strings.HasPrefix(typ, "post") {
		return cur
	}
	return val
}

func (v *perlVisitor) unwrapStmt(n *antlr4ast.Node) *antlr4ast.Node {
	for n != nil && n.Type(v.lang) == "statement" {
		children := antlr4ast.NamedChildren(n)
		if len(children) == 0 {
			break
		}
		n = children[0]
	}
	return n
}

func (v *perlVisitor) extractSubParams(body *antlr4ast.Node) ([]string, *antlr4ast.Node) {
	if body == nil {
		return nil, nil
	}
	for _, rawStmt := range antlr4ast.NamedChildren(body) {
		stmt := v.unwrapStmt(rawStmt)
		if stmt == nil || stmt.Type(v.lang) != "expression_statement" {
			continue
		}
		var expr *antlr4ast.Node
		for _, c := range antlr4ast.NamedChildren(stmt) {
			if c.Type(v.lang) != "comment" {
				expr = c
				break
			}
		}
		if expr == nil || expr.Type(v.lang) != "assignment_expression" {
			continue
		}
		left := v.fieldExpr(expr, "left")
		right := v.fieldExpr(expr, "right")
		if left == nil || left.Type(v.lang) != "variable_declaration" || right == nil {
			continue
		}
		if v.text(right) != "@_" && !strings.Contains(v.text(right), "shift") {
			continue
		}
		names := v.collectVarNames(left)
		if len(names) > 0 {
			return names, rawStmt
		}
	}
	return nil, nil
}

func (v *perlVisitor) visitSubroutine(n *antlr4ast.Node) {
	name := v.text(v.field(n, "name"))
	if name == "" {
		name = "anonymous"
	}
	body := v.field(n, "body")
	params, paramStmt := v.extractSubParams(body)
	fn := v.NewFunc(name)
	prev := v.FunctionBuilder
	v.FunctionBuilder = v.PushFunction(fn)
	for _, p := range params {
		v.NewParam(p)
	}
	if body != nil {
		for _, c := range antlr4ast.NamedChildren(body) {
			if c == paramStmt || c.Type(v.lang) == "comment" {
				continue
			}
			v.visitStmt(c)
		}
	}
	v.Finish()
	v.FunctionBuilder = v.PopFunction()
	v.FunctionBuilder = prev
	if name != "" && name != "anonymous" {
		v.AssignVariable(v.CreateVariable(name), fn)
		v.GetProgram().SetExportValue(name, fn)
	}
}

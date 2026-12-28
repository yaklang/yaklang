package erlang2ssa

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/antlr4ast"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (v *erlangVisitor) text(n *antlr4ast.Node) string {
	if n == nil {
		return ""
	}
	return n.Text(v.src)
}

func (v *erlangVisitor) nilValue(val ssa.Value) ssa.Value {
	if val == nil {
		return v.EmitConstInstNil()
	}
	return val
}

func firstNamed(n *antlr4ast.Node) *antlr4ast.Node {
	for _, c := range antlr4ast.NamedChildren(n) {
		if c != nil {
			return c
		}
	}
	return nil
}

func childOfType(n *antlr4ast.Node, typ string) *antlr4ast.Node {
	for _, c := range antlr4ast.NamedChildren(n) {
		if c != nil && c.Type(nil) == typ {
			return c
		}
	}
	return nil
}

func isErlangWrapper(t string) bool {
	switch t {
	case "expr", "expr100", "expr150", "expr160", "expr200", "expr300", "expr400",
		"expr500", "expr600", "expr650", "expr700", "expr800", "expr_", "expr_max",
		"atomic", "pat_expr", "pat_expr200", "pat_expr300", "pat_expr400",
		"pat_expr500", "pat_expr600", "pat_expr650", "pat_expr700", "pat_expr800",
		"pat_expr_max":
		return true
	}
	return false
}

func unwrapErlang(n *antlr4ast.Node) *antlr4ast.Node {
	for n != nil && isErlangWrapper(n.Type(nil)) {
		cs := antlr4ast.NamedChildren(n)
		if len(cs) != 1 {
			break
		}
		n = cs[0]
	}
	return n
}

func (v *erlangVisitor) between(a, b *antlr4ast.Node) string {
	if a == nil || b == nil {
		return ""
	}
	start, end := a.EndByte(), b.StartByte()
	if start < 0 || end > len(v.src) || start >= end {
		return ""
	}
	return strings.TrimSpace(string(v.src[start:end]))
}

type signature struct {
	name  string
	arity int
}

func (v *erlangVisitor) visitRoot() {
	// One function_ contains all clauses for a name/arity pair. Reopening a
	// function after Finish would emit the next clause into a returned block.
	v.functions = make(map[signature]*ssa.Function)
	type declaration struct {
		fn   *ssa.Function
		node *antlr4ast.Node
	}
	var declarations []declaration
	for _, form := range antlr4ast.NamedChildren(v.ast.Root) {
		decl := childOfType(form, "function_")
		if decl == nil {
			continue
		}
		key := v.signature(decl)
		antlr4ast.WithRange(v.FunctionBuilder, decl, func() {
			fn := v.NewFunc(key.name)
			declarations = append(declarations, declaration{fn, decl})
			v.functions[key] = fn
			v.AssignVariable(v.CreateVariable(key.name), fn)
			v.GetProgram().SetExportValue(key.name, fn)
		})
	}
	for _, decl := range declarations {
		v.fillFunction(decl.fn, decl.node)
	}
}

func (v *erlangVisitor) signature(decl *antlr4ast.Node) signature {
	first := decl.Child(0)
	return signature{v.atomName(childOfType(first, "tok_atom")), len(v.patternList(childOfType(first, "clause_args")))}
}

func (v *erlangVisitor) patternList(n *antlr4ast.Node) []*antlr4ast.Node {
	if n == nil {
		return nil
	}
	switch n.Type(nil) {
	case "clause_args", "pat_argument_list":
		var out []*antlr4ast.Node
		for _, c := range antlr4ast.NamedChildren(n) {
			out = append(out, v.patternList(c)...)
		}
		return out
	case "pat_exprs":
		return antlr4ast.NamedChildren(n)
	case "pat_expr":
		return []*antlr4ast.Node{n}
	}
	if isErlangWrapper(n.Type(nil)) {
		return []*antlr4ast.Node{n}
	}
	return nil
}

func (v *erlangVisitor) clauseBodyExprs(body *antlr4ast.Node) []*antlr4ast.Node {
	if body == nil {
		return nil
	}
	if body.Type(nil) == "clause_body" {
		for _, c := range antlr4ast.NamedChildren(body) {
			if c.Type(nil) == "exprs" {
				return antlr4ast.NamedChildren(c)
			}
		}
		return nil
	}
	if body.Type(nil) == "exprs" {
		return antlr4ast.NamedChildren(body)
	}
	return []*antlr4ast.Node{body}
}

func (v *erlangVisitor) fillFunction(fn *ssa.Function, decl *antlr4ast.Node) {
	v.FunctionBuilder = v.PushFunction(fn)
	defer func() { v.FunctionBuilder = v.PopFunction() }()
	clauses := antlr4ast.NamedChildren(decl)
	var params []ssa.Value
	for i, p := range v.patternList(childOfType(clauses[0], "clause_args")) {
		name := fmt.Sprintf("$arg%d", i)
		if leaf := unwrapErlang(p); len(clauses) == 1 && leaf.Type(nil) == "tok_var" && v.text(leaf) != "_" {
			name = v.text(leaf)
		}
		params = append(params, v.NewParam(name))
	}
	if len(clauses) == 1 {
		v.emitClause(clauses[0], params)
	} else {
		branches := v.CreateIfBuilder()
		for i, clause := range clauses {
			body := func() { v.emitClause(clause, params) }
			if i == len(clauses)-1 {
				branches.SetElse(body)
			} else {
				branches.SetCondition(func() ssa.Value { return v.matchClause(clause, params) }, body)
			}
		}
		branches.Build()
	}
	v.Finish()
}

func (v *erlangVisitor) matchClause(clause *antlr4ast.Node, params []ssa.Value) ssa.Value {
	var condition ssa.Value
	and := func(test ssa.Value) {
		if condition == nil {
			condition = test
		} else {
			condition = v.EmitBinOp(ssa.OpLogicAnd, condition, test)
		}
	}
	for i, p := range v.patternList(childOfType(clause, "clause_args")) {
		if i >= len(params) {
			return v.EmitConstInst(false)
		}
		leaf := unwrapErlang(p)
		if leaf.Type(nil) == "tok_var" {
			v.assignPattern(leaf, params[i])
		} else {
			and(v.EmitBinOp(ssa.OpEq, params[i], v.eval(leaf)))
		}
	}
	if guard := childOfType(childOfType(clause, "clause_guard"), "guard_"); guard != nil {
		and(v.guardValue(guard))
	}
	if condition == nil {
		return v.EmitConstInst(true)
	}
	return condition
}

func (v *erlangVisitor) emitClause(clause *antlr4ast.Node, params []ssa.Value) {
	antlr4ast.WithRange(v.FunctionBuilder, clause, func() {
		for i, p := range v.patternList(childOfType(clause, "clause_args")) {
			if i < len(params) && v.text(p) != params[i].GetName() {
				v.assignPattern(p, params[i])
			}
		}
		var last ssa.Value
		for _, expr := range v.clauseBodyExprs(childOfType(clause, "clause_body")) {
			last = v.eval(expr)
		}
		v.EmitReturn([]ssa.Value{v.nilValue(last)})
	})
}

func (v *erlangVisitor) atomName(n *antlr4ast.Node) string {
	if n == nil {
		return ""
	}
	txt := v.text(n)
	switch n.Type(nil) {
	case "tok_atom", "atom":
		if len(txt) >= 2 && txt[0] == '\'' && txt[len(txt)-1] == '\'' {
			return strings.TrimSuffix(strings.TrimPrefix(txt, "'"), "'")
		}
		return txt
	}
	return txt
}

func (v *erlangVisitor) eval(n *antlr4ast.Node) ssa.Value {
	if n == nil || v.IsStop() || v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	n = unwrapErlang(n)
	var val ssa.Value
	antlr4ast.WithRange(v.FunctionBuilder, n, func() { val = v.evalInner(n) })
	return v.nilValue(val)
}

func (v *erlangVisitor) readVar(name string) ssa.Value {
	if name == "" || name == "_" {
		return v.EmitUndefined("_")
	}
	if val := v.ReadValue(name); val != nil {
		return val
	}
	return v.EmitUndefined(name)
}

func (v *erlangVisitor) evalInner(n *antlr4ast.Node) ssa.Value {
	typ := n.Type(nil)
	switch typ {
	case "forms":
		for _, c := range antlr4ast.NamedChildren(n) {
			v.eval(c)
		}
		return v.EmitConstInstNil()
	case "tok_integer":
		txt := strings.ReplaceAll(v.text(n), "_", "")
		if i, err := strconv.ParseInt(txt, 0, 64); err == nil {
			return v.EmitConstInst(i)
		}
		return v.EmitConstInst(v.text(n))
	case "tok_float":
		if f, err := strconv.ParseFloat(strings.ReplaceAll(v.text(n), "_", ""), 64); err == nil {
			return v.EmitConstInst(f)
		}
		return v.EmitConstInst(v.text(n))
	case "tok_string":
		txt := v.text(n)
		if unq, err := strconv.Unquote(txt); err == nil {
			return v.EmitConstInst(unq)
		}
		return v.EmitConstInst(txt)
	case "tok_char":
		txt := v.text(n)
		if strings.HasPrefix(txt, "$") && len(txt) == 2 {
			return v.EmitConstInst(int64(txt[1]))
		}
		return v.EmitConstInst(txt)
	case "tok_atom":
		name := v.atomName(n)
		switch name {
		case "true":
			return v.EmitConstInst(true)
		case "false":
			return v.EmitConstInst(false)
		case "undefined", "nil":
			return v.EmitConstInstNil()
		}
		return v.EmitConstInst(name)
	case "tok_var":
		return v.readVar(v.text(n))
	case "atomic":
		children := antlr4ast.NamedChildren(n)
		if len(children) > 1 {
			var b strings.Builder
			for _, c := range children {
				txt := v.text(c)
				if uq, err := strconv.Unquote(txt); err == nil {
					b.WriteString(uq)
				} else {
					b.WriteString(txt)
				}
			}
			return v.EmitConstInst(b.String())
		}
		if len(children) == 1 {
			return v.eval(children[0])
		}
	case "expr100":
		return v.evalMatch(n)
	case "expr150":
		return v.evalBinaryLevel(n, true)
	case "expr160":
		return v.evalBinaryLevel(n, true)
	case "expr200", "expr300", "expr400", "expr500":
		return v.evalBinaryLevel(n, false)
	case "expr600":
		return v.evalPrefix(n)
	case "expr800":
		children := antlr4ast.NamedChildren(n)
		if len(children) == 2 {
			mod := v.atomName(unwrapErlang(children[0]))
			fun := v.atomName(unwrapErlang(children[1]))
			if fn := v.ReadValue(mod + ":" + fun); fn != nil {
				return fn
			}
			return v.EmitUndefined(mod + ":" + fun)
		}
		if len(children) == 1 {
			return v.eval(children[0])
		}
	case "expr_max":
		children := antlr4ast.NamedChildren(n)
		if len(children) == 1 {
			c := children[0]
			if c.Type(nil) == "exprs" && strings.HasPrefix(strings.ToLower(strings.TrimSpace(v.text(n))), "begin") {
				var last ssa.Value = v.EmitConstInstNil()
				for _, e := range antlr4ast.NamedChildren(c) {
					last = v.eval(e)
				}
				return last
			}
			return v.eval(c)
		}
	case "function_call":
		return v.evalCall(n)
	case "case_expr":
		return v.evalCase(n)
	case "if_expr":
		return v.evalIfExpr(n)
	case "fun_expr":
		return v.evalAnonymousFun(n)
	case "list_":
		container := v.EmitEmptyContainer()
		idx := int64(1)
		for _, c := range v.listElements(n) {
			v.AssignVariable(v.CreateMemberCallVariable(container, v.EmitConstInst(idx)), v.nilValue(v.eval(c)))
			idx++
		}
		return container
	case "tuple_":
		container := v.EmitEmptyContainer()
		idx := int64(1)
		var elems []*antlr4ast.Node
		for _, c := range antlr4ast.NamedChildren(n) {
			if c.Type(nil) == "exprs" {
				elems = append(elems, antlr4ast.NamedChildren(c)...)
			} else {
				elems = append(elems, c)
			}
		}
		for _, e := range elems {
			v.AssignVariable(v.CreateMemberCallVariable(container, v.EmitConstInst(idx)), v.eval(e))
			idx++
		}
		return container
	case "exprs":
		var last ssa.Value = v.EmitConstInstNil()
		for _, c := range antlr4ast.NamedChildren(n) {
			last = v.eval(c)
		}
		return last
	case "parenthesized_expr", "expr":
		for _, c := range antlr4ast.NamedChildren(n) {
			return v.eval(c)
		}
	}
	for _, c := range antlr4ast.NamedChildren(n) {
		if c.Type(nil) == "comment" || c.Type(nil) == "comma" {
			continue
		}
		return v.eval(c)
	}
	return v.EmitConstInstNil()
}

func (v *erlangVisitor) evalMatch(n *antlr4ast.Node) ssa.Value {
	children := antlr4ast.NamedChildren(n)
	if len(children) == 0 {
		return v.EmitConstInstNil()
	}
	if len(children) == 1 {
		return v.eval(children[0])
	}
	var result ssa.Value = v.EmitConstInstNil()
	if len(children) == 2 {
		op := v.between(children[0], children[1])
		rhs := v.eval(children[1])
		if op == "=" {
			v.assignPattern(children[0], rhs)
		}
		return rhs
	}
	vals := make([]ssa.Value, len(children))
	for i, c := range children {
		vals[i] = v.eval(c)
	}
	for i := 0; i < len(children)-1; i++ {
		op := v.between(children[i], children[i+1])
		if op == "=" {
			v.assignPattern(children[i], vals[i+1])
		}
		result = vals[i+1]
	}
	return result
}

func isErlangOperatorNode(t string) bool {
	switch t {
	case "add_op", "mult_op", "comp_op", "list_op", "prefix_op":
		return true
	}
	return false
}

func (v *erlangVisitor) evalBinaryLevel(n *antlr4ast.Node, shortCircuit bool) ssa.Value {
	children := antlr4ast.NamedChildren(n)
	var operands []*antlr4ast.Node
	for _, c := range children {
		if c != nil && !isErlangOperatorNode(c.Type(nil)) {
			operands = append(operands, c)
		}
	}
	if len(operands) == 0 {
		return v.EmitConstInstNil()
	}
	if len(operands) == 1 {
		return v.eval(operands[0])
	}
	left := v.eval(operands[0])
	for i := 1; i < len(operands); i++ {
		op := v.between(operands[i-1], operands[i])
		if shortCircuit && (op == "andalso" || op == "and" || op == "or" || op == "orelse") {
			leftVal := left
			rightNode := operands[i]
			left = v.BuildShortCircuit(func() ssa.Value { return leftVal }, func() ssa.Value { return v.eval(rightNode) }, op == "andalso" || op == "and")
			continue
		}
		right := v.eval(operands[i])
		left = v.applyBinaryOp(op, left, right)
	}
	return left
}

func (v *erlangVisitor) applyBinaryOp(op string, left, right ssa.Value) ssa.Value {
	switch op {
	case "+":
		return v.EmitBinOp(ssa.OpAdd, left, right)
	case "-":
		return v.EmitBinOp(ssa.OpSub, left, right)
	case "*":
		return v.EmitBinOp(ssa.OpMul, left, right)
	case "/":
		return v.EmitBinOp(ssa.OpDiv, left, right)
	case "div":
		return v.EmitBinOp(ssa.OpDiv, left, right)
	case "rem":
		return v.EmitBinOp(ssa.OpMod, left, right)
	case "==", "=:=", "eq":
		return v.EmitBinOp(ssa.OpEq, left, right)
	case "/=", "=/=":
		return v.EmitBinOp(ssa.OpNotEq, left, right)
	case "<":
		return v.EmitBinOp(ssa.OpLt, left, right)
	case "=<", "<=":
		return v.EmitBinOp(ssa.OpLtEq, left, right)
	case ">":
		return v.EmitBinOp(ssa.OpGt, left, right)
	case ">=":
		return v.EmitBinOp(ssa.OpGtEq, left, right)
	case "++":
		return v.EmitBinOp(ssa.OpAdd, left, right)
	case "--":
		return v.EmitBinOp(ssa.OpSub, left, right)
	case "andalso", "and":
		return v.BuildShortCircuit(func() ssa.Value { return left }, func() ssa.Value { return right }, true)
	case "orelse", "or":
		return v.BuildShortCircuit(func() ssa.Value { return left }, func() ssa.Value { return right }, false)
	case "band":
		return v.EmitBinOp(ssa.OpAnd, left, right)
	case "bor":
		return v.EmitBinOp(ssa.OpOr, left, right)
	case "bxor":
		return v.EmitBinOp(ssa.OpXor, left, right)
	case "bsl":
		return v.EmitBinOp(ssa.OpShl, left, right)
	case "bsr":
		return v.EmitBinOp(ssa.OpShr, left, right)
	}
	return v.EmitBinOp(ssa.OpAdd, left, right)
}

func (v *erlangVisitor) evalPrefix(n *antlr4ast.Node) ssa.Value {
	children := antlr4ast.NamedChildren(n)
	if len(children) == 0 {
		return v.EmitConstInstNil()
	}
	if len(children) == 1 {
		return v.eval(children[0])
	}
	op := strings.TrimSpace(v.text(children[0]))
	val := v.nilValue(v.eval(children[1]))
	switch op {
	case "-", "neg":
		return v.EmitUnOp(ssa.OpNeg, val)
	case "not":
		return v.EmitUnOp(ssa.OpNot, val)
	case "bnot":
		return v.EmitUnOp(ssa.OpBitwiseNot, val)
	}
	return val
}

func (v *erlangVisitor) evalArgList(n *antlr4ast.Node) []ssa.Value {
	if n == nil {
		return nil
	}
	var out []ssa.Value
	for _, c := range antlr4ast.NamedChildren(n) {
		if c.Type(nil) == "exprs" {
			for _, e := range antlr4ast.NamedChildren(c) {
				out = append(out, v.eval(e))
			}
			continue
		}
		out = append(out, v.eval(c))
	}
	return out
}

func (v *erlangVisitor) evalCall(n *antlr4ast.Node) ssa.Value {
	children := antlr4ast.NamedChildren(n)
	if len(children) == 0 {
		return v.EmitConstInstNil()
	}
	fnExpr := children[0]
	args := v.evalArgList(childOfType(n, "argument_list"))

	// A qualified call is represented by expr800 with two operands.
	targetExpr := fnExpr
	if targetExpr != nil && targetExpr.Type(nil) == "expr800" {
		remote := antlr4ast.NamedChildren(targetExpr)
		if len(remote) == 2 {
			mod := v.atomName(unwrapErlang(remote[0]))
			fun := v.atomName(unwrapErlang(remote[1]))
			if mod == "io" && (fun == "format" || fun == "fwrite") {
				return v.emitIoFormat(args)
			}
			if fn := v.ReadValue(mod + ":" + fun); fn != nil {
				return v.EmitCall(v.NewCall(fn, args))
			}
			return v.EmitCall(v.NewCall(v.EmitUndefined(mod+":"+fun), args))
		}
	}
	fn := unwrapErlang(targetExpr)
	name := v.atomName(fn)
	if name == "" && fn != nil {
		name = v.text(fn)
	}
	if fn.Type(nil) == "tok_atom" {
		if local := v.functions[signature{name, len(args)}]; local != nil {
			return v.EmitCall(v.NewCall(local, args))
		}
	}
	if name == "println" || name == "print" {
		var last ssa.Value
		for _, arg := range args {
			last = antlr4ast.Call(v.FunctionBuilder, "println", []ssa.Value{arg})
		}
		if last == nil {
			last = antlr4ast.Call(v.FunctionBuilder, "println", nil)
		}
		return last
	}
	var target ssa.Value
	if fn != nil && (fn.Type(nil) == "tok_atom" || fn.Type(nil) == "tok_var" || fn.Type(nil) == "atom" || fn.Type(nil) == "var") {
		target = v.readVar(name)
	} else {
		target = v.eval(targetExpr)
	}
	if target == nil {
		target = v.EmitUndefined(name)
	}
	if args == nil {
		args = []ssa.Value{}
	}
	return v.EmitCall(v.NewCall(target, args))
}

func (v *erlangVisitor) emitIoFormat(args []ssa.Value) ssa.Value {
	if len(args) == 0 {
		return antlr4ast.Call(v.FunctionBuilder, "println", nil)
	}
	if len(args) >= 2 {
		return antlr4ast.Call(v.FunctionBuilder, "println", []ssa.Value{args[len(args)-1]})
	}
	return antlr4ast.Call(v.FunctionBuilder, "println", []ssa.Value{args[0]})
}

// Destructuring a formal tests one alternative, not a requirement on every
// caller. A ParameterMember would incorrectly require the tuple/list shape
// even when the caller passes a scalar and matches a different clause.
func (v *erlangVisitor) patternElement(val ssa.Value, idx int64, accessor string) ssa.Value {
	key := v.EmitConstInst(idx)
	if val.IsParameter() {
		return antlr4ast.Call(v.FunctionBuilder, accessor, []ssa.Value{key, val})
	}
	return v.ReadMemberCallValue(val, key)
}

func (v *erlangVisitor) assignPattern(pattern *antlr4ast.Node, val ssa.Value) {
	if pattern == nil {
		return
	}
	p := unwrapErlang(pattern)
	if p == nil {
		return
	}
	switch p.Type(nil) {
	case "tok_var", "var":
		name := v.text(p)
		if name != "_" {
			v.AssignVariable(v.CreateVariable(name), v.nilValue(val))
		}
	case "tuple_":
		idx := int64(1)
		var elems []*antlr4ast.Node
		for _, c := range antlr4ast.NamedChildren(p) {
			if c.Type(nil) == "exprs" {
				elems = append(elems, antlr4ast.NamedChildren(c)...)
			} else {
				elems = append(elems, c)
			}
		}
		for _, e := range elems {
			v.assignPattern(e, v.patternElement(v.nilValue(val), idx, "erlang:element"))
			idx++
		}
	case "list_":
		idx := int64(1)
		for _, e := range v.listElements(p) {
			v.assignPattern(e, v.patternElement(v.nilValue(val), idx, "lists:nth"))
			idx++
		}
	}
}

func (v *erlangVisitor) listElements(n *antlr4ast.Node) []*antlr4ast.Node {
	if n == nil {
		return nil
	}
	switch n.Type(nil) {
	case "list_", "tail":
		var out []*antlr4ast.Node
		for _, c := range antlr4ast.NamedChildren(n) {
			if c.Type(nil) == "tail" {
				out = append(out, v.listElements(c)...)
			} else {
				out = append(out, c)
			}
		}
		return out
	}
	return nil
}

func (v *erlangVisitor) evalCase(n *antlr4ast.Node) ssa.Value {
	var subjectNode, clausesNode *antlr4ast.Node
	for _, c := range antlr4ast.NamedChildren(n) {
		if c.Type(nil) == "cr_clauses" {
			clausesNode = c
		} else if subjectNode == nil {
			subjectNode = c
		}
	}
	subject := v.nilValue(v.eval(subjectNode))
	tmp := fmt.Sprintf("__case_%d", n.StartByte())
	v.AssignVariable(v.CreateLocalVariable(tmp), v.EmitConstInstNil())
	if clausesNode == nil {
		return v.EmitConstInstNil()
	}
	var clauses []*antlr4ast.Node
	for _, c := range antlr4ast.NamedChildren(clausesNode) {
		if c.Type(nil) == "cr_clause" {
			clauses = append(clauses, c)
		}
	}
	if len(clauses) == 0 {
		return v.EmitConstInstNil()
	}
	ib := v.CreateIfBuilder()
	for i, clause := range clauses {
		clause := clause
		last := i == len(clauses)-1
		var pat, body *antlr4ast.Node
		for _, c := range antlr4ast.NamedChildren(clause) {
			switch c.Type(nil) {
			case "clause_guard":
			case "clause_body":
				body = c
			default:
				if pat == nil {
					pat = c
				}
			}
		}
		cond := func() ssa.Value {
			if pat == nil {
				return v.EmitConstInst(true)
			}
			leaf := unwrapErlang(pat)
			if leaf != nil && leaf.Type(nil) == "tok_var" && v.text(leaf) == "_" {
				return v.EmitConstInst(true)
			}
			patVal := v.eval(pat)
			return v.EmitBinOp(ssa.OpEq, subject, patVal)
		}
		bodyFn := func() {
			v.assignPattern(pat, subject)
			var val ssa.Value = v.EmitConstInstNil()
			for _, expr := range v.clauseBodyExprs(body) {
				val = v.eval(expr)
			}
			v.AssignVariable(v.CreateVariable(tmp), v.nilValue(val))
		}
		if last {
			ib.SetElse(bodyFn)
		} else {
			ib.SetCondition(cond, bodyFn)
		}
	}
	ib.Build()
	return v.readVar(tmp)
}

func (v *erlangVisitor) guardValue(guard *antlr4ast.Node) ssa.Value {
	if guard == nil {
		return v.EmitConstInst(true)
	}
	var exprVal ssa.Value
	for _, c := range antlr4ast.NamedChildren(guard) {
		if c.Type(nil) == "exprs" {
			for _, e := range antlr4ast.NamedChildren(c) {
				exprVal = v.eval(e)
			}
		}
	}
	if exprVal == nil {
		exprVal = v.eval(firstNamed(guard))
	}
	return v.nilValue(exprVal)
}

func (v *erlangVisitor) evalIfExpr(n *antlr4ast.Node) ssa.Value {
	tmp := fmt.Sprintf("__ifexpr_%d", n.StartByte())
	v.AssignVariable(v.CreateLocalVariable(tmp), v.EmitConstInstNil())
	var clausesNode *antlr4ast.Node
	if c := childOfType(n, "if_clauses"); c != nil {
		clausesNode = c
	}
	if clausesNode == nil {
		return v.EmitConstInstNil()
	}
	var clauses []*antlr4ast.Node
	for _, c := range antlr4ast.NamedChildren(clausesNode) {
		if c.Type(nil) == "if_clause" {
			clauses = append(clauses, c)
		}
	}
	if len(clauses) == 0 {
		return v.EmitConstInstNil()
	}
	ib := v.CreateIfBuilder()
	for i, clause := range clauses {
		clause := clause
		last := i == len(clauses)-1
		guard := childOfType(clause, "guard_")
		body := childOfType(clause, "clause_body")
		cond := func() ssa.Value { return v.guardValue(guard) }
		bodyFn := func() {
			var val ssa.Value = v.EmitConstInstNil()
			for _, expr := range v.clauseBodyExprs(body) {
				val = v.eval(expr)
			}
			v.AssignVariable(v.CreateVariable(tmp), v.nilValue(val))
		}
		if last && guard != nil && strings.TrimSpace(v.text(guard)) == "true" {
			ib.SetElse(bodyFn)
		} else {
			ib.SetCondition(cond, bodyFn)
		}
	}
	ib.Build()
	return v.readVar(tmp)
}

func (v *erlangVisitor) evalAnonymousFun(n *antlr4ast.Node) ssa.Value {
	name := fmt.Sprintf("fun_%d", n.StartByte())
	fn := v.NewFunc(name)
	prev := v.FunctionBuilder
	v.FunctionBuilder = v.PushFunction(fn)
	var clause *antlr4ast.Node
	var find func(*antlr4ast.Node)
	find = func(x *antlr4ast.Node) {
		if x == nil || clause != nil {
			return
		}
		if x.Type(nil) == "fun_clause" {
			clause = x
			return
		}
		for _, c := range antlr4ast.NamedChildren(x) {
			find(c)
		}
	}
	find(n)
	if clause != nil {
		if args := childOfType(clause, "pat_argument_list"); args != nil {
			for _, p := range v.patternList(args) {
				leaf := unwrapErlang(p)
				if leaf != nil && leaf.Type(nil) == "tok_var" {
					v.NewParam(v.text(leaf))
				}
			}
		}
		var last ssa.Value = v.EmitConstInstNil()
		for _, expr := range v.clauseBodyExprs(childOfType(clause, "clause_body")) {
			last = v.eval(expr)
		}
		v.EmitReturn([]ssa.Value{v.nilValue(last)})
	}
	v.Finish()
	v.FunctionBuilder = v.PopFunction()
	v.FunctionBuilder = prev
	return fn
}

package fortran2ssa

import (
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/antlr4ast"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (v *fortranVisitor) text(n *antlr4ast.Node) string {
	if n == nil {
		return ""
	}
	if isFortranIdentifier(n, v.lang) {
		return strings.ToLower(n.Text(v.src))
	}
	return n.Text(v.src)
}

func (v *fortranVisitor) field(n *antlr4ast.Node, name string) *antlr4ast.Node {
	if n == nil {
		return nil
	}
	return n.ChildByFieldName(name, v.lang)
}

func (v *fortranVisitor) fieldExpr(n *antlr4ast.Node, name string) *antlr4ast.Node {
	return antlr4ast.FieldExpr(n, name)
}

func (v *fortranVisitor) nilValue(val ssa.Value) ssa.Value {
	if val == nil {
		return v.EmitConstInstNil()
	}
	return val
}

func (v *fortranVisitor) visitRoot() {
	v.funcs = map[*antlr4ast.Node]*ssa.Function{}
	v.filled = map[*antlr4ast.Node]bool{}
	// Predeclare all subroutine/function units so calls before definitions
	// still resolve to the function value.
	var collect func(*antlr4ast.Node)
	collect = func(n *antlr4ast.Node) {
		if n == nil {
			return
		}
		if n.Type(v.lang) == "subroutine" || n.Type(v.lang) == "function" {
			name := v.procName(n)
			if name != "" {
				if _, ok := v.funcs[n]; !ok {
					antlr4ast.WithRange(v.FunctionBuilder, n, func() {
						fn := v.NewFunc(name)
						v.funcs[n] = fn
						v.AssignVariable(v.CreateVariable(name), fn)
						v.GetProgram().SetExportValue(name, fn)
					})
				}
			}
		}
		for _, c := range antlr4ast.NamedChildren(n) {
			collect(c)
		}
	}
	collect(v.ast.Root)
	for _, c := range antlr4ast.NamedChildren(v.ast.Root) {
		v.visitStmt(c)
	}
}

func (v *fortranVisitor) procName(n *antlr4ast.Node) string {
	var stmt *antlr4ast.Node
	for _, c := range antlr4ast.NamedChildren(n) {
		t := c.Type(v.lang)
		if t == "subroutine_statement" || t == "function_statement" {
			stmt = c
			break
		}
	}
	if stmt == nil {
		return ""
	}
	if nm := v.field(stmt, "name"); nm != nil {
		return v.text(nm)
	}
	for _, c := range antlr4ast.NamedChildren(stmt) {
		if c.Type(v.lang) == "name" {
			return v.text(c)
		}
	}
	return ""
}

func (v *fortranVisitor) visitStmt(n *antlr4ast.Node) {
	if n == nil || v.IsStop() || v.IsBlockFinish() {
		return
	}
	antlr4ast.WithRange(v.FunctionBuilder, n, func() {
		v.visitStmtInner(n)
	})
}

func (v *fortranVisitor) visitStmtInner(n *antlr4ast.Node) {
	switch n.Type(v.lang) {
	case "program", "module", "internal_procedures":
		for _, c := range antlr4ast.NamedChildren(n) {
			t := c.Type(v.lang)
			if t == "program_statement" || t == "module_statement" || t == "end_program_statement" ||
				t == "end_module_statement" || t == "contains_statement" {
				continue
			}
			v.visitStmt(c)
		}
	case "subroutine", "function":
		v.fillProcedure(n)
	case "other_statement", "unmatched_end", "variable_declaration", "use_statement", "implicit_statement", "import_statement",
		"interface", "derived_type_definition", "module_procedure", "comment":
		// Declarations are handled lazily by reads/assignments.
	case "assignment_statement":
		left := v.fieldExpr(n, "left")
		right := v.eval(v.fieldExpr(n, "right"))
		if isFortranIdentifier(left, v.lang) {
			v.assignName(v.text(left), right)
		}
	case "pointer_assignment_statement":
		left := v.fieldExpr(n, "left")
		right := v.eval(v.fieldExpr(n, "right"))
		if isFortranIdentifier(left, v.lang) {
			v.assignName(v.text(left), right)
		}
	case "subroutine_call":
		v.evalSubroutineCall(n)
	case "print_statement":
		v.visitPrint(n)
	case "write_statement", "read_statement":
		v.visitWriteLike(n)
	case "if_statement":
		v.visitIf(n)
	case "do_loop":
		v.visitDoLoop(n)
	case "return_statement":
		// A return in a source fragment must not terminate the project builder.
		if v.Function != v.root {
			v.EmitReturn(nil)
		}
	case "call_statement":
		v.evalSubroutineCall(n)
	default:
		v.eval(n)
	}
}

func (v *fortranVisitor) assignName(name string, val ssa.Value) {
	if name == "" {
		return
	}
	if val == nil {
		val = v.EmitConstInstNil()
	}
	v.AssignVariable(v.CreateVariable(name), val)
}

func (v *fortranVisitor) visitBodyChildren(n *antlr4ast.Node, skip map[string]bool) {
	for _, c := range antlr4ast.NamedChildren(n) {
		t := c.Type(v.lang)
		if skip[t] {
			continue
		}
		v.visitStmt(c)
	}
}

func (v *fortranVisitor) fillProcedure(n *antlr4ast.Node) {
	if v.filled[n] {
		return
	}
	v.filled[n] = true
	fn := v.funcs[n]
	if fn == nil {
		name := v.procName(n)
		if name == "" {
			name = "anonymous"
		}
		fn = v.NewFunc(name)
		v.funcs[n] = fn
		v.AssignVariable(v.CreateVariable(name), fn)
		v.GetProgram().SetExportValue(name, fn)
	}
	prev := v.FunctionBuilder
	v.FunctionBuilder = v.PushFunction(fn)
	resultName := ""
	for _, c := range antlr4ast.NamedChildren(n) {
		t := c.Type(v.lang)
		if t == "subroutine_statement" || t == "function_statement" {
			if paramsNode := v.field(c, "parameters"); paramsNode != nil {
				for _, p := range antlr4ast.NamedChildren(paramsNode) {
					if isFortranIdentifier(p, v.lang) || p.Type(v.lang) == "keyword_argument" {
						name := v.text(p)
						if p.Type(v.lang) == "keyword_argument" {
							if pn := v.field(p, "name"); pn != nil {
								name = v.text(pn)
							}
						}
						v.NewParam(name)
					}
				}
			}
			for _, sub := range antlr4ast.NamedChildren(c) {
				if sub.Type(v.lang) == "function_result" {
					for _, r := range antlr4ast.NamedChildren(sub) {
						if isFortranIdentifier(r, v.lang) {
							resultName = v.text(r)
						}
					}
				}
			}
			continue
		}
		if t == "end_subroutine_statement" || t == "end_function_statement" ||
			t == "use_statement" || t == "implicit_statement" || t == "variable_declaration" ||
			t == "comment" {
			continue
		}
		v.visitStmt(c)
	}
	if !v.IsBlockFinish() {
		if n.Type(v.lang) == "function" {
			if resultName == "" {
				resultName = v.procName(n)
			}
			v.EmitReturn([]ssa.Value{v.readVar(resultName)})
		} else {
			v.EmitReturn(nil)
		}
	}
	v.Finish()
	v.FunctionBuilder = v.PopFunction()
	v.FunctionBuilder = prev
}

func (v *fortranVisitor) readVar(name string) ssa.Value {
	if name == "" {
		return v.EmitConstInstNil()
	}
	if val := v.ReadValue(name); val != nil {
		return val
	}
	return v.EmitUndefined(name)
}

func (v *fortranVisitor) eval(n *antlr4ast.Node) ssa.Value {
	if n == nil || v.IsStop() {
		return v.EmitConstInstNil()
	}
	var val ssa.Value
	antlr4ast.WithRange(v.FunctionBuilder, n, func() { val = v.evalInner(n) })
	return v.nilValue(val)
}

func (v *fortranVisitor) evalInner(n *antlr4ast.Node) ssa.Value {
	typ := n.Type(v.lang)
	switch typ {
	case "number_literal", "integer_literal", "real_literal":
		return v.numberValue(v.text(n))
	case "string_literal", "boz_literal_constant":
		return v.EmitConstInst(v.stringValue(n))
	case "identifier":
		return v.readVar(strings.TrimSpace(v.text(n)))
	case "true":
		return v.EmitConstInst(true)
	case "false":
		return v.EmitConstInst(false)
	case "boolean_literal":
		txt := strings.ToLower(v.text(n))
		return v.EmitConstInst(strings.Contains(txt, "true"))
	case "parenthesized_expression":
		for _, c := range antlr4ast.NamedChildren(n) {
			if c.Type(v.lang) != "comment" {
				return v.eval(c)
			}
		}
	case "math_expression":
		return v.evalMath(n)
	case "relational_expression":
		return v.evalRelational(n)
	case "logical_expression":
		return v.evalLogical(n)
	case "unary_expression":
		op := v.text(v.field(n, "operator"))
		arg := v.eval(v.fieldExpr(n, "argument"))
		switch op {
		case "-":
			return v.EmitUnOp(ssa.OpNeg, arg)
		case ".not.", "not":
			return v.EmitUnOp(ssa.OpNot, arg)
		}
		return arg
	case "subroutine_call":
		return v.evalSubroutineCall(n)
	case "call_expression", "function_call":
		return v.evalCall(n)
	case "call":
		return v.evalCall(n)
	}
	for _, c := range antlr4ast.NamedChildren(n) {
		if c.Type(v.lang) != "comment" {
			return v.eval(c)
		}
	}
	return v.EmitConstInstNil()
}

func (v *fortranVisitor) numberValue(text string) ssa.Value {
	cleaned := strings.TrimSpace(text)
	cleaned = strings.TrimSuffix(cleaned, "_dp")
	cleaned = strings.TrimSuffix(cleaned, "_8")
	if !strings.ContainsAny(cleaned, ".eEdD") {
		if i, err := strconv.ParseInt(cleaned, 0, 64); err == nil {
			return v.EmitConstInst(i)
		}
	}
	if f, err := strconv.ParseFloat(strings.ReplaceAll(cleaned, "d", "e"), 64); err == nil {
		return v.EmitConstInst(f)
	}
	return v.EmitConstInst(cleaned)
}

func (v *fortranVisitor) stringValue(n *antlr4ast.Node) string {
	txt := v.text(n)
	if len(txt) >= 2 && (txt[0] == '\'' || txt[0] == '"') {
		quote := txt[0]
		inner := txt[1:]
		if strings.HasSuffix(inner, string(quote)) {
			inner = inner[:len(inner)-1]
		}
		// Fortran doubles quotes inside a literal.
		inner = strings.ReplaceAll(inner, string([]byte{quote, quote}), string(quote))
		return inner
	}
	return txt
}

func (v *fortranVisitor) unwrapParen(n *antlr4ast.Node) *antlr4ast.Node {
	for n != nil && n.Type(v.lang) == "parenthesized_expression" {
		var inner *antlr4ast.Node
		for _, c := range antlr4ast.NamedChildren(n) {
			if c.Type(v.lang) != "comment" {
				inner = c
				break
			}
		}
		if inner == nil || inner == n {
			break
		}
		n = inner
	}
	return n
}

func (v *fortranVisitor) evalMath(n *antlr4ast.Node) ssa.Value {
	op := v.text(v.field(n, "operator"))
	left := v.eval(v.fieldExpr(n, "left"))
	right := v.eval(v.fieldExpr(n, "right"))
	// Unary forms may only carry a left operand.
	if v.fieldExpr(n, "right") == nil && v.fieldExpr(n, "left") != nil {
		if op == "-" {
			return v.EmitUnOp(ssa.OpNeg, left)
		}
		return left
	}
	if v.fieldExpr(n, "left") == nil && v.fieldExpr(n, "right") != nil {
		if op == "-" {
			return v.EmitUnOp(ssa.OpNeg, right)
		}
		return right
	}
	switch strings.ToLower(op) {
	case "+":
		return v.EmitBinOp(ssa.OpAdd, left, right)
	case "-":
		return v.EmitBinOp(ssa.OpSub, left, right)
	case "*":
		return v.EmitBinOp(ssa.OpMul, left, right)
	case "/":
		return v.EmitBinOp(ssa.OpDiv, left, right)
	case "**":
		return v.EmitBinOp(ssa.OpPow, left, right)
	}
	return v.EmitBinOp(ssa.OpAdd, left, right)
}

func (v *fortranVisitor) evalRelational(n *antlr4ast.Node) ssa.Value {
	op := strings.ToLower(strings.TrimSpace(v.text(v.field(n, "operator"))))
	left := v.eval(v.fieldExpr(n, "left"))
	right := v.eval(v.fieldExpr(n, "right"))
	switch op {
	case "==", ".eq.":
		return v.EmitBinOp(ssa.OpEq, left, right)
	case "/=", ".ne.":
		return v.EmitBinOp(ssa.OpNotEq, left, right)
	case "<", ".lt.":
		return v.EmitBinOp(ssa.OpLt, left, right)
	case "<=", ".le.":
		return v.EmitBinOp(ssa.OpLtEq, left, right)
	case ">", ".gt.":
		return v.EmitBinOp(ssa.OpGt, left, right)
	case ">=", ".ge.":
		return v.EmitBinOp(ssa.OpGtEq, left, right)
	}
	return v.EmitBinOp(ssa.OpEq, left, right)
}

func (v *fortranVisitor) evalLogical(n *antlr4ast.Node) ssa.Value {
	raw := strings.ToLower(v.text(n))
	if strings.HasPrefix(strings.TrimSpace(raw), ".not.") && v.fieldExpr(n, "right") == nil {
		var inner *antlr4ast.Node
		for _, c := range antlr4ast.NamedChildren(n) {
			if c.Type(v.lang) != "comment" {
				inner = c
				break
			}
		}
		return v.EmitUnOp(ssa.OpNot, v.eval(inner))
	}
	op := strings.ToLower(strings.TrimSpace(v.text(v.field(n, "operator"))))
	left := v.eval(v.fieldExpr(n, "left"))
	right := v.eval(v.fieldExpr(n, "right"))
	switch op {
	case ".and.", "and":
		return v.EmitBinOp(ssa.OpAnd, left, right)
	case ".or.", "or":
		return v.EmitBinOp(ssa.OpOr, left, right)
	case ".eqv.":
		return v.EmitBinOp(ssa.OpEq, left, right)
	case ".neqv.":
		return v.EmitBinOp(ssa.OpNotEq, left, right)
	}
	return v.EmitBinOp(ssa.OpAnd, left, right)
}

func (v *fortranVisitor) argList(n *antlr4ast.Node) []ssa.Value {
	if n == nil {
		return nil
	}
	var args []ssa.Value
	for _, c := range antlr4ast.NamedChildren(n) {
		if c.Type(v.lang) == "argument_list" || c.Type(v.lang) == "call_expression_arguments" {
			args = append(args, v.argList(c)...)
			continue
		}
		if c.Type(v.lang) == "ident" { // keyword, not the argument value
			continue
		}
		args = append(args, v.eval(c))
	}
	return args
}

func (v *fortranVisitor) evalSubroutineCall(n *antlr4ast.Node) ssa.Value {
	nameNode := v.fieldExpr(n, "sub_name")
	if nameNode == nil {
		nameNode = v.fieldExpr(n, "func_name")
	}
	if nameNode == nil {
		nameNode = v.fieldExpr(n, "subroutine")
	}
	if nameNode == nil {
		nameNode = v.fieldExpr(n, "function")
	}
	if nameNode == nil {
		for _, c := range antlr4ast.NamedChildren(n) {
			t := c.Type(v.lang)
			if isFortranIdentifier(c, v.lang) || t == "name" {
				nameNode = c
				break
			}
		}
	}
	name := v.text(nameNode)
	var argNode *antlr4ast.Node
	for _, c := range antlr4ast.NamedChildren(n) {
		if c.Type(v.lang) == "argument_list" {
			argNode = c
			break
		}
	}
	args := v.argList(argNode)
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
	if name == "mod" && len(args) == 2 {
		return v.EmitBinOp(ssa.OpMod, args[0], args[1])
	}
	if name == "" {
		return v.EmitConstInstNil()
	}
	target := v.readVar(name)
	if target == nil {
		target = v.EmitUndefined(name)
	}
	if args == nil {
		args = []ssa.Value{}
	}
	return v.EmitCall(v.NewCall(target, args))
}

func (v *fortranVisitor) evalCall(n *antlr4ast.Node) ssa.Value {
	// Function call in expression, e.g. trim(x) or a user function.
	var nameNode *antlr4ast.Node
	for _, c := range antlr4ast.NamedChildren(n) {
		t := c.Type(v.lang)
		if isFortranIdentifier(c, v.lang) || t == "name" || t == "intrinsic_call" {
			nameNode = c
			break
		}
	}
	name := v.text(nameNode)
	var args []ssa.Value
	for _, c := range antlr4ast.NamedChildren(n) {
		if c == nameNode {
			continue
		}
		if c.Type(v.lang) == "argument_list" {
			args = append(args, v.argList(c)...)
		} else if c.Type(v.lang) != "comment" && c.Type(v.lang) != "comma" {
			args = append(args, v.eval(c))
		}
	}
	if name == "" {
		return v.EmitConstInstNil()
	}
	if name == "mod" && len(args) == 2 {
		return v.EmitBinOp(ssa.OpMod, args[0], args[1])
	}
	if name == "abs" && len(args) == 1 {
		return v.EmitCall(v.NewCall(v.EmitUndefined(name), args))
	}
	target := v.readVar(name)
	if target == nil {
		target = v.EmitUndefined(name)
	}
	return v.EmitCall(v.NewCall(target, args))
}

func (v *fortranVisitor) visitPrint(n *antlr4ast.Node) {
	var items *antlr4ast.Node
	for _, c := range antlr4ast.NamedChildren(n) {
		if c.Type(v.lang) == "output_item_list" {
			items = c
			break
		}
	}
	if items != nil {
		any := false
		for _, c := range antlr4ast.NamedChildren(items) {
			if c.Type(v.lang) == "comment" {
				continue
			}
			val := v.eval(c)
			antlr4ast.Call(v.FunctionBuilder, "println", []ssa.Value{val})
			any = true
		}
		if any {
			return
		}
	}
	// Fallback: print any expression child not format_identifier.
	for _, c := range antlr4ast.NamedChildren(n) {
		t := c.Type(v.lang)
		if t == "format_identifier" || t == "output_item_list" || t == "comment" {
			continue
		}
		antlr4ast.Call(v.FunctionBuilder, "println", []ssa.Value{v.eval(c)})
		return
	}
	antlr4ast.Call(v.FunctionBuilder, "println", nil)
}

func (v *fortranVisitor) visitWriteLike(n *antlr4ast.Node) {
	// write(*,*) expr, ... -> treat trailing output items as println calls.
	var outList *antlr4ast.Node
	for _, c := range antlr4ast.NamedChildren(n) {
		if c.Type(v.lang) == "output_item_list" {
			outList = c
			break
		}
	}
	if outList != nil {
		for _, c := range antlr4ast.NamedChildren(outList) {
			antlr4ast.Call(v.FunctionBuilder, "println", []ssa.Value{v.eval(c)})
		}
		return
	}
	var last ssa.Value
	for _, c := range antlr4ast.NamedChildren(n) {
		t := c.Type(v.lang)
		if t == "format_identifier" || t == "control_edit_specifier" || t == "comment" {
			continue
		}
		last = v.eval(c)
	}
	if last != nil {
		antlr4ast.Call(v.FunctionBuilder, "println", []ssa.Value{last})
	}
}

func (v *fortranVisitor) visitIf(n *antlr4ast.Node) {
	ib := v.CreateIfBuilder()
	cond := v.fieldExpr(n, "condition")
	if cond == nil {
		for _, c := range antlr4ast.NamedChildren(n) {
			if c.Type(v.lang) == "parenthesized_expression" {
				cond = c
				break
			}
		}
	}
	var thenBody []*antlr4ast.Node
	var elseifNodes []*antlr4ast.Node
	var elseNode *antlr4ast.Node
	for _, c := range antlr4ast.NamedChildren(n) {
		t := c.Type(v.lang)
		if c == cond {
			continue
		}
		switch t {
		case "parenthesized_expression", "end_if_statement", "comment":
			continue
		case "elseif_clause":
			elseifNodes = append(elseifNodes, c)
		case "else_clause":
			elseNode = c
		default:
			if elseNode == nil && len(elseifNodes) == 0 {
				thenBody = append(thenBody, c)
			}
		}
	}
	ib.SetCondition(func() ssa.Value { return v.eval(v.unwrapParen(cond)) }, func() {
		for _, s := range thenBody {
			v.visitStmt(s)
		}
	})
	for _, clause := range elseifNodes {
		clause := clause
		ccond := v.fieldExpr(clause, "condition")
		if ccond == nil {
			for _, c := range antlr4ast.NamedChildren(clause) {
				if c.Type(v.lang) == "parenthesized_expression" {
					ccond = c
					break
				}
			}
		}
		var cbody []*antlr4ast.Node
		for _, c := range antlr4ast.NamedChildren(clause) {
			t := c.Type(v.lang)
			if c == ccond {
				continue
			}
			if t != "comment" && t != "elseif_clause" {
				cbody = append(cbody, c)
			}
		}
		ib.SetCondition(func() ssa.Value { return v.eval(v.unwrapParen(ccond)) }, func() {
			for _, s := range cbody {
				v.visitStmt(s)
			}
		})
	}
	if elseNode != nil {
		var body []*antlr4ast.Node
		for _, c := range antlr4ast.NamedChildren(elseNode) {
			if c.Type(v.lang) != "comment" {
				body = append(body, c)
			}
		}
		ib.SetElse(func() {
			for _, s := range body {
				v.visitStmt(s)
			}
		})
	}
	ib.Build()
}

func (v *fortranVisitor) visitDoLoop(n *antlr4ast.Node) {
	lb := v.CreateLoopBuilder()
	var doStmt *antlr4ast.Node
	var body []*antlr4ast.Node
	for _, c := range antlr4ast.NamedChildren(n) {
		t := c.Type(v.lang)
		if t == "do_statement" {
			doStmt = c
		} else if t != "end_do_loop_statement" && t != "comment" {
			body = append(body, c)
		}
	}
	var control *antlr4ast.Node
	var whileCond *antlr4ast.Node
	if doStmt != nil {
		for _, c := range antlr4ast.NamedChildren(doStmt) {
			switch c.Type(v.lang) {
			case "loop_control_expression":
				control = c
			case "while_statement":
				whileCond = c
			}
		}
	}
	if whileCond != nil {
		cond := v.fieldExpr(whileCond, "condition")
		if cond == nil {
			for _, c := range antlr4ast.NamedChildren(whileCond) {
				if c.Type(v.lang) == "parenthesized_expression" || c.Type(v.lang) == "binary_expression" ||
					c.Type(v.lang) == "relational_expression" || c.Type(v.lang) == "logical_expression" ||
					c.Type(v.lang) == "math_expression" || c.Type(v.lang) == "identifier" {
					cond = c
					break
				}
			}
		}
		lb.SetCondition(func() ssa.Value { return v.eval(v.unwrapParen(cond)) })
		lb.SetBody(func() {
			for _, s := range body {
				v.visitStmt(s)
			}
		})
		lb.Finish()
		return
	}
	if control != nil {
		ident := firstIdentifier(control, v.lang)
		if ident != nil {
			name := v.text(ident)
			var bounds []*antlr4ast.Node
			for _, c := range antlr4ast.NamedChildren(control) {
				if c != ident && c.Type(v.lang) != "comma" && c.Type(v.lang) != "comment" {
					bounds = append(bounds, c)
				}
			}
			if len(bounds) >= 1 {
				start := v.eval(bounds[0])
				end := start
				if len(bounds) >= 2 {
					end = v.eval(bounds[1])
				}
				var step ssa.Value = v.EmitConstInst(int64(1))
				if len(bounds) >= 3 {
					step = v.eval(bounds[2])
				}
				lb.SetFirst(func() []ssa.Value {
					v.assignName(name, start)
					return nil
				})
				lb.SetCondition(func() ssa.Value {
					cur := v.readVar(name)
					return v.EmitBinOp(ssa.OpLtEq, cur, end)
				})
				lb.SetBody(func() {
					for _, s := range body {
						v.visitStmt(s)
					}
				})
				lb.SetThird(func() []ssa.Value {
					cur := v.readVar(name)
					v.assignName(name, v.EmitBinOp(ssa.OpAdd, cur, step))
					return nil
				})
				lb.Finish()
				return
			}
		}
	}
	lb.SetCondition(func() ssa.Value { return v.EmitConstInst(true) })
	lb.SetBody(func() {
		for _, s := range body {
			v.visitStmt(s)
		}
	})
	lb.Finish()
}

func firstIdentifier(n *antlr4ast.Node, lang *antlr4ast.Language) *antlr4ast.Node {
	for _, c := range antlr4ast.NamedChildren(n) {
		if isFortranIdentifier(c, lang) {
			return c
		}
	}
	return nil
}

func isFortranIdentifier(n *antlr4ast.Node, lang *antlr4ast.Language) bool {
	if n == nil {
		return false
	}
	t := n.Type(lang)
	return t == "identifier" || t == "ident"
}

package fortran2ssa

import (
	"strconv"
	"strings"

	antlr "github.com/yaklang/antlr/v4"
	fortranparser "github.com/yaklang/yaklang/common/yak/fortran/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type fortranVisitor struct {
	*ssa.FunctionBuilder
	root       *ssa.Function
	ast        fortranparser.ITranslation_unitContext
	funcs      map[antlr.ParserRuleContext]*ssa.Function
	filled     map[antlr.ParserRuleContext]bool
	resultName string
}

func (v *fortranVisitor) nilValue(val ssa.Value) ssa.Value {
	if val == nil {
		return v.EmitConstInstNil()
	}
	return val
}

func fortranName(ctx antlr.ParserRuleContext) string {
	if ctx == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(ctx.GetText()))
}

func (v *fortranVisitor) childContexts(ctx antlr.ParserRuleContext) []antlr.ParserRuleContext {
	if ctx == nil {
		return nil
	}
	var out []antlr.ParserRuleContext
	for _, child := range ctx.GetChildren() {
		if pc, ok := child.(antlr.ParserRuleContext); ok {
			out = append(out, pc)
		}
	}
	return out
}

func (v *fortranVisitor) assignName(name string, val ssa.Value) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return
	}
	v.AssignVariable(v.CreateVariable(name), v.nilValue(val))
}

func (v *fortranVisitor) readVar(name string) ssa.Value {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return v.EmitConstInstNil()
	}
	if val := v.ReadValue(name); val != nil {
		return val
	}
	return v.EmitUndefined(name)
}

func (v *fortranVisitor) callRuntime(name string, args []ssa.Value) ssa.Value {
	if args == nil {
		args = []ssa.Value{}
	}
	target := v.ReadValue(name)
	if target == nil {
		target = v.EmitUndefined(name)
	}
	return v.EmitCall(v.NewCall(target, args))
}

func (v *fortranVisitor) visitRoot() {
	v.funcs = make(map[antlr.ParserRuleContext]*ssa.Function)
	v.filled = make(map[antlr.ParserRuleContext]bool)
	if v.ast == nil {
		return
	}
	var predeclare func(antlr.ParserRuleContext)
	predeclare = func(ctx antlr.ParserRuleContext) {
		if ctx == nil {
			return
		}
		switch n := ctx.(type) {
		case *fortranparser.SubroutineContext:
			v.predeclareProcedure(n, n.Subroutine_statement())
			return
		case *fortranparser.FunctionContext:
			v.predeclareProcedure(n, n.Function_statement())
			return
		}
		for _, child := range v.childContexts(ctx) {
			predeclare(child)
		}
	}
	predeclare(v.ast.(antlr.ParserRuleContext))
	for _, child := range v.childContexts(v.ast.(antlr.ParserRuleContext)) {
		v.visitTopContext(child)
	}
}

func (v *fortranVisitor) predeclareProcedure(ctx antlr.ParserRuleContext, stmt antlr.ParserRuleContext) *ssa.Function {
	if ctx == nil || stmt == nil {
		return nil
	}
	if fn := v.funcs[ctx]; fn != nil {
		return fn
	}
	name := ""
	switch s := stmt.(type) {
	case *fortranparser.Subroutine_statementContext:
		if s.GetName() != nil {
			name = fortranName(s.GetName().(antlr.ParserRuleContext))
		}
	case *fortranparser.Function_statementContext:
		if s.GetName() != nil {
			name = fortranName(s.GetName().(antlr.ParserRuleContext))
		}
	}
	if name == "" {
		name = "anonymous"
	}
	v.SetRange(stmt)
	fn := v.NewFunc(name)
	v.funcs[ctx] = fn
	if name != "anonymous" {
		v.assignName(name, fn)
		v.GetProgram().SetExportValue(name, fn)
	}
	return fn
}

func (v *fortranVisitor) visitTopContext(ctx antlr.ParserRuleContext) {
	if ctx == nil || v.IsStop() || v.IsBlockFinish() {
		return
	}
	switch n := ctx.(type) {
	case *fortranparser.ProgramContext:
		for _, child := range v.childContexts(n) {
			v.visitTopContext(child)
		}
	case *fortranparser.ModuleContext:
		for _, child := range v.childContexts(n) {
			v.visitTopContext(child)
		}
	case *fortranparser.SubroutineContext:
		v.fillProcedure(n, n.Subroutine_statement())
	case *fortranparser.FunctionContext:
		v.fillProcedure(n, n.Function_statement())
	case *fortranparser.StatementContext:
		v.visitStmt(n)
	default:
		// Labeled alternatives are concrete contexts embedding StatementContext.
		if st, ok := ctx.(fortranparser.IStatementContext); ok {
			v.visitStmt(st)
		}
	}
}

func (v *fortranVisitor) fillProcedure(ctx antlr.ParserRuleContext, stmt antlr.ParserRuleContext) {
	if ctx == nil || v.filled[ctx] {
		return
	}
	v.filled[ctx] = true
	fn := v.predeclareProcedure(ctx, stmt)
	if fn == nil {
		return
	}
	prev := v.FunctionBuilder
	v.FunctionBuilder = v.PushFunction(fn)

	var params antlr.ParserRuleContext
	v.resultName = ""
	switch s := stmt.(type) {
	case *fortranparser.Subroutine_statementContext:
		if s.Parameters() != nil {
			params, _ = s.Parameters().(antlr.ParserRuleContext)
		}
	case *fortranparser.Function_statementContext:
		if s.Parameters() != nil {
			params, _ = s.Parameters().(antlr.ParserRuleContext)
		}
		v.resultName = fortranName(s.GetName())
		if result := s.Function_result(); result != nil && result.Ident() != nil {
			v.resultName = fortranName(result.Ident())
		}
		// Both arms may assign the first value. Declare the result in the
		// parent scope so the join binds a phi rather than the function itself.
		v.assignName(v.resultName, v.EmitValueOnlyDeclare(v.resultName))
	}
	if params != nil {
		for _, child := range v.childContexts(params) {
			switch p := child.(type) {
			case *fortranparser.IdentContext:
				v.NewParam(fortranName(p))
			case *fortranparser.Keyword_argumentContext:
				if p.GetName() != nil {
					v.NewParam(fortranName(p.GetName().(antlr.ParserRuleContext)))
				}
			}
		}
	}

	var stmts []fortranparser.IStatementContext
	switch n := ctx.(type) {
	case *fortranparser.SubroutineContext:
		stmts = n.AllStatement()
	case *fortranparser.FunctionContext:
		stmts = n.AllStatement()
	}
	for _, st := range stmts {
		if v.IsBlockFinish() || v.IsStop() {
			break
		}
		v.visitStmt(st)
	}
	if !v.IsBlockFinish() {
		v.returnProcedure()
	}
	v.Finish()
	v.resultName = ""
	v.FunctionBuilder = prev
}

func (v *fortranVisitor) returnProcedure() {
	if v.resultName == "" {
		v.EmitReturn(nil)
		return
	}
	v.EmitReturn([]ssa.Value{v.readVar(v.resultName)})
}

func (v *fortranVisitor) visitStmt(stmt fortranparser.IStatementContext) ssa.Value {
	if stmt == nil || v.IsStop() || v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	ctx, ok := stmt.(antlr.ParserRuleContext)
	if !ok || ctx == nil {
		return v.EmitConstInstNil()
	}
	v.SetRange(ctx)
	switch n := ctx.(type) {
	case *fortranparser.Assignment_statementContext:
		right := v.eval(n.GetRight())
		if n.GetLeft() != nil {
			v.assignName(fortranName(n.GetLeft().(antlr.ParserRuleContext)), right)
		}
		return v.nilValue(right)
	case *fortranparser.Derived_declarationContext:
		for _, id := range n.GetNames() {
			name := fortranName(id)
			if val := v.PeekValueInThisFunction(name); val != nil && val.IsParameter() {
				continue
			}
			v.assignName(name, v.EmitMakeBuildWithType(ssa.NewMapType(ssa.CreateStringType(), ssa.CreateAnyType()), nil, nil))
		}
		return v.EmitConstInstNil()
	case *fortranparser.Component_assignmentContext:
		right := v.eval(n.GetRight())
		obj, key := v.component(n.GetTarget())
		if obj != nil && key != nil {
			v.AssignVariable(v.CreateMemberCallVariable(obj, key), right)
		}
		return v.nilValue(right)
	case *fortranparser.Pointer_assignment_statementContext:
		right := v.eval(n.GetRight())
		if n.GetLeft() != nil {
			v.assignName(fortranName(n.GetLeft().(antlr.ParserRuleContext)), right)
		}
		return v.nilValue(right)
	case *fortranparser.Print_statementContext:
		return v.visitPrint(n)
	case *fortranparser.Write_statementContext:
		return v.visitWriteLike(n.Output_item_list())
	case *fortranparser.Read_statementContext:
		return v.visitRead(n)
	case *fortranparser.Call_statementContext:
		return v.evalCallStatement(n)
	case *fortranparser.Return_statementContext:
		if v.Function != v.root {
			v.returnProcedure()
		}
		return v.EmitConstInstNil()
	case *fortranparser.Select_case_statementContext:
		v.visitSelectCase(n)
		return v.EmitConstInstNil()
	case *fortranparser.If_statementContext:
		return v.visitIf(n)
	case *fortranparser.Do_loopContext:
		return v.visitDoLoop(n)
	case *fortranparser.Initialized_declaration_statementContext:
		for _, raw := range n.AllInit_decl_item() {
			item, ok := raw.(*fortranparser.Init_decl_itemContext)
			if !ok || item == nil || item.GetValue() == nil || item.GetName() == nil {
				continue
			}
			nameCtx, _ := item.GetName().(antlr.ParserRuleContext)
			val := v.eval(item.GetValue())
			v.assignName(fortranName(nameCtx), val)
		}
		return v.EmitConstInstNil()
	case *fortranparser.Contains_statementContext, *fortranparser.Use_statementContext,
		*fortranparser.Implicit_statementContext, *fortranparser.Variable_declarationContext,
		*fortranparser.Other_statementContext:
		return v.EmitConstInstNil()
	}
	return v.EmitConstInstNil()
}

func (v *fortranVisitor) visitPrint(n *fortranparser.Print_statementContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	var last ssa.Value
	if n.Output_item_list() != nil {
		if items, ok := n.Output_item_list().(*fortranparser.Output_item_listContext); ok && items != nil {
			for _, expr := range items.AllExpression() {
				last = v.callRuntime("println", []ssa.Value{v.eval(expr)})
			}
		}
	}
	if last == nil {
		last = v.callRuntime("println", nil)
	}
	return last
}

func (v *fortranVisitor) visitRead(n *fortranparser.Read_statementContext) ssa.Value {
	if n == nil || n.Output_item_list() == nil {
		return v.EmitConstInstNil()
	}
	items, ok := n.Output_item_list().(*fortranparser.Output_item_listContext)
	if !ok || items == nil {
		return v.EmitConstInstNil()
	}
	input := v.EmitUndefined("read")
	for _, expr := range items.AllExpression() {
		if ident, ok := expr.(*fortranparser.IdentifierContext); ok && ident != nil {
			v.assignName(fortranName(ident), input)
		}
	}
	return v.EmitConstInstNil()
}

func (v *fortranVisitor) visitWriteLike(raw interface{}) ssa.Value {
	if raw == nil {
		return v.EmitConstInstNil()
	}
	items, ok := raw.(*fortranparser.Output_item_listContext)
	if !ok || items == nil {
		return v.EmitConstInstNil()
	}
	var last ssa.Value
	for _, expr := range items.AllExpression() {
		last = v.callRuntime("println", []ssa.Value{v.eval(expr)})
	}
	if last == nil {
		last = v.EmitConstInstNil()
	}
	return last
}

func (v *fortranVisitor) component(ref fortranparser.IComponent_refContext) (ssa.Value, ssa.Value) {
	if ref == nil || ref.GetBase() == nil || len(ref.GetMembers()) == 0 {
		return nil, nil
	}
	obj := v.readVar(fortranName(ref.GetBase()))
	members := ref.GetMembers()
	for _, id := range members[:len(members)-1] {
		obj = v.nilValue(v.ReadMemberCallValue(obj, v.EmitConstInst(fortranName(id))))
	}
	return obj, v.EmitConstInst(fortranName(members[len(members)-1]))
}

func (v *fortranVisitor) visitSelectCase(n *fortranparser.Select_case_statementContext) {
	sw := v.BuildSwitch()
	sw.AutoBreak, sw.MatchLabels = true, true
	sw.BuildCondition(func() ssa.Value { return v.eval(n.GetSelector()) })
	body := func(c fortranparser.ICase_clauseContext) {
		for _, stmt := range c.AllStatement() {
			v.visitStmt(stmt)
		}
	}
	var cases []fortranparser.ICase_clauseContext
	for _, c := range n.AllCase_clause() {
		if c.DEFAULT() != nil {
			sw.BuildDefault(func() { body(c) })
		} else {
			cases = append(cases, c)
		}
	}
	sw.BuildCaseSize(len(cases))
	sw.SetCase(func(i int) []ssa.Value {
		var labels []ssa.Value
		for _, expr := range cases[i].GetLabels() {
			labels = append(labels, v.nilValue(v.eval(expr)))
		}
		return labels
	})
	sw.BuildBody(func(i int) { body(cases[i]) })
	sw.Finish()
}

func (v *fortranVisitor) visitIf(n *fortranparser.If_statementContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	ib := v.CreateIfBuilder()
	ib.SetCondition(func() ssa.Value {
		return v.nilValue(v.eval(n.GetCondition()))
	}, func() {
		for _, st := range n.AllStatement() {
			v.visitStmt(st)
		}
	})
	for _, raw := range n.AllElseif_clause() {
		e, ok := raw.(*fortranparser.Elseif_clauseContext)
		if !ok || e == nil {
			continue
		}
		clause := e
		ib.SetCondition(func() ssa.Value {
			return v.nilValue(v.eval(clause.GetCondition()))
		}, func() {
			for _, st := range clause.AllStatement() {
				v.visitStmt(st)
			}
		})
	}
	if n.Else_clause() != nil {
		if ec, ok := n.Else_clause().(*fortranparser.Else_clauseContext); ok && ec != nil {
			ib.SetElse(func() {
				for _, st := range ec.AllStatement() {
					v.visitStmt(st)
				}
			})
		}
	}
	ib.Build()
	return v.EmitConstInstNil()
}

func (v *fortranVisitor) visitDoLoop(n *fortranparser.Do_loopContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	lb := v.CreateLoopBuilder()
	body := func() {
		for _, st := range n.AllStatement() {
			v.visitStmt(st)
		}
	}
	doStmt, _ := n.Do_statement().(*fortranparser.Do_statementContext)
	if doStmt != nil && doStmt.While_statement() != nil {
		if ws, ok := doStmt.While_statement().(*fortranparser.While_statementContext); ok && ws != nil {
			cond := ws.GetCondition()
			lb.SetCondition(func() ssa.Value { return v.nilValue(v.eval(cond)) })
			lb.SetBody(body)
			lb.Finish()
			return v.EmitConstInstNil()
		}
	}
	if doStmt != nil && doStmt.Loop_control_expression() != nil {
		if lc, ok := doStmt.Loop_control_expression().(*fortranparser.Loop_control_expressionContext); ok && lc != nil {
			name := ""
			if lc.Ident() != nil {
				name = fortranName(lc.Ident().(antlr.ParserRuleContext))
			}
			exprs := lc.AllExpression()
			if name != "" && len(exprs) >= 1 {
				startVal := v.nilValue(v.eval(exprs[0]))
				endVal := startVal
				if len(exprs) >= 2 {
					endVal = v.nilValue(v.eval(exprs[1]))
				}
				stepVal := ssa.Value(v.EmitConstInst(int64(1)))
				if len(exprs) >= 3 {
					stepVal = v.nilValue(v.eval(exprs[2]))
				}
				negativeStep := false
				if len(exprs) >= 3 {
					stepText := strings.TrimSpace(exprs[2].GetText())
					negativeStep = strings.HasPrefix(stepText, "-")
				}
				lb.SetFirst(func() []ssa.Value {
					v.assignName(name, startVal)
					return nil
				})
				lb.SetCondition(func() ssa.Value {
					if negativeStep {
						return v.EmitBinOp(ssa.OpGtEq, v.readVar(name), endVal)
					}
					return v.EmitBinOp(ssa.OpLtEq, v.readVar(name), endVal)
				})
				lb.SetBody(body)
				lb.SetThird(func() []ssa.Value {
					v.assignName(name, v.EmitBinOp(ssa.OpAdd, v.readVar(name), stepVal))
					return nil
				})
				lb.Finish()
				return v.EmitConstInstNil()
			}
		}
	}
	lb.SetCondition(func() ssa.Value { return v.EmitConstInst(true) })
	lb.SetBody(body)
	lb.Finish()
	return v.EmitConstInstNil()
}

func (v *fortranVisitor) numberValue(raw string) ssa.Value {
	cleaned := strings.ToLower(strings.TrimSpace(raw))
	if i := strings.IndexByte(cleaned, '_'); i > 0 {
		cleaned = cleaned[:i]
	}
	if !strings.ContainsAny(cleaned, ".ed") {
		if i, err := strconv.ParseInt(cleaned, 0, 64); err == nil {
			return v.EmitConstInst(i)
		}
	}
	if f, err := strconv.ParseFloat(strings.ReplaceAll(cleaned, "d", "e"), 64); err == nil {
		return v.EmitConstInst(f)
	}
	return v.EmitConstInst(cleaned)
}

func (v *fortranVisitor) stringValue(raw string) string {
	txt := strings.TrimSpace(raw)
	if len(txt) >= 2 {
		quote := txt[0]
		if quote == '\'' || quote == '"' {
			inner := txt[1:]
			if strings.HasSuffix(inner, string(quote)) {
				inner = inner[:len(inner)-1]
			}
			inner = strings.ReplaceAll(inner, string([]byte{quote, quote}), string(quote))
			return inner
		}
	}
	return txt
}

func (v *fortranVisitor) evalArgs(list fortranparser.IArgument_listContext) []ssa.Value {
	if list == nil {
		return nil
	}
	al, ok := list.(*fortranparser.Argument_listContext)
	if !ok || al == nil {
		return nil
	}
	var args []ssa.Value
	for _, expr := range al.AllExpression() {
		args = append(args, v.nilValue(v.eval(expr)))
	}
	return args
}

func (v *fortranVisitor) evalCall(name string, args []ssa.Value) ssa.Value {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return v.EmitConstInstNil()
	}
	if name == "println" || name == "print" {
		var last ssa.Value
		for _, arg := range args {
			last = v.callRuntime("println", []ssa.Value{arg})
		}
		if last == nil {
			last = v.callRuntime("println", nil)
		}
		return last
	}
	if name == "mod" && len(args) == 2 {
		return v.EmitBinOp(ssa.OpMod, args[0], args[1])
	}
	// A procedure can call a sibling even though a function result of the
	// same name is a local variable, not a closure over the outer scope.
	if fn, ok := ssa.ToFunction(v.GetProgram().GetExportValue(name)); ok {
		return v.EmitCall(v.NewCall(fn, args))
	}
	return v.EmitCall(v.NewCall(v.readVar(name), args))
}

func (v *fortranVisitor) evalCallStatement(n *fortranparser.Call_statementContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	name := ""
	if n.GetSub_name() != nil {
		name = fortranName(n.GetSub_name().(antlr.ParserRuleContext))
	}
	args := v.evalArgs(n.GetArguments())
	return v.evalCall(name, args)
}

func (v *fortranVisitor) eval(ctx interface{}) ssa.Value {
	if ctx == nil || v.IsStop() {
		return v.EmitConstInstNil()
	}
	pc, ok := ctx.(antlr.ParserRuleContext)
	if !ok || pc == nil {
		return v.EmitConstInstNil()
	}
	v.SetRange(pc)
	switch n := pc.(type) {
	case *fortranparser.Number_literalContext:
		return v.numberValue(n.GetText())
	case *fortranparser.String_literalContext:
		return v.EmitConstInst(v.stringValue(n.GetText()))
	case *fortranparser.Boolean_literalContext:
		return v.EmitConstInst(strings.Contains(strings.ToLower(n.GetText()), "true"))
	case *fortranparser.IdentifierContext:
		return v.readVar(n.GetText())
	case *fortranparser.Component_expressionContext:
		obj, key := v.component(n.Component_ref())
		if obj != nil && key != nil {
			return v.nilValue(v.ReadMemberCallValue(obj, key))
		}
	case *fortranparser.Paren_expressionContext:
		if n.Parenthesized_expression() != nil {
			if pe, ok := n.Parenthesized_expression().(*fortranparser.Parenthesized_expressionContext); ok && pe != nil {
				return v.eval(pe.Expression())
			}
		}
		return v.EmitConstInstNil()
	case *fortranparser.Math_expressionContext:
		op := ""
		if tok := n.GetOperator(); tok != nil {
			op = strings.ToLower(strings.TrimSpace(tok.GetText()))
		}
		left := v.eval(n.GetLeft())
		right := v.eval(n.GetRight())
		if n.GetLeft() == nil {
			if op == "-" {
				return v.EmitUnOp(ssa.OpNeg, v.nilValue(right))
			}
			return v.nilValue(right)
		}
		if n.GetRight() == nil {
			if op == "-" {
				return v.EmitUnOp(ssa.OpNeg, v.nilValue(left))
			}
			return v.nilValue(left)
		}
		switch op {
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
	case *fortranparser.Relational_expressionContext:
		op := ""
		if tok := n.GetOperator(); tok != nil {
			op = strings.ToLower(strings.TrimSpace(tok.GetText()))
		}
		left := v.nilValue(v.eval(n.GetLeft()))
		right := v.nilValue(v.eval(n.GetRight()))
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
	case *fortranparser.Logical_expressionContext:
		op := ""
		if tok := n.GetOperator(); tok != nil {
			op = strings.ToLower(strings.TrimSpace(tok.GetText()))
		}
		left := v.nilValue(v.eval(n.GetLeft()))
		right := v.nilValue(v.eval(n.GetRight()))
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
	case *fortranparser.Unary_expressionContext:
		op := ""
		if tok := n.GetOperator(); tok != nil {
			op = strings.ToLower(strings.TrimSpace(tok.GetText()))
		}
		arg := v.nilValue(v.eval(n.GetArgument()))
		switch op {
		case "-":
			return v.EmitUnOp(ssa.OpNeg, arg)
		case ".not.", "not":
			return v.EmitUnOp(ssa.OpNot, arg)
		}
		return arg
	case *fortranparser.Function_callContext:
		name := ""
		if n.GetFunc_name() != nil {
			name = fortranName(n.GetFunc_name().(antlr.ParserRuleContext))
		}
		args := v.evalArgs(n.GetArguments())
		return v.evalCall(name, args)
	case *fortranparser.ExpressionContext:
		for _, child := range v.childContexts(n) {
			return v.eval(child)
		}
	}
	return v.EmitConstInstNil()
}

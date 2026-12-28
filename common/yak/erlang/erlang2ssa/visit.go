package erlang2ssa

import (
	"fmt"
	"strconv"
	"strings"

	antlr "github.com/yaklang/antlr/v4"
	erlangparser "github.com/yaklang/yaklang/common/yak/erlang/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type signature struct {
	name  string
	arity int
}

type erlangVisitor struct {
	*ssa.FunctionBuilder
	ast       erlangparser.IFormsContext
	functions map[signature]*ssa.Function
}

func (v *erlangVisitor) nilValue(val ssa.Value) ssa.Value {
	if val == nil {
		return v.EmitConstInstNil()
	}
	return val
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

func (v *erlangVisitor) callRuntime(name string, args []ssa.Value) ssa.Value {
	if args == nil {
		args = []ssa.Value{}
	}
	target := v.ReadValue(name)
	if target == nil {
		target = v.EmitUndefined(name)
	}
	return v.EmitCall(v.NewCall(target, args))
}

func childContexts(ctx antlr.ParserRuleContext) []antlr.ParserRuleContext {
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

func (v *erlangVisitor) between(a, b antlr.ParserRuleContext) string {
	if a == nil || b == nil {
		return ""
	}
	at, bt := a.GetStop(), b.GetStart()
	if at == nil || bt == nil {
		return ""
	}
	input := bt.GetInputStream()
	if input == nil {
		return ""
	}
	from, to := at.GetStop()+1, bt.GetStart()
	if from < 0 || to > input.Size() || from >= to {
		return ""
	}
	return strings.TrimSpace(input.GetText(from, to-1))
}

func isErlangExprWrapperRule(rule int) bool {
	return rule >= erlangparser.ErlangParserRULE_expr && rule <= erlangparser.ErlangParserRULE_exprMax
}

func isErlangPatWrapperRule(rule int) bool {
	return rule >= erlangparser.ErlangParserRULE_patExpr && rule <= erlangparser.ErlangParserRULE_patExprMax
}

func isErlangOperatorRule(rule int) bool {
	switch rule {
	case erlangparser.ErlangParserRULE_prefixOp, erlangparser.ErlangParserRULE_multOp,
		erlangparser.ErlangParserRULE_addOp, erlangparser.ErlangParserRULE_listOp,
		erlangparser.ErlangParserRULE_compOp:
		return true
	}
	return false
}

func (v *erlangVisitor) visitRoot() {
	if v.ast == nil {
		return
	}
	v.functions = make(map[signature]*ssa.Function)
	type declaration struct {
		fn   *ssa.Function
		node *erlangparser.Function_Context
	}
	var declarations []declaration
	for _, form := range v.ast.AllForm() {
		fc, ok := form.(*erlangparser.FormContext)
		if !ok || fc == nil || fc.Function_() == nil {
			continue
		}
		decl, ok := fc.Function_().(*erlangparser.Function_Context)
		if !ok || decl == nil || len(decl.AllFunctionClause()) == 0 {
			continue
		}
		key := v.signature(decl)
		if key.name == "" {
			continue
		}
		v.SetRange(decl)
		fn := v.NewFunc(key.name)
		declarations = append(declarations, declaration{fn: fn, node: decl})
		v.functions[key] = fn
		v.AssignVariable(v.CreateVariable(key.name), fn)
		v.GetProgram().SetExportValue(key.name, fn)
	}
	for _, decl := range declarations {
		v.fillFunction(decl.fn, decl.node)
	}
}

func (v *erlangVisitor) atomName(ctx antlr.ParserRuleContext) string {
	if ctx == nil {
		return ""
	}
	ctx = v.unwrapExprSingle(ctx)
	if ctx == nil {
		return ""
	}
	if ctx.GetRuleIndex() == erlangparser.ErlangParserRULE_atomic {
		if a, ok := ctx.(*erlangparser.AtomicContext); ok && a != nil && a.TokAtom() != nil {
			ctx, _ = a.TokAtom().(antlr.ParserRuleContext)
		}
	}
	if ctx == nil {
		return ""
	}
	if ctx.GetRuleIndex() == erlangparser.ErlangParserRULE_tokAtom {
		txt := strings.TrimSpace(ctx.GetText())
		if len(txt) >= 2 && txt[0] == '\'' && txt[len(txt)-1] == '\'' {
			return strings.TrimSuffix(strings.TrimPrefix(txt, "'"), "'")
		}
		return txt
	}
	return ""
}

func (v *erlangVisitor) unwrapExprSingle(ctx antlr.ParserRuleContext) antlr.ParserRuleContext {
	for i := 0; ctx != nil && i < 128; i++ {
		if !isErlangExprWrapperRule(ctx.GetRuleIndex()) {
			break
		}
		children := childContexts(ctx)
		if len(children) != 1 {
			break
		}
		ctx = children[0]
	}
	return ctx
}

func (v *erlangVisitor) unwrapPatSingle(ctx antlr.ParserRuleContext) antlr.ParserRuleContext {
	for i := 0; ctx != nil && i < 128; i++ {
		rule := ctx.GetRuleIndex()
		if !isErlangPatWrapperRule(rule) && !isErlangExprWrapperRule(rule) {
			break
		}
		children := childContexts(ctx)
		if len(children) != 1 {
			break
		}
		ctx = children[0]
	}
	return ctx
}

func (v *erlangVisitor) clauseArgsPatterns(args antlr.ParserRuleContext) []antlr.ParserRuleContext {
	if args == nil {
		return nil
	}
	var out []antlr.ParserRuleContext
	var walk func(antlr.ParserRuleContext)
	walk = func(ctx antlr.ParserRuleContext) {
		if ctx == nil {
			return
		}
		switch n := ctx.(type) {
		case *erlangparser.PatArgumentListContext:
			if n.PatExprs() != nil {
				if pe, ok := n.PatExprs().(*erlangparser.PatExprsContext); ok && pe != nil {
					for _, p := range pe.AllPatExpr() {
						if pc, ok := p.(antlr.ParserRuleContext); ok {
							out = append(out, pc)
						}
					}
				}
			}
		case *erlangparser.ClauseArgsContext:
			if n.PatArgumentList() != nil {
				walk(n.PatArgumentList().(antlr.ParserRuleContext))
			}
		case *erlangparser.FunctionClauseContext:
			if n.ClauseArgs() != nil {
				walk(n.ClauseArgs().(antlr.ParserRuleContext))
			}
		}
	}
	walk(args)
	return out
}

func (v *erlangVisitor) signature(decl *erlangparser.Function_Context) signature {
	if decl == nil || len(decl.AllFunctionClause()) == 0 {
		return signature{}
	}
	clause, ok := decl.AllFunctionClause()[0].(*erlangparser.FunctionClauseContext)
	if !ok || clause == nil {
		return signature{}
	}
	name := ""
	if clause.TokAtom() != nil {
		if atom, ok := clause.TokAtom().(*erlangparser.TokAtomContext); ok {
			name = v.atomName(atom)
		}
	}
	patterns := v.clauseArgsPatterns(clause.GetRuleContext().(*erlangparser.FunctionClauseContext))
	return signature{name: name, arity: len(patterns)}
}

func (v *erlangVisitor) clauseBodyExprs(body antlr.ParserRuleContext) []antlr.ParserRuleContext {
	if body == nil {
		return nil
	}
	var exprs antlr.ParserRuleContext
	switch b := body.(type) {
	case *erlangparser.ClauseBodyContext:
		if b.Exprs() != nil {
			exprs, _ = b.Exprs().(antlr.ParserRuleContext)
		}
	case *erlangparser.ExprsContext:
		exprs = b
	}
	if exprs == nil {
		return nil
	}
	if ex, ok := exprs.(*erlangparser.ExprsContext); ok && ex != nil {
		var out []antlr.ParserRuleContext
		for _, e := range ex.AllExpr() {
			if pc, ok := e.(antlr.ParserRuleContext); ok {
				out = append(out, pc)
			}
		}
		return out
	}
	return nil
}

func (v *erlangVisitor) fillFunction(fn *ssa.Function, decl *erlangparser.Function_Context) {
	if fn == nil || decl == nil {
		return
	}
	v.FunctionBuilder = v.PushFunction(fn)
	defer func() { v.FunctionBuilder = v.PopFunction() }()
	var clauses []*erlangparser.FunctionClauseContext
	for _, raw := range decl.AllFunctionClause() {
		if c, ok := raw.(*erlangparser.FunctionClauseContext); ok && c != nil {
			clauses = append(clauses, c)
		}
	}
	if len(clauses) == 0 {
		v.Finish()
		return
	}
	patterns := v.clauseArgsPatterns(clauses[0])
	var params []ssa.Value
	for i, p := range patterns {
		name := fmt.Sprintf("$arg%d", i)
		leaf := v.unwrapPatSingle(p)
		if len(clauses) == 1 && leaf != nil && leaf.GetRuleIndex() == erlangparser.ErlangParserRULE_tokVar && leaf.GetText() != "_" {
			name = leaf.GetText()
		}
		params = append(params, v.NewParam(name))
	}
	if len(clauses) == 1 {
		v.emitClause(clauses[0], params)
	} else {
		branches := v.CreateIfBuilder()
		for i, clause := range clauses {
			c := clause
			body := func() { v.emitClause(c, params) }
			if i == len(clauses)-1 {
				branches.SetElse(body)
			} else {
				branches.SetCondition(func() ssa.Value { return v.matchClause(c, params) }, body)
			}
		}
		branches.Build()
	}
	v.Finish()
}

func (v *erlangVisitor) matchClause(clause *erlangparser.FunctionClauseContext, params []ssa.Value) ssa.Value {
	if clause == nil {
		return v.EmitConstInst(false)
	}
	var condition ssa.Value
	and := func(test ssa.Value) {
		if test == nil {
			return
		}
		if condition == nil {
			condition = test
		} else {
			condition = v.EmitBinOp(ssa.OpLogicAnd, condition, test)
		}
	}
	patterns := v.clauseArgsPatterns(clause)
	for i, p := range patterns {
		if i >= len(params) {
			return v.EmitConstInst(false)
		}
		and(v.patternCondition(p, params[i]))
	}
	if clause.ClauseGuard() != nil {
		if cg, ok := clause.ClauseGuard().(*erlangparser.ClauseGuardContext); ok && cg != nil && cg.Guard_() != nil {
			if g, ok := cg.Guard_().(*erlangparser.Guard_Context); ok && g != nil {
				and(v.guardValue(g))
			}
		}
	}
	if condition == nil {
		return v.EmitConstInst(true)
	}
	return condition
}

func (v *erlangVisitor) emitClause(clause *erlangparser.FunctionClauseContext, params []ssa.Value) {
	if clause == nil {
		return
	}
	v.SetRange(clause)
	patterns := v.clauseArgsPatterns(clause)
	for i, p := range patterns {
		if i < len(params) {
			leaf := v.unwrapPatSingle(p)
			if leaf == nil || leaf.GetRuleIndex() != erlangparser.ErlangParserRULE_tokVar || leaf.GetText() != params[i].GetName() {
				v.assignPattern(p, params[i])
			}
		}
	}
	var body antlr.ParserRuleContext
	if clause.ClauseBody() != nil {
		body, _ = clause.ClauseBody().(antlr.ParserRuleContext)
	}
	var last ssa.Value
	for _, expr := range v.clauseBodyExprs(body) {
		if v.IsBlockFinish() || v.IsStop() {
			break
		}
		last = v.evalExpr(expr)
	}
	v.EmitReturn([]ssa.Value{v.nilValue(last)})
}

func (v *erlangVisitor) evalExpr(ctx antlr.ParserRuleContext) ssa.Value {
	if ctx == nil || v.IsStop() || v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	v.SetRange(ctx)
	rule := ctx.GetRuleIndex()
	switch rule {
	case erlangparser.ErlangParserRULE_expr:
		children := childContexts(ctx)
		if len(children) == 1 {
			return v.evalExpr(children[0])
		}
	case erlangparser.ErlangParserRULE_expr100:
		return v.evalMatch(ctx)
	case erlangparser.ErlangParserRULE_expr150, erlangparser.ErlangParserRULE_expr160:
		return v.evalBinaryLevel(ctx, true)
	case erlangparser.ErlangParserRULE_expr200, erlangparser.ErlangParserRULE_expr300,
		erlangparser.ErlangParserRULE_expr400, erlangparser.ErlangParserRULE_expr500:
		return v.evalBinaryLevel(ctx, false)
	case erlangparser.ErlangParserRULE_expr600:
		return v.evalPrefix(ctx)
	case erlangparser.ErlangParserRULE_expr650, erlangparser.ErlangParserRULE_expr700:
		children := childContexts(ctx)
		if len(children) == 1 {
			return v.evalExpr(children[0])
		}
	case erlangparser.ErlangParserRULE_expr800:
		children := childContexts(ctx)
		if len(children) == 2 {
			mod := v.atomName(children[0])
			fun := v.atomName(children[1])
			if fn := v.ReadValue(mod + ":" + fun); fn != nil {
				return fn
			}
			return v.EmitUndefined(mod + ":" + fun)
		}
		if len(children) == 1 {
			return v.evalExpr(children[0])
		}
	case erlangparser.ErlangParserRULE_exprMax:
		children := childContexts(ctx)
		if len(children) == 1 {
			return v.evalExpr(children[0])
		}
	case erlangparser.ErlangParserRULE_atomic:
		return v.evalAtomic(ctx)
	case erlangparser.ErlangParserRULE_tokVar:
		return v.readVar(ctx.GetText())
	case erlangparser.ErlangParserRULE_tokAtom:
		return v.evalAtomText(ctx.GetText())
	case erlangparser.ErlangParserRULE_tokInteger:
		txt := strings.ReplaceAll(ctx.GetText(), "_", "")
		if i, err := strconv.ParseInt(txt, 0, 64); err == nil {
			return v.EmitConstInst(i)
		}
		return v.EmitConstInst(ctx.GetText())
	case erlangparser.ErlangParserRULE_tokFloat:
		txt := strings.ReplaceAll(ctx.GetText(), "_", "")
		if f, err := strconv.ParseFloat(txt, 64); err == nil {
			return v.EmitConstInst(f)
		}
		return v.EmitConstInst(ctx.GetText())
	case erlangparser.ErlangParserRULE_tokString:
		txt := ctx.GetText()
		if unq, err := strconv.Unquote(txt); err == nil {
			return v.EmitConstInst(unq)
		}
		return v.EmitConstInst(strings.Trim(txt, "\""))
	case erlangparser.ErlangParserRULE_tokChar:
		txt := ctx.GetText()
		if strings.HasPrefix(txt, "$") && len(txt) == 2 {
			return v.EmitConstInst(int64(txt[1]))
		}
		return v.EmitConstInst(txt)
	case erlangparser.ErlangParserRULE_exprs:
		if ex, ok := ctx.(*erlangparser.ExprsContext); ok && ex != nil {
			var last ssa.Value = v.EmitConstInstNil()
			for _, e := range ex.AllExpr() {
				if pc, ok := e.(antlr.ParserRuleContext); ok {
					last = v.evalExpr(pc)
				}
			}
			return last
		}
	case erlangparser.ErlangParserRULE_list_:
		return v.evalList(ctx)
	case erlangparser.ErlangParserRULE_binary:
		return v.evalBinaryLiteral(ctx)
	case erlangparser.ErlangParserRULE_listComprehension, erlangparser.ErlangParserRULE_binaryComprehension:
		return v.evalComprehension(ctx)
	case erlangparser.ErlangParserRULE_tuple_:
		return v.evalTuple(ctx)
	case erlangparser.ErlangParserRULE_mapExpr:
		return v.evalMapExpr(ctx)
	case erlangparser.ErlangParserRULE_recordExpr:
		return v.evalRecordExpr(ctx)
	case erlangparser.ErlangParserRULE_functionCall:
		return v.evalCall(ctx)
	case erlangparser.ErlangParserRULE_ifExpr:
		return v.evalIfExpr(ctx)
	case erlangparser.ErlangParserRULE_caseExpr:
		return v.evalCase(ctx)
	case erlangparser.ErlangParserRULE_receiveExpr:
		return v.evalReceive(ctx)
	case erlangparser.ErlangParserRULE_funExpr:
		return v.evalFunExpr(ctx)
	case erlangparser.ErlangParserRULE_tryExpr:
		return v.evalTryExpr(ctx)
	case erlangparser.ErlangParserRULE_maybeExpr:
		return v.evalMaybeExpr(ctx)
	default:
		if isErlangPatWrapperRule(rule) {
			if leaf := v.unwrapPatSingle(ctx); leaf != nil && leaf != ctx {
				return v.evalExpr(leaf)
			}
		}
		children := childContexts(ctx)
		for _, child := range children {
			if isErlangOperatorRule(child.GetRuleIndex()) || isErlangExprWrapperRule(child.GetRuleIndex()) {
				return v.evalExpr(child)
			}
		}
	}
	return v.EmitConstInstNil()
}

func (v *erlangVisitor) evalAtomText(raw string) ssa.Value {
	name := raw
	if len(name) >= 2 && name[0] == '\'' && name[len(name)-1] == '\'' {
		name = strings.TrimSuffix(strings.TrimPrefix(name, "'"), "'")
	}
	switch name {
	case "true":
		return v.EmitConstInst(true)
	case "false":
		return v.EmitConstInst(false)
	case "undefined", "nil":
		return v.EmitConstInstNil()
	}
	return v.EmitConstInst(name)
}

func (v *erlangVisitor) evalAtomic(ctx antlr.ParserRuleContext) ssa.Value {
	if ctx == nil {
		return v.EmitConstInstNil()
	}
	if a, ok := ctx.(*erlangparser.AtomicContext); ok && a != nil {
		switch {
		case a.TokAtom() != nil:
			return v.evalExpr(a.TokAtom().(antlr.ParserRuleContext))
		case a.TokInteger() != nil:
			return v.evalExpr(a.TokInteger().(antlr.ParserRuleContext))
		case a.TokFloat() != nil:
			return v.evalExpr(a.TokFloat().(antlr.ParserRuleContext))
		case a.TokChar() != nil:
			return v.evalExpr(a.TokChar().(antlr.ParserRuleContext))
		case len(a.AllTokString()) > 0:
			var b strings.Builder
			for _, s := range a.AllTokString() {
				if pc, ok := s.(antlr.ParserRuleContext); ok {
					txt := pc.GetText()
					if unq, err := strconv.Unquote(txt); err == nil {
						b.WriteString(unq)
					} else {
						b.WriteString(strings.Trim(txt, "\""))
					}
				}
			}
			return v.EmitConstInst(b.String())
		}
	}
	children := childContexts(ctx)
	if len(children) == 1 {
		return v.evalExpr(children[0])
	}
	return v.EmitConstInst(ctx.GetText())
}

func splitErlangBinaryChildren(ctx antlr.ParserRuleContext) ([]antlr.ParserRuleContext, []string) {
	var operands []antlr.ParserRuleContext
	var ops []string
	for _, child := range ctx.GetChildren() {
		switch c := child.(type) {
		case antlr.ParserRuleContext:
			if isErlangOperatorRule(c.GetRuleIndex()) {
				ops = append(ops, strings.TrimSpace(c.GetText()))
				continue
			}
			operands = append(operands, c)
		case antlr.TerminalNode:
			txt := strings.TrimSpace(c.GetText())
			if txt != "" {
				ops = append(ops, txt)
			}
		}
	}
	return operands, ops
}

func (v *erlangVisitor) evalMatch(ctx antlr.ParserRuleContext) ssa.Value {
	children, ops := splitErlangBinaryChildren(ctx)
	if len(children) == 0 {
		return v.EmitConstInstNil()
	}
	if len(children) == 1 {
		return v.evalExpr(children[0])
	}
	cur := v.nilValue(v.evalExpr(children[len(children)-1]))
	for i := len(children) - 2; i >= 0; i-- {
		op := ""
		if i < len(ops) {
			op = ops[i]
		}
		if op == "=" {
			v.assignPattern(children[i], cur)
		} else if op == "!" {
			cur = v.send(children[i], cur)
		}
	}
	return cur
}

func (v *erlangVisitor) send(targetCtx antlr.ParserRuleContext, val ssa.Value) ssa.Value {
	_ = targetCtx
	return val
}

func (v *erlangVisitor) evalBinaryLevel(ctx antlr.ParserRuleContext, shortCircuit bool) ssa.Value {
	operands, ops := splitErlangBinaryChildren(ctx)
	if len(operands) == 0 {
		return v.EmitConstInstNil()
	}
	if len(operands) == 1 {
		return v.evalExpr(operands[0])
	}
	left := v.nilValue(v.evalExpr(operands[0]))
	for i := 1; i < len(operands); i++ {
		op := ""
		if i-1 < len(ops) {
			op = ops[i-1]
		}
		if shortCircuit && (op == "andalso" || op == "and" || op == "or" || op == "orelse") {
			l := left
			rightCtx := operands[i]
			left = v.BuildShortCircuit(func() ssa.Value { return l }, func() ssa.Value { return v.nilValue(v.evalExpr(rightCtx)) }, op == "andalso" || op == "and")
			continue
		}
		right := v.nilValue(v.evalExpr(operands[i]))
		left = v.applyBinaryOp(op, left, right)
	}
	return left
}

func (v *erlangVisitor) applyBinaryOp(op string, left, right ssa.Value) ssa.Value {
	switch strings.TrimSpace(op) {
	case "+":
		return v.EmitBinOp(ssa.OpAdd, left, right)
	case "-":
		return v.EmitBinOp(ssa.OpSub, left, right)
	case "*":
		return v.EmitBinOp(ssa.OpMul, left, right)
	case "/", "div":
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

func (v *erlangVisitor) evalPrefix(ctx antlr.ParserRuleContext) ssa.Value {
	children := childContexts(ctx)
	if len(children) == 0 {
		return v.EmitConstInstNil()
	}
	if len(children) == 1 {
		return v.evalExpr(children[0])
	}
	op := strings.TrimSpace(children[0].GetText())
	val := v.nilValue(v.evalExpr(children[len(children)-1]))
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

func (v *erlangVisitor) evalArgList(ctx antlr.ParserRuleContext) []ssa.Value {
	if ctx == nil {
		return nil
	}
	var out []ssa.Value
	if al, ok := ctx.(*erlangparser.ArgumentListContext); ok && al != nil && al.Exprs() != nil {
		if exprs, ok := al.Exprs().(*erlangparser.ExprsContext); ok && exprs != nil {
			for _, e := range exprs.AllExpr() {
				if pc, ok := e.(antlr.ParserRuleContext); ok {
					out = append(out, v.evalExpr(pc))
				}
			}
		}
	}
	return out
}

func (v *erlangVisitor) emitIoFormat(args []ssa.Value) ssa.Value {
	if len(args) == 0 {
		return v.callRuntime("println", nil)
	}
	if len(args) >= 2 {
		return v.callRuntime("println", []ssa.Value{args[len(args)-1]})
	}
	return v.callRuntime("println", []ssa.Value{args[0]})
}

func (v *erlangVisitor) evalCall(ctx antlr.ParserRuleContext) ssa.Value {
	call, ok := ctx.(*erlangparser.FunctionCallContext)
	if !ok || call == nil || call.Expr800() == nil {
		return v.EmitConstInstNil()
	}
	var args []ssa.Value
	if call.ArgumentList() != nil {
		args = v.evalArgList(call.ArgumentList().(antlr.ParserRuleContext))
	}
	fnCtx := call.Expr800().(antlr.ParserRuleContext)
	children := childContexts(fnCtx)
	if len(children) == 2 {
		mod := v.atomName(children[0])
		fun := v.atomName(children[1])
		if mod == "io" && (fun == "format" || fun == "fwrite") {
			return v.emitIoFormat(args)
		}
		if mod == "maps" && fun == "get" && len(args) >= 2 {
			return v.ReadMemberCallValue(v.nilValue(args[1]), args[0])
		}
		if mod == "maps" && fun == "put" && len(args) >= 3 {
			mapVal := v.nilValue(args[2])
			v.AssignVariable(v.CreateMemberCallVariable(mapVal, args[0]), args[1])
			return mapVal
		}
		if mod == "lists" && fun == "nth" && len(args) >= 2 {
			return v.ReadMemberCallValue(v.nilValue(args[1]), args[0])
		}
		if fn := v.ReadValue(mod + ":" + fun); fn != nil {
			return v.EmitCall(v.NewCall(fn, args))
		}
		return v.EmitCall(v.NewCall(v.EmitUndefined(mod+":"+fun), args))
	}
	if atom := v.atomName(fnCtx); atom != "" {
		if local := v.functions[signature{name: atom, arity: len(args)}]; local != nil {
			return v.EmitCall(v.NewCall(local, args))
		}
		if atom == "println" || atom == "print" {
			var last ssa.Value
			for _, arg := range args {
				last = v.callRuntime("println", []ssa.Value{arg})
			}
			if last == nil {
				last = v.callRuntime("println", nil)
			}
			return last
		}
		return v.EmitCall(v.NewCall(v.readVar(atom), args))
	}
	base := v.unwrapExprSingle(fnCtx)
	if base != nil && base.GetRuleIndex() == erlangparser.ErlangParserRULE_tokVar {
		return v.EmitCall(v.NewCall(v.readVar(base.GetText()), args))
	}
	target := v.evalExpr(fnCtx)
	return v.EmitCall(v.NewCall(v.nilValue(target), args))
}

func (v *erlangVisitor) patternElement(val ssa.Value, idx int64, accessor string) ssa.Value {
	key := v.EmitConstInst(idx)
	if val != nil && val.IsParameter() {
		return v.callRuntime(accessor, []ssa.Value{key, val})
	}
	return v.ReadMemberCallValue(v.nilValue(val), key)
}

func (v *erlangVisitor) listElements(ctx antlr.ParserRuleContext) []antlr.ParserRuleContext {
	var out []antlr.ParserRuleContext
	var walk func(antlr.ParserRuleContext)
	walk = func(c antlr.ParserRuleContext) {
		if c == nil {
			return
		}
		switch n := c.(type) {
		case *erlangparser.List_Context:
			if n.Expr() != nil {
				out = append(out, n.Expr().(antlr.ParserRuleContext))
			}
			if n.Tail() != nil {
				walk(n.Tail().(antlr.ParserRuleContext))
			}
		case *erlangparser.TailContext:
			if n.Expr() != nil {
				out = append(out, n.Expr().(antlr.ParserRuleContext))
			}
			if n.Tail() != nil {
				walk(n.Tail().(antlr.ParserRuleContext))
			}
		}
	}
	walk(ctx)
	return out
}

func (v *erlangVisitor) evalList(ctx antlr.ParserRuleContext) ssa.Value {
	container := v.EmitEmptyContainer()
	idx := int64(1)
	for _, e := range v.listElements(ctx) {
		v.AssignVariable(v.CreateMemberCallVariable(container, v.EmitConstInst(idx)), v.nilValue(v.evalExpr(e)))
		idx++
	}
	return container
}

func (v *erlangVisitor) evalTuple(ctx antlr.ParserRuleContext) ssa.Value {
	container := v.EmitEmptyContainer()
	t, ok := ctx.(*erlangparser.Tuple_Context)
	if !ok || t == nil || t.Exprs() == nil {
		return container
	}
	exprs, ok := t.Exprs().(*erlangparser.ExprsContext)
	if !ok || exprs == nil {
		return container
	}
	idx := int64(1)
	for _, e := range exprs.AllExpr() {
		if pc, ok := e.(antlr.ParserRuleContext); ok {
			v.AssignVariable(v.CreateMemberCallVariable(container, v.EmitConstInst(idx)), v.nilValue(v.evalExpr(pc)))
		}
		idx++
	}
	return container
}

func (v *erlangVisitor) assignmentTargetList(ctx antlr.ParserRuleContext) []antlr.ParserRuleContext {
	if ctx == nil {
		return nil
	}
	leaf := v.unwrapPatSingle(ctx)
	if leaf == nil {
		return nil
	}
	switch n := leaf.(type) {
	case *erlangparser.List_Context:
		return v.listElements(n)
	case *erlangparser.Tuple_Context:
		if n.Exprs() != nil {
			if exprs, ok := n.Exprs().(*erlangparser.ExprsContext); ok && exprs != nil {
				var out []antlr.ParserRuleContext
				for _, e := range exprs.AllExpr() {
					if pc, ok := e.(antlr.ParserRuleContext); ok {
						out = append(out, pc)
					}
				}
				return out
			}
		}
	}
	return nil
}

func (v *erlangVisitor) bindPattern(ctx antlr.ParserRuleContext, val ssa.Value) {
	if ctx == nil {
		return
	}
	leaf := v.unwrapPatSingle(ctx)
	if leaf == nil {
		return
	}
	switch n := leaf.(type) {
	case *erlangparser.TokVarContext:
		name := n.GetText()
		if name != "_" {
			v.AssignVariable(v.CreateVariable(name), v.nilValue(val))
		}
	case *erlangparser.List_Context:
		idx := int64(1)
		for _, e := range v.listElements(n) {
			v.bindPattern(e, v.patternElement(v.nilValue(val), idx, "lists:nth"))
			idx++
		}
	case *erlangparser.Tuple_Context:
		idx := int64(1)
		for _, e := range v.assignmentTargetList(n) {
			v.bindPattern(e, v.patternElement(v.nilValue(val), idx, "erlang:element"))
			idx++
		}
	}
}

func (v *erlangVisitor) patternCondition(ctx antlr.ParserRuleContext, val ssa.Value) ssa.Value {
	if ctx == nil {
		return v.EmitConstInst(true)
	}
	leaf := v.unwrapPatSingle(ctx)
	if leaf == nil {
		return v.EmitConstInst(true)
	}
	switch n := leaf.(type) {
	case *erlangparser.TokVarContext:
		name := n.GetText()
		if name == "_" {
			return v.EmitConstInst(true)
		}
		v.AssignVariable(v.CreateVariable(name), v.nilValue(val))
		return v.EmitConstInst(true)
	case *erlangparser.List_Context:
		var cond ssa.Value
		idx := int64(1)
		for _, e := range v.listElements(n) {
			one := v.patternCondition(e, v.patternElement(v.nilValue(val), idx, "lists:nth"))
			if cond == nil {
				cond = one
			} else {
				cond = v.EmitBinOp(ssa.OpLogicAnd, cond, one)
			}
			idx++
		}
		if cond == nil {
			return v.EmitConstInst(true)
		}
		return cond
	case *erlangparser.Tuple_Context:
		var cond ssa.Value
		idx := int64(1)
		for _, e := range v.assignmentTargetList(n) {
			one := v.patternCondition(e, v.patternElement(v.nilValue(val), idx, "erlang:element"))
			if cond == nil {
				cond = one
			} else {
				cond = v.EmitBinOp(ssa.OpLogicAnd, cond, one)
			}
			idx++
		}
		if cond == nil {
			return v.EmitConstInst(true)
		}
		return cond
	}
	return v.EmitBinOp(ssa.OpEq, v.nilValue(val), v.nilValue(v.evalExpr(leaf)))
}

func (v *erlangVisitor) assignPattern(ctx antlr.ParserRuleContext, val ssa.Value) {
	if ctx == nil {
		return
	}
	leaf := v.unwrapPatSingle(ctx)
	if leaf == nil {
		return
	}
	if leaf.GetRuleIndex() == erlangparser.ErlangParserRULE_tokVar {
		name := leaf.GetText()
		if name != "_" {
			v.AssignVariable(v.CreateVariable(name), v.nilValue(val))
		}
		return
	}
	v.bindPattern(leaf, val)
}

func (v *erlangVisitor) guardExprsValue(exprs *erlangparser.ExprsContext) ssa.Value {
	if exprs == nil {
		return v.EmitConstInst(true)
	}
	var cond ssa.Value
	for _, e := range exprs.AllExpr() {
		pc, ok := e.(antlr.ParserRuleContext)
		if !ok {
			continue
		}
		one := v.nilValue(v.evalExpr(pc))
		if cond == nil {
			cond = one
		} else {
			cond = v.BuildShortCircuit(func() ssa.Value { return cond }, func() ssa.Value { return one }, true)
		}
	}
	if cond == nil {
		return v.EmitConstInst(true)
	}
	return cond
}

func (v *erlangVisitor) guardValue(guard *erlangparser.Guard_Context) ssa.Value {
	if guard == nil {
		return v.EmitConstInst(true)
	}
	var cond ssa.Value
	for _, raw := range guard.AllExprs() {
		exprs, ok := raw.(*erlangparser.ExprsContext)
		if !ok || exprs == nil {
			continue
		}
		one := v.guardExprsValue(exprs)
		if cond == nil {
			cond = one
		} else {
			cond = v.EmitBinOp(ssa.OpLogicOr, cond, one)
		}
	}
	if cond == nil {
		return v.EmitConstInst(true)
	}
	return cond
}

func (v *erlangVisitor) evalCase(ctx antlr.ParserRuleContext) ssa.Value {
	n, ok := ctx.(*erlangparser.CaseExprContext)
	if !ok || n == nil {
		return v.EmitConstInstNil()
	}
	subject := v.nilValue(v.evalExpr(n.Expr().(antlr.ParserRuleContext)))
	tmp := fmt.Sprintf("__case_%d", n.GetSourceInterval().Start)
	v.AssignVariable(v.CreateVariable(tmp), v.EmitConstInstNil())
	if n.CrClauses() == nil {
		return v.EmitConstInstNil()
	}
	clausesCtx, ok := n.CrClauses().(*erlangparser.CrClausesContext)
	if !ok || clausesCtx == nil {
		return v.EmitConstInstNil()
	}
	var clauses []*erlangparser.CrClauseContext
	for _, raw := range clausesCtx.AllCrClause() {
		if c, ok := raw.(*erlangparser.CrClauseContext); ok && c != nil {
			clauses = append(clauses, c)
		}
	}
	if len(clauses) == 0 {
		return v.EmitConstInstNil()
	}
	ib := v.CreateIfBuilder()
	for i, clause := range clauses {
		c := clause
		last := i == len(clauses)-1
		cond := func() ssa.Value {
			patCtx, _ := c.Expr().(antlr.ParserRuleContext)
			condVal := v.patternCondition(patCtx, subject)
			if c.ClauseGuard() != nil {
				if cg, ok := c.ClauseGuard().(*erlangparser.ClauseGuardContext); ok && cg != nil && cg.Guard_() != nil {
					if g, ok := cg.Guard_().(*erlangparser.Guard_Context); ok && g != nil {
						gv := v.guardValue(g)
						condVal = v.EmitBinOp(ssa.OpLogicAnd, condVal, gv)
					}
				}
			}
			return condVal
		}
		bodyFn := func() {
			if patCtx, ok := c.Expr().(antlr.ParserRuleContext); ok {
				v.assignPattern(patCtx, subject)
			}
			var body antlr.ParserRuleContext
			if c.ClauseBody() != nil {
				body, _ = c.ClauseBody().(antlr.ParserRuleContext)
			}
			var val ssa.Value = v.EmitConstInstNil()
			for _, expr := range v.clauseBodyExprs(body) {
				val = v.evalExpr(expr)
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

func (v *erlangVisitor) evalIfExpr(ctx antlr.ParserRuleContext) ssa.Value {
	n, ok := ctx.(*erlangparser.IfExprContext)
	if !ok || n == nil || n.IfClauses() == nil {
		return v.EmitConstInstNil()
	}
	tmp := fmt.Sprintf("__ifexpr_%d", n.GetSourceInterval().Start)
	v.AssignVariable(v.CreateVariable(tmp), v.EmitConstInstNil())
	clausesCtx, ok := n.IfClauses().(*erlangparser.IfClausesContext)
	if !ok || clausesCtx == nil {
		return v.EmitConstInstNil()
	}
	var clauses []*erlangparser.IfClauseContext
	for _, raw := range clausesCtx.AllIfClause() {
		if c, ok := raw.(*erlangparser.IfClauseContext); ok && c != nil {
			clauses = append(clauses, c)
		}
	}
	ib := v.CreateIfBuilder()
	for i, clause := range clauses {
		c := clause
		last := i == len(clauses)-1
		cond := func() ssa.Value {
			if c.Guard_() != nil {
				if g, ok := c.Guard_().(*erlangparser.Guard_Context); ok && g != nil {
					return v.guardValue(g)
				}
			}
			return v.EmitConstInst(true)
		}
		bodyFn := func() {
			var body antlr.ParserRuleContext
			if c.ClauseBody() != nil {
				body, _ = c.ClauseBody().(antlr.ParserRuleContext)
			}
			var val ssa.Value = v.EmitConstInstNil()
			for _, expr := range v.clauseBodyExprs(body) {
				val = v.evalExpr(expr)
			}
			v.AssignVariable(v.CreateVariable(tmp), v.nilValue(val))
		}
		isAlwaysTrue := false
		if c.Guard_() != nil && strings.TrimSpace(c.Guard_().GetText()) == "true" {
			isAlwaysTrue = true
		}
		if last && isAlwaysTrue {
			ib.SetElse(bodyFn)
		} else {
			ib.SetCondition(cond, bodyFn)
		}
	}
	ib.Build()
	return v.readVar(tmp)
}

func (v *erlangVisitor) evalFunExpr(ctx antlr.ParserRuleContext) ssa.Value {
	n, ok := ctx.(*erlangparser.FunExprContext)
	if !ok || n == nil {
		return v.EmitConstInstNil()
	}
	if n.FunClauses() == nil {
		if n.TokAtom() != nil && n.TokInteger() != nil {
			name := v.atomName(n.TokAtom().(antlr.ParserRuleContext))
			arity := 0
			if i, err := strconv.Atoi(strings.ReplaceAll(n.TokInteger().GetText(), "_", "")); err == nil {
				arity = i
			}
			if fn := v.functions[signature{name: name, arity: arity}]; fn != nil {
				return fn
			}
			name = fmt.Sprintf("%s/%d", name, arity)
			if fn := v.ReadValue(name); fn != nil {
				return fn
			}
			return v.EmitUndefined(name)
		}
		var names []string
		for _, raw := range n.AllAtomOrVar() {
			if pc, ok := raw.(antlr.ParserRuleContext); ok {
				names = append(names, v.atomName(pc))
				if names[len(names)-1] == "" {
					names[len(names)-1] = strings.TrimSpace(pc.GetText())
				}
			}
		}
		arity := 0
		if n.IntegerOrVar() != nil {
			if pc, ok := n.IntegerOrVar().(antlr.ParserRuleContext); ok {
				if i, err := strconv.Atoi(strings.ReplaceAll(pc.GetText(), "_", "")); err == nil {
					arity = i
				}
			}
		}
		full := strings.Join(names, ":")
		if fn := v.functions[signature{name: names[len(names)-1], arity: arity}]; len(names) >= 2 && fn != nil {
			_ = full
			return fn
		}
		if fn := v.ReadValue(full); fn != nil {
			return fn
		}
		return v.EmitUndefined(fmt.Sprintf("%s/%d", full, arity))
	}
	fn := v.NewFunc(fmt.Sprintf("fun_%d", n.GetSourceInterval().Start))
	prev := v.FunctionBuilder
	v.FunctionBuilder = v.PushFunction(fn)
	clausesCtx, ok := n.FunClauses().(*erlangparser.FunClausesContext)
	if ok && clausesCtx != nil {
		var clauses []*erlangparser.FunClauseContext
		for _, raw := range clausesCtx.AllFunClause() {
			if c, ok := raw.(*erlangparser.FunClauseContext); ok && c != nil {
				clauses = append(clauses, c)
			}
		}
		if len(clauses) > 0 {
			var params []ssa.Value
			for i, p := range v.patArgs(clauses[0]) {
				leaf := v.unwrapPatSingle(p)
				name := fmt.Sprintf("$arg%d", i)
				if leaf != nil && leaf.GetRuleIndex() == erlangparser.ErlangParserRULE_tokVar && leaf.GetText() != "_" {
					name = leaf.GetText()
				}
				params = append(params, v.NewParam(name))
			}
			if len(clauses) == 1 {
				v.emitFunClause(clauses[0], params)
			} else {
				branches := v.CreateIfBuilder()
				for i, clause := range clauses {
					c := clause
					body := func() { v.emitFunClause(c, params) }
					if i == len(clauses)-1 {
						branches.SetElse(body)
					} else {
						branches.SetCondition(func() ssa.Value {
							var cond ssa.Value = v.EmitConstInst(true)
							patterns := v.patArgs(c)
							for j, p := range patterns {
								if j >= len(params) {
									break
								}
								one := v.patternCondition(p, params[j])
								cond = v.EmitBinOp(ssa.OpLogicAnd, cond, one)
							}
							return cond
						}, body)
					}
				}
				branches.Build()
			}
		}
	}
	v.Finish()
	v.FunctionBuilder = v.PopFunction()
	v.FunctionBuilder = prev
	return fn
}

func (v *erlangVisitor) patArgs(clause *erlangparser.FunClauseContext) []antlr.ParserRuleContext {
	if clause == nil || clause.PatArgumentList() == nil {
		return nil
	}
	return v.clauseArgsPatterns(clause.PatArgumentList().(antlr.ParserRuleContext))
}

func (v *erlangVisitor) emitFunClause(clause *erlangparser.FunClauseContext, params []ssa.Value) {
	if clause == nil {
		return
	}
	for i, p := range v.patArgs(clause) {
		if i < len(params) {
			v.assignPattern(p, params[i])
		}
	}
	var body antlr.ParserRuleContext
	if clause.ClauseBody() != nil {
		body, _ = clause.ClauseBody().(antlr.ParserRuleContext)
	}
	var last ssa.Value
	for _, expr := range v.clauseBodyExprs(body) {
		last = v.evalExpr(expr)
	}
	v.EmitReturn([]ssa.Value{v.nilValue(last)})
}

func (v *erlangVisitor) evalMapExpr(ctx antlr.ParserRuleContext) ssa.Value {
	n, ok := ctx.(*erlangparser.MapExprContext)
	if !ok || n == nil {
		return v.EmitEmptyContainer()
	}
	if n.MapExpr() != nil {
		base := n.MapExpr().(*erlangparser.MapExprContext)
		container := v.nilValue(v.evalMapExpr(base))
		if n.MapTuple() != nil {
			for _, raw := range n.MapTuple().(*erlangparser.MapTupleContext).AllMapField() {
				if f, ok := raw.(*erlangparser.MapFieldContext); ok && f != nil {
					key, val := v.mapField(f)
					v.AssignVariable(v.CreateMemberCallVariable(container, key), val)
				}
			}
		}
		return container
	}
	container := v.EmitEmptyContainer()
	if n.MapTuple() != nil {
		for _, raw := range n.MapTuple().(*erlangparser.MapTupleContext).AllMapField() {
			if f, ok := raw.(*erlangparser.MapFieldContext); ok && f != nil {
				key, val := v.mapField(f)
				v.AssignVariable(v.CreateMemberCallVariable(container, key), val)
			}
		}
	}
	return container
}

func (v *erlangVisitor) mapField(f *erlangparser.MapFieldContext) (ssa.Value, ssa.Value) {
	var keyCtx, valCtx antlr.ParserRuleContext
	if f.MapFieldAssoc() != nil {
		a := f.MapFieldAssoc().(*erlangparser.MapFieldAssocContext)
		keyCtx = a.MapKey().(antlr.ParserRuleContext)
		valCtx = a.Expr().(antlr.ParserRuleContext)
	} else if f.MapFieldExact() != nil {
		e := f.MapFieldExact().(*erlangparser.MapFieldExactContext)
		keyCtx = e.MapKey().(antlr.ParserRuleContext)
		valCtx = e.Expr().(antlr.ParserRuleContext)
	}
	var key ssa.Value = v.EmitConstInstNil()
	if keyCtx != nil {
		if mk, ok := keyCtx.(*erlangparser.MapKeyContext); ok && mk != nil && mk.Expr() != nil {
			key = v.nilValue(v.evalExpr(mk.Expr().(antlr.ParserRuleContext)))
		}
	}
	var val ssa.Value = v.EmitConstInstNil()
	if valCtx != nil {
		val = v.nilValue(v.evalExpr(valCtx))
	}
	return key, val
}

func (v *erlangVisitor) evalRecordExpr(ctx antlr.ParserRuleContext) ssa.Value {
	n, ok := ctx.(*erlangparser.RecordExprContext)
	if !ok || n == nil {
		return v.EmitEmptyContainer()
	}
	atoms := n.AllTokAtom()
	if n.RecordExpr() != nil && len(atoms) >= 2 {
		base := v.nilValue(v.evalRecordExpr(n.RecordExpr().(antlr.ParserRuleContext)))
		field := v.atomName(atoms[len(atoms)-1].(antlr.ParserRuleContext))
		return v.ReadMemberCallValue(base, v.EmitConstInst(field))
	}
	if n.ExprMax() != nil && len(atoms) >= 1 && n.RecordTuple() == nil {
		base := v.nilValue(v.evalExpr(n.ExprMax().(antlr.ParserRuleContext)))
		if len(atoms) >= 2 {
			field := v.atomName(atoms[len(atoms)-1].(antlr.ParserRuleContext))
			return v.ReadMemberCallValue(base, v.EmitConstInst(field))
		}
	}
	container := v.EmitEmptyContainer()
	if n.RecordTuple() != nil {
		if rt, ok := n.RecordTuple().(*erlangparser.RecordTupleContext); ok && rt != nil && rt.RecordFields() != nil {
			if rf, ok := rt.RecordFields().(*erlangparser.RecordFieldsContext); ok && rf != nil {
				for _, raw := range rf.AllRecordField() {
					f, ok := raw.(*erlangparser.RecordFieldContext)
					if !ok || f == nil || f.Expr() == nil {
						continue
					}
					name := ""
					if f.TokVar() != nil {
						name = f.TokVar().GetText()
					} else if f.TokAtom() != nil {
						name = v.atomName(f.TokAtom().(antlr.ParserRuleContext))
					}
					v.AssignVariable(v.CreateMemberCallVariable(container, v.EmitConstInst(name)), v.nilValue(v.evalExpr(f.Expr().(antlr.ParserRuleContext))))
				}
			}
		}
	}
	return container
}

func (v *erlangVisitor) evalBinaryLiteral(ctx antlr.ParserRuleContext) ssa.Value {
	container := v.EmitEmptyContainer()
	idx := int64(1)
	if b, ok := ctx.(*erlangparser.BinaryContext); ok && b != nil && b.BinElements() != nil {
		if elems, ok := b.BinElements().(*erlangparser.BinElementsContext); ok && elems != nil {
			for _, raw := range elems.AllBinElement() {
				e, ok := raw.(*erlangparser.BinElementContext)
				if !ok || e == nil || e.BitExpr() == nil {
					continue
				}
				be, ok := e.BitExpr().(*erlangparser.BitExprContext)
				if !ok || be == nil || be.ExprMax() == nil {
					continue
				}
				v.AssignVariable(v.CreateMemberCallVariable(container, v.EmitConstInst(idx)), v.nilValue(v.evalExpr(be.ExprMax().(antlr.ParserRuleContext))))
				idx++
			}
		}
	}
	return container
}

func (v *erlangVisitor) evalComprehension(ctx antlr.ParserRuleContext) ssa.Value {
	result := v.EmitEmptyContainer()
	var bodyCtx antlr.ParserRuleContext
	var lcExprs *erlangparser.LcExprsContext
	switch n := ctx.(type) {
	case *erlangparser.ListComprehensionContext:
		if n.Expr() != nil {
			bodyCtx = n.Expr().(antlr.ParserRuleContext)
		}
		if n.LcExprs() != nil {
			lcExprs, _ = n.LcExprs().(*erlangparser.LcExprsContext)
		}
	case *erlangparser.BinaryComprehensionContext:
		if n.ExprMax() != nil {
			bodyCtx = n.ExprMax().(antlr.ParserRuleContext)
		}
		if n.LcExprs() != nil {
			lcExprs, _ = n.LcExprs().(*erlangparser.LcExprsContext)
		}
	}
	if lcExprs == nil {
		if bodyCtx != nil {
			v.AssignVariable(v.CreateMemberCallVariable(result, v.EmitConstInst(int64(1))), v.nilValue(v.evalExpr(bodyCtx)))
		}
		return result
	}
	idxName := "__comp_index"
	v.AssignVariable(v.CreateVariable(idxName), v.EmitConstInst(int64(1)))
	lb := v.CreateLoopBuilder()
	body := func() {
		if bodyCtx != nil {
			val := v.nilValue(v.evalExpr(bodyCtx))
			idx := v.readVar(idxName)
			v.AssignVariable(v.CreateMemberCallVariable(result, idx), val)
			v.AssignVariable(v.CreateVariable(idxName), v.EmitBinOp(ssa.OpAdd, idx, v.EmitConstInst(int64(1))))
		}
	}
	setup := false
	for _, raw := range lcExprs.AllLcExpr() {
		lc, ok := raw.(*erlangparser.LcExprContext)
		if !ok || lc == nil {
			continue
		}
		exprs := lc.AllExpr()
		if len(exprs) >= 2 {
			rawText := strings.TrimSpace(lc.GetText())
			if strings.Contains(rawText, "<-") || strings.Contains(rawText, "<=") {
				patternCtx, _ := exprs[0].(antlr.ParserRuleContext)
				iterCtx, _ := exprs[1].(antlr.ParserRuleContext)
				name := ""
				if leaf := v.unwrapPatSingle(patternCtx); leaf != nil {
					name = leaf.GetText()
				}
				if name == "" {
					name = "__comp_item"
				}
				lb.SetIterator(name, v.nilValue(v.evalExpr(iterCtx)))
				setup = true
			}
		}
	}
	if !setup {
		body()
		return result
	}
	lb.SetBody(body)
	lb.Finish()
	return result
}

func (v *erlangVisitor) evalReceive(ctx antlr.ParserRuleContext) ssa.Value {
	n, ok := ctx.(*erlangparser.ReceiveExprContext)
	if !ok || n == nil {
		return v.EmitConstInstNil()
	}
	var last ssa.Value = v.EmitConstInstNil()
	if n.Expr() != nil {
		last = v.evalExpr(n.Expr().(antlr.ParserRuleContext))
	}
	if n.ClauseBody() != nil {
		var body antlr.ParserRuleContext
		body, _ = n.ClauseBody().(antlr.ParserRuleContext)
		for _, expr := range v.clauseBodyExprs(body) {
			last = v.evalExpr(expr)
		}
	}
	if n.CrClauses() != nil {
		if clausesCtx, ok := n.CrClauses().(*erlangparser.CrClausesContext); ok && clausesCtx != nil {
			for _, raw := range clausesCtx.AllCrClause() {
				c, ok := raw.(*erlangparser.CrClauseContext)
				if !ok || c == nil || c.ClauseBody() == nil {
					continue
				}
				var body antlr.ParserRuleContext
				body, _ = c.ClauseBody().(antlr.ParserRuleContext)
				for _, expr := range v.clauseBodyExprs(body) {
					last = v.evalExpr(expr)
				}
			}
		}
	}
	return v.nilValue(last)
}

func (v *erlangVisitor) evalTryExpr(ctx antlr.ParserRuleContext) ssa.Value {
	n, ok := ctx.(*erlangparser.TryExprContext)
	if !ok || n == nil {
		return v.EmitConstInstNil()
	}
	var last ssa.Value = v.EmitConstInstNil()
	if n.Exprs() != nil {
		if exprs, ok := n.Exprs().(*erlangparser.ExprsContext); ok && exprs != nil {
			for _, e := range exprs.AllExpr() {
				if pc, ok := e.(antlr.ParserRuleContext); ok {
					last = v.evalExpr(pc)
				}
			}
		}
	}
	if n.CrClauses() != nil {
		if clausesCtx, ok := n.CrClauses().(*erlangparser.CrClausesContext); ok && clausesCtx != nil {
			for _, raw := range clausesCtx.AllCrClause() {
				c, ok := raw.(*erlangparser.CrClauseContext)
				if !ok || c == nil || c.ClauseBody() == nil {
					continue
				}
				var body antlr.ParserRuleContext
				body, _ = c.ClauseBody().(antlr.ParserRuleContext)
				for _, expr := range v.clauseBodyExprs(body) {
					last = v.evalExpr(expr)
				}
			}
		}
	}
	if n.TryCatch() != nil {
		if tc, ok := n.TryCatch().(*erlangparser.TryCatchContext); ok && tc != nil {
			if tc.TryClauses() != nil {
				if clausesCtx, ok := tc.TryClauses().(*erlangparser.TryClausesContext); ok && clausesCtx != nil {
					for _, raw := range clausesCtx.AllTryClause() {
						c, ok := raw.(*erlangparser.TryClauseContext)
						if !ok || c == nil || c.ClauseBody() == nil {
							continue
						}
						var body antlr.ParserRuleContext
						body, _ = c.ClauseBody().(antlr.ParserRuleContext)
						for _, expr := range v.clauseBodyExprs(body) {
							last = v.evalExpr(expr)
						}
					}
				}
			}
			if tc.Exprs() != nil {
				if exprs, ok := tc.Exprs().(*erlangparser.ExprsContext); ok && exprs != nil {
					for _, e := range exprs.AllExpr() {
						if pc, ok := e.(antlr.ParserRuleContext); ok {
							last = v.evalExpr(pc)
						}
					}
				}
			}
		}
	}
	return v.nilValue(last)
}

func (v *erlangVisitor) evalMaybeExpr(ctx antlr.ParserRuleContext) ssa.Value {
	n, ok := ctx.(*erlangparser.MaybeExprContext)
	if !ok || n == nil {
		return v.EmitConstInstNil()
	}
	var last ssa.Value = v.EmitConstInstNil()
	if n.Exprs() != nil {
		if exprs, ok := n.Exprs().(*erlangparser.ExprsContext); ok && exprs != nil {
			for _, e := range exprs.AllExpr() {
				if pc, ok := e.(antlr.ParserRuleContext); ok {
					last = v.evalExpr(pc)
				}
			}
		}
	}
	if n.CrClauses() != nil {
		if clausesCtx, ok := n.CrClauses().(*erlangparser.CrClausesContext); ok && clausesCtx != nil {
			for _, raw := range clausesCtx.AllCrClause() {
				c, ok := raw.(*erlangparser.CrClauseContext)
				if !ok || c == nil || c.ClauseBody() == nil {
					continue
				}
				var body antlr.ParserRuleContext
				body, _ = c.ClauseBody().(antlr.ParserRuleContext)
				for _, expr := range v.clauseBodyExprs(body) {
					last = v.evalExpr(expr)
				}
			}
		}
	}
	return v.nilValue(last)
}

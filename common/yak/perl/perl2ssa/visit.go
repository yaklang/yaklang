package perl2ssa

import (
	"fmt"
	"strconv"
	"strings"

	perlparser "github.com/yaklang/yaklang/common/yak/perl/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type perlVisitor struct {
	*ssa.FunctionBuilder
	root *ssa.Function
	ast  perlparser.ISource_fileContext

	currentPackage string
	packages       map[string]*ssa.Blueprint
	arrayLen       map[int64]int64
	hashKeys       map[int64][]ssa.Value
}

func (v *perlVisitor) nilValue(val ssa.Value) ssa.Value {
	if val == nil {
		return v.EmitConstInstNil()
	}
	return val
}

func perlNullValue(val ssa.Value) bool {
	if val == nil {
		return true
	}
	typ := val.GetType()
	if typ == nil {
		return true
	}
	return typ.GetTypeKind() == ssa.NullTypeKind
}

func (v *perlVisitor) visitRoot() {
	if v.ast == nil {
		return
	}
	for _, stmt := range v.ast.AllStatement() {
		if v.IsStop() || v.IsBlockFinish() {
			break
		}
		v.evalStatement(stmt)
	}
}

func (v *perlVisitor) evalStatement(stmt perlparser.IStatementContext) ssa.Value {
	if stmt == nil || v.IsStop() || v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	s, ok := stmt.(*perlparser.StatementContext)
	if !ok || s == nil {
		return v.EmitConstInstNil()
	}
	var val ssa.Value
	v.SetRange(stmt)
	if n := s.Expression_statement(); n != nil {
		if es, ok := n.(*perlparser.Expression_statementContext); ok && es != nil {
			val = v.eval(es.Expression())
		}
	} else if n := s.Subroutine_declaration_statement(); n != nil {
		if sd, ok := n.(*perlparser.Subroutine_declaration_statementContext); ok && sd != nil {
			v.visitSubroutine(sd)
		}
	} else if n := s.Conditional_statement(); n != nil {
		if cs, ok := n.(*perlparser.Conditional_statementContext); ok && cs != nil {
			val = v.visitConditionalStatement(cs)
		}
	} else if n := s.Given_statement(); n != nil {
		v.visitGiven(n)
	} else if n := s.Loop_statement(); n != nil {
		if ls, ok := n.(*perlparser.Loop_statementContext); ok && ls != nil {
			val = v.visitLoop(ls)
		}
	} else if n := s.Cstyle_for_statement(); n != nil {
		if cf, ok := n.(*perlparser.Cstyle_for_statementContext); ok && cf != nil {
			val = v.visitCStyleFor(cf)
		}
	} else if n := s.For_statement(); n != nil {
		if fs, ok := n.(*perlparser.For_statementContext); ok && fs != nil {
			val = v.visitForStatement(fs)
		}
	} else if n := s.Block_stmt(); n != nil {
		if bs, ok := n.(*perlparser.Block_stmtContext); ok && bs != nil {
			val = v.evalBlock(bs)
		}
	} else if n := s.Import_statement(); n != nil {
		if is, ok := n.(*perlparser.Import_statementContext); ok && is != nil {
			v.visitImport(is)
		}
	} else if n := s.Postfix_conditional_statement(); n != nil {
		if ps, ok := n.(*perlparser.Postfix_conditional_statementContext); ok && ps != nil {
			val = v.visitPostfixConditional(ps)
		}
	}
	if val == nil {
		val = v.EmitConstInstNil()
	}
	return val
}

func (v *perlVisitor) evalBlock(ctx perlparser.IBlock_stmtContext) ssa.Value {
	if ctx == nil || v.IsStop() || v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	b, ok := ctx.(*perlparser.Block_stmtContext)
	if !ok || b == nil {
		return v.EmitConstInstNil()
	}
	var last ssa.Value
	for _, stmt := range b.AllStatement() {
		if v.IsStop() || v.IsBlockFinish() {
			break
		}
		last = v.evalStatement(stmt)
	}
	if last == nil {
		last = v.EmitConstInstNil()
	}
	return last
}

func (v *perlVisitor) eval(ctx perlparser.IExpressionContext) ssa.Value {
	if ctx == nil || v.IsStop() || v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	v.SetRange(ctx)
	switch n := ctx.(type) {
	case *perlparser.ScalarContext:
		if n != nil {
			return v.readVariable(n.GetText())
		}
	case *perlparser.ArrayContext:
		if n != nil {
			return v.readVariable(n.GetText())
		}
	case *perlparser.HashContext:
		if n != nil {
			return v.readVariable(n.GetText())
		}
	case *perlparser.NumberContext:
		if n != nil {
			return v.numberValue(n.GetText())
		}
	case *perlparser.String_literalContext:
		if n != nil {
			return v.EmitConstInst(v.stringValue(n.GetText()))
		}
	case *perlparser.Qualified_barewordContext:
		if n != nil {
			return v.readVariable(strings.TrimSpace(n.GetText()))
		}
	case *perlparser.BarewordContext:
		if n != nil {
			txt := n.GetText()
			switch strings.ToLower(txt) {
			case "true":
				return v.EmitConstInst(true)
			case "false":
				return v.EmitConstInst(false)
			}
			return v.readVariable(txt)
		}
	case *perlparser.Variable_declarationContext:
		return v.evalVariableDeclaration(n)
	case *perlparser.Assignment_expressionContext:
		return v.evalAssignment(n)
	case *perlparser.Binary_expressionContext:
		return v.evalBinary(n)
	case *perlparser.Unary_expressionContext:
		return v.evalUnary(n)
	case *perlparser.Conditional_expressionContext:
		return v.evalConditional(n)
	case *perlparser.Function_call_expressionContext:
		return v.evalFunctionCall(n)
	case *perlparser.Ambiguous_function_call_expressionContext:
		return v.evalAmbiguousFunctionCall(n)
	case *perlparser.Builtin_call_expressionContext:
		return v.evalBuiltinCallExpression(n)
	case *perlparser.Method_call_expressionContext:
		return v.evalMethodCall(n)
	case *perlparser.Hash_element_expressionContext:
		obj, key := v.elementForContext(n)
		return v.readPerlMember(obj, key)
	case *perlparser.Array_element_expressionContext:
		obj, key := v.elementForContext(n)
		return v.readPerlMember(obj, key)
	case *perlparser.Hash_deref_expressionContext:
		obj, key := v.elementForContext(n)
		return v.readPerlMember(obj, key)
	case *perlparser.Array_deref_expressionContext:
		obj, key := v.elementForContext(n)
		return v.readPerlMember(obj, key)
	case *perlparser.Anonymous_hash_expressionContext:
		return v.evalAnonymousHash(n)
	case *perlparser.Anonymous_array_expressionContext:
		return v.evalAnonymousArray(n)
	case *perlparser.Parenthesized_expressionContext:
		if n == nil {
			return v.EmitConstInstNil()
		}
		if n.List_expression() == nil {
			return v.EmitConstInstNil()
		}
		return v.evalListValuesContext(n.List_expression())
	case *perlparser.Return_expressionContext:
		return v.evalReturn(n)
	case *perlparser.Postinc_expressionContext:
		return v.evalIncDec(n, false, true)
	case *perlparser.Postdec_expressionContext:
		return v.evalIncDec(n, false, false)
	case *perlparser.Preinc_expressionContext:
		return v.evalIncDec(n, true, true)
	case *perlparser.Predec_expressionContext:
		return v.evalIncDec(n, true, false)
	case *perlparser.Anonymous_sub_expressionContext:
		if n == nil {
			return v.EmitConstInstNil()
		}
		return v.evalBlock(n.GetBody())
	case *perlparser.Loopex_expressionContext:
		if n != nil {
			switch strings.ToLower(n.GetText()) {
			case "last":
				v.Break()
			case "next", "redo":
				v.Continue()
			}
		}
		return v.EmitConstInstNil()
	}
	return v.EmitConstInstNil()
}

func (v *perlVisitor) readVariable(name string) ssa.Value {
	if name == "" {
		return v.EmitConstInstNil()
	}
	if val := v.ReadValue(name); val != nil {
		return val
	}
	if len(name) > 1 {
		if val := v.ReadValue(name[1:]); val != nil {
			return val
		}
	}
	return v.EmitUndefined(name)
}

func (v *perlVisitor) assignName(name string, val ssa.Value) {
	if name == "" {
		return
	}
	val = v.nilValue(val)
	v.AssignVariable(v.CreateVariable(name), val)
	if fn, ok := ssa.ToFunction(val); ok && fn != nil {
		v.GetProgram().SetExportValue(name, fn)
	}
}

func (v *perlVisitor) numberValue(text string) ssa.Value {
	cleaned := strings.ReplaceAll(strings.TrimSpace(text), "_", "")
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

func (v *perlVisitor) stringValue(raw string) string {
	raw = strings.TrimSpace(raw)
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

func perlUnescape(s string) string {
	if len(s) < 2 || s[0] != '\\' {
		return s
	}
	switch s[1] {
	case 'n':
		return "\n"
	case 't':
		return "\t"
	case 'r':
		return "\r"
	case '\\':
		return "\\"
	case '"':
		return "\""
	case '\'':
		return "'"
	case '$':
		return "$"
	case '@':
		return "@"
	default:
		return s[1:2]
	}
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

func (v *perlVisitor) collectDeclNames(ctx perlparser.IDecl_varContext) []string {
	if ctx == nil {
		return nil
	}
	if d, ok := ctx.(*perlparser.Decl_varContext); ok && d != nil {
		children := d.AllDecl_var()
		if len(children) == 0 {
			txt := strings.TrimSpace(d.GetText())
			if txt != "" {
				return []string{txt}
			}
			return nil
		}
		var names []string
		for _, child := range children {
			names = append(names, v.collectDeclNames(child)...)
		}
		return names
	}
	return nil
}

func (v *perlVisitor) collectTargetNames(ctx perlparser.IExpressionContext) []string {
	if ctx == nil {
		return nil
	}
	switch n := ctx.(type) {
	case *perlparser.ScalarContext:
		if n != nil {
			return []string{n.GetText()}
		}
	case *perlparser.ArrayContext:
		if n != nil {
			return []string{n.GetText()}
		}
	case *perlparser.HashContext:
		if n != nil {
			return []string{n.GetText()}
		}
	case *perlparser.Variable_declarationContext:
		if n != nil {
			var names []string
			for _, dv := range n.AllDecl_var() {
				names = append(names, v.collectDeclNames(dv)...)
			}
			return names
		}
	case *perlparser.Parenthesized_expressionContext:
		if n != nil && n.List_expression() != nil {
			return v.collectListTargetNames(n.List_expression())
		}
	}
	return nil
}

func (v *perlVisitor) collectListTargetNames(ctx perlparser.IList_expressionContext) []string {
	var names []string
	if l, ok := ctx.(*perlparser.List_expressionContext); ok && l != nil {
		for _, expr := range l.AllExpression() {
			names = append(names, v.collectTargetNames(expr)...)
		}
	}
	return names
}

func (v *perlVisitor) evalVariableDeclaration(n *perlparser.Variable_declarationContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	var last ssa.Value = v.EmitConstInstNil()
	for _, dv := range n.AllDecl_var() {
		names := v.collectDeclNames(dv)
		for _, name := range names {
			v.AssignVariable(v.CreateVariable(name), v.EmitConstInstNil())
			last = v.ReadValue(name)
		}
	}
	if last == nil {
		last = v.EmitConstInstNil()
	}
	return last
}

func (v *perlVisitor) evalAssignment(n *perlparser.Assignment_expressionContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	left := n.GetLeft()
	right := n.GetRight()
	op := strings.TrimSpace(n.GetOperator().GetText())
	if left == nil {
		return v.eval(right)
	}
	if op != "=" {
		baseOp := strings.TrimSuffix(op, "=")
		rhs := v.eval(right)
		if op == "//=" {
			baseOp = "||"
		}
		cur := v.readAssignmentTarget(left)
		res := v.combineCompound(baseOp, cur, rhs)
		v.assignTarget(left, res)
		return res
	}
	if right == nil {
		return v.EmitConstInstNil()
	}
	// Single element/deref target.
	if v.isElementTarget(left) {
		val := v.eval(right)
		v.assignTarget(left, val)
		return val
	}
	targets := v.collectTargetNames(left)
	if len(targets) == 0 {
		val := v.eval(right)
		v.assignTarget(left, val)
		return val
	}
	singleArray := len(targets) == 1 && strings.HasPrefix(targets[0], "@")
	singleHash := len(targets) == 1 && strings.HasPrefix(targets[0], "%")
	if singleArray || singleHash || len(targets) > 1 {
		values := v.evalAssignmentValues(right, singleHash)
		if singleArray {
			container := v.makeArray(values)
			v.assignName(targets[0], container)
			return container
		}
		if singleHash {
			container := v.makeHash(values)
			v.assignName(targets[0], container)
			return container
		}
		var last ssa.Value = v.EmitConstInstNil()
		for i, name := range targets {
			var item ssa.Value = v.EmitConstInstNil()
			if i < len(values) {
				item = values[i]
			}
			v.assignName(name, item)
			last = item
		}
		return last
	}
	val := v.eval(right)
	if len(targets) == 1 {
		// `my $x = ...` declaration names become bound here.
		v.assignName(targets[0], val)
	}
	return val
}

func (v *perlVisitor) evalAssignmentValues(right perlparser.IExpressionContext, forHash bool) []ssa.Value {
	if right == nil {
		return nil
	}
	switch n := right.(type) {
	case *perlparser.Parenthesized_expressionContext:
		if n != nil && n.List_expression() != nil {
			return v.evalRawListValues(n.List_expression(), forHash)
		}
	}
	return []ssa.Value{v.eval(right)}
}

func (v *perlVisitor) evalRawListValues(ctx perlparser.IList_expressionContext, forHash bool) []ssa.Value {
	l, ok := ctx.(*perlparser.List_expressionContext)
	if !ok || l == nil {
		return nil
	}
	var vals []ssa.Value
	for _, expr := range l.AllExpression() {
		if _, isBare := expr.(*perlparser.BarewordContext); isBare && forHash && len(vals)%2 == 0 {
			vals = append(vals, v.EmitConstInst(expr.GetText()))
			continue
		}
		vals = append(vals, v.nilValue(v.eval(expr)))
	}
	return vals
}

func (v *perlVisitor) evalListValuesContext(ctx perlparser.IList_expressionContext) ssa.Value {
	values := v.evalRawListValues(ctx, false)
	if len(values) == 1 {
		return values[0]
	}
	return v.makeArray(values)
}

func (v *perlVisitor) makeArray(values []ssa.Value) ssa.Value {
	container := v.EmitMakeBuildWithType(ssa.NewSliceType(ssa.CreateAnyType()), nil, nil)
	for i, val := range values {
		key := v.EmitConstInst(int64(i))
		v.AssignVariable(v.CreateMemberCallVariable(container, key), v.nilValue(val))
	}
	if v.arrayLen == nil {
		v.arrayLen = make(map[int64]int64)
	}
	v.arrayLen[container.GetId()] = int64(len(values))
	return container
}

func (v *perlVisitor) makeHash(values []ssa.Value) ssa.Value {
	container := v.EmitMakeBuildWithType(ssa.NewMapType(ssa.CreateAnyType(), ssa.CreateAnyType()), nil, nil)
	if v.hashKeys == nil {
		v.hashKeys = make(map[int64][]ssa.Value)
	}
	for i := 0; i+1 < len(values); i += 2 {
		key := v.nilValue(values[i])
		val := v.nilValue(values[i+1])
		v.AssignVariable(v.CreateMemberCallVariable(container, key), val)
		v.hashKeys[container.GetId()] = append(v.hashKeys[container.GetId()], key)
	}
	return container
}

func (v *perlVisitor) evalAnonymousHash(n *perlparser.Anonymous_hash_expressionContext) ssa.Value {
	if n == nil || n.List_expression() == nil {
		return v.makeHash(nil)
	}
	values := v.evalRawListValues(n.List_expression(), true)
	return v.makeHash(values)
}

func (v *perlVisitor) evalAnonymousArray(n *perlparser.Anonymous_array_expressionContext) ssa.Value {
	if n == nil || n.List_expression() == nil {
		return v.makeArray(nil)
	}
	values := v.evalRawListValues(n.List_expression(), false)
	return v.makeArray(values)
}

func (v *perlVisitor) combineCompound(op string, cur, rhs ssa.Value) ssa.Value {
	cur = v.nilValue(cur)
	rhs = v.nilValue(rhs)
	switch op {
	case "+":
		return v.EmitBinOp(ssa.OpAdd, cur, rhs)
	case "-":
		return v.EmitBinOp(ssa.OpSub, cur, rhs)
	case "*":
		return v.EmitBinOp(ssa.OpMul, cur, rhs)
	case "/":
		return v.EmitBinOp(ssa.OpDiv, cur, rhs)
	case "%":
		return v.EmitBinOp(ssa.OpMod, cur, rhs)
	case ".":
		return v.EmitBinOp(ssa.OpAdd, cur, rhs)
	case "x":
		return v.EmitBinOp(ssa.OpMul, cur, rhs)
	case "&&":
		return v.EmitBinOp(ssa.OpLogicAnd, cur, rhs)
	case "||":
		return v.EmitBinOp(ssa.OpLogicOr, cur, rhs)
	default:
		return rhs
	}
}

func (v *perlVisitor) readAssignmentTarget(ctx perlparser.IExpressionContext) ssa.Value {
	if ctx == nil {
		return v.EmitConstInstNil()
	}
	if v.isElementTarget(ctx) {
		obj, key := v.elementForContext(ctx)
		return v.readPerlMember(obj, key)
	}
	names := v.collectTargetNames(ctx)
	if len(names) > 0 {
		return v.nilValue(v.readVariable(names[0]))
	}
	return v.nilValue(v.eval(ctx))
}

func (v *perlVisitor) assignTarget(ctx perlparser.IExpressionContext, val ssa.Value) {
	if ctx == nil {
		return
	}
	if v.isElementTarget(ctx) {
		obj, key := v.elementForContext(ctx)
		v.writePerlMember(obj, key, val)
		return
	}
	names := v.collectTargetNames(ctx)
	for _, name := range names {
		v.assignName(name, val)
	}
}

func (v *perlVisitor) isElementTarget(ctx perlparser.IExpressionContext) bool {
	switch ctx.(type) {
	case *perlparser.Hash_element_expressionContext, *perlparser.Array_element_expressionContext,
		*perlparser.Hash_deref_expressionContext, *perlparser.Array_deref_expressionContext:
		return true
	}
	return false
}

func (v *perlVisitor) containerForElement(base perlparser.IExpressionContext, sigil string) ssa.Value {
	if base == nil {
		return v.EmitEmptyContainer()
	}
	var name string
	switch b := base.(type) {
	case *perlparser.ScalarContext:
		name = b.GetText()
	case *perlparser.ArrayContext:
		name = b.GetText()
	case *perlparser.HashContext:
		name = b.GetText()
	case *perlparser.Variable_declarationContext:
		if names := v.collectTargetNames(b); len(names) == 1 {
			name = names[0]
		}
	}
	if strings.HasPrefix(name, "$") && len(name) > 1 {
		containerName := sigil + name[1:]
		obj := v.PeekValue(containerName)
		if obj == nil || obj.GetType() == nil || obj.GetType().GetTypeKind() == ssa.NullTypeKind {
			obj = v.EmitEmptyContainer()
			v.assignName(containerName, obj)
		}
		return obj
	}
	if strings.HasPrefix(name, sigil) {
		obj := v.PeekValue(name)
		if obj == nil || obj.GetType() == nil || obj.GetType().GetTypeKind() == ssa.NullTypeKind {
			obj = v.EmitEmptyContainer()
			v.assignName(name, obj)
		}
		return obj
	}
	return v.nilValue(v.eval(base))
}

func (v *perlVisitor) isPerlMemberTarget(obj ssa.Value) bool {
	if obj == nil {
		return false
	}
	if _, ok := ssa.ToMake(obj); ok {
		return true
	}
	if typ := obj.GetType(); typ != nil {
		if bp, ok := ssa.ToBluePrintType(typ); ok && bp != nil {
			return true
		}
	}
	return false
}

func (v *perlVisitor) ensurePerlBlueprintMember(obj, key ssa.Value) {
	if obj == nil || obj.GetType() == nil || key == nil {
		return
	}
	bp, ok := ssa.ToBluePrintType(obj.GetType())
	if !ok || bp == nil {
		return
	}
	keyName := ssa.GetKeyString(key)
	if keyName == "" {
		keyName = key.String()
	}
	if keyName != "" && bp.GetNormalMember(keyName) == nil {
		bp.RegisterNormalMember(keyName, v.EmitUndefined(keyName), false)
	}
}

func (v *perlVisitor) readPerlMember(obj, key ssa.Value) ssa.Value {
	if obj == nil || perlNullValue(obj) {
		return v.EmitConstInstNil()
	}
	if obj.IsParameter() || v.isPerlMemberTarget(obj) {
		v.ensurePerlBlueprintMember(obj, key)
		return v.nilValue(v.ReadMemberCallValue(obj, key))
	}
	return v.nilValue(v.callRuntime("__perl_member_get", []ssa.Value{obj, key}))
}

func (v *perlVisitor) writePerlMember(obj, key, val ssa.Value) {
	if obj == nil || perlNullValue(obj) || key == nil {
		return
	}
	if v.isPerlMemberTarget(obj) {
		v.ensurePerlBlueprintMember(obj, key)
		if variable := v.CreateMemberCallVariable(obj, key); variable != nil {
			v.AssignVariable(variable, v.nilValue(val))
		}
		return
	}
	v.callRuntime("__perl_member_set", []ssa.Value{obj, key, v.nilValue(val)})
}

func (v *perlVisitor) evalKey(expr perlparser.IExpressionContext) ssa.Value {
	if expr == nil {
		return v.EmitConstInstNil()
	}
	if bw, ok := expr.(*perlparser.BarewordContext); ok && bw != nil {
		return v.EmitConstInst(bw.GetText())
	}
	return v.nilValue(v.eval(expr))
}

func (v *perlVisitor) elementForContext(ctx perlparser.IExpressionContext) (ssa.Value, ssa.Value) {
	switch n := ctx.(type) {
	case *perlparser.Hash_element_expressionContext:
		if n == nil {
			return v.EmitEmptyContainer(), v.EmitConstInstNil()
		}
		obj := v.containerForElement(n.GetHash(), "%")
		key := v.evalKey(n.GetKey())
		return obj, key
	case *perlparser.Array_element_expressionContext:
		if n == nil {
			return v.EmitEmptyContainer(), v.EmitConstInstNil()
		}
		obj := v.containerForElement(n.GetArray(), "@")
		key := v.nilValue(v.eval(n.GetIndex()))
		return obj, key
	case *perlparser.Hash_deref_expressionContext:
		if n == nil {
			return v.EmitEmptyContainer(), v.EmitConstInstNil()
		}
		obj := v.nilValue(v.eval(n.GetInvocant()))
		key := v.evalKey(n.GetKey())
		return obj, key
	case *perlparser.Array_deref_expressionContext:
		if n == nil {
			return v.EmitEmptyContainer(), v.EmitConstInstNil()
		}
		obj := v.nilValue(v.eval(n.GetInvocant()))
		key := v.nilValue(v.eval(n.GetIndex()))
		return obj, key
	}
	return v.EmitEmptyContainer(), v.EmitConstInstNil()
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
	case "==", "eq", "=~", "<=>":
		return ssa.OpEq
	case "!=", "ne", "!~":
		return ssa.OpNotEq
	case "<", "lt":
		return ssa.OpLt
	case "<=", "le":
		return ssa.OpLtEq
	case ">", "gt":
		return ssa.OpGt
	case ">=", "ge":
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

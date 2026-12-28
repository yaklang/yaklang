package perl2ssa

import (
	"fmt"
	"strings"

	perlparser "github.com/yaklang/yaklang/common/yak/perl/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (v *perlVisitor) evalUnary(n *perlparser.Unary_expressionContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	op := ""
	if tok := n.GetOperator(); tok != nil {
		op = tok.GetText()
	}
	val := v.nilValue(v.eval(n.GetOperand()))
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

func (v *perlVisitor) evalBinary(n *perlparser.Binary_expressionContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	op := ""
	if tok := n.GetOperator(); tok != nil {
		op = tok.GetText()
	}
	leftCtx := n.GetLeft()
	rightCtx := n.GetRight()
	if op == "&&" || op == "and" || op == "||" || op == "or" || op == "//" {
		left := v.nilValue(v.eval(leftCtx))
		isAnd := op == "&&" || op == "and"
		if v.IsBlockFinish() {
			return v.EmitConstInstNil()
		}
		if c, ok := ssa.ToConstInst(left); ok && c != nil {
			truth := true
			switch raw := c.GetRawValue().(type) {
			case bool:
				truth = raw
			case string:
				truth = raw != ""
			case int64:
				truth = raw != 0
			case int:
				truth = raw != 0
			case float64:
				truth = raw != 0
			case nil:
				truth = false
			}
			if truth == isAnd {
				return v.nilValue(v.eval(rightCtx))
			}
			return left
		}
		tmp := fmt.Sprintf("__logic_%d", n.GetSourceInterval().Start)
		v.AssignVariable(v.CreateVariable(tmp), left)
		ib := v.CreateIfBuilder()
		if isAnd {
			ib.SetCondition(func() ssa.Value { return left }, func() {
				v.assignName(tmp, v.eval(rightCtx))
			})
		} else {
			ib.SetCondition(func() ssa.Value { return left }, func() {
				v.assignName(tmp, left)
			})
			ib.SetElse(func() {
				v.assignName(tmp, v.eval(rightCtx))
			})
		}
		ib.Build()
		return v.lookupTemp(tmp)
	}
	left := v.nilValue(v.eval(leftCtx))
	right := v.nilValue(v.eval(rightCtx))
	if op == ".." {
		return v.EmitEmptyContainer()
	}
	return v.EmitBinOp(v.opcode(op), left, right)
}

func (v *perlVisitor) evalConditional(n *perlparser.Conditional_expressionContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	tmp := fmt.Sprintf("__cond_%d", n.GetSourceInterval().Start)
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

func (v *perlVisitor) lookupTemp(name string) ssa.Value {
	if val := v.ReadValue(name); val != nil {
		return val
	}
	return v.EmitUndefined(name)
}

func (v *perlVisitor) evalIncDec(ctx perlparser.IExpressionContext, pre, inc bool) ssa.Value {
	operand := ctx
	switch n := ctx.(type) {
	case *perlparser.Postinc_expressionContext:
		operand = n.GetOperand()
	case *perlparser.Postdec_expressionContext:
		operand = n.GetOperand()
	case *perlparser.Preinc_expressionContext:
		operand = n.GetOperand()
	case *perlparser.Predec_expressionContext:
		operand = n.GetOperand()
	}
	cur := v.readAssignmentTarget(operand)
	one := v.EmitConstInst(int64(1))
	var val ssa.Value
	if inc {
		val = v.EmitBinOp(ssa.OpAdd, cur, one)
	} else {
		val = v.EmitBinOp(ssa.OpSub, cur, one)
	}
	v.assignTarget(operand, val)
	if pre {
		return val
	}
	return cur
}

func (v *perlVisitor) evalReturn(n *perlparser.Return_expressionContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	if expr := n.Expression(); expr != nil {
		val := v.nilValue(v.eval(expr))
		if v.Function != v.root {
			v.EmitReturn([]ssa.Value{val})
		}
		return v.EmitConstInstNil()
	}
	if v.Function != v.root {
		v.EmitReturn(nil)
	}
	return v.EmitConstInstNil()
}

func (v *perlVisitor) evalArguments(list perlparser.IList_expressionContext) []ssa.Value {
	if list == nil {
		return nil
	}
	return v.evalRawListValues(list, false)
}

func (v *perlVisitor) callByName(name string, args []ssa.Value) ssa.Value {
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	if args == nil {
		args = []ssa.Value{}
	}
	switch name {
	case "print", "println", "say":
		var last ssa.Value
		for _, arg := range args {
			last = v.callRuntime("println", []ssa.Value{arg})
		}
		if last == nil {
			last = v.callRuntime("println", nil)
		}
		return last
	case "bless":
		if len(args) > 0 {
			obj := args[0]
			if obj != nil && len(args) > 1 {
				if c, ok := ssa.ToConstInst(args[1]); ok && c != nil {
					if className, ok := c.GetRawValue().(string); ok {
						if bp := v.ensurePackageIfExists(className); bp != nil {
							obj.SetType(bp)
						}
					}
				}
			}
			return v.nilValue(obj)
		}
		return v.EmitConstInstNil()
	case "defined", "scalar", "ref":
		if len(args) > 0 {
			return v.nilValue(args[0])
		}
		return v.EmitConstInstNil()
	case "push":
		if len(args) > 0 && args[0] != nil && !perlNullValue(args[0]) {
			arr := args[0]
			if v.arrayLen == nil {
				v.arrayLen = make(map[int64]int64)
			}
			idx := v.arrayLen[arr.GetId()]
			for _, item := range args[1:] {
				key := v.EmitConstInst(idx)
				v.writePerlMember(arr, key, item)
				idx++
			}
			v.arrayLen[arr.GetId()] = idx
			return arr
		}
		return v.EmitConstInstNil()
	case "pop":
		if len(args) > 0 && args[0] != nil {
			arr := args[0]
			n := v.arrayLen[arr.GetId()]
			if n <= 0 {
				return v.EmitConstInstNil()
			}
			n--
			v.arrayLen[arr.GetId()] = n
			return v.readPerlMember(arr, v.EmitConstInst(n))
		}
		return v.EmitConstInstNil()
	case "shift":
		if len(args) > 0 && args[0] != nil {
			arr := args[0]
			if v.arrayLen[arr.GetId()] > 0 {
				val := v.readPerlMember(arr, v.EmitConstInst(int64(0)))
				if val != nil {
					return val
				}
			}
			return v.EmitConstInstNil()
		}
		return v.EmitConstInstNil()
	case "keys":
		if len(args) > 0 && args[0] != nil {
			h := args[0]
			vals := v.hashKeys[h.GetId()]
			if len(vals) == 0 {
				return v.EmitEmptyContainer()
			}
			return v.makeArray(append([]ssa.Value(nil), vals...))
		}
		return v.EmitEmptyContainer()
	case "values":
		if len(args) > 0 && args[0] != nil {
			h := args[0]
			var vals []ssa.Value
			for _, key := range v.hashKeys[h.GetId()] {
				vals = append(vals, v.readPerlMember(h, key))
			}
			return v.makeArray(vals)
		}
		return v.EmitEmptyContainer()
	case "length":
		if len(args) > 0 && args[0] != nil {
			if c, ok := ssa.ToConstInst(args[0]); ok && c != nil {
				if s, ok := c.GetRawValue().(string); ok {
					return v.EmitConstInst(int64(len(s)))
				}
			}
			return v.callRuntime("length", args)
		}
		return v.EmitConstInst(int64(0))
	case "int":
		if len(args) > 0 && args[0] != nil {
			if c, ok := ssa.ToConstInst(args[0]); ok && c != nil {
				if f, ok := c.GetRawValue().(float64); ok {
					return v.EmitConstInst(int64(f))
				}
			}
			return v.nilValue(args[0])
		}
		return v.EmitConstInstNil()
	case "abs", "sqrt", "uc", "lc", "chomp", "chop", "join", "split", "sprintf", "die", "warn", "each":
		if len(args) > 0 {
			return v.callRuntime(name, args)
		}
		return v.callRuntime(name, nil)
	}
	target := v.ReadValue(name)
	if target == nil {
		target = v.EmitUndefined(name)
	}
	return v.EmitCall(v.NewCall(target, args))
}

func (v *perlVisitor) callRuntime(name string, args []ssa.Value) ssa.Value {
	if args == nil {
		args = []ssa.Value{}
	}
	target := v.ReadValue(name)
	if target == nil {
		target = v.EmitUndefined(name)
	}
	return v.EmitCall(v.NewCall(target, args))
}

func (v *perlVisitor) ensureCollectionTarget(name string) ssa.Value {
	if name == "" {
		return nil
	}
	cur := v.ReadValue(name)
	if perlNullValue(cur) {
		cur = v.EmitEmptyContainer()
		v.assignName(name, cur)
	}
	return cur
}

func (v *perlVisitor) evalBuiltinCallExpression(n *perlparser.Builtin_call_expressionContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	name := ""
	if n.GetFunction() != nil {
		name = strings.TrimSpace(n.GetFunction().GetText())
	}
	switch name {
	case "push", "pop", "shift", "unshift", "keys", "values", "each":
		if list, ok := n.GetArguments().(*perlparser.List_expressionContext); ok && list != nil {
			for i, expr := range list.AllExpression() {
				if i > 0 {
					break
				}
				for _, target := range v.collectTargetNames(expr) {
					if strings.HasPrefix(target, "@") || strings.HasPrefix(target, "%") {
						v.ensureCollectionTarget(target)
					}
				}
			}
		}
	}
	args := v.evalArguments(n.GetArguments())
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	return v.callByName(name, args)
}

func (v *perlVisitor) evalFunctionCall(n *perlparser.Function_call_expressionContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	name := strings.TrimSpace(n.GetFunction().GetText())
	args := v.evalArguments(n.GetArguments())
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	if (name == "print" || name == "say" || name == "println") && len(args) == 0 {
		return v.callRuntime("println", nil)
	}
	return v.callByName(name, args)
}

func (v *perlVisitor) evalAmbiguousFunctionCall(n *perlparser.Ambiguous_function_call_expressionContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	name := ""
	if n.GetFunction() != nil {
		name = strings.TrimSpace(n.GetFunction().GetText())
	}
	args := v.evalArguments(n.GetArguments())
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	return v.callByName(name, args)
}

func (v *perlVisitor) evalMethodCall(n *perlparser.Method_call_expressionContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	method := ""
	if n.GetMethod() != nil {
		method = strings.TrimSpace(n.GetMethod().GetText())
	}
	args := v.evalArguments(n.GetArguments())
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	var receiver ssa.Value
	var bp *ssa.Blueprint
	if bw, ok := n.GetInvocant().(*perlparser.BarewordContext); ok && bw != nil {
		className := bw.GetText()
		if p := v.ensurePackageIfExists(className); p != nil {
			bp = p
			receiver = v.EmitConstInst(className)
		}
	} else if qb, ok := n.GetInvocant().(*perlparser.Qualified_barewordContext); ok && qb != nil {
		className := strings.TrimSpace(qb.GetText())
		if p := v.ensurePackageIfExists(className); p != nil {
			bp = p
			receiver = v.EmitConstInst(className)
		}
	}
	if receiver == nil {
		receiver = v.nilValue(v.eval(n.GetInvocant()))
	}
	if bp == nil && receiver != nil && receiver.GetType() != nil {
		if p, ok := ssa.ToBluePrintType(receiver.GetType()); ok && p != nil {
			bp = p
		}
	}
	var target *ssa.Function
	if bp == nil {
		bp = perlBlueprintFromValue(receiver, nil)
	}
	if bp != nil {
		if raw := bp.GetStaticMethod(method); raw != nil {
			if fn, ok := ssa.ToFunction(raw); ok && fn != nil {
				target = fn
			}
		}
		if target == nil {
			if raw := bp.GetNormalMethod(method); raw != nil {
				if fn, ok := ssa.ToFunction(raw); ok && fn != nil {
					target = fn
				}
			}
		}
	}
	if target == nil {
		if fn, owner := v.findPackageMethod(method); fn != nil {
			target = fn
			bp = owner
		}
	}
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	if target != nil {
		res := v.EmitCallWithReceiver(v.NewCall(target, args), receiver)
		if method == "new" && bp != nil && res != nil {
			res.SetType(bp)
		}
		return res
	}
	var targetVal ssa.Value
	if v.isPerlMemberTarget(receiver) {
		targetVal = v.ReadMemberCallValue(receiver, v.EmitConstInst(method))
	}
	if targetVal == nil {
		targetVal = v.EmitUndefined(method)
	}
	return v.EmitCallWithReceiver(v.NewCall(targetVal, args), receiver)
}

func (v *perlVisitor) ensurePackage(name string) *ssa.Blueprint {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	if v.packages == nil {
		v.packages = make(map[string]*ssa.Blueprint)
	}
	if bp := v.packages[name]; bp != nil {
		return bp
	}
	bp := v.GetBluePrint(name)
	if bp == nil {
		bp = v.CreateBlueprint(name)
	}
	if bp == nil {
		return nil
	}
	v.packages[name] = bp
	if v.PeekValue(name) == nil && bp.Container() != nil {
		v.assignName(name, bp.Container())
	}
	return bp
}

func (v *perlVisitor) ensurePackageIfExists(name string) *ssa.Blueprint {
	if v.packages == nil {
		return nil
	}
	return v.packages[name]
}

func (v *perlVisitor) visitImport(n *perlparser.Import_statementContext) {
	if n == nil {
		return
	}
	text := strings.TrimSpace(n.GetText())
	if n.PACKAGE() == nil {
		return
	}
	text = strings.TrimPrefix(text, "package")
	text = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(text), ";"))
	if fields := strings.Fields(text); len(fields) > 0 {
		text = strings.TrimSuffix(fields[0], ";")
	}
	if text == "" {
		return
	}
	v.currentPackage = text
	v.ensurePackage(text)
}

func (v *perlVisitor) extractSubParams(body perlparser.IBlock_stmtContext) ([]string, perlparser.IStatementContext) {
	if body == nil {
		return nil, nil
	}
	b, ok := body.(*perlparser.Block_stmtContext)
	if !ok || b == nil {
		return nil, nil
	}
	for _, stmt := range b.AllStatement() {
		if stmt == nil {
			continue
		}
		s, ok := stmt.(*perlparser.StatementContext)
		if !ok || s == nil || s.Expression_statement() == nil {
			continue
		}
		es, ok := s.Expression_statement().(*perlparser.Expression_statementContext)
		if !ok || es == nil {
			continue
		}
		assign, ok := es.Expression().(*perlparser.Assignment_expressionContext)
		if !ok || assign == nil || assign.GetLeft() == nil || assign.GetRight() == nil {
			continue
		}
		if _, ok := assign.GetLeft().(*perlparser.Variable_declarationContext); !ok {
			continue
		}
		rightText := strings.TrimSpace(assign.GetRight().GetText())
		if rightText != "@_" && !strings.Contains(rightText, "shift") {
			continue
		}
		names := v.collectTargetNames(assign.GetLeft())
		if len(names) > 0 {
			return names, stmt
		}
	}
	return nil, nil
}

func (v *perlVisitor) visitSubroutine(n *perlparser.Subroutine_declaration_statementContext) {
	if n == nil {
		return
	}
	name := ""
	if n.GetName() != nil {
		name = strings.TrimSpace(n.GetName().GetText())
	}
	if name == "" {
		name = "anonymous"
	}
	packageName := v.currentPackage
	simpleName := name
	if idx := strings.LastIndex(name, "::"); idx >= 0 {
		packageName = name[:idx]
		simpleName = name[idx+2:]
		v.ensurePackage(packageName)
	}
	body := n.GetBody()
	params, paramStmt := v.extractSubParams(body)
	fn := v.NewFunc(simpleName)
	var owner *ssa.Blueprint
	if packageName != "" {
		owner = v.ensurePackage(packageName)
		if owner != nil {
			owner.RegisterStaticMethodExact(simpleName, fn, false)
			owner.RegisterNormalMethodExact(simpleName, fn, false)
		}
	}
	prev := v.FunctionBuilder
	v.FunctionBuilder = v.PushFunction(fn)
	if owner != nil {
		v.FunctionBuilder.MarkedThisClassBlueprint = owner
	}
	for _, p := range params {
		v.NewParam(p)
	}
	var last ssa.Value
	if body != nil {
		if b, ok := body.(*perlparser.Block_stmtContext); ok && b != nil {
			for _, stmt := range b.AllStatement() {
				if stmt == paramStmt || v.IsStop() || v.IsBlockFinish() {
					continue
				}
				last = v.evalStatement(stmt)
			}
		}
	}
	if !v.IsBlockFinish() && !v.IsStop() {
		v.EmitReturn([]ssa.Value{v.nilValue(last)})
	}
	v.Finish()
	v.FunctionBuilder = v.PopFunction()
	v.FunctionBuilder = prev
	if simpleName != "" && simpleName != "anonymous" {
		v.assignName(simpleName, fn)
		if packageName != "" {
			v.assignName(packageName+"::"+simpleName, fn)
		}
		v.GetProgram().SetExportValue(simpleName, fn)
	}
}

func perlBlueprintFromValue(val ssa.Value, seen map[int64]struct{}) *ssa.Blueprint {
	if val == nil {
		return nil
	}
	if seen == nil {
		seen = make(map[int64]struct{})
	}
	if id := val.GetId(); id != 0 {
		if _, ok := seen[id]; ok {
			return nil
		}
		seen[id] = struct{}{}
	}
	if bp := perlBlueprintFromType(val.GetType(), seen); bp != nil {
		return bp
	}
	if phi, ok := ssa.ToPhi(val); ok && phi != nil {
		for _, edge := range phi.GetValues() {
			if bp := perlBlueprintFromValue(edge, seen); bp != nil {
				return bp
			}
		}
	}
	return nil
}

func perlBlueprintFromType(typ ssa.Type, seen map[int64]struct{}) *ssa.Blueprint {
	if typ == nil {
		return nil
	}
	if bp, ok := ssa.ToBluePrintType(typ); ok && bp != nil {
		return bp
	}
	if or, ok := ssa.ToOrType(typ); ok && or != nil {
		for _, sub := range or.GetTypes() {
			if bp, ok := ssa.ToBluePrintType(sub); ok && bp != nil {
				return bp
			}
		}
	}
	return nil
}

func (v *perlVisitor) findPackageMethod(method string) (*ssa.Function, *ssa.Blueprint) {
	if method == "" || len(v.packages) == 0 {
		return nil, nil
	}
	var found *ssa.Function
	var owner *ssa.Blueprint
	for _, bp := range v.packages {
		if bp == nil {
			continue
		}
		for _, raw := range []ssa.Value{bp.GetStaticMethod(method), bp.GetNormalMethod(method)} {
			if raw == nil {
				continue
			}
			fn, ok := ssa.ToFunction(raw)
			if !ok || fn == nil {
				continue
			}
			if found != nil && found != fn {
				return nil, nil
			}
			found = fn
			owner = bp
		}
	}
	return found, owner
}

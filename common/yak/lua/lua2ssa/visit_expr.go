package lua2ssa

import (
	"strconv"
	"strings"

	luaparser "github.com/yaklang/yaklang/common/yak/antlr4Lua/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type luaAccess struct {
	value  ssa.Value
	name   string
	object ssa.Value
	key    ssa.Value
	member bool
}

func (b *singleFileBuilder) VisitExp(raw luaparser.IExpContext) ssa.Value {
	return b.visitAdjustedExp(raw, false)
}

// A call yields a single value in scalar positions. Only the final
// unparenthesized call in an expression list can expand all results.
func (b *singleFileBuilder) visitAdjustedExp(raw luaparser.IExpContext, expand bool) ssa.Value {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}
	exp, ok := raw.(*luaparser.ExpContext)
	if !ok || exp == nil {
		return nil
	}
	recoverRange := b.SetRange(exp)
	defer recoverRange()

	switch {
	case exp.Nil() != nil:
		return b.EmitConstInstNil()
	case exp.True() != nil:
		return b.EmitConstInst(true)
	case exp.False() != nil:
		return b.EmitConstInst(false)
	case exp.Number() != nil:
		return b.evalNumber(exp.Number())
	case exp.String_() != nil:
		return b.EmitConstInst(luaStringValue(exp.String_().GetText()))
	case exp.Ellipsis() != nil:
		if value := b.ReadValue("..."); value != nil {
			if !expand {
				return b.ReadMemberCallValue(value, b.EmitConstInstPlaceholder(0))
			}
			return value
		}
		return b.EmitUndefined("...")
	case exp.Functiondef() != nil:
		def, ok := exp.Functiondef().(*luaparser.FunctiondefContext)
		if !ok || def == nil {
			return b.EmitUndefined(exp.GetText())
		}
		return b.buildFunction("anonymous", def.Funcbody(), false, false)
	case exp.Prefixexp() != nil:
		value := b.evalPrefixexp(exp.Prefixexp())
		if !expand && exp.Prefixexp().NameAndArgs(0) != nil {
			if expanded, ok := b.forwardedResults(value, 1); ok {
				if len(expanded) == 0 {
					return b.EmitConstInstNil()
				}
				return expanded[0]
			}
			if call, n := luaTuple(value); n > 0 {
				call.Unpack = true
				return b.ReadMemberCallValue(call, b.EmitConstInstPlaceholder(0))
			}
		}
		return value
	case exp.Tableconstructor() != nil:
		return b.evalTable(exp.Tableconstructor())
	case exp.OperatorUnary() != nil:
		operand := b.visitExpAt(exp, 0)
		return b.evalUnary(exp.OperatorUnary().GetText(), operand)
	}

	if exp.OperatorAnd() != nil || exp.OperatorOr() != nil {
		left := b.visitExpAt(exp, 0)
		return b.BuildLuaLogical(left, func() ssa.Value {
			return b.visitExpAt(exp, 1)
		}, exp.OperatorAnd() != nil)
	}
	if len(exp.AllExp()) >= 2 {
		left := b.visitExpAt(exp, 0)
		right := b.visitExpAt(exp, 1)
		return b.evalBinary(exp, left, right)
	}
	return b.EmitUndefined(exp.GetText())
}

func (b *singleFileBuilder) visitExpAt(exp *luaparser.ExpContext, index int) ssa.Value {
	if exp == nil || index < 0 || index >= len(exp.AllExp()) {
		return nil
	}
	return b.VisitExp(exp.Exp(index))
}

func (b *singleFileBuilder) evalUnary(operator string, operand ssa.Value) ssa.Value {
	if operand == nil {
		operand = b.EmitConstInstNil()
	}
	switch operator {
	case "not":
		return b.EmitUnOp(ssa.OpNot, operand)
	case "-":
		return b.EmitUnOp(ssa.OpNeg, operand)
	case "~":
		return b.EmitUnOp(ssa.OpBitwiseNot, operand)
	case "#":
		// TODO(ssa-lua): runtime table/string length is not lowered; only constant strings are folded.
		if constant, ok := operand.(*ssa.ConstInst); ok {
			if text, ok := constant.GetRawValue().(string); ok {
				return b.EmitConstInst(int64(len(text)))
			}
		}
		return b.EmitUndefined("#")
	default:
		return b.EmitUndefined("lua-unary:" + operator)
	}
}

func (b *singleFileBuilder) evalBinary(exp *luaparser.ExpContext, left, right ssa.Value) ssa.Value {
	if left == nil {
		left = b.EmitConstInstNil()
	}
	if right == nil {
		right = b.EmitConstInstNil()
	}
	operator := ""
	switch {
	case exp.OperatorPower() != nil:
		operator = exp.OperatorPower().GetText()
	case exp.OperatorMulDivMod() != nil:
		operator = exp.OperatorMulDivMod().GetText()
	case exp.OperatorAddSub() != nil:
		operator = exp.OperatorAddSub().GetText()
	case exp.OperatorStrcat() != nil:
		operator = exp.OperatorStrcat().GetText()
	case exp.OperatorComparison() != nil:
		operator = exp.OperatorComparison().GetText()
	case exp.OperatorAnd() != nil:
		operator = exp.OperatorAnd().GetText()
	case exp.OperatorOr() != nil:
		operator = exp.OperatorOr().GetText()
	case exp.OperatorBitwise() != nil:
		operator = exp.OperatorBitwise().GetText()
	}
	return b.EmitBinOp(luaBinaryOpcode(operator), left, right)
}

func luaBinaryOpcode(operator string) ssa.BinaryOpcode {
	switch operator {
	case "+":
		return ssa.OpAdd
	case "-":
		return ssa.OpSub
	case "*":
		return ssa.OpMul
	case "/":
		return ssa.OpDiv
	case "//":
		return ssa.OpDiv
	case "%":
		return ssa.OpMod
	case "^":
		return ssa.OpPow
	case "..":
		return ssa.OpAdd
	case "<":
		return ssa.OpLt
	case ">":
		return ssa.OpGt
	case "<=":
		return ssa.OpLtEq
	case ">=":
		return ssa.OpGtEq
	case "~=":
		return ssa.OpNotEq
	case "==":
		return ssa.OpEq
	case "and":
		return ssa.OpAnd
	case "or":
		return ssa.OpOr
	case "&":
		return ssa.OpAnd
	case "|":
		return ssa.OpOr
	case "~":
		return ssa.OpXor
	case "<<":
		return ssa.OpShl
	case ">>":
		return ssa.OpShr
	default:
		return ssa.OpAdd
	}
}

func (b *singleFileBuilder) evalNumber(raw luaparser.INumberContext) ssa.Value {
	if raw == nil {
		return b.EmitConstInstNil()
	}
	text := raw.GetText()
	if integer, err := strconv.ParseInt(text, 0, 64); err == nil {
		return b.EmitConstInst(integer)
	}
	if floating, err := strconv.ParseFloat(text, 64); err == nil {
		return b.EmitConstInst(floating)
	}
	return b.EmitConstInst(text)
}

func luaStringValue(text string) string {
	if strings.HasPrefix(text, "[[") && strings.HasSuffix(text, "]]") {
		value := strings.TrimSuffix(strings.TrimPrefix(text, "[["), "]]")
		return strings.TrimPrefix(value, "\n")
	}
	if len(text) >= 2 {
		if unquoted, err := strconv.Unquote(text); err == nil {
			return unquoted
		}
		return strings.Trim(text, "\"'")
	}
	return text
}

func (b *singleFileBuilder) evalVarOrExp(raw luaparser.IVarOrExpContext) ssa.Value {
	ctx, ok := raw.(*luaparser.VarOrExpContext)
	if !ok || ctx == nil {
		return nil
	}
	if ctx.Var_() != nil {
		return b.evalVar(ctx.Var_(), false).value
	}
	if ctx.Exp() != nil {
		return b.VisitExp(ctx.Exp())
	}
	return nil
}

func (b *singleFileBuilder) evalPrefixexp(raw luaparser.IPrefixexpContext) ssa.Value {
	ctx, ok := raw.(*luaparser.PrefixexpContext)
	if !ok || ctx == nil {
		return nil
	}
	recoverRange := b.SetRange(ctx)
	defer recoverRange()

	value := b.evalVarOrExp(ctx.VarOrExp())
	access := luaAccess{value: value}
	for _, call := range ctx.AllNameAndArgs() {
		access.value = b.applyNameAndArgs(access.value, call)
		access.member = false
		access.name = ""
	}
	return access.value
}

func (b *singleFileBuilder) VisitFunctioncall(raw luaparser.IFunctioncallContext) ssa.Value {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}
	call, ok := raw.(*luaparser.FunctioncallContext)
	if !ok || call == nil {
		return nil
	}
	recoverRange := b.SetRange(call)
	defer recoverRange()

	value := b.evalVarOrExp(call.VarOrExp())
	for _, nameAndArgs := range call.AllNameAndArgs() {
		value = b.applyNameAndArgs(value, nameAndArgs)
	}
	return value
}

func (b *singleFileBuilder) applyNameAndArgs(base ssa.Value, raw luaparser.INameAndArgsContext) ssa.Value {
	ctx, ok := raw.(*luaparser.NameAndArgsContext)
	if !ok || ctx == nil {
		return base
	}
	target := base
	var receiver ssa.Value
	if ctx.Colon() != nil && ctx.NAME() != nil {
		if target == nil {
			target = b.EmitUndefined("self")
		}
		receiver = target
		target = b.ReadMemberCallMethod(target, b.EmitConstInst(ctx.NAME().GetText()))
	}
	if target == nil {
		target = b.EmitUndefined("call")
	}
	width := -1
	fn, _ := ssa.ToFunction(target)
	if param, ok := ssa.ToParameter(target); ok && param.IsFreeValue {
		fn, _ = ssa.ToFunction(param.GetDefault())
	}
	if fn != nil && !fn.IsExtern() && fn != b.Function {
		width = argumentWidth(fn)
		if p, ok := ssa.ToParameter(target); ok && p.IsFreeValue && width >= 0 {
			width = max(width, b.assignedArity[p.GetName()])
		}
		if receiver != nil && width > 0 {
			width--
		}
	}
	args := b.visitArgs(ctx.Args(), width)
	if ctx.Colon() == nil && len(args) > 0 && base != nil {
		// Lua has no cast syntax; the standard conversions are the only
		// explicit type changes, so keep them as a dedicated TypeCast
		// instruction instead of a generic call.
		// TODO(ssa-lua): tonumber failure (nil) and tostring __tostring/metatable semantics are not modeled.
		switch base.GetName() {
		case "tonumber":
			return b.EmitTypeCast(args[0], ssa.CreateNumberType())
		case "tostring":
			return b.EmitTypeCast(args[0], ssa.CreateStringType())
		}
	}
	call := b.NewCall(target, args)
	if fn != nil && len(args) > 0 && fn.VariadicParameterIndex() >= 0 {
		i := fn.VariadicParameterIndex()
		if receiver != nil {
			i--
		}
		if i >= 0 && i == len(args)-1 && isVararg(args[i]) {
			call.IsEllipsis = true
			call.Binding[ssa.VariadicArgsBinding] = args[i].GetId()
		} else if width > len(args) {
			call.Binding[ssa.VariadicDefaultBinding] = b.EmitConstInstNil().GetId()
		}
	}
	result := b.EmitCallWithReceiver(call, receiver)
	if len(args) == 1 && ctx.Colon() == nil && target.IsUndefined() && !target.IsMember() && target.GetName() == "require" {
		if export := b.requiredModule(ctx.Args()); export != nil {
			return export
		}
	}
	if len(args) == 2 && ctx.Colon() == nil && target.IsUndefined() && !target.IsMember() && target.GetName() == "setmetatable" {
		if table := b.setMetatable(args[0], args[1]); table != nil {
			return table
		}
	}
	return result
}

func (b *singleFileBuilder) visitArgs(raw luaparser.IArgsContext, width int) []ssa.Value {
	ctx, ok := raw.(*luaparser.ArgsContext)
	if !ok || ctx == nil {
		return nil
	}
	if ctx.Explist() != nil {
		return b.adjustedExpList(ctx.Explist(), width)
	}
	if ctx.Tableconstructor() != nil {
		return []ssa.Value{b.evalTable(ctx.Tableconstructor())}
	}
	if ctx.String_() != nil {
		return []ssa.Value{b.EmitConstInst(luaStringValue(ctx.String_().GetText()))}
	}
	return nil
}

func (b *singleFileBuilder) visitExpList(raw luaparser.IExplistContext) []ssa.Value {
	return b.adjustedExpList(raw, -1)
}
func (b *singleFileBuilder) adjustedExpList(raw luaparser.IExplistContext, width int) []ssa.Value {
	ctx, ok := raw.(*luaparser.ExplistContext)
	if !ok || ctx == nil {
		return nil
	}
	expressions := ctx.AllExp()
	values := make([]ssa.Value, 0, len(expressions))
	for i, exp := range expressions {
		last := i == len(expressions)-1
		expand := last && (exp.Ellipsis() != nil || exp.Prefixexp() != nil && exp.Prefixexp().NameAndArgs(0) != nil)
		value := b.visitAdjustedExp(exp, expand)
		if expand {
			if exp.Ellipsis() != nil && width >= 0 && value != nil {
				for j := 0; j < width-i; j++ {
					values = append(values, b.ReadMemberCallValue(value, b.EmitConstInstPlaceholder(j)))
				}
				continue
			}
			n := -1
			if width >= 0 {
				n = max(0, width-i)
			}
			if expanded, ok := b.forwardedResults(value, n); ok {
				values = append(values, expanded...)
				continue
			}
			if call, n := luaTuple(value); n > 0 {
				call.Unpack = true
				for j := 0; j < n; j++ {
					values = append(values, b.ReadMemberCallValue(call, b.EmitConstInstPlaceholder(j)))
				}
				continue
			}
		}
		values = append(values, value)
	}
	return values
}

func luaTuple(v ssa.Value) (*ssa.Call, int) {
	if call, ok := ssa.ToCall(v); ok && call != nil {
		if typ, ok := ssa.ToObjectType(call.GetType()); ok && typ != nil && typ.GetTypeKind() == ssa.TupleTypeKind {
			return call, typ.Len
		}
	}
	return nil, 0
}

func (b *singleFileBuilder) evalVar(raw luaparser.IVarContext, writing bool) luaAccess {
	ctx, ok := raw.(*luaparser.VarContext)
	if !ok || ctx == nil {
		return luaAccess{}
	}
	access := luaAccess{}
	if ctx.NAME() != nil {
		access.name = ctx.NAME().GetText()
		access.value = b.readName(access.name)
		if access.value == nil {
			access.value = b.EmitUndefined(access.name)
		}
	} else if ctx.Exp() != nil {
		access.value = b.VisitExp(ctx.Exp())
	}
	suffixes := ctx.AllVarSuffix()
	for i, suffix := range suffixes {
		access = b.applyVarSuffix(access, suffix, writing && i == len(suffixes)-1)
	}
	return access
}

func (b *singleFileBuilder) readName(name string) ssa.Value {
	// Chunk locals, including scalar results, are upvalues. Keep a default
	// for isolated analysis and bind later assignments at the call site.
	if b.functionDepth == 1 {
		if local := b.PeekValueInThisFunction(name); local != nil {
			return local
		}
		external := b.PeekExternInRoot(name)
		if external != nil && !external.IsUndefined() {
			captured := b.BuildFreeValue(name)
			captured.SetDefault(external)
			captured.SetType(external.GetType())
			external.AddOccultation(captured)
			return captured
		}
		if _, global := b.chunkFunctions[name]; global {
			return b.BuildFreeValue(name)
		}
	}
	return b.ReadValue(name)
}

func (b *singleFileBuilder) applyVarSuffix(access luaAccess, raw luaparser.IVarSuffixContext, writing bool) luaAccess {
	ctx, ok := raw.(*luaparser.VarSuffixContext)
	if !ok || ctx == nil {
		return access
	}
	for _, call := range ctx.AllNameAndArgs() {
		access.value = b.applyNameAndArgs(access.value, call)
		access.member = false
		access.name = ""
	}
	if ctx.LBracket() != nil {
		key := b.VisitExp(ctx.Exp())
		if key == nil {
			key = b.EmitConstInstNil()
		}
		object := access.value
		if object == nil {
			object = b.EmitUndefined("table")
		}
		return luaAccess{
			value:  b.readIndex(object, key, writing),
			object: object,
			key:    key,
			member: true,
		}
	}
	if ctx.Dot() != nil && ctx.NAME() != nil {
		key := b.EmitConstInst(ctx.NAME().GetText())
		object := access.value
		if object == nil {
			object = b.EmitUndefined("table")
		}
		return luaAccess{
			value:  b.readIndex(object, key, writing),
			object: object,
			key:    key,
			member: true,
		}
	}
	return access
}

func (b *singleFileBuilder) assignAccess(access luaAccess, value ssa.Value) {
	if value == nil {
		value = b.EmitConstInstNil()
	}
	if access.member {
		b.AssignVariable(b.CreateMemberCallVariable(access.object, access.key), value)
		return
	}
	if access.name != "" {
		b.assignName(access.name, value)
	}
}

// Reassignment updates the captured cell, while a new "local" declaration
// starts a different cell even when the spelling is the same.
func (b *singleFileBuilder) assignName(name string, value ssa.Value) {
	previous := ssa.ReadVariableFromScope(b.CurrentBlock.ScopeTable, name)
	variable := b.CreateVariable(name)
	if previous != nil && variable != nil && variable != previous {
		variable.SetCaptured(previous)
	}
	b.AssignVariable(variable, value)
}

func (b *singleFileBuilder) evalTable(raw luaparser.ITableconstructorContext) ssa.Value {
	ctx, ok := raw.(*luaparser.TableconstructorContext)
	if !ok || ctx == nil {
		return b.EmitUndefined("table")
	}
	container := b.EmitEmptyContainer()
	container.SetType(ssa.NewMapType(ssa.CreateAnyType(), ssa.CreateAnyType()))
	fieldlist := ctx.Fieldlist()
	if fieldlist == nil {
		return container
	}
	fields, ok := fieldlist.(*luaparser.FieldlistContext)
	if !ok || fields == nil {
		return container
	}
	arrayIndex := int64(1)
	for _, rawField := range fields.AllField() {
		field, ok := rawField.(*luaparser.FieldContext)
		if !ok || field == nil {
			continue
		}
		var key ssa.Value
		var value ssa.Value
		switch {
		case field.LBracket() != nil:
			key = b.VisitExp(field.Exp(0))
			value = b.VisitExp(field.Exp(1))
		case field.NAME() != nil:
			key = b.EmitConstInst(field.NAME().GetText())
			value = b.VisitExp(field.Exp(0))
		default:
			key = b.EmitConstInst(arrayIndex)
			arrayIndex++
			value = b.VisitExp(field.Exp(0))
		}
		if key == nil {
			key = b.EmitConstInstNil()
		}
		if value == nil {
			value = b.EmitConstInstNil()
		}
		b.AssignVariable(b.CreateMemberCallVariable(container, key), value)
	}
	return container
}

func (b *singleFileBuilder) buildFunction(name string, raw luaparser.IFuncbodyContext, method, local bool) *ssa.Function {
	body, ok := raw.(*luaparser.FuncbodyContext)
	if !ok || body == nil {
		return nil
	}
	previous := b.FunctionBuilder
	// Lua functions close over their lexical environment. A function
	// declared inside another function is a child function and captures
	// free values; top-level functions keep the historical global lookup.
	nested := b.functionDepth > 0
	// TODO(ssa-lua): upvalue mutation and _ENV lookup are not modeled; captured values are SSA FreeValues.
	previousSupport := previous.SupportClosure
	if previous != nil {
		previous.SupportClosure = nested
	}
	fn := b.NewFunc(name)
	if local {
		b.AssignVariable(b.CreateLocalVariable(name), fn)
	}
	b.FunctionBuilder = b.PushFunction(fn)
	b.SupportClosure = nested
	b.SetForceCapture(nested)
	b.functionDepth++
	defer func() { b.functionDepth-- }()
	if method {
		b.NewParam("self")
	}
	if parlist := body.Parlist(); parlist != nil {
		params, ok := parlist.(*luaparser.ParlistContext)
		if ok && params != nil {
			if names := params.Namelist(); names != nil {
				if nameList, ok := names.(*luaparser.NamelistContext); ok && nameList != nil {
					for _, param := range nameList.AllNAME() {
						b.NewParam(param.GetText())
					}
				}
			}
			if params.Ellipsis() != nil {
				b.NewParam("...")
				b.HandlerEllipsis()
			}
		}
	}
	b.VisitBlock(body.Block())
	b.Finish()
	b.SetForceCapture(false)
	b.FunctionBuilder = b.PopFunction()
	b.FunctionBuilder = previous
	if previous != nil {
		previous.SupportClosure = previousSupport
	}
	return fn
}

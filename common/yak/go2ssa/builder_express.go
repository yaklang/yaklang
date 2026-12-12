package go2ssa

import (
	"fmt"
	"slices"

	"github.com/yaklang/yaklang/common/utils"

	gol "github.com/yaklang/yaklang/common/yak/antlr4go/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type getSingleExpr interface {
	Expression(i int) gol.IExpressionContext
}

func (b *astbuilder) buildExpression(exp *gol.ExpressionContext, islValue bool) (ssa.Value, *ssa.Variable) {
	recoverRange := b.SetRange(&exp.BaseParserRuleContext)
	defer recoverRange()

	getValue := func(single getSingleExpr, i int) ssa.Value {
		if s := single.Expression(i); s != nil {
			rightv, _ := b.buildExpression(s.(*gol.ExpressionContext), false)
			return rightv
		} else {
			b.NewError(ssa.Error, TAG, "can't get expression")
			return b.EmitConstInstPlaceholder(0)
		}
	}
	isPointerLike := func(v ssa.Value) bool {
		if v == nil || v.GetType() == nil {
			return false
		}
		typ := v.GetType()
		if typ.GetTypeKind() == ssa.PointerKind {
			return true
		}
		if orTyp, ok := typ.(*ssa.OrType); ok {
			for _, subTyp := range orTyp.GetTypes() {
				if subTyp != nil && subTyp.GetTypeKind() == ssa.PointerKind {
					return true
				}
			}
		}
		return false
	}
	if ret := exp.PrimaryExpr(); ret != nil {
		return b.buildPrimaryExpression(ret.(*gol.PrimaryExprContext), islValue)
	}

	if !islValue { // right
		if exp.LOGICAL_AND() != nil || exp.LOGICAL_OR() != nil {
			// Both operators are separate tokens in the grammar, not rel_op.
			// Keep the right operand inside the branch that evaluates it.
			return b.BuildShortCircuit(func() ssa.Value { return getValue(exp, 0) }, func() ssa.Value { return getValue(exp, 1) }, exp.LOGICAL_AND() != nil), nil
		}
		if op := exp.GetUnary_op(); op != nil {
			if op.GetText() == "&" {
				// The left-value builder returns either a location or the fresh
				// value of a composite literal. A preceding right-value visit would
				// evaluate every initializer, selector receiver and subscript twice.
				arg, ok := exp.Expression(0).(*gol.ExpressionContext)
				if !ok || arg == nil {
					return b.EmitUndefined(exp.GetText()), nil
				}
				val, location := b.buildExpression(arg, true)
				if location != nil {
					if location.IsMemberCall() && location.GetValue() == nil {
						obj, key := location.GetMemberCall()
						if !utils.IsNil(obj) && !utils.IsNil(key) {
							b.ReadMemberCallValue(obj, key)
						}
					}
					return b.EmitConstPointer(location), nil
				}
				if utils.IsNil(val) {
					return b.EmitUndefined(exp.GetText()), nil
				}
				ssa.MarkPointerLike(val)
				return val, nil
			}
			var ssaop ssa.UnaryOpcode
			op1 := getValue(exp, 0)
			if op1 == nil {
				b.NewError(ssa.Error, TAG, NeedTwoExpression())
				return b.EmitConstInstPlaceholder(0), b.CreateVariable("")
			}

			switch op.GetText() {
			case "+":
				ssaop = ssa.OpPlus
			case "-":
				ssaop = ssa.OpNeg
			case "!":
				ssaop = ssa.OpNot
			case "^":
				ssaop = ssa.OpBitwiseNot
			case "<-":
				return b.receiveChannel(op1), nil
			case "*":
				// In a captured (*T).M method expression the star belongs to
				// the receiver type. Reading through T would invent a memory load.
				if op1.GetOpcode() == ssa.SSAOpcodeFreeValue && b.capturedType(op1) != nil {
					return op1, nil
				}
				switch op1.GetOpcode() {
				case ssa.SSAOpcodeParameter, ssa.SSAOpcodeFreeValue, ssa.SSAOpcodeParameterMember:
					return b.ReadParameterPointee(op1), nil
				}
				if isPointerLike(op1) {
					return b.GetOriginValue(op1), nil
				}
			default:
				b.NewError(ssa.Error, TAG, UnaryOperatorNotSupport(op.GetText()))
			}

			if op1 == nil {
				b.NewError(ssa.Error, TAG, NeedTwoExpression())
				return b.EmitConstInstPlaceholder(0), b.CreateVariable("")
			}
			if ssaop == "" {
				return op1, nil
			}
			return b.EmitUnOp(ssaop, op1), nil
		}

		if op := exp.GetAdd_op(); op != nil {
			var ssaop ssa.BinaryOpcode

			switch op.GetText() {
			case "+":
				ssaop = ssa.OpAdd
			case "-":
				ssaop = ssa.OpSub
			case "|":
				ssaop = ssa.OpOr
			case "^":
				ssaop = ssa.OpXor
			default:
			}

			op1 := getValue(exp, 0)
			op2 := getValue(exp, 1)
			if op1 == nil {
				b.NewError(ssa.Error, TAG, AssignLeftSideEmpty())
				return b.EmitConstInstPlaceholder(0), b.CreateVariable("")
			}
			if op2 == nil {
				b.NewError(ssa.Error, TAG, AssignRightSideEmpty())
				return b.EmitConstInstPlaceholder(0), b.CreateVariable("")
			}
			return b.EmitBinOp(ssaop, op1, op2), nil
		}

		if op := exp.GetMul_op(); op != nil {
			var ssaop ssa.BinaryOpcode

			switch op.GetText() {
			case "*":
				ssaop = ssa.OpMul
			case "/":
				ssaop = ssa.OpDiv
			case "%":
				ssaop = ssa.OpMod
			case "&":
				ssaop = ssa.OpAnd
			case "<<":
				ssaop = ssa.OpShl
			case ">>":
				ssaop = ssa.OpShr
			case "&^":
				ssaop = ssa.OpAndNot
			default:
			}

			op1 := getValue(exp, 0)
			op2 := getValue(exp, 1)
			if op1 == nil {
				b.NewError(ssa.Error, TAG, AssignLeftSideEmpty())
				return b.EmitConstInstPlaceholder(0), b.CreateVariable("")
			}
			if op2 == nil {
				b.NewError(ssa.Error, TAG, AssignRightSideEmpty())
				return b.EmitConstInstPlaceholder(0), b.CreateVariable("")
			}
			return b.EmitBinOp(ssaop, op1, op2), nil
		}

		if op := exp.GetRel_op(); op != nil {
			var ssaop ssa.BinaryOpcode

			switch op.GetText() {
			case "==":
				ssaop = ssa.OpEq
			case "!=":
				ssaop = ssa.OpNotEq
			case "<":
				ssaop = ssa.OpLt
			case ">":
				ssaop = ssa.OpGt
			case "<=":
				ssaop = ssa.OpLtEq
			case ">=":
				ssaop = ssa.OpGtEq
			default:
			}

			op1 := getValue(exp, 0)
			op2 := getValue(exp, 1)
			if op1 == nil {
				b.NewError(ssa.Error, TAG, AssignLeftSideEmpty())
				return b.EmitConstInstPlaceholder(0), b.CreateVariable("")
			}
			if op2 == nil {
				b.NewError(ssa.Error, TAG, AssignRightSideEmpty())
				return b.EmitConstInstPlaceholder(0), b.CreateVariable("")
			}
			return b.EmitBinOp(ssaop, op1, op2), nil
		}
	} else { // left
		if op := exp.GetUnary_op(); op != nil {
			op1 := getValue(exp, 0)
			if op1 == nil {
				b.NewError(ssa.Error, TAG, NeedTwoExpression())
				return b.EmitConstInstPlaceholder(0), b.CreateVariable("")
			}
			switch op.GetText() {
			case "*":
				if target := b.CreateParameterPointee(op1); target != nil {
					return nil, target
				}
				if isPointerLike(op1) {
					return nil, b.GetAndCreateOriginPointer(op1)
				}

			}
		}
	}

	return b.EmitConstInstPlaceholder(0), b.CreateVariable("")
}

func (b *astbuilder) buildPrimaryExpression(exp *gol.PrimaryExprContext, IslValue bool, isFunction ...bool) (ssa.Value, *ssa.Variable) {
	recoverRange := b.SetRange(&exp.BaseParserRuleContext)
	defer recoverRange()

	if ret := exp.Operand(); ret != nil {
		return b.buildOperandExpression(ret.(*gol.OperandContext), IslValue)
	}
	if ret := exp.MethodExpr(); ret != nil {
		return b.buildMethodExpression(ret.(*gol.MethodExprContext), IslValue)
	}
	if ret := exp.Conversion(); ret != nil {
		return b.buildConversion(ret.(*gol.ConversionContext), IslValue)
	}

	var leftv *ssa.Variable = nil
	var rightv ssa.Value = nil

	if IslValue {
		p := exp.PrimaryExpr()
		if utils.IsNil(p) {
			return b.EmitConstInst(0), b.CreateVariable("")
		}
		rv, _ := b.buildPrimaryExpression(p.(*gol.PrimaryExprContext), false)

		if ret := exp.Index(); ret != nil {
			index := b.buildIndexExpression(ret.(*gol.IndexContext))
			leftv = b.CreateMemberCallVariable(rv, index)
		}

		if ret := exp.DOT(); ret != nil {
			id := exp.IDENTIFIER()
			text := id.GetText()

			owner, key, handled, valid := b.resolveGoSelector(rv, text, false)
			if handled && !valid {
				return nil, b.CreateVariable("_")
			}
			if !handled {
				key = b.EmitConstInstPlaceholder(text)
			}
			if exp.TypeArgs() != nil {
				base := b.ReadMemberCallValue(owner, key)
				if index := b.indexKey(base, exp.TypeArgs()); !utils.IsNil(index) {
					return nil, b.CreateMemberCallVariable(base, index)
				}
			}
			leftv = b.CreateMemberCallVariable(owner, key)
			if p, ok := ssa.ToParameter(owner); ok && p.FormalParameterIndex >= 0 && !p.IsFreeValue {
				b.ReferenceParameter(leftv.GetName(), p.FormalParameterIndex, ssa.PointerSideEffect)
			}
		}
	} else {
		if ret := exp.Arguments(); ret != nil {
			rv, _ := b.buildPrimaryExpression(exp.PrimaryExpr().(*gol.PrimaryExprContext), false, true)
			args := b.buildArgumentsExpression(ret.(*gol.ArgumentsContext))
			// Go's builtin delete(m, k) removes the entry. Model the removal on
			// the map value so later reads and rules do not still see a key the
			// program deleted.
			if len(args) == 2 && rv.GetName() == "delete" && rv.GetOpcode() == ssa.SSAOpcodeUndefined && !utils.IsNil(args[0]) {
				args[0].DeleteMember(args[1])
			}
			if rv.GetName() == "make" {
				return b.buildMakeValue(args), nil
			}
			if len(args) == 1 && goBuiltin(rv, "close") {
				b.closeChannel(args[0])
			}
			call := b.emitGoCall(rv, args)
			if call == nil {
				// The call may be in a block that has already terminated.
				return b.EmitUndefined(exp.GetText()), leftv
			}
			if len(args) == 2 && goBuiltin(rv, "copy") {
				if n, ok := b.copySliceElements(args[0], args[1]); ok {
					return b.EmitConstInst(n), leftv
				}
			}
			// A direct call of the predeclared panic cannot fall through.
			// Keep its call site visible, including the argument dependency.
			// A shadowing declaration or member with that name is a normal call.
			if len(args) == 1 && rv.IsUndefined() && !rv.IsMember() && rv.GetName() == "panic" && !utils.IsNil(args[0]) {
				b.panicExit(args[0])
			}
			rightv = call
			if selector, ok := exp.PrimaryExpr().(*gol.PrimaryExprContext); ok && selector.DOT() != nil && selector.IDENTIFIER() != nil {
				rightv = b.goBuilderCall(call, selector.IDENTIFIER().GetText(), args)
			}
			return rightv, leftv
		}

		p := exp.PrimaryExpr()
		if utils.IsNil(p) {
			return b.EmitConstInst(0), b.CreateVariable("")
		}
		rv, _ := b.buildPrimaryExpression(p.(*gol.PrimaryExprContext), false)
		if ret := exp.Index(); ret != nil {
			index := b.buildIndexExpression(ret.(*gol.IndexContext))
			rightv = b.ReadMemberCallValue(rv, index)
		}

		if ret := exp.Slice_(); ret != nil {
			values := b.buildSliceExpression(ret.(*gol.Slice_Context))
			rightv = b.EmitMakeSlice(rv, values[0], values[1], values[2])
		}

		if ret := exp.DOT(); ret != nil {
			id := exp.IDENTIFIER()
			text := id.GetText()

			readMemberCall := func(rv, key ssa.Value) (ssa.Value, bool) {
				if len(isFunction) > 0 && isFunction[0] {
					return b.ReadMemberCallMethod(rv, key), false
				}
				return b.ReadMemberCallValue(rv, key), true
			}

			if method := b.methodExpression(rv, text); method != nil {
				return method, nil
			}
			wantMethod := len(isFunction) > 0 && isFunction[0]
			owner, key, handled, valid := b.resolveGoSelector(rv, text, wantMethod)
			if handled {
				if !valid {
					return b.EmitUndefined(text), nil
				}
				rightv = b.ReadMemberCallValue(owner, key)
			} else if value, ok := b.GetProgram().ReadImportValueWithPkg(rv.GetName(), text); ok {
				rightv = value
			} else {
				var isValue bool
				rightv, isValue = readMemberCall(owner, b.EmitConstInstPlaceholder(text))
				// Keep the owner's library path so rules can still see the import.
				// Do not reuse the owner's struct type: that copies its method set
				// onto every unresolved field, and Header.Get then resolves as the
				// enclosing controller method instead of the external call.
				names := []string(nil)
				if typ := rv.GetType(); typ != nil {
					names = typ.GetFullTypeNames()
				}
				if isValue {
					if typ := rightv.GetType(); typ != nil {
						rightv.SetType(HandleFullTypeNames(typ, names))
					}
				} else if typ := rightv.GetType(); typ != nil {
					rightv.SetType(HandleFullTypeNames(typ, names))
				}
			}
			if !wantMethod {
				rightv = b.boundGoMethod(rightv, rv, text)
			}
			if index := b.indexKey(rightv, exp.TypeArgs()); !utils.IsNil(index) {
				rightv = b.ReadMemberCallValue(rightv, index)
			}
			// log.Infof("rightv = %v", rightv)
			// log.Infof("rightv type = %v", rightv.GetType())
		}

		if ret := exp.TypeAssertion(); ret != nil {
			if t := ret.(*gol.TypeAssertionContext).Type_(); t != nil {
				ssatyp := b.buildType(t.(*gol.Type_Context))
				rightv = b.evalSingleTypeAssertion(rv, ssatyp)
			}
		}
	}
	return rightv, leftv
}

// unwrapParenGoExpr strips grouping parentheses around a Go expression.
func unwrapParenGoExpr(expr *gol.ExpressionContext) *gol.ExpressionContext {
	for expr != nil {
		p, ok := expr.PrimaryExpr().(*gol.PrimaryExprContext)
		if !ok || p == nil || p.Operand() == nil {
			break
		}
		op, ok := p.Operand().(*gol.OperandContext)
		if !ok || op == nil || op.Expression() == nil {
			break
		}
		inner, ok := op.Expression().(*gol.ExpressionContext)
		if !ok || inner == nil {
			break
		}
		expr = inner
	}
	return expr
}

// staticTypeAssertMatch classifies whether rv's statically known concrete runtime
// type matches target: +1 proven match, -1 proven mismatch, 0 unknown.
func staticTypeAssertMatch(rv ssa.Value, target ssa.Type) int {
	if utils.IsNil(rv) || utils.IsNil(target) {
		return 0
	}
	targetBase := target
	for {
		if alias, ok := targetBase.(*ssa.AliasType); ok && alias.GetType() != nil {
			targetBase = alias.GetType()
			continue
		}
		break
	}
	tk := targetBase.GetTypeKind()
	if tk == ssa.AnyTypeKind {
		return 1
	}
	// Interface target checks require method-set verification; stay conservative.
	if tk == ssa.InterfaceTypeKind {
		return 0
	}
	// Concrete constant value has an exact runtime kind.
	if ci, ok := ssa.ToConstInst(rv); ok && ci != nil {
		if ci.GetRawValue() == nil {
			return -1
		}
		rk := rv.GetType().GetTypeKind()
		if rk == ssa.AnyTypeKind || rk == ssa.UndefinedTypeKind {
			return 0
		}
		if rk != tk {
			return -1
		}
		return 1
	}
	// Concrete local Make allocation has a fixed runtime kind.
	if mk, ok := ssa.ToMake(rv); ok && mk != nil && mk.GetType() != nil {
		rk := mk.GetType().GetTypeKind()
		if rk != ssa.AnyTypeKind && rk != ssa.InterfaceTypeKind && rk != ssa.UndefinedTypeKind {
			if rk != tk {
				return -1
			}
			return 1
		}
	}
	return 0
}

// evalSingleTypeAssertion produces a typed result for `x.(T)` without mutating
// the original value's type in place.
func (b *astbuilder) evalSingleTypeAssertion(rv ssa.Value, ssatyp ssa.Type) ssa.Value {
	if utils.IsNil(rv) || utils.IsNil(ssatyp) {
		return rv
	}
	if cast := b.EmitTypeCast(rv, ssatyp); cast != nil {
		return cast
	}
	return rv
}

// evalCommaOkExpression handles Go's three 2-value comma-ok forms when assigned
// to exactly two targets: map lookup `m[k]`, type assertion `x.(T)`, and
// channel receive `<-ch`.
func (b *astbuilder) evalCommaOkExpression(expr *gol.ExpressionContext) ([]ssa.Value, bool) {
	expr = unwrapParenGoExpr(expr)
	if expr == nil {
		return nil, false
	}
	// 1. Channel receive: `v, ok := <-ch`
	if op := expr.GetUnary_op(); op != nil && op.GetText() == "<-" {
		if sub, ok := expr.Expression(0).(*gol.ExpressionContext); ok && sub != nil {
			ch, _ := b.buildExpression(sub, false)
			rec := b.receiveChannel(ch)
			if r, ok := ssa.ToUnOp(rec); ok && r.Op == ssa.OpChan {
				if elemTyp, closed := b.closedReceives[r.GetId()]; closed {
					return []ssa.Value{b.GetDefaultValue(elemTyp), b.EmitConstInst(false)}, true
				}
				if r.Message > 0 {
					return []ssa.Value{rec, b.EmitConstInst(true)}, true
				}
			}
			status := b.EmitUndefined(b.nextGoStableName("receive_ok"))
			status.SetType(ssa.CreateBooleanType())
			return []ssa.Value{rec, status}, true
		}
	}

	p, ok := expr.PrimaryExpr().(*gol.PrimaryExprContext)
	if !ok || p == nil || p.PrimaryExpr() == nil {
		return nil, false
	}

	// 2. Type assertion: `v, ok := x.(T)` (never mutates x's type!)
	if ta := p.TypeAssertion(); ta != nil {
		tctx := ta.(*gol.TypeAssertionContext).Type_()
		if tctx == nil {
			return nil, false
		}
		rv, _ := b.buildPrimaryExpression(p.PrimaryExpr().(*gol.PrimaryExprContext), false)
		ssatyp := b.buildType(tctx.(*gol.Type_Context))
		switch staticTypeAssertMatch(rv, ssatyp) {
		case -1:
			return []ssa.Value{b.GetDefaultValue(ssatyp), b.EmitConstInst(false)}, true
		case 1:
			return []ssa.Value{b.evalSingleTypeAssertion(rv, ssatyp), b.EmitConstInst(true)}, true
		default:
			status := b.EmitUndefined(b.nextGoStableName("assert_ok"))
			status.SetType(ssa.CreateBooleanType())
			return []ssa.Value{b.evalSingleTypeAssertion(rv, ssatyp), status}, true
		}
	}

	// 3. Map index: `v, ok := m[k]`
	if idx := p.Index(); idx != nil {
		rv, _ := b.buildPrimaryExpression(p.PrimaryExpr().(*gol.PrimaryExprContext), false)
		index := b.buildIndexExpression(idx.(*gol.IndexContext))
		if rv == nil || rv.GetType() == nil {
			return nil, false
		}
		objTyp := ssa.UnderlyingObjectType(rv.GetType())
		if objTyp == nil || objTyp.GetTypeKind() != ssa.MapTypeKind {
			return nil, false
		}
		val, okVal := b.evalMapCommaOk(rv, index, objTyp)
		return []ssa.Value{val, okVal}, true
	}

	return nil, false
}

func (b *astbuilder) evalMapCommaOk(rv, index ssa.Value, mapTyp *ssa.ObjectType) (ssa.Value, ssa.Value) {
	var elemTyp ssa.Type = ssa.CreateAnyType()
	if mapTyp != nil && mapTyp.FieldType != nil {
		elemTyp = mapTyp.FieldType
	}
	// Statically resolve constant key lookup on a local non-escaped Make map
	// when no dynamic-key write or external mutation could have added/removed it.
	if mk, isMake := ssa.ToMake(rv); isMake && mk != nil && mk.GetBlock() == b.CurrentBlock && !mk.Masked() {
		if keyConst, isConst := ssa.ToConstInst(index); isConst && keyConst != nil {
			dynamicOrEscaped := false
			for _, u := range mk.GetUsers() {
				if c, ok := ssa.ToCall(u); ok && c != nil {
					dynamicOrEscaped = true
					break
				}
			}
			pairs := mk.GetMemberPairs()
			for _, pair := range pairs {
				if pair.Key != nil {
					if _, kc := ssa.ToConstInst(pair.Key); !kc {
						dynamicOrEscaped = true
						break
					}
				}
			}
			if !dynamicOrEscaped {
				// Look up concrete entry in current scope / member pairs.
				if existing, found := ssa.GetLatestMemberByKey(mk, index); found && !utils.IsNil(existing) {
					if _, isUndef := ssa.ToUndefined(existing); !isUndef {
						return b.ReadMemberCallValue(rv, index), b.EmitConstInst(true)
					}
				}
				return b.GetDefaultValue(elemTyp), b.EmitConstInst(false)
			}
		}
	}
	val := b.ReadMemberCallValue(rv, index)
	status := b.EmitUndefined(b.nextGoStableName("map_ok"))
	status.SetType(ssa.CreateBooleanType())
	return val, status
}

func isGoStringsBuilder(typ ssa.Type) bool {
	bp, ok := ssa.ToBluePrintType(typ)
	return ok && bp.Name == "Builder" && slices.Contains(bp.GetFullTypeNames(), "strings/Builder")
}

// A strings.Builder keeps its content on the receiver. Its write methods'
// ordinary return values (byte count and error) remain the original calls.
func (b *astbuilder) goBuilderCall(call *ssa.Call, method string, args []ssa.Value) ssa.Value {
	switch method {
	case "WriteString", "Write", "WriteByte", "WriteRune", "Reset", "String":
	default:
		return call
	}
	if len(call.Args) != len(args)+1 {
		return call
	}
	receiver, ok := call.GetValueById(call.Args[0])
	if !ok || utils.IsNil(receiver) || !isGoStringsBuilder(receiver.GetType()) {
		return call
	}
	key := b.EmitConstInstPlaceholder("@contents")
	switch method {
	case "Reset":
		b.AssignVariable(b.CreateMemberCallVariable(receiver, key), b.EmitConstInst(""))
	case "String":
		call.SetType(ssa.CreateStringType())
		if content := b.ReadMemberCallValueByName(receiver, "@contents"); !utils.IsNil(content) {
			return content
		}
	default:
		if len(args) == 1 {
			content := b.ReadMemberCallValue(receiver, key)
			part := args[0]
			if method != "WriteString" {
				part = b.EmitTypeCast(part, ssa.CreateStringType())
			}
			next := b.EmitBinOp(ssa.OpAdd, content, part)
			b.AssignVariable(b.CreateMemberCallVariable(receiver, key), next)
		}
	}
	return call
}

func (b *astbuilder) buildMethodExpression(exp *gol.MethodExprContext, IslValue bool) (ssa.Value, *ssa.Variable) {
	recoverRange := b.SetRange(&exp.BaseParserRuleContext)
	defer recoverRange()
	var typ ssa.Type
	var text string

	if t := exp.Type_(); t != nil {
		typ = b.buildType(t.(*gol.Type_Context))
	}
	if id := exp.IDENTIFIER(); id != nil {
		text = id.GetText()
	}

	_ = typ
	_ = text

	// TODO(go2ssa): implement method expressions such as `T.M` and `(*T).M`
	// as first-class callable values instead of returning a placeholder error.
	b.NewError(ssa.Error, TAG, ToDo())
	return b.EmitConstInstPlaceholder(0), b.CreateVariable("")
}

func (b *astbuilder) buildConversion(exp *gol.ConversionContext, IslValue bool) (ssa.Value, *ssa.Variable) {
	recoverRange := b.SetRange(&exp.BaseParserRuleContext)
	defer recoverRange()
	var typ ssa.Type
	var rightv ssa.Value
	var leftv *ssa.Variable

	if t := exp.Type_(); t != nil {
		typ = b.buildType(t.(*gol.Type_Context))
	}
	if exp.Expression() != nil {
		rightv, leftv = b.buildExpression(exp.Expression().(*gol.ExpressionContext), IslValue)
	}

	values := []ssa.Value{rightv}
	switch typ.GetTypeKind() {
	case ssa.SliceTypeKind, ssa.BytesTypeKind:
		obj := b.InterfaceAddFieldBuild(len(values),
			func(i int) ssa.Value {
				return b.EmitConstInstPlaceholder(i)
			},
			func(i int) ssa.Value {
				return values[i]
			})
		coverType(obj.GetType(), typ)
		return obj, leftv
	}

	return rightv, leftv
}

func (b *astbuilder) buildSliceExpression(exp *gol.Slice_Context) [3]ssa.Value {
	var values [3]ssa.Value

	if low := exp.GetLow(); low != nil {
		rightv, _ := b.buildExpression(low.(*gol.ExpressionContext), false)
		values[0] = rightv
	}
	if high := exp.GetHigh(); high != nil {
		rightv, _ := b.buildExpression(high.(*gol.ExpressionContext), false)
		values[1] = rightv
	}
	if max := exp.GetMax(); max != nil {
		rightv, _ := b.buildExpression(max.(*gol.ExpressionContext), false)
		values[2] = rightv
	}

	return values
}

func (b *astbuilder) buildIndexExpression(arg *gol.IndexContext) ssa.Value {
	var rv ssa.Value
	if exp := arg.Expression(); exp != nil {
		rv, _ = b.buildExpression(exp.(*gol.ExpressionContext), false)
	}
	return rv
}

func (b *astbuilder) buildMakeValue(args []ssa.Value) ssa.Value {
	// EmitTypeValue and EmitMakeWithoutType can both return typed nils
	// after a block terminates. Do not dereference either placeholder.
	if len(args) > 0 && utils.IsNil(args[0]) {
		return b.EmitUndefined("make")
	}
	value := b.InterfaceAddFieldBuild(0, func(i int) ssa.Value {
		return b.EmitConstInst(0)
	}, func(i int) ssa.Value {
		return b.EmitConstInst(0)
	})
	if value == nil {
		return b.EmitUndefined("make")
	}
	if len(args) > 0 {
		value.SetType(args[0].GetType())
		count := int64(-1)
		var sizeExpr ssa.Value
		if len(args) > 1 && !utils.IsNil(args[1]) {
			sizeExpr = args[1]
			if n, ok := ssa.EvalConstIntValue(sizeExpr); ok && n >= 0 {
				count = n
			}
		}
		ssa.MarkAggregateCapacity(value, count, sizeExpr)
		b.trackChannel(value, count)
	}
	return value
}

func (b *astbuilder) buildArgumentsExpression(arg *gol.ArgumentsContext) []ssa.Value {
	var args []ssa.Value

	if typ := arg.Type_(); typ != nil {
		ssatyp := b.buildType(typ.(*gol.Type_Context))
		args = append(args, b.EmitTypeValue(ssatyp))
	}

	if expl := arg.ExpressionList(); expl != nil {
		for _, exp := range expl.(*gol.ExpressionListContext).AllExpression() {
			rv, _ := b.buildExpression(exp.(*gol.ExpressionContext), false)
			args = append(args, rv)
		}
	}

	return args
}

func (b *astbuilder) buildOperandExpression(exp *gol.OperandContext, IslValue bool) (ssa.Value, *ssa.Variable) {
	recoverRange := b.SetRange(&exp.BaseParserRuleContext)
	defer recoverRange()
	var rightv ssa.Value
	var leftv *ssa.Variable

	if id := exp.OperandName(); id != nil && exp.TypeArgs() != nil {
		base := b.buildOperandNameR(id.(*gol.OperandNameContext))
		if key := b.indexKey(base, exp.TypeArgs()); !utils.IsNil(key) {
			if IslValue {
				return nil, b.CreateMemberCallVariable(base, key)
			}
			return b.ReadMemberCallValue(base, key), nil
		}
		if !IslValue {
			return base, nil
		}
	}
	if !IslValue { // right
		if literal := exp.Literal(); literal != nil {
			rightv = b.buildLiteral(literal.(*gol.LiteralContext))
		}
		if id := exp.OperandName(); id != nil {
			rightv = b.buildOperandNameR(id.(*gol.OperandNameContext))
		}
		if e := exp.Expression(); e != nil {
			return b.buildExpression(e.(*gol.ExpressionContext), false)
		}
	} else { // left
		if nested := exp.Expression(); nested != nil {
			return b.buildExpression(nested.(*gol.ExpressionContext), true)
		}
		if id := exp.OperandName(); id != nil {
			leftv = b.buildOperandNameL(id.(*gol.OperandNameContext), false)
		}
		if literal := exp.Literal(); literal != nil {
			rightv = b.buildLiteral(literal.(*gol.LiteralContext))
		}
	}
	return rightv, leftv
}

func (b *astbuilder) buildOperandNameL(name *gol.OperandNameContext, isLocal bool) *ssa.Variable {
	recoverRange := b.SetRange(&name.BaseParserRuleContext)
	defer recoverRange()

	if id := name.IDENTIFIER(); id != nil {
		text := id.GetText()
		if b.GetFromCmap(text) {
			b.NewError(ssa.Warn, TAG, "cannot assign to const value")
		}
		if isLocal {
			return b.CreateLocalVariable(text)
		} else {
			return b.CreateVariable(text)
		}
	}

	b.NewError(ssa.Error, TAG, Unreachable())
	return b.CreateVariable("")
}

func (b *astbuilder) buildOperandNameR(name *gol.OperandNameContext) ssa.Value {
	recoverRange := b.SetRange(&name.BaseParserRuleContext)
	defer recoverRange()

	if id := name.IDENTIFIER(); id != nil {
		text := id.GetText()
		if text == "_" {
			b.NewError(ssa.Warn, TAG, "cannot use _ as value")
		}

		checkExternLib := func() ssa.Value {
			if v := b.PeekExternInRoot(text); !utils.IsNil(v) {
				if ex, ok := ssa.ToExternLib(v); ok {
					return ex
				}
			}
			return nil
		}

		if c, ok := b.CheckSpecialValueByStr(text); ok {
			if shadow := ssa.ReadVariableFromScopeAndParent(b.CurrentBlock.ScopeTable, text); shadow != nil && !utils.IsNil(shadow.GetValue()) {
				return shadow.GetValue()
			}
			if text == goIotaName {
				return b.EmitConstInst(c)
			}
			if _, boolean := c.(bool); boolean {
				if global := b.GetGlobalVariableR(text); !utils.IsNil(global) {
					return global
				}
				return b.EmitConstInst(c)
			}
			return b.EmitConstInstPlaceholder(c)
		}
		if v := b.PeekValue(text); !utils.IsNil(v) {
			if p, ok := ssa.ToParameter(v); ok && p.IsFreeValue {
				if ex := checkExternLib(); ex != nil {
					return ex
				}
			}

			return v
		}

		if g := b.goPackageValue(text); !utils.IsNil(g) {
			return b.packageConstantUse(text, g)
		}

		if f, ok := b.GetFunc(text, ""); ok {
			return f
		}

		if ex := checkExternLib(); ex != nil {
			return ex
		}

		if b.Function != nil && b.Function.GetName() == string(ssa.MainFunctionName) && b.PreHandler() {
			raw := b.ReadValue(text)
			if raw != nil && raw.IsUndefined() && !raw.IsMember() {
				lib := b.GetProgram()
				lib.RegisterDeferredBuild(ssa.DeferredBuildKindBinding, fmt.Sprintf("go-initializer:%s:%d", lib.Name, raw.GetId()), func() {
					if fn, exists := lib.Funcs.Get(text); exists && fn != nil && !fn.IsMethod() {
						ssa.ReplaceAllValue(raw, fn)
						return
					}
					raw.NewError(ssa.Warn, TAG, fmt.Sprintf("not find variable %s in current scope", text))
				})
			} else if raw == nil || raw.IsUndefined() {
				b.NewError(ssa.Warn, TAG, fmt.Sprintf("not find variable %s in current scope", text))
			}
			return raw
		}
		b.NewError(ssa.Warn, TAG, fmt.Sprintf("not find variable %s in current scope", text))
		return b.ReadValue(text)
	}

	b.NewError(ssa.Error, TAG, Unreachable())
	return b.EmitConstInst(0)
}

// After lexical lookup, package constants are visible in every file of
// their declaring package. Only exported names enter import namespaces.
func (b *astbuilder) goPackageValue(name string) ssa.Value {
	if scope := b.GetProgram().GlobalVariablesBlueprint; scope != nil {
		if value := scope.GetConstMember(name); !utils.IsNil(value) {
			return value
		}
	}
	return b.GetGlobalVariableR(name)
}

// In the Go grammar xs[i] may parse as a single type argument. Resolve
// this ambiguity only on indexable values and a bound name. In particular
// F[T], F[T,] and package.F[A, B] must remain generic instantiations.
func (b *astbuilder) indexKey(base ssa.Value, args gol.ITypeArgsContext) ssa.Value {
	if args == nil || args.COMMA() != nil || args.TypeList() == nil || utils.IsNil(base) || utils.IsNil(base.GetType()) {
		return nil
	}
	types := args.TypeList().AllType_()
	if len(types) != 1 || len(args.TypeList().AllCOMMA()) != 0 {
		return nil
	}
	arg := types[0]
	for arg.Type_() != nil {
		arg = arg.Type_()
	}
	if arg.TypeArgs() != nil || arg.TypeName() == nil {
		return nil
	}
	typ := base.GetType()
	if obj := ssa.UnderlyingObjectType(typ); obj != nil {
		typ = obj
	}
	switch typ.GetTypeKind() {
	case ssa.MapTypeKind, ssa.SliceTypeKind, ssa.BytesTypeKind, ssa.StringTypeKind:
	default:
		return nil
	}
	if id := arg.TypeName().IDENTIFIER(); id != nil {
		return b.boundIndexName(id.GetText())
	}
	q := arg.TypeName().QualifiedIdent()
	if q == nil {
		return nil
	}
	names := q.AllIDENTIFIER()
	if len(names) != 2 {
		return nil
	}
	defer b.SetRange(q)()
	qualifier, field := names[0].GetText(), names[1].GetText()
	// A lexical declaration takes precedence over an import with the same
	// name. GetImportPackageUser only looks up an existing library.
	if b.CheckImportPackage(qualifier) {
		binding := ssa.ReadVariableFromScopeAndParent(b.CurrentBlock.ScopeTable, qualifier)
		if binding == nil || isGoNamespace(binding.GetValue()) {
			lib, _ := b.GetImportPackageUser(qualifier)
			if value := lib.GetExportValue(field); !utils.IsNil(value) {
				return value
			}
		}
	}
	receiver := b.boundIndexName(qualifier)
	if utils.IsNil(receiver) {
		return nil
	}
	object, key, handled, valid := b.resolveGoSelector(receiver, field, false)
	if !handled {
		return b.ReadMemberCallValue(receiver, b.EmitConstInstPlaceholder(field))
	}
	if !valid {
		return nil
	}
	return b.ReadMemberCallValue(object, key)
}

func (b *astbuilder) boundIndexName(name string) ssa.Value {
	if v := b.PeekValue(name); !utils.IsNil(v) {
		return v
	}
	return b.goPackageValue(name)
}

func isGoNamespace(value ssa.Value) bool {
	_, ok := ssa.ToExternLib(value)
	return ok
}

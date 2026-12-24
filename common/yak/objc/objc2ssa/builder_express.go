package objc2ssa

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/cfamily"
	"github.com/yaklang/yaklang/common/yak/cfamily/cliteral"
	objcparser "github.com/yaklang/yaklang/common/yak/objc/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (b *astbuilder) ensureValue(v ssa.Value) ssa.Value {
	if utils.IsNil(v) {
		return b.EmitConstInst(0)
	}
	return v
}

// dereferenceMember loads the live origin for a pointer-typed member base,
// mirroring the read and write member-suffix paths so both deref the same
// object identity. The star-load heap-slot rule (starLoadPreferStored) is not
// affected: this only handles p / p->x bases before member access, never
// explicit *p payloads.
func (b *astbuilder) dereferenceMember(value ssa.Value, isPointer bool) ssa.Value {
	if utils.IsNil(value) || !isPointer {
		return value
	}
	if t := value.GetType(); !utils.IsNil(t) && t.GetTypeKind() == ssa.PointerKind {
		return b.GetOriginValue(value)
	}
	return value
}

func (b *astbuilder) applyBuiltinCast(ast *objcparser.BuiltinCastTypeContext, value ssa.Value) ssa.Value {
	if ast == nil {
		return b.ensureValue(value)
	}
	var typ ssa.Type
	for _, scalar := range ast.AllBuiltinScalarType() {
		name := scalar.GetText()
		if mapped := ssa.GetTypeByStr(name); mapped != nil {
			typ = mapped
			continue
		}
		if name == "void" {
			typ = ssa.CreateAnyType()
		}
	}
	if typ == nil {
		typ = ssa.CreateAnyType()
	}
	if p := ast.Pointer(); p != nil {
		parts := p.AllPointerPart()
		for i := 0; i < len(parts); i++ {
			pt := ssa.NewPointerType()
			pt.SetName("Pointer")
			pt.FieldType = typ
			typ = pt
		}
	}
	value = b.ensureValue(value)
	existingType := value.GetType()
	// Same skip as buildCastExpression. Always emitting TypeCast for
	// `(int*)malloc(...)` splits the heap pointer's SSA identity and
	// loop-local alloc/free is reported as UAF.
	if !utils.IsNil(existingType) && (ssa.TypeEqual(existingType, typ) ||
		(existingType.GetTypeKind() == ssa.PointerKind && typ != nil && typ.GetTypeKind() == ssa.PointerKind)) {
		return value
	}
	if casted := b.EmitTypeCast(value, typ); !utils.IsNil(casted) {
		return casted
	}
	return value
}

// emitHeapAllocFromArgs builds a heap allocation wrapped as PointerKind and
// registers it for lifetime / UAF analysis.
func (b *astbuilder) emitHeapAllocFromArgs(name string, args ssa.Values) ssa.Value {
	var typ ssa.Type
	var sizeExpr ssa.Value
	var elemStride int64
	zeroInit := name == "calloc"
	switch name {
	case "calloc":
		// calloc(n, size)
		if len(args) >= 2 {
			sizeExpr = args[0]
			if elemSz, ok := ssa.EvalConstIntValue(args[1]); ok && elemSz > 0 {
				elemStride = elemSz
				if count, ok := ssa.EvalConstIntValue(args[0]); ok && count > 0 {
					st := ssa.NewSliceType(ssa.CreateByteType())
					st.Len = int(count * elemSz)
					typ = st
				}
			}
		}
	case "realloc":
		if len(args) >= 2 {
			sizeExpr = args[1]
			if tv, ok := ssa.ToTypeValue(args[1]); ok {
				typ = tv.GetType()
			} else if byteSz, ok := ssa.EvalConstIntValue(args[1]); ok && byteSz > 0 {
				st := ssa.NewSliceType(ssa.CreateByteType())
				st.Len = int(byteSz)
				typ = st
			}
		}
	default: // malloc, valloc, memalign
		if len(args) > 0 {
			sizeArg := args[0]
			if name == "memalign" && len(args) >= 2 {
				sizeArg = args[1]
			}
			sizeExpr = sizeArg
			if tv, ok := ssa.ToTypeValue(sizeArg); ok {
				typ = tv.GetType()
			} else if byteSz, ok := ssa.EvalConstIntValue(sizeArg); ok && byteSz > 0 {
				st := ssa.NewSliceType(ssa.CreateByteType())
				st.Len = int(byteSz)
				typ = st
			}
		}
	}
	if typ == nil {
		typ = ssa.NewSliceType(ssa.CreateByteType())
	}
	return b.emitHeapPointerWithSize(typ, sizeExpr, elemStride, zeroInit)
}

// emitHeapPointer creates Make payload + Pointer wrapper and registers alloc.
func (b *astbuilder) emitHeapPointer(typ ssa.Type) ssa.Value {
	return b.emitHeapPointerWithSize(typ, nil, 0, false)
}

func (b *astbuilder) emitHeapPointerWithSize(typ ssa.Type, sizeExpr ssa.Value, elemStride int64, zeroInit bool) ssa.Value {
	obj := b.EmitMakeBuildWithType(typ, nil, nil)
	if utils.IsNil(obj) {
		return b.EmitConstInst(0)
	}
	tmpName := fmt.Sprintf("$heap_%d", obj.GetId())
	tmp := b.CreateLocalVariable(tmpName)
	b.AssignVariable(tmp, obj)
	ptr := b.EmitConstPointer(tmp)
	if !utils.IsNil(ptr) {
		ssa.MarkHeapAllocWithSize(ptr, sizeExpr, elemStride, zeroInit)
	}
	return ptr
}

// ensurePointerValue wraps a scalar/null as a PointerKind object so *p / p->x
// go through the origin-pointer / member-use path. Does not register an allocation fact.
func (b *astbuilder) ensurePointerValue(v ssa.Value) ssa.Value {
	if !utils.IsNil(v) && v.GetType() != nil && v.GetType().GetTypeKind() == ssa.PointerKind {
		return v
	}
	if utils.IsNil(v) {
		v = b.EmitConstInst(0)
	}
	tmpName := fmt.Sprintf("$pval_%d", v.GetId())
	tmp := b.CreateLocalVariable(tmpName)
	b.AssignVariable(tmp, v)
	ptr := b.EmitConstPointer(tmp)
	if utils.IsNil(ptr) {
		return v
	}
	// InterfaceAddFieldBuild may infer a non-pointer type from the payload;
	// force PointerKind so later *p / p->x take the pointer paths.
	t := ssa.NewPointerType()
	t.SetName("Pointer")
	ptr.SetType(t)
	return ptr
}

func cIsNullishConst(v ssa.Value) bool {
	if utils.IsNil(v) {
		return true
	}
	c, ok := ssa.ToConstInst(v)
	if !ok || c == nil {
		return false
	}
	s := strings.ToLower(strings.TrimSpace(c.String()))
	return s == "0" || s == "null" || s == "nil" || s == "<nil>" || s == "nullptr"
}

// assignToVar is the single assignment channel for lvalue stores. After
// writing left it consults the builder's starAssignExtra registry and, if left
// was registered by starPtrAccess as a *formal store, writes the same rhs to
// the Parameter's @pointer so UAF sees it as a member-use of the formal.
// Callers never carry the extra lvalue — pointer-state convergence is
// registered per-lvalue and resolved here.
func (b *astbuilder) assignToVar(left *ssa.Variable, address, right ssa.Value) {
	if left == nil || utils.IsNil(right) {
		return
	}
	if b.wantPointerAssign(left) && cIsNullishConst(right) {
		right = b.ensurePointerValue(right)
	}
	right = b.copyStruct(right)
	if u, ok := ssa.ToUndefined(address); ok && u.Kind == ssa.UndefinedGlobalObject {
		ssa.RecordMemoryWrite(right, address, right, right.GetType(), b.EmitConstInst(int64(0)))
		b.AssignVariable(b.CreateVariable(b.fileObjects[u.GetName()].slotName()), right)
		return
	}
	b.AssignVariable(left, right)
	if _, key := left.GetMemberCall(); key != nil {
		ssa.RecordMemoryWrite(right, address, right, right.GetType(), b.EmitConstInst(int64(0)))
		if pointer := b.arrayStores[left]; pointer != nil {
			ssa.MarkDerefWrite(right, pointer, right)
			delete(b.arrayStores, left)
		}
	} else if left.IsPointer() && !utils.IsNil(address) {
		ssa.MarkDerefWrite(right, address, right)
	}
	if extra, ok := b.starAssignExtra[left]; ok && extra != nil {
		b.AssignVariable(extra, right)
		delete(b.starAssignExtra, left)
	}
}

// wantPointerAssign is true when the LHS is (or is typed as) a pointer.
func (b *astbuilder) wantPointerAssign(left *ssa.Variable) bool {
	if left == nil {
		return false
	}
	if cur := b.PeekValue(left.GetName()); cur != nil && cur.GetType() != nil &&
		cur.GetType().GetTypeKind() == ssa.PointerKind {
		return true
	}
	if left.IsMemberCall() {
		obj, key := left.GetMemberCall()
		if obj != nil && key != nil {
			if ot, ok := ssa.ToObjectType(obj.GetType()); ok && ot != nil {
				if ft := ot.GetField(key); ft != nil && ft.GetTypeKind() == ssa.PointerKind {
					return true
				}
			}
		}
	}
	return false
}

// materializeStarLoad records an explicit *ptr rvalue use for NPD/UAF.
// Stack aliases must load the live origin (GetOriginValue). Heap slots
// (*int** after *slot = p) keep the stored @value payload.
func (b *astbuilder) materializeStarLoad(ptr ssa.Value) ssa.Value {
	if utils.IsNil(ptr) {
		return b.EmitConstInst(0)
	}
	owner := reachingObject(ptr)
	origin := b.GetOriginValue(owner)
	stored := b.ReadMemberCallValue(owner, b.EmitConstInstPlaceholder("@value"))
	loaded := origin
	if starLoadPreferStored(origin) && !utils.IsNil(stored) {
		loaded = stored
	}
	if utils.IsNil(loaded) {
		loaded = stored
	}
	if loaded == nil {
		loaded = b.EmitUndefined("memory")
	}
	if loaded == nil {
		return nil
	}
	site := loaded
	if cIsNullishConst(loaded) {
		// Keep the dereference site distinct from the null constant: NPD
		// scans value uses, and a null constant alone is not a use.
		if synthetic := b.EmitUndefined("deref"); synthetic != nil {
			synthetic.SetType(loaded.GetType())
			site = synthetic
		}
	}
	b.recordMemoryRead(site, ptr, loaded.GetType())
	ssa.MarkDeref(site, ptr)
	return loaded
}

func starLoadPreferStored(origin ssa.Value) bool {
	if utils.IsNil(origin) || origin.GetType() == nil {
		return true
	}
	switch origin.GetType().GetTypeKind() {
	case ssa.PointerKind, ssa.SliceTypeKind, ssa.ObjectTypeKind, ssa.MapTypeKind, ssa.StructTypeKind:
		return true
	default:
		return false
	}
}

// starPtrAccess implements *ptr.
// For *formal stores, two lvalues are needed: left (EmitConstPointer wrapper
// so PointerSideEffect writes back to the caller) and the formal's @pointer
// (so UAF sees the store as a member-use of the formal). Rather than threading
// the second lvalue back through every caller, starPtrAccess registers
// (left -> @pointer) in the builder's starAssignExtra map; the unified
// assignToVar channel picks it up and writes both with the same rhs.
func (b *astbuilder) starPtrAccess(ptr ssa.Value, ptrVar *ssa.Variable, isLeft bool) (ssa.Value, *ssa.Variable) {
	if obj, key := b.ArrayElement(ptr, nil, b.arrayAddresses); obj != nil {
		value, place := b.memberAccess(obj, key, false, isLeft)
		// The store needs both a field address for SSA projection and
		// the original pointer for dereference and alias facts.
		if isLeft && place != nil {
			if b.arrayStores == nil {
				b.arrayStores = make(map[*ssa.Variable]ssa.Value)
			}
			b.arrayStores[place] = ptr
		} else if !isLeft && !utils.IsNil(value) {
			ssa.MarkDeref(value, ptr)
		}
		return value, place
	}
	if utils.IsNil(ptr) || ptr.GetType() == nil || ptr.GetType().GetTypeKind() != ssa.PointerKind {
		return ptr, ptrVar
	}
	if isLeft {
		if p, ok := ssa.ToParameter(ptr); ok {
			b.ReferenceParameter(ptr.GetName(), p.FormalParameterIndex, ssa.PointerSideEffect)
			if !p.IsFreeValue && ptrVar != nil {
				extra := b.GetAndCreateOriginPointer(ptr)
				obj := b.EmitConstPointer(ptrVar)
				left := b.GetAndCreateOriginPointer(obj)
				if b.starAssignExtra == nil {
					b.starAssignExtra = make(map[*ssa.Variable]*ssa.Variable)
				}
				b.starAssignExtra[left] = extra
				return ptr, left
			}
		}
		left := b.GetAndCreateOriginPointer(reachingObject(ptr))
		return ptr, left
	}
	if p, ok := ssa.ToParameter(ptr); ok {
		b.ReferenceParameter(ptr.GetName(), p.FormalParameterIndex, ssa.PointerSideEffect)
	}
	return b.materializeStarLoad(ptr), ptrVar
}

// hasBinaryExpr is cheaper than len(ast.AllExpression()) >= 2 (avoids child slice alloc).
func hasBinaryExpr(ast *objcparser.ExpressionContext) bool {
	return ast.Expression(0) != nil && ast.Expression(1) != nil
}

func (b *astbuilder) applyAssignmentOp(opText string, right, newRight ssa.Value) ssa.Value {
	switch opText {
	case "=":
		return newRight
	case "*=":
		return b.EmitBinOp(ssa.OpMul, right, newRight)
	case "/=":
		return b.EmitBinOp(ssa.OpDiv, right, newRight)
	case "%=":
		return b.EmitBinOp(ssa.OpMod, right, newRight)
	case "+=":
		return b.EmitBinOp(ssa.OpAdd, right, newRight)
	case "-=":
		return b.EmitBinOp(ssa.OpSub, right, newRight)
	case "<<=":
		return b.EmitBinOp(ssa.OpShl, right, newRight)
	case ">>=":
		return b.EmitBinOp(ssa.OpShr, right, newRight)
	case "&=":
		return b.EmitBinOp(ssa.OpAnd, right, newRight)
	case "^=":
		return b.EmitBinOp(ssa.OpXor, right, newRight)
	case "|=":
		return b.EmitBinOp(ssa.OpOr, right, newRight)
	default:
		b.NewError(ssa.Warn, TAG, fmt.Sprintf("not find: %s", opText))
		return newRight
	}
}

func (b *astbuilder) buildExpression(ast *objcparser.ExpressionContext, isLeft bool) (ssa.Value, *ssa.Variable) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	handlerJumpExpression := func(condition ssa.Value, trueExpr, falseExpr func() ssa.Value, name string) ssa.Value {
		condition = b.ensureValue(condition)
		id := "@" + name + "_" + strconv.FormatInt(b.CurrentBlock.GetId(), 10)
		// Each expression has a fresh result, not an assignment to the
		// preceding expression's captured result.
		variable := b.CreateLocalVariable(id)
		b.AssignVariable(variable, b.EmitValueOnlyDeclare(id))

		ifb := b.CreateIfBuilder()
		ifb.SelectConstantInput = cfamily.ScalarCondition
		ifb.AppendItem(
			func() ssa.Value {
				return condition
			},
			func() {
				v := trueExpr()
				variable := b.CreateVariable(id)
				b.AssignVariable(variable, v)
			},
		)
		ifb.SetElse(func() {
			v := falseExpr()
			variable := b.CreateVariable(id)
			b.AssignVariable(variable, v)
		})
		ifb.Build()
		v := b.ReadValue(id)
		if name != ssa.TernaryExpressionVariable {
			// The value of a C logical expression is an int in {0,1}.
			if yes, ok := cfamily.ScalarCondition(v); ok {
				if yes {
					return b.EmitConstInst(1)
				}
				return b.EmitConstInst(0)
			}
		}
		return v
	}

	// 1. 一元运算符: unary_op = (Plus | Minus | Not | Caret | Star | And) expression
	if ast.GetUnary_op() != nil && ast.Expression(0) != nil {
		op := ast.GetUnary_op().GetText()
		needLeft := op == "&"
		right, left := b.buildExpression(ast.Expression(0).(*objcparser.ExpressionContext), needLeft)
		if right != nil {
			switch op {
			case "+":
				return b.EmitUnOp(ssa.OpPlus, right), nil
			case "-":
				return b.EmitUnOp(ssa.OpNeg, right), nil
			case "!":
				return cfamily.LogicalNot(b.FunctionBuilder, right), nil
			case "~":
				return b.EmitUnOp(ssa.OpBitwiseNot, right), nil
			case "*":
				return b.starPtrAccess(right, left, isLeft)
			case "&":
				if left != nil {
					return b.addressOf(left), nil
				}
			}
		}
		return right, nil
	}

	// 2. 乘法/除法/取模/位移/按位与: expression mul_op = (Star | Div | Mod | LeftShift | RightShift | And) expression
	if ast.ShiftRightTokens() != nil && hasBinaryExpr(ast) {
		op1, _ := b.buildExpression(ast.Expression(0).(*objcparser.ExpressionContext), false)
		op2, _ := b.buildExpression(ast.Expression(1).(*objcparser.ExpressionContext), false)
		if op1 != nil && op2 != nil {
			return b.EmitBinOp(ssa.OpShr, op1, op2), nil
		}
		return op1, nil
	}
	if ast.GetMul_op() != nil && hasBinaryExpr(ast) {
		op := ast.GetMul_op().GetText()
		op1, _ := b.buildExpression(ast.Expression(0).(*objcparser.ExpressionContext), false)
		op2, _ := b.buildExpression(ast.Expression(1).(*objcparser.ExpressionContext), false)
		if op1 != nil && op2 != nil {
			switch op {
			case "*":
				return b.EmitBinOp(ssa.OpMul, op1, op2), nil
			case "/":
				return b.EmitBinOp(ssa.OpDiv, op1, op2), nil
			case "%":
				return b.EmitBinOp(ssa.OpMod, op1, op2), nil
			case "<<":
				return b.EmitBinOp(ssa.OpShl, op1, op2), nil
			case ">>":
				return b.EmitBinOp(ssa.OpShr, op1, op2), nil
			case "&":
				return b.EmitBinOp(ssa.OpAnd, op1, op2), nil
			}
		}
		return op1, nil
	}

	// 3. 加法/减法/按位或/按位异或: expression add_op = (Plus | Minus | Or | Caret) expression
	if ast.GetAdd_op() != nil && hasBinaryExpr(ast) {
		op := ast.GetAdd_op().GetText()
		op1, _ := b.buildExpression(ast.Expression(0).(*objcparser.ExpressionContext), false)
		op2, _ := b.buildExpression(ast.Expression(1).(*objcparser.ExpressionContext), false)
		if op1 != nil && op2 != nil {
			switch op {
			case "+":
				return b.EmitBinOp(ssa.OpAdd, op1, op2), nil
			case "-":
				return b.EmitBinOp(ssa.OpSub, op1, op2), nil
			case "|":
				return b.EmitBinOp(ssa.OpOr, op1, op2), nil
			case "^":
				return b.EmitBinOp(ssa.OpXor, op1, op2), nil
			}
		}
		return op1, nil
	}

	// 4. 关系运算符: expression rel_op = (Equal | NotEqual | Less | LessEqual | Greater | GreaterEqual) expression
	if ast.GetRel_op() != nil && hasBinaryExpr(ast) {
		op := ast.GetRel_op().GetText()
		op1, _ := b.buildExpression(ast.Expression(0).(*objcparser.ExpressionContext), false)
		op2, _ := b.buildExpression(ast.Expression(1).(*objcparser.ExpressionContext), false)
		if op1 != nil && op2 != nil {
			switch op {
			case "==":
				return cfamily.Comparison(b.FunctionBuilder, ssa.OpEq, op1, op2), nil
			case "!=":
				return cfamily.Comparison(b.FunctionBuilder, ssa.OpNotEq, op1, op2), nil
			case "<":
				return cfamily.Comparison(b.FunctionBuilder, ssa.OpLt, op1, op2), nil
			case "<=":
				return cfamily.Comparison(b.FunctionBuilder, ssa.OpLtEq, op1, op2), nil
			case ">":
				return cfamily.Comparison(b.FunctionBuilder, ssa.OpGt, op1, op2), nil
			case ">=":
				return cfamily.Comparison(b.FunctionBuilder, ssa.OpGtEq, op1, op2), nil
			}
		}
		return op1, nil
	}

	// 5. 逻辑与 (short-circuit)
	if ast.AndAnd() != nil && hasBinaryExpr(ast) {
		leftExpr := ast.Expression(0).(*objcparser.ExpressionContext)
		rightExpr := ast.Expression(1).(*objcparser.ExpressionContext)
		left, _ := b.buildExpression(leftExpr, false)
		if left == nil {
			return nil, nil
		}
		return handlerJumpExpression(
			left,
			func() ssa.Value {
				right, _ := b.buildExpression(rightExpr, false)
				return b.ensureValue(right)
			},
			func() ssa.Value { return left },
			ssa.AndExpressionVariable,
		), nil
	}

	// 6. 逻辑或 (short-circuit)
	if ast.OrOr() != nil && hasBinaryExpr(ast) {
		leftExpr := ast.Expression(0).(*objcparser.ExpressionContext)
		rightExpr := ast.Expression(1).(*objcparser.ExpressionContext)
		left, _ := b.buildExpression(leftExpr, false)
		if left == nil {
			return nil, nil
		}
		return handlerJumpExpression(
			left,
			func() ssa.Value { return left },
			func() ssa.Value {
				right, _ := b.buildExpression(rightExpr, false)
				return b.ensureValue(right)
			},
			ssa.OrExpressionVariable,
		), nil
	}

	// 7. 括号表达式 / keyword cast `(void) x` `(int) y`
	if ast.BuiltinCastType() != nil && ast.Expression(0) != nil {
		right, left := b.buildExpression(ast.Expression(0).(*objcparser.ExpressionContext), isLeft)
		return b.applyBuiltinCast(ast.BuiltinCastType().(*objcparser.BuiltinCastTypeContext), right), left
	}
	if ast.LeftParen() != nil && ast.RightParen() != nil {
		if ce := ast.CoreExpressions(); ce != nil {
			vals := b.buildCoreExpressions(ce.(*objcparser.CoreExpressionsContext))
			if len(vals) > 0 {
				return vals[len(vals)-1], nil
			}
			return b.EmitConstInst(0), nil
		}
		if ast.Expression(0) != nil {
			return b.buildExpression(ast.Expression(0).(*objcparser.ExpressionContext), false)
		}
	}

	// 8. 三元表达式 and GNU/Clang ObjC elvis operator `a ?: b`.
	if ast.Question() != nil {
		exprs := ast.AllExpression()
		condExpr := exprs[0].(*objcparser.ExpressionContext)
		condition, _ := b.buildExpression(condExpr, false)
		if len(exprs) == 2 {
			falseExpr := exprs[1].(*objcparser.ExpressionContext)
			leftValue := b.ensureValue(condition)
			return handlerJumpExpression(
				leftValue,
				func() ssa.Value { return leftValue },
				func() ssa.Value {
					value2, _ := b.buildExpression(falseExpr, false)
					return b.ensureValue(value2)
				},
				ssa.TernaryExpressionVariable,
			), nil
		}
		if len(exprs) >= 3 {
			trueExpr := exprs[1].(*objcparser.ExpressionContext)
			falseExpr := exprs[2].(*objcparser.ExpressionContext)
			return handlerJumpExpression(
				condition,
				func() ssa.Value {
					value1, _ := b.buildExpression(trueExpr, false)
					return b.ensureValue(value1)
				},
				func() ssa.Value {
					value2, _ := b.buildExpression(falseExpr, false)
					return b.ensureValue(value2)
				},
				ssa.TernaryExpressionVariable,
			), nil
		}
	}

	// 9. 基本表达式: castExpression
	if p := ast.CastExpression(); p != nil {
		return b.buildCastExpression(p.(*objcparser.CastExpressionContext), isLeft)
	}

	// 10. 赋值表达式: statementsExpression
	if a := ast.AssignmentExpression(); a != nil {
		return b.buildAssignmentExpression(a.(*objcparser.AssignmentExpressionContext)), nil
	}

	// 11. 语句表达式: statementsExpression
	if s := ast.StatementsExpression(); s != nil {
		return b.buildStatementsExpression(s.(*objcparser.StatementsExpressionContext)), nil
	}

	// TODO: lower Objective-C++ lambda, new, typename and other C++ expression
	// nodes to SSA values. Objective-C++ TUs parse them so mixed files compile;
	// unconverted C++ expressions currently fall back to an unknown value.
	return b.EmitConstInst(0), b.CreateVariable("")
}

// With typedef names the grammar can read R (*f)(T *) = target as two
// postfix calls. Such a call result is not an assignable C lvalue. Recover
// the binding before lowering either suffix into a spurious call.
func functionPointerBinding(cast *objcparser.CastExpressionContext) string {
	if cast.UnaryExpression() == nil {
		return ""
	}
	post := cast.UnaryExpression().PostfixExpression()
	if post == nil || post.PrimaryExpression() == nil || post.PrimaryExpression().Identifier() == nil {
		return ""
	}
	parts := post.AllPostfixSuffix()
	if len(parts) != 2 || parts[0].ArgumentExpressionList() == nil || parts[1].LeftParen() == nil {
		return ""
	}
	args := parts[0].ArgumentExpressionList().AllMacroArgument()
	if len(args) != 1 || args[0].Expression() == nil {
		return ""
	}
	ptr := args[0].Expression()
	if ptr.Star() == nil || ptr.Expression(0) == nil || ptr.Expression(0).CastExpression() == nil {
		return ""
	}
	unary := ptr.Expression(0).CastExpression().UnaryExpression()
	if unary == nil || unary.PostfixExpression() == nil {
		return ""
	}
	name := unary.PostfixExpression().PrimaryExpression()
	if name == nil || name.Identifier() == nil || ptr.GetText() != "*"+name.GetText() {
		return ""
	}
	return name.GetText()
}

func (b *astbuilder) buildCoreExpression(ast *objcparser.CoreExpressionContext) ssa.Value {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if ast.BuiltinCastType() != nil {
		var right ssa.Value
		if e := ast.Expression(0); e != nil {
			right, _ = b.buildExpression(e.(*objcparser.ExpressionContext), false)
		}
		right = b.applyBuiltinCast(ast.BuiltinCastType().(*objcparser.BuiltinCastTypeContext), right)
		if op := ast.AssignmentOperator(); op != nil {
			if e := ast.Expression(1); e != nil {
				newRight, _ := b.buildExpression(e.(*objcparser.ExpressionContext), false)
				right = b.applyAssignmentOp(op.GetText(), right, newRight)
			}
		}
		if utils.IsNil(right) {
			right = b.EmitConstInst(0)
		}
		return right
	}

	if c := ast.ComplexCoreExpression(); c != nil {
		if e := c.(*objcparser.ComplexCoreExpressionContext).Expression(); e != nil {
			v, _ := b.buildExpression(e.(*objcparser.ExpressionContext), false)
			if !utils.IsNil(v) {
				return v
			}
		}
		return b.EmitConstInst(0)
	}

	prefix := ast.AssignPrefix()
	if prefix == nil {
		return b.EmitConstInst(0)
	}
	assignPrefix := prefix.(*objcparser.AssignPrefixContext)
	castCtx := assignPrefix.CastExpression()
	if castCtx == nil {
		return b.EmitConstInst(0)
	}
	castAST := castCtx.(*objcparser.CastExpressionContext)

	if op := ast.AssignmentOperator(); op != nil {
		if e := ast.Expression(0); e != nil {
			if assignPrefix.Star() != nil {
				return b.applyAssignmentFromStarCast(castAST, op.(*objcparser.AssignmentOperatorContext), e.(*objcparser.ExpressionContext))
			}
			if op.GetText() == "=" {
				if name := functionPointerBinding(castAST); name != "" {
					value, _ := b.buildExpression(e.(*objcparser.ExpressionContext), false)
					b.AssignVariable(b.CreateLocalVariable(name), value)
					return value
				}
			}
			return b.applyAssignmentFromCast(castAST, op.(*objcparser.AssignmentOperatorContext), e.(*objcparser.ExpressionContext))
		}
	}

	if assignPrefix.Star() != nil {
		right, _ := b.derefCastLvalue(castAST, false)
		if utils.IsNil(right) {
			right = b.EmitConstInst(0)
		}
		return right
	}

	right, _ := b.buildCastExpression(castAST, false)
	if utils.IsNil(right) {
		right = b.EmitConstInst(0)
	}
	return right
}

func (b *astbuilder) leftFromStarCast(castCtx *objcparser.CastExpressionContext, isLeft bool) (ssa.Value, *ssa.Variable) {
	right, innerLeft := b.buildCastExpression(castCtx, false)
	return b.starPtrAccess(right, innerLeft, isLeft)
}

func (b *astbuilder) derefCastLvalue(castCtx *objcparser.CastExpressionContext, isLeft bool) (ssa.Value, *ssa.Variable) {
	return b.leftFromStarCast(castCtx, isLeft)
}

func (b *astbuilder) applyAssignmentFromStarCast(
	castCtx *objcparser.CastExpressionContext,
	op *objcparser.AssignmentOperatorContext,
	expr *objcparser.ExpressionContext,
) ssa.Value {
	recoverRange := b.SetRange(&castCtx.BaseParserRuleContext)
	defer recoverRange()

	addr, left := b.leftFromStarCast(castCtx, true)
	return b.finishAssignment(addr, left, op.GetText(), expr)
}

func (b *astbuilder) applyAssignmentFromCast(
	castCtx *objcparser.CastExpressionContext,
	op *objcparser.AssignmentOperatorContext,
	expr *objcparser.ExpressionContext,
) ssa.Value {
	recoverRange := b.SetRange(&castCtx.BaseParserRuleContext)
	defer recoverRange()

	addr, left := b.buildCastExpression(castCtx, true)
	return b.finishAssignment(addr, left, op.GetText(), expr)
}

func (b *astbuilder) finishAssignment(addr ssa.Value, left *ssa.Variable, op string, expr *objcparser.ExpressionContext) ssa.Value {
	var old ssa.Value
	if op != "=" {
		old = b.readLvalue(addr, left)
	}
	rhs, _ := b.buildExpression(expr, false)
	value := b.applyAssignmentOp(op, old, b.ensureValue(rhs))
	b.assignToVar(left, addr, value)
	return b.ensureValue(value)
}

func (b *astbuilder) buildAssignmentExpression(ast *objcparser.AssignmentExpressionContext) ssa.Value {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	var right ssa.Value

	if leftExpr := ast.LeftExpression(); leftExpr != nil {
		if a := ast.AssignmentOperator(); a != nil {
			if e := ast.Expression(); e != nil {
				addr, left := b.buildLeftExpression(leftExpr.(*objcparser.LeftExpressionContext), true)
				right = b.finishAssignment(addr, left, a.GetText(), e.(*objcparser.ExpressionContext))
			}
		}
	}

	if utils.IsNil(right) {
		right = b.EmitConstInst(0)
	}
	return right
}

func (b *astbuilder) buildUnaryExpression(ast *objcparser.UnaryExpressionContext, isLeft bool) (ssa.Value, *ssa.Variable) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()
	var right ssa.Value
	var left *ssa.Variable

	// 1. 前缀 ++/--: ('++' | '--') leftExpression
	if ast.PlusPlus() != nil || ast.MinusMinus() != nil {
		if leftExpr := ast.LeftExpression(); leftExpr != nil {
			addr, left := b.buildLeftExpression(leftExpr.(*objcparser.LeftExpressionContext), true)
			if left != nil {
				right = b.readLvalue(addr, left)
				if utils.IsNil(right) {
					right = b.EmitConstInst(0)
				}
				if ast.PlusPlus() != nil {
					right = b.EmitBinOp(ssa.OpAdd, right, b.EmitConstInst(1))
				} else if ast.MinusMinus() != nil {
					right = b.EmitBinOp(ssa.OpSub, right, b.EmitConstInst(1))
				}
				b.assignToVar(left, addr, right)
			}
			return right, left
		}
	}

	// 2. 取地址 &: '&' leftExpression
	if ast.And() != nil {
		if leftExpr := ast.LeftExpression(); leftExpr != nil {
			_, left = b.buildLeftExpression(leftExpr.(*objcparser.LeftExpressionContext), true)
			if left != nil {
				return b.addressOf(left), nil
			}
		}
	}

	// 3. 指针解引用: '*' unaryExpression
	if len(ast.AllStar()) > 0 {
		if u := ast.UnaryExpression(); u != nil {
			right, left = b.buildUnaryExpression(u.(*objcparser.UnaryExpressionContext), false)
			right, left = b.starPtrAccess(right, left, isLeft)
		}
	}

	// 3. ('sizeof' | '_Alignof') '(' typeName ')'
	if t := ast.TypeName(); t != nil && ast.Sizeof() != nil {
		ssatype := b.buildTypeName(t.(*objcparser.TypeNameContext))
		return b.EmitCall(b.NewCall(b.EmitUndefined(ast.Sizeof().GetText()), ssa.Values{b.GetDefaultValue(ssatype)})), nil
	}

	// 4. '&&' unaryExpression - GCC 标签地址扩展
	if ast.AndAnd() != nil {
		if u := ast.UnaryExpression(); u != nil {
			// 尝试从 unaryExpression 中提取标签名
			// 通常 &&label 中的 label 是一个标识符
			if postfix := u.(*objcparser.UnaryExpressionContext).PostfixExpression(); postfix != nil {
				if primary := postfix.(*objcparser.PostfixExpressionContext).PrimaryExpression(); primary != nil {
					if id := primary.(*objcparser.PrimaryExpressionContext).Identifier(); id != nil {
						labelName := id.GetText()
						// 获取或创建标签
						labelBuilder := b.GetLabelByName(labelName)
						_ = labelBuilder
						// 标签地址通常作为指针值返回
						// 这里我们返回标签的引用（作为特殊值）
						labelValue := b.EmitUndefined(fmt.Sprintf("&&%s", labelName))
						labelValue.SetType(ssa.NewPointerType())
						return labelValue, nil
					}
				}
			}
			// 如果无法提取标签名，递归处理
			return b.buildUnaryExpression(u.(*objcparser.UnaryExpressionContext), isLeft)
		}
	}

	// 5. postfixExpression
	if p := ast.PostfixExpression(); p != nil {
		right, left = b.buildPostfixExpression(p.(*objcparser.PostfixExpressionContext), isLeft)
	}

	return right, left
}

func (b *astbuilder) buildPostfixExpression(ast *objcparser.PostfixExpressionContext, isLeft bool) (ssa.Value, *ssa.Variable) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	var right ssa.Value
	var left *ssa.Variable

	// log.Infof("exp = %s\n", ast.GetText())

	suffixes := ast.AllPostfixSuffix()
	wantPlace := func(next int) bool {
		if next == len(suffixes) {
			return isLeft
		}
		return suffixes[next].PlusPlus() != nil || suffixes[next].MinusMinus() != nil
	}

	// Objective-C++ qualified calls (`demo::Twice(x)`) must not first turn the
	// namespace name into an unrelated local value.
	if r, l, consumed, ok := b.cppTryQualifiedPostfix(ast, isLeft); ok {
		right, left = r, l
		for i := consumed; i < len(suffixes); i++ {
			sf, _ := suffixes[i].(*objcparser.PostfixSuffixContext)
			if sf == nil {
				continue
			}
			if id, ok := cppPostfixMemberName(sf); ok && i+1 < len(suffixes) {
				if callSuffix, ok := suffixes[i+1].(*objcparser.PostfixSuffixContext); ok && cppPostfixIsCall(callSuffix) {
					if fn, recv, ok := b.cppResolveMemberCall(right, id); ok {
						args := b.cppEvalCallSuffix(callSuffix)
						callArgs := args
						if recv != nil {
							callArgs = append(ssa.Values{recv}, args...)
						}
						right = b.EmitCall(b.NewCall(fn, callArgs))
						left = nil
						i++
						continue
					}
				}
			}
			right, left = b.buildPostfixSuffix(sf, right, left, wantPlace(i+1))
		}
		return right, left
	}

	start := 0
	if p := ast.PrimaryExpression(); p != nil {
		pCtx, _ := p.(*objcparser.PrimaryExpressionContext)
		// Unqualified method call inside a C++ member body.
		if pCtx != nil && pCtx.Identifier() != nil && len(suffixes) > 0 {
			if callSuffix, ok := suffixes[0].(*objcparser.PostfixSuffixContext); ok && cppPostfixIsCall(callSuffix) {
				if fn, recv, ok := b.cppResolveUnqualifiedMethodCall(pCtx.Identifier().GetText()); ok {
					args := b.cppEvalCallSuffix(callSuffix)
					callArgs := args
					if recv != nil {
						callArgs = append(ssa.Values{recv}, args...)
					}
					right = b.EmitCall(b.NewCall(fn, callArgs))
					left = nil
					start = 1
				}
			}
		}
		if start == 0 {
			right, left = b.buildPrimaryExpression(p.(*objcparser.PrimaryExpressionContext), wantPlace(0))
		}
	} else if t := ast.TypeName(); t != nil && ast.InitializerList() != nil {
		typ := b.buildTypeName(t.(*objcparser.TypeNameContext))
		right = b.buildInitializerList(ast.InitializerList().(*objcparser.InitializerListContext), typ)
	}
	for i := start; i < len(suffixes); i++ {
		sf, _ := suffixes[i].(*objcparser.PostfixSuffixContext)
		if sf == nil {
			continue
		}
		if id, ok := cppPostfixMemberName(sf); ok && i+1 < len(suffixes) {
			if callSuffix, ok := suffixes[i+1].(*objcparser.PostfixSuffixContext); ok && cppPostfixIsCall(callSuffix) {
				if fn, recv, ok := b.cppResolveMemberCall(right, id); ok {
					args := b.cppEvalCallSuffix(callSuffix)
					callArgs := args
					if recv != nil {
						callArgs = append(ssa.Values{recv}, args...)
					}
					right = b.EmitCall(b.NewCall(fn, callArgs))
					left = nil
					i++
					continue
				}
			}
		}
		right, left = b.buildPostfixSuffix(sf, right, left, wantPlace(i+1))
	}
	return right, left
}

// buildPostfixSuffix 处理后缀操作（数组下标、函数调用、成员访问、++/--）
func (b *astbuilder) buildPostfixSuffix(ast *objcparser.PostfixSuffixContext, right ssa.Value, left *ssa.Variable, isLeft bool) (ssa.Value, *ssa.Variable) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()
	// 1. 数组下标：'[' expression ']'
	if ast.LeftBracket() != nil && ast.RightBracket() != nil {
		if e := ast.Expression(); e != nil {
			index, _ := b.buildExpression(e.(*objcparser.ExpressionContext), false)
			if !isLeft {
				if value, ok := b.literals.Element(right, index); ok {
					return b.EmitConstInst(value), nil
				}
			}
			return b.indexAccess(right, index, isLeft)
		}
	}

	// 2. 函数调用：'(' argumentExpressionList? ')'
	if ast.LeftParen() != nil && ast.RightParen() != nil {
		var args ssa.Values
		if a := ast.ArgumentExpressionList(); a != nil {
			args = b.buildArgumentExpressionList(a.(*objcparser.ArgumentExpressionListContext))
		}

		if utils.IsNil(right) {
			// Preserve evaluated arguments and subsequent statements if an
			// unsupported callee expression failed to produce an SSA value.
			var file string
			if e := b.GetProgram().GetCurrentEditor(); e != nil {
				file = e.GetFilename()
			}
			b.GetProgram().RecordCompileDiagnostic("file", file, "C call without a lowered callee")
			// A macro-expanded member access may have no resolved target.
			// Retain the call and its arguments with an explicit unknown callee.
			right = b.EmitUndefined("unresolved-callee")
		}
		switch right.GetName() {
		case "malloc", "calloc", "valloc", "memalign":
			right = b.emitHeapAllocFromArgs(right.GetName(), args)
			return right, left
		case "realloc":
			// realloc moves/frees the old pointer; emit a kill call then a fresh alloc.
			if len(args) > 0 {
				killCall := b.EmitCall(b.NewCall(right, args))
				if killCall != nil {
					ssa.MarkRealloc(killCall, args[0])
				}
			}
			right = b.emitHeapAllocFromArgs("realloc", args)
			return right, left
		case "free":
			call := b.EmitCall(b.NewCall(right, args))
			if call != nil && len(args) > 0 {
				ssa.MarkFree(call, args[0])
			}
			return call, left
		}
		right = b.EmitCall(b.NewCall(right, args))
		return right, left
	}

	// 3. 后缀 ++/--
	if ast.PlusPlus() != nil || ast.MinusMinus() != nil {
		if left != nil {
			addr := right
			right = b.ensureValue(b.readLvalue(addr, left))
			oldRight := right
			if ast.PlusPlus() != nil {
				right = b.EmitBinOp(ssa.OpAdd, right, b.EmitConstInst(1))
			} else {
				right = b.EmitBinOp(ssa.OpSub, right, b.EmitConstInst(1))
			}
			b.assignToVar(left, addr, right)
			return oldRight, left
		}
	}

	// 4. 结构体成员：'.' Identifier 或 '->' Identifier
	if ast.Dot() != nil || ast.Arrow() != nil {
		if id := ast.Identifier(); id != nil {
			return b.memberAccess(right, b.emitMemberKey(id.GetText()), ast.Arrow() != nil, isLeft)
		}
	}

	return right, left
}

func (b *astbuilder) buildInitializerList(ast *objcparser.InitializerListContext, ssatype ...ssa.Type) ssa.Value {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	var shape *ssa.ObjectType
	if len(ssatype) > 0 {
		shape = ssa.UnderlyingObjectType(ssatype[0])
		if shape == nil && len(ast.AllInitializer()) == 1 && ssatype[0] != nil && ssatype[0].GetTypeKind() != ssa.AnyTypeKind {
			return b.buildInitializer(ast.Initializer(0).(*objcparser.InitializerContext), ssatype...)
		}
	}
	if shape == nil {
		shape = ssa.NewSliceType(ssa.CreateAnyType())
	}
	// Collect designators before allocating an array of omitted extent. Its
	// Make must have the final size before any element store executes.
	type entry struct {
		path ssa.Values
		init *objcparser.InitializerContext
	}
	var entries []entry
	var path ssa.Values
	pos, length := 0, 0
	for _, node := range ast.GetChildren() {
		switch item := node.(type) {
		case *objcparser.DesignationContext:
			path = b.buildDesignation(item)
			if len(path) > 0 {
				if c, ok := ssa.ToConstInst(path[0]); ok && c.IsNumber() {
					pos = int(c.Number())
				} else {
					for i, k := range shape.Keys {
						if k.String() == path[0].String() {
							pos = i
							break
						}
					}
				}
			}
		case *objcparser.InitializerContext:
			if len(path) == 0 {
				if shape.Kind == ssa.StructTypeKind && pos >= 0 && pos < len(shape.Keys) {
					path = ssa.Values{shape.Keys[pos]}
				} else {
					path = ssa.Values{b.EmitConstInst(pos)}
				}
			}
			entries = append(entries, entry{path, item})
			pos++
			length = max(length, pos)
			path = nil
		}
	}
	if shape.Kind == ssa.SliceTypeKind && shape.Len == 0 {
		shape.Len = length
	}
	obj := b.GetDefaultValue(shape)
	for _, item := range entries {
		base := obj
		for _, k := range item.path[:len(item.path)-1] {
			base, _ = b.memberAccess(base, k, false, false)
		}
		addr, left := b.memberAccess(base, item.path[len(item.path)-1], false, true)
		if addr != nil {
			v := b.buildInitializer(item.init, addr.GetType())
			b.assignToVar(left, addr, v)
		}
	}
	return obj
}

func (b *astbuilder) buildInitializer(ast *objcparser.InitializerContext, ssatype ...ssa.Type) ssa.Value {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	var value ssa.Value
	if a := ast.Expression(); a != nil {
		value, _ = b.buildExpression(a.(*objcparser.ExpressionContext), false)
		if len(ssatype) > 0 {
			shape := ssa.UnderlyingObjectType(ssatype[0])
			lit, ok := ssa.ToConstInst(value)
			if ok && lit.IsString() && shape != nil && shape.Kind == ssa.SliceTypeKind && shape.FieldType != nil && shape.FieldType.GetTypeKind() == ssa.ByteTypeKind {
				text := strings.ReplaceAll(lit.VarString(), "%%", "%")
				if shape.Len == 0 {
					shape.Len = len(text) + 1
				}
				obj := b.GetDefaultValue(shape)
				for i, n := 0, cfamily.ArrayBytes(text, shape.Len); i < n; i++ {
					ch := 0
					if i < len(text) {
						ch = int(text[i])
					}
					addr, left := b.memberAccess(obj, b.EmitConstInst(i), false, true)
					b.assignToVar(left, addr, b.EmitConstInst(ch))
				}
				return obj
			}
		}
	} else if i := ast.InitializerList(); i != nil {
		value = b.buildInitializerList(i.(*objcparser.InitializerListContext), ssatype...)
	}
	if utils.IsNil(value) {
		value = b.EmitConstInst(0)
	}

	return value
}

func (b *astbuilder) buildDesignation(ast *objcparser.DesignationContext) ssa.Values {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if d := ast.DesignatorList(); d != nil {
		return b.buildDesignatorList(d.(*objcparser.DesignatorListContext))
	}
	return nil
}

func (b *astbuilder) buildDesignatorList(ast *objcparser.DesignatorListContext) ssa.Values {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	var ret ssa.Values
	for _, d := range ast.AllDesignator() {
		ret = append(ret, b.buildDesignator(d.(*objcparser.DesignatorContext)))
	}
	return ret
}

func (b *astbuilder) buildDesignator(ast *objcparser.DesignatorContext) ssa.Value {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	var value ssa.Value
	if e := ast.Expression(); e != nil {
		value, _ = b.buildExpression(e.(*objcparser.ExpressionContext), false)
	} else if id := ast.Identifier(); id != nil {
		value = b.EmitConstInst(id.GetText())
	}
	if utils.IsNil(value) {
		value = b.EmitConstInst(0)
	}

	return value
}

func (b *astbuilder) buildCastExpression(ast *objcparser.CastExpressionContext, isLeft bool) (ssa.Value, *ssa.Variable) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	var right ssa.Value
	var left *ssa.Variable
	if t := ast.TypeName(); t != nil {
		ssatype := b.buildTypeName(t.(*objcparser.TypeNameContext))
		if c := ast.CastOperand(); c != nil {
			right, left = b.buildCastOperand(c.(*objcparser.CastOperandContext), isLeft)
		}
		if right != nil && !isLeft && ssatype != nil {
			existingType := right.GetType()
			if utils.IsNil(existingType) || !ssa.TypeEqual(existingType, ssatype) {
				if casted := b.EmitTypeCast(right, ssatype); casted != nil {
					right = casted
				}
			}
		}
	} else if u := ast.UnaryExpression(); u != nil {
		right, left = b.buildUnaryExpression(u.(*objcparser.UnaryExpressionContext), isLeft)
	} else if d := ast.DigitSequence(); d != nil {
		// DigitSequence 在 castExpression 中可能用于数字字面量
		// 尝试解析为整数常量
		text := d.GetText()
		if val, err := strconv.ParseInt(text, 10, 64); err == nil {
			right = b.EmitConstInst(val)
		} else {
			// 如果解析失败，作为字符串常量处理
			right = b.EmitConstInst(text)
		}
	}

	return right, left
}

// buildCastOperand handles `(type)-x`, `(type)~*p`, `(type)!x` and the plain
// `(type)x` form. The unary variants need their own rule: the operand of a cast
// whose type is a typedef or a struct/union tag is not an expression in the
// grammar, so `(zval*)-1` and `(zend_uchar)~*p` failed to parse.
func (b *astbuilder) buildCastOperand(ast *objcparser.CastOperandContext, isLeft bool) (ssa.Value, *ssa.Variable) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if c := ast.CastExpression(); c != nil {
		return b.buildCastExpression(c.(*objcparser.CastExpressionContext), isLeft)
	}

	var value ssa.Value
	var left *ssa.Variable
	if c := ast.CastOperand(); c != nil {
		value, left = b.buildCastOperand(c.(*objcparser.CastOperandContext), false)
	}
	if value == nil {
		return nil, left
	}
	switch {
	case ast.Minus() != nil:
		return b.EmitUnOp(ssa.OpNeg, value), nil
	case ast.Plus() != nil:
		return b.EmitUnOp(ssa.OpPlus, value), nil
	case ast.Tilde() != nil:
		return b.EmitUnOp(ssa.OpBitwiseNot, value), nil
	case ast.Not() != nil:
		return b.EmitUnOp(ssa.OpNot, value), nil
	case ast.Caret() != nil:
		// Unary ^ is a GCC extension; keep the operand value.
		return value, nil
	}
	return value, left
}

func (b *astbuilder) buildLeftExpression(ast *objcparser.LeftExpressionContext, isLeft bool) (ssa.Value, *ssa.Variable) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	// 1. '*' unaryExpression | '*' castExpression - 解引用
	if ast.Star() != nil {
		if u := ast.UnaryExpression(); u != nil {
			right, left := b.buildUnaryExpression(u.(*objcparser.UnaryExpressionContext), false)
			return b.starPtrAccess(right, left, isLeft)
		}
		if c := ast.CastExpression(); c != nil {
			return b.derefCastLvalue(c.(*objcparser.CastExpressionContext), isLeft)
		}
	}

	// 2. postfixExpressionLvalue
	if p := ast.PostfixExpressionLvalue(); p != nil {
		return b.buildPostfixExpressionLvalue(p.(*objcparser.PostfixExpressionLvalueContext), isLeft)
	}

	// 3. '(' leftExpression ')'
	if ast.LeftParen() != nil && ast.RightParen() != nil {
		if leftExpr := ast.LeftExpression(); leftExpr != nil {
			return b.buildLeftExpression(leftExpr.(*objcparser.LeftExpressionContext), isLeft)
		}
	}

	// 4. C++ class-prvalue assignment target: build the call for side effects.
	if p := ast.PostfixExpression(); p != nil {
		val, _ := b.buildPostfixExpression(p.(*objcparser.PostfixExpressionContext), false)
		return val, nil
	}

	return b.EmitConstInst(0), b.CreateVariable("")
}

func (b *astbuilder) buildPostfixExpressionLvalue(ast *objcparser.PostfixExpressionLvalueContext, isLeft bool) (ssa.Value, *ssa.Variable) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	var right ssa.Value
	var left *ssa.Variable

	suffixes := ast.AllPostfixSuffixLvalue()
	if p := ast.PrimaryExpression(); p != nil {
		right, left = b.buildPrimaryExpression(p.(*objcparser.PrimaryExpressionContext), isLeft && len(suffixes) == 0)
	} else if t := ast.TypeName(); t != nil && ast.InitializerList() != nil {
		typ := b.buildTypeName(t.(*objcparser.TypeNameContext))
		right = b.buildInitializerList(ast.InitializerList().(*objcparser.InitializerListContext), typ)
	}
	for i, suffix := range suffixes {
		right, left = b.buildPostfixSuffixLvalue(suffix.(*objcparser.PostfixSuffixLvalueContext), right, left, isLeft && i == len(suffixes)-1)
	}

	return right, left
}

// buildPostfixSuffixLvalue 处理左值后缀操作（数组下标、成员访问，不包括函数调用）
func (b *astbuilder) buildPostfixSuffixLvalue(ast *objcparser.PostfixSuffixLvalueContext, right ssa.Value, left *ssa.Variable, isLeft bool) (ssa.Value, *ssa.Variable) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()
	if p := ast.PostfixSuffixLvalue(); p != nil {
		right, left = b.buildPostfixSuffixLvalue(p.(*objcparser.PostfixSuffixLvalueContext), right, left, false)
	}
	if e := ast.Expression(); e != nil {
		index, _ := b.buildExpression(e.(*objcparser.ExpressionContext), false)
		if !isLeft {
			if value, ok := b.literals.Element(right, index); ok {
				return b.EmitConstInst(value), nil
			}
		}
		return b.indexAccess(right, index, isLeft)
	}
	if id := ast.Identifier(); id != nil {
		return b.memberAccess(right, b.emitMemberKey(id.GetText()), ast.Arrow() != nil, isLeft)
	}
	return right, left
}

func (b *astbuilder) buildPrimaryExpression(ast *objcparser.PrimaryExpressionContext, isLeft bool) (ssa.Value, *ssa.Variable) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	// Objective-C primary expressions: @string, @selector/@encode,
	// @[...]/@{...}/@(...), block literals and [receiver selector].
	if e := ast.ObjcStringLiteralExpression(); e != nil {
		if c, ok := e.(*objcparser.ObjcStringLiteralExpressionContext); ok {
			return b.objcStringLiteralValue(c), nil
		}
	}
	if e := ast.ObjcSelectorExpression(); e != nil {
		if c, ok := e.(*objcparser.ObjcSelectorExpressionContext); ok {
			return b.buildObjcSelectorExpression(c), nil
		}
	}
	if e := ast.ObjcEncodeExpression(); e != nil {
		if c, ok := e.(*objcparser.ObjcEncodeExpressionContext); ok {
			return b.buildObjcEncodeExpression(c), nil
		}
	}
	if e := ast.ObjcProtocolExpression(); e != nil {
		if c, ok := e.(*objcparser.ObjcProtocolExpressionContext); ok {
			return b.buildObjcProtocolExpression(c), nil
		}
	}
	if e := ast.ObjcArrayLiteral(); e != nil {
		if c, ok := e.(*objcparser.ObjcArrayLiteralContext); ok {
			return b.buildObjcArrayLiteral(c), nil
		}
	}
	if e := ast.ObjcDictionaryLiteral(); e != nil {
		if c, ok := e.(*objcparser.ObjcDictionaryLiteralContext); ok {
			return b.buildObjcDictionaryLiteral(c), nil
		}
	}
	if e := ast.ObjcBoxedExpression(); e != nil {
		if c, ok := e.(*objcparser.ObjcBoxedExpressionContext); ok {
			return b.buildObjcBoxedExpression(c), nil
		}
	}
	if e := ast.ObjcBlockLiteral(); e != nil {
		if c, ok := e.(*objcparser.ObjcBlockLiteralContext); ok {
			return b.buildObjcBlockLiteral(c), nil
		}
	}
	if e := ast.ObjcMessageExpression(); e != nil {
		if c, ok := e.(*objcparser.ObjcMessageExpressionContext); ok {
			return b.buildObjcMessageExpression(c), nil
		}
	}
	if e := ast.ObjcAvailabilityExpression(); e != nil {
		// Static analysis cannot prove the deployment target; keep the
		// availability check boolean and continue building the guarded code.
		return b.EmitConstInst(true), nil
	}
	if e := ast.CppLambdaExpression(); e != nil {
		if c, ok := e.(*objcparser.CppLambdaExpressionContext); ok {
			return b.buildCppLambdaExpression(c), nil
		}
	}
	if e := ast.CppNewExpression(); e != nil {
		if c, ok := e.(*objcparser.CppNewExpressionContext); ok {
			return b.buildCppNewExpression(c), nil
		}
	}
	if e := ast.CppTemplateCallExpression(); e != nil {
		if c, ok := e.(*objcparser.CppTemplateCallExpressionContext); ok {
			return b.buildCppTemplateCallExpression(c), nil
		}
	}
	if e := ast.CppTemplateBracedExpression(); e != nil {
		if c, ok := e.(*objcparser.CppTemplateBracedExpressionContext); ok {
			return b.buildCppTemplateBracedExpression(c), nil
		}
	}
	if e := ast.CppTypenameSpecifier(); e != nil {
		return b.EmitUndefined("typename"), nil
	}

	// 1. Identifier
	if id := ast.Identifier(); id != nil {
		text := id.GetText()

		// CreateVariable before PeekValue preserves existing scope/binding behavior.
		left := b.CreateVariable(text)
		if object := b.fileObject(text); object != nil {
			if isLeft {
				return object.address, left
			}
			return b.readLvalue(object.address, left), left
		}
		right := b.PeekValue(text)
		// A declaration in the current translation unit takes precedence
		// over another unit's function. Respect local variable shadows.
		if local := b.fileFunctions[text]; local != nil {
			if fn, ok := ssa.ToFunction(right); right == nil || ok && fn.GetName() == text {
				return local, left
			}
		}
		if right != nil {
			return right, left
		}
		if right, ok := b.getSpecialValue(text); ok {
			return right, left
		}
		// Class names evaluate to their blueprint container in message
		// receivers and static member access (`[Foo new]`).
		if bp := b.cppLookupBlueprint(text); bp != nil {
			if container := bp.Container(); container != nil {
				return container, left
			}
		}
		switch text {
		case "YES", "true":
			return b.EmitConstInst(true), left
		case "NO", "false":
			return b.EmitConstInst(false), left
		case "nil", "Nil":
			return b.EmitConstInst(nil), left
		}
		// Bare ivar/property access inside an instance method resolves
		// against `self` or C++ `this`.
		if bp := b.MarkedThisClassBlueprint; bp != nil {
			receiver := b.PeekValue("self")
			if receiver == nil {
				receiver = b.PeekValue("this")
			}
			if receiver != nil {
				container := bp.Container()
				if container == nil || receiver.GetId() != container.GetId() {
					if member := bp.GetNormalMember(text); member != nil {
						if v, mv := b.memberAccess(receiver, b.emitMemberKey(text), false, isLeft); v != nil {
							if mv != nil {
								left = mv
							}
							return v, left
						}
					}
					if staticMember := bp.GetStaticMember(text); staticMember != nil {
						return staticMember, left
					}
				}
			}
		}
		if fun, ok := b.GetFunc(text, ""); ok {
			right = fun
		} else if fun := b.cppLookupFunction(text); fun != nil {
			right = fun
		} else {
			b.NewError(ssa.Warn, TAG, fmt.Sprintf("not find variable %s in current scope", text))
			right = b.ReadValue(text)
		}

		return right, left
	}
	if raw := ast.CppRawStringLiteral(); raw != nil {
		return b.EmitConstInst(raw.GetText()), nil
	}
	if scoped := ast.CppScopedIdentifier(); scoped != nil {
		if c, ok := scoped.(*objcparser.CppScopedIdentifierContext); ok && c != nil {
			text := ""
			if id := c.Identifier(); id != nil {
				text = id.GetText()
			}
			left := b.CreateVariable(text)
			if v := b.PeekValue(text); v != nil {
				return v, left
			}
			return b.EmitUndefined("::" + text), left
		}
	}
	// 2. Constant
	if c := ast.Constant(); c != nil {
		text := c.GetText()

		if len(text) > 0 {
			if text[0] == '\'' || (len(text) > 1 && text[0] == 'L' && text[1] == '\'') {
				val := parseCChar(text)
				return b.EmitConstInst(val), nil
			}
			if isCIntLiteral(text) {
				val, _ := parseCInt(text)
				return b.EmitConstInst(val), nil
			}
			if isCFloatLiteral(text) && strings.ContainsAny(text, "iIjJ") {
				// The scalar numeric IR does not represent an imaginary component.
				// Retain the literal rather than folding a failed float parse to zero.
				b.GetProgram().RecordCompileDiagnostic("unsupported", b.GetEditor().GetUrl(), "imaginary floating-point constant")
				return b.EmitUndefined(text), nil
			}
			if isCFloatLiteral(text) {
				val, _ := parseCFloat(text)
				return b.EmitConstInst(val), nil
			}
		}
	}
	// 3. stringLiteralExpression
	if sle := ast.StringLiteralExpression(); sle != nil {
		stringLitExpr := sle.(*objcparser.StringLiteralExpressionContext)
		var sb strings.Builder
		narrow := true
		for _, litNode := range stringLitExpr.AllStringLiteral() {
			lit := litNode.GetText()
			if value, ok := cliteral.ParseNarrowString(lit); ok {
				sb.WriteString(value)
			} else {
				narrow = false
				if len(lit) >= 2 && lit[0] == '"' && lit[len(lit)-1] == '"' {
					lit = lit[1 : len(lit)-1]
				}
				sb.WriteString(lit)
			}
		}
		text := sb.String()
		value := b.EmitConstInst(strings.ReplaceAll(text, "%", "%%"))
		if narrow {
			b.literals.Record(value, text)
		}
		return value, nil
	}
	// 4. '(' expression ')'
	if ast.LeftParen() != nil && ast.Expression() != nil && ast.RightParen() != nil {
		return b.buildExpression(ast.Expression().(*objcparser.ExpressionContext), isLeft)
	}
	// 5. genericSelection
	if g := ast.GenericSelection(); g != nil {

	}
	// 6. __extension__? '(' compoundStatement ')'
	if ast.Extension() != nil && ast.LeftParen() != nil && ast.CompoundStatement() != nil && ast.RightParen() != nil {
		b.buildCompoundStatement(ast.CompoundStatement().(*objcparser.CompoundStatementContext))

	}
	// 7. __builtin_va_arg '(' unaryExpression ',' typeName ')'
	if ast.BuiltinVaArg() != nil {

	}
	// 8. __builtin_offsetof '(' typeName ',' unaryExpression ')'
	if ast.BuiltinOffsetof() != nil {

	}
	// Runtime platform availability is unknown during static analysis.
	// Preserve a call and its version requirements on both CFG edges.
	if availability := ast.AvailabilityExpression(); availability != nil {
		var args ssa.Values
		for _, version := range availability.AllPlatformVersion() {
			args = append(args, b.EmitConstInst(version.GetText()))
		}
		callee := b.ReadValue(availability.Identifier().GetText())
		call := b.EmitCall(b.NewCall(callee, args))
		if call != nil {
			call.SetType(ssa.CreateBooleanType())
		}
		return call, nil
	}
	// 9. macroCallExpression
	if mce := ast.MacroCallExpression(); mce != nil {
		right := b.buildMacroCallExpression(mce.(*objcparser.MacroCallExpressionContext))
		return right, nil
	}

	return b.EmitConstInst(0), b.CreateVariable("")
}

func (b *astbuilder) buildArgumentExpressionList(ast *objcparser.ArgumentExpressionListContext) ssa.Values {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()
	var ret ssa.Values
	// 新语法使用 macroArgument 而不是 expression
	for _, a := range ast.AllMacroArgument() {
		right := b.buildMacroArgument(a.(*objcparser.MacroArgumentContext))
		if right != nil {
			ret = append(ret, b.copyStruct(right))
		}
	}
	return ret
}

// buildMacroArgument 处理宏参数（可以是表达式、类型名、数字序列或操作符）
func (b *astbuilder) buildMacroArgument(ast *objcparser.MacroArgumentContext) ssa.Value {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	// 1. expression
	if e := ast.Expression(); e != nil {
		right, _ := b.buildExpression(e.(*objcparser.ExpressionContext), false)
		return right
	}

	// 2. typeName
	if t := ast.TypeName(); t != nil {
		ssatype := b.buildTypeName(t.(*objcparser.TypeNameContext))
		return ssa.NewTypeValue(ssatype)
	}

	// 3. DigitSequence Identifier?
	if d := ast.DigitSequence(); d != nil {
		text := d.GetText()
		if id := ast.Identifier(); id != nil {
			// 处理像 3d_array 这样的标识符
			text = text + id.GetText()
		}
		if val, err := strconv.ParseInt(text, 10, 64); err == nil {
			return b.EmitConstInst(val)
		}
		return b.EmitConstInst(text)
	}

	// 4. 单个操作符
	// 操作符作为宏参数时，通常作为字符串常量处理
	if ast.Less() != nil {
		return b.EmitConstInst("<")
	}
	if ast.Greater() != nil {
		return b.EmitConstInst(">")
	}
	if ast.LessEqual() != nil {
		return b.EmitConstInst("<=")
	}
	if ast.GreaterEqual() != nil {
		return b.EmitConstInst(">=")
	}
	if ast.Equal() != nil {
		return b.EmitConstInst("==")
	}
	if ast.NotEqual() != nil {
		return b.EmitConstInst("!=")
	}
	if ast.Plus() != nil {
		return b.EmitConstInst("+")
	}
	if ast.Minus() != nil {
		return b.EmitConstInst("-")
	}
	if ast.Star() != nil {
		return b.EmitConstInst("*")
	}
	if ast.Div() != nil {
		return b.EmitConstInst("/")
	}
	if ast.Mod() != nil {
		return b.EmitConstInst("%")
	}
	if ast.LeftShift() != nil {
		return b.EmitConstInst("<<")
	}
	if ast.RightShift() != nil {
		return b.EmitConstInst(">>")
	}
	if ast.And() != nil {
		return b.EmitConstInst("&")
	}
	if ast.Or() != nil {
		return b.EmitConstInst("|")
	}
	if ast.Caret() != nil {
		return b.EmitConstInst("^")
	}
	if ast.AndAnd() != nil {
		return b.EmitConstInst("&&")
	}
	if ast.OrOr() != nil {
		return b.EmitConstInst("||")
	}
	if ast.Tilde() != nil {
		return b.EmitConstInst("~")
	}
	if ast.Not() != nil {
		return b.EmitConstInst("!")
	}
	if ast.PlusPlus() != nil {
		return b.EmitConstInst("++")
	}
	if ast.MinusMinus() != nil {
		return b.EmitConstInst("--")
	}

	return b.EmitConstInst(0)
}

// Literal decoding is shared with the C++ frontend; see
// common/yak/cfamily/cliteral. These wrappers keep the C call sites unchanged.
func parseCChar(text string) int32 {
	return cliteral.ParseChar(text)
}

func isCIntLiteral(text string) bool {
	return cliteral.IsInt(text)
}

func parseCInt(text string) (int64, error) {
	return cliteral.ParseInt(text)
}

func isCFloatLiteral(text string) bool {
	return cliteral.IsFloat(text)
}

func parseCFloat(text string) (float64, error) {
	return cliteral.ParseFloat(text)
}

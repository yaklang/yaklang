package java2ssa

import (
	"strings"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	javaparser "github.com/yaklang/yaklang/common/yak/java/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/yak2ssa"
)

type JavaSwitchLabel string

const (
	CASE    JavaSwitchLabel = "case"
	DEFAULT                 = "default"
)

func (y *singleFileBuilder) VisitBlock(raw javaparser.IBlockContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.BlockContext)
	if i == nil {
		return nil
	}
	if ret := i.BlockStatementList(); ret != nil {
		y.BuildSyntaxBlock(func() {
			y.VisitBlockStatementList(ret)
		})
	}

	return nil
}

func (y *singleFileBuilder) VisitBlockStatement(raw javaparser.IBlockStatementContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.BlockStatementContext)
	if i == nil {
		return nil
	}

	if ret := i.LocalVariableDeclaration(); ret != nil {
		y.VisitLocalVariableDeclaration(ret)
	} else if ret := i.LocalTypeDeclaration(); ret != nil {
		y.VisitLocalTypeDeclaration(ret)
	} else if ret := i.Statement(); ret != nil {
		y.VisitStatement(ret)
	}

	return nil
}

func (y *singleFileBuilder) VisitExpression(raw javaparser.IExpressionContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	var opcode ssa.BinaryOpcode
	var unaryOpcode ssa.UnaryOpcode
	var handlerJumpExpression = func(cond func(string) ssa.Value, trueExpr, falseExpr func() ssa.Value, name string) ssa.Value {
		// 为了聚合产生Phi指令
		id := name
		variable := y.CreateVariable(id)
		y.AssignVariable(variable, y.EmitValueOnlyDeclare(id))
		// 只需要使用b.WriteValue设置value到此ID，并最后调用b.ReadValue可聚合产生Phi指令，完成语句预期行为
		ifb := y.CreateIfBuilder()
		ifb.AppendItem(
			func() ssa.Value {
				return cond(id)
			},
			func() {
				v := trueExpr()
				variable := y.CreateVariable(id)
				y.AssignVariable(variable, v)
			},
		)
		ifb.SetElse(func() {
			v := falseExpr()
			variable := y.CreateVariable(id)
			y.AssignVariable(variable, v)
		})
		ifb.Build()
		// generator phi instruction
		v := y.ReadValue(id)
		v.SetName(raw.GetText())
		return v
	}

	// fmt.Printf("exp = %s\n", raw.GetText())

	switch ret := raw.(type) {
	case *javaparser.PrimaryExpressionContext:
		// 处理主要表达式
		if ret.Primary() != nil {
			return y.VisitPrimary(ret.Primary())
		}
	case *javaparser.SliceCallExpressionContext:
		// 处理切片调用表达式
		expr := y.VisitExpression(ret.Expression(0))
		key := y.VisitExpression(ret.Expression(1))
		if utils.IsNil(expr) {
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), "slice call expression left side is empty")
			return y.EmitUndefined(raw.GetText())
		}
		if utils.IsNil(key) {
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.AssignRightSideEmpty())
			return y.EmitUndefined(raw.GetText())
		}
		return y.ReadMemberCallValue(expr, key)
	case *javaparser.MemberCallExpressionContext:
		// 处理成员调用表达式，如通过点操作符访问成员
		objName := ret.Expression().GetText()
		bp := y.GetBluePrint(objName)
		var obj ssa.Value
		if root, _, qualified := strings.Cut(objName, "."); qualified && y.PeekValue(root) == nil {
			if class := y.resolveQualifiedBlueprint(strings.Split(objName, ".")); class != nil {
				obj = class.Container()
			}
		}
		if utils.IsNil(obj) {
			obj = y.VisitExpression(ret.Expression())
		}
		if utils.IsNil(obj) {
			return y.EmitUndefined(raw.GetText())
		}
		var key, res ssa.Value

		if id := ret.Identifier(); id != nil {
			if id.GetText() == "length" {
				if array, ok := ssa.ToMake(obj); ok && array.GetType().GetTypeKind() == ssa.SliceTypeKind {
					if length, ok := array.GetValueById(array.Len); ok {
						return length
					}
				}
			}
			key = y.EmitConstInst(id.GetText())
		} else if method := ret.MethodCall(); method != nil {
			res = y.VisitMethodCall(method, obj)
		} else if this := ret.THIS(); this != nil {
			res = y.EmitUndefined(objName)
			if bp != nil {
				res.SetType(bp)
			}
		} else if super := ret.SUPER(); super != nil {
			res = y.EmitUndefined(objName)
			if bp != nil {
				if sbp := bp.GetSuperBlueprint(); sbp != nil {
					res.SetType(sbp)
				}
			}
		} else if creator := ret.InnerCreator(); creator != nil {
			if ret.NonWildcardTypeArguments() != nil {
			}
			res = y.VisitInnerCreator(ret.InnerCreator(), obj)
		} else if explicit := ret.ExplicitGenericInvocation(); explicit != nil {
			res = y.VisitExplicitGenericInvocation(explicit, obj)
		}

		if utils.IsNil(res) {
			res = y.ReadMemberCallValue(obj, key)
			if utils.IsNil(res) {
				return y.EmitUndefined(raw.GetText())
			}
		}
		resTyp := res.GetType()
		if resTyp != nil && len(resTyp.GetFullTypeNames()) != 0 {
			return res
		}

		t := obj.GetType()
		if ftName := t.GetFullTypeNames(); len(ftName) != 0 {
			newTyp := y.MergeFullTypeNameForType(ftName, res.GetType())
			res.SetType(newTyp)
		}
		return res
	case *javaparser.FunctionCallExpressionContext:
		// 处理函数调用表达式
		if s := ret.MethodCall(); s != nil {
			return y.VisitMethodCall(s, nil)
		}
		return y.EmitUndefined(raw.GetText())
	case *javaparser.MethodReferenceExpressionContext:
		if ret.Expression() != nil && ret.Identifier() != nil {
			if fn := y.staticMethodReference(ret.Expression().GetText(), ret.Identifier().GetText()); fn != nil {
				return fn
			}
		}
		return y.EmitUndefined(raw.GetText())
	case *javaparser.ConstructorReferenceExpressionContext:
		// 处理构造器引用表达式
		// todo: 构造器引用表达式
		return y.EmitUndefined(raw.GetText())
	case *javaparser.Java17SwitchExpressionContext:
		// 处理 Java 17 的 switch 表达式
		value := y.VisitSwitchExpression(ret.SwitchExpression(), true)
		return value
	case *javaparser.PostfixExpression1Context:
		// 处理后缀表达式，如自增、自减操作
		var variable *ssa.Variable
		var value ssa.Value

		obj := y.VisitExpression(ret.Expression())
		if lsc := ret.LeftSliceCall(); lsc != nil {
			variable = y.VisitLeftSliceCall(lsc, obj)
		} else if lmc := ret.LeftMemberCall(); lmc != nil {
			variable = y.VisitLeftMemberCall(lmc, obj)
		}

		if variable == nil {
			//log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.AssignLeftSideEmpty())
			return y.EmitUndefined(raw.GetText())
		}
		if postfix := ret.GetPostfix().GetText(); postfix == "++" {
			value = y.EmitBinOp(ssa.OpAdd, y.ReadValueByVariable(variable), y.EmitConstInst(1))
		} else if postfix == "--" {
			value = y.EmitBinOp(ssa.OpSub, y.ReadValueByVariable(variable), y.EmitConstInst(1))
		}
		y.AssignVariable(variable, value)
		return value

	case *javaparser.PostfixExpression2Context:
		var variable *ssa.Variable
		var value ssa.Value
		if s := ret.Identifier(); s != nil {
			text := s.GetText()
			variable = y.CreateVariable(text)
		}
		if variable == nil {
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.AssignLeftSideEmpty())
			return y.EmitUndefined(raw.GetText())
		}

		if postfix := ret.GetPostfix().GetText(); postfix == "++" {
			value = y.EmitBinOp(ssa.OpAdd, y.ReadValueByVariable(variable), y.EmitConstInst(1))
		} else if postfix == "--" {
			value = y.EmitBinOp(ssa.OpSub, y.ReadValueByVariable(variable), y.EmitConstInst(1))
		}

		y.AssignVariable(variable, value)
		return value

	case *javaparser.PrefixUnaryExpressionContext:
		// 处理前缀表达式，如正负号、逻辑非等
		var value ssa.Value
		if ret.Expression() != nil {
			value = y.VisitExpression(ret.Expression())
		} else {
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.AssignRightSideEmpty())
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.AssignRightSideEmpty())
			// return nil
		}
		switch ret.GetPrefix().GetText() {
		case "+":
			unaryOpcode = ssa.OpPlus
		case "-":
			unaryOpcode = ssa.OpNeg
		case "~":
			unaryOpcode = ssa.OpBitwiseNot
		case "!":
			unaryOpcode = ssa.OpNot
		default:
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.UnaryOperatorNotSupport(ret.GetText()))
		}
		return y.EmitUnOp(unaryOpcode, value)
	case *javaparser.PrefixBinayExpression1Context:
		// 处理前缀表达式中的"--"和"++"
		var variable *ssa.Variable
		var value ssa.Value
		obj := y.VisitExpression(ret.Expression())
		if lsc := ret.LeftSliceCall(); lsc != nil {
			variable = y.VisitLeftSliceCall(lsc, obj)
		} else if lmc := ret.LeftMemberCall(); lmc != nil {
			variable = y.VisitLeftMemberCall(lmc, obj)
		}
		if variable == nil {
			//log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.AssignLeftSideEmpty())
			return y.EmitUndefined(raw.GetText())
		}

		value = y.ReadValueByVariable(variable)
		if prefix := ret.GetPrefix().GetText(); prefix == "++" {
			y.AssignVariable(variable, y.EmitBinOp(ssa.OpAdd, value, y.EmitConstInst(1)))
		} else if prefix == "--" {
			y.AssignVariable(variable, y.EmitBinOp(ssa.OpSub, value, y.EmitConstInst(1)))
		}
		return value

	case *javaparser.PrefixBinayExpression2Context:
		var variable *ssa.Variable
		var value ssa.Value
		if s := ret.Identifier(); s != nil {
			text := s.GetText()
			variable = y.CreateVariable(text)
		}
		if variable == nil {
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.AssignLeftSideEmpty())
			return y.EmitUndefined(raw.GetText())
		}

		value = y.ReadValueByVariable(variable)
		if prefix := ret.GetPrefix().GetText(); prefix == "++" {
			y.AssignVariable(variable, y.EmitBinOp(ssa.OpAdd, value, y.EmitConstInst(1)))
		} else if prefix == "--" {
			y.AssignVariable(variable, y.EmitBinOp(ssa.OpSub, value, y.EmitConstInst(1)))
		}
		return value
	case *javaparser.CastExpressionContext:
		// 处理类型转换表达式
		var castType ssa.Type
		if len(ret.AllBITAND()) == 0 {
			castType = y.VisitTypeType(ret.TypeType(0))
		} else {
			// TODO:处理类型交集语句
		}

		v := y.VisitExpression(ret.Expression())
		if utils.IsNil(v) {
			return y.EmitUndefined(raw.GetText())
		}
		if castType != nil {
			v.SetType(castType)
		}
		return v
	case *javaparser.NewCreatorExpressionContext:
		// 处理创建对象的表达式
		obj, call := y.VisitCreator(ret.Creator())
		if call != nil {
			return call
		}
		return obj
	case *javaparser.MultiplicativeExpressionContext:
		// 处理乘法、除法、模运算表达式
		op1 := y.VisitExpression(ret.Expression(0))
		op2 := y.VisitExpression(ret.Expression(1))
		switch ret.GetBop().GetText() {
		case "*":
			opcode = ssa.OpMul
		case "/":
			opcode = ssa.OpDiv
		case "%":
			opcode = ssa.OpMod
		default:
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.BinaryOperatorNotSupport(ret.GetText()))
			return y.EmitUndefined(raw.GetText())
		}
		return y.EmitBinOp(opcode, op1, op2)
	case *javaparser.AdditiveExpressionContext:
		// 处理加法和减法表达式
		op1 := y.VisitExpression(ret.Expression(0))
		op2 := y.VisitExpression(ret.Expression(1))
		switch ret.GetBop().GetText() {
		case "+":
			opcode = ssa.OpAdd
		case "-":
			opcode = ssa.OpSub
		default:
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.BinaryOperatorNotSupport(ret.GetText()))
			return y.EmitUndefined(raw.GetText())
		}
		value := y.EmitBinOp(opcode, op1, op2)
		if opcode == ssa.OpAdd && !utils.IsNil(value) {
			isStringValue := func(v ssa.Value) bool {
				if utils.IsNil(v) {
					return false
				}
				typ := v.GetType()
				return typ != nil && typ.GetTypeKind() == ssa.StringTypeKind
			}
			if isStringValue(op1) || isStringValue(op2) {
				stringType := ssa.CreateStringType()
				stringType.AddFullTypeName(stringType.String())
				value.SetType(stringType)
			}
		}
		return value
	case *javaparser.ShiftExpressionContext:
		// 处理位移表达式
		op1 := y.VisitExpression(ret.Expression(0))
		op2 := y.VisitExpression(ret.Expression(1))
		ltNum := len(ret.AllLT())
		rtNum := len(ret.AllGT())
		if ltNum != 0 && rtNum != 0 {
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.BinaryOperatorNotSupport(ret.GetText()))
			return y.EmitUndefined(raw.GetText())
		}
		if ltNum == 2 {
			opcode = ssa.OpShl
		} else if rtNum == 2 || rtNum == 3 {
			opcode = ssa.OpShr
		} else {
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.BinaryOperatorNotSupport(ret.GetText()))
			return y.EmitUndefined(raw.GetText())
		}
		return y.EmitBinOpWithConstantFold(opcode, op1, op2, func(left, right *ssa.ConstInst, op ssa.BinaryOpcode) *ssa.ConstInst {
			return foldJavaShift(left, right, op, rtNum == 3)
		})
	case *javaparser.RelationalExpressionContext:
		// 处理关系运算表达式，如大于、小于等
		op1 := y.VisitExpression(ret.Expression(0))
		op2 := y.VisitExpression(ret.Expression(1))
		switch ret.GetBop().GetText() {
		case "<":
			opcode = ssa.OpLt
		case ">":
			opcode = ssa.OpGt
		case "<=":
			opcode = ssa.OpLtEq
		case ">=":
			opcode = ssa.OpGtEq
		default:
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.BinaryOperatorNotSupport(ret.GetText()))
			return y.EmitUndefined(raw.GetText())
		}
		return y.EmitBinOp(opcode, op1, op2)

	case *javaparser.InstanceofExpressionContext:
		// 处理 instanceof 表达式
		value := y.VisitExpression(ret.Expression())
		var typ ssa.Type
		if ret.TypeType() != nil {
			typ = y.VisitTypeType(ret.TypeType())
		} else if ret.Pattern() != nil {
			typ = y.VisitPattern(ret.Pattern(), value)
		}
		t := value.GetType()
		// The declared type cannot prove the runtime class or nullness.
		return y.EmitConstInstPlaceholder(typ == nil || t == nil || ssa.TypeCompare(t, typ))
	case *javaparser.EqualityExpressionContext:
		// 处理等于和不等于表达式
		op1 := y.VisitExpression(ret.Expression(0))
		op2 := y.VisitExpression(ret.Expression(1))
		switch ret.GetBop().GetText() {
		case "==":
			opcode = ssa.OpEq
		case "!=":
			opcode = ssa.OpNotEq
		default:
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.BinaryOperatorNotSupport(ret.GetText()))
			return y.EmitUndefined(raw.GetText())
		}
		return y.EmitBinOp(opcode, op1, op2)
	case *javaparser.BitwiseAndExpressionContext:
		// 处理按位与表达式
		op1 := y.VisitExpression(ret.Expression(0))
		op2 := y.VisitExpression(ret.Expression(1))
		if bop := ret.GetBop().GetText(); bop == "&" {
			opcode = ssa.OpAnd
		} else {
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.BinaryOperatorNotSupport(ret.GetText()))
			return y.EmitUndefined(raw.GetText())
		}
		return y.EmitBinOp(opcode, op1, op2)
	case *javaparser.BitwiseXORExpressionContext:
		// 处理按位异或表达式
		op1 := y.VisitExpression(ret.Expression(0))
		op2 := y.VisitExpression(ret.Expression(1))
		if bop := ret.GetBop().GetText(); bop == "^" {
			opcode = ssa.OpXor
		} else {
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.BinaryOperatorNotSupport(ret.GetText()))
			return y.EmitUndefined(raw.GetText())
		}
		return y.EmitBinOp(opcode, op1, op2)
	case *javaparser.BitwiseORExpressionContext:
		// 处理按位或表达式
		op1 := y.VisitExpression(ret.Expression(0))
		op2 := y.VisitExpression(ret.Expression(1))
		if bop := ret.GetBop().GetText(); bop == "|" {
			opcode = ssa.OpOr
		} else {
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.BinaryOperatorNotSupport(ret.GetText()))
			return y.EmitUndefined(raw.GetText())
		}
		return y.EmitBinOp(opcode, op1, op2)
	case *javaparser.LogicANDExpressionContext:
		return y.BuildShortCircuit(func() ssa.Value { return y.VisitExpression(ret.Expression(0)) },
			func() ssa.Value { return y.VisitExpression(ret.Expression(1)) }, true)
	case *javaparser.LogicORExpressionContext:
		return y.BuildShortCircuit(func() ssa.Value { return y.VisitExpression(ret.Expression(0)) },
			func() ssa.Value { return y.VisitExpression(ret.Expression(1)) }, false)
	case *javaparser.TernaryExpressionContext:
		condition := y.VisitExpression(ret.Expression(0))
		if constant, known := ssa.ConstantBoolean(condition); known {
			if constant {
				return y.VisitExpression(ret.Expression(1))
			}
			return y.VisitExpression(ret.Expression(2))
		}
		return handlerJumpExpression(
			func(string) ssa.Value { return condition },
			func() ssa.Value { return y.VisitExpression(ret.Expression(1)) },
			func() ssa.Value { return y.VisitExpression(ret.Expression(2)) },
			ssa.TernaryExpressionVariable,
		)
	case *javaparser.AssignmentExpression1Context:
		// 处理赋值表达式，包括所有赋值运算符
		var variable *ssa.Variable
		var value ssa.Value
		obj := y.VisitExpression(ret.Expression(0))
		if lsc := ret.LeftSliceCall(); lsc != nil {
			variable = y.VisitLeftSliceCall(lsc, obj)
		} else if lmc := ret.LeftMemberCall(); lmc != nil {
			variable = y.VisitLeftMemberCall(lmc, obj)
		}
		if variable == nil {
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.AssignLeftSideEmpty())
			return y.EmitUndefined(raw.GetText())
		}
		v := y.VisitExpression(ret.Expression(1))
		switch ret.GetBop().GetText() {
		case "+=":
			opcode = ssa.OpAdd
		case "-=":
			opcode = ssa.OpSub
		case "*=":
			opcode = ssa.OpMul
		case "/=":
			opcode = ssa.OpDiv
		case "%=":
			opcode = ssa.OpMod
		case "<<=":
			opcode = ssa.OpShl
		case ">>=":
			opcode = ssa.OpShr
		case ">>>=":
			opcode = ssa.OpShr
		case "&=":
			opcode = ssa.OpAnd
		case "|=":
			opcode = ssa.OpOr
		case "^=":
			opcode = ssa.OpXor
		default:
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.BinaryOperatorNotSupport(ret.GetText()))
			return y.EmitUndefined(raw.GetText())
		}
		value = y.EmitBinOp(opcode, y.ReadValueByVariable(variable), v)
		y.AssignVariable(variable, value)
		return value

	case *javaparser.AssignmentExpression2Context:
		// 处理赋值表达式，包括所有赋值运算符
		var variable *ssa.Variable
		var value ssa.Value
		variable = y.CreateVariable(ret.Identifier().GetText())
		if variable == nil {
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.AssignLeftSideEmpty())
			return y.EmitUndefined(raw.GetText())
		}
		v := y.VisitExpression(ret.Expression())
		switch ret.GetBop().GetText() {
		case "+=":
			opcode = ssa.OpAdd
		case "-=":
			opcode = ssa.OpSub
		case "*=":
			opcode = ssa.OpMul
		case "/=":
			opcode = ssa.OpDiv
		case "%=":
			opcode = ssa.OpMod
		case "<<=":
			opcode = ssa.OpShl
		case ">>=":
			opcode = ssa.OpShr
		case ">>>=":
			opcode = ssa.OpShr
		case "&=":
			opcode = ssa.OpAnd
		case "|=":
			opcode = ssa.OpOr
		case "^=":
			opcode = ssa.OpXor
		default:
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.BinaryOperatorNotSupport(ret.GetText()))
			return y.EmitUndefined(raw.GetText())
		}
		value = y.EmitBinOp(opcode, y.ReadValueByVariable(variable), v)
		y.AssignVariable(variable, value)
		return value

	case *javaparser.AssignmentEqExpression1Context:
		// 处理赋值表达式的等于号
		var variable *ssa.Variable
		var value ssa.Value
		obj := y.VisitExpression(ret.Expression(0))
		if lsc := ret.LeftSliceCall(); lsc != nil {
			variable = y.VisitLeftSliceCall(lsc, obj)
		} else if lmc := ret.LeftMemberCall(); lmc != nil {
			variable = y.VisitLeftMemberCall(lmc, obj)
		}
		if variable == nil {
			return y.EmitUndefined(raw.GetText())
		}

		if id := ret.Identifier(); id != nil {
			value = y.ReadValue(id.GetText())
		} else if expr := ret.Expression(1); expr != nil {
			value = y.VisitExpression(expr)
		}
		y.AssignVariable(variable, value)
		return value
	case *javaparser.AssignmentEqExpression2Context:
		// 处理赋值表达式的等于号
		var variable *ssa.Variable
		var value ssa.Value
		s := ret.Identifier(0)
		if s != nil {
			variable, _ = y.VisitIdentifier(s, true)
		}
		if id := ret.Identifier(1); id != nil {
			_, value = y.VisitIdentifier(id)
		} else if expr := ret.Expression(); expr != nil {
			value = y.VisitExpression(expr)
		}
		y.AssignVariable(variable, value)
		return value
	case *javaparser.Java8LambdaExpressionContext:
		// 处理 Java 8 的 lambda 表达式
		return y.VisitLambdaExpression(ret.LambdaExpression())
	default:
		// 默认情况，可能是不支持的表达式类型
		log.Errorf("unsupported expression type: %T", ret)
	}
	return y.EmitConstInstNil()
}

func (y *singleFileBuilder) VisitMethodCall(raw javaparser.IMethodCallContext, object ssa.Value) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.MethodCallContext)
	if i == nil {
		return nil
	}

	if utils.IsNil(object) {
		var v ssa.Value
		callName := ""
		if ret := i.Identifier(); ret != nil {
			callName = ret.GetText()
			_, v = y.VisitIdentifier(ret)
		} else if ret := i.THIS(); ret != nil {
			recover := y.SetRangeFromTerminalNode(ret)
			v = y.ReadValue(ret.GetText())
			recover()
		} else if ret = i.SUPER(); ret != nil {
			recover := y.SetRangeFromTerminalNode(ret)
			v = y.ReadValue(ret.GetText())
			recover()
		}

		var args []ssa.Value
		if argument := i.Arguments(); argument != nil {
			args = y.VisitArguments(i.Arguments())
			if class := y.MarkedThisClassBlueprint; class != nil && callName != "" {
				thisArg := y.PeekValue("this")
				if resolved := y.resolveJavaMethodOverload(class, callName, args, thisArg == nil); resolved != nil {
					v = resolved
					if typ, ok := ssa.ToFunctionType(resolved.GetType()); thisArg != nil && ok && typ.IsMethod {
						key := y.EmitConstInstPlaceholder(callName)
						v = y.readJavaMethod(thisArg, key, resolved)
						c := y.EmitCall(y.NewCall(v, args))
						y.HookMemberCallMethod(thisArg, key, args...)
						if c != nil {
							return c
						}
						return y.EmitUndefined(raw.GetText())
					}
				} else if thisArg != nil && class.GetStaticMethod(callName) == nil && class.GetNormalMethod(callName) != nil {
					memberKey := y.EmitConstInstPlaceholder(callName)
					methodCall := y.ReadMemberCallMethod(thisArg, memberKey)
					c := y.EmitCall(y.NewCall(methodCall, args))
					y.HookMemberCallMethod(thisArg, memberKey, args...)
					if c != nil {
						return c
					}
					return y.EmitUndefined(raw.GetText())
				}
			}
			c := y.NewCall(v, args)
			return y.EmitCall(c)
		}
	} else {
		var memberKey ssa.Value
		var recover func()
		var methodName string
		if ret := i.Identifier(); ret != nil {
			recover = y.SetRange(ret)
			text := ret.GetText()
			_ = text
			// log.Infof("visitMethodCall: %s: range: %s", text, y.CurrentRange.String())
			methodName = ret.GetText()
			memberKey = y.EmitConstInstPlaceholder(methodName)
		} else if ret := i.THIS(); ret != nil {
			// get clazz
			recover = y.SetRangeFromTerminalNode(ret)
			methodName = ret.GetText()
			memberKey = y.EmitConstInstPlaceholder(methodName)
		} else if ret = i.SUPER(); ret != nil {
			// get parent class
			recover = y.SetRangeFromTerminalNode(ret)
			methodName = ret.GetText()
			memberKey = y.EmitConstInstPlaceholder(methodName)
		}

		var args []ssa.Value
		if argument := i.Arguments(); argument != nil {
			args = y.VisitArguments(i.Arguments())
		}
		if fn, ok := ssa.ToFunction(object); ok && methodName != "" && y.lambdaMethods[fn] == methodName {
			if recover != nil {
				recover()
			}
			return y.EmitCall(y.NewCall(fn, args))
		}
		// A functional interface's invocation passes only its explicit
		// arguments to the callback. The receiver is the callback itself.
		if _, ok := ssa.ToParameter(object); ok && methodName != "" && y.valueLambdaMethod(object.GetType()) == methodName {
			if recover != nil {
				recover()
			}
			return y.EmitCall(y.NewCall(object, args))
		}

		var (
			methodCall     ssa.Value
			resolvedMethod *ssa.Function
		)
		exactReceiver := false
		var factory javaFactoryPath
		if methodName != "" {
			var allocation ssa.Value
			allocation, factory = javaAllocation(object)
			resolvedMethod = y.allocatedMethod(object, allocation, methodName, args)
			exactReceiver = resolvedMethod != nil
			if resolvedMethod == nil {
				if class := y.extractJavaBlueprintFromValue(object); class != nil {
					resolvedMethod = y.resolveJavaMethodOverload(class, methodName, args, class.Container() == object)
				}
			}
		}
		if !utils.IsNil(memberKey) {
			methodCall = y.readJavaMethod(object, memberKey, resolvedMethod)
		}
		if recover != nil {
			recover()
		}

		if argument := i.Arguments(); argument != nil {
			if methodName == "charAt" && len(args) == 1 {
				if char, ok := constantCharAt(object, args[0]); ok {
					return y.EmitConstInst(char)
				}
			}
			if utils.IsNil(methodCall) {
				methodCall = y.EmitUndefined(methodName)
			}
			var c *ssa.Call
			if collection := y.localCollection(object); collection != nil {
				if result, handled := y.applyCollectionCall(collection, methodName, args, argument); handled {
					modeled := y.NewCall(methodCall, args)
					if collection.entries != nil && object.GetOpcode() == ssa.SSAOpcodeParameter {
						modeled.Binding[ssa.MapReceiverBinding] = object.GetId()
					}
					c = y.FunctionBuilder.EmitCall(modeled)
					if result != nil {
						return result
					}
				}
			}
			if c == nil {
				site := y.NewCall(methodCall, args)
				if exactReceiver {
					bindJavaFactory(site, resolvedMethod, factory)
				}
				c = y.EmitCall(site)
			}
			if c != nil && exactReceiver {
				c.IsNonVirtual = true
			}
			if c != nil && methodCall != nil {
				switch methodName {
				case "decode":
					if len(args) == 2 && ssa.UnresolvedPath(object, "java", "net", "URLDecoder") {
						y.recordNonNull(c)
					}
				case "requireNonNull":
					if ssa.UnresolvedPath(object, "java", "util", "Objects") {
						y.recordNonNull(c)
					}
				}
				if value, ok := javaStringCall(methodName, object, args); ok {
					folded := y.EmitConstInst(value)
					// String contents do not establish reference identity.
					folded.Origin = c.GetId()
					return folded
				}
				if methodTyp := methodCall.GetType(); methodTyp != nil {
					cTyp := y.MergeFullTypeNameForType(methodTyp.GetFullTypeNames(), c.GetType())
					c.SetType(cTyp)
				}
				if resolvedMethod == nil {
					if typ := y.javaPrimitiveParserType(object, methodName); typ != nil {
						c.SetType(typ)
					}
				}
			}
			y.HookMemberCallMethod(object, memberKey, args...)
			if c != nil {
				return c
			}
			return y.EmitUndefined(raw.GetText())
		}
	}

	return y.EmitUndefined(raw.GetText())

}

func (y *singleFileBuilder) VisitPrimary(raw javaparser.IPrimaryContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.PrimaryContext)
	if i == nil {
		return nil
	}

	if ret := i.Expression(); ret != nil {
		return y.VisitExpression(ret)
	}

	if ret := i.THIS(); ret != nil {
		text := ret.GetText()
		if value := y.PeekValue(text); value != nil {
			return value
		}
		return y.EmitConstInstPlaceholder(text)
	}

	if ret := i.SUPER(); ret != nil {
		text := ret.GetText()
		parent := y.PeekValue(text)
		if parent == nil {
			parent = y.EmitConstInstPlaceholder(text)
		}
		if y.MarkedThisClassBlueprint != nil {
			if cls := y.MarkedThisClassBlueprint.GetSuperBlueprint(); cls != nil {
				parent.SetType(cls)
			} else {
				// An implicit/unresolved superclass is not a nil Blueprint type.
				// Keep the conservative type until a superclass is available.
				parent.SetType(ssa.CreateAnyType())
			}
		}
		return parent
	}

	if ret := i.Literal(); ret != nil {
		return y.VisitLiteral(ret)
	}

	if ret := i.Identifier(); ret != nil {
		_, v := y.VisitIdentifier(ret)
		return v
	}

	if ret := i.TypeTypeOrVoid(); ret != nil {
		typ := y.VisitTypeTypeOrVoid(ret)
		// TODO:  if not found class, not return any, create undefine class
		return y.EmitTypeValue(typ)
	}
	return y.EmitUndefined(raw.GetText())
}

func (y *singleFileBuilder) VisitBlockOrState(raw javaparser.IBlockOrStateContext) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.BlockOrStateContext)
	if i == nil {
		return
	}
	if ret := i.Block(); ret != nil {
		y.VisitBlock(ret)
	} else if ret := i.Statement(); ret != nil {
		y.VisitStatement(ret)
	}
}

func (y *singleFileBuilder) VisitStatement(raw javaparser.IStatementContext) {
	if y.IsBlockFinish() {
		return
	}
	if y == nil || raw == nil || y.IsStop() {
		return
	}

	recoverRange := y.SetRange(raw)
	defer recoverRange()
	y.AppendBlockRange()

	pendingLabel := y.pendingLoopLabel
	y.pendingLoopLabel = ""

	switch ret := raw.(type) {
	case *javaparser.BlockLabelStatementContext:
		y.VisitBlock(ret.Block())
	case *javaparser.AssertStatementContext:
		// 处理断言语句
		getExpr := func(i int) ssa.Value {
			if expr := ret.Expression(i); expr != nil {
				return y.VisitExpression(expr)
			}
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.UnexpectedAssertStmt())
			return y.EmitUndefined(raw.GetText())
		}
		exprs := ret.AllExpression()
		lenExprs := len(exprs)

		var cond, msgV ssa.Value

		cond = getExpr(0)
		if lenExprs > 1 {
			msgV = getExpr(1)
		}
		y.EmitAssert(cond, msgV, exprs[0].GetText())
	case *javaparser.IfStatementContext:
		// 处理 if 语句
		y.VisitIfStmt(ret.Ifstmt())
	case *javaparser.ForStatementContext:
		//处理 for 语句
		if ret.ForControl() != nil {
			loop := y.visitForControlWithLabel(ret.ForControl(), pendingLabel)
			//设置循环体
			loop.SetBody(func() {
				if state := ret.BlockOrState(); state != nil {
					y.VisitBlockOrState(state)
				}
			})
			loop.Finish()
		}
	case *javaparser.WhileStatementContext:
		// 处理 while 语句
		loop := y.createLoopBuilder(pendingLabel)
		parExpr := ret.ParExpression().(*javaparser.ParExpressionContext)

		if parExpr != nil {
			expr := parExpr.Expression()
			loop.SetCondition(func() ssa.Value {
				condition := y.VisitExpression(expr)
				if utils.IsNil(condition) {
					condition = y.EmitConstInst(true)
				}
				return condition
			})
		}
		loop.SetBody(func() {
			if state := ret.BlockOrState(); state != nil {
				y.VisitBlockOrState(state)
			}
		})
		loop.Finish()
	case *javaparser.DoWhileStatementContext:
		// 处理 do while 语句（后测循环：首次必进入循环体，自然落尾与 continue 均在 latch 处求值真实条件）
		loop := y.createLoopBuilder(pendingLabel)
		loop.SetPostTest(true)
		loop.SetCondition(func() ssa.Value {
			parExprs, _ := ret.ParExpressionList().(*javaparser.ParExpressionListContext)
			if parExprs == nil {
				return y.EmitConstInst(true)
			}
			exprs := parExprs.ExpressionList()
			if exprs == nil {
				return y.EmitConstInst(true)
			}
			vals := y.VisitExpressionList(exprs)
			if len(vals) == 0 || utils.IsNil(vals[len(vals)-1]) {
				return y.EmitConstInst(true)
			}
			return vals[len(vals)-1]
		})

		loop.SetBody(func() {
			// Java allows a single statement as the do-while body: `do x++;
			// while (cond);`. Accepting only a block rejected valid sources that
			// ship inside jars (coremail's weixin.war ZipInputStream.java).
			if stmt := ret.Statement(); stmt != nil {
				y.VisitStatement(stmt)
			}
		})

		loop.Finish()
	case *javaparser.TryStatementContext:
		// 处理 try 语句
		if ret.TRY() == nil {
			return
		}
		tryBuilder := y.BuildTry()
		tryBuilder.BuildTryBlock(func() {
			recover := y.SetRange(ret.Block())
			defer recover()
			y.CurrentBlock.SetRange(y.CurrentRange)

			if block := ret.Block(); block != nil {
				y.VisitBlock(block)
			}
		})
		for _, catch := range ret.AllCatchClause() {
			catchClause := catch.(*javaparser.CatchClauseContext)
			tryBuilder.BuildErrorCatch(func() string {
				return catchClause.Identifier().GetText()
			}, func() {
				recover := y.SetRange(catchClause)
				defer recover()
				y.CurrentBlock.SetRange(y.CurrentRange)

				if block := catchClause.Block(); block != nil {
					y.VisitBlock(block)
				}
			}, func(v ssa.Value) {
				typ := y.VisitCatchType(catchClause.CatchType())
				v.SetType(typ)

				recover := y.SetRange(catchClause.Identifier())
				defer recover()
				v.SetRange(y.CurrentRange)
			})
		}
		if finallyBlock := ret.FinallyBlock(); finallyBlock != nil {
			tryBuilder.BuildFinally(func() {
				recover := y.SetRange(finallyBlock)
				defer recover()
				y.CurrentBlock.SetRange(y.CurrentRange)

				final := finallyBlock.(*javaparser.FinallyBlockContext)
				y.VisitBlock(final.Block())
			})
		}
		tryBuilder.Finish()
	case *javaparser.TryWithResourcesStatementContext:
		// 处理 try with resources 语句
		if ret.TRY() == nil {
			return
		}
		tryBuilder := y.BuildTry()
		var shouldClosedValue []ssa.Value
		tryBuilder.BuildTryBlock(func() {
			if r := ret.ResourceSpecification(); r != nil {
				shouldClosedValue = y.VisitResourceSpecification(r)
			}
			if b := ret.Block(); ret != nil {
				y.VisitBlock(b)
			}
		})
		for _, catch := range ret.AllCatchClause() {
			catchClause := catch.(*javaparser.CatchClauseContext)
			tryBuilder.BuildErrorCatch(func() string {
				return catchClause.Identifier().GetText()
			}, func() {
				if block := catchClause.Block(); block != nil {
					y.VisitBlock(block)
				}
			})
		}
		if finallyBlock := ret.FinallyBlock(); finallyBlock != nil {
			tryBuilder.BuildFinally(func() {
				y.VisitBlock(finallyBlock.(*javaparser.FinallyBlockContext).Block())
				key := y.EmitConstInstPlaceholder("close")
				for _, value := range shouldClosedValue {
					y.ReadMemberCallValue(value, key)
				}
			})
		} else {
			tryBuilder.BuildFinally(func() {
				key := y.EmitConstInstPlaceholder("close")
				for _, value := range shouldClosedValue {
					y.ReadMemberCallMethod(value, key)
				}
			})
		}
		tryBuilder.Finish()
	case *javaparser.PureSwitchStatementContext:
		y.VisitSwitchStatement(ret.SwitchStatement())
	case *javaparser.SynchronizedStatementContext:
		//TODO 处理 synchronized 语句
		y.VisitBlock(ret.Block())
	case *javaparser.ReturnStatementContext:
		// 处理 return 语句
		if ret.Expression() != nil {
			value := y.VisitExpression(ret.Expression())
			if utils.IsNil(value) {
				return
			}
			if funcTyp := y.GetCurrentReturnType(); funcTyp != nil {
				value.SetType(funcTyp)
			}
			y.HookReturn(value)
			y.EmitReturn([]ssa.Value{value})
		} else {
			y.EmitReturn(nil)
		}
	case *javaparser.ThrowStatementContext:
		value := y.VisitExpression(ret.Expression())
		y.EmitPanic(value)
		// 处理 throw 语句
	case *javaparser.BreakStatementContext:
		// 处理 break 语句
		if id := ret.Identifier(); id != nil {
			if !y.BreakWithLabelName(id.GetText()) && !y.Break() {
				log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.UnexpectedBreakStmt())
			}
		} else if !y.Break() {
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.UnexpectedBreakStmt())
		}
	case *javaparser.ContinueStatementContext:
		// 处理 continue 语句
		if id := ret.Identifier(); id != nil {
			if !y.ContinueWithLabelName(id.GetText()) && !y.Continue() {
				log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.UnexpectedContinueStmt())
			}
		} else if !y.Continue() {
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.UnexpectedContinueStmt())
		}
	case *javaparser.YieldStatementContext:
		v := y.VisitExpression(ret.Expression())
		if y.yieldResult != nil {
			y.yieldResult(v)
		}
	case *javaparser.ExpressionStatementContext:
		// 处理表达式语句
		y.VisitExpression(ret.Expression())
	case *javaparser.SwitchArrowExpressionContext:
		// 处理 switch 箭头语句
		_ = y.VisitSwitchExpression(ret.SwitchExpression(), false)
	case *javaparser.IdentifierLabelStatementContext:
		// 处理标识符标签语句（如 SWITCH_1: switch (...) / LOOP_1: do { ... } while (...);）
		stmt := ret.Statement()
		if stmt == nil {
			return
		}
		labelName := ""
		if id := ret.Identifier(); id != nil {
			labelName = id.GetText()
		}
		if labelName == "" {
			y.VisitStatement(stmt)
			return
		}
		label := y.CreateLabelBlockBuilder(labelName)
		label.SetMergeFallthrough(true)
		label.SetLabelBlock(func() {
			prev := y.pendingLoopLabel
			y.pendingLoopLabel = labelName
			defer func() { y.pendingLoopLabel = prev }()
			y.VisitStatement(stmt)
		})
		label.Finish()
	}
}

func (y *singleFileBuilder) VisitLocalTypeDeclaration(raw javaparser.ILocalTypeDeclarationContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.LocalTypeDeclarationContext)
	if i == nil {
		return nil
	}

	var id javaparser.IIdentifierContext
	switch {
	case i.ClassDeclaration() != nil:
		id = i.ClassDeclaration().(*javaparser.ClassDeclarationContext).Identifier()
	case i.EnumDeclaration() != nil:
		id = i.EnumDeclaration().(*javaparser.EnumDeclarationContext).Identifier()
	case i.InterfaceDeclaration() != nil:
		id = i.InterfaceDeclaration().(*javaparser.InterfaceDeclarationContext).Identifier()
	}
	if id == nil || y.Function == nil {
		return nil
	}
	name := id.GetText()
	// A local class is neither a package export nor a member of its enclosing
	// class. Keep the source name in this scope and a unique key in the IR.
	key := y.Function.GetName() + "$local$" + javaContextPosKey(i) + "$" + name
	local := y.CreateBlueprint(key, id)
	y.localTypes = &javaLocalType{name: name, class: local, parent: y.localTypes, enclosing: y.MarkedThisClassBlueprint}
	// Deferred tasks must retain this binding, not the next declaration.
	nested := *y
	if decl := i.EnumDeclaration(); decl != nil {
		return nested.visitEnumDeclaration(decl, nil, local)
	}
	if decl := i.InterfaceDeclaration(); decl != nil {
		return nested.visitInterfaceType(decl, nil, local)
	}
	return nested.visitClassDeclaration(i.ClassDeclaration(), nil, local)
}

func (y *singleFileBuilder) VisitLocalVariableDeclaration(raw javaparser.ILocalVariableDeclarationContext) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.LocalVariableDeclarationContext)
	if i == nil {
		return
	}

	if ret := i.Identifier(); ret != nil {
		//log.Infof("visit local variable declaration: %v", ret.GetText())
		variable := y.CreateLocalVariable(ret.GetText())
		value := y.VisitExpression(i.Expression())
		y.AssignVariable(variable, value)
	} else if ret := i.VariableDeclarators(); ret != nil {
		var typ ssa.Type
		if i.TypeType() != nil {
			typ = y.VisitTypeType(i.TypeType())
		}
		//log.Infof("visit local variable declaration: %v,type:%v", ret.GetText(), typName)
		decls := ret.(*javaparser.VariableDeclaratorsContext)
		for _, decl := range decls.AllVariableDeclarator() {
			y.VisitVariableDeclarator(decl, typ)
		}
	}
	return
}

func (y *singleFileBuilder) OnlyVisitVariableDeclaratorName(raw javaparser.IVariableDeclaratorContext) string {
	name := y.nextJavaStableTemp("var_decl")
	if y == nil || raw == nil || y.IsStop() {
		return name
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.VariableDeclaratorContext)
	if i == nil {
		return name
	}

	id, ok := i.VariableDeclaratorId().(*javaparser.VariableDeclaratorIdContext)
	if !ok {
		return name
	}
	name = id.Identifier().GetText()
	return name
}

// A cast belongs to its expression. Types may be shared between unrelated
// declarations (and interned by the database), so a marker on a type can
// change the type chosen for a later initializer.
func hasJavaCast(expr javaparser.IExpressionContext) bool {
	for expr != nil {
		switch e := expr.(type) {
		case *javaparser.CastExpressionContext:
			return len(e.AllBITAND()) == 0
		case *javaparser.PrimaryExpressionContext:
			p, ok := e.Primary().(*javaparser.PrimaryContext)
			if !ok || p == nil {
				return false
			}
			expr = p.Expression()
		default:
			return false
		}
	}
	return false
}

func (y *singleFileBuilder) VisitVariableDeclarator(raw javaparser.IVariableDeclaratorContext, leftType ssa.Type) (name string, value ssa.Value) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.VariableDeclaratorContext)
	if i == nil {
		return
	}

	var variable *ssa.Variable
	var bracketLevel int
	if ret := i.VariableDeclaratorId(); ret != nil {
		name, variable, bracketLevel = y.VisitVariableDeclaratorId(ret, true)
	}
	if variable == nil {
		return
	}
	leftType = TypeAddBracketLevel(leftType, bracketLevel)

	if i.VariableInitializer() != nil {
		var value ssa.Value
		lambda, ok := i.VariableInitializer().Expression().(*javaparser.Java8LambdaExpressionContext)
		var method string
		if ok {
			method = y.valueLambdaMethod(leftType)
		}
		if method != "" {
			fn := y.buildJavaLambda(lambda.LambdaExpression(), true)
			if fn != nil {
				if y.lambdaMethods == nil {
					y.lambdaMethods = make(map[*ssa.Function]string)
				}
				y.lambdaMethods[fn] = method
				value = fn
			}
		} else {
			value = y.VisitVariableInitializer(i.VariableInitializer())
		}
		if utils.IsNil(value) {
			return name, nil
		}
		if leftType != nil && !hasJavaCast(i.VariableInitializer().Expression()) {
			value.SetType(y.MergeFullTypeNameForType(value.GetType().GetFullTypeNames(), leftType))
		}
		y.AssignVariable(variable, value)
		return name, value
	} else {
		value := y.EmitValueOnlyDeclare(name)
		if leftType != nil {
			newTyp := y.MergeFullTypeNameForType(leftType.GetFullTypeNames(), value.GetType())
			value.SetType(newTyp)
		}
		y.AssignVariable(variable, value)
		return name, value
	}
}

func (y *singleFileBuilder) VisitVariableInitializer(raw javaparser.IVariableInitializerContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.VariableInitializerContext)
	if i == nil {
		return nil
	}

	if ret := i.Expression(); ret != nil {
		return y.VisitExpression(ret)
	} else if ret := i.ArrayInitializer(); ret != nil {
		return y.VisitArrayInitializer(ret)
	}
	return nil
}

func (y *singleFileBuilder) VisitArguments(raw javaparser.IArgumentsContext) []ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.ArgumentsContext)
	if i == nil {
		return nil
	}

	var args []ssa.Value
	if ret := i.ExpressionList(); ret != nil {
		args = y.VisitExpressionList(ret)
	}
	return args
}

func (y *singleFileBuilder) VisitExpressionList(raw javaparser.IExpressionListContext) []ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.ExpressionListContext)
	if i == nil {
		return nil
	}
	values := make([]ssa.Value, 0, len(i.AllExpression()))
	for _, expr := range i.AllExpression() {
		if v := y.VisitExpression(expr); !utils.IsNil(v) {
			values = append(values, v)
		}
	}
	return values
}

func (y *singleFileBuilder) VisitStatementList(raw javaparser.IStatementListContext) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.StatementListContext)
	if i == nil {
		return
	}

	for _, stmt := range i.AllStatement() {
		y.VisitStatement(stmt)
	}
}

func (y *singleFileBuilder) createLoopBuilder(labelName string) *ssa.LoopBuilder {
	if labelName != "" {
		return y.CreateLoopBuilderWithLabelName(labelName)
	}
	return y.CreateLoopBuilder()
}

func (y *singleFileBuilder) VisitForControl(raw javaparser.IForControlContext) *ssa.LoopBuilder {
	return y.visitForControlWithLabel(raw, "")
}

func (y *singleFileBuilder) visitForControlWithLabel(raw javaparser.IForControlContext, labelName string) *ssa.LoopBuilder {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.ForControlContext)
	if i == nil {
		return nil
	}

	loop := y.createLoopBuilder(labelName)
	if i.EnhancedForControl() != nil {
		//处理增强for循环形式(for each)
		enhanced := i.EnhancedForControl().(*javaparser.EnhancedForControlContext)
		var value ssa.Value
		loop.SetFirst(func() []ssa.Value {
			value = y.VisitExpression(enhanced.Expression())
			return []ssa.Value{value}
		})

		loop.SetCondition(func() ssa.Value {
			var variable *ssa.Variable
			if decl := enhanced.VariableDeclaratorId(); decl != nil {
				text := decl.(*javaparser.VariableDeclaratorIdContext).Identifier().GetText()
				variable = y.CreateVariable(text)
			}
			_, field, ok := y.EmitNext(value, false)
			y.AssignVariable(variable, field)
			if utils.IsNil(ok) {
				ok = y.EmitConstInst(true)
				// b.NewError(ssa.Warn, TAG, "loop condition expression is nil, default is true")
			}
			return ok
		})
		return loop
	} else {
		// 处理标准for循环形式
		// 设置第一个参数
		if first := i.ForInit(); first != nil {
			loop.SetFirst(func() []ssa.Value { return y.VisitForInit(first) })
		}
		// 设置第三个参数
		if third := i.GetForUpdate(); third != nil {
			loop.SetThird(func() []ssa.Value { return y.VisitExpressionList(third) })
		}
	}
	// 设置循环条件
	loop.SetCondition(func() ssa.Value {
		if i.Expression() == nil {
			return y.EmitConstInst(true)
		}
		return y.VisitExpression(i.Expression())
	})
	return loop
}

func (y *singleFileBuilder) VisitForInit(raw javaparser.IForInitContext) []ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.ForInitContext)
	if i == nil {
		return nil
	}
	// for循环first为局部变量声明
	// for(int a=1;;){}
	var value []ssa.Value
	if ret := i.LocalVariableDeclaration(); ret != nil {
		y.VisitLocalVariableDeclaration(ret)
		// 访问expressionlist获取变量名的Value
		if name := ret.(*javaparser.LocalVariableDeclarationContext).Identifier(); name != nil {
			text := name.GetText()
			value = append(value, y.ReadValue(text))
		} else if name := ret.(*javaparser.LocalVariableDeclarationContext).VariableDeclarators(); name != nil {
			// 访问localVariableDeclaration，定义变量，并获取变量名的value
			y.VisitLocalVariableDeclaration(ret)
			// 获取所有定义变量的变量名
			decls := name.(*javaparser.VariableDeclaratorsContext)
			for _, decl := range decls.AllVariableDeclarator() {
				if decl != nil {
					variableDeclaratorId := decl.(*javaparser.VariableDeclaratorContext).VariableDeclaratorId()
					text := variableDeclaratorId.(*javaparser.VariableDeclaratorIdContext).Identifier().GetText()
					value = append(value, y.ReadValue(text))
				}
			}
		}
	}
	return value
}

func (y *singleFileBuilder) VisitIfStmt(raw javaparser.IIfstmtContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	builder := y.CreateIfBuilder()
	builder.PruneConstantBranches = true
	builder.ConstantCondition = func(value ssa.Value) (bool, bool) {
		// A class field can express a configuration choice. Keep both
		// branches visible when its initializer came from another function.
		constant, known := ssa.ConstantBoolean(value)
		return constant, known && value.GetFunc() == y.Function
	}

	var build func(raw javaparser.IIfstmtContext) func()
	build = func(raw javaparser.IIfstmtContext) func() {
		if raw == nil {
			return nil
		}
		i, _ := raw.(*javaparser.IfstmtContext)
		if i == nil {
			return nil
		}

		if parExpr := i.ParExpression(); parExpr != nil {
			expr := parExpr.(*javaparser.ParExpressionContext).Expression()
			if state := i.BlockOrState(); state != nil {
				builder.AppendItem(
					func() ssa.Value { return y.VisitExpression(expr) },
					func() {
						y.VisitBlockOrState(state)
					})
			} else {
				// 没有block的情况
				builder.AppendItem(
					func() ssa.Value { return y.VisitExpression(expr) },
					func() {})
			}

		}

		for _, elseIfBlock := range i.AllElseIfBlock() {
			if elseIfBlock != nil {
				elseIfStmt := elseIfBlock.(*javaparser.ElseIfBlockContext)
				state := elseIfStmt.BlockOrState()
				parExpr := elseIfStmt.ParExpression()
				expr := parExpr.(*javaparser.ParExpressionContext).Expression()
				builder.AppendItem(
					func() ssa.Value {
						return (y.VisitExpression(expr))
					},
					func() {
						y.VisitBlockOrState(state)
					},
				)
			}
		}
		elseStmt := i.ElseBlock()
		if elseStmt != nil {
			if elseState := elseStmt.(*javaparser.ElseBlockContext).BlockOrState(); elseState != nil {
				return func() { y.VisitBlockOrState(elseState) }
			}
		}
		return nil
	}
	elseBlock := build(raw)
	builder.SetElse(elseBlock)
	builder.Build()
	return nil
}

func (y *singleFileBuilder) VisitSwitchExpression(raw javaparser.ISwitchExpressionContext, isExpression bool) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	return y.visitSwitchRules(raw.ParExpression().Expression(), raw.AllSwitchLabeledRule(), raw.DefaultLabeledRule(), isExpression)
}

// Both statement and expression switches use this grammar for arrow rules.
// Build each outcome once, inside its CFG arm. Reading the result at the exit
// lets the ordinary scope merge supply a phi for an unknown selector.
func (y *singleFileBuilder) visitSwitchRules(selector javaparser.IExpressionContext, rules []javaparser.ISwitchLabeledRuleContext, fallback javaparser.IDefaultLabeledRuleContext, wantValue bool) ssa.Value {
	var resultName string
	if wantValue {
		resultName = y.nextJavaStableTemp("#switch")
		y.AssignVariable(y.CreateLocalVariable(resultName), y.EmitConstInstNil())
	}
	var onlyResult ssa.Value
	resultCount := 0
	assign := func(v ssa.Value) {
		if !utils.IsNil(v) {
			resultCount++
			onlyResult = v
			y.AssignVariable(y.CreateVariable(resultName), v)
		}
	}
	build := func() {
		sw := y.BuildSwitch()
		expressions := make([]javaparser.IExpressionListContext, len(rules))
		nullCase := -1
		if fallback != nil && fallback.NULL_LITERAL() != nil {
			nullCase = len(rules)
		}
		for i, rule := range rules {
			expressions[i] = rule.ExpressionList()
			if rule.NULL_LITERAL() != nil {
				nullCase = i
			}
		}
		sw.AutoBreak = len(rules) > 0 && rules[0].ARROW() != nil
		sw.BuildCondition(func() ssa.Value {
			condition := y.VisitExpression(selector)
			if selected, known := y.constantSwitchCase(condition, expressions, nullCase); known {
				sw.SetKnownCase(selected)
			}
			return condition
		})
		sw.BuildCaseSize(len(rules))
		sw.SetCase(func(i int) []ssa.Value {
			if expressions[i] != nil {
				return y.VisitExpressionList(expressions[i])
			}
			return []ssa.Value{y.EmitConstInstNil()}
		})
		visit := func(outcome javaparser.ISwitchRuleOutcomeContext, arrow bool) {
			if block := outcome.Block(); block != nil {
				y.VisitBlock(block)
				return
			}
			for _, stmt := range outcome.AllBlockStatement() {
				if wantValue && arrow {
					switch expr := stmt.Statement().(type) {
					case *javaparser.ExpressionStatementContext:
						assign(y.VisitExpression(expr.Expression()))
						continue
					case *javaparser.SwitchArrowExpressionContext:
						assign(y.VisitSwitchExpression(expr.SwitchExpression(), true))
						continue
					case *javaparser.PureSwitchStatementContext:
						nested := expr.SwitchStatement()
						assign(y.visitSwitchRules(nested.ParExpression().Expression(), nested.AllSwitchLabeledRule(), nested.DefaultLabeledRule(), true))
						continue
					}
				}
				y.VisitBlockStatement(stmt)
			}
		}
		sw.BuildBody(func(i int) { visit(rules[i].SwitchRuleOutcome(), rules[i].ARROW() != nil) })
		if fallback != nil {
			sw.BuildDefault(func() { visit(fallback.SwitchRuleOutcome(), fallback.ARROW() != nil) })
		}
		sw.Finish()
	}
	if !wantValue {
		build()
		return nil
	}
	label := y.CreateLabelBlockBuilder(resultName)
	label.SetMergeFallthrough(true)
	label.SetLabelBlock(func() {
		previous := y.yieldResult
		defer func() { y.yieldResult = previous }()
		y.yieldResult = func(v ssa.Value) {
			assign(v)
			y.BreakWithLabelName(resultName)
		}
		build()
	})
	label.Finish()
	if resultCount == 1 {
		return onlyResult
	}
	return y.ReadValue(resultName)
}

func (y *singleFileBuilder) VisitGuardedPattern(raw javaparser.IGuardedPatternContext) []ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.GuardedPatternContext)
	if i == nil {
		return nil
	}
	return nil

}

func (y *singleFileBuilder) VisitBlockStatementList(raw javaparser.IBlockStatementListContext) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.BlockStatementListContext)
	if i == nil {
		return
	}
	scope := y.localTypes
	defer func() { y.localTypes = scope }()
	for _, stmt := range i.AllBlockStatement() {
		if stmt != nil {
			y.VisitBlockStatement(stmt)
		}
	}
}

func (y *singleFileBuilder) VisitInnerCreator(raw javaparser.IInnerCreatorContext, outClassObj ssa.Value) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	i, _ := raw.(*javaparser.InnerCreatorContext)
	if i == nil {
		return nil
	}
	// todo 类声明的泛型
	if nonWildcard := i.NonWildcardTypeArgumentsOrDiamond(); nonWildcard != nil {
	}
	// The qualifier can itself be a call (ansi().new Text(...)). It has
	// already been evaluated by VisitExpression; do not look up its source
	// spelling as a new variable or evaluate it a second time.
	if utils.IsNil(outClassObj) {
		return y.EmitUndefined(raw.GetText())
	}
	outClassType := outClassObj.GetType()
	outClassName := outClassType.String()
	if bp, ok := ssa.ToBluePrintType(outClassType); ok && bp != nil {
		outClassName = bp.Name
	}
	var builder strings.Builder
	builder.WriteString(outClassName)
	builder.WriteString(".")
	builder.WriteString(i.Identifier().GetText())
	className := builder.String()

	innerName := i.Identifier().GetText()
	lookupNames := make([]string, 0, 6)
	lookupNames = append(lookupNames, className)
	if outClassBlueprint, ok := ssa.ToClassBluePrintType(outClassType); ok && outClassBlueprint != nil {
		lookupNames = append(lookupNames, outClassBlueprint.Name+INNER_CLASS_SPLIT+innerName)
		for _, ft := range outClassBlueprint.GetFullTypeNames() {
			lookupNames = append(lookupNames, ft+INNER_CLASS_SPLIT+innerName)
			lookupNames = append(lookupNames, ft+"."+innerName)
		}
	}
	lookupNames = append(lookupNames, outClassName+INNER_CLASS_SPLIT+innerName, outClassName+"."+innerName)

	var class *ssa.Blueprint
	for _, className := range lookupNames {
		if className == "" {
			continue
		}
		class = y.GetBluePrint(className)
		if class != nil {
			break
		}
	}
	if class == nil {
		// External nested classes may not have declarations in the project.
		// Model their constructor just like an unresolved normal new-expression.
		class = y.CreateBlueprint(className, raw)
		for _, name := range outClassType.GetFullTypeNames() {
			class.AddFullTypeName(name + "." + i.Identifier().GetText())
		}
		class.RegisterMagicMethod(ssa.Constructor, y.ReadMemberCallValue(outClassObj, y.EmitConstInstPlaceholder(i.Identifier().GetText())))
	}

	obj := y.EmitMakeWithoutType(nil, nil)
	obj.SetType(class)
	ssa.MarkHeapAlloc(obj)

	args := []ssa.Value{obj}
	arguments, concrete := y.visitClassCreatorRest(i.ClassCreatorRest(), class)
	args = append(args, arguments...)
	// 注册过重载的类走重载解析；其余情况保持 main 的 ClassConstructor 语义。
	if len(y.constructorOverloads[class]) > 0 {
		if constructorCall := y.callJavaConstructorWithOverload(class, args, false); !utils.IsNil(constructorCall) {
			y.pointJavaAllocation(constructorCall, obj, concrete)
			return constructorCall
		}
	}
	constructor := y.ClassConstructor(class, args)
	y.pointJavaAllocation(constructor, obj, concrete)
	return constructor

}

func (y *singleFileBuilder) VisitCreator(raw javaparser.ICreatorContext) (obj ssa.Value, constructorCall ssa.Value) {
	if y == nil || raw == nil || y.IsStop() {
		return nil, nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.CreatorContext)
	if i == nil {
		return nil, nil
	}

	// todo 类声明的泛型
	if nonWildcard := i.NonWildcardTypeArguments(); nonWildcard != nil {
	}

	var (
		typ ssa.Type
	)
	if ret := i.CreatedName(); ret != nil {
		typ = y.VisitCreatedName(ret)
	}

	class, ok := ssa.ToBluePrintType(typ)
	if ret := i.ClassCreatorRest(); ret != nil && ok {
		// class := y.GetBluePrint(className)
		obj := y.EmitUndefined(class.Name)
		obj.SetType(class)
		ssa.MarkHeapAlloc(obj)
		args := []ssa.Value{obj}
		arguments, concrete := y.visitClassCreatorRest(ret, class)
		args = append(args, arguments...)
		var collection *javaLocalCollection
		if len(arguments) == 0 && ret.(*javaparser.ClassCreatorRestContext).ClassBody() == nil && i.CreatedName() != nil {
			collection = y.newLocalCollection(class, i.CreatedName().GetText(), false)
		}
		if collection == nil {
			y.invalidateLocalCollections()
		}
		call := y.callJavaConstructorWithOverload(class, args, true)
		if !utils.IsNil(call) {
			y.pointJavaAllocation(call, obj, concrete)
		}
		y.recordNonNull(call)
		// A prior type declaration can create an external blueprint before
		// its first allocation. Its synthesized constructor must be searchable
		// by the same Java type name as an allocation seen first.
		if ctor, ok := ssa.ToCall(call); ok {
			if method, ok := ctor.GetValueById(ctor.Method); ok && method.GetName() == class.Name+"-constructor" {
				y.GetProgram().Cache.AddVariable(class.Name, method)
			}
		}
		y.trackLocalCollection(call, collection)
		return nil, call
	}
	//array init
	if ret := i.ArrayCreatorRest(); ret != nil {
		return y.VisitArrayCreatorRest(ret, typ), nil
	}
	log.Errorf("array  init failed.")
	obj = y.EmitMakeWithoutType(nil, nil)
	obj.SetType(ssa.CreateAnyType())
	return obj, nil
}

// Keep the selected superclass constructor and its arguments, while
// dispatching methods through this particular anonymous subclass.
func (y *singleFileBuilder) pointJavaAllocation(call, obj ssa.Value, concrete *ssa.Blueprint) {
	if concrete != nil && !utils.IsNil(call) {
		obj.SetType(concrete)
		call.SetType(concrete)
		concrete.Build()
		concrete.NormalMember.ForEach(func(key string, values []ssa.Value) bool {
			if len(values) == 0 {
				return true
			}
			v := values[len(values)-1]
			if v != nil && v.GetOpcode() != ssa.SSAOpcodeUndefined && v.GetFunc() == call.GetFunc() {
				y.AssignVariable(y.CreateMemberCallVariable(call, y.EmitConstInst(key)), v)
			}
			return true
		})
	}
	ssa.Point(call, obj)
}

func (y *singleFileBuilder) visitClassCreatorRest(raw javaparser.IClassCreatorRestContext, parent *ssa.Blueprint) ([]ssa.Value, *ssa.Blueprint) {
	if y == nil || raw == nil || y.IsStop() {
		return nil, nil
	}
	defer y.SetRange(raw)()
	i, _ := raw.(*javaparser.ClassCreatorRestContext)
	if i == nil {
		return nil, nil
	}
	var args []ssa.Value
	if i.Arguments() != nil {
		exprList := i.Arguments().(*javaparser.ArgumentsContext).ExpressionList()
		args = y.VisitExpressionList(exprList)
	}
	if i.ClassBody() == nil || parent == nil {
		return args, nil
	}
	className := y.nextJavaAnonymousClassName(parent.Name)
	if y.Function != nil {
		className = className + "$" + utils.CalcSha1(y.Function.GetName() + "|" + javaContextPosKey(i))[:12]
	}
	class := y.CreateBlueprint(className, i.ClassBody())
	class.SetKind(ssa.BlueprintClass)
	if parent.IsInterface() {
		class.AddInterfaceBlueprint(parent)
	} else {
		class.AddParentBlueprint(parent)
	}
	// Like local classes, anonymous classes close over effectively final
	// locals. Give lazy method bodies their own copy of the lexical scope.
	nested := *y
	nested.localTypes = &javaLocalType{name: className, class: class, parent: y.localTypes, enclosing: y.MarkedThisClassBlueprint}
	nested.VisitClassBody(i.ClassBody(), class)
	return args, class
}

func (y *singleFileBuilder) VisitArrayCreatorRest(raw javaparser.IArrayCreatorRestContext, p ssa.Type) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.ArrayCreatorRestContext)
	if i == nil {
		return nil
	}

	if ret := i.ArrayInitializer(); ret != nil {
		return y.VisitArrayInitializer(ret)
	}

	// Dimension expressions execute exactly once, left to right, even when
	// an outer dimension is zero and no inner arrays will be allocated.
	var sizes []ssa.Value
	for _, expr := range i.AllExpression() {
		sizes = append(sizes, y.VisitExpression(expr))
	}
	if len(sizes) == 0 {
		return y.EmitUndefined(raw.GetText())
	}
	arrayType := TypeAddBracketLevel(p, len(i.AllLBRACK()))
	// Materialize default elements only for small fixed-size arrays; larger
	// buffers (e.g. new byte[1000]) still preserve .length via Make without
	// flooding IR/DB storage with thousands of unused default constants.
	slots := 32
	return y.buildJavaArray(sizes, arrayType, &slots)
}

func (y *singleFileBuilder) buildJavaArray(sizes []ssa.Value, typ ssa.Type, slots *int) ssa.Value {
	size := sizes[0]
	array := y.EmitMakeBuildWithType(typ, size, size)
	elementType, ok := typ.(*ssa.ObjectType)
	if array == nil || !ok {
		return array
	}
	length, known := ssa.ReachingConstant(size)
	if !known {
		return array
	}
	// Record the declared capacity before the materialization bound is applied:
	// large buffers keep their extent even though their default elements are
	// not materialized.
	if declared, ok := length.Int64(); ok && declared > 0 {
		ssa.MarkAggregateCapacity(array, declared, size)
	}
	count, ok := length.IntInRange(0, *slots)
	if !ok {
		return array
	}
	*slots -= count
	for i := 0; i < count; i++ {
		key := y.EmitConstInst(i)
		var element ssa.Value
		if len(sizes) > 1 {
			element = y.buildJavaArray(sizes[1:], elementType.FieldType, slots)
		} else {
			// All reference components, including trailing unspecified
			// dimensions, start null.
			switch elementType.FieldType.GetTypeKind() {
			case ssa.ByteTypeKind, ssa.NumberTypeKind:
				element = y.EmitConstInst(0)
			case ssa.BooleanTypeKind:
				element = y.EmitConstInst(false)
			default:
				element = y.EmitConstInstNil()
			}
		}
		y.AssignVariable(y.CreateMemberCallVariable(array, key), element)
	}
	return array
}

func (y *singleFileBuilder) VisitCreatedName(raw javaparser.ICreatedNameContext) ssa.Type {
	if y == nil || raw == nil || y.IsStop() {
		return ssa.CreateAnyType()
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.CreatedNameContext)
	if i == nil {
		return ssa.CreateAnyType()
	}

	if ret := i.PrimitiveType(); ret != nil {
		return y.VisitPrimitiveType(ret)
	}
	createdName := []string{}
	// TODO: 处理泛型
	for _, name := range i.AllIdentifier() {
		text := name.GetText()
		createdName = append(createdName, text)
	}

	// get class from createdName
	if len(createdName) == 0 {
		return ssa.CreateAnyType()
	}

	className := createdName[len(createdName)-1]
	fullClassName := strings.Join(createdName, ".")

	class := y.resolveQualifiedBlueprint(createdName)
	for _, candidate := range y.getClassNameCandidates(createdName...) {
		if class != nil {
			break
		}
		if bp := y.GetBluePrint(candidate); bp != nil {
			class = bp
			break
		}
	}
	if class == nil {
		class = y.GetBluePrint(fullClassName)
	}
	if class == nil {
		if importType, ok := y.GetProgram().ReadImportType(className); ok {
			if bp, ok := ssa.ToClassBluePrintType(importType); ok {
				class = bp
			}
		}
	}
	if class == nil {
		if importType, ok := y.GetProgram().ReadImportType(fullClassName); ok {
			if bp, ok := ssa.ToClassBluePrintType(importType); ok {
				class = bp
			}
		}
	}
	if class == nil {
		class = y.resolveImportedNestedBlueprint(createdName...)
	}
	if class == nil {
		class = y.CreateBlueprint(className, raw)
		var object ssa.Value
		// create constructor
		for i, name := range createdName {
			// typeName := strings.Join(createdName[:i+1], ".")
			if i == 0 {
				object = y.ReadValue(name)
				typ := y.AddFullTypeNameFromMap(name, nil)
				typ.AddFullTypeName(name)
				log.Debugf("VisitCreatedName: get first object type: %v", typ.GetFullTypeNames())
				object.SetType(typ)
			} else {
				key := y.EmitConstInstPlaceholder(name)
				typ := y.CreateSubType(name, object.GetType())
				log.Debugf("VisitCreatedName: get sub  type: %v", typ.GetFullTypeNames())
				object = y.ReadMemberCallValue(object, key)
				object.SetType(typ)
			}
		}
		if !utils.IsNil(object) {
			class.RegisterMagicMethod(ssa.Constructor, object)
			for _, name := range object.GetType().GetFullTypeNames() {
				log.Debugf("add full type name: %s", name)
				class.AddFullTypeName(name)
			}
		}
	}
	log.Debugf("visit created name: %s", className)
	class.AddFullTypeName(fullClassName)
	return class
}

func (y *singleFileBuilder) VisitLambdaExpression(raw javaparser.ILambdaExpressionContext) ssa.Value {
	return y.buildJavaLambda(raw, false)
}

// These JDK interfaces have a value-returning single abstract method. Only
// bind direct lambda values; calls on other implementations still dispatch.
func (y *singleFileBuilder) valueLambdaMethod(typ ssa.Type) string {
	bp, ok := ssa.ToBluePrintType(typ)
	if !ok {
		return ""
	}
	name := bp.Name
	if imported := y.fullTypeNameMap[name]; len(imported) > 0 {
		name = strings.Join(imported, ".")
	}
	switch name {
	case "java.util.function.Function", "java.util.function.BiFunction",
		"java.util.function.UnaryOperator", "java.util.function.BinaryOperator":
		return "apply"
	case "java.util.function.Predicate", "java.util.function.BiPredicate",
		"java.util.function.IntPredicate", "java.util.function.LongPredicate", "java.util.function.DoublePredicate":
		return "test"
	case "java.util.function.IntUnaryOperator", "java.util.function.IntBinaryOperator",
		"java.util.function.ToIntFunction", "java.util.function.ToIntBiFunction":
		return "applyAsInt"
	case "java.util.function.LongUnaryOperator", "java.util.function.LongBinaryOperator",
		"java.util.function.ToLongFunction", "java.util.function.ToLongBiFunction":
		return "applyAsLong"
	case "java.util.function.DoubleUnaryOperator", "java.util.function.DoubleBinaryOperator",
		"java.util.function.ToDoubleFunction", "java.util.function.ToDoubleBiFunction":
		return "applyAsDouble"
	case "java.util.function.IntSupplier":
		return "getAsInt"
	case "java.util.function.LongSupplier":
		return "getAsLong"
	case "java.util.function.DoubleSupplier":
		return "getAsDouble"
	case "java.util.function.BooleanSupplier":
		return "getAsBoolean"
	case "java.util.function.Supplier":
		return "get"
	default:
		return ""
	}
}

func (y *singleFileBuilder) buildJavaLambda(raw javaparser.ILambdaExpressionContext, returnsValue bool) *ssa.Function {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.LambdaExpressionContext)
	if i == nil {
		return nil
	}
	scope, outer := y.CurrentBlock.ScopeTable, y.CaptureByValue
	newFunc := y.NewFunc("")
	y.FunctionBuilder = y.PushFunction(newFunc)
	// Look up effectively final locals in the declaring scope. Probing
	// unrelated names in the parent builder also materializes externs
	// there, causing a second binding for an ordinary library call.
	y.CaptureByValue = func(name string) bool {
		if v := ssa.ReadVariableFromScopeAndParent(scope, name); v != nil {
			value := v.GetValue()
			return !utils.IsNil(value) && !value.IsExtern()
		}
		return outer != nil && outer(name)
	}
	{
		y.VisitLambdaParameters(i.LambdaParameters())
		body := i.LambdaBody()
		if returnsValue && body.Expression() != nil {
			y.EmitReturn([]ssa.Value{y.VisitExpression(body.Expression())})
		} else {
			y.VisitLamdaBody(body)
		}
		y.Finish()
	}
	y.CaptureByValue = nil
	y.FunctionBuilder = y.PopFunction()
	return newFunc
}

func (y *singleFileBuilder) VisitLambdaParameters(raw javaparser.ILambdaParametersContext) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}

	switch ret := raw.(type) {
	case *javaparser.SingleLambdaParameterContext:
		y.NewParam(ret.Identifier().GetText())
	case *javaparser.FormalLambdaParametersContext:
		y.VisitFormalParameterList(ret.FormalParameterList())
	case *javaparser.MultiLambdaParametersContext:
		for _, id := range ret.AllIdentifier() {
			y.NewParam(id.GetText())
		}
	case *javaparser.LambdaLVTIParametersContext:
		if ret.LambdaLVTIList() != nil {
			y.VisitLambdaLVTIList(ret.LambdaLVTIList())
		}
	}
}

func (y *singleFileBuilder) VisitLamdaBody(raw javaparser.ILambdaBodyContext) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	i := raw.(*javaparser.LambdaBodyContext)
	if i == nil {
		return
	}

	if i.Expression() != nil {
		y.VisitExpression(i.Expression())
	} else if i.Block() != nil {
		y.VisitBlock(i.Block())
	}
}

func (y *singleFileBuilder) VisitLambdaLVTIList(raw javaparser.ILambdaLVTIListContext) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}

	i := raw.(*javaparser.LambdaLVTIListContext)
	if i == nil {
		return
	}
	for _, lv := range i.AllLambdaLVTIParameter() {
		y.VisitLambdaLVTIParameter(lv)
	}
}

func (y *singleFileBuilder) VisitLambdaLVTIParameter(raw javaparser.ILambdaLVTIParameterContext) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	i := raw.(*javaparser.LambdaLVTIParameterContext)
	if i == nil {
		return
	}

	var insCallbacks []func(ssa.Value)
	for _, modifier := range i.AllVariableModifier() {
		_, insCallback := y.VisitVariableModifier(modifier)
		insCallbacks = append(insCallbacks, insCallback)
	}
	param := y.NewParam(i.Identifier().GetText())
	for _, insCallback := range insCallbacks {
		insCallback(param)
	}
}

func (y *singleFileBuilder) VisitIdentifier(raw javaparser.IIdentifierContext, wantVariable ...bool) (variable *ssa.Variable, value ssa.Value) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.IdentifierContext)
	if i == nil {
		return
	}
	name := i.GetText()
	class := y.MarkedThisClassBlueprint
	// create variable
	if len(wantVariable) != 0 && wantVariable[0] == true {
		if class == nil {
			variable = y.CreateVariable(name)
			return
		}
		if class.GetStaticMember(name) != nil {
			if container := class.Container(); !utils.IsNil(container) {
				variable = y.CreateMemberCallVariable(container, y.EmitConstInstPlaceholder(name))
				return variable, nil
			}
			variable = y.GetStaticMember(class, name)
			return variable, nil
		}
		if class.GetNormalMember(name) != nil {
			obj := y.PeekValue("this")
			if obj != nil {
				variable = y.CreateMemberCallVariable(obj, y.EmitConstInstPlaceholder(name))
				return variable, nil
			}
		}
		if variable = y.GetOuterClassFieldVariable(name); variable != nil {
			return variable, nil
		}
		if variable == nil {
			variable = y.CreateVariable(name)
		}
		return
	}
	// get value
	defer func() {
		if utils.IsNil(value) {
			return
		}
		t := value.GetType()
		if t != nil && len(t.GetFullTypeNames()) == 0 {
			newType := y.AddFullTypeNameFromMap(name, value.GetType())
			value.SetType(newType)
		}
	}()
	if value = y.PeekValue(name); value != nil {
		// found
		return nil, value
	}
	//if in this class, return
	if class != nil {
		if method := class.GetStaticMethod(name); !utils.IsNil(method) {
			value = method
			return nil, method
		}
		if member := class.GetStaticMember(name); !utils.IsNil(member) {
			if container := class.Container(); !utils.IsNil(container) {
				if value = y.ReadMemberCallValue(container, y.EmitConstInstPlaceholder(name)); !utils.IsNil(value) {
					return nil, value
				}
			}
			value = member
			return nil, member
		}
		if class.GetNormalMember(name) != nil {
			obj := y.PeekValue("this")
			if obj != nil {
				if value = y.ReadMemberCallValue(obj, y.EmitConstInstPlaceholder(name)); value != nil {
					return nil, value
				}
			}
		}
		value = y.ReadSelfMember(name)
		if value != nil {
			return nil, value
		}
	}

	var ok bool
	if value, ok = y.ReadConst(name); ok {
		return nil, value
	}
	if importValue, b := y.GetProgram().ReadImportValue(name); b {
		value = importValue
		return nil, importValue
	}
	if bp := y.GetBluePrint(name); bp != nil {
		return nil, bp.Container()
	}
	if importType, ok := y.GetProgram().ReadImportType(name); ok {
		if blueprint, ok := ssa.ToBluePrintType(importType); ok {
			return nil, blueprint.Container()
		} else {
			// no class ? emmmm
			value = y.EmitMakeWithoutType(nil, nil)
			value.SetType(importType)
			return nil, value
		}
	}
	value = y.ReadValue(name)
	return
}

func (y *singleFileBuilder) VisitResourceSpecification(raw javaparser.IResourceSpecificationContext) []ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.ResourceSpecificationContext)
	if i == nil {
		return nil
	}
	if ret := i.Resources(); ret != nil {
		return y.VisitResources(ret)
	}
	return nil
}

func (y *singleFileBuilder) VisitResources(raw javaparser.IResourcesContext) []ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.ResourcesContext)
	if i == nil {
		return nil
	}
	var values []ssa.Value
	for _, res := range i.AllResource() {
		values = append(values, y.VisitResource(res))
	}
	return values
}

func (y *singleFileBuilder) VisitResource(raw javaparser.IResourceContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.ResourceContext)
	if i == nil {
		return nil
	}
	var variable *ssa.Variable
	var value ssa.Value
	if i.Expression() != nil {
		value = y.VisitExpression(i.Expression())
	}
	if value == nil {
		return nil
	}

	if ret := i.Identifier(); ret != nil {
		variable = y.CreateLocalVariable(ret.GetText())
	} else if ret := i.VariableDeclaratorId(); ret != nil {
		var typ ssa.Type
		if cls := i.ClassOrInterfaceType(); cls != nil {
			typ = y.VisitClassOrInterfaceType(cls)
		}
		if i.VariableDeclaratorId() != nil {
			name := i.VariableDeclaratorId().(*javaparser.VariableDeclaratorIdContext).Identifier().GetText()
			variable = y.CreateVariable(name)
			if typ != nil && !hasJavaCast(i.Expression()) {
				value.SetType(y.MergeFullTypeNameForType(typ.GetFullTypeNames(), value.GetType()))
			}
		}
	}
	y.AssignVariable(variable, value)
	return value
}

func (y *singleFileBuilder) VisitSwitchStatement(raw javaparser.ISwitchStatementContext) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.SwitchStatementContext)
	if i == nil {
		return
	}

	if rules := i.AllSwitchLabeledRule(); len(rules) > 0 || i.DefaultLabeledRule() != nil {
		y.visitSwitchRules(i.ParExpression().Expression(), rules, i.DefaultLabeledRule(), false)
		return
	}

	parExpr := i.ParExpression().(*javaparser.ParExpressionContext)
	SwitchBuilder := y.BuildSwitch()
	SwitchBuilder.AutoBreak = false
	var caseExpressions []javaparser.IExpressionListContext
	pruneCases := false
	if expr := parExpr.Expression(); expr != nil {
		SwitchBuilder.BuildCondition(func() ssa.Value {
			condition := y.VisitExpression(expr)
			if pruneCases {
				if selected, known := y.constantSwitchCase(condition, caseExpressions, -1); known {
					SwitchBuilder.SetKnownCase(selected)
				}
			}
			return condition
		})
	} else {
		recoverRange := y.SetRangeFromTerminalNode(i.SWITCH())
		y.NewError(ssa.Warn, "javaast", "switch expression is nil")
		recoverRange()
	}

	var defaultStatement func()
	caseLen := 0
	caseValueMap := make(map[int]func() ssa.Values)
	caseStatementMap := make(map[int]func())
	groups := i.AllSwitchBlockStatementGroup()
	for index, s := range groups {
		labelType, labelValues, visitStatement := y.VisitSwitchBlockStatementGroup(s)
		if labelType == CASE {
			label := s.(*javaparser.SwitchBlockStatementGroupContext).SwitchLabel().(*javaparser.SwitchLabelContext)
			caseExpressions = append(caseExpressions, label.ExpressionList())
			caseValueMap[caseLen] = labelValues
			caseStatementMap[caseLen] = visitStatement
			caseLen++
		}
		if labelType == DEFAULT {
			defaultStatement = visitStatement
			if index != len(groups)-1 {
				// The regular builder places the default arm at the end.
				caseExpressions = append(caseExpressions, nil)
			}
		}
	}
	SwitchBuilder.BuildCaseSize(caseLen)
	pruneCases = len(caseExpressions) == caseLen
	SwitchBuilder.SetCase(func(i int) []ssa.Value {
		if v, ok := caseValueMap[i]; ok {
			values := v()
			return values
		}
		return nil
	})
	SwitchBuilder.BuildBody(func(i int) {
		if f, ok := caseStatementMap[i]; ok {
			f()
		}
	})
	if defaultStatement != nil {
		SwitchBuilder.BuildDefault(defaultStatement)
	}
	SwitchBuilder.Finish()
}

func (y *singleFileBuilder) VisitSwitchBlockStatementGroup(raw javaparser.ISwitchBlockStatementGroupContext) (labelType JavaSwitchLabel, labelValues func() ssa.Values, visitStatement func()) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.SwitchBlockStatementGroupContext)
	if i == nil {
		return
	}
	if ret := i.SwitchLabel(); ret != nil {
		labelType, labelValues = y.VisitSwitchLabel(ret)
	}
	visitStatement = func() {
		if ret := i.StatementList(); ret != nil {
			y.VisitStatementList(ret)
		}
	}
	return
}

func (y *singleFileBuilder) VisitSwitchLabel(raw javaparser.ISwitchLabelContext) (JavaSwitchLabel, func() ssa.Values) {
	if y == nil || raw == nil || y.IsStop() {
		return "", nil
	}

	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.SwitchLabelContext)
	if i == nil {
		return "", nil
	}
	if i.CASE() != nil {
		return CASE, func() ssa.Values {
			return y.VisitExpressionList(i.ExpressionList())
		}
	}
	if i.DEFAULT() != nil {
		return DEFAULT, func() ssa.Values {
			return y.VisitExpressionList(i.ExpressionList())
		}
	}
	return "", nil
}

func (y *singleFileBuilder) VisitLeftSliceCall(raw javaparser.ILeftSliceCallContext, object ssa.Value) *ssa.Variable {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.LeftSliceCallContext)
	if i == nil {
		return nil
	}
	index := y.VisitExpression(i.Expression())
	return y.CreateMemberCallVariable(object, index)
}

func (y *singleFileBuilder) VisitLeftMemberCall(raw javaparser.ILeftMemberCallContext, object ssa.Value) *ssa.Variable {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.LeftMemberCallContext)
	if i == nil {
		return nil
	}
	name := i.Identifier().GetText()
	return y.CreateMemberCallVariable(object, y.EmitConstInstPlaceholder(name))
}

func (y *singleFileBuilder) GetOuterClassFieldVariable(name string) *ssa.Variable {
	bp := y.MarkedThisClassBlueprint
	if bp == nil {
		return nil
	}
	s := strings.Split(bp.Name, INNER_CLASS_SPLIT)
	if len(s) != 2 {
		return nil
	}
	bp = y.GetBluePrint(s[0])
	if bp == nil {
		return nil
	}
	var variable *ssa.Variable
	if ret := bp.GetNormalMember(name); ret != nil {
		obj := y.PeekValue("this")
		if obj != nil {
			variable = y.CreateMemberCallVariable(obj, y.EmitConstInstPlaceholder(name))
			return variable
		}
	}
	return nil
}

func (y *singleFileBuilder) VisitExplicitGenericInvocation(raw javaparser.IExplicitGenericInvocationContext, obj ssa.Value) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.ExplicitGenericInvocationContext)
	if i == nil {
		return nil
	}
	return y.VisitMethodCall(i.MethodCall(), obj)
}

func (y *singleFileBuilder) VisitPattern(raw javaparser.IPatternContext, value ssa.Value) ssa.Type {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.PatternContext)
	if i == nil {
		return nil
	}

	var typ ssa.Type
	for _, m := range i.AllVariableModifier() {
		y.VisitVariableModifier(m)
	}
	typ = y.VisitTypeType(i.TypeType())
	for _, a := range i.AllAnnotation() {
		y.VisitAnnotation(a)
	}
	variable, _ := y.VisitIdentifier(i.Identifier(), true)
	y.AssignVariable(variable, value)
	return typ
}

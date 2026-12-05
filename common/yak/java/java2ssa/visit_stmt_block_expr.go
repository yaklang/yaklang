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
		obj := y.VisitExpression(ret.Expression())
		if utils.IsNil(obj) {
			return y.EmitUndefined(raw.GetText())
		}
		var key, res ssa.Value

		if id := ret.Identifier(); id != nil {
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
		// 处理方法引用表达式
		// todo: 方法引用表达式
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
			castType = y.SetCastTypeFlag(castType)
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
			if thisArg := y.PeekValue("this"); thisArg != nil && y.MarkedThisClassBlueprint != nil && callName != "" {
				if y.MarkedThisClassBlueprint.GetStaticMethod(callName) == nil && y.MarkedThisClassBlueprint.GetNormalMethod(callName) != nil {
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

		var (
			methodCall     ssa.Value
			resolvedMethod *ssa.Function
		)
		if methodName != "" {
			if class := y.extractJavaBlueprintFromValue(object); class != nil {
				resolvedMethod = y.resolveJavaMethodOverload(class, methodName, args)
			}
		}
		if !utils.IsNil(memberKey) {
			methodCall = y.ReadMemberCallMethod(object, memberKey)
		}
		if resolvedMethod != nil {
			if utils.IsNil(methodCall) {
				methodCall = resolvedMethod
			} else {
				// Keep member-call binding for `this`, but use resolved overload signature/effects.
				methodCall.SetType(resolvedMethod.GetType())
			}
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
				if result, handled := y.applyCollectionCall(collection, methodName, args); handled {
					c = y.FunctionBuilder.EmitCall(y.NewCall(methodCall, args))
					if result != nil {
						return result
					}
				}
			}
			if c == nil {
				c = y.EmitCall(y.NewCall(methodCall, args))
			}
			if c != nil && methodCall != nil {
				if methodTyp := methodCall.GetType(); methodTyp != nil {
					cTyp := y.MergeFullTypeNameForType(methodTyp.GetFullTypeNames(), c.GetType())
					c.SetType(cTyp)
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
		// 处理 yield 语句
		y.VisitExpression(ret.Expression())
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

	return nil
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
		value := y.VisitVariableInitializer(i.VariableInitializer())
		if utils.IsNil(value) {
			return name, nil
		} else {
			rightType := value.GetType()
			rightTypeName := rightType.GetFullTypeNames()
			// 如果有类型转换，就用转换后的typeName
			if len(rightTypeName) != 0 && y.HaveCastType(rightType) {
				newTyp := y.RemoveCastTypeFlag(rightType)
				value.SetType(newTyp)
			} else {
				// 没有类型转换，就使用在右值的typeName加上typeType的typeName
				if leftType != nil {
					newTyp := y.MergeFullTypeNameForType(rightTypeName, leftType)
					value.SetType(newTyp)
				}
			}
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

	i, _ := raw.(*javaparser.SwitchExpressionContext)
	if i == nil {
		return nil
	}

	switchBuilder := y.BuildSwitch()
	switchBuilder.AutoBreak = false

	parExpr := i.ParExpression().(*javaparser.ParExpressionContext)
	expr := parExpr.Expression()
	if expr != nil {
		switchBuilder.BuildCondition(func() ssa.Value {
			return y.VisitExpression(expr)
		})
	} else {
		recoverRange := y.SetRangeFromTerminalNode(i.SWITCH())
		y.NewError(ssa.Warn, "javaast", "switch expression is nil")
		recoverRange()
	}

	switchLabels := i.AllSwitchLabeledRule()
	caseNum := len(switchLabels)
	//得到case后面参数的value
	getCaseValue := func(i int) []ssa.Value {
		switchStmt := switchLabels[i].(*javaparser.SwitchLabeledRuleContext)
		if switchStmt.ExpressionList() != nil {
			return y.VisitExpressionList(switchStmt.ExpressionList())
		} else if switchStmt.NULL_LITERAL() != nil {
			return []ssa.Value{y.EmitConstInstNil()}
		} else if switchStmt.GuardedPattern() != nil {
			return []ssa.Value{y.EmitConstInstNil()} // todo: 处理guarded pattern
		} else {
			return nil
		}
	}

	switchBuilder.BuildCaseSize(caseNum)
	switchBuilder.SetCase(func(i int) []ssa.Value {
		return getCaseValue(i)
	})

	switchBuilder.BuildBody(func(i int) {
		switchStmt := switchLabels[i].(*javaparser.SwitchLabeledRuleContext)
		if switchRuleOutCome := switchStmt.SwitchRuleOutcome(); switchRuleOutCome != nil {
			s := switchRuleOutCome.(*javaparser.SwitchRuleOutcomeContext)
			if s.Block() != nil {
				y.VisitBlock(s.Block())
			}
			for _, stmt := range s.AllBlockStatement() {
				y.VisitBlockStatement(stmt)
			}
		}
	})

	if i.DefaultLabeledRule() != nil {
		switchBuilder.BuildDefault(func() {
			if defaultStmt := i.DefaultLabeledRule().(*javaparser.DefaultLabeledRuleContext); defaultStmt != nil {
				switchRuleOutCome := defaultStmt.SwitchRuleOutcome()
				s := switchRuleOutCome.(*javaparser.SwitchRuleOutcomeContext)
				if s.Block() != nil {
					y.VisitBlock(s.Block())
				}
				for _, stmt := range s.AllBlockStatement() {
					y.VisitBlockStatement(stmt)
				}
			}
		})
	}

	switchBuilder.Finish()
	// switch 作为expression
	if isExpression {
		// 当switch作为expression的时候需要返回ssa.Value
		// 得到blockStatement的ssa.Value
		// 因为blockStatement并不所有的语句都会返回ssa.Value
		// 而switch作为expression的时候需要返回ssa.Value
		// todo 处理yeild语句
		getBlockValue := func(stmt javaparser.IBlockContext) []ssa.Value {
			if stmt == nil {
				return nil
			}
			block := stmt.(*javaparser.BlockContext)
			if blockStmtList := block.BlockStatementList(); blockStmtList != nil {
				blockStmts := blockStmtList.(*javaparser.BlockStatementListContext)
				for _, blockStmt := range blockStmts.AllBlockStatement() {
					blockStatement := blockStmt.(*javaparser.BlockStatementContext)
					if blockStatement.Statement() != nil {
						statement := blockStatement.Statement()
						switch ret := statement.(type) {
						case *javaparser.YieldStatementContext:
							return []ssa.Value{y.VisitExpression(ret.Expression())}
						}
					}
				}
			}

			return nil
		}

		getBlockStmtValue := func(stmt javaparser.IBlockStatementContext) []ssa.Value {
			if stmt == nil {
				return nil
			}
			blockStatement := stmt.(*javaparser.BlockStatementContext)
			if blockStatement.Statement() != nil {
				statement := blockStatement.Statement()
				switch ret := statement.(type) {
				case *javaparser.ExpressionStatementContext:
					return []ssa.Value{y.VisitExpression(ret.Expression())}
				case *javaparser.SwitchArrowExpressionContext:
					return []ssa.Value{y.VisitSwitchExpression(ret.SwitchExpression(), true)}
				case *javaparser.PureSwitchStatementContext:
					return []ssa.Value{y.switchStatementExpressionValue(ret.SwitchStatement())}
				}
			}
			return nil
		}
		// 遍历case的switchRuleOutcome的block和blockStatement
		getSwitchOutcomeValue := func(i int) ssa.Value {
			var value []ssa.Value
			switchStmt := switchLabels[i].(*javaparser.SwitchLabeledRuleContext)
			if switchRuleOutCome := switchStmt.SwitchRuleOutcome(); switchRuleOutCome != nil {
				s := switchRuleOutCome.(*javaparser.SwitchRuleOutcomeContext)
				if s.Block() != nil {
					block := s.Block().(*javaparser.BlockContext)
					value = append(value, getBlockValue(block)...)

				}
				for _, blockStmt := range s.AllBlockStatement() {
					value = append(value, getBlockStmtValue(blockStmt)...)
				}
			}
			// switch 作为参数的时候只能返回一个value
			if len(value) > 1 {
				y.NewError(ssa.Warn, "javaast", "switch as expression can only return one value")
				return nil
			} else if len(value) == 1 {
				return value[0]
			}
			return y.EmitConstInstNil()
		}
		// 遍历default的switchRuleOutcome的block和blockStatement
		getDefalutOutCome := func() ssa.Value {
			var value []ssa.Value
			defaultStmt := i.DefaultLabeledRule().(*javaparser.DefaultLabeledRuleContext)
			if switchRuleOutCome := defaultStmt.SwitchRuleOutcome(); switchRuleOutCome != nil {
				s := switchRuleOutCome.(*javaparser.SwitchRuleOutcomeContext)
				if s.Block() != nil {
					block := s.Block().(*javaparser.BlockContext)
					value = append(value, getBlockValue(block)...)

				}
				for _, blockStmt := range s.AllBlockStatement() {
					value = append(value, getBlockStmtValue(blockStmt)...)
				}
			}
			if len(value) > 1 {
				y.NewError(ssa.Warn, "javaast", "switch as expression can only return one value")
				return nil
			} else if len(value) == 1 {
				return value[0]
			} else {
				return y.EmitConstInstNil()
			}
		}
		// switch参数的value
		value1 := y.VisitExpression(expr)
		for i := 0; i < caseNum; i++ {
			// case参数的value
			value2 := getCaseValue(i)
			for _, v := range value2 {
				if value1.String() == v.String() {
					return getSwitchOutcomeValue(i)
				}
			}
		}
		if i.DefaultLabeledRule() != nil {
			return getDefalutOutCome()
		} else {
			return nil
		}
	} else {
		return nil
	}

}

// A nested switch used as an arrow outcome is represented by the Java parser
// as a statement, even though its value becomes the outer switch expression's
// value. The statement was already emitted by BuildCase; recover that value
// from the selected rule without re-entering its CFG builder.
func (y *singleFileBuilder) switchStatementExpressionValue(raw javaparser.ISwitchStatementContext) ssa.Value {
	stmt, ok := raw.(*javaparser.SwitchStatementContext)
	if !ok || stmt.ParExpression() == nil {
		return y.EmitConstInstNil()
	}
	condition := y.VisitExpression(stmt.ParExpression().Expression())
	if condition == nil {
		return y.EmitConstInstNil()
	}
	for _, rawRule := range stmt.AllSwitchLabeledRule() {
		rule, ok := rawRule.(*javaparser.SwitchLabeledRuleContext)
		if !ok || rule.ExpressionList() == nil {
			continue
		}
		for _, candidate := range y.VisitExpressionList(rule.ExpressionList()) {
			if candidate != nil && condition.String() == candidate.String() {
				return y.switchRuleOutcomeExpressionValue(rule.SwitchRuleOutcome())
			}
		}
	}
	if rawDefault := stmt.DefaultLabeledRule(); rawDefault != nil {
		if defaultRule, ok := rawDefault.(*javaparser.DefaultLabeledRuleContext); ok {
			return y.switchRuleOutcomeExpressionValue(defaultRule.SwitchRuleOutcome())
		}
	}
	return y.EmitConstInstNil()
}

func (y *singleFileBuilder) switchRuleOutcomeExpressionValue(raw javaparser.ISwitchRuleOutcomeContext) ssa.Value {
	outcome, ok := raw.(*javaparser.SwitchRuleOutcomeContext)
	if !ok {
		return y.EmitConstInstNil()
	}
	for _, rawBlock := range outcome.AllBlockStatement() {
		block, ok := rawBlock.(*javaparser.BlockStatementContext)
		if !ok || block.Statement() == nil {
			continue
		}
		switch stmt := block.Statement().(type) {
		case *javaparser.ExpressionStatementContext:
			return y.VisitExpression(stmt.Expression())
		case *javaparser.SwitchArrowExpressionContext:
			return y.VisitSwitchExpression(stmt.SwitchExpression(), true)
		case *javaparser.PureSwitchStatementContext:
			return y.switchStatementExpressionValue(stmt.SwitchStatement())
		case *javaparser.YieldStatementContext:
			return y.VisitExpression(stmt.Expression())
		}
	}
	return y.EmitConstInstNil()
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

	args := []ssa.Value{obj}
	arguments := y.VisitClassCreatorRest(i.ClassCreatorRest(), class.Name)
	args = append(args, arguments...)
	// 注册过重载的类走重载解析；其余情况保持 main 的 ClassConstructor 语义。
	if len(y.constructorOverloads[class]) > 0 {
		if constructorCall := y.callJavaConstructorWithOverload(class, args, false); !utils.IsNil(constructorCall) {
			return constructorCall
		}
	}
	return y.ClassConstructor(class, args)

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
		args := []ssa.Value{obj}
		arguments := y.VisitClassCreatorRest(ret, class.Name)
		args = append(args, arguments...)
		y.clearLocalCollections()
		call := y.callJavaConstructorWithOverload(class, args, true)
		if len(arguments) == 0 && ret.(*javaparser.ClassCreatorRestContext).ClassBody() == nil && i.CreatedName() != nil {
			y.trackLocalCollection(call, i.CreatedName().GetText())
		}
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

func (y *singleFileBuilder) VisitClassCreatorRest(raw javaparser.IClassCreatorRestContext, parentName string) []ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.ClassCreatorRestContext)
	if i == nil {
		return nil
	}

	var args []ssa.Value
	if i.Arguments() != nil {
		exprList := i.Arguments().(*javaparser.ArgumentsContext).ExpressionList()
		args = y.VisitExpressionList(exprList)
	}
	if i.ClassBody() != nil {
		// 匿名类
		className := y.nextJavaAnonymousClassName(parentName)
		class := y.CreateBlueprint(className, i.ClassBody())

		parent := y.GetBluePrint(parentName)
		if parent == nil {
			parent = y.CreateBlueprint(parentName)
		}
		if parent.IsInterface() {
			class.SetKind(ssa.BlueprintInterface)
			class.AddInterfaceBlueprint(parent)
		} else if parent.IsClass() {
			class.SetKind(ssa.BlueprintClass)
			class.AddParentBlueprint(parent)
		}
		y.VisitClassBody(i.ClassBody(), class)
	}
	return args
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

	allExpr := i.AllExpression()
	if len(allExpr) == 0 {
		slice := y.EmitMakeBuildWithType(
			ssa.NewSliceType(ssa.CreateAnyType()),
			y.EmitConstInst(0),
			y.EmitConstInst(0),
		)
		if !utils.IsNil(slice) {
			slice.SetType(p)
		}
		return slice
	}

	return y.buildMultiDimensionalArray(allExpr, 0, p)
}

func (y *singleFileBuilder) getDefaultValueForType(typ ssa.Type) ssa.Value {
	if utils.IsNil(typ) {
		return y.EmitConstInstNil()
	}

	switch typ.GetTypeKind() {
	case ssa.NumberTypeKind:
		return y.EmitConstInst(0)
	case ssa.StringTypeKind:
		return y.EmitConstInst("")
	case ssa.BooleanTypeKind:
		return y.EmitConstInst(false)
	default:
		return y.EmitConstInstNil()
	}
}

func (y *singleFileBuilder) buildMultiDimensionalArray(dimExprs []javaparser.IExpressionContext, currentLevel int, arrayType ssa.Type) ssa.Value {
	if currentLevel >= len(dimExprs) {
		return nil
	}

	sizeExpr := y.VisitExpression(dimExprs[currentLevel])
	if utils.IsNil(sizeExpr) {
		sizeExpr = y.EmitConstInst(0)
	}

	isLastDim := currentLevel == len(dimExprs)-1

	if cons, ok := ssa.ToConstInst(sizeExpr); ok {
		if rawVal := cons.Const.GetRawValue(); rawVal != nil {
			size := utils.InterfaceToInt(rawVal)
			if size > 0 && size <= 1024 {
				var valueFunc func(int) ssa.Value
				if isLastDim {
					valueFunc = func(i int) ssa.Value {
						return y.getDefaultValueForType(arrayType)
					}
				} else {
					valueFunc = func(i int) ssa.Value {
						return y.buildMultiDimensionalArray(dimExprs, currentLevel+1, arrayType)
					}
				}

				slice := y.InterfaceAddFieldBuild(
					size,
					func(i int) ssa.Value { return y.EmitConstInst(i) },
					valueFunc,
				)
				if !utils.IsNil(slice) {
					slice.SetType(arrayType)
				}
				return slice
			}
		}
	}

	outerArray := y.EmitMakeBuildWithType(arrayType, sizeExpr, sizeExpr)
	if !isLastDim {
		_ = y.buildMultiDimensionalArray(dimExprs, currentLevel+1, arrayType)
	}
	return outerArray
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

	var class *ssa.Blueprint
	for _, candidate := range y.getClassNameCandidates(createdName...) {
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
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.LambdaExpressionContext)
	if i == nil {
		return nil
	}
	newFunc := y.NewFunc("")
	y.FunctionBuilder = y.PushFunction(newFunc)
	{
		y.VisitLambdaParameters(i.LambdaParameters())
		y.VisitLamdaBody(i.LambdaBody())
		y.Finish()
	}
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
			rightValTyp := value.GetType()
			rightValTypName := rightValTyp.GetFullTypeNames()
			if len(rightValTypName) != 0 && y.HaveCastType(rightValTyp) {
				newTyp := y.RemoveCastTypeFlag(rightValTyp)
				value.SetType(newTyp)
			} else {
				if typ != nil {
					newTyp := y.MergeFullTypeNameForType(typ.GetFullTypeNames(), rightValTyp)
					value.SetType(newTyp)
				}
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

	parExpr := i.ParExpression().(*javaparser.ParExpressionContext)
	SwitchBuilder := y.BuildSwitch()
	SwitchBuilder.AutoBreak = false
	var caseExpressions []javaparser.IExpressionListContext
	pruneCases := false
	if expr := parExpr.Expression(); expr != nil {
		SwitchBuilder.BuildCondition(func() ssa.Value {
			condition := y.VisitExpression(expr)
			if pruneCases {
				if selected, known := y.constantSwitchCase(condition, caseExpressions); known {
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

	switchLabels := i.AllSwitchLabeledRule()
	if len(switchLabels) > 0 || i.DefaultLabeledRule() != nil {
		getCaseValue := func(index int) []ssa.Value {
			switchStmt := switchLabels[index].(*javaparser.SwitchLabeledRuleContext)
			if switchStmt.ExpressionList() != nil {
				return y.VisitExpressionList(switchStmt.ExpressionList())
			} else if switchStmt.NULL_LITERAL() != nil {
				return []ssa.Value{y.EmitConstInstNil()}
			} else if switchStmt.GuardedPattern() != nil {
				return []ssa.Value{y.EmitConstInstNil()}
			}
			return nil
		}

		SwitchBuilder.BuildCaseSize(len(switchLabels))
		SwitchBuilder.SetCase(func(index int) []ssa.Value {
			return getCaseValue(index)
		})
		SwitchBuilder.BuildBody(func(index int) {
			switchStmt := switchLabels[index].(*javaparser.SwitchLabeledRuleContext)
			if switchRuleOutcome := switchStmt.SwitchRuleOutcome(); switchRuleOutcome != nil {
				outcome := switchRuleOutcome.(*javaparser.SwitchRuleOutcomeContext)
				if outcome.Block() != nil {
					y.VisitBlock(outcome.Block())
				}
				for _, stmt := range outcome.AllBlockStatement() {
					y.VisitBlockStatement(stmt)
				}
			}
		})
		if i.DefaultLabeledRule() != nil {
			SwitchBuilder.BuildDefault(func() {
				defaultStmt := i.DefaultLabeledRule().(*javaparser.DefaultLabeledRuleContext)
				if switchRuleOutcome := defaultStmt.SwitchRuleOutcome(); switchRuleOutcome != nil {
					outcome := switchRuleOutcome.(*javaparser.SwitchRuleOutcomeContext)
					if outcome.Block() != nil {
						y.VisitBlock(outcome.Block())
					}
					for _, stmt := range outcome.AllBlockStatement() {
						y.VisitBlockStatement(stmt)
					}
				}
			})
		}
		SwitchBuilder.Finish()
		return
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

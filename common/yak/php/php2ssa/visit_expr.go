package php2ssa

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/yaklang/yaklang/common/utils"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils/yakunquote"
	phpparser "github.com/yaklang/yaklang/common/yak/php/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (y *builder) VisitExpressionStatement(raw phpparser.IExpressionStatementContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.ExpressionStatementContext)
	if i == nil {
		return nil
	}
	va := y.VisitExpression(i.Expression())
	return va
}

func (y *builder) VisitParentheses(raw phpparser.IParenthesesContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.ParenthesesContext)
	if i == nil {
		return nil
	}

	return y.VisitExpression(i.Expression())
}

func (y *builder) VisitExpression(raw phpparser.IExpressionContext) (v ssa.Value) {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	defer func() {
		if v == nil {
			log.Errorf("VisitExpression failed: %v", raw.GetText())
		}
	}()
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	// O(1) emptiness probe: GetText() would rebuild the full subtree text and
	// turn deep expression nesting into quadratic work. A context with no
	// children is the only way GetText() can be empty.
	if raw.GetChildCount() == 0 {
		return y.EmitUndefined("")
	}
	// The grammar also accepts these keyword tokens as namespace identifiers.
	// In a standalone expression they denote PHP's built-in scalar constants.
	if token := raw.GetStart(); token != nil && token == raw.GetStop() {
		switch token.GetTokenType() {
		case phpparser.PHPParserBooleanConstant:
			return y.EmitConstInst(strings.EqualFold(token.GetText(), "true"))
		case phpparser.PHPParserNull:
			return y.EmitConstInstNil()
		}
	}

	switch ret := raw.(type) {
	case *phpparser.CloneExpressionContext:
		return y.cloneObject(y.VisitExpression(ret.Expression()))
	case *phpparser.VariableExpressionContext:
		return y.VisitRightValue(ret.FlexiVariable())
	case *phpparser.ParentExpressionContext:
		text := ret.Parent_().GetText()
		parent := y.PeekValue(text)
		if parent == nil {
			parent = y.EmitConstInstPlaceholder(text)
		}
		if parentBlueprint := y.currentParentBlueprint(); parentBlueprint != nil {
			parent.SetType(parentBlueprint)
			key := y.VisitMemberCallKey(ret.MemberCallKey())
			keyText := ssa.GetKeyString(key)
			if keyText == "" && !utils.IsNil(key) {
				keyText = key.String()
			}
			if keyText != "" {
				if y.isFunction {
					if method := y.readParentClassStaticMethod(parentBlueprint, keyText); !utils.IsNil(method) {
						return method
					}
					return y.ReadMemberCallMethod(parent, key)
				}
				if member := y.readParentClassMember(parentBlueprint, keyText); !utils.IsNil(member) {
					return member
				}
				return y.ReadMemberCallValue(parent, key)
			}
		}
		return y.EmitUndefined("parent")
	case *phpparser.DynamicStaticClassAccessExpressionContext:
		return y.VisitDynamicStaticClassExpr(ret.DynamicStaticClassExpr())
	case *phpparser.MemberCallExpressionContext:
		obj := y.VisitExpression(ret.Expression())
		key := y.VisitMemberCallKey(ret.MemberCallKey())
		return y.ReadMemberCallValue(obj, key)
	case *phpparser.KeywordNewExpressionContext:
		return y.VisitNewExpr(ret.NewExpr())
	case *phpparser.DirectFunctionCallExpressionContext:
		return y.VisitFunctionCall(ret.FunctionCall())
	case *phpparser.FullyQualifiedNamespaceExpressionContext:
		return y.VisitFullyQualifiedNamespaceExpr(ret.FullyQualifiedNamespaceExpr(), false)
	case *phpparser.IndexCallExpressionContext: // $a[1]
		obj := y.VisitExpression(ret.Expression())
		key := y.VisitIndexMemberCallKey(ret.IndexMemberCallKey())
		if key == nil {
			return obj
		}
		return y.ReadMemberCallValue(obj, key)
	case *phpparser.IndexLegacyCallExpressionContext: // $a{1}
		obj := y.VisitExpression(ret.Expression())
		key := y.VisitIndexMemberCallKey(ret.IndexMemberCallKey())
		if key == nil {
			return obj
		}
		return y.ReadMemberCallValue(obj, key)
	case *phpparser.FunctionCallExpressionContext:
		tmp := y.isFunction
		y.isFunction = true
		defer func() {
			y.isFunction = tmp
		}()
		target := y.VisitExpression(ret.Expression())
		args, ellipsis := y.VisitArguments(ret.Arguments())
		return y.emitInvocation(target, args, ellipsis, ret.Arguments())
	case *phpparser.CastExpressionContext:
		target := y.VisitExpression(ret.Expression())
		// A freshly constructed literal already has a distinct field map.
		// An object cast exposes these entries as properties; wrapping the
		// allocation in a scalar cast loses all of its key projections.
		if _, literal := ret.Expression().(*phpparser.ArrayCreationExpressionContext); literal && ret.CastOperation().ObjectType() != nil && !utils.IsNil(target) {
			// Object assignments retain identity. The original literal was an array.
			y.GetProgram().AnalysisCache.Delete(phpArrayKey(target.GetId()))
			return target
		}
		return y.EmitTypeCast(target, y.VisitCastOperation(ret.CastOperation()))
	case *phpparser.UnaryOperatorExpressionContext:
		/*
			| ('~' | '@') expression                                      # UnaryOperatorExpression
			| ('!' | '+' | '-') expression                                # UnaryOperatorExpression
		*/
		val := y.VisitExpression(ret.Expression())
		switch {
		case ret.Bang() != nil:
			return y.EmitUnOp(ssa.OpNot, val)
		case ret.Plus() != nil:
			return y.EmitUnOp(ssa.OpPlus, val)
		case ret.Minus() != nil:
			return y.EmitUnOp(ssa.OpNeg, val)
		case ret.Tilde() != nil:
			return y.EmitUnOp(ssa.OpBitwiseNot, val)
		case ret.SuppressWarnings() != nil:
			/*
				TODO:
				  var a;
				  try {
				    $a = exec expr;
				  }
			*/
			return val
		}
	case *phpparser.PrefixIncDecExpressionContext:
		return y.incrementTarget(ret.AssignableChain(), ret.FunctionCallAssignable(), ret.Inc() != nil, true)
	case *phpparser.PostfixIncDecExpressionContext:
		return y.incrementTarget(ret.AssignableChain(), ret.FunctionCallAssignable(), ret.Inc() != nil, false)
	case *phpparser.PrintExpressionContext:
		caller := y.ReadValue("print")
		args := y.VisitExpression(ret.Expression())
		callInst := y.NewCall(caller, []ssa.Value{args})
		return y.EmitCall(callInst)
	case *phpparser.ArrayCreationExpressionContext:
		container := y.freshArray()
		if expr := ret.ArrayCreation(); expr != nil && container != nil {
			y.visitArrayItems(expr.ArrayItemList(), container)
		}
		return container
	case *phpparser.ScalarExpressionContext: // constant / string / label / php literal
		if i := ret.Constant(); i != nil {
			return y.VisitConstant(i)
		} else if i := ret.String_(); i != nil {
			return y.VisitString_(i)
		} else if ret.Label() != nil {
			return y.EmitConstInst(ret.Label().GetText())
		} else {
			log.Warnf("PHP Scalar Expr Failed: %s", ret.GetText())
		}
	case *phpparser.BackQuoteStringExpressionContext:
		r := ret.GetText()
		if len(r) >= 2 {
			r = r[1 : len(r)-1]
		}
		return y.EmitConstInst(r)
	case *phpparser.ParenthesisExpressionContext:
		return y.VisitExpression(ret.Expression())
	case *phpparser.SpecialWordExpressionContext:
		if items := ret.AssignmentList(); items != nil {
			source := y.VisitExpression(ret.Expression())
			y.unpackArray(source, items.GetChildren())
			return source
		}
		if expr := ret.YieldExpression(); expr != nil {
			return y.VisitYieldExpression(expr)
		}
		if ret.Throw() != nil {
			y.VisitExpression(ret.Expression())
		}
		return y.EmitConstInstNil()
	case *phpparser.IncludeExpressionContext:
		if ret.Expression() != nil {
			value := y.VisitExpression(ret.Expression())
			y.AddIncludePath(value.String())
			return y.EmitConstInst(true)
		}
		return y.VisitIncludeExpression(ret.Include())
	case *phpparser.LambdaFunctionExpressionContext:
		return y.VisitLambdaFunctionExpr(ret.LambdaFunctionExpr())
	case *phpparser.MatchExpressionContext:
		return y.visitMatch(ret.MatchExpr())
	case *phpparser.ArithmeticExpressionContext:
		exprs := ret.AllExpression()
		if len(exprs) == 0 {
			log.Error("Arithmetic Expression need 2 ops")
		}
		op1 := y.VisitExpression(ret.Expression(0))
		op2 := y.VisitExpression(ret.Expression(1))
		var o ssa.BinaryOpcode
		opStr := ret.GetOp().GetText()
		switch opStr {
		case "**":
			o = ssa.OpPow
		case "+":
			o = ssa.OpAdd
		case "-":
			o = ssa.OpSub
		case "*":
			o = ssa.OpMul
		case "/":
			o = ssa.OpDiv
		case "%":
			o = ssa.OpMod
		case ".":
			return y.EmitBinOp(ssa.OpAdd, y.phpStringPart(op1), y.phpStringPart(op2))
		default:
			log.Errorf("unexpected op: %v", opStr)
			return y.EmitUndefined("")
		}
		return y.EmitBinOp(o, op1, op2)
	case *phpparser.InstanceOfExpressionContext:
		// instanceof
		instace := y.ReadValue("instanceOf")
		expression := y.VisitExpression(ret.Expression(0))
		visitExpression := y.VisitExpression(ret.Expression(1))
		call := y.NewCall(instace, []ssa.Value{expression, visitExpression})
		return y.EmitCall(call)
	case *phpparser.ComparisonExpressionContext:
		switch ret.GetOp().GetText() {
		case "<<":
			return y.EmitBinOp(ssa.OpShl, y.VisitExpression(ret.Expression(0)), y.VisitExpression(ret.Expression(1)))
		case ">>":
			return y.EmitBinOp(ssa.OpShr, y.VisitExpression(ret.Expression(0)), y.VisitExpression(ret.Expression(1)))
		case "<":
			return y.EmitBinOp(ssa.OpLt, y.VisitExpression(ret.Expression(0)), y.VisitExpression(ret.Expression(1)))
		case ">":
			return y.EmitBinOp(ssa.OpGt, y.VisitExpression(ret.Expression(0)), y.VisitExpression(ret.Expression(1)))
		case "<=":
			return y.EmitBinOp(ssa.OpLtEq, y.VisitExpression(ret.Expression(0)), y.VisitExpression(ret.Expression(1)))
		case ">=":
			return y.EmitBinOp(ssa.OpGtEq, y.VisitExpression(ret.Expression(0)), y.VisitExpression(ret.Expression(1)))
		case "==":
			return y.EmitBinOp(ssa.OpEq, y.VisitExpression(ret.Expression(0)), y.VisitExpression(ret.Expression(1)))
		case "===":
			return y.EmitBinOp(ssa.OpEq, y.VisitExpression(ret.Expression(0)), y.VisitExpression(ret.Expression(1)))
		case "!=":
			return y.EmitBinOp(ssa.OpNotEq, y.VisitExpression(ret.Expression(0)), y.VisitExpression(ret.Expression(1)))
		case "<>", "!==":
			return y.EmitBinOp(ssa.OpNotEq, y.VisitExpression(ret.Expression(0)), y.VisitExpression(ret.Expression(1)))
		default:
			log.Errorf("unhandled comparison expression: %v", ret.GetText())
		}
		return y.EmitConstInstNil()
	case *phpparser.BitwiseExpressionContext:
		switch ret.GetOp().GetText() {
		case "&&", "||":
			return y.logicalExpression(ret.Expression(0), ret.Expression(1), ret.GetOp().GetText() == "&&")
		case "|":
			return y.EmitBinOp(ssa.OpOr, y.VisitExpression(ret.Expression(0)), y.VisitExpression(ret.Expression(1)))
		case "^":
			return y.EmitBinOp(ssa.OpXor, y.VisitExpression(ret.Expression(0)), y.VisitExpression(ret.Expression(1)))
		case "&":
			return y.EmitBinOp(ssa.OpAnd, y.VisitExpression(ret.Expression(0)), y.VisitExpression(ret.Expression(1)))
		default:
			return y.EmitConstInstNil()
		}
	case *phpparser.ConditionalExpressionContext:
		/*
			<?php

			$a=$_GET[1] ?:"aa";
			$a = $_GET[1]? "1": "2";
		*/
		var guard, thenValue, elseValue ssa.Value
		variableName := ssa.TernaryExpressionVariable
		variable := y.CreateVariable(variableName)
		y.AssignVariable(variable, y.EmitUndefined(variableName))
		y.CreateIfBuilder().SetCondition(func() ssa.Value {
			guard = y.VisitExpression(ret.Expression(0))
			return guard
		}, func() {
			if len(ret.AllExpression()) == 2 {
				thenValue = guard
				y.AssignVariable(y.CreateVariable(variableName), guard)
			} else {
				thenValue = y.VisitExpression(ret.Expression(1))
				y.AssignVariable(y.CreateVariable(variableName), thenValue)
			}
		}).SetElse(func() {
			if len(ret.AllExpression()) == 2 {
				elseValue = y.VisitExpression(ret.Expression(1))
				y.AssignVariable(y.CreateVariable(variableName), elseValue)
			} else {
				elseValue = y.VisitExpression(ret.Expression(2))
				y.AssignVariable(y.CreateVariable(variableName), elseValue)
			}
		}).Build()
		if truth, ok := ssa.ConstantBoolean(guard); ok {
			if truth {
				return thenValue
			}
			return elseValue
		}
		return y.ReadValue(variableName)
	case *phpparser.NullCoalescingExpressionContext:
		name := y.nextPHPStableName("null_coalescing")
		variable := y.CreateVariable(name)
		y.AssignVariable(variable, y.VisitExpression(ret.Expression(0)))
		y.CreateIfBuilder().SetCondition(func() ssa.Value {
			return y.VisitExpression(ret.Expression(1))
		}, func() {
			y.AssignVariable(y.CreateVariable(name), y.VisitExpression(ret.Expression(1)))
		}).Build()
		return y.ReadValue(name)
	case *phpparser.DefinedOrScanDefinedExpressionContext:
		return y.VisitDefineExpr(ret.DefineExpr())
	case *phpparser.SpaceshipExpressionContext:
		left := y.VisitExpression(ret.Expression(0))
		right := y.VisitExpression(ret.Expression(1))
		variableName := ssa.SpaceshipExpressionVariable
		y.AssignVariable(y.CreateVariable(variableName), y.EmitUndefined(variableName))
		y.CreateIfBuilder().SetCondition(func() ssa.Value {
			return y.EmitBinOp(ssa.OpEq, left, right)
		}, func() {
			y.AssignVariable(y.CreateVariable(variableName), y.EmitConstInst(0))
		}).SetElse(func() {
			y.CreateIfBuilder().SetCondition(func() ssa.Value {
				return y.EmitBinOp(ssa.OpLt, left, right)
			}, func() {
				y.AssignVariable(y.CreateVariable(variableName), y.EmitConstInst(-1))
			}).SetElse(func() {
				y.AssignVariable(y.CreateVariable(variableName), y.EmitConstInst(1))
			}).Build()
		}).Build()
		return y.ReadValue(variableName)
	case *phpparser.ArrayCreationUnpackExpressionContext:
		source := y.VisitExpression(ret.Expression())
		if left := ret.LeftArrayCreation(); left != nil {
			if items := left.ArrayDestructuring(); items != nil {
				y.unpackArray(source, items.GetChildren())
			} else if items := left.ArrayItemList(); items != nil {
				y.unpackArray(source, items.GetChildren())
			}
		}
		return source
	case *phpparser.FunctionCallAssignableReferenceAssignmentExpressionContext:
		variable := y.VisitFunctionCallAssignableLeft(ret.FunctionCallAssignable())
		rightValue, cell := y.referenceExpression(ret.Expression())
		y.assignReference(variable, rightValue, cell)
		return rightValue
	case *phpparser.FunctionCallAssignableAssignmentExpressionContext:
		variable := y.VisitFunctionCallAssignableLeft(ret.FunctionCallAssignable())
		rightValue := y.VisitExpression(ret.Expression())
		rightValue = y.reduceAssignCalcExpression(ret.AssignmentOperator().GetText(), variable, rightValue)
		rightValue = y.assignExpression(variable, ret.Expression(), ret.AssignmentOperator().GetText(), rightValue)
		return rightValue
	case *phpparser.ReferenceAssignmentExpressionContext:
		rightValue, cell := y.referenceExpression(ret.Expression())
		if chain := ret.AssignableChain(); chain != nil {
			if name, ok := y.getSimpleFlexiVariableRawName(chain.FlexiVariable()); ok {
				y.bindName(name, cell)
				y.assignReference(y.CreateVariable(y.resolveReferenceAlias(name)), rightValue, cell)
				return rightValue
			}
		}
		variable := y.VisitAssignableChainLeft(ret.AssignableChain())
		y.assignReference(variable, rightValue, cell)
		y.syncStaticClassMemberAssignment(ret.AssignableChain(), rightValue)
		return rightValue
	case *phpparser.OrdinaryAssignmentExpressionContext:
		variable := y.VisitAssignableChainLeft(ret.AssignableChain())
		rightValue := y.VisitExpression(ret.Expression())
		rightValue = y.reduceAssignCalcExpression(ret.AssignmentOperator().GetText(), variable, rightValue)
		rightValue = y.assignExpression(variable, ret.Expression(), ret.AssignmentOperator().GetText(), rightValue)
		y.syncStaticClassMemberAssignment(ret.AssignableChain(), rightValue)
		return rightValue

	case *phpparser.LogicalExpressionContext:
		if ret.LogicalXor() != nil {
			left := y.logicalOperand(ret.Expression(0))
			right := y.logicalOperand(ret.Expression(1))
			return y.EmitBinOp(ssa.OpNotEq, left, right)
		}
		return y.logicalExpression(ret.Expression(0), ret.Expression(1), ret.LogicalAnd() != nil)
	case *phpparser.ShortQualifiedNameExpressionContext:
		if v := y.magicPath(ret.Identifier().GetText()); v != nil {
			return v
		}
		// 因为涉及到函数，先peek如果没有读取到说明是一个常量 （define定义的常量会出现问题）
		var unquote string
		_unquote, err := yakunquote.Unquote(ret.Identifier().GetText())
		if err != nil {
			unquote = ret.Identifier().GetText()
		} else {
			unquote = _unquote
		}
		valName := y.VisitIdentifier(ret.Identifier())
		if !y.isFunction {
			readConst, ok := y.ReadConst(unquote)
			if ok {
				return readConst
			}
		}
		if value := y.PeekValue(valName); !utils.IsNil(value) {
			if function, b := ssa.ToFunction(value); b {
				function.Build()
			}
			if printType, b := ssa.ToBluePrintType(value.GetType()); b {
				printType.Build()
			}
			return value
		}
		if funcx, ok := y.GetFunc(valName, ""); ok {
			return funcx
		}
		if !y.isFunction {

			if s, ok := y.ReadConst(unquote); ok {
				return s
			}
		} else {
			if value := y.PeekValue(valName); !utils.IsNil(value) {
				if function, b := ssa.ToFunction(value); b {
					function.Build()
				}
				if printType, b := ssa.ToBluePrintType(value.GetType()); b {
					printType.Build()
				}
				return value
			}
			if funcx, ok := y.GetFunc(valName, ""); ok {
				return funcx
			}
		}
		undefined := y.EmitUndefined(valName)
		y.AssignVariable(y.CreateVariable(valName), undefined)
		return undefined

	case *phpparser.StaticClassAccessExpressionContext:
		if expr := y.VisitStaticClassExpr(ret.StaticClassExpr()); utils.IsNil(expr) {
			return y.EmitUndefined(ret.GetText())
		} else {
			return expr
		}
	}
	log.Errorf("-------------unhandled expression: %v(%T)", raw.GetText(), raw)
	log.Errorf("-------------unhandled expression: %v(%T)", raw.GetText(), raw)
	log.Errorf("-------------unhandled expression: %v(%T)", raw.GetText(), raw)
	log.Errorf("-------------unhandled expression: %v(%T)", raw.GetText(), raw)
	return y.EmitConstInstNil()
}

func (y *builder) syncStaticClassMemberAssignment(raw phpparser.IAssignableChainContext, value ssa.Value) {
	if y == nil || raw == nil || utils.IsNil(value) {
		return
	}
	ctx, _ := raw.(*phpparser.AssignableChainContext)
	if ctx == nil || ctx.StaticClassExprVariableMember() == nil {
		return
	}
	blueprint, key := y.VisitStaticClassExprVariableMember(ctx.StaticClassExprVariableMember())
	if blueprint == nil || key == "" {
		return
	}
	value.SetVerboseName(fmt.Sprintf("%s.%s", blueprint.Name, key))
	blueprint.RegisterStaticMember(key, value)
}

func (y *builder) VisitChainList(raw phpparser.IChainListContext) []ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.ChainListContext)
	if i == nil {
		return nil
	}
	var tmpValue []ssa.Value
	for _, chain := range i.AllChain() {
		tmpValue = append(tmpValue, y.VisitChain(chain))
	}
	return tmpValue
}

func (y *builder) VisitChainLeft(raw phpparser.IChainContext) *ssa.Variable {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.ChainContext)
	if i == nil {
		return nil
	}
	if i.FlexiVariable() != nil {
		return y.VisitLeftVariable(i.FlexiVariable())
	}
	member, s := y.VisitStaticClassExprVariableMember(i.StaticClassExprVariableMember())
	if member == nil {
		return y.CreateVariable(raw.GetText())
	}
	return y.GetStaticMember(member, s)
}

func (y *builder) VisitChain(raw phpparser.IChainContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.ChainContext)
	if i == nil {
		return nil
	}
	if i.FlexiVariable() != nil {
		return y.VisitRightValue(i.FlexiVariable())
	}
	member, key := y.VisitStaticClassExprVariableMember(i.StaticClassExprVariableMember())
	if member != nil {
		if staticMember := member.GetStaticMember(key); !utils.IsNil(staticMember) {
			return staticMember
		}
		variable := y.GetStaticMember(member, key)
		if value := y.PeekValueByVariable(variable); !utils.IsNil(value) {
			return value
		}
	}
	return y.EmitUndefined(key)
}

func (y *builder) visitStaticClassExprVariableMemberValue(raw phpparser.IStaticClassExprVariableMemberContext) ssa.Value {
	member, key := y.VisitStaticClassExprVariableMember(raw)
	if member != nil {
		if staticMember := member.GetStaticMember(key); !utils.IsNil(staticMember) {
			return staticMember
		}
		variable := y.GetStaticMember(member, key)
		if value := y.PeekValueByVariable(variable); !utils.IsNil(value) {
			return value
		}
	}
	return y.EmitUndefined(raw.GetText())
}

func (y *builder) VisitAssignableChainLeft(raw phpparser.IAssignableChainContext) *ssa.Variable {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.AssignableChainContext)
	if i == nil {
		return nil
	}
	if i.FlexiVariable() != nil {
		return y.VisitLeftVariable(i.FlexiVariable())
	}
	if i.StaticClassExprVariableMember() != nil {
		member, s := y.VisitStaticClassExprVariableMember(i.StaticClassExprVariableMember())
		if member == nil {
			return y.CreateVariable(raw.GetText())
		}
		return y.GetStaticMember(member, s)
	}

	origin := y.VisitAssignableChainOrigin(i.AssignableChainOrigin())
	accesses := i.AllAssignableChainAccess()
	for idx, access := range accesses {
		if idx == len(accesses)-1 {
			return y.visitAssignableChainAccessLeft(origin, access)
		}
		origin = y.visitAssignableChainAccessValue(origin, access)
	}
	return nil
}

func (y *builder) VisitAssignableChain(raw phpparser.IAssignableChainContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.AssignableChainContext)
	if i == nil {
		return nil
	}
	if i.FlexiVariable() != nil {
		return y.VisitRightValue(i.FlexiVariable())
	}
	if i.StaticClassExprVariableMember() != nil {
		return y.visitStaticClassExprVariableMemberValue(i.StaticClassExprVariableMember())
	}

	origin := y.VisitAssignableChainOrigin(i.AssignableChainOrigin())
	for _, access := range i.AllAssignableChainAccess() {
		origin = y.visitAssignableChainAccessValue(origin, access)
	}
	return origin
}

func (y *builder) VisitAssignableChainOrigin(raw phpparser.IAssignableChainOriginContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.AssignableChainOriginContext)
	if i == nil {
		return nil
	}
	if ret := i.StaticMethodCall(); ret != nil {
		return y.VisitStaticMethodCall(ret)
	} else if ret := i.StaticClassExprVariableMember(); ret != nil {
		return y.visitStaticClassExprVariableMemberValue(ret)
	} else if ret := i.Parentheses(); ret != nil {
		return y.VisitParentheses(ret)
	}
	log.Errorf("BUG: unknown assignable chain origin: %v", i.GetText())
	return y.EmitUndefined(i.GetText())
}

func (y *builder) VisitStaticMethodCall(raw phpparser.IStaticMethodCallContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.StaticMethodCallContext)
	if i == nil {
		return nil
	}

	target := y.VisitClassConstant(i.ClassConstant())
	return y.visitCallChain(target, i.ActualArguments(), "")
}

func (y *builder) VisitFunctionCallAssignableLeft(raw phpparser.IFunctionCallAssignableContext) *ssa.Variable {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.FunctionCallAssignableContext)
	if i == nil {
		return nil
	}

	origin := y.VisitFunctionCall(i.FunctionCall())
	accesses := i.AllFunctionCallAssignableAccess()
	for idx, access := range accesses {
		if idx == len(accesses)-1 {
			return y.visitFunctionCallAssignableAccessLeft(origin, access)
		}
		origin = y.visitFunctionCallAssignableAccessValue(origin, access)
	}
	return nil
}

func (y *builder) VisitDynamicStaticClassExpr(raw phpparser.IDynamicStaticClassExprContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.DynamicStaticClassExprContext)
	if i == nil {
		return y.EmitUndefined("")
	}

	target := y.VisitDynamicStaticReceiver(i.DynamicStaticReceiver())

	var blueprint *ssa.Blueprint
	if target != nil {
		if bp, ok := ssa.ToBluePrintType(target.GetType()); ok {
			blueprint = bp
		} else if bp := y.GetBluePrint(target.String()); bp != nil {
			blueprint = bp
		}
	}
	if blueprint != nil {
		blueprint.Build()
	}

	if keyCtx := i.MemberCallKey(); keyCtx != nil {
		key := y.VisitMemberCallKey(keyCtx)
		if blueprint != nil {
			if method := blueprint.GetStaticMethod(key.String()); !utils.IsNil(method) {
				return method
			}
			if member := blueprint.GetStaticMember(key.String()); !utils.IsNil(member) {
				return member
			}
			if member := blueprint.GetConstMember(key.String()); !utils.IsNil(member) {
				return member
			}
			member := y.GetStaticMember(blueprint, key.String())
			if value := y.PeekValueByVariable(member); !utils.IsNil(value) {
				return value
			}
			undefined := y.EmitUndefined(key.String())
			blueprint.RegisterStaticMember(key.String(), undefined)
			return undefined
		}
		return y.EmitUndefined(i.GetText())
	}

	if varCtx := i.Variable(); varCtx != nil {
		key := yakunquote.TryUnquote(varCtx.GetText())
		if strings.HasPrefix(key, "$") {
			key = key[1:]
		}
		if blueprint != nil {
			if member := blueprint.GetStaticMember(key); !utils.IsNil(member) {
				return member
			}
			variable := y.GetStaticMember(blueprint, key)
			if value := y.PeekValueByVariable(variable); !utils.IsNil(value) {
				return value
			}
		}
		return y.EmitUndefined(i.GetText())
	}

	return y.EmitUndefined(i.GetText())
}

func (y *builder) VisitDynamicStaticReceiver(raw phpparser.IDynamicStaticReceiverContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.DynamicStaticReceiverContext)
	if i == nil {
		return nil
	}

	if staticExpr := i.StaticClassExpr(); staticExpr != nil {
		return y.VisitStaticClassExpr(staticExpr)
	}

	var origin ssa.Value
	if base := i.DynamicStaticReceiverBase(); base != nil {
		baseCtx, _ := base.(*phpparser.DynamicStaticReceiverBaseContext)
		if baseCtx == nil {
			return nil
		}
		switch {
		case baseCtx.FunctionCall() != nil:
			origin = y.VisitFunctionCall(baseCtx.FunctionCall())
		case baseCtx.Parentheses() != nil:
			origin = y.VisitParentheses(baseCtx.Parentheses())
		case baseCtx.FlexiVariable() != nil:
			origin = y.VisitRightValue(baseCtx.FlexiVariable())
		}
	}

	for _, access := range i.AllDynamicStaticReceiverAccess() {
		origin = y.visitDynamicStaticReceiverAccessValue(origin, access)
	}

	return origin
}

func (y *builder) visitDynamicStaticReceiverAccessValue(origin ssa.Value, raw phpparser.IDynamicStaticReceiverAccessContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return origin
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.DynamicStaticReceiverAccessContext)
	if i == nil {
		return origin
	}

	if square := i.SquareCurlyExpression(); square != nil {
		key := y.VisitSquareCurlyExpression(square)
		if key == nil {
			return origin
		}
		return y.ReadMemberCallValue(origin, key)
	}

	key := y.VisitMemberCallKey(i.MemberCallKey())
	if i.Arguments() == nil {
		return y.ReadMemberCallValue(origin, key)
	}

	method := y.ReadMemberCallMethod(origin, key)
	args, ellipsis := y.VisitArguments(i.Arguments())
	call := y.NewCall(method, args)
	call.IsEllipsis = ellipsis
	result := y.EmitCall(call)
	y.materializeReturnClone(result)
	return result
}

func (y *builder) visitFunctionCallAssignableAccessValue(origin ssa.Value, raw phpparser.IFunctionCallAssignableAccessContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return origin
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.FunctionCallAssignableAccessContext)
	if i == nil {
		return origin
	}

	if member := i.MemberAccess(); member != nil {
		return y.VisitMemberAccess(origin, member)
	}
	if square := i.SquareCurlyExpression(); square != nil {
		key := y.VisitSquareCurlyExpression(square)
		if key == nil {
			return origin
		}
		return y.ReadMemberCallValue(origin, key)
	}
	return origin
}

func (y *builder) visitFunctionCallAssignableAccessLeft(origin ssa.Value, raw phpparser.IFunctionCallAssignableAccessContext) *ssa.Variable {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.FunctionCallAssignableAccessContext)
	if i == nil {
		return nil
	}

	if member := i.MemberAccess(); member != nil {
		ctx, _ := member.(*phpparser.MemberAccessContext)
		if ctx == nil {
			return nil
		}
		if ctx.ActualArguments() != nil {
			log.Errorf("unsupported function-call lvalue member call: %s", ctx.GetText())
			return nil
		}
		return y.CreateMemberCallVariable(origin, y.VisitKeyedFieldName(ctx.KeyedFieldName()))
	}

	if square := i.SquareCurlyExpression(); square != nil {
		var key ssa.Value
		ctx, _ := square.(*phpparser.SquareCurlyExpressionContext)
		if ctx != nil && ctx.Expression() != nil {
			key = y.VisitExpression(ctx.Expression())
		}
		if key == nil {
			key = y.EmitConstInstPlaceholder(fmt.Sprintf("append_%s", uuid.NewString()))
		}
		return y.CreateMemberCallVariable(origin, key)
	}

	return nil
}

func (y *builder) visitAssignableChainAccessValue(origin ssa.Value, raw phpparser.IAssignableChainAccessContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return origin
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.AssignableChainAccessContext)
	if i == nil {
		return origin
	}
	if member := i.MemberAccess(); member != nil {
		return y.VisitMemberAccess(origin, member)
	}
	if square := i.SquareCurlyExpression(); square != nil {
		key := y.VisitSquareCurlyExpression(square)
		if key == nil {
			return origin
		}
		return y.ReadMemberCallValue(origin, key)
	}
	return origin
}

func (y *builder) visitAssignableChainAccessLeft(origin ssa.Value, raw phpparser.IAssignableChainAccessContext) *ssa.Variable {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.AssignableChainAccessContext)
	if i == nil {
		return nil
	}
	if member := i.MemberAccess(); member != nil {
		ctx, _ := member.(*phpparser.MemberAccessContext)
		if ctx == nil {
			return nil
		}
		if ctx.ActualArguments() != nil {
			log.Errorf("unsupported chain lvalue member call: %s", ctx.GetText())
			return nil
		}
		return y.CreateMemberCallVariable(origin, y.VisitKeyedFieldName(ctx.KeyedFieldName()))
	}
	if square := i.SquareCurlyExpression(); square != nil {
		var key ssa.Value
		ctx, _ := square.(*phpparser.SquareCurlyExpressionContext)
		if ctx != nil && ctx.Expression() != nil {
			key = y.VisitExpression(ctx.Expression())
		}
		if key == nil {
			key = y.EmitConstInstPlaceholder(fmt.Sprintf("append_%s", uuid.NewString()))
		}
		return y.CreateMemberCallVariable(origin, key)
	}
	return nil
}

func (y *builder) VisitMemberAccess(origin ssa.Value, raw phpparser.IMemberAccessContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.MemberAccessContext)
	if i == nil {
		return nil
	}

	fieldName := y.VisitKeyedFieldName(i.KeyedFieldName())
	origin = y.ReadOrCreateMemberCallVariable(origin, fieldName)
	if i.ActualArguments() != nil {
		return y.visitCallChain(origin, i.ActualArguments(), "")
	}

	return origin
}

func (y *builder) VisitKeyedFieldName(raw phpparser.IKeyedFieldNameContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i := raw.(*phpparser.KeyedFieldNameContext)

	if i.KeyedSimpleFieldName() != nil {
		return y.VisitKeyedSimpleFieldName(i.KeyedSimpleFieldName())
	} else if i.KeyedVariable() != nil {
		return y.VisitKeyedVariable(i.KeyedVariable())
	}
	return y.EmitUndefined(raw.GetText())
}

func (y *builder) VisitKeyedVariable(raw phpparser.IKeyedVariableContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.KeyedVariableContext)
	if i == nil {
		return nil
	}

	dollarCount := len(i.AllDollar())
	var varMain ssa.Value
	if i.VarName() != nil {
		// ($*)$a
		//// {} as index [] as sliceCall
		varMain = y.ReadValue(i.VarName().GetText())
		if utils.IsNil(varMain) {
			varMain = y.EmitUndefined(i.VarName().GetText())
		}
		if dollarCount > 0 {
			for j := 0; j < dollarCount; j++ {
				name := yakunquote.TryUnquote(strings.TrimPrefix(varMain.String(), "$"))
				next := y.ReadValue("$" + name)
				if utils.IsNil(next) {
					next = y.ReadValue(name)
				}
				if utils.IsNil(next) {
					next = y.EmitUndefined(name)
				}
				varMain = next
			}
		}

	} else {
		// {} as name [] as sliceCall
		varMain = y.VisitExpression(i.Expression())
	}

	for _, a := range i.AllSquareCurlyExpression() {
		v := y.VisitSquareCurlyExpression(a)
		if v != nil {
			varMain = y.ReadOrCreateMemberCallVariable(varMain, v)
		}
	}

	return varMain
}

func (y *builder) VisitKeyedSimpleFieldName(raw phpparser.IKeyedSimpleFieldNameContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.KeyedSimpleFieldNameContext)
	if i == nil {
		return nil
	}

	var val ssa.Value
	if i.Identifier() != nil {
		val = y.EmitConstInstPlaceholder(y.VisitIdentifier(i.Identifier()))
	} else if kw := i.MemberKeyword(); kw != nil {
		val = y.EmitConstInstPlaceholder(kw.GetText())
	} else if i.Expression() != nil {
		val = y.VisitExpression(i.Expression())
	} else {
		val = y.EmitEmptyContainer()
	}

	for _, sce := range i.AllSquareCurlyExpression() {
		v := y.VisitSquareCurlyExpression(sce)
		if v != nil {
			val = y.ReadOrCreateMemberCallVariable(val, v)
		}
	}

	return val
}

func (y *builder) VisitSquareCurlyExpression(raw phpparser.ISquareCurlyExpressionContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.SquareCurlyExpressionContext)
	if i == nil {
		return nil
	}

	if i.OpenSquareBracket() != nil {
		if i.Expression() != nil {
			return y.VisitExpression(i.Expression())
		} else {
			/*
				$a = array("apple", "banana");
				$a[] = "cherry";

				// 现在，$a 包含 "apple", "banana", "cherry"
			*/
			// call len
			log.Errorf("UNIMPLEMTED SquareCurlyExpressionContext like a[] = ...: %v", raw.GetText())
			log.Errorf("UNIMPLEMTED SquareCurlyExpressionContext like a[] = ...: %v", raw.GetText())
			log.Errorf("UNIMPLEMTED SquareCurlyExpressionContext like a[] = ...: %v", raw.GetText())
			log.Errorf("UNIMPLEMTED SquareCurlyExpressionContext like a[] = ...: %v", raw.GetText())
			log.Error("PHP $a[...] call empty")
			return y.EmitUndefined("$var[]")
		}
	} else {
		return y.VisitExpression(i.Expression())
	}
}

func (y *builder) VisitFunctionCall(raw phpparser.IFunctionCallContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.FunctionCallContext)
	if i == nil {
		return nil
	}

	var name string
	if ctx := i.FunctionCallName(); ctx != nil {
		name = strings.ToLower(strings.TrimSpace(ctx.GetText()))
	}
	v := y.VisitFunctionCallName(i.FunctionCallName())
	if utils.IsNil(v) {
		v = y.EmitUndefined(i.GetText())
	}
	return y.visitCallChain(v, i.ActualArguments(), name)
}
func (y *builder) emitInvocation(v ssa.Value, args []ssa.Value, ellipsis bool, raw phpparser.IArgumentsContext) ssa.Value {
	var c *ssa.Call
	if utils.IsNil(v) {
		return nil
	}
	if fn := y.stringCallable(v); fn != nil {
		v = fn
	}
	if fn, ok := ssa.ToFunction(v); ok && !ellipsis {
		args = y.orderNamedArguments(fn, 0, raw, args)
		y.copyArrayArguments(fn, args)
	}
	unresolvedCall := v.GetOpcode() == ssa.SSAOpcodeUndefined
	if _, exit := y.GetProgram().ExternInstance[strings.ToLower(v.String())]; exit {
		unresolvedCall = false
		c = y.NewCall(y.EmitConstInstPlaceholder(strings.ToLower(v.String())), args)
	} else {
		c = y.NewCall(v, args)
	}
	c.IsEllipsis = ellipsis

	if unresolvedCall {
		seen := make(map[int64]struct{})
		var addMaskSource func(ssa.Value, int)
		addMaskSource = func(value ssa.Value, depth int) {
			if utils.IsNil(value) {
				return
			}
			id := value.GetId()
			if id > 0 {
				if _, ok := seen[id]; ok {
					return
				}
				seen[id] = struct{}{}
			}
			c.AddMask(value)
			if depth <= 0 {
				return
			}
			for _, subValue := range value.GetValues() {
				addMaskSource(subValue, depth-1)
			}
		}
		for _, arg := range args {
			addMaskSource(arg, 2)
		}
	}
	result := y.EmitCall(c)
	if fn, ok := ssa.ToFunction(v); ok && !ellipsis && result != nil {
		y.bindStringCallbacks(result, fn, args)
		y.applyArrayCall(result, fn, args)
	}
	y.materializeReturnClone(result)
	return result
}

func (y *builder) VisitFunctionCallName(raw phpparser.IFunctionCallNameContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.FunctionCallNameContext)
	if i == nil {
		return nil
	}

	if ret := i.QualifiedNamespaceName(); ret != nil {
		rawName := strings.TrimSpace(ret.GetText())
		if funcx := y.lookupNamedFunction(rawName, false); funcx != nil {
			return funcx
		}
		if funcx, ok := y.GetFunc(rawName, ""); ok {
			return funcx
		}
		name, s := y.VisitQualifiedNamespaceName(ret)
		pkg := strings.Join(name, ".")
		if funcx, ok := y.GetFunc(s, pkg); ok {
			return funcx
		}
		if pkg != "" {
			if lib, _ := y.GetProgram().GetLibrary(pkg); lib != nil {
				if funcx := lib.GetFunction(s, pkg); !utils.IsNil(funcx) {
					return funcx
				}
				_ = y.GetProgram().ImportValueFromLib(lib, s)
				if value, ok := y.GetProgram().ReadImportValueWithPkg(pkg, s); ok && !utils.IsNil(value) {
					return value
				}
			}
		}
		if value := y.ReadValue(rawName); !utils.IsNil(value) {
			return value
		}
	} else if ret := i.ChainBase(); ret != nil {
		return y.VisitChainBase(ret)
	} else if ret := i.ClassConstant(); ret != nil {
		if ctx, ok := ret.(*phpparser.ClassConstantContext); ok && ctx.Parent_() != nil {
			key := ""
			switch {
			case ctx.Identifier() != nil:
				key = ctx.Identifier().GetText()
			case ctx.Constructor() != nil:
				key = ctx.Constructor().GetText()
			case ctx.Get() != nil:
				key = ctx.Get().GetText()
			case ctx.Set() != nil:
				key = ctx.Set().GetText()
			}
			if key != "" {
				parent := y.EmitConstInstPlaceholder("parent")
				if bp := y.currentParentBlueprint(); bp != nil {
					parent.SetType(bp)
					if method := y.readParentClassStaticMethod(bp, key); !utils.IsNil(method) {
						return method
					}
				}
				return y.ReadMemberCallMethod(parent, y.EmitConstInstPlaceholder(key))
			}
		}
		return y.VisitClassConstant(ret)
	} else if ret := i.Parentheses(); ret != nil {
		return y.VisitParentheses(ret)
	} else if ret := i.Label(); ret != nil {
		return y.ReadValue(i.Label().GetText())
	}
	log.Errorf("BUG: unknown function call name: %v", i.GetText())
	return nil
}

func (y *builder) VisitChainOrigin(raw phpparser.IChainOriginContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.ChainOriginContext)
	if i == nil {
		return nil
	}

	if ret := i.NewExpr(); ret != nil {
		return y.VisitNewExpr(ret)
	} else if ret := i.FunctionCall(); ret != nil {
		return y.VisitFunctionCall(ret)
	} else if ret := i.ChainBase(); ret != nil {
		return y.VisitChainBase(ret)
	} else {
		log.Errorf("BUG: unknown chain origin: %v", i.GetText())
	}

	return y.EmitUndefined(i.GetText())
}

func (y *builder) VisitChainBase(raw phpparser.IChainBaseContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.ChainBaseContext)
	if i == nil {
		return nil
	}
	if ret := i.QualifiedStaticTypeRef(); ret != nil {
		log.Error(`QualifiedStaticTypeRef unfinished`)
		log.Error(`QualifiedStaticTypeRef unfinished`)
		log.Error(`QualifiedStaticTypeRef unfinished`)
	} else {
		var ret ssa.Value
		for _, i := range i.AllKeyedVariable() {
			if ret == nil {
				ret = y.VisitKeyedVariable(i)
				continue
			}
			ret = y.CreateMemberCallVariable(ret, y.VisitKeyedVariable(i)).GetValue()
		}
		return ret
	}
	return nil
}

func (y *builder) VisitArrayCreation(raw phpparser.IArrayCreationContext) ([][2]ssa.Value, int) {
	if y == nil || raw == nil || y.IsStop() {
		return [][2]ssa.Value{}, 0
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.ArrayCreationContext)
	if i == nil {
		return [][2]ssa.Value{}, 0
	}
	return y.VisitArrayItemList(i.ArrayItemList())
}

func (y *builder) VisitArrayItemList(raw phpparser.IArrayItemListContext) ([][2]ssa.Value, int) {
	return y.visitArrayItems(raw, nil)
}

func (y *builder) visitArrayItems(raw phpparser.IArrayItemListContext, dst *ssa.Make) ([][2]ssa.Value, int) {
	if y == nil || raw == nil || y.IsStop() {
		return [][2]ssa.Value{}, 0
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.ArrayItemListContext)
	if i == nil {
		return [][2]ssa.Value{}, 0
	}

	// An omitted key uses the next integer index. An explicit null key is
	// still a key, and a sparse index is independent of the array length.
	var next int64
	known := true
	var results [][2]ssa.Value
	for _, a := range i.AllArrayItem() {
		var k, v ssa.Value
		var cell *referenceCell
		var expr phpparser.IExpressionContext
		if expressions := a.AllExpression(); len(expressions) > 0 {
			expr = expressions[len(expressions)-1]
		}
		if ref := referenceVariable(expr, a.Chain()); dst != nil && ref != nil {
			if a.Chain() != nil && a.Expression(0) != nil || len(a.AllExpression()) == 2 {
				k = y.VisitExpression(a.Expression(0))
			}
			v, cell = y.referenceSource(ref)
		} else {
			k, v = y.VisitArrayItem(a)
			if _, ok := expr.(*phpparser.VariableExpressionContext); dst != nil && ok {
				v = y.copyArray(v)
			}
		}
		if utils.IsNil(k) {
			if known {
				k = y.EmitConstInstPlaceholder(next)
				if next == math.MaxInt64 {
					known = false
				} else {
					next++
				}
			} else {
				k = y.EmitUndefined("array-index")
			}
		} else if c, ok := ssa.ToConstInst(k); ok {
			index, numeric := c.Int64()
			if text, ok := c.GetRawValue().(string); ok {
				n, err := strconv.ParseInt(text, 10, 64)
				index, numeric = n, err == nil && strconv.FormatInt(n, 10) == text
			}
			if numeric && index >= next {
				if index == math.MaxInt64 {
					known = false
				} else {
					next = index + 1
				}
			}
		} else {
			known = false
		}
		if dst != nil {
			y.assignReference(y.CreateMemberCallVariable(dst, k), v, cell)
		} else {
			results = append(results, [2]ssa.Value{k, v})
		}
	}
	return results, len(results)
}

func (y *builder) VisitArrayItem(raw phpparser.IArrayItemContext) (ssa.Value, ssa.Value) {
	if y == nil || raw == nil || y.IsStop() {
		return nil, nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*phpparser.ArrayItemContext)
	if i == nil {
		return nil, nil
	}
	switch {
	case i.Chain() != nil:
		if i.Expression(0) != nil {
			expr := y.VisitExpression(i.Expression(0))
			chain := y.VisitChain(i.Chain())
			return expr, chain
		} else {
			return nil, y.VisitChain(i.Chain())
		}
	default:
		if len(i.AllExpression()) == 2 {
			return y.VisitExpression(i.Expression(0)), y.VisitExpression(i.Expression(1))
		} else {
			return nil, y.VisitExpression(i.Expression(0))
		}
	}
}

func (y *builder) VisitAttributes(raw phpparser.IAttributesContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.AttributesContext)
	if i == nil {
		return nil
	}

	for _, g := range i.AllAttributeGroup() {
		y.VisitAttributeGroup(g)
	}

	return nil
}

func (y *builder) VisitAttributeGroup(raw phpparser.IAttributeGroupContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.AttributeGroupContext)
	if i == nil {
		return nil
	}

	y.VisitIdentifier(i.Identifier())

	for _, a := range i.AllAttribute() {
		y.VisitAttribute(a)
	}

	return nil
}

func (y *builder) VisitAttribute(raw phpparser.IAttributeContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.AttributeContext)
	if i == nil {
		return nil
	}

	y.VisitQualifiedNamespaceName(i.QualifiedNamespaceName())
	if i.Arguments() != nil {
		y.VisitArguments(i.Arguments())
	}

	return nil
}

type arrayKeyValuePair struct {
	Key   ssa.Value
	Value ssa.Value
}

func (y *builder) VisitConstantInitializer(raw phpparser.IConstantInitializerContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return y.EmitUndefined(raw.GetText())
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	switch ret := raw.(type) {
	case *phpparser.ConstantStringitializerContext:
		var initVal ssa.Value
		for _, c := range ret.AllConstantString() {
			if utils.IsNil(initVal) {
				initVal = y.VisitConstantString(c)
				continue
			}
			initVal = y.EmitBinOp(ssa.OpAdd, initVal, y.VisitConstantString(c))
		}
		return initVal
	case *phpparser.ArrayInitializerContext:
		if ret.ArrayItemList() != nil {
			results, l := y.VisitArrayItemList(ret.ArrayItemList())
			array := y.EmitMakeWithoutType(y.EmitConstInstPlaceholder(l), y.EmitConstInstPlaceholder(l))
			for _, values := range results {
				k, v := values[0], values[1]
				variable := y.CreateMemberCallVariable(array, k)
				y.AssignVariable(variable, v)
			}
			return array
		} else {
			array := y.EmitMakeWithoutType(y.EmitConstInstPlaceholder(0), y.EmitConstInstPlaceholder(0))
			return array
		}
	case *phpparser.ExpressionitializerContext:
		return y.VisitExpression(ret.Expression())
	case *phpparser.UnitializerContext:
		initializer := y.VisitConstantInitializer(ret.ConstantInitializer())
		if ret.Minus() != nil {
			return y.EmitUnOp(ssa.OpNeg, initializer)
		}
		return y.EmitUnOp(ssa.OpPlus, initializer)
	default:
		log.Errorf("emit undefined")
		return y.EmitUndefined(ret.GetText())
	}
}

func (y *builder) VisitExpressionList(raw phpparser.IExpressionListContext) []ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.ExpressionListContext)
	if i == nil {
		return nil
	}
	value := make([]ssa.Value, 0, len(i.AllExpression()))
	for _, expressionContext := range i.AllExpression() {
		value = append(value, y.VisitExpression(expressionContext))
	}
	return value
}

func (y *builder) VisitConstantString(raw phpparser.IConstantStringContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.ConstantStringContext)
	if i == nil {
		return nil
	}

	if r := i.String_(); r != nil {
		return y.VisitString_(r)
	}
	return y.VisitConstant(i.Constant())
}

func (y *builder) reduceAssignCalcExpression(operator string, variable *ssa.Variable, value ssa.Value) ssa.Value {
	if operator == "=" {
		return value
	}
	// y.GetReferenceFiles()
	return y.reduceAssignCalcExpressionEx(operator, y.ReadValueByVariable(variable), value)
}

func (y *builder) reduceAssignCalcExpressionEx(operator string, leftValues ssa.Value, rightValue ssa.Value) ssa.Value {
	switch operator {
	case "=":
		return rightValue
	case "+=":
		rightValue = y.EmitBinOp(ssa.OpAdd, leftValues, rightValue)
	case "-=":
		rightValue = y.EmitBinOp(ssa.OpSub, leftValues, rightValue)
	case "*=":
		rightValue = y.EmitBinOp(ssa.OpMul, leftValues, rightValue)
	case "**=":
		rightValue = y.EmitBinOp(ssa.OpPow, leftValues, rightValue)
		// rightValue = ssa.CalcConstBinary(y.c, rightValue, ssa.OpPow)
	case "/=":
		rightValue = y.EmitBinOp(ssa.OpDiv, leftValues, rightValue)
	case "%=":
		rightValue = y.EmitBinOp(ssa.OpMod, leftValues, rightValue)
	case ".=":
		rightValue = y.EmitBinOp(ssa.OpAdd, y.phpStringPart(leftValues), y.phpStringPart(rightValue))
	case "&=":
		rightValue = y.EmitBinOp(ssa.OpAnd, leftValues, rightValue)
	case "|=":
		rightValue = y.EmitBinOp(ssa.OpOr, leftValues, rightValue)
	case "^=":
		rightValue = y.EmitBinOp(ssa.OpXor, leftValues, rightValue)
	case "<<=":
		rightValue = y.EmitBinOp(ssa.OpShl, leftValues, rightValue)
	case ">>=":
		rightValue = y.EmitBinOp(ssa.OpShr, leftValues, rightValue)
	case "??=":
		if leftValues == nil || leftValues.IsUndefined() {
			return rightValue
		} else {
			return leftValues
		}
	default:
		log.Errorf("unhandled assignment operator: %v", operator)
	}
	return rightValue
}

func (y *builder) readArrayVariable(name string) ssa.Value {
	switch name {
	case "$_GET", "$_POST", "$_REQUEST", "$_SERVER", "$_COOKIE", "$_ENV", "$_SESSION", "$_FILES":
	default:
		return y.ReadValue(name)
	}
	// Both sides of a keyed assignment must resolve the same root. Look
	// in the current SSA scope first so an explicit rebinding takes effect.
	var root ssa.Value
	if variable := ssa.ReadVariableFromScopeAndParent(y.CurrentBlock.ScopeTable, name); variable != nil {
		root = variable.GetValue()
	}
	if utils.IsNil(root) {
		source := strings.TrimPrefix(name, "$")
		if name == "$_SERVER" {
			root, _ = y.GetProgram().GetApplication().GetGlobalVariable(source)
		}
		if utils.IsNil(root) {
			root = y.EmitUndefined(source)
		}
		y.AssignVariable(y.CreateVariable(name), root)
		y.AssignVariable(y.CreateVariable(source), root)
	}
	for _, source := range y.consumeDynamicVariableSources(name) {
		root.AddMask(source)
	}
	return root
}

func (y *builder) VisitLeftVariable(raw phpparser.IFlexiVariableContext) *ssa.Variable {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	switch i := raw.(type) {
	case *phpparser.CustomVariableContext:
		variable := y.VisitVariable(i.Variable())
		var suffixes []phpparser.ISquareCurlyExpressionContext
		switch v := i.Variable().(type) {
		case *phpparser.NormalVariableContext:
			suffixes = v.AllSquareCurlyExpression()
		case *phpparser.DynamicVariableContext:
			suffixes = v.AllSquareCurlyExpression()
		case *phpparser.MemberCallVariableContext:
			suffixes = v.AllSquareCurlyExpression()
		}
		if len(suffixes) == 0 {
			return y.CreateVariable(variable)
		}
		base := y.readArrayVariable(variable)
		if utils.IsNil(base) {
			base = y.EmitUndefined(variable)
			y.AssignVariable(y.CreateVariable(variable), base)
		}
		for idx, square := range suffixes {
			var key ssa.Value
			if ctx, ok := square.(*phpparser.SquareCurlyExpressionContext); ok && ctx.Expression() == nil {
				if idx == len(suffixes)-1 && (utils.IsNil(base) || base.IsUndefined()) {
					return y.CreateVariable(variable)
				}
				if utils.IsNil(base) || base.IsUndefined() {
					base = y.EmitEmptyContainer()
					y.AssignVariable(y.CreateVariable(variable), base)
				}
				key = y.EmitConstInstPlaceholder(fmt.Sprintf("append_%s", uuid.NewString()))
			} else {
				key = y.VisitSquareCurlyExpression(square)
				if key == nil {
					continue
				}
			}
			if idx == len(suffixes)-1 {
				return y.CreateMemberCallVariable(base, key)
			}
			base = y.ReadOrCreateMemberCallVariable(base, key)
		}
		return y.CreateVariable(variable)
	case *phpparser.IndexVariableContext:
		value := y.VisitRightValue(i.FlexiVariable())
		if key := y.VisitIndexMemberCallKey(i.IndexMemberCallKey()); key != nil {
			return y.CreateMemberCallVariable(value, key) //这里有问题?
		} else {
			return y.VisitLeftVariable(i.FlexiVariable())
		}
	case *phpparser.IndexLegacyCallVariableContext:
		obj := y.VisitRightValue(i.FlexiVariable())
		if key := y.VisitIndexMemberCallKey(i.IndexMemberCallKey()); key != nil {
			return y.CreateMemberCallVariable(obj, key)
		} else {
			return y.VisitLeftVariable(i.FlexiVariable())
		}
	case *phpparser.FlexiMemberAccessContext:
		if i.Arguments() != nil {
			return nil
		}
		value := y.VisitRightValue(i.FlexiVariable())
		key := y.VisitMemberCallKey(i.MemberCallKey())
		member := y.CreateMemberCallVariable(value, key)
		return member
	default:
		return nil
	}
}

// flexivariable读右值
func (y *builder) VisitRightValue(raw phpparser.IFlexiVariableContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	applyVariableSquareCurly := func(base ssa.Value, variableCtx phpparser.IVariableContext) ssa.Value {
		if base == nil || variableCtx == nil {
			return base
		}
		var suffixes []phpparser.ISquareCurlyExpressionContext
		switch v := variableCtx.(type) {
		case *phpparser.NormalVariableContext:
			suffixes = v.AllSquareCurlyExpression()
		case *phpparser.DynamicVariableContext:
			suffixes = v.AllSquareCurlyExpression()
		case *phpparser.MemberCallVariableContext:
			suffixes = v.AllSquareCurlyExpression()
		}
		for _, square := range suffixes {
			key := y.VisitSquareCurlyExpression(square)
			if key != nil {
				base = y.ReadOrCreateMemberCallVariable(base, key)
			}
		}
		return base
	}
	switch i := raw.(type) {
	case *phpparser.CustomVariableContext:
		variable := y.VisitVariable(i.Variable())
		// $GLOBALS exposes the symbol table itself. Keep its symbolic lookup
		// independent of the current function's input-array bindings.
		if variable == "$GLOBALS" {
			root := y.EmitUndefined("GLOBALS")
			for _, source := range y.consumeDynamicVariableSources(variable) {
				root.AddMask(source)
			}
			y.AssignVariable(y.CreateVariable("GLOBALS"), root)
			return applyVariableSquareCurly(root, i.Variable())
		}
		return applyVariableSquareCurly(y.readArrayVariable(variable), i.Variable())
	case *phpparser.IndexVariableContext:
		obj := y.VisitRightValue(i.FlexiVariable())
		key := y.VisitIndexMemberCallKey(i.IndexMemberCallKey())
		if utils.IsNil(key) {
			return obj
		}
		return y.ReadMemberCallValue(obj, key)
	case *phpparser.IndexLegacyCallVariableContext:
		obj := y.VisitRightValue(i.FlexiVariable())
		key := y.VisitIndexMemberCallKey(i.IndexMemberCallKey())
		if utils.IsNil(key) {
			return obj
		}
		return y.ReadMemberCallValue(obj, key)
	case *phpparser.FlexiMemberAccessContext:
		obj := y.VisitRightValue(i.FlexiVariable())
		key := y.VisitMemberCallKey(i.MemberCallKey())
		if i.Arguments() == nil {
			return y.ReadMemberCallValue(obj, key)
		}
		method := y.ReadMemberCallMethod(obj, key)
		arguments, _ := y.VisitArguments(i.Arguments())
		call := y.NewCall(method, arguments)
		result := y.EmitCall(call)
		y.materializeReturnClone(result)
		return result
	default:
		return y.EmitUndefined(raw.GetText())
	}
}

func (y *builder) getSimpleFlexiVariableRawName(raw phpparser.IFlexiVariableContext) (string, bool) {
	if y == nil || raw == nil {
		return "", false
	}
	custom, ok := raw.(*phpparser.CustomVariableContext)
	if !ok || custom.Variable() == nil {
		return "", false
	}
	v, ok := custom.Variable().(*phpparser.NormalVariableContext)
	if !ok || v.VarName() == nil || len(v.AllSquareCurlyExpression()) > 0 {
		return "", false
	}
	name := v.VarName().GetText()
	if name == "" {
		return "", false
	}
	return name, true
}

func (y *builder) VisitVariableRaw(raw phpparser.IVariableContext) string {
	if y == nil || raw == nil {
		return ""
	}
	switch ret := raw.(type) {
	case *phpparser.NormalVariableContext:
		return ret.VarName().GetText()
	default:
		return y.VisitVariable(raw)
	}
}

func (y *builder) VisitVariable(raw phpparser.IVariableContext) string {
	if y == nil || raw == nil || y.IsStop() {
		return ""
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	switch ret := raw.(type) {
	case *phpparser.NormalVariableContext:
		return y.resolveReferenceAlias(ret.VarName().GetText())

	case *phpparser.DynamicVariableContext:
		id := ret.VarName().GetText()
		var value ssa.Value
		dynamicVariableName := func(value ssa.Value) string {
			if constInst, ok := ssa.ToConstInst(value); ok {
				if raw, ok := constInst.GetRawValue().(string); ok {
					return raw
				}
			}
			return yakunquote.TryUnquote(strings.TrimPrefix(value.String(), "$"))
		}
		for i := range ret.AllDollar() {
			_ = i
			value = y.ReadValue(id)
			if utils.IsNil(value) {
				value = y.EmitUndefined(id)
			}
			if value.IsUndefined() {
				var varName = fmt.Sprintf("dollar%v", y.fetchDollarId())
				dynamic := y.EmitUndefined(varName)
				dynamic.AddMask(value)
				variable := y.CreateVariable(varName)
				y.AssignVariable(variable, dynamic)
				return varName
			}
			id = "$" + dynamicVariableName(value)
			y.recordDynamicVariableSource(id, value)
		}
		return id
	case *phpparser.MemberCallVariableContext:
		value := y.VisitExpression(ret.Expression())
		// TODO: handler this
		return value.String()

	default:
		raw.GetText()
		log.Errorf("unhandled expression: %v(T: %T)", raw.GetText(), raw)
		log.Errorf("-------------unhandled expression: %v(%T)", raw.GetText(), raw)
		return ""
	}
}

func (y *builder) VisitIncludeExpression(raw phpparser.IIncludeContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, ok := raw.(*phpparser.IncludeContext)
	if !ok {
		return nil
	}
	var once bool
	var flag = y.EmitEmptyContainer()
	if i.IncludeOnce() != nil || i.RequireOnce() != nil {
		once = true
	}

	includeType := "include"
	if once {
		if i.IncludeOnce() != nil {
			includeType = "include_once"
		} else {
			includeType = "require_once"
		}
	} else if i.Require() != nil {
		includeType = "require"
	}

	expr := i.Expression()
	value := y.VisitExpression(expr)
	call := y.NewCall(y.ReadValue("include"), []ssa.Value{value})
	y.EmitCall(call)
	if utils.IsNil(value) {
		log.Errorf("_________________BUG___EXPR IS NIL: %v________________", expr.GetText())
		log.Errorf("_________________BUG___EXPR IS NIL: %v________________", expr.GetText())
		log.Errorf("_________________BUG___EXPR IS NIL: %v________________", expr.GetText())
		log.Errorf("_________________BUG___EXPR IS NIL: %v________________", expr.GetText())
		return flag
	}
	if value.IsUndefined() {
		log.Warnf("include statement expression is undefined")
	} else {
		file := value.String()
		if resolved, ok := y.constantIncludePath(value); ok {
			file = resolved
		}

		currentFile := y.GetEditor().GetFilename()
		log.Debugf("[PHP-INCLUDE] 在文件 %s 中遇到 %s(\"%s\")", currentFile, includeType, file)

		application := y.GetProgram().Application
		includeStack := application.CurrentIncludingStack
		includeStack.Push(file)
		defer includeStack.Pop()

		log.Debugf("[PHP-INCLUDE] 当前include栈深度: %d", includeStack.Len())

		included, err := y.BuildIncludedProgram(file, once)

		if included != nil && err == nil {
			y.noteInclude(included)
		}
		if err != nil {
			log.Debugf("[PHP-INCLUDE] 处理 %s 失败: %v", file, err)
			//todo: 目前拿不到include的返回值
			//flag = ssa.NewConst(false)
		} else {
			log.Debugf("[PHP-INCLUDE] 处理 %s 成功", file)
			//flag = ssa.NewConst(true)
		}
	}
	return flag
}

func (y *builder) VisitDefineExpr(raw phpparser.IDefineExprContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, ok := raw.(*phpparser.DefineExprContext)
	if !ok {
		return nil
	}
	var flag bool
	if i.Defined() != nil {
		undefined := y.EmitUndefined(i.Defined().GetText())
		arg := y.VisitExpression(i.Expression())
		if arg == nil {
			arg = y.EmitUndefined("defined-arg")
		}
		call := y.NewCall(undefined, []ssa.Value{arg})
		emitCall := y.EmitCall(call)
		return emitCall
	}
	if i.Define() != nil {
		value := y.VisitExpression(i.Expression())
		constantString := y.VisitConstantString(i.ConstantString())
		if y.AssignConst(constantString.String(), value) {
			flag = true
		}
	}
	return y.EmitConstInstPlaceholder(flag)
}

// PHP logical operators produce booleans. Each operand runs once, in
// the branch that needs it. Nested expressions must not share a temp.
func (y *builder) logicalOperand(e phpparser.IExpressionContext) ssa.Value {
	v := y.VisitExpression(e)
	if utils.IsNil(v) {
		return y.EmitUndefined("logical operand")
	}
	if c, ok := ssa.ReachingConstant(v); ok {
		switch value := c.GetRawValue().(type) {
		case bool:
			return v
		case nil:
			return y.EmitConstInst(false)
		case string:
			return y.EmitConstInst(value != "" && value != "0")
		case float64:
			return y.EmitConstInst(value != 0)
		case float32:
			return y.EmitConstInst(value != 0)
		}
		if n, known := ssa.EvalConstIntValue(c); known {
			return y.EmitConstInst(n != 0)
		}
	}
	if typ := v.GetType(); typ != nil && typ.GetTypeKind() == ssa.BooleanTypeKind {
		return v
	}
	return y.EmitTypeCast(v, ssa.CreateBooleanType())
}

func (y *builder) logicalExpression(left, right phpparser.IExpressionContext, and bool) ssa.Value {
	return y.BuildShortCircuit(func() ssa.Value { return y.logicalOperand(left) }, func() ssa.Value { return y.logicalOperand(right) }, and)
}

// Resolve the lvalue once. Evaluating the receiver twice would duplicate
// calls and could update a different element than the one we just read.
func (y *builder) incrementTarget(chain phpparser.IAssignableChainContext, target phpparser.IFunctionCallAssignableContext, increment, prefix bool) ssa.Value {
	var v *ssa.Variable
	if target != nil {
		v = y.VisitFunctionCallAssignableLeft(target)
	} else {
		v = y.VisitAssignableChainLeft(chain)
	}
	if v == nil {
		return nil
	}
	var before ssa.Value
	if obj, key := v.GetMemberCall(); target != nil && !utils.IsNil(obj) && !utils.IsNil(key) {
		before = y.ReadMemberCallValue(obj, key)
	} else {
		before = y.ReadValueByVariable(v)
	}
	if utils.IsNil(before) {
		return nil
	}
	var op ssa.BinaryOpcode = ssa.OpAdd
	if !increment {
		op = ssa.OpSub
	}
	after := y.EmitBinOp(op, before, y.EmitConstInst(1))
	y.AssignVariable(v, after)
	if prefix {
		return after
	}
	return before
}

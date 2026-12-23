package python2ssa

import (
	pythonparser "github.com/yaklang/yaklang/common/yak/python/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (b *singleFileBuilder) handleClassInheritance(blueprint *ssa.Blueprint, arglist pythonparser.IArglistContext) {
	if arglist == nil {
		return
	}

	arglistCtx, ok := arglist.(*pythonparser.ArglistContext)
	if !ok {
		return
	}

	for _, argument := range arglistCtx.AllArgument() {
		if argCtx, ok := argument.(*pythonparser.ArgumentContext); ok {
			tests := argCtx.AllTest()
			if len(tests) == 0 {
				continue
			}
			test := tests[0]
			parentName := test.GetText()

			parentBp := b.GetBluePrint(parentName)
			if parentBp == nil {
				parentBp = b.CreateBlueprint(parentName, test)
				b.GetProgram().SetExportType(parentName, parentBp)
			}
			parentBp.SetKind(ssa.BlueprintClass)

			// These relation names are SSA-internal bookkeeping members. Pre-register
			// them in the blueprint maps so Python class lowering does not rely on
			// SSA-side missing-member suppression.
			if parentContainer := parentBp.Container(); parentContainer != nil {
				blueprint.RegisterNormalMember(string(ssa.BlueprintRelationParents), parentContainer, false)
			}
			if childContainer := blueprint.Container(); childContainer != nil {
				parentBp.RegisterNormalMember(string(ssa.BlueprintRelationInherit), childContainer, false)
			}

			b.preRegisterInheritedBlueprintMembers(blueprint, parentBp)
			blueprint.AddParentBlueprint(parentBp)
		}
	}
}

func (b *singleFileBuilder) visitClassBody(suite pythonparser.ISuiteContext, blueprint *ssa.Blueprint) {
	suiteCtx, ok := suite.(*pythonparser.SuiteContext)
	if !ok {
		return
	}

	// Python classes are callable even without an explicit __init__. Pre-register
	// the constructor slot so synthesized constructor storage stays Python-local.
	b.ensureBlueprintConstructorSlot(blueprint)

	// Register methods synchronously so the constructor is visible to call sites
	// in the same scope. Method bodies are still compiled lazily (AddLazyBuilder).
	if simpleStmt := suiteCtx.Simple_stmt(); simpleStmt != nil {
		b.visitClassSimpleStmt(simpleStmt, blueprint)
	} else if stmts := suiteCtx.AllStmt(); len(stmts) > 0 {
		for _, stmt := range stmts {
			b.visitClassStmt(stmt, blueprint)
		}
	}
}

func (b *singleFileBuilder) visitClassSimpleStmt(simpleStmt pythonparser.ISimple_stmtContext, blueprint *ssa.Blueprint) {
	if simpleStmt == nil {
		return
	}

	simpleStmtCtx, ok := simpleStmt.(*pythonparser.Simple_stmtContext)
	if !ok {
		return
	}

	for _, smallStmt := range simpleStmtCtx.AllSmall_stmt() {
		b.visitClassSmallStmt(smallStmt, blueprint)
	}
}

func (b *singleFileBuilder) visitClassSmallStmt(smallStmt pythonparser.ISmall_stmtContext, blueprint *ssa.Blueprint) {
	if smallStmt == nil {
		return
	}

	switch stmt := smallStmt.(type) {
	case *pythonparser.Expr_stmtContext:
		b.visitClassConstant(stmt, blueprint)
	}
}

func (b *singleFileBuilder) visitClassStmt(stmt pythonparser.IStmtContext, blueprint *ssa.Blueprint) {
	if stmt == nil {
		return
	}

	stmtCtx, ok := stmt.(*pythonparser.StmtContext)
	if !ok {
		return
	}

	if simpleStmt := stmtCtx.Simple_stmt(); simpleStmt != nil {
		b.visitClassSimpleStmt(simpleStmt, blueprint)
	} else if compoundStmt := stmtCtx.Compound_stmt(); compoundStmt != nil {
		if branch, ok := compoundStmt.(*pythonparser.If_stmtContext); ok {
			// A class can define methods conditionally on the runtime version.
			// Collect declarations from each arm without making assignments
			// inside an unknown branch unconditional class constants.
			visit := func(suite pythonparser.ISuiteContext) {
				if suite == nil {
					return
				}
				for _, child := range suite.AllStmt() {
					if child.Compound_stmt() != nil {
						b.visitClassStmt(child, blueprint)
					}
				}
			}
			visit(branch.Suite())
			for _, clause := range branch.AllElif_clause() {
				visit(clause.Suite())
			}
			if clause := branch.Else_clause(); clause != nil {
				visit(clause.Suite())
			}
		} else if classOrFuncDef, ok := compoundStmt.(*pythonparser.Class_or_func_def_stmtContext); ok {
			if funcdef := classOrFuncDef.Funcdef(); funcdef != nil {
				if funcdefCtx, ok := funcdef.(*pythonparser.FuncdefContext); ok {
					modifier := b.extractMethodModifier(classOrFuncDef)
					b.visitClassMethodWithModifier(funcdefCtx, blueprint, modifier)
				}
			} else if nestedClassdef := classOrFuncDef.Classdef(); nestedClassdef != nil {
				if nestedClassdefCtx, ok := nestedClassdef.(*pythonparser.ClassdefContext); ok {
					b.visitNestedClassdef(nestedClassdefCtx, blueprint)
				}
			}
		}
	}
}

func (b *singleFileBuilder) extractMethodModifier(raw *pythonparser.Class_or_func_def_stmtContext) string {
	if raw == nil {
		return ""
	}
	decorators := raw.AllDecorator()
	for _, dec := range decorators {
		decCtx, ok := dec.(*pythonparser.DecoratorContext)
		if !ok {
			continue
		}
		dottedName := decCtx.Dotted_name()
		if dottedName == nil {
			continue
		}
		decName := dottedName.GetText()
		switch decName {
		case "staticmethod", "classmethod", "property", "cached_property", "functools.cached_property":
			return decName
		}
	}
	return ""
}

func (b *singleFileBuilder) visitNestedClassdef(classdef *pythonparser.ClassdefContext, parentBlueprint *ssa.Blueprint) {
	if classdef == nil {
		return
	}
	nameCtx := classdef.Name()
	if nameCtx == nil {
		return
	}
	className := parentBlueprint.Name + "." + nameCtx.GetText()
	arglist := classdef.Arglist()
	suite := classdef.Suite()
	if suite == nil {
		return
	}
	nestedBp := b.CreateBlueprint(className, classdef)
	nestedBp.SetKind(ssa.BlueprintClass)
	b.GetProgram().SetExportType(className, nestedBp)
	b.ensureBlueprintConstructorSlot(nestedBp)
	b.handleClassInheritance(nestedBp, arglist)
	b.visitClassBody(suite, nestedBp)
	blueprintValue := nestedBp.Container()
	if blueprintValue == nil {
		return
	}
	parentBlueprint.RegisterNormalMember(nameCtx.GetText(), blueprintValue, false)
	parentBlueprint.RegisterStaticMember(nameCtx.GetText(), blueprintValue, false)
	b.syncBlueprintContainerMember(parentBlueprint, nameCtx.GetText(), blueprintValue)
}

func (b *singleFileBuilder) visitClassConstant(exprStmt *pythonparser.Expr_stmtContext, blueprint *ssa.Blueprint) {
	if exprStmt == nil || blueprint == nil {
		return
	}

	testlistStarExpr := exprStmt.Testlist_star_expr()
	if testlistStarExpr == nil {
		return
	}

	testlistStar, ok := testlistStarExpr.(*pythonparser.Testlist_star_exprContext)
	if !ok {
		return
	}
	targets := b.extractLeftTargets(testlistStar)
	if len(targets) == 0 {
		return
	}

	var value ssa.Value
	var annotation ssa.Type
	if assignPart := exprStmt.Assign_part(); assignPart != nil {
		assignPartCtx, ok := assignPart.(*pythonparser.Assign_partContext)
		if ok {
			if assignPartCtx.COLON() != nil && assignPartCtx.Test() != nil {
				annotation = b.resolveAnnotationType(assignPartCtx.Test().GetText())
			}
			rhsExprs := assignPartCtx.AllTestlist_star_expr()
			if len(rhsExprs) > 0 {
				rhs := b.VisitTestlistStarExpr(rhsExprs[0])
				if v, ok := rhs.(ssa.Value); ok {
					value = v
				}
			}
		}
	}

	if value == nil {
		value = b.EmitUndefined("class_member")
	}
	if annotation != nil {
		value.SetType(annotation)
	}

	for _, target := range targets {
		if target.memberVar != nil || target.varName == "" {
			continue
		}
		blueprint.RegisterNormalMember(target.varName, value)
		blueprint.RegisterStaticMember(target.varName, value)
		b.syncBlueprintContainerMember(blueprint, target.varName, value)
	}
}

func (b *singleFileBuilder) visitClassMethod(funcdef *pythonparser.FuncdefContext, blueprint *ssa.Blueprint) {
	b.visitClassMethodWithModifier(funcdef, blueprint, "")
}

type propertyGetterKey struct{ id int64 }

func (b *singleFileBuilder) visitClassMethodWithModifier(funcdef *pythonparser.FuncdefContext, blueprint *ssa.Blueprint, modifier string) {
	if funcdef == nil || blueprint == nil {
		return
	}

	nameCtx := funcdef.Name()
	if nameCtx == nil {
		return
	}
	defer b.SetRange(funcdef)()
	methodName := nameCtx.GetText()

	funcName := blueprint.Name + "_" + methodName
	newFunc := b.NewFunc(funcName)
	newFunc.SetMethodName(methodName)
	switch modifier {
	case "property", "cached_property", "functools.cached_property":
		newFunc.GetProgram().AnalysisCache.Store(propertyGetterKey{newFunc.GetId()}, true)
	}

	isConstructor := (methodName == "__init__")
	isStaticMethod := (modifier == "staticmethod")
	isClassMethod := (modifier == "classmethod")
	if suite := funcdef.Suite(); suite != nil {
		switch {
		case isClassMethod:
			b.preRegisterBlueprintMemberHints(blueprint, suite.GetText(), true)
		case !isStaticMethod:
			b.preRegisterBlueprintMemberHints(blueprint, suite.GetText(), false)
		}
	}

	if !isConstructor {
		// Pre-register method names in the class member map so later blueprint
		// bookkeeping writes do not surface as user-facing invalid-member errors.
		blueprint.RegisterNormalMember(methodName, newFunc, false)
	}

	switch {
	case isConstructor:
		// Pre-register class name as NormalMember (store=false) so storeField inside
		// RegisterMagicMethod can resolve the member without emitting an InvalidField error.
		blueprint.RegisterNormalMember(blueprint.Name, newFunc, false)
		blueprint.RegisterMagicMethod(ssa.Constructor, newFunc)
	case isStaticMethod:
		blueprint.RegisterStaticMethod(methodName, newFunc)
		b.syncBlueprintContainerMember(blueprint, methodName, newFunc)
	case isClassMethod:
		blueprint.RegisterStaticMethod(methodName, newFunc)
		b.syncBlueprintContainerMember(blueprint, methodName, newFunc)
	default:
		// A method declared on the derived class shadows an inherited
		// slot, including a method copied in during predeclaration.
		blueprint.RegisterNormalMethodExact(methodName, newFunc)
		b.syncBlueprintContainerMember(blueprint, methodName, newFunc)
	}

	b.recordSignature(newFunc, funcdef.Typedargslist())
	if isClassMethod && len(b.signatures[newFunc]) > 0 {
		b.signatures[newFunc] = b.signatures[newFunc][1:]
	}
	store := b.StoreFunctionBuilder()
	params := ssa.DetachAST(funcdef.Typedargslist())
	bodySuite := ssa.DetachAST(funcdef.Suite())
	newFunc.AddLazyBuilder(func() {
		switchHandler := b.SwitchFunctionBuilder(store)
		defer switchHandler()

		b.FunctionBuilder = b.PushFunction(newFunc)
		b.MarkedThisClassBlueprint = blueprint
		defer func() {
			b.MarkedThisClassBlueprint = nil
		}()

		var receiver ssa.Value
		if isStaticMethod {
			b.buildFuncParams(params)
		} else {
			selfName := "self"
			if p, ok := params.(*pythonparser.TypedargslistContext); ok {
				if names := collectParamNames(p); len(names) > 0 {
					selfName = names[0]
				}
			}
			if !isClassMethod {
				self := b.NewParam(selfName)
				self.SetType(blueprint)
				receiver = self
			}
			b.buildFuncParamsSkipFirst(params)
		}

		if bodySuite != nil {
			b.VisitSuite(bodySuite)
		}

		if isConstructor && receiver != nil {
			b.EmitReturn([]ssa.Value{receiver})
		}

		b.Finish()
		b.FunctionBuilder = b.PopFunction()
	})
	blueprint.AddLazyBuilder(newFunc.Build)
}

// The SSA call emitter obtains implicit self from the callee value. Each
// descriptor access needs its own bound method, including inherited methods.
func (b *singleFileBuilder) instanceMethod(obj ssa.Value, name string) ssa.Value {
	bp, ok := ssa.ToBluePrintType(obj.GetType())
	if !ok || bp.Container() == obj {
		return nil
	}
	method, ok := ssa.ToFunction(bp.GetNormalMethod(name))
	if !ok {
		return nil
	}
	key := b.EmitConstInstPlaceholder(name)
	proxy := b.EmitUndefined("$python.bound." + name)
	proxy.Kind = ssa.UndefinedMemberValid
	proxy.SetType(method.GetType())
	ssa.AddObjectKeyPair(proxy, obj, key)
	if user, ok := obj.(ssa.User); ok {
		key.AddUser(user)
	}
	ssa.Point(proxy, method)
	// Descriptor access yields the getter result, not a bound method.
	// Keep the call at the access site, including inherited getters.
	if _, getter := method.GetProgram().AnalysisCache.Load(propertyGetterKey{method.GetId()}); getter {
		if result := b.EmitCall(b.boundCall(proxy, nil, nil)); result != nil {
			return result
		}
		return nil
	}
	return proxy
}

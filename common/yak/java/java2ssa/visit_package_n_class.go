package java2ssa

import (
	"fmt"
	"strings"

	"github.com/yaklang/antlr/v4"

	"github.com/yaklang/yaklang/common/utils"

	"github.com/yaklang/yaklang/common/log"
	javaparser "github.com/yaklang/yaklang/common/yak/java/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (y *singleFileBuilder) VisitTypeDeclaration(raw javaparser.ITypeDeclarationContext) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.TypeDeclarationContext)
	if i == nil {
		return
	}
	type callback func(ssa.Value)

	var callBacks []callback

	var modifier []string
	for _, mod := range i.AllClassOrInterfaceModifier() {
		raw, ok := mod.(*javaparser.ClassOrInterfaceModifierContext)
		if !ok {
			continue
		}
		if raw.Annotation() != nil {
			instanceCallback, defCallback := y.VisitAnnotation(raw.Annotation())
			callBacks = append(callBacks, instanceCallback)
			callBacks = append(callBacks, defCallback)
		}
		modifier = append(modifier, mod.GetText())
	}
	if ret := i.ClassDeclaration(); ret != nil {
		container := y.VisitClassDeclaration(ret, nil)
		if container != nil {
			for _, callBack := range callBacks {
				callBack(container)
			}
		}
	} else if ret := i.EnumDeclaration(); ret != nil {
		y.VisitEnumDeclaration(ret, nil)
	} else if ret := i.InterfaceDeclaration(); ret != nil {
		container := y.VisitInterfaceDeclaration(ret)
		if container != nil {
			for _, callBack := range callBacks {
				callBack(container)
			}
		} else {
			log.Error("BUG: interface container is nil")
		}
	} else if ret := i.AnnotationTypeDeclaration(); ret != nil {
		y.VisitAnnotationTypeDeclaration(ret)
	} else if ret := i.RecordDeclaration(); ret != nil {
		y.VisitRecordDeclaration(ret)
	}

}

func (y *singleFileBuilder) VisitClassDeclaration(raw javaparser.IClassDeclarationContext, outClass *ssa.Blueprint) ssa.Value {
	return y.visitClassDeclaration(raw, outClass, nil)
}
func (y *singleFileBuilder) visitClassDeclaration(raw javaparser.IClassDeclarationContext, outClass, local *ssa.Blueprint) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return y.EmitEmptyContainer()
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.ClassDeclarationContext)
	if i == nil {
		return y.EmitEmptyContainer()
	}

	var (
		blueprint  *ssa.Blueprint
		parents    []string
		implNames  []string
		extendName string
	)
	tokenMap := make(map[string]ssa.CanStartStopToken)

	if local != nil {
		blueprint = local
	} else if outClass == nil {
		className := i.Identifier().GetText()
		blueprint = y.CreateBlueprint(className, i.Identifier())
		blueprint.SetKind(ssa.BlueprintClass)
		y.GetProgram().SetExportType(className, blueprint)
	} else {
		className := outClass.Name + INNER_CLASS_SPLIT + i.Identifier().GetText()
		blueprint = y.CreateBlueprint(className, i.Identifier())
		blueprint.SetKind(ssa.BlueprintClass)
	}

	// set full type name for blueprint's self
	if len(y.selfPkgPath) != 0 {
		ftRaw := fmt.Sprintf("%s.%s", strings.Join(y.selfPkgPath[:len(y.selfPkgPath)-1], "."), blueprint.Name)
		blueprint = y.AddFullTypeNameRaw(ftRaw, blueprint).(*ssa.Blueprint)
	}
	if ret := i.TypeParameters(); ret != nil {
	}

	if i.EXTENDS() != nil {
		if extend := i.TypeType(); extend != nil {
			extendName = extend.GetText()
			tokenMap[extendName] = ssa.NewTextRangeToken(extend)
		}
		parents = append(parents, extendName)
	}

	if i.IMPLEMENTS() != nil {
		for _, val := range i.AllTypeList() {
			implNames = append(implNames, val.GetText())
			tokenMap[val.GetText()] = ssa.NewTextRangeToken(val)
		}
	}

	/*
		该lazyBuilder顺序按照cls解析顺序
	*/
	store := y.StoreFunctionBuilder()
	// declareMissing is false for the skeleton barrier: a supertype that no
	// file has declared yet must not be materialized there, or its container is
	// appended to the entry block and a later branch terminator lands in front
	// of it. The class lazy task passes true and keeps the original timing.
	linkHierarchy := func(declareMissing bool) {
		y := y.forkForLazyBuild()
		switchHandler := y.SwitchFunctionBuilder(store)
		defer switchHandler()

		if extendName != "" {
			bp := y.GetBluePrint(extendName)
			if bp == nil && declareMissing {
				restore := y.switchToLiveDeclarationBlock()
				bp = y.CreateBlueprint(extendName, tokenMap[extendName])
				restore()
				y.AddFullTypeNameForAllImport(extendName, bp)
			}
			if bp != nil {
				bp.SetKind(ssa.BlueprintClass)
				blueprint.AddParentBlueprint(bp)
			}
		}

		for _, implName := range implNames {
			bp := y.GetBluePrint(implName)
			if bp == nil && declareMissing {
				restore := y.switchToLiveDeclarationBlock()
				bp = y.CreateBlueprint(implName, tokenMap[implName])
				restore()
				y.AddFullTypeNameForAllImport(implName, bp)
			}
			if bp == nil {
				continue
			}
			bp.SetKind(ssa.BlueprintInterface)
			blueprint.AddInterfaceBlueprint(bp)
		}
	}
	// A cyclic compile unit may build this class before the interface's
	// library. Relate types that already exist before either body starts. The
	// lazy task still declares anything the barrier skipped.
	y.registerJavaHierarchyTask(blueprint, func() { linkHierarchy(false) })
	blueprint.AddLazyBuilder(func() { linkHierarchy(true) })

	container := blueprint.Container()
	outerType := y.MarkedThisClassBlueprint
	y.MarkedThisClassBlueprint = blueprint
	defer func() {
		y.MarkedThisClassBlueprint = outerType
	}()
	y.VisitClassBody(i.ClassBody(), blueprint)
	return container
}

func (y *singleFileBuilder) VisitClassBody(raw javaparser.IClassBodyContext, class *ssa.Blueprint) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.ClassBodyContext)
	if i == nil {
		return nil
	}

	y.PushBlueprint(class)
	defer y.PopBlueprint()

	for _, ret := range i.AllClassBodyDeclaration() {
		y.VisitClassBodyDeclaration(ret, class)
	}
	return nil
}

func (y *singleFileBuilder) VisitFormalParameters(raw javaparser.IFormalParametersContext) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.FormalParametersContext)
	if i == nil {
		return
	}

	if i.ReceiverParameter() != nil && i.COMMA() == nil {
		y.VisitReceiverParameter(i.ReceiverParameter())
	} else if i.ReceiverParameter() != nil && i.COMMA() != nil {
		y.VisitReceiverParameter(i.ReceiverParameter())
		y.VisitFormalParameterList(i.FormalParameterList())
	} else if i.FormalParameterList() != nil && i.COMMA() == nil {
		y.VisitFormalParameterList(i.FormalParameterList())
	}

}

func (y *singleFileBuilder) VisitMemberDeclaration(raw javaparser.IMemberDeclarationContext, modifiers javaparser.IModifiersContext, class *ssa.Blueprint) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.MemberDeclarationContext)
	if i == nil {
		return
	}
	if i.ConstructorDeclaration() != nil {
		y.VisitConstructorDeclaration(i.ConstructorDeclaration(), class)
	} else if i.FieldDeclaration() != nil {
		_, _, isStatic := y.VisitModifiers(modifiers)
		setMember := class.RegisterNormalMember
		if isStatic {
			setMember = class.RegisterStaticMember
		}
		field := i.FieldDeclaration().(*javaparser.FieldDeclarationContext)
		var fieldTypeContext javaparser.ITypeTypeContext
		if ret := field.TypeType(); ret != nil {
			fieldTypeContext = ssa.DetachAST(ret)
		}
		variableDeclarators := field.VariableDeclarators().(*javaparser.VariableDeclaratorsContext).AllVariableDeclarator()
		capturedDeclarators := make([]javaparser.IVariableDeclaratorContext, 0, len(variableDeclarators))
		for _, name := range variableDeclarators {
			namex := y.OnlyVisitVariableDeclaratorName(name)
			undefined := y.EmitUndefined(namex)
			setMember(namex, undefined, false)
			capturedDeclarators = append(capturedDeclarators, ssa.DetachAST(name))
		}
		store := y.StoreFunctionBuilder()
		class.AddLazyBuilder(func() {
			y := y.forkForLazyBuild()
			switchHandler := y.SwitchFunctionBuilder(store)
			defer switchHandler()
			var fieldType ssa.Type
			if fieldTypeContext != nil {
				typex := fieldTypeContext.GetText()
				_ = typex
				fieldType = y.VisitTypeType(fieldTypeContext)
			}
			_ = fieldType
			for _, variableDeclarator := range capturedDeclarators {
				v := variableDeclarator.(*javaparser.VariableDeclaratorContext)
				name, value := y.VisitVariableDeclarator(v, nil)
				if utils.IsNil(value) {
					continue
				}
				value.SetType(fieldType)
				setMember(name, value)
			}
		})
	} else if ret := i.RecordDeclaration(); ret != nil {
		log.Debugf("todo: java17: %v", ret.GetText())
	} else if ret := i.MethodDeclaration(); ret != nil {
		y.VisitMethodDeclaration(ret, class, modifiers)
	} else if ret := i.GenericMethodDeclaration(); ret != nil {
		y.VisitMethodDeclaration(ret.MethodDeclaration(), class, modifiers)
	} else if ret := i.GenericConstructorDeclaration(); ret != nil {
		y.VisitConstructorDeclaration(ret.ConstructorDeclaration(), class)
	} else if ret := i.InterfaceDeclaration(); ret != nil {
		y.visitInterfaceDeclaration(ret, class)
	} else if ret := i.AnnotationTypeDeclaration(); ret != nil {

	} else if ret := i.ClassDeclaration(); ret != nil {
		_, _, isStatic := y.VisitModifiers(modifiers)
		y.VisitClassDeclaration(ret, class)
		if isStatic {
			classDecl, _ := ret.(*javaparser.ClassDeclarationContext)
			if classDecl != nil {
				innerName := classDecl.Identifier().GetText()
				if innerClass := y.GetBluePrint(class.Name + INNER_CLASS_SPLIT + innerName); innerClass != nil {
					class.RegisterStaticMember(innerName, innerClass.Container(), false)
				}
			}
		}
	} else if ret := i.EnumDeclaration(); ret != nil {
		// 声明枚举类型
		y.VisitEnumDeclaration(ret, class)

	} else {
		log.Errorf("no member declaration found: %v", i.GetText())
	}

	return
}
func (y *singleFileBuilder) VisitTypeType(raw javaparser.ITypeTypeContext) ssa.Type {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.TypeTypeContext)
	if i == nil {
		return nil
	}

	//log.Infof("start to handle type type: %v", i.GetText())
	for _, annotation := range i.AllAnnotation() {
		y.VisitAnnotation(annotation)
	}

	var t ssa.Type
	if ret := i.ClassOrInterfaceType(); ret != nil {
		t = y.VisitClassOrInterfaceType(ret)
	} else {
		t = y.VisitPrimitiveType(i.PrimitiveType())
	}

	bracketLevel := len(i.AllLBRACK())
	t = TypeAddBracketLevel(t, bracketLevel)

	return t
}

func (y *singleFileBuilder) VisitCatchType(raw javaparser.ICatchTypeContext) ssa.Type {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*javaparser.CatchTypeContext)
	if i == nil {
		return nil
	}

	// ret := ssa.NewOrType()
	types := make([]ssa.Type, 0, len(i.AllQualifiedName()))
	for _, qualifiedName := range i.AllQualifiedName() {
		names := y.VisitQualifiedName(qualifiedName)
		typ := ssa.NewBasicType(ssa.ErrorTypeKind, names[len(names)-1])
		typ.AddFullTypeName(strings.Join(names, "."))
		types = append(types, typ)
	}

	return ssa.NewOrType(types...)
}

func (y *singleFileBuilder) VisitClassOrInterfaceType(raw javaparser.IClassOrInterfaceTypeContext) ssa.Type {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	// log.Infof("class/interface: %v", raw.ToStringTree(raw.GetParser().GetRuleNames(), raw.GetParser()))
	// todo 类和接口的类型声明
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.ClassOrInterfaceTypeContext)
	if i == nil {
		return nil
	}
	// if len(i.AllIdentifier()) == 1 {
	// 	// only one type
	var typ ssa.Type
	typ = ssa.CreateAnyType()

	parts := make([]string, 0, len(i.AllIdentifier())+1)
	for _, id := range i.AllIdentifier() {
		parts = append(parts, id.GetText())
	}
	typeId := i.TypeIdentifier().GetText()
	parts = append(parts, typeId)
	className := strings.Join(parts, ".")
	//wrapper class
	switch className {
	case "Boolean":
		typ = ssa.CreateBooleanType()
		return y.AddFullTypeNameFromMap(className, typ)
	case "Byte":
		typ = ssa.CreateBytesType()
		return y.AddFullTypeNameFromMap(className, typ)
	case "Integer", "Long", "Float", "Double":
		typ = ssa.CreateNumberType()
		return y.AddFullTypeNameFromMap(className, typ)
	case "String", "Character":
		typ = ssa.CreateStringType()
		return y.AddFullTypeNameFromMap(className, typ)
	}
	if class := y.resolveQualifiedBlueprint(parts); class != nil {
		return class
	}
	for _, candidate := range y.getClassNameCandidates(parts...) {
		if class := y.GetBluePrint(candidate); class != nil {
			typ = class
			if len(typ.GetFullTypeNames()) == 0 {
				typ = y.AddFullTypeNameFromMap(className, typ)
			}
			return typ
		}
	}
	if class := y.resolveImportedNestedBlueprint(parts...); class != nil {
		typ = class
		if len(typ.GetFullTypeNames()) == 0 {
			typ = y.AddFullTypeNameFromMap(className, typ)
		}
		return typ
	}
	if importType, ok := y.GetProgram().ReadImportType(className); ok && importType != nil {
		return importType
	}
	typ = y.CreateBlueprint(className, raw)
	if imported, ok := y.fullTypeNameMap[className]; ok {
		pkg := y.GetProgram().PkgName
		if pkg == "" {
			pkg = "main"
		}
		fallback := pkg + "." + className
		if strings.Join(imported, ".") != fallback {
			// A deferred explicit import can reach this fallback before its
			// package is bound. It must not also acquire the importing package's
			// guessed identity merely because that package compiled first.
			current := typ.GetFullTypeNames()
			names := make([]string, 0, len(current))
			for _, name := range current {
				if name != fallback {
					names = append(names, name)
				}
			}
			typ.SetFullTypeNames(names)
		}
	}
	typ = y.AddFullTypeNameFromMap(className, typ)
	return typ
}

func (y *singleFileBuilder) VisitPrimitiveType(raw javaparser.IPrimitiveTypeContext) ssa.Type {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.PrimitiveTypeContext)
	if i == nil {
		return nil
	}
	var t ssa.Type
	switch i.GetText() {
	case "boolean":
		t = ssa.CreateBooleanType()
	case "char", "short", "int", "long", "float", "double":
		t = ssa.CreateNumberType()
	case "byte":
		t = ssa.CreateByteType()
	default:
		t = ssa.CreateAnyType()
	}
	if text := i.GetText(); text != "" {
		t.AddFullTypeName(text)
	} else {
		t.AddFullTypeName(t.String())
	}
	return t
}

func (y *singleFileBuilder) VisitEnumDeclaration(raw javaparser.IEnumDeclarationContext, outClass *ssa.Blueprint) interface{} {
	return y.visitEnumDeclaration(raw, outClass, nil)
}
func (y *singleFileBuilder) visitEnumDeclaration(raw javaparser.IEnumDeclarationContext, outClass, local *ssa.Blueprint) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.EnumDeclarationContext)
	if i == nil {
		return nil
	}

	var mergedTemplate []string

	enumName := i.Identifier().GetText()
	class := outClass
	if local != nil {
		class = local
	} else if outClass == nil {
		class = y.CreateBlueprint(enumName, i.Identifier())
		class.SetKind(ssa.BlueprintClass)
		y.GetProgram().SetExportType(enumName, class)
	} else {
		className := outClass.Name + INNER_CLASS_SPLIT + enumName
		class = y.CreateBlueprint(className, i.Identifier())
		class.SetKind(ssa.BlueprintClass)
		outClass.RegisterStaticMember(enumName, class.Container(), false)
	}

	if len(y.selfPkgPath) != 0 {
		ftRaw := fmt.Sprintf("%s.%s", strings.Join(y.selfPkgPath[:len(y.selfPkgPath)-1], "."), class.Name)
		class = y.AddFullTypeNameRaw(ftRaw, class).(*ssa.Blueprint)
	}

	outerType := y.MarkedThisClassBlueprint
	y.MarkedThisClassBlueprint = class
	defer func() {
		y.MarkedThisClassBlueprint = outerType
	}()
	y.PushBlueprint(class)
	defer y.PopBlueprint()

	if i.IMPLEMENTS() != nil {
		mergedTemplate = append(mergedTemplate, i.TypeList().GetText())
	}

	if i.EnumBodyDeclarations() != nil {
		y.VisitEnumBodyDeclarations(i.EnumBodyDeclarations(), class)
	}

	if i.EnumConstants() != nil {
		y.VisitEnumConstants(i.EnumConstants(), class)
	}

	return nil
}

func (y *singleFileBuilder) VisitEnumConstants(raw javaparser.IEnumConstantsContext, class *ssa.Blueprint) {
	if y == nil || raw == nil || class == nil || y.IsStop() {
		return
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.EnumConstantsContext)
	if i == nil {
		return
	}
	allEnumConstant := i.AllEnumConstant()
	for _, enumConstant := range allEnumConstant {
		y.VisitEnumConstant(enumConstant, class)
	}

	for _, enumConstant := range allEnumConstant {
		constant, ok := enumConstant.(*javaparser.EnumConstantContext)
		if !ok || constant == nil || constant.Identifier() == nil {
			continue
		}
		// Each constant has its own source range. Building every constant under
		// the EnumConstants range made all constructor calls (and their argument
		// calls) share one code_range, so N findings collapsed onto one position.
		func() {
			recoverRange := y.SetRange(constant)
			defer recoverRange()

			enumName := constant.Identifier().GetText()
			obj := y.EmitMakeWithoutType(nil, nil)
			obj.SetType(class)
			value := ssa.Value(obj)
			if class.Constructor != nil || len(y.constructorOverloads[class]) != 0 {
				args := []ssa.Value{obj}
				args = append(args, y.VisitArguments(constant.Arguments())...)
				if constructed := y.callJavaConstructorWithOverload(class, args, false); !utils.IsNil(constructed) {
					value = constructed
				}
			}
			class.RegisterStaticMember(enumName, value)
		}()
	}
}

func (y *singleFileBuilder) VisitEnumConstant(raw javaparser.IEnumConstantContext, class *ssa.Blueprint) {
	if y == nil || raw == nil || class == nil || y.IsStop() {
		return
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.EnumConstantContext)
	if i == nil {
		return
	}

	for _, annotation := range i.AllAnnotation() {
		_ = annotation
	}

	if i.Identifier() == nil {
		return
	}

	name := i.Identifier().GetText()
	class.RegisterStaticMember(name, y.EmitValueOnlyDeclare(name))
}

func (y *singleFileBuilder) VisitEnumBodyDeclarations(raw javaparser.IEnumBodyDeclarationsContext, class *ssa.Blueprint) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	i, _ := raw.(*javaparser.EnumBodyDeclarationsContext)
	if i == nil {
		return
	}

	for _, ret := range i.AllClassBodyDeclaration() {
		y.VisitClassBodyDeclaration(ret, class)
	}
}

func (y *singleFileBuilder) VisitClassBodyDeclaration(
	raw javaparser.IClassBodyDeclarationContext,
	class *ssa.Blueprint,
) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}

	i, _ := raw.(*javaparser.ClassBodyDeclarationContext)
	if i == nil {
		return
	}

	if ret := i.Block(); ret != nil {
		block := ssa.DetachAST(ret)
		store := y.StoreFunctionBuilder()
		class.AddLazyBuilder(func() {
			y := y.forkForLazyBuild()
			switchHandler := y.SwitchFunctionBuilder(store)
			defer switchHandler()
			y.VisitBlock(block)
		})
	} else if ret := i.MemberDeclaration(); ret != nil {
		if class != nil {
			y.VisitMemberDeclaration(ret, i.Modifiers(), class)
		}
	}
	return
}

func (y *singleFileBuilder) VisitAnnotationTypeDeclaration(raw javaparser.IAnnotationTypeDeclarationContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.AnnotationTypeDeclarationContext)
	if i == nil {
		return nil
	}

	return nil
}

func (y *singleFileBuilder) VisitRecordDeclaration(raw javaparser.IRecordDeclarationContext) (string, []ssa.Value) {
	if y == nil || raw == nil || y.IsStop() {
		return "", nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.RecordDeclarationContext)
	if i == nil {
		return "", nil
	}

	return i.Identifier().GetText(), []ssa.Value{
		y.EmitConstInstPlaceholder(i.GetText()),
	}
}

func (y *singleFileBuilder) VisitMethodDeclaration(
	raw javaparser.IMethodDeclarationContext,
	class *ssa.Blueprint,
	modify javaparser.IModifiersContext,
) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.MethodDeclarationContext)
	if i == nil {
		return
	}

	key := i.Identifier().GetText()
	params, variadic := y.collectJavaFormalParameterSignatures(i.FormalParameters())
	funcName := y.javaStableCallableName("method", class, key, params, variadic, i)
	methodName := key
	newFunc := y.NewFunc(funcName)
	newFunc.SetMethodName(methodName)
	vs := y.VisitThrowsClause(i)
	newFunc.AddThrow(vs...)

	annotationFunc, defCallback, isStatic := y.VisitModifiers(modify)
	if isStatic {
		class.RegisterStaticMethodExact(key, newFunc)
	} else {
		class.RegisterNormalMethodExact(key, newFunc)
	}
	y.registerJavaMethodOverload(class, key, newFunc, params, variadic, isStatic)
	store := y.StoreFunctionBuilder()
	for _, def := range defCallback {
		log.Debugf("def: %s %s ", funcName, key)
		def(newFunc)
	}
	typeTypeOrVoid := ssa.DetachAST(i.TypeTypeOrVoid())
	formalParameters := ssa.DetachAST(i.FormalParameters())
	methodBody := ssa.DetachAST(i.MethodBody())
	newFunc.AddLazyBuilder(func() {
		y := y.forkForLazyBuild()
		log.Debugf("lazybuild: %s %s ", funcName, key)
		switchHandler := y.SwitchFunctionBuilder(store)
		defer switchHandler()
		y.FunctionBuilder = y.PushFunction(newFunc)
		if !isStatic {
			y.captureLocalClass(class)
		}
		if isStatic {
			y.SetType(y.VisitTypeTypeOrVoid(typeTypeOrVoid))
		}
		if !isStatic {
			this := y.NewParam("this", formalParameters)
			this.SetType(class)
		}
		y.MarkedThisClassBlueprint = class
		y.SetCurrentReturnType(y.VisitTypeTypeOrVoid(typeTypeOrVoid))
		y.VisitFormalParameters(formalParameters)
		y.VisitMethodBody(methodBody)
		y.Finish()
		// framework support for spring boot
		y.ResetUIModel()
		y.isInController = false
		newFunc.AddAnnotationFunc(annotationFunc...)
		y.FunctionBuilder = y.PopFunction()
		if len(annotationFunc) > 0 || len(defCallback) > 0 {
			log.Debugf("start to build annotation ref to def: %v", funcName)
		}
	})
	return
}

func (y *singleFileBuilder) VisitMethodBody(raw javaparser.IMethodBodyContext) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.MethodBodyContext)
	if i == nil {
		return
	}

	y.VisitBlock(i.Block())
}

func (y *singleFileBuilder) VisitTypeTypeOrVoid(raw javaparser.ITypeTypeOrVoidContext) ssa.Type {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.TypeTypeOrVoidContext)
	if i == nil {
		return nil
	}
	if ret := i.TypeType(); ret != nil {
		return y.VisitTypeType(ret)
	} else {
		return ssa.CreateAnyType()
	}

}

func (y *singleFileBuilder) VisitFormalParameterList(raw javaparser.IFormalParameterListContext) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.FormalParameterListContext)
	if i == nil {
		return
	}

	if parms := i.AllFormalParameter(); parms != nil {
		for _, param := range parms {
			y.VisitFormalParameter(param)
		}
	}
	if last := i.LastFormalParameter(); last != nil {
		y.VisitLastFormalParameter(last)
	}
}

func (y *singleFileBuilder) VisitReceiverParameter(raw javaparser.IReceiverParameterContext) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.ReceiverParameterContext)
	if i == nil {
		return
	}

	typeType := y.VisitTypeType(i.TypeType())
	_ = typeType
	// todo 接口的形参
}

func (y *singleFileBuilder) VisitFormalParameter(raw javaparser.IFormalParameterContext) (typeCallbacks, insCallbacks []func(ssa.Value)) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.FormalParameterContext)
	if i == nil {
		return
	}

	for _, modifier := range i.AllVariableModifier() {
		typeCallback, insCallback := y.VisitVariableModifier(modifier)
		typeCallbacks = append(typeCallbacks, typeCallback)
		insCallbacks = append(insCallbacks, insCallback)
	}
	typ := y.VisitTypeType(i.TypeType())
	name, _, bracketLevel := y.VisitVariableDeclaratorId(i.VariableDeclaratorId())
	typ = TypeAddBracketLevel(typ, bracketLevel)
	if name == "" {
		return
	}
	param := y.NewParam(name)
	if typ != nil {
		param.SetType(typ)
		if class, ok := ssa.ToBluePrintType(typ); ok && i.TypeType() != nil && bracketLevel == 0 {
			y.trackLocalCollection(param, y.newLocalCollection(class, i.TypeType().GetText(), true))
		}
	}

	if len(typeCallbacks) > 0 || len(insCallbacks) > 0 {
		if typ != nil && len(typeCallbacks) > 0 {
			typeValue := y.EmitTypeValue(typ)
			if typeValue != nil {
				for _, callback := range typeCallbacks {
					callback(typeValue)
				}
			}
		}
		for _, callback := range insCallbacks {
			callback(param)
		}
	}
	return
}

func (y *singleFileBuilder) VisitVariableDeclaratorId(raw javaparser.IVariableDeclaratorIdContext, wantVariable ...bool) (string, *ssa.Variable, int) {
	bracketLevel := 0
	if y == nil || raw == nil || y.IsStop() {
		return "", nil, bracketLevel
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	want := false
	if len(wantVariable) > 0 {
		want = wantVariable[0]
	}
	i, _ := raw.(*javaparser.VariableDeclaratorIdContext)
	if i == nil {
		return "", nil, bracketLevel
	}

	bracketLevel = len(i.AllLBRACK())

	name := i.Identifier().GetText()
	if name == "" {
		return "", nil, bracketLevel
	}

	if want {
		return name, y.CreateVariable(name), bracketLevel
	}

	return name, nil, bracketLevel
}

func (y *singleFileBuilder) VisitLastFormalParameter(raw javaparser.ILastFormalParameterContext) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.LastFormalParameterContext)
	if i == nil {
		return
	}

	for _, modifier := range i.AllVariableModifier() {
		y.VisitVariableModifier(modifier)
	}

	for _, annotation := range i.AllAnnotation() {
		//todo annotation
		log.Warn("TBD: Annotation in VisitLastFormalParameter")
		log.Warn("TBD: Annotation in VisitLastFormalParameter")
		log.Warn("TBD: Annotation in VisitLastFormalParameter")
		log.Warn("TBD: Annotation in VisitLastFormalParameter")
		log.Warn("TBD: Annotation in VisitLastFormalParameter")
		_ = annotation
		//y.VisitAnnotation(annotation)
	}
	typeType := y.VisitTypeType(i.TypeType())
	formalParams, _, bracketLevel := y.VisitVariableDeclaratorId(i.VariableDeclaratorId())
	typeType = TypeAddBracketLevel(typeType, bracketLevel)
	isVariadic := i.ELLIPSIS()
	_ = isVariadic
	param := y.NewParam(formalParams)
	if typeType != nil {
		param.SetType(typeType)
	}
}

func (y *singleFileBuilder) VisitVariableModifier(raw javaparser.IVariableModifierContext) (typeCallback, insCallback func(ssa.Value)) {
	typeCallback = func(ssa.Value) {}
	insCallback = func(ssa.Value) {}

	if y == nil || raw == nil || y.IsStop() {
		return
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.VariableModifierContext)
	if i == nil {
		return
	}

	if i.FINAL() != nil {
		return
	}
	return y.VisitAnnotation(i.Annotation())
}

func (y *singleFileBuilder) VisitQualifiedNameList(raw javaparser.IQualifiedNameListContext) [][]string {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.QualifiedNameListContext)
	if i == nil {
		return nil
	}

	qualifiedNames := make([][]string, 0, len(i.AllQualifiedName()))
	for _, qualifiedName := range i.AllQualifiedName() {
		names := y.VisitQualifiedName(qualifiedName)
		if len(names) == 0 {
			continue
		}
		qualifiedNames = append(qualifiedNames, names)
	}
	return qualifiedNames
}

func (y *singleFileBuilder) VisitConstructorDeclaration(raw javaparser.IConstructorDeclarationContext, class *ssa.Blueprint) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.ConstructorDeclarationContext)
	if i == nil {
		return
	}

	key := i.Identifier().GetText()
	params, variadic := y.collectJavaFormalParameterSignatures(i.FormalParameters())
	funcName := y.javaStableCallableName("constructor", class, key, params, variadic, i)
	newFunc := y.NewFunc(funcName)
	newFunc.SetMethodName(key)
	y.registerJavaConstructorOverload(class, newFunc, params, variadic)
	if class.Constructor == nil {
		class.Constructor = newFunc
		class.RegisterMagicMethod(ssa.Constructor, newFunc)
	}
	newFunc.AddThrow(y.VisitThrowsClause(i)...)
	store := y.StoreFunctionBuilder()
	formalParameters := ssa.DetachAST(i.FormalParameters())
	block := ssa.DetachAST(i.Block())
	newFunc.AddLazyBuilder(func() {
		y := y.forkForLazyBuild()
		switchHandler := y.SwitchFunctionBuilder(store)
		defer switchHandler()
		y.FunctionBuilder = y.PushFunction(newFunc)
		y.captureLocalClass(class)
		{
			y.NewParam("$this")
			container := y.EmitEmptyContainer()
			variable := y.CreateVariable("this")
			y.AssignVariable(variable, container)
			container.SetType(class)
			y.VisitFormalParameters(formalParameters)
			y.VisitBlock(block)
			y.EmitReturn([]ssa.Value{container})
			y.Finish()
		}
		y.FunctionBuilder = y.PopFunction()
	})
}

type Ithrows interface {
	THROWS() antlr.TerminalNode
	QualifiedNameList() javaparser.IQualifiedNameListContext
}

func (y *singleFileBuilder) VisitThrowsClause(i Ithrows) []ssa.Value {
	if i.THROWS() == nil {
		return nil
	}
	vs := make([]ssa.Value, 0)
	iNameList := i.QualifiedNameList()
	nameList, _ := iNameList.(*javaparser.QualifiedNameListContext)
	for _, qual := range nameList.AllQualifiedName() {
		recover := y.SetRange(qual)

		names := y.VisitQualifiedName(qual)
		name := strings.Join(names, ".")
		typ := ssa.NewBasicType(ssa.ErrorTypeKind, names[len(names)-1])
		typ.AddFullTypeName(name)
		value := y.EmitConstInstPlaceholder(name)
		value.SetType(typ)
		vs = append(vs, value)

		recover()
	}
	return vs
}

// Instance bodies in a local class may read effectively final variables
// of the enclosing method. Do not capture a name that denotes a member.
func (y *singleFileBuilder) captureLocalClass(class *ssa.Blueprint) {
	if y.localTypes == nil || y.localTypes.class != class {
		return
	}
	y.CaptureByValue = func(name string) bool {
		return name != "this" && name != "super" && class.GetNormalMember(name) == nil && class.GetStaticMember(name) == nil
	}
}

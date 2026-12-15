package java2ssa

import (
	"github.com/yaklang/yaklang/common/utils"
	javaparser "github.com/yaklang/yaklang/common/yak/java/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (y *singleFileBuilder) VisitInterfaceDeclaration(raw javaparser.IInterfaceDeclarationContext) ssa.Value {
	return y.visitInterfaceDeclaration(raw, nil)
}
func (y *singleFileBuilder) visitInterfaceDeclaration(raw javaparser.IInterfaceDeclarationContext, owner *ssa.Blueprint) ssa.Value {
	return y.visitInterfaceType(raw, owner, nil)
}
func (y *singleFileBuilder) visitInterfaceType(raw javaparser.IInterfaceDeclarationContext, owner, local *ssa.Blueprint) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return y.EmitEmptyContainer()
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.InterfaceDeclarationContext)
	if i == nil {
		return y.EmitEmptyContainer()
	}

	name := i.Identifier().GetText()
	if owner != nil {
		name = owner.Name + INNER_CLASS_SPLIT + name
	}
	blueprint := local
	if blueprint == nil {
		blueprint = y.CreateBlueprint(name, i.Identifier())
		if owner == nil {
			y.GetProgram().SetExportType(name, blueprint)
		} else {
			owner.RegisterStaticMember(i.Identifier().GetText(), blueprint.Container(), false)
		}
	}
	blueprint.SetKind(ssa.BlueprintInterface)
	var extendNames []string
	tokenMap := make(map[string]ssa.CanStartStopToken)
	if i.EXTENDS() != nil {
		for _, extend := range i.AllTypeList() {
			extendName := extend.GetText()
			extendNames = append(extendNames, extendName)
			tokenMap[extendName] = ssa.NewTextRangeToken(extend)
		}
	}

	store := y.StoreFunctionBuilder()
	linkHierarchy := func(declareMissing bool) {
		y := y.forkForLazyBuild()
		switchHandler := y.SwitchFunctionBuilder(store)
		defer switchHandler()

		for _, extendName := range extendNames {
			bp := y.GetBluePrint(extendName)
			if utils.IsNil(bp) && declareMissing {
				bp = y.CreateBlueprint(extendName, tokenMap[extendName])
				y.AddFullTypeNameForAllImport(extendName, bp)
			}
			if utils.IsNil(bp) {
				continue
			}
			bp.SetKind(ssa.BlueprintInterface)
			blueprint.AddParentBlueprint(bp)
		}
	}
	// Interface inheritance must exist before either library in a cycle
	// builds method bodies. See registerJavaHierarchyTask.
	y.registerJavaHierarchyTask(blueprint, func() { linkHierarchy(false) })
	blueprint.AddLazyBuilder(func() { linkHierarchy(true) })
	previous := y.MarkedThisClassBlueprint
	y.MarkedThisClassBlueprint = blueprint
	defer func() {
		y.MarkedThisClassBlueprint = previous
	}()
	y.VisitInterfaceBody(i.InterfaceBody().(*javaparser.InterfaceBodyContext), blueprint)
	container := blueprint.Container()
	return container
}

func (y *singleFileBuilder) VisitInterfaceBody(c *javaparser.InterfaceBodyContext, this *ssa.Blueprint) interface{} {
	if y == nil || c == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(c)
	defer recoverRange()

	for _, decIf := range c.AllInterfaceBodyDeclaration() {
		memberRaw, ok := decIf.(*javaparser.InterfaceBodyDeclarationContext)
		if !ok {
			continue
		}

		cbs, defs, isStatic := y.VisitModifiers(memberRaw.Modifiers())
		_ = isStatic

		recv, ok := memberRaw.InterfaceMemberDeclaration().(*javaparser.InterfaceMemberDeclarationContext)
		if !ok {
			continue
		}
		if ret := recv.RecordDeclaration(); ret != nil {
			recoverRange := y.SetRange(ret)
			defer recoverRange()
			record := ret.(*javaparser.RecordDeclarationContext)
			if name, vals := y.VisitRecordDeclaration(record); name != "" {
				for _, val := range vals {
					if val != nil {
						for _, cb := range cbs {
							cb(val)
						}
						for _, def := range defs {
							def(val)
						}
					}
					// TODO: record in interface
					// handler(name, val)
				}
			}
		} else if ret := recv.ConstDeclaration(); ret != nil {
			recoverRange := y.SetRange(ret)
			defer recoverRange()
			member := ret.(*javaparser.ConstDeclarationContext)
			valType := y.VisitTypeType(member.TypeType())
			if valType != nil {

			}
			for _, constDec := range member.AllConstantDeclarator() {
				name, vals := y.VisitConstantDeclarator(constDec.(*javaparser.ConstantDeclaratorContext))
				if name == "" {
					continue
				}
				for _, val := range vals {
					val.SetType(valType)
					if val != nil {
						for _, cb := range cbs {
							cb(val)
						}
						for _, def := range defs {
							def(val)
						}
					}
					// TODO: const  in interface
					// handler(name, val)
				}
			}
		} else if ret := recv.InterfaceMethodDeclaration(); ret != nil {
			recoverRange := y.SetRange(ret)
			defer recoverRange()
			raw := ret.(*javaparser.InterfaceMethodDeclarationContext)
			if raw == nil {
				continue
			}
			var insCallbacks, defCallbacks []func(ssa.Value)
			isStatic := false
			for _, modRaw := range raw.AllInterfaceMethodModifier() {
				ins, ok := modRaw.(*javaparser.InterfaceMethodModifierContext)
				if !ok {
					continue
				}
				if ins.STATIC() != nil {
					isStatic = true
				}
				if ins.Annotation() != nil {
					insCallback, defCallback := y.VisitAnnotation(ins.Annotation())
					if insCallback != nil {
						insCallbacks = append(insCallbacks, insCallback)
					}
					if defCallback != nil {
						defCallbacks = append(defCallbacks, defCallback)
					}
				}
			}

			member, ok := raw.InterfaceCommonBodyDeclaration().(*javaparser.InterfaceCommonBodyDeclarationContext)
			if !ok {
				continue
			}
			{
				recoverRange := y.SetRange(member)
				defer recoverRange()
			}

			params, variadic := y.collectJavaFormalParameterSignatures(member.FormalParameters())
			fakeFunc := y.NewFunc(member.Identifier().GetText())
			y.registerJavaMethodOverload(this, member.Identifier().GetText(), fakeFunc, params, variadic, isStatic)
			fakeFunc.SetMethodName(member.Identifier().GetText())
			fakeFunc.AddThrow(y.VisitThrowsClause(member)...)
			y.FunctionBuilder = y.PushFunction(fakeFunc)
			thisPara := y.NewParam("this", raw)
			thisPara.SetType(this)
			y.VisitFormalParameters(member.FormalParameters())
			y.VisitMethodBody(member.MethodBody())
			// A default method can terminate by throwing. Only synthesize a
			// result for an open block. EmitReturn registers the return ID.
			if len(fakeFunc.Return) == 0 && !y.IsBlockFinish() {
				retVal := y.EmitUndefined("")
				if t := y.VisitTypeTypeOrVoid(member.TypeTypeOrVoid()); t != nil {
					retVal.SetType(t)
				}
				y.EmitReturn([]ssa.Value{retVal})
			}
			y.Finish()
			y.FunctionBuilder = y.PopFunction()

			for _, anno := range member.AllAnnotation() {
				ins, def := y.VisitAnnotation(anno)
				if ins != nil {
					insCallbacks = append(insCallbacks, ins)
				}
				if def != nil {
					defCallbacks = append(defCallbacks, def)
				}
			}

			memberName := member.Identifier().GetText()
			val := fakeFunc
			for _, ins := range insCallbacks {
				ins(val)
			}
			for _, def := range defCallbacks {
				def(val)
			}
			for _, cb := range cbs {
				cb(val)
			}
			for _, def := range defs {
				def(val)
			}
			this.AddMethod(memberName, val)
			// handler(memberName, val)
		} else if ret := recv.GenericInterfaceMethodDeclaration(); ret != nil {
			recoverRange := y.SetRange(ret)
			defer recoverRange()
			raw, ok := ret.(*javaparser.GenericInterfaceMethodDeclarationContext)
			if !ok {
				continue
			}
			var insCallbacks, defCallbacks []func(ssa.Value)
			for _, modRaw := range raw.AllInterfaceMethodModifier() {
				ins, ok := modRaw.(*javaparser.InterfaceMethodModifierContext)
				if !ok {
					continue
				}
				if ins.Annotation() != nil {
					insCallback, defCallback := y.VisitAnnotation(ins.Annotation())
					if insCallback != nil {
						insCallbacks = append(insCallbacks, insCallback)
					}
					if defCallback != nil {
						defCallbacks = append(defCallbacks, defCallback)
					}
				}
			}

			member, ok := raw.InterfaceCommonBodyDeclaration().(*javaparser.InterfaceCommonBodyDeclarationContext)
			if !ok {
				continue
			}
			{
				recoverRange := y.SetRange(member)
				defer recoverRange()
			}
			for _, anno := range member.AllAnnotation() {
				ins, def := y.VisitAnnotation(anno)
				if ins != nil {
					insCallbacks = append(insCallbacks, ins)
				}
				if def != nil {
					defCallbacks = append(defCallbacks, def)
				}
			}

			memberName := member.Identifier().GetText()
			val := y.EmitUndefined(memberName)
			for _, ins := range insCallbacks {
				ins(val)
			}
			for _, def := range defCallbacks {
				def(val)
			}
		} else if ret := recv.InterfaceDeclaration(); ret != nil {
			y.VisitInterfaceDeclaration(ret.(*javaparser.InterfaceDeclarationContext))
		} else if ret := recv.AnnotationTypeDeclaration(); ret != nil {

		} else if ret := recv.ClassDeclaration(); ret != nil {
			y.VisitClassDeclaration(ret.(*javaparser.ClassDeclarationContext), this)
		} else if ret := recv.EnumDeclaration(); ret != nil {
			y.VisitEnumDeclaration(ret, this)
		}
	}

	return nil
}

func (y *singleFileBuilder) VisitConstantDeclarator(c *javaparser.ConstantDeclaratorContext) (string, []ssa.Value) {
	if y == nil || c == nil || y.IsStop() {
		return "", nil
	}
	recoverRange := y.SetRange(c)
	defer recoverRange()

	name := c.Identifier().GetText()
	initVal := y.VisitVariableInitializer(c.VariableInitializer())
	var results []ssa.Value
	if initVal != nil {
		results = append(results, initVal)
	}
	if dim := len(c.AllLBRACK()); dim > 0 {
		// array
		var m ssa.Value
		if initVal != nil {
			m = initVal
		}
		for i := 0; i < dim; i++ {
			if m == nil {
				m = y.EmitMakeWithoutType(y.EmitConstInstPlaceholder(0), y.EmitConstInstPlaceholder(0))
			} else {
				m = y.EmitMakeSlice(m, y.EmitConstInstPlaceholder(0), y.EmitConstInstPlaceholder(0), y.EmitConstInstPlaceholder(0))
			}
		}
		if m != nil {
			results = append(results, m)
		}
	}
	return name, results
}

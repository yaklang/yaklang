package objc2ssa

import (
	"github.com/yaklang/antlr/v4"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	objcparser "github.com/yaklang/yaklang/common/yak/objc/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type ConstKind string

const (
	VARIABLE_KIND ConstKind = "variable"
	NORMAL_KIND   ConstKind = "normal"
	PARAM_KIND    ConstKind = "param"
	FUNC_KIND     ConstKind = "func"
)

func (b *astbuilder) build(ast *objcparser.CompilationUnitContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	exportHandler := func() {
		// Types are already written to ExportType during prebuild (SetExportType).
		// Re-copying via GetStructAll/GetAliasAll is a no-op; only sync globals.
		lib := b.GetProgram()
		if lib.GlobalVariablesBlueprint == nil {
			return
		}
		container := lib.GlobalVariablesBlueprint.Container()
		if container == nil {
			return
		}
		for key, val := range container.GetAllMember() {
			lib.SetExportValue(key.String(), val)
		}
	}

	if b.PreHandler() {
		if unit := ast.TranslationUnit(); unit != nil {
			b.prebuildTranslationUnit(unit.(*objcparser.TranslationUnitContext))
		}
		exportHandler()
		ssa.ReleaseASTRoot(ast)
	} else {
		if unit := ast.TranslationUnit(); unit != nil {
			b.buildTranslationUnit(unit.(*objcparser.TranslationUnitContext))
		}
	}
}

func (b *astbuilder) prebuildTranslationUnit(ast *objcparser.TranslationUnitContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	for _, e := range ast.AllExternalDeclaration() {
		b.prebuildExternalDeclaration(e.(*objcparser.ExternalDeclarationContext))
	}
}

func (b *astbuilder) prebuildExternalDeclaration(ast *objcparser.ExternalDeclarationContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if unit := ast.TranslationUnit(); unit != nil {
		b.prebuildTranslationUnit(unit.(*objcparser.TranslationUnitContext))
		return
	}
	if b.prebuildObjCExternalDeclaration(ast) {
		return
	}
	if fod := ast.FunctionOrDeclaration(); fod != nil {
		b.buildFunctionOrDeclaration(fod.(*objcparser.FunctionOrDeclarationContext))
		return
	}
	b.buildExternalDeclaration(ast)
}

func (b *astbuilder) buildTranslationUnit(ast *objcparser.TranslationUnitContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	for _, e := range ast.AllExternalDeclaration() {
		b.buildExternalDeclaration(e.(*objcparser.ExternalDeclarationContext))
	}
}

func (b *astbuilder) buildExternalDeclaration(ast *objcparser.ExternalDeclarationContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if ast.ObjcTopLevelDeclaration() != nil {
		// Prebuilt blueprints, members, methods, and lazy method bodies.
		return
	}
	if ast.ObjcImportDeclaration() != nil {
		// @import is compiled at the project dependency-graph layer
		// (CompileUnitDependencies); the TU body has no local SSA work.
		return
	}
	if ast.CppNamespaceDefinition() != nil {
		if ns, ok := ast.CppNamespaceDefinition().(*objcparser.CppNamespaceDefinitionContext); ok {
			b.cppBuildNamespaceDefinition(ns)
		}
		return
	}
	if ast.CppClassDeclaration() != nil {
		if c, ok := ast.CppClassDeclaration().(*objcparser.CppClassDeclarationContext); ok {
			b.cppBuildClassDeclaration(c)
		}
		return
	}
	if ast.CppStructDeclaration() != nil {
		if c, ok := ast.CppStructDeclaration().(*objcparser.CppStructDeclarationContext); ok {
			b.cppBuildStructDeclaration(c)
		}
		return
	}
	if ast.CppTemplateDeclaration() != nil {
		if t, ok := ast.CppTemplateDeclaration().(*objcparser.CppTemplateDeclarationContext); ok {
			b.cppBuildTemplateDeclaration(t)
		}
		return
	}
	if ast.CppUsingDeclaration() != nil {
		if u, ok := ast.CppUsingDeclaration().(*objcparser.CppUsingDeclarationContext); ok {
			b.cppBuildUsingDeclaration(u)
		}
		return
	}
	if ast.CppConstructorDeclaration() != nil {
		if c, ok := ast.CppConstructorDeclaration().(*objcparser.CppConstructorDeclarationContext); ok {
			b.cppBuildOutOfClassConstructor(c)
		}
		return
	}
	if ast.CppDestructorDeclaration() != nil {
		if c, ok := ast.CppDestructorDeclaration().(*objcparser.CppDestructorDeclarationContext); ok {
			b.cppBuildOutOfClassDestructor(c)
		}
		return
	}
	if unit := ast.TranslationUnit(); unit != nil {
		b.buildTranslationUnit(unit.(*objcparser.TranslationUnitContext))
	} else if fod := ast.FunctionOrDeclaration(); fod != nil {
		b.buildFunctionOrDeclaration(fod.(*objcparser.FunctionOrDeclarationContext))
	} else if e := ast.Expression(); e != nil {
		b.buildExpression(e.(*objcparser.ExpressionContext), false)
	} else if ds := ast.DeclarationSpecifier(); ds != nil {
		b.buildDeclarationSpecifier(ds.(*objcparser.DeclarationSpecifierContext))
	} else if mce := ast.MacroCallExpression(); mce != nil {
		b.buildMacroCallExpression(mce.(*objcparser.MacroCallExpressionContext))
	} else if mcs := ast.MacroCallStatement(); mcs != nil {
		b.buildMacroCallStatement(mcs.(*objcparser.MacroCallStatementContext))
	}
}

func (b *astbuilder) buildFunctionOrDeclaration(ast *objcparser.FunctionOrDeclarationContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if es := ast.EnumSpecifier(); es != nil {
		b.buildEnumSpecifier(es.(*objcparser.EnumSpecifierContext))
		return
	}

	rest, _ := ast.FunctionOrDeclarationRest().(*objcparser.FunctionOrDeclarationRestContext)
	if rest != nil && rest.CompoundStatement() != nil {
		b.buildFunctionFromDeclarator(ast.DeclarationSpecifier(), ast.Declarator(), rest.DeclarationList(), rest.CompoundStatement())
		return
	}
	if ds := ast.DeclarationSpecifier(); ds != nil {
		ssatype := b.buildDeclarationSpecifier(ds.(*objcparser.DeclarationSpecifierContext))
		if de := ast.Declarator(); de != nil {
			decl := de.(*objcparser.DeclaratorContext)
			kind := VARIABLE_KIND
			if cIsFunctionPrototypeDeclarator(decl) {
				kind = FUNC_KIND
			}
			if kind == FUNC_KIND {
				name := cppQualifiedContextText(decl.DirectDeclarator())
				if name == "" && decl.DirectDeclarator() != nil {
					name = decl.DirectDeclarator().Identifier(0).GetText()
				}
				name = b.cppQualifyDeclName(name)
				fn := b.fileFunction(ds, name, false)
				b.AssignVariable(b.CreateLocalVariable(name), fn)
			} else {
				var init objcparser.IInitializerContext
				if rest != nil {
					init = rest.Initializer()
				}
				b.declareFileObject(ds, decl, init, ssatype)
			}
			if rest != nil {
				for _, extra := range rest.AllInitDeclarator() {
					if d, ok := extra.Declarator().(*objcparser.DeclaratorContext); ok && !cIsFunctionPrototypeDeclarator(d) {
						b.declareFileObject(ds, d, extra.Initializer(), ssatype)
					} else {
						b.buildInitDeclarator(extra.(*objcparser.InitDeclaratorContext), ssatype)
					}
				}
			}
		}
	}
}

// For a definition R f(T *arg) the grammar can consume "R f" as the
// declaration specifier and parse "(T *arg)" as a parenthesized declarator.
// In that case the inner identifier names the parameter, not the function.
func (b *astbuilder) pointerParamDefinition(ds objcparser.IDeclarationSpecifierContext, decl *objcparser.DeclaratorContext) (string, ssa.Type, ssa.Type) {
	if ds == nil || ds.Identifier() == nil || ds.TypeSpecifier() == nil || ds.TypeSpecifier().TypedefName() == nil {
		return "", nil, nil
	}
	d := decl.DirectDeclarator()
	if d == nil || d.Pointer() == nil || d.Identifier(0) == nil || d.DirectDeclarator() == nil || len(d.AllDeclaratorSuffix()) != 0 {
		return "", nil, nil
	}
	resolve := func(name string) ssa.Type {
		if typ := b.lookupTypedef(name); typ != nil {
			return typ
		}
		return ssa.CreateAnyType()
	}
	return ds.TypeSpecifier().TypedefName().GetText(), resolve(ds.Identifier().GetText()), declaredPointerType(resolve(d.Identifier(0).GetText()), d.Pointer())
}

// A definition R f(T arg) may be parsed as a grouped declarator
// "T" followed by a bare gcc extension "arg". Only reclassify it when
// R and T are known typedefs and this declaration actually has a body.
func (b *astbuilder) groupedValueParameter(ds objcparser.IDeclarationSpecifierContext, de *objcparser.DeclaratorContext) (string, ssa.Type, string, ssa.Type) {
	if ds == nil || ds.Identifier() == nil || ds.TypeSpecifier() == nil || ds.TypeSpecifier().TypedefName() == nil || de.Pointer() != nil {
		return "", nil, "", nil
	}
	d := de.DirectDeclarator()
	if d == nil || len(d.AllDeclaratorSuffix()) != 0 || d.Declarator() == nil {
		return "", nil, "", nil
	}
	inner := d.Declarator()
	base := inner.DirectDeclarator()
	ext := inner.AllGccDeclaratorExtension()
	if inner.Pointer() != nil || base == nil || len(base.AllIdentifier()) != 1 || len(base.AllDeclaratorSuffix()) != 0 || len(ext) != 1 || ext[0].Identifier() == nil || ext[0].GetText() != ext[0].Identifier().GetText() {
		return "", nil, "", nil
	}
	result, param := b.lookupTypedef(ds.Identifier().GetText()), b.lookupTypedef(base.Identifier(0).GetText())
	if result == nil || param == nil {
		return "", nil, "", nil
	}
	return ds.TypeSpecifier().TypedefName().GetText(), result, ext[0].Identifier().GetText(), param
}

func (b *astbuilder) buildFunctionFromDeclarator(
	ds objcparser.IDeclarationSpecifierContext,
	de objcparser.IDeclaratorContext,
	dl objcparser.IDeclarationListContext,
	body objcparser.ICompoundStatementContext,
) {
	var paramTypes ssa.Types
	decl, ok := de.(*objcparser.DeclaratorContext)
	if !ok || decl == nil {
		return
	}
	if b.cppTryOutOfClassMethod(ds, decl, body) {
		return
	}
	name, retType, pointerParam := b.pointerParamDefinition(ds, decl)
	var valueParam string
	var valueType ssa.Type
	if name == "" && body != nil {
		name, retType, valueParam, valueType = b.groupedValueParameter(ds, decl)
	}
	if name != "" {
		name = b.cppQualifyDeclName(name)
	}
	var newFunc *ssa.Function
	if name != "" {
		newFunc = b.fileFunction(ds, name, true)
	} else {
		if spec, ok := ds.(*objcparser.DeclarationSpecifierContext); ok {
			retType = b.buildDeclarationSpecifier(spec)
		}
		if cIsFunctionPrototypeDeclarator(decl) {
			fnName := cppQualifiedContextText(decl.DirectDeclarator())
			if fnName == "" && decl.DirectDeclarator() != nil && decl.DirectDeclarator().Identifier(0) != nil {
				fnName = decl.DirectDeclarator().Identifier(0).GetText()
			}
			fnName = b.cppQualifyDeclName(fnName)
			newFunc = b.fileFunction(ds, fnName, true)
		} else {
			_, base, _ := b.buildDeclarator(decl, FUNC_KIND)
			if newFunc, ok = ssa.ToFunction(base); !ok {
				return
			}
		}
	}
	funcName := newFunc.GetName()
	hitDefinedFunction := false
	MarkedFunctionType := b.GetMarkedFunction()
	handleFunctionType := func(fun *ssa.Function) {
		fun.ParamLength = len(fun.Params)
		fun.SetType(ssa.NewFunctionType("", paramTypes, retType, false))
		fun.Type.IsMethod = false
		if MarkedFunctionType == nil {
			return
		}
		if len(fun.Params) != len(MarkedFunctionType.Parameter) {
			return
		}
		for i, p := range fun.Params {
			val, ok := fun.GetValueById(p)
			if !ok {
				continue
			}
			val.SetType(MarkedFunctionType.Parameter[i])
		}
		hitDefinedFunction = true
	}
	if funcName != "" {
		variable := b.CreateLocalVariable(funcName)
		b.AssignVariable(variable, newFunc)
	}
	store := b.StoreFunctionBuilder()
	capturedDecl := ssa.DetachAST(decl)
	capturedDL := ssa.DetachAST(dl)
	capturedBody := ssa.DetachAST(body)
	capturedNS := cppCloneStrings(b.cppNamespaces)
	capturedClasses := cppCloneBlueprints(b.cppClassStack)
	capturedTemplates := cppCloneTypes(b.cppTemplateTypes)
	log.Debugf("add function funcName = %s", funcName)
	newFunc.AddLazyBuilder(func() {
		log.Debugf("build function funcName = %s", funcName)
		switchHandler := b.SwitchFunctionBuilder(store)
		prevNS := b.cppNamespaces
		prevClasses := b.cppClassStack
		prevTemplates := b.cppTemplateTypes
		b.cppNamespaces = cppCloneStrings(capturedNS)
		b.cppClassStack = cppCloneBlueprints(capturedClasses)
		b.cppTemplateTypes = cppCloneTypes(capturedTemplates)
		defer func() {
			b.cppNamespaces = prevNS
			b.cppClassStack = prevClasses
			b.cppTemplateTypes = prevTemplates
			switchHandler()
			if tph := b.tpHandler[newFunc.GetName()]; tph != nil {
				tph()
				delete(b.tpHandler, newFunc.GetName())
			}
		}()
		b.FunctionBuilder = b.PushFunction(newFunc)
		b.SupportClosure = false
		if valueParam != "" {
			p := b.NewParam(valueParam)
			p.SetType(valueType)
			paramTypes = ssa.Types{valueType}
		} else if pointerParam != nil {
			_, param, _ := b.buildDeclarator(capturedDecl, PARAM_KIND)
			if !utils.IsNil(param) {
				param.SetType(pointerParam)
				paramTypes = ssa.Types{pointerParam}
			}
		} else {
			_, _, paramTypes = b.buildDeclarator(capturedDecl, FUNC_KIND)
		}
		handleFunctionType(b.Function)
		if hitDefinedFunction {
			b.MarkedFunctions = append(b.MarkedFunctions, newFunc)
		}
		if capturedDL != nil {
			if list, ok := capturedDL.(*objcparser.DeclarationListContext); ok {
				b.buildDeclarationList(list)
			}
		}
		if capturedBody != nil {
			if c, ok := capturedBody.(*objcparser.CompoundStatementContext); ok {
				b.buildCompoundStatement(c)
			}
		}
		b.Finish()
		b.FunctionBuilder = b.PopFunction()
	}, false)
}

func (b *astbuilder) buildFunctionDefinition(ast *objcparser.FunctionDefinitionContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()
	b.buildFunctionFromDeclarator(ast.DeclarationSpecifier(), ast.Declarator(), ast.DeclarationList(), ast.CompoundStatement())
}

func (b *astbuilder) buildDirectDeclarator(ast *objcparser.DirectDeclaratorContext, kinds ...ConstKind) (*ssa.Variable, ssa.Value, ssa.Types) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	var ssatypes ssa.Types

	kind := NORMAL_KIND
	if len(kinds) > 0 {
		kind = kinds[0]
	}

	// '(' Identifier pointer directDeclarator ')' — unexpanded WINAPI *name
	if p := ast.Pointer(); p != nil {
		if inner := ast.DirectDeclarator(); inner != nil {
			variable, value, types := b.buildDirectDeclarator(inner.(*objcparser.DirectDeclaratorContext), kind)
			b.applyPointerModifiers(p.(*objcparser.PointerContext), value)
			for _, suffix := range ast.AllDeclaratorSuffix() {
				variable, value, types = b.buildDeclaratorSuffix(suffix.(*objcparser.DeclaratorSuffixContext), variable, value, types, kind)
			}
			return variable, value, types
		}
	}

	// directDeclarator: Identifier ('.' Identifier)* declaratorSuffix*
	if id := ast.Identifier(0); id != nil {
		// Identifier 鏈韩鍙槸涓€涓悕瀛楋紝涓嶆牴鎹?kind 鍒涘缓鍊?
		// 鏍规嵁 declaratorSuffix 鐨勭被鍨嬫潵鍐冲畾濡備綍鏋勫缓
		identifierName := cppQualifiedContextText(ast)
		if identifierName == "" {
			identifierName = id.GetText()
		}
		var variable *ssa.Variable
		var value ssa.Value

		// 鍏堝鐞嗗熀纭€ Identifier锛屾牴鎹槸鍚︽湁 suffix 鏉ュ喅瀹氬垵濮嬪€?
		suffixes := ast.AllDeclaratorSuffix()
		if len(suffixes) == 0 {
			// Dotted field-name macros: `ev_.ev_io.ev_io_next`.
			identifierName = ast.GetText()
			return b.buildIdentifierDeclarator(identifierName, kind)
		}

		// 鏈?suffix锛屽厛鍒涘缓鍩虹鏍囪瘑绗︼紝鐒跺悗閫愪釜澶勭悊 suffix
		// 绗竴涓?suffix 鍐冲畾鍩虹绫诲瀷
		firstSuffix := suffixes[0].(*objcparser.DeclaratorSuffixContext)
		if firstSuffix.ArraySuffix() != nil {
			// 鏁扮粍绫诲瀷锛氬厛鍒涘缓鍙橀噺鍚嶏紝鐒跺悗澶勭悊鏁扮粍缁村害
			if kind == PARAM_KIND {
				return nil, b.NewParam(identifierName), nil
			}
			if kind == VARIABLE_KIND {
				variable = b.CreateLocalVariable(identifierName)
			}
		} else if firstSuffix.FunctionSuffix() != nil {
			// 鍑芥暟绫诲瀷锛氭牴鎹?kind 鍒涘缓鍑芥暟
			// 閲嶇敤 buildIdentifierDeclarator 鐨勯€昏緫锛屽彧鍙?value 閮ㄥ垎
			_, value, _ = b.buildIdentifierDeclarator(identifierName, kind)
			if kind == FUNC_KIND && b.PreHandler() {
				// Prebuild only needs the Function object. Parameter NewParam calls belong
				// in the lazy body (after PushFunction); skipping here avoids orphan params
				// on the file-level builder and a redundant parameter-list walk.
				return variable, value, nil
			}
		} else {
			// 鏈煡绫诲瀷锛屼娇鐢ㄩ粯璁ゅ鐞?
			value = b.EmitConstInst(identifierName)
		}

		// 閫愪釜澶勭悊 declaratorSuffix*
		for _, suffix := range suffixes {
			variable, value, ssatypes = b.buildDeclaratorSuffix(suffix.(*objcparser.DeclaratorSuffixContext), variable, value, ssatypes, PARAM_KIND)
		}
		return variable, value, ssatypes
	}

	// directDeclarator: macroCallExpression declaratorSuffix*
	if mce := ast.MacroCallExpression(); mce != nil {
		// 澶勭悊瀹忚皟鐢ㄨ〃杈惧紡锛堟殏鏃朵綔涓烘櫘閫氭爣璇嗙澶勭悊锛?
		value := b.buildMacroCallExpression(mce.(*objcparser.MacroCallExpressionContext))
		var variable *ssa.Variable
		if kind == VARIABLE_KIND {
			variable = b.CreateLocalVariable(value.GetName())
		}
		// 閫愪釜澶勭悊 declaratorSuffix*
		for _, suffix := range ast.AllDeclaratorSuffix() {
			variable, value, ssatypes = b.buildDeclaratorSuffix(suffix.(*objcparser.DeclaratorSuffixContext), variable, value, ssatypes, kind)
		}
		return variable, value, ssatypes
	}

	// directDeclarator: '(' declarator ')' declaratorSuffix*
	if d := ast.Declarator(); d != nil {
		declCtx := d.(*objcparser.DeclaratorContext)
		// 鍏堝鐞嗗唴閮ㄧ殑 directDeclarator
		var variable *ssa.Variable
		var value ssa.Value
		var types ssa.Types
		if innerDirect := declCtx.DirectDeclarator(); innerDirect != nil {
			variable, value, types = b.buildDirectDeclarator(innerDirect.(*objcparser.DirectDeclaratorContext), kind)
		}
		// 鐒跺悗搴旂敤鎸囬拡淇グ绗︼紙濡傛灉鏈夛級
		if p := declCtx.Pointer(); p != nil {
			b.applyPointerModifiers(p.(*objcparser.PointerContext), value)
		}
		// 澶勭悊 gccDeclaratorExtension
		for _, g := range declCtx.AllGccDeclaratorExtension() {
			b.buildGccDeclaratorExtension(g.(*objcparser.GccDeclaratorExtensionContext))
		}
		// 澶勭悊 declaratorSuffix*
		for _, suffix := range ast.AllDeclaratorSuffix() {
			variable, value, types = b.buildDeclaratorSuffix(suffix.(*objcparser.DeclaratorSuffixContext), variable, value, types, kind)
		}
		return variable, value, types
	}

	// directDeclarator: Identifier ':' DigitSequence
	if id := ast.Identifier(0); id != nil && ast.DigitSequence() != nil {
		return nil, b.EmitConstInst("bitfield"), nil
	}

	// directDeclarator: vcSpecificModifer Identifier declaratorSuffix*
	if vcm := ast.VcSpecificModifer(); vcm != nil && ast.Identifier(0) != nil {
		b.buildVcSpecificModifer(vcm.(*objcparser.VcSpecificModiferContext))
		var value ssa.Value = b.EmitConstInst("vcSpecific")
		var variable *ssa.Variable
		// 閫愪釜澶勭悊 declaratorSuffix*
		for _, suffix := range ast.AllDeclaratorSuffix() {
			variable, value, ssatypes = b.buildDeclaratorSuffix(suffix.(*objcparser.DeclaratorSuffixContext), variable, value, ssatypes, kind)
		}
		return variable, value, ssatypes
	}

	// directDeclarator: '(' vcSpecificModifer declarator ')' declaratorSuffix*
	if vcm := ast.VcSpecificModifer(); vcm != nil && ast.Declarator() != nil {
		b.buildVcSpecificModifer(vcm.(*objcparser.VcSpecificModiferContext))
		declCtx := ast.Declarator().(*objcparser.DeclaratorContext)
		// 鍏堝鐞嗗唴閮ㄧ殑 directDeclarator
		var variable *ssa.Variable
		var value ssa.Value
		var types ssa.Types
		if innerDirect := declCtx.DirectDeclarator(); innerDirect != nil {
			variable, value, types = b.buildDirectDeclarator(innerDirect.(*objcparser.DirectDeclaratorContext), kind)
		}
		// 鐒跺悗搴旂敤鎸囬拡淇グ绗︼紙濡傛灉鏈夛級
		if p := declCtx.Pointer(); p != nil {
			b.applyPointerModifiers(p.(*objcparser.PointerContext), value)
		}
		// 澶勭悊 gccDeclaratorExtension
		for _, g := range declCtx.AllGccDeclaratorExtension() {
			b.buildGccDeclaratorExtension(g.(*objcparser.GccDeclaratorExtensionContext))
		}
		// 澶勭悊 declaratorSuffix*
		for _, suffix := range ast.AllDeclaratorSuffix() {
			variable, value, types = b.buildDeclaratorSuffix(suffix.(*objcparser.DeclaratorSuffixContext), variable, value, types, kind)
		}
		return variable, value, types
	}

	b.NewError(ssa.Error, TAG, Unreachable())
	return b.CreateVariable(""), b.EmitConstInst(0), nil
}

// buildIdentifierDeclarator 澶勭悊娌℃湁 suffix 鐨勭畝鍗曟爣璇嗙澹版槑
func (b *astbuilder) buildIdentifierDeclarator(name string, kind ConstKind) (*ssa.Variable, ssa.Value, ssa.Types) {
	switch kind {
	case VARIABLE_KIND:
		return b.CreateLocalVariable(name), nil, nil
	case NORMAL_KIND:
		return nil, b.EmitConstInst(name), nil
	case PARAM_KIND:
		return nil, b.NewParam(name), nil
	case FUNC_KIND:
		name = b.cppQualifyDeclName(name)
		// Re-entering the declarator to lower parameters must not create
		// another empty function in the program symbol table.
		if b.Function != nil && b.Function.GetName() == name {
			return nil, b.Function, nil
		}
		return nil, b.fileFunction(nil, name, false), nil
	default:
		return nil, b.EmitConstInst(name), nil
	}
}

// buildDeclaratorSuffix 澶勭悊澹版槑绗﹀悗缂€锛堟暟缁勭淮搴︽垨鍑芥暟鍙傛暟锛?
func (b *astbuilder) buildDeclaratorSuffix(ast *objcparser.DeclaratorSuffixContext, variable *ssa.Variable, value ssa.Value, ssatypes ssa.Types, kind ConstKind) (*ssa.Variable, ssa.Value, ssa.Types) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	// 澶勭悊鏁扮粍鍚庣紑: arraySuffix
	if as := ast.ArraySuffix(); as != nil {
		arraySuffix := as.(*objcparser.ArraySuffixContext)
		var base ssa.Value
		if e := arraySuffix.Expression(); e != nil {
			base, _ = b.buildExpression(e.(*objcparser.ExpressionContext), false)
		}
		if c1, ok := ssa.ToConstInst(value); ok && c1.IsNumber() {
			if c2, ok := ssa.ToConstInst(base); ok && c2.IsNumber() {
				base = b.EmitConstInst(c1.Number() * c2.Number())
			}
		}
		if utils.IsNil(base) {
			base = b.EmitConstInst(0)
		}
		return variable, base, nil
	}

	// 澶勭悊鍑芥暟鍚庣紑: functionSuffix
	if fs := ast.FunctionSuffix(); fs != nil {
		return b.buildFunctionSuffixDeclarator(fs.(*objcparser.FunctionSuffixContext), variable, value, ssatypes, kind)
	}

	return variable, value, ssatypes
}

// buildFunctionSuffixDeclarator 澶勭悊鍑芥暟鍚庣紑澹版槑绗?
func (b *astbuilder) buildFunctionSuffixDeclarator(functionSuffix *objcparser.FunctionSuffixContext, variable *ssa.Variable, value ssa.Value, ssatypes ssa.Types, kind ConstKind) (*ssa.Variable, ssa.Value, ssa.Types) {
	// 鎻愬彇鍙傛暟绫诲瀷鍒楄〃锛堝鏋滄湁锛?
	if ptl := functionSuffix.ParameterTypeList(); ptl != nil {
		_, ssatypes = b.buildParameterTypeList(ptl.(*objcparser.ParameterTypeListContext))
	} else if idl := functionSuffix.IdentifierList(); idl != nil {
		b.buildIdentifierList(idl.(*objcparser.IdentifierListContext))
	}

	// 鏍规嵁 kind 鍐冲畾杩斿洖鍊?
	switch kind {
	case VARIABLE_KIND:
		// 鍑芥暟绫诲瀷鐨勫彉閲忥細浼樺厛浣跨敤 variable 鐨勫悕瀛楋紝濡傛灉娌℃湁鍒欎娇鐢?value 鐨勫悕瀛?
		var varName string
		if variable != nil {
			varName = variable.GetName()
		} else if value != nil {
			varName = value.GetName()
		}
		// 濡傛灉浠嶇劧娌℃湁鍚嶅瓧锛屼娇鐢ㄩ粯璁ゅ€?
		if varName == "" {
			varName = "unknown"
		}
		return b.CreateLocalVariable(varName), nil, nil
	case FUNC_KIND:
		// 鍑芥暟瀹氫箟锛氫繚鎸?value锛堝簲璇ユ槸鍑芥暟锛?
		if utils.IsNil(value) {
			value = b.EmitConstInst(0)
		}
		return variable, value, ssatypes
	case PARAM_KIND:
		// 鍙傛暟澹版槑锛氬凡缁忔彁鍙栦簡鍙傛暟绫诲瀷锛岃繑鍥?value 鍜岀被鍨?
		if utils.IsNil(value) {
			value = b.EmitConstInst(0)
		}
		return variable, value, ssatypes
	default:
		// 鍏朵粬鎯呭喌锛氫繚鎸佸師鍊?
		if utils.IsNil(value) {
			value = b.EmitConstInst(0)
		}
		return variable, value, ssatypes
	}
}

// buildMacroCallExpression 澶勭悊瀹忚皟鐢ㄨ〃杈惧紡
// macroCallExpression: Identifier '(' macroArgumentList? ')' postfixSuffix*
func (b *astbuilder) buildMacroCallExpression(ast *objcparser.MacroCallExpressionContext) ssa.Value {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	var right ssa.Value

	// 鑾峰彇瀹忓悕绉?
	if id := ast.Identifier(); id != nil {
		macroName := id.GetText()
		// 澶勭悊瀹忓弬鏁板垪琛?
		var args ssa.Values
		if mal := ast.MacroArgumentList(); mal != nil {
			args = b.buildMacroArgumentList(mal.(*objcparser.MacroArgumentListContext))
		}
		// 鏆傛椂浣滀负鍑芥暟璋冪敤澶勭悊锛堝鏋滃畯灞曞紑涓哄嚱鏁拌皟鐢級
		// 鎴栬€呬綔涓烘櫘閫氭爣璇嗙澶勭悊
		if len(args) > 0 {
			// 灏濊瘯浣滀负鍑芥暟璋冪敤澶勭悊
			if fun, ok := b.GetFunc(macroName, ""); ok {
				right = b.EmitCall(b.NewCall(fun, args))
			} else {
				// 鏃犳硶鎵惧埌鍑芥暟锛屼綔涓哄父閲忓鐞?
				right = b.EmitConstInst(macroName)
			}
		} else {
			right = b.EmitConstInst(macroName)
		}
	}

	// 澶勭悊 postfixSuffix*锛堝鏁扮粍涓嬫爣锛?
	for _, suffix := range ast.AllPostfixSuffix() {
		right, _ = b.buildPostfixSuffix(suffix.(*objcparser.PostfixSuffixContext), right, nil, false)
	}

	if utils.IsNil(right) {
		right = b.EmitConstInst(0)
	}
	return right
}

// buildMacroArgumentList 澶勭悊瀹忓弬鏁板垪琛?
func (b *astbuilder) buildMacroArgumentList(ast *objcparser.MacroArgumentListContext) ssa.Values {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()
	var ret ssa.Values
	for _, a := range ast.AllMacroArgument() {
		right := b.buildMacroArgument(a.(*objcparser.MacroArgumentContext))
		if right != nil {
			ret = append(ret, right)
		}
	}
	return ret
}

// buildMacroCallStatement 澶勭悊瀹忚皟鐢ㄨ鍙?
// macroCallStatement: Identifier eos*
func (b *astbuilder) buildMacroCallStatement(ast *objcparser.MacroCallStatementContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	// 瀹忚皟鐢ㄨ鍙ラ€氬父涓嶄骇鐢熷€硷紝鍙槸鐢ㄤ簬棰勫鐞嗘寚浠ゆ垨鍓綔鐢?
	// 杩欓噷鍙互璁板綍瀹忚皟鐢紝浣嗕笉鍋氬疄闄呭鐞?
	if id := ast.Identifier(); id != nil {
		_ = id.GetText()
		// 鍙互鍦ㄨ繖閲屾坊鍔犲畯灞曞紑閫昏緫锛堝鏋滈渶瑕侊級
	}
}

func (b *astbuilder) buildMacroIterationStatement(ast *objcparser.MacroIterationStatementContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if mal := ast.MacroArgumentList(); mal != nil {
		_ = b.buildMacroArgumentList(mal.(*objcparser.MacroArgumentListContext))
	}
	if c := ast.CompoundStatement(); c != nil {
		b.buildCompoundStatement(c.(*objcparser.CompoundStatementContext), true)
		return
	}
	if s := ast.SelectionStatement(); s != nil {
		b.buildSelectionStatement(s.(*objcparser.SelectionStatementContext))
		return
	}
	if i := ast.IterationStatement(); i != nil {
		b.buildIterationStatement(i.(*objcparser.IterationStatementContext))
		return
	}
	if j := ast.JumpStatement(); j != nil {
		b.buildJumpStatement(j.(*objcparser.JumpStatementContext))
		return
	}
	if e := ast.ExpressionStatement(); e != nil {
		b.buildExpressionStatement(e.(*objcparser.ExpressionStatementContext))
		return
	}
	if nested := ast.MacroIterationStatement(); nested != nil {
		b.buildMacroIterationStatement(nested.(*objcparser.MacroIterationStatementContext))
	}
}

// applyPointerModifiers 搴旂敤鎸囬拡淇グ绗﹀埌绫诲瀷涓?
func (b *astbuilder) applyPointerModifiers(pointer *objcparser.PointerContext, value ssa.Value) {
	if pointer == nil || value == nil {
		return
	}

	pointerParts := pointer.AllPointerPart()
	// 瀵规瘡涓?pointerPart锛屽簲鐢ㄦ寚閽堢被鍨?
	for _, part := range pointerParts {
		// 澶勭悊绫诲瀷闄愬畾绗︼紙濡傛灉闇€瑕侊級
		if tql := part.(*objcparser.PointerPartContext).TypeQualifierList(); tql != nil {
			b.buildTypeQualifierList(tql.(*objcparser.TypeQualifierListContext))
		}
		// 搴旂敤鎸囬拡绫诲瀷鍒?value 鐨勭被鍨嬩笂
		currentType := value.GetType()
		if currentType != nil {
			pointerType := ssa.NewPointerType()
			// 濡傛灉褰撳墠绫诲瀷宸茬粡鏄寚閽堬紝鍒涘缓澶氱骇鎸囬拡
			if currentType.GetTypeKind() == ssa.PointerKind {
				// 澶氱骇鎸囬拡锛氫繚鎸佷负鎸囬拡绫诲瀷
				value.SetType(pointerType)
			} else {
				// 鍗曠骇鎸囬拡锛氬皢鍩虹绫诲瀷鍖呰涓烘寚閽?
				pointerType.FieldType = currentType
				value.SetType(pointerType)
			}
		} else {
			// 濡傛灉娌℃湁绫诲瀷锛屽垱寤烘寚閽堢被鍨?
			value.SetType(ssa.NewPointerType())
		}
	}
}

// buildDeclaratorCore 澶勭悊澹版槑绗︾殑鏍稿績閫昏緫锛堜笉鍚寚閽堜慨楗板拰鎵╁睍锛?
func (b *astbuilder) buildDeclaratorCore(directDeclarator *objcparser.DirectDeclaratorContext, kind ConstKind) (*ssa.Variable, ssa.Value, ssa.Types) {
	if directDeclarator == nil {
		return nil, nil, nil
	}
	return b.buildDirectDeclarator(directDeclarator, kind)
}

// buildDeclarator 澶勭悊瀹屾暣鐨勫０鏄庣锛歱ointer? directDeclarator gccDeclaratorExtension*
func (b *astbuilder) buildDeclarator(ast *objcparser.DeclaratorContext, kinds ...ConstKind) (*ssa.Variable, ssa.Value, ssa.Types) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	// 鍏堝鐞?directDeclarator锛堟牳蹇冮€昏緫锛?
	var variable *ssa.Variable
	var value ssa.Value
	var types ssa.Types

	kind := NORMAL_KIND
	if len(kinds) > 0 {
		kind = kinds[0]
	}
	if d := ast.DirectDeclarator(); d != nil {
		variable, value, types = b.buildDeclaratorCore(d.(*objcparser.DirectDeclaratorContext), kind)
	}

	if p := ast.Pointer(); p != nil {
		// Do not assign an Undefined PointerKind placeholder. Undefined is not
		// a pointer object, so later *p hits ObjectError (@pointer on type {})
		// and never writes through to the origin. Uninitialized `int *p;`
		// stays valueless; `p = &x` then supplies a real pointer object.
		b.applyPointerModifiers(p.(*objcparser.PointerContext), value)
	}

	for _, g := range ast.AllGccDeclaratorExtension() {
		b.buildGccDeclaratorExtension(g.(*objcparser.GccDeclaratorExtensionContext))
	}

	return variable, value, types
}

func (b *astbuilder) buildVcSpecificModifer(ast *objcparser.VcSpecificModiferContext) ssa.Value {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	return b.EmitConstInst(0)
}

func (b *astbuilder) buildTypeQualifierList(ast *objcparser.TypeQualifierListContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()
}

func (b *astbuilder) buildIdentifierList(ast *objcparser.IdentifierListContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()
}

func (b *astbuilder) buildParameterTypeList(ast *objcparser.ParameterTypeListContext) (ssa.Values, ssa.Types) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if p := ast.ParameterList(); p != nil {
		return b.buildParameterList(p.(*objcparser.ParameterListContext))
	}
	return ssa.Values{}, ssa.Types{}
}

func (b *astbuilder) buildParameterList(ast *objcparser.ParameterListContext) (ssa.Values, ssa.Types) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	var params ssa.Values
	var ssatypes ssa.Types
	for _, p := range ast.AllParameterDeclaration() {
		param, ssatype := b.buildParameterDeclaration(p.(*objcparser.ParameterDeclarationContext))
		params = append(params, param)
		ssatypes = append(ssatypes, ssatype)
	}
	return params, ssatypes
}

func (b *astbuilder) buildParameterDeclaration(ast *objcparser.ParameterDeclarationContext) (ssa.Value, ssa.Type) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if mce := ast.MacroCallExpression(); mce != nil {
		value := b.buildMacroCallExpression(mce.(*objcparser.MacroCallExpressionContext))
		if value == nil {
			value = b.EmitConstInst(0)
		}
		return value, ssa.CreateAnyType()
	}

	if d := ast.DeclarationSpecifier(); d != nil {
		var param ssa.Value
		ssatyp := b.buildDeclarationSpecifier(d.(*objcparser.DeclarationSpecifierContext))
		if d := ast.Declarator(); d != nil {
			decl := d.(*objcparser.DeclaratorContext)
			_, param, _ = b.buildDeclarator(decl, PARAM_KIND)
			ssatyp = declaredObjectType(ssatyp, decl)
			if p, ok := ssa.ToParameter(param); ok {
				p.SetType(ssatyp)
			}
		} else if a := ast.AbstractDeclarator(); a != nil {
			ssatyp = b.buildAbstractDeclarator(a.(*objcparser.AbstractDeclaratorContext), ssatyp)
		}
		return param, ssatyp
	}

	b.NewError(ssa.Error, TAG, Unreachable())
	return b.EmitConstInst(0), ssa.CreateAnyType()
}

// buildAbstractDeclarator 搴旂敤鎶借薄澹版槑绗﹀埌鍩虹绫诲瀷涓?
// abstractDeclarator 鐢ㄤ簬鎻忚堪绫诲瀷鑰屼笉鍖呭惈鍙橀噺鍚嶏紙濡?int *, int (*)(), int [10] 绛夛級
func (b *astbuilder) buildAbstractDeclarator(ast *objcparser.AbstractDeclaratorContext, baseType ssa.Type) ssa.Type {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if utils.IsNil(baseType) {
		baseType = ssa.CreateAnyType()
	}

	resultType := baseType

	if p := ast.Pointer(); p != nil {
		pointerParts := p.(*objcparser.PointerContext).AllPointerPart()
		for _, part := range pointerParts {
			if tql := part.(*objcparser.PointerPartContext).TypeQualifierList(); tql != nil {
				b.buildTypeQualifierList(tql.(*objcparser.TypeQualifierListContext))
			}
			pointerType := ssa.NewPointerType()
			pointerType.FieldType = resultType
			resultType = pointerType
		}
	}

	// 澶勭悊 directAbstractDeclarator锛堟暟缁勩€佸嚱鏁扮瓑淇グ锛?
	if d := ast.DirectAbstractDeclarator(); d != nil {
		resultType = b.buildDirectAbstractDeclarator(d.(*objcparser.DirectAbstractDeclaratorContext), resultType)
	}

	// 澶勭悊 gccDeclaratorExtension
	for _, g := range ast.AllGccDeclaratorExtension() {
		b.buildGccDeclaratorExtension(g.(*objcparser.GccDeclaratorExtensionContext))
	}

	return resultType
}

// buildDirectAbstractDeclarator 澶勭悊鐩存帴鎶借薄澹版槑绗︼紙鏁扮粍銆佸嚱鏁扮瓑锛?
func (b *astbuilder) buildDirectAbstractDeclarator(ast *objcparser.DirectAbstractDeclaratorContext, baseType ssa.Type) ssa.Type {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	resultType := baseType

	// 1. '(' abstractDeclarator ')' abstractDeclaratorSuffix*
	//    or '(' NTAPI '*' ')' for unexpanded calling-convention pointers.
	if ast.LeftParen() != nil && ast.RightParen() != nil {
		if a := ast.AbstractDeclarator(); a != nil {
			resultType = b.buildAbstractDeclarator(a.(*objcparser.AbstractDeclaratorContext), resultType)
		} else if p := ast.Pointer(); p != nil {
			for range p.(*objcparser.PointerContext).AllPointerPart() {
				pointerType := ssa.NewPointerType()
				pointerType.FieldType = resultType
				resultType = pointerType
			}
		}
		// 澶勭悊 abstractDeclaratorSuffix*
		for _, suffix := range ast.AllAbstractDeclaratorSuffix() {
			resultType = b.buildAbstractDeclaratorSuffix(suffix.(*objcparser.AbstractDeclaratorSuffixContext), resultType)
		}
		// 澶勭悊 gccDeclaratorExtension
		for _, g := range ast.AllGccDeclaratorExtension() {
			b.buildGccDeclaratorExtension(g.(*objcparser.GccDeclaratorExtensionContext))
		}
		return resultType
	}

	// 2. abstractDeclaratorSuffix+ - 蹇呴』浠ヨ嚦灏戜竴涓悗缂€寮€濮?
	suffixes := ast.AllAbstractDeclaratorSuffix()
	if len(suffixes) > 0 {
		for _, suffix := range suffixes {
			resultType = b.buildAbstractDeclaratorSuffix(suffix.(*objcparser.AbstractDeclaratorSuffixContext), resultType)
		}
		// 澶勭悊 gccDeclaratorExtension
		for _, g := range ast.AllGccDeclaratorExtension() {
			b.buildGccDeclaratorExtension(g.(*objcparser.GccDeclaratorExtensionContext))
		}
		return resultType
	}

	return resultType
}

// buildAbstractDeclaratorSuffix 澶勭悊鎶借薄澹版槑绗﹀悗缂€锛堟暟缁勭淮搴︽垨鍑芥暟鍙傛暟锛?
func (b *astbuilder) buildAbstractDeclaratorSuffix(ast *objcparser.AbstractDeclaratorSuffixContext, baseType ssa.Type) ssa.Type {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	resultType := baseType

	// 澶勭悊鏁扮粍鍚庣紑: abstractArraySuffix
	if aas := ast.AbstractArraySuffix(); aas != nil {
		abstractArraySuffix := aas.(*objcparser.AbstractArraySuffixContext)
		var arraySize int64 = -1 // -1 琛ㄧず鏈寚瀹氬ぇ灏忔垨鍙彉闀垮害鏁扮粍

		// 澶勭悊鏁扮粍澶у皬琛ㄨ揪寮?
		if c := abstractArraySuffix.CoreExpression(); c != nil {
			expr := b.buildCoreExpression(c.(*objcparser.CoreExpressionContext))
			if c, ok := ssa.ToConstInst(expr); ok {
				if size, err := strconv.ParseInt(c.String(), 10, 64); err == nil {
					arraySize = size
				}
			}
		} else if abstractArraySuffix.Star() != nil {
			// '[' '*' ']' - 鍙彉闀垮害鏁扮粍
			arraySize = -1
		}

		// 鍒涘缓鏁扮粍绫诲瀷锛堝湪 SSA 涓紝鏁扮粍閫氬父琛ㄧず涓?SliceType锛?
		if arraySize >= 0 {
			sliceType := ssa.NewSliceType(resultType)
			sliceType.Len = int(arraySize)
			resultType = sliceType
		} else {
			sliceType := ssa.NewSliceType(resultType)
			resultType = sliceType
		}
		return resultType
	}

	// 澶勭悊鍑芥暟鍚庣紑: abstractFunctionSuffix
	if afs := ast.AbstractFunctionSuffix(); afs != nil {
		abstractFunctionSuffix := afs.(*objcparser.AbstractFunctionSuffixContext)
		var paramTypes ssa.Types
		if ptl := abstractFunctionSuffix.ParameterTypeList(); ptl != nil {
			_, paramTypes = b.buildParameterTypeList(ptl.(*objcparser.ParameterTypeListContext))
		}
		funcType := ssa.NewFunctionType("", paramTypes, resultType, false)
		resultType = funcType
		// 澶勭悊 gccDeclaratorExtension
		for _, g := range abstractFunctionSuffix.AllGccDeclaratorExtension() {
			b.buildGccDeclaratorExtension(g.(*objcparser.GccDeclaratorExtensionContext))
		}
		return resultType
	}

	return resultType
}

func (b *astbuilder) buildGccDeclaratorExtension(ast *objcparser.GccDeclaratorExtensionContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()
}

func (b *astbuilder) buildDeclaration(ast *objcparser.DeclarationContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if d := ast.DeclarationSpecifier(); d != nil {
		dsCtx := d.(*objcparser.DeclarationSpecifierContext)
		ssatype := b.buildDeclarationSpecifier(dsCtx)
		if implicit := b.objcImplicitDeclaratorName(dsCtx); implicit != "" && ast.InitDeclaratorList() == nil {
			left := b.CreateLocalVariable(implicit)
			right := b.GetDefaultValue(ssatype)
			if b.Function != nil && !b.Function.IsMain() {
				ssa.MarkUninitValue(right)
			}
			b.AssignVariable(left, right)
		}
		if init := ast.InitDeclaratorList(); init != nil {
			isStatic := false
			for _, storage := range d.AllStorageClassSpecifier() {
				switch storage.GetText() {
				case "typedef":
					if b.bindBlockTypedefs(init, ssatype) {
						return
					}
				case "static":
					isStatic = true
				case "extern":
					for _, item := range init.AllInitDeclarator() {
						if decl, ok := item.Declarator().(*objcparser.DeclaratorContext); ok && !cIsFunctionPrototypeDeclarator(decl) {
							v, _, _ := b.buildDeclarator(decl, VARIABLE_KIND)
							if v != nil {
								obj := b.fileAddress(v.GetName(), declaredObjectType(ssatype, decl))
								b.AssignVariable(v, obj.address)
							}
						}
					}
					return
				}
			}
			lefts, indexs := b.buildInitDeclaratorList(init.(*objcparser.InitDeclaratorListContext), ssatype)
			for i, l := range lefts {
				if l.GetValue() == nil {
					right := b.GetDefaultValue(ssatype)
					if indexs[i] != -1 {
						newtype := ssa.NewSliceType(ssatype)
						newtype.Len = indexs[i]
						right = b.GetDefaultValue(newtype)
					} else if !isStatic && b.Function != nil && !b.Function.IsMain() {
						ssa.MarkUninitValue(right)
					}
					b.AssignVariable(l, right)
				}
			}
		}
	} else if mce := ast.MacroCallExpression(); mce != nil {
		// 澶勭悊瀹忚皟鐢ㄤ綔涓哄０鏄庯紝濡?DECLARE_ALIGNED(...)[8] = {...}
		_ = b.buildMacroCallExpression(mce.(*objcparser.MacroCallExpressionContext))
		// 澶勭悊鍙兘鐨?declaratorSuffix*锛堝鏁扮粍涓嬫爣锛?
		for _, suffix := range ast.AllDeclaratorSuffix() {
			// 杩欓噷闇€瑕佸鐞嗗悗缂€锛屼絾閫氬父瀹忚皟鐢ㄤ綔涓哄０鏄庢椂锛屽悗缂€宸茬粡鍦?macroCallExpression 涓鐞嗕簡
			_ = suffix
		}
		// 澶勭悊鍒濆鍖栧櫒锛堝鏋滄湁锛?
		if init := ast.Initializer(); init != nil {
			_ = b.buildInitializer(init.(*objcparser.InitializerContext))
			// 鍙互灏嗗垵濮嬪€艰祴缁欏彉閲忥紙濡傛灉闇€瑕侊級
		}
	} else if s := ast.StaticAssertDeclaration(); s != nil {
		b.buildStaticAssertDeclaration(s.(*objcparser.StaticAssertDeclarationContext))
	}
}

func (b *astbuilder) buildStaticAssertDeclaration(ast *objcparser.StaticAssertDeclarationContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if c := ast.Expression(0); c != nil {
		right, _ := b.buildExpression(c.(*objcparser.ExpressionContext), false)
		_ = right
	}
}

func (b *astbuilder) buildInitDeclaratorList(ast *objcparser.InitDeclaratorListContext, ssatype ...ssa.Type) ([]*ssa.Variable, []int) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	var lefts []*ssa.Variable
	var indexs []int
	for _, i := range ast.AllInitDeclarator() {
		left, index := b.buildInitDeclarator(i.(*objcparser.InitDeclaratorContext), ssatype...)
		if left != nil {
			lefts = append(lefts, left)
			indexs = append(indexs, index)
		}
	}
	return lefts, indexs
}

func (b *astbuilder) buildInitDeclarator(ast *objcparser.InitDeclaratorContext, ssatype ...ssa.Type) (*ssa.Variable, int) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if d := ast.Declarator(); d != nil {
		decl := d.(*objcparser.DeclaratorContext)
		kind := VARIABLE_KIND
		if cIsFunctionPrototypeDeclarator(decl) {
			kind = FUNC_KIND
		}
		left, right, _ := b.buildDeclarator(decl, kind)
		if kind == FUNC_KIND {
			if fn, ok := ssa.ToFunction(right); ok {
				if name := fn.GetName(); name != "" {
					variable := b.CreateLocalVariable(name)
					b.AssignVariable(variable, fn)
					return variable, -1
				}
			}
			return left, -1
		}
		// Only the declarator may contain '*'. Do NOT scan ast.GetText():
		// `int x = *p` would otherwise be treated as a pointer init.
		isPtr := decl.Pointer() != nil || strings.Contains(decl.GetText(), "*")
		if e := ast.Initializer(); e != nil {
			if len(ssatype) > 0 {
				ssatype = []ssa.Type{declaredObjectType(ssatype[0], decl)}
			}
			// A brace initializer has already constructed fresh storage,
			// including independent nested aggregates. Only an expression can
			// denote an existing record whose value has to be copied.
			initial := b.buildInitializer(e.(*objcparser.InitializerContext), ssatype...)
			if e.InitializerList() == nil {
				initial = b.copyStruct(initial)
			}
			// Only wrap NULL/0. Wrapping strings, functions, or aggregates
			// as PointerKind breaks char*, function pointers, and int *arr[].
			if isPtr && cIsNullishConst(initial) {
				initial = b.ensurePointerValue(initial)
			}
			b.AssignVariable(left, initial)
			return left, -1
		}
		if right != nil {
			index, _ := strconv.Atoi(right.String())
			return left, index
		}
		return left, -1
	}
	if inner := ast.DirectDeclarator(); inner != nil {
		left, right, _ := b.buildDirectDeclarator(inner.(*objcparser.DirectDeclaratorContext), VARIABLE_KIND)
		isPtr := ast.Pointer() != nil
		if p := ast.Pointer(); p != nil {
			b.applyPointerModifiers(p.(*objcparser.PointerContext), right)
		}
		if e := ast.Initializer(); e != nil {
			initial := b.buildInitializer(e.(*objcparser.InitializerContext), ssatype...)
			if isPtr && cIsNullishConst(initial) {
				initial = b.ensurePointerValue(initial)
			}
			b.AssignVariable(left, initial)
			return left, -1
		}
		if right != nil {
			index, _ := strconv.Atoi(right.String())
			return left, index
		}
		return left, -1
	}
	return b.CreateVariable(""), -1
}

func cIsFunctionPrototypeDeclarator(decl *objcparser.DeclaratorContext) bool {
	if decl == nil {
		return false
	}
	dd, ok := decl.DirectDeclarator().(*objcparser.DirectDeclaratorContext)
	if !ok || dd == nil || dd.Identifier(0) == nil {
		return false
	}
	for _, suffix := range dd.AllDeclaratorSuffix() {
		s, ok := suffix.(*objcparser.DeclaratorSuffixContext)
		if ok && s.FunctionSuffix() != nil {
			return true
		}
	}
	return false
}

func (b *astbuilder) buildDeclarationSpecifiers(ast *objcparser.DeclarationSpecifiersContext) ssa.Types {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()
	var rets ssa.Types

	for _, d := range ast.AllDeclarationSpecifier() {
		rets = append(rets, b.buildDeclarationSpecifier(d.(*objcparser.DeclarationSpecifierContext)))
	}
	return rets
}

func (b *astbuilder) buildDeclarationSpecifier(ast *objcparser.DeclarationSpecifierContext) ssa.Type {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()
	var ret ssa.Type

	if typ, _, ok := b.objcSplitDeclSpec(ast); ok && typ != nil {
		return typ
	}
	// `demo::Counter` can be split by the C declaration grammar into a leading
	// Identifier (`demo`) plus a scoped TypeSpecifier (`::Counter`). Rejoin
	// the qualification before resolving the type.
	if id := ast.Identifier(); id != nil {
		if ts := ast.TypeSpecifier(); ts != nil {
			tsText := strings.TrimSpace(ts.GetText())
			if strings.HasPrefix(tsText, "::") || strings.Contains(tsText, "::") {
				if typ := b.cppLookupTypeName(id.GetText() + tsText); typ != nil {
					return typ
				}
			}
		}
	}

	// log.Infof("exp = %s\n", ast.GetText())

	// _Alignas(type) controls alignment, not the declared object's type.
	for _, alignment := range ast.AllAlignmentSpecifier() {
		b.buildAlignmentSpecifier(alignment.(*objcparser.AlignmentSpecifierContext))
	}

	// 澶勭悊 storageClassSpecifier (瀛樺偍绫昏鏄庣锛屽 static, extern 绛?
	for _, s := range ast.AllStorageClassSpecifier() {
		_ = b.buildStorageClassSpecifier(s.(*objcparser.StorageClassSpecifierContext))
		// 瀛樺偍绫昏鏄庣涓嶅奖鍝嶇被鍨嬶紝鍙奖鍝嶅瓨鍌ㄦ柟寮?
	}

	// 澶勭悊 typeQualifier (绫诲瀷闄愬畾绗︼紝濡?const, volatile 绛?
	for _, tq := range ast.AllTypeQualifier() {
		_ = b.buildTypeQualifier(tq.(*objcparser.TypeQualifierContext))
		// 绫诲瀷闄愬畾绗︿笉褰卞搷鍩虹绫诲瀷锛屽彧褰卞搷绫诲瀷灞炴€?
	}

	// 澶勭悊 functionSpecifier (鍑芥暟璇存槑绗︼紝濡?inline 绛?
	for _, f := range ast.AllFunctionSpecifier() {
		_ = b.buildFunctionSpecifier(f.(*objcparser.FunctionSpecifierContext))
		// 鍑芥暟璇存槑绗︿笉褰卞搷绫诲瀷
	}

	// 澶勭悊 typeSpecifier 鎴?Identifier
	if ts := ast.TypeSpecifier(); ts != nil {
		ret = b.buildTypeSpecifier(ts.(*objcparser.TypeSpecifierContext))
	} else if id := ast.Identifier(); id != nil {
		// Identifier may be a typedef name when no typeSpecifier is present.
		name := id.GetText()
		if typ := b.cppLookupTypeName(name); typ != nil {
			ret = typ
		} else if alias := objcBuiltinAliasType(name); alias != nil {
			ret = alias
		} else if ssatyp := ssa.GetTypeByStr(name); ssatyp != nil {
			ret = ssatyp
		} else {
			ret = ssa.CreateAnyType()
		}
	} else if mce := ast.MacroCallExpression(); mce != nil {
		_ = b.buildMacroCallExpression(mce.(*objcparser.MacroCallExpressionContext))
		ret = ssa.CreateAnyType()
	}

	if ret == nil {
		ret = ssa.CreateAnyType()
	}
	return ret
}

func (b *astbuilder) buildAlignmentSpecifier(ast *objcparser.AlignmentSpecifierContext) ssa.Type {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if t := ast.TypeName(); t != nil {
		return b.buildTypeName(t.(*objcparser.TypeNameContext))
	}
	return ssa.CreateAnyType()
}

func (b *astbuilder) buildTypeNameByValue(ast *objcparser.TypeNameContext) ssa.Value {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	var value ssa.Value
	if t := ast.TypeName(); t != nil {
		value = b.buildTypeNameByValue(t.(*objcparser.TypeNameContext))
	} else {
		text := ast.GetText()
		value = b.PeekValue(text)
	}

	return value
}

func (b *astbuilder) buildTypeName(ast *objcparser.TypeNameContext) ssa.Type {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if s := ast.SpecifierQualifierList(); s != nil {
		ssatype := b.buildSpecifierQualifierList(s.(*objcparser.SpecifierQualifierListContext))
		if a := ast.AbstractDeclarator(); a != nil {
			// 搴旂敤鎶借薄澹版槑绗﹀埌鍩虹绫诲瀷锛堝 int * -> 鎸囬拡绫诲瀷锛?
			ssatype = b.buildAbstractDeclarator(a.(*objcparser.AbstractDeclaratorContext), ssatype)
		}
		return ssatype
	}

	// if t := ast.TypeName(); t != nil {
	// }

	return ssa.CreateAnyType()
}

func (b *astbuilder) buildFunctionSpecifier(ast *objcparser.FunctionSpecifierContext) ssa.Type {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()
	return ssa.CreateAnyType()
}

func (b *astbuilder) buildTypeQualifier(ast *objcparser.TypeQualifierContext) ssa.Type {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	return ssa.CreateAnyType()
}

func (b *astbuilder) buildStorageClassSpecifier(ast *objcparser.StorageClassSpecifierContext) ssa.Type {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	return ssa.CreateAnyType()
}

func (b *astbuilder) buildTypeSpecifier(ast *objcparser.TypeSpecifierContext) ssa.Type {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if ast.BitIntSpecifier() != nil {
		return ssa.CreateNumberType()
	}
	if ast.Complex() != nil {
		// SSA represents both real and complex floating-point types as float.
		return ssa.CreateFloatType()
	}
	if a := ast.AtomicTypeSpecifier(); a != nil {

	} else if s := ast.StructOrUnionSpecifier(); s != nil {
		return b.buildStructOrUnionSpecifier(s.(*objcparser.StructOrUnionSpecifierContext))
	} else if e := ast.EnumSpecifier(); e != nil {
		b.buildEnumSpecifier(e.(*objcparser.EnumSpecifierContext))
	} else if t := ast.TypedefName(); t != nil {
		return b.buildTypedefName(t.(*objcparser.TypedefNameContext))
	} else if t := ast.CppTypenameSpecifier(); t != nil {
		if c, ok := t.(*objcparser.CppTypenameSpecifierContext); ok && c != nil && c.TypeSpecifier() != nil {
			return b.buildTypeSpecifier(c.TypeSpecifier().(*objcparser.TypeSpecifierContext))
		}
		return ssa.CreateAnyType()
	} else if ast.CppDecltypeSpecifier() != nil {
		return ssa.CreateAnyType()
	} else {
		name := ast.GetText()
		if ssatyp := ssa.GetTypeByStr(name); ssatyp != nil {
			return ssatyp
		}
	}
	return ssa.CreateAnyType()
}

func (b *astbuilder) buildTypedefName(ast *objcparser.TypedefNameContext) ssa.Type {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if ast != nil {
		name := cppQualifiedContextText(ast)
		if name == "" && ast.Identifier(0) != nil {
			name = ast.Identifier(0).GetText()
		}
		if typ := b.cppLookupTypeName(name); typ != nil {
			return typ
		}
		if alias := objcBuiltinAliasType(name); alias != nil {
			return alias
		}
	}
	return ssa.CreateAnyType()
}

func (b *astbuilder) buildEnumSpecifier(ast *objcparser.EnumSpecifierContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	// 澶勭悊鏋氫妇鏍囪瘑绗︼紙濡傛灉鏈夛級
	var enumName string
	ids := ast.AllIdentifier()
	if len(ids) > 0 {
		// `enum class Name` has both the contextual `class` and the tag name.
		enumName = ids[len(ids)-1].GetText()
	}

	// 澶勭悊鏋氫妇鍒楄〃
	if e := ast.EnumeratorList(); e != nil {
		// 鍒涘缓鏋氫妇绫诲瀷锛堝湪 C 涓紝鏋氫妇绫诲瀷閫氬父琚涓?int 绫诲瀷锛?
		enumType := ssa.CreateNumberType()

		// 濡傛灉鏈夋灇涓惧悕绉帮紝鍒涘缓绫诲瀷钃濆浘骞舵敞鍐?
		if enumName != "" {
			bp := b.CreateBlueprintAndSetConstruct(enumName)
			c := bp.Container()
			c.SetType(enumType)
			// 娉ㄥ唽鍒板鍑虹被鍨?
			b.GetProgram().SetExportType(enumName, enumType)
		}

		// 鏋勫缓鏋氫妇鍒楄〃锛岃窡韪綋鍓嶅€间互渚胯嚜鍔ㄩ€掑
		b.buildEnumeratorList(e.(*objcparser.EnumeratorListContext))
	} else if enumName != "" {
		// 鎯呭喌 2: 'enum' Identifier - 寮曠敤宸插瓨鍦ㄧ殑鏋氫妇绫诲瀷
		if bp := b.GetBluePrint(enumName); bp != nil {
			container := bp.Container()
			_ = container.GetType()
		} else {
			// 濡傛灉鎵句笉鍒帮紝鍒涘缓涓€涓柊鐨勬灇涓剧被鍨?
			enumType := ssa.CreateNumberType()
			bp := b.CreateBlueprintAndSetConstruct(enumName)
			c := bp.Container()
			c.SetType(enumType)
			b.GetProgram().SetExportType(enumName, enumType)
		}
	}
}

func (b *astbuilder) buildEnumeratorList(ast *objcparser.EnumeratorListContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	// 璺熻釜褰撳墠鏋氫妇鍊硷紝鐢ㄤ簬鑷姩閫掑
	currentValue := int64(0)

	for _, e := range ast.AllEnumerator() {
		value := b.buildEnumerator(e.(*objcparser.EnumeratorContext), currentValue)
		// 鏇存柊褰撳墠鍊硷細濡傛灉鏈夋樉寮忓€硷紝浣跨敤璇ュ€硷紱鍚﹀垯浣跨敤褰撳墠鍊?
		if value != nil {
			if c, ok := ssa.ToConstInst(value); ok {
				if intVal, err := strconv.ParseInt(c.String(), 10, 64); err == nil {
					currentValue = intVal + 1
				} else {
					currentValue++
				}
			} else {
				currentValue++
			}
		} else {
			currentValue++
		}
	}
}

func (b *astbuilder) buildEnumerator(ast *objcparser.EnumeratorContext, defaultValue int64) ssa.Value {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	finish := func(name string, enumValue ssa.Value) ssa.Value {
		if enumValue == nil {
			enumValue = b.EmitConstInst(defaultValue)
		}
		enumValue.SetType(ssa.CreateNumberType())
		if name != "" {
			b.addSpecialValue(name, enumValue)
		}
		return enumValue
	}

	if id := ast.Identifier(); id != nil {
		var enumValue ssa.Value
		if e := ast.Expression(0); e != nil {
			enumValue, _ = b.buildExpression(e.(*objcparser.ExpressionContext), false)
		}
		return finish(id.GetText(), enumValue)
	}

	// Parenthesized enumerator names from expanded macros: `(1U << 0) = (int)(1U << 0)`
	exprs := ast.AllExpression()
	if len(exprs) >= 2 {
		enumValue, _ := b.buildExpression(exprs[1].(*objcparser.ExpressionContext), false)
		return finish("", enumValue)
	}
	if len(exprs) == 1 {
		enumValue, _ := b.buildExpression(exprs[0].(*objcparser.ExpressionContext), false)
		return finish("", enumValue)
	}
	return finish("", nil)
}

func (b *astbuilder) buildStructOrUnionSpecifier(ast *objcparser.StructOrUnionSpecifierContext) ssa.Type {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	isUnion := ast.StructOrUnion() != nil && ast.StructOrUnion().GetText() == "union"
	if ast.Identifier() == nil && ast.StructDeclarationList() != nil {
		typ := ssa.NewStructType()
		typ.IsUnion = isUnion
		b.buildStructDeclarationList(ast.StructDeclarationList().(*objcparser.StructDeclarationListContext), typ)
		return typ
	}
	if id := ast.Identifier(); id != nil {
		qname := b.cppQualifyDeclName(id.GetText())
		if s := ast.StructDeclarationList(); s != nil {
			structTyp := ssa.NewStructType()
			structTyp.IsUnion = isUnion
			bp := b.CreateBlueprintAndSetConstruct(qname)
			// Struct methods/ivars can resolve implicit members while their
			// declaration list is lowered.
			b.cppClassStack = append(b.cppClassStack, bp)
			b.buildStructDeclarationList(s.(*objcparser.StructDeclarationListContext), structTyp)
			b.cppClassStack = b.cppClassStack[:len(b.cppClassStack)-1]
			c := bp.Container()
			c.SetType(structTyp)
		}
		if bp := b.GetBluePrint(qname); bp != nil {
			container := bp.Container()
			return container.GetType()
		}
		if bp := b.cppLookupBlueprint(id.GetText()); bp != nil {
			container := bp.Container()
			return container.GetType()
		}
	}

	return ssa.CreateAnyType()
}

func (b *astbuilder) buildStructDeclarationList(ast *objcparser.StructDeclarationListContext, structTyp *ssa.ObjectType) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	for _, s := range ast.AllStructDeclaration() {
		b.buildStructDeclaration(s.(*objcparser.StructDeclarationContext), structTyp)
	}
}

func (b *astbuilder) cppCurrentClassBlueprint() *ssa.Blueprint {
	if len(b.cppClassStack) == 0 {
		return nil
	}
	return b.cppClassStack[len(b.cppClassStack)-1]
}

func (b *astbuilder) buildStructDeclaration(ast *objcparser.StructDeclarationContext, structTyp *ssa.ObjectType) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if b.buildObjcDefsDeclaration(ast, structTyp) {
		return
	}
	if sq := ast.SpecifierQualifierList(); sq != nil {
		ssatype := b.buildSpecifierQualifierList(sq.(*objcparser.SpecifierQualifierListContext))
		if sd := ast.StructDeclaratorList(); sd != nil {
			for _, s := range sd.AllStructDeclarator() {
				sc := s.(*objcparser.StructDeclaratorContext)
				l := b.buildStructDeclarator(sc)
				if utils.IsNil(l) {
					continue
				}
				fieldType := ssatype
				if d := sc.Declarator(); d != nil {
					fieldType = declaredObjectType(ssatype, d.(*objcparser.DeclaratorContext))
				}
				key := b.EmitConstInst(l.GetName())
				structTyp.AddField(key, fieldType)
				if bp := b.cppCurrentClassBlueprint(); bp != nil {
					b.objcRegisterField(bp, l.GetName(), fieldType)
				}
				if structTyp.IsUnion && sc.Expression() == nil && sc.Declarator() != nil && sc.Declarator().GetText() == l.GetName() {
					b.bindUnionInteger(structTyp, sq, l.GetName(), key)
				}
			}
		}
	} else if sa := ast.StaticAssertDeclaration(); sa != nil {
		b.buildStaticAssertDeclaration(sa.(*objcparser.StaticAssertDeclarationContext))
	} else if ds := ast.DeclarationSpecifier(); ds != nil {
		if decl, ok := ast.Declarator().(*objcparser.DeclaratorContext); ok && decl != nil {
			bp := b.cppCurrentClassBlueprint()
			if bp != nil && (ast.CompoundStatement() != nil || cIsFunctionPrototypeDeclarator(decl)) {
				var body objcparser.ICompoundStatementContext
				if cb, ok := ast.CompoundStatement().(*objcparser.CompoundStatementContext); ok {
					body = cb
				}
				if !b.cppBuildMethodFromParts(bp, ds.(*objcparser.DeclarationSpecifierContext), decl, body) {
					if ast.CompoundStatement() == nil {
						b.objcRegisterField(bp, cppSimpleName(cppQualifiedContextText(decl.DirectDeclarator())), ssa.CreateAnyType())
					}
				}
			} else {
				baseType := b.buildDeclarationSpecifier(ds.(*objcparser.DeclarationSpecifierContext))
				name, fieldType := b.objcParseDeclarator(baseType, decl)
				if name != "" {
					structTyp.AddField(b.emitMemberKey(name), fieldType)
					if bp != nil {
						b.objcRegisterField(bp, name, fieldType)
					}
				}
			}
		}
	} else if mce := ast.MacroCallExpression(); mce != nil {
		_ = b.buildMacroCallExpression(mce.(*objcparser.MacroCallExpressionContext))
		if sd := ast.StructDeclaratorList(); sd != nil {
			fieldType := ssa.CreateAnyType()
			for _, s := range sd.AllStructDeclarator() {
				sc := s.(*objcparser.StructDeclaratorContext)
				l := b.buildStructDeclarator(sc)
				if utils.IsNil(l) {
					continue
				}
				structTyp.AddField(b.EmitConstInst(l.GetName()), fieldType)
			}
		}
	}
}

func (b *astbuilder) buildSpecifierQualifierList(ast *objcparser.SpecifierQualifierListContext) ssa.Type {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	var ssatype ssa.Type
	if t := ast.TypeSpecifier(); t != nil {
		ssatype = b.buildTypeSpecifier(t.(*objcparser.TypeSpecifierContext))
	} else if t := ast.TypeQualifier(); t != nil {
		b.buildTypeQualifier(t.(*objcparser.TypeQualifierContext))
	} else if a := ast.AlignmentSpecifier(); a != nil {
		b.buildAlignmentSpecifier(a.(*objcparser.AlignmentSpecifierContext))
	}

	if s := ast.SpecifierQualifierList(); s != nil {
		inner := b.buildSpecifierQualifierList(s.(*objcparser.SpecifierQualifierListContext))
		if ssatype == nil {
			ssatype = inner
		}
	}
	return ssatype
}

func (b *astbuilder) buildStructDeclaratorList(ast *objcparser.StructDeclaratorListContext) []*ssa.Variable {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	var ret []*ssa.Variable
	for _, s := range ast.AllStructDeclarator() {
		if v := b.buildStructDeclarator(s.(*objcparser.StructDeclaratorContext)); !utils.IsNil(v) {
			ret = append(ret, v)
		}
	}
	return ret
}

func (b *astbuilder) buildStructDeclarator(ast *objcparser.StructDeclaratorContext) *ssa.Variable {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	var ret *ssa.Variable
	if d := ast.Declarator(); d != nil {
		left, _, _ := b.buildDeclarator(d.(*objcparser.DeclaratorContext), VARIABLE_KIND)
		ret = left
	}
	if e := ast.Expression(); e != nil {
		right, _ := b.buildExpression(e.(*objcparser.ExpressionContext), false)
		if ret != nil {
			b.AssignVariable(ret, right)
		}
	}
	return ret
}

func (b *astbuilder) buildDeclarationList(ast *objcparser.DeclarationListContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	for _, d := range ast.AllDeclaration() {
		b.buildDeclaration(d.(*objcparser.DeclarationContext))
	}
}

func (b *astbuilder) buildCompoundStatement(ast *objcparser.CompoundStatementContext, isBlock ...bool) {
	defer b.TrackLabelBody(ast)()
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if len(isBlock) > 0 && isBlock[0] {
		b.BuildSyntaxBlock(func() {
			if block := ast.BlockItemList(); block != nil {
				b.buildBlockItemList(block.(*objcparser.BlockItemListContext))
			}
		})
	} else {
		if block := ast.BlockItemList(); block != nil {
			b.buildBlockItemList(block.(*objcparser.BlockItemListContext))
		}
	}
}

func (b *astbuilder) buildBlockItemList(ast *objcparser.BlockItemListContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	depth := len(b.localTypedefs)
	b.localTypedefs = append(b.localTypedefs, nil)
	defer func() {
		b.localTypedefs[depth] = nil
		b.localTypedefs = b.localTypedefs[:depth]
	}()
	items := ast.AllBlockItem()
	for i := 0; i < len(items); i++ {
		if i+1 < len(items) && b.buildSplitTypedefDecl(items[i], items[i+1]) {
			i++
			continue
		}
		b.buildBlockItem(items[i].(*objcparser.BlockItemContext))
	}
}

// The permissive macro alternative can parse "T local;" as a bare
// macro followed by an expression statement. Recover only a known
// typedef followed by exactly one identifier.
func (b *astbuilder) buildSplitTypedefDecl(first, second objcparser.IBlockItemContext) bool {
	stmt := first.Statement()
	if stmt == nil {
		return false
	}
	m := stmt.MacroCallStatement()
	if m == nil || m.Identifier() == nil || m.MacroArgumentList() != nil || m.GetText() != m.Identifier().GetText() {
		return false
	}
	typ := b.lookupTypedef(m.Identifier().GetText())
	if typ == nil || second.Statement() == nil {
		return false
	}
	e := second.Statement().ExpressionStatement()
	if e == nil || e.CoreExpressions() == nil {
		return false
	}
	expr := e.CoreExpressions()
	start := expr.GetStart()
	if start == nil || start.GetTokenType() != objcparser.ObjCLexerIdentifier || start != expr.GetStop() || e.GetStart() != start {
		return false
	}
	defer b.SetRange(second)()
	value := b.GetDefaultValue(typ)
	if !b.Function.IsMain() {
		ssa.MarkUninitValue(value)
	}
	b.AssignVariable(b.CreateLocalVariable(start.GetText()), value)
	return true
}

func (b *astbuilder) buildBlockItem(ast *objcparser.BlockItemContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	// Prefer declaration (matches CParser blockItem order after grammar fix).
	if d := ast.Declaration(); d != nil {
		b.buildDeclaration(d.(*objcparser.DeclarationContext))
	} else if e := ast.Expression(); e != nil {
		b.buildExpression(e.(*objcparser.ExpressionContext), false)
	} else if s := ast.Statement(); s != nil {
		b.buildStatement(s.(*objcparser.StatementContext))
	}
}

func (b *astbuilder) buildStatement(ast *objcparser.StatementContext) {
	if b.IsBlockFinish() && ast.Identifier() == nil {
		return
	}
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if e := ast.ExpressionStatement(); e != nil {
		b.buildExpressionStatement(e.(*objcparser.ExpressionStatementContext))
	} else if e := ast.Expression(); e != nil {
		b.buildExpression(e.(*objcparser.ExpressionContext), false)
	} else if j := ast.JumpStatement(); j != nil {
		b.buildJumpStatement(j.(*objcparser.JumpStatementContext))
	} else if c := ast.CompoundStatement(); c != nil {
		b.buildCompoundStatement(c.(*objcparser.CompoundStatementContext), true)
	} else if s := ast.SelectionStatement(); s != nil {
		b.buildSelectionStatement(s.(*objcparser.SelectionStatementContext))
	} else if s := ast.StatementsExpression(); s != nil {
		b.buildStatementsExpression(s.(*objcparser.StatementsExpressionContext))
	} else if f := ast.ObjcForInStatement(); f != nil {
		if c, ok := f.(*objcparser.ObjcForInStatementContext); ok {
			b.buildObjcForInStatement(c)
		}
	} else if i := ast.IterationStatement(); i != nil {
		b.buildIterationStatement(i.(*objcparser.IterationStatementContext))
	} else if a := ast.AsmStatement(); a != nil {
		b.buildAsmStatement(a.(*objcparser.AsmStatementContext))
	} else if mcs := ast.MacroCallStatement(); mcs != nil {
		// 澶勭悊瀹忚皟鐢ㄨ鍙ワ紙濡?FF_DISABLE_DEPRECATION_WARNINGS锛?
		b.buildMacroCallStatement(mcs.(*objcparser.MacroCallStatementContext))
	} else if mi := ast.MacroIterationStatement(); mi != nil {
		b.buildMacroIterationStatement(mi.(*objcparser.MacroIterationStatementContext))
	} else if o := ast.ObjcTryStatement(); o != nil {
		if c, ok := o.(*objcparser.ObjcTryStatementContext); ok {
			b.buildObjcTryStatement(c)
		}
	} else if o := ast.ObjcThrowStatement(); o != nil {
		if c, ok := o.(*objcparser.ObjcThrowStatementContext); ok {
			b.buildObjcThrowStatement(c)
		}
	} else if o := ast.ObjcSynchronizedStatement(); o != nil {
		if c, ok := o.(*objcparser.ObjcSynchronizedStatementContext); ok {
			b.buildObjcSynchronizedStatement(c)
		}
	} else if o := ast.ObjcAutoreleasepoolStatement(); o != nil {
		if c, ok := o.(*objcparser.ObjcAutoreleasepoolStatementContext); ok {
			b.buildObjcAutoreleasepoolStatement(c)
		}
	} else if d := ast.CppDeleteStatement(); d != nil {
		if c, ok := d.(*objcparser.CppDeleteStatementContext); ok {
			b.buildCppDeleteStatement(c)
		}
	} else if id := ast.Identifier(); id != nil {
		b.buildLabeledStatement(ast, id.GetText())
	}
}

func (b *astbuilder) buildLabeledStatement(ast *objcparser.StatementContext, text string) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	label := b.EnterLabel(text, ast, inspectJump)
	if label == nil {
		return
	}
	label.Finish()
	if s, ok := ast.Statement().(*objcparser.StatementContext); ok {
		b.buildStatement(s)
	}
}

func (b *astbuilder) buildStatementsExpression(ast *objcparser.StatementsExpressionContext) ssa.Value {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	return nil
}

func (b *astbuilder) buildAsmStatement(ast *objcparser.AsmStatementContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()
}

func (b *astbuilder) buildObjcForInStatement(ast *objcparser.ObjcForInStatementContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	name := ""
	var iterableExpr objcparser.IExpressionContext
	cond, _ := ast.ObjcForInCondition().(*objcparser.ObjcForInConditionContext)
	if cond != nil {
		for _, id := range cond.AllIdentifier() {
			if id.GetText() != "in" {
				name = id.GetText()
			}
		}
		if name == "" && cond.Declarator() != nil {
			if d, ok := cond.Declarator().(*objcparser.DeclaratorContext); ok && d != nil {
				name, _ = b.objcParseDeclarator(ssa.CreateAnyType(), d)
			}
		}
		if ds := cond.DeclarationSpecifier(); ds != nil {
			if c, ok := ds.(*objcparser.DeclarationSpecifierContext); ok && c != nil {
				b.buildDeclarationSpecifier(c)
			}
		}
		iterableExpr = cond.Expression()
	}

	var iterable ssa.Value
	if e := iterableExpr; e != nil {
		if c, ok := e.(*objcparser.ExpressionContext); ok && c != nil {
			iterable, _ = b.buildExpression(c, false)
		}
	}
	if utils.IsNil(iterable) {
		iterable = b.EmitUndefined("for-in")
	}
	loop := b.CreateLoopBuilder()
	loop.SetFirst(func() []ssa.Value {
		return []ssa.Value{iterable}
	})
	loop.SetIterator(name, iterable)
	loop.SetBody(func() {
		if stmt, ok := ast.Statement().(*objcparser.StatementContext); ok && stmt != nil {
			b.buildStatement(stmt)
		}
	})
	loop.Finish()
}

func (b *astbuilder) buildIterationStatement(ast *objcparser.IterationStatementContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	loop := b.CreateLoopBuilder()
	if e := ast.Expression(); e != nil {
		var condition ssa.Value
		cond := e
		tail := ast.ExpressionList()
		loop.SetCondition(func() ssa.Value {
			if utils.IsNil(cond) {
				condition = b.EmitConstInst(true)
			} else {
				// recoverRange := b.SetRange(&cond.BaseParserRuleContext)
				// defer recoverRange()
				condition, _ = b.buildExpression(cond.(*objcparser.ExpressionContext), false)
			}
			if tail != nil {
				for _, expr := range tail.AllExpression() {
					condition, _ = b.buildExpression(expr.(*objcparser.ExpressionContext), false)
				}
			}
			if utils.IsNil(condition) {
				condition = b.EmitConstInst(true)
				// b.NewError(ssa.Warn, TAG, "loop condition expression is nil, default is true")
			}
			return condition
		})
	} else if condition, ok := ast.ForCondition().(*objcparser.ForConditionContext); ok {
		if init, ok := condition.ForInitClause().(*objcparser.ForInitClauseContext); ok {
			loop.SetFirst(func() []ssa.Value {
				recoverRange := b.SetRange(&init.BaseParserRuleContext)
				defer recoverRange()
				return b.buildForInitClause(init)
			})
		}
		if expr, ok := condition.ForExpression(0).(*objcparser.ForExpressionContext); ok {
			// build expression in header
			cond := expr
			loop.SetCondition(func() ssa.Value {
				var condition ssa.Value
				if utils.IsNil(cond) {
					condition = b.EmitConstInst(true)
				} else {
					// recoverRange := b.SetRange(&cond.BaseParserRuleContext)
					// defer recoverRange()
					conditions := b.buildForExpression(cond)
					for _, c := range conditions {
						condition = c
					}
				}
				if utils.IsNil(condition) {
					condition = b.EmitConstInst(true)
					// b.NewError(ssa.Warn, TAG, "loop condition expression is nil, default is true")
				}
				return condition
			})
		}
		if third, ok := condition.ForExpression(1).(*objcparser.ForExpressionContext); ok {
			// build latch
			loop.SetThird(func() []ssa.Value {
				// build third expression in loop.latch
				recoverRange := b.SetRange(&third.BaseParserRuleContext)
				defer recoverRange()
				return b.buildForExpression(third)
			})
		}
	}

	loop.SetBody(func() {
		if block, ok := ast.Statement().(*objcparser.StatementContext); ok {
			b.buildStatement(block)
		}
	})
	loop.Finish()
}

func (b *astbuilder) buildForInitClause(ast *objcparser.ForInitClauseContext) ssa.Values {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()
	var ret ssa.Values
	for _, item := range ast.AllForInitItem() {
		ret = append(ret, b.buildForInitItem(item.(*objcparser.ForInitItemContext))...)
	}
	return ret
}

func (b *astbuilder) buildForInitItem(ast *objcparser.ForInitItemContext) ssa.Values {
	if d := ast.ForDeclaration(); d != nil {
		return b.buildForDeclaration(d.(*objcparser.ForDeclarationContext))
	}
	if c := ast.CastExpression(); c != nil {
		castCtx := c.(*objcparser.CastExpressionContext)
		if op := ast.AssignmentOperator(); op != nil && ast.Expression() != nil {
			return ssa.Values{b.applyAssignmentFromCast(castCtx, op.(*objcparser.AssignmentOperatorContext), ast.Expression().(*objcparser.ExpressionContext))}
		}
		val, _ := b.buildCastExpression(castCtx, false)
		if utils.IsNil(val) {
			val = b.EmitConstInst(0)
		}
		return ssa.Values{val}
	}
	return nil
}

func (b *astbuilder) buildForDeclarations(ast *objcparser.ForDeclarationsContext) ssa.Values {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()
	var ret ssa.Values

	for _, f := range ast.AllForDeclaration() {
		ret = append(ret, b.buildForDeclaration(f.(*objcparser.ForDeclarationContext))...)
	}
	return ret
}

func (b *astbuilder) buildForDeclaration(ast *objcparser.ForDeclarationContext) ssa.Values {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if d := ast.DeclarationSpecifier(); d != nil {
		ssatype := b.buildDeclarationSpecifier(d.(*objcparser.DeclarationSpecifierContext))
		if l := ast.InitDeclaratorList(); l != nil {
			lefts, indexs := b.buildInitDeclaratorList(l.(*objcparser.InitDeclaratorListContext))
			for i, l := range lefts {
				if l.GetValue() == nil {
					right := b.GetDefaultValue(ssatype)
					if indexs[i] != -1 {
						newtype := ssa.NewSliceType(ssatype)
						newtype.Len = indexs[i]
						right = b.GetDefaultValue(newtype)
					}
					b.AssignVariable(l, right)
				}
			}
		}
	}

	return nil
}

func (b *astbuilder) buildForExpression(ast *objcparser.ForExpressionContext) ssa.Values {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	var ret ssa.Values
	for _, e := range ast.AllExpression() {
		value, _ := b.buildExpression(e.(*objcparser.ExpressionContext), false)
		ret = append(ret, value)
	}
	return ret
}

func (b *astbuilder) buildJumpStatement(ast *objcparser.JumpStatementContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if ast.Return() != nil {
		if e := ast.Expression(); e != nil {
			right, _ := b.buildExpression(e.(*objcparser.ExpressionContext), false)
			result := b.copyReturn(right)
			b.EmitReturn(ssa.Values{result})
		} else {
			b.EmitReturn(nil)
		}
	} else if ast.Goto() != nil {
		if id := ast.Identifier(); id != nil {
			b.EmitGoto(id.GetText(), ast)
		}
	} else if ast.Continue() != nil {
		if !b.Continue() {
			b.NewError(ssa.Error, TAG, UnexpectedContinueStmt())
		}
	} else if ast.Break() != nil {
		if !b.Break() {
			b.NewError(ssa.Error, TAG, UnexpectedBreakStmt())
		}
	}
}

func (b *astbuilder) buildIfStatement(ast *objcparser.SelectionStatementContext) {
	Ifbuilder := b.CreateIfBuilder()
	Ifbuilder.ExcludeTerminatedBranches = true

	build := func() func() {
		if expression := ast.Expression(); expression != nil {
			Ifbuilder.AppendItem(
				func() ssa.Value {
					recoverRange := b.SetRange(ast.Expression())
					b.AppendBlockRange()
					recoverRange()

					right, _ := b.buildExpression(expression.(*objcparser.ExpressionContext), false)
					return b.ensureValue(right)
				},
				func() {
					if s, ok := ast.Statement(0).(*objcparser.StatementContext); ok {
						b.buildStatement(s)
					}
				},
			)
		}

		if ast.Else() != nil {
			if elseBlock, ok := ast.Statement(1).(*objcparser.StatementContext); ok {
				return func() {
					b.buildStatement(elseBlock)
				}
			} else {
				return nil
			}
		}
		return nil
	}

	elseBlock := build()
	Ifbuilder.SetElse(elseBlock)
	Ifbuilder.Build()
}

func (b *astbuilder) buildSwitchStatement(ast *objcparser.SelectionStatementContext) {
	Switchbuilder := b.BuildSwitch()
	Switchbuilder.AutoBreak = false
	Switchbuilder.MatchLabels = true
	Switchbuilder.BuildCondition(func() ssa.Value {
		value, _ := b.buildExpression(ast.Expression().(*objcparser.ExpressionContext), false)
		return b.ensureValue(value)
	})

	var casepList []*objcparser.LabeledStatementContext
	var defaultp *objcparser.LabeledStatementContext

	for _, commCase := range ast.AllLabeledStatement() {
		if commSwitchCase := commCase.(*objcparser.LabeledStatementContext); commSwitchCase != nil {
			if commSwitchCase.Default() != nil {
				defaultp = commSwitchCase
			}
			if commSwitchCase.Case() != nil {
				// Ranges and a non-final default do not have a one-to-one
				// mapping from equality tests to source-ordered inputs.
				if len(commSwitchCase.AllExpression()) != 1 || defaultp != nil {
					Switchbuilder.MatchLabels = false
				}
				casepList = append(casepList, commSwitchCase)
			}
		}
	}

	Switchbuilder.BuildCaseSize(len(casepList))
	Switchbuilder.SetCase(func(i int) []ssa.Value {
		exprs := casepList[i].AllExpression()
		if len(exprs) == 0 {
			return nil
		}
		values := make([]ssa.Value, 0, len(exprs))
		for _, raw := range exprs {
			e, _ := raw.(*objcparser.ExpressionContext)
			if e == nil {
				continue
			}
			value, _ := b.buildExpression(e, false)
			if utils.IsNil(value) {
				// Keep the label and its body even when an expression such as
				// sizeof("item") - 1 cannot be evaluated by this frontend.
				value = b.EmitUndefined(e.GetText())
			}
			values = append(values, value)
		}
		return values
	})

	buildBody := func(label *objcparser.LabeledStatementContext) {
		for _, child := range label.GetChildren() {
			switch item := child.(type) {
			case *objcparser.StatementContext:
				b.buildStatement(item)
			case *objcparser.DeclarationContext:
				b.buildDeclaration(item)
			}
		}
	}
	Switchbuilder.BuildBody(func(i int) {
		buildBody(casepList[i])
	})

	// default
	if defaultp != nil {
		Switchbuilder.BuildDefault(func() {
			buildBody(defaultp)
		})
	}

	Switchbuilder.Finish()
}

func (b *astbuilder) buildSelectionStatement(ast *objcparser.SelectionStatementContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if ast.If() != nil {
		b.buildIfStatement(ast)
	} else if ast.Switch() != nil {
		b.buildSwitchStatement(ast)
	}
}

func (b *astbuilder) buildExpressionStatement(ast *objcparser.ExpressionStatementContext) ssa.Values {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	if e := ast.Expression(); e != nil && ast.CoreExpressions() == nil {
		right, _ := b.buildExpression(e.(*objcparser.ExpressionContext), false)
		return ssa.Values{right}
	}
	if a := ast.CoreExpressions(); a != nil {
		return b.buildCoreExpressions(a.(*objcparser.CoreExpressionsContext))
	}
	return nil
}

func (b *astbuilder) buildAssignmentExpressions(ast *objcparser.AssignmentExpressionsContext) ssa.Values {
	var ret ssa.Values
	for _, a := range ast.AllAssignmentExpression() {
		ret = append(ret, b.buildAssignmentExpression(a.(*objcparser.AssignmentExpressionContext)))
	}
	return ret
}

func (b *astbuilder) buildCoreExpressions(ast *objcparser.CoreExpressionsContext) ssa.Values {
	var ret ssa.Values
	for _, a := range ast.AllCoreExpression() {
		ret = append(ret, b.buildCoreExpression(a.(*objcparser.CoreExpressionContext)))
	}
	return ret
}

func inspectJump(tree antlr.Tree) (string, bool) {
	switch n := tree.(type) {
	case *objcparser.FunctionDefinitionContext:
		return "", true
	case *objcparser.JumpStatementContext:
		if id := n.Identifier(); id != nil && n.Goto() != nil {
			return id.GetText(), false
		}
	}
	return "", false
}

type unionSlots struct{ byRank, byName map[string]ssa.Value }

// Only same-rank integer members are known to fully replace each other
// without target ABI information. Exclude bit-fields and partial overlaps.
func (b *astbuilder) bindUnionInteger(t *ssa.ObjectType, spec objcparser.ISpecifierQualifierListContext, name string, key ssa.Value) {
	rank := "int"
	for s := spec; s != nil; s = s.SpecifierQualifierList() {
		ty := s.TypeSpecifier()
		if ty == nil {
			continue
		}
		switch ty.GetText() {
		case "signed", "unsigned", "int":
		case "short", "char":
			rank = ty.GetText()
		case "long":
			if rank == "long" {
				rank = "long long"
			} else {
				rank = "long"
			}
		default:
			return
		}
	}
	if b.unionKeys == nil {
		b.unionKeys = make(map[*ssa.ObjectType]*unionSlots)
	}
	slots := b.unionKeys[t]
	if slots == nil {
		slots = &unionSlots{byRank: make(map[string]ssa.Value), byName: make(map[string]ssa.Value)}
		b.unionKeys[t] = slots
	}
	if slots.byRank[rank] == nil {
		slots.byRank[rank] = key
	}
	slots.byName[name] = slots.byRank[rank]
}

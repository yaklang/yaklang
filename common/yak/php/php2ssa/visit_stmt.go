package php2ssa

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	phpparser "github.com/yaklang/yaklang/common/yak/php/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (y *builder) VisitEnumDeclaration(raw phpparser.IEnumDeclarationContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.EnumDeclarationContext)
	if i == nil {
		return nil
	}

	return nil
}

func (y *builder) VisitGlobalConstantDeclaration(raw phpparser.IGlobalConstantDeclarationContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.GlobalConstantDeclarationContext)
	if i == nil {
		return nil
	}
	y.VisitAttributes(i.Attributes())
	for _, initializerContext := range i.AllIdentifierInitializer() {
		name, value := y.VisitIdentifierInitializer(initializerContext)
		y.AssignConst(name, value)
		variable := y.CreateVariable(name)
		variable.Assign(value)
		y.GetProgram().SetExportValue(name, value)
	}
	return nil
}

func namespaceNeedsDeclare(raw []*phpparser.NamespaceStatementContext, prog *ssa.Program) bool {
	if prog == nil {
		return true
	}
	for _, stmt := range raw {
		if stmt == nil {
			continue
		}
		if fn := stmt.FunctionDeclaration(); fn != nil {
			name := fn.GetText()
			if i, ok := fn.(*phpparser.FunctionDeclarationContext); ok && i.CallableIdentifier() != nil {
				name = i.CallableIdentifier().GetText()
			}
			if prog.GetExportValue(name) == nil {
				return true
			}
			continue
		}
		if cls := stmt.ClassDeclaration(); cls != nil {
			name := cls.GetText()
			if i, ok := cls.(*phpparser.ClassDeclarationContext); ok && i.Identifier() != nil {
				name = i.Identifier().GetText()
			}
			if _, ok := prog.GetExportType(name); !ok {
				return true
			}
			continue
		}
		if gc := stmt.GlobalConstantDeclaration(); gc != nil {
			i, _ := gc.(*phpparser.GlobalConstantDeclarationContext)
			if i == nil {
				return true
			}
			for _, init := range i.AllIdentifierInitializer() {
				j, _ := init.(*phpparser.IdentifierInitializerContext)
				if j == nil || j.Identifier() == nil {
					return true
				}
				if prog.GetExportValue(j.Identifier().GetText()) == nil {
					return true
				}
			}
			continue
		}
		if enumDecl := stmt.EnumDeclaration(); enumDecl != nil {
			name := enumDecl.GetText()
			if i, ok := enumDecl.(*phpparser.EnumDeclarationContext); ok && i.Identifier() != nil {
				name = i.Identifier().GetText()
			}
			if _, ok := prog.GetExportType(name); !ok {
				return true
			}
		}
	}
	return false
}

func visitNamespaceUseDeclarations(raw []phpparser.INamespaceStatementContext, visit func(phpparser.IUseDeclarationContext) interface{}) {
	if len(raw) == 0 || visit == nil {
		return
	}
	for _, stmt := range raw {
		if stmt == nil {
			continue
		}
		ctx, ok := stmt.(*phpparser.NamespaceStatementContext)
		if !ok {
			continue
		}
		if decl := ctx.UseDeclaration(); decl != nil {
			visit(decl)
		}
	}
}

func (y *builder) VisitNamespaceOnlyUse(raw phpparser.INamespaceDeclarationContext) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	i, _ := raw.(*phpparser.NamespaceDeclarationContext)
	if i == nil {
		return
	}
	usedeclHanlder := func() {
		visitNamespaceUseDeclarations(i.AllNamespaceStatement(), y.VisitUseDeclaration)
	}
	prog := y.GetProgram().GetApplication() //拿到主app
	nameSpacePath := y.VisitNamespacePath(i.NamespacePath())
	namespaceName := strings.Join(nameSpacePath, ".")
	if len(nameSpacePath) == 0 {
		usedeclHanlder()
		return
	}
	library, b := prog.GetLibrary(namespaceName)
	if b {
		functionBuilder := library.GetAndCreateFunctionBuilder(namespaceName, string(ssa.InitFunctionName))
		currentBuilder := y.FunctionBuilder
		y.FunctionBuilder = functionBuilder
		usedeclHanlder()
		defer func() {
			y.FunctionBuilder = currentBuilder
		}()
	}
}

type namespaceDeclarationKey string

// Directory workers can declare classes in the same namespace. Its @init
// builder owns one editor and current block, so keep the whole declaration
// together. Separate applications and namespaces still build independently.
func lockNamespaceDeclarations(app *ssa.Program, name string) func() {
	raw, _ := app.AnalysisCache.LoadOrStore(namespaceDeclarationKey(name), new(sync.Mutex))
	mu := raw.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func (y *builder) VisitNamespaceDeclaration(raw phpparser.INamespaceDeclarationContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*phpparser.NamespaceDeclarationContext)
	if i == nil {
		return nil
	}
	nameSpaceStmt := func(build func(*phpparser.NamespaceStatementContext)) {
		for _, stmt := range i.AllNamespaceStatement() {
			if i, ok := stmt.(*phpparser.NamespaceStatementContext); ok {
				build(i)
			}
		}
	}
	normalStatement := func() {
		nameSpaceStmt(func(nsc *phpparser.NamespaceStatementContext) {
			y.VisitStatement(nsc.Statement())
		})
	}
	declareStatement := func() {
		nameSpaceStmt(func(i *phpparser.NamespaceStatementContext) {
			y.VisitFunctionDeclaration(i.FunctionDeclaration())
			y.VisitClassDeclaration(i.ClassDeclaration())
			y.VisitGlobalConstantDeclaration(i.GlobalConstantDeclaration())
			y.VisitEnumDeclaration(i.EnumDeclaration())
		})
	}
	//compose child app
	hasName := i.NamespacePath() != nil

	prog := y.GetProgram().GetApplication() //拿到主app
	nameSpacePath := y.VisitNamespacePath(i.NamespacePath())
	namespaceName := strings.Join(nameSpacePath, ".")
	switchToNamespace := func() (*ssa.Program, func()) {
		library, _ := prog.GetLibrary(namespaceName)
		if library == nil {
			library = prog.NewLibrary(namespaceName, []string{prog.Loader.GetBasePath()})
		}
		//if custom syntax, only syntax it
		library.PushEditor(prog.GetCurrentEditor())
		functionBuilder := library.GetAndCreateFunctionBuilder(namespaceName, string(ssa.InitFunctionName))
		functionBuilder.SetEditor(y.FunctionBuilder.GetEditor())
		functionBuilder.SetBuildSupport(y.FunctionBuilder)
		currentBuilder := y.FunctionBuilder
		y.FunctionBuilder = functionBuilder
		return library, func() {
			y.FunctionBuilder = currentBuilder
		}
	}

	switch {
	case hasName && y.PreHandler():
		defer lockNamespaceDeclarations(prog, namespaceName)()
		// has name, and in pre-handler,  build this namespace and set lazyBuild in function
		y.callback(namespaceName, y.FunctionBuilder.GetEditor().GetFilename())
		_, f := switchToNamespace()
		defer f()
		program := y.GetProgram()
		program.PkgName = namespaceName
		declareStatement()
	case hasName && !y.PreHandler():
		// this statenment should effect on outter
		namespace, f := switchToNamespace()
		f()
		currentProg := y.GetProgram()
		y.SetProgram(namespace)
		normalStatement()
		y.SetProgram(currentProg)
	case !hasName && !y.PreHandler():
		prog.PkgName = namespaceName
		// build this un-name namespace
		declareStatement()
		normalStatement()
	}

	return nil
}

func (y *builder) VisitNamespaceOnlyUseSemi(raw phpparser.INamespaceDeclarationSemiContext) {
	if y == nil || raw == nil || y.IsStop() {
		return
	}
	i, _ := raw.(*phpparser.NamespaceDeclarationSemiContext)
	if i == nil {
		return
	}
	usedeclHanlder := func() {
		visitNamespaceUseDeclarations(i.AllNamespaceStatement(), y.VisitUseDeclaration)
	}
	prog := y.GetProgram().GetApplication()
	nameSpacePath := y.VisitNamespacePath(i.NamespacePath())
	namespaceName := strings.Join(nameSpacePath, ".")
	if len(nameSpacePath) == 0 {
		usedeclHanlder()
		return
	}
	library, b := prog.GetLibrary(namespaceName)
	if b {
		functionBuilder := library.GetAndCreateFunctionBuilder(namespaceName, string(ssa.InitFunctionName))
		currentBuilder := y.FunctionBuilder
		y.FunctionBuilder = functionBuilder
		usedeclHanlder()
		defer func() {
			y.FunctionBuilder = currentBuilder
		}()
	}
}

func (y *builder) VisitUseDeclaration(raw phpparser.IUseDeclarationContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.UseDeclarationContext)
	if i == nil {
		return nil
	}
	var opmode string
	if i.GetOpmode() != nil {
		opmode = strings.TrimSpace(i.GetOpmode().GetText())
	} else {
		opmode = ""
	}
	prog := y.GetProgram()
	list, _ := i.UseDeclarationContentList().(*phpparser.UseDeclarationContentListContext)
	if list == nil {
		return nil
	}
	checkNamespace := func(name ...string) *ssa.Program {
		namespaceName := strings.Join(name, ".")
		namespace, _ := prog.GetLibrary(namespaceName)
		if namespace == nil {
			return nil
		}
		return namespace
	}
	getOrCreateNamespace := func(name ...string) *ssa.Program {
		program := checkNamespace(name...)
		if !utils.IsNil(program) {
			return program
		}
		namespaceName := strings.Join(name, ".")
		library, err := prog.GetOrCreateLibrary(namespaceName)
		if err != nil {
			return nil
		} else {
			return library
		}
	}
	for _, listContext := range list.AllNamespaceUseDeclaration() {
		path, aliasMap := y.VisitNamespaceUseDeclaration(listContext)
		namespace := getOrCreateNamespace(path...)
		if namespace == nil {
			log.Warnf("namespace %s not found", path)
		}

		// Preserve a deterministic order for grouped imports. Every clause
		// must be registered, including the clauses after a library alias.
		names := make([]string, 0, len(aliasMap))
		for name := range aliasMap {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, realName := range names {
			currentName := aliasMap[realName]
			if opmode == "" || opmode == "function" {
				parts := path
				if listContext.NamespaceUseTail() == nil && len(path) == 1 && path[0] == realName && listContext.NamespacePath() != nil && len(listContext.NamespacePath().AllIdentifier()) == 1 {
					parts = nil
				}
				y.importAlias(parts, realName, currentName, opmode == "function")
			}
			switch opmode {
			case "const", "function":
				if namespace != nil {
					if err := prog.ImportValueFromLib(namespace, realName); err != nil {
						log.Errorf("get namespace value fail: %s", err)
					}
				}
			default:
				//有两种情况，cls、整个命名空间和下面的
				if cls := y.GetProgram().GetBluePrint(currentName); !utils.IsNil(cls) {
					log.Warnf("current builder has classblue: %s", cls)
					continue
				}
				if namespace != nil {
					if err := prog.ImportTypeFromLib(namespace, realName, listContext); err != nil {
						log.Errorf("get namespace type fail: %s", err)
					} else if typ, ok := prog.ReadImportType(realName); ok {
						if bluePrint, ok := typ.(*ssa.Blueprint); ok && !utils.IsNil(bluePrint) {
							prog.Blueprint.Set(currentName, bluePrint)
						}
					}
				}

				if namespace := checkNamespace(append(path, realName)...); namespace != nil {
					if err := prog.ImportAll(namespace); err != nil {
						log.Errorf("get namespace all fail: %s", err)
						return nil
					}

					//todo:
					namespace.ExportValue.ForEach(func(exportName string, value ssa.Value) bool {
						if function, ok := ssa.ToFunction(value); ok {
							name := fmt.Sprintf("%s\\%s", currentName, function.GetName())
							prog.Funcs.Set(name, function)
						}
						_ = exportName
						return true
					})
					namespace.ExportType.ForEach(func(exportName string, t ssa.Type) bool {
						if bluePrint, ok := t.(*ssa.Blueprint); ok {
							name := fmt.Sprintf("%s\\%s", currentName, bluePrint.Name)
							prog.Blueprint.Set(name, bluePrint)
						}
						_ = exportName
						return true
					})

					continue
				}
				if namespace != nil {
					if bluePrint := namespace.GetBluePrint(realName, listContext); !utils.IsNil(bluePrint) {
						prog.Blueprint.Set(currentName, bluePrint)
					}
				}
			}
		}
	}
	return nil
}

func (y *builder) VisitStatement(raw phpparser.IStatementContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.StatementContext)
	if i == nil {
		return nil
	}

	if r := i.LabelStatement(); r != nil {
		y.VisitLabelStatement(r)
	} else if y.IsBlockFinish() {
		// A plain assignment can still mutate the scope after a jump even
		// though the emitter refuses to append instructions to a closed block.
		return nil
	} else if b := i.BlockStatement(); b != nil {
		y.VisitBlockStatement(b)
	} else if r := i.IfStatement(); r != nil {
		y.VisitIfStatement(r)
	} else if r := i.WhileStatement(); r != nil {
		y.VisitWhileStatement(r)
	} else if r := i.DoWhileStatement(); r != nil {
		y.VisitDoWhileStatement(r)
	} else if i.ForStatement() != nil {
		y.VisitForStatement(i.ForStatement())
	} else if r := i.SwitchStatement(); r != nil {
		y.VisitSwitchStatement(r)
	} else if r := i.BreakStatement(); r != nil {
		y.VisitBreakStatement(r)
	} else if r := i.ContinueStatement(); r != nil {
		y.VisitContinueStatement(r)
	} else if r := i.ReturnStatement(); r != nil {
		y.VisitReturnStatement(r)
	} else if i.YieldExpression() != nil {
		y.VisitYieldExpression(i.YieldExpression())
	} else if i.GlobalStatement() != nil {
		y.VisitGlobalStatement(i.GlobalStatement())
	} else if i.StaticVariableStatement() != nil {
		y.VisitStaticVariableStatement(i.StaticVariableStatement())
	} else if i.EchoStatement() != nil {
		y.VisitEchoStatement(i.EchoStatement())
	} else if i.ExpressionStatement() != nil {
		y.VisitExpressionStatement(i.ExpressionStatement())
	} else if i.UnsetStatement() != nil {
		y.VisitUnsetStatement(i.UnsetStatement())
	} else if i.ForeachStatement() != nil {
		y.VisitForeachStatement(i.ForeachStatement())
	} else if i.TryCatchFinally() != nil {
		y.VisitTryCatchFinally(i.TryCatchFinally())
	} else if i.ThrowStatement() != nil {
		y.VisitThrowStatement(i.ThrowStatement())
	} else if i.GotoStatement() != nil {
		y.VisitGotoStatement(i.GotoStatement())
	} else if i.DeclareStatement() != nil {
		y.VisitDeclareStatement(i.DeclareStatement())
	} else if i.ExpressionStatement() != nil {
		y.VisitExpressionStatement(i.ExpressionStatement())
	} else if i.EmptyStatement_() != nil {
		y.VisitEmptyStatement(i.EmptyStatement_())
	} else if i.InlineHtmlStatement() != nil {
		y.VisitInlineHtmlStatement(i.InlineHtmlStatement())
	} else {
		log.Infof("unknown statement: %v", i.GetText())
	}

	return nil
}

func (y *builder) VisitNamespaceDeclarationSemi(raw phpparser.INamespaceDeclarationSemiContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*phpparser.NamespaceDeclarationSemiContext)
	if i == nil {
		return nil
	}
	namespaceDecls := func() []*phpparser.NamespaceStatementContext {
		ret := make([]*phpparser.NamespaceStatementContext, 0, len(i.AllNamespaceStatement()))
		for _, stmt := range i.AllNamespaceStatement() {
			if i, ok := stmt.(*phpparser.NamespaceStatementContext); ok {
				ret = append(ret, i)
			}
		}
		return ret
	}
	nameSpaceStmt := func(build func(*phpparser.NamespaceStatementContext)) {
		for _, stmt := range namespaceDecls() {
			build(stmt)
		}
	}
	normalStatement := func() {
		nameSpaceStmt(func(nsc *phpparser.NamespaceStatementContext) {
			y.VisitStatement(nsc.Statement())
		})
	}
	declareStatement := func() {
		nameSpaceStmt(func(i *phpparser.NamespaceStatementContext) {
			y.VisitFunctionDeclaration(i.FunctionDeclaration())
			y.VisitClassDeclaration(i.ClassDeclaration())
			y.VisitGlobalConstantDeclaration(i.GlobalConstantDeclaration())
			y.VisitEnumDeclaration(i.EnumDeclaration())
		})
	}
	hasName := i.NamespacePath() != nil

	prog := y.GetProgram().GetApplication()
	nameSpacePath := y.VisitNamespacePath(i.NamespacePath())
	namespaceName := strings.Join(nameSpacePath, ".")
	switchToNamespace := func() (*ssa.Program, func()) {
		library, _ := prog.GetLibrary(namespaceName)
		if library == nil {
			library = prog.NewLibrary(namespaceName, []string{prog.Loader.GetBasePath()})
		}
		library.PushEditor(prog.GetCurrentEditor())
		functionBuilder := library.GetAndCreateFunctionBuilder(namespaceName, string(ssa.InitFunctionName))
		functionBuilder.SetEditor(y.FunctionBuilder.GetEditor())
		functionBuilder.SetBuildSupport(y.FunctionBuilder)
		currentBuilder := y.FunctionBuilder
		y.FunctionBuilder = functionBuilder
		return library, func() {
			y.FunctionBuilder = currentBuilder
		}
	}

	switch {
	case hasName && y.PreHandler():
		defer lockNamespaceDeclarations(prog, namespaceName)()
		y.callback(namespaceName, y.FunctionBuilder.GetEditor().GetFilename())
		_, f := switchToNamespace()
		defer f()
		program := y.GetProgram()
		program.PkgName = namespaceName
		declareStatement()
	case hasName && !y.PreHandler():
		namespace, f := switchToNamespace()
		if namespaceNeedsDeclare(namespaceDecls(), namespace) {
			declareStatement()
		}
		f()
		currentProg := y.GetProgram()
		y.SetProgram(namespace)
		normalStatement()
		y.SetProgram(currentProg)
	case !hasName && !y.PreHandler():
		prog.PkgName = namespaceName
		declareStatement()
		normalStatement()
	}

	return nil
}

// VisitLabelStatement check id: as goto target
func (y *builder) VisitLabelStatement(raw phpparser.ILabelStatementContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.LabelStatementContext)
	if i == nil {
		return nil
	}

	return nil
}

func (y *builder) VisitBlockStatement(raw phpparser.IBlockStatementContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.BlockStatementContext)
	if i == nil {
		return nil
	}

	y.VisitInnerStatementList(i.InnerStatementList())

	return nil
}

func (y *builder) VisitInnerStatementList(raw phpparser.IInnerStatementListContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.InnerStatementListContext)
	if i == nil {
		return nil
	}
	for _, is := range i.AllInnerStatement() {
		y.VisitInnerStatement(is)
	}

	return nil
}

func (y *builder) VisitInnerStatement(raw phpparser.IInnerStatementContext) interface{} {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.InnerStatementContext)
	if i == nil {
		return nil
	}

	if i.Statement() != nil {
		y.VisitStatement(i.Statement())
	} else if i.FunctionDeclaration() != nil {
		y.VisitFunctionDeclaration(i.FunctionDeclaration())
	} else if i.ClassDeclaration() != nil {
		y.VisitClassDeclaration(i.ClassDeclaration())
	} else if i.EnumDeclaration() != nil {
		y.VisitEnumDeclaration(i.EnumDeclaration())
	} else {
		log.Infof("unknown inner statement: %v", i.GetText())
	}

	return nil
}

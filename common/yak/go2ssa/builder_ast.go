package go2ssa

import (
	"fmt"
	"github.com/yaklang/antlr/v4"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	gol "github.com/yaklang/yaklang/common/yak/antlr4go/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// entry point
func (b *astbuilder) build(ast *gol.SourceFileContext) {
	recoverRange := b.SetRange(&ast.BaseParserRuleContext)
	defer recoverRange()

	var pkgNameCurrent string

	var exportHandler = func() {
		lib := b.GetProgram()
		for structName, structType := range b.GetStructAll() {
			lib.SetExportType(structName, structType)
		}
		for aliasName, aliasType := range b.GetAliasAll() {
			lib.SetExportType(aliasName, aliasType)
		}
		b.GetProgram().Funcs.ForEach(func(funcName string, funcValue *ssa.Function) bool {
			// Receiver methods belong to their receiver's method set, never to the
			// package namespace. A named type's synthetic constructor stands for the
			// type, not a package-level value. Only an exported function is visible
			// to another package, and it is published under the name importers use.
			if funcValue.IsMethod() || funcValue.GetName() == string(ssa.MainFunctionName) {
				return true
			}
			exportName := funcValue.GetName()
			if exportName == "" {
				exportName = funcName
			}
			if _, isType := lib.GetExportType(exportName); isType {
				return true
			}
			if goExportedName(exportName) {
				lib.SetExportValue(exportName, funcValue)
			}
			return true
		})
		for globalName, globalValue := range b.GetGlobalVariables() {
			if goExportedName(globalName) {
				lib.SetExportValue(globalName, globalValue)
			}
		}
	}
	_ = exportHandler

	if b.PreHandler() {
		// Stage 1 capture: package library key + imported package names as plain strings,
		// so the deferred cross-file linking task below holds no AST.
		var importLibraries []string
		if packag, ok := ast.PackageClause().(*gol.PackageClauseContext); ok {
			pkgPath := b.buildPackage(packag)
			pkgNameCurrent = pkgPath[0]
			prog := b.GetProgram()
			application := prog.Application

			global := application.GlobalVariablesBlueprint.Container()
			if global == nil {
				// Container not yet initialized (InitHandler hasn't run yet
				// for the first file). Initialize it here so that subsequent
				// code (import handling, declaration processing) can use it.
				container := b.EmitEmptyContainer()
				application.GlobalVariablesBlueprint.InitializeWithContainer(container)
				global = container
			}

			initHandler := func(name string) {
				variable := b.CreateMemberCallVariable(global, b.EmitConstInstPlaceholder(name))
				emptyContainer := b.EmitEmptyContainer()
				b.AssignVariable(variable, emptyContainer)
			}
			initHandler(pkgNameCurrent)

			b.pkgNameCurrent = sourcePackageName(pkgNameCurrent)

			lib, skip := prog.GetLibrary(pkgPath[0])
			if skip {
				return
			}
			if lib == nil {
				lib = prog.NewLibrary(pkgPath[0], pkgPath)
				// Initialize library's GlobalVariablesBlueprint container with the package scope
				if lib.GlobalVariablesBlueprint != nil {
					pkgScope := b.ReadMemberCallValue(global, b.EmitConstInstPlaceholder(pkgNameCurrent))
					lib.GlobalVariablesBlueprint.InitializeWithContainer(pkgScope)
				}
			}
			lib.PushEditor(prog.GetCurrentEditor())
			init := lib.GetAndCreateFunction(pkgNameCurrent, string(ssa.MainFunctionName))
			init.SetType(ssa.NewFunctionType("", []ssa.Type{ssa.CreateAnyType()}, ssa.CreateAnyType(), false))
			// builder := lib.GetAndCreateFunctionBuilder(lib.GetCurrentEditor().GetUrl(), string(ssa.MainFunctionName))
			builder := lib.GetAndCreateFunctionBuilder(pkgNameCurrent, string(ssa.MainFunctionName))

			if builder != nil {
				builder.SetBuildSupport(b.FunctionBuilder)
				builder.SetEditor(prog.GetApplication().GetCurrentEditor())
				currentBuilder := b.FunctionBuilder
				b.FunctionBuilder = builder
				defer builder.SetRange(packag)()
				defer func() {
					// Program errors already belong to the application. Copying
					// GetErrors back into it doubles the list on every file.
					b.FunctionBuilder = currentBuilder
				}()
			}

			store := b.StoreFunctionBuilder()
			b.AddGlobalVariable("", func() ssa.Value {
				switchHandler := b.SwitchFunctionBuilder(store)
				defer func() {
					switchHandler()
				}()
				return b.EmitConstInst(0)
			})
		}

		for _, impo := range ast.AllImportDecl() {
			names, paths := b.buildImportDecl(impo.(*gol.ImportDeclContext))

			for i, name := range names {
				pkg := b.importLibrary(paths[i])
				if pkg == "" {
					pkg = paths[i][strings.LastIndexByte(paths[i], '/')+1:]
				}
				if pkg == "" {
					continue
				}
				b.SetImportPackage(name, pkg, paths[i], ssa.DetachAST(impo.(*gol.ImportDeclContext).ImportSpec(i)))
				importLibraries = append(importLibraries, pkg)
			}
		}

		// Stage 1: the only genuinely-deferred top-level work is cross-file
		// ImportAll (must run after every package skeleton exists). Register it as
		// a data-driven deferred task capturing only strings (package + import names),
		// never the file AST. It runs in pass2 before function
		// bodies (LazyBuild/Finish), matching the original ordering. This replaces
		// the pass2 BuildFromAST(whole-ast) top-level closure for Go. In legacy
		// mode the closure still runs and links imports in the else-branch below,
		// so skip this task to avoid a redundant (idempotent) ImportAll.
		if prog := b.GetProgram(); prog != nil && pkgNameCurrent != "" && len(importLibraries) > 0 {
			app := prog.GetApplication()
			if app == nil {
				app = prog
			}
			fileEditor := app.GetCurrentEditor()
			capturedPkg := pkgNameCurrent
			capturedImports := importLibraries
			taskKey := capturedPkg
			if fileEditor != nil {
				taskKey = fileEditor.GetUrl()
			}
			prog.RegisterDeferredBuild(ssa.DeferredBuildKindHelper, "go-import-link:"+taskKey, func() {
				if fileEditor != nil {
					app.PushEditor(fileEditor)
					defer app.PopEditor(true)
				}
				lib, _ := app.GetLibrary(capturedPkg)
				if lib == nil {
					return
				}
				for _, name := range capturedImports {
					if il, _ := app.GetOrCreateLibrary(name); il != nil {
						lib.ImportAll(il)
					}
				}
			})
		}

		// Ensure imported packages are materialized as ExternLib deterministically.
		// Previously this ran via a lazy global-variable builder, which could lead to
		// non-deterministic Undefined vs ExternLib resolution depending on execution order.
		b.handleImportPackage()
		if ed := b.GetEditor(); ed != nil {
			b.collectWrites(b.GetProgram(), ed.GetSourceCode())
		}

		for _, decl := range ast.AllDeclaration() {
			if decl, ok := decl.(*gol.DeclarationContext); ok {
				b.buildDeclaration(decl, true)
			}
		}

		for _, meth := range ast.AllMethodDecl() {
			if meth, ok := meth.(*gol.MethodDeclContext); ok {
				b.buildMethodDeclFront(meth)
			}
		}

		// AllDeclaration runs first and registers package globals via AddGlobalVariable.
		// Register Go init() before other functions so init-related lazy builders / symbol
		// order align with Go semantics (init runs after globals are declared, before
		// other package-level functions).
		for _, fun := range ast.AllFunctionDecl() {
			if funCtx, ok := fun.(*gol.FunctionDeclContext); ok {
				if functionDeclName(funCtx) == goInitFunctionName {
					b.buildFunctionDeclFront(funCtx)
				}
			}
		}
		for _, fun := range ast.AllFunctionDecl() {
			if funCtx, ok := fun.(*gol.FunctionDeclContext); ok {
				if functionDeclName(funCtx) == goInitFunctionName {
					continue
				}
				b.buildFunctionDeclFront(funCtx)
			}
		}

		for n, s := range b.GetStructAll() {
			if i, ok := s.(*ssa.InterfaceType); ok {
				bp := b.GetBluePrint(n)
				if bp == nil {
					b.NewError(ssa.Error, TAG, NotCreateBluePrint(n))
					continue
				}
				store := b.StoreFunctionBuilder()
				fun, ok := ssa.ToFunction(bp.Constructor)
				if !ok {
					continue
				}
				log.Debugf("add interface funcName = %s", fun.GetName())
				fun.AddLazyBuilder(func() {
					log.Debugf("build interface funcName = %s", fun.GetName())
					switchHandler := b.SwitchFunctionBuilder(store)
					defer func() {
						switchHandler()
					}()

					interfaceBp := b.GetBluePrint(n)
					if interfaceBp == nil {
						b.NewError(ssa.Error, TAG, NotCreateBluePrint(n))
						return
					}

					for typeName, t := range b.GetStructAll() {
						if t.GetTypeKind() == ssa.InterfaceTypeKind || !hasGoInterfaceMethods(t, i) {
							continue
						}
						implBp := b.GetBluePrint(typeName)
						if implBp == nil {
							b.NewError(ssa.Error, TAG, NotCreateBluePrint(typeName))
							continue
						}
						implBp.AddInterfaceBlueprint(interfaceBp)
					}
				}, false)
			}
		}
		exportHandler()

		ssa.ReleaseASTRoot(ast)
	} else {
		if packag, ok := ast.PackageClause().(*gol.PackageClauseContext); ok {
			pkgPath := b.buildPackage(packag)
			prog := b.GetProgram()
			lib, _ := prog.GetLibrary(pkgPath[0])

			if lib == nil {
				b.NewError(ssa.Error, TAG, "no library found for package %s", pkgPath[0])
			}

			for _, impo := range ast.AllImportDecl() {
				names, _ := b.buildImportDecl(impo.(*gol.ImportDeclContext))
				for _, name := range names {
					if lib, _ := b.GetImportPackage(name); lib != nil {
						b.GetProgram().ImportAll(lib)
					}
				}
			}
			builder := lib.GetAndCreateFunctionBuilder(pkgNameCurrent, string(ssa.MainFunctionName))

			if builder != nil {
				builder.SetBuildSupport(b.FunctionBuilder)
				builder.SetEditor(prog.GetApplication().GetCurrentEditor())
				currentBuilder := b.FunctionBuilder
				b.FunctionBuilder = builder
				defer func() {
					// Errors are shared through the application owner already.
					b.FunctionBuilder = currentBuilder
				}()
			}
		}
	}
}

func (b *astbuilder) buildPackage(p *gol.PackageClauseContext) []string {
	recoverRange := b.SetRange(&p.BaseParserRuleContext)
	defer recoverRange()

	if n := p.PackageName(); n != nil {
		re := b.buildPackageName(n.(*gol.PackageNameContext))
		if b.packages != nil {
			if id := b.packages.declared[re]; id != "" {
				re = id
			}
		}
		return []string{re}
	}
	return []string{""}
}

func (b *astbuilder) buildPackageName(packageName *gol.PackageNameContext) string {
	recoverRange := b.SetRange(&packageName.BaseParserRuleContext)
	defer recoverRange()

	if id := packageName.IDENTIFIER(); id != nil {
		return id.GetText()
	}
	return ""
}

func (b *astbuilder) buildImportDecl(importDecl *gol.ImportDeclContext) ([]string, []string) {
	recoverRange := b.SetRange(&importDecl.BaseParserRuleContext)
	defer recoverRange()
	var namel, pathl []string

	for _, i := range importDecl.AllImportSpec() {
		names, path := b.buildImportSpec(i.(*gol.ImportSpecContext))
		for _, name := range names {
			namel = append(namel, name)
			pathl = append(pathl, path)
		}
	}
	return namel, pathl
}

func (b *astbuilder) buildImportSpec(importSpec *gol.ImportSpecContext) ([]string, string) {
	recoverRange := b.SetRange(&importSpec.BaseParserRuleContext)
	defer recoverRange()
	var name []string
	var path string

	if p := importSpec.ImportPath(); p != nil {
		path = b.buildImportPath(p.(*gol.ImportPathContext))
		namel := strings.Split(path, "/")
		name = []string{namel[len(namel)-1]}
		// Go import path 最后段可能包含 '-'，而代码里通常使用包名（如 jwt-go -> jwt）。
		// 对未显式别名的导入，优先使用 '-' 前第一段作为默认引用名。
		if declared := sourcePackageName(b.importLibrary(path)); declared != "" {
			name[0] = declared
		} else if strings.Contains(name[0], "-") {
			parts := strings.Split(name[0], "-")
			if len(parts) > 0 && parts[0] != "" {
				name = append(name, parts[0])
			}
		}
	}

	if id := importSpec.IDENTIFIER(); id != nil {
		name = []string{id.GetText()}
	}
	if dot := importSpec.DOT(); dot != nil {
		name = []string{"."}
	}
	return name, path
}

func (b *astbuilder) buildImportPath(importPath *gol.ImportPathContext) string {
	recoverRange := b.SetRange(&importPath.BaseParserRuleContext)
	defer recoverRange()

	if s := importPath.String_(); s != nil {
		name, err := strconv.Unquote(s.GetText())
		if err == nil {
			return name
		}
	}

	return ""
}

// goExportedName reports whether name is visible to another package.
// Go exports an identifier exactly when its first character is an uppercase
// letter (Unicode category Lu); blank identifiers are never exported.
func goExportedName(name string) bool {
	if name == "" || name == "_" {
		return false
	}
	return unicode.IsUpper([]rune(name)[0])
}

func (b *astbuilder) handleImportPackage() {
	// Import materialization creates instructions and registers deferred
	// bindings. Keep that order independent of Go map iteration.
	aliases := make([]string, 0, len(b.importMap))
	for id := range b.importMap {
		aliases = append(aliases, id)
	}
	slices.Sort(aliases)
	for _, id := range aliases {
		info := b.importMap[id]
		ex := ssa.NewExternLib(id, b.FunctionBuilder, nil)
		ex.LibraryName = info.Name
		ex.SetExtern(true)

		// 手动设置range
		ex.SetRange(b.GetRangeByToken(info.Pos))

		// The dependency's export set is not known until every file in it has
		// finished its prehandler. Materializing members here would read a
		// partial, order-dependent snapshot. The namespace is bound once, after
		// all declarations are discovered, by the deferred binding task.

		ex.SetType(HandleFullTypeNames(ex.GetType(), []string{info.Path}))
		b.AssignVariable(b.CreateVariable(id, info.Pos), ex)

		b.registerGoImportBinding(id, info.Name)
	}
}

// registerGoImportBinding binds an imported namespace to the complete export
// set of its dependency. It runs in the binding phase, after every package's
// declarations have been discovered and before any body is built, so the set
// no longer depends on which file the parser happened to finish first.
func (b *astbuilder) registerGoImportBinding(alias, libName string) {
	prog := b.GetProgram()
	if prog == nil {
		return
	}
	app := prog.GetApplication()
	if app == nil {
		app = prog
	}
	importer := prog
	extern := b.PeekValue(alias)
	if utils.IsNil(extern) {
		return
	}
	capturedAlias := alias
	capturedLib := libName
	prog.RegisterDeferredBuild(ssa.DeferredBuildKindBinding, "go-export-bind:"+importer.Name+":"+alias, func() {
		lib, _ := app.GetLibrary(capturedLib)
		if lib == nil {
			return
		}
		namespace := extern
		if current, ok := importer.ReadImportValue(capturedAlias); ok && !utils.IsNil(current) {
			namespace = current
		}
		b.BindImportMembers(namespace, lib, goExportedName)
	})
}

func (b *astbuilder) buildDeclaration(decl *gol.DeclarationContext, isglobal bool) {
	recoverRange := b.SetRange(&decl.BaseParserRuleContext)
	defer recoverRange()

	if constDecl := decl.ConstDecl(); constDecl != nil {
		b.buildConstDecl(constDecl.(*gol.ConstDeclContext), isglobal)
	}
	if varDecl := decl.VarDecl(); varDecl != nil {
		b.buildVarDecl(varDecl.(*gol.VarDeclContext), isglobal)
	}
	if typeDecl := decl.TypeDecl(); typeDecl != nil {
		b.buildTypeDecl(typeDecl.(*gol.TypeDeclContext))
	}
}

func (b *astbuilder) buildConstDecl(constDecl *gol.ConstDeclContext, global bool) {
	recoverRange := b.SetRange(&constDecl.BaseParserRuleContext)
	defer recoverRange()
	// The ordinal counts every ConstSpec, including blank identifiers and
	// specs that do not refer to iota. An omitted expression list repeats
	// the syntax of the previous list with the new ordinal.
	previous := b.specialValues[goIotaName]
	defer func() { b.specialValues[goIotaName] = previous }()
	var expressions gol.IExpressionListContext
	for ordinal, item := range constDecl.AllConstSpec() {
		if list := item.ExpressionList(); list != nil {
			expressions = list
		}
		b.specialValues[goIotaName] = ordinal
		b.buildConstSpec(item.(*gol.ConstSpecContext), expressions, global)
	}
}

func (b *astbuilder) buildConstSpec(spec *gol.ConstSpecContext, expressions gol.IExpressionListContext, global bool) {
	defer b.SetRange(spec)()
	names := spec.IdentifierList().AllIdentifier()
	if expressions == nil {
		if len(names) != 0 {
			b.NewError(ssa.Error, TAG, MissInitExpr(gol.IdentifierName(names[0])))
		}
		return
	}
	// A local constant's scope begins at the end of its specification.
	var values []ssa.Value
	for _, expr := range expressions.AllExpression() {
		value, _ := b.buildExpression(expr.(*gol.ExpressionContext), false)
		values = append(values, value)
	}
	if len(names) != len(values) {
		b.NewError(ssa.Error, TAG, MultipleAssignFailed(len(names), len(values)))
		return
	}
	for i, id := range names {
		name := gol.IdentifierName(id)
		if name == "_" || utils.IsNil(values[i]) {
			continue
		}
		variable := b.CreateLocalVariable(name)
		b.AddToCmap(name)
		b.AssignVariable(variable, values[i])
		if global {
			prog := b.GetProgram()
			if scope := prog.GlobalVariablesBlueprint; scope != nil {
				scope.RegisterConstMember(name, values[i], false)
			}
			if goExportedName(name) {
				prog.SetExportValue(name, values[i])
			}
		}
	}
}

func (b *astbuilder) buildVarDecl(varDecl *gol.VarDeclContext, isglobal bool) {
	recoverRange := b.SetRange(&varDecl.BaseParserRuleContext)
	defer recoverRange()
	for _, v := range varDecl.AllVarSpec() {
		b.buildVarSpec(v.(*gol.VarSpecContext), isglobal)
	}
}

func (b *astbuilder) buildVarSpec(varSpec *gol.VarSpecContext, isglobal bool) {
	recoverRange := b.SetRange(&varSpec.BaseParserRuleContext)
	defer recoverRange()

	var ssaTyp ssa.Type

	if typ := varSpec.Type_(); typ != nil {
		ssaTyp = b.buildType(typ.(*gol.Type_Context))
	}

	leftList := varSpec.IdentifierList().(*gol.IdentifierListContext).AllIdentifier()
	hasAssign := varSpec.ASSIGN() != nil

	checkCannotAssign := func(id string) {
		if b.GetFromCmap(id) {
			b.NewError(ssa.Warn, TAG, CannotAssign())
		}
	}

	if isglobal {
		// Global vars are registered via blueprint; local SSA assignment is not emitted here.
		store := b.StoreFunctionBuilder()
		registerDefault := func(id string) {
			if id == "_" {
				return
			}
			checkCannotAssign(id)
			b.AddGlobalVariable(id, func() ssa.Value {
				switchHandler := b.SwitchFunctionBuilder(store)
				defer switchHandler()
				return b.GetDefaultValue(ssaTyp)
			})
		}
		// A package initializer runs once, even if some or all of its
		// results are discarded. Publish each non-blank slot only after
		// evaluating the entire right-hand expression.
		registerExpr := func(names []string, expr *gol.ExpressionContext) {
			for _, name := range names {
				if name != "_" {
					checkCannotAssign(name)
				}
			}
			capturedExpr := ssa.DetachAST(expr)
			scope := b.GetProgram().GlobalVariablesBlueprint
			scope.AddLazyBuilder(func() {
				defer b.SwitchFunctionBuilder(store)()
				rhs, _ := b.buildExpression(capturedExpr, false)
				b.assignGoValues(len(names), []ssa.Value{rhs}, func(i int, v ssa.Value) {
					if names[i] != "_" && !utils.IsNil(v) {
						scope.RegisterStaticMember(names[i], v, false)
					}
				})
			})
		}
		if !hasAssign {
			for _, ident := range leftList {
				recoverRange := b.SetRange(&ident.(*gol.IdentifierContext).BaseParserRuleContext)
				registerDefault(gol.IdentifierName(ident))
				recoverRange()
			}
			return
		}

		rightList := varSpec.ExpressionList().(*gol.ExpressionListContext).AllExpression()
		if len(rightList) == 1 && len(leftList) > 1 {
			names := make([]string, len(leftList))
			for i, id := range leftList {
				names[i] = gol.IdentifierName(id)
			}
			registerExpr(names, rightList[0].(*gol.ExpressionContext))
			return
		}
		for i, r := range rightList {
			if i >= len(leftList) {
				break
			}
			registerExpr([]string{gol.IdentifierName(leftList[i])}, r.(*gol.ExpressionContext))
		}
		if len(leftList) > len(rightList) {
			for i := len(rightList); i < len(leftList); i++ {
				registerDefault(gol.IdentifierName(leftList[i]))
			}
		}
		if len(leftList) != len(rightList) {
			b.NewError(ssa.Error, TAG, MultipleAssignFailed(len(leftList), len(rightList)))
		}
		return
	}

	// Local var: create variables and assign default/expression values.
	var leftvl []*ssa.Variable
	if !hasAssign {
		for _, ident := range leftList {
			recoverRange := b.SetRange(&ident.(*gol.IdentifierContext).BaseParserRuleContext)
			id := gol.IdentifierName(ident)
			if id == "_" {
				recoverRange()
				continue
			}
			checkCannotAssign(id)

			leftv := b.CreateLocalVariable(id)
			b.markDeclared(id)
			b.AssignVariable(leftv, b.GetDefaultValue(ssaTyp))
			leftvl = append(leftvl, leftv)
			recoverRange()
		}
		return
	}

	rightList := varSpec.ExpressionList().(*gol.ExpressionListContext).AllExpression()
	leftNames := make([]string, len(leftList))
	for i, ident := range leftList {
		leftNames[i] = gol.IdentifierName(ident)
		checkCannotAssign(leftNames[i])
	}
	rightvl := b.assignmentValuesForCount(len(leftNames), func(i int) bool {
		return i < len(leftNames) && leftNames[i] == "_"
	}, rightList, false)
	for _, id := range leftNames {
		leftv := b.CreateLocalVariable(id)
		b.markDeclared(id)
		leftvl = append(leftvl, leftv)
	}
	b.AssignList(leftvl, rightvl)
}

func (b *astbuilder) AssignList(leftVariables []*ssa.Variable, rightVariables []ssa.Value) {
	b.assignGoValues(len(leftVariables), rightVariables, func(i int, v ssa.Value) {
		// The blank identifier consumes its position but has no storage.
		slot := leftVariables[i]
		if slot != nil && slot.GetName() != "_" {
			b.AssignVariable(slot, v)
		}
	})
}

// Package initializers and local declarations use the same tuple order.
func (b *astbuilder) assignGoValues(count int, values []ssa.Value, store func(int, ssa.Value)) {
	if count == len(values) {
		for i, v := range values {
			store(i, v)
		}
		return
	}
	if len(values) != 1 {
		b.NewError(ssa.Error, TAG, MultipleAssignFailed(count, len(values)))
		return
	}
	value := values[0]
	if r, ok := ssa.ToUnOp(value); ok && r.Op == ssa.OpChan && count == 2 {
		if elemTyp, closed := b.closedReceives[r.GetId()]; closed {
			store(0, b.GetDefaultValue(elemTyp))
			store(1, b.EmitConstInst(false))
			return
		}
		store(0, value)
		if r.Message > 0 {
			store(1, b.EmitConstInst(true))
		} else {
			status := b.EmitUndefined(b.nextGoStableName("receive_ok"))
			status.SetType(ssa.CreateBooleanType())
			store(1, status)
		}
		return
	}
	if c, ok := ssa.ToCall(value); ok {
		c.SetName(b.nextGoStableName("call_unpack"))
		c.Unpack = true
		length := 1
		if typ, ok := ssa.ToObjectType(c.GetType()); ok && typ.GetTypeKind() == ssa.TupleTypeKind {
			length = typ.Len
		}
		if length != count && c.GetType().GetTypeKind() != ssa.AnyTypeKind {
			if c.IsDropError {
				c.NewError(ssa.Error, TAG, ssa.CallAssignmentMismatchDropError(count, c.GetType().String()))
			} else {
				b.NewError(ssa.Error, TAG, ssa.CallAssignmentMismatch(count, c.GetType().String()))
			}
		}
		for i := 0; i < count; i++ {
			store(i, b.ReadMemberCallValue(c, b.EmitConstInstPlaceholder(i)))
		}
		return
	}
	// Do NOT silently broadcast a single non-tuple value to multiple LHS slots.
	b.NewError(ssa.Error, TAG, MultipleAssignFailed(count, 1))
	if count > 0 {
		store(0, value)
		for i := 1; i < count; i++ {
			store(i, b.EmitUndefined(b.nextGoStableName("arity_mismatch")))
		}
	}
}

func (b *astbuilder) buildTypeDecl(typeDecl *gol.TypeDeclContext) {
	recoverRange := b.SetRange(&typeDecl.BaseParserRuleContext)
	defer recoverRange()

	for _, t := range typeDecl.AllTypeSpec() {
		if ts, ok := t.(*gol.TypeSpecContext); ok {
			b.buildTypeSpec(ts)
		}
	}
}

func (b *astbuilder) buildTypeSpec(ts *gol.TypeSpecContext) {
	recoverRange := b.SetRange(&ts.BaseParserRuleContext)
	defer recoverRange()

	if alias := ts.AliasDecl(); alias != nil {
		b.buildAliasDecl(alias.(*gol.AliasDeclContext))
	}
	if typ := ts.TypeDef(); typ != nil {
		b.buildTypeDef(typ.(*gol.TypeDefContext))
	}
}

func (b *astbuilder) buildAliasDecl(alias *gol.AliasDeclContext) {
	recoverRange := b.SetRange(&alias.BaseParserRuleContext)
	defer recoverRange()

	if param := alias.TypeParameters(); param != nil {
		tpHandler := b.buildTypeParameters(param.(*gol.TypeParametersContext))
		defer tpHandler()
	}

	name := alias.IDENTIFIER().GetText()
	if alias.Type_() == nil {
		return
	}
	ssatyp := b.buildType(alias.Type_().(*gol.Type_Context))
	if ssatyp != nil && goPointerSyntax(alias.Type_()) {
		ssatyp = goPointerType(ssatyp)
	}

	aliast := ssa.NewAliasType(name, ssatyp.PkgPathString(), ssatyp)
	b.AddAlias(name, aliast)
}

func (b *astbuilder) buildTypeDef(typedef *gol.TypeDefContext) {
	recoverRange := b.SetRange(&typedef.BaseParserRuleContext)
	defer recoverRange()

	if param := typedef.TypeParameters(); param != nil {
		tpHandler := b.buildTypeParameters(param.(*gol.TypeParametersContext))
		defer tpHandler()
	}

	name := typedef.IDENTIFIER().GetText()
	if typedef.Type_() == nil {
		return
	}
	ssatyp := b.buildType(typedef.Type_().(*gol.Type_Context))
	if ssatyp != nil && goPointerSyntax(typedef.Type_()) {
		ssatyp = goPointerType(ssatyp)
	}

	var handleType func(ssa.Type)
	handleType = func(ssatyp ssa.Type) {
		switch ssatyp.GetTypeKind() {
		case ssa.StructTypeKind:
			ssatyp.(*ssa.ObjectType).VerboseName = name
			b.AddStruct(name, ssatyp)
			bp := b.CreateBlueprintAndSetConstruct(name)
			_ = bp
		case ssa.InterfaceTypeKind:
			b.AddStruct(name, ssatyp)
			bp := b.CreateBlueprintAndSetConstruct(name)
			_ = bp
		case ssa.AliasTypeKind:
			aliast := ssatyp.(*ssa.AliasType)
			handleType(aliast.GetType())
		default:
			aliast := ssa.NewAliasType(name, ssatyp.PkgPathString(), ssatyp)
			b.AddAlias(name, aliast)
		}
	}
	handleType(ssatyp)
}

func (b *astbuilder) buildTypeParameters(typ *gol.TypeParametersContext) func() {
	recoverRange := b.SetRange(&typ.BaseParserRuleContext)
	defer recoverRange()
	var alias []*ssa.AliasType

	for _, t := range typ.AllTypeParameterDecl() {
		aliast := b.buildTypeParameterDecl(t.(*gol.TypeParameterDeclContext))
		alias = append(alias, aliast...)
	}
	for _, a := range alias {
		b.AddAlias(a.Name, a)
	}

	return func() {
		for _, a := range alias {
			b.DelAliasByStr(a.Name)
		}
	}
}

func (b *astbuilder) buildTypeParameterDecl(typ *gol.TypeParameterDeclContext) []*ssa.AliasType {
	recoverRange := b.SetRange(&typ.BaseParserRuleContext)
	defer recoverRange()

	var ssatyp ssa.Type
	var alias []*ssa.AliasType

	if te, ok := typ.TypeElement().(*gol.TypeElementContext); ok {
		ssatyp = b.buildTypeElement(te)
	}

	if idl, ok := typ.IdentifierList().(*gol.IdentifierListContext); ok {
		for _, id := range idl.AllIdentifier() {
			name := gol.IdentifierName(id)
			aliast := ssa.NewAliasType(name, ssatyp.PkgPathString(), ssatyp)
			alias = append(alias, aliast)
		}
	}
	return alias
}

func functionDeclName(fun *gol.FunctionDeclContext) string {
	if fun == nil {
		return ""
	}
	if id := fun.IDENTIFIER(); id != nil {
		return id.GetText()
	}
	return ""
}

func (b *astbuilder) buildFunctionDeclFront(fun *gol.FunctionDeclContext) {
	recoverRange := b.SetRange(&fun.BaseParserRuleContext)
	defer recoverRange()

	var params []ssa.Type
	var result ssa.Type

	funcName := ""
	if Name := fun.IDENTIFIER(); Name != nil {
		funcName = Name.GetText()
	}

	newFunc := b.NewFunc(funcName)
	newFunc.Initializer = funcName == goInitFunctionName

	hitDefinedFunction := false
	MarkedFunctionType := b.GetMarkedFunction()
	handleFunctionType := func(fun *ssa.Function) {
		fun.ParamLength = len(fun.Params)
		fun.SetType(ssa.NewFunctionType("", params, result, false))
		fun.Type.SetIsMethod(false, nil)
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
	ssa.DetachAST(fun)
	sig := fun.Signature()
	body := b.captureBody(fun.Block())
	typeParams := fun.TypeParameters()
	prepareSignature := b.registerGoDeclarationSignature(newFunc, func() {
		restore := b.SwitchFunctionBuilder(store)
		defer restore()
		b.FunctionBuilder = b.PushFunction(newFunc)
		b.SupportClosure = false
		defer func() { b.FunctionBuilder = b.PopFunction() }()
		if para, ok := sig.(*gol.SignatureContext); ok {
			params, result = b.buildSignature(para)
		}
		handleFunctionType(newFunc)
		newFunc.Type.This = newFunc
	})
	log.Debugf("add function funcName = %s", funcName)
	entryPackage := b.pkgNameCurrent == "main"
	newFunc.AddLazyBuilder(func() {
		prepareSignature()
		log.Debugf("build function funcName = %s", funcName)
		switchHandler := b.SwitchFunctionBuilder(store)
		defer func() {
			switchHandler()
			if tph := b.tpHandler[newFunc.GetName()]; tph != nil {
				tph()
				delete(b.tpHandler, newFunc.GetName())
			}
		}()
		b.FunctionBuilder = b.PushFunction(newFunc)
		b.SupportClosure = false
		if newFunc.Initializer || entryPackage && funcName == "main" {
			b.SetPackageEntry()
		}

		if typeps := typeParams; typeps != nil {
			b.tpHandler[funcName] = b.buildTypeParameters(typeps.(*gol.TypeParametersContext))
		}

		if hitDefinedFunction {
			b.MarkedFunctions = append(b.MarkedFunctions, newFunc)
		}

		b.SetGlobal = false
		if block := body.load(); block != nil {
			b.buildBlock(block, true)
		}
		if funcName == goInitFunctionName {
			// init() assigns package globals; publish those values into the
			// shared blueprint after the body is built, while the function
			// scope is still active.  Doing this once here replaces the old
			// synchronous init build in the pre-handler.
			if prog := b.GetProgram(); prog != nil && prog.GlobalVariablesBlueprint != nil {
				for _, name := range prog.GlobalVariablesBlueprint.StaticMember.Keys() {
					if name == "" || ssa.GetFristLocalVariableFromScopeAndParent(b.CurrentBlock.ScopeTable, name) != nil {
						continue
					}
					if v := b.PeekValue(name); v != nil {
						_ = b.TryUpdateGlobalVariableByName(name, v)
					}
				}
			}
		}
		b.Finish()
		b.FunctionBuilder = b.PopFunction()

	}, false)

}

func (b *astbuilder) getReceiver(stmt *gol.ReceiverContext) []string {
	if parameters := stmt.Parameters(); parameters != nil {
		return b.getReceiverParameter(parameters.(*gol.ParametersContext))
	}
	return []string{}
}

func (b *astbuilder) getReceiverParameter(parms *gol.ParametersContext) []string {
	var types []string

	if f := parms.AllParameterDecl(); f != nil {
		for _, i := range f {
			types = append(types, b.getReceiverDecl(i.(*gol.ParameterDeclContext)))
		}
	}

	return types
}

func (b *astbuilder) getReceiverDecl(para *gol.ParameterDeclContext) string {
	if typ := para.Type_(); typ != nil {
		if lit := typ.(*gol.Type_Context).TypeLit(); lit != nil {
		}
		if typ.GetText()[0] == '*' {
			return typ.GetText()[1:]
		}
		return typ.GetText()
	}
	return ""
}

// receiverIsPointer reports whether a method is declared with a pointer
// receiver. A pointer-receiver method belongs only to the pointer type's
// method set; a value-receiver method belongs to both.
func receiverIsPointer(fun *gol.MethodDeclContext) bool {
	if fun == nil || fun.Receiver() == nil {
		return false
	}
	parameters := fun.Receiver().(*gol.ReceiverContext).Parameters()
	if parameters == nil {
		return false
	}
	for _, decl := range parameters.(*gol.ParametersContext).AllParameterDecl() {
		if typ := decl.(*gol.ParameterDeclContext).Type_(); typ != nil && len(typ.GetText()) > 0 && typ.GetText()[0] == '*' {
			return true
		}
	}
	return false
}

// bindGoMethod attaches a declared method to its receiver type. The type may
// not exist yet when the method's file is prehandled first, so the binding is
// retried in the binding phase, which runs after every declaration is known.
// The method function created here is the one identity callers resolve to.
func (b *astbuilder) bindGoMethod(typeName, methodName string, fun *ssa.Function, pointerReceiver bool) {
	// Capture the declaring library now. The binding phase runs after the
	// builder has moved on to other files, so looking the type up through the
	// builder then would search the wrong program and silently drop the method.
	lib := b.GetProgram()
	if lib == nil {
		return
	}
	apply := func() bool {
		typ, ok := lib.GetExportType(typeName)
		if !ok || typ == nil {
			return false
		}
		// Both receiver kinds are recorded on the named type every use of the
		// name resolves to. A struct gets the pointer-receiver marker; a defined
		// non-struct type (named string, slice, and so on) still owns a method
		// set, so the method is attached there too instead of being dropped.
		if pointerReceiver {
			if _, ok := typ.(*ssa.ObjectType); ok {
				fun.SetVerboseName("*" + typeName + "." + methodName)
			}
		}
		if adder, ok := typ.(interface{ AddMethod(string, *ssa.Function) }); ok {
			adder.AddMethod(methodName, fun)
		}
		if lib.Blueprint != nil {
			if bp, ok := lib.Blueprint.Get(typeName); ok && bp != nil {
				bp.AddMethod(methodName, fun)
			}
		}
		fun.SetMethod(true, typ)
		return true
	}
	if apply() {
		return
	}
	lib.RegisterDeferredBuild(ssa.DeferredBuildKindBinding, "go-method-bind:"+typeName+"$"+methodName, func() {
		apply()
	})
}

func (b *astbuilder) buildMethodDeclFront(fun *gol.MethodDeclContext) {
	recoverRange := b.SetRange(&fun.BaseParserRuleContext)
	defer recoverRange()

	var params []ssa.Type
	var result ssa.Type
	var ssatypName []string

	funcName := ""
	methodName := ""
	if Name := fun.IDENTIFIER(); Name != nil {
		methodName = Name.GetText()
		if recove := fun.Receiver(); recove != nil {
			ssatypName = b.getReceiver(recove.(*gol.ReceiverContext))
		}
	}
	if len(ssatypName) > 0 && ssatypName[0] != "" {
		funcName = fmt.Sprintf("%s$%s", ssatypName[0], methodName)
	} else {
		funcName = methodName
	}

	newFunc := b.NewFunc(funcName)
	newFunc.SetMethodName(methodName)

	// A method is a method from the moment it is declared, not from the moment
	// its body happens to be built. Classifying it here keeps the export pass
	// from publishing a receiver method as an ordinary package-level function,
	// and gives the method a stable identity before any caller is compiled.
	newFunc.SetMethod(true, nil)

	// The receiver type may be declared in another file that has not been
	// prehandled yet. Record the binding so it can be applied once that type
	// exists, instead of dropping the method when the blueprint is missing.
	for _, n := range ssatypName {
		b.bindGoMethod(n, methodName, newFunc, receiverIsPointer(fun))
	}

	hitDefinedFunction := false
	MarkedFunctionType := b.GetMarkedFunction()
	handleFunctionType := func(fun *ssa.Function) {
		fun.ParamLength = len(fun.Params)
		fun.SetType(ssa.NewFunctionType("", params, result, false))
		fun.Type.SetIsMethod(true, nil)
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

	// A receiver method is indexed for queries, but does not declare
	// an unqualified variable in the package block.
	if methodName != "" {
		b.GetProgram().SetInstructionWithName(methodName, newFunc)
	}

	store := b.StoreFunctionBuilder()
	ssa.DetachAST(fun)
	sig := fun.Signature()
	body := b.captureBody(fun.Block())
	recv, ptr := fun.Receiver(), receiverIsPointer(fun)
	prepareSignature := b.registerGoDeclarationSignature(newFunc, func() {
		restore := b.SwitchFunctionBuilder(store)
		defer restore()
		b.FunctionBuilder = b.PushFunction(newFunc)
		b.SupportClosure = false
		defer func() { b.FunctionBuilder = b.PopFunction() }()
		var receiverType ssa.Type
		if receiver := recv; receiver != nil {
			for _, typ := range b.buildReceiver(receiver.(*gol.ReceiverContext)) {
				receiverType = typ
				if object, ok := ssa.ToObjectType(typ); ok {
					object.AddMethod(methodName, newFunc)
				}
			}
		}
		if para, ok := sig.(*gol.SignatureContext); ok {
			params, result = b.buildSignature(para)
		}
		handleFunctionType(newFunc)
		newFunc.Type.This = newFunc
		newFunc.SetMethod(true, receiverType)
		if ptr && len(newFunc.Params) > 0 {
			if arg, ok := newFunc.GetValueById(newFunc.Params[0]); ok {
				ssa.MarkPointerLike(arg)
			}
		}
	})
	log.Debugf("add method funcName = %s", funcName)
	newFunc.AddLazyBuilder(func() {
		prepareSignature()
		log.Debugf("build method funcName = %s", funcName)
		switchHandler := b.SwitchFunctionBuilder(store)
		defer func() {
			switchHandler()
			if tph := b.tpHandler[newFunc.GetName()]; tph != nil {
				tph()
				delete(b.tpHandler, newFunc.GetName())
			}
		}()
		b.FunctionBuilder = b.PushFunction(newFunc)
		b.SupportClosure = false

		if hitDefinedFunction {
			b.MarkedFunctions = append(b.MarkedFunctions, newFunc)
		}

		b.SetGlobal = false
		if block := body.load(); block != nil {
			b.buildBlock(block, true)
		}
		b.Finish()
		b.FunctionBuilder = b.PopFunction()

	}, false)
}

func (b *astbuilder) buildReceiver(stmt *gol.ReceiverContext) []ssa.Type {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()
	var ssatyp []ssa.Type

	if parameters := stmt.Parameters(); parameters != nil {
		ssatyp = b.buildReceiverParameter(parameters.(*gol.ParametersContext))
	}
	return ssatyp
}

func (b *astbuilder) buildReceiverParameter(parms *gol.ParametersContext) []ssa.Type {
	recoverRange := b.SetRange(&parms.BaseParserRuleContext)
	defer recoverRange()
	var types []ssa.Type

	if f := parms.AllParameterDecl(); f != nil {
		for _, i := range f {
			types = append(types, b.buildReceiverDecl(i.(*gol.ParameterDeclContext)))
		}
	}

	return types
}

func (b *astbuilder) buildReceiverDecl(para *gol.ParameterDeclContext) ssa.Type {
	recoverRange := b.SetRange(&para.BaseParserRuleContext)
	defer recoverRange()

	var typeType ssa.Type
	if typ := para.Type_(); typ != nil {
		typeType = b.buildType(typ.(*gol.Type_Context))
	}

	if idlist := para.IdentifierList(); idlist != nil {
		pList := b.buildParamList(idlist.(*gol.IdentifierListContext))
		if typeType != nil {
			for _, p := range pList {
				p.SetType(typeType)
			}
		}
	} else if typeType != nil {
		// An omitted receiver name still consumes the first argument slot.
		b.NewParam("_").SetType(typeType)

	}

	return typeType
}

// functionTypeSignature collects the types of a function type literal
// without emitting Parameter instructions into the enclosing function.
func (b *astbuilder) functionTypeSignature(stmt *gol.SignatureContext) ([]ssa.Type, ssa.Type) {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()
	var paramt []ssa.Type
	var rett ssa.Type
	if paras := stmt.Parameters(); paras != nil {
		paramt = b.functionTypeParameters(paras.(*gol.ParametersContext))
	}
	if rety := stmt.Result(); rety != nil {
		rett = b.buildResult(rety.(*gol.ResultContext))
	}
	return paramt, rett
}

func (b *astbuilder) functionTypeParameters(parms *gol.ParametersContext) []ssa.Type {
	recoverRange := b.SetRange(&parms.BaseParserRuleContext)
	defer recoverRange()
	var paramt []ssa.Type
	for _, decl := range parms.AllParameterDecl() {
		a, ok := decl.(*gol.ParameterDeclContext)
		if !ok {
			continue
		}
		typ := ssa.CreateAnyType()
		if raw := a.Type_(); raw != nil {
			typ = b.buildType(raw.(*gol.Type_Context))
		}
		n := 1
		if ids := a.IdentifierList(); ids != nil {
			if list := ids.(*gol.IdentifierListContext).AllIdentifier(); len(list) > 0 {
				n = len(list)
			}
		}
		for i := 0; i < n; i++ {
			paramt = append(paramt, typ)
		}
	}
	if len(paramt) == 0 {
		paramt = append(paramt, ssa.CreateAnyType())
	}
	return paramt
}

func (b *astbuilder) buildSignature(stmt *gol.SignatureContext) ([]ssa.Type, ssa.Type) {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	var paramt []ssa.Type
	var rett ssa.Type

	if paras := stmt.Parameters(); paras != nil {
		paramt = b.buildParameters(paras.(*gol.ParametersContext))
	}

	if rety := stmt.Result(); rety != nil {
		rett = b.buildResult(rety.(*gol.ResultContext))
		if shape := goSingleStructResult(rety, rett); shape != nil {
			b.Function.SetCurrentReturnType(shape)
		}
	}

	return paramt, rett
}

func (b *astbuilder) buildParameters(parms *gol.ParametersContext) []ssa.Type {
	recoverRange := b.SetRange(&parms.BaseParserRuleContext)
	defer recoverRange()

	var paramt []ssa.Type

	if f := parms.AllParameterDecl(); f != nil {
		for _, i := range f {
			if a, ok := i.(*gol.ParameterDeclContext); ok {
				paramt = append(paramt, b.buildParameterDecl(a)...)
			}
		}
	} else {
		b.NewError(ssa.Error, TAG, ArrowFunctionNeedExpressionOrBlock())
		paramt = append(paramt, ssa.CreateAnyType())
	}

	return paramt
}

func (b *astbuilder) buildParameterDecl(para *gol.ParameterDeclContext) []ssa.Type {
	recoverRange := b.SetRange(&para.BaseParserRuleContext)
	defer recoverRange()

	var typeType ssa.Type
	var typeTypes []ssa.Type
	if typ := para.Type_(); typ != nil {
		typeType = b.buildType(typ.(*gol.Type_Context))
	}

	if idlist := para.IdentifierList(); idlist != nil {
		pList := b.buildParamList(idlist.(*gol.IdentifierListContext))
		if typeType == nil {
			return []ssa.Type{}
		}
		for _, p := range pList {
			typeTypes = append(typeTypes, typeType)
			parameterType := typeType
			if obj := ssa.UnderlyingObjectType(typeType); obj != nil {
				// Named pointers have exactly the same input representation as *T.
				if obj.Kind == ssa.PointerKind && obj.FieldType != nil {
					parameterType = obj.FieldType
					ssa.MarkPointerLike(p)
				} else if obj.Kind == ssa.StructTypeKind {
					parameterType = obj
				}
			}
			if goPointerSyntax(para.Type_()) {
				ssa.MarkPointerLike(p)
			}
			p.SetType(parameterType)
			if bp, ok := ssa.ToBluePrintType(typeType); ok {
				if len(bp.ParentBlueprints) == 0 {
					continue
				}
				if exlib := b.PeekExternInRoot(bp.ParentBlueprints[0].Name); exlib != nil {
					method := bp.GetMagicMethod(ssa.Constructor, b.FunctionBuilder)
					lv := b.CreateMemberCallVariable(exlib, method)
					b.AssignVariable(lv, p)
				}
			}
		}
		return typeTypes
	}
	return []ssa.Type{typeType}
}

func (b *astbuilder) buildParamList(idList *gol.IdentifierListContext) []*ssa.Parameter {
	recoverRange := b.SetRange(&idList.BaseParserRuleContext)
	defer recoverRange()

	var pList []*ssa.Parameter

	for _, id := range idList.AllIdentifier() {
		p := b.NewParam(gol.IdentifierName(id))
		pList = append(pList, p)
	}

	return pList
}

func (b *astbuilder) buildStructList(idList *gol.IdentifierListContext) []ssa.Value {
	recoverRange := b.SetRange(&idList.BaseParserRuleContext)
	defer recoverRange()

	var pList []ssa.Value

	for _, id := range idList.AllIdentifier() {
		p := b.EmitConstInst(gol.IdentifierName(id))
		pList = append(pList, p)
	}

	return pList
}

func (b *astbuilder) buildIdentifierList(idList *gol.IdentifierListContext, isLocal bool) []*ssa.Variable {
	recoverRange := b.SetRange(&idList.BaseParserRuleContext)
	defer recoverRange()

	var vList []*ssa.Variable

	for _, id := range idList.AllIdentifier() {
		text := gol.IdentifierName(id)
		if isLocal {
			vList = append(vList, b.CreateLocalVariable(text))
		} else {
			vList = append(vList, b.CreateVariable(text))
		}
	}

	return vList
}

func (b *astbuilder) buildResult(rety *gol.ResultContext) ssa.Type {
	recoverRange := b.SetRange(&rety.BaseParserRuleContext)
	defer recoverRange()
	var typeType ssa.Type
	if typ := rety.Type_(); typ != nil {
		typeType = b.buildType(typ.(*gol.Type_Context))
	}

	if paras := rety.Parameters(); paras != nil {
		_, field := b.buildResultParameters(paras.(*gol.ParametersContext))
		obj := ssa.NewStructType()
		obj.SetTypeKind(ssa.TupleTypeKind)
		for i := range field {
			// Result declarations can each have a zero-valued default, but the
			// tuple slots are positional. Reusing every default as key 0 let a
			// later error result overwrite the factory's receiver result type.
			obj.AddField(b.EmitConstInst(i), field[i])
		}
		return obj
	}

	return typeType
}

func (b *astbuilder) buildResultParameters(parms *gol.ParametersContext) ([]ssa.Value, []ssa.Type) {
	recoverRange := b.SetRange(&parms.BaseParserRuleContext)
	defer recoverRange()

	var key []ssa.Value
	var field []ssa.Type
	if f := parms.AllParameterDecl(); f != nil {
		for _, i := range f {
			if a, ok := i.(*gol.ParameterDeclContext); ok {
				keyt, fieldt := b.buildResultParameterDecl(a)
				key = append(key, keyt...)
				field = append(field, fieldt...)
			}
		}
	} else {
		b.NewError(ssa.Error, TAG, ArrowFunctionNeedExpressionOrBlock())
		key = append(key, b.EmitConstInst(0))
		field = append(field, ssa.CreateAnyType())
	}

	return key, field
}

func (b *astbuilder) buildResultParameterDecl(para *gol.ParameterDeclContext) ([]ssa.Value, []ssa.Type) {
	recoverRange := b.SetRange(&para.BaseParserRuleContext)
	defer recoverRange()

	var key []ssa.Value
	var field []ssa.Type
	var ssatyp ssa.Type

	zero := b.EmitConstInst(0)
	if typ := para.Type_(); typ != nil {
		ssatyp = b.buildType(typ.(*gol.Type_Context))
	}

	if idlist := para.IdentifierList(); idlist != nil {
		iList := b.buildIdentifierList(idlist.(*gol.IdentifierListContext), true)
		if ssatyp != nil {
			for _, i := range iList {
				b.AssignVariable(i, zero)
				key = append(key, zero)
				field = append(field, ssatyp)
				b.result[b.Function] = append(b.result[b.Function], i)
			}
		}
		return key, field
	}

	return []ssa.Value{zero}, []ssa.Type{ssatyp}
}

func (b *astbuilder) buildBlock(block *gol.BlockContext, buildGlobal bool, syntaxBlocks ...bool) {
	defer b.TrackLabelBody(block)()
	syntaxBlock := false
	if len(syntaxBlocks) > 0 {
		syntaxBlock = syntaxBlocks[0]
	}

	recoverRange := b.SetRange(&block.BaseParserRuleContext)
	defer recoverRange()

	b.InCmapLevel()
	defer b.OutCmapLevel()
	b.pushDeclScope()
	defer b.popDeclScope()
	// At the top-level block of a function body, parameters and named results
	// share the function body's lexical block for `:=` redeclaration checks.
	if !syntaxBlock && b.Function != nil && b.CurrentBlock != nil && b.CurrentBlock.GetId() == b.Function.EnterBlock {
		for _, pid := range b.Function.Params {
			if pv, ok := b.Function.GetValueById(pid); ok && pv != nil {
				b.markDeclared(pv.GetName())
			}
		}
		for _, rv := range b.result[b.Function] {
			if rv != nil {
				b.markDeclared(rv.GetName())
			}
		}
	}

	s, ok := block.StatementList().(*gol.StatementListContext)

	if !ok {
		b.NewError(ssa.Warn, TAG, "empty block")
		return
	}

	if syntaxBlock {
		b.BuildSyntaxBlock(func() {
			b.buildStatementList(s)
		})
	} else {
		if buildGlobal {
			b.LoadGlobalVariable()
		}
		b.buildStatementList(s)
	}
}

func (b *astbuilder) buildStatementList(stmt *gol.StatementListContext) {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()
	allstmt := stmt.AllStatement()
	if len(allstmt) == 0 {
		b.NewError(ssa.Warn, TAG, "empty statement list")
	} else {
		for _, stmt := range allstmt {
			if b.IsStop() {
				return
			}
			if stmt, ok := stmt.(*gol.StatementContext); ok {
				b.buildStatement(stmt)
			}
		}
	}
}

func (b *astbuilder) buildStatement(stmt *gol.StatementContext) {
	if b.IsBlockFinish() && stmt.LabeledStmt() == nil {
		return
	}
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()
	b.AppendBlockRange()

	if s, ok := stmt.Declaration().(*gol.DeclarationContext); ok {
		b.buildDeclaration(s, false)
	}

	if s, ok := stmt.SimpleStmt().(*gol.SimpleStmtContext); ok {
		b.buildSimpleStmt(s)
	}

	if s, ok := stmt.ReturnStmt().(*gol.ReturnStmtContext); ok {
		b.buildReturnStmt(s)
	}

	if s, ok := stmt.IfStmt().(*gol.IfStmtContext); ok {
		b.buildIfStmt(s)
	}

	if s, ok := stmt.ForStmt().(*gol.ForStmtContext); ok {
		b.buildForStmt(s)
	}

	if s, ok := stmt.SwitchStmt().(*gol.SwitchStmtContext); ok {
		b.buildSwitchStmt(s)
	}

	if s, ok := stmt.SelectStmt().(*gol.SelectStmtContext); ok {
		b.buildSelectStmt(s)
	}

	if s, ok := stmt.Block().(*gol.BlockContext); ok {
		b.buildBlock(s, false, true)
	}

	if s, ok := stmt.BreakStmt().(*gol.BreakStmtContext); ok {
		b.buildBreakStmt(s)
	}

	if s, ok := stmt.ContinueStmt().(*gol.ContinueStmtContext); ok {
		b.buildContinueStmt(s)
	}

	if s, ok := stmt.FallthroughStmt().(*gol.FallthroughStmtContext); ok {
		b.buildFallthroughStmt(s)
	}

	if s, ok := stmt.LabeledStmt().(*gol.LabeledStmtContext); ok {
		b.buildLabeledStmt(s)
	}

	if s, ok := stmt.GotoStmt().(*gol.GotoStmtContext); ok {
		b.buildGotoStmt(s)
	}

	if s, ok := stmt.DeferStmt().(*gol.DeferStmtContext); ok {
		b.buildDeferStmt(s)
	}

	if s, ok := stmt.GoStmt().(*gol.GoStmtContext); ok {
		b.buildGoStmt(s)
	}
}

func (b *astbuilder) buildGoStmt(stmt *gol.GoStmtContext) {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	if stmt, ok := stmt.Expression().(*gol.ExpressionContext); ok {
		rightv := b.buildDeferGoExpression(stmt)
		switch t := rightv.(type) {
		case *ssa.Call:
			t.Async = true
			b.projectChannelCall(b.EmitCall(t))
		default:
			b.NewError(ssa.Error, TAG, "go statement error")
		}
	}
}

func (b *astbuilder) buildFallthroughStmt(stmt *gol.FallthroughStmtContext) {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	if !b.Fallthrough() {
		b.NewError(ssa.Error, TAG, UnexpectedFallthroughStmt())
	}
}

func (b *astbuilder) buildDeferStmt(stmt *gol.DeferStmtContext) {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	if stmt, ok := stmt.Expression().(*gol.ExpressionContext); ok {
		rightv := b.buildDeferGoExpression(stmt)
		switch t := rightv.(type) {
		case *ssa.Call:
			b.SetInstructionPosition(t)
			b.EmitDefer(t)
			b.recordResultWrites(t)
		default:
			b.NewError(ssa.Error, TAG, "defer statement error")
		}
	}
}

func (b *astbuilder) buildDeferGoExpression(stmt *gol.ExpressionContext) ssa.Value {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	// The grammar also admits non-call expressions during recovery.
	// The caller diagnoses an invalid go/defer operand.
	expr, _ := stmt.PrimaryExpr().(*gol.PrimaryExprContext)
	if expr == nil {
		return nil
	}
	target, _ := expr.PrimaryExpr().(*gol.PrimaryExprContext)
	args, _ := expr.Arguments().(*gol.ArgumentsContext)
	if target == nil || args == nil {
		return nil
	}
	rv, _ := b.buildPrimaryExpression(target, false)
	if utils.IsNil(rv) {
		return nil
	}
	return b.NewCall(rv, b.buildArgumentsExpression(args))
}

func (b *astbuilder) handlerGoto(labelName string, isBreak ...bool) {
	gotoBuilder := b.BuildGoto(labelName)
	if len(isBreak) > 0 {
		gotoBuilder.SetBreak(isBreak[0])
	}
	if targetBlock := b.GetLabel(labelName); targetBlock != nil {
		// target label exist, just set it
		LabelBuilder := b.GetLabelByName(labelName)
		gotoBuilder.SetLabel(targetBlock)
		f := gotoBuilder.Finish()
		LabelBuilder.SetGotoFinish(f)
	} else {
		// target label not exist, create it
		LabelBuilder := b.GetLabelByName(labelName)
		// use handler function
		LabelBuilder.SetGotoHandler(func(_goto *ssa.BasicBlock) {
			gotoBuilder.SetLabel(_goto)
			f := gotoBuilder.Finish()
			LabelBuilder.SetGotoFinish(f)
		})
	}
}

func (b *astbuilder) buildGotoStmt(stmt *gol.GotoStmtContext) {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()
	if id := stmt.IDENTIFIER(); id != nil {
		b.EmitGoto(id.GetText(), stmt)
	}
}

func (b *astbuilder) buildContinueStmt(stmt *gol.ContinueStmtContext) {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	// if exist label, goto label
	if id := stmt.IDENTIFIER(); id != nil {
		b.handlerGoto(id.GetText())
		return
	}

	if !b.Continue() {
		b.NewError(ssa.Error, TAG, UnexpectedContinueStmt())
	}
}

func (b *astbuilder) buildBreakStmt(stmt *gol.BreakStmtContext) {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	// if exist label, goto label
	if id := stmt.IDENTIFIER(); id != nil {
		b.handlerGoto(id.GetText(), true)
		return
	}

	if !b.Break() {
		b.NewError(ssa.Error, TAG, UnexpectedBreakStmt())
	}
}

func (b *astbuilder) buildLabeledStmt(stmt *gol.LabeledStmtContext) {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	text := ""
	if id := stmt.IDENTIFIER(); id != nil {
		text = id.GetText()
	}

	LabelBuilder := b.EnterLabel(text, stmt, inspectJump)
	if LabelBuilder == nil {
		return
	}
	if s, ok := stmt.Statement().(*gol.StatementContext); ok {
		b.buildStatement(s)
	}

	LabelBuilder.Finish()
}

func (b *astbuilder) buildSelectStmt(stmt *gol.SelectStmtContext) {
	prev := b.inSelect
	defer func() { b.inSelect = prev }()
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	SwitchBuilder := b.BuildSwitch()
	SwitchBuilder.AutoBreak = true

	var values []ssa.Value
	var casepList []*gol.CommClauseContext
	var defaultp *gol.CommClauseContext

	for _, commCase := range stmt.AllCommClause() {
		if commSwitchCase := commCase.(*gol.CommClauseContext).CommCase(); commSwitchCase != nil {
			if commSwitchCase.(*gol.CommCaseContext).DEFAULT() != nil {
				defaultp = commCase.(*gol.CommClauseContext)
			}
			if commSwitchCase.(*gol.CommCaseContext).CASE() != nil {
				casepList = append(casepList, commCase.(*gol.CommClauseContext))
			}
		}
	}

	b.inSelect = prev || len(casepList) > 1
	SwitchBuilder.BuildCaseSize(len(casepList))
	SwitchBuilder.SetCase(func(i int) []ssa.Value {
		if commcList := casepList[i].CommCase(); commcList != nil {
			if sendList := commcList.(*gol.CommCaseContext).SendStmt(); sendList != nil {
				values = b.buildSendStmt(sendList.(*gol.SendStmtContext))
			} else if recvList := commcList.(*gol.CommCaseContext).RecvStmt(); recvList != nil {
				values = b.buildRecvStmt(recvList.(*gol.RecvStmtContext))
			}
		}
		return values
	})

	SwitchBuilder.BuildBody(func(i int) {
		if stmtList := casepList[i].StatementList(); stmtList != nil {
			b.buildStatementList(stmtList.(*gol.StatementListContext))
		}
	})

	// default
	if defaultp != nil {
		SwitchBuilder.BuildDefault(func() {
			if stmtList := defaultp.StatementList(); stmtList != nil {
				b.buildStatementList(stmtList.(*gol.StatementListContext))
			}
		})
	}

	SwitchBuilder.Finish()
}

func (b *astbuilder) buildSendStmt(stmt *gol.SendStmtContext) []ssa.Value {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	var channv ssa.Value
	var datav ssa.Value

	if chann := stmt.GetChannel(); chann != nil {
		channv, _ = b.buildExpression(chann.(*gol.ExpressionContext), false)
	}

	if data := stmt.GetData(); data != nil {
		datav, _ = b.buildExpression(data.(*gol.ExpressionContext), false)
	}

	if channv == nil || datav == nil {
		return nil
	}
	return []ssa.Value{b.sendChannel(channv, datav)}
}

func (b *astbuilder) buildRecvStmt(stmt *gol.RecvStmtContext) []ssa.Value {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	var recvv ssa.Value

	if exp := stmt.GetRecvExpr(); exp != nil {
		recvv, _ = b.buildExpression(exp.(*gol.ExpressionContext), false)
	}

	if expl := stmt.ExpressionList(); expl != nil {
		for _, exp := range expl.(*gol.ExpressionListContext).AllExpression() {
			_, leftv := b.buildExpression(exp.(*gol.ExpressionContext), true)
			b.AssignVariable(leftv, recvv)
		}
	}

	if idl := stmt.IdentifierList(); idl != nil {
		for _, id := range idl.(*gol.IdentifierListContext).AllIdentifier() {
			leftv := b.CreateLocalVariable(gol.IdentifierName(id))
			b.AssignVariable(leftv, recvv)
		}
	}

	return []ssa.Value{recvv}
}

func (b *astbuilder) buildSwitchStmt(stmt *gol.SwitchStmtContext) {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()
	b.pushDeclScope()
	defer b.popDeclScope()

	if s, ok := stmt.ExprSwitchStmt().(*gol.ExprSwitchStmtContext); ok {
		b.buildExprSwitchStmt(s)
	}
	if s, ok := stmt.TypeSwitchStmt().(*gol.TypeSwitchStmtContext); ok {
		b.buildTypeSwitchStmt(s)
	}
}

func (b *astbuilder) buildExprSwitchStmt(stmt *gol.ExprSwitchStmtContext) {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	SwitchBuilder := b.BuildSwitch()
	SwitchBuilder.AutoBreak = true

	//  parse expression
	var cond ssa.Value
	if expr, ok := stmt.Expression().(*gol.ExpressionContext); ok {
		SwitchBuilder.BuildCondition(func() ssa.Value {
			if expr, ok := stmt.SimpleStmt().(*gol.SimpleStmtContext); ok {
				b.buildSimpleStmt(expr)
			}
			cond, _ = b.buildExpression(expr, false)
			return cond
		})
	}

	var casepList []*gol.ExprCaseClauseContext
	var defaultp *gol.ExprCaseClauseContext

	for _, exprCase := range stmt.AllExprCaseClause() {
		if exprSwitchCase := exprCase.(*gol.ExprCaseClauseContext).ExprSwitchCase(); exprSwitchCase != nil {
			if exprSwitchCase.(*gol.ExprSwitchCaseContext).DEFAULT() != nil {
				defaultp = exprCase.(*gol.ExprCaseClauseContext)
			}
			if exprSwitchCase.(*gol.ExprSwitchCaseContext).CASE() != nil {
				casepList = append(casepList, exprCase.(*gol.ExprCaseClauseContext))
			}
		}
	}

	SwitchBuilder.BuildCaseSize(len(casepList))
	SwitchBuilder.SetCase(func(i int) []ssa.Value {
		var values []ssa.Value
		if exprcList := casepList[i].ExprSwitchCase(); exprcList != nil {
			if exprList := exprcList.(*gol.ExprSwitchCaseContext).ExpressionList(); exprList != nil {
				for _, expr := range exprList.(*gol.ExpressionListContext).AllExpression() {
					rightv, _ := b.buildExpression(expr.(*gol.ExpressionContext), false)
					values = append(values, rightv)
				}
			}
		}
		return values
	})

	SwitchBuilder.BuildBody(func(i int) {
		if stmtList := casepList[i].StatementList(); stmtList != nil {
			b.buildStatementList(stmtList.(*gol.StatementListContext))
		}
	})

	// default
	if defaultp != nil {
		SwitchBuilder.BuildDefault(func() {
			if stmtList := defaultp.StatementList(); stmtList != nil {
				b.buildStatementList(stmtList.(*gol.StatementListContext))
			}
		})
	}

	SwitchBuilder.Finish()
}

func (b *astbuilder) buildTypeSwitchStmt(stmt *gol.TypeSwitchStmtContext) {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	SwitchBuilder := b.BuildSwitch()
	SwitchBuilder.AutoBreak = true

	if expr, ok := stmt.SimpleStmt().(*gol.SimpleStmtContext); ok {
		b.buildSimpleStmt(expr)
	}

	//  parse expression
	var cond ssa.Value

	if sg, ok := stmt.TypeSwitchGuard().(*gol.TypeSwitchGuardContext); ok {
		if expr, ok := sg.PrimaryExpr().(*gol.PrimaryExprContext); ok {
			SwitchBuilder.BuildCondition(func() ssa.Value {
				cond, _ = b.buildPrimaryExpression(expr, false)
				return b.EmitTypeValue(cond.GetType())
			})
		}

		var values []ssa.Value
		var casepList []*gol.TypeCaseClauseContext
		var defaultp *gol.TypeCaseClauseContext

		for _, typeCase := range stmt.AllTypeCaseClause() {
			if typeSwitchCase := typeCase.(*gol.TypeCaseClauseContext).TypeSwitchCase(); typeSwitchCase != nil {
				if typeSwitchCase.(*gol.TypeSwitchCaseContext).DEFAULT() != nil {
					defaultp = typeCase.(*gol.TypeCaseClauseContext)
				}
				if typeSwitchCase.(*gol.TypeSwitchCaseContext).CASE() != nil {
					casepList = append(casepList, typeCase.(*gol.TypeCaseClauseContext))
				}
			}
		}

		SwitchBuilder.BuildCaseSize(len(casepList))
		SwitchBuilder.SetCase(func(i int) []ssa.Value {
			if typecList := casepList[i].TypeSwitchCase(); typecList != nil {
				if typeList := typecList.(*gol.TypeSwitchCaseContext).TypeList(); typeList != nil {
					for _, typ := range typeList.(*gol.TypeListContext).AllType_() {
						ssatyp := b.buildType(typ.(*gol.Type_Context))
						values = append(values, b.EmitTypeValue(ssatyp))
					}
				}
			}
			return values
		})

		SwitchBuilder.BuildBody(func(i int) {
			if stmtList := casepList[i].StatementList(); stmtList != nil {
				b.buildStatementList(stmtList.(*gol.StatementListContext))
			}
		})

		// default
		if defaultp != nil {
			SwitchBuilder.BuildDefault(func() {
				if stmtList := defaultp.StatementList(); stmtList != nil {
					b.buildStatementList(stmtList.(*gol.StatementListContext))
				}
			})
		}
	}

	SwitchBuilder.Finish()
}

func (b *astbuilder) buildForStmt(stmt *gol.ForStmtContext) {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()
	loop := b.CreateLoopBuilder()

	var rangeBodyPrefix func()
	if e, ok := stmt.Expression().(*gol.ExpressionContext); ok {
		cond := e
		loop.SetCondition(func() ssa.Value {
			var condition ssa.Value
			if utils.IsNil(cond) {
				condition = b.EmitConstInst(true)
			} else {
				condition, _ = b.buildExpression(cond, false)
			}
			if utils.IsNil(condition) {
				condition = b.EmitConstInst(true)
			}
			return condition
		})
	} else if condition, ok := stmt.ForClause().(*gol.ForClauseContext); ok {
		b.pushDeclScope()
		defer b.popDeclScope()
		if first, ok := condition.GetInitStmt().(*gol.SimpleStmtContext); ok {
			loop.SetFirst(func() []ssa.Value {
				recoverRange := b.SetRange(&first.BaseParserRuleContext)
				defer recoverRange()
				return b.buildSimpleStmt(first)
			})
		}
		if expr, ok := condition.Expression().(*gol.ExpressionContext); ok {
			cond := expr
			loop.SetCondition(func() ssa.Value {
				var condition ssa.Value
				if utils.IsNil(cond) {
					condition = b.EmitConstInst(true)
				} else {
					condition, _ = b.buildExpression(cond, false)
				}
				if utils.IsNil(condition) {
					condition = b.EmitConstInst(true)
				}
				return condition
			})
		} else {
			loop.SetCondition(func() ssa.Value {
				return b.EmitConstInst(true)
			})
		}

		if third, ok := condition.GetPostStmt().(*gol.SimpleStmtContext); ok {
			loop.SetThird(func() []ssa.Value {
				recoverRange := b.SetRange(&third.BaseParserRuleContext)
				defer recoverRange()
				return b.buildSimpleStmt(third)
			})
		}

	} else if rangec, ok := stmt.RangeClause().(*gol.RangeClauseContext); ok {
		b.pushDeclScope()
		defer b.popDeclScope()
		rangeBodyPrefix = b.buildForRangeStmt(rangec, loop)
	} else {
		loop.SetCondition(func() ssa.Value {
			return b.EmitConstInst(true)
		})
	}
	loop.SetBody(func() {
		if rangeBodyPrefix != nil {
			rangeBodyPrefix()
		}
		if block, ok := stmt.Block().(*gol.BlockContext); ok {
			b.buildBlock(block, false)
		}
	})

	loop.Finish()
}

func (b *astbuilder) buildForRangeStmt(stmt *gol.RangeClauseContext, loop *ssa.LoopBuilder) func() {
	var value ssa.Value
	var nextKey, nextField ssa.Value
	var sharedNames []string

	idList, hasIDs := stmt.IdentifierList().(*gol.IdentifierListContext)
	exprList, hasExprs := stmt.ExpressionList().(*gol.ExpressionListContext)
	isDecl := stmt.DECLARE_ASSIGN() != nil
	lhsCount := 0
	if hasIDs && idList != nil {
		lhsCount = len(idList.AllIdentifier())
	} else if hasExprs && exprList != nil {
		lhsCount = len(exprList.AllExpression())
	}

	loop.SetFirst(func() []ssa.Value {
		value, _ = b.buildExpression(stmt.Expression().(*gol.ExpressionContext), false)
		// Go <= 1.21 shares a single loop-scoped variable across iterations for `:=`.
		if isDecl && b.loopVarMode == goLoopVarShared && hasIDs && idList != nil {
			for _, id := range idList.AllIdentifier() {
				name := gol.IdentifierName(id)
				sharedNames = append(sharedNames, name)
				if name != "_" {
					v := b.CreateLocalVariable(name)
					b.markDeclared(name)
					b.AssignVariable(v, b.EmitValueOnlyDeclare(name))
				}
			}
		}
		return []ssa.Value{value}
	})

	loop.SetCondition(func() ssa.Value {
		var ok ssa.Value
		isIn := stmt.ASSIGN() != nil
		if lhsCount == 1 || (lhsCount >= 2 && value != nil && value.GetType() != nil && value.GetType().GetTypeKind() == ssa.ChanTypeKind) {
			if lhsCount > 1 {
				b.NewError(ssa.Error, TAG, InvalidChanType(value.GetType().String()))
			}
			var key ssa.Value
			key, ok = b.EmitNextKey(value, isIn)
			if value != nil && value.GetType() != nil && value.GetType().GetTypeKind() == ssa.ChanTypeKind {
				if q := b.channels[value.GetId()]; q != nil && len(q.pending) == 1 && ssa.UserCount(value) == q.users+1 {
					if sender, found := value.GetValueById(q.pending[0]); found {
						key = b.EmitReceive(value, sender)
					}
				}
				delete(b.channels, value.GetId())
			}
			nextKey = key
			nextField = nil
		} else {
			nextKey, nextField, ok = b.EmitNext(value, isIn)
		}
		if utils.IsNil(ok) {
			ok = b.EmitConstInst(true)
		}
		return ok
	})

	// Return body prefix executed ONLY on the successful iteration edge (when ok is true).
	return func() {
		if lhsCount == 0 {
			return
		}
		assignPair := func(lefts []*ssa.Variable) {
			if len(lefts) >= 1 && lefts[0] != nil && lefts[0].GetName() != "_" && !utils.IsNil(nextKey) {
				b.AssignVariable(lefts[0], nextKey)
			}
			if len(lefts) >= 2 && lefts[1] != nil && lefts[1].GetName() != "_" && !utils.IsNil(nextField) {
				b.AssignVariable(lefts[1], nextField)
			}
		}
		if isDecl && hasIDs && idList != nil {
			var lefts []*ssa.Variable
			if b.loopVarMode == goLoopVarShared && len(sharedNames) > 0 {
				// Update the outer shared loop-scoped variables.
				for _, name := range sharedNames {
					if name == "_" {
						lefts = append(lefts, nil)
					} else {
						lefts = append(lefts, b.CreateVariable(name))
					}
				}
			} else {
				// Go >= 1.22 (or unknown default): fresh per-iteration binding in loop body scope.
				for _, id := range idList.AllIdentifier() {
					name := gol.IdentifierName(id)
					if name == "_" {
						lefts = append(lefts, nil)
					} else {
						lefts = append(lefts, b.CreateLocalVariable(name))
					}
				}
			}
			assignPair(lefts)
			return
		}
		// `for lhs = range expr` uses ExpressionList (or IdentifierList fallback).
		var lefts []*ssa.Variable
		if hasExprs && exprList != nil {
			for _, e := range exprList.AllExpression() {
				_, lv := b.buildExpression(e.(*gol.ExpressionContext), true)
				lefts = append(lefts, lv)
			}
		} else if hasIDs && idList != nil {
			lefts = b.buildIdentifierList(idList, false)
		}
		assignPair(lefts)
	}
}

func (b *astbuilder) buildIfStmt(stmt *gol.IfStmtContext) {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()
	b.pushDeclScope()
	defer b.popDeclScope()

	builder := b.CreateIfBuilder()
	builder.PruneConstantBranches = true

	var build func(stmt *gol.IfStmtContext) func()
	build = func(stmt *gol.IfStmtContext) func() {
		if expression := stmt.Expression(); expression != nil {
			builder.AppendItem(
				func() ssa.Value {
					if s, ok := stmt.SimpleStmt().(*gol.SimpleStmtContext); ok {
						b.buildSimpleStmt(s)
					}

					expressionStmt, ok := expression.(*gol.ExpressionContext)
					if !ok {
						return nil
					}

					recoverRange := b.SetRange(&expressionStmt.BaseParserRuleContext)
					b.AppendBlockRange()
					recoverRange()

					rvalue, _ := b.buildExpression(expressionStmt, false)
					return rvalue
				},
				func() {
					b.buildBlock(stmt.Block(0).(*gol.BlockContext), false)
				},
			)
		}

		if stmt.ELSE() != nil {
			if elseBlock, ok := stmt.Block(1).(*gol.BlockContext); ok {
				return func() {
					b.buildBlock(elseBlock, false)
				}
			} else if elifstmt, ok := stmt.IfStmt().(*gol.IfStmtContext); ok {
				build := build(elifstmt)
				return build
			} else {
				return nil
			}
		}
		return nil
	}

	elseBlock := build(stmt)
	builder.SetElse(elseBlock)
	builder.Build()
}

func (b *astbuilder) buildReturnStmt(stmt *gol.ReturnStmtContext) {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	var values []ssa.Value

	if expl, ok := stmt.ExpressionList().(*gol.ExpressionListContext); ok {
		for s := range expl.AllExpression() {
			rightv, _ := b.buildExpression(expl.Expression(s).(*gol.ExpressionContext), false)
			values = append(values, rightv)
		}
		if len(values) == 0 {
			b.NewError(ssa.Warn, TAG, "cannot return nil")
			b.EmitReturn([]ssa.Value{b.EmitConstInstNil()})
		} else {
			b.EmitReturn(b.applyResultWrites(values, nil))
		}
	} else { /* 如果return没有设置expr则查找是否有默认返回值 */
		results := b.result[b.Function]
		if results != nil {
			for _, result := range results {
				values = append(values, b.PeekValue(result.GetName()))
			}
			b.EmitReturn(b.applyResultWrites(values, nil))
		} else {
			b.NewError(ssa.Warn, TAG, "cannot return nil")
			b.EmitReturn([]ssa.Value{b.EmitConstInstNil()})
		}
	}
}

func (b *astbuilder) buildSimpleStmt(stmt *gol.SimpleStmtContext) []ssa.Value {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()
	var rightv []ssa.Value

	if s, ok := stmt.ExprSimpleStmt().(*gol.ExprSimpleStmtContext); ok {
		rightv = b.buildExprSimpleStmt(s)
	}

	if s, ok := stmt.ShortVarDecl().(*gol.ShortVarDeclContext); ok {
		rightv = b.buildShortVarDecl(s)
	}

	if s, ok := stmt.SendStmt().(*gol.SendStmtContext); ok {
		rightv = b.buildSendStmt(s)
	}

	return rightv
}

func (b *astbuilder) buildExprSimpleStmt(stmt *gol.ExprSimpleStmtContext) []ssa.Value {
	if stmt == nil {
		return nil
	}
	if stmt.Assign_op() != nil {
		return b.buildAssignment(stmt)
	}
	if stmt.PLUS_PLUS() != nil || stmt.MINUS_MINUS() != nil {
		return b.buildIncDecStmt(stmt)
	}
	leftList := stmt.ExpressionList(0).(*gol.ExpressionListContext).AllExpression()
	if len(leftList) == 0 {
		return nil
	}
	rightv, _ := b.buildExpression(leftList[0].(*gol.ExpressionContext), false)
	return []ssa.Value{rightv}
}

func (b *astbuilder) buildIncDecStmt(stmt *gol.ExprSimpleStmtContext) []ssa.Value {
	var values []ssa.Value

	leftList := stmt.ExpressionList(0).(*gol.ExpressionListContext).AllExpression()
	if len(leftList) == 0 {
		return values
	}
	exp := leftList[0].(*gol.ExpressionContext)
	// Resolve the target lvalue ONCE so subscripts/receivers like a[idx()]++
	// are not evaluated twice.
	rightv, leftv := b.buildExpression(exp, true)
	var baseValue ssa.Value
	if leftv != nil {
		if leftv.IsMemberCall() && !leftv.IsPointer() && leftv.GetValue() == nil {
			if obj, key := leftv.GetMemberCall(); !utils.IsNil(obj) && !utils.IsNil(key) {
				baseValue = b.ReadMemberCallValue(obj, key)
			}
		}
		if baseValue == nil {
			baseValue = b.ReadValueByVariable(leftv)
		}
	} else {
		baseValue = rightv
		if baseValue == nil {
			baseValue, _ = b.buildExpression(exp, false)
		}
	}
	if baseValue == nil {
		baseValue = b.EmitConstInstPlaceholder(0)
	}

	if stmt.PLUS_PLUS() != nil {
		value := b.EmitBinOp(ssa.OpAdd, baseValue, b.EmitConstInst(1))
		if leftv != nil {
			b.AssignVariable(leftv, value)
		}
		values = []ssa.Value{value}
	} else if stmt.MINUS_MINUS() != nil {
		value := b.EmitBinOp(ssa.OpSub, baseValue, b.EmitConstInst(1))
		if leftv != nil {
			b.AssignVariable(leftv, value)
		}
		values = []ssa.Value{value}
	}

	return values
}

func (b *astbuilder) buildShortVarDecl(stmt *gol.ShortVarDeclContext) []ssa.Value {
	leftList := stmt.IdentifierList().(*gol.IdentifierListContext).AllIdentifier()
	rightList := stmt.ExpressionList().(*gol.ExpressionListContext).AllExpression()

	leftNames := make([]string, len(leftList))
	seen := make(map[string]struct{}, len(leftList))
	newCount := 0
	for i, value := range leftList {
		name := gol.IdentifierName(value)
		leftNames[i] = name
		if name == "_" {
			continue
		}
		if b.GetFromCmap(name) {
			b.NewError(ssa.Error, TAG, CannotAssign())
		}
		if _, dup := seen[name]; dup {
			b.NewError(ssa.Error, TAG, CannotAssign())
		}
		seen[name] = struct{}{}
		if !b.isDeclaredInCurrentBlock(name) {
			newCount++
		}
	}
	if newCount == 0 && len(leftNames) > 0 {
		b.NewError(ssa.Error, TAG, "no new variables on left side of :=")
	}

	// Evaluate ALL RHS expressions in the enclosing environment BEFORE creating
	// or shadowing any LHS variables.
	rightvl := b.assignmentValuesForCount(len(leftNames), func(i int) bool {
		return i < len(leftNames) && leftNames[i] == "_"
	}, rightList, true)

	leftvl := make([]*ssa.Variable, 0, len(leftNames))
	for _, name := range leftNames {
		if name == "_" {
			leftvl = append(leftvl, b.CreateVariable("_"))
			continue
		}
		if newCount > 0 && b.isDeclaredInCurrentBlock(name) {
			// Same-block redeclaration reassigns the existing binding,
			// preserving pointer (&x) and closure-capture identity.
			leftvl = append(leftvl, b.CreateVariable(name))
			continue
		}
		// An invalid declaration with no new names is diagnosed above.
		// Recover with a separate binding so a later typo cannot rewrite
		// an earlier closure's captured storage.
		leftv := b.CreateLocalVariable(name)
		b.markDeclared(name)
		leftvl = append(leftvl, leftv)
	}

	b.AssignList(leftvl, rightvl)

	return rightvl
}

func (b *astbuilder) buildAssignment(stmt *gol.ExprSimpleStmtContext) []ssa.Value {
	var leftvl []*ssa.Variable
	var ssaop ssa.BinaryOpcode

	leftList := stmt.ExpressionList(0).(*gol.ExpressionListContext).AllExpression()
	rightList := stmt.ExpressionList(1).(*gol.ExpressionListContext).AllExpression()

	for _, value := range leftList {
		_, leftv := b.buildExpression(value.(*gol.ExpressionContext), true)
		leftvl = append(leftvl, leftv)
	}
	rightvl := b.assignmentValues(leftvl, rightList, false)

	if stmt.Assign_op().GetText() == "=" {
		b.AssignList(leftvl, rightvl)
	} else {
		op := stmt.Assign_op()
		switch op.GetText() {
		case "+=":
			ssaop = ssa.OpAdd
		case "-=":
			ssaop = ssa.OpSub
		case "*=":
			ssaop = ssa.OpMul
		case "/=":
			ssaop = ssa.OpDiv
		case "%=":
			ssaop = ssa.OpMod
		case "&=":
			ssaop = ssa.OpAnd
		case "|=":
			ssaop = ssa.OpOr
		case "^=":
			ssaop = ssa.OpXor
		case "<<=":
			ssaop = ssa.OpShl
		case ">>=":
			ssaop = ssa.OpShr
		case "&^=":
			ssaop = ssa.OpAndNot
		default:
			return rightvl
		}
		if len(leftvl) > 0 && len(rightvl) > 0 {
			retv := b.EmitBinOp(ssaop, b.ReadValueByVariable(leftvl[0]), rightvl[0])
			b.AssignList(leftvl, []ssa.Value{retv})
		}
	}

	return rightvl
}

func (b *astbuilder) buildTypeArgs(stmt *gol.TypeArgsContext) func() {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()
	var alias []*ssa.AliasType
	var ssatyp ssa.Type

	if tl := stmt.TypeList(); tl != nil {
		ssatyp = ssa.CreateAnyType()
		for _, typ := range tl.(*gol.TypeListContext).AllType_() {
			aliast := ssa.NewAliasType(typ.(*gol.Type_Context).GetText(), ssatyp.PkgPathString(), ssatyp)
			alias = append(alias, aliast)
		}
	}
	for _, a := range alias {
		b.AddAlias(a.Name, a)
	}

	return func() {
		for _, a := range alias {
			b.DelAliasByStr(a.Name)
		}
	}
}

func (b *astbuilder) buildType(typ *gol.Type_Context) ssa.Type {
	recoverRange := b.SetRange(&typ.BaseParserRuleContext)
	defer recoverRange()
	var ssatyp ssa.Type

	if lit := typ.Type_(); lit != nil {
		ssatyp = b.buildType(lit.(*gol.Type_Context))
	}

	if tname := typ.TypeName(); tname != nil {
		ssatyp = b.buildTypeName(tname.(*gol.TypeNameContext))
		if a := typ.TypeArgs(); a != nil {
			b.tpHandler[b.Function.GetName()] = b.buildTypeArgs(a.(*gol.TypeArgsContext))
		}
	}

	if lit := typ.TypeLit(); lit != nil {
		ssatyp = b.buildTypeLit(lit.(*gol.TypeLitContext))
	}

	return ssatyp
}

func (b *astbuilder) buildTypeName(tname *gol.TypeNameContext) ssa.Type {
	recoverRange := b.SetRange(&tname.BaseParserRuleContext)
	defer recoverRange()

	if iqul := tname.QualifiedIdent(); iqul != nil {
		qul := iqul.(*gol.QualifiedIdentContext)
		libName := qul.IDENTIFIER(0).GetText()
		typName := qul.IDENTIFIER(1).GetText()
		lib, path := b.GetImportPackage(libName)
		if path != "" {
			path = path + "/" + typName
		}

		if lib != nil && path != "" {
			if _, ok := lib.GetExportType(libName); !ok {
				// Go names the type at its use site, not in a declaration header. Passing
				// no token keeps the shared external type free of the first importer.
				if err := b.GetProgram().ImportTypeFromLib(lib, libName, nil); err != nil {
					b.NewError(ssa.Warn, TAG, "get namespace type fail: %s", err)
				}
			}

			exportType, ok := lib.GetExportType(typName)
			if ok {
				return exportType
			} else { // 找到包但没有找到类型，可能是包中引用了golang库
				if err := b.GetProgram().ImportTypeFromLib(lib, typName, nil); err != nil {
					b.NewError(ssa.Warn, TAG, "get namespace type fail: %s", err)
				}
			}
		} else {
			b.NewError(ssa.Error, TAG, ImportNotFind(typName))
		}

		exportType, _ := lib.GetExportType(typName)
		libType, _ := lib.GetExportType(libName)

		if exportBp, ok := ssa.ToBluePrintType(exportType); ok {
			if libBp, ok := ssa.ToBluePrintType(libType); ok {
				exportBp.AddParentBlueprint(libBp)
			}
		}
		if exportType == nil {
			exportType = ssa.CreateAnyType()
		}
		return HandleFullTypeNames(exportType, []string{path})
	} else {
		name := tname.IDENTIFIER().GetText()
		ssatyp := ssa.GetTypeByStr(name)
		if ssatyp == nil {
			ssatyp = b.GetAliasByStr(name)
		}
		if ssatyp == nil {
			ssatyp = b.GetStructByStr(name)
		}
		if ssatyp == nil {
			ssatyp = b.GetSpecialTypeByStr(name)
		}
		if ssatyp == nil {
			b.NewError(ssa.Warn, TAG, StructNotFind(name))
			// The declaration may be later in this package. Keep a forward use and
			// retarget it once every file has published its types, instead of
			// freezing the field as any.
			ssatyp = b.forwardNamedType(name)
		}

		return ssatyp
	}
}

func (b *astbuilder) buildTypeElement(stmt *gol.TypeElementContext) ssa.Type {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()
	var ssatyp ssa.Type

	for _, typt := range stmt.AllTypeTerm() {
		if typ := typt.(*gol.TypeTermContext).Type_(); typ != nil {
			ssatyp = b.buildType(typ.(*gol.Type_Context))
		}
	}
	return ssatyp
}

func (b *astbuilder) buildMethodSpec(stmt *gol.MethodSpecContext, interfacetyp *ssa.InterfaceType) {
	recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
	defer recoverRange()

	var params []ssa.Type
	var result ssa.Type

	funcName := ""
	if Name := stmt.IDENTIFIER(); Name != nil {
		funcName = Name.GetText()
	}
	// A method spec declares a member of the interface, even when the
	// package also declares a function of the same name.
	newFunc := b.NewFunc("$interface$" + funcName)
	newFunc.SetName(funcName)
	newFunc.SetMethodName(funcName)

	hitDefinedFunction := false
	MarkedFunctionType := b.GetMarkedFunction()
	handleFunctionType := func(fun *ssa.Function) {
		fun.ParamLength = len(fun.Params)
		fun.SetType(ssa.NewFunctionType("", params, result, false))
		fun.Type.SetIsMethod(true, nil)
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

	{
		recoverRange := b.SetRange(&stmt.BaseParserRuleContext)
		b.FunctionBuilder = b.PushFunction(newFunc)

		receiver := b.NewParam("this")
		receiver.SetType(interfacetyp)
		params = append(params, interfacetyp)

		if para := stmt.Parameters(); para != nil {
			params = append(params, b.buildParameters(para.(*gol.ParametersContext))...)
		}
		// Interface method specs may omit parameter names (e.g. Set(int)).
		// Create synthetic params so Function.Finish keeps the declared arity/types.
		for i := len(b.Function.Params); i < len(params); i++ {
			p := b.NewParam(fmt.Sprintf("arg%d", i))
			p.SetType(params[i])
		}
		if para, ok := stmt.Result().(*gol.ResultContext); ok {
			result = b.buildResult(para)
		}

		handleFunctionType(b.Function)

		b.Finish()
		b.FunctionBuilder = b.PopFunction()
		if hitDefinedFunction {
			b.MarkedFunctions = append(b.MarkedFunctions, newFunc)
		}
		recoverRange()
	}

	interfacetyp.AddMethod(funcName, newFunc)
}

func HandleFullTypeNames(t ssa.Type, path []string) ssa.Type {
	if b, ok := ssa.ToBasicType(t); ok {
		t = ssa.NewBasicType(b.Kind, b.GetName())
	}
	t.SetFullTypeNames(path)
	return t
}

func inspectJump(tree antlr.Tree) (string, bool) {
	switch n := tree.(type) {
	case *gol.FunctionDeclContext, *gol.MethodDeclContext, *gol.FunctionLitContext:
		return "", true
	case *gol.GotoStmtContext:
		if id := n.IDENTIFIER(); id != nil {
			return id.GetText(), false
		}
	}
	return "", false
}

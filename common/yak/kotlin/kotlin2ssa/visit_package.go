package kotlin2ssa

import (
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	kotlinparser "github.com/yaklang/yaklang/common/yak/kotlin/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (b *singleFileBuilder) VisitKotlinFile(raw kotlinparser.IKotlinFileContext) {
	if b == nil || raw == nil || b.IsStop() {
		return
	}
	file, ok := raw.(*kotlinparser.KotlinFileContext)
	if !ok || file == nil {
		return
	}
	b.indexFile(file)
	b.active = &activeFile{file: file, defs: b.defs}
	defer func() { b.active = nil }()
	b.visitHeader(file.PackageHeader(), nil)
	for _, rawObject := range file.AllTopLevelObject() {
		b.visitTopLevelObject(rawObject)
		if b.IsStop() {
			return
		}
	}
}

func (b *singleFileBuilder) visitHeader(header kotlinparser.IPackageHeaderContext, imports kotlinparser.IImportListContext) {
	if header != nil {
		if h, ok := header.(*kotlinparser.PackageHeaderContext); ok && h.Identifier() != nil {
			b.GetProgram().SetPackageName(h.Identifier().GetText())
		}
	}
	b.collectImports(imports)
}
func (b *singleFileBuilder) collectImports(imports kotlinparser.IImportListContext) {
	if imports != nil {
		if list, ok := imports.(*kotlinparser.ImportListContext); ok && list != nil {
			for _, rawHeader := range list.AllImportHeader() {
				if header, ok := rawHeader.(*kotlinparser.ImportHeaderContext); ok && header.Identifier() != nil {
					full := header.Identifier().GetText()
					if header.MULT() != nil {
						b.stars = append(b.stars, full)
						continue
					}
					name := full[strings.LastIndexByte(full, '.')+1:]
					if alias := header.ImportAlias(); alias != nil && alias.SimpleIdentifier() != nil {
						name = alias.SimpleIdentifier().GetText()
					}
					if b.aliases == nil {
						b.aliases = make(map[string]string)
					}
					b.aliases[name] = full
				}
			}
		}
	}
}

func (b *singleFileBuilder) visitTopLevelObject(raw kotlinparser.ITopLevelObjectContext) {
	object, ok := raw.(*kotlinparser.TopLevelObjectContext)
	if !ok || object == nil || object.Declaration() == nil {
		return
	}
	b.visitDeclaration(object.Declaration())
}

func (b *singleFileBuilder) visitDeclaration(raw kotlinparser.IDeclarationContext) {
	declaration, ok := raw.(*kotlinparser.DeclarationContext)
	if !ok || declaration == nil {
		return
	}
	defer b.SetRange(declaration)()
	switch {
	case declaration.ExplicitDestructuring() != nil:
		destruct := declaration.ExplicitDestructuring()
		b.bindComponents(destruct, b.VisitExpression(destruct.Expression()))
	case declaration.FunctionDeclaration() != nil:
		b.visitFunctionDeclaration(declaration.FunctionDeclaration())
	case declaration.PropertyDeclaration() != nil:
		b.visitPropertyDeclaration(declaration.PropertyDeclaration())
	case declaration.ClassDeclaration() != nil:
		b.visitClassDeclaration(declaration.ClassDeclaration())
	case declaration.ObjectDeclaration() != nil:
		b.visitObjectDeclaration(declaration.ObjectDeclaration())
	}
}

func (b *singleFileBuilder) visitFunctionDeclaration(raw kotlinparser.IFunctionDeclarationContext) {
	fnCtx, ok := raw.(*kotlinparser.FunctionDeclarationContext)
	if !ok || fnCtx == nil || fnCtx.SimpleIdentifier() == nil {
		return
	}
	name := fnCtx.SimpleIdentifier().GetText()
	var fn *ssa.Function
	var decl *declaration
	if fnCtx.GetStart() != nil {
		decl = b.defs[fnCtx.GetStart().GetStart()]
	}
	if decl != nil {
		if !decl.started.CompareAndSwap(false, true) {
			return
		}
		decl.body.Store(nil)
		fn = decl.fn
		if params := fnCtx.FunctionValueParameters(); params != nil {
			for i, p := range params.AllFunctionValueParameter() {
				if i < len(decl.params) {
					b.buildInitializer(decl.params[i].defaultFn, decl.params[:i], p.Expression())
				}
			}
		}
	}
	if fn == nil {
		fn = b.NewFunc(name)
	}
	previous := b.FunctionBuilder
	b.FunctionBuilder = b.PushFunction(fn)
	b.LoadGlobalVariable()
	previousFields, previousSelf := b.classFields, b.self
	b.self = nil
	// Read and write receiver fields through the same member variables.
	// A lexical parameter or local can independently shadow the short name.
	if decl != nil && decl.receiver != nil {
		b.self = b.NewParam("this")
		b.self.SetType(decl.receiver.class)
		for _, name := range utils.GetSortedMapKeys(previousFields) {
			b.AssignVariable(b.CreateMemberCallVariable(b.self, b.EmitConstInst(name)), previousFields[name])
		}
	} else if previousFields != nil {
		b.classFields = make(map[string]ssa.Value, len(previousFields))
		for _, name := range utils.GetSortedMapKeys(previousFields) {
			b.classFields[name] = previousFields[name]
			b.AssignVariable(b.CreateLocalVariable(name), previousFields[name])
		}
	}
	if params := fnCtx.FunctionValueParameters(); params != nil {
		b.addFunctionValueParameters(params)
	}
	contextParams := b.contextParameters(fnCtx.ExtensionModifiers())
	depth := len(b.contexts)
	b.declareContexts(contextParams)
	if body := fnCtx.FunctionBody(); body != nil {
		b.visitFunctionBody(body)
	}
	b.contexts = b.contexts[:depth]
	b.Finish()
	b.FunctionBuilder = b.PopFunction()
	b.FunctionBuilder = previous
	b.classFields, b.self = previousFields, previousSelf
	if decl != nil && decl.receiver != nil {
		// Keep declaration lookup available without exporting every
		// instance method as an unqualified package function.
		b.GetProgram().SetInstructionWithName(name, fn)
		return
	}
	b.AssignVariable(b.CreateVariable(name), fn)
	b.GetProgram().SetExportValue(name, fn)
	b.AddGlobalVariable(name, func() ssa.Value { return fn })
}

func (b *singleFileBuilder) addFunctionValueParameters(raw kotlinparser.IFunctionValueParametersContext) {
	params, ok := raw.(*kotlinparser.FunctionValueParametersContext)
	if !ok || params == nil {
		return
	}
	for _, rawParam := range params.AllFunctionValueParameter() {
		param, ok := rawParam.(*kotlinparser.FunctionValueParameterContext)
		if !ok || param == nil || param.Parameter() == nil {
			continue
		}
		parameter, ok := param.Parameter().(*kotlinparser.ParameterContext)
		if !ok || parameter == nil || parameter.SimpleIdentifier() == nil {
			continue
		}
		p := b.NewParam(parameter.SimpleIdentifier().GetText())
		if typ := parameter.Type_(); typ != nil && p != nil {
			if b.parameterTypes == nil {
				b.parameterTypes = make(map[int64]string)
			}
			b.parameterTypes[p.GetId()] = b.contextTypeName(typ.GetText())
		}
	}
}

func (b *singleFileBuilder) visitFunctionBody(raw kotlinparser.IFunctionBodyContext) {
	body, ok := raw.(*kotlinparser.FunctionBodyContext)
	if !ok || body == nil {
		return
	}
	if body.Block() != nil {
		b.visitBlock(body.Block())
		return
	}
	if body.Expression() != nil {
		value := b.VisitExpression(body.Expression())
		if !utils.IsNil(value) {
			b.EmitReturn([]ssa.Value{value})
		}
	}
}

func (b *singleFileBuilder) visitPropertyDeclaration(raw kotlinparser.IPropertyDeclarationContext) {
	property, ok := raw.(*kotlinparser.PropertyDeclarationContext)
	if !ok || property == nil {
		return
	}
	if property.GetStart() != nil {
		if d := b.defs[property.GetStart().GetStart()]; d != nil && d.getter {
			previous := b.FunctionBuilder
			b.FunctionBuilder = b.PushFunction(d.fn)
			b.LoadGlobalVariable()
			oldSelf, oldFields := b.self, b.classFields
			b.self, b.classFields = nil, nil
			if d.receiver != nil {
				b.self = b.NewParam("this")
				b.self.SetType(d.receiver.class)
			}
			b.declareContexts(d.contexts)
			b.visitFunctionBody(property.Getter().FunctionBody())
			b.contexts = b.contexts[:len(b.contexts)-1]
			b.self, b.classFields = oldSelf, oldFields
			b.Finish()
			b.FunctionBuilder = b.PopFunction()
			b.FunctionBuilder = previous
			return
		}
	}
	var value ssa.Value = b.EmitConstInstNil()
	initializer := propertyInitializer(property)
	if initializer != nil {
		var v ssa.Value
		if part := property.VariableDeclaration(); part != nil && part.Type_() != nil {
			if arity := callbackArity(part.Type_()); arity != nil {
				if lambda := literalLambda(initializer); lambda != nil {
					v = b.visitLambdaLiteral(lambda, arity)
				}
			}
		}
		if utils.IsNil(v) {
			v = b.VisitExpression(initializer)
		}
		if v != nil {
			value = v
		}
	}
	if variable := property.VariableDeclaration(); variable != nil {
		if v, ok := variable.(*kotlinparser.VariableDeclarationContext); ok && v.SimpleIdentifier() != nil {
			name := v.SimpleIdentifier().GetText()
			b.AssignVariable(b.CreateLocalVariable(name), value)
			if b.Function != nil && b.Function.IsMain() {
				if b.classFields != nil {
					b.classFields[name] = value
				} else {
					b.GetProgram().SetExportValue(name, value)
					b.AddGlobalVariable(name, func() ssa.Value { return value })
				}
			}
		}
		return
	}
	if multi := property.MultiVariableDeclaration(); multi != nil {
		b.bindComponents(multi, value)
	}
}

func (b *singleFileBuilder) visitClassDeclaration(raw kotlinparser.IClassDeclarationContext) {
	class, ok := raw.(*kotlinparser.ClassDeclarationContext)
	if !ok || class == nil {
		return
	}
	if class.CLASS() != nil && class.GetStart() != nil && class.SimpleIdentifier() != nil && b.Function != nil && !b.Function.IsMain() {
		b.bindLocalClass(class)
	}
	info := b.buildClassDefaults(class)
	if class.ClassBody() == nil {
		return
	}
	b.visitClassBody(class.ClassBody(), info)
}

func (b *singleFileBuilder) visitObjectDeclaration(raw kotlinparser.IObjectDeclarationContext) {
	object, ok := raw.(*kotlinparser.ObjectDeclarationContext)
	if !ok || object == nil || object.ClassBody() == nil {
		return
	}
	b.visitClassBody(object.ClassBody(), nil)
}

func (b *singleFileBuilder) visitClassBody(raw kotlinparser.IClassBodyContext, info *declaration) {
	body, ok := raw.(*kotlinparser.ClassBodyContext)
	if !ok || body == nil || body.ClassMemberDeclarations() == nil {
		return
	}
	members, ok := body.ClassMemberDeclarations().(*kotlinparser.ClassMemberDeclarationsContext)
	if !ok || members == nil {
		return
	}
	previousFields := b.classFields
	b.classFields = make(map[string]ssa.Value)
	defer func() { b.classFields = previousFields }()
	var available []parameter
	if info != nil && len(info.initializers) > 0 {
		available = append(available, info.params...)
	}
	next := 0
	for _, rawMember := range members.AllClassMemberDeclaration() {
		member, ok := rawMember.(*kotlinparser.ClassMemberDeclarationContext)
		if !ok || member == nil || member.Declaration() == nil {
			continue
		}
		if info != nil && next < len(info.initializers) {
			field := info.initializers[next]
			if p := member.Declaration().PropertyDeclaration(); p != nil && p.VariableDeclaration() != nil && p.VariableDeclaration().SimpleIdentifier() != nil && p.VariableDeclaration().SimpleIdentifier().GetText() == field.name {
				b.buildInitializer(field.defaultFn, available, propertyInitializer(p))
				available = append(available, field)
				next++
				continue
			}
		}
		b.visitDeclaration(member.Declaration())
	}
}

// Both the declaration pass and constructor lowering need the same
// initializer. A delegated property (by ...) does not initialize from
// its delegate value directly.
func propertyInitializer(p kotlinparser.IPropertyDeclarationContext) kotlinparser.IExpressionContext {
	if storage := p.PropertyStorage(); storage != nil {
		if field := storage.ExplicitBackingField(); field != nil {
			return field.Expression()
		}
	}
	return p.Expression()
}

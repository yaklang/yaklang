package rust2ssa

import (
	rustparser "github.com/yaklang/yaklang/common/yak/rust/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (b *singleFileBuilder) VisitCrate(raw rustparser.ICrateContext) {
	if b == nil || raw == nil || b.IsStop() {
		return
	}
	crate, ok := raw.(*rustparser.CrateContext)
	if !ok || crate == nil {
		return
	}
	items := crate.AllItem()
	if b.module == nil {
		b.module = b.declareModule(nil, items)
	}
	b.visitModuleItems(items)
}

type moduleScope struct {
	parent *moduleScope
	shared bool
	moduleImports
	childAccess  map[string]access
	children     map[string]*moduleScope
	functions    map[string]moduleFunction
	associated   map[associatedOwner]*associatedScope
	traits       map[string][]string
	unitStructs  map[string]access
	tupleStructs map[string]bool
}

type moduleFunction struct {
	offset     int
	hasSelf    bool
	visibility access
	fn         *ssa.Function
}

// Rust allows forward references and recursion within a module. Declare the
// functions once, before visiting their bodies. Keep the lookup local to this
// module so an impl method or a sibling module cannot steal an unqualified call.
func (b *singleFileBuilder) declareModule(parent *moduleScope, items []rustparser.IItemContext) *moduleScope {
	scope := &moduleScope{parent: parent, functions: make(map[string]moduleFunction)}
	for _, item := range items {
		if b.IsStop() {
			break
		}
		vis := item.VisItem()
		if vis == nil {
			continue
		}
		if use := vis.UseDeclaration(); use != nil {
			scope.declareUse(use.UseTree(), nil, visibility(vis.Visibility()))
			continue
		}
		if sub := vis.Module(); sub != nil && sub.Identifier() != nil {
			if scope.children == nil {
				scope.children = make(map[string]*moduleScope)
				scope.childAccess = make(map[string]access)
			}
			scope.childAccess[sub.Identifier().GetText()] = visibility(vis.Visibility())
			b.registerModule(item, sub, scope)
			continue
		}
		if decl := vis.Struct_(); decl != nil {
			if u := decl.StructStruct(); u != nil && u.Identifier() != nil && u.SEMI() != nil {
				if scope.unitStructs == nil {
					scope.unitStructs = make(map[string]access)
				}
				scope.unitStructs[u.Identifier().GetText()] = visibility(vis.Visibility())
			}
			if t := decl.TupleStruct(); t != nil && t.Identifier() != nil {
				if scope.tupleStructs == nil {
					scope.tupleStructs = make(map[string]bool)
				}
				scope.tupleStructs[t.Identifier().GetText()] = true
			}
			continue
		}
		if vis.Implementation() != nil || vis.Trait_() != nil {
			b.declareAssociated(scope, vis)
			continue
		}
		decl := vis.Function_()
		if decl == nil || decl.GetStart() == nil || decl.Identifier() == nil || decl.BlockExpression() == nil {
			continue
		}
		name := decl.Identifier().GetText()
		restore := b.SetRange(decl)
		scope.functions[name] = moduleFunction{offset: decl.GetStart().GetStart(), fn: b.NewFunc(name), visibility: visibility(vis.Visibility())}
		restore()
	}
	return scope
}

func (b *singleFileBuilder) visitModuleItems(items []rustparser.IItemContext) {
	for _, item := range items {
		b.visitItem(item)
		if b.IsStop() {
			return
		}
	}
}

func (b *singleFileBuilder) visitItem(raw rustparser.IItemContext) {
	if b == nil || raw == nil || b.IsStop() {
		return
	}
	item, ok := raw.(*rustparser.ItemContext)
	if !ok || item == nil {
		return
	}
	recoverRange := b.SetRange(item)
	defer recoverRange()

	if vis := item.VisItem(); vis != nil {
		_, local := item.GetParent().(rustparser.IStatementContext)
		b.visitVisItem(vis, local)
	} else if macro := item.MacroItem(); macro != nil {
		b.visitMacroItem(macro)
	}
}

func (b *singleFileBuilder) visitVisItem(raw rustparser.IVisItemContext, local bool) {
	item, ok := raw.(*rustparser.VisItemContext)
	if !ok || item == nil {
		return
	}
	switch {
	case item.Function_() != nil:
		b.visitFunction(item.Function_())
	case item.Module() != nil:
		b.visitModule(item.Module())
	case item.UseDeclaration() != nil:
		b.visitUse(item.UseDeclaration())
	case item.ConstantItem() != nil:
		b.visitConstant(item.ConstantItem(), associatedOwner{}, local)
	case item.StaticItem() != nil:
		b.visitStatic(item.StaticItem())
	case item.Implementation() != nil || item.Trait_() != nil:
		b.visitAssociated(item)
	}
}

func (b *singleFileBuilder) visitFunction(raw rustparser.IFunction_Context) {
	fnCtx, ok := raw.(*rustparser.Function_Context)
	if !ok || fnCtx == nil {
		return
	}
	name := "anonymous"
	if fnCtx.Identifier() != nil {
		name = fnCtx.Identifier().GetText()
	}
	body := fnCtx.BlockExpression()
	if body == nil {
		return
	}

	var fn *ssa.Function
	binding := name
	if b.module != nil {
		if group := b.module.associated[b.owner]; group != nil && group.methods[name].matches(raw) {
			fn = group.methods[name].fn
			binding = b.owner.qualify(name)
		} else if entry := b.module.functions[name]; entry.matches(raw) {
			fn = entry.fn
		}
	}
	if fn == nil {
		fn = b.NewFunc(name)
	}
	previous := b.FunctionBuilder
	b.FunctionBuilder = b.PushFunction(fn)
	if params := fnCtx.FunctionParameters(); params != nil {
		b.addFunctionParams(params)
	}
	b.visitBlockExpression(body, true)
	b.Finish()
	b.FunctionBuilder = b.PopFunction()
	b.FunctionBuilder = previous

	b.AssignVariable(b.CreateVariable(binding), fn)
	b.GetProgram().SetExportValue(binding, fn)
	if binding != name {
		// Index the short name for Ref without shadowing a module function.
		b.GetProgram().SetInstructionWithName(name, fn)
	}
}

func (b *singleFileBuilder) addFunctionParams(raw rustparser.IFunctionParametersContext) {
	params, ok := raw.(*rustparser.FunctionParametersContext)
	if !ok || params == nil {
		return
	}
	if params.SelfParam() != nil {
		b.rememberReceiver(b.NewParam("self", params.SelfParam()), b.owner.typ)
	}
	for _, rawParam := range params.AllFunctionParam() {
		param, ok := rawParam.(*rustparser.FunctionParamContext)
		if !ok || param == nil {
			continue
		}
		if param.DOTDOTDOT() != nil {
			b.NewParam("...")
			continue
		}
		pattern := param.FunctionParamPattern()
		if pattern == nil {
			continue
		}
		p, ok := pattern.(*rustparser.FunctionParamPatternContext)
		if !ok || p == nil {
			continue
		}
		if name := rustPatternName(p.Pattern()); name != "" {
			v := b.NewParam(name, p)
			if typ := p.Type_(); typ != nil {
				b.rememberParameter(v, typ)
				if t := typ.TypeNoBounds(); t != nil && t.ReferenceType() != nil {
					ptr := ssa.NewPointerType()
					ptr.FieldType = ssa.CreateAnyType()
					if inner := t.ReferenceType().TypeNoBounds(); inner != nil {
						ptr.FieldType = rustTypeFromText(inner.GetText())
					}
					v.SetType(ptr)
				}
			}
		} else {
			// Wildcards and destructuring patterns still consume one argument.
			v := b.NewParam("_")
			b.bindPattern(onlyPattern(p.Pattern()), v)
		}
	}
}

func (b *singleFileBuilder) visitModule(raw rustparser.IModuleContext) {
	module, ok := raw.(*rustparser.ModuleContext)
	if !ok || module == nil {
		return
	}
	name := "module"
	if module.Identifier() != nil {
		name = module.Identifier().GetText()
	}
	if len(module.AllItem()) == 0 {
		b.modules = append(b.modules, name)
		b.GetProgram().SetExportValue(name, b.EmitUndefined("mod "+name))
		return
	}
	parent := b.module
	if parent != nil {
		b.module = parent.children[name]
	}
	b.visitModuleItems(module.AllItem())
	b.module = parent
}

func (b *singleFileBuilder) visitUse(raw rustparser.IUseDeclarationContext) {
	use, ok := raw.(*rustparser.UseDeclarationContext)
	if !ok || use == nil || use.UseTree() == nil {
		return
	}
	b.imports = append(b.imports, use.UseTree().GetText())
}

func (b *singleFileBuilder) visitConstant(raw rustparser.IConstantItemContext, owner associatedOwner, local bool) {
	item, ok := raw.(*rustparser.ConstantItemContext)
	if !ok || item == nil || item.Identifier() == nil {
		return
	}
	name := item.Identifier().GetText()
	var value ssa.Value = b.EmitConstInstNil()
	if item.Expression() != nil {
		if v := b.VisitExpression(item.Expression()); v != nil {
			value = v
		}
	}
	if local {
		b.AssignVariable(b.CreateLocalVariable(name), value)
		return
	}
	if b.module != nil && owner.typ != "" {
		if group := b.module.associated[owner]; group != nil {
			if group.constants == nil {
				group.constants = make(map[string]ssa.Value)
			}
			group.constants[name] = value
		}
		name = owner.qualify(name)
	}
	b.registerGlobal(name, value)
}

func (b *singleFileBuilder) visitStatic(raw rustparser.IStaticItemContext) {
	item, ok := raw.(*rustparser.StaticItemContext)
	if !ok || item == nil || item.Identifier() == nil {
		return
	}
	name := item.Identifier().GetText()
	var value ssa.Value = b.EmitConstInstNil()
	if item.Expression() != nil {
		if v := b.VisitExpression(item.Expression()); v != nil {
			value = v
		}
	}
	b.registerGlobal(name, value)
}

func (b *singleFileBuilder) registerGlobal(name string, value ssa.Value) {
	b.AssignVariable(b.CreateVariable(name), value)
	program := b.GetProgram()
	program.SetExportValue(name, value)
	// Rust has already built the initializer. Publish it before a closure
	// can mistake its first reference for a capture from the parent scope.
	program.GlobalVariablesBlueprint.RegisterStaticMember(name, value, false)
}

func rustPatternName(raw rustparser.IPatternContext) string {
	return rustPatternNoTopAltName(onlyPattern(raw))
}

func onlyPattern(raw rustparser.IPatternContext) rustparser.IPatternNoTopAltContext {
	if raw == nil || len(raw.AllPatternNoTopAlt()) != 1 {
		return nil
	}
	return raw.PatternNoTopAlt(0)
}

func rustPatternNoTopAltName(raw rustparser.IPatternNoTopAltContext) string {
	pattern, ok := raw.(*rustparser.PatternNoTopAltContext)
	if !ok || pattern == nil || pattern.PatternWithoutRange() == nil {
		return ""
	}
	withoutRange, ok := pattern.PatternWithoutRange().(*rustparser.PatternWithoutRangeContext)
	if !ok || withoutRange == nil || withoutRange.IdentifierPattern() == nil {
		return ""
	}
	identifier, ok := withoutRange.IdentifierPattern().(*rustparser.IdentifierPatternContext)
	if !ok || identifier == nil || identifier.Identifier() == nil {
		return ""
	}
	return identifier.Identifier().GetText()
}

// A source offset distinguishes inner functions from the enclosing module
// declarations without retaining every function parse tree in the project.
func (entry moduleFunction) matches(raw rustparser.IFunction_Context) bool {
	return entry.fn != nil && raw.GetStart() != nil && entry.offset == raw.GetStart().GetStart()
}

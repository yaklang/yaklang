package objc2ssa

import (
	"fmt"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/cfamily/cliteral"
	objcparser "github.com/yaklang/yaklang/common/yak/objc/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Objective-C lowers its object model onto SSA blueprints:
//   @interface/@implementation/@protocol -> Blueprint
//   @property/ivar                        -> Blueprint normal members
//   methods                               -> Blueprint instance/class methods
//   [receiver selector:arg]               -> Call to the resolved method
//   @try/@catch, @synchronized, @autoreleasepool -> structured statements
// Blocks are anonymous SSA functions with closure capture enabled.

type objcMethodParam struct {
	name string
	typ  ssa.Type
}

type objcMethodSig struct {
	selector string
	params   []objcMethodParam
	variadic bool
}

// objcNormalizeType treats an Objective-C object pointer as the object
// identity itself.  `Foo *` is a reference to a Foo instance, not a C pointer
// dereference; keeping the pointer wrapper would hide blueprint members and
// methods from member/message resolution.
func (b *astbuilder) objcNormalizeType(typ ssa.Type) ssa.Type {
	if typ == nil {
		return ssa.CreateAnyType()
	}
	if p, ok := typ.(*ssa.ObjectType); ok && p.Kind == ssa.PointerKind {
		if _, isBP := ssa.ToBluePrintType(p.FieldType); isBP {
			return p.FieldType
		}
		if inner := b.objcNormalizeType(p.FieldType); inner != p.FieldType {
			if _, isBP := ssa.ToBluePrintType(inner); isBP {
				return inner
			}
		}
	}
	return typ
}

func (b *astbuilder) objcResolveType(t ssa.Type) ssa.Type {
	t = b.objcNormalizeType(t)
	if t == nil {
		return ssa.CreateAnyType()
	}
	return t
}

// objcBuiltinAliasType recognizes Foundation scalar aliases that are normally
// defined by system headers skipped during corpus scans.
func objcBuiltinAliasType(name string) ssa.Type {
	switch strings.TrimSpace(name) {
	case "BOOL":
		return ssa.CreateBooleanType()
	case "NSInteger", "NSUInteger", "NSUIntegerMax", "NSIntegerMax":
		return ssa.CreateNumberType()
	case "CGFloat", "NSTimeInterval", "CFTimeInterval":
		return ssa.CreateFloatType()
	case "id", "instancetype", "Class", "SEL", "IMP", "Method", "Protocol":
		return ssa.CreateAnyType()
	}
	return nil
}

// objcSplitDeclSpec repairs the C grammar's ambiguous `Identifier typeSpecifier`
// declaration specifier: Foundation types such as `NSInteger count` are parsed
// as a leading leading identifier plus a typedef-name specifier. When the
// leading identifier names a known Objective-C type (or follows the type
// naming convention), treat the trailing identifier as the declarator name.
func (b *astbuilder) objcSplitDeclSpec(ds *objcparser.DeclarationSpecifierContext) (ssa.Type, string, bool) {
	if ds == nil {
		return nil, "", false
	}
	id := ds.Identifier()
	ts := ds.TypeSpecifier()
	if id == nil || ts == nil {
		return nil, "", false
	}
	tsCtx, ok := ts.(*objcparser.TypeSpecifierContext)
	if !ok || tsCtx == nil || tsCtx.TypedefName() == nil {
		return nil, "", false
	}
	td, ok := tsCtx.TypedefName().(*objcparser.TypedefNameContext)
	if !ok || td == nil || td.Identifier(0) == nil {
		return nil, "", false
	}
	first := strings.TrimSpace(id.GetText())
	second := strings.TrimSpace(td.Identifier(0).GetText())
	if first == "" || second == "" {
		return nil, "", false
	}
	firstKnown := b.lookupTypedef(first) != nil || objcBuiltinAliasType(first) != nil || b.GetBluePrint(first) != nil
	secondKnown := b.lookupTypedef(second) != nil || objcBuiltinAliasType(second) != nil || b.GetBluePrint(second) != nil
	upper := func(s string) bool {
		return s != "" && s[0] >= 'A' && s[0] <= 'Z'
	}
	lowerOrUnderscore := func(s string) bool {
		return s != "" && ((s[0] >= 'a' && s[0] <= 'z') || s[0] == '_')
	}
	if !firstKnown && !(upper(first) && lowerOrUnderscore(second) && !secondKnown) {
		return nil, "", false
	}
	var typ ssa.Type
	if t := b.lookupTypedef(first); t != nil {
		typ = t
	} else if bp := b.GetBluePrint(first); bp != nil {
		typ = bp
	} else if t := objcBuiltinAliasType(first); t != nil {
		typ = t
	} else {
		typ = ssa.CreateAnyType()
	}
	return b.objcResolveType(typ), second, true
}

func (b *astbuilder) objcImplicitDeclaratorName(ds *objcparser.DeclarationSpecifierContext) string {
	_, name, ok := b.objcSplitDeclSpec(ds)
	if !ok {
		return ""
	}
	return name
}

func objcParentBlueprint(bp *ssa.Blueprint) *ssa.Blueprint {
	if bp == nil || len(bp.ParentBlueprints) == 0 {
		return nil
	}
	return bp.ParentBlueprints[0]
}

func (b *astbuilder) objcCreateBlueprint(name string, protocol bool) *ssa.Blueprint {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	bp := b.GetBluePrint(name)
	if bp == nil {
		if protocol {
			bp = b.CreateInterface(name)
		} else {
			bp = b.CreateBlueprint(name)
		}
	}
	if bp == nil {
		return nil
	}
	if protocol {
		bp.SetKind(ssa.BlueprintInterface)
	} else {
		bp.SetKind(ssa.BlueprintClass)
	}
	b.GetProgram().SetExportType(name, bp)
	return bp
}

func (b *astbuilder) objcRegisterField(bp *ssa.Blueprint, name string, typ ssa.Type) {
	if bp == nil || name == "" {
		return
	}
	if bp.GetNormalMember(name) != nil {
		return
	}
	typ = b.objcResolveType(typ)
	val := b.EmitUndefined(name)
	if val != nil {
		val.SetType(typ)
	}
	bp.RegisterNormalMember(name, val, false)
}

func (b *astbuilder) objcProtoNameList(list objcparser.IObjcProtocolNameListContext) []string {
	if list == nil {
		return nil
	}
	ctx, ok := list.(*objcparser.ObjcProtocolNameListContext)
	if !ok || ctx == nil {
		return nil
	}
	var out []string
	for _, raw := range ctx.AllTypeName() {
		text := strings.TrimSpace(raw.GetText())
		// A protocol name in this list is a plain identifier; strip any
		// whitespace or nested qualifiers defensively.
		if text == "" {
			continue
		}
		out = append(out, text)
	}
	return out
}

func (b *astbuilder) objcLinkHeader(bp *ssa.Blueprint, header *objcparser.ObjcClassInterfaceHeaderContext) {
	if bp == nil || header == nil {
		return
	}
	superName := ""
	if header.Colon() != nil {
		if super := header.Identifier(1); super != nil {
			superName = super.GetText()
		}
	}
	b.objcLinkSuperAndProtocols(bp, superName, header.AllObjcProtocolNameList())
}

func (b *astbuilder) objcLinkSuperAndProtocols(bp *ssa.Blueprint, superName string, protocolLists []objcparser.IObjcProtocolNameListContext) {
	if bp == nil {
		return
	}
	if name := strings.TrimSpace(superName); name != "" && name != bp.Name {
		parent := b.objcCreateBlueprint(name, false)
		if parent != nil {
			bp.AddParentBlueprintRelationOnly(parent)
		}
	}
	for _, rawList := range protocolLists {
		list, _ := rawList.(*objcparser.ObjcProtocolNameListContext)
		for _, proto := range b.objcProtoNameList(list) {
			pb := b.GetBluePrint(proto)
			if pb == nil {
				// Unknown system protocols do not need placeholder blueprints;
				// only link protocols that are actually known in this program.
				continue
			}
			bp.AddInterfaceBlueprintRelationOnly(pb)
		}
	}
}

func (b *astbuilder) objcParseDeclarator(base ssa.Type, decl *objcparser.DeclaratorContext) (string, ssa.Type) {
	if base == nil {
		base = ssa.CreateAnyType()
	}
	if decl == nil {
		return "", b.objcResolveType(base)
	}
	name := ""
	if dd := decl.DirectDeclarator(); dd != nil {
		if id := dd.Identifier(0); id != nil {
			name = id.GetText()
		} else if inner := dd.Declarator(); inner != nil {
			if id := inner.DirectDeclarator(); id != nil && id.Identifier(0) != nil {
				name = id.Identifier(0).GetText()
			}
		}
	}
	typ := declaredObjectType(base, decl)
	return name, b.objcResolveType(typ)
}

func (b *astbuilder) objcParseAbstractType(base ssa.Type, abs objcparser.IAbstractDeclaratorContext) ssa.Type {
	if base == nil {
		base = ssa.CreateAnyType()
	}
	if abs == nil {
		return b.objcResolveType(base)
	}
	ctx, ok := abs.(*objcparser.AbstractDeclaratorContext)
	if !ok || ctx == nil {
		return b.objcResolveType(base)
	}
	return b.objcResolveType(b.buildAbstractDeclarator(ctx, base))
}

func (b *astbuilder) objcParseParameter(ast *objcparser.ObjcParameterContext, index int) objcMethodParam {
	p := objcMethodParam{name: fmt.Sprintf("arg%d", index), typ: ssa.CreateAnyType()}
	if ast == nil {
		return p
	}
	if ds := ast.DeclarationSpecifier(); ds != nil {
		p.typ = b.buildDeclarationSpecifier(ds.(*objcparser.DeclarationSpecifierContext))
	}
	if abs := ast.AbstractDeclarator(); abs != nil {
		p.typ = b.objcParseAbstractType(p.typ, abs)
	} else {
		p.typ = b.objcResolveType(p.typ)
	}
	if name := ast.ObjcParameterName(); name != nil && name.Identifier() != nil {
		p.name = name.Identifier().GetText()
	}
	return p
}

func (b *astbuilder) objcParseMethodSelector(ast *objcparser.ObjcMethodSelectorContext) objcMethodSig {
	sig := objcMethodSig{}
	if ast == nil {
		return sig
	}
	if name := ast.ObjcSelectorPartName(); name != nil {
		sig.selector = name.GetText()
		return sig
	}
	var sb strings.Builder
	for i, raw := range ast.AllObjcMethodSelectorPart() {
		part, ok := raw.(*objcparser.ObjcMethodSelectorPartContext)
		if !ok || part == nil {
			continue
		}
		label := ""
		if pn := part.ObjcSelectorPartName(); pn != nil {
			label = pn.GetText()
		}
		if label == "" {
			label = fmt.Sprintf("arg%d", i)
		}
		sb.WriteString(label)
		sb.WriteByte(':')
		var paramCtx *objcparser.ObjcParameterContext
		if p := part.ObjcParameter(); p != nil {
			paramCtx, _ = p.(*objcparser.ObjcParameterContext)
		}
		sig.params = append(sig.params, b.objcParseParameter(paramCtx, i))
	}
	sig.selector = sb.String()
	sig.variadic = ast.ObjcMethodVariadic() != nil
	return sig
}

func (b *astbuilder) objcParseMethodReturn(ast *objcparser.ObjcMethodDeclarationContext, bp *ssa.Blueprint) ssa.Type {
	if ast == nil {
		return ssa.CreateAnyType()
	}
	if rt := ast.ObjcMethodReturnType(); rt != nil {
		name := strings.TrimSpace(rt.TypeName().GetText())
		if name == "instancetype" && bp != nil {
			return bp
		}
		typ := b.buildTypeName(rt.TypeName().(*objcparser.TypeNameContext))
		return b.objcResolveType(typ)
	}
	return ssa.CreateAnyType()
}

func (b *astbuilder) objcRegisterMethod(
	bp *ssa.Blueprint,
	classMethod bool,
	sig objcMethodSig,
	retType ssa.Type,
	body objcparser.ICompoundStatementContext,
) *ssa.Function {
	if bp == nil || sig.selector == "" {
		return nil
	}
	retType = b.objcResolveType(retType)
	paramTypes := make(ssa.Types, 0, len(sig.params)+1)
	if !classMethod {
		paramTypes = append(paramTypes, bp)
	}
	paramTypesResolved := make([]ssa.Type, 0, len(sig.params))
	for _, p := range sig.params {
		t := b.objcResolveType(p.typ)
		paramTypesResolved = append(paramTypesResolved, t)
		paramTypes = append(paramTypes, t)
	}

	var table map[string]*ssa.Function
	prefix := bp.Name + "::"
	if classMethod {
		table = bp.StaticMethod
		prefix = bp.Name + "::+"
	} else {
		table = bp.NormalMethod
	}
	fn := table[sig.selector]
	if fn == nil {
		fullName := prefix + sig.selector
		fn = b.NewFunc(fullName)
		if fn == nil {
			return nil
		}
		fn.SetMethodName(sig.selector)
		fn.SetVerboseName(sig.selector)
		fn.SetType(ssa.NewFunctionType(fullName, paramTypes, retType, sig.variadic))
		fn.SetCurrentReturnType(retType)
		if classMethod {
			bp.RegisterStaticMethodExact(sig.selector, fn, false)
		} else {
			bp.RegisterNormalMethodExact(sig.selector, fn, false)
		}
		b.GetProgram().SetExportValue(fullName, fn)
		if prog := b.GetProgram(); prog != nil && prog.Cache != nil {
			prog.Cache.AddVariable(fullName, fn)
			prog.Cache.AddVariable(sig.selector, fn)
		}
	} else {
		fn.SetType(ssa.NewFunctionType(fn.GetName(), paramTypes, retType, sig.variadic))
		fn.SetCurrentReturnType(retType)
		if fn.IsFinished() {
			// A duplicate definition does not overwrite the first body.
			body = nil
		}
	}
	if body == nil {
		return fn
	}
	capturedBody := ssa.DetachAST(body)
	capturedParams := make([]objcMethodParam, len(sig.params))
	for i, p := range sig.params {
		capturedParams[i] = objcMethodParam{name: p.name, typ: paramTypesResolved[i]}
	}
	store := b.StoreFunctionBuilder()
	fn.AddLazyBuilder(func() {
		switchHandler := b.SwitchFunctionBuilder(store)
		defer switchHandler()
		b.FunctionBuilder = b.PushFunction(fn)
		b.SupportClosure = false
		b.MarkedThisClassBlueprint = bp
		if !classMethod {
			p := b.NewParam("self")
			p.SetType(bp)
		} else {
			// Class methods still expose the receiver as the class object.
			if container := bp.Container(); container != nil {
				v := b.CreateLocalVariable("self")
				b.AssignVariable(v, container)
			}
		}
		for _, p := range capturedParams {
			param := b.NewParam(p.name)
			param.SetType(p.typ)
		}
		// Bind `super` to an unresolved receiver carrying the parent type;
		// message dispatch checks the literal receiver name and uses `self`.
		parent := objcParentBlueprint(bp)
		if parent == nil {
			parent = bp
		}
		superVal := b.EmitUndefined("super")
		if superVal != nil {
			superVal.SetType(parent)
			b.AssignVariable(b.CreateLocalVariable("super"), superVal)
		}
		if cb, ok := capturedBody.(*objcparser.CompoundStatementContext); ok && cb != nil {
			b.buildCompoundStatement(cb, true)
		}
		b.Finish()
		b.FunctionBuilder = b.PopFunction()
	}, false)
	return fn
}

func (b *astbuilder) objcEnsureAccessor(bp *ssa.Blueprint, selector string, retType ssa.Type, params []objcMethodParam, classMethod bool) {
	if bp == nil || selector == "" {
		return
	}
	table := bp.NormalMethod
	if classMethod {
		table = bp.StaticMethod
	}
	if fn := table[selector]; fn != nil && !fn.IsFinished() {
		return
	}
	b.objcRegisterMethod(bp, classMethod, objcMethodSig{selector: selector, params: params}, retType, nil)
}

func (b *astbuilder) objcPropertyNames(decl *objcparser.ObjcPropertyDeclarationContext) (getter, setter string, readonly bool) {
	if decl == nil {
		return "", "", false
	}
	if attrs := decl.ObjcPropertyAttributeList(); attrs != nil {
		if list, ok := attrs.(*objcparser.ObjcPropertyAttributeListContext); ok && list != nil {
			visit := func(raw objcparser.IObjcPropertyAttributeContext) {
				attr, ok := raw.(*objcparser.ObjcPropertyAttributeContext)
				if !ok || attr == nil || attr.ObjcSelectorPartName() == nil {
					return
				}
				name := strings.ToLower(attr.ObjcSelectorPartName().GetText())
				val := attr.ObjcPropertyAttributeValue()
				switch name {
				case "readonly":
					readonly = true
				case "getter":
					if val != nil {
						getter = strings.TrimSpace(val.GetText())
					}
				case "setter":
					if val != nil {
						setter = strings.TrimSpace(val.GetText())
					}
				}
			}
			for items := list.ObjcPropertyAttributeListItems(); items != nil; {
				ctx, ok := items.(*objcparser.ObjcPropertyAttributeListItemsContext)
				if !ok || ctx == nil {
					break
				}
				if attr := ctx.ObjcPropertyAttribute(); attr != nil {
					visit(attr)
				}
				items = ctx.ObjcPropertyAttributeListItems()
			}
		}
	}
	return getter, setter, readonly
}

func objcSetterName(prop string) string {
	if prop == "" {
		return ""
	}
	return "set" + strings.ToUpper(prop[:1]) + prop[1:] + ":"
}

func (b *astbuilder) objcRegisterProperty(bp *ssa.Blueprint, decl *objcparser.ObjcPropertyDeclarationContext) {
	if bp == nil || decl == nil {
		return
	}
	baseType := ssa.CreateAnyType()
	implicitName := ""
	if ds := decl.DeclarationSpecifier(); ds != nil {
		dsCtx := ds.(*objcparser.DeclarationSpecifierContext)
		baseType = b.buildDeclarationSpecifier(dsCtx)
		implicitName = b.objcImplicitDeclaratorName(dsCtx)
	}
	getter, setter, readonly := b.objcPropertyNames(decl)
	registered := false
	if implicitName != "" && decl.InitDeclaratorList() == nil {
		registered = true
		b.objcRegisterField(bp, implicitName, baseType)
		g := getter
		if g == "" {
			g = implicitName
		}
		b.objcEnsureAccessor(bp, g, baseType, nil, false)
		if !readonly {
			s := setter
			if s == "" {
				s = objcSetterName(implicitName)
			}
			b.objcEnsureAccessor(bp, s, ssa.CreateAnyType(), []objcMethodParam{{name: "value", typ: baseType}}, false)
		}
	}
	if list := decl.InitDeclaratorList(); list != nil {
		for _, item := range list.AllInitDeclarator() {
			id, ok := item.(*objcparser.InitDeclaratorContext)
			if !ok || id == nil {
				continue
			}
			declCtx, _ := id.Declarator().(*objcparser.DeclaratorContext)
			name, typ := b.objcParseDeclarator(baseType, declCtx)
			if name == "" {
				continue
			}
			registered = true
			b.objcRegisterField(bp, name, typ)
			// Synthesize accessor prototypes so `[obj name]` and
			// `[obj setName:value]` resolve even without explicit methods.
			g := getter
			if g == "" {
				g = name
			}
			b.objcEnsureAccessor(bp, g, typ, nil, false)
			if !readonly {
				s := setter
				if s == "" {
					s = objcSetterName(name)
				}
				b.objcEnsureAccessor(bp, s, ssa.CreateAnyType(), []objcMethodParam{{name: "value", typ: typ}}, false)
			}
		}
	}
	if !registered {
		// Malformed/partial declarations still preserve a named member if
		// the parser produced a declarator in the declaration specifier.
		text := strings.TrimSpace(decl.GetText())
		log.Debugf("objc property without declarator list: %s", text)
	}
}

func (b *astbuilder) objcRegisterIvarBlock(bp *ssa.Blueprint, block *objcparser.ObjcIvarBlockContext) {
	if bp == nil || block == nil {
		return
	}
	for _, raw := range block.AllObjcIvarDeclaration() {
		decl, ok := raw.(*objcparser.ObjcIvarDeclarationContext)
		if !ok || decl == nil {
			continue
		}
		inner := decl.Declaration()
		if inner == nil {
			continue
		}
		dc, ok := inner.(*objcparser.DeclarationContext)
		if !ok || dc == nil {
			continue
		}
		baseType := ssa.CreateAnyType()
		implicitName := ""
		if ds := dc.DeclarationSpecifier(); ds != nil {
			dsCtx := ds.(*objcparser.DeclarationSpecifierContext)
			baseType = b.buildDeclarationSpecifier(dsCtx)
			implicitName = b.objcImplicitDeclaratorName(dsCtx)
		}
		if implicitName != "" && dc.InitDeclaratorList() == nil {
			b.objcRegisterField(bp, implicitName, baseType)
		}
		if list := dc.InitDeclaratorList(); list != nil {
			for _, it := range list.AllInitDeclarator() {
				item, ok := it.(*objcparser.InitDeclaratorContext)
				if !ok || item == nil {
					continue
				}
				declCtx, _ := item.Declarator().(*objcparser.DeclaratorContext)
				name, typ := b.objcParseDeclarator(baseType, declCtx)
				if name != "" {
					b.objcRegisterField(bp, name, typ)
				}
			}
		}
	}
}

func (b *astbuilder) objcRegisterInterfaceItems(bp *ssa.Blueprint, list objcparser.IObjcInterfaceItemListContext) {
	if bp == nil || list == nil {
		return
	}
	ctx, ok := list.(*objcparser.ObjcInterfaceItemListContext)
	if !ok || ctx == nil {
		return
	}
	for _, raw := range ctx.AllObjcInterfaceItem() {
		item, ok := raw.(*objcparser.ObjcInterfaceItemContext)
		if !ok || item == nil {
			continue
		}
		switch {
		case item.ObjcPropertyDeclaration() != nil:
			if p, ok := item.ObjcPropertyDeclaration().(*objcparser.ObjcPropertyDeclarationContext); ok {
				b.objcRegisterProperty(bp, p)
			}
		case item.ObjcMethodDeclaration() != nil:
			if m, ok := item.ObjcMethodDeclaration().(*objcparser.ObjcMethodDeclarationContext); ok {
				b.objcRegisterMethodDecl(bp, m)
			}
		case item.ObjcSynthesizeDeclaration() != nil:
			if s, ok := item.ObjcSynthesizeDeclaration().(*objcparser.ObjcSynthesizeDeclarationContext); ok {
				b.objcRegisterSynthesize(bp, s)
			}
		}
	}
}

func (b *astbuilder) objcRegisterImplementationItems(bp *ssa.Blueprint, list objcparser.IObjcImplementationItemListContext) {
	if bp == nil || list == nil {
		return
	}
	ctx, ok := list.(*objcparser.ObjcImplementationItemListContext)
	if !ok || ctx == nil {
		return
	}
	for _, raw := range ctx.AllObjcImplementationItem() {
		item, ok := raw.(*objcparser.ObjcImplementationItemContext)
		if !ok || item == nil {
			continue
		}
		switch {
		case item.ObjcPropertyDeclaration() != nil:
			if p, ok := item.ObjcPropertyDeclaration().(*objcparser.ObjcPropertyDeclarationContext); ok {
				b.objcRegisterProperty(bp, p)
			}
		case item.ObjcMethodDeclaration() != nil:
			if m, ok := item.ObjcMethodDeclaration().(*objcparser.ObjcMethodDeclarationContext); ok {
				b.objcRegisterMethodDecl(bp, m)
			}
		case item.ObjcSynthesizeDeclaration() != nil:
			if s, ok := item.ObjcSynthesizeDeclaration().(*objcparser.ObjcSynthesizeDeclarationContext); ok {
				b.objcRegisterSynthesize(bp, s)
			}
		}
	}
}

func (b *astbuilder) objcRegisterMethodDecl(bp *ssa.Blueprint, decl *objcparser.ObjcMethodDeclarationContext) {
	if bp == nil || decl == nil {
		return
	}
	classMethod := decl.Plus() != nil
	retType := b.objcParseMethodReturn(decl, bp)
	sel := decl.ObjcMethodSelector()
	if sel == nil {
		return
	}
	sig := b.objcParseMethodSelector(sel.(*objcparser.ObjcMethodSelectorContext))
	body := decl.CompoundStatement()
	b.objcRegisterMethod(bp, classMethod, sig, retType, body)
}

func (b *astbuilder) objcRegisterSynthesize(bp *ssa.Blueprint, decl *objcparser.ObjcSynthesizeDeclarationContext) {
	if bp == nil || decl == nil {
		return
	}
	list := decl.ObjcSynthesizeList()
	if list == nil {
		return
	}
	ctx, ok := list.(*objcparser.ObjcSynthesizeListContext)
	if !ok || ctx == nil {
		return
	}
	for _, raw := range ctx.AllObjcSynthesizeItem() {
		item, ok := raw.(*objcparser.ObjcSynthesizeItemContext)
		if !ok || item == nil {
			continue
		}
		prop := ""
		ivar := ""
		if id := item.Identifier(0); id != nil {
			prop = id.GetText()
		}
		if id := item.Identifier(1); id != nil {
			ivar = id.GetText()
		}
		if prop == "" {
			continue
		}
		if ivar == "" {
			ivar = "_" + prop
		}
		typ := ssa.Type(ssa.CreateAnyType())
		if member := bp.GetNormalMember(prop); member != nil && member.GetType() != nil {
			typ = member.GetType()
		}
		b.objcRegisterField(bp, ivar, typ)
	}
}

// ---- top-level Objective-C declarations ----

func (b *astbuilder) objcPrebuildInterface(decl *objcparser.ObjcInterfaceDeclarationContext) {
	if decl == nil {
		return
	}
	header, _ := decl.ObjcClassInterfaceHeader().(*objcparser.ObjcClassInterfaceHeaderContext)
	if header == nil {
		return
	}
	className := ""
	if id := header.Identifier(0); id != nil {
		className = id.GetText()
	}
	if className == "" {
		return
	}
	bp := b.objcCreateBlueprint(className, false)
	if bp == nil {
		return
	}
	b.objcLinkHeader(bp, header)
	if ivars, ok := decl.ObjcIvarBlock().(*objcparser.ObjcIvarBlockContext); ok && ivars != nil {
		b.objcRegisterIvarBlock(bp, ivars)
	}
	b.objcRegisterInterfaceItems(bp, decl.ObjcInterfaceItemList())
}

func (b *astbuilder) objcPrebuildImplementation(decl *objcparser.ObjcImplementationDeclarationContext) {
	if decl == nil {
		return
	}
	header, _ := decl.ObjcClassImplementationHeader().(*objcparser.ObjcClassImplementationHeaderContext)
	if header == nil || header.Identifier(0) == nil {
		return
	}
	className := header.Identifier(0).GetText()
	bp := b.objcCreateBlueprint(className, false)
	if bp == nil {
		return
	}
	superName := ""
	if header.Colon() != nil {
		if super := header.Identifier(1); super != nil {
			superName = super.GetText()
		}
	}
	b.objcLinkSuperAndProtocols(bp, superName, header.AllObjcProtocolNameList())
	if ivars, ok := decl.ObjcIvarBlock().(*objcparser.ObjcIvarBlockContext); ok && ivars != nil {
		b.objcRegisterIvarBlock(bp, ivars)
	}
	b.objcRegisterImplementationItems(bp, decl.ObjcImplementationItemList())
}

func (b *astbuilder) objcPrebuildProtocol(decl *objcparser.ObjcProtocolDeclarationContext) {
	if decl == nil {
		return
	}
	// Directive layout: At Identifier("protocol") Identifier(name) ...
	identifiers := decl.AllIdentifier()
	if len(identifiers) < 2 {
		return
	}
	name := strings.TrimSpace(identifiers[1].GetText())
	if name == "" {
		return
	}
	bp := b.objcCreateBlueprint(name, true)
	if bp == nil {
		return
	}
	if protocolList := decl.ObjcProtocolNameList(); protocolList != nil {
		for _, proto := range b.objcProtoNameList(protocolList) {
			if pb := b.GetBluePrint(proto); pb != nil {
				bp.AddParentBlueprintRelationOnly(pb)
			}
		}
	}
	if items := decl.ObjcInterfaceItemList(); items != nil {
		b.objcRegisterInterfaceItems(bp, items)
	}
	// Forward declaration `@protocol A, B;` also carries identifiers after
	// the first name.
	for i := 2; i < len(identifiers); i++ {
		if name := strings.TrimSpace(identifiers[i].GetText()); name != "" {
			b.objcCreateBlueprint(name, true)
		}
	}
}

func (b *astbuilder) objcPrebuildClassForward(decl *objcparser.ObjcClassForwardDeclarationContext) {
	if decl == nil {
		return
	}
	identifiers := decl.AllIdentifier()
	// First identifier is the keyword "class".
	for i := 1; i < len(identifiers); i++ {
		if name := strings.TrimSpace(identifiers[i].GetText()); name != "" {
			b.objcCreateBlueprint(name, false)
		}
	}
}

func (b *astbuilder) objcPrebuildCompatibilityAlias(decl *objcparser.ObjcCompatibilityAliasDeclarationContext) {
	if decl == nil {
		return
	}
	ids := decl.AllIdentifier()
	// At Identifier("compatibility_alias") Alias Real Semi
	if len(ids) < 3 {
		return
	}
	alias := strings.TrimSpace(ids[1].GetText())
	real := strings.TrimSpace(ids[2].GetText())
	if alias == "" || real == "" {
		return
	}
	bp := b.GetBluePrint(real)
	if bp == nil {
		bp = b.objcCreateBlueprint(real, false)
	}
	if bp != nil {
		b.GetProgram().Blueprint.Set(alias, bp)
		b.GetProgram().SetExportType(alias, bp)
	}
}

func (b *astbuilder) prebuildObjCExternalDeclaration(ast *objcparser.ExternalDeclarationContext) bool {
	if ast == nil || ast.ObjcTopLevelDeclaration() == nil {
		return false
	}
	top, ok := ast.ObjcTopLevelDeclaration().(*objcparser.ObjcTopLevelDeclarationContext)
	if !ok || top == nil {
		return false
	}
	switch {
	case top.ObjcInterfaceDeclaration() != nil:
		if d, ok := top.ObjcInterfaceDeclaration().(*objcparser.ObjcInterfaceDeclarationContext); ok {
			b.objcPrebuildInterface(d)
		}
	case top.ObjcImplementationDeclaration() != nil:
		if d, ok := top.ObjcImplementationDeclaration().(*objcparser.ObjcImplementationDeclarationContext); ok {
			b.objcPrebuildImplementation(d)
		}
	case top.ObjcProtocolDeclaration() != nil:
		if d, ok := top.ObjcProtocolDeclaration().(*objcparser.ObjcProtocolDeclarationContext); ok {
			b.objcPrebuildProtocol(d)
		}
	case top.ObjcClassForwardDeclaration() != nil:
		if d, ok := top.ObjcClassForwardDeclaration().(*objcparser.ObjcClassForwardDeclarationContext); ok {
			b.objcPrebuildClassForward(d)
		}
	case top.ObjcCompatibilityAliasDeclaration() != nil:
		if d, ok := top.ObjcCompatibilityAliasDeclaration().(*objcparser.ObjcCompatibilityAliasDeclarationContext); ok {
			b.objcPrebuildCompatibilityAlias(d)
		}
	default:
		return false
	}
	return true
}

// ---- Objective-C expressions ----

func (b *astbuilder) objcStringLiteralValue(ctx *objcparser.ObjcStringLiteralExpressionContext) ssa.Value {
	var sb strings.Builder
	for _, lit := range ctx.AllStringLiteral() {
		text := lit.GetText()
		if len(text) >= 2 && text[0] == '"' && text[len(text)-1] == '"' {
			content := text[1 : len(text)-1]
			// Shared C literal decoder handles escapes. Keep invalid escapes
			// literally rather than dropping the literal.
			if decoded, ok := cliteral.ParseNarrowString(text); ok {
				sb.WriteString(decoded)
			} else {
				sb.WriteString(content)
			}
		} else {
			sb.WriteString(text)
		}
	}
	text := sb.String()
	value := b.EmitConstInst(strings.ReplaceAll(text, "%", "%%"))
	if value != nil {
		b.literals.Record(value, text)
	}
	return value
}

func (b *astbuilder) buildObjcArrayLiteral(ctx *objcparser.ObjcArrayLiteralContext) ssa.Value {
	var elems []ssa.Value
	for _, raw := range ctx.AllExpression() {
		if e, ok := raw.(*objcparser.ExpressionContext); ok && e != nil {
			v, _ := b.buildExpression(e, false)
			if v != nil {
				elems = append(elems, v)
			}
		}
	}
	if len(elems) == 0 {
		return b.CreateObjectWithSlice(nil)
	}
	return b.CreateObjectWithSlice(elems)
}

func (b *astbuilder) buildObjcDictionaryLiteral(ctx *objcparser.ObjcDictionaryLiteralContext) ssa.Value {
	var keys, vals []ssa.Value
	exprs := ctx.AllExpression()
	for i := 0; i+1 < len(exprs); i += 2 {
		kctx, _ := exprs[i].(*objcparser.ExpressionContext)
		vctx, _ := exprs[i+1].(*objcparser.ExpressionContext)
		if kctx == nil || vctx == nil {
			continue
		}
		k, _ := b.buildExpression(kctx, false)
		v, _ := b.buildExpression(vctx, false)
		if k != nil && v != nil {
			keys = append(keys, k)
			vals = append(vals, v)
		}
	}
	if len(keys) == 0 {
		return b.CreateObjectWithMap(nil, nil)
	}
	return b.CreateObjectWithMap(keys, vals)
}

func (b *astbuilder) buildObjcBoxedExpression(ctx *objcparser.ObjcBoxedExpressionContext) ssa.Value {
	if e := ctx.Expression(); e != nil {
		v, _ := b.buildExpression(e.(*objcparser.ExpressionContext), false)
		if v == nil {
			return b.EmitConstInst(0)
		}
		return v
	}
	if c := ctx.Constant(); c != nil {
		text := c.GetText()
		if ctx.Minus() != nil {
			text = "-" + text
		}
		if isCIntLiteral(text) {
			if v, err := parseCInt(text); err == nil {
				return b.EmitConstInst(v)
			}
		}
		if isCFloatLiteral(text) {
			if v, err := parseCFloat(text); err == nil {
				return b.EmitConstInst(v)
			}
		}
		return b.EmitConstInst(text)
	}
	if idc := ctx.Identifier(); idc != nil {
		idText := idc.GetText()
		switch idText {
		case "YES", "true", "TRUE":
			return b.EmitConstInst(true)
		case "NO", "false", "FALSE":
			return b.EmitConstInst(false)
		case "nil", "Nil", "NULL":
			return b.EmitConstInst(nil)
		}
		if v := b.PeekValue(idText); v != nil {
			return v
		}
		return b.EmitUndefined(idText)
	}
	return b.EmitConstInst(0)
}

func (b *astbuilder) objcBlockSignature(ctx *objcparser.ObjcBlockLiteralContext) (ssa.Type, []objcMethodParam) {
	retType := ssa.Type(ssa.CreateAnyType())
	if rt := ctx.ObjcBlockReturnType(); rt != nil {
		if r, ok := rt.(*objcparser.ObjcBlockReturnTypeContext); ok && r != nil {
			base := ssa.Type(ssa.CreateAnyType())
			if ts := r.TypeSpecifier(); ts != nil {
				base = b.buildTypeSpecifier(ts.(*objcparser.TypeSpecifierContext))
			}
			if p := r.Pointer(); p != nil {
				base = declaredPointerType(base, p)
			}
			retType = b.objcResolveType(base)
		}
	}
	var params []objcMethodParam
	if pl := ctx.ObjcBlockParameterList(); pl != nil {
		if list, ok := pl.(*objcparser.ObjcBlockParameterListContext); ok && list != nil {
			if ptl := list.ParameterTypeList(); ptl != nil {
				if ptlCtx, ok := ptl.(*objcparser.ParameterTypeListContext); ok && ptlCtx != nil {
					if plist := ptlCtx.ParameterList(); plist != nil {
						if plCtx, ok := plist.(*objcparser.ParameterListContext); ok && plCtx != nil {
							for i, raw := range plCtx.AllParameterDeclaration() {
								decl, ok := raw.(*objcparser.ParameterDeclarationContext)
								if !ok || decl == nil {
									continue
								}
								base := ssa.Type(ssa.CreateAnyType())
								if ds := decl.DeclarationSpecifier(); ds != nil {
									base = b.buildDeclarationSpecifier(ds.(*objcparser.DeclarationSpecifierContext))
								}
								name := fmt.Sprintf("arg%d", i)
								typ := base
								if d := decl.Declarator(); d != nil {
									if declCtx, ok := d.(*objcparser.DeclaratorContext); ok && declCtx != nil {
										n, t := b.objcParseDeclarator(base, declCtx)
										if n != "" {
											name = n
										}
										typ = t
									}
								} else if a := decl.AbstractDeclarator(); a != nil {
									typ = b.objcParseAbstractType(base, a)
								}
								params = append(params, objcMethodParam{name: name, typ: b.objcResolveType(typ)})
							}
						}
					}
				}
			}
		}
	}
	return b.objcResolveType(retType), params
}

func (b *astbuilder) buildObjcBlockLiteral(ctx *objcparser.ObjcBlockLiteralContext) ssa.Value {
	retType, params := b.objcBlockSignature(ctx)
	previous := b.FunctionBuilder
	if previous == nil {
		return b.EmitConstInstNil()
	}
	prevSupport := previous.SupportClosure
	previous.SupportClosure = true
	fn := previous.NewFunc("")
	previous.SupportClosure = prevSupport
	if fn == nil {
		return b.EmitConstInstNil()
	}
	// Function type includes parameter list and return type for calls.
	paramTypes := make(ssa.Types, 0, len(params))
	for _, p := range params {
		paramTypes = append(paramTypes, p.typ)
	}
	fn.SetType(ssa.NewFunctionType("", paramTypes, retType, false))

	b.FunctionBuilder = previous.PushFunction(fn)
	b.SupportClosure = true
	b.SetForceCapture(true)
	for _, p := range params {
		np := b.NewParam(p.name)
		np.SetType(p.typ)
	}
	if body, ok := ctx.CompoundStatement().(*objcparser.CompoundStatementContext); ok && body != nil {
		b.buildCompoundStatement(body, true)
	}
	b.Finish()
	b.SetForceCapture(false)
	b.FunctionBuilder = b.PopFunction()
	b.FunctionBuilder = previous
	return fn
}

func (b *astbuilder) buildObjcSelectorExpression(ctx *objcparser.ObjcSelectorExpressionContext) ssa.Value {
	name := ""
	if sel := ctx.ObjcSelectorName(); sel != nil {
		if n, ok := sel.(*objcparser.ObjcSelectorNameContext); ok && n != nil {
			var sb strings.Builder
			for _, part := range n.AllObjcSelectorPartName() {
				if part != nil {
					sb.WriteString(part.GetText())
				}
			}
			// Preserve colons count from the selector text.
			colons := strings.Count(n.GetText(), ":")
			if colons > 0 {
				for i := 0; i < colons; i++ {
					sb.WriteByte(':')
				}
			}
			name = sb.String()
		}
	}
	value := b.EmitConstInst(name)
	if value != nil {
		b.literals.Record(value, name)
	}
	return value
}

func (b *astbuilder) buildObjcEncodeExpression(ctx *objcparser.ObjcEncodeExpressionContext) ssa.Value {
	text := ""
	if t := ctx.ObjcEncodeType(); t != nil {
		text = strings.TrimSpace(t.GetText())
	}
	value := b.EmitConstInst(text)
	if value != nil {
		b.literals.Record(value, text)
	}
	return value
}

func (b *astbuilder) buildObjcMessageExpression(ctx *objcparser.ObjcMessageExpressionContext) ssa.Value {
	if ctx == nil {
		return b.EmitConstInst(0)
	}
	var recvCtx *objcparser.ExpressionContext
	if e := ctx.Expression(); e != nil {
		recvCtx, _ = e.(*objcparser.ExpressionContext)
	}
	recvText := ""
	var recvVal ssa.Value
	if recvCtx != nil {
		recvText = strings.TrimSpace(recvCtx.GetText())
		recvVal, _ = b.buildExpression(recvCtx, false)
	} else if cr, ok := ctx.ObjcCastMessageReceiver().(*objcparser.ObjcCastMessageReceiverContext); ok && cr != nil && cr.PostfixExpression() != nil {
		// Casted receiver: `[(id)obj method]` / `[(id)(p) copy]`. Evaluate the
		// postfix operand rather than treating the trailing selector as part of
		// a nested cast expression.
		pf := cr.PostfixExpression().(*objcparser.PostfixExpressionContext)
		recvText = strings.TrimSpace(pf.GetText())
		recvVal, _ = b.buildPostfixExpression(pf, false)
	} else if gr, ok := ctx.ObjcGenericReceiver().(*objcparser.ObjcGenericReceiverContext); ok && gr != nil && gr.Identifier() != nil {
		// Lightweight-generic class receiver: `[NSMutableArray<NSString *> array]`.
		// The type arguments do not alter the runtime class receiver.
		recvText = strings.TrimSpace(gr.Identifier().GetText())
		if bp := b.GetBluePrint(recvText); bp != nil {
			recvVal = bp.Container()
		}
		if recvVal == nil {
			recvVal = b.PeekValue(recvText)
		}
	}

	currentBP := b.MarkedThisClassBlueprint
	var targetBP *ssa.Blueprint
	isClass := false
	isSuper := recvText == "super"

	if isSuper {
		if currentBP != nil {
			targetBP = objcParentBlueprint(currentBP)
			if targetBP == nil {
				targetBP = currentBP
			}
		}
	} else {
		if recvVal != nil {
			if bp, ok := ssa.ToBluePrintType(recvVal.GetType()); ok && bp != nil {
				targetBP = bp
			}
			if targetBP == nil {
				if p, ok := recvVal.GetType().(*ssa.ObjectType); ok && p.Kind == ssa.PointerKind {
					if bp, ok2 := ssa.ToBluePrintType(p.FieldType); ok2 {
						targetBP = bp
					}
				}
			}
		}
		// An unresolved capitalized identifier may still name a declared
		// blueprint even if no value was bound in this scope.
		if targetBP == nil && recvVal == nil {
			if bp := b.GetBluePrint(recvText); bp != nil {
				targetBP = bp
			}
		}
		if targetBP != nil && recvVal != nil {
			if container := targetBP.Container(); container != nil && recvVal.GetId() == container.GetId() {
				isClass = true
			}
		}
	}

	recvArg := recvVal
	if isSuper {
		if selfVal := b.PeekValue("self"); selfVal != nil {
			recvArg = selfVal
		}
	}
	if recvArg == nil {
		recvArg = b.EmitUndefined("receiver")
	}

	msgSelRaw := ctx.ObjcMessageSelector()
	msgSel, _ := msgSelRaw.(*objcparser.ObjcMessageSelectorContext)
	selector := ""
	var explicitArgs ssa.Values
	if msgSel != nil {
		if name := msgSel.ObjcSelectorPartName(); name != nil {
			selector = name.GetText()
		} else {
			var sb strings.Builder
			for _, raw := range msgSel.AllObjcSelectorPart() {
				part, ok := raw.(*objcparser.ObjcSelectorPartContext)
				if !ok || part == nil {
					continue
				}
				label := ""
				if name := part.ObjcSelectorPartName(); name != nil {
					label = name.GetText()
				}
				sb.WriteString(label)
				sb.WriteByte(':')
				if e := part.Expression(); e != nil {
					if v, _ := b.buildExpression(e.(*objcparser.ExpressionContext), false); v != nil {
						explicitArgs = append(explicitArgs, v)
					} else {
						explicitArgs = append(explicitArgs, b.EmitConstInst(0))
					}
				}
			}
			selector = sb.String()
		}
		if vlist := msgSel.ObjcVarargList(); vlist != nil {
			if vl, ok := vlist.(*objcparser.ObjcVarargListContext); ok && vl != nil {
				for _, raw := range vl.AllExpression() {
					if e, ok := raw.(*objcparser.ExpressionContext); ok && e != nil {
						if v, _ := b.buildExpression(e, false); v != nil {
							explicitArgs = append(explicitArgs, v)
						}
					}
				}
			}
		}
	}
	if selector == "" {
		selector = "unknownSelector"
	}

	var fn *ssa.Function
	resolvedStatic := false
	if targetBP != nil {
		if isClass {
			if v := targetBP.GetStaticMethod(selector); v != nil {
				if f, ok := ssa.ToFunction(v); ok {
					fn = f
					resolvedStatic = true
				}
			}
		}
		if fn == nil && !isClass {
			if v := targetBP.GetNormalMethod(selector); v != nil {
				if f, ok := ssa.ToFunction(v); ok {
					fn = f
				}
			}
		}
		// A class-method receiver can still find a category-like instance
		// method only when explicitly declared on the class; avoid calling
		// instance selectors on a class container as a fallback.
		if fn == nil && isClass && targetBP != nil {
			if v := targetBP.GetNormalMethod(selector); v != nil && selector == "class" {
				if f, ok := ssa.ToFunction(v); ok {
					fn = f
					resolvedStatic = true
				}
			}
		}
	}
	// Super sends always resolve as instance methods on the superclass.
	if isSuper && fn == nil && targetBP != nil {
		if v := targetBP.GetNormalMethod(selector); v != nil {
			if f, ok := ssa.ToFunction(v); ok {
				fn = f
				resolvedStatic = false
			}
		}
	}

	var callee ssa.Value
	callArgs := explicitArgs
	if fn != nil {
		callee = fn
		if !resolvedStatic {
			callArgs = append(ssa.Values{recvArg}, explicitArgs...)
		} else {
			callArgs = append(ssa.Values{}, explicitArgs...)
		}
	} else {
		callee = b.EmitUndefined(selector)
		if targetBP != nil && isClass {
			callArgs = append(ssa.Values{}, explicitArgs...)
		} else {
			callArgs = append(ssa.Values{recvArg}, explicitArgs...)
		}
	}
	if callee == nil {
		callee = b.EmitUndefined(selector)
	}
	call := b.EmitCall(b.NewCall(callee, callArgs))
	if call == nil {
		return b.EmitUndefined(selector)
	}
	// Calls through a placeholder/missing prototype still need useful result
	// types for Objective-C construction idioms and fluent receivers.
	if fn == nil {
		var ret ssa.Type = ssa.CreateAnyType()
		recvType := ssa.Type(nil)
		if recvVal != nil {
			recvType = b.objcResolveType(recvVal.GetType())
		}
		switch {
		case selector == "alloc" || selector == "new" || strings.HasPrefix(selector, "new") ||
			selector == "copy" || selector == "mutableCopy":
			if targetBP != nil {
				ret = targetBP
			} else if recvType != nil {
				ret = recvType
			}
		case strings.HasPrefix(selector, "init") || selector == "self" ||
			selector == "retain" || selector == "autorelease":
			if recvType != nil {
				ret = recvType
			} else if targetBP != nil {
				ret = targetBP
			}
		case selector == "class":
			if targetBP != nil {
				ret = targetBP
			}
		}
		if ret != nil {
			call.SetType(ret)
		}
	} else if ft, ok := ssa.ToFunctionType(fn.GetType()); ok && ft != nil {
		ret := ft.ReturnType
		if ret == nil || ret.GetTypeKind() == ssa.AnyTypeKind {
			if strings.HasPrefix(selector, "init") || selector == "self" || selector == "retain" || selector == "autorelease" {
				recvType := recvArg.GetType()
				if recvType == nil && recvVal != nil {
					recvType = recvVal.GetType()
				}
				if recvType != nil {
					call.SetType(b.objcResolveType(recvType))
				}
			}
		}
	}
	return call
}

func (b *astbuilder) buildObjcTryStatement(ctx *objcparser.ObjcTryStatementContext) {
	if ctx == nil {
		return
	}
	if body, ok := ctx.CompoundStatement().(*objcparser.CompoundStatementContext); ok && body != nil {
		b.buildCompoundStatement(body, true)
	}
	// Objective-C exception edges are represented as sequential reachable
	// handlers; this preserves symbols and dataflow without inventing CFG
	// edges that would misclassify normal fallthrough.
	for _, raw := range ctx.AllObjcCatchClause() {
		catchCtx, ok := raw.(*objcparser.ObjcCatchClauseContext)
		if !ok || catchCtx == nil {
			continue
		}
		if pd := catchCtx.ParameterDeclaration(); pd != nil {
			if decl, ok := pd.(*objcparser.ParameterDeclarationContext); ok && decl != nil {
				base := ssa.Type(ssa.CreateAnyType())
				if ds := decl.DeclarationSpecifier(); ds != nil {
					base = b.buildDeclarationSpecifier(ds.(*objcparser.DeclarationSpecifierContext))
				}
				name := ""
				typ := base
				if d := decl.Declarator(); d != nil {
					if dc, ok := d.(*objcparser.DeclaratorContext); ok && dc != nil {
						name, typ = b.objcParseDeclarator(base, dc)
					}
				} else if a := decl.AbstractDeclarator(); a != nil {
					typ = b.objcParseAbstractType(base, a)
				}
				if name != "" && name != "_" {
					val := b.EmitUndefined(name)
					if val != nil {
						val.SetType(b.objcResolveType(typ))
						b.AssignVariable(b.CreateLocalVariable(name), val)
					}
				}
			}
		}
		if body, ok := catchCtx.CompoundStatement().(*objcparser.CompoundStatementContext); ok && body != nil {
			b.buildCompoundStatement(body, true)
		}
	}
	if fin := ctx.ObjcFinallyClause(); fin != nil {
		if fc, ok := fin.(*objcparser.ObjcFinallyClauseContext); ok && fc != nil {
			if body, ok := fc.CompoundStatement().(*objcparser.CompoundStatementContext); ok && body != nil {
				b.buildCompoundStatement(body, true)
			}
		}
	}
}

func (b *astbuilder) buildObjcThrowStatement(ctx *objcparser.ObjcThrowStatementContext) {
	if ctx == nil {
		return
	}
	var args ssa.Values
	if e := ctx.Expression(); e != nil {
		if v, _ := b.buildExpression(e.(*objcparser.ExpressionContext), false); v != nil {
			args = append(args, v)
		}
	}
	callee := b.EmitUndefined("objc_throw")
	if callee != nil {
		b.EmitCall(b.NewCall(callee, args))
	}
}

func (b *astbuilder) buildObjcSynchronizedStatement(ctx *objcparser.ObjcSynchronizedStatementContext) {
	if ctx == nil {
		return
	}
	if e := ctx.Expression(); e != nil {
		if v, _ := b.buildExpression(e.(*objcparser.ExpressionContext), false); v != nil {
			callee := b.EmitUndefined("objc_sync_enter")
			if callee != nil {
				b.EmitCall(b.NewCall(callee, ssa.Values{v}))
			}
		}
	}
	if body, ok := ctx.CompoundStatement().(*objcparser.CompoundStatementContext); ok && body != nil {
		b.buildCompoundStatement(body, true)
	}
}

func (b *astbuilder) buildObjcAutoreleasepoolStatement(ctx *objcparser.ObjcAutoreleasepoolStatementContext) {
	if ctx == nil {
		return
	}
	if body, ok := ctx.CompoundStatement().(*objcparser.CompoundStatementContext); ok && body != nil {
		b.buildCompoundStatement(body, true)
	}
}

func (b *astbuilder) buildObjcProtocolExpression(ctx *objcparser.ObjcProtocolExpressionContext) ssa.Value {
	if ctx == nil {
		return b.EmitUndefined("@protocol")
	}
	name := ctx.GetText()
	if ids := ctx.AllIdentifier(); len(ids) > 0 {
		name = ids[len(ids)-1].GetText()
	}
	if v := b.PeekValue(name); v != nil {
		return v
	}
	return b.EmitUndefined(name)
}

// GNU Objective-C `@defs(Class)` expands the class instance layout into the
// enclosing struct.  `isa` starts the layout, followed by inherited and own
// ivars.  The SSA model keeps fields by name, so ordering is deterministic
// but does not change name-based member resolution.
func (b *astbuilder) buildObjcDefsDeclaration(ast *objcparser.StructDeclarationContext, structTyp *ssa.ObjectType) bool {
	if ast == nil || ast.At() == nil {
		return false
	}
	if structTyp == nil {
		return true
	}
	tn, _ := ast.TypeName().(*objcparser.TypeNameContext)
	if tn == nil {
		return true
	}
	className := strings.TrimSpace(tn.GetText())
	className = strings.TrimPrefix(className, "::")
	if i := strings.LastIndex(className, "::"); i >= 0 {
		className = className[i+2:]
	}
	if className == "" {
		return true
	}
	bp := b.GetBluePrint(className)
	if bp == nil {
		if typ := b.buildTypeName(tn); typ != nil {
			if candidate, ok := ssa.ToBluePrintType(typ); ok {
				bp = candidate
			}
		}
	}
	if bp == nil {
		return true
	}

	// Collect the inheritance chain root-first without following cycles.
	var chain []*ssa.Blueprint
	seen := make(map[*ssa.Blueprint]bool)
	var visit func(*ssa.Blueprint)
	visit = func(cur *ssa.Blueprint) {
		if cur == nil || seen[cur] {
			return
		}
		seen[cur] = true
		for _, parent := range cur.ParentBlueprints {
			visit(parent)
		}
		chain = append(chain, cur)
	}
	visit(bp)

	added := make(map[string]bool)
	add := func(name string, typ ssa.Type) {
		if name == "" || added[name] {
			return
		}
		if typ == nil {
			typ = ssa.CreateAnyType()
		}
		added[name] = true
		structTyp.AddField(b.emitMemberKey(name), typ)
	}
	add("isa", ssa.CreateAnyType())
	for _, cur := range chain {
		var names []string
		cur.NormalMember.ForEach(func(name string, values []ssa.Value) bool {
			if len(values) > 0 && !utils.IsNil(values[len(values)-1]) {
				if _, isFunc := ssa.ToFunction(values[len(values)-1]); !isFunc {
					names = append(names, name)
				}
			}
			return true
		})
		sort.Strings(names)
		for _, name := range names {
			member := cur.GetNormalMember(name)
			if member == nil {
				continue
			}
			add(name, member.GetType())
		}
	}
	return true
}

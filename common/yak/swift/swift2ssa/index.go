package swift2ssa

import (
	"fmt"
	"strings"

	"github.com/yaklang/antlr/v4"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa"
	swiftparser "github.com/yaklang/yaklang/common/yak/swift/parser"
)

// PreHandlerProject indexes top-level and member declarations so calls across
// files can resolve function and type objects before their bodies are built.
func (s *SSABuilder) PreHandlerProject(_ fi.FileSystem, raw ssa.FrontAST, fb *ssa.FunctionBuilder, editor *memedit.MemEditor) error {
	ast, ok := raw.(swiftparser.ISwiftFileContext)
	if !ok || ast == nil || fb == nil {
		return nil
	}
	s.indexSwiftFile(ast, fb, editor)
	return nil
}

func (s *SSABuilder) indexSwiftFile(ast swiftparser.ISwiftFileContext, fb *ssa.FunctionBuilder, editor *memedit.MemEditor) map[int]*declaration {
	if fb == nil || ast == nil {
		return nil
	}
	syms := getProjectSymbols(fb)
	path := ""
	if editor != nil {
		path = editor.GetUrl()
	} else if ed := fb.GetEditor(); ed != nil {
		path = ed.GetUrl()
	}
	syms.lock()
	defer syms.unlock()
	if defs, ok := syms.files[path]; ok {
		return defs
	}
	defs := make(map[int]*declaration)
	syms.files[path] = defs

	prevEditor := fb.GetEditor()
	if editor != nil {
		fb.SetEditor(editor)
	}
	defer fb.SetEditor(prevEditor)

	idx := newSwiftBuilder(fb, syms, path, defs)
	idx.project = s
	idx.symbolLocked = true
	for _, item := range ast.AllBlockItem() {
		idx.indexBlockItem(item)
	}
	return defs
}

func (idx *swiftBuilder) indexBlockItem(raw swiftparser.IBlockItemContext) {
	item, ok := raw.(*swiftparser.BlockItemContext)
	if !ok || item == nil {
		return
	}
	if d := item.Declaration(); d != nil {
		idx.indexDeclarationWithOwner(d, nil)
	}
}

func startOffset(ctx antlr.Tree) int {
	if prc, ok := ctx.(antlr.ParserRuleContext); ok && prc != nil && prc.GetStart() != nil {
		return prc.GetStart().GetStart()
	}
	return -1
}

func hasStaticModifier(d swiftparser.IDeclarationContext) bool {
	decl, ok := d.(*swiftparser.DeclarationContext)
	if !ok || decl == nil || decl.DeclarationModifiers() == nil {
		return false
	}
	for _, part := range strings.Fields(decl.DeclarationModifiers().GetText()) {
		if part == "static" || part == "class" {
			return true
		}
	}
	text := decl.DeclarationModifiers().GetText()
	return strings.Contains(text, "static") || strings.Contains(text, "class")
}

func (idx *swiftBuilder) indexDeclarationWithOwner(raw swiftparser.IDeclarationContext, owner *declaration) {
	decl, ok := raw.(*swiftparser.DeclarationContext)
	if !ok || decl == nil || decl.DeclarationCore() == nil {
		return
	}
	static := hasStaticModifier(decl)
	core := declarationCoreChild(decl.DeclarationCore())
	switch c := core.(type) {
	case *swiftparser.ClassDeclarationContext:
		if owner == nil {
			idx.indexNamedType(c, false, false)
		}
	case *swiftparser.StructDeclarationContext:
		if owner == nil {
			idx.indexNamedType(c, false, false)
		}
	case *swiftparser.ProtocolDeclarationContext:
		if owner == nil {
			idx.indexNamedType(c, true, false)
		}
	case *swiftparser.ActorDeclarationContext:
		if owner == nil {
			idx.indexNamedType(c, false, false)
		}
	case *swiftparser.EnumDeclarationContext:
		if owner == nil {
			idx.indexEnum(c)
		}
	case *swiftparser.ExtensionDeclarationContext:
		if owner == nil {
			idx.indexExtension(c)
		}
	case *swiftparser.FunctionDeclarationContext:
		idx.declareFunction(c.FunctionName(), c.ParameterClause(), c.Type_(), c.FunctionBody(), c, owner, static)
	case *swiftparser.ClassFunctionDeclarationContext:
		idx.declareFunction(c.FunctionName(), c.ParameterClause(), c.Type_(), c.FunctionBody(), c, owner, true)
	case *swiftparser.InitializerDeclarationContext:
		if owner != nil {
			idx.declareInitializer(c, owner)
		}
	case *swiftparser.DeinitializerDeclarationContext:
		if owner != nil {
			idx.declareSpecialMethod(c, owner, "deinit", declSubscript, nil, nil)
		}
	case *swiftparser.SubscriptDeclarationContext:
		if owner != nil {
			idx.declareSpecialMethod(c, owner, "subscript", declSubscript, c.ParameterClause(), c.Type_())
		}
	case *swiftparser.VariableDeclarationContext:
		if owner != nil {
			idx.indexProperty(c, owner, static)
		}
	case *swiftparser.ClassVariableDeclarationContext:
		if owner != nil && c.VariableDeclaration() != nil {
			if vd, ok := c.VariableDeclaration().(*swiftparser.VariableDeclarationContext); ok {
				idx.indexProperty(vd, owner, true)
			}
		}
	case *swiftparser.TypealiasDeclarationContext:
		idx.indexTypealias(c)
	}
}

func (idx *swiftBuilder) indexTypealias(c *swiftparser.TypealiasDeclarationContext) {
	if c == nil || c.Identifier() == nil || c.Type_() == nil {
		return
	}
	name := canonicalTypeName(c.Identifier().GetText())
	if name == "" {
		return
	}
	if idx.symbols.aliases[name] == "" {
		idx.symbols.aliases[name] = c.Type_().GetText()
	}
}

func (idx *swiftBuilder) typeParents(clause swiftparser.IInheritanceClauseContext) []string {
	ic, ok := clause.(*swiftparser.InheritanceClauseContext)
	if !ok || ic == nil {
		return nil
	}
	out := make([]string, 0, len(ic.AllType_()))
	for _, t := range ic.AllType_() {
		if t == nil {
			continue
		}
		name := canonicalTypeName(t.GetText())
		if name != "" {
			out = append(out, name)
		}
	}
	return out
}

func (idx *swiftBuilder) indexNamedType(c antlr.ParserRuleContext, protocol bool, provisional bool) *declaration {
	name := ""
	start := startOffset(c)
	var parents []string
	var mb swiftparser.IMemberBlockContext
	switch t := c.(type) {
	case *swiftparser.ClassDeclarationContext:
		if t.Identifier() != nil {
			name = t.Identifier().GetText()
		}
		parents = idx.typeParents(t.InheritanceClause())
		mb = t.MemberBlock()
	case *swiftparser.StructDeclarationContext:
		if t.Identifier() != nil {
			name = t.Identifier().GetText()
		}
		parents = idx.typeParents(t.InheritanceClause())
		mb = t.MemberBlock()
	case *swiftparser.ProtocolDeclarationContext:
		if t.Identifier() != nil {
			name = t.Identifier().GetText()
		}
		parents = idx.typeParents(t.InheritanceClause())
		mb = t.MemberBlock()
	case *swiftparser.ActorDeclarationContext:
		if t.Identifier() != nil {
			name = t.Identifier().GetText()
		}
		parents = idx.typeParents(t.InheritanceClause())
		mb = t.MemberBlock()
	default:
		return nil
	}
	if name == "" {
		return nil
	}
	key := canonicalTypeName(name)
	td := idx.symbols.types[key]
	if td == nil {
		td = &declaration{
			start:      start,
			name:       name,
			file:       idx.path,
			kind:       declType,
			methods:    make(map[string][]*declaration),
			fieldMap:   make(map[string]*swiftField),
			enumValues: make(map[string]ssa.Value),
		}
		restore := idx.withRange(c)
		if protocol {
			td.bp = idx.CreateInterface(name)
		} else {
			td.bp = idx.CreateBlueprint(name)
		}
		restore()
		idx.symbols.types[key] = td
		if td.bp != nil {
			idx.symbols.rememberType(td)
			if protocol {
				td.bp.SetKind(ssa.BlueprintInterface)
			} else {
				td.bp.SetKind(ssa.BlueprintClass)
			}
			idx.GetProgram().SetExportType(name, td.bp)
			if v := idx.ReadValue(name); v != nil {
				idx.GetProgram().SetExportValue(name, v)
			}
		}
	} else {
		td.provisional = false
		if td.bp != nil {
			idx.symbols.rememberType(td)
			if protocol {
				td.bp.SetKind(ssa.BlueprintInterface)
			} else if td.bp.Kind == ssa.BlueprintNone {
				td.bp.SetKind(ssa.BlueprintClass)
			}
		}
	}
	td.provisional = provisional
	if len(parents) > 0 {
		td.parents = append([]string(nil), parents...)
	}
	idx.defs[start] = td
	if mb != nil {
		for _, raw := range mb.AllMemberDeclaration() {
			idx.indexMemberDeclaration(raw, td)
		}
	}
	return td
}

func (idx *swiftBuilder) ensurePlaceholderType(name string, at antlr.Tree) *declaration {
	key := canonicalTypeName(name)
	if d := idx.symbols.types[key]; d != nil {
		return d
	}
	d := &declaration{
		start:       startOffset(at),
		name:        key,
		file:        idx.path,
		kind:        declType,
		provisional: true,
		methods:     make(map[string][]*declaration),
		fieldMap:    make(map[string]*swiftField),
		enumValues:  make(map[string]ssa.Value),
	}
	restore := idx.withRange(at)
	d.bp = idx.CreateBlueprint(key)
	restore()
	idx.symbols.types[key] = d
	if d.bp != nil {
		idx.symbols.rememberType(d)
		d.bp.SetKind(ssa.BlueprintClass)
		idx.GetProgram().SetExportType(name, d.bp)
		if v := idx.ReadValue(name); v != nil {
			idx.GetProgram().SetExportValue(name, v)
		}
	}
	return d
}

func (idx *swiftBuilder) indexEnum(c *swiftparser.EnumDeclarationContext) *declaration {
	if c == nil || c.Identifier() == nil {
		return nil
	}
	name := c.Identifier().GetText()
	start := startOffset(c)
	key := canonicalTypeName(name)
	td := idx.symbols.types[key]
	if td == nil {
		td = &declaration{
			start:      start,
			name:       name,
			file:       idx.path,
			kind:       declType,
			methods:    make(map[string][]*declaration),
			fieldMap:   make(map[string]*swiftField),
			enumValues: make(map[string]ssa.Value),
		}
		restore := idx.withRange(c)
		td.bp = idx.CreateBlueprint(name)
		restore()
		idx.symbols.types[key] = td
		idx.symbols.rememberType(td)
		if td.bp != nil {
			td.bp.SetKind(ssa.BlueprintClass)
			idx.GetProgram().SetExportType(name, td.bp)
			if v := idx.ReadValue(name); v != nil {
				idx.GetProgram().SetExportValue(name, v)
			}
		}
	}
	td.provisional = false
	for _, p := range idx.typeParents(c.InheritanceClause()) {
		td.parents = append(td.parents, p)
	}
	idx.defs[start] = td
	body := c.EnumBody()
	if body == nil {
		return td
	}
	for _, rawEntry := range body.AllEnumEntry() {
		entry, ok := rawEntry.(*swiftparser.EnumEntryContext)
		if !ok || entry == nil {
			continue
		}
		if ec := entry.EnumCaseDeclaration(); ec != nil {
			ecc, ok := ec.(*swiftparser.EnumCaseDeclarationContext)
			if !ok || ecc == nil {
				continue
			}
			for _, rawElem := range ecc.AllEnumCaseElement() {
				elem, ok := rawElem.(*swiftparser.EnumCaseElementContext)
				if !ok || elem == nil || elem.Identifier() == nil {
					continue
				}
				caseName := elem.Identifier().GetText()
				if caseName == "" {
					continue
				}
				val := idx.EmitConstInst(caseName)
				td.enumValues[caseName] = val
				if td.bp != nil {
					td.bp.RegisterStaticMember(caseName, val, false)
				}
			}
		}
		if md := entry.MemberDeclaration(); md != nil {
			idx.indexMemberDeclaration(md, td)
		}
	}
	return td
}

func (idx *swiftBuilder) indexExtension(c *swiftparser.ExtensionDeclarationContext) *declaration {
	if c == nil || c.Type_() == nil {
		return nil
	}
	target := canonicalTypeName(c.Type_().GetText())
	if target == "" {
		return nil
	}
	td := idx.symbols.types[target]
	if td == nil {
		td = idx.ensurePlaceholderType(target, c)
	}
	start := startOffset(c)
	ext := &declaration{
		start:      start,
		name:       target,
		file:       idx.path,
		kind:       declType,
		owner:      td,
		bp:         td.bp,
		targetName: target,
	}
	idx.defs[start] = ext
	if mb := c.MemberBlock(); mb != nil {
		for _, raw := range mb.AllMemberDeclaration() {
			idx.indexMemberDeclaration(raw, td)
		}
	}
	return ext
}

func (idx *swiftBuilder) indexMemberDeclaration(raw swiftparser.IMemberDeclarationContext, owner *declaration) {
	if owner == nil {
		return
	}
	md, ok := raw.(*swiftparser.MemberDeclarationContext)
	if !ok || md == nil {
		return
	}
	if decl := md.Declaration(); decl != nil {
		idx.indexDeclarationWithOwner(decl, owner)
	}
}

func (idx *swiftBuilder) declareFunction(
	nameCtx swiftparser.IFunctionNameContext,
	paramsCtx swiftparser.IParameterClauseContext,
	retCtx swiftparser.ITypeContext,
	bodyCtx swiftparser.IFunctionBodyContext,
	at antlr.ParserRuleContext,
	owner *declaration,
	static bool,
) *declaration {
	if at == nil {
		return nil
	}
	start := startOffset(at)
	if start >= 0 {
		if old := idx.defs[start]; old != nil && old.fn != nil {
			return old
		}
	}
	name := ""
	if nameCtx != nil {
		name = nameCtx.GetText()
	}
	if name == "" {
		name = "anonymous"
	}
	var params []swiftParam
	var ret ssa.Type = ssa.CreateAnyType()
	if paramsCtx != nil {
		params = idx.parseParameterClause(paramsCtx)
	}
	retText := ""
	if retCtx != nil {
		retText = retCtx.GetText()
		ret = idx.resolveTypeText(retText)
	}
	paramTypes := make([]ssa.Type, 0, len(params)+1)
	if owner != nil && !static && owner.bp != nil {
		paramTypes = append(paramTypes, owner.bp)
	}
	for _, p := range params {
		if p.typ == nil {
			paramTypes = append(paramTypes, ssa.CreateAnyType())
		} else {
			paramTypes = append(paramTypes, p.typ)
		}
	}
	restore := idx.withRange(at)
	fn := idx.NewFunc(name)
	restore()
	if fn == nil {
		return nil
	}
	fn.SetType(ssa.NewFunctionType(name, paramTypes, ret, false))
	decl := &declaration{
		start:       start,
		name:        name,
		file:        idx.path,
		fn:          fn,
		owner:       owner,
		static:      static,
		params:      params,
		retType:     ret,
		retTypeText: retText,
		hasBody:     bodyCtx != nil,
	}
	if owner != nil {
		decl.kind = declMethod
		if owner.bp != nil {
			if static {
				owner.bp.RegisterStaticMethodExact(name, fn, false)
			} else {
				owner.bp.RegisterNormalMethodExact(name, fn, false)
			}
		}
		owner.addMethod(name, decl)
	} else {
		decl.kind = declFunction
		idx.symbols.funcs[name] = append(idx.symbols.funcs[name], decl)
		idx.publishGlobal(name, fn)
	}
	if start >= 0 {
		idx.defs[start] = decl
	}
	idx.symbols.rememberFunction(decl)
	return decl
}

func (idx *swiftBuilder) declareSpecialMethod(at antlr.ParserRuleContext, owner *declaration, name string, kind declKind, paramsCtx swiftparser.IParameterClauseContext, retCtx swiftparser.ITypeContext) *declaration {
	if at == nil || owner == nil {
		return nil
	}
	start := startOffset(at)
	if start >= 0 {
		if old := idx.defs[start]; old != nil && old.fn != nil {
			return old
		}
	}
	var params []swiftParam
	if paramsCtx != nil {
		params = idx.parseParameterClause(paramsCtx)
	}
	ret := ssa.CreateAnyType()
	retText := ""
	if retCtx != nil {
		retText = retCtx.GetText()
		ret = idx.resolveTypeText(retText)
	}
	paramTypes := make([]ssa.Type, 0, len(params)+1)
	if owner.bp != nil {
		paramTypes = append(paramTypes, owner.bp)
	}
	for _, p := range params {
		if p.typ == nil {
			paramTypes = append(paramTypes, ssa.CreateAnyType())
		} else {
			paramTypes = append(paramTypes, p.typ)
		}
	}
	restore := idx.withRange(at)
	fn := idx.NewFunc(name)
	restore()
	if fn == nil {
		return nil
	}
	fn.SetType(ssa.NewFunctionType(name, paramTypes, ret, false))
	decl := &declaration{start: start, name: name, file: idx.path, kind: kind, fn: fn, owner: owner, params: params, retType: ret, retTypeText: retText, hasBody: true}
	if start >= 0 {
		idx.defs[start] = decl
	}
	if owner != nil && owner.bp != nil {
		owner.addMethod(name, decl)
		owner.bp.RegisterNormalMethodExact(name, fn, false)
	}
	idx.symbols.rememberFunction(decl)
	return decl
}

func (idx *swiftBuilder) declareInitializer(c *swiftparser.InitializerDeclarationContext, owner *declaration) *declaration {
	if c == nil || owner == nil {
		return nil
	}
	start := startOffset(c)
	if start >= 0 {
		if old := idx.defs[start]; old != nil && old.fn != nil {
			return old
		}
	}
	params := idx.parseParameterClause(c.ParameterClause())
	name := owner.name + ".init"
	paramTypes := make([]ssa.Type, 0, len(params)+1)
	if owner.bp != nil {
		paramTypes = append(paramTypes, owner.bp)
	}
	for _, p := range params {
		if p.typ == nil {
			paramTypes = append(paramTypes, ssa.CreateAnyType())
		} else {
			paramTypes = append(paramTypes, p.typ)
		}
	}
	restore := idx.withRange(c)
	fn := idx.NewFunc(name)
	restore()
	if fn == nil {
		return nil
	}
	fn.SetType(ssa.NewFunctionType(name, paramTypes, owner.bp, false))
	decl := &declaration{start: start, name: name, file: idx.path, kind: declInit, fn: fn, owner: owner, params: params, retType: owner.bp, hasBody: c.CodeBlock() != nil}
	if start >= 0 {
		idx.defs[start] = decl
	}
	owner.inits = append(owner.inits, decl)
	idx.symbols.rememberFunction(decl)
	return decl
}

func (idx *swiftBuilder) parseParameterClause(raw swiftparser.IParameterClauseContext) []swiftParam {
	pc, ok := raw.(*swiftparser.ParameterClauseContext)
	if !ok || pc == nil || pc.ParameterList() == nil {
		return nil
	}
	pl, ok := pc.ParameterList().(*swiftparser.ParameterListContext)
	if !ok || pl == nil {
		return nil
	}
	out := make([]swiftParam, 0, len(pl.AllParameter()))
	for i, rawParam := range pl.AllParameter() {
		p, ok := rawParam.(*swiftparser.ParameterContext)
		if !ok || p == nil {
			continue
		}
		label, internal := parameterNames(p.AllParameterName())
		if internal == "" {
			internal = fmt.Sprintf("param%d", i)
		}
		typ := ssa.CreateAnyType()
		typeText := ""
		if p.Type_() != nil {
			typeText = p.Type_().GetText()
			typ = idx.resolveTypeText(typeText)
		}
		param := swiftParam{name: internal, label: label, typ: typ, typeText: typeText, variadic: p.DOTDOTDOT() != nil}
		if p.Expression() != nil {
			param.defaultText = p.Expression().GetText()
			param.hasDefault = true
		}
		out = append(out, param)
	}
	return out
}

func parameterNames(names []swiftparser.IParameterNameContext) (label, internal string) {
	if len(names) == 0 {
		return "", ""
	}
	texts := make([]string, 0, len(names))
	for _, raw := range names {
		if raw == nil {
			continue
		}
		texts = append(texts, strings.TrimSpace(raw.GetText()))
	}
	if len(texts) == 0 {
		return "", ""
	}
	if len(texts) == 1 {
		internal = strings.Trim(texts[0], "`")
		if internal == "_" {
			internal = ""
		}
		return texts[0], internal
	}
	label = strings.Trim(texts[0], "`")
	if label == "_" {
		label = ""
	}
	internal = strings.Trim(texts[1], "`")
	if internal == "_" {
		internal = ""
	}
	return label, internal
}

func patternName(raw swiftparser.IPatternContext) string {
	p, ok := raw.(*swiftparser.PatternContext)
	if !ok || p == nil || p.PrimaryPattern() == nil {
		return ""
	}
	primary, ok := p.PrimaryPattern().(*swiftparser.PrimaryPatternContext)
	if !ok || primary == nil {
		return ""
	}
	if pi := primary.PatternIdentifier(); pi != nil {
		if pic, ok := pi.(*swiftparser.PatternIdentifierContext); ok && pic != nil && len(pic.AllIdentifier()) > 0 {
			return pic.Identifier(0).GetText()
		}
	}
	return ""
}

func (idx *swiftBuilder) indexProperty(vd *swiftparser.VariableDeclarationContext, owner *declaration, static bool) {
	if vd == nil || owner == nil {
		return
	}
	body := vd.PropertyBody()
	for _, rawPattern := range vd.AllVariablePattern() {
		vp, ok := rawPattern.(*swiftparser.VariablePatternContext)
		if !ok || vp == nil {
			continue
		}
		name := patternName(vp.Pattern())
		if name == "" || name == "_" {
			continue
		}
		typ := ssa.CreateAnyType()
		typeText := ""
		if vp.TypeAnnotation() != nil {
			if ta, ok := vp.TypeAnnotation().(*swiftparser.TypeAnnotationContext); ok && ta != nil && ta.Type_() != nil {
				typeText = ta.Type_().GetText()
				typ = idx.resolveTypeText(typeText)
			}
		}
		f := &swiftField{name: name, typ: typ, typeText: typeText, static: static, declStart: startOffset(vp), computed: body != nil}
		owner.addField(f)
		if body != nil {
			// Computed property getter/setter methods. The accessor kind and body
			// are resolved during the type build because they share the owner.
			getterName := name
			getter := idx.declarePropertyAccessor(getterName, owner, vp, static)
			f.getter = getter
			if propertyHasSetter(body) {
				setter := idx.declarePropertyAccessor("set_"+name, owner, vp, static)
				f.setter = setter
			}
		} else {
			restore := idx.withRange(vd)
			placeholder := idx.EmitUndefined(name)
			if placeholder != nil {
				placeholder.SetType(typ)
			}
			restore()
			if owner.bp != nil {
				if static {
					if owner.bp.GetStaticMember(name) == nil {
						owner.bp.RegisterStaticMember(name, placeholder, false)
					}
				} else {
					if owner.bp.GetNormalMember(name) == nil {
						owner.bp.RegisterNormalMember(name, placeholder, false)
					}
				}
			}
		}
	}
}

func propertyHasSetter(body swiftparser.IPropertyBodyContext) bool {
	pb, ok := body.(*swiftparser.PropertyBodyContext)
	if !ok || pb == nil {
		return false
	}
	for _, raw := range pb.AllPropertyBodyItem() {
		item, ok := raw.(*swiftparser.PropertyBodyItemContext)
		if !ok || item == nil || item.AccessorDeclaration() == nil {
			continue
		}
		ad, ok := item.AccessorDeclaration().(*swiftparser.AccessorDeclarationContext)
		if ok && ad != nil && ad.AccessorKind() != nil && strings.Trim(ad.AccessorKind().GetText(), "`") == "set" {
			return true
		}
	}
	return false
}

func (idx *swiftBuilder) declarePropertyAccessor(name string, owner *declaration, vp *swiftparser.VariablePatternContext, static bool) *declaration {
	if owner == nil || owner.bp == nil {
		return nil
	}
	start := startOffset(vp)
	// Property getter and setter share the variable pattern start; key
	// accessors separately by a negative offset from their names.
	key := start
	if strings.HasPrefix(name, "set_") {
		key = start - 1
	}
	if old := idx.defs[key]; old != nil && old.fn != nil {
		return old
	}
	restore := idx.withRange(vp)
	fn := idx.NewFunc(name)
	restore()
	if fn == nil {
		return nil
	}
	paramTypes := make([]ssa.Type, 0, 2)
	if !static && owner.bp != nil {
		paramTypes = append(paramTypes, owner.bp)
	}
	if strings.HasPrefix(name, "set_") {
		paramTypes = append(paramTypes, ssa.CreateAnyType())
	}
	ret := ssa.CreateAnyType()
	retText := ""
	if vp.TypeAnnotation() != nil {
		if ta, ok := vp.TypeAnnotation().(*swiftparser.TypeAnnotationContext); ok && ta != nil && ta.Type_() != nil {
			retText = ta.Type_().GetText()
			ret = idx.resolveTypeText(retText)
		}
	}
	fn.SetType(ssa.NewFunctionType(name, paramTypes, ret, false))
	d := &declaration{start: key, name: name, file: idx.path, kind: declMethod, fn: fn, owner: owner, static: static, retType: ret, retTypeText: retText}
	if static {
		owner.bp.RegisterStaticMethodExact(name, fn, false)
	} else {
		owner.bp.RegisterNormalMethodExact(name, fn, false)
	}
	owner.addMethod(name, d)
	idx.defs[key] = d
	idx.symbols.rememberFunction(d)
	return d
}

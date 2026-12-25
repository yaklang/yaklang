package swift2ssa

import (
	"strings"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/ssa"
	swiftparser "github.com/yaklang/yaklang/common/yak/swift/parser"
)

func (b *swiftBuilder) buildFile(ast swiftparser.ISwiftFileContext) {
	if ast == nil {
		return
	}
	for _, item := range ast.AllBlockItem() {
		if b.IsStop() {
			return
		}
		b.buildBlockItem(item)
	}
}

func (b *swiftBuilder) buildBlockItem(raw swiftparser.IBlockItemContext) {
	item, ok := raw.(*swiftparser.BlockItemContext)
	if !ok || item == nil {
		return
	}
	if d := item.Declaration(); d != nil {
		b.buildDeclarationWithOwner(d, nil)
		return
	}
	if stmt := item.Statement(); stmt != nil {
		b.buildStatement(stmt)
	}
}

func (b *swiftBuilder) buildDeclarationWithOwner(raw swiftparser.IDeclarationContext, owner *declaration) {
	decl, ok := raw.(*swiftparser.DeclarationContext)
	if !ok || decl == nil || decl.DeclarationCore() == nil {
		return
	}
	static := hasStaticModifier(decl)
	core := declarationCoreChild(decl.DeclarationCore())
	switch c := core.(type) {
	case *swiftparser.ClassDeclarationContext:
		b.buildTypeDeclaration(c, owner)
	case *swiftparser.StructDeclarationContext:
		b.buildTypeDeclaration(c, owner)
	case *swiftparser.ProtocolDeclarationContext:
		b.buildTypeDeclaration(c, owner)
	case *swiftparser.ActorDeclarationContext:
		b.buildTypeDeclaration(c, owner)
	case *swiftparser.EnumDeclarationContext:
		b.buildEnumDeclaration(c, owner)
	case *swiftparser.ExtensionDeclarationContext:
		b.buildExtensionDeclaration(c)
	case *swiftparser.FunctionDeclarationContext:
		b.buildFunctionBody(c, owner, static)
	case *swiftparser.ClassFunctionDeclarationContext:
		b.buildFunctionBody(c, owner, true)
	case *swiftparser.InitializerDeclarationContext:
		if owner != nil {
			b.buildInitializerBody(c, owner)
		}
	case *swiftparser.DeinitializerDeclarationContext:
		if owner != nil {
			b.buildSpecialBody(c, owner, "deinit")
		}
	case *swiftparser.SubscriptDeclarationContext:
		if owner != nil {
			b.buildSubscriptBody(c, owner)
		}
	case *swiftparser.VariableDeclarationContext:
		if owner != nil {
			b.buildTypeProperty(c, owner, static)
		} else {
			b.buildVariableDeclaration(c, false)
		}
	case *swiftparser.ClassVariableDeclarationContext:
		if c.VariableDeclaration() != nil {
			if vd, ok := c.VariableDeclaration().(*swiftparser.VariableDeclarationContext); ok {
				if owner != nil {
					b.buildTypeProperty(vd, owner, true)
				} else {
					b.buildVariableDeclaration(vd, true)
				}
			}
		}
	case *swiftparser.TypealiasDeclarationContext:
		// Type aliases are recorded in the project index.
	case *swiftparser.MacroDeclarationContext:
		// Macro declarations are compile-time constructs; their expansion
		// expressions are parsed by callers when present.
	}
}

func (b *swiftBuilder) buildTypeDeclaration(ctx antlr.ParserRuleContext, owner *declaration) {
	if owner != nil {
		return
	}
	td := b.defs[startOffset(ctx)]
	if td == nil {
		return
	}
	b.linkInheritance(td)
	var mb swiftparser.IMemberBlockContext
	switch t := ctx.(type) {
	case *swiftparser.ClassDeclarationContext:
		mb = t.MemberBlock()
	case *swiftparser.StructDeclarationContext:
		mb = t.MemberBlock()
	case *swiftparser.ProtocolDeclarationContext:
		mb = t.MemberBlock()
	case *swiftparser.ActorDeclarationContext:
		mb = t.MemberBlock()
	}
	if mb == nil {
		return
	}
	for _, raw := range mb.AllMemberDeclaration() {
		b.buildMemberDeclaration(raw, td)
	}
}

func (b *swiftBuilder) buildEnumDeclaration(c *swiftparser.EnumDeclarationContext, owner *declaration) {
	if owner != nil || c == nil {
		return
	}
	td := b.defs[startOffset(c)]
	if td == nil {
		return
	}
	b.linkInheritance(td)
	body := c.EnumBody()
	if body == nil {
		return
	}
	for _, rawEntry := range body.AllEnumEntry() {
		entry, ok := rawEntry.(*swiftparser.EnumEntryContext)
		if !ok || entry == nil {
			continue
		}
		if md := entry.MemberDeclaration(); md != nil {
			b.buildMemberDeclaration(md, td)
		}
	}
}

func (b *swiftBuilder) buildExtensionDeclaration(c *swiftparser.ExtensionDeclarationContext) {
	if c == nil {
		return
	}
	ext := b.defs[startOffset(c)]
	if ext == nil || ext.owner == nil {
		return
	}
	td := ext.owner
	b.linkInheritance(td)
	// Extensions may add protocol conformances to the target type.
	for _, p := range b.typeParents(c.InheritanceClause()) {
		if pd := b.lookupTypeDecl(p); pd != nil && pd.bp != nil && td.bp != nil {
			if pd.bp.Kind == ssa.BlueprintInterface {
				td.bp.AddInterfaceBlueprint(pd.bp)
			}
		}
	}
	mb := c.MemberBlock()
	if mb == nil {
		return
	}
	for _, raw := range mb.AllMemberDeclaration() {
		b.buildMemberDeclaration(raw, td)
	}
}

func (b *swiftBuilder) linkInheritance(td *declaration) {
	if td == nil || td.linked {
		return
	}
	td.linked = true
	if td.bp == nil {
		return
	}
	for _, name := range td.parents {
		pd := b.lookupTypeDecl(name)
		if pd == nil || pd.bp == nil || pd == td || pd.bp == td.bp {
			continue
		}
		if pd.bp.Kind == ssa.BlueprintInterface {
			td.bp.AddInterfaceBlueprint(pd.bp)
		} else {
			td.bp.AddParentBlueprint(pd.bp)
		}
	}
}

func (b *swiftBuilder) buildMemberDeclaration(raw swiftparser.IMemberDeclarationContext, owner *declaration) {
	md, ok := raw.(*swiftparser.MemberDeclarationContext)
	if !ok || md == nil || owner == nil {
		return
	}
	if decl := md.Declaration(); decl != nil {
		b.buildDeclarationWithOwner(decl, owner)
	}
}

func (b *swiftBuilder) annotationTypeText(raw swiftparser.ITypeAnnotationContext) string {
	if t := typeOfAnnotation(raw); t != nil {
		return t.GetText()
	}
	return ""
}

func (b *swiftBuilder) buildFunctionBody(at antlr.ParserRuleContext, owner *declaration, static bool) {
	if at == nil {
		return
	}
	md := b.defs[startOffset(at)]
	if md == nil {
		// Local functions inside a function body are not part of the file
		// index; create a stub on demand in the current function scope.
		if owner == nil {
			b.indexDeclarationWithOwnerLocal(at)
			md = b.defs[startOffset(at)]
		}
	}
	if md == nil || md.fn == nil || md.built || !md.hasBody {
		return
	}
	if md.built {
		return
	}
	md.built = true
	params := md.params
	var codeBlock *swiftparser.CodeBlockContext
	switch c := at.(type) {
	case *swiftparser.FunctionDeclarationContext:
		if c.FunctionBody() != nil {
			codeBlock, _ = c.FunctionBody().(*swiftparser.FunctionBodyContext).CodeBlock().(*swiftparser.CodeBlockContext)
		}
	case *swiftparser.ClassFunctionDeclarationContext:
		if c.FunctionBody() != nil {
			codeBlock, _ = c.FunctionBody().(*swiftparser.FunctionBodyContext).CodeBlock().(*swiftparser.CodeBlockContext)
		}
	}
	b.installFunctionType(md)
	b.withFunction(md.fn, md.owner, md.static, func() ssa.Value {
		for _, p := range params {
			param := b.NewParam(p.name)
			if param != nil {
				param.SetType(b.parameterType(p))
			}
			if p.name != "" {
				b.localNames[p.name] = true
			}
		}
		if codeBlock == nil {
			return nil
		}
		return b.buildCodeBlock(codeBlock)
	})
}

// indexDeclarationWithOwnerLocal registers a declaration found while building
// a nested block, without taking the project symbol lock recursively.
func (b *swiftBuilder) indexDeclarationWithOwnerLocal(at antlr.ParserRuleContext) {
	d, ok := at.(swiftparser.IDeclarationContext)
	if !ok {
		return
	}
	b.indexDeclarationWithOwner(d, nil)
}

func (b *swiftBuilder) buildInitializerBody(c *swiftparser.InitializerDeclarationContext, owner *declaration) {
	if c == nil || owner == nil {
		return
	}
	md := b.defs[startOffset(c)]
	if md == nil || md.fn == nil || md.built || c.CodeBlock() == nil {
		return
	}
	md.built = true
	codeBlock, _ := c.CodeBlock().(*swiftparser.CodeBlockContext)
	b.installFunctionType(md)
	b.withFunction(md.fn, owner, false, func() ssa.Value {
		for _, p := range md.params {
			param := b.NewParam(p.name)
			if param != nil {
				param.SetType(b.parameterType(p))
			}
			if p.name != "" {
				b.localNames[p.name] = true
			}
		}
		return b.buildCodeBlock(codeBlock)
	})
}

func (b *swiftBuilder) buildSpecialBody(at antlr.ParserRuleContext, owner *declaration, name string) {
	if at == nil || owner == nil {
		return
	}
	md := b.defs[startOffset(at)]
	if md == nil || md.fn == nil || md.built {
		return
	}
	md.built = true
	b.installFunctionType(md)
	var block *swiftparser.CodeBlockContext
	if d, ok := at.(*swiftparser.DeinitializerDeclarationContext); ok && d != nil && d.CodeBlock() != nil {
		block, _ = d.CodeBlock().(*swiftparser.CodeBlockContext)
	}
	b.withFunction(md.fn, owner, false, func() ssa.Value {
		if block == nil {
			return nil
		}
		return b.buildCodeBlock(block)
	})
}

func (b *swiftBuilder) buildSubscriptBody(c *swiftparser.SubscriptDeclarationContext, owner *declaration) {
	if c == nil || owner == nil {
		return
	}
	md := b.defs[startOffset(c)]
	if md == nil || md.fn == nil || md.built {
		return
	}
	md.built = true
	b.installFunctionType(md)
	b.withFunction(md.fn, owner, false, func() ssa.Value {
		for _, p := range md.params {
			param := b.NewParam(p.name)
			if param != nil {
				param.SetType(b.parameterType(p))
			}
			if p.name != "" {
				b.localNames[p.name] = true
			}
		}
		if c.PropertyBody() == nil {
			return nil
		}
		pb, _ := c.PropertyBody().(*swiftparser.PropertyBodyContext)
		if pb == nil {
			return nil
		}
		var last ssa.Value
		for _, raw := range pb.AllPropertyBodyItem() {
			item, ok := raw.(*swiftparser.PropertyBodyItemContext)
			if !ok || item == nil {
				continue
			}
			if bi := item.BlockItem(); bi != nil {
				if rec, ok := bi.(*swiftparser.BlockItemContext); ok && rec != nil {
					if st := rec.Statement(); st != nil {
						b.buildStatement(st)
					} else if d := rec.Declaration(); d != nil {
						b.buildDeclarationWithOwner(d, nil)
					}
				}
			} else if ad := item.AccessorDeclaration(); ad != nil {
				if acc, ok := ad.(*swiftparser.AccessorDeclarationContext); ok && acc != nil && acc.CodeBlock() != nil {
					if cb, ok := acc.CodeBlock().(*swiftparser.CodeBlockContext); ok {
						last = b.buildCodeBlock(cb)
					}
				}
			}
		}
		return last
	})
}

func (b *swiftBuilder) buildTypeProperty(vd *swiftparser.VariableDeclarationContext, owner *declaration, static bool) {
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
		field := owner.fieldMap[name]
		if field == nil {
			field = &swiftField{name: name, typeText: b.annotationTypeText(vp.TypeAnnotation()), static: static, declStart: startOffset(vp), computed: body != nil}
			owner.addField(field)
		}
		if strings.TrimSpace(field.typeText) == "" {
			if txt := b.annotationTypeText(vp.TypeAnnotation()); txt != "" {
				field.typeText = txt
			}
		}
		if strings.TrimSpace(field.typeText) != "" {
			field.typ = b.resolveTypeText(field.typeText)
		} else if field.typ == nil {
			field.typ = ssa.CreateAnyType()
		}
		if owner.bp != nil {
			if member := owner.bp.GetNormalMember(name); member != nil && field.typ != nil {
				member.SetType(field.typ)
			}
		}
		if field.built {
			continue
		}
		if body != nil {
			b.buildComputedProperty(vd, owner, field, body, static)
			field.computed = true
			field.built = true
			continue
		}
		field.built = true
		if vp.Expression() != nil {
			val := b.buildExpression(vp.Expression())
			field.value = val
			if field.typ == nil {
				if val != nil {
					field.typ = val.GetType()
				}
			}
			if static && owner.bp != nil && val != nil {
				owner.bp.RegisterStaticMember(name, val, false)
			}
		}
	}
}

func typeOfAnnotation(raw swiftparser.ITypeAnnotationContext) swiftparser.ITypeContext {
	if raw == nil {
		return nil
	}
	if ta, ok := raw.(*swiftparser.TypeAnnotationContext); ok && ta != nil {
		return ta.Type_()
	}
	return nil
}

func (b *swiftBuilder) buildComputedProperty(vd *swiftparser.VariableDeclarationContext, owner *declaration, field *swiftField, rawBody swiftparser.IPropertyBodyContext, static bool) {
	body, ok := rawBody.(*swiftparser.PropertyBodyContext)
	if !ok || body == nil || field == nil {
		return
	}
	buildGetter := func(fn *ssa.Function, items []swiftparser.IPropertyBodyItemContext) {
		if fn == nil {
			return
		}
		if field.getter != nil {
			field.getter.built = true
		}
		b.withFunction(fn, owner, static, func() ssa.Value {
			var last ssa.Value
			for _, raw := range items {
				item, ok := raw.(*swiftparser.PropertyBodyItemContext)
				if !ok || item == nil {
					continue
				}
				if ad := item.AccessorDeclaration(); ad != nil {
					acc, ok := ad.(*swiftparser.AccessorDeclarationContext)
					if ok && acc != nil && acc.CodeBlock() != nil {
						if cb, ok := acc.CodeBlock().(*swiftparser.CodeBlockContext); ok {
							last = b.buildCodeBlock(cb)
						}
					}
					continue
				}
				if bi := item.BlockItem(); bi != nil {
					if rec, ok := bi.(*swiftparser.BlockItemContext); ok && rec != nil {
						if st := rec.Statement(); st != nil {
							if es, ok := st.(*swiftparser.StatementContext); ok && es != nil && es.ExpressionStatement() != nil {
								if expr := es.ExpressionStatement().(*swiftparser.ExpressionStatementContext); expr != nil && expr.Expression() != nil {
									last = b.buildExpression(expr.Expression())
								} else {
									b.buildStatement(st)
								}
							} else {
								b.buildStatement(st)
							}
						} else if d := rec.Declaration(); d != nil {
							b.buildDeclarationWithOwner(d, nil)
						}
					}
				}
			}
			return last
		})
	}
	buildSetter := func(fn *ssa.Function, acc *swiftparser.AccessorDeclarationContext) {
		if fn == nil || acc == nil {
			return
		}
		if field.setter != nil {
			field.setter.built = true
		}
		paramName := "newValue"
		if acc.AccessorParameter() != nil {
			if ap, ok := acc.AccessorParameter().(*swiftparser.AccessorParameterContext); ok && ap != nil && ap.Identifier() != nil {
				paramName = ap.Identifier().GetText()
			}
		}
		var cb *swiftparser.CodeBlockContext
		if acc.CodeBlock() != nil {
			cb, _ = acc.CodeBlock().(*swiftparser.CodeBlockContext)
		}
		b.installFunctionType(field.setter)
		b.withFunction(fn, owner, static, func() ssa.Value {
			param := b.NewParam(paramName)
			if param != nil {
				param.SetType(field.typ)
			}
			b.localNames[paramName] = true
			if cb == nil {
				return nil
			}
			return b.buildCodeBlock(cb)
		})
	}
	var implicitGetterItems []swiftparser.IPropertyBodyItemContext
	var getterFn *ssa.Function
	if field.getter != nil {
		getterFn = field.getter.fn
	}
	// Accessors in property bodies are either explicit get/set blocks or
	// implicit getter items (the property body itself is the getter).
	for _, raw := range body.AllPropertyBodyItem() {
		item, ok := raw.(*swiftparser.PropertyBodyItemContext)
		if !ok || item == nil {
			continue
		}
		if ad := item.AccessorDeclaration(); ad != nil {
			acc, ok := ad.(*swiftparser.AccessorDeclarationContext)
			if !ok || acc == nil {
				continue
			}
			kind := strings.Trim(acc.AccessorKind().GetText(), "`")
			switch kind {
			case "get":
				buildGetter(getterFn, []swiftparser.IPropertyBodyItemContext{raw})
			case "set":
				buildSetter(field.setter.fn, acc)
			}
			continue
		}
		implicitGetterItems = append(implicitGetterItems, raw)
	}
	if len(implicitGetterItems) > 0 && getterFn != nil {
		buildGetter(getterFn, implicitGetterItems)
	}
}

func (b *swiftBuilder) buildVariableDeclaration(vd *swiftparser.VariableDeclarationContext, topLevel bool) {
	if vd == nil {
		return
	}
	for _, rawPattern := range vd.AllVariablePattern() {
		vp, ok := rawPattern.(*swiftparser.VariablePatternContext)
		if !ok || vp == nil {
			continue
		}
		var val ssa.Value
		if vp.Expression() != nil {
			val = b.buildExpression(vp.Expression())
		} else {
			val = b.EmitConstInstNil()
		}
		if val == nil {
			val = b.EmitConstInstNil()
		}
		if vp.TypeAnnotation() != nil {
			if typ := b.resolveTypeContext(typeOfAnnotation(vp.TypeAnnotation())); typ != nil && val != nil {
				val.SetType(typ)
			}
		}
		b.bindPatternValue(vp.Pattern(), val)
		if topLevel && b.root != nil && b.FunctionBuilder == b.root {
			// Publish simple top-level bindings for other functions and files.
			if name := patternName(vp.Pattern()); name != "" && name != "_" {
				b.publishGlobal(name, val)
			}
		}
	}
	// Property bodies on local variables are ignored; declarations inside
	// functions cannot define accessors.
}

func (b *swiftBuilder) bindPatternValue(raw swiftparser.IPatternContext, val ssa.Value) {
	p, ok := raw.(*swiftparser.PatternContext)
	if !ok || p == nil || p.PrimaryPattern() == nil {
		return
	}
	primary, ok := p.PrimaryPattern().(*swiftparser.PrimaryPatternContext)
	if !ok || primary == nil {
		return
	}
	if primary.UNDERSCORE() != nil && primary.PatternIdentifier() == nil && primary.Expression() == nil {
		return
	}
	if primary.LET() != nil || primary.VAR() != nil {
		if primary.Pattern() != nil {
			b.bindPatternValue(primary.Pattern(), val)
		}
		return
	}
	if pi := primary.PatternIdentifier(); pi != nil {
		name := patternName(raw)
		if name != "" && name != "_" {
			if val == nil {
				val = b.EmitConstInstNil()
			}
			b.assignName(name, val)
		}
		return
	}
	if tp := primary.TuplePattern(); tp != nil {
		tuple, ok := tp.(*swiftparser.TuplePatternContext)
		if !ok || tuple == nil || tuple.PatternList() == nil {
			return
		}
		pl, ok := tuple.PatternList().(*swiftparser.PatternListContext)
		if !ok || pl == nil {
			return
		}
		for i, rawElem := range pl.AllPatternElement() {
			elem, ok := rawElem.(*swiftparser.PatternElementContext)
			if !ok || elem == nil {
				continue
			}
			key := b.EmitConstInst(int64(i))
			item := b.indexed.Read(b.FunctionBuilder, val, key)
			if item == nil {
				item = b.ReadMemberCallValue(val, key)
			}
			if item == nil {
				item = b.EmitConstInstNil()
			}
			b.bindPatternValue(elem.Pattern(), item)
		}
		return
	}
	if ident := primary.Expression(); ident != nil {
		// A pattern that is a bare expression (e.g. `if let foo`) binds nothing
		// new; lower it for side effects.
		b.buildExpression(ident)
	}
}

func (b *swiftBuilder) buildExpressionInRoot(raw swiftparser.IExpressionContext) ssa.Value {
	if raw == nil {
		return nil
	}
	prev := b.FunctionBuilder
	if b.root != nil {
		b.FunctionBuilder = b.root
	}
	defer func() { b.FunctionBuilder = prev }()
	return b.buildExpression(raw)
}

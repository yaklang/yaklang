package rust2ssa

import (
	rustparser "github.com/yaklang/yaklang/common/yak/rust/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Keep associated names separate from module functions. Two structs can
// implement the same trait without either method shadowing the other.
type associatedOwner struct{ typ, trait string }
type associatedScope struct {
	methods   map[string]moduleFunction
	constants map[string]ssa.Value
}
type receiverType struct {
	module *moduleScope
	name   string
	deref  []string
}

func associatedItems(vis rustparser.IVisItemContext) (associatedOwner, []rustparser.IAssociatedItemContext) {
	if trait := vis.Trait_(); trait != nil && trait.Identifier() != nil {
		return associatedOwner{typ: trait.Identifier().GetText()}, trait.AllAssociatedItem()
	}
	if impl := vis.Implementation(); impl != nil {
		if own := impl.InherentImpl(); own != nil && own.Type_() != nil {
			return associatedOwner{typ: own.Type_().GetText()}, own.AllAssociatedItem()
		}
		if tr := impl.TraitImpl(); tr != nil && tr.Type_() != nil && tr.TypePath() != nil && tr.NOT() == nil {
			return associatedOwner{typ: tr.Type_().GetText(), trait: tr.TypePath().GetText()}, tr.AllAssociatedItem()
		}
	}
	return associatedOwner{}, nil
}

func (b *singleFileBuilder) declareAssociated(scope *moduleScope, vis rustparser.IVisItemContext) {
	owner, items := associatedItems(vis)
	if owner.typ == "" {
		return
	}
	if scope.associated == nil {
		scope.associated = make(map[associatedOwner]*associatedScope)
		scope.traits = make(map[string][]string)
	}
	group := scope.associated[owner]
	if group == nil {
		group = &associatedScope{methods: make(map[string]moduleFunction)}
		scope.associated[owner] = group
		if owner.trait != "" {
			scope.traits[owner.typ] = append(scope.traits[owner.typ], owner.trait)
		}
	}
	for _, item := range items {
		decl := item.Function_()
		if decl == nil || decl.GetStart() == nil || decl.Identifier() == nil || decl.BlockExpression() == nil {
			continue
		}
		restore := b.SetRange(decl)
		name := decl.Identifier().GetText()
		group.methods[name] = moduleFunction{offset: decl.GetStart().GetStart(), fn: b.NewFunc(name), hasSelf: decl.FunctionParameters() != nil && decl.FunctionParameters().SelfParam() != nil}
		restore()
	}
}

func (b *singleFileBuilder) visitAssociated(vis rustparser.IVisItemContext) {
	owner, items := associatedItems(vis)
	if owner.typ == "" || b.module == nil {
		return
	}
	previous := b.owner
	b.owner = owner
	defer func() { b.owner = previous }()
	for _, item := range items {
		if b.IsStop() {
			return
		}
		restore := b.SetRange(item)
		switch {
		case item.Function_() != nil:
			b.visitFunction(item.Function_())
		case item.ConstantItem() != nil && item.ConstantItem().Expression() != nil:
			b.visitConstant(item.ConstantItem(), owner, false)
		case item.MacroInvocationSemi() != nil:
			b.visitMacroStatement(item.MacroInvocationSemi())
		}
		restore()
	}
}

func (owner associatedOwner) qualify(name string) string {
	if owner.trait != "" {
		return "<" + owner.typ + " as " + owner.trait + ">::" + name
	}
	return owner.typ + "::" + name
}

func (b *singleFileBuilder) rememberReceiver(v ssa.Value, name string) {
	if v == nil || name == "" || b.module == nil || len(b.module.associated) == 0 {
		return
	}
	if name == "Self" {
		name = b.owner.typ
	}
	if b.receivers == nil {
		b.receivers = make(map[int64]receiverType)
	}
	b.receivers[v.GetId()] = receiverType{module: b.module, name: name}
}

// Method syntax can auto-dereference a borrowed argument. Keep the
// reference itself first, since a trait may be implemented for &T.
func (b *singleFileBuilder) rememberParameter(v ssa.Value, typ rustparser.IType_Context) {
	if v == nil || typ == nil || b.module == nil || len(b.module.associated) == 0 {
		return
	}
	b.rememberReceiver(v, typ.GetText())
	t := b.receivers[v.GetId()]
	for inner := typ.TypeNoBounds(); inner != nil && inner.ReferenceType() != nil; {
		inner = inner.ReferenceType().TypeNoBounds()
		if inner != nil {
			name := inner.GetText()
			if name == "Self" {
				name = b.owner.typ
			}
			t.deref = append(t.deref, name)
		}
	}
	b.receivers[v.GetId()] = t
}

func (scope *associatedScope) lookup(name string, method bool) ssa.Value {
	if scope == nil {
		return nil
	}
	entry := scope.methods[name]
	if method {
		if !entry.hasSelf {
			return nil
		}
		return entry.fn
	}
	if entry.fn != nil {
		return entry.fn
	}
	return scope.constants[name]
}

// Prefer inherent members. Resolve an implemented trait's override before
// its default body. Conflicting traits require fully qualified syntax.
func (t receiverType) lookup(name string, method bool) ssa.Value {
	if t.module == nil || t.name == "" {
		return nil
	}
	groups := t.module.associated
	for {
		if v := groups[associatedOwner{typ: t.name}].lookup(name, method); v != nil {
			return v
		}
		var found ssa.Value
		for _, trait := range t.module.traits[t.name] {
			v := groups[associatedOwner{t.name, trait}].lookup(name, method)
			if v == nil {
				v = groups[associatedOwner{typ: trait}].lookup(name, method)
			}
			if v != nil {
				if found != nil {
					return nil
				}
				found = v
			}
		}
		if found != nil || !method || len(t.deref) == 0 {
			return found
		}
		t.name, t.deref = t.deref[0], t.deref[1:]
	}
}

// An explicit qualifier selects one trait even when another trait or an
// inherent impl defines the same name.
func (b *singleFileBuilder) qualifiedMember(path rustparser.IQualifiedPathInExpressionContext) ssa.Value {
	q := path.QualifiedPathType()
	if b.module == nil || q == nil || q.Type_() == nil || len(path.AllPathExprSegment()) != 1 || path.PathExprSegment(0).PathIdentSegment() == nil {
		return nil
	}
	typ, name := q.Type_().GetText(), path.PathExprSegment(0).PathIdentSegment().GetText()
	if typ == "Self" {
		typ = b.owner.typ
	}
	if q.TypePath() == nil {
		return (receiverType{module: b.module, name: typ}).lookup(name, false)
	}
	trait := q.TypePath().GetText()
	group := b.module.associated[associatedOwner{typ, trait}]
	if group == nil {
		return nil
	}
	if v := group.lookup(name, false); v != nil {
		return v
	}
	return b.module.associated[associatedOwner{typ: trait}].lookup(name, false)
}

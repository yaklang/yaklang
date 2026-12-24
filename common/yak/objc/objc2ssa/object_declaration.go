package objc2ssa

import (
	objcparser "github.com/yaklang/yaklang/common/yak/objc/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func declaredPointerType(typ ssa.Type, pointer objcparser.IPointerContext) ssa.Type {
	if _, isBlueprint := ssa.ToBluePrintType(typ); isBlueprint {
		// Objective-C object pointers are references to the blueprint
		// itself; keep the type unwrapped so member/message lookup works.
		return typ
	}
	if pointer != nil {
		for range pointer.AllPointerPart() {
			p := ssa.NewPointerType()
			p.SetName("Pointer")
			p.FieldType = typ
			typ = p
		}
	}
	return typ
}

// Retain each fixed array dimension, not just the product of all bounds.
// Declarator expressions have already been visited: never reevaluate a VLA
// bound to obtain its type. An unknown or omitted extent stays unspecified.
func declaredObjectType(typ ssa.Type, decl *objcparser.DeclaratorContext) ssa.Type {
	typ = declaredPointerType(typ, decl.Pointer())
	if direct := decl.DirectDeclarator(); direct != nil {
		suffixes := direct.AllDeclaratorSuffix()
		for i := len(suffixes) - 1; i >= 0; i-- {
			if suffix := suffixes[i].ArraySuffix(); suffix != nil {
				a := ssa.NewSliceType(typ)
				if e := suffix.Expression(); e != nil {
					if n, err := parseCInt(e.GetText()); err == nil && n > 0 {
						a.Len = int(n)
					}
				}
				typ = a
			}
		}
	}
	return typ
}

func (b *astbuilder) declareFileObject(spec objcparser.IDeclarationSpecifierContext, decl *objcparser.DeclaratorContext, init objcparser.IInitializerContext, typ ssa.Type) {
	v, _, _ := b.buildDeclarator(decl, VARIABLE_KIND)
	if v == nil || v.GetName() == "" {
		return
	}
	typ = declaredObjectType(typ, decl)
	extern := false
	for _, s := range spec.AllStorageClassSpecifier() {
		switch s.GetText() {
		case "typedef":
			if b.typedefs == nil {
				b.typedefs = make(map[string]ssa.Type)
			}
			b.typedefs[v.GetName()] = typ
			return
		case "extern":
			extern = true
		}
	}
	obj := b.fileAddress(v.GetName(), typ)
	b.AssignVariable(v, obj.address)
	if init == nil && (extern || obj.initial != nil) {
		return
	}
	if init != nil && obj.initialized {
		b.NewError(ssa.Error, TAG, "multiple initializers for "+v.GetName())
		return
	}
	obj.address.SetType(typ)
	// Only definitions have storage initialized in this translation unit.
	ssa.MarkObjectFact(obj.address, ssadb.MemObjectGlobal, -1, 0, ssadb.MemObjFlagZeroInit)
	if init != nil {
		obj.initial = b.buildInitializer(init.(*objcparser.InitializerContext), typ)
		obj.initialized = true
	} else {
		obj.initial = b.GetDefaultValue(typ)
	}
	ssa.RecordMemoryWrite(obj.initial, obj.address, obj.initial, typ, b.EmitConstInst(int64(0)))
}

// A block typedef shadows an outer type only until this block ends.
// Resolve simple aliases from the declarator without allocating storage.
func (b *astbuilder) bindBlockTypedefs(list objcparser.IInitDeclaratorListContext, typ ssa.Type) bool {
	i := len(b.localTypedefs) - 1
	if i < 0 {
		return false
	}
	aliases := make(map[string]ssa.Type)
	for _, item := range list.AllInitDeclarator() {
		decl, ok := item.Declarator().(*objcparser.DeclaratorContext)
		if !ok || decl == nil || item.Initializer() != nil {
			return false
		}
		d := decl.DirectDeclarator()
		if d == nil || len(d.AllIdentifier()) != 1 || d.GetText() != d.Identifier(0).GetText() {
			return false
		}
		aliases[d.Identifier(0).GetText()] = declaredObjectType(typ, decl)
	}
	if b.localTypedefs[i] == nil {
		b.localTypedefs[i] = aliases
	} else {
		for name, t := range aliases {
			b.localTypedefs[i][name] = t
		}
	}
	return true
}

func (b *astbuilder) lookupTypedef(name string) ssa.Type {
	for i := len(b.localTypedefs) - 1; i >= 0; i-- {
		if t, ok := b.localTypedefs[i][name]; ok {
			return t
		}
	}
	return b.typedefs[name]
}

package c2ssa

import (
	cparser "github.com/yaklang/yaklang/common/yak/antlr4c/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func declaredPointerType(typ ssa.Type, pointer cparser.IPointerContext) ssa.Type {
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
func declaredObjectType(typ ssa.Type, decl *cparser.DeclaratorContext) ssa.Type {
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

func (b *astbuilder) declareFileObject(spec cparser.IDeclarationSpecifierContext, decl *cparser.DeclaratorContext, init cparser.IInitializerContext, typ ssa.Type) {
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
	if init != nil {
		obj.initial = b.buildInitializer(init.(*cparser.InitializerContext), typ)
		obj.initialized = true
	} else {
		obj.initial = b.GetDefaultValue(typ)
	}
	ssa.RecordMemoryWrite(obj.initial, obj.address, obj.initial, typ, b.EmitConstInst(int64(0)))
}

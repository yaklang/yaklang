package php2ssa

import (
	"slices"
	"strings"

	"github.com/yaklang/yaklang/common/utils/yakunquote"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	phpparser "github.com/yaklang/yaklang/common/yak/php/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (y *builder) VisitTypeHint(raw phpparser.ITypeHintContext) ssa.Type {
	if y == nil || raw == nil || y.IsStop() {
		return ssa.CreateAnyType()
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.TypeHintContext)
	if i == nil {
		return ssa.CreateAnyType()
	}
	if atom := i.TypeHintAtom(); atom != nil {
		return y.VisitTypeHintAtom(atom)
	}
	if intersection := i.TypeHintIntersection(); intersection != nil {
		if ctx, ok := intersection.(*phpparser.TypeHintIntersectionContext); ok {
			return y.VisitTypeHintAtom(ctx.TypeHintAtom(0))
		}
	}
	if union := i.TypeHintUnion(); union != nil {
		var alternatives []ssa.Type
		for _, child := range union.GetChildren() {
			switch term := child.(type) {
			case phpparser.ITypeHintAtomContext:
				alternatives = append(alternatives, y.VisitTypeHintAtom(term))
			case phpparser.ITypeHintIntersectionContext:
				// Keep the same representative as a standalone intersection.
				alternatives = append(alternatives, y.VisitTypeHintAtom(term.TypeHintAtom(0)))
			}
		}
		if len(alternatives) > 0 {
			return ssa.NewOrType(alternatives...)
		}
	}
	return ssa.CreateAnyType()
}

func (y *builder) VisitTypeHintAtom(raw phpparser.ITypeHintAtomContext) ssa.Type {
	if y == nil || raw == nil || y.IsStop() {
		return ssa.CreateAnyType()
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.TypeHintAtomContext)
	if i == nil {
		return ssa.CreateAnyType()
	}
	if r := i.QualifiedStaticTypeRef(); r != nil {
		//这里类型就行修复
		className := y.VisitQualifiedStaticTypeRef(r)
		return className
	} else if i.Callable() != nil {
		_ = i.Callable().GetText()
	} else if i.PrimitiveType() != nil {
		return y.VisitPrimitiveType(i.PrimitiveType())
	}
	return ssa.CreateAnyType()
}

func (y *builder) VisitTypeRef(raw phpparser.ITypeRefContext) (*ssa.Blueprint, string) {
	if y == nil || raw == nil || y.IsStop() {
		log.Errorf("[BUG]: TypeRef is nil")
		return y.CreateBlueprint(raw.GetText()), raw.GetText()
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.TypeRefContext)
	if i == nil {
		return y.CreateBlueprint(raw.GetText()), raw.GetText()
	}
	if i.FlexiVariable() != nil {
		//todo: flexivariable
	}
	if i.StaticClassExprVariableMember() != nil {
		return y.CreateBlueprint(raw.GetText()), raw.GetText()
	}
	if i.QualifiedNamespaceName() != nil {
		if bluePrint := y.GetBluePrint(strings.TrimSpace(i.QualifiedNamespaceName().GetText())); bluePrint != nil {
			return bluePrint, i.QualifiedNamespaceName().GetText()
		}
		name, s := y.VisitQualifiedNamespaceName(i.QualifiedNamespaceName())
		if len(name) == 1 && name[0] == s {
			if prog := y.GetProgram(); prog != nil {
				if typ, ok := prog.ReadImportType(s); ok {
					bluePrint, ok := ssa.ToClassBluePrintType(typ)
					if ok && !utils.IsNil(bluePrint) {
						return bluePrint, s
					}
				}
			}
			name = []string{""}
		}
		if library, _ := y.GetProgram().GetApplication().GetOrCreateLibrary(strings.Join(name, ".")); !utils.IsNil(library) {
			if bluePrint := library.GetBluePrint(s); !utils.IsNil(bluePrint) {
				return bluePrint, s
			} else {
				return y.FakeGetBlueprint(library, s), s
			}
		} else {
			log.Errorf("not found this class: %s", i.QualifiedNamespaceName().GetText())
		}

	} else if i.IndirectTypeRef() != nil {

	} else if i.PrimitiveType() != nil {

	} else if i.Static() != nil {
		y.GetBluePrint(i.Static().GetText())
	}
	log.Debugf("fallback php type ref blueprint: %s", raw.GetText())
	return y.CreateBlueprint(raw.GetText()), raw.GetText()
}

func (y *builder) VisitPrimitiveType(raw phpparser.IPrimitiveTypeContext) ssa.Type {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.PrimitiveTypeContext)
	if i == nil {
		return nil
	}

	if i.BoolType() != nil {
		return ssa.GetTypeByStr("bool")
	} else if i.IntType() != nil {
		return ssa.GetTypeByStr("int")
	} else if i.Int64Type() != nil {
		return ssa.GetTypeByStr("int64")
	} else if i.DoubleType() != nil {
		return ssa.GetTypeByStr("float64")
	} else if i.StringType() != nil {
		return ssa.GetTypeByStr("string")
	} else if i.Resource() != nil {
		return ssa.CreateAnyType()
	} else if i.ObjectType() != nil {
		return ssa.CreateAnyType()
	} else if i.Array() != nil {
		return ssa.NewMapType(ssa.CreateAnyType(), ssa.CreateAnyType())
	}
	return ssa.CreateAnyType()
}

func (y *builder) VisitCastOperation(raw phpparser.ICastOperationContext) ssa.Type {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.CastOperationContext)
	if i == nil {
		return nil
	}

	switch {
	case i.BoolType() != nil:
		return ssa.CreateBooleanType()
	case i.Int8Cast() != nil, i.IntType() != nil, i.Int16Cast() != nil, i.UintCast() != nil, i.DoubleCast() != nil, i.DoubleType() != nil, i.FloatCast() != nil:
		return ssa.CreateNumberType()
	case i.StringType() != nil:
		return ssa.CreateStringType()
	case i.BinaryCast() != nil:
		return ssa.CreateBytesType()
	case i.UnicodeCast() != nil:
		return ssa.CreateStringType()
	case i.Array() != nil:
		return ssa.NewMapType(ssa.CreateAnyType(), ssa.CreateAnyType())
	case i.ObjectType() != nil:
		return ssa.CreateAnyType()
	case i.Unset() != nil:
		return ssa.CreateNullType()
	default:
		return ssa.CreateAnyType()
	}
	return nil
}
func (y *builder) VisitQualifiedStaticTypeRef(raw phpparser.IQualifiedStaticTypeRefContext) *ssa.Blueprint {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.QualifiedStaticTypeRefContext)
	if i == nil {
		return nil
	}
	switch strings.ToLower(strings.TrimSpace(raw.GetText())) {
	case "self", "static":
		if y.MarkedThisClassBlueprint != nil {
			return y.MarkedThisClassBlueprint
		}
	case "parent":
		if y.MarkedThisClassBlueprint != nil {
			return y.MarkedThisClassBlueprint.GetSuperBlueprint()
		}
	}
	if i.QualifiedNamespaceName() != nil {
		path, name := y.VisitQualifiedNamespaceName(i.QualifiedNamespaceName())
		if library, _ := y.GetProgram().GetLibrary(strings.Join(path, ".")); !utils.IsNil(library) {
			if cls := library.GetBluePrint(name); cls != nil {
				return cls
			}
		}
		if bluePrint := y.findBlueprint(name); !utils.IsNil(bluePrint) {
			// An unavailable absolute class must not bind to a local class
			// with the same short name, which can create a false parent cycle.
			if text := i.QualifiedNamespaceName().GetText(); strings.HasPrefix(text, "\\") && strings.Contains(text[1:], "\\") {
				if slices.Equal(bluePrint.GetFullTypeNames(), path) {
					return bluePrint
				}
				fullName := strings.TrimPrefix(text, "\\")
				full := y.CreateBlueprint(fullName, raw)
				full.SetFullTypeNames([]string{fullName})
				return full
			}
			return bluePrint
		}
		bluePrint := y.CreateBlueprint(name, raw)
		if len(path) > 0 && !(len(path) == 1 && path[0] == name) {
			bluePrint.SetFullTypeNames(path)
		}
		return bluePrint
	}
	log.Warnf("classBlue print not found: %s", raw.GetText())
	return y.CreateBlueprint(yakunquote.TryUnquote(raw.GetText()), raw)
}

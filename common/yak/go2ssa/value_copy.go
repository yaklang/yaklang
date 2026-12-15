package go2ssa

import (
	"github.com/yaklang/yaklang/common/utils"
	gol "github.com/yaklang/yaklang/common/yak/antlr4go/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A fresh value already owns its fields. Only copying existing storage
// needs another object. Evaluate all right operands before any assignment.
func (b *astbuilder) assignmentValues(left []*ssa.Variable, right []gol.IExpressionContext, short bool) []ssa.Value {
	return b.assignmentValuesForCount(len(left), func(i int) bool {
		return i < len(left) && left[i] != nil && left[i].GetName() == "_"
	}, right, short)
}

func (b *astbuilder) assignmentValuesForCount(leftCount int, isBlank func(int) bool, right []gol.IExpressionContext, short bool) []ssa.Value {
	if leftCount == 2 && len(right) == 1 {
		if pair, ok := b.evalCommaOkExpression(right[0].(*gol.ExpressionContext)); ok {
			return pair
		}
	}
	out := make([]ssa.Value, 0, len(right))
	for i, expr := range right {
		r := expr.(*gol.ExpressionContext)
		value, _ := b.buildExpression(r, false)
		blank := isBlank != nil && isBlank(i)
		if !utils.IsNil(value) && !blank &&
			(value.GetLastVariable() != nil || (value.GetOpcode() == ssa.SSAOpcodeCall || b.IsPackageRecord(value)) && goStorageReference(r)) {
			value = b.copyAssignedValue(value, short)
		}
		out = append(out, value)
	}
	return out
}

func (b *astbuilder) copyAssignedValue(v ssa.Value, short bool) ssa.Value {
	var source ssa.Type
	switch v.GetOpcode() {
	case ssa.SSAOpcodeCall:
		if call, ok := ssa.ToCall(v); ok {
			if callee, found := call.GetValueById(call.Method); found {
				if fun, known := ssa.ToFunction(callee); known {
					source = fun.GetCurrentReturnType()
				} else if typ, ok := ssa.ToFunctionType(callee.GetType()); ok && typ.This != nil {
					source = typ.This.GetCurrentReturnType()
				}
			}
		}
	case ssa.SSAOpcodeParameter, ssa.SSAOpcodeParameterMember, ssa.SSAOpcodeMake:
		source = v.GetType()
	}
	if typ := ssa.UnderlyingObjectType(source); typ != nil && typ.Kind == ssa.StructTypeKind {
		if !ssa.IsPointerLike(b.GetProgram(), v.GetId()) {
			var budget ssa.AggregateCopyBudget
			if copy := b.copyRecord(v, typ, make(map[int64]bool), &budget); !utils.IsNil(copy) {
				return copy
			}
		}
		return v
	}
	if short {
		return b.CopyValue(v)
	}
	return v
}

func goStorageReference(expr *gol.ExpressionContext) bool {
	for expr != nil {
		p, ok := expr.PrimaryExpr().(*gol.PrimaryExprContext)
		if !ok {
			return false
		}
		if p.DOT() != nil || p.Index() != nil {
			return true
		}
		operand, ok := p.Operand().(*gol.OperandContext)
		if !ok {
			return false
		}
		if operand.OperandName() != nil {
			return true
		}
		expr, _ = operand.Expression().(*gol.ExpressionContext)
	}
	return false
}

// Go treats parentheses around one result as a declaration list. Preserve
// the difference between T and *T before normalization discards the star.
func goSingleStructResult(result gol.IResultContext, typ ssa.Type) ssa.Type {
	syntax := result.Type_()
	if params := result.Parameters(); params != nil {
		declarations := params.AllParameterDecl()
		tuple := ssa.UnderlyingObjectType(typ)
		if len(declarations) != 1 || tuple == nil || tuple.Kind != ssa.TupleTypeKind || len(tuple.FieldTypes) != 1 {
			return nil
		}
		syntax, typ = declarations[0].Type_(), tuple.FieldTypes[0]
	}
	if syntax == nil || goPointerSyntax(syntax) {
		return nil
	}
	if obj := ssa.UnderlyingObjectType(typ); obj != nil && obj.Kind == ssa.StructTypeKind {
		return typ
	}
	return nil
}

func goPointerSyntax(typ gol.IType_Context) bool {
	for typ != nil {
		if lit := typ.TypeLit(); lit != nil {
			return lit.PointerType() != nil
		}
		typ = typ.Type_()
	}
	return false
}

// Copy value fields recursively. Pointer, slice and map fields retain the
// same storage, even when the containing value was read through a formal.
func (b *astbuilder) copyRecord(v ssa.Value, typ *ssa.ObjectType, active map[int64]bool, budget *ssa.AggregateCopyBudget) ssa.Value {
	if v.GetOpcode() != ssa.SSAOpcodeMake || b.HasStructSnapshot(v) {
		return b.NewStructSnapshot(v, typ)
	}
	if active[v.GetId()] {
		return v
	}
	active[v.GetId()] = true
	defer delete(active, v.GetId())
	pairs := ssa.GetLastWinsMemberPairs(v)
	if !budget.Reserve(b.FunctionBuilder, len(pairs)) {
		return nil
	}
	fields := make([]ssa.Value, len(pairs))
	for i, pair := range pairs {
		key := pair.Key

		if utils.IsNil(key) {
			return nil
		}
		field := pair.Member
		if b.IsPackageRecord(v) {
			field = b.ReadMemberCallValue(v, key)
		}
		if utils.IsNil(field) {
			return nil
		}
		shape := ssa.UnderlyingObjectType(typ.GetField(key))
		if shape != nil {
			switch shape.Kind {
			case ssa.PointerKind, ssa.SliceTypeKind, ssa.MapTypeKind:
				fields[i] = field
				continue
			case ssa.StructTypeKind:
				if !ssa.IsPointerLike(b.GetProgram(), field.GetId()) {

					if child := b.copyRecord(field, shape, active, budget); !utils.IsNil(child) {
						fields[i] = child
						continue
					}
				}
			}
		}
		if field.GetOpcode() == ssa.SSAOpcodeUndefined || field.GetOpcode() == ssa.SSAOpcodeParameterMember {
			field = b.EmitTypeCast(field, field.GetType())
		}
		fields[i] = field
	}
	copy := b.InterfaceAddFieldBuild(len(pairs), func(i int) ssa.Value { return pairs[i].Key }, func(i int) ssa.Value { return fields[i] })
	if copy == nil {
		return nil
	}
	copy.SetTypeExact(typ)
	return copy
}

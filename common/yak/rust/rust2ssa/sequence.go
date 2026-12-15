package rust2ssa

import (
	"strconv"

	rustparser "github.com/yaklang/yaklang/common/yak/rust/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Bound expansion per source expression, including nested repeats.
const maxCopySlots = 128

func (b *singleFileBuilder) tupleIndex(index rustparser.ITupleIndexContext) ssa.Value {
	if index != nil {
		if n, err := strconv.ParseInt(index.GetText(), 10, 64); err == nil {
			return b.EmitConstInst(n)
		}
	}
	return b.EmitUndefined("index")
}

func (b *singleFileBuilder) visitArrayExpression(ctx *rustparser.ArrayExpressionContext) ssa.Value {
	container := b.EmitEmptyContainer()
	container.SetType(ssa.NewSliceType(ssa.CreateAnyType()))
	if ctx == nil || ctx.ArrayElements() == nil {
		return container
	}
	items := ctx.ArrayElements()
	if items.SEMI() != nil && len(items.AllExpression()) == 2 {
		value := b.VisitExpression(items.Expression(0))
		count := b.VisitExpression(items.Expression(1))
		if n, ok := ssa.ReachingConstant(count); ok {
			if length, ok := n.IntInRange(0, maxCopySlots); ok {
				vals := make(ssa.Values, length)
				budget := maxCopySlots - length
				for i := range vals {
					vals[i] = b.copyElements(value, &budget)
				}
				b.bindElements(container, vals, false)
				return container
			}
		}
		if value != nil {
			if b.repeated == nil {
				b.repeated = make(map[int64]ssa.Value)
			}
			b.repeated[container.GetId()] = value
			b.AssignVariable(b.CreateMemberCallVariable(container, b.EmitUndefined("index")), value)
		}
		return container
	}
	b.bindElements(container, b.elementValues(items.AllExpression()), false)
	return container
}

func (b *singleFileBuilder) visitTupleExpression(ctx *rustparser.TupleExpressionContext) ssa.Value {
	container := b.EmitEmptyContainer()
	if ctx != nil && ctx.TupleElements() != nil {
		b.bindElements(container, b.elementValues(ctx.TupleElements().AllExpression()), true)
	}
	return container
}

func (b *singleFileBuilder) elementValues(items []rustparser.IExpressionContext) ssa.Values {
	vals := make(ssa.Values, len(items))
	for i, expr := range items {
		vals[i] = b.VisitExpression(expr)
		if vals[i] == nil {
			vals[i] = b.EmitConstInstNil()
		}
	}
	return vals
}

func (b *singleFileBuilder) bindElements(container ssa.Value, values ssa.Values, tuple bool) {
	if container == nil {
		return
	}
	if tuple {
		typ := ssa.NewObjectType()
		typ.Kind = ssa.TupleTypeKind
		typ.Len = len(values)
		for i, v := range values {
			if v != nil {
				typ.AddField(ssa.NewConst(int64(i)), v.GetType())
			}
		}
		container.SetType(typ)
	} else {
		container.SetType(ssa.NewSliceType(ssa.CreateAnyType()))
	}
	b.indexed.Bind(b.FunctionBuilder, container, values, true)
	if !b.indexed.Contains(container) {
		for i, val := range values {
			if val != nil {
				b.AssignVariable(b.CreateMemberCallVariable(container, b.EmitConstInst(int64(i))), val)
			}
		}
	}
}

// Assignment of a tuple or a fixed-size array copies its slots. Distinct
// bindings must not see each other's subsequent stores.
func (b *singleFileBuilder) copyAggregate(value ssa.Value) ssa.Value {
	budget := maxCopySlots
	return b.copyElements(value, &budget)
}

func (b *singleFileBuilder) copyElements(value ssa.Value, budget *int) ssa.Value {
	if value == nil || value.GetOpcode() != ssa.SSAOpcodeMake {
		return value
	}
	size, known := b.indexed.Length(value)
	if !known || size == 0 || size > *budget {
		return value
	}
	*budget -= size
	vals := make(ssa.Values, size)
	for i := range vals {
		elem := b.ReadMemberCallValue(value, b.EmitConstInst(int64(i)))
		vals[i] = b.copyElements(elem, budget)
	}
	result := b.EmitEmptyContainer()
	b.bindElements(result, vals, value.GetType().GetTypeKind() == ssa.TupleTypeKind)
	return result
}

func (b *singleFileBuilder) readIndex(object, index ssa.Value) ssa.Value {
	if object != nil && index != nil {
		if initial := b.repeated[object.GetId()]; initial != nil {
			if _, known := ssa.ReachingConstant(index); known {
				if _, stored := ssa.GetLatestMemberByKey(object, index); !stored {
					return initial
				}
			}
		}
	}
	return b.indexed.Read(b.FunctionBuilder, object, index)
}

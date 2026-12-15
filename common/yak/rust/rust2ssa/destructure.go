package rust2ssa

import (
	rustparser "github.com/yaklang/yaklang/common/yak/rust/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type assignmentTarget struct {
	expr  rustparser.IExpressionContext
	name  string
	value ssa.Value
}

// Destructuring assignment updates existing places. Read all components
// before storing through a target, including when the operands overlap.
func (b *singleFileBuilder) destructure(left rustparser.IExpressionContext, value ssa.Value) {
	var targets []assignmentTarget
	var budget ssa.AggregateCopyBudget
	b.projectAssignment(left, value, &targets, &budget)
	for _, t := range targets {
		if t.name != "" {
			b.AssignVariable(b.CreateVariable(t.name), t.value)
		} else {
			b.assignToExpression(t.expr, t.value)
		}
	}
}

func (b *singleFileBuilder) projectAssignment(left rustparser.IExpressionContext, value ssa.Value, out *[]assignmentTarget, budget *ssa.AggregateCopyBudget) {
	if left == nil || value == nil || b.IsStop() {
		return
	}
	var items []rustparser.IExpressionContext
	switch ctx := left.(type) {
	case *rustparser.UnderscoreExpressionContext:
		return
	case *rustparser.GroupedExpressionContext:
		b.projectAssignment(ctx.Expression(), value, out, budget)
		return
	case *rustparser.TupleExpressionContext:
		if elems := ctx.TupleElements(); elems != nil {
			items = elems.AllExpression()
		}
	case *rustparser.ArrayExpressionContext:
		if elems := ctx.ArrayElements(); elems != nil {
			items = elems.AllExpression()
		}
	case *rustparser.StructExpression_Context:
		expr := ctx.StructExpression()
		if expr == nil || expr.StructExprStruct() == nil {
			return
		}
		fields := expr.StructExprStruct().StructExprFields()
		if fields == nil {
			return
		}
		members := fields.AllStructExprField()
		if !budget.Reserve(b.FunctionBuilder, len(members)) {
			return
		}
		for _, field := range members {
			if _, discard := field.Expression().(*rustparser.UnderscoreExpressionContext); discard {
				continue
			}
			var key ssa.Value
			var name string
			if id := field.Identifier(); id != nil {
				name = id.GetText()
				key = b.EmitConstInst(name)
			} else if idx := field.TupleIndex(); idx != nil {
				key = b.tupleIndex(idx)
			} else {
				continue
			}
			v := b.ReadMemberCallValue(value, key)
			if target := field.Expression(); target != nil {
				b.projectAssignment(target, v, out, budget)
			} else if name != "" && v != nil {
				*out = append(*out, assignmentTarget{name: name, value: v})
			}
		}
		return
	default:
		*out = append(*out, assignmentTarget{expr: left, value: value})
		return
	}
	if !budget.Reserve(b.FunctionBuilder, len(items)) {
		return
	}
	index := 0
	for i, item := range items {
		if rest, ok := item.(*rustparser.RangeExpressionContext); ok && rest.DOTDOT() != nil && len(rest.AllExpression()) == 0 {
			size, known := b.indexed.Length(value)
			if !known || size < len(items)-1 {
				return
			}
			index = size - (len(items) - i - 1)
			continue
		}
		if _, discard := item.(*rustparser.UnderscoreExpressionContext); !discard {
			v := b.ReadMemberCallValue(value, b.EmitConstInst(int64(index)))
			b.projectAssignment(item, v, out, budget)
		}
		index++
	}
}

// Struct update evaluates the base after explicit initializers and
// transfers only fields not supplied by those initializers.
func (b *singleFileBuilder) copyRemainingFields(dst ssa.Value, base rustparser.IStructBaseContext) {
	if base == nil || base.Expression() == nil {
		return
	}
	src := b.VisitExpression(base.Expression())
	pairs := ssa.GetLastWinsMemberPairs(src)
	var budget ssa.AggregateCopyBudget
	if !budget.Reserve(b.FunctionBuilder, len(pairs)) {
		return
	}
	slots := maxCopySlots
	for _, p := range pairs {
		if _, set := ssa.GetLatestMemberByKey(dst, p.Key); set {
			continue
		}
		if p.Member == nil || !ssa.IsConstInst(p.Key) {
			continue
		}
		value := b.copyElements(p.Member, &slots)
		b.AssignVariable(b.CreateMemberCallVariable(dst, p.Key), value)
	}
}

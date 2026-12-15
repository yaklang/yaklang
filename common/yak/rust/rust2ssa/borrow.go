package rust2ssa

import (
	"github.com/yaklang/yaklang/common/utils"
	rustparser "github.com/yaklang/yaklang/common/yak/rust/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Borrow a place, evaluating its base and index once. For an rvalue
// temporary, keep the expression's data dependencies.
func (b *singleFileBuilder) borrow(raw rustparser.IExpressionContext) ssa.Value {
	var variable *ssa.Variable
	var obj, key ssa.Value
	switch e := raw.(type) {
	case *rustparser.PathExpression_Context:
		if e.PathExpression() != nil && e.PathExpression().PathInExpression() != nil && len(e.PathExpression().PathInExpression().AllPathExprSegment()) == 1 {
			variable = ssa.ReadVariableFromScopeAndParent(b.CurrentBlock.ScopeTable, rustPathName(e.PathExpression()))
		}
		if variable == nil {
			return b.VisitExpression(raw)
		}
	case *rustparser.GroupedExpressionContext:
		return b.borrow(e.Expression())
	case *rustparser.DereferenceExpressionContext:
		return b.VisitExpression(e.Expression())
	case *rustparser.FieldExpressionContext:
		obj = b.indirect(b.VisitExpression(e.Expression()))
		if e.Identifier() != nil {
			key = b.EmitConstInst(e.Identifier().GetText())
		}
	case *rustparser.IndexExpressionContext:
		obj = b.indirect(b.VisitExpression(e.Expression(0)))
		key = b.VisitExpression(e.Expression(1))
	case *rustparser.TupleIndexingExpressionContext:
		obj = b.indirect(b.VisitExpression(e.Expression()))
		key = b.tupleIndex(e.TupleIndex())
	default:
		return b.VisitExpression(raw)
	}
	if variable == nil {
		if utils.IsNil(obj) || utils.IsNil(key) {
			return obj
		}
		current := b.readIndex(obj, key)
		variable = b.CreateMemberCallVariable(obj, key, true)
		if variable == nil {
			return current
		}
	}
	ptr := b.EmitConstPointer(variable)
	if !utils.IsNil(ptr) && variable.IsMemberCall() {
		if b.borrowed == nil {
			b.borrowed = make(map[int64]*ssa.Variable)
		}
		b.borrowed[ptr.GetId()] = variable
	}
	return ptr
}

func (b *singleFileBuilder) indirect(value ssa.Value) ssa.Value {
	if utils.IsNil(value) || value.GetType() == nil || value.GetType().GetTypeKind() != ssa.PointerKind {
		return value
	}
	if target := b.borrowed[value.GetId()]; target != nil {
		obj, key := target.GetMemberCall()
		return b.readIndex(obj, key)
	}
	if p, ok := ssa.ToParameter(value); ok && !p.IsFreeValue {
		return b.ReadMemberCallValue(p, b.EmitConstInstPlaceholder("@value"))
	}
	if _, call := ssa.ToCall(value); call {
		return value
	}
	return b.GetOriginValue(value)
}

func (b *singleFileBuilder) indirectTarget(pointer ssa.Value) *ssa.Variable {
	if utils.IsNil(pointer) {
		return nil
	}
	if target := b.borrowed[pointer.GetId()]; target != nil {
		obj, key := target.GetMemberCall()
		return b.CreateMemberCallVariable(obj, key, true)
	}
	if p, ok := ssa.ToParameter(pointer); ok && !p.IsFreeValue && p.GetType() != nil && p.GetType().GetTypeKind() == ssa.PointerKind {
		return b.CreateMemberCallVariable(p, b.EmitConstInstPlaceholder("@value"))
	}
	if _, ok := ssa.GetLatestMemberByKeyString(pointer, "@pointer"); ok {
		return b.GetAndCreateOriginPointer(pointer)
	}
	return nil
}

// Returning the same reference on every exit keeps a caller-side place.
// The call itself is still emitted for rules matching the invocation.
func returnedReference(callee ssa.Value, args []ssa.Value) ssa.Value {
	fn, ok := ssa.ToFunction(callee)
	if !ok || len(fn.Return) == 0 || len(args) == 0 {
		return nil
	}
	var output ssa.Value
	for _, rid := range fn.Return {
		r, ok := fn.GetValueById(rid)
		if !ok {
			return nil
		}
		ret, ok := ssa.ToReturn(r)
		if !ok || len(ret.Results) != 1 {
			return nil
		}
		value, _ := fn.GetValueById(ret.Results[0])
		p, ok := ssa.ToParameter(value)
		if !ok || p.IsFreeValue || p.GetFunc() != fn || p.FormalParameterIndex < 0 || p.FormalParameterIndex >= len(args) || p.GetType() == nil || p.GetType().GetTypeKind() != ssa.PointerKind {
			return nil
		}
		actual := args[p.FormalParameterIndex]
		if actual == nil || actual.GetType() == nil || actual.GetType().GetTypeKind() != ssa.PointerKind || output != nil && output.GetId() != actual.GetId() {
			return nil
		}
		output = actual
	}
	return output
}

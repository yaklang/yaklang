package csharp2ssa

import (
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A generic iterator does not expose which tuple component was read.
// When all array elements are known, merge corresponding components,
// including nested tuples, before declaring the foreach variables.
func (b *singleFileBuilder) tupleIteration(value ssa.Value) ssa.Value {
	arr, ok := ssa.ToMake(value)
	if !ok || arr.Len <= 0 {
		return nil
	}
	n, ok := staticCollectionMakeLength(arr)
	if !ok || n == 0 {
		return nil
	}
	var budget ssa.AggregateCopyBudget
	if !budget.Reserve(b.FunctionBuilder, n) {
		return nil
	}
	rows := make(ssa.Values, n)
	for i := range rows {
		v, ok := ssa.GetLatestMemberByKey(value, ssa.NewConst(i))
		if !ok || utils.IsNil(v) {
			return nil
		}
		rows[i] = v
	}
	return b.mergeTupleRows(rows, &budget)
}

func (b *singleFileBuilder) mergeTupleRows(rows ssa.Values, budget *ssa.AggregateCopyBudget) ssa.Value {
	if len(rows) == 1 {
		return rows[0]
	}
	typ := ssa.UnderlyingObjectType(rows[0].GetType())
	if typ == nil || typ.Kind != ssa.TupleTypeKind || typ.Len < 1 {
		return b.mergeConstructorValues("foreach.item", rows)
	}
	for _, row := range rows[1:] {
		t := ssa.UnderlyingObjectType(row.GetType())
		if t == nil || t.Kind != typ.Kind || t.Len != typ.Len {
			return nil
		}
	}
	if !budget.Reserve(b.FunctionBuilder, len(rows)*typ.Len) {
		return nil
	}
	result := b.EmitEmptyContainer()
	if result == nil {
		return nil
	}
	result.SetTypeExact(typ)
	for i := 0; i < typ.Len; i++ {
		key := ssa.NewConst(i)
		column := make(ssa.Values, len(rows))
		for j, row := range rows {
			val, ok := ssa.GetLatestMemberByKey(row, key)
			if !ok || utils.IsNil(val) {
				return nil
			}
			column[j] = val
		}
		v := b.mergeTupleRows(column, budget)
		if utils.IsNil(v) {
			return nil
		}
		b.AssignVariable(b.CreateMemberCallVariable(result, b.EmitConstInst(i)), v)
	}
	return result
}

package scala2ssa

import (
	"strconv"

	scalaparser "github.com/yaklang/yaklang/common/yak/scala/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (b *singleFileBuilder) tupleKey(index int) ssa.Value {
	return b.EmitConstInst("_" + strconv.Itoa(index+1))
}

func (b *singleFileBuilder) tuple(items []scalaparser.IExprInParensContext) ssa.Value {
	values := make(ssa.Values, len(items))
	for i, item := range items {
		values[i] = b.visitExprInParens(item)
	}
	return b.tupleValues(values)
}

func (b *singleFileBuilder) tupleValues(items ssa.Values) ssa.Value {
	result := b.EmitEmptyContainer()
	typ := ssa.NewObjectType()
	typ.Kind = ssa.TupleTypeKind
	typ.Len = len(items)
	result.SetType(typ)
	for i, v := range items {
		if v == nil {
			continue
		}
		// A projected field (including Next.field) needs to retain the
		// receiver from which it was read after being put into the tuple.
		if v.GetOpcode() == ssa.SSAOpcodeUndefined && v.IsMember() {
			v = b.EmitTypeCast(v, v.GetType())
		}
		key := b.tupleKey(i)
		typ.AddField(key, v.GetType())
		b.AssignVariable(b.CreateMemberCallVariable(result, key), v)
	}
	return result
}

func (b *singleFileBuilder) bindPattern(pattern scalaparser.IPattern2Context, value ssa.Value) {
	if pattern == nil || value == nil {
		return
	}
	_, bindings := b.scalaPattern2Condition(value, pattern)
	for _, binding := range bindings {
		b.assignPatDefName(binding.Name, binding.Value)
	}
}

// A right-associative cons chain builds one indexed shape. Indexing
// every intermediate suffix instead would take quadratic space.
func (b *singleFileBuilder) prependList(heads ssa.Values, tail ssa.Value) ssa.Value {
	length, known := b.sequenceLength(tail)
	if known && b.shape(tail).name == "List" {
		// Lower the immutable chain as one sequence factory. It has one
		// argument per element and no artificial receiver alias between
		// the outer head and every element stored in its tail.
		for i := 0; i < length; i++ {
			heads = append(heads, b.sequenceElement(tail, i))
		}
		list := b.EmitCall(b.NewCall(b.EmitUndefined("::"), heads))
		b.bindSequence(list, "List", heads)
		return list
	}
	list := tail
	for i := len(heads) - 1; i >= 0; i-- {
		method := b.ReadMemberCallValue(list, b.EmitConstInst("::"))
		list = b.EmitCall(b.NewCall(method, []ssa.Value{heads[i]}))
	}
	return list
}

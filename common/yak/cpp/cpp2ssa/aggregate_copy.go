package cpp2ssa

import (
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Value-initialized records own embedded aggregate storage. Copy only
// materialized subobjects, leaving pointer and reference fields shared.
func (b *singleFileBuilder) copyRecord(src ssa.Value) ssa.Value {
	dst := b.CopyValue(src)
	if utils.IsNil(dst) || dst.GetId() == src.GetId() {
		return dst
	}
	dst.SetType(src.GetType())
	b.copySubobjects(dst, src, make(map[int64]bool), new(ssa.AggregateCopyBudget))
	return dst
}
func (b *singleFileBuilder) copySubobjects(dst, src ssa.Value, seen map[int64]bool, budget *ssa.AggregateCopyBudget) {
	if seen[src.GetId()] {
		return
	}
	seen[src.GetId()] = true
	defer delete(seen, src.GetId())
	class, ok := ssa.ToClassBluePrintType(src.GetType())
	if !ok {
		return
	}
	if !budget.Reserve(b.FunctionBuilder, len(b.aggregateFields[class])) {
		return
	}
	for _, field := range b.aggregateFields[class] {
		if field.reference {
			continue
		}
		if _, ok := ssa.ToClassBluePrintType(field.typ); !ok {
			continue
		}
		value, ok := ssa.GetLatestMemberByKeyString(src, field.name)
		if !ok || utils.IsNil(value) || seen[value.GetId()] {
			continue
		}
		if _, ok := ssa.ToMake(value); !ok {
			continue
		}
		child := b.CopyValue(value)
		if utils.IsNil(child) || child.GetId() == value.GetId() {
			continue
		}
		child.SetType(value.GetType())
		b.copySubobjects(child, value, seen, budget)
		b.AssignVariable(b.CreateMemberCallVariable(dst, b.EmitConstInst(field.name)), child)
	}
}

// All exits of a forwarding function must return the same record formal.
// A by-value result has independent storage. A returned reference to a
// reference parameter aliases the actual object of this invocation.
func (b *singleFileBuilder) bindRecordResult(call, callee ssa.Value, args []ssa.Value) ssa.Value {
	if utils.IsNil(call) {
		return call
	}
	fn, ok := ssa.ToFunction(callee)
	if !ok || len(fn.Return) == 0 {
		return call
	}
	p, ok := ssa.ToParameter(fn.CommonReturnValue())
	if !ok || p.IsFreeValue || p.Masked() {
		return call
	}
	pos := p.FormalParameterIndex
	if pos < 0 || pos >= len(args) || pos >= len(fn.Params) || fn.Params[pos] != p.GetId() {
		return call
	}
	arg := args[pos]
	if utils.IsNil(arg) {
		return call
	}
	class, ok := ssa.ToClassBluePrintType(arg.GetType())
	if !ok {
		return call
	}
	if b.recordReferences[fn] {
		if t := ssa.UnderlyingObjectType(p.GetType()); t != nil && t.Kind == ssa.PointerKind && t.FieldType == class {
			return arg
		}
		return call
	}
	if p.GetType() != class {
		return call
	}
	// Preserve an explicit replacement field. A formal read, unlike a
	// store, still takes its value from the original argument.
	for _, pair := range ssa.GetLastWinsMemberPairs(arg) {
		if _, ok := ssa.GetLatestMemberByKey(call, pair.Key); ok || !ssa.IsConstInst(pair.Key) {
			continue
		}
		value := pair.Member
		if field, ok := ssa.GetLatestMemberByKey(p, pair.Key); ok {
			if _, read := ssa.ToParameterMember(field); !read {
				if !ssa.IsConstInst(field) || len(fn.Return) > 1 {
					continue
				}
				value = field
			}
		}
		if _, makeValue := ssa.ToMake(value); makeValue {
			for _, f := range b.aggregateFields[class] {
				if f.name == ssa.GetKeyString(pair.Key) && !f.reference {
					if _, obj := ssa.ToClassBluePrintType(f.typ); obj {
						value = b.copyRecord(value)
					}
					break
				}
			}
		}
		b.AssignVariable(b.CreateMemberCallVariable(call, pair.Key), value)
	}
	return call
}

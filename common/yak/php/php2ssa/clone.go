package php2ssa

import (
	"slices"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A clone owns its properties. An object stored in one of them
// retains identity, while an array is copied by value.
func (y *builder) cloneObject(src ssa.Value) ssa.Value {
	if utils.IsNil(src) {
		return nil
	}
	if p, ok := ssa.ToParameter(src); ok && !p.IsFreeValue && p.GetFunc() == y.Function {
		dst := y.EmitTypeCast(p, p.GetType())
		if dst == nil {
			return nil
		}
		y.GetProgram().AnalysisCache.Store(cloneFormalKey(dst.GetId()), p.FormalParameterIndex)
		return dst
	}
	dst := y.EmitMakeWithoutType(nil, nil)
	if dst == nil {
		return nil
	}
	dst.SetTypeExact(src.GetType())
	y.copyCloneFields(dst, src)
	return dst
}

type cloneFormalKey int64

// For a direct return of a cloned parameter, the actual fields
// are only known at the call site. Leave more complex functions
// with their own IR to avoid replaying effects at the wrong point.
func (y *builder) materializeReturnClone(result *ssa.Call) {
	if result == nil || result.IsEllipsis {
		return
	}
	v, ok := result.GetValueById(result.Method)
	if !ok || utils.IsNil(v) {
		return
	}
	fn, ok := ssa.ToFunction(v)
	if !ok {
		if typ, ok := ssa.ToFunctionType(v.GetType()); ok && typ.HasReceiver() {
			fn = typ.This
		}
		if fn == nil {
			obj, key := ssa.GetLatestObject(v), ssa.GetLatestKey(v)
			if utils.IsNil(obj) || utils.IsNil(key) || len(result.Args) == 0 || obj.GetId() != result.Args[0] {
				return
			}
			bp, ok := ssa.ToBluePrintType(obj.GetType())
			if !ok {
				return
			}
			fn, _ = ssa.ToFunction(bp.GetNormalMethod(ssa.GetKeyString(key)))
		}
		if fn == nil {
			return
		}
	}

	if !fn.IsFinished() || len(fn.Return) != 1 || len(fn.Blocks) != 1 {
		return
	}
	ret := fn.CommonReturnValue()
	if utils.IsNil(ret) {
		return
	}
	index, ok := fn.GetProgram().AnalysisCache.Load(cloneFormalKey(ret.GetId()))
	if !ok {
		return
	}
	i := index.(int)
	block, ok := fn.GetBasicBlockByID(fn.Blocks[0])
	if !ok || block == nil || i < 0 || i >= len(result.Args) {
		return
	}

	if len(block.Insts) != 2 || block.Insts[0] != ret.GetId() || block.Insts[1] != fn.Return[0] {
		return
	}
	src, ok := result.GetValueById(result.Args[i])
	if !ok || utils.IsNil(src) {
		return
	}
	result.BindInput(ssa.ProjectedReceiverBinding, src)
	result.SetTypeExact(src.GetType())
	y.copyCloneFields(result, src)
}

func (y *builder) copyCloneFields(dst, src ssa.Value) {
	type pair struct{ to, from ssa.Value }
	queue := []pair{{dst, src}}
	var budget ssa.AggregateCopyBudget
	for len(queue) > 0 {
		item := queue[0]
		queue = queue[1:]
		pairs := ssa.GetLastWinsMemberPairs(item.from)
		if !budget.Reserve(y.FunctionBuilder, len(pairs)) {
			return
		}
		if _, phi := ssa.ToPhi(item.from); phi {
			if bp, ok := ssa.ToBluePrintType(item.from.GetType()); ok && bp.NormalMember != nil {
				seen := map[string]bool{}
				for _, pair := range pairs {
					seen[ssa.GetKeyString(pair.Key)] = true
				}
				var keys []string
				within := true
				bp.NormalMember.ForEach(func(name string, _ []ssa.Value) bool {
					if !seen[name] {
						if !budget.Reserve(y.FunctionBuilder, 1) {
							within = false
							return false
						}
						keys = append(keys, name)
					}
					return true
				})
				if !within {
					return
				}
				slices.Sort(keys)
				for _, name := range keys {
					key := y.EmitConstInstPlaceholder(name)
					member := y.ReadMemberCallValue(item.from, key)
					if !utils.IsNil(member) {
						pairs = append(pairs, ssa.MemberPair{Key: key, Member: member})
					}
				}
			}
		}

		for _, field := range pairs {
			if utils.IsNil(field.Member) || utils.IsNil(field.Key) {
				continue
			}
			member := field.Member
			// A reference with only one remaining location has no peer on
			// the source side. Copy its value instead of creating a new alias.
			if ref := y.sharedCell(item.from, field.Key); ref != nil && (ref.name != "" || len(ref.members) > 1) {
				if k, ok := phpSlotKey(item.to, field.Key); ok {
					y.attachCell(item.to, field.Key, k, ref)
				}
			} else if y.isArray(member) {
				fresh := y.freshArray()
				if fresh == nil {
					return
				}
				queue = append(queue, pair{fresh, member})
				member = fresh
			}
			if slot := y.CreateMemberCallVariable(item.to, field.Key); slot != nil {
				y.AssignVariable(slot, member)
			}
		}
	}
	if bp, ok := ssa.ToBluePrintType(src.GetType()); ok && !utils.IsNil(bp.GetNormalMethod("__clone")) {
		method := y.ReadMemberCallMethod(dst, y.EmitConstInstPlaceholder("__clone"))
		if !utils.IsNil(method) {
			y.EmitCall(y.NewCall(method, nil))
		}
	}
}

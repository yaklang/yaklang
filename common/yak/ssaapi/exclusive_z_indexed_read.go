package ssaapi

import (
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"math"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A symbolic element read has no single source. Track reaching stores in
// the member history, not the final state of the whole container. A later
// overwrite must not change the result of the earlier read.
func symbolicElement(key, member ssa.Value) bool {
	if utils.IsNil(key) || utils.IsNil(member) || key.GetOpcode() == ssa.SSAOpcodeConstInst {
		return false
	}
	u, ok := ssa.ToUndefined(member)
	return ok && (u.Kind == ssa.UndefinedMemberValid || u.Kind == ssa.UndefinedMemberInValid)
}

// mayIndex is conservative outside the simple integral domains used here.
// Do not assume a signed remainder is nonnegative.
func mayIndex(key ssa.Value, slot int64) bool {
	for depth := 0; depth < 4; depth++ {
		op, ok := ssa.ToBinOp(key)
		if !ok {
			return true
		}
		x, _ := op.GetValueById(op.X)
		y, _ := op.GetValueById(op.Y)
		if utils.IsNil(x) || utils.IsNil(y) {
			return true
		}
		c, ok := projectionIndex(y)
		if !ok && (op.Op == ssa.OpAnd || op.Op == ssa.OpAdd) {
			x, y = y, x
			c, ok = projectionIndex(y)
		}
		if !ok {
			return true
		}
		switch op.Op {
		case ssa.OpAnd:
			return c < 0 || slot&^c == 0
		case ssa.OpMod:
			if c == math.MinInt64 || c == 0 {
				return true
			}
			if c < 0 {
				c = -c
			}
			return slot > -c && slot < c
		case ssa.OpAdd, ssa.OpSub:
			if op.Op == ssa.OpSub {
				if c == math.MinInt64 {
					return true
				}
				c = -c
			}
			if c > 0 && slot < math.MinInt64+c || c < 0 && slot > math.MaxInt64+c {
				return true
			}
			slot -= c
			key = x
		default:
			return true
		}
	}
	return true
}

// Keep order across evictions during a descent. A plain numeric array
// without symbolic loads needs no second scan or retained value list.
// Heterogeneous keys and unresolved dynamic stores use the generic path.
func (actx *AnalyzeContext) indexedHistory(v *Value) []ssa.MemberPair {
	raw := v.getValue()
	k := resolvedInstKey{raw.GetProgram(), raw.GetId()}
	if history, ok := actx.indexedReads[k]; ok {
		return history
	}
	if actx.indexedReads == nil {
		actx.indexedReads = make(map[resolvedInstKey][]ssa.MemberPair)
	}
	pairs := ssa.GetMemberPairs(raw)
	actx.traceObjectExpansion(len(pairs))
	concrete, read := false, false
	for _, p := range pairs {
		if _, ok := projectionIndex(p.Key); ok {
			concrete = true
			continue
		}
		if !symbolicElement(p.Key, p.Member) {
			concrete = false
			break
		}
		read = true
	}
	if !concrete || !read {
		pairs = nil
	}
	actx.indexedReads[k] = pairs
	return pairs
}

// An unresolved value explicitly stored in a map literal defines its slot.
// Walking the whole map would mix in siblings and revisit the same read.
// An undefined member synthesized for a missing key is not a stored value.
func storedMapInput(m *ssa.Make, key, read *Value) bool {
	if key == nil || !key.IsConstInst() || read == nil || !read.IsUndefined() {
		return false
	}
	u, ok := ssa.ToUndefined(read.getValue())
	if !ok || (u.Kind != ssa.UndefinedValueInValid && u.Kind != ssa.UndefinedValueValid) {
		return false
	}
	stored, ok := ssa.GetLatestMemberByKey(m, key.getValue())
	return ok && ssa.SameValue(stored, u)
}

func (v *Value) indexedInputs(actx *AnalyzeContext, key, read *Value, opt ...OperationOption) (Values, bool) {
	if !actx.HasUntilNode() || key == nil || read == nil {
		return nil, false
	}
	if i, ok := projectionIndex(key.getValue()); ok && i >= 0 && read.IsUndefined() && (v.GetTypeKind() == ssa.SliceTypeKind || v.GetTypeKind() == ssa.BytesTypeKind) {
		allocation, ok := ssa.ToMake(v.getValue())
		if ok && allocation.GetProgram() != nil && allocation.GetProgram().Language == ssaconfig.GO && allocation.GetParent() <= 0 {
			// Before any store to this slot it has the element's zero value.
			// An unresolved or dynamic write keeps the conservative fallback.
			for _, p := range ssa.GetMemberPairs(allocation) {
				if ssa.SameValue(p.Member, read.getValue()) && ssa.SameValue(p.Key, key.getValue()) {
					return nil, true
				}
				if slot, ok := projectionIndex(p.Key); !ok || i == slot {
					break
				}
			}
		}
	}
	if !symbolicElement(key.getValue(), read.getValue()) {
		return nil, false
	}
	pairs := actx.indexedHistory(v)
	end := -1
	for i, p := range pairs {
		if p.Member.GetId() == read.GetId() && p.Key.GetId() == key.GetId() {
			end = i
			break
		}
	}
	if end < 0 {
		return nil, false
	}

	var out Values
	seen := make(map[int64]bool)
	for i := end - 1; i >= 0; i-- {
		p := pairs[i]
		slot, ok := projectionIndex(p.Key)
		if !ok || seen[slot] {
			continue
		}
		seen[slot] = true
		if !mayIndex(key.getValue(), slot) {
			continue
		}
		m := v.NewValue(p.Member)
		if actx.pushObject(v, v.NewValue(p.Key), m) == nil {
			out = append(out, m.getTopDefs(actx, opt...)...)
			actx.popObject()
		}
	}
	return out, true
}

func (v *Value) indexedUses(actx *AnalyzeContext, key, member *Value, opt ...OperationOption) Values {
	if !actx.HasUntilNode() || key == nil || member == nil || !v.IsMake() {
		return nil
	}
	slot, ok := projectionIndex(key.getValue())
	if !ok {
		return nil
	}
	var out Values
	live := false
	for _, p := range actx.indexedHistory(v) {
		if i, ok := projectionIndex(p.Key); ok {
			if i == slot {
				live = p.Member.GetId() == member.GetId()
			}
			continue
		}
		if !live || !symbolicElement(p.Key, p.Member) || !mayIndex(p.Key, slot) {
			continue
		}
		m := v.NewValue(p.Member)
		if actx.pushObject(v, v.NewValue(p.Key), m) == nil {
			out = append(out, m.getBottomUses(actx, opt...)...)
			actx.popObject()
		}
	}
	return out
}

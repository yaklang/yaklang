package lifetime

import (
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// PointsTo returns values that seed may point to. The object set is computed
// by the alias package from facts recorded during SSA construction.
func PointsTo(prog *ssa.Program, seed ssa.Value) []ssa.Value {
	if prog == nil || seed == nil || seed.GetId() <= 0 {
		return nil
	}
	owner := seed.GetProgram()
	if owner == nil {
		owner = prog
	}
	objects := owner.Memory()
	aliases := owner.Alias()
	set := aliases.PointsTo(objects, seed.GetId())
	if pid := paramObjectID(seed); pid > 0 {
		for id := range aliases.PointsTo(objects, pid) {
			set[id] = struct{}{}
		}
	}
	return resolveObjectIDs(prog, set)
}

// PointsToRelated returns pointed-to objects for any of the seeds.
func PointsToRelated(prog *ssa.Program, seeds []ssa.Value) []ssa.Value {
	seen := make(map[int64]struct{})
	var out []ssa.Value
	for _, s := range seeds {
		for _, v := range PointsTo(prog, s) {
			if v == nil || v.GetId() <= 0 {
				continue
			}
			if _, ok := seen[v.GetId()]; ok {
				continue
			}
			seen[v.GetId()] = struct{}{}
			out = append(out, v)
		}
	}
	return out
}

// MayAlias reports whether a and b may refer to a common object. It is
// conservative: unresolved values return true.
func MayAlias(prog *ssa.Program, a, b ssa.Value) bool {
	if a == nil || b == nil {
		return false
	}
	if a.GetId() > 0 && a.GetId() == b.GetId() {
		return true
	}
	ownerA, ownerB := a.GetProgram(), b.GetProgram()
	if ownerA == nil {
		ownerA = prog
	}
	if ownerB == nil {
		ownerB = prog
	}
	if ownerA != ownerB {
		return true
	}
	objects := ownerA.Memory()
	aliases := ownerA.Alias()
	if aliases.MayAlias(objects, a.GetId(), b.GetId()) {
		return true
	}
	if pa, pb := paramObjectID(a), paramObjectID(b); pa > 0 && pb > 0 {
		return aliases.MayAlias(objects, pa, pb)
	}
	return false
}

// AliasesOf returns seeds that may-alias againstTarget.
func AliasesOf(prog *ssa.Program, seeds []ssa.Value, against []ssa.Value) []ssa.Value {
	if len(seeds) == 0 || len(against) == 0 {
		return nil
	}
	var out []ssa.Value
	seen := make(map[int64]struct{})
	for _, s := range seeds {
		if s == nil || s.GetId() <= 0 {
			continue
		}
		hit := false
		for _, t := range against {
			if MayAlias(prog, s, t) {
				hit = true
				break
			}
		}
		if !hit {
			continue
		}
		if _, ok := seen[s.GetId()]; ok {
			continue
		}
		seen[s.GetId()] = struct{}{}
		out = append(out, s)
	}
	return out
}

func resolveObjectIDs(prog *ssa.Program, objs map[int64]struct{}) []ssa.Value {
	var out []ssa.Value
	seen := make(map[int64]struct{})
	for oid := range objs {
		if oid <= 0 {
			continue
		}
		if _, ok := seen[oid]; ok {
			continue
		}
		seen[oid] = struct{}{}
		if v := resolveProgValue(prog, oid); v != nil {
			out = append(out, v)
		}
	}
	return out
}

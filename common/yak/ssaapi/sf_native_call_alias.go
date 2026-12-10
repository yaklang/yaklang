package ssaapi

import (
	"strings"

	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// NativeCall_PointsTo returns may-points-to objects of the receiver pointers.
// Usage:
//   - $p<pointsTo()> as $obj
const NativeCall_PointsTo = "pointsTo"

// NativeCall_Aliases keeps receiver values that may alias target.
// Usage:
//   - $a<aliases(target=$b)> as $hit
const NativeCall_Aliases = "aliases"

func nativeCallPointsTo(vs sfvm.Values, frame *sfvm.SFFrame, params *sfvm.NativeCallActualParams) (bool, sfvm.Values, error) {
	prog, err := fetchProgram(vs)
	if err != nil || prog == nil || prog.Program == nil {
		return false, sfvm.NewEmptyValues(), utils.Errorf("pointsTo: no program context: %v", err)
	}
	if ok, reason := prog.MemoryFactsCoverage(); !ok {
		return false, sfvm.NewEmptyValues(), memoryFactsUnavailableError("pointsTo", reason)
	}
	targetSeeds, targetSpecified := resolveLifetimeTargetSeeds(frame, params)
	seeds := collectSSAValues(vs)
	if targetSpecified {
		seeds = targetSeeds
	}
	if len(seeds) == 0 {
		return false, sfvm.NewEmptyValues(), nil
	}
	vals := aliasPointsTo(prog, seeds)
	id2val, results := ssaValuesToSFVM(prog, vals)
	if !targetSpecified {
		propagateRelatedSSAAnchors(vs, func(inner ssa.Value) []ssa.Value {
			return aliasPointsTo(prog, []ssa.Value{inner})
		}, id2val, frame, NativeCall_PointsTo)
	}
	return finishLifetimeSFVM(results)
}

func nativeCallAliases(vs sfvm.Values, frame *sfvm.SFFrame, params *sfvm.NativeCallActualParams) (bool, sfvm.Values, error) {
	prog, err := fetchProgram(vs)
	if err != nil || prog == nil || prog.Program == nil {
		return false, sfvm.NewEmptyValues(), utils.Errorf("aliases: no program context: %v", err)
	}
	if ok, reason := prog.MemoryFactsCoverage(); !ok {
		return false, sfvm.NewEmptyValues(), memoryFactsUnavailableError("aliases", reason)
	}
	seeds := collectSSAValues(vs)
	against, specified := resolveLifetimeTargetSeeds(frame, params)
	if !specified {
		// Also accept against= / alias=
		if params != nil {
			raw := strings.TrimSpace(params.GetString("against", "alias"))
			if raw != "" {
				name := strings.TrimPrefix(raw, "$")
				if name != "" && frame != nil {
					if vals, ok := frame.GetSymbolByName(name); ok {
						against = collectSSAValues(vals)
						specified = true
					}
				}
			}
		}
	}
	if !specified || len(against) == 0 || len(seeds) == 0 {
		return false, sfvm.NewEmptyValues(), nil
	}
	vals := aliasValuesOf(prog, seeds, against)
	id2val, results := ssaValuesToSFVM(prog, vals)
	propagateRelatedSSAAnchors(vs, func(inner ssa.Value) []ssa.Value {
		return aliasValuesOf(prog, []ssa.Value{inner}, against)
	}, id2val, frame, NativeCall_Aliases)
	if frame != nil {
		for _, a := range against {
			av := newSSAPredecessor(prog, a)
			if av == nil {
				continue
			}
			for _, r := range results {
				rv, ok := r.(*Value)
				if !ok || rv == nil {
					continue
				}
				appendLifetimePredecessor(rv, av, frame, NativeCall_Aliases+":target")
			}
		}
	}
	return finishLifetimeSFVM(results)
}

// aliasPointsTo resolves object IDs from the relational memory facts.
func aliasPointsTo(prog *Program, seeds []ssa.Value) []ssa.Value {
	if prog == nil || prog.Program == nil {
		return nil
	}
	seen := make(map[int64]struct{})
	out := make([]ssa.Value, 0, len(seeds))
	addPlace := func(place ssa.ResolvedPlace) {
		if place.ObjectID <= 0 {
			return
		}
		if _, ok := seen[place.ObjectID]; ok {
			return
		}
		inst, ok := prog.Program.GetInstructionById(place.ObjectID)
		if !ok || inst == nil {
			return
		}
		value, ok := inst.(ssa.Value)
		if !ok || value == nil {
			return
		}
		seen[place.ObjectID] = struct{}{}
		out = append(out, value)
	}
	for _, seed := range seeds {
		if seed == nil || seed.GetId() <= 0 {
			continue
		}
		for _, place := range prog.Program.ResolvePlaces(seed.GetId()) {
			addPlace(place)
		}
		if pid := aliasParamObject(seed); pid > 0 {
			for _, place := range prog.Program.ResolvePlaces(pid) {
				addPlace(place)
			}
		}
	}
	return out
}

func aliasValuesOf(prog *Program, seeds, against []ssa.Value) []ssa.Value {
	if prog == nil || prog.Program == nil {
		return nil
	}
	var out []ssa.Value
	seen := make(map[int64]struct{})
	for _, seed := range seeds {
		if seed == nil || seed.GetId() <= 0 {
			continue
		}
		if _, ok := seen[seed.GetId()]; ok {
			continue
		}
		seedPlaces := prog.Program.ResolvePlaces(seed.GetId())
		if len(seedPlaces) == 0 {
			continue
		}
		for _, target := range against {
			if target == nil || target.GetId() <= 0 {
				continue
			}
			if placesAlias(seedPlaces, prog.Program.ResolvePlaces(target.GetId())) {
				seen[seed.GetId()] = struct{}{}
				out = append(out, seed)
				break
			}
		}
	}
	return out
}

// placesAlias reports whether two place sets share a root object. Byte
// intervals distinguish sibling fields of a struct, while a union makes every
// field start at offset 0.
func placesAlias(left, right []ssa.ResolvedPlace) bool {
	for _, l := range left {
		for _, r := range right {
			if l.ObjectID <= 0 || l.ObjectID != r.ObjectID {
				continue
			}
			if !l.Exact || !r.Exact || l.Overlaps(r) {
				return true
			}
		}
	}
	return false
}

// aliasParamObject resolves the parameter object that owns a parameter member.
func aliasParamObject(v ssa.Value) int64 {
	if v == nil {
		return 0
	}
	if p, ok := ssa.ToParameter(v); ok && p != nil && !p.IsFreeValue {
		return p.GetId()
	}
	for depth := 0; v != nil && v.IsMember() && depth < 4; depth++ {
		obj := v.GetObject()
		if obj == nil {
			return 0
		}
		if p, ok := ssa.ToParameter(obj); ok && p != nil && !p.IsFreeValue {
			return p.GetId()
		}
		v = obj
	}
	return 0
}

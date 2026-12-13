package ssa

import (
	"sort"
	"strconv"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// ResolvedPlace is the normalized abstract memory location of a pointer-like
// value: the root object plus the byte interval it projects.
//
// A place is exact when every projection on the path has a compile-time known
// offset. May-alias answers only need the object id; out-of-bounds and
// union-overlap answers need the interval.
type ResolvedPlace struct {
	ObjectID int64
	Start    int64
	End      int64
	Exact    bool
	// Key is the last named field projection, when the path has one.
	Key string
	// Path lists projections from the root object outwards.
	Path []string
}

// Overlaps reports whether two places touch at least one common byte.
func (p ResolvedPlace) Overlaps(other ResolvedPlace) bool {
	if p.ObjectID <= 0 || p.ObjectID != other.ObjectID {
		return false
	}
	pEnd := p.End
	if pEnd <= p.Start {
		pEnd = p.Start + 1
	}
	otherEnd := other.End
	if otherEnd <= other.Start {
		otherEnd = other.Start + 1
	}
	return p.Start < otherEnd && other.Start < pEnd
}

// Contains reports whether the place covers byteOffset..byteOffset+width.
func (p ResolvedPlace) Contains(byteOffset, width int64) bool {
	if p.ObjectID <= 0 || byteOffset < p.Start {
		return false
	}
	if width <= 0 {
		width = 1
	}
	end := p.End
	if end <= p.Start {
		end = p.Start + 1
	}
	return byteOffset+width <= end
}

const maxResolvePlaceSteps = 512

type placeWalkState struct {
	visiting map[int64]struct{}
	memo     map[int64][]ResolvedPlace
	steps    int
	results  []ResolvedPlace
	seen     map[string]struct{}
}

// ResolvePlaces normalizes valueID to its abstract memory locations. The walk
// follows SSA copies/phis, Member-SSA projections and the supplementary
// AddrOf/FieldAddr/PtrOffset/Reference alias edges recorded by the frontends.
func (p *Program) ResolvePlaces(valueID int64) []ResolvedPlace {
	if p == nil || valueID <= 0 {
		return nil
	}
	state := &placeWalkState{
		visiting: make(map[int64]struct{}),
		memo:     make(map[int64][]ResolvedPlace),
		seen:     make(map[string]struct{}),
	}
	basePlaces, _ := p.resolveBasePlaces(valueID, state, 0)
	for _, place := range basePlaces {
		p.addResolvedPlace(state, place)
	}
	out := state.results
	sort.Slice(out, func(i, j int) bool {
		if out[i].ObjectID != out[j].ObjectID {
			return out[i].ObjectID < out[j].ObjectID
		}
		if out[i].Start != out[j].Start {
			return out[i].Start < out[j].Start
		}
		return out[i].End < out[j].End
	})
	return out
}

// ResolvePlace returns the single canonical place of valueID when one exists.
func (p *Program) ResolvePlace(valueID int64) (ResolvedPlace, bool) {
	places := p.ResolvePlaces(valueID)
	if len(places) == 0 {
		return ResolvedPlace{}, false
	}
	return places[0], true
}

func (p *Program) addResolvedPlace(state *placeWalkState, place ResolvedPlace) {
	if state == nil || place.ObjectID <= 0 {
		return
	}
	width := place.End - place.Start
	if width <= 0 {
		width = 1
	}
	if place.Start < 0 {
		place.Start = 0
	}
	place.End = place.Start + width
	key := strconv.FormatInt(place.ObjectID, 10) + ":" +
		strconv.FormatInt(place.Start, 10) + ":" + strconv.FormatInt(place.End, 10) + ":" + place.Key
	if _, ok := state.seen[key]; ok {
		return
	}
	state.seen[key] = struct{}{}
	state.results = append(state.results, place)
}

func isPointerDerivationEdge(kind ssadb.AliasEdgeKind) bool {
	switch kind {
	case ssadb.AliasEdgeAddrOf, ssadb.AliasEdgeFieldAddr, ssadb.AliasEdgePtrOffset, ssadb.AliasEdgeReference:
		return true
	default:
		return false
	}
}

func shiftResolvedPlace(base ResolvedPlace, delta, width int64, exact bool, key string, pathPrefix []string) ResolvedPlace {
	start := base.Start + delta
	w := width
	if w <= 0 {
		w = base.End - base.Start
	}
	if w <= 0 {
		w = 1
	}
	mergedKey := key
	if mergedKey == "" {
		mergedKey = base.Key
	}
	var mergedPath []string
	if len(base.Path) > 0 || len(pathPrefix) > 0 {
		mergedPath = make([]string, 0, len(base.Path)+len(pathPrefix))
		mergedPath = append(mergedPath, base.Path...)
		mergedPath = append(mergedPath, pathPrefix...)
	}
	return ResolvedPlace{
		ObjectID: base.ObjectID,
		Start:    start,
		End:      start + w,
		Exact:    base.Exact && exact,
		Key:      mergedKey,
		Path:     mergedPath,
	}
}

func dedupResolvedPlaces(in []ResolvedPlace) []ResolvedPlace {
	if len(in) <= 1 {
		return in
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]ResolvedPlace, 0, len(in))
	for _, place := range in {
		if place.ObjectID <= 0 {
			continue
		}
		if place.End <= place.Start {
			place.End = place.Start + 1
		}
		k := strconv.FormatInt(place.ObjectID, 10) + ":" +
			strconv.FormatInt(place.Start, 10) + ":" + strconv.FormatInt(place.End, 10) + ":" + place.Key
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, place)
	}
	return out
}

func (p *Program) resolveBasePlaces(valueID int64, state *placeWalkState, depth int) ([]ResolvedPlace, bool) {
	if valueID <= 0 || depth > 32 || state == nil {
		return nil, false
	}
	if cached, ok := state.memo[valueID]; ok {
		return cached, false
	}
	if _, ok := state.visiting[valueID]; ok {
		return nil, true
	}
	state.steps++
	if state.steps > maxResolvePlaceSteps {
		return nil, true
	}
	state.visiting[valueID] = struct{}{}
	defer delete(state.visiting, valueID)

	width := int64(0)
	inst, instOK := p.GetInstructionById(valueID)
	if instOK && !utils.IsNil(inst) {
		if v, ok := inst.(Value); ok && !utils.IsNil(v) && v.GetType() != nil {
			width = ComputeTypeByteWidth(v.GetType())
		}
	}
	if width <= 0 {
		width = 1
	}

	store := p.MemFacts()
	if obj, ok := store.GetObject(valueID); ok && obj != nil {
		res := []ResolvedPlace{{
			ObjectID: valueID,
			Start:    0,
			End:      width,
			Exact:    true,
		}}
		state.memo[valueID] = res
		return res, false
	}

	if !instOK || utils.IsNil(inst) {
		state.memo[valueID] = nil
		return nil, false
	}

	if v, ok := inst.(Value); ok && !utils.IsNil(v) && v.IsMember() {
		obj := v.GetObject()
		objKey := v.GetKey()
		var out []ResolvedPlace
		hitCycle := false
		if !utils.IsNil(obj) && obj.GetId() > 0 {
			fieldName := ""
			fieldOffset := int64(0)
			fieldWidth := width
			if !utils.IsNil(objKey) {
				fieldName = GetKeyString(objKey)
			}
			layout := ComputeTypeByteLayout(targetObjectType(obj))
			if layout != nil && fieldName != "" {
				if f, ok := layout.LookupField(fieldName); ok {
					fieldOffset = f.Offset
					fieldWidth = f.Size
				}
			}
			sub, cyc := p.resolveBasePlaces(obj.GetId(), state, depth+1)
			hitCycle = hitCycle || cyc
			var pathSuffix []string
			if fieldName != "" {
				pathSuffix = []string{fieldName}
			}
			for _, bp := range sub {
				out = append(out, shiftResolvedPlace(bp, fieldOffset, fieldWidth, true, fieldName, pathSuffix))
			}
		}
		out = dedupResolvedPlaces(out)
		if !hitCycle && state.steps <= maxResolvePlaceSteps {
			state.memo[valueID] = out
		}
		return out, hitCycle
	}

	// Only follow pointer-derivation edges; AliasEdgeIndirectStore records a
	// value written into memory (*p = arg1) and must never conflate p with arg1.
	edges := store.AliasEdgesByDst(valueID)
	var out []ResolvedPlace
	handledPtrEdges := 0
	hitCycle := false
	for _, edge := range edges {
		if edge == nil || !isPointerDerivationEdge(ssadb.AliasEdgeKind(edge.EdgeKind)) {
			continue
		}
		handledPtrEdges++
		edgeExact := (ssadb.AliasEdgeFlags(edge.Flags) & ssadb.AliasEdgeFlagOffsetKnown) != 0
		edgeWidth := edge.ByteWidth
		if edgeWidth <= 0 {
			edgeWidth = width
		}
		var pathSuffix []string
		if edge.FieldKey != "" {
			pathSuffix = []string{edge.FieldKey}
		} else if edge.ConstOffset != 0 {
			pathSuffix = []string{"@" + strconv.FormatInt(edge.ConstOffset, 10)}
		}
		sub, cyc := p.resolveBasePlaces(edge.SrcID, state, depth+1)
		hitCycle = hitCycle || cyc
		for _, bp := range sub {
			out = append(out, shiftResolvedPlace(bp, edge.ConstOffset, edgeWidth, edgeExact, edge.FieldKey, pathSuffix))
		}
	}
	if handledPtrEdges > 0 {
		out = dedupResolvedPlaces(out)
		if !hitCycle && state.steps <= maxResolvePlaceSteps {
			state.memo[valueID] = out
		}
		return out, hitCycle
	}

	// Handle BinOp BEFORE v.HasValues(): BinOp implements HasValues() by
	// returning X and Y, which previously walked base at offset 0 (dropping
	// delta!) AND then walked base again at offset+delta.
	if bin, ok := ToBinOp(inst); ok && bin != nil {
		base, delta, known := binPointerBase(bin)
		if base > 0 {
			sub, cyc := p.resolveBasePlaces(base, state, depth+1)
			hitCycle = hitCycle || cyc
			for _, bp := range sub {
				out = append(out, shiftResolvedPlace(bp, delta, width, known, "", nil))
			}
		} else if bin.Op == OpAdd || bin.Op == OpSub {
			// Dynamic pointer arithmetic (e.g. base + idx): follow non-constant
			// operand(s) once with unknown offset so indexed accesses still map
			// to their base object without doubling or polluting constant offsets.
			if bin.X > 0 {
				if xVal, xOK := bin.GetValueById(bin.X); xOK && !utils.IsNil(xVal) {
					if _, isConst := EvalConstIntValue(xVal); !isConst {
						sub, cyc := p.resolveBasePlaces(bin.X, state, depth+1)
						hitCycle = hitCycle || cyc
						for _, bp := range sub {
							out = append(out, shiftResolvedPlace(bp, 0, width, false, "", nil))
						}
					}
				}
			}
			if bin.Op == OpAdd && len(out) == 0 && bin.Y > 0 {
				if yVal, yOK := bin.GetValueById(bin.Y); yOK && !utils.IsNil(yVal) {
					if _, isConst := EvalConstIntValue(yVal); !isConst {
						sub, cyc := p.resolveBasePlaces(bin.Y, state, depth+1)
						hitCycle = hitCycle || cyc
						for _, bp := range sub {
							out = append(out, shiftResolvedPlace(bp, 0, width, false, "", nil))
						}
					}
				}
			}
		}
		out = dedupResolvedPlaces(out)
		if !hitCycle && state.steps <= maxResolvePlaceSteps {
			state.memo[valueID] = out
		}
		return out, hitCycle
	}

	if v, ok := inst.(Value); ok && !utils.IsNil(v) && v.HasValues() {
		for _, def := range v.GetValues() {
			if utils.IsNil(def) || def.GetId() <= 0 {
				continue
			}
			sub, cyc := p.resolveBasePlaces(def.GetId(), state, depth+1)
			hitCycle = hitCycle || cyc
			for _, bp := range sub {
				out = append(out, shiftResolvedPlace(bp, 0, width, true, "", nil))
			}
		}
	}

	if param, ok := ToParameter(inst); ok && param != nil && !param.IsFreeValue {
		out = append(out, ResolvedPlace{
			ObjectID: param.GetId(),
			Start:    0,
			End:      width,
			Exact:    true,
		})
	}

	out = dedupResolvedPlaces(out)
	if !hitCycle && state.steps <= maxResolvePlaceSteps {
		state.memo[valueID] = out
	}
	return out, hitCycle
}

func isAddressLikeKind(kind TypeKind) bool {
	switch kind {
	case PointerKind, SliceTypeKind, StringTypeKind, NumberTypeKind, AnyTypeKind:
		return true
	default:
		return false
	}
}

// binPointerBase decomposes `base +/- constant` pointer arithmetic (including
// integer-typed address arithmetic produced by binary frontends).
func binPointerBase(bin *BinOp) (baseID int64, delta int64, known bool) {
	if bin == nil || (bin.Op != OpAdd && bin.Op != OpSub) {
		return 0, 0, false
	}
	left, leftOK := bin.GetValueById(bin.X)
	right, rightOK := bin.GetValueById(bin.Y)
	if !leftOK || utils.IsNil(left) || !rightOK || utils.IsNil(right) {
		return 0, 0, false
	}
	if index, ok := EvalConstIntValue(right); ok {
		if left.GetType() == nil || isAddressLikeKind(left.GetType().GetTypeKind()) {
			stride, _ := resolveElementStride(left, nil)
			if stride <= 0 {
				stride = 1
			}
			delta = index * stride
			if bin.Op == OpSub {
				delta = -delta
			}
			return left.GetId(), delta, true
		}
	}
	if bin.Op == OpAdd {
		if index, ok := EvalConstIntValue(left); ok {
			if right.GetType() == nil || isAddressLikeKind(right.GetType().GetTypeKind()) {
				stride, _ := resolveElementStride(right, nil)
				if stride <= 0 {
					stride = 1
				}
				return right.GetId(), index * stride, true
			}
		}
	}
	return 0, 0, false
}

// InstructionCoordinates exposes the (func, block, inst_order) of an
// instruction for fact writers outside the ssa package.
func InstructionCoordinates(inst Instruction) (funcID, blockID, instOrder int64) {
	return instCoordinates(inst)
}

// MemIndirectStoreSources returns values stored through the address valueID.
func MemIndirectStoreSources(prog *Program, valueID int64) []int64 {
	if prog == nil || valueID <= 0 {
		return nil
	}
	var out []int64
	seen := make(map[int64]struct{})
	for _, edge := range prog.MemFacts().AliasEdgesByDst(valueID) {
		if edge == nil || ssadb.AliasEdgeKind(edge.EdgeKind) != ssadb.AliasEdgeIndirectStore {
			continue
		}
		if _, ok := seen[edge.SrcID]; ok {
			continue
		}
		seen[edge.SrcID] = struct{}{}
		out = append(out, edge.SrcID)
	}
	return out
}

// MemAliasSiblings returns values derived from the same base object whose byte
// interval overlaps valueID's interval. It is what lets union members and
// byte-addressed fields share a dataflow path.
func MemAliasSiblings(prog *Program, valueID int64) []int64 {
	if prog == nil || valueID <= 0 {
		return nil
	}
	store := prog.MemFacts()
	type interval struct {
		dst   int64
		start int64
		end   int64
	}
	intervals := make([]interval, 0, 4)
	bases := make([]int64, 0, 4)
	seenBase := make(map[int64]struct{})
	addBase := func(base int64) {
		if base <= 0 {
			return
		}
		if _, ok := seenBase[base]; ok {
			return
		}
		seenBase[base] = struct{}{}
		bases = append(bases, base)
	}
	for _, edge := range store.AliasEdgesByDst(valueID) {
		if edge == nil || edge.SrcID <= 0 {
			continue
		}
		switch ssadb.AliasEdgeKind(edge.EdgeKind) {
		case ssadb.AliasEdgeFieldAddr, ssadb.AliasEdgePtrOffset:
			width := edge.ByteWidth
			if width <= 0 {
				width = 1
			}
			intervals = append(intervals, interval{dst: valueID, start: edge.ConstOffset, end: edge.ConstOffset + width})
			addBase(edge.SrcID)
		}
	}
	if len(intervals) == 0 {
		// Plain Member-SSA value: resolve its place and try the member's
		// containing object as the base.
		for _, place := range prog.ResolvePlaces(valueID) {
			width := place.End - place.Start
			if width <= 0 {
				width = 1
			}
			intervals = append(intervals, interval{dst: valueID, start: place.Start, end: place.Start + width})
			addBase(place.ObjectID)
		}
	}
	if len(intervals) == 0 {
		return nil
	}
	var out []int64
	seen := make(map[int64]struct{})
	for _, base := range bases {
		for _, sibling := range store.AliasEdgesBySrc(base) {
			if sibling == nil || sibling.DstID <= 0 || sibling.DstID == valueID {
				continue
			}
			switch ssadb.AliasEdgeKind(sibling.EdgeKind) {
			case ssadb.AliasEdgeFieldAddr, ssadb.AliasEdgePtrOffset:
			default:
				continue
			}
			width := sibling.ByteWidth
			if width <= 0 {
				width = 1
			}
			sibStart := sibling.ConstOffset
			sibEnd := sibStart + width
			for _, own := range intervals {
				if own.dst == valueID && own.start < sibEnd && sibStart < own.end {
					if _, ok := seen[sibling.DstID]; ok {
						break
					}
					seen[sibling.DstID] = struct{}{}
					out = append(out, sibling.DstID)
					break
				}
			}
		}
	}
	return out
}

// MemDerivedPointers returns values that derive from valueID through a
// supplementary alias edge (address-of, field address, pointer offset).
func MemDerivedPointers(prog *Program, valueID int64) []int64 {
	if prog == nil || valueID <= 0 {
		return nil
	}
	var out []int64
	seen := make(map[int64]struct{})
	for _, edge := range prog.MemFacts().AliasEdgesBySrc(valueID) {
		if edge == nil || edge.DstID <= 0 || edge.DstID == valueID {
			continue
		}
		switch ssadb.AliasEdgeKind(edge.EdgeKind) {
		case ssadb.AliasEdgeAddrOf, ssadb.AliasEdgeFieldAddr, ssadb.AliasEdgePtrOffset, ssadb.AliasEdgeReference:
		default:
			continue
		}
		if _, ok := seen[edge.DstID]; ok {
			continue
		}
		seen[edge.DstID] = struct{}{}
		out = append(out, edge.DstID)
	}
	return out
}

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

type placeWalkState struct {
	visiting map[int64]struct{}
	results  []ResolvedPlace
	seen     map[string]struct{}
}

// ResolvePlaces normalizes valueID to its abstract memory locations. The walk
// follows SSA copies/phis, Member-SSA projections and the supplementary
// AddrOf/FieldAddr/PtrOffset alias edges recorded by the frontends.
func (p *Program) ResolvePlaces(valueID int64) []ResolvedPlace {
	if p == nil || valueID <= 0 {
		return nil
	}
	state := &placeWalkState{
		visiting: make(map[int64]struct{}),
		seen:     make(map[string]struct{}),
	}
	p.resolvePlaceWalk(valueID, 0, 0, true, "", nil, state, 0)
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
	if place.End <= place.Start {
		place.End = place.Start + 1
	}
	key := strconv.FormatInt(place.ObjectID, 10) + ":" +
		strconv.FormatInt(place.Start, 10) + ":" + strconv.FormatInt(place.End, 10) + ":" + place.Key
	if _, ok := state.seen[key]; ok {
		return
	}
	state.seen[key] = struct{}{}
	state.results = append(state.results, place)
}

func (p *Program) resolvePlaceWalk(
	valueID int64,
	offset int64,
	width int64,
	exact bool,
	key string,
	path []string,
	state *placeWalkState,
	depth int,
) {
	if valueID <= 0 || depth > 32 || state == nil {
		return
	}
	if _, ok := state.visiting[valueID]; ok {
		return
	}
	state.visiting[valueID] = struct{}{}
	defer delete(state.visiting, valueID)

	if width <= 0 {
		if inst, ok := p.GetInstructionById(valueID); ok && !utils.IsNil(inst) {
			if v, ok := inst.(Value); ok && !utils.IsNil(v) && v.GetType() != nil {
				width = ComputeTypeByteWidth(v.GetType())
			}
		}
	}
	if width <= 0 {
		width = 1
	}

	store := p.MemFacts()
	if obj, ok := store.GetObject(valueID); ok && obj != nil {
		start := offset
		if start < 0 {
			start = 0
		}
		p.addResolvedPlace(state, ResolvedPlace{
			ObjectID: valueID,
			Start:    start,
			End:      start + width,
			Exact:    exact,
			Key:      key,
			Path:     append([]string(nil), path...),
		})
		return
	}

	inst, ok := p.GetInstructionById(valueID)
	if !ok || utils.IsNil(inst) {
		return
	}
	if v, ok := inst.(Value); ok && !utils.IsNil(v) && v.IsMember() {
		obj := v.GetObject()
		objKey := v.GetKey()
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
			p.resolvePlaceWalk(obj.GetId(), offset+fieldOffset, fieldWidth, exact,
				fieldName, append([]string{fieldName}, path...), state, depth+1)
		}
		return
	}

	edges := store.AliasEdgesByDst(valueID)
	for _, edge := range edges {
		if edge == nil {
			continue
		}
		edgeExact := exact && (ssadb.AliasEdgeFlags(edge.Flags)&ssadb.AliasEdgeFlagOffsetKnown) != 0
		edgeWidth := edge.ByteWidth
		if edgeWidth <= 0 {
			edgeWidth = width
		}
		edgeKey := key
		nextPath := path
		if edge.FieldKey != "" {
			edgeKey = edge.FieldKey
			nextPath = append([]string{edge.FieldKey}, path...)
		} else if edge.ConstOffset != 0 {
			nextPath = append([]string{"@" + strconv.FormatInt(edge.ConstOffset, 10)}, path...)
		}
		p.resolvePlaceWalk(edge.SrcID, offset+edge.ConstOffset, edgeWidth, edgeExact, edgeKey, nextPath, state, depth+1)
	}
	if len(edges) > 0 {
		return
	}

	if v, ok := inst.(Value); ok && !utils.IsNil(v) && v.HasValues() {
		for _, def := range v.GetValues() {
			if utils.IsNil(def) || def.GetId() <= 0 {
				continue
			}
			p.resolvePlaceWalk(def.GetId(), offset, width, exact, key, path, state, depth+1)
		}
	}

	if bin, ok := ToBinOp(inst); ok && bin != nil {
		base, delta, known := binPointerBase(bin)
		if base > 0 {
			p.resolvePlaceWalk(base, offset+delta, width, exact && known, key, path, state, depth+1)
		}
		return
	}

	if un, ok := ToUnOp(inst); ok && un != nil {
		switch un.Op {
		case OpValueCopy:
			p.resolvePlaceWalk(un.X, offset, width, exact, key, path, state, depth+1)
			return
		}
	}

	if param, ok := ToParameter(inst); ok && param != nil && !param.IsFreeValue {
		start := offset
		if start < 0 {
			start = 0
		}
		p.addResolvedPlace(state, ResolvedPlace{
			ObjectID: param.GetId(),
			Start:    start,
			End:      start + width,
			Exact:    exact,
			Key:      key,
			Path:     append([]string(nil), path...),
		})
	}
}

// binPointerBase decomposes `base +/- constant` pointer arithmetic.
func binPointerBase(bin *BinOp) (baseID int64, delta int64, known bool) {
	if bin == nil || (bin.Op != OpAdd && bin.Op != OpSub) {
		return 0, 0, false
	}
	base, ok := bin.GetValueById(bin.X)
	if !ok || utils.IsNil(base) || base.GetType() == nil {
		return 0, 0, false
	}
	kind := base.GetType().GetTypeKind()
	if kind != PointerKind && kind != SliceTypeKind && kind != StringTypeKind {
		return 0, 0, false
	}
	right, ok := bin.GetValueById(bin.Y)
	if !ok || utils.IsNil(right) {
		return 0, 0, false
	}
	index, ok := EvalConstIntValue(right)
	if !ok {
		return 0, 0, false
	}
	stride, _ := resolveElementStride(base, nil)
	if stride <= 0 {
		stride = 1
	}
	delta = index * stride
	if bin.Op == OpSub {
		delta = -delta
	}
	return base.GetId(), delta, true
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

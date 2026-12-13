package csource

import "github.com/yaklang/yaklang/common/yak/ssa"

// A LEA feeding a scaled index can give the counter a pointer type.
// Keep the counter in the unsigned register domain when its only
// uses are the step and same-width copies feeding index arithmetic.
func (e *ssaEmitter) planIndexCounters() {
	if e.p.pointerSize != 8 {
		return
	}
	for id := range e.phiValues {
		if !e.named[id] || e.aliasIDs[id] != 0 || e.paramNames[id] != "" || !counterType(e.valueType(id)) {
			continue
		}
		v, _ := e.fn.GetValueById(id)
		phi, ok := ssa.ToPhi(v)
		if !ok || len(phi.Edge) != 2 {
			continue
		}
		next := e.indexStep(phi)
		if next == 0 {
			continue
		}
		var copies []int64
		for _, use := range e.live[id] {
			if use.at == next && !use.effect && !use.edge {
				continue
			}
			v, _ := e.fn.GetValueById(use.at)
			// A composite index such as i + i*2 consumes both the
			// copied base and the original counter.
			if !use.effect && !use.edge && e.indexScale(v, id) {
				continue
			}
			copy, ok := ssa.ToTypeCast(v)
			if !ok || use.effect || !isPointerSSA(copy.GetType()) || e.cType(copy.GetType()).SizeBytes() != 8 || !e.inlineIDs[use.at] || e.aliasIDs[use.at] != 0 || !e.scaledIndex(use.at) {
				copies = nil
				break
			}
			copies = append(copies, use.at)
		}
		if len(copies) == 0 {
			continue
		}
		e.integerViews[id], e.integerViews[next] = true, true
		for _, copy := range copies {
			e.aliasIDs[copy] = id
		}
		for _, copy := range copies {
			if reads := e.live[copy]; len(reads) == 1 {
				if sum, ok := ssa.ToBinOp(e.instructionValue(reads[0].at)); ok && sum.Op == ssa.OpAdd && sum.X == copy {
					e.planIndexOffset(id, sum.Y)
				}
			}
		}
	}
}

// Require a zero seed and an increment that is only compared to a
// bound and fed back to the same phi.
func (e *ssaEmitter) indexStep(phi *ssa.Phi) int64 {
	id := phi.GetId()
	for i, edge := range phi.Edge {
		v, _ := e.fn.GetValueById(edge)
		op, ok := ssa.ToBinOp(v)
		if !ok || op.Op != ssa.OpAdd || op.X != id {
			continue
		}
		stride, _ := e.fn.GetValueById(op.Y)
		if n, ok := constInt(stride); !ok || n != 1 || !counterType(e.valueType(edge)) || len(e.live[edge]) != 2 {
			return 0
		}
		seed, _ := e.fn.GetValueById(phi.Edge[1-i])
		if cast, ok := ssa.ToTypeCast(seed); ok {
			seed, _ = e.fn.GetValueById(cast.Value)
		}
		if n, ok := constInt(seed); !ok || n != 0 {
			return 0
		}
		for _, use := range e.live[edge] {
			if use.at == id {
				continue
			}
			v, _ := e.fn.GetValueById(use.at)
			if cmp, ok := ssa.ToBinOp(v); ok && !use.effect && cmp.Op == ssa.OpLt && cmp.X == edge {
				limit, _ := e.fn.GetValueById(cmp.Y)
				if limit != nil && e.cType(limit.GetType()).Kind == TypeUInt {
					return edge
				}
			}
		}
	}
	return 0
}

// The optional sum may feed several accesses. Each reader must
// scale the index independently, without observing it as a pointer.
func (e *ssaEmitter) scaledIndex(id int64) bool {
	uses := e.live[id]
	if len(uses) == 1 && !uses[0].effect && !uses[0].edge {
		v, _ := e.fn.GetValueById(uses[0].at)
		if op, ok := ssa.ToBinOp(v); ok && op.Op == ssa.OpAdd && op.X == id {
			id = op.GetId()
			uses = e.live[id]
		}
	}
	for _, use := range uses {
		v, _ := e.fn.GetValueById(use.at)
		if use.effect || use.edge || !e.indexScale(v, id) {
			return false
		}
	}
	return len(uses) > 0
}

func (e *ssaEmitter) indexScale(v ssa.Value, id int64) bool {
	op, ok := ssa.ToBinOp(v)
	if !ok || op.X != id || (op.Op != ssa.OpMul && op.Op != ssa.OpShl) {
		return false
	}
	stride, _ := e.fn.GetValueById(op.Y)
	n, ok := constInt(stride)
	return ok && n > 0
}

func counterType(t *CType) bool {
	return isVoidPointerCType(t) || t != nil && t.Kind == TypeUInt && t.Bits == 64 && t.Alias == ""
}

// A saved starting index and its reloads supply the offset in
// (counter + offset) * stride. Preserve full-width unsigned arithmetic.
func (e *ssaEmitter) planIndexOffset(counter, start int64) {
	if e.model == nil || e.model.HasDWARF {
		return
	}
	seen := make(map[int64]bool)
	work := []int64{start}
	for len(work) > 0 {
		id := work[0]
		work = work[1:]
		if seen[id] {
			continue
		}
		seen[id] = true
		t := e.valueType(id)
		if !counterType(t) || t.Alias != "" || t.SizeBytes() != 8 || e.aliasIDs[id] != 0 || e.paramNames[id] != "" || e.model.Recovered[id] != nil {
			return
		}
		if phi, ok := ssa.ToPhi(e.instructionValue(id)); ok {
			work = append(work, phi.Edge...)
		} else if fx := e.loadResults[id]; fx == nil || fx.Width != 64 {
			return
		}
		for _, read := range e.live[id] {
			if read.effect {
				return
			}
			if read.edge && e.phiValues[read.at] {
				work = append(work, read.at)
				continue
			}
			op, ok := ssa.ToBinOp(e.instructionValue(read.at))
			if !ok || op.Op != ssa.OpAdd || op.Y != id || e.aliasIDs[op.X] != counter || !e.scaledAddressIndex(read.at) {
				return
			}
		}
	}
	for id := range seen {
		e.integerViews[id] = true
	}
}

// Every scaled sum must feed a memory address. A product stored as
// data or passed to a call does not establish the role of the addend.
func (e *ssaEmitter) scaledAddressIndex(sum int64) bool {
	for _, scale := range e.live[sum] {
		bases := e.live[scale.at]
		if scale.effect || scale.edge || !e.indexScale(e.instructionValue(scale.at), sum) || len(bases) != 1 {
			return false
		}
		base := bases[0]
		op, ok := ssa.ToBinOp(e.instructionValue(base.at))
		reads := e.live[base.at]
		if base.effect || base.edge || !ok || op.Op != ssa.OpAdd || len(reads) != 1 || !reads[0].effect {
			return false
		}
		fx := e.effects[reads[0].at]
		if len(fx) != 1 || fx[0].Address == nil || fx[0].Address.GetId() != base.at {
			return false
		}
	}
	return len(e.live[sum]) != 0
}

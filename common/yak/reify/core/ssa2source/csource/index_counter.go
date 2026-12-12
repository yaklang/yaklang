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

func (e *ssaEmitter) scaledIndex(id int64) bool {
	for depth := 0; depth <= 1; depth++ {
		if len(e.live[id]) != 1 || e.live[id][0].effect {
			return false
		}
		v, _ := e.fn.GetValueById(e.live[id][0].at)
		op, ok := ssa.ToBinOp(v)
		if !ok || op.X != id {
			return false
		}
		if op.Op != ssa.OpAdd {
			stride, _ := e.fn.GetValueById(op.Y)
			n, known := constInt(stride)
			return known && n > 0 && (op.Op == ssa.OpMul || op.Op == ssa.OpShl)
		}
		id = op.GetId()
	}
	return false
}

func counterType(t *CType) bool {
	return isVoidPointerCType(t) || t != nil && t.Kind == TypeUInt && t.Bits == 64 && t.Alias == ""
}

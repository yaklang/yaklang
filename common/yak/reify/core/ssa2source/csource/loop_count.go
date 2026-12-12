package csource

import "github.com/yaklang/yaklang/common/yak/ssa"

// Infer the register domain before measuring load expressions for inlining.
// A register that held an address can subsequently carry a length or a flag.
func (e *ssaEmitter) planLoopCounts() {
	if e.p.pointerSize != 8 || e.model.HasDWARF {
		return
	}
	for _, bid := range e.fn.Blocks {
		block := e.blocks[bid]
		if block == nil {
			continue
		}
		for _, id := range block.Phis {
			if !e.named[id] || !e.untypedPointer(id) {
				continue
			}
			phi, ok := ssa.ToPhi(e.instructionValue(id))
			if !ok {
				continue
			}
			if len(phi.Edge) == 2 && e.planDistanceLoop(phi) {
				continue
			}
			for _, read := range e.live[id] {
				if op, ok := ssa.ToBinOp(e.instructionValue(read.at)); ok && op.Op == ssa.OpAnd {
					e.planMaskedFlag(id)
					break
				}
			}
		}
	}
}

func (e *ssaEmitter) untypedPointer(id int64) bool {
	v, ok := e.getValue(id)
	if !ok || v == nil || !isPointerSSA(v.GetType()) {
		return false
	}
	t := e.cType(v.GetType())
	return isVoidPointerCType(t) && t.Alias == "" && t.SizeBytes() == 8
}

// Require a pointer difference, a decrement by one and a known unsigned
// argument. The two definitions must feed only this loop header.
func (e *ssaEmitter) planDistanceLoop(phi *ssa.Phi) bool {
	id := phi.GetId()
	for i, edge := range phi.Edge {
		diff, ok := ssa.ToBinOp(e.instructionValue(edge))
		if !ok || diff.Op != ssa.OpSub || !e.untypedPointer(diff.X) || !e.untypedPointer(diff.Y) {
			continue
		}
		next := phi.Edge[1-i]
		step, ok := ssa.ToBinOp(e.instructionValue(next))
		if !ok || !e.countSum(next, step.X) || len(e.live[edge]) != 1 || len(e.live[next]) != 1 ||
			!e.untypedPointer(edge) {
			continue
		}
		if n, ok := constInt(e.instructionValue(step.Y)); !ok || n != -1 || !e.unsignedArgument(id) {
			continue
		}
		if step.X != id {
			copy, ok := ssa.ToTypeCast(e.instructionValue(step.X))
			if !ok || copy.Value != id || !e.inlineIDs[step.X] || len(e.live[step.X]) != 1 || !e.untypedPointer(step.X) {
				continue
			}
		}
		e.integerViews[edge], e.integerViews[id] = true, true
		e.planCountUses(id)
		e.integerViews[next] = true
		return true
	}
	return false
}

// Only look through an inline, single-use word copy. A second pointer
// in the addition is a base address and must keep its pointer type.
func (e *ssaEmitter) planCountUses(id int64) {
	for _, use := range e.live[id] {
		switch u := e.instructionValue(use.at).(type) {
		case *ssa.TypeCast:
			if !e.inlineIDs[use.at] || len(e.live[use.at]) != 1 || !e.untypedPointer(use.at) {
				continue
			}
			sum := e.live[use.at][0].at
			if !e.countSum(sum, use.at) {
				continue
			}
			if e.aliasIDs == nil {
				e.aliasIDs = make(map[int64]int64)
			}
			e.aliasIDs[use.at] = id
			e.integerViews[sum] = true
			for _, reader := range e.live[sum] {
				if e.countSum(reader.at, sum) && e.unsignedArgument(reader.at) {
					e.integerViews[reader.at] = true
				}
			}
		case *ssa.Phi:
			// A count selected against zero or one is still an offset.
			if len(u.Edge) == 2 && e.untypedPointer(use.at) && (e.bitLiteral(u.Edge[0]) || e.bitLiteral(u.Edge[1])) {
				e.integerViews[use.at] = true
			}
		}
	}
}

func (e *ssaEmitter) countSum(id, base int64) bool {
	op, ok := ssa.ToBinOp(e.instructionValue(id))
	return ok && op.Op == ssa.OpAdd && op.X == base && e.untypedPointer(id) && integerCType(e.valueType(op.Y))
}

func (e *ssaEmitter) bitLiteral(id int64) bool {
	v := e.instructionValue(id)
	if c, ok := ssa.ToTypeCast(v); ok && e.inlineIDs[id] && e.untypedPointer(id) {
		v = e.instructionValue(c.Value)
	}
	n, ok := constInt(v)
	return ok && (n == 0 || n == 1)
}

// A flag may circulate through several phis. Check the entire group
// before changing any declaration. Every exit must mask the low bits.
func (e *ssaEmitter) planMaskedFlag(root int64) {
	seen := map[int64]bool{}
	work := []int64{root}
	masked, seed := false, false
	for len(work) > 0 {
		id := work[0]
		work = work[1:]
		if seen[id] {
			continue
		}
		seen[id] = true
		p, ok := ssa.ToPhi(e.instructionValue(id))
		if !ok || len(seen) > maxInlineNesting || !e.named[id] || !e.untypedPointer(id) {
			return
		}
		for _, edge := range p.Edge {
			if e.phiValues[edge] {
				work = append(work, edge)
				continue
			}
			if !e.bitLiteral(edge) {
				return
			}
			seed = true
		}
		for _, use := range e.live[id] {
			if use.effect {
				return
			}
			if use.edge {
				work = append(work, use.at)
				continue
			}
			op, ok := ssa.ToBinOp(e.instructionValue(use.at))
			if !ok || op.Op != ssa.OpAnd || op.X != id || maskWidth(e.instructionValue(op.Y)) == 0 {
				return
			}
			masked = true
		}
	}
	if masked && seed {
		for id := range seen {
			e.integerViews[id] = true
		}
	}
}

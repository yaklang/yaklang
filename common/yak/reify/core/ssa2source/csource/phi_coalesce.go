package csource

import (
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A phi that selects the same value on every incoming edge is that value: the
// phi and every edge copy of it carry no information. A cast whose text is the
// phi's own name is the same value too, and a chain of such renames collapses
// onto the first named value.
//
// Both rewrites only remove a name; no other variable is substituted.

// planPhiCoalescing aliases degenerate phis and single-use rename casts.
func (e *ssaEmitter) planPhiCoalescing() {
	if e.aliasIDs == nil {
		e.aliasIDs = make(map[int64]int64)
	}
	// A degenerate phi may point at another degenerate phi, and the pair can
	// point at each other. Collect the candidates first and apply only the
	// aliases that do not close a cycle.
	type candidate struct{ from, to int64 }
	var candidates []candidate
	for _, blockID := range e.fn.Blocks {
		block, ok := e.fn.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for _, phiID := range block.Phis {
			if e.deadPhis[phiID] || e.aliasIDs[phiID] != 0 {
				continue
			}
			value, ok := e.fn.GetValueById(phiID)
			if !ok || value == nil {
				continue
			}
			phi, ok := value.(*ssa.Phi)
			if !ok || len(phi.Edge) == 0 {
				continue
			}
			anchor := e.resolveAlias(phi.Edge[0])
			if anchor == phiID {
				continue
			}
			same := true
			for _, edge := range phi.Edge {
				if e.resolveAlias(edge) != anchor {
					same = false
					break
				}
			}
			if same {
				candidates = append(candidates, candidate{from: phiID, to: anchor})
			}
		}
	}
	for _, cand := range candidates {
		if e.aliasIDs[cand.from] != 0 {
			continue
		}
		if e.aliasReaches(cand.to, cand.from) {
			// Applying this alias would close a cycle.
			continue
		}
		e.aliasIDs[cand.from] = cand.to
		e.named[cand.from] = false
		e.deadPhis[cand.from] = true
	}
	for _, blockID := range e.fn.Blocks {
		block, ok := e.fn.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for _, phiID := range block.Phis {
			if e.deadPhis[phiID] || e.aliasIDs[phiID] != 0 {
				continue
			}
			value, ok := e.fn.GetValueById(phiID)
			if !ok || value == nil {
				continue
			}
			phi, ok := value.(*ssa.Phi)
			if !ok || len(phi.Edge) == 0 {
				continue
			}
			anchor := e.resolveAlias(phi.Edge[0])
			if anchor == phiID {
				continue
			}
			same := true
			for _, edge := range phi.Edge {
				if e.resolveAlias(edge) != anchor {
					same = false
					break
				}
			}
			if !same {
				continue
			}
			anchor = e.resolveAlias(anchor)
			if anchor == phiID {
				continue
			}
			e.aliasIDs[phiID] = anchor
			e.named[phiID] = false
			e.deadPhis[phiID] = true
		}
	}
	for _, blockID := range e.fn.Blocks {
		block, ok := e.fn.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for _, id := range block.Insts {
			cast, ok := ssa.ToTypeCast(e.instructionValue(id))
			if !ok || !e.named[id] || e.aliasIDs[id] != 0 {
				continue
			}
			value, ok := e.fn.GetValueById(id)
			if !ok || value == nil || len(value.GetUsers()) != 1 {
				continue
			}
			inner, ok := e.fn.GetValueById(cast.Value)
			if !ok || inner == nil {
				continue
			}
			if _, isPhi := inner.(*ssa.Phi); !isPhi {
				// The chain has to start at a phi; another cast is left to
				// single-use inlining.
				continue
			}
			// The cast has to render as the inner name alone, with the same C
			// type, or the rewrite would change the value's width.
			if !sameCType(e.valueType(id), e.exprCType(inner)) {
				continue
			}
			anchor := e.resolveAlias(inner.GetId())
			if anchor == id {
				continue
			}
			e.aliasIDs[id] = anchor
			e.named[id] = false
		}
	}
}

// instructionValue returns the SSA value of an instruction id, or nil.
func (e *ssaEmitter) instructionValue(id int64) ssa.Value {
	instruction, ok := e.fn.GetInstructionById(id)
	if !ok || instruction == nil {
		return nil
	}
	value, _ := instruction.(ssa.Value)
	return value
}

// aliasReaches reports that following aliases from id arrives at target.
func (e *ssaEmitter) aliasReaches(id, target int64) bool {
	seen := make(map[int64]bool)
	for depth := 0; depth < 32; depth++ {
		if id == target {
			return true
		}
		if seen[id] {
			return false
		}
		seen[id] = true
		next, ok := e.aliasIDs[id]
		if !ok {
			return false
		}
		id = next
	}
	return false
}

// resolveAlias follows coalesced names to the value that defines the text.
func (e *ssaEmitter) resolveAlias(id int64) int64 {
	for depth := 0; depth < 16; depth++ {
		next, ok := e.aliasIDs[id]
		if !ok || next == id {
			return id
		}
		id = next
	}
	return id
}

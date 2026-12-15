package lowir2ssa

import (
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// VerifyFunction performs a read-only structural and semantic check of a
// YakSSA function, returning structured diagnostics for any CFG, PHI, user,
// type, ownership, dominance, or same-block def-before-use violation.
func VerifyFunction(fn *ssa.Function, stage string) []core.Diagnostic {
	if fn == nil || len(fn.Blocks) == 0 {
		return nil
	}
	var diags []core.Diagnostic
	addDiag := func(code, msg string) {
		diags = append(diags, core.Diagnostic{
			Code:    code,
			Message: fmt.Sprintf("fn=%s stage=%s %s", fn.GetName(), stage, msg),
		})
	}

	blocks := make(map[int64]*ssa.BasicBlock, len(fn.Blocks))
	for _, id := range fn.Blocks {
		if b, ok := fn.GetBasicBlockByID(id); ok && b != nil {
			blocks[id] = b
		}
	}
	entryID := fn.Blocks[0]
	if blocks[entryID] == nil {
		addDiag("ssa-verify-missing-entry", fmt.Sprintf("entry block %d missing", entryID))
		return diags
	}

	// Compute reachability and reverse postorder over the SSA CFG.
	reachable := make(map[int64]bool, len(blocks))
	type dfsFrame struct {
		id  int64
		pos int
	}
	post := make([]int64, 0, len(blocks))
	reachable[entryID] = true
	stack := []dfsFrame{{id: entryID}}
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		b := blocks[top.id]
		if b != nil && top.pos < len(b.Succs) {
			next := b.Succs[top.pos]
			top.pos++
			if !reachable[next] && blocks[next] != nil {
				reachable[next] = true
				stack = append(stack, dfsFrame{id: next})
			}
			continue
		}
		post = append(post, top.id)
		stack = stack[:len(stack)-1]
	}
	rpo := make([]int64, len(post))
	rpoIdx := make(map[int64]int, len(post))
	for i := range post {
		id := post[len(post)-1-i]
		rpo[i] = id
		rpoIdx[id] = i
	}

	// Compute dominators over reachable SSA blocks.
	n := len(rpo)
	idomIdx := make([]int, n)
	for i := range idomIdx {
		idomIdx[i] = -1
	}
	idomIdx[0] = 0
	intersect := func(a, b int) int {
		for steps := 0; a != b && steps <= n*2+8; steps++ {
			for a > b {
				next := idomIdx[a]
				if next < 0 || next >= a {
					return 0
				}
				a = next
			}
			for b > a {
				next := idomIdx[b]
				if next < 0 || next >= b {
					return 0
				}
				b = next
			}
		}
		return a
	}
	for iter, changed := 0, true; changed && iter < n*2+16; iter++ {
		changed = false
		for i := 1; i < n; i++ {
			b := blocks[rpo[i]]
			cand := -1
			for _, p := range b.Preds {
				pi, ok := rpoIdx[p]
				if !ok || idomIdx[pi] < 0 {
					continue
				}
				if cand < 0 {
					cand = pi
				} else {
					cand = intersect(pi, cand)
				}
			}
			if cand >= 0 && idomIdx[i] != cand {
				idomIdx[i] = cand
				changed = true
			}
		}
	}
	dominates := func(domID, nodeID int64) bool {
		if domID == nodeID {
			return true
		}
		di, okD := rpoIdx[domID]
		cur, okN := rpoIdx[nodeID]
		if !okD || !okN {
			return false
		}
		for steps := 0; steps <= n+2; steps++ {
			parent := idomIdx[cur]
			if parent < 0 || parent == cur {
				return false
			}
			if parent == di {
				return true
			}
			cur = parent
		}
		return false
	}

	// Index defining block and within-block position for every reachable PHI/instruction.
	defBlock := make(map[int64]int64, n*8)
	defOrder := make(map[int64]int, n*8) // -1 for PHIs (defined simultaneously at block head)
	for _, bid := range rpo {
		b := blocks[bid]
		for _, pid := range b.Phis {
			defBlock[pid] = bid
			defOrder[pid] = -1
		}
		for idx, iid := range b.Insts {
			defBlock[iid] = bid
			defOrder[iid] = idx
		}
	}

	// 1. Check reciprocal unique edges on all reachable blocks.
	for _, bid := range rpo {
		b := blocks[bid]
		seenSucc := make(map[int64]bool, len(b.Succs))
		for _, sid := range b.Succs {
			if seenSucc[sid] {
				addDiag("ssa-verify-dup-succ", fmt.Sprintf("block=%s(%d) duplicate successor %d", b.GetName(), bid, sid))
				continue
			}
			seenSucc[sid] = true
			sb := blocks[sid]
			if sb == nil {
				addDiag("ssa-verify-missing-succ", fmt.Sprintf("block=%s(%d) successor %d missing", b.GetName(), bid, sid))
				continue
			}
			foundPred := false
			for _, p := range sb.Preds {
				if p == bid {
					foundPred = true
					break
				}
			}
			if !foundPred {
				addDiag("ssa-verify-nonreciprocal", fmt.Sprintf("block=%s(%d) succ %d does not list %d in Preds", b.GetName(), bid, sid, bid))
			}
		}
		seenPred := make(map[int64]bool, len(b.Preds))
		for _, pid := range b.Preds {
			if seenPred[pid] {
				addDiag("ssa-verify-dup-pred", fmt.Sprintf("block=%s(%d) duplicate predecessor %d", b.GetName(), bid, pid))
				continue
			}
			seenPred[pid] = true
			if !reachable[pid] {
				continue
			}
			pb := blocks[pid]
			foundSucc := false
			for _, s := range pb.Succs {
				if s == bid {
					foundSucc = true
					break
				}
			}
			if !foundSucc {
				addDiag("ssa-verify-nonreciprocal", fmt.Sprintf("block=%s(%d) pred %d does not list %d in Succs", b.GetName(), bid, pid, bid))
			}
		}
	}

	isGlobalScopeValue := func(v ssa.Value) bool {
		switch v.(type) {
		case *ssa.Parameter, *ssa.ConstInst, *ssa.Undefined, *ssa.Function:
			return true
		}
		return false
	}

	// 2. Check PHI invariants: ownership, edge count, value existence, reverse user, type, dominance.
	for _, bid := range rpo {
		b := blocks[bid]
		for _, phiID := range b.Phis {
			val, ok := fn.GetValueById(phiID)
			if !ok || val == nil {
				addDiag("ssa-verify-phi-missing", fmt.Sprintf("block=%s(%d) phi=%d missing from value table", b.GetName(), bid, phiID))
				continue
			}
			phi, ok := val.(*ssa.Phi)
			if !ok {
				addDiag("ssa-verify-phi-kind", fmt.Sprintf("block=%s(%d) phi=%d is %T, not *ssa.Phi", b.GetName(), bid, phiID, val))
				continue
			}
			if owner := phi.GetBlock(); owner != nil && owner.GetId() != bid {
				addDiag("ssa-verify-phi-owner", fmt.Sprintf("block=%s(%d) phi=%s(%d) owned by block %d", b.GetName(), bid, phi.GetName(), phiID, owner.GetId()))
			}
			if len(b.Preds) == 0 || len(phi.Edge) != len(b.Preds) {
				addDiag("ssa-verify-phi-arity", fmt.Sprintf("block=%s(%d) phi=%s(%d) len(Edge)=%d != len(Preds)=%d", b.GetName(), bid, phi.GetName(), phiID, len(phi.Edge), len(b.Preds)))
				continue
			}
			for slot, edgeID := range phi.Edge {
				predID := b.Preds[slot]
				ev, ok := fn.GetValueById(edgeID)
				if !ok || ev == nil {
					addDiag("ssa-verify-phi-value", fmt.Sprintf("block=%s(%d) phi=%s(%d) pred=%d slot=%d value %d missing", b.GetName(), bid, phi.GetName(), phiID, predID, slot, edgeID))
					continue
				}
				if !ssa.HasUserID(ev, phiID) {
					addDiag("ssa-verify-phi-user", fmt.Sprintf("block=%s(%d) phi=%s(%d) pred=%d slot=%d value %d missing reverse user", b.GetName(), bid, phi.GetName(), phiID, predID, slot, edgeID))
				}
				if pt, et := phi.GetType(), ev.GetType(); pt != nil && et != nil &&
					pt.GetTypeKind() != ssa.UndefinedTypeKind && et.GetTypeKind() != ssa.UndefinedTypeKind {
					if isVec128SSAType(pt) != isVec128SSAType(et) && !isFloatSSAType(pt) && !isFloatSSAType(et) {
						addDiag("ssa-verify-phi-type", fmt.Sprintf("block=%s(%d) phi=%s(%d) pred=%d slot=%d incompatible type %s vs %s", b.GetName(), bid, phi.GetName(), phiID, predID, slot, et.String(), pt.String()))
					}
				}
				if !isGlobalScopeValue(ev) {
					if db, hasDef := defBlock[edgeID]; hasDef && reachable[predID] && !dominates(db, predID) {
						addDiag("ssa-verify-phi-dom", fmt.Sprintf("block=%s(%d) phi=%s(%d) pred=%d slot=%d value %d defined in %d does not dominate pred %d", b.GetName(), bid, phi.GetName(), phiID, predID, slot, edgeID, db, predID))
					}
				}
			}
		}

		// 3. Check ordinary instruction operand dominance and same-block def-before-use.
		for pos, instID := range b.Insts {
			inst, ok := fn.GetInstructionById(instID)
			if !ok || inst == nil {
				continue
			}
			var opVals []ssa.Value
			if val, ok := inst.(ssa.Value); ok {
				opVals = val.GetValues()
			} else {
				switch term := inst.(type) {
				case *ssa.If:
					if v, ok := fn.GetValueById(term.Cond); ok && v != nil {
						opVals = append(opVals, v)
					}
				case *ssa.Switch:
					if v, ok := fn.GetValueById(term.Cond); ok && v != nil {
						opVals = append(opVals, v)
					}
				case *ssa.Return:
					for _, rid := range term.Results {
						if v, ok := fn.GetValueById(rid); ok && v != nil {
							opVals = append(opVals, v)
						}
					}
				}
			}
			for _, op := range opVals {
				if op == nil || isGlobalScopeValue(op) {
					continue
				}
				opID := op.GetId()
				db, hasDef := defBlock[opID]
				if !hasDef {
					continue
				}
				if db == bid {
					if defOrder[opID] >= pos {
						addDiag("ssa-verify-use-before-def", fmt.Sprintf("block=%s(%d) inst=%d(pos=%d) uses value %d defined later at pos=%d", b.GetName(), bid, instID, pos, opID, defOrder[opID]))
					}
				} else if !dominates(db, bid) {
					addDiag("ssa-verify-dom", fmt.Sprintf("block=%s(%d) inst=%d uses value %d defined in non-dominating block %d", b.GetName(), bid, instID, opID, db))
				}
			}
		}
	}
	return diags
}

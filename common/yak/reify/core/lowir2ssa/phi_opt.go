package lowir2ssa

import (
	"context"
	"math"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// livenessStats summarizes bit-accurate liveness analysis cost and pruning effect.
type livenessStats struct {
	Iterations       int
	BlockVisits      int
	EdgeVisits       int
	PrunedCandidates int
}

// PhiSimplifyStats summarizes trivial and single-seed SCC PHI elimination.
type PhiSimplifyStats struct {
	Candidates        int
	EliminatedTrivial int
	EliminatedSCC     int
	RewrittenOperands int
	Rejected          map[string]int
}

// regLiveness holds exact bit-level register liveness (IN/OUT bitmasks per
// canonical register per block) computed before automatic PHI insertion.
type regLiveness struct {
	nBlocks  int
	nRegs    int
	blockIdx map[core.BlockID]int
	regIdx   map[string]int // key: "reg:<canonical>" -> 0..nRegs-1
	fullMask []uint64       // per reg
	// Flat arrays indexed by b*nRegs + r (b in 0..nBlocks-1, r in 0..nRegs-1).
	in    []uint64
	out   []uint64
	stats livenessStats
}

func fullCanonicalMask(bits uint16) uint64 {
	if bits == 0 || bits >= 64 {
		return math.MaxUint64
	}
	return (uint64(1) << bits) - 1
}

// isPrunableRegKey reports whether an automatic register PHI key is eligible
// for liveness pruning. Flags, flagcond synthetic merges, stack/frame pointers,
// and non-register keys are never pruned.
func (c *converter) isPrunableRegKey(key string) bool {
	if !strings.HasPrefix(key, "reg:") || strings.HasPrefix(key, "reg:flagcond:") {
		return false
	}
	canon := strings.TrimPrefix(key, "reg:")
	if canon == "" || c.isFlagsRegister(canon) {
		return false
	}
	if c.facts.Frame.StackPointer != "" {
		if sp := c.registerView(c.facts.Frame.StackPointer, 0).canonical; sp != "" && canon == sp {
			return false
		}
	}
	if c.facts.Frame.FramePointer != "" {
		if fp := c.registerView(c.facts.Frame.FramePointer, 0).canonical; fp != "" && canon == fp {
			return false
		}
	}
	return true
}

// computeRegisterLiveness computes backward bit-accurate liveness for the
// candidate register keys over the canonical CFG before automatic PHI insertion.
//
// Transfer equations per block b and canonical register r:
//
//	out[b] = externalUses[b] | union_{b->s} in[s]
//	in[b]  = upwardUses[b]   | (out[b] &^ mustDef[b])
//
// Partial writes (view.partial()) merge with preserved bits at emission time,
// so they first read (fullMask &^ view.mask()) and kill only view.mask().
// Calls conservatively read ABI argument registers and never kill registers.
// Unknown/external/trap/indirect exits conservatively keep all registers live.
func (c *converter) computeRegisterLiveness(
	ctx context.Context,
	function core.Function,
	preds, succs map[core.BlockID][]core.BlockID,
	candidateKeys []string,
) *regLiveness {
	nBlocks := len(function.Blocks)
	if nBlocks == 0 || len(candidateKeys) == 0 {
		return nil
	}

	regIdx := make(map[string]int, len(candidateKeys))
	fullMasks := make([]uint64, 0, len(candidateKeys))
	for _, key := range candidateKeys {
		if !c.isPrunableRegKey(key) {
			continue
		}
		if _, exists := regIdx[key]; exists {
			continue
		}
		canon := strings.TrimPrefix(key, "reg:")
		view := c.registerView(canon, 0)
		regIdx[key] = len(fullMasks)
		fullMasks = append(fullMasks, fullCanonicalMask(view.canonicalBits))
	}
	nRegs := len(fullMasks)
	if nRegs == 0 {
		return nil
	}

	blockIdx := make(map[core.BlockID]int, nBlocks)
	known := make(map[core.BlockID]bool, nBlocks)
	for i, blk := range function.Blocks {
		blockIdx[blk.ID] = i
		known[blk.ID] = true
	}

	// Pre-collect ABI argument registers (read at OpCall) and return registers
	// (live-out at bare OpReturn).
	argRegIndices := make([]int, 0, len(c.facts.Registers.Arguments)+12)
	seenArg := make(map[int]bool)
	addArgReg := func(name string) {
		if name == "" {
			return
		}
		v := c.registerView(name, 0)
		if idx, ok := regIdx["reg:"+v.canonical]; ok && !seenArg[idx] {
			seenArg[idx] = true
			argRegIndices = append(argRegIndices, idx)
		}
	}
	for _, r := range c.facts.Registers.Arguments {
		addArgReg(r)
	}
	// FP argument registers and x86-64 vararg AL/RAX, plus global/entry pointers.
	for _, r := range []string{"xmm0", "xmm1", "xmm2", "xmm3", "xmm4", "xmm5", "xmm6", "xmm7",
		"v0", "v1", "v2", "v3", "v4", "v5", "v6", "v7",
		"fa0", "fa1", "fa2", "fa3", "fa4", "fa5", "fa6", "fa7",
		c.facts.Registers.GlobalPointer, c.facts.Registers.EntryAddress, c.returnRegister()} {
		addArgReg(r)
	}

	retRegIndices := make([]int, 0, 8)
	seenRet := make(map[int]bool)
	addRetReg := func(name string) {
		if name == "" {
			return
		}
		v := c.registerView(name, 0)
		if idx, ok := regIdx["reg:"+v.canonical]; ok && !seenRet[idx] {
			seenRet[idx] = true
			retRegIndices = append(retRegIndices, idx)
		}
	}
	for _, r := range []string{c.returnRegister(), c.facts.Registers.Return, "rdx", "edx", "xmm0", "xmm1", "v0", "fa0"} {
		addRetReg(r)
	}

	total := nBlocks * nRegs
	upward := make([]uint64, total)
	mustDef := make([]uint64, total)
	extUse := make([]uint64, total)

	for bi, blk := range function.Blocks {
		if bi&255 == 0 && ctx != nil && ctx.Err() != nil {
			return nil
		}
		base := bi * nRegs
		markRead := func(name string, bits uint16) {
			v := c.registerView(name, bits)
			r, ok := regIdx["reg:"+v.canonical]
			if !ok {
				return
			}
			m := v.mask() & fullMasks[r]
			upward[base+r] |= m &^ mustDef[base+r]
		}
		markAllExternal := func() {
			for r := 0; r < nRegs; r++ {
				extUse[base+r] = fullMasks[r]
			}
		}

		sawTerminator := false
		for _, inst := range blk.Instructions {
			if sawTerminator {
				break
			}
			switch inst.Kind {
			case core.OpWriteRegister:
				for i := 1; i < len(inst.Operands); i++ {
					op := inst.Operands[i]
					if op.Kind == core.OperandRegister {
						markRead(op.Name, op.Type.Bits)
					}
				}
				if len(inst.Operands) > 0 {
					op := inst.Operands[0]
					v := c.registerView(op.Name, op.Type.Bits)
					if r, ok := regIdx["reg:"+v.canonical]; ok {
						fm := fullMasks[r]
						if v.partial() {
							// Partial write reads preserved bits before overwriting its slice.
							preserved := fm &^ v.mask()
							upward[base+r] |= preserved &^ mustDef[base+r]
							mustDef[base+r] |= v.mask() & fm
						} else {
							mustDef[base+r] |= fm
						}
					}
				}
			case core.OpCall:
				for _, op := range inst.Operands {
					if op.Kind == core.OperandRegister {
						markRead(op.Name, op.Type.Bits)
					}
				}
				// Conservatively treat calls as reading all ABI arg registers and
				// not killing registers (handles varargs/unmodeled/indirect calls).
				for _, r := range argRegIndices {
					upward[base+r] |= fullMasks[r] &^ mustDef[base+r]
				}
			case core.OpReturn:
				for _, op := range inst.Operands {
					if op.Kind == core.OperandRegister {
						markRead(op.Name, op.Type.Bits)
					}
				}
				if len(inst.Operands) == 0 {
					for _, r := range retRegIndices {
						extUse[base+r] = fullMasks[r]
					}
				}
				sawTerminator = true
			case core.OpTrap:
				for _, op := range inst.Operands {
					if op.Kind == core.OperandRegister {
						markRead(op.Name, op.Type.Bits)
					}
				}
				markAllExternal()
				sawTerminator = true
			case core.OpJump, core.OpBranch, core.OpSwitch:
				for _, op := range inst.Operands {
					if op.Kind == core.OperandRegister {
						markRead(op.Name, op.Type.Bits)
					}
				}
				// Any external, unresolved, or indirect branch/jump exit conservatively
				// keeps all registers live on exit.
				hasExternal := len(inst.Targets) == 0 && len(inst.BranchSlots) == 0
				for _, slot := range inst.BranchSlots {
					if slot.Kind != core.BranchSlotLocal || !known[slot.Block] {
						hasExternal = true
						break
					}
				}
				if !hasExternal {
					for _, tgt := range inst.Targets {
						if !known[tgt] {
							hasExternal = true
							break
						}
					}
				}
				if hasExternal {
					markAllExternal()
				}
				sawTerminator = true
			default:
				for _, op := range inst.Operands {
					if op.Kind == core.OperandRegister {
						markRead(op.Name, op.Type.Bits)
					}
				}
				if inst.Kind == core.OpIntrinsic && core.InstructionHasObservableEffect(inst) {
					// Conservatively keep registers live across unmodeled observable
					// intrinsics (syscalls, fences, string ops).
					for r := 0; r < nRegs; r++ {
						upward[base+r] |= fullMasks[r] &^ mustDef[base+r]
					}
				}
			}
		}
		// Blocks with no explicit terminator and no local successors may fall
		// through to an external target or trap.
		if !sawTerminator && len(succs[blk.ID]) == 0 {
			markAllExternal()
		}
	}

	// Build dense predecessor and successor adjacency lists.
	densePreds := make([][]int, nBlocks)
	denseSuccs := make([][]int, nBlocks)
	for bi, blk := range function.Blocks {
		for _, p := range preds[blk.ID] {
			if pi, ok := blockIdx[p]; ok {
				densePreds[bi] = append(densePreds[bi], pi)
			}
		}
		for _, s := range succs[blk.ID] {
			if si, ok := blockIdx[s]; ok {
				denseSuccs[bi] = append(denseSuccs[bi], si)
			}
		}
	}

	in := make([]uint64, total)
	out := make([]uint64, total)
	queue := make([]int, 0, nBlocks*2)
	inQueue := make([]bool, nBlocks)

	// Initialize from upwardUses and externalUses (backward order: exits first).
	for bi := nBlocks - 1; bi >= 0; bi-- {
		base := bi * nRegs
		changed := false
		for r := 0; r < nRegs; r++ {
			o := extUse[base+r]
			out[base+r] = o
			iv := upward[base+r] | (o &^ mustDef[base+r])
			if iv != 0 {
				in[base+r] = iv
				changed = true
			}
		}
		if changed {
			for _, p := range densePreds[bi] {
				if !inQueue[p] {
					inQueue[p] = true
					queue = append(queue, p)
				}
			}
		}
	}

	var stats livenessStats
	for head := 0; head < len(queue); head++ {
		if head&255 == 0 && ctx != nil && ctx.Err() != nil {
			return nil
		}
		bi := queue[head]
		inQueue[bi] = false
		stats.BlockVisits++
		base := bi * nRegs
		succList := denseSuccs[bi]
		stats.EdgeVisits += len(succList)

		changed := false
		for r := 0; r < nRegs; r++ {
			o := extUse[base+r]
			for _, si := range succList {
				o |= in[si*nRegs+r]
			}
			out[base+r] = o
			iv := upward[base+r] | (o &^ mustDef[base+r])
			if iv != in[base+r] {
				in[base+r] = iv
				changed = true
			}
		}
		if changed {
			stats.Iterations++
			for _, p := range densePreds[bi] {
				if !inQueue[p] {
					inQueue[p] = true
					queue = append(queue, p)
				}
			}
		}
	}

	return &regLiveness{
		nBlocks:  nBlocks,
		nRegs:    nRegs,
		blockIdx: blockIdx,
		regIdx:   regIdx,
		fullMask: fullMasks,
		in:       in,
		out:      out,
		stats:    stats,
	}
}

// isLiveAt reports whether any bit of regKey is upward-exposed live at entry to blockID.
// Unrecognized or protected keys conservatively return true.
func (l *regLiveness) isLiveAt(blockID core.BlockID, regKey string) bool {
	if l == nil {
		return true
	}
	r, ok := l.regIdx[regKey]
	if !ok {
		return true
	}
	b, ok := l.blockIdx[blockID]
	if !ok {
		return true
	}
	return l.in[b*l.nRegs+r] != 0
}

// liveMaskForIDF builds a dense 1..idf.n boolean mask for regKey, or returns nil
// if regKey is protected / untracked (meaning no pruning).
func (l *regLiveness) liveMaskForIDF(idf *idfTree, regKey string) []bool {
	if l == nil || idf == nil {
		return nil
	}
	r, ok := l.regIdx[regKey]
	if !ok {
		return nil
	}
	mask := make([]bool, idf.n+1)
	for i := 1; i <= idf.n; i++ {
		if b, ok := l.blockIdx[idf.idOf[i]]; ok {
			mask[i] = l.in[b*l.nRegs+r] != 0
		} else {
			mask[i] = true
		}
	}
	return mask
}

// ---------------------------------------------------------------------------
// Part B: Trivial and single-seed SCC PHI elimination (PERF-02B)
// ---------------------------------------------------------------------------

// simplifyFunctionPhis removes provably redundant trivial PHIs (phi(x,x),
// phi(x,self)) and single-seed PHI cycles (Tarjan SCCs with exactly one
// dominating, type-equivalent external seed). It runs after PHI backfilling
// and never invents 0 for unseeded cycles or merges incompatible types/widths.
func (c *converter) simplifyFunctionPhis(fn *ssa.Function) PhiSimplifyStats {
	stats := PhiSimplifyStats{Rejected: make(map[string]int)}
	if fn == nil || len(fn.Blocks) == 0 {
		return stats
	}

	// Build protected value set: memory PHIs, flagcond PHIs, memory reads,
	// and Effect.Result / Effect.After anchors in MachineModel.
	protected := make(map[int64]bool)
	for id := range c.memoryReadIDs {
		protected[id] = true
	}
	for id := range c.scalarMemReadIDs {
		protected[id] = true
	}
	for _, phis := range c.loopPhis {
		for _, p := range phis {
			if p != nil {
				protected[p.GetId()] = true
			}
		}
	}
	if c.machine != nil {
		for _, eff := range c.machine.Effects[fn] {
			if eff.Result != nil {
				protected[eff.Result.GetId()] = true
			}
			if eff.After != nil {
				protected[eff.After.GetId()] = true
			}
		}
	}

	// Compute SSA block dominators for exact dominance checks.
	ssaIdom, ssaBlkMap := computeSSABlockIdom(fn)

	reject := func(reason string) {
		stats.Rejected[reason]++
	}

	isCandidate := func(p *ssa.Phi) bool {
		if p == nil || p.GetBlock() == nil || len(p.Edge) == 0 {
			return false
		}
		if protected[p.GetId()] {
			return false
		}
		name := p.GetName()
		if strings.HasPrefix(name, "mem") || strings.HasPrefix(name, "reg:flagcond:") {
			return false
		}
		return true
	}

	validateSeed := func(seedID int64, targets []*ssa.Phi) (ssa.Value, string) {
		seed, ok := fn.GetValueById(seedID)
		if !ok || seed == nil {
			return nil, "missing-seed"
		}
		if seed.IsUndefined() {
			return nil, "undefined-seed"
		}
		if protected[seedID] {
			return nil, "protected-seed"
		}
		for _, p := range targets {
			if !phiTypesEquivalent(p.GetType(), seed.GetType()) {
				return nil, "type-mismatch"
			}
			if !ssaValueDominatesPhi(ssaIdom, ssaBlkMap, seed, p) {
				return nil, "non-dominating-seed"
			}
		}
		return seed, ""
	}

	rewriteMachineRefs := func(fromID int64, to ssa.Value) {
		if c.machine == nil {
			return
		}
		effects := c.machine.Effects[fn]
		for i := range effects {
			if effects[i].Address != nil && effects[i].Address.GetId() == fromID {
				effects[i].Address = to
			}
			if effects[i].Value != nil && effects[i].Value.GetId() == fromID {
				effects[i].Value = to
			}
		}
		if src, ok := c.machine.InstructionSource[fromID]; ok {
			if _, hasTo := c.machine.InstructionSource[to.GetId()]; !hasTo {
				c.machine.InstructionSource[to.GetId()] = src
			}
		}
	}

	detachAndReplace := func(p *ssa.Phi, seed ssa.Value) []*ssa.Phi {
		pid := p.GetId()
		var affectedPhis []*ssa.Phi
		seenAff := make(map[int64]bool)
		for _, u := range p.GetUsers() {
			if u == nil || u.GetId() == pid {
				continue
			}
			stats.RewrittenOperands++
			if up, ok := ssa.ToPhi(u); ok && up != nil && !seenAff[up.GetId()] {
				seenAff[up.GetId()] = true
				affectedPhis = append(affectedPhis, up)
			}
		}

		ssa.ReplaceValue(p, seed, func(ssa.Instruction) bool { return false })
		rewriteMachineRefs(pid, seed)

		// Remove p from its own edge operands' user lists.
		seenOp := make(map[int64]bool, len(p.Edge))
		for _, opID := range p.Edge {
			if opID == pid || seenOp[opID] {
				continue
			}
			seenOp[opID] = true
			if opVal, ok := fn.GetValueById(opID); ok && opVal != nil {
				opVal.RemoveUser(p)
			}
		}
		// Remove p from its basic block's Phi slice.
		if blk := p.GetBlock(); blk != nil {
			kept := blk.Phis[:0]
			for _, id := range blk.Phis {
				if id != pid {
					kept = append(kept, id)
				}
			}
			blk.Phis = kept
		}
		p.Edge = nil
		return affectedPhis
	}

	// Collect initial active candidate PHIs.
	active := make(map[int64]*ssa.Phi)
	var activeOrder []int64
	for _, blkID := range fn.Blocks {
		blk, ok := fn.GetBasicBlockByID(blkID)
		if !ok || blk == nil {
			continue
		}
		for _, phiID := range blk.Phis {
			val, ok := fn.GetValueById(phiID)
			if !ok || val == nil {
				continue
			}
			p, ok := ssa.ToPhi(val)
			if !ok || !isCandidate(p) {
				continue
			}
			stats.Candidates++
			active[phiID] = p
			activeOrder = append(activeOrder, phiID)
		}
	}
	if len(active) == 0 {
		return stats
	}

	// Fixed-point loop: worklist trivial elimination followed by Tarjan SCC
	// single-seed elimination. Only affected PHIs are re-queued.
	for round := 0; round < len(activeOrder)+2; round++ {
		if c.ctx != nil && c.ctx.Err() != nil {
			break
		}
		eliminatedThisRound := 0

		// Phase 1: Trivial PHI worklist (phi(x, x) and phi(x, self)).
		work := make([]*ssa.Phi, 0, len(active))
		inWork := make(map[int64]bool, len(active))
		for _, id := range activeOrder {
			if p, ok := active[id]; ok {
				work = append(work, p)
				inWork[id] = true
			}
		}
		for head := 0; head < len(work); head++ {
			p := work[head]
			pid := p.GetId()
			inWork[pid] = false
			pblk := p.GetBlock()
			if active[pid] == nil || len(p.Edge) == 0 || pblk == nil || len(p.Edge) != len(pblk.Preds) {
				continue
			}
			var seedID int64
			multi := false
			for _, opID := range p.Edge {
				if opID == pid {
					continue
				}
				if seedID == 0 {
					seedID = opID
				} else if opID != seedID {
					multi = true
					break
				}
			}
			if multi {
				if round == 0 {
					reject("multi-value")
				}
				continue
			}
			if seedID == 0 {
				if round == 0 {
					reject("unseeded-cycle")
				}
				continue
			}
			seed, reason := validateSeed(seedID, []*ssa.Phi{p})
			if reason != "" {
				if round == 0 {
					reject(reason)
				}
				continue
			}
			delete(active, pid)
			affected := detachAndReplace(p, seed)
			stats.EliminatedTrivial++
			eliminatedThisRound++
			for _, ap := range affected {
				aid := ap.GetId()
				if active[aid] != nil && !inWork[aid] {
					inWork[aid] = true
					work = append(work, ap)
				}
			}
		}

		// Phase 2: Tarjan SCC over remaining active PHI->PHI pure dependency edges.
		if len(active) >= 2 {
			sccs := tarjanPhiSCCs(active, activeOrder)
			for _, comp := range sccs {
				if len(comp) < 2 {
					continue
				}
				compSet := make(map[int64]bool, len(comp))
				for _, p := range comp {
					compSet[p.GetId()] = true
				}
				var seedID int64
				multi := false
				validEdges := true
				for _, p := range comp {
					pblk := p.GetBlock()
					if active[p.GetId()] == nil || pblk == nil || len(p.Edge) != len(pblk.Preds) {
						validEdges = false
						break
					}
					for _, opID := range p.Edge {
						if compSet[opID] {
							continue
						}
						if seedID == 0 {
							seedID = opID
						} else if opID != seedID {
							multi = true
							break
						}
					}
					if multi {
						break
					}
				}
				if !validEdges {
					continue
				}
				if multi {
					reject("multi-seed-scc")
					continue
				}
				if seedID == 0 {
					reject("unseeded-scc")
					continue
				}
				seed, reason := validateSeed(seedID, comp)
				if reason != "" {
					reject(reason)
					continue
				}
				for _, p := range comp {
					delete(active, p.GetId())
					detachAndReplace(p, seed)
					stats.EliminatedSCC++
					eliminatedThisRound++
				}
			}
		}

		if eliminatedThisRound == 0 {
			break
		}
	}

	return stats
}

func tarjanPhiSCCs(active map[int64]*ssa.Phi, order []int64) [][]*ssa.Phi {
	index := 0
	idx := make(map[int64]int, len(active))
	low := make(map[int64]int, len(active))
	onStack := make(map[int64]bool, len(active))
	var stack []int64
	var sccs [][]*ssa.Phi

	var strongConnect func(v int64)
	strongConnect = func(v int64) {
		index++
		idx[v] = index
		low[v] = index
		stack = append(stack, v)
		onStack[v] = true

		if p := active[v]; p != nil {
			for _, w := range p.Edge {
				if active[w] == nil {
					continue
				}
				if idx[w] == 0 {
					strongConnect(w)
					if low[w] < low[v] {
						low[v] = low[w]
					}
				} else if onStack[w] {
					if idx[w] < low[v] {
						low[v] = idx[w]
					}
				}
			}
		}

		if low[v] == idx[v] {
			var comp []*ssa.Phi
			for {
				k := len(stack) - 1
				w := stack[k]
				stack = stack[:k]
				onStack[w] = false
				if p := active[w]; p != nil {
					comp = append(comp, p)
				}
				if w == v {
					break
				}
			}
			if len(comp) > 0 {
				sccs = append(sccs, comp)
			}
		}
	}

	for _, id := range order {
		if active[id] != nil && idx[id] == 0 {
			strongConnect(id)
		}
	}
	return sccs
}

func phiTypesEquivalent(phiType, seedType ssa.Type) bool {
	if phiType == nil && seedType == nil {
		return true
	}
	if phiType == nil || seedType == nil {
		return false
	}
	return phiType.String() == seedType.String()
}

func computeSSABlockIdom(fn *ssa.Function) (map[int64]int64, map[int64]*ssa.BasicBlock) {
	blkMap := make(map[int64]*ssa.BasicBlock, len(fn.Blocks))
	preds := make(map[core.BlockID][]core.BlockID, len(fn.Blocks))
	succs := make(map[core.BlockID][]core.BlockID, len(fn.Blocks))
	for _, id := range fn.Blocks {
		blk, ok := fn.GetBasicBlockByID(id)
		if !ok || blk == nil {
			continue
		}
		blkMap[id] = blk
		for _, p := range blk.Preds {
			preds[core.BlockID(id)] = appendUniqueBlock(preds[core.BlockID(id)], core.BlockID(p))
			succs[core.BlockID(p)] = appendUniqueBlock(succs[core.BlockID(p)], core.BlockID(id))
		}
		for _, s := range blk.Succs {
			succs[core.BlockID(id)] = appendUniqueBlock(succs[core.BlockID(id)], core.BlockID(s))
			preds[core.BlockID(s)] = appendUniqueBlock(preds[core.BlockID(s)], core.BlockID(id))
		}
	}
	if len(fn.Blocks) == 0 {
		return nil, blkMap
	}
	entry := core.BlockID(fn.Blocks[0])
	rawIdom := dominators(context.Background(), entry, preds, succs)
	idom := make(map[int64]int64, len(rawIdom))
	for k, v := range rawIdom {
		idom[int64(k)] = int64(v)
	}
	return idom, blkMap
}

func ssaBlockDominates(idom map[int64]int64, dom, node int64) bool {
	if dom == node {
		return true
	}
	cur := node
	for steps := 0; steps <= len(idom)+1; steps++ {
		parent, ok := idom[cur]
		if !ok {
			return false
		}
		if parent == dom {
			return true
		}
		if parent == cur {
			return false
		}
		cur = parent
	}
	return false
}

func ssaValueDominatesPhi(idom map[int64]int64, blkMap map[int64]*ssa.BasicBlock, seed ssa.Value, target *ssa.Phi) bool {
	if seed == nil || target == nil || target.GetBlock() == nil {
		return false
	}
	// Parameters, constants, functions, and globals dominate every block.
	if _, ok := seed.(*ssa.Parameter); ok {
		return true
	}
	if _, ok := ssa.ToConstInst(seed); ok {
		return true
	}
	if _, ok := seed.(*ssa.Function); ok {
		return true
	}
	inst, ok := seed.(ssa.Instruction)
	if !ok {
		return true
	}
	defBlk := inst.GetBlock()
	if defBlk == nil {
		return true
	}
	defID := defBlk.GetId()
	tgtID := target.GetBlock().GetId()
	if _, ok := blkMap[defID]; !ok {
		return false
	}
	if defID == tgtID {
		// Inside the same block, only another PHI is defined at block entry;
		// regular instructions execute after PHIs and cannot dominate a PHI.
		_, isPhi := ssa.ToPhi(seed)
		return isPhi
	}
	return ssaBlockDominates(idom, defID, tgtID)
}

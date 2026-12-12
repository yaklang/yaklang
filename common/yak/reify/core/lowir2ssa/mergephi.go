package lowir2ssa

import (
	"context"
	"slices"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// planMergePhis creates a phi at every join where a register carries a value from
// more than one path. Without it a register read after a join returns whichever
// write came last in lifting order, which has no SSA meaning: the two arms usually
// assign different values.
//
// The join points come from the iterated dominance frontier of the blocks that
// write the register, which is the standard construction.
func (c *converter) planMergePhis(function core.Function) {
	c.mergePhis = make(map[core.BlockID]map[string]*ssa.Phi)
	if len(function.Blocks) == 0 {
		return
	}
	if c.blockOut == nil {
		// Keep what bindParameters recorded: an entry value is the edge value a
		// first block supplies.
		c.blockOut = make(map[core.BlockID]map[string]ssa.Value)
	}
	var preds, succs map[core.BlockID][]core.BlockID
	var entry core.BlockID
	if c.cfg != nil && c.cfg.Entry != 0 {
		preds = c.cfg.Preds
		succs = c.cfg.Succs
		entry = c.cfg.Entry
	} else {
		known := make(map[core.BlockID]bool, len(function.Blocks))
		for _, block := range function.Blocks {
			known[block.ID] = true
		}
		preds = make(map[core.BlockID][]core.BlockID, len(function.Blocks))
		succs = make(map[core.BlockID][]core.BlockID, len(function.Blocks))
		type edgePair struct{ from, to core.BlockID }
		seenEdges := make(map[edgePair]struct{}, len(function.Blocks)*2)
		for idx, block := range function.Blocks {
			if idx&255 == 0 && c.ctx != nil && c.ctx.Err() != nil {
				return
			}
			for _, target := range blockSuccessors(block) {
				if !known[target] {
					continue
				}
				ep := edgePair{from: block.ID, to: target}
				if _, dup := seenEdges[ep]; dup {
					continue
				}
				seenEdges[ep] = struct{}{}
				succs[block.ID] = append(succs[block.ID], target)
				preds[target] = append(preds[target], block.ID)
			}
		}
		entry = function.Blocks[0].ID
	}
	c.predsOf = preds
	if c.idom == nil || c.cfg == nil {
		c.idom = dominators(c.ctx, entry, preds, succs)
	}
	c.domChildRem = make(map[core.BlockID]int, len(c.idom))
	for node, parent := range c.idom {
		if node != parent && parent != 0 {
			c.domChildRem[parent]++
		}
	}
	var frontier map[core.BlockID][]core.BlockID
	if c.directIDF {
		if tr, ok := newIDFTree(c.ctx, entry, preds, succs, c.idom); ok {
			c.idf = tr
		} else {
			if c.ctx != nil && c.ctx.Err() != nil {
				return
			}
			frontier = dominanceFrontier(c.ctx, preds, c.idom)
			c.frontier = frontier
		}
	} else {
		frontier = dominanceFrontier(c.ctx, preds, c.idom)
		c.frontier = frontier
	}
	// order keeps the registers in the order the function first writes them, which
	// fixes phi identifiers without sorting on every walk.
	var order []string
	defs := make(map[string][]core.BlockID)
	type defPair struct {
		key string
		id  core.BlockID
	}
	seenDefs := make(map[defPair]struct{})
	addDef := func(key string, blockID core.BlockID) {
		if _, seen := defs[key]; !seen {
			order = append(order, key)
		}
		dp := defPair{key: key, id: blockID}
		if _, dup := seenDefs[dp]; dup {
			return
		}
		seenDefs[dp] = struct{}{}
		defs[key] = append(defs[key], blockID)
	}
	retCanonical := ""
	if ret := c.returnRegister(); ret != "" {
		retCanonical = c.registerView(ret, 0).canonical
	}
	var flagDefs []core.BlockID
	flagDefSeen := make(map[core.BlockID]bool)
	addFlagDef := func(blockID core.BlockID) {
		if !flagDefSeen[blockID] {
			flagDefSeen[blockID] = true
			flagDefs = append(flagDefs, blockID)
		}
	}
	for idx, block := range function.Blocks {
		if idx&255 == 0 && c.ctx != nil && c.ctx.Err() != nil {
			return
		}
		for _, instruction := range block.Instructions {
			if instruction.Kind == core.OpCall {
				if retCanonical != "" {
					addDef("reg:"+retCanonical, block.ID)
				}
				addFlagDef(block.ID)
				continue
			}
			if instruction.Kind != core.OpWriteRegister || len(instruction.Operands) == 0 {
				continue
			}
			operand := instruction.Operands[0]
			view := c.registerView(operand.Name, operand.Type.Bits)
			if view.canonical == "" {
				continue
			}
			if c.isFlagsRegister(view.canonical) {
				// A comparison result is bound to its own flag value, not merged as
				// data: track its defining blocks so join blocks on the dominance
				// frontier invalidate stale ancestor comparisons.
				addFlagDef(block.ID)
				continue
			}
			addDef("reg:"+view.canonical, block.ID)
		}
	}
	if len(flagDefs) > 0 {
		if c.idf != nil {
			if joins, ok := c.idf.query(c.ctx, flagDefs, nil); ok {
				for _, join := range joins {
					c.flagJoinInvalid[join] = true
				}
			}
		} else {
			work := append([]core.BlockID(nil), flagDefs...)
			inSeed := flagDefSeen
			for len(work) > 0 {
				if c.ctx.Err() != nil {
					break
				}
				b := work[0]
				work = work[1:]
				for _, join := range frontier[b] {
					if c.flagJoinInvalid[join] {
						continue
					}
					c.flagJoinInvalid[join] = true
					if !inSeed[join] {
						work = append(work, join)
					}
				}
			}
		}
	}
	// If any flag-join block evaluates a condition code (e.g. a shared Jcc
	// reached from two distinct flag-defining paths like f_jcc), materialize
	// that 1-bit condition at each flag-defining predecessor and merge it via
	// a standard SSA Phi instead of dropping the condition to undefined.
	if len(c.flagJoinInvalid) > 0 {
		seenCond := make(map[string]bool)
		for _, block := range function.Blocks {
			if !c.flagJoinInvalid[block.ID] {
				continue
			}
			for _, inst := range block.Instructions {
				if inst.Kind == core.OpCall {
					break
				}
				if inst.Kind == core.OpWriteRegister && len(inst.Operands) > 0 {
					v := c.registerView(inst.Operands[0].Name, inst.Operands[0].Type.Bits)
					if c.isFlagsRegister(v.canonical) {
						break
					}
				}
				if inst.Kind == core.OpIntrinsic && len(inst.Operands) >= 2 && inst.Operands[0].Kind == core.OperandSymbol {
					if cc, ok := conditionSymbolName(inst.Operands[0].Name); ok && cc != "" && !seenCond[cc] {
						seenCond[cc] = true
						c.joinFlagConds = append(c.joinFlagConds, cc)
					}
				}
			}
		}
		for _, cc := range c.joinFlagConds {
			key := "reg:flagcond:" + cc
			for _, defBlock := range flagDefs {
				addDef(key, defBlock)
			}
		}
	}
	if c.livenessPrune && len(order) > 0 {
		c.regLive = c.computeRegisterLiveness(c.ctx, function, preds, succs, order)
	}
	// phi identifiers and the printed text follow that order, so nothing here
	// depends on map iteration.
	for _, key := range order {
		if c.ctx != nil && c.ctx.Err() != nil {
			return
		}
		c.insertMergePhi(key, defs[key], frontier)
	}
}

// insertMergePhi walks the dominance frontier of the defining blocks and creates
// one phi per join, following the classic construction.
func (c *converter) insertMergePhi(key string, defs []core.BlockID, frontier map[core.BlockID][]core.BlockID) {
	if c.idf != nil {
		var mask []bool
		if c.regLive != nil {
			mask = c.regLive.liveMaskForIDF(c.idf, key)
		}
		joins, ok := c.idf.queryDense(c.ctx, defs, mask)
		if !ok {
			return
		}
		for _, join := range joins {
			if _, ok := c.getBlock(join); !ok {
				continue
			}
			c.newMergePhi(join, key)
		}
		return
	}
	defined := make(map[core.BlockID]bool, len(defs))
	for _, id := range defs {
		defined[id] = true
	}
	inserted := make(map[core.BlockID]bool)
	work := append([]core.BlockID(nil), defs...)
	for len(work) > 0 {
		if c.ctx.Err() != nil {
			return
		}
		blockID := work[0]
		work = work[1:]
		for _, join := range frontier[blockID] {
			if _, ok := c.getBlock(join); inserted[join] || !ok {
				continue
			}
			if c.regLive != nil && !c.regLive.isLiveAt(join, key) {
				c.regLive.stats.PrunedCandidates++
				continue
			}
			inserted[join] = true
			if c.newMergePhi(join, key) != nil && !defined[join] {
				work = append(work, join)
			}
		}
	}
}

func (c *converter) newMergePhi(blockID core.BlockID, key string) *ssa.Phi {
	target, _ := c.getBlock(blockID)
	if target == nil {
		return nil
	}
	phi := ssa.NewPhi(target, key)
	if phi == nil {
		return nil
	}
	target.Phis = append(target.Phis, phi.GetId())
	if c.mergePhis[blockID] == nil {
		c.mergePhis[blockID] = make(map[string]*ssa.Phi)
	}
	if _, seen := c.mergePhis[blockID][key]; !seen {
		c.mergePhiOrder[blockID] = append(c.mergePhiOrder[blockID], key)
	}
	c.mergePhis[blockID][key] = phi
	return phi
}

// mergePhi returns the phi the current block uses for one register.
func (c *converter) mergePhi(name string) *ssa.Phi {
	if c.isFlagsRegister(name) {
		return nil
	}
	phis := c.mergePhis[c.current]
	if phis == nil {
		return nil
	}
	return phis["reg:"+name]
}

// isFlagsRegister reports whether a register carries a comparison result. Such a
// register is not merged: the condition read resolves the comparison by the value
// id of the flag write.
func (c *converter) isFlagsRegister(name string) bool {
	if name == "" {
		return false
	}
	flags := c.facts.Registers.Flags
	if flags == "" {
		return false
	}
	return strings.EqualFold(name, c.registerView(flags, 0).canonical)
}

// recordRegisterValue remembers the value a block leaves in a register, which is
// the operand of the edge into a successor.
func (c *converter) recordRegisterValue(name string, value ssa.Value) {
	if value == nil {
		return
	}
	key := "reg:" + name
	if c.blockOut[c.current] == nil {
		c.blockOut[c.current] = make(map[string]ssa.Value)
	}
	c.blockOut[c.current][key] = value
}

// fillMergePhis fills the edge operands once every block is converted, because a
// phi edge follows the predecessor order the builder recorded.
func (c *converter) fillMergePhis() {
	// Blocks follow program order and phis follow creation order. Filling an edge
	// can create a value for a predecessor that leaves nothing behind, and the
	// order those values are created in decides their identifiers and the printed
	// text, so neither walk may depend on map iteration.
	for idx, blockID := range c.blockOrder {
		if idx&255 == 0 && c.ctx != nil && c.ctx.Err() != nil {
			return
		}
		if len(c.mergePhiOrder[blockID]) == 0 {
			continue
		}
		block, _ := c.getBlock(blockID)
		if block == nil || len(block.Preds) == 0 {
			continue
		}
		for _, key := range c.mergePhiOrder[blockID] {
			phi := c.mergePhis[blockID][key]
			vals := make([]ssa.Value, 0, len(block.Preds))
			var edgeType ssa.Type
			for _, pred := range block.Preds {
				value := c.outgoingRegisterValue(c.lowirBySSA[pred], key)
				if value == nil {
					value = c.undefinedValue(key)
				}
				if value == nil {
					break
				}
				edgeType = unifyPhiType(edgeType, value.GetType())
				vals = append(vals, value)
			}
			if len(vals) != len(block.Preds) {
				continue
			}
			edge := make([]int64, len(vals))
			for i, value := range vals {
				edge[i] = value.GetId()
				value.AddUser(phi)
			}
			phi.Edge = edge
			if edgeType != nil {
				phi.SetType(edgeType)
			}
		}
	}
}

// outgoingRegisterValue returns the value a predecessor leaves in a register. A
// block that does not write the register keeps the value it received from its own
// predecessors, so the search follows the dominator chain until it finds a write
// or a phi.
func (c *converter) outgoingRegisterValue(blockID core.BlockID, key string) ssa.Value {
	if blockID == 0 {
		return nil
	}
	if blockID != c.current && c.isConverted(blockID) {
		if cached, ok := c.domOutCache[domRegKey{block: blockID, key: key}]; ok {
			return cached
		}
	}
	var trailBuf [16]core.BlockID
	trail := trailBuf[:0]
	allConverted := true
	node := blockID
	var found ssa.Value
	maxSteps := len(c.idom) + 2
	isFlagKey := strings.HasPrefix(key, "reg:") && c.isFlagsRegister(strings.TrimPrefix(key, "reg:"))
	for steps := 0; steps <= maxSteps; steps++ {
		if node != c.current {
			if c.isConverted(node) {
				if cached, ok := c.domOutCache[domRegKey{block: node, key: key}]; ok {
					found = cached
					break
				}
				trail = append(trail, node)
			} else {
				allConverted = false
			}
		}
		if values := c.blockOut[node]; values != nil {
			if value := values[key]; value != nil {
				found = value
				break
			}
		}
		if isFlagKey && c.flagJoinInvalid[node] {
			// A join block on the dominance frontier of competing flag-writing
			// branches must not inherit a stale comparison from an ancestor above
			// the branch.
			break
		}
		if phis := c.mergePhis[node]; phis != nil {
			if phi := phis[key]; phi != nil {
				found = phi
				break
			}
		}
		if phis := c.loopPhis[node]; phis != nil {
			if phi := phis[key]; phi != nil {
				found = phi
				break
			}
		}
		parent, ok := c.idom[node]
		if !ok || parent == node || parent == 0 {
			break
		}
		node = parent
	}
	if allConverted && len(trail) > 0 {
		for _, n := range trail {
			c.domOutCache[domRegKey{block: n, key: key}] = found
		}
	}
	return found
}

func appendUniqueBlock(list []core.BlockID, value core.BlockID) []core.BlockID {
	for _, existing := range list {
		if existing == value {
			return list
		}
	}
	return append(list, value)
}

// dominators computes the immediate dominator of every reachable block with the
// Cooper-Harvey-Kennedy iterative algorithm over dense 0..N-1 reverse-postorder
// indices so large flattened CFGs run without per-step map lookups.
func dominators(ctx context.Context, entry core.BlockID, preds, succs map[core.BlockID][]core.BlockID) map[core.BlockID]core.BlockID {
	order := reversePostorder(entry, succs)
	n := len(order)
	if n == 0 {
		return nil
	}
	posOf := make(map[core.BlockID]int, n)
	for index, id := range order {
		posOf[id] = index
	}
	predIdx := make([][]int, n)
	for i, id := range order {
		ps := preds[id]
		if len(ps) == 0 {
			continue
		}
		list := make([]int, 0, len(ps))
		for _, p := range ps {
			if pi, ok := posOf[p]; ok {
				list = append(list, pi)
			}
		}
		predIdx[i] = list
	}
	idomIdx := make([]int, n)
	for i := range idomIdx {
		idomIdx[i] = -1
	}
	idomIdx[0] = 0
	maxSteps := n*2 + 8
	intersect := func(a, b int) int {
		steps := 0
		for a != b {
			for a > b {
				next := idomIdx[a]
				if next < 0 || next >= a {
					return 0
				}
				a = next
				steps++
				if steps > maxSteps {
					return 0
				}
			}
			for b > a {
				next := idomIdx[b]
				if next < 0 || next >= b {
					return 0
				}
				b = next
				steps++
				if steps > maxSteps {
					return 0
				}
			}
		}
		return a
	}
	changed := true
	maxIters := n*2 + 16
	for iter := 0; changed && iter < maxIters; iter++ {
		changed = false
		for i := 1; i < n; i++ {
			if i&255 == 0 && ctx.Err() != nil {
				return nil
			}
			candidate := -1
			for _, pi := range predIdx[i] {
				if idomIdx[pi] < 0 {
					continue
				}
				if candidate < 0 {
					candidate = pi
					continue
				}
				candidate = intersect(pi, candidate)
			}
			if candidate >= 0 && idomIdx[i] != candidate {
				idomIdx[i] = candidate
				changed = true
			}
		}
	}
	idom := make(map[core.BlockID]core.BlockID, n)
	for i, id := range order {
		if idomIdx[i] >= 0 {
			idom[id] = order[idomIdx[i]]
		}
	}
	return idom
}

func reversePostorder(entry core.BlockID, succs map[core.BlockID][]core.BlockID) []core.BlockID {
	type frame struct {
		id  core.BlockID
		pos int
	}
	visited := make(map[core.BlockID]bool, len(succs)+1)
	order := make([]core.BlockID, 0, len(succs)+1)
	visited[entry] = true
	stack := []frame{{id: entry}}
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		nbrs := succs[top.id]
		if top.pos < len(nbrs) {
			next := nbrs[top.pos]
			top.pos++
			if !visited[next] {
				visited[next] = true
				stack = append(stack, frame{id: next})
			}
			continue
		}
		order = append(order, top.id)
		stack = stack[:len(stack)-1]
	}
	for left, right := 0, len(order)-1; left < right; left, right = left+1, right-1 {
		order[left], order[right] = order[right], order[left]
	}
	return order
}

// dominanceFrontier returns, for every block, the join points its definitions
// reach, using dense 0..N-1 indices and a timestamp array for O(1) dedup.
// Blocks are ordered deterministically by BlockID so frontier traversal order
// never depends on Go map iteration order.
func dominanceFrontier(ctx context.Context, preds map[core.BlockID][]core.BlockID, idom map[core.BlockID]core.BlockID) map[core.BlockID][]core.BlockID {
	n := len(idom)
	if n == 0 {
		return nil
	}
	idOf := make([]core.BlockID, 0, n)
	for id := range idom {
		idOf = append(idOf, id)
	}
	// Inline heapsort by BlockID (zero extra imports to preserve standalone probe slicing).
	siftDown := func(root, end int) {
		for {
			child := 2*root + 1
			if child >= end {
				return
			}
			if child+1 < end && idOf[child] < idOf[child+1] {
				child++
			}
			if idOf[root] >= idOf[child] {
				return
			}
			idOf[root], idOf[child] = idOf[child], idOf[root]
			root = child
		}
	}
	for start := n/2 - 1; start >= 0; start-- {
		siftDown(start, n)
	}
	for end := n - 1; end > 0; end-- {
		idOf[0], idOf[end] = idOf[end], idOf[0]
		siftDown(0, end)
	}

	idxOf := make(map[core.BlockID]int, n)
	for i, id := range idOf {
		idxOf[id] = i
	}
	idomIdx := make([]int, n)
	for i, id := range idOf {
		if parent, ok := idom[id]; ok {
			if pi, ok := idxOf[parent]; ok {
				idomIdx[i] = pi
			} else {
				idomIdx[i] = i
			}
		} else {
			idomIdx[i] = i
		}
	}
	frontierIdx := make([][]core.BlockID, n)
	seenStamp := make([]int, n)
	stamp := 0
	for joinIdx, id := range idOf {
		blockPreds := preds[id]
		if len(blockPreds) < 2 {
			continue
		}
		if stamp&255 == 0 && ctx.Err() != nil {
			return nil
		}
		parentIdx := idomIdx[joinIdx]
		stamp++
		for _, pred := range blockPreds {
			runner, reachable := idxOf[pred]
			if !reachable {
				continue
			}
			for runner != parentIdx {
				if seenStamp[runner] == stamp {
					break
				}
				seenStamp[runner] = stamp
				frontierIdx[runner] = append(frontierIdx[runner], id)
				next := idomIdx[runner]
				if next == runner {
					break
				}
				runner = next
			}
		}
	}
	frontier := make(map[core.BlockID][]core.BlockID, n)
	for i, list := range frontierIdx {
		if len(list) > 0 {
			frontier[idOf[i]] = list
		}
	}
	// The predecessor map has no iteration order. Each list determines
	// the order in which register phis acquire their SSA identifiers.
	for _, joins := range frontier {
		slices.Sort(joins)
	}
	return frontier
}

// blockSuccessors returns the blocks one block can continue to.
func blockSuccessors(block core.Block) []core.BlockID {
	if len(block.Instructions) == 0 {
		return nil
	}
	last := block.Instructions[len(block.Instructions)-1]
	switch last.Kind {
	case core.OpJump, core.OpSwitch:
		return last.Targets
	case core.OpBranch:
		return last.LocalBranchTargets()
	default:
		return nil
	}
}

package lowir2ssa

import (
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// memorySlotKind classifies an address expression for alias decisions. Two
// frame slots with different keys cannot overlap, and neither can two constant
// addresses. Every other pair is treated as possibly aliasing, because the
// conversion performs no points-to analysis.
type memorySlotKind int

const (
	memorySlotOther memorySlotKind = iota
	memorySlotFrame
	memorySlotConstant
)

func (c *converter) classifyMemorySlot(key string, operand core.Operand) memorySlotKind {
	if strings.HasPrefix(key, "const:") {
		return memorySlotConstant
	}
	if operand.Kind == core.OperandValue {
		// Classify the whole address chain: a slot is addressed through the
		// stack or frame pointer plus constant offsets, and the chain may pass
		// through copies and casts. Testing only the direct value would call
		// every frame slot an alias of every other one.
		if c.isFixedFrameAddress(operand.Value, 0, make(map[core.ValueID]bool)) {
			return memorySlotFrame
		}
	}
	return memorySlotOther
}

func (c *converter) isConstantCoreValue(id core.ValueID, depth int, visiting map[core.ValueID]bool) bool {
	if c.constCoreMemo != nil {
		if cached, ok := c.constCoreMemo[id]; ok {
			return cached
		}
	}
	if depth > 16 || visiting[id] {
		return false
	}
	if value, ok := c.values[id]; ok && value != nil {
		if _, isConst := ssa.ToConstInst(value); isConst {
			if c.constCoreMemo == nil {
				c.constCoreMemo = make(map[core.ValueID]bool, 64)
			}
			c.constCoreMemo[id] = true
			return true
		}
	}
	def, ok := c.defOf(id)
	if !ok {
		return false
	}
	visiting[id] = true
	res := false
	switch def.Kind {
	case core.OpConstant:
		res = true
	case core.OpCopy:
		res = len(def.Operands) > 0 && def.Operands[0].Kind == core.OperandValue &&
			c.isConstantCoreValue(def.Operands[0].Value, depth+1, visiting)
	}
	delete(visiting, id)
	if c.constCoreMemo == nil {
		c.constCoreMemo = make(map[core.ValueID]bool, 64)
	}
	c.constCoreMemo[id] = res
	return res
}

// isFixedFrameAddress reports whether id computes a constant offset from the
// stack or frame pointer (for example rsp + 0x18). Indexed accesses such as
// rsp + rdx + 0x18 return false so array/slice stores stay observable.
func (c *converter) isFixedFrameAddress(id core.ValueID, depth int, visiting map[core.ValueID]bool) bool {
	if c.fixedFrameMemo != nil {
		if cached, ok := c.fixedFrameMemo[id]; ok {
			return cached
		}
	}
	if depth > 16 || visiting[id] {
		return false
	}
	def, ok := c.defOf(id)
	if !ok {
		return false
	}
	visiting[id] = true
	res := false
	switch def.Kind {
	case core.OpReadRegister:
		if len(def.Operands) > 0 {
			canonical := c.registerView(def.Operands[0].Name, def.Operands[0].Type.Bits).canonical
			if canonical != "" {
				if canonical == c.registerView(c.facts.Frame.StackPointer, 0).canonical {
					res = true
				} else if fp := c.facts.Frame.FramePointer; fp != "" && canonical == c.registerView(fp, 0).canonical {
					res = true
				}
			}
		}
	case core.OpCopy:
		res = len(def.Operands) > 0 && def.Operands[0].Kind == core.OperandValue &&
			c.isFixedFrameAddress(def.Operands[0].Value, depth+1, visiting)
	case core.OpAdd:
		if len(def.Operands) >= 2 && def.Operands[0].Kind == core.OperandValue && def.Operands[1].Kind == core.OperandValue {
			a, b := def.Operands[0].Value, def.Operands[1].Value
			if c.isFixedFrameAddress(a, depth+1, visiting) && c.isConstantCoreValue(b, depth+1, visiting) {
				res = true
			} else if c.isFixedFrameAddress(b, depth+1, visiting) && c.isConstantCoreValue(a, depth+1, visiting) {
				res = true
			}
		}
	case core.OpSub, core.OpAnd:
		if len(def.Operands) >= 2 && def.Operands[0].Kind == core.OperandValue && def.Operands[1].Kind == core.OperandValue {
			res = c.isFixedFrameAddress(def.Operands[0].Value, depth+1, visiting) &&
				c.isConstantCoreValue(def.Operands[1].Value, depth+1, visiting)
		}
	}
	delete(visiting, id)
	if c.fixedFrameMemo == nil {
		c.fixedFrameMemo = make(map[core.ValueID]bool, 64)
	}
	c.fixedFrameMemo[id] = res
	return res
}

func memorySlotsMayAlias(key string, kind memorySlotKind, other string, otherKind memorySlotKind) bool {
	if key == other {
		return true
	}
	switch {
	case kind == memorySlotFrame && otherKind == memorySlotFrame:
		return false
	case kind == memorySlotConstant && otherKind == memorySlotConstant:
		return false
	case kind == memorySlotFrame && otherKind == memorySlotConstant:
		return false
	case kind == memorySlotConstant && otherKind == memorySlotFrame:
		return false
	}
	return true
}

// slotInterval records a normalized byte interval `[start, start+width)` on a
// named base (`entry_sp`, `sp`, `fp`, or `const`) so partial overlaps such as
// 8-byte `[rsp+0x10]` vs 4-byte `[rsp+0x14]` or `[rbp-0x10]` vs `[rsp+0x20]`
// properly invalidate each other.
type slotInterval struct {
	base  string
	start int64
	width int64
	known bool
}

func slotIntervalsMayOverlap(a, b slotInterval) bool {
	if !a.known || !b.known || a.base == "" || a.base != b.base {
		return true
	}
	wA := a.width
	if wA <= 0 {
		wA = 16
	}
	wB := b.width
	if wB <= 0 {
		wB = 16
	}
	return a.start < b.start+wB && b.start < a.start+wA
}

type staticFrameResult struct {
	base string
	off  int64
	ok   bool
}

// resolveStaticFrameOffset decomposes a LowIR frame address chain into
// (canonicalBaseReg, signedByteDelta) so `add(rbp, -16)` and `sub(rbp, 16)`
// map to the exact same interval even when frameParam is unavailable.
func (c *converter) resolveStaticFrameOffset(id core.ValueID, depth int, visiting map[core.ValueID]bool) (string, int64, bool) {
	if c.staticFrameMemo != nil {
		if cached, ok := c.staticFrameMemo[id]; ok {
			return cached.base, cached.off, cached.ok
		}
	}
	if depth > 16 || visiting[id] {
		return "", 0, false
	}
	def, ok := c.defOf(id)
	if !ok {
		return "", 0, false
	}
	visiting[id] = true
	var res staticFrameResult
	switch def.Kind {
	case core.OpReadRegister:
		if len(def.Operands) > 0 {
			canon := c.registerView(def.Operands[0].Name, def.Operands[0].Type.Bits).canonical
			if canon != "" {
				if canon == c.registerView(c.facts.Frame.StackPointer, 0).canonical {
					res = staticFrameResult{base: canon, ok: true}
				} else if fp := c.facts.Frame.FramePointer; fp != "" && canon == c.registerView(fp, 0).canonical {
					res = staticFrameResult{base: canon, ok: true}
				}
			}
		}
	case core.OpCopy:
		if len(def.Operands) > 0 && def.Operands[0].Kind == core.OperandValue {
			res.base, res.off, res.ok = c.resolveStaticFrameOffset(def.Operands[0].Value, depth+1, visiting)
		}
	case core.OpAdd:
		if len(def.Operands) >= 2 && def.Operands[0].Kind == core.OperandValue && def.Operands[1].Kind == core.OperandValue {
			if base, off, ok := c.resolveStaticFrameOffset(def.Operands[0].Value, depth+1, visiting); ok {
				if imm, okImm := c.constantAddress(def.Operands[1].Value); okImm {
					res = staticFrameResult{base: base, off: off + int64(imm), ok: true}
				}
			}
			if !res.ok {
				if base, off, ok := c.resolveStaticFrameOffset(def.Operands[1].Value, depth+1, visiting); ok {
					if imm, okImm := c.constantAddress(def.Operands[0].Value); okImm {
						res = staticFrameResult{base: base, off: off + int64(imm), ok: true}
					}
				}
			}
		}
	case core.OpSub:
		if len(def.Operands) >= 2 && def.Operands[0].Kind == core.OperandValue && def.Operands[1].Kind == core.OperandValue {
			if base, off, ok := c.resolveStaticFrameOffset(def.Operands[0].Value, depth+1, visiting); ok {
				if imm, okImm := c.constantAddress(def.Operands[1].Value); okImm {
					res = staticFrameResult{base: base, off: off - int64(imm), ok: true}
				}
			}
		}
	}
	delete(visiting, id)
	if c.staticFrameMemo == nil {
		c.staticFrameMemo = make(map[core.ValueID]staticFrameResult, 64)
	}
	c.staticFrameMemo[id] = res
	return res.base, res.off, res.ok
}

func (c *converter) slotIntervalOf(kind memorySlotKind, operand core.Operand, width int64) slotInterval {
	switch kind {
	case memorySlotFrame:
		if val := c.operandValue(operand); val != nil {
			if off, ok := c.frameOffsetValue(val, 0); ok {
				return slotInterval{base: "entry_sp", start: off, width: width, known: true}
			}
		}
		if operand.Kind == core.OperandValue {
			if base, off, ok := c.resolveStaticFrameOffset(operand.Value, 0, make(map[core.ValueID]bool)); ok {
				return slotInterval{base: "reg:" + base, start: off, width: width, known: true}
			}
		}
		return slotInterval{}
	case memorySlotConstant:
		if operand.Kind == core.OperandValue {
			if addr, ok := c.constantAddress(operand.Value); ok {
				return slotInterval{base: "const", start: int64(addr), width: width, known: true}
			}
		}
		return slotInterval{}
	default:
		return slotInterval{}
	}
}

// memState snapshots the per-block memory forwarding table at the end of a
// converted basic block so sibling branches never leak stores into each other
// and join blocks invalidate slots modified on competing paths.
type memSnapEntry struct {
	key      string
	valid    bool
	kind     memorySlotKind
	val      ssa.Value
	width    int64
	interval slotInterval
}

type memState struct {
	entries []memSnapEntry
}

// detectFrameAddressEscape reports whether function passes any stack/frame
// address to a call (directly via an argument register or indirectly by storing
// a non-bare frame address into memory, such as a cdecl stack argument or local
// pointer variable). Propagates frame-derived registers across CFG edges via
// fixed-point iteration so cross-block frame escapes are never missed.
func (c *converter) detectFrameAddressEscape(function core.Function) bool {
	spCanon := ""
	if sp := c.facts.Frame.StackPointer; sp != "" {
		spCanon = c.registerView(sp, 0).canonical
	}
	fpCanon := ""
	if fp := c.facts.Frame.FramePointer; fp != "" {
		fpCanon = c.registerView(fp, 0).canonical
	}
	if spCanon == "" && fpCanon == "" {
		return false
	}
	argCanons := make(map[string]bool)
	for _, name := range c.argumentRegisters() {
		if canon := c.registerView(name, 0).canonical; canon != "" {
			argCanons[canon] = true
		}
	}
	hasCall := false
	blockByID := make(map[core.BlockID]int, len(function.Blocks))
	succs := make([][]int, len(function.Blocks))
	for i, block := range function.Blocks {
		blockByID[block.ID] = i
		for _, inst := range block.Instructions {
			if inst.Kind == core.OpCall {
				hasCall = true
			}
		}
	}
	if !hasCall {
		return false
	}
	for i, block := range function.Blocks {
		if len(block.Instructions) == 0 {
			continue
		}
		last := block.Instructions[len(block.Instructions)-1]
		for _, target := range last.Targets {
			if dst, ok := blockByID[target]; ok {
				succs[i] = append(succs[i], dst)
			}
		}
	}

	inReg := make([]map[string]bool, len(function.Blocks))
	for i := range function.Blocks {
		m := make(map[string]bool, 4)
		if spCanon != "" {
			m[spCanon] = true
		}
		if fpCanon != "" {
			m[fpCanon] = true
		}
		inReg[i] = m
	}
	inQueue := make([]bool, len(function.Blocks))
	queue := make([]int, 0, len(function.Blocks))
	for i := range function.Blocks {
		queue = append(queue, i)
		inQueue[i] = true
	}
	// Monotone union dataflow over registers holding frame-derived addresses.
	// At most O(|B| * |Regs|) iterations; cap total visits defensively.
	maxVisits := len(function.Blocks)*8 + 64
	visits := 0
	for len(queue) > 0 && visits < maxVisits {
		visits++
		bIdx := queue[0]
		queue = queue[1:]
		inQueue[bIdx] = false

		frameReg := make(map[string]bool, len(inReg[bIdx])+2)
		for k, v := range inReg[bIdx] {
			if v {
				frameReg[k] = true
			}
		}
		frameVal := make(map[core.ValueID]bool)
		bareFP := make(map[core.ValueID]bool)
		for _, inst := range function.Blocks[bIdx].Instructions {
			switch inst.Kind {
			case core.OpReadRegister:
				if len(inst.Operands) == 0 || len(inst.Results) == 0 {
					continue
				}
				canon := c.registerView(inst.Operands[0].Name, inst.Operands[0].Type.Bits).canonical
				if frameReg[canon] {
					id := inst.Results[0].ID
					frameVal[id] = true
					if canon == fpCanon && fpCanon != "" {
						bareFP[id] = true
					}
				}
			case core.OpCopy, core.OpZeroExtend, core.OpSignExtend:
				if len(inst.Operands) > 0 && len(inst.Results) > 0 && inst.Operands[0].Kind == core.OperandValue {
					src := inst.Operands[0].Value
					if frameVal[src] {
						dst := inst.Results[0].ID
						frameVal[dst] = true
						if bareFP[src] {
							bareFP[dst] = true
						}
					}
				}
			case core.OpAdd, core.OpSub, core.OpAnd:
				if len(inst.Operands) >= 2 && len(inst.Results) > 0 {
					a, b := inst.Operands[0], inst.Operands[1]
					if a.Kind == core.OperandValue && frameVal[a.Value] {
						frameVal[inst.Results[0].ID] = true
					} else if inst.Kind == core.OpAdd && b.Kind == core.OperandValue && frameVal[b.Value] {
						frameVal[inst.Results[0].ID] = true
					}
				}
			case core.OpWriteRegister:
				if len(inst.Operands) < 2 {
					continue
				}
				canon := c.registerView(inst.Operands[0].Name, inst.Operands[0].Type.Bits).canonical
				isFrame := inst.Operands[1].Kind == core.OperandValue && frameVal[inst.Operands[1].Value]
				if canon == spCanon || canon == fpCanon {
					frameReg[canon] = true
					continue
				}
				if isFrame {
					frameReg[canon] = true
				} else {
					delete(frameReg, canon)
				}
				if isFrame && argCanons[canon] {
					return true
				}
			case core.OpStore:
				if len(inst.Operands) >= 2 && inst.Operands[1].Kind == core.OperandValue {
					valID := inst.Operands[1].Value
					if frameVal[valID] && !bareFP[valID] {
						return true
					}
				}
			case core.OpCall:
				for _, op := range inst.Operands[1:] {
					if op.Kind == core.OperandValue && frameVal[op.Value] {
						return true
					}
				}
				for arg := range argCanons {
					if frameReg[arg] {
						return true
					}
				}
			}
		}
		for _, succIdx := range succs[bIdx] {
			changed := false
			for reg := range frameReg {
				if !inReg[succIdx][reg] {
					inReg[succIdx][reg] = true
					changed = true
				}
			}
			if changed && !inQueue[succIdx] {
				inQueue[succIdx] = true
				queue = append(queue, succIdx)
			}
		}
	}
	return false
}

// planMemoryJoins computes which memory keys are invalidated at each CFG join
// block (the iterated dominance frontier of blocks storing to that key) and
// prunes loop-carried memory phis whose stores do not dominate every back edge.
func (c *converter) planMemoryJoins(function core.Function) {
	if len(function.Blocks) == 0 {
		return
	}
	c.frameAddressEscapes = c.detectFrameAddressEscape(function)
	blockPos := make(map[core.BlockID]int, len(function.Blocks))
	defs := make(map[string][]core.BlockID)
	defSet := make(map[string]map[core.BlockID]bool)
	keyKind := make(map[string]memorySlotKind)
	var otherDefs []core.BlockID
	otherDefSet := make(map[core.BlockID]bool)
	var callBlocks []core.BlockID
	callBlockSet := make(map[core.BlockID]bool)
	var vecStoreBlocks []core.BlockID
	vecStoreSet := make(map[core.BlockID]bool)
	regWriteBlocks := make(map[string][]core.BlockID)
	regWriteSeen := make(map[string]map[core.BlockID]bool)
	allOtherKeys := make(map[string]struct{})
	for pos, block := range function.Blocks {
		if pos&255 == 0 && c.ctx != nil && c.ctx.Err() != nil {
			return
		}
		blockPos[block.ID] = pos
		for _, inst := range block.Instructions {
			if inst.Kind == core.OpWriteRegister && len(inst.Operands) >= 1 {
				rawName := inst.Operands[0].Name
				view := c.registerView(rawName, inst.Operands[0].Type.Bits)
				for _, rname := range []string{view.canonical, rawName} {
					if rname == "" {
						continue
					}
					rk := "reg:" + rname
					if regWriteSeen[rk] == nil {
						regWriteSeen[rk] = make(map[core.BlockID]bool)
					}
					if !regWriteSeen[rk][block.ID] {
						regWriteSeen[rk][block.ID] = true
						regWriteBlocks[rk] = append(regWriteBlocks[rk], block.ID)
					}
				}
				continue
			}
			if inst.Kind == core.OpLoad && len(inst.Operands) > 0 {
				key := c.addressMemoryKey(inst.Operands[0])
				if c.classifyMemorySlot(key, inst.Operands[0]) == memorySlotOther {
					allOtherKeys[key] = struct{}{}
				}
				continue
			}
			if inst.Kind == core.OpCall {
				if !callBlockSet[block.ID] {
					callBlockSet[block.ID] = true
					callBlocks = append(callBlocks, block.ID)
				}
				if !otherDefSet[block.ID] {
					otherDefSet[block.ID] = true
					otherDefs = append(otherDefs, block.ID)
				}
				continue
			}
			if inst.Kind == core.OpIntrinsic && len(inst.Operands) > 0 && inst.Operands[0].Kind == core.OperandSymbol && inst.Operands[0].Name == "vec.store128" {
				if !vecStoreSet[block.ID] {
					vecStoreSet[block.ID] = true
					vecStoreBlocks = append(vecStoreBlocks, block.ID)
				}
				if !otherDefSet[block.ID] {
					otherDefSet[block.ID] = true
					otherDefs = append(otherDefs, block.ID)
				}
				continue
			}
			if inst.Kind != core.OpStore || len(inst.Operands) < 2 {
				continue
			}
			key := c.addressMemoryKey(inst.Operands[0])
			c.memWritten[key] = true
			kind := c.classifyMemorySlot(key, inst.Operands[0])
			keyKind[key] = kind
			if kind == memorySlotOther {
				allOtherKeys[key] = struct{}{}
			}
			if defSet[key] == nil {
				defSet[key] = make(map[core.BlockID]bool)
			}
			if !defSet[key][block.ID] {
				defSet[key][block.ID] = true
				defs[key] = append(defs[key], block.ID)
			}
			if kind == memorySlotOther {
				if !otherDefSet[block.ID] {
					otherDefSet[block.ID] = true
					otherDefs = append(otherDefs, block.ID)
				}
			}
		}
	}
	computeIDF := func(seed []core.BlockID) map[core.BlockID]bool {
		inSeed := make(map[core.BlockID]bool, len(seed))
		for _, id := range seed {
			inSeed[id] = true
		}
		idf := make(map[core.BlockID]bool)
		work := append([]core.BlockID(nil), seed...)
		steps := 0
		for len(work) > 0 {
			if steps&255 == 0 && c.ctx != nil && c.ctx.Err() != nil {
				return idf
			}
			steps++
			b := work[0]
			work = work[1:]
			for _, join := range c.frontier[b] {
				if idf[join] {
					continue
				}
				idf[join] = true
				if !inSeed[join] {
					work = append(work, join)
				}
			}
		}
		return idf
	}
	for key, defBlocks := range defs {
		if c.ctx != nil && c.ctx.Err() != nil {
			return
		}
		for join := range computeIDF(defBlocks) {
			if c.memJoinInvalid[join] == nil {
				c.memJoinInvalid[join] = make(map[string]bool)
			}
			c.memJoinInvalid[join][key] = true
		}
	}
	for join := range computeIDF(otherDefs) {
		c.memJoinOther[join] = true
	}
	if c.frameAddressEscapes && len(callBlocks) > 0 {
		for join := range computeIDF(callBlocks) {
			c.memJoinFrame[join] = true
		}
	}
	if len(vecStoreBlocks) > 0 {
		for join := range computeIDF(vecStoreBlocks) {
			c.memJoinOther[join] = true
			c.memJoinFrame[join] = true
		}
	}

	// Keep a loop-carried memory phi only when every back-edge predecessor of
	// the loop header is unconditionally dominated inside the loop by a store
	// to that key (with no competing conditional store reaching the back edge).
	for header, keys := range c.loopCarried {
		if c.ctx != nil && c.ctx.Err() != nil {
			return
		}
		headerPos, ok := blockPos[header]
		if !ok {
			continue
		}
		var backPreds []core.BlockID
		for _, pred := range c.predsOf[header] {
			if pos, ok := blockPos[pred]; ok && pos >= headerPos {
				backPreds = append(backPreds, pred)
			}
		}
		if len(backPreds) == 0 {
			delete(c.loopCarried, header)
			continue
		}
		kept := keys[:0]
		for _, key := range keys {
			if kind, ok := keyKind[key]; ok {
				if kind == memorySlotFrame && c.memJoinFrame[header] {
					continue
				}
				if kind != memorySlotFrame && c.memJoinOther[header] {
					continue
				}
			}
			stores := defSet[key]
			safe := len(stores) > 0
			for _, pred := range backPreds {
				if !safe {
					break
				}
				// Walk up idom from pred to header looking for a dominating
				// store to key with no intervening join invalidation.
				node := pred
				foundStore := false
				maxDomSteps := len(c.idom) + 2
				for steps := 0; steps <= maxDomSteps; steps++ {
					if stores[node] {
						foundStore = true
						break
					}
					if c.memJoinInvalid[node] != nil && c.memJoinInvalid[node][key] {
						break
					}
					if node == header {
						break
					}
					parent, hasDom := c.idom[node]
					if !hasDom || parent == node || parent == 0 {
						break
					}
					node = parent
				}
				if !foundStore {
					safe = false
				}
			}
			if safe {
				kept = append(kept, key)
				if inv := c.memJoinInvalid[header]; inv != nil {
					delete(inv, key)
				}
			}
		}
		if len(kept) == 0 {
			delete(c.loopCarried, header)
		} else {
			c.loopCarried[header] = kept
		}
	}
	if len(regWriteBlocks) > 0 && len(allOtherKeys) > 0 {
		for regKey, rBlocks := range regWriteBlocks {
			var matching []string
			for key := range allOtherKeys {
				if key == regKey || strings.Contains(key, regKey) {
					matching = append(matching, key)
				}
			}
			if len(matching) == 0 {
				continue
			}
			invalidJoins := computeIDF(rBlocks)
			for _, rb := range rBlocks {
				if rbPos, ok := blockPos[rb]; ok {
					for _, pred := range c.predsOf[rb] {
						if pPos, ok := blockPos[pred]; ok && pPos >= rbPos {
							invalidJoins[rb] = true
						}
					}
				}
			}
			for join := range invalidJoins {
				if c.memJoinInvalid[join] == nil {
					c.memJoinInvalid[join] = make(map[string]bool)
				}
				for _, key := range matching {
					c.memJoinInvalid[join][key] = true
				}
				if lc := c.loopCarried[join]; len(lc) > 0 {
					kept := lc[:0]
					for _, key := range lc {
						drop := false
						for _, mk := range matching {
							if key == mk {
								drop = true
								break
							}
						}
						if !drop {
							kept = append(kept, key)
						}
					}
					if len(kept) == 0 {
						delete(c.loopCarried, join)
					} else {
						c.loopCarried[join] = kept
					}
				}
			}
		}
	}
}

// enterBlockMemory initializes the converter's memory forwarding state for
// blockID from its immediate dominator and clears any slots invalidated by
// competing paths meeting at blockID.
func (c *converter) enterBlockMemory(blockID core.BlockID) {
	c.memoryValid = resetMap(c.memoryValid)
	c.memoryKind = resetMap(c.memoryKind)
	c.memoryCurrent = resetMap(c.memoryCurrent)
	c.memorySlotVal = resetMap(c.memorySlotVal)
	c.memorySlotWidth = resetMap(c.memorySlotWidth)
	c.memorySlotInterval = resetMap(c.memorySlotInterval)
	c.validOther = resetMap(c.validOther)
	c.validConst = resetMap(c.validConst)
	c.validFrame = resetMap(c.validFrame)
	c.memBaseSnap = nil

	var baseSnap *memState
	if dom, ok := c.idom[blockID]; ok && dom != blockID && c.convertedBlocks[dom] {
		if snap, ok := c.memBlockOut[dom]; ok {
			for _, e := range snap.entries {
				c.memoryValid[e.key] = e.valid
				c.memoryKind[e.key] = e.kind
				if e.valid {
					c.trackValidSlot(e.key, e.kind)
				}
				if e.val != nil {
					c.memorySlotVal[e.key] = e.val
				}
				if e.width != 0 {
					c.memorySlotWidth[e.key] = e.width
				}
				if e.interval != (slotInterval{}) {
					c.memorySlotInterval[e.key] = e.interval
				}
			}
			s := snap
			baseSnap = &s
			if rem := c.domChildRem[dom]; rem > 0 {
				if rem == 1 {
					delete(c.memBlockOut, dom)
					delete(c.domChildRem, dom)
				} else {
					c.domChildRem[dom] = rem - 1
				}
			}
		}
	}
	joinMutated := false
	if inv := c.memJoinInvalid[blockID]; len(inv) > 0 {
		for key := range inv {
			if c.memoryValid[key] || c.memorySlotVal[key] != nil {
				joinMutated = true
			}
			c.invalidateMemorySlot(key)
		}
	}
	if c.memJoinOther[blockID] {
		if len(c.validOther) > 0 || len(c.validConst) > 0 {
			joinMutated = true
		}
		c.invalidatePartition(memorySlotOther)
		c.invalidatePartition(memorySlotConstant)
	}
	if c.memJoinFrame[blockID] {
		if len(c.validFrame) > 0 {
			joinMutated = true
		}
		c.invalidatePartition(memorySlotFrame)
	}
	if baseSnap != nil && !joinMutated {
		c.memBaseSnap = baseSnap
	}
}

func (c *converter) trackValidSlot(key string, kind memorySlotKind) {
	switch kind {
	case memorySlotFrame:
		if c.validFrame == nil {
			c.validFrame = make(map[string]struct{})
		}
		c.validFrame[key] = struct{}{}
	case memorySlotConstant:
		if c.validConst == nil {
			c.validConst = make(map[string]struct{})
		}
		c.validConst[key] = struct{}{}
	default:
		if c.validOther == nil {
			c.validOther = make(map[string]struct{})
		}
		c.validOther[key] = struct{}{}
	}
}

func (c *converter) invalidateMemorySlot(key string) {
	c.memBaseSnap = nil
	c.memoryValid[key] = false
	delete(c.memorySlotVal, key)
	delete(c.validFrame, key)
	delete(c.validConst, key)
	delete(c.validOther, key)
}

func (c *converter) invalidatePartition(kind memorySlotKind) {
	var set map[string]struct{}
	switch kind {
	case memorySlotFrame:
		set = c.validFrame
	case memorySlotConstant:
		set = c.validConst
	default:
		set = c.validOther
	}
	if len(set) > 0 {
		c.memBaseSnap = nil
	}
	for key := range set {
		c.memoryValid[key] = false
		delete(c.memorySlotVal, key)
		delete(set, key)
	}
}

// invalidateMemoryOnCall clears cached memory slot values that an invoked
// callee may mutate: globals/heap/pointer-addressed slots are always
// invalidated, while local frame slots are invalidated whenever a frame-derived
// address escapes to a call.
func (c *converter) invalidateMemoryOnCall(args []ssa.Value) {
	invFrame := c.frameAddressEscapes
	if !invFrame {
		for _, arg := range args {
			if _, ok := c.frameOffsetValue(arg, 0); ok {
				invFrame = true
				break
			}
		}
	}
	c.invalidatePartition(memorySlotOther)
	c.invalidatePartition(memorySlotConstant)
	if invFrame {
		c.invalidatePartition(memorySlotFrame)
	}
}

// leaveBlockMemory snapshots the memory forwarding state leaving blockID only
// when blockID dominates at least one remaining child block.
func (c *converter) leaveBlockMemory(blockID core.BlockID) {
	if c.domChildRem[blockID] <= 0 {
		return
	}
	if c.memBaseSnap != nil {
		c.memBlockOut[blockID] = *c.memBaseSnap
		return
	}
	if len(c.memoryValid) == 0 && len(c.memoryKind) == 0 && len(c.memorySlotVal) == 0 {
		c.memBlockOut[blockID] = memState{}
		return
	}
	entries := make([]memSnapEntry, 0, len(c.memoryValid))
	seen := make(map[string]struct{}, len(c.memoryValid))
	for k, valid := range c.memoryValid {
		seen[k] = struct{}{}
		entries = append(entries, memSnapEntry{
			key:      k,
			valid:    valid,
			kind:     c.memoryKind[k],
			val:      c.memorySlotVal[k],
			width:    c.memorySlotWidth[k],
			interval: c.memorySlotInterval[k],
		})
	}
	for k, kind := range c.memoryKind {
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		entries = append(entries, memSnapEntry{
			key:      k,
			kind:     kind,
			val:      c.memorySlotVal[k],
			width:    c.memorySlotWidth[k],
			interval: c.memorySlotInterval[k],
		})
	}
	c.memBlockOut[blockID] = memState{entries: entries}
}

// recordMemoryStore marks the written slot as current and invalidates every slot
// a later read can no longer trust, including partially overlapping byte ranges
// within the same stack frame or constant address region.
func (c *converter) recordMemoryStore(key string, operand core.Operand, storeWidth int64) {
	c.memBaseSnap = nil
	kind := c.classifyMemorySlot(key, operand)
	iv := c.slotIntervalOf(kind, operand, storeWidth)
	switch kind {
	case memorySlotFrame:
		c.invalidatePartition(memorySlotOther)
		for otherKey := range c.validFrame {
			if otherKey == key {
				continue
			}
			if slotIntervalsMayOverlap(iv, c.memorySlotInterval[otherKey]) {
				c.invalidateMemorySlot(otherKey)
			}
		}
	case memorySlotConstant:
		c.invalidatePartition(memorySlotOther)
		for otherKey := range c.validConst {
			if otherKey == key {
				continue
			}
			if slotIntervalsMayOverlap(iv, c.memorySlotInterval[otherKey]) {
				c.invalidateMemorySlot(otherKey)
			}
		}
	default:
		// An arbitrary pointer write may alias any currently valid slot.
		c.invalidatePartition(memorySlotOther)
		c.invalidatePartition(memorySlotConstant)
		c.invalidatePartition(memorySlotFrame)
	}
	c.memoryKind[key] = kind
	c.memoryValid[key] = true
	if c.memorySlotWidth == nil {
		c.memorySlotWidth = make(map[string]int64)
	}
	c.memorySlotWidth[key] = storeWidth
	if c.memorySlotInterval == nil {
		c.memorySlotInterval = make(map[string]slotInterval)
	}
	c.memorySlotInterval[key] = iv
	c.trackValidSlot(key, kind)
}

func (c *converter) memoryValidAt(key string) bool {
	valid, ok := c.memoryValid[key]
	return ok && valid
}

// memoryInvalidatedAt reports that a store through a may-aliasing address
// cleared this slot. The fact table still holds the older store for the exact
// object, so folding from it would ignore the aliasing write.
func (c *converter) memoryInvalidatedAt(key string) bool {
	valid, ok := c.memoryValid[key]
	return ok && !valid
}

// emitMemoryRead materializes a memory read as a native SSA value plus a
// relational fact. It deliberately emits no OpLoad/OpSpill instruction.
func (c *converter) emitMemoryRead(instruction core.Instruction, address core.Operand, frameSpill bool) ssa.Value {
	c.recordAddressPlace(address)
	addressValue := c.values[address.Value]
	if addressValue == nil || (addressValue.IsUndefined() && !c.isMemoryRead(addressValue)) {
		if len(instruction.Results) == 0 {
			return nil
		}
		return c.builder.EmitUndefined("memory")
	}
	read := c.builder.EmitUndefined("memory")
	if read == nil {
		return nil
	}
	var typ ssa.Type
	var rawBits uint16
	if len(instruction.Results) > 0 {
		rawBits = instruction.Results[0].Type.Bits
		typ = c.typeFor(instruction.Results[0].Type)
		read.SetType(typ)
	}
	ssa.RecordMemoryRead(read, addressValue, typ, frameSpill)
	c.markMemoryRead(read.GetId(), false)
	// A 128-bit vector load (e.g., AArch64 LDR/LDUR qN) covers two 8-byte
	// machine words. Record the trailing word(s) with MemOpFlagVector so
	// struct recovery sees the full accessed byte span without distorting the
	// scalar SSA value.
	if !frameSpill && rawBits > 64 {
		c.recordVectorChunksFrom(addressValue, 8, int64((rawBits+7)/8), false)
	}
	return read
}

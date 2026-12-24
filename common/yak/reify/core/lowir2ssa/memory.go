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
	if value, ok := c.getVal(id); ok {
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

// memorySlotMeta records the frame offset of a slot when known.
type memorySlotMeta struct {
	offset    int64
	width     int64
	hasOffset bool
}

// noteFrameEscape records a frame address published to a callee or non-local
// memory, so later calls invalidate only that slot.
func (c *converter) noteFrameEscape(value ssa.Value) {
	if value == nil || c.frameParam == nil {
		return
	}
	if offset, ok := c.frameOffsetValue(value, 0); ok {
		c.escapedOffsets[offset] = true
		return
	}
	if c.mayContainFrameAddress(value, 0, make(map[int64]bool)) {
		c.frameEscapeAll = true
		return
	}
	if _, isPhi := value.(*ssa.Phi); isPhi && c.frameAddressEscapes {
		// An unsealed phi has no edge list yet; the static escape scan is
		// the remaining evidence that a frame address may flow here.
		c.frameEscapeAll = true
	}
}

func (c *converter) mayContainFrameAddress(value ssa.Value, depth int, seen map[int64]bool) bool {
	if value == nil || depth > 12 {
		return false
	}
	id := value.GetId()
	if c.frameParam != nil && id == c.frameParam.GetId() {
		return true
	}
	if id != 0 {
		if seen[id] {
			return false
		}
		seen[id] = true
	}
	if _, ok := c.frameOffsetValue(value, 0); ok {
		return true
	}
	switch v := value.(type) {
	case *ssa.TypeCast:
		inner, _ := c.function.GetValueById(v.Value)
		return c.mayContainFrameAddress(inner, depth+1, seen)
	case *ssa.Phi:
		for _, edge := range v.Edge {
			inner, _ := c.function.GetValueById(edge)
			if c.mayContainFrameAddress(inner, depth+1, seen) {
				return true
			}
		}
	case *ssa.BinOp:
		left, _ := c.function.GetValueById(v.X)
		right, _ := c.function.GetValueById(v.Y)
		return c.mayContainFrameAddress(left, depth+1, seen) || c.mayContainFrameAddress(right, depth+1, seen)
	case *ssa.UnOp:
		inner, _ := c.function.GetValueById(v.X)
		return c.mayContainFrameAddress(inner, depth+1, seen)
	}
	return false
}

func (c *converter) frameSlotSurvivesCall(key string) bool {
	if c.frameEscapeAll {
		return false
	}
	meta := c.memorySlotMeta[key]
	if !meta.hasOffset {
		return false
	}
	width := meta.width
	if width <= 0 {
		width = c.pointer
	}
	for offset := range c.escapedOffsets {
		if offset >= meta.offset && offset < meta.offset+width {
			return false
		}
	}
	return true
}

// invalidateFrameMemory invalidates frame slots whose address escaped; an
// untouched private spill survives a call.
func (c *converter) invalidateFrameMemory() {
	if c.indexedMemory {
		var keys []string
		var walk func(*pSlotNode)
		walk = func(node *pSlotNode) {
			if node == nil {
				return
			}
			walk(node.left)
			if node.entry.kind == memorySlotFrame && c.curMemSnap.isEntryValid(node.entry) {
				keys = append(keys, node.key)
			}
			walk(node.right)
		}
		walk(c.curMemSnap.byKey)
		for _, key := range keys {
			if c.frameSlotSurvivesCall(key) {
				continue
			}
			c.curMemSnap = c.curMemSnap.invalidateSlot(key, &c.memStats)
			delete(c.memoryCurrent, key)
		}
		return
	}
	var keys []string
	for key := range c.validFrame {
		keys = append(keys, key)
	}
	for _, key := range keys {
		if c.frameSlotSurvivesCall(key) {
			continue
		}
		c.invalidateMemorySlot(key)
	}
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

// slotInterval records a normalized byte interval on a named base so partial
// overlaps properly invalidate each other without width guessing or overflow.
type slotInterval struct {
	space       addrSpace
	base        string
	baseVersion int64
	start       int64
	ustart      uint64
	width       int64
	ptrBits     uint16
	known       bool
}

func slotIntervalsMayOverlap(a, b slotInterval) bool {
	return addrIntervalsAlias(a.toAddrDesc(), b.toAddrDesc()) != aliasNo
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
	desc := c.resolveAddrDesc(operand, width)
	if desc.Known {
		if (kind == memorySlotFrame && desc.Space == addrSpaceFrame) ||
			(kind == memorySlotConstant && desc.Space == addrSpaceConstant) ||
			(kind == memorySlotOther && desc.Space == addrSpacePointer) {
			return desc.toSlotInterval()
		}
	}
	switch kind {
	case memorySlotFrame:
		if val := c.operandValue(operand); val != nil {
			if off, ok := c.frameOffsetValue(val, 0); ok {
				return slotInterval{space: addrSpaceFrame, base: "entry_sp", start: off, width: width, ptrBits: c.targetPtrBits(), known: true}
			}
		}
		if operand.Kind == core.OperandValue {
			if base, bv, off, ok := c.resolveStaticFrameOffsetVersioned(operand.Value, 0, make(map[core.ValueID]bool)); ok {
				return slotInterval{space: addrSpaceFrame, base: "reg:" + base, baseVersion: bv, start: off, width: width, ptrBits: c.targetPtrBits(), known: true}
			}
		}
		return slotInterval{}
	case memorySlotConstant:
		if operand.Kind == core.OperandValue {
			if addr, ok := c.constantAddress(operand.Value); ok {
				return slotInterval{space: addrSpaceConstant, base: "const", start: int64(addr), ustart: addr, width: width, ptrBits: c.targetPtrBits(), known: true}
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
	hasEscapeSink := false
	blockByID := make(map[core.BlockID]int, len(function.Blocks))
	succs := make([][]int, len(function.Blocks))
	for i, block := range function.Blocks {
		blockByID[block.ID] = i
		for _, inst := range block.Instructions {
			if inst.Kind == core.OpCall {
				hasEscapeSink = true
			} else if inst.Kind == core.OpIntrinsic && inst.Effects&(core.EffectCall|core.EffectWriteMemory|core.EffectUnknown) != 0 {
				hasEscapeSink = true
			}
		}
	}
	if !hasEscapeSink {
		return false
	}
	for i, block := range function.Blocks {
		if len(block.Instructions) == 0 {
			continue
		}
		last := block.Instructions[len(block.Instructions)-1]
		var targets []core.BlockID
		if last.Kind == core.OpBranch {
			targets = last.LocalBranchTargets()
		} else {
			targets = last.Targets
		}
		for _, target := range targets {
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
	// Monotonic global set of LowIR ValueIDs carrying frame-derived addresses
	// across blocks (including OpPhi, OpSelect, casts, and integer arithmetic).
	frameVal := make(map[core.ValueID]bool, 32)
	bareFP := make(map[core.ValueID]bool, 8)
	inQueue := make([]bool, len(function.Blocks))
	queue := make([]int, 0, len(function.Blocks))
	for i := range function.Blocks {
		queue = append(queue, i)
		inQueue[i] = true
	}
	// Monotone union dataflow over registers and SSA values holding frame-derived addresses.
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
		valGrew := false
		markFrameVal := func(id core.ValueID, isBareFP bool) {
			if id == 0 {
				return
			}
			if !frameVal[id] {
				frameVal[id] = true
				valGrew = true
			}
			if isBareFP {
				bareFP[id] = true
			} else {
				delete(bareFP, id)
			}
		}
		for _, inst := range function.Blocks[bIdx].Instructions {
			switch inst.Kind {
			case core.OpReadRegister:
				if len(inst.Operands) == 0 || len(inst.Results) == 0 {
					continue
				}
				canon := c.registerView(inst.Operands[0].Name, inst.Operands[0].Type.Bits).canonical
				if frameReg[canon] {
					markFrameVal(inst.Results[0].ID, canon == fpCanon && fpCanon != "")
				}
			case core.OpCopy, core.OpZeroExtend, core.OpSignExtend, core.OpTruncate:
				if len(inst.Operands) > 0 && len(inst.Results) > 0 && inst.Operands[0].Kind == core.OperandValue {
					src := inst.Operands[0].Value
					if frameVal[src] {
						markFrameVal(inst.Results[0].ID, bareFP[src] && inst.Kind == core.OpCopy)
					}
				}
			case core.OpPhi:
				if len(inst.Results) > 0 {
					for _, op := range inst.Operands {
						if op.Kind == core.OperandValue && frameVal[op.Value] {
							markFrameVal(inst.Results[0].ID, false)
							break
						}
					}
				}
			case core.OpSelect:
				if len(inst.Results) > 0 && len(inst.Operands) >= 3 {
					for _, op := range inst.Operands[1:3] {
						if op.Kind == core.OperandValue && frameVal[op.Value] {
							markFrameVal(inst.Results[0].ID, false)
							break
						}
					}
				}
			case core.OpAdd, core.OpSub, core.OpAnd, core.OpOr, core.OpXor:
				if len(inst.Operands) >= 2 && len(inst.Results) > 0 {
					a, b := inst.Operands[0], inst.Operands[1]
					if (a.Kind == core.OperandValue && frameVal[a.Value]) ||
						(b.Kind == core.OperandValue && frameVal[b.Value]) {
						markFrameVal(inst.Results[0].ID, false)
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
			case core.OpIntrinsic:
				if inst.Effects&(core.EffectCall|core.EffectWriteMemory|core.EffectUnknown) != 0 {
					for _, op := range inst.Operands[1:] {
						if op.Kind == core.OperandValue && frameVal[op.Value] {
							return true
						}
					}
				}
			}
		}
		for _, succIdx := range succs[bIdx] {
			changed := valGrew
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
	c.spRedefined = c.detectStackPointerRedefined(function)
	c.computeStaticFrameOffsets(function)
	c.frameAddressEscapes = c.detectFrameAddressEscape(function)
	budget := len(function.Blocks)*16 + 256
	c.memDF = c.solveMemoryDataflow(function, budget)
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
	regToOtherKeys := make(map[string]map[string]struct{})
	recordOtherKeyRegs := func(key string, addrOp core.Operand) {
		allOtherKeys[key] = struct{}{}
		for _, canon := range c.extractAddrBaseRegs(addrOp) {
			rk := "reg:" + canon
			if regToOtherKeys[rk] == nil {
				regToOtherKeys[rk] = make(map[string]struct{})
			}
			regToOtherKeys[rk][key] = struct{}{}
		}
	}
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
					recordOtherKeyRegs(key, inst.Operands[0])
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
				recordOtherKeyRegs(key, inst.Operands[0])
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
	computeIDF := c.computeMemoryIDF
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
		if c.loops != nil {
			if nl := c.loops.NaturalLoops[header]; nl != nil {
				backPreds = nl.Latches
			}
		} else {
			for _, pred := range c.predsOf[header] {
				if pos, ok := blockPos[pred]; ok && pos >= headerPos {
					backPreds = append(backPreds, pred)
				}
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
			if safe && c.memDF != nil && !c.memDF.Aborted {
				// Reject loop-carried memory PHI if any store inside the loop
				// partially aliases this slot with a different offset or width.
				var slotDesc addrDesc
				for _, reg := range c.memDF.Regions {
					if reg.RawKey == key && reg.Known {
						slotDesc = reg
						break
					}
				}
				if slotDesc.Known {
					var loopBody map[core.BlockID]bool
					if c.loops != nil {
						if nl := c.loops.NaturalLoops[header]; nl != nil {
							loopBody = nl.Body
						}
					}
					for bID, effs := range c.memDF.BlockEffects {
						if loopBody != nil && !loopBody[bID] {
							continue
						}
						for _, eff := range effs {
							if eff.Kind == memEffStore || eff.Kind == memEffVecStore {
								al := addrIntervalsAlias(eff.Desc, slotDesc)
								if al == aliasPartial || al == aliasMay {
									safe = false
									break
								}
							} else if eff.Kind == memEffBulkWrite || eff.Kind == memEffBarrier {
								safe = false
								break
							}
						}
						if !safe {
							break
						}
					}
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
			if keySet := regToOtherKeys[regKey]; len(keySet) > 0 {
				matching = make([]string, 0, len(keySet))
				for key := range keySet {
					matching = append(matching, key)
				}
			}
			if len(matching) == 0 {
				continue
			}
			invalidJoins := computeIDF(rBlocks)
			if invalidJoins == nil {
				invalidJoins = make(map[core.BlockID]bool)
			}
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
	if c.indexedMemory {
		c.enterBlockMemoryIndexed(blockID)
		return
	}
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
	if dom, ok := c.idom[blockID]; ok && dom != blockID && c.isConverted(dom) {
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
	// MEM-02: populate join/loop entry state strictly from the frozen
	// reachable-edge dataflow fixed point IN[blockID]. Any region that is not
	// provably Known across all reachable incoming edges stays invalidated.
	isJoinOrLoop := len(c.predsOf[blockID]) >= 2 || c.loopHeaders[blockID] ||
		(c.loops != nil && c.loops.InResidualCycle[blockID])
	if !isJoinOrLoop {
		for _, p := range c.predsOf[blockID] {
			if !c.isConverted(p) {
				isJoinOrLoop = true
				break
			}
		}
	}
	if isJoinOrLoop {
		c.invalidatePartition(memorySlotFrame)
		c.invalidatePartition(memorySlotConstant)
		c.invalidatePartition(memorySlotOther)
		c.memBaseSnap = nil
		if c.memDF != nil && !c.memDF.Aborted {
			inVec := c.memDF.IN[blockID]
			for r, st := range inVec {
				if st.Kind != memLatKnown {
					continue
				}
				reg := c.memDF.Regions[r]
				if reg.RawKey == "" {
					continue
				}
				val := c.resolveDataflowValue(st)
				if val == nil {
					continue
				}
				var kind memorySlotKind
				switch reg.Space {
				case addrSpaceFrame:
					kind = memorySlotFrame
				case addrSpaceConstant:
					kind = memorySlotConstant
				default:
					kind = memorySlotOther
				}
				c.memoryKind[reg.RawKey] = kind
				c.memoryValid[reg.RawKey] = true
				c.memorySlotVal[reg.RawKey] = val
				c.memorySlotWidth[reg.RawKey] = st.Bytes
				c.memorySlotInterval[reg.RawKey] = reg.toSlotInterval()
				c.trackValidSlot(reg.RawKey, kind)
			}
		}
		// Preserve validated loop-carried memory PHI slots initialized on the
		// dominating preheader path so emitLoad materializes their loopPhi.
		if c.loopHeaders[blockID] && len(c.loopCarried[blockID]) > 0 && baseSnap != nil {
			carried := make(map[string]bool, len(c.loopCarried[blockID]))
			for _, k := range c.loopCarried[blockID] {
				carried[k] = true
			}
			for _, e := range baseSnap.entries {
				if !carried[e.key] || !e.valid {
					continue
				}
				if inv := c.memJoinInvalid[blockID]; inv != nil && inv[e.key] {
					continue
				}
				if e.kind == memorySlotFrame && c.memJoinFrame[blockID] {
					continue
				}
				if e.kind != memorySlotFrame && c.memJoinOther[blockID] {
					continue
				}
				c.memoryValid[e.key] = true
				c.memoryKind[e.key] = e.kind
				c.trackValidSlot(e.key, e.kind)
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
		}
		return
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
	if c.indexedMemory {
		c.curMemSnap = c.curMemSnap.invalidateSlot(key, &c.memStats)
		delete(c.memoryCurrent, key)
		return
	}
	c.memBaseSnap = nil
	c.memoryValid[key] = false
	c.memoryBlock[key] = 0
	delete(c.memorySlotVal, key)
	delete(c.memoryCurrent, key)
	delete(c.memorySlotWidth, key)
	delete(c.memorySlotInterval, key)
	delete(c.validFrame, key)
	delete(c.validConst, key)
	delete(c.validOther, key)
}

func (c *converter) invalidatePartition(kind memorySlotKind) {
	if c.indexedMemory {
		c.curMemSnap = c.curMemSnap.invalidatePartition(kind)
		clear(c.memoryCurrent)
		return
	}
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
		c.memoryBlock[key] = 0
		delete(c.memorySlotVal, key)
		delete(c.memoryCurrent, key)
		delete(c.memorySlotWidth, key)
		delete(c.memorySlotInterval, key)
		delete(set, key)
	}
}

// invalidateMemoryOnCall clears cached memory slot values that an invoked
// callee may mutate: globals/heap/pointer-addressed slots are always
// invalidated, while local frame slots are invalidated whenever a frame-derived
// address escapes to a call.
func (c *converter) invalidateMemoryOnCall(args []ssa.Value) {
	for _, arg := range args {
		c.noteFrameEscape(arg)
	}
	c.invalidatePartition(memorySlotOther)
	c.invalidatePartition(memorySlotConstant)
	c.invalidateFrameMemory()
}

// leaveBlockMemory snapshots the memory forwarding state leaving blockID only
// when blockID dominates at least one remaining child block.
func (c *converter) leaveBlockMemory(blockID core.BlockID) {
	if c.domChildRem[blockID] <= 0 {
		return
	}
	if c.indexedMemory {
		if c.memBlockOutV2 == nil {
			c.memBlockOutV2 = make(map[core.BlockID]memSnapV2)
		}
		c.memBlockOutV2[blockID] = c.curMemSnap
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

// invalidateOverlappingSlotsForUnknownValue invalidates any cached slot that
// may overlap a store whose written value could not be resolved (MEM-03).
func (c *converter) invalidateOverlappingSlotsForUnknownValue(key string, operand core.Operand, storeWidth int64) {
	kind := c.classifyMemorySlot(key, operand)
	if c.indexedMemory {
		iv := c.slotIntervalOf(kind, operand, storeWidth)
		c.invalidateMemorySlot(key)
		switch kind {
		case memorySlotFrame:
			c.invalidatePartition(memorySlotOther)
			var hits []string
			c.curMemSnap.frameIdx.queryMayOverlap(iv.toAddrDesc(), &c.memStats, func(it ivItem) {
				if it.slotKey != "" {
					hits = append(hits, it.slotKey)
				}
			})
			for _, otherKey := range hits {
				if e, ok := c.curMemSnap.lookup(otherKey); ok && e.valid && slotIntervalsMayOverlap(iv, e.interval) {
					c.curMemSnap = c.curMemSnap.invalidateSlot(otherKey, &c.memStats)
				}
			}
		case memorySlotConstant:
			c.invalidatePartition(memorySlotOther)
			var hits []string
			c.curMemSnap.constIdx.queryMayOverlap(iv.toAddrDesc(), &c.memStats, func(it ivItem) {
				if it.slotKey != "" {
					hits = append(hits, it.slotKey)
				}
			})
			for _, otherKey := range hits {
				if e, ok := c.curMemSnap.lookup(otherKey); ok && e.valid && slotIntervalsMayOverlap(iv, e.interval) {
					c.curMemSnap = c.curMemSnap.invalidateSlot(otherKey, &c.memStats)
				}
			}
		default:
			c.invalidatePartition(memorySlotOther)
			c.invalidatePartition(memorySlotConstant)
			c.invalidatePartition(memorySlotFrame)
		}
		return
	}
	c.memBaseSnap = nil
	iv := c.slotIntervalOf(kind, operand, storeWidth)
	c.invalidateMemorySlot(key)
	switch kind {
	case memorySlotFrame:
		c.invalidatePartition(memorySlotOther)
		for otherKey := range c.validFrame {
			if slotIntervalsMayOverlap(iv, c.memorySlotInterval[otherKey]) {
				c.invalidateMemorySlot(otherKey)
			}
		}
	case memorySlotConstant:
		c.invalidatePartition(memorySlotOther)
		for otherKey := range c.validConst {
			if slotIntervalsMayOverlap(iv, c.memorySlotInterval[otherKey]) {
				c.invalidateMemorySlot(otherKey)
			}
		}
	default:
		c.invalidatePartition(memorySlotOther)
		c.invalidatePartition(memorySlotConstant)
		c.invalidatePartition(memorySlotFrame)
	}
}

// recordMemoryStore marks the written slot as current and invalidates every slot
// a later read can no longer trust, including partially overlapping byte ranges
// within the same stack frame or constant address region.
func (c *converter) recordMemoryStore(key string, operand core.Operand, storeWidth int64) {
	c.recordMemoryStoreWithVal(key, operand, storeWidth, c.getMemorySlotVal(key))
}

func (c *converter) recordMemoryStoreWithVal(key string, operand core.Operand, storeWidth int64, val ssa.Value) {
	kind := c.classifyMemorySlot(key, operand)
	if kind == memorySlotFrame {
		addr := c.operandValue(operand)
		if offset, ok := c.frameOffsetValue(addr, 0); ok {
			width := storeWidth
			if width <= 0 {
				width = c.pointer
			}
			c.memorySlotMeta[key] = memorySlotMeta{offset: offset, width: width, hasOffset: true}
		} else {
			c.memorySlotMeta[key] = memorySlotMeta{}
		}
	} else {
		c.noteFrameEscape(val)
		delete(c.memorySlotMeta, key)
	}
	if c.indexedMemory {
		iv := c.slotIntervalOf(kind, operand, storeWidth)
		switch kind {
		case memorySlotFrame:
			c.curMemSnap = c.curMemSnap.invalidatePartition(memorySlotOther)
			var hits []string
			c.curMemSnap.frameIdx.queryMayOverlap(iv.toAddrDesc(), &c.memStats, func(it ivItem) {
				if it.slotKey != "" && it.slotKey != key {
					hits = append(hits, it.slotKey)
				}
			})
			for _, otherKey := range hits {
				if e, ok := c.curMemSnap.lookup(otherKey); ok && e.valid && slotIntervalsMayOverlap(iv, e.interval) {
					c.curMemSnap = c.curMemSnap.invalidateSlot(otherKey, &c.memStats)
					delete(c.memoryCurrent, otherKey)
				}
			}
		case memorySlotConstant:
			c.curMemSnap = c.curMemSnap.invalidatePartition(memorySlotOther)
			var hits []string
			c.curMemSnap.constIdx.queryMayOverlap(iv.toAddrDesc(), &c.memStats, func(it ivItem) {
				if it.slotKey != "" && it.slotKey != key {
					hits = append(hits, it.slotKey)
				}
			})
			for _, otherKey := range hits {
				if e, ok := c.curMemSnap.lookup(otherKey); ok && e.valid && slotIntervalsMayOverlap(iv, e.interval) {
					c.curMemSnap = c.curMemSnap.invalidateSlot(otherKey, &c.memStats)
					delete(c.memoryCurrent, otherKey)
				}
			}
		default:
			c.curMemSnap = c.curMemSnap.invalidatePartition(memorySlotOther)
			c.curMemSnap = c.curMemSnap.invalidatePartition(memorySlotConstant)
			c.curMemSnap = c.curMemSnap.invalidatePartition(memorySlotFrame)
			clear(c.memoryCurrent)
		}
		c.curMemSnap = c.curMemSnap.setSlot(key, kind, val, storeWidth, iv, &c.memStats)
		return
	}
	c.memBaseSnap = nil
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
	c.memoryBlock[key] = c.current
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

func (c *converter) getMemorySlotVal(key string) ssa.Value {
	if c.indexedMemory {
		if e, ok := c.curMemSnap.lookup(key); ok && e.valid {
			return e.val
		}
		return nil
	}
	return c.memorySlotVal[key]
}

func (c *converter) getMemorySlotWidth(key string) int64 {
	if c.indexedMemory {
		if e, ok := c.curMemSnap.lookup(key); ok && e.valid {
			return e.width
		}
		return 0
	}
	return c.memorySlotWidth[key]
}

func (c *converter) setLoopPhiMemorySlot(rawKey string, phi ssa.Value) {
	if c.indexedMemory {
		if e, ok := c.curMemSnap.lookup(rawKey); ok {
			c.curMemSnap = c.curMemSnap.setSlot(rawKey, e.kind, phi, e.width, e.interval, &c.memStats)
		} else {
			c.curMemSnap = c.curMemSnap.setSlot(rawKey, memorySlotOther, phi, 0, slotInterval{}, &c.memStats)
		}
		return
	}
	c.memorySlotVal[rawKey] = phi
	c.memoryValid[rawKey] = true
}

func (c *converter) enterBlockMemoryIndexed(blockID core.BlockID) {
	c.memoryCurrent = resetMap(c.memoryCurrent)
	var baseSnap memSnapV2
	hasBase := false
	if dom, ok := c.idom[blockID]; ok && dom != blockID && c.isConverted(dom) {
		if snap, ok := c.memBlockOutV2[dom]; ok {
			baseSnap = snap
			hasBase = true
			if rem := c.domChildRem[dom]; rem > 0 {
				if rem == 1 {
					delete(c.memBlockOutV2, dom)
					delete(c.domChildRem, dom)
				} else {
					c.domChildRem[dom] = rem - 1
				}
			}
		}
	}
	c.curMemSnap = baseSnap

	isJoinOrLoop := len(c.predsOf[blockID]) >= 2 || c.loopHeaders[blockID] ||
		(c.loops != nil && c.loops.InResidualCycle[blockID])
	if !isJoinOrLoop {
		for _, p := range c.predsOf[blockID] {
			if !c.isConverted(p) {
				isJoinOrLoop = true
				break
			}
		}
	}
	if isJoinOrLoop {
		c.curMemSnap = c.curMemSnap.invalidatePartition(memorySlotFrame)
		c.curMemSnap = c.curMemSnap.invalidatePartition(memorySlotConstant)
		c.curMemSnap = c.curMemSnap.invalidatePartition(memorySlotOther)
		if c.memDF != nil && !c.memDF.Aborted {
			applyKnown := func(r int, st memRegState) {
				if st.Kind != memLatKnown {
					return
				}
				reg := c.memDF.Regions[r]
				if reg.RawKey == "" {
					return
				}
				val := c.resolveDataflowValue(st)
				if val == nil {
					return
				}
				var kind memorySlotKind
				switch reg.Space {
				case addrSpaceFrame:
					kind = memorySlotFrame
				case addrSpaceConstant:
					kind = memorySlotConstant
				default:
					kind = memorySlotOther
				}
				c.curMemSnap = c.curMemSnap.setSlot(reg.RawKey, kind, val, st.Bytes, reg.toSlotInterval(), &c.memStats)
			}
			if c.memDF.Indexed {
				if inTree, ok := c.memDF.INTree[blockID]; ok && inTree.root != nil {
					regForEach(inTree.root, applyKnown)
				}
			} else {
				for r, st := range c.memDF.IN[blockID] {
					applyKnown(r, st)
				}
			}
		}
		if c.loopHeaders[blockID] && len(c.loopCarried[blockID]) > 0 && hasBase {
			for _, k := range c.loopCarried[blockID] {
				e, ok := baseSnap.lookup(k)
				if !ok || !e.valid {
					continue
				}
				if inv := c.memJoinInvalid[blockID]; inv != nil && inv[k] {
					continue
				}
				if e.kind == memorySlotFrame && c.memJoinFrame[blockID] {
					continue
				}
				if e.kind != memorySlotFrame && c.memJoinOther[blockID] {
					continue
				}
				c.curMemSnap = c.curMemSnap.setSlot(k, e.kind, e.val, e.width, e.interval, &c.memStats)
			}
		}
		return
	}

	if inv := c.memJoinInvalid[blockID]; len(inv) > 0 {
		for key := range inv {
			c.curMemSnap = c.curMemSnap.invalidateSlot(key, &c.memStats)
		}
	}
	if c.memJoinOther[blockID] {
		c.curMemSnap = c.curMemSnap.invalidatePartition(memorySlotOther)
		c.curMemSnap = c.curMemSnap.invalidatePartition(memorySlotConstant)
	}
	if c.memJoinFrame[blockID] {
		c.curMemSnap = c.curMemSnap.invalidatePartition(memorySlotFrame)
	}
}

func (c *converter) memoryValidAt(key string) bool {
	if c.indexedMemory {
		e, ok := c.curMemSnap.lookup(key)
		return ok && e.valid
	}
	valid, ok := c.memoryValid[key]
	if !ok || !valid {
		return false
	}
	store := c.memoryBlock[key]
	if store == 0 {
		return false
	}
	for block := c.current; block != 0; {
		if block == store {
			return true
		}
		parent := c.idom[block]
		if parent == 0 || parent == block {
			break
		}
		block = parent
	}
	return false
}

// memoryInvalidatedAt reports that a store through a may-aliasing address
// cleared this slot. The fact table still holds the older store for the exact
// object, so folding from it would ignore the aliasing write.
func (c *converter) memoryInvalidatedAt(key string) bool {
	if c.indexedMemory {
		e, ok := c.curMemSnap.lookup(key)
		return ok && !e.valid
	}
	_, stored := c.memoryBlock[key]
	return stored && !c.memoryValidAt(key)
}

// emitMemoryRead materializes a memory read as a native SSA value plus a
// relational fact. It deliberately emits no OpLoad/OpSpill instruction.
func (c *converter) emitMemoryRead(instruction core.Instruction, address core.Operand, frameSpill bool) ssa.Value {
	addressValue := c.values.get(address.Value)
	// emitLoad already recorded a defined address before checking for
	// forwarded stores. Resolving other operands can emit new values or
	// report a missing definition, so keep that work on the fallback path.
	if address.Kind != core.OperandValue || addressValue == nil {
		c.recordAddressPlace(address)
	}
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
		if c.localTypes {
			read.SetTypeExact(typ)
		} else {
			read.SetType(typ)
		}
	}
	// EmitUndefined inserts the load marker at the start of the
	// block. The appended instructions scanned by convertBlock need
	// not include it. The marker follows this read into inline uses.
	if c.machine != nil {
		if loc := c.sourceLocation(instruction); loc.ID != 0 && loc.Size > 0 {
			c.machine.InstructionSource[read.GetId()] = loc
		}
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

// computeMemoryIDF returns a writable iterated dominance frontier set. It is
// never nil: callers add back-edge blocks to the set, and a CFG with no joins
// has an empty frontier rather than a missing map.
func (c *converter) computeMemoryIDF(seed []core.BlockID) map[core.BlockID]bool {
	if c.idf != nil {
		joins, ok := c.idf.query(c.ctx, seed, nil)
		idf := make(map[core.BlockID]bool, len(joins))
		if !ok {
			return idf
		}
		for _, j := range joins {
			idf[j] = true
		}
		return idf
	}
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

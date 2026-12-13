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
	if depth > 16 || visiting[id] {
		return false
	}
	if value, ok := c.values[id]; ok && value != nil {
		if _, isConst := ssa.ToConstInst(value); isConst {
			return true
		}
	}
	def, ok := c.defs[id]
	if !ok {
		return false
	}
	visiting[id] = true
	defer delete(visiting, id)
	switch def.Kind {
	case core.OpConstant:
		return true
	case core.OpCopy:
		return len(def.Operands) > 0 && def.Operands[0].Kind == core.OperandValue &&
			c.isConstantCoreValue(def.Operands[0].Value, depth+1, visiting)
	default:
		return false
	}
}

// isFixedFrameAddress reports whether id computes a constant offset from the
// stack or frame pointer (for example rsp + 0x18). Indexed accesses such as
// rsp + rdx + 0x18 return false so array/slice stores stay observable.
func (c *converter) isFixedFrameAddress(id core.ValueID, depth int, visiting map[core.ValueID]bool) bool {
	if depth > 16 || visiting[id] {
		return false
	}
	def, ok := c.defs[id]
	if !ok {
		return false
	}
	visiting[id] = true
	defer delete(visiting, id)
	switch def.Kind {
	case core.OpReadRegister:
		if len(def.Operands) == 0 {
			return false
		}
		canonical := c.registerView(def.Operands[0].Name, def.Operands[0].Type.Bits).canonical
		if canonical == "" {
			return false
		}
		if canonical == c.registerView(c.facts.Frame.StackPointer, 0).canonical {
			return true
		}
		if fp := c.facts.Frame.FramePointer; fp != "" && canonical == c.registerView(fp, 0).canonical {
			return true
		}
		return false
	case core.OpCopy:
		return len(def.Operands) > 0 && def.Operands[0].Kind == core.OperandValue &&
			c.isFixedFrameAddress(def.Operands[0].Value, depth+1, visiting)
	case core.OpAdd:
		if len(def.Operands) < 2 || def.Operands[0].Kind != core.OperandValue || def.Operands[1].Kind != core.OperandValue {
			return false
		}
		a, b := def.Operands[0].Value, def.Operands[1].Value
		if c.isFixedFrameAddress(a, depth+1, visiting) && c.isConstantCoreValue(b, depth+1, visiting) {
			return true
		}
		return c.isFixedFrameAddress(b, depth+1, visiting) && c.isConstantCoreValue(a, depth+1, visiting)
	case core.OpSub, core.OpAnd:
		if len(def.Operands) < 2 || def.Operands[0].Kind != core.OperandValue || def.Operands[1].Kind != core.OperandValue {
			return false
		}
		return c.isFixedFrameAddress(def.Operands[0].Value, depth+1, visiting) &&
			c.isConstantCoreValue(def.Operands[1].Value, depth+1, visiting)
	default:
		return false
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

// memState snapshots the per-block memory forwarding table at the end of a
// converted basic block so sibling branches never leak stores into each other
// and join blocks invalidate slots modified on competing paths.
type memState struct {
	valid map[string]bool
	kind  map[string]memorySlotKind
	val   map[string]ssa.Value
}

// planMemoryJoins computes which memory keys are invalidated at each CFG join
// block (the iterated dominance frontier of blocks storing to that key) and
// prunes loop-carried memory phis whose stores do not dominate every back edge.
func (c *converter) planMemoryJoins(function core.Function) {
	if len(function.Blocks) == 0 {
		return
	}
	blockPos := make(map[core.BlockID]int, len(function.Blocks))
	defs := make(map[string][]core.BlockID)
	defSet := make(map[string]map[core.BlockID]bool)
	var otherDefs []core.BlockID
	otherDefSet := make(map[core.BlockID]bool)
	for pos, block := range function.Blocks {
		blockPos[block.ID] = pos
		for _, inst := range block.Instructions {
			if inst.Kind != core.OpStore || len(inst.Operands) < 2 {
				continue
			}
			key := c.addressMemoryKey(inst.Operands[0])
			c.memWritten[key] = true
			if defSet[key] == nil {
				defSet[key] = make(map[core.BlockID]bool)
			}
			if !defSet[key][block.ID] {
				defSet[key][block.ID] = true
				defs[key] = append(defs[key], block.ID)
			}
			if c.classifyMemorySlot(key, inst.Operands[0]) == memorySlotOther {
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
		for len(work) > 0 {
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

	// Keep a loop-carried memory phi only when every back-edge predecessor of
	// the loop header is unconditionally dominated inside the loop by a store
	// to that key (with no competing conditional store reaching the back edge).
	for header, keys := range c.loopCarried {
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
				for {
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
}

// enterBlockMemory initializes the converter's memory forwarding state for
// blockID from its immediate dominator and clears any slots invalidated by
// competing paths meeting at blockID.
func (c *converter) enterBlockMemory(blockID core.BlockID) {
	c.memoryValid = resetMap(c.memoryValid)
	c.memoryKind = resetMap(c.memoryKind)
	c.memoryCurrent = resetMap(c.memoryCurrent)
	c.memorySlotVal = resetMap(c.memorySlotVal)

	if dom, ok := c.idom[blockID]; ok && dom != blockID && c.convertedBlocks[dom] {
		if snap, ok := c.memBlockOut[dom]; ok {
			for k, v := range snap.valid {
				c.memoryValid[k] = v
			}
			for k, v := range snap.kind {
				c.memoryKind[k] = v
			}
			for k, v := range snap.val {
				c.memorySlotVal[k] = v
			}
		}
	}
	if inv := c.memJoinInvalid[blockID]; len(inv) > 0 {
		for key := range inv {
			c.memoryValid[key] = false
			delete(c.memorySlotVal, key)
		}
	}
	if c.memJoinOther[blockID] {
		for key, kind := range c.memoryKind {
			if kind == memorySlotOther {
				c.memoryValid[key] = false
				delete(c.memorySlotVal, key)
			}
		}
	}
}

// leaveBlockMemory snapshots the memory forwarding state leaving blockID.
func (c *converter) leaveBlockMemory(blockID core.BlockID) {
	snap := memState{
		valid: make(map[string]bool, len(c.memoryValid)),
		kind:  make(map[string]memorySlotKind, len(c.memoryKind)),
		val:   make(map[string]ssa.Value, len(c.memorySlotVal)),
	}
	for k, v := range c.memoryValid {
		snap.valid[k] = v
	}
	for k, v := range c.memoryKind {
		snap.kind[k] = v
	}
	for k, v := range c.memorySlotVal {
		snap.val[k] = v
	}
	c.memBlockOut[blockID] = snap
}

// recordMemoryStore marks the written slot as current and invalidates every slot
// a later read can no longer trust. Without the invalidation a second store
// through a different pointer would leave the first pointer's cached value in
// place, and a reload through it would fold to a stale constant.
func (c *converter) recordMemoryStore(key string, operand core.Operand) {
	kind := c.classifyMemorySlot(key, operand)
	for other, otherKind := range c.memoryKind {
		if other == key {
			continue
		}
		if memorySlotsMayAlias(key, kind, other, otherKind) {
			c.memoryValid[other] = false
			delete(c.memorySlotVal, other)
		}
	}
	c.memoryKind[key] = kind
	c.memoryValid[key] = true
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
	// A 128-bit vector load (e.g., AArch64 LDR/LDUR qN) covers two 8-byte
	// machine words. Record the trailing word(s) with MemOpFlagVector so
	// struct recovery sees the full accessed byte span without distorting the
	// scalar SSA value.
	if !frameSpill && rawBits > 64 {
		c.recordVectorChunksFrom(addressValue, 8, int64((rawBits+7)/8), false)
	}
	return read
}

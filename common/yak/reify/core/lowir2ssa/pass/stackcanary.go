package pass

import (
	"fmt"
	"slices"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// RemoveStackCanary removes stack-protector code from one LowIR function. It
// recognizes the TLS canary load, the stack spill, the reload-and-compare
// check, and the guarded failure call, then redirects the check branch to the
// success path. It returns the number of removed instructions.
//
// The pass works on LowIR, before conversion to YakSSA. It does not remove
// unrelated TLS accesses, and it leaves the function unchanged when the
// pattern is incomplete.
func RemoveStackCanary(function *core.Function, facts core.ArchFacts) int {
	if function == nil || len(function.Blocks) == 0 {
		return 0
	}
	state := newCanaryState(function, facts)
	if facts.Canary.Kind != "" && facts.Canary.Offset != 0 && hasTLSBaseIntrinsic(function) {
		if state.scan() {
			return state.apply()
		}
		// Reset state before attempting global-data guard fallback.
		state = newCanaryState(function, facts)
	}
	if state.scanGlobal() {
		return state.apply()
	}
	return 0
}

func hasTLSBaseIntrinsic(function *core.Function) bool {
	for blockIndex := range function.Blocks {
		insts := function.Blocks[blockIndex].Instructions
		for i := range insts {
			instruction := &insts[i]
			if instruction.Kind == core.OpIntrinsic && len(instruction.Operands) > 0 && instruction.Operands[0].Name == core.TLSBaseIntrinsic {
				return true
			}
		}
	}
	return false
}

type instructionRef struct {
	block int
	index int
}

type constAddrResult struct {
	addr     uint64
	ok       bool
	visiting bool
}

type symLinearResult struct {
	base     string
	offset   int64
	ok       bool
	visiting bool
}

type canaryState struct {
	function *core.Function
	facts    core.ArchFacts
	defs     map[core.ValueID]*core.Instruction
	aliases  map[core.ValueID]core.ValueID
	removed  map[instructionRef]bool
	rewrites map[instructionRef]core.BlockID
	fail     map[int]bool

	tlsLoads      map[core.ValueID]bool
	slots         map[string]bool
	reloads       map[core.ValueID]bool
	canary        map[core.ValueID]bool
	registers     map[string]core.ValueID
	constAddrMemo map[core.ValueID]constAddrResult
	symMemo       map[core.ValueID]symLinearResult
}

func newCanaryState(function *core.Function, facts core.ArchFacts) *canaryState {
	return &canaryState{
		function:      function,
		facts:         facts,
		aliases:       make(map[core.ValueID]core.ValueID),
		removed:       make(map[instructionRef]bool),
		rewrites:      make(map[instructionRef]core.BlockID),
		fail:          make(map[int]bool),
		tlsLoads:      make(map[core.ValueID]bool),
		slots:         make(map[string]bool),
		reloads:       make(map[core.ValueID]bool),
		canary:        make(map[core.ValueID]bool),
		registers:     make(map[string]core.ValueID),
		constAddrMemo: make(map[core.ValueID]constAddrResult),
		symMemo:       make(map[core.ValueID]symLinearResult),
	}
}

func (s *canaryState) scan() bool {
	// The scan finishes before apply rewrites any block.
	s.defs = make(map[core.ValueID]*core.Instruction, s.countInstructions())
	for _, block := range s.function.Blocks {
		for i := range block.Instructions {
			instruction := &block.Instructions[i]
			for _, result := range instruction.Results {
				s.defs[result.ID] = instruction
			}
		}
	}
	// Registers are tracked first: on a thread-pointer target the guard load
	// reads a register the thread-pointer instruction wrote, and the offset is
	// added after that.
	s.scanRegisters()
	if !s.scanCanary() {
		return false
	}
	if !s.scanSpills() {
		return false
	}
	checked := s.scanChecks()
	flagged := s.scanFlagChecks()
	if debugCanary {
		println("canary: tlsLoads", len(s.tlsLoads), "spillSlots", len(s.slots), "reloads", len(s.reloads), "checked", checked, "flagged", flagged)
	}
	return checked || flagged
}

// scanCanary finds the guard value. A lifter marks the thread pointer with the
// neutral tls.base intrinsic, so this scan needs no architecture knowledge: it
// looks for the marker, then for the model's offset, then for the load.
//
// Two shapes occur. A segment base folds the offset into the marker operand
// (x86: fs:0x28); a thread pointer register leaves the offset to an add
// (arm64: tpidr_el0, then ldr [x8,#0x28]).
func (s *canaryState) scanCanary() bool {
	offset := s.facts.Canary.Offset
	if s.facts.Canary.Kind == "" || offset == 0 {
		return false
	}
	addresses := make(map[core.ValueID]bool)
	bases := make(map[core.ValueID]bool)
	for blockIndex := range s.function.Blocks {
		for _, instruction := range s.function.Blocks[blockIndex].Instructions {
			if instruction.Kind != core.OpIntrinsic || len(instruction.Operands) == 0 {
				continue
			}
			if instruction.Operands[0].Name != core.TLSBaseIntrinsic {
				continue
			}
			if len(instruction.Results) == 0 {
				continue
			}
			// A segment base folds the offset into the marker; a thread pointer
			// register leaves it to an add after the marker.
			if len(instruction.Operands) >= 2 && s.constant(s.resolve(instruction.Operands[1].Value)) == offset {
				addresses[instruction.Results[0].ID] = true
				continue
			}
			bases[instruction.Results[0].ID] = true
		}
	}
	// The offset may be added (arm64/s390x) or subtracted (ppc64 -0x7010(r13))
	// after the marker, in which case the result is the guard address.
	for blockIndex := range s.function.Blocks {
		for _, instruction := range s.function.Blocks[blockIndex].Instructions {
			if (instruction.Kind != core.OpAdd && instruction.Kind != core.OpSub) || len(instruction.Operands) < 2 || len(instruction.Results) == 0 {
				continue
			}
			left, right := s.resolve(instruction.Operands[0].Value), s.resolve(instruction.Operands[1].Value)
			if bases[left] && s.constant(right) == offset {
				addresses[instruction.Results[0].ID] = true
			}
			if instruction.Kind == core.OpAdd && bases[right] && s.constant(left) == offset {
				addresses[instruction.Results[0].ID] = true
			}
		}
	}
	if len(addresses) == 0 {
		return false
	}
	found := false
	for blockIndex := range s.function.Blocks {
		for _, instruction := range s.function.Blocks[blockIndex].Instructions {
			if instruction.Kind != core.OpLoad || len(instruction.Operands) == 0 || len(instruction.Results) == 0 {
				continue
			}
			if !addresses[s.resolve(instruction.Operands[0].Value)] {
				continue
			}
			s.tlsLoads[instruction.Results[0].ID] = true
			s.canary[instruction.Results[0].ID] = true
			found = true
		}
	}
	return found
}

func (s *canaryState) scanGlobal() bool {
	s.defs = make(map[core.ValueID]*core.Instruction, s.countInstructions())
	for blockIndex := range s.function.Blocks {
		block := &s.function.Blocks[blockIndex]
		for i := range block.Instructions {
			instruction := &block.Instructions[i]
			for _, result := range instruction.Results {
				s.defs[result.ID] = instruction
			}
		}
	}
	s.scanRegisters()
	// Collect single-writer block-0 stack slots so GOT-indirect guards (e.g.
	// MIPS64 -O0 spilling gp to 16(fp) in the prologue and reloading in the
	// epilogue) resolve back to the same symbolic non-frame address.
	slotWriteCount := make(map[string]int)
	block0SlotVal := make(map[string]core.ValueID)
	for blockIndex := range s.function.Blocks {
		for _, inst := range s.function.Blocks[blockIndex].Instructions {
			if inst.Kind != core.OpStore || len(inst.Operands) < 2 || inst.Operands[0].Kind != core.OperandValue || inst.Operands[1].Kind != core.OperandValue {
				continue
			}
			key := s.addressKey(inst.Operands[0].Value)
			if key == "" {
				continue
			}
			slotWriteCount[key]++
			if blockIndex == 0 {
				block0SlotVal[key] = inst.Operands[1].Value
			}
		}
	}
	singleBlock0Slots := make(map[string]core.ValueID, len(block0SlotVal))
	for key, val := range block0SlotVal {
		if slotWriteCount[key] == 1 {
			singleBlock0Slots[key] = val
		}
	}
	// Collect constant and symbolic addresses that are written anywhere; a real
	// stack-guard symbol is read-only from the perspective of ordinary functions.
	writtenKeys := make(map[string]bool)
	loadKey := func(ptr core.ValueID) string {
		if addr, ok := s.constAddress(ptr); ok {
			if addr == 0 {
				return ""
			}
			return fmt.Sprintf("const:0x%x", addr)
		}
		// Mach-O reaches the guard through a GOT slot: the guard load's
		// address is itself loaded from a constant GOT address. Group by the
		// slot address so prologue and epilogue scratch registers can differ.
		if def, ok := s.defs[s.resolve(ptr)]; ok && def.Kind == core.OpLoad && len(def.Operands) > 0 && def.Operands[0].Kind == core.OperandValue {
			if slot, ok := s.constAddress(def.Operands[0].Value); ok && slot != 0 {
				return fmt.Sprintf("gotload:0x%x", slot)
			}
		}
		if symKey := s.symbolicGlobalKey(ptr, singleBlock0Slots); symKey != "" {
			return "sym:" + symKey
		}
		return ""
	}
	for blockIndex := range s.function.Blocks {
		for _, inst := range s.function.Blocks[blockIndex].Instructions {
			if inst.Kind == core.OpStore && len(inst.Operands) >= 1 && inst.Operands[0].Kind == core.OperandValue {
				if key := loadKey(inst.Operands[0].Value); key != "" {
					writtenKeys[key] = true
				}
			}
		}
	}
	// Group OpLoad results by constant or symbolic global address, noting prologue loads.
	type guardLoad struct {
		id    core.ValueID
		block int
	}
	loadsByKey := make(map[string][]guardLoad)
	for blockIndex := range s.function.Blocks {
		for _, inst := range s.function.Blocks[blockIndex].Instructions {
			if inst.Kind != core.OpLoad || len(inst.Operands) == 0 || len(inst.Results) == 0 {
				continue
			}
			if inst.Operands[0].Kind != core.OperandValue {
				continue
			}
			key := loadKey(inst.Operands[0].Value)
			if key == "" || writtenKeys[key] {
				continue
			}
			loadsByKey[key] = append(loadsByKey[key], guardLoad{id: inst.Results[0].ID, block: blockIndex})
		}
	}
	for key, loads := range loadsByKey {
		if len(loads) < 2 {
			continue
		}
		hasPrologue := false
		for _, gl := range loads {
			if gl.block == 0 {
				hasPrologue = true
				break
			}
		}
		if !hasPrologue {
			continue
		}
		cand := newCanaryState(s.function, s.facts)
		cand.defs = s.defs
		cand.aliases = s.aliases
		cand.registers = s.registers
		cand.constAddrMemo = s.constAddrMemo
		cand.symMemo = s.symMemo
		for _, gl := range loads {
			cand.tlsLoads[gl.id] = true
			cand.canary[gl.id] = true
		}
		// Require at least one spill of a block-0 load into a stack slot.
		spilled := false
		for _, inst := range s.function.Blocks[0].Instructions {
			if inst.Kind != core.OpStore || len(inst.Operands) < 2 || inst.Operands[0].Kind != core.OperandValue {
				continue
			}
			if !cand.isCanary(inst.Operands[1].Value) {
				continue
			}
			key := cand.addressKey(inst.Operands[0].Value)
			if key == "" {
				continue
			}
			cand.slots[key] = true
			spilled = true
		}
		if !spilled {
			continue
		}
		// Mark all spills to those guard slots and all reloads from them.
		for bi := range s.function.Blocks {
			for ii, inst := range s.function.Blocks[bi].Instructions {
				if inst.Kind == core.OpStore && len(inst.Operands) >= 2 && inst.Operands[0].Kind == core.OperandValue {
					if cand.isCanary(inst.Operands[1].Value) && cand.slots[cand.addressKey(inst.Operands[0].Value)] {
						cand.markRemoved(bi, ii)
					}
				} else if inst.Kind == core.OpLoad && len(inst.Operands) >= 1 && len(inst.Results) >= 1 && inst.Operands[0].Kind == core.OperandValue {
					if cand.slots[cand.addressKey(inst.Operands[0].Value)] {
						cand.reloads[inst.Results[0].ID] = true
						cand.canary[inst.Results[0].ID] = true
					}
				}
			}
		}
		if len(cand.reloads) == 0 {
			continue
		}
		checked := cand.scanChecks()
		flagged := cand.scanFlagChecks()
		direct := cand.scanDirectChecks()
		if !checked && !flagged && !direct {
			continue
		}
		// Verify every matched check branch targets a high-confidence failure block (score >= 2).
		strong := true
		for ref, okBlock := range cand.rewrites {
			br := s.function.Blocks[ref.block].Instructions[ref.index]
			if len(br.Targets) != 2 {
				strong = false
				break
			}
			failTarget := br.Targets[0]
			if failTarget == okBlock {
				failTarget = br.Targets[1]
			}
			fb := cand.blockIndex(failTarget)
			score, _ := cand.classifyFailureBlock(fb)
			if score < 2 {
				strong = false
				break
			}
		}
		if !strong || len(cand.rewrites) == 0 {
			continue
		}
		_ = key
		*s = *cand
		return true
	}
	return false
}

func (s *canaryState) isFrameBaseRegister(name string) bool {
	canon := registerViewFor(s.facts, name, 0).canonical
	if canon == "" {
		return true
	}
	if sp := registerViewFor(s.facts, s.facts.Frame.StackPointer, 0).canonical; sp != "" && canon == sp {
		return true
	}
	if fp := registerViewFor(s.facts, s.facts.Frame.FramePointer, 0).canonical; fp != "" && canon == fp {
		return true
	}
	switch canon {
	case "sp", "fp", "rsp", "rbp", "esp", "ebp":
		return true
	}
	return false
}

func (s *canaryState) symbolicGlobalKey(id core.ValueID, singleBlock0Slots map[string]core.ValueID) string {
	base, offset, ok := s.symbolicLinearKey(id, 0, singleBlock0Slots)
	if !ok || base == "" {
		return ""
	}
	if offset == 0 {
		return base
	}
	if offset < 0 {
		return fmt.Sprintf("%s-0x%x", base, uint64(-offset))
	}
	return fmt.Sprintf("%s+0x%x", base, uint64(offset))
}

func (s *canaryState) symbolicLinearKey(id core.ValueID, depth int, singleBlock0Slots map[string]core.ValueID) (base string, off int64, valid bool) {
	id = s.resolve(id)
	if id == 0 {
		return "", 0, false
	}
	if s.symMemo != nil {
		if entry, found := s.symMemo[id]; found {
			if entry.visiting {
				return "", 0, false
			}
			return entry.base, entry.offset, entry.ok
		}
	}
	if depth > 20 {
		return "", 0, false
	}
	inst, ok := s.defs[id]
	if !ok {
		if s.symMemo != nil {
			s.symMemo[id] = symLinearResult{}
		}
		return "", 0, false
	}
	if s.symMemo != nil {
		s.symMemo[id] = symLinearResult{visiting: true}
		defer func() {
			s.symMemo[id] = symLinearResult{base: base, offset: off, ok: valid}
		}()
	}
	switch inst.Kind {
	case core.OpConstant:
		if len(inst.Operands) == 0 {
			return "", 0, false
		}
		return "", int64(literalUint64(inst.Operands[0].Literal)), true
	case core.OpCopy, core.OpZeroExtend, core.OpTruncate:
		if len(inst.Operands) == 0 || inst.Operands[0].Kind != core.OperandValue {
			return "", 0, false
		}
		return s.symbolicLinearKey(inst.Operands[0].Value, depth+1, singleBlock0Slots)
	case core.OpSignExtend:
		if len(inst.Operands) == 0 || inst.Operands[0].Kind != core.OperandValue {
			return "", 0, false
		}
		b, o, ok := s.symbolicLinearKey(inst.Operands[0].Value, depth+1, singleBlock0Slots)
		if !ok {
			return "", 0, false
		}
		if b == "" {
			if srcBits := inst.Operands[0].Type.Bits; srcBits > 0 && srcBits < 64 {
				shift := 64 - srcBits
				o = (o << shift) >> shift
			}
		}
		return b, o, true
	case core.OpAdd, core.OpSub:
		if len(inst.Operands) < 2 || inst.Operands[0].Kind != core.OperandValue || inst.Operands[1].Kind != core.OperandValue {
			return "", 0, false
		}
		lb, lo, okL := s.symbolicLinearKey(inst.Operands[0].Value, depth+1, singleBlock0Slots)
		rb, ro, okR := s.symbolicLinearKey(inst.Operands[1].Value, depth+1, singleBlock0Slots)
		if !okL || !okR {
			return "", 0, false
		}
		if inst.Kind == core.OpAdd {
			if lb == "" {
				return rb, lo + ro, true
			}
			if rb == "" {
				return lb, lo + ro, true
			}
			return "", 0, false
		}
		if rb == "" {
			return lb, lo - ro, true
		}
		return "", 0, false
	case core.OpReadRegister:
		if len(inst.Operands) == 0 || inst.Operands[0].Kind != core.OperandRegister {
			return "", 0, false
		}
		if s.isFrameBaseRegister(inst.Operands[0].Name) {
			return "", 0, false
		}
		canon := registerViewFor(s.facts, inst.Operands[0].Name, 0).canonical
		if canon == "" {
			return "", 0, false
		}
		return "reg:" + canon, 0, true
	case core.OpLoad:
		if len(inst.Operands) == 0 || inst.Operands[0].Kind != core.OperandValue {
			return "", 0, false
		}
		if slotKey := s.addressKey(inst.Operands[0].Value); slotKey != "" {
			if spilled, found := singleBlock0Slots[slotKey]; found {
				return s.symbolicLinearKey(spilled, depth+1, singleBlock0Slots)
			}
		}
		innerBase, innerOff, innerOK := s.symbolicLinearKey(inst.Operands[0].Value, depth+1, singleBlock0Slots)
		if !innerOK || innerBase == "" {
			return "", 0, false
		}
		inner := innerBase
		if innerOff < 0 {
			inner = fmt.Sprintf("%s-0x%x", innerBase, uint64(-innerOff))
		} else if innerOff > 0 {
			inner = fmt.Sprintf("%s+0x%x", innerBase, uint64(innerOff))
		}
		return "load(" + inner + ")", 0, true
	default:
		return "", 0, false
	}
}

func (s *canaryState) constAddress(id core.ValueID) (uint64, bool) {
	return s.constAddressDepth(id, 0)
}

func (s *canaryState) constAddressDepth(id core.ValueID, depth int) (uint64, bool) {
	id = s.resolve(id)
	if s.constAddrMemo != nil {
		if entry, found := s.constAddrMemo[id]; found {
			if entry.visiting {
				return 0, false
			}
			return entry.addr, entry.ok
		}
	}
	if depth > 16 {
		return 0, false
	}
	inst, ok := s.defs[id]
	if !ok {
		if s.constAddrMemo != nil {
			s.constAddrMemo[id] = constAddrResult{}
		}
		return 0, false
	}
	if s.constAddrMemo != nil {
		s.constAddrMemo[id] = constAddrResult{visiting: true}
	}
	var addr uint64
	var valid bool
	switch inst.Kind {
	case core.OpConstant:
		if len(inst.Operands) > 0 {
			addr, valid = literalUint64(inst.Operands[0].Literal), true
		}
	case core.OpCopy, core.OpSignExtend, core.OpZeroExtend:
		if len(inst.Operands) > 0 && inst.Operands[0].Kind == core.OperandValue {
			addr, valid = s.constAddressDepth(inst.Operands[0].Value, depth+1)
		}
	case core.OpAdd, core.OpSub, core.OpAnd, core.OpOr, core.OpShl, core.OpLShr, core.OpXor:
		if len(inst.Operands) >= 2 && inst.Operands[0].Kind == core.OperandValue && inst.Operands[1].Kind == core.OperandValue {
			l, okL := s.constAddressDepth(inst.Operands[0].Value, depth+1)
			r, okR := s.constAddressDepth(inst.Operands[1].Value, depth+1)
			if okL && okR {
				switch inst.Kind {
				case core.OpAdd:
					addr, valid = l+r, true
				case core.OpSub:
					addr, valid = l-r, true
				case core.OpAnd:
					addr, valid = l&r, true
				case core.OpOr:
					addr, valid = l|r, true
				case core.OpXor:
					addr, valid = l^r, true
				case core.OpShl:
					if r < 64 {
						addr, valid = l<<r, true
					}
				case core.OpLShr:
					if r < 64 {
						addr, valid = l>>r, true
					}
				}
				if valid && len(inst.Results) > 0 {
					if bits := inst.Results[0].Type.Bits; bits > 0 && bits < 64 {
						addr &= (uint64(1) << bits) - 1
					}
				}
			}
		}
	}
	if s.constAddrMemo != nil {
		s.constAddrMemo[id] = constAddrResult{addr: addr, ok: valid}
	}
	return addr, valid
}

func (s *canaryState) scanDirectChecks() bool {
	found := false
	for bi := range s.function.Blocks {
		block := &s.function.Blocks[bi]
		for ii := range block.Instructions {
			inst := &block.Instructions[ii]
			if (inst.Kind != core.OpEqual && inst.Kind != core.OpSub && inst.Kind != core.OpXor) || len(inst.Results) == 0 || len(inst.Operands) < 2 {
				continue
			}
			if !s.isCanaryCompare(*inst) {
				continue
			}
			cmpID := inst.Results[0].ID
			condID := cmpID
			var toRemove []instructionRef
			toRemove = append(toRemove, instructionRef{block: bi, index: ii})
			// Optional `not` between eq/ne and branch (e.g. RISC-V bne).
			startIdx := ii
			for j := ii + 1; j < len(block.Instructions); j++ {
				next := block.Instructions[j]
				if next.Kind == core.OpNot && len(next.Operands) == 1 && next.Operands[0].Kind == core.OperandValue &&
					s.trace(next.Operands[0].Value) == condID && len(next.Results) == 1 {
					condID = next.Results[0].ID
					toRemove = append(toRemove, instructionRef{block: bi, index: j})
					startIdx = j
					break
				}
			}
			brRef, br, ok := s.branchOn(bi, startIdx, condID)
			if !ok {
				continue
			}
			okBlock, failBlocks, ok := s.checkTargets(br)
			if !ok {
				continue
			}
			for _, r := range toRemove {
				s.markRemoved(r.block, r.index)
			}
			s.markRemoved(brRef.block, brRef.index)
			s.rewrites[brRef] = okBlock
			for _, fail := range failBlocks {
				s.fail[fail] = true
			}
			found = true
		}
	}
	return found
}

// resolve follows the alias chain of one value so a scan matches the value a
// register read or a copy stands for, not only the instruction that produced it.
// A register read is linked by scanRegisters; a copy links through its operand.
func (s *canaryState) resolve(id core.ValueID) core.ValueID {
	for seen := 0; seen < 32; seen++ {
		if next, ok := s.aliases[id]; ok && next != id {
			id = next
			continue
		}
		definition, ok := s.defs[id]
		if !ok || (definition.Kind != core.OpCopy && definition.Kind != core.OpSignExtend && definition.Kind != core.OpZeroExtend) || len(definition.Operands) == 0 {
			return id
		}
		next := definition.Operands[0].Value
		if next == id {
			return id
		}
		id = next
	}
	return id
}

func (s *canaryState) scanRegisters() {
	for blockIndex := range s.function.Blocks {
		for _, instruction := range s.function.Blocks[blockIndex].Instructions {
			switch instruction.Kind {
			case core.OpWriteRegister:
				if len(instruction.Operands) < 2 {
					continue
				}
				name := registerViewFor(s.facts, instruction.Operands[0].Name, 0).canonical
				if name == "" {
					continue
				}
				s.registers[name] = s.trace(instruction.Operands[1].Value)
			case core.OpReadRegister:
				if len(instruction.Results) == 0 || len(instruction.Operands) == 0 {
					continue
				}
				name := registerViewFor(s.facts, instruction.Operands[0].Name, 0).canonical
				if name == "" {
					continue
				}
				if value, ok := s.registers[name]; ok {
					s.aliases[instruction.Results[0].ID] = value
				}
			}
		}
	}
}

var debugCanary = false

func (s *canaryState) scanSpills() bool {
	found := false
	for blockIndex := range s.function.Blocks {
		for index, instruction := range s.function.Blocks[blockIndex].Instructions {
			if instruction.Kind != core.OpStore || len(instruction.Operands) < 2 {
				continue
			}
			if !s.isCanary(instruction.Operands[1].Value) {
				continue
			}
			key := s.addressKey(instruction.Operands[0].Value)
			if key == "" {
				continue
			}
			s.slots[key] = true
			s.markRemoved(blockIndex, index)
			found = true
		}
	}
	if debugCanary {
		println("canary: spill found", found)
	}
	if !found {
		return false
	}
	for blockIndex := range s.function.Blocks {
		for _, instruction := range s.function.Blocks[blockIndex].Instructions {
			if instruction.Kind != core.OpLoad || len(instruction.Operands) == 0 || len(instruction.Results) == 0 {
				continue
			}
			key := s.addressKey(instruction.Operands[0].Value)
			if key == "" || !s.slots[key] {
				continue
			}
			s.reloads[instruction.Results[0].ID] = true
			s.canary[instruction.Results[0].ID] = true
		}
	}
	return true
}

func (s *canaryState) scanChecks() bool {
	found := false
	for blockIndex := range s.function.Blocks {
		block := &s.function.Blocks[blockIndex]
		for index := range block.Instructions {
			instruction := &block.Instructions[index]
			if !s.isCanaryCompare(*instruction) {
				continue
			}
			if len(instruction.Results) == 0 {
				continue
			}
			compareID := instruction.Results[0].ID
			flags, flagsRef, ok := s.singleUserIntrinsic(blockIndex, index, compareID, core.FlagsIntrinsicPrefix)
			if !ok || len(flags.Results) == 0 {
				continue
			}
			condition, conditionRef, ok := s.singleUserIntrinsic(flagsRef.block, flagsRef.index, flags.Results[0].ID, core.ConditionIntrinsicPrefix)
			if !ok || len(condition.Results) == 0 {
				continue
			}
			branchRef, branch, ok := s.branchOn(conditionRef.block, conditionRef.index, condition.Results[0].ID)
			if !ok {
				continue
			}
			okBlock, failBlocks, ok := s.checkTargets(branch)
			if !ok {
				continue
			}
			if branchRef.block == blockIndex && s.zeroReturnOnSuccess(block.Instructions[index:branchRef.index+1], okBlock) {
				foldToConstant(instruction, 0)
			} else {
				s.markRemoved(blockIndex, index)
			}
			for _, ref := range []instructionRef{flagsRef, conditionRef, branchRef} {
				s.markRemoved(ref.block, ref.index)
			}
			s.rewrites[branchRef] = okBlock
			for _, fail := range failBlocks {
				s.fail[fail] = true
			}
			found = true
		}
	}
	return found
}

// A sub or xor can overwrite the return register just before a shared
// epilogue. Keep that write when the surviving edge proves it is zero.
// Otherwise the return would read a stale value from before the check.
func (s *canaryState) zeroReturnOnSuccess(seq []core.Instruction, success core.BlockID) bool {
	regs := s.facts.Registers
	if regs.Return == "" || regs.Width == 0 || len(seq) != 7 {
		return false
	}
	// Require the direct register write and flags chain, without other
	// uses of the difference between its computation and the branch.
	op, write, flags := seq[0], seq[1], seq[2]
	cond, branch := seq[5], seq[6]
	if (op.Kind != core.OpSub && op.Kind != core.OpXor) || len(op.Results) != 1 ||
		op.Results[0].Type.Bits != regs.Width || write.Kind != core.OpWriteRegister || len(write.Operands) != 2 ||
		write.Operands[1].Kind != core.OperandValue || write.Operands[1].Value != op.Results[0].ID {
		return false
	}
	if flags.Kind != core.OpIntrinsic || len(flags.Operands) != 4 ||
		flags.Operands[0].Name != core.FlagsIntrinsicPrefix+string(op.Kind) ||
		flags.Operands[3].Kind != core.OperandValue || flags.Operands[3].Value != op.Results[0].ID ||
		seq[3].Kind != core.OpWriteRegister || seq[4].Kind != core.OpReadRegister ||
		cond.Kind != core.OpIntrinsic || len(cond.Operands) != 2 {
		return false
	}
	cc, ok := core.ParseCondition(strings.TrimPrefix(cond.Operands[0].Name, core.ConditionIntrinsicPrefix))
	if !ok || !(cc.Op == core.CompareEQ && branch.Targets[0] == success ||
		cc.Op == core.CompareNE && branch.Targets[1] == success) {
		return false
	}
	dest := write.Operands[0]
	result := registerViewFor(s.facts, regs.Return, regs.Width)
	tail := s.function.Blocks[s.blockIndex(success)]
	return dest.Kind == core.OperandRegister && registerViewFor(s.facts, dest.Name, dest.Type.Bits) == result &&
		isReturnEpilogue(tail) && !blockWritesReturnRegister(tail, s.facts, result) &&
		returnsRegisterValue(tail, s.facts, result)
}

// scanFlagChecks handles comparisons that the lifter folds directly into a
// flags intrinsic, such as cmp %fs:0x28, %rax.
func (s *canaryState) scanFlagChecks() bool {
	found := false
	for blockIndex := range s.function.Blocks {
		for index := range s.function.Blocks[blockIndex].Instructions {
			instruction := s.function.Blocks[blockIndex].Instructions[index]
			if instruction.Kind != core.OpIntrinsic || len(instruction.Operands) == 0 {
				continue
			}
			name := instruction.Operands[0].Name
			if !strings.HasPrefix(name, core.FlagsIntrinsicPrefix) {
				continue
			}
			if len(instruction.Results) == 0 || !s.flagCheckOperands(instruction) {
				continue
			}
			flagsRef := instructionRef{block: blockIndex, index: index}
			if s.removed[flagsRef] {
				continue
			}
			condition, conditionRef, ok := s.singleUserIntrinsic(blockIndex, index, instruction.Results[0].ID, core.ConditionIntrinsicPrefix)
			if !ok || len(condition.Results) == 0 {
				continue
			}
			branchRef, branch, ok := s.branchOn(conditionRef.block, conditionRef.index, condition.Results[0].ID)
			if !ok {
				continue
			}
			okBlock, failBlocks, ok := s.checkTargets(branch)
			if !ok {
				continue
			}
			s.markRemoved(flagsRef.block, flagsRef.index)
			s.markRemoved(conditionRef.block, conditionRef.index)
			s.markRemoved(branchRef.block, branchRef.index)
			s.rewrites[branchRef] = okBlock
			for _, fail := range failBlocks {
				s.fail[fail] = true
			}
			found = true
		}
	}
	return found
}

func (s *canaryState) flagCheckOperands(instruction core.Instruction) bool {
	hasCanary := false
	hasLoad := false
	for _, operand := range instruction.Operands[1:] {
		if operand.Kind != core.OperandValue {
			continue
		}
		value := s.resolve(operand.Value)
		if s.isCanary(value) {
			hasCanary = true
		}
		if s.isLoadResult(value) {
			hasLoad = true
		}
	}
	return hasCanary && hasLoad
}

func (s *canaryState) isCanaryCompare(instruction core.Instruction) bool {
	switch instruction.Kind {
	case core.OpSub, core.OpXor, core.OpEqual:
	default:
		return false
	}
	if len(instruction.Operands) < 2 {
		return false
	}
	left := s.resolve(instruction.Operands[0].Value)
	right := s.resolve(instruction.Operands[1].Value)
	leftCanary := s.isCanary(left)
	rightCanary := s.isCanary(right)
	if !leftCanary && !rightCanary {
		return false
	}
	if leftCanary && rightCanary {
		return true
	}
	// One side is the canary. The other side is the reloaded stack value;
	// accept any load so a different addressing form for the same slot does not
	// hide the check.
	other := left
	if rightCanary {
		other = right
	}
	return s.isLoadResult(other)
}

func (s *canaryState) isLoadResult(id core.ValueID) bool {
	instruction, ok := s.defs[s.resolve(id)]
	return ok && instruction.Kind == core.OpLoad
}

func (s *canaryState) singleUserIntrinsic(blockIndex, index int, value core.ValueID, prefix string) (core.Instruction, instructionRef, bool) {
	for userBlock := blockIndex; userBlock < len(s.function.Blocks); userBlock++ {
		start := 0
		if userBlock == blockIndex {
			start = index + 1
		}
		for userIndex := start; userIndex < len(s.function.Blocks[userBlock].Instructions); userIndex++ {
			instruction := s.function.Blocks[userBlock].Instructions[userIndex]
			if instruction.Kind != core.OpIntrinsic || len(instruction.Operands) == 0 {
				continue
			}
			if len(instruction.Operands[0].Name) < len(prefix) || instruction.Operands[0].Name[:len(prefix)] != prefix {
				continue
			}
			for _, operand := range instruction.Operands[1:] {
				if operand.Kind != core.OperandValue {
					continue
				}
				if operand.Value == value || s.trace(operand.Value) == value {
					return instruction, instructionRef{block: userBlock, index: userIndex}, true
				}
			}
		}
	}
	return core.Instruction{}, instructionRef{}, false
}

func (s *canaryState) branchOn(blockIndex, index int, value core.ValueID) (instructionRef, core.Instruction, bool) {
	for userBlock := blockIndex; userBlock < len(s.function.Blocks); userBlock++ {
		start := 0
		if userBlock == blockIndex {
			start = index + 1
		}
		for userIndex := start; userIndex < len(s.function.Blocks[userBlock].Instructions); userIndex++ {
			instruction := s.function.Blocks[userBlock].Instructions[userIndex]
			if instruction.Kind != core.OpBranch || len(instruction.Operands) == 0 {
				continue
			}
			operand := instruction.Operands[0]
			if operand.Kind == core.OperandValue && operand.Value == value {
				return instructionRef{block: userBlock, index: userIndex}, instruction, true
			}
		}
	}
	return instructionRef{}, core.Instruction{}, false
}

func (s *canaryState) checkTargets(branch core.Instruction) (core.BlockID, []int, bool) {
	if len(branch.Targets) != 2 {
		return 0, nil, false
	}
	first, second := branch.Targets[0], branch.Targets[1]
	firstBlock := s.blockIndex(first)
	secondBlock := s.blockIndex(second)
	if firstBlock < 0 || secondBlock < 0 {
		return 0, nil, false
	}
	firstScore, firstDrop := s.classifyFailureBlock(firstBlock)
	secondScore, secondDrop := s.classifyFailureBlock(secondBlock)
	switch {
	case firstScore > secondScore && firstScore > 0:
		return second, firstDrop, true
	case secondScore > firstScore && secondScore > 0:
		return first, secondDrop, true
	default:
		return 0, nil, false
	}
}

func isCanaryFailureSymbol(name string) bool {
	norm := strings.ToLower(strings.TrimSpace(name))
	norm = strings.TrimSuffix(norm, "@plt")
	norm = strings.TrimPrefix(norm, "__imp_")
	norm = strings.TrimPrefix(norm, "_imp__")
	for strings.HasPrefix(norm, "_") {
		trimmed := strings.TrimPrefix(norm, "_")
		if trimmed == norm {
			break
		}
		norm = trimmed
	}
	switch norm {
	case "stack_chk_fail", "stack_chk_fail_local", "security_check_cookie",
		"report_gsfailure", "chk_fail", "fortify_fail", "stack_chk_guard_fail":
		return true
	}
	return strings.Contains(norm, "stack_chk_fail") || strings.Contains(norm, "security_check_cookie")
}

// classifyFailureBlock returns a match score (2 = explicit stack-protector call
// or trap, 1 = unnamed/indirect noreturn call without OpReturn, 0 = not a canary
// failure block) and the block indices to remove. Follows up to 2 unconditional
// jump trampolines so a failure branch behind a jump pad is still recognized
// while a normal cleanup tail (e.g. calling free() then returning) is never
// mistaken for the failure block.
func (s *canaryState) classifyFailureBlock(blockIndex int) (int, []int) {
	visited := make(map[int]bool, 4)
	var chain []int
	cur := blockIndex
	for hop := 0; hop < 3 && cur >= 0 && !visited[cur]; hop++ {
		visited[cur] = true
		chain = append(chain, cur)
		block := &s.function.Blocks[cur]
		hasReturn := false
		hasNamedNonCanaryCall := false
		hasUnnamedCall := false
		hasTrap := false
		hasCanaryCall := false
		for _, instruction := range block.Instructions {
			switch instruction.Kind {
			case core.OpReturn:
				hasReturn = true
			case core.OpTrap:
				hasTrap = true
			case core.OpCall:
				if len(instruction.Operands) > 0 && instruction.Operands[0].Kind == core.OperandSymbol && instruction.Operands[0].Name != "" {
					if isCanaryFailureSymbol(instruction.Operands[0].Name) {
						hasCanaryCall = true
					} else {
						hasNamedNonCanaryCall = true
					}
				} else {
					hasUnnamedCall = true
				}
			}
		}
		if hasCanaryCall || hasTrap {
			return 3, chain
		}
		if hasNamedNonCanaryCall {
			return 0, nil
		}
		if hasUnnamedCall {
			if !hasReturn {
				return 2, chain
			}
			return 1, chain
		}
		if hasReturn {
			return 0, nil
		}
		if len(block.Instructions) > 0 {
			last := block.Instructions[len(block.Instructions)-1]
			if last.Kind == core.OpJump && len(last.Targets) == 1 {
				cur = s.blockIndex(last.Targets[0])
				continue
			}
		}
		break
	}
	return 0, nil
}

func (s *canaryState) blockIndex(id core.BlockID) int {
	for index := range s.function.Blocks {
		if s.function.Blocks[index].ID == id {
			return index
		}
	}
	return -1
}

func (s *canaryState) apply() int {
	s.markWritesOfCanaryValues()
	before := s.countInstructions()
	owned := make([]bool, len(s.function.Blocks))
	for ref := range s.removed {
		owned[ref.block] = true
	}
	for ref := range s.rewrites {
		owned[ref.block] = true
	}
	for blockIndex := range s.function.Blocks {
		if !owned[blockIndex] {
			continue
		}
		block := &s.function.Blocks[blockIndex]
		instructions := make([]core.Instruction, 0, len(block.Instructions))
		for index, instruction := range block.Instructions {
			ref := instructionRef{block: blockIndex, index: index}
			if target, ok := s.rewrites[ref]; ok {
				instructions = append(instructions, core.Instruction{
					Kind:    core.OpJump,
					Targets: []core.BlockID{target},
					Address: instruction.Address,
				})
				continue
			}
			if s.removed[ref] {
				continue
			}
			instructions = append(instructions, instruction)
		}
		block.Instructions = instructions
	}
	s.deadCodeElimination(owned)
	s.removeUnreachable()
	return before - s.countInstructions()
}

// markWritesOfCanaryValues removes register assignments whose source is a
// canary value or a value defined by an already removed instruction. Without
// this, the assignment keeps the canary load alive and the load keeps the TLS
// access alive.
func (s *canaryState) markWritesOfCanaryValues() {
	removedValues := make(map[core.ValueID]bool)
	for ref := range s.removed {
		for _, result := range s.function.Blocks[ref.block].Instructions[ref.index].Results {
			removedValues[result.ID] = true
		}
	}
	for blockIndex := range s.function.Blocks {
		for index, instruction := range s.function.Blocks[blockIndex].Instructions {
			if instruction.Kind != core.OpWriteRegister || len(instruction.Operands) < 2 {
				continue
			}
			value := instruction.Operands[1].Value
			if removedValues[value] || s.isCanary(value) {
				s.markRemoved(blockIndex, index)
			}
		}
	}
}

// Count uses once. A reverse walk removes an entire local chain when
// its last user disappears. Repeat for definitions in later blocks.
// Copy an untouched block only if one of its instructions dies.
func (s *canaryState) deadCodeElimination(owned []bool) {
	if s.function == nil || len(s.function.Blocks) == 0 {
		return
	}
	totalInsts := 0
	var maxVal core.ValueID
	for _, block := range s.function.Blocks {
		totalInsts += len(block.Instructions)
		for _, inst := range block.Instructions {
			for _, res := range inst.Results {
				if res.ID > maxVal {
					maxVal = res.ID
				}
			}
			for _, op := range inst.Operands {
				if op.Kind == core.OperandValue && op.Value > maxVal {
					maxVal = op.Value
				}
			}
		}
	}
	if totalInsts == 0 {
		return
	}
	uses := newValueUseCounter(maxVal, totalInsts)
	deadBuf := make([]bool, totalInsts)
	dead := make([][]bool, len(s.function.Blocks))
	off := 0
	for bi, block := range s.function.Blocks {
		dead[bi] = deadBuf[off : off+len(block.Instructions)]
		off += len(block.Instructions)
		for _, inst := range block.Instructions {
			for _, op := range inst.Operands {
				if op.Kind == core.OperandValue && op.Value > 0 && op.Value <= maxVal {
					uses.inc(op.Value)
				}
			}
		}
	}
	anyRemoved := false
	for changed := true; changed; {
		changed = false
		for bi := len(s.function.Blocks) - 1; bi >= 0; bi-- {
			insts := s.function.Blocks[bi].Instructions
			for ii := len(insts) - 1; ii >= 0; ii-- {
				if dead[bi][ii] {
					continue
				}
				inst := insts[ii]
				if !removableWhenUnused(inst) {
					continue
				}
				used := false
				for _, res := range inst.Results {
					if res.ID > 0 && res.ID <= maxVal && uses.get(res.ID) > 0 {
						used = true
						break
					}
				}
				if used {
					continue
				}
				dead[bi][ii] = true
				changed = true
				anyRemoved = true
				for _, op := range inst.Operands {
					if op.Kind == core.OperandValue && op.Value > 0 && op.Value <= maxVal {
						uses.dec(op.Value)
					}
				}
			}
		}
	}
	if !anyRemoved {
		return
	}
	for bi := range s.function.Blocks {
		removed := false
		for _, deadInst := range dead[bi] {
			if deadInst {
				removed = true
				break
			}
		}
		if !removed {
			continue
		}
		insts := s.function.Blocks[bi].Instructions
		if bi < len(owned) && !owned[bi] {
			insts = slices.Clone(insts)
			owned[bi] = true
		}
		kept := insts[:0]
		for ii, inst := range insts {
			if dead[bi][ii] {
				continue
			}
			kept = append(kept, inst)
		}
		s.function.Blocks[bi].Instructions = kept
	}
}

func removableWhenUnused(instruction core.Instruction) bool {
	if len(instruction.Results) == 0 {
		return false
	}
	// A thread-pointer or segment read carries EffectUnknown, but an address
	// that no remaining instruction uses has no observable effect of its own.
	if instruction.Kind == core.OpIntrinsic && baseAddressIntrinsic(instruction) {
		return true
	}
	const allowed = core.EffectReadMemory | core.EffectReadRegister
	return instruction.Effects&^allowed == 0
}

// baseAddressIntrinsic reports whether one intrinsic only computes the address of
// the thread pointer or the stack guard. Both are marked neutrally by the lifter.
func baseAddressIntrinsic(instruction core.Instruction) bool {
	if len(instruction.Operands) == 0 || instruction.Operands[0].Kind != core.OperandSymbol {
		return false
	}
	name := instruction.Operands[0].Name
	return name == core.TLSBaseIntrinsic || name == core.CanaryIntrinsic
}

func (s *canaryState) removeUnreachable() {
	if len(s.fail) == 0 {
		return
	}
	referenced := make(map[core.BlockID]bool)
	for blockIndex := range s.function.Blocks {
		if blockIndex != 0 && s.fail[blockIndex] {
			continue
		}
		for _, instruction := range s.function.Blocks[blockIndex].Instructions {
			for _, target := range instruction.Targets {
				referenced[target] = true
			}
		}
	}
	blocks := make([]core.Block, 0, len(s.function.Blocks))
	for index, block := range s.function.Blocks {
		if index != 0 && s.fail[index] && !referenced[block.ID] {
			continue
		}
		blocks = append(blocks, block)
	}
	s.function.Blocks = blocks
}

func (s *canaryState) countInstructions() int {
	total := 0
	for blockIndex := range s.function.Blocks {
		total += len(s.function.Blocks[blockIndex].Instructions)
	}
	return total
}

func (s *canaryState) markRemoved(block, index int) {
	s.removed[instructionRef{block: block, index: index}] = true
}

func (s *canaryState) isCanary(id core.ValueID) bool {
	resolved := s.resolve(id)
	return s.canary[resolved] || s.tlsLoads[resolved] || s.reloads[resolved]
}

func (s *canaryState) trace(id core.ValueID) core.ValueID {
	for depth := 0; depth < 32; depth++ {
		next, ok := s.aliases[id]
		if !ok || next == id {
			return id
		}
		id = next
	}
	return id
}

func (s *canaryState) constant(id core.ValueID) uint64 {
	for depth := 0; depth < 32; depth++ {
		instruction, ok := s.defs[id]
		if !ok {
			return 0
		}
		switch instruction.Kind {
		case core.OpConstant:
			if len(instruction.Operands) == 0 {
				return 0
			}
			return literalUint64(instruction.Operands[0].Literal)
		case core.OpCopy:
			if len(instruction.Operands) == 0 {
				return 0
			}
			id = instruction.Operands[0].Value
		default:
			return 0
		}
	}
	return 0
}

func (s *canaryState) addressKey(id core.ValueID) string {
	return valueKey(s.defs, id)
}

func (s *canaryState) usersOf(blockIndex, index int, value core.ValueID, kind core.Opcode) []core.Instruction {
	var result []core.Instruction
	for block := blockIndex; block < len(s.function.Blocks); block++ {
		start := 0
		if block == blockIndex {
			start = index + 1
		}
		for i := start; i < len(s.function.Blocks[block].Instructions); i++ {
			instruction := s.function.Blocks[block].Instructions[i]
			if instruction.Kind != kind {
				continue
			}
			for _, operand := range instruction.Operands {
				if operand.Kind == core.OperandValue && operand.Value == value {
					result = append(result, instruction)
					break
				}
			}
		}
	}
	return result
}

// Remove is the registry entry point for stack-canary removal.

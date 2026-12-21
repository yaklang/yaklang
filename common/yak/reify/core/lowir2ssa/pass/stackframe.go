package pass

import (
	"slices"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// RemoveStackFrame removes standard frame setup and teardown from one LowIR
// function: callee-saved pushes, the frame-pointer move, stack allocation, the
// epilogue pop and the matching stack release. It returns the number of removed
// instructions.
//
// The register names come from the frame model, so one implementation serves
// every architecture: rsp/rbp on amd64, esp/ebp on 386, sp/r11 on ARM, r15/r11 on
// s390x, r3/r22 on loong64. A model without a stack pointer removes nothing,
// because without it the pattern cannot be told apart from ordinary code.
//
// Frame-relative locals are not rewritten. Removing the frame therefore keeps
// the code readable but can make a frame-relative address lose its base.
func RemoveStackFrame(function *core.Function, facts core.ArchFacts) int {
	frame := facts.Frame
	if function == nil || len(function.Blocks) == 0 || frame.StackPointer == "" {
		return 0
	}
	removed := make(map[instructionRef]bool)
	removeBlockFrames(function, facts, removed)
	if len(removed) == 0 {
		return 0
	}
	// A lifter can share instruction storage between blocks. Never mark
	// removed instructions in place: another block can still use them.
	counts := make([]int, len(function.Blocks))
	for ref := range removed {
		counts[ref.block]++
	}
	for blockIndex := range function.Blocks {
		if counts[blockIndex] == 0 {
			continue
		}
		block := &function.Blocks[blockIndex]
		instructions := make([]core.Instruction, 0, len(block.Instructions)-counts[blockIndex])
		for index, instruction := range block.Instructions {
			if removed[instructionRef{block: blockIndex, index: index}] {
				continue
			}
			instructions = append(instructions, instruction)
		}
		block.Instructions = instructions
	}
	return len(removed)
}

// Groups are read-only views of contiguous instructions at one address.
// The block is rewritten only after all groups have been inspected.
type frameGroup struct {
	block, start int
	instructions []core.Instruction
}

func (g frameGroup) ref(i int) instructionRef {
	return instructionRef{block: g.block, index: g.start + i}
}

// removeBlockFrames trims frame setup and teardown at every block boundary, so
// functions recovered inside one linear scan also lose their frames.
func removeBlockFrames(function *core.Function, facts core.ArchFacts, removed map[instructionRef]bool) {
	frame := facts.Frame
	// Preserve prologue stack adjustments on EVERY architecture whenever the
	// function body reads SP outside setup/teardown (e.g. Win64/SysV/ARM64
	// stack arguments or [rsp+K] spills). Stripping pushes or `sub rsp, N`
	// shifts every subsequent [rsp+K] address by the removed prologue size.
	checkSP := frame.StackPointer != ""
	hasPred := make(map[core.BlockID]bool, len(function.Blocks))
	for _, block := range function.Blocks {
		for _, inst := range block.Instructions {
			for _, target := range inst.Targets {
				hasPred[target] = true
			}
		}
	}
	allGroups := make([][]frameGroup, len(function.Blocks))
	funcUsesStack := false
	for blockIndex := range function.Blocks {
		groups := blockFrameGroups(function, blockIndex)
		allGroups[blockIndex] = groups
		if !funcUsesStack && blockUsesFrameBase(groups, frame, checkSP) {
			funcUsesStack = true
		}
	}
	for blockIndex := range function.Blocks {
		groups := allGroups[blockIndex]
		if len(groups) == 0 {
			continue
		}
		// A prologue can be interleaved with unrelated setup instructions, so
		// inspect a small window instead of requiring contiguous groups.
		// Never strip the prologue when the block uses FP, or on stack-argument
		// ABIs (32-bit cdecl) when any block reads SP outside setup/teardown.
		usesFrameBase := blockUsesFrameBase(groups, frame, checkSP)
		if usesFrameBase || (blockIndex == 0 && checkSP && funcUsesStack) {
			markReturnEpilogue(groups, frame, removed)
			if !usesFrameBase && funcUsesStack && blockIndex == 0 {
				window := len(groups)
				if window > 8 {
					window = 8
				}
				for index := 0; index < window; index++ {
					if frameSetup(groups[index], frame) && frameHasCalleePush(groups[index], frame) {
						markSavedRegisterStores(groups[index], frame, removed)
					}
				}
			}
			continue
		}
		window := len(groups)
		if window > 8 {
			window = 8
		}
		// Only consider prologue setup in entry blocks (block 0, a single-jump
		// thunk target at block 1, or a root block with no CFG predecessors in a
		// linear multi-function scan). Interior branch targets often begin with
		// `push esi; call ...` on 32-bit cdecl, which are call arguments, not
		// callee-saved prologue saves.
		isEntryCandidate := blockIndex == 0 ||
			(blockIndex == 1 && isSingleJumpTo(function.Blocks[0], function.Blocks[1].ID)) ||
			!hasPred[function.Blocks[blockIndex].ID]
		hasPrologue := blockIndex == 0 || (blockIndex == 1 && isSingleJumpTo(function.Blocks[0], function.Blocks[1].ID))
		if isEntryCandidate {
			for index := 0; index < window && !hasPrologue; index++ {
				if frameHasCalleePush(groups[index], frame) || frameHasFramePointer(groups[index], frame) {
					hasPrologue = true
				}
			}
		}
		if hasPrologue && isEntryCandidate {
			for index := 0; index < window; index++ {
				if frameSetup(groups[index], frame) {
					markFrameGroup(removed, groups[index])
				}
			}
		}
		terminator := frameTerminatorKind(function, blockIndex)
		if terminator != core.OpReturn && terminator != core.OpTrap {
			continue
		}
		tailStart := len(groups) - window
		end := len(groups) - 1
		if frameTerminator(groups[end]) {
			end--
		}
		for end >= tailStart {
			group := groups[end]
			if frameNoise(group) {
				end--
				continue
			}
			if !frameTeardown(group, frame) {
				break
			}
			markFrameGroup(removed, group)
			end--
		}
	}
}

// A single push can store saved registers and live arguments together.
// Discard only direct spills of saved registers, leaving the other stores
// and the stack pointer calculation intact.
func markSavedRegisterStores(group frameGroup, frame core.FrameModel, removed map[instructionRef]bool) {
	saved := frame.SavedRegisters()
	for i := range group.instructions {
		if name := storedRegister(group, i); name != "" && slices.Contains(saved, name) {
			removed[instructionRef{block: group.block, index: group.start + i}] = true
		}
	}
}

func storedRegister(group frameGroup, i int) string {
	store := group.instructions[i]
	if store.Kind != core.OpStore || store.Effects&(core.EffectVolatile|core.EffectAtomic) != 0 ||
		len(store.Operands) != 2 || store.Operands[1].Kind != core.OperandValue {
		return ""
	}
	for _, source := range group.instructions[:i] {
		if source.Kind == core.OpReadRegister && len(source.Operands) != 0 && len(source.Results) == 1 &&
			source.Results[0].ID == store.Operands[1].Value {
			return source.Operands[0].Name
		}
	}
	return ""
}

// Use the same structural address comparison as the canary pass. A
// restore of the same register from some other offset proves nothing.
func spillAddress(group frameGroup, index int) string {
	access := group.instructions[index]
	if len(access.Operands) == 0 || access.Operands[0].Kind != core.OperandValue {
		return ""
	}
	defs := make(map[core.ValueID]*core.Instruction)
	for i := range group.instructions[:index] {
		item := &group.instructions[i]
		for _, result := range item.Results {
			defs[result.ID] = item
		}
	}
	return valueKey(defs, access.Operands[0].Value)
}

func reloadsSpill(groups []frameGroup, sp, name, slot string) bool {
	return reloadsSpillMatching(groups, sp, name, slot, true)
}

// A multi-register save can pair with a differently displaced multi-register
// restore; accepting the register restore through SP covers that ABI pairing.
func reloadsSpillRegister(groups []frameGroup, sp, name string) bool {
	return reloadsSpillMatching(groups, sp, name, "", false)
}

func reloadsSpillMatching(groups []frameGroup, sp, name, slot string, requireSlot bool) bool {
	for _, group := range groups {
		if !frameHasLoad(group) || !frameReads(group, sp) || !frameWrites(group, name) {
			continue
		}
		for i := range group.instructions {
			load := group.instructions[i]
			if load.Kind != core.OpLoad || load.Effects&(core.EffectVolatile|core.EffectAtomic) != 0 || i+1 >= len(group.instructions) {
				continue
			}
			// Some targets explicitly extend a loaded register before writing it.
			next := group.instructions[i+1]
			if (next.Kind == core.OpSignExtend || next.Kind == core.OpZeroExtend) && i+2 < len(group.instructions) &&
				len(next.Operands) == 1 && len(load.Results) == 1 && next.Operands[0].Value == load.Results[0].ID {
				load, next = next, group.instructions[i+2]
			}
			if frameRegisterDestination(load, next) == name &&
				(!requireSlot || slot != "" && spillAddress(group, i) == slot) {
				return true
			}
		}
	}
	return false
}

// Some targets spill saved registers with separate SP-relative stores.
// An address addition alone is not a stack release. Require each stored
// value to come directly from a saved register.
func savedRegisterSpill(group frameGroup, frame core.FrameModel, scratch string, tail []frameGroup) bool {
	if !frameHasStore(group) || !frameReads(group, frame.StackPointer) {
		return false
	}
	saved := frame.SavedRegisters()
	stores := 0
	for i := range group.instructions {
		if group.instructions[i].Kind == core.OpStore {
			stores++
		}
	}
	multiStore := stores > 1
	for i := range group.instructions {
		inst := group.instructions[i]
		switch inst.Kind {
		case core.OpReadRegister, core.OpCopy, core.OpConstant, core.OpAdd, core.OpSub:
		case core.OpStore:
			name := storedRegister(group, i)
			if name == "" || (scratch != "" && name != scratch) ||
				(scratch == "" && name != frame.StackPointer && !slices.Contains(saved, name)) {
				return false
			}
			// A multi-register save may include the incoming stack pointer;
			// it is restored by the stack adjustment rather than a load.
			if scratch == "" && name == frame.StackPointer {
				continue
			}
			slot := spillAddress(group, i)
			if !reloadsSpill(tail, frame.StackPointer, name, slot) &&
				!(multiStore && reloadsSpillRegister(tail, frame.StackPointer, name)) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// A link register may be saved and restored through a scratch register.
// Match both moves, the spill and the reload before a bare return. Other
// SP-relative accesses in the same block still require the allocation.
func frameLinkSpill(groups []frameGroup, frame core.FrameModel) (int, int) {
	n := len(groups)
	if frame.ReturnAddress == "" || n < 5 {
		return -1, -1
	}
	last := groups[n-1].instructions
	if len(last) != 1 || last[0].Kind != core.OpReturn || len(last[0].Operands) != 0 {
		return -1, -1
	}
	from, tmp := frameMove(groups[0])
	back, to := frameMove(groups[n-2])
	if from != frame.ReturnAddress || to != from || tmp != back || tmp == "" ||
		tmp == frame.StackPointer || tmp == frame.FramePointer || tmp == from {
		return -1, -1
	}
	spill := 1
	for spill < n-3 && frameSetup(groups[spill], frame) && !frameWrites(groups[spill], tmp) {
		spill++
	}
	if spill >= n-3 || !savedRegisterSpill(groups[spill], frame, tmp, groups[n-3:n-2]) {
		return -1, -1
	}
	reload := groups[n-3]
	insts := reload.instructions
	if len(insts) < 3 || !frameReads(reload, frame.StackPointer) {
		return -1, -1
	}
	for _, inst := range insts[:len(insts)-2] {
		switch inst.Kind {
		case core.OpReadRegister:
			if len(inst.Operands) != 1 || inst.Operands[0].Name != frame.StackPointer {
				return -1, -1
			}
		case core.OpCopy, core.OpConstant, core.OpAdd, core.OpSub:
		default:
			return -1, -1
		}
	}
	load, write := insts[len(insts)-2], insts[len(insts)-1]
	if load.Kind != core.OpLoad || load.Effects&(core.EffectVolatile|core.EffectAtomic) != 0 ||
		frameRegisterDestination(load, write) != tmp {
		return -1, -1
	}
	return spill, n - 3
}

func frameMove(group frameGroup) (string, string) {
	if len(group.instructions) != 2 {
		return "", ""
	}
	read, write := group.instructions[0], group.instructions[1]
	if read.Kind != core.OpReadRegister || len(read.Operands) != 1 {
		return "", ""
	}
	return read.Operands[0].Name, frameRegisterDestination(read, write)
}

func frameRegisterDestination(read, write core.Instruction) string {
	if len(read.Results) != 1 || write.Kind != core.OpWriteRegister || len(write.Operands) != 2 ||
		write.Operands[1].Kind != core.OperandValue || write.Operands[1].Value != read.Results[0].ID {
		return ""
	}
	return write.Operands[0].Name
}

func blockFrameGroups(function *core.Function, blockIndex int) []frameGroup {
	insts := function.Blocks[blockIndex].Instructions
	if len(insts) == 0 {
		return nil
	}
	groupCount := 1
	for i := 1; i < len(insts); i++ {
		if insts[i].Address != insts[i-1].Address {
			groupCount++
		}
	}
	groups := make([]frameGroup, 0, groupCount)
	start := 0
	for end := 1; end <= len(insts); end++ {
		if end < len(insts) && insts[end].Address == insts[start].Address {
			continue
		}
		groups = append(groups, frameGroup{block: blockIndex, start: start, instructions: insts[start:end:end]})
		start = end
	}
	return groups
}

func isSingleJumpTo(block core.Block, target core.BlockID) bool {
	return len(block.Instructions) == 1 &&
		block.Instructions[0].Kind == core.OpJump &&
		len(block.Instructions[0].Targets) == 1 &&
		block.Instructions[0].Targets[0] == target
}

func frameTerminatorKind(function *core.Function, blockIndex int) core.Opcode {
	instructions := function.Blocks[blockIndex].Instructions
	if len(instructions) == 0 {
		return ""
	}
	return instructions[len(instructions)-1].Kind
}

// markReturnEpilogue removes teardown groups even when frame-relative locals
// keep the prologue. These values only restore the stack and frame pointers and
// are not part of the function result.
func markReturnEpilogue(groups []frameGroup, frame core.FrameModel, removed map[instructionRef]bool) {
	if len(groups) == 0 || !frameTerminator(groups[len(groups)-1]) {
		return
	}
	end := len(groups) - 1
	if frameTerminator(groups[end]) {
		end--
	}
	for end >= 0 {
		group := groups[end]
		if frameNoise(group) {
			end--
			continue
		}
		if !frameTeardown(group, frame) {
			break
		}
		markFrameGroup(removed, group)
		end--
	}
}

func blockUsesFrameBase(groups []frameGroup, frame core.FrameModel, checkSP bool) bool {
	spill, reload := frameLinkSpill(groups, frame)
	adjusted := false
	for i, group := range groups {
		if i == spill || i == reload || frameNoise(group) {
			continue
		}
		if frameSetup(group, frame) || frameTeardown(group, frame) {
			adjusted = adjusted || frameWrites(group, frame.StackPointer)
			continue
		}
		// Callee-saved register spills and their matching reloads are ABI
		// frame traffic, not function-body stack accesses.
		if savedRegisterSpill(group, frame, "", groups[i+1:]) {
			continue
		}
		adjusted = false
		if frame.FramePointer != "" && frameReads(group, frame.FramePointer) {
			return true
		}
		if checkSP && frame.StackPointer != "" && frameReads(group, frame.StackPointer) {
			return true
		}
	}
	return false
}

// isLinkRegisterSpill reports whether groups[index] is a link-register
// save/restore through a scratch register (such as PowerPC `mflr r0; stwu; stw
// r0, 16(r1)` / `lwz r0, 16(r1); mtlr r0`), which is part of the ABI call frame
// rather than a function-body stack access.
func isLinkRegisterSpill(groups []frameGroup, index int, frame core.FrameModel) bool {
	if frame.ReturnAddress == "" {
		return false
	}
	group := groups[index]
	if frameHasStore(group) {
		for _, reg := range frameReadRegisters(group) {
			if reg == frame.StackPointer {
				continue
			}
			if reg == frame.ReturnAddress {
				return true
			}
			for prev := index - 1; prev >= 0 && prev >= index-3; prev-- {
				if frameWrites(groups[prev], reg) && frameReads(groups[prev], frame.ReturnAddress) {
					return true
				}
			}
		}
	}
	if frameHasLoad(group) {
		for _, reg := range frameWrittenRegisters(group) {
			if reg == frame.StackPointer {
				continue
			}
			if reg == frame.ReturnAddress {
				return true
			}
			for next := index + 1; next < len(groups) && next <= index+3; next++ {
				if frameWrites(groups[next], frame.ReturnAddress) && frameReads(groups[next], reg) {
					return true
				}
			}
		}
	}
	return false
}

func frameReadRegisters(group frameGroup) []string {
	var regs []string
	for i := range group.instructions {
		if group.instructions[i].Kind == core.OpReadRegister && len(group.instructions[i].Operands) > 0 {
			regs = append(regs, group.instructions[i].Operands[0].Name)
		}
	}
	return regs
}

func frameWrittenRegisters(group frameGroup) []string {
	var regs []string
	for i := range group.instructions {
		if group.instructions[i].Kind == core.OpWriteRegister && len(group.instructions[i].Operands) > 0 {
			regs = append(regs, group.instructions[i].Operands[0].Name)
		}
	}
	return regs
}

func frameHasCalleePush(group frameGroup, frame core.FrameModel) bool {
	return frameWrites(group, frame.StackPointer) && frameHasStore(group) && frameReadsCalleeSaved(group, frame)
}

func frameHasFramePointer(group frameGroup, frame core.FrameModel) bool {
	if frame.FramePointer == "" {
		return false
	}
	return frameWrites(group, frame.FramePointer) && frameReads(group, frame.StackPointer)
}

func frameNoise(group frameGroup) bool {
	if len(group.instructions) != 1 {
		return false
	}
	instruction := group.instructions[0]
	if instruction.Kind == core.OpNop {
		return true
	}
	return instruction.Kind == core.OpIntrinsic && len(instruction.Operands) > 0 &&
		core.IsLandingPadIntrinsic(instruction.Operands[0].Name)
}

func frameTerminator(group frameGroup) bool {
	for i := range group.instructions {
		if group.instructions[i].Kind == core.OpReturn || group.instructions[i].Kind == core.OpTrap {
			return true
		}
	}
	return false
}

func frameSetup(group frameGroup, frame core.FrameModel) bool {
	writesStack := frameWrites(group, frame.StackPointer)
	readsStack := frameReads(group, frame.StackPointer)
	if frameHasFramePointer(group, frame) {
		return true
	}
	if writesStack && (frameHasKind(group, core.OpSub) || frameHasKind(group, core.OpAnd)) && readsStack {
		return true
	}
	return writesStack && frameHasStore(group) && frameReadsCalleeSaved(group, frame)
}

func frameTeardown(group frameGroup, frame core.FrameModel) bool {
	if frameHasLoad(group) && frameReads(group, frame.StackPointer) && frameWritesCalleeSaved(group, frame) {
		return true
	}
	if frame.FramePointer != "" && frameWrites(group, frame.StackPointer) && frameReads(group, frame.FramePointer) {
		return true
	}
	if frameHasKind(group, core.OpAdd) && frameReads(group, frame.StackPointer) && frameWritesOnlyStack(group, frame) {
		return true
	}
	return false
}

func frameWrites(group frameGroup, name string) bool {
	for i := range group.instructions {
		instruction := &group.instructions[i]
		if instruction.Kind != core.OpWriteRegister || len(instruction.Operands) == 0 {
			continue
		}
		if instruction.Operands[0].Name == name {
			return true
		}
	}
	return false
}

func frameReads(group frameGroup, name string) bool {
	for i := range group.instructions {
		instruction := &group.instructions[i]
		if instruction.Kind != core.OpReadRegister || len(instruction.Operands) == 0 {
			continue
		}
		if instruction.Operands[0].Name == name {
			return true
		}
	}
	return false
}

// frameReadsCalleeSaved reports whether one group saves a register a callee must
// preserve. Saving the return address is part of the same prologue on a
// link-register target, where the callee has no stack slot for it by default.
func frameReadsCalleeSaved(group frameGroup, frame core.FrameModel) bool {
	for _, name := range frame.SavedRegisters() {
		if frameReads(group, name) {
			return true
		}
	}
	return false
}

func frameWritesCalleeSaved(group frameGroup, frame core.FrameModel) bool {
	for _, name := range frame.SavedRegisters() {
		if frameWrites(group, name) {
			return true
		}
	}
	return false
}

// frameWritesOnlyStack reports whether one group writes nothing but the stack
// pointer. A flag update may accompany the adjustment, because some targets
// compute the new stack pointer with a flag-setting subtract.
func frameWritesOnlyStack(group frameGroup, frame core.FrameModel) bool {
	wroteStack := false
	for i := range group.instructions {
		instruction := &group.instructions[i]
		if instruction.Kind != core.OpWriteRegister || len(instruction.Operands) == 0 {
			continue
		}
		name := instruction.Operands[0].Name
		if name == frame.StackPointer {
			wroteStack = true
			continue
		}
		if name != frame.Flags {
			return false
		}
	}
	return wroteStack
}

func frameHasKind(group frameGroup, kind core.Opcode) bool {
	for i := range group.instructions {
		if group.instructions[i].Kind == kind {
			return true
		}
	}
	return false
}

func frameHasStore(group frameGroup) bool { return frameHasKind(group, core.OpStore) }
func frameHasLoad(group frameGroup) bool  { return frameHasKind(group, core.OpLoad) }

func markFrameGroup(removed map[instructionRef]bool, group frameGroup) {
	// A teardown group can share its address with the terminator: the ARM
	// epilogue restores the frame pointer with a pop whose last register is pc,
	// and the return recorded for it carries the same address. Removing the
	// whole group would delete the terminator and leave the block without a
	// return, so the terminator always survives.
	for i := range group.instructions {
		if group.instructions[i].Kind == core.OpReturn || group.instructions[i].Kind == core.OpTrap {
			continue
		}
		removed[instructionRef{block: group.block, index: group.start + i}] = true
	}
}

// RemoveFrame is the registry entry point for stack-frame removal.
func RemoveFrame(function *core.Function, facts core.ArchFacts) int {
	return RemoveStackFrame(function, facts)
}

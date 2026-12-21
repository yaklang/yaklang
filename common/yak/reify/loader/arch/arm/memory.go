package arm

import (
	"golang.org/x/arch/arm/armasm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// memoryOperand returns the effective pointer of one memory operand. Pre-indexed
// forms update the base register before the access; post-indexed forms access
// the unadjusted base address and defer the base update to postUpdate.
func (l *lifter) memoryOperand(ins instruction, arg armasm.Arg) (core.ValueID, bool) {
	base, index, shift, displacement, memory, ok := memoryAddress(arg)
	if !ok {
		return 0, false
	}
	if memory.Mode == armasm.AddrPostIndex {
		return l.addressFromBase(ins, base, 0), true
	}
	pointer := l.addressFromBase(ins, base, displacement)
	if index != "" {
		indexValue := l.readRegister(ins.address, index, 32)
		if shift != 0 {
			count := l.constant(ins.address, uint64(shift), 32)
			indexValue = l.operation(ins, core.OpShl, []core.Operand{l.value(indexValue), l.value(count)}, 32, core.EffectNone)
		}
		kind := core.OpAdd
		if isSignedIndex(memory) {
			kind = core.OpSub
		}
		pointer = l.operation(ins, kind, []core.Operand{l.value(pointer), l.value(indexValue)}, 32, core.EffectNone)
	}
	if memory.Mode == armasm.AddrPreIndex {
		l.writeRegister(ins.address, base, 32, l.pointerFrom(ins.address, pointer))
	}
	return pointer, true
}

// postUpdate writes the base register for a post-indexed operand.
func (l *lifter) postUpdate(ins instruction, arg armasm.Arg) {
	_, index, shift, displacement, memory, ok := memoryAddress(arg)
	if !ok || memory.Mode != armasm.AddrPostIndex {
		return
	}
	base, _, _ := registerName(memory.Base)
	if base == "" {
		return
	}
	amount := displacement
	if index != "" {
		// A register post-index adds or subtracts a register, not an immediate.
		value := l.readRegister(ins.address, index, 32)
		if shift != 0 {
			count := l.constant(ins.address, uint64(shift), 32)
			value = l.operation(ins, core.OpShl, []core.Operand{l.value(value), l.value(count)}, 32, core.EffectNone)
		}
		current := l.readRegister(ins.address, base, 32)
		kind := core.OpAdd
		if isSignedIndex(memory) {
			kind = core.OpSub
		}
		updated := l.operation(ins, kind, []core.Operand{l.value(current), l.value(value)}, 32, core.EffectNone)
		l.writeRegister(ins.address, base, 32, updated)
		return
	}
	current := l.readRegister(ins.address, base, 32)
	kind := core.OpAdd
	if amount < 0 {
		kind = core.OpSub
		amount = -amount
	}
	offset := l.constant(ins.address, uint64(amount), 32)
	updated := l.operation(ins, kind, []core.Operand{l.value(current), l.value(offset)}, 32, core.EffectNone)
	l.writeRegister(ins.address, base, 32, updated)
}

// load lifts LDR and its byte, halfword and signed variants.
func (l *lifter) load(ins instruction) {
	args := args(ins)
	if len(args) != 2 {
		l.unsupported(ins)
		return
	}
	destination, bits, ok := argRegister(args[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	width := accessWidth(baseOp(ins.inst.Op))
	if width == 0 {
		width = 32
	}
	pointer, ok := l.memoryOperand(ins, args[1])
	if !ok {
		// A PC-relative literal load has no base register: the address is the
		// aligned program counter plus the immediate (PC+8 in ARM, (PC+4)&^3 in Thumb).
		if offset, relative := pcRelative(args[1]); relative {
			pointer = l.pointerConstant(ins.address, l.pcValue(ins.address)+uint64(offset))
			value := l.loadValue(ins.address, pointer, width)
			if width < bits {
				extKind := core.OpZeroExtend
				if baseOp(ins.inst.Op) == armasm.LDRSB || baseOp(ins.inst.Op) == armasm.LDRSH {
					extKind = core.OpSignExtend
				}
				value = l.operation(ins, extKind, []core.Operand{l.value(value)}, bits, core.EffectNone)
			}
			l.writeResult(ins, destination, bits, value)
			l.postUpdate(ins, args[1])
			return
		}
		l.unsupported(ins)
		return
	}
	value := l.loadValue(ins.address, pointer, width)
	if width < bits {
		extKind := core.OpZeroExtend
		switch baseOp(ins.inst.Op) {
		case armasm.LDRSB, armasm.LDRSH, armasm.LDRSBT, armasm.LDRSHT:
			extKind = core.OpSignExtend
		}
		value = l.operation(ins, extKind, []core.Operand{l.value(value)}, bits, core.EffectNone)
	}
	l.postUpdate(ins, args[1])
	if destination == "pc" {
		// ldr pc, [sp], #4 is the single-register pop {pc} epilogue.
		if base, _, _, _, _, isMemory := memoryAddress(args[1]); isMemory && base == "sp" {
			l.emit(core.OpReturn, nil, nil, nil, core.EffectMayTrap|core.EffectUnknown, ins.address)
			return
		}
	}
	l.writeResult(ins, destination, bits, value)
}

// accessWidth returns the memory access width of a load or store opcode.
func accessWidth(op armasm.Op) uint16 {
	switch op {
	case armasm.LDRB, armasm.STRB, armasm.LDRSB, armasm.LDREXB, armasm.STREXB,
		armasm.LDRBT, armasm.LDRSBT, armasm.STRBT:
		return 8
	case armasm.LDRH, armasm.STRH, armasm.LDRSH, armasm.LDREXH, armasm.STREXH,
		armasm.LDRHT, armasm.LDRSHT, armasm.STRHT:
		return 16
	default:
		return 32
	}
}

// store lifts STR and its byte and halfword variants.
func (l *lifter) store(ins instruction) {
	args := args(ins)
	if len(args) < 2 || len(args) > 3 {
		l.unsupported(ins)
		return
	}
	value, ok := l.source(ins, args[0], 32)
	if !ok {
		l.unsupported(ins)
		return
	}
	pointer, ok := l.memoryOperand(ins, args[1])
	if !ok {
		l.unsupported(ins)
		return
	}
	width := accessWidth(baseOp(ins.inst.Op))
	if width != 32 {
		value = l.operation(ins, core.OpTruncate, []core.Operand{l.value(value)}, width, core.EffectNone)
	}
	l.storeValue(ins.address, pointer, value)
	l.postUpdate(ins, args[1])
}

// loadMultiple lifts LDM and its aliases. Each register in the list becomes a
// separate load with a consecutive address.
func (l *lifter) loadMultiple(ins instruction) {
	args := args(ins)
	if len(args) != 2 {
		l.unsupported(ins)
		return
	}
	list, ok := args[1].(armasm.RegList)
	if !ok {
		l.unsupported(ins)
		return
	}
	base, _, _, displacement, memory, ok := memoryAddress(args[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	pointer := l.addressFromBase(ins, base, displacement)
	names := registerList(list)
	cursor := pointer
	baseOpCode := baseOp(ins.inst.Op)
	writebackSub := false
	switch baseOpCode {
	case armasm.LDMIB:
		cursor = l.addAddress(ins, pointer, l.constant(ins.address, 4, 32))
	case armasm.LDMDA:
		if len(names) > 1 {
			off := l.constant(ins.address, uint64(4*(len(names)-1)), 32)
			cursor = l.operation(ins, core.OpSub, []core.Operand{l.value(pointer), l.value(off)}, 32, core.EffectNone)
		}
		writebackSub = true
	case armasm.LDMDB:
		if len(names) > 0 {
			off := l.constant(ins.address, uint64(4*len(names)), 32)
			cursor = l.operation(ins, core.OpSub, []core.Operand{l.value(pointer), l.value(off)}, 32, core.EffectNone)
		}
		writebackSub = true
	}
	returns := false
	for index, name := range names {
		if index > 0 {
			offset := l.constant(ins.address, 4, 32)
			cursor = l.addAddress(ins, cursor, offset)
		}
		value := l.loadValue(ins.address, cursor, 32)
		if name == "pc" {
			// Restoring pc from the stack is the epilogue: it transfers control to
			// the caller's return address. Writing the register instead leaves the
			// block without a terminator, and the region end turns it into a trap.
			returns = true
			continue
		}
		l.writeRegister(ins.address, name, 32, value)
	}
	if memory.Mode == armasm.AddrLDM_WB {
		count := l.constant(ins.address, uint64(4*len(names)), 32)
		kind := core.OpAdd
		if writebackSub {
			kind = core.OpSub
		}
		updated := l.operation(ins, kind, []core.Operand{l.value(pointer), l.value(count)}, 32, core.EffectNone)
		l.writeRegister(ins.address, base, 32, updated)
	}
	if returns {
		l.emit(core.OpReturn, nil, nil, nil, core.EffectNone, ins.address)
	}
}

// storeMultiple lifts STM and its aliases.
func (l *lifter) storeMultiple(ins instruction) {
	args := args(ins)
	if len(args) != 2 {
		l.unsupported(ins)
		return
	}
	list, ok := args[1].(armasm.RegList)
	if !ok {
		l.unsupported(ins)
		return
	}
	base, _, _, displacement, memory, ok := memoryAddress(args[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	pointer := l.addressFromBase(ins, base, displacement)
	cursor := pointer
	names := registerList(list)
	baseOpCode := baseOp(ins.inst.Op)
	writebackSub := false
	switch baseOpCode {
	case armasm.STMIB:
		cursor = l.addAddress(ins, pointer, l.constant(ins.address, 4, 32))
	case armasm.STMDA:
		if len(names) > 1 {
			off := l.constant(ins.address, uint64(4*(len(names)-1)), 32)
			cursor = l.operation(ins, core.OpSub, []core.Operand{l.value(pointer), l.value(off)}, 32, core.EffectNone)
		}
		writebackSub = true
	case armasm.STMDB:
		if len(names) > 0 {
			off := l.constant(ins.address, uint64(4*len(names)), 32)
			cursor = l.operation(ins, core.OpSub, []core.Operand{l.value(pointer), l.value(off)}, 32, core.EffectNone)
		}
		writebackSub = true
	}
	for index, name := range names {
		if index > 0 {
			offset := l.constant(ins.address, 4, 32)
			cursor = l.addAddress(ins, cursor, offset)
		}
		value := l.readRegister(ins.address, name, 32)
		l.storeValue(ins.address, cursor, value)
	}
	if memory.Mode == armasm.AddrLDM_WB {
		count := l.constant(ins.address, uint64(4*len(names)), 32)
		kind := core.OpAdd
		if writebackSub {
			kind = core.OpSub
		}
		updated := l.operation(ins, kind, []core.Operand{l.value(pointer), l.value(count)}, 32, core.EffectNone)
		l.writeRegister(ins.address, base, 32, updated)
	}
}

// push lifts PUSH, which is STMDB sp! with the decoded register list.
func (l *lifter) push(ins instruction) {
	args := args(ins)
	if len(args) != 1 {
		l.unsupported(ins)
		return
	}
	list, ok := args[0].(armasm.RegList)
	if !ok {
		l.unsupported(ins)
		return
	}
	names := registerList(list)
	sp := l.readRegister(ins.address, "sp", 32)
	count := l.constant(ins.address, uint64(4*len(names)), 32)
	pointer := l.operation(ins, core.OpSub, []core.Operand{l.value(sp), l.value(count)}, 32, core.EffectNone)
	l.writeRegister(ins.address, "sp", 32, pointer)
	storePointer := pointer
	for index, name := range names {
		if index > 0 {
			offset := l.constant(ins.address, 4, 32)
			storePointer = l.addAddress(ins, storePointer, offset)
		}
		value := l.readRegister(ins.address, name, 32)
		l.storeValue(ins.address, storePointer, value)
	}
}

// pop lifts POP, which is LDMIA sp! with the decoded register list.
func (l *lifter) pop(ins instruction) {
	args := args(ins)
	if len(args) != 1 {
		l.unsupported(ins)
		return
	}
	list, ok := args[0].(armasm.RegList)
	if !ok {
		l.unsupported(ins)
		return
	}
	names := registerList(list)
	loadPointer := l.readRegister(ins.address, "sp", 32)
	returns := false
	for index, name := range names {
		if index > 0 {
			offset := l.constant(ins.address, 4, 32)
			loadPointer = l.addAddress(ins, loadPointer, offset)
		}
		value := l.loadValue(ins.address, loadPointer, 32)
		if name == "pc" {
			// POP {..., pc} is the epilogue. The loaded value is the caller's
			// return address, so the block ends with a return and not with a
			// write to pc followed by a fall off the region.
			returns = true
			continue
		}
		l.writeRegister(ins.address, name, 32, value)
	}
	sp := l.readRegister(ins.address, "sp", 32)
	count := l.constant(ins.address, uint64(4*len(names)), 32)
	updated := l.operation(ins, core.OpAdd, []core.Operand{l.value(sp), l.value(count)}, 32, core.EffectNone)
	l.writeRegister(ins.address, "sp", 32, updated)
	if returns {
		l.emit(core.OpReturn, nil, nil, nil, core.EffectNone, ins.address)
	}
}

// branchOrCall lifts B and BL. A conditional branch carries the condition code
// in the low four bits of the opcode.
func (l *lifter) branchOrCall(ins instruction) {
	target, ok := branchTarget(ins)
	if !ok {
		l.unsupported(ins)
		return
	}
	// BL and BLX both write the link register, so both are calls. BLX switches
	// to ARM state for the callee, which the PLT stubs rely on.
	if base := baseOp(ins.inst.Op); base == armasm.BL || base == armasm.BLX {
		l.emit(core.OpCall, []core.Operand{pointerOperand(target)}, nil, nil, core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
		return
	}
	code := condition(ins.inst.Op)
	if code != "al" && code != "nv" {
		conditionValue := l.condition(ins, code)
		trueBlock, hasTrue := l.blockIDs[target]
		next := ins.address + uint64(ins.size)
		falseBlock, hasFalse := l.blockIDs[next]
		targets := []core.BlockID{}
		effects := core.EffectNone
		switch {
		case hasTrue && hasFalse:
			targets = []core.BlockID{trueBlock, falseBlock}
		case !hasTrue && hasFalse:
			tailID := l.allocBlockID()
			l.extraBlocks = append(l.extraBlocks, core.Block{
				ID:      tailID,
				Address: ins.address,
				Instructions: []core.Instruction{{
					Kind:     core.OpJump,
					Operands: []core.Operand{pointerOperand(target)},
					Effects:  core.EffectUnknown,
					Address:  ins.address,
					Size:     uint32(ins.size),
				}},
			})
			targets = []core.BlockID{tailID, falseBlock}
		case hasTrue:
			targets = []core.BlockID{trueBlock}
			effects = core.EffectUnknown
		default:
			effects = core.EffectUnknown
		}
		l.emit(core.OpBranch, []core.Operand{l.value(conditionValue)}, nil, targets, effects, ins.address)
		return
	}
	if block, ok := l.blockIDs[target]; ok {
		l.emit(core.OpJump, nil, nil, []core.BlockID{block}, core.EffectNone, ins.address)
		return
	}
	l.emit(core.OpJump, []core.Operand{pointerOperand(target)}, nil, nil, core.EffectUnknown, ins.address)
}

func pointerOperand(value uint64) core.Operand {
	return core.Operand{
		Kind:    core.OperandConstant,
		Type:    core.ValueType{Kind: core.TypePointer, Bits: 32},
		Literal: literal(value, 32),
	}
}

// registerTransfer lifts BX and BLX.
func (l *lifter) registerTransfer(ins instruction) {
	args := args(ins)
	if len(args) != 1 {
		l.unsupported(ins)
		return
	}
	name, bits, ok := argRegister(args[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	if baseOp(ins.inst.Op) == armasm.BLX {
		value := l.pointerFrom(ins.address, l.readRegister(ins.address, name, bits))
		l.emit(core.OpCall, []core.Operand{l.value(value)}, nil, nil, core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
		return
	}
	if name == "lr" {
		if !l.suppressPredicate {
			if code := condition(ins.inst.Op); code != "" && code != "al" && code != "nv" {
				condVal := l.condition(ins, code)
				retBlockID := l.allocBlockID()
				l.extraBlocks = append(l.extraBlocks, core.Block{
					ID:      retBlockID,
					Address: ins.address,
					Instructions: []core.Instruction{{
						Kind:    core.OpReturn,
						Effects: core.EffectMayTrap | core.EffectUnknown,
						Address: ins.address,
						Size:    uint32(ins.size),
					}},
				})
				targets := []core.BlockID{retBlockID}
				next := ins.address + uint64(ins.size)
				if block, ok := l.blockIDs[next]; ok {
					targets = append(targets, block)
				}
				l.emit(core.OpBranch, []core.Operand{l.value(condVal)}, nil, targets, core.EffectNone, ins.address)
				return
			}
		}
		_ = l.pointerFrom(ins.address, l.readRegister(ins.address, name, bits))
		l.emit(core.OpReturn, nil, nil, nil, core.EffectMayTrap|core.EffectUnknown, ins.address)
		return
	}
	value := l.pointerFrom(ins.address, l.readRegister(ins.address, name, bits))
	l.emit(core.OpJump, []core.Operand{l.value(value)}, nil, nil, core.EffectUnknown, ins.address)
}

// condition materializes one condition code by reading cpsr.
func (l *lifter) condition(ins instruction, code string) core.ValueID {
	cpsr := l.readRegister(ins.address, "cpsr", 32)
	return l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand("cond." + code), l.value(cpsr)}, 1, core.EffectReadRegister)
}

// loadPair lifts LDRD. armasm splits the register pair into two arguments and
// the memory operand holds the base.
func (l *lifter) loadPair(ins instruction) {
	args := args(ins)
	if len(args) != 3 {
		l.unsupported(ins)
		return
	}
	firstName, _, ok := argRegister(args[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	secondName, _, ok := argRegister(args[1])
	if !ok {
		l.unsupported(ins)
		return
	}
	pointer, ok := l.memoryOperand(ins, args[2])
	if !ok {
		l.unsupported(ins)
		return
	}
	first := l.loadValue(ins.address, pointer, 32)
	l.writeRegister(ins.address, firstName, 32, first)
	offset := l.constant(ins.address, 4, 32)
	second := l.loadValue(ins.address, l.addAddress(ins, pointer, offset), 32)
	l.writeRegister(ins.address, secondName, 32, second)
	l.postUpdate(ins, args[2])
}

// storePair lifts STRD.
func (l *lifter) storePair(ins instruction) {
	args := args(ins)
	if len(args) != 3 {
		l.unsupported(ins)
		return
	}
	first, ok := l.source(ins, args[0], 32)
	if !ok {
		l.unsupported(ins)
		return
	}
	second, ok := l.source(ins, args[1], 32)
	if !ok {
		l.unsupported(ins)
		return
	}
	pointer, ok := l.memoryOperand(ins, args[2])
	if !ok {
		l.unsupported(ins)
		return
	}
	l.storeValue(ins.address, pointer, first)
	offset := l.constant(ins.address, 4, 32)
	l.storeValue(ins.address, l.addAddress(ins, pointer, offset), second)
	l.postUpdate(ins, args[2])
}

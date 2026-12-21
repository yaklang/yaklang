package s390x

import (
	"fmt"
	"strings"

	"golang.org/x/arch/s390x/s390xasm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// lifter converts one function body into LowIR. Registers keep their z/Architecture
// names (r0..r15, f0..f15, ...) because that is how the assembly refers to them.
type lifter struct {
	blockIDs       map[uint64]core.BlockID
	diagnostics    *diagnostics
	nextValue      core.ValueID
	values         map[core.ValueID]core.ValueType
	currentAddress uint64
	currentSize    uint32
	nextBlockID    core.BlockID
	extraBlocks    []core.Block
	earA0          map[string]bool
	earShifted     map[string]bool

	instructions []core.Instruction
}

func liftFunctions(target core.Target, functions []function, blockIDs map[uint64]core.BlockID, diagnostics *diagnostics) *core.LowIR {
	ir := &core.LowIR{Target: target, Frame: frame(), Registers: registers(), Canary: (Parser{}).Facts().Canary}
	for index, body := range functions {
		ir.Functions = append(ir.Functions, liftFunction(body, core.FunctionID(index+1), blockIDs, diagnostics))
	}
	return ir
}

func liftFunction(body function, id core.FunctionID, blockIDs map[uint64]core.BlockID, diagnostics *diagnostics) core.Function {
	result := core.Function{
		ID:      id,
		Address: body.blocks[0].start,
		Blocks:  make([]core.Block, 0, len(body.blocks)),
	}
	lifter := &lifter{
		blockIDs:    blockIDs,
		diagnostics: diagnostics,
		values:      make(map[core.ValueID]core.ValueType),
		nextBlockID: core.BlockID(len(body.blocks)),
	}
	for index, current := range body.blocks {
		result.MachineInstructions += len(current.instructions)
		lifter.instructions = make([]core.Instruction, 0, len(current.instructions)*2)
		lifter.earA0 = nil
		lifter.earShifted = nil
		for _, ins := range current.instructions {
			lifter.lift(ins)
		}
		if len(lifter.instructions) == 0 || !controlTransfer(lifter.instructions[len(lifter.instructions)-1].Kind) {
			end := current.start
			if len(current.instructions) > 0 {
				last := current.instructions[len(current.instructions)-1]
				end = last.address + uint64(last.size)
			}
			if index+1 < len(body.blocks) {
				lifter.emit(core.OpJump, nil, nil, []core.BlockID{blockIDs[body.blocks[index+1].start]}, core.EffectNone, end)
			} else {
				lifter.emit(core.OpTrap, []core.Operand{symbolOperand("region-end")}, nil, nil, core.EffectMayTrap|core.EffectUnknown, end)
				diagnostics.add("block-falls-off-region", fmt.Sprintf("block at 0x%x reaches the end of the decoded region", current.start))
			}
		}
		result.Blocks = append(result.Blocks, core.Block{ID: core.BlockID(index + 1), Address: current.start, Instructions: lifter.instructions})
	}
	result.Blocks = append(result.Blocks, lifter.extraBlocks...)
	return result
}

func (l *lifter) lift(ins instruction) {
	l.currentAddress, l.currentSize = ins.address, uint32(ins.size)
	if ins.undefined {
		l.emit(core.OpTrap, []core.Operand{symbolOperand("s390x.data")}, nil, nil, core.EffectMayTrap|core.EffectUnknown, ins.address)
		return
	}
	name := nameOf(ins.inst.Op)
	switch {
	case isUnknownOpcode(name):
		// The decoder matched no format. An unmapped word inside .text is
		// data: padding, a literal or a jump table entry.
		l.emit(core.OpTrap, []core.Operand{symbolOperand("s390x.data")}, nil, nil, core.EffectMayTrap|core.EffectUnknown, ins.address)
		return
	case name == "mvc":
		if l.moveCharacters(ins) {
			return
		}
		l.unsupported(ins)
		return
	case isStoreImmediate(name):
		// mvghi, mvi and the moves write a constant into memory. They must be
		// routed before the memory dispatch, whose load and store tests look at
		// the mnemonic prefix only.
		if base, index, displacement, ok := memoryOperand(args(ins.inst)); ok {
			l.memory(ins, base, index, displacement)
			return
		}
		fallthrough
	case isSystemLike(name):
		l.system(ins)
		return
	case name == "br" || name == "bcr":
		// br and bcr share the encoding. A mask of zero is the "no branch"
		// form (NOP); mask 15 is unconditional; masks 1..14 are conditional.
		if isZeroMask(ins) {
			l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
			return
		}
		l.registerBranch(ins)
		return
	case isCall(name):
		l.call(ins)
		return
	case isBranch(name) && isConditionalBranch(ins.inst) && !isCompareBranch(name):
		l.branch(ins)
		return
	case isRegisterBranch(name):
		l.registerBranch(ins)
		return
	case isVector(name):
		l.vector(ins)
		return
	case isFloat(ins.inst):
		l.float(ins)
		return
	}
	if value, ok := l.rotateOrInsert(ins); ok {
		_ = value
		return
	}
	if _, ok := shiftOpcode(name); ok {
		if value, ok := l.shift(ins); ok {
			_ = value
			return
		}
	}
	if value, ok := l.branchOnCount(ins); ok {
		_ = value
		return
	}
	if ins.size == 6 && ins.encoded[0] == 0xec && (ins.encoded[5] == 0x42 || ins.encoded[5] == 0x46) {
		l.loadHalfwordImmediateOnCondition(ins)
		return
	}
	if value, ok := l.immediateForm(ins); ok {
		_ = value
		return
	}

	// A displacement operand decides: the memory forms read or write the
	// address it describes, and the register forms have none. Testing memory
	// first keeps the base register of mvghi from being read as a destination.
	if base, index, displacement, ok := memoryOperand(args(ins.inst)); ok {
		l.memory(ins, base, index, displacement)
		return
	}
	if value, ok := l.registers(ins); ok {
		_ = value
		return
	}
	if value, ok := l.opaqueRegisterForm(ins); ok {
		_ = value
		return
	}
	l.unsupported(ins)
}

// loadHalfwordImmediateOnCondition lowers LOCHI (0xEC..42) and LOCGHI (0xEC..46),
// including extended condition mnemonics such as lochih, lochie, and locghine.
func (l *lifter) loadHalfwordImmediateOnCondition(ins instruction) {
	r1 := ins.encoded[1] >> 4
	m3 := ins.encoded[1] & 0x0f
	imm16 := int64(int16(uint16(ins.encoded[2])<<8 | uint16(ins.encoded[3])))
	is64 := ins.encoded[5] == 0x46
	dst := fmt.Sprintf("r%d", r1)
	cname := conditionName(fmt.Sprintf("%d", m3))
	if is64 {
		immVal := l.constant(ins.address, uint64(imm16), 64)
		if cname == "" {
			l.writeRegister(ins.address, dst, 64, immVal)
			return
		}
		cur := l.readRegister(ins.address, dst, 64)
		cond := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("cond." + cname), l.value(l.readRegister(ins.address, "cc", 2)),
		}, 1, core.EffectReadRegister)
		res := l.operation(ins, core.OpSelect, []core.Operand{l.value(cond), l.value(immVal), l.value(cur)}, 64, core.EffectNone)
		l.writeRegister(ins.address, dst, 64, res)
		return
	}
	cur := l.readRegister(ins.address, dst, 64)
	imm32 := l.constant(ins.address, uint64(uint32(int32(imm16))), 32)
	var low32 core.ValueID
	if cname == "" {
		low32 = imm32
	} else {
		cur32 := l.operation(ins, core.OpTruncate, []core.Operand{l.value(cur)}, 32, core.EffectNone)
		cond := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("cond." + cname), l.value(l.readRegister(ins.address, "cc", 2)),
		}, 1, core.EffectReadRegister)
		low32 = l.operation(ins, core.OpSelect, []core.Operand{l.value(cond), l.value(imm32), l.value(cur32)}, 32, core.EffectNone)
	}
	kept := l.operation(ins, core.OpAnd, []core.Operand{l.value(cur), l.value(l.constant(ins.address, 0xffffffff00000000, 64))}, 64, core.EffectNone)
	res := l.operation(ins, core.OpOr, []core.Operand{l.value(kept), l.value(l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(low32)}, 64, core.EffectNone))}, 64, core.EffectNone)
	l.writeRegister(ins.address, dst, 64, res)
}

// --- emission helpers -------------------------------------------------------

func (l *lifter) emit(kind core.Opcode, operands []core.Operand, results []core.Value, targets []core.BlockID, effects core.Effect, address uint64) {
	size := uint32(0)
	if address == l.currentAddress {
		size = l.currentSize
	}
	l.instructions = append(l.instructions, core.Instruction{
		Kind:     kind,
		Operands: operands,
		Results:  results,
		Targets:  targets,
		Effects:  effects,
		Address:  address,
		Size:     size,
	})
}

func (l *lifter) newValue(kind core.TypeKind, bits uint16) core.Value {
	if bits == 0 {
		bits = addressBits
	}
	l.nextValue++
	value := core.Value{ID: l.nextValue, Type: core.ValueType{Kind: kind, Bits: bits}}
	l.values[value.ID] = value.Type
	return value
}

func (l *lifter) value(id core.ValueID) core.Operand {
	typ, ok := l.values[id]
	if !ok {
		typ = core.ValueType{Kind: core.TypeInteger, Bits: addressBits}
	}
	return core.Operand{Kind: core.OperandValue, Type: typ, Value: id}
}

func (l *lifter) operation(ins instruction, kind core.Opcode, operands []core.Operand, bits uint16, effects core.Effect) core.ValueID {
	result := l.newValue(core.TypeInteger, bits)
	l.emit(kind, operands, []core.Value{result}, nil, effects, ins.address)
	return result.ID
}

func (l *lifter) constant(address uint64, value uint64, bits uint16) core.ValueID {
	if bits == 0 {
		bits = addressBits
	}
	result := l.newValue(core.TypeInteger, bits)
	l.emit(core.OpConstant, []core.Operand{{
		Kind:    core.OperandConstant,
		Type:    result.Type,
		Literal: literal(value, bits),
	}}, []core.Value{result}, nil, core.EffectNone, address)
	return result.ID
}

func (l *lifter) pointerConstant(address, value uint64) core.ValueID {
	result := l.newValue(core.TypePointer, addressBits)
	l.emit(core.OpConstant, []core.Operand{{
		Kind:    core.OperandConstant,
		Type:    result.Type,
		Literal: literal(value, addressBits),
	}}, []core.Value{result}, nil, core.EffectNone, address)
	return result.ID
}

func (l *lifter) readRegister(address uint64, name string, bits uint16) core.ValueID {
	result := l.newValue(core.TypeInteger, bits)
	l.emit(core.OpReadRegister, []core.Operand{registerOperand(name, bits)}, []core.Value{result}, nil, core.EffectReadRegister, address)
	return result.ID
}

func (l *lifter) writeRegister(address uint64, name string, bits uint16, value core.ValueID) {
	l.emit(core.OpWriteRegister, []core.Operand{registerOperand(name, bits), l.value(value)}, nil, nil, core.EffectWriteRegister, address)
}

func (l *lifter) loadValue(address uint64, pointer core.ValueID, bits uint16) core.ValueID {
	result := l.newValue(core.TypeInteger, bits)
	l.emit(core.OpLoad, []core.Operand{l.value(pointer)}, []core.Value{result}, nil, core.EffectReadMemory, address)
	return result.ID
}

func (l *lifter) storeValue(address uint64, pointer, value core.ValueID) {
	l.emit(core.OpStore, []core.Operand{l.value(pointer), l.value(value)}, nil, nil, core.EffectWriteMemory, address)
}

func registerOperand(name string, bits uint16) core.Operand {
	return core.Operand{Kind: core.OperandRegister, Type: core.ValueType{Kind: core.TypeInteger, Bits: bits}, Name: name}
}

func literal(value uint64, bits uint16) []byte {
	size := int(bits / 8)
	if size == 0 {
		size = 1
	}
	if size > 8 {
		size = 8
	}
	result := make([]byte, size)
	for index := range result {
		result[index] = byte(value >> (8 * index))
	}
	return result
}

func (l *lifter) pointerFrom(address uint64, value core.ValueID) core.ValueID {
	if l.values[value].Kind == core.TypePointer {
		return value
	}
	result := l.newValue(core.TypePointer, addressBits)
	l.emit(core.OpCopy, []core.Operand{l.value(value)}, []core.Value{result}, nil, core.EffectNone, address)
	return result.ID
}

func (l *lifter) addAddress(ins instruction, left, right core.ValueID) core.ValueID {
	result := l.newValue(core.TypePointer, addressBits)
	l.emit(core.OpAdd, []core.Operand{l.value(left), l.value(right)}, []core.Value{result}, nil, core.EffectNone, ins.address)
	return result.ID
}

// addressFromBase builds the effective address of one memory operand.
func (l *lifter) addressFromBase(ins instruction, base, index string, displacement int64) core.ValueID {
	var address core.ValueID
	if base == "" || base == "zero" {
		address = l.pointerConstant(ins.address, uint64(displacement))
	} else {
		address = l.pointerFrom(ins.address, l.readRegister(ins.address, base, addressBits))
		if displacement != 0 {
			kind := core.OpAdd
			amount := uint64(displacement)
			if displacement < 0 {
				kind = core.OpSub
				amount = uint64(-displacement)
			}
			offset := l.constant(ins.address, amount, addressBits)
			address = l.operation(ins, kind, []core.Operand{l.value(address), l.value(offset)}, addressBits, core.EffectNone)
		}
	}
	if index != "" {
		indexValue := l.readRegister(ins.address, index, addressBits)
		address = l.addAddress(ins, address, indexValue)
	}
	return address
}

// unsupported keeps one instruction in the IR as an intrinsic with its raw
// operands, then reports it once.
func (l *lifter) unsupported(ins instruction) {
	operands := []core.Operand{symbolOperand("s390x." + nameOf(ins.inst.Op))}
	for _, arg := range args(ins.inst) {
		if operand, ok := l.rawOperand(ins, arg); ok {
			operands = append(operands, operand)
		}
	}
	l.emit(core.OpIntrinsic, operands, nil, nil, core.EffectUnknown, ins.address)
	l.diagnostics.add("unsupported-instruction",
		fmt.Sprintf("unsupported s390x instruction %s at 0x%x", nameOf(ins.inst.Op), ins.address))
}

// rawOperand converts one library argument into a LowIR operand.
func (l *lifter) rawOperand(ins instruction, arg s390xasm.Arg) (core.Operand, bool) {
	switch value := arg.(type) {
	case s390xasm.Reg:
		name, bits, ok := registerName(value)
		if !ok {
			return core.Operand{}, false
		}
		return l.value(l.readRegister(ins.address, name, bits)), true
	case s390xasm.VReg:
		name, bits, ok := vectorRegisterName(value)
		if !ok {
			return core.Operand{}, false
		}
		return l.value(l.readRegister(ins.address, name, bits)), true
	case s390xasm.Sign8:
		return l.value(l.constant(ins.address, uint64(int64(int8(value))), addressBits)), true
	case s390xasm.Sign16:
		return l.value(l.constant(ins.address, uint64(int64(int16(value))), addressBits)), true
	case s390xasm.Sign32:
		return l.value(l.constant(ins.address, uint64(int64(int32(value))), addressBits)), true
	case s390xasm.Imm:
		return l.value(l.constant(ins.address, uint64(uint32(value)), addressBits)), true
	default:
		return core.Operand{}, false
	}
}

// controlTransfer reports whether an opcode ends a basic block.
func controlTransfer(kind core.Opcode) bool {
	switch kind {
	case core.OpJump, core.OpBranch, core.OpReturn, core.OpTrap:
		return true
	default:
		return false
	}
}

func containsBlock(blocks []core.BlockID, target core.BlockID) bool {
	for _, block := range blocks {
		if block == target {
			return true
		}
	}
	return false
}

// --- control flow -----------------------------------------------------------

// call lifts the branch-and-save forms. R1 is the link register; R2 (or the
// PC-relative immediate for brasl/bras) is the call target.
func (l *lifter) call(ins instruction) {
	target, ok := branchTarget(ins.inst, ins.address, ins.size)
	if !ok {
		// Register branch-and-save (basr/balr/bassm R1, R2): R1 receives the
		// return address and R2 holds the call target. When R2 is R0 no branch
		// occurs — only the return address is captured into R1.
		arguments := args(ins.inst)
		var regs []s390xasm.Reg
		for _, arg := range arguments {
			if register, isRegister := arg.(s390xasm.Reg); isRegister {
				regs = append(regs, register)
			}
		}
		if len(regs) >= 2 {
			linkName, linkBits, linkOK := registerName(regs[0])
			if regs[1] == s390xasm.R0 {
				if linkOK {
					l.writeRegister(ins.address, linkName, linkBits, l.constant(ins.address, ins.address+uint64(ins.size), linkBits))
					return
				}
			}
			if targetName, targetBits, targetOK := registerName(regs[1]); targetOK {
				value := l.pointerFrom(ins.address, l.readRegister(ins.address, targetName, targetBits))
				l.emit(core.OpCall, []core.Operand{l.value(value)}, nil, nil,
					core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
				if linkOK {
					l.writeRegister(ins.address, linkName, linkBits, l.constant(ins.address, ins.address+uint64(ins.size), linkBits))
				}
				return
			}
		} else if len(regs) == 1 {
			if targetName, targetBits, targetOK := registerName(regs[0]); targetOK {
				value := l.pointerFrom(ins.address, l.readRegister(ins.address, targetName, targetBits))
				l.emit(core.OpCall, []core.Operand{l.value(value)}, nil, nil,
					core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
				return
			}
		}
		l.unsupported(ins)
		return
	}
	l.emit(core.OpCall, []core.Operand{pointerOperand(target)}, nil, nil,
		core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
}

// branch lifts a conditional branch. The mask operand selects the condition,
// so the edge stays conditional.
func (l *lifter) branch(ins instruction) {
	if isZeroMask(ins) {
		l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
		return
	}
	target, ok := branchTarget(ins.inst, ins.address, ins.size)
	if !ok {
		// BC M1, D2(X2,B2) branches to a computed address. With mask 15 it is
		// the indirect jump GCC emits for a switch table: b 0(%r5,%r1).
		if base, index, displacement, isMemory := memoryOperand(args(ins.inst)); isMemory && isUnconditionalMask(ins) {
			pointer := l.addressFromBase(ins, base, index, displacement)
			l.emit(core.OpJump, []core.Operand{l.value(pointer)}, nil, nil, core.EffectUnknown, ins.address)
			return
		}
		l.unsupported(ins)
		return
	}
	mask := l.conditionMask(ins)
	if conditionName(mask) == "" {
		// A branch on every condition bit is unconditional; listing the fallthrough
		// as a second successor would invent a test the program never makes.
		if block, ok := l.blockIDs[target]; ok {
			l.emit(core.OpJump, nil, nil, []core.BlockID{block}, core.EffectNone, ins.address)
			return
		}
		// Unconditional jump outside the decoded region (e.g. jg tail call).
		l.emit(core.OpJump, []core.Operand{pointerOperand(target)}, nil, nil, core.EffectUnknown, ins.address)
		return
	}
	conditionValue := l.operation(ins, core.OpIntrinsic, []core.Operand{
		symbolOperand("cond." + conditionName(mask)), l.value(l.readRegister(ins.address, "cc", 2)),
	}, 1, core.EffectReadRegister)
	targets := make([]core.BlockID, 0, 2)
	if block, ok := l.blockIDs[target]; ok {
		targets = append(targets, block)
	}
	next := ins.address + uint64(ins.size)
	if block, ok := l.blockIDs[next]; ok && !containsBlock(targets, block) {
		targets = append(targets, block)
	}
	effects := core.EffectNone
	if len(targets) == 0 {
		effects = core.EffectUnknown
	}
	l.emit(core.OpBranch, []core.Operand{l.value(conditionValue)}, nil, targets, effects, ins.address)
}

// registerBranch lifts br and its conditional form (bcr). The target comes from
// a register; conditional bcr %r14 branches to a synthetic return block so the
// fallthrough path stays intact.
func (l *lifter) registerBranch(ins instruction) {
	if isZeroMask(ins) {
		l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
		return
	}
	arguments := args(ins.inst)
	maskNum := maskOf(ins)
	conditional := maskNum > 0 && maskNum < 15
	targetName := ""
	targetBits := uint16(0)
	for _, arg := range arguments {
		register, ok := arg.(s390xasm.Reg)
		if !ok {
			continue
		}
		name, bits, ok := registerName(register)
		if !ok {
			continue
		}
		targetName, targetBits = name, bits
	}
	if targetName == "" {
		l.unsupported(ins)
		return
	}
	if targetName == "r14" {
		if !conditional {
			// Unconditional br %r14 / bcr 15, %r14 is the function epilogue.
			l.emit(core.OpReturn, nil, nil, nil, core.EffectMayTrap|core.EffectUnknown, ins.address)
			return
		}
		mask := l.conditionMask(ins)
		conditionValue := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("cond." + conditionName(mask)), l.value(l.readRegister(ins.address, "cc", 2)),
		}, 1, core.EffectReadRegister)
		l.nextBlockID++
		retBlockID := l.nextBlockID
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
		l.emit(core.OpBranch, []core.Operand{l.value(conditionValue)}, nil, targets, core.EffectNone, ins.address)
		return
	}
	target := l.pointerFrom(ins.address, l.readRegister(ins.address, targetName, targetBits))
	if conditional {
		mask := l.conditionMask(ins)
		conditionValue := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("cond." + conditionName(mask)), l.value(l.readRegister(ins.address, "cc", 2)),
		}, 1, core.EffectReadRegister)
		var targets []core.BlockID
		next := ins.address + uint64(ins.size)
		if block, ok := l.blockIDs[next]; ok {
			targets = append(targets, block)
		}
		l.emit(core.OpBranch, []core.Operand{l.value(conditionValue), l.value(target)}, nil, targets, core.EffectUnknown, ins.address)
		return
	}
	l.emit(core.OpJump, []core.Operand{l.value(target)}, nil, nil, core.EffectUnknown, ins.address)
}

// maskOf returns the condition mask of one branch, or -1 when it has none.
func maskOf(ins instruction) int {
	for _, arg := range args(ins.inst) {
		if mask, ok := arg.(s390xasm.Mask); ok {
			return int(uint8(mask))
		}
	}
	return -1
}

// isUnconditionalMask reports whether the mask selects every condition.
func isUnconditionalMask(ins instruction) bool {
	return maskOf(ins) == 15
}

// isZeroMask reports whether the mask suppresses the branch.
func isZeroMask(ins instruction) bool {
	return maskOf(ins) == 0
}

// conditionMask renders the mask operand of one branch.
func (l *lifter) conditionMask(ins instruction) string {
	for _, arg := range args(ins.inst) {
		if mask, ok := arg.(s390xasm.Mask); ok {
			return fmt.Sprintf("%d", uint8(mask))
		}
	}
	return "0"
}

// system lifts a system or serialization instruction. A supervisor call is a
// trap; the rest keep their mnemonic.
func (l *lifter) system(ins instruction) {
	name := nameOf(ins.inst.Op)
	switch name {
	case "svc":
		// Linux s390x syscall ABI: svc 0 uses r1 as nr, svc N (N!=0) uses N; r2..r7 = args; r2 = return.
		var nr core.ValueID
		useImm := false
		for _, arg := range args(ins.inst) {
			if imm, ok := arg.(s390xasm.Imm); ok && imm != 0 {
				nr = l.constant(ins.address, uint64(imm), 64)
				useImm = true
				break
			}
		}
		if !useImm {
			nr = l.readRegister(ins.address, "r1", 64)
		}
		a0 := l.readRegister(ins.address, "r2", 64)
		a1 := l.readRegister(ins.address, "r3", 64)
		a2 := l.readRegister(ins.address, "r4", 64)
		a3 := l.readRegister(ins.address, "r5", 64)
		a4 := l.readRegister(ins.address, "r6", 64)
		a5 := l.readRegister(ins.address, "r7", 64)
		ret := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("s390x.svc"),
			l.value(nr), l.value(a0), l.value(a1), l.value(a2),
			l.value(a3), l.value(a4), l.value(a5),
		}, 64, core.EffectCall|core.EffectReadMemory|core.EffectWriteMemory|core.EffectMayTrap|core.EffectUnknown)
		l.writeRegister(ins.address, "r2", 64, ret)
	case "trap2", "trap4":
		l.emit(core.OpTrap, []core.Operand{symbolOperand("s390x." + name)}, nil, nil,
			core.EffectMayTrap|core.EffectUnknown|core.EffectCall, ins.address)
	case "nop", "nopr":
		l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
	default:
		operands := []core.Operand{symbolOperand("s390x." + name)}
		for _, arg := range args(ins.inst) {
			if operand, ok := l.rawOperand(ins, arg); ok {
				operands = append(operands, operand)
			}
		}
		l.emit(core.OpIntrinsic, operands, nil, nil, core.EffectUnknown, ins.address)
	}
}

// float lifts one floating-point instruction as an opaque operation: the FPU
// register file has no data-flow model.
func (l *lifter) float(ins instruction) {
	operands := []core.Operand{symbolOperand("s390x." + nameOf(ins.inst.Op))}
	var results []core.Value
	effects := core.EffectUnknown
	for index, arg := range args(ins.inst) {
		operand, ok := l.rawOperand(ins, arg)
		if !ok {
			continue
		}
		if index == 0 && operand.Kind == core.OperandValue {
			value := l.newValue(core.TypeFloat, 64)
			results = append(results, value)
			operands = append(operands, core.Operand{Kind: core.OperandValue, Type: value.Type, Value: value.ID})
			effects |= core.EffectWriteRegister
			continue
		}
		operands = append(operands, operand)
		effects |= core.EffectReadRegister
	}
	l.emit(core.OpIntrinsic, operands, results, nil, effects, ins.address)
}

// vector lifts one vector instruction as an opaque operation.
func (l *lifter) vector(ins instruction) {
	operands := []core.Operand{symbolOperand("s390x." + nameOf(ins.inst.Op))}
	effects := core.EffectUnknown
	for index, arg := range args(ins.inst) {
		if register, ok := arg.(s390xasm.VReg); ok {
			name, bits, ok := vectorRegisterName(register)
			if !ok {
				continue
			}
			if index == 0 {
				value := l.newValue(core.TypeInteger, bits)
				operands = append(operands, core.Operand{Kind: core.OperandRegister, Type: value.Type, Name: name})
				l.emit(core.OpIntrinsic, operands, []core.Value{value}, nil, effects|core.EffectWriteRegister, ins.address)
				return
			}
			operands = append(operands, core.Operand{
				Kind: core.OperandRegister,
				Type: core.ValueType{Kind: core.TypeInteger, Bits: bits},
				Name: name,
			})
			effects |= core.EffectReadRegister
			continue
		}
		if operand, ok := l.rawOperand(ins, arg); ok {
			operands = append(operands, operand)
		}
	}
	l.emit(core.OpIntrinsic, operands, nil, nil, effects, ins.address)
}

// pointerOperand builds one pointer constant operand.
func pointerOperand(value uint64) core.Operand {
	return core.Operand{
		Kind:    core.OperandConstant,
		Type:    core.ValueType{Kind: core.TypePointer, Bits: 64},
		Literal: literal(value, 64),
	}
}

// --- immediate forms --------------------------------------------------------

// immediateForm lifts the register-and-immediate forms. The z/Architecture
// writes them with an i in the mnemonic: lghi, aghi, clfi, tmll and so on.
func (l *lifter) immediateForm(ins instruction) (core.ValueID, bool) {
	name := nameOf(ins.inst.Op)
	arguments := args(ins.inst)
	if len(arguments) < 2 {
		return 0, false
	}
	destination, bits, ok := firstRegister(arguments)
	if !ok {
		bits = addressBits
	}
	switch name {
	case "stgrl", "strl", "sthrl":
		// PC-relative stores write the register to the PC-relative target address.
		target, ok := pcRelativeTarget(ins.inst, ins.address)
		if !ok || destination == "" {
			return 0, false
		}
		pointer := l.pointerConstant(ins.address, target)
		value := l.readRegister(ins.address, destination, bits)
		switch name {
		case "strl":
			value = l.operation(ins, core.OpTruncate, []core.Operand{l.value(value)}, 32, core.EffectNone)
		case "sthrl":
			value = l.operation(ins, core.OpTruncate, []core.Operand{l.value(value)}, 16, core.EffectNone)
		}
		l.storeValue(ins.address, pointer, value)
		return value, true
	case "lghi", "lhi", "lgfi":
		value, ok := l.immediateValue(ins, arguments, bits)
		if !ok {
			return 0, false
		}
		l.writeRegister(ins.address, destination, bits, value)
		return value, true
	case "llilf", "llilh", "llill", "llihf", "llihh", "llihl":
		raw, ok := immediateRawUnsigned(arguments[1:])
		if !ok {
			return 0, false
		}
		var val uint64
		switch name {
		case "llill":
			val = raw & 0xffff
		case "llilh":
			val = (raw & 0xffff) << 16
		case "llihl":
			val = (raw & 0xffff) << 32
		case "llihh":
			val = (raw & 0xffff) << 48
		case "llilf":
			val = raw & 0xffffffff
		case "llihf":
			val = (raw & 0xffffffff) << 32
		}
		c := l.constant(ins.address, val, bits)
		l.writeRegister(ins.address, destination, bits, c)
		return c, true
	case "iilf", "iihf", "iill", "iilh", "iihl", "iihh":
		raw, ok := immediateRawUnsigned(arguments[1:])
		if !ok {
			return 0, false
		}
		left, ok := l.readRegisterValue(ins, destination, bits)
		if !ok {
			return 0, false
		}
		var keepMask, insertVal uint64
		switch name {
		case "iill":
			keepMask = ^uint64(0xffff)
			insertVal = raw & 0xffff
		case "iilh":
			keepMask = ^(uint64(0xffff) << 16)
			insertVal = (raw & 0xffff) << 16
		case "iihl":
			keepMask = ^(uint64(0xffff) << 32)
			insertVal = (raw & 0xffff) << 32
		case "iihh":
			keepMask = ^(uint64(0xffff) << 48)
			insertVal = (raw & 0xffff) << 48
		case "iilf":
			keepMask = ^uint64(0xffffffff)
			insertVal = raw & 0xffffffff
		case "iihf":
			keepMask = 0xffffffff
			insertVal = (raw & 0xffffffff) << 32
		}
		cleared := l.operation(ins, core.OpAnd, []core.Operand{l.value(left), l.value(l.constant(ins.address, keepMask, bits))}, bits, core.EffectNone)
		res := l.operation(ins, core.OpOr, []core.Operand{l.value(cleared), l.value(l.constant(ins.address, insertVal, bits))}, bits, core.EffectNone)
		l.writeRegister(ins.address, destination, bits, res)
		return res, true
	case "tmll", "tmlh", "tmhl", "tmhh":
		raw, ok := immediateRawUnsigned(arguments[1:])
		if !ok {
			return 0, false
		}
		left, ok := l.readRegisterValue(ins, destination, bits)
		if !ok {
			return 0, false
		}
		var mask uint64
		switch name {
		case "tmll":
			mask = raw & 0xffff
		case "tmlh":
			mask = (raw & 0xffff) << 16
		case "tmhl":
			mask = (raw & 0xffff) << 32
		case "tmhh":
			mask = (raw & 0xffff) << 48
		}
		right := l.constant(ins.address, mask, bits)
		flags := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand(core.FlagsIntrinsicPrefix + "tst"), l.value(left), l.value(right),
		}, 2, core.EffectNone)
		l.writeRegister(ins.address, "cc", 2, flags)
		return flags, true
	case "nill", "nilh", "nihl", "nihh", "nilf", "nihf",
		"oill", "oilh", "oihl", "oihh", "oilf", "oihf",
		"xilf", "xihf":
		raw, ok := immediateRawUnsigned(arguments[1:])
		if !ok {
			return 0, false
		}
		left, ok := l.readRegisterValue(ins, destination, bits)
		if !ok {
			return 0, false
		}
		var imm uint64
		var op core.Opcode
		switch name {
		case "nill":
			op, imm = core.OpAnd, (^uint64(0xffff))|(raw&0xffff)
		case "nilh":
			op, imm = core.OpAnd, (^(uint64(0xffff) << 16))|((raw&0xffff)<<16)
		case "nihl":
			op, imm = core.OpAnd, (^(uint64(0xffff) << 32))|((raw&0xffff)<<32)
		case "nihh":
			op, imm = core.OpAnd, (^(uint64(0xffff) << 48))|((raw&0xffff)<<48)
		case "nilf":
			op, imm = core.OpAnd, (^uint64(0xffffffff))|(raw&0xffffffff)
		case "nihf":
			op, imm = core.OpAnd, 0xffffffff|((raw&0xffffffff)<<32)
		case "oill":
			op, imm = core.OpOr, raw&0xffff
		case "oilh":
			op, imm = core.OpOr, (raw&0xffff)<<16
		case "oihl":
			op, imm = core.OpOr, (raw&0xffff)<<32
		case "oihh":
			op, imm = core.OpOr, (raw&0xffff)<<48
		case "oilf":
			op, imm = core.OpOr, raw&0xffffffff
		case "oihf":
			op, imm = core.OpOr, (raw&0xffffffff)<<32
		case "xilf":
			op, imm = core.OpXor, raw&0xffffffff
		case "xihf":
			op, imm = core.OpXor, (raw&0xffffffff)<<32
		}
		res := l.operation(ins, op, []core.Operand{l.value(left), l.value(l.constant(ins.address, imm, bits))}, bits, core.EffectNone)
		l.writeRegister(ins.address, destination, bits, res)
		return res, true
	case "lgrl", "lgfrl", "llgfrl", "llghrl", "llgcrl", "lgbrl",
		"lrl", "lhrl", "llhrl":
		// PC-relative memory loads: compute PC + 2*RI2 and emit OpLoad.
		target, ok := pcRelativeTarget(ins.inst, ins.address)
		if !ok || destination == "" {
			return 0, false
		}
		pointer := l.pointerConstant(ins.address, target)
		width := uint16(64)
		signed := false
		switch name {
		case "lgfrl", "lrl":
			width = 32
			signed = name == "lgfrl"
		case "llgfrl":
			width = 32
		case "lhrl":
			width = 16
			signed = true
		case "llghrl", "llhrl":
			width = 16
		case "lgbrl":
			width = 8
			signed = true
		case "llgcrl":
			width = 8
		}
		loaded := l.loadValue(ins.address, pointer, width)
		value := loaded
		if width < bits {
			kind := core.OpZeroExtend
			if signed {
				kind = core.OpSignExtend
			}
			value = l.operation(ins, kind, []core.Operand{l.value(loaded)}, bits, core.EffectNone)
		}
		l.writeRegister(ins.address, destination, bits, value)
		return value, true
	case "larl":
		// LARL loads the address of one PC-relative location: the immediate is
		// a halfword count from the instruction address.
		target, ok := pcRelativeTarget(ins.inst, ins.address)
		if !ok {
			return 0, false
		}
		value := l.pointerConstant(ins.address, target)
		l.writeRegister(ins.address, destination, bits, value)
		return value, true
	}
	right, hasImmediate := l.immediateValue(ins, arguments, bits)
	if !hasImmediate {
		return 0, false
	}
	// A compare with an immediate writes only the condition code. Treating it as
	// an ALU operation would overwrite the compared register and leave cond.*
	// without a comparison to resolve against.
	if isCompareRegister(name) {
		left, ok := l.readRegisterValue(ins, destination, bits)
		if !ok {
			return 0, false
		}
		cmpLeft, cmpRight := left, right
		if is32BitCompare(name) && bits == 64 {
			cmpLeft = l.operation(ins, core.OpTruncate, []core.Operand{l.value(left)}, 32, core.EffectNone)
			cmpRight = l.operation(ins, core.OpTruncate, []core.Operand{l.value(right)}, 32, core.EffectNone)
		}
		flagName := compareFlagName(name)
		flags := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand(core.FlagsIntrinsicPrefix + flagName), l.value(cmpLeft), l.value(cmpRight),
		}, 2, core.EffectNone)
		l.writeRegister(ins.address, "cc", 2, flags)
		return flags, true
	}
	kind, ok := immediateOpcode(name)
	if !ok {
		// An mnemonic with no ALU mapping but a register and an immediate is
		// still a well-formed operation: keep it as an intrinsic.
		left, ok := l.readRegisterValue(ins, destination, bits)
		if !ok {
			return 0, false
		}
		result := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("s390x." + name), l.value(left), l.value(right),
		}, bits, core.EffectNone)
		if destination != "" {
			l.writeRegister(ins.address, destination, bits, result)
		}
		return result, true
	}
	// Three-operand distinct immediate forms (ahik, aghik, alhsik, alghsik):
	// R1 = R3 + I2, so the source register is arguments[1], not destination R1.
	srcName := destination
	if len(arguments) >= 3 {
		if reg, isReg := arguments[1].(s390xasm.Reg); isReg {
			if rn, _, rok := registerName(reg); rok {
				srcName = rn
			}
		}
	}
	left, ok := l.readRegisterValue(ins, srcName, bits)
	if !ok {
		return 0, false
	}
	if width, signedAdd := s390xArithImmediateWidth(name); width == 32 && bits == 64 {
		// 32-bit forms operate on bits 32..63 and keep the high word of R1.
		left32 := l.operation(ins, core.OpTruncate, []core.Operand{l.value(left)}, 32, core.EffectNone)
		right32 := l.operation(ins, core.OpTruncate, []core.Operand{l.value(right)}, 32, core.EffectNone)
		sum32 := l.operation(ins, kind, []core.Operand{l.value(left32), l.value(right32)}, 32, core.EffectNone)
		high := left
		if srcName != destination {
			high = l.readRegister(ins.address, destination, bits)
		}
		kept := l.operation(ins, core.OpAnd, []core.Operand{l.value(high), l.value(l.constant(ins.address, 0xffffffff00000000, 64))}, 64, core.EffectNone)
		wide := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(sum32)}, 64, core.EffectNone)
		result := l.operation(ins, core.OpOr, []core.Operand{l.value(kept), l.value(wide)}, 64, core.EffectNone)
		l.writeRegister(ins.address, destination, bits, result)
		if signedAdd {
			l.writeAddFlags(ins, left32, right32, sum32)
		} else if name == "alhsik" {
			// ALHSIK sets CC=0/1 when no unsigned 32-bit carry occurs (left32 <=u sum32).
			flags := l.operation(ins, core.OpIntrinsic, []core.Operand{
				symbolOperand(core.FlagsIntrinsicPrefix + "cmpld"), l.value(left32), l.value(sum32),
			}, 2, core.EffectNone)
			l.writeRegister(ins.address, "cc", 2, flags)
		}
		return result, true
	} else if width == 64 && signedAdd {
		result := l.operation(ins, kind, []core.Operand{l.value(left), l.value(right)}, bits, core.EffectNone)
		l.writeRegister(ins.address, destination, bits, result)
		l.writeAddFlags(ins, left, right, result)
		return result, true
	} else if name == "alghsik" {
		// ALGHSIK sets CC=0/1 when no unsigned carry occurs (left <=u sum for positive imm).
		result := l.operation(ins, kind, []core.Operand{l.value(left), l.value(right)}, bits, core.EffectNone)
		l.writeRegister(ins.address, destination, bits, result)
		flags := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand(core.FlagsIntrinsicPrefix + "cmpld"), l.value(left), l.value(result),
		}, 2, core.EffectNone)
		l.writeRegister(ins.address, "cc", 2, flags)
		return result, true
	}
	result := l.operation(ins, kind, []core.Operand{l.value(left), l.value(right)}, bits, core.EffectNone)
	l.writeRegister(ins.address, destination, bits, result)
	return result, true
}

// s390xArithImmediateWidth returns the operand width of an add-immediate form
// and whether it sets the condition code from a signed sum. The logical forms
// (alfi, slfi) set a carry-based CC, which is not modeled.
func s390xArithImmediateWidth(name string) (uint16, bool) {
	switch name {
	case "ahi", "afi", "ahik":
		return 32, true
	case "alfi", "slfi", "alhsik":
		return 32, false
	case "aghi", "agfi", "aghik":
		return 64, true
	}
	return 0, false
}

// writeAddFlags records CC for a signed add: zero, negative, positive, overflow.
func (l *lifter) writeAddFlags(ins instruction, left, right, sum core.ValueID) {
	flags := l.operation(ins, core.OpIntrinsic, []core.Operand{
		symbolOperand(core.FlagsIntrinsicPrefix + "add"), l.value(left), l.value(right), l.value(sum),
	}, 2, core.EffectNone)
	l.writeRegister(ins.address, "cc", 2, flags)
}

// immediateValue materializes the immediate operand of one instruction.
func (l *lifter) immediateValue(ins instruction, arguments []s390xasm.Arg, bits uint16) (core.ValueID, bool) {
	for _, arg := range arguments[1:] {
		switch value := arg.(type) {
		case s390xasm.Sign8:
			return l.constant(ins.address, uint64(int64(int8(value))), bits), true
		case s390xasm.Sign16:
			return l.constant(ins.address, uint64(int64(int16(value))), bits), true
		case s390xasm.Sign32:
			return l.constant(ins.address, uint64(int64(int32(value))), bits), true
		case s390xasm.Imm:
			switch nameOf(ins.inst.Op) {
			case "msgfi", "msfi", "agfi", "cgfi", "lgfi", "afi", "cfi":
				return l.constant(ins.address, uint64(int64(int32(value))), bits), true
			case "mhi", "mghi", "ahi", "aghi", "lhi", "lghi", "chi", "cghi", "ahik", "aghik":
				return l.constant(ins.address, uint64(int64(int16(value))), bits), true
			}
			return l.constant(ins.address, uint64(uint32(value)), bits), true
		case s390xasm.RegIm16:
			return l.constant(ins.address, 2*uint64(int16(value)), bits), true
		case s390xasm.RegIm32:
			return l.constant(ins.address, 2*uint64(int32(value)), bits), true
		case s390xasm.RegIm12:
			return l.constant(ins.address, 2*uint64(int16(value)), bits), true
		case s390xasm.RegIm24:
			return l.constant(ins.address, 2*uint64(int32(value)), bits), true
		}
	}
	return 0, false
}

// immediateOpcode maps one register-and-immediate mnemonic to a LowIR opcode.
// The table is explicit because the suffix rule cannot separate agrk from ag.
func immediateOpcode(name string) (core.Opcode, bool) {
	switch name {
	case "agrk", "ark", "ahik", "aghik", "alrk", "algrk", "alcr", "alcfr",
		"afi", "agfi", "aghi", "ahi", "aih", "aghl", "ay", "ag", "ah", "a",
		"alfi", "algfi", "alhsik", "alghsik":
		return core.OpAdd, true
	case "sgrk", "srk", "slrk", "slgrk", "sgr", "sg", "sh", "sr", "s",
		"sfi", "sgfi", "slfi", "slgfi", "sgrl":
		return core.OpSub, true
	case "ngrk", "nrk", "ngr", "ng", "nr", "n", "nilf", "nilh", "nill",
		"ni", "niy", "ngrl":
		return core.OpAnd, true
	case "ogrk", "ork", "ogr", "og", "o", "oill", "oilf", "oilh", "oi", "oiy":
		return core.OpOr, true
	case "xgrk", "xrk", "xgr", "xg", "xr", "x", "xilf", "xilh", "xill", "xi", "xiy":
		return core.OpXor, true
	case "msfi", "msgfi", "mhi", "mghi":
		return core.OpMul, true
	}
	return "", false
}

func immediateRawUnsigned(arguments []s390xasm.Arg) (uint64, bool) {
	for _, arg := range arguments {
		switch value := arg.(type) {
		case s390xasm.Imm:
			return uint64(uint32(value)), true
		case s390xasm.Sign8:
			return uint64(uint8(value)), true
		case s390xasm.Sign16:
			return uint64(uint16(value)), true
		case s390xasm.Sign32:
			return uint64(uint32(value)), true
		}
	}
	return 0, false
}

// isCompareBranch reports whether the mnemonic compares two operands and then
// branches: cgij, clgrj, cij and their relatives.
func isCompareBranch(name string) bool {
	base := strings.TrimSuffix(name, "j")
	if base == name {
		return false
	}
	switch base {
	case "ci", "cgi", "cli", "clfi", "clgi", "cgr", "clgr", "cr", "clr",
		"cg", "clg", "c", "cl", "ch", "clh", "chi", "clhi", "cy", "cly":
		return true
	}
	return false
}

// branchOnCount lifts brct/brctg (decrement and branch if non-zero) as well as
// the compare-and-branch forms: cgij, clgrj, cij and their relatives.
func (l *lifter) branchOnCount(ins instruction) (core.ValueID, bool) {
	name := nameOf(ins.inst.Op)
	arguments := args(ins.inst)
	if name == "brct" || name == "brctg" || name == "brcth" {
		if len(arguments) < 2 {
			return 0, false
		}
		target, ok := branchTarget(ins.inst, ins.address, ins.size)
		if !ok {
			return 0, false
		}
		dst, bits, ok := firstRegister(arguments)
		if !ok {
			return 0, false
		}
		cur := l.readRegister(ins.address, dst, bits)
		var cond core.ValueID
		if name == "brct" && bits == 64 {
			lo32 := l.operation(ins, core.OpTruncate, []core.Operand{l.value(cur)}, 32, core.EffectNone)
			dec32 := l.operation(ins, core.OpSub, []core.Operand{l.value(lo32), l.value(l.constant(ins.address, 1, 32))}, 32, core.EffectNone)
			// Write updated low 32 bits (preserving high 32 bits).
			hiMask := l.operation(ins, core.OpAnd, []core.Operand{l.value(cur), l.value(l.constant(ins.address, 0xffffffff00000000, 64))}, 64, core.EffectNone)
			decZext := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(dec32)}, 64, core.EffectNone)
			merged := l.operation(ins, core.OpOr, []core.Operand{l.value(hiMask), l.value(decZext)}, 64, core.EffectNone)
			l.writeRegister(ins.address, dst, bits, merged)
			eq0 := l.operation(ins, core.OpEqual, []core.Operand{l.value(dec32), l.value(l.constant(ins.address, 0, 32))}, 1, core.EffectNone)
			cond = l.operation(ins, core.OpNot, []core.Operand{l.value(eq0)}, 1, core.EffectNone)
		} else {
			dec := l.operation(ins, core.OpSub, []core.Operand{l.value(cur), l.value(l.constant(ins.address, 1, bits))}, bits, core.EffectNone)
			l.writeRegister(ins.address, dst, bits, dec)
			eq0 := l.operation(ins, core.OpEqual, []core.Operand{l.value(dec), l.value(l.constant(ins.address, 0, bits))}, 1, core.EffectNone)
			cond = l.operation(ins, core.OpNot, []core.Operand{l.value(eq0)}, 1, core.EffectNone)
		}
		targets := make([]core.BlockID, 0, 2)
		if block, ok := l.blockIDs[target]; ok {
			targets = append(targets, block)
		}
		next := ins.address + uint64(ins.size)
		if block, ok := l.blockIDs[next]; ok && !containsBlock(targets, block) {
			targets = append(targets, block)
		}
		effects := core.EffectNone
		if len(targets) == 0 {
			effects = core.EffectUnknown
		}
		l.emit(core.OpBranch, []core.Operand{l.value(cond)}, nil, targets, effects, ins.address)
		return cond, true
	}
	if !isCompareBranch(name) {
		return 0, false
	}
	if len(arguments) < 2 {
		return 0, false
	}
	target, ok := branchTarget(ins.inst, ins.address, ins.size)
	if !ok {
		return 0, false
	}
	left, ok := l.sourceValue(ins, arguments[0], addressBits)
	if !ok {
		return 0, false
	}
	// In s390xasm, compare-and-branch arguments can be (R1, R2, M3, RI4) or (R1, I2, M3, RI4)
	// or (R1, M3, I2, RI4); find the first non-mask, non-target operand after arguments[0].
	var right core.ValueID
	rightOK := false
	for _, arg := range arguments[1:] {
		if _, isMask := arg.(s390xasm.Mask); isMask {
			continue
		}
		if _, isRel16 := arg.(s390xasm.RegIm16); isRel16 {
			continue
		}
		if _, isRel32 := arg.(s390xasm.RegIm32); isRel32 {
			continue
		}
		if val, okR := l.sourceValue(ins, arg, addressBits); okR {
			right = val
			rightOK = true
			break
		}
	}
	if !rightOK {
		return 0, false
	}
	baseCmp := strings.TrimSuffix(name, "j")
	if is32BitCompare(baseCmp) && addressBits == 64 {
		left = l.operation(ins, core.OpTruncate, []core.Operand{l.value(left)}, 32, core.EffectNone)
		right = l.operation(ins, core.OpTruncate, []core.Operand{l.value(right)}, 32, core.EffectNone)
	}
	flagName := compareFlagName(baseCmp)
	flags := l.operation(ins, core.OpIntrinsic, []core.Operand{
		symbolOperand(core.FlagsIntrinsicPrefix + flagName), l.value(left), l.value(right),
	}, addressBits, core.EffectNone)
	mask := l.conditionMask(ins)
	conditionValue := l.operation(ins, core.OpIntrinsic, []core.Operand{
		symbolOperand("cond." + conditionName(mask)), l.value(flags),
	}, 1, core.EffectReadRegister)
	targets := make([]core.BlockID, 0, 2)
	if block, ok := l.blockIDs[target]; ok {
		targets = append(targets, block)
	}
	next := ins.address + uint64(ins.size)
	if block, ok := l.blockIDs[next]; ok && !containsBlock(targets, block) {
		targets = append(targets, block)
	}
	effects := core.EffectNone
	if len(targets) == 0 {
		effects = core.EffectUnknown
	}
	l.emit(core.OpBranch, []core.Operand{l.value(conditionValue)}, nil, targets, effects, ins.address)
	return conditionValue, true
}

// opaqueRegisterForm lifts one instruction that carries only register operands
// and has no ALU mapping: the select and insert forms, the compare forms and the
// branch-and-save forms that did not resolve to a target. The destination is the
// first register.
func (l *lifter) opaqueRegisterForm(ins instruction) (core.ValueID, bool) {
	name := nameOf(ins.inst.Op)
	arguments := args(ins.inst)
	registers := make([]string, 0, len(arguments))
	for _, arg := range arguments {
		switch value := arg.(type) {
		case s390xasm.Reg:
			register, _, ok := registerName(value)
			if !ok {
				continue
			}
			registers = append(registers, register)
		}
	}
	if len(registers) == 0 {
		return 0, false
	}
	operands := []core.Operand{symbolOperand("s390x." + name)}
	for index, register := range registers {
		if index == 0 {
			value := l.newValue(core.TypeInteger, addressBits)
			operands = append(operands, core.Operand{Kind: core.OperandRegister, Type: value.Type, Name: register})
			l.emit(core.OpIntrinsic, operands, []core.Value{value}, nil,
				core.EffectReadRegister|core.EffectWriteRegister|core.EffectUnknown, ins.address)
			for _, source := range registers[1:] {
				_ = source
			}
			// The remaining sources are recorded on the same instruction.
			for _, source := range registers[1:] {
				l.instructions[len(l.instructions)-1].Operands = append(
					l.instructions[len(l.instructions)-1].Operands,
					core.Operand{Kind: core.OperandRegister, Type: core.ValueType{Kind: core.TypeInteger, Bits: addressBits}, Name: source})
			}
			return value.ID, true
		}
	}
	return 0, false
}

// conditionName maps one s390x condition mask to a neutral condition code.
// Signed vs unsigned semantics come from the preceding compare intrinsic
// (flags.cmp for signed compares, flags.cmplw/flags.cmpld for logical unsigned compares).
func conditionName(mask string) string {
	switch mask {
	case "14", "15":
		// Every condition bit is set, so the branch never reads the condition code.
		return ""
	case "6", "7":
		return "ne"
	case "8":
		return "e"
	case "2", "3":
		return "g"
	case "4", "5":
		return "l"
	case "10", "11":
		return "ge"
	case "12", "13":
		return "le"
	}
	return mask
}

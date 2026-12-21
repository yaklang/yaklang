package arm64

import (
	"fmt"
	"strings"

	"golang.org/x/arch/arm64/arm64asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

type lifter struct {
	blockIDs       map[uint64]core.BlockID
	relocs         map[uint64]core.Relocation
	diagnostics    *diagnostics
	nextValue      core.ValueID
	values         map[core.ValueID]core.ValueType
	currentAddress uint64
	currentSize    uint32
	hasNEON        bool

	instructions []core.Instruction
}

func liftFunctions(target core.Target, functions []function, blockIDs map[uint64]core.BlockID, relocations []core.Relocation, diagnostics *diagnostics) *core.LowIR {
	var relocs map[uint64]core.Relocation
	if len(relocations) > 0 {
		relocs = make(map[uint64]core.Relocation, len(relocations))
		for _, r := range relocations {
			relocs[r.Address] = r
		}
	}
	ir := &core.LowIR{Target: target, Frame: frame(), Registers: registers(), Canary: core.CanaryModel{Kind: core.CanaryTLS, Register: "tpidr_el0", Offset: 0x28}}
	for index, body := range functions {
		ir.Functions = append(ir.Functions, liftFunction(body, core.FunctionID(index+1), blockIDs, relocs, diagnostics))
	}
	return ir
}

func liftFunction(body function, id core.FunctionID, blockIDs map[uint64]core.BlockID, relocs map[uint64]core.Relocation, diagnostics *diagnostics) core.Function {
	result := core.Function{
		ID:      id,
		Address: body.blocks[0].start,
		Blocks:  make([]core.Block, 0, len(body.blocks)),
	}
	lifter := &lifter{blockIDs: blockIDs, relocs: relocs, diagnostics: diagnostics, values: make(map[core.ValueID]core.ValueType), hasNEON: functionHasNEON(body)}
	for index, current := range body.blocks {
		result.MachineInstructions += len(current.instructions)
		lifter.instructions = make([]core.Instruction, 0, len(current.instructions)*2)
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
	return result
}

func controlTransfer(kind core.Opcode) bool {
	switch kind {
	case core.OpJump, core.OpBranch, core.OpReturn, core.OpTrap:
		return true
	default:
		return false
	}
}

func symbolOperand(name string) core.Operand {
	return core.Operand{Kind: core.OperandSymbol, Name: name}
}

func (l *lifter) lift(ins instruction) {
	l.currentAddress, l.currentSize = ins.address, uint32(ins.size)
	if ins.undefined {
		l.emit(core.OpTrap, []core.Operand{symbolOperand(fmt.Sprintf("arm64.udf%#x", ins.immediate))}, nil, nil, core.EffectMayTrap|core.EffectUnknown, ins.address)
		return
	}
	if ins.pstate {
		// A PSTATE field change is state, not data flow; keep the mnemonic.
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("arm64." + lseSymbol(ins.text)[len("arm64."):])}, nil, nil,
			core.EffectWriteRegister|core.EffectUnknown, ins.address)
		return
	}
	if ins.cssc != nil {
		l.liftCSSC(ins)
		return
	}
	if ins.extVec != nil {
		l.liftExtVec(ins)
		return
	}
	if ins.lse {
		// Model LSE atomics as an atomic intrinsic that reads the memory base
		// and operand register and writes the previous value to the destination
		// register so downstream dataflow keeps the result live.
		l.liftLSE(ins)
		return
	}
	if l.hasVectorOperand(ins) && l.liftNEON(ins) {
		return
	}
	if !l.hasNEON && l.liftScalarFP(ins) {
		return
	}
	switch ins.inst.Op {
	case arm64asm.NOP:
		l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
	case arm64asm.HINT:
		// PACIA1716, BTI and other architectural hints have no data effect.
		l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
	case arm64asm.MOV, arm64asm.MOVZ, arm64asm.MOVN, arm64asm.MOVK:
		l.move(ins)
	case arm64asm.ADD, arm64asm.ADDS, arm64asm.ADC, arm64asm.ADCS:
		l.binary(ins, core.OpAdd, "add")
	case arm64asm.SUB, arm64asm.SUBS, arm64asm.SBC, arm64asm.SBCS:
		l.binary(ins, core.OpSub, "sub")
	case arm64asm.AND, arm64asm.ANDS, arm64asm.BIC, arm64asm.BICS:
		l.binary(ins, core.OpAnd, "and")
	case arm64asm.ORR:
		if l.orrMove(ins) {
			return
		}
		l.binary(ins, core.OpOr, "orr")
	case arm64asm.ORN:
		l.binary(ins, core.OpOr, "orr")
	case arm64asm.EOR, arm64asm.EON:
		l.binary(ins, core.OpXor, "eor")
	case arm64asm.LSL, arm64asm.LSLV:
		l.binary(ins, core.OpShl, "")
	case arm64asm.LSR, arm64asm.LSRV:
		l.binary(ins, core.OpLShr, "")
	case arm64asm.ASR, arm64asm.ASRV:
		l.binary(ins, core.OpAShr, "")
	case arm64asm.MUL, arm64asm.MADD, arm64asm.MSUB:
		l.multiply(ins)
	case arm64asm.UDIV:
		l.binary(ins, core.OpUDiv, "")
	case arm64asm.SDIV:
		l.binary(ins, core.OpSDiv, "")
	case arm64asm.NEG, arm64asm.NEGS:
		l.unary(ins, core.OpNeg, "")
	case arm64asm.MVN:
		l.unary(ins, core.OpNot, "")
	case arm64asm.CMP, arm64asm.CMN, arm64asm.TST:
		l.compare(ins)
	case arm64asm.B, arm64asm.BL:
		l.branchOrCall(ins)
	case arm64asm.BR, arm64asm.BLR:
		l.registerTransfer(ins)
	case arm64asm.RET:
		l.emit(core.OpReturn, nil, nil, nil, core.EffectMayTrap|core.EffectUnknown, ins.address)
	case arm64asm.CBZ, arm64asm.CBNZ, arm64asm.TBZ, arm64asm.TBNZ:
		l.conditionalBranch(ins)
	case arm64asm.LDR, arm64asm.LDRB, arm64asm.LDRH, arm64asm.LDRSW,
		arm64asm.LDUR, arm64asm.LDURB, arm64asm.LDURH,
		arm64asm.LDRSB, arm64asm.LDRSH, arm64asm.LDURSB, arm64asm.LDURSH,
		arm64asm.LDPSW,
		arm64asm.LDAR, arm64asm.LDARB, arm64asm.LDARH,
		arm64asm.LDAXR, arm64asm.LDAXRB, arm64asm.LDAXRH,
		arm64asm.LDP:
		// The acquire forms read memory with an ordering guarantee; the
		// ordering itself is not modeled, the data flow is identical to LDR.
		l.load(ins)
	case arm64asm.STR, arm64asm.STRB, arm64asm.STRH,
		arm64asm.STUR, arm64asm.STURB, arm64asm.STURH,
		arm64asm.STLR, arm64asm.STLRB, arm64asm.STLRH,
		arm64asm.STP:
		l.store(ins)
	case arm64asm.STLXR, arm64asm.STLXRB, arm64asm.STLXRH,
		arm64asm.STXR, arm64asm.STXRB, arm64asm.STXRH:
		// The first operand receives the store outcome (0 on success), the
		// second is the value, the third the address.
		l.exclusiveStore(ins)
	case arm64asm.CLZ, arm64asm.CLS:
		l.reverse(ins)
	case arm64asm.ADR, arm64asm.ADRP:
		l.address(ins)
	case arm64asm.MRS:
		if l.tlsBase(ins) {
			return
		}
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("arm64.mrs")}, nil, nil,
			core.EffectUnknown, ins.address)
	case arm64asm.MSR, arm64asm.SYS, arm64asm.SYSL,
		arm64asm.DC, arm64asm.IC, arm64asm.AT, arm64asm.TLBI:
		// System register access, cache maintenance and TLB maintenance. They
		// change architectural state that is not part of the data flow model.
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("arm64." + lower(ins.inst.Op))}, nil, nil,
			core.EffectUnknown, ins.address)
	case arm64asm.DMB, arm64asm.DSB, arm64asm.ISB, arm64asm.PRFM, arm64asm.CLREX:
		// Ordering, prefetch and hint instructions have no data-flow result.
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("arm64." + lower(ins.inst.Op))}, nil, nil,
			core.EffectUnknown, ins.address)
	case arm64asm.SVC:
		// Linux AArch64 syscall ABI: x8 = syscall nr, x0..x5 = args, x0 = return.
		nr := l.readRegister(ins.address, "x8", 64)
		a0 := l.readRegister(ins.address, "x0", 64)
		a1 := l.readRegister(ins.address, "x1", 64)
		a2 := l.readRegister(ins.address, "x2", 64)
		a3 := l.readRegister(ins.address, "x3", 64)
		a4 := l.readRegister(ins.address, "x4", 64)
		a5 := l.readRegister(ins.address, "x5", 64)
		ret := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("arm64.svc"),
			l.value(nr), l.value(a0), l.value(a1), l.value(a2),
			l.value(a3), l.value(a4), l.value(a5),
		}, 64, core.EffectCall|core.EffectReadMemory|core.EffectWriteMemory|core.EffectMayTrap|core.EffectUnknown)
		l.writeRegister(ins.address, "x0", 64, ret)
	case arm64asm.BRK, arm64asm.HLT:
		l.emit(core.OpTrap, []core.Operand{symbolOperand("arm64." + lower(ins.inst.Op))}, nil, nil, core.EffectMayTrap|core.EffectUnknown, ins.address)
	case arm64asm.SXTW, arm64asm.SXTB, arm64asm.SXTH, arm64asm.UXTB, arm64asm.UXTH:
		l.extend(ins)
	case arm64asm.CSEL, arm64asm.CSINC, arm64asm.CSINV, arm64asm.CSNEG,
		arm64asm.CSET, arm64asm.CSETM, arm64asm.CINC, arm64asm.CINV, arm64asm.CNEG:
		l.conditionalSelect(ins)
	case arm64asm.CCMP, arm64asm.CCMN:
		l.conditionalCompare(ins)
	case arm64asm.SBFIZ, arm64asm.SBFX, arm64asm.UBFIZ, arm64asm.UBFX,
		arm64asm.BFI, arm64asm.BFXIL, arm64asm.SBFM, arm64asm.UBFM, arm64asm.BFM:
		l.bitfield(ins)
	case arm64asm.UMULL, arm64asm.SMULL, arm64asm.UMADDL, arm64asm.SMADDL,
		arm64asm.UMSUBL, arm64asm.SMSUBL, arm64asm.SMULH, arm64asm.UMULH:
		l.longMultiply(ins)
	case arm64asm.REV, arm64asm.REV16, arm64asm.REV32, arm64asm.RBIT:
		l.reverse(ins)
	case arm64asm.ROR, arm64asm.RORV, arm64asm.EXTR:
		l.rotate(ins)
	default:
		if isVectorInstruction(ins.inst) {
			l.vectorOperation(ins)
			return
		}
		l.unsupported(ins)
	}
}

// isVectorInstruction reports whether the mnemonic belongs to the SIMD and
// floating-point space. Those mnemonics start with LD1..LD4, ST1..ST4, or one
// of the FP/vector prefixes, and operate on packed lanes rather than scalars.
func isVectorInstruction(inst arm64asm.Inst) bool {
	name := inst.Op.String()
	if len(name) >= 3 {
		switch name[:3] {
		case "LD1", "LD2", "LD3", "LD4", "ST1", "ST2", "ST3", "ST4":
			return true
		}
	}
	for _, prefix := range []string{"F", "V", "DUP", "INS", "EXT", "TBL", "TBX", "ZIP", "UZP", "TRN", "CM", "ADDV", "SADDL", "UADDL", "SMULL", "UMULL", "MLA", "MLS", "MOVI", "MVNI", "BIF", "BIT", "BSL"} {
		if len(name) >= len(prefix) && name[:len(prefix)] == prefix {
			return true
		}
	}
	return false
}

func (l *lifter) hasVectorOperand(ins instruction) bool {
	for _, arg := range ins.inst.Args {
		if arg == nil {
			break
		}
		if name, _, ok := argRegister(arg); ok && isVectorRegister(name) {
			return true
		}
	}
	return false
}

func lower(op arm64asm.Op) string {
	return strings.ToLower(op.String())
}

// unsupported keeps the instruction in the IR as one intrinsic. The decoder
// recognized it, so dropping it would silently lose the effect. SIMD and
// floating-point instructions are modeled as opaque vector operations instead
// of being reported as unknown scalar instructions.
func (l *lifter) unsupported(ins instruction) {
	if l.hasVectorOperand(ins) {
		l.vectorOperation(ins)
		return
	}
	operands := []core.Operand{symbolOperand("arm64." + lower(ins.inst.Op))}
	for index, arg := range ins.inst.Args {
		if arg == nil {
			break
		}
		if operand, ok := l.rawOperand(ins, index, arg); ok {
			operands = append(operands, operand)
		}
	}
	l.emit(core.OpIntrinsic, operands, nil, nil, core.EffectUnknown, ins.address)
	l.diagnostics.add("unsupported-instruction", fmt.Sprintf("unsupported arm64 instruction %s at 0x%x", ins.inst.Op, ins.address))
}

func (l *lifter) rawOperand(ins instruction, index int, arg arm64asm.Arg) (core.Operand, bool) {
	if name, bits, ok := argRegister(arg); ok {
		return l.value(l.readRegister(ins.address, name, bits)), true
	}
	if value, ok := immediateValue(arg); ok {
		return l.value(l.constant(ins.address, value, 64)), true
	}
	if ptr := l.memoryOperand(ins, arg); ptr != 0 {
		return l.value(ptr), true
	}
	if offset, ok := pcRelative(arg); ok {
		return l.value(l.pointerConstant(ins.address, ins.address+uint64(offset))), true
	}
	return core.Operand{}, false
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
		bits = 64
	}
	l.nextValue++
	value := core.Value{ID: l.nextValue, Type: core.ValueType{Kind: kind, Bits: bits}}
	l.values[value.ID] = value.Type
	return value
}

func (l *lifter) value(id core.ValueID) core.Operand {
	typ, ok := l.values[id]
	if !ok {
		typ = core.ValueType{Kind: core.TypeInteger, Bits: 64}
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
		bits = 64
	}
	result := l.newValue(core.TypeInteger, bits)
	l.emit(core.OpConstant, []core.Operand{{
		Kind:    core.OperandConstant,
		Type:    result.Type,
		Literal: literal(value, bits),
	}}, []core.Value{result}, nil, core.EffectNone, address)
	return result.ID
}

// pointerOperand is a constant target operand, matching the AMD64 parser's
// rendering of direct calls and jumps.
func pointerOperand(value uint64) core.Operand {
	return core.Operand{
		Kind:    core.OperandConstant,
		Type:    core.ValueType{Kind: core.TypePointer, Bits: 64},
		Literal: literal(value, 64),
	}
}

func (l *lifter) pointerConstant(address, value uint64) core.ValueID {
	result := l.newValue(core.TypePointer, 64)
	l.emit(core.OpConstant, []core.Operand{{
		Kind:    core.OperandConstant,
		Type:    result.Type,
		Literal: literal(value, 64),
	}}, []core.Value{result}, nil, core.EffectNone, address)
	return result.ID
}

func (l *lifter) readRegister(address uint64, name string, bits uint16) core.ValueID {
	if isZeroRegister(name) {
		return l.constant(address, 0, bits)
	}
	result := l.newValue(core.TypeInteger, bits)
	l.emit(core.OpReadRegister, []core.Operand{registerOperand(name, bits)}, []core.Value{result}, nil, core.EffectReadRegister, address)
	return result.ID
}

func (l *lifter) writeRegister(address uint64, name string, bits uint16, value core.ValueID) {
	if isZeroRegister(name) {
		// Writes to the zero register are discarded by the hardware.
		return
	}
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
	result := l.newValue(core.TypePointer, 64)
	l.emit(core.OpCopy, []core.Operand{l.value(value)}, []core.Value{result}, nil, core.EffectNone, address)
	return result.ID
}

func (l *lifter) coerce(ins instruction, value core.ValueID, from, to uint16, signed bool) core.ValueID {
	if from == 0 || to == 0 || from == to {
		return value
	}
	if from > to {
		return l.operation(ins, core.OpTruncate, []core.Operand{l.value(value)}, to, core.EffectNone)
	}
	kind := core.OpZeroExtend
	if signed {
		kind = core.OpSignExtend
	}
	return l.operation(ins, kind, []core.Operand{l.value(value)}, to, core.EffectNone)
}

func (l *lifter) extendValue(ins instruction, value core.ValueID, kind extension, shift uint8, destinationBits uint16) (core.ValueID, bool) {
	bits := destinationBits
	if bits == 0 {
		bits = 64
	}
	switch kind {
	case extCopy:
		if shift != 0 {
			count := l.constant(ins.address, uint64(shift), bits)
			value = l.operation(ins, core.OpShl, []core.Operand{l.value(value), l.value(count)}, bits, core.EffectNone)
		}
		return value, true
	case extZero8, extZero16, extZero32:
		srcBits := uint16(8)
		switch kind {
		case extZero16:
			srcBits = 16
		case extZero32:
			srcBits = 32
		}
		narrowed := value
		if curBits := l.values[value].Bits; curBits == 0 || curBits > srcBits {
			narrowed = l.operation(ins, core.OpTruncate, []core.Operand{l.value(value)}, srcBits, core.EffectNone)
		}
		extended := narrowed
		if bits > srcBits {
			extended = l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(narrowed)}, bits, core.EffectNone)
		}
		if shift != 0 {
			count := l.constant(ins.address, uint64(shift), bits)
			extended = l.operation(ins, core.OpShl, []core.Operand{l.value(extended), l.value(count)}, bits, core.EffectNone)
		}
		return extended, true
	case extSign8, extSign16, extSign32:
		srcBits := uint16(8)
		switch kind {
		case extSign16:
			srcBits = 16
		case extSign32:
			srcBits = 32
		}
		narrowed := value
		if curBits := l.values[value].Bits; curBits == 0 || curBits > srcBits {
			narrowed = l.operation(ins, core.OpTruncate, []core.Operand{l.value(value)}, srcBits, core.EffectNone)
		}
		extended := narrowed
		if bits > srcBits {
			extended = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(narrowed)}, bits, core.EffectNone)
		}
		if shift != 0 {
			count := l.constant(ins.address, uint64(shift), bits)
			extended = l.operation(ins, core.OpShl, []core.Operand{l.value(extended), l.value(count)}, bits, core.EffectNone)
		}
		return extended, true
	case extShiftLeft:
		if shift == 0 {
			return value, true
		}
		count := l.constant(ins.address, uint64(shift), bits)
		return l.operation(ins, core.OpShl, []core.Operand{l.value(value), l.value(count)}, bits, core.EffectNone), true
	case extShiftRight:
		if shift == 0 {
			return value, true
		}
		count := l.constant(ins.address, uint64(shift), bits)
		return l.operation(ins, core.OpLShr, []core.Operand{l.value(value), l.value(count)}, bits, core.EffectNone), true
	case extShiftArith:
		if shift == 0 {
			return value, true
		}
		count := l.constant(ins.address, uint64(shift), bits)
		return l.operation(ins, core.OpAShr, []core.Operand{l.value(value), l.value(count)}, bits, core.EffectNone), true
	case extRotate:
		if shift == 0 {
			return value, true
		}
		count := l.constant(ins.address, uint64(shift), bits)
		return l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand("arm64.ror"), l.value(value), l.value(count)}, bits, core.EffectNone), true
	default:
		return 0, false
	}
}

// tpidrEL0 is the system register name golang.org/x/arch prints for the thread
// pointer the stack guard is stored behind.
const tpidrEL0 = "S3_3_C13_C0_2"

// tlsBase lowers a read of the thread pointer the stack guard is stored behind.
// The value becomes the neutral marker the canary pass looks for, so the pass
// never has to know the system register name.
func (l *lifter) tlsBase(ins instruction) bool {
	if len(ins.inst.Args) < 2 {
		return false
	}
	// golang.org/x/arch exposes the system register as an opaque value with a
	// canonical name, so the name is the only way to identify tpidr_el0.
	register, ok := ins.inst.Args[1].(arm64asm.Systemreg)
	if !ok || register.String() != tpidrEL0 {
		return false
	}
	destination, ok := ins.inst.Args[0].(arm64asm.Reg)
	if !ok {
		return false
	}
	name, bits, ok := registerName(destination)
	if !ok {
		return false
	}
	value := l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand(core.TLSBaseIntrinsic)}, bits, core.EffectNone)
	l.writeRegister(ins.address, name, bits, value)
	return true
}

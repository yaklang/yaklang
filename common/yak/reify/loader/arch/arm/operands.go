package arm

import (
	"strings"

	"golang.org/x/arch/arm/armasm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func args(ins instruction) []armasm.Arg {
	result := make([]armasm.Arg, 0, 4)
	for _, arg := range ins.inst.Args {
		if arg == nil {
			break
		}
		result = append(result, arg)
	}
	return result
}

// source reads one operand as a value. Shifted registers and immediates are
// materialized, and a memory operand becomes a load.
func (l *lifter) source(ins instruction, arg armasm.Arg, bits uint16) (core.ValueID, bool) {
	if value, ok := immediateValue(arg); ok {
		return l.constant(ins.address, value, bits), true
	}
	if name, shift, count, countReg, ok := shiftedRegister(arg); ok {
		value := l.readRegister(ins.address, name, 32)
		if countReg != "" {
			cnt := l.readRegister(ins.address, countReg, 32)
			return l.applyShiftDynamic(ins, value, shift, cnt), true
		}
		return l.applyShift(ins, value, shift, count), true
	}
	if offset, ok := pcRelative(arg); ok {
		return l.pointerConstant(ins.address, l.pcValue(ins.address)+uint64(offset)), true
	}
	if base, index, shift, displacement, memory, ok := memoryAddress(arg); ok {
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
		return l.loadValue(ins.address, pointer, bits), true
	}
	return 0, false
}

// applyShift materializes one shift or rotate by an immediate amount.
func (l *lifter) applyShift(ins instruction, value core.ValueID, shift string, count uint64) core.ValueID {
	switch shift {
	case "":
		return value
	case "rrx":
		// Rotate right through carry with an implicit count of one.
		count = 1
	case "ror":
		c := count & 31
		if c == 0 {
			return value
		}
		lo := l.operation(ins, core.OpLShr, []core.Operand{l.value(value), l.value(l.constant(ins.address, c, 32))}, 32, core.EffectNone)
		hi := l.operation(ins, core.OpShl, []core.Operand{l.value(value), l.value(l.constant(ins.address, 32-c, 32))}, 32, core.EffectNone)
		return l.operation(ins, core.OpOr, []core.Operand{l.value(lo), l.value(hi)}, 32, core.EffectNone)
	}
	if count == 0 {
		return value
	}
	if count >= 32 {
		switch shift {
		case "lsl", "lsr":
			return l.constant(ins.address, 0, 32)
		case "asr":
			count = 31
		}
	}
	amount := l.constant(ins.address, count, 32)
	kind := core.OpShl
	switch shift {
	case "lsr":
		kind = core.OpLShr
	case "asr":
		kind = core.OpAShr
	}
	return l.operation(ins, kind, []core.Operand{l.value(value), l.value(amount)}, 32, core.EffectNone)
}

// applyShiftDynamic materializes one register-controlled shift or rotate.
func (l *lifter) applyShiftDynamic(ins instruction, value core.ValueID, shift string, count core.ValueID) core.ValueID {
	switch shift {
	case "":
		return value
	case "ror":
		mask := l.constant(ins.address, 31, 32)
		c := l.operation(ins, core.OpAnd, []core.Operand{l.value(count), l.value(mask)}, 32, core.EffectNone)
		thirtyTwo := l.constant(ins.address, 32, 32)
		inv := l.operation(ins, core.OpSub, []core.Operand{l.value(thirtyTwo), l.value(c)}, 32, core.EffectNone)
		invMasked := l.operation(ins, core.OpAnd, []core.Operand{l.value(inv), l.value(mask)}, 32, core.EffectNone)
		lo := l.operation(ins, core.OpLShr, []core.Operand{l.value(value), l.value(c)}, 32, core.EffectNone)
		hi := l.operation(ins, core.OpShl, []core.Operand{l.value(value), l.value(invMasked)}, 32, core.EffectNone)
		return l.operation(ins, core.OpOr, []core.Operand{l.value(lo), l.value(hi)}, 32, core.EffectNone)
	}
	mask := l.constant(ins.address, 0xff, 32)
	c := l.operation(ins, core.OpAnd, []core.Operand{l.value(count), l.value(mask)}, 32, core.EffectNone)
	kind := core.OpShl
	switch shift {
	case "lsr":
		kind = core.OpLShr
	case "asr":
		kind = core.OpAShr
	}
	return l.operation(ins, kind, []core.Operand{l.value(value), l.value(c)}, 32, core.EffectNone)
}

func (l *lifter) binary(ins instruction) {
	args := args(ins)
	if len(args) < 2 || len(args) > 3 {
		l.unsupported(ins)
		return
	}
	destination, _, ok := argRegister(args[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	base := baseOp(ins.inst.Op)
	var left core.ValueID
	if ins.thumb && len(args) == 3 && (base == armasm.ADD || base == armasm.SUB) {
		if srcName, _, srcOK := argRegister(args[1]); srcOK && srcName == "pc" {
			if _, isImm := immediateValue(args[2]); isImm {
				// Thumb ADR encodes ADD/SUB Rd, PC, #imm and aligns PC to 4 bytes.
				left = l.pointerConstant(ins.address, l.pcValue(ins.address))
			}
		}
	}
	if left == 0 {
		var leftOK bool
		left, leftOK = l.source(ins, args[1], 32)
		if !leftOK {
			l.unsupported(ins)
			return
		}
	}
	var right core.ValueID
	if len(args) == 3 {
		// add rd, rn, #-1 is encoded as #0xffffffff. Keep the sign so pointer
		// arithmetic stays correct when the C runs on a 64-bit host.
		if imm, isImm := immediateValue(args[2]); isImm && imm&0x80000000 != 0 && !setsFlags(ins) &&
			(base == armasm.ADD || base == armasm.SUB) {
			right = l.constant(ins.address, uint64(uint32(-int32(uint32(imm)))), 32)
			kind := core.OpSub
			if base == armasm.SUB {
				kind = core.OpAdd
			}
			result := l.operation(ins, kind, []core.Operand{l.value(left), l.value(right)}, 32, core.EffectNone)
			l.writeResult(ins, destination, 32, result)
			return
		}
		right, ok = l.source(ins, args[2], 32)
		if !ok {
			l.unsupported(ins)
			return
		}
	} else {
		// Two-operand form: the destination is also the first input.
		right = left
		left = l.readRegister(ins.address, destination, 32)
	}
	switch base {
	case armasm.RSB, armasm.RSC:
		// RSB/RSC Rd, Rn, Op2 computes Op2 - Rn.
		left, right = right, left
	case armasm.BIC:
		// BIC Rd, Rn, Op2 computes Rn & ~Op2.
		right = l.operation(ins, core.OpNot, []core.Operand{l.value(right)}, 32, core.EffectNone)
	}
	kind := binaryOpcode(base)
	result := l.operation(ins, kind, []core.Operand{l.value(left), l.value(right)}, 32, core.EffectNone)
	l.writeResult(ins, destination, 32, result)
	if setsFlags(ins) {
		switch base {
		case armasm.SUB, armasm.RSB:
			l.setFlags(ins, "sub", left, right, result)
		case armasm.ADD:
			l.setFlags(ins, "add", left, right, result)
		default:
			l.setFlags(ins, "op", left, right, result)
		}
	}
}

func binaryOpcode(op armasm.Op) core.Opcode {
	switch op {
	case armasm.ADD:
		return core.OpAdd
	case armasm.ADC:
		return core.OpAdd
	case armasm.SUB, armasm.RSB:
		return core.OpSub
	case armasm.SBC, armasm.RSC:
		return core.OpSub
	case armasm.AND, armasm.BIC:
		return core.OpAnd
	case armasm.ORR:
		return core.OpOr
	case armasm.EOR:
		return core.OpXor
	case armasm.SDIV:
		return core.OpSDiv
	case armasm.UDIV:
		return core.OpUDiv
	default:
		return core.OpAdd
	}
}

// setsFlags reports whether the opcode has the S bit set. ARM encodes it in
// bit 20; the Thumb decoder selects the armasm .S opcode instead, because the
// 16-bit forms set flags implicitly outside an IT block and the 32-bit forms
// keep S in bit 4 of the first halfword.
func setsFlags(ins instruction) bool {
	if ins.thumb {
		return strings.Contains(ins.inst.Op.String(), ".S")
	}
	switch baseOp(ins.inst.Op) {
	case armasm.LDR, armasm.LDRB, armasm.LDRH, armasm.LDRSB, armasm.LDRSH, armasm.LDRD,
		armasm.LDM, armasm.LDMDA, armasm.LDMDB, armasm.LDMIB, armasm.POP,
		armasm.STR, armasm.STRB, armasm.STRH, armasm.STRD,
		armasm.STM, armasm.STMDA, armasm.STMDB, armasm.STMIB, armasm.PUSH,
		armasm.MOVW, armasm.MOVT,
		armasm.B, armasm.BL, armasm.BLX, armasm.BX, armasm.NOP:
		return false
	}
	return ins.inst.Enc&(1<<20) != 0
}

func (l *lifter) move(ins instruction) {
	args := args(ins)
	if len(args) != 2 {
		l.unsupported(ins)
		return
	}
	destination, _, ok := argRegister(args[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	value, ok := l.source(ins, args[1], 32)
	if !ok {
		l.unsupported(ins)
		return
	}
	if baseOp(ins.inst.Op) == armasm.MVN {
		value = l.operation(ins, core.OpNot, []core.Operand{l.value(value)}, 32, core.EffectNone)
	}
	if destination == "pc" && baseOp(ins.inst.Op) == armasm.MOV {
		if srcName, _, srcOK := argRegister(args[1]); srcOK && srcName == "lr" {
			l.emit(core.OpReturn, nil, nil, nil, core.EffectMayTrap|core.EffectUnknown, ins.address)
			return
		}
	}
	l.writeResult(ins, destination, 32, value)
	if setsFlags(ins) {
		l.setFlags(ins, "op", value)
	}
}

// moveWide lifts MOVW and MOVT. MOVW fills the low halfword; MOVT keeps the low
// halfword and replaces the high one.
func (l *lifter) moveWide(ins instruction) {
	args := args(ins)
	if len(args) != 2 {
		l.unsupported(ins)
		return
	}
	destination, _, ok := argRegister(args[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	immediate, ok := immediateValue(args[1])
	if !ok {
		l.unsupported(ins)
		return
	}
	if baseOp(ins.inst.Op) == armasm.MOVW {
		l.writeResult(ins, destination, 32, l.constant(ins.address, immediate&0xffff, 32))
		return
	}
	current := l.readRegister(ins.address, destination, 32)
	mask := l.constant(ins.address, 0xffff, 32)
	low := l.operation(ins, core.OpAnd, []core.Operand{l.value(current), l.value(mask)}, 32, core.EffectNone)
	high := l.constant(ins.address, immediate<<16, 32)
	merged := l.operation(ins, core.OpOr, []core.Operand{l.value(low), l.value(high)}, 32, core.EffectNone)
	l.writeResult(ins, destination, 32, merged)
}

func (l *lifter) multiply(ins instruction) {
	args := args(ins)
	if len(args) != 3 && len(args) != 4 {
		l.unsupported(ins)
		return
	}
	destination, _, ok := argRegister(args[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	right, ok := l.source(ins, args[1], 32)
	if !ok {
		l.unsupported(ins)
		return
	}
	left, ok := l.source(ins, args[2], 32)
	if !ok {
		l.unsupported(ins)
		return
	}
	result := l.operation(ins, core.OpMul, []core.Operand{l.value(left), l.value(right)}, 32, core.EffectNone)
	if len(args) == 4 {
		addend, ok := l.source(ins, args[3], 32)
		if !ok {
			l.unsupported(ins)
			return
		}
		if baseOp(ins.inst.Op) == armasm.MLS {
			// MLS Rd, Rn, Rm, Ra computes Ra - Rn * Rm.
			result = l.operation(ins, core.OpSub, []core.Operand{l.value(addend), l.value(result)}, 32, core.EffectNone)
		} else {
			result = l.operation(ins, core.OpAdd, []core.Operand{l.value(result), l.value(addend)}, 32, core.EffectNone)
		}
	}
	l.writeResult(ins, destination, 32, result)
	if setsFlags(ins) {
		l.setFlags(ins, "op", result)
	}
}

func (l *lifter) compare(ins instruction) {
	args := args(ins)
	if len(args) != 2 {
		l.unsupported(ins)
		return
	}
	left, ok := l.source(ins, args[0], 32)
	if !ok {
		l.unsupported(ins)
		return
	}
	right, ok := l.source(ins, args[1], 32)
	if !ok {
		l.unsupported(ins)
		return
	}
	name := "cmp"
	switch baseOp(ins.inst.Op) {
	case armasm.CMN:
		name = "cmn"
	case armasm.TST:
		name = "tst"
	case armasm.TEQ:
		name = "teq"
	}
	l.setFlags(ins, name, left, right)
}

func (l *lifter) shift(ins instruction) {
	args := args(ins)
	// The ARM encoding is a three-operand form (destination, value, count). The
	// Thumb register form writes back to the shifted register and has two.
	if len(args) != 3 && len(args) != 2 {
		l.unsupported(ins)
		return
	}
	destination, _, ok := argRegister(args[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	shiftKind := lower(baseOp(ins.inst.Op).String())
	if len(args) == 2 {
		// Two-operand form (Thumb register shift): destination is shifted by args[1].
		val := l.readRegister(ins.address, destination, 32)
		if imm, isImm := immediateValue(args[1]); isImm {
			result := l.applyShift(ins, val, shiftKind, imm)
			l.writeResult(ins, destination, 32, result)
			if setsFlags(ins) {
				l.setFlags(ins, "op", result)
			}
			return
		}
		cnt, ok := l.source(ins, args[1], 32)
		if !ok {
			l.unsupported(ins)
			return
		}
		result := l.applyShiftDynamic(ins, val, shiftKind, cnt)
		l.writeResult(ins, destination, 32, result)
		if setsFlags(ins) {
			l.setFlags(ins, "op", result)
		}
		return
	}
	value, ok := l.source(ins, args[1], 32)
	if !ok {
		l.unsupported(ins)
		return
	}
	var result core.ValueID
	if imm, isImm := immediateValue(args[2]); isImm {
		result = l.applyShift(ins, value, shiftKind, imm)
	} else {
		count, ok := l.source(ins, args[2], 32)
		if !ok {
			l.unsupported(ins)
			return
		}
		result = l.applyShiftDynamic(ins, value, shiftKind, count)
	}
	l.writeResult(ins, destination, 32, result)
	if setsFlags(ins) {
		l.setFlags(ins, "op", result)
	}
}

// intrinsicValue lifts an operation whose exact data layout is not modeled but
// whose result is a plain value, for example CLZ or REV.
func (l *lifter) intrinsicValue(ins instruction, name string) {
	a := args(ins)
	if len(a) < 2 || len(a) > 4 {
		l.unsupported(ins)
		return
	}
	destination, _, ok := argRegister(a[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	operands := []core.Operand{symbolOperand(name)}
	for _, arg := range a[1:] {
		value, ok := l.source(ins, arg, 32)
		if !ok {
			l.unsupported(ins)
			return
		}
		operands = append(operands, l.value(value))
	}
	result := l.operation(ins, core.OpIntrinsic, operands, 32, core.EffectNone)
	l.writeRegister(ins.address, destination, 32, result)
}

func (l *lifter) setFlags(ins instruction, name string, values ...core.ValueID) {
	operands := make([]core.Operand, 0, len(values)+1)
	operands = append(operands, symbolOperand("flags."+name))
	for _, value := range values {
		operands = append(operands, l.value(value))
	}
	flags := l.operation(ins, core.OpIntrinsic, operands, 32, core.EffectWriteRegister)
	l.writeRegister(ins.address, "cpsr", 32, flags)
}

// extend lifts UXTB, UXTH, SXTB and SXTH.
func (l *lifter) extend(ins instruction) {
	args := args(ins)
	if len(args) != 2 {
		l.unsupported(ins)
		return
	}
	destination, _, ok := argRegister(args[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	value, ok := l.source(ins, args[1], 32)
	if !ok {
		l.unsupported(ins)
		return
	}
	narrowBits := uint16(8)
	kind := core.OpZeroExtend
	switch baseOp(ins.inst.Op) {
	case armasm.UXTH:
		narrowBits = 16
	case armasm.SXTB:
		kind = core.OpSignExtend
	case armasm.SXTH:
		narrowBits = 16
		kind = core.OpSignExtend
	}
	narrow := l.operation(ins, core.OpTruncate, []core.Operand{l.value(value)}, narrowBits, core.EffectNone)
	result := l.operation(ins, kind, []core.Operand{l.value(narrow)}, 32, core.EffectNone)
	l.writeResult(ins, destination, 32, result)
}

// longMultiply lifts UMULL, UMLAL, SMULL and SMLAL. The result is a 64-bit value
// split across RdLo and RdHi; the low half is the low 32 bits and the high half
// is the next 32 bits.
func (l *lifter) longMultiply(ins instruction) {
	args := args(ins)
	if len(args) < 3 || len(args) > 4 {
		l.unsupported(ins)
		return
	}
	lowName, _, ok := argRegister(args[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	highName, _, ok := argRegister(args[1])
	if !ok {
		l.unsupported(ins)
		return
	}
	left, ok := l.source(ins, args[2], 32)
	if !ok {
		l.unsupported(ins)
		return
	}
	right, ok := l.source(ins, args[3], 32)
	if !ok {
		l.unsupported(ins)
		return
	}
	extKind := core.OpZeroExtend
	base := baseOp(ins.inst.Op)
	if base == armasm.SMULL || base == armasm.SMLAL {
		extKind = core.OpSignExtend
	}
	leftWide := l.operation(ins, extKind, []core.Operand{l.value(left)}, 64, core.EffectNone)
	rightWide := l.operation(ins, extKind, []core.Operand{l.value(right)}, 64, core.EffectNone)
	product := l.operation(ins, core.OpMul, []core.Operand{l.value(leftWide), l.value(rightWide)}, 64, core.EffectNone)
	if base == armasm.UMLAL || base == armasm.SMLAL {
		low := l.readRegister(ins.address, lowName, 32)
		high := l.readRegister(ins.address, highName, 32)
		highZext := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(high)}, 64, core.EffectNone)
		highWide := l.operation(ins, core.OpShl, []core.Operand{l.value(highZext), l.value(l.constant(ins.address, 32, 64))}, 64, core.EffectNone)
		lowWide := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(low)}, 64, core.EffectNone)
		accumulator := l.operation(ins, core.OpOr, []core.Operand{l.value(highWide), l.value(lowWide)}, 64, core.EffectNone)
		product = l.operation(ins, core.OpAdd, []core.Operand{l.value(product), l.value(accumulator)}, 64, core.EffectNone)
	}
	l.writeRegister(ins.address, lowName, 32, l.operation(ins, core.OpTruncate, []core.Operand{l.value(product)}, 32, core.EffectNone))
	shifted := l.operation(ins, core.OpLShr, []core.Operand{l.value(product), l.value(l.constant(ins.address, 32, 64))}, 64, core.EffectNone)
	l.writeRegister(ins.address, highName, 32, l.operation(ins, core.OpTruncate, []core.Operand{l.value(shifted)}, 32, core.EffectNone))
}

// bitfield lifts UBFX, SBFX, BFC and BFI as exact intrinsics: the field
// position and width stay visible instead of collapsing into shifts.
func (l *lifter) bitfield(ins instruction) {
	args := args(ins)
	if len(args) < 3 || len(args) > 4 {
		l.unsupported(ins)
		return
	}
	destination, _, ok := argRegister(args[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	var operands []core.Operand
	operands = append(operands, symbolOperand("arm."+lower(baseOp(ins.inst.Op).String())))
	if len(args) == 3 {
		operands = append(operands, l.value(l.readRegister(ins.address, destination, 32)))
	} else {
		source, ok := l.source(ins, args[1], 32)
		if !ok {
			l.unsupported(ins)
			return
		}
		operands = append(operands, l.value(source))
	}
	position, ok := immediateValue(args[len(args)-2])
	if !ok {
		l.unsupported(ins)
		return
	}
	width, ok := immediateValue(args[len(args)-1])
	if !ok {
		l.unsupported(ins)
		return
	}
	if position > 31 || width == 0 || position+width > 32 {
		result := l.operation(ins, core.OpIntrinsic, append(operands,
			l.value(l.constant(ins.address, position, 8)),
			l.value(l.constant(ins.address, width, 8)),
		), 32, core.EffectNone)
		l.writeRegister(ins.address, destination, 32, result)
		return
	}
	// Lower the bitfield forms to exact shifts and masks.
	mask := uint64(1)<<width - 1
	konst := func(v uint64) core.Operand { return l.value(l.constant(ins.address, v&0xffffffff, 32)) }
	op := func(kind core.Opcode, a core.ValueID, b core.Operand) core.ValueID {
		return l.operation(ins, kind, []core.Operand{l.value(a), b}, 32, core.EffectNone)
	}
	source := operands[1].Value
	var result core.ValueID
	switch baseOp(ins.inst.Op) {
	case armasm.UBFX:
		result = op(core.OpAnd, op(core.OpLShr, source, konst(position)), konst(mask))
	case armasm.SBFX:
		up := op(core.OpShl, source, konst(32-position-width))
		result = op(core.OpAShr, up, konst(32-width))
	case armasm.BFC:
		result = op(core.OpAnd, source, konst(^(mask << position)))
	default: // BFI
		current := l.readRegister(ins.address, destination, 32)
		cleared := op(core.OpAnd, current, konst(^(mask << position)))
		field := op(core.OpShl, op(core.OpAnd, source, konst(mask)), konst(position))
		result = l.operation(ins, core.OpOr, []core.Operand{l.value(cleared), l.value(field)}, 32, core.EffectNone)
	}
	l.writeResult(ins, destination, 32, result)
}

// coprocessor lifts VFP, NEON and coprocessor instructions. The register file is
// separate from the general registers, so the operation stays one intrinsic
// with the raw operands instead of an invented data flow.
func (l *lifter) coprocessor(ins instruction) {
	operands := []core.Operand{symbolOperand("arm." + lower(baseOp(ins.inst.Op).String()))}
	for index, arg := range ins.inst.Args {
		if arg == nil {
			break
		}
		if name, bits, ok := argRegister(arg); ok {
			operands = append(operands, registerOperand(name, bits))
			continue
		}
		if operand, ok := l.rawOperand(ins, index, arg); ok {
			operands = append(operands, operand)
		}
	}
	l.emit(core.OpIntrinsic, operands, nil, nil, core.EffectReadRegister|core.EffectWriteRegister|core.EffectUnknown, ins.address)
}

// saturate lifts SSAT and USAT, which clamp a shifted value into a bit range.
func (l *lifter) saturate(ins instruction) {
	args := args(ins)
	if len(args) != 3 && len(args) != 4 {
		l.unsupported(ins)
		return
	}
	destination, _, ok := argRegister(args[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	width, ok := immediateValue(args[1])
	if !ok {
		l.unsupported(ins)
		return
	}
	value, ok := l.source(ins, args[2], 32)
	if !ok {
		l.unsupported(ins)
		return
	}
	operands := []core.Operand{
		symbolOperand("arm." + lower(baseOp(ins.inst.Op).String())),
		l.value(value),
		l.value(l.constant(ins.address, width, 8)),
	}
	result := l.operation(ins, core.OpIntrinsic, operands, 32, core.EffectNone)
	l.writeRegister(ins.address, destination, 32, result)
}

// multiplyLongSigned lifts the halfword and dual signed multiply-accumulate
// forms. The lane layout differs per mnemonic, so the operation keeps its name.
func (l *lifter) multiplyLongSigned(ins instruction) {
	arguments := args(ins)
	if len(arguments) < 3 || len(arguments) > 4 {
		l.unsupported(ins)
		return
	}
	op := baseOp(ins.inst.Op)
	switch op {
	case armasm.SMMUL, armasm.SMMUL_R, armasm.SMMLA, armasm.SMMLA_R, armasm.SMMLS, armasm.SMMLS_R:
		dst, dstBits, ok := argRegister(arguments[0])
		if !ok {
			l.unsupported(ins)
			return
		}
		rn, ok := l.source(ins, arguments[1], 32)
		if !ok {
			l.unsupported(ins)
			return
		}
		rm, ok := l.source(ins, arguments[2], 32)
		if !ok {
			l.unsupported(ins)
			return
		}
		rn64 := l.operation(ins, core.OpSignExtend, []core.Operand{l.value(rn)}, 64, core.EffectNone)
		rm64 := l.operation(ins, core.OpSignExtend, []core.Operand{l.value(rm)}, 64, core.EffectNone)
		prod := l.operation(ins, core.OpMul, []core.Operand{l.value(rn64), l.value(rm64)}, 64, core.EffectNone)
		acc := prod
		if op == armasm.SMMLA || op == armasm.SMMLA_R || op == armasm.SMMLS || op == armasm.SMMLS_R {
			if len(arguments) != 4 {
				l.unsupported(ins)
				return
			}
			ra, ok := l.source(ins, arguments[3], 32)
			if !ok {
				l.unsupported(ins)
				return
			}
			ra64 := l.operation(ins, core.OpSignExtend, []core.Operand{l.value(ra)}, 64, core.EffectNone)
			raShifted := l.operation(ins, core.OpShl, []core.Operand{l.value(ra64), l.value(l.constant(ins.address, 32, 64))}, 64, core.EffectNone)
			if op == armasm.SMMLA || op == armasm.SMMLA_R {
				acc = l.operation(ins, core.OpAdd, []core.Operand{l.value(raShifted), l.value(prod)}, 64, core.EffectNone)
			} else {
				acc = l.operation(ins, core.OpSub, []core.Operand{l.value(raShifted), l.value(prod)}, 64, core.EffectNone)
			}
		}
		if op == armasm.SMMUL_R || op == armasm.SMMLA_R || op == armasm.SMMLS_R {
			acc = l.operation(ins, core.OpAdd, []core.Operand{l.value(acc), l.value(l.constant(ins.address, 0x80000000, 64))}, 64, core.EffectNone)
		}
		hi := l.operation(ins, core.OpLShr, []core.Operand{l.value(acc), l.value(l.constant(ins.address, 32, 64))}, 64, core.EffectNone)
		res := l.operation(ins, core.OpTruncate, []core.Operand{l.value(hi)}, 32, core.EffectNone)
		if dstBits == 0 {
			dstBits = 32
		}
		l.writeRegister(ins.address, dst, dstBits, res)
		return
	}
	operation := []core.Operand{symbolOperand("arm." + lower(op.String()))}
	effects := core.EffectNone
	for index, arg := range arguments {
		if index == 0 {
			name, bits, ok := argRegister(arg)
			if !ok {
				l.unsupported(ins)
				return
			}
			value := l.newValue(core.TypeInteger, bits)
			operation = append(operation, core.Operand{Kind: core.OperandRegister, Type: value.Type, Name: name})
			effects |= core.EffectWriteRegister
			l.emit(core.OpIntrinsic, operation, []core.Value{value}, nil, effects|core.EffectReadRegister|core.EffectUnknown, ins.address)
			continue
		}
		value, ok := l.source(ins, arg, 32)
		if !ok {
			l.unsupported(ins)
			return
		}
		operation = append(operation, l.value(value))
	}
}

// statusRegister lifts MRS and MSR, which move the CPSR or an SPSR.
func (l *lifter) statusRegister(ins instruction) {
	arguments := args(ins)
	if len(arguments) != 2 {
		l.unsupported(ins)
		return
	}
	if baseOp(ins.inst.Op) == armasm.MRS {
		destination, bits, destinationOK := argRegister(arguments[0])
		if !destinationOK {
			l.unsupported(ins)
			return
		}
		if source, sourceBits, sourceOK := argRegister(arguments[1]); sourceOK {
			value := l.readRegister(ins.address, source, sourceBits)
			l.writeRegister(ins.address, destination, bits, value)
			return
		}
		value := l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand("arm.mrs")}, bits, core.EffectReadRegister|core.EffectUnknown)
		l.writeRegister(ins.address, destination, bits, value)
		return
	}
	// MSR accepts either a register or an immediate source, and its destination
	// may be a masked PSR descriptor (e.g. APSR_nzcvq / CPSR_cxsf).
	var src core.ValueID
	if source, sourceBits, sourceOK := argRegister(arguments[1]); sourceOK {
		src = l.readRegister(ins.address, source, sourceBits)
	} else if immVal, immOK := immediateValue(arguments[1]); immOK {
		src = l.constant(ins.address, immVal, 32)
	} else {
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("arm.msr")}, nil, nil, core.EffectWriteRegister|core.EffectUnknown, ins.address)
		return
	}
	if destination, bits, destinationOK := argRegister(arguments[0]); destinationOK {
		l.writeRegister(ins.address, destination, bits, src)
		return
	}
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("arm.msr"), l.value(src)}, nil, nil, core.EffectWriteRegister|core.EffectUnknown, ins.address)
}

// exclusiveStore lifts STREX, STREXB, STREXH and STREXD. The first operand
// receives the monitor outcome, the following one or two registers hold the
// value, and the last operand is the address.
func (l *lifter) exclusiveStore(ins instruction) {
	arguments := args(ins)
	if len(arguments) < 3 {
		l.unsupported(ins)
		return
	}
	statusName, statusBits, ok := argRegister(arguments[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	memoryIndex := len(arguments) - 1
	pointer, ok := l.memoryOperand(ins, arguments[memoryIndex])
	if !ok {
		l.unsupported(ins)
		return
	}
	width := uint16(32)
	valueCount := memoryIndex - 1
	if valueCount > 1 {
		width = 32
	}
	offsetValue := uint64(0)
	for index := 1; index < memoryIndex; index++ {
		value, ok := l.source(ins, arguments[index], width)
		if !ok {
			l.unsupported(ins)
			return
		}
		target := pointer
		if offsetValue != 0 {
			offset := l.constant(ins.address, offsetValue, 32)
			target = l.addAddress(ins, pointer, offset)
		}
		l.storeValue(ins.address, target, value)
		offsetValue += 4
	}
	outcome := l.operation(ins, core.OpIntrinsic, []core.Operand{
		symbolOperand("arm.exclusive.monitor"),
	}, statusBits, core.EffectAtomic|core.EffectUnknown)
	l.writeRegister(ins.address, statusName, statusBits, outcome)
	l.postUpdate(ins, arguments[memoryIndex])
}

// addAddress is defined in lift.go; this indirection keeps the helper local.

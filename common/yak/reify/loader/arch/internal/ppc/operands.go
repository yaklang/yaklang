package ppc

import (
	"fmt"
	"strings"

	"golang.org/x/arch/ppc64/ppc64asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// readOperand reads one register or immediate operand as a value.
func (l *lifter) readOperand(ins instruction, arg ppc64asm.Arg) (core.ValueID, bool) {
	if reg, ok := arg.(ppc64asm.Reg); ok {
		name, _, ok := registerName(reg)
		if !ok {
			return 0, false
		}
		if isFloatRegister(name) || isVectorRegister(name) {
			return 0, false
		}
		return l.readRegister(ins.address, name, l.profile.Bits), true
	}
	if value, ok := signedImmediate(arg); ok {
		return l.constant(ins.address, uint64(value), l.profile.Bits), true
	}
	return 0, false
}

// arithmetic lifts the integer ALU instructions. The destination is the first
// register operand; the inputs follow.
func (l *lifter) arithmetic(ins instruction) (core.ValueID, bool) {
	name := normalize(opName(ins.inst.Op))
	arguments := args(ins)
	bits := l.profile.Bits

	switch name {
	case "li", "lis", "mr":
		if len(arguments) < 2 {
			return 0, false
		}
		destination, ok := l.destinationName(arguments[0])
		if !ok {
			return 0, false
		}
		value, ok := l.readOperand(ins, arguments[1])
		if !ok {
			return 0, false
		}
		if name == "lis" {
			value = l.operation(ins, core.OpShl, []core.Operand{l.value(value), l.value(l.constant(ins.address, 16, bits))}, bits, core.EffectNone)
		}
		l.writeRegister(ins.address, destination, bits, value)
		return value, true
	case "nop":
		l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
		return 0, true
	case "cmpwi", "cmpdi", "cmplwi", "cmpldi", "cmpw", "cmpd", "cmplw", "cmpld":
		return l.compare(ins, name)
	case "extsb", "extsh", "extsw", "extswsli", "cntlzw", "cntlzd", "cnttzd", "popcntd", "popcntw":
		return l.unary(ins, name)
	case "mfspr", "mtspr", "mfcr", "mtcrf", "mfctr", "mtctr", "mflr", "mtlr", "mfxer", "mtxer":
		return l.specialRegister(ins, name)
	case "rlwinm", "rlwimi", "rldicl", "rldicr", "rldic", "rldimi", "rlwnm", "rldcl", "rldcr":
		return l.rotateMask(ins, name)
	case "isel":
		return l.selectInstruction(ins)
	case "mcrf":
		if len(arguments) != 2 {
			return 0, false
		}
		dstCR, ok1 := arguments[0].(ppc64asm.CondReg)
		srcCR, ok2 := arguments[1].(ppc64asm.CondReg)
		if !ok1 || !ok2 {
			return 0, false
		}
		dstName := "cr" + conditionIndex(dstCR)
		srcName := "cr" + conditionIndex(srcCR)
		var val core.ValueID
		if srcName == "cr0" && l.hasFlagsValue {
			val = l.flagsValue
		} else {
			val = l.readRegister(ins.address, srcName, 32)
		}
		l.writeRegister(ins.address, dstName, 32, val)
		if dstName == "cr0" {
			l.flagsValue = val
			l.hasFlagsValue = true
		}
		return val, true
	case "addze", "addme", "subfze", "subfme":
		if len(arguments) < 2 {
			return 0, false
		}
		destination, ok := l.destinationName(arguments[0])
		if !ok {
			return 0, false
		}
		left, ok := l.readOperand(ins, arguments[1])
		if !ok {
			return 0, false
		}
		ca := l.readRegister(ins.address, "xer_ca", bits)
		var result core.ValueID
		switch name {
		case "addze":
			result = l.operation(ins, core.OpAdd, []core.Operand{l.value(left), l.value(ca)}, bits, core.EffectNone)
		case "addme":
			negOne := l.constant(ins.address, ^uint64(0), bits)
			tmp := l.operation(ins, core.OpAdd, []core.Operand{l.value(left), l.value(negOne)}, bits, core.EffectNone)
			result = l.operation(ins, core.OpAdd, []core.Operand{l.value(tmp), l.value(ca)}, bits, core.EffectNone)
		case "subfze":
			notLeft := l.operation(ins, core.OpNot, []core.Operand{l.value(left)}, bits, core.EffectNone)
			result = l.operation(ins, core.OpAdd, []core.Operand{l.value(notLeft), l.value(ca)}, bits, core.EffectNone)
		case "subfme":
			notLeft := l.operation(ins, core.OpNot, []core.Operand{l.value(left)}, bits, core.EffectNone)
			negOne := l.constant(ins.address, ^uint64(0), bits)
			tmp := l.operation(ins, core.OpAdd, []core.Operand{l.value(notLeft), l.value(negOne)}, bits, core.EffectNone)
			result = l.operation(ins, core.OpAdd, []core.Operand{l.value(tmp), l.value(ca)}, bits, core.EffectNone)
		}
		l.writeRegister(ins.address, destination, bits, result)
		l.maybeRecordCR0(ins, result)
		return result, true
	}

	if normalize(name) == "or" && len(arguments) == 3 && arguments[1] == arguments[2] {
		// or rA, rS, rS is the canonical register move on PowerPC. Keeping it
		// as a bitwise OR makes every later address look like a value it is not.
		return l.moveRegister(ins, arguments[0], arguments[1])
	}
	if name == "neg" {
		if len(arguments) < 2 {
			return 0, false
		}
		destination, ok := l.destinationName(arguments[0])
		if !ok {
			return 0, false
		}
		src, ok := l.readOperand(ins, arguments[1])
		if !ok {
			return 0, false
		}
		result := l.operation(ins, core.OpNeg, []core.Operand{l.value(src)}, bits, core.EffectNone)
		l.writeRegister(ins.address, destination, bits, result)
		l.maybeRecordCR0(ins, result)
		return result, true
	}
	kind, ok := binaryOpcode(name)
	if !ok {
		return 0, false
	}
	if len(arguments) < 2 {
		return 0, false
	}
	destination, ok := l.destinationName(arguments[0])
	if !ok {
		return 0, false
	}
	var left core.ValueID
	if (name == "addi" || name == "addis") && isR0Arg(arguments[1]) {
		// PowerPC addi/addis with RA=r0 uses literal 0 instead of register r0
		// (this is the encoding of li / lis).
		left = l.constant(ins.address, 0, bits)
	} else {
		left, ok = l.readOperand(ins, arguments[1])
		if !ok {
			return 0, false
		}
	}
	var right core.ValueID
	if len(arguments) >= 3 {
		right, ok = l.readOperand(ins, arguments[2])
		if !ok {
			return 0, false
		}
		if shiftedImmediate(name) {
			// The "is" forms carry the high half of a 32-bit constant: addis,
			// andis, oris and xoris all shift their immediate left by sixteen.
			right = l.operation(ins, core.OpShl, []core.Operand{l.value(right), l.value(l.constant(ins.address, 16, bits))}, bits, core.EffectNone)
		}
	} else if name == "subfze" || name == "subfme" {
		right = l.constant(ins.address, 0, bits)
	} else {
		right = left
	}
	var result core.ValueID
	switch name {
	case "mulhw", "mulhwu":
		// High 32 bits of 32x32->64 signed or unsigned multiply (used for magic-constant division).
		extOp := core.OpSignExtend
		if name == "mulhwu" {
			extOp = core.OpZeroExtend
		}
		l32, r32 := left, right
		if bits == 64 {
			l32 = l.operation(ins, core.OpTruncate, []core.Operand{l.value(left)}, 32, core.EffectNone)
			r32 = l.operation(ins, core.OpTruncate, []core.Operand{l.value(right)}, 32, core.EffectNone)
		}
		lw := l.operation(ins, extOp, []core.Operand{l.value(l32)}, 64, core.EffectNone)
		rw := l.operation(ins, extOp, []core.Operand{l.value(r32)}, 64, core.EffectNone)
		prod := l.operation(ins, core.OpMul, []core.Operand{l.value(lw), l.value(rw)}, 64, core.EffectNone)
		hi := l.operation(ins, core.OpLShr, []core.Operand{l.value(prod), l.value(l.constant(ins.address, 32, 64))}, 64, core.EffectNone)
		result = l.operation(ins, core.OpTruncate, []core.Operand{l.value(hi)}, 32, core.EffectNone)
		if bits == 64 {
			result = l.operation(ins, extOp, []core.Operand{l.value(result)}, 64, core.EffectNone)
		}
		l.writeRegister(ins.address, destination, bits, result)
		l.maybeRecordCR0(ins, result)
		return result, true
	case "slw", "srw", "sraw", "slwi", "srwi", "srawi":
		// 32-bit word shifts on 64-bit PPC operate on the low 32 bits.
		if name == "sraw" || name == "srawi" {
			l32 := left
			r32 := right
			if bits == 64 {
				l32 = l.operation(ins, core.OpTruncate, []core.Operand{l.value(left)}, 32, core.EffectNone)
				r32 = l.operation(ins, core.OpTruncate, []core.Operand{l.value(right)}, 32, core.EffectNone)
			}
			shMasked := l.operation(ins, core.OpAnd, []core.Operand{l.value(r32), l.value(l.constant(ins.address, 31, 32))}, 32, core.EffectNone)
			res32 := l.operation(ins, core.OpAShr, []core.Operand{l.value(l32), l.value(shMasked)}, 32, core.EffectNone)
			// XER[CA] = 1 iff source is negative and at least one 1-bit is shifted out.
			one32 := l.constant(ins.address, 1, 32)
			zero32 := l.constant(ins.address, 0, 32)
			isNeg := l.operation(ins, core.OpSLess, []core.Operand{l.value(l32), l.value(zero32)}, 1, core.EffectNone)
			lostBits := l.operation(ins, core.OpSub, []core.Operand{
				l.value(l.operation(ins, core.OpShl, []core.Operand{l.value(one32), l.value(shMasked)}, 32, core.EffectNone)),
				l.value(one32),
			}, 32, core.EffectNone)
			lostVal := l.operation(ins, core.OpAnd, []core.Operand{l.value(l32), l.value(lostBits)}, 32, core.EffectNone)
			hasLost := l.operation(ins, core.OpULess, []core.Operand{l.value(zero32), l.value(lostVal)}, 1, core.EffectNone)
			caBit := l.operation(ins, core.OpAnd, []core.Operand{l.value(isNeg), l.value(hasLost)}, 1, core.EffectNone)
			ca := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(caBit)}, bits, core.EffectNone)
			l.writeRegister(ins.address, "xer_ca", bits, ca)
			if bits == 64 {
				result = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(res32)}, 64, core.EffectNone)
			} else {
				result = res32
			}
			l.writeRegister(ins.address, destination, bits, result)
			l.maybeRecordCR0(ins, result)
			return result, true
		}
		if bits == 64 {
			l32 := l.operation(ins, core.OpTruncate, []core.Operand{l.value(left)}, 32, core.EffectNone)
			r32 := l.operation(ins, core.OpTruncate, []core.Operand{l.value(right)}, 32, core.EffectNone)
			r32 = l.operation(ins, core.OpAnd, []core.Operand{l.value(r32), l.value(l.constant(ins.address, 31, 32))}, 32, core.EffectNone)
			res32 := l.operation(ins, kind, []core.Operand{l.value(l32), l.value(r32)}, 32, core.EffectNone)
			extOp := core.OpZeroExtend
			result = l.operation(ins, extOp, []core.Operand{l.value(res32)}, 64, core.EffectNone)
			l.writeRegister(ins.address, destination, bits, result)
			l.maybeRecordCR0(ins, result)
			return result, true
		}
	case "srad", "sradi":
		if bits == 64 {
			shMasked := l.operation(ins, core.OpAnd, []core.Operand{l.value(right), l.value(l.constant(ins.address, 63, 64))}, 64, core.EffectNone)
			result = l.operation(ins, core.OpAShr, []core.Operand{l.value(left), l.value(shMasked)}, 64, core.EffectNone)
			one64 := l.constant(ins.address, 1, 64)
			zero64 := l.constant(ins.address, 0, 64)
			isNeg := l.operation(ins, core.OpSLess, []core.Operand{l.value(left), l.value(zero64)}, 1, core.EffectNone)
			lostBits := l.operation(ins, core.OpSub, []core.Operand{
				l.value(l.operation(ins, core.OpShl, []core.Operand{l.value(one64), l.value(shMasked)}, 64, core.EffectNone)),
				l.value(one64),
			}, 64, core.EffectNone)
			lostVal := l.operation(ins, core.OpAnd, []core.Operand{l.value(left), l.value(lostBits)}, 64, core.EffectNone)
			hasLost := l.operation(ins, core.OpULess, []core.Operand{l.value(zero64), l.value(lostVal)}, 1, core.EffectNone)
			caBit := l.operation(ins, core.OpAnd, []core.Operand{l.value(isNeg), l.value(hasLost)}, 1, core.EffectNone)
			ca := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(caBit)}, 64, core.EffectNone)
			l.writeRegister(ins.address, "xer_ca", 64, ca)
			l.writeRegister(ins.address, destination, 64, result)
			l.maybeRecordCR0(ins, result)
			return result, true
		}
	case "divw", "divwu":
		if bits == 64 {
			l32 := l.operation(ins, core.OpTruncate, []core.Operand{l.value(left)}, 32, core.EffectNone)
			r32 := l.operation(ins, core.OpTruncate, []core.Operand{l.value(right)}, 32, core.EffectNone)
			res32 := l.operation(ins, kind, []core.Operand{l.value(l32), l.value(r32)}, 32, core.EffectNone)
			extOp := core.OpZeroExtend
			if name == "divw" {
				extOp = core.OpSignExtend
			}
			result = l.operation(ins, extOp, []core.Operand{l.value(res32)}, 64, core.EffectNone)
			l.writeRegister(ins.address, destination, bits, result)
			l.maybeRecordCR0(ins, result)
			return result, true
		}
	case "subf", "subfc", "subfe", "subfic", "subfme", "subfze":
		// PowerPC subf* computes RB - RA (or SI - RA), not RA - RB.
		left, right = right, left
	case "andc", "orc":
		// andc = RA & ~RB, orc = RA | ~RB.
		right = l.operation(ins, core.OpNot, []core.Operand{l.value(right)}, bits, core.EffectNone)
	}
	if kind == core.OpIntrinsic {
		result = l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand("ppc." + name), l.value(left), l.value(right)}, bits, core.EffectNone)
	} else {
		result = l.operation(ins, kind, []core.Operand{l.value(left), l.value(right)}, bits, core.EffectNone)
	}
	if name == "nor" || name == "eqv" {
		// nor = ~(RA | RB), eqv = ~(RA ^ RB).
		result = l.operation(ins, core.OpNot, []core.Operand{l.value(result)}, bits, core.EffectNone)
	}
	l.writeRegister(ins.address, destination, bits, result)
	l.maybeRecordCR0(ins, result)
	return result, true
}

// maybeRecordCR0 updates cr0 when a PowerPC record-form instruction (mnemonic
// ending in ".", e.g. andi., add., subf., rlwinm., rldicl.) sets Rc=1.
func (l *lifter) maybeRecordCR0(ins instruction, result core.ValueID) {
	if !strings.HasSuffix(opName(ins.inst.Op), ".") {
		return
	}
	zero := l.constant(ins.address, 0, l.profile.Bits)
	cmpName := "flags.cmpdi"
	if l.profile.Bits == 32 {
		cmpName = "flags.cmpwi"
	}
	flags := l.operation(ins, core.OpIntrinsic, []core.Operand{
		symbolOperand(cmpName), l.value(result), l.value(zero),
	}, 32, core.EffectWriteRegister)
	l.writeRegister(ins.address, "cr0", 32, flags)
	l.flagsValue = flags
	l.hasFlagsValue = true
}

func isR0Arg(arg ppc64asm.Arg) bool {
	reg, ok := arg.(ppc64asm.Reg)
	return ok && reg == ppc64asm.R0
}

// shiftedImmediate reports whether one mnemonic shifts its immediate left by
// sixteen bits. PowerPC spells those forms with a trailing "is".
func shiftedImmediate(name string) bool {
	switch name {
	case "addis", "andis", "oris", "xoris":
		return true
	}
	return false
}

// destinationName returns the register name of one destination operand.
func (l *lifter) destinationName(arg ppc64asm.Arg) (string, bool) {
	reg, ok := arg.(ppc64asm.Reg)
	if !ok {
		return "", false
	}
	name, _, ok := registerName(reg)
	return name, ok
}

// unary lifts the sign-extension and bit-count instructions.
func (l *lifter) unary(ins instruction, name string) (core.ValueID, bool) {
	arguments := args(ins)
	if len(arguments) != 2 {
		return 0, false
	}
	destination, ok := l.destinationName(arguments[0])
	if !ok {
		return 0, false
	}
	value, ok := l.readOperand(ins, arguments[1])
	if !ok {
		return 0, false
	}
	bits := l.profile.Bits
	var result core.ValueID
	switch name {
	case "extsb":
		narrow := l.operation(ins, core.OpTruncate, []core.Operand{l.value(value)}, 8, core.EffectNone)
		result = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(narrow)}, bits, core.EffectNone)
	case "extsh":
		narrow := l.operation(ins, core.OpTruncate, []core.Operand{l.value(value)}, 16, core.EffectNone)
		result = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(narrow)}, bits, core.EffectNone)
	case "extsw":
		if bits == 64 {
			narrow := l.operation(ins, core.OpTruncate, []core.Operand{l.value(value)}, 32, core.EffectNone)
			result = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(narrow)}, bits, core.EffectNone)
		} else {
			result = value
		}
	default:
		result = l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("ppc." + name), l.value(value),
		}, bits, core.EffectNone)
	}
	l.writeRegister(ins.address, destination, bits, result)
	l.maybeRecordCR0(ins, result)
	return result, true
}

// compare lifts the compare instructions. The result is written to the
// condition register, which the conditional branches read.
func (l *lifter) compare(ins instruction, name string) (core.ValueID, bool) {
	arguments := args(ins)
	if len(arguments) < 2 {
		return 0, false
	}
	index := 0
	fieldName := "cr0"
	if reg, ok := arguments[0].(ppc64asm.CondReg); ok {
		fieldName = "cr" + conditionIndex(reg)
		index = 1
	}
	if len(arguments) < index+2 {
		return 0, false
	}
	left, ok := l.readOperand(ins, arguments[index])
	if !ok {
		return 0, false
	}
	right, ok := l.readOperand(ins, arguments[index+1])
	if !ok {
		return 0, false
	}
	if l.profile.Bits == 64 && (name == "cmpw" || name == "cmpwi" || name == "cmplw" || name == "cmplwi") {
		left = l.operation(ins, core.OpTruncate, []core.Operand{l.value(left)}, 32, core.EffectNone)
		right = l.operation(ins, core.OpTruncate, []core.Operand{l.value(right)}, 32, core.EffectNone)
	}
	result := l.operation(ins, core.OpIntrinsic, []core.Operand{
		symbolOperand("flags." + name), l.value(left), l.value(right),
	}, 32, core.EffectWriteRegister)
	l.writeRegister(ins.address, fieldName, 32, result)
	if fieldName == "cr0" {
		l.flagsValue = result
		l.hasFlagsValue = true
	}
	return result, true
}

// conditionIndex renders the CR field number of a condition operand.
func conditionIndex(reg ppc64asm.CondReg) string {
	text := reg.String()
	if len(text) == 0 {
		return "0"
	}
	return text[len(text)-1:]
}

func binaryOpcode(name string) (core.Opcode, bool) {
	switch normalize(name) {
	case "add", "addi", "addis", "addc", "adde", "addme", "addze", "addic":
		return core.OpAdd, true
	case "subf", "subfc", "subfe", "subfic", "subfme", "subfze", "neg":
		return core.OpSub, true
	case "and", "andi", "andis", "andc":
		return core.OpAnd, true
	case "or", "ori", "oris", "orc", "nor":
		return core.OpOr, true
	case "xor", "xori", "xoris", "eqv":
		return core.OpXor, true
	case "slw", "sld", "sla", "slwi", "sldi":
		return core.OpShl, true
	case "sraw", "srawi", "srad", "sradi":
		return core.OpAShr, true
	case "srw", "srd", "srwi", "srdi":
		return core.OpLShr, true
	case "mulld", "mullw", "mulli":
		return core.OpMul, true
	case "mulhd", "mulhdu", "mulhw", "mulhwu":
		return core.OpIntrinsic, true
	case "divd", "divw":
		return core.OpSDiv, true
	case "divdu", "divwu":
		return core.OpUDiv, true
	case "fadd", "fadds", "fsub", "fsubs", "fmul", "fmuls", "fdiv", "fdivs":
		return core.OpIntrinsic, true
	}
	return "", false
}

// call lifts BL and its variants: the link register receives the return address.
func (l *lifter) call(ins instruction) {
	target, ok := branchTarget(ins)
	if ok {
		l.emit(core.OpCall, []core.Operand{pointerOperand(target, l.profile.Bits)}, nil, nil,
			core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
	} else {
		// bctrl/bcctrl dispatch through CTR; blrl/bclrl dispatch through LR.
		regName := "ctr"
		if name := normalize(opName(ins.inst.Op)); name == "blrl" || name == "bclrl" {
			regName = "lr"
		}
		value := l.pointerFrom(ins.address, l.readRegister(ins.address, regName, l.profile.Bits))
		l.emit(core.OpCall, []core.Operand{l.value(value)}, nil, nil,
			core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
	}
	l.writeRegister(ins.address, "lr", l.profile.Bits, l.constant(ins.address, ins.address+uint64(ins.size), l.profile.Bits))
}

// indirectBranch lifts bctr and bcctr by reading the CTR register as the
// jump target so jump_table.go can trace switch dispatch tables through mtctr+bctr.
func (l *lifter) indirectBranch(ins instruction, name string) {
	target := l.pointerFrom(ins.address, l.readRegister(ins.address, "ctr", l.profile.Bits))
	if name == "bctr" || unconditionalBranch(ins, name) {
		l.emit(core.OpJump, []core.Operand{l.value(target)}, nil, nil, core.EffectUnknown, ins.address)
		return
	}
	symbol := "ppc.branch." + name
	if cc, ok := branchConditionCode(ins); ok {
		symbol = core.ConditionIntrinsicPrefix + cc
	}
	flags := l.branchFlagsValue(ins)
	cond := l.newValue(core.TypeInteger, 1)
	l.emit(core.OpIntrinsic, []core.Operand{
		symbolOperand(symbol), l.value(flags),
	}, []core.Value{cond}, nil, core.EffectReadRegister, ins.address)
	var targets []core.BlockID
	next := ins.address + uint64(ins.size)
	if block, ok := l.blockIDs[next]; ok {
		targets = append(targets, block)
	}
	l.emit(core.OpBranch, []core.Operand{l.value(cond.ID), l.value(target)}, nil, targets, core.EffectUnknown, ins.address)
}

func (l *lifter) branchCRField(ins instruction) string {
	arguments := args(ins)
	if len(arguments) >= 2 {
		if field, ok := arguments[1].(ppc64asm.CondReg); ok && int(field) >= 1 {
			return fmt.Sprintf("cr%d", (int(field)-1)/4)
		}
	}
	return "cr0"
}

func (l *lifter) branchFlagsValue(ins instruction) core.ValueID {
	fieldName := l.branchCRField(ins)
	if fieldName == "cr0" && l.hasFlagsValue {
		return l.flagsValue
	}
	return l.readRegister(ins.address, fieldName, 32)
}

// branch lifts BC and the decrement-count forms: CTR and/or the condition
// register decide the successor.
func (l *lifter) branch(ins instruction) {
	target, ok := branchTarget(ins)
	if !ok {
		l.unsupported(ins)
		return
	}
	name := normalize(opName(ins.inst.Op))
	if unconditionalBranch(ins, name) {
		if block, ok := l.blockIDs[target]; ok {
			l.emit(core.OpJump, nil, nil, []core.BlockID{block}, core.EffectNone, ins.address)
			return
		}
		l.emit(core.OpJump, []core.Operand{pointerOperand(target, l.profile.Bits)}, nil, nil, core.EffectUnknown, ins.address)
		return
	}
	targets := []core.BlockID{}
	if block, ok := l.blockIDs[target]; ok {
		targets = append(targets, block)
	}
	next := ins.address + uint64(ins.size)
	if block, ok := l.blockIDs[next]; ok && !containsBlock(targets, block) {
		targets = append(targets, block)
	}
	// Check BO bits for CTR decrement (bdnz/bdz/bc with BO bit 2 == 0).
	arguments := args(ins)
	var bo uint32
	hasBO := false
	if len(arguments) >= 1 {
		if opts, ok := arguments[0].(ppc64asm.Imm); ok {
			bo = uint32(opts)
			hasBO = true
		}
	}
	decCTR := name == "bdnz" || name == "bdz" || name == "bdnza" || name == "bdza" || (hasBO && bo&0x04 == 0)
	testCR := !((name == "bdnz" || name == "bdz" || name == "bdnza" || name == "bdza") || (hasBO && bo&0x10 != 0))
	branchIfCTRZero := name == "bdz" || name == "bdza" || (hasBO && bo&0x02 != 0)

	if len(targets) == 1 && !decCTR {
		l.emit(core.OpJump, nil, nil, targets[:1], core.EffectNone, ins.address)
		return
	}

	var condID core.ValueID
	if decCTR {
		bits := l.profile.Bits
		ctr := l.readRegister(ins.address, "ctr", bits)
		one := l.constant(ins.address, 1, bits)
		dec := l.operation(ins, core.OpSub, []core.Operand{l.value(ctr), l.value(one)}, bits, core.EffectNone)
		l.writeRegister(ins.address, "ctr", bits, dec)
		zero := l.constant(ins.address, 0, bits)
		eqZero := l.operation(ins, core.OpEqual, []core.Operand{l.value(dec), l.value(zero)}, 1, core.EffectNone)
		if branchIfCTRZero {
			condID = eqZero
		} else {
			condID = l.operation(ins, core.OpNot, []core.Operand{l.value(eqZero)}, 1, core.EffectNone)
		}
	}
	if testCR || !decCTR {
		symbol := "ppc.branch." + opName(ins.inst.Op)
		if cc, ok := branchConditionCode(ins); ok {
			symbol = core.ConditionIntrinsicPrefix + cc
		}
		crCond := l.newValue(core.TypeInteger, 1)
		flags := l.branchFlagsValue(ins)
		l.emit(core.OpIntrinsic, []core.Operand{
			symbolOperand(symbol),
			l.value(flags),
		}, []core.Value{crCond}, nil, core.EffectReadRegister, ins.address)
		if condID != 0 {
			condID = l.operation(ins, core.OpAnd, []core.Operand{l.value(condID), l.value(crCond.ID)}, 1, core.EffectNone)
		} else {
			condID = crCond.ID
		}
	}
	effects := core.EffectNone
	if len(targets) == 0 {
		effects = core.EffectUnknown
	}
	l.emit(core.OpBranch, []core.Operand{l.value(condID)}, nil, targets, effects, ins.address)
}

// jump lifts B and BA.
func (l *lifter) jump(ins instruction) {
	target, ok := branchTarget(ins)
	if !ok {
		l.unsupported(ins)
		return
	}
	if block, ok := l.blockIDs[target]; ok {
		l.emit(core.OpJump, nil, nil, []core.BlockID{block}, core.EffectNone, ins.address)
		return
	}
	l.emit(core.OpJump, []core.Operand{pointerOperand(target, l.profile.Bits)}, nil, nil, core.EffectUnknown, ins.address)
}

func pointerOperand(value uint64, bits uint16) core.Operand {
	return core.Operand{
		Kind:    core.OperandConstant,
		Type:    core.ValueType{Kind: core.TypePointer, Bits: bits},
		Literal: literal(value, bits),
	}
}

// returnInstruction lifts blr and bclr. Unconditional blr/bclr 20 emits
// OpReturn; conditional bclr (e.g. beqlr, bnelr) emits a conditional branch
// to a synthetic return block so the fallthrough path stays intact.
func (l *lifter) returnInstruction(ins instruction, name string) {
	if name == "blr" || name == "blrl" || unconditionalBranch(ins, name) {
		l.emit(core.OpReturn, nil, nil, nil, core.EffectMayTrap|core.EffectUnknown, ins.address)
		return
	}
	symbol := "ppc.branch." + name
	if cc, ok := branchConditionCode(ins); ok {
		symbol = core.ConditionIntrinsicPrefix + cc
	}
	condition := l.newValue(core.TypeInteger, 1)
	var flags core.ValueID
	if l.hasFlagsValue {
		flags = l.flagsValue
	} else {
		flags = l.readRegister(ins.address, "cr0", 32)
	}
	l.emit(core.OpIntrinsic, []core.Operand{
		symbolOperand(symbol),
		l.value(flags),
	}, []core.Value{condition}, nil, core.EffectReadRegister|core.EffectUnknown, ins.address)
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
	l.emit(core.OpBranch, []core.Operand{l.value(condition.ID)}, nil, targets, core.EffectNone, ins.address)
}

// memoryAddress computes the effective address for D-form (<rt>, <disp>, <ra>)
// and X-form indexed (<rt>, <ra>, <rb>) loads and stores, honoring RA=r0 as
// literal 0 on non-update forms.
func (l *lifter) memoryAddress(ins instruction, arguments []ppc64asm.Arg) (pointer core.ValueID, base string, ok bool) {
	if len(arguments) < 2 {
		return 0, "", false
	}
	update := hasUpdate(ins.inst.Op)
	if disp, isImm := signedImmediate(arguments[1]); isImm {
		if len(arguments) < 3 {
			return 0, "", false
		}
		base, ok = l.destinationName(arguments[2])
		if !ok {
			return 0, "", false
		}
		if base == "r0" && !update {
			return l.pointerConstant(ins.address, uint64(disp)), base, true
		}
		return l.addressFromBase(ins, base, disp), base, true
	}
	base, ok = l.destinationName(arguments[1])
	if !ok {
		return 0, "", false
	}
	// X-form indexed: <rt>, <ra>, <rb> -> EA = (ra==r0 ? 0 : ra) + rb.
	if len(arguments) >= 3 {
		if indexReg, idxOK := l.destinationName(arguments[2]); idxOK {
			idxVal := l.readRegister(ins.address, indexReg, l.profile.Bits)
			if base == "r0" && !update {
				return l.pointerFrom(ins.address, idxVal), base, true
			}
			basePtr := l.pointerFrom(ins.address, l.readRegister(ins.address, base, l.profile.Bits))
			return l.addAddress(ins, basePtr, idxVal), base, true
		}
	}
	if base == "r0" && !update {
		return l.pointerConstant(ins.address, 0), base, true
	}
	return l.addressFromBase(ins, base, 0), base, true
}

func isSignExtendingLoad(op ppc64asm.Op) bool {
	name := opName(op)
	return strings.HasPrefix(name, "lha") || strings.HasPrefix(name, "lwa")
}

// load lifts the integer and floating-point loads. The operand order is
// <rt>, <displacement>, <ra> (D-form) or <rt>, <ra>, <rb> (X-form indexed).
func (l *lifter) load(ins instruction) {
	arguments := args(ins)
	if len(arguments) < 2 {
		l.unsupported(ins)
		return
	}
	destination, ok := l.destinationName(arguments[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	pointer, base, ok := l.memoryAddress(ins, arguments)
	if !ok {
		l.unsupported(ins)
		return
	}
	width := accessWidth(ins.inst.Op, l.profile)
	if hasUpdate(ins.inst.Op) {
		l.writeRegister(ins.address, base, l.profile.Bits, pointer)
	}
	if isFloatRegister(destination) || isVectorRegister(destination) {
		value := l.newValue(core.TypeFloat, width)
		l.emit(core.OpLoad, []core.Operand{l.value(pointer)}, []core.Value{value}, nil, core.EffectReadMemory, ins.address)
		l.emit(core.OpWriteRegister, []core.Operand{
			{Kind: core.OperandRegister, Type: value.Type, Name: destination},
			l.value(value.ID),
		}, nil, nil, core.EffectWriteRegister, ins.address)
		return
	}
	value := l.loadValue(ins.address, pointer, width)
	if width < l.profile.Bits {
		ext := core.OpZeroExtend
		if isSignExtendingLoad(ins.inst.Op) {
			ext = core.OpSignExtend
		}
		value = l.operation(ins, ext, []core.Operand{l.value(value)}, l.profile.Bits, core.EffectNone)
	}
	l.writeRegister(ins.address, destination, l.profile.Bits, value)
}

// store lifts the integer and floating-point stores.
func (l *lifter) store(ins instruction) {
	arguments := args(ins)
	if len(arguments) < 2 {
		l.unsupported(ins)
		return
	}
	source, ok := l.destinationName(arguments[0])
	if !ok {
		l.unsupported(ins)
		return
	}
	pointer, base, ok := l.memoryAddress(ins, arguments)
	if !ok {
		l.unsupported(ins)
		return
	}
	if isFloatRegister(source) || isVectorRegister(source) {
		value := l.newValue(core.TypeFloat, accessWidth(ins.inst.Op, l.profile))
		l.emit(core.OpReadRegister, []core.Operand{{
			Kind: core.OperandRegister,
			Type: value.Type,
			Name: source,
		}}, []core.Value{value}, nil, core.EffectReadRegister, ins.address)
		if hasUpdate(ins.inst.Op) {
			l.writeRegister(ins.address, base, l.profile.Bits, pointer)
		}
		l.storeValue(ins.address, pointer, value.ID)
		return
	}
	value := l.readRegister(ins.address, source, l.profile.Bits)
	width := accessWidth(ins.inst.Op, l.profile)
	if width > 0 && width < l.profile.Bits {
		value = l.operation(ins, core.OpTruncate, []core.Operand{l.value(value)}, width, core.EffectNone)
	}
	if hasUpdate(ins.inst.Op) {
		// A store-update form writes the computed address back into the base
		// register. Reading source first preserves the old value when source == base.
		l.writeRegister(ins.address, base, l.profile.Bits, pointer)
	}
	l.storeValue(ins.address, pointer, value)
}

// accessWidth returns the memory access width of one load or store.
func accessWidth(op ppc64asm.Op, profile Profile) uint16 {
	name := opName(op)
	switch {
	case strings.HasPrefix(name, "lb"), strings.HasPrefix(name, "stb"):
		return 8
	case strings.HasPrefix(name, "lh"), strings.HasPrefix(name, "sth"):
		return 16
	case strings.HasPrefix(name, "lw"), strings.HasPrefix(name, "stw"):
		return 32
	case strings.HasPrefix(name, "ld"), strings.HasPrefix(name, "std"):
		return 64
	}
	return profile.Bits
}

// system lifts synchronization, trap and cache-control instructions.
func (l *lifter) system(ins instruction) {
	name := opName(ins.inst.Op)
	if name == "sc" {
		bits := l.profile.Bits
		nr := l.readRegister(ins.address, "r0", bits)
		a0 := l.readRegister(ins.address, "r3", bits)
		a1 := l.readRegister(ins.address, "r4", bits)
		a2 := l.readRegister(ins.address, "r5", bits)
		a3 := l.readRegister(ins.address, "r6", bits)
		a4 := l.readRegister(ins.address, "r7", bits)
		a5 := l.readRegister(ins.address, "r8", bits)
		ret := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("ppc.sc"),
			l.value(nr), l.value(a0), l.value(a1), l.value(a2),
			l.value(a3), l.value(a4), l.value(a5),
		}, bits, core.EffectCall|core.EffectReadMemory|core.EffectWriteMemory|core.EffectMayTrap|core.EffectUnknown)
		l.writeRegister(ins.address, "r3", bits, ret)
		crZero := l.constant(ins.address, 0, 32)
		l.writeRegister(ins.address, "cr0", 32, crZero)
		return
	}
	effects := core.EffectUnknown
	switch name {
	case "trap", "tw", "td", "twi", "tdi":
		effects |= core.EffectMayTrap | core.EffectCall
	case "sync", "lwsync", "isync", "eieio":
		effects |= core.EffectReadMemory | core.EffectWriteMemory
	}
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("ppc." + name)}, nil, nil, effects, ins.address)
}

// vector lifts one floating-point or vector instruction as an opaque register
// operation: the destination receives a value, the sources are read, and the
// lane semantics stay unmodeled.
func (l *lifter) vector(ins instruction) {
	operands := []core.Operand{symbolOperand("ppc." + opName(ins.inst.Op))}
	var results []core.Value
	effects := core.EffectNone
	for index, arg := range ins.inst.Args {
		if arg == nil {
			break
		}
		reg, ok := arg.(ppc64asm.Reg)
		if !ok {
			if operand, ok := l.rawOperand(ins, index, arg); ok {
				operands = append(operands, operand)
			}
			continue
		}
		name, _, ok := registerName(reg)
		if !ok {
			continue
		}
		if index == 0 {
			value := l.newValue(core.TypeFloat, l.profile.Bits)
			results = append(results, value)
			operands = append(operands, core.Operand{Kind: core.OperandRegister, Type: value.Type, Name: name})
			effects |= core.EffectWriteRegister
			continue
		}
		operands = append(operands, core.Operand{
			Kind: core.OperandRegister,
			Type: core.ValueType{Kind: core.TypeFloat, Bits: l.profile.Bits},
			Name: name,
		})
		effects |= core.EffectReadRegister
	}
	l.emit(core.OpIntrinsic, operands, results, nil, effects|core.EffectUnknown, ins.address)
}

// specialRegister lifts the SPR file accesses. The SPR numbers are
// architectural: 1 is XER, 8 is LR, 9 is CTR, and reads and writes are
// explicit so the data flow stays visible.
func (l *lifter) specialRegister(ins instruction, name string) (core.ValueID, bool) {
	arguments := args(ins)
	bits := l.profile.Bits
	switch name {
	case "mfspr", "mtspr":
		if len(arguments) != 2 {
			return 0, false
		}
		if name == "mfspr" {
			destination, ok := l.destinationName(arguments[0])
			if !ok {
				return 0, false
			}
			spr, ok := argumentSprNumber(arguments[1])
			if !ok {
				return 0, false
			}
			if l.hasPushedPC && sprName(spr) == "lr" {
				// The branch just before this read pushed the address of the
				// instruction after it; the link register holds that constant.
				l.hasPushedPC = false
				value := l.pointerConstant(ins.address, l.pushedPC)
				l.writeRegister(ins.address, destination, bits, value)
				return value, true
			}
			value := l.readRegister(ins.address, sprName(spr), bits)
			l.writeRegister(ins.address, destination, bits, value)
			return value, true
		}
		spr, ok := argumentSprNumber(arguments[0])
		if !ok {
			return 0, false
		}
		value, ok := l.readOperand(ins, arguments[1])
		if !ok {
			return 0, false
		}
		l.writeRegister(ins.address, sprName(spr), bits, value)
		return value, true
	case "mfcr":
		if len(arguments) != 1 {
			return 0, false
		}
		destination, ok := l.destinationName(arguments[0])
		if !ok {
			return 0, false
		}
		value := l.readRegister(ins.address, "cr", 32)
		l.writeRegister(ins.address, destination, bits, value)
		return value, true
	case "mtcrf":
		if len(arguments) < 2 {
			return 0, false
		}
		value, ok := l.readOperand(ins, arguments[1])
		if !ok {
			return 0, false
		}
		l.writeRegister(ins.address, "cr", 32, value)
		return value, true
	case "mflr":
		value := l.readRegister(ins.address, "lr", bits)
		if len(arguments) > 0 {
			if destination, ok := l.destinationName(arguments[0]); ok {
				l.writeRegister(ins.address, destination, bits, value)
			}
		}
		return value, true
	case "mtlr":
		if len(arguments) > 0 {
			if value, ok := l.readOperand(ins, arguments[0]); ok {
				l.writeRegister(ins.address, "lr", bits, value)
				return value, true
			}
		}
		return 0, false
	case "mfctr":
		value := l.readRegister(ins.address, "ctr", bits)
		if len(arguments) > 0 {
			if destination, ok := l.destinationName(arguments[0]); ok {
				l.writeRegister(ins.address, destination, bits, value)
			}
		}
		return value, true
	case "mtctr":
		if len(arguments) > 0 {
			if value, ok := l.readOperand(ins, arguments[0]); ok {
				l.writeRegister(ins.address, "ctr", bits, value)
				return value, true
			}
		}
		return 0, false
	case "mfxer":
		value := l.readRegister(ins.address, "xer", bits)
		if len(arguments) > 0 {
			if destination, ok := l.destinationName(arguments[0]); ok {
				l.writeRegister(ins.address, destination, bits, value)
			}
		}
		return value, true
	case "mtxer":
		if len(arguments) > 0 {
			if value, ok := l.readOperand(ins, arguments[0]); ok {
				l.writeRegister(ins.address, "xer", bits, value)
				return value, true
			}
		}
		return 0, false
	}
	// The remaining special registers are opaque.
	operands := []core.Operand{symbolOperand("ppc." + name)}
	for _, arg := range arguments {
		if operand, ok := l.rawOperand(ins, 0, arg); ok {
			operands = append(operands, operand)
		}
	}
	l.emit(core.OpIntrinsic, operands, nil, nil, core.EffectUnknown, ins.address)
	return 0, true
}

// argumentSprNumber extracts the SPR number from one operand.
func argumentSprNumber(arg ppc64asm.Arg) (int, bool) {
	value, ok := arg.(ppc64asm.SpReg)
	if !ok {
		return 0, false
	}
	return spprNumber(value), true
}

// spprNumber reads the SPR number from its printed form.
func spprNumber(value ppc64asm.SpReg) int {
	text := value.String()
	number := 0
	for _, current := range text {
		if current < '0' || current > '9' {
			continue
		}
		number = number*10 + int(current-'0')
	}
	return number
}

// sprName maps the architectural SPR numbers to register names.
func sprName(number int) string {
	switch number {
	case 1:
		return "xer"
	case 8:
		return "lr"
	case 9:
		return "ctr"
	default:
		return fmt.Sprintf("spr%d", number)
	}
}

// ppcMask32 computes the 32-bit IBM big-endian bitmask with 1s from mb to me
// inclusive (wrapping when mb > me). Bit 0 is MSB (bit 31); bit 31 is LSB (bit 0).
func ppcMask32(mb, me uint64) uint32 {
	mb &= 31
	me &= 31
	left := ^uint32(0) >> mb
	right := ^uint32(0) << (31 - me)
	if mb <= me {
		return left & right
	}
	return left | right
}

// rotateMask lowers the PowerPC rotate-and-mask instructions (rlwinm, rlwimi,
// rlwnm, rldicl, rldicr, rldic, rldimi, rldcl, rldcr) into exact LowIR shifts,
// rotates, and masks so rotates, zero-extensions, and jump-table index shifts
// remain fully executable instead of opaque intrinsics.
func (l *lifter) rotateMask(ins instruction, name string) (core.ValueID, bool) {
	arguments := args(ins)
	if len(arguments) < 4 {
		return 0, false
	}
	destination, ok := l.destinationName(arguments[0])
	if !ok {
		return 0, false
	}
	source, ok := l.readOperand(ins, arguments[1])
	if !ok {
		return 0, false
	}
	bits := l.profile.Bits

	rotl32Imm := func(src core.ValueID, sh uint64) core.ValueID {
		s32 := src
		if bits == 64 {
			s32 = l.operation(ins, core.OpTruncate, []core.Operand{l.value(src)}, 32, core.EffectNone)
		}
		sh &= 31
		if sh == 0 {
			return s32
		}
		hi := l.operation(ins, core.OpShl, []core.Operand{l.value(s32), l.value(l.constant(ins.address, sh, 32))}, 32, core.EffectNone)
		lo := l.operation(ins, core.OpLShr, []core.Operand{l.value(s32), l.value(l.constant(ins.address, 32-sh, 32))}, 32, core.EffectNone)
		return l.operation(ins, core.OpOr, []core.Operand{l.value(hi), l.value(lo)}, 32, core.EffectNone)
	}
	rotl64Imm := func(src core.ValueID, sh uint64) core.ValueID {
		sh &= 63
		if sh == 0 {
			return src
		}
		hi := l.operation(ins, core.OpShl, []core.Operand{l.value(src), l.value(l.constant(ins.address, sh, 64))}, 64, core.EffectNone)
		lo := l.operation(ins, core.OpLShr, []core.Operand{l.value(src), l.value(l.constant(ins.address, 64-sh, 64))}, 64, core.EffectNone)
		return l.operation(ins, core.OpOr, []core.Operand{l.value(hi), l.value(lo)}, 64, core.EffectNone)
	}

	var result core.ValueID
	switch name {
	case "rlwinm", "rlwimi":
		if len(arguments) < 5 {
			return 0, false
		}
		shI, ok1 := signedImmediate(arguments[2])
		mbI, ok2 := signedImmediate(arguments[3])
		meI, ok3 := signedImmediate(arguments[4])
		if !ok1 || !ok2 || !ok3 {
			return 0, false
		}
		sh := uint64(shI) & 31
		mb := uint64(mbI) & 31
		me := uint64(meI) & 31
		mask32 := ppcMask32(mb, me)
		var val32 core.ValueID
		if name == "rlwinm" && mb == 0 && me == 31-sh && sh != 0 {
			// Pure left shift (slwi): emit OpShl directly.
			s32 := source
			if bits == 64 {
				s32 = l.operation(ins, core.OpTruncate, []core.Operand{l.value(source)}, 32, core.EffectNone)
			}
			val32 = l.operation(ins, core.OpShl, []core.Operand{l.value(s32), l.value(l.constant(ins.address, sh, 32))}, 32, core.EffectNone)
		} else if name == "rlwinm" && sh != 0 && mb == 32-sh && me == 31 {
			// Pure logical right shift (srwi): emit OpLShr directly.
			s32 := source
			if bits == 64 {
				s32 = l.operation(ins, core.OpTruncate, []core.Operand{l.value(source)}, 32, core.EffectNone)
			}
			val32 = l.operation(ins, core.OpLShr, []core.Operand{l.value(s32), l.value(l.constant(ins.address, 32-sh, 32))}, 32, core.EffectNone)
		} else {
			rot := rotl32Imm(source, sh)
			if mask32 == 0xffffffff {
				val32 = rot
			} else {
				val32 = l.operation(ins, core.OpAnd, []core.Operand{l.value(rot), l.value(l.constant(ins.address, uint64(mask32), 32))}, 32, core.EffectNone)
			}
		}
		if name == "rlwimi" {
			cur := l.readRegister(ins.address, destination, bits)
			cur32 := cur
			if bits == 64 {
				cur32 = l.operation(ins, core.OpTruncate, []core.Operand{l.value(cur)}, 32, core.EffectNone)
			}
			kept := l.operation(ins, core.OpAnd, []core.Operand{l.value(cur32), l.value(l.constant(ins.address, uint64(^mask32), 32))}, 32, core.EffectNone)
			val32 = l.operation(ins, core.OpOr, []core.Operand{l.value(val32), l.value(kept)}, 32, core.EffectNone)
		}
		if bits == 64 {
			result = l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(val32)}, 64, core.EffectNone)
		} else {
			result = val32
		}
	case "rlwnm":
		if len(arguments) < 5 {
			return 0, false
		}
		shReg, ok1 := l.readOperand(ins, arguments[2])
		mbI, ok2 := signedImmediate(arguments[3])
		meI, ok3 := signedImmediate(arguments[4])
		if !ok1 || !ok2 || !ok3 {
			return 0, false
		}
		s32 := source
		r32 := shReg
		if bits == 64 {
			s32 = l.operation(ins, core.OpTruncate, []core.Operand{l.value(source)}, 32, core.EffectNone)
			r32 = l.operation(ins, core.OpTruncate, []core.Operand{l.value(shReg)}, 32, core.EffectNone)
		}
		mask5 := l.constant(ins.address, 31, 32)
		c := l.operation(ins, core.OpAnd, []core.Operand{l.value(r32), l.value(mask5)}, 32, core.EffectNone)
		inv := l.operation(ins, core.OpSub, []core.Operand{l.value(l.constant(ins.address, 32, 32)), l.value(c)}, 32, core.EffectNone)
		inv = l.operation(ins, core.OpAnd, []core.Operand{l.value(inv), l.value(mask5)}, 32, core.EffectNone)
		hi := l.operation(ins, core.OpShl, []core.Operand{l.value(s32), l.value(c)}, 32, core.EffectNone)
		lo := l.operation(ins, core.OpLShr, []core.Operand{l.value(s32), l.value(inv)}, 32, core.EffectNone)
		rot := l.operation(ins, core.OpOr, []core.Operand{l.value(hi), l.value(lo)}, 32, core.EffectNone)
		mask32 := ppcMask32(uint64(mbI), uint64(meI))
		val32 := rot
		if mask32 != 0xffffffff {
			val32 = l.operation(ins, core.OpAnd, []core.Operand{l.value(rot), l.value(l.constant(ins.address, uint64(mask32), 32))}, 32, core.EffectNone)
		}
		if bits == 64 {
			result = l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(val32)}, 64, core.EffectNone)
		} else {
			result = val32
		}
	case "rldicl":
		shI, ok1 := signedImmediate(arguments[2])
		mbI, ok2 := signedImmediate(arguments[3])
		if !ok1 || !ok2 {
			return 0, false
		}
		sh := uint64(shI) & 63
		mb := uint64(mbI) & 63
		mask := ^uint64(0) >> mb
		if sh != 0 && sh+mb == 64 {
			// Pure logical right shift (srdi).
			result = l.operation(ins, core.OpLShr, []core.Operand{l.value(source), l.value(l.constant(ins.address, mb, 64))}, 64, core.EffectNone)
		} else {
			rot := rotl64Imm(source, sh)
			if mask == ^uint64(0) {
				result = rot
			} else {
				result = l.operation(ins, core.OpAnd, []core.Operand{l.value(rot), l.value(l.constant(ins.address, mask, 64))}, 64, core.EffectNone)
			}
		}
	case "rldicr":
		shI, ok1 := signedImmediate(arguments[2])
		meI, ok2 := signedImmediate(arguments[3])
		if !ok1 || !ok2 {
			return 0, false
		}
		sh := uint64(shI) & 63
		me := uint64(meI) & 63
		mask := ^uint64(0) << (63 - me)
		if sh != 0 && sh+me == 63 {
			// Pure left shift (sldi): emit OpShl directly for jump-table stride tracing.
			result = l.operation(ins, core.OpShl, []core.Operand{l.value(source), l.value(l.constant(ins.address, sh, 64))}, 64, core.EffectNone)
		} else {
			rot := rotl64Imm(source, sh)
			if mask == ^uint64(0) {
				result = rot
			} else {
				result = l.operation(ins, core.OpAnd, []core.Operand{l.value(rot), l.value(l.constant(ins.address, mask, 64))}, 64, core.EffectNone)
			}
		}
	case "rldic", "rldimi":
		shI, ok1 := signedImmediate(arguments[2])
		mbI, ok2 := signedImmediate(arguments[3])
		if !ok1 || !ok2 {
			return 0, false
		}
		sh := uint64(shI) & 63
		mb := uint64(mbI) & 63
		me := 63 - sh
		leftM := ^uint64(0) >> mb
		rightM := ^uint64(0) << (63 - me)
		var mask uint64
		if mb <= me {
			mask = leftM & rightM
		} else {
			mask = leftM | rightM
		}
		if name == "rldic" && sh > 0 && mb <= me {
			// Common switch-table index idiom: (idx & preMask) << sh.
			preMask := mask >> sh
			masked := source
			if preMask != ^uint64(0) {
				masked = l.operation(ins, core.OpAnd, []core.Operand{l.value(source), l.value(l.constant(ins.address, preMask, 64))}, 64, core.EffectNone)
			}
			result = l.operation(ins, core.OpShl, []core.Operand{l.value(masked), l.value(l.constant(ins.address, sh, 64))}, 64, core.EffectNone)
		} else {
			rot := rotl64Imm(source, sh)
			result = l.operation(ins, core.OpAnd, []core.Operand{l.value(rot), l.value(l.constant(ins.address, mask, 64))}, 64, core.EffectNone)
			if name == "rldimi" {
				cur := l.readRegister(ins.address, destination, 64)
				kept := l.operation(ins, core.OpAnd, []core.Operand{l.value(cur), l.value(l.constant(ins.address, ^mask, 64))}, 64, core.EffectNone)
				result = l.operation(ins, core.OpOr, []core.Operand{l.value(result), l.value(kept)}, 64, core.EffectNone)
			}
		}
	case "rldcl", "rldcr":
		shReg, ok1 := l.readOperand(ins, arguments[2])
		mI, ok2 := signedImmediate(arguments[3])
		if !ok1 || !ok2 {
			return 0, false
		}
		mask6 := l.constant(ins.address, 63, 64)
		c := l.operation(ins, core.OpAnd, []core.Operand{l.value(shReg), l.value(mask6)}, 64, core.EffectNone)
		inv := l.operation(ins, core.OpSub, []core.Operand{l.value(l.constant(ins.address, 64, 64)), l.value(c)}, 64, core.EffectNone)
		inv = l.operation(ins, core.OpAnd, []core.Operand{l.value(inv), l.value(mask6)}, 64, core.EffectNone)
		hi := l.operation(ins, core.OpShl, []core.Operand{l.value(source), l.value(c)}, 64, core.EffectNone)
		lo := l.operation(ins, core.OpLShr, []core.Operand{l.value(source), l.value(inv)}, 64, core.EffectNone)
		rot := l.operation(ins, core.OpOr, []core.Operand{l.value(hi), l.value(lo)}, 64, core.EffectNone)
		m := uint64(mI) & 63
		mask := ^uint64(0) >> m
		if name == "rldcr" {
			mask = ^uint64(0) << (63 - m)
		}
		result = l.operation(ins, core.OpAnd, []core.Operand{l.value(rot), l.value(l.constant(ins.address, mask, 64))}, 64, core.EffectNone)
	default:
		return 0, false
	}
	l.writeRegister(ins.address, destination, bits, result)
	l.maybeRecordCR0(ins, result)
	return result, true
}

// selectInstruction lifts ISEL: it chooses between two registers on a condition.
func (l *lifter) selectInstruction(ins instruction) (core.ValueID, bool) {
	arguments := args(ins)
	if len(arguments) != 4 {
		return 0, false
	}
	destination, ok := l.destinationName(arguments[0])
	if !ok {
		return 0, false
	}
	whenTrue, ok := l.readOperand(ins, arguments[1])
	if !ok {
		return 0, false
	}
	whenFalse, ok := l.readOperand(ins, arguments[2])
	if !ok {
		return 0, false
	}
	code, ok := arguments[3].(ppc64asm.CondReg)
	if !ok {
		return 0, false
	}
	condition := l.conditionValue(ins, code)
	bits := l.profile.Bits
	result := l.operation(ins, core.OpSelect, []core.Operand{
		l.value(condition), l.value(whenTrue), l.value(whenFalse),
	}, bits, core.EffectNone)
	l.writeRegister(ins.address, destination, bits, result)
	return result, true
}

// vsxMemory lifts VSX 128-bit load/store pairs (lxvd2x/stxvd2x/lxvw4x/stxvw4x)
// as two 64-bit integer memory accesses into shadow registers vsN_lo/vsN_hi so
// structure/array copies compiled to VSX remain exact and byte-preserving.
func (l *lifter) vsxMemory(ins instruction, name string) bool {
	isLoad := name == "lxvd2x" || name == "lxvw4x"
	isStore := name == "stxvd2x" || name == "stxvw4x"
	if !isLoad && !isStore {
		return false
	}
	arguments := args(ins)
	if len(arguments) < 3 {
		return false
	}
	vreg, ok := l.destinationName(arguments[0])
	if !ok || !isVectorRegister(vreg) {
		return false
	}
	pointer, _, ok := l.memoryAddress(ins, arguments)
	if !ok {
		return false
	}
	loName := vreg + "_lo"
	hiName := vreg + "_hi"
	hiPtr := l.operation(ins, core.OpAdd, []core.Operand{l.value(pointer), l.value(l.constant(ins.address, 8, l.profile.Bits))}, l.profile.Bits, core.EffectNone)
	if isLoad {
		lo := l.loadValue(ins.address, pointer, 64)
		hi := l.loadValue(ins.address, hiPtr, 64)
		l.writeRegister(ins.address, loName, 64, lo)
		l.writeRegister(ins.address, hiName, 64, hi)
	} else {
		lo := l.readRegister(ins.address, loName, 64)
		hi := l.readRegister(ins.address, hiName, 64)
		l.storeValue(ins.address, pointer, lo)
		l.storeValue(ins.address, hiPtr, hi)
	}
	return true
}

// conditionValue materializes one CR field condition.
func (l *lifter) conditionValue(ins instruction, code ppc64asm.CondReg) core.ValueID {
	fieldName := "cr0"
	if int(code) >= 1 {
		fieldName = fmt.Sprintf("cr%d", (int(code)-1)/4)
	}
	var cr core.ValueID
	if fieldName == "cr0" && l.hasFlagsValue {
		cr = l.flagsValue
	} else {
		cr = l.readRegister(ins.address, fieldName, 32)
	}
	cc := ""
	switch (int(code) - 1) % 4 {
	case 0:
		cc = "lt"
	case 1:
		cc = "gt"
	case 2:
		cc = "eq"
	case 3:
		cc = "o"
	default:
		cc = strings.ToLower(code.String())
	}
	return l.operation(ins, core.OpIntrinsic, []core.Operand{
		symbolOperand("cond." + cc), l.value(cr),
	}, 1, core.EffectReadRegister)
}

// hasUpdate reports whether one load or store writes the computed address back
// into its base register. PowerPC marks the immediate form with a trailing "u".
func hasUpdate(op ppc64asm.Op) bool {
	name := opName(op)
	return len(name) > 2 && (strings.HasSuffix(name, "u") || strings.HasSuffix(name, "ux")) &&
		(strings.HasPrefix(name, "st") || strings.HasPrefix(name, "l"))
}

// branchConditionCode returns the comparison a branch tests, as the neutral
// condition code the SSA layer understands. The branch operand names the bit it
// tests and whether it branches on the bit or against it, so the mnemonic alias
// is not needed.
func branchConditionCode(ins instruction) (string, bool) {
	arguments := args(ins)
	if len(arguments) < 2 {
		return "", false
	}
	options, optionsOK := arguments[0].(ppc64asm.Imm)
	field, fieldOK := arguments[1].(ppc64asm.CondReg)
	if !optionsOK || !fieldOK {
		return "", false
	}
	// An options word without bit three takes the branch when the tested bit is
	// clear; with the bit, when it is set.
	if uint32(options)&0x10 != 0 && uint32(options)&0x08 == 0 {
		return "", false
	}
	negated := uint32(options)&0x08 == 0
	switch (int(field) - 1) % 4 {
	case 2:
		if negated {
			return "ne", true
		}
		return "eq", true
	case 0:
		if negated {
			return "ge", true
		}
		return "lt", true
	case 1:
		if negated {
			return "le", true
		}
		return "gt", true
	}
	return "", false
}

// unconditionalBranch reports whether a branch takes its target without reading a
// condition. The options word names the shapes; the plain mnemonics are the common
// spelling.
func unconditionalBranch(ins instruction, name string) bool {
	if name == "b" || name == "ba" {
		return true
	}
	arguments := args(ins)
	if len(arguments) == 0 {
		return false
	}
	options, ok := arguments[0].(ppc64asm.Imm)
	if !ok {
		return false
	}
	// BO == 20 (0b10100: ignore CR and do not decrement CTR) is unconditional.
	// Note BO == 18 (0b10010) is bdz (decrement CTR and branch if zero), NOT unconditional.
	return uint32(options)&0x14 == 0x14
}

// moveRegister copies one register into another. It is the or rA, rS, rS form
// and the architected register move.
func (l *lifter) moveRegister(ins instruction, destination, source ppc64asm.Arg) (core.ValueID, bool) {
	name, ok := l.destinationName(destination)
	if !ok {
		return 0, false
	}
	value, ok := l.readOperand(ins, source)
	if !ok {
		return 0, false
	}
	l.writeRegister(ins.address, name, l.profile.Bits, value)
	l.maybeRecordCR0(ins, value)
	return value, true
}

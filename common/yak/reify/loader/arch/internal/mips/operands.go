package mips

import (
	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// arithmetic lifts the integer ALU instructions. MIPS uses two-operand forms
// for the immediate variants and three-operand forms for the register variants.
func (l *lifter) arithmetic(ins instruction) (core.ValueID, bool) {
	// The named cases below cover forms that are not a plain binary operation,
	// so they are matched before the opcode table.
	bits := l.profile.Bits
	kind, _ := binaryOpcode(ins.op)
	switch ins.op {
	case "addi", "addiu", "daddi", "daddiu", "slti", "sltiu", "andi", "ori", "xori", "lui":
		if len(ins.operands) < 2 {
			return 0, false
		}
		destination := registerName(ins.operands[0].register)
		if ins.op == "lui" {
			value := l.constant(ins.address, uint64(ins.operands[1].immediat)<<16, bits)
			l.writeRegister(ins.address, destination, bits, value)
			return value, true
		}
		if len(ins.operands) != 3 {
			return 0, false
		}
		left := l.readRegister(ins.address, registerName(ins.operands[1].register), bits)
		right := l.constant(ins.address, uint64(ins.operands[2].immediat), bits)
		result := l.operation(ins, kind, []core.Operand{l.value(left), l.value(right)}, bits, core.EffectNone)
		l.writeRegister(ins.address, destination, bits, result)
		return result, true
	case "sll", "srl", "sra", "dsll", "dsrl", "dsra", "dsll32", "dsrl32", "dsra32":
		if len(ins.operands) != 3 {
			return 0, false
		}
		destination := registerName(ins.operands[0].register)
		source := l.readRegister(ins.address, registerName(ins.operands[1].register), bits)
		isWord := bits == 64 && (ins.op == "sll" || ins.op == "srl" || ins.op == "sra")
		opBits := bits
		if isWord {
			opBits = 32
			source = l.operation(ins, core.OpTruncate, []core.Operand{l.value(source)}, 32, core.EffectNone)
		}
		count := l.constant(ins.address, uint64(ins.operands[2].immediat), opBits)
		result := l.operation(ins, kind, []core.Operand{l.value(source), l.value(count)}, opBits, core.EffectNone)
		if isWord {
			result = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(result)}, bits, core.EffectNone)
		}
		l.writeRegister(ins.address, destination, bits, result)
		return result, true
	case "rotr", "drotr", "drotr32":
		if len(ins.operands) != 3 {
			return 0, false
		}
		destination := registerName(ins.operands[0].register)
		source := l.readRegister(ins.address, registerName(ins.operands[1].register), bits)
		isWord := bits == 64 && ins.op == "rotr"
		opBits := bits
		if isWord {
			opBits = 32
			source = l.operation(ins, core.OpTruncate, []core.Operand{l.value(source)}, 32, core.EffectNone)
		}
		c := uint64(ins.operands[2].immediat) & uint64(opBits-1)
		result := source
		if c != 0 {
			lo := l.operation(ins, core.OpLShr, []core.Operand{l.value(source), l.value(l.constant(ins.address, c, opBits))}, opBits, core.EffectNone)
			hi := l.operation(ins, core.OpShl, []core.Operand{l.value(source), l.value(l.constant(ins.address, uint64(opBits)-c, opBits))}, opBits, core.EffectNone)
			result = l.operation(ins, core.OpOr, []core.Operand{l.value(lo), l.value(hi)}, opBits, core.EffectNone)
		}
		if isWord {
			result = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(result)}, bits, core.EffectNone)
		}
		l.writeRegister(ins.address, destination, bits, result)
		return result, true
	case "sllv", "srlv", "srav", "dsllv", "dsrlv", "dsrav":
		if len(ins.operands) != 3 {
			return 0, false
		}
		destination := registerName(ins.operands[0].register)
		source := l.readRegister(ins.address, registerName(ins.operands[1].register), bits)
		count := l.readRegister(ins.address, registerName(ins.operands[2].register), bits)
		isWord := bits == 64 && (ins.op == "sllv" || ins.op == "srlv" || ins.op == "srav")
		opBits := bits
		if isWord {
			opBits = 32
			source = l.operation(ins, core.OpTruncate, []core.Operand{l.value(source)}, 32, core.EffectNone)
			count = l.operation(ins, core.OpTruncate, []core.Operand{l.value(count)}, 32, core.EffectNone)
		}
		mask := l.constant(ins.address, uint64(opBits-1), opBits)
		count = l.operation(ins, core.OpAnd, []core.Operand{l.value(count), l.value(mask)}, opBits, core.EffectNone)
		result := l.operation(ins, kind, []core.Operand{l.value(source), l.value(count)}, opBits, core.EffectNone)
		if isWord {
			result = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(result)}, bits, core.EffectNone)
		}
		l.writeRegister(ins.address, destination, bits, result)
		return result, true
	case "rotrv", "drotrv":
		if len(ins.operands) != 3 {
			return 0, false
		}
		destination := registerName(ins.operands[0].register)
		source := l.readRegister(ins.address, registerName(ins.operands[1].register), bits)
		count := l.readRegister(ins.address, registerName(ins.operands[2].register), bits)
		isWord := bits == 64 && ins.op == "rotrv"
		opBits := bits
		if isWord {
			opBits = 32
			source = l.operation(ins, core.OpTruncate, []core.Operand{l.value(source)}, 32, core.EffectNone)
			count = l.operation(ins, core.OpTruncate, []core.Operand{l.value(count)}, 32, core.EffectNone)
		}
		mask := l.constant(ins.address, uint64(opBits-1), opBits)
		c := l.operation(ins, core.OpAnd, []core.Operand{l.value(count), l.value(mask)}, opBits, core.EffectNone)
		inv := l.operation(ins, core.OpSub, []core.Operand{l.value(l.constant(ins.address, uint64(opBits), opBits)), l.value(c)}, opBits, core.EffectNone)
		inv = l.operation(ins, core.OpAnd, []core.Operand{l.value(inv), l.value(mask)}, opBits, core.EffectNone)
		lo := l.operation(ins, core.OpLShr, []core.Operand{l.value(source), l.value(c)}, opBits, core.EffectNone)
		hi := l.operation(ins, core.OpShl, []core.Operand{l.value(source), l.value(inv)}, opBits, core.EffectNone)
		result := l.operation(ins, core.OpOr, []core.Operand{l.value(lo), l.value(hi)}, opBits, core.EffectNone)
		if isWord {
			result = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(result)}, bits, core.EffectNone)
		}
		l.writeRegister(ins.address, destination, bits, result)
		return result, true
	case "seb", "seh":
		if len(ins.operands) != 2 {
			return 0, false
		}
		destination := registerName(ins.operands[0].register)
		source := l.readRegister(ins.address, registerName(ins.operands[1].register), bits)
		w := uint16(8)
		if ins.op == "seh" {
			w = 16
		}
		narrow := l.operation(ins, core.OpTruncate, []core.Operand{l.value(source)}, w, core.EffectNone)
		result := l.operation(ins, core.OpSignExtend, []core.Operand{l.value(narrow)}, bits, core.EffectNone)
		l.writeRegister(ins.address, destination, bits, result)
		return result, true
	case "mfhi", "mflo":
		if len(ins.operands) != 1 {
			return 0, false
		}
		destination := registerName(ins.operands[0].register)
		register := "hi"
		if ins.op == "mflo" {
			register = "lo"
		}
		value := l.readRegister(ins.address, register, bits)
		l.writeRegister(ins.address, destination, bits, value)
		return value, true
	case "rdhwr":
		// RDHWR reads one hardware register: the thread pointer, the CPU
		// number, or the cycle counter. The hardware register stays a symbol
		// because its value is defined by the platform, not by the program.
		if len(ins.operands) != 2 {
			return 0, false
		}
		destination := registerName(ins.operands[0].register)
		value := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("mips.rdhwr"),
			symbolOperand(registerName(ins.operands[1].register)),
		}, bits, core.EffectReadRegister|core.EffectUnknown)
		l.writeRegister(ins.address, destination, bits, value)
		return value, true
	case "mthi", "mtlo":
		if len(ins.operands) != 1 {
			return 0, false
		}
		value := l.readRegister(ins.address, registerName(ins.operands[0].register), bits)
		register := "hi"
		if ins.op == "mtlo" {
			register = "lo"
		}
		l.writeRegister(ins.address, register, bits, value)
		return value, true
	case "ext", "dext", "dextm", "dextu", "ins", "dins", "dinsm", "dinsu":
		if len(ins.operands) != 4 {
			return 0, false
		}
		destination := registerName(ins.operands[0].register)
		source := l.readRegister(ins.address, registerName(ins.operands[1].register), bits)
		position := ins.operands[2].immediat
		size := ins.operands[3].immediat
		if position < 0 || size <= 0 || position+size > 64 {
			return 0, false
		}
		mask := uint64(1)<<uint(size) - 1
		if size == 64 {
			mask = ^uint64(0)
		}
		shift := l.constant(ins.address, uint64(position), bits)
		if ins.op == "ext" || ins.op == "dext" || ins.op == "dextm" || ins.op == "dextu" {
			shifted := l.operation(ins, core.OpLShr, []core.Operand{l.value(source), l.value(shift)}, bits, core.EffectNone)
			field := l.constant(ins.address, mask, bits)
			result := l.operation(ins, core.OpAnd, []core.Operand{l.value(shifted), l.value(field)}, bits, core.EffectNone)
			l.writeRegister(ins.address, destination, bits, result)
			return result, true
		}
		// INS/DINS keeps the bits outside the field. The masked field is shifted
		// into place and ORed over the cleared destination.
		current := l.readRegister(ins.address, destination, bits)
		cleared := l.operation(ins, core.OpAnd, []core.Operand{l.value(current), l.value(l.constant(ins.address, ^(mask << uint(position)), bits))}, bits, core.EffectNone)
		field := l.operation(ins, core.OpAnd, []core.Operand{l.value(source), l.value(l.constant(ins.address, mask, bits))}, bits, core.EffectNone)
		placed := l.operation(ins, core.OpShl, []core.Operand{l.value(field), l.value(shift)}, bits, core.EffectNone)
		result := l.operation(ins, core.OpOr, []core.Operand{l.value(cleared), l.value(placed)}, bits, core.EffectNone)
		l.writeRegister(ins.address, destination, bits, result)
		return result, true
	case "mult", "multu", "div", "divu", "dmult", "dmultu", "ddiv", "ddivu":
		if len(ins.operands) != 2 {
			return 0, false
		}
		left := l.readRegister(ins.address, registerName(ins.operands[0].register), bits)
		right := l.readRegister(ins.address, registerName(ins.operands[1].register), bits)
		switch ins.op {
		case "div", "divu", "ddiv", "ddivu":
			isWord := bits == 64 && (ins.op == "div" || ins.op == "divu")
			opBits := bits
			lval, rval := left, right
			if isWord {
				opBits = 32
				lval = l.operation(ins, core.OpTruncate, []core.Operand{l.value(left)}, 32, core.EffectNone)
				rval = l.operation(ins, core.OpTruncate, []core.Operand{l.value(right)}, 32, core.EffectNone)
			}
			quot := l.operation(ins, kind, []core.Operand{l.value(lval), l.value(rval)}, opBits, core.EffectNone)
			prod := l.operation(ins, core.OpMul, []core.Operand{l.value(quot), l.value(rval)}, opBits, core.EffectNone)
			rem := l.operation(ins, core.OpSub, []core.Operand{l.value(lval), l.value(prod)}, opBits, core.EffectNone)
			low, high := quot, rem
			if isWord {
				low = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(quot)}, bits, core.EffectNone)
				high = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(rem)}, bits, core.EffectNone)
			}
			l.writeRegister(ins.address, "lo", bits, low)
			l.writeRegister(ins.address, "hi", bits, high)
			return low, true
		case "mult", "multu":
			extOp := core.OpSignExtend
			if ins.op == "multu" {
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
			lo32 := l.operation(ins, core.OpTruncate, []core.Operand{l.value(prod)}, 32, core.EffectNone)
			hiShifted := l.operation(ins, core.OpLShr, []core.Operand{l.value(prod), l.value(l.constant(ins.address, 32, 64))}, 64, core.EffectNone)
			hi32 := l.operation(ins, core.OpTruncate, []core.Operand{l.value(hiShifted)}, 32, core.EffectNone)
			low, high := lo32, hi32
			if bits == 64 {
				low = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(lo32)}, 64, core.EffectNone)
				high = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(hi32)}, 64, core.EffectNone)
			}
			l.writeRegister(ins.address, "lo", bits, low)
			l.writeRegister(ins.address, "hi", bits, high)
			return low, true
		default:
			low := l.operation(ins, kind, []core.Operand{l.value(left), l.value(right)}, bits, core.EffectNone)
			high := l.operation(ins, core.OpIntrinsic, []core.Operand{
				symbolOperand("mips." + ins.op + ".hi"), l.value(left), l.value(right),
			}, bits, core.EffectNone)
			l.writeRegister(ins.address, "lo", bits, low)
			l.writeRegister(ins.address, "hi", bits, high)
			return low, true
		}
	case "madd", "maddu", "msub", "msubu":
		// HI:LO = HI:LO +/- rs * rt, a 32x32->64 product accumulated into the
		// 64-bit pair. MIPS64 keeps each half sign-extended from 32 bits.
		if len(ins.operands) != 2 {
			return 0, false
		}
		left := l.readRegister(ins.address, registerName(ins.operands[0].register), bits)
		right := l.readRegister(ins.address, registerName(ins.operands[1].register), bits)
		extOp := core.OpSignExtend
		if ins.op == "maddu" || ins.op == "msubu" {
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
		hiReg := l.readRegister(ins.address, "hi", bits)
		loReg := l.readRegister(ins.address, "lo", bits)
		hi32 := hiReg
		lo32 := loReg
		if bits == 64 {
			hi32 = l.operation(ins, core.OpTruncate, []core.Operand{l.value(hiReg)}, 32, core.EffectNone)
			lo32 = l.operation(ins, core.OpTruncate, []core.Operand{l.value(loReg)}, 32, core.EffectNone)
		}
		hiWide := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(hi32)}, 64, core.EffectNone)
		loWide := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(lo32)}, 64, core.EffectNone)
		hiShift := l.operation(ins, core.OpShl, []core.Operand{l.value(hiWide), l.value(l.constant(ins.address, 32, 64))}, 64, core.EffectNone)
		acc := l.operation(ins, core.OpOr, []core.Operand{l.value(hiShift), l.value(loWide)}, 64, core.EffectNone)
		accKind := core.OpAdd
		if ins.op == "msub" || ins.op == "msubu" {
			accKind = core.OpSub
		}
		updated := l.operation(ins, accKind, []core.Operand{l.value(acc), l.value(prod)}, 64, core.EffectNone)
		newLo := l.operation(ins, core.OpTruncate, []core.Operand{l.value(updated)}, 32, core.EffectNone)
		upper := l.operation(ins, core.OpLShr, []core.Operand{l.value(updated), l.value(l.constant(ins.address, 32, 64))}, 64, core.EffectNone)
		newHi := l.operation(ins, core.OpTruncate, []core.Operand{l.value(upper)}, 32, core.EffectNone)
		if bits == 64 {
			newLo = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(newLo)}, 64, core.EffectNone)
			newHi = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(newHi)}, 64, core.EffectNone)
		}
		l.writeRegister(ins.address, "lo", bits, newLo)
		l.writeRegister(ins.address, "hi", bits, newHi)
		return newLo, true
	case "mul":
		// MIPS32r2/MIPS64r2 MUL writes the low 32 bits of the product,
		// sign-extended on a 64-bit core. HI and LO are unpredictable.
		if len(ins.operands) != 3 || bits != 64 {
			break
		}
		destination := registerName(ins.operands[0].register)
		left := l.operation(ins, core.OpTruncate, []core.Operand{l.value(l.readRegister(ins.address, registerName(ins.operands[1].register), bits))}, 32, core.EffectNone)
		right := l.operation(ins, core.OpTruncate, []core.Operand{l.value(l.readRegister(ins.address, registerName(ins.operands[2].register), bits))}, 32, core.EffectNone)
		product := l.operation(ins, core.OpMul, []core.Operand{l.value(left), l.value(right)}, 32, core.EffectNone)
		result := l.operation(ins, core.OpSignExtend, []core.Operand{l.value(product)}, bits, core.EffectNone)
		l.writeRegister(ins.address, destination, bits, result)
		return result, true
	case "movz", "movn":
		if len(ins.operands) != 3 {
			return 0, false
		}
		destination := registerName(ins.operands[0].register)
		source := l.readRegister(ins.address, registerName(ins.operands[1].register), bits)
		condReg := l.readRegister(ins.address, registerName(ins.operands[2].register), bits)
		oldVal := l.readRegister(ins.address, destination, bits)
		zero := l.constant(ins.address, 0, bits)
		cond := l.operation(ins, core.OpEqual, []core.Operand{l.value(condReg), l.value(zero)}, 1, core.EffectNone)
		if ins.op == "movn" {
			cond = l.operation(ins, core.OpNot, []core.Operand{l.value(cond)}, 1, core.EffectNone)
		}
		result := l.operation(ins, core.OpSelect, []core.Operand{l.value(cond), l.value(source), l.value(oldVal)}, bits, core.EffectNone)
		l.writeRegister(ins.address, destination, bits, result)
		return result, true
	case "movt", "movf":
		// Floating-point conditional move keeps its FP flag opaque.
		if len(ins.operands) != 3 {
			return 0, false
		}
		destination := registerName(ins.operands[0].register)
		source := l.readRegister(ins.address, registerName(ins.operands[1].register), bits)
		condition := l.readRegister(ins.address, registerName(ins.operands[2].register), bits)
		result := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("mips." + ins.op), l.value(source), l.value(condition),
		}, bits, core.EffectReadRegister)
		l.writeRegister(ins.address, destination, bits, result)
		return result, true
	case "clz", "clo", "dclz", "dclo":
		if len(ins.operands) != 2 {
			return 0, false
		}
		destination := registerName(ins.operands[0].register)
		source := l.readRegister(ins.address, registerName(ins.operands[1].register), bits)
		result := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("mips." + ins.op), l.value(source),
		}, bits, core.EffectNone)
		l.writeRegister(ins.address, destination, bits, result)
		return result, true
	}

	kind, ok := binaryOpcode(ins.op)
	if !ok {
		return 0, false
	}
	if len(ins.operands) < 2 {
		return 0, false
	}
	destination := registerName(ins.operands[0].register)
	left := l.readRegister(ins.address, registerName(ins.operands[1].register), bits)
	var right core.ValueID
	if len(ins.operands) >= 3 {
		right = l.readRegister(ins.address, registerName(ins.operands[2].register), bits)
	} else {
		right = left
	}
	result := l.operation(ins, kind, []core.Operand{l.value(left), l.value(right)}, bits, core.EffectNone)
	if ins.op == "nor" {
		result = l.operation(ins, core.OpNot, []core.Operand{l.value(result)}, bits, core.EffectNone)
	}
	l.writeRegister(ins.address, destination, bits, result)
	return result, true
}

func binaryOpcode(name string) (core.Opcode, bool) {
	switch name {
	case "add", "addu", "addi", "addiu", "dadd", "daddu", "daddi", "daddiu":
		return core.OpAdd, true
	case "sub", "subu", "dsub", "dsubu":
		return core.OpSub, true
	case "and", "andi":
		return core.OpAnd, true
	case "or", "ori", "nor":
		return core.OpOr, true
	case "xor", "xori":
		return core.OpXor, true
	case "sll", "sllv", "dsll", "dsllv", "dsll32":
		return core.OpShl, true
	case "srl", "srlv", "dsrl", "dsrlv", "dsrl32":
		return core.OpLShr, true
	case "sra", "srav", "dsra", "dsrav", "dsra32":
		return core.OpAShr, true
	case "slt", "slti":
		return core.OpSLess, true
	case "sltu", "sltiu":
		return core.OpULess, true
	case "mult", "multu", "mul", "madd", "maddu", "msub", "msubu", "dmult", "dmultu":
		return core.OpMul, true
	case "div", "ddiv":
		return core.OpSDiv, true
	case "divu", "ddivu":
		return core.OpUDiv, true
	}
	return "", false
}

// load lifts the integer and floating-point loads. MIPS keeps the destination,
// the displacement and the base register in that order.
func (l *lifter) load(ins instruction) {
	bits := l.profile.Bits
	if len(ins.operands) < 2 {
		l.unsupported(ins)
		return
	}
	destination := registerName(ins.operands[0].register)
	memory := ins.operands[1]
	if memory.kind != operandMemory {
		l.unsupported(ins)
		return
	}
	pointer := l.addressFromBase(ins, registerName(memory.base), memory.immediat)
	switch ins.op {
	case "ldl", "ldr", "lwl", "lwr":
		is64 := ins.op == "ldl" || ins.op == "ldr"
		isLeft := ins.op == "ldl" || ins.op == "lwl"
		partner := "ldr"
		if !isLeft && is64 {
			partner = "ldl"
		} else if isLeft && !is64 {
			partner = "lwr"
		} else if !isLeft && !is64 {
			partner = "lwl"
		}
		emitFull := isLeft
		if l.byteOrder != core.BigEndian {
			emitFull = !isLeft
		}
		loadBits := uint16(32)
		if is64 {
			loadBits = 64
		}
		if emitFull {
			wasDeferred := l.pendingUnaligned[destination] == "defer:"+partner
			value := l.loadValue(ins.address, pointer, loadBits)
			if !is64 && bits > 32 {
				value = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(value)}, bits, core.EffectNone)
			}
			l.writeRegister(ins.address, destination, bits, value)
			if !wasDeferred {
				l.pendingUnaligned[destination] = "emit:" + ins.op
			}
			return
		}
		if l.pendingUnaligned[destination] == "emit:"+partner {
			delete(l.pendingUnaligned, destination)
			l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
			return
		}
		l.pendingUnaligned[destination] = "defer:" + ins.op
		l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
		return
	}
	width := accessWidth(ins.op, l.profile)
	if isFloatOpcode(ins.op) {
		value := l.newValue(core.TypeFloat, width)
		l.emit(core.OpLoad, []core.Operand{l.value(pointer)}, []core.Value{value}, nil, core.EffectReadMemory, ins.address)
		l.emit(core.OpWriteRegister, []core.Operand{
			{Kind: core.OperandRegister, Type: value.Type, Name: destination}, l.value(value.ID),
		}, nil, nil, core.EffectWriteRegister, ins.address)
		return
	}
	value := l.loadValue(ins.address, pointer, width)
	if isSignExtendingLoad(ins.op) {
		value = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(value)}, bits, core.EffectNone)
	} else if width < bits {
		value = l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(value)}, bits, core.EffectNone)
	}
	l.writeRegister(ins.address, destination, bits, value)
}

// store lifts the integer and floating-point stores.
func (l *lifter) store(ins instruction) {
	if len(ins.operands) < 2 {
		l.unsupported(ins)
		return
	}
	source := registerName(ins.operands[0].register)
	memory := ins.operands[1]
	if memory.kind != operandMemory {
		l.unsupported(ins)
		return
	}
	pointer := l.addressFromBase(ins, registerName(memory.base), memory.immediat)
	switch ins.op {
	case "sdl", "sdr", "swl", "swr":
		is64 := ins.op == "sdl" || ins.op == "sdr"
		isLeft := ins.op == "sdl" || ins.op == "swl"
		partner := "sdr"
		if !isLeft && is64 {
			partner = "sdl"
		} else if isLeft && !is64 {
			partner = "swr"
		} else if !isLeft && !is64 {
			partner = "swl"
		}
		emitFull := isLeft
		if l.byteOrder != core.BigEndian {
			emitFull = !isLeft
		}
		storeBits := uint16(32)
		if is64 {
			storeBits = 64
		}
		key := "store:" + source
		if emitFull {
			wasDeferred := l.pendingUnaligned[key] == "defer:"+partner
			value := l.readRegister(ins.address, source, l.profile.Bits)
			if storeBits < l.profile.Bits {
				value = l.operation(ins, core.OpTruncate, []core.Operand{l.value(value)}, storeBits, core.EffectNone)
			}
			l.storeValue(ins.address, pointer, value)
			if wasDeferred {
				delete(l.pendingUnaligned, key)
			} else {
				l.pendingUnaligned[key] = "emit:" + ins.op
			}
			return
		}
		if l.pendingUnaligned[key] == "emit:"+partner {
			delete(l.pendingUnaligned, key)
			l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
			return
		}
		l.pendingUnaligned[key] = "defer:" + ins.op
		l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
		return
	}
	if isFloatOpcode(ins.op) {
		value := l.newValue(core.TypeFloat, accessWidth(ins.op, l.profile))
		l.emit(core.OpReadRegister, []core.Operand{{
			Kind: core.OperandRegister, Type: value.Type, Name: source,
		}}, []core.Value{value}, nil, core.EffectReadRegister, ins.address)
		l.storeValue(ins.address, pointer, value.ID)
		return
	}
	value := l.readRegister(ins.address, source, l.profile.Bits)
	width := accessWidth(ins.op, l.profile)
	if width > 0 && width < l.profile.Bits {
		value = l.operation(ins, core.OpTruncate, []core.Operand{l.value(value)}, width, core.EffectNone)
	}
	l.storeValue(ins.address, pointer, value)
}

// accessWidth returns the memory access width of one load or store.
func accessWidth(name string, profile Profile) uint16 {
	switch name {
	case "lb", "lbu", "sb":
		return 8
	case "lh", "lhu", "sh":
		return 16
	case "lw", "lwu", "sw", "ll", "sc", "lwc1", "swc1":
		return 32
	case "ld", "sd", "lld", "scd", "ldc1", "sdc1":
		return 64
	default:
		return profile.Bits
	}
}

func isSignExtendingLoad(name string) bool {
	switch name {
	case "lb", "lh", "lw", "ld", "ll", "lld":
		return true
	}
	return false
}

func isFloatOpcode(name string) bool {
	switch name {
	case "lwc1", "swc1", "ldc1", "sdc1", "mfc1", "mtc1", "cfc1", "ctc1":
		return true
	}
	return false
}

// call lifts JAL and JALR. The return address (PC + 8, after the delay slot)
// goes to the link register.
func (l *lifter) call(ins instruction) {
	name := ins.op
	retAddr := ins.address + uint64(ins.size) + delaySlotSize(ins.op)
	// BAL is the always-taken form of BGEZAL: it carries an immediate target and
	// writes the link register, so it is a call and not an indirect one.
	if name == "jal" || name == "bal" {
		target, _ := branchTarget(ins)
		l.emit(core.OpCall, []core.Operand{pointerOperand(target, l.profile.Bits)}, nil, nil,
			core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
		l.writeRegister(ins.address, "ra", l.profile.Bits, l.constant(ins.address, retAddr, l.profile.Bits))
		return
	}
	// JALR <rd>, <rs>: the target is the register value.
	destination := "ra"
	target := ins.operands[0].register
	if len(ins.operands) >= 2 {
		destination = registerName(ins.operands[0].register)
		target = ins.operands[1].register
	}
	pointer := l.pointerFrom(ins.address, l.readRegister(ins.address, registerName(target), l.profile.Bits))
	l.emit(core.OpCall, []core.Operand{l.value(pointer)}, nil, nil,
		core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
	l.writeRegister(ins.address, destination, l.profile.Bits, l.constant(ins.address, retAddr, l.profile.Bits))
}

// jump lifts J and JR.
func (l *lifter) jump(ins instruction) {
	if ins.op == "jr" {
		target := ins.operands[0].register
		if registerName(target) == "ra" {
			l.emit(core.OpReturn, nil, nil, nil, core.EffectMayTrap|core.EffectUnknown, ins.address)
			return
		}
		pointer := l.pointerFrom(ins.address, l.readRegister(ins.address, registerName(target), l.profile.Bits))
		l.emit(core.OpJump, []core.Operand{l.value(pointer)}, nil, nil, core.EffectUnknown, ins.address)
		return
	}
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

type branchKind uint8

const (
	branchConditional branchKind = iota
	branchAlwaysJump
	branchNeverTake
)

type preparedBranch struct {
	kind      branchKind
	condition core.ValueID
	target    uint64
}

// prepareBranch reads branch operands and computes the condition BEFORE any
// delay slot runs so delay-slot register updates cannot corrupt the predicate.
func (l *lifter) prepareBranch(ins instruction) (preparedBranch, bool) {
	target, ok := branchTarget(ins)
	if !ok {
		return preparedBranch{}, false
	}
	// The COP1 branches test a floating-point condition and take only the
	// target; the condition flag itself lives in the FP control register.
	if len(ins.operands) == 1 && ins.operands[0].kind == operandImmediate {
		condition := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("mips." + ins.op + ".condition"),
		}, 1, core.EffectReadRegister|core.EffectUnknown)
		return preparedBranch{kind: branchConditional, condition: condition, target: target}, true
	}
	if len(ins.operands) < 2 {
		return preparedBranch{}, false
	}
	bits := l.profile.Bits
	name := ins.op
	// beq $zero, $zero, target is the assembler's spelling of an unconditional
	// branch, and bne $x, $x never branches. Treating either as a real comparison
	// produces an always-true or always-false If, not a conditional branch.
	if (name == "beq" || name == "beql") && sameRegister(ins.operands[0], ins.operands[1]) {
		return preparedBranch{kind: branchAlwaysJump, target: target}, true
	}
	if (name == "bne" || name == "bnel") && sameRegister(ins.operands[0], ins.operands[1]) {
		return preparedBranch{kind: branchNeverTake, target: target}, true
	}
	left := l.readRegister(ins.address, registerName(ins.operands[0].register), bits)
	var right core.ValueID
	if len(ins.operands) == 3 {
		right = l.readRegister(ins.address, registerName(ins.operands[1].register), bits)
	} else {
		right = l.constant(ins.address, 0, bits)
	}
	lhs, rhs := left, right
	kind := core.OpEqual
	negated := false
	switch name {
	case "beq", "beql":
		kind = core.OpEqual
	case "bne", "bnel":
		kind = core.OpEqual
		negated = true
	case "bltz", "bltzl", "bltzal", "bltzall":
		// left < 0
		kind = core.OpSLess
	case "bgez", "bgezl", "bgezal", "bgezall":
		// left >= 0  <=>  !(left < 0)
		kind = core.OpSLess
		negated = true
	case "bgtz", "bgtzl":
		// left > 0  <=>  0 < left
		kind = core.OpSLess
		lhs, rhs = right, left
	case "blez", "blezl":
		// left <= 0  <=>  !(0 < left)
		kind = core.OpSLess
		lhs, rhs = right, left
		negated = true
	default:
		kind = core.OpEqual
	}
	condition := l.operation(ins, kind, []core.Operand{l.value(lhs), l.value(rhs)}, 1, core.EffectNone)
	if negated {
		condition = l.operation(ins, core.OpNot, []core.Operand{l.value(condition)}, 1, core.EffectNone)
	}
	return preparedBranch{kind: branchConditional, condition: condition, target: target}, true
}

func (l *lifter) emitPreparedBranch(ins instruction, p preparedBranch) {
	switch p.kind {
	case branchAlwaysJump:
		l.emitBranchlessJump(ins, p.target)
	case branchNeverTake:
		l.emitFallthroughOnly(ins)
	default:
		l.emitBranch(ins, p.condition, p.target)
	}
}

// branch lifts the conditional branches. MIPS keeps the target as the last
// operand.
func (l *lifter) branch(ins instruction) {
	prepared, ok := l.prepareBranch(ins)
	if !ok {
		l.unsupported(ins)
		return
	}
	l.emitPreparedBranch(ins, prepared)
}

// emitBranchlessJump writes a branch whose condition is always true as a plain
// jump. The delay slot still runs first; the caller lifts it before this
// instruction.
func (l *lifter) emitBranchlessJump(ins instruction, target uint64) {
	if block, ok := l.blockIDs[target]; ok {
		l.emit(core.OpJump, nil, nil, []core.BlockID{block}, core.EffectNone, ins.address)
		return
	}
	l.emit(core.OpJump, []core.Operand{pointerOperand(target, l.profile.Bits)}, nil, nil, core.EffectUnknown, ins.address)
}

// emitFallthroughOnly writes a branch that never branches as a jump to the next
// block, so the block keeps one successor.
func (l *lifter) emitFallthroughOnly(ins instruction) {
	next := ins.address + uint64(ins.size) + delaySlotSize(ins.op)
	if block, ok := l.blockIDs[next]; ok {
		l.emit(core.OpJump, nil, nil, []core.BlockID{block}, core.EffectNone, ins.address)
		return
	}
	l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
}

// sameRegister reports whether two operands name the same register.
func sameRegister(left, right operand) bool {
	if left.kind != operandRegister || right.kind != operandRegister {
		return false
	}
	return left.register == right.register
}

// emitBranch writes one branch with both successors.
func (l *lifter) emitBranch(ins instruction, condition core.ValueID, target uint64) {
	targets := []core.BlockID{}
	if block, ok := l.blockIDs[target]; ok {
		targets = append(targets, block)
	}
	// The delay slot runs before the branch decides, so the fall-through block
	// starts after it, not at it.
	next := ins.address + uint64(ins.size) + delaySlotSize(ins.op)
	if block, ok := l.blockIDs[next]; ok && !containsBlock(targets, block) {
		targets = append(targets, block)
	}
	effects := core.EffectNone
	if len(targets) == 0 {
		effects = core.EffectUnknown
	}
	l.emit(core.OpBranch, []core.Operand{l.value(condition)}, nil, targets, effects, ins.address)
}

func pointerOperand(value uint64, bits uint16) core.Operand {
	return core.Operand{
		Kind:    core.OperandConstant,
		Type:    core.ValueType{Kind: core.TypePointer, Bits: bits},
		Literal: literal(value, bits),
	}
}

// system lifts synchronization, cache and trap instructions.
func (l *lifter) system(ins instruction) {
	if ins.op == "syscall" {
		// Linux MIPS O32/N64 syscall ABI: v0 = nr, a0..a3 (+ t0,t1 on N64) = args, v0 = return, a3 = error flag.
		bits := l.profile.Bits
		sym := "mips.syscall"
		nr := l.readRegister(ins.address, "v0", bits)
		a0 := l.readRegister(ins.address, "a0", bits)
		a1 := l.readRegister(ins.address, "a1", bits)
		a2 := l.readRegister(ins.address, "a2", bits)
		a3 := l.readRegister(ins.address, "a3", bits)
		var a4, a5 core.ValueID
		if bits == 64 {
			sym = "mips64.syscall"
			a4 = l.readRegister(ins.address, "t0", bits)
			a5 = l.readRegister(ins.address, "t1", bits)
		} else {
			a4 = l.constant(ins.address, 0, bits)
			a5 = l.constant(ins.address, 0, bits)
		}
		ret := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand(sym),
			l.value(nr), l.value(a0), l.value(a1), l.value(a2),
			l.value(a3), l.value(a4), l.value(a5),
		}, bits, core.EffectCall|core.EffectReadMemory|core.EffectWriteMemory|core.EffectMayTrap|core.EffectUnknown)
		l.writeRegister(ins.address, "v0", bits, ret)
		l.writeRegister(ins.address, "a3", bits, l.constant(ins.address, 0, bits))
		return
	}
	effects := core.EffectUnknown
	switch ins.op {
	case "break", "sdbbp", "teq", "tne", "tlt", "tltu", "tge", "tgeu":
		effects |= core.EffectMayTrap | core.EffectCall
	case "sync", "cache", "pref":
		effects |= core.EffectReadMemory | core.EffectWriteMemory
	}
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("mips." + ins.op)}, nil, nil, effects, ins.address)
}

// float lifts one floating-point instruction as an opaque register operation.
func (l *lifter) float(ins instruction) {
	operands := []core.Operand{symbolOperand("mips." + ins.op)}
	var results []core.Value
	effects := core.EffectNone
	for index, item := range ins.operands {
		if item.kind != operandRegister {
			continue
		}
		name := registerName(item.register)
		bits := uint16(64)
		if l.profile.Bits == 32 {
			bits = 32
		}
		if index == 0 {
			value := l.newValue(core.TypeFloat, bits)
			results = append(results, value)
			operands = append(operands, core.Operand{Kind: core.OperandRegister, Type: value.Type, Name: name})
			effects |= core.EffectWriteRegister
			continue
		}
		operands = append(operands, core.Operand{
			Kind: core.OperandRegister,
			Type: core.ValueType{Kind: core.TypeFloat, Bits: bits},
			Name: name,
		})
		effects |= core.EffectReadRegister
	}
	l.emit(core.OpIntrinsic, operands, results, nil, effects|core.EffectUnknown, ins.address)
}

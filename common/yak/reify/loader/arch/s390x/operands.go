package s390x

import (
	"fmt"

	"golang.org/x/arch/s390x/s390xasm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// memory lifts one instruction with a memory operand: a load when the first
// operand is a register and the mnemonic starts with l, a store when it starts
// with st, and an opaque operation otherwise.
func (l *lifter) memory(ins instruction, base, index string, displacement int64) {
	arguments := args(ins.inst)
	name := nameOf(ins.inst.Op)
	pointer := l.addressFromBase(ins, base, index, displacement)
	if isStoreImmediate(name) {
		// The move and store-immediate forms carry no destination register.
		value, ok := l.storeSource(ins)
		if !ok {
			l.unsupported(ins)
			return
		}
		l.storeValue(ins.address, pointer, value)
		return
	}
	switch name {
	case "ni", "niy", "oi", "oiy", "xi", "xiy":
		if raw, ok := storeImmediateRaw(ins); ok {
			oldVal := l.loadValue(ins.address, pointer, 8)
			imm := l.constant(ins.address, uint64(byte(raw)), 8)
			op := core.OpAnd
			switch name {
			case "oi", "oiy":
				op = core.OpOr
			case "xi", "xiy":
				op = core.OpXor
			}
			res := l.operation(ins, op, []core.Operand{l.value(oldVal), l.value(imm)}, 8, core.EffectNone)
			l.storeValue(ins.address, pointer, res)
			flags := l.operation(ins, core.OpIntrinsic, []core.Operand{
				symbolOperand(core.FlagsIntrinsicPrefix + "nz"), l.value(res),
			}, 2, core.EffectNone)
			l.writeRegister(ins.address, "cc", 2, flags)
			return
		}
	case "cli", "cliy":
		if raw, ok := storeImmediateRaw(ins); ok {
			oldVal := l.loadValue(ins.address, pointer, 8)
			lhs := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(oldVal)}, 32, core.EffectNone)
			rhs := l.constant(ins.address, uint64(byte(raw)), 32)
			flags := l.operation(ins, core.OpIntrinsic, []core.Operand{
				symbolOperand(core.FlagsIntrinsicPrefix + "cmplw"), l.value(lhs), l.value(rhs),
			}, 2, core.EffectNone)
			l.writeRegister(ins.address, "cc", 2, flags)
			return
		}
	case "tm", "tmy":
		if raw, ok := storeImmediateRaw(ins); ok {
			oldVal := l.loadValue(ins.address, pointer, 8)
			imm := l.constant(ins.address, uint64(byte(raw)), 8)
			flags := l.operation(ins, core.OpIntrinsic, []core.Operand{
				symbolOperand(core.FlagsIntrinsicPrefix + "tm"), l.value(oldVal), l.value(imm),
			}, 2, core.EffectNone)
			l.writeRegister(ins.address, "cc", 2, flags)
			return
		}
	}
	register, bits, ok := firstRegister(arguments)
	if !ok {
		l.unsupported(ins)
		return
	}
	switch {
	case name == "stmg" || name == "stm" || name == "stmy" || name == "lmg" || name == "lm" || name == "lmy":
		// Store/load multiple transfers the inclusive register range R1..R3
		// (wrapping mod 16) to/from consecutive 8-byte (64-bit) or 4-byte
		// (32-bit) slots starting at base+displacement.
		var regArgs []s390xasm.Reg
		for _, arg := range arguments {
			if reg, isReg := arg.(s390xasm.Reg); isReg && reg >= s390xasm.R0 && reg <= s390xasm.R15 {
				regArgs = append(regArgs, reg)
				if len(regArgs) == 2 {
					break
				}
			}
		}
		if len(regArgs) < 2 {
			l.unsupported(ins)
			return
		}
		startIdx := int(regArgs[0] - s390xasm.R0)
		endIdx := int(regArgs[1] - s390xasm.R0)
		stride := int64(8)
		slotBits := uint16(64)
		if name == "stm" || name == "stmy" || name == "lm" || name == "lmy" {
			stride = 4
			slotBits = 32
		}
		storing := isStore(name)
		for step, r := 0, startIdx; step < 16; step++ {
			regName, regBits, regOK := registerName(s390xasm.R0 + s390xasm.Reg(r))
			if regOK {
				slotPtr := l.addressFromBase(ins, base, index, displacement+int64(step)*stride)
				if storing {
					val := l.readRegister(ins.address, regName, regBits)
					if slotBits < regBits {
						val = l.operation(ins, core.OpTruncate, []core.Operand{l.value(val)}, slotBits, core.EffectNone)
					}
					l.storeValue(ins.address, slotPtr, val)
				} else {
					loaded := l.loadValue(ins.address, slotPtr, slotBits)
					val := loaded
					if slotBits < regBits {
						val = l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(loaded)}, regBits, core.EffectNone)
					}
					l.writeRegister(ins.address, regName, regBits, val)
				}
			}
			if r == endIdx {
				break
			}
			r = (r + 1) & 15
		}
	case name == "la" || name == "lay":
		// Load Address computes the effective address without reading memory.
		l.writeRegister(ins.address, register, bits, pointer)
	case isStore(name):
		value, ok := l.storeSource(ins)
		if !ok {
			l.unsupported(ins)
			return
		}
		if w := loadWidth(name); w > 0 && w < bits {
			value = l.operation(ins, core.OpTruncate, []core.Operand{l.value(value)}, w, core.EffectNone)
		}
		l.storeValue(ins.address, pointer, value)
	case isLoad(name) && register != "":
		width := loadWidth(name)
		if width == 0 || width > bits {
			width = bits
		}
		loaded := l.loadValue(ins.address, pointer, width)
		value := loaded
		// The sign and zero extending loads widen a narrow value.
		if width < bits {
			kind := core.OpZeroExtend
			if signedLoad(name) {
				kind = core.OpSignExtend
			}
			value = l.operation(ins, kind, []core.Operand{l.value(loaded)}, bits, core.EffectNone)
		}
		l.writeRegister(ins.address, register, bits, value)
	default:
		// Handle memory-operand compares and binary ALU operations directly
		// (e.g. a/ag/s/sg/n/ng/o/og/x/xg/ms/msg/c/cl/cg/clg).
		if isCompareRegister(name) {
			left := l.readRegister(ins.address, register, bits)
			w := loadWidth(name)
			if w == 0 {
				w = bits
			}
			right := l.loadValue(ins.address, pointer, w)
			if w < bits {
				ext := core.OpZeroExtend
				if !isUnsignedCompare(name) {
					ext = core.OpSignExtend
				}
				right = l.operation(ins, ext, []core.Operand{l.value(right)}, bits, core.EffectNone)
			}
			cmpLeft, cmpRight := left, right
			if is32BitCompare(name) && bits == 64 {
				cmpLeft = l.operation(ins, core.OpTruncate, []core.Operand{l.value(left)}, 32, core.EffectNone)
				cmpRight = l.operation(ins, core.OpTruncate, []core.Operand{l.value(right)}, 32, core.EffectNone)
			}
			flags := l.operation(ins, core.OpIntrinsic, []core.Operand{
				symbolOperand(core.FlagsIntrinsicPrefix + compareFlagName(name)), l.value(cmpLeft), l.value(cmpRight),
			}, 2, core.EffectNone)
			l.writeRegister(ins.address, "cc", 2, flags)
			return
		}
		if kind, okBin := binaryOpcode(name); okBin {
			left := l.readRegister(ins.address, register, bits)
			w := memALUWidth(name, bits)
			right := l.loadValue(ins.address, pointer, w)
			if w < bits {
				ext := core.OpZeroExtend
				if isSignedMemALU(name) {
					ext = core.OpSignExtend
				}
				right = l.operation(ins, ext, []core.Operand{l.value(right)}, bits, core.EffectNone)
			}
			res := l.operation(ins, kind, []core.Operand{l.value(left), l.value(right)}, bits, core.EffectNone)
			l.writeRegister(ins.address, register, bits, res)
			return
		}
		// Fallback for unmodeled memory ALU forms.
		operands := []core.Operand{symbolOperand("s390x." + name), l.value(pointer)}
		for position, arg := range arguments {
			if position == 0 {
				continue
			}
			if operand, ok := l.rawOperand(ins, arg); ok {
				operands = append(operands, operand)
			}
		}
		result := l.operation(ins, core.OpIntrinsic, operands, bits, core.EffectReadMemory|core.EffectUnknown)
		l.writeRegister(ins.address, register, bits, result)
	}
}

// isStoreImmediate reports whether the mnemonic writes a constant into memory:
// MVI, MVHI, MVGHI and the moves.
func isStoreImmediate(name string) bool {
	switch name {
	case "mvi", "mviy", "mvhi", "mvhhi", "mvghi", "xc", "nc", "oc",
		"clc", "tr", "trt", "mvcle", "mvpg":
		return true
	}
	return false
}

// moveCharacters lowers MVC D1(L,B1), D2(B2) (opcode 0xD2) into exact memory
// loads and stores of L = I+1 bytes. Overlapping forward copies go byte-by-byte
// per z/Architecture semantics.
func (l *lifter) moveCharacters(ins instruction) bool {
	if ins.size != 6 || ins.encoded[0] != 0xd2 {
		return false
	}
	nBytes := int(ins.encoded[1]) + 1
	b1 := ins.encoded[2] >> 4
	d1 := int64(uint16(ins.encoded[2]&0x0f)<<8 | uint16(ins.encoded[3]))
	b2 := ins.encoded[4] >> 4
	d2 := int64(uint16(ins.encoded[4]&0x0f)<<8 | uint16(ins.encoded[5]))
	baseName := func(b byte) string {
		if b == 0 {
			return ""
		}
		return fmt.Sprintf("r%d", b)
	}
	dstBase := baseName(b1)
	srcBase := baseName(b2)
	if dstBase == srcBase && d1 > d2 && d1 < d2+int64(nBytes) {
		for off := int64(0); off < int64(nBytes); off++ {
			srcPtr := l.addressFromBase(ins, srcBase, "", d2+off)
			dstPtr := l.addressFromBase(ins, dstBase, "", d1+off)
			val := l.loadValue(ins.address, srcPtr, 8)
			l.storeValue(ins.address, dstPtr, val)
		}
		return true
	}
	off := int64(0)
	for rem := nBytes; rem > 0; {
		var chunk int64
		switch {
		case rem >= 8:
			chunk = 8
		case rem >= 4:
			chunk = 4
		case rem >= 2:
			chunk = 2
		default:
			chunk = 1
		}
		srcPtr := l.addressFromBase(ins, srcBase, "", d2+off)
		dstPtr := l.addressFromBase(ins, dstBase, "", d1+off)
		val := l.loadValue(ins.address, srcPtr, uint16(chunk*8))
		l.storeValue(ins.address, dstPtr, val)
		off += chunk
		rem -= int(chunk)
	}
	return true
}

// storeSource materializes the value one store writes: the register operand when
// there is one, otherwise the immediate.
func (l *lifter) storeSource(ins instruction) (core.ValueID, bool) {
	name := nameOf(ins.inst.Op)
	for _, arg := range args(ins.inst) {
		if register, ok := arg.(s390xasm.Reg); ok {
			name, bits, ok := registerName(register)
			if !ok {
				continue
			}
			return l.readRegister(ins.address, name, bits), true
		}
	}
	// MVHI and MVGHI sign-extend their halfword immediate to the store width.
	// Storing the raw halfword instead turns -1 into 65535.
	if bits, signed := storeImmediateWidth(name); signed {
		if raw, ok := storeImmediateRaw(ins); ok {
			return l.constant(ins.address, uint64(int64(int16(uint16(raw)))), bits), true
		}
	}
	if value, ok := l.immediateValue(ins, append([]s390xasm.Arg{nil}, args(ins.inst)...), addressBits); ok {
		return value, true
	}
	// A move writes a byte, halfword or word count, which stays opaque.
	return l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand("s390x." + name)},
		8, core.EffectUnknown), true
}

// storeImmediateWidth returns the width one store-immediate form writes, and
// whether its halfword immediate is sign-extended to that width.
func storeImmediateWidth(name string) (uint16, bool) {
	switch name {
	case "mvi", "mviy":
		return 8, false
	case "mvhhi":
		return 16, false
	case "mvhi":
		return 32, true
	case "mvghi":
		return 64, true
	}
	return 0, false
}

// storeImmediateRaw returns the immediate operand of a store-immediate form as
// the encoded integer.
func storeImmediateRaw(ins instruction) (int64, bool) {
	for _, arg := range args(ins.inst) {
		switch value := arg.(type) {
		case s390xasm.Sign8:
			return int64(int8(value)), true
		case s390xasm.Sign16:
			return int64(int16(value)), true
		case s390xasm.Sign32:
			return int64(int32(value)), true
		case s390xasm.Imm:
			return int64(uint32(value)), true
		case s390xasm.RegIm16:
			return 2 * int64(int16(value)), true
		case s390xasm.RegIm32:
			return 2 * int64(int32(value)), true
		case s390xasm.RegIm12:
			return 2 * int64(int16(value)), true
		case s390xasm.RegIm24:
			return 2 * int64(int32(value)), true
		}
	}
	return 0, false
}

// loadWidth returns the width of the value a load/store transfers, or zero when the
// load moves a full 64-bit register.
func loadWidth(name string) uint16 {
	switch name {
	case "lb", "lby", "llc", "ic", "icy", "icm", "stc", "stcy", "lgb", "lgby", "llgc", "llgcy":
		return 8
	case "lh", "lhy", "llh", "sth", "sthy", "lgh", "lghy", "llgh", "llghy", "llch", "ch", "clh":
		return 16
	case "ly", "l", "lt", "lgf", "lgfy", "llgf", "llgfy", "ltgf",
		"st", "sty", "c", "cl", "cy", "cly":
		return 32
	case "lg", "ltg", "stg", "cg", "clg":
		return 64
	}
	return 0
}

func memALUWidth(name string, defaultBits uint16) uint16 {
	switch name {
	case "ah", "ahy", "sh", "shy", "mh", "mhy":
		return 16
	case "a", "ay", "al", "aly", "agf", "algf", "s", "sy", "sl", "sly", "sgf", "slgf",
		"n", "ny", "o", "oy", "x", "xy", "ms", "msy", "msgf", "m":
		return 32
	case "ag", "alg", "sg", "slg", "ng", "og", "xg", "msg":
		return 64
	}
	return defaultBits
}

func isSignedMemALU(name string) bool {
	switch name {
	case "agf", "sgf", "msgf", "ah", "ahy", "sh", "shy", "mh", "mhy":
		return true
	}
	return false
}

// signedLoad reports whether a load sign-extends.
func signedLoad(name string) bool {
	switch name {
	case "lb", "lby", "lh", "lhy", "lgb", "lgby", "lgh", "lghy", "lgf", "lgfy", "lgfr", "ltgf", "ltgfr":
		return true
	default:
		return false
	}
}

func isUnsignedCompare(name string) bool {
	switch name {
	case "clgr", "clr", "clg", "cly", "cl", "clh", "cli", "clfi", "clgi", "clgfi", "clhi", "clgf", "clgfr":
		return true
	}
	return false
}

func is32BitCompare(name string) bool {
	switch name {
	case "cr", "clr", "cy", "cly", "c", "cl", "chi", "clhi", "cfi", "clfi", "ch", "clh", "ci", "cli":
		return true
	}
	return false
}

func compareFlagName(name string) string {
	if isUnsignedCompare(name) {
		if is32BitCompare(name) {
			return "cmplw"
		}
		return "cmpld"
	}
	return "cmp"
}

// registers lifts one register-only instruction: a binary or unary ALU
// operation, a compare, or an opaque operation.
func (l *lifter) registers(ins instruction) (core.ValueID, bool) {
	arguments := args(ins.inst)
	name := nameOf(ins.inst.Op)
	bits := addressBits
	if len(arguments) == 0 {
		return 0, false
	}
	// A compare writes the condition code and nothing else.
	if isCompareRegister(name) {
		if len(arguments) < 2 {
			return 0, false
		}
		left, ok := l.sourceValue(ins, arguments[0], addressBits)
		if !ok {
			return 0, false
		}
		right, ok := l.sourceValue(ins, arguments[len(arguments)-1], addressBits)
		if !ok {
			return 0, false
		}
		if is32BitCompare(name) && addressBits == 64 {
			left = l.operation(ins, core.OpTruncate, []core.Operand{l.value(left)}, 32, core.EffectNone)
			right = l.operation(ins, core.OpTruncate, []core.Operand{l.value(right)}, 32, core.EffectNone)
		}
		flags := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand(core.FlagsIntrinsicPrefix + compareFlagName(name)), l.value(left), l.value(right),
		}, 2, core.EffectNone)
		l.writeRegister(ins.address, "cc", 2, flags)
		return flags, true
	}
	// Register-pair multiply/divide: mlr (32x32->64 unsigned in R1:R1+1),
	// dlr (64/32 unsigned -> rem in R1, quot in R1+1), dlgr (128/64 unsigned),
	// dsgfr (64/32 signed -> rem in R1, quot in R1+1), dsgr (64/64 signed).
	if name == "mlr" || name == "mlgr" || name == "dlr" || name == "dlgr" || name == "dsgfr" || name == "dsgr" {
		if len(arguments) >= 2 {
			if r1, ok1 := arguments[0].(s390xasm.Reg); ok1 && r1 >= s390xasm.R0 && r1 < s390xasm.R15 {
				hiName, _, okHi := registerName(r1)
				loName, _, okLo := registerName(r1 + 1)
				r2Val, ok2 := l.sourceValue(ins, arguments[1], addressBits)
				if okHi && okLo && ok2 {
					switch name {
					case "mlgr":
						// R1:R1+1 = R1+1 * R2 as an unsigned 128-bit product.
						a := l.readRegister(ins.address, loName, 64)
						lo := l.operation(ins, core.OpMul, []core.Operand{l.value(a), l.value(r2Val)}, 64, core.EffectNone)
						hi := l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand("s390x.mulhu"), l.value(a), l.value(r2Val)}, 64, core.EffectNone)
						l.writeRegister(ins.address, hiName, 64, hi)
						l.writeRegister(ins.address, loName, 64, lo)
						return lo, true
					case "mlr":
						a := l.operation(ins, core.OpTruncate, []core.Operand{l.value(l.readRegister(ins.address, loName, 64))}, 32, core.EffectNone)
						b := l.operation(ins, core.OpTruncate, []core.Operand{l.value(r2Val)}, 32, core.EffectNone)
						aw := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(a)}, 64, core.EffectNone)
						bw := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(b)}, 64, core.EffectNone)
						prod := l.operation(ins, core.OpMul, []core.Operand{l.value(aw), l.value(bw)}, 64, core.EffectNone)
						lo32 := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(l.operation(ins, core.OpTruncate, []core.Operand{l.value(prod)}, 32, core.EffectNone))}, 64, core.EffectNone)
						hi32 := l.operation(ins, core.OpLShr, []core.Operand{l.value(prod), l.value(l.constant(ins.address, 32, 64))}, 64, core.EffectNone)
						l.writeRegister(ins.address, hiName, 64, hi32)
						l.writeRegister(ins.address, loName, 64, lo32)
						return lo32, true
					case "dlr":
						hi32 := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(l.operation(ins, core.OpTruncate, []core.Operand{l.value(l.readRegister(ins.address, hiName, 64))}, 32, core.EffectNone))}, 64, core.EffectNone)
						lo32 := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(l.operation(ins, core.OpTruncate, []core.Operand{l.value(l.readRegister(ins.address, loName, 64))}, 32, core.EffectNone))}, 64, core.EffectNone)
						dividend := l.operation(ins, core.OpOr, []core.Operand{
							l.value(l.operation(ins, core.OpShl, []core.Operand{l.value(hi32), l.value(l.constant(ins.address, 32, 64))}, 64, core.EffectNone)),
							l.value(lo32),
						}, 64, core.EffectNone)
						divisor := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(l.operation(ins, core.OpTruncate, []core.Operand{l.value(r2Val)}, 32, core.EffectNone))}, 64, core.EffectNone)
						quot := l.operation(ins, core.OpUDiv, []core.Operand{l.value(dividend), l.value(divisor)}, 64, core.EffectNone)
						prod := l.operation(ins, core.OpMul, []core.Operand{l.value(quot), l.value(divisor)}, 64, core.EffectNone)
						rem := l.operation(ins, core.OpSub, []core.Operand{l.value(dividend), l.value(prod)}, 64, core.EffectNone)
						q32 := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(l.operation(ins, core.OpTruncate, []core.Operand{l.value(quot)}, 32, core.EffectNone))}, 64, core.EffectNone)
						r32 := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(l.operation(ins, core.OpTruncate, []core.Operand{l.value(rem)}, 32, core.EffectNone))}, 64, core.EffectNone)
						l.writeRegister(ins.address, hiName, 64, r32)
						l.writeRegister(ins.address, loName, 64, q32)
						return q32, true
					case "dlgr":
						dividend := l.readRegister(ins.address, loName, 64)
						quot := l.operation(ins, core.OpUDiv, []core.Operand{l.value(dividend), l.value(r2Val)}, 64, core.EffectNone)
						prod := l.operation(ins, core.OpMul, []core.Operand{l.value(quot), l.value(r2Val)}, 64, core.EffectNone)
						rem := l.operation(ins, core.OpSub, []core.Operand{l.value(dividend), l.value(prod)}, 64, core.EffectNone)
						l.writeRegister(ins.address, hiName, 64, rem)
						l.writeRegister(ins.address, loName, 64, quot)
						return quot, true
					case "dsgfr":
						dividend := l.readRegister(ins.address, loName, 64)
						divisor := l.operation(ins, core.OpSignExtend, []core.Operand{l.value(l.operation(ins, core.OpTruncate, []core.Operand{l.value(r2Val)}, 32, core.EffectNone))}, 64, core.EffectNone)
						quot := l.operation(ins, core.OpSDiv, []core.Operand{l.value(dividend), l.value(divisor)}, 64, core.EffectNone)
						prod := l.operation(ins, core.OpMul, []core.Operand{l.value(quot), l.value(divisor)}, 64, core.EffectNone)
						rem := l.operation(ins, core.OpSub, []core.Operand{l.value(dividend), l.value(prod)}, 64, core.EffectNone)
						l.writeRegister(ins.address, hiName, 64, rem)
						l.writeRegister(ins.address, loName, 64, quot)
						return quot, true
					case "dsgr":
						dividend := l.readRegister(ins.address, loName, 64)
						quot := l.operation(ins, core.OpSDiv, []core.Operand{l.value(dividend), l.value(r2Val)}, 64, core.EffectNone)
						prod := l.operation(ins, core.OpMul, []core.Operand{l.value(quot), l.value(r2Val)}, 64, core.EffectNone)
						rem := l.operation(ins, core.OpSub, []core.Operand{l.value(dividend), l.value(prod)}, 64, core.EffectNone)
						l.writeRegister(ins.address, hiName, 64, rem)
						l.writeRegister(ins.address, loName, 64, quot)
						return quot, true
					}
				}
			}
		}
	}
	// Extract Access Register (ear): track GCC/Clang Linux s390x TLS sequence
	// `ear %rX, %a0; sllg %rX, %rX, 32; ear %rX, %a1` -> tls.base.
	if name == "ear" && len(arguments) >= 2 {
		dst, dstBits, okD := firstRegister(arguments)
		if okD {
			if srcReg, okS := arguments[1].(s390xasm.Reg); okS {
				if srcReg == s390xasm.A0 {
					if l.earA0 == nil {
						l.earA0 = make(map[string]bool)
					}
					l.earA0[dst] = true
					delete(l.earShifted, dst)
					hi := l.constant(ins.address, 0, dstBits)
					l.writeRegister(ins.address, dst, dstBits, hi)
					return hi, true
				}
				if srcReg == s390xasm.A1 && l.earShifted[dst] {
					delete(l.earShifted, dst)
					tls := l.newValue(core.TypePointer, addressBits)
					l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(core.TLSBaseIntrinsic)}, []core.Value{tls}, nil, core.EffectReadRegister, ins.address)
					l.writeRegister(ins.address, dst, dstBits, tls.ID)
					return tls.ID, true
				}
			}
		}
	}
	// Load and Test Register (ltr, ltgr, ltgfr): copy/extend and set CC vs 0.
	if (name == "ltr" || name == "ltgr" || name == "ltgfr") && len(arguments) >= 2 {
		dst, dstBits, okD := firstRegister(arguments)
		src, okS := l.sourceValue(ins, arguments[1], dstBits)
		if okD && okS {
			var res, cmpVal core.ValueID
			switch name {
			case "ltr":
				val32 := l.operation(ins, core.OpTruncate, []core.Operand{l.value(src)}, 32, core.EffectNone)
				cmpVal = val32
				if dstBits == 64 {
					cur := l.readRegister(ins.address, dst, 64)
					kept := l.operation(ins, core.OpAnd, []core.Operand{l.value(cur), l.value(l.constant(ins.address, 0xffffffff00000000, 64))}, 64, core.EffectNone)
					res = l.operation(ins, core.OpOr, []core.Operand{l.value(kept), l.value(l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(val32)}, 64, core.EffectNone))}, 64, core.EffectNone)
				} else {
					res = val32
				}
			case "ltgfr":
				val32 := l.operation(ins, core.OpTruncate, []core.Operand{l.value(src)}, 32, core.EffectNone)
				res = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(val32)}, dstBits, core.EffectNone)
				cmpVal = res
			default: // ltgr
				res = src
				cmpVal = res
			}
			l.writeRegister(ins.address, dst, dstBits, res)
			cmpBits := dstBits
			if name == "ltr" {
				cmpBits = 32
			}
			flags := l.operation(ins, core.OpIntrinsic, []core.Operand{
				symbolOperand(core.FlagsIntrinsicPrefix + "cmp"), l.value(cmpVal), l.value(l.constant(ins.address, 0, cmpBits)),
			}, 2, core.EffectNone)
			l.writeRegister(ins.address, "cc", 2, flags)
			return res, true
		}
	}
	// Load on Condition (locr, locgr): R1 = cond(M3) ? R2 : R1.
	if (name == "locr" || name == "locgr") && len(arguments) >= 3 {
		dst, dstBits, okD := firstRegister(arguments)
		src, okS := l.sourceValue(ins, arguments[1], dstBits)
		if okD && okS {
			mask := l.conditionMask(ins)
			cname := conditionName(mask)
			if cname == "" {
				l.writeRegister(ins.address, dst, dstBits, src)
				return src, true
			}
			cur := l.readRegister(ins.address, dst, dstBits)
			cond := l.operation(ins, core.OpIntrinsic, []core.Operand{
				symbolOperand("cond." + cname), l.value(l.readRegister(ins.address, "cc", 2)),
			}, 1, core.EffectReadRegister)
			var res core.ValueID
			if name == "locr" && dstBits == 64 {
				s32 := l.operation(ins, core.OpTruncate, []core.Operand{l.value(src)}, 32, core.EffectNone)
				c32 := l.operation(ins, core.OpTruncate, []core.Operand{l.value(cur)}, 32, core.EffectNone)
				sel32 := l.operation(ins, core.OpSelect, []core.Operand{l.value(cond), l.value(s32), l.value(c32)}, 32, core.EffectNone)
				kept := l.operation(ins, core.OpAnd, []core.Operand{l.value(cur), l.value(l.constant(ins.address, 0xffffffff00000000, 64))}, 64, core.EffectNone)
				res = l.operation(ins, core.OpOr, []core.Operand{l.value(kept), l.value(l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(sel32)}, 64, core.EffectNone))}, 64, core.EffectNone)
			} else {
				res = l.operation(ins, core.OpSelect, []core.Operand{l.value(cond), l.value(src), l.value(cur)}, dstBits, core.EffectNone)
			}
			l.writeRegister(ins.address, dst, dstBits, res)
			return res, true
		}
	}
	// Load complement (lcr / lcgr): two's complement negate.
	if (name == "lcr" || name == "lcgr") && len(arguments) >= 2 {
		destination, destinationBits, ok := firstRegister(arguments)
		if ok {
			src, okS := l.sourceValue(ins, arguments[1], destinationBits)
			if okS {
				var res core.ValueID
				if name == "lcr" && destinationBits == 64 {
					s32 := l.operation(ins, core.OpTruncate, []core.Operand{l.value(src)}, 32, core.EffectNone)
					n32 := l.operation(ins, core.OpNeg, []core.Operand{l.value(s32)}, 32, core.EffectNone)
					res = l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(n32)}, 64, core.EffectNone)
				} else {
					res = l.operation(ins, core.OpNeg, []core.Operand{l.value(src)}, destinationBits, core.EffectNone)
				}
				l.writeRegister(ins.address, destination, destinationBits, res)
				return res, true
			}
		}
	}
	// The two-register loads move one register into another. They have to be
	// routed before the unary forms, which read the destination in place: a
	// move that ignores its source register is worse than no lift at all.
	if source, width, ok := moveForm(name, arguments); ok {
		destination, destinationBits, ok := firstRegister(arguments)
		if !ok {
			return 0, false
		}
		value, ok := l.readRegisterValue(ins, source, destinationBits)
		if !ok {
			return 0, false
		}
		result := value
		if width != 0 && width < destinationBits {
			narrow := l.operation(ins, core.OpTruncate, []core.Operand{l.value(value)}, width, core.EffectNone)
			kind := core.OpZeroExtend
			if signExtending(name) {
				kind = core.OpSignExtend
			}
			result = l.operation(ins, kind, []core.Operand{l.value(narrow)}, destinationBits, core.EffectNone)
		}
		l.writeRegister(ins.address, destination, destinationBits, result)
		return result, true
	}
	kind, isBinary := binaryOpcode(name)
	if isBinary && len(arguments) >= 2 {
		destination, destinationBits, ok := firstRegister(arguments)
		if !ok {
			return 0, false
		}
		// Distinct three-operand forms (ark, agrk, srk, sgrk, nrk, ngrk, ork, ogrk,
		// xrk, xgrk, alrk, algrk, slrk, slgrk) compute R1 = R2 op R3.
		var left core.ValueID
		if len(arguments) >= 3 {
			left, ok = l.sourceValue(ins, arguments[1], destinationBits)
		} else {
			left, ok = l.readRegisterValue(ins, destination, destinationBits)
		}
		if !ok {
			return 0, false
		}
		right, ok := l.sourceValue(ins, lastSource(arguments), destinationBits)
		if !ok {
			return 0, false
		}
		result := l.operation(ins, kind, []core.Operand{l.value(left), l.value(right)}, destinationBits, core.EffectNone)
		l.writeRegister(ins.address, destination, destinationBits, result)
		return result, true
	}
	// The single-register forms operate on the first operand: shifts, clears
	// and the load-address family.
	if isUnaryForm(name) {
		destination, destinationBits, ok := firstRegister(arguments)
		if !ok {
			return 0, false
		}
		value, ok := l.readRegisterValue(ins, destination, destinationBits)
		if !ok {
			return 0, false
		}
		result := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("s390x." + name), l.value(value),
		}, destinationBits, core.EffectNone)
		l.writeRegister(ins.address, destination, destinationBits, result)
		return result, true
	}
	_ = bits
	return 0, false
}

// isUnaryForm reports whether the mnemonic transforms its first operand in
// place. The compilers emit these for sign and zero extension and for the
// shift-and-mask forms.
func isUnaryForm(name string) bool {
	switch name {
	case "lnr", "lpr", "lcr", "lcgr", "lngr", "lpgr",
		"sllg", "srlg", "srag", "sllk", "srlk", "srak", "rll", "rllg",
		"risbg", "risbgn", "risblg", "risbhg", "rxsbg", "rosbg", "rnsbg":
		return true
	}
	return false
}

// lastSource returns the source operand of one ALU form. The three-register
// forms write the result into the third operand, so the source is the last
// register rather than the first.
func lastSource(arguments []s390xasm.Arg) s390xasm.Arg {
	for index := len(arguments) - 1; index >= 1; index-- {
		if _, ok := arguments[index].(s390xasm.Reg); ok {
			return arguments[index]
		}
	}
	if len(arguments) > 1 {
		return arguments[1]
	}
	return nil
}

// binaryOpcode maps an s390x ALU mnemonic to a LowIR opcode. The z/Architecture
// names the register forms with an r suffix, so the table lists the base names
// and the caller strips the suffix.
func binaryOpcode(name string) (core.Opcode, bool) {
	switch name {
	case "agrk", "ark", "ar", "agr", "ag", "agf", "algf", "ah", "ahy", "a", "ay", "al", "aly", "alg",
		"alr", "algr", "alrk", "algrk", "alc", "alcr", "alcg", "alcgr":
		return core.OpAdd, true
	case "sgrk", "srk", "sr", "sgr", "sg", "sgf", "slgf", "sh", "shy", "s", "sy", "sl", "sly", "slg",
		"slr", "slgr", "slrk", "slgrk":
		return core.OpSub, true
	case "msr", "msgr", "ms", "msy", "msg", "msgf", "mh", "mhy", "mr", "mgr", "m":
		return core.OpMul, true
	case "dsr", "dsgr", "dr", "dgr", "dlr", "dlgr", "d":
		return core.OpSDiv, true
	case "ngrk", "nrk", "nr", "ngr", "ng", "n", "ny":
		return core.OpAnd, true
	case "ogrk", "ork", "or", "ogr", "og", "o", "oy":
		return core.OpOr, true
	case "xgrk", "xrk", "xr", "xgr", "xg", "x", "xy":
		return core.OpXor, true
	}
	return "", false
}

// firstRegister returns the name and width of the first register operand.
func firstRegister(arguments []s390xasm.Arg) (string, uint16, bool) {
	for _, arg := range arguments {
		if register, ok := arg.(s390xasm.Reg); ok {
			return registerName(register)
		}
	}
	return "", 0, false
}

// readRegisterValue reads one register into a value.
func (l *lifter) readRegisterValue(ins instruction, name string, bits uint16) (core.ValueID, bool) {
	if name == "" {
		return 0, false
	}
	return l.readRegister(ins.address, name, bits), true
}

// sourceValue materializes one operand as a value: a register, an immediate or
// an absolute memory reference.
func (l *lifter) sourceValue(ins instruction, arg s390xasm.Arg, bits uint16) (core.ValueID, bool) {
	switch value := arg.(type) {
	case s390xasm.Reg:
		name, width, ok := registerName(value)
		if !ok {
			return 0, false
		}
		if width == 0 {
			width = bits
		}
		return l.readRegister(ins.address, name, width), true
	case s390xasm.Sign8:
		return l.constant(ins.address, uint64(int64(int8(value))), bits), true
	case s390xasm.Sign16:
		return l.constant(ins.address, uint64(int64(int16(value))), bits), true
	case s390xasm.Sign32:
		return l.constant(ins.address, uint64(int64(int32(value))), bits), true
	case s390xasm.Imm:
		return l.constant(ins.address, uint64(uint32(value)), bits), true
	case s390xasm.RegIm16:
		return l.pointerConstant(ins.address, ins.address+2*uint64(int16(value))), true
	case s390xasm.RegIm32:
		return l.pointerConstant(ins.address, ins.address+2*uint64(int32(value))), true
	default:
		return 0, false
	}
}

// moveForm returns the source register of a two-register load. Only the loads
// that copy or extend a value are listed; the negate and absolute forms are
// arithmetic and belong to the unary path.
func moveForm(name string, arguments []s390xasm.Arg) (string, uint16, bool) {
	width := uint16(0)
	switch name {
	case "lgr", "lr", "ldr", "lfer":
	case "lgfr", "llgfr":
		width = 32
	case "lgbr", "llgcr", "lbr", "llcr":
		width = 8
	case "lghr", "lhr", "llghr", "llhr", "llgtr":
		width = 16
	default:
		return "", 0, false
	}
	if len(arguments) < 2 {
		return "", 0, false
	}
	register, ok := arguments[len(arguments)-1].(s390xasm.Reg)
	if !ok {
		return "", 0, false
	}
	source, _, ok := registerName(register)
	if !ok {
		return "", 0, false
	}
	return source, width, true
}

// signExtending reports whether one extension form sign-extends. The logical
// forms carry an extra l and zero-extend.
func signExtending(name string) bool {
	switch name {
	case "lgfr", "lgbr", "lbr", "lghr", "lhr":
		return true
	}
	return false
}

// isCompareRegister reports whether one mnemonic compares two registers or a
// register with memory and sets the condition code. The compare-and-branch forms
// are handled by the branch path, which fuses the comparison with the branch.
func isCompareRegister(name string) bool {
	switch name {
	case "cgr", "clgr", "cr", "clr", "cg", "clg", "cy", "cly", "c", "cl",
		"chi", "cghi", "ch", "clh", "cli", "clfi", "clgi", "cfi", "cgfi", "clgfi":
		return true
	}
	return false
}

// s390xMask64 builds the 64-bit IBM big-endian bitmask with 1s from startBit to
// endBit inclusive (bit 0 = MSB bit 63, bit 63 = LSB bit 0; wraps if start > end).
func s390xMask64(startBit, endBit uint64) uint64 {
	startBit &= 63
	endBit &= 63
	left := ^uint64(0) >> startBit
	right := ^uint64(0) << (63 - endBit)
	if startBit <= endBit {
		return left & right
	}
	return left | right
}

// rotateOrInsert lowers rll, rllg, risbg, and risbgn into exact LowIR rotates,
// shifts, and bitfield masks.
func (l *lifter) rotateOrInsert(ins instruction) (core.ValueID, bool) {
	name := nameOf(ins.inst.Op)
	arguments := args(ins.inst)
	switch name {
	case "rll", "rllg":
		if len(arguments) < 3 {
			return 0, false
		}
		dst, dstBits, ok := firstRegister(arguments)
		if !ok {
			return 0, false
		}
		src, ok := l.sourceValue(ins, arguments[1], dstBits)
		if !ok {
			return 0, false
		}
		// Count is D2 + (B2 if B2 != R0).
		var disp uint64
		var baseRegName string
		for _, a := range arguments[2:] {
			switch v := a.(type) {
			case s390xasm.Disp20:
				disp = uint64(v)
			case s390xasm.Disp12:
				disp = uint64(v)
			case s390xasm.Base:
				if rn, okB := baseRegisterName(v); okB {
					baseRegName = rn
				}
			case s390xasm.Reg:
				if v != s390xasm.R0 {
					if rn, _, okR := registerName(v); okR {
						baseRegName = rn
					}
				}
			}
		}
		opBits := uint16(64)
		if name == "rll" {
			opBits = 32
			src = l.operation(ins, core.OpTruncate, []core.Operand{l.value(src)}, 32, core.EffectNone)
		}
		var rot core.ValueID
		if baseRegName == "" {
			c := disp & uint64(opBits-1)
			if c == 0 {
				rot = src
			} else {
				hi := l.operation(ins, core.OpShl, []core.Operand{l.value(src), l.value(l.constant(ins.address, c, opBits))}, opBits, core.EffectNone)
				lo := l.operation(ins, core.OpLShr, []core.Operand{l.value(src), l.value(l.constant(ins.address, uint64(opBits)-c, opBits))}, opBits, core.EffectNone)
				rot = l.operation(ins, core.OpOr, []core.Operand{l.value(hi), l.value(lo)}, opBits, core.EffectNone)
			}
		} else {
			bVal := l.readRegister(ins.address, baseRegName, dstBits)
			cnt := bVal
			if disp != 0 {
				cnt = l.operation(ins, core.OpAdd, []core.Operand{l.value(bVal), l.value(l.constant(ins.address, disp, dstBits))}, dstBits, core.EffectNone)
			}
			if opBits == 32 && dstBits == 64 {
				cnt = l.operation(ins, core.OpTruncate, []core.Operand{l.value(cnt)}, 32, core.EffectNone)
			}
			mask := l.constant(ins.address, uint64(opBits-1), opBits)
			c := l.operation(ins, core.OpAnd, []core.Operand{l.value(cnt), l.value(mask)}, opBits, core.EffectNone)
			inv := l.operation(ins, core.OpSub, []core.Operand{l.value(l.constant(ins.address, uint64(opBits), opBits)), l.value(c)}, opBits, core.EffectNone)
			inv = l.operation(ins, core.OpAnd, []core.Operand{l.value(inv), l.value(mask)}, opBits, core.EffectNone)
			hi := l.operation(ins, core.OpShl, []core.Operand{l.value(src), l.value(c)}, opBits, core.EffectNone)
			lo := l.operation(ins, core.OpLShr, []core.Operand{l.value(src), l.value(inv)}, opBits, core.EffectNone)
			rot = l.operation(ins, core.OpOr, []core.Operand{l.value(hi), l.value(lo)}, opBits, core.EffectNone)
		}
		res := rot
		if name == "rll" && dstBits == 64 {
			res = l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(rot)}, 64, core.EffectNone)
		}
		l.writeRegister(ins.address, dst, dstBits, res)
		return res, true
	case "risbg", "risbgn", "risblg", "risbhg":
		if len(arguments) < 5 {
			return 0, false
		}
		dst, dstBits, ok := firstRegister(arguments)
		if !ok {
			return 0, false
		}
		src, ok := l.sourceValue(ins, arguments[1], dstBits)
		if !ok {
			return 0, false
		}
		readImmByte := func(arg s390xasm.Arg) (uint64, bool) {
			switch v := arg.(type) {
			case s390xasm.Imm:
				return uint64(v), true
			case s390xasm.Sign8:
				return uint64(uint8(v)), true
			case s390xasm.Sign16:
				return uint64(uint16(v)), true
			case s390xasm.Sign32:
				return uint64(uint32(v)), true
			}
			return 0, false
		}
		i3, ok3 := readImmByte(arguments[2])
		i4, ok4 := readImmByte(arguments[3])
		i5, ok5 := readImmByte(arguments[4])
		if !ok3 || !ok4 || !ok5 {
			return 0, false
		}
		startBit := i3 & 63
		endBit := i4 & 63
		zeroRest := (i4 & 0x80) != 0
		rotAmt := i5 & 63
		var mask uint64
		if name == "risblg" {
			mask = s390xMask64(32+(i3&31), 32+(i4&31))
		} else if name == "risbhg" {
			mask = s390xMask64(i3&31, i4&31)
		} else {
			mask = s390xMask64(startBit, endBit)
		}

		var res core.ValueID
		if zeroRest && rotAmt > 0 && startBit <= endBit && endBit == 63-rotAmt {
			// Pure masked left shift: (src & (mask >> rotAmt)) << rotAmt.
			preMask := mask >> rotAmt
			base := src
			if preMask != ^uint64(0) {
				base = l.operation(ins, core.OpAnd, []core.Operand{l.value(src), l.value(l.constant(ins.address, preMask, 64))}, 64, core.EffectNone)
			}
			res = l.operation(ins, core.OpShl, []core.Operand{l.value(base), l.value(l.constant(ins.address, rotAmt, 64))}, 64, core.EffectNone)
		} else if zeroRest && rotAmt > 0 && startBit == 64-rotAmt && endBit == 63 {
			// Pure logical right shift: src >> (64 - rotAmt).
			res = l.operation(ins, core.OpLShr, []core.Operand{l.value(src), l.value(l.constant(ins.address, 64-rotAmt, 64))}, 64, core.EffectNone)
		} else {
			rot := src
			if rotAmt != 0 {
				hi := l.operation(ins, core.OpShl, []core.Operand{l.value(src), l.value(l.constant(ins.address, rotAmt, 64))}, 64, core.EffectNone)
				lo := l.operation(ins, core.OpLShr, []core.Operand{l.value(src), l.value(l.constant(ins.address, 64-rotAmt, 64))}, 64, core.EffectNone)
				rot = l.operation(ins, core.OpOr, []core.Operand{l.value(hi), l.value(lo)}, 64, core.EffectNone)
			}
			selected := rot
			if mask != ^uint64(0) {
				selected = l.operation(ins, core.OpAnd, []core.Operand{l.value(rot), l.value(l.constant(ins.address, mask, 64))}, 64, core.EffectNone)
			}
			if zeroRest {
				res = selected
			} else {
				cur := l.readRegister(ins.address, dst, 64)
				kept := l.operation(ins, core.OpAnd, []core.Operand{l.value(cur), l.value(l.constant(ins.address, ^mask, 64))}, 64, core.EffectNone)
				res = l.operation(ins, core.OpOr, []core.Operand{l.value(selected), l.value(kept)}, 64, core.EffectNone)
			}
		}
		l.writeRegister(ins.address, dst, dstBits, res)
		return res, true
	case "rxsbg", "rosbg", "rnsbg":
		// R1 = R1 op (rotl(R2, I5) masked to bits I3..I4); bits outside the
		// mask keep R1. The T bit of I3 makes it a test that only sets CC.
		if len(arguments) < 5 {
			return 0, false
		}
		dst, dstBits, ok := firstRegister(arguments)
		if !ok {
			return 0, false
		}
		src, ok := l.sourceValue(ins, arguments[1], dstBits)
		if !ok {
			return 0, false
		}
		i3, ok3 := s390xImmByte(arguments[2])
		i4, ok4 := s390xImmByte(arguments[3])
		i5, ok5 := s390xImmByte(arguments[4])
		if !ok3 || !ok4 || !ok5 {
			return 0, false
		}
		testOnly := i3&0x80 != 0
		mask := s390xMask64(i3&63, i4&63)
		rotAmt := i5 & 63
		rot := src
		if rotAmt != 0 {
			hi := l.operation(ins, core.OpShl, []core.Operand{l.value(src), l.value(l.constant(ins.address, rotAmt, 64))}, 64, core.EffectNone)
			lo := l.operation(ins, core.OpLShr, []core.Operand{l.value(src), l.value(l.constant(ins.address, 64-rotAmt, 64))}, 64, core.EffectNone)
			rot = l.operation(ins, core.OpOr, []core.Operand{l.value(hi), l.value(lo)}, 64, core.EffectNone)
		}
		cur := l.readRegister(ins.address, dst, 64)
		var res core.ValueID
		switch name {
		case "rnsbg":
			keep := l.operation(ins, core.OpOr, []core.Operand{l.value(rot), l.value(l.constant(ins.address, ^mask, 64))}, 64, core.EffectNone)
			res = l.operation(ins, core.OpAnd, []core.Operand{l.value(cur), l.value(keep)}, 64, core.EffectNone)
		case "rosbg":
			selected := l.operation(ins, core.OpAnd, []core.Operand{l.value(rot), l.value(l.constant(ins.address, mask, 64))}, 64, core.EffectNone)
			res = l.operation(ins, core.OpOr, []core.Operand{l.value(cur), l.value(selected)}, 64, core.EffectNone)
		default:
			selected := l.operation(ins, core.OpAnd, []core.Operand{l.value(rot), l.value(l.constant(ins.address, mask, 64))}, 64, core.EffectNone)
			res = l.operation(ins, core.OpXor, []core.Operand{l.value(cur), l.value(selected)}, 64, core.EffectNone)
		}
		// CC is 0 when the selected bits of the result are zero, else 1.
		tested := l.operation(ins, core.OpAnd, []core.Operand{l.value(res), l.value(l.constant(ins.address, mask, 64))}, 64, core.EffectNone)
		flags := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand(core.FlagsIntrinsicPrefix + "tst"), l.value(tested), l.value(tested),
		}, 2, core.EffectNone)
		l.writeRegister(ins.address, "cc", 2, flags)
		if testOnly {
			return flags, true
		}
		l.writeRegister(ins.address, dst, dstBits, res)
		return res, true
	}
	return 0, false
}

// s390xImmByte reads one rotate-and-select immediate operand.
func s390xImmByte(arg s390xasm.Arg) (uint64, bool) {
	switch v := arg.(type) {
	case s390xasm.Imm:
		return uint64(v) & 0xff, true
	case s390xasm.Sign8:
		return uint64(uint8(v)), true
	case s390xasm.Sign16:
		return uint64(uint16(v)) & 0xff, true
	case s390xasm.Sign32:
		return uint64(uint32(v)) & 0xff, true
	}
	return 0, false
}

// shiftOpcode maps one shift mnemonic to its LowIR operation.
func shiftOpcode(name string) (core.Opcode, bool) {
	switch name {
	case "sllg", "sllk", "sll":
		return core.OpShl, true
	case "srlg", "srlk", "srl":
		return core.OpLShr, true
	case "srag", "srak", "sra":
		return core.OpAShr, true
	}
	return "", false
}

// shift lifts one shift form. 32-bit shifts (sll/srl/sra/sllk/srlk/srak) operate
// strictly on the low 32 bits so high 32 bits never leak into bit 31 on right shifts.
func (l *lifter) shift(ins instruction) (core.ValueID, bool) {
	name := nameOf(ins.inst.Op)
	kind, ok := shiftOpcode(name)
	if !ok {
		return 0, false
	}
	arguments := args(ins.inst)
	if len(arguments) < 2 {
		return 0, false
	}
	destination, destinationBits, ok := firstRegister(arguments)
	if !ok {
		return 0, false
	}
	// Three-operand forms (sllg/srlg/srag/sllk/srlk/srak) take R1, R3, D2(B2);
	// two-operand forms (sll/srl/sra) take R1, D2(B2).
	isThreeOp := name == "sllg" || name == "srlg" || name == "srag" || name == "sllk" || name == "srlk" || name == "srak"
	sourceArgument := arguments[0]
	countArgs := arguments[1:]
	if isThreeOp && len(arguments) >= 3 {
		sourceArgument = arguments[1]
		countArgs = arguments[2:]
	}
	source, ok := l.sourceValue(ins, sourceArgument, destinationBits)
	if !ok {
		return 0, false
	}
	is32Bit := name == "sll" || name == "srl" || name == "sra" || name == "sllk" || name == "srlk" || name == "srak"
	opBits := destinationBits
	if is32Bit && destinationBits == 64 {
		opBits = 32
		source = l.operation(ins, core.OpTruncate, []core.Operand{l.value(source)}, 32, core.EffectNone)
	}
	count, ok := l.shiftCountFrom(ins, countArgs, opBits)
	if !ok {
		return 0, false
	}
	result := l.operation(ins, kind, []core.Operand{l.value(source), l.value(count)}, opBits, core.EffectNone)
	if is32Bit && destinationBits == 64 {
		result = l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(result)}, destinationBits, core.EffectNone)
	}
	l.writeRegister(ins.address, destination, destinationBits, result)
	if name == "sllg" {
		if srcReg, okR := sourceArgument.(s390xasm.Reg); okR {
			if srcName, _, okN := registerName(srcReg); okN && l.earA0[srcName] {
				for _, a := range countArgs {
					if d, okD := a.(s390xasm.Disp12); okD && d == 32 {
						if l.earShifted == nil {
							l.earShifted = make(map[string]bool)
						}
						l.earShifted[destination] = true
						break
					}
					if d, okD := a.(s390xasm.Disp20); okD && d == 32 {
						if l.earShifted == nil {
							l.earShifted = make(map[string]bool)
						}
						l.earShifted[destination] = true
						break
					}
				}
			}
		}
	}
	return result, true
}

func (l *lifter) shiftCountFrom(ins instruction, countArgs []s390xasm.Arg, bits uint16) (core.ValueID, bool) {
	var disp uint64
	hasDisp := false
	var baseRegName string
	for _, a := range countArgs {
		switch v := a.(type) {
		case s390xasm.Disp20:
			disp = uint64(v)
			hasDisp = true
		case s390xasm.Disp12:
			disp = uint64(v)
			hasDisp = true
		case s390xasm.Base:
			if rn, okB := baseRegisterName(v); okB {
				baseRegName = rn
			}
		case s390xasm.Reg:
			if v != s390xasm.R0 {
				if rn, _, okR := registerName(v); okR {
					baseRegName = rn
				}
			}
		case s390xasm.Imm:
			disp = uint64(v)
			hasDisp = true
		}
	}
	if baseRegName != "" {
		bVal := l.readRegister(ins.address, baseRegName, addressBits)
		if bits == 32 && addressBits == 64 {
			bVal = l.operation(ins, core.OpTruncate, []core.Operand{l.value(bVal)}, 32, core.EffectNone)
		}
		if disp != 0 {
			bVal = l.operation(ins, core.OpAdd, []core.Operand{l.value(bVal), l.value(l.constant(ins.address, disp, bits))}, bits, core.EffectNone)
		}
		return l.operation(ins, core.OpAnd, []core.Operand{l.value(bVal), l.value(l.constant(ins.address, 63, bits))}, bits, core.EffectNone), true
	}
	if hasDisp {
		return l.constant(ins.address, disp&63, bits), true
	}
	return 0, false
}

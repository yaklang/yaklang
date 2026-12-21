package arm64

import (
	"math"
	"strconv"
	"strings"

	"golang.org/x/arch/arm64/arm64asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// fpRegName maps scalar ARM64 FP registers (S0..S31, D0..D31) to canonical
// "d0".."d31" names matching the underlying register file slot so sequences such
// as `ldr s3, [sp,#12]; ucvtf d1, d3` share one SSA variable cleanly.
func fpRegName(arg arm64asm.Arg) (string, uint16, bool) {
	reg, ok := arg.(arm64asm.Reg)
	if !ok {
		return "", 0, false
	}
	switch {
	case reg >= arm64asm.S0 && reg <= arm64asm.S31:
		return "d" + strconv.Itoa(int(reg-arm64asm.S0)), 32, true
	case reg >= arm64asm.D0 && reg <= arm64asm.D31:
		return "d" + strconv.Itoa(int(reg-arm64asm.D0)), 64, true
	default:
		return "", 0, false
	}
}

func parseFloatImm(arg arm64asm.Arg) (float64, bool) {
	switch v := arg.(type) {
	case arm64asm.Imm_fp:
		s := strings.TrimSpace(strings.TrimPrefix(v.String(), "#"))
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil
	case arm64asm.Imm:
		if v.Imm == 0 {
			return 0, true
		}
	}
	text := strings.TrimSpace(arg.String())
	if strings.HasPrefix(text, "#") {
		f, err := strconv.ParseFloat(strings.TrimSpace(text[1:]), 64)
		if err == nil {
			return f, true
		}
	}
	return 0, false
}

func parseFBits(arg arm64asm.Arg) (uint64, bool) {
	if v, ok := immediateValue(arg); ok {
		return v, true
	}
	v, err := parseNumber(arg.String())
	return v, err == nil
}

func (l *lifter) readFloatRegister(address uint64, name string, bits uint16) core.ValueID {
	result := l.newValue(core.TypeFloat, bits)
	l.emit(core.OpReadRegister, []core.Operand{{
		Kind: core.OperandRegister,
		Name: name,
		Type: result.Type,
	}}, []core.Value{result}, nil, core.EffectReadRegister, address)
	return result.ID
}

func (l *lifter) writeFloatRegister(address uint64, name string, bits uint16, value core.ValueID) {
	l.emit(core.OpWriteRegister, []core.Operand{{
		Kind: core.OperandRegister,
		Name: name,
		Type: core.ValueType{Kind: core.TypeFloat, Bits: bits},
	}, l.value(value)}, nil, nil, core.EffectWriteRegister, address)
}

func (l *lifter) floatConstant(address uint64, rawBits uint64, bits uint16) core.ValueID {
	result := l.newValue(core.TypeFloat, bits)
	l.emit(core.OpConstant, []core.Operand{{
		Kind:    core.OperandConstant,
		Type:    result.Type,
		Literal: literal(rawBits, bits),
	}}, []core.Value{result}, nil, core.EffectNone, address)
	return result.ID
}

func (l *lifter) floatValConstant(address uint64, val float64, bits uint16) core.ValueID {
	if bits == 32 {
		return l.floatConstant(address, uint64(math.Float32bits(float32(val))), 32)
	}
	return l.floatConstant(address, math.Float64bits(val), 64)
}

func (l *lifter) floatOp(ins instruction, kind core.Opcode, operands []core.Operand, bits uint16) core.ValueID {
	result := l.newValue(core.TypeFloat, bits)
	l.emit(kind, operands, []core.Value{result}, nil, core.EffectNone, ins.address)
	return result.ID
}

func (l *lifter) readScalarFPSource(ins instruction, arg arm64asm.Arg, bits uint16) (core.ValueID, bool) {
	if name, _, ok := fpRegName(arg); ok {
		return l.readFloatRegister(ins.address, name, bits), true
	}
	if f, ok := parseFloatImm(arg); ok {
		return l.floatValConstant(ins.address, f, bits), true
	}
	return 0, false
}

// liftScalarFP lifts ARM64 scalar IEEE-754 floating-point instructions into
// typed float32/float64 LowIR operations so FP ABI signatures, fixed-point
// conversions, FMADD/FMSUB, FCMP, and FCSEL decompile to accurate C99.
func (l *lifter) liftScalarFP(ins instruction) bool {
	a := args(ins)
	op := ins.inst.Op
	switch op {
	case arm64asm.LDR, arm64asm.LDUR:
		if len(a) != 2 {
			return false
		}
		dst, bits, ok := fpRegName(a[0])
		if !ok {
			return false
		}
		ptr := l.memoryOperand(ins, a[1])
		if ptr == 0 {
			if offset, okPC := pcRelative(a[1]); okPC {
				ptr = l.pointerConstant(ins.address, ins.address+uint64(offset))
			}
		}
		if ptr == 0 {
			return false
		}
		res := l.newValue(core.TypeFloat, bits)
		l.emit(core.OpLoad, []core.Operand{l.value(ptr)}, []core.Value{res}, nil, core.EffectReadMemory, ins.address)
		l.writeFloatRegister(ins.address, dst, bits, res.ID)
		l.postUpdate(ins, a[1])
		return true

	case arm64asm.LDP:
		if len(a) != 3 {
			return false
		}
		d1, b1, ok1 := fpRegName(a[0])
		d2, b2, ok2 := fpRegName(a[1])
		if !ok1 || !ok2 {
			return false
		}
		base, disp, mode, okM := memoryAddress(a[2])
		if !okM {
			return false
		}
		ptr := l.addressFromBase(ins, base, disp)
		r1 := l.newValue(core.TypeFloat, b1)
		l.emit(core.OpLoad, []core.Operand{l.value(ptr)}, []core.Value{r1}, nil, core.EffectReadMemory, ins.address)
		l.writeFloatRegister(ins.address, d1, b1, r1.ID)
		if mode == arm64asm.AddrPostIndex {
			ptr = l.addressFromBase(ins, base, 0)
		}
		off := l.constant(ins.address, uint64(b1/8), 64)
		p2 := l.addAddress(ins, ptr, off)
		r2 := l.newValue(core.TypeFloat, b2)
		l.emit(core.OpLoad, []core.Operand{l.value(p2)}, []core.Value{r2}, nil, core.EffectReadMemory, ins.address)
		l.writeFloatRegister(ins.address, d2, b2, r2.ID)
		l.postUpdate(ins, a[2])
		return true

	case arm64asm.STR, arm64asm.STUR:
		if len(a) != 2 {
			return false
		}
		src, bits, ok := fpRegName(a[0])
		if !ok {
			return false
		}
		ptr := l.memoryOperand(ins, a[1])
		if ptr == 0 {
			return false
		}
		val := l.readFloatRegister(ins.address, src, bits)
		l.storeValue(ins.address, ptr, val)
		l.postUpdate(ins, a[1])
		return true

	case arm64asm.STP:
		if len(a) != 3 {
			return false
		}
		s1, b1, ok1 := fpRegName(a[0])
		s2, b2, ok2 := fpRegName(a[1])
		if !ok1 || !ok2 {
			return false
		}
		base, disp, mode, okM := memoryAddress(a[2])
		if !okM {
			return false
		}
		ptr := l.addressFromBase(ins, base, disp)
		v1 := l.readFloatRegister(ins.address, s1, b1)
		l.storeValue(ins.address, ptr, v1)
		if mode == arm64asm.AddrPostIndex {
			ptr = l.addressFromBase(ins, base, 0)
		}
		off := l.constant(ins.address, uint64(b1/8), 64)
		p2 := l.addAddress(ins, ptr, off)
		v2 := l.readFloatRegister(ins.address, s2, b2)
		l.storeValue(ins.address, p2, v2)
		l.postUpdate(ins, a[2])
		return true

	case arm64asm.MOVI:
		if len(a) != 2 {
			return false
		}
		dst, bits, ok := fpRegName(a[0])
		if !ok {
			return false
		}
		imm, okI := immediateValue(a[1])
		if !okI || imm != 0 {
			return false
		}
		l.writeFloatRegister(ins.address, dst, bits, l.floatConstant(ins.address, 0, bits))
		return true

	case arm64asm.FMOV:
		if len(a) != 2 {
			return false
		}
		if dst, dstBits, okD := fpRegName(a[0]); okD {
			if src, srcBits, okS := fpRegName(a[1]); okS {
				val := l.readFloatRegister(ins.address, src, srcBits)
				l.writeFloatRegister(ins.address, dst, dstBits, val)
				return true
			}
			if f, okF := parseFloatImm(a[1]); okF {
				l.writeFloatRegister(ins.address, dst, dstBits, l.floatValConstant(ins.address, f, dstBits))
				return true
			}
			if gpr, gprBits, okG := argRegister(a[1]); okG && !isVectorRegister(gpr) {
				srcVal := l.readRegister(ins.address, gpr, gprBits)
				res := l.newValue(core.TypeFloat, dstBits)
				l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.from_bits"), l.value(srcVal)}, []core.Value{res}, nil, core.EffectNone, ins.address)
				l.writeFloatRegister(ins.address, dst, dstBits, res.ID)
				return true
			}
			return false
		}
		if src, srcBits, okS := fpRegName(a[1]); okS {
			if gpr, gprBits, okG := argRegister(a[0]); okG && !isVectorRegister(gpr) {
				srcVal := l.readFloatRegister(ins.address, src, srcBits)
				res := l.newValue(core.TypeInteger, gprBits)
				l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.to_bits"), l.value(srcVal)}, []core.Value{res}, nil, core.EffectNone, ins.address)
				l.writeRegister(ins.address, gpr, gprBits, res.ID)
				return true
			}
		}
		return false

	case arm64asm.FADD, arm64asm.FSUB, arm64asm.FMUL, arm64asm.FDIV:
		if len(a) != 3 {
			return false
		}
		dst, bits, okD := fpRegName(a[0])
		if !okD {
			return false
		}
		left, okL := l.readScalarFPSource(ins, a[1], bits)
		right, okR := l.readScalarFPSource(ins, a[2], bits)
		if !okL || !okR {
			return false
		}
		kind := core.OpAdd
		switch op {
		case arm64asm.FSUB:
			kind = core.OpSub
		case arm64asm.FMUL:
			kind = core.OpMul
		case arm64asm.FDIV:
			kind = core.OpSDiv
		}
		res := l.floatOp(ins, kind, []core.Operand{l.value(left), l.value(right)}, bits)
		l.writeFloatRegister(ins.address, dst, bits, res)
		return true

	case arm64asm.FSQRT:
		if len(a) != 2 {
			return false
		}
		dst, bits, okD := fpRegName(a[0])
		if !okD {
			return false
		}
		src, okS := l.readScalarFPSource(ins, a[1], bits)
		if !okS {
			return false
		}
		res := l.floatOp(ins, core.OpIntrinsic, []core.Operand{symbolOperand("fp.sqrt"), l.value(src)}, bits)
		l.writeFloatRegister(ins.address, dst, bits, res)
		return true

	case arm64asm.FNEG, arm64asm.FABS:
		if len(a) != 2 {
			return false
		}
		dst, bits, okD := fpRegName(a[0])
		if !okD {
			return false
		}
		src, okS := l.readScalarFPSource(ins, a[1], bits)
		if !okS {
			return false
		}
		var mask uint64
		kind := core.OpXor
		if op == arm64asm.FNEG {
			mask = uint64(1) << (bits - 1)
		} else {
			kind = core.OpAnd
			mask = (uint64(1) << (bits - 1)) - 1
		}
		maskVal := l.floatConstant(ins.address, mask, bits)
		res := l.floatOp(ins, kind, []core.Operand{l.value(src), l.value(maskVal)}, bits)
		l.writeFloatRegister(ins.address, dst, bits, res)
		return true

	case arm64asm.FMADD, arm64asm.FMSUB, arm64asm.FNMADD, arm64asm.FNMSUB:
		if len(a) != 4 {
			return false
		}
		dst, bits, okD := fpRegName(a[0])
		if !okD {
			return false
		}
		rn, okN := l.readScalarFPSource(ins, a[1], bits)
		rm, okM := l.readScalarFPSource(ins, a[2], bits)
		ra, okA := l.readScalarFPSource(ins, a[3], bits)
		if !okN || !okM || !okA {
			return false
		}
		prod := l.floatOp(ins, core.OpMul, []core.Operand{l.value(rn), l.value(rm)}, bits)
		var res core.ValueID
		switch op {
		case arm64asm.FMADD:
			// ra + (rn * rm)
			res = l.floatOp(ins, core.OpAdd, []core.Operand{l.value(ra), l.value(prod)}, bits)
		case arm64asm.FMSUB:
			// ra - (rn * rm)
			res = l.floatOp(ins, core.OpSub, []core.Operand{l.value(ra), l.value(prod)}, bits)
		case arm64asm.FNMADD:
			// -(ra + rn*rm)
			sum := l.floatOp(ins, core.OpAdd, []core.Operand{l.value(ra), l.value(prod)}, bits)
			signMask := l.floatConstant(ins.address, uint64(1)<<(bits-1), bits)
			res = l.floatOp(ins, core.OpXor, []core.Operand{l.value(sum), l.value(signMask)}, bits)
		case arm64asm.FNMSUB:
			// (rn * rm) - ra
			res = l.floatOp(ins, core.OpSub, []core.Operand{l.value(prod), l.value(ra)}, bits)
		}
		l.writeFloatRegister(ins.address, dst, bits, res)
		return true

	case arm64asm.FMIN, arm64asm.FMINNM, arm64asm.FMAX, arm64asm.FMAXNM:
		if len(a) != 3 {
			return false
		}
		dst, bits, okD := fpRegName(a[0])
		if !okD {
			return false
		}
		left, okL := l.readScalarFPSource(ins, a[1], bits)
		right, okR := l.readScalarFPSource(ins, a[2], bits)
		if !okL || !okR {
			return false
		}
		sym := "fp.min"
		if op == arm64asm.FMAX || op == arm64asm.FMAXNM {
			sym = "fp.max"
		}
		res := l.newValue(core.TypeFloat, bits)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(sym), l.value(left), l.value(right)}, []core.Value{res}, nil, core.EffectNone, ins.address)
		l.writeFloatRegister(ins.address, dst, bits, res.ID)
		return true

	case arm64asm.FCVT:
		if len(a) != 2 {
			return false
		}
		dst, dstBits, okD := fpRegName(a[0])
		src, srcBits, okS := fpRegName(a[1])
		if !okD || !okS {
			return false
		}
		srcVal := l.readFloatRegister(ins.address, src, srcBits)
		res := l.newValue(core.TypeFloat, dstBits)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.cvt"), l.value(srcVal)}, []core.Value{res}, nil, core.EffectNone, ins.address)
		l.writeFloatRegister(ins.address, dst, dstBits, res.ID)
		return true

	case arm64asm.SCVTF, arm64asm.UCVTF:
		if len(a) != 2 && len(a) != 3 {
			return false
		}
		dst, dstBits, okD := fpRegName(a[0])
		if !okD {
			return false
		}
		intrin := "fp.cvt.from_si"
		if op == arm64asm.UCVTF {
			intrin = "fp.cvt.from_ui"
		}
		var srcVal core.ValueID
		if srcFP, srcBits, okS := fpRegName(a[1]); okS {
			// Scalar SIMD form such as `ucvtf d1, d3` converts the raw integer bits in d3.
			fpVal := l.readFloatRegister(ins.address, srcFP, srcBits)
			bitsRes := l.newValue(core.TypeInteger, srcBits)
			l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.to_bits"), l.value(fpVal)}, []core.Value{bitsRes}, nil, core.EffectNone, ins.address)
			srcVal = bitsRes.ID
		} else if gpr, gprBits, okG := argRegister(a[1]); okG && !isVectorRegister(gpr) {
			srcVal = l.readRegister(ins.address, gpr, gprBits)
		} else {
			return false
		}
		res := l.newValue(core.TypeFloat, dstBits)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(intrin), l.value(srcVal)}, []core.Value{res}, nil, core.EffectNone, ins.address)
		out := res.ID
		if len(a) == 3 {
			if fbits, okF := parseFBits(a[2]); okF && fbits > 0 && fbits <= 64 {
				scale := l.floatValConstant(ins.address, math.Ldexp(1.0, -int(fbits)), dstBits)
				out = l.floatOp(ins, core.OpMul, []core.Operand{l.value(out), l.value(scale)}, dstBits)
			}
		}
		l.writeFloatRegister(ins.address, dst, dstBits, out)
		return true

	case arm64asm.FCVTZS, arm64asm.FCVTZU, arm64asm.FCVTNS, arm64asm.FCVTNU,
		arm64asm.FCVTAS, arm64asm.FCVTAU, arm64asm.FCVTMS, arm64asm.FCVTPS:
		if len(a) != 2 && len(a) != 3 {
			return false
		}
		gpr, gprBits, okG := argRegister(a[0])
		if !okG || isVectorRegister(gpr) {
			return false
		}
		srcFP, srcBits, okS := fpRegName(a[1])
		if !okS {
			return false
		}
		srcVal := l.readFloatRegister(ins.address, srcFP, srcBits)
		if len(a) == 3 {
			if fbits, okF := parseFBits(a[2]); okF && fbits > 0 && fbits <= 64 {
				scale := l.floatValConstant(ins.address, math.Ldexp(1.0, int(fbits)), srcBits)
				srcVal = l.floatOp(ins, core.OpMul, []core.Operand{l.value(srcVal), l.value(scale)}, srcBits)
			}
		}
		intrin := "fp.cvt.si"
		if op == arm64asm.FCVTZU || op == arm64asm.FCVTNU || op == arm64asm.FCVTAU {
			intrin = "fp.cvt.ui"
		}
		res := l.newValue(core.TypeInteger, gprBits)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(intrin), l.value(srcVal)}, []core.Value{res}, nil, core.EffectNone, ins.address)
		l.writeRegister(ins.address, gpr, gprBits, res.ID)
		return true

	case arm64asm.FCMP, arm64asm.FCMPE:
		if len(a) != 2 {
			return false
		}
		_, bits, okL := fpRegName(a[0])
		if !okL {
			return false
		}
		left, okL2 := l.readScalarFPSource(ins, a[0], bits)
		right, okR2 := l.readScalarFPSource(ins, a[1], bits)
		if !okL2 || !okR2 {
			return false
		}
		l.setFlags(ins, "arm64_fcmp", left, right)
		return true

	case arm64asm.FCSEL:
		if len(a) != 4 {
			return false
		}
		dst, bits, okD := fpRegName(a[0])
		if !okD {
			return false
		}
		whenTrue, okT := l.readScalarFPSource(ins, a[1], bits)
		whenFalse, okF := l.readScalarFPSource(ins, a[2], bits)
		code, okC := conditionCode(a[3])
		if !okT || !okF || !okC {
			return false
		}
		cond := l.condition(ins, code)
		res := l.newValue(core.TypeFloat, bits)
		l.emit(core.OpIntrinsic, []core.Operand{
			symbolOperand("fp.select"),
			l.value(cond), l.value(whenTrue), l.value(whenFalse),
		}, []core.Value{res}, nil, core.EffectNone, ins.address)
		l.writeFloatRegister(ins.address, dst, bits, res.ID)
		return true
	}
	return false
}

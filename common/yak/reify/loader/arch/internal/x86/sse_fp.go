package x86

import (
	"golang.org/x/arch/x86/x86asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// liftScalarFP lifts scalar SSE/SSE2 floating-point instructions into typed
// float32/float64 LowIR operations so floating-point functions recover accurate
// C types, arithmetic, comparisons, and Win64/SysV ABI signatures.
func (l *lifter) liftScalarFP(ins instruction) bool {
	op := ins.inst.Op
	switch op {
	case x86asm.MOVSS:
		return l.scalarFPMove(ins, 32)
	case x86asm.MOVSD, x86asm.MOVSD_XMM:
		if !isVectorOpcode(ins.inst) {
			return false
		}
		return l.scalarFPMove(ins, 64)
	case x86asm.ADDSS:
		return l.scalarFPBinary(ins, core.OpAdd, 32)
	case x86asm.ADDSD:
		return l.scalarFPBinary(ins, core.OpAdd, 64)
	case x86asm.SUBSS:
		return l.scalarFPBinary(ins, core.OpSub, 32)
	case x86asm.SUBSD:
		return l.scalarFPBinary(ins, core.OpSub, 64)
	case x86asm.MULSS:
		return l.scalarFPBinary(ins, core.OpMul, 32)
	case x86asm.MULSD:
		return l.scalarFPBinary(ins, core.OpMul, 64)
	case x86asm.DIVSS:
		return l.scalarFPBinary(ins, core.OpSDiv, 32)
	case x86asm.DIVSD:
		return l.scalarFPBinary(ins, core.OpSDiv, 64)
	case x86asm.SQRTSS:
		return l.scalarFPUnaryIntrinsic(ins, "fp.sqrt", 32)
	case x86asm.SQRTSD:
		return l.scalarFPUnaryIntrinsic(ins, "fp.sqrt", 64)
	case x86asm.MINSS:
		return l.scalarFPIntrinsicBinary(ins, "fp.min", 32)
	case x86asm.MINSD:
		return l.scalarFPIntrinsicBinary(ins, "fp.min", 64)
	case x86asm.MAXSS:
		return l.scalarFPIntrinsicBinary(ins, "fp.max", 32)
	case x86asm.MAXSD:
		return l.scalarFPIntrinsicBinary(ins, "fp.max", 64)
	case x86asm.UCOMISS, x86asm.COMISS:
		return l.scalarFPCompareFlags(ins, 32)
	case x86asm.UCOMISD, x86asm.COMISD:
		return l.scalarFPCompareFlags(ins, 64)
	case x86asm.CMPSS:
		return l.scalarFPCompareMask(ins, 32)
	case x86asm.CMPSD, x86asm.CMPSD_XMM:
		if !isVectorOpcode(ins.inst) {
			return false
		}
		return l.scalarFPCompareMask(ins, 64)
	case x86asm.ANDNPS, x86asm.ANDNPD:
		return l.scalarFPAndNot(ins)
	case x86asm.CVTSS2SD:
		return l.scalarFPConvert(ins, core.TypeFloat, 32, core.TypeFloat, 64)
	case x86asm.CVTSD2SS:
		return l.scalarFPConvert(ins, core.TypeFloat, 64, core.TypeFloat, 32)
	case x86asm.CVTSI2SS:
		return l.scalarFPConvert(ins, core.TypeInteger, 0, core.TypeFloat, 32)
	case x86asm.CVTSI2SD:
		return l.scalarFPConvert(ins, core.TypeInteger, 0, core.TypeFloat, 64)
	case x86asm.CVTTSS2SI, x86asm.CVTSS2SI:
		return l.scalarFPConvert(ins, core.TypeFloat, 32, core.TypeInteger, 0)
	case x86asm.CVTTSD2SI, x86asm.CVTSD2SI:
		return l.scalarFPConvert(ins, core.TypeFloat, 64, core.TypeInteger, 0)
	}
	return false
}

// liftXMMRegMove lifts reg-to-reg MOVAPS/MOVAPD/MOVUPS/MOVUPD as an explicit
// register copy so SSA tracks XMM values across moves (e.g. cmpss mask copies),
// and also lifts RIP-relative constant-pool loads (e.g. sign-bit masks for
// negation/fabs) as typed scalar float loads.
func (l *lifter) liftXMMRegMove(ins instruction) bool {
	a := args(ins)
	if len(a) != 2 {
		return false
	}
	dstName, dstBits, okD := l.vectorRegisterOperand(a[0])
	if !okD {
		return false
	}
	if srcName, srcBits, okS := l.vectorRegisterOperand(a[1]); okS {
		val := l.readRegister(ins.address, srcName, srcBits)
		l.writeRegister(ins.address, dstName, dstBits, val)
		return true
	}
	if mem, okM := a[1].(x86asm.Mem); okM && mem.Base == x86asm.RIP && mem.Index == 0 {
		if !l.xmmUsedAsScalarFP(dstName) {
			return false
		}
		bits := uint16(32)
		if ins.inst.Op == x86asm.MOVAPD || ins.inst.Op == x86asm.MOVUPD {
			bits = 64
		}
		val, okSrc := l.readScalarFPSource(ins, a[1], bits)
		if !okSrc {
			return false
		}
		l.writeFloatRegister(ins.address, dstName, bits, val)
		return true
	}
	return false
}

// xmmUsedAsScalarFP reports whether a RIP-relative MOVAPS/MOVAPD/MOVUPS/MOVUPD
// destination register is consumed by a scalar floating-point instruction
// (such as xorpd/andpd sign-bit masking or addsd/mulsd) rather than being
// stored or consumed as a 128-bit vector payload (such as 16-byte struct/key
// copies or SSE2 integer SIMD).
func (l *lifter) xmmUsedAsScalarFP(regName string) bool {
	if len(l.blockInsts) == 0 || l.blockPos+1 >= len(l.blockInsts) {
		return false
	}
	for i := l.blockPos + 1; i < len(l.blockInsts); i++ {
		next := l.blockInsts[i]
		na := args(next)
		if len(na) == 0 {
			continue
		}
		// Check if any source operand (index >= 1, or index 0 for RMW/compare) reads regName.
		readsReg := false
		for idx, op := range na {
			if name, _, ok := l.vectorRegisterOperand(op); ok && name == regName {
				if idx > 0 || next.inst.Op == x86asm.UCOMISS || next.inst.Op == x86asm.UCOMISD ||
					next.inst.Op == x86asm.COMISS || next.inst.Op == x86asm.COMISD ||
					next.inst.Op == x86asm.XORPD || next.inst.Op == x86asm.XORPS ||
					next.inst.Op == x86asm.ANDPD || next.inst.Op == x86asm.ANDPS ||
					next.inst.Op == x86asm.ORPD || next.inst.Op == x86asm.ORPS ||
					next.inst.Op == x86asm.ADDSS || next.inst.Op == x86asm.ADDSD ||
					next.inst.Op == x86asm.SUBSS || next.inst.Op == x86asm.SUBSD ||
					next.inst.Op == x86asm.MULSS || next.inst.Op == x86asm.MULSD ||
					next.inst.Op == x86asm.DIVSS || next.inst.Op == x86asm.DIVSD ||
					next.inst.Op == x86asm.MINSS || next.inst.Op == x86asm.MINSD ||
					next.inst.Op == x86asm.MAXSS || next.inst.Op == x86asm.MAXSD ||
					next.inst.Op == x86asm.CMPSS || next.inst.Op == x86asm.CMPSD {
					readsReg = true
				}
			}
		}
		if readsReg {
			switch next.inst.Op {
			case x86asm.XORPD, x86asm.XORPS, x86asm.ANDPD, x86asm.ANDPS, x86asm.ORPD, x86asm.ORPS,
				x86asm.ADDSS, x86asm.ADDSD, x86asm.SUBSS, x86asm.SUBSD,
				x86asm.MULSS, x86asm.MULSD, x86asm.DIVSS, x86asm.DIVSD,
				x86asm.SQRTSS, x86asm.SQRTSD, x86asm.MINSS, x86asm.MINSD, x86asm.MAXSS, x86asm.MAXSD,
				x86asm.UCOMISS, x86asm.UCOMISD, x86asm.COMISS, x86asm.COMISD,
				x86asm.CMPSS, x86asm.CMPSD,
				x86asm.CVTSS2SD, x86asm.CVTSD2SS, x86asm.CVTTSS2SI, x86asm.CVTTSD2SI,
				x86asm.CVTSS2SI, x86asm.CVTSD2SI, x86asm.MOVSS, x86asm.MOVSD:
				return true
			default:
				// Consumed by a 128-bit store (MOVAPS/MOVUPS/MOVDQA/MOVDQU [mem], xmm)
				// or integer/vector SIMD op — must keep full 128-bit load.
				return false
			}
		}
		// If regName is overwritten without reading it, stop scanning.
		if dst, _, ok := l.vectorRegisterOperand(na[0]); ok && dst == regName {
			return false
		}
	}
	return false
}

// liftXMMRIPBitwise lifts XORPD/ANDPD/ORPD/XORPS/ANDPS/ORPS with either a
// RIP-relative constant-pool mask operand (e.g. `xorpd xmm0, [rip+signmask]`)
// or a second XMM register holding a hoisted mask (e.g. `movapd xmm6, [rip+mask];
// xorpd xmm11, xmm6`) as scalar FP bitwise operations so lowir2ssa lowers them
// to IEEE-754 bitcast ops without losing float types or -0.0 sign bits.
func (l *lifter) liftXMMRIPBitwise(ins instruction) bool {
	a := args(ins)
	if len(a) != 2 {
		return false
	}
	dstName, _, okD := l.vectorRegisterOperand(a[0])
	if !okD {
		return false
	}
	bits := uint16(32)
	var kind core.Opcode
	switch ins.inst.Op {
	case x86asm.XORPD:
		bits, kind = 64, core.OpXor
	case x86asm.ANDPD:
		bits, kind = 64, core.OpAnd
	case x86asm.ORPD:
		bits, kind = 64, core.OpOr
	case x86asm.XORPS:
		bits, kind = 32, core.OpXor
	case x86asm.ANDPS:
		bits, kind = 32, core.OpAnd
	case x86asm.ORPS:
		bits, kind = 32, core.OpOr
	default:
		return false
	}
	if srcName, _, okS := l.vectorRegisterOperand(a[1]); okS {
		isXor := ins.inst.Op == x86asm.XORPD || ins.inst.Op == x86asm.XORPS
		if !isXor || srcName != dstName {
			left := l.readFloatRegister(ins.address, dstName, bits)
			right := l.readFloatRegister(ins.address, srcName, bits)
			result := l.operation(ins, kind, []core.Operand{l.value(left), l.value(right)}, bits, core.EffectNone)
			l.writeFloatRegister(ins.address, dstName, bits, result)
			return true
		}
	}
	mem, okM := a[1].(x86asm.Mem)
	if !okM || mem.Base != x86asm.RIP || mem.Index != 0 {
		return false
	}
	left := l.readFloatRegister(ins.address, dstName, bits)
	right, okR := l.readScalarFPSource(ins, a[1], bits)
	if !okR {
		return false
	}
	result := l.operation(ins, kind, []core.Operand{l.value(left), l.value(right)}, bits, core.EffectNone)
	l.writeFloatRegister(ins.address, dstName, bits, result)
	return true
}

// liftXMMZeroIdiom lifts `xorps xmmN, xmmN` and `xorpd xmmN, xmmN` to float 0.0.
func (l *lifter) liftXMMZeroIdiom(ins instruction) bool {
	a := args(ins)
	if len(a) != 2 {
		return false
	}
	dstName, _, okD := l.vectorRegisterOperand(a[0])
	srcName, _, okS := l.vectorRegisterOperand(a[1])
	if !okD || !okS || dstName != srcName {
		return false
	}
	bits := uint16(64)
	zero := l.floatConstant(ins.address, 0, bits)
	l.writeFloatRegister(ins.address, dstName, bits, zero)
	return true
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

func (l *lifter) readScalarFPSource(ins instruction, arg x86asm.Arg, bits uint16) (core.ValueID, bool) {
	if name, _, ok := l.vectorRegisterOperand(arg); ok {
		return l.readFloatRegister(ins.address, name, bits), true
	}
	if mem, ok := arg.(x86asm.Mem); ok {
		addr := l.address(ins, mem)
		result := l.newValue(core.TypeFloat, bits)
		l.emit(core.OpLoad, []core.Operand{l.value(addr)}, []core.Value{result}, nil, core.EffectReadMemory, ins.address)
		return result.ID, true
	}
	return 0, false
}

func (l *lifter) scalarFPMove(ins instruction, bits uint16) bool {
	a := args(ins)
	if len(a) != 2 {
		return false
	}
	if dstName, _, ok := l.vectorRegisterOperand(a[0]); ok {
		if srcName, _, okSrcReg := l.vectorRegisterOperand(a[1]); okSrcReg {
			srcVal := l.readFloatRegister(ins.address, srcName, bits)
			sym := "fp.mov_low64"
			if bits == 32 {
				sym = "fp.mov_low32"
			}
			res := l.newValue(core.TypeFloat, bits)
			l.emit(core.OpIntrinsic, []core.Operand{
				symbolOperand(sym),
				{Kind: core.OperandRegister, Name: dstName, Type: core.ValueType{Kind: core.TypeFloat, Bits: bits}},
				l.value(srcVal),
			}, []core.Value{res}, nil, core.EffectNone, ins.address)
			l.writeFloatRegister(ins.address, dstName, bits, res.ID)
			return true
		}
		val, okSrc := l.readScalarFPSource(ins, a[1], bits)
		if !okSrc {
			return false
		}
		l.writeFloatRegister(ins.address, dstName, bits, val)
		return true
	}
	if mem, ok := a[0].(x86asm.Mem); ok {
		srcName, _, okSrc := l.vectorRegisterOperand(a[1])
		if !okSrc {
			return false
		}
		addr := l.address(ins, mem)
		val := l.readFloatRegister(ins.address, srcName, bits)
		l.emit(core.OpStore, []core.Operand{l.value(addr), l.value(val)}, nil, nil, core.EffectWriteMemory, ins.address)
		return true
	}
	return false
}

func (l *lifter) scalarFPBinary(ins instruction, kind core.Opcode, bits uint16) bool {
	a := args(ins)
	if len(a) != 2 {
		return false
	}
	dstName, _, ok := l.vectorRegisterOperand(a[0])
	if !ok {
		return false
	}
	left := l.readFloatRegister(ins.address, dstName, bits)
	right, ok := l.readScalarFPSource(ins, a[1], bits)
	if !ok {
		return false
	}
	result := l.newValue(core.TypeFloat, bits)
	l.emit(kind, []core.Operand{l.value(left), l.value(right)}, []core.Value{result}, nil, core.EffectNone, ins.address)
	l.writeFloatRegister(ins.address, dstName, bits, result.ID)
	return true
}

func (l *lifter) scalarFPUnaryIntrinsic(ins instruction, sym string, bits uint16) bool {
	a := args(ins)
	if len(a) != 2 {
		return false
	}
	dstName, _, ok := l.vectorRegisterOperand(a[0])
	if !ok {
		return false
	}
	src, ok := l.readScalarFPSource(ins, a[1], bits)
	if !ok {
		return false
	}
	result := l.newValue(core.TypeFloat, bits)
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(sym), l.value(src)}, []core.Value{result}, nil, core.EffectNone, ins.address)
	l.writeFloatRegister(ins.address, dstName, bits, result.ID)
	return true
}

func (l *lifter) scalarFPIntrinsicBinary(ins instruction, sym string, bits uint16) bool {
	a := args(ins)
	if len(a) != 2 {
		return false
	}
	dstName, _, ok := l.vectorRegisterOperand(a[0])
	if !ok {
		return false
	}
	left := l.readFloatRegister(ins.address, dstName, bits)
	right, ok := l.readScalarFPSource(ins, a[1], bits)
	if !ok {
		return false
	}
	result := l.newValue(core.TypeFloat, bits)
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(sym), l.value(left), l.value(right)}, []core.Value{result}, nil, core.EffectNone, ins.address)
	l.writeFloatRegister(ins.address, dstName, bits, result.ID)
	return true
}

func (l *lifter) scalarFPCompareFlags(ins instruction, bits uint16) bool {
	a := args(ins)
	if len(a) != 2 {
		return false
	}
	left, okL := l.readScalarFPSource(ins, a[0], bits)
	right, okR := l.readScalarFPSource(ins, a[1], bits)
	if !okL || !okR {
		return false
	}
	l.setFlags(ins, "fcmp", left, right)
	return true
}

func (l *lifter) scalarFPCompareMask(ins instruction, bits uint16) bool {
	a := args(ins)
	if len(a) != 3 {
		return false
	}
	dstName, _, ok := l.vectorRegisterOperand(a[0])
	if !ok {
		return false
	}
	imm, okImm := a[2].(x86asm.Imm)
	if !okImm {
		return false
	}
	pred := ""
	switch imm & 7 {
	case 0:
		pred = "eq"
	case 1:
		pred = "lt"
	case 2:
		pred = "le"
	case 4:
		pred = "neq"
	case 5:
		pred = "nlt"
	case 6:
		pred = "nle"
	default:
		return false
	}
	left := l.readFloatRegister(ins.address, dstName, bits)
	right, okR := l.readScalarFPSource(ins, a[1], bits)
	if !okR {
		return false
	}
	result := l.newValue(core.TypeFloat, bits)
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.cmp." + pred), l.value(left), l.value(right)}, []core.Value{result}, nil, core.EffectNone, ins.address)
	l.writeFloatRegister(ins.address, dstName, bits, result.ID)
	return true
}

func (l *lifter) scalarFPAndNot(ins instruction) bool {
	a := args(ins)
	if len(a) != 2 {
		return false
	}
	dstName, dstBits, okD := l.vectorRegisterOperand(a[0])
	if !okD {
		return false
	}
	left := l.readRegister(ins.address, dstName, dstBits)
	var right core.ValueID
	if srcName, srcBits, okS := l.vectorRegisterOperand(a[1]); okS {
		right = l.readRegister(ins.address, srcName, srcBits)
	} else if mem, okM := a[1].(x86asm.Mem); okM {
		addr := l.address(ins, mem)
		res := l.newValue(core.TypeInteger, dstBits)
		l.emit(core.OpLoad, []core.Operand{l.value(addr)}, []core.Value{res}, nil, core.EffectReadMemory, ins.address)
		right = res.ID
	} else {
		return false
	}
	result := l.newValue(core.TypeInteger, dstBits)
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.andn"), l.value(left), l.value(right)}, []core.Value{result}, nil, core.EffectNone, ins.address)
	l.writeRegister(ins.address, dstName, dstBits, result.ID)
	return true
}

func (l *lifter) scalarFPConvert(ins instruction, srcKind core.TypeKind, srcBits uint16, dstKind core.TypeKind, dstBits uint16) bool {
	a := args(ins)
	if len(a) != 2 {
		return false
	}
	var srcVal core.ValueID
	if srcKind == core.TypeFloat {
		var ok bool
		srcVal, ok = l.readScalarFPSource(ins, a[1], srcBits)
		if !ok {
			return false
		}
	} else {
		bits := l.argBits(ins, a[1], 32)
		var ok bool
		srcVal, ok = l.readSource(ins, a[1], bits)
		if !ok {
			return false
		}
	}
	if dstKind == core.TypeFloat {
		dstName, _, ok := l.vectorRegisterOperand(a[0])
		if !ok {
			return false
		}
		intrin := "fp.cvt"
		if srcKind == core.TypeInteger {
			intrin = "fp.cvt.from_si"
		}
		res := l.newValue(core.TypeFloat, dstBits)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(intrin), l.value(srcVal)}, []core.Value{res}, nil, core.EffectNone, ins.address)
		l.writeFloatRegister(ins.address, dstName, dstBits, res.ID)
		return true
	}
	bits := l.argBits(ins, a[0], 32)
	dstPlace, ok := l.place(ins, a[0], bits)
	if !ok {
		return false
	}
	res := l.newValue(core.TypeInteger, bits)
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.cvt.si"), l.value(srcVal)}, []core.Value{res}, nil, core.EffectNone, ins.address)
	l.writePlace(ins, dstPlace, res.ID)
	return true
}

// liftXMMGPRBitcast lifts MOVQ/MOVD transfers between scalar XMM lanes and
// GPRs (e.g. Clang -O0 floating-point negation `movq rax, xmm0; xor rax, sign;
// movq xmm0, rax`) into explicit IEEE-754 bitcast intrinsics.
func (l *lifter) liftXMMGPRBitcast(ins instruction) bool {
	a := args(ins)
	if len(a) != 2 {
		return false
	}
	bits := uint16(64)
	if ins.inst.Op == x86asm.MOVD {
		bits = 32
	}
	// Case 1: MOVQ/MOVD GPR, XMM (float bits -> integer GPR)
	if srcXMM, _, okS := l.vectorRegisterOperand(a[1]); okS && isGPRDestination(a[0]) {
		if _, _, dstIsVec := l.vectorRegisterOperand(a[0]); !dstIsVec {
			dstBits := l.argBits(ins, a[0], bits)
			if dstBits != bits {
				return false
			}
			dstPlace, ok := l.place(ins, a[0], bits)
			if !ok {
				return false
			}
			srcVal := l.readFloatRegister(ins.address, srcXMM, bits)
			res := l.newValue(core.TypeInteger, bits)
			l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.to_bits"), l.value(srcVal)}, []core.Value{res}, nil, core.EffectNone, ins.address)
			l.writePlace(ins, dstPlace, res.ID)
			return true
		}
	}
	// Case 2: MOVQ/MOVD XMM, GPR (integer GPR -> float bits)
	if dstXMM, _, okD := l.vectorRegisterOperand(a[0]); okD && isGPRDestination(a[1]) {
		if _, _, srcIsVec := l.vectorRegisterOperand(a[1]); !srcIsVec {
			srcBits := l.argBits(ins, a[1], bits)
			if srcBits != bits {
				return false
			}
			srcVal, ok := l.readSource(ins, a[1], bits)
			if !ok {
				return false
			}
			res := l.newValue(core.TypeFloat, bits)
			l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.from_bits"), l.value(srcVal)}, []core.Value{res}, nil, core.EffectNone, ins.address)
			l.writeFloatRegister(ins.address, dstXMM, bits, res.ID)
			return true
		}
	}
	return false
}

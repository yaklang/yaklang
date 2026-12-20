package x86

import (
	"golang.org/x/arch/x86/x86asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// liftIntSIMD lifts 128-bit SSE2 / SSSE3 / SSE4.1 integer vector instructions
// into architecture-neutral `vec.*` LowIR intrinsics operating on 128-bit XMM
// registers so auto-vectorized loops (IDCT, LZ77/RLE, CRC32, DSP) decompile to
// portable, bit-exact C99.
func (l *lifter) liftIntSIMD(ins instruction) bool {
	op := ins.inst.Op
	switch op {
	// 128-bit moves & loads/stores
	case x86asm.MOVDQA, x86asm.MOVDQU:
		return l.liftVecMove128(ins)
	case x86asm.MOVAPS, x86asm.MOVUPS, x86asm.MOVAPD, x86asm.MOVUPD:
		// Reg-reg and RIP-relative constant loads are handled by liftXMMRegMove;
		// non-RIP memory loads/stores (e.g. Win64 xmm6 stack spills/restores
		// and 16-byte buffer copies) lift as 128-bit vector loads/stores.
		return l.liftVecMove128(ins)
	case x86asm.MOVD:
		return l.liftVecMovScalar(ins, 32)
	case x86asm.MOVQ:
		return l.liftVecMovScalar(ins, 64)

	// Bitwise
	case x86asm.PXOR:
		return l.liftVecBinaryOrSelf(ins, "vec.xor", "vec.zero")
	case x86asm.PAND:
		return l.liftVecBinary(ins, "vec.and")
	case x86asm.PANDN:
		return l.liftVecBinary(ins, "vec.andn")
	case x86asm.POR:
		return l.liftVecBinary(ins, "vec.or")

	// Lane add / sub / saturating add / sub
	case x86asm.PADDB:
		return l.liftVecBinary(ins, "vec.add.i8")
	case x86asm.PADDW:
		return l.liftVecBinary(ins, "vec.add.i16")
	case x86asm.PADDD:
		return l.liftVecBinary(ins, "vec.add.i32")
	case x86asm.PADDQ:
		return l.liftVecBinary(ins, "vec.add.i64")
	case x86asm.PSUBB:
		return l.liftVecBinary(ins, "vec.sub.i8")
	case x86asm.PSUBW:
		return l.liftVecBinary(ins, "vec.sub.i16")
	case x86asm.PSUBD:
		return l.liftVecBinary(ins, "vec.sub.i32")
	case x86asm.PSUBQ:
		return l.liftVecBinary(ins, "vec.sub.i64")
	case x86asm.PADDSB:
		return l.liftVecBinary(ins, "vec.adds.s8")
	case x86asm.PADDSW:
		return l.liftVecBinary(ins, "vec.adds.s16")
	case x86asm.PADDUSB:
		return l.liftVecBinary(ins, "vec.adds.u8")
	case x86asm.PADDUSW:
		return l.liftVecBinary(ins, "vec.adds.u16")
	case x86asm.PSUBSB:
		return l.liftVecBinary(ins, "vec.subs.s8")
	case x86asm.PSUBSW:
		return l.liftVecBinary(ins, "vec.subs.s16")
	case x86asm.PSUBUSB:
		return l.liftVecBinary(ins, "vec.subs.u8")
	case x86asm.PSUBUSW:
		return l.liftVecBinary(ins, "vec.subs.u16")

	// Lane multiply / SAD
	case x86asm.PMULLW:
		return l.liftVecBinary(ins, "vec.mul.i16")
	case x86asm.PMULLD:
		return l.liftVecBinary(ins, "vec.mul.i32")
	case x86asm.PMULHW:
		return l.liftVecBinary(ins, "vec.mulhi.s16")
	case x86asm.PMULHUW:
		return l.liftVecBinary(ins, "vec.mulhi.u16")
	case x86asm.PMULUDQ:
		return l.liftVecBinary(ins, "vec.muludq")
	case x86asm.PMADDWD:
		return l.liftVecBinary(ins, "vec.maddwd")
	case x86asm.PSADBW:
		return l.liftVecBinary(ins, "vec.sadbw")

	// Min / Max / Avg / Abs
	case x86asm.PMINUB:
		return l.liftVecBinary(ins, "vec.min.u8")
	case x86asm.PMAXUB:
		return l.liftVecBinary(ins, "vec.max.u8")
	case x86asm.PMINSB:
		return l.liftVecBinary(ins, "vec.min.s8")
	case x86asm.PMAXSB:
		return l.liftVecBinary(ins, "vec.max.s8")
	case x86asm.PMINSW:
		return l.liftVecBinary(ins, "vec.min.s16")
	case x86asm.PMAXSW:
		return l.liftVecBinary(ins, "vec.max.s16")
	case x86asm.PMINUW:
		return l.liftVecBinary(ins, "vec.min.u16")
	case x86asm.PMAXUW:
		return l.liftVecBinary(ins, "vec.max.u16")
	case x86asm.PMINSD:
		return l.liftVecBinary(ins, "vec.min.s32")
	case x86asm.PMAXSD:
		return l.liftVecBinary(ins, "vec.max.s32")
	case x86asm.PMINUD:
		return l.liftVecBinary(ins, "vec.min.u32")
	case x86asm.PMAXUD:
		return l.liftVecBinary(ins, "vec.max.u32")
	case x86asm.PAVGB:
		return l.liftVecBinary(ins, "vec.avg.u8")
	case x86asm.PAVGW:
		return l.liftVecBinary(ins, "vec.avg.u16")
	case x86asm.PABSB:
		return l.liftVecUnary(ins, "vec.abs.i8")
	case x86asm.PABSW:
		return l.liftVecUnary(ins, "vec.abs.i16")
	case x86asm.PABSD:
		return l.liftVecUnary(ins, "vec.abs.i32")

	// Shifts (immediate or XMM count)
	case x86asm.PSLLW:
		return l.liftVecShift(ins, "vec.shl.i16")
	case x86asm.PSLLD:
		return l.liftVecShift(ins, "vec.shl.i32")
	case x86asm.PSLLQ:
		return l.liftVecShift(ins, "vec.shl.i64")
	case x86asm.PSRLW:
		return l.liftVecShift(ins, "vec.lshr.i16")
	case x86asm.PSRLD:
		return l.liftVecShift(ins, "vec.lshr.i32")
	case x86asm.PSRLQ:
		return l.liftVecShift(ins, "vec.lshr.i64")
	case x86asm.PSRAW:
		return l.liftVecShift(ins, "vec.ashr.i16")
	case x86asm.PSRAD:
		return l.liftVecShift(ins, "vec.ashr.i32")
	case x86asm.PSLLDQ:
		return l.liftVecShift(ins, "vec.shl_bytes")
	case x86asm.PSRLDQ:
		return l.liftVecShift(ins, "vec.shr_bytes")

	// Compares & movemask
	case x86asm.PCMPEQB:
		return l.liftVecBinaryOrSelf(ins, "vec.cmpeq.i8", "vec.allones")
	case x86asm.PCMPEQW:
		return l.liftVecBinaryOrSelf(ins, "vec.cmpeq.i16", "vec.allones")
	case x86asm.PCMPEQD:
		return l.liftVecBinaryOrSelf(ins, "vec.cmpeq.i32", "vec.allones")
	case x86asm.PCMPEQQ:
		return l.liftVecBinaryOrSelf(ins, "vec.cmpeq.i64", "vec.allones")
	case x86asm.PCMPGTB:
		return l.liftVecBinary(ins, "vec.cmpgt.i8")
	case x86asm.PCMPGTW:
		return l.liftVecBinary(ins, "vec.cmpgt.i16")
	case x86asm.PCMPGTD:
		return l.liftVecBinary(ins, "vec.cmpgt.i32")
	case x86asm.PCMPGTQ:
		return l.liftVecBinary(ins, "vec.cmpgt.i64")
	case x86asm.PMOVMSKB:
		return l.liftVecMoveMask(ins)

	// Shuffles, unpacks, packs, align, extract/insert, zero/sign-extend
	case x86asm.PSHUFD:
		return l.liftVecUnaryImm(ins, "vec.shufd")
	case x86asm.PSHUFLW:
		return l.liftVecUnaryImm(ins, "vec.shuflw")
	case x86asm.PSHUFHW:
		return l.liftVecUnaryImm(ins, "vec.shufhw")
	case x86asm.PSHUFB:
		return l.liftVecBinary(ins, "vec.shufb")
	case x86asm.PUNPCKLBW:
		return l.liftVecBinary(ins, "vec.punpckl.i8")
	case x86asm.PUNPCKHBW:
		return l.liftVecBinary(ins, "vec.punpckh.i8")
	case x86asm.PUNPCKLWD:
		return l.liftVecBinary(ins, "vec.punpckl.i16")
	case x86asm.PUNPCKHWD:
		return l.liftVecBinary(ins, "vec.punpckh.i16")
	case x86asm.PUNPCKLDQ:
		return l.liftVecBinary(ins, "vec.punpckl.i32")
	case x86asm.PUNPCKHDQ:
		return l.liftVecBinary(ins, "vec.punpckh.i32")
	case x86asm.PUNPCKLQDQ:
		return l.liftVecBinary(ins, "vec.punpckl.i64")
	case x86asm.PUNPCKHQDQ:
		return l.liftVecBinary(ins, "vec.punpckh.i64")
	case x86asm.PACKSSWB:
		return l.liftVecBinary(ins, "vec.packsswb")
	case x86asm.PACKUSWB:
		return l.liftVecBinary(ins, "vec.packuswb")
	case x86asm.PACKSSDW:
		return l.liftVecBinary(ins, "vec.packssdw")
	case x86asm.PACKUSDW:
		return l.liftVecBinary(ins, "vec.packusdw")
	case x86asm.PALIGNR:
		return l.liftVecBinaryImm(ins, "vec.palignr")
	case x86asm.PEXTRB:
		return l.liftVecExtract(ins, "vec.pextr.u8", 8)
	case x86asm.PEXTRW:
		return l.liftVecExtract(ins, "vec.pextr.u16", 16)
	case x86asm.PEXTRD:
		return l.liftVecExtract(ins, "vec.pextr.u32", 32)
	case x86asm.PEXTRQ:
		return l.liftVecExtract(ins, "vec.pextr.u64", 64)
	case x86asm.PINSRB:
		return l.liftVecInsert(ins, "vec.pinsr.i8", 8)
	case x86asm.PINSRW:
		return l.liftVecInsert(ins, "vec.pinsr.i16", 16)
	case x86asm.PINSRD:
		return l.liftVecInsert(ins, "vec.pinsr.i32", 32)
	case x86asm.PINSRQ:
		return l.liftVecInsert(ins, "vec.pinsr.i64", 64)
	case x86asm.PMOVZXBW:
		return l.liftVecExtend(ins, "vec.zext_lo.8_16", 8)
	case x86asm.PMOVZXBD:
		return l.liftVecExtend(ins, "vec.zext_lo.8_32", 4)
	case x86asm.PMOVZXBQ:
		return l.liftVecExtend(ins, "vec.zext_lo.8_64", 2)
	case x86asm.PMOVZXWD:
		return l.liftVecExtend(ins, "vec.zext_lo.16_32", 8)
	case x86asm.PMOVZXWQ:
		return l.liftVecExtend(ins, "vec.zext_lo.16_64", 4)
	case x86asm.PMOVZXDQ:
		return l.liftVecExtend(ins, "vec.zext_lo.32_64", 8)
	case x86asm.PMOVSXBW:
		return l.liftVecExtend(ins, "vec.sext_lo.8_16", 8)
	case x86asm.PMOVSXBD:
		return l.liftVecExtend(ins, "vec.sext_lo.8_32", 4)
	case x86asm.PMOVSXBQ:
		return l.liftVecExtend(ins, "vec.sext_lo.8_64", 2)
	case x86asm.PMOVSXWD:
		return l.liftVecExtend(ins, "vec.sext_lo.16_32", 8)
	case x86asm.PMOVSXWQ:
		return l.liftVecExtend(ins, "vec.sext_lo.16_64", 4)
	case x86asm.PMOVSXDQ:
		return l.liftVecExtend(ins, "vec.sext_lo.32_64", 8)
	case x86asm.MOVHLPS:
		return l.liftVecBinary(ins, "vec.movhlps")
	case x86asm.MOVLHPS:
		return l.liftVecBinary(ins, "vec.movlhps")
	case x86asm.SHUFPS:
		return l.liftVecBinaryImm(ins, "vec.shufps")
	case x86asm.SHUFPD:
		return l.liftVecBinaryImm(ins, "vec.shufpd")
	case x86asm.ADDPD:
		return l.liftVecBinary(ins, "vec.add.f64")
	case x86asm.SUBPD:
		return l.liftVecBinary(ins, "vec.sub.f64")
	case x86asm.MULPD:
		return l.liftVecBinary(ins, "vec.mul.f64")
	case x86asm.DIVPD:
		return l.liftVecBinary(ins, "vec.div.f64")
	case x86asm.ADDPS:
		return l.liftVecBinary(ins, "vec.add.f32")
	case x86asm.SUBPS:
		return l.liftVecBinary(ins, "vec.sub.f32")
	case x86asm.MULPS:
		return l.liftVecBinary(ins, "vec.mul.f32")
	case x86asm.DIVPS:
		return l.liftVecBinary(ins, "vec.div.f32")
	case x86asm.UNPCKHPD:
		return l.liftVecBinary(ins, "vec.punpckh.i64")
	case x86asm.UNPCKLPD:
		return l.liftVecBinary(ins, "vec.punpckl.i64")
	case x86asm.UNPCKHPS:
		return l.liftVecBinary(ins, "vec.punpckh.i32")
	case x86asm.UNPCKLPS:
		return l.liftVecBinary(ins, "vec.punpckl.i32")
	case x86asm.CVTDQ2PD:
		return l.liftVecExtend(ins, "vec.cvtdq2pd", 8)
	}
	return false
}

func (l *lifter) isXMM128(arg x86asm.Arg) (string, bool) {
	name, bits, ok := l.vectorRegisterOperand(arg)
	if !ok || bits != 128 {
		return "", false
	}
	return name, true
}

func (l *lifter) readVec128Source(ins instruction, arg x86asm.Arg) (core.ValueID, bool) {
	if name, ok := l.isXMM128(arg); ok {
		return l.readRegister(ins.address, name, 128), true
	}
	if mem, ok := arg.(x86asm.Mem); ok {
		addr := l.address(ins, mem)
		res := l.newValue(core.TypeInteger, 128)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("vec.load128"), l.value(addr)}, []core.Value{res}, nil, core.EffectReadMemory, ins.address)
		return res.ID, true
	}
	return 0, false
}

func (l *lifter) liftVecMove128(ins instruction) bool {
	a := args(ins)
	if len(a) != 2 {
		return false
	}
	if dstName, ok := l.isXMM128(a[0]); ok {
		src, okS := l.readVec128Source(ins, a[1])
		if !okS {
			return false
		}
		l.writeRegister(ins.address, dstName, 128, src)
		return true
	}
	if mem, ok := a[0].(x86asm.Mem); ok {
		srcName, okS := l.isXMM128(a[1])
		if !okS {
			return false
		}
		addr := l.address(ins, mem)
		val := l.readRegister(ins.address, srcName, 128)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("vec.store128"), l.value(addr), l.value(val)}, nil, nil, core.EffectWriteMemory, ins.address)
		return true
	}
	return false
}

func (l *lifter) liftVecMovScalar(ins instruction, bits uint16) bool {
	a := args(ins)
	if len(a) != 2 {
		return false
	}
	// XMM <- XMM (MOVQ xmmD, xmmS zero-extends low 64 bits to 128 bits)
	if dstName, okD := l.isXMM128(a[0]); okD {
		if srcName, okS := l.isXMM128(a[1]); okS && bits == 64 {
			src := l.readRegister(ins.address, srcName, 128)
			lo := l.newValue(core.TypeInteger, 64)
			l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("vec.to_u64"), l.value(src)}, []core.Value{lo}, nil, core.EffectNone, ins.address)
			res := l.newValue(core.TypeInteger, 128)
			l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("vec.from_u64"), l.value(lo.ID)}, []core.Value{res}, nil, core.EffectNone, ins.address)
			l.writeRegister(ins.address, dstName, 128, res.ID)
			return true
		}
		// XMM <- mem32/mem64
		if mem, okM := a[1].(x86asm.Mem); okM {
			addr := l.address(ins, mem)
			loaded := l.load(ins.address, addr, bits)
			sym := "vec.from_u64"
			if bits == 32 {
				sym = "vec.from_u32"
			}
			res := l.newValue(core.TypeInteger, 128)
			l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(sym), l.value(loaded)}, []core.Value{res}, nil, core.EffectNone, ins.address)
			l.writeRegister(ins.address, dstName, 128, res.ID)
			return true
		}
		return false
	}
	// mem32/mem64 <- XMM
	if mem, okM := a[0].(x86asm.Mem); okM {
		if srcName, okS := l.isXMM128(a[1]); okS {
			src := l.readRegister(ins.address, srcName, 128)
			sym := "vec.to_u64"
			if bits == 32 {
				sym = "vec.to_u32"
			}
			extracted := l.newValue(core.TypeInteger, bits)
			l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(sym), l.value(src)}, []core.Value{extracted}, nil, core.EffectNone, ins.address)
			addr := l.address(ins, mem)
			l.store(ins.address, addr, extracted.ID, bits)
			return true
		}
	}
	return false
}

func (l *lifter) liftVecBinaryOrSelf(ins instruction, sym, selfSym string) bool {
	a := args(ins)
	if len(a) != 2 {
		return false
	}
	dstName, okD := l.isXMM128(a[0])
	if !okD {
		return false
	}
	if srcName, okS := l.isXMM128(a[1]); okS && dstName == srcName {
		res := l.newValue(core.TypeInteger, 128)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(selfSym)}, []core.Value{res}, nil, core.EffectNone, ins.address)
		l.writeRegister(ins.address, dstName, 128, res.ID)
		return true
	}
	return l.liftVecBinary(ins, sym)
}

func (l *lifter) liftVecBinary(ins instruction, sym string) bool {
	a := args(ins)
	if len(a) != 2 {
		return false
	}
	dstName, okD := l.isXMM128(a[0])
	if !okD {
		return false
	}
	left := l.readRegister(ins.address, dstName, 128)
	right, okR := l.readVec128Source(ins, a[1])
	if !okR {
		return false
	}
	res := l.newValue(core.TypeInteger, 128)
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(sym), l.value(left), l.value(right)}, []core.Value{res}, nil, core.EffectNone, ins.address)
	l.writeRegister(ins.address, dstName, 128, res.ID)
	return true
}

func (l *lifter) liftVecUnary(ins instruction, sym string) bool {
	a := args(ins)
	if len(a) != 2 {
		return false
	}
	dstName, okD := l.isXMM128(a[0])
	if !okD {
		return false
	}
	src, okS := l.readVec128Source(ins, a[1])
	if !okS {
		return false
	}
	res := l.newValue(core.TypeInteger, 128)
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(sym), l.value(src)}, []core.Value{res}, nil, core.EffectNone, ins.address)
	l.writeRegister(ins.address, dstName, 128, res.ID)
	return true
}

func (l *lifter) liftVecShift(ins instruction, sym string) bool {
	a := args(ins)
	if len(a) != 2 {
		return false
	}
	dstName, okD := l.isXMM128(a[0])
	if !okD {
		return false
	}
	left := l.readRegister(ins.address, dstName, 128)
	var count core.ValueID
	if imm, okImm := a[1].(x86asm.Imm); okImm {
		count = l.constant(ins.address, uint64(imm)&0xFF, 64)
	} else if src, okS := l.readVec128Source(ins, a[1]); okS {
		lo := l.newValue(core.TypeInteger, 64)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("vec.to_u64"), l.value(src)}, []core.Value{lo}, nil, core.EffectNone, ins.address)
		count = lo.ID
	} else {
		return false
	}
	res := l.newValue(core.TypeInteger, 128)
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(sym), l.value(left), l.value(count)}, []core.Value{res}, nil, core.EffectNone, ins.address)
	l.writeRegister(ins.address, dstName, 128, res.ID)
	return true
}

func (l *lifter) liftVecUnaryImm(ins instruction, sym string) bool {
	a := args(ins)
	if len(a) != 3 {
		return false
	}
	dstName, okD := l.isXMM128(a[0])
	if !okD {
		return false
	}
	imm, okImm := a[2].(x86asm.Imm)
	if !okImm {
		return false
	}
	src, okS := l.readVec128Source(ins, a[1])
	if !okS {
		return false
	}
	immVal := l.constant(ins.address, uint64(imm)&0xFF, 32)
	res := l.newValue(core.TypeInteger, 128)
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(sym), l.value(src), l.value(immVal)}, []core.Value{res}, nil, core.EffectNone, ins.address)
	l.writeRegister(ins.address, dstName, 128, res.ID)
	return true
}

func (l *lifter) liftVecBinaryImm(ins instruction, sym string) bool {
	a := args(ins)
	if len(a) != 3 {
		return false
	}
	dstName, okD := l.isXMM128(a[0])
	if !okD {
		return false
	}
	imm, okImm := a[2].(x86asm.Imm)
	if !okImm {
		return false
	}
	left := l.readRegister(ins.address, dstName, 128)
	right, okR := l.readVec128Source(ins, a[1])
	if !okR {
		return false
	}
	immVal := l.constant(ins.address, uint64(imm)&0xFF, 32)
	res := l.newValue(core.TypeInteger, 128)
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(sym), l.value(left), l.value(right), l.value(immVal)}, []core.Value{res}, nil, core.EffectNone, ins.address)
	l.writeRegister(ins.address, dstName, 128, res.ID)
	return true
}

func (l *lifter) liftVecMoveMask(ins instruction) bool {
	a := args(ins)
	if len(a) != 2 {
		return false
	}
	srcName, okS := l.isXMM128(a[1])
	if !okS {
		return false
	}
	dstBits := l.argBits(ins, a[0], 32)
	dstPlace, ok := l.place(ins, a[0], dstBits)
	if !ok {
		return false
	}
	src := l.readRegister(ins.address, srcName, 128)
	res := l.newValue(core.TypeInteger, 32)
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("vec.movmskb"), l.value(src)}, []core.Value{res}, nil, core.EffectNone, ins.address)
	out := res.ID
	if dstBits == 64 {
		out = l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(out)}, 64, core.EffectNone)
	}
	l.writePlace(ins, dstPlace, out)
	return true
}

func (l *lifter) liftVecExtract(ins instruction, sym string, elemBits uint16) bool {
	a := args(ins)
	if len(a) != 3 {
		return false
	}
	srcName, okS := l.isXMM128(a[1])
	if !okS {
		return false
	}
	imm, okImm := a[2].(x86asm.Imm)
	if !okImm {
		return false
	}
	dstBits := l.argBits(ins, a[0], elemBits)
	if dstBits == 0 {
		dstBits = elemBits
	}
	dstPlace, ok := l.place(ins, a[0], dstBits)
	if !ok {
		return false
	}
	src := l.readRegister(ins.address, srcName, 128)
	immVal := l.constant(ins.address, uint64(imm)&0xFF, 32)
	resBits := uint16(32)
	if elemBits == 64 {
		resBits = 64
	}
	res := l.newValue(core.TypeInteger, resBits)
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(sym), l.value(src), l.value(immVal)}, []core.Value{res}, nil, core.EffectNone, ins.address)
	out := res.ID
	if dstBits < resBits {
		out = l.operation(ins, core.OpTruncate, []core.Operand{l.value(out)}, dstBits, core.EffectNone)
	} else if dstBits > resBits {
		out = l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(out)}, dstBits, core.EffectNone)
	}
	l.writePlace(ins, dstPlace, out)
	return true
}

func (l *lifter) liftVecInsert(ins instruction, sym string, elemBits uint16) bool {
	a := args(ins)
	if len(a) != 3 {
		return false
	}
	dstName, okD := l.isXMM128(a[0])
	if !okD {
		return false
	}
	imm, okImm := a[2].(x86asm.Imm)
	if !okImm {
		return false
	}
	srcBits := l.argBits(ins, a[1], elemBits)
	if srcBits == 0 {
		srcBits = elemBits
	}
	val, okV := l.readSource(ins, a[1], srcBits)
	if !okV {
		return false
	}
	left := l.readRegister(ins.address, dstName, 128)
	immVal := l.constant(ins.address, uint64(imm)&0xFF, 32)
	res := l.newValue(core.TypeInteger, 128)
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(sym), l.value(left), l.value(val), l.value(immVal)}, []core.Value{res}, nil, core.EffectNone, ins.address)
	l.writeRegister(ins.address, dstName, 128, res.ID)
	return true
}

func (l *lifter) liftVecExtend(ins instruction, sym string, memBytes uint16) bool {
	a := args(ins)
	if len(a) != 2 {
		return false
	}
	dstName, okD := l.isXMM128(a[0])
	if !okD {
		return false
	}
	var src core.ValueID
	if srcName, okS := l.isXMM128(a[1]); okS {
		src = l.readRegister(ins.address, srcName, 128)
	} else if mem, okM := a[1].(x86asm.Mem); okM {
		addr := l.address(ins, mem)
		loaded := l.load(ins.address, addr, memBytes*8)
		fromSym := "vec.from_u64"
		if memBytes <= 4 {
			fromSym = "vec.from_u32"
		}
		tmp := l.newValue(core.TypeInteger, 128)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(fromSym), l.value(loaded)}, []core.Value{tmp}, nil, core.EffectNone, ins.address)
		src = tmp.ID
	} else {
		return false
	}
	res := l.newValue(core.TypeInteger, 128)
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(sym), l.value(src)}, []core.Value{res}, nil, core.EffectNone, ins.address)
	l.writeRegister(ins.address, dstName, 128, res.ID)
	return true
}

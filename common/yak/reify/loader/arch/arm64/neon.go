package arm64

import (
	"strconv"
	"strings"

	"golang.org/x/arch/arm64/arm64asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// functionHasNEON scans one decoded ARM64 function to detect whether it uses
// 128-bit NEON vector registers (qN or arranged vN.* operands). Keeping scalar
// FP-only functions out of the NEON path preserves existing scalar FP lowering.
func functionHasNEON(body function) bool {
	for _, blk := range body.blocks {
		for _, ins := range blk.instructions {
			for _, arg := range ins.inst.Args {
				if arg == nil {
					break
				}
				switch v := arg.(type) {
				case arm64asm.RegisterWithArrangement, arm64asm.RegisterWithArrangementAndIndex:
					return true
				case arm64asm.Reg:
					if v >= arm64asm.Q0 && v <= arm64asm.Q31 {
						return true
					}
					if v >= arm64asm.V0 && v <= arm64asm.V31 {
						return true
					}
				}
			}
		}
	}
	return false
}

type neonSpec struct {
	reg      string // canonical "v0".."v31"
	laneBits uint16 // 8, 16, 32, 64 (or 0 if unarranged qN/vN)
	lanes    uint16 // e.g., 16 for .16b, 8 for .8b/.8h, 4 for .4h/.4s, 2 for .2s/.2d
	index    int    // >= 0 for RegisterWithArrangementAndIndex (e.g. v0.s[2]), else -1
	isScalar bool   // true for bN/hN/sN/dN
	is64Bit  bool   // true for 64-bit arrangements (.8b, .4h, .2s, .1d)
	rawName  string // original register name (e.g. "s0", "q16", "v0")
}

func parseNeonArg(arg arm64asm.Arg) (neonSpec, bool) {
	switch v := arg.(type) {
	case arm64asm.RegisterWithArrangement:
		return parseArrangementText(v.String())
	case arm64asm.RegisterWithArrangementAndIndex:
		return parseArrangementText(v.String())
	case arm64asm.Reg:
		name, bits, ok := registerName(v)
		if !ok || !isVectorRegister(name) {
			return neonSpec{}, false
		}
		canonical := "v" + name[1:]
		spec := neonSpec{
			reg:      canonical,
			index:    -1,
			rawName:  name,
			isScalar: name[0] == 'b' || name[0] == 'h' || name[0] == 's' || name[0] == 'd',
		}
		if spec.isScalar {
			spec.laneBits = bits
			spec.lanes = 1
			spec.is64Bit = bits <= 64
		}
		return spec, true
	default:
		return neonSpec{}, false
	}
}

func parseArrangementText(text string) (neonSpec, bool) {
	text = strings.ToLower(strings.TrimSpace(text))
	head, rest, hasDot := strings.Cut(text, ".")
	if !hasDot || len(head) < 2 || (head[0] != 'v' && head[0] != 'q') {
		return neonSpec{}, false
	}
	if _, err := strconv.ParseUint(head[1:], 10, 8); err != nil {
		return neonSpec{}, false
	}
	spec := neonSpec{
		reg:     "v" + head[1:],
		index:   -1,
		rawName: head,
	}
	if brk := strings.IndexByte(rest, '['); brk >= 0 {
		end := strings.IndexByte(rest, ']')
		if end <= brk+1 {
			return neonSpec{}, false
		}
		idx, err := strconv.Atoi(rest[brk+1 : end])
		if err != nil {
			return neonSpec{}, false
		}
		spec.index = idx
		rest = rest[:brk]
	}
	switch rest {
	case "b", "16b":
		spec.laneBits, spec.lanes = 8, 16
	case "8b":
		spec.laneBits, spec.lanes, spec.is64Bit = 8, 8, true
	case "h", "8h":
		spec.laneBits, spec.lanes = 16, 8
	case "4h":
		spec.laneBits, spec.lanes, spec.is64Bit = 16, 4, true
	case "s", "4s":
		spec.laneBits, spec.lanes = 32, 4
	case "2s":
		spec.laneBits, spec.lanes, spec.is64Bit = 32, 2, true
	case "d", "2d":
		spec.laneBits, spec.lanes = 64, 2
	case "1d":
		spec.laneBits, spec.lanes, spec.is64Bit = 64, 1, true
	default:
		return neonSpec{}, false
	}
	return spec, true
}

func (l *lifter) readVec(ins instruction, reg string) core.ValueID {
	return l.readRegister(ins.address, reg, 128)
}

func (l *lifter) writeVec(ins instruction, reg string, val core.ValueID) {
	l.writeRegister(ins.address, reg, 128, val)
}

func (l *lifter) emitVecOp(ins instruction, sym string, resBits uint16, operands ...core.ValueID) core.ValueID {
	ops := make([]core.Operand, 0, len(operands)+1)
	ops = append(ops, symbolOperand(sym))
	for _, id := range operands {
		ops = append(ops, l.value(id))
	}
	res := l.newValue(core.TypeInteger, resBits)
	l.emit(core.OpIntrinsic, ops, []core.Value{res}, nil, core.EffectNone, ins.address)
	return res.ID
}

func (l *lifter) emitVecLoad128(ins instruction, addr core.ValueID) core.ValueID {
	res := l.newValue(core.TypeInteger, 128)
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("vec.load128"), l.value(addr)}, []core.Value{res}, nil, core.EffectReadMemory, ins.address)
	return res.ID
}

func (l *lifter) emitVecStore128(ins instruction, addr, val core.ValueID) {
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("vec.store128"), l.value(addr), l.value(val)}, nil, nil, core.EffectWriteMemory, ins.address)
}

// maskLow64IfNeeded clears the upper 64 bits when a 64-bit NEON D-register
// arrangement (.8b, .4h, .2s, .1d) writes a destination register.
func (l *lifter) maskLow64IfNeeded(ins instruction, val core.ValueID, is64Bit bool) core.ValueID {
	if !is64Bit {
		return val
	}
	lo := l.emitVecOp(ins, "vec.to_u64", 64, val)
	return l.emitVecOp(ins, "vec.from_u64", 128, lo)
}

// liftNEON lifts ARM64 128-bit integer NEON instructions into explicit
// architecture-neutral `vec.*` LowIR intrinsics.
func (l *lifter) liftNEON(ins instruction) bool {
	if !l.hasNEON {
		return false
	}
	a := args(ins)
	op := ins.inst.Op
	switch op {
	case arm64asm.LDR, arm64asm.LDUR:
		return l.liftNEONLoad(ins, a)
	case arm64asm.LDP:
		return l.liftNEONLoadPair(ins, a)
	case arm64asm.STR, arm64asm.STUR:
		return l.liftNEONStore(ins, a)
	case arm64asm.STP:
		return l.liftNEONStorePair(ins, a)
	case arm64asm.MOVI:
		return l.liftNEONMovi(ins, a, false)
	case arm64asm.MVNI:
		return l.liftNEONMovi(ins, a, true)
	case arm64asm.MOV:
		return l.liftNEONMov(ins, a)
	case arm64asm.INS:
		return l.liftNEONIns(ins, a)
	case arm64asm.DUP:
		return l.liftNEONDup(ins, a)
	case arm64asm.UMOV:
		return l.liftNEONExtract(ins, a, false)
	case arm64asm.SMOV:
		return l.liftNEONExtract(ins, a, true)
	case arm64asm.FMOV:
		return l.liftNEONFmov(ins, a)
	case arm64asm.AND:
		return l.liftNEONBitwiseBinary(ins, a, "vec.and")
	case arm64asm.ORR:
		return l.liftNEONOr(ins, a)
	case arm64asm.EOR:
		return l.liftNEONBitwiseBinary(ins, a, "vec.xor")
	case arm64asm.BIC:
		return l.liftNEONBic(ins, a)
	case arm64asm.MVN, arm64asm.NOT:
		return l.liftNEONNot(ins, a)
	case arm64asm.BSL, arm64asm.BIT, arm64asm.BIF:
		return l.liftNEONBitSelect(ins, a, op)
	case arm64asm.ADD:
		return l.liftNEONLaneBinary(ins, a, "vec.add.i8", "vec.add.i16", "vec.add.i32", "vec.add.i64")
	case arm64asm.SUB:
		return l.liftNEONLaneBinary(ins, a, "vec.sub.i8", "vec.sub.i16", "vec.sub.i32", "vec.sub.i64")
	case arm64asm.MUL:
		return l.liftNEONLaneBinary(ins, a, "", "vec.mul.i16", "vec.mul.i32", "")
	case arm64asm.SQADD:
		return l.liftNEONLaneBinary(ins, a, "vec.adds.s8", "vec.adds.s16", "", "")
	case arm64asm.UQADD:
		return l.liftNEONLaneBinary(ins, a, "vec.adds.u8", "vec.adds.u16", "", "")
	case arm64asm.SQSUB:
		return l.liftNEONLaneBinary(ins, a, "vec.subs.s8", "vec.subs.s16", "", "")
	case arm64asm.UQSUB:
		return l.liftNEONLaneBinary(ins, a, "vec.subs.u8", "vec.subs.u16", "", "")
	case arm64asm.SMIN:
		return l.liftNEONLaneBinary(ins, a, "vec.min.s8", "vec.min.s16", "vec.min.s32", "")
	case arm64asm.SMAX:
		return l.liftNEONLaneBinary(ins, a, "vec.max.s8", "vec.max.s16", "vec.max.s32", "")
	case arm64asm.UMIN:
		return l.liftNEONLaneBinary(ins, a, "vec.min.u8", "vec.min.u16", "vec.min.u32", "")
	case arm64asm.UMAX:
		return l.liftNEONLaneBinary(ins, a, "vec.max.u8", "vec.max.u16", "vec.max.u32", "")
	case arm64asm.URHADD:
		return l.liftNEONLaneBinary(ins, a, "vec.avg.u8", "vec.avg.u16", "", "")
	case arm64asm.ABS:
		return l.liftNEONLaneUnary(ins, a, "vec.abs.i8", "vec.abs.i16", "vec.abs.i32")
	case arm64asm.NEG:
		return l.liftNEONNeg(ins, a)
	case arm64asm.CMEQ:
		return l.liftNEONCompare(ins, a, "eq")
	case arm64asm.CMGT:
		return l.liftNEONCompare(ins, a, "gt")
	case arm64asm.CMHI:
		return l.liftNEONCompare(ins, a, "hi")
	case arm64asm.CMGE:
		return l.liftNEONCompare(ins, a, "ge")
	case arm64asm.CMHS:
		return l.liftNEONCompare(ins, a, "hs")
	case arm64asm.CMLT:
		return l.liftNEONCompare(ins, a, "lt")
	case arm64asm.CMLE:
		return l.liftNEONCompare(ins, a, "le")
	case arm64asm.UXTL:
		return l.liftNEONWiden(ins, a, false, false)
	case arm64asm.UXTL2:
		return l.liftNEONWiden(ins, a, false, true)
	case arm64asm.SXTL:
		return l.liftNEONWiden(ins, a, true, false)
	case arm64asm.SXTL2:
		return l.liftNEONWiden(ins, a, true, true)
	case arm64asm.SHL:
		return l.liftNEONShiftImm(ins, a, "", "vec.shl.i16", "vec.shl.i32", "vec.shl.i64")
	case arm64asm.USHR:
		return l.liftNEONShiftImm(ins, a, "", "vec.lshr.i16", "vec.lshr.i32", "vec.lshr.i64")
	case arm64asm.SSHR:
		return l.liftNEONShiftImm(ins, a, "", "vec.ashr.i16", "vec.ashr.i32", "")
	case arm64asm.ZIP1:
		return l.liftNEONLaneBinary(ins, a, "vec.punpckl.i8", "vec.punpckl.i16", "vec.punpckl.i32", "vec.punpckl.i64")
	case arm64asm.ZIP2:
		return l.liftNEONLaneBinary(ins, a, "vec.punpckh.i8", "vec.punpckh.i16", "vec.punpckh.i32", "vec.punpckh.i64")
	case arm64asm.UZP1:
		return l.liftNEONLaneBinary(ins, a, "vec.uzp1.i8", "vec.uzp1.i16", "vec.uzp1.i32", "")
	case arm64asm.UZP2:
		return l.liftNEONLaneBinary(ins, a, "vec.uzp2.i8", "vec.uzp2.i16", "vec.uzp2.i32", "")
	case arm64asm.TRN1:
		return l.liftNEONLaneBinary(ins, a, "vec.trn1.i8", "vec.trn1.i16", "vec.trn1.i32", "")
	case arm64asm.TRN2:
		return l.liftNEONLaneBinary(ins, a, "vec.trn2.i8", "vec.trn2.i16", "vec.trn2.i32", "")
	case arm64asm.EXT:
		return l.liftNEONExt(ins, a)
	case arm64asm.ADDV:
		return l.liftNEONAddv(ins, a)
	case arm64asm.ADDP:
		return l.liftNEONLaneBinary(ins, a, "", "", "vec.addp.i32", "")
	}
	return false
}

func (l *lifter) liftNEONLoad(ins instruction, a []arm64asm.Arg) bool {
	if len(a) != 2 {
		return false
	}
	dst, ok := parseNeonArg(a[0])
	if !ok {
		return false
	}
	ptr := l.memoryOperand(ins, a[1])
	if ptr == 0 {
		if offset, ok := pcRelative(a[1]); ok {
			ptr = l.pointerConstant(ins.address, ins.address+uint64(offset))
		}
	}
	if ptr == 0 {
		return false
	}
	if !dst.isScalar {
		val := l.emitVecLoad128(ins, ptr)
		l.writeVec(ins, dst.reg, val)
		l.postUpdate(ins, a[1])
		return true
	}
	if dst.laneBits == 32 || dst.laneBits == 64 {
		loaded := l.loadValue(ins.address, ptr, dst.laneBits)
		sym := "vec.from_u64"
		if dst.laneBits == 32 {
			sym = "vec.from_u32"
		}
		vec := l.emitVecOp(ins, sym, 128, loaded)
		l.writeVec(ins, dst.reg, vec)
		l.postUpdate(ins, a[1])
		return true
	}
	return false
}

func (l *lifter) liftNEONLoadPair(ins instruction, a []arm64asm.Arg) bool {
	if len(a) != 3 {
		return false
	}
	d1, ok1 := parseNeonArg(a[0])
	d2, ok2 := parseNeonArg(a[1])
	if !ok1 || !ok2 || d1.isScalar || d2.isScalar {
		return false
	}
	base, disp, mode, ok := memoryAddress(a[2])
	if !ok {
		return false
	}
	ptrDisp := disp
	if mode == arm64asm.AddrPostIndex {
		ptrDisp = 0
	}
	ptr1 := l.addressFromBase(ins, base, ptrDisp)
	v1 := l.emitVecLoad128(ins, ptr1)
	l.writeVec(ins, d1.reg, v1)
	off := l.constant(ins.address, 16, 64)
	ptr2 := l.addAddress(ins, ptr1, off)
	v2 := l.emitVecLoad128(ins, ptr2)
	l.writeVec(ins, d2.reg, v2)
	l.postUpdate(ins, a[2])
	return true
}

func (l *lifter) liftNEONStore(ins instruction, a []arm64asm.Arg) bool {
	if len(a) != 2 {
		return false
	}
	src, ok := parseNeonArg(a[0])
	if !ok {
		return false
	}
	ptr := l.memoryOperand(ins, a[1])
	if ptr == 0 {
		return false
	}
	if !src.isScalar {
		val := l.readVec(ins, src.reg)
		l.emitVecStore128(ins, ptr, val)
		l.postUpdate(ins, a[1])
		return true
	}
	if src.laneBits == 32 || src.laneBits == 64 {
		vec := l.readVec(ins, src.reg)
		sym := "vec.to_u64"
		if src.laneBits == 32 {
			sym = "vec.to_u32"
		}
		extracted := l.emitVecOp(ins, sym, src.laneBits, vec)
		l.storeValue(ins.address, ptr, extracted)
		l.postUpdate(ins, a[1])
		return true
	}
	return false
}

func (l *lifter) liftNEONStorePair(ins instruction, a []arm64asm.Arg) bool {
	if len(a) != 3 {
		return false
	}
	s1, ok1 := parseNeonArg(a[0])
	s2, ok2 := parseNeonArg(a[1])
	if !ok1 || !ok2 || s1.isScalar || s2.isScalar {
		return false
	}
	base, disp, mode, ok := memoryAddress(a[2])
	if !ok {
		return false
	}
	ptrDisp := disp
	if mode == arm64asm.AddrPostIndex {
		ptrDisp = 0
	}
	ptr1 := l.addressFromBase(ins, base, ptrDisp)
	v1 := l.readVec(ins, s1.reg)
	v2 := l.readVec(ins, s2.reg)
	l.emitVecStore128(ins, ptr1, v1)
	off := l.constant(ins.address, 16, 64)
	ptr2 := l.addAddress(ins, ptr1, off)
	l.emitVecStore128(ins, ptr2, v2)
	l.postUpdate(ins, a[2])
	return true
}

func (l *lifter) liftNEONMovi(ins instruction, a []arm64asm.Arg, invert bool) bool {
	if len(a) != 2 {
		return false
	}
	dst, ok := parseNeonArg(a[0])
	if !ok || dst.laneBits == 0 {
		return false
	}
	imm, ok := immediateValue(a[1])
	if !ok {
		return false
	}
	if raw, shift, ok := immediateShift(a[1]); ok {
		imm = raw << shift
	}
	if invert {
		imm = ^imm
	}
	if !dst.is64Bit && imm == 0 {
		res := l.emitVecOp(ins, "vec.zero", 128)
		l.writeVec(ins, dst.reg, res)
		return true
	}
	var sym string
	var bits uint16
	switch dst.laneBits {
	case 8:
		sym, bits = "vec.splat.u8", 32
		imm &= 0xff
	case 16:
		sym, bits = "vec.splat.u16", 32
		imm &= 0xffff
	case 32:
		sym, bits = "vec.splat.u32", 32
		imm &= 0xffffffff
	case 64:
		sym, bits = "vec.splat.u64", 64
	default:
		return false
	}
	c := l.constant(ins.address, imm, bits)
	res := l.emitVecOp(ins, sym, 128, c)
	res = l.maskLow64IfNeeded(ins, res, dst.is64Bit)
	l.writeVec(ins, dst.reg, res)
	return true
}

func (l *lifter) liftNEONMov(ins instruction, a []arm64asm.Arg) bool {
	if len(a) != 2 {
		return false
	}
	dst, okD := parseNeonArg(a[0])
	src, okS := parseNeonArg(a[1])
	if okD && okS && dst.index < 0 && src.index < 0 && !dst.isScalar && !src.isScalar {
		v := l.readVec(ins, src.reg)
		v = l.maskLow64IfNeeded(ins, v, dst.is64Bit)
		l.writeVec(ins, dst.reg, v)
		return true
	}
	if okD && dst.index >= 0 {
		return l.liftNEONIns(ins, a)
	}
	if okS && src.index >= 0 {
		return l.liftNEONExtract(ins, a, false)
	}
	return false
}

func (l *lifter) liftNEONIns(ins instruction, a []arm64asm.Arg) bool {
	if len(a) != 2 {
		return false
	}
	dst, okD := parseNeonArg(a[0])
	if !okD || dst.index < 0 {
		return false
	}
	var sym string
	var valBits uint16
	switch dst.laneBits {
	case 8:
		sym, valBits = "vec.pinsr.i8", 32
	case 16:
		sym, valBits = "vec.pinsr.i16", 32
	case 32:
		sym, valBits = "vec.pinsr.i32", 32
	case 64:
		sym, valBits = "vec.pinsr.i64", 64
	default:
		return false
	}
	var elem core.ValueID
	if src, okS := parseNeonArg(a[1]); okS && src.index >= 0 {
		exSym := pextrSym(src.laneBits)
		if exSym == "" {
			return false
		}
		sv := l.readVec(ins, src.reg)
		sidx := l.constant(ins.address, uint64(src.index), 32)
		elem = l.emitVecOp(ins, exSym, valBits, sv, sidx)
	} else if gprName, gprBits, okG := argRegister(a[1]); okG && !isVectorRegister(gprName) {
		elem = l.readRegister(ins.address, gprName, gprBits)
		if gprBits != valBits {
			elem = l.coerce(ins, elem, gprBits, valBits, false)
		}
	} else {
		return false
	}
	dv := l.readVec(ins, dst.reg)
	didx := l.constant(ins.address, uint64(dst.index), 32)
	res := l.emitVecOp(ins, sym, 128, dv, elem, didx)
	l.writeVec(ins, dst.reg, res)
	return true
}

func (l *lifter) liftNEONDup(ins instruction, a []arm64asm.Arg) bool {
	if len(a) != 2 {
		return false
	}
	dst, okD := parseNeonArg(a[0])
	if !okD || dst.laneBits == 0 {
		return false
	}
	var splatSym string
	var elemBits uint16
	switch dst.laneBits {
	case 8:
		splatSym, elemBits = "vec.splat.u8", 32
	case 16:
		splatSym, elemBits = "vec.splat.u16", 32
	case 32:
		splatSym, elemBits = "vec.splat.u32", 32
	case 64:
		splatSym, elemBits = "vec.splat.u64", 64
	default:
		return false
	}
	var elem core.ValueID
	if src, okS := parseNeonArg(a[1]); okS && src.index >= 0 {
		exSym := pextrSym(src.laneBits)
		if exSym == "" {
			return false
		}
		sv := l.readVec(ins, src.reg)
		idx := l.constant(ins.address, uint64(src.index), 32)
		elem = l.emitVecOp(ins, exSym, elemBits, sv, idx)
	} else if gprName, gprBits, okG := argRegister(a[1]); okG && !isVectorRegister(gprName) {
		elem = l.readRegister(ins.address, gprName, gprBits)
		if gprBits != elemBits {
			elem = l.coerce(ins, elem, gprBits, elemBits, false)
		}
	} else {
		return false
	}
	res := l.emitVecOp(ins, splatSym, 128, elem)
	res = l.maskLow64IfNeeded(ins, res, dst.is64Bit)
	l.writeVec(ins, dst.reg, res)
	return true
}

func pextrSym(laneBits uint16) string {
	switch laneBits {
	case 8:
		return "vec.pextr.u8"
	case 16:
		return "vec.pextr.u16"
	case 32:
		return "vec.pextr.u32"
	case 64:
		return "vec.pextr.u64"
	default:
		return ""
	}
}

func (l *lifter) liftNEONExtract(ins instruction, a []arm64asm.Arg, signed bool) bool {
	if len(a) != 2 {
		return false
	}
	dstName, dstBits, okD := argRegister(a[0])
	if !okD || isVectorRegister(dstName) {
		return false
	}
	src, okS := parseNeonArg(a[1])
	if !okS || src.index < 0 {
		return false
	}
	sym := pextrSym(src.laneBits)
	if sym == "" {
		return false
	}
	sv := l.readVec(ins, src.reg)
	idx := l.constant(ins.address, uint64(src.index), 32)
	resBits := uint16(32)
	if src.laneBits == 64 {
		resBits = 64
	}
	extracted := l.emitVecOp(ins, sym, resBits, sv, idx)
	out := extracted
	if signed && src.laneBits < dstBits {
		narrow := l.coerce(ins, out, resBits, src.laneBits, false)
		out = l.operation(ins, core.OpSignExtend, []core.Operand{l.value(narrow)}, dstBits, core.EffectNone)
	} else if dstBits != resBits {
		out = l.coerce(ins, out, resBits, dstBits, false)
	}
	l.writeRegister(ins.address, dstName, dstBits, out)
	return true
}

func (l *lifter) liftNEONFmov(ins instruction, a []arm64asm.Arg) bool {
	if len(a) != 2 {
		return false
	}
	// GPR <- S/D scalar vector reg (bitcast low 32/64 bits out of vN)
	if dstName, dstBits, okD := argRegister(a[0]); okD && !isVectorRegister(dstName) {
		if src, okS := parseNeonArg(a[1]); okS && src.isScalar && (src.laneBits == 32 || src.laneBits == 64) {
			sv := l.readVec(ins, src.reg)
			sym := "vec.to_u64"
			resBits := uint16(64)
			if src.laneBits == 32 {
				sym, resBits = "vec.to_u32", 32
			}
			out := l.emitVecOp(ins, sym, resBits, sv)
			if dstBits != resBits {
				out = l.coerce(ins, out, resBits, dstBits, false)
			}
			l.writeRegister(ins.address, dstName, dstBits, out)
			return true
		}
	}
	// S/D scalar vector reg <- GPR (bitcast into low 32/64 bits of vN, zeroing high bits)
	if dst, okD := parseNeonArg(a[0]); okD && dst.isScalar && (dst.laneBits == 32 || dst.laneBits == 64) {
		if srcName, srcBits, okS := argRegister(a[1]); okS && !isVectorRegister(srcName) {
			v := l.readRegister(ins.address, srcName, srcBits)
			if srcBits != dst.laneBits {
				v = l.coerce(ins, v, srcBits, dst.laneBits, false)
			}
			sym := "vec.from_u64"
			if dst.laneBits == 32 {
				sym = "vec.from_u32"
			}
			res := l.emitVecOp(ins, sym, 128, v)
			l.writeVec(ins, dst.reg, res)
			return true
		}
	}
	return false
}

func (l *lifter) liftNEONBitwiseBinary(ins instruction, a []arm64asm.Arg, sym string) bool {
	if len(a) != 3 {
		return false
	}
	dst, okD := parseNeonArg(a[0])
	s1, ok1 := parseNeonArg(a[1])
	s2, ok2 := parseNeonArg(a[2])
	if !okD || !ok1 || !ok2 || dst.isScalar || s1.isScalar || s2.isScalar {
		return false
	}
	if sym == "vec.xor" && s1.reg == s2.reg {
		res := l.emitVecOp(ins, "vec.zero", 128)
		l.writeVec(ins, dst.reg, res)
		return true
	}
	v1 := l.readVec(ins, s1.reg)
	v2 := l.readVec(ins, s2.reg)
	res := l.emitVecOp(ins, sym, 128, v1, v2)
	res = l.maskLow64IfNeeded(ins, res, dst.is64Bit)
	l.writeVec(ins, dst.reg, res)
	return true
}

func (l *lifter) liftNEONOr(ins instruction, a []arm64asm.Arg) bool {
	if len(a) != 3 {
		return false
	}
	dst, okD := parseNeonArg(a[0])
	s1, ok1 := parseNeonArg(a[1])
	s2, ok2 := parseNeonArg(a[2])
	if !okD || !ok1 || !ok2 || dst.isScalar || s1.isScalar || s2.isScalar {
		return false
	}
	if s1.reg == s2.reg {
		v := l.readVec(ins, s1.reg)
		v = l.maskLow64IfNeeded(ins, v, dst.is64Bit)
		l.writeVec(ins, dst.reg, v)
		return true
	}
	return l.liftNEONBitwiseBinary(ins, a, "vec.or")
}

func (l *lifter) liftNEONBic(ins instruction, a []arm64asm.Arg) bool {
	if len(a) != 3 {
		return false
	}
	dst, okD := parseNeonArg(a[0])
	s1, ok1 := parseNeonArg(a[1])
	s2, ok2 := parseNeonArg(a[2])
	if !okD || !ok1 || !ok2 || dst.isScalar || s1.isScalar || s2.isScalar {
		return false
	}
	// ARM64 BIC Vd, Vn, Vm = Vn & ~Vm = vec.andn(Vm, Vn).
	v1 := l.readVec(ins, s1.reg)
	v2 := l.readVec(ins, s2.reg)
	res := l.emitVecOp(ins, "vec.andn", 128, v2, v1)
	res = l.maskLow64IfNeeded(ins, res, dst.is64Bit)
	l.writeVec(ins, dst.reg, res)
	return true
}

func (l *lifter) liftNEONNot(ins instruction, a []arm64asm.Arg) bool {
	if len(a) != 2 {
		return false
	}
	dst, okD := parseNeonArg(a[0])
	src, okS := parseNeonArg(a[1])
	if !okD || !okS || dst.isScalar || src.isScalar {
		return false
	}
	v := l.readVec(ins, src.reg)
	res := l.emitVecOp(ins, "vec.not", 128, v)
	res = l.maskLow64IfNeeded(ins, res, dst.is64Bit)
	l.writeVec(ins, dst.reg, res)
	return true
}

func (l *lifter) liftNEONBitSelect(ins instruction, a []arm64asm.Arg, op arm64asm.Op) bool {
	if len(a) != 3 {
		return false
	}
	dst, okD := parseNeonArg(a[0])
	s1, ok1 := parseNeonArg(a[1])
	s2, ok2 := parseNeonArg(a[2])
	if !okD || !ok1 || !ok2 || dst.isScalar || s1.isScalar || s2.isScalar {
		return false
	}
	vd := l.readVec(ins, dst.reg)
	vn := l.readVec(ins, s1.reg)
	vm := l.readVec(ins, s2.reg)
	var mask, onTrue, onFalse core.ValueID
	switch op {
	case arm64asm.BSL:
		// BSL Vd, Vn, Vm: Vd = (Vd & Vn) | (~Vd & Vm)
		mask, onTrue, onFalse = vd, vn, vm
	case arm64asm.BIT:
		// BIT Vd, Vn, Vm: Vd = (Vm & Vn) | (~Vm & Vd)
		mask, onTrue, onFalse = vm, vn, vd
	case arm64asm.BIF:
		// BIF Vd, Vn, Vm: Vd = (Vm & Vd) | (~Vm & Vn)
		mask, onTrue, onFalse = vm, vd, vn
	default:
		return false
	}
	hi := l.emitVecOp(ins, "vec.and", 128, mask, onTrue)
	lo := l.emitVecOp(ins, "vec.andn", 128, mask, onFalse)
	res := l.emitVecOp(ins, "vec.or", 128, hi, lo)
	res = l.maskLow64IfNeeded(ins, res, dst.is64Bit)
	l.writeVec(ins, dst.reg, res)
	return true
}

func selectLaneSym(laneBits uint16, s8, s16, s32, s64 string) string {
	switch laneBits {
	case 8:
		return s8
	case 16:
		return s16
	case 32:
		return s32
	case 64:
		return s64
	default:
		return ""
	}
}

func (l *lifter) liftNEONLaneBinary(ins instruction, a []arm64asm.Arg, s8, s16, s32, s64 string) bool {
	if len(a) != 3 {
		return false
	}
	dst, okD := parseNeonArg(a[0])
	s1, ok1 := parseNeonArg(a[1])
	s2, ok2 := parseNeonArg(a[2])
	if !okD || !ok1 || !ok2 || dst.isScalar || s1.isScalar || s2.isScalar {
		return false
	}
	sym := selectLaneSym(dst.laneBits, s8, s16, s32, s64)
	if sym == "" {
		return false
	}
	v1 := l.readVec(ins, s1.reg)
	v2 := l.readVec(ins, s2.reg)
	res := l.emitVecOp(ins, sym, 128, v1, v2)
	res = l.maskLow64IfNeeded(ins, res, dst.is64Bit)
	l.writeVec(ins, dst.reg, res)
	return true
}

func (l *lifter) liftNEONLaneUnary(ins instruction, a []arm64asm.Arg, s8, s16, s32 string) bool {
	if len(a) != 2 {
		return false
	}
	dst, okD := parseNeonArg(a[0])
	src, okS := parseNeonArg(a[1])
	if !okD || !okS || dst.isScalar || src.isScalar {
		return false
	}
	sym := selectLaneSym(dst.laneBits, s8, s16, s32, "")
	if sym == "" {
		return false
	}
	v := l.readVec(ins, src.reg)
	res := l.emitVecOp(ins, sym, 128, v)
	res = l.maskLow64IfNeeded(ins, res, dst.is64Bit)
	l.writeVec(ins, dst.reg, res)
	return true
}

func (l *lifter) liftNEONNeg(ins instruction, a []arm64asm.Arg) bool {
	if len(a) != 2 {
		return false
	}
	dst, okD := parseNeonArg(a[0])
	src, okS := parseNeonArg(a[1])
	if !okD || !okS || dst.isScalar || src.isScalar {
		return false
	}
	sym := selectLaneSym(dst.laneBits, "vec.sub.i8", "vec.sub.i16", "vec.sub.i32", "vec.sub.i64")
	if sym == "" {
		return false
	}
	zero := l.emitVecOp(ins, "vec.zero", 128)
	v := l.readVec(ins, src.reg)
	res := l.emitVecOp(ins, sym, 128, zero, v)
	res = l.maskLow64IfNeeded(ins, res, dst.is64Bit)
	l.writeVec(ins, dst.reg, res)
	return true
}

func (l *lifter) liftNEONCompare(ins instruction, a []arm64asm.Arg, kind string) bool {
	if len(a) != 3 {
		return false
	}
	dst, okD := parseNeonArg(a[0])
	s1, ok1 := parseNeonArg(a[1])
	if !okD || !ok1 || dst.isScalar || s1.isScalar {
		return false
	}
	v1 := l.readVec(ins, s1.reg)
	var v2 core.ValueID
	if s2, ok2 := parseNeonArg(a[2]); ok2 && !s2.isScalar {
		v2 = l.readVec(ins, s2.reg)
	} else if imm, okI := immediateValue(a[2]); okI && imm == 0 {
		v2 = l.emitVecOp(ins, "vec.zero", 128)
	} else {
		return false
	}
	var res core.ValueID
	switch kind {
	case "eq":
		sym := selectLaneSym(dst.laneBits, "vec.cmpeq.i8", "vec.cmpeq.i16", "vec.cmpeq.i32", "vec.cmpeq.i64")
		if sym == "" {
			return false
		}
		res = l.emitVecOp(ins, sym, 128, v1, v2)
	case "gt":
		sym := selectLaneSym(dst.laneBits, "vec.cmpgt.i8", "vec.cmpgt.i16", "vec.cmpgt.i32", "vec.cmpgt.i64")
		if sym == "" {
			return false
		}
		res = l.emitVecOp(ins, sym, 128, v1, v2)
	case "hi":
		sym := selectLaneSym(dst.laneBits, "vec.cmpgt.u8", "vec.cmpgt.u16", "vec.cmpgt.u32", "")
		if sym == "" {
			return false
		}
		res = l.emitVecOp(ins, sym, 128, v1, v2)
	case "ge":
		sym := selectLaneSym(dst.laneBits, "vec.cmpgt.i8", "vec.cmpgt.i16", "vec.cmpgt.i32", "vec.cmpgt.i64")
		if sym == "" {
			return false
		}
		lt := l.emitVecOp(ins, sym, 128, v2, v1)
		res = l.emitVecOp(ins, "vec.not", 128, lt)
	case "hs":
		sym := selectLaneSym(dst.laneBits, "vec.cmpgt.u8", "vec.cmpgt.u16", "vec.cmpgt.u32", "")
		if sym == "" {
			return false
		}
		lt := l.emitVecOp(ins, sym, 128, v2, v1)
		res = l.emitVecOp(ins, "vec.not", 128, lt)
	case "lt":
		sym := selectLaneSym(dst.laneBits, "vec.cmpgt.i8", "vec.cmpgt.i16", "vec.cmpgt.i32", "vec.cmpgt.i64")
		if sym == "" {
			return false
		}
		res = l.emitVecOp(ins, sym, 128, v2, v1)
	case "le":
		sym := selectLaneSym(dst.laneBits, "vec.cmpgt.i8", "vec.cmpgt.i16", "vec.cmpgt.i32", "vec.cmpgt.i64")
		if sym == "" {
			return false
		}
		gt := l.emitVecOp(ins, sym, 128, v1, v2)
		res = l.emitVecOp(ins, "vec.not", 128, gt)
	default:
		return false
	}
	res = l.maskLow64IfNeeded(ins, res, dst.is64Bit)
	l.writeVec(ins, dst.reg, res)
	return true
}

func (l *lifter) liftNEONWiden(ins instruction, a []arm64asm.Arg, signed, high bool) bool {
	if len(a) != 2 {
		return false
	}
	dst, okD := parseNeonArg(a[0])
	src, okS := parseNeonArg(a[1])
	if !okD || !okS || dst.isScalar || src.isScalar {
		return false
	}
	prefix := "vec.zext_"
	if signed {
		prefix = "vec.sext_"
	}
	half := "lo."
	if high {
		half = "hi."
	}
	var suffix string
	switch {
	case src.laneBits == 8 && dst.laneBits == 16:
		suffix = "8_16"
	case src.laneBits == 16 && dst.laneBits == 32:
		suffix = "16_32"
	case src.laneBits == 32 && dst.laneBits == 64:
		suffix = "32_64"
	default:
		return false
	}
	sv := l.readVec(ins, src.reg)
	res := l.emitVecOp(ins, prefix+half+suffix, 128, sv)
	l.writeVec(ins, dst.reg, res)
	return true
}

func (l *lifter) liftNEONShiftImm(ins instruction, a []arm64asm.Arg, s8, s16, s32, s64 string) bool {
	if len(a) != 3 {
		return false
	}
	dst, okD := parseNeonArg(a[0])
	src, okS := parseNeonArg(a[1])
	imm, okI := immediateValue(a[2])
	if !okD || !okS || !okI || dst.isScalar || src.isScalar {
		return false
	}
	sym := selectLaneSym(dst.laneBits, s8, s16, s32, s64)
	if sym == "" {
		return false
	}
	sv := l.readVec(ins, src.reg)
	cnt := l.constant(ins.address, imm, 64)
	res := l.emitVecOp(ins, sym, 128, sv, cnt)
	res = l.maskLow64IfNeeded(ins, res, dst.is64Bit)
	l.writeVec(ins, dst.reg, res)
	return true
}

func (l *lifter) liftNEONExt(ins instruction, a []arm64asm.Arg) bool {
	if len(a) != 4 {
		return false
	}
	dst, okD := parseNeonArg(a[0])
	s1, ok1 := parseNeonArg(a[1])
	s2, ok2 := parseNeonArg(a[2])
	imm, okI := immediateValue(a[3])
	if !okD || !ok1 || !ok2 || !okI || dst.isScalar || dst.is64Bit {
		return false
	}
	// ARM64 EXT Vd.16b, Vn.16b, Vm.16b, #imm concatenates (Vm : Vn) >> (imm*8),
	// matching vec.palignr(Vm, Vn, imm).
	vn := l.readVec(ins, s1.reg)
	vm := l.readVec(ins, s2.reg)
	c := l.constant(ins.address, imm&0xff, 32)
	res := l.emitVecOp(ins, "vec.palignr", 128, vm, vn, c)
	l.writeVec(ins, dst.reg, res)
	return true
}

func (l *lifter) liftNEONAddv(ins instruction, a []arm64asm.Arg) bool {
	if len(a) != 2 {
		return false
	}
	dst, okD := parseNeonArg(a[0])
	src, okS := parseNeonArg(a[1])
	if !okD || !okS || !dst.isScalar || src.isScalar {
		return false
	}
	sym := selectLaneSym(src.laneBits, "vec.addv.i8", "vec.addv.i16", "vec.addv.i32", "")
	if sym == "" {
		return false
	}
	sv := l.readVec(ins, src.reg)
	if src.is64Bit {
		sv = l.maskLow64IfNeeded(ins, sv, true)
	}
	sum := l.emitVecOp(ins, sym, 32, sv)
	vec := l.emitVecOp(ins, "vec.from_u32", 128, sum)
	l.writeVec(ins, dst.reg, vec)
	return true
}

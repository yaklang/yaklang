package arm

import (
	"fmt"
	"math"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

type vfpOp uint8

const (
	vfpNone vfpOp = iota
	vfpAdd
	vfpSub
	vfpMul
	vfpNMul
	vfpDiv
	vfpMLA
	vfpMLS
	vfpNMLA
	vfpNMLS
	vfpFMA
	vfpFMS
	vfpFNMA
	vfpFNMS
	vfpMovReg
	vfpMovImm
	vfpAbs
	vfpNeg
	vfpSqrt
	vfpCmp
	vfpCmpZero
	vfpCvtFP
	vfpCvtFromSI
	vfpCvtFromUI
	vfpCvtToSI
	vfpCvtToUI
	vfpMovToSingle
	vfpMovFromSingle
	vfpMovToDouble
	vfpMovFromDouble
	vfpMovToSinglePair
	vfpMovFromSinglePair
	vfpVMRS
	vfpVMSR
	vfpLoad
	vfpStore
	vfpPush
	vfpPop
	vfpLDM
	vfpSTM
)

type thumbVFP struct {
	op    vfpOp
	cond  string
	bits  uint16 // 32 (f32 / sN) or 64 (f64 / dN)
	vd    uint8
	vn    uint8
	vm    uint8
	rt    uint8
	rt2   uint8
	rn    uint8
	count uint8  // register count for vpush/vpop/vldm/vstm
	imm   int64  // byte offset for vldr/vstr
	fimm  uint64 // raw IEEE-754 bits for vmov immediate
	fbits uint8  // fractional bits for fixed-point vcvt
	wb    bool   // writeback for vldm/vstm
	dec   bool   // decrement-before (vstmdb/vldmdb)
	exc   bool   // vcmpe (signaling compare)
}

func vfpRegName(bits uint16, idx uint8) string {
	if bits == 64 {
		return fmt.Sprintf("d%d", idx)
	}
	return fmt.Sprintf("s%d", idx)
}

func vfpPrecisionSuffix(bits uint16) string {
	if bits == 64 {
		return "f64"
	}
	return "f32"
}

func vfpExpandImm(imm8 uint8, bits uint16) uint64 {
	sign := uint64((imm8 >> 7) & 1)
	b6 := uint64((imm8 >> 6) & 1)
	rest := uint64(imm8 & 0x3f)
	if bits == 32 {
		// Match ARM VFPExpandImm(32): sign:not(b6):Replicate(b6,5):imm8[5:4]:imm8[3:0]:Zeros(19)
		notB6 := uint64(1 - b6)
		rep := uint64(0)
		if b6 == 1 {
			rep = 0x1f
		}
		fullExp := (notB6 << 7) | (rep << 2) | (rest >> 4)
		frac := (rest & 0xf) << 19
		return (sign << 31) | (fullExp << 23) | frac
	}
	notB6 := uint64(1 - b6)
	rep := uint64(0)
	if b6 == 1 {
		rep = 0xff
	}
	fullExp := (notB6 << 10) | (rep << 2) | (rest >> 4)
	frac := (rest & 0xf) << 48
	return (sign << 63) | (fullExp << 52) | frac
}

func formatVFPLoadStoreText(v *thumbVFP) string {
	base := registerText(uint32(v.rn))
	reg := vfpRegName(v.bits, v.vd)
	if v.op == vfpLoad {
		return fmt.Sprintf("vldr %s, [%s, #%d]", reg, base, v.imm)
	}
	return fmt.Sprintf("vstr %s, [%s, #%d]", reg, base, v.imm)
}

func formatVFPRegList(bits uint16, start, count uint8) string {
	if count == 0 {
		return "{}"
	}
	if count == 1 {
		return "{" + vfpRegName(bits, start) + "}"
	}
	return fmt.Sprintf("{%s-%s}", vfpRegName(bits, start), vfpRegName(bits, start+count-1))
}

func decodeThumbVFP(first, second uint16) (thumbInstruction, bool) {
	cp := (second >> 8) & 0xf
	if cp != 10 && cp != 11 {
		return thumbInstruction{}, false
	}
	sz := (second >> 8) & 1
	bits := uint16(32)
	if sz == 1 {
		bits = 64
	}

	// Extension register load/store (first & 0xfe00 == 0xec00)
	if first&0xfe00 == 0xec00 {
		// 64-bit transfer between two ARM core registers and D or pair of S registers.
		if first&0xffe0 == 0xec40 || first&0xffe0 == 0xec50 {
			toCore := first&0x0010 != 0
			rt := uint8((second >> 12) & 0xf)
			rt2 := uint8(first & 0xf)
			m := uint8((second >> 5) & 1)
			vm := uint8(second & 0xf)
			if sz == 1 {
				dm := (m << 4) | vm
				op := vfpMovToDouble
				text := fmt.Sprintf("vmov d%d, %s, %s", dm, registerText(uint32(rt)), registerText(uint32(rt2)))
				if toCore {
					op = vfpMovFromDouble
					text = fmt.Sprintf("vmov %s, %s, d%d", registerText(uint32(rt)), registerText(uint32(rt2)), dm)
				}
				return thumbInstruction{text: text, vfp: &thumbVFP{op: op, bits: 64, vd: dm, rt: rt, rt2: rt2}}, true
			}
			sm := (vm << 1) | m
			op := vfpMovToSinglePair
			text := fmt.Sprintf("vmov s%d, s%d, %s, %s", sm, sm+1, registerText(uint32(rt)), registerText(uint32(rt2)))
			if toCore {
				op = vfpMovFromSinglePair
				text = fmt.Sprintf("vmov %s, %s, s%d, s%d", registerText(uint32(rt)), registerText(uint32(rt2)), sm, sm+1)
			}
			return thumbInstruction{text: text, vfp: &thumbVFP{op: op, bits: 32, vd: sm, rt: rt, rt2: rt2}}, true
		}

		p := first&0x0100 != 0
		u := first&0x0080 != 0
		d := uint8((first >> 6) & 1)
		w := first&0x0020 != 0
		l := first&0x0010 != 0
		rn := uint8(first & 0xf)
		vdField := uint8((second >> 12) & 0xf)
		imm8 := second & 0xff

		var vd uint8
		if sz == 1 {
			vd = (d << 4) | vdField
		} else {
			vd = (vdField << 1) | d
		}

		// VLDR / VSTR: P=1, W=0
		if p && !w {
			off := int64(imm8) * 4
			if !u {
				off = -off
			}
			op := vfpStore
			if l {
				op = vfpLoad
			}
			v := &thumbVFP{op: op, bits: bits, vd: vd, rn: rn, imm: off}
			return thumbInstruction{text: formatVFPLoadStoreText(v), vfp: v}, true
		}

		// VPUSH / VPOP / VLDM / VSTM
		count := uint8(imm8)
		if sz == 1 {
			count = uint8(imm8 / 2)
		}
		if count == 0 {
			return thumbInstruction{}, false
		}
		listText := formatVFPRegList(bits, vd, count)
		if rn == 13 && w && p && !u && !l {
			return thumbInstruction{
				text: "vpush " + listText,
				vfp:  &thumbVFP{op: vfpPush, bits: bits, vd: vd, rn: rn, count: count, wb: true, dec: true},
			}, true
		}
		if rn == 13 && w && !p && u && l {
			return thumbInstruction{
				text: "vpop " + listText,
				vfp:  &thumbVFP{op: vfpPop, bits: bits, vd: vd, rn: rn, count: count, wb: true},
			}, true
		}
		if p && !u && w {
			op := vfpSTM
			mn := "vstmdb"
			if l {
				op = vfpLDM
				mn = "vldmdb"
			}
			return thumbInstruction{
				text: fmt.Sprintf("%s %s!, %s", mn, registerText(uint32(rn)), listText),
				vfp:  &thumbVFP{op: op, bits: bits, vd: vd, rn: rn, count: count, wb: true, dec: true},
			}, true
		}
		if !p && u {
			op := vfpSTM
			mn := "vstmia"
			if l {
				op = vfpLDM
				mn = "vldmia"
			}
			bang := ""
			if w {
				bang = "!"
			}
			return thumbInstruction{
				text: fmt.Sprintf("%s %s%s, %s", mn, registerText(uint32(rn)), bang, listText),
				vfp:  &thumbVFP{op: op, bits: bits, vd: vd, rn: rn, count: count, wb: w},
			}, true
		}
		return thumbInstruction{}, false
	}

	if first&0xff00 != 0xee00 {
		return thumbInstruction{}, false
	}

	// Core <-> VFP scalar / FPSCR transfers (second & 0x0010 != 0)
	if second&0x0010 != 0 {
		if cp == 10 && first == 0xeef1 && second&0x0fff == 0x0a10 {
			rt := uint8((second >> 12) & 0xf)
			if rt == 15 {
				return thumbInstruction{text: "vmrs apsr_nzcv, fpscr", vfp: &thumbVFP{op: vfpVMRS, rt: rt}}, true
			}
			return thumbInstruction{text: fmt.Sprintf("vmrs %s, fpscr", registerText(uint32(rt))), vfp: &thumbVFP{op: vfpVMRS, rt: rt}}, true
		}
		if cp == 10 && first == 0xeee1 && second&0x0fff == 0x0a10 {
			rt := uint8((second >> 12) & 0xf)
			return thumbInstruction{text: fmt.Sprintf("vmsr fpscr, %s", registerText(uint32(rt))), vfp: &thumbVFP{op: vfpVMSR, rt: rt}}, true
		}
		if cp == 10 && (first&0xffe0 == 0xee00 || first&0xffe0 == 0xee10) && second&0x0f7f == 0x0a10 {
			toCore := first&0x0010 != 0
			n := uint8((second >> 7) & 1)
			vn := uint8(first & 0xf)
			sn := (vn << 1) | n
			rt := uint8((second >> 12) & 0xf)
			if toCore {
				return thumbInstruction{
					text: fmt.Sprintf("vmov %s, s%d", registerText(uint32(rt)), sn),
					vfp:  &thumbVFP{op: vfpMovFromSingle, bits: 32, vn: sn, rt: rt},
				}, true
			}
			return thumbInstruction{
				text: fmt.Sprintf("vmov s%d, %s", sn, registerText(uint32(rt))),
				vfp:  &thumbVFP{op: vfpMovToSingle, bits: 32, vd: sn, rt: rt},
			}, true
		}
		return thumbInstruction{}, false
	}

	// VFP data-processing instructions (second & 0x0e10 == 0x0a00)
	d := uint8((first >> 6) & 1)
	opc1 := ((first >> 4) & 0x8) | ((first >> 4) & 0x3)
	vnField := uint8(first & 0xf)
	vdField := uint8((second >> 12) & 0xf)
	n := uint8((second >> 7) & 1)
	opBit := (second >> 6) & 1
	m := uint8((second >> 5) & 1)
	vmField := uint8(second & 0xf)

	var vd, vn, vm uint8
	if sz == 1 {
		vd = (d << 4) | vdField
		vn = (n << 4) | vnField
		vm = (m << 4) | vmField
	} else {
		vd = (vdField << 1) | d
		vn = (vnField << 1) | n
		vm = (vmField << 1) | m
	}
	sfx := vfpPrecisionSuffix(bits)
	rdText := vfpRegName(bits, vd)
	rnText := vfpRegName(bits, vn)
	rmText := vfpRegName(bits, vm)

	switch opc1 {
	case 0x0:
		if opBit == 0 {
			return thumbInstruction{text: fmt.Sprintf("vmla.%s %s, %s, %s", sfx, rdText, rnText, rmText), vfp: &thumbVFP{op: vfpMLA, bits: bits, vd: vd, vn: vn, vm: vm}}, true
		}
		return thumbInstruction{text: fmt.Sprintf("vmls.%s %s, %s, %s", sfx, rdText, rnText, rmText), vfp: &thumbVFP{op: vfpMLS, bits: bits, vd: vd, vn: vn, vm: vm}}, true
	case 0x1:
		if opBit == 0 {
			return thumbInstruction{text: fmt.Sprintf("vnmls.%s %s, %s, %s", sfx, rdText, rnText, rmText), vfp: &thumbVFP{op: vfpNMLS, bits: bits, vd: vd, vn: vn, vm: vm}}, true
		}
		return thumbInstruction{text: fmt.Sprintf("vnmla.%s %s, %s, %s", sfx, rdText, rnText, rmText), vfp: &thumbVFP{op: vfpNMLA, bits: bits, vd: vd, vn: vn, vm: vm}}, true
	case 0x2:
		if opBit == 0 {
			return thumbInstruction{text: fmt.Sprintf("vmul.%s %s, %s, %s", sfx, rdText, rnText, rmText), vfp: &thumbVFP{op: vfpMul, bits: bits, vd: vd, vn: vn, vm: vm}}, true
		}
		return thumbInstruction{text: fmt.Sprintf("vnmul.%s %s, %s, %s", sfx, rdText, rnText, rmText), vfp: &thumbVFP{op: vfpNMul, bits: bits, vd: vd, vn: vn, vm: vm}}, true
	case 0x3:
		if opBit == 0 {
			return thumbInstruction{text: fmt.Sprintf("vadd.%s %s, %s, %s", sfx, rdText, rnText, rmText), vfp: &thumbVFP{op: vfpAdd, bits: bits, vd: vd, vn: vn, vm: vm}}, true
		}
		return thumbInstruction{text: fmt.Sprintf("vsub.%s %s, %s, %s", sfx, rdText, rnText, rmText), vfp: &thumbVFP{op: vfpSub, bits: bits, vd: vd, vn: vn, vm: vm}}, true
	case 0x8:
		if opBit == 0 {
			return thumbInstruction{text: fmt.Sprintf("vdiv.%s %s, %s, %s", sfx, rdText, rnText, rmText), vfp: &thumbVFP{op: vfpDiv, bits: bits, vd: vd, vn: vn, vm: vm}}, true
		}
	case 0x9:
		if opBit == 0 {
			return thumbInstruction{text: fmt.Sprintf("vfnms.%s %s, %s, %s", sfx, rdText, rnText, rmText), vfp: &thumbVFP{op: vfpFNMS, bits: bits, vd: vd, vn: vn, vm: vm}}, true
		}
		return thumbInstruction{text: fmt.Sprintf("vfnma.%s %s, %s, %s", sfx, rdText, rnText, rmText), vfp: &thumbVFP{op: vfpFNMA, bits: bits, vd: vd, vn: vn, vm: vm}}, true
	case 0xa:
		if opBit == 0 {
			return thumbInstruction{text: fmt.Sprintf("vfma.%s %s, %s, %s", sfx, rdText, rnText, rmText), vfp: &thumbVFP{op: vfpFMA, bits: bits, vd: vd, vn: vn, vm: vm}}, true
		}
		return thumbInstruction{text: fmt.Sprintf("vfms.%s %s, %s, %s", sfx, rdText, rnText, rmText), vfp: &thumbVFP{op: vfpFMS, bits: bits, vd: vd, vn: vn, vm: vm}}, true
	case 0xb:
		if opBit == 0 {
			imm8 := uint8(((first & 0xf) << 4) | (second & 0xf))
			raw := vfpExpandImm(imm8, bits)
			var val float64
			if bits == 32 {
				val = float64(math.Float32frombits(uint32(raw)))
			} else {
				val = math.Float64frombits(raw)
			}
			return thumbInstruction{
				text: fmt.Sprintf("vmov.%s %s, #%g", sfx, rdText, val),
				vfp:  &thumbVFP{op: vfpMovImm, bits: bits, vd: vd, fimm: raw},
			}, true
		}
		opc2 := first & 0xf
		switch opc2 {
		case 0x0:
			if n == 0 {
				return thumbInstruction{text: fmt.Sprintf("vmov.%s %s, %s", sfx, rdText, rmText), vfp: &thumbVFP{op: vfpMovReg, bits: bits, vd: vd, vm: vm}}, true
			}
			return thumbInstruction{text: fmt.Sprintf("vabs.%s %s, %s", sfx, rdText, rmText), vfp: &thumbVFP{op: vfpAbs, bits: bits, vd: vd, vm: vm}}, true
		case 0x1:
			if n == 0 {
				return thumbInstruction{text: fmt.Sprintf("vneg.%s %s, %s", sfx, rdText, rmText), vfp: &thumbVFP{op: vfpNeg, bits: bits, vd: vd, vm: vm}}, true
			}
			return thumbInstruction{text: fmt.Sprintf("vsqrt.%s %s, %s", sfx, rdText, rmText), vfp: &thumbVFP{op: vfpSqrt, bits: bits, vd: vd, vm: vm}}, true
		case 0x4:
			mn := "vcmp"
			if n == 1 {
				mn = "vcmpe"
			}
			return thumbInstruction{text: fmt.Sprintf("%s.%s %s, %s", mn, sfx, rdText, rmText), vfp: &thumbVFP{op: vfpCmp, bits: bits, vd: vd, vm: vm, exc: n == 1}}, true
		case 0x5:
			mn := "vcmp"
			if n == 1 {
				mn = "vcmpe"
			}
			return thumbInstruction{text: fmt.Sprintf("%s.%s %s, #0.0", mn, sfx, rdText), vfp: &thumbVFP{op: vfpCmpZero, bits: bits, vd: vd, exc: n == 1}}, true
		case 0x7:
			// Precision conversion: sz=0 -> f32->f64, sz=1 -> f64->f32
			dstBits := uint16(64)
			srcBits := uint16(32)
			dstIdx := (d << 4) | vdField
			srcIdx := (vmField << 1) | m
			if sz == 1 {
				dstBits = 32
				srcBits = 64
				dstIdx = (vdField << 1) | d
				srcIdx = (m << 4) | vmField
			}
			return thumbInstruction{
				text: fmt.Sprintf("vcvt.%s.%s %s, %s", vfpPrecisionSuffix(dstBits), vfpPrecisionSuffix(srcBits), vfpRegName(dstBits, dstIdx), vfpRegName(srcBits, srcIdx)),
				vfp:  &thumbVFP{op: vfpCvtFP, bits: dstBits, vd: dstIdx, vm: srcIdx},
			}, true
		case 0x8:
			// VCVT.F32/F64.<S32|U32>
			srcS := (vmField << 1) | m
			op := vfpCvtFromUI
			srcType := "u32"
			if n == 1 {
				op = vfpCvtFromSI
				srcType = "s32"
			}
			return thumbInstruction{
				text: fmt.Sprintf("vcvt.%s.%s %s, s%d", sfx, srcType, rdText, srcS),
				vfp:  &thumbVFP{op: op, bits: bits, vd: vd, vm: srcS},
			}, true
		case 0xa, 0xb:
			// Fixed-point VCVT.F32/F64.<S16|S32|U16|U32> Vd, Vd, #fbits
			signed := opc2 == 0xa
			sx := n == 1
			totalBits := uint8(16)
			if sx {
				totalBits = 32
			}
			imm5 := ((vmField << 1) | m)
			if imm5 >= totalBits {
				return thumbInstruction{}, false
			}
			fbits := totalBits - imm5
			op := vfpCvtFromUI
			srcType := "u32"
			if signed {
				op = vfpCvtFromSI
				srcType = "s32"
			}
			if !sx {
				if signed {
					srcType = "s16"
				} else {
					srcType = "u16"
				}
			}
			return thumbInstruction{
				text: fmt.Sprintf("vcvt.%s.%s %s, %s, #%d", sfx, srcType, rdText, rdText, fbits),
				vfp:  &thumbVFP{op: op, bits: bits, vd: vd, vm: vd, fbits: fbits},
			}, true
		case 0xc, 0xd:
			// VCVT[R].<U32|S32>.F32/F64 Sd, Vm
			dstS := (vdField << 1) | d
			op := vfpCvtToUI
			dstType := "u32"
			if opc2 == 0xd {
				op = vfpCvtToSI
				dstType = "s32"
			}
			mn := "vcvtr"
			if n == 1 {
				mn = "vcvt"
			}
			return thumbInstruction{
				text: fmt.Sprintf("%s.%s.%s s%d, %s", mn, dstType, sfx, dstS, rmText),
				vfp:  &thumbVFP{op: op, bits: bits, vd: dstS, vm: vm},
			}, true
		case 0xe, 0xf:
			// Fixed-point VCVT.<S16|S32|U16|U32>.F32/F64 Vd, Vd, #fbits
			signed := opc2 == 0xe
			sx := n == 1
			totalBits := uint8(16)
			if sx {
				totalBits = 32
			}
			imm5 := ((vmField << 1) | m)
			if imm5 >= totalBits {
				return thumbInstruction{}, false
			}
			fbits := totalBits - imm5
			op := vfpCvtToUI
			dstType := "u32"
			if signed {
				op = vfpCvtToSI
				dstType = "s32"
			}
			if !sx {
				if signed {
					dstType = "s16"
				} else {
					dstType = "u16"
				}
			}
			return thumbInstruction{
				text: fmt.Sprintf("vcvt.%s.%s %s, %s, #%d", dstType, sfx, rdText, rdText, fbits),
				vfp:  &thumbVFP{op: op, bits: bits, vd: vd, vm: vd, fbits: fbits},
			}, true
		}
	}
	return thumbInstruction{}, false
}

func (l *lifter) readFloatReg(address uint64, name string, bits uint16) core.ValueID {
	res := l.newValue(core.TypeFloat, bits)
	l.emit(core.OpReadRegister, []core.Operand{{
		Kind: core.OperandRegister,
		Name: name,
		Type: res.Type,
	}}, []core.Value{res}, nil, core.EffectReadRegister, address)
	return res.ID
}

func (l *lifter) writeFloatReg(address uint64, name string, bits uint16, value core.ValueID) {
	l.emit(core.OpWriteRegister, []core.Operand{{
		Kind: core.OperandRegister,
		Name: name,
		Type: core.ValueType{Kind: core.TypeFloat, Bits: bits},
	}, l.value(value)}, nil, nil, core.EffectWriteRegister, address)
}

func (l *lifter) floatConst(address uint64, rawBits uint64, bits uint16) core.ValueID {
	res := l.newValue(core.TypeFloat, bits)
	l.emit(core.OpConstant, []core.Operand{{
		Kind:    core.OperandConstant,
		Type:    res.Type,
		Literal: literal(rawBits, bits),
	}}, []core.Value{res}, nil, core.EffectNone, address)
	return res.ID
}

func (l *lifter) floatValConst(address uint64, val float64, bits uint16) core.ValueID {
	if bits == 32 {
		return l.floatConst(address, uint64(math.Float32bits(float32(val))), 32)
	}
	return l.floatConst(address, math.Float64bits(val), 64)
}

func (l *lifter) floatOp(ins instruction, kind core.Opcode, operands []core.Operand, bits uint16) core.ValueID {
	res := l.newValue(core.TypeFloat, bits)
	l.emit(kind, operands, []core.Value{res}, nil, core.EffectNone, ins.address)
	return res.ID
}

func (l *lifter) liftVFP(ins instruction) {
	v := ins.vfp
	bits := v.bits
	switch v.op {
	case vfpAdd, vfpSub, vfpMul, vfpNMul, vfpDiv:
		left := l.readFloatReg(ins.address, vfpRegName(bits, v.vn), bits)
		right := l.readFloatReg(ins.address, vfpRegName(bits, v.vm), bits)
		kind := core.OpAdd
		switch v.op {
		case vfpSub:
			kind = core.OpSub
		case vfpMul, vfpNMul:
			kind = core.OpMul
		case vfpDiv:
			kind = core.OpSDiv
		}
		res := l.floatOp(ins, kind, []core.Operand{l.value(left), l.value(right)}, bits)
		if v.op == vfpNMul {
			signMask := l.floatConst(ins.address, uint64(1)<<(bits-1), bits)
			res = l.floatOp(ins, core.OpXor, []core.Operand{l.value(res), l.value(signMask)}, bits)
		}
		l.writeFloatReg(ins.address, vfpRegName(bits, v.vd), bits, res)
	case vfpMLA, vfpMLS, vfpNMLA, vfpNMLS, vfpFMA, vfpFMS, vfpFNMA, vfpFNMS:
		acc := l.readFloatReg(ins.address, vfpRegName(bits, v.vd), bits)
		left := l.readFloatReg(ins.address, vfpRegName(bits, v.vn), bits)
		right := l.readFloatReg(ins.address, vfpRegName(bits, v.vm), bits)
		prod := l.floatOp(ins, core.OpMul, []core.Operand{l.value(left), l.value(right)}, bits)
		var res core.ValueID
		switch v.op {
		case vfpMLA, vfpFMA:
			res = l.floatOp(ins, core.OpAdd, []core.Operand{l.value(acc), l.value(prod)}, bits)
		case vfpMLS, vfpFMS:
			res = l.floatOp(ins, core.OpSub, []core.Operand{l.value(acc), l.value(prod)}, bits)
		case vfpNMLS, vfpFNMS:
			res = l.floatOp(ins, core.OpSub, []core.Operand{l.value(prod), l.value(acc)}, bits)
		case vfpNMLA, vfpFNMA:
			sum := l.floatOp(ins, core.OpAdd, []core.Operand{l.value(acc), l.value(prod)}, bits)
			signMask := l.floatConst(ins.address, uint64(1)<<(bits-1), bits)
			res = l.floatOp(ins, core.OpXor, []core.Operand{l.value(sum), l.value(signMask)}, bits)
		}
		l.writeFloatReg(ins.address, vfpRegName(bits, v.vd), bits, res)
	case vfpMovReg:
		src := l.readFloatReg(ins.address, vfpRegName(bits, v.vm), bits)
		l.writeFloatReg(ins.address, vfpRegName(bits, v.vd), bits, src)
	case vfpMovImm:
		l.writeFloatReg(ins.address, vfpRegName(bits, v.vd), bits, l.floatConst(ins.address, v.fimm, bits))
	case vfpAbs, vfpNeg:
		src := l.readFloatReg(ins.address, vfpRegName(bits, v.vm), bits)
		kind := core.OpXor
		mask := uint64(1) << (bits - 1)
		if v.op == vfpAbs {
			kind = core.OpAnd
			mask = (uint64(1) << (bits - 1)) - 1
		}
		maskVal := l.floatConst(ins.address, mask, bits)
		res := l.floatOp(ins, kind, []core.Operand{l.value(src), l.value(maskVal)}, bits)
		l.writeFloatReg(ins.address, vfpRegName(bits, v.vd), bits, res)
	case vfpSqrt:
		src := l.readFloatReg(ins.address, vfpRegName(bits, v.vm), bits)
		res := l.floatOp(ins, core.OpIntrinsic, []core.Operand{symbolOperand("fp.sqrt"), l.value(src)}, bits)
		l.writeFloatReg(ins.address, vfpRegName(bits, v.vd), bits, res)
	case vfpCmp, vfpCmpZero:
		left := l.readFloatReg(ins.address, vfpRegName(bits, v.vd), bits)
		var right core.ValueID
		if v.op == vfpCmpZero {
			right = l.floatConst(ins.address, 0, bits)
		} else {
			right = l.readFloatReg(ins.address, vfpRegName(bits, v.vm), bits)
		}
		// ARMv7 VFP VCMP sets identical NZCV semantics to ARM64 FCMP; store in fpscr
		// so a following `vmrs apsr_nzcv, fpscr` forwards the comparison to cpsr.
		flags := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("flags.arm64_fcmp"), l.value(left), l.value(right),
		}, 32, core.EffectWriteRegister)
		l.writeRegister(ins.address, "fpscr", 32, flags)
	case vfpVMRS:
		fpscr := l.readRegister(ins.address, "fpscr", 32)
		if v.rt == 15 {
			l.writeRegister(ins.address, "cpsr", 32, fpscr)
		} else {
			l.writeRegister(ins.address, registerText(uint32(v.rt)), 32, fpscr)
		}
	case vfpVMSR:
		val := l.readRegister(ins.address, registerText(uint32(v.rt)), 32)
		l.writeRegister(ins.address, "fpscr", 32, val)
	case vfpCvtFP:
		srcBits := uint16(32)
		if bits == 32 {
			srcBits = 64
		}
		src := l.readFloatReg(ins.address, vfpRegName(srcBits, v.vm), srcBits)
		res := l.newValue(core.TypeFloat, bits)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.cvt"), l.value(src)}, []core.Value{res}, nil, core.EffectNone, ins.address)
		l.writeFloatReg(ins.address, vfpRegName(bits, v.vd), bits, res.ID)
	case vfpCvtFromSI, vfpCvtFromUI:
		var srcBits core.Value
		if v.fbits > 0 {
			// Fixed-point VCVT uses Vd as both source and destination register.
			srcFP := l.readFloatReg(ins.address, vfpRegName(bits, v.vm), bits)
			rawBits := l.newValue(core.TypeInteger, bits)
			l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.to_bits"), l.value(srcFP)}, []core.Value{rawBits}, nil, core.EffectNone, ins.address)
			if bits == 64 {
				srcBits = l.newValue(core.TypeInteger, 32)
				l.emit(core.OpTruncate, []core.Operand{l.value(rawBits.ID)}, []core.Value{srcBits}, nil, core.EffectNone, ins.address)
			} else {
				srcBits = rawBits
			}
		} else {
			// Standard VCVT.{F32,F64}.{S32,U32} always reads a 32-bit Sm register.
			srcFP := l.readFloatReg(ins.address, fmt.Sprintf("s%d", v.vm), 32)
			srcBits = l.newValue(core.TypeInteger, 32)
			l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.to_bits"), l.value(srcFP)}, []core.Value{srcBits}, nil, core.EffectNone, ins.address)
		}
		intrin := "fp.cvt.from_ui"
		if v.op == vfpCvtFromSI {
			intrin = "fp.cvt.from_si"
		}
		res := l.newValue(core.TypeFloat, bits)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(intrin), l.value(srcBits.ID)}, []core.Value{res}, nil, core.EffectNone, ins.address)
		out := res.ID
		if v.fbits > 0 {
			scale := l.floatValConst(ins.address, math.Ldexp(1.0, -int(v.fbits)), bits)
			out = l.floatOp(ins, core.OpMul, []core.Operand{l.value(out), l.value(scale)}, bits)
		}
		l.writeFloatReg(ins.address, vfpRegName(bits, v.vd), bits, out)
	case vfpCvtToSI, vfpCvtToUI:
		src := l.readFloatReg(ins.address, vfpRegName(bits, v.vm), bits)
		if v.fbits > 0 {
			scale := l.floatValConst(ins.address, math.Ldexp(1.0, int(v.fbits)), bits)
			src = l.floatOp(ins, core.OpMul, []core.Operand{l.value(src), l.value(scale)}, bits)
		}
		intrin := "fp.cvt.ui"
		if v.op == vfpCvtToSI {
			intrin = "fp.cvt.si"
		}
		intVal := l.newValue(core.TypeInteger, 32)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(intrin), l.value(src)}, []core.Value{intVal}, nil, core.EffectNone, ins.address)
		if v.fbits > 0 && bits == 64 {
			extKind := core.OpZeroExtend
			if v.op == vfpCvtToSI {
				extKind = core.OpSignExtend
			}
			extVal := l.operation(ins, extKind, []core.Operand{l.value(intVal.ID)}, 64, core.EffectNone)
			fpRes := l.newValue(core.TypeFloat, 64)
			l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.from_bits"), l.value(extVal)}, []core.Value{fpRes}, nil, core.EffectNone, ins.address)
			l.writeFloatReg(ins.address, vfpRegName(64, v.vd), 64, fpRes.ID)
		} else {
			fpRes := l.newValue(core.TypeFloat, 32)
			l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.from_bits"), l.value(intVal.ID)}, []core.Value{fpRes}, nil, core.EffectNone, ins.address)
			l.writeFloatReg(ins.address, fmt.Sprintf("s%d", v.vd), 32, fpRes.ID)
		}
	case vfpMovToSingle:
		src := l.readRegister(ins.address, registerText(uint32(v.rt)), 32)
		res := l.newValue(core.TypeFloat, 32)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.from_bits"), l.value(src)}, []core.Value{res}, nil, core.EffectNone, ins.address)
		l.writeFloatReg(ins.address, fmt.Sprintf("s%d", v.vd), 32, res.ID)
	case vfpMovFromSingle:
		src := l.readFloatReg(ins.address, fmt.Sprintf("s%d", v.vn), 32)
		res := l.newValue(core.TypeInteger, 32)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.to_bits"), l.value(src)}, []core.Value{res}, nil, core.EffectNone, ins.address)
		l.writeRegister(ins.address, registerText(uint32(v.rt)), 32, res.ID)
	case vfpMovToDouble:
		lo := l.readRegister(ins.address, registerText(uint32(v.rt)), 32)
		hi := l.readRegister(ins.address, registerText(uint32(v.rt2)), 32)
		lo64 := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(lo)}, 64, core.EffectNone)
		hi64 := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(hi)}, 64, core.EffectNone)
		shifted := l.operation(ins, core.OpShl, []core.Operand{l.value(hi64), l.value(l.constant(ins.address, 32, 64))}, 64, core.EffectNone)
		combined := l.operation(ins, core.OpOr, []core.Operand{l.value(lo64), l.value(shifted)}, 64, core.EffectNone)
		res := l.newValue(core.TypeFloat, 64)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.from_bits"), l.value(combined)}, []core.Value{res}, nil, core.EffectNone, ins.address)
		l.writeFloatReg(ins.address, fmt.Sprintf("d%d", v.vd), 64, res.ID)
	case vfpMovFromDouble:
		src := l.readFloatReg(ins.address, fmt.Sprintf("d%d", v.vd), 64)
		bits64 := l.newValue(core.TypeInteger, 64)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.to_bits"), l.value(src)}, []core.Value{bits64}, nil, core.EffectNone, ins.address)
		lo := l.operation(ins, core.OpTruncate, []core.Operand{l.value(bits64.ID)}, 32, core.EffectNone)
		hiSh := l.operation(ins, core.OpLShr, []core.Operand{l.value(bits64.ID), l.value(l.constant(ins.address, 32, 64))}, 64, core.EffectNone)
		hi := l.operation(ins, core.OpTruncate, []core.Operand{l.value(hiSh)}, 32, core.EffectNone)
		l.writeRegister(ins.address, registerText(uint32(v.rt)), 32, lo)
		l.writeRegister(ins.address, registerText(uint32(v.rt2)), 32, hi)
	case vfpMovToSinglePair:
		lo := l.readRegister(ins.address, registerText(uint32(v.rt)), 32)
		hi := l.readRegister(ins.address, registerText(uint32(v.rt2)), 32)
		rLo := l.newValue(core.TypeFloat, 32)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.from_bits"), l.value(lo)}, []core.Value{rLo}, nil, core.EffectNone, ins.address)
		rHi := l.newValue(core.TypeFloat, 32)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.from_bits"), l.value(hi)}, []core.Value{rHi}, nil, core.EffectNone, ins.address)
		l.writeFloatReg(ins.address, fmt.Sprintf("s%d", v.vd), 32, rLo.ID)
		l.writeFloatReg(ins.address, fmt.Sprintf("s%d", v.vd+1), 32, rHi.ID)
	case vfpMovFromSinglePair:
		sLo := l.readFloatReg(ins.address, fmt.Sprintf("s%d", v.vd), 32)
		sHi := l.readFloatReg(ins.address, fmt.Sprintf("s%d", v.vd+1), 32)
		rLo := l.newValue(core.TypeInteger, 32)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.to_bits"), l.value(sLo)}, []core.Value{rLo}, nil, core.EffectNone, ins.address)
		rHi := l.newValue(core.TypeInteger, 32)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.to_bits"), l.value(sHi)}, []core.Value{rHi}, nil, core.EffectNone, ins.address)
		l.writeRegister(ins.address, registerText(uint32(v.rt)), 32, rLo.ID)
		l.writeRegister(ins.address, registerText(uint32(v.rt2)), 32, rHi.ID)
	case vfpLoad:
		ptr := l.addressFromBase(ins, registerText(uint32(v.rn)), v.imm)
		res := l.newValue(core.TypeFloat, bits)
		l.emit(core.OpLoad, []core.Operand{l.value(ptr)}, []core.Value{res}, nil, core.EffectReadMemory, ins.address)
		l.writeFloatReg(ins.address, vfpRegName(bits, v.vd), bits, res.ID)
	case vfpStore:
		ptr := l.addressFromBase(ins, registerText(uint32(v.rn)), v.imm)
		val := l.readFloatReg(ins.address, vfpRegName(bits, v.vd), bits)
		l.storeValue(ins.address, ptr, val)
	case vfpPush, vfpSTM:
		elemSize := uint64(bits / 8)
		total := elemSize * uint64(v.count)
		baseName := registerText(uint32(v.rn))
		base := l.pointerFrom(ins.address, l.readRegister(ins.address, baseName, 32))
		startAddr := base
		if v.dec {
			startAddr = l.operation(ins, core.OpSub, []core.Operand{l.value(base), l.value(l.constant(ins.address, total, 32))}, 32, core.EffectNone)
		}
		for i := uint8(0); i < v.count; i++ {
			ptr := startAddr
			if i > 0 {
				ptr = l.addAddress(ins, startAddr, l.constant(ins.address, uint64(i)*elemSize, 32))
			}
			val := l.readFloatReg(ins.address, vfpRegName(bits, v.vd+i), bits)
			l.storeValue(ins.address, ptr, val)
		}
		if v.wb {
			newBase := startAddr
			if !v.dec {
				newBase = l.addAddress(ins, base, l.constant(ins.address, total, 32))
			}
			l.writeRegister(ins.address, baseName, 32, newBase)
		}
	case vfpPop, vfpLDM:
		elemSize := uint64(bits / 8)
		total := elemSize * uint64(v.count)
		baseName := registerText(uint32(v.rn))
		base := l.pointerFrom(ins.address, l.readRegister(ins.address, baseName, 32))
		startAddr := base
		if v.dec {
			startAddr = l.operation(ins, core.OpSub, []core.Operand{l.value(base), l.value(l.constant(ins.address, total, 32))}, 32, core.EffectNone)
		}
		for i := uint8(0); i < v.count; i++ {
			ptr := startAddr
			if i > 0 {
				ptr = l.addAddress(ins, startAddr, l.constant(ins.address, uint64(i)*elemSize, 32))
			}
			res := l.newValue(core.TypeFloat, bits)
			l.emit(core.OpLoad, []core.Operand{l.value(ptr)}, []core.Value{res}, nil, core.EffectReadMemory, ins.address)
			l.writeFloatReg(ins.address, vfpRegName(bits, v.vd+i), bits, res.ID)
		}
		if v.wb {
			newBase := startAddr
			if !v.dec {
				newBase = l.addAddress(ins, base, l.constant(ins.address, total, 32))
			}
			l.writeRegister(ins.address, baseName, 32, newBase)
		}
	}
}

func formatARMBarrierOption(opt uint16) string {
	switch opt & 0xf {
	case 0x1:
		return "oshld"
	case 0x2:
		return "oshst"
	case 0x3:
		return "osh"
	case 0x5:
		return "nshld"
	case 0x6:
		return "nshst"
	case 0x7:
		return "nsh"
	case 0x9:
		return "ishld"
	case 0xa:
		return "ishst"
	case 0xb:
		return "ish"
	case 0xd:
		return "ld"
	case 0xe:
		return "st"
	case 0xf:
		return "sy"
	default:
		return fmt.Sprintf("#%d", opt&0xf)
	}
}

func thumbSystemRegName(sysm, mask uint16, rBit uint16) string {
	if sysm != 0 {
		switch sysm {
		case 0:
			return "apsr"
		case 1:
			return "iapsr"
		case 2:
			return "eapsr"
		case 3:
			return "xpsr"
		case 5:
			return "ipsr"
		case 6:
			return "epsr"
		case 7:
			return "iepsr"
		case 8:
			return "msp"
		case 9:
			return "psp"
		case 16:
			return "primask"
		case 17:
			return "basepri"
		case 18:
			return "basepri_max"
		case 19:
			return "faultmask"
		case 20:
			return "control"
		default:
			return fmt.Sprintf("sysm_0x%x", sysm)
		}
	}
	if rBit != 0 {
		return "spsr" + armPSRSuffix(mask)
	}
	if mask == 0x8 {
		return "apsr_nzcvq"
	}
	if mask == 0xc {
		return "apsr_nzcvqg"
	}
	if mask == 0x4 {
		return "apsr_g"
	}
	return "cpsr" + armPSRSuffix(mask)
}

func armPSRSuffix(mask uint16) string {
	if mask == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteByte('_')
	if mask&8 != 0 {
		sb.WriteByte('f')
	}
	if mask&4 != 0 {
		sb.WriteByte('s')
	}
	if mask&2 != 0 {
		sb.WriteByte('x')
	}
	if mask&1 != 0 {
		sb.WriteByte('c')
	}
	return sb.String()
}

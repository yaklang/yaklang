package riscv

import (
	"encoding/binary"
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

type extInst struct {
	text   string
	symbol string
	rd     int
	rs1    int
	rs2    int
	hasRD  bool
	hasRS1 bool
	hasRS2 bool
	eff    core.Effect
	isVec  bool
}

// decodeRISCVExt decodes standard extensions (RVV 1.0, Zba/Zbb/Zicond/Zawrs)
// and common vendor custom extensions (CORE-V / T-Head) rejected by
// golang.org/x/arch/riscv64/riscv64asm.
func decodeRISCVExt(window []byte) (uint32, *extInst, bool) {
	if len(window) < 4 || (window[0]&0x3) != 0x3 {
		return 0, nil, false
	}
	w := binary.LittleEndian.Uint32(window[:4])
	op := w & 0x7f
	rd := int((w >> 7) & 0x1f)
	f3 := (w >> 12) & 0x7
	rs1 := int((w >> 15) & 0x1f)
	rs2 := int((w >> 20) & 0x1f)
	f7 := (w >> 25) & 0x7f
	f6 := (w >> 26) & 0x3f

	// Zawrs: wrs.nto (0x00d00073), wrs.sto (0x01d00073).
	if w == 0x00d00073 {
		return w, &extInst{text: "wrs.nto", symbol: "riscv.wrs.nto", eff: core.EffectUnknown}, true
	}
	if w == 0x01d00073 {
		return w, &extInst{text: "wrs.sto", symbol: "riscv.wrs.sto", eff: core.EffectUnknown}, true
	}

	// Zbb rori (OP-IMM, f3=5, f7=0x30 or f6=0x18).
	if op == 0x13 && f3 == 5 && f6 == 0x18 {
		sh := (w >> 20) & 0x3f
		return w, &extInst{
			text:   fmt.Sprintf("rori x%d, x%d, %d", rd, rs1, sh),
			symbol: "riscv.rori",
			rd:     rd, rs1: rs1, hasRD: true, hasRS1: true,
		}, true
	}

	// Zicond: czero.eqz (f3=5, f7=0x07), czero.nez (f3=7, f7=0x07).
	if op == 0x33 && f7 == 0x07 && (f3 == 5 || f3 == 7) {
		mn := "czero.eqz"
		if f3 == 7 {
			mn = "czero.nez"
		}
		return w, &extInst{
			text:   fmt.Sprintf("%s x%d, x%d, x%d", mn, rd, rs1, rs2),
			symbol: "riscv." + mn,
			rd:     rd, rs1: rs1, rs2: rs2, hasRD: true, hasRS1: true, hasRS2: true,
		}, true
	}

	// RVV 1.0 OP-V (opcode 0x57).
	if op == 0x57 {
		if f3 == 7 {
			mn := "vsetvli"
			if (w >> 31) == 1 {
				if (w >> 30) == 3 {
					mn = "vsetivli"
				} else {
					mn = "vsetvl"
				}
			}
			return w, &extInst{
				text:   fmt.Sprintf("%s x%d, x%d, %d", mn, rd, rs1, (w>>20)&0x7ff),
				symbol: "riscv." + mn,
				rd:     rd, rs1: rs1, hasRD: true, hasRS1: true, eff: core.EffectReadRegister | core.EffectWriteRegister,
			}, true
		}
		mn := rvvOpName(f6, f3)
		return w, &extInst{
			text:   fmt.Sprintf("%s v%d, v%d, v%d", mn, rd, rs2, rs1),
			symbol: "riscv." + mn,
			rd:     rd, rs1: rs1, rs2: rs2, hasRD: true, hasRS1: true, hasRS2: true, isVec: true,
			eff: core.EffectReadRegister | core.EffectWriteRegister,
		}, true
	}

	// RVV 1.0 vector loads (0x07, width != 1/2/3/4) and stores (0x27, width != 1/2/3/4).
	if (op == 0x07 || op == 0x27) && (f3 == 0 || f3 == 5 || f3 == 6 || f3 == 7) {
		mn := "vle"
		eff := core.EffectReadMemory | core.EffectReadRegister | core.EffectWriteRegister
		if op == 0x27 {
			mn = "vse"
			eff = core.EffectWriteMemory | core.EffectReadRegister
		}
		return w, &extInst{
			text:   fmt.Sprintf("%s v%d, (x%d)", mn, rd, rs1),
			symbol: "riscv." + mn,
			rd:     rd, rs1: rs1, hasRD: op == 0x07, hasRS1: true, eff: eff, isVec: true,
		}, true
	}

	// CORE-V / T-Head custom-0/1/2/3 extensions (0x0b, 0x2b, 0x5b, 0x7b).
	if op == 0x0b || op == 0x2b || op == 0x5b || op == 0x7b {
		var mn string
		switch op {
		case 0x0b:
			switch {
			case f3 == 1 && (f7&0x1f) == 0x00:
				mn = "th.addsl"
			case f3 == 6:
				mn = "cv.beqimm"
			case f3 == 7:
				mn = "cv.bneimm"
			default:
				mn = "custom0"
			}
		case 0x2b:
			if f3 == 3 {
				mn = "cv.addurnr"
			} else if f3 == 2 {
				mn = "cv.subrnr"
			} else {
				mn = "cv.alu"
			}
		case 0x5b:
			if f3 == 3 {
				mn = "cv.subrn"
			} else {
				mn = "cv.mac"
			}
		case 0x7b:
			if f3 == 0 && (f7&0x1) == 0 {
				mn = "cv.add.h"
			} else if f3 == 2 {
				mn = "cv.maxu"
			} else if f3 == 4 {
				mn = "cv.slet"
			} else {
				mn = "cv.simd"
			}
		}
		return w, &extInst{
			text:   fmt.Sprintf("%s x%d, x%d, x%d", mn, rd, rs1, rs2),
			symbol: "riscv." + mn,
			rd:     rd, rs1: rs1, rs2: rs2, hasRD: mn != "cv.beqimm" && mn != "cv.bneimm", hasRS1: true, hasRS2: true,
			eff: core.EffectReadRegister | core.EffectWriteRegister,
		}, true
	}

	return 0, nil, false
}

func rvvOpName(f6, f3 uint32) string {
	_ = f3
	switch f6 {
	case 0x00:
		return "vadd"
	case 0x02:
		return "vsub"
	case 0x09:
		return "vand"
	case 0x0a:
		return "vor"
	case 0x0b:
		return "vxor"
	case 0x11:
		return "vmadc"
	case 0x12:
		return "vzext"
	case 0x18:
		return "vmseq"
	case 0x19:
		return "vmsne"
	case 0x1b:
		return "vmslt"
	case 0x1c:
		return "vmsleu"
	case 0x1d:
		return "vmsle"
	case 0x20:
		return "vsaddu"
	case 0x21:
		return "vsadd"
	case 0x25:
		return "vmul"
	case 0x2c:
		return "vnsrl"
	case 0x2d:
		return "vmacc"
	case 0x2e:
		return "vnclipu"
	case 0x2f:
		return "vnclip"
	case 0x30:
		return "vwaddu"
	case 0x31:
		return "vwadd"
	case 0x32:
		return "vwsubu"
	case 0x33:
		return "vwsub"
	default:
		return "rvv.op"
	}
}

func (l *lifter) liftExt(ins instruction) {
	ex := ins.ext
	bits := l.profile.Bits
	ops := make([]core.Operand, 0, 3)
	ops = append(ops, symbolOperand(ex.symbol))
	regPrefix := "x"
	if ex.isVec {
		regPrefix = "v"
	}
	if ex.hasRS1 {
		rName := fmt.Sprintf("%s%d", regPrefix, ex.rs1)
		if ex.rs1 == 0 && !ex.isVec {
			ops = append(ops, l.value(l.constant(ins.address, 0, bits)))
		} else {
			ops = append(ops, l.value(l.readRegister(ins.address, rName, bits)))
		}
	}
	if ex.hasRS2 {
		rName := fmt.Sprintf("%s%d", regPrefix, ex.rs2)
		if ex.rs2 == 0 && !ex.isVec {
			ops = append(ops, l.value(l.constant(ins.address, 0, bits)))
		} else {
			ops = append(ops, l.value(l.readRegister(ins.address, rName, bits)))
		}
	}
	if ex.hasRD && (ex.isVec || ex.rd != 0) {
		res := l.operation(ins, core.OpIntrinsic, ops, bits, ex.eff)
		l.writeRegister(ins.address, fmt.Sprintf("%s%d", regPrefix, ex.rd), bits, res)
		return
	}
	l.emit(core.OpIntrinsic, ops, nil, nil, ex.eff, ins.address)
}

package arm64

import (
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

type extVecInst struct {
	text   string
	symbol string
	rd     string
	rs     []string
	mem    core.Effect
	bits   uint16
}

// decodeSVESME decodes ARMv8/v9 SVE/SVE2, SME, and newer SIMD vector forms
// (such as FP8 FDOT / FAMAX / FAMIN) that golang.org/x/arch does not know.
// It is only invoked after arm64asm.Decode fails, so it never shadows any
// scalar or base NEON encoding.
func decodeSVESME(raw uint32, address uint64) (instruction, bool) {
	rd := raw & 0x1f
	rn := (raw >> 5) & 0x1f
	rm := (raw >> 16) & 0x1f
	pg := (raw >> 10) & 0x7

	// SME ZA load/store: 1110_000x_... (0xe0/0xe1)
	if raw&0xfe000000 == 0xe0000000 {
		isStore := (raw & (1 << 21)) != 0
		elem := (raw >> 22) & 0x3
		suf := [4]string{"b", "h", "w", "d"}[elem]
		mn := "ld1" + suf
		eff := core.EffectReadMemory | core.EffectReadRegister | core.EffectWriteRegister
		if isStore {
			mn = "st1" + suf
			eff = core.EffectWriteMemory | core.EffectReadRegister
		}
		ev := &extVecInst{
			text:   fmt.Sprintf("%s {za0h.%s}, p%d, [x%d]", mn, suf, pg, rn),
			symbol: "arm64.sme." + mn,
			rs:     []string{fmt.Sprintf("x%d", rn), fmt.Sprintf("p%d", pg)},
			mem:    eff,
			bits:   64,
		}
		return instruction{address: address, raw: raw, size: 4, text: ev.text, extVec: ev}, true
	}

	// SME data/tile ops: 1100_000x_... (0xc0/0xc1)
	if raw&0xfe000000 == 0xc0000000 {
		var mn, text string
		var eff core.Effect = core.EffectReadRegister | core.EffectWriteRegister
		switch {
		case raw&0xfffff000 == 0xc0080000:
			mn = "zero"
			text = fmt.Sprintf("zero {za}")
		case raw&0xffee0000 == 0xc08a0000, raw&0xfffe0000 == 0xc0ca0000:
			mn = "luti4"
			text = fmt.Sprintf("luti4 {z%d..}, zt0, z%d", rd, rn)
		case raw&0xff000000 == 0xc0000000 && (raw&0x00c00000) == 0x00800000:
			mn = "luti2"
			text = fmt.Sprintf("luti2 {z%d..}, zt0, z%d", rd, rn)
		case raw&0xff000000 == 0xc0000000 && (raw&0x00c00000) == 0x00000000:
			mn = "movaz"
			text = fmt.Sprintf("movaz {z%d..}, za", rd)
		case raw&0xff000000 == 0xc1000000:
			if (raw & 0x00f00000) == 0x00500000 {
				mn = "sdot"
			} else if (raw & 0x00f00000) == 0x00100000 {
				mn = "fmla"
			} else {
				mn = "sme.op"
			}
			text = fmt.Sprintf("%s za, z%d, z%d", mn, rn, rm)
		default:
			mn = "sme.op"
			text = fmt.Sprintf("sme.op 0x%08x", raw)
		}
		ev := &extVecInst{
			text:   text,
			symbol: "arm64.sme." + mn,
			rs:     []string{fmt.Sprintf("z%d", rn), fmt.Sprintf("z%d", rm)},
			mem:    eff,
			bits:   64,
		}
		return instruction{address: address, raw: raw, size: 4, text: ev.text, extVec: ev}, true
	}

	// SVE / SVE2 encoding space: bits[28:25] == 0b0010 (0x04..0x05, 0x24..0x25, ..., 0xe4..0xe5).
	if raw&0x1e000000 == 0x04000000 {
		top := raw >> 24
		// SVE contiguous/gather/scatter loads & stores (0x84..0x85, 0xa4..0xa5, 0xc4..0xc5, 0xe4..0xe5).
		if top >= 0x84 {
			isStore := top >= 0xe4
			mn := "ld1w"
			eff := core.EffectReadMemory | core.EffectReadRegister | core.EffectWriteRegister
			if isStore {
				mn = "st1w"
				eff = core.EffectWriteMemory | core.EffectReadRegister
			} else if top == 0x84 || top == 0x85 {
				mn = "ld1b"
			} else if top == 0xa4 || top == 0xa5 {
				mn = "ld1h"
			} else if top == 0xc4 || top == 0xc5 {
				mn = "ld1d"
			}
			ev := &extVecInst{
				text:   fmt.Sprintf("%s z%d, p%d, [x%d]", mn, rd, pg, rn),
				symbol: "arm64.sve." + mn,
				rd:     fmt.Sprintf("z%d", rd),
				rs:     []string{fmt.Sprintf("x%d", rn), fmt.Sprintf("p%d", pg)},
				mem:    eff,
				bits:   64,
			}
			if isStore {
				ev.rd = ""
				ev.rs = append(ev.rs, fmt.Sprintf("z%d", rd))
			}
			return instruction{address: address, raw: raw, size: 4, text: ev.text, extVec: ev}, true
		}
		// SVE predicate/vector ALU, PSEL, FMOV/MOV imm, PTRUE/PFALSE, DOT/MLA.
		var mn, text, dst string
		switch {
		case raw&0xff000000 == 0x25000000 && (raw&0x00e00000) == 0x00600000 && (raw&0x00008000) == 0:
			mn = "psel"
			dst = fmt.Sprintf("p%d", rd&15)
			text = fmt.Sprintf("psel %s, p%d, p%d", dst, rn&15, (raw>>16)&15)
		case raw&0xff000000 == 0x25000000 && (raw&0x003fc000) == 0x0038c000:
			mn = "mov"
			dst = fmt.Sprintf("z%d", rd)
			text = fmt.Sprintf("mov %s, #%d", dst, int8((raw>>5)&0xff))
		case raw&0xff000000 == 0x25000000 && (raw&0x003fc000) == 0x0039c000:
			mn = "fmov"
			dst = fmt.Sprintf("z%d", rd)
			text = fmt.Sprintf("fmov %s, #imm", dst)
		case raw&0xfe000000 == 0x04000000 && (raw&0x01300000) == 0x01100000:
			mn = "fmov"
			dst = fmt.Sprintf("z%d", rd)
			text = fmt.Sprintf("fmov %s, p%d/m, #imm", dst, (raw>>16)&7)
		case raw&0xff3f0000 == 0x25080000, raw&0xff000000 == 0x25000000 && (raw&0x00300000) == 0x00000000 && (raw&0x0000c000) == 0x00004000:
			mn = "mov"
			dst = fmt.Sprintf("p%d", rd&15)
			text = fmt.Sprintf("mov %s, p%d", dst, rn&15)
		case raw&0xff000000 == 0x25000000 && (raw&0x00380000) == 0x00180000:
			mn = "ptrue"
			dst = fmt.Sprintf("p%d", rd&15)
			text = fmt.Sprintf("ptrue %s", dst)
		case raw&0xfffffc00 == 0x2518e400:
			mn = "pfalse"
			dst = fmt.Sprintf("p%d", rd&15)
			text = fmt.Sprintf("pfalse %s", dst)
		case top == 0x64 || top == 0x65:
			mn = "sve.fp"
			dst = fmt.Sprintf("z%d", rd)
			text = fmt.Sprintf("sve.fp %s, z%d, z%d", dst, rn, rm)
		case top == 0x44 || top == 0x45:
			mn = "sve2.op"
			dst = fmt.Sprintf("z%d", rd)
			text = fmt.Sprintf("sve2.op %s, z%d, z%d", dst, rn, rm)
		case top == 0x05 || top == 0x25:
			// Catch remaining SVE predicated mov/fmov/dup/cpy forms.
			if (raw&0x0000c000) == 0x00004000 && top == 0x05 {
				mn = "mov"
				dst = fmt.Sprintf("z%d", rd)
				text = fmt.Sprintf("mov %s, p%d/m, #imm", dst, (raw>>16)&7)
			} else if (raw&0x0000c000) == 0x0000c000 && top == 0x05 {
				mn = "fmov"
				dst = fmt.Sprintf("z%d", rd)
				text = fmt.Sprintf("fmov %s, p%d/m, #imm", dst, (raw>>16)&7)
			} else if (raw&0x00200000) != 0 && (raw&0x0000c000) == 0x0000c000 && top == 0x25 {
				mn = "mov"
				dst = fmt.Sprintf("z%d", rd)
				text = fmt.Sprintf("mov %s, #imm", dst)
			} else {
				mn = "sve.op"
				dst = fmt.Sprintf("z%d", rd)
				text = fmt.Sprintf("sve.op %s, z%d, z%d", dst, rn, rm)
			}
		default:
			mn = "sve.op"
			dst = fmt.Sprintf("z%d", rd)
			text = fmt.Sprintf("sve.op %s, z%d, z%d", dst, rn, rm)
		}
		ev := &extVecInst{
			text:   text,
			symbol: "arm64.sve." + mn,
			rd:     dst,
			rs:     []string{fmt.Sprintf("z%d", rn), fmt.Sprintf("z%d", rm)},
			mem:    core.EffectReadRegister | core.EffectWriteRegister,
			bits:   64,
		}
		return instruction{address: address, raw: raw, size: 4, text: ev.text, extVec: ev}, true
	}

	// SME outer-product (fmopa/fmops/smopa/umopa/bmopa): 1000_000x_... (0x80/0x81)
	if raw&0xfe000000 == 0x80000000 {
		mn := "fmopa"
		if (raw & (1 << 2)) != 0 {
			mn = "fmops"
		}
		if (raw & (1 << 24)) != 0 {
			mn = "smopa"
			if (raw & (1 << 21)) != 0 {
				mn = "umopa"
			}
		}
		ev := &extVecInst{
			text:   fmt.Sprintf("%s za%d, p%d/m, p%d/m, z%d, z%d", mn, raw&7, (raw>>10)&7, (raw>>13)&7, rn, rm),
			symbol: "arm64.sme." + mn,
			rs:     []string{fmt.Sprintf("z%d", rn), fmt.Sprintf("z%d", rm)},
			mem:    core.EffectReadRegister | core.EffectWriteRegister,
			bits:   64,
		}
		return instruction{address: address, raw: raw, size: 4, text: ev.text, extVec: ev}, true
	}

	// ARMv9 LUTI2 / LUTI4 (Advanced SIMD):
	// luti2: 0100_1110_100m_mmmm_0001_00nn_nnnd_dddd (0x4e801000)
	// luti4: 0100_1110_010m_mmmm_0010_00nn_nnnd_dddd (0x4e402000)
	if raw&0xffe0fc00 == 0x4e801000 || raw&0xffe0fc00 == 0x4e402000 {
		mn := "luti2"
		if raw&0xffe0fc00 == 0x4e402000 {
			mn = "luti4"
		}
		dst := fmt.Sprintf("v%d", rd)
		ev := &extVecInst{
			text:   fmt.Sprintf("%s %s, {v%d}, v%d", mn, dst, rn, rm),
			symbol: "arm64.simd." + mn,
			rd:     dst,
			rs:     []string{fmt.Sprintf("v%d", rn), fmt.Sprintf("v%d", rm)},
			mem:    core.EffectReadRegister | core.EffectWriteRegister,
			bits:   64,
		}
		return instruction{address: address, raw: raw, size: 4, text: ev.text, extVec: ev}, true
	}

	// ARMv9 FP8/BF16 F1CVTL/F2CVTL/BF1CVTL/BF2CVTL (+2 forms):
	if raw&0xbf3ffc00 == 0x2e217800 {
		isBF := (raw & (1 << 23)) != 0
		is2 := (raw & (1 << 22)) != 0
		mn := "f1cvtl"
		if isBF {
			mn = "bf1cvtl"
			if is2 {
				mn = "bf2cvtl"
			}
		} else if is2 {
			mn = "f2cvtl"
		}
		if (raw & (1 << 30)) != 0 {
			mn += "2"
		}
		dst := fmt.Sprintf("v%d", rd)
		ev := &extVecInst{
			text:   fmt.Sprintf("%s %s, v%d", mn, dst, rn),
			symbol: "arm64.simd." + mn,
			rd:     dst,
			rs:     []string{fmt.Sprintf("v%d", rn)},
			mem:    core.EffectReadRegister | core.EffectWriteRegister,
			bits:   64,
		}
		return instruction{address: address, raw: raw, size: 4, text: ev.text, extVec: ev}, true
	}

	// ARMv9 FP8 FCVTN / FCVTN2 (vector): 0Q00_1110_0xxm_mmmm_1111_01nn_nnnd_dddd
	if raw&0xbf80fc00 == 0x0e00f400 {
		mn := "fcvtn"
		if (raw & (1 << 30)) != 0 {
			mn = "fcvtn2"
		}
		dst := fmt.Sprintf("v%d", rd)
		ev := &extVecInst{
			text:   fmt.Sprintf("%s %s, v%d, v%d", mn, dst, rn, rm),
			symbol: "arm64.simd." + mn,
			rd:     dst,
			rs:     []string{fmt.Sprintf("v%d", rn), fmt.Sprintf("v%d", rm)},
			mem:    core.EffectReadRegister | core.EffectWriteRegister,
			bits:   64,
		}
		return instruction{address: address, raw: raw, size: 4, text: ev.text, extVec: ev}, true
	}

	// ARMv9 FSCALE (vector): 0Q10_1110_xx1m_mmmm_0011_11nn_nnnd_dddd
	if raw&0xbf00fc00 == 0x2e003c00 {
		dst := fmt.Sprintf("v%d", rd)
		ev := &extVecInst{
			text:   fmt.Sprintf("fscale %s, v%d, v%d", dst, rn, rm),
			symbol: "arm64.simd.fscale",
			rd:     dst,
			rs:     []string{fmt.Sprintf("v%d", rn), fmt.Sprintf("v%d", rm)},
			mem:    core.EffectReadRegister | core.EffectWriteRegister,
			bits:   64,
		}
		return instruction{address: address, raw: raw, size: 4, text: ev.text, extVec: ev}, true
	}

	// ARMv9 FP8 FMLALB / FMLALT: 0Q00_1110_1x0m_mmmm_1111_11nn_nnnd_dddd
	if raw&0xbfa0fc00 == 0x0e80fc00 || raw&0xbfa0fc00 == 0x0ec0fc00 {
		mn := "fmlalb"
		if (raw & (1 << 30)) != 0 {
			mn = "fmlalt"
		}
		dst := fmt.Sprintf("v%d", rd)
		ev := &extVecInst{
			text:   fmt.Sprintf("%s %s, v%d, v%d", mn, dst, rn, rm),
			symbol: "arm64.simd." + mn,
			rd:     dst,
			rs:     []string{fmt.Sprintf("v%d", rn), fmt.Sprintf("v%d", rm)},
			mem:    core.EffectReadRegister | core.EffectWriteRegister,
			bits:   64,
		}
		return instruction{address: address, raw: raw, size: 4, text: ev.text, extVec: ev}, true
	}

	// ARMv9 FP8 FMLALLBB/BT/TB/TT: 0Q00_1110_0x0m_mmmm_1100_01nn_nnnd_dddd
	if raw&0xbf80fc00 == 0x0e00c400 {
		mn := [4]string{"fmlallbb", "fmlallbt", "fmlalltb", "fmlalltt"}[((raw>>29)&2)|((raw>>22)&1)]
		dst := fmt.Sprintf("v%d", rd)
		ev := &extVecInst{
			text:   fmt.Sprintf("%s %s, v%d, v%d", mn, dst, rn, rm),
			symbol: "arm64.simd." + mn,
			rd:     dst,
			rs:     []string{fmt.Sprintf("v%d", rn), fmt.Sprintf("v%d", rm)},
			mem:    core.EffectReadRegister | core.EffectWriteRegister,
			bits:   64,
		}
		return instruction{address: address, raw: raw, size: 4, text: ev.text, extVec: ev}, true
	}

	// ARMv9 Advanced SIMD FP8 FDOT (vector & indexed):
	// Vector:  0Q00_1110_0x1m_mmmm_1111_11nn_nnnd_dddd (bit 20 is rm[4], must NOT be masked!)
	// Indexed: 0Q00_1111_0xxm_mmmm_0000_xHnn_nnnd_dddd
	if raw&0xbfa0fc00 == 0x0e00fc00 || raw&0xbfa0fc00 == 0x0e40fc00 || raw&0xbf80f400 == 0x0f000000 || raw&0xbf80fc00 == 0x0f000800 {
		dst := fmt.Sprintf("v%d", rd)
		ev := &extVecInst{
			text:   fmt.Sprintf("fdot %s, v%d, v%d", dst, rn, rm),
			symbol: "arm64.simd.fdot",
			rd:     dst,
			rs:     []string{fmt.Sprintf("v%d", rn), fmt.Sprintf("v%d", rm)},
			mem:    core.EffectReadRegister | core.EffectWriteRegister,
			bits:   64,
		}
		return instruction{address: address, raw: raw, size: 4, text: ev.text, extVec: ev}, true
	}

	// ARMv9 FAMAX / FAMIN (vector): f32/f64 (0x0ea0dc00 / 0x0ee0dc00 / 0x2ea0dc00 / 0x2ee0dc00) & f16 (0x0ec01c00 / 0x2ec01c00).
	if raw&0x9f20fc00 == 0x0e20dc00 || raw&0x9fe0fc00 == 0x0ec01c00 {
		mn := "famax"
		if (raw & (1 << 29)) != 0 {
			mn = "famin"
		}
		dst := fmt.Sprintf("v%d", rd)
		ev := &extVecInst{
			text:   fmt.Sprintf("%s %s, v%d, v%d", mn, dst, rn, rm),
			symbol: "arm64.simd." + mn,
			rd:     dst,
			rs:     []string{fmt.Sprintf("v%d", rn), fmt.Sprintf("v%d", rm)},
			mem:    core.EffectReadRegister | core.EffectWriteRegister,
			bits:   64,
		}
		return instruction{address: address, raw: raw, size: 4, text: ev.text, extVec: ev}, true
	}

	// NEON SDOT / UDOT (ARMv8.2-DotProd): 0QU0_1110_100m_mmmm_1001_01nn_nnnd_dddd
	if raw&0x9fe0fc00 == 0x0e809400 {
		mn := "sdot"
		if (raw & (1 << 29)) != 0 {
			mn = "udot"
		}
		dst := fmt.Sprintf("v%d", rd)
		ev := &extVecInst{
			text:   fmt.Sprintf("%s %s, v%d, v%d", mn, dst, rn, rm),
			symbol: "arm64.simd." + mn,
			rd:     dst,
			rs:     []string{fmt.Sprintf("v%d", rn), fmt.Sprintf("v%d", rm)},
			mem:    core.EffectReadRegister | core.EffectWriteRegister,
			bits:   64,
		}
		return instruction{address: address, raw: raw, size: 4, text: ev.text, extVec: ev}, true
	}

	// ARMv9 FP8 FMLALB / FMLALT (by element): 0Q00_1111_11xx_mmmm_0000_H0nn_nnnd_dddd
	if raw&0xbfc0f400 == 0x0fc00000 {
		mn := "fmlalb"
		if (raw & (1 << 30)) != 0 {
			mn = "fmlalt"
		}
		dst := fmt.Sprintf("v%d", rd)
		ev := &extVecInst{
			text:   fmt.Sprintf("%s %s, v%d, v%d.b[0]", mn, dst, rn, rm&0x0f),
			symbol: "arm64.simd." + mn,
			rd:     dst,
			rs:     []string{fmt.Sprintf("v%d", rn), fmt.Sprintf("v%d", rm&0x0f)},
			mem:    core.EffectReadRegister | core.EffectWriteRegister,
			bits:   64,
		}
		return instruction{address: address, raw: raw, size: 4, text: ev.text, extVec: ev}, true
	}

	// ARMv9 FP8 FMLALLBB/BT/TB/TT (by element): 0Q10_1111_0xxm_mmmm_1000_H0nn_nnnd_dddd
	if raw&0xbf80f400 == 0x2f008000 {
		mn := [4]string{"fmlallbb", "fmlallbt", "fmlalltb", "fmlalltt"}[((raw>>29)&2)|((raw>>22)&1)]
		dst := fmt.Sprintf("v%d", rd)
		ev := &extVecInst{
			text:   fmt.Sprintf("%s %s, v%d, v%d.b[0]", mn, dst, rn, rm&0x07),
			symbol: "arm64.simd." + mn,
			rd:     dst,
			rs:     []string{fmt.Sprintf("v%d", rn), fmt.Sprintf("v%d", rm&0x07)},
			mem:    core.EffectReadRegister | core.EffectWriteRegister,
			bits:   64,
		}
		return instruction{address: address, raw: raw, size: 4, text: ev.text, extVec: ev}, true
	}

	// ARMv9 LUTI2 / LUTI4 (Advanced SIMD, full vector/lane encodings)
	if raw&0xffa08c00 == 0x4e800000 || raw&0xffe08c00 == 0x4e400000 {
		mn := "luti2"
		if raw&0xffe08c00 == 0x4e400000 {
			mn = "luti4"
		}
		dst := fmt.Sprintf("v%d", rd)
		ev := &extVecInst{
			text:   fmt.Sprintf("%s %s, {v%d}, v%d", mn, dst, rn, rm),
			symbol: "arm64.simd." + mn,
			rd:     dst,
			rs:     []string{fmt.Sprintf("v%d", rn), fmt.Sprintf("v%d", rm)},
			mem:    core.EffectReadRegister | core.EffectWriteRegister,
			bits:   64,
		}
		return instruction{address: address, raw: raw, size: 4, text: ev.text, extVec: ev}, true
	}

	return instruction{}, false
}

func (l *lifter) liftExtVec(ins instruction) {
	ev := ins.extVec
	ops := make([]core.Operand, 0, 1+len(ev.rs))
	ops = append(ops, symbolOperand(ev.symbol))
	for _, r := range ev.rs {
		ops = append(ops, l.value(l.readRegister(ins.address, r, ev.bits)))
	}
	if ev.rd != "" {
		res := l.operation(ins, core.OpIntrinsic, ops, ev.bits, ev.mem)
		l.writeRegister(ins.address, ev.rd, ev.bits, res)
		return
	}
	l.emit(core.OpIntrinsic, ops, nil, nil, ev.mem, ins.address)
}

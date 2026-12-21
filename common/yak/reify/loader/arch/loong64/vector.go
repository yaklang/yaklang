package loong64

import (
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

type extInst struct {
	text   string
	symbol string
	rd     string
	rs     []string
	eff    core.Effect
	bits   uint16
}

// decodeVectorOrExt decodes LoongArch64 LSX (128-bit), LASX (256-bit), and
// missing scalar/atomic/pointer instructions rejected by golang.org/x/arch.
// It runs only after loong64asm.Decode fails.
func decodeVectorOrExt(raw uint32, address uint64) (instruction, bool) {
	rd := raw & 0x1f
	rj := (raw >> 5) & 0x1f
	rk := (raw >> 10) & 0x1f
	ra := (raw >> 15) & 0x1f

	// LASX (256-bit, 0x74000000..0x77ffffff) and LSX (128-bit, 0x70000000..0x73ffffff).
	if raw&0xf8000000 == 0x70000000 {
		isLASX := (raw & 0x04000000) != 0
		prefix, rPrefix := "v", "vr"
		if isLASX {
			prefix, rPrefix = "xv", "xr"
		}
		op := (raw >> 15) & 0x7ff
		mn := prefix + "op"
		switch op {
		case 0x00c0, 0x00c1, 0x00c2, 0x00c3:
			mn = prefix + "absd"
		case 0x00c8, 0x00c9, 0x00ca, 0x00cb:
			mn = prefix + "avg"
		case 0x00d0, 0x00d1, 0x00d2, 0x00d3:
			mn = prefix + "avgr"
		case 0x0150, 0x0151, 0x0152, 0x0153:
			mn = prefix + "madd"
		case 0x003c, 0x003d, 0x003e:
			mn = prefix + "addwev"
		case 0x0040, 0x0041, 0x0042:
			mn = prefix + "subwev"
		case 0x0120, 0x0121, 0x0122:
			mn = prefix + "mulwev"
		case 0x01e0, 0x01e1, 0x01e2, 0x01e3:
			mn = prefix + "srlr"
		case 0x01e4, 0x01e5, 0x01e6, 0x01e7:
			mn = prefix + "srar"
		case 0x01f8, 0x01f9, 0x01fa:
			mn = prefix + "ssrln"
		case 0x01fc, 0x01fd, 0x01fe:
			mn = prefix + "ssran"
		case 0x0218, 0x0219, 0x021a, 0x021b:
			mn = prefix + "bitclr"
		case 0x0220, 0x0221, 0x0222, 0x0223:
			mn = prefix + "bitrev"
		case 0x023c, 0x023d, 0x023e, 0x023f:
			mn = prefix + "pickev"
		default:
			if (raw & 0x03ff0000) == 0x029e0000 {
				mn = prefix + "ftint"
			} else if (raw & 0x03ff0000) == 0x029d0000 {
				mn = prefix + "frint"
			} else if (raw & 0x03ff0000) == 0x029f0000 {
				mn = "vext2xv"
			} else if (raw & 0x03f00000) == 0x02f00000 {
				mn = prefix + "repl"
			} else if (raw & 0x03000000) == 0x03000000 {
				mn = prefix + "ldi"
			}
		}
		dst := fmt.Sprintf("%s%d", rPrefix, rd)
		ex := &extInst{
			text:   fmt.Sprintf("%s $%s, $%s%d, $%s%d", mn, dst, rPrefix, rj, rPrefix, rk),
			symbol: "loong64." + mn,
			rd:     dst,
			rs:     []string{fmt.Sprintf("%s%d", rPrefix, rj), fmt.Sprintf("%s%d", rPrefix, rk)},
			eff:    core.EffectReadRegister | core.EffectWriteRegister,
			bits:   64,
		}
		return instruction{address: address, raw: raw, size: 4, ext: ex}, true
	}

	// 4R-type vector FP compare / bitsel / fmadd: 0x0c800000..0x0dffffff.
	if raw&0xfe000000 == 0x0c000000 && (raw&0x01800000) != 0 {
		mn := "xvfcmp"
		rPrefix := "xr"
		if (raw & 0x00400000) == 0 {
			mn, rPrefix = "vfcmp", "vr"
		}
		if (raw & 0x01e00000) == 0x01200000 {
			mn, rPrefix = "xvbitsel.v", "xr"
		} else if (raw & 0x01e00000) == 0x01000000 {
			mn, rPrefix = "vbitsel.v", "vr"
		}
		dst := fmt.Sprintf("%s%d", rPrefix, rd)
		ex := &extInst{
			text:   fmt.Sprintf("%s $%s, $%s%d, $%s%d, $%s%d", mn, dst, rPrefix, rj, rPrefix, rk, rPrefix, ra),
			symbol: "loong64." + mn,
			rd:     dst,
			rs:     []string{fmt.Sprintf("%s%d", rPrefix, rj), fmt.Sprintf("%s%d", rPrefix, rk), fmt.Sprintf("%s%d", rPrefix, ra)},
			eff:    core.EffectReadRegister | core.EffectWriteRegister,
			bits:   64,
		}
		return instruction{address: address, raw: raw, size: 4, ext: ex}, true
	}

	// Vector load/store: vld (0x2c0), vst (0x2c4), xvld (0x2c8), xvst (0x2cc).
	if raw&0xff000000 == 0x2c000000 {
		sub := (raw >> 22) & 0x3
		names := [4]string{"vld", "vst", "xvld", "xvst"}
		mn := names[sub]
		isStore := sub == 1 || sub == 3
		rPrefix := "vr"
		if sub >= 2 {
			rPrefix = "xr"
		}
		eff := core.EffectReadMemory | core.EffectReadRegister | core.EffectWriteRegister
		dst := fmt.Sprintf("%s%d", rPrefix, rd)
		rs := []string{fmt.Sprintf("r%d", rj)}
		if isStore {
			eff = core.EffectWriteMemory | core.EffectReadRegister
			rs = append(rs, dst)
			dst = ""
		}
		ex := &extInst{
			text:   fmt.Sprintf("%s $%s%d, $r%d, %d", mn, rPrefix, rd, rj, int64(int32(raw<<10)>>20)),
			symbol: "loong64." + mn,
			rd:     dst,
			rs:     rs,
			eff:    eff,
			bits:   64,
		}
		return instruction{address: address, raw: raw, size: 4, ext: ex}, true
	}

	// Pointer-scaled loads/stores: ldptr.w/d, stptr.w/d (0x24..0x27).
	if raw&0xfc000000 == 0x24000000 {
		sub := (raw >> 24) & 0x3
		names := [4]string{"ldptr.w", "stptr.w", "ldptr.d", "stptr.d"}
		mn := names[sub]
		isStore := sub == 1 || sub == 3
		off := int64(int32(raw<<8)>>18) << 2
		dst := fmt.Sprintf("r%d", rd)
		rs := []string{fmt.Sprintf("r%d", rj)}
		eff := core.EffectReadMemory | core.EffectReadRegister | core.EffectWriteRegister
		if isStore {
			eff = core.EffectWriteMemory | core.EffectReadRegister
			rs = append(rs, dst)
			dst = ""
		}
		ex := &extInst{
			text:   fmt.Sprintf("%s $r%d, $r%d, %d", mn, rd, rj, off),
			symbol: "loong64." + mn,
			rd:     dst,
			rs:     rs,
			eff:    eff,
			bits:   64,
		}
		return instruction{address: address, raw: raw, size: 4, ext: ex}, true
	}

	// Indexed bounds/atomic/vector memory ops: 0x38000000..0x38ffffff.
	if raw&0xff000000 == 0x38000000 {
		op := (raw >> 15) & 0x1ff
		var mn string
		isStore := false
		switch op {
		case 0x0f0:
			mn = "ldgt.b"
		case 0x0f1:
			mn = "ldgt.h"
		case 0x0f2:
			mn = "ldgt.w"
		case 0x0f3:
			mn = "ldgt.d"
		case 0x0f4:
			mn = "ldle.b"
		case 0x0f5:
			mn = "ldle.h"
		case 0x0f6:
			mn = "ldle.w"
		case 0x0f7:
			mn = "ldle.d"
		case 0x0f8:
			mn, isStore = "stgt.b", true
		case 0x0f9:
			mn, isStore = "stgt.h", true
		case 0x0fa:
			mn, isStore = "stgt.w", true
		case 0x0fb:
			mn, isStore = "stgt.d", true
		case 0x0fc:
			mn, isStore = "stle.b", true
		case 0x0fd:
			mn, isStore = "stle.h", true
		case 0x0fe:
			mn, isStore = "stle.w", true
		case 0x0ff:
			mn, isStore = "stle.d", true
		case 0x0e0:
			mn = "vldx"
		case 0x0e8:
			mn, isStore = "vstx", true
		case 0x0e1:
			mn = "xvldx"
		case 0x0e9:
			mn, isStore = "xvstx", true
		case 0x0e2:
			mn = "sc.q"
		}
		if mn != "" {
			eff := core.EffectReadMemory | core.EffectReadRegister | core.EffectWriteRegister
			dst := fmt.Sprintf("r%d", rd)
			rs := []string{fmt.Sprintf("r%d", rj), fmt.Sprintf("r%d", rk)}
			if isStore {
				eff = core.EffectWriteMemory | core.EffectReadRegister
				rs = append(rs, dst)
				dst = ""
			}
			ex := &extInst{
				text:   fmt.Sprintf("%s $r%d, $r%d, $r%d", mn, rd, rj, rk),
				symbol: "loong64." + mn,
				rd:     dst,
				rs:     rs,
				eff:    eff,
				bits:   64,
			}
			return instruction{address: address, raw: raw, size: 4, ext: ex}, true
		}
	}

	return instruction{}, false
}

func (l *lifter) liftExt(ins instruction) {
	ex := ins.ext
	ops := make([]core.Operand, 0, 1+len(ex.rs))
	ops = append(ops, symbolOperand(ex.symbol))
	for _, r := range ex.rs {
		ops = append(ops, l.value(l.readRegister(ins.address, r, ex.bits)))
	}
	if ex.rd != "" {
		res := l.operation(ins, core.OpIntrinsic, ops, ex.bits, ex.eff)
		l.writeRegister(ins.address, ex.rd, ex.bits, res)
		return
	}
	l.emit(core.OpIntrinsic, ops, nil, nil, ex.eff, ins.address)
}

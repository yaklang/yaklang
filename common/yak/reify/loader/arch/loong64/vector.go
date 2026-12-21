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
		sizeNames := [4]string{".b", ".h", ".w", ".d"}
		uSizeNames := [4]string{".bu", ".hu", ".wu", ".du"}
		sz := sizeNames[op&3]
		usz := uSizeNames[op&3]
		mn := prefix + "op"
		switch {
		case op >= 0x0014 && op <= 0x0017:
			mn = prefix + "add" + sz
		case op >= 0x0018 && op <= 0x001b:
			mn = prefix + "sub" + sz
		case op >= 0x00c0 && op <= 0x00c3:
			mn = prefix + "absd" + sz
		case op >= 0x00c4 && op <= 0x00c7:
			mn = prefix + "absd" + usz
		case op >= 0x00c8 && op <= 0x00cb:
			mn = prefix + "avg" + sz
		case op >= 0x00cc && op <= 0x00cf:
			mn = prefix + "avg" + usz
		case op >= 0x00d0 && op <= 0x00d3:
			mn = prefix + "avgr" + sz
		case op >= 0x00d4 && op <= 0x00d7:
			mn = prefix + "avgr" + usz
		case op >= 0x00b8 && op <= 0x00bb:
			mn = prefix + "adda" + sz
		case op >= 0x01c0 && op <= 0x01c3:
			mn = prefix + "div" + sz
		case op >= 0x01c4 && op <= 0x01c7:
			mn = prefix + "mod" + sz
		case op >= 0x01c8 && op <= 0x01cb:
			mn = prefix + "div" + usz
		case op >= 0x01cc && op <= 0x01cf:
			mn = prefix + "mod" + usz
		case op >= 0x0148 && op <= 0x014b:
			mn = prefix + "mul" + sz
		case op >= 0x0150 && op <= 0x0153:
			mn = prefix + "madd" + sz
		case op >= 0x0154 && op <= 0x0157:
			mn = prefix + "msub" + sz
		case op >= 0x00e0 && op <= 0x00e3:
			mn = prefix + "max" + sz
		case op >= 0x00e4 && op <= 0x00e7:
			mn = prefix + "min" + sz
		case op >= 0x00e8 && op <= 0x00eb:
			mn = prefix + "max" + usz
		case op >= 0x00ec && op <= 0x00ef:
			mn = prefix + "min" + usz
		case op >= 0x01d8 && op <= 0x01db:
			mn = prefix + "sll" + sz
		case op >= 0x01dc && op <= 0x01df:
			mn = prefix + "srl" + sz
		case op >= 0x01e0 && op <= 0x01e3:
			mn = prefix + "srlr" + sz
		case op >= 0x01e4 && op <= 0x01e7:
			mn = prefix + "srar" + sz
		case op >= 0x01f8 && op <= 0x01fa:
			mn = prefix + "ssrln"
		case op >= 0x01fc && op <= 0x01fe:
			mn = prefix + "ssran"
		case op >= 0x0000 && op <= 0x0003:
			mn = prefix + "seq" + sz
		case op >= 0x0004 && op <= 0x0007:
			mn = prefix + "sle" + sz
		case op >= 0x0008 && op <= 0x000b:
			mn = prefix + "sle" + usz
		case op >= 0x000c && op <= 0x000f:
			mn = prefix + "slt" + sz
		case op >= 0x0010 && op <= 0x0013:
			mn = prefix + "slt" + usz
		case op >= 0x003c && op <= 0x003e:
			mn = prefix + "addwev"
		case op >= 0x0040 && op <= 0x0042:
			mn = prefix + "subwev"
		case op >= 0x0044 && op <= 0x0046:
			mn = prefix + "addwod"
		case op >= 0x0048 && op <= 0x004a:
			mn = prefix + "subwod"
		case op >= 0x0120 && op <= 0x0122:
			mn = prefix + "mulwev"
		case op >= 0x0124 && op <= 0x0126:
			mn = prefix + "mulwod"
		case op >= 0x0218 && op <= 0x021b:
			mn = prefix + "bitclr" + sz
		case op >= 0x021c && op <= 0x021f:
			mn = prefix + "bitset" + sz
		case op >= 0x0220 && op <= 0x0223:
			mn = prefix + "bitrev" + sz
		case op >= 0x023c && op <= 0x023f:
			mn = prefix + "pickev" + sz
		case op == 0x03c8:
			mn = prefix + "and.v"
		case op == 0x03c9:
			mn = prefix + "or.v"
		case op == 0x03ca:
			mn = prefix + "xor.v"
		case op == 0x03cb:
			mn = prefix + "nor.v"
		case (raw & 0x03ff0000) == 0x029e0000:
			mn = prefix + "ftint"
		case (raw & 0x03ff0000) == 0x029d0000:
			mn = prefix + "frint"
		case (raw & 0x03ff0000) == 0x029f0000:
			mn = "vext2xv"
		case (raw & 0x03fc0000) == 0x02880000:
			mn = prefix + "addi" + usz
		case (raw & 0x03fc0000) == 0x028c0000:
			mn = prefix + "subi" + usz
		case (raw & 0x03f00000) == 0x02f00000:
			mn = prefix + "repl"
		case (raw & 0x03000000) == 0x03000000:
			mn = prefix + "ldi"
		}
		// Refined LSX/LASX sub-encodings matching bits [25:15]
		if (raw & 0x03fe0000) == 0x028a0000 {
			mn = prefix + "addi" + uSizeNames[(raw>>15)&3]
		} else if (raw & 0x03fe0000) == 0x028e0000 {
			mn = prefix + "subi" + uSizeNames[(raw>>15)&3]
		} else if (raw & 0x03fe0000) == 0x000a0000 {
			mn = prefix + "add" + sizeNames[(raw>>15)&3]
		} else if (raw & 0x03fe0000) == 0x000c0000 {
			mn = prefix + "sub" + sizeNames[(raw>>15)&3]
		} else if (raw & 0x03fe0000) == 0x029c0000 {
			mn = prefix + "clz" + sizeNames[(raw>>10)&3]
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

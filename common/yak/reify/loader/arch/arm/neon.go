package arm

import (
	"fmt"
	"strings"

	"golang.org/x/arch/arm/armasm"
)

var armCondSuffix = [16]string{
	"eq", "ne", "cs", "cc", "mi", "pl", "vs", "vc",
	"hi", "ls", "ge", "lt", "gt", "le", "", "",
}

func armRegName(r uint32) string {
	switch r & 0x0f {
	case 13:
		return "sp"
	case 14:
		return "lr"
	case 15:
		return "pc"
	default:
		return fmt.Sprintf("r%d", r&0x0f)
	}
}

func neonRegList(vd, count uint32) string {
	if count == 0 {
		count = 1
	}
	parts := make([]string, 0, count)
	for i := uint32(0); i < count && vd+i < 32; i++ {
		parts = append(parts, fmt.Sprintf("d%d", vd+i))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// decodeNEONLoadStore decodes ARMv7/Thumb-2 Advanced SIMD element/structure
// load and store instructions (vld1..vld4, vst1..vst4).
func decodeNEONLoadStore(isLoad, isSingle bool, rn, vd, typ, size, align, rm uint32, cond string) (string, string, []armasm.Arg) {
	base := "vst"
	if isLoad {
		base = "vld"
	}
	var mn string
	var nregs uint32 = 1
	elemBits := uint32(8) << (size & 3)
	if !isSingle {
		switch typ {
		case 0x7:
			mn, nregs = base+"1", 1
		case 0xa:
			mn, nregs = base+"1", 2
		case 0x6:
			mn, nregs = base+"1", 3
		case 0x2:
			mn, nregs = base+"1", 4
		case 0x8:
			mn, nregs = base+"2", 2
		case 0x9:
			mn, nregs = base+"2", 4
		case 0x3:
			mn, nregs = base+"2", 2
		case 0x4, 0x5:
			mn, nregs = base+"3", 3
		case 0x0, 0x1:
			mn, nregs = base+"4", 4
		default:
			mn, nregs = base+"1", 1
		}
	} else {
		elemBits = uint32(8) << ((typ >> 2) & 3)
		if elemBits > 32 {
			elemBits = 32
		}
		if (typ & 0x3) == 0x2 {
			// Load all lanes (vld1..4 all lanes)
			n := ((typ >> 2) & 3) + 1
			mn, nregs = fmt.Sprintf("%s%d", base, n), n
		} else {
			// Single element to one lane
			n := (typ & 3) + 1
			if n > 4 {
				n = 1
			}
			mn, nregs = fmt.Sprintf("%s%d", base, n), n
		}
	}
	if elemBits > 64 {
		elemBits = 64
	}
	addr := "[" + armRegName(rn)
	if align != 0 {
		addr += fmt.Sprintf(":%d", 32<<align)
	}
	addr += "]"
	args := []armasm.Arg{armasm.Reg(rn & 0x0f)}
	switch rm & 0x0f {
	case 0x0f:
		// plain [Rn]
	case 0x0d:
		addr += "!"
	default:
		addr += ", " + armRegName(rm)
		args = append(args, armasm.Reg(rm&0x0f))
	}
	text := fmt.Sprintf("%s%s.%d %s, %s", mn, cond, elemBits, neonRegList(vd, nregs), addr)
	return mn, text, args
}

func decodeNEONData(raw uint32) (string, string, []armasm.Arg) {
	u := (raw >> 24) & 1
	q := (raw >> 6) & 1
	d := (raw >> 22) & 1
	n := (raw >> 7) & 1
	m := (raw >> 5) & 1
	vd := (d << 4) | ((raw >> 12) & 0x0f)
	vn := (n << 4) | ((raw >> 16) & 0x0f)
	vm := (m << 4) | (raw & 0x0f)
	size := (raw >> 20) & 3
	op := (raw >> 8) & 0x0f
	regPrefix := "d"
	if q != 0 {
		regPrefix = "q"
		vd >>= 1
		vn >>= 1
		vm >>= 1
	}
	elem := [4]string{"8", "16", "32", "64"}[size]

	// ARMv8 Cryptography Extension (AES / SHA1 / SHA256) and VMULL.P64.
	if raw&0xffbf0f20 == 0xf3b00300 {
		ops := [4]string{"aese", "aesd", "aesmc", "aesimc"}
		mn := ops[(raw>>6)&3]
		qd := (((raw>>22)&1)<<4 | ((raw >> 12) & 0x0f)) >> 1
		qm := (((raw>>5)&1)<<4 | (raw & 0x0f)) >> 1
		return mn, fmt.Sprintf("%s.8 q%d, q%d", mn, qd, qm), nil
	}
	if raw&0xffbf0fd0 == 0xf3b902c0 {
		qd := (((raw>>22)&1)<<4 | ((raw >> 12) & 0x0f)) >> 1
		qm := (((raw>>5)&1)<<4 | (raw & 0x0f)) >> 1
		return "sha1h", fmt.Sprintf("sha1h.32 q%d, q%d", qd, qm), nil
	}
	if raw&0xffbf0fd0 == 0xf3ba0380 {
		qd := (((raw>>22)&1)<<4 | ((raw >> 12) & 0x0f)) >> 1
		qm := (((raw>>5)&1)<<4 | (raw & 0x0f)) >> 1
		return "sha1su1", fmt.Sprintf("sha1su1.32 q%d, q%d", qd, qm), nil
	}
	if raw&0xffbf0fd0 == 0xf3ba03c0 {
		qd := (((raw>>22)&1)<<4 | ((raw >> 12) & 0x0f)) >> 1
		qm := (((raw>>5)&1)<<4 | (raw & 0x0f)) >> 1
		return "sha256su0", fmt.Sprintf("sha256su0.32 q%d, q%d", qd, qm), nil
	}
	if raw&0xff800f50 == 0xf2000c40 {
		ops := [4]string{"sha1c", "sha1p", "sha1m", "sha1su0"}
		mn := ops[(raw>>20)&3]
		qd := (((raw>>22)&1)<<4 | ((raw >> 12) & 0x0f)) >> 1
		qn := (((raw>>7)&1)<<4 | ((raw >> 16) & 0x0f)) >> 1
		qm := (((raw>>5)&1)<<4 | (raw & 0x0f)) >> 1
		return mn, fmt.Sprintf("%s.32 q%d, q%d, q%d", mn, qd, qn, qm), nil
	}
	if raw&0xff800f50 == 0xf3000c40 {
		ops := [4]string{"sha256h", "sha256h2", "sha256su1", ""}
		if mn := ops[(raw>>20)&3]; mn != "" {
			qd := (((raw>>22)&1)<<4 | ((raw >> 12) & 0x0f)) >> 1
			qn := (((raw>>7)&1)<<4 | ((raw >> 16) & 0x0f)) >> 1
			qm := (((raw>>5)&1)<<4 | (raw & 0x0f)) >> 1
			return mn, fmt.Sprintf("%s.32 q%d, q%d, q%d", mn, qd, qn, qm), nil
		}
	}
	if raw&0xffb00f10 == 0xf2a00e00 {
		qd := (((raw>>22)&1)<<4 | ((raw >> 12) & 0x0f)) >> 1
		dn := ((raw>>7)&1)<<4 | ((raw >> 16) & 0x0f)
		dm := ((raw>>5)&1)<<4 | (raw & 0x0f)
		return "vmull", fmt.Sprintf("vmull.p64 q%d, d%d, d%d", qd, dn, dm), nil
	}

	// 1-reg modified immediate: 1111 001 i 1 D 000 imm3 Vd cmode 0 Q op 1 imm4
	if raw&0x01b80090 == 0x00800010 {
		cmode := (raw >> 8) & 0x0f
		opBit := (raw >> 5) & 1
		iBit := (raw >> 24) & 1
		imm8 := (iBit << 7) | (((raw >> 16) & 7) << 4) | (raw & 0x0f)
		mn := "vmov"
		sfx := ".i32"
		switch {
		case opBit == 1 && cmode == 0x0e:
			mn, sfx = "vmov", ".i8"
		case opBit == 1 && cmode == 0x0f:
			mn, sfx = "vmov", ".f32"
		case opBit == 0 && (cmode&0x0d) == 0x01:
			mn, sfx = "vorr", ".i32"
		case opBit == 0 && (cmode&0x0d) == 0x09:
			mn, sfx = "vorr", ".i16"
		case opBit == 1 && (cmode&0x0d) == 0x01:
			mn, sfx = "vbic", ".i32"
		case opBit == 1 && (cmode&0x0d) == 0x09:
			mn, sfx = "vbic", ".i16"
		case opBit == 1 && (cmode == 0x0c || cmode == 0x0d):
			mn, sfx = "vmvn", ".i32"
		case opBit == 1 && cmode == 0x08 || opBit == 1 && cmode == 0x0a:
			mn, sfx = "vmvn", ".i16"
		case cmode == 0x0e:
			mn, sfx = "vmov", ".i8"
		case cmode == 0x08 || cmode == 0x0a:
			mn, sfx = "vmov", ".i16"
		case cmode == 0x0f:
			mn, sfx = "vmov", ".f32"
		}
		if q != 0 {
			return mn, fmt.Sprintf("%s%s q%d, #0x%x", mn, sfx, vd, imm8), nil
		}
		return mn, fmt.Sprintf("%s%s d%d, #0x%x", mn, sfx, vd, imm8), nil
	}

	// 2-reg + shift: bit23=1, bit4=1, imm6 != 0
	if raw&0x01800010 == 0x00800010 {
		imm6 := (raw >> 16) & 0x3f
		mn := "vshr"
		switch op {
		case 0x0:
			mn = "vshr"
		case 0x1:
			mn = "vsra"
		case 0x2:
			mn = "vrshr"
		case 0x3:
			mn = "vrsra"
		case 0x4:
			mn = "vsri"
		case 0x5:
			mn = "vsli"
		case 0x6:
			mn = "vqshlu"
		case 0x7:
			mn = "vqshl"
		case 0x8:
			if (raw & (1 << 6)) != 0 {
				mn = "vrshrn"
			} else {
				mn = "vshrn"
			}
		case 0x9:
			if (raw & (1 << 6)) != 0 {
				mn = "vqrshrun"
			} else {
				mn = "vqshrun"
			}
		case 0xa:
			mn = "vshll"
		case 0xe, 0xf:
			mn = "vcvt"
		default:
			mn = "vshl"
		}
		return mn, fmt.Sprintf("%s %s%d, %s%d, #%d", mn, regPrefix, vd, regPrefix, vm, imm6), nil
	}

	// 3-reg same length: bit23=0, bit4=1
	if raw&0x01800010 == 0x00000010 {
		sign := "s"
		if u != 0 {
			sign = "u"
		}
		// Bitwise group: op == 0x1
		if op == 0x1 {
			if u == 0 {
				names := [4]string{"vand", "vbic", "vorr", "vorn"}
				mn := names[size]
				return mn, fmt.Sprintf("%s %s%d, %s%d, %s%d", mn, regPrefix, vd, regPrefix, vn, regPrefix, vm), nil
			}
			names := [4]string{"veor", "vbsl", "vbit", "vbif"}
			mn := names[size]
			return mn, fmt.Sprintf("%s %s%d, %s%d, %s%d", mn, regPrefix, vd, regPrefix, vn, regPrefix, vm), nil
		}
		mn := "vneon"
		sfx := ""
		switch op {
		case 0x0:
			mn, sfx = "vhadd", "."+sign+elem
		case 0x2:
			mn, sfx = "vhsub", "."+sign+elem
		case 0x3:
			mn, sfx = "vcgt", "."+sign+elem
		case 0x4:
			mn, sfx = "vshl", "."+sign+elem
		case 0x5:
			mn, sfx = "vrshl", "."+sign+elem
		case 0x6:
			mn, sfx = "vmax", "."+sign+elem
		case 0x7:
			mn, sfx = "vabd", "."+sign+elem
		case 0x8:
			if u != 0 {
				mn, sfx = "vsub", ".i"+elem
			} else {
				mn, sfx = "vadd", ".i"+elem
			}
		case 0x9:
			if u != 0 {
				mn, sfx = "vceq", ".i"+elem
			} else {
				mn, sfx = "vtst", "."+elem
			}
		case 0xa:
			mn, sfx = "vpmax", "."+sign+elem
		case 0xb:
			if u != 0 {
				mn, sfx = "vqrdmulh", ".s"+elem
			} else {
				mn, sfx = "vqdmulh", ".s"+elem
			}
		case 0xc:
			if (size & 1) == 0 {
				mn, sfx = "vfma", ".f32"
			} else {
				mn, sfx = "vfms", ".f32"
			}
		case 0xd:
			if u == 0 {
				if (size & 2) == 0 {
					if (size & 1) == 0 {
						mn, sfx = "vadd", ".f32"
					} else {
						mn, sfx = "vsub", ".f32"
					}
				} else {
					mn, sfx = "vabd", ".f32"
				}
			} else {
				if (size & 2) == 0 {
					mn, sfx = "vmla", ".f32"
				} else {
					mn, sfx = "vmul", ".f32"
				}
			}
		case 0xe:
			if u == 0 {
				mn, sfx = "vceq", ".f32"
			} else {
				mn, sfx = "vcge", ".f32"
			}
		case 0xf:
			if u == 0 {
				mn, sfx = "vmax", ".f32"
			} else {
				mn, sfx = "vrecps", ".f32"
			}
		}
		if op == 0x0 && u == 0 && (raw&(1<<4)) != 0 {
			// handled
		}
		return mn, fmt.Sprintf("%s%s %s%d, %s%d, %s%d", mn, sfx, regPrefix, vd, regPrefix, vn, regPrefix, vm), nil
	}

	// 2-reg misc / vext / vtbl / vdup
	if raw&0x01b00010 == 0x01b00000 {
		switch {
		case raw&0x00000c00 == 0x00000800:
			mn := "vtbl"
			if (raw & (1 << 6)) != 0 {
				mn = "vtbx"
			}
			return mn, fmt.Sprintf("%s.8 d%d, {d%d}, d%d", mn, vd, vn, vm), nil
		case raw&0x00000c00 == 0x00000c00:
			return "vdup", fmt.Sprintf("vdup.%s %s%d, d%d", elem, regPrefix, vd, vm), nil
		default:
			op2 := (raw >> 7) & 0x1f
			// VTRN/VUZP/VZIP: (raw>>16)&3 == 2, op2 in 0x01..0x03
			if (raw>>16)&3 == 2 {
				switch (raw >> 7) & 0x1f {
				case 0x01, 0x00:
					if (raw & (1 << 7)) != 0 {
						return "vtrn", fmt.Sprintf("vtrn.%s %s%d, %s%d", elem, regPrefix, vd, regPrefix, vm), nil
					}
					if (raw & (1 << 8)) != 0 {
						return "vuzp", fmt.Sprintf("vuzp.%s %s%d, %s%d", elem, regPrefix, vd, regPrefix, vm), nil
					}
				case 0x02, 0x03:
					return "vzip", fmt.Sprintf("vzip.%s %s%d, %s%d", elem, regPrefix, vd, regPrefix, vm), nil
				}
			}
			if op2 == 0x0b {
				return "vmvn", fmt.Sprintf("vmvn %s%d, %s%d", regPrefix, vd, regPrefix, vm), nil
			}
			if (raw>>16)&3 == 0 && op2 == 0x08 {
				return "vcls", fmt.Sprintf("vcls.s%s %s%d, %s%d", elem, regPrefix, vd, regPrefix, vm), nil
			}
			if (raw>>16)&3 == 0 && op2 == 0x09 {
				return "vclz", fmt.Sprintf("vclz.i%s %s%d, %s%d", elem, regPrefix, vd, regPrefix, vm), nil
			}
			if (raw>>16)&3 == 0 && op2 == 0x0a {
				return "vcnt", fmt.Sprintf("vcnt.8 %s%d, %s%d", regPrefix, vd, regPrefix, vm), nil
			}
			if (raw>>16)&3 == 2 && (raw&0x00000380) == 0x00000080 {
				return "vtrn", fmt.Sprintf("vtrn.%s %s%d, %s%d", elem, regPrefix, vd, regPrefix, vm), nil
			}
			if (raw>>16)&3 == 3 && op2 >= 0x08 {
				return "vcvt", fmt.Sprintf("vcvt %s%d, %s%d", regPrefix, vd, regPrefix, vm), nil
			}
			return "vneon", fmt.Sprintf("vneon %s%d, %s%d", regPrefix, vd, regPrefix, vm), nil
		}
	}

	if raw&0x01b00010 == 0x00b00000 {
		return "vext", fmt.Sprintf("vext.8 %s%d, %s%d, %s%d, #%d", regPrefix, vd, regPrefix, vn, regPrefix, vm, (raw>>8)&0xf), nil
	}

	if raw&0x01800050 == 0x00800040 {
		mn := "vmul"
		if op == 0x0 || op == 0x4 {
			mn = "vmla"
		} else if op == 0x1 || op == 0x5 {
			mn = "vmls"
		} else if op == 0x2 || op == 0xa {
			mn = "vmull"
		} else if op == 0xc {
			mn = "vqdmulh"
		} else if op == 0xd {
			mn = "vqrdmulh"
		}
		return mn, fmt.Sprintf("%s.%s %s%d, %s%d, d%d[0]", mn, elem, regPrefix, vd, regPrefix, vn, vm), nil
	}

	if raw&0x01800010 == 0x00800000 {
		mn := "vaddl"
		switch op {
		case 0x0:
			mn = "vaddl"
		case 0x1:
			mn = "vaddw"
		case 0x2:
			mn = "vsubl"
		case 0x3:
			mn = "vsubw"
		case 0x4:
			mn = "vaddhn"
		case 0x5:
			mn = "vabal"
		case 0x6:
			mn = "vsubhn"
		case 0x7:
			mn = "vabdl"
		case 0x8:
			mn = "vmlal"
		case 0x9:
			mn = "vqdmlal"
		case 0xa:
			mn = "vmlsl"
		case 0xb:
			mn = "vqdmlsl"
		case 0xc, 0xe:
			mn = "vmull"
		case 0xd:
			mn = "vqdmull"
		}
		return mn, fmt.Sprintf("%s %s%d, d%d, d%d", mn, regPrefix, vd, vn, vm), nil
	}

	return "vneon", fmt.Sprintf("vneon 0x%08x", raw), nil
}

// decodeARMExt decodes ARMv7/ARMv8 system, coprocessor, VFP, and Advanced SIMD
// encodings rejected by golang.org/x/arch/arm/armasm.
func decodeARMExt(raw uint32, address uint64) (instruction, bool) {
	condIdx := raw >> 28
	cond := armCondSuffix[condIdx]

	// ARMv8.5-A Speculation Barrier (SB)
	if raw == 0xf57ff070 {
		return instruction{address: address, raw: raw, size: 4, text: "sb", opaque: "sb"}, true
	}

	// ARMv8 SEVL hint
	if raw == 0xe320f005 {
		return instruction{address: address, raw: raw, size: 4, text: "sevl", opaque: "sevl"}, true
	}

	// ARMv8 CRC32 / CRC32C ({B,H,W})
	if raw&0x0f900df0 == 0x01000040 && ((raw>>21)&3) < 3 && condIdx != 0x0f {
		sz := (raw >> 21) & 3
		isC := (raw >> 9) & 1
		mn := "crc32"
		if isC != 0 {
			mn += "c"
		}
		mn += [3]string{"b", "h", "w"}[sz]
		rd := (raw >> 12) & 0x0f
		rn := (raw >> 16) & 0x0f
		rm := raw & 0x0f
		return instruction{
			address:    address,
			raw:        raw,
			size:       4,
			text:       fmt.Sprintf("%s%s %s, %s, %s", mn, cond, armRegName(rd), armRegName(rn), armRegName(rm)),
			opaque:     mn,
			opaqueArgs: []armasm.Arg{armasm.Reg(rd), armasm.Reg(rn), armasm.Reg(rm)},
		}, true
	}

	// ARMv8.2-A FP16 VFMAL / VFMSL (vector & indexed)
	if raw&0xff600f00 == 0xfc200800 {
		mn := "vfmal"
		if raw&(1<<23) != 0 {
			mn = "vfmsl"
		}
		qBit := (raw >> 6) & 1
		vd := (((raw >> 22) & 1) << 4) | ((raw >> 12) & 0x0f)
		vn := (raw >> 16) & 0x0f
		vm := raw & 0x0f
		if qBit != 0 {
			return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("%s.f16 q%d, d%d, d%d", mn, vd>>1, vn, vm), opaque: mn}, true
		}
		return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("%s.f16 d%d, s%d, s%d", mn, vd, vn, vm), opaque: mn}, true
	}
	if raw&0xff600f10 == 0xfe000810 {
		mn := "vfmal"
		if raw&(1<<20) != 0 {
			mn = "vfmsl"
		}
		qBit := (raw >> 6) & 1
		vd := (((raw >> 22) & 1) << 4) | ((raw >> 12) & 0x0f)
		vn := (raw >> 16) & 0x0f
		vm := raw & 0x0f
		if qBit != 0 {
			return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("%s.f16 q%d, d%d, d%d[0]", mn, vd>>1, vn, vm), opaque: mn}, true
		}
		return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("%s.f16 d%d, s%d, s%d[0]", mn, vd, vn, vm), opaque: mn}, true
	}

	// MSR imm / HINT (A8.8.115 / A8.8.52)
	if raw&0x0fb0f000 == 0x0320f000 && condIdx != 0x0f {
		rBit := (raw >> 22) & 1
		mask := (raw >> 16) & 0x0f
		imm12 := raw & 0x0fff
		if rBit == 0 && mask == 0 {
			return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("hint%s #0x%x", cond, imm12&0xff), opaque: "hint"}, true
		}
		psr := "cpsr"
		if rBit != 0 {
			psr = "spsr"
		}
		var fields string
		if mask&8 != 0 {
			fields += "f"
		}
		if mask&4 != 0 {
			fields += "s"
		}
		if mask&2 != 0 {
			fields += "x"
		}
		if mask&1 != 0 {
			fields += "c"
		}
		if fields != "" {
			psr += "_" + fields
		}
		return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("msr%s %s, #0x%x", cond, psr, imm12&0xff), opaque: "msr"}, true
	}

	// MSR reg
	if raw&0x0fb0fff0 == 0x0120f000 && condIdx != 0x0f {
		rBit := (raw >> 22) & 1
		mask := (raw >> 16) & 0x0f
		rm := raw & 0x0f
		psr := "cpsr"
		if rBit != 0 {
			psr = "spsr"
		}
		var fields string
		if mask&8 != 0 {
			fields += "f"
		}
		if mask&4 != 0 {
			fields += "s"
		}
		if mask&2 != 0 {
			fields += "x"
		}
		if mask&1 != 0 {
			fields += "c"
		}
		if fields != "" {
			psr += "_" + fields
		}
		return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("msr%s %s, %s", cond, psr, armRegName(rm)), opaque: "msr", opaqueArgs: []armasm.Arg{armasm.Reg(rm)}}, true
	}

	// MRS
	if raw&0x0fbf0fff == 0x010f0000 && condIdx != 0x0f {
		rBit := (raw >> 22) & 1
		rd := (raw >> 12) & 0x0f
		psr := "cpsr"
		if rBit != 0 {
			psr = "spsr"
		}
		return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("mrs%s %s, %s", cond, armRegName(rd), psr), opaque: "mrs", opaqueArgs: []armasm.Arg{armasm.Reg(rd)}}, true
	}

	// SRSda/db/ia/ib
	if raw&0xfe5fffe0 == 0xf84d0500 {
		pu := (((raw >> 24) & 1) << 1) | ((raw >> 23) & 1)
		mn := [4]string{"srsda", "srsia", "srsdb", "srsib"}[pu]
		wb := ""
		if (raw & (1 << 21)) != 0 {
			wb = "!"
		}
		mode := raw & 0x1f
		return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("%s sp%s, #%d", mn, wb, mode), opaque: mn}, true
	}

	// RFEda/db/ia/ib
	if raw&0xfe50ffff == 0xf8100a00 {
		pu := (((raw >> 24) & 1) << 1) | ((raw >> 23) & 1)
		mn := [4]string{"rfeda", "rfeia", "rfedb", "rfeib"}[pu]
		rn := (raw >> 16) & 0x0f
		wb := ""
		if (raw & (1 << 21)) != 0 {
			wb = "!"
		}
		return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("%s %s%s", mn, armRegName(rn), wb), opaque: mn, opaqueArgs: []armasm.Arg{armasm.Reg(rn)}}, true
	}

	// MCRR / MCRR2 / MRRC / MRRC2 and VFP 64-bit VMOV
	if raw&0x0fe00000 == 0x0c400000 {
		cp := (raw >> 8) & 0x0f
		isRead := (raw & (1 << 20)) != 0
		rt := (raw >> 12) & 0x0f
		rt2 := (raw >> 16) & 0x0f
		if cp == 10 || cp == 11 {
			m := (raw >> 5) & 1
			vm := (m << 4) | (raw & 0x0f)
			text := fmt.Sprintf("vmov%s d%d, %s, %s", cond, vm, armRegName(rt), armRegName(rt2))
			if isRead {
				text = fmt.Sprintf("vmov%s %s, %s, d%d", cond, armRegName(rt), armRegName(rt2), vm)
			}
			return instruction{address: address, raw: raw, size: 4, text: text, opaque: "vmov", opaqueArgs: []armasm.Arg{armasm.Reg(rt), armasm.Reg(rt2)}}, true
		}
		mn := "mcrr"
		if isRead {
			mn = "mrrc"
		}
		if condIdx == 0x0f {
			mn += "2"
		} else {
			mn += cond
		}
		opc1 := (raw >> 4) & 0x0f
		crm := raw & 0x0f
		return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("%s p%d, #%d, %s, %s, c%d", mn, cp, opc1, armRegName(rt), armRegName(rt2), crm), opaque: mn, opaqueArgs: []armasm.Arg{armasm.Reg(rt), armasm.Reg(rt2)}}, true
	}

	// LDC / LDC2 / STC / STC2 and VFP VLDM / VSTM / VPUSH / VPOP / FLDM*X / FSTM*X
	if raw&0x0e000000 == 0x0c000000 {
		cp := (raw >> 8) & 0x0f
		isLoad := (raw & (1 << 20)) != 0
		pBit := (raw >> 24) & 1
		uBit := (raw >> 23) & 1
		dBit := (raw >> 22) & 1
		wBit := (raw >> 21) & 1
		rn := (raw >> 16) & 0x0f
		imm8 := raw & 0xff
		if (cp == 10 || cp == 11) && condIdx != 0x0f {
			vd := (dBit << 4) | ((raw >> 12) & 0x0f)
			if pBit == 1 && uBit == 0 && wBit == 1 && rn == 13 && !isLoad {
				return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("vpush%s %s", cond, neonRegList(vd, imm8/2)), opaque: "vpush", opaqueArgs: []armasm.Arg{armasm.Reg(rn)}}, true
			}
			if pBit == 0 && uBit == 1 && wBit == 1 && rn == 13 && isLoad {
				return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("vpop%s %s", cond, neonRegList(vd, imm8/2)), opaque: "vpop", opaqueArgs: []armasm.Arg{armasm.Reg(rn)}}, true
			}
			dir := "ia"
			if pBit == 1 && uBit == 0 {
				dir = "db"
			}
			wb := ""
			if wBit != 0 {
				wb = "!"
			}
			if cp == 11 && (imm8&1) != 0 {
				mn := "fstm" + dir + "x"
				if isLoad {
					mn = "fldm" + dir + "x"
				}
				return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("%s%s %s%s, %s", mn, cond, armRegName(rn), wb, neonRegList(vd, imm8/2)), opaque: mn, opaqueArgs: []armasm.Arg{armasm.Reg(rn)}}, true
			}
			mn := "vstm" + dir
			if isLoad {
				mn = "vldm" + dir
			}
			return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("%s%s %s%s, %s", mn, cond, armRegName(rn), wb, neonRegList(vd, imm8/2)), opaque: mn, opaqueArgs: []armasm.Arg{armasm.Reg(rn)}}, true
		}
		mn := "stc"
		if isLoad {
			mn = "ldc"
		}
		baseMn := mn
		if condIdx == 0x0f {
			mn += "2"
		}
		if dBit != 0 {
			mn += "l"
		}
		if condIdx != 0x0f {
			mn += cond
		}
		off := int32(imm8 * 4)
		if uBit == 0 {
			off = -off
		}
		crd := (raw >> 12) & 0x0f
		return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("%s p%d, c%d, [%s, #%d]", mn, cp, crd, armRegName(rn), off), opaque: baseMn, opaqueArgs: []armasm.Arg{armasm.Reg(rn)}}, true
	}

	// CDP / CDP2
	if raw&0x0f000010 == 0x0e000000 {
		cp := (raw >> 8) & 0x0f
		if cp != 10 && cp != 11 {
			mn := "cdp"
			if condIdx == 0x0f {
				mn = "cdp2"
			} else {
				mn += cond
			}
			opc1 := (raw >> 20) & 0x0f
			crn := (raw >> 16) & 0x0f
			crd := (raw >> 12) & 0x0f
			opc2 := (raw >> 5) & 0x07
			crm := raw & 0x0f
			return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("%s p%d, #%d, c%d, c%d, c%d, #%d", mn, cp, opc1, crd, crn, crm, opc2), opaque: "cdp"}, true
		}
	}

	// ARMv7 Advanced SIMD load/store (0xf4000000..0xf4ffffff)
	if raw&0xff100000 == 0xf4000000 {
		isLoad := (raw & (1 << 21)) != 0
		isSingle := (raw & (1 << 23)) != 0
		rn := (raw >> 16) & 0x0f
		vd := (((raw >> 22) & 1) << 4) | ((raw >> 12) & 0x0f)
		typ := (raw >> 8) & 0x0f
		size := (raw >> 6) & 0x03
		align := (raw >> 4) & 0x03
		rm := raw & 0x0f
		mn, text, args := decodeNEONLoadStore(isLoad, isSingle, rn, vd, typ, size, align, rm, "")
		return instruction{address: address, raw: raw, size: 4, text: text, opaque: mn, opaqueArgs: args}, true
	}

	// ARMv7 Advanced SIMD data processing (0xf2000000..0xf3ffffff)
	if raw&0xfe000000 == 0xf2000000 {
		mn, text, args := decodeNEONData(raw)
		return instruction{address: address, raw: raw, size: 4, text: text, opaque: mn, opaqueArgs: args}, true
	}

	return instruction{}, false
}

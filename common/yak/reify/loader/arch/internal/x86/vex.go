package x86

import (
	"errors"
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// errTruncatedVector marks a VEX or EVEX encoding cut by the end of the
// region. The caller turns it into an incomplete tail instead of a decode
// error, exactly like a truncated legacy instruction.
var errTruncatedVector = errors.New("truncated vector instruction")

// vectorEncoding describes one VEX or EVEX encoded instruction.
//
// golang.org/x/arch treats 0xc4, 0xc5 and 0x62 as legacy opcodes. It returns a
// different instruction with a different length instead of an error, which
// desynchronizes the rest of the function. Decoding the prefix here keeps the
// instruction stream aligned and reports the operation as an opaque vector
// instruction.
type vectorEncoding struct {
	size    int
	name    string
	width   uint16
	dest    string
	sources []string
	memory  bool
	store   bool
}

// vectorPrefix reports whether the bytes start a VEX or EVEX instruction. In
// 32-bit mode the legacy LES, LDS and BOUND opcodes share these lead bytes, so
// the prefix only applies when the ModRM byte selects a register operand.
func vectorPrefix(mode int, code []byte) bool {
	_, ok := vectorPrefixOffset(mode, code)
	return ok
}

// vectorPrefixOffset reports where the VEX or EVEX prefix starts. An
// address-size override may precede it, which x86asm otherwise reports as an
// unknown opcode.
func vectorPrefixOffset(mode int, code []byte) (int, bool) {
	offset := 0
	for offset < len(code) {
		switch code[offset] {
		case 0x67, 0x2e, 0x36, 0x3e, 0x26, 0x64, 0x65:
			// Address-size and segment overrides precede the VEX prefix.
			offset++
		default:
			goto prefix
		}
	}
prefix:
	if len(code)-offset < 2 {
		return 0, false
	}
	switch code[offset] {
	case 0xc4, 0xc5, 0x62:
	default:
		return 0, false
	}
	if mode == 64 {
		return offset, true
	}
	return offset, code[offset+1]&0xc0 == 0xc0
}

// decodeVector decodes one VEX or EVEX instruction.
func decodeVector(mode int, code []byte, address uint64) (instruction, error) {
	encoding, err := parseVector(mode, code)
	if err != nil {
		return instruction{}, err
	}
	return instruction{address: address, size: encoding.size, vector: encoding}, nil
}

// parseVector decodes the prefix, the opcode and the ModRM byte of one vector
// instruction. The operand semantics stay unmodeled; the width and the register
// names are enough to keep the data flow visible.
func parseVector(mode int, code []byte) (*vectorEncoding, error) {
	var (
		prefix int
		mapID  int
		pp     int
		w      bool
		vvvv   int
		width  uint16
		regExt int
		rmExt  int
		evex   bool
	)
	switch code[0] {
	case 0xc5:
		if len(code) < 2 {
			return nil, fmt.Errorf("%w: VEX prefix", errTruncatedVector)
		}
		prefix = 2
		mapID = 1
		pp = int(code[1] & 0x03)
		vvvv = int(^code[1] >> 3 & 0x0f)
		width = 128
		if code[1]&0x04 != 0 {
			width = 256
		}
		if code[1]&0x80 == 0 {
			regExt = 8
		}
	case 0xc4:
		if len(code) < 3 {
			return nil, fmt.Errorf("%w: VEX prefix", errTruncatedVector)
		}
		prefix = 3
		mapID = int(code[1] & 0x1f)
		pp = int(code[2] & 0x03)
		vvvv = int(^code[2] >> 3 & 0x0f)
		w = code[2]&0x80 != 0
		width = 128
		if code[2]&0x04 != 0 {
			width = 256
		}
		if code[1]&0x80 == 0 {
			regExt = 8
		}
		if code[1]&0x20 == 0 {
			rmExt = 8
		}
	case 0x62:
		if len(code) < 4 {
			return nil, fmt.Errorf("%w: EVEX prefix", errTruncatedVector)
		}
		if mode != 64 {
			return nil, fmt.Errorf("EVEX prefix outside 64-bit mode")
		}
		prefix = 4
		evex = true
		mapID = int(code[1] & 0x07)
		pp = int(code[2] & 0x03)
		w = code[2]&0x80 != 0
		vvvv = int(^code[2] >> 3 & 0x0f)
		if code[2]&0x04 == 0 {
			return nil, fmt.Errorf("EVEX prefix without the fixed bit")
		}
		if code[1]&0x80 == 0 {
			regExt = 8
		}
		if code[1]&0x40 == 0 {
			regExt |= 16
		}
		if code[1]&0x20 == 0 {
			rmExt = 8
		}
		if code[3]&0x08 == 0 {
			vvvv |= 16
		}
		// P2 holds z, L'L, b, V' and aaa; L'L is the vector length.
		switch (code[3] >> 5) & 0x03 {
		case 0:
			width = 128
		case 1:
			width = 256
		default:
			width = 512
		}
	default:
		return nil, fmt.Errorf("not a vector instruction")
	}
	pos := prefix
	if pos >= len(code) {
		return nil, fmt.Errorf("%w: opcode or ModRM", errTruncatedVector)
	}
	opcode := code[pos]
	pos++
	encoding := &vectorEncoding{width: width, name: vectorName(mapID, int(opcode), pp, w, evex)}
	if mapID == 1 && opcode == 0x77 {
		// VZEROUPPER and VZEROALL carry no ModRM byte.
		encoding.size = pos
		return encoding, nil
	}
	if pos >= len(code) {
		return nil, fmt.Errorf("%w: opcode or ModRM", errTruncatedVector)
	}
	modrm := code[pos]
	pos++
	mod := int(modrm >> 6)
	reg := int(modrm>>3&0x07) | regExt
	rm := int(modrm&0x07) | rmExt
	if mod != 3 && modrm&0x07 == 4 {
		if pos >= len(code) {
			return nil, fmt.Errorf("%w: SIB byte", errTruncatedVector)
		}
		base := int(code[pos] & 0x07)
		pos++
		if mod == 0 && base == 5 {
			pos += 4
		}
	}
	switch mod {
	case 0:
		if modrm&0x07 == 5 {
			pos += 4
		}
	case 1:
		pos++
	case 2:
		pos += 4
	}
	if hasImmediate8(mapID, opcode) {
		pos++
	}
	if pos > len(code) {
		return nil, fmt.Errorf("%w: opcode or ModRM", errTruncatedVector)
	}
	encoding.size = pos
	encoding.store = vectorStore(mapID, opcode)
	encoding.memory = mod != 3
	if bmiName, isBMI := bmiIntegerName(mapID, opcode, pp, reg&7, evex); isBMI {
		encoding.name = bmiName
		gprBits := uint16(32)
		if w && mode == 64 {
			gprBits = 64
		}
		encoding.width = gprBits
		// BLSR/BLSMSK/BLSI (map 2, 0xf3) use vvvv as destination and reg as opcode ext.
		if mapID == 2 && opcode == 0xf3 {
			encoding.dest = gprRegisterName(vvvv, gprBits)
			if mod == 3 {
				encoding.sources = append(encoding.sources, gprRegisterName(rm, gprBits))
			}
		} else {
			encoding.dest = gprRegisterName(reg, gprBits)
			if mapID == 2 && opcode == 0xf6 && pp == 3 {
				// MULX r32a, r32b, r/m32: dest1=reg, dest2=vvvv, implicit src=edx/rdx.
				encoding.sources = append(encoding.sources, gprRegisterName(vvvv, gprBits))
				encoding.sources = append(encoding.sources, gprRegisterName(2, gprBits))
			} else if mapID != 3 || opcode != 0xf0 {
				// 3-operand BMI1/BMI2 (ANDN, BZHI, PEXT, PDEP, BEXTR, SHLX, SARX, SHRX)
				// always use vvvv (including vvvv==0 -> eax/rax).
				encoding.sources = append(encoding.sources, gprRegisterName(vvvv, gprBits))
			}
			if mod == 3 {
				encoding.sources = append(encoding.sources, gprRegisterName(rm, gprBits))
			}
		}
		return encoding, nil
	}
	encoding.dest = vectorRegisterName(reg, width)
	if encoding.store {
		// The store forms read ModRM.reg instead of writing it.
		encoding.sources = append(encoding.sources, encoding.dest)
	}
	// Include vvvv even when vvvv == 0 (xmm0/ymm0/zmm0) for non-move vector ops
	// that use VEX.vvvv as a real source operand; pure 2-operand moves/loads/stores
	// leave VEX.vvvv as 1111b (decoded 0).
	if vvvv != 0 || vectorUsesVVVV(mapID, opcode) {
		encoding.sources = append(encoding.sources, vectorRegisterName(vvvv, width))
	}
	if mod == 3 {
		encoding.sources = append(encoding.sources, vectorRegisterName(rm, width))
	}
	return encoding, nil
}

// hasImmediate8 reports whether one vector opcode carries an imm8 operand.
func hasImmediate8(mapID int, opcode byte) bool {
	if mapID == 3 {
		return true
	}
	if mapID != 1 {
		return false
	}
	switch opcode {
	case 0x70, 0x71, 0x72, 0x73, 0xc2, 0xc4, 0xc5, 0xc6:
		return true
	}
	return false
}

// vectorStore reports whether the ModRM register operand is a source, not a
// destination: the store forms write memory.
func vectorStore(mapID int, opcode byte) bool {
	if mapID != 1 {
		return false
	}
	switch opcode {
	case 0x11, 0x13, 0x17, 0x29, 0x2b, 0x7f, 0xe7:
		return true
	}
	return false
}

// vectorName returns the mnemonic of one vector opcode. Only the opcodes that
// compiled binaries use carry a name; everything else keeps the map and the
// opcode so the instruction stays traceable.
func vectorName(mapID int, opcode, pp int, w bool, evex bool) string {
	if mapID == 1 && opcode == 0x77 && pp == 0 {
		if w {
			return "vzeroall"
		}
		return "vzeroupper"
	}
	if mapID == 2 && opcode == 0xcf {
		return "gf2p8mulb"
	}
	if mapID == 3 && (opcode == 0xce || opcode == 0xcf) {
		if opcode == 0xcf {
			return "gf2p8affineinvqb"
		}
		return "gf2p8affineqb"
	}
	if opcode == 0x6f || opcode == 0x7f {
		// The mandatory prefix selects the aligned form. EVEX splits the forms
		// further by element size, which the W bit records.
		name := "vmovdqu"
		if pp == 1 {
			name = "vmovdqa"
		}
		if evex {
			name += "64"
		}
		if opcode == 0x7f {
			name += ".store"
		}
		return name
	}
	if mapID == 2 && pp == 1 {
		if name, ok := fma3Name(byte(opcode), w); ok {
			return name
		}
	}
	ppSuffix := func(ps, pd, ss, sd string) string {
		switch pp {
		case 0:
			return ps
		case 1:
			return pd
		case 2:
			return ss
		default:
			return sd
		}
	}
	switch mapID {
	case 1:
		switch opcode {
		case 0x10, 0x11:
			return ppSuffix("vmovups", "vmovupd", "vmovss", "vmovsd")
		case 0x28, 0x29:
			return ppSuffix("vmovaps", "vmovapd", "vmovaps", "vmovapd")
		case 0x2a:
			return ppSuffix("vcvtpi2ps", "vcvtpi2pd", "vcvtsi2ss", "vcvtsi2sd")
		case 0x2c:
			return ppSuffix("vcvttps2pi", "vcvttpd2pi", "vcvttss2si", "vcvttsd2si")
		case 0x2d:
			return ppSuffix("vcvtps2pi", "vcvtpd2pi", "vcvtss2si", "vcvtsd2si")
		case 0x54:
			return ppSuffix("vandps", "vandpd", "vandps", "vandpd")
		case 0x55:
			return ppSuffix("vandnps", "vandnpd", "vandnps", "vandnpd")
		case 0x56:
			return ppSuffix("vorps", "vorpd", "vorps", "vorpd")
		case 0x57:
			return ppSuffix("vxorps", "vxorpd", "vxorps", "vxorpd")
		case 0x58:
			return ppSuffix("vaddps", "vaddpd", "vaddss", "vaddsd")
		case 0x59:
			return ppSuffix("vmulps", "vmulpd", "vmulss", "vmulsd")
		case 0x5a:
			return ppSuffix("vcvtps2pd", "vcvtpd2ps", "vcvtss2sd", "vcvtsd2ss")
		case 0x5b:
			return ppSuffix("vcvtdq2ps", "vcvtps2dq", "vcvttps2dq", "vcvtdq2ps")
		case 0x5c:
			return ppSuffix("vsubps", "vsubpd", "vsubss", "vsubsd")
		case 0x5e:
			return ppSuffix("vdivps", "vdivpd", "vdivss", "vdivsd")
		case 0x70:
			switch pp {
			case 1:
				return "vpshufd"
			case 2:
				return "vpshufhw"
			case 3:
				return "vpshuflw"
			}
		case 0x74:
			return "vpcmpeqb"
		case 0x75:
			return "vpcmpeqw"
		case 0x76:
			return "vpcmpeqd"
		case 0x90, 0x91, 0x92, 0x93, 0x98, 0x99:
			switch pp {
			case 0:
				if w {
					return "kmovq"
				}
				return "kmovw"
			case 1:
				if w {
					return "kmovd"
				}
				return "kmovb"
			case 2:
				if w {
					return "kmovd"
				}
				return "kmovb"
			case 3:
				if w {
					return "kmovq"
				}
				return "kmovd"
			}
		case 0xc2:
			return ppSuffix("vcmpps", "vcmppd", "vcmpss", "vcmpsd")
		case 0xc6:
			return ppSuffix("vshufps", "vshufpd", "vshufps", "vshufpd")
		case 0xd4:
			return "vpaddq"
		case 0xd5:
			return "vpmullw"
		case 0xdb:
			return "vpand"
		case 0xe6:
			return ppSuffix("vcvtdq2pd", "vcvttpd2dq", "vcvtdq2pd", "vcvtpd2dq")
		case 0xeb:
			return "vpor"
		case 0xef:
			return "vpxor"
		case 0xf4:
			return "vpmuludq"
		case 0xf8:
			return "vpsubb"
		case 0xf9:
			return "vpsubw"
		case 0xfa:
			return "vpsubd"
		case 0xfb:
			return "vpsubq"
		case 0xfc:
			return "vpaddb"
		case 0xfd:
			return "vpaddw"
		case 0xfe:
			return "vpaddd"
		}
	case 2:
		if pp == 1 {
			switch opcode {
			case 0x00:
				return "vpshufb"
			case 0x18:
				return "vbroadcastss"
			case 0x19:
				return "vbroadcastsd"
			case 0x20:
				return "vpmovsxbw"
			case 0x21:
				return "vpmovsxbd"
			case 0x22:
				return "vpmovsxbq"
			case 0x23:
				return "vpmovsxwd"
			case 0x24:
				return "vpmovsxwq"
			case 0x25:
				return "vpmovsxdq"
			case 0x30:
				return "vpmovzxbw"
			case 0x31:
				return "vpmovzxbd"
			case 0x32:
				return "vpmovzxbq"
			case 0x33:
				return "vpmovzxwd"
			case 0x34:
				return "vpmovzxwq"
			case 0x35:
				return "vpmovzxdq"
			case 0x40:
				return "vpmulld"
			case 0x58:
				return "vpbroadcastd"
			case 0x59:
				return "vpbroadcastq"
			case 0x78:
				return "vpbroadcastb"
			case 0x79:
				return "vpbroadcastw"
			}
		}
	}
	return fmt.Sprintf("vex.%d.%02x", mapID, opcode)
}

func fma3Name(opcode byte, w bool) (string, bool) {
	// Intel SDM Vol. 2: VEX.66.0F38 (map 2, pp 1), W=0 selects ps/ss and W=1 selects pd/sd.
	var base string
	var scalar bool
	switch opcode {
	case 0x96:
		base = "vfmaddsub132"
	case 0x97:
		base = "vfmsubadd132"
	case 0x98:
		base = "vfmadd132"
	case 0x99:
		base, scalar = "vfmadd132", true
	case 0x9a:
		base = "vfmsub132"
	case 0x9b:
		base, scalar = "vfmsub132", true
	case 0x9c:
		base = "vfnmadd132"
	case 0x9d:
		base, scalar = "vfnmadd132", true
	case 0x9e:
		base = "vfnmsub132"
	case 0x9f:
		base, scalar = "vfnmsub132", true
	case 0xa6:
		base = "vfmaddsub213"
	case 0xa7:
		base = "vfmsubadd213"
	case 0xa8:
		base = "vfmadd213"
	case 0xa9:
		base, scalar = "vfmadd213", true
	case 0xaa:
		base = "vfmsub213"
	case 0xab:
		base, scalar = "vfmsub213", true
	case 0xac:
		base = "vfnmadd213"
	case 0xad:
		base, scalar = "vfnmadd213", true
	case 0xae:
		base = "vfnmsub213"
	case 0xaf:
		base, scalar = "vfnmsub213", true
	case 0xb6:
		base = "vfmaddsub231"
	case 0xb7:
		base = "vfmsubadd231"
	case 0xb8:
		base = "vfmadd231"
	case 0xb9:
		base, scalar = "vfmadd231", true
	case 0xba:
		base = "vfmsub231"
	case 0xbb:
		base, scalar = "vfmsub231", true
	case 0xbc:
		base = "vfnmadd231"
	case 0xbd:
		base, scalar = "vfnmadd231", true
	case 0xbe:
		base = "vfnmsub231"
	case 0xbf:
		base, scalar = "vfnmsub231", true
	default:
		return "", false
	}
	if scalar {
		if w {
			return base + "sd", true
		}
		return base + "ss", true
	}
	if w {
		return base + "pd", true
	}
	return base + "ps", true
}

// bmiIntegerName recognizes VEX-encoded BMI1/BMI2 integer GPR instructions so
// their operands are named as GPRs (eax..r15d / rax..r15) rather than xmm0..15.
func bmiIntegerName(mapID int, opcode byte, pp, regExt int, evex bool) (string, bool) {
	if evex {
		return "", false
	}
	switch mapID {
	case 2: // 0F 38
		switch opcode {
		case 0xf2:
			if pp == 0 {
				return "andn", true
			}
		case 0xf3:
			if pp == 0 {
				switch regExt {
				case 1:
					return "blsr", true
				case 2:
					return "blsmsk", true
				case 3:
					return "blsi", true
				}
			}
		case 0xf5:
			switch pp {
			case 0:
				return "bzhi", true
			case 2:
				return "pext", true
			case 3:
				return "pdep", true
			}
		case 0xf6:
			if pp == 3 {
				return "mulx", true
			}
		case 0xf7:
			switch pp {
			case 0:
				return "bextr", true
			case 1:
				return "shlx", true
			case 2:
				return "sarx", true
			case 3:
				return "shrx", true
			}
		}
	case 3: // 0F 3A
		if opcode == 0xf0 && pp == 3 {
			return "rorx", true
		}
	}
	return "", false
}

func vectorUsesVVVV(mapID int, opcode byte) bool {
	if mapID == 1 {
		switch opcode {
		case 0x10, 0x11, 0x28, 0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, 0x2f,
			0x50, 0x51, 0x52, 0x53, 0x5a, 0x5b, 0x6e, 0x6f, 0x70, 0x7e, 0x7f,
			0xd7, 0xe6, 0xe7:
			return false
		}
		return true
	}
	return false
}

var gprNames32 = [16]string{
	"eax", "ecx", "edx", "ebx", "esp", "ebp", "esi", "edi",
	"r8d", "r9d", "r10d", "r11d", "r12d", "r13d", "r14d", "r15d",
}

var gprNames64 = [16]string{
	"rax", "rcx", "rdx", "rbx", "rsp", "rbp", "rsi", "rdi",
	"r8", "r9", "r10", "r11", "r12", "r13", "r14", "r15",
}

func gprRegisterName(index int, width uint16) string {
	idx := index & 15
	if width == 64 {
		return gprNames64[idx]
	}
	return gprNames32[idx]
}

// vectorRegisterName returns the vector register name of one register index.
func vectorRegisterName(index int, width uint16) string {
	prefix := "xmm"
	switch width {
	case 256:
		prefix = "ymm"
	case 512:
		prefix = "zmm"
	}
	return fmt.Sprintf("%s%d", prefix, index)
}

// liftVector lifts one VEX or EVEX instruction as an opaque vector operation.
func (l *lifter) liftVector(ins instruction) {
	encoding := ins.vector
	operands := []core.Operand{symbolOperand("x86." + encoding.name)}
	var results []core.Value
	effects := core.EffectUnknown
	if encoding.dest != "" && !encoding.store {
		value := l.newValue(core.TypeInteger, encoding.width)
		results = append(results, value)
		operands = append(operands, core.Operand{Kind: core.OperandRegister, Type: value.Type, Name: encoding.dest})
		effects |= core.EffectWriteRegister
	}
	for _, name := range encoding.sources {
		operands = append(operands, core.Operand{
			Kind: core.OperandRegister,
			Type: core.ValueType{Kind: core.TypeInteger, Bits: encoding.width},
			Name: name,
		})
		effects |= core.EffectReadRegister
	}
	if encoding.memory {
		effects |= core.EffectReadMemory
		if encoding.store {
			effects |= core.EffectWriteMemory
		}
	}
	l.emit(core.OpIntrinsic, operands, results, nil, effects, ins.address)
}

// vectorText renders one VEX or EVEX instruction for the disassembly view.
func vectorText(encoding *vectorEncoding) string {
	parts := make([]string, 0, len(encoding.sources)+2)
	if encoding.dest != "" && !encoding.store {
		parts = append(parts, encoding.dest)
	}
	parts = append(parts, encoding.sources...)
	if encoding.memory {
		parts = append(parts, "[memory]")
	}
	if len(parts) == 0 {
		return encoding.name
	}
	return encoding.name + " " + strings.Join(parts, ", ")
}

package x86

import (
	"golang.org/x/arch/x86/x86asm"
)

// legacyOpaque decodes legacy-encoded instructions that the x86asm tables do
// not know. Unlike VEX and EVEX, these lead with ordinary prefixes, so x86asm
// consumes them itself: MOVBE, RDSEED and PREFETCHW come back as an
// "unrecognized instruction" error, while the SHA, ADCX and ADOX groups come
// back as a zero opcode with a one-byte length. Either answer desynchronizes the
// rest of the function, so the length and the operand roles are decoded here and
// the instruction is lifted as an opaque operation.
func legacyOpaque(profile Profile, code []byte) *vectorEncoding {
	pos, rex, has66, hasF2, hasF3, ok := scanLegacyPrefixes(profile, code)
	if !ok || pos >= len(code) || code[pos] != 0x0f {
		return nil
	}
	pos++
	if pos >= len(code) {
		return nil
	}
	mapID := 0
	switch code[pos] {
	case 0x38, 0x3a:
		mapID = int(code[pos])
		pos++
	}
	if pos >= len(code) {
		return nil
	}
	opcode := code[pos]
	pos++

	switch {
	case mapID == 0 && opcode == 0xc7:
		return legacyRandom(profile, code, pos, rex, has66, hasF2, hasF3)
	case mapID == 0 && opcode == 0x0d:
		return legacyPrefetch(code, pos)
	case mapID == 0 && opcode == 0x1e && hasF3:
		return legacyReadShadowStack(profile, code, pos, rex)
	case mapID == 0 && opcode == 0x01 && hasF3:
		return legacyShadowStackControl(code, pos)
	case mapID == 0 && opcode == 0xae && hasF3:
		return legacyShadowStackAE(profile, code, pos, rex)
	case mapID == 0 && (opcode == 0xa6 || opcode == 0xa7) && hasF3:
		return legacyPadlock(profile, code, pos, opcode)
	case mapID == 0 && opcode == 0x01:
		return legacyMonitorx(code, pos)
	case mapID == 0x38 && opcode == 0xcf && has66:
		return legacyGFNI(profile, code, pos, rex, "gf2p8mulb", false)
	case mapID == 0x38:
		return legacy0F38(profile, code, pos, opcode, rex, has66, hasF2, hasF3)
	case mapID == 0x3a && (opcode == 0xce || opcode == 0xcf) && has66:
		name := "gf2p8affineqb"
		if opcode == 0xcf {
			name = "gf2p8affineinvqb"
		}
		return legacyGFNI(profile, code, pos, rex, name, true)
	case mapID == 0x3a && opcode == 0xcc:
		// SHA1RNDS4 has no mandatory prefix; 66 is tolerated by assemblers.
		return legacySHA(profile, code, pos, rex, "sha1rnds4", true)
	}
	return nil
}

// scanLegacyPrefixes walks the prefix run in front of the 0F opcode and reports
// the first opcode position and the REX byte, when present.
func scanLegacyPrefixes(profile Profile, code []byte) (pos int, rex byte, has66, hasF2, hasF3, ok bool) {
	for pos < len(code) {
		switch b := code[pos]; b {
		case 0x66:
			has66 = true
		case 0xf2:
			hasF2 = true
		case 0xf3:
			hasF3 = true
		case 0x67, 0x2e, 0x36, 0x3e, 0x26, 0x64, 0x65:
			// Address-size and segment overrides do not change the length.
		default:
			if b >= 0x40 && b <= 0x4f && profile.Mode == 64 {
				rex = b
			} else {
				return pos, rex, has66, hasF2, hasF3, true
			}
		}
		pos++
	}
	return pos, rex, has66, hasF2, hasF3, false
}

// legacy0F38 decodes the 0F 38 map entries this package handles.
func legacy0F38(profile Profile, code []byte, pos int, opcode byte, rex byte, has66, hasF2, hasF3 bool) *vectorEncoding {
	if opcode >= 0xc8 && opcode <= 0xcd {
		names := map[byte]string{
			0xc8: "sha1nexte",
			0xc9: "sha1msg1",
			0xca: "sha1msg2",
			0xcb: "sha256rnds2",
			0xcc: "sha256msg1",
			0xcd: "sha256msg2",
		}
		return legacySHA(profile, code, pos, rex, names[opcode], false)
	}
	if !has66 && !hasF2 && !hasF3 && (opcode == 0xf0 || opcode == 0xf1) {
		return legacyMovBE(profile, code, pos, opcode, rex)
	}
	if opcode == 0xf6 && (has66 || hasF3) {
		name := "adcx"
		if hasF3 {
			name = "adox"
		}
		return legacyGPRPair(profile, code, pos, name, rex)
	}
	if has66 && opcode == 0xf8 {
		return legacyMovDir64B(profile, code, pos)
	}
	if !has66 && !hasF2 && !hasF3 && opcode == 0xf9 {
		return legacyMovDirI(profile, code, pos, rex)
	}
	if !has66 && !hasF2 && !hasF3 && opcode == 0xf6 {
		// WRSS/WRSSQ writes the shadow stack; the store form is opaque.
		return legacyGPRStore(profile, code, pos, rex, "wrss")
	}
	return nil
}

// legacyGFNI decodes the GFNI three-byte forms. x86asm does not know them, and
// the affine forms carry an imm8 matrix selector that fixes the length.
func legacyGFNI(profile Profile, code []byte, pos int, rex byte, name string, imm8 bool) *vectorEncoding {
	size, mod, reg, rm, ok := legacyModRM(code, pos)
	if !ok {
		return nil
	}
	if imm8 {
		if size >= len(code) {
			return nil
		}
		size++
	}
	encoding := &vectorEncoding{size: size, name: name, width: 128}
	encoding.dest = vectorRegisterName(reg+rexR(rex), 128)
	if mod == 3 {
		encoding.sources = append(encoding.sources, vectorRegisterName(rm+rexB(rex), 128))
	} else {
		encoding.memory = true
	}
	return encoding
}

// xopOpaque decodes one XOP instruction. XOP replaces the 0F map byte with 8F:
// the second byte holds the inverted R/X/B extension bits and a map id of 8,
// 9 or 10, and the third byte mirrors the VEX byte with W, vvvv, L and pp.
// Only the map 8 forms that compiled binaries use carry a full model; the
// rest stay opaque but keep their length.
func xopOpaque(profile Profile, code []byte) *vectorEncoding {
	offset := 0
	for offset < len(code) && code[offset] == 0x67 {
		offset++
	}
	if offset+4 > len(code) || code[offset] != 0x8f {
		return nil
	}
	mapByte := code[offset+1]
	mapID := int(mapByte & 0x1f)
	if mapID < 8 || mapID > 10 {
		// 8F /0 is POP r/m; the map ids that XOP uses cannot encode that form.
		return nil
	}
	if mapByte&0x38 == 0 {
		return nil
	}
	fields := code[offset+2]
	if fields&0x80 != 0 || fields&0x04 != 0 {
		// The 64-bit operand and 256-bit forms are not used by the corpus.
		return nil
	}
	pos := offset + 3
	opcode := code[pos]
	pos++
	regExt, rmExt := 0, 0
	if mapByte&0x80 == 0 {
		regExt = 8
	}
	if mapByte&0x20 == 0 {
		rmExt = 8
	}
	var name string
	imm8 := false
	switch {
	case mapID == 8 && opcode >= 0xc0 && opcode <= 0xc3:
		name = [...]string{"vprotb", "vprotw", "vprotd", "vprotq"}[opcode-0xc0]
		imm8 = true
	case mapID == 8 && xopAccumulate[opcode] != "":
		// The VPMAC family takes four operands: the is4 byte selects the
		// fourth register. The length still ends after that byte.
		name = xopAccumulate[opcode]
		imm8 = true
	default:
		return nil
	}
	size, mod, reg, rm, ok := legacyModRM(code, pos)
	if !ok {
		return nil
	}
	if imm8 {
		if size >= len(code) {
			return nil
		}
		size++
	}
	encoding := &vectorEncoding{size: size, name: name, width: 128}
	encoding.dest = vectorRegisterName(reg+regExt, 128)
	if mod == 3 {
		encoding.sources = append(encoding.sources, vectorRegisterName(rm+rmExt, 128))
	} else {
		encoding.memory = true
	}
	return encoding
}

// xopAccumulate names the map 8 multiply-accumulate and permute forms. Every
// one of them carries an is4 byte.
var xopAccumulate = map[byte]string{
	0x85: "vpmacssww",
	0x86: "vpmacsswd",
	0x87: "vpmacssdql",
	0x8e: "vpmacssdd",
	0x8f: "vpmacssdqh",
	0x95: "vpmacsww",
	0x96: "vpmacswd",
	0x97: "vpmacsdql",
	0x9e: "vpmacsdd",
	0x9f: "vpmacsdqh",
	0xa2: "vpcmov",
	0xa3: "vpperm",
	0xa6: "vpmadcsswd",
	0xa7: "vpmadcswd",
	0xcc: "vpshlb",
	0xcd: "vpshlw",
	0xce: "vpshld",
	0xcf: "vpshlq",
	0xec: "vpshab",
	0xed: "vpshaw",
	0xee: "vpshad",
	0xef: "vpshaq",
}

// legacyMonitorx decodes the AMD monitor group that x86asm lacks:
// MONITORX, MWAITX, CLZERO and RDPRU.
func legacyMonitorx(code []byte, pos int) *vectorEncoding {
	if pos >= len(code) || code[pos]>>6 != 3 {
		return nil
	}
	names := map[byte]string{0xfa: "monitorx", 0xfb: "mwaitx", 0xfc: "clzero", 0xfd: "rdpru"}
	name := names[code[pos]]
	if name == "" {
		return nil
	}
	return &vectorEncoding{size: pos + 1, name: name, width: 128}
}

// legacyGroup1Byte decodes the 0x82 alias of the 0x80 group, which 32-bit
// code uses for the immediate forms.
func legacyGroup1Byte(profile Profile, code []byte, pos int, rex byte) *vectorEncoding {
	size, mod, reg, rm, ok := legacyModRM(code, pos)
	if !ok || size >= len(code) {
		return nil
	}
	names := [...]string{"add", "or", "adc", "sbb", "and", "sub", "xor", "cmp"}
	encoding := &vectorEncoding{size: size + 1, name: names[reg]}
	if mod == 3 {
		if name, ok := legacyGPRName(profile, rm+rexB(rex), 8); ok {
			encoding.sources = append(encoding.sources, name)
		}
	} else {
		encoding.memory = true
	}
	return encoding
}

// legacyPadlock decodes the VIA PadLock ACE forms that OpenSSL emits behind an
// F3 prefix: rep xsha1/xsha256/montmul (0F A6) and rep xcrypt*/xstore (0F A7).
// All operands are implicit, so only the length and the name matter.
func legacyPadlock(profile Profile, code []byte, pos int, opcode byte) *vectorEncoding {
	if pos >= len(code) || code[pos]>>6 != 3 {
		return nil
	}
	reg := int(code[pos] >> 3 & 0x07)
	name := ""
	if opcode == 0xa6 {
		switch reg {
		case 0:
			name = "montmul"
		case 1:
			name = "xsha1"
		case 2:
			name = "xsha256"
		}
	} else {
		switch reg {
		case 0:
			name = "xstore"
		case 1:
			name = "xcrypt-ecb"
		case 2:
			name = "xcrypt-cbc"
		case 3:
			name = "xcrypt-cfb"
		case 4:
			name = "xcrypt-ofb"
		case 5:
			name = "xcrypt-ctr"
		}
	}
	if name == "" {
		return nil
	}
	return &vectorEncoding{size: pos + 1, name: name, width: 128}
}

// legacyModRM parses a ModRM byte, its SIB byte and displacement and returns the
// encoded register indices. The length follows the 32-bit and 64-bit rules; the
// address-size override only changes whether a base register or RIP is used.
func legacyModRM(code []byte, pos int) (size, mod, reg, rm int, ok bool) {
	if pos >= len(code) {
		return 0, 0, 0, 0, false
	}
	modrm := code[pos]
	pos++
	mod = int(modrm >> 6)
	reg = int(modrm >> 3 & 0x07)
	rm = int(modrm & 0x07)
	if mod != 3 && rm == 4 {
		if pos >= len(code) {
			return 0, 0, 0, 0, false
		}
		sib := code[pos]
		pos++
		if mod == 0 && int(sib&0x07) == 5 {
			pos += 4
		}
	}
	switch mod {
	case 0:
		if rm == 5 {
			pos += 4
		}
	case 1:
		pos++
	case 2:
		pos += 4
	}
	if pos > len(code) {
		return 0, 0, 0, 0, false
	}
	return pos, mod, reg, rm, true
}

func rexR(rex byte) int {
	if rex&0x04 != 0 {
		return 8
	}
	return 0
}

func rexB(rex byte) int {
	if rex&0x01 != 0 {
		return 8
	}
	return 0
}

func rexW(rex byte) bool { return rex&0x08 != 0 }

// legacyGPRName returns the register name of one encoding index at a width.
func legacyGPRName(profile Profile, index int, bits uint16) (string, bool) {
	if profile.Mode != 64 && index >= 8 {
		return "", false
	}
	var base x86asm.Reg
	switch bits {
	case 64:
		base = x86asm.RAX
	case 32:
		base = x86asm.EAX
	case 16:
		base = x86asm.AX
	case 8:
		base = x86asm.AL
	default:
		return "", false
	}
	return lowerRegName(base + x86asm.Reg(index)), true
}

// lowerRegName renders an x86asm register name in the lower-case spelling the
// LowIR register model uses.
func lowerRegName(reg x86asm.Reg) string {
	name := reg.String()
	lower := []byte(name)
	for i := 0; i < len(lower); i++ {
		if lower[i] >= 'A' && lower[i] <= 'Z' {
			lower[i] += 'a' - 'A'
		}
	}
	return string(lower)
}

// legacyGPRPair decodes a two-operand GPR instruction: ADCX and ADOX.
func legacyGPRPair(profile Profile, code []byte, pos int, name string, rex byte) *vectorEncoding {
	size, mod, reg, rm, ok := legacyModRM(code, pos)
	if !ok {
		return nil
	}
	bits := uint16(32)
	if rexW(rex) {
		bits = 64
	}
	destination, ok := legacyGPRName(profile, reg+rexR(rex), bits)
	if !ok {
		return nil
	}
	encoding := &vectorEncoding{size: size, name: name, width: bits, dest: destination}
	if mod == 3 {
		source, ok := legacyGPRName(profile, rm+rexB(rex), bits)
		if !ok {
			return nil
		}
		encoding.sources = append(encoding.sources, source)
	} else {
		encoding.memory = true
	}
	return encoding
}

// legacyMovBE decodes MOVBE load (0xf0) and store (0xf1) forms.
func legacyMovBE(profile Profile, code []byte, pos int, opcode byte, rex byte) *vectorEncoding {
	size, mod, reg, rm, ok := legacyModRM(code, pos)
	if !ok {
		return nil
	}
	bits := uint16(32)
	if rexW(rex) {
		bits = 64
	}
	register, ok := legacyGPRName(profile, reg+rexR(rex), bits)
	if !ok {
		return nil
	}
	encoding := &vectorEncoding{size: size, name: "movbe", width: bits}
	if opcode == 0xf0 {
		encoding.dest = register
		if mod == 3 {
			source, ok := legacyGPRName(profile, rm+rexB(rex), bits)
			if !ok {
				return nil
			}
			encoding.sources = append(encoding.sources, source)
		} else {
			encoding.memory = true
		}
		return encoding
	}
	// The store form reads ModRM.reg and writes memory.
	encoding.name = "movbe.store"
	encoding.store = true
	encoding.sources = append(encoding.sources, register)
	encoding.memory = mod != 3
	return encoding
}

// legacySHA decodes one SHA-NI instruction. The registers are xmm; SHA1RNDS4
// carries an imm8 that stays unmodeled because the operation is opaque anyway.
func legacySHA(profile Profile, code []byte, pos int, rex byte, name string, imm8 bool) *vectorEncoding {
	size, mod, reg, rm, ok := legacyModRM(code, pos)
	if !ok {
		return nil
	}
	encoding := &vectorEncoding{size: size, name: name, width: 128}
	encoding.dest = vectorRegisterName(reg+rexR(rex), 128)
	if mod == 3 {
		encoding.sources = append(encoding.sources, vectorRegisterName(rm+rexB(rex), 128))
	} else {
		encoding.memory = true
	}
	if name == "sha256rnds2" {
		// The message schedule lives in xmm0 and is read implicitly.
		encoding.sources = append(encoding.sources, "xmm0")
	}
	if imm8 {
		if encoding.size >= len(code) {
			return nil
		}
		encoding.size++
	}
	return encoding
}

// legacyRandom decodes RDSEED (0F C7 /7). RDRAND is decoded by x86asm, so only
// the missing form takes this path.
func legacyRandom(profile Profile, code []byte, pos int, rex byte, has66, hasF2, hasF3 bool) *vectorEncoding {
	if hasF2 {
		return nil
	}
	size, mod, reg, rm, ok := legacyModRM(code, pos)
	if hasF3 {
		// RDPID shares 0F C7 /7 with RDSEED and writes the r/m register.
		if !ok || mod != 3 || reg != 7 {
			return nil
		}
		bits := uint16(32)
		if rexW(rex) {
			bits = 64
		}
		name, valid := legacyGPRName(profile, rm+rexB(rex), bits)
		if !valid {
			return nil
		}
		return &vectorEncoding{size: size, name: "rdpid", width: bits, dest: name}
	}
	if !ok || mod != 3 || reg != 7 {
		return nil
	}
	// The destination is the r/m field; the reg field selects the opcode.
	bits := uint16(profile.Bits)
	if rexW(rex) {
		bits = 64
	} else if profile.Mode == 64 {
		bits = 32
	}
	if has66 {
		bits = 16
	}
	destination, ok := legacyGPRName(profile, rm+rexB(rex), bits)
	if !ok {
		return nil
	}
	return &vectorEncoding{size: size, name: "rdseed", width: bits, dest: destination}
}

// legacyPrefetch decodes PREFETCHW (0F 0D /r), a hint with no observable result.
func legacyPrefetch(code []byte, pos int) *vectorEncoding {
	size, mod, _, _, ok := legacyModRM(code, pos)
	if !ok {
		return nil
	}
	return &vectorEncoding{size: size, name: "prefetchw", width: 64, memory: mod != 3}
}

// legacyMovDir64B decodes the 66 0F 38 F8 form: a 64-byte memory-to-memory move.
func legacyMovDir64B(profile Profile, code []byte, pos int) *vectorEncoding {
	size, mod, reg, _, ok := legacyModRM(code, pos)
	if !ok {
		return nil
	}
	bits := uint16(64)
	if profile.Mode != 64 {
		bits = 32
	}
	destination, ok := legacyGPRName(profile, reg, bits)
	if !ok {
		return nil
	}
	return &vectorEncoding{size: size, name: "movdir64b", width: bits, dest: destination, memory: mod != 3}
}

// legacyMovDirI decodes 0F 38 F9: one 32-bit or 64-bit store.
func legacyMovDirI(profile Profile, code []byte, pos int, rex byte) *vectorEncoding {
	size, mod, reg, _, ok := legacyModRM(code, pos)
	if !ok {
		return nil
	}
	bits := uint16(32)
	if rexW(rex) {
		bits = 64
	}
	source, ok := legacyGPRName(profile, reg+rexR(rex), bits)
	if !ok {
		return nil
	}
	return &vectorEncoding{size: size, name: "movdiri", width: bits, store: true, sources: []string{source}, memory: mod != 3}
}

// legacyReadShadowStack decodes RDSSPD/RDSSPQ (F3 0F 1E /1), which reads the
// shadow stack pointer into a GPR. The control-protection instructions appear
// in glibc and Go runtimes built with CET support.
func legacyReadShadowStack(profile Profile, code []byte, pos int, rex byte) *vectorEncoding {
	size, mod, reg, rm, ok := legacyModRM(code, pos)
	if !ok || mod != 3 || reg != 1 {
		return nil
	}
	bits := uint16(32)
	if rexW(rex) {
		bits = 64
	}
	destination, ok := legacyGPRName(profile, rm+rexB(rex), bits)
	if !ok {
		return nil
	}
	return &vectorEncoding{size: size, name: "rdssp", width: bits, dest: destination}
}

// legacyShadowStackControl decodes SAVEPREVSSP, SETSSBSY and RSTORSSP, which
// all live in the F3 0F 01 /5 group.
func legacyShadowStackControl(code []byte, pos int) *vectorEncoding {
	size, mod, reg, rm, ok := legacyModRM(code, pos)
	if !ok || reg != 5 {
		return nil
	}
	name := "rstorssp"
	memory := mod != 3
	switch {
	case mod == 3 && rm == 2:
		name = "saveprevssp"
		memory = false
	case mod == 3 && rm == 0:
		name = "setssbsy"
		memory = false
	}
	return &vectorEncoding{size: size, name: name, width: 64, memory: memory}
}

// legacyShadowStackAE decodes the F3 0F AE group: FSGSBASE access, shadow-stack
// pushes and CLRSSBSY. The register forms write or read one GPR.
func legacyShadowStackAE(profile Profile, code []byte, pos int, rex byte) *vectorEncoding {
	size, mod, reg, rm, ok := legacyModRM(code, pos)
	if !ok {
		return nil
	}
	bits := uint16(profile.Bits)
	if rexW(rex) {
		bits = 64
	} else if profile.Mode == 64 {
		bits = 32
	}
	name := ""
	write := false
	switch reg {
	case 0:
		name, write = "rdfsbase", true
	case 1:
		name, write = "rdgsbase", true
	case 2:
		name, write = "wrfsbase", false
	case 3:
		name, write = "wrgsbase", false
	case 4:
		// PTWRITE reads a GPR or memory operand.
		return &vectorEncoding{size: size, name: "ptwrite", width: bits, memory: mod != 3}
	case 5:
		if mod != 3 {
			return nil
		}
		name = "incssp"
		write = false
	case 6:
		return &vectorEncoding{size: size, name: "clrssbsy", width: bits, memory: true}
	default:
		return nil
	}
	register, ok := legacyGPRName(profile, rm+rexB(rex), bits)
	if !ok {
		return nil
	}
	encoding := &vectorEncoding{size: size, name: name, width: bits}
	if write {
		encoding.dest = register
	} else {
		encoding.sources = append(encoding.sources, register)
	}
	return encoding
}

// legacyGPRStore decodes an instruction that reads ModRM.reg and writes memory,
// used by WRSS/WRSSQ.
func legacyGPRStore(profile Profile, code []byte, pos int, rex byte, name string) *vectorEncoding {
	size, mod, reg, _, ok := legacyModRM(code, pos)
	if !ok {
		return nil
	}
	bits := uint16(32)
	if rexW(rex) {
		bits = 64
	}
	source, ok := legacyGPRName(profile, reg+rexR(rex), bits)
	if !ok {
		return nil
	}
	return &vectorEncoding{size: size, name: name, width: bits, store: true, sources: []string{source}, memory: mod != 3}
}

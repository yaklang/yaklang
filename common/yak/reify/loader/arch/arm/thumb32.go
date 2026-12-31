package arm

import (
	"golang.org/x/arch/arm/armasm"
)

// decodeThumb32 decodes one 32-bit Thumb-2 instruction. The encoding is split by
// the top five bits of the first halfword into three groups; each group is
// decoded by the sub-opcode field that follows.
func decodeThumb32(first, second uint16) (thumbInstruction, bool) {
	switch first >> 11 {
	case 0x1d:
		return thumb32LoadStore(first, second)
	case 0x1e:
		return thumb32DataAndBranch(first, second)
	default:
		return thumb32RegisterData(first, second)
	}
}

// thumb2Reg returns the register encoded in a four-bit field.
func thumb2Reg(value uint16) armasm.Reg { return armasm.Reg(value & 0x0f) }

// thumb32LoadStore decodes the 11101 group. Bits 15..9 separate the families:
// 0b1110100 is the multiple and dual family, 0b1110101 the shifted-register
// data processing family, and the rest is coprocessor space.
func thumb32LoadStore(first, second uint16) (thumbInstruction, bool) {
	switch first >> 9 & 0x7f {
	case 0x74:
		return thumb32LoadStoreMultiple(first, second)
	case 0x75:
		return thumb32ShiftedRegister(first, second)
	}
	// Thumb-2 Advanced SIMD data processing (0xef00..0xefff -> 0xf2000000..0xf2ffffff)
	if first&0xff00 == 0xef00 {
		raw := uint32(0xf2000000) | uint32(first&0x00ff)<<16 | uint32(second)
		mn, text, args := decodeNEONData(raw)
		return thumbInstruction{size: 4, text: text, opaque: mn, opaqueArgs: args}, true
	}
	// The rest of the group is the coprocessor and Advanced SIMD space:
	// try decoding Thumb-2 VFPv3/VFPv4 instructions semantically first.
	if vfp, ok := decodeThumbVFP(first, second); ok {
		return vfp, true
	}
	return thumb32Opaque("vfp", 0, 0, second), true
}

// thumb32LoadStoreMultiple decodes LDM, STM, PUSH, POP, LDRD and STRD.
func thumb32LoadStoreMultiple(first, second uint16) (thumbInstruction, bool) {
	base := uint32(first & 0x0f)
	list := uint32(second)
	writeback := first&0x20 != 0
	load := first&0x10 != 0
	switch {
	case (first&0xffdf == 0xe80d || first&0xffdf == 0xe98d) && second&0xffe0 == 0xc000:
		// SRSDB (e80d/e82d) / SRSIA (e98d/e9ad), second = 0xc000 | mode.
		mn := "srsdb"
		if first&0x0100 != 0 {
			mn = "srsia"
		}
		wb := ""
		if first&0x0020 != 0 {
			wb = "!"
		}
		return thumbInstruction{
			size:   4,
			text:   mn + " sp" + wb + ", #" + itoa(int64(second&0x1f)),
			opaque: mn,
		}, true
	case (first&0xffd0 == 0xe810 || first&0xffd0 == 0xe990) && second == 0xc000:
		// RFEDB (e81n/e83n) / RFEIA (e99n/e9bn), second = 0xc000.
		mn := "rfedb"
		if first&0x0100 != 0 {
			mn = "rfeia"
		}
		rn := uint32(first & 0x0f)
		wb := ""
		if first&0x0020 != 0 {
			wb = "!"
		}
		return thumbInstruction{
			size:       4,
			text:       mn + " " + registerText(rn) + wb,
			opaque:     mn,
			opaqueArgs: []armasm.Arg{armasm.Reg(rn)},
		}, true
	case first&0xffc0 == 0xe880, first&0xffc0 == 0xe900:
		// Bits 8 and 7 select the addressing mode: increment after or
		// decrement before. An LDM that writes the stack pointer back and
		// loads the program counter is the epilogue.
		op := armasm.STM
		if load {
			op = armasm.LDM
		}
		if first&0xffc0 == 0xe900 {
			if load {
				op = armasm.LDMDB
			} else {
				op = armasm.STMDB
			}
		}
		memory := armasm.Mem{Base: thumb2Reg(uint16(base)), Mode: armasm.AddrOffset}
		if writeback {
			memory.Mode = armasm.AddrLDM_WB
		}
		return thumb32Set(14, op, memory, armasm.RegList(list)), true
	case first&0xfff0 == 0xe840:
		// STREX: e84<Rn> <Rt><Rd><imm8>
		rn := uint32(first & 0x0f)
		rt := uint32(second >> 12 & 0x0f)
		rd := uint32(second >> 8 & 0x0f)
		offset := int16(second&0xff) * 4
		memory := armasm.Mem{Base: thumb2Reg(uint16(rn)), Mode: armasm.AddrOffset, Offset: offset}
		return thumb32Set(14, armasm.STREX, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rt)), memory), true
	case first&0xfff0 == 0xe850:
		// LDREX: e85<Rn> <Rt>1111<imm8>
		rn := uint32(first & 0x0f)
		rt := uint32(second >> 12 & 0x0f)
		offset := int16(second&0xff) * 4
		memory := armasm.Mem{Base: thumb2Reg(uint16(rn)), Mode: armasm.AddrOffset, Offset: offset}
		return thumb32Set(14, armasm.LDREX, thumb2Reg(uint16(rt)), memory), true
	case first&0xfff0 == 0xe8d0 && (second&0xffe0 == 0xf000):
		// Table Branch Byte / Halfword (A6.3.5):
		//   e8d<Rn> f00<Rm> -> tbb [Rn, Rm]
		//   e8d<Rn> f01<Rm> -> tbh [Rn, Rm, lsl #1]
		rn := uint32(first & 0x0f)
		rm := uint32(second & 0x0f)
		if second&0x0010 != 0 {
			return thumbInstruction{
				size:       4,
				text:       "tbh [" + registerText(rn) + ", " + registerText(rm) + ", lsl #1]",
				opaque:     "tbh",
				opaqueArgs: []armasm.Arg{armasm.Reg(rn), armasm.Reg(rm)},
			}, true
		}
		return thumbInstruction{
			size:       4,
			text:       "tbb [" + registerText(rn) + ", " + registerText(rm) + "]",
			opaque:     "tbb",
			opaqueArgs: []armasm.Arg{armasm.Reg(rn), armasm.Reg(rm)},
		}, true
	case first&0x0040 != 0:
		// LDRD and STRD: bit 8 is P, bit 7 is U, bit 5 is W and bit 4 is L.
		// Bit 6 is set in this family and clear in the LDM and STM family.
		var op armasm.Op
		if load {
			op = armasm.LDRD
		} else {
			op = armasm.STRD
		}
		// The immediate is a word offset. Keep Sign == 0 so armasm.Mem encodes
		// an immediate offset rather than a register-indexed access using R0.
		offset := int16(second&0xff) * 4
		if first&0x0080 == 0 {
			// U clear means the offset subtracts from the base.
			offset = -offset
		}
		pre := first&0x0100 != 0
		wb := first&0x0020 != 0
		mode := armasm.AddrOffset
		switch {
		case pre && wb:
			mode = armasm.AddrPreIndex
		case !pre && wb:
			mode = armasm.AddrPostIndex
		}
		memory := armasm.Mem{
			Base:   thumb2Reg(uint16(base)),
			Mode:   mode,
			Offset: offset,
		}
		firstRegister := thumb2Reg(second >> 12 & 0x0f)
		secondRegister := thumb2Reg(second >> 8 & 0x0f)
		return thumb32Set(14, op, firstRegister, secondRegister, memory), true
	}
	return thumbInstruction{}, false
}

// thumb32ShiftedRegister decodes the data processing forms that take a shifted
// register operand.
func thumb32ShiftedRegister(first, second uint16) (thumbInstruction, bool) {
	opcode := first >> 5 & 0x0f
	setFlags := first&0x10 != 0
	rn := uint32(first & 0x0f)
	rd := uint32(second >> 8 & 0x0f)
	rm := uint32(second & 0x0f)
	shiftType := armasm.Shift(second >> 4 & 0x03)
	shiftCount := uint8((second>>12&0x07)<<2 | second>>6&0x03)
	var operand armasm.Arg = thumb2Reg(uint16(rm))
	if shiftCount != 0 || shiftType != armasm.ShiftLeft {
		operand = armasm.RegShift{Reg: armasm.Reg(rm), Shift: shiftType, Count: shiftCount}
	}
	var destination armasm.Arg = thumb2Reg(uint16(rd))
	// A destination of pc marks a compare-like form: the result is discarded
	// and the flags are the output.
	test := rd == 0x0f
	if test {
		destination = armasm.Reg(armasm.R15)
	}
	var base armasm.Arg = thumb2Reg(uint16(rn))
	// Rn of pc (r15) turns ORR, ORN and similar into a two-operand move.
	move := rn == 0x0f
	if move {
		base = nil
	}
	var op armasm.Op
	switch opcode {
	case 0x0:
		op = armasm.AND
	case 0x1:
		op = armasm.BIC
	case 0x2:
		op = armasm.ORR
	case 0x3:
		// ORN. With Rn of pc it is MVN; otherwise Rd = Rn | ~operand, which
		// armasm has no opcode for and the lifter models directly.
		if move {
			op := armasm.MVN
			if setFlags && !test {
				op += 16
			}
			return thumb32Set(14, op, destination, operand), true
		}
		return thumbInstruction{
			text:       "orn " + registerText(rd) + ", " + registerText(rn) + ", " + registerText(rm),
			opaque:     "orn",
			opaqueArgs: []armasm.Arg{armasm.Reg(rd), armasm.Reg(rn), operand},
		}, true
	case 0x4:
		op = armasm.EOR
	case 0x6:
		// PKHBT and PKHTB pack one halfword of Rn with one of Rm. Bit 5 of the
		// second halfword selects the TB form; the shift amount is imm3:imm2
		// at second[14:12]:second[7:6], and zero on PKHTB encodes ASR #32.
		shift := uint8(((second>>12)&0x7)<<2 | ((second >> 6) & 0x3))
		if second&0x0020 != 0 {
			if shift == 0 {
				shift = 32
			}
			return thumb32Set(14, armasm.PKHTB, destination, thumb2Reg(uint16(rn)),
				armasm.RegShift{Reg: armasm.Reg(rm), Shift: armasm.ShiftRightSigned, Count: shift}), true
		}
		return thumb32Set(14, armasm.PKHBT, destination, thumb2Reg(uint16(rn)),
			armasm.RegShift{Reg: armasm.Reg(rm), Shift: armasm.ShiftLeft, Count: shift}), true
	case 0x8:
		op = armasm.ADD
	case 0xa:
		op = armasm.ADC
	case 0xb:
		op = armasm.SBC
	case 0xd:
		op = armasm.SUB
	case 0xe:
		op = armasm.RSB
	default:
		return thumbInstruction{}, false
	}
	if test {
		switch opcode {
		case 0x0:
			op = armasm.TST
		case 0x4:
			op = armasm.TEQ
		case 0x8:
			op = armasm.CMN
		case 0xd:
			op = armasm.CMP
		}
	}
	if move {
		switch opcode {
		case 0x2:
			op = armasm.MOV
		case 0x3:
			op = armasm.MVN
		}
		if setFlags {
			op += 16
		}
		return thumb32Set(14, op, destination, operand), true
	}
	if test {
		return thumb32Set(14, op, base, operand), true
	}
	if setFlags {
		// The flag-setting variants share the armasm numbering.
		op += 16
	}
	return thumb32Set(14, op, destination, base, operand), true
}

// thumb32DataAndBranch decodes the 11110 group. Bit 15 of the second halfword
// separates the branch and system space from the two immediate data-processing
// families; within the immediate families bit 9 of the first halfword selects
// the modified or the plain binary form.
func thumb32DataAndBranch(first, second uint16) (thumbInstruction, bool) {
	if second&0x8000 != 0 {
		return thumb32BranchOrSystem(first, second)
	}
	if first&0x0200 != 0 {
		return thumb32PlainImmediate(first, second)
	}
	return thumb32ModifiedImmediate(first, second)
}

// thumb32BranchOrSystem decodes the branch and system-control space.
func thumb32BranchOrSystem(first, second uint16) (thumbInstruction, bool) {
	switch second >> 14 & 0x03 {
	case 0x2:
		if second&0x1000 != 0 {
			return thumb32Branch(first, second)
		}
		// SMC #imm4: 1111 0111 1111 <imm4> 1000 0000 0000 0000
		if first&0xfff0 == 0xf7f0 && second&0xf000 == 0x8000 {
			return thumbInstruction{
				text:       "smc #" + itoa(int64(first&0x0f)),
				opaque:     "smc",
				opaqueArgs: []armasm.Arg{imm(uint32(first & 0x0f))},
			}, true
		}
		// Condition fields 0xE and 0xF mark the 32-bit miscellaneous control,
		// hint, barrier, CPS, MSR, and MRS encodings — never direct branches.
		if cond := (first >> 6) & 0x0f; cond >= 0x0e {
			switch first {
			case 0xf3af:
				if second&0xf800 == 0x8000 {
					if second&0x0700 != 0 {
						imod := (second >> 9) & 0x3
						var mn string
						switch imod {
						case 2:
							mn = "cpsie.w"
						case 3:
							mn = "cpsid.w"
						default:
							mn = "cps"
						}
						var flags string
						if second&0x80 != 0 {
							flags += "a"
						}
						if second&0x40 != 0 {
							flags += "i"
						}
						if second&0x20 != 0 {
							flags += "f"
						}
						text := mn
						if flags != "" {
							text += " " + flags
						}
						return thumbInstruction{text: text, opaque: mn, opaqueArgs: []armasm.Arg{imm(uint32(second))}}, true
					}
					switch second {
					case 0x8000:
						return set(14, armasm.NOP), true
					case 0x8001:
						return set(14, armasm.YIELD), true
					case 0x8002:
						return set(14, armasm.WFE), true
					case 0x8003:
						return set(14, armasm.WFI), true
					case 0x8004:
						return set(14, armasm.SEV), true
					default:
						return thumb32Opaque("hint", 0, 0, second), true
					}
				}
			case 0xf3bf:
				switch {
				case second == 0x8f2f:
					return thumbInstruction{text: "clrex", opaque: "clrex"}, true
				case second&0xfff0 == 0x8f40:
					opt := formatARMBarrierOption(second & 0xf)
					return thumbInstruction{text: "dsb " + opt, opaque: "dsb", opaqueArgs: []armasm.Arg{imm(uint32(second & 0xf))}}, true
				case second&0xfff0 == 0x8f50:
					opt := formatARMBarrierOption(second & 0xf)
					return thumbInstruction{text: "dmb " + opt, opaque: "dmb", opaqueArgs: []armasm.Arg{imm(uint32(second & 0xf))}}, true
				case second&0xfff0 == 0x8f60:
					opt := formatARMBarrierOption(second & 0xf)
					return thumbInstruction{text: "isb " + opt, opaque: "isb", opaqueArgs: []armasm.Arg{imm(uint32(second & 0xf))}}, true
				}
			}
			if first&0xffe0 == 0xf380 {
				rn := uint32(first & 0x0f)
				rBit := (first >> 4) & 1
				mask := (second >> 8) & 0x0f
				sysm := second & 0xff
				sysName := thumbSystemRegName(sysm, mask, rBit)
				return thumbInstruction{
					text:       "msr " + sysName + ", " + registerText(rn),
					opaque:     "msr." + sysName,
					opaqueArgs: []armasm.Arg{armasm.Reg(rn)},
				}, true
			}
			if first&0xffe0 == 0xf3e0 {
				rd := uint32((second >> 8) & 0x0f)
				rBit := (first >> 4) & 1
				sysm := second & 0xff
				sysName := thumbSystemRegName(sysm, 0, rBit)
				return thumbInstruction{
					text:       "mrs " + registerText(rd) + ", " + sysName,
					opaque:     "mrs." + sysName,
					opaqueArgs: []armasm.Arg{armasm.Reg(rd)},
				}, true
			}
			return set(14, armasm.NOP), true
		}
		return thumb32Branch(first, second)
	case 0x3:
		return thumb32Branch(first, second)
	}
	return thumbInstruction{}, false
}

// thumb32ModifiedImmediate decodes the data processing forms with a
// twelve-bit modified immediate.
func thumb32ModifiedImmediate(first, second uint16) (thumbInstruction, bool) {
	opcode := first >> 5 & 0x0f
	setFlags := first&0x10 != 0
	rn := uint32(first & 0x0f)
	rd := uint32(second >> 8 & 0x0f)
	value, ok := thumbExpandImmediate(int(first&0x0400)<<1 | int(second>>12&0x07)<<8 | int(second&0xff))
	if !ok {
		return thumbInstruction{}, false
	}
	test := rd == 0x0f
	move := rn == 0x0f
	var op armasm.Op
	switch opcode {
	case 0x0:
		op = armasm.AND
	case 0x1:
		op = armasm.BIC
	case 0x2:
		op = armasm.ORR
	case 0x3:
		// ORN with a modified immediate; Rn of pc is MVN.
		if move {
			op := armasm.MVN
			if setFlags {
				op += 16
			}
			return thumb32Set(14, op, thumb2Reg(uint16(rd)), imm(uint32(value))), true
		}
		return thumbInstruction{
			text:       "orn " + registerText(rd) + ", " + registerText(rn) + ", #" + itoa(int64(value)),
			opaque:     "orn",
			opaqueArgs: []armasm.Arg{armasm.Reg(rd), armasm.Reg(rn), imm(uint32(value))},
		}, true
	case 0x4:
		op = armasm.EOR
	case 0x8:
		op = armasm.ADD
	case 0xa:
		op = armasm.ADC
	case 0xb:
		op = armasm.SBC
	case 0xd:
		op = armasm.SUB
	case 0xe:
		op = armasm.RSB
	default:
		return thumbInstruction{}, false
	}
	if test {
		switch opcode {
		case 0x0:
			op = armasm.TST
		case 0x4:
			op = armasm.TEQ
		case 0x8:
			op = armasm.CMN
		case 0xd:
			op = armasm.CMP
		}
		return thumb32Set(14, op, thumb2Reg(uint16(rn)), imm(uint32(value))), true
	}
	if move {
		switch opcode {
		case 0x2:
			op = armasm.MOV
		case 0x3:
			op = armasm.MVN
		}
		if setFlags {
			op += 16
		}
		return thumb32Set(14, op, thumb2Reg(uint16(rd)), imm(uint32(value))), true
	}
	if setFlags {
		op += 16
	}
	return thumb32Set(14, op, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), imm(uint32(value))), true
}

// thumb32PlainImmediate decodes MOVW, MOVT, ADDW, SUBW, ADR and the bitfield
// forms.
func thumb32PlainImmediate(first, second uint16) (thumbInstruction, bool) {
	opcode := first >> 4 & 0x1f
	rn := uint32(first & 0x0f)
	rd := uint32(second >> 8 & 0x0f)
	imm12 := uint32(first>>10&0x01)<<11 | uint32(second>>12&0x07)<<8 | uint32(second&0xff)
	imm16 := uint32(first&0x000f)<<12 | imm12
	switch opcode {
	case 0x04:
		// MOVW
		return thumb32Set(14, armasm.MOVW, thumb2Reg(uint16(rd)), imm(imm16)), true
	case 0x0c:
		// MOVT
		return thumb32Set(14, armasm.MOVT, thumb2Reg(uint16(rd)), imm(imm16)), true
	case 0x00:
		// ADDW (including ADR.W when rn == pc).
		return thumb32Set(14, armasm.ADD, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), imm(imm12)), true
	case 0x0a:
		// SUBW
		return thumb32Set(14, armasm.SUB, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), imm(imm12)), true
	case 0x10, 0x12:
		// SSAT / SSAT16
		if opcode == 0x12 && second&0x70c0 == 0 {
			satImm := uint32(second&0x0f) + 1
			return thumb32Set(14, armasm.SSAT16, thumb2Reg(uint16(rd)), imm(satImm), thumb2Reg(uint16(rn))), true
		}
		satImm := uint32(second&0x1f) + 1
		sh := uint8(((second>>12)&0x7)<<2 | ((second >> 6) & 0x3))
		var src armasm.Arg = thumb2Reg(uint16(rn))
		if sh != 0 {
			st := armasm.ShiftLeft
			if opcode == 0x12 {
				st = armasm.ShiftRightSigned
			}
			src = armasm.RegShift{Reg: thumb2Reg(uint16(rn)), Shift: st, Count: sh}
		}
		return thumb32Set(14, armasm.SSAT, thumb2Reg(uint16(rd)), imm(satImm), src), true
	case 0x18, 0x1a:
		// USAT / USAT16
		if opcode == 0x1a && second&0x70c0 == 0 {
			satImm := uint32(second & 0x0f)
			return thumb32Set(14, armasm.USAT16, thumb2Reg(uint16(rd)), imm(satImm), thumb2Reg(uint16(rn))), true
		}
		satImm := uint32(second & 0x1f)
		sh := uint8(((second>>12)&0x7)<<2 | ((second >> 6) & 0x3))
		var src armasm.Arg = thumb2Reg(uint16(rn))
		if sh != 0 {
			st := armasm.ShiftLeft
			if opcode == 0x1a {
				st = armasm.ShiftRightSigned
			}
			src = armasm.RegShift{Reg: thumb2Reg(uint16(rn)), Shift: st, Count: sh}
		}
		return thumb32Set(14, armasm.USAT, thumb2Reg(uint16(rd)), imm(satImm), src), true
	case 0x16:
		// BFI, and BFC when the source is r15
		lsb := uint32(second>>12&0x07)<<2 | uint32(second>>6&0x03)
		width := uint32(second&0x1f) - lsb + 1
		if rn == 0x0f {
			return thumb32Set(14, armasm.BFC, thumb2Reg(uint16(rd)), imm(lsb), imm(width)), true
		}
		return thumb32Set(14, armasm.BFI, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), imm(lsb), imm(width)), true
	case 0x1c:
		// UBFX
		lsb := uint32(second>>12&0x07)<<2 | uint32(second>>6&0x03)
		width := uint32(second&0x1f) + 1
		return thumb32Set(14, armasm.UBFX, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), imm(lsb), imm(width)), true
	case 0x14:
		// SBFX
		lsb := uint32(second>>12&0x07)<<2 | uint32(second>>6&0x03)
		width := uint32(second&0x1f) + 1
		return thumb32Set(14, armasm.SBFX, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), imm(lsb), imm(width)), true
	}
	return thumbInstruction{}, false
}

// thumb32Branch decodes B.W, B<c>.W, BL and BLX. The offset is a signed word
// count with two spliced-in high bits, relative to the instruction address plus
// four.
func thumb32Branch(first, second uint16) (thumbInstruction, bool) {
	sign := int32(first>>10) & 1
	imm6 := int32(first & 0x3f)
	imm10 := int32(first & 0x3ff)
	j1 := int32(second>>13) & 1
	j2 := int32(second>>11) & 1
	imm11 := int32(second & 0x7ff)

	// Bits 15 and 14 of the second halfword select the family and bit 12 the
	// form within it: 10 with bit 12 clear is B<c>.W, 10 with bit 12 set is
	// B.W, 11 with bit 12 set is BL and 11 with bit 12 clear is BLX.
	switch second >> 14 & 0x03 {
	case 0x2:
		if second&0x1000 == 0 {
			// B<c>.W: imm32 = S:J2:J1:imm6:imm11:'0' (21-bit signed)
			imm32 := sign<<20 | j2<<19 | j1<<18 | imm6<<12 | imm11<<1
			offset := (imm32 << 11) >> 11
			return thumb32Set(int(first>>6&0x0f), armasm.B, pcrel(offset)), true
		}
		// B.W: imm32 = S:I1:I2:imm10:imm11:'0'
		i1 := 1 ^ (j1 ^ sign)
		i2 := 1 ^ (j2 ^ sign)
		imm32 := sign<<24 | i1<<23 | i2<<22 | imm10<<12 | imm11<<1
		offset := (imm32 << 7) >> 7
		return thumb32Set(14, armasm.B, pcrel(offset)), true
	case 0x3:
		i1 := 1 ^ (j1 ^ sign)
		i2 := 1 ^ (j2 ^ sign)
		if second&0x1000 != 0 {
			imm32 := sign<<24 | i1<<23 | i2<<22 | imm10<<12 | imm11<<1
			offset := (imm32 << 7) >> 7
			return thumb32Set(14, armasm.BL, pcrel(offset)), true
		}
		// BLX (immediate) T2 (ARMv7-A A8.8.25):
		// imm32 = SignExtend(S:I1:I2:imm10H:imm10L:'00', 32).
		// Bit 0 of imm11 (H) is cleared so the displacement is 4-byte aligned.
		imm32 := sign<<24 | i1<<23 | i2<<22 | imm10<<12 | (imm11&^1)<<1
		offset := (imm32 << 7) >> 7
		return thumb32Set(14, armasm.BLX, pcrel(offset)), true
	}
	// B.W uses the same shape as BL.
	i1 := 1 ^ (j1 ^ sign)
	i2 := 1 ^ (j2 ^ sign)
	imm32 := sign<<24 | i1<<23 | i2<<22 | imm10<<12 | imm11<<1
	offset := (imm32 << 7) >> 7
	return thumb32Set(14, armasm.B, pcrel(offset)), true
}

// thumb32RegisterData decodes the 11111 group: load and store single, the
// register data processing forms and the multiplies. The coprocessor and
// Advanced SIMD space (first halfword 0xFC00 and above) stays opaque: the
// vector register file has no data-flow model.
func thumb32RegisterData(first, second uint16) (thumbInstruction, bool) {
	if first&0xff00 == 0xff00 {
		raw := uint32(0xf3000000) | uint32(first&0x00ff)<<16 | uint32(second)
		mn, text, args := decodeNEONData(raw)
		return thumbInstruction{size: 4, text: text, opaque: mn, opaqueArgs: args}, true
	}
	if first >= 0xfc00 {
		if vfp, ok := decodeThumbVFP(first, second); ok {
			return vfp, true
		}
		return thumb32Opaque("vfp", 0, 0, second), true
	}
	if first>>8 == 0xf8 || first>>8 == 0xf9 {
		return thumb32LoadStoreSingle(first, second)
	}
	return thumb32RegisterOp(first, second)
}

// thumb32LoadStoreSingle decodes the load and store forms with an immediate or
// register offset. Bits 11..8 select the access width and signedness, bits 7..4
// the form: a value of eight or above is an immediate offset, a smaller value a
// register offset.
func thumb32LoadStoreSingle(first, second uint16) (thumbInstruction, bool) {
	if first&0xff10 == 0xf900 {
		isLoad := first&0x0020 != 0
		isSingle := first&0x0080 != 0
		rn := uint32(first & 0x0f)
		vd := uint32(((first>>6)&1)<<4 | ((second >> 12) & 0x0f))
		typ := uint32((second >> 8) & 0x0f)
		size := uint32((second >> 6) & 0x03)
		align := uint32((second >> 4) & 0x03)
		rm := uint32(second & 0x0f)
		mn, text, args := decodeNEONLoadStore(isLoad, isSingle, rn, vd, typ, size, align, rm, "")
		return thumbInstruction{size: 4, text: text, opaque: mn, opaqueArgs: args}, true
	}
	op := first >> 4 & 0x0f
	signed := first&0x0100 != 0
	rn := uint32(first & 0x0f)
	rd := uint32(second >> 12 & 0x0f)
	if op > 0x0d || op == 0x06 || op == 0x07 {
		// The remaining encodings of the 11111001 group are the Advanced SIMD
		// element and structure accesses: vld1..vld4, vst1..vst4. They touch
		// the vector register file, which has no data-flow model.
		return thumb32Opaque("vfp", 0, 0, second), true
	}
	if rd == 0x0f && (op == 0x01 || op == 0x03 || op == 0x09 || op == 0x0b) {
		mn := "pld"
		if signed {
			mn = "pli"
		} else if op == 0x03 || op == 0x0b {
			mn = "pldw"
		}
		if op >= 0x08 {
			offset := int16(second & 0x0fff)
			return thumbInstruction{
				text:   mn + " [" + registerText(rn) + ", #" + itoa(int64(offset)) + "]",
				opaque: mn,
			}, true
		}
		if second&0x0800 != 0 && rn != 0x0f {
			offset := int16(second & 0xff)
			if second&0x0200 == 0 {
				offset = -offset
			}
			return thumbInstruction{
				text:   mn + " [" + registerText(rn) + ", #" + itoa(int64(offset)) + "]",
				opaque: mn,
			}, true
		}
		return thumbInstruction{
			text:   mn + " [" + registerText(rn) + ", " + registerText(uint32(second&0x0f)) + "]",
			opaque: mn,
		}, true
	}
	unprivT := op < 0x08 && rn != 0x0f && second&0x0f00 == 0x0e00
	var opcode armasm.Op
	switch op {
	case 0x08:
		opcode = armasm.STRB
	case 0x09:
		opcode = armasm.LDRB
		if signed {
			opcode = armasm.LDRSB
		}
	case 0x0a:
		opcode = armasm.STRH
	case 0x0b:
		opcode = armasm.LDRH
		if signed {
			opcode = armasm.LDRSH
		}
	case 0x0c:
		opcode = armasm.STR
	case 0x0d:
		opcode = armasm.LDR
	case 0x04:
		opcode = armasm.STR
		if unprivT {
			opcode = armasm.STRT
		}
	case 0x05:
		opcode = armasm.LDR
		if unprivT {
			opcode = armasm.LDRT
		}
	case 0x00:
		opcode = armasm.STRB
		if unprivT {
			opcode = armasm.STRBT
		}
	case 0x01:
		opcode = armasm.LDRB
		if signed {
			opcode = armasm.LDRSB
			if unprivT {
				opcode = armasm.LDRSBT
			}
		} else if unprivT {
			opcode = armasm.LDRBT
		}
	case 0x02:
		opcode = armasm.STRH
		if unprivT {
			opcode = armasm.STRHT
		}
	case 0x03:
		opcode = armasm.LDRH
		if signed {
			opcode = armasm.LDRSH
			if unprivT {
				opcode = armasm.LDRSHT
			}
		} else if unprivT {
			opcode = armasm.LDRHT
		}
	default:
		return thumbInstruction{}, false
	}
	if op >= 0x08 {
		// Immediate offset form. An Rn of pc (r15) is a literal load, whose
		// offset is relative to the aligned program counter plus four.
		offset := int16(second & 0x0fff)
		if rn == 0x0f {
			return thumb32Set(14, opcode, thumb2Reg(uint16(rd)), pcrel(int32(offset))), true
		}
		memory := armasm.Mem{Base: thumb2Reg(uint16(rn)), Mode: armasm.AddrOffset, Offset: offset}
		return thumb32Set(14, opcode, thumb2Reg(uint16(rd)), memory), true
	}
	if second&0x0800 != 0 && rn != 0x0f {
		// T4 immediate form: 1 P U W imm8. P=1,W=0 is an offset access (U=1
		// is the unprivileged LDRT family), P=1,W=1 pre-indexes and P=0,W=1
		// post-indexes the base register.
		offset := int16(second & 0xff)
		if second&0x0200 == 0 {
			offset = -offset
		}
		pre := second&0x0400 != 0
		writeback := second&0x0100 != 0
		memory := armasm.Mem{Base: thumb2Reg(uint16(rn)), Mode: armasm.AddrOffset, Offset: offset}
		switch {
		case pre && writeback:
			memory.Mode = armasm.AddrPreIndex
		case !pre && writeback:
			memory.Mode = armasm.AddrPostIndex
		case !pre:
			return thumbInstruction{}, false
		}
		return thumb32Set(14, opcode, thumb2Reg(uint16(rd)), memory), true
	}
	// Register offset form: Rt in bits 15..12, Rm in bits 3..0, LSL imm2 in bits 5..4.
	shift := armasm.ShiftLeft
	count := uint8(second >> 4 & 0x03)
	var index armasm.Arg = thumb2Reg(second & 0x0f)
	if count != 0 {
		index = armasm.RegShift{Reg: armasm.Reg(second & 0x0f), Shift: shift, Count: count}
	}
	_ = index
	memory := armasm.Mem{
		Base:  thumb2Reg(uint16(rn)),
		Mode:  armasm.AddrOffset,
		Index: armasm.Reg(second & 0x0f),
		Shift: shift,
		Count: count,
		Sign:  1,
	}
	return thumb32Set(14, opcode, thumb2Reg(uint16(rd)), memory), true
}

// thumb32RegisterOp decodes the register forms. The opcode is the seven-bit
// field at bits 10..4 of the first halfword, which the ARM ARM names op1 and
// op2 for this space.
func thumb32RegisterOp(first, second uint16) (thumbInstruction, bool) {
	op := first >> 4 & 0x7f
	rn := uint32(first & 0x0f)
	rd := uint32(second >> 8 & 0x0f)
	ra := uint32(second >> 12 & 0x0f)
	rm := uint32(second & 0x0f)

	switch op {
	case 0x30:
		// op2 (bits 7..4 of the second halfword) 0000 is MLA/MUL and 0001 is
		// MLS, which subtracts the product from the accumulator.
		if second&0x00f0 == 0x0010 {
			return thumb32Set(14, armasm.MLS, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm)), thumb2Reg(uint16(ra))), true
		}
		// MLA or MUL: an accumulator of r15 marks the multiply.
		if ra == 0x0f {
			return thumb32Set(14, armasm.MUL, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm))), true
		}
		return thumb32Set(14, armasm.MLA, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm)), thumb2Reg(uint16(ra))), true
	case 0x31:
		// SMLABB/BT/TB/TT (ra!=0xf) and SMULBB/BT/TB/TT (ra==0xf)
		tb := (second >> 4) & 3
		if ra == 0x0f {
			smulOps := [4]armasm.Op{armasm.SMULBB, armasm.SMULBT, armasm.SMULTB, armasm.SMULTT}
			return thumb32Set(14, smulOps[tb], thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm))), true
		}
		smlaOps := [4]armasm.Op{armasm.SMLABB, armasm.SMLABT, armasm.SMLATB, armasm.SMLATT}
		return thumb32Set(14, smlaOps[tb], thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm)), thumb2Reg(uint16(ra))), true
	case 0x32:
		if ra == 0x0f {
			opcode := armasm.SMUAD
			if second&0x0010 != 0 {
				opcode = armasm.SMUAD_X
			}
			return thumb32Set(14, opcode, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm))), true
		}
		opcode := armasm.SMLAD
		if second&0x0010 != 0 {
			opcode = armasm.SMLAD_X
		}
		return thumb32Set(14, opcode, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm)), thumb2Reg(uint16(ra))), true
	case 0x33:
		if ra == 0x0f {
			opcode := armasm.SMULWB
			if second&0x0010 != 0 {
				opcode = armasm.SMULWT
			}
			return thumb32Set(14, opcode, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm))), true
		}
		opcode := armasm.SMLAWB
		if second&0x0010 != 0 {
			opcode = armasm.SMLAWT
		}
		return thumb32Set(14, opcode, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm)), thumb2Reg(uint16(ra))), true
	case 0x34:
		if ra == 0x0f {
			opcode := armasm.SMUSD
			if second&0x0010 != 0 {
				opcode = armasm.SMUSD_X
			}
			return thumb32Set(14, opcode, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm))), true
		}
		opcode := armasm.SMLSD
		if second&0x0010 != 0 {
			opcode = armasm.SMLSD_X
		}
		return thumb32Set(14, opcode, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm)), thumb2Reg(uint16(ra))), true
	case 0x37:
		if ra == 0x0f {
			return thumbInstruction{
				size:       4,
				text:       "usad8 " + registerText(rd) + ", " + registerText(rn) + ", " + registerText(rm),
				opaque:     "usad8",
				opaqueArgs: []armasm.Arg{thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm))},
			}, true
		}
		return thumbInstruction{
			size:       4,
			text:       "usada8 " + registerText(rd) + ", " + registerText(rn) + ", " + registerText(rm) + ", " + registerText(ra),
			opaque:     "usada8",
			opaqueArgs: []armasm.Arg{thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm)), thumb2Reg(uint16(ra))},
		}, true
	case 0x3d:
		if second&0x00e0 == 0x00c0 {
			opcode := armasm.SMLALD
			if second&0x0010 != 0 {
				opcode = armasm.SMLALD_X
			}
			return thumb32Set(14, opcode, thumb2Reg(uint16(ra)), thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm))), true
		}
		tb := (second >> 4) & 3
		smlaLong := [4]armasm.Op{armasm.SMLALBB, armasm.SMLALBT, armasm.SMLALTB, armasm.SMLALTT}
		return thumb32Set(14, smlaLong[tb], thumb2Reg(uint16(ra)), thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm))), true
	case 0x3f:
		if second&0x00e0 == 0x00c0 {
			opcode := armasm.SMLSLD
			if second&0x0010 != 0 {
				opcode = armasm.SMLSLD_X
			}
			return thumb32Set(14, opcode, thumb2Reg(uint16(ra)), thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm))), true
		}
		if second&0x00f0 == 0x0060 {
			return thumbInstruction{
				size:       4,
				text:       "umaal " + registerText(ra) + ", " + registerText(rd) + ", " + registerText(rn) + ", " + registerText(rm),
				opaque:     "umaal",
				opaqueArgs: []armasm.Arg{thumb2Reg(uint16(ra)), thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm))},
			}, true
		}
	case 0x38:
		return thumb32Set(14, armasm.SMULL, thumb2Reg(uint16(ra)), thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm))), true
	case 0x3a:
		return thumb32Set(14, armasm.UMULL, thumb2Reg(uint16(ra)), thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm))), true
	case 0x3c:
		return thumb32Set(14, armasm.SMLAL, thumb2Reg(uint16(ra)), thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm))), true
	case 0x3e:
		return thumb32Set(14, armasm.UMLAL, thumb2Reg(uint16(ra)), thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm))), true
	case 0x39:
		return thumb32Set(14, armasm.SDIV, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm))), true
	case 0x3b:
		return thumb32Set(14, armasm.UDIV, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm))), true
	case 0x35:
		// SMMUL / SMMULR (Ra=0xf) and SMMLA / SMMLAR (ARMv7-A/R A8.8.174 / A8.8.180).
		if second&0x00e0 == 0 {
			rounding := second&0x0010 != 0
			if ra == 0x0f {
				opcode := armasm.SMMUL
				if rounding {
					opcode = armasm.SMMUL_R
				}
				return thumb32Set(14, opcode, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm))), true
			}
			opcode := armasm.SMMLA
			if rounding {
				opcode = armasm.SMMLA_R
			}
			return thumb32Set(14, opcode, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm)), thumb2Reg(uint16(ra))), true
		}
	case 0x36:
		// SMMLS / SMMLSR (ARMv7-A/R A8.8.175).
		if second&0x00e0 == 0 {
			opcode := armasm.SMMLS
			if second&0x0010 != 0 {
				opcode = armasm.SMMLS_R
			}
			return thumb32Set(14, opcode, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm)), thumb2Reg(uint16(ra))), true
		}
	}

	// The register shift forms keep the shift amount in the low byte of Rn and
	// leave bits 7..4 of the second halfword clear.
	if op&0x78 == 0x20 && second&0x00f0 == 0 {
		kind := armasm.LSL
		switch op & 0x06 {
		case 0x02:
			kind = armasm.LSR
		case 0x04:
			kind = armasm.ASR
		case 0x06:
			kind = armasm.ROR
		}
		return thumb32Set(14, kind, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm))), true
	}

	// The extend, reverse and count forms keep the operation in bits 7..4 of the
	// second halfword, which the ARM ARM calls op2.
	op2 := second >> 4 & 0x0f
	switch op {
	case 0x20, 0x21, 0x22, 0x23, 0x24, 0x25:
		if second&0x0080 == 0 {
			return thumbInstruction{}, false
		}
		rot := uint8((second>>4)&0x03) * 8
		var src armasm.Arg = thumb2Reg(uint16(rm))
		if rot != 0 {
			src = armasm.RegShift{Reg: thumb2Reg(uint16(rm)), Shift: armasm.RotateRight, Count: rot}
		}
		var extOp, addExtOp armasm.Op
		switch op {
		case 0x20:
			extOp, addExtOp = armasm.SXTH, armasm.SXTAH
		case 0x21:
			extOp, addExtOp = armasm.UXTH, armasm.UXTAH
		case 0x22:
			extOp, addExtOp = armasm.SXTB16, armasm.SXTAB16
		case 0x23:
			extOp, addExtOp = armasm.UXTB16, armasm.UXTAB16
		case 0x24:
			extOp, addExtOp = armasm.SXTB, armasm.SXTAB
		case 0x25:
			extOp, addExtOp = armasm.UXTB, armasm.UXTAB
		}
		if rn == 0x0f {
			return thumb32Set(14, extOp, thumb2Reg(uint16(rd)), src), true
		}
		return thumb32Set(14, addExtOp, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), src), true
	case 0x28, 0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e:
		// Parallel add/sub when second[7] == 0 (op2[3] == 0).
		if second&0x0080 == 0 {
			prefix := [8]string{"s", "q", "sh", "", "u", "uq", "uh", ""}[(second>>4)&7]
			baseOp := [7]string{"add8", "add16", "asx", "", "sub8", "sub16", "sax"}[op-0x28]
			if prefix != "" && baseOp != "" {
				mn := prefix + baseOp
				return thumbInstruction{
					size:       4,
					text:       mn + " " + registerText(rd) + ", " + registerText(rn) + ", " + registerText(rm),
					opaque:     mn,
					opaqueArgs: []armasm.Arg{thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm))},
				}, true
			}
		}
		// Miscellaneous DSP: QADD/QDADD/QSUB/QDSUB, SEL, CRC32/CRC32C.
		if op == 0x28 && op2 >= 0x8 && op2 <= 0xb {
			mn := [4]string{"qadd", "qdadd", "qsub", "qdsub"}[op2-0x8]
			return thumbInstruction{
				size:       4,
				text:       mn + " " + registerText(rd) + ", " + registerText(rm) + ", " + registerText(rn),
				opaque:     mn,
				opaqueArgs: []armasm.Arg{thumb2Reg(uint16(rd)), thumb2Reg(uint16(rm)), thumb2Reg(uint16(rn))},
			}, true
		}
		if op == 0x2a && op2 == 0x8 {
			return thumbInstruction{
				size:       4,
				text:       "sel " + registerText(rd) + ", " + registerText(rn) + ", " + registerText(rm),
				opaque:     "sel",
				opaqueArgs: []armasm.Arg{thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm))},
			}, true
		}
		if (op == 0x2c || op == 0x2d) && op2 >= 0x8 && op2 <= 0xa {
			sfx := [3]string{"b", "h", "w"}[op2-0x8]
			mn := "crc32" + sfx
			if op == 0x2d {
				mn = "crc32c" + sfx
			}
			return thumbInstruction{
				size:       4,
				text:       mn + " " + registerText(rd) + ", " + registerText(rn) + ", " + registerText(rm),
				opaque:     mn,
				opaqueArgs: []armasm.Arg{thumb2Reg(uint16(rd)), thumb2Reg(uint16(rn)), thumb2Reg(uint16(rm))},
			}, true
		}
		if op == 0x29 {
			// REV, REV16, RBIT and REVSH.
			switch op2 {
			case 0x8:
				return thumb32Set(14, armasm.REV, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rm))), true
			case 0x9:
				return thumb32Set(14, armasm.REV16, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rm))), true
			case 0xa:
				return thumb32Set(14, armasm.RBIT, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rm))), true
			case 0xb:
				return thumb32Set(14, armasm.REVSH, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rm))), true
			}
		}
		if op == 0x2b {
			return thumb32Set(14, armasm.CLZ, thumb2Reg(uint16(rd)), thumb2Reg(uint16(rm))), true
		}
	}
	return thumbInstruction{}, false
}

// thumb32ExtendReverse decodes the extend, reverse and count-leading forms.
func thumb32ExtendReverse(first, second uint16) (thumbInstruction, bool) {
	if second&0xf080 == 0xf080 {
		switch first >> 4 & 0x03 {
		case 0x0:
			return thumb32Set(14, armasm.REV, thumb2Reg(second>>8&0x0f), thumb2Reg(first&0x0f)), true
		case 0x1:
			return thumb32Set(14, armasm.REV16, thumb2Reg(second>>8&0x0f), thumb2Reg(first&0x0f)), true
		case 0x3:
			return thumb32Set(14, armasm.REVSH, thumb2Reg(second>>8&0x0f), thumb2Reg(first&0x0f)), true
		}
	}
	switch first >> 4 & 0x1f {
	case 0x1a:
		return thumb32Set(14, armasm.SXTB, thumb2Reg(second>>8&0x0f), thumb2Reg(first&0x0f)), true
	case 0x1b:
		return thumb32Set(14, armasm.UXTB, thumb2Reg(second>>8&0x0f), thumb2Reg(first&0x0f)), true
	case 0x1c:
		return thumb32Set(14, armasm.SXTH, thumb2Reg(second>>8&0x0f), thumb2Reg(first&0x0f)), true
	case 0x1d:
		return thumb32Set(14, armasm.UXTH, thumb2Reg(second>>8&0x0f), thumb2Reg(first&0x0f)), true
	}
	return thumbInstruction{}, false
}

// thumb32Opaque records an instruction that armasm cannot express. rd and rn
// are the destination and first source register, second carries the rest.
func thumb32Opaque(name string, rd, rn uint32, second uint16) thumbInstruction {
	if name == "vfp" {
		return thumbInstruction{text: "vfp", opaque: name}
	}
	return thumbInstruction{
		text:       name + " " + registerText(rd) + ", " + registerText(rn) + ", " + registerText(uint32(second&0x0f)),
		opaque:     name,
		opaqueArgs: []armasm.Arg{armasm.Reg(rd & 0x0f), armasm.Reg(rn & 0x0f), armasm.Reg(second & 0x0f)},
	}
}

// thumb32Set builds one 32-bit instruction.
func thumb32Set(cond int, op armasm.Op, args ...armasm.Arg) thumbInstruction {
	return set(cond, op, args...)
}

// thumbExpandImmediate expands the twelve-bit Thumb modified immediate.
func thumbExpandImmediate(imm12 int) (uint32, bool) {
	if imm12&0xc00 == 0 {
		switch imm12 >> 8 & 0x03 {
		case 0x0:
			return uint32(imm12 & 0xff), true
		case 0x1:
			value := uint32(imm12 & 0xff)
			return value<<16 | value, true
		case 0x2:
			value := uint32(imm12 & 0xff)
			return value<<24 | value<<8, true
		default:
			value := uint32(imm12 & 0xff)
			return value<<24 | value<<16 | value<<8 | value, true
		}
	}
	value := uint32(0x80 | imm12&0x7f)
	rotate := uint32(imm12>>7) & 0x1f
	if rotate == 0 {
		return value, true
	}
	return value>>rotate | value<<(32-rotate), true
}

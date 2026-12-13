package arm64

import (
	"context"
	"encoding/binary"
	"fmt"
	"strings"

	"golang.org/x/arch/arm64/arm64asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

type adrpEntry struct {
	valid     bool
	consumed  bool
	page      uint64
	pc        uint64
	offset    int
	originReg int
}

// maxADRPWindow bounds how many instructions an ADRP register value may live
// before expiring. This prevents stale page bases from leaking across stripped
// function boundaries when no explicit terminator or clobber intervenes.
const maxADRPWindow = 512

// ScanXrefs decodes one AArch64 code region and extracts direct control-flow
// and PC-relative references:
//   - BL (call), B / B.cond / CBZ / CBNZ / TBZ / TBNZ (jump)
//   - ADR (PC-relative address) and LDR literal (PC-relative read)
//   - ADRP + ADD/LDR/STR pairs (PC-relative address/read/write), including
//     register copies via MOV (ORR Xd, XZR, Xm) and page-aligned standalone
//     ADRP targets.
//
// Decoding operates directly on 32-bit instruction words and invokes
// arm64asm.Decode only for references that pass the caller's target filter.
func (Parser) ScanXrefs(ctx context.Context, request core.XrefRequest) ([]core.Xref, error) {
	if err := (Parser{}).Check(request.Target); err != nil {
		return nil, err
	}
	if request.Reader == nil || request.Reader.Size() < 4 {
		return nil, nil
	}
	data, err := request.Reader.Bytes(0, uint64(request.Reader.Size()))
	if err != nil {
		return nil, fmt.Errorf("arm64: read code region at 0x%x: %w", request.Address, err)
	}
	result := make([]core.Xref, 0, 64)
	matches := func(target uint64) bool {
		if request.Targets == nil {
			return true
		}
		return request.Targets[target]
	}
	formatWord := func(word []byte) string {
		inst, decodeErr := arm64asm.Decode(word)
		if decodeErr != nil {
			return fmt.Sprintf("word 0x%08x", binary.LittleEndian.Uint32(word))
		}
		return strings.TrimSpace(arm64asm.GNUSyntax(inst))
	}
	emitAt := func(from uint64, offset int, target uint64, kind core.XrefKind) {
		word := data[offset : offset+4]
		raw := append([]byte(nil), word...)
		result = append(result, core.Xref{
			From:        from,
			To:          target,
			Kind:        kind,
			Instruction: formatWord(word),
			Size:        4,
			Raw:         raw,
		})
	}

	var adrp [31]adrpEntry
	flushReg := func(reg int) {
		if reg < 0 || reg >= len(adrp) {
			return
		}
		entry := adrp[reg]
		if entry.valid && !entry.consumed && matches(entry.page) {
			emitAt(entry.pc, entry.offset, entry.page, core.XrefRIPAddress)
		}
		adrp[reg] = adrpEntry{}
	}
	flushAll := func() {
		for reg := range adrp {
			if adrp[reg].valid {
				flushReg(reg)
			}
		}
	}
	flushCallerSaved := func() {
		// Per AAPCS64, x0..x18 are caller-saved; x19..x28 are callee-saved.
		for reg := 0; reg <= 18; reg++ {
			if adrp[reg].valid {
				flushReg(reg)
			}
		}
	}

	limit := len(data) &^ 3
	for offset := 0; offset < limit; offset += 4 {
		if offset&0xffff == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if request.Progress != nil {
				request.Progress(uint64(offset), uint64(limit))
			}
		}
		pc := request.Address + uint64(offset)
		raw := binary.LittleEndian.Uint32(data[offset : offset+4])

		// 1. Unconditional branch (immediate): B / BL.
		switch raw & 0xFC000000 {
		case 0x94000000: // BL imm26
			target := uint64(int64(pc) + (signExtendARM64(raw&0x03FFFFFF, 26) << 2))
			if matches(target) {
				emitAt(pc, offset, target, core.XrefCall)
			}
			flushCallerSaved()
			continue
		case 0x14000000: // B imm26
			target := uint64(int64(pc) + (signExtendARM64(raw&0x03FFFFFF, 26) << 2))
			if matches(target) {
				emitAt(pc, offset, target, core.XrefJump)
			}
			flushAll()
			continue
		}

		// 2. Conditional branch: B.cond.
		if raw&0xFF000010 == 0x54000000 {
			target := uint64(int64(pc) + (signExtendARM64((raw>>5)&0x7FFFF, 19) << 2))
			if matches(target) {
				emitAt(pc, offset, target, core.XrefJump)
			}
			continue
		}

		// 3. Compare/Test and branch: CBZ/CBNZ and TBZ/TBNZ.
		switch raw & 0x7E000000 {
		case 0x34000000: // CBZ / CBNZ
			target := uint64(int64(pc) + (signExtendARM64((raw>>5)&0x7FFFF, 19) << 2))
			if matches(target) {
				emitAt(pc, offset, target, core.XrefJump)
			}
			continue
		case 0x36000000: // TBZ / TBNZ
			target := uint64(int64(pc) + (signExtendARM64((raw>>5)&0x3FFF, 14) << 2))
			if matches(target) {
				emitAt(pc, offset, target, core.XrefJump)
			}
			continue
		}

		// 4. Indirect branch / call / return.
		if raw&0xFFFFFC1F == 0xD63F0000 { // BLR Xn
			flushCallerSaved()
			continue
		}
		if raw&0xFFFFFC1F == 0xD65F0000 || raw&0xFFFFFC1F == 0xD61F0000 || raw == 0xD69F03E0 { // RET / BR / ERET
			flushAll()
			continue
		}

		// 5. PC-relative addressing: ADR and ADRP.
		switch raw & 0x9F000000 {
		case 0x10000000: // ADR Xd, label
			rd := int(raw & 0x1F)
			imm21 := signExtendARM64((((raw>>5)&0x7FFFF)<<2)|((raw>>29)&0x3), 21)
			target := uint64(int64(pc) + imm21)
			if matches(target) {
				emitAt(pc, offset, target, core.XrefRIPAddress)
			}
			flushReg(rd)
			continue
		case 0x90000000: // ADRP Xd, page
			rd := int(raw & 0x1F)
			imm21 := signExtendARM64((((raw>>5)&0x7FFFF)<<2)|((raw>>29)&0x3), 21)
			page := uint64(int64(pc&^0xFFF) + (imm21 << 12))
			if rd < len(adrp) {
				flushReg(rd)
				adrp[rd] = adrpEntry{valid: true, page: page, pc: pc, offset: offset, originReg: rd}
			}
			continue
		}

		// 6. LDR (literal) integer & SIMD/FP.
		if raw&0x3B000000 == 0x18000000 {
			opc := (raw >> 30) & 3
			v := (raw >> 26) & 1
			if opc != 3 {
				target := uint64(int64(pc) + (signExtendARM64((raw>>5)&0x7FFFF, 19) << 2))
				if matches(target) {
					emitAt(pc, offset, target, core.XrefRIPRead)
				}
				if v == 0 {
					flushReg(int(raw & 0x1F))
				}
			}
			continue
		}

		// 7. ADRP + ADD (64-bit unsigned immediate): ADD Xd, Xn, #imm12{, LSL #12}.
		if raw&0xFF800000 == 0x91000000 {
			rn := int((raw >> 5) & 0x1F)
			rd := int(raw & 0x1F)
			if rn < len(adrp) && adrp[rn].valid && (offset-adrp[rn].offset) <= maxADRPWindow*4 {
				imm := uint64((raw >> 10) & 0xFFF)
				if (raw>>22)&1 != 0 {
					imm <<= 12
				}
				target := adrp[rn].page + imm
				adrp[rn].consumed = true
				if orig := adrp[rn].originReg; orig >= 0 && orig < len(adrp) && adrp[orig].valid && adrp[orig].pc == adrp[rn].pc {
					adrp[orig].consumed = true
				}
				if matches(target) {
					emitAt(pc, offset, target, core.XrefRIPAddress)
				}
				if rd < len(adrp) {
					if rd == rn {
						adrp[rd] = adrpEntry{}
					} else {
						flushReg(rd)
					}
				}
				continue
			}
			flushReg(rd)
			continue
		}

		// 8. ADRP + LDR/STR (unsigned immediate offset).
		if raw&0x3B000000 == 0x39000000 {
			kind, scale, isStore, isIntLoad, ok := decodeUnsignedImmMemOp(raw)
			if ok {
				rn := int((raw >> 5) & 0x1F)
				rt := int(raw & 0x1F)
				if rn < len(adrp) && adrp[rn].valid && (offset-adrp[rn].offset) <= maxADRPWindow*4 {
					imm12 := uint64((raw >> 10) & 0xFFF)
					target := adrp[rn].page + (imm12 << scale)
					adrp[rn].consumed = true
					if orig := adrp[rn].originReg; orig >= 0 && orig < len(adrp) && adrp[orig].valid && adrp[orig].pc == adrp[rn].pc {
						adrp[orig].consumed = true
					}
					if matches(target) {
						emitAt(pc, offset, target, kind)
					}
					if isIntLoad && rt < len(adrp) {
						if rt == rn {
							adrp[rt] = adrpEntry{}
						} else {
							flushReg(rt)
						}
					}
					continue
				}
				if !isStore && isIntLoad {
					flushReg(rt)
				}
				continue
			}
		}

		// 9. MOV Xd, Xm (ORR Xd, XZR, Xm) propagates an active ADRP page base.
		if raw&0xFFE0FFE0 == 0xAA0003E0 {
			rm := int((raw >> 16) & 0x1F)
			rd := int(raw & 0x1F)
			if rd < len(adrp) && rm < len(adrp) && rd != rm {
				flushReg(rd)
				if adrp[rm].valid && (offset-adrp[rm].offset) <= maxADRPWindow*4 {
					adrp[rd] = adrp[rm]
					// Mark copied entry consumed so standalone flush doesn't emit duplicates.
					adrp[rd].consumed = true
				}
			}
			continue
		}

		// 10. Invalidate ADRP state when another instruction writes a GPR.
		clobberADRP(raw, flushReg)
	}
	flushAll()
	return result, nil
}

func signExtendARM64(value uint32, bits uint) int64 {
	shift := 64 - bits
	return int64(uint64(value)<<shift) >> shift
}

func decodeUnsignedImmMemOp(raw uint32) (kind core.XrefKind, scale uint, isStore bool, isIntLoad bool, ok bool) {
	size := (raw >> 30) & 3
	v := (raw >> 26) & 1
	opc := (raw >> 22) & 3
	if v == 0 {
		switch opc {
		case 0:
			return core.XrefRIPWrite, uint(size), true, false, true
		case 1:
			return core.XrefRIPRead, uint(size), false, true, true
		case 2:
			if size < 3 {
				return core.XrefRIPRead, uint(size), false, true, true
			}
			return "", 0, false, false, false // PRFM
		case 3:
			if size < 2 {
				return core.XrefRIPRead, uint(size), false, true, true
			}
			return "", 0, false, false, false
		}
	} else {
		switch opc {
		case 0:
			return core.XrefRIPWrite, uint(size), true, false, true
		case 1:
			return core.XrefRIPRead, uint(size), false, false, true
		case 2:
			if size == 0 {
				return core.XrefRIPWrite, 4, true, false, true
			}
		case 3:
			if size == 0 {
				return core.XrefRIPRead, 4, false, false, true
			}
		}
	}
	return "", 0, false, false, false
}

// clobberADRP flushes any general-purpose destination register written by
// common AArch64 data-processing and load instructions so stale ADRP page
// values cannot produce false pairs later in the same block.
func clobberADRP(raw uint32, flushReg func(int)) {
	op0 := (raw >> 25) & 0xF
	switch {
	case op0&0xE == 0x8:
		// Data processing (immediate): MOVZ/MOVN/MOVK, SUB/SUBS/ADDS, AND/ORR/EOR, BFM, EXTR.
		flushReg(int(raw & 0x1F))
	case op0 == 0x5 || op0 == 0xD:
		// Data processing (register): logical, add/sub shifted/extended, CSEL, MUL/DIV/etc.
		flushReg(int(raw & 0x1F))
	case op0&0x5 == 0x4:
		// Loads & stores (op0 = x1x0):
		v := (raw >> 26) & 1
		if v == 0 {
			// Load pair (LDP / LDNP integer): bits 29:25 == 10100, bit 22 == 1.
			if raw&0x3E400000 == 0x28400000 {
				flushReg(int(raw & 0x1F))
				flushReg(int((raw >> 10) & 0x1F))
				return
			}
			// Load-exclusive / load-acquire (LDXR / LDAR): bits 29:24 == 001000, bit 22 == 1.
			if raw&0x3F400000 == 0x08400000 {
				flushReg(int(raw & 0x1F))
				return
			}
			// Other single-register loads (unscaled, pre/post-indexed, register offset):
			// bits 29:27 == 111, bit 26 == 0, bit 24 == 0, opc != 0.
			if raw&0x3F000000 == 0x38000000 && ((raw>>22)&3) != 0 {
				flushReg(int(raw & 0x1F))
			}
		}
	default:
		// MRS Xt, sysreg writes Xt.
		if raw&0xFFF00000 == 0xD5300000 {
			flushReg(int(raw & 0x1F))
		}
	}
}

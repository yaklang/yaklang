package arm

import (
	"context"
	"encoding/binary"
	"fmt"
	"strings"

	"golang.org/x/arch/arm/armasm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

type movwEntry struct {
	valid  bool
	lo     uint16
	offset int
}

const maxMOVWWindow = 64

// ScanXrefs decodes one 32-bit ARM or Thumb/Thumb-2 code region and extracts
// direct control-flow and PC-relative references:
//   - ARM32: B, BL, BLX (imm), PC-relative LDR/LDRB/LDRH/VLDR literal pool
//     loads (plus resolved 32-bit literal pool pointers), ADR (ADD/SUB Rd, PC),
//     and MOVW+MOVT 32-bit address pairs.
//   - Thumb / Thumb-2: 16-bit B, B<cc>, CBZ, CBNZ, PC-relative LDR, ADR;
//     32-bit BL, BLX, B.W, B<cc>.W, LDR.W [PC, #imm], ADR.W, and MOVW+MOVT.
func (Parser) ScanXrefs(ctx context.Context, request core.XrefRequest) ([]core.Xref, error) {
	if err := (Parser{}).Check(request.Target); err != nil {
		return nil, err
	}
	if request.Reader == nil || request.Reader.Size() < 2 {
		return nil, nil
	}
	data, err := request.Reader.Bytes(0, uint64(request.Reader.Size()))
	if err != nil {
		return nil, fmt.Errorf("arm: read code region at 0x%x: %w", request.Address, err)
	}
	if isThumbMode(request.Target.Mode) && !isARM32PLTRegion(data) {
		return scanThumbXrefs(ctx, data, request)
	}
	return scanARM32Xrefs(ctx, data, request)
}

// isARM32PLTHeader reports whether data begins with the standard 20-byte ARM
// ELF PLT0 lazy-resolver header (str lr,[sp,#-4]!; ldr lr,[pc,#4]; add lr,pc,lr;
// ldr pc,[lr,#8]!; .word <got_offset>).
func isARM32PLTHeader(data []byte) bool {
	if len(data) < 20 {
		return false
	}
	return binary.LittleEndian.Uint32(data[0:4]) == 0xe52de004 &&
		binary.LittleEndian.Uint32(data[4:8]) == 0xe59fe004 &&
		binary.LittleEndian.Uint32(data[8:12]) == 0xe08fe00e &&
		binary.LittleEndian.Uint32(data[12:16]) == 0xe5bef008
}

// isARM32PLTStubAt reports whether data[off:] starts with the standard 12-byte
// GNU ld ARMv7 PLT stub (add ip,pc,#imm; add ip,ip,#imm; ldr pc,[ip,#imm]!).
func isARM32PLTStubAt(data []byte, off int) bool {
	if off < 0 || off+12 > len(data) {
		return false
	}
	const opcodeMask = 0xfffff000
	return binary.LittleEndian.Uint32(data[off:off+4])&opcodeMask == 0xe28fc000 &&
		binary.LittleEndian.Uint32(data[off+4:off+8])&opcodeMask == 0xe28cc000 &&
		binary.LittleEndian.Uint32(data[off+8:off+12])&opcodeMask == 0xe5bcf000
}

// isARM32LLDPLTStubAt reports whether data[off:] starts with an LLD/gold PIC
// ARMv7 PLT stub (ldr ip,[pc,#4]; add ip,pc,ip; ldr pc,[ip]).
func isARM32LLDPLTStubAt(data []byte, off int) bool {
	if off < 0 || off+12 > len(data) {
		return false
	}
	return binary.LittleEndian.Uint32(data[off:off+4]) == 0xe59fc004 &&
		binary.LittleEndian.Uint32(data[off+4:off+8]) == 0xe08fc00c &&
		binary.LittleEndian.Uint32(data[off+8:off+12]) == 0xe59cf000
}

// isARM32PLTRegion reports whether an executable code region is an ARM32 .plt
// (or .plt.sec) section even when the enclosing image defaults to Thumb mode.
func isARM32PLTRegion(data []byte) bool {
	if isARM32PLTHeader(data) || isARM32PLTStubAt(data, 0) || isARM32LLDPLTStubAt(data, 0) {
		return true
	}
	// A 4-byte Thumb-to-ARM PLT veneer (bx pc; nop = 0x4778 0x46c0) can precede
	// an ARM PLT stub at the start of a sliced PLT window.
	if len(data) >= 16 && binary.LittleEndian.Uint32(data[0:4]) == 0x46c04778 {
		return isARM32PLTStubAt(data, 4) || isARM32LLDPLTStubAt(data, 4)
	}
	return false
}

func scanARM32Xrefs(ctx context.Context, data []byte, request core.XrefRequest) ([]core.Xref, error) {
	if len(data) < 4 {
		return nil, nil
	}
	matches := func(target uint64) bool {
		if request.Targets == nil {
			return true
		}
		return request.Targets[target]
	}
	formatWord := func(word []byte) string {
		inst, decodeErr := armasm.Decode(word, armasm.ModeARM)
		if decodeErr != nil {
			return fmt.Sprintf(".word 0x%08x", binary.LittleEndian.Uint32(word))
		}
		return strings.TrimSpace(armasm.GNUSyntax(inst))
	}

	result := make([]core.Xref, 0, 64)
	emitAt := func(pc uint64, offset int, target uint64, kind core.XrefKind) {
		word := data[offset : offset+4]
		raw := append([]byte(nil), word...)
		result = append(result, core.Xref{
			From:        pc,
			To:          target,
			Kind:        kind,
			Instruction: formatWord(word),
			Size:        4,
			Raw:         raw,
		})
	}
	emitLiteralPool := func(pc uint64, offset int, poolAddr uint64) {
		if matches(poolAddr) {
			emitAt(pc, offset, poolAddr, core.XrefRIPRead)
		}
		// ARM32 compilers place 32-bit addresses of external globals/strings in
		// nearby literal pools inside the code section. Resolve the slot when
		// it falls inside the scanned region.
		if poolAddr >= request.Address {
			delta := poolAddr - request.Address
			if delta+4 <= uint64(len(data)) {
				ptr := uint64(binary.LittleEndian.Uint32(data[delta : delta+4]))
				if ptr != 0 && ptr != poolAddr && matches(ptr) {
					emitAt(pc, offset, ptr, core.XrefAbsolute)
				}
			}
		}
	}

	var movw [16]movwEntry
	clearMOVW := func() { movw = [16]movwEntry{} }
	clearCallerMOVW := func() {
		for r := 0; r <= 3; r++ {
			movw[r] = movwEntry{}
		}
		movw[12] = movwEntry{}
		movw[14] = movwEntry{}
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
		if offset == 0 && isARM32PLTHeader(data) {
			// Skip the 20-byte PLT0 resolver header (including its GOT-offset
			// literal at offset 16) so its data word is never misdecoded.
			clearMOVW()
			offset += 16
			continue
		}
		if isARM32PLTStubAt(data, offset) {
			w0 := binary.LittleEndian.Uint32(data[offset : offset+4])
			w1 := binary.LittleEndian.Uint32(data[offset+4 : offset+8])
			w2 := binary.LittleEndian.Uint32(data[offset+8 : offset+12])
			imm0 := uint64(rotRight32(w0&0xFF, ((w0>>8)&0xF)*2))
			imm1 := uint64(rotRight32(w1&0xFF, ((w1>>8)&0xF)*2))
			imm2 := uint64(w2 & 0xFFF)
			gotSlot := uint64(uint32(pc + 8 + imm0 + imm1 + imm2))
			if matches(gotSlot) {
				emitAt(pc, offset, gotSlot, core.XrefRIPRead)
			}
			clearMOVW()
			offset += 8
			continue
		}
		if isARM32LLDPLTStubAt(data, offset) && offset+16 <= limit {
			rel := int64(int32(binary.LittleEndian.Uint32(data[offset+12 : offset+16])))
			gotSlot := uint64(uint32(int64(pc) + 12 + rel))
			if matches(gotSlot) {
				emitAt(pc, offset, gotSlot, core.XrefRIPRead)
			}
			clearMOVW()
			offset += 12
			continue
		}
		raw := binary.LittleEndian.Uint32(data[offset : offset+4])
		cond := raw >> 28

		// 1. Unconditional BLX imm (0xFAxxxxxx / 0xFBxxxxxx).
		if raw&0xFE000000 == 0xFA000000 {
			h := (raw >> 24) & 1
			off := (signExtendARM(raw&0x00FFFFFF, 24) << 2) | int64(h<<1)
			target := uint64(uint32(int64(pc) + 8 + off))
			if matches(target) {
				emitAt(pc, offset, target, core.XrefCall)
			}
			clearCallerMOVW()
			continue
		}
		if cond == 0xF {
			continue
		}

		// 2. B / BL (cond != 15).
		switch (raw >> 24) & 0xF {
		case 0xB: // BL
			off := signExtendARM(raw&0x00FFFFFF, 24) << 2
			target := uint64(uint32(int64(pc) + 8 + off))
			if matches(target) {
				emitAt(pc, offset, target, core.XrefCall)
			}
			clearCallerMOVW()
			continue
		case 0xA: // B
			off := signExtendARM(raw&0x00FFFFFF, 24) << 2
			target := uint64(uint32(int64(pc) + 8 + off))
			if matches(target) {
				emitAt(pc, offset, target, core.XrefJump)
			}
			if cond == 0xE {
				clearMOVW()
			}
			continue
		}

		// 3. PC-relative LDR / LDRB [PC, #±imm12] (P=1, W=0, L=1, Rn=15).
		if raw&0x0F3F0000 == 0x051F0000 {
			imm12 := int64(raw & 0xFFF)
			if (raw>>23)&1 == 0 {
				imm12 = -imm12
			}
			target := uint64(uint32(int64(pc) + 8 + imm12))
			emitLiteralPool(pc, offset, target)
			rd := int((raw >> 12) & 0xF)
			movw[rd] = movwEntry{}
			continue
		}

		// 4. PC-relative extra loads LDRH/LDRSB/LDRSH/LDRD [PC, #±imm8].
		if raw&0x0F5F0090 == 0x015F0090 && (raw&0x00000060) != 0 {
			imm8 := int64(((raw >> 4) & 0xF0) | (raw & 0xF))
			if (raw>>23)&1 == 0 {
				imm8 = -imm8
			}
			target := uint64(uint32(int64(pc) + 8 + imm8))
			if matches(target) {
				emitAt(pc, offset, target, core.XrefRIPRead)
			}
			rd := int((raw >> 12) & 0xF)
			movw[rd] = movwEntry{}
			continue
		}

		// 5. VFP PC-relative VLDR [PC, #±imm8*4].
		if raw&0x0F3F0E00 == 0x0D1F0A00 {
			imm := int64(raw&0xFF) << 2
			if (raw>>23)&1 == 0 {
				imm = -imm
			}
			target := uint64(uint32(int64(pc) + 8 + imm))
			if matches(target) {
				emitAt(pc, offset, target, core.XrefRIPRead)
			}
			continue
		}

		// 6. ADR: ADD/SUB Rd, PC, #rotated_imm8.
		if raw&0x0FEF0000 == 0x028F0000 || raw&0x0FEF0000 == 0x024F0000 {
			imm := int64(rotRight32(raw&0xFF, ((raw>>8)&0xF)*2))
			if raw&0x0FEF0000 == 0x024F0000 {
				imm = -imm
			}
			target := uint64(uint32(int64(pc) + 8 + imm))
			if matches(target) {
				emitAt(pc, offset, target, core.XrefRIPAddress)
			}
			rd := int((raw >> 12) & 0xF)
			movw[rd] = movwEntry{}
			continue
		}

		// 7. MOVW + MOVT pair -> 32-bit absolute address.
		if raw&0x0FF00000 == 0x03000000 { // MOVW Rd, #imm16
			rd := int((raw >> 12) & 0xF)
			lo := uint16(((raw >> 4) & 0xF000) | (raw & 0xFFF))
			movw[rd] = movwEntry{valid: true, lo: lo, offset: offset}
			continue
		}
		if raw&0x0FF00000 == 0x03400000 { // MOVT Rd, #imm16
			rd := int((raw >> 12) & 0xF)
			hi := uint16(((raw >> 4) & 0xF000) | (raw & 0xFFF))
			if movw[rd].valid && (offset-movw[rd].offset) <= maxMOVWWindow*4 {
				target := (uint64(hi) << 16) | uint64(movw[rd].lo)
				if matches(target) {
					emitAt(pc, offset, target, core.XrefAbsolute)
				}
			}
			movw[rd] = movwEntry{}
			continue
		}

		// 8. Clear MOVW state on writes to Rd or indirect return (BX LR / POP {..., PC}).
		if raw&0x0FFFFFF0 == 0x012FFF10 { // BX Rm
			clearMOVW()
			continue
		}
		if raw&0x0C000000 == 0x00000000 { // Data processing writes Rd
			rd := int((raw >> 12) & 0xF)
			movw[rd] = movwEntry{}
		}
	}
	return result, nil
}

func scanThumbXrefs(ctx context.Context, data []byte, request core.XrefRequest) ([]core.Xref, error) {
	matches := func(target uint64) bool {
		if request.Targets == nil {
			return true
		}
		return request.Targets[target]
	}
	formatBytes := func(rawBytes []byte) string {
		if len(rawBytes) == 2 {
			hw := binary.LittleEndian.Uint16(rawBytes)
			dec, ok := decodeThumb16(hw, 14)
			if ok {
				if dec.text != "" {
					return dec.text
				}
				if !dec.undefined {
					return strings.TrimSpace(armasm.GNUSyntax(dec.inst))
				}
			}
			return fmt.Sprintf(".short 0x%04x", hw)
		}
		hw1 := binary.LittleEndian.Uint16(rawBytes[0:2])
		hw2 := binary.LittleEndian.Uint16(rawBytes[2:4])
		dec, ok := decodeThumb32(hw1, hw2)
		if ok {
			if dec.text != "" {
				return dec.text
			}
			if !dec.undefined {
				return strings.TrimSpace(armasm.GNUSyntax(dec.inst))
			}
		}
		return fmt.Sprintf(".word 0x%04x%04x", hw1, hw2)
	}

	result := make([]core.Xref, 0, 64)
	emitAt := func(pc uint64, offset, size int, target uint64, kind core.XrefKind) {
		rawBytes := data[offset : offset+size]
		rawCopy := append([]byte(nil), rawBytes...)
		result = append(result, core.Xref{
			From:        pc,
			To:          target,
			Kind:        kind,
			Instruction: formatBytes(rawBytes),
			Size:        size,
			Raw:         rawCopy,
		})
	}
	emitLiteralPool := func(pc uint64, offset, size int, poolAddr uint64) {
		if matches(poolAddr) {
			emitAt(pc, offset, size, poolAddr, core.XrefRIPRead)
		}
		if poolAddr >= request.Address {
			delta := poolAddr - request.Address
			if delta+4 <= uint64(len(data)) {
				ptr := uint64(binary.LittleEndian.Uint32(data[delta : delta+4]))
				if ptr != 0 && ptr != poolAddr && matches(ptr) {
					emitAt(pc, offset, size, ptr, core.XrefAbsolute)
				}
			}
		}
	}

	var movw [16]movwEntry
	clearMOVW := func() { movw = [16]movwEntry{} }
	clearCallerMOVW := func() {
		for r := 0; r <= 3; r++ {
			movw[r] = movwEntry{}
		}
		movw[12] = movwEntry{}
		movw[14] = movwEntry{}
	}

	steps := 0
	for offset := 0; offset+2 <= len(data); {
		if steps&0x3fff == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if request.Progress != nil {
				request.Progress(uint64(offset), uint64(len(data)))
			}
		}
		steps++
		pc := request.Address + uint64(offset)
		hw1 := binary.LittleEndian.Uint16(data[offset : offset+2])

		// 32-bit Thumb-2 instruction.
		if isThumb32Prefix(hw1) {
			if offset+4 > len(data) {
				break
			}
			hw2 := binary.LittleEndian.Uint16(data[offset+2 : offset+4])
			if hw1&0xF800 == 0xF000 && hw2&0x8000 != 0 {
				s := uint32((hw1 >> 10) & 1)
				j1 := uint32((hw2 >> 13) & 1)
				j2 := uint32((hw2 >> 11) & 1)
				imm11 := uint32(hw2 & 0x7FF)
				switch hw2 & 0xD000 {
				case 0xD000: // BL
					i1 := (^(j1 ^ s)) & 1
					i2 := (^(j2 ^ s)) & 1
					imm10 := uint32(hw1 & 0x3FF)
					off := signExtendARM((s<<24)|(i1<<23)|(i2<<22)|(imm10<<12)|(imm11<<1), 25)
					target := uint64(uint32(int64(pc) + 4 + off))
					if matches(target) {
						emitAt(pc, offset, 4, target, core.XrefCall)
					}
					clearCallerMOVW()
				case 0xC000: // BLX <label> (bit 0 / H must be 0)
					if hw2&1 == 0 {
						i1 := (^(j1 ^ s)) & 1
						i2 := (^(j2 ^ s)) & 1
						imm10 := uint32(hw1 & 0x3FF)
						off := signExtendARM((s<<24)|(i1<<23)|(i2<<22)|(imm10<<12)|((imm11&^1)<<1), 25)
						target := uint64(uint32(int64((pc+4)&^3) + off))
						if matches(target) {
							emitAt(pc, offset, 4, target, core.XrefCall)
						}
						clearCallerMOVW()
					}
				case 0x9000: // B.W (unconditional)
					i1 := (^(j1 ^ s)) & 1
					i2 := (^(j2 ^ s)) & 1
					imm10 := uint32(hw1 & 0x3FF)
					off := signExtendARM((s<<24)|(i1<<23)|(i2<<22)|(imm10<<12)|(imm11<<1), 25)
					target := uint64(uint32(int64(pc) + 4 + off))
					if matches(target) {
						emitAt(pc, offset, 4, target, core.XrefJump)
					}
					clearMOVW()
				case 0x8000: // B<cc>.W (conditional)
					cond := (hw1 >> 6) & 0xF
					if cond < 0xE {
						imm6 := uint32(hw1 & 0x3F)
						off := signExtendARM((s<<20)|(j2<<19)|(j1<<18)|(imm6<<12)|(imm11<<1), 21)
						target := uint64(uint32(int64(pc) + 4 + off))
						if matches(target) {
							emitAt(pc, offset, 4, target, core.XrefJump)
						}
					}
				}
			} else if hw1&0xFF7F == 0xF85F {
				// LDR.W Rt, [PC, #±imm12]
				imm12 := int64(hw2 & 0xFFF)
				if (hw1>>7)&1 == 0 {
					imm12 = -imm12
				}
				target := uint64(uint32(int64((pc+4)&^3) + imm12))
				emitLiteralPool(pc, offset, 4, target)
				rt := int((hw2 >> 12) & 0xF)
				movw[rt] = movwEntry{}
			} else if hw1&0xFBFF == 0xF20F || hw1&0xFBFF == 0xF2AF {
				// ADR.W Rd, label (ADDW/SUBW Rd, PC, #imm12)
				imm12 := int64(((uint32(hw1)>>10)&1)<<11 | ((uint32(hw2)>>12)&7)<<8 | uint32(hw2&0xFF))
				if hw1&0xFBFF == 0xF2AF {
					imm12 = -imm12
				}
				target := uint64(uint32(int64((pc+4)&^3) + imm12))
				if matches(target) {
					emitAt(pc, offset, 4, target, core.XrefRIPAddress)
				}
				rd := int((hw2 >> 8) & 0xF)
				movw[rd] = movwEntry{}
			} else if hw1&0xFBF0 == 0xF240 && hw2&0x8000 == 0 {
				// MOVW Rd, #imm16
				rd := int((hw2 >> 8) & 0xF)
				lo := uint16(((uint32(hw1) & 0xF) << 12) | (((uint32(hw1) >> 10) & 1) << 11) | (((uint32(hw2) >> 12) & 7) << 8) | uint32(hw2&0xFF))
				movw[rd] = movwEntry{valid: true, lo: lo, offset: offset}
			} else if hw1&0xFBF0 == 0xF2C0 && hw2&0x8000 == 0 {
				// MOVT Rd, #imm16
				rd := int((hw2 >> 8) & 0xF)
				hi := uint16(((uint32(hw1) & 0xF) << 12) | (((uint32(hw1) >> 10) & 1) << 11) | (((uint32(hw2) >> 12) & 7) << 8) | uint32(hw2&0xFF))
				if movw[rd].valid && (offset-movw[rd].offset) <= maxMOVWWindow*4 {
					target := (uint64(hi) << 16) | uint64(movw[rd].lo)
					if matches(target) {
						emitAt(pc, offset, 4, target, core.XrefAbsolute)
					}
				}
				movw[rd] = movwEntry{}
			}
			offset += 4
			continue
		}

		// 16-bit Thumb instruction.
		switch {
		case hw1&0xF800 == 0x4800: // LDR Rt, [PC, #imm8*4]
			target := ((pc + 4) &^ 3) + uint64(hw1&0xFF)*4
			emitLiteralPool(pc, offset, 2, target)
			movw[(hw1>>8)&7] = movwEntry{}
		case hw1&0xF800 == 0xA000: // ADR Rd, [PC, #imm8*4]
			target := ((pc + 4) &^ 3) + uint64(hw1&0xFF)*4
			if matches(target) {
				emitAt(pc, offset, 2, target, core.XrefRIPAddress)
			}
			movw[(hw1>>8)&7] = movwEntry{}
		case hw1&0xF800 == 0xE000: // B imm11
			off := signExtendARM(uint32(hw1&0x7FF), 11) << 1
			target := uint64(uint32(int64(pc) + 4 + off))
			if matches(target) {
				emitAt(pc, offset, 2, target, core.XrefJump)
			}
			clearMOVW()
		case hw1&0xF000 == 0xD000 && ((hw1>>8)&0xF) < 0xE: // B<cc> imm8
			off := signExtendARM(uint32(hw1&0xFF), 8) << 1
			target := uint64(uint32(int64(pc) + 4 + off))
			if matches(target) {
				emitAt(pc, offset, 2, target, core.XrefJump)
			}
		case hw1&0xF500 == 0xB100: // CBZ / CBNZ
			imm := uint64(((hw1>>9)&1)<<6 | ((hw1>>3)&0x1F)<<1)
			target := uint64(uint32(pc + 4 + imm))
			if matches(target) {
				emitAt(pc, offset, 2, target, core.XrefJump)
			}
		case hw1&0xFF80 == 0x4700: // BX Rm
			clearMOVW()
		case hw1&0xFF80 == 0x4780: // BLX Rm
			clearCallerMOVW()
		}
		offset += 2
	}
	return result, nil
}

func isThumb32Prefix(hw uint16) bool {
	top := hw >> 11
	return top == 0x1D || top == 0x1E || top == 0x1F
}

func signExtendARM(value uint32, bits uint) int64 {
	shift := 64 - bits
	return int64(uint64(value)<<shift) >> shift
}

func rotRight32(value, shift uint32) uint32 {
	shift &= 31
	if shift == 0 {
		return value
	}
	return (value >> shift) | (value << (32 - shift))
}

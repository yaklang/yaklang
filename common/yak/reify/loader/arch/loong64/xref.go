package loong64

import (
	"context"
	"encoding/binary"
	"fmt"
	"strings"

	"golang.org/x/arch/loong64/loong64asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

type pcBaseEntry struct {
	valid     bool
	consumed  bool
	addr      uint64
	pc        uint64
	offset    int
	originReg int
}

const maxPCBaseWindow = 512

// ScanXrefs decodes one LoongArch64 code region and extracts direct
// control-flow and PC-relative references:
//   - BL (call), B / BEQ / BNE / BLT / BGE / BLTU / BGEU / BEQZ / BNEZ /
//     BCEQZ / BCNEZ (jump)
//   - PCADDI (direct PC-relative address)
//   - PCALAU12I / PCADDU12I / PCADDU18I paired with ADDI.W/ADDI.D/ORI
//     (address), LD.*/FLD.* (read), ST.*/FST.* (write), or JIRL (call/jump).
func (Parser) ScanXrefs(ctx context.Context, request core.XrefRequest) ([]core.Xref, error) {
	if err := checkTarget(request.Target); err != nil {
		return nil, err
	}
	if request.Reader == nil || request.Reader.Size() < 4 {
		return nil, nil
	}
	data, err := request.Reader.Bytes(0, uint64(request.Reader.Size()))
	if err != nil {
		return nil, fmt.Errorf("%s: read code region at 0x%x: %w", architectureName, request.Address, err)
	}
	matches := func(target uint64) bool {
		if request.Targets == nil {
			return true
		}
		return request.Targets[target]
	}
	formatWord := func(word []byte) string {
		inst, decodeErr := loong64asm.Decode(word)
		if decodeErr != nil {
			return fmt.Sprintf(".word 0x%08x", binary.LittleEndian.Uint32(word))
		}
		return strings.TrimSpace(inst.String())
	}

	result := make([]core.Xref, 0, 64)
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

	var bases [32]pcBaseEntry
	flushReg := func(reg int) {
		if reg <= 0 || reg >= len(bases) {
			return
		}
		entry := bases[reg]
		if entry.valid && !entry.consumed && matches(entry.addr) {
			emitAt(entry.pc, entry.offset, entry.addr, core.XrefRIPAddress)
		}
		bases[reg] = pcBaseEntry{}
	}
	flushAll := func() {
		for reg := 1; reg < len(bases); reg++ {
			if bases[reg].valid {
				flushReg(reg)
			}
		}
	}
	flushCallerSaved := func() {
		// LoongArch64 ABI: r1(ra), r4-r20 are caller-saved; r22-r31 are callee-saved.
		flushReg(1)
		for reg := 4; reg <= 20; reg++ {
			flushReg(reg)
		}
	}
	markConsumed := func(rj int) {
		bases[rj].consumed = true
		if orig := bases[rj].originReg; orig > 0 && orig < len(bases) && bases[orig].valid && bases[orig].pc == bases[rj].pc {
			bases[orig].consumed = true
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
		op6 := raw >> 26
		rd := int(raw & 0x1F)
		rj := int((raw >> 5) & 0x1F)

		// 1. Direct branches & calls (6-bit opcode 0x10..0x1B).
		switch op6 {
		case 0x15: // BL offs26
			off := signExtendLA(((raw&0x3FF)<<16)|((raw>>10)&0xFFFF), 26) << 2
			target := uint64(int64(pc) + off)
			if matches(target) {
				emitAt(pc, offset, target, core.XrefCall)
			}
			flushCallerSaved()
			continue
		case 0x14: // B offs26
			off := signExtendLA(((raw&0x3FF)<<16)|((raw>>10)&0xFFFF), 26) << 2
			target := uint64(int64(pc) + off)
			if matches(target) {
				emitAt(pc, offset, target, core.XrefJump)
			}
			flushAll()
			continue
		case 0x10, 0x11, 0x12: // BEQZ / BNEZ / BCEQZ / BCNEZ (offs21)
			off := signExtendLA(((raw&0x1F)<<16)|((raw>>10)&0xFFFF), 21) << 2
			target := uint64(int64(pc) + off)
			if matches(target) {
				emitAt(pc, offset, target, core.XrefJump)
			}
			continue
		case 0x16, 0x17, 0x18, 0x19, 0x1A, 0x1B: // BEQ/BNE/BLT/BGE/BLTU/BGEU (offs16)
			off := signExtendLA((raw>>10)&0xFFFF, 16) << 2
			target := uint64(int64(pc) + off)
			if matches(target) {
				emitAt(pc, offset, target, core.XrefJump)
			}
			continue
		case 0x13: // JIRL rd, rj, offs16
			off := signExtendLA((raw>>10)&0xFFFF, 16) << 2
			if rj != 0 && bases[rj].valid && (offset-bases[rj].offset) <= maxPCBaseWindow*4 {
				target := uint64(int64(bases[rj].addr) + off)
				markConsumed(rj)
				kind := core.XrefJump
				if rd == 1 {
					kind = core.XrefCall
				}
				if matches(target) {
					emitAt(pc, offset, target, kind)
				}
			}
			if rd == 1 {
				flushCallerSaved()
			} else {
				flushAll()
			}
			continue
		}

		// 2. PC-relative upper address builders (7-bit opcode raw>>25).
		switch raw >> 25 {
		case 0x0C: // PCADDI rd, si20
			off := signExtendLA((raw>>5)&0xFFFFF, 20) << 2
			target := uint64(int64(pc) + off)
			if matches(target) {
				emitAt(pc, offset, target, core.XrefRIPAddress)
			}
			flushReg(rd)
			continue
		case 0x0D: // PCALAU12I rd, si20
			if rd != 0 {
				off := signExtendLA((raw>>5)&0xFFFFF, 20) << 12
				base := uint64(int64(pc&^0xFFF) + off)
				flushReg(rd)
				bases[rd] = pcBaseEntry{valid: true, addr: base, pc: pc, offset: offset, originReg: rd}
			}
			continue
		case 0x0E: // PCADDU12I rd, si20
			if rd != 0 {
				off := signExtendLA((raw>>5)&0xFFFFF, 20) << 12
				base := uint64(int64(pc) + off)
				flushReg(rd)
				bases[rd] = pcBaseEntry{valid: true, addr: base, pc: pc, offset: offset, originReg: rd}
			}
			continue
		case 0x0F: // PCADDU18I rd, si20
			if rd != 0 {
				off := signExtendLA((raw>>5)&0xFFFFF, 20) << 18
				base := uint64(int64(pc) + off)
				flushReg(rd)
				bases[rd] = pcBaseEntry{valid: true, addr: base, pc: pc, offset: offset, originReg: rd}
			}
			continue
		case 0x0A: // LU12I.W rd, si20
			flushReg(rd)
			continue
		}

		// 3. 10-bit opcode instructions (raw >> 22): ADDI, ORI, LD.*, ST.*, FLD.*, FST.*.
		op10 := raw >> 22
		switch op10 {
		case 0x00A, 0x00B: // ADDI.W / ADDI.D
			si12 := signExtendLA((raw>>10)&0xFFF, 12)
			if rj != 0 && bases[rj].valid && (offset-bases[rj].offset) <= maxPCBaseWindow*4 {
				target := uint64(int64(bases[rj].addr) + si12)
				markConsumed(rj)
				if matches(target) {
					emitAt(pc, offset, target, core.XrefRIPAddress)
				}
				if rd == rj {
					bases[rd] = pcBaseEntry{}
				} else {
					flushReg(rd)
				}
			} else {
				flushReg(rd)
			}
			continue
		case 0x00E: // ORI
			ui12 := uint64((raw >> 10) & 0xFFF)
			if rj != 0 && bases[rj].valid && (offset-bases[rj].offset) <= maxPCBaseWindow*4 {
				target := bases[rj].addr | ui12
				markConsumed(rj)
				if matches(target) {
					emitAt(pc, offset, target, core.XrefRIPAddress)
				}
				if rd == rj {
					bases[rd] = pcBaseEntry{}
				} else {
					flushReg(rd)
				}
			} else {
				flushReg(rd)
			}
			continue
		case 0x0A0, 0x0A1, 0x0A2, 0x0A3, 0x0A8, 0x0A9, 0x0AA, 0x0AC, 0x0AE:
			// LD.B/H/W/D/BU/HU/WU, FLD.S/D
			si12 := signExtendLA((raw>>10)&0xFFF, 12)
			if rj != 0 && bases[rj].valid && (offset-bases[rj].offset) <= maxPCBaseWindow*4 {
				target := uint64(int64(bases[rj].addr) + si12)
				markConsumed(rj)
				if matches(target) {
					emitAt(pc, offset, target, core.XrefRIPRead)
				}
			}
			if op10 <= 0x0AA { // integer loads clobber GPR rd
				if rd == rj {
					bases[rd] = pcBaseEntry{}
				} else {
					flushReg(rd)
				}
			}
			continue
		case 0x0A4, 0x0A5, 0x0A6, 0x0A7, 0x0AD, 0x0AF:
			// ST.B/H/W/D, FST.S/D
			si12 := signExtendLA((raw>>10)&0xFFF, 12)
			if rj != 0 && bases[rj].valid && (offset-bases[rj].offset) <= maxPCBaseWindow*4 {
				target := uint64(int64(bases[rj].addr) + si12)
				markConsumed(rj)
				if matches(target) {
					emitAt(pc, offset, target, core.XrefRIPWrite)
				}
			}
			continue
		}

		// 4. Register copy: OR rd, rj, r0 (MOVE rd, rj).
		if raw>>15 == 0x002A && ((raw>>10)&0x1F) == 0 {
			if rd != 0 && rj != 0 && rd != rj {
				flushReg(rd)
				if bases[rj].valid && (offset-bases[rj].offset) <= maxPCBaseWindow*4 {
					bases[rd] = bases[rj]
					bases[rd].consumed = true
				}
			}
			continue
		}

		// 5. System traps / generic GPR destination clobbering.
		if raw>>15 == 0x0054 || raw>>15 == 0x0056 { // BREAK / SYSCALL
			flushAll()
			continue
		}
		if rd != 0 && op6 < 0x10 {
			flushReg(rd)
		}
	}
	flushAll()
	return result, nil
}

func signExtendLA(value uint32, bits uint) int64 {
	shift := 64 - bits
	return int64(uint64(value)<<shift) >> shift
}

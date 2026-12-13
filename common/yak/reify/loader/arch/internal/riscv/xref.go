package riscv

import (
	"context"
	"encoding/binary"
	"fmt"
	"strings"

	"golang.org/x/arch/riscv64/riscv64asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

type auipcEntry struct {
	valid     bool
	consumed  bool
	base      uint64
	pc        uint64
	offset    int
	originReg int
}

const maxAUIPCWindow = 512

// ScanXrefs decodes one RISC-V (RV32/RV64, with C compressed extension) code
// region and extracts direct control-flow and PC-relative references:
//   - JAL / C.JAL (call when rd is ra/t0, jump otherwise)
//   - C.J / B-type conditional branches / C.BEQZ / C.BNEZ (jump)
//   - AUIPC + ADDI/ADDIW (PC-relative address), AUIPC + load/store (PC-relative
//     read/write), and AUIPC + JALR/C.JALR/C.JR (PC-relative call/jump),
//     including register copies via MV and standalone AUIPC page references.
func ScanXrefs(ctx context.Context, profile Profile, request core.XrefRequest) ([]core.Xref, error) {
	if err := profile.Check(request.Target); err != nil {
		return nil, err
	}
	if request.Reader == nil || request.Reader.Size() < 2 {
		return nil, nil
	}
	data, err := request.Reader.Bytes(0, uint64(request.Reader.Size()))
	if err != nil {
		return nil, fmt.Errorf("%s: read code region at 0x%x: %w", profile.Name, request.Address, err)
	}
	maskAddr := func(addr uint64) uint64 {
		if profile.Bits == 32 {
			return uint64(uint32(addr))
		}
		return addr
	}
	matches := func(target uint64) bool {
		if request.Targets == nil {
			return true
		}
		return request.Targets[target]
	}
	formatBytes := func(rawBytes []byte) string {
		if profile.Bits == 32 && len(rawBytes) == 2 {
			if jal, ok := compressedJAL(rawBytes); ok {
				return strings.TrimSpace(jal.String())
			}
		}
		inst, decodeErr := riscv64asm.Decode(rawBytes)
		if decodeErr != nil {
			if len(rawBytes) == 2 {
				return fmt.Sprintf(".half 0x%04x", binary.LittleEndian.Uint16(rawBytes))
			}
			return fmt.Sprintf(".word 0x%08x", binary.LittleEndian.Uint32(rawBytes))
		}
		return strings.TrimSpace(inst.String())
	}

	result := make([]core.Xref, 0, 64)
	emitAt := func(from uint64, offset, size int, target uint64, kind core.XrefKind) {
		rawBytes := data[offset : offset+size]
		rawCopy := append([]byte(nil), rawBytes...)
		result = append(result, core.Xref{
			From:        from,
			To:          target,
			Kind:        kind,
			Instruction: formatBytes(rawBytes),
			Size:        size,
			Raw:         rawCopy,
		})
	}

	var auipc [32]auipcEntry
	flushReg := func(reg int) {
		if reg <= 0 || reg >= len(auipc) {
			return
		}
		entry := auipc[reg]
		if entry.valid && !entry.consumed && matches(entry.base) {
			emitAt(entry.pc, entry.offset, 4, entry.base, core.XrefRIPAddress)
		}
		auipc[reg] = auipcEntry{}
	}
	flushAll := func() {
		for reg := 1; reg < len(auipc); reg++ {
			if auipc[reg].valid {
				flushReg(reg)
			}
		}
	}
	flushCallerSaved := func() {
		// RISC-V calling convention caller-saved: x1(ra), x5-x7(t0-t2),
		// x10-x17(a0-a7), x28-x31(t3-t6).
		flushReg(1)
		for reg := 5; reg <= 7; reg++ {
			flushReg(reg)
		}
		for reg := 10; reg <= 17; reg++ {
			flushReg(reg)
		}
		for reg := 28; reg <= 31; reg++ {
			flushReg(reg)
		}
	}
	markConsumed := func(rs int) {
		auipc[rs].consumed = true
		if orig := auipc[rs].originReg; orig > 0 && orig < len(auipc) && auipc[orig].valid && auipc[orig].pc == auipc[rs].pc {
			auipc[orig].consumed = true
		}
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
		hw := binary.LittleEndian.Uint16(data[offset : offset+2])

		// 16-bit compressed instruction (low two bits != 0b11).
		if hw&0x3 != 0x3 {
			op := hw & 0x3
			funct3 := (hw >> 13) & 0x7
			switch op {
			case 0x0:
				// C.LW / C.LD / C.FLW / C.FLD / C.SW / C.SD / C.FSW / C.FSD
				rs1 := 8 + int((hw>>7)&0x7)
				rd := 8 + int((hw>>2)&0x7)
				if funct3 == 2 || funct3 == 3 || funct3 == 6 || funct3 == 7 {
					var imm uint64
					if funct3 == 2 || funct3 == 6 { // LW / SW (scaled by 4)
						imm = uint64(((hw>>6)&1)<<2 | ((hw>>10)&7)<<3 | ((hw>>5)&1)<<6)
					} else { // LD / SD (scaled by 8)
						imm = uint64(((hw>>10)&7)<<3 | ((hw>>5)&3)<<6)
					}
					if auipc[rs1].valid && (offset-auipc[rs1].offset) <= maxAUIPCWindow*4 {
						target := maskAddr(auipc[rs1].base + imm)
						markConsumed(rs1)
						kind := core.XrefRIPRead
						if funct3 == 6 || funct3 == 7 {
							kind = core.XrefRIPWrite
						}
						if matches(target) {
							emitAt(pc, offset, 2, target, kind)
						}
					}
					if funct3 == 2 || funct3 == 3 {
						if rd == rs1 {
							auipc[rd] = auipcEntry{}
						} else {
							flushReg(rd)
						}
					}
				} else if funct3 == 0 && hw != 0 { // C.ADDI4SPN
					flushReg(rd)
				}
			case 0x1:
				switch funct3 {
				case 1:
					if profile.Bits == 32 {
						// RV32 C.JAL
						target := maskAddr(uint64(int64(pc) + decodeCJOffset(hw)))
						if matches(target) {
							emitAt(pc, offset, 2, target, core.XrefCall)
						}
						flushCallerSaved()
					} else {
						// RV64 C.ADDIW
						rd := int((hw >> 7) & 0x1F)
						if rd != 0 {
							imm := decodeCIImm(hw)
							if auipc[rd].valid && (offset-auipc[rd].offset) <= maxAUIPCWindow*4 {
								target := maskAddr(uint64(int64(auipc[rd].base) + imm))
								markConsumed(rd)
								if matches(target) {
									emitAt(pc, offset, 2, target, core.XrefRIPAddress)
								}
								auipc[rd] = auipcEntry{}
							} else {
								flushReg(rd)
							}
						}
					}
				case 5: // C.J
					target := maskAddr(uint64(int64(pc) + decodeCJOffset(hw)))
					if matches(target) {
						emitAt(pc, offset, 2, target, core.XrefJump)
					}
					flushAll()
				case 6, 7: // C.BEQZ / C.BNEZ
					target := maskAddr(uint64(int64(pc) + decodeCBOffset(hw)))
					if matches(target) {
						emitAt(pc, offset, 2, target, core.XrefJump)
					}
				case 0: // C.ADDI
					rd := int((hw >> 7) & 0x1F)
					if rd != 0 {
						imm := decodeCIImm(hw)
						if auipc[rd].valid && (offset-auipc[rd].offset) <= maxAUIPCWindow*4 {
							target := maskAddr(uint64(int64(auipc[rd].base) + imm))
							markConsumed(rd)
							if matches(target) {
								emitAt(pc, offset, 2, target, core.XrefRIPAddress)
							}
							auipc[rd] = auipcEntry{}
						} else {
							flushReg(rd)
						}
					}
				case 2, 3: // C.LI / C.LUI / C.ADDI16SP
					rd := int((hw >> 7) & 0x1F)
					if rd != 0 {
						flushReg(rd)
					}
				case 4: // C.SRLI / C.SRAI / C.ANDI / C.SUB / C.XOR / C.OR / C.AND
					rd := 8 + int((hw>>7)&0x7)
					flushReg(rd)
				}
			case 0x2:
				rd := int((hw >> 7) & 0x1F)
				rs2 := int((hw >> 2) & 0x1F)
				switch funct3 {
				case 4:
					bit12 := (hw >> 12) & 1
					if bit12 == 0 {
						if rs2 == 0 && rd != 0 {
							// C.JR rs1
							if auipc[rd].valid && (offset-auipc[rd].offset) <= maxAUIPCWindow*4 {
								target := maskAddr(auipc[rd].base)
								markConsumed(rd)
								if matches(target) {
									emitAt(pc, offset, 2, target, core.XrefJump)
								}
							}
							flushAll()
						} else if rs2 != 0 && rd != 0 {
							// C.MV rd, rs2
							if rd != rs2 {
								flushReg(rd)
								if auipc[rs2].valid && (offset-auipc[rs2].offset) <= maxAUIPCWindow*4 {
									auipc[rd] = auipc[rs2]
									auipc[rd].consumed = true
								}
							}
						}
					} else {
						if rs2 == 0 && rd != 0 {
							// C.JALR rs1
							if auipc[rd].valid && (offset-auipc[rd].offset) <= maxAUIPCWindow*4 {
								target := maskAddr(auipc[rd].base)
								markConsumed(rd)
								if matches(target) {
									emitAt(pc, offset, 2, target, core.XrefCall)
								}
							}
							flushCallerSaved()
						} else if rs2 != 0 && rd != 0 {
							// C.ADD rd, rs2
							flushReg(rd)
						} else {
							// C.EBREAK
							flushAll()
						}
					}
				case 0, 2, 3: // C.SLLI / C.LWSP / C.LDSP
					if rd != 0 {
						flushReg(rd)
					}
				}
			}
			offset += 2
			continue
		}

		// 32-bit standard instruction.
		if offset+4 > len(data) {
			break
		}
		raw := binary.LittleEndian.Uint32(data[offset : offset+4])
		opcode := raw & 0x7F
		rd := int((raw >> 7) & 0x1F)
		funct3 := (raw >> 12) & 0x7
		rs1 := int((raw >> 15) & 0x1F)

		switch opcode {
		case 0x6F: // JAL
			off := signExtendRV(
				((raw>>31)&1)<<20|
					((raw>>12)&0xFF)<<12|
					((raw>>20)&1)<<11|
					((raw>>21)&0x3FF)<<1,
				21,
			)
			target := maskAddr(uint64(int64(pc) + off))
			if rd == 1 || rd == 5 {
				if matches(target) {
					emitAt(pc, offset, 4, target, core.XrefCall)
				}
				flushCallerSaved()
			} else {
				if matches(target) {
					emitAt(pc, offset, 4, target, core.XrefJump)
				}
				flushAll()
			}
		case 0x63: // B-type conditional branch
			off := signExtendRV(
				((raw>>31)&1)<<12|
					((raw>>7)&1)<<11|
					((raw>>25)&0x3F)<<5|
					((raw>>8)&0xF)<<1,
				13,
			)
			target := maskAddr(uint64(int64(pc) + off))
			if matches(target) {
				emitAt(pc, offset, 4, target, core.XrefJump)
			}
		case 0x17: // AUIPC
			if rd != 0 {
				imm := signExtendRV(raw&0xFFFFF000, 32)
				base := maskAddr(uint64(int64(pc) + imm))
				flushReg(rd)
				auipc[rd] = auipcEntry{valid: true, base: base, pc: pc, offset: offset, originReg: rd}
			}
		case 0x67: // JALR
			imm := signExtendRV(raw>>20, 12)
			if rs1 != 0 && auipc[rs1].valid && (offset-auipc[rs1].offset) <= maxAUIPCWindow*4 {
				target := maskAddr(uint64(int64(auipc[rs1].base) + imm))
				markConsumed(rs1)
				kind := core.XrefJump
				if rd == 1 || rd == 5 {
					kind = core.XrefCall
				}
				if matches(target) {
					emitAt(pc, offset, 4, target, kind)
				}
			}
			if rd == 1 || rd == 5 {
				flushCallerSaved()
			} else {
				flushAll()
			}
		case 0x13, 0x1B: // OP-IMM / OP-IMM-32 (ADDI / ADDIW)
			if funct3 == 0 {
				imm := signExtendRV(raw>>20, 12)
				if rs1 != 0 && auipc[rs1].valid && (offset-auipc[rs1].offset) <= maxAUIPCWindow*4 {
					if imm == 0 && rd != 0 && rd != rs1 {
						// MV rd, rs1: propagate active AUIPC base and also allow page-aligned hit.
						target := maskAddr(auipc[rs1].base)
						markConsumed(rs1)
						if matches(target) {
							emitAt(pc, offset, 4, target, core.XrefRIPAddress)
						}
						flushReg(rd)
						auipc[rd] = auipc[rs1]
						auipc[rd].consumed = true
					} else {
						target := maskAddr(uint64(int64(auipc[rs1].base) + imm))
						markConsumed(rs1)
						if matches(target) {
							emitAt(pc, offset, 4, target, core.XrefRIPAddress)
						}
						if rd == rs1 {
							auipc[rd] = auipcEntry{}
						} else {
							flushReg(rd)
						}
					}
				} else {
					flushReg(rd)
				}
			} else {
				flushReg(rd)
			}
		case 0x03, 0x07: // LOAD / LOAD-FP
			imm := signExtendRV(raw>>20, 12)
			if rs1 != 0 && auipc[rs1].valid && (offset-auipc[rs1].offset) <= maxAUIPCWindow*4 {
				target := maskAddr(uint64(int64(auipc[rs1].base) + imm))
				markConsumed(rs1)
				if matches(target) {
					emitAt(pc, offset, 4, target, core.XrefRIPRead)
				}
			}
			if opcode == 0x03 {
				if rd == rs1 {
					auipc[rd] = auipcEntry{}
				} else {
					flushReg(rd)
				}
			}
		case 0x23, 0x27: // STORE / STORE-FP
			imm := signExtendRV(((raw>>25)&0x7F)<<5|((raw>>7)&0x1F), 12)
			if rs1 != 0 && auipc[rs1].valid && (offset-auipc[rs1].offset) <= maxAUIPCWindow*4 {
				target := maskAddr(uint64(int64(auipc[rs1].base) + imm))
				markConsumed(rs1)
				if matches(target) {
					emitAt(pc, offset, 4, target, core.XrefRIPWrite)
				}
			}
		case 0x37, 0x33, 0x3B, 0x2F, 0x73:
			// LUI, OP, OP-32, AMO, SYSTEM (CSR/ECALL/EBREAK)
			if opcode == 0x73 && funct3 == 0 {
				flushAll()
			} else {
				flushReg(rd)
			}
		}
		offset += 4
	}
	flushAll()
	return result, nil
}

func signExtendRV(value uint32, bits uint) int64 {
	shift := 64 - bits
	return int64(uint64(value)<<shift) >> shift
}

func decodeCJOffset(hw uint16) int64 {
	// imm[11|4|9:8|10|6|7|3:1|5] at bits [12:2]
	raw := uint32(hw)
	imm := ((raw>>12)&1)<<11 |
		((raw>>8)&1)<<10 |
		((raw>>9)&3)<<8 |
		((raw>>6)&1)<<7 |
		((raw>>7)&1)<<6 |
		((raw>>2)&1)<<5 |
		((raw>>11)&1)<<4 |
		((raw>>3)&7)<<1
	return signExtendRV(imm, 12)
}

func decodeCBOffset(hw uint16) int64 {
	// imm[8|4:3] at bits [12:10], imm[7:6|2:1|5] at bits [6:2]
	raw := uint32(hw)
	imm := ((raw>>12)&1)<<8 |
		((raw>>5)&3)<<6 |
		((raw>>2)&1)<<5 |
		((raw>>10)&3)<<3 |
		((raw>>3)&3)<<1
	return signExtendRV(imm, 9)
}

func decodeCIImm(hw uint16) int64 {
	raw := uint32(hw)
	imm := ((raw>>12)&1)<<5 | ((raw >> 2) & 0x1F)
	return signExtendRV(imm, 6)
}

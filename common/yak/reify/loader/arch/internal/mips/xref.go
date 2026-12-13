package mips

import (
	"context"
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

type luiEntry struct {
	valid    bool
	resolved bool
	value    uint64
	offset   int
}

const maxLUIWindow = 128

// ScanXrefs decodes one 32-bit or 64-bit MIPS (big- or little-endian) code
// region and extracts direct control-flow and hi/lo address references:
//   - JAL / BAL / BGEZAL / BLTZAL (call)
//   - J / BEQ / BNE / BLEZ / BGTZ / BLTZ / BGEZ / BC1F / BC1T (jump)
//   - LUI + ADDIU/DADDIU/ORI (absolute address) and LUI + load/store (memory
//     read/write), plus JALR/JR through a resolved LUI+low pair.
func ScanXrefs(ctx context.Context, profile Profile, request core.XrefRequest) ([]core.Xref, error) {
	if err := profile.Check(request.Target); err != nil {
		return nil, err
	}
	if request.Reader == nil || request.Reader.Size() < 4 {
		return nil, nil
	}
	data, err := request.Reader.Bytes(0, uint64(request.Reader.Size()))
	if err != nil {
		return nil, fmt.Errorf("%s: read code region at 0x%x: %w", profile.Name, request.Address, err)
	}
	order := byteOrder(request.Target)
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
	formatWord := func(pc uint64, raw uint32) string {
		ins, ok := decodeWord(raw, profile)
		if !ok {
			return fmt.Sprintf(".word 0x%08x", raw)
		}
		ins.address = pc
		ins.raw = raw
		ins.size = 4
		return formatMnemonic(ins)
	}

	result := make([]core.Xref, 0, 64)
	emitAt := func(pc uint64, offset int, raw uint32, target uint64, kind core.XrefKind) {
		rawCopy := append([]byte(nil), data[offset:offset+4]...)
		result = append(result, core.Xref{
			From:        pc,
			To:          target,
			Kind:        kind,
			Instruction: formatWord(pc, raw),
			Size:        4,
			Raw:         rawCopy,
		})
	}

	var regs [32]luiEntry
	clearAll := func() { regs = [32]luiEntry{} }
	clearCallerSaved := func() {
		// MIPS caller-saved: r1-r15, r24-r25, r31 (r16-r23, r28-r30 callee-saved).
		for r := 1; r <= 15; r++ {
			regs[r] = luiEntry{}
		}
		regs[24] = luiEntry{}
		regs[25] = luiEntry{}
		regs[31] = luiEntry{}
	}
	// MIPS branch/jump delay slot executes before control transfers, so defer
	// clearing register state until after the delay-slot instruction.
	pendingFlush := 0 // 0=none, 1=callerSaved, 2=all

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
		raw := order.Uint32(data[offset : offset+4])
		opcode := raw >> 26
		rs := int((raw >> 21) & 0x1F)
		rt := int((raw >> 16) & 0x1F)
		rd := int((raw >> 11) & 0x1F)
		simm := int64(int16(raw & 0xFFFF))
		uimm := uint64(raw & 0xFFFF)

		flushAfter := pendingFlush
		pendingFlush = 0

		switch opcode {
		case 0x03: // JAL
			target := maskAddr(((pc + 4) &^ 0x0FFFFFFF) | (uint64(raw&0x03FFFFFF) << 2))
			if matches(target) {
				emitAt(pc, offset, raw, target, core.XrefCall)
			}
			pendingFlush = 1
		case 0x02: // J
			target := maskAddr(((pc + 4) &^ 0x0FFFFFFF) | (uint64(raw&0x03FFFFFF) << 2))
			if matches(target) {
				emitAt(pc, offset, raw, target, core.XrefJump)
			}
			pendingFlush = 2
		case 0x01: // REGIMM: BLTZ/BGEZ/BLTZAL/BGEZAL/BAL
			target := maskAddr(uint64(int64(pc) + 4 + (simm << 2)))
			switch rt {
			case 0x10, 0x11, 0x12, 0x13: // BLTZAL, BGEZAL (BAL when rs==0), BLTZALL, BGEZALL
				// Skip `bal .+8` PIC get-PC idiom.
				if !(rt == 0x11 && rs == 0 && target == maskAddr(pc+8)) {
					if matches(target) {
						emitAt(pc, offset, raw, target, core.XrefCall)
					}
					pendingFlush = 1
				}
			case 0x00, 0x01, 0x02, 0x03: // BLTZ, BGEZ, BLTZL, BGEZL
				if matches(target) {
					emitAt(pc, offset, raw, target, core.XrefJump)
				}
			}
		case 0x04, 0x05, 0x06, 0x07, 0x14, 0x15, 0x16, 0x17:
			// BEQ, BNE, BLEZ, BGTZ, BEQL, BNEL, BLEZL, BGTZL
			target := maskAddr(uint64(int64(pc) + 4 + (simm << 2)))
			if matches(target) {
				emitAt(pc, offset, raw, target, core.XrefJump)
			}
		case 0x11: // COP1: BC1F/BC1T
			if rs == 0x08 {
				target := maskAddr(uint64(int64(pc) + 4 + (simm << 2)))
				if matches(target) {
					emitAt(pc, offset, raw, target, core.XrefJump)
				}
			}
		case 0x0F: // LUI rt, imm16
			if rt != 0 {
				upper := uint64(int64(int16(raw&0xFFFF)) << 16)
				regs[rt] = luiEntry{valid: true, resolved: false, value: maskAddr(upper), offset: offset}
			}
		case 0x09, 0x19: // ADDIU / DADDIU
			if rs != 0 && regs[rs].valid && !regs[rs].resolved && (offset-regs[rs].offset) <= maxLUIWindow*4 {
				target := maskAddr(uint64(int64(regs[rs].value) + simm))
				if matches(target) {
					emitAt(pc, offset, raw, target, core.XrefAbsolute)
				}
				if rt != 0 {
					regs[rt] = luiEntry{valid: true, resolved: true, value: target, offset: offset}
				}
			} else if rt != 0 {
				regs[rt] = luiEntry{}
			}
		case 0x0D: // ORI
			if rs != 0 && regs[rs].valid && !regs[rs].resolved && (offset-regs[rs].offset) <= maxLUIWindow*4 {
				target := maskAddr(regs[rs].value | uimm)
				if matches(target) {
					emitAt(pc, offset, raw, target, core.XrefAbsolute)
				}
				if rt != 0 {
					regs[rt] = luiEntry{valid: true, resolved: true, value: target, offset: offset}
				}
			} else if rt != 0 {
				regs[rt] = luiEntry{}
			}
		case 0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x30, 0x31, 0x34, 0x35, 0x37:
			// LB, LH, LWL, LW, LBU, LHU, LWR, LWU, LL, LWC1, LLD, LDC1, LD
			if rs != 0 && regs[rs].valid && !regs[rs].resolved && (offset-regs[rs].offset) <= maxLUIWindow*4 {
				target := maskAddr(uint64(int64(regs[rs].value) + simm))
				if matches(target) {
					emitAt(pc, offset, raw, target, core.XrefRIPRead)
				}
			}
			if opcode != 0x31 && opcode != 0x35 && rt != 0 {
				regs[rt] = luiEntry{}
			}
		case 0x28, 0x29, 0x2A, 0x2B, 0x2C, 0x2D, 0x2E, 0x38, 0x39, 0x3C, 0x3D, 0x3F:
			// SB, SH, SWL, SW, SDL, SDR, SWR, SC, SWC1, SCD, SDC1, SD
			if rs != 0 && regs[rs].valid && !regs[rs].resolved && (offset-regs[rs].offset) <= maxLUIWindow*4 {
				target := maskAddr(uint64(int64(regs[rs].value) + simm))
				if matches(target) {
					emitAt(pc, offset, raw, target, core.XrefRIPWrite)
				}
			}
		case 0x00: // SPECIAL
			funct := raw & 0x3F
			switch funct {
			case 0x08: // JR rs
				if rs != 0 && regs[rs].valid && regs[rs].resolved && (offset-regs[rs].offset) <= maxLUIWindow*4 {
					if matches(regs[rs].value) {
						emitAt(pc, offset, raw, regs[rs].value, core.XrefJump)
					}
				}
				pendingFlush = 2
			case 0x09: // JALR rd, rs
				if rs != 0 && regs[rs].valid && regs[rs].resolved && (offset-regs[rs].offset) <= maxLUIWindow*4 {
					if matches(regs[rs].value) {
						emitAt(pc, offset, raw, regs[rs].value, core.XrefCall)
					}
				}
				pendingFlush = 1
			case 0x21, 0x25, 0x2D: // ADDU/OR/DADDU: register move (rt==0) or non-PIE GP-relative pair (`lui r, hi; daddu r, r, $gp; daddiu/ld`)
				if rt == 0 && rd != 0 && rs != 0 && regs[rs].valid && (offset-regs[rs].offset) <= maxLUIWindow*4 {
					regs[rd] = regs[rs]
				} else if funct != 0x25 && rt == 28 && rd != 0 && rs != 0 && regs[rs].valid && !regs[rs].resolved && (offset-regs[rs].offset) <= maxLUIWindow*4 {
					regs[rd] = regs[rs]
				} else if funct != 0x25 && rs == 28 && rd != 0 && rt != 0 && regs[rt].valid && !regs[rt].resolved && (offset-regs[rt].offset) <= maxLUIWindow*4 {
					regs[rd] = regs[rt]
				} else if rd != 0 {
					regs[rd] = luiEntry{}
				}
			default:
				if rd != 0 {
					regs[rd] = luiEntry{}
				}
			}
		default:
			if rt != 0 {
				regs[rt] = luiEntry{}
			}
		}

		if flushAfter == 2 {
			clearAll()
		} else if flushAfter == 1 {
			clearCallerSaved()
		}
	}
	return result, nil
}

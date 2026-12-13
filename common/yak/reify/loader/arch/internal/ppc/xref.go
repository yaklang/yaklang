package ppc

import (
	"context"
	"fmt"
	"strings"

	"golang.org/x/arch/ppc64/ppc64asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

type addisEntry struct {
	valid  bool
	upper  int64
	offset int
}

const maxADDISWindow = 128

// ScanXrefs decodes one 32-bit or 64-bit PowerPC (big- or little-endian) code
// region and extracts direct control-flow and address references:
//   - BL / BLA / BCL / BCLA (call; excluding `bcl 20,31,.+4` PIC idiom)
//   - B / BA / BC / BCA (jump)
//   - ADDIS (LIS) + ADDI/ORI (absolute address) and ADDIS + load/store (memory
//     read/write)
//   - Power10 8-byte prefixed PC-relative instructions (PADDI/PLA, PL*, PST*).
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
	formatBytes := func(rawBytes []byte) string {
		inst, decodeErr := ppc64asm.Decode(rawBytes, order)
		if decodeErr != nil || inst.Len <= 0 {
			return fmt.Sprintf(".long 0x%08x", order.Uint32(rawBytes[:4]))
		}
		return strings.TrimSpace(mnemonicText(instruction{inst: inst}))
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

	var lis [32]addisEntry
	clearAll := func() { lis = [32]addisEntry{} }
	clearCallerSaved := func() {
		// PowerPC ABI caller-saved: r0, r3-r12 (r1=sp, r2=toc, r14-r31 callee-saved).
		lis[0] = addisEntry{}
		for r := 3; r <= 12; r++ {
			lis[r] = addisEntry{}
		}
	}

	for offset := 0; offset+4 <= len(data); {
		if offset&0xffff == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if request.Progress != nil {
				request.Progress(uint64(offset), uint64(len(data)))
			}
		}
		pc := request.Address + uint64(offset)
		raw := order.Uint32(data[offset : offset+4])
		op := raw >> 26

		// 1. Power10 8-byte prefixed instruction (opcode == 1).
		if op == 1 && offset+8 <= len(data) {
			suffix := order.Uint32(data[offset+4 : offset+8])
			rBit := (raw >> 20) & 1
			if rBit == 1 {
				// PC-relative 34-bit signed displacement across prefix[17:0]:suffix[15:0].
				hi := uint64(raw & 0x3FFFF)
				lo := uint64(suffix & 0xFFFF)
				disp := signExtendPPC64((hi<<16)|lo, 34)
				target := maskAddr(uint64(int64(pc) + disp))
				sop := suffix >> 26
				switch sop {
				case 14: // PADDI / PLA
					if matches(target) {
						emitAt(pc, offset, 8, target, core.XrefRIPAddress)
					}
					rt := int((suffix >> 21) & 0x1F)
					lis[rt] = addisEntry{}
				case 32, 34, 40, 41, 42, 48, 50, 57, 58:
					// PLWZ, PLBZ, PLHZ, PLHA, PLWA, PLFS, PLFD, PLD
					if matches(target) {
						emitAt(pc, offset, 8, target, core.XrefRIPRead)
					}
					if sop != 48 && sop != 50 {
						rt := int((suffix >> 21) & 0x1F)
						lis[rt] = addisEntry{}
					}
				case 36, 38, 44, 52, 54, 61, 62:
					// PSTW, PSTB, PSTH, PSTFS, PSTFD, PSTD
					if matches(target) {
						emitAt(pc, offset, 8, target, core.XrefRIPWrite)
					}
				}
			}
			offset += 8
			continue
		}

		// 2. Unconditional branch: B / BA / BL / BLA (opcode == 18).
		if op == 18 {
			li := signExtendPPC32(raw&0x03FFFFFC, 26)
			aa := (raw >> 1) & 1
			lk := raw & 1
			var target uint64
			if aa == 1 {
				target = maskAddr(uint64(li))
			} else {
				target = maskAddr(uint64(int64(pc) + li))
			}
			if lk == 1 {
				if matches(target) {
					emitAt(pc, offset, 4, target, core.XrefCall)
				}
				clearCallerSaved()
			} else {
				if matches(target) {
					emitAt(pc, offset, 4, target, core.XrefJump)
				}
				clearAll()
			}
			offset += 4
			continue
		}

		// 3. Conditional branch: BC / BCA / BCL / BCLA (opcode == 16).
		if op == 16 {
			bd := signExtendPPC32(raw&0xFFFC, 16)
			aa := (raw >> 1) & 1
			lk := raw & 1
			var target uint64
			if aa == 1 {
				target = maskAddr(uint64(bd))
			} else {
				target = maskAddr(uint64(int64(pc) + bd))
			}
			if lk == 1 {
				// Skip `bcl 20, 31, .+4` PIC get-PC idiom.
				if target != maskAddr(pc+4) {
					if matches(target) {
						emitAt(pc, offset, 4, target, core.XrefCall)
					}
					clearCallerSaved()
				}
			} else {
				if matches(target) {
					emitAt(pc, offset, 4, target, core.XrefJump)
				}
			}
			offset += 4
			continue
		}

		// 4. Indirect branch / return (opcode == 19: BCLR / BCCTR).
		if op == 19 {
			xo := (raw >> 1) & 0x3FF
			lk := raw & 1
			if xo == 16 || xo == 528 { // BCLR / BCCTR
				if lk == 1 {
					clearCallerSaved()
				} else {
					clearAll()
				}
			}
			offset += 4
			continue
		}

		rt := int((raw >> 21) & 0x1F)
		ra := int((raw >> 16) & 0x1F)
		simm := int64(int16(raw & 0xFFFF))
		uimm := uint64(raw & 0xFFFF)

		// 5. ADDIS rt, ra, si16 (LIS when ra == 0).
		if op == 15 {
			if ra == 0 {
				lis[rt] = addisEntry{valid: true, upper: simm << 16, offset: offset}
			} else {
				lis[rt] = addisEntry{}
			}
			offset += 4
			continue
		}

		// 6. ADDIS + ADDI / ORI (absolute address) and ADDIS + load/store.
		switch op {
		case 14: // ADDI rt, ra, si16
			if ra != 0 && lis[ra].valid && (offset-lis[ra].offset) <= maxADDISWindow*4 {
				target := maskAddr(uint64(lis[ra].upper + simm))
				if matches(target) {
					emitAt(pc, offset, 4, target, core.XrefAbsolute)
				}
			}
			lis[rt] = addisEntry{}
		case 24: // ORI ra, rs, uimm16 (note: in ORI, rs is bits[25:21]=rt, ra is bits[20:16])
			rs := rt
			if rs != 0 && lis[rs].valid && (offset-lis[rs].offset) <= maxADDISWindow*4 {
				target := maskAddr(uint64(lis[rs].upper) | uimm)
				if matches(target) {
					emitAt(pc, offset, 4, target, core.XrefAbsolute)
				}
			}
			lis[ra] = addisEntry{}
		case 32, 33, 34, 35, 40, 41, 42, 43, 48, 49, 50, 51:
			// LWZ/LWZU, LBZ/LBZU, LHZ/LHZU, LHA/LHAU, LFS/LFSU, LFD/LFDU
			if ra != 0 && lis[ra].valid && (offset-lis[ra].offset) <= maxADDISWindow*4 {
				target := maskAddr(uint64(lis[ra].upper + simm))
				if matches(target) {
					emitAt(pc, offset, 4, target, core.XrefRIPRead)
				}
			}
			if op < 48 {
				lis[rt] = addisEntry{}
			}
		case 58: // LD / LDU / LWA (DS-form, low 2 bits are sub-opcode)
			ds := int64(int16(raw & 0xFFFC))
			if ra != 0 && lis[ra].valid && (offset-lis[ra].offset) <= maxADDISWindow*4 {
				target := maskAddr(uint64(lis[ra].upper + ds))
				if matches(target) {
					emitAt(pc, offset, 4, target, core.XrefRIPRead)
				}
			}
			lis[rt] = addisEntry{}
		case 36, 37, 38, 39, 44, 45, 52, 53, 54, 55:
			// STW/STWU, STB/STBU, STH/STHU, STFS/STFSU, STFD/STFDU
			if ra != 0 && lis[ra].valid && (offset-lis[ra].offset) <= maxADDISWindow*4 {
				target := maskAddr(uint64(lis[ra].upper + simm))
				if matches(target) {
					emitAt(pc, offset, 4, target, core.XrefRIPWrite)
				}
			}
		case 62: // STD / STDU (DS-form)
			ds := int64(int16(raw & 0xFFFC))
			if ra != 0 && lis[ra].valid && (offset-lis[ra].offset) <= maxADDISWindow*4 {
				target := maskAddr(uint64(lis[ra].upper + ds))
				if matches(target) {
					emitAt(pc, offset, 4, target, core.XrefRIPWrite)
				}
			}
		case 31: // X-form (e.g. MR = OR ra, rs, rs)
			xo := (raw >> 1) & 0x3FF
			rb := int((raw >> 11) & 0x1F)
			if xo == 444 && rt == rb && ra != rt { // MR ra, rs
				if lis[rt].valid && (offset-lis[rt].offset) <= maxADDISWindow*4 {
					lis[ra] = lis[rt]
				} else {
					lis[ra] = addisEntry{}
				}
			} else {
				lis[rt] = addisEntry{}
				lis[ra] = addisEntry{}
			}
		default:
			lis[rt] = addisEntry{}
		}
		offset += 4
	}
	return result, nil
}

func signExtendPPC32(value uint32, bits uint) int64 {
	shift := 64 - bits
	return int64(uint64(value)<<shift) >> shift
}

func signExtendPPC64(value uint64, bits uint) int64 {
	shift := 64 - bits
	return int64(value<<shift) >> shift
}

package s390x

import (
	"context"
	"encoding/binary"
	"fmt"

	"golang.org/x/arch/s390x/s390xasm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// ScanXrefs decodes one IBM z/Architecture (s390x) code region and extracts
// direct control-flow and PC-relative references:
//   - BRAS / BRASL (call)
//   - BRC / BRCL / BRCT / BRCTG / BRXH / BRXLE / BRXHG / BRXLG / C*J (jump)
//   - LARL (PC-relative address)
//   - LRL / LGRL / LGFRL / LHRL / LGHRL / LLHRL / LLGHRL / LLGFRL / EXRL /
//     PFDRL / C*RL (PC-relative read)
//   - STRL / STGRL / STHRL (PC-relative write)
func (Parser) ScanXrefs(ctx context.Context, request core.XrefRequest) ([]core.Xref, error) {
	if err := checkTarget(request.Target); err != nil {
		return nil, err
	}
	if request.Reader == nil || request.Reader.Size() < 2 {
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

	result := make([]core.Xref, 0, 64)
	emitAt := func(pc uint64, offset, size int, target uint64, kind core.XrefKind) {
		rawBytes := data[offset : offset+size]
		var encoded [6]byte
		copy(encoded[:], rawBytes)
		var text string
		if inst, decodeErr := s390xasm.Decode(rawBytes); decodeErr == nil && inst.Len == size {
			text = mnemonic(instruction{address: pc, encoded: encoded, size: size, inst: inst})
		} else {
			text = fmt.Sprintf(".half 0x%02x%02x", rawBytes[0], rawBytes[1])
		}
		rawCopy := append([]byte(nil), rawBytes...)
		result = append(result, core.Xref{
			From:        pc,
			To:          target,
			Kind:        kind,
			Instruction: text,
			Size:        size,
			Raw:         rawCopy,
		})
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
		b0 := data[offset]
		size := s390xInstLength(b0)
		if offset+size > len(data) {
			break
		}

		switch b0 {
		case 0xA7: // 4-byte RI-b / RI-c
			op2 := data[offset+1] & 0x0F
			ri2 := int16(binary.BigEndian.Uint16(data[offset+2 : offset+4]))
			target := uint64(int64(pc) + 2*int64(ri2))
			switch op2 {
			case 0x5: // BRAS
				if matches(target) {
					emitAt(pc, offset, 4, target, core.XrefCall)
				}
			case 0x4, 0x6, 0x7: // BRC, BRCT, BRCTG
				if matches(target) {
					emitAt(pc, offset, 4, target, core.XrefJump)
				}
			}
		case 0x84, 0x85: // 4-byte BRXH, BRXLE
			ri2 := int16(binary.BigEndian.Uint16(data[offset+2 : offset+4]))
			target := uint64(int64(pc) + 2*int64(ri2))
			if matches(target) {
				emitAt(pc, offset, 4, target, core.XrefJump)
			}
		case 0xC0: // 6-byte RIL-b / RIL-c
			op2 := data[offset+1] & 0x0F
			ri2 := int32(binary.BigEndian.Uint32(data[offset+2 : offset+6]))
			target := uint64(int64(pc) + 2*int64(ri2))
			switch op2 {
			case 0x0: // LARL
				if matches(target) {
					emitAt(pc, offset, 6, target, core.XrefRIPAddress)
				}
			case 0x4: // BRCL (JG / J<cc>G)
				if matches(target) {
					emitAt(pc, offset, 6, target, core.XrefJump)
				}
			case 0x5: // BRASL
				if matches(target) {
					emitAt(pc, offset, 6, target, core.XrefCall)
				}
			}
		case 0xC4: // 6-byte RIL-b load/store relative long
			op2 := data[offset+1] & 0x0F
			ri2 := int32(binary.BigEndian.Uint32(data[offset+2 : offset+6]))
			target := uint64(int64(pc) + 2*int64(ri2))
			switch op2 {
			case 0x2, 0x4, 0x5, 0x6, 0x8, 0xC, 0xD, 0xE:
				// LLHRL, LGHRL, LHRL, LLGHRL, LGRL, LGFRL, LRL, LLGFRL
				if matches(target) {
					emitAt(pc, offset, 6, target, core.XrefRIPRead)
				}
			case 0x7, 0xB, 0xF:
				// STHRL, STGRL, STRL
				if matches(target) {
					emitAt(pc, offset, 6, target, core.XrefRIPWrite)
				}
			}
		case 0xC6: // 6-byte RIL-b EXRL / PFDRL / compare relative long
			op2 := data[offset+1] & 0x0F
			ri2 := int32(binary.BigEndian.Uint32(data[offset+2 : offset+6]))
			target := uint64(int64(pc) + 2*int64(ri2))
			switch op2 {
			case 0x0, 0x2, 0x4, 0x5, 0x6, 0x7, 0x8, 0xA, 0xC, 0xD, 0xE, 0xF:
				if matches(target) {
					emitAt(pc, offset, 6, target, core.XrefRIPRead)
				}
			}
		case 0xEC: // 6-byte RIE-b/c/e compare/branch relative
			op2 := data[offset+5]
			switch op2 {
			case 0x44, 0x45, 0x64, 0x65, 0x76, 0x77, 0x7C, 0x7D, 0x7E, 0x7F:
				// BRXHG, BRXLG, CGRJ, CLGRJ, CRJ, CLRJ, CGIJ, CLGIJ, CIJ, CLIJ
				ri4 := int16(binary.BigEndian.Uint16(data[offset+2 : offset+4]))
				target := uint64(int64(pc) + 2*int64(ri4))
				if matches(target) {
					emitAt(pc, offset, 6, target, core.XrefJump)
				}
			}
		}
		offset += size
	}
	return result, nil
}

// s390xInstLength returns the z/Architecture instruction length (2, 4, or 6
// bytes) from the top two bits of the first opcode byte.
func s390xInstLength(firstByte byte) int {
	switch firstByte >> 6 {
	case 0:
		return 2
	case 1, 2:
		return 4
	default:
		return 6
	}
}

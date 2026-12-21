package arm64

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"golang.org/x/arch/arm64/arm64asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/internal/diag"
)

type instruction struct {
	address uint64
	raw     uint32
	inst    arm64asm.Inst
	size    int
	// text overrides the library rendering for encodings it cannot decode.
	text string
	// undefined marks a UDF word or an embedded data word. The lifter emits a
	// trap for it instead of guessing an instruction.
	undefined bool
	// lse marks an ARMv8.1 LSE atomic decoded locally.
	lse bool
	// pstate marks an MSR-immediate form decoded locally.
	pstate bool
	// cssc marks an ARMv8.9 FEAT_CSSC scalar instruction decoded locally.
	cssc *csscInst
	// extVec marks an ARMv8/v9 SVE/SVE2, SME, or newer SIMD instruction decoded locally.
	extVec    *extVecInst
	immediate uint32
}

func parse(ctx context.Context, request core.ParseRequest) (*core.ParseResult, error) {
	if request.Reader == nil || request.Reader.Size() == 0 {
		return nil, fmt.Errorf("arm64: empty code region")
	}
	diagnostics := &diagnostics{}
	decoded, err := decode(ctx, request, diagnostics)
	if err != nil {
		return nil, err
	}
	if len(decoded) == 0 {
		return nil, fmt.Errorf("arm64: no instruction decoded at 0x%x", request.Address)
	}
	functions, blockIDs := buildFunctions(decoded, request.Address, request.Address+uint64(request.Reader.Size()), diagnostics)
	ir := liftFunctions(request.Target, functions, blockIDs, request.Relocations, diagnostics)
	result := &core.ParseResult{IR: ir, Diagnostics: diagnostics.finish()}
	if request.WithAssembly {
		result.Assembly = renderAssembly(decoded)
	}
	return result, nil
}

// decode reads one parser request. asm2lowir calls it per function boundary, so
// memory scales with the largest function, not the file.
func decode(ctx context.Context, request core.ParseRequest, diagnostics *diagnostics) ([]instruction, error) {
	if request.Reader == nil {
		return nil, fmt.Errorf("arm64: parse request has no reader")
	}
	total := request.Reader.Size()
	if total%4 != 0 {
		diagnostics.add("decode-error", fmt.Sprintf("arm64 region size %d is not a multiple of 4", total))
	}
	result := make([]instruction, 0, total/4)
	var undecodable diag.Undecodable
	defer undecodable.Flush(diagnostics.add)
	var chunk [4096]byte
	var chunkOff int64
	var chunkLen int
	address := request.Address
	// The linker places jump tables and padding after an unconditional branch.
	// A word that fails to decode there is data, not a decoder gap.
	dataRegion := false
	for offset := int64(0); offset+4 <= total; offset += 4 {
		rel := int(offset - chunkOff)
		if chunkLen == 0 || rel+4 > chunkLen {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			rn, err := request.Reader.ReadAt(chunk[:], offset)
			if err != nil && !errors.Is(err, io.EOF) {
				return nil, err
			}
			if rn < 4 {
				diagnostics.add("decode-error", fmt.Sprintf("short instruction at 0x%x", address))
				break
			}
			chunkOff = offset
			chunkLen = rn
			rel = 0
		}
		code := chunk[rel : rel+4]
		raw := binary.LittleEndian.Uint32(code)
		if decoded, ok := decodePAC(raw, address); ok {
			result = append(result, decoded)
			address += 4
			continue
		}
		if decoded, ok := lseInstruction(raw, address); ok {
			result = append(result, decoded)
			address += 4
			continue
		}
		if decoded, ok := pstateInstruction(raw, address); ok {
			result = append(result, decoded)
			address += 4
			continue
		}
		if decoded, ok := decodeCSSC(raw, address); ok {
			result = append(result, decoded)
			address += 4
			continue
		}
		inst, err := arm64asm.Decode(code)
		if err != nil {
			if ev, ok := decodeSVESME(raw, address); ok {
				result = append(result, ev)
				address += 4
				continue
			}
			// UDF #imm16, padding and jump tables reach the decoder as this
			// shape. They are data inside __text, not code, so they stay silent.
			result = append(result, instruction{address: address, raw: raw, size: 4, undefined: true, immediate: raw & 0xffff})
			if !isDataWord(raw) && !dataRegion {
				undecodable.Add(address, 4)
			}
			address += 4
			continue
		}
		dataRegion = isUnconditionalTerminator(inst)
		result = append(result, instruction{address: address, raw: raw, inst: inst, size: 4})
		address += 4
	}
	return result, nil
}

// isUnconditionalTerminator reports whether execution never falls through to the
// next word. The words after such an instruction are padding or a jump table.
func isUnconditionalTerminator(inst arm64asm.Inst) bool {
	switch inst.Op {
	case arm64asm.B, arm64asm.BR, arm64asm.RET, arm64asm.ERET:
		return true
	}
	return false
}

// isDataWord reports whether a word looks like data rather than an AArch64
// instruction. Real instructions always set bits above bit 15, so a value in
// the lower halfword range is a jump table entry, a literal or padding.
func isDataWord(raw uint32) bool {
	return raw&0xffff0000 == 0
}

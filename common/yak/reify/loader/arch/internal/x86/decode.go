package x86

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"

	"golang.org/x/arch/x86/x86asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

type block struct {
	start        uint64
	instructions []instruction
}

type instruction struct {
	address uint64
	size    int
	inst    x86asm.Inst
	vector  *vectorEncoding
	endbr   string
	raw     []byte
}

func parse(ctx context.Context, profile Profile, request core.ParseRequest) (*core.ParseResult, error) {
	if request.Reader == nil || request.Reader.Size() == 0 {
		return nil, fmt.Errorf("%s: empty code region", profile.Name)
	}
	diagnostics := &diagnostics{profile: profile}
	decoded, err := decodeInstructions(ctx, profile, request, diagnostics, request.WithAssembly)
	if err != nil {
		return nil, err
	}
	if len(decoded) == 0 {
		message := fmt.Sprintf("%s: no instruction decoded at 0x%x", profile.Name, request.Address)
		if len(diagnostics.items) > 0 {
			message += ": " + diagnostics.items[0].Message
		}
		return nil, fmt.Errorf("%s", message)
	}
	var jumpTables map[uint64]resolvedJumpTable
	if !request.RawIndirectJumps {
		jumpTables = resolveJumpTables(decoded, profile, request.ReadMemory)
	}
	functions, blockIDs, err := buildFunctions(ctx, decoded, diagnostics, jumpTables)
	if err != nil {
		return nil, err
	}
	ir, err := liftFunctions(ctx, profile, request.Target, functions, blockIDs, jumpTables, request.Relocations, diagnostics)
	if err != nil {
		return nil, err
	}
	result := &core.ParseResult{
		IR:          ir,
		Diagnostics: diagnostics.finish(),
	}
	if request.WithAssembly {
		result.Assembly = renderAssembly(profile, decoded, request.Syntax)
	}
	return result, nil
}

// decodeInstructions decodes one parser request. asm2lowir issues one request per
// function boundary, so memory scales with the largest function, not the file.
func decodeInstructions(ctx context.Context, profile Profile, request core.ParseRequest, diagnostics *diagnostics, keepRaw bool) ([]instruction, error) {
	if request.Reader == nil {
		return nil, fmt.Errorf("%s: parse request has no reader", profile.Name)
	}
	total := request.Reader.Size()
	capHint := int(total)/4 + 1
	if capHint > 65536 {
		capHint = 65536
	}
	result := make([]instruction, 0, capHint)
	var chunk [4096]byte
	var chunkOff int64
	var chunkLen int
	address := request.Address
	for offset := int64(0); offset < total; {
		rel := int(offset - chunkOff)
		avail := chunkLen - rel
		if chunkLen == 0 || avail <= 0 || (avail < 15 && offset+int64(avail) < total) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			rn, err := request.Reader.ReadAt(chunk[:], offset)
			if err != nil && !errors.Is(err, io.EOF) {
				return nil, err
			}
			if rn == 0 {
				diagnostics.add("decode-error", fmt.Sprintf("reader returned no bytes at 0x%x", address))
				break
			}
			chunkOff = offset
			chunkLen = rn
			rel = 0
			avail = rn
		}
		if avail > 15 {
			avail = 15
		}
		code := chunk[rel : rel+avail]
		instruction, size, err := decodeInstruction(profile, code, address)
		if err != nil {
			diagnostics.add("decode-error", fmt.Sprintf("cannot decode instruction at 0x%x: %v", address, err))
			break
		}
		if keepRaw {
			instruction.raw = append([]byte(nil), code[:size]...)
		}
		result = append(result, instruction)
		offset += int64(size)
		address += uint64(size)
	}
	return result, nil
}

func decodeInstruction(profile Profile, code []byte, address uint64) (instruction, int, error) {
	if vectorPrefix(profile.Mode, code) {
		decoded, err := decodeVector(profile.Mode, code, address)
		if err != nil {
			return instruction{}, 0, err
		}
		return decoded, decoded.size, nil
	}
	if len(code) >= 4 && code[0] == 0xf3 && code[1] == 0x0f && code[2] == 0x1e {
		switch code[3] {
		case 0xfa:
			name := "endbr64"
			if profile.Mode == 32 {
				name = "endbr32"
			}
			return instruction{address: address, size: 4, endbr: name}, 4, nil
		case 0xfb:
			return instruction{address: address, size: 4, endbr: "endbr32"}, 4, nil
		}
	}
	inst, err := x86asm.Decode(code, profile.Mode)
	if err != nil {
		return instruction{}, 0, err
	}
	if inst.Len <= 0 || inst.Len > len(code) {
		return instruction{}, 0, fmt.Errorf("invalid instruction length %d", inst.Len)
	}
	if inst.Op == 0 {
		return instruction{}, 0, fmt.Errorf("unknown opcode at byte 0x%02x", code[0])
	}
	return instruction{address: address, size: inst.Len, inst: inst}, inst.Len, nil
}

type function struct {
	start  uint64
	blocks []block
}

func hasDecodedAddress(decoded []instruction, target uint64) bool {
	idx := sort.Search(len(decoded), func(i int) bool { return decoded[i].address >= target })
	return idx < len(decoded) && decoded[idx].address == target
}

func buildFunctions(ctx context.Context, decoded []instruction, diagnostics *diagnostics, jumpTables map[uint64]resolvedJumpTable) ([]function, map[uint64]core.BlockID, error) {
	if len(decoded) == 0 {
		return nil, nil, nil
	}
	start := decoded[0].address
	end := decoded[len(decoded)-1].address + uint64(decoded[len(decoded)-1].size)
	startHint := len(decoded)/6 + 2
	starts := make(map[uint64]bool, startHint)
	starts[start] = true
	addStart := func(target uint64, source uint64) {
		if hasDecodedAddress(decoded, target) {
			starts[target] = true
			return
		}
		if target < start || target >= end {
			diagnostics.add("branch-target-outside-region", fmt.Sprintf("control transfer at 0x%x targets 0x%x outside the decoded region", source, target))
			return
		}
		diagnostics.add("branch-target-misaligned", fmt.Sprintf("control transfer at 0x%x targets 0x%x inside an instruction", source, target))
	}
	for index, instruction := range decoded {
		if index&1023 == 0 && ctx != nil {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
		}
		next := instruction.address + uint64(instruction.size)
		hasNext := index+1 < len(decoded) && decoded[index+1].address == next
		if instruction.endbr != "" {
			continue
		}
		if isConditionalJump(instruction.inst.Op) {
			if target, ok := directTarget(instruction); ok {
				addStart(target, instruction.address)
			}
			if hasNext {
				starts[next] = true
			}
			continue
		}
		if instruction.inst.Op == x86asm.JMP {
			if target, ok := directTarget(instruction); ok {
				addStart(target, instruction.address)
			} else if jt, ok := jumpTables[instruction.address]; ok {
				for _, target := range jt.targets {
					addStart(target, instruction.address)
				}
				if jt.defaultTarget != 0 {
					addStart(jt.defaultTarget, instruction.address)
				}
			}
			if hasNext {
				starts[next] = true
			}
			continue
		}
		if instruction.inst.Op == x86asm.CALL {
			if target, ok := directTarget(instruction); ok {
				if hasDecodedAddress(decoded, target) {
					starts[target] = true
				}
			}
		}
		if isTerminator(instruction) && hasNext {
			starts[next] = true
		}
	}

	blocks := make([]block, 0, len(starts))
	segStart := 0
	for index := range decoded {
		if index > 0 && starts[decoded[index].address] {
			blocks = append(blocks, block{
				start:        decoded[segStart].address,
				instructions: decoded[segStart:index:index],
			})
			segStart = index
		}
	}
	blocks = append(blocks, block{
		start:        decoded[segStart].address,
		instructions: decoded[segStart:len(decoded):len(decoded)],
	})
	blockIDs := make(map[uint64]core.BlockID, len(blocks))
	for index := range blocks {
		blockIDs[blocks[index].start] = core.BlockID(index + 1)
	}
	return []function{{start: blocks[0].start, blocks: blocks}}, blockIDs, nil
}

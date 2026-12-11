package project

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// instructionAt resolves the cached instruction that contains address. The
// assembly index gives the byte range, so a query inside a multi-byte
// instruction returns that instruction; LowIR has no width and matches exactly.
func (p *Project) instructionAt(ctx context.Context, function *Function, address uint64) (*InstructionLine, *LowIRInstruction, error) {
	var (
		instruction InstructionLine
		digest      string
		offset      int
		length      int
	)
	err := p.read.QueryRowContext(ctx, `SELECT a.address, a.byte_length, a.line_offset, a.line_length, b.text_sha256
		FROM asm_lines a JOIN asm_artifacts b ON b.id = a.artifact_id
		WHERE b.function_id = ? AND a.address <= ? ORDER BY a.address DESC LIMIT 1`, function.ID, address).
		Scan(&instruction.Address, &instruction.ByteLength, &offset, &length, &digest)
	if err == nil {
		if address < instruction.Address+uint64(maxInt(instruction.ByteLength, 1)) {
			text, _, _, err := readPayloadRange(ctx, p.read, digest, int64(offset), int64(length))
			if err != nil {
				return nil, nil, err
			}
			instruction.Text = strings.TrimRight(string(text), "\r\n")
		} else {
			instruction = InstructionLine{}
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, fmt.Errorf("reify project: resolve instruction: %w", err)
	} else if view, viewErr := readASM(ctx, p.read, *function, p.options.analyzerVersion, p.options.loaderVersion); viewErr == nil {
		// Large functions skip asm_lines; rebuild the address map from the
		// stored text only for this lookup.
		for _, line := range view.Instructions {
			if line.Address <= address && address < line.Address+uint64(maxInt(line.ByteLength, 1)) {
				instruction = InstructionLine{Address: line.Address, ByteLength: line.ByteLength, Text: line.Text}
				break
			}
		}
	}

	var low LowIRInstruction
	var effects int64
	err = p.read.QueryRowContext(ctx, `SELECT i.sequence, i.block_id, i.address, i.kind, i.text, i.effects,
		i.size, i.file_offset, i.bytes
		FROM lowir_instructions i JOIN lowir_artifacts a ON a.id = i.artifact_id
		WHERE a.function_id = ? AND i.address = ? ORDER BY i.sequence LIMIT 1`, function.ID, address).
		Scan(&low.Sequence, &low.BlockID, &low.Address, &low.Kind, &low.Text, &effects,
			&low.Size, &low.FileOffset, &low.Bytes)
	if err == nil {
		low.Effects = uint32(effects)
		low.ID = uint64(low.Sequence) + 1
		return &instruction, &low, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, fmt.Errorf("reify project: resolve LowIR instruction: %w", err)
	}
	// v3 stores the function body as one payload, so the row probe above is
	// empty for new artifacts. Decode the cached payload only when an address
	// lookup actually needs it.
	if view, viewErr := readLowIR(ctx, p.read, *function, p.options.analyzerVersion, p.options.loaderVersion); viewErr == nil {
		for _, candidate := range view.Instructions {
			if candidate.Address == address {
				return &instruction, &candidate, nil
			}
		}
	}
	if instruction.Text == "" {
		return nil, nil, nil
	}
	return &instruction, nil, nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

package project

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/gob"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

// LowIRView is the LowIR layer of one function.
type LowIRView struct {
	Function         Function           `json:"function"`
	Blocks           []LowIRBlock       `json:"blocks"`
	Instructions     []LowIRInstruction `json:"instructions"`
	MemoryAccesses   []MemoryAccess     `json:"memory_accesses,omitempty"`
	Calls            []CallSite         `json:"calls,omitempty"`
	BlockCount       int                `json:"block_count"`
	InstructionCount int                `json:"instruction_count"`
	ValueCount       int                `json:"value_count"`
	ParseMillis      int64              `json:"parse_millis"`
	CacheHit         bool               `json:"cache_hit"`
}

// LowIRBlock is one LowIR basic block.
type LowIRBlock struct {
	Sequence         int    `json:"sequence"`
	BlockID          int64  `json:"block_id"`
	Address          uint64 `json:"address"`
	InstructionCount int    `json:"instruction_count"`
}

// LowIRInstruction is one stored LowIR instruction in text form.
type LowIRInstruction struct {
	Sequence int `json:"sequence"`
	// ID is the stable instruction ID assigned at decode time. Legacy rows
	// derive it from Sequence.
	ID         uint64 `json:"id,omitempty"`
	BlockID    int64  `json:"block_id"`
	Address    uint64 `json:"address"`
	Size       uint32 `json:"size,omitempty"`
	FileOffset uint64 `json:"file_offset,omitempty"`
	// Bytes is the encoded machine instruction. A row written before v5 has
	// none; Size is zero in that case.
	Bytes   []byte `json:"bytes,omitempty"`
	Kind    string `json:"kind"`
	Text    string `json:"text"`
	Effects uint32 `json:"effects,omitempty"`
}

// HasBytes reports whether the stored instruction carries its machine bytes.
func (i LowIRInstruction) HasBytes() bool {
	return i.Size > 0 && len(i.Bytes) == int(i.Size)
}

// MemoryAccess is one memory read or write derived from LowIR effects.
type MemoryAccess struct {
	InstructionSequence int    `json:"instruction_sequence"`
	Access              string `json:"access"` // read | write | readwrite
	Width               int    `json:"width"`
	AddressExpression   string `json:"address_expression,omitempty"`
}

// CallSite is one call instruction and its resolved target when available.
type CallSite struct {
	InstructionSequence int    `json:"instruction_sequence"`
	Target              string `json:"target"`
	TargetAddress       uint64 `json:"target_address,omitempty"`
}

type lowirPayload struct {
	Blocks         []LowIRBlock       `json:"blocks"`
	Instructions   []LowIRInstruction `json:"instructions"`
	MemoryAccesses []MemoryAccess     `json:"memory_accesses,omitempty"`
	Calls          []CallSite         `json:"calls,omitempty"`
}

func writeLowIRArtifact(ctx context.Context, tx *sql.Tx, binaryID, functionID int64, analyzerVersion, loaderVersion string, result *AnalyzeResult, elapsedMillis int64) error {
	var existingAnalyzer, existingLoader string
	err := tx.QueryRowContext(ctx, `SELECT analyzer_version, loader_version FROM lowir_artifacts WHERE function_id = ?`, functionID).
		Scan(&existingAnalyzer, &existingLoader)
	if err == nil {
		if existingAnalyzer == analyzerVersion && existingLoader == loaderVersion {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM lowir_artifacts WHERE function_id = ?`, functionID); err != nil {
			return fmt.Errorf("reify project: replace stale lowir artifact: %w", err)
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("reify project: read lowir state: %w", err)
	}
	ir := result.LowIR
	if ir == nil || len(ir.Functions) == 0 {
		return errors.New("reify project: analyzer returned LowIR without a function")
	}
	function := ir.Functions[0]

	// Resolve call targets before encoding. The payload contains the same
	// calls, and the lightweight index is a sparse copy for cross-function
	// queries without decompressing the function body.
	callTargets := make(map[string]struct{})
	for _, block := range function.Blocks {
		for _, instruction := range block.Instructions {
			if instruction.Kind == core.OpCall && len(instruction.Operands) > 0 &&
				instruction.Operands[0].Kind == core.OperandSymbol {
				callTargets[instruction.Operands[0].Name] = struct{}{}
			}
		}
	}
	callAddresses, err := resolveSymbolAddresses(ctx, tx, binaryID, callTargets)
	if err != nil {
		return err
	}

	payload := lowirPayload{}
	sequence := 0
	for blockIndex, block := range function.Blocks {
		payload.Blocks = append(payload.Blocks, LowIRBlock{
			Sequence: blockIndex, BlockID: int64(block.ID), Address: block.Address, InstructionCount: len(block.Instructions),
		})
		for _, instruction := range block.Instructions {
			current := sequence
			sequence++
			payload.Instructions = append(payload.Instructions, LowIRInstruction{
				Sequence: current, ID: uint64(instruction.ID), BlockID: int64(block.ID), Address: instruction.Address,
				Size: instruction.Size, FileOffset: instruction.FileOffset, Bytes: instruction.Bytes,
				Kind: string(instruction.Kind), Text: lowirtext.InstructionText(instruction), Effects: uint32(instruction.Effects),
			})
			if access, ok := memoryAccessOf(instruction); ok {
				payload.MemoryAccesses = append(payload.MemoryAccesses, MemoryAccess{
					InstructionSequence: current, Access: access.access, Width: access.width,
					AddressExpression: lowirtext.OperandsText(instruction.Operands),
				})
			}
			if instruction.Kind == core.OpCall && len(instruction.Operands) > 0 {
				target := lowirtext.OperandsText(instruction.Operands[:1])
				address := uint64(0)
				if instruction.Operands[0].Kind == core.OperandSymbol {
					address = callAddresses[instruction.Operands[0].Name]
				}
				payload.Calls = append(payload.Calls, CallSite{
					InstructionSequence: current, Target: target, TargetAddress: address,
				})
			}
		}
	}

	var encoded bytes.Buffer
	if err := gob.NewEncoder(&encoded).Encode(payload); err != nil {
		return fmt.Errorf("reify project: encode lowir payload: %w", err)
	}
	data := encoded.Bytes()
	digest, err := putPayload(ctx, tx, data)
	if err != nil {
		return err
	}
	diagnostics, err := encodeDiagnostics(result.Diagnostics)
	if err != nil {
		return err
	}
	insert, err := tx.ExecContext(ctx, `INSERT INTO lowir_artifacts
		(function_id, binary_id, analyzer_version, loader_version, function_name, function_address, function_size,
		 block_count, instruction_count, value_count, memory_access_count, call_count, parse_millis, diagnostics,
		 payload_sha256, payload_size, payload_encoding, legacy_rows, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?)`,
		functionID, binaryID, analyzerVersion, loaderVersion, function.Name, function.Address, function.Size,
		len(payload.Blocks), len(payload.Instructions), countValues(function), len(payload.MemoryAccesses), len(payload.Calls),
		elapsedMillis, diagnostics, digest, len(data), "gob", nowMillis())
	if err != nil {
		return fmt.Errorf("reify project: insert lowir artifact: %w", err)
	}
	artifactID, err := insert.LastInsertId()
	if err != nil {
		return fmt.Errorf("reify project: lowir artifact id: %w", err)
	}
	if err := insertLowIRCalls(ctx, tx, artifactID, payload.Calls); err != nil {
		return err
	}
	return nil
}

// insertLowIRCalls batches the sparse call index. A 64 KiB function can have
// more than 1,600 calls; one Exec per call dominated the compact write.
func insertLowIRCalls(ctx context.Context, tx *sql.Tx, artifactID int64, calls []CallSite) error {
	const batchSize = 200
	for start := 0; start < len(calls); start += batchSize {
		end := start + batchSize
		if end > len(calls) {
			end = len(calls)
		}
		var query strings.Builder
		query.WriteString(`INSERT INTO lowir_calls (artifact_id, instruction_id, instruction_sequence, target, target_address) VALUES `)
		args := make([]any, 0, (end-start)*4)
		for index, call := range calls[start:end] {
			if index > 0 {
				query.WriteByte(',')
			}
			query.WriteString("(?,NULL,?,?,?)")
			args = append(args, artifactID, call.InstructionSequence, call.Target, call.TargetAddress)
		}
		if _, err := tx.ExecContext(ctx, query.String(), args...); err != nil {
			return fmt.Errorf("reify project: insert lowir calls: %w", err)
		}
	}
	return nil
}

func countValues(function core.Function) int {
	total := 0
	for _, block := range function.Blocks {
		for _, instruction := range block.Instructions {
			total += len(instruction.Results)
		}
	}
	return total
}

func countIR(functions []core.Function) (blocks, instructions, values int) {
	for _, function := range functions {
		blocks += len(function.Blocks)
		for _, block := range function.Blocks {
			instructions += len(block.Instructions)
			for _, instruction := range block.Instructions {
				values += len(instruction.Results)
			}
		}
	}
	return blocks, instructions, values
}

func countMemoryAccesses(functions []core.Function) int {
	total := 0
	for _, function := range functions {
		for _, block := range function.Blocks {
			for _, instruction := range block.Instructions {
				if _, ok := memoryAccessOf(instruction); ok {
					total++
				}
			}
		}
	}
	return total
}

func countCalls(functions []core.Function) int {
	total := 0
	for _, function := range functions {
		for _, block := range function.Blocks {
			for _, instruction := range block.Instructions {
				if instruction.Kind == core.OpCall {
					total++
				}
			}
		}
	}
	return total
}

type memoryAccess struct {
	access string
	width  int
}

func memoryAccessOf(instruction core.Instruction) (memoryAccess, bool) {
	read := instruction.Effects&core.EffectReadMemory != 0 || instruction.Kind == core.OpLoad
	write := instruction.Effects&core.EffectWriteMemory != 0 || instruction.Kind == core.OpStore
	switch {
	case read && write:
		return memoryAccess{access: "readwrite", width: accessWidth(instruction, true)}, true
	case read:
		return memoryAccess{access: "read", width: accessWidth(instruction, false)}, true
	case write:
		return memoryAccess{access: "write", width: accessWidth(instruction, true)}, true
	default:
		return memoryAccess{}, false
	}
}

func accessWidth(instruction core.Instruction, write bool) int {
	if write {
		if len(instruction.Operands) > 0 {
			return int(instruction.Operands[0].Type.Bits)
		}
		return 0
	}
	if len(instruction.Results) > 0 {
		return int(instruction.Results[0].Type.Bits)
	}
	if len(instruction.Operands) > 0 {
		return int(instruction.Operands[0].Type.Bits)
	}
	return 0
}

func readLowIR(ctx context.Context, db *sql.DB, fn Function, analyzerVersion, loaderVersion string) (*LowIRView, error) {
	var (
		artifactID       int64
		blockCount       int
		instructionCount int
		valueCount       int
		parseMillis      int64
		payloadDigest    string
		payloadSize      int64
		payloadEncoding  string
		legacyRows       int
	)
	err := db.QueryRowContext(ctx, `SELECT id, block_count, instruction_count, value_count, parse_millis,
		payload_sha256, payload_size, payload_encoding, legacy_rows
		FROM lowir_artifacts WHERE function_id = ? AND analyzer_version = ? AND loader_version = ?`,
		fn.ID, analyzerVersion, loaderVersion).
		Scan(&artifactID, &blockCount, &instructionCount, &valueCount, &parseMillis, &payloadDigest, &payloadSize, &payloadEncoding, &legacyRows)
	if err != nil {
		return nil, fmt.Errorf("reify project: read lowir artifact: %w", err)
	}

	if payloadDigest != "" && legacyRows == 0 {
		if payloadSize > MaxByteReadLength {
			return nil, queryError("payload", "lowir payload is %d bytes; maximum is %d", payloadSize, MaxByteReadLength)
		}
		var payload lowirPayload
		if payloadSize > 0 {
			data, _, _, err := readPayloadRange(ctx, db, payloadDigest, 0, payloadSize)
			if err != nil {
				return nil, err
			}
			switch payloadEncoding {
			case "gob":
				if err := gob.NewDecoder(bytes.NewReader(data)).Decode(&payload); err != nil {
					return nil, fmt.Errorf("reify project: decode lowir payload: %w", err)
				}
			case "json", "":
				if err := json.Unmarshal(data, &payload); err != nil {
					return nil, fmt.Errorf("reify project: decode lowir payload: %w", err)
				}
			default:
				return nil, fmt.Errorf("reify project: unknown lowir payload encoding %q", payloadEncoding)
			}
		}
		for index := range payload.Instructions {
			if payload.Instructions[index].ID == 0 {
				payload.Instructions[index].ID = uint64(payload.Instructions[index].Sequence) + 1
			}
		}
		return &LowIRView{
			Function:         fn,
			Blocks:           payload.Blocks,
			Instructions:     payload.Instructions,
			MemoryAccesses:   payload.MemoryAccesses,
			Calls:            payload.Calls,
			BlockCount:       blockCount,
			InstructionCount: instructionCount,
			ValueCount:       valueCount,
			ParseMillis:      parseMillis,
		}, nil
	}

	// Legacy v2 rows: read blocks, instructions, memory accesses and calls from
	// the relational tables. New writes never take this path.
	blockRows, err := db.QueryContext(ctx, `SELECT sequence, block_id, address, instruction_count FROM lowir_blocks
		WHERE artifact_id = ? ORDER BY sequence`, artifactID)
	if err != nil {
		return nil, fmt.Errorf("reify project: read lowir blocks: %w", err)
	}
	blocks := make([]LowIRBlock, 0, blockCount)
	for blockRows.Next() {
		var block LowIRBlock
		if err := blockRows.Scan(&block.Sequence, &block.BlockID, &block.Address, &block.InstructionCount); err != nil {
			blockRows.Close()
			return nil, fmt.Errorf("reify project: scan lowir block: %w", err)
		}
		blocks = append(blocks, block)
	}
	if err := blockRows.Close(); err != nil {
		return nil, fmt.Errorf("reify project: read lowir blocks: %w", err)
	}

	instructionRows, err := db.QueryContext(ctx, `SELECT sequence, block_id, address, kind, text, effects,
		size, file_offset, bytes
		FROM lowir_instructions WHERE artifact_id = ? ORDER BY sequence`, artifactID)
	if err != nil {
		return nil, fmt.Errorf("reify project: read lowir instructions: %w", err)
	}
	instructions := make([]LowIRInstruction, 0, instructionCount)
	for instructionRows.Next() {
		var (
			instruction LowIRInstruction
			effects     int64
		)
		if err := instructionRows.Scan(&instruction.Sequence, &instruction.BlockID, &instruction.Address,
			&instruction.Kind, &instruction.Text, &effects,
			&instruction.Size, &instruction.FileOffset, &instruction.Bytes); err != nil {
			instructionRows.Close()
			return nil, fmt.Errorf("reify project: scan lowir instruction: %w", err)
		}
		instruction.Effects = uint32(effects)
		instruction.ID = uint64(instruction.Sequence) + 1
		instructions = append(instructions, instruction)
	}
	if err := instructionRows.Close(); err != nil {
		return nil, fmt.Errorf("reify project: read lowir instructions: %w", err)
	}

	memoryRows, err := db.QueryContext(ctx, `SELECT i.sequence, m.access, m.width, m.address_expr
		FROM lowir_memory_accesses m JOIN lowir_instructions i ON i.id = m.instruction_id
		WHERE m.artifact_id = ? ORDER BY i.sequence`, artifactID)
	if err != nil {
		return nil, fmt.Errorf("reify project: read memory accesses: %w", err)
	}
	var memory []MemoryAccess
	for memoryRows.Next() {
		var access MemoryAccess
		if err := memoryRows.Scan(&access.InstructionSequence, &access.Access, &access.Width, &access.AddressExpression); err != nil {
			memoryRows.Close()
			return nil, fmt.Errorf("reify project: scan memory access: %w", err)
		}
		memory = append(memory, access)
	}
	if err := memoryRows.Close(); err != nil {
		return nil, fmt.Errorf("reify project: read memory accesses: %w", err)
	}

	callRows, err := db.QueryContext(ctx, `SELECT i.sequence, c.target, c.target_address
		FROM lowir_calls c JOIN lowir_instructions i ON i.id = c.instruction_id
		WHERE c.artifact_id = ? ORDER BY i.sequence`, artifactID)
	if err != nil {
		return nil, fmt.Errorf("reify project: read calls: %w", err)
	}
	var calls []CallSite
	for callRows.Next() {
		var call CallSite
		if err := callRows.Scan(&call.InstructionSequence, &call.Target, &call.TargetAddress); err != nil {
			callRows.Close()
			return nil, fmt.Errorf("reify project: scan call: %w", err)
		}
		calls = append(calls, call)
	}
	if err := callRows.Close(); err != nil {
		return nil, fmt.Errorf("reify project: read calls: %w", err)
	}

	return &LowIRView{
		Function:         fn,
		Blocks:           blocks,
		Instructions:     instructions,
		MemoryAccesses:   memory,
		Calls:            calls,
		BlockCount:       blockCount,
		InstructionCount: instructionCount,
		ValueCount:       valueCount,
		ParseMillis:      parseMillis,
	}, nil
}

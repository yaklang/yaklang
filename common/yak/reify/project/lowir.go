package project

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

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
	Sequence int    `json:"sequence"`
	BlockID  int64  `json:"block_id"`
	Address  uint64 `json:"address"`
	Kind     string `json:"kind"`
	Text     string `json:"text"`
	Effects  uint32 `json:"effects,omitempty"`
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

	blocks, instructions, values := countIR(ir.Functions)
	diagnostics, err := encodeDiagnostics(result.Diagnostics)
	if err != nil {
		return err
	}
	function := ir.Functions[0]
	insert, err := tx.ExecContext(ctx, `INSERT INTO lowir_artifacts
		(function_id, binary_id, analyzer_version, loader_version, function_name, function_address, function_size,
		 block_count, instruction_count, value_count, memory_access_count, call_count, parse_millis, diagnostics, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		functionID, binaryID, analyzerVersion, loaderVersion, function.Name, function.Address, function.Size,
		blocks, instructions, values, countMemoryAccesses(ir.Functions), countCalls(ir.Functions), elapsedMillis, diagnostics, nowMillis())
	if err != nil {
		return fmt.Errorf("reify project: insert lowir artifact: %w", err)
	}
	artifactID, err := insert.LastInsertId()
	if err != nil {
		return fmt.Errorf("reify project: lowir artifact id: %w", err)
	}

	blockStmt, err := tx.PrepareContext(ctx, `INSERT INTO lowir_blocks (artifact_id, sequence, block_id, address, instruction_count)
		VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("reify project: prepare lowir blocks: %w", err)
	}
	defer blockStmt.Close()
	instructionStmt, err := tx.PrepareContext(ctx, `INSERT INTO lowir_instructions
		(artifact_id, block_id, sequence, address, kind, text, effects) VALUES (?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("reify project: prepare lowir instructions: %w", err)
	}
	defer instructionStmt.Close()
	memoryStmt, err := tx.PrepareContext(ctx, `INSERT INTO lowir_memory_accesses
		(artifact_id, instruction_id, access, width, address_expr) VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("reify project: prepare lowir memory accesses: %w", err)
	}
	defer memoryStmt.Close()
	callStmt, err := tx.PrepareContext(ctx, `INSERT INTO lowir_calls
		(artifact_id, instruction_id, target, target_address) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("reify project: prepare lowir calls: %w", err)
	}
	defer callStmt.Close()

	callTargets := make(map[string]struct{})
	for _, block := range function.Blocks {
		for _, instruction := range block.Instructions {
			if instruction.Kind != core.OpCall || len(instruction.Operands) == 0 {
				continue
			}
			if instruction.Operands[0].Kind == core.OperandSymbol {
				callTargets[instruction.Operands[0].Name] = struct{}{}
			}
		}
	}
	callAddresses, err := resolveSymbolAddresses(ctx, tx, binaryID, callTargets)
	if err != nil {
		return err
	}

	sequence := 0
	for blockIndex, block := range function.Blocks {
		blockInsert, err := blockStmt.ExecContext(ctx, artifactID, blockIndex, int64(block.ID), block.Address, len(block.Instructions))
		if err != nil {
			return fmt.Errorf("reify project: insert lowir block %d: %w", blockIndex, err)
		}
		blockRowID, err := blockInsert.LastInsertId()
		if err != nil {
			return fmt.Errorf("reify project: lowir block id: %w", err)
		}
		for _, instruction := range block.Instructions {
			current := sequence
			sequence++
			row, err := instructionStmt.ExecContext(ctx, artifactID, blockRowID, current, instruction.Address,
				string(instruction.Kind), lowirtext.InstructionText(instruction), int64(instruction.Effects))
			if err != nil {
				return fmt.Errorf("reify project: insert lowir instruction 0x%x: %w", instruction.Address, err)
			}
			instructionRowID, err := row.LastInsertId()
			if err != nil {
				return fmt.Errorf("reify project: lowir instruction id: %w", err)
			}
			if access, ok := memoryAccessOf(instruction); ok {
				if _, err := memoryStmt.ExecContext(ctx, artifactID, instructionRowID, access.access, access.width,
					lowirtext.OperandsText(instruction.Operands)); err != nil {
					return fmt.Errorf("reify project: insert memory access 0x%x: %w", instruction.Address, err)
				}
			}
			if instruction.Kind == core.OpCall && len(instruction.Operands) > 0 {
				target := lowirtext.OperandsText(instruction.Operands[:1])
				address := uint64(0)
				if instruction.Operands[0].Kind == core.OperandSymbol {
					address = callAddresses[instruction.Operands[0].Name]
				}
				if _, err := callStmt.ExecContext(ctx, artifactID, instructionRowID, target, address); err != nil {
					return fmt.Errorf("reify project: insert call 0x%x: %w", instruction.Address, err)
				}
			}
		}
	}
	return nil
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
	)
	err := db.QueryRowContext(ctx, `SELECT id, block_count, instruction_count, value_count, parse_millis
		FROM lowir_artifacts WHERE function_id = ? AND analyzer_version = ? AND loader_version = ?`,
		fn.ID, analyzerVersion, loaderVersion).
		Scan(&artifactID, &blockCount, &instructionCount, &valueCount, &parseMillis)
	if err != nil {
		return nil, fmt.Errorf("reify project: read lowir artifact: %w", err)
	}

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

	instructionRows, err := db.QueryContext(ctx, `SELECT sequence, block_id, address, kind, text, effects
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
			&instruction.Kind, &instruction.Text, &effects); err != nil {
			instructionRows.Close()
			return nil, fmt.Errorf("reify project: scan lowir instruction: %w", err)
		}
		instruction.Effects = uint32(effects)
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

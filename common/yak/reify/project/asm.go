package project

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// ASMView is the assembly layer of one function.
type ASMView struct {
	Function         Function          `json:"function"`
	Text             string            `json:"text"`
	Instructions     []InstructionLine `json:"instructions"`
	InstructionCount int               `json:"instruction_count"`
	ByteCount        int               `json:"byte_count"`
	TextSize         int               `json:"text_size"`
	ParseMillis      int64             `json:"parse_millis"`
	CacheHit         bool              `json:"cache_hit"`
}

// InstructionLine is one address-mapped disassembly line.
type InstructionLine struct {
	Address    uint64 `json:"address"`
	ByteLength int    `json:"byte_length"`
	Text       string `json:"text"`
}

// asmLine is one indexed disassembly line. The text itself lives in the chunk
// store; this row is the address map.
type asmLine struct {
	address    uint64
	byteLength int
	lineOffset int
	lineLength int
}

var asmFieldSplit = regexp.MustCompile(`\s{2,}`)

// parseASMLines indexes the architecture-neutral disassembly rendering
// "0x<addr>  <hex bytes>  <mnemonic>". A line that does not match that shape is
// left out of the address index, but the full text is still stored.
func parseASMLines(text string) []asmLine {
	var lines []asmLine
	for offset := 0; offset < len(text); {
		end := strings.IndexByte(text[offset:], '\n')
		lineEnd := len(text)
		next := len(text)
		if end >= 0 {
			lineEnd = offset + end
			next = lineEnd + 1
		}
		line := text[offset:lineEnd]
		if parsed, ok := parseASMLine(line); ok {
			parsed.lineOffset = offset
			parsed.lineLength = next - offset
			lines = append(lines, parsed)
		}
		offset = next
	}
	return lines
}

func parseASMLine(line string) (asmLine, bool) {
	trimmed := strings.TrimRight(line, " \t\r")
	if !strings.HasPrefix(trimmed, "0x") {
		return asmLine{}, false
	}
	index := 2
	for index < len(trimmed) && isHexDigit(trimmed[index]) {
		index++
	}
	if index == 2 {
		return asmLine{}, false
	}
	address, err := strconv.ParseUint(trimmed[2:index], 16, 64)
	if err != nil {
		return asmLine{}, false
	}
	fields := asmFieldSplit.Split(strings.TrimLeft(trimmed[index:], " "), -1)
	if len(fields) < 2 {
		return asmLine{}, false
	}
	byteLength, ok := hexByteCount(fields[0])
	if !ok {
		return asmLine{}, false
	}
	return asmLine{address: address, byteLength: byteLength}, true
}

func isHexDigit(value byte) bool {
	return value >= '0' && value <= '9' || value >= 'a' && value <= 'f' || value >= 'A' && value <= 'F'
}

func hexByteCount(field string) (int, bool) {
	if field == "" {
		return 0, false
	}
	count := 0
	for _, token := range strings.Fields(field) {
		if len(token) != 2 || !isHexDigit(token[0]) || !isHexDigit(token[1]) {
			return 0, false
		}
		count++
	}
	return count, count > 0
}

func writeASMArtifact(ctx context.Context, tx *sql.Tx, binaryID, functionID int64, analyzerVersion, loaderVersion string, result *AnalyzeResult, elapsedMillis int64) error {
	var existingAnalyzer, existingLoader string
	err := tx.QueryRowContext(ctx, `SELECT analyzer_version, loader_version FROM asm_artifacts WHERE function_id = ?`, functionID).
		Scan(&existingAnalyzer, &existingLoader)
	if err == nil {
		if existingAnalyzer == analyzerVersion && existingLoader == loaderVersion {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM asm_artifacts WHERE function_id = ?`, functionID); err != nil {
			return fmt.Errorf("reify project: replace stale assembly artifact: %w", err)
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("reify project: read assembly state: %w", err)
	}

	lines := parseASMLines(result.AssemblyText)
	decodedBytes := 0
	for _, line := range lines {
		decodedBytes += line.byteLength
	}
	if decodedBytes == 0 {
		decodedBytes = result.ByteCount
	}
	digest, err := putPayload(ctx, tx, []byte(result.AssemblyText))
	if err != nil {
		return err
	}
	diagnostics, err := encodeDiagnostics(result.Diagnostics)
	if err != nil {
		return err
	}
	insert, err := tx.ExecContext(ctx, `INSERT INTO asm_artifacts
		(function_id, binary_id, analyzer_version, loader_version, instruction_count, byte_count, text_size, text_sha256, parse_millis, diagnostics, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		functionID, binaryID, analyzerVersion, loaderVersion, result.InstructionCount, decodedBytes, len(result.AssemblyText),
		digest, elapsedMillis, diagnostics, nowMillis())
	if err != nil {
		return fmt.Errorf("reify project: insert assembly artifact: %w", err)
	}
	artifactID, err := insert.LastInsertId()
	if err != nil {
		return fmt.Errorf("reify project: assembly artifact id: %w", err)
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO asm_lines (artifact_id, address, byte_length, line_offset, line_length)
		VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("reify project: prepare assembly lines: %w", err)
	}
	defer stmt.Close()
	for _, line := range lines {
		if _, err := stmt.ExecContext(ctx, artifactID, line.address, line.byteLength, line.lineOffset, line.lineLength); err != nil {
			return fmt.Errorf("reify project: insert assembly line at 0x%x: %w", line.address, err)
		}
	}
	return nil
}

func readASM(ctx context.Context, db *sql.DB, fn Function, analyzerVersion, loaderVersion string) (*ASMView, error) {
	var (
		artifactID       int64
		instructionCount int
		byteCount        int
		textSize         int
		digest           string
		parseMillis      int64
	)
	err := db.QueryRowContext(ctx, `SELECT a.id, a.instruction_count, a.byte_count, a.text_size, a.text_sha256, a.parse_millis
		FROM asm_artifacts a WHERE a.function_id = ? AND a.analyzer_version = ? AND a.loader_version = ?`,
		fn.ID, analyzerVersion, loaderVersion).
		Scan(&artifactID, &instructionCount, &byteCount, &textSize, &digest, &parseMillis)
	if err != nil {
		return nil, fmt.Errorf("reify project: read assembly artifact: %w", err)
	}
	text, err := readPayload(ctx, db, digest, int64(textSize))
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT address, byte_length, line_offset, line_length FROM asm_lines
		WHERE artifact_id = ? ORDER BY address`, artifactID)
	if err != nil {
		return nil, fmt.Errorf("reify project: read assembly lines: %w", err)
	}
	defer rows.Close()
	instructions := make([]InstructionLine, 0, instructionCount)
	for rows.Next() {
		var (
			address    uint64
			byteLength int
			lineOffset int
			lineLength int
		)
		if err := rows.Scan(&address, &byteLength, &lineOffset, &lineLength); err != nil {
			return nil, fmt.Errorf("reify project: scan assembly line: %w", err)
		}
		if lineOffset < 0 || lineLength < 0 || lineOffset+lineLength > len(text) {
			continue
		}
		instructions = append(instructions, InstructionLine{
			Address:    address,
			ByteLength: byteLength,
			Text:       strings.TrimRight(text[lineOffset:lineOffset+lineLength], "\r\n"),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reify project: read assembly lines: %w", err)
	}
	return &ASMView{
		Function:         fn,
		Text:             text,
		Instructions:     instructions,
		InstructionCount: instructionCount,
		ByteCount:        byteCount,
		TextSize:         textSize,
		ParseMillis:      parseMillis,
	}, nil
}

func encodeDiagnostics(diagnostics []core.Diagnostic) (string, error) {
	if len(diagnostics) == 0 {
		return "[]", nil
	}
	encoded, err := json.Marshal(diagnostics)
	if err != nil {
		return "", fmt.Errorf("reify project: encode diagnostics: %w", err)
	}
	return string(encoded), nil
}

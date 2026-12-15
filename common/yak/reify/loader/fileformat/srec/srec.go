// Package srec loads Motorola S-Record firmware files, preserving sparse
// address regions and execution start addresses while validating record counts,
// checksums, truncation, address overflow, and overlapping segments.
package srec

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"math"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader/fileformat/internal/firmware"
)

// Loader loads Motorola S-Record firmware files.
type Loader struct{}

var (
	_ core.Loader         = Loader{}
	_ core.ProfileLoader  = Loader{}
	_ core.ProfileChecker = Loader{}
)

func (Loader) Kind() core.Format   { return core.FormatSREC }
func (Loader) Name() string        { return "SREC" }
func (Loader) Description() string { return core.FormatDescription(core.FormatSREC) }

// Match validates that the first non-empty line in prefix is a valid S-Record
// with a matching one's-complement checksum.
func (Loader) Match(prefix []byte) bool {
	if len(prefix) < 10 {
		return false
	}
	s := strings.TrimPrefix(string(prefix), "\xef\xbb\xbf")
	for _, rawLine := range strings.Split(s, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if line == "" {
			continue
		}
		if len(line) < 4 || line[0] != 'S' || line[1] < '0' || line[1] > '9' || line[1] == '4' {
			return false
		}
		if _, _, _, err := parseRecordLine(line); err == nil {
			return true
		}
		return false
	}
	return false
}

// MatchReader handles S-Records whose first line exceeds core.ProbeSize.
func (l Loader) MatchReader(r *core.ByteReader, prefix []byte) bool {
	if len(prefix) == 0 {
		return false
	}
	if l.Match(prefix) {
		return true
	}
	if r == nil {
		return false
	}
	probe := uint64(600)
	if uint64(r.Size()) < probe {
		probe = uint64(r.Size())
	}
	buf, err := r.Bytes(0, probe)
	if err != nil {
		return false
	}
	s := strings.TrimPrefix(string(buf), "\xef\xbb\xbf")
	for _, rawLine := range strings.Split(s, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if line == "" {
			continue
		}
		if len(line) < 4 || line[0] != 'S' || line[1] < '0' || line[1] > '9' || line[1] == '4' {
			return false
		}
		_, _, _, err := parseRecordLine(line)
		return err == nil
	}
	return false
}

func (Loader) Check(reader *core.ByteReader) (*core.CheckResult, error) {
	return Loader{}.CheckProfile(reader, core.LoadOptions{})
}

func (Loader) CheckProfile(reader *core.ByteReader, options core.LoadOptions) (*core.CheckResult, error) {
	artifact, err := Loader{}.LoadProfile(context.Background(), reader, options)
	if err != nil {
		return nil, err
	}
	return &core.CheckResult{
		Kind:        core.KindNative,
		Format:      core.FormatSREC,
		Target:      artifact.Target,
		ObjectType:  artifact.Image.ObjectType,
		Sections:    len(artifact.Image.Sections),
		Diagnostics: artifact.Diagnostics,
	}, nil
}

func (Loader) Load(ctx context.Context, reader *core.ByteReader) (*core.Artifact, error) {
	return Loader{}.LoadProfile(ctx, reader, core.LoadOptions{})
}

func (Loader) LoadProfile(ctx context.Context, reader *core.ByteReader, options core.LoadOptions) (*core.Artifact, error) {
	if reader == nil {
		return nil, fmt.Errorf("srec: nil reader")
	}
	if reader.Size() == 0 {
		return nil, fmt.Errorf("srec: empty input")
	}
	if reader.Size() > firmware.MaxTextFirmwareBytes {
		return nil, fmt.Errorf("srec: file size %d exceeds maximum %d bytes", reader.Size(), firmware.MaxTextFirmwareBytes)
	}
	raw, err := reader.Bytes(0, uint64(reader.Size()))
	if err != nil {
		return nil, fmt.Errorf("srec: read input: %w", err)
	}
	chunks, entry, maxAddr, err := parseRecords(raw)
	if err != nil {
		return nil, fmt.Errorf("srec: %w", err)
	}
	target, diagnostics, err := firmware.ResolveTarget(options.Target, false, maxAddr)
	if err != nil {
		return nil, fmt.Errorf("srec: %w", err)
	}
	segments, err := firmware.CoalesceChunks(chunks, target.Bits)
	if err != nil {
		return nil, fmt.Errorf("srec: %w", err)
	}
	return firmware.BuildSparseArtifact(ctx, reader.Name(), core.FormatSREC, "SREC", target, segments, entry, diagnostics, options.Target)
}

func addressSize(recType byte) (int, error) {
	switch recType {
	case '0', '1', '5', '9':
		return 2, nil
	case '2', '6', '8':
		return 3, nil
	case '3', '7':
		return 4, nil
	default:
		return 0, fmt.Errorf("unsupported S-Record type S%c", recType)
	}
}

func parseRecordLine(line string) (recType byte, addr uint64, payload []byte, err error) {
	if len(line) < 10 || line[0] != 'S' {
		return 0, 0, nil, fmt.Errorf("truncated or malformed S-Record")
	}
	recType = line[1]
	addrBytes, err := addressSize(recType)
	if err != nil {
		return 0, 0, nil, err
	}
	hexPart := line[2:]
	if len(hexPart)%2 != 0 {
		return 0, 0, nil, fmt.Errorf("truncated S%c record (odd hex length %d)", recType, len(hexPart))
	}
	raw, err := hex.DecodeString(hexPart)
	if err != nil {
		return 0, 0, nil, fmt.Errorf("invalid hex characters: %w", err)
	}
	if len(raw) < 1 {
		return 0, 0, nil, fmt.Errorf("truncated S%c record: missing byte count", recType)
	}
	count := int(raw[0])
	if count < addrBytes+1 {
		return 0, 0, nil, fmt.Errorf("S%c record byte count %d smaller than minimum %d", recType, count, addrBytes+1)
	}
	if len(raw) != count+1 {
		return 0, 0, nil, fmt.Errorf("S%c record length mismatch: count=%d expects %d bytes, got %d", recType, count, count+1, len(raw))
	}
	var sum byte
	for _, b := range raw {
		sum += b
	}
	if sum != 0xff {
		got := raw[len(raw)-1]
		want := ^byte(sum - got)
		return 0, 0, nil, fmt.Errorf("checksum mismatch: got 0x%02x, want 0x%02x", got, want)
	}
	for i := 0; i < addrBytes; i++ {
		addr = (addr << 8) | uint64(raw[1+i])
	}
	payload = raw[1+addrBytes : len(raw)-1]
	return recType, addr, payload, nil
}

func parseRecords(raw []byte) ([]firmware.Chunk, *uint64, uint64, error) {
	raw = bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 64<<10), 1<<20)

	var (
		chunks      []firmware.Chunk
		entry       *uint64
		maxAddr     uint64
		dataRecords uint64
		sawTerm     bool
		lineNum     int
		hasLines    bool
	)

	for scanner.Scan() {
		lineNum++
		line := strings.TrimRight(scanner.Text(), "\r \t")
		if line == "" {
			continue
		}
		hasLines = true
		if sawTerm {
			return nil, nil, 0, fmt.Errorf("line %d: unexpected record after termination record", lineNum)
		}
		recType, addr, payload, err := parseRecordLine(line)
		if err != nil {
			return nil, nil, 0, fmt.Errorf("line %d: %w", lineNum, err)
		}
		switch recType {
		case '0': // Header metadata record
			continue
		case '1', '2', '3': // 16/24/32-bit data
			if uint64(len(payload)) > math.MaxUint64-addr {
				return nil, nil, 0, fmt.Errorf("line %d: address overflow at 0x%x + %d", lineNum, addr, len(payload))
			}
			// Enforce record address-width bounds (S1=16-bit, S2=24-bit, S3=32-bit).
			var limit uint64
			switch recType {
			case '1':
				limit = 1 << 16
			case '2':
				limit = 1 << 24
			case '3':
				limit = 1 << 32
			}
			if addr+uint64(len(payload)) > limit {
				return nil, nil, 0, fmt.Errorf("line %d: S%c address overflow (0x%x + %d > 0x%x)", lineNum, recType, addr, len(payload), limit)
			}
			dataCopy := make([]byte, len(payload))
			copy(dataCopy, payload)
			chunks = append(chunks, firmware.Chunk{Addr: addr, Data: dataCopy, Line: lineNum})
			dataRecords++
			if end := addr + uint64(len(payload)); end > maxAddr {
				maxAddr = end
			}
		case '5', '6': // 16/24-bit record count verification
			if len(payload) != 0 {
				return nil, nil, 0, fmt.Errorf("line %d: S%c count record must not carry payload bytes", lineNum, recType)
			}
			if addr != dataRecords {
				return nil, nil, 0, fmt.Errorf("line %d: S%c record count mismatch: header reports %d data records, saw %d", lineNum, recType, addr, dataRecords)
			}
		case '7', '8', '9': // 32/24/16-bit start address termination
			if len(payload) != 0 {
				return nil, nil, 0, fmt.Errorf("line %d: S%c termination record must not carry payload bytes", lineNum, recType)
			}
			e := addr
			entry = &e
			sawTerm = true
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, nil, 0, fmt.Errorf("scan records: %w", err)
	}
	if !hasLines {
		return nil, nil, 0, fmt.Errorf("empty S-Record file")
	}
	if !sawTerm {
		return nil, nil, 0, fmt.Errorf("truncated S-Record file: missing termination record (S7/S8/S9)")
	}
	return chunks, entry, maxAddr, nil
}

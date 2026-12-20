// Package ihex loads Intel HEX firmware files, preserving sparse address
// regions and start-address records while strictly checking record syntax,
// checksums, truncation, address overflow, and overlapping segments.
package ihex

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

// Loader loads Intel HEX firmware records.
type Loader struct{}

var (
	_ core.Loader         = Loader{}
	_ core.ProfileLoader  = Loader{}
	_ core.ProfileChecker = Loader{}
)

func (Loader) Kind() core.Format   { return core.FormatIntelHEX }
func (Loader) Name() string        { return "IntelHEX" }
func (Loader) Description() string { return core.FormatDescription(core.FormatIntelHEX) }

// Match validates that the first non-empty line in prefix is a syntactically
// valid Intel HEX record with a matching checksum.
func (Loader) Match(prefix []byte) bool {
	if len(prefix) < 11 {
		return false
	}
	// Strip optional UTF-8 BOM and leading blank lines.
	s := string(prefix)
	s = strings.TrimPrefix(s, "\xef\xbb\xbf")
	for _, rawLine := range strings.Split(s, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, ":") {
			return false
		}
		// If the first record exceeds the 64-byte probe buffer, still check
		// header structure (1-byte count + 2-byte addr + valid record type 00..05).
		if len(line) >= 11 {
			if _, _, _, _, err := parseRecordLine(line); err == nil {
				return true
			}
			// Check whether the line was merely truncated by ProbeSize.
			if len(prefix) >= core.ProbeSize && !strings.Contains(s, "\n") {
				return isValidRecordPrefix(line)
			}
		}
		return false
	}
	return false
}

// MatchReader verifies the full first record line when ProbeSize cuts through a
// long data record (e.g., 32-byte payload = 75 ASCII characters).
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
		if !strings.HasPrefix(line, ":") {
			return false
		}
		_, _, _, _, err := parseRecordLine(line)
		return err == nil
	}
	return false
}

func isValidRecordPrefix(line string) bool {
	if len(line) < 9 || line[0] != ':' {
		return false
	}
	hdr, err := hex.DecodeString(line[1:9])
	if err != nil || len(hdr) != 4 {
		return false
	}
	recType := hdr[3]
	if recType > 5 {
		return false
	}
	for i := 9; i < len(line); i++ {
		if !isHexDigit(line[i]) {
			return false
		}
	}
	return true
}

func isHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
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
		Format:      core.FormatIntelHEX,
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
		return nil, fmt.Errorf("ihex: nil reader")
	}
	if reader.Size() == 0 {
		return nil, fmt.Errorf("ihex: empty input")
	}
	if reader.Size() > firmware.MaxTextFirmwareBytes {
		return nil, fmt.Errorf("ihex: file size %d exceeds maximum %d bytes", reader.Size(), firmware.MaxTextFirmwareBytes)
	}
	raw, err := reader.Bytes(0, uint64(reader.Size()))
	if err != nil {
		return nil, fmt.Errorf("ihex: read input: %w", err)
	}
	chunks, entry, maxAddr, err := parseRecords(raw)
	if err != nil {
		return nil, fmt.Errorf("ihex: %w", err)
	}
	target, diagnostics, err := firmware.ResolveTarget(options.Target, false, maxAddr)
	if err != nil {
		return nil, fmt.Errorf("ihex: %w", err)
	}
	segments, err := firmware.CoalesceChunksForTarget(chunks, target)
	if err != nil {
		return nil, fmt.Errorf("ihex: %w", err)
	}
	return firmware.BuildSparseArtifact(ctx, reader.Name(), core.FormatIntelHEX, "IHEX", target, segments, entry, diagnostics, options.Target)
}

func parseRecordLine(line string) (byteCount uint8, addr uint16, recType uint8, payload []byte, err error) {
	if !strings.HasPrefix(line, ":") {
		return 0, 0, 0, nil, fmt.Errorf("record must start with ':'")
	}
	hexPart := line[1:]
	if len(hexPart) < 10 {
		return 0, 0, 0, nil, fmt.Errorf("truncated record (%d hex chars, minimum 10)", len(hexPart))
	}
	if len(hexPart)%2 != 0 {
		return 0, 0, 0, nil, fmt.Errorf("truncated record (odd hex length %d)", len(hexPart))
	}
	raw, err := hex.DecodeString(hexPart)
	if err != nil {
		return 0, 0, 0, nil, fmt.Errorf("invalid hex characters: %w", err)
	}
	byteCount = raw[0]
	expectedLen := int(byteCount) + 5
	if len(raw) != expectedLen {
		return 0, 0, 0, nil, fmt.Errorf("record length mismatch: header byte count=%d expects %d bytes, got %d", byteCount, expectedLen, len(raw))
	}
	var sum byte
	for _, b := range raw {
		sum += b
	}
	if sum != 0 {
		got := raw[len(raw)-1]
		want := byte(-(sum - got))
		return 0, 0, 0, nil, fmt.Errorf("checksum mismatch: got 0x%02x, want 0x%02x", got, want)
	}
	addr = uint16(raw[1])<<8 | uint16(raw[2])
	recType = raw[3]
	payload = raw[4 : 4+int(byteCount)]
	return byteCount, addr, recType, payload, nil
}

func parseRecords(raw []byte) ([]firmware.Chunk, *uint64, uint64, error) {
	raw = bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 64<<10), 1<<20)

	var (
		chunks   []firmware.Chunk
		extBase  uint64
		entry    *uint64
		maxAddr  uint64
		sawEOF   bool
		lineNum  int
		hasLines bool
	)

	for scanner.Scan() {
		lineNum++
		line := strings.TrimRight(scanner.Text(), "\r \t")
		if line == "" {
			continue
		}
		hasLines = true
		if sawEOF {
			return nil, nil, 0, fmt.Errorf("line %d: unexpected data after EOF record", lineNum)
		}
		byteCount, addr, recType, payload, err := parseRecordLine(line)
		if err != nil {
			return nil, nil, 0, fmt.Errorf("line %d: %w", lineNum, err)
		}
		switch recType {
		case 0x00: // Data
			fullAddr := extBase + uint64(addr)
			if uint64(len(payload)) > math.MaxUint64-fullAddr {
				return nil, nil, 0, fmt.Errorf("line %d: address overflow at 0x%x + %d", lineNum, fullAddr, len(payload))
			}
			// Check 16-bit offset wrap within a single data record when using
			// extended linear/segment addressing.
			if uint32(addr)+uint32(len(payload)) > 0x10000 {
				return nil, nil, 0, fmt.Errorf("line %d: 16-bit record offset overflow (0x%04x + %d > 0x10000)", lineNum, addr, len(payload))
			}
			dataCopy := make([]byte, len(payload))
			copy(dataCopy, payload)
			chunks = append(chunks, firmware.Chunk{Addr: fullAddr, Data: dataCopy, Line: lineNum})
			if end := fullAddr + uint64(len(payload)); end > maxAddr {
				maxAddr = end
			}
		case 0x01: // End Of File
			if byteCount != 0 {
				return nil, nil, 0, fmt.Errorf("line %d: EOF record must have 0 data bytes, got %d", lineNum, byteCount)
			}
			sawEOF = true
		case 0x02: // Extended Segment Address (USBA << 4)
			if byteCount != 2 || addr != 0 {
				return nil, nil, 0, fmt.Errorf("line %d: extended segment address record must have count=2 and addr=0000", lineNum)
			}
			seg := uint64(payload[0])<<8 | uint64(payload[1])
			extBase = seg << 4
		case 0x03: // Start Segment Address (CS:IP)
			if byteCount != 4 || addr != 0 {
				return nil, nil, 0, fmt.Errorf("line %d: start segment address record must have count=4 and addr=0000", lineNum)
			}
			cs := uint64(payload[0])<<8 | uint64(payload[1])
			ip := uint64(payload[2])<<8 | uint64(payload[3])
			e := (cs << 4) + ip
			entry = &e
		case 0x04: // Extended Linear Address (ULBA << 16)
			if byteCount != 2 || addr != 0 {
				return nil, nil, 0, fmt.Errorf("line %d: extended linear address record must have count=2 and addr=0000", lineNum)
			}
			hi := uint64(payload[0])<<8 | uint64(payload[1])
			extBase = hi << 16
		case 0x05: // Start Linear Address (32-bit EIP)
			if byteCount != 4 || addr != 0 {
				return nil, nil, 0, fmt.Errorf("line %d: start linear address record must have count=4 and addr=0000", lineNum)
			}
			e := uint64(payload[0])<<24 | uint64(payload[1])<<16 | uint64(payload[2])<<8 | uint64(payload[3])
			entry = &e
		default:
			return nil, nil, 0, fmt.Errorf("line %d: unsupported record type 0x%02x", lineNum, recType)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, nil, 0, fmt.Errorf("scan records: %w", err)
	}
	if !hasLines {
		return nil, nil, 0, fmt.Errorf("empty Intel HEX file")
	}
	if !sawEOF {
		return nil, nil, 0, fmt.Errorf("truncated Intel HEX file: missing EOF record (:00000001FF)")
	}
	return chunks, entry, maxAddr, nil
}

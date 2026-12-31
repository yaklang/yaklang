package service

import (
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
)

// DumpFileOffset renders bytes at a raw file offset without loading the
// image. The CLI and MCP both call this implementation: the caller asked for
// bytes the container may not map, such as a PE header or a section-name
// table.
func DumpFileOffset(path string, offset, size, maxBytes uint64) (*schema.Report, error) {
	started := time.Now()
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if size == 0 {
		size = 256
	}
	const defaultDumpFileMaxBytes uint64 = 1 << 20 // 1 MiB safety cap
	if maxBytes == 0 {
		maxBytes = defaultDumpFileMaxBytes
	}
	if size > maxBytes {
		return nil, fmt.Errorf("dump size %d exceeds maximum %d bytes", size, maxBytes)
	}
	fileSize := uint64(info.Size())
	if offset >= fileSize {
		return nil, fmt.Errorf("file offset 0x%x is past the end of %s (0x%x bytes)", offset, path, info.Size())
	}
	remaining := fileSize - offset
	if size > remaining {
		size = remaining
	}
	data := make([]byte, size)
	if _, err := file.ReadAt(data, int64(offset)); err != nil {
		return nil, err
	}
	report := schema.New("dump")
	report.Backend = schema.BackendYaklangReify
	if input, err := schema.DescribeInput(path); err == nil {
		report.Input = input
	}
	report.Format = "unknown"
	report.Dump = &schema.DumpResult{Address: offset, FileOffset: offset, Section: "<file>", Size: size}
	for index := 0; index < len(data); index += 16 {
		end := index + 16
		if end > len(data) {
			end = len(data)
		}
		row := data[index:end]
		var ascii strings.Builder
		for _, value := range row {
			if value >= 0x20 && value <= 0x7e {
				ascii.WriteByte(value)
			} else {
				ascii.WriteByte('.')
			}
		}
		report.Dump.Lines = append(report.Dump.Lines, schema.DumpLine{
			Address: offset + uint64(index), Hex: hex.EncodeToString(row), ASCII: ascii.String(),
		})
	}
	report.Stats.ElapsedMS = time.Since(started).Milliseconds()
	return report, nil
}

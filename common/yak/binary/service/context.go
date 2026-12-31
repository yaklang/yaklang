package service

import (
	"encoding/hex"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
)

// extractContext captures N bytes immediately before and after one extracted
// value. It is deliberately byte-oriented: callers use it to see a C string's
// neighbours or a length prefix without guessing file offsets.
func extractContext(artifact *core.Artifact, address, fileOffset, size uint64, want int) *schema.ExtractContext {
	if artifact == nil || artifact.Reader == nil || artifact.Image == nil || want <= 0 {
		return nil
	}
	const limit = 4096
	if want > limit {
		want = limit
	}
	section, ok := artifact.Image.SectionAt(address)
	if !ok || address < section.VirtualAddress {
		return nil
	}
	sectionStart := section.VirtualAddress
	sectionEnd := section.VirtualAddress + section.FileSize
	if sectionEnd <= sectionStart {
		return nil
	}
	result := &schema.ExtractContext{Size: want}
	beforeStart := uint64(0)
	if address > sectionStart {
		beforeStart = address - sectionStart
		if beforeStart > uint64(want) {
			beforeStart = uint64(want)
		}
	}
	if beforeStart > 0 {
		result.Before = readContextWindow(artifact, section, address-beforeStart, beforeStart)
	}
	afterAddress := address + size
	if afterAddress < sectionEnd {
		afterSize := sectionEnd - afterAddress
		if afterSize > uint64(want) {
			afterSize = uint64(want)
		}
		result.After = readContextWindow(artifact, section, afterAddress, afterSize)
	}
	return result
}

func readContextWindow(artifact *core.Artifact, section *core.Section, address, size uint64) *schema.ContextWindow {
	if size == 0 || address < section.VirtualAddress {
		return nil
	}
	offset := section.FileOffset + (address - section.VirtualAddress)
	data, err := artifact.Reader.Bytes(offset, size)
	if err != nil || len(data) == 0 {
		return nil
	}
	return &schema.ContextWindow{
		Address: address, FileOffset: offset, Bytes: len(data),
		Hex: hex.EncodeToString(data), ASCII: printableASCII(data),
	}
}

func printableASCII(data []byte) string {
	var builder strings.Builder
	builder.Grow(len(data))
	for _, value := range data {
		if value >= 0x20 && value <= 0x7e {
			builder.WriteByte(value)
		} else {
			builder.WriteByte('.')
		}
	}
	return builder.String()
}

// rawFileContext is the context path for a --file-offset read outside every
// section. Address fields are file offsets because no virtual mapping exists.
func rawFileContext(artifact *core.Artifact, fileOffset, size uint64, want int) *schema.ExtractContext {
	if artifact == nil || artifact.Reader == nil || artifact.Origin.Size <= 0 || want <= 0 {
		return nil
	}
	const limit = 4096
	if want > limit {
		want = limit
	}
	total := uint64(artifact.Origin.Size)
	if fileOffset >= total {
		return nil
	}
	result := &schema.ExtractContext{Size: want}
	if fileOffset > 0 {
		before := fileOffset
		if before > uint64(want) {
			before = uint64(want)
		}
		result.Before = readRawWindow(artifact, fileOffset-before, before)
	}
	afterStart := fileOffset + size
	if afterStart < total {
		after := total - afterStart
		if after > uint64(want) {
			after = uint64(want)
		}
		result.After = readRawWindow(artifact, afterStart, after)
	}
	return result
}

func readRawWindow(artifact *core.Artifact, offset, size uint64) *schema.ContextWindow {
	data, err := artifact.Reader.Bytes(offset, size)
	if err != nil || len(data) == 0 {
		return nil
	}
	return &schema.ContextWindow{
		Address: offset, FileOffset: offset, Bytes: len(data),
		Hex: hex.EncodeToString(data), ASCII: printableASCII(data),
	}
}

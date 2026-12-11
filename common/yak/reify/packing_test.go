package reify

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// packingParser is a minimal parser whose disassembly coverage a test sets.
type packingParser struct {
	lineSize uint32
	lines    int
}

func (packingParser) Kind() core.Architecture { return core.ArchAMD64 }
func (packingParser) Name() string            { return "packing-fixture" }
func (packingParser) Available() bool         { return true }
func (packingParser) Check(core.Target) error { return nil }
func (packingParser) Parse(context.Context, core.ParseRequest) (*core.ParseResult, error) {
	return &core.ParseResult{}, nil
}

func (p packingParser) Disassemble(_ context.Context, request core.ParseRequest) (*core.Disassembly, error) {
	result := &core.Disassembly{Instructions: p.lines}
	address := request.Address
	for index := 0; index < p.lines; index++ {
		result.Lines = append(result.Lines, core.DisassemblyLine{Address: address, Size: p.lineSize, Text: "nop"})
		address += uint64(p.lineSize)
	}
	return result, nil
}

// packingFixture builds a 64 KiB executable section with the given byte
// pattern.
func packingFixture(t *testing.T, fill func(index int) byte, parser core.Parser) *core.Artifact {
	t.Helper()
	const size = 64 << 10
	data := make([]byte, size)
	for index := range data {
		data[index] = fill(index)
	}
	reader, err := core.NewByteReader("packing", strings.NewReader(string(data)), int64(len(data)))
	require.NoError(t, err)
	reader, err = reader.WithOrder(core.LittleEndian)
	require.NoError(t, err)
	return &core.Artifact{
		Origin: core.Origin{Name: "packing"},
		Target: core.Target{Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image: &core.Image{
			Base: 0x1000,
			Sections: []core.Section{{
				Name: ".text", VirtualAddress: 0x1000, FileOffset: 0, FileSize: size, MemorySize: size,
			}},
		},
		Parser: parser,
		Reader: reader,
		Hints:  &core.BoundaryHints{ExecSections: []core.Region{{Address: 0x1000, Size: size}}},
	}
}

func TestShannonEntropyBounds(t *testing.T) {
	require.Equal(t, 0.0, shannonEntropy(nil))
	require.Equal(t, 0.0, shannonEntropy(make([]byte, 4096)))
	uniform := make([]byte, 256*4)
	for index := range uniform {
		uniform[index] = byte(index % 256)
	}
	require.InDelta(t, 8.0, shannonEntropy(uniform), 0.001)
}

// TestPackedSectionsRequiresLowCoverage pins both halves of the verdict: high
// entropy alone is not enough when the section decodes as instructions.
func TestPackedSectionsRequiresLowCoverage(t *testing.T) {
	encrypted := func(index int) byte { return byte((index*37 + index/7) % 256) }
	// 26 one-byte instructions in 4 KiB is about 0.6% coverage.
	packed := packingFixture(t, encrypted, packingParser{lineSize: 1, lines: 26})
	signals := PackedSections(context.Background(), packed)
	require.Len(t, signals, 1)
	require.Greater(t, signals[0].Entropy, 7.2)
	require.Less(t, signals[0].DecodeCoverage, 0.5)

	// The same bytes decode fully: the section is data-shaped but readable.
	readable := packingFixture(t, encrypted, packingParser{lineSize: 4, lines: 1024})
	require.Empty(t, PackedSections(context.Background(), readable))

	// Low entropy never flags, even with a poor decode ratio.
	plain := packingFixture(t, func(int) byte { return 0x90 }, packingParser{lineSize: 1, lines: 1})
	require.Empty(t, PackedSections(context.Background(), plain))
}

// TestPackedSectionsSkipsSmallSections keeps a tiny stub from flagging an
// otherwise readable image.
func TestPackedSectionsSkipsSmallSections(t *testing.T) {
	artifact := packingFixture(t, func(index int) byte { return byte(index % 256) }, packingParser{lineSize: 1, lines: 1})
	artifact.Image.Sections[0].FileSize = 1024
	artifact.Image.Sections[0].MemorySize = 1024
	require.Empty(t, PackedSections(context.Background(), artifact))
}

// recordingDisassembler answers with a fixed instruction count and records the
// first byte the decode probe asked for.
type recordingDisassembler struct {
	firstByte byte
	requests  int
}

func (d *recordingDisassembler) Kind() core.Architecture { return core.ArchAMD64 }

func (d *recordingDisassembler) Name() string { return "recording" }

func (d *recordingDisassembler) Available() bool { return true }

func (d *recordingDisassembler) Check(core.Target) error { return nil }

func (d *recordingDisassembler) Parse(context.Context, core.ParseRequest) (*core.ParseResult, error) {
	return &core.ParseResult{}, nil
}

func (d *recordingDisassembler) Disassemble(_ context.Context, request core.ParseRequest) (*core.Disassembly, error) {
	d.requests++
	data, err := request.Reader.Bytes(0, 1)
	if err == nil && len(data) == 1 {
		d.firstByte = data[0]
	}
	return &core.Disassembly{Instructions: 0}, nil
}

func TestHeaderDecodeCoverageReadsSectionBytes(t *testing.T) {
	const (
		sectionOffset = 0x1000
		sectionSize   = 64 << 10
	)
	data := make([]byte, sectionOffset+sectionSize)
	data[sectionOffset] = 0xAA
	for index := sectionOffset + 1; index < len(data); index++ {
		data[index] = byte(index*31 + 7)
	}
	reader, err := core.NewByteReader("packed.bin", bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("reader: %v", err)
	}
	disassembler := &recordingDisassembler{}
	artifact := &core.Artifact{
		Parser: disassembler,
		Reader: reader,
		Image: &core.Image{Sections: []core.Section{{
			Name:           ".text",
			VirtualAddress: 0x140001000,
			FileOffset:     sectionOffset,
			FileSize:       sectionSize,
			MemorySize:     sectionSize,
		}}},
	}
	coverage, sampled := headerDecodeCoverage(context.Background(), artifact, artifact.Image.Sections[0])
	if sampled != packedHeaderBytes || coverage != 0 {
		t.Fatalf("coverage=%v sampled=%d, want 0 and %d", coverage, sampled, packedHeaderBytes)
	}
	if disassembler.requests != 1 {
		t.Fatalf("decode probe ran %d times, want 1", disassembler.requests)
	}
	if disassembler.firstByte != 0xAA {
		t.Fatalf("probe read file offset 0 (byte %#x), want the section's first byte 0xAA", disassembler.firstByte)
	}
}

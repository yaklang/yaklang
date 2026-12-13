package xref

import (
	"context"
	"encoding/binary"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

type fakeParser struct {
	refs []core.Xref
}

func (fakeParser) Kind() core.Architecture { return core.ArchAMD64 }
func (fakeParser) Name() string            { return "fake" }
func (fakeParser) Available() bool         { return true }
func (fakeParser) Check(core.Target) error { return nil }
func (p fakeParser) Parse(context.Context, core.ParseRequest) (*core.ParseResult, error) {
	return &core.ParseResult{IR: &core.LowIR{}}, nil
}
func (p fakeParser) ScanXrefs(context.Context, core.XrefRequest) ([]core.Xref, error) {
	return p.refs, nil
}

func TestScanAttributesReferencesToFunctions(t *testing.T) {
	code := make([]byte, 0x100)
	reader, err := core.NewByteReader("fixture", bytesReaderAt(code), int64(len(code)))
	require.NoError(t, err)
	parser := fakeParser{refs: []core.Xref{
		{From: 0x1010, To: 0x2000, Kind: core.XrefRIPRead, Instruction: "lea rdi, [rip+0x...]"},
		{From: 0x1050, To: 0x2000, Kind: core.XrefRIPRead, Instruction: "mov rax, [rip+0x...]"},
		{From: 0x1020, To: 0x3000, Kind: core.XrefRIPRead, Instruction: "mov rbx, [rip+0x...]"},
	}}
	artifact := &core.Artifact{
		Target: core.Target{Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image: &core.Image{Symbols: []sym.Symbol{
			{Name: "first", Kind: sym.SymbolFunction, Address: 0x1000, Size: 0x50},
		}},
		Hints:  &core.BoundaryHints{ExecSections: []core.Region{{Address: 0x1000, Offset: 0, Size: 0x100}}},
		Reader: reader,
		Parser: parser,
	}
	result, err := Scan(context.Background(), artifact, Options{Targets: []uint64{0x2000}, Discover: true})
	require.NoError(t, err)
	require.Len(t, result.Refs, 2)
	require.Equal(t, uint64(0x1010), result.Refs[0].From)
	require.Equal(t, "first", result.Refs[0].FuncName)
	require.Equal(t, uint64(0x1000), result.Refs[0].FuncAddress)
	require.Equal(t, ConfidenceHeuristic, result.Refs[0].Confidence)
	require.Equal(t, uint64(0x1050), result.Refs[1].From)
	require.Empty(t, result.Refs[1].FuncName)
	require.Equal(t, 2, result.Stats.Xrefs)
	require.Equal(t, uint64(0x100), result.Stats.ScannedBytes)
}

type sliceReaderAt []byte

func bytesReaderAt(data []byte) sliceReaderAt { return sliceReaderAt(data) }

func (r sliceReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if off >= int64(len(r)) {
		return 0, io.EOF
	}
	n := copy(p, r[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func TestScanUsesRelocationGOTAndDataPointerSources(t *testing.T) {
	image := make([]byte, 0x400)
	binary.LittleEndian.PutUint64(image[0x100:], 0x2000)
	binary.LittleEndian.PutUint64(image[0x200:], 0x2000)
	reader, err := core.NewByteReader("fixture", bytesReaderAt(image), int64(len(image)))
	require.NoError(t, err)
	artifact := &core.Artifact{
		Target: core.Target{Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image: &core.Image{
			Sections: []core.Section{
				{Name: ".text", VirtualAddress: 0x1000, FileOffset: 0, FileSize: 0x100, MemorySize: 0x100},
				{Name: ".data", VirtualAddress: 0x1100, FileOffset: 0x100, FileSize: 0x100, MemorySize: 0x100, Writable: true},
				{Name: ".got", VirtualAddress: 0x1200, FileOffset: 0x200, FileSize: 0x100, MemorySize: 0x100, Writable: true},
			},
			Relocations: []core.Relocation{{Address: 0x1180, Value: 0x2000}},
		},
		Hints: &core.BoundaryHints{
			ExecSections: []core.Region{{Address: 0x1000, Offset: 0, Size: 0x100}},
			GOTRelocs:    map[uint64]uint64{0x1280: 0x2000},
		},
		Reader: reader,
		Parser: fakeParser{},
	}
	result, err := Scan(context.Background(), artifact, Options{
		Targets:             []uint64{0x2000},
		IncludeRelocations:  true,
		IncludeGOT:          true,
		IncludeDataPointers: true,
	})
	require.NoError(t, err)
	require.Len(t, result.Refs, 4)
	byType := map[RefType]Ref{}
	for _, ref := range result.Refs {
		byType[ref.RefType] = ref
	}
	require.Equal(t, uint64(0x1180), byType[RefTypeReloc].From)
	require.Equal(t, uint64(0x1280), byType[RefTypeGOTPLT].From)
	require.Equal(t, ".got", byType[RefTypeGOTPLT].Section)
	dataSections := map[string]bool{}
	for _, ref := range result.Refs {
		if ref.RefType == RefTypeDataPointer {
			dataSections[ref.Section] = true
		}
	}
	require.True(t, dataSections[".data"])
	require.True(t, dataSections[".got"])
	require.Equal(t, ConfidenceExact, byType[RefTypeReloc].Confidence)
}

func TestScanReportsProgress(t *testing.T) {
	code := make([]byte, 0x10000)
	reader, err := core.NewByteReader("fixture", bytesReaderAt(code), int64(len(code)))
	require.NoError(t, err)
	refs := []core.Xref{{From: 0x10, To: 0x2000, Kind: core.XrefRIPRead}}
	artifact := &core.Artifact{
		Target: core.Target{Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image:  &core.Image{Sections: []core.Section{{Name: ".text", VirtualAddress: 0x1000, FileSize: 0x10000}}},
		Hints:  &core.BoundaryHints{ExecSections: []core.Region{{Address: 0x1000, Size: 0x10000}}},
		Reader: reader,
		Parser: fakeParser{refs: refs},
	}
	var phases []string
	result, err := Scan(context.Background(), artifact, Options{
		Targets:          []uint64{0x2000},
		Progress:         func(p Progress) { phases = append(phases, p.Phase) },
		ProgressInterval: time.Nanosecond,
	})
	require.NoError(t, err)
	require.Len(t, result.Refs, 1)
	require.Contains(t, phases, "exec")
	require.Equal(t, "done", phases[len(phases)-1])
}

func TestScanRangesAndByteBudget(t *testing.T) {
	code := make([]byte, 0x300)
	reader, err := core.NewByteReader("fixture", bytesReaderAt(code), int64(len(code)))
	require.NoError(t, err)
	parser := fakeParser{refs: []core.Xref{
		{From: 0x1010, To: 0x2000, Kind: core.XrefRIPRead},
		{From: 0x1110, To: 0x2000, Kind: core.XrefRIPRead},
		{From: 0x1210, To: 0x2000, Kind: core.XrefRIPRead},
	}}
	artifact := &core.Artifact{
		Target: core.Target{Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Hints:  &core.BoundaryHints{ExecSections: []core.Region{{Address: 0x1000, Offset: 0, Size: 0x300}}},
		Reader: reader,
		Parser: parser,
	}
	result, err := Scan(context.Background(), artifact, Options{
		Targets:      []uint64{0x2000},
		Ranges:       []AddressRange{{Start: 0x1100, End: 0x1200, Name: "second"}},
		MaxScanBytes: 0x80,
	})
	require.NoError(t, err)
	require.True(t, result.Truncated)
	require.Equal(t, uint64(0x80), result.Stats.ScannedBytes)
	require.Equal(t, 1, result.Stats.ScannedSections)
	byFrom := map[uint64]Ref{}
	for _, ref := range result.Refs {
		byFrom[ref.From] = ref
	}
	require.Equal(t, "second", byFrom[0x1110].FuncName)
	require.Equal(t, uint64(0x1100), byFrom[0x1110].FuncAddress)
	require.Equal(t, core.BoundarySymbol, byFrom[0x1110].BoundarySource)
	require.Empty(t, byFrom[0x1010].FuncName)
	require.Empty(t, byFrom[0x1210].FuncName)
}

// TestScanAttributesFromCallerBoundaries proves the cheap path: a caller that
// already has boundaries gets named hits without the boundary pass.
func TestScanAttributesFromCallerBoundaries(t *testing.T) {
	code := make([]byte, 0x100)
	reader, err := core.NewByteReader("fixture", bytesReaderAt(code), int64(len(code)))
	require.NoError(t, err)
	artifact := &core.Artifact{
		Target: core.Target{Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Hints:  &core.BoundaryHints{ExecSections: []core.Region{{Address: 0x1000, Offset: 0, Size: 0x100}}},
		Reader: reader,
		Parser: fakeParser{refs: []core.Xref{{From: 0x1010, To: 0x2000, Kind: core.XrefRIPRead}}},
	}
	result, err := Scan(context.Background(), artifact, Options{
		Targets:    []uint64{0x2000},
		Boundaries: []core.FunctionBoundary{{Address: 0x1000, Size: 0x50, Name: "cheap"}},
	})
	require.NoError(t, err)
	require.Len(t, result.Refs, 1)
	require.Equal(t, "cheap", result.Refs[0].FuncName)
	require.Equal(t, uint64(0x1000), result.Refs[0].FuncAddress)
	require.Equal(t, 1, result.Stats.Boundaries)
}

func TestScanFindsReadOnlyDataPointers(t *testing.T) {
	image := make([]byte, 0x300)
	binary.LittleEndian.PutUint64(image[0x108:], 0x140004020)
	reader, err := core.NewByteReader("rdata_fixture", bytesReaderAt(image), int64(len(image)))
	require.NoError(t, err)
	artifact := &core.Artifact{
		Target: core.Target{Architecture: core.ArchARM64, Bits: 64, ByteOrder: core.LittleEndian},
		Image: &core.Image{
			Sections: []core.Section{
				{Name: ".text", VirtualAddress: 0x140001000, FileOffset: 0, FileSize: 0x100, MemorySize: 0x100},
				{Name: ".rdata", VirtualAddress: 0x140004000, FileOffset: 0x100, FileSize: 0x100, MemorySize: 0x100, Writable: false},
				{Name: ".reloc", VirtualAddress: 0x140005000, FileOffset: 0x200, FileSize: 0x100, MemorySize: 0x100, Writable: false},
			},
		},
		Hints:  &core.BoundaryHints{ExecSections: []core.Region{{Address: 0x140001000, Offset: 0, Size: 0x100}}},
		Reader: reader,
		Parser: fakeParser{},
	}
	result, err := Scan(context.Background(), artifact, Options{
		Targets:             []uint64{0x140004020},
		IncludeDataPointers: true,
	})
	require.NoError(t, err)
	require.Len(t, result.Refs, 1)
	require.Equal(t, uint64(0x140004008), result.Refs[0].From)
	require.Equal(t, uint64(0x140004020), result.Refs[0].To)
	require.Equal(t, ".rdata", result.Refs[0].Section)
	require.Equal(t, RefTypeDataPointer, result.Refs[0].RefType)
}

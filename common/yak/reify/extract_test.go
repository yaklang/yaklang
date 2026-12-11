package reify

import (
	"bytes"
	"context"
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func extractFixture(t *testing.T) *core.Artifact {
	t.Helper()
	image := make([]byte, 0x3000)
	copy(image[0x1000:], []byte("hello extract\x00"))
	copy(image[0x1010:], []byte("fixed\x00tail"))
	copy(image[0x1020:], []byte{0x78, 0x56, 0x34, 0x12})
	copy(image[0x1028:], []byte{0x18, 0x2d, 0x44, 0x54, 0xfb, 0x21, 0x09, 0x40}) // math.Pi
	copy(image[0x1030:], []byte{0x00, 0x10, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}) // pointer to 0x1000
	copy(image[0x1040:], []byte("no-terminator"))
	for index := 0x20f0; index < 0x2100; index++ {
		image[index] = 'A'
	}
	copy(image[0x20e0:], []byte("tail\x00"))
	reader, err := core.NewByteReader("fixture", bytes.NewReader(image), int64(len(image)))
	require.NoError(t, err)
	reader, err = reader.WithOrder(core.LittleEndian)
	require.NoError(t, err)
	return &core.Artifact{
		Origin: core.Origin{Name: "fixture"},
		Target: core.Target{Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image: &core.Image{Sections: []core.Section{
			{Name: ".data", VirtualAddress: 0x1000, FileOffset: 0x1000, FileSize: 0x600, MemorySize: 0x600, Writable: true},
			{Name: ".rodata", VirtualAddress: 0x2000, FileOffset: 0x2000, FileSize: 0x100, MemorySize: 0x100},
			{Name: ".bss", VirtualAddress: 0x3000, FileOffset: 0x3000, FileSize: 0, MemorySize: 0x100, Writable: true},
		}},
		Reader: reader,
		Hints:  &core.BoundaryHints{},
	}
}

func TestExtractKindsAtOneAddress(t *testing.T) {
	artifact := extractFixture(t)
	stringC := ExtractFromArtifact(artifact, ExtractRequest{Address: 0x1000, Kind: ExtractKindStringC})
	require.Nil(t, stringC.Error)
	require.Equal(t, "hello extract", stringC.StringValue)
	require.Equal(t, uint64(0x1000), stringC.Address)
	require.Equal(t, uint64(0x1000), stringC.FileOffset)
	require.Equal(t, ".data", stringC.Section)
	require.Equal(t, "data", stringC.Source)

	bytesAtSame := ExtractFromArtifact(artifact, ExtractRequest{Address: 0x1000, Kind: ExtractKindBytes, Size: 5})
	require.Nil(t, bytesAtSame.Error)
	require.Equal(t, []byte("hello"), bytesAtSame.RawBytes)
	require.Empty(t, bytesAtSame.StringValue)

	u32 := ExtractFromArtifact(artifact, ExtractRequest{Address: 0x1020, Kind: ExtractKindU32})
	require.Nil(t, u32.Error)
	require.NotNil(t, u32.UintValue)
	require.Equal(t, uint64(0x12345678), *u32.UintValue)

	f64 := ExtractFromArtifact(artifact, ExtractRequest{Address: 0x1028, Kind: ExtractKindF64})
	require.Nil(t, f64.Error)
	require.NotNil(t, f64.FloatValue)
	require.InDelta(t, math.Pi, *f64.FloatValue, 1e-9)

	pointer := ExtractFromArtifact(artifact, ExtractRequest{Address: 0x1030, Kind: ExtractKindCStrPtr})
	require.Nil(t, pointer.Error)
	require.NotNil(t, pointer.PointerValue)
	require.Equal(t, uint64(0x1000), *pointer.PointerValue)
	require.Equal(t, uint64(0x1000), pointer.ResolvedAddress)
	require.Equal(t, "hello extract", pointer.StringValue)
}

func TestExtractFixedAndNumericKinds(t *testing.T) {
	artifact := extractFixture(t)
	fixed := ExtractFromArtifact(artifact, ExtractRequest{Address: 0x1010, Kind: ExtractKindStringFixed, Size: 6})
	require.Nil(t, fixed.Error)
	require.Equal(t, "fixed", fixed.StringValue)
	require.Equal(t, []byte("fixed\x00"), fixed.RawBytes)

	i8 := ExtractFromArtifact(artifact, ExtractRequest{Address: 0x1020, Kind: ExtractKindI8})
	require.Nil(t, i8.Error)
	require.NotNil(t, i8.IntValue)
	require.Equal(t, int64(0x78), *i8.IntValue)

	bigEndian := ExtractFromArtifact(artifact, ExtractRequest{Address: 0x1020, Kind: ExtractKindU32, Endian: core.BigEndian})
	require.Nil(t, bigEndian.Error)
	require.Equal(t, uint64(0x78563412), *bigEndian.UintValue)

	require.Equal(t, "u32", ExtractKindU32.String())
	kind, err := ParseExtractKind("cstr_ptr")
	require.NoError(t, err)
	require.Equal(t, ExtractKindCStrPtr, kind)
	require.Equal(t, ExtractKindCStrPtr, ExtractKind(15))
	require.True(t, ExtractKindBytes.RequiresSize())
	require.False(t, ExtractKindU64.RequiresSize())
}

func TestExtractAddressErrors(t *testing.T) {
	artifact := extractFixture(t)

	unmapped := ExtractFromArtifact(artifact, ExtractRequest{Address: 0x9000, Kind: ExtractKindU8})
	require.NotNil(t, unmapped.Error)
	require.Equal(t, ExtractErrAddrUnmapped, unmapped.Error.Code)

	bss := ExtractFromArtifact(artifact, ExtractRequest{Address: 0x3000, Kind: ExtractKindU8})
	require.NotNil(t, bss.Error)
	require.Equal(t, ExtractErrAddrOutOfRange, bss.Error.Code)

	truncated := ExtractFromArtifact(artifact, ExtractRequest{Address: 0x20f0, Kind: ExtractKindBytes, Size: 0x100})
	require.True(t, truncated.Truncated)
	require.NotNil(t, truncated.Error)
	require.Equal(t, ExtractErrTruncated, truncated.Error.Code)
	require.Less(t, len(truncated.RawBytes), 0x100)

	shortRead := ExtractFromArtifact(artifact, ExtractRequest{Address: 0x20e0, Kind: ExtractKindStringC, MaxBytes: 0x100})
	require.Nil(t, shortRead.Error)
	require.False(t, shortRead.Truncated)
	require.Equal(t, "tail", shortRead.StringValue)

	noTerminator := ExtractFromArtifact(artifact, ExtractRequest{Address: 0x20f0, Kind: ExtractKindStringC, MaxBytes: 0x40})
	require.NotNil(t, noTerminator.Error)
	require.Equal(t, ExtractErrTruncated, noTerminator.Error.Code)
	require.True(t, noTerminator.Truncated)
}

func TestExtractFileOffsetAndKindErrors(t *testing.T) {
	artifact := extractFixture(t)
	byOffset := ExtractFromArtifact(artifact, ExtractRequest{Address: 0x1020, FileOffset: true, Kind: ExtractKindU32})
	require.Nil(t, byOffset.Error)
	require.Equal(t, uint64(0x1020), byOffset.Address)
	require.Equal(t, uint64(0x1020), byOffset.FileOffset)
	require.Equal(t, uint64(0x12345678), *byOffset.UintValue)

	missing := ExtractFromArtifact(artifact, ExtractRequest{Address: 0x4000, FileOffset: true, Kind: ExtractKindU8})
	require.NotNil(t, missing.Error)
	require.Equal(t, ExtractErrAddrOutOfRange, missing.Error.Code)

	unknown := ExtractFromArtifact(artifact, ExtractRequest{Address: 0x1000, Kind: ExtractKind(99)})
	require.NotNil(t, unknown.Error)
	require.Equal(t, ExtractErrUnknownKind, unknown.Error.Code)

	noSize := ExtractFromArtifact(artifact, ExtractRequest{Address: 0x1000, Kind: ExtractKindBytes})
	require.NotNil(t, noSize.Error)
	require.Equal(t, ExtractErrSizeRequired, noSize.Error.Code)
}

func TestExtractFromPathUsesInspect(t *testing.T) {
	// The path entry point only needs a loader; the fixture is synthetic, so
	// this test covers the error path instead of re-reading a binary.
	_, err := Extract(context.Background(), "/nonexistent/reify-extract", ExtractRequest{Address: 0, Kind: ExtractKindU8})
	require.Error(t, err)
}

func TestExtractFileOffsetOutsideSectionsCoversRawHeader(t *testing.T) {
	image := make([]byte, 0x40)
	copy(image[0x18:], []byte{0x78, 0x56, 0x34, 0x12, 0x00, 0x00, 0x00, 0x00})
	reader, err := core.NewByteReader("header", bytes.NewReader(image), int64(len(image)))
	require.NoError(t, err)
	reader, err = reader.WithOrder(core.LittleEndian)
	require.NoError(t, err)
	artifact := &core.Artifact{
		Origin: core.Origin{Name: "header", Size: int64(len(image))},
		Target: core.Target{Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image:  &core.Image{},
		Reader: reader,
		Hints:  &core.BoundaryHints{},
	}
	value := ExtractFromArtifact(artifact, ExtractRequest{Address: 0x18, FileOffset: true, Kind: ExtractKindU64})
	require.Nil(t, value.Error)
	require.NotNil(t, value.UintValue)
	require.Equal(t, uint64(0x12345678), *value.UintValue)
	require.Equal(t, "<file>", value.Section)
	require.Equal(t, "file_header", value.Source)
	require.Equal(t, uint64(0x18), value.FileOffset)
}

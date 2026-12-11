package reify

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	amd64 "github.com/yaklang/yaklang/common/yak/reify/loader/arch/amd64"
)

func prefixedCallArtifact(t *testing.T) *core.Artifact {
	t.Helper()
	code := make([]byte, 0x21)
	copy(code, []byte{0x67, 0xe8, 0x1a, 0x00, 0x00, 0x00})
	for index := 6; index < 0x20; index++ {
		code[index] = 0x90
	}
	code[0x20] = 0xc3
	reader, err := core.NewByteReader("prefix-call", bytes.NewReader(code), int64(len(code)))
	require.NoError(t, err)
	return &core.Artifact{
		Origin: core.Origin{Name: "prefix-call", Size: int64(len(code))},
		Kind:   core.KindNative,
		Format: core.FormatELF,
		Target: core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image: &core.Image{
			Sections: []core.Section{{
				Name: ".text", FileOffset: 0, FileSize: uint64(len(code)),
				VirtualAddress: 0x1000, MemorySize: uint64(len(code)), Alloc: true,
			}},
			Symbols: []symbol.Symbol{
				{Name: "f", Address: 0x1000, Size: 6, Kind: symbol.SymbolFunction},
				{Name: "g", Address: 0x1020, Size: 1, Kind: symbol.SymbolFunction},
			},
		},
		Hints:  &core.BoundaryHints{ExecSections: []core.Region{{Address: 0x1000, Offset: 0, Size: uint64(len(code))}}},
		Reader: reader,
		Parser: amd64.Parser{},
	}
}

// TestCollectCallersDecodesPrefixedCall is the regression for the raw 0xe8
// scan: it read every section at a fixed five-byte width, so it reported a
// caller only when the call encoded as a bare e8. The address-size prefixed
// form (67 e8) and a relocated or data-section e8 both fell through.
func TestCollectCallersDecodesPrefixedCall(t *testing.T) {
	callers := collectCallers(context.Background(), prefixedCallArtifact(t), "g")
	require.Len(t, callers, 1, "one decoded caller: %+v", callers)
	require.Equal(t, "f", callers[0].Name)
	require.Equal(t, uint64(0x1000), callers[0].Address)
	require.Equal(t, "caller", callers[0].Relation)
}

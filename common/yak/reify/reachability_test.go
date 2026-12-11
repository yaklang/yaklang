package reify_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// pltCallArtifact holds one caller that calls a PLT stub. The stub address is
// what a direct call edge names; the import name lives in the loader hints, so
// reachability must join the two instead of matching by symbol address.
func pltCallArtifact(t *testing.T) *core.Artifact {
	t.Helper()
	code := make([]byte, 0x20)
	// 0x1000: call 0x2000 (rel32 = 0x2000 - 0x1005)
	copy(code, []byte{0xe8, 0xfb, 0x0f, 0x00, 0x00})
	code[5] = 0xc3
	// 0x1010: call *[rip+0xa] (0x1020) - the GOT-slot form a binary without a
	// PLT uses to reach an import.
	copy(code[0x10:], []byte{0xff, 0x15, 0x0a, 0x00, 0x00, 0x00})
	code[0x16] = 0xc3
	reader, err := core.NewByteReader("plt-call", bytes.NewReader(code), int64(len(code)))
	require.NoError(t, err)
	return &core.Artifact{
		Origin: core.Origin{Name: "plt-call", Size: int64(len(code))},
		Kind:   core.KindNative,
		Format: core.FormatELF,
		Target: core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image: &core.Image{
			Sections: []core.Section{
				{
					Name: ".text", FileOffset: 0, FileSize: uint64(len(code)),
					VirtualAddress: 0x1000, MemorySize: uint64(len(code)), Alloc: true,
				},
				// The PLT stubs are mapped but carry no file bytes of their own;
				// the call target must still resolve to a mapped address.
				{Name: ".plt", VirtualAddress: 0x2000, MemorySize: 0x20, Alloc: true},
				{Name: ".got", VirtualAddress: 0x1020, MemorySize: 0x10, Alloc: true, Writable: true},
			},
			Relocations: []core.Relocation{
				{Address: 0x1020, Symbol: "strrchr", Type: "R_X86_64_GLOB_DAT"},
			},
			Symbols: []symbol.Symbol{
				{Name: "caller", Address: 0x1000, Size: 5, Kind: symbol.SymbolFunction},
				{Name: "printf", Imported: true, Dynamic: true, Kind: symbol.SymbolFunction},
				{Name: "atoi", Imported: true, Dynamic: true, Kind: symbol.SymbolFunction},
				{Name: "strrchr", Imported: true, Dynamic: true, Kind: symbol.SymbolFunction},
			},
		},
		Hints: &core.BoundaryHints{
			ExecSections: []core.Region{{Address: 0x1000, Offset: 0, Size: 0x20}},
			PLTTargets: []core.PLTEntry{
				{Address: 0x2000, Name: "printf"},
				{Address: 0x2010, Name: "atoi"},
			},
		},
		Reader: reader,
		Parser: amd64Parser(),
	}
}

// TestDynamicReachabilityJoinsPLTStubs checks the question a reader asks about
// an import table: which imported functions does this image actually call, and
// from where. The call lands on the PLT stub, not on the import address, so a
// name lookup by address alone finds nothing.
func TestDynamicReachabilityJoinsPLTStubs(t *testing.T) {
	entries, err := reify.DynamicReachability(context.Background(), pltCallArtifact(t))
	require.NoError(t, err)
	require.Len(t, entries, 3, "%+v", entries)
	byName := map[string]reify.ImportReachability{}
	for _, entry := range entries {
		byName[entry.Name] = entry
	}
	printf := byName["printf"]
	require.True(t, printf.Reachable)
	require.Equal(t, uint64(0x2000), printf.PLT)
	require.Equal(t, uint64(0x1000), printf.Caller)
	require.Equal(t, uint64(0x1000), printf.Site)

	// A call through a GOT slot names no function address; the join is the
	// relocation whose slot the call dereferences.
	strrchr := byName["strrchr"]
	require.True(t, strrchr.Reachable)
	require.True(t, strrchr.Indirect)
	require.Equal(t, uint64(0x1020), strrchr.Slot)
	require.Equal(t, uint64(0x1010), strrchr.Caller)

	atoi := byName["atoi"]
	require.False(t, atoi.Reachable)
	require.Equal(t, uint64(0x2010), atoi.PLT)
	require.Zero(t, atoi.Caller)
}

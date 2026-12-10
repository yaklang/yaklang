package reify_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	amd64 "github.com/yaklang/yaklang/common/yak/reify/loader/arch/amd64"
)

// prefixCallArtifact holds two functions in one executable section. The call
// from f to g carries an address-size prefix (67 e8), which objdump renders as
// "addr32 call". A raw byte scan for 0xe8 at a fixed five-byte width misses it.
func prefixCallArtifact(t *testing.T) *core.Artifact {
	t.Helper()
	code := make([]byte, 0x21)
	// 0x1000: addr32 call 0x1020 (rel32 = 0x1020 - 0x1006)
	copy(code, []byte{0x67, 0xe8, 0x1a, 0x00, 0x00, 0x00})
	for index := 6; index < 0x20; index++ {
		code[index] = 0x90
	}
	code[0x20] = 0xc3 // g: ret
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

func TestCallGraphDecodesAddr32Calls(t *testing.T) {
	artifact := prefixCallArtifact(t)
	edges, err := reify.CallGraph(context.Background(), artifact, reify.CallGraphOptions{All: true})
	require.NoError(t, err)
	require.Len(t, edges, 1, "the addr32 call and nothing else: %+v", edges)
	edge := edges[0]
	require.Equal(t, uint64(0x1000), edge.Site)
	require.Equal(t, uint64(0x1000), edge.Caller)
	require.Equal(t, uint64(0x1020), edge.Callee)
	require.Equal(t, "g", edge.CalleeName)
	require.Equal(t, "f", edge.CallerName)
	require.Equal(t, "addr32 call 0x1020", edge.Instruction)
}

func TestCallGraphReverseAndDepth(t *testing.T) {
	artifact := prefixCallArtifact(t)
	reverse, err := reify.CallGraph(context.Background(), artifact, reify.CallGraphOptions{Focus: "g", Depth: 1, Reverse: true})
	require.NoError(t, err)
	require.Len(t, reverse, 1)
	require.Equal(t, uint64(0x1000), reverse[0].Site)
	require.Equal(t, uint64(0x1000), reverse[0].Caller)

	forward, err := reify.CallGraph(context.Background(), artifact, reify.CallGraphOptions{Focus: "0x1000", Depth: 1})
	require.NoError(t, err)
	require.Len(t, forward, 1)
	require.Equal(t, uint64(0x1020), forward[0].Callee)

	deep, err := reify.CallGraph(context.Background(), artifact, reify.CallGraphOptions{Focus: "g", Depth: 2, Reverse: true})
	require.NoError(t, err)
	require.Len(t, deep, 1, "a leaf callee has no further callers")
}

func amd64Parser() core.Parser { return amd64.Parser{} }

func TestCallGraphIncludesTailJump(t *testing.T) {
	code := make([]byte, 0x21)
	// 0x1000: jmp 0x1020 (rel32 = 0x1b); 0x1020: ret
	code[0] = 0xe9
	code[1] = 0x1b
	for index := 5; index < 0x20; index++ {
		code[index] = 0x90
	}
	code[0x20] = 0xc3
	reader, err := core.NewByteReader("tail-jump", bytes.NewReader(code), int64(len(code)))
	require.NoError(t, err)
	artifact := &core.Artifact{
		Origin: core.Origin{Name: "tail-jump", Size: int64(len(code))},
		Kind:   core.KindNative,
		Format: core.FormatELF,
		Target: core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image: &core.Image{
			Sections: []core.Section{{
				Name: ".text", FileOffset: 0, FileSize: uint64(len(code)),
				VirtualAddress: 0x1000, MemorySize: uint64(len(code)), Alloc: true,
			}},
			Symbols: []symbol.Symbol{
				{Name: "f", Address: 0x1000, Size: 5, Kind: symbol.SymbolFunction},
				{Name: "g", Address: 0x1020, Size: 1, Kind: symbol.SymbolFunction},
			},
		},
		Hints:  &core.BoundaryHints{ExecSections: []core.Region{{Address: 0x1000, Offset: 0, Size: uint64(len(code))}}},
		Reader: reader,
		Parser: amd64.Parser{},
	}
	edges, err := reify.CallGraph(context.Background(), artifact, reify.CallGraphOptions{All: true})
	require.NoError(t, err)
	require.Len(t, edges, 1, "tail jump edge: %+v", edges)
	require.Equal(t, "tail_call", edges[0].Kind)
	require.Equal(t, uint64(0x1020), edges[0].Callee)
	require.Equal(t, "g", edges[0].CalleeName)
}

func TestCallGraphIncludesIndirectTailJump(t *testing.T) {
	code := make([]byte, 0x28)
	// 0x1000: jmp qword ptr [rip+0x1a] -> 0x1020
	copy(code, []byte{0xff, 0x25, 0x1a, 0x00, 0x00, 0x00})
	reader, err := core.NewByteReader("indirect-tail", bytes.NewReader(code), int64(len(code)))
	require.NoError(t, err)
	artifact := &core.Artifact{
		Origin: core.Origin{Name: "indirect-tail", Size: int64(len(code))},
		Kind:   core.KindNative,
		Format: core.FormatELF,
		Target: core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image: &core.Image{
			Sections: []core.Section{
				{Name: ".text", FileOffset: 0, FileSize: 6, VirtualAddress: 0x1000, MemorySize: 6, Alloc: true},
				{Name: ".got", FileOffset: 6, FileSize: 8, VirtualAddress: 0x1020, MemorySize: 8, Alloc: true, Writable: true},
			},
			Symbols:  []symbol.Symbol{{Name: "f", Address: 0x1000, Size: 6, Kind: symbol.SymbolFunction}},
			IATSlots: map[uint64]string{0x1020: "__puts_chk"},
		},
		Hints:  &core.BoundaryHints{ExecSections: []core.Region{{Address: 0x1000, Offset: 0, Size: 6}}},
		Reader: reader,
		Parser: amd64.Parser{},
	}
	edges, err := reify.CallGraph(context.Background(), artifact, reify.CallGraphOptions{All: true})
	require.NoError(t, err)
	require.Len(t, edges, 1, "indirect tail edge: %+v", edges)
	edge := edges[0]
	require.Equal(t, "tail_call", edge.Kind)
	require.True(t, edge.Indirect)
	require.Equal(t, uint64(0x1020), edge.Slot)
	require.Equal(t, "__puts_chk", edge.CalleeName)
	require.Equal(t, uint64(0x1000), edge.Site)
}

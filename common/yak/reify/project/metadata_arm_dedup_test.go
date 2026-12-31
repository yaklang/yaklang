package project

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

func TestARMThumbFunctionDeduplicationNormalizesOddAddresses(t *testing.T) {
	image := &core.Image{
		Base: 0x10000,
		Sections: []core.Section{
			{
				Name:           ".text",
				FileOffset:     0x1000,
				FileSize:       0x1000,
				VirtualAddress: 0x56000,
				MemorySize:     0x1000,
			},
		},
		Symbols: []symbol.Symbol{
			// Thumb .dynsym entry keeps bit 0 set per ELF ARM ABI.
			{Name: "ovdProbeByval", Address: 0x5604d, Size: 0x40, Kind: symbol.SymbolFunction, Source: "dynsym"},
			// Duplicate even/odd alias at the same Thumb function should collapse.
			{Name: "ovdProbeByval", Address: 0x5604c, Size: 0, Kind: symbol.SymbolFunction, Source: ""},
		},
	}

	// Entry point also carries bit 0 set for Thumb entry.
	functions := buildFunctions(image, core.ArchARM, 0x56001)
	if len(functions) != 2 {
		t.Fatalf("buildFunctions len = %d, want 2: %+v", len(functions), functions)
	}
	if functions[0].Name != "entry" || functions[0].Address != 0x56000 {
		t.Fatalf("functions[0] = (%q, 0x%x), want (entry, 0x56000)", functions[0].Name, functions[0].Address)
	}
	if functions[1].Name != "ovdProbeByval" || functions[1].Address != 0x5604c || functions[1].Size != 0x40 {
		t.Fatalf("functions[1] = (%q, 0x%x, 0x%x), want (ovdProbeByval, 0x5604c, 0x40)",
			functions[1].Name, functions[1].Address, functions[1].Size)
	}

	// Boundary discovery returns normalized even addresses; merging must not
	// duplicate ovdProbeByval or entry, and should still add genuinely new functions.
	boundaries := []core.FunctionBoundary{
		{Address: 0x56000, Size: 0x20, Name: "entry", Source: core.BoundaryEntry},
		{Address: 0x5604c, Size: 0x40, Name: "ovdProbeByval", Source: core.BoundarySymbol},
		{Address: 0x56100, Size: 0x30, Source: core.BoundaryCall},
	}
	merged := mergeBoundaryFunctions(functions, boundaries, image, core.ArchARM)
	if len(merged) != 3 {
		t.Fatalf("mergeBoundaryFunctions len = %d, want 3 (no odd/even duplicates): %+v", len(merged), merged)
	}
	if merged[0].Address != 0x56000 || merged[1].Address != 0x5604c || merged[2].Address != 0x56100 {
		t.Fatalf("unexpected merged addresses: %+v", merged)
	}
	if merged[1].Name != "ovdProbeByval" || merged[1].SelectedBy != "symbol" {
		t.Fatalf("symbol row should win collision: %+v", merged[1])
	}
}

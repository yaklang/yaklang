package asm2lowir

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

type opdStubParser struct{ stubParser }

func (p *opdStubParser) Kind() core.Architecture { return core.ArchPPC64 }
func (p *opdStubParser) DiscoverBoundaries(*core.ByteReader, core.BoundaryHints, *core.Image) (core.BoundaryResult, error) {
	return core.BoundaryResult{
		Functions: []core.FunctionBoundary{
			{Address: 0x103ec, Size: 4, Name: "sub_0x103ec", Source: core.BoundarySymbol},
		},
		Stats: core.BoundaryStats{Symbol: 1},
	}, nil
}

func TestWithFunctionResolvesPPC64OPDDescriptor(t *testing.T) {
	// blr
	code := make([]byte, 4)
	binary.BigEndian.PutUint32(code, 0x4e800020)
	reader, err := core.NewByteReader("ppc64_opd", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	artifact := &core.Artifact{
		Format: core.FormatELF,
		Target: core.Target{OS: core.OSLinux, Architecture: core.ArchPPC64, Bits: 64, ByteOrder: core.BigEndian},
		Image: &core.Image{
			Sections: []core.Section{{
				Name:           ".text",
				FileOffset:     0,
				FileSize:       uint64(len(code)),
				VirtualAddress: 0x103ec,
				MemorySize:     uint64(len(code)),
				Flags:          0x6,
			}},
			Symbols: []symbol.Symbol{{
				Name:    "sub_0x103ec",
				Address: 0x103ec,
				Size:    4,
				Kind:    symbol.SymbolFunction,
			}},
		},
		Hints: &core.BoundaryHints{
			ExecSections:   []core.Region{{Address: 0x103ec, Offset: 0, Size: uint64(len(code))}},
			OpdDescriptors: map[uint64]uint64{0x30540: 0x103ec},
		},
		Reader: reader,
		Parser: &opdStubParser{},
	}
	for _, selector := range []string{"0x30540", "sub_0x30540"} {
		res, err := Parse(context.Background(), artifact, WithFunction(selector))
		if err != nil {
			t.Fatalf("Parse(%q) failed: %v", selector, err)
		}
		if len(res.Boundaries) != 1 || res.Boundaries[0].Address != 0x103ec {
			t.Fatalf("Parse(%q) boundaries = %+v, want address 0x103ec", selector, res.Boundaries)
		}
	}
}

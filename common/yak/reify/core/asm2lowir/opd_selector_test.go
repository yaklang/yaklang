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

func TestAnnotateSymbolsResolvesStrippedPPC64OPDCall(t *testing.T) {
	t64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	artifact := &core.Artifact{
		Format: core.FormatELF,
		Target: core.Target{OS: core.OSLinux, Architecture: core.ArchPPC64, Bits: 64, ByteOrder: core.BigEndian},
		Image:  &core.Image{},
		Hints: &core.BoundaryHints{
			OpdDescriptors: map[uint64]uint64{0x30670: 0x1043c},
		},
	}
	ir := &core.LowIR{
		Functions: []core.Function{
			{
				ID:      1,
				Name:    "sub_0x104a4",
				Address: 0x104a4,
				Size:    0x80,
				Blocks: []core.Block{
					{
						ID:      1,
						Address: 0x104a4,
						Instructions: []core.Instruction{
							{
								Kind:    core.OpCall,
								Address: 0x10538,
								Operands: []core.Operand{{
									Kind:    core.OperandConstant,
									Type:    t64,
									Literal: core.EncodeLiteral(0x30670, 64),
								}},
							},
							{Kind: core.OpReturn, Address: 0x10548},
						},
					},
				},
			},
		},
	}
	annotateSymbols(artifact, ir)
	got := ir.Functions[0].Blocks[0].Instructions[0].Operands[0]
	if got.Kind != core.OperandConstant {
		t.Fatalf("expected OperandConstant, got %v", got.Kind)
	}
	if addr := literalValue(got.Literal); addr != 0x1043c {
		t.Fatalf("annotated stripped OPD call target = 0x%x, want 0x1043c", addr)
	}
}

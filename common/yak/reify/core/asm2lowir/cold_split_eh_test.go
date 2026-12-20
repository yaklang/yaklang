package asm2lowir

import (
	"bytes"
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/ehframe"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

type captureExtraEntriesParser struct {
	extraSeen map[uint64][]uint64
}

func (p *captureExtraEntriesParser) Kind() core.Architecture { return core.ArchAMD64 }
func (p *captureExtraEntriesParser) Name() string            { return "capture-eh" }
func (p *captureExtraEntriesParser) Available() bool         { return true }
func (p *captureExtraEntriesParser) Check(core.Target) error { return nil }
func (p *captureExtraEntriesParser) DiscoverBoundaries(_ *core.ByteReader, _ core.BoundaryHints, _ *core.Image) (core.BoundaryResult, error) {
	return core.BoundaryResult{}, nil
}
func (p *captureExtraEntriesParser) Parse(_ context.Context, req core.ParseRequest) (*core.ParseResult, error) {
	if p.extraSeen == nil {
		p.extraSeen = map[uint64][]uint64{}
	}
	p.extraSeen[req.Address] = append([]uint64(nil), req.ExtraEntries...)
	var blk core.Block
	if req.Address == 0x11f0 {
		br := core.Instruction{
			Address: 0x11f0,
			Kind:    core.OpBranch,
			Operands: []core.Operand{
				{Kind: core.OperandConstant, Type: core.ValueType{Kind: core.TypeInteger, Bits: 1}, Literal: []byte{1}},
			},
		}
		br.SetBranchSlots(core.ExternalBranchSlot(0x1090, ""), core.LocalBranchSlot(2))
		blk = core.Block{
			ID:           1,
			Address:      0x11f0,
			Instructions: []core.Instruction{br},
		}
	} else {
		blk = core.Block{
			ID:      1,
			Address: 0x1090,
			Instructions: []core.Instruction{
				{Address: 0x1090, Kind: core.OpReturn},
			},
		}
	}
	return &core.ParseResult{
		IR: &core.LowIR{
			Target: req.Target,
			Functions: []core.Function{
				{Name: "fn", Address: req.Address, Blocks: []core.Block{blk}},
			},
		},
	}, nil
}

func TestWave4DMergeColdFragmentsEHAndFallbackPPCTOC(t *testing.T) {
	// Minimal LSDA at 0x2140:
	//   lpstart_encoding = 0xff (DW_EH_PE_omit)
	//   ttype_encoding   = 0xff (DW_EH_PE_omit)
	//   call_site_enc    = 0x01 (DW_EH_PE_uleb128)
	//   call_site_len    = 4
	//   entry: start=0x00, len=0x10, landing_pad=0x21 (relative to 0x1090 -> 0x10b1), action=0
	lsda := []byte{0xff, 0xff, 0x01, 0x04, 0x00, 0x10, 0x21, 0x00}
	var buf bytes.Buffer
	buf.Write(make([]byte, 0x210))
	coldOff := uint64(0x90)
	hotOff := uint64(0x1f0)
	lsdaOff := uint64(buf.Len())
	buf.Write(lsda)
	raw := buf.Bytes()
	reader, err := core.NewByteReader("cold-eh", bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	parser := &captureExtraEntriesParser{}
	art := &core.Artifact{
		Kind:   core.KindNative,
		Format: core.FormatELF,
		Target: core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image: &core.Image{
			Sections: []core.Section{
				{Name: ".text", VirtualAddress: 0x1000, FileOffset: 0, FileSize: 0x210, MemorySize: 0x210, Flags: 0x6, Alloc: true},
				{Name: ".gcc_except_table", VirtualAddress: 0x2140, FileOffset: lsdaOff, FileSize: uint64(len(lsda)), MemorySize: uint64(len(lsda)), Alloc: true},
			},
			Symbols: []sym.Symbol{
				{Name: "adv_cpp_eh.cold", Address: 0x1090, Size: 0x50, Kind: sym.SymbolFunction},
				{Name: "adv_cpp_eh", Address: 0x11f0, Size: 0x20, Kind: sym.SymbolFunction},
			},
		},
		Hints: &core.BoundaryHints{
			ExecSections: []core.Region{
				{Address: 0x1000, Offset: 0, Size: 0x210},
			},
		},
		Reader: reader,
		Parser: parser,
	}
	_ = coldOff
	boundaries := []core.FunctionBoundary{
		{Name: "adv_cpp_eh.cold", Address: 0x1090, Size: 0x50, Source: "symbol", Confidence: core.BoundaryTrusted},
		{Name: "adv_cpp_eh", Address: 0x11f0, Size: 0x20, Source: "symbol", Confidence: core.BoundaryTrusted},
	}
	hotRegion := core.Region{Address: 0x11f0, Offset: hotOff, Size: 0x20}
	parsed, err := parser.Parse(context.Background(), core.ParseRequest{Target: art.Target, Address: 0x11f0})
	if err != nil {
		t.Fatal(err)
	}
	fde := ehframe.Entry{Location: 0x1090, Range: 0x50, LSDA: 0x2140}
	ehIdx := &artifactEHIndex{
		hasEHFrame:  true,
		allFDEs:     []ehframe.Entry{fde},
		fdesByStart: map[uint64]ehframe.Entry{0x1090: fde},
	}
	_, _, mergedEH, needsReparse := mergeColdFragments(
		context.Background(), art, Config{}, boundaries, boundaries[1], hotRegion, parsed, nil, nil, nil, ehIdx, nil,
	)
	if needsReparse {
		t.Fatal("unexpected needsReparse")
	}
	if len(mergedEH) != 1 || mergedEH[0].LandingPad != 0x10b1 {
		t.Fatalf("mergedEH = %+v, want single landing pad at 0x10b1", mergedEH)
	}
	gotExtra := parser.extraSeen[0x1090]
	if len(gotExtra) != 1 || gotExtra[0] != 0x10b1 {
		t.Fatalf("cold ExtraEntries = %#x, want [0x10b1]", gotExtra)
	}

	// Verify fallbackPPCTOCAddress prefers .got + 0x8000 over .opd+8, and falls back to .opd+8 if .got/.toc are absent.
	opdBytes := make([]byte, 24)
	opdReader, err := core.NewByteReader("ppc-opd", bytes.NewReader(opdBytes), int64(len(opdBytes)))
	if err != nil {
		t.Fatal(err)
	}
	ppcGotArt := &core.Artifact{
		Target: core.Target{Architecture: core.ArchPPC64, Bits: 64, ByteOrder: core.BigEndian},
		Image: &core.Image{
			Sections: []core.Section{
				{Name: ".opd", VirtualAddress: 0x307d8, FileOffset: 0, FileSize: 24, MemorySize: 24, Alloc: true},
				{Name: ".got", VirtualAddress: 0x207c8, MemorySize: 8, Alloc: true},
				{Name: ".toc", VirtualAddress: 0x207d0, MemorySize: 8, Alloc: true},
			},
			Relocations: []core.Relocation{
				{Address: 0x307e0, Type: "R_PPC64_RELATIVE", Value: 0x307c8},
			},
			Symbols: []sym.Symbol{},
		},
		Reader: opdReader,
	}
	if toc, ok := fallbackPPCTOCAddress(ppcGotArt); !ok || toc != 0x287c8 {
		t.Fatalf("fallbackPPCTOCAddress (with .got) = (%#x, %v), want (0x287c8, true)", toc, ok)
	}
	ppcOpdOnlyArt := &core.Artifact{
		Target: core.Target{Architecture: core.ArchPPC64, Bits: 64, ByteOrder: core.BigEndian},
		Image: &core.Image{
			Sections: []core.Section{
				{Name: ".opd", VirtualAddress: 0x307d8, FileOffset: 0, FileSize: 24, MemorySize: 24, Alloc: true},
			},
			Relocations: []core.Relocation{
				{Address: 0x307e0, Type: "R_PPC64_RELATIVE", Value: 0x307c8},
			},
			Symbols: []sym.Symbol{},
		},
		Reader: opdReader,
	}
	if toc, ok := fallbackPPCTOCAddress(ppcOpdOnlyArt); !ok || toc != 0x307c8 {
		t.Fatalf("fallbackPPCTOCAddress (.opd fallback) = (%#x, %v), want (0x307c8, true)", toc, ok)
	}
}

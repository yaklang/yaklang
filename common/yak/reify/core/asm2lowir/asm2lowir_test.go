package asm2lowir

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

type stubParser struct {
	requests int
}

func (p *stubParser) Kind() core.Architecture { return core.ArchAMD64 }
func (p *stubParser) Name() string            { return "stub" }
func (p *stubParser) Available() bool         { return true }
func (p *stubParser) Check(core.Target) error { return nil }
func (p *stubParser) Parse(_ context.Context, request core.ParseRequest) (*core.ParseResult, error) {
	p.requests++
	return &core.ParseResult{IR: &core.LowIR{
		Target: request.Target,
		Functions: []core.Function{{
			Address: request.Address,
			Blocks:  []core.Block{{ID: 1, Address: request.Address}},
		}},
	}}, nil
}
func (p *stubParser) DiscoverBoundaries(*core.ByteReader, core.BoundaryHints, *core.Image) (core.BoundaryResult, error) {
	return core.BoundaryResult{
		Functions: []core.FunctionBoundary{
			{Address: 0x1000, Size: 4, Name: "main", Source: core.BoundarySymbol},
			{Address: 0x1004, Size: 4, Source: core.BoundaryCall},
		},
		Stats: core.BoundaryStats{Symbol: 1, Call: 1},
	}, nil
}

func testArtifact(t *testing.T, parser core.Parser) *core.Artifact {
	t.Helper()
	reader, err := core.NewByteReader("fixture", strings.NewReader("0123456789abcdef"), 16)
	if err != nil {
		t.Fatal(err)
	}
	return &core.Artifact{
		Origin: core.Origin{Name: "fixture", Size: 16},
		Kind:   core.KindNative,
		Format: core.FormatELF,
		Target: core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image: &core.Image{
			Sections: []core.Section{{Name: ".text", FileOffset: 0, FileSize: 16, VirtualAddress: 0x1000, MemorySize: 16}},
			Symbols:  []sym.Symbol{{Name: "main", Address: 0x1000, Size: 4, Kind: sym.SymbolFunction}},
		},
		Hints:  &core.BoundaryHints{ExecSections: []core.Region{{Address: 0x1000, Offset: 0, Size: 16}}},
		Reader: reader,
		Parser: parser,
	}
}

func TestParseSplitsFunctionsAndNamesThem(t *testing.T) {
	parser := &stubParser{}
	artifact := testArtifact(t, parser)
	result, err := Parse(context.Background(), artifact, WithAll())
	if err != nil {
		t.Fatal(err)
	}
	if parser.requests != 2 {
		t.Fatalf("parser calls = %d, want one per boundary", parser.requests)
	}
	if len(result.IR.Functions) != 2 {
		t.Fatalf("functions = %d", len(result.IR.Functions))
	}
	if result.IR.Functions[0].Name != "main" || result.IR.Functions[0].Boundary != core.BoundarySymbol {
		t.Fatalf("first function = %+v", result.IR.Functions[0])
	}
	if result.BoundaryStats.Symbol != 1 {
		t.Fatalf("stats = %+v", result.BoundaryStats)
	}
}

func TestParseRejectsMissingSelection(t *testing.T) {
	artifact := testArtifact(t, &stubParser{})
	if _, err := Parse(context.Background(), artifact); err == nil {
		t.Fatal("missing selection was accepted")
	}
}

// thumbSymbolParser reports one Thumb function whose symbol value keeps the
// marker bit set. A boundary discoverer aligns it and records the mode.
type thumbSymbolParser struct {
	stubParser
	address      uint64
	size         int64
	mode         string
	disasmAddr   uint64
	disasmSize   int64
	disasmMode   string
	discovered   []core.FunctionBoundary
	disasmResult *core.Disassembly
}

func (p *thumbSymbolParser) DiscoverBoundaries(*core.ByteReader, core.BoundaryHints, *core.Image) (core.BoundaryResult, error) {
	if len(p.discovered) > 0 {
		return core.BoundaryResult{Functions: p.discovered}, nil
	}
	return core.BoundaryResult{Functions: []core.FunctionBoundary{{
		Address: 0x1000, Size: 4, Name: "thumb_func", Source: core.BoundarySymbol, Mode: "thumb",
	}}}, nil
}

func (p *thumbSymbolParser) Parse(_ context.Context, request core.ParseRequest) (*core.ParseResult, error) {
	p.address, p.size, p.mode = request.Address, request.Reader.Size(), request.Target.Mode
	return p.stubParser.Parse(context.Background(), request)
}

func (p *thumbSymbolParser) Disassemble(_ context.Context, request core.ParseRequest) (*core.Disassembly, error) {
	p.disasmAddr, p.disasmSize, p.disasmMode = request.Address, request.Reader.Size(), request.Target.Mode
	if p.disasmResult != nil {
		return p.disasmResult, nil
	}
	return &core.Disassembly{Text: "0x1000  07 20  movs r0, #7\n", Instructions: 1}, nil
}

// noDiscoverThumbParser implements Parser and Disassembler without BoundaryDiscoverer
// so symbol-fallback paths are exercised directly.
type noDiscoverThumbParser struct {
	address    uint64
	size       int64
	mode       string
	disasmAddr uint64
	disasmSize int64
	disasmMode string
}

func (p *noDiscoverThumbParser) Kind() core.Architecture { return core.ArchARM }
func (p *noDiscoverThumbParser) Name() string            { return "no-discover-thumb" }
func (p *noDiscoverThumbParser) Available() bool         { return true }
func (p *noDiscoverThumbParser) Check(core.Target) error { return nil }
func (p *noDiscoverThumbParser) Parse(_ context.Context, request core.ParseRequest) (*core.ParseResult, error) {
	p.address, p.size, p.mode = request.Address, request.Reader.Size(), request.Target.Mode
	return &core.ParseResult{IR: &core.LowIR{
		Target: request.Target,
		Functions: []core.Function{{
			Address: request.Address,
			Blocks:  []core.Block{{ID: 1, Address: request.Address}},
		}},
	}}, nil
}
func (p *noDiscoverThumbParser) Disassemble(_ context.Context, request core.ParseRequest) (*core.Disassembly, error) {
	p.disasmAddr, p.disasmSize, p.disasmMode = request.Address, request.Reader.Size(), request.Target.Mode
	return &core.Disassembly{Text: "0x1000  07 20  movs r0, #7\n", Instructions: 1}, nil
}

// TestFunctionSelectionUsesTheDiscoveredBoundary checks that decoding one function
// by name starts where the boundary discoverer said, not at the raw symbol value.
// On ARM a Thumb symbol is stored with the low bit set, and decoding from there
// lands half an instruction early.
func TestFunctionSelectionUsesTheDiscoveredBoundary(t *testing.T) {
	parser := &thumbSymbolParser{}
	artifact := testArtifact(t, parser)
	artifact.Target = core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian}
	artifact.Image.Symbols = []sym.Symbol{
		{Name: "thumb_func", Address: 0x1001, Size: 4, Kind: sym.SymbolFunction},
		{Name: "thumb_alias", Address: 0x1001, Size: 4, Kind: sym.SymbolFunction},
	}
	artifact.Hints = &core.BoundaryHints{ExecSections: []core.Region{{Address: 0x1000, Size: 16}}}

	for _, name := range []string{"thumb_func", "thumb_alias"} {
		t.Run(name, func(t *testing.T) {
			result, err := Parse(context.Background(), artifact, WithFunction(name))
			if err != nil {
				t.Fatal(err)
			}
			if parser.address != 0x1000 || parser.mode != "thumb" {
				t.Fatalf("parsed address = %#x, mode = %q, want 0x1000 and thumb", parser.address, parser.mode)
			}
			if functions := result.IR.Functions; len(functions) != 1 || functions[0].Name != name || functions[0].Size != 4 {
				t.Fatalf("unexpected functions: %+v", functions)
			}
		})
	}

	t.Run("zero_size_alias_inherits_discovered_range", func(t *testing.T) {
		zeroSizeArtifact := testArtifact(t, parser)
		zeroSizeArtifact.Target = core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian}
		zeroSizeArtifact.Image.Symbols = []sym.Symbol{
			{Name: "thumb_func", Address: 0x1001, Size: 4, Kind: sym.SymbolFunction},
			{Name: "thumb_alias", Address: 0x1001, Size: 0, Kind: sym.SymbolFunction},
		}
		zeroSizeArtifact.Hints = &core.BoundaryHints{ExecSections: []core.Region{{Address: 0x1000, Size: 16}}}

		result, err := Parse(context.Background(), zeroSizeArtifact, WithFunction("thumb_alias"))
		if err != nil {
			t.Fatal(err)
		}
		if parser.address != 0x1000 || parser.size != 4 || parser.mode != "thumb" {
			t.Fatalf("parsed address = %#x, size = %d, mode = %q, want 0x1000, 4, thumb", parser.address, parser.size, parser.mode)
		}
		if functions := result.IR.Functions; len(functions) != 1 || functions[0].Name != "thumb_alias" || functions[0].Size != 4 {
			t.Fatalf("unexpected functions: %+v", functions)
		}
	})
}

func TestDisassembleHonorsFunctionMode(t *testing.T) {
	for _, tc := range []struct {
		name         string
		defaultMode  string
		boundaryMode string
	}{
		{"thumb function in arm image", "arm", "thumb"},
		{"arm function in thumb image", "thumb", "arm"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parser := &thumbSymbolParser{
				discovered: []core.FunctionBoundary{{
					Address: 0x1000, Size: 4, Name: "target_fn", Source: core.BoundarySymbol, Mode: tc.boundaryMode,
				}},
			}
			artifact := testArtifact(t, parser)
			artifact.Target = core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian, Mode: tc.defaultMode}
			artifact.Image.Symbols = []sym.Symbol{{Name: "target_fn", Address: 0x1000, Size: 4, Kind: sym.SymbolFunction}}
			artifact.Hints = &core.BoundaryHints{ExecSections: []core.Region{{Address: 0x1000, Size: 16}}}

			if _, err := Disassemble(context.Background(), artifact, WithFunction("target_fn")); err != nil {
				t.Fatal(err)
			}
			if parser.disasmMode != tc.boundaryMode {
				t.Fatalf("disassembled mode = %q, want %q", parser.disasmMode, tc.boundaryMode)
			}
			if parser.disasmAddr != 0x1000 {
				t.Fatalf("disassembled address = %#x, want 0x1000", parser.disasmAddr)
			}
		})
	}
}

func TestFunctionSelectionAliasPreservesThumbMode(t *testing.T) {
	for _, tc := range []struct {
		name       string
		symbolSize uint64
	}{
		{"explicit size", 4},
		{"inferred size", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parser := &thumbSymbolParser{}
			artifact := testArtifact(t, parser)
			artifact.Target = core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian, Mode: "arm"}
			artifact.Image.Symbols = []sym.Symbol{
				{Name: "thumb_func", Address: 0x1001, Size: tc.symbolSize, Kind: sym.SymbolFunction},
				{Name: "thumb_alias", Address: 0x1001, Size: tc.symbolSize, Kind: sym.SymbolFunction},
				{Name: "next_func", Address: 0x1005, Size: 4, Kind: sym.SymbolFunction},
			}
			artifact.Hints = &core.BoundaryHints{ExecSections: []core.Region{{Address: 0x1000, Size: 16}}}

			parsed, err := Parse(context.Background(), artifact, WithFunction("thumb_alias"))
			if err != nil {
				t.Fatal(err)
			}
			if parser.address != 0x1000 || parser.size != 4 || parser.mode != "thumb" {
				t.Fatalf("Parse got addr=%#x size=%d mode=%q, want 0x1000/4/thumb", parser.address, parser.size, parser.mode)
			}
			if parsed.IR.Functions[0].Name != "thumb_alias" || parsed.IR.Functions[0].Size != 4 {
				t.Fatalf("unexpected function = %+v", parsed.IR.Functions[0])
			}

			if _, err := Disassemble(context.Background(), artifact, WithFunction("thumb_alias")); err != nil {
				t.Fatal(err)
			}
			if parser.disasmAddr != 0x1000 || parser.disasmSize != 4 || parser.disasmMode != "thumb" {
				t.Fatalf("Disassemble got addr=%#x size=%d mode=%q, want 0x1000/4/thumb", parser.disasmAddr, parser.disasmSize, parser.disasmMode)
			}
		})

		t.Run("no discoverer fallback/"+tc.name, func(t *testing.T) {
			parser := &noDiscoverThumbParser{}
			artifact := testArtifact(t, parser)
			artifact.Target = core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian, Mode: "arm"}
			artifact.Image.Symbols = []sym.Symbol{
				{Name: "thumb_func", Address: 0x1001, Size: tc.symbolSize, Kind: sym.SymbolFunction},
				{Name: "thumb_alias", Address: 0x1001, Size: tc.symbolSize, Kind: sym.SymbolFunction},
				{Name: "next_func", Address: 0x1005, Size: 4, Kind: sym.SymbolFunction},
			}
			artifact.Hints = &core.BoundaryHints{ExecSections: []core.Region{{Address: 0x1000, Size: 16}}}

			if _, err := Parse(context.Background(), artifact, WithFunction("thumb_alias")); err != nil {
				t.Fatal(err)
			}
			if parser.address != 0x1000 || parser.size != 4 || parser.mode != "thumb" {
				t.Fatalf("fallback Parse got addr=%#x size=%d mode=%q, want 0x1000/4/thumb", parser.address, parser.size, parser.mode)
			}
			if _, err := Disassemble(context.Background(), artifact, WithFunction("thumb_alias")); err != nil {
				t.Fatal(err)
			}
			if parser.disasmAddr != 0x1000 || parser.disasmSize != 4 || parser.disasmMode != "thumb" {
				t.Fatalf("fallback Disassemble got addr=%#x size=%d mode=%q, want 0x1000/4/thumb", parser.disasmAddr, parser.disasmSize, parser.disasmMode)
			}
		})
	}
}

func TestCodeAddressOnlyMasksARM(t *testing.T) {
	for _, tc := range []struct {
		arch core.Architecture
		addr uint64
		want uint64
	}{
		{core.ArchARM, 0x31, 0x30},
		{core.ArchAMD64, 0x31, 0x31},
		{core.Arch386, 0x31, 0x31},
		{core.ArchARM64, 0x31, 0x31},
	} {
		if got := codeAddress(tc.arch, tc.addr); got != tc.want {
			t.Fatalf("codeAddress(%s, %#x) = %#x, want %#x", tc.arch, tc.addr, got, tc.want)
		}
	}
}

func TestAnnotateBranchOwners(t *testing.T) {
	boundaries := []core.FunctionBoundary{{Address: 0x1000, Size: 0x100, Name: "sub_0x1000"}}
	diagnostics := annotateBranchOwners([]core.Diagnostic{{Code: "branch-target-outside-region", Message: "control transfer at 0x100a targets 0x1040 outside the decoded region"}}, boundaries)
	if len(diagnostics) != 1 || !strings.Contains(diagnostics[0].Message, "owner=sub_0x1000") {
		t.Fatalf("diagnostics=%+v", diagnostics)
	}
}

// sizedArtifact builds an artifact big enough to hold several boundaries.
func sizedArtifact(t *testing.T, parser core.Parser, size int64) *core.Artifact {
	t.Helper()
	reader, err := core.NewByteReader("fixture", strings.NewReader(strings.Repeat("A", int(size))), size)
	if err != nil {
		t.Fatal(err)
	}
	return &core.Artifact{
		Origin: core.Origin{Name: "fixture", Size: size},
		Kind:   core.KindNative,
		Format: core.FormatELF,
		Target: core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image: &core.Image{
			Sections: []core.Section{{Name: ".text", FileOffset: 0, FileSize: uint64(size), VirtualAddress: 0x1000, MemorySize: uint64(size)}},
		},
		Hints:  &core.BoundaryHints{ExecSections: []core.Region{{Address: 0x1000, Offset: 0, Size: uint64(size)}}},
		Reader: reader,
		Parser: parser,
	}
}

// truncatingParser reports an outward branch while the requested reader is
// shorter than the branch target. It simulates a symbol (or scan) size that
// stops at the first block of a real function.
type truncatingParser struct {
	thumbSymbolParser
	sizes   []int64
	outward uint64
}

func (p *truncatingParser) Parse(ctx context.Context, request core.ParseRequest) (*core.ParseResult, error) {
	p.sizes = append(p.sizes, request.Reader.Size())
	result, err := p.thumbSymbolParser.Parse(ctx, request)
	if err == nil && result != nil && p.outward > request.Address+uint64(request.Reader.Size()) {
		result.Diagnostics = append(result.Diagnostics, core.Diagnostic{
			Code:    "block-falls-off-region",
			Message: fmt.Sprintf("block 0 branch targets 0x%x falls outside the region", p.outward),
		})
	}
	return result, err
}

// TestSelectedFunctionRepairsAnOutwardBranch covers a declared extent that ends
// before a block the body branches to. The decode must extend to the target and
// report the repair, not return a silent prefix.
func TestSelectedFunctionRepairsAnOutwardBranch(t *testing.T) {
	parser := &truncatingParser{
		thumbSymbolParser: thumbSymbolParser{discovered: []core.FunctionBoundary{
			{Address: 0x1000, Size: 0x50, Name: "sub_0x1000", Source: core.BoundaryCall},
			{Address: 0x1300, Size: 0x20, Name: "sub_0x1300", Source: core.BoundaryEHFrame},
		}},
		outward: 0x1200,
	}
	artifact := sizedArtifact(t, parser, 0x2000)

	result, err := Parse(context.Background(), artifact, WithFunction("sub_0x1000"))
	if err != nil {
		t.Fatal(err)
	}
	if len(parser.sizes) != 2 || parser.sizes[0] != 0x50 || parser.sizes[1] != 0x210 {
		t.Fatalf("parse sizes = %v, want [0x50 0x210]", parser.sizes)
	}
	if len(result.Boundaries) != 1 {
		t.Fatalf("boundaries = %+v", result.Boundaries)
	}
	boundary := result.Boundaries[0]
	if boundary.Size != 0x210 || !boundary.Extended || boundary.OriginalSize != 0x50 {
		t.Fatalf("boundary = %+v, want 0x210 from 0x50", boundary)
	}
	if len(result.IR.Functions) != 1 || result.IR.Functions[0].Size != 0x210 {
		t.Fatalf("function = %+v, want size 0x210", result.IR.Functions)
	}
	repaired := false
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.Code == "boundary-extent-repaired" && strings.Contains(diagnostic.Message, "0x1200") {
			repaired = true
		}
	}
	if !repaired {
		t.Fatalf("no boundary-extent-repaired diagnostic: %+v", result.Diagnostics)
	}
}

// TestSelectedFunctionDoesNotFollowATailCall keeps a direct jump to another
// recovered function out of the current body.
func TestSelectedFunctionDoesNotFollowATailCall(t *testing.T) {
	parser := &truncatingParser{
		thumbSymbolParser: thumbSymbolParser{discovered: []core.FunctionBoundary{
			{Address: 0x1000, Size: 0x50, Name: "sub_0x1000", Source: core.BoundaryCall},
			{Address: 0x1300, Size: 0x20, Name: "sub_0x1300", Source: core.BoundaryEHFrame},
		}},
		outward: 0x1300,
	}
	artifact := sizedArtifact(t, parser, 0x2000)
	artifact.Hints.FunctionStarts = []uint64{0x1300}

	result, err := Parse(context.Background(), artifact, WithFunction("sub_0x1000"))
	if err != nil {
		t.Fatal(err)
	}
	if len(parser.sizes) != 1 || parser.sizes[0] != 0x50 {
		t.Fatalf("parse sizes = %v, want one 0x50 parse", parser.sizes)
	}
	if result.Boundaries[0].Size != 0x50 || result.Boundaries[0].Extended {
		t.Fatalf("boundary = %+v, want the unchanged 0x50 extent", result.Boundaries[0])
	}
}

// TestSelectedFunctionKeepsDiscoveredSize is the regression for a selected
// function whose boundary scanner already measured the body. The selector path
// used to extend a heuristic boundary to the next trusted start, so a 41-byte
// call-target function was decoded up to the next EH-frame entry.
func TestSelectedFunctionKeepsDiscoveredSize(t *testing.T) {
	parser := &thumbSymbolParser{discovered: []core.FunctionBoundary{
		{Address: 0x1000, Size: 41, Name: "sub_0x1000", Source: core.BoundaryCall},
		{Address: 0x10f0, Size: 47, Name: "sub_0x10f0", Source: core.BoundaryEHFrame},
	}}
	artifact := sizedArtifact(t, parser, 0x2000)

	result, err := Parse(context.Background(), artifact, WithFunction("sub_0x1000"))
	if err != nil {
		t.Fatal(err)
	}
	if parser.size != 41 {
		t.Fatalf("decoded size = %d, want the discovered 41 bytes", parser.size)
	}
	if len(result.Boundaries) != 1 || result.Boundaries[0].Size != 41 || result.Boundaries[0].Extended {
		t.Fatalf("boundary = %+v, want 41 bytes and no extension", result.Boundaries)
	}
	if functions := result.IR.Functions; len(functions) != 1 || functions[0].Size != 41 {
		t.Fatalf("functions = %+v, want one 41-byte function", functions)
	}
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.Code == "boundary-extended" || diagnostic.Code == "boundary-extension-capped" {
			t.Fatalf("unexpected extension diagnostic: %+v", diagnostic)
		}
	}
}

// TestSelectedZeroSizeHintBoundaryUsesNextTrustedStart keeps the fallback for a
// heuristic start with no measured size: it may grow to the next trusted start.
func TestSelectedZeroSizeHintBoundaryUsesNextTrustedStart(t *testing.T) {
	parser := &thumbSymbolParser{discovered: []core.FunctionBoundary{
		{Address: 0x1000, Size: 0, Name: "sub_0x1000", Source: core.BoundaryCall},
		{Address: 0x1200, Size: 0x10, Name: "sub_0x1200", Source: core.BoundaryEHFrame},
	}}
	artifact := sizedArtifact(t, parser, 0x2000)

	if _, err := Parse(context.Background(), artifact, WithFunction("sub_0x1000")); err != nil {
		t.Fatal(err)
	}
	if parser.size != 0x200 {
		t.Fatalf("decoded size = %#x, want 0x200 up to the next trusted start", parser.size)
	}
}

// TestSelectedTrustedZeroSizeUsesNextDiscoveredStart covers a trusted boundary
// without a measured size. Its single-element selection must still stop at the
// next discovered start, not decode the rest of the section.
func TestSelectedTrustedZeroSizeUsesNextDiscoveredStart(t *testing.T) {
	parser := &thumbSymbolParser{discovered: []core.FunctionBoundary{
		{Address: 0x1000, Size: 0, Name: "sub_0x1000", Source: core.BoundaryEHFrame},
		{Address: 0x1050, Size: 0x20, Name: "sub_0x1050", Source: core.BoundaryCall},
	}}
	artifact := sizedArtifact(t, parser, 0x2000)

	if _, err := Parse(context.Background(), artifact, WithFunction("sub_0x1000")); err != nil {
		t.Fatal(err)
	}
	if parser.size != 0x50 {
		t.Fatalf("decoded size = %#x, want 0x50 up to the next discovered start", parser.size)
	}
}

// TestPLTStartsSplitAnEnclosingEHFrameRange is the regression for a linker CFI
// record that covers a whole .plt section: the PLT stubs inside it are separate
// functions, so the enclosing range must stop at the first stub.
func TestPLTStartsSplitAnEnclosingEHFrameRange(t *testing.T) {
	parser := &thumbSymbolParser{discovered: []core.FunctionBoundary{
		{Address: 0x1000, Size: 0x100, Source: core.BoundaryEHFrame},
		{Address: 0x1010, Size: 16, Name: "getenv", Source: core.BoundaryPLT},
		{Address: 0x1020, Size: 16, Name: "strlen", Source: core.BoundaryPLT},
	}}
	artifact := sizedArtifact(t, parser, 0x2000)

	result, err := Parse(context.Background(), artifact, WithAll())
	if err != nil {
		t.Fatal(err)
	}
	sizes := map[uint64]uint64{}
	for _, boundary := range result.Boundaries {
		sizes[boundary.Address] = boundary.Size
	}
	if sizes[0x1000] != 0x10 {
		t.Fatalf("enclosing EH-frame range = %#x, want 0x10 before the first PLT stub", sizes[0x1000])
	}
	if sizes[0x1010] != 16 || sizes[0x1020] != 16 {
		t.Fatalf("PLT stubs = %#x/%#x, want 16/16", sizes[0x1010], sizes[0x1020])
	}
}

// TestCallTargetInsideAFunctionKeepsTheFunctionRange: only PLT stubs split an
// enclosing range. A call target inside a body can be a local label, so it must
// not truncate the function.
func TestCallTargetInsideAFunctionKeepsTheFunctionRange(t *testing.T) {
	parser := &thumbSymbolParser{discovered: []core.FunctionBoundary{
		{Address: 0x1000, Size: 0x100, Source: core.BoundaryEHFrame},
		{Address: 0x1050, Size: 8, Source: core.BoundaryCall},
	}}
	artifact := sizedArtifact(t, parser, 0x2000)

	result, err := Parse(context.Background(), artifact, WithAll())
	if err != nil {
		t.Fatal(err)
	}
	for _, boundary := range result.Boundaries {
		if boundary.Address == 0x1000 && boundary.Size != 0x100 {
			t.Fatalf("call target truncated the function to %#x", boundary.Size)
		}
	}
}

// TestFunctionSelectionAcceptsAtPrefixedAddress lets a caller name a function
// by address without first listing functions: --func @0x1000. The @ prefix is
// a display convention, not part of the name.
func TestFunctionSelectionAcceptsAtPrefixedAddress(t *testing.T) {
	parser := &thumbSymbolParser{discovered: []core.FunctionBoundary{
		{Address: 0x1000, Size: 4, Name: "thumb_func", Source: core.BoundarySymbol, Mode: "thumb"},
		{Address: 0x2000, Size: 4, Name: "other", Source: core.BoundaryCall},
	}}
	artifact := sizedArtifact(t, parser, 0x4000)
	for _, name := range []string{"@0x1000", "@0X1000", "0x1000", "sub_0x1000"} {
		result, err := Parse(context.Background(), artifact, WithFunction(name))
		if err != nil {
			t.Fatalf("Parse(%q): %v", name, err)
		}
		if len(result.Boundaries) != 1 || result.Boundaries[0].Address != 0x1000 {
			t.Fatalf("Parse(%q) boundaries = %+v", name, result.Boundaries)
		}
	}
}

// errorBoundaryParser fails to decode the addresses in fail, which stands for a
// guessed boundary that landed on a literal pool or jump table.
type errorBoundaryParser struct {
	stubParser
	fail map[uint64]bool
}

func (p *errorBoundaryParser) Disassemble(_ context.Context, request core.ParseRequest) (*core.Disassembly, error) {
	if p.fail[request.Address] {
		return nil, fmtCommentError{address: request.Address}
	}
	return &core.Disassembly{Text: "nop\n", Instructions: 1}, nil
}

type fmtCommentError struct{ address uint64 }

func (e fmtCommentError) Error() string {
	return "no instruction decoded"
}

func TestDisassembleContinuesAfterUndecodableBoundary(t *testing.T) {
	parser := &errorBoundaryParser{fail: map[uint64]bool{0x1000: true, 0x1008: true}}
	artifact := testArtifact(t, parser)
	boundaries := []core.FunctionBoundary{
		{Address: 0x1000, Size: 4, Source: core.BoundaryCall},
		{Address: 0x1004, Size: 4, Source: core.BoundarySymbol},
		{Address: 0x1008, Size: 4, Source: core.BoundaryScan},
	}
	disassembly, err := disassembleRange(context.Background(), artifact, parser, settings(nil), boundaries, 0, len(boundaries))
	if err != nil {
		t.Fatalf("one undecodable boundary aborted the image: %v", err)
	}
	if disassembly.Instructions != 1 {
		t.Fatalf("decoded %d boundaries, want the one that succeeds", disassembly.Instructions)
	}
	codes := map[string]int{}
	for _, diagnostic := range disassembly.Diagnostics {
		codes[diagnostic.Code]++
	}
	if codes["data-in-code"] != 2 {
		t.Fatalf("guessed boundaries were not classified as data: %+v", disassembly.Diagnostics)
	}
	if codes["function-parse-error"] != 0 {
		t.Fatalf("symbol boundary lost its parse error: %+v", disassembly.Diagnostics)
	}
}

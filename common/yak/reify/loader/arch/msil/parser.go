// Package msil decodes ECMA-335 CIL (MSIL) method bodies and lifts them to
// LowIR. It is the architecture parser for core.ArchMSIL: the PE loader supplies
// container symbols and a read-only .dotnet.meta section, while this parser
// reads that section through ParseRequest.ReadMemory and decodes one method
// body per request.
package msil

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/reify/loader/internal/dotnetmeta"
)

// Parser implements the MSIL architecture interfaces.
type Parser struct{}

var (
	_ core.Parser                    = Parser{}
	_ core.Disassembler              = Parser{}
	_ core.BoundaryDiscoverer        = Parser{}
	_ core.ContextBoundaryDiscoverer = Parser{}
	_ core.ArchFactsProvider         = Parser{}
)

var argRegNames = []string{
	"p0", "p1", "p2", "p3", "p4", "p5", "p6", "p7",
	"p8", "p9", "p10", "p11", "p12", "p13", "p14", "p15",
}

// Facts describes the virtual argument/return register model for lifted CIL
// methods. The IL evaluation stack is modelled by the caller's LowIR values,
// not by a machine register file.
func Facts() core.ArchFacts {
	return core.ArchFacts{
		Registers: core.RegisterModel{
			Naming:    core.RegisterNamingPlain,
			Width:     64,
			Arguments: argRegNames,
			Return:    "r0",
		},
		Frame: core.FrameModel{
			StackPointer: "sp",
			StackGrowth:  -1,
		},
	}
}

func (Parser) Kind() core.Architecture { return core.ArchMSIL }
func (Parser) Name() string            { return "msil" }
func (Parser) Available() bool         { return true }
func (Parser) Facts() core.ArchFacts   { return Facts() }

func (Parser) Check(target core.Target) error {
	if target.Architecture != core.ArchMSIL {
		return fmt.Errorf("wanted architecture %s, got %s", core.ArchMSIL, target.Architecture)
	}
	if target.Bits != 32 && target.Bits != 64 {
		return fmt.Errorf("msil requires 32-bit or 64-bit addresses, got %d", target.Bits)
	}
	return nil
}

func (Parser) Parse(ctx context.Context, request core.ParseRequest) (*core.ParseResult, error) {
	if err := (Parser{}).Check(request.Target); err != nil {
		return nil, err
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	meta, method, body, diagnostics, err := decodeRequest(request)
	if err != nil {
		return nil, err
	}
	ir, liftDiagnostics := liftMethod(request, meta, method, body)
	result := &core.ParseResult{
		IR:          ir,
		Diagnostics: append(diagnostics, liftDiagnostics...),
	}
	if request.WithAssembly {
		result.Assembly = renderBodyText(request.Address, body)
	}
	return result, nil
}

func (Parser) Disassemble(ctx context.Context, request core.ParseRequest) (*core.Disassembly, error) {
	if err := (Parser{}).Check(request.Target); err != nil {
		return nil, err
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	_, _, body, diagnostics, err := decodeRequest(request)
	if err != nil {
		return nil, err
	}
	return disassembleBody(request.Address, body, diagnostics), nil
}

// decodeRequest resolves the metadata, CLI header and method body for one
// request. It uses only standard request fields and read-only mapped views.
func decodeRequest(request core.ParseRequest) (*dotnetmeta.Image, *dotnetmeta.Method, *MethodBody, []core.Diagnostic, error) {
	header, err := readCLIHeader(request.ReadMemory)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	imageBase, err := dotnetmeta.ReadPEImageBase(request.ReadMemory)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("msil: %w", err)
	}
	meta, err := loadMetadata(request.ReadMemory, header.MetadataSize)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	if request.Address < imageBase {
		return nil, nil, nil, nil, fmt.Errorf("msil: request address 0x%x is below image base 0x%x", request.Address, imageBase)
	}
	rva := request.Address - imageBase
	if rva > math.MaxUint32 {
		return nil, nil, nil, nil, fmt.Errorf("msil: method RVA 0x%x overflows 32 bits", rva)
	}
	method := meta.MethodByRVA(uint32(rva))
	if method == nil {
		return nil, nil, nil, nil, fmt.Errorf("msil: no method starts at RVA 0x%x", rva)
	}
	body, diagnostics, err := decodeBody(request, meta, method)
	if err != nil {
		return nil, nil, nil, diagnostics, fmt.Errorf("method 0x%08x %s: %w", method.Token, method.Name, err)
	}
	return meta, method, body, diagnostics, nil
}

func readCLIHeader(readMem func(uint64, int) ([]byte, bool)) (dotnetmeta.CLIHeader, error) {
	if readMem == nil {
		return dotnetmeta.CLIHeader{}, fmt.Errorf("msil: ParseRequest.ReadMemory is required")
	}
	data, ok := readMem(dotnetmeta.CLIBaseAddr, dotnetmeta.CLIHeaderSize)
	if !ok || len(data) < dotnetmeta.CLIHeaderSize {
		return dotnetmeta.CLIHeader{}, fmt.Errorf("msil: CLI header is not available at 0x%x", dotnetmeta.CLIBaseAddr)
	}
	header, err := dotnetmeta.ParseCLIHeader(data)
	if err != nil {
		return dotnetmeta.CLIHeader{}, fmt.Errorf("msil: %w", err)
	}
	if header.MetadataRVA == 0 || header.MetadataSize == 0 {
		return dotnetmeta.CLIHeader{}, fmt.Errorf("msil: CLI header has no metadata directory")
	}
	if header.MetadataSize > 512<<20 {
		return dotnetmeta.CLIHeader{}, fmt.Errorf("msil: CLI metadata size %d exceeds the parser limit", header.MetadataSize)
	}
	return header, nil
}

var (
	metadataCacheMu sync.Mutex
	metadataCache   = make(map[[32]byte]*dotnetmeta.Image, metadataCacheLimit)
)

const metadataCacheLimit = 8

// metadataCacheKey samples the metadata at deterministic offsets so cache
// lookup does not copy the whole metadata for every method in an assembly.
func metadataCacheKey(readMem func(uint64, int) ([]byte, bool), size uint32) ([32]byte, error) {
	hash := sha256.New()
	var sizeBytes [4]byte
	binary.LittleEndian.PutUint32(sizeBytes[:], size)
	hash.Write(sizeBytes[:])
	offsets := []uint64{0, uint64(size) / 3, uint64(size) * 2 / 3}
	if size > 64 {
		offsets = append(offsets, uint64(size)-64)
	}
	for _, offset := range offsets {
		length := uint32(64)
		if offset+uint64(length) > uint64(size) {
			length = size - uint32(offset)
		}
		data, ok := readMem(dotnetmeta.MetaBaseAddr+offset, int(length))
		if !ok || len(data) < int(length) {
			return [32]byte{}, fmt.Errorf("msil: metadata sample at offset 0x%x is unavailable", offset)
		}
		hash.Write(data[:length])
	}
	var key [32]byte
	copy(key[:], hash.Sum(nil))
	return key, nil
}

func loadMetadata(readMem func(uint64, int) ([]byte, bool), size uint32) (*dotnetmeta.Image, error) {
	if readMem == nil {
		return nil, fmt.Errorf("msil: ParseRequest.ReadMemory is required")
	}
	if size == 0 {
		return nil, fmt.Errorf("msil: CLI metadata size is zero")
	}
	if size > 512<<20 {
		return nil, fmt.Errorf("msil: CLI metadata size %d exceeds the parser limit", size)
	}
	key, err := metadataCacheKey(readMem, size)
	if err != nil {
		return nil, err
	}
	metadataCacheMu.Lock()
	meta := metadataCache[key]
	metadataCacheMu.Unlock()
	if meta != nil {
		return meta, nil
	}
	data, ok := readMem(dotnetmeta.MetaBaseAddr, int(size))
	if !ok || len(data) < int(size) {
		return nil, fmt.Errorf("msil: metadata at 0x%x size %d is unavailable", dotnetmeta.MetaBaseAddr, size)
	}
	meta, _, err = dotnetmeta.ParseMetadata(data[:size])
	if err != nil {
		return nil, fmt.Errorf("parse metadata: %w", err)
	}
	metadataCacheMu.Lock()
	if len(metadataCache) >= metadataCacheLimit {
		for oldKey := range metadataCache {
			delete(metadataCache, oldKey)
			break
		}
	}
	metadataCache[key] = meta
	metadataCacheMu.Unlock()
	return meta, nil
}

func renderBodyText(address uint64, body *MethodBody) string {
	if body == nil {
		return ""
	}
	var text strings.Builder
	for _, instruction := range body.Instructions {
		line := instructionText(address+uint64(body.HeaderSize)+uint64(instruction.Offset), instruction)
		text.WriteString(line)
		text.WriteByte('\n')
	}
	return text.String()
}

func instructionText(address uint64, instruction Instruction) string {
	hex := formatInstructionBytes(instruction.Raw)
	mnemonic := instruction.Name
	if instruction.Operand != "" {
		mnemonic += " " + instruction.Operand
	}
	return fmt.Sprintf("0x%x  %-18s  %s", address, hex, mnemonic)
}

func formatInstructionBytes(raw []byte) string {
	var builder strings.Builder
	for index, b := range raw {
		if index > 0 {
			builder.WriteByte(' ')
		}
		fmt.Fprintf(&builder, "%02x", b)
	}
	return builder.String()
}

func disassembleBody(address uint64, body *MethodBody, diagnostics []core.Diagnostic) *core.Disassembly {
	if body == nil {
		return &core.Disassembly{Diagnostics: diagnostics}
	}
	result := &core.Disassembly{
		Instructions: len(body.Instructions),
		Diagnostics:  diagnostics,
	}
	var text strings.Builder
	lines := make([]core.DisassemblyLine, 0, len(body.Instructions))
	for _, instruction := range body.Instructions {
		instructionAddress := address + uint64(body.HeaderSize) + uint64(instruction.Offset)
		lineText := instructionText(instructionAddress, instruction)
		text.WriteString(lineText)
		text.WriteByte('\n')
		lines = append(lines, core.DisassemblyLine{
			Address: instructionAddress,
			Size:    instruction.Size,
			Bytes:   append([]byte(nil), instruction.Raw...),
			Text:    lineText,
		})
	}
	result.Text = text.String()
	result.Lines = lines
	return result
}

// DiscoverBoundaries reports IL methods from the PE loader's standard symbols
// and, when the symbol table has no IL entries, from function-start hints.
func (Parser) DiscoverBoundaries(reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	if hints.Context != nil {
		if err := hints.Context.Err(); err != nil {
			return core.BoundaryResult{}, err
		}
	}
	if image == nil {
		return core.BoundaryResult{}, nil
	}
	var funcs []core.FunctionBoundary
	var stats core.BoundaryStats
	seen := make(map[uint64]bool)
	for _, item := range image.Symbols {
		if item.Imported || item.Kind != symbol.SymbolFunction || item.Size == 0 || item.Source != symbol.SourceDotNetMeta {
			continue
		}
		funcs = append(funcs, core.FunctionBoundary{
			Address: item.Address,
			Size:    item.Size,
			Name:    item.Name,
			Source:  core.BoundarySymbol,
		})
		stats.Symbol++
		seen[item.Address] = true
	}
	// A metadata-less hint is only used when the symbol table carries no IL
	// symbols at all and the image has no synthetic .NET views. Mixed-mode
	// images can have native function hints that must not be decoded as IL.
	if len(funcs) == 0 && !hasManagedSections(image) {
		for _, start := range hints.FunctionStarts {
			if start == 0 || seen[start] {
				continue
			}
			size := hintedBoundarySize(reader, image, start)
			if size == 0 {
				continue
			}
			funcs = append(funcs, core.FunctionBoundary{
				Address: start,
				Size:    size,
				Name:    fmt.Sprintf("IL_0x%x", start),
				Source:  core.BoundaryFunctionStart,
			})
			stats.FunctionStart++
			seen[start] = true
		}
	}
	sort.Slice(funcs, func(i, j int) bool { return funcs[i].Address < funcs[j].Address })
	return core.BoundaryResult{Functions: funcs, Stats: stats}, nil
}

func hasManagedSections(image *core.Image) bool {
	if image == nil {
		return false
	}
	for index := range image.Sections {
		if image.Sections[index].Name == ".dotnet.meta" {
			return true
		}
	}
	return false
}

func hintedBoundarySize(reader *core.ByteReader, image *core.Image, address uint64) uint64 {
	if reader == nil || image == nil {
		return 0
	}
	section, ok := image.SectionAt(address)
	if !ok || section == nil || section.FileSize == 0 {
		return 0
	}
	delta := address - section.VirtualAddress
	if delta >= section.FileSize {
		return 0
	}
	length := min(section.FileSize-delta, uint64(12))
	data, err := reader.Bytes(section.FileOffset+delta, length)
	if err != nil {
		return 0
	}
	header, err := dotnetmeta.ParseBodyHeader(data)
	if err != nil {
		return 0
	}
	return header.TotalSize()
}

func (p Parser) DiscoverBoundariesWithContext(ctx context.Context, reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	hints.Context = ctx
	return p.DiscoverBoundaries(reader, hints, image)
}

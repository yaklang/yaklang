package reify

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
	"github.com/yaklang/yaklang/common/yak/reify/loader"
)

// ErrTraceUnmapped marks an address that is not inside a recovered machine
// instruction. A caller can distinguish it from an input or backend failure.
var ErrTraceUnmapped = errors.New("trace: address is not mapped to a machine instruction")

// TraceFunction identifies the function a traced address belongs to.
type TraceFunction struct {
	Name    string `json:"name"`
	Address uint64 `json:"address"`
	Size    uint64 `json:"size,omitempty"`
	Source  string `json:"source,omitempty"`
}

// TraceResult answers "what are the bytes behind this address or source line".
// For an address the result carries one instruction. For a source line it
// carries every instruction the line was rendered from, and Address, Size,
// Bytes describe the first of them.
type TraceResult struct {
	Address    uint64         `json:"address"`
	Size       uint32         `json:"size,omitempty"`
	FileOffset uint64         `json:"file_offset,omitempty"`
	Bytes      []byte         `json:"bytes,omitempty"`
	Section    *core.Section  `json:"section,omitempty"`
	Function   *TraceFunction `json:"function,omitempty"`
	// Text is the disassembly of the traced instruction.
	Text string `json:"text,omitempty"`
	// Line and SourceLine are set for a line trace.
	Line       int    `json:"line,omitempty"`
	SourceLine string `json:"source_line,omitempty"`
	// Instructions is the complete origin set. An address trace has one.
	Instructions []core.InstructionLocation `json:"instructions,omitempty"`
}

// TraceAddress resolves the machine instruction containing address and returns
// its bytes, file offset and section. The instruction is recovered by decoding
// the enclosing function from its entry, so a mid-instruction address resolves
// to the whole instruction instead of decoding a misaligned byte stream.
func TraceAddress(ctx context.Context, path string, address uint64) (*TraceResult, error) {
	artifact, err := loader.Default.OpenFileAs(ctx, path, core.FormatUnknown)
	if err != nil {
		return nil, err
	}
	defer func() { _ = artifact.Close() }()
	return TraceAddressInArtifact(ctx, artifact, address)
}

// TraceAddressInArtifact is TraceAddress on an already-open image. A caller
// that needs the image identity keeps one artifact instead of opening twice.
func TraceAddressInArtifact(ctx context.Context, artifact *core.Artifact, address uint64) (*TraceResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if artifact == nil || artifact.Image == nil {
		return nil, fmt.Errorf("trace: nil artifact or image")
	}
	section, ok := artifact.Image.SectionAt(address)
	if !ok {
		return nil, fmt.Errorf("%w: address 0x%x is not in a section", ErrTraceUnmapped, address)
	}
	boundaries, _, err := asm2lowir.DiscoverContext(ctx, artifact, asm2lowir.WithAll())
	if err != nil {
		return nil, err
	}
	index := -1
	for i := range boundaries {
		if address >= boundaries[i].Address && address-boundaries[i].Address < boundaries[i].Size {
			index = i
			break
		}
	}
	if index < 0 {
		return nil, fmt.Errorf("%w: address 0x%x is not in a recovered function", ErrTraceUnmapped, address)
	}
	parsed, err := asm2lowir.ParseBatch(ctx, artifact, boundaries, index, index+1, core.FunctionID(index+1), asm2lowir.WithAll())
	if err != nil {
		return nil, err
	}
	if parsed.IR == nil {
		return nil, fmt.Errorf("trace: function at 0x%x returned no LowIR", boundaries[index].Address)
	}
	boundary := boundaries[index]
	owner := TraceFunction{Name: boundary.Name, Address: boundary.Address, Size: boundary.Size, Source: string(boundary.Source)}
	if owner.Name == "" {
		owner.Name = fmt.Sprintf("sub_0x%x", owner.Address)
	}
	result := func(loc core.InstructionLocation, text string) *TraceResult {
		return &TraceResult{Address: loc.Address, Size: loc.Size, FileOffset: loc.FileOffset, Bytes: loc.Bytes,
			Text: text, Section: section, Function: &owner, Instructions: []core.InstructionLocation{loc}}
	}
	for _, function := range parsed.IR.Functions {
		for _, block := range function.Blocks {
			for _, instruction := range block.Instructions {
				if address < instruction.Address || address-instruction.Address >= uint64(instruction.Size) || len(instruction.Bytes) != int(instruction.Size) {
					continue
				}
				loc := core.LocationOf(instruction)
				return result(loc, disassembleInstructionText(ctx, artifact, loc)), nil
			}
		}
	}
	// A lifter may fold an instruction into its neighbour (e.g. x86 call/pop).
	// The machine instruction still exists. Decode from the same boundary as
	// disasm; never decode from a caller-supplied operand byte or invent an IR ID.
	if _, ok := artifact.Parser.(core.Disassembler); ok {
		dis, err := asm2lowir.DisassembleBatch(ctx, artifact, boundaries, index, index+1, asm2lowir.WithAll())
		if err != nil {
			return nil, err
		}
		for _, line := range dis.Lines {
			if address >= line.Address && address-line.Address < uint64(line.Size) && len(line.Bytes) == int(line.Size) {
				loc := core.InstructionLocation{Address: line.Address, Size: line.Size, FileOffset: line.FileOffset, Bytes: line.Bytes}
				return result(loc, line.Text), nil
			}
		}
	}
	return nil, fmt.Errorf("%w: no instruction contains 0x%x", ErrTraceUnmapped, address)
}

// disassembleInstructionText renders the traced bytes through the same
// disassembler the disasm command uses, so the text matches that view.
func disassembleInstructionText(ctx context.Context, artifact *core.Artifact, location core.InstructionLocation) string {
	if artifact == nil || artifact.Parser == nil || len(location.Bytes) == 0 {
		return ""
	}
	disassembler, ok := artifact.Parser.(core.Disassembler)
	if !ok {
		return ""
	}
	reader, err := core.NewByteReader("instruction", bytes.NewReader(location.Bytes), int64(len(location.Bytes)))
	if err != nil {
		return ""
	}
	decoded, err := disassembler.Disassemble(ctx, core.ParseRequest{Target: artifact.Target, Address: location.Address, Reader: reader})
	if err != nil || decoded == nil {
		return ""
	}
	lines := core.SplitTextLines(decoded.Text)
	if len(lines) == 0 {
		return ""
	}
	return lines[0]
}

// TraceLine resolves the LowIR instructions a rendered source line came from.
// It renders the source for the named function with the same pipeline the CLI
// uses, so line numbers match `source` output.
func TraceLine(ctx context.Context, path, function string, line int) (*TraceResult, error) {
	if line <= 0 {
		return nil, fmt.Errorf("trace: line must be positive")
	}
	if function == "" {
		return nil, fmt.Errorf("trace: function is required")
	}
	result, err := Lift(ctx, path, WithMode(ModeSource), WithFunction(function))
	if err != nil {
		return nil, err
	}
	defer func() { _ = result.Close() }()
	if line > len(result.SourceMap) {
		return nil, fmt.Errorf("trace: line %d is outside the %d rendered lines", line, len(result.SourceMap))
	}
	mapped := result.SourceMap[line-1]
	if len(mapped.Instructions) == 0 {
		return nil, fmt.Errorf("trace: line %d has no instruction mapping", line)
	}
	trace := &TraceResult{
		Line:         line,
		SourceLine:   mapped.Text,
		Instructions: mapped.Instructions,
		Address:      mapped.Instructions[0].Address,
		Size:         mapped.Instructions[0].Size,
		FileOffset:   mapped.Instructions[0].FileOffset,
		Bytes:        mapped.Instructions[0].Bytes,
	}
	if result.Artifact != nil && result.Artifact.Image != nil {
		trace.Section, _ = result.Artifact.Image.SectionAt(trace.Address)
	}
	if len(result.IR.Functions) > 0 {
		fn := result.IR.Functions[0]
		trace.Function = &TraceFunction{Name: fn.Name, Address: fn.Address, Size: fn.Size}
	}
	return trace, nil
}

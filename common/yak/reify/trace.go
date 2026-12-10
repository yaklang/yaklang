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
	if artifact == nil {
		return nil, fmt.Errorf("trace: nil artifact")
	}
	section, ok := artifact.Image.SectionAt(address)
	if !ok {
		return nil, fmt.Errorf("%w: address 0x%x is not in a section", ErrTraceUnmapped, address)
	}
	boundaries, _, err := asm2lowir.Discover(artifact, asm2lowir.WithAll())
	if err != nil {
		return nil, err
	}
	index := -1
	for i := range boundaries {
		if address >= boundaries[i].Address && address < boundaries[i].Address+boundaries[i].Size {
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
	for _, function := range parsed.IR.Functions {
		for _, block := range function.Blocks {
			for _, instruction := range block.Instructions {
				if instruction.Size == 0 {
					continue
				}
				if address < instruction.Address || address >= instruction.Address+uint64(instruction.Size) {
					continue
				}
				location := core.LocationOf(instruction)
				result := &TraceResult{
					Address:      location.Address,
					Size:         location.Size,
					FileOffset:   location.FileOffset,
					Bytes:        location.Bytes,
					Text:         disassembleInstructionText(ctx, artifact, location),
					Section:      section,
					Function:     &TraceFunction{Name: function.Name, Address: function.Address, Size: function.Size, Source: string(function.Boundary)},
					Instructions: []core.InstructionLocation{location},
				}
				if result.Function.Address == 0 {
					result.Function.Address = boundaries[index].Address
					result.Function.Size = boundaries[index].Size
				}
				if result.Function.Name == "" {
					result.Function.Name = boundaries[index].Name
				}
				return result, nil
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

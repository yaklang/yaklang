package reify

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
	"github.com/yaklang/yaklang/common/yak/reify/core/xref"
)

// DefaultFunctionStringMax bounds one string a function query decodes. A data
// table that has no NUL byte within this window is not a string.
const DefaultFunctionStringMax = 80

// FunctionString is one string an instruction of a function references through
// a RIP-relative or absolute operand. Address is the instruction, not the
// string, so a caller can join the entry back to the disassembly line.
type FunctionString struct {
	Address     uint64        `json:"address"`
	Target      uint64        `json:"target"`
	Value       string        `json:"value"`
	Kind        core.XrefKind `json:"kind"`
	Section     string        `json:"section,omitempty"`
	Instruction string        `json:"instruction,omitempty"`
}

// FunctionStringsOptions selects the function and the decoding bounds.
// Distinct collapses references that decode to the same value and keeps the
// first one in address order.
type FunctionStringsOptions struct {
	Function  string
	MaxLength uint64
	Distinct  bool
}

// FunctionStrings opens path and lists the strings one function references.
func FunctionStrings(ctx context.Context, path string, options FunctionStringsOptions, reifyOptions ...Option) ([]FunctionString, error) {
	artifact, _, err := Inspect(ctx, path, reifyOptions...)
	if err != nil {
		return nil, err
	}
	defer artifact.Close()
	return FunctionStringsFromArtifact(ctx, artifact, options)
}

// FunctionStringsFromArtifact lists the strings one function references. The
// function is selected by symbol name, by sub_0xADDR or by a bare address. The
// same reference scan that maps xrefs is used, restricted to the function's
// decoded range, so a string in another function never leaks in.
func FunctionStringsFromArtifact(ctx context.Context, artifact *core.Artifact, options FunctionStringsOptions) ([]FunctionString, error) {
	if artifact == nil || artifact.Image == nil {
		return nil, fmt.Errorf("function strings: nil artifact")
	}
	boundaries, _, err := asm2lowir.DiscoverContext(ctx, artifact, asm2lowir.WithAll())
	if err != nil {
		return nil, fmt.Errorf("function strings: %w", err)
	}
	sort.SliceStable(boundaries, func(i, j int) bool { return boundaries[i].Address < boundaries[j].Address })
	index, err := functionBoundaryIndex(artifact, boundaries, options.Function)
	if err != nil {
		return nil, err
	}
	end := functionBoundaryEnd(artifact, boundaries, index)
	if end <= boundaries[index].Address {
		return nil, fmt.Errorf("function strings: function %q has no decoded range", options.Function)
	}
	max := options.MaxLength
	if max == 0 {
		max = DefaultFunctionStringMax
	}
	scan, err := xref.Scan(ctx, artifact, xref.Options{
		Ranges:  []xref.AddressRange{{Start: boundaries[index].Address, End: end, Name: boundaries[index].Name}},
		MaxRefs: -1,
	})
	if err != nil {
		return nil, fmt.Errorf("function strings: %w", err)
	}
	result := make([]FunctionString, 0, len(scan.Refs))
	seen := make(map[string]bool)
	for _, ref := range scan.Refs {
		switch ref.Kind {
		case core.XrefRIPRead, core.XrefRIPWrite, core.XrefRIPAddress:
		default:
			continue
		}
		value, ok := artifact.StringAt(ref.To, max)
		if !ok || value == "" {
			continue
		}
		if options.Distinct {
			if seen[value] {
				continue
			}
			seen[value] = true
		}
		section := ""
		if entry, ok := artifact.Image.SectionAt(ref.To); ok {
			section = entry.Name
		}
		result = append(result, FunctionString{
			Address: ref.From, Target: ref.To, Value: value, Kind: ref.Kind,
			Section: section, Instruction: ref.Instruction,
		})
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].Address < result[j].Address })
	return result, nil
}

// functionBoundaryIndex selects one recovered function. A name that is not a
// function is an error, not an empty list: a typo must not look like a function
// without strings.
func functionBoundaryIndex(artifact *core.Artifact, boundaries []core.FunctionBoundary, function string) (int, error) {
	name := strings.TrimSpace(function)
	if name == "" {
		return 0, fmt.Errorf("function strings: function is empty")
	}
	raw := strings.TrimPrefix(strings.TrimPrefix(name, "@"), "sub_")
	if address, err := strconv.ParseUint(raw, 0, 64); err == nil && address != 0 {
		for index := range boundaries {
			if boundaries[index].Address == address {
				return index, nil
			}
		}
		return 0, fmt.Errorf("function strings: function %q not found", name)
	}
	for index := range boundaries {
		if boundaries[index].Name == name {
			return index, nil
		}
	}
	if artifact.Image != nil {
		if entry, ok := artifact.Image.SymbolByName(name); ok && entry.Address != 0 {
			for index := range boundaries {
				if boundaries[index].Address == entry.Address {
					return index, nil
				}
			}
		}
	}
	return 0, fmt.Errorf("function strings: function %q not found", name)
}

// functionBoundaryEnd extends a hint boundary with no size to the next function
// or the end of its section, the same range the disassembly renders.
func functionBoundaryEnd(artifact *core.Artifact, boundaries []core.FunctionBoundary, index int) uint64 {
	boundary := boundaries[index]
	if boundary.Size > 0 {
		return boundary.Address + boundary.Size
	}
	end := uint64(0)
	for next := range boundaries {
		address := boundaries[next].Address
		if address > boundary.Address && (end == 0 || address < end) {
			end = address
		}
	}
	if section, ok := artifact.Image.SectionAt(boundary.Address); ok {
		sectionEnd := section.VirtualAddress + section.FileSize
		if end == 0 || sectionEnd < end {
			end = sectionEnd
		}
	}
	if end == 0 && artifact.Hints != nil {
		for _, region := range artifact.Hints.ExecSections {
			regionEnd := region.Address + region.Size
			if boundary.Address >= region.Address && boundary.Address < regionEnd && regionEnd > end {
				end = regionEnd
			}
		}
	}
	return end
}

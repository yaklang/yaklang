// Package xref finds direct references to an address in the executable
// sections of one image. Decoding stays in the architecture parser; this
// package only selects the scan regions, hands each region to the parser's
// optional XrefScanner, and attributes a hit to the recovered function.
//
// The scan is deliberately a decoding pass, not an SSA pass: a caller can ask
// "who references this string" on a 20 MB stripped binary without building a
// program for every function.
package xref

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
)

// Confidence values are stable strings. A decoding hit is exact when the
// instruction carries the address and heuristic when the value only looks like
// an address (an immediate constant, a data reference).
const (
	ConfidenceExact      = "exact"
	ConfidenceHeuristic  = "heuristic"
	DefaultMaxRefsPerRun = 100000
)

// Ref is one direct reference to a requested target.
type Ref struct {
	From           uint64              `json:"from"`
	To             uint64              `json:"to"`
	Kind           core.XrefKind       `json:"kind"`
	Instruction    string              `json:"instruction,omitempty"`
	Size           int                 `json:"size,omitempty"`
	FuncAddress    uint64              `json:"function_address,omitempty"`
	FuncName       string              `json:"function_name,omitempty"`
	BoundarySource core.BoundarySource `json:"boundary_source,omitempty"`
	Confidence     string              `json:"confidence"`
}

// Stats records the scan shape.
type Stats struct {
	ScannedSections int    `json:"scanned_sections"`
	ScannedBytes    uint64 `json:"scanned_bytes"`
	Boundaries      int    `json:"boundaries"`
	Xrefs           int    `json:"xrefs"`
	ElapsedMS       int64  `json:"elapsed_ms,omitempty"`
}

// Result is one scan. Refs are sorted by From address.
type Result struct {
	Refs        []Ref                   `json:"refs"`
	Boundaries  []core.FunctionBoundary `json:"-"`
	Diagnostics []core.Diagnostic       `json:"diagnostics,omitempty"`
	Stats       Stats                   `json:"stats"`
}

// Options controls Scan.
type Options struct {
	// Targets are exact image addresses to report. An empty list reports every
	// decoded reference, which a caller should bound with MaxRefs.
	Targets []uint64
	// MaxRefs caps the collected references. Zero uses DefaultMaxRefsPerRun.
	MaxRefs int
	// Discover controls function attribution. A caller that only needs the
	// referring address can disable the boundary pass.
	Discover bool
}

// Scan finds direct references to the requested addresses.
func Scan(ctx context.Context, artifact *core.Artifact, options Options) (*Result, error) {
	if artifact == nil {
		return nil, fmt.Errorf("xref: nil artifact")
	}
	if artifact.Parser == nil {
		return nil, fmt.Errorf("%w: %s", core.ErrNoParser, artifact.Target.Architecture)
	}
	scanner, ok := artifact.Parser.(core.XrefScanner)
	if !ok {
		return nil, fmt.Errorf("xref: parser %s cannot scan references", artifact.Parser.Name())
	}
	if err := artifact.Parser.Check(artifact.Target); err != nil {
		return nil, fmt.Errorf("parser %s: %w", artifact.Parser.Name(), err)
	}
	started := time.Now()
	targets := make(map[uint64]bool, len(options.Targets))
	for _, target := range options.Targets {
		if target != 0 {
			targets[target] = true
		}
	}
	maxRefs := options.MaxRefs
	if maxRefs <= 0 {
		maxRefs = DefaultMaxRefsPerRun
	}

	var boundaries []core.FunctionBoundary
	if options.Discover {
		discovered, _, err := asm2lowir.Discover(artifact, asm2lowir.WithAll())
		if err == nil {
			boundaries = discovered
		}
	}

	result := &Result{Refs: make([]Ref, 0), Boundaries: boundaries}
	seen := make(map[[2]uint64]bool)
	for _, region := range artifact.Hints.ExecSections {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if region.Size == 0 {
			continue
		}
		reader, err := artifact.RegionReader(region)
		if err != nil {
			result.Diagnostics = append(result.Diagnostics, core.Diagnostic{
				Code:    "xref-region",
				Message: fmt.Sprintf("cannot read executable region 0x%x: %v", region.Address, err),
			})
			continue
		}
		result.Stats.ScannedSections++
		result.Stats.ScannedBytes += region.Size
		refs, err := scanRegionSafely(ctx, scanner, core.XrefRequest{
			Target:  artifact.Target,
			Address: region.Address,
			Reader:  reader,
		})
		if err != nil {
			result.Diagnostics = append(result.Diagnostics, core.Diagnostic{
				Code:    "xref-scan",
				Message: fmt.Sprintf("region 0x%x: %v", region.Address, err),
			})
			continue
		}
		for _, ref := range refs {
			key := [2]uint64{ref.From, ref.To}
			if seen[key] {
				continue
			}
			if len(targets) > 0 && !targets[ref.To] {
				continue
			}
			if len(targets) == 0 {
				// An unfiltered scan is useful for a small section only; keep
				// addresses that a section maps.
				if !mapped(artifact, ref.To) {
					continue
				}
			}
			entry := Ref{
				From:        ref.From,
				To:          ref.To,
				Kind:        ref.Kind,
				Instruction: ref.Instruction,
				Size:        ref.Size,
				Confidence:  confidenceFor(ref.Kind),
			}
			if boundary, ok := boundaryAt(boundaries, ref.From); ok {
				entry.FuncAddress = boundary.Address
				entry.FuncName = boundary.Name
				entry.BoundarySource = boundary.Source
				if entry.FuncName == "" {
					entry.FuncName = fmt.Sprintf("sub_0x%x", boundary.Address)
				}
			}
			result.Refs = append(result.Refs, entry)
			seen[key] = true
			if len(result.Refs) >= maxRefs {
				result.Diagnostics = append(result.Diagnostics, core.Diagnostic{
					Code:    "xref-limit",
					Message: fmt.Sprintf("stopped after %d references", maxRefs),
				})
				break
			}
		}
		if len(result.Refs) >= maxRefs {
			break
		}
	}
	sort.Slice(result.Refs, func(i, j int) bool {
		if result.Refs[i].From != result.Refs[j].From {
			return result.Refs[i].From < result.Refs[j].From
		}
		return result.Refs[i].To < result.Refs[j].To
	})
	result.Stats.Boundaries = len(boundaries)
	result.Stats.Xrefs = len(result.Refs)
	result.Stats.ElapsedMS = time.Since(started).Milliseconds()
	return result, nil
}

func scanRegionSafely(ctx context.Context, scanner core.XrefScanner, request core.XrefRequest) (refs []core.Xref, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			refs = nil
			err = fmt.Errorf("scanner panicked: %v", recovered)
		}
	}()
	return scanner.ScanXrefs(ctx, request)
}

func confidenceFor(kind core.XrefKind) string {
	switch kind {
	case core.XrefCall, core.XrefJump:
		return ConfidenceExact
	default:
		return ConfidenceHeuristic
	}
}

func mapped(artifact *core.Artifact, address uint64) bool {
	if artifact == nil || artifact.Image == nil {
		return false
	}
	_, ok := artifact.Image.SectionAt(address)
	return ok
}

// boundaryAt returns the recovered function that contains address. Boundaries
// come sorted by address. A zero size ends at the next boundary.
func boundaryAt(boundaries []core.FunctionBoundary, address uint64) (core.FunctionBoundary, bool) {
	if len(boundaries) == 0 {
		return core.FunctionBoundary{}, false
	}
	index := sort.Search(len(boundaries), func(i int) bool { return boundaries[i].Address > address })
	if index == 0 {
		return core.FunctionBoundary{}, false
	}
	boundary := boundaries[index-1]
	end := boundary.Address + boundary.Size
	if boundary.Size == 0 {
		if index < len(boundaries) {
			end = boundaries[index].Address
		} else {
			return boundary, true
		}
	}
	if address < end {
		return boundary, true
	}
	return core.FunctionBoundary{}, false
}

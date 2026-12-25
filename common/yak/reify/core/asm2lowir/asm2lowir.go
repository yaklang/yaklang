// Package asm2lowir orchestrates the first representation layer: it asks an
// architecture parser to decode machine code into LowIR, resolves function
// boundaries from loader hints and symbols, and gives call targets their names.
package asm2lowir

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// Result is one asm-to-LowIR conversion.
type Result struct {
	IR            *core.LowIR
	Assembly      string
	Diagnostics   []core.Diagnostic
	Incomplete    []core.IncompleteFunction
	Boundaries    []core.FunctionBoundary
	BoundaryStats core.BoundaryStats
}

// Config controls Parse.
type Config struct {
	Region       *core.Region
	Section      string
	Function     string
	All          bool
	Exact        bool
	WithAssembly bool
	Syntax       core.AsmSyntax
	// StrictBoundary keeps a hint boundary's discovered size instead of
	// extending it to the next trusted boundary or executable section end.
	StrictBoundary bool
	// MaxFunctions bounds the boundaries a whole-image decode considers. A
	// bounded decode keeps the lowest addresses and reports the rest as
	// truncated. Zero is unlimited.
	MaxFunctions int
	// MaxBytes bounds the total declared code bytes of a whole-image decode.
	// Zero is unlimited.
	MaxBytes uint64
	// RawIndirectJumps preserves indirect jumps in LowIR without rewriting
	// resolved jump tables into branch chains.
	RawIndirectJumps bool
	// SkipInstructionBytes omits attaching raw instruction bytes when source
	// mapping is disabled.
	SkipInstructionBytes bool
	// Budgeted disables the slow whole-image direct-call refinement pass when
	// callers (such as xref) only need symbol/EH-frame/entry function starts.
	Budgeted bool
	// Context cancels boundary discovery between functions and during the
	// tail scan, so a signal does not wait for a whole-image walk.
	Context context.Context
	// fullBoundaries keeps the complete boundary list before the decode budget
	// samples it. Cold-fragment splitting uses it to find neighboring starts.
	fullBoundaries []core.FunctionBoundary
	noTruncate     bool
}

// Option customizes Parse.
type Option func(*Config)

// WithBudgetedDiscovery skips full direct-call boundary refinement during Discover.
func WithBudgetedDiscovery() Option { return func(config *Config) { config.Budgeted = true } }

// WithRegion decodes one address range.
func WithRegion(region core.Region) Option { return func(config *Config) { config.Region = &region } }

// WithSection decodes one named executable section.
func WithSection(name string) Option { return func(config *Config) { config.Section = name } }

// WithFunction decodes one recovered function by symbol name.
func WithFunction(name string) Option { return func(config *Config) { config.Function = name } }

// WithAll decodes every executable section.
func WithAll() Option { return func(config *Config) { config.All = true } }

// WithExact decodes one region as exactly one function.
func WithExact() Option { return func(config *Config) { config.Exact = true } }

// WithStrictBoundary keeps a heuristic boundary size. The default extends a
// hint boundary to the next trusted start so a tail-scan hit does not cut a
// function short.
func WithStrictBoundary() Option {
	return func(config *Config) { config.StrictBoundary = true }
}

// WithAssembly collects decoded assembly text in the same pass.
func WithAssembly() Option { return func(config *Config) { config.WithAssembly = true } }

// WithScanBudget bounds a whole-image decode by function count and code bytes.
// A bounded decode samples function starts across the image and marks the rest
// truncated.
func WithScanBudget(maxFunctions int, maxBytes uint64) Option {
	return func(config *Config) {
		config.MaxFunctions = maxFunctions
		config.MaxBytes = maxBytes
	}
}

// WithContext cancels a long discovery walk. Discover has no context argument
// of its own, so command-line paths pass theirs here.
func WithContext(ctx context.Context) Option {
	return func(config *Config) { config.Context = ctx }
}

// WithAsmSyntax selects the assembly dialect.
func WithAsmSyntax(syntax core.AsmSyntax) Option {
	return func(config *Config) { config.Syntax = syntax }
}

// WithRawIndirectJumps keeps indirect switch jumps as raw LowIR OpJump
// instructions so jump-table recovery passes can inspect them directly.
func WithRawIndirectJumps() Option {
	return func(config *Config) { config.RawIndirectJumps = true }
}

// WithSkipInstructionBytes skips reading raw machine bytes for each
// instruction when source mapping is not requested.
func WithSkipInstructionBytes() Option {
	return func(config *Config) { config.SkipInstructionBytes = true }
}

func settings(options []Option) Config {
	var result Config
	for _, option := range options {
		option(&result)
	}
	return result
}

// Discover resolves function boundaries and stats without decoding instructions.
func Discover(artifact *core.Artifact, options ...Option) ([]core.FunctionBoundary, core.BoundaryStats, error) {
	if artifact == nil {
		return nil, core.BoundaryStats{}, fmt.Errorf("asm2lowir: nil artifact")
	}
	cfg := settings(options)
	return discover(cfg.Context, artifact, cfg)
}

// DiscoverContext resolves function boundaries and stops promptly when ctx is
// canceled.
func DiscoverContext(ctx context.Context, artifact *core.Artifact, options ...Option) ([]core.FunctionBoundary, core.BoundaryStats, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if artifact == nil {
		return nil, core.BoundaryStats{}, fmt.Errorf("asm2lowir: nil artifact")
	}
	cfg := settings(options)
	if ctx != nil {
		cfg.Context = ctx
	}
	return discover(cfg.Context, artifact, cfg)
}

// Parse decodes machine code into LowIR. Core only defines data; the parser
// call, boundary discovery and symbol naming live here.
func Parse(ctx context.Context, artifact *core.Artifact, options ...Option) (*Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if artifact == nil {
		return nil, fmt.Errorf("asm2lowir: nil artifact")
	}
	if artifact.Parser == nil {
		return nil, fmt.Errorf("%w: %s", core.ErrNoParser, artifact.Target.Architecture)
	}
	if err := artifact.Parser.Check(artifact.Target); err != nil {
		return nil, fmt.Errorf("parser %s: %w", artifact.Parser.Name(), err)
	}
	config := settings(options)
	if ctx != nil {
		config.Context = ctx
	}
	var boundaries []core.FunctionBoundary
	var stats core.BoundaryStats
	var err error
	if config.All {
		fullConfig := config
		fullConfig.noTruncate = true
		fullBoundaries, fullStats, discoverErr := discover(config.Context, artifact, fullConfig)
		if discoverErr != nil {
			return nil, discoverErr
		}
		var truncated int
		boundaries, truncated = truncateBoundaries(fullBoundaries, config.MaxFunctions, config.MaxBytes)
		stats = fullStats
		stats.Truncated += truncated
		config.fullBoundaries = fullBoundaries
		if len(boundaries) == 0 {
			return nil, fmt.Errorf("asm2lowir: no function boundaries")
		}
		err = nil
	} else {
		boundaries, stats, err = discover(config.Context, artifact, config)
		if err != nil {
			return nil, err
		}
		config.fullBoundaries = boundaries
		if len(boundaries) == 0 {
			return nil, fmt.Errorf("asm2lowir: no function boundaries")
		}
	}

	result, err := parseRange(ctx, artifact, config, boundaries, 0, len(boundaries), 1, stats, true)
	if err != nil {
		return nil, err
	}
	if len(result.IR.Functions) == 0 {
		return nil, fmt.Errorf("no instructions recovered from function boundaries")
	}
	if len(boundaries) > 1 {
		result.Diagnostics = filterCrossFunctionDiagnostics(result.Diagnostics)
	}
	return result, nil
}

// ParseBatch decodes boundaries[start:end] into LowIR while using the full
// boundaries slice to compute function end ranges cleanly.
func ParseBatch(ctx context.Context, artifact *core.Artifact, boundaries []core.FunctionBoundary, start, end int, nextID core.FunctionID, options ...Option) (*Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if artifact == nil {
		return nil, fmt.Errorf("asm2lowir: nil artifact")
	}
	if artifact.Parser == nil {
		return nil, fmt.Errorf("%w: %s", core.ErrNoParser, artifact.Target.Architecture)
	}
	if err := artifact.Parser.Check(artifact.Target); err != nil {
		return nil, fmt.Errorf("parser %s: %w", artifact.Parser.Name(), err)
	}
	if start < 0 {
		start = 0
	}
	if end > len(boundaries) {
		end = len(boundaries)
	}
	config := settings(options)
	config.fullBoundaries = boundaries
	result, err := parseRange(ctx, artifact, config, boundaries, start, end, nextID, core.BoundaryStats{}, false)
	if err != nil {
		return nil, err
	}
	if len(boundaries) > 1 {
		result.Diagnostics = filterCrossFunctionDiagnostics(result.Diagnostics)
	}
	return result, nil
}

func parseRange(ctx context.Context, artifact *core.Artifact, config Config, boundaries []core.FunctionBoundary, start, end int, nextID core.FunctionID, stats core.BoundaryStats, includeLanguageNotes bool) (*Result, error) {
	result := &Result{Boundaries: boundaries[start:end], BoundaryStats: stats}
	if stats.Truncated > 0 {
		result.Diagnostics = append(result.Diagnostics, core.Diagnostic{
			Code: "function-budget",
			Message: fmt.Sprintf("scan budget kept %d function starts and skipped %d; the decoded program is partial",
				len(boundaries), stats.Truncated),
		})
	}
	if includeLanguageNotes && artifact.Language != nil {
		for _, note := range artifact.Language.Notes {
			result.Diagnostics = append(result.Diagnostics, core.Diagnostic{Code: "language-limit", Message: note})
		}
	}
	result.IR = &core.LowIR{Target: artifact.Target}
	noReturnTargets := artifactNoReturnTargets(artifact)
	ehIdx := buildArtifactEHIndex(artifact)
	var assembly strings.Builder
	for index := start; index < end; index++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		boundary := boundaries[index]
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if boundary.Extended {
			result.Diagnostics = append(result.Diagnostics, boundaryExtensionDiagnostic(boundary))
		}
		if boundary.Synthesized {
			result.Diagnostics = append(result.Diagnostics, core.Diagnostic{
				Code: "boundary-synthesized",
				Message: fmt.Sprintf("0x%x was not a recovered function start; decoded from the address with a heuristic %d-byte extent",
					boundary.Address, boundary.Size),
			})
		}
		size := boundaryRange(artifact, boundaries, index)
		if size == 0 {
			result.Diagnostics = append(result.Diagnostics, core.Diagnostic{
				Code:    "empty-function",
				Message: fmt.Sprintf("function at 0x%x has no file-backed bytes", boundary.Address),
			})
			continue
		}
		region, err := boundaryRegion(artifact, config.Region, boundary.Address, size)
		if err != nil {
			result.Diagnostics = append(result.Diagnostics, core.Diagnostic{
				Code:    "boundary-region",
				Message: fmt.Sprintf("%s at 0x%x: %v", boundary.Name, boundary.Address, err),
			})
			continue
		}
		var reader *core.ByteReader
		var parsed *core.ParseResult
		ehRegions, ehDiag := resolveFunctionExceptions(artifact, ehIdx, boundary.Address)
		if ehDiag != nil {
			result.Diagnostics = append(result.Diagnostics, *ehDiag)
		}
		var extraHotEntries []uint64
		var extraColdTargets []uint64
		for _, er := range ehRegions {
			if er.LandingPad == 0 {
				continue
			}
			if er.LandingPad >= region.Address && er.LandingPad < region.Address+region.Size {
				extraHotEntries = append(extraHotEntries, er.LandingPad)
			} else {
				extraColdTargets = append(extraColdTargets, er.LandingPad)
			}
		}
		for attempt := 0; ; attempt++ {
			reader, err = artifact.RegionReader(region)
			if err != nil {
				return nil, err
			}
			parsed, err = parseFunctionSafely(ctx, artifact.Parser, core.ParseRequest{
				Target:            targetForBoundary(artifact.Target, boundary),
				Address:           region.Address,
				Reader:            reader,
				Syntax:            config.Syntax,
				WithAssembly:      config.WithAssembly,
				Relocations:       regionRelocations(artifact, region),
				LookupRelocations: artifactRelocationLookup(artifact),
				ReadMemory:        artifactMemoryReader(artifact),
				RawIndirectJumps:  config.RawIndirectJumps,
				ExtraEntries:      extraHotEntries,
				NoReturnTargets:   noReturnTargets,
			})
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if err != nil || parsed == nil {
				break
			}
			// Merge cross-section cold branches (e.g. .text.unlikely / fn.cold)
			// and off-region LSDA landing pads into the function CFG.
			var needsReparse bool
			parsed, extraHotEntries, ehRegions, needsReparse = mergeColdFragments(
				ctx, artifact, config, boundaries, boundary, region, parsed, noReturnTargets, extraHotEntries, extraColdTargets, ehIdx, ehRegions,
			)
			if needsReparse && attempt < 2 {
				continue
			}
			if config.Function == "" || config.StrictBoundary || attempt >= 2 {
				break
			}
			// A decoded body can end at a branch whose target sits past the
			// declared extent. That is a silent prefix, not a complete body.
			target, ok := outwardBranchTarget(parsed.Diagnostics, boundary.Address+size)
			if !ok || target <= boundary.Address+size || target-boundary.Address > maxSelectedFunctionBytes {
				break
			}
			if isTrustedBoundaryStart(artifact, boundaries, target) {
				// A tail call to another recovered function is not part of
				// this body.
				break
			}
			newSize := target + 16 - boundary.Address
			if newSize <= size || newSize > maxSelectedFunctionBytes {
				break
			}
			result.Diagnostics = append(result.Diagnostics, core.Diagnostic{
				Code: "boundary-extent-repaired",
				Message: fmt.Sprintf("0x%x ends at 0x%x but branches to 0x%x; extended the extent from %d to %d bytes",
					boundary.Address, boundary.Address+size, target, size, newSize),
			})
			boundaries[index].OriginalSize = size
			boundaries[index].Size = newSize
			boundaries[index].Extended = true
			size = newSize
			region, err = boundaryRegion(artifact, config.Region, boundary.Address, size)
			if err != nil {
				break
			}
		}
		if err != nil {
			// One undecodable function must not discard the whole image. Real
			// binaries interleave literal pools, jump tables and padding with
			// code, and a boundary can land on data.
			code := "function-parse-error"
			if guessedBoundary(boundary.Source) {
				code = "data-in-code"
			}
			result.Diagnostics = append(result.Diagnostics, core.Diagnostic{
				Code:    code,
				Message: fmt.Sprintf("function at 0x%x (%s, size=%d) could not be decoded: %v", boundary.Address, boundary.Source, size, err),
			})
			result.Incomplete = append(result.Incomplete, core.IncompleteFunction{Address: boundary.Address, Name: boundary.Name, Error: err.Error()})
			continue
		}
		if parsed == nil || parsed.IR == nil {
			result.Diagnostics = append(result.Diagnostics, core.Diagnostic{
				Code:    "function-empty",
				Message: fmt.Sprintf("parser %s returned no LowIR for 0x%x", artifact.Parser.Name(), boundary.Address),
			})
			result.Incomplete = append(result.Incomplete, core.IncompleteFunction{Address: boundary.Address, Name: boundary.Name, Error: "parser returned no LowIR"})
			continue
		}
		if facts := languageFacts(artifact, boundary, parsed.IR); facts != nil {
			for functionIndex := range parsed.IR.Functions {
				parsed.IR.Functions[functionIndex].Facts = facts
			}
		}
		for functionIndex := range parsed.IR.Functions {
			function := &parsed.IR.Functions[functionIndex]
			function.ID = nextID
			nextID++
			function.Address = boundary.Address
			function.Size = size
			function.Boundary = boundary.Source
			if boundary.Name != "" {
				function.Name = boundary.Name
			}
			if functionIndex == 0 && len(ehRegions) > 0 {
				function.Exceptions = ehRegions
			}
			if missDiag := diagnoseMissingExceptionTable(artifact, function); missDiag != nil {
				result.Diagnostics = append(result.Diagnostics, *missDiag)
			}
		}
		for functionIndex := range parsed.IR.Functions {
			annotateInstructionSource(&parsed.IR.Functions[functionIndex], reader, region, config.SkipInstructionBytes)
		}
		if result.IR.Frame.StackPointer == "" {
			// Without the facts a pass cannot name the stack and frame registers,
			// cannot find the stack guard, and cannot bind the argument and return
			// registers. They are the parser's, not a per-function result.
			result.IR.Frame = parsed.IR.Frame
			result.IR.Registers = parsed.IR.Registers
			result.IR.Canary = parsed.IR.Canary
		}
		result.IR.Functions = append(result.IR.Functions, parsed.IR.Functions...)
		assembly.WriteString(parsed.Assembly)
		classifyBoundaryDiagnostics(boundary, parsed.Diagnostics)
		result.Diagnostics = append(result.Diagnostics, annotateBranchOwners(parsed.Diagnostics, boundaries)...)
	}
	result.Assembly = assembly.String()
	// The global pointer base is a symbol address, and only the artifact knows it.
	if name := result.IR.Registers.GlobalPointerSymbol; name != "" && artifact.Image != nil {
		if symbol, ok := artifact.Image.SymbolByName(name); ok {
			result.IR.Registers.GlobalPointerAddress = symbol.Address
		} else if name == ".TOC." {
			if toc, ok := fallbackPPCTOCAddress(artifact); ok {
				result.IR.Registers.GlobalPointerAddress = toc
			}
		}
	}
	annotateSymbols(artifact, result.IR)
	fillFunctionNames(result.IR)
	return result, nil
}

// fallbackPPCTOCAddress recovers the PPC64 TOC base on stripped binaries where
// the `.TOC.` symbol has been removed. Both ELFv1 and ELFv2 anchor `.TOC.` at
// `.got` + 0x8000 (or `.toc` + 0x8000); `.opd` word +8 is only a fallback when
// neither `.got` nor `.toc` is present.
func fallbackPPCTOCAddress(artifact *core.Artifact) (uint64, bool) {
	if artifact == nil || artifact.Image == nil {
		return 0, false
	}
	for _, wanted := range []string{".got", ".toc"} {
		for _, sec := range artifact.Image.Sections {
			if sec.Name == wanted && sec.VirtualAddress != 0 {
				return sec.VirtualAddress + 0x8000, true
			}
		}
	}
	var order binary.ByteOrder = binary.LittleEndian
	if artifact.Target.ByteOrder == core.BigEndian {
		order = binary.BigEndian
	}
	for _, sec := range artifact.Image.Sections {
		if sec.Name != ".opd" || sec.VirtualAddress == 0 || (sec.MemorySize < 16 && sec.FileSize < 16) {
			continue
		}
		tocSlot := sec.VirtualAddress + 8
		for _, rel := range artifact.Image.RelocationsInRange(tocSlot, tocSlot+8) {
			if rel.Address == tocSlot && rel.Value != 0 {
				return rel.Value, true
			}
		}
		if artifact.Reader != nil {
			if reg, err := artifact.RegionAt(tocSlot, 8); err == nil {
				if raw, err := artifact.Reader.Bytes(reg.Offset, 8); err == nil && len(raw) == 8 {
					if v := order.Uint64(raw); v != 0 {
						return v, true
					}
				}
			}
		}
	}
	return 0, false
}

// outwardBranchTarget returns the farthest branch target that a decode
// reported as falling outside its region. The parser keeps the diagnostic even
// though it cannot materialize the block, so this is the reliable signal that
// the declared extent is a prefix.
func outwardBranchTarget(diagnostics []core.Diagnostic, end uint64) (uint64, bool) {
	var target uint64
	found := false
	for _, diagnostic := range diagnostics {
		if diagnostic.Code != "block-falls-off-region" && diagnostic.Code != "branch-target-outside" {
			continue
		}
		for _, match := range branchTargetAddress.FindAllStringSubmatch(diagnostic.Message, -1) {
			value, err := strconv.ParseUint(strings.TrimPrefix(match[1], "0x"), 16, 64)
			if err != nil || value <= end {
				continue
			}
			if !found || value > target {
				target = value
				found = true
			}
		}
	}
	return target, found
}

// isTrustedBoundaryStart reports that address is a metadata-backed function
// start. A direct jump there is a tail call, not a missing block. A selected
// function is decoded with a one-element boundary slice, so the image symbol
// table and the format's function-start list are consulted as well.
func isTrustedBoundaryStart(artifact *core.Artifact, boundaries []core.FunctionBoundary, address uint64) bool {
	for _, boundary := range boundaries {
		if boundary.Address == address && boundary.Confidence == core.BoundaryTrusted && boundary.Size > 0 {
			return true
		}
	}
	if artifact == nil {
		return false
	}
	if artifact.Image != nil {
		if entry, ok := artifact.Image.SymbolAt(address); ok && entry.Kind == sym.SymbolFunction && !entry.Imported {
			return true
		}
	}
	if artifact.Hints != nil {
		for _, start := range artifact.Hints.FunctionStarts {
			if start == address {
				return true
			}
		}
	}
	return false
}

// regionRelocations returns the relocations that rewrite bytes inside one
// region. A relocatable object leaves a PC-relative displacement zero (or holds
// an in-place addend), and both resolved-zero and unresolved relocations must
// reach the parser so it can distinguish resolved targets from symbolic ones.
func regionRelocations(artifact *core.Artifact, region core.Region) []core.Relocation {
	if artifact == nil || artifact.Image == nil || len(artifact.Image.Relocations) == 0 {
		return nil
	}
	end := region.Address + region.Size
	inRange := artifact.Image.RelocationsInRange(region.Address, end)
	if len(inRange) == 0 {
		return nil
	}
	secName := ""
	if sec, ok := artifact.Image.SectionAt(region.Address); ok {
		secName = sec.Name
	}
	result := make([]core.Relocation, 0, len(inRange))
	for _, relocation := range inRange {
		if secName != "" && relocation.Section != "" && relocation.Section != secName {
			continue
		}
		result = append(result, relocation)
	}
	return result
}

func artifactRelocationLookup(artifact *core.Artifact) func(uint64) []core.Relocation {
	if artifact == nil || artifact.Image == nil || len(artifact.Image.Relocations) == 0 {
		return nil
	}
	return func(addr uint64) []core.Relocation {
		return artifact.Image.RelocationsInRange(addr, addr+1)
	}
}

// languageFacts returns the per-function override a compiler layer supplies.
// The override applies only to a function the layer recovered and did not mark
// as platform convention: one address space holds cgo, assembly and ABI0
// functions that keep the platform ABI even inside a Go image.
func languageFacts(artifact *core.Artifact, boundary core.FunctionBoundary, ir *core.LowIR) *core.ArchFacts {
	if artifact == nil || artifact.Language == nil || artifact.Language.ABI == nil || artifact.Image == nil {
		return nil
	}
	applies := false
	for _, entry := range artifact.Image.SymbolsAt(boundary.Address) {
		if entry.Imported || entry.Kind != sym.SymbolFunction || entry.Source == "" || entry.Convention == sym.ConventionPlatform {
			continue
		}
		applies = true
	}
	if !applies {
		return nil
	}
	facts := ir.Facts()
	facts.Registers = artifact.Language.ABI.Registers
	if artifact.Language.ABI.NoCalleeSave {
		// The language ABI keeps no ordinary callee-save integer registers. The
		// frame pointer is still restored by its own prologue/epilogue rule.
		facts.Frame.CalleeSaved = nil
		if facts.Frame.FramePointer != "" {
			facts.Frame.CalleeSaved = []string{facts.Frame.FramePointer}
		}
	}
	return &facts
}

// annotateInstructionSource assigns stable IDs and the machine bytes of every
// file-backed instruction. Bytes are copied into one flat buffer per function,
// so a function with thousands of instructions allocates once, not once per
// instruction. A parser that does not report a size leaves the instruction
// without bytes instead of guessing a width.
func annotateInstructionSource(function *core.Function, reader *core.ByteReader, region core.Region, skipBytes bool) {
	if function == nil {
		return
	}
	next := core.InstructionID(0)
	hasSpan := false
	minDelta := uint64(0)
	maxEnd := uint64(0)
	for blockIndex := range function.Blocks {
		instructions := function.Blocks[blockIndex].Instructions
		for instructionIndex := range instructions {
			instruction := &instructions[instructionIndex]
			next++
			instruction.ID = next
			if instruction.Size == 0 || region.Size == 0 || instruction.Address < region.Address {
				continue
			}
			delta := instruction.Address - region.Address
			width := uint64(instruction.Size)
			if delta+width > region.Size {
				continue
			}
			instruction.FileOffset = region.Offset + delta
			if !skipBytes && reader != nil {
				if !hasSpan {
					minDelta = delta
					maxEnd = delta + width
					hasSpan = true
				} else {
					if delta < minDelta {
						minDelta = delta
					}
					if delta+width > maxEnd {
						maxEnd = delta + width
					}
				}
			}
		}
	}
	if skipBytes || reader == nil || !hasSpan || maxEnd <= minDelta {
		return
	}
	buf := make([]byte, maxEnd-minDelta)
	n, err := reader.ReadAt(buf, int64(minDelta))
	if err != nil && n == 0 {
		return
	}
	buf = buf[:n]
	var flat []byte
	for blockIndex := range function.Blocks {
		instructions := function.Blocks[blockIndex].Instructions
		for instructionIndex := range instructions {
			instruction := &instructions[instructionIndex]
			if instruction.Size == 0 || instruction.Address < region.Address {
				continue
			}
			delta := instruction.Address - region.Address
			width := uint64(instruction.Size)
			if delta < minDelta || delta+width > region.Size {
				continue
			}
			off := delta - minDelta
			if off+width > uint64(len(buf)) {
				continue
			}
			start := len(flat)
			flat = append(flat, buf[off:off+width]...)
			instruction.Bytes = flat[start:len(flat):len(flat)]
		}
	}
}

// truncateBoundaries keeps a deterministic sample of the boundaries that fit a
// decode budget. The boundary list is address sorted, so the sample is stable
// across runs.
func truncateBoundaries(boundaries []core.FunctionBoundary, maxFunctions int, maxBytes uint64) ([]core.FunctionBoundary, int) {
	if maxFunctions <= 0 && maxBytes == 0 {
		return boundaries, 0
	}
	// A small image keeps every boundary, including a one-instruction thunk:
	// a budget must not change a result that already fits.
	var totalBytes uint64
	for _, boundary := range boundaries {
		totalBytes += boundary.Size
	}
	if (maxFunctions <= 0 || len(boundaries) <= maxFunctions) && (maxBytes <= 0 || totalBytes <= maxBytes) {
		return boundaries, 0
	}
	// Direct-call discovery adds targets beside the metadata and prologue
	// boundaries. Keep metadata-backed boundaries first when the budget is
	// exceeded, so an extra call target cannot evict an EH-frame function.
	callCount := 0
	for _, boundary := range boundaries {
		if boundary.Source == core.BoundaryCall {
			callCount++
		}
	}
	var callBoundaries []core.FunctionBoundary
	var primary []core.FunctionBoundary
	if callCount > 0 {
		callBoundaries = make([]core.FunctionBoundary, 0, callCount)
		primary = make([]core.FunctionBoundary, 0, len(boundaries)-callCount)
		for _, boundary := range boundaries {
			if boundary.Source == core.BoundaryCall {
				callBoundaries = append(callBoundaries, boundary)
			} else {
				primary = append(primary, boundary)
			}
		}
	}
	if len(callBoundaries) > 0 {
		if maxFunctions > 0 && len(primary) > maxFunctions {
			// The metadata-backed boundaries already fill the budget. Adding
			// call targets here would only change the stable address sample.
			boundaries = primary
			totalBytes = 0
			for _, boundary := range boundaries {
				totalBytes += boundary.Size
			}
		} else if len(primary) > 0 && len(primary) <= maxFunctions && (maxFunctions > 0) {
			kept := make([]core.FunctionBoundary, 0, min(maxFunctions, len(boundaries)))
			var bytes uint64
			for _, boundary := range primary {
				if maxBytes > 0 && boundary.Size > maxBytes-bytes {
					continue
				}
				kept = append(kept, boundary)
				bytes += boundary.Size
			}
			remaining := maxFunctions - len(kept)
			if remaining > 0 {
				step := float64(len(callBoundaries)) / float64(remaining)
				seen := make(map[int]bool, remaining)
				for i := 0; i < remaining; i++ {
					index := int(float64(i) * step)
					if index >= len(callBoundaries) {
						index = len(callBoundaries) - 1
					}
					if seen[index] {
						continue
					}
					seen[index] = true
					boundary := callBoundaries[index]
					if maxBytes > 0 && boundary.Size > maxBytes-bytes {
						continue
					}
					kept = append(kept, boundary)
					bytes += boundary.Size
				}
			}
			sort.Slice(kept, func(i, j int) bool { return kept[i].Address < kept[j].Address })
			truncated := len(boundaries) - len(kept)
			return kept, truncated
		}
	}
	// Tail-scan boundaries are secondary evidence: when no call boundaries
	// were split out and the metadata-backed boundaries fit the budget, keep
	// them all and sample only the scan remainder.
	if len(callBoundaries) == 0 && maxFunctions > 0 {
		scanCount := 0
		for _, boundary := range boundaries {
			if boundary.Source == core.BoundaryScan {
				scanCount++
			}
		}
		scanBoundaries := make([]core.FunctionBoundary, 0, scanCount)
		metaBoundaries := make([]core.FunctionBoundary, 0, len(boundaries)-scanCount)
		for _, boundary := range boundaries {
			if boundary.Source == core.BoundaryScan {
				scanBoundaries = append(scanBoundaries, boundary)
			} else {
				metaBoundaries = append(metaBoundaries, boundary)
			}
		}
		if len(scanBoundaries) > 0 && len(metaBoundaries) > 0 && len(metaBoundaries) <= maxFunctions {
			kept := make([]core.FunctionBoundary, 0, min(maxFunctions, len(boundaries)))
			var bytes uint64
			for _, boundary := range metaBoundaries {
				if maxBytes > 0 && boundary.Size > maxBytes-bytes {
					continue
				}
				kept = append(kept, boundary)
				bytes += boundary.Size
			}
			remaining := maxFunctions - len(kept)
			if remaining > len(scanBoundaries) {
				remaining = len(scanBoundaries)
			}
			for i := 0; i < remaining; i++ {
				index := i * len(scanBoundaries) / remaining
				if index >= len(scanBoundaries) {
					index = len(scanBoundaries) - 1
				}
				boundary := scanBoundaries[index]
				if maxBytes > 0 && boundary.Size > maxBytes-bytes {
					continue
				}
				kept = append(kept, boundary)
				bytes += boundary.Size
			}
			sort.Slice(kept, func(i, j int) bool { return kept[i].Address < kept[j].Address })
			return kept, len(boundaries) - len(kept)
		}
	}
	// When metadata supplies only a handful of real functions and the tail
	// scan supplies thousands, keep every metadata boundary and sample the
	// scan remainder. Otherwise the uniform stride can skip an EH-frame entry.
	if maxFunctions > 0 {
		trusted := make([]core.FunctionBoundary, 0, 64)
		for _, boundary := range boundaries {
			if boundary.Size < 32 || boundary.Source == core.BoundaryScan || boundary.Source == core.BoundaryCall {
				continue
			}
			trusted = append(trusted, boundary)
			if len(trusted) > 64 {
				trusted = nil
				break
			}
		}
		if len(trusted) > 0 {
			kept := append([]core.FunctionBoundary(nil), trusted...)
			remaining := maxFunctions - len(kept)
			if remaining > 0 {
				var rest []core.FunctionBoundary
				for _, boundary := range boundaries {
					if boundary.Size >= 32 && boundary.Source != core.BoundaryScan && boundary.Source != core.BoundaryCall {
						continue
					}
					if boundary.Size < 32 {
						continue
					}
					rest = append(rest, boundary)
				}
				for i := 0; i < remaining && i < len(rest); i++ {
					index := i * len(rest) / remaining
					if index >= len(rest) {
						index = len(rest) - 1
					}
					kept = append(kept, rest[index])
				}
			}
			sort.Slice(kept, func(i, j int) bool { return kept[i].Address < kept[j].Address })
			var bytes uint64
			out := kept[:0]
			for _, boundary := range kept {
				if maxBytes > 0 && boundary.Size > maxBytes-bytes {
					continue
				}
				bytes += boundary.Size
				out = append(out, boundary)
			}
			truncated := len(boundaries) - len(out)
			skippedSmall := 0
			for _, boundary := range boundaries {
				if boundary.Size < 32 {
					skippedSmall++
				}
			}
			if truncated <= skippedSmall {
				truncated = 0
			}
			return out, truncated
		}
	}
	// A budgeted scan skips thunks and one-instruction symbol stubs first. On
	// a PE image with tens of thousands of exports the low addresses are all
	// stubs, and keeping them would spend the whole budget without decoding a
	// single function body.
	const minBudgetedFunctionBytes = 32
	eligible := make([]core.FunctionBoundary, 0, len(boundaries))
	skipped := 0
	for _, boundary := range boundaries {
		if boundary.Size < minBudgetedFunctionBytes {
			skipped++
			continue
		}
		eligible = append(eligible, boundary)
	}
	limit := len(eligible)
	if maxFunctions > 0 && limit > maxFunctions {
		limit = maxFunctions
	}
	sampleAt := func(index, count int) core.FunctionBoundary {
		if count >= len(eligible) {
			return eligible[index]
		}
		return eligible[index*len(eligible)/count]
	}
	if maxBytes > 0 && limit > 1 {
		// Size the sample to the byte budget before taking it, so a byte cap
		// does not cut the high addresses and leave a startup-code prefix.
		var total uint64
		for index := 0; index < limit; index++ {
			total += sampleAt(index, limit).Size
		}
		if total > maxBytes {
			scaled := int(uint64(limit) * maxBytes / total)
			if scaled < 1 {
				scaled = 1
			}
			limit = scaled
		}
	}
	kept := make([]core.FunctionBoundary, 0, limit)
	var bytes uint64
	for index := 0; index < limit; index++ {
		// A budgeted sample spans the whole image instead of stopping at the
		// startup code. A contiguous prefix of a large PE is all runtime
		// plumbing; struct evidence lives throughout the text section.
		boundary := sampleAt(index, limit)
		if maxBytes > 0 && (boundary.Size > maxBytes || bytes+boundary.Size > maxBytes) {
			// One oversized function must not cut off every later sample.
			continue
		}
		bytes += boundary.Size
		kept = append(kept, boundary)
	}
	truncated := len(boundaries) - len(kept)
	if truncated <= skipped {
		// The size filter, not the budget, dropped these: they are stubs and
		// do not make the decoded program partial.
		truncated = 0
	}
	return kept, truncated
}

func discover(ctx context.Context, artifact *core.Artifact, config Config) ([]core.FunctionBoundary, core.BoundaryStats, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, core.BoundaryStats{}, err
		}
	}
	hints := core.BoundaryHints{}
	if artifact.Hints != nil {
		hints = *artifact.Hints
	}
	if ctx == nil {
		ctx = config.Context
	}
	if ctx != nil {
		hints.Context = ctx
		if err := ctx.Err(); err != nil {
			return nil, core.BoundaryStats{}, err
		}
	}
	if config.Budgeted {
		hints.Budgeted = true
	} else if artifact.Image != nil && (artifact.Image.ObjectType == "ET_REL" || artifact.Image.ObjectType == "Obj" || artifact.Image.ObjectType == "COFF") {
		// Relocatable objects already declare all functions in their symbol table,
		// while raw direct-call displacements are unresolved relocation placeholders.
		hints.Budgeted = true
	} else if config.MaxFunctions > 0 || config.MaxBytes > 0 {
		// The decode budget limits how many functions are decoded; it must not
		// disable boundary discovery on every binary with a budget. Only large
		// images with an overwhelming function table skip the direct-call walk.
		var totalExecBytes uint64
		if artifact.Hints != nil {
			for _, sec := range artifact.Hints.ExecSections {
				totalExecBytes += sec.Size
			}
		}
		funcCount := 0
		if artifact.Image != nil {
			for _, s := range artifact.Image.Symbols {
				if s.Kind == sym.SymbolFunction && !s.Imported {
					funcCount++
				}
			}
		}
		if config.MaxFunctions > 0 && funcCount > config.MaxFunctions {
			hints.Budgeted = true
		}
		if config.MaxBytes > 0 {
			threshold := config.MaxBytes * 8
			if threshold < 4<<20 {
				threshold = 4 << 20
			}
			if totalExecBytes > threshold {
				hints.Budgeted = true
			}
		}
	}
	if config.Function != "" {
		explicitSize := uint64(0)
		if artifact.Image != nil {
			if entry, ok := artifact.Image.SymbolByName(config.Function); ok {
				config.Function = entry.Name
				explicitSize = entry.Size
			}
		}
		// On ARM, Thumb symbols can carry the low bit set, so parser discovery
		// is preferred to classify aligned boundaries and mode. On other targets,
		// a resolved sized symbol can be lifted directly without full discovery.
		if artifact.Target.Architecture != core.ArchARM {
			if boundary, err := functionBoundary(artifact, config.Function); err == nil && boundary.Size > 0 {
				return []core.FunctionBoundary{boundary}, core.BoundaryStats{Symbol: 1}, nil
			}
		}
		// A selected address usually names a metadata-backed start. Resolve it
		// from symbols and function starts first: a whole-image instruction scan
		// costs seconds on a large stripped image and answers the same boundary.
		// The full pass below still runs when the metadata does not contain it.
		if !hints.MetadataOnly {
			metaHints := hints
			metaHints.MetadataOnly = true
			metaBoundaries, metaStats, metaErr := discoverWithParser(artifact, metaHints)
			if metaErr == nil {
				if boundary, ok := metadataBoundary(artifact, metaBoundaries, config.Function); ok {
					boundary = resolveSelectedBoundary(artifact, metaBoundaries, boundary, config.StrictBoundary)
					return []core.FunctionBoundary{boundary}, metaStats, nil
				}
			}
		}
		// Prefer the boundary the parser discovered. It carries the aligned
		// address and the execution mode, which a bare symbol value does not: on
		// ARM a Thumb symbol is stored with the low bit set, and decoding from that
		// address would start half an instruction early.
		boundaries, stats, err := discoverWithParser(artifact, hints)
		if err != nil {
			return nil, core.BoundaryStats{}, err
		}
		for _, boundary := range boundaries {
			if boundary.Name == config.Function || boundaryNameMatches(boundary, config.Function) {
				boundary = resolveSelectedBoundary(artifact, boundaries, boundary, config.StrictBoundary)
				return []core.FunctionBoundary{boundary}, stats, nil
			}
		}
		// A call to an unnamed function carries an address. The synthetic name
		// sub_0x<addr> is what the LowIR uses, so resolve it against the
		// boundaries the parser already discovered.
		if address, ok := syntheticFunctionAddress(config.Function); ok {
			if artifact.Hints != nil {
				if code, isOPD := artifact.Hints.OpdDescriptors[address]; isOPD {
					address = code
				}
			}
			for _, boundary := range boundaries {
				if boundary.Address != address {
					continue
				}
				boundary = resolveSelectedBoundary(artifact, boundaries, boundary, config.StrictBoundary)
				return []core.FunctionBoundary{boundary}, stats, nil
			}
			// The caller named a concrete address that discovery did not
			// classify. Decode from it with a heuristic extent and say so;
			// returning an empty body hides a real function.
			return []core.FunctionBoundary{synthesizeBoundary(artifact, boundaries, address, config.Function)}, stats, nil
		}
		boundary, err := functionBoundary(artifact, config.Function)
		if err != nil {
			return nil, core.BoundaryStats{}, err
		}
		// An alias shares an address with a boundary the parser already
		// classified, so inherit its mode and range instead of dropping them.
		for _, existing := range boundaries {
			if existing.Address == boundary.Address {
				if existing.Mode != "" {
					boundary.Mode = existing.Mode
				}
				if existing.Size > 0 && explicitSize == 0 {
					boundary.Size = existing.Size
				}
				boundary.Source = existing.Source
				boundary.Confidence = existing.Confidence
				boundary = resolveSelectedBoundary(artifact, boundaries, boundary, config.StrictBoundary)
				return []core.FunctionBoundary{boundary}, stats, nil
			}
		}
		return []core.FunctionBoundary{boundary}, core.BoundaryStats{Symbol: 1}, nil
	}
	if config.Region != nil {
		region := *config.Region
		if config.Exact {
			return []core.FunctionBoundary{{Address: region.Address, Size: region.Size, Source: core.BoundaryScan, Confidence: core.BoundaryHint}}, core.BoundaryStats{}, nil
		}
		boundaries, stats, err := discoverWithParser(artifact, hints)
		if err != nil {
			return nil, core.BoundaryStats{}, err
		}
		filtered := filterBoundaries(boundaries, region)
		if len(filtered) > 0 {
			return filtered, stats, nil
		}
		return []core.FunctionBoundary{{Address: region.Address, Size: region.Size, Source: core.BoundaryScan, Confidence: core.BoundaryHint}}, stats, nil
	}
	if config.Section != "" {
		region, err := sectionRegion(artifact, config.Section)
		if err != nil {
			return nil, core.BoundaryStats{}, err
		}
		boundaries, stats, err := discoverWithParser(artifact, hints)
		if err != nil {
			return nil, core.BoundaryStats{}, err
		}
		if filtered := filterBoundaries(boundaries, region); len(filtered) > 0 {
			return filtered, stats, nil
		}
		return []core.FunctionBoundary{{Address: region.Address, Size: region.Size, Source: core.BoundaryScan, Confidence: core.BoundaryHint}}, stats, nil
	}
	if config.All {
		boundaries, stats, err := discoverWithParser(artifact, hints)
		if err != nil {
			return nil, core.BoundaryStats{}, err
		}
		if len(boundaries) > 0 {
			if !config.noTruncate {
				var truncated int
				boundaries, truncated = truncateBoundaries(boundaries, config.MaxFunctions, config.MaxBytes)
				stats.Truncated += truncated
			}
			return boundaries, stats, nil
		}
		return execSectionBoundaries(artifact), core.BoundaryStats{}, nil
	}
	return nil, core.BoundaryStats{}, fmt.Errorf("asm2lowir: no region, section or function selected")
}

// parseFunctionSafely decodes one function. A malformed instruction stream can
// index outside its operands before the parser reports an error; the recovery
// turns that into a diagnostic for this function instead of aborting the image.
func artifactMemoryReader(artifact *core.Artifact) func(address uint64, size int) ([]byte, bool) {
	if artifact == nil || artifact.Image == nil || artifact.Reader == nil {
		return nil
	}
	return func(address uint64, size int) ([]byte, bool) {
		if size <= 0 {
			return nil, false
		}
		section, ok := artifact.Image.SectionAt(address)
		if !ok || section.FileSize == 0 {
			return nil, false
		}
		delta := address - section.VirtualAddress
		if delta >= section.FileSize || uint64(size) > section.FileSize-delta {
			return nil, false
		}
		data, err := artifact.Reader.Bytes(section.FileOffset+delta, uint64(size))
		if err != nil || len(data) < size {
			return nil, false
		}
		return data, true
	}
}

func parseFunctionSafely(ctx context.Context, parser core.Parser, request core.ParseRequest) (result *core.ParseResult, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = nil
			err = fmt.Errorf("parser %s panicked: %v", parser.Name(), recovered)
		}
	}()
	return parser.Parse(ctx, request)
}

func discoverWithParser(artifact *core.Artifact, hints core.BoundaryHints) ([]core.FunctionBoundary, core.BoundaryStats, error) {
	if hints.ByteOrder == "" && artifact != nil {
		hints.ByteOrder = artifact.Target.ByteOrder
	}
	if hints.DefaultMode == "" && artifact != nil {
		hints.DefaultMode = artifact.Target.Mode
	}
	discoverer, ok := artifact.Parser.(core.BoundaryDiscoverer)
	if !ok {
		boundaries := symbolBoundaries(artifact)
		clipPLTOverlaps(boundaries)
		annotateBoundaries(boundaries)
		return boundaries, core.BoundaryStats{}, nil
	}
	result, err := discoverer.DiscoverBoundaries(artifact.Reader, hints, artifact.Image)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, core.BoundaryStats{}, err
		}
		boundaries := symbolBoundaries(artifact)
		clipPLTOverlaps(boundaries)
		annotateBoundaries(boundaries)
		return boundaries, core.BoundaryStats{}, nil
	}
	clipPLTOverlaps(result.Functions)
	annotateBoundaries(result.Functions)
	return result.Functions, result.Stats, nil
}

// clipPLTOverlaps stops a range at the first PLT stub inside it. A linker can
// emit one CFI record for a whole .plt section, but every stub is a separate
// trampoline; reporting the enclosing range as one function hides the stubs
// and makes the function table overlap.
func clipPLTOverlaps(boundaries []core.FunctionBoundary) {
	var starts []uint64
	for _, boundary := range boundaries {
		if boundary.Source == core.BoundaryPLT && boundary.Size > 0 {
			starts = append(starts, boundary.Address)
		}
	}
	if len(starts) == 0 {
		return
	}
	sort.Slice(starts, func(i, j int) bool { return starts[i] < starts[j] })
	for index := range boundaries {
		boundary := &boundaries[index]
		if boundary.Source == core.BoundaryPLT || boundary.Size == 0 {
			continue
		}
		end := boundary.Address + boundary.Size
		pos := sort.Search(len(starts), func(i int) bool { return starts[i] > boundary.Address })
		if pos < len(starts) && starts[pos] < end {
			boundary.Size = starts[pos] - boundary.Address
		}
	}
}

// annotateBoundaries fills the confidence class from the discovery source. A
// parser reports the source; the class is a core policy so every architecture
// agrees on which starts are exact.
func annotateBoundaries(boundaries []core.FunctionBoundary) {
	for index := range boundaries {
		boundaries[index].Confidence = core.ConfidenceForSource(boundaries[index].Source)
	}
}

// resolveSelectedBoundary gives one selected boundary a concrete size. A size
// the boundary scanner already measured is authoritative: growing it to the
// next start appends a neighbour to the decoded body. A zero size falls back
// to the next discovered start, then to the hint-extension rule.
func resolveSelectedBoundary(artifact *core.Artifact, boundaries []core.FunctionBoundary, boundary core.FunctionBoundary, strict bool) core.FunctionBoundary {
	if boundary.Size > 0 {
		return boundary
	}
	if next, ok := nextBoundaryStart(boundaries, boundary.Address); ok {
		boundary.Size = next - boundary.Address
		return boundary
	}
	return extendHintBoundary(artifact, boundaries, boundary, strict)
}

// nextBoundaryStart returns the closest discovered start above address.
func nextBoundaryStart(boundaries []core.FunctionBoundary, address uint64) (uint64, bool) {
	var next uint64
	found := false
	for _, other := range boundaries {
		if other.Address <= address {
			continue
		}
		if !found || other.Address < next {
			next = other.Address
			found = true
		}
	}
	return next, found
}

// nextTrustedStart returns the closest metadata-backed start above address. A
// call-target or scan hit inside a function must not end the function early.
func nextTrustedStart(boundaries []core.FunctionBoundary, address uint64) (uint64, bool) {
	var next uint64
	found := false
	for _, other := range boundaries {
		if other.Address <= address || other.Confidence != core.BoundaryTrusted || other.Size == 0 {
			continue
		}
		if !found || other.Address < next {
			next = other.Address
			found = true
		}
	}
	return next, found
}

// synthesizeBoundary turns a selected address that discovery missed into a
// decodable range. The extent stops at the next trusted start, the executable
// section end, or maxSelectedFunctionBytes, whichever comes first.
func synthesizeBoundary(artifact *core.Artifact, boundaries []core.FunctionBoundary, address uint64, name string) core.FunctionBoundary {
	end := executableEnd(artifact, address)
	if next, ok := nextTrustedStart(boundaries, address); ok && (end == 0 || next < end) {
		end = next
	}
	capped := false
	switch {
	case end == 0:
		end = address + 0x100
	case end > address+maxSelectedFunctionBytes:
		end = address + maxSelectedFunctionBytes
		capped = true
	}
	if end <= address {
		end = address + 0x100
	}
	return core.FunctionBoundary{
		Address:         address,
		Size:            end - address,
		Name:            name,
		Source:          core.BoundaryScan,
		Confidence:      core.BoundaryHint,
		Synthesized:     true,
		ExtensionCapped: capped,
	}
}

// extendHintBoundary grows a heuristic start to the next trusted start or the
// executable section end. A tail-scan hit can name the middle of a function;
// its scanned size is a lower bound, not the function size.
// maxHintExtension bounds how far a heuristic start may grow when no trusted
// end exists. A stripped image can have hundreds of megabytes between symbols;
// claiming all of it would hide the real function in one giant body.
const maxHintExtension = 0x1000

// maxSelectedFunctionBytes bounds the extent synthesized for a selected
// address. A 64 KiB body is far larger than a real function; the cap keeps a
// wrong address from decoding a whole section.
const maxSelectedFunctionBytes = 0x10000

func extendHintBoundary(artifact *core.Artifact, boundaries []core.FunctionBoundary, boundary core.FunctionBoundary, strict bool) core.FunctionBoundary {
	if strict || boundary.Confidence != core.BoundaryHint {
		return boundary
	}
	limit := executableEnd(artifact, boundary.Address)
	if limit == 0 {
		return boundary
	}
	end := limit
	for _, other := range boundaries {
		if other.Address <= boundary.Address {
			continue
		}
		if other.Confidence != core.BoundaryTrusted {
			continue
		}
		if other.Address < end {
			end = other.Address
		}
		break
	}
	capped := false
	if end > boundary.Address+maxHintExtension {
		end = boundary.Address + maxHintExtension
		capped = true
	}
	if end <= boundary.Address || end == boundary.Address+boundary.Size {
		return boundary
	}
	boundary.OriginalSize = boundary.Size
	boundary.Size = end - boundary.Address
	boundary.Extended = true
	boundary.ExtensionCapped = capped
	return boundary
}

// executableEnd returns the end of the executable region that contains address.
func executableEnd(artifact *core.Artifact, address uint64) uint64 {
	if artifact == nil || artifact.Hints == nil {
		return 0
	}
	for _, region := range artifact.Hints.ExecSections {
		if address >= region.Address && address-region.Address < region.Size {
			return region.Address + region.Size
		}
	}
	return 0
}

func symbolBoundaries(artifact *core.Artifact) []core.FunctionBoundary {
	result := make([]core.FunctionBoundary, 0)
	if artifact.Image == nil {
		return result
	}
	for _, symbol := range artifact.Image.Symbols {
		if symbol.Kind != sym.SymbolFunction || symbol.Imported {
			continue
		}
		address := codeAddress(artifact.Target.Architecture, symbol.Address)
		size := symbol.Size
		if size == 0 {
			size = inferredFunctionSize(artifact, symbol, address)
		}
		result = append(result, core.FunctionBoundary{
			Address:    address,
			Size:       size,
			Name:       symbol.Name,
			Source:     core.BoundarySymbol,
			Confidence: core.BoundaryTrusted,
			Mode:       symbolMode(artifact.Target.Architecture, symbol.Address),
		})
	}
	return result
}

// SymbolBoundaries returns the boundaries the symbol table proves, without
// decoding any instruction. A caller that only needs to name a reference hit
// uses this instead of Discover: Discover walks every executable byte, which
// costs seconds on a large image, while the symbol table is already in memory.
func SymbolBoundaries(artifact *core.Artifact) []core.FunctionBoundary {
	boundaries := symbolBoundaries(artifact)
	clipPLTOverlaps(boundaries)
	annotateBoundaries(boundaries)
	return NormalizeBoundaries(boundaries)
}

// NormalizeBoundaries sorts by address and keeps one entry per address. A
// duplicate address keeps the widest size, so a range lookup cannot stop at a
// zero-size alias. A caller that merges boundaries from several sources calls
// it last.
func NormalizeBoundaries(boundaries []core.FunctionBoundary) []core.FunctionBoundary {
	if len(boundaries) == 0 {
		return boundaries
	}
	sort.SliceStable(boundaries, func(i, j int) bool {
		if boundaries[i].Address != boundaries[j].Address {
			return boundaries[i].Address < boundaries[j].Address
		}
		return boundaries[i].Size > boundaries[j].Size
	})
	kept := boundaries[:0]
	for _, boundary := range boundaries {
		if n := len(kept); n > 0 && kept[n-1].Address == boundary.Address {
			continue
		}
		kept = append(kept, boundary)
	}
	return kept
}

func execSectionBoundaries(artifact *core.Artifact) []core.FunctionBoundary {
	result := make([]core.FunctionBoundary, 0)
	if artifact.Hints == nil {
		return result
	}
	for _, region := range artifact.Hints.ExecSections {
		result = append(result, core.FunctionBoundary{Address: region.Address, Size: region.Size, Source: core.BoundaryScan, Confidence: core.BoundaryHint})
	}
	return result
}

func filterBoundaries(boundaries []core.FunctionBoundary, region core.Region) []core.FunctionBoundary {
	end := region.Address + region.Size
	result := make([]core.FunctionBoundary, 0, len(boundaries))
	for _, boundary := range boundaries {
		if boundary.Address < region.Address || boundary.Address >= end {
			continue
		}
		if boundary.Size == 0 || boundary.Size > end-boundary.Address {
			boundary.Size = end - boundary.Address
		}
		result = append(result, boundary)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Address < result[j].Address })
	return result
}

func boundaryRegion(artifact *core.Artifact, scope *core.Region, address, size uint64) (core.Region, error) {
	if scope != nil {
		if address < scope.Address || size > scope.Size-(address-scope.Address) {
			return core.Region{}, fmt.Errorf("asm2lowir: boundary 0x%x is outside the selected region", address)
		}
		return core.Region{Address: address, Offset: scope.Offset + (address - scope.Address), Size: size}, nil
	}
	return artifact.RegionAt(address, size)
}

func boundaryRange(artifact *core.Artifact, boundaries []core.FunctionBoundary, index int) uint64 {
	boundary := boundaries[index]
	if boundary.Size > 0 {
		return boundary.Size
	}
	if index+1 < len(boundaries) {
		return boundaries[index+1].Address - boundary.Address
	}
	if region := regionFor(artifact, boundary.Address); region != nil {
		return region.Address + region.Size - boundary.Address
	}
	return 0
}

func regionFor(artifact *core.Artifact, address uint64) *core.Region {
	if artifact.Hints == nil {
		return nil
	}
	for index := range artifact.Hints.ExecSections {
		region := &artifact.Hints.ExecSections[index]
		if address >= region.Address && address-region.Address < region.Size {
			return region
		}
	}
	return nil
}

// boundaryNameMatches accepts the synthetic names the boundary scanner gives
// functions when the image has no symbols. A stripped ELF still has .eh_frame,
// so a caller can select sub_0x<address> without a symbol table.
func boundaryNameMatches(boundary core.FunctionBoundary, name string) bool {
	if boundary.Name != "" && boundary.Name == name {
		return true
	}
	synthetic := fmt.Sprintf("sub_0x%x", boundary.Address)
	if name == synthetic {
		return true
	}
	return false
}

// metadataBoundary resolves a selected name or address from the boundaries a
// metadata-only pass proved, without running the instruction scans.
func metadataBoundary(artifact *core.Artifact, boundaries []core.FunctionBoundary, selector string) (core.FunctionBoundary, bool) {
	if address, ok := syntheticFunctionAddress(selector); ok {
		for _, boundary := range boundaries {
			if boundary.Address == address && boundary.Size > 0 {
				return boundary, true
			}
		}
		return core.FunctionBoundary{}, false
	}
	for _, boundary := range boundaries {
		if boundary.Size > 0 && (boundary.Name == selector || boundaryNameMatches(boundary, selector)) {
			return boundary, true
		}
	}
	return core.FunctionBoundary{}, false
}

func functionBoundary(artifact *core.Artifact, name string) (core.FunctionBoundary, error) {
	if artifact.Image == nil {
		return core.FunctionBoundary{}, fmt.Errorf("function %q: artifact has no symbols", name)
	}
	find := func(symbol sym.Symbol) (core.FunctionBoundary, error) {
		if symbol.Kind != sym.SymbolFunction {
			return core.FunctionBoundary{}, fmt.Errorf("symbol %q is not a function", name)
		}
		if symbol.Imported {
			return core.FunctionBoundary{}, fmt.Errorf("function %q has no local body", name)
		}
		// A relocatable object places its first section at address zero, so a
		// function value of zero is a real body. RegionAt rejects an address the
		// image does not map.
		address := codeAddress(artifact.Target.Architecture, symbol.Address)
		size := symbol.Size
		if size == 0 && artifact.Image != nil {
			size = inferredFunctionSize(artifact, symbol, address)
		}
		return core.FunctionBoundary{
			Address:    address,
			Size:       size,
			Name:       symbol.Name,
			Source:     core.BoundarySymbol,
			Confidence: core.BoundaryTrusted,
			Mode:       symbolMode(artifact.Target.Architecture, symbol.Address),
		}, nil
	}
	if entry, ok := artifact.Image.SymbolByName(name); ok && entry.Kind == sym.SymbolFunction {
		return find(entry)
	}
	for _, symbol := range artifact.Image.Symbols {
		if !sym.MatchesName(symbol, name) {
			continue
		}
		return find(symbol)
	}
	return core.FunctionBoundary{}, fmt.Errorf("symbol %q does not exist", name)
}

func sectionRegion(artifact *core.Artifact, name string) (core.Region, error) {
	if artifact.Image == nil {
		return core.Region{}, fmt.Errorf("asm2lowir: artifact has no image")
	}
	if name == "" {
		name = ".text"
	}
	for _, section := range artifact.Image.Sections {
		if section.Name == name {
			if section.FileSize == 0 {
				return core.Region{}, fmt.Errorf("asm2lowir: section %q has no file data", name)
			}
			return artifact.RegionAt(section.VirtualAddress, section.FileSize)
		}
	}
	return core.Region{}, fmt.Errorf("asm2lowir: section %q not found", name)
}

var branchTargetAddress = regexp.MustCompile(`targets (0x[0-9a-fA-F]+)`)

// annotateBranchOwners adds the recovered function that contains an
// out-of-region branch target. A target that is not inside a known boundary
// keeps the original diagnostic unchanged.
func annotateBranchOwners(diagnostics []core.Diagnostic, boundaries []core.FunctionBoundary) []core.Diagnostic {
	if len(diagnostics) == 0 || len(boundaries) == 0 {
		return diagnostics
	}
	result := make([]core.Diagnostic, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		if diagnostic.Code != "branch-target-outside-region" {
			result = append(result, diagnostic)
			continue
		}
		match := branchTargetAddress.FindStringSubmatch(diagnostic.Message)
		if len(match) != 2 {
			result = append(result, diagnostic)
			continue
		}
		target, err := strconv.ParseUint(match[1][2:], 16, 64)
		if err != nil {
			result = append(result, diagnostic)
			continue
		}
		for _, boundary := range boundaries {
			if target >= boundary.Address && target < boundary.Address+boundary.Size {
				diagnostic.Message += fmt.Sprintf("; owner=%s (0x%x)", boundary.Name, boundary.Address)
				break
			}
		}
		result = append(result, diagnostic)
	}
	return result
}

func filterCrossFunctionDiagnostics(diagnostics []core.Diagnostic) []core.Diagnostic {
	filtered := make([]core.Diagnostic, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		switch diagnostic.Code {
		case "branch-target-outside-region", "lowir2ssa-incomplete-branch":
			continue
		default:
			filtered = append(filtered, diagnostic)
		}
	}
	return filtered
}

// syntheticFunctionAddress parses the name the LowIR gives an unnamed call
// target. It accepts both sub_0x<addr> and a bare hexadecimal address, with an
// optional leading @ (the display form used by --func @0xADDR).
func syntheticFunctionAddress(name string) (uint64, bool) {
	name = strings.TrimPrefix(name, "@")
	name = strings.TrimPrefix(name, "sub_")
	base := 10
	if strings.HasPrefix(name, "0x") || strings.HasPrefix(name, "0X") {
		name = name[2:]
		base = 16
	}
	address, err := strconv.ParseUint(name, base, 64)
	if err != nil || address == 0 {
		return 0, false
	}
	return address, true
}

func fillFunctionNames(ir *core.LowIR) {
	for index := range ir.Functions {
		if ir.Functions[index].Name == "" {
			ir.Functions[index].Name = fmt.Sprintf("sub_0x%x", ir.Functions[index].Address)
		}
	}
}

// Disassemble renders machine code as text. It uses the same boundary selection
// as Parse and calls the parser's optional Disassembler per function.
func Disassemble(ctx context.Context, artifact *core.Artifact, options ...Option) (*core.Disassembly, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if artifact == nil {
		return nil, fmt.Errorf("asm2lowir: nil artifact")
	}
	if artifact.Parser == nil {
		return nil, fmt.Errorf("%w: %s", core.ErrNoParser, artifact.Target.Architecture)
	}
	disassembler, ok := artifact.Parser.(core.Disassembler)
	if !ok {
		return nil, fmt.Errorf("%w: %s", core.ErrNoDisassembler, artifact.Parser.Name())
	}
	if err := artifact.Parser.Check(artifact.Target); err != nil {
		return nil, fmt.Errorf("parser %s: %w", artifact.Parser.Name(), err)
	}
	config := settings(options)
	if ctx != nil {
		config.Context = ctx
	}
	boundaries, stats, err := discover(config.Context, artifact, config)
	if err != nil {
		return nil, err
	}
	dis, err := disassembleRange(ctx, artifact, disassembler, config, boundaries, 0, len(boundaries))
	if err != nil {
		return nil, err
	}
	dis.BoundaryStats = stats
	if stats.Truncated > 0 {
		dis.Diagnostics = append(dis.Diagnostics, core.Diagnostic{
			Code: "function-budget",
			Message: fmt.Sprintf("scan budget kept %d function starts and skipped %d; the decoded program is partial",
				len(boundaries), stats.Truncated),
		})
	}
	if dis.Instructions == 0 {
		return nil, fmt.Errorf("no instructions recovered from function boundaries")
	}
	if len(boundaries) > 1 {
		dis.Diagnostics = filterCrossFunctionDiagnostics(dis.Diagnostics)
	}
	return dis, nil
}

// guessedBoundary reports whether discovery only guessed this function start.
// A scan walks an unclaimed gap and a call destination can point into a jump
// table; neither carries the guarantee that the bytes are instructions.
func guessedBoundary(source core.BoundarySource) bool {
	return source == core.BoundaryScan || source == core.BoundaryCall
}

// classifyBoundaryDiagnostics reclassifies a decode failure on a guessed
// boundary. A literal pool or jump table in a gap is data, not a decoder
// failure, so the diagnostic keeps the address but not the error code. Symbol,
// eh_frame, init_array, PLT and entry boundaries carry real function metadata
// and keep decode-error.
func classifyBoundaryDiagnostics(boundary core.FunctionBoundary, diagnostics []core.Diagnostic) {
	if !guessedBoundary(boundary.Source) {
		return
	}
	for i := range diagnostics {
		if diagnostics[i].Code == "decode-error" {
			diagnostics[i].Code = "data-in-code"
		}
	}
}

// DisassembleBatch renders machine code for boundaries[start:end].
func DisassembleBatch(ctx context.Context, artifact *core.Artifact, boundaries []core.FunctionBoundary, start, end int, options ...Option) (*core.Disassembly, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if artifact == nil {
		return nil, fmt.Errorf("asm2lowir: nil artifact")
	}
	if artifact.Parser == nil {
		return nil, fmt.Errorf("%w: %s", core.ErrNoParser, artifact.Target.Architecture)
	}
	disassembler, ok := artifact.Parser.(core.Disassembler)
	if !ok {
		return nil, fmt.Errorf("%w: %s", core.ErrNoDisassembler, artifact.Parser.Name())
	}
	if err := artifact.Parser.Check(artifact.Target); err != nil {
		return nil, fmt.Errorf("parser %s: %w", artifact.Parser.Name(), err)
	}
	if start < 0 {
		start = 0
	}
	if end > len(boundaries) {
		end = len(boundaries)
	}
	config := settings(options)
	dis, err := disassembleRange(ctx, artifact, disassembler, config, boundaries, start, end)
	if err != nil {
		return nil, err
	}
	if len(boundaries) > 1 {
		dis.Diagnostics = filterCrossFunctionDiagnostics(dis.Diagnostics)
	}
	return dis, nil
}

func disassembleRange(ctx context.Context, artifact *core.Artifact, disassembler core.Disassembler, config Config, boundaries []core.FunctionBoundary, start, end int) (*core.Disassembly, error) {
	var text strings.Builder
	var lines []core.DisassemblyLine
	total := 0
	diagnostics := make([]core.Diagnostic, 0)
	incomplete := make([]core.IncompleteFunction, 0)
	for index := start; index < end; index++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		boundary := boundaries[index]
		if boundary.Extended {
			diagnostics = append(diagnostics, boundaryExtensionDiagnostic(boundary))
		}
		size := boundaryRange(artifact, boundaries, index)
		region, err := boundaryRegion(artifact, config.Region, boundary.Address, size)
		if err != nil {
			diagnostics = append(diagnostics, core.Diagnostic{Code: "boundary-region", Message: err.Error()})
			continue
		}
		reader, err := artifact.RegionReader(region)
		if err != nil {
			return nil, err
		}
		result, err := disassembleFunctionSafely(ctx, disassembler, core.ParseRequest{
			Target:     targetForBoundary(artifact.Target, boundary),
			Address:    region.Address,
			Reader:     reader,
			Syntax:     config.Syntax,
			ReadMemory: artifactMemoryReader(artifact),
		})
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err != nil {
			// One undecodable boundary must not discard the image. A boundary
			// that fails at its first byte is data the discovery guessed; a
			// boundary with function metadata keeps the parse error visible.
			code := "function-parse-error"
			if guessedBoundary(boundary.Source) {
				code = "data-in-code"
			}
			diagnostics = append(diagnostics, core.Diagnostic{
				Code:    code,
				Message: fmt.Sprintf("function at 0x%x (%s, size=%d) could not be decoded: %v", boundary.Address, boundary.Source, size, err),
			})
			incomplete = append(incomplete, core.IncompleteFunction{Address: boundary.Address, Name: boundary.Name, Error: err.Error()})
			continue
		}
		if result == nil {
			continue
		}
		classifyBoundaryDiagnostics(boundary, result.Diagnostics)
		lines = append(lines, annotateDisassemblyLines(result.Lines, boundary, region)...)
		text.WriteString(result.Text)
		total += result.Instructions
		diagnostics = append(diagnostics, annotateBranchOwners(result.Diagnostics, boundaries)...)
	}
	return &core.Disassembly{Text: text.String(), Instructions: total, Lines: lines, Diagnostics: diagnostics, Incomplete: incomplete}, nil
}

// annotateDisassemblyLines resolves the file offset of each rendered line. The
// parser owns the bytes and the width; only the caller that opened the image
// knows where the region starts in the file.
func annotateDisassemblyLines(lines []core.DisassemblyLine, boundary core.FunctionBoundary, region core.Region) []core.DisassemblyLine {
	for index := range lines {
		line := &lines[index]
		line.Function = boundary.Name
		if line.Address < region.Address {
			continue
		}
		delta := line.Address - region.Address
		if delta+uint64(line.Size) > region.Size {
			continue
		}
		line.FileOffset = region.Offset + delta
	}
	return lines
}

func boundaryExtensionDiagnostic(boundary core.FunctionBoundary) core.Diagnostic {
	code := "boundary-extended"
	if boundary.ExtensionCapped {
		code = "boundary-extension-capped"
	}
	return core.Diagnostic{
		Code: code,
		Message: fmt.Sprintf("function at 0x%x extended from 0x%x to 0x%x bytes (source %s, capped=%v)",
			boundary.Address, boundary.OriginalSize, boundary.Size, boundary.Source, boundary.ExtensionCapped),
	}
}

// disassembleFunctionSafely turns a parser panic into a per-function error.
func disassembleFunctionSafely(ctx context.Context, disassembler core.Disassembler, request core.ParseRequest) (result *core.Disassembly, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = nil
			err = fmt.Errorf("disassembler panicked: %v", recovered)
		}
	}()
	return disassembler.Disassemble(ctx, request)
}

// A single ARM image can contain functions in both ARM and Thumb mode.
func targetForBoundary(target core.Target, boundary core.FunctionBoundary) core.Target {
	if boundary.Mode != "" {
		target.Mode = boundary.Mode
	}
	return target
}

// codeAddress clears the Thumb selector. An ARM symbol that names a Thumb
// function stores its address with the low bit set, and the instruction stream
// starts at the aligned address.
func codeAddress(architecture core.Architecture, address uint64) uint64 {
	if architecture == core.ArchARM {
		return address &^ 1
	}
	return address
}

// symbolMode derives the per-function execution mode from a raw symbol value.
// On 32-bit ARM, an odd function symbol address marks Thumb encoding.
func symbolMode(architecture core.Architecture, address uint64) string {
	if architecture == core.ArchARM && address&1 == 1 {
		return "thumb"
	}
	return ""
}

func inferredFunctionSize(artifact *core.Artifact, symbol sym.Symbol, address uint64) uint64 {
	if artifact == nil || artifact.Image == nil {
		return 0
	}
	if address == symbol.Address {
		return artifact.Image.InferredSymbolSize(symbol)
	}
	section, ok := artifact.Image.SectionAt(address)
	if !ok {
		return 0
	}
	limit := section.VirtualAddress + section.FileSize
	if limit <= address {
		limit = section.VirtualAddress + section.MemorySize
	}
	next := limit
	for _, other := range artifact.Image.Symbols {
		if other.Imported {
			continue
		}
		otherAddr := other.Address
		if other.Kind == sym.SymbolFunction {
			otherAddr = codeAddress(artifact.Target.Architecture, other.Address)
		}
		if otherAddr <= address || otherAddr-section.VirtualAddress >= section.MemorySize {
			continue
		}
		if otherAddr < next {
			next = otherAddr
		}
	}
	if next <= address {
		return 0
	}
	return next - address
}

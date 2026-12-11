// Package xref finds direct references to an address in one image. Decoding
// stays in the architecture parser; this package selects the scan regions,
// hands each region to the parser's optional XrefScanner, and attributes a hit
// to the recovered function.
//
// Besides executable instructions, a scan can include the linker's relocation
// tables, GOT slots and 8-byte pointers in data sections. Those sources are what
// make a constant-address lookup work on a position-independent image, where
// the file often stores zero at the place the loader later writes.
package xref

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// Confidence values are stable strings. A decoding hit is exact when the
// instruction carries the address and heuristic when the value only looks like
// an address (an immediate constant, a data reference).
const (
	ConfidenceExact      = "exact"
	ConfidenceHeuristic  = "heuristic"
	DefaultMaxRefsPerRun = 100000
)

// RefType is the stable reference vocabulary used by constant lookups.
type RefType string

const (
	RefTypeAbsolute    RefType = "absolute"
	RefTypeRIPRelative RefType = "rip_relative"
	RefTypeReloc       RefType = "reloc"
	RefTypeGOTPLT      RefType = "got_plt"
	RefTypeDataPointer RefType = "data_pointer"
)

// Ref is one direct reference to a requested target.
type Ref struct {
	From           uint64              `json:"from"`
	To             uint64              `json:"to"`
	Kind           core.XrefKind       `json:"kind"`
	RefType        RefType             `json:"ref_type"`
	Instruction    string              `json:"instruction,omitempty"`
	Bytes          string              `json:"bytes,omitempty"`
	Size           int                 `json:"size,omitempty"`
	Section        string              `json:"section,omitempty"`
	FuncAddress    uint64              `json:"function_address,omitempty"`
	FuncName       string              `json:"function_name,omitempty"`
	BoundarySource core.BoundarySource `json:"boundary_source,omitempty"`
	Confidence     string              `json:"confidence"`
}

// Progress is one progress tick. Done and Total are byte counts for the exec
// phase and entry counts for the table phases.
type Progress struct {
	Phase     string `json:"phase"`
	Done      uint64 `json:"done"`
	Total     uint64 `json:"total"`
	Refs      int    `json:"refs"`
	Functions int    `json:"functions,omitempty"`
	ElapsedMS int64  `json:"elapsed_ms"`
}

// Stats records the scan shape.
type Stats struct {
	ScannedSections int    `json:"scanned_sections"`
	ScannedBytes    uint64 `json:"scanned_bytes"`
	Boundaries      int    `json:"boundaries"`
	Xrefs           int    `json:"xrefs"`
	Relocations     int    `json:"relocations,omitempty"`
	DataPointers    int    `json:"data_pointers,omitempty"`
	ElapsedMS       int64  `json:"elapsed_ms,omitempty"`
}

// Result is one scan. Refs are sorted by From address.
type Result struct {
	Refs        []Ref                   `json:"refs"`
	Boundaries  []core.FunctionBoundary `json:"-"`
	Diagnostics []core.Diagnostic       `json:"diagnostics,omitempty"`
	Truncated   bool                    `json:"truncated,omitempty"`
	Stats       Stats                   `json:"stats"`
}

// AddressRange restricts the executable scan to [Start, End). Name attributes
// every hit inside the range to that function, so a caller that already knows
// the function boundaries does not have to run the boundary pass.
type AddressRange struct {
	Start uint64
	End   uint64
	Name  string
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
	// Boundaries attributes a hit to a function when the caller already owns
	// them; it is used instead of the boundary pass. The list must be sorted by
	// address, as reify.SymbolBoundaries returns it. Discover and Boundaries are
	// exclusive: Discover wins when both are set.
	Boundaries []core.FunctionBoundary
	// SkipInstructions disables the executable-section scan. It is used by
	// --sources when the caller wants only relocations, GOT slots or data
	// pointers.
	SkipInstructions bool
	// IncludeRelocations reads .rela.dyn/.rela.plt entries whose value is a
	// requested target. It only runs when Targets is non-empty.
	IncludeRelocations bool
	// IncludeGOT reads GOT slots whose resolved address is a requested target.
	IncludeGOT bool
	// IncludeDataPointers scans writable, file-backed data for pointer-sized
	// values equal to a requested target.
	IncludeDataPointers bool
	// DataPointerWidth overrides the pointer width for the data scan.
	DataPointerWidth uint64
	// Progress, when set, receives throttled progress ticks. A tick is emitted
	// at least every ProgressInterval and every 5 percent of a phase.
	Progress func(Progress)
	// ProgressInterval defaults to 2 seconds.
	ProgressInterval time.Duration
	// Ranges limits the executable scan to these address windows. An empty
	// list scans every executable section.
	Ranges []AddressRange
	// MaxScanBytes caps the executable bytes decoded per run. Zero means no
	// cap. Reaching the cap sets Result.Truncated.
	MaxScanBytes uint64
}

// Scan finds direct references to the requested addresses.
func Scan(ctx context.Context, artifact *core.Artifact, options Options) (*Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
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
	if maxRefs == 0 {
		maxRefs = DefaultMaxRefsPerRun
	}
	if maxRefs < 0 {
		// A negative cap asks for complete coverage: a caller that exports the
		// whole reference table must not lose entries after the default cap.
		maxRefs = math.MaxInt
	}
	interval := options.ProgressInterval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	type discoverResult struct {
		boundaries []core.FunctionBoundary
		err        error
	}
	var boundaries []core.FunctionBoundary
	var discCh chan discoverResult
	var discOnce sync.Once
	var cachedDisc discoverResult
	ensureBoundaries := func() []core.FunctionBoundary {
		if discCh != nil {
			discOnce.Do(func() {
				cachedDisc = <-discCh
			})
			if cachedDisc.err == nil && len(cachedDisc.boundaries) > 0 {
				boundaries = cachedDisc.boundaries
			}
		}
		return boundaries
	}
	var lastTick time.Time
	lastPercent := -1
	emit := func(phase string, done, total uint64, refs int, force bool) {
		if options.Progress == nil {
			return
		}
		percent := -1
		if total > 0 {
			percent = int(done * 100 / total)
		}
		if !force && time.Since(lastTick) < interval && (percent < 0 || percent < lastPercent+5) {
			return
		}
		lastTick = time.Now()
		if percent >= 0 {
			lastPercent = percent
		}
		options.Progress(Progress{
			Phase:     phase,
			Done:      done,
			Total:     total,
			Refs:      refs,
			Functions: len(boundaries),
			ElapsedMS: time.Since(started).Milliseconds(),
		})
	}
	var execSections []core.Region
	if artifact.Hints != nil {
		execSections = artifact.Hints.ExecSections
	}
	var totalExec uint64
	if !options.SkipInstructions {
		for _, region := range execSections {
			totalExec += region.Size
		}
	}
	var discCtx context.Context
	var cancelDisc context.CancelFunc
	if options.Discover {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		discCtx, cancelDisc = context.WithCancel(ctx)
		defer cancelDisc()
		discOpts := []asm2lowir.Option{asm2lowir.WithAll()}
		if totalExec >= 4<<20 {
			discOpts = append(discOpts, asm2lowir.WithBudgetedDiscovery())
		}
		discCh = make(chan discoverResult, 1)
		go func() {
			discovered, _, err := asm2lowir.DiscoverContext(discCtx, artifact, discOpts...)
			discCh <- discoverResult{boundaries: discovered, err: err}
		}()
	} else {
		boundaries = options.Boundaries
	}
	result := &Result{Refs: make([]Ref, 0), Boundaries: boundaries}
	type seenKey struct {
		from uint64
		to   uint64
		kind core.XrefKind
	}
	seenRef := make(map[seenKey]bool)
	add := func(entry Ref) bool {
		if len(seenRef) >= maxRefs {
			return false
		}
		if len(targets) > 0 && !targets[entry.To] {
			return true
		}
		if len(targets) == 0 && !mapped(artifact, entry.To) {
			return true
		}
		k := seenKey{from: entry.From, to: entry.To, kind: entry.Kind}
		if seenRef[k] {
			return true
		}
		seenRef[k] = true
		if entry.Section == "" {
			entry.Section = sectionName(artifact, entry.From)
		}
		result.Refs = append(result.Refs, entry)
		return true
	}

	// An empty target list keeps the old "report every reference" behavior;
	// only a real target query enables the scanner-side filter.
	var targetFilter map[uint64]bool
	if len(targets) > 0 {
		targetFilter = targets
	}
	var scannedExec uint64
regionLoop:
	for _, region := range execSections {
		if options.SkipInstructions {
			break
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if region.Size == 0 {
			continue
		}
		for _, window := range scanWindows(region, options.Ranges) {
			if result.Truncated {
				break regionLoop
			}
			if options.MaxScanBytes > 0 {
				if result.Stats.ScannedBytes >= options.MaxScanBytes {
					result.Truncated = true
					break regionLoop
				}
				if window.Size > options.MaxScanBytes-result.Stats.ScannedBytes {
					window.Size = options.MaxScanBytes - result.Stats.ScannedBytes
					result.Truncated = true
				}
			}
			reader, err := artifact.RegionReader(window)
			if err != nil {
				result.Diagnostics = append(result.Diagnostics, core.Diagnostic{
					Code:    "xref-region",
					Message: fmt.Sprintf("cannot read executable region 0x%x: %v", window.Address, err),
				})
				continue
			}
			result.Stats.ScannedSections++
			result.Stats.ScannedBytes += window.Size
			before := scannedExec
			var refs []core.Xref
			if window.Size >= 1<<20 && runtime.GOMAXPROCS(0) > 1 {
				cutAddrs := collectCutAddresses(artifact, window, boundaries)
				if len(cutAddrs) < 2 && isVariableWidthArch(artifact.Target.Architecture) {
					cutAddrs = collectCutAddresses(artifact, window, ensureBoundaries())
				}
				refs, err = scanWindowParallel(ctx, scanner, artifact, window, reader, targetFilter, cutAddrs)
			} else {
				refs, err = scanRegionSafely(ctx, scanner, core.XrefRequest{
					Target:  artifact.Target,
					Address: window.Address,
					Reader:  reader,
					Targets: targetFilter,
					Progress: func(done, total uint64) {
						emit("exec", before+done, totalExec, len(result.Refs), false)
					},
				})
			}
			scannedExec += window.Size
			emit("exec", scannedExec, totalExec, len(result.Refs), false)
			if err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				result.Diagnostics = append(result.Diagnostics, core.Diagnostic{
					Code:    "xref-scan",
					Message: fmt.Sprintf("region 0x%x: %v", window.Address, err),
				})
				continue
			}
			var bList []core.FunctionBoundary
			if len(refs) > 0 {
				bList = ensureBoundaries()
			}
			for _, ref := range refs {
				entry := Ref{
					From:        ref.From,
					To:          ref.To,
					Kind:        ref.Kind,
					RefType:     refTypeFor(ref.Kind),
					Instruction: ref.Instruction,
					Bytes:       hex.EncodeToString(ref.Raw),
					Size:        ref.Size,
					Confidence:  confidenceFor(ref.Kind),
				}
				if boundary, ok := boundaryAt(bList, ref.From); ok {
					entry.FuncAddress = boundary.Address
					entry.FuncName = boundary.Name
					entry.BoundarySource = boundary.Source
					if demangled, ok := sym.DemangledName(entry.FuncName); ok {
						entry.FuncName = demangled
					}
					if entry.FuncName == "" {
						entry.FuncName = fmt.Sprintf("sub_0x%x", boundary.Address)
					}
				}
				if entry.FuncName == "" {
					if window, ok := rangeAt(options.Ranges, ref.From); ok {
						entry.FuncAddress = window.Start
						entry.FuncName = window.Name
						entry.BoundarySource = core.BoundarySymbol
					}
				}
				if !add(entry) {
					break
				}
			}
			if len(result.Refs) >= maxRefs {
				break regionLoop
			}
		}
	}

	if len(targets) > 0 && len(result.Refs) < maxRefs && options.IncludeRelocations && artifact.Image != nil {
		total := uint64(len(artifact.Image.Relocations))
		emit("relocations", 0, total, len(result.Refs), true)
		for index, relocation := range artifact.Image.Relocations {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if relocation.Value == 0 || !targets[relocation.Value] {
				continue
			}
			if len(options.Ranges) > 0 {
				if _, ok := rangeAt(options.Ranges, relocation.Address); !ok {
					continue
				}
			}
			entry := Ref{
				From:        relocation.Address,
				To:          relocation.Value,
				Kind:        core.XrefAbsolute,
				RefType:     RefTypeReloc,
				Instruction: "relocation",
				Size:        int(pointerWidth(artifact)),
				Bytes:       readHex(artifact, relocation.Address, pointerWidth(artifact)),
				Confidence:  ConfidenceExact,
			}
			if relocation.Symbol != "" {
				entry.Instruction = "relocation " + relocation.Symbol
			}
			result.Stats.Relocations++
			if boundary, ok := boundaryAt(ensureBoundaries(), relocation.Address); ok {
				entry.FuncAddress = boundary.Address
				entry.FuncName = boundary.Name
			}
			if !add(entry) {
				break
			}
			emit("relocations", uint64(index+1), total, len(result.Refs), false)
		}
		emit("relocations", total, total, len(result.Refs), true)
	}

	if len(targets) > 0 && len(result.Refs) < maxRefs && options.IncludeGOT && artifact.Hints != nil {
		slots := make([]uint64, 0, len(artifact.Hints.GOTRelocs))
		for slot := range artifact.Hints.GOTRelocs {
			slots = append(slots, slot)
		}
		sort.Slice(slots, func(i, j int) bool { return slots[i] < slots[j] })
		total := uint64(len(slots))
		emit("got_plt", 0, total, len(result.Refs), true)
		for index, slot := range slots {
			target := artifact.Hints.GOTRelocs[slot]
			if target == 0 || !targets[target] {
				continue
			}
			entry := Ref{
				From:        slot,
				To:          target,
				Kind:        core.XrefAbsolute,
				RefType:     RefTypeGOTPLT,
				Instruction: "got slot",
				Size:        int(pointerWidth(artifact)),
				Bytes:       readHex(artifact, slot, pointerWidth(artifact)),
				Confidence:  ConfidenceExact,
			}
			if !add(entry) {
				break
			}
			emit("got_plt", uint64(index+1), total, len(result.Refs), false)
		}
		emit("got_plt", total, total, len(result.Refs), true)
	}

	if len(targets) > 0 && len(result.Refs) < maxRefs && options.IncludeDataPointers && artifact.Image != nil {
		width := options.DataPointerWidth
		if width == 0 {
			width = pointerWidth(artifact)
		}
		sections := dataSections(artifact)
		var total uint64
		for _, section := range sections {
			total += section.FileSize / width
		}
		var singleTarget uint64
		hasSingle := len(targets) == 1
		if hasSingle {
			for t := range targets {
				singleTarget = t
			}
		}
		littleEndian := artifact.Target.ByteOrder != core.BigEndian
		var done uint64
		emit("data_pointers", 0, total, len(result.Refs), true)
		for _, section := range sections {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			data, err := artifact.Reader.Bytes(section.FileOffset, section.FileSize)
			if err != nil {
				continue
			}
			limit := uint64(len(data))
			for offset := uint64(0); offset+width <= limit; offset += width {
				var value uint64
				if littleEndian && width == 8 {
					value = binary.LittleEndian.Uint64(data[offset:])
				} else if littleEndian && width == 4 {
					value = uint64(binary.LittleEndian.Uint32(data[offset:]))
				} else {
					value = readPointer(data[offset:offset+width], artifact.Target.ByteOrder)
				}
				done++
				if hasSingle {
					if value != singleTarget {
						continue
					}
				} else if !targets[value] {
					continue
				}
				entry := Ref{
					From:        section.VirtualAddress + offset,
					To:          value,
					Kind:        core.XrefAbsolute,
					RefType:     RefTypeDataPointer,
					Instruction: "pointer",
					Size:        int(width),
					Bytes:       hex.EncodeToString(data[offset : offset+width]),
					Confidence:  ConfidenceHeuristic,
				}
				result.Stats.DataPointers++
				if !add(entry) {
					break
				}
				emit("data_pointers", done, total, len(result.Refs), false)
			}
			emit("data_pointers", done, total, len(result.Refs), false)
			if len(result.Refs) >= maxRefs {
				break
			}
		}
		emit("data_pointers", total, total, len(result.Refs), true)
	}

	sort.Slice(result.Refs, func(i, j int) bool {
		if result.Refs[i].From != result.Refs[j].From {
			return result.Refs[i].From < result.Refs[j].From
		}
		return result.Refs[i].To < result.Refs[j].To
	})
	if options.Discover && len(targets) > 0 && len(result.Refs) == 0 {
		if cancelDisc != nil {
			cancelDisc()
		}
	} else {
		bList := ensureBoundaries()
		result.Boundaries = bList
		attributeReferences(artifact, options, bList, result.Refs)
		if cachedDisc.err != nil {
			result.Diagnostics = append(result.Diagnostics, core.Diagnostic{
				Code:    "xref-boundaries",
				Message: cachedDisc.err.Error(),
			})
		}
		result.Stats.Boundaries = len(bList)
	}
	if len(result.Refs) >= maxRefs {
		result.Diagnostics = append(result.Diagnostics, core.Diagnostic{
			Code:    "xref-limit",
			Message: fmt.Sprintf("stopped after %d references", maxRefs),
		})
	}
	result.Stats.Xrefs = len(result.Refs)
	result.Stats.ElapsedMS = time.Since(started).Milliseconds()
	emit("done", 1, 1, len(result.Refs), true)
	return result, nil
}

func isVariableWidthArch(arch core.Architecture) bool {
	switch arch {
	case core.ArchAMD64, core.Arch386:
		return true
	}
	return false
}

func fixedInsnAlign(arch core.Architecture) uint64 {
	switch arch {
	case core.ArchARM64, core.ArchARM, core.ArchPPC, core.ArchPPC64, core.ArchMIPS, core.ArchMIPS64, core.ArchLOONG64:
		return 4
	case core.ArchRISCV32, core.ArchRISCV64:
		return 2
	}
	return 0
}

func collectCutAddresses(artifact *core.Artifact, window core.Region, boundaries []core.FunctionBoundary) []uint64 {
	winStart := window.Address
	winEnd := window.Address + window.Size
	var addrs []uint64
	if len(boundaries) > 0 {
		for _, b := range boundaries {
			if b.Address > winStart && b.Address < winEnd {
				addrs = append(addrs, b.Address)
			}
		}
	} else if artifact != nil {
		if artifact.Hints != nil {
			for _, a := range artifact.Hints.FunctionStarts {
				if a > winStart && a < winEnd {
					addrs = append(addrs, a)
				}
			}
		}
		if artifact.Image != nil {
			for _, s := range artifact.Image.Symbols {
				if s.Kind == sym.SymbolFunction && !s.Imported && s.Address > winStart && s.Address < winEnd {
					addrs = append(addrs, s.Address)
				}
			}
		}
	}
	if len(addrs) > 1 {
		sort.Slice(addrs, func(i, j int) bool { return addrs[i] < addrs[j] })
		out := addrs[:0]
		for _, a := range addrs {
			if len(out) == 0 || a != out[len(out)-1] {
				out = append(out, a)
			}
		}
		addrs = out
	}
	return addrs
}

func scanWindowParallel(
	ctx context.Context,
	scanner core.XrefScanner,
	artifact *core.Artifact,
	window core.Region,
	reader *core.ByteReader,
	targetFilter map[uint64]bool,
	cutAddrs []uint64,
) ([]core.Xref, error) {
	chunkTarget := uint64(512 << 10)
	if window.Size >= 4<<20 {
		chunkTarget = 256 << 10
	}
	winStart := window.Address
	winEnd := window.Address + window.Size
	align := fixedInsnAlign(artifact.Target.Architecture)

	type scanChunk struct {
		start uint64
		end   uint64
	}
	var chunks []scanChunk
	cur := winStart
	for cur < winEnd {
		next := cur + chunkTarget
		if next >= winEnd {
			chunks = append(chunks, scanChunk{start: cur, end: winEnd})
			break
		}
		chosen := next
		if len(cutAddrs) > 0 {
			pos := sort.Search(len(cutAddrs), func(i int) bool { return cutAddrs[i] >= next })
			best := uint64(0)
			if pos < len(cutAddrs) && cutAddrs[pos]-next <= 64<<10 && cutAddrs[pos] > cur {
				best = cutAddrs[pos]
			} else if pos > 0 && cutAddrs[pos-1] > cur && next-cutAddrs[pos-1] <= 64<<10 {
				best = cutAddrs[pos-1]
			}
			if best != 0 {
				chosen = best
			} else if align > 1 {
				chosen &^= (align - 1)
			}
		} else if align > 1 {
			chosen &^= (align - 1)
		}
		if chosen <= cur {
			chosen = next
		}
		if chosen > winEnd {
			chosen = winEnd
		}
		chunks = append(chunks, scanChunk{start: cur, end: chosen})
		cur = chosen
	}
	if len(chunks) <= 1 || (isVariableWidthArch(artifact.Target.Architecture) && len(cutAddrs) == 0) {
		return scanRegionSafely(ctx, scanner, core.XrefRequest{
			Target:  artifact.Target,
			Address: window.Address,
			Reader:  reader,
			Targets: targetFilter,
		})
	}
	data, err := reader.Bytes(0, window.Size)
	if err != nil {
		return nil, err
	}
	workers := runtime.GOMAXPROCS(0)
	if workers > 16 {
		workers = 16
	}
	if workers > len(chunks) {
		workers = len(chunks)
	}
	results := make([][]core.Xref, len(chunks))
	errs := make([]error, len(chunks))
	var nextChunk int64 = -1
	var mu sync.Mutex
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for {
				if err := ctx.Err(); err != nil {
					return
				}
				mu.Lock()
				nextChunk++
				idx := int(nextChunk)
				mu.Unlock()
				if idx >= len(chunks) {
					return
				}
				ch := chunks[idx]
				relStart := int(ch.start - winStart)
				relEnd := int(ch.end - winStart)
				readEnd := relEnd
				if ch.end < winEnd {
					// Provide a small tail overlap for fixed-width or cross-seam decoding,
					// filtering results strictly back to [ch.start, ch.end).
					readEnd += 16
					if readEnd > len(data) {
						readEnd = len(data)
					}
				}
				sliceData := data[relStart:readEnd]
				cr, cerr := core.NewSliceReader(fmt.Sprintf("%s#chunk%d", artifact.Origin.Name, idx), sliceData)
				if cerr != nil {
					errs[idx] = cerr
					continue
				}
				chunkRefs, rerr := scanRegionSafely(ctx, scanner, core.XrefRequest{
					Target:  artifact.Target,
					Address: ch.start,
					Reader:  cr,
					Targets: targetFilter,
				})
				if rerr != nil {
					errs[idx] = rerr
					continue
				}
				filtered := chunkRefs[:0]
				for _, ref := range chunkRefs {
					if ref.From >= ch.start && ref.From < ch.end {
						filtered = append(filtered, ref)
					}
				}
				results[idx] = filtered
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	total := 0
	for i := range chunks {
		if errs[i] != nil {
			return nil, errs[i]
		}
		total += len(results[i])
	}
	merged := make([]core.Xref, 0, total)
	for i := range chunks {
		merged = append(merged, results[i]...)
	}
	return merged, nil
}

// attributeReferences names the function that contains each hit. The pass runs
// after every source has contributed, so a caller that disables the boundary
// pass still gets an answer when it already owns the boundaries.
func attributeReferences(artifact *core.Artifact, options Options, boundaries []core.FunctionBoundary, refs []Ref) {
	for index := range refs {
		entry := &refs[index]
		if entry.FuncName != "" {
			continue
		}
		if boundary, ok := boundaryAt(boundaries, entry.From); ok {
			entry.FuncAddress = boundary.Address
			entry.FuncName = boundary.Name
			entry.BoundarySource = boundary.Source
			if demangled, ok := sym.DemangledName(entry.FuncName); ok {
				entry.FuncName = demangled
			}
			if entry.FuncName == "" {
				entry.FuncName = fmt.Sprintf("sub_0x%x", boundary.Address)
			}
		}
		if entry.FuncName == "" {
			if window, ok := rangeAt(options.Ranges, entry.From); ok {
				entry.FuncAddress = window.Start
				entry.FuncName = window.Name
				entry.BoundarySource = core.BoundarySymbol
			}
		}
	}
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

func refTypeFor(kind core.XrefKind) RefType {
	switch kind {
	case core.XrefRIPRead, core.XrefRIPWrite, core.XrefRIPAddress:
		return RefTypeRIPRelative
	default:
		return RefTypeAbsolute
	}
}

func mapped(artifact *core.Artifact, address uint64) bool {
	if artifact == nil || artifact.Image == nil {
		return false
	}
	_, ok := artifact.Image.SectionAt(address)
	return ok
}

func sectionName(artifact *core.Artifact, address uint64) string {
	if artifact == nil || artifact.Image == nil {
		return ""
	}
	section, ok := artifact.Image.SectionAt(address)
	if !ok {
		return ""
	}
	return section.Name
}

func pointerWidth(artifact *core.Artifact) uint64 {
	if artifact != nil && artifact.Target.Bits > 0 {
		return uint64(artifact.Target.Bits / 8)
	}
	return 8
}

func readPointer(data []byte, order core.ByteOrder) uint64 {
	switch len(data) {
	case 4:
		if order == core.BigEndian {
			return uint64(binary.BigEndian.Uint32(data))
		}
		return uint64(binary.LittleEndian.Uint32(data))
	case 8:
		if order == core.BigEndian {
			return binary.BigEndian.Uint64(data)
		}
		return binary.LittleEndian.Uint64(data)
	default:
		return 0
	}
}

func readHex(artifact *core.Artifact, address, size uint64) string {
	if artifact == nil || size == 0 {
		return ""
	}
	region, err := artifact.RegionAt(address, size)
	if err != nil {
		return ""
	}
	data, err := artifact.Reader.Bytes(region.Offset, size)
	if err != nil {
		return ""
	}
	return hex.EncodeToString(data)
}

func dataSections(artifact *core.Artifact) []*core.Section {
	result := make([]*core.Section, 0)
	if artifact == nil || artifact.Image == nil {
		return result
	}
	executable := make(map[string]bool)
	for _, info := range artifact.SectionInfos() {
		if info.Executable {
			executable[info.Name] = true
		}
	}
	for index := range artifact.Image.Sections {
		section := &artifact.Image.Sections[index]
		if section.FileSize == 0 || section.VirtualAddress == 0 || executable[section.Name] {
			continue
		}
		if isNonPointerDataSection(section.Name) {
			continue
		}
		result = append(result, section)
	}
	return result
}

// isNonPointerDataSection skips unwind, resource, debug, relocation, and
// symbol-string metadata sections that do not hold runtime data pointers.
func isNonPointerDataSection(name string) bool {
	lower := strings.ToLower(name)
	switch lower {
	case ".reloc", ".rsrc", ".pdata", ".xdata",
		".eh_frame", ".eh_frame_hdr", ".comment",
		".shstrtab", ".strtab", ".symtab", ".dynsym", ".dynstr",
		".gnu.hash", ".hash", ".gnu.version", ".gnu.version_r":
		return true
	}
	if strings.HasPrefix(lower, ".debug") || strings.HasPrefix(lower, ".note") || strings.HasPrefix(lower, ".zdebug") {
		return true
	}
	return false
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

// scanWindows intersects one executable region with the requested ranges. An
// empty range list keeps the whole region.
func scanWindows(region core.Region, ranges []AddressRange) []core.Region {
	if len(ranges) == 0 {
		return []core.Region{region}
	}
	windows := make([]core.Region, 0, len(ranges))
	regionEnd := region.Address + region.Size
	for _, item := range ranges {
		start := item.Start
		if start < region.Address {
			start = region.Address
		}
		end := item.End
		if end > regionEnd {
			end = regionEnd
		}
		if start >= end {
			continue
		}
		windows = append(windows, core.Region{
			Address: start,
			Offset:  region.Offset + (start - region.Address),
			Size:    end - start,
		})
	}
	return windows
}

func rangeAt(ranges []AddressRange, address uint64) (AddressRange, bool) {
	for _, item := range ranges {
		if address >= item.Start && address < item.End {
			return item, true
		}
	}
	return AddressRange{}, false
}

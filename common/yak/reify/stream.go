package reify

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"

	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source"
	ssapass "github.com/yaklang/yaklang/common/yak/reify/core/ssa2source/pass"
	"github.com/yaklang/yaklang/common/yak/reify/loader"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssairtext"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const (
	defaultStreamBatchSize     = 64
	defaultStreamBatchMaxBytes = 128 << 10
	// Sixteen functions per SSA batch balances the ordered output window
	// against per-batch IR/SSA lifetimes. A 64-function default kept too many
	// large batches in flight on 200 MB-class binaries.
	defaultSSABatchSize         = 16
	defaultSSABatchMaxBytes     = 32 << 10
	defaultSummaryBatchSize     = 256
	defaultSummaryBatchMaxBytes = 128 << 10
	defaultSaveBatchSize        = 256
	defaultSaveBatchMaxBytes    = 256 << 10
	heavyBatchBytesThreshold    = 64 << 10
	saveAuxFlushInterval        = 16
	defaultMaxWorkers           = 8
	defaultSSAMaxWorkers        = 8
	maxOrderedWindow            = 32
	streamBufSize               = 256 * 1024
	maxPooledBatchBufCap        = 4 << 20
	largeProjectThreshold       = 16 << 20
)

type funcBatch struct {
	start     int
	end       int
	codeBytes uint64
}

type ssaBatchStats struct {
	funcs    int
	srcFuncs int
	blocks   int
	insts    int
	values   int
}

func buildBatches(boundaries []core.FunctionBoundary, explicitBatchSize, defaultMaxFuncs int, defaultMaxBytes uint64) []funcBatch {
	if len(boundaries) == 0 {
		return nil
	}
	if explicitBatchSize > 0 {
		batches := make([]funcBatch, 0, (len(boundaries)+explicitBatchSize-1)/explicitBatchSize)
		for start := 0; start < len(boundaries); start += explicitBatchSize {
			end := start + explicitBatchSize
			if end > len(boundaries) {
				end = len(boundaries)
			}
			var sum uint64
			for i := start; i < end; i++ {
				sum += boundaries[i].Size
			}
			batches = append(batches, funcBatch{start: start, end: end, codeBytes: sum})
		}
		return batches
	}
	if defaultMaxFuncs < 1 {
		defaultMaxFuncs = 1
	}
	batches := make([]funcBatch, 0, (len(boundaries)+defaultMaxFuncs-1)/defaultMaxFuncs)
	for i := 0; i < len(boundaries); {
		start := i
		var sum uint64
		for i < len(boundaries) && (i-start) < defaultMaxFuncs {
			sz := boundaries[i].Size
			if i > start && defaultMaxBytes > 0 && (sum > defaultMaxBytes || sz > defaultMaxBytes-sum) {
				break
			}
			sum += sz
			i++
		}
		batches = append(batches, funcBatch{start: start, end: i, codeBytes: sum})
	}
	return batches
}

var batchBufPool = sync.Pool{
	New: func() any {
		return new(bytes.Buffer)
	},
}

func acquireBatchBuf() *bytes.Buffer {
	buf := batchBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	return buf
}

func releaseBatchBuf(buf *bytes.Buffer) {
	if buf == nil || buf.Cap() > maxPooledBatchBufCap {
		return
	}
	buf.Reset()
	batchBufPool.Put(buf)
}

// StreamHeader carries metadata available before LiftStream emits representation bytes.
type StreamHeader struct {
	Mode          Mode
	Target        core.Target
	Parser        *core.ParserInfo
	Region        core.Region
	BoundaryStats *core.BoundaryStats
	Language      *core.LanguageReport
}

// StreamResult summarizes a completed streaming lift.
type StreamResult struct {
	Mode          Mode
	Target        core.Target
	Parser        *core.ParserInfo
	Region        core.Region
	Instructions  int
	Diagnostics   []core.Diagnostic
	BoundaryStats *core.BoundaryStats
	Language      *core.LanguageReport
	Functions     int
	Blocks        int
	Values        int
	Plan          *ExecutionPlan
}

// SaveResult summarizes a chunked lift-and-persist operation into ssadb.
type SaveResult struct {
	Parser        *core.ParserInfo
	Region        core.Region
	Functions     int
	Blocks        int
	Instructions  int
	Values        int
	Diagnostics   []core.Diagnostic
	BoundaryStats *core.BoundaryStats
	ProgramName   string
}

// LiftStream lifts path in bounded-memory batches and writes the requested
// representation directly into w without buffering the full program or text.
func LiftStream(ctx context.Context, path string, w io.Writer, options ...Option) (*StreamResult, error) {
	if w == nil {
		return nil, fmt.Errorf("lift stream: nil writer")
	}
	settings := config(options)
	if !settings.Mode.Valid() || settings.Mode == ModeAll {
		return nil, fmt.Errorf("lift stream: unsupported mode %q", settings.Mode)
	}
	if settings.Size != "" && settings.Address == "" {
		return nil, fmt.Errorf("lift: --size requires --address")
	}
	if settings.Mode == ModeSSAIR || settings.Mode == ModeSource {
		if err := validateSSAPasses(settings.SSAPasses); err != nil {
			return nil, err
		}
	}
	format, err := resolveFormat(settings.Format)
	if err != nil {
		return nil, err
	}
	artifact, err := loader.Default.OpenFileAs(ctx, path, format, buildLoadOptions(settings))
	if err != nil {
		return nil, err
	}
	defer func() { _ = artifact.Close() }()

	asmOptions, err := buildASMOptions(artifact, settings)
	if err != nil {
		return nil, err
	}
	boundaries, stats, err := asm2lowir.DiscoverContext(ctx, artifact, asmOptions...)
	if err != nil {
		return nil, err
	}
	if len(boundaries) == 0 {
		return nil, fmt.Errorf("asm2lowir: no function boundaries")
	}

	region := displayRegion(artifact, settings)
	if settings.Mode != ModeASM {
		if r := boundariesRegion(boundaries); r.Size > 0 {
			region = r
		}
	}

	parserInfo := ParserInfo(artifact)
	res := &StreamResult{
		Mode:          settings.Mode,
		Target:        artifact.Target,
		Parser:        parserInfo,
		Region:        region,
		BoundaryStats: &stats,
		Language:      artifact.Language,
	}
	if settings.Mode != ModeASM {
		res.Diagnostics = append(res.Diagnostics, languageLimitDiagnostics(artifact)...)
	}

	header := StreamHeader{
		Mode:          settings.Mode,
		Target:        artifact.Target,
		Parser:        parserInfo,
		Region:        region,
		BoundaryStats: &stats,
		Language:      artifact.Language,
	}
	bw := bufio.NewWriterSize(w, streamBufSize)
	headerWritten := false
	emitHeader := func() error {
		if headerWritten {
			return nil
		}
		headerWritten = true
		if settings.BeforeStream != nil {
			if err := settings.BeforeStream(bw, header); err != nil {
				return err
			}
			return bw.Flush()
		}
		return nil
	}

	workers := resolveWorkers(settings.Workers, defaultMaxWorkers)
	if settings.Mode == ModeSSAIR || settings.Mode == ModeSource {
		workers = resolveWorkers(settings.Workers, defaultSSAMaxWorkers)
	}

	switch settings.Mode {
	case ModeASM:
		if err := streamASM(ctx, bw, emitHeader, artifact, boundaries, asmOptions, workers, settings.BatchSize, settings.Progress, res); err != nil {
			return nil, err
		}
	case ModeLowIR:
		if err := streamLowIR(ctx, bw, emitHeader, artifact, boundaries, asmOptions, workers, settings.BatchSize, settings.SkipText, settings.Progress, res); err != nil {
			return nil, err
		}
	case ModeSSAIR, ModeSource:
		if err := streamSSAOrSource(ctx, bw, emitHeader, artifact, boundaries, asmOptions, settings, workers, res); err != nil {
			return nil, err
		}
	}

	if err := bw.Flush(); err != nil {
		return nil, err
	}
	if len(boundaries) > 1 {
		res.Diagnostics = FilterCrossFunctionDiagnostics(res.Diagnostics)
	}
	return res, nil
}

// Save lifts path in bounded-memory batches using YakSSA compile units, saving
// each finished batch into stagedName in ssadb and releasing its bodies before
// starting the next batch.
func Save(ctx context.Context, path, stagedName string, options ...Option) (*SaveResult, error) {
	settings := config(options)
	format, err := resolveFormat(settings.Format)
	if err != nil {
		return nil, err
	}
	artifact, err := loader.Default.OpenFileAs(ctx, path, format, buildLoadOptions(settings))
	if err != nil {
		return nil, err
	}
	defer func() { _ = artifact.Close() }()
	return SaveArtifact(ctx, artifact, stagedName, options...)
}

// SaveArtifact saves SSA for an artifact the caller already opened. The
// artifact must stay open for the duration of the call, and the caller keeps
// ownership: SaveArtifact never reopens the source path. This is the entry
// point for callers that verified a file fingerprint through an open handle.
func SaveArtifact(ctx context.Context, artifact *core.Artifact, stagedName string, options ...Option) (*SaveResult, error) {
	if artifact == nil {
		return nil, fmt.Errorf("save: nil artifact")
	}
	if stagedName == "" {
		return nil, fmt.Errorf("save: empty staged program name")
	}
	settings := config(options)
	if settings.Size != "" && settings.Address == "" {
		return nil, fmt.Errorf("save: --size requires --address")
	}
	if err := validateSSAPasses(settings.SSAPasses); err != nil {
		return nil, err
	}
	if settings.Format != "" {
		format, err := resolveFormat(settings.Format)
		if err != nil {
			return nil, err
		}
		if artifact.Format != format {
			return nil, fmt.Errorf("save: artifact format %s does not match forced format %s", artifact.Format, format)
		}
	}

	asmOptions, err := buildASMOptions(artifact, settings)
	if err != nil {
		return nil, err
	}
	boundaries, stats, err := asm2lowir.DiscoverContext(ctx, artifact, asmOptions...)
	if err != nil {
		return nil, err
	}
	if len(boundaries) == 0 {
		return nil, fmt.Errorf("asm2lowir: no function boundaries")
	}

	region := displayRegion(artifact, settings)
	if r := boundariesRegion(boundaries); r.Size > 0 {
		region = r
	}

	batches := buildBatches(boundaries, settings.BatchSize, defaultSaveBatchSize, defaultSaveBatchMaxBytes)
	workers := resolveWorkers(settings.Workers, defaultSSAMaxWorkers)
	totalBatches := len(batches)
	stringAt := stringAtFunc(artifact)
	baseConvertOpts := buildBaseConvertOptions(artifact, settings, ModeSSAIR)

	var summary *ssapass.ProgramSummary
	if !settings.Fast && totalBatches > 1 && ssapass.HasInterproceduralPass(settings.SSAPasses) {
		summaryBatches := buildBatches(boundaries, settings.BatchSize, defaultSummaryBatchSize, defaultSummaryBatchMaxBytes)
		var err error
		summary, err = buildProgramSummary(ctx, artifact, boundaries, summaryBatches, asmOptions, baseConvertOpts, workers, settings.Progress)
		if err != nil {
			return nil, err
		}
	}

	cfg, err := ssaconfig.New(
		ssaconfig.ModeSSACompile,
		ssaconfig.WithSetProgramName(stagedName),
		ssaconfig.WithContext(ctx),
	)
	if err != nil {
		return nil, fmt.Errorf("save: invalid program config: %w", err)
	}
	cfg.SetCompileUnitSplit(true)
	projectBytes := artifact.Origin.Size
	if len(boundaries) > defaultSaveBatchSize && projectBytes < largeProjectThreshold {
		projectBytes = largeProjectThreshold
	}
	if projectBytes > 0 {
		cfg.SetCompileProjectBytes(projectBytes)
	}
	program := ssa.NewProgram(cfg, ssa.ProgramCacheDBWrite, ssa.Application, &filesys.LocalFs{}, "", 0)
	program.Language = ssaconfig.C

	saved := false
	defer func() {
		if !saved && program != nil {
			if program.Cache != nil && !program.Cache.IsClosed() {
				program.Cache.CloseWithoutSave()
			}
			_ = program.Close()
		}
	}()

	convertOptions := append([]lowir2ssa.Option(nil), baseConvertOpts...)
	convertOptions = append(convertOptions, lowir2ssa.WithProgramName(stagedName), lowir2ssa.WithProgramCache(ssa.ProgramCacheDBWrite))

	res := &SaveResult{
		Parser:        ParserInfo(artifact),
		Region:        region,
		BoundaryStats: &stats,
		ProgramName:   stagedName,
		Diagnostics:   languageLimitDiagnostics(artifact),
	}

	var prefetched <-chan savePrefetchItem
	var stopPrefetch func()
	if totalBatches > 1 && workers > 1 {
		prefetched, stopPrefetch = startSavePrefetch(ctx, artifact, boundaries, batches, asmOptions, workers)
		defer stopPrefetch()
	}

	nextID := core.FunctionID(1)
	for b := 0; b < totalBatches; b++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		batch := batches[b]
		unitKey := fmt.Sprintf("reify-batch-%d", b)
		program.BeginCompileUnit(unitKey)
		program.Cache.DisableInstructionSpill()

		var parsed *asm2lowir.Result
		var parseErr error
		if prefetched != nil {
			select {
			case item, ok := <-prefetched:
				if !ok {
					parseErr = ctx.Err()
					if parseErr == nil {
						parseErr = fmt.Errorf("save: prefetch closed unexpectedly at batch %d", b)
					}
				} else {
					parsed, parseErr = item.parsed, item.err
				}
			case <-ctx.Done():
				parseErr = ctx.Err()
			}
			if parseErr == nil && parsed != nil && parsed.IR != nil && nextID != core.FunctionID(batch.start+1) {
				// Keep sequential FunctionID assignment contiguous if an earlier batch produced 0 functions.
				for idx := range parsed.IR.Functions {
					parsed.IR.Functions[idx].ID = nextID + core.FunctionID(idx)
				}
			}
		} else {
			parsed, parseErr = asm2lowir.ParseBatch(ctx, artifact, boundaries, batch.start, batch.end, nextID, asmOptions...)
		}
		if parseErr != nil {
			program.Cache.EnableInstructionSpill()
			program.EndCompileUnit()
			return nil, parseErr
		}
		res.Diagnostics = append(res.Diagnostics, parsed.Diagnostics...)
		if len(parsed.IR.Functions) == 0 {
			program.Cache.EnableInstructionSpill()
			program.EndCompileUnit()
			continue
		}
		res.Functions += len(parsed.IR.Functions)
		res.Blocks += countBlocks(parsed.IR)
		res.Instructions += countInstructions(parsed.IR)
		res.Values += countValues(parsed.IR)
		nextID += core.FunctionID(len(parsed.IR.Functions))

		funcs, convDiags, err := lowir2ssa.ConvertInto(ctx, program, parsed.IR, convertOptions...)
		parsed = nil
		if err != nil {
			program.Cache.EnableInstructionSpill()
			program.EndCompileUnit()
			return nil, err
		}
		res.Diagnostics = append(res.Diagnostics, convDiags...)

		if totalBatches == 1 && summary == nil {
			if err := applySSAPasses(ctx, program, artifact, settings.SSAPasses); err != nil {
				program.Cache.EnableInstructionSpill()
				program.EndCompileUnit()
				return nil, err
			}
		} else {
			activeSummary := summary
			if activeSummary == nil {
				activeSummary = ssapass.NewProgramSummary()
				activeSummary.Finalize()
			}
			if err := activeSummary.ApplyFunctions(funcs, stringAt, settings.SSAPasses...); err != nil {
				program.Cache.EnableInstructionSpill()
				program.EndCompileUnit()
				return nil, err
			}
		}
		ssa2source.AnnotateFunctions(funcs, artifact)
		program.FlushFunctions(funcs)
		program.Cache.EnableInstructionSpill()
		program.EndCompileUnit()

		program.DetachFinishedFunctionBodyScopes()
		program.Cache.FlushCompileUnit(unitKey)
		program.Cache.FlushInstructionSaver()
		program.ReleasePersistedOrdinaryValues()
		pressured := program.CheckMemoryPressure(b+1, totalBatches)
		if pressured || (b+1)%saveAuxFlushInterval == 0 || b+1 == totalBatches {
			program.Cache.FlushAuxSavers()
			program.Cache.FlushInstructionSaver()
			program.ReleasePersistedOrdinaryValues()
			program.ReleaseSettledIndexes()
		}
		reportProgress(settings.Progress, "save", b+1, totalBatches)
	}

	if res.Functions == 0 {
		return nil, fmt.Errorf("no instructions recovered from function boundaries")
	}
	if len(boundaries) > 1 {
		res.Diagnostics = FilterCrossFunctionDiagnostics(res.Diagnostics)
	}
	if err := program.SaveFlushedToDatabase(); err != nil {
		return nil, err
	}
	saved = true
	return res, nil
}

func streamASM(ctx context.Context, w io.Writer, emitHeader func() error, artifact *core.Artifact, boundaries []core.FunctionBoundary, asmOptions []asm2lowir.Option, workers, explicitBatchSize int, progress func(ProgressInfo), res *StreamResult) error {
	batches := buildBatches(boundaries, explicitBatchSize, defaultStreamBatchSize, defaultStreamBatchMaxBytes)
	type asmChunk struct {
		text  string
		insts int
		diags []core.Diagnostic
	}
	err := runOrderedBatches(ctx, batches, workers, maxOrderedWindow, 0,
		func(batchCtx context.Context, b int) (asmChunk, error) {
			batch := batches[b]
			dis, err := asm2lowir.DisassembleBatch(batchCtx, artifact, boundaries, batch.start, batch.end, asmOptions...)
			if err != nil {
				return asmChunk{}, err
			}
			return asmChunk{text: dis.Text, insts: dis.Instructions, diags: dis.Diagnostics}, nil
		},
		func(b int, chunk asmChunk) error {
			reportProgress(progress, string(ModeASM), b+1, len(batches))
			res.Instructions += chunk.insts
			res.Diagnostics = append(res.Diagnostics, chunk.diags...)
			if chunk.insts == 0 && res.Instructions == 0 && len(batches) == 1 {
				return nil
			}
			if err := emitHeader(); err != nil {
				return err
			}
			_, err := io.WriteString(w, chunk.text)
			return err
		},
	)
	if err != nil {
		return err
	}
	if res.Instructions == 0 {
		return fmt.Errorf("no instructions recovered from function boundaries")
	}
	return nil
}

func streamLowIR(ctx context.Context, w io.Writer, emitHeader func() error, artifact *core.Artifact, boundaries []core.FunctionBoundary, asmOptions []asm2lowir.Option, workers, explicitBatchSize int, skipText bool, progress func(ProgressInfo), res *StreamResult) error {
	batches := buildBatches(boundaries, explicitBatchSize, defaultStreamBatchSize, defaultStreamBatchMaxBytes)
	type lowirChunk struct {
		header string
		body   *bytes.Buffer
		funcs  int
		blocks int
		insts  int
		values int
		diags  []core.Diagnostic
	}
	headerPrinted := false
	err := runOrderedBatches(ctx, batches, workers, maxOrderedWindow, 0,
		func(batchCtx context.Context, b int) (*lowirChunk, error) {
			batch := batches[b]
			parsed, err := asm2lowir.ParseBatch(batchCtx, artifact, boundaries, batch.start, batch.end, core.FunctionID(batch.start+1), asmOptions...)
			if err != nil {
				return nil, err
			}
			chunk := &lowirChunk{diags: parsed.Diagnostics}
			if parsed.IR == nil || len(parsed.IR.Functions) == 0 {
				return chunk, nil
			}
			chunk.funcs = len(parsed.IR.Functions)
			chunk.blocks = countBlocks(parsed.IR)
			chunk.insts = countInstructions(parsed.IR)
			chunk.values = countValues(parsed.IR)
			if skipText {
				return chunk, nil
			}

			var hdr bytes.Buffer
			if err := lowirtext.FormatHeaderTo(&hdr, parsed.IR); err != nil {
				return nil, err
			}
			chunk.header = hdr.String()

			buf := acquireBatchBuf()
			for _, fn := range parsed.IR.Functions {
				if err := lowirtext.FormatFunctionTo(buf, fn); err != nil {
					releaseBatchBuf(buf)
					return nil, err
				}
			}
			chunk.body = buf
			return chunk, nil
		},
		func(b int, chunk *lowirChunk) error {
			if chunk.body != nil {
				defer releaseBatchBuf(chunk.body)
			}
			reportProgress(progress, string(ModeLowIR), b+1, len(batches))
			res.Diagnostics = append(res.Diagnostics, chunk.diags...)
			if chunk.funcs == 0 {
				return nil
			}
			res.Functions += chunk.funcs
			res.Blocks += chunk.blocks
			res.Instructions += chunk.insts
			res.Values += chunk.values
			if !headerPrinted {
				if err := emitHeader(); err != nil {
					return err
				}
				if _, err := io.WriteString(w, chunk.header); err != nil {
					return err
				}
				headerPrinted = true
			}
			if chunk.body != nil && chunk.body.Len() > 0 {
				_, err := chunk.body.WriteTo(w)
				return err
			}
			return nil
		},
	)
	if err != nil {
		return err
	}
	if res.Functions == 0 {
		return fmt.Errorf("no instructions recovered from function boundaries")
	}
	return nil
}

// compileSingleBatch converts an already-decoded unit and runs its SSA passes
// once. Lift (including focused C source) and the single-batch stream use this
// path without a whole-image summary. Rendering stays with the caller: stream
// pseudocode and C source have different contracts.
func compileSingleBatch(ctx context.Context, artifact *core.Artifact, ir *core.LowIR, passes []string, options []lowir2ssa.Option) (*lowir2ssa.Result, error) {
	conv, err := lowir2ssa.Convert(ctx, ir, options...)
	if err != nil {
		return nil, err
	}
	if err := applySSAPasses(ctx, conv.Program, artifact, passes); err != nil {
		if cache := conv.Program.Cache; cache != nil && !cache.IsClosed() {
			cache.CloseWithoutSave()
		}
		return nil, err
	}
	if err := ssa2source.AnnotateArtifactContext(ctx, conv.Program, artifact); err != nil {
		if cache := conv.Program.Cache; cache != nil && !cache.IsClosed() {
			cache.CloseWithoutSave()
		}
		return nil, err
	}
	return conv, nil
}

// lowIRBatchStats records the counts Pass 2 reports for a prefetched batch.
func lowIRBatchStats(ir *core.LowIR) ssaBatchStats {
	if ir == nil {
		return ssaBatchStats{}
	}
	return ssaBatchStats{
		funcs:    len(ir.Functions),
		srcFuncs: countSourceFunctions(ir),
		blocks:   countBlocks(ir),
		insts:    countInstructions(ir),
		values:   countValues(ir),
	}
}

func streamSSAOrSource(ctx context.Context, w io.Writer, emitHeader func() error, artifact *core.Artifact, boundaries []core.FunctionBoundary, asmOptions []asm2lowir.Option, settings Config, workers int, res *StreamResult) error {
	batches := buildBatches(boundaries, settings.BatchSize, defaultSSABatchSize, defaultSSABatchMaxBytes)
	totalBatches := len(batches)
	plan := buildExecutionPlan(settings, true, totalBatches > 1)
	res.Plan = &plan
	if len(plan.Diagnostics) > 0 {
		res.Diagnostics = append(res.Diagnostics, plan.Diagnostics...)
	}
	stringAt := stringAtFunc(artifact)
	baseConvertOpts := buildBaseConvertOptions(artifact, settings, settings.Mode)

	// Fast path when everything fits in one batch: skip Pass 1 completely.
	if totalBatches == 1 {
		parsed, err := asm2lowir.ParseBatch(ctx, artifact, boundaries, 0, len(boundaries), 1, asmOptions...)
		if err != nil {
			return err
		}
		res.Diagnostics = append(res.Diagnostics, parsed.Diagnostics...)
		if len(parsed.IR.Functions) == 0 {
			return fmt.Errorf("no instructions recovered from function boundaries")
		}
		sourceFuncs := countSourceFunctions(parsed.IR)
		res.Blocks = countBlocks(parsed.IR)
		res.Instructions = countInstructions(parsed.IR)
		res.Values = countValues(parsed.IR)
		if settings.Mode == ModeSource {
			res.Functions = sourceFuncs
		} else {
			res.Functions = len(parsed.IR.Functions)
		}
		conv, err := compileSingleBatch(ctx, artifact, parsed.IR, settings.SSAPasses, buildBaseConvertOptions(artifact, settings, settings.Mode))
		if err != nil {
			return err
		}
		defer func() {
			if conv.Program != nil && conv.Program.Cache != nil && !conv.Program.Cache.IsClosed() {
				conv.Program.Cache.CloseWithoutSave()
			}
		}()
		res.Diagnostics = append(res.Diagnostics, conv.Diagnostics...)
		if err := emitHeader(); err != nil {
			return err
		}
		if settings.SkipText {
			return nil
		}
		if settings.Mode == ModeSSAIR {
			return ssairtext.FormatProgramTo(w, conv.Program)
		}
		return ssa2source.RenderTo(ctx, w, conv.Program)
	}

	var summary *ssapass.ProgramSummary
	type preparedBatch struct {
		conv        *lowir2ssa.Result
		stats       ssaBatchStats
		diagnostics []core.Diagnostic
	}
	prepare := func(ctx context.Context, b int) (preparedBatch, error) {
		batch := batches[b]
		parsed, err := asm2lowir.ParseBatch(ctx, artifact, boundaries, batch.start, batch.end, core.FunctionID(batch.start+1), asmOptions...)
		if err != nil {
			return preparedBatch{}, err
		}
		item := preparedBatch{diagnostics: parsed.Diagnostics}
		if len(parsed.IR.Functions) == 0 {
			return item, nil
		}
		item.stats = lowIRBatchStats(parsed.IR)
		item.conv, err = lowir2ssa.Convert(ctx, parsed.IR, baseConvertOpts...)
		return item, err
	}
	type prefetchSlot struct {
		claimed atomic.Bool
		ready   chan struct{}
		item    preparedBatch
	}
	var prefetched []prefetchSlot
	var prefetchSlots chan struct{}
	var prefetchDone chan struct{}
	var prefetchErr error
	var prefetchWG sync.WaitGroup
	prefetchWindow := 16
	// One renderer rarely catches up with a long queue of converted SSA
	// graphs. Keep a short head start while the summary is being collected.
	if workers == 1 {
		prefetchWindow = 4
	} else if workers >= 4 {
		prefetchWindow = 32
	}
	if !settings.Fast && ssapass.HasInterproceduralPass(settings.SSAPasses) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if totalBatches >= 4 {
			if err := emitHeader(); err != nil {
				return err
			}
		}
		prefetched = make([]prefetchSlot, len(batches))
		prefetchSlots = make(chan struct{}, prefetchWindow)
		prefetchDone = make(chan struct{})
		for i := range prefetched {
			prefetched[i].ready = make(chan struct{})
		}
		prefetchCtx, cancelPrefetch := context.WithCancel(ctx)
		summaryBatches := buildBatches(boundaries, settings.BatchSize, defaultSummaryBatchSize, defaultSummaryBatchMaxBytes)

		// Use the existing prefetch worker to decode the next summary
		// batch while the single SSA worker converts the current one.
		// A rendezvous limits lookahead to one part of a LowIR batch.
		var ahead chan summaryInput
		if workers == 1 && len(summaryBatches) > 1 {
			ahead = make(chan summaryInput)
		}
		prefetchWG.Add(1)
		defer func() {
			cancelPrefetch()
			prefetchWG.Wait()
			for i := range prefetched {
				p := prefetched[i].item.conv
				if p != nil && p.Program != nil && p.Program.Cache != nil && !p.Program.Cache.IsClosed() {
					p.Program.Cache.CloseWithoutSave()
				}
				prefetched[i].item.conv = nil
			}
		}()
		go func() {
			defer prefetchWG.Done()
			fail := func(err error) {
				prefetchErr = err
				close(prefetchDone)
			}

			if ahead != nil {
				if err := prefetchSummary(prefetchCtx, artifact, boundaries, summaryBatches, asmOptions, baseConvertOpts, summaryPartBytes, ahead); err != nil {
					fail(err)
					return
				}
			}
			for b := range batches {
				select {
				case prefetchSlots <- struct{}{}:
				case <-prefetchCtx.Done():
					fail(prefetchCtx.Err())
					return
				}
				slot := &prefetched[b]
				if !slot.claimed.CompareAndSwap(false, true) {
					<-prefetchSlots
					continue
				}
				item, err := prepare(prefetchCtx, b)
				if err != nil {
					fail(err)
					return
				}
				slot.item = item
				close(slot.ready)
				if item.conv == nil {
					<-prefetchSlots
				}
			}
		}()

		var err error
		if ahead != nil {
			summary, err = collectPrefetchedSummary(ctx, len(summaryBatches), ahead, settings.Progress)
		} else {
			summary, err = buildProgramSummary(ctx, artifact, boundaries, summaryBatches, asmOptions, baseConvertOpts, workers, settings.Progress)
		}
		if err != nil {
			return err
		}
	}

	if err := emitHeader(); err != nil {
		return err
	}
	seenExterns := make(map[string]bool)
	if settings.Mode == ModeSSAIR && summary != nil && len(summary.Externs) > 0 {
		externs := make([]string, 0, len(summary.Externs))
		for name := range summary.Externs {
			externs = append(externs, name)
			seenExterns[name] = true
		}
		sort.Strings(externs)
		for _, name := range externs {
			if _, err := fmt.Fprintf(w, "extern %s\n", name); err != nil {
				return err
			}
		}
	}

	type renderedBatch struct {
		body    *bytes.Buffer
		externs []string
		ssaBatchStats
		diagnostics []core.Diagnostic
	}

	orderedWindow := maxOrderedWindow
	if prefetched != nil {
		orderedWindow = prefetchWindow
	}
	err := runOrderedBatches(ctx, batches, workers, orderedWindow, heavyBatchBytesThreshold,
		func(batchCtx context.Context, b int) (*renderedBatch, error) {
			// If the producer is still converting an earlier batch, a free
			// renderer can prepare its own. Keep the same worker limit and
			// publish exactly one result for each batch, in input order.
			var item preparedBatch
			if prefetched != nil && !prefetched[b].claimed.CompareAndSwap(false, true) {
				slot := &prefetched[b]
				select {
				case <-batchCtx.Done():
					return nil, batchCtx.Err()
				case <-slot.ready:
				case <-prefetchDone:
					return nil, prefetchErr
				case <-batchCtx.Done():
					return nil, batchCtx.Err()
				}
				item = slot.item
				slot.item = preparedBatch{}
				if item.conv != nil {
					<-prefetchSlots
				}
			} else {
				var err error
				item, err = prepare(batchCtx, b)
				if err != nil {
					return nil, err
				}
			}
			chunk := &renderedBatch{diagnostics: item.diagnostics}
			conv := item.conv
			if conv == nil {
				return chunk, nil
			}
			chunk.ssaBatchStats = item.stats
			// Preserve the diagnostic policy of the two-pass pipeline regardless
			// of which goroutine happened to prepare this batch.
			if prefetched == nil {
				chunk.diagnostics = append(chunk.diagnostics, conv.Diagnostics...)
			}
			defer func() {
				if conv != nil && conv.Program != nil && conv.Program.Cache != nil && !conv.Program.Cache.IsClosed() {
					conv.Program.Cache.CloseWithoutSave()
				}
			}()

			var funcs []*ssa.Function
			var batchExterns []string
			conv.Program.Funcs.ForEach(func(name string, fn *ssa.Function) bool {
				if fn == nil {
					return true
				}
				if fn.IsExtern() {
					if summary == nil && settings.Mode == ModeSSAIR {
						batchExterns = append(batchExterns, name)
					}
					return true
				}
				funcs = append(funcs, fn)
				return true
			})
			chunk.externs = batchExterns

			activeSummary := summary
			if activeSummary == nil {
				activeSummary = ssapass.NewProgramSummary()
				activeSummary.Finalize()
			}
			if err := activeSummary.ApplyFunctions(funcs, stringAt, settings.SSAPasses...); err != nil {
				return nil, err
			}
			ssa2source.AnnotateFunctions(funcs, artifact)
			if settings.SkipText {
				return chunk, nil
			}

			buf := acquireBatchBuf()
			for _, fn := range funcs {
				if err := batchCtx.Err(); err != nil {
					releaseBatchBuf(buf)
					return nil, err
				}
				if settings.Mode == ModeSSAIR {
					if err := ssairtext.FormatTo(buf, fn); err != nil {
						releaseBatchBuf(buf)
						return nil, err
					}
				} else {
					if err := ssa2source.RenderFunctionTo(buf, fn); err != nil {
						releaseBatchBuf(buf)
						return nil, err
					}
				}
			}
			chunk.body = buf
			return chunk, nil
		},
		func(b int, chunk *renderedBatch) error {
			if chunk.body != nil {
				defer releaseBatchBuf(chunk.body)
			}
			reportProgress(settings.Progress, string(settings.Mode), b+1, totalBatches)
			res.Diagnostics = append(res.Diagnostics, chunk.diagnostics...)
			if settings.Mode == ModeSource {
				res.Functions += chunk.srcFuncs
			} else {
				res.Functions += chunk.funcs
			}
			res.Blocks += chunk.blocks
			res.Instructions += chunk.insts
			res.Values += chunk.values
			if len(chunk.externs) > 0 {
				sort.Strings(chunk.externs)
				for _, name := range chunk.externs {
					if seenExterns[name] {
						continue
					}
					seenExterns[name] = true
					if _, err := fmt.Fprintf(w, "extern %s\n", name); err != nil {
						return err
					}
				}
			}
			if chunk.body != nil && chunk.body.Len() > 0 {
				_, err := chunk.body.WriteTo(w)
				return err
			}
			return nil
		},
	)
	if err != nil {
		return err
	}
	prefetchWG.Wait()
	if prefetchErr != nil {
		return prefetchErr
	}
	if res.Functions == 0 && res.Blocks == 0 {
		return fmt.Errorf("no instructions recovered from function boundaries")
	}
	return nil
}

type savePrefetchItem struct {
	parsed *asm2lowir.Result
	err    error
}

func startSavePrefetch(ctx context.Context, artifact *core.Artifact, boundaries []core.FunctionBoundary, batches []funcBatch, asmOptions []asm2lowir.Option, workers int) (<-chan savePrefetchItem, func()) {
	pCtx, cancel := context.WithCancel(ctx)
	ready := make(chan savePrefetchItem)

	prefetchWorkers := workers
	if prefetchWorkers > 2 {
		prefetchWorkers = 2
	}
	windowSem := make(chan struct{}, prefetchWorkers)
	slots := make([]chan savePrefetchItem, len(batches))
	for i := range slots {
		slots[i] = make(chan savePrefetchItem, 1)
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for b, batch := range batches {
			select {
			case windowSem <- struct{}{}:
			case <-pCtx.Done():
				return
			}
			wg.Add(1)
			go func(idx int, bt funcBatch) {
				defer wg.Done()
				parsed, err := asm2lowir.ParseBatch(pCtx, artifact, boundaries, bt.start, bt.end, core.FunctionID(bt.start+1), asmOptions...)
				slots[idx] <- savePrefetchItem{parsed: parsed, err: err}
			}(b, batch)
		}
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(ready)
		for b := range batches {
			var item savePrefetchItem
			select {
			case item = <-slots[b]:
			case <-pCtx.Done():
				return
			}
			select {
			case ready <- item:
				<-windowSem
			case <-pCtx.Done():
				<-windowSem
				return
			}
			if item.err != nil {
				return
			}
		}
	}()

	stop := func() {
		cancel()
		wg.Wait()
	}
	return ready, stop
}

// Limit decoded instructions waiting for SSA without changing the
// function groups used by call resolution, type inference and progress.
const summaryPartBytes = 16 << 10

type summaryInput struct {
	part *lowir2ssa.PreparedPart
	last bool
	err  error
}

func prefetchSummary(ctx context.Context, artifact *core.Artifact, boundaries []core.FunctionBoundary, batches []funcBatch, asmOptions []asm2lowir.Option, options []lowir2ssa.Option, maxBytes uint64, ready chan<- summaryInput) error {

	for _, batch := range batches {
		nextID := core.FunctionID(batch.start + 1)
		var defaults core.ArchFacts
		var pending []core.Function
		for _, span := range buildBatches(boundaries[batch.start:batch.end], 0, batch.end-batch.start, maxBytes) {
			start, end := batch.start+span.start, batch.start+span.end
			parsed, err := asm2lowir.ParseBatch(ctx, artifact, boundaries, start, end, nextID, asmOptions...)
			item := summaryInput{last: end == batch.end, err: err}
			if err == nil {
				ir := parsed.IR
				nextID += core.FunctionID(len(ir.Functions))
				// ParseBatch chooses the first nonempty frame for the whole
				// batch. Wait for that frame before normalizing earlier functions.
				if defaults.Frame.StackPointer == "" {
					defaults = ir.Facts()
					if pending != nil {
						ir.Functions = append(pending, ir.Functions...)
					}
					if defaults.Frame.StackPointer == "" && !item.last {
						pending = ir.Functions
						continue
					}
					pending = nil
				} else {
					ir.Frame, ir.Registers, ir.Canary = defaults.Frame, defaults.Registers, defaults.Canary
				}
				if len(ir.Functions) > 0 {
					item.part, item.err = lowir2ssa.PreparePart(ctx, ir, options...)
				}
			}
			select {
			case ready <- item:
			case <-ctx.Done():
				return ctx.Err()
			}
			if item.err != nil {
				return item.err
			}
		}
	}
	return nil
}

func collectPrefetchedSummary(ctx context.Context, total int, ready <-chan summaryInput, progress func(ProgressInfo)) (*ssapass.ProgramSummary, error) {

	summary := ssapass.NewProgramSummary()
	for b := 0; b < total; b++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var last bool
		next := func() (*lowir2ssa.PreparedPart, error) {
			for !last {
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case item := <-ready:
					last = item.last
					if item.err != nil || item.part != nil {
						return item.part, item.err
					}
				}
			}
			return nil, nil
		}
		first, err := next()
		if err != nil {
			return nil, err
		}
		if first != nil {
			conv, err := first.Convert(ctx, next)
			if err != nil {
				return nil, err
			}
			summary.CollectProgram(conv.Program)
		}
		reportProgress(progress, "summary", b+1, total)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	summary.Finalize()
	return summary, nil
}

func buildProgramSummary(ctx context.Context, artifact *core.Artifact, boundaries []core.FunctionBoundary, batches []funcBatch, asmOptions []asm2lowir.Option, baseConvertOpts []lowir2ssa.Option, workers int, progress func(ProgressInfo)) (*ssapass.ProgramSummary, error) {
	if len(batches) == 0 {
		summary := ssapass.NewProgramSummary()
		summary.Finalize()
		return summary, nil
	}
	if workers < 1 {
		workers = 1
	}
	if workers > len(batches) {
		workers = len(batches)
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobs := make(chan int)
	heavyLimit := workers
	if heavyLimit > 2 {
		heavyLimit = 2
	}
	var heavySem chan struct{}
	if heavyLimit < workers {
		heavySem = make(chan struct{}, heavyLimit)
	}

	summary := ssapass.NewProgramSummary()
	completedCount := 0
	var mu sync.Mutex
	var errOnce sync.Once
	var firstErr error
	setErr := func(err error) {
		errOnce.Do(func() {
			firstErr = err
			cancel()
		})
	}

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for b := range jobs {
				if runCtx.Err() != nil {
					continue
				}
				batch := batches[b]
				isHeavy := heavySem != nil && batch.codeBytes >= heavyBatchBytesThreshold
				if isHeavy {
					select {
					case heavySem <- struct{}{}:
					case <-runCtx.Done():
						continue
					}
				}
				parsed, err := asm2lowir.ParseBatch(runCtx, artifact, boundaries, batch.start, batch.end, core.FunctionID(batch.start+1), asmOptions...)
				if err != nil {
					if isHeavy {
						<-heavySem
					}
					setErr(err)
					continue
				}
				if len(parsed.IR.Functions) == 0 {
					if isHeavy {
						<-heavySem
					}
					mu.Lock()
					completedCount++
					reportProgress(progress, "summary", completedCount, len(batches))
					mu.Unlock()
					continue
				}
				conv, err := lowir2ssa.Convert(runCtx, parsed.IR, baseConvertOpts...)
				if err != nil {
					if isHeavy {
						<-heavySem
					}
					setErr(err)
					continue
				}
				local := ssapass.NewProgramSummary()
				local.CollectProgram(conv.Program)
				if conv.Program != nil && conv.Program.Cache != nil && !conv.Program.Cache.IsClosed() {
					conv.Program.Cache.CloseWithoutSave()
				}
				conv = nil
				if isHeavy {
					<-heavySem
				}
				mu.Lock()
				summary.Merge(local)
				completedCount++
				reportProgress(progress, "summary", completedCount, len(batches))
				mu.Unlock()
			}
		}()
	}

dispatch:
	for b := range batches {
		select {
		case jobs <- b:
		case <-runCtx.Done():
			break dispatch
		}
	}
	close(jobs)
	wg.Wait()

	if firstErr != nil {
		return nil, firstErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	summary.Finalize()
	return summary, nil
}

// runOrderedBatches decouples CPU execution (workerSem) from in-order output
// consumption (windowSem) and caps concurrent heavy batches via heavySem so
// giant single functions never cause head-of-line stalling or memory spikes.
func runOrderedBatches[T any](ctx context.Context, batches []funcBatch, workers, windowSize int, heavyThreshold uint64, work func(context.Context, int) (T, error), consume func(int, T) error) error {
	totalBatches := len(batches)
	if totalBatches == 0 {
		return nil
	}
	if workers < 1 {
		workers = 1
	}
	if workers > totalBatches {
		workers = totalBatches
	}
	if windowSize < workers {
		windowSize = workers
	}
	if windowSize > totalBatches {
		windowSize = totalBatches
	}

	type resultItem struct {
		val T
		err error
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	windowSem := make(chan struct{}, windowSize)
	workerSem := make(chan struct{}, workers)
	heavyLimit := workers
	if heavyLimit > 2 {
		heavyLimit = 2
	}
	var heavySem chan struct{}
	if heavyThreshold > 0 && heavyLimit < workers {
		heavySem = make(chan struct{}, heavyLimit)
	}

	slots := make([]chan resultItem, totalBatches)
	for i := range slots {
		slots[i] = make(chan resultItem, 1)
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for b := 0; b < totalBatches; b++ {
			select {
			case windowSem <- struct{}{}:
			case <-runCtx.Done():
				return
			}
			if err := runCtx.Err(); err != nil {
				<-windowSem
				return
			}
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				select {
				case workerSem <- struct{}{}:
				case <-runCtx.Done():
					return
				}
				isHeavy := heavySem != nil && batches[idx].codeBytes >= heavyThreshold
				if isHeavy {
					select {
					case heavySem <- struct{}{}:
					case <-runCtx.Done():
						<-workerSem
						return
					}
				}
				val, err := work(runCtx, idx)
				if isHeavy {
					<-heavySem
				}
				<-workerSem
				slots[idx] <- resultItem{val: val, err: err}
			}(b)
		}
	}()

	for b := 0; b < totalBatches; b++ {
		var item resultItem
		select {
		case item = <-slots[b]:
		case <-runCtx.Done():
			cancel()
			wg.Wait()
			return runCtx.Err()
		}
		if item.err != nil {
			<-windowSem
			cancel()
			wg.Wait()
			return item.err
		}
		err := consume(b, item.val)
		<-windowSem
		if err != nil {
			cancel()
			wg.Wait()
			return err
		}
	}
	wg.Wait()
	return nil
}

func buildBaseConvertOptions(artifact *core.Artifact, settings Config, mode Mode) []lowir2ssa.Option {
	opts := make([]lowir2ssa.Option, 0, 6)
	passSettings := settings
	passSettings.Mode = mode
	plan := buildExecutionPlan(passSettings, true, false)
	if len(plan.Transform.LowIRPasses) > 0 {
		opts = append(opts, lowir2ssa.WithLowIRPasses(plan.Transform.LowIRPasses...))
	}
	opts = append(opts,
		lowir2ssa.WithConsumeIR(),
		lowir2ssa.WithPointerReader(pointerReader(artifact)),
		lowir2ssa.WithReadOnlyChecker(readOnlyChecker(artifact)),
		lowir2ssa.WithStringReader(func(address uint64) (string, bool) {
			if artifact == nil {
				return "", false
			}
			return artifact.StringAt(address, 256)
		}),
		lowir2ssa.WithLanguage(ssaconfig.C),
	)
	if mode == ModeSource {
		opts = append(opts,
			lowir2ssa.WithLivenessPrune(true),
			lowir2ssa.WithSimplifyPhis(true),
			lowir2ssa.WithNativeSelect(true),
		)
	}
	return opts
}

func validateSSAPasses(names []string) error {
	if len(names) == 0 {
		return nil
	}
	known := make(map[string]bool)
	for _, p := range ssapass.All() {
		known[p.Name] = true
	}
	known["redefine-type-value"] = true
	for _, name := range names {
		if !known[name] {
			return fmt.Errorf("unknown SSA pass %q", name)
		}
	}
	return nil
}

func resolveWorkers(workers, maxDefault int) int {
	if workers > 0 {
		return workers
	}
	n := runtime.GOMAXPROCS(0)
	auto := (n * 3) / 4
	if auto < 1 {
		auto = 1
	}
	if auto > maxDefault {
		return maxDefault
	}
	return auto
}

func reportProgress(cb func(ProgressInfo), phase string, completed, total int) {
	if cb == nil {
		return
	}
	cb(ProgressInfo{Phase: phase, Completed: completed, Total: total})
}

func languageLimitDiagnostics(artifact *core.Artifact) []core.Diagnostic {
	if artifact == nil || artifact.Language == nil || len(artifact.Language.Notes) == 0 {
		return nil
	}
	diags := make([]core.Diagnostic, 0, len(artifact.Language.Notes))
	for _, note := range artifact.Language.Notes {
		diags = append(diags, core.Diagnostic{Code: "language-limit", Message: note})
	}
	return diags
}

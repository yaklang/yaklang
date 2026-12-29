// Package reify is the public entry point for loading an executable, lifting
// one region through the three representation layers, and reporting the
// result. Command-line code only parses flags, calls this package, and prints.
package reify

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source/csource"
	ssapass "github.com/yaklang/yaklang/common/yak/reify/core/ssa2source/pass"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/reify/loader"
	reifylanguage "github.com/yaklang/yaklang/common/yak/reify/loader/language"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// Mode selects the deepest representation rendered by Lift.
type Mode string

const (
	ModeASM    Mode = "asm"
	ModeLowIR  Mode = "lowir"
	ModeSSAIR  Mode = "ssair"
	ModeSource Mode = "source"
	ModeAll    Mode = "all"
)

// Valid reports whether the mode is one this package renders.
func (m Mode) Valid() bool {
	switch m {
	case ModeASM, ModeLowIR, ModeSSAIR, ModeSource, ModeAll:
		return true
	}
	return false
}

// ParseMode validates a mode name.
func ParseMode(raw string) (Mode, error) {
	switch Mode(raw) {
	case ModeASM, ModeLowIR, ModeSSAIR, ModeSource, ModeAll:
		return Mode(raw), nil
	case "c":
		// C is the only source language; keep the old flag spelling.
		return ModeSource, nil
	default:
		return "", fmt.Errorf("unknown lift mode %q (want asm, lowir, ssair, source or all)", raw)
	}
}

// ParseAsmSyntax validates an assembly dialect name.
func ParseAsmSyntax(raw string) (core.AsmSyntax, error) {
	switch raw {
	case "", "intel":
		return core.AsmSyntaxIntel, nil
	case "att", "gnu":
		return core.AsmSyntaxATT, nil
	default:
		return "", fmt.Errorf("unknown assembly syntax %q (want att or intel)", raw)
	}
}

// Result is one completed lift.
type Result struct {
	Mode         Mode
	Artifact     *core.Artifact
	Parser       *core.ParserInfo
	Region       core.Region
	Summary      *SourceSummary
	Assembly     string
	Instructions int
	// Lines maps each assembly text line to the machine instruction it renders.
	Lines           []core.DisassemblyLine
	IR              *core.LowIR
	FunctionHeaders []core.Function
	SSAIR           string
	Source          string
	Diagnostics     []core.Diagnostic
	// Partial reports that the render resolved a value approximately, such as a
	// member chain that closes into a cycle. The result is still usable.
	Partial       bool
	Incomplete    []core.IncompleteFunction
	BoundaryStats *core.BoundaryStats
	Functions     int
	Blocks        int
	Values        int
	// Program is the YakSSA program produced by the lift. It is nil for the asm
	// and LowIR modes. A caller that wants to persist it must request the
	// database write cache with WithProgramCache and then call SaveToDatabase.
	Program *ssa.Program
	// ProgramName is the name given to the SSA program, when one was requested.
	ProgramName string
	// Data holds the data blobs an external-data source render left out.
	Data []csource.DataBlobOutput
	// SourceMap maps every line of Source to the LowIR instructions that
	// produced it. It is empty for modes that do not render source.
	SourceMap []core.SourceMapLine
	// Related lists callers, callees or class methods as metadata. A focused
	// lift never parses these functions; the caller asks for one explicitly.
	Related []RelatedFunction
	// Plan records the explicit MODE-01 execution plan used for this lift.
	Plan *ExecutionPlan
	// ArtifactBorrowed reports that the artifact came from WithArtifact, so
	// Close leaves it open for the next lift.
	ArtifactBorrowed bool
}

// RelatedFunction is one caller, callee or class method of a focused lift.
// Relation is caller, callee or class_method.
type RelatedFunction struct {
	Address  uint64 `json:"address"`
	Name     string `json:"name"`
	Relation string `json:"relation"`
}

// Close releases the input opened by Lift.
func (r *Result) Close() error {
	if r == nil {
		return nil
	}
	if r.Program != nil {
		if r.Program.Cache != nil && !r.Program.Cache.IsClosed() {
			r.Program.Cache.CloseWithoutSave()
		}
		_ = r.Program.Close()
	}
	if r.Artifact == nil || r.ArtifactBorrowed {
		return nil
	}
	return r.Artifact.Close()
}

// Config controls Lift.
type Config struct {
	Mode        Mode
	AsmSyntax   core.AsmSyntax
	LowIRPasses []string
	SSAPasses   []string
	Section     string
	Address     string
	Size        string
	Function    string
	// StrictBoundary keeps a heuristic boundary's scanned size instead of
	// extending it to the next trusted start.
	MaxInstructions int
	SourceSummary   bool
	StrictBoundary  bool
	CodeOnly        bool
	// MaxFunctions bounds a whole-image SSA lift. Zero selects the default
	// for ModeSSAIR; a negative value disables the bound.
	MaxFunctions int
	// MaxScanBytes bounds the declared code bytes of a whole-image SSA lift.
	// Zero selects the default for ModeSSAIR; a negative value disables it.
	MaxScanBytes int64
	// Callees appends the direct callees of Function to the lifted program.
	Callees bool
	// Callers appends the functions that directly call Function. A caller
	// holds the object whose class the constructors established, so a base
	// subobject address at the call site becomes evidence.
	Callers bool
	// ClassScope appends every method of Function's C++ class so the class
	// layout collects accesses from the whole class, not one call graph.
	ClassScope bool
	// ClassScopeLimit bounds the methods a class-scope lift appends. Zero uses
	// the default.
	ClassScopeLimit int
	// RelatedOnly reports callers, callees and class methods as metadata
	// instead of parsing their bodies. The reify CLI sets it so --func stays a
	// one-function parse.
	RelatedOnly bool
	// ProgramName names the generated YakSSA program.
	ProgramName string
	// CacheKind selects the program cache. The default keeps the SSA in memory;
	// a producer that writes ssadb asks for ProgramCacheDBWrite.
	CacheKind ssa.ProgramCacheKind
	// Format forces one loader. It is needed only for a format that carries no
	// magic, such as a COM image or a raw firmware binary.
	Format string
	// Arch, Bits, Endian, BaseAddr, HasBaseAddr and TargetMode supply explicit
	// target metadata for headerless firmware loaders (raw, ihex, srec).
	Arch        string
	Bits        int
	Endian      string
	BaseAddr    uint64
	HasBaseAddr bool
	TargetMode  string
	// DiscardIR releases LowIR function bodies right after SSA conversion so
	// callers that only query SSA do not retain both IR layers simultaneously.
	DiscardIR bool
	// DiscardProgram releases the SSA program after source rendering.
	DiscardProgram bool
	// SkipText skips LowIR/SSAIR/source text rendering in Lift and LiftStream.
	// --summary uses it when the caller only needs counts and diagnostics.
	SkipText bool
	// SkipSymbols opens an image without its symbol table. A caller that only
	// reads sections and bytes does not pay for .symtab/.dynsym.
	SkipSymbols bool
	// SkipRelocations opens an image without relocation sections.
	SkipRelocations bool
	// SkipHints skips boundary hints such as .eh_frame. A caller that only reads
	// bytes does not need them; a section report does, because hints decide
	// which sections count as executable.
	SkipHints bool
	// SkipDebug skips DWARF.
	SkipDebug bool
	// SkipLanguageDetect skips the language heuristics.
	SkipLanguageDetect bool
	// ExternalData renders data sections as extern declarations and returns
	// their bytes in Result.Data instead of inlining them.
	ExternalData bool
	// InlineDataLimit is the maximum total initialized data bytes to inline
	// in ModeSource. Zero disables automatic externalization.
	InlineDataLimit uint64
	// LineAddresses appends the first machine address of every rendered source
	// line as a C comment.
	LineAddresses bool
	// ReadableC selects the readable default source rendering. Aligned frame
	// byte accesses render as ordinary C assignments instead of byte memcpy
	// staging. --compilable keeps the strict overlap-safe form.
	ReadableC bool
	// NoExterns omits the fixed include/extern prelude from a source render.
	NoExterns bool
	// EntryMain optionally identifies the lifted function name that should be
	// wrapped in a non-static `int main(int argc, char **argv)` entry point when
	// the binary is stripped and has no symbol literally named "main".
	EntryMain string
	// SkipSourceMap omits building Result.SourceMap when neither SourceMap nor
	// LineAddresses is needed.
	SkipSourceMap bool
	// Workers bounds parallel batch workers in LiftStream/Save (<=0 picks default).
	Workers int
	// BatchSize bounds functions decoded per streaming/save batch (<=0 picks default).
	BatchSize int
	// BeforeStream is invoked by LiftStream once headers/summaries are ready and
	// right before writing the representation body.
	BeforeStream func(w io.Writer, header StreamHeader) error
	// Fast skips whole-program inter-procedural pre-pass in multi-batch LiftStream/Save.
	Fast bool
	// Progress receives periodic batch progress updates during LiftStream and Save.
	Progress func(ProgressInfo)
	// Artifact is an already-open image. Lift decodes it instead of opening Path
	// and leaves it open for the caller: one artifact serves every function of
	// an image, so a 100MB+ binary is parsed once rather than once per function.
	Artifact *core.Artifact
}

// ProgressInfo reports batch progress during LiftStream or Save.
type ProgressInfo struct {
	Phase     string
	Completed int
	Total     int
}

// Option customizes Lift.
type Option func(*Config)

// WithMode selects the rendered representation. The default is asm.
func WithMode(mode Mode) Option { return func(config *Config) { config.Mode = mode } }

// WithAsmSyntax selects the assembly dialect.
func WithAsmSyntax(syntax core.AsmSyntax) Option {
	return func(config *Config) { config.AsmSyntax = syntax }
}

// WithLowIRPasses selects registered LowIR passes.
func WithLowIRPasses(names ...string) Option {
	return func(config *Config) { config.LowIRPasses = append([]string(nil), names...) }
}

// WithSSAPasses selects registered SSA passes.
func WithSSAPasses(names ...string) Option {
	return func(config *Config) { config.SSAPasses = append([]string(nil), names...) }
}

// WithSection limits decoding to one section.
func WithSection(name string) Option { return func(config *Config) { config.Section = name } }

// WithAddress limits decoding to an address and size. Address may be a symbol.
func WithAddress(address, size string) Option {
	return func(config *Config) {
		config.Address = address
		config.Size = size
	}
}

// WithFunction limits decoding to one recovered function.
func WithFunction(name string) Option { return func(config *Config) { config.Function = name } }

// WithEntryMain specifies the lifted function name (e.g. "sub_0x1400014d0") to
// expose via a standard `int main(int argc, char **argv)` wrapper in source mode.
func WithEntryMain(name string) Option { return func(config *Config) { config.EntryMain = name } }

// WithStrictBoundary disables extension of a heuristic function boundary.
func WithStrictBoundary() Option { return func(config *Config) { config.StrictBoundary = true } }

// WithScanLimits sets the whole-image SSA decode budget explicitly. A
// negative value disables the corresponding bound.
func WithScanLimits(maxFunctions int, maxBytes int64) Option {
	return func(config *Config) {
		config.MaxFunctions = maxFunctions
		config.MaxScanBytes = maxBytes
	}
}

// WithCallees appends the direct callees of WithFunction to the program. The
// flag is ignored without a function selection.
func WithCallees(enabled bool) Option { return func(config *Config) { config.Callees = enabled } }

// WithCallers appends the direct callers of WithFunction.
func WithCallers(enabled bool) Option { return func(config *Config) { config.Callers = enabled } }

// WithClassScope appends every method of the focused function's C++ class.
// The mangled class scope proves each method's arg0 is a this value of that
// class, so the extra bodies observe the same layout.
func WithClassScope(enabled bool) Option { return func(config *Config) { config.ClassScope = enabled } }

// WithRelatedOnly keeps --callees/--callers/--class-scope metadata-only. A
// programmatic caller that wants the bodies appended leaves it false.
func WithRelatedOnly() Option { return func(config *Config) { config.RelatedOnly = true } }

// WithClassScopeLimit bounds the class-scope expansion.
func WithClassScopeLimit(limit int) Option {
	return func(config *Config) {
		if limit > 0 {
			config.ClassScopeLimit = limit
		}
	}
}

// WithFormat forces one loader by format name. It is needed only for a format
// that carries no magic, such as a COM image or a raw firmware binary.
func WithFormat(name string) Option { return func(config *Config) { config.Format = name } }

// WithArch sets the target architecture for headerless firmware formats.
func WithArch(arch string) Option { return func(config *Config) { config.Arch = arch } }

// WithBits sets the target address width (16, 32, or 64) for firmware formats.
func WithBits(bits int) Option { return func(config *Config) { config.Bits = bits } }

// WithEndian sets the target byte order ("little" or "big") for firmware formats.
func WithEndian(endian string) Option { return func(config *Config) { config.Endian = endian } }

// WithBaseAddr sets the load base address for raw binary firmware images.
func WithBaseAddr(addr uint64) Option {
	return func(config *Config) {
		config.BaseAddr = addr
		config.HasBaseAddr = true
	}
}

// WithTargetMode sets an ISA execution mode override (for example "thumb").
func WithTargetMode(mode string) Option { return func(config *Config) { config.TargetMode = mode } }

// WithProgramName names the YakSSA program produced by a lift.
func WithProgramName(name string) Option {
	return func(config *Config) { config.ProgramName = name }
}

// WithProgramCache selects the cache used by the YakSSA program. Use
// ssa.ProgramCacheDBWrite before calling SaveToDatabase.
func WithProgramCache(kind ssa.ProgramCacheKind) Option {
	return func(config *Config) { config.CacheKind = kind }
}

// WithDiscardIR releases LowIR bodies immediately after SSA conversion.
func WithDiscardIR() Option {
	return func(config *Config) { config.DiscardIR = true }
}

// WithDiscardProgram releases the SSA program after source rendering.
func WithDiscardProgram() Option {
	return func(config *Config) { config.DiscardProgram = true }
}

// WithSkipText skips LowIR, SSAIR and source text rendering. Counts and
// diagnostics are still produced.
func WithSkipText() Option {
	return func(config *Config) { config.SkipText = true }
}

// WithSkipSymbols opens an image without parsing its symbol table.
func WithSkipSymbols() Option {
	return func(config *Config) { config.SkipSymbols = true }
}

// WithSkipRelocations opens an image without parsing relocation sections.
func WithSkipRelocations() Option {
	return func(config *Config) { config.SkipRelocations = true }
}

// WithSkipHints opens an image without boundary hints (.eh_frame, PLT).
func WithSkipHints() Option {
	return func(config *Config) { config.SkipHints = true }
}

// WithSkipDebug opens an image without DWARF.
func WithSkipDebug() Option {
	return func(config *Config) { config.SkipDebug = true }
}

// WithSkipLanguageDetect skips the language heuristics.
func WithSkipLanguageDetect() Option {
	return func(config *Config) { config.SkipLanguageDetect = true }
}

// DefaultInlineDataLimit bounds raw initializer bytes, not the length of the C functions.
const DefaultInlineDataLimit = 64 << 10

// WithInlineData forces self-contained C, including data larger than the default limit.
func WithInlineData() Option {
	return func(config *Config) { config.ExternalData, config.InlineDataLimit = false, 0 }
}

// WithExternalData moves data-section bytes out of the rendered source.
func WithExternalData() Option {
	return func(config *Config) { config.ExternalData = true }
}

// WithNoExterns omits the fixed include/extern prelude of a source render.
func WithNoExterns() Option {
	return func(config *Config) { config.NoExterns = true }
}

// WithSkipSourceMap skips constructing Result.SourceMap when not needed.
func WithSkipSourceMap() Option {
	return func(config *Config) { config.SkipSourceMap = true }
}

// WithWorkers sets the worker concurrency for LiftStream and Save.
func WithWorkers(n int) Option {
	return func(config *Config) { config.Workers = n }
}

// WithBatchSize sets the function batch size for LiftStream and Save.
func WithBatchSize(n int) Option {
	return func(config *Config) { config.BatchSize = n }
}

// WithBeforeStream registers a callback executed once right before streaming
// representation text in LiftStream.
func WithBeforeStream(fn func(w io.Writer, header StreamHeader) error) Option {
	return func(config *Config) { config.BeforeStream = fn }
}

// WithFast skips the Pass-1 whole-program inter-procedural summary in
// multi-batch LiftStream and Save for lower latency on large binaries.
func WithFast() Option {
	return func(config *Config) { config.Fast = true }
}

// WithProgress registers a batch progress callback for LiftStream and Save.
func WithProgress(fn func(ProgressInfo)) Option {
	return func(config *Config) { config.Progress = fn }
}

// WithArtifact lifts an already-open image instead of opening Path. The
// artifact stays open: the caller shares it across lifts and closes it. Path is
// still used for error messages and is not read.
func WithArtifact(artifact *core.Artifact) Option {
	return func(config *Config) { config.Artifact = artifact }
}

// resolveFormat validates a forced format name against the register.
func resolveFormat(name string) (core.Format, error) {
	if name == "" {
		return core.FormatUnknown, nil
	}
	format, ok := loader.Default.ParseFormat(name)
	if !ok {
		return core.FormatUnknown, fmt.Errorf("unknown format %q", name)
	}
	return format, nil
}

func config(options []Option) Config {
	result := Config{Mode: ModeASM, AsmSyntax: core.AsmSyntaxIntel, InlineDataLimit: DefaultInlineDataLimit}
	for _, option := range options {
		option(&result)
	}
	return result
}

// Loaders lists every registered native loader.
func Loaders() []core.LoaderInfo { return loader.Default.Loaders() }

// Parsers lists every registered architecture parser.
func Parsers() []core.ParserInfo { return loader.Default.Parsers() }

func buildLoadOptions(settings Config) core.LoadOptions {
	return core.LoadOptions{
		SkipSymbols:     settings.SkipSymbols,
		SkipRelocations: settings.SkipRelocations,
		SkipHints:       settings.SkipHints,
		SkipDebug:       settings.SkipDebug,
		SkipLanguage:    settings.SkipLanguageDetect,
		Target: core.TargetOverrides{
			Arch:        core.Architecture(settings.Arch),
			Bits:        settings.Bits,
			ByteOrder:   core.ByteOrder(settings.Endian),
			BaseAddr:    settings.BaseAddr,
			HasBaseAddr: settings.HasBaseAddr,
			Mode:        settings.TargetMode,
		},
	}
}

// Check validates one file header.
func Check(ctx context.Context, path string, options ...Option) (*loader.CheckResult, error) {
	settings := config(options)
	format, err := resolveFormat(settings.Format)
	if err != nil {
		return nil, err
	}
	return loader.Default.CheckFileAs(ctx, path, format, buildLoadOptions(settings))
}

// Inspect loads one file and returns the artifact plus the selected parser.
// The caller must close the artifact.
func Inspect(ctx context.Context, path string, options ...Option) (*core.Artifact, *core.ParserInfo, error) {
	settings := config(options)
	format, err := resolveFormat(settings.Format)
	if err != nil {
		return nil, nil, err
	}
	artifact, err := loader.Default.OpenFileAs(ctx, path, format, buildLoadOptions(settings))
	if err != nil {
		return nil, nil, err
	}
	return artifact, ParserInfo(artifact), nil
}

// ParserInfo describes the parser selected for an artifact.
func ParserInfo(artifact *core.Artifact) *core.ParserInfo {
	if artifact == nil || artifact.Parser == nil {
		return nil
	}
	return &core.ParserInfo{
		Kind:      artifact.Parser.Kind(),
		Name:      artifact.Parser.Name(),
		Available: artifact.Parser.Available(),
	}
}

// Lift loads path and runs the requested representation layers.
const (
	// defaultLiftMaxFunctions and defaultLiftMaxBytes bound any whole-image
	// decode: asm, LowIR, SSAIR or source. A whole-image answer needs a
	// representative sample, not every function: unbounded, a 6k-function
	// binary spends minutes decoding before a caller sees the first row.
	defaultLiftMaxFunctions = 512
	defaultLiftMaxBytes     = 512 << 10
)

// Lift loads path and runs the requested representation layers.
func Lift(ctx context.Context, path string, options ...Option) (*Result, error) {
	settings := config(options)
	if settings.MaxInstructions < 0 {
		return nil, fmt.Errorf("lift: max-insns must not be negative")
	}
	if settings.Function == "" && settings.Address == "" && settings.Section == "" {
		if settings.MaxFunctions == 0 {
			settings.MaxFunctions = defaultLiftMaxFunctions
		}
		if settings.MaxScanBytes == 0 {
			settings.MaxScanBytes = defaultLiftMaxBytes
		}
	}
	if settings.Size != "" && settings.Address == "" {
		return nil, fmt.Errorf("lift: --size requires --address")
	}
	format, err := resolveFormat(settings.Format)
	if err != nil {
		return nil, err
	}
	artifact := settings.Artifact
	borrowed := artifact != nil
	if artifact == nil {
		opened, err := loader.Default.OpenFileAs(ctx, path, format, buildLoadOptions(settings))
		if err != nil {
			return nil, err
		}
		artifact = opened
	}
	result := &Result{Mode: settings.Mode, Artifact: artifact, Parser: ParserInfo(artifact), ArtifactBorrowed: borrowed}
	plan := buildExecutionPlan(settings, false, false)
	result.Plan = &plan
	if len(plan.Diagnostics) > 0 {
		result.Diagnostics = append(result.Diagnostics, plan.Diagnostics...)
	}
	ok := false
	defer func() {
		if !ok {
			_ = result.Close()
		}
	}()
	asmOptions, err := buildASMOptions(artifact, settings)
	if err != nil {
		return nil, err
	}

	if settings.Mode == ModeASM {
		disassembly, err := asm2lowir.Disassemble(ctx, artifact, asmOptions...)
		if err != nil {
			return nil, err
		}
		result.Assembly = disassembly.Text
		result.Instructions = disassembly.Instructions
		result.Lines = disassembly.Lines
		result.Diagnostics = disassembly.Diagnostics
		result.Incomplete = disassembly.Incomplete
		result.BoundaryStats = &disassembly.BoundaryStats
		if disassembly.BoundaryStats.Truncated > 0 {
			result.Partial = true
			result.Incomplete = append(result.Incomplete, core.IncompleteFunction{Error: "scan budget: the decoded program is a sample of the image"})
		}
		result.Region = displayRegion(artifact, settings)
		ok = true
		return result, nil
	}

	parsed, err := asm2lowir.Parse(ctx, artifact, asmOptions...)
	if err != nil {
		return nil, err
	}
	if settings.Callers && settings.Function != "" {
		if settings.RelatedOnly {
			result.Related = append(result.Related, collectCallers(ctx, artifact, settings.Function)...)
		} else if err := expandCallers(ctx, artifact, settings.Function, parsed); err != nil {
			return nil, err
		}
	}
	// Expand the class scope before the callees: the class methods pulled in
	// here call helpers that observe the same object (profiler start-up, key
	// detail), and those helpers only join when their caller is present.
	if settings.ClassScope && settings.Function != "" {
		if settings.RelatedOnly {
			result.Related = append(result.Related, collectClassScope(artifact, settings.Function, settings.ClassScopeLimit, parsed)...)
		} else if err := expandClassScope(ctx, artifact, settings.Function, settings.ClassScopeLimit, parsed); err != nil {
			return nil, err
		}
	}
	if settings.Callees && (settings.Function != "" || settings.Address != "") {
		if settings.RelatedOnly {
			result.Related = append(result.Related, collectCallees(artifact, parsed)...)
		} else if settings.Mode == ModeSource {
			if err := expandBundleCallees(ctx, artifact, parsed); err != nil {
				return nil, err
			}
		} else if err := expandCallees(ctx, artifact, parsed); err != nil {
			return nil, err
		}
	}
	if parsed != nil && parsed.IR != nil {
		materializeLowIRJumpTables(artifact, parsed.IR)
	}
	if err := finishLiftFromParsed(ctx, artifact, parsed, settings, result, plan); err != nil {
		return nil, err
	}
	ok = true
	return result, nil
}

// LiftParsed runs the post-asm2lowir stages of Lift on an already-open artifact
// and pre-parsed asm2lowir.Result. Callers retain ownership of artifact: the
// returned Result.Artifact is nil so Result.Close() only releases Result.Program.
// Because jump-table materialization and LowIR passes mutate parsed.IR in place,
// callers reusing a parsed result across multiple views should pass a cloned IR.
func LiftParsed(ctx context.Context, artifact *core.Artifact, parsed *asm2lowir.Result, options ...Option) (*Result, error) {
	if artifact == nil {
		return nil, fmt.Errorf("lift parsed: artifact is nil")
	}
	if parsed == nil || parsed.IR == nil {
		return nil, fmt.Errorf("lift parsed: parsed result is nil")
	}
	settings := config(options)
	if settings.MaxInstructions < 0 {
		return nil, fmt.Errorf("lift: max-insns must not be negative")
	}
	if settings.Size != "" && settings.Address == "" {
		return nil, fmt.Errorf("lift: --size requires --address")
	}
	result := &Result{Mode: settings.Mode, Parser: ParserInfo(artifact)}
	plan := buildExecutionPlan(settings, false, false)
	result.Plan = &plan
	if len(plan.Diagnostics) > 0 {
		result.Diagnostics = append(result.Diagnostics, plan.Diagnostics...)
	}
	ok := false
	defer func() {
		if !ok {
			_ = result.Close()
		}
	}()
	materializeLowIRJumpTables(artifact, parsed.IR)
	if err := finishLiftFromParsed(ctx, artifact, parsed, settings, result, plan); err != nil {
		return nil, err
	}
	ok = true
	return result, nil
}

func finishLiftFromParsed(ctx context.Context, artifact *core.Artifact, parsed *asm2lowir.Result, settings Config, result *Result, plan ExecutionPlan) error {
	if settings.Mode == ModeSource || settings.Mode == ModeAll || settings.Mode == ModeSSAIR {
		summarized, err := sourceBudget(ctx, result, parsed, settings)
		if err != nil {
			return err
		}
		if summarized {
			return nil
		}
	}
	result.IR = parsed.IR
	if parsed.IR != nil && len(parsed.IR.Functions) > 0 {
		headers := make([]core.Function, len(parsed.IR.Functions))
		for i := range parsed.IR.Functions {
			fn := &parsed.IR.Functions[i]
			headers[i] = core.Function{
				Name:     fn.Name,
				Address:  fn.Address,
				Size:     fn.Size,
				Boundary: fn.Boundary,
			}
		}
		result.FunctionHeaders = headers
	}
	result.Assembly = parsed.Assembly
	result.Incomplete = parsed.Incomplete
	result.BoundaryStats = &parsed.BoundaryStats
	result.Region = boundariesRegion(parsed.Boundaries)
	if result.Region.Size == 0 {
		result.Region = displayRegion(artifact, settings)
	}
	result.Functions = len(parsed.IR.Functions)
	sourceFunctions := countSourceFunctions(parsed.IR)
	result.Blocks = countBlocks(parsed.IR)
	result.Instructions = countInstructions(parsed.IR)
	result.Values = countValues(parsed.IR)
	result.Diagnostics = append(result.Diagnostics, parsed.Diagnostics...)
	if parsed.BoundaryStats.Truncated > 0 {
		result.Partial = true
		result.Incomplete = append(result.Incomplete, core.IncompleteFunction{Error: "scan budget: the decoded program is a prefix of the image"})
	}

	if settings.Mode == ModeLowIR {
		return nil
	}
	convertOptions := []lowir2ssa.Option{}
	if len(plan.Transform.LowIRPasses) > 0 {
		convertOptions = append(convertOptions, lowir2ssa.WithLowIRPasses(plan.Transform.LowIRPasses...))
	}
	if plan.Output.DiscardIR {
		convertOptions = append(convertOptions, lowir2ssa.WithConsumeIR())
	}
	if plan.Transform.MachineModel {
		// The source renderer needs the memory effects and frame layout the SSA
		// conversion folds away, so the conversion records them beside the
		// program instead of the renderer reading the LowIR again.
		convertOptions = append(convertOptions, lowir2ssa.WithMachineModel())
		if plan.Transform.SkipInstructionSource {
			convertOptions = append(convertOptions, lowir2ssa.WithSkipInstructionSource())
		}
	}
	// A load from a table of addresses names the object it points at, so the
	// converter reads the table through the artifact.
	convertOptions = append(convertOptions,
		lowir2ssa.WithPointerReader(pointerReader(artifact)),
		lowir2ssa.WithReadOnlyChecker(readOnlyChecker(artifact)),
		lowir2ssa.WithStringReader(func(address uint64) (string, bool) {
			if artifact == nil {
				return "", false
			}
			return artifact.StringAt(address, 256)
		}),
	)
	if artifact.Image != nil && len(artifact.Image.GuardCFDispatches) > 0 {
		convertOptions = append(convertOptions, lowir2ssa.WithGuardCFDispatch(artifact.Image.GuardCFDispatches...))
	}
	// A binary has no source language. Record C as the modeled language so the
	// ir_programs row and language-aware rules have a stable value.
	convertOptions = append(convertOptions, lowir2ssa.WithLanguage(ssaconfig.C))
	if settings.ProgramName != "" {
		convertOptions = append(convertOptions, lowir2ssa.WithProgramName(settings.ProgramName))
	}
	if settings.CacheKind != 0 {
		convertOptions = append(convertOptions, lowir2ssa.WithProgramCache(settings.CacheKind))
	}
	if settings.Mode == ModeSource {
		convertOptions = append(convertOptions,
			lowir2ssa.WithLivenessPrune(true),
			lowir2ssa.WithSimplifyPhis(true),
			lowir2ssa.WithNativeSelect(true),
		)
	}
	inputIR := parsed.IR
	if settings.Function != "" && len(settings.LowIRPasses) == 0 {
		inputIR = pruneNoreturnFallthrough(ctx, artifact, inputIR)
	}
	converted, err := compileSingleBatch(ctx, artifact, inputIR, settings.SSAPasses, convertOptions)
	if err != nil {
		return err
	}
	if settings.DiscardIR {
		result.IR = nil
		parsed.IR = nil
	}
	// A failure after conversion must close the program cache. Otherwise a DB
	// writer can keep flushing a program that the caller never receives, and a
	// staging program would be recreated after its cleanup.
	ok := false
	program := converted.Program
	defer func() {
		if !ok && program != nil {
			if program.Cache != nil && !program.Cache.IsClosed() {
				program.Cache.CloseWithoutSave()
			}
			_ = program.Close()
		}
	}()
	result.Diagnostics = append(result.Diagnostics, converted.Diagnostics...)
	// Keep omissions from earlier stages visible even when the renderer
	// can print every remaining SSA value.
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.Partial {
			result.Partial = true
			break
		}
	}
	result.Program = converted.Program
	result.ProgramName = converted.Program.GetProgramName()
	if settings.Mode == ModeSource || settings.Mode == ModeAll {
		renderOptions := ssa2source.RenderOptions{
			ExternalData: settings.ExternalData, CodeOnly: settings.CodeOnly,
			LineAddresses: settings.LineAddresses, NoExterns: settings.NoExterns,
			EntryMain: settings.EntryMain, SkipSourceMap: settings.SkipSourceMap,
			ReadableC: settings.ReadableC,
		}
		if settings.Mode == ModeSource {
			renderOptions.InlineDataLimit = settings.InlineDataLimit
		}
		consumeProgram := settings.DiscardProgram && settings.Mode == ModeSource
		renderProgram := converted.Program
		if consumeProgram {
			renderOptions.DiscardProgram = true
			converted.Program = nil
			result.Program = nil
			program = nil
		}
		rendered, err := ssa2source.RenderDetailed(ctx, renderProgram, artifact, converted.Machine, renderOptions)
		renderProgram = nil
		if err != nil {
			return err
		}
		result.Source = rendered.Text
		result.Data = rendered.Data
		result.SourceMap = rendered.SourceMap
		result.Diagnostics = append(result.Diagnostics, rendered.Diagnostics...)
		result.Partial = result.Partial || rendered.Partial
		result.Functions = sourceFunctions
		if settings.DiscardProgram {
			if program != nil {
				if program.Cache != nil && !program.Cache.IsClosed() {
					program.Cache.CloseWithoutSave()
				}
				_ = program.Close()
				program = nil
			}
			result.Program = nil
		}
		if settings.Mode == ModeSource {
			ok = true
			return nil
		}
	}
	if !settings.SkipText && (settings.Mode == ModeSSAIR || settings.Mode == ModeAll) {
		result.SSAIR = lowir2ssa.Text(converted.Program)
	}
	ok = true
	return nil
}

func buildASMOptions(artifact *core.Artifact, settings Config) ([]asm2lowir.Option, error) {
	asmOptions := []asm2lowir.Option{asm2lowir.WithAsmSyntax(settings.AsmSyntax)}
	if settings.Mode == ModeSource && settings.SkipSourceMap && !settings.LineAddresses {
		asmOptions = append(asmOptions, asm2lowir.WithSkipInstructionBytes())
	}
	switch {
	case settings.Function != "":
		asmOptions = append(asmOptions, asm2lowir.WithFunction(settings.Function))
	case settings.Address != "":
		region, err := addressRegion(artifact, settings.Address, settings.Size)
		if err != nil {
			return nil, err
		}
		asmOptions = append(asmOptions, asm2lowir.WithRegion(region), asm2lowir.WithExact())
	case settings.Section != "":
		asmOptions = append(asmOptions, asm2lowir.WithSection(settings.Section))
	default:
		asmOptions = append(asmOptions, asm2lowir.WithAll())
	}
	if settings.Mode == ModeAll {
		asmOptions = append(asmOptions, asm2lowir.WithAssembly())
	}
	if settings.StrictBoundary {
		asmOptions = append(asmOptions, asm2lowir.WithStrictBoundary())
	}
	maxFunctions, maxBytes := settings.MaxFunctions, uint64(0)
	if settings.MaxScanBytes > 0 {
		maxBytes = uint64(settings.MaxScanBytes)
	}
	if maxFunctions < 0 {
		maxFunctions = 0
	}
	if maxFunctions > 0 || maxBytes > 0 {
		asmOptions = append(asmOptions, asm2lowir.WithScanBudget(maxFunctions, maxBytes))
	}
	return asmOptions, nil
}

func effectiveLowIRPasses(settings Config) []string {
	plan := buildExecutionPlan(settings, false, false)
	return plan.Transform.LowIRPasses
}

func stringAtFunc(artifact *core.Artifact) func(uint64) (string, bool) {
	return func(address uint64) (string, bool) { return artifact.StringAt(address, 128) }
}

func applySSAPasses(ctx context.Context, program *ssa.Program, artifact *core.Artifact, selected []string) error {
	stringAt := stringAtFunc(artifact)
	if len(selected) > 0 {
		return ssapass.ApplySelectedWithContext(ctx, program, stringAt, selected...)
	}
	return ssapass.ApplyDefaultContext(ctx, program, stringAt)
}

// WriteLanguage formats recovered language metadata into w.
// WriteLanguage formats a LanguageReport for inspect text output. The language
// layer owns common fields and each language's own metadata sections.
func WriteLanguage(w io.Writer, report *core.LanguageReport) {
	reifylanguage.WriteReport(w, report)
}

// WriteBoundaryStats formats boundary discovery statistics into w.
func WriteBoundaryStats(w io.Writer, stats *core.BoundaryStats) {
	if stats == nil || w == nil {
		return
	}
	fmt.Fprintf(w, "Boundaries: symbol=%d eh_frame=%d function_start=%d init_array=%d plt=%d entry=%d call_target=%d scan=%d duplicates=%d\n",
		stats.Symbol, stats.EHFrame, stats.FunctionStart, stats.InitArray, stats.PLT, stats.Entry, stats.Call, stats.Scan, stats.Duplicates)
}

// functionExtentAt resolves an address to the function body that contains it.
// It prefers a symbol extent and falls back to the next known function start.
// --size remains the way to select an arbitrary range.
func functionExtentAt(artifact *core.Artifact, address uint64) (uint64, bool) {
	if artifact == nil || artifact.Image == nil {
		return 0, false
	}
	best := uint64(0)
	for _, symbol := range artifact.Image.Symbols {
		if symbol.Imported || symbol.Kind != sym.SymbolFunction || symbol.Size == 0 {
			continue
		}
		end := symbol.Address + symbol.Size
		if address < symbol.Address || address >= end {
			continue
		}
		extent := end - address
		if extent > 0 && (best == 0 || extent < best) {
			best = extent
		}
	}
	if best > 0 {
		return best, true
	}
	if artifact.Hints == nil {
		return 0, false
	}
	starts := artifact.Hints.FunctionStarts
	next := uint64(0)
	for _, start := range starts {
		if start > address && (next == 0 || start < next) {
			next = start
		}
	}
	if next > address {
		return next - address, true
	}
	return 0, false
}

func addressRegion(artifact *core.Artifact, addressText, sizeText string) (core.Region, error) {
	if address, err := strconv.ParseUint(addressText, 0, 64); err == nil {
		var size uint64
		if sizeText == "" {
			resolved, ok := functionExtentAt(artifact, address)
			if !ok {
				return core.Region{}, fmt.Errorf("lift: --address requires --size (no function boundary contains 0x%x)", address)
			}
			size = resolved
		} else {
			parsed, err := strconv.ParseUint(sizeText, 0, 64)
			if err != nil {
				return core.Region{}, fmt.Errorf("invalid --size %q", sizeText)
			}
			size = parsed
		}
		return artifact.ExecutableRegionAt(address, size)
	}
	name := strings.TrimPrefix(addressText, "0x")
	if artifact.Image == nil {
		return core.Region{}, fmt.Errorf("lift: artifact has no symbols")
	}
	resolveSymbol := func(symbol sym.Symbol) (core.Region, error) {
		if symbol.Imported {
			return core.Region{}, fmt.Errorf("function %q has no local body", name)
		}
		address := symbol.Address
		if symbol.Kind == sym.SymbolFunction && artifact.Target.Architecture == core.ArchARM {
			address &^= 1
		}
		size := symbol.Size
		if sizeText != "" {
			parsed, err := strconv.ParseUint(sizeText, 0, 64)
			if err != nil {
				return core.Region{}, fmt.Errorf("invalid --size %q", sizeText)
			}
			size = parsed
		} else if size == 0 {
			// Mach-O symbol entries carry no size. The next symbol in the same
			// section bounds the function, and the section end bounds the last one.
			if address == symbol.Address {
				size = inferredSymbolSize(artifact, symbol)
			} else {
				size = inferredAlignedSymbolSize(artifact, address)
			}
		}
		if size == 0 {
			return core.Region{}, fmt.Errorf("function %q has an empty range", name)
		}
		return artifact.ExecutableRegionAt(address, size)
	}
	for _, symbol := range artifact.Image.Symbols {
		if !sym.MatchesName(symbol, name) {
			continue
		}
		return resolveSymbol(symbol)
	}
	if fallback, ok := artifact.Image.SymbolByName(name); ok {
		return resolveSymbol(fallback)
	}
	return core.Region{}, fmt.Errorf("symbol %q does not exist", name)
}

// inferredSymbolSize returns the byte range a symbol covers when the format
// records no size. Zero is a legitimate symbol value in a relocatable object, so
// the address itself is not evidence either way.
func inferredSymbolSize(artifact *core.Artifact, symbol sym.Symbol) uint64 {
	if artifact == nil || artifact.Image == nil {
		return 0
	}
	return artifact.Image.InferredSymbolSize(symbol)
}

func inferredAlignedSymbolSize(artifact *core.Artifact, address uint64) uint64 {
	if artifact == nil || artifact.Image == nil {
		return 0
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
		if other.Kind == sym.SymbolFunction && artifact.Target.Architecture == core.ArchARM {
			otherAddr &^= 1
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

func displayRegion(artifact *core.Artifact, settings Config) core.Region {
	switch {
	case settings.Function != "":
		if region, err := addressRegion(artifact, settings.Function, settings.Size); err == nil {
			return region
		}
	case settings.Address != "":
		if region, err := addressRegion(artifact, settings.Address, settings.Size); err == nil {
			return region
		}
	case settings.Section != "":
		if region, err := sectionRegion(artifact, settings.Section); err == nil {
			return region
		}
	}
	if artifact.Hints == nil || len(artifact.Hints.ExecSections) == 0 {
		return core.Region{}
	}
	start := artifact.Hints.ExecSections[0].Address
	end := start + artifact.Hints.ExecSections[0].Size
	for _, region := range artifact.Hints.ExecSections[1:] {
		if region.Address < start {
			start = region.Address
		}
		if regionEnd := region.Address + region.Size; regionEnd > end {
			end = regionEnd
		}
	}
	return core.Region{Address: start, Size: end - start}
}

func boundariesRegion(boundaries []core.FunctionBoundary) core.Region {
	if len(boundaries) == 0 {
		return core.Region{}
	}
	start := boundaries[0].Address
	end := start + boundaries[0].Size
	for _, boundary := range boundaries[1:] {
		if boundary.Address < start {
			start = boundary.Address
		}
		if boundaryEnd := boundary.Address + boundary.Size; boundaryEnd > end {
			end = boundaryEnd
		}
	}
	return core.Region{Address: start, Size: end - start}
}

func sectionRegion(artifact *core.Artifact, section string) (core.Region, error) {
	if artifact.Image == nil {
		return core.Region{}, fmt.Errorf("lift: artifact has no image")
	}
	if section == "" {
		section = ".text"
	}
	for _, candidate := range artifact.Image.Sections {
		if candidate.Name != section {
			continue
		}
		if candidate.FileSize == 0 {
			return core.Region{}, fmt.Errorf("lift: section %q has no file data", section)
		}
		return artifact.ExecutableRegionAt(candidate.VirtualAddress, candidate.FileSize)
	}
	return core.Region{}, fmt.Errorf("lift: section %q not found", section)
}

// FilterCrossFunctionDiagnostics drops diagnostics that only reflect decoding
// several functions in one pass.
func FilterCrossFunctionDiagnostics(diagnostics []core.Diagnostic) []core.Diagnostic {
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

func countSourceFunctions(ir *core.LowIR) int {
	if ir == nil {
		return 0
	}
	total := 0
	for _, function := range ir.Functions {
		if function.Boundary == core.BoundaryPLT {
			continue
		}
		total++
	}
	return total
}

func countBlocks(ir *core.LowIR) int {
	total := 0
	for _, function := range ir.Functions {
		total += len(function.Blocks)
	}
	return total
}

func countInstructions(ir *core.LowIR) int {
	total := 0
	for _, function := range ir.Functions {
		for _, block := range function.Blocks {
			total += len(block.Instructions)
		}
	}
	return total
}

func countValues(ir *core.LowIR) int {
	total := 0
	for _, function := range ir.Functions {
		for _, block := range function.Blocks {
			for _, instruction := range block.Instructions {
				total += len(instruction.Results)
			}
		}
	}
	return total
}

// pointerReader reads a pointer-sized value stored at an image address. It accepts
// a value only when it lands inside a mapped section, which keeps an ordinary
// integer that happens to look like an address out of the result.
func readOnlyChecker(artifact *core.Artifact) func(uint64) bool {
	return func(address uint64) bool {
		if artifact == nil || artifact.Image == nil {
			return false
		}
		if artifact.Target.Bits == 32 {
			address = uint64(uint32(address))
		}
		sec, ok := artifact.Image.SectionAt(address)
		return ok && !sec.Writable
	}
}

func pointerReader(artifact *core.Artifact) func(uint64, uint16) (uint64, bool) {
	return func(address uint64, size uint16) (uint64, bool) {
		if artifact == nil || artifact.Image == nil || artifact.Reader == nil {
			return 0, false
		}
		width := int(size / 8)
		if width != 4 && width != 8 {
			return 0, false
		}
		// An IAT slot holds an ILT RVA before the loader runs. That RVA is not
		// a function address; keep the slot itself so the renderer can join it
		// to the import name.
		if artifact.Image.IATSlots != nil {
			if _, ok := artifact.Image.IATSlots[address]; ok {
				return address, true
			}
		}
		// A relative relocation writes this slot before the program runs, and the
		// file holds zero there. The relocated value is the one the program reads.
		if relocation, ok := artifact.Image.RelocationAt(address); ok && relocation.Value != 0 {
			return relocation.Value, true
		}
		section, ok := artifact.Image.SectionAt(address)
		if !ok || section.VirtualAddress == 0 {
			return 0, false
		}
		delta := address - section.VirtualAddress
		if delta+uint64(width) > section.FileSize {
			return 0, false
		}
		var raw [8]byte
		n, err := artifact.Reader.ReadAt(raw[:width], int64(section.FileOffset+delta))
		if (err != nil && err != io.EOF) || n != width {
			return 0, false
		}
		data := raw[:width]
		var value uint64
		if artifact.Target.ByteOrder == core.BigEndian {
			for _, b := range data {
				value = value<<8 | uint64(b)
			}
		} else {
			for index := len(data) - 1; index >= 0; index-- {
				value = value<<8 | uint64(data[index])
			}
		}
		// A read from a section that cannot change is a constant: a literal pool, a
		// jump table or a string. The value does not have to look like a pointer,
		// because position-independent code adds such a word to the program counter.
		if !section.Writable {
			return value, value != 0
		}
		if value == 0 {
			return 0, false
		}
		if _, ok := artifact.Image.SectionAt(value); ok {
			return value, true
		}
		// A table entry can also hold a segment base rather than an address inside
		// a section: the table says where the image starts, and the code adds the
		// offset of the object. A page-aligned value is such a base.
		if value%0x1000 == 0 {
			return value, true
		}
		return 0, false
	}
}

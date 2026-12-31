// Package service is the orchestration layer. It classifies an input, picks a
// backend, applies the shared limits, and returns the unified schema. The CLI
// and the MCP server both call this package so their answers cannot drift.
package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	corexref "github.com/yaklang/yaklang/common/yak/reify/core/xref"

	"github.com/yaklang/yaklang/common/yak/binary/detect"
	"github.com/yaklang/yaklang/common/yak/binary/schema"
)

// Options carries every knob the CLI and MCP expose. Zero values select the
// per-command defaults documented on each field.
type Options struct {
	// Timeout bounds the backend call. 0 picks the command default.
	Timeout time.Duration
	// Format forces a native loader.
	Format string
	// Arch, Bits, TargetEndian, BaseAddr, HasBaseAddr and TargetMode supply
	// explicit target metadata for headerless firmware loaders (raw, ihex, srec).
	Arch         string
	Bits         int
	TargetEndian string
	BaseAddr     uint64
	HasBaseAddr  bool
	TargetMode   string
	// MaxSymbols caps the symbol list. 0 keeps the default of 500; -1 means no
	// cap.
	MaxSymbols int
	// SymbolsOffset skips that many symbols before the cap applies.
	SymbolsOffset int
	SymbolInclude string
	SymbolKind    string
	Debuglink     string
	DebugFile     string
	Inline        bool
	// FunctionLimit caps the recovered function list. 0 keeps 500; -1 means no
	// cap. FunctionOffset skips that many entries.
	FunctionLimit  int
	FunctionOffset int
	SkipFunctions  bool
	// Filter keeps functions whose name or address contains the text.
	Filter string
	// Targets are the image addresses an xref command searches for.
	Targets []uint64
	// MaxRefs caps an xref scan.
	MaxRefs int
	// XrefWithValues decodes the target of each hit.
	XrefWithValues bool
	// XrefFromStrings turns matching string addresses into xref targets.
	XrefFromStrings string
	DebuglinkVerify bool
	ImportsWithPLT  bool
	// StrictBoundary disables extension of heuristic function boundaries.
	StrictBoundary bool
	// ExternalData moves source data blobs out of the JSON answer. InlineData
	// forces all referenced data sections inline without the default 64 KiB cap.
	// CodeOnly drops the inline data initializers and keeps the C bodies.
	ExternalData  bool
	InlineData    bool
	CodeOnly      bool
	LineAddresses bool
	NoExterns     bool
	// SourceMap asks a source render to include the line-to-instruction map.
	SourceMap bool
	// Addr, ExtractKind, ExtractSize, MaxBytes, Endian and FileOffset select
	// one typed data extraction.
	Addr             string
	ExtractAddresses []uint64
	ExtractContext   int
	ExtractSection   string
	ExtractSymbol    string
	ExtractKind      string
	ExtractSize      uint64
	MaxBytes         uint64
	Endian           string
	FileOffset       bool
	// MinFields is the smallest recovered aggregate. 0 keeps the backend
	// default of 2.
	MinFields int
	// StructMembers keeps the raw SSA member ids in the structs answer.
	StructMembers bool
	// MaxStructs caps the struct list. 0 means all.
	MaxStructs int
	// Func, Address and Size select one lift region. TraceLine selects one
	// pseudo-source line for `trace --func NAME --line N`.
	Func      string
	TraceLine int
	Address   string
	Size      string
	All       bool
	// Force renders a lift region the decoder flagged as non-code.
	Force                   bool
	Range                   string
	ResolveTargets          bool
	WithFunction            bool
	CallDirection           string
	CallDepth               int
	CallAll                 bool
	CallReverse             bool
	DynamicReachability     bool
	FunctionsCheckBoundary  bool
	FunctionsCheckAddress   string
	JumpTables              bool
	TableAddress            uint64
	TableStride             uint64
	TableCount              int
	TableFields             []string
	TableResolveRelocations bool
	TableDerefString        bool
	TableAllowZeroRows      bool
	Mode                    string
	AsmSyntax               string
	Annotate                string
	AnnotateOnly            bool
	// Section and the call-graph switches select a larger lift scope.
	Section         string
	Callers         bool
	Callees         bool
	SelfContained   bool
	ClassScope      bool
	ClassScopeLimit int
	Fast            bool
	Workers         int
	// Class, Source, MaxClasses and JDKVersion control the Java backend.
	Class      string
	Source     bool
	MaxClasses int
	JDKVersion int
	// Struct filters recovered structures by ID or name.
	Struct string
	// Offset skips the first N structures or classes.
	Offset int
	// Deterministic clears timing fields so two runs of one input produce
	// byte-identical JSON.
	Deterministic bool
	// ConstantKind, ConstantValue and the bounds select one constant search.
	ConstantKind            string
	ConstantValue           string
	ConstantMinLen          uint64
	ConstantMaxLen          uint64
	ConstantSections        []string
	ConstantEncoding        string
	ConstantCaseInsensitive bool
	ConstantSubstring       bool
	ConstantRegex           bool
	ConstantLimit           int
	ConstantOffset          int
	ConstantMaxRawBytes     uint64
	ConstantMaxPreview      uint64
	ConstantEndian          string
	ConstantAround          int
	ConstantWithRefs        bool
	// String pool controls.
	StringsMinLen   uint64
	StringsEncoding string
	StringsSections []string
	StringsStart    uint64
	StringsEnd      uint64
	StringsCount    bool
	StringsUsedBy   string
	StringsWithRefs bool
	// Dump controls.
	DumpSection  string
	DumpAddress  uint64
	DumpSize     uint64
	DumpMaxBytes uint64
	DumpClamp    bool
	// LineAddress selects addr2line.
	LineAddress uint64
	// ListLimit and ListOffset page the strings pool.
	ListLimit  int
	ListOffset int
	// SkipInstructions, IncludeRelocations, IncludeDataPointers and IncludeGOT
	// select xref sources. All are off only when the caller explicitly asks
	// for a narrower source set.
	SkipInstructions       bool
	IncludeRelocations     bool
	IncludeDataPointers    bool
	IncludeGOT             bool
	IncludeCallTargets     bool
	FunctionsView          string
	FunctionsCount         bool
	SectionsProgramHeaders bool
	// Project store controls. ProjectFunction is a name, 0xADDR or @0xADDR;
	// ProjectAll selects every function; ProjectLimit and ProjectOffset page
	// the analyze-all target list and the project list.
	ProjectStore string
	// CacheKeyExtra disambiguates reports built from a function list.
	CacheKeyExtra string
	// CacheStatus adds the cache decision block to the report.
	CacheStatus     bool
	NoCache         bool
	Refresh         bool
	ProjectID       string
	ProjectBinary   string
	ProjectFunction string
	ProjectAll      bool
	ProjectForce    bool
	ProjectDryRun   bool
	// ProjectMaxSize and ProjectOlderThan drive the gc policy. They keep the
	// text form the caller wrote (2GB, 7d) and the service parses them.
	ProjectMaxSize   string
	ProjectOlderThan string
	ProjectMode      string
	ProjectLimit     int
	ProjectOffset    int
	// Progress receives throttled scan ticks.
	Progress func(Progress)
}

// Progress is one scan tick with the service's stable shape.
type Progress struct {
	Phase     string
	Done      uint64
	Total     uint64
	Refs      int
	Functions int
	ElapsedMS int64
}

func normalizeForcedFormat(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "rawbin", "bin":
		return "raw"
	case "hex", "intelhex", "intel-hex":
		return "ihex"
	case "srecord", "s-record", "mot":
		return "srec"
	case "wasm32":
		return "wasm"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func classifyInput(ctx context.Context, path string, o Options) (detect.Info, Options, string, error) {
	o = mergeCacheOptions(ctx, o)
	if o.Bits != 0 && o.Bits != 16 && o.Bits != 32 && o.Bits != 64 {
		return detect.Info{Kind: schema.KindUnknown, Format: "unknown"}, o, schema.CodeUsage,
			fmt.Errorf("invalid --bits %d (want 16, 32, or 64)", o.Bits)
	}
	if te := strings.ToLower(strings.TrimSpace(o.TargetEndian)); te != "" {
		switch te {
		case "little", "le", "lsb", "big", "be", "msb":
		default:
			return detect.Info{Kind: schema.KindUnknown, Format: "unknown"}, o, schema.CodeUsage,
				fmt.Errorf("invalid --endian %q (want little or big)", o.TargetEndian)
		}
	}
	info, err := detect.Classify(path)
	if err != nil {
		return detect.Info{Kind: schema.KindUnknown, Format: "unknown"}, o, schema.CodeBackendFailed, err
	}
	if forced := normalizeForcedFormat(o.Format); forced != "" {
		o.Format = forced
		if forced == "raw" && strings.TrimSpace(o.Arch) == "" {
			return detect.Info{Kind: schema.KindNative, Format: "raw"}, o, schema.CodeUsage,
				fmt.Errorf("raw binary requires explicit target architecture (specify --arch / MCP arch, e.g. --loader raw --arch cortex-m --base-addr 0x08000000)")
		}
		return detect.Info{Kind: schema.KindNative, Format: forced}, o, "", nil
	}
	if info.Kind == schema.KindUnknown && (o.Arch != "" || o.Bits != 0 || o.TargetEndian != "" || o.HasBaseAddr) {
		return info, o, schema.CodeUsage,
			fmt.Errorf("raw binary input carries no container header; explicitly specify --loader raw (or MCP loader=\"raw\") along with --arch")
	}
	return info, o, "", nil
}

func applyNativeLoadOptions(o Options, dst nativeOptions) nativeOptions {
	if dst.Format == "" {
		dst.Format = o.Format
	}
	if dst.Arch == "" {
		dst.Arch = o.Arch
	}
	if dst.Bits == 0 {
		dst.Bits = o.Bits
	}
	if dst.TargetEndian == "" {
		dst.TargetEndian = o.TargetEndian
	}
	if !dst.HasBaseAddr && o.HasBaseAddr {
		dst.BaseAddr = o.BaseAddr
		dst.HasBaseAddr = true
	}
	if dst.TargetMode == "" {
		dst.TargetMode = o.TargetMode
	}
	return dst
}

// Detect identifies an input and, for native images, reports symbols and
// language metadata. Default timeout: 60s.
func DetectUncached(ctx context.Context, path string, o Options) *schema.Report {
	report := schema.New("detect")
	report.Backend = schema.BackendYaklangReify
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	info, o, errCode, err := classifyInput(ctx, path, o)
	if err != nil {
		report.Kind, report.Format = info.Kind, info.Format
		return fail(report, errCode, err)
	}
	report.Kind, report.Format = info.Kind, info.Format
	if info.Note != "" {
		report.AddDiagnostic("info", "detect_note", info.Note)
	}

	runCtx, cancel := withTimeout(ctx, o.Timeout, 60*time.Second)
	defer cancel()

	switch info.Kind {
	case schema.KindNative:
		report.Backend = schema.BackendYaklangReify
		output, backendErr := nativeDetect(runCtx, path, applyNativeLoadOptions(o, nativeOptions{
			Format: o.Format, MaxSymbols: o.MaxSymbols, SymbolsOffset: o.SymbolsOffset,
			SymbolInclude: o.SymbolInclude, SymbolKind: o.SymbolKind,
			Debuglink: o.Debuglink, DebugFile: o.DebugFile,
			DebuglinkVerify: o.DebuglinkVerify,
			FunctionLimit:   o.FunctionLimit, FunctionOffset: o.FunctionOffset,
			SkipFunctions: o.SkipFunctions,
		}))
		if output != nil {
			output.Input = input
			output.Kind, output.Format = info.Kind, fallback(output.Format, info.Format)
			report = output
		}
		if backendErr != nil {
			return fail(report, classify(backendErr), backendErr)
		}
	case schema.KindJava:
		report.Backend = schema.BackendJavaJive
		output, backendErr := javaDetect(runCtx, path, javaOptions{})
		if output != nil {
			output.Input = input
			output.Kind = schema.KindJava
			report = output
		}
		if backendErr != nil {
			return fail(report, classify(backendErr), backendErr)
		}
	case schema.KindDotNet:
		report.Backend = schema.BackendYaklangReify
		output, backendErr := nativeDetect(runCtx, path, applyNativeLoadOptions(o, nativeOptions{
			Format: o.Format, MaxSymbols: o.MaxSymbols, SymbolsOffset: o.SymbolsOffset,
			SymbolInclude: o.SymbolInclude, SymbolKind: o.SymbolKind,
			Debuglink: o.Debuglink, DebugFile: o.DebugFile,
			DebuglinkVerify: o.DebuglinkVerify,
			FunctionLimit:   o.FunctionLimit, FunctionOffset: o.FunctionOffset,
			SkipFunctions: o.SkipFunctions,
		}))
		if output != nil {
			output.Input = input
			output.Kind, output.Format = schema.KindDotNet, "pe-dotnet"
			report = output
		}
		if backendErr != nil {
			return fail(report, classify(backendErr), backendErr)
		}
	default:
		return fail(report, schema.CodeUnsupportedInput,
			fmt.Errorf("unsupported input: kind=%s format=%s%s", info.Kind, info.Format, noteSuffix(info.Note)))
	}
	return deterministic(report, o)
}

// Structs recovers aggregate layouts from a native image. Default timeout:
// 10m.
func StructsUncached(ctx context.Context, path string, o Options) *schema.Report {
	report := schema.New("structs")
	report.Backend = schema.BackendYaklangReify
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	info, o, errCode, err := classifyInput(ctx, path, o)
	if err != nil {
		report.Kind, report.Format = info.Kind, info.Format
		return fail(report, errCode, err)
	}
	report.Kind, report.Format = info.Kind, info.Format
	if info.Kind != schema.KindNative && info.Kind != schema.KindDotNet {
		if info.Note != "" {
			report.AddDiagnostic("info", "detect_note", info.Note)
		}
		return fail(report, schema.CodeUnsupportedInput,
			fmt.Errorf("structs needs a native image, got kind=%s format=%s; use reify java for class and jar inputs", info.Kind, info.Format))
	}

	runCtx, cancel := withTimeout(ctx, o.Timeout, 10*time.Minute)
	defer cancel()

	output, backendErr := nativeStructs(runCtx, path, applyNativeLoadOptions(o, nativeOptions{
		Format:        o.Format,
		MaxSymbols:    o.MaxSymbols,
		MinFields:     o.MinFields,
		Function:      o.Func,
		Address:       o.Address,
		Size:          o.Size,
		Callees:       o.Callees,
		StructMembers: o.StructMembers,
	}))
	if output != nil {
		output.Input = input
		output.Kind, output.Format = info.Kind, fallback(output.Format, info.Format)
		report = output
	}
	if backendErr != nil {
		return fail(report, classify(backendErr), backendErr)
	}
	if o.Struct != "" {
		filtered := report.Structs[:0]
		for _, candidate := range report.Structs {
			if candidate.ID == o.Struct || candidate.Name == o.Struct {
				filtered = append(filtered, candidate)
			}
		}
		report.Structs = filtered
	}
	if o.Offset > 0 {
		if o.Offset >= len(report.Structs) {
			report.Structs = nil
		} else {
			report.Structs = report.Structs[o.Offset:]
		}
	}
	if o.MaxStructs > 0 && len(report.Structs) > o.MaxStructs {
		report.Structs = report.Structs[:o.MaxStructs]
		report.MarkTruncated("structs")
	}
	return deterministic(report, o)
}

// Lift renders one representation layer. mode defaults to ssair when empty.
// Default timeout: 10m.
func LiftUncached(ctx context.Context, path string, o Options) *schema.Report {
	report := schema.New("lift")
	report.Backend = schema.BackendYaklangReify
	o.Func = normalizeFunctionSelector(o.Func)
	if o.Mode == "" {
		o.Mode = "ssair"
	}
	if o.Func != "" && o.Address != "" {
		report.Input, _ = describe(path)
		return fail(report, schema.CodeUsage, fmt.Errorf("--func and --address are mutually exclusive"))
	}
	runCtx, cancel := withTimeout(ctx, o.Timeout, 10*time.Minute)
	defer cancel()

	boundarySynthesized := false
	var synthesizedAddress, synthesizedSize uint64
	if o.Address != "" && o.Size == "" {
		// --addr alone lifts the whole function that contains the address,
		// matching `reify disasm --addr` (native images only; .NET resolves by method RVA/token).
		input, inputErr := describe(path)
		report.Input = input
		if inputErr != nil {
			return fail(report, schema.CodeInputNotFound, inputErr)
		}
		if infoPre, oPre, _, cerr := classifyInput(ctx, path, o); cerr == nil && infoPre.Kind == schema.KindNative {
			address, size, ownerName, err := nativeResolveFunctionAt(runCtx, path, applyNativeLoadOptions(oPre, nativeOptions{
				Format: oPre.Format, Address: o.Address, DebugFile: o.DebugFile,
			}))
			if err != nil {
				report.Input, _ = describe(path)
				if errors.Is(err, ErrAddressNotInFunction) {
					return fail(report, schema.CodeAddrUnmapped, err)
				}
				return fail(report, classify(err), err)
			}
			if ownerName == "" {
				boundarySynthesized = true
				synthesizedAddress, synthesizedSize = address, size
			}
			o.Address = fmt.Sprintf("0x%x", address)
			o.Size = fmt.Sprintf("0x%x", size)
		}
	} else if o.Size != "" && o.Address == "" {
		report.Input, _ = describe(path)
		return fail(report, schema.CodeUsage, fmt.Errorf("--size requires --addr"))
	}
	switch o.Mode {
	case "asm", "lowir", "ssair", "source", "all":
	default:
		report.Input, _ = describe(path)
		return fail(report, schema.CodeUsage, fmt.Errorf("unknown lift mode %q (want asm, lowir, ssair, source or all)", o.Mode))
	}
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	info, o, errCode, err := classifyInput(ctx, path, o)
	if err != nil {
		report.Kind, report.Format = info.Kind, info.Format
		return fail(report, errCode, err)
	}
	report.Kind, report.Format = info.Kind, info.Format
	if info.Kind != schema.KindNative && info.Kind != schema.KindDotNet {
		return fail(report, schema.CodeUnsupportedInput,
			fmt.Errorf("lift needs a native image, got kind=%s format=%s; use reify java for class and jar inputs", info.Kind, info.Format))
	}

	output, backendErr := nativeLift(runCtx, path, o.Mode, applyNativeLoadOptions(o, nativeOptions{
		Format:             o.Format,
		MaxSymbols:         o.MaxSymbols,
		SymbolsOffset:      o.SymbolsOffset,
		Function:           o.Func,
		Address:            o.Address,
		Size:               o.Size,
		Force:              o.Force,
		All:                o.All,
		ResolveTargets:     o.ResolveTargets,
		WithFunction:       o.WithFunction,
		JumpTables:         o.JumpTables,
		AsmSyntax:          o.AsmSyntax,
		Annotate:           o.Annotate,
		AnnotateOnly:       o.AnnotateOnly,
		Section:            o.Section,
		Callers:            o.Callers,
		Callees:            o.Callees,
		SelfContained:      o.SelfContained,
		ClassScope:         o.ClassScope,
		ClassScopeLimit:    o.ClassScopeLimit,
		Fast:               o.Fast,
		Workers:            o.Workers,
		ExternalData:       o.ExternalData,
		InlineData:         o.InlineData,
		CodeOnly:           o.CodeOnly,
		LineAddresses:      o.LineAddresses,
		NoExterns:          o.NoExterns,
		SourceMap:          o.SourceMap,
		StrictBoundary:     o.StrictBoundary,
		IncludeCallTargets: o.IncludeCallTargets,
		DebugFile:          o.DebugFile,
	}))
	report.ResolveTargets = o.ResolveTargets
	if output != nil {
		output.Input = input
		output.Kind, output.Format = info.Kind, fallback(output.Format, info.Format)
		report = output
	}
	if boundarySynthesized {
		report.AddDiagnostic("warning", "boundary-synthesized",
			fmt.Sprintf("0x%x is not a recovered function start; lifted from the address with a heuristic %d-byte extent", synthesizedAddress, synthesizedSize))
	}
	if backendErr != nil {
		return fail(report, classify(backendErr), backendErr)
	}
	return deterministic(report, o)
}

// Disasm renders assembly. Default timeout: 10m.
func DisasmUncached(ctx context.Context, path string, o Options) *schema.Report {
	report := schema.New("disasm")
	report.Backend = schema.BackendYaklangReify
	o.Func = normalizeFunctionSelector(o.Func)
	if o.Func != "" && o.Address != "" {
		report.Input, _ = describe(path)
		return fail(report, schema.CodeUsage, fmt.Errorf("--func and --address are mutually exclusive"))
	}
	runCtx, cancel := withTimeout(ctx, o.Timeout, 10*time.Minute)
	defer cancel()

	boundarySynthesized := false
	var synthesizedAddress, synthesizedSize uint64
	if o.Address != "" && o.Size == "" {
		// --addr alone renders the whole function that contains the address (native images only).
		input, inputErr := describe(path)
		report.Input = input
		if inputErr != nil {
			return fail(report, schema.CodeInputNotFound, inputErr)
		}
		if infoPre, oPre, _, cerr := classifyInput(ctx, path, o); cerr == nil && infoPre.Kind == schema.KindNative {
			address, size, ownerName, err := nativeResolveFunctionAt(runCtx, path, applyNativeLoadOptions(oPre, nativeOptions{
				Format: oPre.Format, Address: o.Address, DebugFile: o.DebugFile,
			}))
			if err != nil {
				report.Input, _ = describe(path)
				if errors.Is(err, ErrAddressNotInFunction) {
					return fail(report, schema.CodeAddrUnmapped, err)
				}
				return fail(report, classify(err), err)
			}
			if ownerName == "" {
				boundarySynthesized = true
				synthesizedAddress, synthesizedSize = address, size
			}
			o.Address = fmt.Sprintf("0x%x", address)
			o.Size = fmt.Sprintf("0x%x", size)
		}
	} else if o.Size != "" && o.Address == "" {
		report.Input, _ = describe(path)
		return fail(report, schema.CodeUsage, fmt.Errorf("--size requires --addr"))
	}
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	info, o, errCode, err := classifyInput(ctx, path, o)
	if err != nil {
		report.Kind, report.Format = info.Kind, info.Format
		return fail(report, errCode, err)
	}
	report.Kind, report.Format = info.Kind, info.Format
	if info.Kind != schema.KindNative && info.Kind != schema.KindDotNet {
		return fail(report, schema.CodeUnsupportedInput,
			fmt.Errorf("disasm needs a native image, got kind=%s format=%s; use reify java for class and jar inputs", info.Kind, info.Format))
	}

	output, backendErr := nativeDisasm(runCtx, path, applyNativeLoadOptions(o, nativeOptions{
		Format:             o.Format,
		MaxSymbols:         o.MaxSymbols,
		SymbolsOffset:      o.SymbolsOffset,
		Function:           o.Func,
		Address:            o.Address,
		Size:               o.Size,
		All:                o.All,
		ResolveTargets:     o.ResolveTargets,
		WithFunction:       o.WithFunction,
		JumpTables:         o.JumpTables,
		AsmSyntax:          o.AsmSyntax,
		Annotate:           o.Annotate,
		AnnotateOnly:       o.AnnotateOnly,
		Section:            o.Section,
		Callers:            o.Callers,
		Callees:            o.Callees,
		SelfContained:      o.SelfContained,
		ClassScope:         o.ClassScope,
		ClassScopeLimit:    o.ClassScopeLimit,
		Fast:               o.Fast,
		Workers:            o.Workers,
		StrictBoundary:     o.StrictBoundary,
		IncludeCallTargets: o.IncludeCallTargets,
		DebugFile:          o.DebugFile,
	}))
	if output != nil {
		output.Input = input
		output.Kind, output.Format = info.Kind, fallback(output.Format, info.Format)
		report = output
	}
	if boundarySynthesized {
		report.AddDiagnostic("warning", "boundary-synthesized",
			fmt.Sprintf("0x%x is not a recovered function start; decoded from the address with a heuristic %d-byte extent", synthesizedAddress, synthesizedSize))
	}
	if backendErr != nil {
		return fail(report, classify(backendErr), backendErr)
	}
	return deterministic(report, o)
}

// Explain merges function, section, symbol, xref and disassembly facts for one
// address. Default timeout: 10m.
func ExplainUncached(ctx context.Context, path string, o Options) *schema.Report {
	report := schema.New("explain")
	report.Backend = schema.BackendYaklangReify
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	info, o, errCode, err := classifyInput(ctx, path, o)
	if err != nil {
		report.Kind, report.Format = info.Kind, info.Format
		return fail(report, errCode, err)
	}
	report.Kind, report.Format = info.Kind, info.Format
	if info.Kind != schema.KindNative && info.Kind != schema.KindDotNet {
		return fail(report, schema.CodeUnsupportedInput,
			fmt.Errorf("explain needs a native image, got kind=%s format=%s", info.Kind, info.Format))
	}
	runCtx, cancel := withTimeout(ctx, o.Timeout, 10*time.Minute)
	defer cancel()
	output, backendErr := nativeExplain(runCtx, path, applyNativeLoadOptions(o, nativeOptions{
		Format: o.Format, MaxSymbols: o.MaxSymbols, SymbolsOffset: o.SymbolsOffset,
		Address: o.Address, DebugFile: o.DebugFile,
	}))
	if output != nil {
		output.Input = input
		output.Kind, output.Format = info.Kind, fallback(output.Format, info.Format)
		report = output
	}
	if backendErr != nil {
		return fail(report, classify(backendErr), backendErr)
	}
	return deterministic(report, o)
}

// Extract decodes one typed value from a file address. Default timeout: 60s.
func ExtractUncached(ctx context.Context, path string, o Options) *schema.Report {
	report := schema.New("extract")
	report.Backend = schema.BackendYaklangReify
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	info, o, errCode, err := classifyInput(ctx, path, o)
	if err != nil {
		report.Kind, report.Format = info.Kind, info.Format
		return fail(report, errCode, err)
	}
	report.Kind, report.Format = info.Kind, info.Format
	if info.Kind != schema.KindNative && info.Kind != schema.KindDotNet {
		return fail(report, schema.CodeUnsupportedInput,
			fmt.Errorf("extract needs a native image, got kind=%s format=%s", info.Kind, info.Format))
	}
	addresses := o.ExtractAddresses
	if len(addresses) == 0 {
		if strings.TrimSpace(o.Addr) != "" {
			address, err := parseExtractAddress(o.Addr)
			if err != nil {
				return fail(report, schema.CodeUsage, err)
			}
			addresses = []uint64{address}
		} else if o.ExtractSection == "" && o.ExtractSymbol == "" {
			return fail(report, schema.CodeUsage, fmt.Errorf("--addr, --addresses, --section or --symbol is required"))
		}
	}
	runCtx, cancel := withTimeout(ctx, o.Timeout, 60*time.Second)
	defer cancel()
	output, backendErr := nativeExtract(runCtx, path, applyNativeLoadOptions(o, nativeOptions{
		Format:            o.Format,
		ExtractAddress:    firstAddress(addresses),
		ExtractAddresses:  addresses,
		ExtractContext:    o.ExtractContext,
		ExtractSection:    o.ExtractSection,
		ExtractSymbol:     o.ExtractSymbol,
		ExtractFileOffset: o.FileOffset,
		ExtractKind:       o.ExtractKind,
		ExtractSize:       o.ExtractSize,
		ExtractMaxBytes:   o.MaxBytes,
		ExtractEndian:     o.Endian, DebugFile: o.DebugFile, Debuglink: o.Debuglink,
	}))
	if output != nil {
		output.Input = input
		output.Kind, output.Format = info.Kind, fallback(output.Format, info.Format)
		report = output
	}
	if backendErr != nil {
		return fail(report, classify(backendErr), backendErr)
	}
	return deterministic(report, o)
}

func firstAddress(addresses []uint64) uint64 {
	if len(addresses) == 0 {
		return 0
	}
	return addresses[0]
}

func parseExtractAddress(raw string) (uint64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, fmt.Errorf("--addr is required")
	}
	value, err := strconv.ParseUint(raw, 0, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid --addr %q: use a decimal or 0x-prefixed value", raw)
	}
	return value, nil
}

// Functions lists recovered function boundaries without decoding bodies.
// Default timeout: 2m.
func FunctionsUncached(ctx context.Context, path string, o Options) *schema.Report {
	report := schema.New("functions")
	report.Backend = schema.BackendYaklangReify
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	info, o, errCode, err := classifyInput(ctx, path, o)
	if err != nil {
		report.Kind, report.Format = info.Kind, info.Format
		return fail(report, errCode, err)
	}
	report.Kind, report.Format = info.Kind, info.Format
	if info.Kind != schema.KindNative && info.Kind != schema.KindDotNet {
		return fail(report, schema.CodeUnsupportedInput,
			fmt.Errorf("functions needs a native image, got kind=%s format=%s; use reify java for class and jar inputs", info.Kind, info.Format))
	}
	runCtx, cancel := withTimeout(ctx, o.Timeout, 2*time.Minute)
	defer cancel()
	output, backendErr := nativeFunctions(runCtx, path, applyNativeLoadOptions(o, nativeOptions{
		Format:                 o.Format,
		MaxSymbols:             o.MaxSymbols,
		SymbolsOffset:          o.SymbolsOffset,
		FunctionLimit:          o.FunctionLimit,
		FunctionOffset:         o.FunctionOffset,
		FuncFilter:             o.Filter,
		FunctionsView:          o.FunctionsView,
		FunctionsCount:         o.FunctionsCount,
		FunctionsCheckBoundary: o.FunctionsCheckBoundary,
		FunctionsCheckAddress:  o.FunctionsCheckAddress,
		DebugFile:              o.DebugFile,
	}))
	if output != nil {
		output.Input = input
		output.Kind, output.Format = info.Kind, fallback(output.Format, info.Format)
		report = output
	}
	if backendErr != nil {
		return fail(report, classify(backendErr), backendErr)
	}
	return deterministic(report, o)
}

// Sections lists image sections. Default timeout: 60s.
func SectionsUncached(ctx context.Context, path string, o Options) *schema.Report {
	report := schema.New("sections")
	report.Backend = schema.BackendYaklangReify
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	info, o, errCode, err := classifyInput(ctx, path, o)
	if err != nil {
		report.Kind, report.Format = info.Kind, info.Format
		return fail(report, errCode, err)
	}
	report.Kind, report.Format = info.Kind, info.Format
	if info.Kind != schema.KindNative && info.Kind != schema.KindDotNet {
		return fail(report, schema.CodeUnsupportedInput,
			fmt.Errorf("sections needs a native image, got kind=%s format=%s; use reify java for class and jar inputs", info.Kind, info.Format))
	}
	runCtx, cancel := withTimeout(ctx, o.Timeout, 60*time.Second)
	defer cancel()
	output, backendErr := nativeSections(runCtx, path, applyNativeLoadOptions(o, nativeOptions{
		Format: o.Format, SectionsProgramHeaders: o.SectionsProgramHeaders,
		ListLimit: o.ListLimit, ListOffset: o.ListOffset, DebugFile: o.DebugFile,
	}))
	if output != nil {
		output.Input = input
		output.Kind, output.Format = info.Kind, fallback(output.Format, info.Format)
		report = output
	}
	if backendErr != nil {
		return fail(report, classify(backendErr), backendErr)
	}
	return deterministic(report, o)
}

// Imports lists dynamic imports with an optional PLT join. Default timeout: 60s.
func ImportsUncached(ctx context.Context, path string, o Options) *schema.Report {
	report := schema.New("imports")
	report.Backend = schema.BackendYaklangReify
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	info, o, errCode, err := classifyInput(ctx, path, o)
	if err != nil {
		report.Kind, report.Format = info.Kind, info.Format
		return fail(report, errCode, err)
	}
	report.Kind, report.Format = info.Kind, info.Format
	if info.Kind != schema.KindNative && info.Kind != schema.KindDotNet {
		return fail(report, schema.CodeUnsupportedInput, fmt.Errorf("imports needs a native image"))
	}
	runCtx, cancel := withTimeout(ctx, o.Timeout, time.Minute)
	defer cancel()
	output, backendErr := nativeImports(runCtx, path, applyNativeLoadOptions(o, nativeOptions{
		Format: o.Format, ListLimit: o.ListLimit, ListOffset: o.ListOffset,
		ImportsWithPLT: o.ImportsWithPLT, DebugFile: o.DebugFile,
	}))
	if output != nil {
		output.Input = input
		output.Kind, output.Format = info.Kind, fallback(output.Format, info.Format)
		report = output
	}
	if backendErr != nil {
		return fail(report, classify(backendErr), backendErr)
	}
	return deterministic(report, o)
}

// Debuglink reports and optionally verifies .gnu_debuglink.
func DebuglinkUncached(ctx context.Context, path string, o Options) *schema.Report {
	report := schema.New("debuglink")
	report.Backend = schema.BackendYaklangReify
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	info, o, errCode, err := classifyInput(ctx, path, o)
	if err != nil {
		report.Kind, report.Format = info.Kind, info.Format
		return fail(report, errCode, err)
	}
	report.Kind, report.Format = info.Kind, info.Format
	if info.Kind != schema.KindNative && info.Kind != schema.KindDotNet {
		return fail(report, schema.CodeUnsupportedInput, fmt.Errorf("debuglink needs a native image"))
	}
	runCtx, cancel := withTimeout(ctx, o.Timeout, time.Minute)
	defer cancel()
	output, backendErr := nativeDebuglink(runCtx, path, applyNativeLoadOptions(o, nativeOptions{
		Format: o.Format, DebugFile: o.DebugFile, DebuglinkVerify: o.DebuglinkVerify,
	}))
	if output != nil {
		output.Input = input
		output.Kind, output.Format = info.Kind, fallback(output.Format, info.Format)
		report = output
	}
	if backendErr != nil {
		return fail(report, classify(backendErr), backendErr)
	}
	return deterministic(report, o)
}

// Xref finds direct references to one or more addresses. Default timeout: 5m.
func XrefUncached(ctx context.Context, path string, o Options) *schema.Report {
	report := schema.New("xref")
	report.Backend = schema.BackendYaklangReify
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	info, o, errCode, err := classifyInput(ctx, path, o)
	if err != nil {
		report.Kind, report.Format = info.Kind, info.Format
		return fail(report, errCode, err)
	}
	report.Kind, report.Format = info.Kind, info.Format
	if info.Kind != schema.KindNative && info.Kind != schema.KindDotNet {
		return fail(report, schema.CodeUnsupportedInput,
			fmt.Errorf("xref needs a native image, got kind=%s format=%s; use reify java for class and jar inputs", info.Kind, info.Format))
	}
	if len(o.Targets) == 0 && strings.TrimSpace(o.XrefFromStrings) == "" {
		return fail(report, schema.CodeUsage, fmt.Errorf("xref requires --address or --from-strings"))
	}
	runCtx, cancel := withTimeout(ctx, o.Timeout, 5*time.Minute)
	defer cancel()
	var progress func(corexref.Progress)
	if o.Progress != nil {
		callback := o.Progress
		progress = func(p corexref.Progress) {
			callback(Progress{Phase: p.Phase, Done: p.Done, Total: p.Total, Refs: p.Refs, Functions: p.Functions, ElapsedMS: p.ElapsedMS})
		}
	}
	output, backendErr := nativeXref(runCtx, path, applyNativeLoadOptions(o, nativeOptions{
		Format:              o.Format,
		Targets:             o.Targets,
		MaxRefs:             o.MaxRefs,
		XrefWithValues:      o.XrefWithValues,
		XrefFromStrings:     o.XrefFromStrings,
		SkipInstructions:    o.SkipInstructions,
		IncludeRelocations:  o.IncludeRelocations,
		IncludeDataPointers: o.IncludeDataPointers,
		IncludeGOT:          o.IncludeGOT,
		Progress:            progress,
	}))
	if output != nil {
		output.Input = input
		output.Kind, output.Format = info.Kind, fallback(output.Format, info.Format)
		report = output
	}
	if backendErr != nil {
		return fail(report, classify(backendErr), backendErr)
	}
	return deterministic(report, o)
}

// Constants searches one typed value. Default timeout: 60s.
func ConstantsUncached(ctx context.Context, path string, o Options) *schema.Report {
	report := schema.New("constants")
	report.Backend = schema.BackendYaklangReify
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	info, o, errCode, err := classifyInput(ctx, path, o)
	if err != nil {
		report.Kind, report.Format = info.Kind, info.Format
		return fail(report, errCode, err)
	}
	report.Kind, report.Format = info.Kind, info.Format
	if info.Kind != schema.KindNative && info.Kind != schema.KindDotNet {
		return fail(report, schema.CodeUnsupportedInput,
			fmt.Errorf("constants needs a native image, got kind=%s format=%s; use reify java for class and jar inputs", info.Kind, info.Format))
	}
	if o.ConstantValue == "" {
		return fail(report, schema.CodeUsage, fmt.Errorf("constants requires --value"))
	}
	runCtx, cancel := withTimeout(ctx, o.Timeout, time.Minute)
	defer cancel()
	output, backendErr := nativeConstants(runCtx, path, applyNativeLoadOptions(o, nativeOptions{
		Format: o.Format, ConstantKind: o.ConstantKind, ConstantValue: o.ConstantValue,
		ConstantMinLen: o.ConstantMinLen, ConstantMaxLen: o.ConstantMaxLen, ConstantSections: o.ConstantSections,
		ConstantEncoding: o.ConstantEncoding, ConstantCaseInsensitive: o.ConstantCaseInsensitive,
		ConstantSubstring: o.ConstantSubstring, ConstantRegex: o.ConstantRegex,
		ConstantLimit: o.ConstantLimit, ConstantOffset: o.ConstantOffset,
		ConstantMaxRawBytes: o.ConstantMaxRawBytes, ConstantMaxPreview: o.ConstantMaxPreview,
		ConstantEndian: o.ConstantEndian,
		ConstantAround: o.ConstantAround, ConstantWithRefs: o.ConstantWithRefs,
		DebugFile: o.DebugFile,
	}))
	if output != nil {
		output.Input = input
		output.Kind, output.Format = info.Kind, fallback(output.Format, info.Format)
		report = output
	}
	if backendErr != nil {
		return fail(report, classify(backendErr), backendErr)
	}
	return deterministic(report, o)
}

// Relocations lists loader relocations. Default timeout: 60s.
func RelocationsUncached(ctx context.Context, path string, o Options) *schema.Report {
	report := schema.New("relocs")
	report.Backend = schema.BackendYaklangReify
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	info, o, errCode, err := classifyInput(ctx, path, o)
	if err != nil {
		report.Kind, report.Format = info.Kind, info.Format
		return fail(report, errCode, err)
	}
	report.Kind, report.Format = info.Kind, info.Format
	if info.Kind != schema.KindNative && info.Kind != schema.KindDotNet {
		return fail(report, schema.CodeUnsupportedInput, fmt.Errorf("relocs needs a native image"))
	}
	runCtx, cancel := withTimeout(ctx, o.Timeout, time.Minute)
	defer cancel()
	output, backendErr := nativeRelocations(runCtx, path, applyNativeLoadOptions(o, nativeOptions{
		Format: o.Format, ListLimit: o.ListLimit, ListOffset: o.ListOffset,
	}))
	if output != nil {
		output.Input = input
		report = output
	}
	if backendErr != nil {
		return fail(report, classify(backendErr), backendErr)
	}
	return deterministic(report, o)
}

// Dynamic lists dynamic dependencies and symbols. Default timeout: 60s.
func DynamicUncached(ctx context.Context, path string, o Options) *schema.Report {
	report := schema.New("dynamic")
	report.Backend = schema.BackendYaklangReify
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	info, o, errCode, err := classifyInput(ctx, path, o)
	if err != nil {
		report.Kind, report.Format = info.Kind, info.Format
		return fail(report, errCode, err)
	}
	report.Kind, report.Format = info.Kind, info.Format
	if info.Kind != schema.KindNative && info.Kind != schema.KindDotNet {
		return fail(report, schema.CodeUnsupportedInput, fmt.Errorf("dynamic needs a native image"))
	}
	runCtx, cancel := withTimeout(ctx, o.Timeout, time.Minute)
	defer cancel()
	output, backendErr := nativeDynamic(runCtx, path, applyNativeLoadOptions(o, nativeOptions{
		Format: o.Format, ListLimit: o.ListLimit, ListOffset: o.ListOffset,
		DynamicReachability: o.DynamicReachability,
	}))
	if output != nil {
		output.Input = input
		report = output
	}
	if backendErr != nil {
		return fail(report, classify(backendErr), backendErr)
	}
	return deterministic(report, o)
}

// Strings extracts printable runs. Default timeout: 60s.
func StringsUncached(ctx context.Context, path string, o Options) *schema.Report {
	report := schema.New("strings")
	report.Backend = schema.BackendYaklangReify
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	info, o, errCode, err := classifyInput(ctx, path, o)
	if err != nil {
		report.Kind, report.Format = info.Kind, info.Format
		return fail(report, errCode, err)
	}
	report.Kind, report.Format = info.Kind, info.Format
	if info.Kind != schema.KindNative && info.Kind != schema.KindDotNet {
		return fail(report, schema.CodeUnsupportedInput, fmt.Errorf("strings needs a native image"))
	}
	runCtx, cancel := withTimeout(ctx, o.Timeout, time.Minute)
	defer cancel()
	output, backendErr := nativeStrings(runCtx, path, applyNativeLoadOptions(o, nativeOptions{
		Format: o.Format, StringsMinLen: o.StringsMinLen, StringsEncoding: o.StringsEncoding,
		StringsSections: o.StringsSections, StringsLimit: o.ListLimit, StringsOffset: o.ListOffset,
		StringsStart: o.StringsStart, StringsEnd: o.StringsEnd,
		StringsCount:  o.StringsCount,
		StringsUsedBy: o.StringsUsedBy, DebugFile: o.DebugFile,
		StringsWithRefs: o.StringsWithRefs,
	}))
	if output != nil {
		output.Input = input
		report = output
	}
	if backendErr != nil {
		return fail(report, classify(backendErr), backendErr)
	}
	return deterministic(report, o)
}

// Dump renders a section or range as hex and ASCII. Default timeout: 60s.
func DumpUncached(ctx context.Context, path string, o Options) *schema.Report {
	report := schema.New("dump")
	report.Backend = schema.BackendYaklangReify
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	info, o, errCode, err := classifyInput(ctx, path, o)
	if err != nil {
		report.Kind, report.Format = info.Kind, info.Format
		return fail(report, errCode, err)
	}
	report.Kind, report.Format = info.Kind, info.Format
	if info.Kind != schema.KindNative && info.Kind != schema.KindDotNet {
		return fail(report, schema.CodeUnsupportedInput, fmt.Errorf("dump needs a native image"))
	}
	runCtx, cancel := withTimeout(ctx, o.Timeout, time.Minute)
	defer cancel()
	output, backendErr := nativeDump(runCtx, path, applyNativeLoadOptions(o, nativeOptions{
		Format: o.Format, DumpSection: o.DumpSection, DumpAddress: o.DumpAddress,
		DumpSize: o.DumpSize, DumpMaxBytes: o.DumpMaxBytes, DumpClamp: o.DumpClamp,
	}))
	if output != nil {
		output.Input = input
		report = output
	}
	if backendErr != nil {
		return fail(report, classify(backendErr), backendErr)
	}
	return deterministic(report, o)
}

// Addr2Line maps one address through DWARF. Default timeout: 60s.
func Addr2LineUncached(ctx context.Context, path string, o Options) *schema.Report {
	report := schema.New("addr2line")
	report.Backend = schema.BackendYaklangReify
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	info, o, errCode, err := classifyInput(ctx, path, o)
	if err != nil {
		report.Kind, report.Format = info.Kind, info.Format
		return fail(report, errCode, err)
	}
	report.Kind, report.Format = info.Kind, info.Format
	if info.Kind != schema.KindNative && info.Kind != schema.KindDotNet {
		return fail(report, schema.CodeUnsupportedInput, fmt.Errorf("addr2line needs a native image"))
	}
	runCtx, cancel := withTimeout(ctx, o.Timeout, time.Minute)
	defer cancel()
	output, backendErr := nativeAddr2Line(runCtx, path, applyNativeLoadOptions(o, nativeOptions{
		Format: o.Format, LineAddress: o.LineAddress, DebugFile: o.DebugFile,
		Debuglink: o.Debuglink, Inline: o.Inline,
	}))
	if output != nil {
		output.Input = input
		report = output
	}
	if backendErr != nil {
		return fail(report, classify(backendErr), backendErr)
	}
	return deterministic(report, o)
}

// Java lists classes and optionally decompiles one. Default timeout: 5m.
func JavaUncached(ctx context.Context, path string, o Options) *schema.Report {
	report := schema.New("java")
	report.Backend = schema.BackendJavaJive
	o.Class = normalizeClassSelector(o.Class)
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	info, err := detect.Classify(path)
	if err != nil {
		report.Kind, report.Format = schema.KindUnknown, "unknown"
		return fail(report, schema.CodeBackendFailed, err)
	}
	report.Kind, report.Format = info.Kind, info.Format
	if info.Kind != schema.KindJava {
		return fail(report, schema.CodeUnsupportedInput,
			fmt.Errorf("java needs a .class, .jar or directory of classes, got kind=%s format=%s; use reify detect/structs for native images", info.Kind, info.Format))
	}

	runCtx, cancel := withTimeout(ctx, o.Timeout, 5*time.Minute)
	defer cancel()

	maxClasses := o.MaxClasses
	if o.Offset > 0 && maxClasses > 0 {
		maxClasses += o.Offset
	}
	output, backendErr := javaAnalyze(runCtx, path, javaOptions{
		Class:      o.Class,
		Source:     o.Source,
		MaxClasses: maxClasses,
		JDKVersion: o.JDKVersion,
	})
	if output != nil {
		output.Input = input
		output.Kind = schema.KindJava
		output.Format = fallback(output.Format, info.Format)
		report = output
	}
	if backendErr != nil {
		code := classify(backendErr)
		if strings.Contains(backendErr.Error(), "class ") && strings.Contains(backendErr.Error(), "not found") {
			code = schema.CodeClassNotFound
		}
		return fail(report, code, backendErr)
	}
	if report.Java != nil && o.Offset > 0 {
		if o.Offset >= len(report.Java.Classes) {
			report.Java.Classes = nil
		} else {
			report.Java.Classes = report.Java.Classes[o.Offset:]
		}
	}
	if o.MaxClasses > 0 && report.Java != nil && len(report.Java.Classes) > o.MaxClasses {
		report.Java.Classes = report.Java.Classes[:o.MaxClasses]
		report.MarkTruncated("java.classes")
	}
	return deterministic(report, o)
}

// normalizeFunctionSelector accepts either a symbol name or the stable
// "fn:<addr>:<name>" ID printed by the schema. The backend selects functions by
// name, so the ID is reduced to its trailing name.
func normalizeFunctionSelector(s string) string {
	if strings.HasPrefix(s, "fn:") {
		if parts := strings.SplitN(s, ":", 3); len(parts) == 3 && parts[2] != "" {
			return parts[2]
		}
	}
	return s
}

// normalizeClassSelector accepts either the dotted/internal class name or the
// stable "class:<internal/name>" ID.
func normalizeClassSelector(s string) string {
	return strings.TrimPrefix(s, "class:")
}

// ApplyDetail trims a full report for agent consumption. "full" keeps every
// section. "summary" drops lists and rendered text, keeps counts, diagnostics
// and recovered struct layouts, and records what was removed in truncated.
func ApplyDetail(report *schema.Report, detail string) *schema.Report {
	if report == nil {
		return nil
	}
	switch detail {
	case "", "full":
		report.Detail = "full"
		return report
	case "body":
		// body keeps the rendered payload and drops the indexes. A single-function
		// source lift then carries only what a reader needs.
		report.Detail = "body"
		if len(report.Symbols) > 0 {
			report.Symbols = nil
			report.MarkTruncated("symbols")
		}
		if len(report.Functions) > 0 {
			report.Functions = nil
			report.MarkTruncated("functions")
		}
		if len(report.Structs) > 0 {
			report.Structs = nil
			report.MarkTruncated("structs")
		}
		if len(report.Stack) > 0 {
			report.Stack = nil
			report.MarkTruncated("stack")
		}
		if len(report.Sections) > 0 {
			report.Sections = nil
			report.MarkTruncated("sections")
		}
		return report
	case "summary":
		report.Detail = "summary"
		if len(report.Symbols) > 0 {
			report.Symbols = nil
			report.MarkTruncated("symbols")
		}
		if len(report.Functions) > 0 {
			report.Functions = nil
			report.MarkTruncated("functions")
		}
		if len(report.Stack) > 0 {
			report.Stack = nil
			report.MarkTruncated("stack")
		}
		if len(report.Relocations) > 0 {
			// The relocation table is the biggest array in a large PE. A
			// summary answer must not carry it into a pipe.
			report.Relocations = nil
			report.MarkTruncated("relocations")
		}
		if report.Disassembly != "" {
			report.Disassembly = ""
			report.MarkTruncated("disassembly")
		}
		if report.LowIR != "" {
			report.LowIR = ""
			report.MarkTruncated("lowir")
		}
		if report.SSAIR != "" {
			report.SSAIR = ""
			report.MarkTruncated("ssair")
		}
		if report.Source != "" {
			report.Source = ""
			report.MarkTruncated("source")
		}
		if report.Java != nil {
			for index := range report.Java.Classes {
				if len(report.Java.Classes[index].Fields) > 0 || len(report.Java.Classes[index].Methods) > 0 {
					report.Java.Classes[index].Fields = nil
					report.Java.Classes[index].Methods = nil
					report.MarkTruncated("java.members")
				}
			}
		}
	}
	return report
}

func deterministic(report *schema.Report, o Options) *schema.Report {
	if o.Deterministic && report != nil && report.Stats != nil {
		report.Stats.ElapsedMS = 0
		report.Stats.LiftMS = 0
		report.Stats.RecoverMS = 0
	}
	return report
}

// describe fills the input block with the lite identity. The full SHA-256 is
// not part of a command answer: the report cache owns the content digest and
// computes it in parallel with the backend, so hashing again here made every
// extract, dump and search read the whole image twice.
func describe(path string) (schema.Input, error) {
	input, err := schema.DescribeInputWith(path, schema.DescribeOptions{})
	if err != nil {
		return schema.Input{Path: path}, err
	}
	return input, nil
}

func withTimeout(ctx context.Context, configured, fallback time.Duration) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	duration := configured
	if duration <= 0 {
		duration = fallback
	}
	return context.WithTimeout(ctx, duration)
}

func fallback(value, other string) string {
	if value == "" || value == "unknown" {
		return other
	}
	return value
}

func noteSuffix(note string) string {
	if note == "" {
		return ""
	}
	return "; " + note
}

func classify(err error) string {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return schema.CodeTimeout
	}
	if errors.Is(err, errUsage) || errors.Is(err, ErrUsage) {
		return schema.CodeUsage
	}
	msg := err.Error()
	if strings.Contains(msg, "conflicting target options") ||
		strings.Contains(msg, "conflicting --base-addr") ||
		strings.Contains(msg, "requires explicit target architecture") ||
		strings.Contains(msg, "invalid --bits") ||
		strings.Contains(msg, "invalid endian") ||
		strings.Contains(msg, "unknown architecture") {
		return schema.CodeUsage
	}
	return schema.CodeBackendFailed
}

var errUsage = errors.New("usage")

func fail(report *schema.Report, code string, err error) *schema.Report {
	report.Fail(code, err.Error())
	return report
}

// Entry recovers the entry-to-main chain and its call-site arguments.
func EntryUncached(ctx context.Context, path string, o Options) *schema.Report {
	runCtx, cancel := withTimeout(ctx, o.Timeout, time.Minute)
	defer cancel()
	report := schema.New("entry")
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	o = mergeCacheOptions(ctx, o)
	output, backendErr := nativeEntry(runCtx, path, applyNativeLoadOptions(o, nativeOptions{
		Format: o.Format, MaxSymbols: o.MaxSymbols, SymbolsOffset: o.SymbolsOffset,
		DebugFile: o.DebugFile, Debuglink: o.Debuglink,
	}))
	if output != nil {
		output.Input = input
		report = output
	}
	if backendErr != nil {
		return fail(report, classify(backendErr), backendErr)
	}
	return deterministic(report, o)
}

// Calls lists direct callers and callees around one function.
func CallsUncached(ctx context.Context, path string, o Options) *schema.Report {
	runCtx, cancel := withTimeout(ctx, o.Timeout, 5*time.Minute)
	defer cancel()
	report := schema.New("calls")
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	o = mergeCacheOptions(ctx, o)
	output, backendErr := nativeCalls(runCtx, path, applyNativeLoadOptions(o, nativeOptions{
		Format: o.Format, MaxSymbols: o.MaxSymbols, SymbolsOffset: o.SymbolsOffset,
		Function: o.Func, Address: o.Address, DebugFile: o.DebugFile, Debuglink: o.Debuglink,
		CallDirection: o.CallDirection, CallDepth: o.CallDepth,
		CallAll: o.CallAll, CallReverse: o.CallReverse,
	}))
	if output != nil {
		output.Input = input
		report = output
	}
	if backendErr != nil {
		return fail(report, classify(backendErr), backendErr)
	}
	return deterministic(report, o)
}

// Verify samples one address through independent artifact and line paths.
func VerifyUncached(ctx context.Context, path string, o Options) *schema.Report {
	runCtx, cancel := withTimeout(ctx, o.Timeout, time.Minute)
	defer cancel()
	report := schema.New("verify")
	report.Backend = schema.BackendYaklangReify
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	o = mergeCacheOptions(ctx, o)
	output, backendErr := nativeVerify(runCtx, path, applyNativeLoadOptions(o, nativeOptions{
		Format: o.Format, LineAddress: o.LineAddress, DebugFile: o.DebugFile,
	}))
	if output != nil {
		output.Input = input
		report = output
	}
	if backendErr != nil {
		return fail(report, classify(backendErr), backendErr)
	}
	return deterministic(report, o)
}

// Table decodes a fixed-stride array into named fields.
func TableUncached(ctx context.Context, path string, o Options) *schema.Report {
	runCtx, cancel := withTimeout(ctx, o.Timeout, time.Minute)
	defer cancel()
	report := schema.New("table")
	report.Backend = schema.BackendYaklangReify
	input, err := describe(path)
	report.Input = input
	if err != nil {
		return fail(report, schema.CodeInputNotFound, err)
	}
	o = mergeCacheOptions(ctx, o)
	output, backendErr := nativeTable(runCtx, path, applyNativeLoadOptions(o, nativeOptions{
		Format: o.Format, TableAddress: o.TableAddress, TableStride: o.TableStride,
		TableCount: o.TableCount, TableFields: o.TableFields,
		TableResolveRelocations: o.TableResolveRelocations, TableDerefString: o.TableDerefString,
		TableAllowZeroRows: o.TableAllowZeroRows, DebugFile: o.DebugFile,
	}))
	if output != nil {
		output.Input = input
		report = output
	}
	if backendErr != nil {
		return fail(report, classify(backendErr), backendErr)
	}
	return deterministic(report, o)
}

// SplitFunctionList parses the comma-separated --funcs form. Empty entries are
// dropped and duplicates keep their first position, so one function cannot make
// the merged report print the same block twice.
func SplitFunctionList(value string) []string {
	names := make([]string, 0, 4)
	seen := make(map[string]bool, 4)
	for _, item := range strings.Split(value, ",") {
		name := strings.TrimSpace(item)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	return names
}

// DisasmFunctions renders several functions into one report. Every instruction
// keeps function and function_name; a batch of more than one function also
// starts each text block with a "; function NAME (0xADDR)" header, so plain
// text still says which function a row belongs to.
func DisasmFunctionsUncached(ctx context.Context, path string, names []string, o Options) *schema.Report {
	merged := schema.New("disasm")
	merged.Backend = schema.BackendYaklangReify
	hasBase := false
	lastFailure := ""
	o.WithFunction = true
	for _, name := range names {
		itemOptions := o
		itemOptions.Func = name
		itemOptions.Address = ""
		itemOptions.Size = ""
		itemOptions.All = false
		item := DisasmUncached(ctx, path, itemOptions)
		if !item.OK {
			lastFailure = item.Error.Message
			merged.AddDiagnostic("warning", "function_failed", fmt.Sprintf("%s: %s", name, lastFailure))
			continue
		}
		block := item.Disassembly
		if block != "" && len(names) > 1 {
			block = functionBlockHeader(item, name) + "\n" + block
		}
		if !hasBase {
			merged = item
			hasBase = true
			merged.Disassembly = block
			continue
		}
		merged.Instructions = append(merged.Instructions, item.Instructions...)
		if block != "" {
			if merged.Disassembly != "" {
				merged.Disassembly += "\n"
			}
			merged.Disassembly += block
		}
		for _, truncated := range item.Truncated {
			merged.MarkTruncated(truncated)
		}
		merged.Diagnostics = append(merged.Diagnostics, item.Diagnostics...)
	}
	if !hasBase {
		merged.Fail(schema.CodeUsage, "no function disassembled; last error: "+lastFailure)
		return merged
	}
	merged.Stats.Instructions = len(merged.Instructions)
	merged.Stats.Returned = len(merged.Instructions)
	return merged
}

func functionBlockHeader(item *schema.Report, requested string) string {
	name, address := requested, uint64(0)
	if len(item.Instructions) > 0 {
		if item.Instructions[0].FunctionName != "" {
			name = item.Instructions[0].FunctionName
		}
		address = item.Instructions[0].Function
	}
	if address != 0 {
		return fmt.Sprintf("; function %s (0x%x)", name, address)
	}
	return "; function " + name
}

// Detect is the cache-first entry point. A cache hit never parses the binary.
func Detect(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "detect", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return DetectUncached(runCtx, snap.Path, o)
	})
}

// Structs is the cache-first entry point. A cache hit never parses the binary.
func Structs(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "structs", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return StructsUncached(runCtx, snap.Path, o)
	})
}

// Lift is the cache-first entry point. A cache hit never parses the binary.
func Lift(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "lift", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return LiftUncached(runCtx, snap.Path, o)
	})
}

// Disasm is the cache-first entry point. A cache hit never parses the binary.
func Disasm(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "disasm", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return DisasmUncached(runCtx, snap.Path, o)
	})
}

// Explain is the cache-first entry point. A cache hit never parses the binary.
func Explain(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "explain", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return ExplainUncached(runCtx, snap.Path, o)
	})
}

// Extract is the cache-first entry point. A cache hit never parses the binary.
func Extract(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "extract", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return ExtractUncached(runCtx, snap.Path, o)
	})
}

// Functions is the cache-first entry point. A cache hit never parses the binary.
func Functions(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "functions", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return FunctionsUncached(runCtx, snap.Path, o)
	})
}

// Sections is the cache-first entry point. A cache hit never parses the binary.
func Sections(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "sections", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return SectionsUncached(runCtx, snap.Path, o)
	})
}

// Imports is the cache-first entry point. A cache hit never parses the binary.
func Imports(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "imports", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return ImportsUncached(runCtx, snap.Path, o)
	})
}

// Debuglink is the cache-first entry point. A cache hit never parses the binary.
func Debuglink(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "debuglink", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return DebuglinkUncached(runCtx, snap.Path, o)
	})
}

// Xref is the cache-first entry point. A cache hit never parses the binary.
func Xref(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "xref", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return XrefUncached(runCtx, snap.Path, o)
	})
}

// Constants is the cache-first entry point. A cache hit never parses the binary.
func Constants(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "constants", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return ConstantsUncached(runCtx, snap.Path, o)
	})
}

// Relocations is the cache-first entry point. A cache hit never parses the binary.
func Relocations(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "relocs", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return RelocationsUncached(runCtx, snap.Path, o)
	})
}

// Dynamic is the cache-first entry point. A cache hit never parses the binary.
func Dynamic(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "dynamic", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return DynamicUncached(runCtx, snap.Path, o)
	})
}

// Strings is the cache-first entry point. A cache hit never parses the binary.
func Strings(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "strings", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return StringsUncached(runCtx, snap.Path, o)
	})
}

// Dump is the cache-first entry point. A cache hit never parses the binary.
func Dump(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "dump", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return DumpUncached(runCtx, snap.Path, o)
	})
}

// Addr2Line is the cache-first entry point. A cache hit never parses the binary.
func Addr2Line(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "addr2line", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return Addr2LineUncached(runCtx, snap.Path, o)
	})
}

// Java is the cache-first entry point. A cache hit never parses the binary.
func Java(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "java", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return JavaUncached(runCtx, snap.Path, o)
	})
}

// Entry is the cache-first entry point. A cache hit never parses the binary.
func Entry(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "entry", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return EntryUncached(runCtx, snap.Path, o)
	})
}

// Calls is the cache-first entry point. A cache hit never parses the binary.
func Calls(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "calls", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return CallsUncached(runCtx, snap.Path, o)
	})
}

// Verify is the cache-first entry point. A cache hit never parses the binary.
func Verify(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "verify", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return VerifyUncached(runCtx, snap.Path, o)
	})
}

// Table is the cache-first entry point. A cache hit never parses the binary.
func Table(ctx context.Context, path string, o Options) *schema.Report {
	return cachedReport(ctx, "table", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return TableUncached(runCtx, snap.Path, o)
	})
}

// DisasmFunctions merges several functions into one report and shares the
// report cache with Disasm.
func DisasmFunctions(ctx context.Context, path string, names []string, o Options) *schema.Report {
	o.CacheKeyExtra = strings.Join(names, ",")
	return cachedReport(ctx, "disasm", path, o, func(runCtx context.Context, snap *inputSnapshot) *schema.Report {
		return DisasmFunctionsUncached(runCtx, snap.Path, names, o)
	})
}

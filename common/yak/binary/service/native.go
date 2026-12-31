// Package native adapts github.com/yaklang/yaklang/common/yak/reify to the
// reify schema. It adds no parsing or recovery of its own: every byte-level and
// layout decision stays in the yaklang package.
package service

import (
	"context"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source/csource"
	"github.com/yaklang/yaklang/common/yak/reify/core/structrecover"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	corexref "github.com/yaklang/yaklang/common/yak/reify/core/xref"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
)

// ErrAddressNotInFunction reports an address outside every recovered boundary.
// The caller maps it to E_ADDR_UNMAPPED.
var ErrAddressNotInFunction = errors.New("address is not in any recovered function")

// nativeOptions controls one native call.
type nativeOptions struct {
	// Format forces a loader, as in the yaklang CLI. Empty means magic.
	Format string
	// Arch, Bits, TargetEndian, BaseAddr, HasBaseAddr and TargetMode supply
	// explicit target metadata for headerless firmware loaders (raw, ihex, srec).
	Arch         string
	Bits         int
	TargetEndian string
	BaseAddr     uint64
	HasBaseAddr  bool
	TargetMode   string
	// MaxSymbols caps the symbol list copied into the report. 0 keeps the
	// default of 500; -1 removes the cap.
	MaxSymbols int
	// SymbolInclude filters symbols by origin: all, dynamic, local, imported.
	SymbolInclude string
	// SymbolKind keeps one symbol kind (function, object, unknown).
	SymbolKind string
	// Debuglink merges symbols from the file named by .gnu_debuglink.
	Debuglink string
	// DebugFile is an explicit external debug file, or "auto" to discover one
	// from Build ID and .gnu_debuglink.
	DebugFile string
	// Inline requests an inline frame stack from addr2line.
	Inline bool
	// SymbolsOffset skips the first N symbols before applying MaxSymbols.
	SymbolsOffset int
	// FunctionLimit caps the functions list. 0 keeps the default of 500; -1
	// removes the cap. FunctionOffset skips the first N entries.
	FunctionLimit  int
	FunctionOffset int
	// FuncFilter keeps only functions whose name or address contains the text.
	FuncFilter string
	// IncludeCallTargets adds the full boundary name map to disasm reports so
	// text renderers can name internal call targets.
	IncludeCallTargets bool
	// Targets are image addresses for xref.
	Targets []uint64
	// MaxRefs caps an xref scan. 0 keeps the backend default.
	MaxRefs int
	// XrefWithValues decodes the target of every hit.
	XrefWithValues bool
	// XrefFromStrings selects targets from matching string values.
	XrefFromStrings string
	// DebuglinkVerify checks the .gnu_debuglink target and CRC.
	DebuglinkVerify bool
	// ImportsWithPLT joins imports to recovered PLT boundaries.
	ImportsWithPLT bool
	// StrictBoundary disables extension of a heuristic function boundary.
	StrictBoundary bool
	// MinFields is the smallest recovered aggregate. 0 keeps the backend
	// default of 2.
	MinFields int
	// StructMembers keeps the raw SSA member ids. They are internal evidence;
	// the default answer omits them and keeps functions[].
	StructMembers bool
	// SourceMap asks Lift to copy the engine sourcemap of a source render into
	// the report.
	SourceMap bool
	// Function, Address and Size select one lift region.
	Function string
	Address  string
	Size     string
	// Force renders a region the decoder flagged as non-code. The default
	// refuses it and reports region-not-code.
	Force bool
	// All decodes every executable section.
	All bool
	// ResolveTargets makes the text renderer append target=0x...
	ResolveTargets bool
	// WithFunction fills the owning function on every instruction.
	WithFunction bool
	// CallDirection and CallDepth select the calls command. CallAll ignores the
	// focus; CallReverse walks callers instead of callees.
	CallDirection string
	CallDepth     int
	CallAll       bool
	CallReverse   bool
	// DynamicReachability joins dynamic imports to decoded call sites.
	DynamicReachability bool
	// FunctionsCheckBoundary adds boundary_issues; FunctionsCheckAddress keeps
	// only the issue starting at that address.
	FunctionsCheckBoundary bool
	FunctionsCheckAddress  string
	// JumpTables asks the disassembler to recover switch dispatch tables.
	JumpTables bool
	// TableAddress, TableStride, TableCount and TableFields select a table decode.
	TableAddress            uint64
	TableStride             uint64
	TableCount              int
	TableFields             []string
	TableResolveRelocations bool
	TableDerefString        bool
	// TableAllowZeroRows keeps all-zero rows inside a table. The default stops
	// at the first all-zero row, because C arrays of structs use one as the
	// terminator and the bytes after it belong to the next object.
	TableAllowZeroRows bool
	// FunctionsView is "" (normal), "fde" (raw .eh_frame list) or "count".
	FunctionsView  string
	FunctionsCount bool
	// SkipFunctions keeps a symbols-only report from embedding the recovered
	// function table. Detect leaves it false; symbols sets it true.
	SkipFunctions bool
	// SectionsProgramHeaders adds the ELF program-header table to sections.
	SectionsProgramHeaders bool
	// Section selects one named executable section.
	Section string
	// Callers, Callees, SelfContained and ClassScope widen a function lift.
	Callers         bool
	Callees         bool
	SelfContained   bool
	ClassScope      bool
	ClassScopeLimit int
	// Fast and Workers control the streaming lift.
	Fast    bool
	Workers int
	// ExternalData moves data sections out of a source render. InlineData
	// disables the default 64 KiB inline data limit. CodeOnly drops
	// the inline data initializers and keeps the C bodies.
	ExternalData  bool
	InlineData    bool
	CodeOnly      bool
	LineAddresses bool
	NoExterns     bool
	// ExtractAddress, ExtractKind and the size fields select one typed data read.
	ExtractAddress    uint64
	ExtractAddresses  []uint64
	ExtractContext    int
	ExtractSection    string
	ExtractSymbol     string
	ExtractFileOffset bool
	ExtractKind       string
	ExtractSize       uint64
	ExtractMaxBytes   uint64
	ExtractEndian     string
	// AsmSyntax is intel or att.
	AsmSyntax string
	// Annotate selects which structured assembly targets are resolved:
	// calls, imports, strings (comma-separated).
	Annotate string
	// AnnotateOnly keeps only instructions with an annotation.
	AnnotateOnly bool
	// Constant search fields.
	ConstantKind            string
	ConstantWithRefs        bool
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
	// Xref extra sources.
	SkipInstructions    bool
	IncludeRelocations  bool
	IncludeDataPointers bool
	IncludeGOT          bool
	// Progress receives throttled xref progress ticks.
	Progress func(corexref.Progress)
	// Generic list paging for commands without a dedicated list limit.
	ListLimit  int
	ListOffset int
	// String pool controls.
	StringsMinLen   uint64
	StringsEncoding string
	StringsSections []string
	StringsLimit    int
	StringsOffset   int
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
}

func (o nativeOptions) maxSymbols() int {
	if o.MaxSymbols == 0 {
		return 500
	}
	return o.MaxSymbols
}

func (o nativeOptions) functionLimit() int {
	// 0 means no cap for the function table; the CLI supplies its own default.
	return o.FunctionLimit
}

// liteLiftOptions opens the container only. extract, dump and a plain value
// search read sections and bytes; relocation sections and DWARF are dead
// weight. Symbols stay: the language layer reads Itanium names to report cpp
// instead of c, and a full symbol table costs under two milliseconds once the
// relocation pass is gone (a static C++ image spends over a second there).
// Boundary hints stay: they decide which sections the report marks executable.
func liteLiftOptions(o nativeOptions) []reify.Option {
	options := liftOptions(o)
	return append(options,
		reify.WithSkipRelocations(),
		reify.WithSkipDebug(),
	)
}

func liftOptions(o nativeOptions) []reify.Option {
	var options []reify.Option
	if o.SelfContained {
		options = append(options, reify.WithCallees(true))
	} else {
		options = append(options, reify.WithRelatedOnly())
	}
	if o.Format != "" {
		options = append(options, reify.WithFormat(o.Format))
	}
	if o.Arch != "" {
		options = append(options, reify.WithArch(o.Arch))
	}
	if o.Bits != 0 {
		options = append(options, reify.WithBits(o.Bits))
	}
	if o.TargetEndian != "" {
		options = append(options, reify.WithEndian(o.TargetEndian))
	}
	if o.HasBaseAddr {
		options = append(options, reify.WithBaseAddr(o.BaseAddr))
	}
	if o.TargetMode != "" {
		options = append(options, reify.WithTargetMode(o.TargetMode))
	}
	if o.Function != "" {
		options = append(options, reify.WithFunction(o.Function))
	}
	if o.Address != "" {
		options = append(options, reify.WithAddress(o.Address, o.Size))
	}
	if o.Section != "" {
		options = append(options, reify.WithSection(o.Section))
	}
	if o.Callers {
		options = append(options, reify.WithCallers(true))
	}
	if o.Callees {
		options = append(options, reify.WithCallees(true))
	}
	if o.ClassScope {
		options = append(options, reify.WithClassScope(true))
		if o.ClassScopeLimit > 0 {
			options = append(options, reify.WithClassScopeLimit(o.ClassScopeLimit))
		}
	}
	if o.Fast {
		options = append(options, reify.WithFast())
	}
	if o.Workers > 0 {
		options = append(options, reify.WithWorkers(o.Workers))
	}
	if o.ExternalData {
		options = append(options, reify.WithExternalData())
	} else if o.InlineData {
		options = append(options, reify.WithInlineData())
	}
	if o.CodeOnly {
		options = append(options, reify.WithCodeOnly())
	}
	if o.LineAddresses {
		options = append(options, reify.WithLineAddresses())
	} else if !o.SourceMap {
		options = append(options, reify.WithSkipSourceMap())
	}
	if o.NoExterns {
		options = append(options, reify.WithNoExterns())
	}
	if o.StrictBoundary {
		options = append(options, reify.WithStrictBoundary())
	}
	return options
}

// Debuglink reports the .gnu_debuglink name and CRC, and optionally verifies
// that the referenced file exists and matches.
func nativeDebuglink(ctx context.Context, path string, o nativeOptions) (*schema.Report, error) {
	started := time.Now()
	report := schema.New("debuglink")
	report.Backend = schema.BackendYaklangReify
	artifact, release, err := inspectArtifact(ctx, path, o, false)
	if err != nil {
		return report, mapBackendError(err)
	}
	defer release()
	fillArtifactMeta(report, artifact)
	info := reify.InspectDebuglink(artifact, o.DebuglinkVerify)
	report.Debuglink = &schema.DebuglinkInfo{
		Name: info.Name, CRC32: info.CRC32, Found: info.Found, Path: info.Path,
		Verified: info.Verified, CRC32Match: info.CRC32Match, ActualCRC32: info.ActualCRC32,
	}
	report.Stats.ElapsedMS = time.Since(started).Milliseconds()
	return report, nil
}

func verifyDebuglink(info *schema.DebuglinkInfo, path string, artifact *core.Artifact) {
	if info == nil || artifact == nil {
		return
	}
	checked := reify.InspectDebuglink(artifact, true)
	if checked == nil || checked.Name == "" {
		return
	}
	info.Name, info.CRC32 = checked.Name, checked.CRC32
	info.Found, info.Path = checked.Found, checked.Path
	info.Verified, info.CRC32Match, info.ActualCRC32 = checked.Verified, checked.CRC32Match, checked.ActualCRC32
}

// Detect loads the image metadata and fills the shared envelope.
func nativeDetect(ctx context.Context, path string, o nativeOptions) (*schema.Report, error) {
	started := time.Now()
	report := schema.New("detect")
	report.Backend = schema.BackendYaklangReify

	artifact, release, err := inspectArtifact(ctx, path, o, false)
	if err != nil {
		return report, err
	}
	defer release()

	fillArtifact(report, artifact, o)
	if err := ctx.Err(); err != nil {
		return report, err
	}
	fillPacking(ctx, report, artifact)
	if err := ctx.Err(); err != nil {
		return report, err
	}
	report.Stats.ImportsTotal = dynamicImportTotal(artifact)
	fillRelocations(report, artifact, o)
	if o.DebuglinkVerify && report.Debuglink != nil {
		verifyDebuglink(report.Debuglink, path, artifact)
	}
	if o.SkipFunctions {
		report.Functions = []schema.Function{}
	} else {
		fillFunctionBoundariesWithContext(ctx, report, artifact, o)
		if err := ctx.Err(); err != nil {
			return report, err
		}
		if report.ELFHeader != nil && report.ELFHeader.Type == "ET_REL" && len(report.Functions) <= 64 {
			mergeLowIRJumpTables(ctx, report, artifact, o)
			if err := ctx.Err(); err != nil {
				return report, err
			}
		}
	}
	// Detect's primary list is symbols; keep returned/total aligned with it.
	report.Stats.Returned = report.Stats.SymbolsReturned
	report.Stats.Total = report.Stats.SymbolsTotal
	report.Stats.ElapsedMS = time.Since(started).Milliseconds()
	return report, nil
}

// Structs calls the yaklang backend to lift the whole program to SSA and
// recover aggregate layouts. The argument mapping mirrors the yaklang CLI's
// lift struct section, because that glue lives in package main and cannot be
// imported.
func nativeStructs(ctx context.Context, path string, o nativeOptions) (*schema.Report, error) {
	started := time.Now()
	report := schema.New("structs")
	report.Backend = schema.BackendYaklangReify

	options := liftOptions(o)
	// structs --addr selects the function that contains the address. The lift
	// resolver accepts a hex address in --func and finds the boundary; --size
	// is only needed for an arbitrary byte range.
	if o.Address != "" && o.Size == "" {
		options = append(options, reify.WithFunction(o.Address))
	}
	options = append(options,
		reify.WithMode(reify.ModeSSAIR),
		reify.WithSkipText(),
		reify.WithProgramName("reify-structs"),
	)
	// Without a selector the recovery reads the whole program; a function-only
	// lift would drop the cross-function evidence. With a selector, liftOptions
	// already applied --callees.
	if o.Function == "" && o.Address == "" {
		options = append(options, reify.WithCallees(false))
	}
	result, err := reify.Lift(ctx, path, options...)
	if err != nil {
		if alias, ok := retryWithLeadingUnderscore(ctx, path, o, err); ok {
			o.Function = alias
			retryOpts := append(liftOptions(o),
				reify.WithMode(reify.ModeSSAIR),
				reify.WithSkipText(),
				reify.WithProgramName("reify-structs"),
			)
			result, err = reify.Lift(ctx, path, retryOpts...)
		}
	}
	if err != nil {
		return report, err
	}
	defer result.Close()
	report.Partial = result.Partial
	applyDebugFile(result.Artifact, o)
	liftDone := time.Now()

	fillArtifact(report, result.Artifact, o)
	if o.IncludeCallTargets {
		fillCallTargetsWithContext(ctx, report, result.Artifact)
		if err := ctx.Err(); err != nil {
			return report, err
		}
	}
	// The whole-image SSA program is bounded; the artifact knows every boundary.
	// Count those once so functions_total is the real population, not the budget.
	artifactFunctions := 0
	if o.Function == "" && o.Address == "" {
		artifactFunctions = len(fillFunctionBoundariesWithContext(ctx, report, result.Artifact, o))
		if err := ctx.Err(); err != nil {
			return report, err
		}
	}
	if result.IR != nil {
		fillFunctionsFromIR(report, result.IR)
	} else if len(result.FunctionHeaders) > 0 {
		fillFunctionsFromIR(report, &core.LowIR{Functions: result.FunctionHeaders})
	}
	for _, related := range result.Related {
		report.RelatedFunctions = append(report.RelatedFunctions, schema.RelatedFunction{
			Address: related.Address, Name: related.Name, Relation: related.Relation,
		})
	}
	if result.Program == nil {
		return report, fmt.Errorf("struct recovery needs an SSA program")
	}

	layouts, stack, partial, recoveredDiagnostics, err := recoverLayouts(ctx, result, o.MinFields)
	if err != nil {
		return report, err
	}
	if !o.StructMembers {
		for index := range layouts {
			layouts[index].Members = nil
		}
	}
	report.Structs = layouts
	report.Stack = stack
	report.Partial = report.Partial || partial
	addCoreDiagnostics(report, result.Diagnostics)
	fillIncomplete(report, result.Incomplete)
	for _, diagnostic := range recoveredDiagnostics {
		report.AddDiagnostic("warning", diagnostic.Code, diagnostic.Message)
	}
	report.Stats.StructsTotal = len(layouts)
	report.Stats.Returned = len(layouts)
	if artifactFunctions > report.Stats.FunctionsTotal {
		report.Stats.FunctionsTotal = artifactFunctions
	}
	report.Stats.LowIRFunctions = result.Functions
	report.Stats.LowIRBlocks = result.Blocks
	report.Stats.LowIRValues = result.Values
	report.Stats.Instructions = result.Instructions
	report.Stats.LiftMS = liftDone.Sub(started).Milliseconds()
	report.Stats.RecoverMS = time.Since(liftDone).Milliseconds()
	report.Stats.ElapsedMS = time.Since(started).Milliseconds()

	if len(layouts) == 0 {
		report.AddDiagnostic("info", "no_structs", "no aggregate reached the field threshold; the binary may be stripped or use indirect access only")
	}
	return report, nil
}

// Lift renders one representation layer. mode is one of asm, lowir, ssair,
// source, all.
func nativeLift(ctx context.Context, path, mode string, o nativeOptions) (*schema.Report, error) {
	started := time.Now()
	report := schema.New("lift")
	report.Backend = schema.BackendYaklangReify

	parsed, err := reify.ParseMode(mode)
	if err != nil {
		return report, err
	}
	entryMainName := ""
	if parsed == reify.ModeSource && o.SelfContained && o.Address == "" && o.Section == "" {
		if o.Function == "" {
			if resolved, ok := resolveSelfContainedEntryMain(ctx, path, o); ok {
				o.Function = resolved
				entryMainName = resolved
			}
		} else {
			entryMainName = o.Function
		}
	}
	options := append(liftOptions(o), reify.WithMode(parsed))
	if parsed == reify.ModeSource {
		options = append(options, reify.WithDiscardIR(), reify.WithSkipText())
	}
	if entryMainName != "" {
		options = append(options, reify.WithEntryMain(entryMainName))
	}
	if o.AsmSyntax != "" {
		syntax, err := reify.ParseAsmSyntax(o.AsmSyntax)
		if err != nil {
			return report, err
		}
		options = append(options, reify.WithAsmSyntax(syntax))
	}
	buildRetryOpts := func(opts nativeOptions, entryOverride string) []reify.Option {
		retryOpts := append(liftOptions(opts), reify.WithMode(parsed))
		if parsed == reify.ModeSource {
			retryOpts = append(retryOpts, reify.WithDiscardIR(), reify.WithSkipText())
		}
		if entryMainName != "" && entryOverride != "" {
			retryOpts = append(retryOpts, reify.WithEntryMain(entryOverride))
		}
		if opts.AsmSyntax != "" {
			if syntax, parseErr := reify.ParseAsmSyntax(opts.AsmSyntax); parseErr == nil {
				retryOpts = append(retryOpts, reify.WithAsmSyntax(syntax))
			}
		}
		return retryOpts
	}
	result, err := reify.Lift(ctx, path, options...)
	if err != nil {
		if alias, ok := retryWithLeadingUnderscore(ctx, path, o, err); ok {
			o.Function = alias
			result, err = reify.Lift(ctx, path, buildRetryOpts(o, alias)...)
		}
	}
	if err != nil && strings.Contains(err.Error(), "does not exist") {
		if addr, size, ok := resolveFunctionViaBuildIDDebug(path, o.Function); ok {
			oSub := o
			oSub.Function = fmt.Sprintf("sub_0x%x", addr)
			result, err = reify.Lift(ctx, path, buildRetryOpts(oSub, oSub.Function)...)
			if err == nil {
				o = oSub
			} else if strings.Contains(err.Error(), "does not exist") {
				oAddr := o
				oAddr.Function = ""
				oAddr.Address = fmt.Sprintf("0x%x", addr)
				if size > 0 {
					oAddr.Size = fmt.Sprintf("0x%x", size)
				} else {
					oAddr.Size = "0x40"
				}
				result, err = reify.Lift(ctx, path, buildRetryOpts(oAddr, "")...)
				if err == nil {
					o = oAddr
				}
			}
		}
	}
	if err != nil {
		return report, mapBackendError(err)
	}
	defer result.Close()
	report.Partial = result.Partial
	applyDebugFile(result.Artifact, o)

	fillArtifact(report, result.Artifact, o)
	if o.IncludeCallTargets {
		fillCallTargets(report, result.Artifact)
	}
	if result.IR != nil {
		fillFunctionsFromIR(report, result.IR)
	} else if len(result.FunctionHeaders) > 0 {
		fillFunctionsFromIR(report, &core.LowIR{Functions: result.FunctionHeaders})
	}
	for _, related := range result.Related {
		report.RelatedFunctions = append(report.RelatedFunctions, schema.RelatedFunction{
			Address: related.Address, Name: related.Name, Relation: related.Relation,
		})
	}
	report.Disassembly = result.Assembly
	report.SSAIR = result.SSAIR
	report.Source = result.Source
	if !o.Force {
		if failures := decodeFailureCount(result.Diagnostics); regionNotCode(failures, result.Instructions, o) {
			// A packed header decodes into pseudo-instructions. Rendering them
			// as C invents behaviour the image never had.
			report.Source = ""
			report.AddDiagnostic("warning", "region-not-code", fmt.Sprintf(
				"the selected region produced %d decode failures; it is probably data rather than code. Pass --force to render it anyway", failures))
		}
	}
	if parsed == reify.ModeSource && strings.TrimSpace(report.Source) == "" {
		return report, fmt.Errorf("source lift produced no decompiled output for %s", path)
	}
	if o.SourceMap {
		name, address := strings.TrimPrefix(strings.TrimSpace(o.Function), "@"), uint64(0)
		if result.IR != nil && len(result.IR.Functions) > 0 {
			if result.IR.Functions[0].Name != "" {
				name = result.IR.Functions[0].Name
			}
			address = result.IR.Functions[0].Address
		} else if len(result.FunctionHeaders) > 0 {
			if result.FunctionHeaders[0].Name != "" {
				name = result.FunctionHeaders[0].Name
			}
			address = result.FunctionHeaders[0].Address
		}
		report.SourceMap = sourceMapInfo(result.Artifact, result.SourceMap, name, address)
	}
	if result.IR != nil && (parsed == reify.ModeLowIR || parsed == reify.ModeAll) {
		report.LowIR = lowirtext.Format(result.IR)
	}
	report.Stats.Instructions = result.Instructions
	report.Stats.LowIRFunctions = result.Functions
	report.Stats.LowIRBlocks = result.Blocks
	report.Stats.LowIRValues = result.Values
	report.Stats.ElapsedMS = time.Since(started).Milliseconds()
	addCoreDiagnostics(report, result.Diagnostics)
	fillIncomplete(report, result.Incomplete)
	fillDataFiles(report, result.Data)
	return report, nil
}

// ResolveFunctionAt finds the recovered function that contains one address.
// A sized function symbol answers directly; otherwise the whole boundary scan
// runs. The returned range is the function the address belongs to, so
// `disasm --addr A` can render that function without --size.
func nativeResolveFunctionAt(ctx context.Context, path string, o nativeOptions) (uint64, uint64, string, error) {
	address, err := strconv.ParseUint(strings.TrimSpace(o.Address), 0, 64)
	if err != nil {
		return 0, 0, "", fmt.Errorf("invalid address %q: %w", o.Address, err)
	}
	artifact, release, err := inspectArtifact(ctx, path, o, false)
	if err != nil {
		return 0, 0, "", mapBackendError(err)
	}
	defer release()
	if artifact.Hints != nil {
		if code, isOPD := artifact.Hints.OpdDescriptors[address]; isOPD {
			address = code
		}
	}
	if artifact.Image != nil {
		if entry, ok := artifact.Image.SymbolAt(address); ok && entry.Kind == symbol.SymbolFunction &&
			entry.Size > 0 && address >= entry.Address && address < entry.Address+entry.Size {
			return entry.Address, entry.Size, entry.Name, nil
		}
	}
	boundaries, _, err := discoverBoundaries(ctx, artifact)
	if err != nil {
		return 0, 0, "", mapBackendError(err)
	}
	var owner *core.FunctionBoundary
	for index := range boundaries {
		boundary := &boundaries[index]
		if address < boundary.Address || address >= boundary.Address+boundary.Size {
			continue
		}
		if owner == nil || boundary.Size < owner.Size {
			owner = boundary
		}
	}
	if owner == nil || owner.Size == 0 {
		// The address is not a recovered start. Decode from it with a bounded
		// extent instead of returning an empty answer: a function that the
		// scanner missed is exactly what a caller may be asking about. A
		// non-executable address still has no code to decode.
		executable := false
		if artifact.Hints != nil {
			for _, region := range artifact.Hints.ExecSections {
				if address >= region.Address && address-region.Address < region.Size {
					executable = true
					break
				}
			}
		}
		if !executable {
			return 0, 0, "", fmt.Errorf("%w: 0x%x", ErrAddressNotInFunction, address)
		}
		end := uint64(0)
		for _, boundary := range boundaries {
			if boundary.Address <= address {
				continue
			}
			if end == 0 || boundary.Address < end {
				end = boundary.Address
			}
		}
		if artifact.Image != nil {
			if section, ok := artifact.Image.SectionAt(address); ok {
				limit := section.VirtualAddress + section.FileSize
				if limit <= address {
					limit = section.VirtualAddress + section.MemorySize
				}
				if end == 0 || limit < end {
					end = limit
				}
			}
		}
		if end <= address || end > address+0x1000 {
			end = address + 0x1000
		}
		if end <= address {
			end = address + 0x100
		}
		return address, end - address, "", nil
	}
	name := owner.Name
	if name == "" {
		name = fmt.Sprintf("sub_0x%x", owner.Address)
	}
	return owner.Address, owner.Size, name, nil
}

// Disasm renders assembly for a region or function.
func nativeDisasm(ctx context.Context, path string, o nativeOptions) (*schema.Report, error) {
	started := time.Now()
	report := schema.New("disasm")
	report.Backend = schema.BackendYaklangReify
	if o.Function != "" && (o.DebugFile != "" || o.Debuglink != "") {
		if address, size, ok := externalFunctionAddress(ctx, path, o); ok {
			o.Address = fmt.Sprintf("0x%x", address)
			if size == 0 {
				size = 0x100
			}
			o.Size = fmt.Sprintf("0x%x", size)
			o.Function = ""
		}
	}

	requestedEnd := rangeEnd(o)
	clampedEnd, clamped := clampDisasmEnd(ctx, path, o)
	if clamped {
		start, _ := strconv.ParseUint(strings.TrimSpace(o.Address), 0, 64)
		if clampedEnd > start {
			o.Size = fmt.Sprintf("0x%x", clampedEnd-start)
		}
		report.MarkTruncated("range")
		report.AddDiagnostic("warning", "range_clamped", fmt.Sprintf("range end 0x%x is past the containing section; stopped at 0x%x", requestedEnd, clampedEnd))
	}
	options := append(liftOptions(o), reify.WithMode(reify.ModeASM))
	if o.AsmSyntax != "" {
		syntax, err := reify.ParseAsmSyntax(o.AsmSyntax)
		if err != nil {
			return report, err
		}
		options = append(options, reify.WithAsmSyntax(syntax))
	}
	result, err := reify.Lift(ctx, path, options...)
	if err != nil {
		if alias, ok := retryWithLeadingUnderscore(ctx, path, o, err); ok {
			o.Function = alias
			retryOpts := append(liftOptions(o), reify.WithMode(reify.ModeASM))
			if o.AsmSyntax != "" {
				if syntax, parseErr := reify.ParseAsmSyntax(o.AsmSyntax); parseErr == nil {
					retryOpts = append(retryOpts, reify.WithAsmSyntax(syntax))
				}
			}
			result, err = reify.Lift(ctx, path, retryOpts...)
		}
	}
	if err != nil {
		return report, mapBackendError(err)
	}
	defer result.Close()
	report.Partial = result.Partial
	applyDebugFile(result.Artifact, o)

	fillArtifactMeta(report, result.Artifact)
	var disasmBoundaries []core.FunctionBoundary
	if o.IncludeCallTargets {
		disasmBoundaries = fillCallTargetsWithContext(ctx, report, result.Artifact)
		if err := ctx.Err(); err != nil {
			return report, err
		}
	}
	report.Disassembly = result.Assembly
	report.Stats.Instructions = result.Instructions
	fillInstructionsWithContext(ctx, report, result.Artifact, result.Assembly, o.Annotate, o.AnnotateOnly, disasmBoundaries)
	if err := ctx.Err(); err != nil {
		return report, err
	}
	if o.AnnotateOnly {
		fillAnnotationOnly(report)
		report.Stats.Instructions = len(report.Instructions)
	}
	report.ResolveTargets = o.ResolveTargets
	if o.JumpTables {
		mergeLowIRJumpTables(ctx, report, result.Artifact, o)
		if err := ctx.Err(); err != nil {
			return report, err
		}
	}
	report.Stats.ElapsedMS = time.Since(started).Milliseconds()
	addCoreDiagnostics(report, result.Diagnostics)
	fillIncomplete(report, result.Incomplete)
	return report, nil
}

// retryWithLeadingUnderscore handles 32-bit PE/COFF and Mach-O C-ABI symbols
// whose object-file names carry a leading underscore (e.g. _main, _he_gcd) or
// unique stdcall suffix (_foo@8) when a caller passes the C source spelling.
func retryWithLeadingUnderscore(ctx context.Context, path string, o nativeOptions, err error) (string, bool) {
	if err == nil || o.Function == "" || strings.HasPrefix(o.Function, "_") ||
		strings.HasPrefix(o.Function, "sub_0x") || strings.HasPrefix(o.Function, "0x") {
		return "", false
	}
	if !strings.Contains(err.Error(), "does not exist") {
		return "", false
	}
	artifact, release, inspectErr := inspectArtifact(ctx, path, o, true)
	if inspectErr != nil || artifact == nil || artifact.Image == nil {
		return "", false
	}
	defer release()
	prefixed := "_" + o.Function
	if sym, ok := artifact.Image.SymbolByName(prefixed); ok && sym.Name != "" {
		return sym.Name, true
	}
	prefixAt := prefixed + "@"
	var matched string
	var matchedAddr uint64
	for _, entry := range artifact.Image.Symbols {
		if !isStdcallDecoration(entry.Name, prefixAt) {
			continue
		}
		if matched != "" && entry.Address != matchedAddr {
			return "", false
		}
		matched = entry.Name
		matchedAddr = entry.Address
	}
	return matched, matched != ""
}

func isStdcallDecoration(candidate, prefix string) bool {
	if !strings.HasPrefix(candidate, prefix) || len(candidate) <= len(prefix) {
		return false
	}
	for k := len(prefix); k < len(candidate); k++ {
		if candidate[k] < '0' || candidate[k] > '9' {
			return false
		}
	}
	return true
}

func rangeEnd(o nativeOptions) uint64 {
	start, err := strconv.ParseUint(strings.TrimSpace(o.Address), 0, 64)
	if err != nil {
		return 0
	}
	size, err := strconv.ParseUint(strings.TrimSpace(o.Size), 0, 64)
	if err != nil {
		return 0
	}
	return start + size
}

// clampDisasmEnd stops an address range at the end of the section that owns
// its start. The engine rejects a range that crosses a section; this wrapper
// returns the usable prefix instead and records the clamp in truncated.
func clampDisasmEnd(ctx context.Context, path string, o nativeOptions) (uint64, bool) {
	if strings.TrimSpace(o.Address) == "" || strings.TrimSpace(o.Size) == "" {
		return 0, false
	}
	start, err := strconv.ParseUint(strings.TrimSpace(o.Address), 0, 64)
	if err != nil {
		return 0, false
	}
	size, err := strconv.ParseUint(strings.TrimSpace(o.Size), 0, 64)
	if err != nil || size == 0 {
		return 0, false
	}
	end := start + size
	artifact, release, inspectErr := inspectArtifact(ctx, path, o, true)
	if inspectErr != nil || artifact == nil || artifact.Image == nil {
		return end, false
	}
	defer release()
	section, ok := artifact.Image.SectionAt(start)
	if !ok {
		return end, false
	}
	limit := section.VirtualAddress + section.FileSize
	if limit == section.VirtualAddress {
		limit = section.VirtualAddress + section.MemorySize
	}
	if end <= limit {
		return end, false
	}
	return limit, true
}

func fillCallTargets(report *schema.Report, artifact *core.Artifact) {
	fillCallTargetsWithContext(context.Background(), report, artifact)
}

func fillCallTargetsWithContext(ctx context.Context, report *schema.Report, artifact *core.Artifact) []core.FunctionBoundary {
	if artifact == nil {
		return nil
	}
	boundaries, _, err := discoverBoundaries(ctx, artifact)
	if err != nil {
		return nil
	}
	targets := make(map[string]string, len(boundaries))
	for _, boundary := range boundaries {
		name := boundary.Name
		if name == "" {
			name = fmt.Sprintf("sub_0x%x", boundary.Address)
		}
		targets[fmt.Sprintf("0x%x", boundary.Address)] = name
	}
	report.CallTargets = targets
	return boundaries
}

const maxDetectRelocations = 4096

// fillRelocations copies loader relocations into the Detect report, capping the
// inline slice at maxDetectRelocations while preserving the exact total count,
// unless an unlimited symbol/function window was explicitly requested.
func fillRelocations(report *schema.Report, artifact *core.Artifact, o nativeOptions) {
	if report == nil || artifact == nil {
		return
	}
	relocations := reify.RelocationsFromArtifact(artifact)
	total := len(relocations)
	report.Stats.RelocationsTotal = total
	kept := relocations
	unlimited := o.MaxSymbols < 0 || o.FunctionLimit < 0
	if !unlimited && len(kept) > maxDetectRelocations {
		kept = kept[:maxDetectRelocations]
		report.MarkTruncated("relocations")
	}
	report.Relocations = make([]schema.Relocation, len(kept))
	for i, relocation := range kept {
		report.Relocations[i] = schema.Relocation{
			Address: relocation.Address, FileOffset: relocation.FileOffset, Type: relocation.Type,
			Symbol: relocation.Symbol, Value: relocation.Value, Section: relocation.Section,
		}
	}
}

// Relocations lists loader relocations.
func nativeRelocations(ctx context.Context, path string, o nativeOptions) (*schema.Report, error) {
	started := time.Now()
	report := schema.New("relocs")
	report.Backend = schema.BackendYaklangReify
	artifact, release, err := inspectArtifact(ctx, path, o, false)
	if err != nil {
		return report, mapBackendError(err)
	}
	defer release()
	fillArtifactMeta(report, artifact)
	relocations := reify.RelocationsFromArtifact(artifact)
	total := len(relocations)
	offset := o.ListOffset
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	page := relocations[offset:]
	if o.ListLimit > 0 && len(page) > o.ListLimit {
		page = page[:o.ListLimit]
	}
	for _, relocation := range page {
		report.Relocations = append(report.Relocations, schema.Relocation{
			Address: relocation.Address, FileOffset: relocation.FileOffset, Type: relocation.Type,
			Symbol: relocation.Symbol, Value: relocation.Value, Section: relocation.Section,
		})
	}
	report.Stats.RelocationsTotal = total
	report.Stats.Total = total
	report.Stats.Returned = len(page)
	report.Stats.Limit = o.ListLimit
	if len(page) < total {
		report.MarkTruncated("relocations")
	}
	report.Stats.ElapsedMS = time.Since(started).Milliseconds()
	return report, nil
}

// Dynamic lists dynamic dependencies and symbols.
func nativeDynamic(ctx context.Context, path string, o nativeOptions) (*schema.Report, error) {
	started := time.Now()
	report := schema.New("dynamic")
	report.Backend = schema.BackendYaklangReify
	artifact, release, err := inspectArtifact(ctx, path, o, false)
	if err != nil {
		return report, mapBackendError(err)
	}
	defer release()
	fillArtifactMeta(report, artifact)
	info := reify.DynamicFromArtifact(artifact)
	report.Dynamic = &schema.DynamicInfo{Libraries: []string{}, Symbols: []schema.Symbol{}}
	report.Dynamic.Libraries = append(report.Dynamic.Libraries, info.Libraries...)
	total := len(info.Symbols)
	offset := o.ListOffset
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	page := info.Symbols[offset:]
	if o.ListLimit > 0 && len(page) > o.ListLimit {
		page = page[:o.ListLimit]
	}
	for _, item := range page {
		report.Dynamic.Symbols = append(report.Dynamic.Symbols, schemaSymbol(item))
	}
	report.Stats.DynamicSymbols = total
	report.Stats.Total = total
	report.Stats.Returned = len(report.Dynamic.Symbols)
	report.Stats.Limit = o.ListLimit
	if total > offset+len(report.Dynamic.Symbols) {
		report.MarkTruncated("dynamic_symbols")
	}
	if o.DynamicReachability {
		entries, reachErr := reify.DynamicReachability(ctx, artifact)
		if reachErr != nil {
			return report, mapBackendError(reachErr)
		}
		reachTotal := len(entries)
		reachOffset := o.ListOffset
		if reachOffset < 0 {
			reachOffset = 0
		}
		if reachOffset > reachTotal {
			reachOffset = reachTotal
		}
		reachPage := entries[reachOffset:]
		if o.ListLimit > 0 && len(reachPage) > o.ListLimit {
			reachPage = reachPage[:o.ListLimit]
		}
		report.Reachability = make([]schema.ImportReachability, 0, len(reachPage))
		for _, entry := range reachPage {
			report.Reachability = append(report.Reachability, schema.ImportReachability{
				Name: entry.Name, Library: entry.Library, Address: entry.Address,
				PLT: entry.PLT, Reachable: entry.Reachable, Caller: entry.Caller,
				CallerName: entry.CallerName, Site: entry.Site, CallSites: entry.CallSites,
				Indirect: entry.Indirect, Slot: entry.Slot,
			})
		}
		report.Stats.ReachabilityTotal = reachTotal
		report.Stats.Total = reachTotal
		report.Stats.Returned = len(report.Reachability)
		report.Stats.Limit = o.ListLimit
		if reachTotal > reachOffset+len(report.Reachability) {
			report.MarkTruncated("reachability")
		}
	}
	report.Stats.ElapsedMS = time.Since(started).Milliseconds()
	return report, nil
}

// stringPage returns the requested slice of a string list. A negative offset
// is zero and an offset past the end returns an empty page.
func stringPage(all []reify.StringInfo, offset, limit int) []reify.StringInfo {
	if offset < 0 {
		offset = 0
	}
	if offset > len(all) {
		offset = len(all)
	}
	page := all[offset:]
	if limit > 0 && len(page) > limit {
		page = page[:limit]
	}
	return page
}

// stringTargets maps mapped runs to the address a reference stores.
func stringTargets(artifact *core.Artifact, items []reify.StringInfo) []uint64 {
	targets := make([]uint64, 0, len(items))
	for _, item := range items {
		if item.Mapped {
			targets = append(targets, referenceTarget(artifact, item.Address))
		}
	}
	return targets
}

func referenceTarget(artifact *core.Artifact, address uint64) uint64 {
	if artifact == nil || artifact.Image == nil || artifact.Reader == nil {
		return address
	}
	for _, section := range artifact.Image.Sections {
		if address < section.VirtualAddress || address >= section.VirtualAddress+section.FileSize {
			continue
		}
		offset := section.FileOffset + (address - section.VirtualAddress)
		const window = 256
		start := offset
		if offset > window {
			start = offset - window
		}
		data, err := artifact.Reader.Bytes(start, offset-start+1)
		if err != nil {
			return address
		}
		index := len(data) - 1
		for index > 0 {
			value := data[index-1]
			if value < 0x20 || value > 0x7e {
				break
			}
			index--
		}
		return address - uint64(len(data)-1-index)
	}
	return address
}

// Scan budgets keep a reference query bounded on a large image. The decoder
// costs roughly one second per ten megabytes, so these caps return well inside
// two seconds and mark the result partial instead of running for minutes.
const (
	maxUsedByScanBytes   = 4 << 20
	maxWithRefsScanBytes = 16 << 20
	maxOwnerScanBytes    = 2 << 20
	maxOwnerExpansions   = 32
	// maxStringsForUsedBy bounds the enumeration when the filter runs after the
	// scan. A larger image reports a partial answer instead of hanging.
	maxStringsForUsedBy = 1 << 20
)

// usedByRanges resolves --used-by to executable ranges. It accepts a symbol
// name substring, a recovered boundary name such as sub_0x401000, and a raw
// 0x401000 address. Boundaries come from the symbol table and from .eh_frame
// or .pdata, so a stripped image still answers.
func usedByRanges(artifact *core.Artifact, text string, boundaries []core.FunctionBoundary) ([]corexref.AddressRange, bool) {
	if artifact == nil || artifact.Image == nil || strings.TrimSpace(text) == "" {
		return nil, false
	}
	if address, ok := parseUsedByAddress(text); ok {
		boundary, found := boundaryContaining(boundaries, address)
		if !found {
			return nil, false
		}
		return trimUsedByRanges([]corexref.AddressRange{{
			Start: boundary.Address, End: boundary.Address + boundary.Size, Name: usedByBoundaryName(boundary),
		}})
	}
	needle := strings.ToLower(strings.TrimSpace(text))
	matches := make([]corexref.AddressRange, 0)
	for _, boundary := range boundaries {
		if boundary.Address == 0 || boundary.Size == 0 || boundary.Name == "" {
			continue
		}
		if !strings.Contains(strings.ToLower(boundary.Name), needle) {
			continue
		}
		matches = append(matches, corexref.AddressRange{Start: boundary.Address, End: boundary.Address + boundary.Size, Name: boundary.Name})
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].Start < matches[j].Start })
	return trimUsedByRanges(matches)
}

// trimUsedByRanges caps the scanned bytes so --used-by stays cheap.
func trimUsedByRanges(matches []corexref.AddressRange) ([]corexref.AddressRange, bool) {
	kept := make([]corexref.AddressRange, 0, len(matches))
	var total uint64
	truncated := false
	for _, item := range matches {
		if total >= maxUsedByScanBytes {
			truncated = true
			break
		}
		if size := item.End - item.Start; total+size > maxUsedByScanBytes {
			item.End = item.Start + (maxUsedByScanBytes - total)
			truncated = true
		}
		total += item.End - item.Start
		kept = append(kept, item)
	}
	return kept, truncated
}

// parseUsedByAddress accepts the two address spellings the CLI renders:
// 0x401000 and sub_0x401000.
func parseUsedByAddress(text string) (uint64, bool) {
	value := strings.ToLower(strings.TrimSpace(text))
	value = strings.TrimPrefix(value, "sub_")
	if !strings.HasPrefix(value, "0x") {
		return 0, false
	}
	address, err := strconv.ParseUint(value[2:], 16, 64)
	if err != nil {
		return 0, false
	}
	return address, true
}

// boundaryContaining returns the function that covers address. Boundaries are
// sorted by start, so the last start at or below the address is the candidate.
func boundaryContaining(boundaries []core.FunctionBoundary, address uint64) (core.FunctionBoundary, bool) {
	index := sort.Search(len(boundaries), func(i int) bool { return boundaries[i].Address > address })
	for i := index - 1; i >= 0; i-- {
		boundary := boundaries[i]
		if boundary.Size == 0 {
			continue
		}
		if address >= boundary.Address && address < boundary.Address+boundary.Size {
			return boundary, true
		}
		if boundary.Address+boundary.Size <= address {
			break
		}
	}
	return core.FunctionBoundary{}, false
}

// usedByNote explains why --used-by matched no range.
func usedByNote(text string) string {
	if address, ok := parseUsedByAddress(text); ok {
		return fmt.Sprintf("no function boundary contains 0x%x; the image has no symbol, .eh_frame or .pdata entry for it", address)
	}
	return fmt.Sprintf("no function symbol matches %q; the image is stripped, so --used-by cannot attribute references", text)
}

// usedByBoundaryName keeps a matched function addressable even when the
// boundary has no symbol name.
func usedByBoundaryName(boundary core.FunctionBoundary) string {
	if boundary.Name != "" {
		return boundary.Name
	}
	return fmt.Sprintf("sub_0x%x", boundary.Address)
}

// rangeContains reports whether address falls inside one of the scanned
// function ranges.
func rangeContains(ranges []corexref.AddressRange, address uint64) bool {
	for _, item := range ranges {
		if address >= item.Start && address < item.End {
			return true
		}
	}
	return false
}

// expandAllRefOwners batches owner attribution across all targets in a single
// bounded xref scan instead of scanning once per target.
func expandAllRefOwners(ctx context.Context, artifact *core.Artifact, boundaries []core.FunctionBoundary, refsByTarget map[uint64][]corexref.Ref) (map[uint64][]corexref.Ref, bool) {
	if len(refsByTarget) == 0 {
		return refsByTarget, false
	}
	targets := make([]uint64, 0, maxOwnerExpansions)
	seen := make(map[uint64]bool, maxOwnerExpansions)
	targetKeys := make([]uint64, 0, len(refsByTarget))
	for target := range refsByTarget {
		targetKeys = append(targetKeys, target)
	}
	sort.Slice(targetKeys, func(i, j int) bool { return targetKeys[i] < targetKeys[j] })
	for _, target := range targetKeys {
		for _, ref := range refsByTarget[target] {
			if len(targets) >= maxOwnerExpansions || ctx.Err() != nil {
				break
			}
			if ref.FuncName != "" || ref.From == 0 || seen[ref.From] {
				continue
			}
			seen[ref.From] = true
			targets = append(targets, ref.From)
		}
		if len(targets) >= maxOwnerExpansions || ctx.Err() != nil {
			break
		}
	}
	if len(targets) == 0 {
		return refsByTarget, false
	}
	parents, truncated := scanRefs(ctx, artifact, boundaries, targets, nil, maxOwnerScanBytes)
	expanded := make(map[uint64][]corexref.Ref, len(refsByTarget))
	for target, list := range refsByTarget {
		out := append([]corexref.Ref(nil), list...)
		added := make(map[uint64]bool)
		for _, ref := range list {
			if ref.FuncName != "" || ref.From == 0 || added[ref.From] {
				continue
			}
			added[ref.From] = true
			for _, parent := range parents[ref.From] {
				if parent.FuncName != "" {
					out = append(out, parent)
				}
			}
		}
		expanded[target] = out
	}
	return expanded, truncated
}

// expandRefOwners attributes references whose own scan found no function. It
// expands every unattributed hit in one bounded scan: a per-hit scan would
// decode the image once per hit, and the boundary pass is already done by the
// caller.
func expandRefOwners(ctx context.Context, artifact *core.Artifact, boundaries []core.FunctionBoundary, refs []corexref.Ref) ([]corexref.Ref, bool) {
	result := append([]corexref.Ref(nil), refs...)
	targets := make([]uint64, 0, maxOwnerExpansions)
	seen := make(map[uint64]bool, maxOwnerExpansions)
	for _, ref := range refs {
		if len(targets) >= maxOwnerExpansions || ctx.Err() != nil {
			break
		}
		if ref.FuncName != "" || ref.From == 0 || seen[ref.From] {
			continue
		}
		seen[ref.From] = true
		targets = append(targets, ref.From)
	}
	if len(targets) == 0 {
		return result, false
	}
	parents, truncated := scanRefs(ctx, artifact, boundaries, targets, nil, maxOwnerScanBytes)
	for _, target := range targets {
		for _, parent := range parents[target] {
			if parent.FuncName != "" {
				result = append(result, parent)
			}
		}
	}
	return result, truncated
}

func scanRefs(ctx context.Context, artifact *core.Artifact, boundaries []core.FunctionBoundary, targets []uint64, ranges []corexref.AddressRange, maxBytes uint64) (map[uint64][]corexref.Ref, bool) {
	result := map[uint64][]corexref.Ref{}
	if len(targets) == 0 || artifact == nil {
		return result, false
	}
	scan, err := corexref.Scan(ctx, artifact, corexref.Options{
		Targets: targets, Boundaries: boundaries,
		IncludeRelocations:  true,
		IncludeDataPointers: true, IncludeGOT: true,
		Ranges: ranges, MaxScanBytes: maxBytes,
	})
	if err != nil {
		return result, false
	}
	for _, ref := range scan.Refs {
		result[ref.To] = append(result[ref.To], ref)
	}
	return result, scan.Truncated
}

// Strings extracts printable runs.
func nativeStrings(ctx context.Context, path string, o nativeOptions) (*schema.Report, error) {
	started := time.Now()
	report := schema.New("strings")
	report.Backend = schema.BackendYaklangReify
	artifact, release, err := inspectArtifact(ctx, path, o, false)
	if err != nil {
		return report, mapBackendError(err)
	}
	defer release()
	fillArtifactMeta(report, artifact)
	usedBy := strings.TrimSpace(o.StringsUsedBy)
	// A page request needs only Offset+Limit+1 runs; the extra run proves that
	// the list continues. --used-by filters after the reference scan, so it
	// needs the whole list, and an address range filters the list as well.
	need := 0
	if usedBy == "" && o.StringsEnd == 0 && o.StringsLimit > 0 {
		need = o.StringsOffset + o.StringsLimit + 1
		if need <= 0 {
			need = o.StringsLimit + 1
		}
	}
	if usedBy != "" {
		need = maxStringsForUsedBy
	}
	all, enumerationStopped := reify.StringsFromArtifactContext(ctx, artifact, reify.StringOptions{
		MinLen: o.StringsMinLen, Sections: o.StringsSections, Encoding: o.StringsEncoding, Need: need,
	})
	if err := ctx.Err(); err != nil {
		return report, mapBackendError(err)
	}
	filtered := make([]reify.StringInfo, 0, len(all))
	for _, item := range all {
		if o.StringsEnd > 0 && (!item.Mapped || item.Address < o.StringsStart || item.Address >= o.StringsEnd) {
			continue
		}
		filtered = append(filtered, item)
	}
	all = filtered
	page := stringPage(all, o.StringsOffset, o.StringsLimit)
	refsByTarget := map[uint64][]schema.StringRef{}
	var ownerRanges []corexref.AddressRange
	scanTruncated := false
	if usedBy != "" || o.StringsWithRefs {
		// Only the returned page needs references. A whole-image target list
		// makes the scan do work that the page never shows.
		targets := stringTargets(artifact, page)
		if usedBy != "" {
			targets = stringTargets(artifact, all)
		}
		boundaries := reify.SymbolBoundaries(artifact)
		var refs map[uint64][]corexref.Ref
		if usedBy != "" {
			var rangeTruncated bool
			ownerRanges, rangeTruncated = usedByRanges(artifact, usedBy, boundaries)
			scanTruncated = rangeTruncated
			if len(ownerRanges) == 0 {
				report.AddDiagnostic("warning", "used_by_unavailable", usedByNote(usedBy))
			} else {
				refs, scanTruncated = scanRefs(ctx, artifact, boundaries, targets, ownerRanges, maxUsedByScanBytes)
				scanTruncated = scanTruncated || rangeTruncated
			}
		} else {
			refs, scanTruncated = scanRefs(ctx, artifact, boundaries, targets, nil, maxWithRefsScanBytes)
		}
		if err := ctx.Err(); err != nil {
			return report, mapBackendError(err)
		}
		if usedBy == "" && len(refs) > 0 {
			var ownersTruncated bool
			refs, ownersTruncated = expandAllRefOwners(ctx, artifact, boundaries, refs)
			scanTruncated = scanTruncated || ownersTruncated
		}
		for target, list := range refs {
			for _, ref := range list {
				if usedBy != "" && !strings.Contains(strings.ToLower(ref.FuncName), strings.ToLower(usedBy)) && !rangeContains(ownerRanges, ref.From) {
					continue
				}
				refsByTarget[target] = append(refsByTarget[target], schema.StringRef{
					From: ref.From, Function: ref.FuncAddress, FunctionName: ref.FuncName,
					Instruction: ref.Instruction, Kind: string(ref.Kind),
				})
			}
		}
		if usedBy != "" {
			filtered = filtered[:0]
			for _, item := range all {
				if len(refsByTarget[referenceTarget(artifact, item.Address)]) > 0 {
					filtered = append(filtered, item)
				}
			}
			all = filtered
			page = stringPage(all, o.StringsOffset, o.StringsLimit)
		}
	}
	if scanTruncated {
		report.Stats.Clipped = true
		report.AddDiagnostic("warning", "xref_scan_truncated", "reference scan reached its byte budget; the reference list is partial")
	}
	if enumerationStopped {
		report.Stats.Clipped = true
		report.AddDiagnostic("info", "strings_enumeration_budget", fmt.Sprintf(
			"enumeration stopped after %d runs; stats.strings_total is a lower bound", len(all)))
	}
	total := len(all)
	for _, item := range page {
		record := schema.StringRecord{
			FileOffset: item.FileOffset, Section: item.Section, SectionOffset: item.SectionOffset,
			Length: item.Length, Size: item.Length, Encoding: item.Encoding, Value: item.Value,
			Source: "byte_scan", Confidence: "exact",
		}
		if item.Mapped {
			address := item.Address
			record.Address = &address
			record.UsedBy = refsByTarget[referenceTarget(artifact, item.Address)]
		}
		report.Strings = append(report.Strings, record)
	}
	report.Stats.StringsTotal = total
	report.Stats.Total = total
	report.Stats.Returned = len(page)
	report.Stats.Limit = o.StringsLimit
	if len(page) < total {
		report.MarkTruncated("strings")
	}
	if o.StringsCount {
		report.Count = total
		report.CountOnly = true
	}
	explicitSections := len(o.StringsSections) > 0
	sections := o.StringsSections
	if len(sections) == 0 {
		for _, section := range artifact.Image.Sections {
			if section.FileSize > 0 {
				sections = append(sections, section.Name)
			}
		}
	}
	var scannedBytes uint64
	for _, name := range sections {
		for _, section := range artifact.Image.Sections {
			if section.Name == name {
				scannedBytes += section.FileSize
				break
			}
		}
	}
	note := "all sections were scanned for printable runs; strings are not a symbol table, so a symbol name stored outside printable data is absent by design"
	if explicitSections {
		note = fmt.Sprintf("%d selected section(s) were scanned for printable runs; strings are not a symbol table, so names outside the selected sections are out of scope", len(sections))
	}
	if total == 0 {
		note += "; no printable run matched the request"
	}
	complete := !enumerationStopped && !scanTruncated
	if !complete {
		note += "; the answer is partial because a budget was reached"
	}
	report.Coverage = &schema.Coverage{
		RequestedTargets: 1, MappedTargets: 1, MatchedTargets: total,
		Sources: []string{"strings"}, ScannedSections: len(sections), ScannedBytes: scannedBytes,
		Complete: complete, Note: note,
	}
	report.Stats.ElapsedMS = time.Since(started).Milliseconds()
	return report, nil
}

// Dump renders one section or address range as hex and ASCII.
func nativeDump(ctx context.Context, path string, o nativeOptions) (*schema.Report, error) {
	started := time.Now()
	report := schema.New("dump")
	report.Backend = schema.BackendYaklangReify
	artifact, release, err := inspectArtifact(ctx, path, o, true)
	if err != nil {
		return report, mapBackendError(err)
	}
	defer release()
	fillArtifactMeta(report, artifact)
	if o.DumpClamp && o.DumpSize > 0 && o.DumpAddress != 0 && artifact.Image != nil {
		if section, ok := artifact.Image.SectionAt(o.DumpAddress); ok {
			limit := section.VirtualAddress + section.FileSize
			if limit == section.VirtualAddress {
				limit = section.VirtualAddress + section.MemorySize
			}
			if o.DumpAddress+o.DumpSize > limit {
				clamped := limit - o.DumpAddress
				report.MarkTruncated("dump")
				report.AddDiagnostic("warning", "dump_clamped", fmt.Sprintf("dump end 0x%x is past section %s; stopped at 0x%x", o.DumpAddress+o.DumpSize, section.Name, limit))
				o.DumpSize = clamped
			}
		}
	}
	result, err := reify.DumpFromArtifact(artifact, reify.DumpOptions{
		Section: o.DumpSection, Address: o.DumpAddress, Size: o.DumpSize, MaxBytes: o.DumpMaxBytes,
	})
	if err != nil {
		return report, mapBackendError(err)
	}
	report.Dump = &schema.DumpResult{Address: result.Address, FileOffset: result.FileOffset, Section: result.Section, Size: result.Size}
	if report.Dump.Section == "" && artifact.Image != nil {
		if section, ok := artifact.Image.SectionAt(result.Address); ok {
			report.Dump.Section = section.Name
		}
	}
	for _, line := range result.Lines {
		report.Dump.Lines = append(report.Dump.Lines, schema.DumpLine{Address: line.Address, Hex: line.Hex, ASCII: line.ASCII})
	}
	report.Stats.ElapsedMS = time.Since(started).Milliseconds()
	return report, nil
}

// Addr2Line maps one address through DWARF line tables.
func nativeAddr2Line(ctx context.Context, path string, o nativeOptions) (*schema.Report, error) {
	started := time.Now()
	report := schema.New("addr2line")
	report.Backend = schema.BackendYaklangReify
	artifact, release, err := inspectArtifact(ctx, path, o, false)
	if err != nil {
		return report, mapBackendError(err)
	}
	defer release()
	fillArtifactMeta(report, artifact)
	debugPath := strings.TrimSpace(o.DebugFile)
	if debugPath == "" && strings.EqualFold(strings.TrimSpace(o.Debuglink), "auto") {
		debugPath = "auto"
	}
	if debugPath == "auto" {
		debugPath = discoverDebugFile(artifact)
	}
	if debugPath != "" {
		if file, line, function, ok := reify.LookupDebugFileLine(debugPath, o.LineAddress); ok {
			lineInfo := &schema.LineInfo{Address: o.LineAddress, Found: true, File: file, Line: line, Function: function}
			if o.Inline && function != "" {
				lineInfo.InlineStack = []schema.InlineFrame{{Function: function, File: file, Line: line, Depth: 0}}
			}
			report.Line = lineInfo
			report.Stats.ElapsedMS = time.Since(started).Milliseconds()
			return report, nil
		}
	}
	line := reify.Addr2LineFromArtifact(artifact, o.LineAddress)
	report.Line = &schema.LineInfo{Address: line.Address, Found: line.Found, File: line.File, Line: line.Line, Function: line.Function, Reason: line.Reason}
	report.Stats.ElapsedMS = time.Since(started).Milliseconds()
	if !line.Found {
		report.AddDiagnostic("info", line.Reason, "no DWARF line entry for this address")
	}
	return report, nil
}

func schemaSymbol(item symbol.Symbol) schema.Symbol {
	demangled := ""
	if item.Mangled == "" {
		if text, ok := symbol.DemangledName(item.Name); ok {
			demangled = text
		}
	}
	return schema.Symbol{
		ID: symbolID(item), Name: item.Name, Mangled: item.Mangled, Demangled: demangled,
		Address: item.Address, Size: item.Size, Kind: string(item.Kind),
		Imported: item.Imported, Dynamic: item.Dynamic, Library: item.Library, Source: item.Source,
	}
}

// ErrUsage marks a backend error caused by the request, not the image. The
// service maps it to usage_error so the CLI exits 2.
var ErrUsage = errors.New("usage")

// usageFailure keeps the backend message and matches ErrUsage without adding a
// visible "usage:" prefix.
type usageFailure struct{ err error }

func (u usageFailure) Error() string { return u.err.Error() }
func (u usageFailure) Unwrap() error { return u.err }
func (u usageFailure) Is(target error) bool {
	return target == ErrUsage
}

func mapBackendError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, core.ErrNotExecutable) {
		return usageFailure{err: err}
	}
	return err
}

func rawFDEs(artifact *core.Artifact) []schema.FDE {
	if artifact == nil || artifact.Hints == nil || len(artifact.Hints.EHFrame) == 0 {
		return nil
	}
	var order binary.ByteOrder = binary.LittleEndian
	if artifact.Target.ByteOrder == core.BigEndian {
		order = binary.BigEndian
	}
	ptrSize := artifact.Target.Bits / 8
	if ptrSize != 4 && ptrSize != 8 {
		ptrSize = 8
	}
	entries := arch.FrameDescriptionEntriesWithOrder(artifact.Hints.EHFrame, artifact.Hints.EHFrameAddr, order, ptrSize)
	result := make([]schema.FDE, 0, len(entries))
	for _, entry := range entries {
		result = append(result, schema.FDE{PCBegin: entry.Location, PCRange: entry.Range})
	}
	return result
}

// Functions lists the recovered function table, including .eh_frame and other
// metadata boundaries that the symbol table does not carry.
func nativeFunctions(ctx context.Context, path string, o nativeOptions) (*schema.Report, error) {
	started := time.Now()
	report := schema.New("functions")
	report.Backend = schema.BackendYaklangReify

	artifact, release, err := inspectArtifact(ctx, path, o, false)
	if err != nil {
		return report, mapBackendError(err)
	}
	defer release()
	fillArtifactMeta(report, artifact)
	fdes := rawFDEs(artifact)
	fdeStarts := make(map[uint64]bool, len(fdes))
	for _, entry := range fdes {
		fdeStarts[entry.PCBegin] = true
	}
	if o.FunctionsView == "fde" || o.FunctionsCount {
		report.Stats.FDETotal = len(fdes)
		offset := o.ListOffset
		if offset < 0 {
			offset = 0
		}
		if offset > len(fdes) {
			offset = len(fdes)
		}
		page := fdes[offset:]
		fdeLimit := o.ListLimit
		if fdeLimit == 0 {
			fdeLimit = o.FunctionLimit
		}
		if fdeLimit > 0 && len(page) > fdeLimit {
			page = page[:fdeLimit]
		}
		report.FDEs = page
		report.Stats.Returned = len(page)
		report.Stats.Limit = fdeLimit
		if len(page) < len(fdes) {
			report.MarkTruncated("fdes")
		}
	}
	if o.FunctionsCount {
		report.Count = len(fdes)
		report.CountOnly = true
	}

	boundaries := fillFunctionBoundariesWithContext(ctx, report, artifact, o)
	if err := ctx.Err(); err != nil {
		return report, err
	}
	if o.FunctionsCheckBoundary {
		applyBoundaryCheck(report, boundaries, o.FunctionsCheckAddress)
	}
	report.Stats.ElapsedMS = time.Since(started).Milliseconds()
	return report, nil
}

// fillFunctionBoundaries maps the recovered function table, applies the
// requested filter/page and records the matching totals. It is shared by
// functions and detect so the same binary reports one functions_total. The
// full discovered list is returned for boundary checks.
func fillFunctionBoundaries(report *schema.Report, artifact *core.Artifact, o nativeOptions) []core.FunctionBoundary {
	return fillFunctionBoundariesWithContext(context.Background(), report, artifact, o)
}

func fillFunctionBoundariesWithContext(ctx context.Context, report *schema.Report, artifact *core.Artifact, o nativeOptions) []core.FunctionBoundary {
	boundaries, stats, err := discoverBoundaries(ctx, artifact)
	if err != nil {
		return nil
	}
	filter := strings.ToLower(strings.TrimSpace(o.FuncFilter))
	var ownerFilter uint64
	ownerFilterSet := false
	if raw := strings.TrimSpace(o.FunctionsCheckAddress); raw != "" {
		if parsed, parseErr := strconv.ParseUint(raw, 0, 64); parseErr == nil {
			ownerFilter, ownerFilterSet = parsed, true
		}
	}
	functions := make([]schema.Function, 0, len(boundaries))
	for _, boundary := range boundaries {
		if ownerFilterSet && ownerFilter != boundary.Address && (ownerFilter < boundary.Address || ownerFilter >= boundary.Address+boundary.Size) {
			continue
		}
		name := boundary.Name
		if name == "" {
			name = fmt.Sprintf("sub_0x%x", boundary.Address)
		}
		if filter != "" {
			haystack := strings.ToLower(name)
			if !strings.Contains(haystack, filter) && !strings.Contains(fmt.Sprintf("0x%x", boundary.Address), filter) {
				continue
			}
		}
		functions = append(functions, schema.Function{
			ID: functionID(boundary.Address, name), Name: name,
			Address: boundary.Address, Size: boundary.Size,
			Source: string(boundary.Source), Trusted: boundary.Confidence == core.BoundaryTrusted,
			Confidence: boundaryConfidence(boundary.Confidence == core.BoundaryTrusted),
			Mode:       boundary.Mode, Extended: boundary.Extended, ExtensionCapped: boundary.ExtensionCapped,
			OriginalSize: boundary.OriginalSize,
		})
	}
	sort.SliceStable(functions, func(i, j int) bool {
		if functions[i].Address != functions[j].Address {
			return functions[i].Address < functions[j].Address
		}
		return functions[i].Name < functions[j].Name
	})
	total := len(functions)
	offset := o.FunctionOffset
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	page := functions[offset:]
	limit := o.functionLimit()
	if limit > 0 && len(page) > limit {
		page = page[:limit]
	}
	report.Functions = page
	report.Stats.FunctionsTotal = total
	report.Stats.FunctionsReturned = len(page)
	report.Stats.Total = total
	report.Stats.Returned = len(page)
	report.Stats.Limit = limit
	report.Stats.TruncatedFunctions = total - offset - len(page)
	if report.Stats.TruncatedFunctions > 0 {
		report.MarkTruncated("functions")
		report.AddDiagnostic("info", "functions_paged", fmt.Sprintf("returned %d of %d functions (limit=%d, offset=%d); pass --limit -1 to list all", len(page), total, limit, offset))
	}
	report.Stats.Boundaries = boundaryStats(stats)
	return boundaries
}

// applyBoundaryCheck turns CheckBoundaries issues into the envelope list. An
// address filter keeps only the issue whose own boundary starts there.
func applyBoundaryCheck(report *schema.Report, boundaries []core.FunctionBoundary, address string) {
	issues := reify.CheckBoundaries(boundaries)
	filter := uint64(0)
	filtered := strings.TrimSpace(address) != ""
	if filtered {
		value, err := strconv.ParseUint(strings.TrimSpace(address), 0, 64)
		if err != nil {
			report.Fail(schema.CodeUsage, fmt.Sprintf("invalid --addr %q", address))
			return
		}
		filter = value
	}
	report.BoundaryIssues = make([]schema.BoundaryIssue, 0, len(issues))
	for _, issue := range issues {
		if filtered && issue.Address != filter {
			continue
		}
		report.BoundaryIssues = append(report.BoundaryIssues, schema.BoundaryIssue{
			Kind: string(issue.Kind), Address: issue.Address, Name: issue.Name,
			Size: issue.Size, Source: string(issue.Source),
			Confidence: string(issue.Confidence), ConflictsWith: issue.ConflictsWith,
		})
	}
	report.Stats.BoundaryIssuesTotal = len(report.BoundaryIssues)
}

// Sections lists every image section with the derived executable and file-backed
// facts.
func nativeSections(ctx context.Context, path string, o nativeOptions) (*schema.Report, error) {
	started := time.Now()
	report := schema.New("sections")
	report.Backend = schema.BackendYaklangReify

	artifact, release, err := inspectArtifact(ctx, path, o, false)
	if err != nil {
		return report, mapBackendError(err)
	}
	defer release()
	fillArtifactMeta(report, artifact)
	if o.SectionsProgramHeaders && artifact.Image != nil {
		for _, program := range artifact.Image.ProgramHeaders {
			report.ProgramHeaders = append(report.ProgramHeaders, schema.ProgramHeader{
				Type: program.Type, TypeName: elf.ProgType(program.Type).String(), Flags: program.Flags, Offset: program.Offset,
				Vaddr: program.Vaddr, Paddr: program.Paddr, FileSize: program.FileSize,
				MemSize: program.MemSize, Align: program.Align,
			})
		}
	}
	total := len(report.Sections)
	offset := o.ListOffset
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	page := report.Sections[offset:]
	if o.ListLimit > 0 && len(page) > o.ListLimit {
		page = page[:o.ListLimit]
	}
	report.Sections = page
	report.Stats.Sections = total
	report.Stats.Total = total
	report.Stats.Returned = len(page)
	report.Stats.Limit = o.ListLimit
	if total > offset+len(page) {
		report.MarkTruncated("sections")
	}
	report.Stats.ElapsedMS = time.Since(started).Milliseconds()
	return report, nil
}

// Xref finds direct references to the requested addresses in the executable
// sections.
func nativeXref(ctx context.Context, path string, o nativeOptions) (*schema.Report, error) {
	started := time.Now()
	report := schema.New("xref")
	report.Backend = schema.BackendYaklangReify

	lite := !o.IncludeRelocations && !o.IncludeGOT
	artifact, release, err := inspectArtifact(ctx, path, o, lite)
	if err != nil {
		return report, mapBackendError(err)
	}
	defer release()
	fillArtifactMeta(report, artifact)
	report.Xrefs = []schema.Xref{}
	resolvedStrings := 0
	hasFromStrings := strings.TrimSpace(o.XrefFromStrings) != ""
	if hasFromStrings {
		pattern, compileErr := regexp.Compile(o.XrefFromStrings)
		if compileErr != nil {
			report.Fail(schema.CodeUsage, compileErr.Error())
			return report, nil
		}
		seen := map[uint64]bool{}
		for _, target := range o.Targets {
			seen[target] = true
		}
		o.Targets = o.Targets[:0]
		for target := range seen {
			o.Targets = append(o.Targets, target)
		}
		encodings := []string{"ascii"}
		if artifact.Format == core.FormatPE {
			encodings = []string{"ascii", "utf16le"}
		}
		for _, encoding := range encodings {
			items, _ := reify.StringsFromArtifactContext(ctx, artifact, reify.StringOptions{Encoding: encoding})
			addTarget := func(addr uint64, normalize bool) {
				target := addr
				if normalize && encoding == "ascii" {
					target = referenceTarget(artifact, addr)
				}
				if !seen[target] {
					seen[target] = true
					o.Targets = append(o.Targets, target)
				}
			}
			for _, item := range items {
				if !item.Mapped {
					continue
				}
				locs := pattern.FindAllStringIndex(item.Value, -1)
				if len(locs) == 0 {
					continue
				}
				resolvedStrings++
				addTarget(item.Address, true)
				// Also add exact match start offsets inside the scanned string
				// run without walking backwards to the preceding NUL byte: Go
				// concatenates .rodata strings into NUL-free blobs, and C rodata
				// constants can abut a string with printable bytes.
				for _, loc := range locs {
					if loc[0] <= 0 {
						continue
					}
					byteOff := uint64(loc[0])
					if encoding == "utf16le" {
						byteOff = utf16ByteOffset(item.Value, loc[0])
					}
					addTarget(item.Address+byteOff, false)
				}
			}
		}
		sort.Slice(o.Targets, func(i, j int) bool { return o.Targets[i] < o.Targets[j] })
		if len(o.Targets) == 0 {
			// An empty target list is not an empty query: the scanner would
			// treat it as "scan everything" and invent targets.
			report.Coverage = &schema.Coverage{
				ResolvedStrings: &resolvedStrings, Sources: selectedSources(o),
				InstructionScan: !o.SkipInstructions, Relocations: o.IncludeRelocations,
				GOT: o.IncludeGOT, DataPointers: o.IncludeDataPointers,
				Complete: true, Note: "no mapped string matched --from-strings; nothing to scan",
			}
			return report, nil
		}
	}
	if err := validateXrefTargets(artifact, o.Targets, report); err != nil {
		report.Coverage = &schema.Coverage{
			RequestedTargets: len(o.Targets), Sources: selectedSources(o),
			InstructionScan: !o.SkipInstructions, Relocations: o.IncludeRelocations,
			GOT: o.IncludeGOT, DataPointers: o.IncludeDataPointers,
			Complete: false, Note: err.Error(),
		}
		return report, nil
	}

	result, err := corexref.Scan(ctx, artifact, corexref.Options{
		Targets:             o.Targets,
		MaxRefs:             o.MaxRefs,
		Discover:            true,
		SkipInstructions:    o.SkipInstructions,
		IncludeRelocations:  o.IncludeRelocations,
		IncludeDataPointers: o.IncludeDataPointers,
		IncludeGOT:          o.IncludeGOT,
		Progress:            o.Progress,
	})
	if err != nil {
		return report, mapBackendError(err)
	}
	report.Xrefs = make([]schema.Xref, 0, len(result.Refs))
	for _, ref := range result.Refs {
		item := schema.Xref{
			From:           ref.From,
			FromAddress:    ref.From,
			To:             ref.To,
			Kind:           string(ref.Kind),
			RefType:        string(ref.RefType),
			Instruction:    ref.Instruction,
			Bytes:          ref.Bytes,
			Size:           ref.Size,
			Section:        ref.Section,
			Function:       ref.FuncAddress,
			FunctionName:   ref.FuncName,
			BoundarySource: string(ref.BoundarySource),
			Confidence:     ref.Confidence,
			Container:      xrefContainer(artifact, ref.To),
		}
		if o.XrefWithValues {
			item.TargetValue, item.TargetKind = xrefTargetValue(artifact, ref.To)
		}
		report.Xrefs = append(report.Xrefs, item)
	}
	report.Stats.XrefsTotal = len(result.Refs)
	report.Stats.Total = len(result.Refs)
	report.Stats.Returned = len(result.Refs)
	report.Stats.Limit = o.MaxRefs
	annotateDataRefOwners(ctx, artifact, report.Xrefs)
	report.Coverage = xrefCoverage(report, artifact, o, result)
	if hasFromStrings {
		report.Coverage.ResolvedStrings = &resolvedStrings
	}
	report.Stats.ElapsedMS = time.Since(started).Milliseconds()
	addCoreDiagnostics(report, result.Diagnostics)
	return report, nil
}

// annotateDataRefOwners attributes a data-stored reference to the function
// that references its container. A pointer array element often has no direct
// code reference; the code references the array base instead. The note keeps
// the remaining cases explicit instead of leaving function_name silently empty.
func annotateDataRefOwners(ctx context.Context, artifact *core.Artifact, refs []schema.Xref) {
	anchors := make([]uint64, 0, len(refs))
	seen := map[uint64]bool{}
	add := func(address uint64) {
		if address != 0 && !seen[address] {
			seen[address] = true
			anchors = append(anchors, address)
		}
	}
	for index := range refs {
		if !ownerlessDataRef(artifact, &refs[index]) {
			continue
		}
		add(refs[index].From)
		if symbol, ok := artifact.Image.SymbolAt(refs[index].From); ok {
			add(symbol.Address)
		}
	}
	if len(anchors) == 0 {
		return
	}
	if executableBytes(artifact) > dataOwnerScanBudget {
		for index := range refs {
			if ownerlessDataRef(artifact, &refs[index]) {
				refs[index].Note = dataRefNote(artifact, &refs[index], true)
			}
		}
		return
	}
	parents, _ := scanRefs(ctx, artifact, reify.SymbolBoundaries(artifact), anchors, nil, maxOwnerScanBytes)
	for index := range refs {
		ref := &refs[index]
		if !ownerlessDataRef(artifact, ref) {
			continue
		}
		owner, anchor := corexref.Ref{}, uint64(0)
		candidates := []uint64{ref.From}
		if symbol, ok := artifact.Image.SymbolAt(ref.From); ok {
			candidates = append(candidates, symbol.Address)
		}
		for _, candidate := range candidates {
			for _, parent := range parents[candidate] {
				if parent.FuncName != "" {
					owner, anchor = parent, candidate
					break
				}
			}
			if owner.FuncName != "" {
				break
			}
		}
		if owner.FuncName != "" {
			ref.Function = owner.FuncAddress
			ref.FunctionName = owner.FuncName
			ref.Note = fmt.Sprintf("owner inferred from a code reference at 0x%x to the data container", anchor)
			continue
		}
		ref.Note = dataRefNote(artifact, ref, false)
	}
}

// dataOwnerScanBudget bounds the extra instruction scan that owner inference
// costs. A data-only xref on a very large image stays cheap and reports the
// stored pointer without a guessed owner.
const dataOwnerScanBudget = 64 << 20

func dataRefNote(artifact *core.Artifact, ref *schema.Xref, skipped bool) string {
	slot := dataSlotSection(artifact, ref.From)
	if skipped {
		if slot != "" {
			return fmt.Sprintf("absolute data pointer stored in %s; owner inference skipped because the executable image exceeds the 64 MiB budget", slot)
		}
		return "absolute data pointer; owner inference skipped because the executable image exceeds the 64 MiB budget"
	}
	if slot != "" {
		return fmt.Sprintf("absolute data pointer stored in %s; no code reference to the slot or its containing symbol, so no function owner", slot)
	}
	return "absolute data pointer; no code reference to the slot or its containing symbol, so no function owner"
}

func executableBytes(artifact *core.Artifact) uint64 {
	if artifact == nil {
		return 0
	}
	if artifact.Hints != nil {
		var total uint64
		for _, region := range artifact.Hints.ExecSections {
			total += region.Size
		}
		if total > 0 {
			return total
		}
	}
	if artifact.Image == nil {
		return 0
	}
	var total uint64
	for _, section := range artifact.Image.Sections {
		if section.Flags&0x4 != 0 {
			total += section.FileSize
		}
	}
	return total
}

// ownerlessDataRef reports a reference stored in a non-executable section that
// the scanner could not attribute to a recovered function.
func ownerlessDataRef(artifact *core.Artifact, ref *schema.Xref) bool {
	if artifact == nil || artifact.Image == nil || ref == nil {
		return false
	}
	if ref.FunctionName != "" || ref.Function != 0 {
		return false
	}
	switch corexref.RefType(ref.RefType) {
	case corexref.RefTypeDataPointer, corexref.RefTypeReloc, corexref.RefTypeAbsolute:
	default:
		return false
	}
	return dataSlotSection(artifact, ref.From) != ""
}

func dataSlotSection(artifact *core.Artifact, address uint64) string {
	if artifact == nil || artifact.Image == nil {
		return ""
	}
	section, ok := artifact.Image.SectionAt(address)
	if !ok || section.Flags&0x4 != 0 {
		return ""
	}
	return section.Name
}

func xrefTargetValue(artifact *core.Artifact, address uint64) (string, string) {
	if artifact == nil || artifact.Image == nil || artifact.Reader == nil {
		return "", ""
	}
	if value, ok := artifact.StringAt(referenceTarget(artifact, address), 512); ok {
		return value, "string"
	}
	section, ok := artifact.Image.SectionAt(address)
	if !ok || section.Flags&0x4 != 0 || address < section.VirtualAddress {
		return "", ""
	}
	offset := address - section.VirtualAddress
	if offset+8 > section.FileSize {
		return "", ""
	}
	data, err := artifact.Reader.Bytes(section.FileOffset+offset, 8)
	if err != nil {
		return "", ""
	}
	return fmt.Sprintf("0x%x", binary.LittleEndian.Uint64(data)), "uint64"
}

func xrefContainer(artifact *core.Artifact, address uint64) *schema.XrefContainer {
	if artifact == nil || artifact.Image == nil {
		return nil
	}
	if symbol, ok := artifact.Image.SymbolAt(address); ok && symbol.Name != "" {
		return &schema.XrefContainer{Kind: "symbol", Address: symbol.Address, Name: symbol.Name}
	}
	if section, ok := artifact.Image.SectionAt(address); ok {
		return &schema.XrefContainer{Kind: "section", Address: section.VirtualAddress, Name: section.Name, Section: section.Name}
	}
	return &schema.XrefContainer{Kind: "unmapped", Address: address}
}

// validateXrefTargets is the single address check for every xref source.
func selectedSources(o nativeOptions) []string {
	sources := make([]string, 0, 4)
	if !o.SkipInstructions {
		sources = append(sources, "insn")
	}
	if o.IncludeRelocations {
		sources = append(sources, "reloc")
	}
	if o.IncludeGOT {
		sources = append(sources, "got")
	}
	if o.IncludeDataPointers {
		sources = append(sources, "data")
	}
	return sources
}

func xrefCoverage(report *schema.Report, artifact *core.Artifact, o nativeOptions, result *corexref.Result) *schema.Coverage {
	if report == nil || artifact == nil || result == nil {
		return nil
	}
	sources := selectedSources(o)
	matched := make(map[uint64]bool)
	for _, ref := range result.Refs {
		matched[ref.To] = true
	}
	unmatched := make([]string, 0)
	requested := make(map[uint64]bool)
	for _, target := range o.Targets {
		if target == 0 {
			continue
		}
		requested[target] = true
		if !matched[target] {
			unmatched = append(unmatched, fmt.Sprintf("0x%x", target))
		}
	}
	maxRefs := o.MaxRefs
	if maxRefs <= 0 {
		maxRefs = corexref.DefaultMaxRefsPerRun
	}
	execSections := 0
	var execBytes uint64
	if artifact.Hints != nil {
		for _, region := range artifact.Hints.ExecSections {
			if region.Size == 0 {
				continue
			}
			execSections++
			execBytes += region.Size
		}
	}
	complete := true
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.Code == "xref-region" || diagnostic.Code == "xref-scan" {
			complete = false
		}
	}
	if len(result.Refs) >= maxRefs {
		complete = false
	}
	note := ""
	if !o.SkipInstructions && result.Stats.ScannedSections == 0 {
		complete = false
		note = "instruction scanning was requested but no executable section was readable"
	} else if o.SkipInstructions {
		note = "instruction scan was skipped; only the selected relocation, GOT or data sources were checked"
	} else if result.Stats.ScannedBytes < execBytes {
		complete = false
		note = fmt.Sprintf("scanned %d of %d executable bytes", result.Stats.ScannedBytes, execBytes)
	}
	if len(result.Refs) == 0 && complete {
		note = "all selected sources were scanned; no direct reference was found"
	}
	if len(result.Refs) >= maxRefs {
		note = fmt.Sprintf("max-refs %d reached; more references may exist", maxRefs)
	}
	if ownerless := countOwnerlessDataRefs(artifact, report); ownerless > 0 {
		detail := fmt.Sprintf("%d data hit(s) have no function owner; the slot is stored data (see each xref note)", ownerless)
		if note == "" {
			note = detail
		} else {
			note += "; " + detail
		}
	}
	if unmatched == nil {
		unmatched = []string{}
	}
	return &schema.Coverage{
		RequestedTargets: len(requested), MappedTargets: len(requested),
		MatchedTargets: len(matched), UnmatchedTargets: unmatched,
		Sources: sources, InstructionScan: !o.SkipInstructions,
		Relocations: o.IncludeRelocations, GOT: o.IncludeGOT, DataPointers: o.IncludeDataPointers,
		ScannedSections: result.Stats.ScannedSections, ScannedBytes: result.Stats.ScannedBytes,
		ExecSections: execSections, ExecBytes: execBytes, MaxRefs: maxRefs,
		Truncated: len(result.Refs) >= maxRefs, Complete: complete, Note: note,
	}
}

func countOwnerlessDataRefs(artifact *core.Artifact, report *schema.Report) int {
	if report == nil {
		return 0
	}
	count := 0
	for index := range report.Xrefs {
		if ownerlessDataRef(artifact, &report.Xrefs[index]) {
			count++
		}
	}
	return count
}

func validateXrefTargets(artifact *core.Artifact, targets []uint64, report *schema.Report) error {
	if artifact == nil || artifact.Image == nil {
		report.Fail(schema.CodeBackendFailed, "xref needs an image")
		return fmt.Errorf("xref needs an image")
	}
	for _, target := range targets {
		section, ok := artifact.Image.SectionAt(target)
		if !ok {
			message := fmt.Sprintf("E_ADDR_UNMAPPED: address 0x%x is not in any section", target)
			report.AddDiagnostic("error", "E_ADDR_UNMAPPED", message)
			report.Fail(schema.CodeAddrUnmapped, message)
			return fmt.Errorf("%s", message)
		}
		if target-section.VirtualAddress >= section.FileSize {
			message := fmt.Sprintf("E_ADDR_OUT_OF_RANGE: address 0x%x is past the file-backed bytes of section %q", target, section.Name)
			report.AddDiagnostic("error", "E_ADDR_OUT_OF_RANGE", message)
			report.Fail(schema.CodeAddrOutOfRange, message)
			return fmt.Errorf("%s", message)
		}
	}
	return nil
}

// Constants searches one typed value in the image. The search reuses the
// extract kind vocabulary; refs for a hit are an xref call with the same
// address, not a second engine.
func nativeConstants(ctx context.Context, path string, o nativeOptions) (*schema.Report, error) {
	started := time.Now()
	report := schema.New("constants")
	report.Backend = schema.BackendYaklangReify

	artifact, release, err := inspectArtifact(ctx, path, o, !o.ConstantWithRefs)
	if err != nil {
		return report, mapBackendError(err)
	}
	defer release()
	fillArtifactMeta(report, artifact)

	kindName := o.ConstantKind
	if kindName == "" {
		kindName = reify.ExtractKindStringCName
	}
	kind, err := reify.ParseExtractKind(kindName)
	if err != nil {
		report.ConstantError = &schema.ExtractError{Code: reify.ExtractErrUnknownKind, Message: err.Error()}
		report.Fail(schema.CodeUsage, err.Error())
		return report, nil
	}
	endian, err := reify.ParseExtractEndian(o.ConstantEndian)
	if err != nil {
		report.ConstantError = &schema.ExtractError{Code: reify.ConstantErrValueInvalid, Message: err.Error()}
		report.Fail(schema.CodeUsage, err.Error())
		return report, nil
	}
	result := reify.SearchConstantsFromArtifactContext(ctx, artifact, reify.ConstantSearchRequest{
		Kind:            kind,
		Value:           o.ConstantValue,
		MinLen:          o.ConstantMinLen,
		MaxLen:          o.ConstantMaxLen,
		Sections:        o.ConstantSections,
		Encoding:        reify.ConstantEncoding(o.ConstantEncoding),
		CaseInsensitive: o.ConstantCaseInsensitive,
		Substring:       o.ConstantSubstring,
		Regex:           o.ConstantRegex,
		Limit:           o.ConstantLimit,
		Offset:          o.ConstantOffset,
		MaxRawBytes:     o.ConstantMaxRawBytes,
		MaxPreview:      o.ConstantMaxPreview,
		Endian:          endian,
	})
	if result.Error != nil {
		report.ConstantError = &schema.ExtractError{Code: result.Error.Code, Message: result.Error.Message}
		switch result.Error.Code {
		case reify.ExtractErrUnknownKind, reify.ConstantErrValueInvalid, reify.ConstantErrValueRequired,
			reify.ConstantErrSectionNotFound, reify.ConstantErrEncodingNotFound, reify.ConstantErrLimitInvalid:
			report.Fail(schema.CodeUsage, result.Error.Message)
		default:
			report.Fail(schema.CodeBackendFailed, result.Error.Message)
		}
		return report, nil
	}
	refsByTarget := map[uint64][]schema.ConstantRef{}
	if o.ConstantWithRefs {
		targets := make([]uint64, 0, len(result.Matches))
		for _, match := range result.Matches {
			targets = append(targets, referenceTarget(artifact, match.Address))
		}
		boundaries := reify.SymbolBoundaries(artifact)
		refs, _ := scanRefs(ctx, artifact, boundaries, targets, nil, maxWithRefsScanBytes)
		refs, _ = expandAllRefOwners(ctx, artifact, boundaries, refs)
		for target, list := range refs {
			for _, ref := range list {
				refsByTarget[target] = append(refsByTarget[target], schema.ConstantRef{
					From: ref.From, Function: ref.FuncAddress, FunctionName: ref.FuncName,
					Instruction: ref.Instruction, Kind: string(ref.Kind), Confidence: ref.Confidence,
				})
			}
		}
	}
	for _, match := range result.Matches {
		item := schema.Constant{
			Address: match.Address, FileOffset: match.FileOffset, Section: match.Section,
			SectionOffset: sectionOffset(artifact, match.Address), Kind: match.Kind, Size: match.Size,
			MatchOffset: match.MatchOffset, Preview: match.Preview,
			Value:  match.Preview,
			RawHex: match.RawHex, RawBytes: match.RawBytes, RawTruncated: match.RawTruncated,
			SameValueGroup: match.SameValueGroup, SameValueCount: match.SameValueCount,
			Source: "section_scan", Confidence: constantConfidence(o.ConstantSubstring),
			Refs: refsByTarget[referenceTarget(artifact, match.Address)],
		}
		if o.ConstantAround > 0 {
			item.Context = extractContext(artifact, match.Address, match.FileOffset, match.Size, o.ConstantAround)
		}
		report.Constants = append(report.Constants, item)
	}
	report.Stats.ConstantsTotal = result.Total
	report.Stats.Total = result.Total
	report.Stats.Returned = len(report.Constants)
	report.Stats.Limit = o.ConstantLimit
	if result.Total > o.ConstantOffset+len(report.Constants) {
		report.MarkTruncated("constants")
	}
	report.Stats.ConstantGroups = result.GroupCount
	report.ConstantGroup = result.Group
	report.ConstantGroupCount = result.GroupCount
	report.Stats.ElapsedMS = time.Since(started).Milliseconds()
	report.Coverage = &schema.Coverage{
		RequestedTargets: 1, MappedTargets: 1, MatchedTargets: result.Total,
		Sources: []string{"constants"}, ScannedSections: result.Stats.ScannedSections,
		ScannedBytes: result.Stats.ScannedBytes, Complete: true,
		Note: "all selected sections were scanned; an empty result means no matching constant",
	}
	addCoreDiagnostics(report, result.Diagnostics)
	return report, nil
}

// Extract decodes one typed value from a file address.
func nativeExtract(ctx context.Context, path string, o nativeOptions) (*schema.Report, error) {
	started := time.Now()
	report := schema.New("extract")
	report.Backend = schema.BackendYaklangReify

	artifact, release, err := inspectArtifact(ctx, path, o, o.ExtractSymbol == "")
	if err != nil {
		return report, mapBackendError(err)
	}
	defer release()
	fillArtifactMeta(report, artifact)

	kindName := o.ExtractKind
	if kindName == "" {
		kindName = "string_c"
	}
	kind, err := reify.ParseExtractKind(kindName)
	if err != nil {
		report.Fail(schema.CodeUsage, err.Error())
		return report, nil
	}
	endian, err := reify.ParseExtractEndian(o.ExtractEndian)
	if err != nil {
		report.Fail(schema.CodeUsage, err.Error())
		return report, nil
	}
	addresses := o.ExtractAddresses
	if len(addresses) == 0 {
		addresses = []uint64{o.ExtractAddress}
	}
	if o.ExtractSymbol != "" {
		if artifact.Image == nil {
			report.Fail(schema.CodeUsage, "symbol resolution requires an image")
			return report, nil
		}
		var found *symbol.Symbol
		for index := range artifact.Image.Symbols {
			symbol := &artifact.Image.Symbols[index]
			if symbol.Name != o.ExtractSymbol {
				continue
			}
			if found == nil || symbol.Size > found.Size {
				found = symbol
			}
		}
		if found == nil {
			report.Fail(schema.CodeUsage, fmt.Sprintf("symbol %q not found", o.ExtractSymbol))
			return report, nil
		}
		addresses = []uint64{found.Address}
		if o.ExtractSize == 0 {
			o.ExtractSize = found.Size
		}
	}
	if o.ExtractSection != "" {
		var section *core.Section
		if artifact.Image != nil {
			for index := range artifact.Image.Sections {
				if artifact.Image.Sections[index].Name == o.ExtractSection {
					section = &artifact.Image.Sections[index]
					break
				}
			}
		}
		if section == nil {
			report.Fail(schema.CodeUsage, fmt.Sprintf("section %q not found", o.ExtractSection))
			return report, nil
		}
		if len(o.ExtractAddresses) == 0 && o.ExtractAddress == 0 {
			if o.ExtractFileOffset {
				addresses = []uint64{section.FileOffset}
			} else {
				addresses = []uint64{section.VirtualAddress}
			}
		}
	}
	converted := make([]schema.ExtractedData, 0, len(addresses))
	for _, address := range addresses {
		data := reify.ExtractFromArtifact(artifact, reify.ExtractRequest{
			Address:    address,
			FileOffset: o.ExtractFileOffset,
			Kind:       kind,
			Size:       o.ExtractSize,
			MaxBytes:   o.ExtractMaxBytes,
			Endian:     endian,
		})
		item := schema.ExtractedData{
			Address: data.Address, FileOffset: data.FileOffset, Kind: data.Kind, Size: data.Size,
			Truncated: data.Truncated, Section: data.Section, SectionOffset: sectionOffset(artifact, data.Address),
			Source: data.Source, Encoding: data.Encoding,
			RawBytes: data.RawBytes, StringValue: data.StringValue,
			UintValue: data.UintValue, IntValue: data.IntValue, FloatValue: data.FloatValue,
			PointerValue: data.PointerValue, ResolvedAddress: data.ResolvedAddress,
			Confidence: "exact",
		}
		if o.ExtractContext > 0 {
			if item.Section == "<file>" {
				item.Context = rawFileContext(artifact, item.FileOffset, item.Size, o.ExtractContext)
			} else {
				item.Context = extractContext(artifact, item.Address, item.FileOffset, item.Size, o.ExtractContext)
			}
		}
		if data.Error != nil {
			item.Error = &schema.ExtractError{Code: data.Error.Code, Message: data.Error.Message}
			switch data.Error.Code {
			case reify.ExtractErrTruncated:
				report.AddDiagnostic("warning", data.Error.Code, data.Error.Message)
			case reify.ExtractErrAddrUnmapped, reify.ExtractErrAddrOutOfRange, reify.ExtractErrSizeRequired, reify.ExtractErrUnknownKind:
				report.Fail(schema.CodeUsage, data.Error.Message)
			default:
				report.Fail(schema.CodeBackendFailed, data.Error.Message)
			}
		}
		converted = append(converted, item)
	}
	for index := range converted {
		converted[index].Value = extractedValue(converted[index])
	}
	if len(converted) > 0 {
		report.Extract = &converted[0]
	}
	// extracts is the canonical collection for both a single address and a
	// batch. extract stays as the first record for older callers.
	if converted == nil {
		converted = []schema.ExtractedData{}
	}
	report.Extracts = converted
	report.Stats.ElapsedMS = time.Since(started).Milliseconds()
	return report, nil
}

// extractedValue fills the one-field mirror of the typed decoded value.
func extractedValue(data schema.ExtractedData) any {
	switch {
	case data.UintValue != nil:
		return *data.UintValue
	case data.IntValue != nil:
		return *data.IntValue
	case data.FloatValue != nil:
		return *data.FloatValue
	case data.PointerValue != nil:
		return *data.PointerValue
	case data.StringValue != "":
		return data.StringValue
	case len(data.RawBytes) > 0:
		// bytes has no typed field; value carries the same hex spelling as a
		// constant preview so jq can read one key for every kind.
		return hex.EncodeToString(data.RawBytes)
	default:
		return nil
	}
}

func sectionOffset(artifact *core.Artifact, address uint64) uint64 {
	if artifact == nil || artifact.Image == nil {
		return 0
	}
	if section, ok := artifact.Image.SectionAt(address); ok && address >= section.VirtualAddress {
		return address - section.VirtualAddress
	}
	return 0
}

func boundaryConfidence(trusted bool) string {
	if trusted {
		return "exact"
	}
	return "heuristic"
}

func constantConfidence(substring bool) string {
	if substring {
		return "substring"
	}
	return "exact"
}

func boundaryStats(stats core.BoundaryStats) *schema.BoundaryStats {
	return &schema.BoundaryStats{
		Symbol: stats.Symbol, EHFrame: stats.EHFrame, FunctionStart: stats.FunctionStart,
		InitArray: stats.InitArray, PLT: stats.PLT, Entry: stats.Entry,
		Call: stats.Call, Scan: stats.Scan, Duplicates: stats.Duplicates,
	}
}

func trustedBoundary(source string) bool {
	switch core.BoundarySource(source) {
	case core.BoundarySymbol, core.BoundaryEHFrame, core.BoundaryFunctionStart:
		return true
	default:
		return false
	}
}

func fillDataFiles(report *schema.Report, data []csource.DataBlobOutput) {
	for _, blob := range data {
		report.DataFiles = append(report.DataFiles, schema.DataFile{
			Name: blob.Name, Base: blob.Base, Size: blob.Size, Section: blob.Section, Bytes: blob.Bytes,
		})
	}
}

func fillIncomplete(report *schema.Report, incomplete []core.IncompleteFunction) {
	for _, item := range incomplete {
		report.Incomplete = append(report.Incomplete, schema.Incomplete{
			Address: item.Address, Name: item.Name, Error: item.Error,
		})
	}
}

func fillArtifact(report *schema.Report, artifact *core.Artifact, o nativeOptions) {
	fillArtifactMeta(report, artifact)
	if artifact == nil || artifact.Image == nil {
		return
	}
	report.Stats.SymbolsTotal = len(artifact.Image.Symbols)
	fillSymbolsWithOptions(report, artifact, o)
}

// fillArtifactMeta fills everything that does not depend on the symbol list.
// Commands that never return symbols use it so truncated_symbols stays absent.
func fillArtifactMeta(report *schema.Report, artifact *core.Artifact) {
	if artifact == nil {
		return
	}
	report.Kind = schema.KindNative
	report.Format = string(artifact.Format)
	report.Arch = string(artifact.Target.Architecture)
	report.Bits = artifact.Target.Bits
	report.OS = string(artifact.Target.OS)
	report.ByteOrder = string(artifact.Target.ByteOrder)
	if artifact.Language != nil {
		report.Language = string(artifact.Language.Language)
	}
	if runtime := embeddedRuntime(artifact); runtime != "" {
		report.Runtime = runtime
		if report.Language == "rust" {
			report.Language = "c"
			report.AddDiagnostic("info", "embedded-runtime", runtime+" runtime detected; Rust symbol evidence does not identify the host image language")
		}
	}
	if report.Stats == nil {
		report.Stats = &schema.Stats{}
	}
	if artifact.Image != nil {
		report.Stats.Sections = len(artifact.Image.Sections)
	}
	fillEntryAndELFHeader(report, artifact)
	fillBuildFacts(report, artifact)
	if artifact.Image != nil {
		report.PDBPath = artifact.Image.PDBPath
		if artifact.Image.IAT != nil {
			report.IAT = &schema.IATInfo{Address: artifact.Image.IAT.Address, Size: artifact.Image.IAT.Size, Source: artifact.Image.IAT.Source}
		}
	}
	fillSections(report, artifact)
	addCoreDiagnostics(report, artifact.Diagnostics)
}

// embeddedRuntime recognizes packed JavaScript runtimes by their section
// names. It is deliberately narrow: absent one of these markers, the loader's
// language result is unchanged.
func embeddedRuntime(artifact *core.Artifact) string {
	if artifact == nil || artifact.Image == nil {
		return ""
	}
	hasBun, hasBuiltins := false, false
	hasNode, hasDeno := false, false
	for _, section := range artifact.Image.Sections {
		switch section.Name {
		case ".bun":
			hasBun = true
		case ".bun_builtins":
			hasBuiltins = true
		case ".sea", ".node_sea", ".nodejs":
			hasNode = true
		case ".deno":
			hasDeno = true
		}
	}
	switch {
	case hasBun:
		_ = hasBuiltins
		return "bun"
	case hasNode:
		return "node_sea"
	case hasDeno:
		return "deno"
	default:
		return ""
	}
}

// peSectionFlagNames decodes the IMAGE_SCN_* bits. An ELF rendering of a PE
// section prints meaningless names such as "strings" for a code section.
func peSectionFlagNames(raw uint64) []string {
	names := make([]string, 0, 4)
	known := uint64(0)
	for _, item := range []struct {
		bit  uint64
		name string
	}{
		{0x20, "code"}, {0x40, "initialized_data"}, {0x80, "uninitialized_data"},
		{0x200, "link_info"}, {0x800, "link_remove"}, {0x1000, "comdat"},
		{0x02000000, "discardable"}, {0x04000000, "not_cached"}, {0x08000000, "not_paged"},
		{0x10000000, "shared"}, {0x20000000, "execute"}, {0x40000000, "read"}, {0x80000000, "write"},
	} {
		known |= item.bit
		if raw&item.bit != 0 {
			names = append(names, item.name)
		}
	}
	if align := raw & 0x00f00000; align != 0 {
		names = append(names, fmt.Sprintf("align_0x%x", align>>20))
		known |= align
	}
	if rest := raw &^ known; rest != 0 {
		names = append(names, fmt.Sprintf("0x%x", rest))
	}
	return names
}

func sectionFlagNames(raw uint64) []string {
	names := make([]string, 0, 4)
	known := uint64(0)
	for _, item := range []struct {
		bit  uint64
		name string
	}{
		{0x1, "write"}, {0x2, "alloc"}, {0x4, "exec"},
		{0x10, "merge"}, {0x20, "strings"}, {0x40, "info_link"},
		{0x80, "link_order"}, {0x100, "os_nonconforming"},
		{0x200, "group"}, {0x400, "tls"}, {0x800, "compressed"},
	} {
		known |= item.bit
		if raw&item.bit != 0 {
			names = append(names, item.name)
		}
	}
	if rest := raw &^ known; rest != 0 {
		names = append(names, fmt.Sprintf("0x%x", rest))
	}
	return names
}

func fillSections(report *schema.Report, artifact *core.Artifact) {
	pecoff := artifact.Format == core.FormatPE || artifact.Format == core.FormatCOFF
	for _, section := range artifact.SectionInfos() {
		flags := sectionFlagNames(section.Flags)
		typeName := elf.SectionType(section.Type).String()
		typeValue := section.Type
		if pecoff {
			// A PE section header has characteristics, not an ELF sh_type.
			flags = peSectionFlagNames(section.Flags)
			typeName = ""
			typeValue = 0
		}
		report.Sections = append(report.Sections, schema.Section{
			Name:           section.Name,
			VirtualAddress: section.VirtualAddress,
			FileOffset:     section.FileOffset,
			Address:        section.VirtualAddress,
			OffsetAlias:    section.FileOffset,
			FileSize:       section.FileSize,
			Size:           section.MemorySize,
			MemorySize:     section.MemorySize,
			Flags:          flags,
			FlagsRaw:       section.Flags,
			Type:           typeValue,
			TypeName:       typeName,
			EntSize:        section.EntSize,
			Link:           section.Link,
			Info:           section.Info,
			Executable:     section.Executable,
			Writable:       section.Writable,
			FileBacked:     section.FileBacked,
		})
	}
}

// fillPacking records per-section entropy and sets the packed verdict when an
// executable section is both high-entropy and mostly undecodable.
func fillPacking(ctx context.Context, report *schema.Report, artifact *core.Artifact) {
	if report == nil || artifact == nil || artifact.Image == nil {
		return
	}
	type sectionKey struct {
		name   string
		vaddr  uint64
		offset uint64
	}
	sections := make(map[sectionKey]core.Section, len(artifact.Image.Sections))
	byVaddr := make(map[uint64]core.Section, len(artifact.Image.Sections))
	for _, section := range artifact.Image.Sections {
		sections[sectionKey{name: section.Name, vaddr: section.VirtualAddress, offset: section.FileOffset}] = section
		if section.VirtualAddress != 0 {
			byVaddr[section.VirtualAddress] = section
		}
	}
	for index := range report.Sections {
		item := &report.Sections[index]
		section, ok := sections[sectionKey{name: item.Name, vaddr: item.VirtualAddress, offset: item.FileOffset}]
		if !ok && item.VirtualAddress != 0 {
			section, ok = byVaddr[item.VirtualAddress]
		}
		if !ok || section.FileSize == 0 {
			continue
		}
		item.Entropy = math.Round(reify.SectionEntropy(artifact, section, 1<<20)*1000) / 1000
	}
	packed := reify.PackedSections(ctx, artifact)
	if len(packed) == 0 {
		return
	}
	report.Packed = true
	for _, signal := range packed {
		report.AddDiagnostic("warning", "packed-section", fmt.Sprintf(
			"executable section %q has entropy %.2f and only %.0f%% of a 4 KiB header decodes as instructions; the image is probably packed or encrypted",
			signal.Name, signal.Entropy, signal.DecodeCoverage*100))
	}
}

// resolveSelfContainedEntryMain selects the root function for
// `reify source --self-contained` when the caller did not pass --func.
// Preference order: an explicit "main" symbol, the recovered entry->main target
// from Entry(), and finally the image entry address (e_entry).
func resolveSelfContainedEntryMain(ctx context.Context, path string, o nativeOptions) (string, bool) {
	ent, err := nativeEntry(ctx, path, o)
	if err != nil || ent == nil {
		return "", false
	}
	if ent.EntryReport != nil && ent.EntryReport.Main != nil {
		m := ent.EntryReport.Main
		if m.Name != "" {
			return m.Name, true
		}
		if m.Address != 0 {
			return fmt.Sprintf("sub_0x%x", m.Address), true
		}
	}
	if ent.Entry != nil && ent.Entry.Address != 0 {
		addr := ent.Entry.Address
		if strings.EqualFold(ent.Arch, "arm") {
			addr &^= 1
		}
		return fmt.Sprintf("sub_0x%x", addr), true
	}
	return "", false
}

// decodeFailureCount counts diagnostics that say the bytes could not be decoded
// as machine instructions at all. Unsupported-but-valid instructions are NOT
// counted as non-code bytes.
func decodeFailureCount(diagnostics []core.Diagnostic) int {
	count := 0
	for _, item := range diagnostics {
		if item.Code == "decode-error" {
			count++
		}
	}
	return count
}

// regionNotCode decides when a lifted body is more likely data than code. A
// raw byte range has no boundary evidence, so two decode errors that make up a
// significant fraction of the stream are enough; a recovered function or whole
// image must be dominated by decode errors rather than hitting a few stray
// bytes in padding or CRT stubs.
func regionNotCode(failures, totalInstructions int, o nativeOptions) bool {
	if failures == 0 {
		return false
	}
	if o.Function == "" && (o.Address != "" || o.Size != "") {
		if failures < 2 {
			return false
		}
		return totalInstructions == 0 || failures*4 >= totalInstructions
	}
	if failures < 4 {
		return false
	}
	return totalInstructions == 0 || failures*3 >= totalInstructions
}

func mergeDebuglinkSymbols(artifact *core.Artifact, o nativeOptions, all []symbol.Symbol) []symbol.Symbol {
	if artifact == nil || artifact.Image == nil {
		return all
	}
	path := artifact.Origin.Name
	if path == "" {
		return all
	}
	debugPath := findDebuglink(path)
	if debugPath == "" {
		return all
	}
	file, err := elf.Open(debugPath)
	if err != nil {
		return all
	}
	defer file.Close()
	extra, err := file.Symbols()
	if err != nil {
		return all
	}
	seen := make(map[string]bool, len(all))
	for _, item := range all {
		seen[fmt.Sprintf("%s@0x%x", item.Name, item.Address)] = true
	}
	for _, item := range extra {
		if item.Name == "" || item.Section == elf.SHN_UNDEF {
			continue
		}
		key := fmt.Sprintf("%s@0x%x", item.Name, item.Value)
		if seen[key] {
			continue
		}
		seen[key] = true
		kind := symbol.SymbolUnknown
		if elf.ST_TYPE(item.Info) == elf.STT_FUNC {
			kind = symbol.SymbolFunction
		} else if elf.ST_TYPE(item.Info) == elf.STT_OBJECT {
			kind = symbol.SymbolObject
		}
		all = append(all, symbol.Symbol{
			Name: item.Name, Address: item.Value, Size: item.Size, Kind: kind,
			Source: symbol.SourceDebuglink,
		})
	}
	return all
}

func findDebuglink(path string) string {
	file, err := elf.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	section := file.Section(".gnu_debuglink")
	if section == nil {
		return ""
	}
	data, err := section.Data()
	if err != nil {
		return ""
	}
	end := 0
	for end < len(data) && data[end] != 0 {
		end++
	}
	if end == 0 {
		return ""
	}
	name := string(data[:end])
	dir := filepath.Dir(path)
	candidates := []string{
		filepath.Join(dir, name),
		filepath.Join(dir, ".debug", name),
		filepath.Join("/usr/lib/debug", dir, name),
	}
	for _, candidate := range candidates {
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

func symbolSource(item symbol.Symbol) string {
	if item.Source != "" {
		return item.Source
	}
	if item.Dynamic {
		return symbol.SourceDynsym
	}
	return symbol.SourceSymtab
}

func fillSymbols(report *schema.Report, artifact *core.Artifact, limit, offset int) {
	if artifact == nil || artifact.Image == nil {
		return
	}
	fillSymbolsList(report, artifact.Image.Symbols, limit, offset)
}

func fillSymbolsWithOptions(report *schema.Report, artifact *core.Artifact, o nativeOptions) {
	if artifact == nil || artifact.Image == nil {
		return
	}
	all := filterSymbols(artifact.Image.Symbols, o.SymbolInclude, o.SymbolKind)
	if o.Debuglink == "auto" {
		all = mergeDebuglinkSymbols(artifact, o, all)
	}
	fillSymbolsList(report, all, o.maxSymbols(), o.SymbolsOffset)
}

func filterSymbols(all []symbol.Symbol, include, kind string) []symbol.Symbol {
	include = strings.TrimSpace(strings.ToLower(include))
	kind = strings.TrimSpace(strings.ToLower(kind))
	if include == "" || include == "all" {
		include = ""
	}
	if kind == "" || kind == "string_c" || kind == "all" {
		kind = ""
	}
	result := make([]symbol.Symbol, 0, len(all))
	for _, item := range all {
		if kind != "" && string(item.Kind) != kind {
			continue
		}
		if include != "" {
			matched := false
			for _, part := range strings.Split(include, ",") {
				switch strings.TrimSpace(part) {
				case "dynamic":
					matched = matched || item.Dynamic
				case "local":
					matched = matched || (!item.Dynamic && !item.Imported)
				case "imported":
					matched = matched || item.Imported
				case "symtab", "dynsym", "debuglink", "relocation", "plt", "pclntab":
					matched = matched || symbolSource(item) == strings.TrimSpace(part)
				}
			}
			if !matched {
				continue
			}
		}
		result = append(result, item)
	}
	return result
}

func fillSymbolsList(report *schema.Report, all []symbol.Symbol, limit, offset int) {
	report.Stats.SymbolsTotal = len(all)
	report.Stats.Total = len(all)
	if offset < 0 {
		offset = 0
	}
	if offset > len(all) {
		offset = len(all)
	}
	page := all[offset:]
	if limit >= 0 && len(page) > limit {
		page = page[:limit]
	}
	report.Stats.Returned = len(page)
	report.Stats.SymbolsReturned = len(page)
	report.Stats.Limit = limit
	report.Stats.TruncatedSymbols = len(all) - offset - len(page)
	if report.Stats.TruncatedSymbols > 0 {
		report.MarkTruncated("symbols")
	}
	for index := range page {
		item := page[index]
		demangled := ""
		if item.Mangled == "" {
			if text, ok := symbol.DemangledName(item.Name); ok {
				demangled = text
			}
		}
		report.Symbols = append(report.Symbols, schema.Symbol{
			ID:        symbolID(item),
			Name:      item.Name,
			Mangled:   item.Mangled,
			Demangled: demangled,
			Address:   item.Address,
			Size:      item.Size,
			Kind:      string(item.Kind),
			Imported:  item.Imported,
			Dynamic:   item.Dynamic,
			Library:   item.Library,
			Source:    symbolSource(item),
		})
	}
	// This function fills symbols only. Detect fills the recovered function
	// table separately so functions_total always names the same population as
	// the functions command.
}

func functionSymbols(all []symbol.Symbol, limit, offset int) []schema.Function {
	functions := make([]schema.Function, 0, len(all))
	for index := range all {
		item := all[index]
		if item.Kind != symbol.SymbolFunction || item.Imported || item.Address == 0 {
			continue
		}
		functions = append(functions, schema.Function{
			ID:         functionID(item.Address, item.Name),
			Name:       item.Name,
			Address:    item.Address,
			Size:       item.Size,
			Source:     item.Source,
			Trusted:    true,
			Confidence: "exact",
		})
	}
	sort.SliceStable(functions, func(i, j int) bool {
		if functions[i].Address != functions[j].Address {
			return functions[i].Address < functions[j].Address
		}
		return functions[i].Name < functions[j].Name
	})
	if offset < 0 {
		offset = 0
	}
	if offset > len(functions) {
		offset = len(functions)
	}
	functions = functions[offset:]
	if limit >= 0 && len(functions) > limit {
		functions = functions[:limit]
	}
	return functions
}

func fillFunctionsFromIR(report *schema.Report, ir *core.LowIR) {
	if ir == nil || len(ir.Functions) == 0 {
		return
	}
	functions := make([]schema.Function, 0, len(ir.Functions))
	for _, fn := range ir.Functions {
		functions = append(functions, schema.Function{
			ID:         functionID(fn.Address, fn.Name),
			Name:       fn.Name,
			Address:    fn.Address,
			Size:       fn.Size,
			Source:     string(fn.Boundary),
			Trusted:    trustedBoundary(string(fn.Boundary)),
			Confidence: boundaryConfidence(trustedBoundary(string(fn.Boundary))),
		})
	}
	sort.SliceStable(functions, func(i, j int) bool {
		if functions[i].Address != functions[j].Address {
			return functions[i].Address < functions[j].Address
		}
		return functions[i].Name < functions[j].Name
	})
	if len(functions) > 0 {
		report.Functions = functions
		report.Stats.FunctionsTotal = len(functions)
		report.Stats.Returned = len(functions)
	}
}

func addCoreDiagnostics(report *schema.Report, diagnostics []core.Diagnostic) {
	for _, item := range diagnostics {
		report.AddDiagnostic("warning", item.Code, item.Message)
	}
}

// recoverLayouts calls the backend recovery through the public structrecover
// API. The upstream CLI glue is in package main, so it cannot be imported; the
// logic below only maps options and result fields.
func recoverLayouts(ctx context.Context, result *reify.Result, minFields int) ([]schema.Struct, []schema.StackVar, bool, []structrecover.Diagnostic, error) {
	language := ""
	if result.Artifact != nil && result.Artifact.Language != nil {
		language = string(result.Artifact.Language.Language)
	}
	switch strings.ToLower(language) {
	case "go":
		language = "golang"
	case "c++":
		language = "cpp"
	}
	options := []structrecover.Option{
		structrecover.WithLanguage(language),
		structrecover.WithContext(ctx),
		structrecover.WithBudget(structrecover.Budget{
			MaxObjects: 8192,
			MaxOps:     500000,
			MaxDepth:   32,
		}),
	}
	if minFields > 0 {
		options = append(options, structrecover.WithMinFields(minFields))
	}
	if result.Artifact != nil && result.Artifact.Target.Bits > 0 {
		options = append(options, structrecover.WithPointerSize(int64(result.Artifact.Target.Bits)/8))
	}
	if result.Artifact != nil && result.Artifact.Image != nil {
		image := result.Artifact.Image
		options = append(options, structrecover.WithAddressBase(func(address uint64) (uint64, uint64, bool) {
			entry, ok := image.SymbolAt(address)
			if !ok || entry.Imported || entry.Address == 0 || entry.Kind != symbol.SymbolObject {
				return 0, 0, false
			}
			return entry.Address, entry.Size, true
		}))
		hints := make([]structrecover.RelocationHint, 0, len(image.Relocations))
		for _, relocation := range image.Relocations {
			hints = append(hints, structrecover.RelocationHint{Address: relocation.Address, Value: relocation.Value})
		}
		if result.Artifact.Hints != nil {
			for slot, target := range result.Artifact.Hints.GOTRelocs {
				hints = append(hints, structrecover.RelocationHint{Address: slot, Value: target})
			}
		}
		options = append(options, structrecover.WithRelocationHints(hints))
		typeInfo := structrecover.TypeInfoScopes(result.Artifact)
		options = append(options, structrecover.WithClassBases(func(class string) []structrecover.ClassBase {
			if bases := structrecover.ClassBases(result.Artifact, class); len(bases) > 0 {
				return bases
			}
			if typeInfo[class] {
				return nil
			}
			return structrecover.ClassBasesFromIR(result.IR, class)
		}))
		options = append(options, structrecover.WithHasTypeInfo(func(class string) bool {
			return typeInfo[class]
		}))
		options = append(options, structrecover.WithVTableInfo(func(class string) structrecover.VTableInfo {
			return structrecover.VTableInfoOf(result.Artifact, class)
		}))
		knownClasses := symbol.KnownClassScopes(image.Symbols)
		options = append(options, structrecover.WithKnownClass(func(scope string) bool {
			return knownClasses[scope]
		}))
	}
	recovered, err := structrecover.RecoverDetailed(result.Program, options...)
	if err != nil {
		return nil, nil, false, nil, err
	}
	if err := (structrecover.HeuristicNamer{}).Name(ctx, recovered.Structs); err != nil {
		return nil, nil, false, nil, err
	}
	structs := make([]schema.Struct, 0, len(recovered.Structs))
	for _, item := range recovered.Structs {
		structs = append(structs, convertStruct(item))
	}
	stack := make([]schema.StackVar, 0, len(recovered.Stack))
	for _, item := range recovered.Stack {
		stack = append(stack, convertStackVar(item))
	}
	return structs, stack, recovered.Partial, recovered.Diagnostics, nil
}

func convertStruct(item *structrecover.Struct) schema.Struct {
	if item == nil {
		return schema.Struct{}
	}
	fields := make([]schema.Field, 0, len(item.Fields))
	for index := range item.Fields {
		fields = append(fields, convertField(item.Fields[index]))
	}
	union := make([]schema.Field, 0, len(item.UnionMembers))
	for index := range item.UnionMembers {
		union = append(union, convertField(item.UnionMembers[index]))
	}
	return schema.Struct{
		ID:           "struct:" + item.Name,
		Name:         item.Name,
		Size:         item.Size,
		Fields:       fields,
		Members:      append([]int64(nil), item.Members...),
		Functions:    append([]string(nil), item.Functions...),
		Hits:         item.Hits,
		Conflicts:    item.Conflicts,
		Score:        item.Score,
		Confidence:   item.Confidence,
		Union:        item.Union,
		UnionMembers: union,
		Recursive:    item.Recursive,
		Stack:        item.Stack,
		Interior:     item.Interior,
		FixedBase:    item.FixedBase,
		Flavor:       item.Flavor,
	}
}

func convertField(item structrecover.Field) schema.Field {
	var nested *schema.Struct
	if item.Nested != nil {
		value := convertStruct(item.Nested)
		nested = &value
	}
	return schema.Field{
		Offset:          item.Offset,
		Size:            item.Size,
		Kind:            item.Kind.String(),
		Name:            item.Name,
		Stride:          item.Stride,
		Count:           item.Count,
		PointerTo:       item.PointerTo,
		CharPointer:     item.CharPointer,
		Char:            item.Char,
		PointerDepth:    item.PointerDepth,
		Pointee:         item.Pointee,
		Unsigned:        item.Unsigned,
		FunctionPointer: item.FunctionPointer,
		Nested:          nested,
		Read:            item.Read,
		Write:           item.Write,
		Hits:            item.Hits,
		Confidence:      item.Confidence,
	}
}

func symbolID(item symbol.Symbol) string {
	if item.Address != 0 {
		return fmt.Sprintf("sym:0x%x:%s", item.Address, item.Name)
	}
	return "sym:" + item.Name
}

func functionID(address uint64, name string) string {
	if address != 0 {
		return fmt.Sprintf("fn:0x%x:%s", address, name)
	}
	return "fn:" + name
}

func convertStackVar(item *structrecover.StackVar) schema.StackVar {
	if item == nil {
		return schema.StackVar{}
	}
	fields := make([]schema.Field, 0, len(item.Fields))
	for index := range item.Fields {
		fields = append(fields, convertField(item.Fields[index]))
	}
	return schema.StackVar{
		ID:        fmt.Sprintf("stack:%d:%d", item.FuncID, item.Offset),
		FuncID:    item.FuncID,
		Offset:    item.Offset,
		Size:      item.Size,
		Aggregate: item.Aggregate,
		Fields:    fields,
		Object:    item.Object,
		Flavor:    item.Flavor,
	}
}

// Explain merges the facts a reverse engineer needs for one address: the
// containing function, symbols in that function, the containing section,
// direct xrefs and the function disassembly. It loads the image once.
func nativeExplain(ctx context.Context, path string, o nativeOptions) (*schema.Report, error) {
	started := time.Now()
	report := schema.New("explain")
	report.Backend = schema.BackendYaklangReify

	targetValue := strings.TrimSpace(o.Address)
	target, err := strconv.ParseUint(targetValue, 0, 64)
	if err != nil || targetValue == "" {
		report.Fail(schema.CodeUsage, "explain requires --address 0xADDR")
		return report, nil
	}
	artifact, release, err := inspectArtifact(ctx, path, o, false)
	if err != nil {
		return report, mapBackendError(err)
	}
	defer release()
	fillArtifactMeta(report, artifact)
	report.Address = target
	report.Xrefs = []schema.Xref{}

	boundaries, _, err := discoverBoundaries(ctx, artifact)
	if err != nil {
		return report, mapBackendError(err)
	}
	var owner *core.FunctionBoundary
	for index := range boundaries {
		boundary := &boundaries[index]
		if target >= boundary.Address && target < boundary.Address+boundary.Size {
			owner = boundary
			break
		}
	}
	if owner == nil {
		report.Fail(schema.CodeAddrUnmapped, fmt.Sprintf("E_ADDR_UNMAPPED: address 0x%x is not in any recovered function", target))
		return report, nil
	}
	name := owner.Name
	if name == "" {
		name = fmt.Sprintf("sub_0x%x", owner.Address)
	}
	report.Functions = []schema.Function{{
		ID: functionID(owner.Address, name), Name: name, Address: owner.Address, Size: owner.Size,
		Source: string(owner.Source), Trusted: owner.Confidence == core.BoundaryTrusted,
		Confidence: boundaryConfidence(owner.Confidence == core.BoundaryTrusted),
		Mode:       owner.Mode, Extended: owner.Extended, ExtensionCapped: owner.ExtensionCapped,
		OriginalSize: owner.OriginalSize,
	}}
	report.Function = &report.Functions[0]
	report.Stats.FunctionsTotal = len(boundaries)
	report.Stats.FunctionsReturned = 1
	report.Stats.Total = len(boundaries)
	report.Stats.Returned = 1
	report.Stats.Limit = 1
	report.Stats.Sections = len(artifact.Image.Sections)
	pecoff := artifact.Format == core.FormatPE || artifact.Format == core.FormatCOFF
	report.Sections = report.Sections[:0]
	for _, section := range artifact.SectionInfos() {
		if target >= section.VirtualAddress && target < section.VirtualAddress+section.MemorySize {
			flags := sectionFlagNames(section.Flags)
			if pecoff {
				flags = peSectionFlagNames(section.Flags)
			}
			report.Sections = append(report.Sections, schema.Section{
				Name: section.Name, VirtualAddress: section.VirtualAddress, FileOffset: section.FileOffset,
				Address: section.VirtualAddress, OffsetAlias: section.FileOffset,
				FileSize: section.FileSize, Size: section.MemorySize, MemorySize: section.MemorySize,
				Flags: flags, FlagsRaw: section.Flags,
				Executable: section.Executable, Writable: section.Writable, FileBacked: section.FileBacked,
			})
			report.Section = &report.Sections[len(report.Sections)-1]
			break
		}
	}
	report.Symbols = []schema.Symbol{}
	for _, symbol := range artifact.Image.Symbols {
		if symbol.Address >= owner.Address && symbol.Address < owner.Address+owner.Size {
			report.Symbols = append(report.Symbols, schemaSymbol(symbol))
		}
	}
	report.Stats.SymbolsTotal = len(report.Symbols)
	report.Stats.SymbolsReturned = len(report.Symbols)

	sortedBoundaries := append([]core.FunctionBoundary(nil), boundaries...)
	sort.Slice(sortedBoundaries, func(i, j int) bool { return sortedBoundaries[i].Address < sortedBoundaries[j].Address })
	xrefOptions := corexref.Options{
		Targets: []uint64{target}, Boundaries: sortedBoundaries,
		IncludeRelocations: true, IncludeDataPointers: true, IncludeGOT: true,
	}
	refs, err := corexref.Scan(ctx, artifact, xrefOptions)
	if err != nil {
		return report, mapBackendError(err)
	}
	for _, ref := range refs.Refs {
		report.Xrefs = append(report.Xrefs, schema.Xref{
			From: ref.From, FromAddress: ref.From, To: ref.To,
			Kind: string(ref.Kind), RefType: string(ref.RefType),
			Instruction: ref.Instruction, Bytes: ref.Bytes, Size: ref.Size,
			Section: ref.Section, Function: ref.FuncAddress, FunctionName: ref.FuncName,
			BoundarySource: string(ref.BoundarySource), Confidence: ref.Confidence,
		})
	}
	report.Stats.XrefsTotal = len(report.Xrefs)
	report.Coverage = xrefCoverage(report, artifact, nativeOptions{
		Targets: []uint64{target}, IncludeRelocations: true,
		IncludeDataPointers: true, IncludeGOT: true,
	}, refs)

	region, err := artifact.RegionAt(owner.Address, owner.Size)
	if err == nil {
		dis, disErr := asm2lowir.Disassemble(ctx, artifact, asm2lowir.WithRegion(region))
		if disErr == nil {
			report.Disassembly = dis.Text
			report.Stats.Instructions = dis.Instructions
			fillInstructionsWithBoundaries(report, artifact, dis.Text, o.Annotate, false, sortedBoundaries)
			addCoreDiagnostics(report, dis.Diagnostics)
		} else {
			report.AddDiagnostic("warning", "disassembly_failed", disErr.Error())
		}
	}
	report.Stats.ElapsedMS = time.Since(started).Milliseconds()
	return report, nil
}

// utf16ByteOffset computes the byte distance in UTF-16LE from the start of s
// to UTF-8 byte index byteIdx.
func utf16ByteOffset(s string, byteIdx int) uint64 {
	if byteIdx <= 0 {
		return 0
	}
	if byteIdx > len(s) {
		byteIdx = len(s)
	}
	return uint64(len(utf16.Encode([]rune(s[:byteIdx])))) * 2
}

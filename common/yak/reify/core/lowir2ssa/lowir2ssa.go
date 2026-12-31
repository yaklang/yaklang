// Package lowir2ssa converts Reify LowIR into a YakSSA program.
//
// Pure values become typed SSA values. General-purpose registers and memory
// slots become typed variables: a read uses the current value, a write
// redefines it, and no Phi is inserted. Only a LowIR call instruction produces
// an SSA Call. Intrinsics and unknown values become opaque typed values.
package lowir2ssa

import (
	"container/heap"
	"context"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"math/bits"
	"runtime/debug"
	"slices"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol/funcdefs"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssa/ssairtext"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// Result is one converted YakSSA program.
type Result struct {
	Program     *ssa.Program
	Machine     *ssamachine.Machine
	Diagnostics []core.Diagnostic
}

// Options controls conversion and LowIR normalization.
type Options struct {
	ProgramName string
	LowIRPasses []string
	// CacheKind selects the program cache. The default keeps the program in
	// memory; a producer that writes ssadb asks for ProgramCacheDBWrite.
	CacheKind ssa.ProgramCacheKind
	// Language is recorded on the program and the ir_programs row.
	Language ssaconfig.Language
	// PointerAt resolves a pointer-sized value stored at an image address. A
	// target reaches a global through a table of addresses, so a load from that
	// table has to become the address it holds; otherwise every access stays
	// symbolic and the object it names cannot be recovered.
	PointerAt func(address uint64, size uint16) (uint64, bool)
	// ReadOnlyAt reports whether an image virtual address lies inside a
	// non-writable section (such as .rodata or ARM literal pools in .text),
	// so static constant-table loads remain valid across calls.
	ReadOnlyAt func(address uint64) bool
	// StringAt resolves a constant address to a readable image string so
	// variadic format calls can infer their missing stack arguments.
	StringAt func(address uint64) (string, bool)
	// ConsumeIR clears each converted LowIR Function's Blocks and Facts in
	// place right after converting it so multi-megabyte LowIR slices can be
	// garbage-collected incrementally instead of coexisting with the full SSA.
	ConsumeIR bool
	// MachineModel records the memory effects and frame layout a C renderer
	// needs. The SSA itself stays free of machine state, so only the renderer
	// pays for it.
	MachineModel bool
	// SkipInstructionSource omits the full location index. Keep the sparse
	// origins needed to recognize paired division results.
	SkipInstructionSource bool
	// GuardCFDispatches holds the VAs of Windows Control Flow Guard / XFG
	// indirect call dispatch pointers when present.
	GuardCFDispatches []uint64
	// DisableMemoryForwarding forces every OpLoad to reload from memory rather
	// than forwarding through slot caches or entry/table shortcuts. Used for
	// differential validation against concrete byte semantics.
	DisableMemoryForwarding bool
	// DirectIDF computes iterated dominance frontiers directly over the
	// dominator tree without allocating the O(V^2) full dominance frontier map.
	// Enabled by default after PERF-07 gate verification; pass WithDirectIDF(false)
	// to roll back to full-DF construction.
	DirectIDF bool
	// LivenessPrune filters automatic register merge-PHI placement using exact
	// backward bit-level register liveness (PERF-02A). Opt-in (default false).
	LivenessPrune bool
	// SimplifyPhis eliminates provably trivial PHIs and single-seed PHI cycles
	// after backfilling (PERF-02B). Opt-in (default false).
	SimplifyPhis bool
	// NativeSelect defers provably pure OpSelect instructions in split-select
	// and lowers them directly into pure SSA __reify_select calls instead of
	// 3-block CFG diamonds + PHIs. Opt-in (default false).
	NativeSelect bool
	// IndexedMemory enables bucketed persistent interval indices and shared
	// copy-on-write memory snapshots in memory dataflow and emission (PERF-03).
	// Enabled by default after PERF-07 gate verification; pass WithIndexedMemory(false)
	// to roll back to linear interval scans.
	IndexedMemory bool
	// StageObserver, when non-nil, receives snapshots at pipeline boundaries
	// for staged differential tests. Production callers leave it nil.
	StageObserver StageObserver
}

// WithDirectIDF enables or disables direct depth-bucketed iterated dominance
// frontier computation (PERF-01), avoiding full dominance-frontier allocation.
func WithDirectIDF(enabled bool) Option {
	return func(options *Options) { options.DirectIDF = enabled }
}

// WithLivenessPrune enables or disables bit-accurate register liveness pruning
// of automatic merge-PHI placement (PERF-02A).
func WithLivenessPrune(enabled bool) Option {
	return func(options *Options) { options.LivenessPrune = enabled }
}

// WithSimplifyPhis enables or disables post-backfill trivial and single-seed
// SCC PHI elimination (PERF-02B).
func WithSimplifyPhis(enabled bool) Option {
	return func(options *Options) { options.SimplifyPhis = enabled }
}

// WithNativeSelect enables or disables pure OpSelect deferral in split-select
// and native lowering to pure ternary SSA calls.
func WithNativeSelect(enabled bool) Option {
	return func(options *Options) { options.NativeSelect = enabled }
}

// WithIndexedMemory enables or disables bucketed interval indexing and shared
// persistent snapshots for memory analysis and forwarding (PERF-03).
func WithIndexedMemory(enabled bool) Option {
	return func(options *Options) { options.IndexedMemory = enabled }
}

// WithGuardCFDispatch supplies PE Control Flow Guard / XFG dispatch pointer VAs
// so indirect calls through them lift to direct calls on the target register.
func WithGuardCFDispatch(addresses ...uint64) Option {
	return func(options *Options) {
		options.GuardCFDispatches = append(options.GuardCFDispatches, addresses...)
	}
}

// WithConsumeIR clears each function's LowIR Blocks and Facts immediately after
// converting it to SSA.
func WithConsumeIR() Option {
	return func(options *Options) { options.ConsumeIR = true }
}

// WithProgramCache selects the program cache kind. ProgramCacheDBWrite makes
// every emitted instruction reach ssadb at SaveToDatabase time.
func WithProgramCache(kind ssa.ProgramCacheKind) Option {
	return func(options *Options) { options.CacheKind = kind }
}

// WithLanguage records the program language. A lifted binary has no source
// language of its own, so the caller names the language family it models.
func WithLanguage(language ssaconfig.Language) Option {
	return func(options *Options) { options.Language = language }
}

// WithPointerReader supplies the table lookup that turns a load from a table of
// addresses into the address it holds.
func WithPointerReader(read func(address uint64, size uint16) (uint64, bool)) Option {
	return func(options *Options) { options.PointerAt = read }
}

// WithReadOnlyChecker identifies image virtual addresses inside read-only
// sections so constant-pool loads can fold even across function calls.
func WithReadOnlyChecker(check func(address uint64) bool) Option {
	return func(options *Options) { options.ReadOnlyAt = check }
}

// WithStringReader resolves image constant addresses to string literals for
// variadic format-string argument recovery.
func WithStringReader(read func(address uint64) (string, bool)) Option {
	return func(options *Options) { options.StringAt = read }
}

// Option customizes conversion.
type Option func(*Options)

// WithLowIRPasses selects registered LowIR passes, in order.
func WithLowIRPasses(names ...string) Option {
	return func(options *Options) {
		options.LowIRPasses = append([]string(nil), names...)
	}
}

// WithMachineModel records the memory effects and frame layout beside the SSA
// program. A source renderer that emits memory accesses needs it; a
// pseudocode renderer does not.
func WithMachineModel() Option {
	return func(options *Options) { options.MachineModel = true }
}

// WithSkipInstructionSource omits populating per-instruction source location
// side maps when source maps are not requested.
func WithSkipInstructionSource() Option {
	return func(options *Options) { options.SkipInstructionSource = true }
}

// WithProgramName sets the generated YakSSA program name.
func WithProgramName(name string) Option {
	return func(options *Options) {
		options.ProgramName = name
	}
}

// BatchConversion finishes a prepared LowIR batch on the consuming worker.
// Call it once. The producer relinquishes ownership of the IR at handoff.
type BatchConversion func(context.Context) (*Result, error)

// PrepareBatch normalizes an exclusively owned batch before SSA construction.
// This lets stream decoding run ahead without buffering a second SSA program.
func PrepareBatch(ctx context.Context, ir *core.LowIR, options ...Option) (BatchConversion, error) {
	part, err := PreparePart(ctx, ir, options...)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) (*Result, error) { return part.Convert(ctx, nil) }, nil
}

// PreparedPart owns normalized functions awaiting conversion. Parts of one
// batch share the converter, so a forward call can reach a later part.
type PreparedPart struct {
	ir       *core.LowIR
	settings Options
}

type nextPart func() (*PreparedPart, error)

// PreparePart normalizes one nonempty part of an exclusively owned batch.
func PreparePart(ctx context.Context, ir *core.LowIR, options ...Option) (*PreparedPart, error) {
	settings, err := conversionOptions(ctx, ir, options)
	if err != nil {
		return nil, err
	}
	names := settings.passNames()
	for i := range ir.Functions {
		fn := &ir.Functions[i]
		if err := pass.ApplyContext(ctx, fn, ir.FactsFor(*fn), names...); err != nil {
			return nil, err
		}
	}

	return &PreparedPart{ir: ir, settings: settings}, nil
}

// Convert builds one program in input order. The first part supplies the
// program options. Subsequent parts must use the same target and passes.
// A nil next or (nil, nil) ends the batch.
func (p *PreparedPart) Convert(ctx context.Context, next func() (*PreparedPart, error)) (*Result, error) {
	if p == nil || p.ir == nil {
		return nil, fmt.Errorf("lowir2ssa: uninitialized part")
	}
	return convert(ctx, p.ir, p.settings, true, next)
}

func (settings Options) passNames() []string {
	names := settings.LowIRPasses
	if len(names) == 0 {
		if settings.MachineModel {
			// The source renderer addresses locals through the frame the
			// prologue establishes, so the frame must survive the pipeline.
			names = pass.MachineNames()
		} else {
			names = pass.DefaultNames()
		}
	}
	return names
}

func conversionOptions(ctx context.Context, ir *core.LowIR, options []Option) (Options, error) {
	if ir == nil {
		return Options{}, fmt.Errorf("lowir2ssa: nil LowIR")
	}
	if len(ir.Functions) == 0 {
		return Options{}, fmt.Errorf("lowir2ssa: LowIR has no functions")
	}
	settings := Options{
		ProgramName:   "reify-lowir",
		CacheKind:     ssa.ProgramCacheMemory,
		Language:      ssaconfig.General,
		DirectIDF:     true,
		IndexedMemory: true,
	}
	for _, option := range options {
		option(&settings)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Options{}, err
	}
	return settings, nil
}

// Convert converts LowIR into a YakSSA program. It does not execute the input.
func Convert(ctx context.Context, ir *core.LowIR, options ...Option) (*Result, error) {
	settings, err := conversionOptions(ctx, ir, options)
	if err != nil {
		return nil, err
	}
	return convert(ctx, ir, settings, false, nil)
}

func convert(ctx context.Context, ir *core.LowIR, settings Options, normalized bool, next nextPart) (*Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName(settings.ProgramName), ssaconfig.WithContext(ctx))
	if err != nil {
		return nil, fmt.Errorf("lowir2ssa: invalid program config: %w", err)
	}
	program := ssa.NewProgram(cfg, settings.CacheKind, ssa.Application, &filesys.LocalFs{}, "", 0)
	if settings.Language != "" {
		program.Language = settings.Language
	}
	_, machine, diagnostics, err := convertInto(ctx, program, ir, settings, normalized, next)
	if err != nil {
		if program.Cache != nil {
			program.Cache.CloseWithoutSave()
		}
		_ = program.Close()
		return nil, err
	}
	return &Result{Program: program, Machine: machine, Diagnostics: diagnostics}, nil
}

// ConvertInto converts LowIR functions into an existing YakSSA Program and
// returns the newly created non-extern functions in LowIR order.
func ConvertInto(ctx context.Context, program *ssa.Program, ir *core.LowIR, options ...Option) ([]*ssa.Function, []core.Diagnostic, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if program == nil {
		return nil, nil, fmt.Errorf("lowir2ssa: nil program")
	}
	if ir == nil {
		return nil, nil, fmt.Errorf("lowir2ssa: nil LowIR")
	}
	if len(ir.Functions) == 0 {
		return nil, nil, fmt.Errorf("lowir2ssa: LowIR has no functions")
	}
	settings := Options{
		ProgramName:   program.GetProgramName(),
		CacheKind:     program.DatabaseKind,
		Language:      ssaconfig.General,
		DirectIDF:     true,
		IndexedMemory: true,
	}
	for _, option := range options {
		option(&settings)
	}
	converted, _, diagnostics, err := convertInto(ctx, program, ir, settings, false, nil)
	return converted, diagnostics, err
}

func convertInto(ctx context.Context, program *ssa.Program, ir *core.LowIR, settings Options, normalized bool, next nextPart) ([]*ssa.Function, *ssamachine.Machine, []core.Diagnostic, error) {
	var machine *ssamachine.Machine
	if settings.MachineModel {
		machine = ssamachine.New(ir.Target, ir.Facts())
	}
	pointer := int64(ir.Target.Bits) / 8
	if pointer <= 0 && ir.Facts().Registers.Width > 0 {
		pointer = int64(ir.Facts().Registers.Width) / 8
	}
	guardSet := make(map[uint64]bool, len(settings.GuardCFDispatches))
	for _, addr := range settings.GuardCFDispatches {
		if addr != 0 {
			guardSet[addr] = true
		}
	}
	converter := &converter{
		ctx:                        ctx,
		program:                    program,
		machine:                    machine,
		skipInstructionSource:      settings.SkipInstructionSource,
		pointer:                    pointer,
		arch:                       ir.Target.Architecture,
		byteOrder:                  ir.Target.ByteOrder,
		disableMemoryForwarding:    settings.DisableMemoryForwarding,
		directIDF:                  settings.DirectIDF,
		livenessPrune:              settings.LivenessPrune,
		simplifyPhis:               settings.SimplifyPhis,
		nativeSelect:               settings.NativeSelect,
		indexedMemory:              settings.IndexedMemory,
		facts:                      ir.Facts(),
		pointerAt:                  settings.PointerAt,
		readOnlyAt:                 settings.ReadOnlyAt,
		stringAt:                   settings.StringAt,
		guardCFDispatches:          guardSet,
		guardCFValues:              make(map[int64]bool),
		knownInternal:              make(map[string]bool, len(ir.Functions)*2),
		internalArity:              make(map[string]int, len(ir.Functions)*2),
		internalTotalArity:         make(map[string]int, len(ir.Functions)*2),
		internalWin64Vararg:        make(map[string]bool, len(ir.Functions)),
		internalClobbers:           make(map[string]uint32, len(ir.Functions)*2),
		internalWin64FloatMask:     make(map[string]uint8, len(ir.Functions)*2),
		internalSysVFloatOnly:      make(map[string]int, len(ir.Functions)*2),
		internalSysVMixedFloatMask: make(map[string]uint8, len(ir.Functions)*2),
		internalReturnsFP:          make(map[string]core.ValueType, len(ir.Functions)*2),
		internalCdeclLayout:        make(map[string][]cdeclStackParam, len(ir.Functions)*2),
		callerContiguousArgs:       make(map[string]int, len(ir.Functions)*2),
		funcNameByAddr:             make(map[uint64]string, len(ir.Functions)),
		win64StackArgs:             make(map[int64]ssa.Value),
		cdeclSPArgs:                make(map[int64]cdeclSPStore),
		types:                      make(map[core.ValueType]ssa.Type, 16),
		localTypes:                 program.DatabaseKind == ssa.ProgramCacheMemory && program.GetApplication() == program,
		signedTypes:                make(map[uint16]ssa.Type, 8),
		blocks:                     make(map[core.BlockID]*ssa.BasicBlock),
		variables:                  make(map[string]*ssa.Variable),
		memory:                     make(map[string]*ssa.Variable),
		memoryNames:                make(map[string]string),
		functions:                  make(map[string]*ssa.Function),
		flags:                      make(map[int64]flagInfo),
		loopHeaders:                make(map[core.BlockID]bool),
		loopPhis:                   make(map[core.BlockID]map[string]*ssa.Phi),
		loopPhiOrder:               make(map[core.BlockID][]loopPhiRef),
		loopPhiDone:                make(map[int64]bool),
		headerStore:                make(map[core.BlockID]map[string]bool),
		loopCarried:                make(map[core.BlockID][]string),
		mergePhis:                  make(map[core.BlockID]map[string]*ssa.Phi),
		mergePhiOrder:              make(map[core.BlockID][]string),
		blockOut:                   make(map[core.BlockID]map[string]ssa.Value),
		lowirBySSA:                 make(map[int64]core.BlockID),
		convertedBlocks:            make(map[core.BlockID]bool),
		domOutCache:                make(map[domRegKey]ssa.Value),
		undefined:                  make(map[string]ssa.Value),
		memoryReadIDs:              make(map[int64]bool),
		scalarMemReadIDs:           make(map[int64]bool),
		memoryValid:                make(map[string]bool),
		memoryBlock:                make(map[string]core.BlockID),
		memorySlotMeta:             make(map[string]memorySlotMeta),
		escapedOffsets:             make(map[int64]bool),
		frameEscapeAll:             false,
		memoryKind:                 make(map[string]memorySlotKind),
		memorySlotVal:              make(map[string]ssa.Value),
		memBlockOut:                make(map[core.BlockID]memState),
		memJoinInvalid:             make(map[core.BlockID]map[string]bool),
		memJoinOther:               make(map[core.BlockID]bool),
		memJoinFrame:               make(map[core.BlockID]bool),
		memWritten:                 make(map[string]bool),
		frameValues:                make(map[ssa.Value]bool),
		stackArgParams:             make(map[int64]ssa.Value),
		stackArgSpan:               make(map[int64]int64),
		spDerived:                  make(map[ssa.Value]bool),
		frameDerived:               make(map[ssa.Value]bool),
		fpMasks:                    make(map[int64]ssa.Value),
		fpMaskHalves:               make(map[int64]fpMaskHalf),
		blockRetLive:               make(map[core.BlockID]retLiveness),
		blockArgs:                  make(map[core.BlockID]uint32),
		blockXMMArgs:               make(map[core.BlockID]uint8),
		blockCalled:                make(map[core.BlockID]bool),
		diagnostics:                make([]core.Diagnostic, 0),
		stageObserver:              settings.StageObserver,
	}
	names := settings.passNames()
	fnAddrs := make(map[uint64]bool, len(ir.Functions))
	for _, fn := range ir.Functions {
		if fn.Address != 0 {
			fnAddrs[fn.Address] = true
		}
	}
	isPPC64LE := ir.Target.Architecture == core.ArchPPC64 && ir.Target.ByteOrder == core.LittleEndian
	frameCleanup := containsPass(names, "remove-stackframe")
	for idx, fn := range ir.Functions {
		if idx&63 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, nil, nil, err
			}
		}
		fnFacts := ir.FactsFor(fn)
		regArity, totalArity, win64Vararg, clobberMask, isLeaf := estimateFunctionArityWithOrder(fn, fnFacts, pointer, ir.Target.ByteOrder)
		win64FloatMask, sysvFloatOnly, sysvMixedFloatMask, floatMaxSlot := analyzeFunctionFloatABI(fn, fnFacts, pointer)
		if floatMaxSlot > regArity {
			regArity = floatMaxSlot
		}
		if regArity > totalArity {
			totalArity = regArity
		}
		name := functionName(fn)
		if fn.Address != 0 && name != "" {
			converter.funcNameByAddr[fn.Address] = name
			if isPPC64LE && !fnAddrs[fn.Address+8] && converter.funcNameByAddr[fn.Address+8] == "" && hasPPC64ELFv2GEP(fn) {
				converter.funcNameByAddr[fn.Address+8] = name
			}
		}
		altName := ""
		if fn.Address != 0 {
			altName = fmt.Sprintf("sub_0x%x", fn.Address)
		}
		if name != "" {
			converter.knownInternal[name] = true
		}
		if altName != "" {
			converter.knownInternal[altName] = true
		}
		if isLeaf {
			converter.internalClobbers[name] = clobberMask
			if altName != "" {
				converter.internalClobbers[altName] = clobberMask
			}
		}
		if regArity > 0 {
			converter.internalArity[name] = regArity
			if altName != "" {
				converter.internalArity[altName] = regArity
			}
		}
		if totalArity > 0 {
			converter.internalTotalArity[name] = totalArity
			if altName != "" {
				converter.internalTotalArity[altName] = totalArity
			}
		}
		if win64Vararg {
			converter.internalWin64Vararg[name] = true
			if altName != "" {
				converter.internalWin64Vararg[altName] = true
			}
		}
		if win64FloatMask != 0 {
			converter.internalWin64FloatMask[name] = win64FloatMask
			if altName != "" {
				converter.internalWin64FloatMask[altName] = win64FloatMask
			}
		}
		if sysvFloatOnly > 0 {
			converter.internalSysVFloatOnly[name] = sysvFloatOnly
			if altName != "" {
				converter.internalSysVFloatOnly[altName] = sysvFloatOnly
			}
		}
		if sysvMixedFloatMask != 0 {
			converter.internalSysVMixedFloatMask[name] = sysvMixedFloatMask
			if altName != "" {
				converter.internalSysVMixedFloatMask[altName] = sysvMixedFloatMask
			}
		}
		if fpRet, ok := analyzeFunctionReturnsFP(fn, fnFacts); ok {
			converter.internalReturnsFP[name] = fpRet
			if altName != "" {
				converter.internalReturnsFP[altName] = fpRet
			}
		}
		if fnFacts.Registers.StackArguments && pointer == 4 {
			if layout := analyzeCdeclStackLayout(fn, fnFacts); len(layout) > 0 {
				converter.internalCdeclLayout[name] = layout
				if altName != "" {
					converter.internalCdeclLayout[altName] = layout
				}
			}
		}
	}
	analyzeCallerContiguousArgs(ir.Functions, ir.Facts(), pointer, converter.funcNameByAddr, converter.internalClobbers, converter.callerContiguousArgs)
	propagateInterproceduralArity(ir, pointer, converter.funcNameByAddr, converter.callerContiguousArgs, converter.internalArity, converter.internalTotalArity)
	converted := make([]*ssa.Function, 0, len(ir.Functions))
	convertedNames := make([]string, 0, len(ir.Functions))
	for {
		for index := range ir.Functions {
			if err := ctx.Err(); err != nil {
				return nil, nil, nil, err
			}
			function := ir.Functions[index]
			if machine != nil {
				machine.Functions = append(machine.Functions, ssamachine.Function{Name: functionName(function), Address: function.Address})
			}
			facts := ir.FactsFor(function)
			if len(function.Exceptions) > 0 {
				function = converter.lowerExceptions(function)
			}
			if !normalized {
				if converter.stageObserver != nil {
					converter.emitStageSnapshot(StageInitialLowIR, "", function)
					for _, passName := range names {
						if settings.NativeSelect && passName == "split-select" {
							_ = pass.SplitSelectWithOptions(&function, pass.SplitSelectOptions{DeferPureSelect: true})
						} else if err := pass.ApplyContext(ctx, &function, facts, passName); err != nil {
							return nil, nil, nil, err
						}
						converter.emitStageSnapshot(StageAfterPass, passName, function)
					}
				} else if settings.NativeSelect {
					for _, passName := range names {
						if passName == "split-select" {
							_ = pass.SplitSelectWithOptions(&function, pass.SplitSelectOptions{DeferPureSelect: true})
							continue
						}
						if err := pass.ApplyContext(ctx, &function, facts, passName); err != nil {
							return nil, nil, nil, err
						}
					}
				} else {
					if err := pass.ApplyContext(ctx, &function, facts, names...); err != nil {
						return nil, nil, nil, err
					}
				}
			}
			converter.facts = facts
			function.FrameCleanup = frameCleanup
			function.FrameKept = !frameCleanup
			if err := convertFunctionSafely(converter, function); err != nil {
				return nil, nil, nil, err
			}
			if converter.function != nil {
				converted = append(converted, converter.function)
				fnName := functionName(function)
				convertedNames = append(convertedNames, fnName)
				if n := len(converter.function.Params); n > converter.internalTotalArity[fnName] {
					converter.internalTotalArity[fnName] = n
					if function.Address != 0 {
						converter.internalTotalArity[fmt.Sprintf("sub_0x%x", function.Address)] = n
					}
				}
			}
			if settings.ConsumeIR {
				ir.Functions[index].Blocks = nil
				ir.Functions[index].Facts = nil
			}
		}
		if next == nil {
			break
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, nil, err
		}
		part, err := next()
		if err != nil {
			return nil, nil, nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, nil, err
		}
		if part == nil {
			break
		}
		if part.ir == nil || part.ir.Target != ir.Target || !slices.Equal(names, part.settings.passNames()) {
			return nil, nil, nil, fmt.Errorf("lowir2ssa: incompatible batch part")
		}
		ir = part.ir
	}
	relinkCallees(ctx, program, converted, convertedNames)
	if err := ctx.Err(); err != nil {
		return nil, nil, nil, err
	}
	return converted, machine, converter.diagnostics, nil
}

// relinkCallees points a pointer-returning call at the converted body with the
// same source name. A call converted before its callee resolves to an extern
// stub; the later body receives a suffixed name, so the call would otherwise
// keep an empty return value. Scalar callees stay on the extern stub: linking
// them changes no recovered layout and can add frame noise. The relink is local
// to the converted program and does not need a full call-graph pass.
func explicitReturns(function *ssa.Function) []ssa.Value {
	if function == nil || function.ExitBlock <= 0 {
		return nil
	}
	block, ok := function.GetBasicBlockByID(function.ExitBlock)
	if !ok || block == nil || len(block.Insts) == 0 {
		return nil
	}
	instruction, ok := function.GetInstructionById(block.Insts[len(block.Insts)-1])
	if !ok || instruction == nil {
		return nil
	}
	ret, ok := ssa.ToReturn(instruction)
	if !ok || ret == nil {
		return nil
	}
	values := make([]ssa.Value, 0, len(ret.Results))
	for _, id := range ret.Results {
		if value, ok := function.GetValueById(id); ok && value != nil {
			values = append(values, value)
		}
	}
	return values
}

func returnsPointer(function *ssa.Function) bool {
	if function == nil {
		return false
	}
	for _, value := range explicitReturns(function) {
		if value == nil || value.GetType() == nil {
			continue
		}
		if strings.Contains(value.GetType().String(), "ptr") {
			return true
		}
	}
	return false
}

func writesPointer(program *ssa.Program, function *ssa.Function) bool {
	if program == nil || function == nil || program.MemFacts() == nil {
		return false
	}
	sites := make(map[int64]bool)
	for _, blockID := range function.Blocks {
		block, ok := function.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for _, instructionID := range block.Insts {
			sites[instructionID] = true
		}
	}
	// Walk the function bucket in place. Copying it (OpsByFunc) allocates one
	// row per operation and turned a whole-image conversion into gigabytes of
	// garbage; the predicate can stop at the first pointer store.
	found := false
	program.MemFacts().ForEachOpByFunc(function.GetId(), func(op *ssadb.IrMemOp) bool {
		if op == nil || !sites[op.SiteID] || ssadb.MemOpKind(op.OpKind) != ssadb.MemOpStore || op.AuxValueID <= 0 {
			return true
		}
		value, ok := function.GetValueById(op.AuxValueID)
		if !ok || value == nil || value.GetType() == nil {
			return true
		}
		if strings.Contains(value.GetType().String(), "ptr") {
			found = true
			return false
		}
		return true
	})
	return found
}

// hasPPC64ELFv2GEP reports whether a PPC64LE function starts with the ELFv2
// global entry point prologue (`addis r2, r12, hi; addi r2, r2, lo`), so calls
// targeting the local entry point at fn.Address+8 alias to this function.
func hasPPC64ELFv2GEP(fn core.Function) bool {
	if fn.Address == 0 || len(fn.Blocks) == 0 {
		return false
	}
	var wroteR2FromR12, wroteR2FromR2 bool
	var readR12At0, readR2At4 bool
	for _, blk := range fn.Blocks {
		for _, ins := range blk.Instructions {
			if ins.Address != fn.Address && ins.Address != fn.Address+4 {
				continue
			}
			if ins.Address == fn.Address {
				if ins.Kind == core.OpReadRegister && len(ins.Operands) > 0 && ins.Operands[0].Name == "r12" {
					readR12At0 = true
				}
				if ins.Kind == core.OpWriteRegister && len(ins.Operands) > 0 && ins.Operands[0].Name == "r2" && readR12At0 {
					wroteR2FromR12 = true
				}
			} else if ins.Address == fn.Address+4 {
				if ins.Kind == core.OpReadRegister && len(ins.Operands) > 0 && ins.Operands[0].Name == "r2" {
					readR2At4 = true
				}
				if ins.Kind == core.OpWriteRegister && len(ins.Operands) > 0 && ins.Operands[0].Name == "r2" && readR2At4 {
					wroteR2FromR2 = true
				}
			}
		}
	}
	return wroteR2FromR12 && wroteR2FromR2
}

func returnsVoid(function *ssa.Function) bool {
	if function == nil {
		return true
	}
	values := explicitReturns(function)
	if len(values) == 0 {
		return true
	}
	for _, value := range values {
		if value == nil {
			continue
		}
		if _, ok := ssa.ToUndefined(value); !ok {
			return false
		}
	}
	return true
}

func relinkCallees(ctx context.Context, program *ssa.Program, functions []*ssa.Function, names []string) {
	bodies := make(map[string]*ssa.Function, len(functions))
	for index, function := range functions {
		if index < len(names) && names[index] != "" {
			bodies[names[index]] = function
		}
	}
	// A hot callee is examined once: every predicate either walks the body or
	// queries the fact store.
	pointerCache := make(map[int64]bool)
	writesCache := make(map[int64]bool)
	voidCache := make(map[int64]bool)
	memo := func(cache map[int64]bool, body *ssa.Function, compute func(*ssa.Function) bool) bool {
		id := body.GetId()
		if value, ok := cache[id]; ok {
			return value
		}
		value := compute(body)
		cache[id] = value
		return value
	}
	for idx, function := range functions {
		if idx&63 == 0 && ctx != nil && ctx.Err() != nil {
			return
		}
		for _, blockID := range function.Blocks {
			block, ok := function.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, instructionID := range block.Insts {
				instruction, ok := function.GetInstructionById(instructionID)
				if !ok || instruction == nil {
					continue
				}
				call, ok := ssa.ToCall(instruction)
				if !ok || call == nil {
					continue
				}
				target, ok := function.GetValueById(call.Method)
				if !ok || target == nil {
					continue
				}
				if body := bodies[target.GetName()]; body != nil && body != target {
					if memo(pointerCache, body, returnsPointer) ||
						memo(writesCache, body, func(body *ssa.Function) bool { return writesPointer(program, body) }) ||
						(memo(voidCache, body, returnsVoid) && len(body.Params) > 0) {
						call.Method = body.GetId()
					}
				}
			}
		}
	}
}

// convertFunctionSafely turns a conversion panic into an error that names the
// function. A malformed instruction stream must not abort the process, and the
// caller can report the diagnostic with the rest of the run. The recovered value
// and the stack go to the log, because a panic here is a defect in the converter
// and the message alone does not say where it started.
func convertFunctionSafely(converter *converter, function core.Function) (err error) {
	defer func() {
		recovered := recover()
		if recovered == nil {
			return
		}
		log.Errorf("lowir2ssa: function %s at 0x%x panicked: %v\n%s",
			functionName(function), function.Address, recovered, debug.Stack())
		err = fmt.Errorf("lowir2ssa: function %s at 0x%x: %v", functionName(function), function.Address, recovered)
	}()
	return converter.convertFunction(function)
}

// Text renders the converted program with YakSSA's disassembler. Extern call
// targets and conversion scaffolding are omitted.
func Text(program *ssa.Program) string {
	if program == nil {
		return ""
	}
	return ssairtext.FormatProgram(program)
}

// loopPhiRef keeps a header phi together with the key the loop carries, so
// filling its edge does not depend on the phi name.
type loopPhiRef struct {
	key string
	phi *ssa.Phi
}

// Canonical names belong to one function's calling convention.
// Resolve aliases once per function, including any local ABI override.
type abiRegisters struct {
	stack, frame, link string
	args               []string
}

func (c *converter) resolveABIRegisters() {
	f := c.facts.Frame
	c.abi.stack = c.registerView(f.StackPointer, 0).canonical
	c.abi.frame = c.registerView(f.FramePointer, 0).canonical
	c.abi.link = c.registerView(f.ReturnAddress, 0).canonical
	c.abi.args = c.abi.args[:0]
	for _, name := range c.argumentRegisters() {
		c.abi.args = append(c.abi.args, c.registerView(name, 0).canonical)
	}
	c.argRegBit = nil
	c.initArgumentRegisterBits()
}

// initArgumentRegisterBits maps canonical argument registers to the bitmask
// slots used by the current function state. Registers beyond 32 are omitted.
func (c *converter) initArgumentRegisterBits() {
	if c.argRegBit != nil || len(c.facts.Registers.Arguments) == 0 {
		return
	}
	c.argRegBit = make(map[string]uint32, len(c.facts.Registers.Arguments)*2)
	for i, arg := range c.facts.Registers.Arguments {
		if i >= 32 {
			break
		}
		bit := uint32(1) << uint(i)
		canon := c.registerView(arg, 0).canonical
		if canon != "" {
			c.argRegBit[canon] |= bit
		}
	}
}

type fpMaskHalf struct {
	cond    ssa.Value
	val     ssa.Value
	negated bool
}

type retLiveness struct {
	xmm0IsFloat bool
	xmm0Unread  bool
	raxUnread   bool
	lastIsFP    bool
	fpReg       string
}

type denseBlockState struct {
	ssaBlock  *ssa.BasicBlock
	retLive   retLiveness
	args      uint32
	xmmArgs   uint8
	converted bool
	called    bool
}

type converter struct {
	abi            abiRegisters
	ctx            context.Context
	program        *ssa.Program
	diagnostics    []core.Diagnostic
	function       *ssa.Function
	builder        *ssa.FunctionBuilder
	entry          *ssa.BasicBlock
	blocks         map[core.BlockID]*ssa.BasicBlock
	blockSlots     []denseBlockState
	blockOrder     []core.BlockID
	values         valueIndex[ssa.Value]
	defs           valueIndex[*core.Instruction]
	valueKeyMemo   map[valueKeyCacheKey]string
	variables      map[string]*ssa.Variable
	memory         map[string]*ssa.Variable
	memoryNames    map[string]string
	memoryIndex    int
	functions      map[string]*ssa.Function
	funcNameByAddr map[uint64]string
	flags          map[int64]flagInfo
	arguments      uint32
	argRegBit      map[string]uint32
	localArgs      int
	inputArgs      []argumentState
	loopHeaders    map[core.BlockID]bool
	loopPhis       map[core.BlockID]map[string]*ssa.Phi
	// loopPhiOrder lists the phis of a header in creation order, which decides
	// their identifiers and the printed text.
	loopPhiOrder map[core.BlockID][]loopPhiRef
	loopPhiDone  map[int64]bool
	headerStore  map[core.BlockID]map[string]bool
	// loopCarried lists the memory keys a header carries, in the order the loop
	// body first touches them.
	loopCarried map[core.BlockID][]string
	// A loop phi initially has just its entry value. Only look through
	// that value for a frame register which the loop never writes.
	loopFrameWrites map[core.BlockID]map[string]bool
	// mergePhis holds the join phis of a block keyed by the register key, and
	// blockOut holds the value a block leaves in each register. mergePhiOrder
	// keeps the creation order of those phis.
	mergePhis     map[core.BlockID]map[string]*ssa.Phi
	mergePhiOrder map[core.BlockID][]string
	blockOut      map[core.BlockID]map[string]ssa.Value
	lowirBySSA    map[int64]core.BlockID
	// sourceByAddress resolves an instruction a pass rewrote or duplicated.
	// The rewrite keeps the address but may drop the ID, size or bytes.
	sourceByAddress       map[uint64]core.InstructionLocation
	skipInstructionSource bool
	convertedBlocks       map[core.BlockID]bool
	domOutCache           map[domRegKey]ssa.Value
	idom                  map[core.BlockID]core.BlockID
	domIn                 map[core.BlockID]int32
	domOut                map[core.BlockID]int32
	predsOf               map[core.BlockID][]core.BlockID
	frontier              map[core.BlockID][]core.BlockID
	directIDF             bool
	idf                   *idfTree
	livenessPrune         bool
	simplifyPhis          bool
	nativeSelect          bool
	regLive               *regLiveness
	lastPhiOptStats       PhiSimplifyStats
	current               core.BlockID
	localTypes            bool
	types                 map[core.ValueType]ssa.Type
	integerTypes          [65]ssa.Type
	signedTypes           map[uint16]ssa.Type
	undefined             map[string]ssa.Value
	memoryReadIDs         map[int64]bool
	scalarMemReadIDs      map[int64]bool
	facts                 core.ArchFacts
	// memoryValid records whether a memory variable still holds the value its
	// last store wrote. A store through a different address expression that may
	// alias it clears the flag, so a later load keeps the reload.
	memoryValid map[string]bool
	// memoryBlock records the block of the latest non-indexed store. A load
	// may only reuse it when that block dominates the load.
	memoryBlock    map[string]core.BlockID
	memorySlotMeta map[string]memorySlotMeta
	escapedOffsets map[int64]bool
	frameEscapeAll bool
	memoryKind     map[string]memorySlotKind
	// memoryCurrent holds the value of a slot whose last store stored a memory
	// read. A read is an undefined value, and YakSSA deletes it when the slot's
	// variable is overwritten, so the slot value lives here instead.
	memoryCurrent              map[string]ssa.Value
	memorySlotVal              map[string]ssa.Value
	memorySlotWidth            map[string]int64
	memorySlotInterval         map[string]slotInterval
	fixedFrameMemo             map[core.ValueID]bool
	constCoreMemo              map[core.ValueID]bool
	staticFrameMemo            map[core.ValueID]staticFrameResult
	frameOffMemo               map[int64]frameOffMemoEntry
	derivedMemMemo             map[int64]bool
	flagJoinInvalid            map[core.BlockID]bool
	joinFlagConds              []string
	entryParamOfReg            map[string]int64
	loopMemBackOut             map[core.BlockID]map[string]ssa.Value
	ownedSSAValues             map[int64]bool
	validFrame                 map[string]struct{}
	validConst                 map[string]struct{}
	validOther                 map[string]struct{}
	domChildRem                map[core.BlockID]int
	memBaseSnap                *memState
	memBlockOut                map[core.BlockID]memState
	indexedMemory              bool
	curMemSnap                 memSnapV2
	memBlockOutV2              map[core.BlockID]memSnapV2
	memStats                   memPerfStats
	memJoinInvalid             map[core.BlockID]map[string]bool
	memJoinOther               map[core.BlockID]bool
	memJoinFrame               map[core.BlockID]bool
	memWritten                 map[string]bool
	frameAddressEscapes        bool
	spRedefined                bool
	arch                       core.Architecture
	byteOrder                  core.ByteOrder
	disableMemoryForwarding    bool
	memDF                      *memoryDataflow
	staticFrameValOff          map[core.ValueID]int64
	staticSPInOff              map[core.BlockID]int64
	currentStaticSPOff         int64
	currentStaticSPOK          bool
	blockStackArgs             map[int64]ssa.Value
	spRelVals                  map[core.ValueID]int64
	blockSPDelta               int64
	blockSPKnown               bool
	memStoreValBySource        map[memSourceID]ssa.Value
	currentInstIdx             int
	currentLowIRBlock          *core.Block
	guardCFDispatches          map[uint64]bool
	guardCFValues              map[int64]bool
	knownInternal              map[string]bool
	internalArity              map[string]int
	internalTotalArity         map[string]int
	internalWin64Vararg        map[string]bool
	internalClobbers           map[string]uint32
	internalWin64FloatMask     map[string]uint8
	internalSysVFloatOnly      map[string]int
	internalSysVMixedFloatMask map[string]uint8
	internalReturnsFP          map[string]core.ValueType
	internalCdeclLayout        map[string][]cdeclStackParam
	callerContiguousArgs       map[string]int
	xmmArguments               uint8
	blockXMMArgs               map[core.BlockID]uint8
	calledInPath               bool
	callHadPrior               bool
	blockCalled                map[core.BlockID]bool
	win64StackArgs             map[int64]ssa.Value
	cdeclSPArgs                map[int64]cdeclSPStore
	dynamicStackVals           map[int64]bool
	// stackStores collects the values a cdecl caller stores for its arguments.
	stackStores []ssa.Value
	// frameParam is the entry stack pointer. A positive frame offset is a
	// cdecl argument; the load becomes a parameter of the recovered function.
	frameParam ssa.Value
	// stackArgParams maps a positive frame offset to its argument parameter.
	stackArgParams map[int64]ssa.Value
	stackArgSpan   map[int64]int64
	// stackParamStart is the first parameter created for a stack argument.
	stackParamStart int
	// frameValues marks the values read from a frame register, which a prologue
	// saves but never passes as an argument.
	frameValues map[ssa.Value]bool
	// pointerAt resolves the pointer stored at an image address.
	pointerAt func(address uint64, size uint16) (uint64, bool)
	// stringAt resolves image constant addresses to string literals.
	stringAt func(address uint64) (string, bool)
	// readOnlyAt reports whether an image address is inside a non-writable section.
	readOnlyAt func(address uint64) bool
	// spDerived marks the values computed from the stack pointer. A cdecl
	// argument area is the only thing a caller stores through that chain.
	spDerived map[ssa.Value]bool
	// frameDerived marks the values computed from the frame pointer. A local
	// variable slot is addressed through either pointer, and both are inside the
	// current frame.
	frameDerived map[ssa.Value]bool
	// sourceFunction is the LowIR function being converted. A few entry values are
	// derived from its address.
	sourceFunction core.Function
	// machine is the side table a C renderer reads. It is nil unless the
	// conversion was asked for it.
	machine             *ssamachine.Machine
	anchor              ssa.Value
	effectSeq           int
	pointer             int64
	fpMasks             map[int64]ssa.Value
	fpMaskHalves        map[int64]fpMaskHalf
	blockRetLive        map[core.BlockID]retLiveness
	blockArgs           map[core.BlockID]uint32
	retLive             retLiveness
	hasFPArg0           bool
	hasFPArg0Reg        string
	hasVecOps           bool
	branchExitSeq       int
	cfg                 *functionCFG
	loops               *loopTopology
	explicitPhis        []pendingExplicitPhi
	explicitPhiByResult map[core.ValueID]*ssa.Phi
	stageObserver       StageObserver
}

type pendingExplicitPhi struct {
	blockID     core.BlockID
	block       *ssa.BasicBlock
	instruction core.Instruction
	phi         *ssa.Phi
}

func (c *converter) convertFunction(function core.Function) error {
	name := functionName(function)
	if len(function.Blocks) == 0 {
		return fmt.Errorf("lowir2ssa: function %s at 0x%x has no basic blocks", name, function.Address)
	}
	c.sourceFunction = function
	cfg := buildFunctionCFG(c.ctx, function)
	view := cfg.View
	ssaFunction := c.program.NewFunction(name)
	metadata := ""
	if function.Boundary != "" {
		metadata = "boundary: " + string(function.Boundary)
	}
	if function.FrameRemoved || function.FrameCleanup {
		if metadata != "" {
			metadata += ";"
		}
		metadata += "frame-cleanup"
	}
	if function.FrameKept {
		if metadata != "" {
			metadata += ";"
		}
		metadata += "frame-kept"
	}
	if metadata != "" {
		ssaFunction.SetVerboseName(metadata)
	}
	builder := ssaFunction.GetOrCreateBuilder()
	if builder == nil {
		return fmt.Errorf("lowir2ssa: cannot create builder for %s", name)
	}
	c.function = ssaFunction
	c.builder = builder
	c.entry = builder.CurrentBlock
	c.resetFunctionState()
	c.cfg = cfg
	for _, diag := range cfg.Diagnostics {
		c.addDiagnostic(diag.Code, diag.Message)
	}
	c.hasVecOps = functionHasVecOps(function)
	c.resolveABIRegisters()

	var maxBlockID core.BlockID
	for i := range view.Blocks {
		if view.Blocks[i].ID > maxBlockID {
			maxBlockID = view.Blocks[i].ID
		}
	}
	if maxBlockID > 0 && int(maxBlockID) <= len(view.Blocks)*4+64 && maxBlockID < 1_000_000 {
		n := int(maxBlockID) + 1
		if cap(c.blockSlots) >= n && cap(c.blockSlots) <= n*4+4096 {
			c.blockSlots = c.blockSlots[:n]
			clear(c.blockSlots)
		} else {
			c.blockSlots = make([]denseBlockState, n)
		}
	} else {
		c.blockSlots = nil
	}
	for index, block := range view.Blocks {
		if index&255 == 0 && c.ctx != nil {
			if err := c.ctx.Err(); err != nil {
				return err
			}
		}
		var ssaBlock *ssa.BasicBlock
		if index == 0 {
			ssaBlock = c.entry
		} else {
			ssaBlock = ssaFunction.NewBasicBlock(fmt.Sprintf("b%d", block.ID))
		}
		if ssaBlock == nil {
			return fmt.Errorf("lowir2ssa: cannot create block b%d", block.ID)
		}
		c.blocks[block.ID] = ssaBlock
		if block.ID > 0 && int(block.ID) < len(c.blockSlots) {
			c.blockSlots[block.ID].ssaBlock = ssaBlock
		}
		c.blockOrder = append(c.blockOrder, block.ID)
	}
	// The block ids are stable only after every block exists, so the reverse map is
	// built here rather than inside the creation loop.
	for _, block := range view.Blocks {
		if ssaBlock, ok := c.getBlock(block.ID); ok {
			c.lowirBySSA[ssaBlock.GetId()] = block.ID
		}
	}
	c.indexDefinitions(view.Blocks)
	c.initArgumentRegisterBits()
	if c.machine != nil && !c.skipInstructionSource {
		c.sourceByAddress = make(map[uint64]core.InstructionLocation, len(function.Blocks)*4)
		for idx, block := range function.Blocks {
			if idx&255 == 0 && c.ctx != nil {
				if err := c.ctx.Err(); err != nil {
					return err
				}
			}
			for _, instruction := range block.Instructions {
				if instruction.ID == 0 || instruction.Size == 0 || len(instruction.Bytes) == 0 {
					continue
				}
				if _, ok := c.sourceByAddress[instruction.Address]; !ok {
					c.sourceByAddress[instruction.Address] = core.LocationOf(instruction)
				}
			}
		}
	}
	c.predsOf = cfg.Preds
	c.idom = dominators(c.ctx, cfg.Entry, cfg.Preds, cfg.Succs)
	c.domIn, c.domOut = buildBlockEuler(c.idom, cfg.Entry)
	c.loops = analyzeLoops(c.ctx, cfg, c.idom)
	c.markLoopHeaders(view)
	c.collectLoopCarried(view)
	if c.ctx != nil {
		if err := c.ctx.Err(); err != nil {
			return err
		}
	}
	c.bindParameters()
	c.planMergePhis(view)
	c.planExplicitPhis(view)
	if c.ctx != nil {
		if err := c.ctx.Err(); err != nil {
			return err
		}
	}
	c.planMemoryJoins(view)
	if c.ctx != nil {
		if err := c.ctx.Err(); err != nil {
			return err
		}
	}
	inputs := c.argumentInputs(function)
	for blockIdx := range view.Blocks {
		if blockIdx&63 == 0 && c.ctx != nil {
			if err := c.ctx.Err(); err != nil {
				return err
			}
		}
		block := &view.Blocks[blockIdx]
		c.enterArgumentState(block.ID, inputs)
		if err := c.convertBlock(block); err != nil {
			return err
		}
		c.markConverted(block.ID)
	}
	if err := c.cfg.verifyActualPreds(c.blocks, c.lowirBySSA); err != nil {
		c.addDiagnostic("lowir2ssa-cfg-mismatch", fmt.Sprintf("function %s: %v", name, err))
	}
	if c.stageObserver != nil {
		c.emitStageSnapshot(StageBeforeBackfill, "", view)
	}
	c.finalizeLoopPhis()
	c.fillMergePhis()
	if err := c.fillExplicitPhis(); err != nil {
		return err
	}
	if c.simplifyPhis {
		c.lastPhiOptStats = c.simplifyFunctionPhis(ssaFunction)
	}
	if c.stageObserver != nil {
		c.emitStageSnapshot(StageAfterBackfill, "", view)
	}
	if err := c.ctx.Err(); err != nil {
		return err
	}
	c.sortStackParams()
	ssaFunction.Finish()
	if c.machine != nil {
		pointer := c.pointer
		if pointer <= 0 {
			pointer = 8
		}
		c.machine.Frames[ssaFunction] = ssamachine.AnalyzeFrame(function, c.facts, pointer)
	}
	if c.stageObserver != nil {
		c.emitStageSnapshot(StageAfterFinish, "", view)
	}
	return nil
}

// Passes have finished editing the blocks. Borrow their instructions
// read-only until resetFunctionState clears the index for the next function.
func (c *converter) indexDefinitions(blocks []core.Block) {
	size := 1
	for i := range blocks {
		size += len(blocks[i].Instructions)
	}
	c.defs.reserve(size)
	c.values.reserve(size)
	for _, block := range blocks {
		for i := range block.Instructions {
			instruction := &block.Instructions[i]
			for _, result := range instruction.Results {
				c.defs.set(result.ID, instruction)
			}
		}
	}
}

type domRegKey struct {
	block core.BlockID
	key   string
}

const maxRetainedConverterMap = 4096

func resetMap[K comparable, V any](m map[K]V) map[K]V {
	if m == nil || len(m) > maxRetainedConverterMap {
		return make(map[K]V)
	}
	clear(m)
	return m
}

func (c *converter) resetFunctionState() {
	c.blocks = resetMap(c.blocks)
	c.blockSlots = c.blockSlots[:0]
	c.blockOrder = c.blockOrder[:0]
	clear(c.memoryReadIDs)
	clear(c.scalarMemReadIDs)
	if len(c.valueKeyMemo) > 4096 {
		c.valueKeyMemo = make(map[valueKeyCacheKey]string, 512)
	} else {
		clear(c.valueKeyMemo)
	}
	c.values.reset()
	c.defs.reset()
	clear(c.valueKeyMemo)
	c.variables = resetMap(c.variables)
	c.memory = resetMap(c.memory)
	c.memoryNames = resetMap(c.memoryNames)
	c.memoryIndex = 0
	c.functions = resetMap(c.functions)
	c.flags = resetMap(c.flags)
	c.arguments = 0
	c.xmmArguments = 0
	c.localArgs = 0
	c.inputArgs = nil
	c.calledInPath = false
	c.loopHeaders = resetMap(c.loopHeaders)
	c.loopPhis = resetMap(c.loopPhis)
	c.loopPhiOrder = resetMap(c.loopPhiOrder)
	c.loopPhiDone = resetMap(c.loopPhiDone)
	c.headerStore = resetMap(c.headerStore)
	c.loopCarried = resetMap(c.loopCarried)
	c.loopFrameWrites = resetMap(c.loopFrameWrites)
	c.mergePhis = resetMap(c.mergePhis)
	c.mergePhiOrder = resetMap(c.mergePhiOrder)
	c.blockOut = resetMap(c.blockOut)
	c.lowirBySSA = resetMap(c.lowirBySSA)
	c.convertedBlocks = resetMap(c.convertedBlocks)
	c.domOutCache = resetMap(c.domOutCache)
	c.domIn = nil
	c.domOut = nil
	c.undefined = resetMap(c.undefined)
	c.memoryValid = resetMap(c.memoryValid)
	c.memoryBlock = resetMap(c.memoryBlock)
	c.memorySlotMeta = resetMap(c.memorySlotMeta)
	c.escapedOffsets = resetMap(c.escapedOffsets)
	c.frameEscapeAll = false
	c.memoryKind = resetMap(c.memoryKind)
	c.memoryCurrent = resetMap(c.memoryCurrent)
	c.memorySlotVal = resetMap(c.memorySlotVal)
	c.memorySlotWidth = resetMap(c.memorySlotWidth)
	c.memorySlotInterval = resetMap(c.memorySlotInterval)
	c.fixedFrameMemo = resetMap(c.fixedFrameMemo)
	c.constCoreMemo = resetMap(c.constCoreMemo)
	c.staticFrameMemo = resetMap(c.staticFrameMemo)
	c.frameOffMemo = resetMap(c.frameOffMemo)
	c.derivedMemMemo = resetMap(c.derivedMemMemo)
	c.flagJoinInvalid = resetMap(c.flagJoinInvalid)
	c.joinFlagConds = c.joinFlagConds[:0]
	c.entryParamOfReg = resetMap(c.entryParamOfReg)
	c.loopMemBackOut = resetMap(c.loopMemBackOut)
	c.ownedSSAValues = resetMap(c.ownedSSAValues)
	c.validFrame = resetMap(c.validFrame)
	c.validConst = resetMap(c.validConst)
	c.validOther = resetMap(c.validOther)
	c.domChildRem = resetMap(c.domChildRem)
	c.memBaseSnap = nil
	c.memBlockOut = resetMap(c.memBlockOut)
	c.curMemSnap = memSnapV2{}
	c.memBlockOutV2 = resetMap(c.memBlockOutV2)
	c.memStats = memPerfStats{}
	c.memJoinInvalid = resetMap(c.memJoinInvalid)
	c.memJoinOther = resetMap(c.memJoinOther)
	c.memJoinFrame = resetMap(c.memJoinFrame)
	c.memWritten = resetMap(c.memWritten)
	c.frameAddressEscapes = false
	c.spRedefined = false
	c.memDF = nil
	c.staticFrameValOff = resetMap(c.staticFrameValOff)
	c.staticSPInOff = resetMap(c.staticSPInOff)
	c.currentStaticSPOff = 0
	c.currentStaticSPOK = false
	c.blockStackArgs = resetMap(c.blockStackArgs)
	c.spRelVals = resetMap(c.spRelVals)
	c.blockSPDelta = 0
	c.blockSPKnown = false
	c.memStoreValBySource = resetMap(c.memStoreValBySource)
	c.currentInstIdx = 0
	c.guardCFValues = resetMap(c.guardCFValues)
	c.win64StackArgs = resetMap(c.win64StackArgs)
	c.cdeclSPArgs = resetMap(c.cdeclSPArgs)
	c.frontier = resetMap(c.frontier)
	c.idf = nil
	c.regLive = nil
	c.stackStores = c.stackStores[:0]
	c.frameValues = resetMap(c.frameValues)
	c.stackArgParams = resetMap(c.stackArgParams)
	c.stackArgSpan = resetMap(c.stackArgSpan)
	c.frameParam = nil
	c.stackParamStart = 0
	c.spDerived = resetMap(c.spDerived)
	c.frameDerived = resetMap(c.frameDerived)
	c.dynamicStackVals = resetMap(c.dynamicStackVals)
	c.fpMasks = resetMap(c.fpMasks)
	c.fpMaskHalves = resetMap(c.fpMaskHalves)
	c.blockRetLive = resetMap(c.blockRetLive)
	c.blockArgs = resetMap(c.blockArgs)
	c.blockXMMArgs = resetMap(c.blockXMMArgs)
	c.blockCalled = resetMap(c.blockCalled)
	c.calledInPath = false
	c.retLive = retLiveness{}
	c.hasFPArg0 = false
	c.hasFPArg0Reg = ""
	c.hasVecOps = false
	c.branchExitSeq = 0
	c.cfg = nil
	c.loops = nil
	c.explicitPhis = c.explicitPhis[:0]
	c.explicitPhiByResult = resetMap(c.explicitPhiByResult)
	c.anchor = nil
	c.effectSeq = 0
}

func (c *converter) markLoopHeaders(function core.Function) {
	if c.loops != nil {
		for header := range c.loops.NaturalLoops {
			c.loopHeaders[header] = true
		}
		return
	}
	order := make(map[core.BlockID]int, len(function.Blocks))
	for index, block := range function.Blocks {
		order[block.ID] = index
	}
	for index, block := range function.Blocks {
		if index&255 == 0 && c.ctx != nil && c.ctx.Err() != nil {
			return
		}
		for _, instruction := range block.Instructions {
			if instruction.Kind != core.OpJump && instruction.Kind != core.OpBranch && instruction.Kind != core.OpSwitch {
				continue
			}
			for _, target := range instruction.Targets {
				if position, ok := order[target]; ok && position <= index {
					c.loopHeaders[target] = true
				}
			}
		}
	}
}

func (c *converter) collectLoopCarried(function core.Function) {
	if len(c.loopHeaders) == 0 {
		return
	}
	if c.loops != nil && len(c.loops.NaturalLoops) > 0 {
		blockByID := make(map[core.BlockID]*core.Block, len(function.Blocks))
		for i := range function.Blocks {
			blockByID[function.Blocks[i].ID] = &function.Blocks[i]
		}
		for _, blk := range function.Blocks {
			nl, ok := c.loops.NaturalLoops[blk.ID]
			if !ok || nl == nil {
				continue
			}
			var order []string
			seen := make(map[string]bool)
			loaded := make(map[string]bool)
			stored := make(map[string]bool)
			written := make(map[string]bool)
			c.loopFrameWrites[blk.ID] = written
			for _, memberID := range nl.BodyOrder {
				if c.ctx != nil && c.ctx.Err() != nil {
					return
				}
				member := blockByID[memberID]
				if member == nil {
					continue
				}
				for _, instruction := range member.Instructions {
					switch instruction.Kind {
					case core.OpWriteRegister:
						reg := firstOperand(instruction.Operands)
						if name := c.registerView(reg.Name, reg.Type.Bits).canonical; c.isFrameRegister(name) {
							written["reg:"+name] = true
						}
					case core.OpLoad:
						if len(instruction.Operands) > 0 {
							key := c.valKey(instruction.Operands[0].Value)
							if !seen[key] {
								seen[key] = true
								order = append(order, key)
							}
							loaded[key] = true
						}
					case core.OpStore:
						if len(instruction.Operands) > 0 {
							key := c.valKey(instruction.Operands[0].Value)
							if !seen[key] {
								seen[key] = true
								order = append(order, key)
							}
							stored[key] = true
						}
					}
				}
			}
			var keys []string
			for _, key := range order {
				if loaded[key] && stored[key] {
					keys = append(keys, key)
				}
			}
			if len(keys) > 0 {
				c.loopCarried[blk.ID] = keys
			}
		}
		return
	}
	headerPos := make(map[core.BlockID]int, len(c.loopHeaders))
	maxBackEdge := make(map[core.BlockID]int, len(c.loopHeaders))
	for position, block := range function.Blocks {
		if c.loopHeaders[block.ID] {
			headerPos[block.ID] = position
			maxBackEdge[block.ID] = -1
		}
	}
	for index, block := range function.Blocks {
		if index&255 == 0 && c.ctx != nil && c.ctx.Err() != nil {
			return
		}
		for _, instruction := range block.Instructions {
			for _, target := range instruction.Targets {
				if hp, isHeader := headerPos[target]; isHeader && index >= hp && index > maxBackEdge[target] {
					maxBackEdge[target] = index
				}
			}
		}
	}
	for position, block := range function.Blocks {
		header := block.ID
		last, ok := maxBackEdge[header]
		if !ok || last < 0 {
			continue
		}
		// The keys keep the order the body first touches the memory, so the phis of
		// the header get stable identifiers without sorting.
		var order []string
		seen := make(map[string]bool)
		loaded := make(map[string]bool)
		stored := make(map[string]bool)
		written := make(map[string]bool)
		c.loopFrameWrites[header] = written
		for index := position; index <= last; index++ {
			if c.ctx.Err() != nil {
				return
			}
			for _, instruction := range function.Blocks[index].Instructions {
				switch instruction.Kind {
				case core.OpWriteRegister:
					reg := firstOperand(instruction.Operands)
					if name := c.registerView(reg.Name, reg.Type.Bits).canonical; c.isFrameRegister(name) {
						written["reg:"+name] = true
					}
				case core.OpLoad:
					if len(instruction.Operands) > 0 {
						key := c.valKey(instruction.Operands[0].Value)
						if !seen[key] {
							seen[key] = true
							order = append(order, key)
						}
						loaded[key] = true
					}
				case core.OpStore:
					if len(instruction.Operands) > 0 {
						key := c.valKey(instruction.Operands[0].Value)
						if !seen[key] {
							seen[key] = true
							order = append(order, key)
						}
						stored[key] = true
					}
				}
			}
		}
		var keys []string
		for _, key := range order {
			if loaded[key] && stored[key] {
				keys = append(keys, key)
			}
		}
		if len(keys) > 0 {
			c.loopCarried[header] = keys
		}
	}
}

func (c *converter) prepareLoopPhis(blockID core.BlockID) {
	for _, key := range c.loopCarried[blockID] {
		if !c.memoryValidAt(key) {
			continue
		}
		c.loopPhi("mem:"+key, c.memoryVariable(c.memoryName(key)))
	}
}

func (c *converter) bindParameters() {
	// The entry parameters are the values the logical entry block (synthetic
	// preheader P when the real entry has incoming edges, else real entry) leaves
	// in those registers.
	if c.cfg != nil && c.cfg.Entry != 0 {
		c.current = c.cfg.Entry
	} else if len(c.sourceFunction.Blocks) > 0 {
		c.current = c.sourceFunction.Blocks[0].ID
	}
	c.builder.CurrentBlock = c.entry
	stackPointer := c.abi.stack
	for _, name := range c.entryRegisters() {
		parameterName := "entry_" + name
		if stackPointer != "" && c.registerView(name, 0).canonical == stackPointer {
			// The stack pointer is not a parameter of the recovered function. Naming
			// it frame keeps the ABI register out of the source.
			parameterName = "frame"
		}
		parameter := ssa.NewParam(parameterName, false, c.builder)
		if parameter == nil {
			continue
		}
		parameter.SetType(c.typeFor(integerType(64)))
		c.assignRegister(name, parameter)
		if canon := c.registerView(name, 0).canonical; canon != "" {
			c.entryParamOfReg[canon] = parameter.GetId()
		}
		if parameterName == "frame" {
			c.frameParam = parameter
		}
	}
	// A function may know its own address at entry. Binding it lets a PowerPC
	// callee compute its TOC pointer, which is what turns a TOC-relative access
	// into a named literal.
	if name := c.facts.Registers.EntryAddress; name != "" {
		if value := c.builder.EmitConstInst(int64(c.sourceFunction.Address)); value != nil {
			c.assignRegister(name, value)
		}
	}
	// A global pointer register carries a base address the loader resolved. Binding
	// it turns an indirect access into an address the renderer can name.
	if name := c.facts.Registers.GlobalPointer; name != "" && c.facts.Registers.GlobalPointerAddress != 0 {
		if value := c.builder.EmitConstInst(int64(c.facts.Registers.GlobalPointerAddress)); value != nil {
			value.SetType(c.typeFor(core.ValueType{Kind: core.TypePointer, Bits: c.facts.Registers.Width}))
			c.assignRegister(name, value)
		}
	}
	argRegs := c.argumentRegisters()
	entryFloatArgs := c.detectEntryFloatArgs()
	isWin64 := len(argRegs) == 4 && strings.EqualFold(argRegs[0], "rcx")
	intUsed := map[string]bool{}
	if len(entryFloatArgs) > 0 {
		intUsed = c.detectEntryIntArgs(argRegs)
	}
	paramRegs := argRegs
	// Objective-C msgSend stubs set x1 themselves and preserve the receiver
	// in x0 together with method arguments in x2.... Bind those registers as
	// contiguous source parameters so the stub forwards its method arguments
	// instead of dropping them.
	if stubColons, ok := objcMsgSendStubSelector(functionName(c.sourceFunction)); ok && len(argRegs) >= 2 {
		paramRegs = make([]string, 0, stubColons+1)
		paramRegs = append(paramRegs, argRegs[0])
		for index := 0; index < stubColons && index+2 < len(argRegs); index++ {
			paramRegs = append(paramRegs, argRegs[index+2])
		}
	}
	for index, name := range paramRegs {
		parameter := ssa.NewParam(fmt.Sprintf("arg%d", index), false, c.builder)
		if parameter == nil {
			continue
		}
		parameter.FormalParameterIndex = index
		c.function.Params = append(c.function.Params, parameter.GetId())
		ssa.MarkObjectFact(parameter, ssadb.MemObjectParam, -1, 0, 0)
		xmmName := fmt.Sprintf("xmm%d", index)
		if isWin64 && !intUsed[c.registerView(name, 0).canonical] {
			if ft, ok := entryFloatArgs[xmmName]; ok {
				parameter.SetType(c.typeFor(ft))
				c.assignRegister(xmmName, parameter)
				if canon := c.registerView(xmmName, 0).canonical; canon != "" {
					c.entryParamOfReg[canon] = parameter.GetId()
				}
				if index == 0 {
					c.hasFPArg0 = true
				}
				continue
			}
		}
		c.assignRegister(name, parameter)
		if canon := c.registerView(name, 0).canonical; canon != "" {
			c.entryParamOfReg[canon] = parameter.GetId()
		}
	}
	if !isWin64 && len(entryFloatArgs) > 0 && fpReturnRegName(c.facts.Registers) != "" {
		// On SysV AMD64, AAPCS64, and ARM32 hard-float, floating-point arguments
		// arrive in xmm0..xmm7 / d0..d7 / s0..s7 independently of the integer
		// argument register file.
		var fpSlots []string
		if isARM32RegisterModel(c.facts.Registers) {
			for i := 0; i < 8; i++ {
				if dn := fmt.Sprintf("d%d", i); entryFloatArgs[dn].Kind != "" {
					fpSlots = append(fpSlots, dn)
				}
				if sn := fmt.Sprintf("s%d", i); entryFloatArgs[sn].Kind != "" {
					fpSlots = append(fpSlots, sn)
				}
			}
		} else {
			maxXMM := -1
			for i := 0; i < 8; i++ {
				if _, ok := entryFloatArgs[fpArgRegName(c.facts.Registers, i)]; ok {
					maxXMM = i
				}
			}
			for i := 0; i <= maxXMM; i++ {
				fpSlots = append(fpSlots, fpArgRegName(c.facts.Registers, i))
			}
		}
		anyIntUsed := false
		for _, used := range intUsed {
			if used {
				anyIntUsed = true
				break
			}
		}
		if len(fpSlots) > 0 && !anyIntUsed {
			// Replace unused integer param list with float params so all-FP
			// functions have exact positional arity.
			c.function.Params = c.function.Params[:0]
			for i, fpName := range fpSlots {
				ft, ok := entryFloatArgs[fpName]
				if !ok {
					ft = core.ValueType{Kind: core.TypeFloat, Bits: 64}
				}
				parameter := ssa.NewParam(fmt.Sprintf("arg%d", i), false, c.builder)
				if parameter == nil {
					continue
				}
				parameter.FormalParameterIndex = i
				parameter.SetType(c.typeFor(ft))
				c.function.Params = append(c.function.Params, parameter.GetId())
				c.assignRegister(fpName, parameter)
				if canon := c.registerView(fpName, 0).canonical; canon != "" {
					c.entryParamOfReg[canon] = parameter.GetId()
				}
				if fpName == "xmm0" || fpName == "s0" || (fpName == "d0" && !c.hasFPArg0) {
					c.hasFPArg0 = true
					c.hasFPArg0Reg = fpName
				}
			}
		} else if len(fpSlots) > 0 {
			maxIntIdx := -1
			for i, name := range argRegs {
				if intUsed[c.registerView(name, 0).canonical] {
					maxIntIdx = i
				}
			}
			if maxIntIdx+1 < len(c.function.Params) {
				for i := maxIntIdx + 1; i < len(argRegs); i++ {
					if canon := c.registerView(argRegs[i], 0).canonical; canon != "" {
						delete(c.entryParamOfReg, canon)
					}
				}
				c.function.Params = c.function.Params[:maxIntIdx+1]
			}
			for _, fpName := range fpSlots {
				ft, ok := entryFloatArgs[fpName]
				if !ok {
					continue
				}
				idx := len(c.function.Params)
				parameter := ssa.NewParam(fmt.Sprintf("arg%d", idx), false, c.builder)
				if parameter == nil {
					continue
				}
				parameter.FormalParameterIndex = idx
				parameter.SetType(c.typeFor(ft))
				c.function.Params = append(c.function.Params, parameter.GetId())
				c.assignRegister(fpName, parameter)
				if canon := c.registerView(fpName, 0).canonical; canon != "" {
					c.entryParamOfReg[canon] = parameter.GetId()
				}
				if fpName == "xmm0" || fpName == "s0" || (fpName == "d0" && !c.hasFPArg0) {
					c.hasFPArg0 = true
					c.hasFPArg0Reg = fpName
				}
			}
		}
	}
	c.stackParamStart = len(c.function.Params)
	// For Win64 variadic functions (those that spill home-space args and take
	// the address of the home space for va_start), bind overflow stack params
	// and spill them to [frame + 0x28 + 8*k] so va_list reads contiguous args.
	if c.isWin64ABI() && c.frameParam != nil && c.machine != nil {
		fnName := functionName(c.sourceFunction)
		isVararg := c.internalWin64Vararg[fnName]
		if !isVararg && c.sourceFunction.Address != 0 {
			isVararg = c.internalWin64Vararg[fmt.Sprintf("sub_0x%x", c.sourceFunction.Address)]
		}
		if isVararg {
			const win64VarargExtraSlots = 4
			for slot := int64(0); slot < win64VarargExtraSlots; slot++ {
				param := c.stackArgumentParam(slot, integerType(64))
				if param == nil {
					continue
				}
				offConst := c.builder.EmitConstInst(int64(0x28 + slot*8))
				addr := c.builder.EmitBinOp(ssa.OpAdd, c.frameParam, offConst)
				if addr == nil {
					continue
				}
				addr.SetType(c.typeFor(core.ValueType{Kind: core.TypePointer, Bits: 64}))
				c.machine.Add(c.function, ssamachine.Effect{
					Kind:     ssamachine.Store,
					Block:    c.entry,
					After:    addr,
					Address:  addr,
					Value:    param,
					Width:    64,
					Sequence: c.effectSeq,
				})
				c.effectSeq++
			}
		}
	}
}

// detectEntryFloatArgs scans the function for XMM argument registers (xmm0..xmm3
// on Win64, xmm0..xmm7 on SysV AMD64) that are read before being written.
// Accepts both typed scalar float reads (addsd/mulsd/movsd) and register-copy
// reads (movapd/movaps), preferring any explicit scalar float width observed.
func (c *converter) detectEntryFloatArgs() map[string]core.ValueType {
	return analyzeEntryFloatArgs(c.sourceFunction, c.facts)
}

func analyzeEntryFloatArgs(fn core.Function, facts core.ArchFacts) map[string]core.ValueType {
	isARM32 := isARM32RegisterModel(facts.Registers)
	fpPrefix := ""
	switch {
	case facts.Registers.Naming == core.RegisterNamingX86:
		fpPrefix = "xmm"
	case facts.Registers.Naming == core.RegisterNamingAArch64:
		fpPrefix = "d"
	case isARM32:
		fpPrefix = ""
	default:
		return nil
	}
	argRegs := facts.Registers.Arguments
	maxReg := 7
	if facts.Registers.Naming == core.RegisterNamingX86 && len(argRegs) == 4 && strings.EqualFold(argRegs[0], "rcx") {
		maxReg = 3
	}
	isFPArg := func(lower string) bool {
		idx, ok := fpArgRegIndex(facts.Registers, lower)
		return ok && idx <= maxReg
	}
	markWritten := func(written map[string]bool, lower string) {
		if isARM32 {
			if idx, ok := parseNumberedReg(lower, 's', 31); ok {
				written[lower] = true
				written[fmt.Sprintf("d%d", idx/2)] = true
				return
			}
			if idx, ok := parseNumberedReg(lower, 'd', 15); ok {
				written[lower] = true
				written[fmt.Sprintf("s%d", idx*2)] = true
				written[fmt.Sprintf("s%d", idx*2+1)] = true
				return
			}
			return
		}
		if strings.HasPrefix(lower, fpPrefix) {
			written[lower] = true
		}
	}
	written := make(map[string]bool)
	live := make(map[string]core.ValueType)
	fallback := make(map[string]bool)
	for _, block := range fn.Blocks {
		for _, inst := range block.Instructions {
			switch inst.Kind {
			case core.OpReadRegister:
				if len(inst.Operands) == 0 {
					continue
				}
				op := inst.Operands[0]
				lower := strings.ToLower(op.Name)
				if !isFPArg(lower) || written[lower] {
					continue
				}
				if op.Type.Kind == core.TypeFloat {
					if _, exists := live[lower]; !exists {
						live[lower] = op.Type
					}
				} else {
					// Record reads such as `movapd xmm10, xmm2` before written,
					// so mixed Win64 int+float signatures still discover xmm2/xmm3.
					fallback[lower] = true
				}
			case core.OpWriteRegister:
				if len(inst.Operands) == 0 {
					continue
				}
				lower := strings.ToLower(inst.Operands[0].Name)
				markWritten(written, lower)
			}
		}
	}
	// Only promote non-float XMM reads (like movapd reg-to-reg) when the function
	// actually performs floating-point arithmetic, avoiding false positives on
	// pure integer SIMD/memcpy functions that use xmm0..xmm3 as byte scratch.
	if len(fallback) > 0 && functionHasFloatOps(fn) {
		defaultBits := uint16(64)
		for _, ft := range live {
			if ft.Bits == 32 || ft.Bits == 64 {
				defaultBits = ft.Bits
				break
			}
		}
		for reg := range fallback {
			if _, exists := live[reg]; !exists {
				live[reg] = core.ValueType{Kind: core.TypeFloat, Bits: defaultBits}
			}
		}
	}
	return live
}

func functionHasFloatOps(fn core.Function) bool {
	for _, block := range fn.Blocks {
		for _, inst := range block.Instructions {
			switch inst.Kind {
			case core.OpReadRegister, core.OpWriteRegister:
				continue
			case core.OpIntrinsic:
				if len(inst.Operands) > 0 && (inst.Operands[0].Name == "fp.to_bits" || inst.Operands[0].Name == "fp.from_bits" || inst.Operands[0].Name == "fp.mov_low64" || inst.Operands[0].Name == "fp.mov_low32") {
					continue
				}
			}
			for _, res := range inst.Results {
				if res.Type.Kind == core.TypeFloat {
					return true
				}
			}
			for _, op := range inst.Operands {
				if op.Type.Kind == core.TypeFloat {
					return true
				}
			}
		}
	}
	return false
}

// detectEntryIntArgs reports which canonical integer argument registers are read
// before being written in the function.
func (c *converter) detectEntryIntArgs(argRegs []string) map[string]bool {
	return analyzeEntryIntArgs(c.sourceFunction, c.facts, argRegs)
}

func analyzeEntryIntArgs(fn core.Function, facts core.ArchFacts, argRegs []string) map[string]bool {
	want := make(map[string]bool, len(argRegs))
	for _, name := range argRegs {
		if canon := registerViewFor(name, 0, facts.Registers).canonical; canon != "" {
			want[canon] = true
		}
	}
	written := make(map[string]bool, len(argRegs))
	live := make(map[string]bool, len(argRegs))
	for _, block := range fn.Blocks {
		deadReads := zeroIdiomDeadReads(block)
		for _, inst := range block.Instructions {
			switch inst.Kind {
			case core.OpReadRegister:
				if len(inst.Operands) == 0 {
					continue
				}
				if len(inst.Results) == 1 && deadReads[inst.Results[0].ID] {
					continue
				}
				canon := registerViewFor(inst.Operands[0].Name, inst.Operands[0].Type.Bits, facts.Registers).canonical
				if want[canon] && !written[canon] {
					live[canon] = true
				}
			case core.OpWriteRegister:
				if len(inst.Operands) == 0 {
					continue
				}
				canon := registerViewFor(inst.Operands[0].Name, inst.Operands[0].Type.Bits, facts.Registers).canonical
				if want[canon] {
					written[canon] = true
				}
			}
		}
	}
	return live
}

// zeroIdiomDeadReads identifies OpReadRegister results fed only into hardware
// zeroing idioms (xor reg, reg; sub reg, reg) before foldZeroIdioms runs, so
// pre-pass arity and Win64 float-mask analyses agree with post-pass parameter
// detection.
func zeroIdiomDeadReads(block core.Block) map[core.ValueID]bool {
	hasCandidate := false
	for i := range block.Instructions {
		inst := &block.Instructions[i]
		if (inst.Kind == core.OpXor || inst.Kind == core.OpSub) &&
			len(inst.Results) == 1 && len(inst.Operands) == 2 &&
			inst.Operands[0].Kind == core.OperandValue && inst.Operands[1].Kind == core.OperandValue {
			hasCandidate = true
			break
		}
	}
	if !hasCandidate {
		return nil
	}
	type regRead struct {
		reg     string
		bits    uint16
		address uint64
	}
	reads := make(map[core.ValueID]regRead)
	var dead map[core.ValueID]bool
	for i := range block.Instructions {
		inst := &block.Instructions[i]
		if inst.Kind == core.OpReadRegister && len(inst.Results) == 1 && len(inst.Operands) == 1 && inst.Operands[0].Kind == core.OperandRegister {
			reads[inst.Results[0].ID] = regRead{
				reg:     inst.Operands[0].Name,
				bits:    inst.Results[0].Type.Bits,
				address: inst.Address,
			}
			continue
		}
		if (inst.Kind == core.OpXor || inst.Kind == core.OpSub) &&
			len(inst.Results) == 1 && len(inst.Operands) == 2 &&
			inst.Operands[0].Kind == core.OperandValue && inst.Operands[1].Kind == core.OperandValue {
			lhsID := inst.Operands[0].Value
			rhsID := inst.Operands[1].Value
			same := lhsID == rhsID
			if !same {
				lr, okL := reads[lhsID]
				rr, okR := reads[rhsID]
				if okL && okR && lr.reg == rr.reg && lr.bits == rr.bits && lr.address == inst.Address && rr.address == inst.Address {
					same = true
				}
			}
			if same {
				if dead == nil {
					dead = make(map[core.ValueID]bool, 4)
				}
				if _, isRead := reads[lhsID]; isRead {
					dead[lhsID] = true
				}
				if _, isRead := reads[rhsID]; isRead {
					dead[rhsID] = true
				}
			}
		}
	}
	return dead
}

// entryRegisters lists the frame registers that start with ABI-defined values.
// They come from the frame model, so a new architecture needs no change here.
func (c *converter) entryRegisters() []string {
	return c.facts.Frame.EntryRegisters()
}

// argumentRegisters lists the integer argument registers of the target ABI. An
// empty list means the ABI passes every argument on the stack.
func (c *converter) argumentRegisters() []string {
	return c.facts.Registers.Arguments
}

// returnRegister names the register that carries a scalar result.
func (c *converter) returnRegister() string {
	return c.facts.Registers.Return
}

func (c *converter) getVal(id core.ValueID) (ssa.Value, bool) {
	v := c.values.get(id)
	return v, v != nil
}

func (c *converter) val(id core.ValueID) ssa.Value {
	return c.values.get(id)
}

func (c *converter) setVal(id core.ValueID, v ssa.Value) {
	c.values.set(id, v)
}

func (c *converter) getBlock(id core.BlockID) (*ssa.BasicBlock, bool) {
	if id > 0 && int(id) < len(c.blockSlots) {
		b := c.blockSlots[id].ssaBlock
		return b, b != nil
	}
	b, ok := c.blocks[id]
	return b, ok && b != nil
}

func (c *converter) isConverted(id core.BlockID) bool {
	if id > 0 && int(id) < len(c.blockSlots) {
		return c.blockSlots[id].converted
	}
	return c.convertedBlocks[id]
}

func (c *converter) markConverted(id core.BlockID) {
	if id > 0 && int(id) < len(c.blockSlots) {
		c.blockSlots[id].converted = true
		return
	}
	c.convertedBlocks[id] = true
}

func (c *converter) getBlockRetLive(id core.BlockID) retLiveness {
	if id > 0 && int(id) < len(c.blockSlots) {
		return c.blockSlots[id].retLive
	}
	return c.blockRetLive[id]
}

func (c *converter) getBlockArgs(id core.BlockID) uint32 {
	if id > 0 && int(id) < len(c.blockSlots) {
		return c.blockSlots[id].args
	}
	return c.blockArgs[id]
}

func (c *converter) getBlockXMMArgs(id core.BlockID) uint8 {
	if id > 0 && int(id) < len(c.blockSlots) {
		return c.blockSlots[id].xmmArgs
	}
	return c.blockXMMArgs[id]
}

func (c *converter) getBlockCalled(id core.BlockID) bool {
	if id > 0 && int(id) < len(c.blockSlots) {
		return c.blockSlots[id].called
	}
	return c.blockCalled[id]
}

func (c *converter) finishBlockState(blockID core.BlockID) {
	if blockID > 0 && int(blockID) < len(c.blockSlots) {
		st := &c.blockSlots[blockID]
		st.retLive = c.retLive
		st.args = c.arguments
		st.xmmArgs = c.xmmArguments
		st.called = c.calledInPath
	} else {
		c.blockRetLive[blockID] = c.retLive
		c.blockArgs[blockID] = c.arguments
		c.blockXMMArgs[blockID] = c.xmmArguments
		c.blockCalled[blockID] = c.calledInPath
	}
	c.leaveBlockMemory(blockID)
}

func (c *converter) sourceLocation(instruction core.Instruction) core.InstructionLocation {
	location := core.LocationOf(instruction)
	if location.ID == 0 || location.Size == 0 || len(location.Bytes) == 0 {
		return c.sourceByAddress[instruction.Address]
	}
	return location
}

func (c *converter) updateBlockSPRelation(inst *core.Instruction) {
	spCanon := ""
	if sp := c.facts.Frame.StackPointer; sp != "" {
		spCanon = c.registerView(sp, 0).canonical
	}
	if spCanon == "" {
		return
	}
	if len(inst.Results) > 0 && len(inst.Operands) > 0 && inst.Results[0].ID != 0 {
		dst := inst.Results[0].ID
		set := func(off int64) { c.spRelVals[dst] = off }
		switch inst.Kind {
		case core.OpReadRegister:
			if c.registerView(inst.Operands[0].Name, inst.Operands[0].Type.Bits).canonical == spCanon && c.blockSPKnown {
				set(c.blockSPDelta)
			}
		case core.OpCopy:
			if off, ok := c.spRelVals[inst.Operands[0].Value]; ok {
				set(off)
			}
		case core.OpOr, core.OpXor:
			a, b := inst.Operands[0], inst.Operands[1]
			if inst.Kind == core.OpOr && a.Kind == core.OperandValue && b.Kind == core.OperandValue && a.Value == b.Value {
				if off, ok := c.spRelVals[a.Value]; ok {
					set(off)
				}
				break
			}
			if a.Kind == core.OperandValue {
				if off, ok := c.spRelVals[a.Value]; ok {
					if imm, okImm := c.constOperandSigned(b); okImm && imm == 0 {
						set(off)
					}
				}
			}
			if b.Kind == core.OperandValue {
				if off, ok := c.spRelVals[b.Value]; ok {
					if imm, okImm := c.constOperandSigned(a); okImm && imm == 0 {
						set(off)
					}
				}
			}
		case core.OpAdd:
			a, b := inst.Operands[0], inst.Operands[1]
			if a.Kind == core.OperandValue {
				if off, ok := c.spRelVals[a.Value]; ok {
					if imm, okImm := c.constOperandSigned(b); okImm {
						if sum, okSum := addInt64Checked(off, imm); okSum {
							set(sum)
						}
					}
				}
			}
			if b.Kind == core.OperandValue {
				if off, ok := c.spRelVals[b.Value]; ok {
					if imm, okImm := c.constOperandSigned(a); okImm {
						if sum, okSum := addInt64Checked(off, imm); okSum {
							set(sum)
						}
					}
				}
			}
		case core.OpSub:
			a, b := inst.Operands[0], inst.Operands[1]
			if a.Kind == core.OperandValue {
				if off, ok := c.spRelVals[a.Value]; ok {
					if imm, okImm := c.constOperandSigned(b); okImm {
						if diff, okDiff := subInt64Checked(off, imm); okDiff {
							set(diff)
						}
					}
				}
			}
		}
	}
	if inst.Kind == core.OpWriteRegister && len(inst.Operands) >= 2 {
		if c.registerView(inst.Operands[0].Name, inst.Operands[0].Type.Bits).canonical == spCanon {
			c.blockSPKnown = false
			if inst.Operands[1].Kind == core.OperandValue {
				if off, ok := c.spRelVals[inst.Operands[1].Value]; ok {
					c.blockSPDelta = off
					c.blockSPKnown = true
				}
			}
		}
	}
}

func (c *converter) convertBlock(block *core.Block) error {
	ssaBlock, ok := c.getBlock(block.ID)
	if !ok {
		return fmt.Errorf("lowir2ssa: block b%d is missing", block.ID)
	}
	c.current = block.ID
	c.currentLowIRBlock = block
	c.builder.CurrentBlock = ssaBlock
	c.anchor = nil
	c.retLive = c.initialBlockRetLive(block.ID)
	c.xmmArguments = c.initialBlockXMMArguments(block.ID)
	c.enterBlockMemory(block.ID)
	if c.win64StackArgs == nil {
		c.win64StackArgs = make(map[int64]ssa.Value, 8)
	}
	if c.blockStackArgs == nil {
		c.blockStackArgs = make(map[int64]ssa.Value, 8)
	}
	if c.spRelVals == nil {
		c.spRelVals = make(map[core.ValueID]int64, 16)
	}
	clear(c.win64StackArgs)
	clear(c.blockStackArgs)
	c.spRelVals = resetMap(c.spRelVals)
	c.blockSPDelta = 0
	c.blockSPKnown = true
	c.currentStaticSPOK = false
	if off, ok := c.staticSPInOff[block.ID]; ok {
		c.currentStaticSPOff = off
		c.currentStaticSPOK = true
	}

	c.prepareLoopPhis(block.ID)
	var moves map[int]*vectorMove
	if c.machine != nil && c.facts.Registers.Naming == core.RegisterNamingX86 {
		moves = c.vectorMoves(block.Instructions)
	}
	for instIdx := range block.Instructions {
		instruction := &block.Instructions[instIdx]
		if err := c.ctx.Err(); err != nil {
			c.finishBlockState(block.ID)
			return err
		}
		c.currentInstIdx = instIdx
		before := len(ssaBlock.Insts)
		if move, ok := moves[instIdx]; ok {
			c.recordVectorMove(*instruction, move)
		}
		c.convertInstruction(*instruction)
		c.updateBlockSPRelation(instruction)
		if instruction.Kind == core.OpWriteRegister && len(instruction.Operands) >= 2 {
			target := instruction.Operands[0]
			if c.registerView(target.Name, target.Type.Bits).canonical == c.registerView(c.facts.Frame.StackPointer, 0).canonical {
				c.currentStaticSPOK = false
				if instruction.Operands[1].Kind == core.OperandValue {
					if off, ok := c.staticFrameValOff[instruction.Operands[1].Value]; ok {
						c.currentStaticSPOff = off
						c.currentStaticSPOK = true
					}
				}
			}
		}
		if instruction.Kind == core.OpCall {
			c.checkCallOutputs(*instruction, block.Instructions[instIdx+1:])
		}
		if c.machine != nil && !c.skipInstructionSource {
			location := c.sourceLocation(*instruction)
			if location.ID != 0 && location.Size > 0 {
				for _, id := range ssaBlock.Insts[before:] {
					c.machine.InstructionSource[id] = location
				}
			}
		}
		if c.machine != nil {
			// A memory effect is placed after the last SSA value the
			// instruction produced, so the renderer keeps the machine order.
			c.anchor = c.lastValue()
		}
		// A terminator does not necessarily finish the block: a jump with an
		// unresolved target falls back to a return, and a malformed input can
		// place more instructions after it. They are unreachable, and emitting
		// them would build SSA on a finished block, where every operation
		// returns nil.
		switch instruction.Kind {
		case core.OpJump, core.OpBranch, core.OpSwitch, core.OpReturn, core.OpTrap:
			c.builder.EmitReturn(nil)
			c.fillLoopCarried(*block)
			c.finishBlockState(block.ID)
			return nil
		}
	}
	c.fillLoopCarried(*block)
	// A malformed or truncated LowIR block may have no terminator. Preserve a
	// complete CFG by closing it with an empty return; terminated blocks ignore
	// this call.
	c.builder.EmitReturn(nil)
	c.finishBlockState(block.ID)
	return nil
}

func (c *converter) convertInstruction(instruction core.Instruction) {
	switch instruction.Kind {
	case core.OpConstant:
		c.setResult(instruction, c.constValue(firstOperand(instruction.Operands)))
	case core.OpCopy:
		if len(instruction.Results) == 0 {
			return
		}
		value := c.operandValue(firstOperand(instruction.Operands))
		if value == nil {
			c.setResult(instruction, c.opaqueValue("copy", instruction))
			return
		}
		// A copy of a constant is that constant. A cast would produce a new value
		// that no longer folds, and a target builds an address chain out of copies:
		// the base register is copied, the displacement is added, and the sum has
		// to collapse into one address.
		if _, ok := ssa.ToConstInst(value); ok {
			if typ := c.typeFor(instruction.Results[0].Type); typ != nil {
				value.SetType(typ)
			}
			c.setResult(instruction, value)
			return
		}
		c.setResult(instruction, c.coerceType(value, instruction.Results))
	case core.OpPhi:
		c.emitPhi(instruction)
	case core.OpSelect:
		if c.nativeSelect && len(instruction.Operands) >= 3 && len(instruction.Results) > 0 {
			cond := c.operandValue(instruction.Operands[0])
			tVal := c.operandValue(instruction.Operands[1])
			fVal := c.operandValue(instruction.Operands[2])
			if cond != nil && tVal != nil && fVal != nil {
				call := c.builder.EmitCall(c.builder.NewCall(c.externFunction("__reify_select"), []ssa.Value{cond, tVal, fVal}))
				if call != nil {
					call.SetType(c.typeFor(instruction.Results[0].Type))
					c.setResult(instruction, call)
					return
				}
			}
		}
		// The split-select pass rewrites a conditional move into control flow, so a
		// select that reaches the conversion was not split.
		c.addDiagnostic("lowir2ssa-unexpected-select", fmt.Sprintf("select at 0x%x was not split into control flow", instruction.Address))
		c.setResult(instruction, c.opaqueValue("select", instruction))
	case core.OpAdd:
		c.emitBinary(instruction, ssa.OpAdd)
	case core.OpSub:
		c.emitBinary(instruction, ssa.OpSub)
	case core.OpMul:
		c.emitBinary(instruction, ssa.OpMul)
	case core.OpUDiv:
		c.emitOrderedBinary(instruction, ssa.OpDiv, false)
	case core.OpSDiv:
		if len(instruction.Results) == 1 && instruction.Results[0].Type.Kind == core.TypeFloat {
			c.emitBinary(instruction, ssa.OpDiv)
		} else {
			c.emitOrderedBinary(instruction, ssa.OpDiv, true)
		}
	case core.OpMod:
		c.emitOrderedBinary(instruction, ssa.OpMod, true)
	case core.OpAnd:
		c.emitBinary(instruction, ssa.OpAnd)
	case core.OpOr:
		c.emitBinary(instruction, ssa.OpOr)
	case core.OpXor:
		c.emitBinary(instruction, ssa.OpXor)
	case core.OpShl:
		c.emitBinary(instruction, ssa.OpShl)
	case core.OpLShr:
		c.emitOrderedBinary(instruction, ssa.OpShr, false)
	case core.OpAShr:
		c.emitOrderedBinary(instruction, ssa.OpShr, true)
	case core.OpEqual:
		c.emitBinary(instruction, ssa.OpEq)
	case core.OpULess:
		c.emitOrderedCompare(instruction, ssa.OpLt, false)
	case core.OpSLess:
		c.emitOrderedCompare(instruction, ssa.OpLt, true)
	case core.OpNeg:
		c.emitUnary(instruction, ssa.OpNeg)
	case core.OpNot:
		c.emitUnary(instruction, ssa.OpBitwiseNot)
	case core.OpReadRegister:
		c.emitRegisterRead(instruction)
	case core.OpWriteRegister:
		c.emitRegisterWrite(instruction)
	case core.OpLoad:
		c.emitLoad(instruction)
	case core.OpStore:
		c.rememberStackStore(instruction)
		c.emitStore(instruction)
	case core.OpCall:
		c.emitCall(instruction)
	case core.OpIntrinsic:
		c.emitIntrinsic(instruction)
	case core.OpZeroExtend, core.OpSignExtend, core.OpTruncate:
		c.emitWidthCast(instruction)
	case core.OpJump:
		c.stackStores = c.stackStores[:0]
		clear(c.cdeclSPArgs)
		c.emitJump(instruction)
	case core.OpBranch:
		c.emitBranch(instruction)
	case core.OpSwitch:
		c.stackStores = c.stackStores[:0]
		clear(c.cdeclSPArgs)
		c.emitSwitch(instruction)
	case core.OpReturn:
		values := c.operandValues(instruction.Operands)
		if len(values) == 0 {
			if c.shouldReturnXMM0() {
				fpRet := c.retLive.fpReg
				if fpRet == "" {
					fpRet = fpReturnRegName(c.facts.Registers)
				}
				if fpRet != "" {
					fpView := c.registerView(fpRet, 0)
					if value := c.registerValue(fpView); value != nil && (!value.IsUndefined() || c.isMemoryRead(value)) {
						values = append(values, value)
					}
				}
			}
		}
		if len(values) == 0 {
			// The instruction names the architecture return register in the
			// architecture spelling (eax on 32-bit x86). Register writes are
			// stored under the canonical view, so the fallback has to normalize
			// the name first or it reads a variable that was never written.
			if name := c.returnRegister(); name != "" {
				view := c.registerView(name, c.facts.Registers.Width)
				if value := c.registerValue(view); value != nil {
					if view.narrow() {
						value = c.extractRegister(value, view)
					}
					values = append(values, value)
				}
			}
		}
		c.builder.EmitReturn(values)
	case core.OpTrap:
		c.emitTrap(instruction)
	case core.OpNop:
		// NOP has no SSA effect.
	default:
		c.addDiagnostic("lowir2ssa-unsupported-op", fmt.Sprintf("operation %q was preserved as an opaque value", instruction.Kind))
		c.setResult(instruction, c.opaqueValue(string(instruction.Kind), instruction))
	}
}

func (c *converter) emitBinary(instruction core.Instruction, op ssa.BinaryOpcode) {
	values := c.operandValues(instruction.Operands)
	if len(values) < 2 {
		c.addDiagnostic("lowir2ssa-missing-operand", fmt.Sprintf("operation %q at 0x%x has %d operands", instruction.Kind, instruction.Address, len(values)))
		c.setResult(instruction, c.opaqueValue(string(instruction.Kind), instruction))
		return
	}
	if len(instruction.Results) == 1 && instruction.Results[0].Type.Kind == core.TypeFloat {
		result := c.builder.EmitBinOp(op, values[0], values[1])
		c.setResult(instruction, result)
		return
	}
	if op == ssa.OpAnd && values[0] != nil && values[1] != nil {
		if cond, ok := c.fpMasks[values[0].GetId()]; ok {
			marker := c.opaqueValue("fp.and", instruction)
			if marker != nil {
				c.fpMaskHalves[marker.GetId()] = fpMaskHalf{cond: cond, val: values[1], negated: false}
			}
			c.setResult(instruction, marker)
			return
		}
		if cond, ok := c.fpMasks[values[1].GetId()]; ok {
			marker := c.opaqueValue("fp.and", instruction)
			if marker != nil {
				c.fpMaskHalves[marker.GetId()] = fpMaskHalf{cond: cond, val: values[0], negated: false}
			}
			c.setResult(instruction, marker)
			return
		}
	}
	if op == ssa.OpOr && values[0] != nil && values[1] != nil {
		h0, ok0 := c.fpMaskHalves[values[0].GetId()]
		h1, ok1 := c.fpMaskHalves[values[1].GetId()]
		if ok0 && ok1 && h0.cond != nil && h1.cond != nil && h0.cond.GetId() == h1.cond.GetId() && h0.negated != h1.negated {
			trueVal, falseVal := h0.val, h1.val
			if h0.negated {
				trueVal, falseVal = h1.val, h0.val
			}
			sel := c.builder.EmitCall(c.builder.NewCall(c.externFunction("__reify_fp_select"), []ssa.Value{h0.cond, trueVal, falseVal}))
			if sel != nil {
				if trueVal != nil && isFloatSSAType(trueVal.GetType()) {
					sel.SetType(trueVal.GetType())
				} else if falseVal != nil && isFloatSSAType(falseVal.GetType()) {
					sel.SetType(falseVal.GetType())
				}
				if len(instruction.Results) > 0 {
					c.setVal(instruction.Results[0].ID, sel)
				}
				return
			}
		}
	}
	if (op == ssa.OpXor || op == ssa.OpAnd || op == ssa.OpOr) && values[0] != nil && values[1] != nil &&
		(isFloatSSAType(values[0].GetType()) || isFloatSSAType(values[1].GetType())) {
		// Bitwise SSE FP ops (e.g. xorpd sign-bit negation, andpd fabs mask)
		// operate on raw IEEE-754 bits, not C integer casts of floating values.
		fpType := values[0].GetType()
		if !isFloatSSAType(fpType) {
			fpType = values[1].GetType()
		}
		isF32 := fpType != nil && fpType.String() == "f32"
		callee := "__reify_fp_xor64"
		switch {
		case op == ssa.OpXor && isF32:
			callee = "__reify_fp_xor32"
		case op == ssa.OpAnd && isF32:
			callee = "__reify_fp_and32"
		case op == ssa.OpAnd:
			callee = "__reify_fp_and64"
		case op == ssa.OpOr && isF32:
			callee = "__reify_fp_or32"
		case op == ssa.OpOr:
			callee = "__reify_fp_or64"
		}
		call := c.builder.EmitCall(c.builder.NewCall(c.externFunction(callee), []ssa.Value{values[0], values[1]}))
		if call != nil {
			if fpType != nil {
				call.SetType(fpType)
			}
			if len(instruction.Results) > 0 {
				c.setVal(instruction.Results[0].ID, call)
			}
			return
		}
	}
	// Fold at the width the result declares: a 32-bit addition wraps at 32 bits,
	// so a negative addend must not grow into the upper half.
	bits := uint16(0)
	if len(instruction.Results) == 1 {
		bits = instruction.Results[0].Type.Bits
	}
	allowLinear := len(instruction.Results) != 1 || instruction.Results[0].Type.Kind != core.TypePointer
	result := c.emitBinOpWidth(op, values[0], values[1], bits, allowLinear)
	if len(values) >= 3 && (op == ssa.OpAdd || op == ssa.OpSub) && values[2] != nil {
		if typ := values[2].GetType(); typ == nil || typ.GetTypeKind() != ssa.StringTypeKind {
			carry := values[2]
			if bits > 0 {
				carry = c.castType(carry, c.typeFor(integerType(bits)))
			}
			result = c.emitBinOpWidth(op, result, carry, bits, allowLinear)
		}
	}
	c.setResult(instruction, result)
}

// emitBinOpWidth folds one operation and truncates the result to the width the
// instruction declares.
func (c *converter) emitBinOpWidth(op ssa.BinaryOpcode, left, right ssa.Value, bits uint16, allowLinear bool) ssa.Value {
	if left != nil && right != nil && left.GetId() == right.GetId() {
		switch op {
		case ssa.OpXor, ssa.OpSub:
			if zero := c.builder.EmitConstInst(int64(0)); zero != nil {
				if bits > 0 {
					zero.SetType(c.typeFor(integerType(bits)))
				}
				return zero
			}
		case ssa.OpAnd, ssa.OpOr:
			return left
		}
	}
	if value, ok := c.foldBinOpWidth(op, left, right, bits, allowLinear); ok {
		return value
	}
	return c.builder.EmitBinOp(op, left, right)
}

func ofTypeOK(value ssa.Value) bool {
	return value != nil && value.GetType() != nil
}

// A subregister read produces its own cast. Two such reads of the
// same register version denote the same input to XOR or TEST.
func sameRegisterInput(left, right ssa.Value) bool {
	if left == nil || right == nil {
		return false
	}
	if left.GetId() > 0 && left.GetId() == right.GetId() {
		return true
	}
	a, ok := ssa.ToTypeCast(left)
	if !ok {
		return false
	}
	b, ok := ssa.ToTypeCast(right)
	return ok && a.Value > 0 && a.Value == b.Value && a.GetType() != nil &&
		b.GetType() != nil && a.GetType().String() == b.GetType().String()
}

// foldBinOpWidth folds constants and register clears at the result width.
func (c *converter) foldBinOpWidth(op ssa.BinaryOpcode, left, right ssa.Value, bits uint16, allowLinear bool) (ssa.Value, bool) {
	if op == ssa.OpXor && sameRegisterInput(left, right) {
		return c.newConstant(int64(0), c.typeFor(integerType(bits))), true
	}
	if allowLinear && (op == ssa.OpAdd || op == ssa.OpSub) && bits > 0 {
		if folded, ok := c.foldLinearOffsetChain(op, left, right, bits); ok {
			return folded, true
		}
	}
	if op == ssa.OpAnd {
		if lv, ok := c.unwrapConstInt(left); ok && lv == 0 {
			return c.newConstant(0, c.typeFor(integerType(bits))), true
		}
		if rv, ok := c.unwrapConstInt(right); ok && rv == 0 {
			return c.newConstant(0, c.typeFor(integerType(bits))), true
		}
	}
	if op == ssa.OpOr {
		if lv, ok := c.unwrapConstInt(left); ok && lv == 0 && right != nil {
			return right, true
		}
		if rv, ok := c.unwrapConstInt(right); ok && rv == 0 && left != nil {
			return left, true
		}
	}
	if la, ok := c.unwrapConstInt(left); ok && right != nil {
		switch op {
		case ssa.OpAnd:
			if la == 0 {
				return c.newConstant(0, c.typeFor(integerType(bits))), true
			}
		case ssa.OpOr, ssa.OpAdd, ssa.OpSub, ssa.OpXor:
			if la == 0 && ofTypeOK(right) {
				return right, true
			}
		case ssa.OpMul, ssa.OpShl:
			if (op == ssa.OpShl && la == 0) || (op == ssa.OpMul && la == 1) {
				if ofTypeOK(right) {
					return right, true
				}
			}
			if op == ssa.OpMul && la == 0 {
				return c.newConstant(0, c.typeFor(integerType(bits))), true
			}
		}
	}
	if rb, ok := c.unwrapConstInt(right); ok && left != nil {
		switch op {
		case ssa.OpAnd:
			if rb == 0 {
				return c.newConstant(0, c.typeFor(integerType(bits))), true
			}
		case ssa.OpOr, ssa.OpAdd, ssa.OpSub, ssa.OpXor:
			if rb == 0 && ofTypeOK(left) {
				return left, true
			}
		case ssa.OpMul:
			if rb == 0 {
				return c.newConstant(0, c.typeFor(integerType(bits))), true
			}
			if rb == 1 && ofTypeOK(left) {
				return left, true
			}
		case ssa.OpShl:
			if rb == 0 && ofTypeOK(left) {
				return left, true
			}
		}
	}
	value, ok := c.foldBinOp(op, left, right)
	if !ok {
		return nil, false
	}
	if bits == 0 || bits >= 64 {
		return value, true
	}
	raw, ok := ssa.ToConstInst(value)
	if !ok {
		return value, true
	}
	number, ok := constInteger(raw)
	if !ok {
		return value, true
	}
	mask := int64(1)<<bits - 1
	sign := int64(1) << (bits - 1)
	number &= mask
	if number&sign != 0 {
		number -= int64(1) << bits
	}
	folded := c.builder.EmitConstInst(number)
	if folded == nil {
		return value, true
	}
	folded.SetType(value.GetType())
	return folded, true
}

func (c *converter) emitUnary(instruction core.Instruction, op ssa.UnaryOpcode) {
	values := c.operandValues(instruction.Operands)
	if len(values) == 0 {
		c.addDiagnostic("lowir2ssa-missing-operand", fmt.Sprintf("operation %q at 0x%x has no operand", instruction.Kind, instruction.Address))
		c.setResult(instruction, c.opaqueValue(string(instruction.Kind), instruction))
		return
	}
	c.setResult(instruction, c.builder.EmitUnOp(op, values[0]))
}

func (c *converter) emitRegisterRead(instruction core.Instruction) {
	operand := firstOperand(instruction.Operands)
	view := c.registerView(operand.Name, operand.Type.Bits)
	if view.canonical == "" {
		c.setResult(instruction, c.opaqueValue("read_register", instruction))
		return
	}
	if isFPReturnReg(c.facts.Registers, view.canonical) {
		c.retLive.xmm0Unread = false
	} else if ret := c.returnRegister(); ret != "" && view.canonical == c.registerView(ret, 0).canonical {
		c.retLive.raxUnread = false
	}
	if c.loopHeaders[c.current] {
		key := "reg:" + view.canonical
		if c.headerStore[c.current] == nil || !c.headerStore[c.current][key] {
			var phi *ssa.Phi
			if merge := c.mergePhis[c.current]; merge != nil && merge[key] != nil {
				phi = merge[key]
			} else if len(c.predsOf[c.current]) < 2 {
				// For blocks with >= 2 predecessors, planMergePhis already placed
				// a mergePhi at every iterated dominance frontier of every register
				// write. If no mergePhi exists here, the register is invariant
				// across all paths entering this block and must read directly from
				// its dominating definition instead of creating a spurious loopPhi.
				phi = c.loopPhi(key, c.registerVariable(view.canonical))
			}
			if phi != nil {
				var value ssa.Value = phi
				if view.narrow() {
					value = c.extractRegister(value, view)
				}
				if isVectorRegName(view.canonical) && len(instruction.Results) > 0 {
					vt := value.GetType()
					if isVec128SSAType(vt) || (instruction.Results[0].Type.Kind != core.TypeFloat && (isFloatSSAType(vt) || (vt != nil && vt.GetTypeKind() == ssa.BooleanTypeKind) || c.fpMasks[value.GetId()] != nil)) {
						c.setVal(instruction.Results[0].ID, value)
						return
					}
				}
				c.setResult(instruction, value)
				return
			}
		}
	}
	value := c.registerValue(view)
	if value == nil {
		c.setResult(instruction, c.opaqueValue("read_register", instruction))
		return
	}
	if c.isFrameRegister(view.canonical) {
		// Saving the frame pointer or the return address is not an argument, so
		// a later cdecl call must not treat the store as one.
		c.frameValues[value] = true
	}
	if view.canonical == c.abi.stack {
		c.spDerived[value] = true
	}
	if view.canonical == c.abi.frame {
		c.frameDerived[value] = true
	}
	if view.narrow() {
		value = c.extractRegister(value, view)
	}
	// Reading an XMM register via a vector move or bitwise op (e.g. movaps, andps,
	// andnps) declares an integer 128-bit result type; preserve an existing scalar
	// float or boolean mask type on the SSA value instead of clobbering it to i128.
	if isVectorRegName(view.canonical) && len(instruction.Results) > 0 {
		vt := value.GetType()
		if isVec128SSAType(vt) || (instruction.Results[0].Type.Kind != core.TypeFloat && (isFloatSSAType(vt) || (vt != nil && vt.GetTypeKind() == ssa.BooleanTypeKind) || c.fpMasks[value.GetId()] != nil)) {
			c.setVal(instruction.Results[0].ID, value)
			return
		}
	}
	c.setResult(instruction, value)
}

func (c *converter) emitRegisterWrite(instruction core.Instruction) {
	if len(instruction.Operands) < 2 {
		c.addDiagnostic("lowir2ssa-missing-operand", fmt.Sprintf("write_register at 0x%x has no value", instruction.Address))
		return
	}
	operand := instruction.Operands[0]
	value := c.operandValue(instruction.Operands[1])
	if value == nil {
		return
	}
	view := c.registerView(operand.Name, operand.Type.Bits)
	if view.canonical == "" {
		return
	}
	value = c.widenRegister(value, view)
	if view.partial() {
		current := c.registerValue(view)
		if current == nil {
			current = c.undefinedValue(view.canonical)
		}
		if _, isParam := current.(*ssa.Parameter); isParam && c.entryParamOfReg[view.canonical] == current.GetId() && !c.entryUpperBitsLive(view.canonical, view.width, view.shift) {
			// Entry argument register's upper bits are never read before being
			// overwritten (e.g. `mov dl, 1` using rdx as a local byte flag).
			// Avoid pulling the unused ABI parameter into a partial-merge expression.
			mask := c.constantLiteral(view.mask())
			inserted := value
			if view.shift > 0 {
				inserted = c.typedBinOp(ssa.OpShl, inserted, c.constantLiteral(uint64(view.shift)), integerType(64))
			}
			value = c.typedBinOp(ssa.OpAnd, inserted, mask, integerType(64))
		} else {
			mask := c.constantLiteral(view.mask())
			cleared := c.typedBinOp(ssa.OpAndNot, current, mask, integerType(64))
			if cleared == nil {
				c.addDiagnostic("lowir2ssa-partial-write", fmt.Sprintf("cannot clear %s at 0x%x", view.canonical, instruction.Address))
				return
			}
			inserted := value
			if view.shift > 0 {
				inserted = c.typedBinOp(ssa.OpShl, inserted, c.constantLiteral(uint64(view.shift)), integerType(64))
			}
			inserted = c.typedBinOp(ssa.OpAnd, inserted, mask, integerType(64))
			value = c.typedBinOp(ssa.OpOr, cleared, inserted, integerType(64))
		}
	}
	if value == nil {
		return
	}
	if value.IsUndefined() && !c.isMemoryRead(value) {
		// A variable that holds a placeholder deletes it on the next real write,
		// which would leave earlier users with a dangling value.
		return
	}
	// Dynamic stack allocation (C99 VLA / alloca): `sub sp, reg` where reg is
	// not a compile-time constant cannot index below the fixed __reify_frame
	// buffer without overflowing it under ASan. Materialize an explicit
	// __reify_alloca(size) call and bind SP to that dynamic buffer.
	if c.machine != nil && !view.partial() && c.facts.Frame.StackPointer != "" {
		spCanon := c.registerView(c.facts.Frame.StackPointer, 0).canonical
		if spCanon != "" && view.canonical == spCanon {
			if binop, ok := ssa.ToBinOp(value); ok && binop.Op == ssa.OpSub {
				lhs, _ := c.function.GetValueById(binop.X)
				rhs, _ := c.function.GetValueById(binop.Y)
				if lhs != nil && rhs != nil &&
					(c.spDerived[lhs] || c.frameDerived[lhs] || c.dynamicStackVals[lhs.GetId()]) &&
					!c.spDerived[rhs] && !c.frameDerived[rhs] {
					if _, isConst := ssa.ToConstInst(rhs); !isConst {
						if allocCall := c.builder.EmitCall(c.builder.NewCall(c.externFunction("__reify_alloca"), []ssa.Value{rhs})); allocCall != nil {
							if value.GetType() != nil {
								allocCall.SetType(value.GetType())
							}
							if c.dynamicStackVals == nil {
								c.dynamicStackVals = make(map[int64]bool)
							}
							c.dynamicStackVals[allocCall.GetId()] = true
							value = allocCall
						}
					}
				}
			}
		}
	}
	// A memory read is an undefined value, and assigning it to the variable would
	// let the next real write delete it while its users still hold the id. The
	// per-block register table carries the read instead.
	if c.isMemoryRead(value) {
		c.recordRegisterValue(view.canonical, value)
	} else if variable := c.registerVariable(view.canonical); variable != nil {
		if err := variable.Assign(value); err != nil {
			c.addDiagnostic("lowir2ssa-assignment", fmt.Sprintf("cannot assign %s: %v", view.canonical, err))
		}
		c.recordRegisterValue(view.canonical, value)
	}
	c.markHeaderStore("reg:" + view.canonical)
	if c.facts.Registers.StackArguments && c.facts.Frame.StackPointer != "" && view.canonical == c.registerView(c.facts.Frame.StackPointer, 0).canonical {
		clear(c.cdeclSPArgs)
	}
	if c.isFlagsRegister(view.canonical) && len(c.joinFlagConds) > 0 {
		if info, ok := c.flagInfoOf(value); ok {
			for _, cc := range c.joinFlagConds {
				if condVal := c.conditionFromFlagInfo(cc, info); condVal != nil {
					key := "flagcond:" + cc
					if v := c.registerVariable(key); v != nil {
						_ = v.Assign(condVal)
					}
					c.recordRegisterValue(key, condVal)
					c.markHeaderStore("reg:" + key)
				}
			}
		}
	}
	if len(c.validOther) > 0 {
		regKey := "reg:" + view.canonical
		rawKey := ""
		if operand.Name != "" && operand.Name != view.canonical {
			rawKey = "reg:" + operand.Name
		}
		var doomed []string
		for k := range c.validOther {
			if k == regKey || strings.Contains(k, regKey) || (rawKey != "" && (k == rawKey || strings.Contains(k, rawKey))) {
				doomed = append(doomed, k)
			}
		}
		for _, k := range doomed {
			c.invalidateMemorySlot(k)
		}
	}
	if isFPReturnReg(c.facts.Registers, view.canonical) && isFloatSSAType(value.GetType()) {
		c.retLive.xmm0IsFloat = true
		c.retLive.xmm0Unread = true
		c.retLive.lastIsFP = true
		c.retLive.fpReg = view.canonical
	} else if ret := c.returnRegister(); ret != "" && view.canonical == c.registerView(ret, 0).canonical {
		c.retLive.raxUnread = true
		c.retLive.lastIsFP = false
	}
	if bit, ok := c.argRegBit[view.canonical]; ok {
		c.arguments |= bit
	}
	if i := c.argumentIndex(view.canonical); i >= 0 {
		c.localArgs = max(c.localArgs, i+1)
	}
	if idx, ok := fpArgRegIndex(c.facts.Registers, view.canonical); ok {
		c.xmmArguments |= uint8(1) << uint(idx)
	}
}

func (c *converter) extractRegister(value ssa.Value, view registerView) ssa.Value {
	if view.shift > 0 {
		value = c.typedBinOp(ssa.OpShr, value, c.constantLiteral(uint64(view.shift)), integerType(64))
	}
	if view.width > 0 && view.width < view.canonicalBits {
		return c.castType(value, c.typeFor(integerType(view.width)))
	}
	return value
}

// widenRegister types a 32-bit write as a 64-bit value. x86/ARM64 zero-extend
// 32-bit register writes, so a signed 32-bit value is first normalized to
// unsigned 32-bit before widening to 64-bit.
// widenRegister zero-extends a 32-bit write to the full register.
func (c *converter) widenRegister(value ssa.Value, view registerView) ssa.Value {
	if view.canonicalBits == 0 || view.width == 0 || view.width >= view.canonicalBits {
		return value
	}
	if view.width == 32 && view.shift == 0 {
		if isSignedIntegerType(value.GetType()) {
			value = c.normalizeUnsigned(value, 32)
		}
		// A register copy through a narrow view discards the high bits of
		// the incoming argument. Preserve that operation even if the
		// parameter's inferred type later changes.
		if cast, ok := ssa.ToTypeCast(value); ok && cast.GetType() == c.typeFor(integerType(view.width)) {
			src, _ := cast.GetValueById(cast.Value)
			if param, ok := ssa.ToParameter(src); ok {
				return c.typedBinOp(ssa.OpAnd, param, c.constantLiteral(view.mask()), integerType(view.canonicalBits))
			}
		}
		return c.castType(value, c.typeFor(integerType(64)))
	}
	return value
}

func (c *converter) registerVariable(name string) *ssa.Variable {
	if variable, ok := c.variables[name]; ok {
		return variable
	}
	current := c.builder.CurrentBlock
	c.builder.CurrentBlock = c.entry
	variable := c.builder.CreateVariable(name)
	c.builder.CurrentBlock = current
	if variable == nil {
		return nil
	}
	c.variables[name] = variable
	return variable
}

func (c *converter) currentRegister(name string) ssa.Value {
	variable := c.registerVariable(name)
	if variable == nil {
		return nil
	}
	return variable.GetValue()
}

// registerView returns the register view for the current architecture. The rule
// comes from the register model, because the same spelling means different things
// on different targets: r8 is an x86 extended register and an ARM register, and
// x2 is a RISC-V register, not the second half of an AArch64 pair.
func (c *converter) registerView(name string, bits uint16) registerView {
	return registerViewFor(name, bits, c.facts.Registers)
}

func isARMRegister(name string) bool {
	lower := strings.ToLower(name)
	if !strings.HasPrefix(lower, "r") {
		return false
	}
	index := 0
	for _, digit := range lower[1:] {
		if digit < '0' || digit > '9' {
			return false
		}
		index = index*10 + int(digit-'0')
	}
	return index >= 0 && index <= 15
}

func (c *converter) valKey(id core.ValueID) string {
	return c.valueKey(id)
}

func (c *converter) markMemoryRead(id int64, vector bool) {
	if id <= 0 {
		return
	}
	if c.memoryReadIDs == nil {
		c.memoryReadIDs = make(map[int64]bool)
	}
	c.memoryReadIDs[id] = true
	if !vector {
		if c.scalarMemReadIDs == nil {
			c.scalarMemReadIDs = make(map[int64]bool)
		}
		c.scalarMemReadIDs[id] = true
	}
}

// isMemoryRead reports whether value stands for a memory read. The conversion
// materializes such a read as an undefined value plus a memory fact, so the
// undefined check alone would treat a real read as a placeholder.
func (c *converter) isMemoryRead(value ssa.Value) bool {
	if value == nil || !value.IsUndefined() {
		return false
	}
	return c.scalarMemReadIDs[value.GetId()]
}

func (c *converter) assignRegister(name string, value ssa.Value) {
	if value == nil || (value.IsUndefined() && !c.isMemoryRead(value)) {
		return
	}
	view := c.registerView(name, 0)
	// See emitRegisterWrite: a memory read stays out of the variable, because a
	// later write would delete it while its users still hold the id.
	if c.isMemoryRead(value) {
		c.recordRegisterValue(view.canonical, value)
		return
	}
	variable := c.registerVariable(view.canonical)
	if variable == nil {
		return
	}
	if err := variable.Assign(value); err != nil {
		c.addDiagnostic("lowir2ssa-assignment", fmt.Sprintf("cannot assign %s: %v", view.canonical, err))
	}
	c.recordRegisterValue(view.canonical, value)
}

func (c *converter) registerValue(view registerView) ssa.Value {
	// Resolve the value strictly along the dominator chain. Falling back to
	// variable.GetValue() would leak a write from an unrelated sibling branch
	// converted earlier in reverse postorder.
	if value := c.outgoingRegisterValue(c.current, "reg:"+view.canonical); value != nil {
		return value
	}
	// Do not assign the placeholder to the variable. YakSSA deletes a value when
	// a variable replaces an undefined value, and earlier reads may still refer
	// to that placeholder.
	return c.undefinedValue(view.canonical)
}

func (c *converter) undefinedValue(name string) ssa.Value {
	if value, ok := c.undefined[name]; ok {
		return value
	}
	current := c.builder.CurrentBlock
	c.builder.CurrentBlock = c.entry
	value := c.builder.EmitUndefined(name)
	c.builder.CurrentBlock = current
	if value == nil {
		c.addDiagnostic("lowir2ssa-missing-target", "could not create an undefined value for "+name)
		return nil
	}
	c.undefined[name] = value
	return value
}

func (c *converter) typedBinOp(op ssa.BinaryOpcode, left, right ssa.Value, valueType core.ValueType) ssa.Value {
	value := c.emitBinOp(op, left, right)
	if value != nil {
		value.SetType(c.typeFor(valueType))
	}
	return value
}

func (c *converter) castType(value ssa.Value, typ ssa.Type) ssa.Value {
	if value == nil || typ == nil {
		return value
	}
	if current := value.GetType(); current != nil && current.String() == typ.String() {
		return value
	}
	cast := c.builder.EmitTypeCast(value, typ)
	if cast == nil {
		return value
	}
	return cast
}

func (c *converter) constantLiteral(value uint64) ssa.Value {
	if value <= math.MaxInt64 {
		return c.newConstant(int64(value), c.typeFor(integerType(64)))
	}
	return c.newConstant(value, c.typeFor(integerType(64)))
}

func (c *converter) newConstant(value any, typ ssa.Type) *ssa.ConstInst {
	// A primitive in a memory-only application belongs to the value's
	// own cache. Install it before emission, without a transient Go type.
	if basic, ok := typ.(*ssa.BasicType); ok && c.localTypes {
		return c.builder.EmitConstInstWithBasicType(value, basic)
	}
	constant := c.builder.EmitConstInst(value)
	if typ != nil {
		constant.SetType(typ)
	}
	return constant
}

func (c *converter) emitCall(instruction core.Instruction) {
	if len(instruction.Operands) == 0 {
		c.addDiagnostic("lowir2ssa-missing-operand", fmt.Sprintf("call at 0x%x has no target", instruction.Address))
		return
	}
	var target ssa.Value
	calleeName := ""
	operand := instruction.Operands[0]
	switch operand.Kind {
	case core.OperandConstant:
		addr := literalUint64(operand.Literal)
		if c.pointer == 4 && c.facts.Frame.ReturnAddress == "lr" {
			addr &^= 1
		}
		calleeName = c.funcNameByAddr[addr]
		if calleeName == "" {
			calleeName = fmt.Sprintf("sub_0x%x", addr)
		}
		target = c.externFunction(calleeName)
	case core.OperandSymbol:
		calleeName = operand.Name
		target = c.externFunction(operand.Name)
	default:
		target = c.operandValue(operand)
	}
	if target == nil {
		return
	}
	guardCFReplaced := false
	// MSVC Control Flow Guard (/guard:cf) compiles indirect calls as
	// `mov rax, fn_ptr; call [__guard_dispatch_icall_fptr]`. Replace the CFG
	// dispatch pointer with the live target register so indirect calls remain
	// callable in recovered SSA and C.
	if c.guardCFValues[target.GetId()] {
		if retReg := c.returnRegister(); retReg != "" {
			if cfgTarget := c.registerValue(c.registerView(retReg, 0)); cfgTarget != nil {
				target = cfgTarget
				calleeName = ""
				guardCFReplaced = true
			}
		}
	}
	// Raw LowIR can call a parameter directly, without the pointer copy
	// normally emitted by a lifter. Treat it as a machine address so the
	// SSA call builder does not resolve it as a nested language callback.
	if param, ok := target.(*ssa.Parameter); ok && !guardCFReplaced {
		ptr := c.builder.EmitTypeCast(param, c.typeFor(core.ValueType{Kind: core.TypePointer, Bits: c.facts.Registers.Width}))
		if ptr == nil {
			return
		}
		target = ptr
	}
	directParams := false
	if nested, ok := target.(*ssa.TypeCast); ok {
		if inner, okInner := nested.GetValueById(nested.Value); okInner {
			if _, isParam := inner.(*ssa.Parameter); isParam {
				directParams = true
			}
		}
	} else if _, isParam := target.(*ssa.Parameter); isParam {
		directParams = true
	}
	args := c.operandValues(instruction.Operands[1:])
	stubColons, isMsgSendStub := objcMsgSendStubSelector(calleeName)
	if !isMsgSendStub && !c.calledInPath && len(args) == 0 {
		switch operand.Kind {
		case core.OperandSymbol, core.OperandConstant:
			c.forwardCallInputs(calleeName, c.argumentRegisters())
		case core.OperandValue:
			c.forwardCallInputs("", c.callbackRegisters(target))
		}
	}
	c.callHadPrior = c.calledInPath
	c.calledInPath = true
	if isMsgSendStub {
		args = append(args, c.objcMsgSendStubArgs(stubColons)...)
	} else {
		args = append(args, c.captureArguments(calleeName, directParams)...)
		args = c.recoverAArch64FormatStackArgs(calleeName, args)
	}
	// When lifting a msgSend stub itself, its tail call to objc_msgSend also
	// forwards the explicit method arguments in x2... unchanged.
	if curColons, ok := objcMsgSendStubSelector(functionName(c.sourceFunction)); ok && curColons > 0 {
		names := c.argumentRegisters()
		for index := 0; index < curColons && index+2 < len(names); index++ {
			args = append(args, c.registerValue(c.registerView(names[index+2], 0)))
		}
	}
	if c.facts.Registers.StackArguments {
		// Prefer exact [esp+off] slot matching when the callee expects 64-bit
		// or floating-point cdecl arguments; otherwise use recent store order.
		if cdeclArgs, ok := c.captureCdeclLayoutArgs(calleeName); ok {
			args = append(args, cdeclArgs...)
		} else {
			args = append(args, c.stackArguments()...)
		}
		c.stackStores = c.stackStores[:0]
		clear(c.cdeclSPArgs)
	} else if regCount, callerStackBase, _, slotSize, abiOK := outgoingStackABI(c.facts, c.pointer, c.byteOrder); abiOK && len(args) == regCount && len(c.win64StackArgs) > 0 {
		spName := c.facts.Frame.StackPointer
		var spOff int64
		var haveSP bool
		if spName != "" && c.frameParam != nil {
			spOff, haveSP = c.frameOffsetValue(c.registerValue(c.registerView(spName, 0)), 0)
		}
		if haveSP {
			needed := c.internalTotalArity[calleeName]
			if c.isWin64ABI() {
				if k := knownWin64StackCalleeArgs(calleeName); k > needed {
					needed = k
				}
				if c.internalWin64Vararg[calleeName] && needed < 8 {
					needed = 8
				}
			}
			for slot := int64(0); slot < int64(needed-regCount); slot++ {
				v, ok := c.win64StackArgs[spOff+callerStackBase+slot*slotSize]
				if !ok || v == nil {
					break
				}
				args = append(args, v)
			}
		}
	}
	clear(c.win64StackArgs)
	call := c.builder.EmitCall(c.builder.NewCall(target, args))
	if call == nil {
		// The builder refuses a call in some malformed states. Keep the
		// instruction visible through the diagnostic instead of assigning a
		// nil value to the return register.
		c.addDiagnostic("lowir2ssa-call", "builder dropped a call instruction")
		return
	}
	if instruction.Variadic {
		call.SetVerboseName("variadic")
	}
	c.anchor = call
	c.calledInPath = true
	c.invalidateMemoryOnCall(args)
	c.setResult(instruction, call)
	c.markCallMemory(target, call, args)
	c.applyCallMemoryEffects(target, call, args)
	// AMD64 returns in rax, 386 in eax, ARM64 in x0 and ARM in r0; FP callees return in xmm0 / d0.
	fpRetType, returnsFP := c.internalReturnsFP[calleeName]
	if !returnsFP {
		fpRetType, returnsFP = c.callResultConsumedAsFP(calleeName)
	}
	if returnsFP {
		if fpRet := fpReturnRegNameForType(c.facts.Registers, fpRetType); fpRet != "" {
			call.SetType(c.typeFor(fpRetType))
			c.assignRegister(fpRet, call)
			c.retLive.xmm0IsFloat = true
			c.retLive.xmm0Unread = true
			c.retLive.lastIsFP = true
			c.retLive.fpReg = fpRet
			c.markHeaderStore("reg:" + fpRet)
			return
		}
	}
	c.assignRegister(c.returnRegister(), call)
	// A call writes its integer result into the return register. On targets
	// where that register is also the first argument register (aarch64 x0,
	// arm r0, riscv a0), a directly following call consumes this result as
	// its first argument even when no explicit mov/copy was emitted.
	if retReg := c.returnRegister(); retReg != "" {
		if bit := c.argumentBitFor(retReg); bit != 0 {
			c.arguments |= bit
		}
	}
	c.retLive.raxUnread = true
	c.retLive.lastIsFP = false
	if retCanonical := c.registerView(c.returnRegister(), 0).canonical; retCanonical != "" {
		c.markHeaderStore("reg:" + retCanonical)
	}
}

// captureArguments reads the System V AMD64 integer argument registers that
// were written since the previous call. Registers above the highest written
// slot are omitted; missing lower slots become undefined arguments.
// stackArguments returns the values of the stack stores that precede a call, in
// argument order. A caller that pushes b then a passes a as the first argument,
// so the last store comes first.
func (c *converter) stackArguments() []ssa.Value {
	if len(c.stackStores) == 0 {
		return nil
	}
	limit := len(c.stackStores)
	if limit > 16 {
		limit = 16
	}
	args := make([]ssa.Value, 0, limit)
	for index := 0; index < limit; index++ {
		args = append(args, c.stackStores[len(c.stackStores)-1-index])
	}
	return args
}

func (c *converter) argumentBitFor(name string) uint32 {
	if bit, ok := c.argRegBit[name]; ok {
		return bit
	}
	canon := c.registerView(name, 0).canonical
	return c.argRegBit[canon]
}

func (c *converter) hasArgumentBit(name string) bool {
	return c.arguments&c.argumentBitFor(name) != 0
}

// A callback supplied just after a prepared argument prefix can leave the
// first input unchanged. Require a local write to the last slot and no
// other gaps. Neither the callback nor scratch registers beyond it belong
// to the argument list.
func (c *converter) callbackRegisters(target ssa.Value) []string {
	names, n := c.argumentRegisters(), c.localArgs
	if n < 2 || n >= len(names) || n >= len(c.function.Params) || c.hasArgumentBit(names[n]) {
		return nil
	}
	cast, ok := ssa.ToTypeCast(target)
	if !ok || cast.Value != c.function.Params[n] || cast.GetType() != c.typeFor(core.ValueType{Kind: core.TypePointer, Bits: c.facts.Registers.Width}) {
		return nil
	}
	for _, name := range names[1:n] {
		if !c.hasArgumentBit(name) {
			return nil
		}
	}
	return names[:n]
}

// Some calls pass the first argument unchanged and only write
// later slots. Accept holes only for used parameters still in their
// original registers on a call-free path from entry.
func (c *converter) forwardCallInputs(callee string, names []string) {
	if len(names) == 0 || len(c.sourceFunction.Blocks) == 0 || c.hasArgumentBit(names[0]) {
		return
	}
	def, known := funcdefs.Lookup(callee)
	unary := known && !def.Variadic && len(def.Params) == 1 && !def.Params[0].Type.IsVoid()
	last := len(names) - 1
	// The final parameter can survive unchanged while the caller saves
	// an exact copy in a scratch register beyond the fixed prototype.
	saved := false
	if known && !def.Variadic {
		last = min(last, len(def.Params)-1)
		if last > 0 && last+1 < len(names) && !c.hasArgumentBit(names[last]) {
			saved = c.savedInput(names, last)
		}
	}
	for last > 0 && !saved && !c.hasArgumentBit(names[last]) {
		last--
	}
	if !unary && last <= 0 {
		return
	}
	path := map[core.BlockID]bool{c.current: true}
	for id := c.current; c.blocks[id] != c.entry; {
		parent := c.idom[id]
		if parent == 0 || parent == id || !c.isConverted(parent) {
			return
		}
		id = parent
		path[id] = true
	}
	// With a known unary prototype there is no later argument write
	// to reveal the forwarded first parameter.
	if unary {
		value := c.outgoingRegisterValue(c.current, "reg:"+names[0])
		if value != nil && len(c.function.Params) > 0 && value.GetId() == c.function.Params[0] {
			c.arguments |= c.argumentBitFor(names[0])
		}
		return
	}
	for i, name := range names[:last] {
		if c.hasArgumentBit(name) {
			continue
		}
		value := c.outgoingRegisterValue(c.current, "reg:"+name)
		if value == nil || i >= len(c.function.Params) || value.GetId() != c.function.Params[i] {
			return
		}
		// A parameter can be read without an SSA user when it is
		// copied to another argument register.
		used := known && !def.Variadic && last+1 == len(def.Params)
		for _, user := range value.GetUsers() {
			if block := user.GetBlock(); block != nil && path[c.lowirBySSA[block.GetId()]] {
				used = true
				break
			}
		}
		for _, other := range names[i+1 : last+1] {
			if c.hasArgumentBit(other) && c.outgoingRegisterValue(c.current, "reg:"+other) == value {
				used = true
				break
			}
		}
		if !used {
			return
		}
	}
	// Commit the forwarded prefix only when every gap is supported.
	for _, name := range names[:last] {
		c.arguments |= c.argumentBitFor(name)
	}
	if saved {
		c.arguments |= c.argumentBitFor(names[last])
		// End the captured prefix before any scratch register.
		if last+1 < len(names) {
			c.arguments &^= c.argumentBitFor(names[last+1])
		}
	}
}

func (c *converter) savedInput(names []string, index int) bool {
	input := c.outgoingRegisterValue(c.current, "reg:"+names[index])
	if input == nil || index >= len(c.function.Params) || input.GetId() != c.function.Params[index] {
		return false
	}
	for _, scratch := range names[index+1:] {
		if c.hasArgumentBit(scratch) && c.outgoingRegisterValue(c.current, "reg:"+scratch) == input {
			return true
		}
	}
	return false
}

func runtimeCallRequiresArgs(name string) bool {
	switch strings.TrimPrefix(name, "__imp_") {
	case "setjmp", "_setjmp", "sigsetjmp", "__sigsetjmp",
		"longjmp", "_longjmp", "siglongjmp", "__longjmp_chk",
		"__cxa_allocate_exception", "__cxa_free_exception", "__cxa_throw", "__cxa_rethrow",
		"__cxa_begin_catch", "__cxa_end_catch", "_Unwind_Resume", "_Unwind_Resume_or_Rethrow",
		"Unwind_Resume":
		return true
	}
	return false
}

// objcMsgSendStubSelector recognizes a recovered Objective-C message-send
// stub symbol (objc_msgSend$selector) and returns the selector's colon count.
func objcMsgSendStubSelector(name string) (int, bool) {
	const marker = "objc_msgSend$"
	index := strings.Index(name, marker)
	if index < 0 {
		return 0, false
	}
	selector := name[index+len(marker):]
	if selector == "" {
		return 0, false
	}
	return strings.Count(selector, ":"), true
}

// objcMsgSendStubArgs collects the receiver and explicit method arguments of a
// call to a synthetic msgSend stub. The selector in x1 is supplied by the stub
// itself, so the explicit arguments live in x2... and must remain contiguous.
func (c *converter) objcMsgSendStubArgs(colons int) []ssa.Value {
	names := c.argumentRegisters()
	indices := []int{0}
	for index := 1; index <= colons && index+1 < len(names); index++ {
		indices = append(indices, index+1)
	}
	args := make([]ssa.Value, 0, len(indices))
	for _, index := range indices {
		if index < 32 {
			c.arguments &^= uint32(1) << uint(index)
		}
		args = append(args, c.registerValue(c.registerView(names[index], 0)))
	}
	c.clearUnconsumedAfterCall("", names, 0)
	c.xmmArguments = 0
	return args
}

// variadicFormatSpec counts the trailing arguments required by a constant
// printf-family format string. It returns fixed, extra, ok.
func variadicFormatSpec(calleeName string, args []ssa.Value, stringAt func(uint64) (string, bool)) (int, int, bool) {
	def, ok := funcdefs.Lookup(calleeName)
	if !ok || !def.Variadic || len(def.Params) == 0 || len(args) < len(def.Params) {
		return 0, 0, false
	}
	fmtIndex := -1
	for i, param := range def.Params {
		name := strings.ToLower(param.Name)
		if name == "format" || name == "fmt" {
			fmtIndex = i
			break
		}
	}
	if fmtIndex < 0 {
		return 0, 0, false
	}
	format, ok := resolveFormatStringValue(args[fmtIndex], stringAt, make(map[int64]bool), 0)
	if !ok {
		return 0, 0, false
	}
	return len(def.Params), formatSpecifierArgs(format), true
}

func resolveFormatStringValue(value ssa.Value, stringAt func(uint64) (string, bool), visiting map[int64]bool, depth int) (string, bool) {
	if value == nil || depth > 12 {
		return "", false
	}
	if cast, ok := ssa.ToTypeCast(value); ok {
		inner, _ := value.GetFunc().GetValueById(cast.Value)
		return resolveFormatStringValue(inner, stringAt, visiting, depth+1)
	}
	if ci, ok := ssa.ToConstInst(value); ok && ci != nil {
		if text, ok := ci.GetRawValue().(string); ok {
			return text, true
		}
	}
	if phi, ok := ssa.ToPhi(value); ok && phi != nil {
		id := phi.GetId()
		if visiting[id] {
			return "", false
		}
		visiting[id] = true
		defer delete(visiting, id)
		var found string
		for _, edge := range phi.Edge {
			incoming, _ := phi.GetFunc().GetValueById(edge)
			text, ok := resolveFormatStringValue(incoming, stringAt, visiting, depth+1)
			if !ok {
				continue
			}
			if found != "" && found != text {
				return "", false
			}
			found = text
		}
		if found != "" {
			return found, true
		}
	}
	if stringAt == nil {
		return "", false
	}
	address, ok := resolveConstantIntegerValue(value, visiting, depth)
	if !ok {
		return "", false
	}
	return stringAt(uint64(address))
}

func resolveConstantIntegerValue(value ssa.Value, visiting map[int64]bool, depth int) (int64, bool) {
	if value == nil || depth > 12 {
		return 0, false
	}
	if cast, ok := ssa.ToTypeCast(value); ok {
		inner, _ := value.GetFunc().GetValueById(cast.Value)
		return resolveConstantIntegerValue(inner, visiting, depth+1)
	}
	if ci, ok := ssa.ToConstInst(value); ok && ci != nil {
		return constInteger(ci)
	}
	if phi, ok := ssa.ToPhi(value); ok && phi != nil {
		id := phi.GetId()
		if visiting[id] {
			return 0, false
		}
		visiting[id] = true
		defer delete(visiting, id)
		var found int64
		have := false
		for _, edge := range phi.Edge {
			incoming, _ := phi.GetFunc().GetValueById(edge)
			number, ok := resolveConstantIntegerValue(incoming, visiting, depth+1)
			if !ok {
				continue
			}
			if have && number != found {
				return 0, false
			}
			found, have = number, true
		}
		if have {
			return found, true
		}
	}
	if bin, ok := ssa.ToBinOp(value); ok && bin != nil {
		leftVal, _ := value.GetFunc().GetValueById(bin.X)
		rightVal, _ := value.GetFunc().GetValueById(bin.Y)
		left, okL := resolveConstantIntegerValue(leftVal, visiting, depth+1)
		right, okR := resolveConstantIntegerValue(rightVal, visiting, depth+1)
		if !okL || !okR {
			return 0, false
		}
		ul, ur := uint64(left), uint64(right)
		switch bin.Op {
		case ssa.OpAdd:
			return int64(ul + ur), true
		case ssa.OpSub:
			return int64(ul - ur), true
		case ssa.OpOr:
			return int64(ul | ur), true
		case ssa.OpAnd:
			return int64(ul & ur), true
		case ssa.OpXor:
			return int64(ul ^ ur), true
		case ssa.OpShl:
			return int64(ul << (ur & 63)), true
		case ssa.OpShr:
			return int64(ul >> (ur & 63)), true
		case ssa.OpMul:
			return int64(ul * ur), true
		}
	}
	return 0, false
}

func formatSpecifierArgs(format string) int {
	count := 0
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			continue
		}
		i++
		if i >= len(format) {
			break
		}
		if format[i] == '%' {
			continue
		}
		extra := 0
		end := -1
		for j := i; j < len(format); j++ {
			ch := format[j]
			switch ch {
			case '-', '+', ' ', '#', '0', '\'':
				continue
			case '*':
				extra++
				continue
			case 'h', 'l', 'L', 'j', 'z', 't', 'q':
				continue
			}
			if ch >= '0' && ch <= '9' {
				continue
			}
			if ch == '.' {
				continue
			}
			if ch == '$' {
				continue
			}
			if ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' {
				if ch == 'm' {
					count += extra
				} else {
					count += extra + 1
				}
				end = j
			}
			break
		}
		if end >= 0 {
			i = end
		}
	}
	return count
}

func (c *converter) lookupStackArg(spOff int64, callerBase int64, slot int, slotSize int64) (ssa.Value, bool) {
	if c.blockSPKnown {
		if v, ok := c.blockStackArgs[c.blockSPDelta+int64(slot)*slotSize]; ok && v != nil {
			return v, true
		}
	}
	if v, ok := c.win64StackArgs[spOff+callerBase+int64(slot)*slotSize]; ok && v != nil {
		return v, true
	}
	return nil, false
}

func (c *converter) recoverAArch64FormatStackArgs(calleeName string, args []ssa.Value) []ssa.Value {
	if c.facts.Registers.Naming != core.RegisterNamingAArch64 || (len(c.win64StackArgs) == 0 && len(c.blockStackArgs) == 0) {
		return args
	}
	fixed, extra, formatOK := variadicFormatSpec(calleeName, args, c.stringAt)
	if formatOK && extra == 0 {
		return args
	}
	if !formatOK {
		def, known := funcdefs.Lookup(calleeName)
		if !known || !def.Variadic || len(def.Params) == 0 || len(args) != len(def.Params) {
			return args
		}
		fmtIndex := -1
		for i, param := range def.Params {
			name := strings.ToLower(param.Name)
			if name == "format" || name == "fmt" {
				fmtIndex = i
				break
			}
		}
		if fmtIndex < 0 {
			return args
		}
		fixed = len(def.Params)
		extra = 1
	}
	total := fixed + extra
	if formatOK && len(args) >= total {
		return args
	}
	_, callerBase, _, slotSize, abiOK := outgoingStackABI(c.facts, c.pointer, c.byteOrder)
	if !abiOK || slotSize <= 0 {
		return args
	}
	spName := c.facts.Frame.StackPointer
	if spName == "" {
		return args
	}
	spOff, haveSP := c.frameOffsetValue(c.registerValue(c.registerView(spName, 0)), 0)
	if !haveSP {
		spOff, haveSP = c.currentStaticSPOff, c.currentStaticSPOK
	}
	if !haveSP && !c.blockSPKnown {
		return args
	}
	slot := len(args) - fixed
	if slot < 0 {
		slot = 0
	}
	if !formatOK {
		// The format string was not statically resolved. Append the recorded
		// outgoing stack slots in order until the first absent slot.
		for slot < 8 {
			value, exists := c.lookupStackArg(spOff, callerBase, slot, slotSize)
			if !exists || value == nil {
				break
			}
			args = append(args, value)
			slot++
		}
		return args
	}
	for len(args) < total {
		value, exists := c.lookupStackArg(spOff, callerBase, slot, slotSize)
		if !exists || value == nil {
			break
		}
		args = append(args, value)
		slot++
	}
	return args
}

func (c *converter) captureArguments(calleeName string, directPrefix ...bool) []ssa.Value {
	c.localArgs = 0
	if args, ok := c.captureSpecialABICall(calleeName); ok {
		return args
	}
	names := c.argumentRegisters()
	// Arguments are positional: the caller fills a prefix of the argument
	// registers. A register written past a gap was written for something else, so
	// direct calls stop at the gap instead of inventing arguments in between.
	// For indirect calls (such as vtable/struct method dispatch `call [rcx+0x18]`),
	// the receiver in arg0 (rcx/rdi/x0) is often forwarded unmodified from function
	// entry while higher argument registers (rdx/r8) are written, so include up to
	// the highest written argument register.
	count := 0
	directOnly := len(directPrefix) > 0 && directPrefix[0]
	if !directOnly && calleeName == "" && !c.facts.Registers.StackArguments {
		maxWritten := -1
		for i := range names {
			if i < 32 && c.arguments&(uint32(1)<<uint(i)) != 0 {
				maxWritten = i
			}
		}
		count = maxWritten + 1
		if !c.calledInPath {
			if fwd := c.indirectForwardArity(); fwd > count {
				if fwd > len(names) {
					fwd = len(names)
				}
				count = fwd
			}
		}
	} else {
		for i := range names {
			if i >= 32 || c.arguments&(uint32(1)<<uint(i)) == 0 {
				break
			}
			count++
		}
	}
	// When a function forwards its own incoming argument registers directly to a
	// known-arity callee without writing them first (e.g. `if (!s || strlen(s) != 16)`),
	// c.arguments[r0] is false even though r0 holds live parameter p0. Consult
	// the known minimum arity and precomputed internal callee arity so the call
	// receives the forwarded register values.
	if !c.facts.Registers.StackArguments && calleeName != "" {
		if def, known := funcdefs.Lookup(calleeName); known && !def.Variadic {
			// Integer-class argument registers only cover non-float parameters.
			// A leftover return value in x0 must not become an extra argument to
			// a callee whose fixed prototype takes only floating-point parameters.
			maxInt := 0
			for _, p := range def.Params {
				if p.Type.Kind != funcdefs.Float && !p.Type.IsVoid() {
					maxInt++
				}
			}
			if maxInt < count {
				count = maxInt
			}
		}
	}
	skipUnaryClobber := false
	if c.calledInPath {
		if def, known := funcdefs.Lookup(calleeName); known && !def.Variadic && len(def.Params) == 1 && !def.Params[0].Type.IsVoid() {
			// A prior call may have clobbered the caller-saved argument register.
			skipUnaryClobber = true
		}
	}
	if !c.facts.Registers.StackArguments && calleeName != "" && !skipUnaryClobber {
		minArgs := 0
		def, knownDef := funcdefs.Lookup(calleeName)
		if knownDef && !runtimeCallRequiresArgs(calleeName) {
			// Recover trailing pointer parameters whose registers are
			// forwarded unchanged. Scalar gaps stay driven by the written
			// register prefix so a scratch write is not mistaken for an
			// argument.
			for i := len(def.Params) - 1; i >= 0; i-- {
				if def.Params[i].Type.IsPointer() {
					minArgs = i + 1
					break
				}
			}
		} else {
			minArgs = knownCalleeMinArgs(calleeName)
		}
		if ia := c.internalArity[calleeName]; ia > minArgs {
			minArgs = ia
		}
		if minArgs > count {
			if minArgs > len(names) {
				minArgs = len(names)
			}
			count = minArgs
		}
		// A variadic callee forwards later arguments in higher argument
		// registers. A bridge register (often an unchanged incoming
		// parameter such as the format pointer) is not marked written, so
		// extend through the highest written slot instead of stopping at
		// the first gap.
		if knownDef && def.Variadic && !directOnly {
			maxWritten := -1
			for i := range names {
				if i < 32 && c.arguments&(uint32(1)<<uint(i)) != 0 {
					maxWritten = i
				}
			}
			if maxWritten+1 > count {
				if maxWritten+1 > len(names) {
					maxWritten = len(names) - 1
				}
				count = maxWritten + 1
			}
		}
	}
	if count == 0 && (c.isWin64ABI() || c.facts.Registers.StackArguments || c.xmmArguments == 0) {
		c.clearUnconsumedAfterCall(calleeName, names, 0)
		c.xmmArguments = 0
		return nil
	}
	floatMask := uint8(0)
	if c.isWin64ABI() {
		if calleeName != "" {
			floatMask = c.internalWin64FloatMask[calleeName]
		} else if !c.calledInPath {
			floatMask = c.currentFuncWin64FloatMask()
		}
	}
	args := make([]ssa.Value, 0, count+8)
	for index := 0; index < count; index++ {
		name := names[index]
		regName := name
		if floatMask&(1<<uint(index)) != 0 {
			regName = xmmRegName(index)
			if index < 8 {
				c.xmmArguments &^= uint8(1) << uint(index)
			}
		} else if index < 32 {
			c.arguments &^= uint32(1) << uint(index)
		}
		args = append(args, c.registerValue(c.registerView(regName, 0)))
	}
	if !c.isWin64ABI() && !isARM32RegisterModel(c.facts.Registers) && !c.facts.Registers.StackArguments && c.xmmArguments != 0 && fpReturnRegName(c.facts.Registers) != "" &&
		!c.knownInternal[calleeName] && c.calleeMayTakeFloatArgs(calleeName) {
		maxFP := -1
		for i := 0; i < 8; i++ {
			if c.xmmArguments&(uint8(1)<<uint(i)) != 0 {
				maxFP = i
			}
		}
		for i := 0; i <= maxFP; i++ {
			if c.xmmArguments&(uint8(1)<<uint(i)) == 0 && !(i == 0 && c.hasFPArg0 && !c.calledInPath) {
				if i > 0 {
					continue
				}
				break
			}
			reg := fpArgRegName(c.facts.Registers, i)
			args = append(args, c.registerValue(c.registerView(reg, 0)))
		}
	}
	c.clearUnconsumedAfterCall(calleeName, names, count)
	c.xmmArguments = 0
	return args
}

func (c *converter) calleeMayTakeFloatArgs(calleeName string) bool {
	if calleeName == "" {
		return true
	}
	def, ok := lookupExternalDef(calleeName)
	if !ok {
		return true
	}
	if def.Variadic {
		return true
	}
	for _, p := range def.Params {
		if p.Type.Kind == funcdefs.Float {
			return true
		}
	}
	return false
}

func (c *converter) callResultConsumedAsFP(calleeName string) (core.ValueType, bool) {
	fpRet := fpReturnRegName(c.facts.Registers)
	if fpRet == "" {
		return core.ValueType{}, false
	}
	if calleeName != "" {
		if def, ok := lookupExternalDef(calleeName); ok {
			if def.Return.Kind == funcdefs.Float {
				bits := uint16(64)
				if def.Return.Bits == 32 {
					bits = 32
				}
				return core.ValueType{Kind: core.TypeFloat, Bits: bits}, true
			}
			return core.ValueType{}, false
		}
		if c.knownInternal[calleeName] {
			return core.ValueType{}, false
		}
	}
	if c.currentLowIRBlock == nil {
		return core.ValueType{}, false
	}
	retCanon := ""
	if ret := c.returnRegister(); ret != "" {
		retCanon = c.registerView(ret, 0).canonical
	}
	for i := c.currentInstIdx + 1; i < len(c.currentLowIRBlock.Instructions); i++ {
		inst := c.currentLowIRBlock.Instructions[i]
		switch inst.Kind {
		case core.OpCall, core.OpJump, core.OpBranch, core.OpSwitch, core.OpTrap, core.OpReturn:
			return core.ValueType{}, false
		case core.OpReadRegister:
			if len(inst.Operands) == 0 || inst.Operands[0].Kind != core.OperandRegister {
				continue
			}
			canon := c.registerView(inst.Operands[0].Name, inst.Operands[0].Type.Bits).canonical
			if isFPReturnReg(c.facts.Registers, canon) && inst.Operands[0].Type.Kind == core.TypeFloat {
				bits := inst.Operands[0].Type.Bits
				if bits != 32 && bits != 64 {
					bits = 64
				}
				return core.ValueType{Kind: core.TypeFloat, Bits: bits}, true
			}
			if retCanon != "" && canon == retCanon {
				return core.ValueType{}, false
			}
		case core.OpWriteRegister:
			if len(inst.Operands) == 0 || inst.Operands[0].Kind != core.OperandRegister {
				continue
			}
			canon := c.registerView(inst.Operands[0].Name, inst.Operands[0].Type.Bits).canonical
			if isFPReturnReg(c.facts.Registers, canon) || (retCanon != "" && canon == retCanon) {
				return core.ValueType{}, false
			}
		}
	}
	return core.ValueType{}, false
}

func lookupExternalDef(name string) (funcdefs.Definition, bool) {
	return funcdefs.Lookup(name)
}

func knownCalleeMinArgs(name string) int {
	base := strings.TrimPrefix(name, "__imp_")
	if strings.HasPrefix(base, "_") && !strings.HasPrefix(base, "__") {
		base = base[1:]
	}
	switch base {
	case "strlen", "malloc", "free", "puts", "atoi", "atol", "atoll", "exit",
		"fclose", "fflush", "ftell", "rewind", "feof", "ferror", "clearerr",
		"remove", "perror", "fileno", "getenv", "system", "srand", "abs", "labs", "llabs",
		"strdup", "strupr", "strlwr", "wcslen", "fgetc", "getc", "putchar",
		"toupper", "tolower", "strerror",
		"printf", "setjmp", "_setjmp",
		"__cxa_allocate_exception", "__cxa_free_exception", "__cxa_begin_catch", "_Unwind_Resume", "Unwind_Resume":
		return 1
	case "strcmp", "strcpy", "strcat", "strchr", "strrchr", "strstr", "strtok",
		"strcspn", "strspn", "strpbrk", "stricmp", "strnlen", "calloc", "realloc",
		"fopen", "fputs", "fputc", "putc", "ungetc", "rename", "setbuf",
		"strtod", "strtof", "fprintf", "sprintf", "wcscmp", "wcscpy", "wcscat",
		"wcschr", "wcsrchr", "wcsstr", "wcsicmp", "fputws",
		"sigsetjmp", "__sigsetjmp", "longjmp", "_longjmp", "siglongjmp", "__longjmp_chk":
		return 2
	case "strncmp", "strncpy", "strncat", "strnicmp", "memcpy", "memmove", "memcmp",
		"memchr", "memset", "strtol", "strtoul", "strtoll", "strtoull", "fgets",
		"fgetws", "fseek", "snprintf", "wcsncmp", "wcsncpy", "wcsnicmp",
		"__cxa_throw":
		return 3
	case "fread", "fwrite", "qsort", "setvbuf", "vsnprintf", "vsnwprintf":
		return 4
	}
	if def, ok := lookupExternalDef(name); ok && len(def.Params) > 0 {
		return len(def.Params)
	}
	if strings.HasPrefix(name, "_Z") || strings.HasPrefix(name, "__Z") {
		if count, simpleABI, ok := symbol.ExplicitParameterCount(name); ok && simpleABI {
			if symbol.IsConstOrRefQualifiedMethod(name) {
				count++
			}
			if count > 0 {
				return count
			}
		}
	}
	return 0
}

// isArgumentRegister reports whether one register carries a call argument. The
// list comes from the ABI facts, so a target whose argument registers are not
// r0..r3 and rdi..r9 still captures them.
func (c *converter) isArgumentRegister(name string) bool {
	if name == "" {
		return false
	}
	for _, candidate := range c.argumentRegisters() {
		if c.registerView(candidate, 0).canonical == name {
			return true
		}
	}
	return false
}

// argumentIndex returns the position of a register in the target ABI.
func (c *converter) argumentIndex(name string) int {
	if name == "" {
		return -1
	}
	for i, candidate := range c.abi.args {
		if candidate == name {
			return i
		}
	}
	return -1
}

// externFunction supplies a target for a direct call. The stub has no body and
// is skipped by text renderers; the call instruction itself is a real Call.
func (c *converter) externFunction(name string) ssa.Value {
	if name == "" {
		name = "unknown_call"
	}
	if function, ok := c.functions[name]; ok {
		return function
	}
	if existing, ok := c.program.Funcs.Get(name); ok {
		c.functions[name] = existing
		return existing
	}
	function := c.program.NewFunction(name)
	function.SetExtern(true)
	c.functions[name] = function
	return function
}

func syscallHelperName(intrinsic string) string {
	switch intrinsic {
	case "x86.syscall":
		return "__reify_syscall_x86_64"
	case "x86.int80":
		return "__reify_syscall_x86_32"
	case "ppc.sc":
		return "__reify_syscall_ppc"
	case "arm64.svc", "riscv.ecall", "loong64.syscall":
		return "__reify_syscall_linux_generic64"
	case "riscv.ecall32":
		return "__reify_syscall_linux_generic32"
	case "arm.svc":
		return "__reify_syscall_arm_eabi"
	case "mips.syscall":
		return "__reify_syscall_mips32"
	case "mips64.syscall":
		return "__reify_syscall_mips64"
	case "s390x.svc":
		return "__reify_syscall_s390x"
	default:
		return ""
	}
}

type flagInfo struct {
	name     string
	operands []core.ValueID
	prev     ssa.Value
}

func (c *converter) emitIntrinsic(instruction core.Instruction) {
	name := "intrinsic"
	if len(instruction.Operands) > 0 && instruction.Operands[0].Kind == core.OperandSymbol {
		name = instruction.Operands[0].Name
	}
	// A SIMD move to or from memory carries struct-field byte-range evidence:
	// the generic lifter keeps it as an intrinsic, so without this the
	// accessed fields are invisible to struct recovery.
	if width, ok := simdMoveWidth(name); ok {
		if c.emitSIMDStore(instruction, width) {
			return
		}
		c.emitSIMDLoad(instruction, width)
	}
	if strings.HasPrefix(name, "__reify_eh_") {
		target := c.externFunction(name)
		var args []ssa.Value
		for _, op := range instruction.Operands[1:] {
			if v := c.operandValue(op); v != nil {
				args = append(args, v)
			}
		}
		call := c.builder.EmitCall(c.builder.NewCall(target, args))
		if call != nil {
			if len(instruction.Results) > 0 {
				call.SetType(c.typeFor(instruction.Results[0].Type))
				c.setResult(instruction, call)
			}
			c.anchor = call
		}
		return
	}
	if strings.HasPrefix(name, "vec.") {
		if c.emitVecIntrinsic(name, instruction) {
			return
		}
	}
	if len(instruction.Results) == 0 {
		if !core.InstructionHasObservableEffect(instruction) {
			return
		}
		// Preserve resultless side-effecting intrinsics (fences, REP/bulk ops,
		// volatile/memory-writing/trapping intrinsics) as anchored SSA calls
		// and conservatively invalidate potentially affected memory partitions.
		if instruction.Effects&(core.EffectWriteMemory|core.EffectCall|core.EffectVolatile|core.EffectUnknown) != 0 {
			c.invalidatePartition(memorySlotOther)
			c.invalidatePartition(memorySlotConstant)
			if c.frameAddressEscapes || instruction.Effects&(core.EffectWriteMemory|core.EffectVolatile|core.EffectUnknown) != 0 {
				c.invalidatePartition(memorySlotFrame)
			}
		}
		var args []ssa.Value
		for _, op := range instruction.Operands[1:] {
			if v := c.operandValue(op); v != nil {
				args = append(args, v)
			}
		}
		calleeName := "__reify_intrinsic_" + sanitizeIntrinsicSymbol(name)
		if call := c.builder.EmitCall(c.builder.NewCall(c.externFunction(calleeName), args)); call != nil {
			c.anchor = call
		}
		return
	}
	if flags, ok := flagSymbolName(name); ok {
		info := flagInfo{name: flags}
		if flagsReg := c.facts.Registers.Flags; flagsReg != "" {
			if flagsCanon := c.registerView(flagsReg, 0).canonical; flagsCanon != "" {
				if prev := c.outgoingRegisterValue(c.current, "reg:"+flagsCanon); prev != nil {
					info.prev = prev
				}
			}
		}
		for _, operand := range instruction.Operands[1:] {
			if operand.Kind == core.OperandValue {
				info.operands = append(info.operands, operand.Value)
			}
		}
		marker := c.opaqueValue(name, instruction)
		c.setResult(instruction, marker)
		if marker != nil {
			c.flags[marker.GetId()] = info
		}
		return
	}
	if name == "x86.flag.cf" {
		if condition := c.conditionValue("b", instruction); condition != nil {
			c.setResult(instruction, condition)
			return
		}
	}
	if conditionCode, ok := conditionSymbolName(name); ok {
		if condition := c.conditionValue(conditionCode, instruction); condition != nil {
			c.setResult(instruction, condition)
			return
		}
	}
	if strings.HasPrefix(name, "fp.") {
		if c.emitFPIntrinsic(name, instruction) {
			return
		}
	}
	// A segment base is not an integer. Keep its name as a symbolic marker and
	// add the lowir offset, so the renderer can print the segment base instead
	// of the string length an opaque string-to-number cast would produce.
	if callee := syscallHelperName(name); callee != "" {
		if len(instruction.Operands) == 8 {
			args := make([]ssa.Value, 0, 7)
			for _, op := range instruction.Operands[1:] {
				val := c.operandValue(op)
				if val == nil {
					args = nil
					break
				}
				args = append(args, val)
			}
			if len(args) == 7 {
				if call := c.builder.EmitCall(c.builder.NewCall(c.externFunction(callee), args)); call != nil {
					c.setResult(instruction, call)
					return
				}
			}
		}
	}
	if name == core.TLSBaseIntrinsic || strings.HasPrefix(name, "x86.segment.") {
		var marker ssa.Value = c.newConstant(name, c.typeFor(instruction.Results[0].Type))
		if len(instruction.Operands) >= 2 && instruction.Operands[1].Kind == core.OperandValue {
			if offset := c.operandValue(instruction.Operands[1]); offset != nil {
				if sum := c.builder.EmitBinOp(ssa.OpAdd, marker, offset); sum != nil {
					marker = sum
				}
			}
		}
		c.setResult(instruction, marker)
		return
	}
	if lowered, ok := c.lowerIntrinsic(name, instruction); ok {
		keepType := lowered.GetType()
		c.setResult(instruction, lowered)
		if isSignedIntegerType(keepType) {
			lowered.SetType(keepType)
		}
		return
	}
	c.setResult(instruction, c.opaqueValue(name, instruction))
}

// flagSymbolName returns the comparison name of a flag update, for example
// flags.cmp. Every lifter writes this one namespace, so a consumer does not have
// to enumerate architecture spellings.
func flagSymbolName(symbol string) (string, bool) {
	if strings.HasPrefix(symbol, core.FlagsIntrinsicPrefix) {
		return strings.TrimPrefix(symbol, core.FlagsIntrinsicPrefix), true
	}
	return "", false
}

// conditionSymbolName returns the condition code of an architecture condition
// read, for example cond.e.
func conditionSymbolName(symbol string) (string, bool) {
	if strings.HasPrefix(symbol, core.ConditionIntrinsicPrefix) {
		return strings.TrimPrefix(symbol, core.ConditionIntrinsicPrefix), true
	}
	return "", false
}

func arm64NZCVCondition(cc string, nzcv uint64) (bool, bool) {
	n := (nzcv>>3)&1 != 0
	z := (nzcv>>2)&1 != 0
	c := (nzcv>>1)&1 != 0
	v := (nzcv)&1 != 0
	switch strings.ToLower(strings.TrimSpace(cc)) {
	case "e", "eq", "z":
		return z, true
	case "ne", "nz":
		return !z, true
	case "cs", "hs", "ae", "nb", "nc":
		return c, true
	case "cc", "lo", "b", "nae", "c":
		return !c, true
	case "mi", "s":
		return n, true
	case "pl", "ns":
		return !n, true
	case "vs", "o":
		return v, true
	case "vc", "no":
		return !v, true
	case "hi", "a", "nbe":
		return c && !z, true
	case "ls", "be", "na":
		return !c || z, true
	case "ge", "nl":
		return n == v, true
	case "lt", "l", "nge":
		return n != v, true
	case "gt", "g", "nle":
		return !z && n == v, true
	case "le", "ng":
		return z || n != v, true
	case "al", "nv":
		return true, true
	}
	return false, false
}

// A self-test of a subregister only examines those bits. Two reads of
// the same register can produce separate casts of the same input. Test
// that input once and keep the exact mask through later type refinement.
func (c *converter) narrowSelfTest(cc string, left, right ssa.Value) ssa.Value {
	if !sameRegisterInput(left, right) {
		return nil
	}
	cond, ok := core.ParseCondition(cc)
	if !ok || (cond.Op != core.CompareEQ && cond.Op != core.CompareNE) {
		return nil
	}
	width := widthOfSSAType(left.GetType())
	if width != 8 && width != 16 && width != 32 {
		return nil
	}
	base := left
	if cast, ok := ssa.ToTypeCast(left); ok {
		base, ok = cast.GetValueById(cast.Value)
		if !ok || base == nil {
			return nil
		}
	}
	mask := c.constantLiteral((uint64(1) << width) - 1)
	return c.typedBinOp(ssa.OpAnd, base, mask, integerType(64))
}

func (c *converter) conditionValue(cc string, instruction core.Instruction) ssa.Value {
	if cc == "" || len(instruction.Operands) < 2 || instruction.Operands[1].Kind != core.OperandValue {
		return nil
	}
	flags := c.operandValue(instruction.Operands[1])
	if flags == nil {
		return nil
	}
	if condVal := c.conditionFromFlagsValue(cc, flags, 0); condVal != nil {
		return condVal
	}
	if len(c.joinFlagConds) > 0 && slices.Contains(c.joinFlagConds, cc) {
		view := registerView{canonical: "flagcond:" + cc, width: 1, canonicalBits: 1}
		if merged := c.registerValue(view); merged != nil {
			return merged
		}
	}
	return nil
}

func (c *converter) conditionFromFlagsValue(cc string, flags ssa.Value, depth int) ssa.Value {
	if flags == nil || depth > 4 {
		return nil
	}
	if info, ok := c.flagInfoOf(flags); ok {
		return c.conditionFromFlagInfoDepth(cc, info, depth)
	}
	if phi, ok := flags.(*ssa.Phi); ok && phi != nil {
		return c.conditionFromFlagPhi(cc, phi, depth)
	}
	return nil
}

func (c *converter) conditionFromFlagPhi(cc string, phi *ssa.Phi, depth int) ssa.Value {
	if phi == nil || depth > 4 {
		return nil
	}
	var pending *pendingExplicitPhi
	for i := range c.explicitPhis {
		if c.explicitPhis[i].phi == phi {
			pending = &c.explicitPhis[i]
			break
		}
	}
	if pending == nil || pending.block == nil {
		return nil
	}
	block := pending.block
	if len(block.Preds) < 2 || len(block.Preds) != len(c.predsOf[pending.blockID]) {
		return nil
	}
	inst := pending.instruction
	byPred := make(map[core.BlockID]core.Operand, len(inst.Operands))
	if len(inst.Targets) == len(inst.Operands) {
		for i, predID := range inst.Targets {
			byPred[predID] = inst.Operands[i]
		}
	} else if len(inst.Operands) == len(c.predsOf[pending.blockID]) {
		for i, predID := range c.predsOf[pending.blockID] {
			byPred[predID] = inst.Operands[i]
		}
	} else {
		return nil
	}

	// Evaluate each predecessor's flag condition cleanly in the current open
	// block, and select the active arm via a constant-edge selector PHI on
	// block.Preds (avoiding mutation of already-closed predecessor blocks).
	armConds := make([]ssa.Value, 0, len(block.Preds))
	for _, predSSAID := range block.Preds {
		predLowID := c.lowirBySSA[predSSAID]
		inOp, ok := byPred[predLowID]
		if !ok || inOp.Kind != core.OperandValue {
			return nil
		}
		inVal := c.val(inOp.Value)
		if inVal == nil {
			return nil
		}
		condVal := c.conditionFromFlagsValue(cc, inVal, depth+1)
		if condVal == nil {
			return nil
		}
		armConds = append(armConds, condVal)
	}

	i1Type := c.typeFor(integerType(1))
	if len(armConds) == 2 {
		selPhi := ssa.NewPhi(block, fmt.Sprintf("flag_%s_sel_%d", sanitizeIntrinsicSymbol(cc), phi.GetId()))
		if selPhi == nil {
			return nil
		}
		selPhi.SetType(i1Type)
		cTrue := c.newConstant(int64(1), i1Type)
		cFalse := c.newConstant(int64(0), i1Type)
		if cTrue == nil || cFalse == nil {
			return nil
		}
		selPhi.Edge = []int64{cTrue.GetId(), cFalse.GetId()}
		cTrue.AddUser(selPhi)
		cFalse.AddUser(selPhi)
		block.Phis = append(block.Phis, selPhi.GetId())

		t0 := c.builder.EmitBinOp(ssa.OpAnd, selPhi, armConds[0])
		if t0 != nil {
			t0.SetType(i1Type)
		}
		notSel := c.builder.EmitBinOp(ssa.OpEq, selPhi, cFalse)
		if notSel != nil {
			notSel.SetType(i1Type)
		}
		t1 := c.builder.EmitBinOp(ssa.OpAnd, notSel, armConds[1])
		if t1 != nil {
			t1.SetType(i1Type)
		}
		res := c.builder.EmitBinOp(ssa.OpOr, t0, t1)
		if res != nil {
			res.SetType(i1Type)
		}
		return res
	}

	i64Type := c.typeFor(integerType(64))
	tagPhi := ssa.NewPhi(block, fmt.Sprintf("flag_%s_tag_%d", sanitizeIntrinsicSymbol(cc), phi.GetId()))
	if tagPhi == nil {
		return nil
	}
	tagPhi.SetType(i64Type)
	edges := make([]int64, len(armConds))
	for i := range armConds {
		k := c.newConstant(int64(i), i64Type)
		if k == nil {
			return nil
		}
		edges[i] = k.GetId()
		k.AddUser(tagPhi)
	}
	tagPhi.Edge = edges
	block.Phis = append(block.Phis, tagPhi.GetId())

	var acc ssa.Value
	for i, condVal := range armConds {
		k := c.emitConstTyped(uint64(i), i64Type)
		eq := c.builder.EmitBinOp(ssa.OpEq, tagPhi, k)
		if eq != nil {
			eq.SetType(i1Type)
		}
		term := c.builder.EmitBinOp(ssa.OpAnd, eq, condVal)
		if term != nil {
			term.SetType(i1Type)
		}
		if acc == nil {
			acc = term
		} else {
			acc = c.builder.EmitBinOp(ssa.OpOr, acc, term)
			if acc != nil {
				acc.SetType(i1Type)
			}
		}
	}
	return acc
}

func (c *converter) conditionFromFlagInfo(cc string, info flagInfo) ssa.Value {
	return c.conditionFromFlagInfoDepth(cc, info, 0)
}

func (c *converter) conditionFromFlagInfoDepth(cc string, info flagInfo, depth int) ssa.Value {
	switch info.name {
	case "cmp", "sub", "cmpwi", "cmpdi", "cmpw", "cmpd":
		if len(info.operands) < 2 {
			return nil
		}
		return c.compareCondition(cc, info.operands[0], info.operands[1])
	case "ccmp", "ccmn":
		// ARM64 CCMP/CCMN: if guard holds, evaluate cmp/cmn(left, right);
		// otherwise set NZCV directly to the 4-bit immediate flags (N:Z:C:V).
		if len(info.operands) < 4 {
			return nil
		}
		guard := c.val(info.operands[0])
		nzcvVal := c.val(info.operands[3])
		if guard == nil {
			return nil
		}
		cmpVal := c.compareConditionEx(cc, info.operands[1], info.operands[2], false, info.name == "ccmn")
		if cmpVal == nil {
			return nil
		}
		nzcvConst, okConst := ssa.ToConstInst(nzcvVal)
		if !okConst || nzcvConst == nil {
			return cmpVal
		}
		nzcv, okNum := constInteger(nzcvConst)
		if !okNum {
			return cmpVal
		}
		fallbackTrue, okCC := arm64NZCVCondition(cc, uint64(nzcv)&0xf)
		if !okCC {
			return cmpVal
		}
		if !fallbackTrue {
			// guard ? cmpVal : false  ==>  guard && cmpVal
			res := c.builder.EmitBinOp(ssa.OpAnd, guard, cmpVal)
			if res != nil {
				res.SetType(c.typeFor(integerType(1)))
			}
			return res
		}
		// guard ? cmpVal : true  ==>  (!guard) || cmpVal
		notGuard := c.builder.EmitUnOp(ssa.OpNot, guard)
		if notGuard == nil {
			return nil
		}
		notGuard.SetType(c.typeFor(integerType(1)))
		res := c.builder.EmitBinOp(ssa.OpOr, notGuard, cmpVal)
		if res != nil {
			res.SetType(c.typeFor(integerType(1)))
		}
		return res
	case "cmn":
		if len(info.operands) < 2 {
			return nil
		}
		return c.compareConditionEx(cc, info.operands[0], info.operands[1], false, true)
	case "cmplwi", "cmpldi", "cmplw", "cmpld":
		if len(info.operands) < 2 {
			return nil
		}
		return c.compareConditionEx(cc, info.operands[0], info.operands[1], true, false)
	case "fcmp":
		if len(info.operands) < 2 {
			return nil
		}
		return c.floatCompareCondition(cc, info.operands[0], info.operands[1])
	case "arm64_fcmp":
		if len(info.operands) < 2 {
			return nil
		}
		return c.arm64FloatCompareCondition(cc, info.operands[0], info.operands[1])
	case "test", "tst":
		if len(info.operands) < 2 {
			return nil
		}
		left := c.val(info.operands[0])
		right := c.val(info.operands[1])
		if left == nil || right == nil {
			return nil
		}
		if subject := c.narrowSelfTest(cc, left, right); subject != nil {
			return c.zeroCondition(cc, subject)
		}
		// A signed test checks the sign bit of the original operand, not
		// the top bit of the widened register that carries the expression.
		width := widthOfSSAType(left.GetType())
		if width == 8 || width == 16 || width == 32 {
			cond, _ := core.ParseCondition(cc)
			signCond := cond.Op == core.CompareSign || cond.Op == core.CompareNotSign
			if sameRegisterInput(left, right) {
				if !signCond {
					return c.zeroCondition(cc, left)
				}
				subject := c.builder.EmitBinOp(ssa.OpAnd, left, right)
				if subject != nil {
					if lt := left.GetType(); lt != nil && widthOfSSAType(lt) > 0 {
						subject.SetType(lt)
					}
					return c.zeroCondition(cc, subject)
				}
			}
			if signCond {
				subject := c.builder.EmitBinOp(ssa.OpAnd, left, right)
				if subject != nil {
					if lt := left.GetType(); lt != nil && widthOfSSAType(lt) > 0 {
						subject.SetType(lt)
					}
					return c.zeroCondition(cc, subject)
				}
			}
			subject := c.typedBinOp(ssa.OpAnd, left, right, integerType(width))
			return c.zeroCondition(cc, subject)
		}
		subject := c.builder.EmitBinOp(ssa.OpAnd, left, right)
		if subject != nil {
			if lt := left.GetType(); lt != nil && widthOfSSAType(lt) > 0 {
				subject.SetType(lt)
			} else if rt := right.GetType(); rt != nil && widthOfSSAType(rt) > 0 {
				subject.SetType(rt)
			}
		}
		// s390x TM/TMLL/TMLH/TMHL/TMHH condition masks: 1 = all mask bits set
		// (CC=3), 14 = not all mask bits set.
		if cc == "1" {
			return c.builder.EmitBinOp(ssa.OpEq, subject, right)
		}
		if cc == "14" {
			return c.builder.EmitBinOp(ssa.OpNotEq, subject, right)
		}
		return c.zeroCondition(cc, subject)
	case "add":
		if c.facts.Registers.Naming == core.RegisterNamingX86 {
			if cond, okCond := core.ParseCondition(cc); okCond && !cond.Signed {
				if res := c.x86AddUnsignedCondition(cond.Op, info); res != nil {
					return res
				}
			}
		}
		if len(info.operands) >= 3 {
			if cond, okCond := core.ParseCondition(cc); okCond {
				lhs := c.val(info.operands[0])
				rhs := c.val(info.operands[1])
				sum := c.val(info.operands[2])
				if lhs != nil && rhs != nil && sum != nil {
					if !cond.Signed && (cond.Op == core.CompareLT || cond.Op == core.CompareGE || cond.Op == core.CompareLE || cond.Op == core.CompareGT) {
						cf := c.orderedCompareSource(ssa.OpLt, sum, lhs, false)
						ncf := c.orderedCompareSource(ssa.OpGtEq, sum, lhs, false)
						// ARM/AArch64 ADDS sets C=1 on unsigned carry-out (wrap), opposite
						// of SUBS borrow polarity: CS/HS (CompareGE) tests C==1, CC/LO
						// (CompareLT) tests C==0, HI tests C==1 && Z==0, LS tests C==0 || Z==1.
						flagsReg := strings.ToLower(c.facts.Registers.Flags)
						isArmCarry := flagsReg == "nzcv" || flagsReg == "cpsr" || flagsReg == "apsr" ||
							c.arch == core.ArchARM || c.arch == core.ArchARM64
						op := cond.Op
						if isArmCarry {
							switch op {
							case core.CompareLT:
								op = core.CompareGE
							case core.CompareGE:
								op = core.CompareLT
							}
						}
						switch op {
						case core.CompareLT:
							return cf
						case core.CompareGE:
							return ncf
						case core.CompareLE:
							zf := c.zeroCondition("e", sum)
							cBit := cf
							if isArmCarry {
								cBit = ncf
							}
							if cBit != nil && zf != nil {
								res := c.builder.EmitBinOp(ssa.OpOr, cBit, zf)
								if res != nil {
									res.SetType(c.typeFor(integerType(1)))
								}
								return res
							}
						case core.CompareGT:
							nzf := c.zeroCondition("ne", sum)
							ncBit := ncf
							if isArmCarry {
								ncBit = cf
							}
							if ncBit != nil && nzf != nil {
								res := c.builder.EmitBinOp(ssa.OpAnd, ncBit, nzf)
								if res != nil {
									res.SetType(c.typeFor(integerType(1)))
								}
								return res
							}
						}
					}
					if res := c.arithFlagCondition(cc, lhs, rhs, sum, true); res != nil {
						return res
					}
				}
			}
		}
		if len(info.operands) == 0 {
			return nil
		}
		subject := c.val(info.operands[len(info.operands)-1])
		if subject == nil {
			return nil
		}
		return c.zeroCondition(cc, subject)
	case "inc", "dec":
		// x86 INC/DEC preserve CF from prior flags while updating ZF/SF/OF/PF.
		readMask := core.ConditionReadMask(cc)
		if readMask == core.FlagCF {
			return c.conditionFromFlagsValue(cc, info.prev, depth+1)
		}
		if len(info.operands) == 0 {
			return nil
		}
		subject := c.val(info.operands[len(info.operands)-1])
		if subject == nil {
			return nil
		}
		if readMask == (core.FlagCF | core.FlagZF) {
			cond, okCond := core.ParseCondition(cc)
			if !okCond {
				return nil
			}
			cf := c.conditionFromFlagsValue("b", info.prev, depth+1)
			zf := c.zeroCondition("e", subject)
			if cf == nil || zf == nil {
				return nil
			}
			if cond.Op == core.CompareLE {
				res := c.builder.EmitBinOp(ssa.OpOr, cf, zf)
				if res != nil {
					res.SetType(c.typeFor(integerType(1)))
				}
				return res
			}
			ncf := c.conditionFromFlagsValue("ae", info.prev, depth+1)
			nzf := c.zeroCondition("ne", subject)
			if ncf == nil || nzf == nil {
				return nil
			}
			res := c.builder.EmitBinOp(ssa.OpAnd, ncf, nzf)
			if res != nil {
				res.SetType(c.typeFor(integerType(1)))
			}
			return res
		}
		if len(info.operands) >= 3 {
			lhs := c.val(info.operands[0])
			rhs := c.val(info.operands[1])
			if lhs != nil && rhs != nil {
				if res := c.arithFlagCondition(cc, lhs, rhs, subject, info.name == "inc"); res != nil {
					return res
				}
			}
		}
		return c.zeroCondition(cc, subject)
	case "clc", "stc", "cmc":
		// CLC/STC/CMC update only CF and preserve all other status flags.
		readMask := core.ConditionReadMask(cc)
		if readMask&core.FlagCF == 0 {
			return c.conditionFromFlagsValue(cc, info.prev, depth+1)
		}
		cond, okCond := core.ParseCondition(cc)
		if !okCond {
			return nil
		}
		i1Type := c.typeFor(integerType(1))
		var cfVal, ncfVal ssa.Value
		switch info.name {
		case "clc":
			cfVal = c.emitConstTyped(0, i1Type)
			ncfVal = c.emitConstTyped(1, i1Type)
		case "stc":
			cfVal = c.emitConstTyped(1, i1Type)
			ncfVal = c.emitConstTyped(0, i1Type)
		case "cmc":
			cfVal = c.conditionFromFlagsValue("ae", info.prev, depth+1)
			ncfVal = c.conditionFromFlagsValue("b", info.prev, depth+1)
		}
		if cfVal == nil || ncfVal == nil {
			return nil
		}
		if readMask == core.FlagCF {
			if cond.Op == core.CompareLT {
				return cfVal
			}
			return ncfVal
		}
		if readMask == (core.FlagCF | core.FlagZF) {
			if cond.Op == core.CompareLE {
				zf := c.conditionFromFlagsValue("e", info.prev, depth+1)
				if zf == nil {
					return nil
				}
				res := c.builder.EmitBinOp(ssa.OpOr, cfVal, zf)
				if res != nil {
					res.SetType(i1Type)
				}
				return res
			}
			nzf := c.conditionFromFlagsValue("ne", info.prev, depth+1)
			if nzf == nil {
				return nil
			}
			res := c.builder.EmitBinOp(ssa.OpAnd, ncfVal, nzf)
			if res != nil {
				res.SetType(i1Type)
			}
			return res
		}
		return nil
	case "shl", "shr", "sar":
		// x86 shift flags when effective count > 0: CF is the last bit shifted out,
		// ZF/SF/PF reflect the shifted result.
		if len(info.operands) < 3 {
			return nil
		}
		val := c.val(info.operands[0])
		cnt := c.val(info.operands[1])
		subject := c.val(info.operands[2])
		if val == nil || cnt == nil || subject == nil {
			return nil
		}
		readMask := core.ConditionReadMask(cc)
		if readMask&core.FlagCF != 0 {
			cond, okCond := core.ParseCondition(cc)
			if !okCond {
				return nil
			}
			bits := uint16(64)
			if w, _ := c.valueWidth(val); w > 0 && w <= 64 {
				bits = w
			}
			uType := integerType(bits)
			ssaUType := c.typeFor(uType)
			uVal := c.normalizeUnsigned(val, bits)
			uCnt := c.normalizeUnsigned(cnt, bits)
			var shiftAmt ssa.Value
			if info.name == "shl" {
				diff := c.typedBinOp(ssa.OpSub, c.emitConstTyped(uint64(bits), ssaUType), uCnt, uType)
				shiftAmt = c.typedBinOp(ssa.OpAnd, diff, c.emitConstTyped(uint64(bits-1), ssaUType), uType)
			} else {
				diff := c.typedBinOp(ssa.OpSub, uCnt, c.emitConstTyped(1, ssaUType), uType)
				shiftAmt = c.typedBinOp(ssa.OpAnd, diff, c.emitConstTyped(uint64(bits-1), ssaUType), uType)
			}
			shifted := c.typedBinOp(ssa.OpShr, uVal, shiftAmt, uType)
			bit := c.typedBinOp(ssa.OpAnd, shifted, c.emitConstTyped(1, ssaUType), uType)
			zero := c.emitConstTyped(0, ssaUType)
			if readMask == core.FlagCF {
				if cond.Op == core.CompareLT {
					return c.builder.EmitBinOp(ssa.OpNotEq, bit, zero)
				}
				return c.builder.EmitBinOp(ssa.OpEq, bit, zero)
			}
			if readMask == (core.FlagCF | core.FlagZF) {
				i1Type := c.typeFor(integerType(1))
				if cond.Op == core.CompareLE {
					cf := c.builder.EmitBinOp(ssa.OpNotEq, bit, zero)
					zf := c.zeroCondition("e", subject)
					if cf != nil && zf != nil {
						res := c.builder.EmitBinOp(ssa.OpOr, cf, zf)
						if res != nil {
							res.SetType(i1Type)
						}
						return res
					}
				} else {
					ncf := c.builder.EmitBinOp(ssa.OpEq, bit, zero)
					nzf := c.zeroCondition("ne", subject)
					if ncf != nil && nzf != nil {
						res := c.builder.EmitBinOp(ssa.OpAnd, ncf, nzf)
						if res != nil {
							res.SetType(i1Type)
						}
						return res
					}
				}
			}
		}
		return c.zeroCondition(cc, subject)
	case "bt":
		if len(info.operands) < 2 {
			return nil
		}
		val := c.val(info.operands[0])
		idx := c.val(info.operands[1])
		if val == nil || idx == nil {
			return nil
		}
		cond, ok := core.ParseCondition(cc)
		if !ok || cond.Signed || (cond.Op != core.CompareLT && cond.Op != core.CompareGE) {
			return nil
		}
		bits := uint16(64)
		if w, _ := c.valueWidth(val); w > 0 && w <= 64 {
			bits = w
		}
		uType := integerType(bits)
		ssaUType := c.typeFor(uType)
		uVal := c.normalizeUnsigned(val, bits)
		uIdx := c.normalizeUnsigned(idx, bits)
		maskedIdx := c.typedBinOp(ssa.OpAnd, uIdx, c.emitConstTyped(uint64(bits-1), ssaUType), uType)
		shifted := c.typedBinOp(ssa.OpShr, uVal, maskedIdx, uType)
		bit := c.typedBinOp(ssa.OpAnd, shifted, c.emitConstTyped(1, ssaUType), uType)
		zero := c.emitConstTyped(0, ssaUType)
		if cond.Op == core.CompareLT {
			// CF == 1 (jb / jc / jnae)
			return c.builder.EmitBinOp(ssa.OpNotEq, bit, zero)
		}
		// CF == 0 (jae / jnb / jnc)
		return c.builder.EmitBinOp(ssa.OpEq, bit, zero)
	case "neg":
		if len(info.operands) == 0 {
			return nil
		}
		if len(info.operands) == 1 {
			// x86 unary NEG emits flags.neg(src); its flags reflect (-src), not src.
			src := c.val(info.operands[0])
			if src == nil {
				return nil
			}
			subject := c.builder.EmitUnOp(ssa.OpNeg, src)
			if subject == nil {
				return nil
			}
			if src.GetType() != nil {
				subject.SetType(src.GetType())
			}
			return c.zeroCondition(cc, subject)
		}
		subject := c.val(info.operands[len(info.operands)-1])
		if subject == nil {
			return nil
		}
		return c.zeroCondition(cc, subject)
	default:
		if len(info.operands) == 0 {
			return nil
		}
		subject := c.val(info.operands[len(info.operands)-1])
		if subject == nil {
			return nil
		}
		return c.zeroCondition(cc, subject)
	}
}

// The x86 ADD carry bit is set when the wrapped sum is below an addend.
// Compare at the instruction width even if C promotes a narrow addition.
func (c *converter) x86AddUnsignedCondition(op core.CompareOp, info flagInfo) ssa.Value {
	if len(info.operands) != 3 {
		return nil
	}
	left, okLeft := c.getVal(info.operands[0])
	sum, okSum := c.getVal(info.operands[2])
	if !okLeft || !okSum || left == nil || sum == nil {
		return nil
	}
	definition, okDef := c.defOf(info.operands[2])
	if !okDef || definition == nil || len(definition.Results) != 1 {
		return nil
	}
	bits := definition.Results[0].Type.Bits
	if bits == 0 || bits > 64 {
		return nil
	}
	var allConst func(ssa.Value) bool
	allConst = func(v ssa.Value) bool {
		if v == nil {
			return false
		}
		if _, ok := ssa.ToConstInst(v); ok {
			return true
		}
		if cast, ok := ssa.ToTypeCast(v); ok && cast != nil {
			inner, _ := c.function.GetValueById(cast.Value)
			return allConst(inner)
		}
		if bin, ok := ssa.ToBinOp(v); ok {
			x, _ := c.function.GetValueById(bin.X)
			y, _ := c.function.GetValueById(bin.Y)
			return allConst(x) && allConst(y)
		}
		return false
	}
	if allConst(left) && allConst(sum) {
		// Constant folding already narrows the generic path; keep its folded SSA.
		return nil
	}
	maskNarrow := func(v ssa.Value) ssa.Value {
		if bits >= 64 {
			return v
		}
		u64 := integerType(64)
		u64Type := c.typeFor(u64)
		wide := func(x ssa.Value) ssa.Value {
			x = c.unwrapCastsAndMask(x, bits)
			if x.GetType() != nil && widthOfSSAType(x.GetType()) < 64 {
				x = c.castType(x, u64Type)
			}
			return x
		}
		base := wide(v)
		if bin, ok := ssa.ToBinOp(base); ok && bin.Op == ssa.OpAdd {
			if x, okx := c.function.GetValueById(bin.X); okx && x != nil {
				if y, oky := c.function.GetValueById(bin.Y); oky && y != nil {
					base = c.typedBinOp(ssa.OpAdd, wide(x), wide(y), u64)
				}
			}
		} else if orig, ok := ssa.ToBinOp(v); ok && orig.Op == ssa.OpAdd {
			if x, okx := c.function.GetValueById(orig.X); okx && x != nil {
				if y, oky := c.function.GetValueById(orig.Y); oky && y != nil {
					base = c.typedBinOp(ssa.OpAdd, wide(x), wide(y), u64)
				}
			}
		}
		return c.typedBinOp(ssa.OpAnd, base, c.emitConstTyped((uint64(1)<<bits)-1, u64Type), u64)
	}
	sum = maskNarrow(sum)
	switch op {
	case core.CompareEQ:
		return c.zeroCondition("e", sum)
	case core.CompareNE:
		return c.zeroCondition("ne", sum)
	}
	left = maskNarrow(left)
	switch op {
	case core.CompareLT:
		return c.orderedCompareSource(ssa.OpLt, sum, left, false)
	case core.CompareGE:
		return c.orderedCompareSource(ssa.OpGtEq, sum, left, false)
	case core.CompareLE: // CF || ZF
		carry := c.orderedCompareSource(ssa.OpLt, sum, left, false)
		return c.builder.EmitBinOp(ssa.OpOr, carry, c.zeroCondition("e", sum))
	case core.CompareGT: // !CF && !ZF
		noCarry := c.orderedCompareSource(ssa.OpGtEq, sum, left, false)
		return c.builder.EmitBinOp(ssa.OpAnd, noCarry, c.zeroCondition("ne", sum))
	}
	return nil
}

// emitBinOp emits one binary operation, folding it when both operands are
// already constants. A target writes an address in pieces, and some of those
// pieces only become constant after the entry registers are bound; folding here
// is what collapses the chain into one address the renderer can name.
func (c *converter) emitBinOp(op ssa.BinaryOpcode, left, right ssa.Value) ssa.Value {
	if value, ok := c.foldBinOp(op, left, right); ok {
		return value
	}
	return c.builder.EmitBinOp(op, left, right)
}

func ssaTypeBits(t ssa.Type) uint16 {
	if t == nil {
		return 0
	}
	switch t.String() {
	case "i8", "int8", "u8", "uint8":
		return 8
	case "i16", "int16", "u16", "uint16":
		return 16
	case "i32", "int32", "u32", "uint32", "ptr32":
		return 32
	case "i64", "int64", "u64", "uint64", "ptr64":
		return 64
	}
	return 0
}

// unwrapConstInt unwraps same-width integer/pointer TypeCast wrappers around a
// constant so address arithmetic like `call $+5; pop rax; add rax, delta` folds
// to a single constant address.
func (c *converter) unwrapConstInt(val ssa.Value) (int64, bool) {
	cur := val
	for depth := 0; depth < 4 && cur != nil; depth++ {
		if k, ok := ssa.ToConstInst(cur); ok {
			return constInteger(k)
		}
		cast, ok := ssa.ToTypeCast(cur)
		if !ok || cast == nil || c.function == nil {
			break
		}
		dstBits := ssaTypeBits(cur.GetType())
		inner, ok := c.function.GetValueById(cast.Value)
		if !ok || inner == nil {
			break
		}
		srcBits := ssaTypeBits(inner.GetType())
		if dstBits == 0 || srcBits == 0 || dstBits != srcBits {
			break
		}
		cur = inner
	}
	return 0, false
}

// linearAddSubForm describes a linear constant offset chain over one base
// value: ((base ± c1) ± c2) ± ... . hops counts the folded Add/Sub layers.
type linearAddSubForm struct {
	base ssa.Value
	disp int64
	hops int
}

func wrapSignedWidth(value int64, bits uint16) int64 {
	if bits > 0 && bits < 64 {
		shift := uint(64 - bits)
		return int64(uint64(value)<<shift) >> shift
	}
	return value
}

func pointerishSSAType(typ ssa.Type) bool {
	if typ == nil {
		return false
	}
	if typ.GetTypeKind() == ssa.PointerKind {
		return true
	}
	return strings.HasPrefix(typ.String(), "ptr")
}

func (c *converter) linearFormOf(value ssa.Value, bits uint16, depth int) (linearAddSubForm, bool) {
	if value == nil || depth > 8 {
		return linearAddSubForm{}, false
	}
	if pointerishSSAType(value.GetType()) {
		return linearAddSubForm{base: value}, true
	}
	bin, ok := ssa.ToBinOp(value)
	if !ok || bin == nil || (bin.Op != ssa.OpAdd && bin.Op != ssa.OpSub) || c.function == nil {
		return linearAddSubForm{base: value}, true
	}
	if valueBits := ssaTypeBits(value.GetType()); valueBits != 0 && bits != 0 && valueBits != bits {
		return linearAddSubForm{base: value}, true
	}
	x, _ := c.function.GetValueById(bin.X)
	y, _ := c.function.GetValueById(bin.Y)
	if x == nil || y == nil {
		return linearAddSubForm{base: value}, true
	}
	if delta, ok := constIntegerValue(y); ok {
		form, ok := c.linearFormOf(x, bits, depth+1)
		if !ok {
			return linearAddSubForm{}, false
		}
		if bin.Op == ssa.OpSub {
			form.disp -= delta
		} else {
			form.disp += delta
		}
		form.disp = wrapSignedWidth(form.disp, bits)
		form.hops++
		return form, true
	}
	if bin.Op == ssa.OpAdd {
		if delta, ok := constIntegerValue(x); ok {
			form, ok := c.linearFormOf(y, bits, depth+1)
			if !ok {
				return linearAddSubForm{}, false
			}
			form.disp = wrapSignedWidth(form.disp+delta, bits)
			form.hops++
			return form, true
		}
	}
	return linearAddSubForm{base: value}, true
}

// foldLinearOffsetChain folds a chain of at least two constant pointer/integer
// offset additions into a single base ± constant step. Single-step operations
// are left untouched so the emitted expression keeps its original base name.
func (c *converter) foldLinearOffsetChain(op ssa.BinaryOpcode, left, right ssa.Value, bits uint16) (ssa.Value, bool) {
	var form linearAddSubForm
	var delta int64
	if d, ok := constIntegerValue(right); ok {
		f, ok := c.linearFormOf(left, bits, 0)
		if !ok || f.hops < 1 || f.base == nil {
			return nil, false
		}
		form, delta = f, d
	} else if op == ssa.OpAdd {
		d, ok := constIntegerValue(left)
		if !ok {
			return nil, false
		}
		f, ok := c.linearFormOf(right, bits, 0)
		if !ok || f.hops < 1 || f.base == nil {
			return nil, false
		}
		form, delta = f, d
	} else {
		return nil, false
	}
	if op == ssa.OpSub {
		form.disp -= delta
	} else {
		form.disp += delta
	}
	form.disp = wrapSignedWidth(form.disp, bits)
	typ := c.typeFor(integerType(bits))
	var result ssa.Value
	if form.disp == 0 {
		if baseBits := ssaTypeBits(form.base.GetType()); baseBits == 0 || baseBits == bits {
			result = form.base
		}
	}
	if result == nil {
		var opcode ssa.BinaryOpcode = ssa.OpAdd
		constVal := form.disp
		if constVal < 0 {
			opcode = ssa.OpSub
			if constVal == int64(-1)<<63 {
				return nil, false
			}
			constVal = -constVal
		}
		constant := c.newConstant(constVal, typ)
		if constant == nil {
			return nil, false
		}
		result = c.builder.EmitBinOp(opcode, form.base, constant)
		if result == nil {
			return nil, false
		}
	}
	return result, true
}

// foldBinOp computes one operation on two constant operands.
func (c *converter) foldBinOp(op ssa.BinaryOpcode, left, right ssa.Value) (ssa.Value, bool) {
	a, ok := c.unwrapConstInt(left)
	if !ok {
		return nil, false
	}
	b, ok := c.unwrapConstInt(right)
	if !ok {
		return nil, false
	}
	var result int64
	switch op {
	case ssa.OpAdd:
		result = a + b
	case ssa.OpSub:
		result = a - b
	case ssa.OpMul:
		result = a * b
	case ssa.OpAnd:
		result = a & b
	case ssa.OpOr:
		result = a | b
	case ssa.OpXor:
		result = a ^ b
	case ssa.OpShl:
		if b < 0 || b >= 64 {
			return nil, false
		}
		result = a << uint(b)
	case ssa.OpShr:
		if b < 0 || b >= 64 {
			return nil, false
		}
		result = int64(uint64(a) >> uint(b))
	default:
		return nil, false
	}
	value := c.builder.EmitConstInst(result)
	if value == nil {
		return nil, false
	}
	if left != nil {
		value.SetType(left.GetType())
	}
	return value, true
}

// constInteger reads the integer payload of one constant.
func constInteger(constant *ssa.ConstInst) (int64, bool) {
	var value int64
	switch raw := constant.GetRawValue().(type) {
	case int64:
		value = raw
	case int:
		value = int64(raw)
	case uint64:
		value = int64(raw)
	case uint32:
		value = int64(raw)
	default:
		return 0, false
	}
	if typ := constant.GetType(); typ != nil && strings.HasSuffix(typ.String(), "32") {
		value = int64(int32(value))
	}
	return value, true
}

// compareCondition turns one architecture condition code into a comparison of the
// two operands the flags value was computed from.
func (c *converter) compareCondition(cc string, leftID, rightID core.ValueID) ssa.Value {
	return c.compareConditionEx(cc, leftID, rightID, false, false)
}

func (c *converter) compareConditionEx(cc string, leftID, rightID core.ValueID, forceUnsigned, negateRight bool) ssa.Value {
	left := c.val(leftID)
	right := c.val(rightID)
	if left == nil || right == nil {
		return nil
	}
	if negateRight {
		neg := c.builder.EmitUnOp(ssa.OpNeg, right)
		if neg == nil {
			return nil
		}
		if right.GetType() != nil {
			neg.SetType(right.GetType())
		}
		right = neg
	}
	condition, ok := core.ParseCondition(cc)
	if !ok {
		return nil
	}
	if !condition.IsRelational() {
		bits := uint16(64)
		if w, _ := c.valueWidth(left); w > 0 && w <= 64 {
			bits = w
		} else if w, _ := c.valueWidth(right); w > 0 && w <= 64 {
			bits = w
		}
		uType := integerType(bits)
		uLeft := c.normalizeUnsigned(left, bits)
		origRight := c.val(rightID)
		uRight := c.normalizeUnsigned(origRight, bits)
		var res ssa.Value
		if negateRight {
			res = c.typedBinOp(ssa.OpAdd, uLeft, uRight, uType)
		} else {
			res = c.typedBinOp(ssa.OpSub, uLeft, uRight, uType)
		}
		if res == nil {
			return nil
		}
		return c.arithFlagCondition(cc, uLeft, uRight, res, negateRight)
	}
	signed := condition.Signed && !forceUnsigned
	switch condition.Op {
	case core.CompareEQ:
		return c.builder.EmitBinOp(ssa.OpEq, left, right)
	case core.CompareNE:
		return c.builder.EmitBinOp(ssa.OpNotEq, left, right)
	case core.CompareLT:
		return c.orderedCompareSource(ssa.OpLt, left, right, signed)
	case core.CompareLE:
		return c.orderedCompareSource(ssa.OpLtEq, left, right, signed)
	case core.CompareGT:
		return c.orderedCompareSource(ssa.OpGt, left, right, signed)
	case core.CompareGE:
		return c.orderedCompareSource(ssa.OpGtEq, left, right, signed)
	}
	return nil
}

// arithFlagCondition computes SF, OF, PF, and signed relational predicates from
// (lhs, rhs, result) of an addition (isAdd=true) or subtraction (isAdd=false).
func (c *converter) arithFlagCondition(cc string, lhs, rhs, result ssa.Value, isAdd bool) ssa.Value {
	cond, ok := core.ParseCondition(cc)
	if !ok || lhs == nil || rhs == nil || result == nil {
		return nil
	}
	bits := uint16(64)
	if w, _ := c.valueWidth(result); w > 0 && w <= 64 {
		bits = w
	} else if w, _ := c.valueWidth(lhs); w > 0 && w <= 64 {
		bits = w
	}
	uType := integerType(bits)
	ssaUType := c.typeFor(uType)
	uLhs := c.normalizeUnsigned(lhs, bits)
	uRhs := c.normalizeUnsigned(rhs, bits)
	uRes := c.normalizeUnsigned(result, bits)
	signMask := c.emitConstTyped(uint64(1)<<(bits-1), ssaUType)
	zero := c.emitConstTyped(0, ssaUType)
	i1Type := c.typeFor(integerType(1))

	computeSFBit := func() ssa.Value {
		return c.typedBinOp(ssa.OpAnd, uRes, signMask, uType)
	}
	computeOFBit := func() ssa.Value {
		var expr ssa.Value
		if isAdd {
			a := c.typedBinOp(ssa.OpXor, uLhs, uRes, uType)
			b := c.typedBinOp(ssa.OpXor, uRhs, uRes, uType)
			expr = c.typedBinOp(ssa.OpAnd, a, b, uType)
		} else {
			a := c.typedBinOp(ssa.OpXor, uLhs, uRhs, uType)
			b := c.typedBinOp(ssa.OpXor, uLhs, uRes, uType)
			expr = c.typedBinOp(ssa.OpAnd, a, b, uType)
		}
		return c.typedBinOp(ssa.OpAnd, expr, signMask, uType)
	}

	switch cond.Op {
	case core.CompareEQ:
		return c.builder.EmitBinOp(ssa.OpEq, uRes, zero)
	case core.CompareNE:
		return c.builder.EmitBinOp(ssa.OpNotEq, uRes, zero)
	case core.CompareSign:
		return c.builder.EmitBinOp(ssa.OpNotEq, computeSFBit(), zero)
	case core.CompareNotSign:
		return c.builder.EmitBinOp(ssa.OpEq, computeSFBit(), zero)
	case core.CompareOverflow:
		return c.builder.EmitBinOp(ssa.OpNotEq, computeOFBit(), zero)
	case core.CompareNotOverflow:
		return c.builder.EmitBinOp(ssa.OpEq, computeOFBit(), zero)
	case core.CompareParity:
		return c.parityCondition(uRes, true)
	case core.CompareNotParity:
		return c.parityCondition(uRes, false)
	case core.CompareLT, core.CompareGE, core.CompareLE, core.CompareGT:
		if !cond.Signed {
			return nil
		}
		sfXorOf := c.typedBinOp(ssa.OpXor, computeSFBit(), computeOFBit(), uType)
		switch cond.Op {
		case core.CompareLT:
			return c.builder.EmitBinOp(ssa.OpNotEq, sfXorOf, zero)
		case core.CompareGE:
			return c.builder.EmitBinOp(ssa.OpEq, sfXorOf, zero)
		case core.CompareLE:
			zf := c.builder.EmitBinOp(ssa.OpEq, uRes, zero)
			lt := c.builder.EmitBinOp(ssa.OpNotEq, sfXorOf, zero)
			res := c.builder.EmitBinOp(ssa.OpOr, zf, lt)
			if res != nil {
				res.SetType(i1Type)
			}
			return res
		case core.CompareGT:
			nzf := c.builder.EmitBinOp(ssa.OpNotEq, uRes, zero)
			ge := c.builder.EmitBinOp(ssa.OpEq, sfXorOf, zero)
			res := c.builder.EmitBinOp(ssa.OpAnd, nzf, ge)
			if res != nil {
				res.SetType(i1Type)
			}
			return res
		}
	}
	return nil
}

// parityCondition computes x86 PF (even parity of the low 8 bits of subject).
func (c *converter) parityCondition(subject ssa.Value, wantEven bool) ssa.Value {
	if subject == nil {
		return nil
	}
	u8 := integerType(8)
	ssaU8 := c.typeFor(u8)
	b := c.normalizeUnsigned(subject, 8)
	b = c.typedBinOp(ssa.OpXor, b, c.typedBinOp(ssa.OpShr, b, c.emitConstTyped(4, ssaU8), u8), u8)
	b = c.typedBinOp(ssa.OpXor, b, c.typedBinOp(ssa.OpShr, b, c.emitConstTyped(2, ssaU8), u8), u8)
	b = c.typedBinOp(ssa.OpXor, b, c.typedBinOp(ssa.OpShr, b, c.emitConstTyped(1, ssaU8), u8), u8)
	lsb := c.typedBinOp(ssa.OpAnd, b, c.emitConstTyped(1, ssaU8), u8)
	zero := c.emitConstTyped(0, ssaU8)
	if wantEven {
		return c.builder.EmitBinOp(ssa.OpEq, lsb, zero)
	}
	return c.builder.EmitBinOp(ssa.OpNotEq, lsb, zero)
}

// zeroCondition turns one condition code into a comparison against zero. A target
// that tests one operand instead of comparing two reaches this form.
func (c *converter) zeroCondition(cc string, subject ssa.Value) ssa.Value {
	if subject == nil {
		return nil
	}
	condition, ok := core.ParseCondition(cc)
	if !ok {
		return nil
	}
	bits := widthOfSSAType(subject.GetType())
	if bits == 0 {
		bits = 64
	}
	zero := c.newConstant(int64(0), c.typeFor(integerType(bits)))
	switch condition.Op {
	case core.CompareEQ:
		return c.builder.EmitBinOp(ssa.OpEq, subject, zero)
	case core.CompareNE:
		return c.builder.EmitBinOp(ssa.OpNotEq, subject, zero)
	case core.CompareLT:
		return c.orderedCompareSource(ssa.OpLt, subject, zero, condition.Signed)
	case core.CompareLE:
		return c.orderedCompareSource(ssa.OpLtEq, subject, zero, condition.Signed)
	case core.CompareGT:
		return c.orderedCompareSource(ssa.OpGt, subject, zero, condition.Signed)
	case core.CompareGE:
		return c.orderedCompareSource(ssa.OpGtEq, subject, zero, condition.Signed)
	case core.CompareSign, core.CompareNotSign:
		uType := integerType(bits)
		ssaUType := c.typeFor(uType)
		uSubj := c.normalizeUnsigned(subject, bits)
		signMask := c.emitConstTyped(uint64(1)<<(bits-1), ssaUType)
		masked := c.typedBinOp(ssa.OpAnd, uSubj, signMask, uType)
		uZero := c.emitConstTyped(0, ssaUType)
		if condition.Op == core.CompareSign {
			return c.builder.EmitBinOp(ssa.OpNotEq, masked, uZero)
		}
		return c.builder.EmitBinOp(ssa.OpEq, masked, uZero)
	case core.CompareOverflow:
		return c.emitConstTyped(0, c.typeFor(integerType(1)))
	case core.CompareNotOverflow:
		return c.emitConstTyped(1, c.typeFor(integerType(1)))
	case core.CompareParity:
		return c.parityCondition(subject, true)
	case core.CompareNotParity:
		return c.parityCondition(subject, false)
	}
	return nil
}

// opaqueValue represents a value whose exact semantics are not modeled. It is a
// tagged constant cast to the result type, not a call, so the marker stays
// visible in both YakSSA and source text.
func (c *converter) opaqueValue(name string, instruction core.Instruction) ssa.Value {
	if name == "" {
		name = "opaque"
	}
	marker := c.newConstant(name, ssa.CreateStringType())
	if len(instruction.Results) > 0 {
		return c.castType(marker, c.typeFor(instruction.Results[0].Type))
	}
	return marker
}

// constThroughCasts strips the width cast a call argument carries, so the
// heap size evaluator sees the constant literal. The caller widens an int
// argument to size_t before the call; without this step malloc(64) records the
// pointer width as its capacity.
func constThroughCasts(value ssa.Value) ssa.Value {
	for depth := 0; depth < 8 && value != nil; depth++ {
		if _, ok := ssa.ToConstInst(value); ok {
			return value
		}
		cast, ok := ssa.ToTypeCast(value)
		if !ok {
			return value
		}
		inner, ok := cast.GetValueById(cast.Value)
		if !ok || inner == nil {
			return value
		}
		value = inner
	}
	return value
}

func canonicalAllocatorName(raw string) string {
	name := strings.ToLower(strings.TrimSpace(raw))
	if at := strings.IndexByte(name, '@'); at >= 0 {
		name = name[:at]
	}
	name = strings.TrimSuffix(name, ".plt")
	name = strings.TrimPrefix(name, "__imp_")
	name = strings.TrimPrefix(name, "imp.")
	name = strings.TrimLeft(name, "_")
	return name
}

func (c *converter) markCallMemory(target, call ssa.Value, args []ssa.Value) {
	prog := c.builder.GetProgram()
	if prog == nil || call == nil {
		return
	}
	rawName := ""
	if target != nil {
		rawName = strings.ToLower(target.GetName())
	}
	base := canonicalAllocatorName(rawName)
	switch {
	case base == "malloc" || rawName == "operator new" || rawName == "operator new[]" ||
		base == "znwm" || base == "znwj" || base == "znam" || base == "znaj":
		var sizeExpr ssa.Value
		if len(args) > 0 {
			sizeExpr = args[0]
		}
		ssa.MarkHeapAllocWithSize(call, constThroughCasts(sizeExpr), 1, false)
	case base == "calloc":
		var sizeExpr ssa.Value
		elemSize := int64(0)
		if len(args) >= 2 {
			sizeExpr = args[0]
			if n, ok := ssa.EvalConstIntValue(constThroughCasts(args[1])); ok && n > 0 {
				elemSize = n
			}
		}
		ssa.MarkHeapAllocWithSize(call, constThroughCasts(sizeExpr), elemSize, true)
	case base == "realloc":
		var sizeExpr ssa.Value
		if len(args) >= 2 {
			sizeExpr = args[1]
		}
		ssa.MarkHeapAllocWithSize(call, constThroughCasts(sizeExpr), 1, false)
		if len(args) > 0 {
			ssa.MarkFree(call, args[0])
		}
	case base == "free":
		if len(args) > 0 {
			ssa.MarkFree(call, args...)
		}
	}
}

func sanitizeIntrinsicSymbol(name string) string {
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		ch := name[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' {
			b.WriteByte(ch)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "op"
	}
	return b.String()
}

func (c *converter) recordAddressPlace(operand core.Operand) {
	value := c.operandValue(operand)
	if value == nil {
		return
	}
	bin, ok := ssa.ToBinOp(value)
	if !ok || bin == nil || (bin.Op != ssa.OpAdd && bin.Op != ssa.OpSub) {
		return
	}
	prog := c.builder.GetProgram()
	if prog == nil {
		return
	}
	inst, ok := prog.GetInstructionById(bin.X)
	if !ok {
		return
	}
	base, ok := inst.(ssa.Value)
	if !ok || base == nil {
		return
	}
	// Only the right operand contributes to the displacement. The
	// left operand remains the base, even if it is itself constant.
	var delta int64
	if offset, ok := bin.GetValueById(bin.Y); ok && offset != nil {
		if n, ok := ssa.EvalConstIntValue(offset); ok {
			delta = n
		}
	}
	if bin.Op == ssa.OpSub {
		ssa.MarkObjectFact(value, ssadb.MemObjectStack, -1, 0, 0)
		ssa.RecordPtrOffset(value, base, nil, -delta, 1, true)
		return
	}
	ssa.RecordPtrOffset(value, base, nil, delta, 1, true)
}

func (c *converter) emitWidthCast(instruction core.Instruction) {
	value := c.operandValue(firstOperand(instruction.Operands))
	if value == nil || len(instruction.Results) == 0 {
		return
	}
	destination := instruction.Results[0].Type.Bits
	if destination == 0 {
		destination = widthOfSSAType(c.typeFor(instruction.Results[0].Type))
	}
	source := c.operandWidth(firstOperand(instruction.Operands), 0)
	if source == 0 {
		source = widthOfSSAType(value.GetType())
	}
	switch instruction.Kind {
	case core.OpSignExtend:
		if constant, ok := ssa.ToConstInst(value); ok {
			if number, ok := signedConstant(constant, source); ok {
				folded := c.builder.EmitConstInst(number)
				if folded != nil {
					c.setResult(instruction, folded)
					folded.SetType(c.signedTypeFor(destination))
				}
				return
			}
		}
		// The intermediate cast is what makes the target C expression sign-extend:
		// (int64_t)(int32_t)x keeps the sign bit, (int64_t)x on a uint32_t does not.
		value = c.castType(value, c.signedTypeFor(source))
		value = c.castType(value, c.signedTypeFor(destination))
		c.setResult(instruction, value)
		value.SetType(c.signedTypeFor(destination))
	case core.OpZeroExtend:
		if constant, ok := ssa.ToConstInst(value); ok {
			if number, ok := unsignedConstant(constant, source); ok {
				folded := c.builder.EmitConstInst(number)
				if folded != nil {
					c.setResult(instruction, folded)
					folded.SetType(c.typeFor(instruction.Results[0].Type))
				}
				return
			}
		}
		value = c.castType(value, c.typeFor(integerType(source)))
		value = c.castType(value, c.typeFor(integerType(destination)))
		c.setResult(instruction, value)
	case core.OpTruncate:
		if constant, ok := ssa.ToConstInst(value); ok {
			if number, ok := unsignedConstant(constant, destination); ok {
				folded := c.builder.EmitConstInst(number)
				if folded != nil {
					c.setResult(instruction, folded)
					folded.SetType(c.typeFor(instruction.Results[0].Type))
				}
				return
			}
		}
		value = c.castType(value, c.typeFor(instruction.Results[0].Type))
		c.setResult(instruction, value)
	default:
		c.setResult(instruction, c.castType(value, c.typeFor(instruction.Results[0].Type)))
	}
}

func (c *converter) emitTrap(instruction core.Instruction) {
	message := "trap"
	if len(instruction.Operands) > 0 && instruction.Operands[0].Kind == core.OperandSymbol {
		message = instruction.Operands[0].Name
	}
	c.builder.EmitPanic(c.builder.EmitConstInst(message))
	c.builder.EmitReturn(nil)
}

func (c *converter) applyCallMemoryEffects(target ssa.Value, call *ssa.Call, args []ssa.Value) {
	function, ok := ssa.ToFunction(target)
	if !ok || function == nil || call == nil {
		return
	}
	parameterIndex := make(map[int64]int, len(function.Params))
	for index, id := range function.Params {
		parameterIndex[id] = index
	}
	store := c.program.MemFacts()
	callFuncID, callBlockID, callOrder := ssa.InstructionCoordinates(call)
	for _, record := range store.StoresByFunc(function.GetId()) {
		index, ok := parameterIndex[record.ObjectID]
		if !ok || index >= len(args) || args[index] == nil {
			continue
		}
		places := c.program.ResolvePlaces(args[index].GetId())
		if len(places) == 0 {
			continue
		}
		for _, place := range places {
			store.RecordStore(ssa.MemStoreRecord{
				ObjectID:  place.ObjectID,
				Key:       record.Key,
				ValueID:   record.ValueID,
				SiteID:    call.GetId(),
				FuncID:    callFuncID,
				BlockID:   callBlockID,
				InstOrder: callOrder,
			})
		}
	}
}

func (c *converter) placeKeyOf(place ssa.ResolvedPlace) string {
	if place.Key != "" {
		return place.Key
	}
	for index := len(place.Path) - 1; index >= 0; index-- {
		if path := place.Path[index]; path != "" && path[0] != '@' {
			return path
		}
	}
	if len(place.Path) > 0 {
		return place.Path[len(place.Path)-1]
	}
	return ""
}

func (c *converter) recordStoreFact(operand core.Operand, value ssa.Value, anchor ssa.Value) {
	address := c.operandValue(operand)
	if address == nil || value == nil {
		return
	}
	places := c.program.ResolvePlaces(address.GetId())
	var funcID, blockID, instOrder int64
	if anchor != nil {
		funcID, blockID, instOrder = ssa.InstructionCoordinates(anchor)
	} else {
		if c.function != nil {
			funcID = c.function.GetId()
		}
		if c.builder != nil && c.builder.CurrentBlock != nil {
			blockID = c.builder.CurrentBlock.GetId()
			instOrder = int64(len(c.builder.CurrentBlock.Insts))
		}
	}
	width := ssa.ComputeTypeByteWidth(value.GetType())
	for _, place := range places {
		key := c.placeKeyOf(place)
		c.program.MemFacts().RecordStore(ssa.MemStoreRecord{
			ObjectID:  place.ObjectID,
			Key:       key,
			ValueID:   value.GetId(),
			SiteID:    value.GetId(),
			FuncID:    funcID,
			BlockID:   blockID,
			InstOrder: instOrder,
		})
	}
	// A store to an absolute global address has no ResolvePlaces entry, but
	// the raw operation is still the only evidence that names its fields.
	// Keep the operation for every store, not only for resolved places.
	rawAddress := len(places) == 0
	flags := int64(ssadb.MemOpFlagIsWrite)
	if rawAddress {
		flags |= int64(ssadb.MemOpFlagRawAddress)
	}
	facts := c.program.MemFacts()
	facts.RecordOp(ssadb.IrMemOp{
		SiteID:    value.GetId(),
		FuncID:    funcID,
		BlockID:   blockID,
		InstOrder: instOrder,
		OpKind:    int64(ssadb.MemOpStore),
		// One store value can be written to several offsets (a register
		// reused for two members). The op key is (site, kind, ordinal), so
		// the ordinal must name the store site, not the stored value.
		ArgOrdinal: facts.NextOpOrdinal(value.GetId(), ssadb.MemOpStore),
		TargetID:   address.GetId(),
		AuxValueID: value.GetId(),
		ByteWidth:  width,
		Flags:      flags,
	})
	c.program.MemFacts().RecordAliasEdge(ssadb.IrAliasEdge{
		FuncID:    funcID,
		DstID:     address.GetId(),
		SrcID:     value.GetId(),
		EdgeKind:  int64(ssadb.AliasEdgeIndirectStore),
		ByteWidth: width,
	})
}

func (c *converter) memberValueForAddress(operand core.Operand, loadWidth int64) ssa.Value {
	address := c.operandValue(operand)
	if address == nil || c.derivedFromMemoryRead(address, 0) {
		return nil
	}
	places := c.program.ResolvePlaces(address.GetId())
	for _, place := range places {
		key := c.placeKeyOf(place)
		record, ok := c.program.MemFacts().LatestStore(place.ObjectID, key)
		if !ok || record.ValueID <= 0 || record.ValueID == address.GetId() {
			continue
		}
		inst, ok := c.program.GetInstructionById(record.ValueID)
		if !ok || inst == nil {
			continue
		}
		value, ok := ssa.ToValue(inst)
		if !ok || value == nil || value.GetId() == address.GetId() {
			continue
		}
		if loadWidth > 0 {
			if storedWidth := ssa.ComputeTypeByteWidth(value.GetType()); storedWidth > 0 && storedWidth != loadWidth {
				continue
			}
		}
		return value
	}
	return nil
}

// derivedFromMemoryRead reports whether address is (or offsets from) a value
// produced by a memory load. ResolvePlaces follows AliasEdgeReference back to
// the pointer's own storage slot (e.g. a stack spill), so folding a load
// through that pointer would confuse *p with the spill slot that held p.
func (c *converter) derivedFromMemoryRead(value ssa.Value, depth int) bool {
	if value == nil || depth > 8 || c.program == nil {
		return false
	}
	id := value.GetId()
	if c.memoryReadIDs[id] {
		return true
	}
	if c.derivedMemMemo != nil {
		if cached, ok := c.derivedMemMemo[id]; ok {
			return cached
		}
	}
	res := false
	if cast, ok := ssa.ToTypeCast(value); ok && cast != nil {
		if inner, exists := c.function.GetValueById(cast.Value); exists {
			res = c.derivedFromMemoryRead(inner, depth+1)
		}
	} else if bin, ok := ssa.ToBinOp(value); ok && bin != nil && (bin.Op == ssa.OpAdd || bin.Op == ssa.OpSub) {
		if left, exists := c.function.GetValueById(bin.X); exists && c.derivedFromMemoryRead(left, depth+1) {
			res = true
		} else if bin.Op == ssa.OpAdd && bin.Y != bin.X {
			if right, exists := c.function.GetValueById(bin.Y); exists && c.derivedFromMemoryRead(right, depth+1) {
				res = true
			}
		}
	}
	if c.derivedMemMemo == nil {
		c.derivedMemMemo = make(map[int64]bool, 64)
	}
	c.derivedMemMemo[id] = res
	return res
}

func (c *converter) addressMemoryKey(operand core.Operand) string {
	if operand.Kind != core.OperandValue {
		if operand.Kind == core.OperandConstant {
			return fmt.Sprintf("const:%x", literalUint64(operand.Literal))
		}
		return c.valKey(operand.Value)
	}
	instruction, ok := c.defOf(operand.Value)
	if !ok || instruction.Kind != core.OpAdd || len(instruction.Operands) < 2 {
		return c.valKey(operand.Value)
	}
	base := instruction.Operands[0]
	offset := instruction.Operands[1]
	if offset.Kind != core.OperandConstant {
		return c.valKey(operand.Value)
	}
	delta := literalUint64(offset.Literal)
	if delta == 0 {
		return c.addressMemoryKey(base)
	}
	return foldLongKey(fmt.Sprintf("add(%s,%x)", c.addressMemoryKey(base), delta))
}

// A machine load marker identifies one read and its position in the body.
// Forwarding it through a spill, even inside register-width casts, would
// give that value a second definition at the reload. Emit a fresh read so
// the store still consumes the original value.
func (c *converter) reusesLoadMarker(value ssa.Value) bool {
	if c.machine == nil {
		return false
	}
	for value != nil {
		cast, ok := ssa.ToTypeCast(value)
		if !ok {
			return c.isMemoryRead(value)
		}
		value, _ = cast.GetValueById(cast.Value)
	}
	return false
}

func (c *converter) emitLoad(instruction core.Instruction) {
	if len(instruction.Operands) == 0 {
		return
	}
	address := instruction.Operands[0]
	c.recordAddressPlace(address)
	width := int64(0)
	if len(instruction.Results) > 0 {
		width = int64((instruction.Results[0].Type.Bits + 7) / 8)
	}
	// Recognize loads of PE Control Flow Guard / XFG dispatch pointers before
	// pointerAt dereferences them into static nop/thunk addresses.
	if len(c.guardCFDispatches) > 0 && len(instruction.Results) == 1 && !c.disableMemoryForwarding {
		if addr, ok := c.constantAddress(address.Value); ok && c.guardCFDispatches[addr] {
			if constant := c.builder.EmitConstInst(int64(addr)); constant != nil {
				constant.SetType(c.typeFor(instruction.Results[0].Type))
				c.guardCFValues[constant.GetId()] = true
				c.setResult(instruction, constant)
				return
			}
		}
	}
	key := c.addressMemoryKey(address)
	name := c.memoryName(key)
	variable := c.memoryVariable(name)
	if variable == nil {
		return
	}
	// Loop-carried memory phi when the header slot is proven valid and non-volatile.
	if !c.disableMemoryForwarding && instruction.Effects&(core.EffectVolatile|core.EffectMayTrap|core.EffectUnknown) == 0 &&
		c.memoryValidAt(key) && c.loopHeaders[c.current] && slices.Contains(c.loopCarried[c.current], key) {
		prefixed := "mem:" + key
		if phi := c.loopPhi(prefixed, variable); phi != nil {
			c.setResult(instruction, phi)
			c.recordLoad(instruction, phi)
			return
		}
	}
	decision := c.decideLoadForward(instruction, address, key, width)
	if decision.Kind == loadForward && decision.Value != nil {
		forwarded := decision.Value
		c.setResult(instruction, forwarded)
		// Only record read-site metadata for stack-arg/member-log; never mutate
		// memoryReadIDs on a shared constant value so other read sites stay independent.
		if decision.Proof.Transform == "stack-arg" {
			c.recordLoad(instruction, forwarded)
		} else if decision.Proof.Transform == "exact" || decision.Proof.Transform == "subword-le" || decision.Proof.Transform == "subword-be" {
			if !c.isMemoryRead(forwarded) {
				if _, isConst := ssa.ToConstInst(forwarded); !isConst {
					ssa.RecordMemoryRead(forwarded, c.operandValue(address), forwarded.GetType(), false)
				}
			}
		}
		return
	}
	_, written := c.memorySlotMeta[key]
	frameSpill := !written && c.classifyMemorySlot(key, address) == memorySlotFrame
	read := c.emitMemoryRead(instruction, address, frameSpill)
	c.setResult(instruction, read)
	c.recordLoad(instruction, read)
}

// stackArgumentIndex reports the stack-passed argument slot and byte offset
// within the slot for a frame-relative address across all supported calling
// conventions (32-bit cdecl, Win64, SysV AMD64, AArch64, ARM32/Thumb2, RISC-V
// 32/64, MIPS O32/N64, PPC32/PPC64 ELFv1+ELFv2, and s390x).
func (c *converter) stackArgumentIndex(address core.Operand, width int64) (slot int64, subOff int64, slotSize int64, ok bool) {
	if c.frameParam == nil || c.pointer <= 0 || width <= 0 {
		return 0, 0, 0, false
	}
	if address.Kind == core.OperandValue && c.values.get(address.Value) == nil {
		return 0, 0, 0, false
	}
	value := c.operandValue(address)
	offset, ok := c.frameOffsetValue(value, 0)
	if !ok {
		return 0, 0, 0, false
	}
	if c.facts.Registers.StackArguments {
		slotSize = c.pointer
		rel := offset - c.pointer
		if rel < 0 {
			return 0, 0, 0, false
		}
		slot = rel / slotSize
		subOff = rel % slotSize
		if slot < 0 || slot >= 16 {
			return 0, 0, 0, false
		}
		if subOff == 0 && width == 8 && slotSize == 4 {
			return slot, 0, width, true
		}
		if subOff+width > slotSize {
			return 0, 0, 0, false
		}
		return slot, subOff, slotSize, true
	}
	// Register-ABI stack overflow arguments live strictly at non-negative
	// entry-SP offsets at or above the ABI parameter save/linkage area and
	// are never written by the callee before being read.
	var baseOffset int64
	var abiOK bool
	_, _, baseOffset, slotSize, abiOK = outgoingStackABI(c.facts, c.pointer, c.byteOrder)
	if !abiOK || offset < baseOffset {
		return 0, 0, 0, false
	}
	rel := offset - baseOffset
	slot = rel / slotSize
	subOff = rel % slotSize
	if slot < 0 || slot >= 16 || subOff+width > slotSize {
		return 0, 0, 0, false
	}
	key := c.addressMemoryKey(address)
	if c.memWritten[key] {
		return 0, 0, 0, false
	}
	return slot, subOff, slotSize, true
}

// frameOffsetValue resolves an SSA value to a byte offset from the entry stack
// pointer. Casts and copies are transparent; a constant add or subtract shifts
// the offset.
type frameOffMemoEntry struct {
	off int64
	ok  bool
}

func (c *converter) frameOffsetValue(value ssa.Value, depth int) (int64, bool) {
	return c.frameOffsetValueSeen(value, depth, nil)
}

func (c *converter) frameOffsetValueSeen(value ssa.Value, depth int, seen map[int64]bool) (int64, bool) {
	if value == nil || depth > 12 {
		return 0, false
	}
	id := value.GetId()
	if c.frameParam != nil && id == c.frameParam.GetId() {
		return 0, true
	}
	if phi, ok := ssa.ToPhi(value); ok && len(phi.Edge) == 1 && phi.GetBlock() != nil {
		header := c.lowirBySSA[phi.GetBlock().GetId()]
		key := phi.GetName()
		if writes := c.loopFrameWrites[header]; writes != nil && !writes[key] &&
			c.loopPhis[header][key] == phi && c.isFrameRegister(strings.TrimPrefix(key, "reg:")) {
			inner, _ := c.function.GetValueById(phi.Edge[0])
			return c.frameOffsetValueSeen(inner, depth+1, seen)
		}
	}
	if len(seen) == 0 && c.frameOffMemo != nil {
		if cached, ok := c.frameOffMemo[id]; ok {
			return cached.off, cached.ok
		}
	}
	storeMemo := func(off int64, ok bool) (int64, bool) {
		if len(seen) == 0 && id != 0 {
			if c.frameOffMemo == nil {
				c.frameOffMemo = make(map[int64]frameOffMemoEntry, 64)
			}
			c.frameOffMemo[id] = frameOffMemoEntry{off: off, ok: ok}
		}
		return off, ok
	}
	if cast, ok := ssa.ToTypeCast(value); ok {
		inner, _ := c.function.GetValueById(cast.Value)
		return storeMemo(c.frameOffsetValueSeen(inner, depth+1, seen))
	}
	if phi, ok := ssa.ToPhi(value); ok && len(phi.Edge) > 0 {
		id := phi.GetId()
		if seen[id] {
			return 0, false
		}
		nextSeen := make(map[int64]bool, len(seen)+1)
		for k, v := range seen {
			nextSeen[k] = v
		}
		nextSeen[id] = true
		var common int64
		hasCommon := false
		for _, edgeID := range phi.Edge {
			if edgeID == id || nextSeen[edgeID] {
				continue
			}
			edgeVal, _ := c.function.GetValueById(edgeID)
			off, ok := c.frameOffsetValueSeen(edgeVal, depth+1, nextSeen)
			if !ok {
				return 0, false
			}
			if hasCommon && off != common {
				return 0, false
			}
			common = off
			hasCommon = true
		}
		if hasCommon {
			return common, true
		}
		return 0, false
	}
	if binop, ok := ssa.ToBinOp(value); ok {
		left, _ := c.function.GetValueById(binop.X)
		right, _ := c.function.GetValueById(binop.Y)
		if binop.Op == ssa.OpOr || binop.Op == ssa.OpXor {
			if binop.Op == ssa.OpOr && binop.X == binop.Y {
				return storeMemo(c.frameOffsetValueSeen(left, depth+1, seen))
			}
			if delta, ok := constIntegerValue(right); ok && delta == 0 {
				return storeMemo(c.frameOffsetValueSeen(left, depth+1, seen))
			}
			if delta, ok := constIntegerValue(left); ok && delta == 0 {
				return storeMemo(c.frameOffsetValueSeen(right, depth+1, seen))
			}
		}
		if delta, ok := constIntegerValue(right); ok && (binop.Op == ssa.OpAdd || binop.Op == ssa.OpSub) {
			if base, ok := c.frameOffsetValueSeen(left, depth+1, seen); ok {
				if c.pointer == 4 {
					delta = int64(int32(uint32(delta)))
				}
				if binop.Op == ssa.OpSub {
					delta = -delta
				}
				off := base + delta
				if c.pointer == 4 {
					off = int64(int32(off))
				}
				return storeMemo(off, true)
			}
		}
		if binop.Op == ssa.OpAdd && binop.Y != binop.X {
			if delta, ok := constIntegerValue(left); ok {
				if base, ok := c.frameOffsetValueSeen(right, depth+1, seen); ok {
					if c.pointer == 4 {
						delta = int64(int32(uint32(delta)))
					}
					off := base + delta
					if c.pointer == 4 {
						off = int64(int32(off))
					}
					return storeMemo(off, true)
				}
			}
		}
	}
	return storeMemo(0, false)
}

func constIntegerValue(value ssa.Value) (int64, bool) {
	constant, ok := ssa.ToConstInst(value)
	if !ok {
		return 0, false
	}
	return constInteger(constant)
}

// stackArgumentParam creates the parameter for one stack-passed argument slot.
// The caller of a later stack argument still names the earlier ones, so the
// parameters are sorted by slot before the function is finished.
func (c *converter) stackArgumentParam(index int64, resType core.ValueType) ssa.Value {
	if c.pointer > 0 && resType.Bits > 0 {
		if width := int64(resType.Bits / 8); width > c.pointer {
			c.stackArgSpan[index] = width / c.pointer
		}
	}
	// Every earlier slot is still passed by the caller, so fill the gap. A
	// callee that reads only arg2 must not turn the first stack value into p0.
	for slot := int64(0); slot < index; slot++ {
		if _, ok := c.stackArgParams[slot]; ok {
			continue
		}
		covered := false
		for s, span := range c.stackArgSpan {
			if s < slot && s+span > slot {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		c.newStackArgParam(slot, core.ValueType{})
	}
	if parameter, ok := c.stackArgParams[index]; ok {
		if resType.Kind == core.TypeFloat {
			if p, okP := parameter.(*ssa.Parameter); okP && !isFloatSSAType(p.GetType()) {
				p.SetType(c.typeFor(resType))
			}
		}
		return parameter
	}
	return c.newStackArgParam(index, resType)
}

func (c *converter) newStackArgParam(index int64, resType core.ValueType) ssa.Value {
	current := c.builder.CurrentBlock
	c.builder.CurrentBlock = c.entry
	ordinal := int(index)
	if !c.facts.Registers.StackArguments {
		ordinal += len(c.argumentRegisters())
	}
	parameter := ssa.NewParam(fmt.Sprintf("arg%d", ordinal), false, c.builder)
	c.builder.CurrentBlock = current
	if parameter == nil {
		return nil
	}
	parameter.FormalParameterIndex = ordinal
	if resType.Kind == core.TypeFloat {
		parameter.SetType(c.typeFor(resType))
	}
	c.function.Params = append(c.function.Params, parameter.GetId())
	ssa.MarkObjectFact(parameter, ssadb.MemObjectParam, -1, 0, 0)
	c.stackArgParams[index] = parameter
	return parameter
}

func (c *converter) sortStackParams() {
	if c.stackParamStart <= 0 || c.stackParamStart >= len(c.function.Params) {
		return
	}
	params := c.function.Params[c.stackParamStart:]
	sort.SliceStable(params, func(i, j int) bool {
		left, _ := c.function.GetValueById(params[i])
		right, _ := c.function.GetValueById(params[j])
		if left == nil || right == nil {
			return false
		}
		return left.(*ssa.Parameter).FormalParameterIndex < right.(*ssa.Parameter).FormalParameterIndex
	})
}

func (c *converter) emitStore(instruction core.Instruction) {
	if len(instruction.Operands) < 2 {
		return
	}
	address := instruction.Operands[0]
	c.recordAddressPlace(address)
	key := c.addressMemoryKey(address)
	variable := c.memoryVariable(c.memoryName(key))
	if variable == nil {
		return
	}
	value := c.operandValue(instruction.Operands[1])
	storeWidth := int64((c.operandWidth(instruction.Operands[1], 0) + 7) / 8)
	if value != nil && isVec128SSAType(value.GetType()) {
		opBits := instruction.Operands[1].Type.Bits
		if opBits == 0 && instruction.Operands[1].Kind == core.OperandValue {
			if def, ok := c.defOf(instruction.Operands[1].Value); ok && len(def.Results) > 0 {
				opBits = def.Results[0].Type.Bits
			}
		}
		if opBits == 32 || opBits == 64 {
			helper := "__reify_v128_to_u64"
			if opBits == 32 {
				helper = "__reify_v128_to_u32"
			}
			if extracted := c.builder.EmitCall(c.builder.NewCall(c.externFunction(helper), []ssa.Value{value})); extracted != nil {
				extracted.SetType(c.typeFor(integerType(opBits)))
				value = extracted
				storeWidth = int64(opBits / 8)
			}
		}
	}
	if value != nil && storeWidth <= 0 {
		storeWidth = ssa.ComputeTypeByteWidth(value.GetType())
	}
	if value == nil || (value.IsUndefined() && !c.isMemoryRead(value)) {
		// Even when the stored value is unavailable/undefined, the store still
		// mutates memory and must invalidate all overlapping slots!
		c.invalidateOverlappingSlotsForUnknownValue(key, address, storeWidth)
		return
	}
	if c.isMemoryRead(value) {
		// A memory read is an undefined value, and YakSSA deletes an undefined
		// value when a variable is overwritten. The slot value lives beside the
		// variable so the read survives as long as a fact refers to it.
		if c.memoryCurrent == nil {
			c.memoryCurrent = make(map[string]ssa.Value)
		}
		c.memoryCurrent[key] = value
	} else {
		delete(c.memoryCurrent, key)
		if err := variable.Assign(value); err != nil {
			c.addDiagnostic("lowir2ssa-assignment", fmt.Sprintf("cannot assign %s: %v", variable.GetName(), err))
		}
	}
	c.memWritten[key] = true
	c.memBaseSnap = nil
	if !c.indexedMemory {
		c.memorySlotVal[key] = value
	}
	if c.memStoreValBySource == nil {
		c.memStoreValBySource = make(map[memSourceID]ssa.Value, 16)
	}
	c.memStoreValBySource[memSourceID{BlockID: c.current, InstIdx: c.currentInstIdx}] = value
	c.recordMemoryStoreWithVal(key, address, storeWidth, value)
	c.recordStoreFact(address, value, c.builder.EmitConstInst(int64(0)))
	if bits := c.operandWidth(instruction.Operands[1], 0); bits > 64 {
		if addrVal := c.operandValue(address); addrVal != nil {
			c.recordVectorChunksFrom(addrVal, 8, int64((bits+7)/8), true)
		}
	}
	// The machine side table keeps the stored value and the address wide enough
	// for the C renderer, which cannot read them back from the SSA value.
	c.recordStore(instruction, value)
	c.recordWin64OutgoingArg(address, value)
	c.markHeaderStore("mem:" + key)
}

// lastValue returns the last SSA value emitted in the current block. A memory
// effect is placed after it so the renderer keeps the instruction order.
func (c *converter) lastValue() ssa.Value {
	block := c.builder.CurrentBlock
	if block == nil || len(block.Insts) == 0 {
		return nil
	}
	value, _ := c.function.GetValueById(block.Insts[len(block.Insts)-1])
	return value
}

func (c *converter) recordLoad(instruction core.Instruction, result ssa.Value) {
	if c.machine == nil || len(instruction.Operands) == 0 {
		return
	}
	address := c.operandValue(instruction.Operands[0])
	if address == nil {
		return
	}
	width, signed := c.valueWidth(result)
	if width == 0 && len(instruction.Results) > 0 {
		width = instruction.Results[0].Type.Bits
	}
	c.machine.Add(c.function, ssamachine.Effect{
		Block:    c.builder.CurrentBlock,
		After:    c.anchor,
		Sequence: c.effectSeq,
		Kind:     ssamachine.Load,
		Address:  address,
		Result:   result,
		Width:    width,
		Signed:   signed,
	})
	c.effectSeq++
}

func (c *converter) recordStore(instruction core.Instruction, value ssa.Value) {
	if c.machine == nil || len(instruction.Operands) < 2 {
		return
	}
	address := c.operandValue(instruction.Operands[0])
	if address == nil {
		return
	}
	width, signed := c.valueWidth(value)
	if width == 0 {
		width = c.operandWidth(instruction.Operands[1], 0)
	}
	c.machine.Add(c.function, ssamachine.Effect{
		Block:    c.builder.CurrentBlock,
		After:    c.anchor,
		Sequence: c.effectSeq,
		Kind:     ssamachine.Store,
		Address:  address,
		Value:    value,
		Width:    width,
		Signed:   signed,
	})
	c.effectSeq++
}

// LowIR iN carries the raw bits. Only a signed operation chooses intN.
// A signed load here would extend the sign bit before an explicit zext.
func (c *converter) valueWidth(value ssa.Value) (uint16, bool) {
	if value == nil {
		return 0, false
	}
	typ := value.GetType()
	return widthOfSSAType(typ), isSignedIntegerType(typ)
}

func (c *converter) markHeaderStore(key string) {
	if !c.loopHeaders[c.current] {
		return
	}
	if c.headerStore[c.current] == nil {
		c.headerStore[c.current] = make(map[string]bool)
	}
	c.headerStore[c.current][key] = true
}

func (c *converter) loopPhi(key string, variable *ssa.Variable) *ssa.Phi {
	if c.headerStore[c.current] != nil && c.headerStore[c.current][key] {
		return nil
	}
	if merge := c.mergePhis[c.current]; merge != nil {
		if phi := merge[key]; phi != nil {
			return phi
		}
	}
	if existing := c.loopPhis[c.current]; existing != nil {
		if phi := existing[key]; phi != nil {
			return phi
		}
	}
	var current ssa.Value
	if strings.HasPrefix(key, "mem:") {
		rawKey := strings.TrimPrefix(key, "mem:")
		current = c.getMemorySlotVal(rawKey)
	} else if strings.HasPrefix(key, "reg:") {
		// Resolve the loop-entry value from converted incoming predecessors or
		// the immediate dominator rather than variable.GetValue(), which holds
		// whichever unrelated block (such as an early-return epilogue) was
		// converted most recently in reverse postorder.
		for _, pred := range c.predsOf[c.current] {
			if pred != c.current && c.isConverted(pred) {
				if v := c.outgoingRegisterValue(pred, key); v != nil {
					current = v
					break
				}
			}
		}
		if current == nil {
			if idom, ok := c.idom[c.current]; ok && idom != 0 && idom != c.current {
				current = c.outgoingRegisterValue(idom, key)
			}
		}
	}
	if current == nil && variable != nil {
		current = variable.GetValue()
	}
	if current == nil {
		return nil
	}
	phi := ssa.NewPhi(c.builder.CurrentBlock, key)
	phi.Edge = []int64{current.GetId()}
	phi.SetType(current.GetType())
	current.AddUser(phi)
	c.builder.CurrentBlock.Phis = append(c.builder.CurrentBlock.Phis, phi.GetId())
	c.program.SetVirtualRegister(phi)
	if variable != nil {
		_ = variable.Assign(phi)
	}
	if strings.HasPrefix(key, "mem:") {
		rawKey := strings.TrimPrefix(key, "mem:")
		c.memBaseSnap = nil
		c.setLoopPhiMemorySlot(rawKey, phi)
	}
	if c.loopPhis[c.current] == nil {
		c.loopPhis[c.current] = make(map[string]*ssa.Phi)
	}
	if _, seen := c.loopPhis[c.current][key]; !seen {
		c.loopPhiOrder[c.current] = append(c.loopPhiOrder[c.current], loopPhiRef{key: key, phi: phi})
	}
	c.loopPhis[c.current][key] = phi
	return phi
}

// fillLoopCarried snapshots outgoing loop-carried memory values for any edge
// jumping back to a loop header. All loop phi edges are attached in
// finalizeLoopPhis once every block is converted so multi-continue loops keep
// every back-edge update instead of stopping after the first one.
func (c *converter) emitSwitch(instruction core.Instruction) {
	if len(instruction.Operands) == 0 || len(instruction.Targets) == 0 {
		return
	}
	keyVal := c.operandValue(instruction.Operands[0])
	if keyVal == nil {
		return
	}
	defaultBlock, _ := c.getBlock(instruction.Targets[0])
	armCount := len(instruction.Targets) - 1
	if len(instruction.Operands)-1 < armCount {
		armCount = len(instruction.Operands) - 1
	}
	labels := make([]ssa.SwitchLabel, 0, armCount)
	keyType := keyVal.GetType()
	for i := 0; i < armCount; i++ {
		targetBlock, _ := c.getBlock(instruction.Targets[1+i])
		if targetBlock == nil {
			continue
		}
		caseVal := literalUint64(instruction.Operands[1+i].Literal)
		caseConst := c.builder.EmitConstInst(int64(caseVal))
		if caseConst != nil && keyType != nil {
			caseConst.SetType(keyType)
		}
		labels = append(labels, ssa.NewSwitchLabel(caseConst, targetBlock))
	}
	c.builder.EmitSwitch(keyVal, defaultBlock, labels)
	added := make(map[int64]bool, len(instruction.Targets))
	addSucc := func(b *ssa.BasicBlock) {
		if b == nil || added[b.GetId()] {
			return
		}
		added[b.GetId()] = true
		c.builder.CurrentBlock.AddSucc(b)
	}
	addSucc(defaultBlock)
	for _, lbl := range labels {
		if b, ok := c.function.GetBasicBlockByID(lbl.Dest); ok && b != nil {
			addSucc(b)
		}
	}
}

func (c *converter) fillLoopCarried(block core.Block) {
	for _, instruction := range block.Instructions {
		if instruction.Kind != core.OpJump && instruction.Kind != core.OpBranch && instruction.Kind != core.OpSwitch {
			continue
		}
		for _, target := range instruction.Targets {
			if !c.loopHeaders[target] {
				continue
			}
			for _, carried := range c.loopPhiOrder[target] {
				key := carried.key
				if !strings.HasPrefix(key, "mem:") {
					continue
				}
				rawKey := strings.TrimPrefix(key, "mem:")
				val := c.loopInput(key)
				if val == nil {
					continue
				}
				if c.loopMemBackOut[block.ID] == nil {
					c.loopMemBackOut[block.ID] = make(map[string]ssa.Value)
				}
				c.loopMemBackOut[block.ID][rawKey] = val
			}
		}
	}
}

// buildBlockEuler assigns entry/exit timestamps over the dominator tree so
// dominance checks are constant time instead of walking the idom chain.
func buildBlockEuler(idom map[core.BlockID]core.BlockID, entry core.BlockID) (map[core.BlockID]int32, map[core.BlockID]int32) {
	if len(idom) == 0 {
		return nil, nil
	}
	children := make(map[core.BlockID][]core.BlockID, len(idom))
	for node, parent := range idom {
		if parent != 0 && parent != node {
			children[parent] = append(children[parent], node)
		}
	}
	domIn := make(map[core.BlockID]int32, len(idom))
	domOut := make(map[core.BlockID]int32, len(idom))
	type frame struct {
		id  core.BlockID
		idx int
	}
	var timer int32
	stack := make([]frame, 0, 64)
	if _, ok := idom[entry]; ok {
		timer++
		domIn[entry] = timer
		stack = append(stack, frame{id: entry})
		for len(stack) > 0 {
			top := &stack[len(stack)-1]
			kids := children[top.id]
			if top.idx < len(kids) {
				child := kids[top.idx]
				top.idx++
				if _, seen := domIn[child]; !seen {
					timer++
					domIn[child] = timer
					stack = append(stack, frame{id: child})
				}
			} else {
				domOut[top.id] = timer
				stack = stack[:len(stack)-1]
			}
		}
	}
	return domIn, domOut
}

func (c *converter) blockDominates(dom, node core.BlockID) bool {
	if dom == node {
		return true
	}
	if c.domIn != nil {
		inDom, okDom := c.domIn[dom]
		inNode, okNode := c.domIn[node]
		if okDom && okNode {
			return inDom <= inNode && c.domOut[node] <= c.domOut[dom]
		}
	}
	cur := node
	maxSteps := len(c.idom) + 2
	for steps := 0; steps <= maxSteps; steps++ {
		parent, ok := c.idom[cur]
		if !ok || parent == 0 || parent == cur {
			return false
		}
		if parent == dom {
			return true
		}
		cur = parent
	}
	return false
}

// finalizeLoopPhis populates every back-edge of every loop phi in predecessor
// order once all blocks have been converted.
func (c *converter) finalizeLoopPhis() {
	blockPos := make(map[core.BlockID]int, len(c.blockOrder))
	for i, id := range c.blockOrder {
		blockPos[id] = i
	}
	for _, target := range c.blockOrder {
		carriedList := c.loopPhiOrder[target]
		if len(carriedList) == 0 {
			continue
		}
		headerBlock, _ := c.getBlock(target)
		var backPreds []core.BlockID
		if headerBlock != nil && len(headerBlock.Preds) > 0 {
			for _, ssaPred := range headerBlock.Preds {
				pred := c.lowirBySSA[ssaPred]
				if pred == 0 {
					continue
				}
				if c.loops != nil {
					if c.loops.isBackEdge(pred, target) {
						backPreds = append(backPreds, pred)
					}
				} else if c.blockDominates(target, pred) || blockPos[pred] >= blockPos[target] {
					backPreds = append(backPreds, pred)
				}
			}
		} else {
			for _, pred := range c.predsOf[target] {
				if c.loops != nil {
					if c.loops.isBackEdge(pred, target) {
						backPreds = append(backPreds, pred)
					}
				} else if c.blockDominates(target, pred) || blockPos[pred] >= blockPos[target] {
					backPreds = append(backPreds, pred)
				}
			}
		}
		if len(backPreds) == 0 && (headerBlock == nil || len(headerBlock.Preds) < 2) {
			continue
		}
		for _, carried := range carriedList {
			key, phi := carried.key, carried.phi
			if c.loopPhiDone[phi.GetId()] {
				continue
			}
			// When the header block has >= 2 SSA predecessors, rebuild phi.Edge
			// in exact headerBlock.Preds order so every predecessor edge aligns
			// 1:1 with predIndex in the C renderer (critical for multi-entry
			// and irreducible CFGs).
			if headerBlock != nil && len(headerBlock.Preds) >= 2 {
				var entryVal ssa.Value
				if len(phi.Edge) > 0 {
					entryVal, _ = c.function.GetValueById(phi.Edge[0])
				}
				edges := make([]int64, 0, len(headerBlock.Preds))
				for _, ssaPred := range headerBlock.Preds {
					pred := c.lowirBySSA[ssaPred]
					isBack := false
					if pred != 0 {
						if c.loops != nil {
							isBack = c.loops.isBackEdge(pred, target)
						} else {
							isBack = c.blockDominates(target, pred) || blockPos[pred] >= blockPos[target]
						}
					}
					var value ssa.Value
					if strings.HasPrefix(key, "reg:") {
						if pred != 0 {
							value = c.outgoingRegisterValue(pred, key)
						}
						if value == nil {
							value = entryVal
						}
					} else if strings.HasPrefix(key, "mem:") {
						if isBack {
							rawKey := strings.TrimPrefix(key, "mem:")
							if m := c.loopMemBackOut[pred]; m != nil {
								value = m[rawKey]
							}
							if value == nil {
								value = entryVal
							}
						} else {
							value = entryVal
						}
					}
					if value == nil {
						value = entryVal
					}
					if value == nil {
						break
					}
					edges = append(edges, value.GetId())
					value.AddUser(phi)
					if isVec128SSAType(value.GetType()) && !isVec128SSAType(phi.GetType()) {
						phi.SetType(value.GetType())
					}
				}
				if len(edges) == len(headerBlock.Preds) {
					phi.Edge = edges
				}
				phi.GetProgram().SetVirtualRegister(phi)
				if variable := c.variableFor(key); variable != nil {
					_ = variable.Assign(phi)
				}
				c.loopPhiDone[phi.GetId()] = true
				continue
			}
			for _, pred := range backPreds {
				var value ssa.Value
				if strings.HasPrefix(key, "reg:") {
					value = c.outgoingRegisterValue(pred, key)
				} else if strings.HasPrefix(key, "mem:") {
					rawKey := strings.TrimPrefix(key, "mem:")
					if m := c.loopMemBackOut[pred]; m != nil {
						value = m[rawKey]
					}
					if value == nil {
						value = c.variableByKey(key)
					}
				}
				if value == nil {
					continue
				}
				if len(backPreds) == 1 && value.GetId() == phi.GetId() {
					continue
				}
				phi.Edge = append(phi.Edge, value.GetId())
				value.AddUser(phi)
				if isVec128SSAType(value.GetType()) && !isVec128SSAType(phi.GetType()) {
					phi.SetType(value.GetType())
				}
			}
			phi.GetProgram().SetVirtualRegister(phi)
			if variable := c.variableFor(key); variable != nil {
				_ = variable.Assign(phi)
			}
			c.loopPhiDone[phi.GetId()] = true
		}
	}
}

func (c *converter) variableFor(key string) *ssa.Variable {
	switch {
	case strings.HasPrefix(key, "reg:"):
		return c.variables[strings.TrimPrefix(key, "reg:")]
	case strings.HasPrefix(key, "mem:"):
		raw := strings.TrimPrefix(key, "mem:")
		if name, ok := c.memoryNames[raw]; ok {
			raw = name
		}
		return c.memory[raw]
	}
	return nil
}

// Both the preheader and the latch need the value on their own path.
// The last assignment in traversal order may come from a sibling exit,
// which cannot supply an input to the next iteration.
func (c *converter) loopInput(key string) ssa.Value {
	if strings.HasPrefix(key, "reg:") {
		return c.outgoingRegisterValue(c.current, key)
	}
	if slot, ok := strings.CutPrefix(key, "mem:"); ok && c.memoryValidAt(slot) {
		return c.memorySlotValue(slot, c.variableFor(key))
	}
	return nil
}

func (c *converter) variableByKey(key string) ssa.Value {
	if variable := c.variableFor(key); variable != nil {
		if strings.HasPrefix(key, "mem:") {
			if value := c.memorySlotValue(strings.TrimPrefix(key, "mem:"), variable); value != nil {
				return value
			}
		}
		return variable.GetValue()
	}
	return nil
}

// memorySlotValue returns the value a memory slot holds. A read is kept beside
// the variable because YakSSA deletes an undefined value when a variable is
// overwritten, and a stored read would not outlive the next store.
func (c *converter) memorySlotValue(key string, variable *ssa.Variable) ssa.Value {
	if value := c.getMemorySlotVal(key); value != nil {
		return value
	}
	if value := c.memoryCurrent[key]; value != nil {
		return value
	}
	if variable != nil {
		return variable.GetValue()
	}
	return nil
}

func (c *converter) memoryName(key string) string {
	if name, ok := c.memoryNames[key]; ok {
		return name
	}
	name := ""
	if strings.HasPrefix(key, "const:") {
		name = "mem_" + strings.TrimPrefix(key, "const:")
	} else {
		c.memoryIndex++
		name = fmt.Sprintf("mem_%d", c.memoryIndex)
	}
	c.memoryNames[key] = name
	return name
}

func (c *converter) memoryVariable(name string) *ssa.Variable {
	if variable, ok := c.memory[name]; ok {
		return variable
	}
	current := c.builder.CurrentBlock
	c.builder.CurrentBlock = c.entry
	variable := c.builder.CreateVariable(name)
	c.builder.CurrentBlock = current
	if variable == nil {
		return nil
	}
	c.memory[name] = variable
	return variable
}

func (c *converter) emitJump(instruction core.Instruction) {
	if len(instruction.Targets) == 1 {
		if target, ok := c.getBlock(instruction.Targets[0]); ok {
			c.builder.EmitJump(target)
			return
		}
	}
	// A jump with no block in this function is a tail call, but only for an
	// unconditional jump. A conditional branch whose target left the region
	// keeps its condition and must not become a call.
	if instruction.Kind != core.OpJump {
		c.addDiagnostic("lowir2ssa-incomplete-branch", fmt.Sprintf("branch at 0x%x has no resolved target", instruction.Address))
		c.builder.EmitReturn(nil)
		return
	}
	// A direct jump names the callee; an indirect jump names the register or
	// memory slot. Both transfer the current arguments and return the result.
	// A target inside this function is a missing block, not a tail call.
	if len(instruction.Operands) > 0 {
		if address, ok := operandAddress(instruction.Operands[0]); ok && c.sourceFunction.Size > 0 &&
			address >= c.sourceFunction.Address && address < c.sourceFunction.Address+c.sourceFunction.Size {
			c.addDiagnostic("lowir2ssa-incomplete-jump", fmt.Sprintf("jump at 0x%x targets 0x%x inside the function but has no block", instruction.Address, address))
			c.builder.EmitReturn(nil)
			return
		}
		// A switch dispatches through a table of targets. The target is not a
		// callee, and filling it with the current parameters produces a call
		// with the function's whole argument list. Keep the dispatch visible
		// as a diagnostic until the switch can be reconstructed.
		if c.jumpTableTarget(instruction.Operands[0]) && !c.isFunctionTableTailCall(instruction.Operands[0]) {
			c.addDiagnostic("lowir2ssa-jump-table", fmt.Sprintf("jump at 0x%x is an unresolved jump-table dispatch", instruction.Address))
			c.builder.EmitReturn(nil)
			return
		}
		if target := c.tailTarget(instruction.Operands[0]); target != nil {
			c.emitTailCall(instruction, target)
			return
		}
	}
	c.addDiagnostic("lowir2ssa-incomplete-jump", fmt.Sprintf("jump at 0x%x has no resolved target", instruction.Address))
	c.builder.EmitReturn(nil)
}

// jumpTableTarget reports an indirect target that comes from a scaled table
// access, the shape a switch compiler emits. It follows copies, casts and
// register reads, but only through the data path; a plain load from a GOT slot
// or a vtable slot is not a jump table.
func (c *converter) jumpTableTarget(operand core.Operand) bool {
	if operand.Kind != core.OperandValue {
		return false
	}
	return c.isJumpTableValue(operand.Value, 0)
}

func (c *converter) isFunctionTableTailCall(operand core.Operand) bool {
	if operand.Kind != core.OperandValue {
		return false
	}
	return c.isFunctionTableLoad(operand.Value, 0)
}

func (c *converter) isFunctionTableLoad(id core.ValueID, depth int) bool {
	if id == 0 || depth > 16 {
		return false
	}
	instruction, ok := c.defOf(id)
	if !ok {
		return false
	}
	switch instruction.Kind {
	case core.OpCopy, core.OpSignExtend, core.OpZeroExtend, core.OpTruncate:
		for _, operand := range instruction.Operands {
			if operand.Kind == core.OperandValue && c.isFunctionTableLoad(operand.Value, depth+1) {
				return true
			}
		}
	case core.OpReadRegister:
		if register, ok := c.readRegisterName(instruction); ok {
			if write, ok := c.lastRegisterWrite(instruction, register); ok {
				return c.isFunctionTableLoad(write, depth+1)
			}
		}
	case core.OpLoad:
		if len(instruction.Operands) > 0 {
			if c.hasRelocSymbolAddress(instruction.Operands[0], depth+1) {
				return true
			}
			return c.arguments&1 != 0
		}
	}
	return false
}

func (c *converter) hasRelocSymbolAddress(operand core.Operand, depth int) bool {
	if depth > 16 {
		return false
	}
	if operand.Kind == core.OperandSymbol {
		return strings.HasPrefix(operand.Name, "x86.reloc.")
	}
	if operand.Kind != core.OperandValue {
		return false
	}
	instruction, ok := c.defOf(operand.Value)
	if !ok {
		return false
	}
	switch instruction.Kind {
	case core.OpIntrinsic:
		return len(instruction.Operands) > 0 && instruction.Operands[0].Kind == core.OperandSymbol && strings.HasPrefix(instruction.Operands[0].Name, "x86.reloc.")
	case core.OpCopy, core.OpSignExtend, core.OpZeroExtend, core.OpTruncate, core.OpAdd:
		for _, item := range instruction.Operands {
			if c.hasRelocSymbolAddress(item, depth+1) {
				return true
			}
		}
	case core.OpReadRegister:
		if register, ok := c.readRegisterName(instruction); ok {
			if write, ok := c.lastRegisterWrite(instruction, register); ok {
				return c.hasRelocSymbolAddress(core.Operand{Kind: core.OperandValue, Value: write}, depth+1)
			}
		}
	}
	return false
}

func (c *converter) defOf(id core.ValueID) (*core.Instruction, bool) {
	inst := c.defs.get(id)
	return inst, inst != nil
}

func (c *converter) isJumpTableValue(id core.ValueID, depth int) bool {
	if id == 0 || depth > 16 {
		return false
	}
	instruction, ok := c.defOf(id)
	if !ok {
		return false
	}
	switch instruction.Kind {
	case core.OpCopy, core.OpSignExtend, core.OpZeroExtend, core.OpTruncate:
		for _, operand := range instruction.Operands {
			if operand.Kind == core.OperandValue && c.isJumpTableValue(operand.Value, depth+1) {
				return true
			}
		}
	case core.OpReadRegister:
		if register, ok := c.readRegisterName(instruction); ok {
			if write, ok := c.lastRegisterWrite(instruction, register); ok {
				return c.isJumpTableValue(write, depth+1)
			}
		}
	case core.OpLoad:
		if len(instruction.Operands) > 0 {
			return c.hasScaledTableAddress(instruction.Operands[0], depth+1)
		}
	case core.OpAdd:
		if c.hasScaledTableAddress(core.Operand{Kind: core.OperandValue, Value: id}, depth+1) {
			return true
		}
		for _, operand := range instruction.Operands {
			if operand.Kind == core.OperandValue && c.isJumpTableValue(operand.Value, depth+1) {
				return true
			}
		}
	}
	return false
}

func (c *converter) hasScaledTableAddress(operand core.Operand, depth int) bool {
	if operand.Kind != core.OperandValue || depth > 16 {
		return false
	}
	instruction, ok := c.defOf(operand.Value)
	if !ok {
		return false
	}
	switch instruction.Kind {
	case core.OpCopy, core.OpSignExtend, core.OpZeroExtend, core.OpTruncate:
		for _, item := range instruction.Operands {
			if item.Kind == core.OperandValue && c.hasScaledTableAddress(item, depth+1) {
				return true
			}
		}
	case core.OpReadRegister:
		if register, ok := c.readRegisterName(instruction); ok {
			if write, ok := c.lastRegisterWrite(instruction, register); ok {
				return c.hasScaledTableAddress(core.Operand{Kind: core.OperandValue, Value: write}, depth+1)
			}
		}
	case core.OpAdd:
		for _, item := range instruction.Operands {
			if item.Kind == core.OperandValue && c.scaledIndex(item.Value, depth+1) {
				return true
			}
		}
	}
	return false
}

func (c *converter) scaledIndex(id core.ValueID, depth int) bool {
	if id == 0 || depth > 16 {
		return false
	}
	instruction, ok := c.defOf(id)
	if !ok {
		return false
	}
	switch instruction.Kind {
	case core.OpCopy, core.OpSignExtend, core.OpZeroExtend, core.OpTruncate:
		for _, operand := range instruction.Operands {
			if operand.Kind == core.OperandValue && c.scaledIndex(operand.Value, depth+1) {
				return true
			}
		}
	case core.OpMul:
		constants := 0
		for _, operand := range instruction.Operands {
			if c.isConstantOperand(operand) {
				constants++
			}
		}
		return constants == 1
	case core.OpShl:
		if len(instruction.Operands) >= 2 && c.isConstantOperand(instruction.Operands[1]) {
			shift := c.constantOperandValue(instruction.Operands[1])
			return shift >= 1 && shift <= 4
		}
	}
	return false
}

func (c *converter) isConstantOperand(operand core.Operand) bool {
	if operand.Kind == core.OperandConstant {
		return true
	}
	if operand.Kind != core.OperandValue {
		return false
	}
	definition, ok := c.defOf(operand.Value)
	return ok && definition.Kind == core.OpConstant
}

func (c *converter) constantOperandValue(operand core.Operand) uint64 {
	if operand.Kind == core.OperandConstant {
		return literalUint64(operand.Literal)
	}
	if operand.Kind == core.OperandValue {
		if definition, ok := c.defOf(operand.Value); ok && definition.Kind == core.OpConstant && len(definition.Operands) > 0 {
			return c.constantOperandValue(definition.Operands[0])
		}
	}
	return 0
}

func (c *converter) readRegisterName(instruction *core.Instruction) (string, bool) {
	if len(instruction.Operands) == 0 {
		return "", false
	}
	view := c.registerView(instruction.Operands[0].Name, instruction.Operands[0].Type.Bits)
	return view.canonical, view.canonical != ""
}

// lastRegisterWrite finds the write that reaches a read at instruction. Blocks
// are converted out of order, so the answer is the latest write by address
// before the read, not the last write visited by the converter.
func (c *converter) lastRegisterWrite(read *core.Instruction, register string) (core.ValueID, bool) {
	var (
		best   core.Instruction
		result core.ValueID
		found  bool
	)
	for _, block := range c.sourceFunction.Blocks {
		for _, instruction := range block.Instructions {
			if instruction.Kind != core.OpWriteRegister || len(instruction.Operands) < 2 {
				continue
			}
			// A write at the same address follows the read in the same
			// instruction, so it is not the value the read observes.
			if instruction.Address >= read.Address {
				continue
			}
			view := c.registerView(instruction.Operands[0].Name, instruction.Operands[0].Type.Bits)
			if view.canonical != register {
				continue
			}
			if !found || instruction.Address >= best.Address {
				best, result, found = instruction, instruction.Operands[1].Value, true
			}
		}
	}
	return result, found && result != 0
}

// operandAddress reads the literal address of a constant operand.
func operandAddress(operand core.Operand) (uint64, bool) {
	if operand.Kind != core.OperandConstant {
		return 0, false
	}
	return literalUint64(operand.Literal), true
}

// tailTarget resolves the target of a tail jump. A direct jump carries a
// pointer constant (or a symbol); an indirect jump carries a value.
func (c *converter) tailTarget(operand core.Operand) ssa.Value {
	switch operand.Kind {
	case core.OperandSymbol:
		return c.externFunction(operand.Name)
	case core.OperandConstant:
		addr := literalUint64(operand.Literal)
		name := c.funcNameByAddr[addr]
		if name == "" {
			name = fmt.Sprintf("sub_0x%x", addr)
		}
		return c.externFunction(name)
	default:
		return c.operandValue(operand)
	}
}

// A tail jump can forward the first argument and replace later ones. Keep
// every forwarded slot in place and use the register value at the jump for
// each slot the wrapper rewrote.
func (c *converter) functionArguments() []ssa.Value {
	if c.function == nil {
		return nil
	}
	args := make([]ssa.Value, 0, len(c.function.Params))
	registers := c.argumentRegisters()
	for index, id := range c.function.Params {
		if index < len(registers) {
			name := c.registerView(registers[index], 0).canonical
			if value := c.outgoingRegisterValue(c.current, "reg:"+name); value != nil {
				args = append(args, value)
				continue
			}
		}
		if value, ok := c.function.GetValueById(id); ok && value != nil {
			args = append(args, value)
		}
	}
	return args
}

// captureTailArguments captures argument register values at a tail call. Unlike
// an ordinary mid-body call where writing a higher register after a gap may be
// scratch work (such as div writing rdx), a tail jump exits the function directly
// into the callee: any argument register written before the jump implies all
// preceding positional argument registers (e.g. an unmodified forwarded rcx/p0)
// are live inputs to the tail callee.
func xmmRegName(idx int) string {
	switch idx {
	case 0:
		return "xmm0"
	case 1:
		return "xmm1"
	case 2:
		return "xmm2"
	case 3:
		return "xmm3"
	case 4:
		return "xmm4"
	case 5:
		return "xmm5"
	case 6:
		return "xmm6"
	case 7:
		return "xmm7"
	default:
		return fmt.Sprintf("xmm%d", idx)
	}
}

func (c *converter) captureTailArguments(calleeName string) []ssa.Value {
	if args, ok := c.captureSpecialABICall(calleeName); ok {
		return args
	}
	names := c.argumentRegisters()
	maxWritten := -1
	for i := range names {
		if i < 32 && c.arguments&(uint32(1)<<uint(i)) != 0 {
			maxWritten = i
		}
	}
	count := maxWritten + 1
	if !c.facts.Registers.StackArguments && calleeName != "" {
		minArgs := knownCalleeMinArgs(calleeName)
		if ia := c.internalArity[calleeName]; ia > minArgs {
			minArgs = ia
		}
		if minArgs > count {
			if minArgs > len(names) {
				minArgs = len(names)
			}
			count = minArgs
		}
	}
	if count == 0 {
		c.xmmArguments = 0
		return nil
	}
	floatMask := uint8(0)
	if c.isWin64ABI() && calleeName != "" {
		floatMask = c.internalWin64FloatMask[calleeName]
	}
	args := make([]ssa.Value, 0, count)
	for index := 0; index < count; index++ {
		name := names[index]
		regName := name
		if floatMask&(1<<uint(index)) != 0 {
			regName = xmmRegName(index)
			if index < 8 {
				c.xmmArguments &^= uint8(1) << uint(index)
			}
		} else if index < 32 {
			c.arguments &^= uint32(1) << uint(index)
		}
		args = append(args, c.registerValue(c.registerView(regName, 0)))
	}
	c.clearUnconsumedAfterCall(calleeName, names, count)
	c.xmmArguments = 0
	return args
}

func (c *converter) clearUnconsumedAfterCall(calleeName string, names []string, from int) {
	clobbers, knownLeaf := c.internalClobbers[calleeName]
	for index := from; index < len(names); index++ {
		// GCC -fipa-ra keeps caller-saved argument registers (e.g. r8) live
		// across calls to internal leaf helpers that never write those
		// registers. Only clear unconsumed argument registers if the callee
		// is unknown/non-leaf or actually writes that register.
		if (!knownLeaf || (clobbers&(uint32(1)<<uint(index))) != 0) && index < 32 {
			c.arguments &^= uint32(1) << uint(index)
		}
	}
}

func (c *converter) indirectForwardArity() int {
	curName := functionName(c.sourceFunction)
	fwd := c.callerContiguousArgs[curName]
	if c.sourceFunction.Address != 0 {
		altName := fmt.Sprintf("sub_0x%x", c.sourceFunction.Address)
		if ca := c.callerContiguousArgs[altName]; ca > fwd {
			fwd = ca
		}
	}
	return fwd
}

func (c *converter) currentFuncWin64FloatMask() uint8 {
	curName := functionName(c.sourceFunction)
	if mask := c.internalWin64FloatMask[curName]; mask != 0 {
		return mask
	}
	if c.sourceFunction.Address != 0 {
		return c.internalWin64FloatMask[fmt.Sprintf("sub_0x%x", c.sourceFunction.Address)]
	}
	return 0
}

func (c *converter) captureSpecialABICall(calleeName string) ([]ssa.Value, bool) {
	if c.facts.Registers.StackArguments || calleeName == "" {
		return nil, false
	}
	names := c.argumentRegisters()
	if n := c.internalSysVFloatOnly[calleeName]; n > 0 {
		args := make([]ssa.Value, 0, n)
		for i := 0; i < n; i++ {
			reg := fpArgRegName(c.facts.Registers, i)
			args = append(args, c.registerValue(c.registerView(reg, 0)))
		}
		c.clearUnconsumedAfterCall(calleeName, names, 0)
		c.xmmArguments = 0
		return args, true
	}
	if mask := c.internalSysVMixedFloatMask[calleeName]; mask != 0 {
		intCount := len(names)
		if ia := c.internalArity[calleeName]; ia > 0 && ia < intCount {
			intCount = ia
		}
		args := make([]ssa.Value, 0, intCount+8)
		for i := 0; i < intCount; i++ {
			name := names[i]
			args = append(args, c.registerValue(c.registerView(name, 0)))
			if i < 32 {
				c.arguments &^= uint32(1) << uint(i)
			}
		}
		for i := 0; i < 8; i++ {
			if mask&(1<<uint(i)) != 0 {
				reg := fpArgRegName(c.facts.Registers, i)
				args = append(args, c.registerValue(c.registerView(reg, 0)))
			}
		}
		c.clearUnconsumedAfterCall(calleeName, names, intCount)
		c.xmmArguments = 0
		return args, true
	}
	if c.facts.Registers.Naming != core.RegisterNamingX86 {
		return nil, false
	}
	def, ok := lookupExternalDef(calleeName)
	if !ok {
		return nil, false
	}
	if !def.Variadic && len(def.Params) == 0 {
		c.clearUnconsumedAfterCall(calleeName, names, 0)
		c.xmmArguments = 0
		return nil, true
	}
	hasFloat := false
	for _, p := range def.Params {
		if p.Type.Kind == funcdefs.Float {
			hasFloat = true
			break
		}
	}
	if !hasFloat {
		return nil, false
	}
	if c.isWin64ABI() {
		n := len(def.Params)
		if n > len(names) {
			n = len(names)
		}
		args := make([]ssa.Value, 0, n)
		for i := 0; i < n; i++ {
			if def.Params[i].Type.Kind == funcdefs.Float {
				reg := xmmRegName(i)
				args = append(args, c.registerValue(c.registerView(reg, 0)))
			} else {
				reg := names[i]
				args = append(args, c.registerValue(c.registerView(reg, 0)))
				if i < 32 {
					c.arguments &^= uint32(1) << uint(i)
				}
			}
		}
		c.clearUnconsumedAfterCall(calleeName, names, n)
		c.xmmArguments = 0
		return args, true
	}
	// SysV AMD64 draws float params from xmm0..xmm7 and integer params from
	// rdi..r9 independently.
	args := make([]ssa.Value, 0, len(def.Params))
	intIdx := 0
	fpIdx := 0
	for _, p := range def.Params {
		if p.Type.Kind == funcdefs.Float {
			if fpIdx >= 8 {
				break
			}
			reg := xmmRegName(fpIdx)
			args = append(args, c.registerValue(c.registerView(reg, 0)))
			fpIdx++
		} else {
			if intIdx >= len(names) {
				break
			}
			reg := names[intIdx]
			args = append(args, c.registerValue(c.registerView(reg, 0)))
			if intIdx < 32 {
				c.arguments &^= uint32(1) << uint(intIdx)
			}
			intIdx++
		}
	}
	if def.Variadic {
		for intIdx < len(names) && intIdx < 32 && c.arguments&(uint32(1)<<uint(intIdx)) != 0 {
			args = append(args, c.registerValue(c.registerView(names[intIdx], 0)))
			c.arguments &^= uint32(1) << uint(intIdx)
			intIdx++
		}
	}
	c.clearUnconsumedAfterCall(calleeName, names, intIdx)
	c.xmmArguments = 0
	return args, true
}

func (c *converter) isWin64ABI() bool {
	names := c.argumentRegisters()
	return len(names) == 4 && strings.EqualFold(names[0], "rcx") && c.pointer == 8
}

func knownWin64StackCalleeArgs(name string) int {
	base := strings.TrimPrefix(name, "__imp_")
	if strings.HasPrefix(base, "_") && !strings.HasPrefix(base, "__") {
		base = base[1:]
	}
	switch base {
	case "bsearch", "qsort_s", "bsearch_s",
		"__stdio_common_vfprintf", "__stdio_common_vfprintf_s", "__stdio_common_vfprintf_p",
		"__stdio_common_vfwprintf", "__stdio_common_vfscanf", "__stdio_common_vfwscanf",
		"__snprintf_chk":
		return 5
	case "__stdio_common_vsprintf", "__stdio_common_vsprintf_s",
		"__stdio_common_vswprintf", "__stdio_common_vswprintf_s",
		"__stdio_common_vsscanf", "__stdio_common_vswscanf",
		"__vsnprintf_chk":
		return 6
	case "__stdio_common_vsnprintf_s", "__stdio_common_vsnwprintf_s":
		return 7
	}
	return 0
}

func outgoingStackABI(facts core.ArchFacts, pointer int64, byteOrder core.ByteOrder) (regCount int, callerBase, calleeBase, slotSize int64, ok bool) {
	if facts.Registers.StackArguments || (pointer != 4 && pointer != 8) {
		return 0, 0, 0, 0, false
	}
	argRegs := facts.Registers.Arguments
	if len(argRegs) == 0 {
		return 0, 0, 0, 0, false
	}
	first := strings.ToLower(argRegs[0])
	switch {
	case len(argRegs) == 4 && first == "rcx" && pointer == 8:
		// Win64: caller [sp+0x20..], callee [entry_sp+0x28..].
		return 4, 0x20, 0x28, 8, true
	case len(argRegs) == 6 && first == "rdi" && pointer == 8:
		// SysV AMD64: caller [sp+0x00..], callee [entry_sp+0x08..].
		return 6, 0x00, 0x08, 8, true
	case facts.Registers.Naming == core.RegisterNamingAArch64 && len(argRegs) == 8 && pointer == 8:
		// AArch64 AAPCS64: LR in x30.
		return 8, 0x00, 0x00, 8, true
	case facts.Registers.Naming == core.RegisterNamingPlain && first == "r0" && len(argRegs) == 4 && pointer == 4:
		// ARM32/Thumb2/Cortex-M AAPCS: LR in r14.
		return 4, 0x00, 0x00, 4, true
	case facts.Registers.Naming == core.RegisterNamingPlain && first == "r0" && len(argRegs) == 6 && pointer == 4:
		// Hexagon EABI: r0..r5 arguments, LR in r31; stack args start at [r29+0].
		return 6, 0x00, 0x00, 4, true
	case len(argRegs) == 8 && (first == "x10" || first == "a0"):
		// RISC-V 32/64 psABI (x10) and MIPS64 N64 (a0): ra in x1 / $ra.
		return 8, 0x00, 0x00, pointer, true
	case len(argRegs) == 4 && first == "a0" && pointer == 4:
		// MIPS32 O32: 16-byte argument save area at [sp+0x00..0x0f].
		return 4, 0x10, 0x10, 4, true
	case len(argRegs) == 8 && first == "r3" && pointer == 4:
		// PPC32 SysV: 8-byte backchain + LR save area.
		return 8, 0x08, 0x08, 4, true
	case len(argRegs) == 8 && first == "r3" && pointer == 8:
		if byteOrder == core.BigEndian {
			// PPC64 ELFv1: 112-byte linkage+param save area; stack args start at +0x70.
			return 8, 0x70, 0x70, 8, true
		}
		// PPC64 ELFv2: 96-byte linkage+param save area; stack args start at +0x60.
		return 8, 0x60, 0x60, 8, true
	case len(argRegs) == 5 && first == "r2" && pointer == 8:
		// s390x ELF ABI: 160-byte register save area; stack args start at +0xa0.
		return 5, 0xa0, 0xa0, 8, true
	default:
		return 0, 0, 0, 0, false
	}
}

func (c *converter) recordWin64OutgoingArg(address core.Operand, value ssa.Value) {
	_, callerBase, _, slotSize, abiOK := outgoingStackABI(c.facts, c.pointer, c.byteOrder)
	if !abiOK || c.frameParam == nil || value == nil {
		return
	}
	spName := c.facts.Frame.StackPointer
	if spName == "" {
		return
	}
	if address.Kind == core.OperandValue && c.blockSPKnown {
		if addrRel, ok := c.spRelVals[address.Value]; ok {
			rel := addrRel - c.blockSPDelta
			if rel >= -256 && rel < callerBase+16*slotSize {
				rem := rel % slotSize
				if rem == 0 {
					c.blockStackArgs[addrRel] = value
				} else if c.byteOrder == core.BigEndian && rem == slotSize-4 {
					c.blockStackArgs[addrRel-rem] = value
				}
			}
		}
	}
	addrVal := c.operandValue(address)
	addrOff, ok1 := c.frameOffsetValue(addrVal, 0)
	if !ok1 && address.Kind == core.OperandValue {
		addrOff, ok1 = c.staticFrameValOff[address.Value]
	}
	if !ok1 {
		return
	}
	spOff, ok2 := c.frameOffsetValue(c.registerValue(c.registerView(spName, 0)), 0)
	if !ok2 {
		spOff, ok2 = c.currentStaticSPOff, c.currentStaticSPOK
	}
	if !ok2 {
		return
	}
	rel := addrOff - spOff
	if rel < callerBase-256 {
		return
	}
	if rel < callerBase {
		// AArch64 callers sometimes pre-fill an outgoing vararg area below the
		// current SP and adjust SP immediately before the call. The absolute
		// frame offset becomes slot zero after that adjustment.
		c.win64StackArgs[addrOff] = value
		return
	}
	if rel >= callerBase+16*slotSize {
		return
	}
	rem := (rel - callerBase) % slotSize
	if rem == 0 {
		c.win64StackArgs[addrOff] = value
	} else if c.byteOrder == core.BigEndian && rem == slotSize-4 {
		// Big-endian 64-bit caller storing a 32-bit argument into the low half of a slot.
		c.win64StackArgs[addrOff-rem] = value
	}
}

// estimateFunctionArity computes the live-in integer register argument count
// (via backward dataflow over the LowIR CFG) and positive entry-SP stack
// overflow arguments read by fn.
func estimateFunctionArity(fn core.Function, facts core.ArchFacts, pointer int64) (regArity, totalArity int, win64Vararg bool, clobberMask uint32, isLeaf bool) {
	return estimateFunctionArityWithOrder(fn, facts, pointer, core.LittleEndian)
}

func estimateFunctionArityWithOrder(fn core.Function, facts core.ArchFacts, pointer int64, byteOrder core.ByteOrder) (regArity, totalArity int, win64Vararg bool, clobberMask uint32, isLeaf bool) {
	if facts.Registers.StackArguments || len(fn.Blocks) == 0 {
		return 0, 0, false, 0, false
	}
	argRegs := facts.Registers.Arguments
	if len(argRegs) == 0 || len(argRegs) > 16 {
		return 0, 0, false, 0, false
	}
	argIdx := make(map[string]int, len(argRegs))
	for i, name := range argRegs {
		if canon := registerViewFor(name, 0, facts.Registers).canonical; canon != "" {
			argIdx[canon] = i
		}
	}
	allMask := uint32((1 << uint(len(argRegs))) - 1)
	n := len(fn.Blocks)
	blockIndex := make(map[core.BlockID]int, n)
	for i, b := range fn.Blocks {
		blockIndex[b.ID] = i
	}
	use := make([]uint32, n)
	def := make([]uint32, n)
	succs := make([][]int, n)
	isLeaf = true
	for i, b := range fn.Blocks {
		deadReads := zeroIdiomDeadReads(b)
		for _, inst := range b.Instructions {
			switch inst.Kind {
			case core.OpReadRegister:
				if len(inst.Operands) == 0 {
					continue
				}
				if len(inst.Results) == 1 && deadReads[inst.Results[0].ID] {
					continue
				}
				v := registerViewFor(inst.Operands[0].Name, inst.Operands[0].Type.Bits, facts.Registers)
				if idx, ok := argIdx[v.canonical]; ok {
					bit := uint32(1) << uint(idx)
					if def[i]&bit == 0 {
						use[i] |= bit
					}
				}
			case core.OpWriteRegister:
				if len(inst.Operands) == 0 {
					continue
				}
				v := registerViewFor(inst.Operands[0].Name, inst.Operands[0].Type.Bits, facts.Registers)
				if idx, ok := argIdx[v.canonical]; ok {
					clobberMask |= uint32(1) << uint(idx)
					if !v.partial() {
						def[i] |= uint32(1) << uint(idx)
					}
				}
			case core.OpCall:
				def[i] |= allMask
				isLeaf = false
			case core.OpJump, core.OpBranch, core.OpSwitch:
				for _, tid := range inst.Targets {
					if si, ok := blockIndex[tid]; ok {
						succs[i] = append(succs[i], si)
					}
				}
			}
		}
	}
	liveIn := make([]uint32, n)
	liveOut := make([]uint32, n)
	for changed := true; changed; {
		changed = false
		for i := n - 1; i >= 0; i-- {
			var out uint32
			for _, si := range succs[i] {
				out |= liveIn[si]
			}
			in := use[i] | (out &^ def[i])
			if in != liveIn[i] || out != liveOut[i] {
				liveIn[i] = in
				liveOut[i] = out
				changed = true
			}
		}
	}
	for i := len(argRegs) - 1; i >= 0; i-- {
		if liveIn[0]&(uint32(1)<<uint(i)) != 0 {
			regArity = i + 1
			break
		}
	}
	totalArity = regArity
	// Detect stack overflow arguments loaded at entry_sp + calleeStackBase + slot*slotSize
	// (including sub-word loads on big-endian 64-bit ABIs) and Win64 variadic home-space capture.
	if regCount, _, calleeStackBase, slotSize, abiOK := outgoingStackABI(facts, pointer, byteOrder); abiOK {
		isWin64 := regCount == 4 && pointer == 8
		spCanon := registerViewFor(facts.Frame.StackPointer, 0, facts.Registers).canonical
		fpCanon := ""
		if facts.Frame.FramePointer != "" {
			fpCanon = registerViewFor(facts.Frame.FramePointer, 0, facts.Registers).canonical
		}
		// Compute steady-state SP (minimum/most-negative SP reached in entry block
		// before any epilogue teardown) and FP offset for multi-block functions.
		steadySP := int64(0)
		fpDelta := int64(0)
		hasFP := false
		{
			constVal := make(map[core.ValueID]int64)
			spVal := make(map[core.ValueID]int64)
			curSP := int64(0)
			for _, inst := range fn.Blocks[0].Instructions {
				switch inst.Kind {
				case core.OpConstant:
					if len(inst.Operands) > 0 && len(inst.Results) > 0 {
						constVal[inst.Results[0].ID] = int64(literalUint64(inst.Operands[0].Literal))
					}
				case core.OpReadRegister:
					if len(inst.Operands) > 0 && len(inst.Results) > 0 {
						canon := registerViewFor(inst.Operands[0].Name, inst.Operands[0].Type.Bits, facts.Registers).canonical
						if canon == spCanon {
							spVal[inst.Results[0].ID] = curSP
						} else if hasFP && fpCanon != "" && canon == fpCanon {
							spVal[inst.Results[0].ID] = fpDelta
						}
					}
				case core.OpCopy:
					if len(inst.Operands) > 0 && len(inst.Results) > 0 && inst.Operands[0].Kind == core.OperandValue {
						if v, ok := spVal[inst.Operands[0].Value]; ok {
							spVal[inst.Results[0].ID] = v
						}
						if v, ok := constVal[inst.Operands[0].Value]; ok {
							constVal[inst.Results[0].ID] = v
						}
					}
				case core.OpAdd, core.OpSub:
					if len(inst.Operands) >= 2 && len(inst.Results) > 0 {
						if base, ok := spVal[inst.Operands[0].Value]; ok {
							var delta int64
							hasDelta := false
							if inst.Operands[1].Kind == core.OperandConstant {
								delta, hasDelta = int64(literalUint64(inst.Operands[1].Literal)), true
							} else if inst.Operands[1].Kind == core.OperandValue {
								delta, hasDelta = constVal[inst.Operands[1].Value]
							}
							if hasDelta {
								if inst.Kind == core.OpSub {
									delta = -delta
								}
								spVal[inst.Results[0].ID] = base + delta
							}
						}
					}
				case core.OpWriteRegister:
					if len(inst.Operands) >= 2 && inst.Operands[1].Kind == core.OperandValue {
						canon := registerViewFor(inst.Operands[0].Name, inst.Operands[0].Type.Bits, facts.Registers).canonical
						if d, ok := spVal[inst.Operands[1].Value]; ok {
							if canon == spCanon {
								curSP = d
								if curSP < steadySP {
									steadySP = curSP
								}
							} else if fpCanon != "" && canon == fpCanon {
								fpDelta = d
								hasFP = true
							}
						}
					}
				}
			}
		}
		// Scan all blocks using live SP in block 0 (handling single-block functions
		// whose prologue and epilogue share block 0) and steadySP in later blocks.
		homeSpills := 0
		takesHomeAddr := false
		for bi, b := range fn.Blocks {
			bConst := make(map[core.ValueID]int64)
			bSP := make(map[core.ValueID]int64)
			bRegVal := make(map[core.ValueID]string)
			curSP := steadySP
			curFP := fpDelta
			curHasFP := hasFP
			if bi == 0 {
				curSP = 0
				curHasFP = false
			}
			for _, inst := range b.Instructions {
				switch inst.Kind {
				case core.OpConstant:
					if len(inst.Operands) > 0 && len(inst.Results) > 0 {
						bConst[inst.Results[0].ID] = int64(literalUint64(inst.Operands[0].Literal))
					}
				case core.OpReadRegister:
					if len(inst.Operands) > 0 && len(inst.Results) > 0 {
						canon := registerViewFor(inst.Operands[0].Name, inst.Operands[0].Type.Bits, facts.Registers).canonical
						if canon == spCanon {
							bSP[inst.Results[0].ID] = curSP
						} else if curHasFP && fpCanon != "" && canon == fpCanon {
							bSP[inst.Results[0].ID] = curFP
						} else if canon != "" {
							bRegVal[inst.Results[0].ID] = canon
						}
					}
				case core.OpCopy:
					if len(inst.Operands) > 0 && len(inst.Results) > 0 && inst.Operands[0].Kind == core.OperandValue {
						if v, ok := bSP[inst.Operands[0].Value]; ok {
							bSP[inst.Results[0].ID] = v
						}
						if v, ok := bConst[inst.Operands[0].Value]; ok {
							bConst[inst.Results[0].ID] = v
						}
						if r, ok := bRegVal[inst.Operands[0].Value]; ok {
							bRegVal[inst.Results[0].ID] = r
						}
					}
				case core.OpAdd, core.OpSub:
					if len(inst.Operands) >= 2 && len(inst.Results) > 0 {
						if base, ok := bSP[inst.Operands[0].Value]; ok {
							var delta int64
							hasDelta := false
							if inst.Operands[1].Kind == core.OperandConstant {
								delta, hasDelta = int64(literalUint64(inst.Operands[1].Literal)), true
							} else if inst.Operands[1].Kind == core.OperandValue {
								delta, hasDelta = bConst[inst.Operands[1].Value]
							}
							if hasDelta {
								if inst.Kind == core.OpSub {
									delta = -delta
								}
								bSP[inst.Results[0].ID] = base + delta
							}
						}
					}
				case core.OpWriteRegister:
					if len(inst.Operands) >= 2 && inst.Operands[1].Kind == core.OperandValue {
						canon := registerViewFor(inst.Operands[0].Name, inst.Operands[0].Type.Bits, facts.Registers).canonical
						if d, ok := bSP[inst.Operands[1].Value]; ok {
							if canon == spCanon {
								curSP = d
							} else if fpCanon != "" && canon == fpCanon {
								curFP = d
								curHasFP = true
							} else if isWin64 && (d == 0x08 || d == 0x10 || d == 0x18 || d == 0x20) {
								// Register received a pointer into home space (e.g. `lea rax, [rsp+0x58]`).
								bSP[inst.Operands[1].Value] = d
								if canon != "" {
									takesHomeAddr = true
								}
							}
						}
					}
				case core.OpStore:
					if isWin64 && len(inst.Operands) >= 2 && inst.Operands[0].Kind == core.OperandValue && inst.Operands[1].Kind == core.OperandValue {
						if dstOff, ok := bSP[inst.Operands[0].Value]; ok && (dstOff == 0x08 || dstOff == 0x10 || dstOff == 0x18 || dstOff == 0x20) {
							if srcReg, okR := bRegVal[inst.Operands[1].Value]; okR {
								if _, isArg := argIdx[srcReg]; isArg {
									homeSpills++
								}
							}
						}
						if valOff, ok := bSP[inst.Operands[1].Value]; ok && (valOff == 0x08 || valOff == 0x10 || valOff == 0x18 || valOff == 0x20) {
							takesHomeAddr = true
						}
					}
				case core.OpLoad:
					if len(inst.Operands) > 0 && inst.Operands[0].Kind == core.OperandValue {
						if off, ok := bSP[inst.Operands[0].Value]; ok && off >= calleeStackBase {
							slot := int((off - calleeStackBase) / slotSize)
							subOff := (off - calleeStackBase) % slotSize
							width := slotSize
							if len(inst.Results) > 0 && inst.Results[0].Type.Bits > 0 {
								width = int64(inst.Results[0].Type.Bits / 8)
							}
							if width > 0 && subOff+width <= slotSize && slot >= 0 && slot < 16 && regCount+slot+1 > totalArity {
								totalArity = regCount + slot + 1
							}
						}
					}
				}
			}
		}
		if isWin64 && homeSpills >= 2 && takesHomeAddr {
			win64Vararg = true
			if totalArity < 8 {
				totalArity = 8
			}
		}
	}
	return regArity, totalArity, win64Vararg, clobberMask, isLeaf
}

func analyzeFunctionFloatABI(fn core.Function, facts core.ArchFacts, pointer int64) (win64FloatMask uint8, sysvFloatOnly int, sysvMixedFloatMask uint8, floatMaxSlot int) {
	if fpReturnRegName(facts.Registers) == "" || facts.Registers.StackArguments || len(fn.Blocks) == 0 {
		return 0, 0, 0, 0
	}
	entryFloat := analyzeEntryFloatArgs(fn, facts)
	if len(entryFloat) == 0 {
		return 0, 0, 0, 0
	}
	argRegs := facts.Registers.Arguments
	entryInt := analyzeEntryIntArgs(fn, facts, argRegs)
	isWin64 := facts.Registers.Naming == core.RegisterNamingX86 && len(argRegs) == 4 && strings.EqualFold(argRegs[0], "rcx") && pointer == 8
	if isWin64 {
		for i, reg := range argRegs {
			canon := registerViewFor(reg, 0, facts.Registers).canonical
			if entryInt[canon] {
				continue
			}
			xmmName := fmt.Sprintf("xmm%d", i)
			if _, ok := entryFloat[xmmName]; ok {
				win64FloatMask |= 1 << uint(i)
				if i+1 > floatMaxSlot {
					floatMaxSlot = i + 1
				}
			}
		}
		return win64FloatMask, 0, 0, floatMaxSlot
	}
	maxXMM := -1
	var mixedMask uint8
	if isARM32RegisterModel(facts.Registers) {
		for i := 0; i < 8; i++ {
			_, hasS := entryFloat[fmt.Sprintf("s%d", i)]
			_, hasD := entryFloat[fmt.Sprintf("d%d", i)]
			if hasS || hasD {
				maxXMM = i
				mixedMask |= 1 << uint(i)
			}
		}
	} else {
		for i := 0; i < 8; i++ {
			if _, ok := entryFloat[fpArgRegName(facts.Registers, i)]; ok {
				maxXMM = i
				mixedMask |= 1 << uint(i)
			}
		}
	}
	if maxXMM < 0 {
		return 0, 0, 0, 0
	}
	if len(entryInt) == 0 {
		return 0, maxXMM + 1, 0, 0
	}
	return 0, 0, mixedMask, 0
}

func analyzeFunctionReturnsFP(fn core.Function, facts core.ArchFacts) (core.ValueType, bool) {
	fpRet := fpReturnRegName(facts.Registers)
	if fpRet == "" || len(fn.Blocks) == 0 {
		return core.ValueType{}, false
	}
	retCanon := ""
	if facts.Registers.Return != "" {
		retCanon = registerViewFor(facts.Registers.Return, 0, facts.Registers).canonical
	}
	hasRet := false
	var fpType core.ValueType
	for _, block := range fn.Blocks {
		if len(block.Instructions) == 0 {
			continue
		}
		last := block.Instructions[len(block.Instructions)-1]
		if last.Kind != core.OpReturn {
			continue
		}
		hasRet = true
		sawFP := false
		sawInt := false
		for i := len(block.Instructions) - 2; i >= 0; i-- {
			inst := block.Instructions[i]
			if inst.Kind == core.OpCall {
				// Without interprocedural return types across arbitrary order,
				// stop conservatively on an integer call preceding return.
				sawInt = true
				break
			}
			if inst.Kind != core.OpWriteRegister || len(inst.Operands) < 1 {
				continue
			}
			canon := registerViewFor(inst.Operands[0].Name, inst.Operands[0].Type.Bits, facts.Registers).canonical
			if isFPReturnReg(facts.Registers, canon) && inst.Operands[0].Type.Kind == core.TypeFloat {
				sawFP = true
				if fpType.Kind == "" {
					fpType = inst.Operands[0].Type
				}
				break
			}
			if retCanon != "" && canon == retCanon {
				sawInt = true
				break
			}
		}
		if !sawFP || sawInt {
			return core.ValueType{}, false
		}
	}
	if !hasRet || fpType.Kind != core.TypeFloat {
		return core.ValueType{}, false
	}
	if fpType.Bits != 32 && fpType.Bits != 64 {
		fpType.Bits = 64
	}
	return fpType, true
}

func analyzeCallerContiguousArgs(functions []core.Function, defaultFacts core.ArchFacts, pointer int64, funcNameByAddr map[uint64]string, internalClobbers map[string]uint32, out map[string]int) {
	if defaultFacts.Registers.StackArguments {
		return
	}
	argRegs := defaultFacts.Registers.Arguments
	if len(argRegs) == 0 || len(argRegs) > 16 {
		return
	}
	argIdx := make(map[string]int, len(argRegs))
	for i, name := range argRegs {
		if canon := registerViewFor(name, 0, defaultFacts.Registers).canonical; canon != "" {
			argIdx[canon] = i
		}
	}
	for _, fn := range functions {
		divValues := make(map[core.ValueID]bool)
		preds := make(map[core.BlockID]int, len(fn.Blocks))
		blockOutMask := make(map[core.BlockID]uint32, len(fn.Blocks))
		for _, b := range fn.Blocks {
			for _, inst := range b.Instructions {
				switch inst.Kind {
				case core.OpIntrinsic:
					if len(inst.Operands) > 0 && (strings.HasPrefix(inst.Operands[0].Name, "x86.div.") || strings.HasPrefix(inst.Operands[0].Name, "x86.idiv.")) {
						for _, res := range inst.Results {
							divValues[res.ID] = true
						}
					}
				case core.OpJump, core.OpBranch, core.OpSwitch:
					for _, tid := range inst.Targets {
						preds[tid]++
					}
				}
			}
		}
		for _, b := range fn.Blocks {
			mask := blockOutMask[b.ID]
			if len(b.Instructions) == 0 {
				continue
			}
			for _, inst := range b.Instructions {
				switch inst.Kind {
				case core.OpWriteRegister:
					if len(inst.Operands) < 2 {
						continue
					}
					if inst.Operands[1].Kind == core.OperandValue && divValues[inst.Operands[1].Value] {
						continue
					}
					canon := registerViewFor(inst.Operands[0].Name, inst.Operands[0].Type.Bits, defaultFacts.Registers).canonical
					if idx, ok := argIdx[canon]; ok {
						mask |= uint32(1) << uint(idx)
					}
				case core.OpCall:
					if len(inst.Operands) > 0 {
						calleeName := ""
						altCallee := ""
						op := inst.Operands[0]
						switch op.Kind {
						case core.OperandConstant:
							addr := literalUint64(op.Literal)
							if pointer == 4 && defaultFacts.Frame.ReturnAddress == "lr" {
								addr &^= 1
							}
							calleeName = funcNameByAddr[addr]
							altCallee = fmt.Sprintf("sub_0x%x", addr)
						case core.OperandSymbol:
							calleeName = op.Name
						}
						if mask != 0 && (calleeName != "" || altCallee != "") {
							writtenArity := 32 - bits.LeadingZeros32(mask)
							if writtenArity > len(argRegs) {
								writtenArity = len(argRegs)
							}
							if calleeName != "" && writtenArity > out[calleeName] {
								out[calleeName] = writtenArity
							}
							if altCallee != "" && writtenArity > out[altCallee] {
								out[altCallee] = writtenArity
							}
						}
						clobbers, knownLeaf := internalClobbers[calleeName]
						if !knownLeaf && altCallee != "" {
							clobbers, knownLeaf = internalClobbers[altCallee]
						}
						if knownLeaf {
							mask &^= clobbers
						} else {
							mask = 0
						}
					}
				case core.OpJump:
					if len(inst.Targets) == 1 && preds[inst.Targets[0]] == 1 {
						blockOutMask[inst.Targets[0]] = mask
					}
				}
			}
		}
	}
}

func propagateInterproceduralArity(ir *core.LowIR, pointer int64, funcNameByAddr map[uint64]string, callerContiguousArgs map[string]int, internalArity map[string]int, internalTotalArity map[string]int) {
	if ir == nil || len(ir.Functions) == 0 {
		return
	}
	type directCallSite struct {
		calleeName string
		altCallee  string
		liveMask   uint32
	}
	type fnForwardInfo struct {
		name        string
		altName     string
		argCount    int
		directCalls []directCallSite
	}
	bumpArity := func(name, altName string, arity int) bool {
		changed := false
		if name != "" {
			if arity > internalArity[name] {
				internalArity[name] = arity
				changed = true
			}
			if arity > internalTotalArity[name] {
				internalTotalArity[name] = arity
			}
		}
		if altName != "" {
			if arity > internalArity[altName] {
				internalArity[altName] = arity
				changed = true
			}
			if arity > internalTotalArity[altName] {
				internalTotalArity[altName] = arity
			}
		}
		return changed
	}
	resolveCallee := func(op core.Operand, fnFacts core.ArchFacts) (string, string) {
		switch op.Kind {
		case core.OperandConstant:
			addr := literalUint64(op.Literal)
			if pointer == 4 && fnFacts.Frame.ReturnAddress == "lr" {
				addr &^= 1
			}
			return funcNameByAddr[addr], fmt.Sprintf("sub_0x%x", addr)
		case core.OperandSymbol:
			return op.Name, ""
		default:
			return "", ""
		}
	}

	fnInfos := make([]fnForwardInfo, 0, len(ir.Functions))
	for _, fn := range ir.Functions {
		fnFacts := ir.FactsFor(fn)
		if fnFacts.Registers.StackArguments || len(fn.Blocks) == 0 {
			continue
		}
		argRegs := fnFacts.Registers.Arguments
		if len(argRegs) == 0 || len(argRegs) > 16 {
			continue
		}
		argIdx := make(map[string]int, len(argRegs))
		for i, name := range argRegs {
			if canon := registerViewFor(name, 0, fnFacts.Registers).canonical; canon != "" {
				argIdx[canon] = i
			}
		}
		allMask := uint32((1 << uint(len(argRegs))) - 1)
		n := len(fn.Blocks)
		if n == 0 {
			continue
		}
		blockIndex := make(map[core.BlockID]int, n)
		for i, b := range fn.Blocks {
			blockIndex[b.ID] = i
		}
		succs := make(map[core.BlockID][]core.BlockID, n)
		localDef := make([]uint32, n)
		for i, b := range fn.Blocks {
			var d uint32
			for _, inst := range b.Instructions {
				switch inst.Kind {
				case core.OpWriteRegister:
					if len(inst.Operands) == 0 {
						continue
					}
					v := registerViewFor(inst.Operands[0].Name, inst.Operands[0].Type.Bits, fnFacts.Registers)
					if !v.partial() {
						if idx, ok := argIdx[v.canonical]; ok {
							d |= uint32(1) << uint(idx)
						}
					}
				case core.OpCall:
					d |= allMask
				case core.OpJump, core.OpBranch, core.OpSwitch:
					for _, tid := range inst.Targets {
						succs[b.ID] = append(succs[b.ID], tid)
					}
				}
			}
			localDef[i] = d
		}
		entry := fn.Blocks[0].ID
		rank := make(map[core.BlockID]int, n)
		for i, id := range reversePostorder(entry, succs) {
			rank[id] = i
		}
		for i, b := range fn.Blocks {
			if _, ok := rank[b.ID]; !ok {
				rank[b.ID] = len(rank) + i
			}
		}
		reachable := make([]bool, n)
		mustDefIn := make([]uint32, n)
		for i := 1; i < n; i++ {
			mustDefIn[i] = allMask
		}
		queue := &rpoBlockQueue{rank: rank}
		heap.Init(queue)
		heap.Push(queue, entry)
		inQueue := map[core.BlockID]bool{entry: true}
		reachable[0] = true
		for queue.Len() > 0 {
			bid := heap.Pop(queue).(core.BlockID)
			inQueue[bid] = false
			i, ok := blockIndex[bid]
			if !ok {
				continue
			}
			out := mustDefIn[i] | localDef[i]
			for _, tid := range succs[bid] {
				si, ok := blockIndex[tid]
				if !ok {
					continue
				}
				if !reachable[si] {
					reachable[si] = true
					mustDefIn[si] = out
					if !inQueue[tid] {
						inQueue[tid] = true
						heap.Push(queue, tid)
					}
					continue
				}
				next := mustDefIn[si] & out
				if next != mustDefIn[si] {
					mustDefIn[si] = next
					if !inQueue[tid] {
						inQueue[tid] = true
						heap.Push(queue, tid)
					}
				}
			}
		}

		name := functionName(fn)
		altName := ""
		if fn.Address != 0 {
			altName = fmt.Sprintf("sub_0x%x", fn.Address)
		}
		var indirectLiveMask uint32
		var directCalls []directCallSite
		for i, b := range fn.Blocks {
			if !reachable[i] {
				continue
			}
			d := mustDefIn[i]
			for _, inst := range b.Instructions {
				switch inst.Kind {
				case core.OpCall:
					liveMask := allMask &^ d
					if liveMask != 0 && len(inst.Operands) > 0 {
						op := inst.Operands[0]
						if op.Kind == core.OperandValue {
							indirectLiveMask |= liveMask
						} else {
							cn, ac := resolveCallee(op, fnFacts)
							if cn != "" || ac != "" {
								directCalls = append(directCalls, directCallSite{calleeName: cn, altCallee: ac, liveMask: liveMask})
							}
						}
					}
					d |= allMask
				case core.OpJump:
					if len(inst.Targets) == 0 && len(inst.Operands) > 0 {
						liveMask := allMask &^ d
						if liveMask != 0 {
							cn, ac := resolveCallee(inst.Operands[0], fnFacts)
							if cn != "" || ac != "" {
								directCalls = append(directCalls, directCallSite{calleeName: cn, altCallee: ac, liveMask: liveMask})
							}
						}
					}
				case core.OpWriteRegister:
					if len(inst.Operands) == 0 {
						continue
					}
					v := registerViewFor(inst.Operands[0].Name, inst.Operands[0].Type.Bits, fnFacts.Registers)
					if !v.partial() {
						if idx, ok := argIdx[v.canonical]; ok {
							d |= uint32(1) << uint(idx)
						}
					}
				}
			}
		}

		// Phase 1: indirect-call forwarded arity from callers' contiguous writes.
		if indirectLiveMask != 0 {
			fwd := 0
			if name != "" {
				fwd = callerContiguousArgs[name]
			}
			if altName != "" && callerContiguousArgs[altName] > fwd {
				fwd = callerContiguousArgs[altName]
			}
			if fwd > len(argRegs) {
				fwd = len(argRegs)
			}
			if fwd > 0 {
				fwdMask := uint32((1<<uint(fwd))-1) & indirectLiveMask
				if fwdMask != 0 {
					arity := 32 - bits.LeadingZeros32(fwdMask)
					bumpArity(name, altName, arity)
				}
			}
		}

		if len(directCalls) > 0 {
			fnInfos = append(fnInfos, fnForwardInfo{
				name:        name,
				altName:     altName,
				argCount:    len(argRegs),
				directCalls: directCalls,
			})
		}
	}

	if len(fnInfos) == 0 {
		return
	}
	// Phase 2: transitive pass-through arity propagation over the reverse
	// call graph. Each caller is reevaluated only when a callee arity grows.
	type arityEdge struct {
		from int
		site directCallSite
	}
	dependents := make(map[string][]arityEdge)
	for idx := range fnInfos {
		info := &fnInfos[idx]
		for _, site := range info.directCalls {
			if site.calleeName != "" {
				dependents[site.calleeName] = append(dependents[site.calleeName], arityEdge{from: idx, site: site})
			}
			if site.altCallee != "" && site.altCallee != site.calleeName {
				dependents[site.altCallee] = append(dependents[site.altCallee], arityEdge{from: idx, site: site})
			}
		}
	}
	queue := make([]int, 0, len(fnInfos))
	inQueue := make([]bool, len(fnInfos))
	for i := range fnInfos {
		queue = append(queue, i)
		inQueue[i] = true
	}
	enqueueDependents := func(name, altName string) {
		add := func(key string) {
			if key == "" {
				return
			}
			for _, edge := range dependents[key] {
				if !inQueue[edge.from] {
					inQueue[edge.from] = true
					queue = append(queue, edge.from)
				}
			}
		}
		add(name)
		if altName != "" && altName != name {
			add(altName)
		}
	}
	for len(queue) > 0 {
		idx := queue[0]
		queue = queue[1:]
		inQueue[idx] = false
		info := &fnInfos[idx]
		best := 0
		for _, site := range info.directCalls {
			calleeArity := 0
			if site.calleeName != "" {
				if ia := internalArity[site.calleeName]; ia > calleeArity {
					calleeArity = ia
				}
			}
			if site.altCallee != "" {
				if ia := internalArity[site.altCallee]; ia > calleeArity {
					calleeArity = ia
				}
			}
			if calleeArity > info.argCount {
				calleeArity = info.argCount
			}
			if calleeArity == 0 {
				continue
			}
			forwarded := uint32((1<<uint(calleeArity))-1) & site.liveMask
			if forwarded == 0 {
				continue
			}
			arity := 32 - bits.LeadingZeros32(forwarded)
			if arity > best {
				best = arity
			}
		}
		if best > 0 && bumpArity(info.name, info.altName, best) {
			enqueueDependents(info.name, info.altName)
		}
	}
}

func (c *converter) emitTailCall(instruction core.Instruction, target ssa.Value) {
	if target == nil {
		c.addDiagnostic("lowir2ssa-tail-call", fmt.Sprintf("tail call at 0x%x has no target", instruction.Address))
		c.builder.EmitReturn(nil)
		return
	}
	local := c.localArgs
	if local > 0 && len(instruction.Operands) > 0 && instruction.Operands[0].Kind == core.OperandSymbol {
		if def, ok := funcdefs.Lookup(instruction.Operands[0].Name); ok {
			local = max(local, len(def.Params))
		}
	}
	c.callHadPrior = c.calledInPath
	args := c.captureArguments(target.GetName()) // A tail jump can follow arithmetic in earlier blocks. If the caller
	// prepares a prefix at the jump, earlier registers already consumed
	// as intermediate values are not evidence for a longer argument list.
	for local > 0 && len(args) > local && len(args) <= len(c.inputArgs) && c.inputArgs[len(args)-1] == argumentConsumed {
		args = args[:len(args)-1]
	}
	if c.facts.Registers.StackArguments {
		args = append(args, c.stackArguments()...)
		c.stackStores = c.stackStores[:0]
	}
	clear(c.win64StackArgs)
	if fa := c.functionArguments(); len(args) == 0 {
		args = fa
	}
	// A msgSend stub forwards its explicit method arguments from x2... to the
	// tail-called objc_msgSend. They are bound as contiguous source parameters
	// at setup, so include them after the receiver and selector.
	if curColons, ok := objcMsgSendStubSelector(functionName(c.sourceFunction)); ok && curColons > 0 {
		names := c.argumentRegisters()
		for index := 0; index < curColons && index+2 < len(names); index++ {
			args = append(args, c.registerValue(c.registerView(names[index+2], 0)))
		}
	}
	call := c.builder.EmitCall(c.builder.NewCall(target, args))
	if call == nil {
		c.addDiagnostic("lowir2ssa-tail-call", fmt.Sprintf("builder dropped the tail call at 0x%x", instruction.Address))
		c.builder.EmitReturn(nil)
		return
	}
	c.setResult(instruction, call)
	c.invalidateMemoryOnCall(args)
	c.markCallMemory(target, call, args)
	c.applyCallMemoryEffects(target, call, args)
	c.builder.EmitReturn([]ssa.Value{call})
}

func (c *converter) emitBranchExitStub(instruction core.Instruction, slotName string, slot core.BranchSlot) *ssa.BasicBlock {
	origBlock := c.builder.CurrentBlock
	c.branchExitSeq++
	label := fmt.Sprintf("branch_%s_%d", slotName, c.branchExitSeq)
	if slot.Kind == core.BranchSlotExternal && slot.Address != 0 {
		label = fmt.Sprintf("ext_0x%x_%d", slot.Address, c.branchExitSeq)
	}
	stub := c.function.NewBasicBlock(label)
	if stub == nil {
		return nil
	}
	c.builder.CurrentBlock = stub
	switch slot.Kind {
	case core.BranchSlotExternal:
		if slot.Address != 0 {
			c.addDiagnostic("lowir2ssa-incomplete-branch", fmt.Sprintf("branch at 0x%x %s targets external 0x%x", instruction.Address, slotName, slot.Address))
			arg := c.newConstant(slot.Address, c.typeFor(integerType(64)))
			c.builder.EmitCall(c.builder.NewCall(c.externFunction("__reify_external_branch"), []ssa.Value{arg}))
		} else {
			sym := slot.Symbol
			if sym == "" {
				sym = "external"
			}
			c.addDiagnostic("lowir2ssa-incomplete-branch", fmt.Sprintf("branch at 0x%x %s targets external symbol %s", instruction.Address, slotName, sym))
			arg := c.builder.EmitConstInst(sym)
			c.builder.EmitCall(c.builder.NewCall(c.externFunction("__reify_unresolved_branch"), []ssa.Value{arg}))
		}
	default:
		reason := slot.Reason
		if reason == "" {
			reason = "unresolved"
		}
		if slot.Address != 0 {
			reason = fmt.Sprintf("%s@0x%x", reason, slot.Address)
		}
		c.addDiagnostic("lowir2ssa-incomplete-branch", fmt.Sprintf("branch at 0x%x %s is unresolved (%s)", instruction.Address, slotName, reason))
		arg := c.builder.EmitConstInst(reason)
		c.builder.EmitCall(c.builder.NewCall(c.externFunction("__reify_unresolved_branch"), []ssa.Value{arg}))
	}
	c.builder.EmitReturn(nil)
	c.builder.CurrentBlock = origBlock
	return stub
}

func (c *converter) resolveBranchTarget(instruction core.Instruction, slotName string, slot core.BranchSlot) *ssa.BasicBlock {
	if slot.Kind == core.BranchSlotLocal {
		if block, ok := c.getBlock(slot.Block); ok {
			return block
		}
		slot = core.UnresolvedBranchSlot("missing-local-block", slot.Address)
	}
	return c.emitBranchExitStub(instruction, slotName, slot)
}

func (c *converter) emitBranch(instruction core.Instruction) {
	condition := c.operandValue(firstOperand(instruction.Operands))
	if condition == nil {
		c.addDiagnostic("lowir2ssa-missing-condition", fmt.Sprintf("branch at 0x%x has no condition", instruction.Address))
		c.builder.EmitReturn(nil)
		return
	}
	slots := instruction.ResolveBranchSlots()
	// When both branch slots point to the same local target, collapse the
	// control-flow destination after condition evaluation has already been
	// emitted (preserving condition side effects without duplicate CFG edges).
	if slots[0].Kind == core.BranchSlotLocal &&
		slots[1].Kind == core.BranchSlotLocal &&
		slots[0].Block == slots[1].Block {
		if target, ok := c.getBlock(slots[0].Block); ok {
			c.builder.EmitJump(target)
			return
		}
	}
	trueBlock := c.resolveBranchTarget(instruction, "taken", slots[0])
	falseBlock := c.resolveBranchTarget(instruction, "fallthrough", slots[1])
	if trueBlock == nil && falseBlock == nil {
		c.addDiagnostic("lowir2ssa-incomplete-branch", fmt.Sprintf("branch at 0x%x has no resolved targets", instruction.Address))
		c.builder.EmitReturn(nil)
		return
	}
	c.emitIf(condition, trueBlock, falseBlock)
}

func (c *converter) emitIf(condition ssa.Value, trueBlock, falseBlock *ssa.BasicBlock) {
	ifInstruction := c.builder.EmitIf()
	if ifInstruction == nil {
		return
	}
	ifInstruction.Cond = condition.GetId()
	condition.AddUser(ifInstruction)
	if trueBlock != nil {
		ifInstruction.True = trueBlock.GetId()
		c.builder.CurrentBlock.AddSucc(trueBlock)
	}
	if falseBlock != nil {
		ifInstruction.False = falseBlock.GetId()
		if falseBlock != trueBlock {
			c.builder.CurrentBlock.AddSucc(falseBlock)
		}
	}
	c.builder.CurrentBlock.SetConditionInstID(ifInstruction.GetId())
	c.builder.CurrentBlock.SetConditionFromValue(condition, "if")
}

func (c *converter) targetBlocks(ids []core.BlockID) []*ssa.BasicBlock {
	var targets []*ssa.BasicBlock
	for _, id := range ids {
		if block, ok := c.getBlock(id); ok {
			targets = append(targets, block)
		}
	}
	return targets
}

func (c *converter) operandValues(operands []core.Operand) []ssa.Value {
	values := make([]ssa.Value, 0, len(operands))
	for _, operand := range operands {
		values = append(values, c.operandValue(operand))
	}
	return values
}

func (c *converter) operandValue(operand core.Operand) ssa.Value {
	switch operand.Kind {
	case core.OperandValue:
		if value, ok := c.getVal(operand.Value); ok {
			return value
		}
		c.addDiagnostic("lowir2ssa-missing-value", fmt.Sprintf("value v%d is not defined", operand.Value))
		return c.undefinedValue(fmt.Sprintf("missing.v%d", operand.Value))
	case core.OperandConstant:
		return c.constValue(operand)
	case core.OperandRegister:
		view := c.registerView(operand.Name, operand.Type.Bits)
		if view.canonical == "" {
			return c.builder.EmitConstInst(operand.Name)
		}
		value := c.registerValue(view)
		if value != nil && view.narrow() {
			value = c.extractRegister(value, view)
		}
		return value
	case core.OperandSymbol:
		return c.builder.EmitConstInst(operand.Name)
	default:
		return c.builder.EmitConstInst(string(operand.Kind))
	}
}

func (c *converter) constValue(operand core.Operand) ssa.Value {
	if len(operand.Literal) > 8 {
		c.addDiagnostic("lowir2ssa-wide-constant", "a constant wider than 64 bits was preserved as hexadecimal text")
		return c.builder.EmitConstInst("0x" + hex.EncodeToString(operand.Literal))
	}
	value := literalUint64(operand.Literal)
	if operand.Type.Kind == core.TypeFloat {
		if operand.Type.Bits == 32 {
			return c.newConstant(math.Float32frombits(uint32(value)), c.typeFor(operand.Type))
		}
		return c.newConstant(math.Float64frombits(value), c.typeFor(operand.Type))
	}
	return c.newConstant(value, c.typeFor(operand.Type))
}

func isFloatSSAType(typ ssa.Type) bool {
	if typ == nil {
		return false
	}
	return typ.GetTypeKind() == ssa.NumberTypeKind && strings.HasPrefix(typ.String(), "f")
}

func isARM32RegisterModel(model core.RegisterModel) bool {
	return model.Naming == core.RegisterNamingPlain && model.Width == 32 &&
		model.Return == "r0" && len(model.Arguments) == 4 && model.Arguments[0] == "r0"
}

func parseNumberedReg(name string, prefix byte, maxIdx int) (int, bool) {
	if len(name) < 2 || len(name) > 3 || name[0] != prefix {
		return 0, false
	}
	idx := 0
	for i := 1; i < len(name); i++ {
		ch := name[i]
		if ch < '0' || ch > '9' {
			return 0, false
		}
		idx = idx*10 + int(ch-'0')
	}
	if idx > maxIdx || (len(name) == 3 && name[1] == '0') {
		return 0, false
	}
	return idx, true
}

func fpReturnRegName(model core.RegisterModel) string {
	switch model.Naming {
	case core.RegisterNamingX86:
		if model.Width == 32 {
			return "st0"
		}
		return "xmm0"
	case core.RegisterNamingAArch64:
		return "d0"
	default:
		if isARM32RegisterModel(model) {
			return "s0"
		}
		return ""
	}
}

func isFPReturnReg(model core.RegisterModel, canonical string) bool {
	if canonical == "" {
		return false
	}
	if isARM32RegisterModel(model) {
		return canonical == "s0" || canonical == "d0"
	}
	fpRet := fpReturnRegName(model)
	return fpRet != "" && canonical == fpRet
}

func fpReturnRegNameForType(model core.RegisterModel, typ core.ValueType) string {
	if isARM32RegisterModel(model) {
		if typ.Bits == 64 {
			return "d0"
		}
		return "s0"
	}
	return fpReturnRegName(model)
}

func fpArgRegName(model core.RegisterModel, idx int) string {
	if model.Naming == core.RegisterNamingAArch64 {
		return fmt.Sprintf("d%d", idx)
	}
	if isARM32RegisterModel(model) {
		return fmt.Sprintf("s%d", idx)
	}
	return xmmRegName(idx)
}

func fpArgRegIndex(model core.RegisterModel, canonical string) (int, bool) {
	switch model.Naming {
	case core.RegisterNamingX86:
		if len(canonical) == 4 && strings.HasPrefix(canonical, "xmm") && canonical[3] >= '0' && canonical[3] <= '7' {
			return int(canonical[3] - '0'), true
		}
	case core.RegisterNamingAArch64:
		if len(canonical) == 2 && canonical[0] == 'd' && canonical[1] >= '0' && canonical[1] <= '7' {
			return int(canonical[1] - '0'), true
		}
	default:
		if isARM32RegisterModel(model) {
			if idx, ok := parseNumberedReg(canonical, 's', 7); ok {
				return idx, true
			}
			if idx, ok := parseNumberedReg(canonical, 'd', 7); ok {
				return idx, true
			}
		}
	}
	return 0, false
}

func isXMMArgumentReg(model core.RegisterModel, canonical string) bool {
	_, ok := fpArgRegIndex(model, canonical)
	return ok
}

func (c *converter) initialBlockXMMArguments(blockID core.BlockID) uint8 {
	var result uint8
	preds := c.predsOf[blockID]
	saw := false
	for _, pred := range preds {
		if pred == blockID || !c.isConverted(pred) {
			continue
		}
		result |= c.getBlockXMMArgs(pred)
		saw = true
	}
	if saw {
		return result
	}
	if idom, ok := c.idom[blockID]; ok && idom != 0 && idom != blockID && c.isConverted(idom) {
		return c.getBlockXMMArgs(idom)
	}
	return 0
}

func (c *converter) initialBlockCalled(blockID core.BlockID) bool {
	preds := c.predsOf[blockID]
	saw := false
	for _, pred := range preds {
		if pred == blockID || !c.isConverted(pred) {
			continue
		}
		saw = true
		if c.getBlockCalled(pred) {
			return true
		}
	}
	if saw {
		return false
	}
	if idom, ok := c.idom[blockID]; ok && idom != 0 && idom != blockID && c.isConverted(idom) {
		return c.getBlockCalled(idom)
	}
	return false
}

func (c *converter) initialBlockArguments(blockID core.BlockID) uint32 {
	var result uint32
	preds := c.predsOf[blockID]
	if len(preds) == 0 {
		return 0
	}
	saw := false
	for _, pred := range preds {
		if pred == blockID || !c.isConverted(pred) {
			continue
		}
		result |= c.getBlockArgs(pred)
		saw = true
	}
	if saw {
		return result
	}
	if idom, ok := c.idom[blockID]; ok && idom != 0 && idom != blockID && c.isConverted(idom) {
		return c.getBlockArgs(idom)
	}
	return 0
}

func (c *converter) initialBlockRetLive(blockID core.BlockID) retLiveness {
	preds := c.predsOf[blockID]
	if len(preds) == 0 {
		if c.hasFPArg0 {
			return retLiveness{xmm0IsFloat: true, xmm0Unread: true, lastIsFP: true, fpReg: c.hasFPArg0Reg}
		}
		return retLiveness{}
	}
	var merged retLiveness
	saw := false
	allLastFP := true
	for _, pred := range preds {
		if !c.isConverted(pred) {
			continue
		}
		p := c.getBlockRetLive(pred)
		if !saw {
			merged = p
			allLastFP = p.lastIsFP
			saw = true
			continue
		}
		merged.xmm0IsFloat = merged.xmm0IsFloat || p.xmm0IsFloat
		merged.xmm0Unread = merged.xmm0Unread || p.xmm0Unread
		merged.raxUnread = merged.raxUnread || p.raxUnread
		if merged.fpReg == "" && p.fpReg != "" {
			merged.fpReg = p.fpReg
		}
		allLastFP = allLastFP && p.lastIsFP
	}
	if saw {
		merged.lastIsFP = allLastFP
		return merged
	}
	if idom, ok := c.idom[blockID]; ok && idom != 0 && idom != blockID && c.isConverted(idom) {
		return c.getBlockRetLive(idom)
	}
	return retLiveness{}
}

func (c *converter) shouldReturnXMM0() bool {
	if !c.retLive.xmm0IsFloat {
		return false
	}
	if c.retLive.xmm0Unread && !c.retLive.raxUnread {
		return true
	}
	return c.retLive.lastIsFP
}

// entryUpperBitsLive reports whether any read of canonical in the function
// observes bits outside [shift, shift+width) before a full-width (>=32-bit)
// write overwrites the register.
func (c *converter) entryUpperBitsLive(canonical string, width, shift uint16) bool {
	if canonical == "" || width == 0 {
		return true
	}
	retCanon := ""
	if ret := c.returnRegister(); ret != "" {
		retCanon = c.registerView(ret, 0).canonical
	}
	writtenFull := false
	for _, block := range c.sourceFunction.Blocks {
		for _, inst := range block.Instructions {
			switch inst.Kind {
			case core.OpReturn:
				if len(inst.Operands) == 0 && !writtenFull && retCanon != "" && canonical == retCanon {
					return true
				}
			case core.OpReadRegister:
				if len(inst.Operands) == 0 || writtenFull {
					continue
				}
				v := c.registerView(inst.Operands[0].Name, inst.Operands[0].Type.Bits)
				if v.canonical != canonical {
					continue
				}
				if v.width == 0 || v.width > width || v.shift != shift {
					return true
				}
			case core.OpWriteRegister:
				if len(inst.Operands) == 0 {
					continue
				}
				v := c.registerView(inst.Operands[0].Name, inst.Operands[0].Type.Bits)
				if v.canonical == canonical && !v.partial() {
					writtenFull = true
				}
			}
		}
	}
	return false
}

func (c *converter) arm64FloatCompareCondition(cc string, leftID, rightID core.ValueID) ssa.Value {
	left := c.val(leftID)
	right := c.val(rightID)
	if left == nil || right == nil {
		return nil
	}
	emitUnordered := func() ssa.Value {
		call := c.builder.EmitCall(c.builder.NewCall(c.externFunction("__reify_fp_unordered"), []ssa.Value{left, right}))
		if call != nil {
			call.SetType(c.typeFor(integerType(1)))
		}
		return call
	}
	emitNot := func(v ssa.Value) ssa.Value {
		if v == nil {
			return nil
		}
		res := c.builder.EmitUnOp(ssa.OpBitwiseNot, v)
		if res != nil {
			res.SetType(c.typeFor(integerType(1)))
		}
		return res
	}
	// ARM64 FCMP NZCV semantics:
	//   Equal     (a == b): N=0, Z=1, C=1, V=0
	//   Less      (a <  b): N=1, Z=0, C=0, V=0
	//   Greater   (a >  b): N=0, Z=0, C=1, V=0
	//   Unordered (NaN):    N=0, Z=0, C=1, V=1
	switch strings.ToLower(strings.TrimSpace(cc)) {
	case "eq":
		return c.builder.EmitBinOp(ssa.OpEq, left, right)
	case "ne":
		return c.builder.EmitBinOp(ssa.OpNotEq, left, right)
	case "mi", "lo", "cc":
		return c.builder.EmitBinOp(ssa.OpLt, left, right)
	case "pl", "hs", "cs":
		return emitNot(c.builder.EmitBinOp(ssa.OpLt, left, right))
	case "gt":
		return c.builder.EmitBinOp(ssa.OpGt, left, right)
	case "ge":
		return c.builder.EmitBinOp(ssa.OpGtEq, left, right)
	case "lt":
		return emitNot(c.builder.EmitBinOp(ssa.OpGtEq, left, right))
	case "le":
		return emitNot(c.builder.EmitBinOp(ssa.OpGt, left, right))
	case "hi":
		return emitNot(c.builder.EmitBinOp(ssa.OpLtEq, left, right))
	case "ls":
		return c.builder.EmitBinOp(ssa.OpLtEq, left, right)
	case "vs":
		return emitUnordered()
	case "vc":
		return emitNot(emitUnordered())
	}
	return nil
}

func (c *converter) floatCompareCondition(cc string, leftID, rightID core.ValueID) ssa.Value {
	left := c.val(leftID)
	right := c.val(rightID)
	if left == nil || right == nil {
		return nil
	}
	emitUnordered := func() ssa.Value {
		call := c.builder.EmitCall(c.builder.NewCall(c.externFunction("__reify_fp_unordered"), []ssa.Value{left, right}))
		if call != nil {
			call.SetType(c.typeFor(integerType(1)))
		}
		return call
	}
	emitNot := func(v ssa.Value) ssa.Value {
		if v == nil {
			return nil
		}
		res := c.builder.EmitUnOp(ssa.OpBitwiseNot, v)
		if res != nil {
			res.SetType(c.typeFor(integerType(1)))
		}
		return res
	}
	// Intel SDM UCOMISS/UCOMISD/COMISS/COMISD flag semantics:
	//   Unordered (NaN): ZF=1, PF=1, CF=1
	//   Greater (a > b): ZF=0, PF=0, CF=0
	//   Less    (a < b): ZF=0, PF=0, CF=1
	//   Equal   (a ==b): ZF=1, PF=0, CF=0
	switch strings.ToLower(strings.TrimSpace(cc)) {
	case "p", "pe":
		return emitUnordered()
	case "np", "po":
		return emitNot(emitUnordered())
	case "a", "nbe", "g", "nle":
		// CF=0 && ZF=0 -> strictly greater and ordered.
		return c.builder.EmitBinOp(ssa.OpGt, left, right)
	case "ae", "nb", "nc", "ge", "nl":
		// CF=0 -> greater-or-equal and ordered.
		return c.builder.EmitBinOp(ssa.OpGtEq, left, right)
	case "b", "c", "nae", "l", "nge":
		// CF=1 -> less or unordered, i.e. !(a >= b).
		return emitNot(c.builder.EmitBinOp(ssa.OpGtEq, left, right))
	case "be", "na", "le", "ng":
		// CF=1 || ZF=1 -> less-or-equal or unordered, i.e. !(a > b).
		return emitNot(c.builder.EmitBinOp(ssa.OpGt, left, right))
	case "e", "z":
		// ZF=1 -> equal or unordered.
		eq := c.builder.EmitBinOp(ssa.OpEq, left, right)
		unord := emitUnordered()
		if eq == nil || unord == nil {
			return eq
		}
		res := c.builder.EmitBinOp(ssa.OpOr, eq, unord)
		if res != nil {
			res.SetType(c.typeFor(integerType(1)))
		}
		return res
	case "ne", "nz":
		// ZF=0 -> ordered and not equal, i.e. !((a == b) || unordered).
		eq := c.builder.EmitBinOp(ssa.OpEq, left, right)
		unord := emitUnordered()
		if eq == nil || unord == nil {
			return c.builder.EmitBinOp(ssa.OpNotEq, left, right)
		}
		zf := c.builder.EmitBinOp(ssa.OpOr, eq, unord)
		if zf != nil {
			zf.SetType(c.typeFor(integerType(1)))
		}
		return emitNot(zf)
	}
	condition, ok := core.ParseCondition(cc)
	if !ok {
		return nil
	}
	switch condition.Op {
	case core.CompareEQ:
		return c.builder.EmitBinOp(ssa.OpEq, left, right)
	case core.CompareNE:
		return c.builder.EmitBinOp(ssa.OpNotEq, left, right)
	case core.CompareLT:
		return c.builder.EmitBinOp(ssa.OpLt, left, right)
	case core.CompareLE:
		return c.builder.EmitBinOp(ssa.OpLtEq, left, right)
	case core.CompareGT:
		return c.builder.EmitBinOp(ssa.OpGt, left, right)
	case core.CompareGE:
		return c.builder.EmitBinOp(ssa.OpGtEq, left, right)
	}
	return nil
}

func (c *converter) emitFPIntrinsic(name string, instruction core.Instruction) bool {
	switch name {
	case "fp.sqrt":
		if len(instruction.Operands) < 2 || len(instruction.Results) == 0 {
			return false
		}
		src := c.operandValue(instruction.Operands[1])
		if src == nil {
			return false
		}
		callee := "__reify_fp_sqrt64"
		if instruction.Results[0].Type.Bits == 32 || (src.GetType() != nil && src.GetType().String() == "f32") {
			callee = "__reify_fp_sqrt32"
		}
		call := c.builder.EmitCall(c.builder.NewCall(c.externFunction(callee), []ssa.Value{src}))
		if call == nil {
			return false
		}
		c.setResult(instruction, call)
		return true
	case "fp.min", "fp.max":
		if len(instruction.Operands) < 3 {
			return false
		}
		left := c.operandValue(instruction.Operands[1])
		right := c.operandValue(instruction.Operands[2])
		if left == nil || right == nil {
			return false
		}
		callee := "__reify_fp_min"
		if name == "fp.max" {
			callee = "__reify_fp_max"
		}
		call := c.builder.EmitCall(c.builder.NewCall(c.externFunction(callee), []ssa.Value{left, right}))
		if call == nil {
			return false
		}
		c.setResult(instruction, call)
		return true
	case "fp.to_bits":
		if len(instruction.Operands) < 2 || len(instruction.Results) == 0 {
			return false
		}
		src := c.operandValue(instruction.Operands[1])
		if src == nil {
			return false
		}
		if isVec128SSAType(src.GetType()) || c.hasVecOps {
			callee := "__reify_v128_to_u64"
			if instruction.Results[0].Type.Bits == 32 {
				callee = "__reify_v128_to_u32"
			}
			call := c.builder.EmitCall(c.builder.NewCall(c.externFunction(callee), []ssa.Value{src}))
			if call == nil {
				return false
			}
			c.setResult(instruction, call)
			return true
		}
		if !isFloatSSAType(src.GetType()) {
			c.setResult(instruction, c.coerceType(src, instruction.Results))
			return true
		}
		callee := "__reify_fp_to_bits64"
		if instruction.Results[0].Type.Bits == 32 || (src.GetType() != nil && src.GetType().String() == "f32") {
			callee = "__reify_fp_to_bits32"
		}
		call := c.builder.EmitCall(c.builder.NewCall(c.externFunction(callee), []ssa.Value{src}))
		if call == nil {
			return false
		}
		c.setResult(instruction, call)
		return true
	case "fp.from_bits":
		if len(instruction.Operands) < 2 || len(instruction.Results) == 0 {
			return false
		}
		src := c.operandValue(instruction.Operands[1])
		if src == nil {
			return false
		}
		if c.hasVecOps {
			callee := "__reify_v128_from_u64"
			if instruction.Results[0].Type.Bits == 32 {
				callee = "__reify_v128_from_u32"
			}
			call := c.builder.EmitCall(c.builder.NewCall(c.externFunction(callee), []ssa.Value{src}))
			if call == nil {
				return false
			}
			call.SetType(vec128SSAType())
			c.setVal(instruction.Results[0].ID, call)
			return true
		}
		callee := "__reify_fp_from_bits64"
		if instruction.Results[0].Type.Bits == 32 {
			callee = "__reify_fp_from_bits32"
		}
		call := c.builder.EmitCall(c.builder.NewCall(c.externFunction(callee), []ssa.Value{src}))
		if call == nil {
			return false
		}
		c.setResult(instruction, call)
		return true
	case "fp.mov_low64", "fp.mov_low32":
		if len(instruction.Operands) < 3 || len(instruction.Results) == 0 {
			return false
		}
		dstOp := instruction.Operands[1]
		src := c.operandValue(instruction.Operands[2])
		if src == nil {
			return false
		}
		dstView := c.registerView(dstOp.Name, dstOp.Type.Bits)
		if c.hasVecOps && dstView.canonical != "" {
			cur := c.outgoingRegisterValue(c.current, "reg:"+dstView.canonical)
			if cur != nil && !cur.IsUndefined() {
				if cur == src {
					c.setVal(instruction.Results[0].ID, cur)
					return true
				}
				curIsVec := isVec128SSAType(cur.GetType())
				if !curIsVec {
					if _, isPhi := ssa.ToPhi(cur); isPhi {
						if isVec128SSAType(src.GetType()) {
							curIsVec = true
						} else {
							for _, pred := range c.predsOf[c.current] {
								if pred != c.current && c.isConverted(pred) {
									if pv := c.outgoingRegisterValue(pred, "reg:"+dstView.canonical); pv != nil && isVec128SSAType(pv.GetType()) {
										curIsVec = true
										break
									}
								}
							}
						}
					}
				}
				if curIsVec {
					helper := "__reify_v128_movsd"
					if name == "fp.mov_low32" {
						helper = "__reify_v128_movss"
					}
					call := c.builder.EmitCall(c.builder.NewCall(c.externFunction(helper), []ssa.Value{cur, src}))
					if call == nil {
						return false
					}
					call.SetType(vec128SSAType())
					c.setVal(instruction.Results[0].ID, call)
					return true
				}
			}
		}
		if isVec128SSAType(src.GetType()) {
			c.setVal(instruction.Results[0].ID, src)
		} else {
			c.setResult(instruction, src)
		}
		return true
	case "fp.andn":
		if len(instruction.Operands) < 3 {
			return false
		}
		left := c.operandValue(instruction.Operands[1])
		right := c.operandValue(instruction.Operands[2])
		if left == nil || right == nil {
			return false
		}
		if cond, ok := c.fpMasks[left.GetId()]; ok {
			marker := c.opaqueValue("fp.andn", instruction)
			if marker != nil {
				c.fpMaskHalves[marker.GetId()] = fpMaskHalf{cond: cond, val: right, negated: true}
			}
			c.setResult(instruction, marker)
			return true
		}
		return false
	case "fp.cvt", "fp.cvt.si", "fp.cvt.ui", "fp.cvt.from_si", "fp.cvt.from_ui":
		if len(instruction.Operands) < 2 || len(instruction.Results) == 0 {
			return false
		}
		src := c.operandValue(instruction.Operands[1])
		if src == nil {
			return false
		}
		if name == "fp.cvt.from_si" || name == "fp.cvt.from_ui" {
			srcBits := instruction.Operands[1].Type.Bits
			if srcBits == 0 {
				if w, _ := c.valueWidth(src); w > 0 && w <= 64 {
					srcBits = w
				} else {
					srcBits = 32
				}
			}
			if name == "fp.cvt.from_si" {
				src = c.castType(src, c.signedTypeFor(srcBits))
			} else {
				src = c.castType(src, c.typeFor(integerType(srcBits)))
			}
			if src == nil {
				return false
			}
		}
		resType := instruction.Results[0].Type
		var typ ssa.Type
		if name == "fp.cvt.si" {
			typ = c.signedTypeFor(resType.Bits)
		} else {
			typ = c.typeFor(resType)
		}
		cast := c.castType(src, typ)
		if cast == nil {
			return false
		}
		c.setResult(instruction, cast)
		if name == "fp.cvt.si" && typ != nil {
			cast.SetType(typ)
		}
		return true
	case "fp.select":
		if len(instruction.Operands) < 4 || len(instruction.Results) == 0 {
			return false
		}
		cond := c.operandValue(instruction.Operands[1])
		trueVal := c.operandValue(instruction.Operands[2])
		falseVal := c.operandValue(instruction.Operands[3])
		if cond == nil || trueVal == nil || falseVal == nil {
			return false
		}
		sel := c.builder.EmitCall(c.builder.NewCall(c.externFunction("__reify_fp_select"), []ssa.Value{cond, trueVal, falseVal}))
		if sel == nil {
			return false
		}
		if typ := c.typeFor(instruction.Results[0].Type); typ != nil {
			sel.SetType(typ)
		}
		c.setVal(instruction.Results[0].ID, sel)
		return true
	}
	if strings.HasPrefix(name, "fp.cmp.") {
		if len(instruction.Operands) < 3 || len(instruction.Results) == 0 {
			return false
		}
		left := c.operandValue(instruction.Operands[1])
		right := c.operandValue(instruction.Operands[2])
		if left == nil || right == nil {
			return false
		}
		var op ssa.BinaryOpcode
		switch strings.TrimPrefix(name, "fp.cmp.") {
		case "eq":
			op = ssa.OpEq
		case "lt":
			op = ssa.OpLt
		case "le":
			op = ssa.OpLtEq
		case "neq":
			op = ssa.OpNotEq
		case "nlt":
			op = ssa.OpGtEq
		case "nle":
			op = ssa.OpGt
		default:
			return false
		}
		cond := c.builder.EmitBinOp(op, left, right)
		if cond == nil {
			return false
		}
		c.fpMasks[cond.GetId()] = cond
		c.setVal(instruction.Results[0].ID, cond)
		return true
	}
	return false
}

// coerceType keeps a copy typed as its LowIR result. A copy between different
// widths or kinds becomes an explicit cast; a same-width copy reuses the value.
func (c *converter) coerceType(value ssa.Value, results []core.Value) ssa.Value {
	if len(results) == 0 {
		return value
	}
	typ := c.typeFor(results[0].Type)
	if typ == nil {
		return value
	}
	return c.castType(value, typ)
}

func (c *converter) typeFor(valueType core.ValueType) ssa.Type {
	// Integer widths up to a machine word account for most type lookups.
	if valueType.Kind == core.TypeInteger && valueType.Bits > 0 && valueType.Bits < uint16(len(c.integerTypes)) {
		bits := valueType.Bits
		if typ := c.integerTypes[bits]; typ != nil {
			return typ
		}
		typ := ssa.NewBasicType(ssa.NumberTypeKind, fmt.Sprintf("i%d", bits))
		c.integerTypes[bits] = typ
		return typ
	}
	if typ, ok := c.types[valueType]; ok {
		return typ
	}
	var typ ssa.Type
	switch valueType.Kind {
	case core.TypeInteger:
		if valueType.Bits == 0 {
			typ = ssa.CreateAnyType()
		} else {
			typ = ssa.NewBasicType(ssa.NumberTypeKind, fmt.Sprintf("i%d", valueType.Bits))
		}
	case core.TypePointer:
		bits := valueType.Bits
		if bits == 0 {
			bits = 64
		}
		typ = ssa.NewBasicType(ssa.NumberTypeKind, fmt.Sprintf("ptr%d", bits))
	case core.TypeFloat:
		bits := valueType.Bits
		if bits == 0 {
			bits = 64
		}
		typ = ssa.NewBasicType(ssa.NumberTypeKind, fmt.Sprintf("f%d", bits))
	case core.TypeOpaque:
		typ = ssa.CreateAnyType()
	default:
		typ = ssa.CreateAnyType()
	}
	c.types[valueType] = typ
	return typ
}

func (c *converter) setResult(instruction core.Instruction, value ssa.Value) {
	if value == nil || len(instruction.Results) == 0 {
		return
	}
	if len(instruction.Results) > 1 {
		c.addDiagnostic("lowir2ssa-multiple-results", "only the first result of a multi-result operation is represented")
	}
	if typ := c.typeFor(instruction.Results[0].Type); typ != nil {
		// Never overwrite an already-concrete type on a shared SSA value
		// (parameters, phis, or results owned by earlier instructions):
		// forwarding a 64-bit argument through a narrow load must not rewrite
		// the argument's type across the entire function. Still allow setting
		// the initial type of an untyped (any/undefined) parameter.
		current := value.GetType()
		untyped := current == nil || current.GetTypeKind() == ssa.AnyTypeKind || current.GetTypeKind() == ssa.UndefinedTypeKind
		_, isParam := ssa.ToParameter(value)
		_, isPhi := ssa.ToPhi(value)
		canRetype := false
		if isParam {
			canRetype = untyped
		} else if !isPhi && !c.ownedSSAValues[value.GetId()] {
			canRetype = true
		}
		if canRetype {
			if current == nil || current.String() != typ.String() {
				value.SetType(typ)
			}
			if !isParam {
				if c.ownedSSAValues == nil {
					c.ownedSSAValues = make(map[int64]bool)
				}
				c.ownedSSAValues[value.GetId()] = true
			}
		}
	}
	c.setVal(instruction.Results[0].ID, value)
	// Mark the values that derive from the stack pointer, so a call can tell a
	// pushed argument from an ordinary spill.
	if c.isStackDerived(instruction) {
		c.spDerived[value] = true
	}
	if c.isFramePointerDerived(instruction) {
		c.frameDerived[value] = true
	}
	// A copy of a frame register is still that register: the prologue saves the
	// frame pointer through a copy, and that value is not an argument.
	if instruction.Kind == core.OpCopy && len(instruction.Operands) > 0 {
		if source, ok := c.getVal(instruction.Operands[0].Value); ok && c.frameValues[source] {
			c.frameValues[value] = true
		}
	}
}

func (c *converter) addDiagnostic(code, message string) {
	c.diagnostics = append(c.diagnostics, core.Diagnostic{Code: code, Message: message})
}

func integerType(bits uint16) core.ValueType {
	return core.ValueType{Kind: core.TypeInteger, Bits: bits}
}

type registerView struct {
	canonical     string
	width         uint16
	shift         uint16
	canonicalBits uint16
}

func (v registerView) narrow() bool {
	return v.canonicalBits > 0 && v.width > 0 && v.width < v.canonicalBits
}

func (v registerView) partial() bool {
	// A write narrower than 32 bits merges with the value already in the
	// canonical variable, because x86 leaves the upper bits untouched. A
	// 32-bit write zero-extends instead, and on a 16-bit target the 16-bit
	// register is the whole variable, so neither is partial. A view with no
	// canonical width (the flags pseudo register) is also a whole variable.
	if v.canonicalBits == 0 {
		return false
	}
	limit := uint16(32)
	if v.canonicalBits < limit {
		limit = v.canonicalBits
	}
	return v.width > 0 && v.width < limit
}

func (v registerView) mask() uint64 {
	width := v.width
	if width == 0 || width >= 64 {
		return math.MaxUint64
	}
	return ((uint64(1) << width) - 1) << v.shift
}

// registerViewFor maps a machine register name to one SSA variable. Partial
// registers share the canonical 64-bit variable; their width and bit offset
// decide how a read is extracted or a write is merged.
//
// The rule follows the register model, not a table of every name the parsers
// might emit. x86 splits one register into 8, 16 and 32-bit views; AArch64 shares
// a variable between Wn and Xn; every other target treats a name as one register.
func asciiLower(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			if len(s) <= 32 {
				var buf [32]byte
				for j := 0; j < len(s); j++ {
					c := s[j]
					if c >= 'A' && c <= 'Z' {
						c += 'a' - 'A'
					}
					buf[j] = c
				}
				return string(buf[:len(s)])
			}
			return strings.ToLower(s)
		}
	}
	return s
}

func registerViewFor(name string, bits uint16, model core.RegisterModel) registerView {
	lower := asciiLower(name)
	if lower == "" {
		return registerView{}
	}
	if model.Flags != "" && lower == model.Flags {
		// A flag word is not an integer register, so its width is declared rather
		// than derived from the machine width. x86 keeps one variable for the
		// flags word across the 32-bit and 64-bit spellings.
		//
		// A flag write replaces the whole word even when the word is narrower than
		// a general register (s390x cc is two bits). Reporting a bit width as a
		// canonical width would turn every flag write into a partial write that
		// merges with the previous value, which erases the comparison the flags
		// value carries.
		width := model.FlagsWidth
		if width == 0 {
			width = model.Width
		}
		canonical := lower
		view := registerView{canonical: canonical, width: width}
		if model.Naming == core.RegisterNamingX86 {
			// The x86 flags word is one 64-bit variable in every mode, so the
			// test that pins the name also pins the canonical width.
			view.canonical = "rflags"
			view.canonicalBits = width
		}
		return view
	}
	switch model.Naming {
	case core.RegisterNamingX86:
		// The canonical variable is as wide as the target's registers. A 32-bit
		// target keeps eax and ax in one 32-bit variable, so a read must not
		// extract from a 64-bit one and lose the constant.
		return x86RegisterView(model, lower, bits)
	case core.RegisterNamingAArch64:
		return aarch64RegisterView(model, lower, bits, model.Width)
	default:
		width := bits
		if width == 0 {
			width = model.Width
		}
		return registerView{canonical: lower, width: width, canonicalBits: width}
	}
}

// x86RegisterView maps one x86 register name, including the partial views, to the
// variable that holds it. The alias rule comes from the register model.
func x86RegisterView(model core.RegisterModel, lower string, bits uint16) registerView {
	canonicalBits := model.Width
	if canonicalBits == 0 {
		canonicalBits = 64
	}
	switch {
	case strings.HasPrefix(lower, "xmm"), strings.HasPrefix(lower, "ymm"), strings.HasPrefix(lower, "zmm"):
		width := bits
		if width == 0 {
			width = 128
		}
		return registerView{canonical: lower, width: width, canonicalBits: width}
	case len(lower) == 3 && strings.HasPrefix(lower, "st") && lower[2] >= '0' && lower[2] <= '7':
		return registerView{canonical: lower, width: 64, canonicalBits: 64}
	case lower == "rflags", lower == "eflags", lower == "flags":
		// The flags pseudo register is one opaque word regardless of the
		// machine width, so a 32-bit write must not become a partial write.
		return registerView{canonical: "rflags", width: 64, canonicalBits: 64}
	}
	alias, ok := model.AliasOf(lower)
	if !ok {
		return registerView{canonical: lower, width: bits}
	}
	// The x86 register spelling itself fixes the view width (e.g. r8l/r8d is
	// 32-bit, r8b is 8-bit, eax is 32-bit), even if a text/disasm operand
	// defaulted its type annotation to the machine width.
	width := alias.Width
	if width == 0 {
		width = bits
	}
	return registerView{
		canonical:     alias.Name,
		width:         width,
		shift:         alias.Shift,
		canonicalBits: canonicalBits,
	}
}

// aarch64RegisterView shares one variable between a W register and its X
// counterpart, and between SP and WSP. The alias rule comes from the register
// model.
func aarch64RegisterView(model core.RegisterModel, lower string, bits, defaultBits uint16) registerView {
	if len(lower) >= 2 && (lower[0] == 'q' || lower[0] == 'v') && lower[1] >= '0' && lower[1] <= '9' {
		return registerView{canonical: "v" + lower[1:], width: 128, canonicalBits: 128}
	}
	alias, ok := model.AliasOf(lower)
	if !ok {
		width := bits
		if width == 0 {
			width = defaultBits
		}
		return registerView{canonical: lower, width: width, canonicalBits: width}
	}
	// The name fixes the width: the disassembly reports the width of the operand
	// type, which is the width of the whole register for a W view.
	return registerView{canonical: alias.Name, width: alias.Width, canonicalBits: 64}
}

func functionName(function core.Function) string {
	if function.Name != "" {
		return function.Name
	}
	if function.Address != 0 {
		return fmt.Sprintf("sub_0x%x", function.Address)
	}
	return fmt.Sprintf("fn_%d", function.ID)
}

func firstOperand(operands []core.Operand) core.Operand {
	if len(operands) == 0 {
		return core.Operand{}
	}
	return operands[0]
}

func literalUint64(literal []byte) uint64 {
	var buffer [8]byte
	copy(buffer[:], literal)
	return binary.LittleEndian.Uint64(buffer[:])
}

func containsPass(names []string, want string) bool {
	for _, name := range names {
		if name == want {
			return true
		}
	}
	return false
}

// rememberStackStore records the value of one store so a following cdecl call can
// pass it as an argument. Only the nearest run matters, so a branch or a jump
// forgets it.
type cdeclStackParam struct {
	ByteOff int64
	Width   int64
	IsFloat bool
}

type cdeclSPStore struct {
	val   ssa.Value
	width int64
}

func analyzeCdeclStackLayout(fn core.Function, facts core.ArchFacts) []cdeclStackParam {
	spName := facts.Frame.StackPointer
	fpName := facts.Frame.FramePointer
	if spName == "" || len(fn.Blocks) == 0 {
		return nil
	}
	spCanon := registerViewFor(spName, 0, facts.Registers).canonical
	fpCanon := ""
	if fpName != "" {
		fpCanon = registerViewFor(fpName, 0, facts.Registers).canonical
	}
	byOff := make(map[int64]cdeclStackParam)
	regOff := map[string]int64{spCanon: 0}
	for _, blk := range fn.Blocks {
		valOff := make(map[core.ValueID]int64)
		for _, ins := range blk.Instructions {
			switch ins.Kind {
			case core.OpReadRegister:
				if len(ins.Operands) > 0 && len(ins.Results) > 0 {
					canon := registerViewFor(ins.Operands[0].Name, 0, facts.Registers).canonical
					if off, ok := regOff[canon]; ok {
						valOff[ins.Results[0].ID] = off
					}
				}
			case core.OpCopy:
				if len(ins.Operands) > 0 && len(ins.Results) > 0 && ins.Operands[0].Kind == core.OperandValue {
					if off, ok := valOff[ins.Operands[0].Value]; ok {
						valOff[ins.Results[0].ID] = off
					}
				}
			case core.OpAdd, core.OpSub:
				if len(ins.Operands) >= 2 && len(ins.Results) > 0 {
					if ins.Operands[0].Kind == core.OperandValue && ins.Operands[1].Kind == core.OperandValue {
						if base, okB := valOff[ins.Operands[0].Value]; okB {
							if delta, okC := constSignedFromBlock(blk.Instructions, ins.Operands[1].Value); okC {
								if ins.Kind == core.OpSub {
									delta = -delta
								}
								valOff[ins.Results[0].ID] = base + delta
							}
						}
					}
				}
			case core.OpWriteRegister:
				if len(ins.Operands) >= 2 {
					canon := registerViewFor(ins.Operands[0].Name, 0, facts.Registers).canonical
					if canon == spCanon || (fpCanon != "" && canon == fpCanon) {
						if ins.Operands[1].Kind == core.OperandValue {
							if off, ok := valOff[ins.Operands[1].Value]; ok {
								regOff[canon] = off
								continue
							}
						}
						delete(regOff, canon)
					}
				}
			case core.OpLoad:
				if len(ins.Operands) > 0 && len(ins.Results) > 0 && ins.Operands[0].Kind == core.OperandValue {
					if off, ok := valOff[ins.Operands[0].Value]; ok && off >= 4 && off < 68 {
						byteOff := off - 4
						w := int64(ins.Results[0].Type.Bits / 8)
						if w <= 0 {
							w = 4
						}
						isF := ins.Results[0].Type.Kind == core.TypeFloat
						if prev, exists := byOff[byteOff]; !exists || w > prev.Width || (w == prev.Width && isF && !prev.IsFloat) {
							byOff[byteOff] = cdeclStackParam{ByteOff: byteOff, Width: w, IsFloat: isF}
						}
					}
				}
			}
		}
	}
	hasWideOrFloat := false
	out := make([]cdeclStackParam, 0, len(byOff))
	for _, p := range byOff {
		if p.Width >= 8 || p.IsFloat {
			hasWideOrFloat = true
		}
		out = append(out, p)
	}
	if !hasWideOrFloat {
		return nil
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ByteOff < out[j].ByteOff })
	return out
}

func constSignedFromBlock(insts []core.Instruction, id core.ValueID) (int64, bool) {
	for _, ins := range insts {
		if ins.Kind == core.OpConstant && len(ins.Results) > 0 && ins.Results[0].ID == id && len(ins.Operands) > 0 {
			u, err := core.ReadLiteral(ins.Operands[0].Literal, ins.Operands[0].Type.Bits)
			if err != nil {
				return 0, false
			}
			if ins.Operands[0].Type.Bits == 32 {
				return int64(int32(u)), true
			}
			return int64(u), true
		}
	}
	return 0, false
}

func (c *converter) offsetFromSSAValue(addr, base ssa.Value, depth int) (int64, bool) {
	if addr == nil || base == nil || depth > 8 {
		return 0, false
	}
	if addr.GetId() == base.GetId() {
		return 0, true
	}
	if cast, ok := ssa.ToTypeCast(addr); ok {
		inner, _ := c.function.GetValueById(cast.Value)
		return c.offsetFromSSAValue(inner, base, depth+1)
	}
	if bin, ok := ssa.ToBinOp(addr); ok && (bin.Op == ssa.OpAdd || bin.Op == ssa.OpSub) {
		lx, _ := c.function.GetValueById(bin.X)
		ry, _ := c.function.GetValueById(bin.Y)
		if delta, okC := constIntegerValue(ry); okC {
			if off, okB := c.offsetFromSSAValue(lx, base, depth+1); okB {
				if bin.Op == ssa.OpSub {
					delta = -delta
				}
				return off + delta, true
			}
		}
		if bin.Op == ssa.OpAdd {
			if delta, okC := constIntegerValue(lx); okC {
				if off, okB := c.offsetFromSSAValue(ry, base, depth+1); okB {
					return off + delta, true
				}
			}
		}
	}
	return 0, false
}

func (c *converter) captureCdeclLayoutArgs(calleeName string) ([]ssa.Value, bool) {
	if len(c.cdeclSPArgs) == 0 || calleeName == "" {
		return nil, false
	}
	layout := c.internalCdeclLayout[calleeName]
	if len(layout) == 0 {
		return nil, false
	}
	args := make([]ssa.Value, 0, len(layout))
	for _, p := range layout {
		if st, ok := c.cdeclSPArgs[p.ByteOff]; ok && st.width == p.Width && st.val != nil {
			v := st.val
			if p.IsFloat && !isFloatSSAType(v.GetType()) && p.Width == 8 {
				if call := c.builder.EmitCall(c.builder.NewCall(c.externFunction("__reify_fp_from_bits64"), []ssa.Value{v})); call != nil {
					call.SetType(c.typeFor(core.ValueType{Kind: core.TypeFloat, Bits: 64}))
					v = call
				}
			}
			args = append(args, v)
			continue
		}
		if p.Width == 8 {
			lo, okLo := c.cdeclSPArgs[p.ByteOff]
			hi, okHi := c.cdeclSPArgs[p.ByteOff+4]
			if okLo && okHi && lo.width == 4 && hi.width == 4 && lo.val != nil && hi.val != nil {
				loC, loIsC := constIntegerValue(lo.val)
				hiC, hiIsC := constIntegerValue(hi.val)
				if p.IsFloat && loIsC && hiIsC {
					bits := uint64(uint32(loC)) | (uint64(uint32(hiC)) << 32)
					if cst := c.newConstant(math.Float64frombits(bits), c.typeFor(core.ValueType{Kind: core.TypeFloat, Bits: 64})); cst != nil {
						args = append(args, cst)
						continue
					}
				}
				lo64 := c.castType(lo.val, c.typeFor(integerType(64)))
				hi64 := c.castType(hi.val, c.typeFor(integerType(64)))
				hiShifted := c.typedBinOp(ssa.OpShl, hi64, c.emitConstTyped(32, c.typeFor(integerType(64))), integerType(64))
				comb := c.typedBinOp(ssa.OpOr, lo64, hiShifted, integerType(64))
				if p.IsFloat && comb != nil {
					if call := c.builder.EmitCall(c.builder.NewCall(c.externFunction("__reify_fp_from_bits64"), []ssa.Value{comb})); call != nil {
						call.SetType(c.typeFor(core.ValueType{Kind: core.TypeFloat, Bits: 64}))
						args = append(args, call)
						continue
					}
				}
				if comb != nil {
					args = append(args, comb)
					continue
				}
			}
		}
		return nil, false
	}
	return args, true
}

func (c *converter) rememberStackStore(instruction core.Instruction) {
	if !c.facts.Registers.StackArguments || len(instruction.Operands) < 2 {
		return
	}
	value := c.operandValue(instruction.Operands[1])
	if value == nil {
		return
	}
	c.stackStores = append(c.stackStores, value)
	if c.facts.Frame.StackPointer != "" {
		addr := c.operandValue(instruction.Operands[0])
		curSP := c.registerValue(c.registerView(c.facts.Frame.StackPointer, 0))
		if off, ok := c.offsetFromSSAValue(addr, curSP, 0); ok && off >= 0 && off < 64 {
			w := int64(instruction.Operands[1].Type.Bits / 8)
			if w <= 0 {
				w16, _ := c.valueWidth(value)
				if w16 > 0 {
					w = int64(w16 / 8)
				}
			}
			if w <= 0 {
				w = 4
			}
			if c.cdeclSPArgs == nil {
				c.cdeclSPArgs = make(map[int64]cdeclSPStore)
			}
			c.cdeclSPArgs[off] = cdeclSPStore{val: value, width: w}
		}
	}
}

// isFrameRegister reports whether one register belongs to the call frame.
func (c *converter) isFrameRegister(name string) bool {
	return name != "" && (name == c.abi.stack || name == c.abi.frame || name == c.abi.link)
}

// isStackDerived reports whether one binary operation combines a stack-derived
// value with a constant, which is how a push computes its address.
func (c *converter) isStackDerived(instruction core.Instruction) bool {
	for _, operand := range instruction.Operands {
		if operand.Kind != core.OperandValue {
			continue
		}
		if value, ok := c.getVal(operand.Value); ok && c.spDerived[value] {
			return true
		}
	}
	return false
}

// isFramePointerDerived reports whether one operation builds an address from the
// frame pointer in the same way. Only pointer arithmetic propagates the
// property: a value loaded from a frame slot is data, not an address.
func (c *converter) isFramePointerDerived(instruction core.Instruction) bool {
	switch instruction.Kind {
	case core.OpAdd, core.OpSub, core.OpShl, core.OpCopy, core.OpAnd:
	default:
		return false
	}
	for _, operand := range instruction.Operands {
		if operand.Kind != core.OperandValue {
			continue
		}
		if value, ok := c.getVal(operand.Value); ok && (c.spDerived[value] || c.frameDerived[value]) {
			return true
		}
	}
	return false
}

// constantAddress resolves one operand to a constant image address.
func (c *converter) constantAddress(id core.ValueID) (uint64, bool) {
	value, ok := c.getVal(id)
	if !ok {
		return 0, false
	}
	constant, ok := ssa.ToConstInst(value)
	if !ok {
		return 0, false
	}
	number, ok := constInteger(constant)
	if !ok || number < 0 {
		return 0, false
	}
	return uint64(number), true
}

// flagInfoOf looks up the comparison a value carries. A narrow flag register is
// read through a type cast, and the comparison is recorded under the value the
// cast reads, so the search follows the cast.
func (c *converter) flagInfoOf(value ssa.Value) (flagInfo, bool) {
	for depth := 0; depth < 4 && value != nil; depth++ {
		if info, ok := c.flags[value.GetId()]; ok {
			return info, true
		}
		cast, ok := ssa.ToTypeCast(value)
		if !ok || cast == nil {
			return flagInfo{}, false
		}
		inner, ok := cast.GetValueById(cast.Value)
		if !ok || inner == nil {
			return flagInfo{}, false
		}
		value = inner
	}
	return flagInfo{}, false
}

// planExplicitPhis pre-allocates SSA Phi placeholders for every explicit LowIR
// OpPhi in stable block and instruction order so forward and mutually recursive
// PHI references resolve cleanly during unified per-edge backfilling.
func (c *converter) planExplicitPhis(function core.Function) {
	for _, block := range function.Blocks {
		ssaBlock, ok := c.getBlock(block.ID)
		if !ok {
			continue
		}
		for _, inst := range block.Instructions {
			if inst.Kind != core.OpPhi || len(inst.Results) == 0 {
				continue
			}
			res := inst.Results[0]
			phi := ssa.NewPhi(ssaBlock, fmt.Sprintf("phi_%d", res.ID))
			if phi == nil {
				continue
			}
			if typ := c.typeFor(res.Type); typ != nil {
				phi.SetType(typ)
			}
			ssaBlock.Phis = append(ssaBlock.Phis, phi.GetId())
			c.setVal(res.ID, phi)
			if c.explicitPhiByResult == nil {
				c.explicitPhiByResult = make(map[core.ValueID]*ssa.Phi)
			}
			c.explicitPhiByResult[res.ID] = phi
			c.explicitPhis = append(c.explicitPhis, pendingExplicitPhi{
				blockID:     block.ID,
				block:       ssaBlock,
				instruction: inst,
				phi:         phi,
			})
		}
	}
}

// emitPhi ensures an explicit OpPhi result is registered. In normal conversion
// planExplicitPhis pre-allocates the placeholder and fillExplicitPhis binds its
// edges in exact predecessor order after all blocks have been converted.
func (c *converter) emitPhi(instruction core.Instruction) {
	if len(instruction.Results) == 0 {
		return
	}
	if phi, ok := c.explicitPhiByResult[instruction.Results[0].ID]; ok && phi != nil {
		c.setVal(instruction.Results[0].ID, phi)
		return
	}
	block := c.builder.CurrentBlock
	if block == nil {
		return
	}
	phi := ssa.NewPhi(block, fmt.Sprintf("phi_%d", instruction.Results[0].ID))
	if phi == nil {
		return
	}
	if typ := c.typeFor(instruction.Results[0].Type); typ != nil {
		phi.SetType(typ)
	}
	block.Phis = append(block.Phis, phi.GetId())
	c.setResult(instruction, phi)
	c.explicitPhis = append(c.explicitPhis, pendingExplicitPhi{
		blockID:     c.current,
		block:       block,
		instruction: instruction,
		phi:         phi,
	})
}

func (c *converter) resolveExplicitPhiOperand(op core.Operand, pred core.BlockID) (ssa.Value, bool) {
	switch op.Kind {
	case core.OperandValue:
		return c.getVal(op.Value)
	case core.OperandConstant:
		v := c.constValue(op)
		return v, v != nil
	case core.OperandRegister:
		view := c.registerView(op.Name, op.Type.Bits)
		if view.canonical == "" {
			return nil, false
		}
		v := c.outgoingRegisterValue(pred, "reg:"+view.canonical)
		if v == nil {
			return nil, false
		}
		return v, true
	default:
		return nil, false
	}
}

func unifyPhiType(current, candidate ssa.Type) ssa.Type {
	if candidate == nil {
		return current
	}
	if current == nil {
		return candidate
	}
	ck, nk := current.GetTypeKind(), candidate.GetTypeKind()
	if ck == ssa.UndefinedTypeKind && nk != ssa.UndefinedTypeKind {
		return candidate
	}
	if nk == ssa.UndefinedTypeKind {
		return current
	}
	if isVec128SSAType(current) {
		return current
	}
	if isVec128SSAType(candidate) {
		return candidate
	}
	if isFloatSSAType(current) {
		return current
	}
	if isFloatSSAType(candidate) {
		return candidate
	}
	return current
}

// fillExplicitPhis validates and commits every explicit OpPhi in exact SSA
// block predecessor order. Any missing, duplicate, foreign, unlabeled,
// ambiguous, or unresolved edge reports a structured diagnostic and aborts
// without publishing half-filled PHI edges.
func (c *converter) fillExplicitPhis() error {
	if len(c.explicitPhis) == 0 {
		return nil
	}
	type stagedPhi struct {
		phi  *ssa.Phi
		vals []ssa.Value
		typ  ssa.Type
	}
	staged := make([]stagedPhi, 0, len(c.explicitPhis))
	for _, p := range c.explicitPhis {
		if c.ctx != nil {
			if err := c.ctx.Err(); err != nil {
				return err
			}
		}
		inst := p.instruction
		block := p.block
		if block == nil || p.phi == nil {
			continue
		}
		if len(inst.Operands) == 0 {
			msg := fmt.Sprintf("phi missing: %s in b%d has no operands", p.phi.GetName(), p.blockID)
			c.addDiagnostic("lowir2ssa-phi-missing", msg)
			return fmt.Errorf("lowir2ssa: %s", msg)
		}
		if len(inst.Targets) == 0 {
			msg := fmt.Sprintf("phi unlabeled: %s in b%d has %d operands without predecessor labels", p.phi.GetName(), p.blockID, len(inst.Operands))
			c.addDiagnostic("lowir2ssa-phi-unlabeled", msg)
			return fmt.Errorf("lowir2ssa: %s", msg)
		}
		if len(inst.Targets) != len(inst.Operands) {
			msg := fmt.Sprintf("phi mismatch: %s in b%d has %d target labels for %d operands", p.phi.GetName(), p.blockID, len(inst.Targets), len(inst.Operands))
			c.addDiagnostic("lowir2ssa-phi-mismatch", msg)
			return fmt.Errorf("lowir2ssa: %s", msg)
		}

		actualPreds := make([]core.BlockID, 0, len(block.Preds))
		predSet := make(map[core.BlockID]bool, len(block.Preds))
		for _, sp := range block.Preds {
			pid := c.lowirBySSA[sp]
			actualPreds = append(actualPreds, pid)
			if pid != 0 {
				predSet[pid] = true
			}
		}

		byPred := make(map[core.BlockID]core.Operand, len(inst.Targets))
		for i, predID := range inst.Targets {
			if !predSet[predID] {
				msg := fmt.Sprintf("phi foreign: %s in b%d references non-predecessor b%d", p.phi.GetName(), p.blockID, predID)
				c.addDiagnostic("lowir2ssa-phi-foreign", msg)
				return fmt.Errorf("lowir2ssa: %s", msg)
			}
			if _, dup := byPred[predID]; dup {
				if c.cfg != nil && c.cfg.ParallelEdges[[2]core.BlockID{predID, p.blockID}] > 1 {
					msg := fmt.Sprintf("phi ambiguous: %s in b%d has indistinguishable parallel edges from b%d", p.phi.GetName(), p.blockID, predID)
					c.addDiagnostic("lowir2ssa-phi-ambiguous", msg)
					return fmt.Errorf("lowir2ssa: %s", msg)
				}
				msg := fmt.Sprintf("phi duplicate: %s in b%d lists predecessor b%d more than once", p.phi.GetName(), p.blockID, predID)
				c.addDiagnostic("lowir2ssa-phi-duplicate", msg)
				return fmt.Errorf("lowir2ssa: %s", msg)
			}
			byPred[predID] = inst.Operands[i]
		}

		if len(actualPreds) == 0 {
			msg := fmt.Sprintf("phi missing: %s in b%d has no reachable predecessors", p.phi.GetName(), p.blockID)
			c.addDiagnostic("lowir2ssa-phi-missing", msg)
			return fmt.Errorf("lowir2ssa: %s", msg)
		}

		vals := make([]ssa.Value, 0, len(actualPreds))
		var unifiedType ssa.Type
		if len(inst.Results) > 0 {
			unifiedType = c.typeFor(inst.Results[0].Type)
		}
		for _, predID := range actualPreds {
			op, ok := byPred[predID]
			if !ok {
				msg := fmt.Sprintf("phi missing: %s in b%d missing input for predecessor b%d", p.phi.GetName(), p.blockID, predID)
				c.addDiagnostic("lowir2ssa-phi-missing", msg)
				return fmt.Errorf("lowir2ssa: %s", msg)
			}
			val, resolved := c.resolveExplicitPhiOperand(op, predID)
			if !resolved || val == nil {
				msg := fmt.Sprintf("phi unresolved: %s in b%d operand v%d for predecessor b%d is undefined", p.phi.GetName(), p.blockID, op.Value, predID)
				c.addDiagnostic("lowir2ssa-phi-unresolved", msg)
				return fmt.Errorf("lowir2ssa: %s", msg)
			}
			unifiedType = unifyPhiType(unifiedType, val.GetType())
			vals = append(vals, val)
		}
		staged = append(staged, stagedPhi{phi: p.phi, vals: vals, typ: unifiedType})
	}

	// Commit all validated explicit PHI edges and user links atomically.
	for _, s := range staged {
		edges := make([]int64, len(s.vals))
		for i, v := range s.vals {
			edges[i] = v.GetId()
			v.AddUser(s.phi)
		}
		s.phi.Edge = edges
		if s.typ != nil {
			s.phi.SetType(s.typ)
		}
	}
	return nil
}

package csource

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"math"
	"math/big"
	"math/bits"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source/internal/dominance"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol/funcdefs"
	"github.com/yaklang/yaklang/common/yak/reify/loader/language/cpp"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// RenderOptions controls data-section handling.
type RenderOptions struct {
	// ExternalData writes an extern declaration instead of a byte array. The
	// bytes are returned in RenderedSource.Data so the caller can save them.
	ExternalData bool
	// CodeOnly replaces every data initializer with a one-line note. The code
	// stays complete; the bytes are not rendered.
	CodeOnly bool
	// InlineDataLimit switches the unit to external data when the combined
	// initializer payload exceeds this many bytes. Zero keeps explicit modes.
	InlineDataLimit uint64
	// LineAddresses appends the first machine address of each emitted line as a
	// C comment. It is off by default so the source stays compilable and stable.
	LineAddresses bool
	// NoExterns omits the fixed include/extern prelude. A caller that reads one
	// function body does not need forty repeated lines of it.
	NoExterns bool
	// EntryMain names the lifted entry function (e.g. "sub_0x1400014d0") that
	// should be wrapped in a non-static `int main(int argc, char **argv)` when
	// the binary is stripped and has no symbol literally named "main".
	EntryMain string
	// SkipSourceMap skips recording per-instruction byte ranges and building the
	// SourceMap slice when the caller needs neither SourceMap nor LineAddresses.
	SkipSourceMap bool
	// ReadableC favors readable C over strict overlap-safe staging: naturally
	// framed byte stores/loads use frame[disp] instead of memcpy temporaries.
	// The --compilable CLI mode leaves this false.
	ReadableC bool
	// DiscardProgram transfers ownership of the SSA program to the renderer.
	// After function bodies and the header are emitted, the renderer closes the
	// program and drops every SSA reference before readable text passes run.
	DiscardProgram bool
}

// DataBlobOutput is one data section the rendered source refers to.
type DataBlobOutput struct {
	Name    string
	Base    uint64
	Size    uint64
	Section string
	Bytes   []byte
}

// RenderedSource is one source render plus the data blobs it externalized.
// Partial reports that a value could not be resolved exactly, such as a member
// chain that closes into a cycle; Diagnostics names each such place.
type RenderedSource struct {
	Text        string
	Data        []DataBlobOutput
	Diagnostics []core.Diagnostic
	Partial     bool
	// SourceMap maps every rendered line to the LowIR instructions that
	// produced it.
	SourceMap []core.SourceMapLine
	// DedupPairs counts the computations value numbering folded onto an
	// earlier identical value.
	DedupPairs int
}

// RenderSSA renders a YakSSA program as a compilable C translation unit. The
// SSA carries the values and control flow; machine carries the memory effects
// and frame layout the conversion folded away. Debug information supplies
// structure layouts, local names and function signatures.
func RenderSSA(ctx context.Context, program *ssa.Program, artifact *core.Artifact, machine *ssamachine.Machine) (string, error) {
	rendered, err := RenderSSAWithOptions(ctx, program, artifact, machine, RenderOptions{})
	if err != nil {
		return "", err
	}
	return rendered.Text, nil
}

// RenderSSAWithOptions is RenderSSA with explicit data handling.
func RenderSSAWithOptions(ctx context.Context, program *ssa.Program, artifact *core.Artifact, machine *ssamachine.Machine, options RenderOptions) (*RenderedSource, error) {
	if program == nil {
		return nil, fmt.Errorf("csource: nil SSA program")
	}
	if machine == nil {
		return nil, fmt.Errorf("csource: nil machine model")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ir := syntheticIR(machine)
	p := newPlatform(artifact, ir)
	e := &ssaEmitter{
		ctx:      ctx,
		program:  program,
		artifact: artifact,
		machine:  machine,
		p:        p,
		data:     newSSAData(artifact, options.ExternalData && !options.CodeOnly),
		names:    make(map[string]int),
	}
	// Model recovery and data-section collection only read the shared
	// program/artifact state, so overlap them.
	var model *Model
	var modelWG sync.WaitGroup
	modelWG.Add(1)
	go func() {
		defer modelWG.Done()
		model = LoadModel(ctx, artifact, ir, p, program)
	}()
	e.data.codeOnly = options.CodeOnly
	e.noExterns = options.NoExterns
	e.readableC = options.ReadableC
	e.entryMain = options.EntryMain
	e.skipSourceMap = options.SkipSourceMap && !options.LineAddresses
	e.inlineDataLimit = options.InlineDataLimit
	e.functions = e.selectFunctions()
	e.selected = make(map[string]bool, len(e.functions))
	e.functionByName = make(map[string]*ssa.Function, len(e.functions))
	for _, function := range e.functions {
		e.selected[function.GetName()] = true
		e.functionByName[function.GetName()] = function
	}
	e.assignCNames()
	e.collectData()
	modelWG.Wait()
	e.model = model
	e.planParamViews()
	e.planCountFields()
	e.collectCallSignatures()
	e.initImportNames()
	// Pre-populate function signatures sequentially before parallel rendering so
	// signature lookups across workers never contend on e.sigCache.
	for _, function := range e.functions {
		_, _, _ = e.signature(function)
	}
	// Render all function bodies and the wrapper into a temporary buffer before
	// emitting the header so any late data blobs added via e.data.ensure() during
	// function rendering are guaranteed to be declared in the header.
	e.initTypedExterns(nil)
	// The body pass needs the fallback signatures that return uint64_t
	// before the header, which is emitted after all function bodies.
	{
		probe := *e
		probe.out = bytes.Buffer{}
		probe.declaredExterns = nil
		probe.externDecls = nil
		probe.wordExterns = nil
		probe.externPrototypes()
		e.wordExterns = append([]string(nil), probe.wordExterns...)
		e.wordExternSet = make(map[string]bool, len(e.wordExterns))
		for _, name := range e.wordExterns {
			e.wordExternSet[name] = true
		}
	}
	var bodyBuf bytes.Buffer
	savedOut := e.out
	e.out = bodyBuf
	if e.skipSourceMap && len(e.functions) >= 32 && runtime.GOMAXPROCS(0) > 1 {
		if err := e.renderFunctionsParallel(ctx); err != nil {
			return nil, err
		}
	} else {
		totalBlocks := 0
		for _, fn := range e.functions {
			totalBlocks += len(fn.Blocks)
		}
		if totalBlocks > 0 {
			e.out.Grow(totalBlocks * 640)
		}
		for _, function := range e.functions {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			e.function(function)
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
	}
	e.wrapper()
	bodyText := e.out.String()
	e.collectFunctionCallReturns()
	ownedProgram := program
	if options.DiscardProgram {
		defer func() {
			if ownedProgram != nil {
				if ownedProgram.Cache != nil && !ownedProgram.Cache.IsClosed() {
					ownedProgram.Cache.CloseWithoutSave()
				}
				_ = ownedProgram.Close()
			}
		}()
	}
	e.out = savedOut
	e.out.Grow(len(bodyText) + 16<<10)
	// Decide after all data blobs (including late ensures) are known, before
	// emitting any initializer text. A BSS declaration has no byte rows and does
	// not consume the inline budget.
	if limit := options.InlineDataLimit; limit > 0 && !e.data.external && !e.data.codeOnly {
		if size := e.data.initializerBytes(); size > limit {
			e.data.external = true
			message := fmt.Sprintf("%d initializer bytes exceed the %d-byte inline limit; using external data. To save the blobs, use --data external --save PATH.", size, limit)
			e.diags = append(e.diags, core.Diagnostic{Code: "source-data-external", Message: message})
			fmt.Fprintf(&e.out, "/* reify: %s */\n", message)
		}
	}
	e.deferReadableStructHelpers = true
	e.header()
	rawHeaderText := e.out.String()
	e.readableFloatFunctions = parseRenderedFloatFunctions(rawHeaderText)
	e.readableHeaderParamSigs, e.readableHeaderReturns, e.readableStructFields = parseReadableHeaderInfo(rawHeaderText)
	helperOffset := e.readableStructHelperOffset
	if options.DiscardProgram {
		e.releaseSSA()
		program = nil
		if ownedProgram != nil {
			if ownedProgram.Cache != nil && !ownedProgram.Cache.IsClosed() {
				ownedProgram.Cache.CloseWithoutSave()
			}
			_ = ownedProgram.Close()
			ownedProgram = nil
		}
	}
	if !e.readableC {
		bodyText, e.sourceRanges = simplifyRenderedCWithReadable(bodyText, e.sourceRanges, e.p.bits, false)
	}
	if e.readableC {
		groups := []readableEditGroup{
			{rounds: 2, collectors: []readableEditCollector{collectReadableEarlyNativeMacroEdits}},
			{rounds: 4, collectors: []readableEditCollector{collectReadableCoreSimplifyEdits}},
			{rounds: 3, collectors: []readableEditCollector{collectReadableParenCleanupEdits}},
			{rounds: 8, parallel: true, collectors: []readableEditCollector{
				collectReadableDerefEdits,
				collectReadableArrayCastEdits,
				collectReadableBytePointerEdits,
				collectReadablePointerCastEdits,
				collectReadableCastEdits,
				collectReadableStructPointerCastEdits,
			}},
			{rounds: 2, collectors: []readableEditCollector{collectReadableVoidPointerMemberEdits}},
			{rounds: 2, collectors: []readableEditCollector{collectReadableFpBitOperandEdits}},
			{rounds: 2, collectors: []readableEditCollector{collectReadableV128MacroArgEdits}},
			{rounds: 2, parallel: true, collectors: []readableEditCollector{
				collectReadablePointerConversionEdits,
				collectReadablePointerCastArithmeticEdits,
				collectReadableRawStorePointerEdits,
				collectReadablePointerCallOperandEdits,
				collectReadablePointerFieldAccessEdits,
				collectReadablePointerMacroArithmeticEdits,
				collectReadablePointerArithmeticEdits,
				collectReadableSubscriptPointerDerefEdits,
				collectReadableCallArgumentEdits,
			}},
			{rounds: 2, parallel: true, collectors: []readableEditCollector{
				collectReadablePointerConversionEdits,
				collectReadableCallArgumentEdits,
				collectReadablePointerMacroArithmeticEdits,
				collectReadablePointerMemberAssignmentEdits,
			}},
			{rounds: 2, collectors: []readableEditCollector{collectReadableV128IntArgEdits}},
			{rounds: 2, collectors: []readableEditCollector{collectReadableOldStyleCallArgEdits}},
			{rounds: 2, collectors: []readableEditCollector{
				func(_ *ssaEmitter, text string) []textEdit { return collectReadableUnionSyntaxEdits(text) },
			}},
			{rounds: 2, collectors: []readableEditCollector{collectReadableFpBitOperandEdits}},
			{rounds: 4, collectors: []readableEditCollector{collectReadableCompactEdits}},
			{rounds: 2, collectors: []readableEditCollector{collectReadableLiteralCastEdits}},
			{rounds: 2, collectors: []readableEditCollector{collectReadableTailBlockEdits}},
			{rounds: 8, collectors: []readableEditCollector{collectReadableMacroCleanupEdits}},
			{rounds: 12, collectors: []readableEditCollector{collectReadableBranchCleanupEdits}},
			{rounds: 2, collectors: []readableEditCollector{collectReadableDeadCodeEdits}},
			{rounds: 2, collectors: []readableEditCollector{collectReadableFallthroughGotoEdits}},
			{rounds: 2, collectors: []readableEditCollector{collectReadableUnusedLabelEdits}},
			{rounds: 2, collectors: []readableEditCollector{collectReadableDeadCodeEdits}},
			{rounds: 1, collectors: []readableEditCollector{collectReadableFallthroughGotoEdits}},
			{rounds: 1, collectors: []readableEditCollector{collectReadableUnusedLabelEdits}},
			{rounds: 4, collectors: []readableEditCollector{collectReadableGotoInvertEdits}},
			{rounds: 2, collectors: []readableEditCollector{collectReadableDeadCodeEdits}},
			{rounds: 1, collectors: []readableEditCollector{collectReadableFallthroughGotoEdits}},
			{rounds: 1, collectors: []readableEditCollector{collectReadableUnusedLabelEdits}},
			{rounds: 2, collectors: []readableEditCollector{collectReadableEarlyNativeMacroEdits}},
			{rounds: 2, parallel: true, collectors: []readableEditCollector{
				collectReadableCastEdits,
				collectReadablePointerCastEdits,
				collectReadablePointerConversionEdits,
				collectReadableLiteralCastEdits,
				collectReadableCoreSimplifyEdits,
			}},
			{rounds: 1, collectors: []readableEditCollector{collectReadableNativeMacroEdits}},
			{rounds: 1, collectors: []readableEditCollector{collectReadableBitTestEdits}},
			{rounds: 3, collectors: []readableEditCollector{collectReadableVoidCastElideEdits}},
			{rounds: 4, collectors: []readableEditCollector{collectReadableScalarCastElideEdits}},
			{rounds: 2, collectors: []readableEditCollector{collectReadablePointerCastElideEdits}},
			{rounds: 2, collectors: []readableEditCollector{collectReadableScalarCastElideEdits}},
			{rounds: 1, collectors: []readableEditCollector{collectReadableDeadValueEdits}},
			{rounds: 8, collectors: []readableEditCollector{collectReadableBranchCleanupEdits}},
			{rounds: 2, collectors: []readableEditCollector{collectReadableDeadCodeEdits}},
			{rounds: 8, collectors: []readableEditCollector{collectReadableABIHelperEdits}},
			{rounds: 2, collectors: []readableEditCollector{collectReadableUintptrChainEdits}},
			{rounds: 2, collectors: []readableEditCollector{collectReadableParenCleanupEdits}},
			{rounds: 1, collectors: []readableEditCollector{collectReadableFloatPointerCastEdits}},
			{rounds: 2, collectors: []readableEditCollector{collectReadableUintptrChainEdits}},
			{rounds: 6, collectors: []readableEditCollector{collectReadableGotoBlockWrapEdits}},
			{rounds: 1, collectors: []readableEditCollector{collectReadableGotoDirectBreakEdits}},
			{rounds: 1, collectors: []readableEditCollector{collectReadableGotoLoopFlagEdits}},
			{rounds: 1, collectors: []readableEditCollector{collectReadableDeadCodeEdits}},
			{rounds: 1, collectors: []readableEditCollector{collectReadableFallthroughGotoEdits}},
			{rounds: 1, collectors: []readableEditCollector{collectReadableLineWrapEdits}},
			{rounds: 1, collectors: []readableEditCollector{collectReadableLongCastLineWrapEdits}},
			{rounds: 1, collectors: []readableEditCollector{collectReadableExitIndentFixEdits}},
			{rounds: 2, collectors: []readableEditCollector{collectReadableDeadCodeEdits}},
			{rounds: 1, collectors: []readableEditCollector{collectReadableFallthroughGotoEdits}},
			{rounds: 1, collectors: []readableEditCollector{collectReadableUnusedLabelEdits}},
		}
		bodyText = e.applyReadableGroups(bodyText, groups)
		if len(e.readableStructPtrMacros) > 0 {
			for name, macro := range e.readableStructPtrMacros {
				if !strings.Contains(bodyText, macro+"(") {
					delete(e.readableStructPtrMacros, name)
				}
			}
		}
	}
	e.out.Reset()
	if helperOffset > 0 && helperOffset <= len(rawHeaderText) {
		e.out.Grow(len(rawHeaderText) + 256)
		e.out.WriteString(rawHeaderText[:helperOffset])
		e.emitReadableStructPointerHelpers()
		e.out.WriteString(rawHeaderText[helperOffset:])
	} else {
		e.out.WriteString(rawHeaderText)
	}
	headerText := e.out.String()
	headerText, _ = simplifyRenderedCWithReadable(headerText, nil, e.p.bits, e.readableC)
	if e.readableC {
		headerText = wrapReadableFinalText(e, headerText)
	}
	headerLen := len(headerText)
	if !e.skipSourceMap {
		for i := range e.sourceRanges {
			e.sourceRanges[i].start += headerLen
			e.sourceRanges[i].end += headerLen
		}
	}
	e.out.Reset()
	e.out.WriteString(headerText)
	e.out.WriteString(bodyText)
	text := e.out.String()
	var sourceMap []core.SourceMapLine
	if e.skipSourceMap {
		text = annotateIntegerSemanticsText(ctx, text, e.data.blobs, e.artifact)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	} else {
		sourceMap = buildSourceMap(text, e.sourceRanges)
		text, sourceMap = annotateIntegerSemantics(text, sourceMap, e.data.blobs, e.artifact)
		if options.LineAddresses {
			text, sourceMap = annotateSourceLineAddresses(text, sourceMap)
		}
	}
	if e.readableC && e.skipSourceMap {
		text = wrapReadableFinalText(e, text)
	}
	rendered := &RenderedSource{Text: text, Diagnostics: e.diags, Partial: e.partial, SourceMap: sourceMap, DedupPairs: e.dedupPairs}
	if e.data.external {
		for _, blob := range e.data.blobs {
			rendered.Data = append(rendered.Data, DataBlobOutput{
				Name: blob.name, Base: blob.base, Size: blob.size, Section: blob.section, Bytes: blob.bytes,
			})
		}
	}
	return rendered, nil
}

func syntheticIR(machine *ssamachine.Machine) *core.LowIR {
	ir := &core.LowIR{
		Target:    machine.Target,
		Frame:     machine.Facts.Frame,
		Registers: machine.Facts.Registers,
		Canary:    machine.Facts.Canary,
	}
	for _, function := range machine.Functions {
		ir.Functions = append(ir.Functions, core.Function{Name: function.Name, Address: function.Address})
	}
	return ir
}

type constIntCacheEntry struct {
	val       int64
	ok        bool
	missDepth int
}

type ssaEmitter struct {
	ctx             context.Context
	program         *ssa.Program
	artifact        *core.Artifact
	machine         *ssamachine.Machine
	p               *platform
	model           *Model
	data            *ssaData
	inlineDataLimit uint64
	differenceBases map[uint64]bool
	out             bytes.Buffer
	diags           []core.Diagnostic
	lineNotes       []string
	importNames     map[uint64]string
	importKinds     map[string]string
	declaredExterns map[string]bool
	externDecls     map[string]string
	wordExterns     []string // fallback declarations returning uint64_t
	wordExternSet   map[string]bool
	// Only a printed prototype guarantees implicit conversion of fixed arguments.
	typedExterns  map[string]*Function
	absoluteUses  map[absoluteAccess]int
	absoluteNames map[absoluteAccess]string // declNameTypes is the C type each variable name is declared with in the
	// pass being emitted.
	declNameTypes    map[string]*CType
	loopLocals       loopLocals
	initializedTemps map[string]bool
	savedInts        map[int64]string
	// integerViews holds values the body reads only as integers.
	integerViews map[int64]bool
	// integerViewTypes narrows pointer-typed locals read once as an integer.
	integerViewTypes map[int64]*CType
	// Shared temporary with exclusively integer readers.
	integerNames map[string]bool
	// paramViews holds parameters every reader casts to an integer.
	paramViews map[int64]bool
	// pointerViews holds values every reader casts to a pointer.
	pointerViews map[int64]bool
	// derefPointees maps a value name to the one pointee type its dereferences use.
	derefPointees map[string]string
	// derefViews holds the values whose declaration takes the pointee type.
	derefViews         map[int64]string
	elementUses        map[string]elementUse
	functions          []*ssa.Function
	selected           map[string]bool
	functionByName     map[string]*ssa.Function
	cNames             map[string]string
	cNamesByFn         map[int64]string
	funcByAddr         map[uint64]string
	funcValByAddr      map[uint64]*ssa.Function
	recoveredCache     map[recoveredLookup]int64
	recoveredByID      map[int64]int64
	byteCursors        map[int64]bool
	analyzeCache       map[int64]cachedAnalyze
	analyzeDepthCache  map[recoveredLookup]addressInfo
	sigCache           map[int64]cachedSignature
	ptrUsed32Cache     map[int64]map[int64]bool
	activePhi          map[int64]int
	phiStack           []phiAnalyzeFrame
	callParams         map[string][]*Local
	callReturns        map[string]*CType
	usedSyscallHelpers map[string]bool
	usedMathHelpers    map[string]bool
	usedRelocSymbols   map[string]bool
	usedSetjmp         bool
	usedCppEH          bool
	usedBranchExits    bool
	cppEHDescCode      string
	activeStorePlan    *storeCoalescePlan
	unfoldPureIDs      []int64
	wrapParent         uint16
	addrWalks          int
	addrBudgetDiag     bool
	exprFoldDiag       bool

	partial                    bool
	noExterns                  bool
	readableC                  bool
	entryMain                  string
	skipSourceMap              bool
	memberDiags                map[string]bool
	hasVec128                  bool
	usedVecHelpers             map[string]bool
	readableStructPtrMacros    map[string]string
	deferReadableStructHelpers bool
	readableStructHelperOffset int
	readableCacheText          string
	readableCacheSpans         []codeSpan
	readableCacheMasked        string
	readableCacheScopes        []renderedDeclScope
	readableDeclMapPool        []map[string]renderedDeclInfo
	readableCacheReturns       map[string]renderedDeclInfo
	readableFrozenReturns      map[string]renderedDeclInfo
	readableFloatFunctions     map[string]bool
	readableHeaderParamSigs    map[string]readableFuncSignature
	readableHeaderReturns      map[string]renderedDeclInfo
	readableStructFields       map[string]map[string]renderedDeclInfo
	readableFrozenParamSigs    map[string]readableFuncSignature
	readableNoInnerParallel    bool
	readableCacheScopesValid   bool
	readableCacheValid         bool
	cleanupLineBuf             []cleanupLine
	compactLineBuf             []compactLine
	readableMaskBuffers        [2][]byte
	readableMaskNext           int
	inReturn                   bool

	fn              *ssa.Function
	dfn             *Function
	savedFrameSlot  bool
	deadFrameStores map[*ssamachine.Effect]bool
	frame           ssamachine.Frame
	frameSize       int64
	frameStorage    string
	frameAccesses   [len(frameViews)]bool
	frameAbove      int64
	frameID         int
	savedArgs       map[*ssamachine.Effect]bool
	savedOrigins    map[int64][2]int64
	params          []*Local
	paramNames      map[int64]string
	paramCType      map[int64]*CType
	inlineIDs       map[int64]bool
	deadPhis        map[int64]bool
	named           map[int64]bool
	aliasIDs        map[int64]int64
	hoistedIDs      map[int64]bool
	hoisted         map[int64][]*ssa.Value
	cseValues       map[string]cseEntry
	dominators      *dominance.Tree
	curBlock        int64
	dedupPairs      int
	activeExpr      map[int64]int
	exprDepth       int
	resolving       map[int64]bool
	referencedIDs   map[int64]bool
	frameUsed       bool
	locals          []*ssaLocal
	valueNames      map[int64]string
	nameToID        map[string]int64
	valCache        map[int64]ssa.Value
	instCache       map[int64]ssa.Instruction
	valueTypes      map[int64]*CType
	// Collect assignment targets while emitting the body once. SSA use lists
	// do not include writes performed by an edge transfer or a memory effect.
	written   map[int64]string
	body      strings.Builder
	copySites []phiCopySite
	edgeTemps []string
	// phiEdgeNames maps an incoming value to the phi whose variable it now
	// writes; the value keeps its statement and loses its own name.
	phiEdgeNames map[int64]int64
	// A call that supplies the phi directly also carries the
	// source of the edge copy it replaced.
	phiCallOrigins map[int64]int64
	reusedNames    int
	// live holds every value an observable use reaches; deadLoads holds the
	// load results whose statement nothing reads.
	live      liveUses
	deadLoads map[int64]bool
	// pendingSource holds the instructions whose text an inlined value puts
	// on the statement being written, so the line keeps mapping to them.
	pendingSource []int64
	// placeholders holds undefined values that no load assigns.
	placeholders map[int64]bool
	missingArgs  []Local
	// bareCalls holds calls whose result nothing reads; only the call itself
	// is emitted, with no assignment and no declaration.
	bareCalls map[int64]bool
	// inlineLoads holds load results rendered inside the store that consumes
	// them instead of through a named temporary.
	inlineLoads          map[int64]bool
	denseBase            int64
	denseLen             int64
	valSlots             []ssa.Value
	valSeen              []bool
	instSlots            []ssa.Instruction
	instSeen             []bool
	typeSlots            []*CType
	recoveredDense       []int64
	analyzeIdx           []int32
	analyzeMarks         []uint32
	analyzeEntries       []cachedAnalyze
	analyzeGen           uint32
	constIntCache        map[int64]constIntCacheEntry
	constIntActive       map[int64]bool
	collectedIDs         []int64
	declared             map[int64]bool
	stmtValues           map[int64]bool
	phiValues            map[int64]bool
	inlinedIDs           map[int64]bool
	loadResults          map[int64]*ssamachine.Effect
	loadResultIDs        map[int64]bool
	effectUsedIDs        map[int64]bool
	effectsCollected     bool
	programEffectUsedIDs map[int64]bool
	pointerAlias         map[int64]*ssaLocal
	effects              map[int64][]*ssamachine.Effect
	blockStartEffects    map[int64][]*ssamachine.Effect
	overlappingFrameOps  map[*ssamachine.Effect]bool
	byteNames            map[*ssamachine.ByteValue]string
	startEffect          []*ssamachine.Effect
	startEmitted         bool
	blocks               map[int64]*ssa.BasicBlock
	predIndex            map[int64]map[int64]int
	names                map[string]int

	sourceRanges []sourceRange
}

// sourceRange records the output bytes one SSA instruction wrote. The range is
// resolved to line numbers after the whole program has been rendered.
type sourceRange struct {
	start  int
	end    int
	origin core.InstructionLocation
}

// ssaLocal is a DWARF local resolved to the entry-stack-pointer offset.
type ssaLocal struct {
	Local     *Local
	Name      string
	Offset    int64
	AltOffset int64
	HasAlt    bool
	spill     pointerSpill
}

func (e *ssaEmitter) knownExtern(name string) bool {
	base := debugName(name)
	if isVariadic(base) || isVoidExtern(base) || headerExterns[base] {
		return true
	}
	if isSetjmpName(base) || isLongjmpName(base) || isCppEHRuntimeName(base) {
		return true
	}
	_, ok := e.p.fallbackExterns()[base]
	return ok
}

func (e *ssaEmitter) selectFunctions() []*ssa.Function {
	byName := make(map[string]*ssa.Function)
	var ordered []*ssa.Function
	e.program.Funcs.ForEach(func(_ string, function *ssa.Function) bool {
		if function == nil || function.IsExtern() || len(function.Blocks) == 0 {
			return true
		}
		if strings.Contains(function.GetVerboseName(), "boundary: plt") {
			return true
		}
		name := function.GetName()
		if name == "" || e.knownExtern(name) {
			return true
		}
		if existing := byName[name]; existing == nil || (existing.IsExtern() && !function.IsExtern()) || len(function.Blocks) > len(existing.Blocks) {
			byName[name] = function
		}
		ordered = append(ordered, function)
		return true
	})
	// Whole-image lift emits every decoded function. Reachability from main
	// and _start silently discarded complete functions whenever the entry stub
	// could not prove its callee chain (stripped binaries, ObjC/Swift tables,
	// or a truncated direct-call scan).
	if len(byName) > 0 {
		all := make([]*ssa.Function, 0, len(byName))
		added := make(map[*ssa.Function]bool, len(byName))
		for _, fn := range ordered {
			best := byName[fn.GetName()]
			if best == nil || added[best] {
				continue
			}
			added[best] = true
			all = append(all, best)
		}
		if len(all) > 0 {
			return all
		}
	}
	start := byName["main"]
	if start == nil && e.entryMain != "" {
		start = byName[e.entryMain]
	}
	if start == nil {
		start = byName["_start"]
	}
	if start == nil {
		return ordered
	}
	byAddr := make(map[uint64]*ssa.Function, len(byName))
	if e.machine != nil {
		for _, meta := range e.machine.Functions {
			if meta.Address != 0 && meta.Name != "" {
				if target := byName[meta.Name]; target != nil {
					byAddr[meta.Address] = target
				}
			}
		}
	}
	if e.artifact != nil && e.artifact.Image != nil {
		for _, sym := range e.artifact.Image.Symbols {
			if sym.Address == 0 || sym.Name == "" {
				continue
			}
			if target := byName[sym.Name]; target != nil {
				if _, exists := byAddr[sym.Address]; !exists {
					byAddr[sym.Address] = target
				}
			}
		}
	}
	seen := make(map[*ssa.Function]bool)
	var result []*ssa.Function
	queue := []*ssa.Function{start}
	seenDataAddr := make(map[uint64]bool)
	ptrSize := uint64(e.p.pointerSize)
	if ptrSize != 4 && ptrSize != 8 {
		ptrSize = 8
	}
	var order binary.ByteOrder = binary.LittleEndian
	if e.artifact != nil && e.artifact.Target.ByteOrder == core.BigEndian {
		order = binary.BigEndian
	}
	enqueueDataTableTargets := func(base uint64) {
		if base == 0 || seenDataAddr[base] || e.artifact == nil || e.artifact.Image == nil {
			return
		}
		seenDataAddr[base] = true
		sec, secOK := e.artifact.Image.SectionAt(base)
		if !secOK || sec.VirtualAddress == 0 || isNonUserDataSection(sec.Name) {
			return
		}
		if _, err := e.artifact.RegionAt(base, ptrSize); err != nil {
			return
		}
		readPtr := func(addr uint64) (uint64, bool) {
			region, err := e.artifact.RegionAt(addr, ptrSize)
			if err != nil {
				return 0, false
			}
			raw, err := e.artifact.Reader.Bytes(region.Offset, ptrSize)
			if err != nil || uint64(len(raw)) < ptrSize {
				return 0, false
			}
			if ptrSize == 8 {
				return order.Uint64(raw), true
			}
			return uint64(order.Uint32(raw)), true
		}
		const maxTableBytes = uint64(256)
		limit := maxTableBytes
		if secEnd := sec.VirtualAddress + sec.MemorySize; secEnd > base && secEnd-base < limit {
			limit = secEnd - base
		}
		if sym, ok := e.artifact.Image.SymbolAt(base); ok && sym.Address == base && sym.Size > 0 && sym.Size < limit {
			limit = sym.Size
		}
		foundReloc := false
		for _, r := range e.artifact.Image.RelocationsInRange(base, base+limit) {
			if (r.Address-base)%ptrSize != 0 {
				continue
			}
			t := r.Value
			if t == 0 {
				t, _ = readPtr(r.Address)
			}
			if target := byAddr[t]; target != nil {
				foundReloc = true
				if !seen[target] {
					queue = append(queue, target)
				}
			}
		}
		if !foundReloc {
			for off := uint64(0); off+ptrSize <= limit; off += ptrSize {
				v, ok := readPtr(base + off)
				if !ok {
					break
				}
				if target := byAddr[v]; target != nil && !seen[target] {
					queue = append(queue, target)
				}
			}
		}
	}
	enqueueConstTarget := func(val ssa.Value) {
		if val == nil {
			return
		}
		if fn, ok := val.(*ssa.Function); ok && fn != nil {
			if target := byName[fn.GetName()]; target != nil && !seen[target] {
				queue = append(queue, target)
			}
			return
		}
		if constant, ok := ssa.ToConstInst(val); ok && constant != nil {
			if addr, ok := constAddress(constant); ok {
				if target := byAddr[addr]; target != nil && !seen[target] {
					queue = append(queue, target)
				} else {
					enqueueDataTableTargets(addr)
				}
			}
		}
	}
	for len(queue) > 0 {
		function := queue[0]
		queue = queue[1:]
		if function == nil || seen[function] {
			continue
		}
		seen[function] = true
		result = append(result, function)
		for _, blockID := range function.Blocks {
			block, ok := function.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, instructionID := range block.Insts {
				instruction, ok := function.GetValueById(instructionID)
				if !ok || instruction == nil {
					continue
				}
				if call, ok := ssa.ToCall(instruction); ok && call != nil {
					if callee, ok := call.GetValueById(call.Method); ok {
						enqueueConstTarget(callee)
					}
					for _, argID := range call.Args {
						if argVal, ok := call.GetValueById(argID); ok {
							enqueueConstTarget(argVal)
						}
					}
				}
				enqueueConstTarget(instruction)
				for _, op := range instruction.GetValues() {
					enqueueConstTarget(op)
				}
			}
		}
		if e.machine != nil {
			for _, eff := range e.machine.Effects[function] {
				enqueueConstTarget(eff.Value)
			}
		}
	}
	// A budgeted whole-image scan can include the ELF entry stub but not the
	// image's main. Its reachable set is then just _start, which discards the
	// rest of the decoded sample. Keep that sample instead of emitting a
	// single startup function.
	if len(result) <= 1 && len(ordered) > 1 {
		all := make([]*ssa.Function, 0, len(byName))
		added := make(map[*ssa.Function]bool, len(byName))
		for _, fn := range ordered {
			best := byName[fn.GetName()]
			if best == nil || added[best] {
				continue
			}
			added[best] = true
			all = append(all, best)
		}
		if len(all) > len(result) {
			return all
		}
	}
	return result
}

func (e *ssaEmitter) activeEffectUsedIDs() map[int64]bool {
	if e.effectsCollected {
		return e.effectUsedIDs
	}
	return e.programEffectUsedIDs
}

func (e *ssaEmitter) collectData() {
	if e.machine != nil {
		e.programEffectUsedIDs = make(map[int64]bool)
		for _, function := range e.functions {
			if function == nil {
				continue
			}
			for i := range e.machine.Effects[function] {
				effect := &e.machine.Effects[function][i]
				if effect.Address != nil {
					e.programEffectUsedIDs[effect.Address.GetId()] = true
				}
				if effect.Value != nil {
					e.programEffectUsedIDs[effect.Value.GetId()] = true
				}
			}
		}
	}
	seen := make(map[int64]bool)
	collect := func(value ssa.Value) {
		if value == nil || seen[value.GetId()] {
			return
		}
		seen[value.GetId()] = true
		// Address differences need one backing object. A string literal
		// would copy only the first NUL-terminated element of a table
		// and lose the identity of its other references.
		if op, ok := value.(*ssa.BinOp); ok && op.Op == ssa.OpSub {
			rhs, _ := op.GetValueById(op.Y)
			if addr, ok := differenceBase(rhs); ok {
				if _, ok := e.literalAt(addr); ok {
					if e.differenceBases == nil {
						e.differenceBases = make(map[uint64]bool)
					}
					e.differenceBases[addr] = true
				}
			}
		}
		if constant, ok := ssa.ToConstInst(value); ok {
			if address, ok := constAddress(constant); ok && e.canConstantBeAddress(address, constant) {
				e.data.ensure(address)
			}
		}
	}
	for _, function := range e.functions {
		if function == nil {
			continue
		}
		for _, blockID := range function.Blocks {
			block, ok := function.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, id := range block.Insts {
				value, ok := function.GetValueById(id)
				if ok && value != nil {
					collect(value)
				}
			}
			for _, id := range block.Phis {
				value, ok := function.GetValueById(id)
				if ok && value != nil {
					collect(value)
				}
			}
		}
		if e.machine != nil {
			for _, effect := range e.machine.Effects[function] {
				collect(effect.Address)
				collect(effect.Value)
			}
		}
	}
	e.discoverTransitiveDataBlobs()
	e.data.coalesce()
}

func (e *ssaEmitter) discoverTransitiveDataBlobs() {
	if e.noExterns || e.data == nil || e.data.external || e.data.codeOnly || len(e.data.blobs) == 0 {
		return
	}
	if e.artifact == nil || e.artifact.Image == nil {
		return
	}
	ptrSize := uint64(e.p.pointerSize)
	if ptrSize != 4 && ptrSize != 8 {
		return
	}
	var order binary.ByteOrder = binary.LittleEndian
	if e.artifact.Target.ByteOrder == core.BigEndian {
		order = binary.BigEndian
	}
	scanRawSlots := len(e.artifact.Image.Relocations) == 0 || strings.EqualFold(e.artifact.Image.ObjectType, "ET_EXEC")
	scanned := make(map[*dataBlob]bool, len(e.data.blobs))
	tryEnsure := func(addr uint64) {
		if addr == 0 || e.funcByAddr[addr] != "" || e.data.inExecutable(addr) {
			return
		}
		sec, ok := e.artifact.Image.SectionAt(addr)
		if !ok || sec.VirtualAddress == 0 || isNonUserDataSection(sec.Name) {
			return
		}
		e.data.ensure(addr)
	}
	for round := 0; round < 4; round++ {
		before := len(e.data.blobs)
		snapshot := make([]*dataBlob, 0, len(e.data.blobs))
		for _, b := range e.data.blobs {
			if !scanned[b] {
				scanned[b] = true
				snapshot = append(snapshot, b)
			}
		}
		if len(snapshot) == 0 {
			break
		}
		for _, blob := range snapshot {
			if len(blob.bytes) == 0 {
				continue
			}
			for _, rel := range e.artifact.Image.RelocationsInRange(blob.base, blob.base+uint64(len(blob.bytes))) {
				if rel.Type != "" &&
					rel.Type != "IMAGE_REL_BASED_DIR64" &&
					rel.Type != "IMAGE_REL_BASED_HIGHLOW" &&
					!strings.HasSuffix(rel.Type, "_RELATIVE") {
					continue
				}
				targetVA := rel.Value
				if targetVA == 0 && rel.Address >= blob.base {
					off := rel.Address - blob.base
					if off+ptrSize <= uint64(len(blob.bytes)) {
						if ptrSize == 8 {
							targetVA = order.Uint64(blob.bytes[off : off+8])
						} else {
							targetVA = uint64(order.Uint32(blob.bytes[off : off+4]))
						}
					}
				}
				tryEnsure(targetVA)
			}
			if scanRawSlots {
				for off := uint64(0); off+ptrSize <= uint64(len(blob.bytes)); off += ptrSize {
					var candVA uint64
					if ptrSize == 8 {
						candVA = order.Uint64(blob.bytes[off : off+8])
					} else {
						candVA = uint64(order.Uint32(blob.bytes[off : off+4]))
					}
					tryEnsure(candVA)
				}
			}
		}
		if len(e.data.blobs) == before {
			break
		}
	}
}

// stdlibExterns lists the libc entries the generated file may call. <stdlib.h>
// is not included (its glibc types clash with recovered ones), so each entry is
// declared locally and only when the rendered functions use it.
var stdlibExterns = []struct{ name, decl string }{
	{"malloc", "void *malloc(size_t);"},
	{"calloc", "void *calloc(size_t, size_t);"},
	{"realloc", "void *realloc(void *, size_t);"},
	{"reallocarray", "void *reallocarray(void *, size_t, size_t);"},
	{"free", "void free(void *);"},
	{"abort", "void abort(void) __attribute__((__noreturn__));"},
	{"exit", "void exit(int) __attribute__((__noreturn__));"},
	{"_exit", "void _exit(int) __attribute__((__noreturn__));"},
	{"strtol", "long strtol(const char *, char **, int);"},
	{"strtoul", "unsigned long strtoul(const char *, char **, int);"},
	{"strtoll", "long long strtoll(const char *, char **, int);"},
	{"strtoull", "unsigned long long strtoull(const char *, char **, int);"},
	{"strtod", "double strtod(const char *, char **);"},
	{"strtof", "float strtof(const char *, char **);"},
	{"atoi", "int atoi(const char *);"},
	{"atol", "long atol(const char *);"},
	{"atoll", "long long atoll(const char *);"},
	{"getenv", "char *getenv(const char *);"},
	{"unlink", "int unlink(const char *);"},
	{"fchown", "int fchown(int, unsigned int, unsigned int);"},
	{"pwrite64", "long pwrite64(int, const void *, unsigned long, long);"},
	{"chdir", "int chdir(const char *);"},
	{"access", "int access(const char *, int);"},
	{"write", "long write(int, const void *, unsigned long);"},
	{"geteuid", "unsigned int geteuid(void);"},
	{"syscall", "long syscall(long, ...);"},
	{"fopen64", "FILE *fopen64(const char *, const char *);"},
	{"fgets_unlocked", "char *fgets_unlocked(char *, int, FILE *);"},
	{"rawmemchr", "void *rawmemchr(const void *, int);"},
	{"basename", "char *basename(const char *);"},
	{"__overflow", "int __overflow(FILE *, int);"},
	{"__uflow", "int __uflow(FILE *);"},
	{"__underflow", "int __underflow(FILE *);"},
	{"clearerr_unlocked", "void clearerr_unlocked(FILE *);"},
	{"fflush_unlocked", "int fflush_unlocked(FILE *);"},
	{"fputs_unlocked", "int fputs_unlocked(const char *, FILE *);"},
	{"fputc_unlocked", "int fputc_unlocked(int, FILE *);"},
	{"fgetc_unlocked", "int fgetc_unlocked(FILE *);"},
	{"putc_unlocked", "int putc_unlocked(int, FILE *);"},
	{"getc_unlocked", "int getc_unlocked(FILE *);"},
	{"fread_unlocked", "size_t fread_unlocked(void *, size_t, size_t, FILE *);"},
	{"fwrite_unlocked", "size_t fwrite_unlocked(const void *, size_t, size_t, FILE *);"},
	{"strchrnul", "char *strchrnul(const char *, int);"},
	{"strtok_r", "char *strtok_r(char *, const char *, char **);"},
	{"putchar_unlocked", "int putchar_unlocked(int);"},
	{"getchar_unlocked", "int getchar_unlocked(void);"},
	{"feof_unlocked", "int feof_unlocked(FILE *);"},
	{"ferror_unlocked", "int ferror_unlocked(FILE *);"},
	{"wcslen", "size_t wcslen(const wchar_t *);"},
	{"wcscmp", "int wcscmp(const wchar_t *, const wchar_t *);"},
	{"wcsncmp", "int wcsncmp(const wchar_t *, const wchar_t *, size_t);"},
	{"wcscpy", "wchar_t *wcscpy(wchar_t *, const wchar_t *);"},
	{"wcsncpy", "wchar_t *wcsncpy(wchar_t *, const wchar_t *, size_t);"},
	{"wcscat", "wchar_t *wcscat(wchar_t *, const wchar_t *);"},
	{"wcsncat", "wchar_t *wcsncat(wchar_t *, const wchar_t *, size_t);"},
	{"wcschr", "wchar_t *wcschr(const wchar_t *, wchar_t);"},
	{"wcsrchr", "wchar_t *wcsrchr(const wchar_t *, wchar_t);"},
	{"wcsstr", "wchar_t *wcsstr(const wchar_t *, const wchar_t *);"},
	{"wcscoll", "int wcscoll(const wchar_t *, const wchar_t *);"},
	{"wcsxfrm", "size_t wcsxfrm(wchar_t *, const wchar_t *, size_t);"},
	{"mbsinit", "int mbsinit(const void *);"},
	{"mbsrtowcs", "size_t mbsrtowcs(wchar_t *, const char **, size_t, void *);"},
	{"wcsrtombs", "size_t wcsrtombs(char *, const wchar_t **, size_t, void *);"},
	{"__printf_chk", "int __printf_chk(int, const char *, ...);"},
	{"__fprintf_chk", "int __fprintf_chk(FILE *, int, const char *, ...);"},
	{"__sprintf_chk", "int __sprintf_chk(char *, int, size_t, const char *, ...);"},
	{"__snprintf_chk", "int __snprintf_chk(char *, size_t, int, size_t, const char *, ...);"},
	{"__vprintf_chk", "int __vprintf_chk(int, const char *, void *);"},
	{"__vfprintf_chk", "int __vfprintf_chk(FILE *, int, const char *, void *);"},
	{"__vsprintf_chk", "int __vsprintf_chk(char *, int, size_t, const char *, void *);"},
	{"__vsnprintf_chk", "int __vsnprintf_chk(char *, size_t, int, size_t, const char *, void *);"},
	{"__strcpy_chk", "char *__strcpy_chk(char *, const char *, size_t);"},
	{"__strncpy_chk", "char *__strncpy_chk(char *, const char *, size_t, size_t);"},
	{"__strcat_chk", "char *__strcat_chk(char *, const char *, size_t);"},
	{"__strncat_chk", "char *__strncat_chk(char *, const char *, size_t, size_t);"},
	{"__memcpy_chk", "void *__memcpy_chk(void *, const void *, size_t, size_t);"},
	{"__memmove_chk", "void *__memmove_chk(void *, const void *, size_t, size_t);"},
	{"__memset_chk", "void *__memset_chk(void *, int, size_t, size_t);"},
	{"__isoc23_strtol", "long __isoc23_strtol(const char *, char **, int);"},
	{"__isoc23_strtoul", "unsigned long __isoc23_strtoul(const char *, char **, int);"},
	{"__isoc23_strtoll", "long long __isoc23_strtoll(const char *, char **, int);"},
	{"__isoc23_strtoull", "unsigned long long __isoc23_strtoull(const char *, char **, int);"},
	{"__isoc23_sscanf", "int __isoc23_sscanf(const char *, const char *, ...);"},
	{"__isoc99_sscanf", "int __isoc99_sscanf(const char *, const char *, ...);"},
	{"_stricmp", "int _stricmp(const char *, const char *);"},
	{"strcpy_s", "int strcpy_s(char *, size_t, const char *);"},
	{"strncpy_s", "int strncpy_s(char *, size_t, const char *, size_t);"},
	{"__acrt_iob_func", "FILE *__acrt_iob_func(unsigned);"},
	{"_Unwind_Resume", "void _Unwind_Resume(void *);"},
	// Extension prototypes may be hidden by the target header's feature macros.
	{"strdup", "char *strdup(const char *);"},
	{"strndup", "char *strndup(const char *, size_t);"},
	{"strcasecmp", "int strcasecmp(const char *, const char *);"},
	{"strcasestr", "char *strcasestr(const char *, const char *);"},
	{"strlcpy", "size_t strlcpy(char *, const char *, size_t);"},
	{"system", "int system(const char *);"},
	{"qsort", "void qsort(void *, size_t, size_t, int (*)(const void *, const void *));"},
	{"bsearch", "void *bsearch(const void *, const void *, size_t, size_t, int (*)(const void *, const void *));"},
	{"rand", "int rand(void);"},
	{"srand", "void srand(unsigned int);"},
	{"abs", "int abs(int);"},
	{"labs", "long labs(long);"},
	{"llabs", "long long llabs(long long);"},
}

func (e *ssaEmitter) header() {
	e.declaredExterns = make(map[string]bool)
	e.out.WriteString("/* Generated by reify from LowIR SSA. */\n")
	if e.noExterns {
		e.emitDataDeclarations()
		return
	}
	e.out.WriteString("#include <stdalign.h>\n")
	e.out.WriteString("#include <stdbool.h>\n")
	e.out.WriteString("#include <stddef.h>\n")
	e.out.WriteString("#include <stdint.h>\n")
	e.out.WriteString("#include <stdio.h>\n")
	used := e.usedExternNames()
	for _, name := range []string{"_Znwm", "_Znwj", "_Znam", "_Znaj"} {
		if used[name] {
			used["malloc"] = true
			break
		}
	}
	for _, name := range []string{"_ZdlPv", "_ZdlPvm", "_ZdlPvj", "_ZdaPv", "_ZdaPvm", "_ZdaPvj"} {
		if used[name] {
			used["free"] = true
			break
		}
	}
	for _, use := range headerUses {
		if !use.functions {
			continue
		}
		for _, name := range use.names {
			if used[name] {
				e.declaredExterns[name] = true
			}
		}
	}
	// Runtime hooks and the test harness call these even when no selected
	// function does, so the declaration must stay available.
	used["exit"], used["_exit"], used["abort"] = true, true, true
	if e.usedCppEH {
		used["calloc"], used["free"] = true, true
	}
	e.typedExterns = make(map[string]*Function)
	e.declareDescriptorCalls(used)
	if used["dcgettext"] && !e.selected["dcgettext"] && e.modelExtern("dcgettext") == nil {
		text := e.bytePointerType()
		e.declareExtern("dcgettext", "char *dcgettext(const char *, const char *, int);", text, text, text, signedType(4))
	}
	if used["__memcpy_chk"] && !e.selected["__memcpy_chk"] {
		ptr, size := e.p.pointerType(), unsignedType(e.p.pointerSize)
		e.declareExtern("__memcpy_chk", "void *__memcpy_chk(void *, const void *, size_t, size_t);", ptr, ptr, ptr, size, size)
	}
	for _, entry := range stdlibExterns {
		if !used[entry.name] && !used[e.emittedName(entry.name)] {
			continue
		}
		e.out.WriteString(entry.decl + "\n")
		e.declaredExterns[entry.name] = true
	}
	if !e.declaredExterns["calloc"] {
		e.out.WriteString("void *calloc(size_t, size_t);\n")
	}
	e.out.WriteString("#include <string.h>\n")
	if e.readableC {
		e.out.WriteString("#ifndef __REIFY_READABLE_HELPERS_DEFINED\n#define __REIFY_READABLE_HELPERS_DEFINED\n")
		e.out.WriteString("typedef void *__reify_alias_ptr __attribute__((__aligned__(1), __may_alias__));\n")
		e.out.WriteString("#define __reify_byte_ptr(b) ((uint8_t *)(uintptr_t)(b))\n")
		e.out.WriteString("#define __reify_ptr(v) ((void *)(uintptr_t)(v))\n")
		e.out.WriteString("#define __reify_char_ptr(v) ((char *)(uintptr_t)(v))\n")
		e.out.WriteString("#define __reify_ptr_bits(v) ((uint64_t)(v))\n")
		e.out.WriteString("#define __reify_ptr_bits32(v) ((uint32_t)(uintptr_t)(v))\n")
		e.out.WriteString("static inline uint64_t __reify_fp_bits64(double x) { union { double d; uint64_t u; } v; v.d = x; return v.u; }\n")
		e.out.WriteString("static inline uint32_t __reify_fp_bits32(float x) { union { float f; uint32_t u; } v; v.f = x; return v.u; }\n")
		if !e.isBigEndian() {
			e.out.WriteString("static inline uint64_t reify_ptr_to_u64(const void *p) { uint64_t v = 0; memcpy(&v, &p, sizeof(p)); return v; }\n")
			e.out.WriteString("static inline int64_t reify_ptr_to_i64(const void *p) { uint64_t v = 0; memcpy(&v, &p, sizeof(p)); int64_t r; memcpy(&r, &v, sizeof(r)); return r; }\n")
			e.out.WriteString("static inline uint32_t reify_ptr_to_u32(const void *p) { uint64_t v = 0; memcpy(&v, &p, sizeof(p)); uint32_t r = 0; memcpy(&r, &v, sizeof(r)); return r; }\n")
			e.out.WriteString("static inline int32_t reify_ptr_to_i32(const void *p) { uint64_t v = 0; memcpy(&v, &p, sizeof(p)); int32_t r = 0; memcpy(&r, &v, sizeof(r)); return r; }\n")
			e.out.WriteString("static inline uint16_t reify_ptr_to_u16(const void *p) { uint64_t v = 0; memcpy(&v, &p, sizeof(p)); uint16_t r = 0; memcpy(&r, &v, sizeof(r)); return r; }\n")
			e.out.WriteString("static inline int16_t reify_ptr_to_i16(const void *p) { uint64_t v = 0; memcpy(&v, &p, sizeof(p)); int16_t r = 0; memcpy(&r, &v, sizeof(r)); return r; }\n")
			e.out.WriteString("static inline uint8_t reify_ptr_to_u8(const void *p) { uint64_t v = 0; memcpy(&v, &p, sizeof(p)); uint8_t r = 0; memcpy(&r, &v, sizeof(r)); return r; }\n")
			e.out.WriteString("static inline int8_t reify_ptr_to_i8(const void *p) { uint64_t v = 0; memcpy(&v, &p, sizeof(p)); int8_t r = 0; memcpy(&r, &v, sizeof(r)); return r; }\n")
			e.out.WriteString("static inline void *reify_u64_to_ptr(uint64_t x) { uintptr_t v = x; void *p = 0; memcpy(&p, &v, sizeof(p)); return p; }\n")
			e.out.WriteString("static inline uintptr_t reify_u64_to_uptr(uint64_t x) { return x; }\n")
		}
		e.out.WriteString("static inline __reify_alias_ptr __reify_ptr_load_raw(uintptr_t addr) { return *(const __reify_alias_ptr *)addr; }\n")
		e.out.WriteString("#define __reify_ptr_load(a) __reify_ptr_load_raw((uintptr_t)(a))\n")
		e.out.WriteString("static inline void __reify_ptr_store_raw(uintptr_t p, __reify_alias_ptr v) { *(__reify_alias_ptr *)p = v; }\n")
		e.out.WriteString("#define __reify_ptr_store(a, v) __reify_ptr_store_raw((uintptr_t)(a), (__reify_alias_ptr)(uintptr_t)(v))\n")
		e.out.WriteString("static inline __reify_alias_ptr __reify_ptr_load_at_raw(uintptr_t b, uintptr_t i) { return *(__reify_alias_ptr *)(b + i * sizeof(void *)); }\n")
		e.out.WriteString("#define __reify_ptr_load_at(b, i) __reify_ptr_load_at_raw((uintptr_t)(b), (uintptr_t)(i))\n")
		e.out.WriteString("static inline void __reify_ptr_store_at_raw(uintptr_t b, uintptr_t i, __reify_alias_ptr v) { *(__reify_alias_ptr *)(b + i * sizeof(void *)) = v; }\n")
		e.out.WriteString("#define __reify_ptr_store_at(b, i, v) __reify_ptr_store_at_raw((uintptr_t)(b), (uintptr_t)(i), (__reify_alias_ptr)(uintptr_t)(v))\n")
		for _, h := range []struct {
			bits int
			c    string
		}{{8, "uint8_t"}, {16, "uint16_t"}, {32, "uint32_t"}, {64, "uint64_t"}} {
			e.out.WriteString(fmt.Sprintf("typedef %s __reify_u%d __attribute__((__aligned__(1), __may_alias__));\n", h.c, h.bits))
			e.out.WriteString(fmt.Sprintf("static inline %s __reify_load_u%d_raw(uintptr_t a) { return *(const __reify_u%d *)a; }\n", h.c, h.bits, h.bits))
			e.out.WriteString(fmt.Sprintf("#define __reify_load_u%d(a) __reify_load_u%d_raw((uintptr_t)(a))\n", h.bits, h.bits))
			e.out.WriteString(fmt.Sprintf("static inline void __reify_store_u%d_raw(uintptr_t a, %s v) { *(__reify_u%d *)a = v; }\n", h.bits, h.c, h.bits))
			e.out.WriteString(fmt.Sprintf("#define __reify_store_u%d(a, v) __reify_store_u%d_raw((uintptr_t)(a), (%s)(uintptr_t)(v))\n", h.bits, h.bits, h.c))
			e.out.WriteString(fmt.Sprintf("static inline %s __reify_load_u%d_at_raw(uintptr_t b, uintptr_t i) { return *(const __reify_u%d *)(b + i * sizeof(%s)); }\n", h.c, h.bits, h.bits, h.c))
			e.out.WriteString(fmt.Sprintf("#define __reify_load_u%d_at(b, i) __reify_load_u%d_at_raw((uintptr_t)(b), (uintptr_t)(i))\n", h.bits, h.bits))
			e.out.WriteString(fmt.Sprintf("static inline void __reify_store_u%d_at_raw(uintptr_t b, uintptr_t i, %s v) { *(__reify_u%d *)(b + i * sizeof(%s)) = v; }\n", h.bits, h.c, h.bits, h.c))
			e.out.WriteString(fmt.Sprintf("#define __reify_store_u%d_at(b, i, v) __reify_store_u%d_at_raw((uintptr_t)(b), (uintptr_t)(i), (%s)(uintptr_t)(v))\n", h.bits, h.bits, h.c))
		}
		e.out.WriteString("#endif\n")
	}
	if used["__stack_chk_fail"] {
		e.out.WriteString("extern void __stack_chk_fail(void);\n")
	}
	// Segment-relative accesses read a thread or processor base this
	// translation unit does not own. The arrays keep the displacement
	// visible as an offset from a named base instead of an absolute address.
	tls, gs := e.usedSegmentBases()
	if e.p.bits == 32 {
		// The 32-bit pointer helper probes both segment ranges.
		tls, gs = true, true
	}
	if tls {
		e.out.WriteString("static uint8_t __reify_tls[65536] __attribute__((unused));\n")
	}
	if gs {
		e.out.WriteString("static uint8_t __reify_gs[65536] __attribute__((unused));\n")
	}
	if e.p.bits == 32 && !e.noExterns {
		e.out.WriteString("static uint8_t __reify_stack32[262144] __attribute__((aligned(16), unused));\n")
		e.out.WriteString("static size_t __reify_sp32 __attribute__((unused)) = 0;\n")
		e.out.WriteString("static inline void __reify_sp32_restore(size_t *saved) __attribute__((unused));\n")
		e.out.WriteString("static inline void __reify_sp32_restore(size_t *saved) { __reify_sp32 = *saved; }\n")
		if e.readableC {
			e.out.WriteString("static inline uint8_t *__reify_frame32(uint8_t *fb, size_t total, size_t aligned, size_t *saved) __attribute__((unused));\n")
			e.out.WriteString("static inline uint8_t *__reify_frame32(uint8_t *fb, size_t total, size_t aligned, size_t *saved) {\n")
			e.out.WriteString("    *saved = __reify_sp32;\n")
			e.out.WriteString("    uint8_t *arr = (__reify_sp32 + aligned <= sizeof(__reify_stack32)) ? (__reify_stack32 + __reify_sp32) : fb;\n")
			e.out.WriteString("    if (arr != fb) __reify_sp32 += aligned;\n")
			e.out.WriteString("    memset(arr, 0, total);\n")
			e.out.WriteString("    return arr;\n")
			e.out.WriteString("}\n")

		}
	}
	if tls || gs {
		e.out.WriteString("static __attribute__((constructor)) void __reify_init_tls(void) {\n")
		if tls {
			e.out.WriteString("    uintptr_t self = (uintptr_t)(__reify_tls + 4096);\n")
			e.out.WriteString("    uintptr_t loc = (uintptr_t)(__reify_tls + 8192);\n")
			e.out.WriteString("    uint32_t tid = 1;\n")
		}
		if gs {
			e.out.WriteString("    uintptr_t gself = (uintptr_t)(__reify_gs + 4096);\n")
		}
		if e.isBigEndian() {
			if e.p.bits == 32 {
				if tls {
					e.out.WriteString("    uint32_t self_w = __builtin_bswap32((uint32_t)self);\n")
					e.out.WriteString("    uint32_t loc_w = __builtin_bswap32((uint32_t)loc);\n")
					e.out.WriteString("    uint32_t tid_w = __builtin_bswap32(tid);\n")
				}
				if gs {
					e.out.WriteString("    uint32_t gself_w = __builtin_bswap32((uint32_t)gself);\n")
				}
			} else {
				if tls {
					e.out.WriteString("    uint64_t self_w = __builtin_bswap64((uint64_t)self);\n")
					e.out.WriteString("    uint64_t loc_w = __builtin_bswap64((uint64_t)loc);\n")
					e.out.WriteString("    uint32_t tid_w = __builtin_bswap32(tid);\n")
				}
				if gs {
					e.out.WriteString("    uint64_t gself_w = __builtin_bswap64((uint64_t)gself);\n")
				}
			}
			if tls {
				e.out.WriteString("    memcpy(__reify_tls, &self_w, sizeof(self_w));\n")
				e.out.WriteString("    memcpy((void *)(self + 0x30), &tid_w, sizeof(tid_w));\n")
				e.out.WriteString("    memcpy((void *)(self + 0xa8), &loc_w, sizeof(loc_w));\n")
			}
			if gs {
				e.out.WriteString("    memcpy(__reify_gs, &gself_w, sizeof(gself_w));\n")
			}
		} else {
			if tls {
				e.out.WriteString("    memcpy(__reify_tls, &self, sizeof(self));\n")
				e.out.WriteString("    memcpy((void *)(self + 0x30), &tid, sizeof(tid));\n")
				e.out.WriteString("    memcpy((void *)(self + 0xa8), &loc, sizeof(loc));\n")
			}
			if gs {
				e.out.WriteString("    memcpy(__reify_gs, &gself, sizeof(gself));\n")
			}
		}
		e.out.WriteString("}\n\n")
	}
	e.emitVecHeader()
	e.emitMathHeader()
	e.emitSyscallHeader()
	e.emitSetjmpHeader()
	e.emitCppEHHeader()
	e.emitBranchExitHeader()
	e.emitDataDeclarations()
	if e.deferReadableStructHelpers {
		e.readableStructHelperOffset = e.out.Len()
	} else {
		e.emitReadableStructPointerHelpers()
	}
	e.emitPtr32Helper()
	e.writeCppEHRuntimeAfterData()
}

func (e *ssaEmitter) emitPtr32Helper() {
	if e.p.bits != 32 || e.noExterns {
		return
	}
	e.out.WriteString("static inline uintptr_t __reify_p32(uintptr_t v) __attribute__((unused));\n")
	e.out.WriteString("static inline uintptr_t __reify_p32(uintptr_t v) {\n")
	e.out.WriteString("    if (v == 0 || (v > 0xffffffffULL && v < 0xffffffff80000000ULL)) return v;\n")
	e.out.WriteString("    uintptr_t base;\n")
	e.out.WriteString("    uint32_t off;\n")
	e.out.WriteString("    base = (uintptr_t)__reify_stack32; off = (uint32_t)v - (uint32_t)base; if (off < sizeof(__reify_stack32)) return base + off;\n")
	e.out.WriteString("    base = (uintptr_t)__reify_tls; off = (uint32_t)v - (uint32_t)base; if (off < sizeof(__reify_tls)) return base + off;\n")
	e.out.WriteString("    base = (uintptr_t)__reify_gs; off = (uint32_t)v - (uint32_t)base; if (off < sizeof(__reify_gs)) return base + off;\n")
	if e.data != nil && !e.data.external && !e.data.codeOnly {
		for _, blob := range e.data.blobs {
			if blob.size > 0 {
				fmt.Fprintf(&e.out, "    base = (uintptr_t)%s; off = (uint32_t)v - (uint32_t)base; if (off < sizeof(%s)) return base + off;\n", blob.name, blob.name)
			}
		}
	}
	e.out.WriteString("    return v;\n")
	e.out.WriteString("}\n\n")
}

func (e *ssaEmitter) emitBranchExitHeader() {
	if !e.usedBranchExits {
		return
	}
	e.out.WriteString("#ifndef REIFY_EXTERNAL_BRANCH_HOOK\n")
	e.out.WriteString("static void __reify_external_branch(uint64_t target) __attribute__((__noreturn__, __unused__));\n")
	e.out.WriteString("static void __reify_external_branch(uint64_t target) {\n")
	e.out.WriteString("    fprintf(stderr, \"reify: unsupported external branch to 0x%llx\\n\", (unsigned long long)target);\n")
	e.out.WriteString("    abort();\n")
	e.out.WriteString("}\n")
	e.out.WriteString("#endif\n")
	e.out.WriteString("#ifndef REIFY_UNRESOLVED_BRANCH_HOOK\n")
	e.out.WriteString("static void __reify_unresolved_branch(const char *reason) __attribute__((__noreturn__, __unused__));\n")
	e.out.WriteString("static void __reify_unresolved_branch(const char *reason) {\n")
	e.out.WriteString("    fprintf(stderr, \"reify: unresolved branch (%s)\\n\", reason ? reason : \"unknown\");\n")
	e.out.WriteString("    abort();\n")
	e.out.WriteString("}\n")
	e.out.WriteString("#endif\n\n")
}

// Keep the printed prototype and the types used at calls together.
func (e *ssaEmitter) declareExtern(name, prototype string, ret *CType, params ...*CType) {
	fn := &Function{Name: name, Extern: true, Return: ret}
	for _, typ := range params {
		fn.Params = append(fn.Params, &Local{Type: typ})
	}
	e.out.WriteString(prototype + "\n")
	e.declaredExterns[name] = true
	e.typedExterns[name] = fn
}

// usedExternNames collects the external names the selected functions call,
// directly or through an imported slot.
func (e *ssaEmitter) usedExternNames() map[string]bool {
	used := make(map[string]bool)
	for _, function := range e.functions {
		for _, blockID := range function.Blocks {
			block, ok := function.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, id := range block.Insts {
				value, ok := function.GetValueById(id)
				if !ok || value == nil {
					continue
				}
				call, ok := ssa.ToCall(value)
				if !ok || call == nil {
					continue
				}
				callee, ok := call.GetValueById(call.Method)
				if !ok || callee == nil {
					continue
				}
				name := e.emittedName(callee.GetName())
				if !validIdentifier(name) {
					name = sanitize(name)
				}
				if name != "" {
					used[name] = true
				}
			}
		}
		if e.machine == nil {
			continue
		}
		for _, effect := range e.machine.Effects[function] {
			if effect.Kind != ssamachine.Load || effect.Address == nil {
				continue
			}
			address, ok := constantLoadAddress(effect.Address)
			if !ok {
				continue
			}
			if name := e.importNameAt(address); name != "" {
				used[e.emittedName(name)] = true
			}
		}
	}
	return used
}

// usedSegmentBases reports whether the rendered functions read a thread or
// processor base, so the matching zeroed array is the only one declared.
func (e *ssaEmitter) usedSegmentBases() (tls, gs bool) {
	seen := make(map[int64]bool)
	var visit func(value ssa.Value)
	visit = func(value ssa.Value) {
		if value == nil || seen[value.GetId()] {
			return
		}
		seen[value.GetId()] = true
		if constant, ok := ssa.ToConstInst(value); ok {
			raw, _ := constant.GetRawValue().(string)
			switch raw {
			case core.TLSBaseIntrinsic, "x86.segment.fs":
				tls = true
			case "x86.segment.gs":
				gs = true
			}
			return
		}
		for _, operand := range value.GetValues() {
			visit(operand)
		}
	}
	for _, function := range e.functions {
		for _, blockID := range function.Blocks {
			block, ok := function.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, id := range block.Insts {
				if value, ok := function.GetValueById(id); ok {
					visit(value)
				}
			}
		}
		if e.machine != nil {
			for _, effect := range e.machine.Effects[function] {
				visit(effect.Address)
				visit(effect.Value)
			}
		}
	}
	return tls, gs
}

// emitDataDeclarations renders the structures and initializers the functions
// refer to, without the fixed prelude.
func (e *ssaEmitter) emitDataDeclarations() {
	for _, name := range e.model.Order {
		e.structDef(e.model.Structs[name])
	}
	for _, blob := range e.data.blobs {
		e.data.definition(&e.out, blob)
	}
	e.externPrototypes()
	for _, function := range e.functions {
		ret, params, name := e.signature(function)
		fmt.Fprintf(&e.out, "/* ABI %s */\n", e.abiComment(ret, params))
		fmt.Fprintf(&e.out, "static %s %s(%s);\n", CTypeName(ret), name, e.paramDecls(params))
	}
	e.emitCppRuntimeShims()
	e.emitDataRelocations()
	e.out.WriteString("\n")
}

// emitDataRelocations emits a compact constructor that patches pointer-sized
// base relocations inside inlined __reify_data_N arrays (e.g. string-pointer
// tables or struct descriptor arrays) so recompiled C code dereferences live
// addresses inside __reify_data_N instead of raw original image VAs.
func (e *ssaEmitter) emitDataRelocations() {
	if e.noExterns || e.data == nil || e.data.external || e.data.codeOnly || len(e.data.blobs) == 0 {
		return
	}
	if e.artifact == nil || e.artifact.Image == nil {
		return
	}
	ptrSize := uint64(e.p.pointerSize)
	if ptrSize != 4 && ptrSize != 8 {
		return
	}
	var order binary.ByteOrder = binary.LittleEndian
	if e.artifact.Target.ByteOrder == core.BigEndian {
		order = binary.BigEndian
	}
	scanRawSlots := len(e.artifact.Image.Relocations) == 0 || strings.EqualFold(e.artifact.Image.ObjectType, "ET_EXEC")
	if len(e.artifact.Image.Relocations) == 0 && !scanRawSlots {
		return
	}
	type blobPair struct{ src, dst int }
	type offPair struct{ srcOff, dstOff uint32 }
	type fnReloc struct {
		srcIdx int
		srcOff uint32
		cName  string
	}
	blobIdxByName := make(map[string]int, len(e.data.blobs))
	for i, blob := range e.data.blobs {
		blobIdxByName[blob.name] = i
	}
	dataRelocs := make(map[blobPair][]offPair)
	var fnRelocs []fnReloc
	seenAddr := make(map[uint64]bool)
	recordSlot := func(srcIdx int, srcOff uint64, targetVA uint64) {
		if targetVA == 0 {
			return
		}
		if cName, ok := e.funcByAddr[targetVA]; ok {
			fnRelocs = append(fnRelocs, fnReloc{srcIdx: srcIdx, srcOff: uint32(srcOff), cName: cName})
			return
		}
		if dstBlob, dstOff, ok := e.data.containing(targetVA); ok {
			dstIdx := blobIdxByName[dstBlob.name]
			pair := blobPair{src: srcIdx, dst: dstIdx}
			dataRelocs[pair] = append(dataRelocs[pair], offPair{srcOff: uint32(srcOff), dstOff: uint32(dstOff)})
		}
	}
	for srcIdx, srcBlob := range e.data.blobs {
		if uint64(len(srcBlob.bytes)) < ptrSize {
			continue
		}
		if e.ctx != nil && e.ctx.Err() != nil {
			return
		}
		for _, rel := range e.artifact.Image.RelocationsInRange(srcBlob.base, srcBlob.base+uint64(len(srcBlob.bytes))) {
			if seenAddr[rel.Address] {
				continue
			}
			if rel.Type != "" &&
				rel.Type != "IMAGE_REL_BASED_DIR64" &&
				rel.Type != "IMAGE_REL_BASED_HIGHLOW" &&
				!strings.HasSuffix(rel.Type, "_RELATIVE") {
				continue
			}
			srcOff := rel.Address - srcBlob.base
			if srcOff+ptrSize > uint64(len(srcBlob.bytes)) {
				continue
			}
			seenAddr[rel.Address] = true
			targetVA := rel.Value
			if targetVA == 0 {
				if ptrSize == 8 {
					targetVA = order.Uint64(srcBlob.bytes[srcOff : srcOff+8])
				} else {
					targetVA = uint64(order.Uint32(srcBlob.bytes[srcOff : srcOff+4]))
				}
			}
			recordSlot(srcIdx, srcOff, targetVA)
		}
		if scanRawSlots {
			for srcOff := uint64(0); srcOff+ptrSize <= uint64(len(srcBlob.bytes)); srcOff += ptrSize {
				slotVA := srcBlob.base + srcOff
				if seenAddr[slotVA] {
					continue
				}
				var candVA uint64
				if ptrSize == 8 {
					candVA = order.Uint64(srcBlob.bytes[srcOff : srcOff+8])
				} else {
					candVA = uint64(order.Uint32(srcBlob.bytes[srcOff : srcOff+4]))
				}
				if candVA == 0 {
					continue
				}
				if _, ok := e.funcByAddr[candVA]; ok {
					seenAddr[slotVA] = true
					recordSlot(srcIdx, srcOff, candVA)
					continue
				}
				if _, _, ok := e.data.containing(candVA); ok {
					seenAddr[slotVA] = true
					recordSlot(srcIdx, srcOff, candVA)
				}
			}
		}
	}
	if len(dataRelocs) == 0 && len(fnRelocs) == 0 {
		return
	}
	pairs := make([]blobPair, 0, len(dataRelocs))
	for pair := range dataRelocs {
		pairs = append(pairs, pair)
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].src != pairs[j].src {
			return pairs[i].src < pairs[j].src
		}
		return pairs[i].dst < pairs[j].dst
	})
	for idx, pair := range pairs {
		entries := dataRelocs[pair]
		fmt.Fprintf(&e.out, "static const uint32_t __reify_reloc_%d[%d][2] = {\n", idx, len(entries))
		for i, ent := range entries {
			if i%4 == 0 {
				e.out.WriteString("    ")
			}
			fmt.Fprintf(&e.out, "{%du,%du},", ent.srcOff, ent.dstOff)
			if i%4 == 3 || i == len(entries)-1 {
				e.out.WriteString("\n")
			} else {
				e.out.WriteString(" ")
			}
		}
		e.out.WriteString("};\n")
	}
	slotType := "uint64_t"
	if ptrSize == 4 {
		slotType = "uint32_t"
	}
	e.out.WriteString("static __attribute__((constructor)) void __reify_relocate_data(void) {\n")
	for idx, pair := range pairs {
		srcName := e.data.blobs[pair.src].name
		dstName := e.data.blobs[pair.dst].name
		entries := dataRelocs[pair]
		fmt.Fprintf(&e.out, "    for (size_t i = 0; i < %d; i++) {\n", len(entries))
		fmt.Fprintf(&e.out, "        %s p = (%s)(uintptr_t)(%s + __reify_reloc_%d[i][1]);\n", slotType, slotType, dstName, idx)
		if e.isBigEndian() {
			fmt.Fprintf(&e.out, "        p = (%s)(%s);\n", slotType, wrapBSwap("p", int64(ptrSize)))
		}
		fmt.Fprintf(&e.out, "        memcpy(%s + __reify_reloc_%d[i][0], &p, sizeof(p));\n", srcName, idx)
		e.out.WriteString("    }\n")
	}
	for _, fr := range fnRelocs {
		srcName := e.data.blobs[fr.srcIdx].name
		if e.isBigEndian() {
			fmt.Fprintf(&e.out, "    { %s p = (%s)(uintptr_t)(&%s); p = (%s)(%s); memcpy(%s + %du, &p, sizeof(p)); }\n", slotType, slotType, fr.cName, slotType, wrapBSwap("p", int64(ptrSize)), srcName, fr.srcOff)
		} else {
			fmt.Fprintf(&e.out, "    { %s p = (%s)(uintptr_t)(&%s); memcpy(%s + %du, &p, sizeof(p)); }\n", slotType, slotType, fr.cName, srcName, fr.srcOff)
		}
	}
	e.out.WriteString("}\n")
}

func (e *ssaEmitter) structDef(def *StructDef) {
	if def == nil || headerStructs[def.Name] {
		return
	}
	kind := "struct"
	if def.Union {
		kind = "union"
	}
	fmt.Fprintf(&e.out, "%s %s {\n", kind, def.Name)
	cursor := int64(0)
	for index, field := range def.Fields {
		if field.Offset > cursor {
			fmt.Fprintf(&e.out, "    uint8_t __pad_%d[%d];\n", index, field.Offset-cursor)
		}
		name := field.Name
		if name == "" {
			name = fmt.Sprintf("field_0x%x_%s", field.Offset, fieldTypeSuffix(field.Type))
		}
		fieldType := field.Type
		fieldSize := field.Size
		if e.p != nil && e.p.bits == 32 && fieldType != nil && fieldType.Kind == TypePointer {
			fmt.Fprintf(&e.out, "#if defined(__SIZEOF_POINTER__) && __SIZEOF_POINTER__ == 4\n")
			fmt.Fprintf(&e.out, "    %s;\n", Declare(fieldType, name))
			fmt.Fprintf(&e.out, "#else\n")
			fmt.Fprintf(&e.out, "    %s;\n", Declare(unsignedType(4), name))
			fmt.Fprintf(&e.out, "#endif\n")
			fieldSize = 4
		} else {
			fmt.Fprintf(&e.out, "    %s;\n", Declare(fieldType, name))
		}
		if field.Offset >= cursor {
			cursor = field.Offset + fieldSize
		}
	}
	if def.Size > cursor {
		fmt.Fprintf(&e.out, "    uint8_t __tail[%d];\n", def.Size-cursor)
	}
	if !def.Union && strings.HasPrefix(def.Name, "recovered_") {
		e.out.WriteString("} __attribute__((packed));\n\n")
		return
	}
	fmt.Fprintf(&e.out, "};\n\n")
}

// abiComment names the calling convention, each argument's register or stack
// slot and width, and the return register. The analyses need the register map
// to tell a call with rcx/rdx/r8 from a no-argument call.
func (e *ssaEmitter) abiComment(ret *CType, params []*Local) string {
	arguments := make([]string, 0, len(params))
	stack := e.p.pointerSize
	abi := e.p.abiLabel()
	isWin64 := len(e.p.arguments) == 4 && strings.EqualFold(e.p.arguments[0], "rcx")
	isSysV64 := abi == "sysv64" && !isWin64 && len(e.p.arguments) == 6
	isAAPCS64 := abi == "aapcs64" && len(e.p.arguments) == 8 && strings.EqualFold(e.p.arguments[0], "x0")
	if isWin64 {
		stack = 0x28
	} else if isAAPCS64 {
		stack = 0
	}
	intIdx := 0
	fpIdx := 0
	for index, param := range params {
		kind := fieldTypeSuffix(param.Type)
		isFP := param.Type != nil && (param.Type.Kind == TypeFloat || param.Type.Kind == TypeVec128)
		if isSysV64 {
			if isFP {
				if fpIdx < 8 {
					arguments = append(arguments, fmt.Sprintf("xmm%d(%s)", fpIdx, kind))
					fpIdx++
					continue
				}
			} else if intIdx < len(e.p.arguments) {
				arguments = append(arguments, fmt.Sprintf("%s(%s)", e.p.arguments[intIdx], kind))
				intIdx++
				continue
			}
		} else if isAAPCS64 {
			if isFP {
				if fpIdx < 8 {
					arguments = append(arguments, fmt.Sprintf("v%d(%s)", fpIdx, kind))
					fpIdx++
					continue
				}
			} else if intIdx < len(e.p.arguments) {
				arguments = append(arguments, fmt.Sprintf("%s(%s)", e.p.arguments[intIdx], kind))
				intIdx++
				continue
			}
		} else if index < len(e.p.arguments) {
			reg := e.p.arguments[index]
			if isWin64 && isFP {
				reg = fmt.Sprintf("xmm%d", index)
			}
			arguments = append(arguments, fmt.Sprintf("%s(%s)", reg, kind))
			continue
		}
		arguments = append(arguments, fmt.Sprintf("stack+0x%x(%s)", stack, kind))
		size := param.Type.SizeBytes()
		if size < e.p.pointerSize {
			size = e.p.pointerSize
		}
		stack += size
	}
	if len(arguments) == 0 {
		arguments = []string{"none"}
	}
	register, kind := "none", "void"
	if ret != nil && ret.Kind != TypeVoid {
		register = e.p.returnRegister
		if ret.Kind == TypeFloat && (register == "rax" || register == "eax") {
			register = "xmm0"
		}
		if register == "" {
			register = "ret"
		}
		kind = fieldTypeSuffix(ret)
	}
	return fmt.Sprintf("%s: args %s; return %s(%s)", e.p.abiLabel(), strings.Join(arguments, ", "), register, kind)
}

type cachedSignature struct {
	ret    *CType
	params []*Local
	name   string
}

func (e *ssaEmitter) signature(function *ssa.Function) (*CType, []*Local, string) {
	if function != nil && e.sigCache != nil {
		if cached, ok := e.sigCache[function.GetId()]; ok {
			return cached.ret, cached.params, cached.name
		}
	}
	ret, params, name := e.computeSignature(function)
	if function != nil {
		if e.sigCache == nil {
			e.sigCache = make(map[int64]cachedSignature, len(e.functions)+4)
		}
		e.sigCache[function.GetId()] = cachedSignature{ret: ret, params: params, name: name}
	}
	return ret, params, name
}

func (e *ssaEmitter) computeSignature(function *ssa.Function) (*CType, []*Local, string) {
	name := e.cFunctionNameFor(function)
	description := e.modelFunction(function.GetName())
	goABI := e.artifact != nil && e.artifact.Language != nil && e.artifact.Language.Language == core.LanguageGo
	if description == nil || !e.model.HasDWARF || goABI {
		// Without DWARF the model has no signature. Preserve the SSA calling
		// convention so calls and parameters keep their values.
		if function.GetName() == "main" {
			return &CType{Kind: TypeInt, Bits: 32, Size: 4}, nil, name
		}
		return e.ssaReturnType(function), e.ssaParams(function), name
	}
	ret := description.Return
	params := description.Params
	if len(params) == 0 && function.GetName() != "main" {
		if ssaP := e.ssaParams(function); len(ssaP) > 0 {
			params = ssaP
		}
	}
	if ret == nil {
		ret = &CType{Kind: TypeVoid}
	}
	return ret, params, name
}

func (e *ssaEmitter) ssaParams(function *ssa.Function) []*Local {
	type keptParam struct {
		local *Local
		value ssa.Value
	}
	kept := make([]keptParam, 0, len(function.Params))
	for _, id := range function.Params {
		value, ok := function.GetValueById(id)
		if !ok || value == nil {
			continue
		}
		if value.GetName() == "frame" || value.GetName() == "entry_rsp" {
			continue
		}
		typ := e.cType(value.GetType())
		if recovered := e.recoveredType(value.GetId()); recovered != nil {
			typ = recovered
		} else if e.paramViews[id] {
			typ = integerViewType()
		} else if e.isPointerUsed32(function, value.GetId()) && typ != nil && (typ.Kind == TypeUInt || typ.Kind == TypeInt) {
			typ = e.p.pointerType()
		}
		kept = append(kept, keptParam{
			local: &Local{Name: fmt.Sprintf("p%d", len(kept)), Type: typ},
			value: value,
		})
	}
	// The LowIR materialises the full integer argument register file even
	// when the function never reads the tail. Those parameters are invisible
	// to the body and only make the prototype look like a six-argument
	// function. Keep every parameter that has a user, plus any gap before a
	// used one; do not shift later argument registers. A parameter with a
	// concrete type stays even when the SSA value has no direct user: at -O0
	// the body reads its stack slot, and only the unknown (any) tail is
	// padding.
	if !strings.Contains(function.GetVerboseName(), "boundary: plt") && !functionIsVariadic(function) {
		effectDemand := e.functionEffectDemand(function)
		used := make([]int, len(kept))
		for index := range kept {
			if !e.parameterIsUnused(function, kept[index].value, effectDemand) {
				used[index] = 1
			}
		}
		trimLen := trimTrailingUnusedParams(used)
		if e.isEntryMainFunction(function) {
			minEntryParams := 2
			if len(kept) < minEntryParams {
				minEntryParams = len(kept)
			}
			if trimLen < minEntryParams {
				trimLen = minEntryParams
			}
		}
		kept = kept[:trimLen]
		if len(kept) > 0 && e.noRegisterInputs(function) {
			return nil
		}
	}
	params := make([]*Local, 0, len(kept))
	for _, param := range kept {
		param.local.Name = fmt.Sprintf("p%d", len(params))
		params = append(params, param.local)
	}
	return params
}

func (e *ssaEmitter) functionEffectDemand(function *ssa.Function) map[int64]uint64 {
	if e.machine == nil || function == nil {
		return nil
	}
	effects := e.machine.Effects[function]
	if len(effects) == 0 {
		return nil
	}
	demand := make(map[int64]uint64, len(effects)*2)
	for _, effect := range effects {
		if effect.Address != nil {
			demand[effect.Address.GetId()] = ^uint64(0)
		}
		if effect.Value != nil {
			if effect.Width > 0 && effect.Width < 64 {
				demand[effect.Value.GetId()] |= (uint64(1) << effect.Width) - 1
			} else {
				demand[effect.Value.GetId()] = ^uint64(0)
			}
		}
	}
	return demand
}

// A register-clearing idiom can leave two unused reads of its low half.
// Drop the register file only if all inputs are untyped and every read
// ends at a dead cast. Memory effects are not necessarily SSA users.
func (e *ssaEmitter) noRegisterInputs(fn *ssa.Function) bool {
	if e.model.HasDWARF || len(e.functions) != 1 || len(fn.GetUsers()) != 0 {
		return false
	}
	ids := make(map[int64]bool)
	for _, id := range fn.Params {
		v, ok := fn.GetValueById(id)
		if !ok || v == nil {
			return false
		}
		if v.GetName() == "frame" || v.GetName() == "entry_rsp" {
			continue
		}
		if t := v.GetType(); t != nil && t.GetTypeKind() != ssa.AnyTypeKind {
			return false
		}
		ids[id] = true
		for _, user := range v.GetUsers() {
			cast, ok := user.(*ssa.TypeCast)
			if !ok || len(cast.GetUsers()) != 0 {
				return false
			}
			ids[cast.GetId()] = true
		}
	}
	for _, fx := range e.machine.Effects[fn] {
		if fx.Address != nil && ids[fx.Address.GetId()] || fx.Value != nil && ids[fx.Value.GetId()] {
			return false
		}
	}
	return true
}

// parameterIsUnused reports whether the parameter is an argument-register
// placeholder. A user only counts when at least one entry bit propagates to a
// live instruction or machine memory effect; masked subregister overwrites such
// as `(r8 & ~0xff) | 1` followed only by 8-bit uses contribute zero bits of r8.
func (e *ssaEmitter) parameterIsUnused(function *ssa.Function, value ssa.Value, effectDemand map[int64]uint64) bool {
	if value == nil {
		return true
	}
	return !e.valueHasLiveBits(function, value, ^uint64(0), effectDemand, map[int64]uint64{}, 0)
}

func (e *ssaEmitter) valueHasLiveBits(function *ssa.Function, value ssa.Value, contribMask uint64, effectDemand map[int64]uint64, seen map[int64]uint64, depth int) bool {
	if value == nil || contribMask == 0 || depth > 64 {
		return depth > 64
	}
	id := value.GetId()
	if (contribMask &^ seen[id]) == 0 {
		return false
	}
	seen[id] |= contribMask
	if (contribMask & effectDemand[id]) != 0 {
		return true
	}
	for _, user := range value.GetUsers() {
		if phi, ok := user.(*ssa.Phi); ok {
			if e.valueHasLiveBits(function, phi, contribMask, effectDemand, seen, depth+1) {
				return true
			}
			continue
		}
		if cast, ok := user.(*ssa.TypeCast); ok {
			nextMask := contribMask
			if typ := e.cType(cast.GetType()); typ != nil && (typ.Kind == TypeInt || typ.Kind == TypeUInt || typ.Kind == TypeBool || typ.Kind == TypeChar) && typ.Bits > 0 && typ.Bits < 64 {
				nextMask &= (uint64(1) << typ.Bits) - 1
			}
			if e.valueHasLiveBits(function, cast, nextMask, effectDemand, seen, depth+1) {
				return true
			}
			continue
		}
		if bo, ok := user.(*ssa.BinOp); ok {
			otherID := bo.Y
			if bo.Y == id && bo.X != id {
				otherID = bo.X
			}
			var otherConst int64
			var hasConst bool
			if bo.X != bo.Y && function != nil {
				if ov, okV := function.GetValueById(otherID); okV && ov != nil {
					if c, okC := ssa.ToConstInst(ov); okC {
						otherConst, hasConst = constInt(c)
					}
				}
			}
			var nextMask uint64
			switch bo.Op {
			case ssa.OpAnd:
				nextMask = contribMask
				if hasConst {
					nextMask &= uint64(otherConst)
				}
			case ssa.OpAndNot:
				nextMask = contribMask
				if bo.X == id && hasConst {
					nextMask &^= uint64(otherConst)
				} else if bo.Y == id && hasConst {
					nextMask &= uint64(otherConst)
				}
			case ssa.OpOr:
				nextMask = contribMask
				if hasConst {
					nextMask &^= uint64(otherConst)
				}
			case ssa.OpXor:
				nextMask = contribMask
			case ssa.OpAdd, ssa.OpSub:
				lowBit := contribMask & -contribMask
				nextMask = ^(lowBit - 1)
			case ssa.OpShl:
				if bo.X == id && hasConst && otherConst >= 0 && otherConst < 64 {
					nextMask = contribMask << uint(otherConst)
				} else {
					return true
				}
			case ssa.OpShr:
				if bo.X == id && hasConst && otherConst >= 0 && otherConst < 64 {
					nextMask = contribMask >> uint(otherConst)
					if contribMask&(uint64(1)<<63) != 0 {
						nextMask |= ^(^uint64(0) >> uint(otherConst))
					}
				} else {
					return true
				}
			default:
				return true
			}
			if e.valueHasLiveBits(function, bo, nextMask, effectDemand, seen, depth+1) {
				return true
			}
			continue
		}
		if un, ok := user.(*ssa.UnOp); ok {
			if un.Op == ssa.OpSub {
				lowBit := contribMask & -contribMask
				if e.valueHasLiveBits(function, un, ^(lowBit - 1), effectDemand, seen, depth+1) {
					return true
				}
				continue
			}
			return true
		}
		return true
	}
	return false
}

// trimTrailingUnusedParams returns the length of the prefix that ends at the
// last used parameter. Interior unused parameters stay in place because they
// still occupy their argument register.
func trimTrailingUnusedParams(users []int) int {
	count := len(users)
	for count > 0 && users[count-1] == 0 {
		count--
	}
	return count
}

func functionIsVariadic(function *ssa.Function) bool {
	if function == nil {
		return false
	}
	if typ, ok := function.GetType().(*ssa.FunctionType); ok && typ != nil {
		return typ.IsVariadic
	}
	return false
}

func (e *ssaEmitter) ssaReturnType(function *ssa.Function) *CType {
	for idx, blockID := range function.Blocks {
		if idx&255 == 0 && e.ctx != nil && e.ctx.Err() != nil {
			break
		}
		block, ok := function.GetBasicBlockByID(blockID)
		if !ok || block == nil || len(block.Insts) == 0 {
			continue
		}
		// Return is always a block terminator (last instruction in the block).
		lastID := block.Insts[len(block.Insts)-1]
		instruction, ok := function.GetInstructionById(lastID)
		if !ok || instruction == nil {
			continue
		}
		ret, ok := instruction.(*ssa.Return)
		if !ok || len(ret.Results) == 0 {
			continue
		}
		if value, ok := function.GetValueById(ret.Results[0]); ok && value != nil {
			return e.cType(value.GetType())
		}
	}
	return cTypeVoid
}

func (e *ssaEmitter) paramDecls(params []*Local) string {
	if len(params) == 0 {
		return "void"
	}
	parts := make([]string, 0, len(params))
	for index, param := range params {
		name := param.Name
		if !validIdentifier(name) {
			name = "p" + strconv.Itoa(index)
		}
		parts = append(parts, Declare(param.Type, name))
	}
	return strings.Join(parts, ", ")
}

func (e *ssaEmitter) modelFunction(name string) *Function {
	if function := e.model.Functions[name]; function != nil {
		return function
	}
	for candidate := name; strings.HasPrefix(candidate, "_"); {
		candidate = candidate[1:]
		if function := e.model.Functions[candidate]; function != nil {
			return function
		}
	}
	return nil
}

func (e *ssaEmitter) initTypedExterns(used map[string]bool) {
	if e.typedExterns != nil {
		return
	}
	if used == nil {
		used = e.usedExternNames()
	}
	e.typedExterns = make(map[string]*Function)
	e.declaredExterns = make(map[string]bool)
	if used["dcgettext"] && !e.selected["dcgettext"] && e.modelExtern("dcgettext") == nil {
		text := e.bytePointerType()
		e.typedExterns["dcgettext"] = &Function{Name: "dcgettext", Extern: true, Return: text, Params: []*Local{{Type: text}, {Type: text}, {Type: signedType(4)}}}
	}
	savedOut := e.out
	e.out = bytes.Buffer{}
	e.declareDescriptorCalls(used)
	e.out = savedOut
}

func (e *ssaEmitter) modelExtern(name string) *Function {
	if function := e.model.Externs[name]; function != nil {
		return function
	}
	for candidate := name; strings.HasPrefix(candidate, "_"); {
		candidate = candidate[1:]
		if function := e.model.Externs[candidate]; function != nil {
			return function
		}
	}
	return e.typedExterns[name]
}

// emittedName maps a symbol name to the identifier the generated C uses. Only
// PE and COFF prefix a C symbol with an underscore; an ELF name such as _Znwm
// or _start is the real symbol, so stripping the prefix would call a different
// function and break demangling.
func (e *ssaEmitter) emittedName(name string) string {
	display := name
	if e.artifact != nil && e.artifact.Target.Bits != 64 && (e.artifact.Format == core.FormatPE || e.artifact.Format == core.FormatCOFF) {
		display = debugName(name)
	}
	if !validIdentifier(display) {
		// A PE import may be an MSVC decorated name such as
		// ?SetPrintStackTrace@base@v8@@YAXP6AXXZ@Z. It is not a C identifier;
		// the import comment keeps the original spelling.
		display = sanitize(display)
	}
	return display
}

// assignCNames gives every selected function one stable C spelling. The
// mangled name is demangled once, so a C++ method reads as its source name
// instead of reify__ZN...; a collision gets a short name hash.
func (e *ssaEmitter) assignCNames() {
	e.cNames = make(map[string]string, len(e.functions))
	e.cNamesByFn = make(map[int64]string, len(e.functions))
	used := make(map[string]bool, len(e.functions))
	for _, function := range e.functions {
		if function == nil {
			continue
		}
		name := function.GetName()
		cname := cFunctionName(name)
		if used[cname] {
			hash := fnv.New32a()
			_, _ = hash.Write([]byte(name))
			cname = fmt.Sprintf("%s_%08x", cname, hash.Sum32())
		}
		for used[cname] {
			cname += "_"
		}
		used[cname] = true
		e.cNamesByFn[function.GetId()] = cname
		if e.cNames[name] == "" {
			e.cNames[name] = cname
		}
	}
	e.funcByAddr = make(map[uint64]string, len(e.functions))
	e.funcValByAddr = make(map[uint64]*ssa.Function, len(e.functions))
	if e.machine != nil {
		for _, fn := range e.machine.Functions {
			if fn.Address == 0 {
				continue
			}
			if cname, ok := e.cNames[fn.Name]; ok {
				e.funcByAddr[fn.Address] = cname
				if ssaFn := e.functionByName[fn.Name]; ssaFn != nil {
					e.funcValByAddr[fn.Address] = ssaFn
					if e.p.arch == core.ArchARM && fn.Address&1 == 0 {
						e.funcValByAddr[fn.Address|1] = ssaFn
					}
				}
				if e.p.arch == core.ArchARM && fn.Address&1 == 0 {
					e.funcByAddr[fn.Address|1] = cname
				}
			}
		}
		if e.p.arch == core.ArchPPC64 && e.artifact != nil && e.artifact.Target.ByteOrder == core.LittleEndian && e.artifact.Reader != nil {
			for _, fn := range e.machine.Functions {
				if fn.Address == 0 || e.funcByAddr[fn.Address+8] != "" {
					continue
				}
				cname, ok := e.cNames[fn.Name]
				if !ok {
					continue
				}
				reg, err := e.artifact.RegionAt(fn.Address, 8)
				if err != nil {
					continue
				}
				raw, err := e.artifact.Reader.Bytes(reg.Offset, 8)
				if err != nil || len(raw) < 8 {
					continue
				}
				w0 := binary.LittleEndian.Uint32(raw[0:4])
				w1 := binary.LittleEndian.Uint32(raw[4:8])
				if w0&0xffff0000 == 0x3c4c0000 && w1&0xffff0000 == 0x38420000 {
					e.funcByAddr[fn.Address+8] = cname
					if ssaFn := e.functionByName[fn.Name]; ssaFn != nil {
						e.funcValByAddr[fn.Address+8] = ssaFn
					}
				}
			}
		}
	}
}

// cFunctionName spells a function as a C identifier. It demangles when the
// name is an Itanium encoding, then sanitizes punctuation that C rejects.
func cFunctionName(name string) string {
	display := name
	demangled := false
	if decoded := cpp.Demangle(name); decoded != "" && decoded != name {
		// Demangling spells scope separators as ::, and sanitize turns each
		// colon into an underscore. Collapsing the run keeps the identifier
		// out of the double-underscore namespace C reserves.
		display = strings.ReplaceAll(decoded, "::", "_")
		demangled = true
	}
	result := "reify_" + sanitize(display)
	if demangled {
		for strings.Contains(result, "__") {
			result = strings.ReplaceAll(result, "__", "_")
		}
	}
	return result
}

// cFunctionName returns the name the emitter assigned to a selected function.
// A function outside the selection falls back to the same spelling rule, so a
// call and its declaration cannot disagree.
func (e *ssaEmitter) cFunctionName(name string) string {
	if cname := e.cNames[name]; cname != "" {
		return cname
	}
	return cFunctionName(name)
}

func (e *ssaEmitter) cFunctionNameFor(function *ssa.Function) string {
	if function != nil {
		if cname := e.cNamesByFn[function.GetId()]; cname != "" {
			return cname
		}
		return e.cFunctionName(function.GetName())
	}
	return ""
}

// collectCallSignatures records the argument count and types of every call to
// a callee whose body the renderer does not select. The call site is the only
// evidence left for that prototype; without it a helper is declared as an
// empty uint64_t f(), which hides the values the caller passes.
func (e *ssaEmitter) collectCallSignatures() {
	e.callParams = make(map[string][]*Local)
	e.program.Funcs.ForEach(func(_ string, function *ssa.Function) bool {
		if function == nil || function.IsExtern() {
			return true
		}
		for _, blockID := range function.Blocks {
			block, ok := function.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, id := range block.Insts {
				value, ok := function.GetValueById(id)
				if !ok || value == nil {
					continue
				}
				call, ok := ssa.ToCall(value)
				if !ok || call == nil {
					continue
				}
				callee, ok := call.GetValueById(call.Method)
				if !ok || callee == nil {
					continue
				}
				name := callee.GetName()
				if name == "" || isInternalReifyHelper(name) {
					continue
				}
				if rt := e.cType(call.GetType()); rt != nil && rt.Kind == TypeFloat {
					if e.callReturns == nil {
						e.callReturns = make(map[string]*CType)
					}
					e.callReturns[name] = rt
					emitted := e.emittedName(name)
					if !validIdentifier(emitted) {
						emitted = sanitize(emitted)
					}
					if emitted != "" && emitted != name {
						e.callReturns[emitted] = rt
					}
				}
				if strings.Contains(call.GetVerboseName(), "variadic") || e.selected[name] || e.knownExtern(name) {
					continue
				}
				definition, _ := symbol.Lookup(name)
				params := make([]*Local, 0, len(call.Args))
				for index, argID := range call.Args {
					arg, ok := call.GetValueById(argID)
					if !ok || arg == nil {
						continue
					}
					typ := e.cType(arg.GetType())
					if e.paramViews[argID] {
						typ = integerViewType()
					}
					// A shared register can look like an address at another
					// use. Preserve the declared width of this argument.
					if index < len(definition.Params) {
						param := definition.Params[index].Type
						switch param.Kind {
						case symbol.Int:
							typ = signedType(int64(param.Bits / 8))
						case symbol.UInt:
							typ = unsignedType(int64(param.Bits / 8))
						}
					}
					if typ == nil {
						typ = unsignedType(8)
					}
					if typ.Kind == TypeArray {
						typ = &CType{Kind: TypePointer, Elem: typ.Elem, Size: e.p.pointerSize}
					}
					params = append(params, &Local{Name: fmt.Sprintf("p%d", len(params)), Type: typ})
				}
				if existing, ok := e.callParams[name]; ok {
					e.callParams[name] = mergeCallParams(existing, params)
				} else {
					e.callParams[name] = params
				}
				if rt := e.cType(call.GetType()); rt != nil && rt.Kind == TypeFloat {
					if e.callReturns == nil {
						e.callReturns = make(map[string]*CType)
					}
					e.callReturns[name] = rt
				}
			}
		}
		return true
	})
}

// collectFunctionCallReturns records float return types observed on calls in
// the selected functions. Some synthetic wrapper functions are not reachable
// through program.Funcs, so the body emitter still needs this table for the
// readable float-bit pass and for prototypes emitted after the body.
func (e *ssaEmitter) collectFunctionCallReturns() {
	for _, function := range e.functions {
		if function == nil {
			continue
		}
		for _, blockID := range function.Blocks {
			block, ok := function.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, id := range block.Insts {
				value, ok := function.GetValueById(id)
				if !ok || value == nil {
					continue
				}
				call, ok := ssa.ToCall(value)
				if !ok || call == nil {
					continue
				}
				callee, ok := call.GetValueById(call.Method)
				if !ok || callee == nil {
					continue
				}
				name := callee.GetName()
				if name == "" {
					continue
				}
				if rt := e.cType(call.GetType()); rt != nil && rt.Kind == TypeFloat {
					if e.callReturns == nil {
						e.callReturns = make(map[string]*CType)
					}
					e.callReturns[name] = rt
					emitted := e.emittedName(name)
					if !validIdentifier(emitted) {
						emitted = sanitize(emitted)
					}
					if emitted != "" && emitted != name {
						e.callReturns[emitted] = rt
					}
				}
			}
		}
	}
}

// mergeCallParams joins two observations of one callee prototype. A differing
// type at a position becomes an integer placeholder; the call site still casts
// its argument, so the declaration stays valid C.
func mergeCallParams(left, right []*Local) []*Local {
	count := len(left)
	if len(right) > count {
		count = len(right)
	}
	result := make([]*Local, count)
	for index := 0; index < count; index++ {
		switch {
		case index >= len(left):
			result[index] = right[index]
		case index >= len(right):
			result[index] = left[index]
		case CTypeName(left[index].Type) == CTypeName(right[index].Type):
			result[index] = left[index]
		default:
			result[index] = &Local{Name: fmt.Sprintf("p%d", index), Type: unsignedType(8)}
		}
	}
	return result
}

func (e *ssaEmitter) isWordExtern(name string) bool {
	if e == nil {
		return false
	}
	if e.wordExternSet != nil {
		return e.wordExternSet[name]
	}
	for _, candidate := range e.wordExterns {
		if candidate == name {
			return true
		}
	}
	return false
}

func (e *ssaEmitter) externPrototypes() {
	if e.declaredExterns == nil {
		e.declaredExterns = make(map[string]bool)
	}
	if e.externDecls == nil {
		e.externDecls = make(map[string]string)
	}
	seen := e.declaredExterns
	decls := e.externDecls
	defer func() { e.externDecls = decls }()
	var unknown []string
	emitTypedExtern := func(emitName string, rawName string) bool {
		if isCppRuntimeNoopShim(rawName) || isCppRuntimeNoopShim(emitName) {
			return false
		}
		base := debugName(rawName)
		var def funcdefs.Definition
		found := false
		if d, ok := symbol.Lookup(rawName); ok {
			def, found = d, true
		} else if d, ok := symbol.Lookup(base); ok {
			def, found = d, true
		} else if d, ok := symbol.Lookup(emitName); ok {
			def, found = d, true
		}
		if !found || def.Variadic || len(def.Params) == 0 {
			return false
		}
		fn := csourceFuncFromDef(def, e.p)
		if obs := e.callParams[emitName]; len(obs) > len(fn.Params) {
			return false
		}
		if obs := e.callParams[rawName]; len(obs) > len(fn.Params) {
			return false
		}
		ret := CTypeName(fn.Return)
		paramDecl := e.paramDecls(fn.Params)
		if paramDecl == "" {
			paramDecl = "void"
		}
		fmt.Fprintf(&e.out, "%s %s(%s);\n", ret, emitName, paramDecl)
		decls[emitName] = ret + "|" + paramDecl
		return true
	}
	addUnknown := func(name string) {
		seen[name] = true
		unknown = append(unknown, name)
	}
	for _, name := range e.importedSlotNames() {
		if name == "" || seen[name] || headerExterns[name] || headerExterns[debugName(name)] || isInternalReifyHelper(name) {
			continue
		}
		seen[name] = true
		if emitTypedExtern(name, name) {
			continue
		}
		if !isCppRuntimeNoopShim(name) {
			if params, ok := e.callParams[name]; ok && len(params) > 0 {
				ret := "uint64_t"
				if isVoidExtern(debugName(name)) {
					ret = "void"
				} else if rt := e.callReturns[name]; rt != nil {
					ret = CTypeName(rt)
				}
				paramDecl := e.paramDecls(params)
				fmt.Fprintf(&e.out, "%s %s(%s);\n", ret, name, paramDecl)
				decls[name] = ret + "|" + paramDecl
				continue
			}
		}
		if isVoidExtern(debugName(name)) {
			fmt.Fprintf(&e.out, "void %s();\n", name)
			decls[name] = "void|"
			continue
		}
		if rt := e.callReturns[name]; rt != nil {
			ret := CTypeName(rt)
			fmt.Fprintf(&e.out, "%s %s();\n", ret, name)
			decls[name] = ret + "|"
			continue
		}
		seen[name] = false
		addUnknown(name)
		decls[name] = "uint64_t|"
	}
	functions := e.functions
	if len(functions) == 0 && e.program != nil {
		e.program.Funcs.ForEach(func(_ string, function *ssa.Function) bool {
			functions = append(functions, function)
			return true
		})
	}
	for _, function := range functions {
		if function == nil {
			continue
		}
		for _, blockID := range function.Blocks {
			block, ok := function.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, id := range block.Insts {
				value, ok := function.GetValueById(id)
				if !ok || value == nil {
					continue
				}
				call, ok := ssa.ToCall(value)
				if !ok || call == nil {
					continue
				}
				callee, ok := call.GetValueById(call.Method)
				if !ok || callee == nil {
					continue
				}
				if _, isFn := callee.(*ssa.Function); !isFn {
					continue
				}
				if isInternalReifyHelper(callee.GetName()) {
					continue
				}
				if e.selected[callee.GetName()] && !e.knownExtern(callee.GetName()) {
					continue
				}
				name := e.emittedName(callee.GetName())
				if !validIdentifier(name) {
					name = sanitize(name)
				}
				if name == "" || seen[name] || headerExterns[name] || headerExterns[debugName(callee.GetName())] {
					continue
				}
				seen[name] = true
				if emitTypedExtern(name, callee.GetName()) {
					continue
				}
				if ct := e.cType(call.GetType()); ct != nil && ct.Kind == TypeFloat {
					ret := CTypeName(ct)
					fmt.Fprintf(&e.out, "%s %s();\n", ret, name)
					decls[name] = ret + "|"
					continue
				}
				seen[name] = false
				addUnknown(name)
				decls[name] = "uint64_t|"
			}
		}
	}
	e.wordExterns = append(e.wordExterns[:0], unknown...)
	writeExternDeclarations(&e.out, unknown)
}

func writeExternDeclarations(out interface{ WriteString(string) (int, error) }, names []string) {
	const prefix = "uint64_t "
	for len(names) > 0 {
		n := 1
		width := len(prefix) + len(names[0]) + len("();")
		for n < len(names) {
			width += len(", ") + len(names[n]) + len("()")
			if width > maxSourceLine {
				break
			}
			n++
		}
		out.WriteString(prefix)
		out.WriteString(strings.Join(names[:n], "(), "))
		out.WriteString("();\n")
		names = names[n:]
	}
}
func (e *ssaEmitter) isEntryMainFunction(function *ssa.Function) bool {
	if function == nil || e.entryMain == "" {
		return false
	}
	fnName := function.GetName()
	if fnName == "main" {
		return false
	}
	wantPrefixed := e.entryMain
	if !strings.HasPrefix(wantPrefixed, "reify_") {
		wantPrefixed = "reify_" + wantPrefixed
	}
	emitted := e.emittedName(fnName)
	return fnName == e.entryMain || emitted == e.entryMain || emitted == wantPrefixed
}

// cppRuntimeShimArity returns the fixed parameter count of an emitted C++
// runtime shim, or -1 when the shim keeps an empty unprototyped declarator.
func cppRuntimeShimArity(name string) int {
	switch name {
	case "_Znwm", "_Znwj", "_Znam", "_Znaj",
		"_ZdlPv", "_ZdaPv":
		return 1
	case "_ZdlPvm", "_ZdlPvj", "_ZdaPvm", "_ZdaPvj":
		return 2
	case "__cxa_pure_virtual":
		return 0
	}
	return -1
}

func isCppRuntimeNoopShim(name string) bool {
	switch name {
	case "_Znwm", "_Znwj", "_Znam", "_Znaj",
		"_ZdlPv", "_ZdlPvm", "_ZdlPvj",
		"_ZdaPv", "_ZdaPvm", "_ZdaPvj",
		"__cxa_pure_virtual", "__gmon_start__",
		"__cxa_finalize", "__cxa_atexit",
		"_ITM_registerTMCloneTable", "_ITM_deregisterTMCloneTable",
		"__libc_start_main",
		"ppc_bcctrl", "ppc_link_register", "ppc_bctr", "ppc_bcctr", "ppc_bclrl":
		return true
	}
	return false
}

func (e *ssaEmitter) emitCppRuntimeShims() {
	if e.noExterns || len(e.declaredExterns) == 0 {
		return
	}
	type cppShimSpec struct {
		name  string
		kind  string
		guard string
	}
	specs := []cppShimSpec{
		{"_Znwm", "alloc", ""}, {"_Znwj", "alloc", ""}, {"_Znam", "alloc", ""}, {"_Znaj", "alloc", ""},
		{"_ZdlPv", "free", ""}, {"_ZdlPvm", "free2", ""}, {"_ZdlPvj", "free2", ""},
		{"_ZdaPv", "free", ""}, {"_ZdaPvm", "free2", ""}, {"_ZdaPvj", "free2", ""},
		{"__cxa_pure_virtual", "abort", ""},
		{"__gmon_start__", "noop", ""},
		{"__cxa_finalize", "noop", "#ifdef _WIN32"},
		{"__cxa_atexit", "noop", "#ifdef _WIN32"},
		{"_ITM_registerTMCloneTable", "noop", ""}, {"_ITM_deregisterTMCloneTable", "noop", ""},
		{"__libc_start_main", "noop", "#ifndef __linux__"},
		{"ppc_bcctrl", "noop", ""}, {"ppc_link_register", "noop", ""}, {"ppc_bctr", "noop", ""},
		{"ppc_bcctr", "noop", ""}, {"ppc_bclrl", "noop", ""},
	}
	for _, spec := range specs {
		if !e.declaredExterns[spec.name] {
			continue
		}
		decl := e.externDecls[spec.name]
		parts := strings.SplitN(decl, "|", 2)
		ret := "uint64_t"
		params := ""
		if len(parts) == 2 {
			if parts[0] != "" {
				ret = parts[0]
			}
			params = parts[1]
		}
		if params == "" || params == "void" {
			switch spec.kind {
			case "alloc", "free":
				params = "uint64_t p0"
			case "free2":
				params = "uint64_t p0, uint64_t p1"
			case "noop":
				// Leave C declarator parameter list empty so unprototyped
				// weak no-op shims (e.g. __cxa_finalize) accept any call-site
				// argument count under gnu11.
				params = ""
			default:
				params = "void"
			}
		}
		if spec.guard != "" {
			e.out.WriteString(spec.guard)
			e.out.WriteByte('\n')
		}
		if spec.guard != "#ifdef _WIN32" {
			e.out.WriteString("#ifndef _WIN32\n__attribute__((weak))\n#endif\n")
		}
		fmt.Fprintf(&e.out, "%s %s(%s) {\n", ret, spec.name, params)
		switch spec.kind {
		case "alloc":
			fmt.Fprintf(&e.out, "    return (uint64_t)(uintptr_t)malloc((size_t)(p0));\n")
		case "free", "free2":
			if params != "void" {
				e.out.WriteString("    free((void *)(uintptr_t)(p0));\n")
			}
			if spec.kind == "free2" && strings.Contains(params, "p1") {
				e.out.WriteString("    (void)p1;\n")
			}
			if ret != "void" {
				e.out.WriteString("    return 0;\n")
			}
		case "abort":
			e.out.WriteString("    abort();\n")
			if ret != "void" {
				e.out.WriteString("    return 0;\n")
			}
		case "noop":
			if ret != "void" {
				e.out.WriteString("    return 0;\n")
			}
		}
		e.out.WriteString("}\n")
		if spec.guard != "" {
			e.out.WriteString("#endif\n")
		}
	}
	// In self-contained mode, provide weak fallback stubs for unbundled internal
	// sub_0x... callees (e.g., deep static libc helpers beyond the bundle depth
	// or function cap) so the emitted translation unit compiles and links cleanly.
	if e.entryMain != "" {
		unbundled := make([]string, 0)
		for name := range e.declaredExterns {
			if strings.HasPrefix(name, "sub_0x") || strings.HasPrefix(name, "reify_sub_0x") {
				unbundled = append(unbundled, name)
			}
		}
		sort.Strings(unbundled)
		for _, name := range unbundled {
			decl := e.externDecls[name]
			parts := strings.SplitN(decl, "|", 2)
			ret := "uint64_t"
			params := ""
			if len(parts) == 2 {
				if parts[0] != "" {
					ret = parts[0]
				}
				params = parts[1]
			}
			e.out.WriteString("#ifndef _WIN32\n__attribute__((weak))\n#endif\n")
			fmt.Fprintf(&e.out, "%s %s(%s) {\n", ret, name, params)
			if ret != "void" {
				e.out.WriteString("    return 0;\n")
			}
			e.out.WriteString("}\n")
		}
	}
}

func isInternalReifyHelper(name string) bool {
	return strings.HasPrefix(name, "__reify_fp_") ||
		strings.HasPrefix(name, "__reify_v128_") ||
		strings.HasPrefix(name, "__reify_syscall_") ||
		strings.HasPrefix(name, "__reify_eh_") ||
		strings.HasPrefix(name, "__reify_intrinsic_") ||
		name == "__reify_alloca" ||
		name == "__reify_select" ||
		name == "__reify_external_branch" ||
		name == "__reify_unresolved_branch" ||
		isSetjmpName(name) ||
		isLongjmpName(name) ||
		isCppEHRuntimeName(name) ||
		strings.HasPrefix(name, "x86.div.") ||
		strings.HasPrefix(name, "x86.idiv.")
}

func (e *ssaEmitter) useMathHelper(name string) {
	if e.usedMathHelpers == nil {
		e.usedMathHelpers = make(map[string]bool)
	}
	e.usedMathHelpers[name] = true
}

func (e *ssaEmitter) emitMathHeader() {
	if e.noExterns || (len(e.usedMathHelpers) == 0 && len(e.usedRelocSymbols) == 0) {
		return
	}
	helpers := []struct {
		name string
		code string
	}{
		{"__reify_sdiv64", `static inline int64_t __reify_sdiv64(int64_t a, int64_t b) {
    if (b == 0) return 0;
    if (a == INT64_MIN && b == -1) return INT64_MIN;
    return a / b;
}
`},
		{"__reify_srem64", `static inline int64_t __reify_srem64(int64_t a, int64_t b) {
    if (b == 0) return 0;
    if (a == INT64_MIN && b == -1) return 0;
    return a % b;
}
`},
		{"__reify_sdiv32", `static inline int32_t __reify_sdiv32(int32_t a, int32_t b) {
    if (b == 0) return 0;
    if (a == INT32_MIN && b == -1) return INT32_MIN;
    return a / b;
}
`},
		{"__reify_srem32", `static inline int32_t __reify_srem32(int32_t a, int32_t b) {
    if (b == 0) return 0;
    if (a == INT32_MIN && b == -1) return 0;
    return a % b;
}
`},
		{"__reify_sdiv16", `static inline int16_t __reify_sdiv16(int16_t a, int16_t b) {
    if (b == 0) return 0;
    if (a == INT16_MIN && b == -1) return INT16_MIN;
    return (int16_t)(a / b);
}
`},
		{"__reify_srem16", `static inline int16_t __reify_srem16(int16_t a, int16_t b) {
    if (b == 0) return 0;
    if (a == INT16_MIN && b == -1) return 0;
    return (int16_t)(a % b);
}
`},
		{"__reify_sdiv8", `static inline int8_t __reify_sdiv8(int8_t a, int8_t b) {
    if (b == 0) return 0;
    if (a == INT8_MIN && b == -1) return INT8_MIN;
    return (int8_t)(a / b);
}
`},
		{"__reify_srem8", `static inline int8_t __reify_srem8(int8_t a, int8_t b) {
    if (b == 0) return 0;
    if (a == INT8_MIN && b == -1) return 0;
    return (int8_t)(a % b);
}
`},
		{"__reify_udiv64", `static inline uint64_t __reify_udiv64(uint64_t a, uint64_t b) { return b == 0 ? 0 : (a / b); }
`},
		{"__reify_urem64", `static inline uint64_t __reify_urem64(uint64_t a, uint64_t b) { return b == 0 ? 0 : (a % b); }
`},
		{"__reify_udiv32", `static inline uint32_t __reify_udiv32(uint32_t a, uint32_t b) { return b == 0 ? 0 : (a / b); }
`},
		{"__reify_urem32", `static inline uint32_t __reify_urem32(uint32_t a, uint32_t b) { return b == 0 ? 0 : (a % b); }
`},
		{"__reify_udiv16", `static inline uint16_t __reify_udiv16(uint16_t a, uint16_t b) { return b == 0 ? 0 : (uint16_t)(a / b); }
`},
		{"__reify_urem16", `static inline uint16_t __reify_urem16(uint16_t a, uint16_t b) { return b == 0 ? 0 : (uint16_t)(a % b); }
`},
		{"__reify_udiv8", `static inline uint8_t __reify_udiv8(uint8_t a, uint8_t b) { return b == 0 ? 0 : (uint8_t)(a / b); }
`},
		{"__reify_urem8", `static inline uint8_t __reify_urem8(uint8_t a, uint8_t b) { return b == 0 ? 0 : (uint8_t)(a % b); }
`},
		{"__reify_arm_shl32", `static inline uint32_t __reify_arm_shl32(uint32_t x, uint32_t s) { s &= 255U; return s >= 32U ? 0U : (x << s); }
`},
		{"__reify_arm_lshr32", `static inline uint32_t __reify_arm_lshr32(uint32_t x, uint32_t s) { s &= 255U; return s >= 32U ? 0U : (x >> s); }
`},
		{"__reify_arm_ashr32", `static inline int32_t __reify_arm_ashr32(int32_t x, uint32_t s) { s &= 255U; return s >= 32U ? (x < 0 ? -1 : 0) : (x >> s); }
`},
		{"__reify_fp_sqrt64", `static inline double __reify_fp_sqrt64(double x) {
    if (x <= 0.0 || x != x) return x == 0.0 ? x : (x < 0.0 ? (0.0 / 0.0) : x);
    if (x > 1.7976931348623157e+308) return x;
    union { double d; uint64_t u; } v;
    v.d = x;
    v.u = (v.u >> 1) + (0x3ff0000000000000ULL >> 1);
    double r = v.d;
    r = 0.5 * (r + x / r);
    r = 0.5 * (r + x / r);
    r = 0.5 * (r + x / r);
    r = 0.5 * (r + x / r);
    r = 0.5 * (r + x / r);
    r = 0.5 * (r + x / r);
    return r;
}
`},
		{"__reify_fp_sqrt32", `static inline float __reify_fp_sqrt32(float x) {
    if (x <= 0.0f || x != x) return x == 0.0f ? x : (x < 0.0f ? (0.0f / 0.0f) : x);
    if (x > 3.4028234663852886e+38f) return x;
    union { float f; uint32_t u; } v;
    v.f = x;
    v.u = (v.u >> 1) + (0x3f800000U >> 1);
    float r = v.f;
    r = 0.5f * (r + x / r);
    r = 0.5f * (r + x / r);
    r = 0.5f * (r + x / r);
    r = 0.5f * (r + x / r);
    r = 0.5f * (r + x / r);
    return r;
}
`},
		{"__reify_intrinsic_barrier", `static inline void __reify_intrinsic_barrier(void) { __asm__ volatile("" ::: "memory"); }
`},
		{"__reify_trap_de", `#include <signal.h>
static inline void __reify_trap_de(void) {
    raise(SIGFPE);
    __builtin_trap();
}
`},
		{"__reify_x86_udiv64_q", `static inline uint64_t __reify_x86_udiv64_q(uint64_t hi, uint64_t lo, uint64_t d) {
    if (d == 0 || hi >= d) __reify_trap_de();
#ifdef __SIZEOF_INT128__
    return (uint64_t)((((unsigned __int128)hi << 64) | (unsigned __int128)lo) / (unsigned __int128)d);
#else
    uint64_t r = hi % d, q = 0;
    for (int i = 63; i >= 0; i--) {
        int carry = (r >> 63) != 0;
        r = (r << 1) | ((lo >> i) & 1ULL);
        if (carry || r >= d) { r -= d; q |= (1ULL << i); }
    }
    return q;
#endif
}
`},
		{"__reify_x86_udiv64_r", `static inline uint64_t __reify_x86_udiv64_r(uint64_t hi, uint64_t lo, uint64_t d) {
    if (d == 0 || hi >= d) __reify_trap_de();
#ifdef __SIZEOF_INT128__
    return (uint64_t)((((unsigned __int128)hi << 64) | (unsigned __int128)lo) % (unsigned __int128)d);
#else
    uint64_t r = hi % d;
    for (int i = 63; i >= 0; i--) {
        int carry = (r >> 63) != 0;
        r = (r << 1) | ((lo >> i) & 1ULL);
        if (carry || r >= d) { r -= d; }
    }
    return r;
#endif
}
`},
		{"__reify_x86_sdiv64_q", `static inline int64_t __reify_x86_sdiv64_q(uint64_t hi, uint64_t lo, uint64_t d) {
    int64_t sd = (int64_t)d;
    if (sd == 0) __reify_trap_de();
#ifdef __SIZEOF_INT128__
    __int128 num = ((__int128)(int64_t)hi << 64) | (__int128)(uint64_t)lo;
    __int128 min128 = -((__int128)1 << 126) - ((__int128)1 << 126);
    if (num == min128 && sd == -1) __reify_trap_de();
    __int128 q = num / (__int128)sd;
    if (q < (__int128)INT64_MIN || q > (__int128)INT64_MAX) __reify_trap_de();
    return (int64_t)q;
#else
    if (((int64_t)hi != 0 && (int64_t)hi != -1) || ((int64_t)lo == INT64_MIN && sd == -1)) __reify_trap_de();
    return (int64_t)lo / sd;
#endif
}
`},
		{"__reify_x86_sdiv64_r", `static inline int64_t __reify_x86_sdiv64_r(uint64_t hi, uint64_t lo, uint64_t d) {
    int64_t sd = (int64_t)d;
    if (sd == 0) __reify_trap_de();
#ifdef __SIZEOF_INT128__
    __int128 num = ((__int128)(int64_t)hi << 64) | (__int128)(uint64_t)lo;
    __int128 min128 = -((__int128)1 << 126) - ((__int128)1 << 126);
    if (num == min128 && sd == -1) __reify_trap_de();
    __int128 q = num / (__int128)sd;
    if (q < (__int128)INT64_MIN || q > (__int128)INT64_MAX) __reify_trap_de();
    return (int64_t)(num % (__int128)sd);
#else
    if (((int64_t)hi != 0 && (int64_t)hi != -1) || ((int64_t)lo == INT64_MIN && sd == -1)) __reify_trap_de();
    return (int64_t)lo % sd;
#endif
}
`},
		{"__reify_x86_udiv32_q", `static inline uint32_t __reify_x86_udiv32_q(uint32_t hi, uint32_t lo, uint32_t d) {
    if (d == 0 || hi >= d) __reify_trap_de();
    return (uint32_t)((((uint64_t)hi << 32) | (uint64_t)lo) / (uint64_t)d);
}
`},
		{"__reify_x86_udiv32_r", `static inline uint32_t __reify_x86_udiv32_r(uint32_t hi, uint32_t lo, uint32_t d) {
    if (d == 0 || hi >= d) __reify_trap_de();
    return (uint32_t)((((uint64_t)hi << 32) | (uint64_t)lo) % (uint64_t)d);
}
`},
		{"__reify_x86_sdiv32_q", `static inline int32_t __reify_x86_sdiv32_q(uint32_t hi, uint32_t lo, uint32_t d) {
    int32_t sd = (int32_t)d;
    if (sd == 0) __reify_trap_de();
    int64_t num = ((int64_t)(int32_t)hi << 32) | (int64_t)(uint64_t)lo;
    if (num == INT64_MIN && sd == -1) __reify_trap_de();
    int64_t q = num / (int64_t)sd;
    if (q < (int64_t)INT32_MIN || q > (int64_t)INT32_MAX) __reify_trap_de();
    return (int32_t)q;
}
`},
		{"__reify_x86_sdiv32_r", `static inline int32_t __reify_x86_sdiv32_r(uint32_t hi, uint32_t lo, uint32_t d) {
    int32_t sd = (int32_t)d;
    if (sd == 0) __reify_trap_de();
    int64_t num = ((int64_t)(int32_t)hi << 32) | (int64_t)(uint64_t)lo;
    if (num == INT64_MIN && sd == -1) __reify_trap_de();
    int64_t q = num / (int64_t)sd;
    if (q < (int64_t)INT32_MIN || q > (int64_t)INT32_MAX) __reify_trap_de();
    return (int32_t)(num % (int64_t)sd);
}
`},
		{"__reify_x86_udiv16_q", `static inline uint16_t __reify_x86_udiv16_q(uint16_t hi, uint16_t lo, uint16_t d) {
    if (d == 0 || hi >= d) __reify_trap_de();
    return (uint16_t)((((uint32_t)hi << 16) | (uint32_t)lo) / (uint32_t)d);
}
`},
		{"__reify_x86_udiv16_r", `static inline uint16_t __reify_x86_udiv16_r(uint16_t hi, uint16_t lo, uint16_t d) {
    if (d == 0 || hi >= d) __reify_trap_de();
    return (uint16_t)((((uint32_t)hi << 16) | (uint32_t)lo) % (uint32_t)d);
}
`},
		{"__reify_x86_sdiv16_q", `static inline int16_t __reify_x86_sdiv16_q(uint16_t hi, uint16_t lo, uint16_t d) {
    int16_t sd = (int16_t)d;
    if (sd == 0) __reify_trap_de();
    int32_t num = ((int32_t)(int16_t)hi << 16) | (int32_t)(uint32_t)lo;
    if (num == INT32_MIN && sd == -1) __reify_trap_de();
    int32_t q = num / (int32_t)sd;
    if (q < (int32_t)INT16_MIN || q > (int32_t)INT16_MAX) __reify_trap_de();
    return (int16_t)q;
}
`},
		{"__reify_x86_sdiv16_r", `static inline int16_t __reify_x86_sdiv16_r(uint16_t hi, uint16_t lo, uint16_t d) {
    int16_t sd = (int16_t)d;
    if (sd == 0) __reify_trap_de();
    int32_t num = ((int32_t)(int16_t)hi << 16) | (int32_t)(uint32_t)lo;
    if (num == INT32_MIN && sd == -1) __reify_trap_de();
    int32_t q = num / (int32_t)sd;
    if (q < (int32_t)INT16_MIN || q > (int32_t)INT16_MAX) __reify_trap_de();
    return (int16_t)(num % (int32_t)sd);
}
`},
		{"__reify_x86_udiv8_q", `static inline uint8_t __reify_x86_udiv8_q(uint8_t hi, uint8_t lo, uint8_t d) {
    if (d == 0 || hi >= d) __reify_trap_de();
    return (uint8_t)((((uint16_t)hi << 8) | (uint16_t)lo) / (uint16_t)d);
}
`},
		{"__reify_x86_udiv8_r", `static inline uint8_t __reify_x86_udiv8_r(uint8_t hi, uint8_t lo, uint8_t d) {
    if (d == 0 || hi >= d) __reify_trap_de();
    return (uint8_t)((((uint16_t)hi << 8) | (uint16_t)lo) % (uint16_t)d);
}
`},
		{"__reify_x86_sdiv8_q", `static inline int8_t __reify_x86_sdiv8_q(uint8_t hi, uint8_t lo, uint8_t d) {
    int8_t sd = (int8_t)d;
    if (sd == 0) __reify_trap_de();
    int16_t num = ((int16_t)(int8_t)hi << 8) | (int16_t)(uint16_t)lo;
    if (num == INT16_MIN && sd == -1) __reify_trap_de();
    int16_t q = num / (int16_t)sd;
    if (q < (int16_t)INT8_MIN || q > (int16_t)INT8_MAX) __reify_trap_de();
    return (int8_t)q;
}
`},
		{"__reify_x86_sdiv8_r", `static inline int8_t __reify_x86_sdiv8_r(uint8_t hi, uint8_t lo, uint8_t d) {
    int8_t sd = (int8_t)d;
    if (sd == 0) __reify_trap_de();
    int16_t num = ((int16_t)(int8_t)hi << 8) | (int16_t)(uint16_t)lo;
    if (num == INT16_MIN && sd == -1) __reify_trap_de();
    int16_t q = num / (int16_t)sd;
    if (q < (int16_t)INT8_MIN || q > (int16_t)INT8_MAX) __reify_trap_de();
    return (int8_t)(num % (int16_t)sd);
}
`},
	}
	emitted := false
	for _, h := range helpers {
		if e.usedMathHelpers[h.name] {
			e.out.WriteString(h.code)
			emitted = true
		}
	}
	if emitted {
		e.out.WriteString("\n")
	}
	if len(e.usedRelocSymbols) > 0 {
		names := make([]string, 0, len(e.usedRelocSymbols))
		for name := range e.usedRelocSymbols {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			fmt.Fprintf(&e.out, "extern uint8_t %s[];\n", name)
		}
		e.out.WriteString("\n")
	}
}

func (e *ssaEmitter) emitSyscallHeader() {
	if e.noExterns || len(e.usedSyscallHelpers) == 0 {
		return
	}
	e.out.WriteString(`static inline uint64_t __reify_sys_read(uint64_t fd, uint64_t buf, uint64_t count) {
    if (fd == 0 && buf != 0 && count > 0) {
        return (uint64_t)fread((void *)(uintptr_t)buf, 1, (size_t)count, stdin);
    }
    return 0;
}
static inline uint64_t __reify_sys_write(uint64_t fd, uint64_t buf, uint64_t count) {
    if ((fd == 1 || fd == 2) && buf != 0 && count > 0) {
        FILE *out = (fd == 2) ? stderr : stdout;
        size_t n = fwrite((const void *)(uintptr_t)buf, 1, (size_t)count, out);
        fflush(out);
        return (uint64_t)n;
    }
    return count;
}
static inline uint64_t __reify_sys_writev64(uint64_t fd, uint64_t iov, uint64_t iovcnt) {
    if ((fd == 1 || fd == 2) && iov != 0 && iovcnt > 0 && iovcnt <= 1024) {
        FILE *out = (fd == 2) ? stderr : stdout;
        uint64_t total = 0;
        for (uint64_t i = 0; i < iovcnt; i++) {
            uint64_t base_v = 0, len_v = 0;
            memcpy(&base_v, (const uint8_t *)(uintptr_t)iov + (size_t)i * 16u, 8);
            memcpy(&len_v, (const uint8_t *)(uintptr_t)iov + (size_t)i * 16u + 8, 8);
            if (base_v != 0 && len_v > 0 && len_v <= (64ULL << 20)) {
                size_t w = fwrite((const void *)(uintptr_t)base_v, 1, (size_t)len_v, out);
                total += (uint64_t)w;
            }
        }
        fflush(out);
        return total;
    }
    return 0;
}
static inline uint64_t __reify_sys_writev32(uint64_t fd, uint64_t iov, uint64_t iovcnt) {
    if ((fd == 1 || fd == 2) && iov != 0 && iovcnt > 0 && iovcnt <= 1024) {
        FILE *out = (fd == 2) ? stderr : stdout;
        uint64_t total = 0;
        for (uint64_t i = 0; i < iovcnt; i++) {
            uint32_t base_v = 0, len_v = 0;
            memcpy(&base_v, (const uint8_t *)(uintptr_t)iov + (size_t)i * 8u, 4);
            memcpy(&len_v, (const uint8_t *)(uintptr_t)iov + (size_t)i * 8u + 4, 4);
            if (base_v != 0 && len_v > 0 && len_v <= (64ULL << 20)) {
                size_t w = fwrite((const void *)(uintptr_t)base_v, 1, (size_t)len_v, out);
                total += (uint64_t)w;
            }
        }
        fflush(out);
        return total;
    }
    return 0;
}
static inline uint64_t __reify_sys_mmap(uint64_t len) {
    if (len > 0 && len <= (64ULL << 20)) {
        void *m = calloc(1, (size_t)len);
        return m ? (uint64_t)(uintptr_t)m : (uint64_t)(int64_t)-12;
    }
    return (uint64_t)(int64_t)-12;
}
static inline uint64_t __reify_sys_brk(uint64_t addr) {
    static uint8_t __reify_brk_arena[1 << 20];
    static uintptr_t __reify_brk_cur = 0;
    uintptr_t lo = (uintptr_t)__reify_brk_arena;
    uintptr_t hi = lo + sizeof(__reify_brk_arena);
    if (__reify_brk_cur == 0) __reify_brk_cur = lo;
    if (addr >= lo && addr <= hi) __reify_brk_cur = (uintptr_t)addr;
    return (uint64_t)__reify_brk_cur;
}
`)
	if e.usedSyscallHelpers["__reify_syscall_x86_64"] {
		e.out.WriteString(`static inline uint64_t __reify_syscall_x86_64(uint64_t nr, uint64_t a0, uint64_t a1, uint64_t a2, uint64_t a3, uint64_t a4, uint64_t a5) {
    (void)a3; (void)a4; (void)a5;
    switch (nr) {
    case 0: return __reify_sys_read(a0, a1, a2);
    case 1: return __reify_sys_write(a0, a1, a2);
    case 9: return __reify_sys_mmap(a1);
    case 12: return __reify_sys_brk(a0);
    case 16: return (uint64_t)(int64_t)-25;
    case 20: return __reify_sys_writev64(a0, a1, a2);
    case 39: case 186: case 218: return 1;
    case 60: case 231: fflush(NULL); exit((int)a0); return 0;
    default: return 0;
    }
}
`)
	}
	if e.usedSyscallHelpers["__reify_syscall_x86_32"] {
		e.out.WriteString(`static inline uint64_t __reify_syscall_x86_32(uint64_t nr, uint64_t a0, uint64_t a1, uint64_t a2, uint64_t a3, uint64_t a4, uint64_t a5) {
    (void)a3; (void)a4; (void)a5;
    switch (nr) {
    case 1: case 252: fflush(NULL); exit((int)a0); return 0;
    case 3: return __reify_sys_read(a0, a1, a2);
    case 4: return __reify_sys_write(a0, a1, a2);
    case 20: case 224: case 258: return 1;
    case 45: return __reify_sys_brk(a0);
    case 54: return (uint64_t)(int64_t)-25;
    case 90: case 192: return __reify_sys_mmap(a1);
    case 146: return __reify_sys_writev32(a0, a1, a2);
    default: return 0;
    }
}
`)
	}
	if e.usedSyscallHelpers["__reify_syscall_ppc"] {
		e.out.WriteString(`static inline uint64_t __reify_syscall_ppc(uint64_t nr, uint64_t a0, uint64_t a1, uint64_t a2, uint64_t a3, uint64_t a4, uint64_t a5) {
    (void)a3; (void)a4; (void)a5;
    switch (nr) {
    case 1: case 234: fflush(NULL); exit((int)a0); return 0;
    case 3: return __reify_sys_read(a0, a1, a2);
    case 4: return __reify_sys_write(a0, a1, a2);
    case 20: case 207: case 232: return 1;
    case 45: return __reify_sys_brk(a0);
    case 54: return (uint64_t)(int64_t)-25;
    case 90: return __reify_sys_mmap(a1);
    case 146: return __reify_sys_writev64(a0, a1, a2);
    default: return 0;
    }
}
`)
	}
	if e.usedSyscallHelpers["__reify_syscall_linux_generic64"] {
		e.out.WriteString(`static inline uint64_t __reify_syscall_linux_generic64(uint64_t nr, uint64_t a0, uint64_t a1, uint64_t a2, uint64_t a3, uint64_t a4, uint64_t a5) {
    (void)a3; (void)a4; (void)a5;
    switch (nr) {
    case 29: return (uint64_t)(int64_t)-25;
    case 63: return __reify_sys_read(a0, a1, a2);
    case 64: return __reify_sys_write(a0, a1, a2);
    case 66: return __reify_sys_writev64(a0, a1, a2);
    case 93: case 94: fflush(NULL); exit((int)a0); return 0;
    case 96: case 172: case 178: return 1;
    case 214: return __reify_sys_brk(a0);
    case 222: return __reify_sys_mmap(a1);
    default: return 0;
    }
}
`)
	}
	if e.usedSyscallHelpers["__reify_syscall_linux_generic32"] {
		e.out.WriteString(`static inline uint64_t __reify_syscall_linux_generic32(uint64_t nr, uint64_t a0, uint64_t a1, uint64_t a2, uint64_t a3, uint64_t a4, uint64_t a5) {
    (void)a3; (void)a4; (void)a5;
    switch (nr) {
    case 29: return (uint64_t)(int64_t)-25;
    case 63: return __reify_sys_read(a0, a1, a2);
    case 64: return __reify_sys_write(a0, a1, a2);
    case 66: return __reify_sys_writev32(a0, a1, a2);
    case 93: case 94: fflush(NULL); exit((int)a0); return 0;
    case 96: case 172: case 178: return 1;
    case 214: return __reify_sys_brk(a0);
    case 222: return __reify_sys_mmap(a1);
    default: return 0;
    }
}
`)
	}
	if e.usedSyscallHelpers["__reify_syscall_arm_eabi"] {
		e.out.WriteString(`static inline uint64_t __reify_syscall_arm_eabi(uint64_t nr, uint64_t a0, uint64_t a1, uint64_t a2, uint64_t a3, uint64_t a4, uint64_t a5) {
    (void)a3; (void)a4; (void)a5;
    switch (nr) {
    case 1: case 248: fflush(NULL); exit((int)a0); return 0;
    case 3: return __reify_sys_read(a0, a1, a2);
    case 4: return __reify_sys_write(a0, a1, a2);
    case 20: case 224: case 256: return 1;
    case 45: return __reify_sys_brk(a0);
    case 54: return (uint64_t)(int64_t)-25;
    case 146: return __reify_sys_writev32(a0, a1, a2);
    case 192: return __reify_sys_mmap(a1);
    default: return 0;
    }
}
`)
	}
	if e.usedSyscallHelpers["__reify_syscall_mips32"] {
		e.out.WriteString(`static inline uint64_t __reify_syscall_mips32(uint64_t nr, uint64_t a0, uint64_t a1, uint64_t a2, uint64_t a3, uint64_t a4, uint64_t a5) {
    (void)a3; (void)a4; (void)a5;
    switch (nr) {
    case 4001: case 4246: fflush(NULL); exit((int)a0); return 0;
    case 4003: return __reify_sys_read(a0, a1, a2);
    case 4004: return __reify_sys_write(a0, a1, a2);
    case 4020: case 4222: case 4252: return 1;
    case 4045: return __reify_sys_brk(a0);
    case 4054: return (uint64_t)(int64_t)-25;
    case 4090: case 4210: return __reify_sys_mmap(a1);
    case 4146: return __reify_sys_writev32(a0, a1, a2);
    default: return 0;
    }
}
`)
	}
	if e.usedSyscallHelpers["__reify_syscall_mips64"] {
		e.out.WriteString(`static inline uint64_t __reify_syscall_mips64(uint64_t nr, uint64_t a0, uint64_t a1, uint64_t a2, uint64_t a3, uint64_t a4, uint64_t a5) {
    (void)a3; (void)a4; (void)a5;
    switch (nr) {
    case 5000: return __reify_sys_read(a0, a1, a2);
    case 5001: return __reify_sys_write(a0, a1, a2);
    case 5009: return __reify_sys_mmap(a1);
    case 5012: return __reify_sys_brk(a0);
    case 5015: return (uint64_t)(int64_t)-25;
    case 5019: return __reify_sys_writev64(a0, a1, a2);
    case 5038: case 5178: case 5212: return 1;
    case 5058: case 5205: fflush(NULL); exit((int)a0); return 0;
    default: return 0;
    }
}
`)
	}
	if e.usedSyscallHelpers["__reify_syscall_s390x"] {
		e.out.WriteString(`static inline uint64_t __reify_syscall_s390x(uint64_t nr, uint64_t a0, uint64_t a1, uint64_t a2, uint64_t a3, uint64_t a4, uint64_t a5) {
    (void)a3; (void)a4; (void)a5;
    switch (nr) {
    case 1: case 248: fflush(NULL); exit((int)a0); return 0;
    case 3: return __reify_sys_read(a0, a1, a2);
    case 4: return __reify_sys_write(a0, a1, a2);
    case 20: case 236: case 252: return 1;
    case 45: return __reify_sys_brk(a0);
    case 54: return (uint64_t)(int64_t)-25;
    case 90: return __reify_sys_mmap(a1);
    case 146: return __reify_sys_writev64(a0, a1, a2);
    default: return 0;
    }
}
`)
	}
}

func (e *ssaEmitter) wrapper() {
	var target *ssa.Function
	for _, function := range e.functions {
		if function.GetName() == "main" {
			target = function
			break
		}
	}
	if target == nil && e.entryMain != "" {
		want := e.entryMain
		wantPrefixed := want
		if !strings.HasPrefix(wantPrefixed, "reify_") {
			wantPrefixed = "reify_" + wantPrefixed
		}
		for _, function := range e.functions {
			fnName := function.GetName()
			emitted := e.emittedName(fnName)
			if fnName == want || emitted == want || emitted == wantPrefixed {
				target = function
				break
			}
		}
	}
	if target == nil {
		return
	}
	ret, params, name := e.signature(target)
	if name == "" {
		name = e.emittedName(target.GetName())
	}
	isVoidRet := ret == nil || ret.Kind == TypeVoid
	if target.GetName() == "main" && len(params) == 0 {
		e.out.WriteString("int main(void) {\n")
		if isVoidRet {
			fmt.Fprintf(&e.out, "    %s();\n    return 0;\n}\n", name)
		} else {
			// The lifted entry keeps the original return value; dropping it changes
			// the exit status of the recovered program.
			fmt.Fprintf(&e.out, "    return (int)%s();\n}\n", name)
		}
		return
	}
	callArgs := make([]string, len(params))
	for i, param := range params {
		pt := param.Type
		ct := CTypeName(pt)
		if ct == "" || ct == "void" {
			ct = "uint64_t"
		}
		switch i {
		case 0:
			if pt != nil && pt.Kind == TypePointer {
				callArgs[i] = fmt.Sprintf("(%s)(uintptr_t)(argc)", ct)
			} else {
				callArgs[i] = fmt.Sprintf("(%s)(argc)", ct)
			}
		case 1:
			callArgs[i] = fmt.Sprintf("(%s)(uintptr_t)(argv)", ct)
		default:
			if pt != nil && pt.Kind == TypePointer {
				callArgs[i] = fmt.Sprintf("(%s)(uintptr_t)0", ct)
			} else if pt != nil && (pt.Kind == TypeStruct || pt.Kind == TypeArray || pt.Kind == TypeVec128) {
				callArgs[i] = fmt.Sprintf("(%s){0}", ct)
			} else {
				callArgs[i] = fmt.Sprintf("(%s)0", ct)
			}
		}
	}
	e.out.WriteString("int main(int argc, char **argv) {\n")
	e.out.WriteString("    (void)argc;\n    (void)argv;\n")
	if isVoidRet {
		fmt.Fprintf(&e.out, "    %s(%s);\n    return 0;\n}\n", name, strings.Join(callArgs, ", "))
	} else if ret.Kind == TypePointer {
		fmt.Fprintf(&e.out, "    return (int)(uintptr_t)%s(%s);\n}\n", name, strings.Join(callArgs, ", "))
	} else {
		fmt.Fprintf(&e.out, "    return (int)%s(%s);\n}\n", name, strings.Join(callArgs, ", "))
	}
}

// ----- per function ---------------------------------------------------------

func (e *ssaEmitter) getBlock(id int64) (*ssa.BasicBlock, bool) {
	if e.blocks != nil {
		if block, ok := e.blocks[id]; ok {
			return block, block != nil
		}
	}
	if e.fn == nil {
		return nil, false
	}
	block, ok := e.fn.GetBasicBlockByID(id)
	if e.blocks != nil {
		e.blocks[id] = block
	}
	return block, ok && block != nil
}

func (e *ssaEmitter) initDenseCaches() {
	e.denseBase = 0
	e.denseLen = 0
	if e.fn == nil {
		return
	}
	minID := int64(math.MaxInt64)
	maxID := int64(0)
	update := func(id int64) {
		if id <= 0 {
			return
		}
		if id < minID {
			minID = id
		}
		if id > maxID {
			maxID = id
		}
	}
	countIDs := int64(len(e.fn.Params))
	for _, id := range e.fn.Params {
		update(id)
	}
	for _, blockID := range e.fn.Blocks {
		block, ok := e.fn.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		countIDs += int64(len(block.Phis) + len(block.Insts))
		for _, id := range block.Phis {
			update(id)
		}
		for _, id := range block.Insts {
			update(id)
		}
	}
	if minID == math.MaxInt64 || maxID < minID {
		return
	}
	span := maxID - minID + 1
	const maxDenseSpan = 1 << 20
	// A wide value-ID range with few real values turns the dense tables into
	// large zeroed allocations per worker. Fall back to the existing sparse
	// caches and release the dense capacity.
	if span <= 0 || span > maxDenseSpan || (span > 65536 && span > 8*countIDs) {
		if cap(e.valSlots) > 65536 {
			e.valSlots, e.valSeen, e.instSlots, e.instSeen = nil, nil, nil, nil
			e.typeSlots, e.recoveredDense = nil, nil
			e.analyzeIdx, e.analyzeMarks = nil, nil
		}
		return
	}
	n := int(span)
	e.denseBase = minID
	e.denseLen = span
	if cap(e.valSlots) >= n && cap(e.valSlots) <= n*4+4096 {
		e.valSlots = e.valSlots[:n]
		clear(e.valSlots)
		e.valSeen = e.valSeen[:n]
		clear(e.valSeen)
		e.instSlots = e.instSlots[:n]
		clear(e.instSlots)
		e.instSeen = e.instSeen[:n]
		clear(e.instSeen)
		e.typeSlots = e.typeSlots[:n]
		clear(e.typeSlots)
		e.recoveredDense = e.recoveredDense[:n]
		clear(e.recoveredDense)
		e.analyzeIdx = e.analyzeIdx[:n]
		e.analyzeMarks = e.analyzeMarks[:n]
		clear(e.analyzeMarks)
	} else {
		e.valSlots = make([]ssa.Value, n)
		e.valSeen = make([]bool, n)
		e.instSlots = make([]ssa.Instruction, n)
		e.instSeen = make([]bool, n)
		e.typeSlots = make([]*CType, n)
		e.recoveredDense = make([]int64, n)
		e.analyzeIdx = make([]int32, n)
		e.analyzeMarks = make([]uint32, n)
	}
	e.analyzeEntries = e.analyzeEntries[:0]
	e.analyzeGen = 1
}

func (e *ssaEmitter) getValue(id int64) (ssa.Value, bool) {
	if off := id - e.denseBase; uint64(off) < uint64(e.denseLen) {
		if e.valSeen[off] {
			v := e.valSlots[off]
			return v, v != nil
		}
		if e.instSeen[off] {
			if inst := e.instSlots[off]; inst != nil {
				if v, ok := ssa.ToValue(inst); ok && v != nil {
					e.valSlots[off] = v
					e.valSeen[off] = true
					return v, true
				}
			}
		}
		if e.fn == nil {
			return nil, false
		}
		v, ok := e.fn.GetValueById(id)
		e.valSlots[off] = v
		e.valSeen[off] = true
		return v, ok && v != nil
	}
	if e.valCache != nil {
		if v, ok := e.valCache[id]; ok {
			return v, v != nil
		}
	}
	if e.fn == nil {
		return nil, false
	}
	v, ok := e.fn.GetValueById(id)
	if e.valCache != nil {
		e.valCache[id] = v
	}
	return v, ok && v != nil
}

func (e *ssaEmitter) getInst(id int64) (ssa.Instruction, bool) {
	if off := id - e.denseBase; uint64(off) < uint64(e.denseLen) {
		if e.instSeen[off] {
			inst := e.instSlots[off]
			return inst, inst != nil
		}
		if e.valSeen[off] {
			if inst, ok := e.valSlots[off].(ssa.Instruction); ok && inst != nil {
				e.instSlots[off] = inst
				e.instSeen[off] = true
				return inst, true
			}
		}
		if e.fn == nil {
			return nil, false
		}
		inst, ok := e.fn.GetInstructionById(id)
		e.instSlots[off] = inst
		e.instSeen[off] = true
		return inst, ok && inst != nil
	}
	if e.instCache != nil {
		if inst, ok := e.instCache[id]; ok {
			return inst, inst != nil
		}
	}
	if e.fn == nil {
		return nil, false
	}
	inst, ok := e.fn.GetInstructionById(id)
	if e.instCache != nil {
		e.instCache[id] = inst
	}
	return inst, ok && inst != nil
}

func isDefaultValName(id int64, name string) bool {
	if len(name) < 2 || name[0] != 'v' {
		return false
	}
	parsed, err := strconv.ParseInt(name[1:], 10, 64)
	return err == nil && parsed == id
}

func (e *ssaEmitter) setValueName(id int64, name string) {
	if e.valueNames == nil {
		e.valueNames = make(map[int64]string)
	}
	e.valueNames[id] = name
	if name != "" && !isDefaultValName(id, name) {
		if e.nameToID == nil {
			e.nameToID = make(map[string]int64)
		}
		e.nameToID[name] = id
	}
}

func reuseMap[K comparable, V any](m map[K]V, hint int) map[K]V {
	if m != nil && len(m) <= 4096 {
		clear(m)
		return m
	}
	if hint > 0 {
		return make(map[K]V, hint)
	}
	return make(map[K]V)
}

func (e *ssaEmitter) function(function *ssa.Function) {
	e.fn = function
	e.byteCursors = nil
	clear(e.elementUses)
	e.frameAccesses = [len(frameViews)]bool{}
	e.edgeTemps = e.edgeTemps[:0]
	e.savedFrameSlot = false
	e.deadFrameStores = nil
	e.recoveredCache = nil
	e.recoveredByID = nil
	e.clearAnalyzeCache()
	e.activePhi = nil
	e.phiStack = nil
	e.addrWalks = 0
	e.dfn = e.modelFunction(function.GetName())
	e.frame = e.machine.Frames[function]
	e.frameID++
	e.paramNames = reuseMap(e.paramNames, 0)
	e.paramCType = reuseMap(e.paramCType, 0)
	e.aliasIDs = nil
	e.hoistedIDs = nil
	e.hoisted = nil
	e.cseValues = make(map[string]cseEntry)
	e.dominators = nil
	e.curBlock = 0
	e.dedupPairs = 0
	e.activeExpr = reuseMap(e.activeExpr, 0)
	e.exprDepth = 0
	e.resolving = reuseMap(e.resolving, 0)
	e.referencedIDs = nil
	e.frameUsed = false
	e.valueNames = reuseMap(e.valueNames, 0)
	e.nameToID = reuseMap(e.nameToID, 0)
	e.valCache = reuseMap(e.valCache, 0)
	e.instCache = reuseMap(e.instCache, 0)
	e.valueTypes = reuseMap(e.valueTypes, 0)
	e.constIntCache = reuseMap(e.constIntCache, 0)
	e.constIntActive = reuseMap(e.constIntActive, 0)
	e.absoluteNames = nil
	e.absoluteUses = nil
	e.written = make(map[int64]string)
	e.body.Reset()
	e.copySites = e.copySites[:0]
	e.phiEdgeNames = make(map[int64]int64)
	e.bareCalls = make(map[int64]bool)
	e.deadLoads = make(map[int64]bool)
	e.savedArgs = nil
	e.savedOrigins = nil
	e.placeholders = make(map[int64]bool)
	e.missingArgs = nil
	e.inlineLoads = make(map[int64]bool)
	e.collectedIDs = e.collectedIDs[:0]
	e.initDenseCaches()
	e.declared = reuseMap(e.declared, 0)
	e.stmtValues = reuseMap(e.stmtValues, 0)
	e.phiValues = reuseMap(e.phiValues, 0)
	e.inlinedIDs = reuseMap(e.inlinedIDs, 0)
	e.loadResults = reuseMap(e.loadResults, 0)
	e.loadResultIDs = reuseMap(e.loadResultIDs, 0)
	e.effectUsedIDs = reuseMap(e.effectUsedIDs, 0)
	e.effectsCollected = false
	e.pointerAlias = reuseMap(e.pointerAlias, 0)
	e.names = reuseMap(e.names, 0)
	e.effects = reuseMap(e.effects, 0)
	e.byteNames = nil
	e.blockStartEffects = reuseMap(e.blockStartEffects, 0)
	e.overlappingFrameOps = reuseMap(e.overlappingFrameOps, 0)
	e.startEffect = nil
	e.startEmitted = false
	e.blocks = reuseMap(e.blocks, len(function.Blocks))
	e.predIndex = reuseMap(e.predIndex, len(function.Blocks))
	e.locals = nil
	e.loopLocals = loopLocals{}
	e.initializedTemps = nil
	e.declNameTypes = nil
	e.integerViews = make(map[int64]bool)
	e.integerViewTypes = make(map[int64]*CType)
	e.integerNames = make(map[string]bool)
	e.pointerViews = make(map[int64]bool)
	e.derefPointees = make(map[string]string)
	e.derefViews = make(map[int64]string)

	ret, params, name := e.signature(function)
	e.params = params
	e.bindParams(params)
	e.collectLocals()
	e.collectPointerAliases()
	e.collectEffects()
	e.savedFrameSlot = e.detectSavedFramePointerSlot()
	e.collectValues()
	e.planInlining()
	e.planParameterPhis()
	e.resetAddrCache()
	e.planCallLoads()
	e.preserveEffectOrder()
	e.planPhiCoalescing()
	e.planPureCopies()
	e.planValueNumbering()
	// Value numbering turns several incoming values into one name; a phi that
	// selects that name on every edge is degenerate now.
	e.planPhiCoalescing()
	e.planPhiEdgeNames()
	e.planTemporaryReuse()
	e.planIndexCounters()
	e.planFrame()
	e.planDeadFrameStores()
	if e.p != nil && e.p.bits == 32 {
		e.frameStorage = ""
	} else {
		e.frameStorage = e.uniqueLocal("frame_data")
	}
	if e.ctx != nil && e.ctx.Err() != nil {
		return
	}
	e.clearAnalyzeCache()
	e.frameSize, e.frameAbove = e.frameExtents()
	if e.ctx != nil && e.ctx.Err() != nil {
		return
	}
	// frameExtents populates analyzeCache before emitValue may inline single-use
	// TypeCasts into e.valueNames; clear it so block emission never reads stale names.
	e.clearAnalyzeCache()
	e.planNumericTemporaries()
	declIDs := e.planDeclNameTypes()
	if e.data != nil && e.data.codeOnly {
		e.absoluteUses = make(map[absoluteAccess]int)
	}
	e.planSSAViews()
	e.assignDeclNameTypes(declIDs)
	rangeStart := len(e.sourceRanges)
	structurer := newCStructurer(e, function, rangeStart)
	var bodyBuf bytes.Buffer
	savedOut := e.out
	e.out = bodyBuf
	renderBody := func() string {
		e.out.Reset()
		if nb := len(function.Blocks); nb >= 64 {
			grow := nb * 384
			if grow > 16<<20 {
				grow = 16 << 20
			}
			e.out.Grow(grow)
		}
		structurer.emitFunction()
		return e.out.String()
	}
	bodyText := renderBody()
	// Declarations are fixed by SSA type inference before the single render.
	// Run the same final branch/label cleanup on the local body buffer so
	// source ranges keep pointing at the emitted text. Keep copy-site offsets
	// relative to this pre-fold buffer until dead copies are removed.
	e.body.Reset()
	e.body.WriteString(bodyText)
	e.collectBodyCopySites()
	frameOrigins := e.stripDeadPhiCopies(rangeStart)
	e.editBody(rangeStart, e.directJoinReturnEdits(e.body.String()))
	e.editBody(rangeStart, tailReturnEdits(e.body.String()))
	e.stripUnusedLabels(rangeStart)
	e.stripFallthroughGotos(rangeStart)
	e.mergeGotoArms(rangeStart)
	e.directPhiWrites(rangeStart)
	e.selectAssignments(rangeStart)
	e.flattenElse(rangeStart)
	e.shareJoin(rangeStart)
	e.compactGuards(rangeStart)
	object := e.returnedStruct()
	e.initializedTemps = e.initializeTemps(rangeStart, object != "")
	if e.readableC {
		e.invertGotoBranches(rangeStart)
	}
	bodyText = e.body.String()
	e.body.Reset()
	e.out = savedOut

	var customNames map[string]bool
	if len(e.locals) > 0 || len(e.valueNames) > 0 {
		customNames = make(map[string]bool, len(e.locals)+len(e.valueNames))
		for _, local := range e.locals {
			if local.Name != "" && !local.Local.Param {
				customNames[local.Name] = true
			}
		}
		for _, vn := range e.valueNames {
			if vn != "" {
				customNames[vn] = true
			}
		}
	}
	if e.frameStorage != "" {
		if customNames == nil {
			customNames = make(map[string]bool, 1)
		}
		customNames[e.frameStorage] = true
	}
	if len(e.absoluteNames) > 0 {
		if customNames == nil {
			customNames = make(map[string]bool, len(e.absoluteNames))
		}
		for _, name := range e.absoluteNames {
			customNames[name] = true
		}
	}
	usedDense, usedNames := collectUsedIdentifiersFast(bodyText, e.denseBase, e.denseLen, customNames)
	isUsedIdent := func(name string) bool {
		return usedNames[name]
	}
	isUsedTempID := func(id int64, ident string) bool {
		// dense indexes follow the spelled temporary name, not the ID that
		// aliases it; a coalesced name can differ from "v<id>".
		if spelled, ok := parseValueName(ident); ok {
			if off := spelled - e.denseBase; uint64(off) < uint64(e.denseLen) {
				return usedDense[off]
			}
		}
		return usedNames[ident]
	}

	fmt.Fprintf(&e.out, "/* ABI %s */\n", e.abiComment(ret, params))
	fmt.Fprintf(&e.out, "static %s %s(%s) {\n", CTypeName(ret), name, e.paramDecls(params))
	frameStart := e.out.Len()
	emittedDecl := false
	frameDeclared := false
	if e.frameSize > 0 {
		frameArrName := fmt.Sprintf("__reify_frame_%d", e.frameID)
		total := e.frameSize + e.frameAbove
		usedFrame := isUsedIdent("frame")
		usedArr := isUsedIdent(frameArrName)
		usedStorage := e.frameStorage != "" && isUsedIdent(e.frameStorage)
		if usedStorage {
			fmt.Fprintf(&e.out, "    union { uint8_t bytes[%d];", total)
			for i, view := range frameViews {
				if i > 0 && e.frameAccesses[i] && view.width > 0 {
					fmt.Fprintf(&e.out, " %s %s[%d];", view.declaration, view.field, total/view.width)
				}
			}
			fmt.Fprintf(&e.out, " } %s = {0};\n", e.frameStorage)
			if usedFrame {
				fmt.Fprintf(&e.out, "    uint8_t *frame = %s.bytes + %d;\n", e.frameStorage, e.frameSize)
				frameDeclared = true
			}
			emittedDecl = true
		} else if e.frameUsed && (usedFrame || usedArr) {
			if e.p != nil && e.p.bits == 32 && !e.noExterns {
				aligned := (total + 15) &^ 15
				if e.readableC && !isUsedIdent(frameArrName) {
					fmt.Fprintf(&e.out, "    __attribute__((cleanup(__reify_sp32_restore))) size_t __reify_sp_save_%d = __reify_sp32;\n", e.frameID)
					fmt.Fprintf(&e.out, "    uint8_t %s_fb[%d];\n", frameArrName, total)
					fmt.Fprintf(&e.out, "    uint8_t *frame = __reify_frame32(%s_fb, %d, %d, &__reify_sp_save_%d) + %d;\n", frameArrName, total, aligned, e.frameID, e.frameSize)
				} else {
					fmt.Fprintf(&e.out, "    __attribute__((cleanup(__reify_sp32_restore))) size_t __reify_sp_save_%d = __reify_sp32;\n", e.frameID)
					fmt.Fprintf(&e.out, "    uint8_t %s_fb[%d];\n", frameArrName, total)
					fmt.Fprintf(&e.out, "    uint8_t *%s = (__reify_sp32 + %d <= sizeof(__reify_stack32)) ? (__reify_stack32 + __reify_sp32) : %s_fb;\n", frameArrName, aligned, frameArrName)
					fmt.Fprintf(&e.out, "    if (%s != %s_fb) __reify_sp32 += %d;\n", frameArrName, frameArrName, aligned)
					fmt.Fprintf(&e.out, "    memset(%s, 0, %d);\n", frameArrName, total)
					fmt.Fprintf(&e.out, "    uint8_t *frame = %s + %d;\n", frameArrName, e.frameSize)
				}
				frameDeclared = true
			} else if e.p != nil && e.p.bits == 64 && usedFrame {
				fmt.Fprintf(&e.out, "    uint8_t *frame = (uint8_t[%d]){0} + %d;\n", total, e.frameSize)
				frameDeclared = true
			} else {
				fmt.Fprintf(&e.out, "    uint8_t %s[%d] = {0};\n", frameArrName, total)
				fmt.Fprintf(&e.out, "    uint8_t *frame = %s + %d;\n", frameArrName, e.frameSize)
				frameDeclared = true
			}
			emittedDecl = true
		}
	}
	if !frameDeclared && isUsedIdent("frame") {
		total := e.frameSize + e.frameAbove
		if total < 4096 {
			total = 4096
		}
		if e.p != nil && e.p.bits == 32 && !e.noExterns {
			frameArrName := fmt.Sprintf("__reify_frame_%d", e.frameID)
			aligned := (total + 15) &^ 15
			if e.readableC && !isUsedIdent(frameArrName) {
				fmt.Fprintf(&e.out, "    __attribute__((cleanup(__reify_sp32_restore))) size_t __reify_sp_save_%d = __reify_sp32;\n", e.frameID)
				fmt.Fprintf(&e.out, "    uint8_t %s_fb[%d];\n", frameArrName, total)
				fmt.Fprintf(&e.out, "    uint8_t *frame = __reify_frame32(%s_fb, %d, %d, &__reify_sp_save_%d) + %d;\n", frameArrName, total, aligned, e.frameID, e.frameSize)
			} else {
				fmt.Fprintf(&e.out, "    __attribute__((cleanup(__reify_sp32_restore))) size_t __reify_sp_save_%d = __reify_sp32;\n", e.frameID)
				fmt.Fprintf(&e.out, "    uint8_t %s_fb[%d];\n", frameArrName, total)
				fmt.Fprintf(&e.out, "    uint8_t *%s = (__reify_sp32 + %d <= sizeof(__reify_stack32)) ? (__reify_stack32 + __reify_sp32) : %s_fb;\n", frameArrName, aligned, frameArrName)
				fmt.Fprintf(&e.out, "    if (%s != %s_fb) __reify_sp32 += %d;\n", frameArrName, frameArrName, aligned)
				fmt.Fprintf(&e.out, "    memset(%s, 0, %d);\n", frameArrName, total)
				fmt.Fprintf(&e.out, "    uint8_t *frame = %s + %d;\n", frameArrName, e.frameSize)
			}
		} else {
			fmt.Fprintf(&e.out, "    uint8_t *frame = (uint8_t[%d]){0} + %d;\n", total, e.frameSize)
		}
		emittedDecl = true
	}
	frameEnd := e.out.Len()
	for _, local := range e.locals {
		if local.Name == "" || local.Local.Param || !isUsedIdent(local.Name) {
			continue
		}
		fmt.Fprintf(&e.out, "    %s = {0};\n", Declare(local.declarationType(), local.Name))
		emittedDecl = true
	}
	e.writeByteDeclarations(bodyIdentifiers(bodyText))
	type tempDecl struct {
		id       int64
		custom   string // non-empty when not a plain "v<id>" simple scalar decl
		initZero bool
	}
	valOrder := e.valueOrder()
	var declDense []bool
	if e.denseLen > 0 {
		declDense = make([]bool, e.denseLen)
	}
	isDecl := func(id int64) bool {
		if off := id - e.denseBase; uint64(off) < uint64(e.denseLen) {
			return declDense[off]
		}
		return e.declared[id]
	}
	markDecl := func(id int64) {
		if off := id - e.denseBase; uint64(off) < uint64(e.denseLen) {
			declDense[off] = true
			return
		}
		e.declared[id] = true
	}
	declOrder := make([]string, 0, 16)
	declGroups := make(map[string][]tempDecl, 16)
	declaredTemps := make(map[string]bool)
	for _, id := range valOrder {
		if isDecl(id) {
			continue
		}
		if _, isParam := e.paramNames[id]; isParam {
			markDecl(id)
			continue
		}
		if e.inlineIDs[id] || e.deadPhis[id] {
			markDecl(id)
			continue
		}
		customName := e.valueNames[id]
		if customName == "" {
			customName = ""
		}
		if customName != "" && e.initializedTemps[customName] {
			markDecl(id)
			continue
		}
		if customName == "" && e.initializedTemps["v"+strconv.FormatInt(id, 10)] {
			markDecl(id)
			continue
		}
		if customName == "frame" || (customName != "" && e.isParamName(customName)) {
			markDecl(id)
			continue
		}
		initZero := false
		if value, ok := e.getValue(id); ok && value != nil {
			switch value.(type) {
			case *ssa.Function, *ssa.ExternLib, *ssa.ConstInst:
				markDecl(id)
				continue
			case *ssa.Call:
				if call, ok := value.(*ssa.Call); ok {
					if callee, ok := e.getValue(call.Method); ok && callee != nil {
						cname := callee.GetName()
						if cname == "__reify_v128_store" || strings.HasPrefix(cname, "__reify_intrinsic_") || cname == "__reify_external_branch" || cname == "__reify_unresolved_branch" {
							markDecl(id)
							continue
						}
					}
				}
			case *ssa.Parameter, *ssa.Undefined, *ssa.Phi:
				// Zero-initialize non-ABI entry registers (e.g. callee-saved
				// registers spilled in the prologue), undefs, and phis so
				// recompiling generated C at -O1/-O2 never triggers UB from
				// reading an uninitialized automatic variable.
				initZero = true
			}
		}
		if customName == "" {
			if off := id - e.denseBase; uint64(off) < uint64(e.denseLen) && !usedDense[off] {
				markDecl(id)
				continue
			}
		}
		typ := e.valueType(id)
		// A dereferenced spelling can have a concrete pointee planned in
		// declNameTypes while valueType fell back to plain void * through an
		// alias/load id. Only refine plain pointers: integer views stay under
		// valueType's ownership and must not be replaced by a pointer here.
		if name := e.valueName(id); name != "" && typ != nil {
			if declared := e.declNameTypes[name]; declared != nil {
				if isVoidPointerCType(typ) && typ.Alias == "" && pointerCType(declared) && (!isVoidPointerCType(declared) || declared.Alias != "") {
					typ = declared
				} else if pointerCType(typ) && integerCType(declared) {
					typ = declared
				}
			}
		}
		if typ != nil && typ.Kind == TypeVec128 {
			e.hasVec128 = true
		}
		var prefix string
		var td tempDecl
		var ident string
		if customName == "" && (typ == nil || (typ.Kind != TypeArray && typ.Kind != TypePointer)) {
			if typ == nil {
				prefix = "uint64_t "
			} else {
				prefix = CTypeName(typ) + " "
			}
			ident = "v" + strconv.FormatInt(id, 10)
			td = tempDecl{id: id, initZero: initZero}
		} else {
			vname := customName
			if vname == "" {
				vname = "v" + strconv.FormatInt(id, 10)
			}
			decl := Declare(typ, vname)
			prefix = declarationTypePrefix(decl)
			ident = declIdentName(strings.TrimPrefix(decl, prefix))
			td = tempDecl{id: id, custom: strings.TrimPrefix(decl, prefix), initZero: initZero}
		}
		if ident == "" || declaredTemps[ident] || !isUsedTempID(id, ident) {
			markDecl(id)
			continue
		}
		declaredTemps[ident] = true
		if _, ok := declGroups[prefix]; !ok {
			declOrder = append(declOrder, prefix)
		}
		declGroups[prefix] = append(declGroups[prefix], td)
		markDecl(id)
	}
	needsVolatile := e.functionNeedsVolatileLocals(function)
	var numBuf [24]byte
	for _, prefix := range declOrder {
		items := declGroups[prefix]
		if len(items) == 0 {
			continue
		}
		emittedDecl = true
		var line strings.Builder
		line.WriteString("    ")
		pointerGroup := strings.Contains(prefix, "*")
		if !pointerGroup {
			for _, d := range items {
				if strings.HasPrefix(d.custom, "*") {
					pointerGroup = true
					break
				}
			}
		}
		if needsVolatile && !pointerGroup && !strings.Contains(prefix, "reify_v128") && !strings.HasPrefix(prefix, "struct ") && !strings.HasPrefix(prefix, "union ") {
			line.WriteString("volatile ")
		}
		line.WriteString(prefix)
		isAggPrefix := strings.HasPrefix(prefix, "struct ") || strings.HasPrefix(prefix, "union ") || strings.Contains(prefix, "reify_v128")
		for i, d := range items {
			if i > 0 {
				line.WriteString(", ")
			}
			if d.custom != "" {
				line.WriteString(d.custom)
			} else {
				line.WriteByte('v')
				line.Write(strconv.AppendInt(numBuf[:0], d.id, 10))
			}
			if d.initZero {
				if (isAggPrefix && !strings.Contains(d.custom, "*")) || strings.Contains(d.custom, "[") {
					line.WriteString(" = {0}")
				} else {
					line.WriteString(" = 0")
				}
			}
		}
		line.WriteByte(';')
		for _, wrapped := range wrapStatement(line.String()) {
			e.out.WriteString(wrapped)
			e.out.WriteByte('\n')
		}
	}
	seenMissing := make(map[string]bool, len(e.missingArgs))
	for _, input := range e.missingArgs {
		if input.Name == "" || seenMissing[input.Name] || !strings.Contains(bodyText, input.Name) {
			continue
		}
		seenMissing[input.Name] = true
		e.out.WriteString("    extern " + Declare(input.Type, input.Name) + ";\n")
		emittedDecl = true
	}
	for _, declaration := range e.edgeTemps {
		if declaration == "" {
			continue
		}
		e.out.WriteString("    " + declaration + ";\n")
		emittedDecl = true
	}
	e.writeAbsoluteViews(usedNames)
	if len(e.absoluteNames) != 0 {
		emittedDecl = true
	}
	if emittedDecl || len(e.initializedTemps) == 0 {
		e.out.WriteString("\n")
	}
	if !e.skipSourceMap && rangeStart < len(e.sourceRanges) {
		bodyOffset := e.out.Len()
		for i := rangeStart; i < len(e.sourceRanges); i++ {
			e.sourceRanges[i].start += bodyOffset
			e.sourceRanges[i].end += bodyOffset
		}
	}
	if frameEnd > frameStart {
		for _, item := range frameOrigins {
			item.start, item.end = frameStart, frameEnd
			e.sourceRanges = append(e.sourceRanges, item)
		}
	}
	e.out.WriteString(bodyText)
	e.out.WriteString("}\n\n")
}

func isAggregateCType(t *CType) bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case TypeStruct, TypeArray, TypeVec128:
		return true
	}
	return false
}

func (e *ssaEmitter) typeContainsPointer(t *CType) bool {
	seen := make(map[*CType]bool)
	var walk func(*CType) bool
	walk = func(cur *CType) bool {
		if cur == nil || seen[cur] {
			return false
		}
		seen[cur] = true
		switch cur.Kind {
		case TypePointer:
			return true
		case TypeArray:
			return walk(cur.Elem)
		case TypeStruct:
			if e.model != nil && cur.Name != "" {
				if def := e.model.Structs[cur.Name]; def != nil {
					for _, f := range def.Fields {
						if walk(f.Type) {
							return true
						}
					}
				}
			}
		}
		return false
	}
	return walk(t)
}

func declIdentName(declarator string) string {
	s := strings.TrimSpace(declarator)
	s = strings.TrimLeft(s, "*")
	s = strings.TrimSpace(s)
	if idx := strings.IndexByte(s, '['); idx >= 0 {
		s = s[:idx]
	}
	return strings.TrimSpace(s)
}

// declarationLines groups temporaries that share a C type. One declaration per
// line turns a large function into a wall of text; C accepts a comma-separated
// declarator list, so each type occupies one line.
func declarationLines(declarations []string) []string {
	return declarationLinesWithInit(declarations, nil)
}

func declarationLinesWithInit(declarations []string, initZero []bool) []string {
	order := make([]string, 0, len(declarations))
	groups := make(map[string][]string, len(declarations))
	for i, declaration := range declarations {
		prefix := declarationTypePrefix(declaration)
		name := strings.TrimPrefix(declaration, prefix)
		name = strings.ReplaceAll(name, "* ", "*")
		if i < len(initZero) && initZero[i] {
			name += " = {0}"
		}
		if _, ok := groups[prefix]; !ok {
			order = append(order, prefix)
		}
		groups[prefix] = append(groups[prefix], name)
	}
	lines := make([]string, 0, len(order))
	for _, prefix := range order {
		lines = append(lines, prefix+strings.Join(groups[prefix], ", ")+";")
	}
	return lines
}

// Every declarator owns all its stars, including spaced ones in
// an inferred alias such as "void * *v3".
func declarationTypePrefix(declaration string) string {
	if star := strings.IndexByte(declaration, '*'); star >= 0 {
		return declaration[:star]
	}
	if index := strings.LastIndex(declaration, " "); index >= 0 {
		return declaration[:index+1]
	}
	return declaration
}

func (e *ssaEmitter) bindParams(params []*Local) {
	var values []ssa.Value
	for _, id := range e.fn.Params {
		value, ok := e.getValue(id)
		if ok && value != nil {
			values = append(values, value)
		}
	}
	index := 0
	for _, value := range values {
		name := value.GetName()
		if name == "frame" || name == "entry_rsp" {
			// This binding survives an exhausted address walk. The
			// prologue still checks that the emitted body uses it.
			e.frameUsed = true
			e.paramNames[value.GetId()] = "frame"
			e.paramCType[value.GetId()] = e.p.pointerType()
			continue
		}
		if index < len(params) {
			paramName := params[index].Name
			if !validIdentifier(paramName) {
				paramName = fmt.Sprintf("p%d", index)
			}
			e.paramNames[value.GetId()] = paramName
			e.paramCType[value.GetId()] = params[index].Type
			index++
			continue
		}
	}
}

func (e *ssaEmitter) collectLocals() {
	if !e.model.HasDWARF {
		e.collectRecoveredLocals()
		return
	}
	if e.dfn == nil {
		return
	}
	// If the function accesses stack slots through an aliased or phi-derived
	// frame pointer (e.g. a loop phi holding `frame - K` whose fields are both
	// mutated via raw frame offsets and passed by address to callees), keep
	// all locals inside the contiguous __reify_frame buffer so reads, writes,
	// and address-taken arguments alias the same backing storage.
	if e.hasAliasedFrameAccess(false) {
		return
	}
	var beEscapes frameEscapeInfo
	if e.isBigEndian() {
		beEscapes = e.computeFrameEscapes()
	}
	aliasedEscapesChecked := false
	aliasedEscapes := false
	seen := make(map[int64]bool)
	add := func(local *Local, offset int64, alt int64, hasAlt bool) {
		if local == nil || local.Param {
			return
		}
		if seen[offset] {
			return
		}
		seen[offset] = true
		name := sanitize(local.Name)
		if name == "" {
			name = fmt.Sprintf("slot_%x", uint64(offset))
		}
		e.locals = append(e.locals, &ssaLocal{
			Local: local, Name: e.uniqueLocal(name), Offset: offset,
			AltOffset: alt, HasAlt: hasAlt,
		})
	}
	for _, local := range e.dfn.Locals {
		if local == nil || local.Param {
			continue
		}
		if e.isBigEndian() && isAggregateCType(local.Type) {
			continue
		}
		if e.p.bits == 32 && isAggregateCType(local.Type) {
			if e.typeContainsPointer(local.Type) {
				continue
			}
			if !aliasedEscapesChecked {
				aliasedEscapes = e.hasAliasedFrameAccess(true)
				aliasedEscapesChecked = true
			}
			if aliasedEscapes {
				continue
			}
		}
		offset, ok := e.localOffset(local.Base, local.Offset)
		if !ok {
			continue
		}
		slotSize := local.Size
		if slotSize <= 0 && local.Type != nil {
			slotSize = local.Type.SizeBytes()
		}
		if e.frameSlotUnsafeToPromote(offset, slotSize) {
			continue
		}
		if e.isBigEndian() && beEscapes.escapesSlot(offset, slotSize) {
			continue
		}
		alt, hasAlt := int64(0), false
		if local.AltBase != "" {
			if value, ok := e.localOffset(local.AltBase, local.AltOffset); ok {
				alt, hasAlt = value, true
			}
		}
		add(local, offset, alt, hasAlt)
	}
}

func (e *ssaEmitter) localOffset(base string, offset int64) (int64, bool) {
	delta, ok := ssamachine.RegisterOffset(e.frame, base, e.machine.Facts)
	if !ok {
		if base == "" {
			return 0, false
		}
		// Some targets describe the frame base with a callee-saved register
		// (PowerPC r31, for example). The effect addresses are relative to the
		// same frame, so the DWARF offset is already the frame offset.
		return offset, true
	}
	if base == "" && e.frame.FPSet {
		// frame is the entry stack pointer. A CFA-relative DWARF location is
		// one saved frame pointer above it on targets that push one.
		delta += e.frame.FP
	}
	return delta + offset, true
}

func (e *ssaEmitter) hasAliasedFrameAccess(includeEscapes bool) bool {
	noFrame := make(map[int64]int)
	if e.machine != nil {
		for _, eff := range e.machine.Effects[e.fn] {
			if eff.Address == nil {
				continue
			}
			info := e.analyzeRaw(eff.Address, 0)
			if !info.failed && info.base == "frame" && info.index != "" {
				e.clearAnalyzeCache()
				return true
			}
			// A memory effect through a non-direct frame pointer (such as a
			// loop phi derived from `frame - K`, e.g. zlib adler32_z or -O0
			// frame-pointer phis) accesses __reify_frame directly; promoting
			// scalar/struct slots into standalone C locals would split those
			// accesses across two distinct objects.
			if (info.failed || info.base != "frame") && e.valueDependsOnFrameMemo(eff.Address, 0, nil, noFrame) {
				e.clearAnalyzeCache()
				return true
			}
			// In stripped binaries without DWARF type/size ground truth, storing
			// a frame-derived pointer into memory (e.g. linked-list node pointers
			// `nodes[i].next = &nodes[i+1]` or `va_list = &home_space`) escapes
			// the stack buffer and requires contiguous storage.
			if includeEscapes && eff.Kind == ssamachine.Store && eff.Value != nil && e.valueDependsOnFrameMemo(eff.Value, 0, nil, noFrame) {
				e.clearAnalyzeCache()
				return true
			}
		}
		e.clearAnalyzeCache()
	}
	if e.fn != nil {
		for _, blockID := range e.fn.Blocks {
			block, ok := e.fn.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, id := range block.Insts {
				val, ok := e.getValue(id)
				if !ok {
					continue
				}
				call, ok := val.(*ssa.Call)
				if !ok || len(call.Args) == 0 {
					continue
				}
				if includeEscapes {
					// In stripped binaries, passing a frame-derived pointer to any
					// callee lets it traverse adjacent stack slots, so keep the
					// frame contiguous.
					for _, argID := range call.Args {
						if argVal, ok := e.getValue(argID); ok && argVal != nil && e.valueDependsOnFrameMemo(argVal, 0, nil, noFrame) {
							return true
						}
					}
					continue
				}
				callee, ok := e.getValue(call.Method)
				if !ok || callee == nil {
					continue
				}
				if cname := callee.GetName(); cname == "__reify_v128_load" || cname == "__reify_v128_store" {
					if addrVal, ok := e.getValue(call.Args[0]); ok && e.valueDependsOnFrameMemo(addrVal, 0, nil, noFrame) {
						return true
					}
				}
			}
		}
	}
	return false
}

type frameEscapeInfo struct {
	allEscape bool
	offsets   []int64
}

func (fe frameEscapeInfo) escapesSlot(offset, size int64) bool {
	if fe.allEscape {
		return true
	}
	end := offset + size
	if size <= 0 {
		end = offset + 1
	}
	for _, off := range fe.offsets {
		if off >= offset && off < end {
			return true
		}
	}
	return false
}

func (e *ssaEmitter) computeFrameEscapes() frameEscapeInfo {
	var res frameEscapeInfo
	noFrame := make(map[int64]int)
	record := func(v ssa.Value) bool {
		if v == nil || !e.valueDependsOnFrameMemo(v, 0, nil, noFrame) {
			return false
		}
		info := e.analyzeRaw(v, 0)
		if !info.failed && info.base == "frame" && info.index == "" {
			res.offsets = append(res.offsets, info.disp)
			return false
		}
		res.allEscape = true
		return true
	}
	if e.machine != nil {
		for _, eff := range e.machine.Effects[e.fn] {
			if eff.Kind == ssamachine.Store && record(eff.Value) {
				e.clearAnalyzeCache()
				return res
			}
		}
	}
	if e.fn != nil {
		for _, blockID := range e.fn.Blocks {
			block, ok := e.fn.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, id := range block.Insts {
				val, ok := e.getValue(id)
				if !ok || val == nil {
					continue
				}
				if ret, ok := val.(*ssa.Return); ok {
					for _, resultID := range ret.Results {
						if resultVal, ok := e.getValue(resultID); ok && record(resultVal) {
							e.clearAnalyzeCache()
							return res
						}
					}
					continue
				}
				call, ok := val.(*ssa.Call)
				if !ok || len(call.Args) == 0 {
					continue
				}
				for _, argID := range call.Args {
					if argVal, ok := e.getValue(argID); ok && record(argVal) {
						e.clearAnalyzeCache()
						return res
					}
				}
			}
		}
	}
	e.clearAnalyzeCache()
	return res
}

// frameSlotUnsafeToPromote reports whether any direct frame memory effect in
// the current function partially overlaps or exceeds [offset, offset+size).
// Promoting such a slot to a standalone C local would break cross-slot aliasing
// and cause UBSan/ASan out-of-bounds reads or writes on narrow slots.
func (e *ssaEmitter) frameSlotUnsafeToPromote(offset, size int64) bool {
	if size <= 0 || e.machine == nil || e.fn == nil {
		return false
	}
	end := offset + size
	for i := range e.machine.Effects[e.fn] {
		eff := &e.machine.Effects[e.fn][i]
		if eff.Address == nil {
			continue
		}
		info := e.analyzeRaw(eff.Address, 0)
		if info.failed || info.base != "frame" {
			continue
		}
		width := int64(eff.Width / 8)
		if width <= 0 {
			width = 8
		}
		effStart := info.disp
		effEnd := effStart + width
		if effStart < end && effEnd > offset {
			if effStart < offset || effEnd > end {
				e.clearAnalyzeCache()
				return true
			}
		}
	}
	e.clearAnalyzeCache()
	return false
}

// localAt then routes every access in the slot through the variable name.
func (e *ssaEmitter) collectRecoveredLocals() {
	if e.hasAliasedFrameAccess(true) {
		return
	}
	for _, stack := range e.model.RecoveredStack[e.fn.GetId()] {
		if stack == nil || stack.Type == nil {
			continue
		}
		// The settled stack pointer can also be an argument area base.
		// A pointer to a standalone scalar cannot reach neighbouring slots
		// when a later block pushes arguments below it.
		if !stack.Aggregate && e.frame.SP < 0 && stack.Offset == e.frame.SP {
			continue
		}
		slotSize := stack.Size
		if slotSize <= 0 {
			slotSize = stack.Type.SizeBytes()
		}
		if e.frameSlotUnsafeToPromote(stack.Offset, slotSize) {
			continue
		}
		name := e.uniqueLocal(stack.Name)
		e.locals = append(e.locals, &ssaLocal{
			Local:  &Local{Name: name, Base: "frame", Offset: stack.Offset, Size: stack.Size, Type: stack.Type},
			Name:   name,
			Offset: stack.Offset,
		})
	}
}

func (e *ssaEmitter) valueDependsOnFrame(value ssa.Value, depth int, seen map[int64]bool) bool {
	return e.valueDependsOnFrameMemo(value, depth, seen, nil)
}

func (e *ssaEmitter) valueDependsOnFrameMemo(value ssa.Value, depth int, seen map[int64]bool, noFrame map[int64]int) bool {
	if value == nil || depth > 12 {
		return false
	}
	id := value.GetId()
	if seen[id] {
		return false
	}
	if noFrame != nil {
		if minDepth, ok := noFrame[id]; ok && depth >= minDepth {
			return false
		}
	}
	if param, ok := value.(*ssa.Parameter); ok {
		return param.GetName() == "frame"
	}
	if seen == nil {
		seen = make(map[int64]bool, 8)
	}
	seen[id] = true
	if cast, ok := ssa.ToTypeCast(value); ok {
		if inner, ok := e.getValue(cast.Value); ok {
			if e.valueDependsOnFrameMemo(inner, depth+1, seen, noFrame) {
				return true
			}
		}
	}
	if binop, ok := ssa.ToBinOp(value); ok {
		if left, ok := e.getValue(binop.X); ok && e.valueDependsOnFrameMemo(left, depth+1, seen, noFrame) {
			return true
		}
		if right, ok := e.getValue(binop.Y); ok && e.valueDependsOnFrameMemo(right, depth+1, seen, noFrame) {
			return true
		}
	}
	if phi, ok := ssa.ToPhi(value); ok {
		for _, edgeID := range phi.Edge {
			if edge, ok := e.getValue(edgeID); ok && e.valueDependsOnFrameMemo(edge, depth+1, seen, noFrame) {
				return true
			}
		}
	}
	if noFrame != nil {
		if prev, ok := noFrame[id]; !ok || depth < prev {
			noFrame[id] = depth
		}
	}
	return false
}

// A recovered type describes the access. Only the declaration tells us
// whether a generated temporary already has the required pointer type.
func (e *ssaEmitter) declaredPointerMatches(base string, typ *CType) bool {
	if decl := e.declNameTypes[base]; decl != nil {
		return decl.Kind == TypePointer && CTypeName(decl) == CTypeName(typ)
	}
	for _, local := range e.locals {
		if local.Name == base || local.Local.Name == base {
			decl := local.Local.Type
			return decl != nil && decl.Kind == TypePointer && CTypeName(decl) == CTypeName(typ)
		}
	}
	for _, param := range e.params {
		if param.Name == base {
			decl := param.Type
			return decl != nil && decl.Kind == TypePointer && CTypeName(decl) == CTypeName(typ)
		}
	}
	return false
}

// castScalarPointer adds an explicit cast when a recovered pointer type is
// applied to a slot that C declared as an integer. The slot holds the pointer;
// it is not itself a structure variable.
func (e *ssaEmitter) castScalarPointer(base string, typ *CType) string {
	if typ == nil || typ.Kind != TypePointer || typ.Elem == nil || typ.Elem.Kind != TypeStruct {
		return base
	}
	for _, local := range e.locals {
		if local.Name != base && local.Local.Name != base {
			continue
		}
		slot := local.Local.Type
		if slot != nil && slot.Kind == TypePointer {
			return base
		}
		if slot != nil && slot.Kind == TypeStruct {
			// The local holds the aggregate itself, so its address is the
			// pointer the member access needs.
			return "(&" + base + ")"
		}
		return fmt.Sprintf("((%s)(%s))", CTypeName(typ), base)
	}
	if e.namedPointer(base) || e.declaredPointerMatches(base, typ) {
		return base
	}
	// A generated value is declared from its SSA type, which is usually an
	// integer. Cast it at the member access instead of changing a declaration
	// other uses depend on.
	return fmt.Sprintf("((%s)(%s))", CTypeName(typ), base)
}

func (e *ssaEmitter) localAt(offset int64) *ssaLocal {
	for _, local := range e.locals {
		if offset < local.Offset {
			continue
		}
		size := local.Local.Size
		if size <= 0 {
			size = local.Local.Type.SizeBytes()
		}
		if size <= 0 {
			size = 8
		}
		if offset < local.Offset+size {
			return local
		}
	}
	return nil
}

func (e *ssaEmitter) needsSignExtend32Param(name string, param *ssa.Parameter) bool {
	if e.p == nil || (e.p.arch != core.ArchRISCV64 && e.p.arch != core.ArchMIPS64) {
		return false
	}
	if e.model == nil || !e.model.HasDWARF || param == nil {
		return false
	}
	if st := e.cType(param.GetType()); st == nil || (st.Kind != TypeInt && st.Kind != TypeUInt) || st.Bits != 64 {
		return false
	}
	for _, p := range e.params {
		if p != nil && p.Name == name && p.Type != nil && p.Type.Kind == TypeUInt && p.Type.Bits == 32 {
			return true
		}
	}
	return false
}

func (e *ssaEmitter) paramLocal(name string) *ssaLocal {
	for _, param := range e.params {
		if param.Name == name && param.Type != nil && param.Type.Kind == TypePointer {
			return &ssaLocal{Name: name, Local: param}
		}
	}
	return nil
}

func (e *ssaEmitter) collectPointerAliases() {
	if len(e.locals) == 0 {
		return
	}
	type paramPhiCandidate struct {
		phi   *ssa.Phi
		local *ssaLocal
		name  string
	}
	var entryBlockID int64
	if len(e.fn.Blocks) > 0 {
		entryBlockID = e.fn.Blocks[0]
	}
	effectUsed := make(map[int64]bool)
	paramUsedNonEntry := make(map[int64]bool)
	if e.machine != nil {
		for _, eff := range e.machine.Effects[e.fn] {
			if eff.Address != nil {
				effectUsed[eff.Address.GetId()] = true
				if eff.Block != nil && eff.Block.GetId() != entryBlockID {
					paramUsedNonEntry[eff.Address.GetId()] = true
				}
			}
			if eff.Value != nil {
				effectUsed[eff.Value.GetId()] = true
				if eff.Block != nil && eff.Block.GetId() != entryBlockID {
					paramUsedNonEntry[eff.Value.GetId()] = true
				}
			}
		}
	}
	phiHasLiveUse := func(phi *ssa.Phi) bool {
		if phi == nil {
			return false
		}
		if effectUsed[phi.GetId()] {
			return true
		}
		for _, user := range phi.GetUsers() {
			if user == nil {
				continue
			}
			if _, isPhi := ssa.ToPhi(user); isPhi {
				continue
			}
			return true
		}
		return false
	}
	entryInsts := make(map[int64]bool)
	if entryBlockID != 0 {
		if entryBlock, ok := e.fn.GetBasicBlockByID(entryBlockID); ok && entryBlock != nil {
			for _, id := range entryBlock.Insts {
				entryInsts[id] = true
			}
		}
	}
	paramSafeToAlias := func(param *ssa.Parameter) bool {
		if param == nil || paramUsedNonEntry[param.GetId()] {
			return false
		}
		for _, user := range param.GetUsers() {
			if user == nil {
				continue
			}
			if _, isPhi := ssa.ToPhi(user); isPhi {
				continue
			}
			if entryInsts[user.GetId()] {
				continue
			}
			return false
		}
		return true
	}
	paramCandidates := make(map[int64][]paramPhiCandidate)
	for _, blockID := range e.fn.Blocks {
		block, ok := e.fn.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
	phis:
		for _, phiID := range block.Phis {
			phi, ok := e.getValue(phiID)
			if !ok || phi == nil {
				continue
			}
			phiValue, ok := ssa.ToPhi(phi)
			if !ok || phiValue == nil {
				continue
			}
			for _, edgeID := range phiValue.Edge {
				if edgeID != phiID && !pointerCType(e.valueType(edgeID)) {
					continue phis
				}
			}
			for _, edgeID := range phiValue.Edge {
				edge, ok := e.getValue(edgeID)
				if !ok || edge == nil {
					continue
				}
				if param, ok := edge.(*ssa.Parameter); ok {
					if name, ok := e.paramNames[param.GetId()]; ok {
						if local := e.paramLocal(name); local != nil {
							e.setCachedType(phiValue.GetId(), local.Local.Type)
							if e.model.HasDWARF && phiHasLiveUse(phiValue) && paramSafeToAlias(param) && !e.needsSignExtend32Param(name, param) {
								paramCandidates[param.GetId()] = append(paramCandidates[param.GetId()], paramPhiCandidate{
									phi:   phiValue,
									local: local,
									name:  name,
								})
							}
							break
						}
					}
				}
			}
		}
	}
	for _, cands := range paramCandidates {
		// Alias a DWARF pointer parameter to its loop phi only when there is a
		// single live-used phi for that parameter and no direct reads of the
		// parameter outside the entry block, preventing parallel-phi clobbering
		// while preserving readable names such as `head->next`.
		if len(cands) == 1 {
			c := cands[0]
			e.pointerAlias[c.phi.GetId()] = c.local
			e.setValueName(c.phi.GetId(), c.name)
		}
	}
	// Only bind a value to a pointer local when that local is written exactly
	// once in the function and every use of the value occurs in the same block
	// at/after the store (or is the store itself). Without single-def and
	// ordering checks, `p = malloc(); p->x = 1; local = p;` would emit
	// `local->x = 1;` while `local` is still NULL.
	localStoreCount := make(map[*ssaLocal]int)
	for _, effect := range e.machine.Effects[e.fn] {
		if effect.Kind != ssamachine.Store || effect.Address == nil {
			continue
		}
		info := e.analyze(effect.Address, 0)
		if info.failed || info.local == nil || info.disp != info.local.Offset {
			continue
		}
		localStoreCount[info.local]++
	}
	if len(localStoreCount) == 0 {
		return
	}
	instPosInBlock := make(map[int64]int)
	for _, blockID := range e.fn.Blocks {
		blk, ok := e.fn.GetBasicBlockByID(blockID)
		if !ok || blk == nil {
			continue
		}
		for pos, id := range blk.Insts {
			instPosInBlock[id] = pos
		}
	}
	for _, effect := range e.machine.Effects[e.fn] {
		if effect.Kind != ssamachine.Store || effect.Value == nil || effect.Address == nil {
			continue
		}
		info := e.analyze(effect.Address, 0)
		if info.failed || info.local == nil || info.disp != info.local.Offset {
			continue
		}
		if localStoreCount[info.local] != 1 {
			continue
		}
		if info.local.Local.Type == nil || info.local.Local.Type.Kind != TypePointer {
			continue
		}
		if _, param := effect.Value.(*ssa.Parameter); param {
			// A later spill cannot replace reads that precede it.
			continue
		}
		valID := effect.Value.GetId()
		if _, exists := e.pointerAlias[valID]; exists {
			continue
		}
		// Ensure the store occurs immediately upon/after the definition without
		// any dereference of valID preceding the store in the same block.
		storeBlock := effect.Block
		storePos := -1
		if effect.After != nil {
			if pos, ok := instPosInBlock[effect.After.GetId()]; ok {
				storePos = pos
			}
		}
		unsafeOrder := false
		for _, other := range e.machine.Effects[e.fn] {
			if other.Address == nil {
				continue
			}
			if other.Address.GetId() == valID {
				if storeBlock == nil || other.Block == nil || other.Block.GetId() != storeBlock.GetId() {
					if other.Sequence < effect.Sequence {
						unsafeOrder = true
						break
					}
				} else if other.Sequence < effect.Sequence {
					unsafeOrder = true
					break
				}
			}
		}
		if !unsafeOrder && storeBlock != nil && storePos >= 0 {
			for _, user := range effect.Value.GetUsers() {
				if user == nil || user.GetBlock() == nil {
					continue
				}
				if user.GetBlock().GetId() == storeBlock.GetId() {
					if uPos, ok := instPosInBlock[user.GetId()]; ok && uPos <= storePos {
						unsafeOrder = true
						break
					}
				}
			}
		}
		if !unsafeOrder {
			e.pointerAlias[valID] = info.local
		}
	}
}

func (e *ssaEmitter) collectEffects() {
	for i := range e.machine.Effects[e.fn] {
		effect := &e.machine.Effects[e.fn][i]
		if effect.Bytes != nil && effect.Kind == ssamachine.Load {
			if e.byteNames == nil {
				e.byteNames = make(map[*ssamachine.ByteValue]string)
			}
			e.byteNames[effect.Bytes] = e.uniqueLocal(fmt.Sprintf("bytes_%d", len(e.byteNames)+1))
		}
		if effect.Address != nil {
			e.effectUsedIDs[effect.Address.GetId()] = true
		}
		if effect.Value != nil {
			e.effectUsedIDs[effect.Value.GetId()] = true
		}
		if effect.Kind == ssamachine.Load && effect.Result != nil && isLoadMarker(effect.Result) {
			e.loadResultIDs[effect.Result.GetId()] = true
			e.loadResults[effect.Result.GetId()] = effect
		}
		anchor := int64(0)
		if effect.After != nil {
			afterBlk := effect.After.GetBlock()
			if effect.Block == nil || afterBlk == nil || afterBlk.GetId() == effect.Block.GetId() {
				anchor = effect.After.GetId()
			}
		} else if effect.Block != nil {
			// A first instruction has no preceding value. Use the block
			// itself so the access executes only on paths entering it.
			anchor = effect.Block.GetId()
		}
		if anchor == 0 {
			if effect.Block != nil {
				e.blockStartEffects[effect.Block.GetId()] = append(e.blockStartEffects[effect.Block.GetId()], effect)
			} else {
				e.startEffect = append(e.startEffect, effect)
			}
		} else {
			e.effects[anchor] = append(e.effects[anchor], effect)
		}
	}
	e.effectsCollected = true
	e.markOverlappingFrameEffects()
}

// markOverlappingFrameEffects identifies raw __reify_frame accesses whose byte
// intervals overlap another frame access with a different offset, width, or
// type (e.g. 8-byte [frame-32] vs 4-byte [frame-28] or float/int punning).
// Emitting those via memcpy avoids ISO C strict-aliasing UB under -O2.
func (e *ssaEmitter) markOverlappingFrameEffects() {
	if e.machine == nil || e.fn == nil {
		return
	}
	type frameAccess struct {
		eff   *ssamachine.Effect
		start int64
		width int64
		isFP  bool
	}
	effs := e.machine.Effects[e.fn]
	var accesses []frameAccess
	for i := range effs {
		eff := &effs[i]
		if eff.Address == nil {
			continue
		}
		info := e.analyzeRaw(eff.Address, 0)
		if info.failed || info.local != nil || info.base != "frame" || info.index != "" {
			continue
		}
		w := int64(eff.Width / 8)
		if w <= 0 {
			w = 8
		}
		isFP := false
		if eff.Kind == ssamachine.Load && eff.Result != nil && eff.Result.GetType() != nil {
			isFP = strings.Contains(strings.ToLower(eff.Result.GetType().String()), "float")
		} else if eff.Kind == ssamachine.Store && eff.Value != nil && eff.Value.GetType() != nil {
			isFP = strings.Contains(strings.ToLower(eff.Value.GetType().String()), "float")
		}
		accesses = append(accesses, frameAccess{eff: eff, start: info.disp, width: w, isFP: isFP})
	}
	for i := 0; i < len(accesses); i++ {
		a := accesses[i]
		aEnd := a.start + a.width
		for j := i + 1; j < len(accesses); j++ {
			b := accesses[j]
			bEnd := b.start + b.width
			if a.start < bEnd && b.start < aEnd {
				if a.start != b.start || a.width != b.width || a.isFP != b.isFP {
					e.overlappingFrameOps[a.eff] = true
					e.overlappingFrameOps[b.eff] = true
				}
			}
		}
	}
	e.clearAnalyzeCache()
}

// planDeadFrameStores marks direct constant-offset frame stores that no load
// can observe and whose address never escapes. A removed stack frame often
// leaves prologue saves of the frame and link registers behind even though no
// path reloads them; dropping those stores also removes their temporary
// declarations without changing memory semantics.
func (e *ssaEmitter) planDeadFrameStores() {
	if e.machine == nil || e.fn == nil {
		return
	}
	escapes := e.computeFrameEscapes()
	// A fully escaping frame (dynamic offset, whole-object escape) can reach
	// every slot. A specific call argument such as `frame - 0x20` only makes
	// overlapping slots observable; unrelated dead prologue spills stay
	// removable even when a later call receives another frame address.
	if escapes.allEscape {
		return
	}
	type frameSpan struct{ start, end int64 }
	var loads []frameSpan
	for i := range e.machine.Effects[e.fn] {
		eff := &e.machine.Effects[e.fn][i]
		if eff.Address == nil {
			continue
		}
		info := e.analyzeRaw(eff.Address, 0)
		if info.failed {
			if e.valueDependsOnFrameMemo(eff.Address, 0, nil, nil) {
				e.clearAnalyzeCache()
				return
			}
			continue
		}
		if info.base != "frame" {
			continue
		}
		if info.index != "" {
			// A dynamic frame-relative access can alias any slot.
			e.clearAnalyzeCache()
			return
		}
		width := int64(eff.Width / 8)
		if width <= 0 {
			width = 8
		}
		if eff.Kind == ssamachine.Load {
			if eff.Result == nil || !e.deadLoads[eff.Result.GetId()] {
				loads = append(loads, frameSpan{start: info.disp, end: info.disp + width})
			}
		}
	}
	if len(loads) > 1 {
		sort.Slice(loads, func(i, j int) bool { return loads[i].start < loads[j].start })
		merged := loads[:1]
		for _, span := range loads[1:] {
			last := &merged[len(merged)-1]
			if span.start <= last.end {
				if span.end > last.end {
					last.end = span.end
				}
				continue
			}
			merged = append(merged, span)
		}
		loads = merged
	}
	dead := make(map[*ssamachine.Effect]bool)
	for i := range e.machine.Effects[e.fn] {
		eff := &e.machine.Effects[e.fn][i]
		if eff.Kind != ssamachine.Store || eff.Address == nil || eff.Bytes != nil || !e.pureFrameStoreValue(eff.Value, 0, nil) {
			continue
		}
		info := e.analyzeRaw(eff.Address, 0)
		if info.failed || info.base != "frame" || info.index != "" || info.local != nil {
			continue
		}
		width := int64(eff.Width / 8)
		if width <= 0 {
			width = 8
		}
		end := info.disp + width
		if escapes.escapesSlot(info.disp, width) {
			continue
		}
		if len(escapes.offsets) != 0 {
			// An escaping frame pointer may be traversed by its callee, so keep
			// constant local data (strings, zero-initialized buffers) intact for
			// contiguous-store coalescing and callee visibility.
			if _, isConst := ssa.ToConstInst(eff.Value); isConst {
				continue
			}
		}
		observed := false
		if len(loads) != 0 {
			index := sort.Search(len(loads), func(i int) bool { return loads[i].end > info.disp })
			observed = index < len(loads) && loads[index].start < end
		}
		if !observed {
			dead[eff] = true
		}
	}
	e.clearAnalyzeCache()
	if len(dead) != 0 {
		e.deadFrameStores = dead
	}
}

func (e *ssaEmitter) pureFrameStoreValue(value ssa.Value, depth int, seen map[int64]bool) bool {
	if value == nil {
		return true
	}
	if depth > 8 {
		return false
	}
	id := value.GetId()
	if seen != nil && seen[id] {
		return true
	}
	if _, ok := ssa.ToConstInst(value); ok {
		return true
	}
	if _, ok := ssa.ToUndefined(value); ok {
		return true
	}
	if _, ok := value.(*ssa.Parameter); ok {
		return true
	}
	if _, ok := value.(*ssa.Function); ok {
		return true
	}
	if cast, ok := ssa.ToTypeCast(value); ok {
		if seen == nil {
			seen = make(map[int64]bool)
		}
		seen[id] = true
		if inner, ok := e.getValue(cast.Value); ok {
			return e.pureFrameStoreValue(inner, depth+1, seen)
		}
		return false
	}
	return false
}

// detectSavedFramePointerSlot reports whether [frame - pointerSize] holds a
// saved frame pointer (e.g. from `push rbp`) rather than an ordinary stack
// local or spilled argument (such as Clang -O0 leaf functions that allocate
// `sub rsp, N` without `push rbp` and store `p0` at `[rsp + N - 8]`).
func (e *ssaEmitter) detectSavedFramePointerSlot() bool {
	if e.machine == nil || e.p.framePointer == "" {
		return false
	}
	fpName := "entry_" + e.p.framePointer
	sawFPStore := false
	for _, effect := range e.machine.Effects[e.fn] {
		if effect.Kind != ssamachine.Store || effect.Address == nil {
			continue
		}
		addr := e.analyzeRaw(effect.Address, 0)
		if addr.failed || addr.base != "frame" || addr.index != "" || addr.disp != -e.p.pointerSize {
			continue
		}
		val := effect.Value
		for {
			cast, ok := ssa.ToTypeCast(val)
			if !ok {
				break
			}
			inner, ok := e.getValue(cast.Value)
			if !ok || inner == nil {
				break
			}
			val = inner
		}
		if param, ok := val.(*ssa.Parameter); ok && (param.GetName() == fpName || param.GetName() == "frame") {
			sawFPStore = true
		} else {
			return false
		}
	}
	return sawFPStore
}

func (e *ssaEmitter) collectValues() {
	var seenDense []bool
	if e.denseLen > 0 {
		seenDense = make([]bool, e.denseLen)
	}
	var seenSparse map[int64]bool
	queue := make([]int64, 0, len(e.fn.Params)+len(e.fn.Blocks)*4)
	markSeen := func(id int64) bool {
		if off := id - e.denseBase; uint64(off) < uint64(e.denseLen) {
			if seenDense[off] {
				return false
			}
			seenDense[off] = true
			return true
		}
		if seenSparse == nil {
			seenSparse = make(map[int64]bool, 64)
		}
		if seenSparse[id] {
			return false
		}
		seenSparse[id] = true
		return true
	}
	enqueue := func(id int64) {
		if markSeen(id) {
			queue = append(queue, id)
		}
	}

	for _, id := range e.fn.Params {
		e.ensureValueName(id)
		enqueue(id)
	}
	for blockIdx, blockID := range e.fn.Blocks {
		if blockIdx&255 == 0 && e.ctx != nil && e.ctx.Err() != nil {
			return
		}
		block, ok := e.fn.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		e.blocks[blockID] = block
		if len(block.Preds) <= 8 {
			for index, pred := range block.Preds {
				dup := false
				for k := 0; k < index; k++ {
					if block.Preds[k] == pred {
						dup = true
						break
					}
				}
				if dup {
					e.partial = true
					e.diags = append(e.diags, core.Diagnostic{
						Code:    "csource-phi-duplicate-pred",
						Message: fmt.Sprintf("function %s block %s(%d) has duplicate predecessor %d", e.fn.GetName(), block.GetName(), blockID, pred),
					})
				}
			}
		} else {
			predMap := make(map[int64]int, len(block.Preds))
			e.predIndex[blockID] = predMap
			for index, pred := range block.Preds {
				if _, dup := predMap[pred]; dup {
					e.partial = true
					e.diags = append(e.diags, core.Diagnostic{
						Code:    "csource-phi-duplicate-pred",
						Message: fmt.Sprintf("function %s block %s(%d) has duplicate predecessor %d", e.fn.GetName(), block.GetName(), blockID, pred),
					})
					continue
				}
				predMap[pred] = index
			}
		}
		for _, id := range block.Phis {
			e.phiValues[id] = true
			enqueue(id)
		}
		for _, id := range block.Insts {
			if instruction, ok := e.getInst(id); ok {
				if val, ok := instruction.(ssa.Value); ok {
					if off := id - e.denseBase; uint64(off) < uint64(e.denseLen) {
						e.valSlots[off] = val
						e.valSeen[off] = true
					} else {
						e.valCache[id] = val
					}
					enqueue(id)
					switch val.(type) {
					case *ssa.BinOp, *ssa.UnOp, *ssa.TypeCast, *ssa.Call:
						if !e.loadResultIDs[id] && (len(val.GetUsers()) > 0 || e.effectUsedIDs[id]) {
							e.stmtValues[id] = true
						}
					}
				}
			}
		}
	}
	for _, effect := range e.machine.Effects[e.fn] {
		if effect.Value != nil {
			enqueue(effect.Value.GetId())
		}
		if effect.Result != nil {
			enqueue(effect.Result.GetId())
		}
		if effect.Address != nil {
			enqueue(effect.Address.GetId())
		}
	}
	for id := range e.loadResultIDs {
		enqueue(id)
	}
	for id := range e.valueNames {
		enqueue(id)
	}
	for head := 0; head < len(queue); head++ {
		if head&1023 == 0 && e.ctx != nil && e.ctx.Err() != nil {
			return
		}
		id := queue[head]
		value, ok := e.getValue(id)
		if ok && value != nil {
			if param, ok := e.paramNames[id]; ok {
				e.setValueName(id, param)
			} else if value.GetName() == "frame" || value.GetName() == "entry_rsp" {
				e.setValueName(id, "frame")
			}
			for _, operand := range value.GetValues() {
				if operand != nil {
					enqueue(operand.GetId())
				}
			}
		}
	}
	e.collectedIDs = queue
}

func (e *ssaEmitter) ensureValueName(id int64) string {
	if name, ok := e.valueNames[id]; ok {
		return name
	}
	if param, ok := e.paramNames[id]; ok {
		e.setValueName(id, param)
		return param
	}
	if value, ok := e.getValue(id); ok && value != nil {
		if value.GetName() == "frame" || value.GetName() == "entry_rsp" {
			e.setValueName(id, "frame")
			return "frame"
		}
	}
	return "v" + strconv.FormatInt(id, 10)
}

func (e *ssaEmitter) valueName(id int64) string {
	if name := e.valueNames[id]; name != "" {
		return name
	}
	return "v" + strconv.FormatInt(id, 10)
}

// A call can return a pointer while its result is stored as an integer.
// Both the writer and readers must use the type of that declaration.
func (e *ssaEmitter) materializedType(id int64) *CType {
	if typ := e.declNameTypes[e.valueName(id)]; typ != nil {
		return typ
	}
	return e.valueType(id)
}

func (e *ssaEmitter) valueType(id int64) *CType {
	if canonical, ok := e.aliasIDs[id]; ok && canonical != 0 && canonical != id {
		return e.valueType(canonical)
	}
	if pointee, ok := e.derefViews[id]; ok {
		return derefViewType(pointee)
	}
	if e.paramViews[id] {
		return integerViewType()
	}
	if e.pointerViews[id] {
		return voidPointerCType()
	}
	if typ := e.integerViewTypes[id]; typ != nil {
		return typ
	}
	if e.integerViews[id] {
		return integerViewType()
	}
	if name := e.valueName(id); name != "" && e.integerNames[name] {
		return integerViewType()
	}
	if off := id - e.denseBase; uint64(off) < uint64(e.denseLen) {
		if typ := e.typeSlots[off]; typ != nil {
			return typ
		}
		typ := e.recoveredType(id)
		if typ == nil {
			if value, ok := e.getValue(id); ok && value != nil {
				typ = e.cType(value.GetType())
				if local := e.valueLocal(value); local != nil && local.Local.Type != nil {
					typ = local.Local.Type
				} else if e.isPointerUsed32(e.fn, id) && typ != nil && (typ.Kind == TypeUInt || typ.Kind == TypeInt) && typ.Bits <= 32 {
					typ = e.p.pointerType()
				} else if isTemporaryValue(value) && (integerCType(typ) || isVoidPointerCType(typ)) && typ.Size == e.p.pointerSize &&
					(e.stringPhi(value) || e.declaredStringCall(value)) {
					typ = e.bytePointerType()
				} else if isTemporaryValue(value) && integerCType(typ) && e.loadResultIDs[id] {
					typ = unsignedType(8)
				}
			}
		}
		if typ == nil {
			typ = cTypeU64
		}
		e.typeSlots[off] = typ
		return typ
	}
	if e.valueTypes == nil {
		e.valueTypes = make(map[int64]*CType)
	}
	if typ, ok := e.valueTypes[id]; ok {
		return typ
	}
	if typ := e.recoveredType(id); typ != nil {
		e.valueTypes[id] = typ
		return typ
	}
	var typ *CType
	if value, ok := e.getValue(id); ok && value != nil {
		typ = e.cType(value.GetType())
		if local := e.valueLocal(value); local != nil && local.Local.Type != nil {
			typ = local.Local.Type
		} else if isTemporaryValue(value) {
			switch {
			case (integerCType(typ) || isVoidPointerCType(typ)) && typ.Size == e.p.pointerSize && (e.stringPhi(value) || e.declaredStringCall(value)):
				typ = e.bytePointerType()
			case integerCType(typ):
				// LowIR computes every integer in a 64-bit register. Declaring
				// the carrier at that width keeps each operation in 64-bit
				// arithmetic, and the declaration performs the extension that
				// the SSA cast nodes used to spell out. Keep a target alias
				// such as size_t when it already has that unsigned width.
				if carrier := unsignedType(8); !sameCType(typ, carrier) {
					typ = carrier
				}
			}
		}
	}
	if typ == nil {
		typ = cTypeU64
	}
	e.valueTypes[id] = typ
	return typ
}

func (e *ssaEmitter) setCachedType(id int64, typ *CType) {
	if off := id - e.denseBase; uint64(off) < uint64(e.denseLen) {
		e.typeSlots[off] = typ
		return
	}
	if e.valueTypes == nil {
		e.valueTypes = make(map[int64]*CType)
	}
	e.valueTypes[id] = typ
}

func (e *ssaEmitter) lookupCachedType(id int64) *CType {
	if off := id - e.denseBase; uint64(off) < uint64(e.denseLen) {
		if typ := e.typeSlots[off]; typ != nil {
			return typ
		}
	}
	return e.valueTypes[id]
}

// assignmentName is called only after deciding to emit an assignment. Save
// the spelling now: single-use casts may acquire expression text later.
func (e *ssaEmitter) assignmentName(id int64) string {
	name := e.valueName(id)
	if e.written == nil {
		e.written = make(map[int64]string)
	}
	e.written[id] = name
	return name
}

func (e *ssaEmitter) edgeCopyText(phiID int64, incoming ssa.Value) string {
	if incoming == nil {
		return ""
	}
	destination := e.valueType(phiID)
	var text string
	if e.named[incoming.GetId()] {
		text = e.valueName(incoming.GetId())
	} else {
		text = e.assignmentText(incoming, destination)
	}
	from := e.exprCType(incoming)
	// Address arithmetic can render as an integer despite a pointer SSA
	// result. Let assignText apply the width-aware cast for that expression.
	if pointerCType(destination) && integerCType(from) && e.isPointerOperand(incoming) {
		return assignText(destination, from, text)
	}
	return e.copyText(destination, from, text)
}

// A register can render as a string literal, an integer or a pointer.
// Only bridge actual pointer/integer crossings in the generated C.
func (e *ssaEmitter) copyText(to, from *CType, text string) string {
	if e.needsUintptrBridge(to, from) && to.Alias != "uintptr_t" && from.Alias != "uintptr_t" &&
		!isNullPointerLiteral(text) && text != "(void *)(0)" && !alreadyCasted(to, text) {
		return fmt.Sprintf("(%s)(uintptr_t)(%s)", CTypeName(to), text)
	}
	return assignText(to, from, text)
}

func (e *ssaEmitter) valueOrder() []int64 {
	ids := make([]int64, 0, len(e.collectedIDs)+len(e.valueNames)+len(e.loadResultIDs))
	ids = append(ids, e.collectedIDs...)
	for id := range e.loadResultIDs {
		ids = append(ids, id)
	}
	for id := range e.valueNames {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

const (
	maxFrameExtentBytes = int64(256 << 10) // 256 KiB sane stack frame ceiling (safe under 1 MiB Windows + ASan stacks)
	maxFrameAboveBytes  = int64(64 << 10)  // 64 KiB ceiling for caller stack arguments / shadow space above frame
)

// Initialize temporaries at the first top-level assignment. A nested
// assignment never declares a variable needed after that block.
func (e *ssaEmitter) initializeTemps(firstRange int, constructing bool) map[string]bool {
	if !constructing && len(e.typedExterns) == 0 {
		return nil
	}
	body := e.body.String()
	if strings.Contains(body, "goto ") || !constructing && strings.ContainsAny(body, "{}") {
		return nil
	}
	seen := make(map[string]bool)
	locals := make(map[string]bool)
	var edits []textEdit
	pos := 0
	for _, line := range strings.SplitAfter(body, "\n") {
		rest, indent := strings.CutPrefix(line, "    ")
		name, rhs, assign := strings.Cut(rest, " = ")
		_, temp := parseValueName(name)
		if indent && assign && temp && !seen[name] && copyScalar(e.declNameTypes[name]) &&
			!e.isParamName(name) && strings.HasSuffix(rhs, ";\n") && !bodyIdentifiers(rhs)[name] {
			decl := Declare(e.declNameTypes[name], name)
			if len(line)+len(decl)-len(name) <= maxSourceLine {
				edits = append(edits, textEdit{start: pos + 4, end: pos + 4 + len(name), text: decl})
				locals[name] = true
			}
		}
		addIdentifiers(line, seen)
		pos += len(line)
	}
	e.editBody(firstRange, edits)
	return locals
}

// writeTempDeclarations renders temporaries planned by the body pass.
func (e *ssaEmitter) writeTempDeclarations() {
	used := bodyIdentifiers(e.body.String())
	ids := make([]int64, 0, len(e.written))
	for id := range e.written {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	declared := make(map[string]bool, len(ids))
	for name := range e.initializedTemps {
		declared[name] = true
	}
	if e.loopLocals.counter != "" {
		declared[e.loopLocals.counter] = true // scoped to the for statement
	}
	decls := make([]string, 0, len(ids))
	for _, id := range ids {
		name := e.written[id]
		if name == "" || name == "frame" || e.isParamName(name) || declared[name] || !used[name] {
			continue
		}
		declared[name] = true
		typ := e.declaredType(name)
		decl := Declare(typ, name)
		if name == e.loopLocals.zero {
			decl += " = 0"
		}
		decls = append(decls, decl)
	}
	// Safety net: a renderer can spell a name the planning passes never
	// registered, for example an undefined placeholder behind a cast or a load
	// whose statement was dropped. The body is the authority on what is read,
	// so anything it mentions and the declarations do not cover is declared
	// here. Keep these names after the planned declarations, in SSA ID
	// order, so map iteration cannot change the output or its wrapping.
	type fallbackName struct {
		id   int64
		name string
	}
	var fallback []fallbackName
	for name := range used {
		if declared[name] || name == "frame" || e.isParamName(name) {
			continue
		}
		if id, ok := parseValueName(name); ok {
			fallback = append(fallback, fallbackName{id, name})
		}
	}
	sort.Slice(fallback, func(i, j int) bool {
		if fallback[i].id == fallback[j].id {
			return fallback[i].name < fallback[j].name
		}
		return fallback[i].id < fallback[j].id
	})
	for _, entry := range fallback {
		name := entry.name
		value, ok := e.fn.GetValueById(entry.id)
		if !ok || value == nil {
			continue
		}
		switch value.(type) {
		case *ssa.Function, *ssa.ExternLib:
			continue
		}
		declared[name] = true
		decls = append(decls, Declare(e.declNameTypes[name], name))
	}
	for _, input := range e.missingArgs {
		if used[input.Name] && !declared[input.Name] {
			declared[input.Name] = true
			decls = append(decls, "extern "+Declare(input.Type, input.Name))
		}
	}
	decls = append(decls, e.edgeTemps...)
	for _, declaration := range declarationLines(decls) {
		for _, line := range wrapStatement("    " + declaration) {
			e.out.WriteString(line)
			e.out.WriteString("\n")
		}
	}
}

func bodyIdentifiers(body string) map[string]bool {
	names := make(map[string]bool)
	addIdentifiers(body, names)
	return names
}

func addIdentifiers(body string, names map[string]bool) {
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c != '_' && !(c >= 'a' && c <= 'z') && !(c >= 'A' && c <= 'Z') {
			continue
		}
		start := i
		for i+1 < len(body) {
			n := body[i+1]
			if n != '_' && !(n >= 'a' && n <= 'z') && !(n >= 'A' && n <= 'Z') && !(n >= '0' && n <= '9') {
				break
			}
			i++
		}
		names[body[start:i+1]] = true
	}
}

func parseValueName(name string) (int64, bool) {
	if len(name) < 2 || name[0] != 'v' {
		return 0, false
	}
	for _, digit := range name[1:] {
		if digit < '0' || digit > '9' {
			return 0, false
		}
	}
	id, err := strconv.ParseInt(name[1:], 10, 64)
	if err != nil {
		return 0, false
	}
	return id, true
}

func stripUint64OuterCast(expr string) string {
	expr = strings.TrimSpace(expr)
	for {
		const pfx = "(uint64_t)("
		if !strings.HasPrefix(expr, pfx) || !strings.HasSuffix(expr, ")") {
			return expr
		}
		expr = expr[len(pfx) : len(expr)-1]
	}
}

var directJoinReturnPattern = regexp.MustCompile(`(?m)^    if \((.+)\) \{\n        (v[0-9]+) = ([^\n]+);\n    \} else \{\n        (v[0-9]+) = ([^\n]+);\n    \}\n    return (v[0-9]+);`)

func directJoinReturnEdits(body string) []textEdit {
	return directJoinReturnEditsWithTypes(body, nil, nil)
}

func (e *ssaEmitter) directJoinReturnEdits(body string) []textEdit {
	lookup := func(name string) *CType { return e.declaredType(name) }
	ret, _, _ := e.signature(e.fn)
	return directJoinReturnEditsWithTypes(body, lookup, ret)
}

// directJoinReturnEditsWithTypes folds a join that only assigns a return
// temporary on both arms. Strip the uint64 carrier cast only when the source
// type is actually integer or can be routed through the pointer-bits macro.
func directJoinReturnEditsWithTypes(body string, lookup func(string) *CType, ret *CType) []textEdit {
	// Most functions have no matching tail. Avoid a multiline regexp
	// over the whole body when either required delimiter is absent.
	if !strings.Contains(body, ";\n    }\n    return v") || !strings.Contains(body, ";\n    } else {\n        v") {
		return nil
	}
	matches := directJoinReturnPattern.FindAllStringSubmatchIndex(body, -1)
	if len(matches) == 0 {
		return nil
	}
	joinExpr := func(raw string) string {
		raw = strings.TrimSpace(raw)
		stripped := stripUint64OuterCast(raw)
		hadCast := stripped != raw
		pointerBits := func(expr string) (string, bool) {
			if ret == nil || ret.Kind != TypeUInt || ret.Bits != 64 || ret.Alias != "" {
				return "", false
			}
			return "__reify_ptr_bits(" + expr + ")", true
		}
		if validIdentifier(stripped) {
			if lookup != nil {
				if decl := lookup(stripped); decl != nil {
					if pointerCType(decl) {
						if text, ok := pointerBits(stripped); ok {
							return text
						}
						if ret != nil {
							return assignText(ret, decl, stripped)
						}
					} else if ret != nil && hadCast {
						return assignText(ret, decl, stripped)
					}
				}
			}
		} else if hadCast && isPointerExprText(stripped) {
			if text, ok := pointerBits(stripped); ok {
				return text
			}
		}
		if hadCast {
			return raw
		}
		return stripped
	}
	var edits []textEdit
	for _, m := range matches {
		name := body[m[4]:m[5]]
		if body[m[8]:m[9]] != name || body[m[12]:m[13]] != name {
			continue
		}
		if strings.Count(body, name) != 3 {
			continue
		}
		cond := body[m[2]:m[3]]
		expr1 := joinExpr(body[m[6]:m[7]])
		expr2 := joinExpr(body[m[10]:m[11]])
		replacement := "    if (" + cond + ") {\n        return " + expr1 + ";\n    }\n    return " + expr2 + ";"
		edits = append(edits, textEdit{start: m[0], end: m[1], text: replacement})
	}
	return edits
}

// Revisit frame addresses after phi coalescing. It can reveal a wider
// access to what appeared to be a single narrow scalar during recovery.
func (e *ssaEmitter) planFrame() {
	e.resetAddrCache()
	size := int64(64)
	if e.frame.SP < 0 {
		size = -e.frame.SP + 64
	}
	var raw map[*ssaLocal]bool
	for _, effect := range e.machine.Effects[e.fn] {
		info := e.analyzeRaw(effect.Address, 0)
		if info.failed || info.base != "frame" {
			continue
		}
		e.frameUsed = true
		if info.disp >= 0 {
			continue
		}
		if want := -info.disp + 32; want > size {
			size = want
		}
		if e.model.HasDWARF || info.index != "" || effect.Width == 0 {
			continue
		}
		end := info.disp + (int64(effect.Width)+7)/8
		for _, local := range e.locals {
			width := local.Local.Size
			if width <= 0 || end <= local.Offset || info.disp >= local.Offset+width {
				continue
			}
			if info.disp == local.Offset && int64(effect.Width) == 8*width {
				continue
			}
			// Preserve typed aggregates. Partial and overlapping scalar
			// reads and writes must all refer to the same backing bytes.
			if copyScalar(local.Local.Type) {
				if raw == nil {
					raw = make(map[*ssaLocal]bool)
				}
				raw[local] = true
			}
		}
	}
	if len(raw) != 0 {
		kept := e.locals[:0]
		for _, local := range e.locals {
			if !raw[local] {
				kept = append(kept, local)
			}
		}
		e.locals = kept
		for id, local := range e.pointerAlias {
			if raw[local] {
				delete(e.pointerAlias, id)
			}
		}
		e.resetAddrCache()
	}
	e.frameSize = (size + 15) &^ 15
}

func (e *ssaEmitter) frameExtents() (below, above int64) {
	below = int64(64)
	above = int64(64) // reserve Win64 shadow/home space and positive stack slots above frame
	if e.frame.SP < 0 && e.frame.SP > -maxFrameExtentBytes {
		below = -e.frame.SP + 64
	}
	updateDisp := func(disp, pad int64) {
		if disp < 0 {
			// Ignore absurd/wrapped negative displacements (e.g. sentinel or
			// pointer-difference arithmetic) instead of inflating the stack frame.
			if disp <= -maxFrameExtentBytes {
				return
			}
			if want := -disp + pad; want > below {
				below = want
			}
		} else {
			if disp >= maxFrameAboveBytes {
				return
			}
			if want := disp + pad; want > above {
				above = want
			}
		}
	}
	update := func(effect *ssamachine.Effect) {
		if effect == nil || effect.Address == nil {
			return
		}
		info := e.analyze(effect.Address, 0)
		if info.base != "frame" {
			return
		}
		pad := int64(effect.Width/8) + 64
		if pad < 64 {
			pad = 64
		}
		if info.index != "" {
			extra := int64(256)
			if info.stride > 0 && info.stride*32 > extra {
				extra = info.stride * 32
			}
			if extra > 65536 {
				extra = 65536
			}
			pad += extra
		}
		updateDisp(info.disp, pad)
	}
	count := 0
	for _, effects := range e.effects {
		for _, effect := range effects {
			if count&255 == 0 && e.ctx != nil && e.ctx.Err() != nil {
				return 0, 0
			}
			count++
			update(effect)
		}
	}
	for _, effects := range e.blockStartEffects {
		for _, effect := range effects {
			if count&255 == 0 && e.ctx != nil && e.ctx.Err() != nil {
				return 0, 0
			}
			count++
			update(effect)
		}
	}
	for _, effect := range e.startEffect {
		update(effect)
	}
	if e.machine != nil && e.fn != nil {
		effs := e.machine.Effects[e.fn]
		for i := range effs {
			if i&255 == 0 && e.ctx != nil && e.ctx.Err() != nil {
				return 0, 0
			}
			update(&effs[i])
		}
	}
	for _, local := range e.locals {
		if local == nil {
			continue
		}
		sz := local.Local.Size
		if sz <= 0 && local.Local.Type != nil {
			sz = local.Local.Type.SizeBytes()
		}
		updateDisp(local.Offset, sz+64)
	}
	if e.fn != nil && e.model != nil {
		for _, stack := range e.model.RecoveredStack[e.fn.GetId()] {
			if stack == nil {
				continue
			}
			sz := stack.Size
			if sz <= 0 && stack.Type != nil {
				sz = stack.Type.SizeBytes()
			}
			updateDisp(stack.Offset, sz+64)
		}
	}
	if e.fn != nil {
		for idx, blockID := range e.fn.Blocks {
			if idx&255 == 0 && e.ctx != nil && e.ctx.Err() != nil {
				break
			}
			block, ok := e.getBlock(blockID)
			if !ok || block == nil {
				continue
			}
			for _, id := range block.Insts {
				val, ok := e.getValue(id)
				if !ok || val == nil {
					continue
				}
				if call, ok := val.(*ssa.Call); ok && len(call.Args) > 0 {
					for _, argID := range call.Args {
						if argVal, ok := e.getValue(argID); ok && argVal != nil {
							info := e.analyze(argVal, 0)
							if !info.failed && info.base == "frame" {
								// A frame pointer passed to a callee may index an entire
								// stack-allocated array or struct; reserve generous headroom.
								updateDisp(info.disp, 256)
							}
						}
					}
					continue
				}
				// Also inspect pointer-typed address computations derived from frame
				// (e.g. loop-carried pointers or struct base pointers).
				if isPointerSSA(val.GetType()) {
					info := e.analyze(val, 0)
					if !info.failed && info.base == "frame" {
						updateDisp(info.disp, 128)
					}
				}
			}
		}
	}
	if below > maxFrameExtentBytes {
		below = maxFrameExtentBytes
	}
	if above > maxFrameAboveBytes {
		above = maxFrameAboveBytes
	}
	return (below + 15) &^ 15, (above + 15) &^ 15
}

func (e *ssaEmitter) uniqueLocal(name string) string {
	if cKeywords[name] {
		name = "loc_" + name
	}
	if count := e.names[name]; count > 0 {
		e.names[name] = count + 1
		return fmt.Sprintf("%s_%d", name, count)
	}
	e.names[name] = 1
	return name
}

func (e *ssaEmitter) block(block *ssa.BasicBlock) {
	e.activeStorePlan = e.buildBlockStoreCoalescePlan(block)
	defer func() { e.activeStorePlan = nil }()
	e.out.WriteString("L_")
	e.out.WriteString(sanitize(block.GetName()))
	e.out.WriteString(": ;\n")
	// Emit block-less entry effects once at function entry, and emit each
	// block's own unanchored effects strictly at the head of that block so a
	// conditional store (`if (p) *p = v;`) is never hoisted past its guard.
	if !e.startEmitted {
		for _, effect := range e.startEffect {
			e.effect(effect)
		}
		e.startEmitted = true
	}
	for _, effect := range e.blockStartEffects[block.GetId()] {
		e.effect(effect)
	}
	terminatedByBranchExit := false
	for _, id := range block.Insts {
		if e.ctx.Err() != nil {
			return
		}
		instruction, ok := e.getInst(id)
		if !ok || instruction == nil {
			continue
		}
		e.lineNotes = e.lineNotes[:0]
		start := e.out.Len()
		switch inst := instruction.(type) {
		case *ssa.If:
			e.emitEffects(id)
			e.branch(block, inst)
		case *ssa.Jump:
			e.emitEffects(id)
			e.jump(block, inst)
		case *ssa.Switch:
			e.emitEffects(id)
			e.emitSwitch(block, inst)
		case *ssa.Return:
			if terminatedByBranchExit {
				e.flushLineNotes()
				continue
			}
			e.emitEffects(id)
			e.returnValue(inst)
		case ssa.Value:
			e.emitValue(inst)
			e.emitEffects(id)
			if call, okCall := inst.(*ssa.Call); okCall {
				if callee, okCallee := e.getValue(call.Method); okCallee && callee != nil {
					cn := callee.GetName()
					if cn == "__reify_external_branch" || cn == "__reify_unresolved_branch" {
						terminatedByBranchExit = true
					}
				}
			}
		default:
			e.emitEffects(id)
		}
		e.flushLineNotes()
		e.markSource(start, e.out.Len(), id)
	}
	if terminatedByBranchExit {
		return
	}
	if e.signatureReturnVoid() {
		e.out.WriteString("    return;\n")
	} else {
		e.out.WriteString("    return 0;\n")
	}
}

// A single machine division produces both results. Once its quotient
// has been emitted, evaluating an unused remainder repeats the same trap.
// Without a common machine origin, keep both operations.
func (e *ssaEmitter) pairedDeadRemainder(quot *ssa.BinOp, next int64) bool {
	if len(e.live[next]) != 0 {
		return false
	}
	a, b := e.machine.InstructionSource[quot.GetId()], e.machine.InstructionSource[next]
	if a.ID == 0 || b.ID == 0 || a.Size == 0 || a.Address != b.Address || a.Size != b.Size {
		return false
	}
	v, _ := e.fn.GetValueById(next)
	rem, ok := ssa.ToBinOp(v)
	return ok && rem.Op == ssa.OpMod && quot.X == rem.X && quot.Y == rem.Y
}

// flushHoisted emits the computations value numbering moved into this block.
// They run before the block transfer, after every operand they read.
func (e *ssaEmitter) flushHoisted(block *ssa.BasicBlock) {
	values := e.hoisted[block.GetId()]
	if len(values) == 0 {
		return
	}
	// Each rendering of the body visits this block once. Keep its plan
	// for later renderings, which must emit these definitions again.
	sort.Slice(values, func(i, j int) bool { return (*values[i]).GetId() < (*values[j]).GetId() })
	for _, pointer := range values {
		value := *pointer
		id := value.GetId()
		if !e.named[id] {
			// Every reader was folded away after the hoist was planned.
			continue
		}
		expression := e.definitionText(value, e.valueType(id))
		if expression == "" {
			continue
		}
		if cached, ok := e.cachedExpression(expression, e.valueType(id)); ok {
			expression = cached
		}
		e.writeStatement(fmt.Sprintf("    %s = %s;", e.assignmentName(id), assignText(e.valueType(id), e.definitionCType(value), expression)))
		e.rememberExpression(expression, value)
	}
}

func (e *ssaEmitter) emitValue(value ssa.Value) bool {
	id := value.GetId()
	if _, ok := value.(*ssa.ConstInst); ok {
		return false
	}
	if _, ok := value.(*ssa.Phi); ok {
		return false
	}
	if _, ok := value.(*ssa.Parameter); ok {
		return false
	}
	if _, ok := value.(*ssa.Undefined); ok {
		return false
	}
	if e.loadResultIDs[id] {
		return false
	}
	if e.inlineIDs[id] {
		// The value renders at its single use; no statement or declaration.
		// The line that receives the text still names this instruction.
		if _, call := value.(*ssa.Call); call {
			e.pendingSource = append(e.pendingSource, id)
		}
		return false
	}
	if e.bareCalls[id] {
		if call, ok := value.(*ssa.Call); ok {
			if text := e.call(call); text != "" {
				e.writeStatement("    " + text + ";")
			}
		}
		return false
	}
	if len(e.live[id]) == 0 {
		if !expressionTraps(value) {
			return false
		}
		// Keep the operation at its original site without creating a
		// temporary for an unused quotient or remainder.
		if expr := e.definitionText(value, e.valueType(id)); expr != "" {
			e.writeStatement("    (void)(" + stripOuterParens(expr) + ");")
		}
		return false
	}
	if _, aliased := e.aliasIDs[id]; aliased {
		// Value numbering folded this computation onto an earlier value.
		return false
	}
	if e.hoistedIDs[id] {
		// The statement is emitted at the common dominator instead.
		return false
	}
	var expression string
	if call, ok := value.(*ssa.Call); ok {
		// The call text has the callee's return type, which can be a
		// structure pointer even when the SSA names an integer carrier.
		expression = assignText(e.materializedType(id), e.callReturnCType(call), e.call(call))
		if jump := e.phiCallOrigins[id]; jump != 0 {
			e.pendingSource = append(e.pendingSource, jump)
		}
	} else {
		dstType, fromType := e.valueType(id), e.definitionCType(value)
		expression = e.definitionText(value, dstType)
		if _, isBinOp := value.(*ssa.BinOp); isBinOp && dstType != nil && dstType.Kind == TypePointer &&
			fromType != nil && fromType.Kind == TypePointer && expression != "" &&
			!isPointerExprText(expression) && !strings.Contains(expression, " ? ") && !e.pointerArithmeticText(expression) {
			// The recovery path typed this arithmetic as a pointer while the
			// operands rendered as integers; add the conversion the C
			// assignment needs.
			fromType = unsignedType(8)
		}
		expression = assignText(dstType, fromType, expression)
	}
	if expression == "" {
		return false
	}
	if _, call := value.(*ssa.Call); !call && !expressionTraps(value) {
		if cached, ok := e.cachedExpression(expression, e.valueType(id)); ok {
			expression = cached
		}
		e.rememberExpression(expression, value)
	}
	e.writeStatement(fmt.Sprintf("    %s = %s;", e.assignmentName(id), expression))
	return true
}

// A scalar copy consumes two effects. Return the second anchor so the
// block still visits its SSA value but does not repeat the store.
func (e *ssaEmitter) emitEffects(id int64, following ...[]int64) int64 {
	effects := e.effects[id]
	if len(effects) == 1 && effects[0].Kind == ssamachine.Load {
		var next []int64
		if len(following) > 0 {
			next = following[0]
		}
		if store := e.emitScalarMove(effects[0], next); store != 0 {
			return store
		}
	}
	for _, effect := range effects {
		e.effect(effect)
	}
	return 0
}

func (e *ssaEmitter) emitUnresolvedBranch(indent, reason string) {
	e.usedBranchExits = true
	e.partial = true
	fnName := ""
	if e.fn != nil {
		fnName = e.fn.GetName()
	}
	e.diags = append(e.diags, core.Diagnostic{
		Code:    "csource-unresolved-branch",
		Message: fmt.Sprintf("function %s has unresolved branch (%s)", fnName, reason),
	})
	fmt.Fprintf(&e.out, "%s__reify_unresolved_branch(%s);\n", indent, strconv.Quote(reason))
}

func (e *ssaEmitter) branch(block *ssa.BasicBlock, instruction *ssa.If) {
	condition, ok := e.getValue(instruction.Cond)
	if !ok || condition == nil {
		e.emitUnresolvedBranch("    ", "missing-condition")
		return
	}
	trueBlock, _ := e.getBlock(instruction.True)
	falseBlock, _ := e.getBlock(instruction.False)
	if instruction.True == instruction.False {
		e.edge(block, trueBlock)
		return
	}
	if b, okConst := e.evalConstBool(condition, 0); okConst {
		if b {
			e.edge(block, trueBlock)
		} else {
			e.edge(block, falseBlock)
		}
		return
	}
	fmt.Fprintf(&e.out, "    if (%s) {\n", conditionTextForParens(e.expression(condition)))
	e.edge(block, trueBlock)
	e.out.WriteString("    } else {\n")
	e.edge(block, falseBlock)
	e.out.WriteString("    }\n")
}

func (e *ssaEmitter) jump(block *ssa.BasicBlock, instruction *ssa.Jump) {
	target, _ := e.getBlock(instruction.To)
	e.edge(block, target)
}

func (e *ssaEmitter) emitSwitch(block *ssa.BasicBlock, instruction *ssa.Switch) {
	cond, ok := e.getValue(instruction.Cond)
	if !ok || cond == nil {
		e.out.WriteString("    return 0;\n")
		return
	}
	fmt.Fprintf(&e.out, "    switch ((uint64_t)(%s)) {\n", e.expression(cond))
	type switchGroup struct {
		destID int64
		cases  []uint64
	}
	groups := make([]switchGroup, 0, len(instruction.Label))
	groupIdx := make(map[int64]int, len(instruction.Label))
	for _, lbl := range instruction.Label {
		val, ok := e.getValue(lbl.Value)
		if !ok || val == nil {
			continue
		}
		cval, ok := constInt(val)
		if !ok {
			continue
		}
		if idx, exists := groupIdx[lbl.Dest]; exists {
			groups[idx].cases = append(groups[idx].cases, uint64(cval))
		} else {
			groupIdx[lbl.Dest] = len(groups)
			groups = append(groups, switchGroup{destID: lbl.Dest, cases: []uint64{uint64(cval)}})
		}
	}
	var numBuf [24]byte
	for _, g := range groups {
		for _, cv := range g.cases {
			e.out.WriteString("    case ")
			e.out.Write(strconv.AppendUint(numBuf[:0], cv, 10))
			e.out.WriteString("ULL:\n")
		}
		destBlock, _ := e.getBlock(g.destID)
		e.edge(block, destBlock)
	}
	e.out.WriteString("    default:\n")
	e.edge(block, instruction.DefaultBlock)
	e.out.WriteString("    }\n")
}

func (e *ssaEmitter) edge(from, to *ssa.BasicBlock) {
	if to == nil {
		reason := "missing-target"
		if from != nil {
			reason = fmt.Sprintf("missing-target-from-%s", from.GetName())
		}
		e.emitUnresolvedBranch("        ", reason)
		return
	}
	if from == nil || to == nil || len(to.Phis) == 0 {
		return
	}
	var copies []phiCopy
	index, ok := e.lookupPredIndex(to, from.GetId())
	if !ok && len(to.Phis) > 0 {
		e.partial = true
		e.diags = append(e.diags, core.Diagnostic{
			Code:    "csource-phi-missing-pred",
			Message: fmt.Sprintf("function %s edge %s -> %s not found in target Preds", e.fn.GetName(), from.GetName(), to.GetName()),
		})
		e.emitUnresolvedBranch("        ", fmt.Sprintf("phi-missing-pred-%s-to-%s", from.GetName(), to.GetName()))
		return
	}
	if ok {
		for _, phiID := range to.Phis {
			value, ok := e.getValue(phiID)
			if !ok || value == nil {
				e.partial = true
				e.diags = append(e.diags, core.Diagnostic{
					Code:    "csource-phi-missing-value",
					Message: fmt.Sprintf("function %s block %s missing phi value %d", e.fn.GetName(), to.GetName(), phiID),
				})
				e.emitUnresolvedBranch("        ", fmt.Sprintf("phi-missing-%d", phiID))
				return
			}
			phi, ok := value.(*ssa.Phi)
			if !ok {
				continue
			}
			if index < 0 || index >= len(phi.Edge) {
				e.partial = true
				e.diags = append(e.diags, core.Diagnostic{
					Code:    "csource-phi-edge-mismatch",
					Message: fmt.Sprintf("function %s block %s phi %s(%d) has %d edges for pred %s (slot %d)", e.fn.GetName(), to.GetName(), phi.GetName(), phiID, len(phi.Edge), from.GetName(), index),
				})
				e.emitUnresolvedBranch("        ", fmt.Sprintf("phi-edge-mismatch-%s", phi.GetName()))
				return
			}
			incoming, ok := e.getValue(phi.Edge[index])
			if !ok || incoming == nil {
				e.partial = true
				e.diags = append(e.diags, core.Diagnostic{
					Code:    "csource-phi-missing-value",
					Message: fmt.Sprintf("function %s block %s phi %s(%d) edge[%d] value %d missing", e.fn.GetName(), to.GetName(), phi.GetName(), phiID, index, phi.Edge[index]),
				})
				e.emitUnresolvedBranch("        ", fmt.Sprintf("phi-missing-edge-%s", phi.GetName()))
				return
			}
			if e.deadPhis[phiID] {
				continue
			}
			lhs := e.valueName(phiID)
			phiType := e.valueType(phiID)
			isVec := phiType != nil && phiType.Kind == TypeVec128
			expr := e.expression(incoming)
			if isVec {
				e.hasVec128 = true
				expr = e.coerceExprToVec128(incoming, expr)
			} else if e.isVec128Value(incoming) {
				expr = fmt.Sprintf("((%s).u64[0])", expr)
			} else {
				expr = e.edgeCopyText(phiID, incoming)
				if cached, ok := e.cachedExpression(expr, phiType); ok {
					expr = cached
				}
			}
			if selfCastText(expr, lhs) {
				// The phi copies itself on this path; the assignment says
				// nothing and C would only read it back.
				continue
			}
			copies = append(copies, phiCopy{
				lhs:   e.assignmentName(phiID),
				typ:   CTypeName(phiType),
				expr:  expr,
				isVec: isVec,
			})
		}
	}
	if len(copies) == 1 {
		c := copies[0]
		e.writeStatement(fmt.Sprintf("        %s = %s;", c.lhs, c.expr))
	} else if len(copies) > 1 {
		simple := true
		for _, c := range copies {
			if c.isVec {
				simple = false
				break
			}
		}
		if simple {
			moves := make([]edgeMove, 0, len(copies))
			for _, c := range copies {
				moves = append(moves, edgeMove{dst: c.lhs, rhs: c.expr})
			}
			for _, line := range e.parallelCopies(moves) {
				e.writeStatement("        " + line)
			}
		} else {
			// SSA phi nodes execute in parallel. Stage all right-hand sides into
			// block-scoped temporaries before writing any destination so a cyclic
			// or dependent update (e.g., a, b = b, a % b) never reads a clobbered value.
			e.out.WriteString("        {\n")
			for i, c := range copies {
				e.writeStatement(fmt.Sprintf("            %s __phi_%d = %s;", c.typ, i, c.expr))
			}
			for i, c := range copies {
				e.writeStatement(fmt.Sprintf("            %s = __phi_%d;", c.lhs, i))
			}
			e.out.WriteString("        }\n")
		}
	}
	e.writeStatement(fmt.Sprintf("        goto L_%s;", sanitize(to.GetName())))
}

// selfCastText reports an assignment whose value is the destination itself,
// possibly behind a cast: `v = (T)(v)`.
func selfCastText(text, name string) bool {
	if text == name {
		return true
	}
	for {
		open := strings.Index(text, ")(")
		if open < 0 || !strings.HasPrefix(text, "(") {
			return false
		}
		if text[open+2:len(text)-1] != name || !strings.HasSuffix(text, ")") {
			return false
		}
		return true
	}
}

func (e *ssaEmitter) implicitReturnValue() string {
	ret, _, _ := e.signature(e.fn)
	if ret != nil && ret.Kind == TypeVec128 {
		return "__reify_v128_zero()"
	}
	return "0"
}

func (e *ssaEmitter) returnValue(instruction *ssa.Return) {
	savedInReturn := e.inReturn
	e.inReturn = true
	defer func() { e.inReturn = savedInReturn }()
	if e.signatureReturnVoid() {
		e.out.WriteString("    return;\n")
		return
	}
	ret, _, _ := e.signature(e.fn)
	if len(instruction.Results) == 0 {
		if e.signatureReturnVoid() {
			e.out.WriteString("    return;\n")
		} else {
			e.out.WriteString("    return " + e.implicitReturnValue() + ";\n")
		}
		return
	}
	value, ok := e.fn.GetValueById(instruction.Results[0])
	if !ok || value == nil {
		e.out.WriteString("    return " + e.implicitReturnValue() + ";\n")
		return
	}
	text := e.assignmentText(value, ret)
	if e.isVec128Value(value) {
		if ret.Kind == TypeFloat {
			if ret.Bits == 32 {
				e.out.WriteString("    return ((" + text + ").f32[0]);\n")
			} else {
				e.out.WriteString("    return ((" + text + ").f64[0]);\n")
			}
		} else if ret.Kind == TypePointer {
			e.out.WriteString("    return " + assignText(ret, unsignedType(8), "("+text+").u64[0]") + ";\n")
		} else if ret.Kind == TypeVec128 {
			e.out.WriteString("    return " + text + ";\n")
		} else {
			e.out.WriteString("    return (" + CTypeName(ret) + ")((" + text + ").u64[0]);\n")
		}
		return
	}
	if ret.Kind == TypeStruct || ret.Kind == TypeArray {
		e.writeStatement("    return " + text + ";")
	} else if ret.Kind == TypeFloat {
		valType := e.valueType(value.GetId())
		if valType != nil && valType.Kind == TypePointer {
			if ret.Bits == 32 {
				e.out.WriteString("    return ((union { float f; uint32_t u; }){ .u = (uint32_t)(uintptr_t)(" + text + ") }).f;\n")
			} else {
				e.out.WriteString("    return ((union { double d; uint64_t u; }){ .u = (uint64_t)(uintptr_t)(" + text + ") }).d;\n")
			}
		} else {
			e.out.WriteString("    return (" + CTypeName(ret) + ")(" + text + ");\n")
		}
	} else if ret.Kind == TypePointer {
		valType := e.valueType(value.GetId())
		if valType == nil {
			valType = e.cType(value.GetType())
		}
		if valType != nil && valType.Kind == TypeFloat {
			if valType.Bits == 32 {
				e.out.WriteString("    return (" + CTypeName(ret) + ")(uintptr_t)(((union { float f; uint32_t u; }){ .f = (float)(" + text + ") }).u);\n")
			} else {
				e.out.WriteString("    return (" + CTypeName(ret) + ")(uintptr_t)(((union { double d; uint64_t u; }){ .d = (double)(" + text + ") }).u);\n")
			}
		} else {
			from := e.exprCType(value)
			simple := false
			if validIdentifier(text) {
				if decl := e.declaredType(text); decl != nil && pointerCType(decl) {
					from = decl
					simple = true
				}
			} else if strings.HasPrefix(text, "(frame") {
				from = e.bytePointerType()
				simple = true
			} else if isPointerExprText(text) {
				simple = true
			}
			if simple {
				e.writeStatement("    return " + assignText(ret, from, text) + ";")
			} else {
				e.out.WriteString("    return (" + CTypeName(ret) + ")(uintptr_t)(" + text + ");\n")
			}
		}
	} else {
		from := e.exprCType(value)
		if integerCType(ret) && (from == nil || !pointerCType(from)) && validIdentifier(text) {
			if decl := e.declaredType(text); decl != nil && pointerCType(decl) {
				from = decl
			} else if vt := e.valueType(value.GetId()); vt != nil && pointerCType(vt) {
				from = vt
			}
		}
		e.writeStatement("    return " + assignText(ret, from, text) + ";")
	}
}

func (e *ssaEmitter) signatureReturnVoid() bool {
	ret, _, _ := e.signature(e.fn)
	return ret.Kind == TypeVoid
}

func (e *ssaEmitter) expression(value ssa.Value) string {
	return e.operandExpression(value, 0)
}

func (e *ssaEmitter) expressionWithUnfold(value ssa.Value, unfold []int64) string {
	saved := e.unfoldPureIDs
	e.unfoldPureIDs = unfold
	defer func() { e.unfoldPureIDs = saved }()
	return e.operandExpression(value, 0)
}

func containsInt64(ids []int64, target int64) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
}

func (e *ssaEmitter) operandExpression(value ssa.Value, depth int) string {
	if value == nil {
		return "0"
	}
	id := value.GetId()
	unfolding := len(e.unfoldPureIDs) > 0 && depth <= 12 && containsInt64(e.unfoldPureIDs, id)
	if unfolding {
		return e.expandExpression(value, depth)
	}
	return e.expressionAt(value, depth)
}

func isStringLiteral(text string) bool {
	return len(text) >= 2 && text[0] == '"' && text[len(text)-1] == '"'
}

func (e *ssaEmitter) expressionAt(value ssa.Value, depth int) string {
	if e.readsComputedName(value) {
		return e.valueName(value.GetId())
	}
	return e.expandExpression(value, depth)
}

func (e *ssaEmitter) readsComputedName(value ssa.Value) bool {
	switch value.(type) {
	case *ssa.BinOp, *ssa.UnOp, *ssa.TypeCast:
		id := value.GetId()
		return e.named[id] && !e.inlineIDs[id] && e.aliasIDs[id] == 0
	}
	return false
}

func (e *ssaEmitter) valueExpression(value ssa.Value, depth int) string {
	return e.expandExpression(value, depth)
}

func (e *ssaEmitter) expandExpression(value ssa.Value, depth int) string {
	if value == nil {
		return "0"
	}
	// One nested expression is inlined once per use site, so a chain that
	// wraps the same value at every level renders megabytes on one line. Past
	// the depth or the size budget the chain is folded into a placeholder and
	// the render is marked partial instead.
	if depth >= maxInlineExprDepth {
		return e.foldedExpression(value, "depth")
	}
	text := e.expressionBody(value, depth)
	if len(text) > maxInlineExprBytes {
		return e.foldedExpression(value, "width")
	}
	return text
}

func (e *ssaEmitter) expressionBody(value ssa.Value, depth int) string {
	if e.activeExpr == nil {
		e.activeExpr = make(map[int64]int)
	}
	e.activeExpr[value.GetId()]++
	e.exprDepth++
	defer func() {
		e.activeExpr[value.GetId()]--
		e.exprDepth--
	}()
	if alias, ok := e.aliasText(value); ok {
		// Attach the eliminated spill and reload to the argument use.
		if origins, ok := e.savedOrigins[value.GetId()]; ok {
			e.pendingSource = append(e.pendingSource, origins[0], origins[1])
		}
		// Coalesced or value-numbered onto an earlier name.
		return alias
	}
	if e.loadResultIDs[value.GetId()] {
		if e.inlineLoads[value.GetId()] {
			if effect := e.loadResults[value.GetId()]; effect != nil {
				if info := e.analyze(effect.Address, 0); !info.failed {
					if text, ok := e.loadText(info, e.effectType(effect), effect); ok {
						// Attribute the read to the expression that actually consumes it.
						e.pendingSource = append(e.pendingSource, value.GetId())
						return text
					}
				}
			}
		}
		return e.valueName(value.GetId())
	}
	if call, ok := value.(*ssa.Call); ok {
		if e.inlineIDs[value.GetId()] {
			return e.call(call)
		}
		return e.valueName(value.GetId())
	}
	// A phi or parameter is emitted by name and a constant as a literal.
	// Following their incoming SSA edges cannot affect that spelling, but for
	// a loop phi it can traverse the same address graph at every use site.
	switch value.(type) {
	case *ssa.Parameter, *ssa.Phi, *ssa.Undefined, *ssa.ConstInst:
	default:
		// An integer expression can only spell an address here when it
		// names a recovered stack local. With no locals there is nothing
		// for the address walk to resolve, even through a long phi chain.
		pointer := isPointerSSA(value.GetType())
		if pointer || len(e.locals) != 0 {
			info := e.analyze(value, 0)
			if pointer || (!info.failed && info.base == "frame" && info.local != nil) {
				if text, ok := e.addressExpression(value, info); ok {
					return text
				}
			}
		}
	}
	if constant, ok := ssa.ToConstInst(value); ok {
		return e.constantExpression(constant)
	}
	if cast, ok := ssa.ToTypeCast(value); ok {
		inner, ok := e.getValue(cast.Value)
		if !ok || inner == nil {
			return "0"
		}
		target := e.cType(value.GetType())
		if constant, ok := ssa.ToConstInst(inner); ok && target.Kind == TypePointer {
			if text, ok := e.dataPointerAssignment(constant, target); ok {
				return text
			}
		}
		base := inner
		if target.Kind == TypeInt || target.Kind == TypeUInt {
			base = e.lowBitsSource(inner, target.Bits)
		}
		text := e.expressionAt(base, depth+1)
		renderedVec := e.isVec128Value(base) || isVec128ResultText(text)
		if target.Kind == TypeUInt && target.Bits == 64 {
			if folded, ok := e.zeroExtendedText(base, text); ok {
				return folded
			}
		}
		if maskFits(base, target) && !e.renderedPointer(base) || integerComparison(base) && integerCType(target) {
			return text
		}
		if !e.inlineIDs[value.GetId()] {
			// The value is assigned to a declared temporary, so the
			// declaration performs the conversion; a cast would only repeat
			// it. An inlined value keeps its cast, because it sits inside a
			// larger expression where the width decides the arithmetic.
			declared := e.valueType(value.GetId())
			vectorToFloat := target.Kind == TypeFloat && renderedVec
			if !vectorToFloat && (absorbsCast(declared, target, e.exprCType(base)) || integerCType(declared) && e.shiftFits(base, target)) {
				return text
			}
		}
		if constant, ok := ssa.ToConstInst(base); ok {
			if _, isString := constant.GetRawValue().(string); isString && !isPointerSSA(value.GetType()) {
				// An unsupported operation leaves a symbolic marker. Casting
				// that string to a number is not valid C; an unknown value is 0.
				text = "0"
			}
		}
		dstCType := e.valueType(value.GetId())
		if dstCType == nil {
			dstCType = target
		}
		if dstCType != nil && dstCType.Kind == TypeVec128 {
			return e.coerceExprToVec128(inner, text)
		}
		if renderedVec {
			if dstCType != nil && dstCType.Kind == TypeFloat {
				if dstCType.Bits == 32 {
					return fmt.Sprintf("((%s).f32[0])", text)
				}
				return fmt.Sprintf("((%s).f64[0])", text)
			}
			if dstCType != nil && dstCType.Kind == TypePointer {
				return fmt.Sprintf("(%s)(uintptr_t)((%s).u64[0])", CTypeName(dstCType), text)
			}
			return fmt.Sprintf("(%s)((%s).u64[0])", CTypeName(dstCType), text)
		}
		if dstCType != nil && dstCType.Kind == TypePointer && !e.isPointerOperand(inner) {
			return fmt.Sprintf("(%s)%s", CTypeName(dstCType), e.wrapPtr32(text))
		}
		if dstCType != nil && dstCType.Kind != TypePointer && e.isPointerOperand(inner) {
			return fmt.Sprintf("(%s)(uintptr_t)(%s)", CTypeName(dstCType), text)
		}
		// Only erase casts that leave the C type unchanged. Narrowing casts
		// keep the truncation at the use site even when the temporary is
		// inlined into a larger expression.
		return castText(target, e.exprCType(base), text)
	}
	if binop, ok := ssa.ToBinOp(value); ok {
		left, _ := e.getValue(binop.X)
		right, _ := e.getValue(binop.Y)
		if integerComparison(binop) {
			return "(" + e.comparison(binop.Op, left, right, depth, false) + ")"
		}
		if binop.X == binop.Y {
			switch binop.Op {
			case ssa.OpAnd, ssa.OpOr:
				return e.operandExpression(left, depth+1)
			case ssa.OpXor, ssa.OpSub, ssa.OpAndNot:
				return "0"
			}
		}
		if binop.Op == ssa.OpAnd {
			if width := maskWidth(right); width > 0 {
				left = e.lowBitsSource(left, width)
				if text, ok := e.combinedMask(left, right, depth); ok {
					return text
				}
			} else if width := maskWidth(left); width > 0 {
				right = e.lowBitsSource(right, width)
				if text, ok := e.combinedMask(right, left, depth); ok {
					return text
				}
			}
		}
		arithChanged := false
		if binop.Op == ssa.OpAdd || binop.Op == ssa.OpSub {
			left, _ = e.offsetOperand(left)
			if binop.Op == ssa.OpAdd {
				right, _ = e.offsetOperand(right)
			}
			if t := e.cType(binop.GetType()); t.Kind == TypeUInt && t.Bits >= 8 && t.Bits < 64 &&
				integerCType(e.exprCType(left)) && integerCType(e.exprCType(right)) {
				left = e.lowArithmeticOperand(left, t.Bits)
				right = e.lowArithmeticOperand(right, t.Bits)
				arithChanged = left.GetId() != binop.X || right.GetId() != binop.Y
			}
		}
		operator := binaryOperator(binop.Op)
		wrapWidth := e.wrapWidth(binop)
		prevWrapParent := e.wrapParent
		if wrapWidth != 0 {
			e.wrapParent = uint16(wrapWidth)
		}
		leftText := e.operandExpression(left, depth+1)
		if wrapWidth != 0 && binop.Op != ssa.OpShl {
			e.wrapParent = uint16(wrapWidth)
		} else if wrapWidth != 0 {
			e.wrapParent = prevWrapParent
		}
		rightText := e.operandExpression(right, depth+1)
		e.wrapParent = prevWrapParent
		vecBinopExtract := func(text string, other ssa.Value) string {
			dt := e.cType(binop.GetType())
			if dt == nil || dt.Kind != TypeFloat {
				if other != nil {
					if ot := e.cType(other.GetType()); ot != nil && ot.Kind == TypeFloat {
						dt = ot
					}
				}
			}
			if dt != nil && dt.Kind == TypeFloat {
				if dt.Bits == 32 {
					return fmt.Sprintf("((%s).f32[0])", text)
				}
				return fmt.Sprintf("((%s).f64[0])", text)
			}
			return fmt.Sprintf("((%s).u64[0])", text)
		}
		if e.isVec128Value(left) {
			leftText = vecBinopExtract(leftText, right)
		}
		if e.isVec128Value(right) {
			rightText = vecBinopExtract(rightText, left)
		}
		if width := wrapWidth; width != 0 {
			// Widen before multiplication and left shift to avoid signed
			// overflow when C promotes two small unsigned integers to int.
			if e.pointerArithmeticText(leftText) {
				leftText = "(uint64_t)(uintptr_t)(" + leftText + ")"
			} else if binop.Op == ssa.OpShl || !strings.HasSuffix(rightText, "ULL") || e.renderedPointer(left) {
				leftText = e.uint64Text(left, leftText)
			}
			rightText = e.integerOperandText(right, rightText)
			if e.readableC {
				switch width {
				case 8:
					return fmt.Sprintf("((uint8_t)(%s %s %s))", leftText, operator, rightText)
				case 16:
					return fmt.Sprintf("((uint16_t)(%s %s %s))", leftText, operator, rightText)
				case 32:
					return fmt.Sprintf("((uint32_t)(%s %s %s))", leftText, operator, rightText)
				}
			}
			return fmt.Sprintf("((%s %s %s) & 0x%xULL)", leftText, operator, rightText, uint64(1)<<width-1)
		}
		// The two operands can be different SSA ids with the same spelling
		// after casts, as in (v ^ (uint64_t)v). Do not fold two reads
		// that only became textually equal after peeling their casts.
		if leftText == rightText && !arithChanged {
			switch binop.Op {
			case ssa.OpAnd, ssa.OpOr:
				return leftText
			case ssa.OpXor, ssa.OpSub, ssa.OpAndNot:
				return "0"
			}
		}
		leftPtr := e.renderedPointer(left) || isPointerExprText(leftText)
		rightPtr := e.renderedPointer(right) || isPointerExprText(rightText)
		switch binop.Op {
		case ssa.OpAdd, ssa.OpSub:
			leftRenderedPtr := e.renderedPointer(left)
			rightRenderedPtr := e.renderedPointer(right)
			if binop.Op == ssa.OpAdd && integerSum(binop, leftRenderedPtr, rightRenderedPtr) {
				leftText = e.integerOperandText(left, leftText)
				rightText = e.integerOperandText(right, rightText)
			} else if binop.Op == ssa.OpSub && leftRenderedPtr && rightRenderedPtr {
				if e.wordDifference(right, leftText, rightText) {
					return "(" + e.integerOperandText(left, leftText) + " - " + e.integerOperandText(right, rightText) + ")"
				}
				// The renderer already uses GNU C byte arithmetic for void *.
				// Other pointee types must agree and have byte stride.
				// GNU void * arithmetic is the readable byte difference. Any
				// other declared pointer type (uint8_t *, recovered struct *)
				// must agree with its partner and use byte strides, so cast
				// both operands to a byte pointer.
				if !e.plainVoidPointerExpression(left, leftText) || !e.plainVoidPointerExpression(right, rightText) {
					leftText = "((uint8_t *)(" + leftText + "))"
					rightText = "((uint8_t *)(" + rightText + "))"
				}
			} else if leftPtr || rightPtr {
				// Perform pointer-typed additions and subtractions in uintptr_t
				// (defined two's-complement modulo arithmetic in C) rather than
				// (uint8_t *)+offset, which invokes strict pointer-overflow /
				// null-pointer UB under -O1/-O2 whenever a void*-typed value
				// holds an integer (e.g. LEA arithmetic like `len - 16` where
				// len == 16 wraps through 0). Readable C mode prefers the
				// byte-pointer form for readability; --compilable keeps the
				// strict integer form.
				readableHandled := false
				if e.readableC && e.p != nil && e.renderedPointer(binop) {
					readableLeftPtr := e.readableCPointer(left, leftText)
					readableRightPtr := e.readableCPointer(right, rightText)
					if readableLeftPtr && !readableRightPtr {
						leftText = e.readableBytePointerOperand(left, leftText)
						rightText = e.integerOperandText(right, rightText)
						readableHandled = true
					} else if readableRightPtr && !readableLeftPtr && binop.Op == ssa.OpAdd {
						return fmt.Sprintf("(%s + %s)", e.readableBytePointerOperand(right, rightText), e.integerOperandText(left, leftText))
					}
				}
				if readableHandled {
					// kept the byte-pointer base and integer offset
				} else if e.p.bits == 32 && leftPtr && !rightPtr {
					leftText = fmt.Sprintf("((uintptr_t)(%s))", leftText)
					rightText = fmt.Sprintf("((uintptr_t)(intptr_t)(int32_t)(%s))", rightText)
				} else if e.p.bits == 32 && rightPtr && !leftPtr {
					leftText = fmt.Sprintf("((uintptr_t)(intptr_t)(int32_t)(%s))", leftText)
					rightText = fmt.Sprintf("((uintptr_t)(%s))", rightText)
				} else {
					skipLeft := left != nil && e.derefPointees[e.valueName(left.GetId())] == "uint8_t"
					skipRight := right != nil && e.derefPointees[e.valueName(right.GetId())] == "uint8_t"
					if !e.paramViews[binop.X] && !skipLeft {
						leftText = fmt.Sprintf("((uintptr_t)(%s))", leftText)
					}
					if _, rightConst := ssa.ToConstInst(right); !(binop.Op == ssa.OpAdd && rightConst) && !e.paramViews[binop.Y] && !skipRight {
						rightText = fmt.Sprintf("((uintptr_t)(%s))", rightText)
					}
				}
			}
			// Interpret the sign bit at the operation width. In a 64-bit
			// addition 0xffffffff is a positive offset, not minus one.
			bits := int64(64)
			if resT := e.cType(binop.GetType()); resT != nil && resT.Bits > 0 {
				bits = resT.Bits
			}
			leftMagnitude, leftNegative := negativeConstant(left, bits)
			rightMagnitude, rightNegative := negativeConstant(right, bits)
			if binop.Op == ssa.OpAdd {
				switch {
				case leftNegative && rightNegative:
					return fmt.Sprintf("(-0x%xULL)", leftMagnitude+rightMagnitude)
				case leftNegative:
					if rightPtr {
						return fmt.Sprintf("((uintptr_t)(%s) - 0x%xULL)", rightText, leftMagnitude)
					}
					return fmt.Sprintf("(%s - 0x%xULL)", rightText, leftMagnitude)
				case rightNegative:
					return fmt.Sprintf("(%s - 0x%xULL)", leftText, rightMagnitude)
				}
			} else if rightNegative {
				return fmt.Sprintf("(%s + 0x%xULL)", leftText, rightMagnitude)
			} else if leftNegative {
				if rightPtr {
					return fmt.Sprintf("(-0x%xULL - (uintptr_t)(%s))", leftMagnitude, rightText)
				}
				return fmt.Sprintf("(-0x%xULL - %s)", leftMagnitude, rightText)
			}
		case ssa.OpMul:
			if leftPtr {
				if e.isSignedOperand(right) {
					leftText = fmt.Sprintf("((intptr_t)(%s))", leftText)
				} else {
					leftText = fmt.Sprintf("((uintptr_t)(%s))", leftText)
				}
			}
			if rightPtr {
				if e.isSignedOperand(left) {
					rightText = fmt.Sprintf("((intptr_t)(%s))", rightText)
				} else {
					rightText = fmt.Sprintf("((uintptr_t)(%s))", rightText)
				}
			}
		case ssa.OpDiv, ssa.OpMod:
			if leftPtr {
				if e.isSignedOperand(right) {
					leftText = fmt.Sprintf("((intptr_t)(%s))", leftText)
				} else {
					leftText = fmt.Sprintf("((uintptr_t)(%s))", leftText)
				}
			}
			if rightPtr {
				if e.isSignedOperand(left) {
					rightText = fmt.Sprintf("((intptr_t)(%s))", rightText)
				} else {
					rightText = fmt.Sprintf("((uintptr_t)(%s))", rightText)
				}
			}
			resT := e.cType(binop.GetType())
			if resT == nil || resT.Kind != TypeFloat {
				opBits := 64
				if resT != nil && (resT.Bits == 8 || resT.Bits == 16 || resT.Bits == 32 || resT.Bits == 64) {
					opBits = int(resT.Bits)
				} else if left != nil && left.GetType() != nil {
					if b := typeBits(left.GetType().String(), 64); b == 8 || b == 16 || b == 32 || b == 64 {
						opBits = b
					}
				}
				isSigned := e.isSignedOperand(binop) || e.isSignedOperand(left) || e.isSignedOperand(right)
				cval, isConst := constInt(right)
				if isSigned {
					var sConst int64
					switch opBits {
					case 8:
						sConst = int64(int8(cval))
					case 16:
						sConst = int64(int16(cval))
					case 32:
						sConst = int64(int32(cval))
					default:
						sConst = cval
					}
					if isConst && sConst != 0 && sConst != -1 {
						// Both operands MUST be cast to the signed integer type so an
						// unsigned ULL negative constant (e.g. 0xfffffffffffffff6ULL for -10)
						// cannot trigger C11 §6.3.1.8 unsigned usual arithmetic conversion.
						return fmt.Sprintf("(((int%d_t)(%s)) %s ((int%d_t)(%s)))", opBits, leftText, operator, opBits, rightText)
					}
					hname := fmt.Sprintf("__reify_sdiv%d", opBits)
					if binop.Op == ssa.OpMod {
						hname = fmt.Sprintf("__reify_srem%d", opBits)
					}
					e.useMathHelper(hname)
					return fmt.Sprintf("%s((int%d_t)(%s), (int%d_t)(%s))", hname, opBits, leftText, opBits, rightText)
				}
				var uConst uint64
				switch opBits {
				case 8:
					uConst = uint64(uint8(cval))
				case 16:
					uConst = uint64(uint16(cval))
				case 32:
					uConst = uint64(uint32(cval))
				default:
					uConst = uint64(cval)
				}
				if isConst && uConst != 0 {
					return fmt.Sprintf("(((uint%d_t)(%s)) %s ((uint%d_t)(%s)))", opBits, leftText, operator, opBits, rightText)
				}
				if !isConst && leftText != "" && rightText != "" {
					return fmt.Sprintf("(%s %s %s)", leftText, operator, rightText)
				}
				hname := fmt.Sprintf("__reify_udiv%d", opBits)
				if binop.Op == ssa.OpMod {
					hname = fmt.Sprintf("__reify_urem%d", opBits)
				}
				e.useMathHelper(hname)
				return fmt.Sprintf("%s((uint%d_t)(%s), (uint%d_t)(%s))", hname, opBits, leftText, opBits, rightText)
			}
		case ssa.OpEq, ssa.OpNotEq, ssa.OpLt, ssa.OpLtEq, ssa.OpGt, ssa.OpGtEq:
			if binop.Op == ssa.OpEq || binop.Op == ssa.OpNotEq {
				// A null pointer constant or a compatible object pointer
				// needs no conversion to an integer for equality.
				a, b := e.exprCType(left), e.exprCType(right)
				if isNullPointerLiteral(leftText) || isNullPointerLiteral(rightText) ||
					(a != nil && b != nil && a.Kind == TypePointer && b.Kind == TypePointer && implicitConversion(a, b)) {
					break
				}
			}
			if leftPtr || rightPtr {
				if e.isSignedOperand(left) || e.isSignedOperand(right) {
					if leftPtr {
						leftText = fmt.Sprintf("((intptr_t)(%s))", leftText)
					}
					if rightPtr {
						rightText = fmt.Sprintf("((intptr_t)(%s))", rightText)
					}
				} else {
					leftText = e.integerOperandText(left, leftText)
					rightText = e.integerOperandText(right, rightText)
				}
			} else if binop.Op != ssa.OpEq && binop.Op != ssa.OpNotEq && (e.isSignedOperand(left) || e.isSignedOperand(right)) {
				// Cast operands of a signed ordered comparison to the signed
				// C integer type so an unsigned ULL constant literal on one side
				// cannot trigger C99 unsigned 64-bit usual arithmetic conversion.
				// Small non-negative integer constants [0, 0x7fffffff] emit plain
				// signed hex literals (e.g. 0x4) without redundant casts, and
				// already-cast expressions are not double-wrapped.
				signedTyp := left.GetType()
				if !e.isSignedOperand(left) {
					signedTyp = right.GetType()
				}
				if signedTyp != nil {
					ct := CTypeName(e.cType(signedTyp))
					if strings.HasPrefix(ct, "int") && strings.HasSuffix(ct, "_t") {
						wrapSigned := func(val ssa.Value, text string) string {
							if cval, ok := constInt(val); ok && cval >= 0 && cval <= 0x7fffffff &&
								(ct == "int32_t" || ct == "int64_t") &&
								(strings.HasSuffix(text, "ULL") || strings.HasPrefix(text, "0x") || text == "0") {
								return fmt.Sprintf("0x%x", cval)
							}
							if strings.HasPrefix(text, "(("+ct+")(") || strings.HasPrefix(text, "("+ct+")") {
								return text
							}
							return fmt.Sprintf("((%s)(%s))", ct, text)
						}
						leftText = wrapSigned(left, leftText)
						rightText = wrapSigned(right, rightText)
						if binop.Op != ssa.OpEq && binop.Op != ssa.OpNotEq {
							leftText = signedComparisonOperand(left, leftText)
							rightText = signedComparisonOperand(right, rightText)
						}
					}
				}
			} else {
				// Narrow-width (8/16/32-bit) equality or unsigned ordered compares
				// against a sign-extended 64-bit constant (e.g. cmn w9, #1 ->
				// uint32_t != 0xffffffffffffffffULL) zero-extend the narrow side
				// in C and never match. Mask the constant to the narrow width.
				leftC, leftIsConst := constInt(left)
				rightC, rightIsConst := constInt(right)
				if leftIsConst != rightIsConst {
					other := left
					cval := rightC
					if leftIsConst {
						other = right
						cval = leftC
					}
					otherT := e.valueType(other.GetId())
					if otherT == nil {
						otherT = e.cType(other.GetType())
					}
					if otherT != nil && (otherT.Kind == TypeUInt || otherT.Kind == TypeInt) &&
						(otherT.Bits == 8 || otherT.Bits == 16 || otherT.Bits == 32) &&
						cval < 0 && cval >= -(int64(1)<<(otherT.Bits-1)) {
						mask := (uint64(1) << otherT.Bits) - 1
						masked := uint64(cval) & mask
						lit := "0"
						if masked != 0 {
							lit = fmt.Sprintf("0x%xU", masked)
						}
						if leftIsConst && uint64(leftC) != masked {
							leftText = lit
						} else if rightIsConst && uint64(rightC) != masked {
							rightText = lit
						}
					}
				}
			}
		case ssa.OpShr:
			shiftBits := 64
			if binop.GetType() != nil {
				if b := typeBits(binop.GetType().String(), 0); b > 0 && b <= 64 {
					shiftBits = b
				}
			} else if left != nil && left.GetType() != nil && !leftPtr {
				if b := typeBits(left.GetType().String(), 0); b > 0 && b <= 64 {
					shiftBits = b
				}
			}
			isSigned := e.isSignedOperand(left)
			cval, isConst := constInt(right)
			constInRange := isConst && cval >= 0 && cval < int64(shiftBits)
			if e.p.arch == core.ArchARM && shiftBits <= 32 && !constInRange {
				if isSigned {
					e.useMathHelper("__reify_arm_ashr32")
					return fmt.Sprintf("__reify_arm_ashr32((int32_t)(%s), (uint32_t)(%s))", leftText, uint64Cast(rightText, rightPtr))
				}
				e.useMathHelper("__reify_arm_lshr32")
				return fmt.Sprintf("__reify_arm_lshr32((uint32_t)(%s), (uint32_t)(%s))", uint64Cast(leftText, leftPtr), uint64Cast(rightText, rightPtr))
			}
			if shiftBits <= 32 {
				if isSigned {
					if leftPtr {
						leftText = fmt.Sprintf("((int32_t)(intptr_t)(%s))", leftText)
					} else if shiftBits < 32 {
						leftText = fmt.Sprintf("((int32_t)(int%d_t)(%s))", shiftBits, leftText)
					} else {
						leftText = fmt.Sprintf("((int32_t)(%s))", leftText)
					}
				} else {
					if lit, ok := widenShiftLiteral(leftText); ok {
						leftText = lit
					} else if leftPtr {
						leftText = fmt.Sprintf("((uint32_t)(uintptr_t)(%s))", leftText)
					} else if shiftBits < 32 {
						leftText = fmt.Sprintf("((uint32_t)(uint%d_t)(%s))", shiftBits, leftText)
					} else {
						leftText = fmt.Sprintf("((uint32_t)(%s))", leftText)
					}
				}
				if constInRange {
					rightText = fmt.Sprintf("((uint32_t)(%s))", uint64Cast(rightText, rightPtr))
				} else {
					rightText = fmt.Sprintf("(((uint32_t)(%s)) & 31U)", uint64Cast(rightText, rightPtr))
				}
			} else {
				if isSigned {
					if leftPtr {
						leftText = fmt.Sprintf("((int64_t)(intptr_t)(%s))", leftText)
					} else {
						leftText = fmt.Sprintf("((int64_t)(%s))", leftText)
					}
				} else {
					leftText = fmt.Sprintf("((uint64_t)(uintptr_t)(%s))", leftText)
				}
				if constInRange {
					rightText = uint64Cast(rightText, rightPtr)
				} else {
					rightText = fmt.Sprintf("(%s & 63ULL)", uint64Cast(rightText, rightPtr))
				}
			}
		case ssa.OpShl:
			shiftBits := 64
			if binop.GetType() != nil {
				if b := typeBits(binop.GetType().String(), 0); b > 0 && b <= 64 {
					shiftBits = b
				}
			} else if left != nil && left.GetType() != nil && !leftPtr {
				if b := typeBits(left.GetType().String(), 0); b > 0 && b <= 64 {
					shiftBits = b
				}
			}
			cval, isConst := constInt(right)
			constInRange := isConst && cval >= 0 && cval < int64(shiftBits)
			if e.p.arch == core.ArchARM && shiftBits <= 32 && !constInRange {
				e.useMathHelper("__reify_arm_shl32")
				expr := fmt.Sprintf("__reify_arm_shl32((uint32_t)(%s), (uint32_t)(%s))", uint64Cast(leftText, leftPtr), uint64Cast(rightText, rightPtr))
				if resType := e.cType(binop.GetType()); resType != nil && (resType.Kind == TypeUInt || resType.Kind == TypeInt) && resType.Bits > 0 && resType.Bits < 32 {
					return fmt.Sprintf("((%s)(%s))", CTypeName(resType), expr)
				}
				return expr
			}
			if shiftBits <= 32 {
				if leftPtr {
					leftText = fmt.Sprintf("((uint32_t)(uintptr_t)(%s))", leftText)
				} else {
					leftText = fmt.Sprintf("((uint32_t)(%s))", leftText)
				}
				if constInRange {
					rightText = fmt.Sprintf("((uint32_t)(%s))", uint64Cast(rightText, rightPtr))
				} else {
					rightText = fmt.Sprintf("(((uint32_t)(%s)) & 31U)", uint64Cast(rightText, rightPtr))
				}
			} else {
				leftText = uint64Cast(leftText, leftPtr)
				if constInRange {
					rightText = uint64Cast(rightText, rightPtr)
				} else {
					rightText = fmt.Sprintf("(%s & 63ULL)", uint64Cast(rightText, rightPtr))
				}
			}
		case ssa.OpAnd, ssa.OpOr, ssa.OpXor:
			// An unsigned word literal already widens integer operands, but a
			// pointer temporary still needs its integer conversion.
			leftText = e.bitwiseText(left, leftText)
			rightText = e.bitwiseText(right, rightText)
		case ssa.OpAndNot:
			leftText = e.bitwiseText(left, leftText)
			rightText = "(~" + e.uint64Text(right, rightText) + ")"
		default:
			// Multiplication works on the integer
			// that holds the value. A pointer operand has to state that 64-bit
			// integer; the other operands keep the width C promotes them to.
			leftText = e.integerOperandText(left, leftText)
			rightText = e.integerOperandText(right, rightText)
		}
		expr := fmt.Sprintf("(%s %s %s)", leftText, operator, rightText)
		switch binop.Op {
		case ssa.OpAdd, ssa.OpSub, ssa.OpMul, ssa.OpShl:
			if !leftPtr && !rightPtr {
				if resType := e.cType(binop.GetType()); resType != nil && (resType.Kind == TypeUInt || resType.Kind == TypeInt) && resType.Bits > 0 && resType.Bits < 64 &&
					!e.onlyLowBitsRead(binop.GetId(), resType.Bits) {
					expr = fmt.Sprintf("((%s)%s)", CTypeName(resType), expr)
				}
			}
		}
		return expr
	}
	if unop, ok := ssa.ToUnOp(value); ok {
		inner, _ := e.getValue(unop.X)
		switch unop.Op {
		case ssa.OpNeg:
			innerText := e.operandExpression(inner, depth+1)
			if e.isPointerOperand(inner) || isPointerExprText(innerText) {
				innerText = fmt.Sprintf("((uintptr_t)(%s))", innerText)
			}
			return "(-" + innerText + ")"
		case ssa.OpBitwiseNot:
			innerText := e.operandExpression(inner, depth+1)
			if isBooleanValue(value) || isBooleanValue(inner) {
				return "(!(" + innerText + "))"
			}
			if e.isPointerOperand(inner) || isPointerExprText(innerText) {
				innerText = fmt.Sprintf("((uintptr_t)(%s))", innerText)
			} else {
				innerText = e.uint64Text(inner, innerText)
			}
			return "(~" + innerText + ")"
		}
		return e.operandExpression(inner, depth+1)
	}
	if call, ok := ssa.ToCall(value); ok {
		return e.call(call)
	}
	if parameter, ok := ssa.ToParameter(value); ok {
		if name, ok := e.paramNames[parameter.GetId()]; ok {
			if e.needsSignExtend32Param(name, parameter) {
				return fmt.Sprintf("((uint64_t)(int64_t)(int32_t)(%s))", name)
			}
			return name
		}
		return e.valueName(parameter.GetId())
	}
	if value.GetName() == "frame" || value.GetName() == "entry_rsp" {
		return "frame"
	}
	if undefined, ok := ssa.ToUndefined(value); ok {
		_ = undefined
		return "0"
	}
	return e.valueName(value.GetId())
}

// fitArguments makes a call match the prototype. A known function with zero
// parameters still has a lifted call that names the registers, so those
// arguments have to be dropped rather than printed.
func fitArguments(args []string, params []*Local, variadic bool) []string {
	if !variadic && len(args) > len(params) {
		args = args[:len(params)]
	}
	for len(args) < len(params) {
		args = append(args, "0")
	}
	return args
}

// directCallSignature is the prototype used by both liveness and C emission.
func (e *ssaEmitter) directCallSignature(f *ssa.Function) (params []*Local, known, variadic, void bool, name string) {
	raw := f.GetName()
	if e.selected[raw] && !e.knownExtern(raw) {
		if canonical := e.functionByName[raw]; canonical != nil {
			f = canonical
		}
		ret, params, cname := e.signature(f)
		return params, true, isVariadic(raw), ret.Kind == TypeVoid, cname
	}
	name = e.emittedName(raw)
	base := debugName(name)
	variadic, void = isVariadic(base), isVoidExtern(base)
	desc := e.modelExtern(name)
	if desc != nil {
		params, known = desc.Params, true
		variadic = variadic || desc.Variadic
		void = void || (desc.Return != nil && desc.Return.Kind == TypeVoid)
	}
	if len(params) == 0 {
		if fallback := e.p.fallbackExterns()[base]; len(fallback) != 0 {
			params, known = fallback, true
		}
	}
	if !known {
		params, known = e.callParams[raw]
	}
	return
}

func (e *ssaEmitter) renderedArgs(call *ssa.Call) []int64 {
	if callee, ok := call.GetValueById(call.Method); ok {
		if f, direct := callee.(*ssa.Function); direct {
			name := f.GetName()
			// These runtimes are rewritten by the emitter and take the call's
			// explicit register arguments; they are not prototypes to trim by.
			if isSetjmpName(name) || isLongjmpName(name) || isCppEHRuntimeName(name) {
				return call.Args
			}
			p, known, variadic, _, _ := e.directCallSignature(f)
			if known && !variadic && len(p) < len(call.Args) {
				return call.Args[:len(p)]
			}
		}
	}
	return call.Args
}

// An unprototyped call may infer a pointer parameter from the same SSA
// argument it is about to render. Keep full-width inline arithmetic
// numeric in that case. Declared parameters still take precedence.
func (e *ssaEmitter) inferredSizeArgument(call *ssa.Call, f *ssa.Function, index int, param *Local, from *CType) bool {
	if from == nil || from.Kind != TypeUInt || from.Bits != 64 || e.p.pointerSize != 8 || !isVoidPointerCType(param.Type) {
		return false
	}
	inferred := e.callParams[f.GetName()]
	if index >= len(inferred) || inferred[index] != param || index >= len(call.Args) {
		return false
	}
	arg, _ := call.GetValueById(call.Args[index])
	op, ok := arg.(*ssa.BinOp)
	return ok && !e.readsComputedName(op) && (op.Op == ssa.OpAdd || op.Op == ssa.OpSub || op.Op == ssa.OpMul)
}

func (e *ssaEmitter) call(call *ssa.Call) string {
	callee, ok := e.getValue(call.Method)
	if !ok || callee == nil {
		return "0"
	}
	name := callee.GetName()
	rawName := name
	args := make([]string, 0, len(call.Args))
	argVals := make([]ssa.Value, 0, len(call.Args))
	argTypes := make([]*CType, 0, len(call.Args))
	for _, id := range e.renderedArgs(call) {
		value, ok := e.getValue(id)
		if !ok || value == nil {
			continue
		}
		text := e.expression(value)
		if e.inlineLoads[id] {
			// A load may use a signed C lvalue for an unsigned machine
			// read. Preserve the load width before any argument promotion.
			typ := e.valueType(id)
			if read := e.cType(value.GetType()); integerCType(typ) && integerCType(read) && read.Bits < typ.Bits {
				typ = read
			}
			if !e.inlinePointerArgument(id, typ) {
				text = castExpr(typ, text)
			}
			args = append(args, text)
			argVals = append(argVals, value)
			argTypes = append(argTypes, typ)
			continue
		}
		switch value.(type) {
		case *ssa.Parameter, *ssa.Call, *ssa.Phi, *ssa.Undefined, *ssa.ConstInst:
		default:
			if address, ok := e.addressExpression(value, e.analyze(value, 0)); ok && !e.readsComputedName(value) {
				text = address
			}
		}
		args = append(args, text)
		argVals = append(argVals, value)
		// A data address passed through a machine register can be spelled
		// as a word even when the underlying constant denotes a pointer.
		if op, ok := value.(*ssa.BinOp); ok && !e.readsComputedName(value) && e.aliasIDs[id] == 0 {
			argTypes = append(argTypes, e.binOpTextCType(op, true))
		} else if _, constant := value.(*ssa.ConstInst); constant && (strings.HasPrefix(text, "(uint64_t)(uintptr_t)") || strings.HasPrefix(text, "0x")) {
			argTypes = append(argTypes, unsignedType(8))
		} else {
			argTypes = append(argTypes, e.exprCType(value))
		}
	}
	if vecExpr, ok := e.emitVecCall(rawName, args, argVals); ok {
		return vecExpr
	}
	if ehExpr, ok := e.emitSetjmpOrEHCall(rawName, args); ok {
		return ehExpr
	}
	if strings.HasPrefix(rawName, "__reify_syscall_") && len(args) >= 7 {
		if e.usedSyscallHelpers == nil {
			e.usedSyscallHelpers = make(map[string]bool)
		}
		e.usedSyscallHelpers[rawName] = true
		return fmt.Sprintf("%s((uint64_t)(uintptr_t)(%s), (uint64_t)(uintptr_t)(%s), (uint64_t)(uintptr_t)(%s), (uint64_t)(uintptr_t)(%s), (uint64_t)(uintptr_t)(%s), (uint64_t)(uintptr_t)(%s), (uint64_t)(uintptr_t)(%s))",
			rawName, args[0], args[1], args[2], args[3], args[4], args[5], args[6])
	}
	switch rawName {
	case "__reify_external_branch":
		e.usedBranchExits = true
		e.partial = true
		targetExpr := "0ULL"
		targetDesc := "0x0"
		if len(args) >= 1 {
			targetExpr = fmt.Sprintf("(uint64_t)(%s)", args[0])
			targetDesc = args[0]
			if len(argVals) >= 1 {
				if ci, ok := ssa.ToConstInst(argVals[0]); ok && ci != nil {
					if addr, okAddr := constAddress(ci); okAddr {
						targetExpr = fmt.Sprintf("0x%xULL", addr)
						targetDesc = fmt.Sprintf("0x%x", addr)
					}
				}
			}
		}
		fnName := ""
		if e.fn != nil {
			fnName = e.fn.GetName()
		}
		e.diags = append(e.diags, core.Diagnostic{
			Code:    "csource-external-branch",
			Message: fmt.Sprintf("function %s branches to external target %s", fnName, targetDesc),
		})
		return fmt.Sprintf("__reify_external_branch(%s)", targetExpr)
	case "__reify_unresolved_branch":
		e.usedBranchExits = true
		e.partial = true
		reasonText := "unresolved"
		if len(argVals) >= 1 {
			if ci, ok := ssa.ToConstInst(argVals[0]); ok && ci != nil {
				if s, okStr := ci.GetRawValue().(string); okStr && s != "" {
					reasonText = s
				}
			}
		}
		fnName := ""
		if e.fn != nil {
			fnName = e.fn.GetName()
		}
		e.diags = append(e.diags, core.Diagnostic{
			Code:    "csource-unresolved-branch",
			Message: fmt.Sprintf("function %s has unresolved branch (%s)", fnName, reasonText),
		})
		return fmt.Sprintf("__reify_unresolved_branch(%s)", strconv.Quote(reasonText))
	case "__reify_alloca":
		if len(args) >= 1 {
			return fmt.Sprintf("((uint64_t)((((uintptr_t)__builtin_alloca((size_t)((uint64_t)(%s) + 64ULL))) + 31ULL) & ~(uintptr_t)15ULL))", args[0])
		}
	case "__reify_fp_unordered":
		if len(args) >= 2 {
			a0, a1 := args[0], args[1]
			if len(argVals) > 0 && e.isVec128Value(argVals[0]) {
				a0 = fmt.Sprintf("((%s).f64[0])", a0)
			}
			if len(argVals) > 1 && e.isVec128Value(argVals[1]) {
				a1 = fmt.Sprintf("((%s).f64[0])", a1)
			}
			return fmt.Sprintf("(__builtin_isunordered((double)(%s), (double)(%s)))", a0, a1)
		}
	case "x86.div.quot.64", "x86.div.rem.64", "x86.idiv.quot.64", "x86.idiv.rem.64",
		"x86.div.quot.32", "x86.div.rem.32", "x86.idiv.quot.32", "x86.idiv.rem.32",
		"x86.div.quot.16", "x86.div.rem.16", "x86.idiv.quot.16", "x86.idiv.rem.16",
		"x86.div.quot.8", "x86.div.rem.8", "x86.idiv.quot.8", "x86.idiv.rem.8":
		if len(args) >= 3 {
			parts := strings.Split(rawName, ".")
			signPrefix := "u"
			if parts[1] == "idiv" {
				signPrefix = "s"
			}
			kindSuffix := "q"
			if parts[2] == "rem" {
				kindSuffix = "r"
			}
			bitsStr := parts[3]
			hname := fmt.Sprintf("__reify_x86_%sdiv%s_%s", signPrefix, bitsStr, kindSuffix)
			e.useMathHelper("__reify_trap_de")
			e.useMathHelper(hname)
			return fmt.Sprintf("%s((uint%s_t)(%s), (uint%s_t)(%s), (uint%s_t)(%s))", hname, bitsStr, args[0], bitsStr, args[1], bitsStr, args[2])
		}
	default:
		if strings.HasPrefix(rawName, "__reify_intrinsic_") {
			switch rawName {
			case "__reify_intrinsic_x86_mfence", "__reify_intrinsic_x86_lfence", "__reify_intrinsic_x86_sfence":
				return fmt.Sprintf("__sync_synchronize() /* %s */", rawName)
			default:
				e.useMathHelper("__reify_intrinsic_barrier")
				return fmt.Sprintf("__reify_intrinsic_barrier() /* %s */", rawName)
			}
		}
	case "__reify_fp_sqrt64":
		if len(args) >= 1 {
			a0 := args[0]
			if len(argVals) > 0 && e.isVec128Value(argVals[0]) {
				a0 = fmt.Sprintf("((%s).f64[0])", a0)
			}
			e.useMathHelper("__reify_fp_sqrt64")
			return fmt.Sprintf("__reify_fp_sqrt64((double)(%s))", a0)
		}
	case "__reify_fp_sqrt32":
		if len(args) >= 1 {
			a0 := args[0]
			if len(argVals) > 0 && e.isVec128Value(argVals[0]) {
				a0 = fmt.Sprintf("((%s).f32[0])", a0)
			}
			e.useMathHelper("__reify_fp_sqrt32")
			return fmt.Sprintf("__reify_fp_sqrt32((float)(%s))", a0)
		}
	case "__reify_fp_min":
		if len(args) >= 2 {
			a0, a1 := args[0], args[1]
			if len(argVals) > 0 && e.isVec128Value(argVals[0]) {
				a0 = fmt.Sprintf("((%s).f64[0])", a0)
			}
			if len(argVals) > 1 && e.isVec128Value(argVals[1]) {
				a1 = fmt.Sprintf("((%s).f64[0])", a1)
			}
			return fmt.Sprintf("((%s) < (%s) ? (%s) : (%s))", a0, a1, a0, a1)
		}
	case "__reify_fp_max":
		if len(args) >= 2 {
			a0, a1 := args[0], args[1]
			if len(argVals) > 0 && e.isVec128Value(argVals[0]) {
				a0 = fmt.Sprintf("((%s).f64[0])", a0)
			}
			if len(argVals) > 1 && e.isVec128Value(argVals[1]) {
				a1 = fmt.Sprintf("((%s).f64[0])", a1)
			}
			return fmt.Sprintf("((%s) > (%s) ? (%s) : (%s))", a0, a1, a0, a1)
		}
	case "__reify_fp_select":
		if len(args) >= 3 {
			a1, a2 := args[1], args[2]
			ct := e.cType(call.GetType())
			isF32 := ct != nil && ct.Kind == TypeFloat && ct.Bits == 32
			lane := ".f64[0]"
			if isF32 {
				lane = ".f32[0]"
			}
			if len(argVals) > 1 && e.isVec128Value(argVals[1]) {
				a1 = fmt.Sprintf("((%s)%s)", a1, lane)
			}
			if len(argVals) > 2 && e.isVec128Value(argVals[2]) {
				a2 = fmt.Sprintf("((%s)%s)", a2, lane)
			}
			return fmt.Sprintf("((%s) ? (%s) : (%s))", args[0], a1, a2)
		}
	case "__reify_select":
		if len(args) >= 3 {
			dt := e.materializedType(call.GetId())
			if dt == nil {
				dt = e.cType(call.GetType())
			}
			if dt != nil && dt.Kind != TypeVoid {
				ct := CTypeName(dt)
				if dt.Kind == TypePointer {
					var from1, from2 *CType
					if len(argTypes) > 1 {
						from1 = argTypes[1]
					}
					if len(argTypes) > 2 {
						from2 = argTypes[2]
					}
					return fmt.Sprintf("((%s) ? (%s) : (%s))", args[0], e.selectArmText(dt, from1, args[1]), e.selectArmText(dt, from2, args[2]))
				}
				return fmt.Sprintf("((%s) ? ((%s)(%s)) : ((%s)(%s)))", args[0], ct, args[1], ct, args[2])
			}
			return fmt.Sprintf("((%s) ? (%s) : (%s))", args[0], args[1], args[2])
		}
	case "__reify_fp_xor64", "__reify_fp_and64", "__reify_fp_or64":
		if len(args) >= 2 {
			op := "^"
			if rawName == "__reify_fp_and64" {
				op = "&"
			} else if rawName == "__reify_fp_or64" {
				op = "|"
			}
			lhs := fpArgBitsExpr(argVals[0], args[0], false)
			rhs := fpArgBitsExpr(argVals[1], args[1], false)
			return fmt.Sprintf("(((union { double d; uint64_t u; }){ .u = (%s %s %s) }).d)", lhs, op, rhs)
		}
	case "__reify_fp_xor32", "__reify_fp_and32", "__reify_fp_or32":
		if len(args) >= 2 {
			op := "^"
			if rawName == "__reify_fp_and32" {
				op = "&"
			} else if rawName == "__reify_fp_or32" {
				op = "|"
			}
			lhs := fpArgBitsExpr(argVals[0], args[0], true)
			rhs := fpArgBitsExpr(argVals[1], args[1], true)
			return fmt.Sprintf("(((union { float f; uint32_t u; }){ .u = (%s %s %s) }).f)", lhs, op, rhs)
		}
	case "__reify_fp_to_bits64":
		if len(args) >= 1 {
			return fpArgBitsExpr(argVals[0], args[0], false)
		}
	case "__reify_fp_to_bits32":
		if len(args) >= 1 {
			return fpArgBitsExpr(argVals[0], args[0], true)
		}
	case "__reify_fp_from_bits64":
		if len(args) >= 1 {
			if len(argVals) >= 1 && e.isVec128Value(argVals[0]) {
				return fmt.Sprintf("((%s).f64[0])", args[0])
			}
			return fmt.Sprintf("(((union { double d; uint64_t u; }){ .u = (uint64_t)(uintptr_t)(%s) }).d)", args[0])
		}
	case "__reify_fp_from_bits32":
		if len(args) >= 1 {
			if len(argVals) >= 1 && e.isVec128Value(argVals[0]) {
				return fmt.Sprintf("((%s).f32[0])", args[0])
			}
			return fmt.Sprintf("(((union { float f; uint32_t u; }){ .u = (uint32_t)(uintptr_t)(%s) }).f)", args[0])
		}
	}
	if _, isFunction := callee.(*ssa.Function); !isFunction {
		return e.indirectCall(call, callee, args, argTypes)
	}
	if function, ok := callee.(*ssa.Function); ok && e.selected[function.GetName()] && !e.knownExtern(function.GetName()) {
		if _, hasOwn := e.cNamesByFn[function.GetId()]; !hasOwn {
			if canonical := e.functionByName[function.GetName()]; canonical != nil {
				function = canonical
			}
		}
		ret, params, _ := e.signature(function)
		if !isVariadic(function.GetName()) && len(params) < len(args) {
			args = args[:len(params)]
		}
		for len(args) < len(params) {
			args = append(args, "0")
		}
		for index := range args {
			if index < len(params) {
				var from *CType
				if index < len(argTypes) {
					from = argTypes[index]
				}
				var val ssa.Value
				if index < len(argVals) {
					val = argVals[index]
				}
				pt := params[index].Type
				if pt != nil && integerCType(pt) && !pointerCType(from) && e.readablePointerText(args[index]) {
					from = &CType{Kind: TypePointer, Size: int64(e.p.pointerSize)}
				}
				if pt != nil && pt.Kind == TypePointer && e.p != nil && e.p.bits != 64 {
					args[index] = fmt.Sprintf("(%s)%s", CTypeName(pt), e.wrapPtr32(args[index]))
				} else {
					args[index] = e.callArgumentValue(pt, from, args[index], val)
				}
			}
		}
		args = e.codeOnlyCallArgs(args)
		callText := fmt.Sprintf("%s(%s)", e.cFunctionNameFor(function), strings.Join(args, ", "))
		if ret.Kind == TypeVoid {
			return fmt.Sprintf("((void)(%s), 0)", callText)
		}
		return callText
	}
	return e.emitExternalCall(rawName, args, argTypes, argVals, call.GetId())
}

// codeOnlyCallArgs keeps constant arguments from looking like data rows in
// the code-only form. Parentheses preserve the literal type and value.
func (e *ssaEmitter) codeOnlyCallArgs(args []string) []string {
	if e.data == nil || !e.data.codeOnly {
		return args
	}
	for i, arg := range args {
		if strings.HasPrefix(arg, "0x") {
			args[i] = "(" + arg + ")"
		}
	}
	return args
}

func (e *ssaEmitter) emitExternalCall(rawName string, args []string, argTypes []*CType, argVals []ssa.Value, callID int64) string {
	if ehExpr, ok := e.emitSetjmpOrEHCall(rawName, args); ok {
		return ehExpr
	}
	name := e.emittedName(rawName)
	// A Go or Rust symbol contains dots, slashes and generic brackets. C only
	// accepts identifier characters, so the call and its prototype share the
	// sanitized spelling.
	lookup := name
	if !validIdentifier(name) {
		name = sanitize(name)
	}
	description := e.modelExtern(lookup)
	base := debugName(lookup)
	if description == nil || len(description.Params) == 0 {
		fallbacks := e.p.fallbackExterns()
		if params, ok := fallbacks[base]; ok {
			description = &Function{Name: base, Params: params}
		} else if params, ok := fallbacks[name]; ok {
			description = &Function{Name: name, Params: params}
		} else if def, ok := symbol.Lookup(rawName); ok {
			description = csourceFuncFromDef(def, e.p)
		} else if def, ok := symbol.Lookup(base); ok {
			description = csourceFuncFromDef(def, e.p)
		}
	}
	variadic := isVariadic(base) || isVariadic(name) || (description != nil && (description.Variadic || funcdefIsVariadic(rawName, base)))
	var call *ssa.Call
	if e.fn != nil {
		if v, ok := e.fn.GetValueById(callID); ok {
			call, _ = ssa.ToCall(v)
		}
	}
	var calleeFn *ssa.Function
	if call != nil {
		if v, ok := e.getValue(call.Method); ok {
			calleeFn, _ = v.(*ssa.Function)
		}
	}
	if call == nil {
		call = &ssa.Call{}
	}
	if description != nil {
		args = e.callArguments(call, calleeFn, name, description.Params, variadic, args, argTypes)
	} else if params, ok := e.callParams[rawName]; ok && !headerExterns[name] && !headerExterns[base] {
		args = e.callArguments(call, calleeFn, name, params, variadic, args, argTypes)
	} else if variadic && len(args) > 0 {
		args[0] = fmt.Sprintf("(char *)(uintptr_t)(%s)", args[0])
	}
	if shimArgs := cppRuntimeShimArity(lookup); shimArgs >= 0 && !variadic {
		if len(args) > shimArgs {
			args = args[:shimArgs]
		}
		for len(args) < shimArgs {
			args = append(args, "0")
		}
	}
	args = e.codeOnlyCallArgs(args)
	callText := fmt.Sprintf("%s(%s)", name, strings.Join(args, ", "))
	if (isVoidExtern(base) || isVoidExtern(name) || (description != nil && description.Return != nil && description.Return.Kind == TypeVoid)) && (e.inReturn || !(callID != 0 && e.bareCalls[callID])) {
		return fmt.Sprintf("((void)(%s), 0)", callText)
	}
	return callText
}

func csourceTypeFromDef(t funcdefs.Type, p *platform) *CType {
	switch t.Kind {
	case funcdefs.Void:
		return cTypeVoid
	case funcdefs.Int:
		if t.Bits == 64 {
			return cTypeI64
		}
		return cTypeI32
	case funcdefs.UInt:
		if t.Bits == 64 {
			return cTypeU64
		}
		return cTypeU32
	case funcdefs.Size:
		return unsignedType(p.pointerSize)
	case funcdefs.Float:
		if t.Bits == 32 {
			return cTypeF32
		}
		return cTypeF64
	case funcdefs.String:
		if p.pointerSize == 4 {
			return cTypeCharPtr4
		}
		return cTypeCharPtr8
	default:
		return p.pointerType()
	}
}

func csourceFuncFromDef(def funcdefs.Definition, p *platform) *Function {
	params := make([]*Local, len(def.Params))
	for i, pm := range def.Params {
		name := pm.Name
		if name == "" {
			name = fmt.Sprintf("p%d", i)
		}
		params[i] = &Local{Name: name, Type: csourceTypeFromDef(pm.Type, p)}
	}
	return &Function{
		Name:   def.Name,
		Extern: true,
		Params: params,
		Return: csourceTypeFromDef(def.Return, p),
	}
}

func funcdefIsVariadic(rawName, base string) bool {
	if def, ok := symbol.Lookup(rawName); ok {
		return def.Variadic
	}
	if def, ok := symbol.Lookup(base); ok {
		return def.Variadic
	}
	return false
}

// indirectCall renders a call through a register or a memory slot. The callee
// value is not a function symbol, so C needs a function-pointer cast. A GOT
// slot that a relocation names is rendered as the imported function and keeps
// the import name in a comment.
// externArguments converts the arguments of a call whose callee is named by an
// import entry rather than by a function value. The prototype comes from the
// model, the platform fallback table or the other call sites; without it a
// pointer-sized value would be passed to a parameter of another type.
func (e *ssaEmitter) externArguments(call *ssa.Call, name string, args []string, argTypes []*CType) []string {
	base := debugName(name)
	var params []*Local
	variadic := false
	if desc := e.modelExtern(name); desc != nil && len(desc.Params) > 0 {
		params = desc.Params
		variadic = desc.Variadic
	}
	if len(params) == 0 {
		if fallback := e.p.fallbackExterns(); fallback != nil {
			params = fallback[base]
			if len(params) == 0 {
				params = fallback[name]
			}
		}
	}
	if len(params) == 0 {
		if def, ok := symbol.Lookup(name); ok {
			params = csourceFuncFromDef(def, e.p).Params
		} else if def, ok := symbol.Lookup(base); ok {
			params = csourceFuncFromDef(def, e.p).Params
		}
	}
	if len(params) == 0 {
		params = e.callParams[name]
	}
	if len(params) == 0 || isVariadic(base) {
		return args
	}
	variadic = variadic || isVariadic(base)
	return e.callArguments(call, nil, name, params, variadic, args, argTypes)
}

func (e *ssaEmitter) callArguments(call *ssa.Call, f *ssa.Function, name string, params []*Local, variadic bool, args []string, argTypes []*CType) []string {
	args = fitArguments(args, params, variadic)
	for index := range args {
		if index >= len(params) {
			break
		}
		var from *CType
		if index < len(argTypes) {
			from = argTypes[index]
		} else if pointerCType(params[index].Type) && e.p.fallbackExterns()[debugName(name)] != nil {
			// A partial entry may lose a register input before the call. Keep
			// that pointer unresolved instead of fabricating a null argument.
			input := Local{Name: fmt.Sprintf("reify_missing_arg_%d_%d", call.GetId(), index), Type: params[index].Type}
			e.missingArgs = append(e.missingArgs, input)
			args[index] = input.Name
			continue
		}
		if f != nil && e.inferredSizeArgument(call, f, index, params[index], from) {
			continue
		}
		to := params[index].Type
		if to != nil && integerCType(to) && !pointerCType(from) && e.readablePointerText(args[index]) {
			from = &CType{Kind: TypePointer, Size: int64(e.p.pointerSize)}
		}
		var value ssa.Value
		if call != nil && index < len(call.Args) {
			if v, ok := call.GetValueById(call.Args[index]); ok {
				value = v
			}
		}
		args[index] = e.externArgumentValue(name, to, from, args[index], value)
	}
	return args
}

func (e *ssaEmitter) externArgument(name string, to, from *CType, text string) string {
	return e.externArgumentValue(name, to, from, text, nil)
}

func (e *ssaEmitter) externArgumentValue(name string, to, from *CType, text string, value ssa.Value) string {
	if e.typedExterns[name] != nil && charPointerType(to) && text == "(char *)(0)" {
		return "0"
	}
	// A prototyped int parameter already converts a word of the same width.
	if e.typedExterns[name] != nil && sameCType(to, signedType(4)) {
		src := text
		if inner, ok := castOperand(text, "(int32_t)"); ok {
			src = inner
		}
		if sameCType(e.declNameTypes[src], unsignedType(4)) {
			return src
		}
	}
	return e.callArgumentValue(to, from, text, value)
}

func (e *ssaEmitter) indirectCall(call *ssa.Call, callee ssa.Value, args []string, argTypes []*CType) string {
	address, hasAddress := e.calleeAddress(callee)
	if hasAddress {
		if name := e.importNameAt(address); name != "" {
			e.noteLine("import " + name)
			rendered := e.emittedName(name)
			callArgs := e.externArguments(call, name, args, argTypes)
			shimArgs := cppRuntimeShimArity(name)
			if shimArgs < 0 {
				shimArgs = cppRuntimeShimArity(debugName(name))
			}
			if shimArgs < 0 {
				shimArgs = cppRuntimeShimArity(rendered)
			}
			if shimArgs >= 0 && !isVariadic(name) && !isVariadic(debugName(name)) {
				if len(callArgs) > shimArgs {
					callArgs = callArgs[:shimArgs]
				}
				for len(callArgs) < shimArgs {
					callArgs = append(callArgs, "0")
				}
			}
			text := fmt.Sprintf("%s(%s)", rendered, strings.Join(callArgs, ", "))
			if (isVoidExtern(rendered) || isVoidExtern(debugName(rendered))) && (e.inReturn || !e.bareCalls[call.GetId()]) {
				return fmt.Sprintf("((void)(%s), 0)", text)
			}
			return text
		}
		if fn := e.funcValByAddr[address]; fn != nil && e.selected[fn.GetName()] && !e.knownExtern(fn.GetName()) {
			ret, params, _ := e.signature(fn)
			if !isVariadic(fn.GetName()) && len(params) < len(args) {
				args = args[:len(params)]
			}
			for len(args) < len(params) {
				args = append(args, "0")
			}
			for index := range args {
				if index < len(params) {
					pt := params[index].Type
					var from *CType
					if index < len(argTypes) {
						from = argTypes[index]
					}
					if pt != nil && pt.Kind == TypePointer && e.p != nil && e.p.bits != 64 {
						args[index] = fmt.Sprintf("(%s)(uintptr_t)(%s)", CTypeName(pt), args[index])
					} else {
						args[index] = e.callArgument(pt, from, args[index])
					}
				}
			}
			callText := fmt.Sprintf("%s(%s)", e.cFunctionNameFor(fn), strings.Join(args, ", "))
			if ret.Kind == TypeVoid {
				return fmt.Sprintf("((void)(%s), 0)", callText)
			}
			return callText
		}
	}
	info := e.analyze(callee, 0)
	if info.base == "" && info.disp == 0 {
		if target := e.loadTarget(e.unwrapCasts(callee)); target != nil {
			info = e.analyze(target, 0)
		}
	}
	slot := ""
	switch {
	case info.base != "" && info.disp != 0:
		slot = fmt.Sprintf("[%s+0x%x]", info.base, uint64(info.disp))
	case info.base != "":
		slot = "[" + info.base + "]"
	case info.isAbsolute:
		slot = fmt.Sprintf("0x%x", info.absolute)
	case hasAddress:
		slot = fmt.Sprintf("0x%x", address)
	}
	if slot == "" {
		// The call target is often a cast or copy of the load result, while
		// the slot lives on the load effect's address. Render that address
		// before falling back to the value name.
		candidate := e.unwrapCasts(callee)
		if effect := e.loadResults[candidate.GetId()]; effect != nil && effect.Address != nil {
			slot = indirectSlotFromExpression(e.expression(effect.Address))
		}
	}
	if slot == "" {
		slot = indirectSlotFromExpression(e.expression(e.unwrapCasts(callee)))
	}
	if slot != "" {
		e.noteLine("indirect " + slot)
	}
	returnType := "uint64_t"
	if typ := e.cType(call.GetType()); typ != nil && typ.Kind != TypeVoid {
		returnType = CTypeName(typ)
	}
	target := e.expression(callee)
	return fmt.Sprintf("((%s (*)())(%s))(%s)", returnType, target, strings.Join(args, ", "))
}

var indirectSlotPattern = regexp.MustCompile(`\((\w+)\)\)+(?: \+ 0x([0-9a-fA-F]+))?`)

// unwrapCasts drops the type casts a load result carries before the memory
// fact lookup. A vtable call is cast to a function pointer, so the load marker
// is behind at least one cast.
func (e *ssaEmitter) unwrapCasts(value ssa.Value) ssa.Value {
	for depth := 0; depth < 8 && value != nil; depth++ {
		cast, ok := ssa.ToTypeCast(value)
		if !ok {
			return value
		}
		inner, ok := e.getValue(cast.Value)
		if !ok || inner == nil {
			return value
		}
		value = inner
	}
	return value
}

// indirectSlotFromExpression recovers a vtable slot from the rendered address
// expression. The SSA value behind an indirect call is a load, so the slot is
// only visible in the byte-offset arithmetic.
func indirectSlotFromExpression(text string) string {
	match := indirectSlotPattern.FindStringSubmatch(text)
	if len(match) != 3 || match[1] == "" {
		return ""
	}
	if match[2] == "" {
		return "[" + match[1] + "]"
	}
	return fmt.Sprintf("[%s+0x%s]", match[1], strings.ToLower(match[2]))
}

// loadTarget returns the address expression a memory-read marker loaded from.
// LowIR records the load target in the memory facts, not on the SSA value.
func (e *ssaEmitter) loadTarget(value ssa.Value) ssa.Value {
	if value == nil || e.fn == nil {
		return nil
	}
	program := e.fn.GetProgram()
	if program == nil || program.MemFacts() == nil {
		return nil
	}
	for _, op := range program.MemFacts().OpsBySite(value.GetId()) {
		if op == nil || op.OpKind != int64(ssadb.MemOpLoad) || op.TargetID == 0 {
			continue
		}
		if target, ok := e.getValue(op.TargetID); ok {
			return target
		}
	}
	return nil
}

// calleeAddress recovers a constant slot address from a load chain. A GOT call
// is a load from an absolute address; the relocation at that address names the
// import.
func (e *ssaEmitter) calleeAddress(callee ssa.Value) (uint64, bool) {
	for depth := 0; depth < 8 && callee != nil; depth++ {
		if constant, ok := ssa.ToConstInst(callee); ok {
			return constAddress(constant)
		}
		if cast, ok := ssa.ToTypeCast(callee); ok {
			inner, ok := e.getValue(cast.Value)
			if !ok || inner == nil {
				break
			}
			callee = inner
			continue
		}
		if _, ok := ssa.ToUndefined(callee); ok {
			if program := e.fn.GetProgram(); program != nil && program.MemFacts() != nil {
				for _, op := range program.MemFacts().OpsBySite(callee.GetId()) {
					if op == nil || op.OpKind != int64(ssadb.MemOpLoad) || op.TargetID == 0 {
						continue
					}
					target, ok := e.getValue(op.TargetID)
					if ok && target != nil {
						if address, ok := e.calleeAddress(target); ok {
							return address, true
						}
					}
				}
			}
			if e.machine != nil {
				for _, eff := range e.machine.Effects[e.fn] {
					if eff.Kind == ssamachine.Load && eff.Result != nil && eff.Result.GetId() == callee.GetId() && eff.Address != nil {
						if address, ok := e.calleeAddress(eff.Address); ok {
							return address, true
						}
					}
				}
			}
		}
		info := e.analyze(callee, 0)
		if info.isAbsolute && info.absolute != 0 {
			return info.absolute, true
		}
		break
	}
	return 0, false
}

func (e *ssaEmitter) initImportNames() {
	if e.importNames != nil {
		return
	}
	e.importNames = make(map[uint64]string)
	e.importKinds = make(map[string]string)
	if e.artifact == nil || e.artifact.Image == nil {
		return
	}
	for slot, name := range e.artifact.Image.IATSlots {
		if slot != 0 && name != "" {
			e.importNames[slot] = name
		}
	}
	for _, symbol := range e.artifact.Image.Symbols {
		if symbol.Imported && symbol.Name != "" {
			e.importKinds[symbol.Name] = string(symbol.Kind)
		}
		if symbol.Imported && symbol.Address != 0 && symbol.Name != "" {
			e.importNames[symbol.Address] = symbol.Name
		}
	}
}

func (e *ssaEmitter) renderFunctionsParallel(ctx context.Context) error {
	n := len(e.functions)
	workers := runtime.GOMAXPROCS(0)
	if workers > 8 {
		workers = 8
	}
	if workers > n {
		workers = n
	}

	chunks := make([]string, n)
	needsFallback := make([]bool, n)
	hasVec128s := make([]bool, n)
	usedSetjmps := make([]bool, n)
	usedCppEHs := make([]bool, n)
	usedBranchExits := make([]bool, n)
	partials := make([]bool, n)
	diagLists := make([][]core.Diagnostic, n)
	vecHelpers := make([]map[string]bool, n)
	mathHelpers := make([]map[string]bool, n)
	syscallHelpers := make([]map[string]bool, n)
	relocSymbols := make([]map[string]bool, n)

	// Schedule the costliest functions first, but always merge their text
	// and diagnostics in program order.
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		return len(e.functions[order[i]].Blocks) > len(e.functions[order[j]].Blocks)
	})
	var nextIdx atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			var dataView ssaData
			if e.data != nil {
				dataView = *e.data
				dataView.readOnly = true
			}
			sigClone := make(map[int64]cachedSignature, len(e.sigCache))
			for k, v := range e.sigCache {
				sigClone[k] = v
			}
			impClone := make(map[uint64]string, len(e.importNames))
			for k, v := range e.importNames {
				impClone[k] = v
			}
			worker := &ssaEmitter{
				ctx:                  ctx,
				program:              e.program,
				artifact:             e.artifact,
				machine:              e.machine,
				p:                    e.p,
				model:                e.model,
				data:                 &dataView,
				differenceBases:      e.differenceBases,
				paramViews:           e.paramViews,
				typedExterns:         e.typedExterns,
				wordExterns:          e.wordExterns,
				inlineDataLimit:      e.inlineDataLimit,
				importNames:          impClone,
				importKinds:          e.importKinds,
				declaredExterns:      e.declaredExterns,
				externDecls:          e.externDecls,
				functions:            e.functions,
				selected:             e.selected,
				functionByName:       e.functionByName,
				cNames:               e.cNames,
				cNamesByFn:           e.cNamesByFn,
				funcByAddr:           e.funcByAddr,
				funcValByAddr:        e.funcValByAddr,
				sigCache:             sigClone,
				callParams:           e.callParams,
				callReturns:          e.callReturns,
				programEffectUsedIDs: e.programEffectUsedIDs,
				noExterns:            e.noExterns,
				readableC:            e.readableC,
				entryMain:            e.entryMain,
				skipSourceMap:        e.skipSourceMap,
			}
			for {
				if err := ctx.Err(); err != nil {
					return
				}
				idx := int(nextIdx.Add(1) - 1)
				if idx >= n {
					return
				}
				idx = order[idx]
				dataView.missed = false
				worker.out.Reset()
				worker.frameID = idx
				worker.diags = nil
				worker.memberDiags = nil
				worker.usedVecHelpers = nil
				worker.usedMathHelpers = nil
				worker.usedSyscallHelpers = nil
				worker.usedRelocSymbols = nil
				worker.hasVec128 = false
				worker.usedSetjmp = false
				worker.usedCppEH = false
				worker.usedBranchExits = false
				worker.partial = false
				worker.function(e.functions[idx])
				if dataView.missed {
					needsFallback[idx] = true
					continue
				}
				chunks[idx] = worker.out.String()
				hasVec128s[idx] = worker.hasVec128
				usedSetjmps[idx] = worker.usedSetjmp
				usedCppEHs[idx] = worker.usedCppEH
				usedBranchExits[idx] = worker.usedBranchExits
				partials[idx] = worker.partial
				diagLists[idx] = worker.diags
				vecHelpers[idx] = worker.usedVecHelpers
				mathHelpers[idx] = worker.usedMathHelpers
				syscallHelpers[idx] = worker.usedSyscallHelpers
				relocSymbols[idx] = worker.usedRelocSymbols
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}

	totalGrow := 0
	for idx := 0; idx < n; idx++ {
		totalGrow += len(chunks[idx])
	}
	if totalGrow > 0 {
		e.out.Grow(totalGrow + 4096)
	}
	for idx := 0; idx < n; idx++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if needsFallback[idx] {
			e.frameID = idx
			e.function(e.functions[idx])
			continue
		}
		e.out.WriteString(chunks[idx])
		if hasVec128s[idx] {
			e.hasVec128 = true
		}
		if usedSetjmps[idx] {
			e.usedSetjmp = true
		}
		if usedCppEHs[idx] {
			e.usedCppEH = true
		}
		if usedBranchExits[idx] {
			e.usedBranchExits = true
		}
		if partials[idx] {
			e.partial = true
		}
		if len(vecHelpers[idx]) > 0 {
			if e.usedVecHelpers == nil {
				e.usedVecHelpers = make(map[string]bool)
			}
			for k := range vecHelpers[idx] {
				e.usedVecHelpers[k] = true
			}
		}
		if len(mathHelpers[idx]) > 0 {
			if e.usedMathHelpers == nil {
				e.usedMathHelpers = make(map[string]bool)
			}
			for k := range mathHelpers[idx] {
				e.usedMathHelpers[k] = true
			}
		}
		if len(syscallHelpers[idx]) > 0 {
			if e.usedSyscallHelpers == nil {
				e.usedSyscallHelpers = make(map[string]bool)
			}
			for k := range syscallHelpers[idx] {
				e.usedSyscallHelpers[k] = true
			}
		}
		if len(relocSymbols[idx]) > 0 {
			if e.usedRelocSymbols == nil {
				e.usedRelocSymbols = make(map[string]bool)
			}
			for k := range relocSymbols[idx] {
				e.usedRelocSymbols[k] = true
			}
		}
		for _, diag := range diagLists[idx] {
			if diag.Code == "member_cycle" || diag.Code == "member_depth" {
				if e.memberDiags == nil {
					e.memberDiags = make(map[string]bool)
				}
				dedupKey := diag.Code + "\x00" + diag.Message
				if e.memberDiags[dedupKey] {
					continue
				}
				e.memberDiags[dedupKey] = true
			}
			e.diags = append(e.diags, diag)
		}
	}
	e.frameID = n
	return nil
}

// importNameAt maps a GOT/IAT slot to its imported symbol. Relocations are
// authoritative; a loader that also records the slot on the symbol covers PE.
func (e *ssaEmitter) importNameAt(address uint64) string {
	if address == 0 || e.artifact == nil || e.artifact.Image == nil {
		return ""
	}
	if e.importNames == nil {
		e.initImportNames()
	}
	if name, cached := e.importNames[address]; cached {
		return name
	}
	name := ""
	if relocation, ok := e.artifact.Image.RelocationAt(address); ok && relocation.Address == address {
		name = relocation.Symbol
	}
	e.importNames[address] = name
	return name
}

// importedSlotNames lists imported functions the program loads as data: a
// GOT/IAT slot read into a register. The prototype has to exist before the
// body names the symbol, and a call-only scan misses an indirect call whose
// target is resolved at render time.
func (e *ssaEmitter) importedSlotNames() []string {
	if e.machine == nil || e.artifact == nil || e.artifact.Image == nil {
		return nil
	}
	names := make(map[string]bool)
	addImport := func(raw string) {
		cname := e.emittedName(raw)
		if !validIdentifier(cname) {
			cname = sanitize(cname)
		}
		if cname != "" && !headerExterns[cname] {
			names[cname] = true
		}
	}
	// Scan indirect calls across all selected functions using the same address
	// resolution indirectCall uses so every emitted Win32/CRT/GOT import has a
	// declaration before its first use.
	savedFn := e.fn
	savedAnalyze := e.analyzeCache
	savedAnalyzeDepth := e.analyzeDepthCache
	savedActivePhi := e.activePhi
	savedPhiStack := e.phiStack
	savedRecovered := e.recoveredCache
	savedRecoveredByID := e.recoveredByID
	savedValueTypes := e.valueTypes
	savedValueNames := e.valueNames
	savedNameToID := e.nameToID
	savedValCache := e.valCache
	savedInstCache := e.instCache
	savedDenseBase := e.denseBase
	savedDenseLen := e.denseLen
	for _, function := range e.functions {
		if function == nil {
			continue
		}
		e.fn = function
		e.denseBase = 0
		e.denseLen = 0
		e.clearAnalyzeCache()
		e.activePhi = nil
		e.phiStack = nil
		e.recoveredCache = nil
		e.recoveredByID = nil
		e.valueTypes = make(map[int64]*CType)
		e.valueNames = make(map[int64]string)
		e.nameToID = make(map[string]int64)
		e.valCache = nil
		e.instCache = nil
		for _, blockID := range function.Blocks {
			block, ok := function.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, id := range block.Insts {
				value, ok := function.GetValueById(id)
				if !ok || value == nil {
					continue
				}
				call, ok := ssa.ToCall(value)
				if !ok || call == nil {
					continue
				}
				callee, ok := call.GetValueById(call.Method)
				if !ok || callee == nil {
					continue
				}
				if _, isFn := callee.(*ssa.Function); isFn {
					continue
				}
				if address, ok := e.calleeAddress(callee); ok {
					if name := e.importNameAt(address); name != "" {
						addImport(name)
					}
				}
			}
		}
	}
	e.fn = savedFn
	e.analyzeCache = savedAnalyze
	e.analyzeDepthCache = savedAnalyzeDepth
	e.activePhi = savedActivePhi
	e.phiStack = savedPhiStack
	e.recoveredCache = savedRecovered
	e.recoveredByID = savedRecoveredByID
	e.valueTypes = savedValueTypes
	e.valueNames = savedValueNames
	e.nameToID = savedNameToID
	e.valCache = savedValCache
	e.instCache = savedInstCache
	e.denseBase = savedDenseBase
	e.denseLen = savedDenseLen
	for _, function := range e.functions {
		for _, effect := range e.machine.Effects[function] {
			if effect.Kind != ssamachine.Load || effect.Address == nil {
				continue
			}
			address, ok := constantLoadAddress(effect.Address)
			if !ok {
				continue
			}
			name := e.importNameAt(address)
			if name == "" || e.importKinds[name] != "function" {
				continue
			}
			addImport(name)
		}
	}
	list := make([]string, 0, len(names))
	for name := range names {
		list = append(list, name)
	}
	sort.Strings(list)
	return list
}

// constantLoadAddress unwraps casts around a constant load address.
func constantLoadAddress(value ssa.Value) (uint64, bool) {
	for depth := 0; depth < 8 && value != nil; depth++ {
		if constant, ok := ssa.ToConstInst(value); ok {
			return constAddress(constant)
		}
		cast, ok := ssa.ToTypeCast(value)
		if !ok {
			return 0, false
		}
		fn := value.GetFunc()
		if fn == nil {
			return 0, false
		}
		inner, ok := fn.GetValueById(cast.Value)
		if !ok || inner == nil {
			return 0, false
		}
		value = inner
	}
	return 0, false
}

// importSlotValue renders a load from a GOT/IAT slot as the imported
// function, not the slot's file bytes. A position-independent image leaves
// zero in the slot; the dynamic loader writes the resolved address, so
// "*(int64_t*)0x4ac898" states neither the symbol nor its address. The
// replacement is only safe when the name is a function and its prototype is
// already in the unit; otherwise the literal stays.
func (e *ssaEmitter) importSlotValue(address uint64) (string, bool) {
	name := e.importNameAt(address)
	if name == "" || e.importKinds[name] != "function" {
		return "", false
	}
	cname := e.emittedName(name)
	if !e.declaredExterns[cname] && !headerExterns[cname] {
		// <string.h> and the fixed prelude already declare these names.
		return "", false
	}
	return fmt.Sprintf("(uint64_t)%s", cname), true
}

// loadText renders the value a load effect reads, converted to the declared
// type of the result. The statement form and the inlined form share it so the
// two cannot drift apart.
func (e *ssaEmitter) loadText(info addressInfo, typ *CType, effect *ssamachine.Effect) (string, bool) {
	declared := e.valueType(effect.Result.GetId())
	if declared == nil {
		return "", false
	}
	wantBytes := int64(effect.Width / 8)
	if wantBytes <= 0 && typ != nil {
		wantBytes = typ.SizeBytes()
	}
	targetSize := int64(0)
	if targetType := e.lvalueType(info, typ); targetType != nil {
		targetSize = targetType.SizeBytes()
		if targetType.Kind != TypeStruct && targetType.Kind != TypeArray &&
			targetSize > 0 && wantBytes > targetSize {
			// The statement form stages this read through memcpy so it keeps the
			// load width instead of reading a narrower recovered field.
			return "", false
		}
	}
	if e.overlappingFrameOps[effect] || e.maybeUnalignedAccess(info, wantBytes) {
		return "", false
	}
	if info.local == nil && pointerCType(declared) && integerCType(typ) &&
		typ.Bits == e.p.pointerSize*8 && effect.Width == uint16(e.p.pointerSize*8) {
		// The slot holds a pointer-sized value and the reader wants a pointer,
		// so the read itself can be a pointer read. The bytes are the same and
		// the reader already treats them as an address.
		typ = declared
	}
	if info.local != nil {
		info.local.noteSpill(info, effect.Width, declared, false)
	}
	value := e.memoryLvalue(info, typ)
	if strings.HasPrefix(value, "(*(") && !strings.HasPrefix(value, "(*((") && strings.HasSuffix(value, "))") {
		value = "(*(" + value[2:len(value)-1] + "))"
	}
	targetType := e.lvalueType(info, typ)
	from := targetType
	if e.readableC && effect.Width == 8 && integerCType(declared) {
		if ref, ok := e.frameByteRef(info); ok {
			value = ref
			from = &CType{Kind: TypeUInt, Bits: 8, Size: 1}
			targetType = from
		}
	}
	if info.isAbsolute && (targetType == nil || (targetType.Kind != TypeStruct && targetType.Kind != TypeArray)) {
		if imported, ok := e.importSlotValue(info.absolute); ok {
			value = imported
			from = cTypeU64
		}
	}
	if targetType != nil && (targetType.Kind == TypeStruct || targetType.Kind == TypeArray) {
		value = fmt.Sprintf("(*(%s *)(&(%s)))", CTypeName(typ), value)
		from = typ
	} else if targetType != nil && effect.Width > 0 && targetType.SizeBytes() > 0 &&
		int64((effect.Width+7)/8) > targetType.SizeBytes() {
		// A load wider than the scalar member it starts at spans adjacent
		// fields; keep the statement form so its width-safe memcpy renders.
		return "", false
	}
	return e.copyText(declared, from, value), true
}

func (e *ssaEmitter) resetAddrCache() {
	e.clearAnalyzeCache()
}

func (e *ssaEmitter) effect(effect *ssamachine.Effect) {
	if effect == nil || effect.Address == nil || e.savedArgs[effect] || e.deadFrameStores[effect] {
		return
	}
	if e.activeStorePlan != nil {
		if e.activeStorePlan.skip[effect] {
			return
		}
		if stmt, ok := e.activeStorePlan.emit[effect]; ok {
			e.out.WriteString(stmt)
			return
		}
	}
	info := e.analyze(effect.Address, 0)
	if effect.Bytes != nil {
		e.emitByteMove(effect, info)
		return
	}
	if info.failed {
		return
	}
	if info.base == "frame" && e.frame.FPSet && e.savedFrameSlot && info.disp == -e.p.pointerSize && info.disp == e.frame.FP && effect.Width == uint16(e.p.pointerSize*8) {
		// The prologue saves and restores the caller frame pointer at [frame - pointerSize].
		// Functions using a displaced frame base (e.g. Win64 `lea rbp, [rsp+0x20]`) store real
		// locals at [rbp], so only skip when e.frame.FP actually sits on the saved-FP slot.
		return
	}
	typ := e.effectType(effect)
	if effect.Kind == ssamachine.Load {
		if effect.Result == nil || !isLoadMarker(effect.Result) {
			return
		}
		if e.deadLoads[effect.Result.GetId()] {
			return
		}
		if e.inlineLoads[effect.Result.GetId()] {
			// The deref text stands in the branch or return that reads it.
			return
		}
		if _, isParam := e.paramNames[effect.Result.GetId()]; isParam {
			// The parameter already holds this value in C; the stack home is
			// an artifact of the original ABI.
			return
		}
		if _, isParam := effect.Result.(*ssa.Parameter); isParam {
			return
		}
		if info.local == nil && e.p != nil {
			declared := e.valueType(effect.Result.GetId())
			if declared != nil && pointerCType(declared) && integerCType(typ) &&
				typ.Bits == e.p.pointerSize*8 && effect.Width == uint16(e.p.pointerSize*8) {
				typ = declared
			}
		}
		value := e.memoryLvalue(info, typ)
		if strings.HasPrefix(value, "(*(") && !strings.HasPrefix(value, "(*((") && strings.HasSuffix(value, "))") {
			value = "(*(" + value[2:len(value)-1] + "))"
		}
		targetType := e.lvalueType(info, typ)
		from := targetType
		directByte := false
		if e.readableC && integerCType(e.valueType(effect.Result.GetId())) && (typ == nil || integerCType(typ)) {
			if ref, scalarTyp, ok := e.readableFrameScalarRef(info, int64(effect.Width/8)); ok {
				value = ref
				from = scalarTyp
				targetType = from
				directByte = true
			}
		}
		isImportedSlot := false
		if info.isAbsolute && (targetType == nil || (targetType.Kind != TypeStruct && targetType.Kind != TypeArray)) {
			if imported, ok := e.importSlotValue(info.absolute); ok {
				value = imported
				isImportedSlot = true
				from = cTypeU64
			}
		}
		resType := e.valueType(effect.Result.GetId())
		wantBytes := int64(effect.Width / 8)
		if wantBytes <= 0 && typ != nil {
			wantBytes = typ.SizeBytes()
		}
		if !directByte && e.readableC && e.p.bits == 64 && resType != nil && resType.Kind == TypePointer && wantBytes == int64(e.p.pointerSize) {
			if ref, ok := e.readableFramePointerRef(info, wantBytes); ok {
				value = ref
				from = resType
				targetType = resType
				directByte = true
			}
		}
		targetSize := int64(0)
		if targetType != nil {
			targetSize = targetType.SizeBytes()
		}
		localLimit := targetSize
		if info.local != nil {
			if rem := localRemainingBytes(info); rem > 0 {
				localLimit = rem
			}
		}
		swapBE := e.isBigEndian() && info.local == nil && !isImportedSlot &&
			(wantBytes == 2 || wantBytes == 4 || wantBytes == 8) &&
			(resType == nil || (resType.Kind != TypeStruct && resType.Kind != TypeArray && resType.Kind != TypeVec128))
		typedFrame := info.base == "frame" && e.frameStorage != "" && strings.HasPrefix(value, e.frameStorage+".")
		if !directByte && !typedFrame && (e.overlappingFrameOps[effect] || e.maybeUnalignedAccess(info, wantBytes)) {
			if rawPtr, ok := e.overlapAddressExpr(info, "const void *"); ok {
				loadTyp := typ
				if resType != nil && resType.Kind == TypeFloat {
					loadTyp = resType
				}
				if loadTyp == nil || loadTyp.Kind == TypeVoid {
					loadTyp = resType
				}
				copyBytes := wantBytes
				if loadTyp != nil && loadTyp.SizeBytes() > 0 && loadTyp.SizeBytes() < copyBytes {
					copyBytes = loadTyp.SizeBytes()
				}
				if e.readableC && !e.isBigEndian() && copyBytes > 0 && (copyBytes == 1 || copyBytes == 2 || copyBytes == 4 || copyBytes == 8) &&
					(loadTyp == nil || (!isAggregateCType(loadTyp) && loadTyp.Kind != TypeFloat && loadTyp.Kind != TypeVec128)) &&
					(resType == nil || (!isAggregateCType(resType) && resType.Kind != TypeFloat && resType.Kind != TypeVec128)) {
					if resType != nil && resType.Kind == TypePointer && copyBytes == int64(e.p.pointerSize) && e.p.bits == 64 {
						fmt.Fprintf(&e.out, "    %s = __reify_ptr_load(%s);\n", e.valueName(effect.Result.GetId()), rawPtr)
						return
					}
					helper := fmt.Sprintf("__reify_load_u%d", copyBytes*8)
					expr := fmt.Sprintf("%s(%s)", helper, rawPtr)
					if resType != nil && resType.Kind != TypeVoid && CTypeName(resType) != uintTypeName(copyBytes) {
						expr = fmt.Sprintf("(%s)%s", CTypeName(resType), expr)
					}
					fmt.Fprintf(&e.out, "    %s = %s;\n", e.valueName(effect.Result.GetId()), expr)
					return
				}
				if loadTyp != nil && loadTyp.Kind != TypeVoid && copyBytes > 0 {
					if swapBE && resType != nil && resType.Kind == TypeFloat && (wantBytes == 4 || wantBytes == 8) && copyBytes == wantBytes {
						uName := uintTypeName(wantBytes)
						fmt.Fprintf(&e.out, "    { %s __reify_lvi = 0; memcpy((void *)&__reify_lvi, %s, %d); __reify_lvi = %s; %s __reify_lf = 0; memcpy((void *)&__reify_lf, (const void *)&__reify_lvi, %d); %s = (%s)(__reify_lf); }\n",
							uName, rawPtr, copyBytes, wrapBSwap("__reify_lvi", wantBytes), CTypeName(resType), copyBytes, e.valueName(effect.Result.GetId()), CTypeName(resType))
						return
					}
					if swapBE && copyBytes == wantBytes && !isAggregateCType(loadTyp) {
						uName := uintTypeName(wantBytes)
						expr := wrapBSwap("__reify_lv", wantBytes)
						if resType != nil && resType.Kind == TypePointer {
							ptrExpr := e.wrapPtr32(expr)
							if e.p != nil && e.p.bits == 64 {
								ptrExpr = e.pointerAddressCast(CTypeName(resType), expr)
							}
							fmt.Fprintf(&e.out, "    { %s __reify_lv = 0; memcpy((void *)&__reify_lv, %s, %d); %s = (%s)%s; }\n",
								uName, rawPtr, copyBytes, e.valueName(effect.Result.GetId()), CTypeName(resType), ptrExpr)
							return
						}
						if typ != nil && typ.Kind == TypeInt {
							expr = fmt.Sprintf("(%s)(%s)", CTypeName(typ), expr)
						}
						fmt.Fprintf(&e.out, "    { %s __reify_lv = 0; memcpy((void *)&__reify_lv, %s, %d); %s = (%s)(%s); }\n",
							uName, rawPtr, copyBytes, e.valueName(effect.Result.GetId()), CTypeName(resType), expr)
						return
					}
					zeroInit := "0"
					if isAggregateCType(loadTyp) {
						zeroInit = "{0}"
					}
					if e.p != nil && e.p.bits == 32 && !e.noExterns && resType != nil && resType.Kind == TypePointer && !isAggregateCType(loadTyp) {
						fmt.Fprintf(&e.out, "    { %s __reify_lv = 0; memcpy((void *)&__reify_lv, %s, %d); %s = (%s)__reify_p32((uintptr_t)(__reify_lv)); }\n",
							CTypeName(loadTyp), rawPtr, copyBytes, e.valueName(effect.Result.GetId()), CTypeName(resType))
						return
					}
					fmt.Fprintf(&e.out, "    { %s __reify_lv = %s; memcpy((void *)&__reify_lv, %s, %d); %s = (%s)(__reify_lv); }\n",
						CTypeName(loadTyp), zeroInit, rawPtr, copyBytes, e.valueName(effect.Result.GetId()), CTypeName(resType))
					return
				}
			}
		}
		needSafeMemcpy := (targetType != nil && (targetType.Kind == TypeStruct || targetType.Kind == TypeArray)) ||
			(resType != nil && resType.Kind == TypeFloat && targetType != nil && targetType.Kind != TypeFloat) ||
			(targetSize > 0 && wantBytes > targetSize)
		if needSafeMemcpy {
			loadTyp := typ
			if resType != nil && resType.Kind == TypeFloat {
				loadTyp = resType
			}
			if loadTyp == nil || loadTyp.Kind == TypeVoid {
				loadTyp = resType
			}
			copyBytes := wantBytes
			if loadTyp != nil && loadTyp.SizeBytes() > 0 && (copyBytes <= 0 || loadTyp.SizeBytes() < copyBytes) {
				copyBytes = loadTyp.SizeBytes()
			}
			if info.local != nil {
				if localLimit > 0 && copyBytes > localLimit {
					copyBytes = localLimit
				}
			} else if targetSize > 0 && targetType != nil && (targetType.Kind == TypeStruct || targetType.Kind == TypeArray) && copyBytes > targetSize {
				copyBytes = targetSize
			}
			if copyBytes <= 0 {
				copyBytes = 8
			}
			if swapBE && resType != nil && resType.Kind == TypeFloat && (wantBytes == 4 || wantBytes == 8) && copyBytes == wantBytes {
				uName := uintTypeName(wantBytes)
				fmt.Fprintf(&e.out, "    { %s __reify_lvi = 0; memcpy((void *)&__reify_lvi, (const void *)&(%s), %d); __reify_lvi = %s; %s __reify_lf = 0; memcpy((void *)&__reify_lf, (const void *)&__reify_lvi, %d); %s = (%s)(__reify_lf); }\n",
					uName, value, copyBytes, wrapBSwap("__reify_lvi", wantBytes), CTypeName(resType), copyBytes, e.valueName(effect.Result.GetId()), CTypeName(resType))
				return
			}
			if swapBE && copyBytes == wantBytes && !isAggregateCType(loadTyp) {
				uName := uintTypeName(wantBytes)
				expr := wrapBSwap("__reify_lv", wantBytes)
				if resType != nil && resType.Kind == TypePointer {
					fmt.Fprintf(&e.out, "    { %s __reify_lv = 0; memcpy((void *)&__reify_lv, (const void *)&(%s), %d); %s = (%s)%s; }\n",
						uName, value, copyBytes, e.valueName(effect.Result.GetId()), CTypeName(resType), e.wrapPtr32(expr))
					return
				}
				if typ != nil && typ.Kind == TypeInt {
					expr = fmt.Sprintf("(%s)(%s)", CTypeName(typ), expr)
				}
				fmt.Fprintf(&e.out, "    { %s __reify_lv = 0; memcpy((void *)&__reify_lv, (const void *)&(%s), %d); %s = (%s)(%s); }\n",
					uName, value, copyBytes, e.valueName(effect.Result.GetId()), CTypeName(resType), expr)
				return
			}
			zeroInit := "0"
			if isAggregateCType(loadTyp) {
				zeroInit = "{0}"
			}
			if e.p != nil && e.p.bits == 32 && !e.noExterns && resType != nil && resType.Kind == TypePointer && !isAggregateCType(loadTyp) {
				fmt.Fprintf(&e.out, "    { %s __reify_lv = 0; memcpy((void *)&__reify_lv, (const void *)&(%s), %d); %s = (%s)__reify_p32((uintptr_t)(__reify_lv)); }\n",
					CTypeName(loadTyp), value, copyBytes, e.valueName(effect.Result.GetId()), CTypeName(resType))
				return
			}
			fmt.Fprintf(&e.out, "    { %s __reify_lv = %s; memcpy((void *)&__reify_lv, (const void *)&(%s), %d); %s = (%s)(__reify_lv); }\n",
				CTypeName(loadTyp), zeroInit, value, copyBytes, e.valueName(effect.Result.GetId()), CTypeName(resType))
			return
		}
		if swapBE {
			if resType != nil && resType.Kind == TypeFloat && (wantBytes == 4 || wantBytes == 8) {
				uName := uintTypeName(wantBytes)
				fmt.Fprintf(&e.out, "    { %s __reify_lvi = 0; memcpy((void *)&__reify_lvi, (const void *)&(%s), %d); __reify_lvi = %s; %s __reify_lf = 0; memcpy((void *)&__reify_lf, (const void *)&__reify_lvi, %d); %s = (%s)(__reify_lf); }\n",
					uName, value, wantBytes, wrapBSwap("__reify_lvi", wantBytes), CTypeName(resType), wantBytes, e.valueName(effect.Result.GetId()), CTypeName(resType))
				return
			}
			if resType != nil && resType.Kind == TypePointer {
				fmt.Fprintf(&e.out, "    %s = (%s)%s;\n", e.valueName(effect.Result.GetId()), CTypeName(resType), e.wrapPtr32(wrapBSwap("(uintptr_t)("+value+")", wantBytes)))
				return
			}
			expr := wrapBSwap("(uintptr_t)("+value+")", wantBytes)
			if typ != nil && typ.Kind == TypeInt {
				expr = fmt.Sprintf("(%s)(%s)", CTypeName(typ), expr)
			}
			fmt.Fprintf(&e.out, "    %s = (%s)(%s);\n", e.valueName(effect.Result.GetId()), CTypeName(resType), expr)
			return
		}
		if e.p != nil && e.p.bits == 32 && !e.noExterns && resType != nil && resType.Kind == TypePointer && info.local == nil {
			fmt.Fprintf(&e.out, "    %s = (%s)__reify_p32((uintptr_t)(%s));\n", e.valueName(effect.Result.GetId()), CTypeName(resType), value)
			return
		}
		targetIs32StructPtr := e.p != nil && e.p.bits == 32 && targetType != nil && targetType.Kind == TypePointer && (strings.Contains(value, "->") || strings.Contains(value, "."))
		if targetIs32StructPtr && resType != nil && resType.Kind == TypePointer {
			fmt.Fprintf(&e.out, "    %s = (%s)(uintptr_t)(%s);\n", e.valueName(effect.Result.GetId()), CTypeName(resType), value)
			return
		}
		e.writeStatement(fmt.Sprintf("    %s = %s;", e.assignmentName(effect.Result.GetId()), e.copyText(resType, from, value)))
		return
	}
	if effect.Value == nil {
		return
	}
	value := e.expression(effect.Value)
	rawValue := value
	target := e.memoryLvalue(info, typ)
	targetType := e.lvalueType(info, typ)
	// A recovered array member is resolved to its first element. A wider
	// machine store must keep the array aggregate so it copies its own width
	// instead of overwriting neighbours through one element.
	if elemType := e.arrayStoreField(info, targetType, effect.Width); elemType != nil {
		targetType = elemType
	}
	if targetType == typ || (targetType != nil && typ != nil && targetType.Kind == typ.Kind &&
		targetType.Bits == typ.Bits && targetType.Size == typ.Size) {
		if saved := e.savedInt(effect); saved != "" {
			value = saved
		}
		if text, ok := e.rawPointerStore(info, value, effect.Width); ok {
			e.writeStatement("    " + text)
			return
		}
	}
	if saved := e.savedInt(effect); saved != "" {
		value = saved
	} else if targetType != nil && targetType.Kind != TypeVoid {
		value = e.assignmentText(effect.Value, targetType)
	}
	isImportedStore := false
	if info.isAbsolute {
		_, isImportedStore = e.importSlotValue(info.absolute)
	}
	aggregate := targetType != nil && (targetType.Kind == TypeStruct || targetType.Kind == TypeArray)
	width := int(effect.Width / 8)
	srcTyp := e.valueType(effect.Value.GetId())
	swapBE := e.isBigEndian() && info.local == nil && !isImportedStore &&
		(width == 2 || width == 4 || width == 8) &&
		(srcTyp == nil || (srcTyp.Kind != TypeVec128 && srcTyp.Kind != TypeStruct && srcTyp.Kind != TypeArray))
	targetSize := int64(0)
	if targetType != nil {
		targetSize = targetType.SizeBytes()
	}
	localLimit := targetSize
	if info.local != nil {
		if rem := localRemainingBytes(info); rem > 0 {
			localLimit = rem
		}
	}
	if !aggregate && typ != nil && typ.Kind == TypeFloat && targetType != nil && targetType.Kind != TypeFloat {
		// Store IEEE-754 float bytes into a non-float recovered field/slot
		// without truncating the floating-point value to an integer.
		if swapBE && int64(width) == typ.SizeBytes() {
			uName := uintTypeName(int64(width))
			fmt.Fprintf(&e.out, "    { %s __reify_fv = (%s)(%s); %s __reify_fvi = 0; memcpy((void *)&__reify_fvi, (const void *)&__reify_fv, %d); __reify_fvi = %s; memcpy((void *)&(%s), (const void *)&__reify_fvi, %d); }\n",
				CTypeName(typ), CTypeName(typ), value, uName, width, wrapBSwap("__reify_fvi", int64(width)), target, width)
			return
		}
		fmt.Fprintf(&e.out, "    { %s __reify_fv = (%s)(%s); memcpy((void *)&(%s), (const void *)&__reify_fv, %d); }\n",
			CTypeName(typ), CTypeName(typ), value, target, typ.SizeBytes())
		return
	}
	if !aggregate && e.readableC && !swapBE && !e.isPointerOperand(effect.Value) &&
		!e.isPointerValueText(value) && !isRenderedStringLiteral(value) &&
		(width == 2 || width == 4 || width == 8) &&
		(typ == nil || integerCType(typ)) && (targetType == nil || integerCType(targetType)) &&
		(srcTyp == nil || integerCType(srcTyp)) {
		if ref, scalarTyp, ok := e.readableFrameScalarRef(info, int64(width)); ok {
			stored := value
			if scalarTyp != nil {
				from := e.exprCType(effect.Value)
				if from == nil {
					from = srcTyp
				}
				stored = assignText(scalarTyp, from, stored)
			}
			e.writeStatement(fmt.Sprintf("    %s = %s;", ref, stored))
			return
		}
	}
	pointerStore := (srcTyp != nil && srcTyp.Kind == TypePointer) || e.isPointerOperand(effect.Value) ||
		e.isPointerValueText(value) || e.readablePointerText(value)
	simplePointerStore := pointerStore && !readableHasTopLevelAddSub(value)
	if !aggregate && e.readableC && e.p.bits == 64 && !e.isBigEndian() && int64(width) == e.p.pointerSize &&
		simplePointerStore &&
		(typ == nil || pointerCType(typ) || integerCType(typ)) &&
		(targetType == nil || pointerCType(targetType) || integerCType(targetType)) {
		if ref, ok := e.readableFramePointerRef(info, int64(width)); ok {
			stored := value
			if !e.isPointerValueText(value) && !e.readablePointerText(value) {
				stored = "(void *)(" + value + ")"
			}
			e.writeStatement(fmt.Sprintf("    %s = %s;", ref, stored))
			return
		}
	}
	if !aggregate && effect.Width == 8 && !e.isPointerOperand(effect.Value) &&
		(typ == nil || integerCType(typ)) && (targetType == nil || integerCType(targetType)) &&
		(srcTyp == nil || integerCType(srcTyp)) {
		if ref, ok := e.frameByteRef(info); ok {
			byteTyp := &CType{Kind: TypeUInt, Bits: 8, Size: 1}
			byteValue := e.assignmentText(effect.Value, byteTyp)
			if e.isPointerValueText(byteValue) || e.isPointerValueText(value) || strings.Contains(byteValue, "(uintptr_t)") {
				expr := byteValue
				if e.isPointerValueText(value) {
					expr = strings.TrimSpace(value)
				}
				e.writeStatement(fmt.Sprintf("    __reify_store_u8(%s, %s);", offsetExpression("frame", info.disp), expr))
				return
			}
			e.writeStatement(fmt.Sprintf("    %s = %s;", ref, byteValue))
			return
		}
	}
	if !aggregate && (e.overlappingFrameOps[effect] || e.maybeUnalignedAccess(info, int64(width))) {
		if rawPtr, ok := e.overlapAddressExpr(info, "void *"); ok {
			storeTyp := typ
			if storeTyp == nil || storeTyp.Kind == TypeVoid {
				storeTyp = targetType
			}
			if storeTyp != nil && storeTyp.Kind != TypeVoid && width > 0 {
				if e.readableC && !e.isBigEndian() && width > 0 && (width == 1 || width == 2 || width == 4 || width == 8) &&
					(typ == nil || (!isAggregateCType(typ) && typ.Kind != TypeFloat && typ.Kind != TypeVec128)) &&
					(srcTyp == nil || (!isAggregateCType(srcTyp) && srcTyp.Kind != TypeFloat && srcTyp.Kind != TypeVec128)) {
					if (typ != nil && typ.Kind == TypePointer) || (srcTyp != nil && srcTyp.Kind == TypePointer) {
						if e.p.bits == 64 && width == int(e.p.pointerSize) && (typ == nil || typ.Kind == TypePointer || integerCType(typ)) && (targetType == nil || targetType.Kind == TypePointer || integerCType(targetType)) {
							fmt.Fprintf(&e.out, "    __reify_ptr_store(%s, %s);\n", rawPtr, value)
							return
						}
					} else {
						fmt.Fprintf(&e.out, "    __reify_store_u%d(%s, (%s)(%s));\n", width*8, rawPtr, uintTypeName(int64(width)), value)
						return
					}
				}
				if swapBE {
					if typ != nil && typ.Kind == TypeFloat && int64(width) == typ.SizeBytes() {
						uName := uintTypeName(int64(width))
						fmt.Fprintf(&e.out, "    { %s __reify_fv = (%s)(%s); %s __reify_fvi = 0; memcpy((void *)&__reify_fvi, (const void *)&__reify_fv, %d); __reify_fvi = %s; memcpy(%s, (const void *)&__reify_fvi, %d); }\n",
							CTypeName(typ), CTypeName(typ), value, uName, width, wrapBSwap("__reify_fvi", int64(width)), rawPtr, width)
						return
					}
					uName := uintTypeName(int64(width))
					fmt.Fprintf(&e.out, "    { %s __reify_sv = %s; memcpy(%s, (const void *)&__reify_sv, %d); }\n",
						uName, wrapBSwap("(uintptr_t)("+value+")", int64(width)), rawPtr, width)
					return
				}
				fmt.Fprintf(&e.out, "    { %s __reify_sv = (%s)(%s); memcpy(%s, (const void *)&__reify_sv, %d); }\n",
					CTypeName(storeTyp), CTypeName(storeTyp), value, rawPtr, width)
				return
			}
		}
	}
	if aggregate || (targetSize > 0 && width > int(targetSize)) {
		if aggregate && targetSize > 0 && (width == 0 || int64(width) > targetSize) {
			width = int(targetSize)
		}
		if width <= 0 && aggregate && targetType.SizeBytes() > 0 {
			width = int(targetType.SizeBytes())
		}
		if width <= 0 {
			width = 8
		}
		if info.local != nil && localLimit > 0 && width > int(localLimit) {
			width = int(localLimit)
		}
		effSrcTyp := srcTyp
		if effSrcTyp == nil || (effSrcTyp.Kind != TypeVec128 && effSrcTyp.Kind != TypeStruct) {
			effSrcTyp = typ
		}
		if effSrcTyp != nil && (effSrcTyp.Kind == TypeVec128 || effSrcTyp.Kind == TypeStruct) {
			fmt.Fprintf(&e.out, "    { %s __reify_sv = (%s); memcpy((void *)&(%s), (const void *)&__reify_sv, %d); }\n",
				CTypeName(effSrcTyp), value, target, width)
			return
		}
		if swapBE && typ != nil && typ.Kind == TypeFloat && (width == 4 || width == 8) {
			uName := uintTypeName(int64(width))
			fmt.Fprintf(&e.out, "    { %s __reify_fv = (%s)(%s); %s __reify_fvi = 0; memcpy((void *)&__reify_fvi, (const void *)&__reify_fv, %d); __reify_fvi = %s; memcpy((void *)&(%s), (const void *)&__reify_fvi, %d); }\n",
				CTypeName(typ), CTypeName(typ), value, uName, width, wrapBSwap("__reify_fvi", int64(width)), target, width)
			return
		}
		// Always stage through a compound literal so we never take & of a
		// non-lvalue expression (e.g., pointer arithmetic rvalue) and the source
		// buffer is always at least `width` bytes wide.
		var source string
		if typ != nil && typ.Kind == TypeFloat {
			if typ.Bits == 32 {
				source = fmt.Sprintf("(const void *)&((float){ (float)(%s) })", value)
			} else {
				source = fmt.Sprintf("(const void *)&((double){ (double)(%s) })", value)
			}
		} else if width == 1 {
			source = fmt.Sprintf("(const void *)&((uint8_t){ (uint8_t)(uintptr_t)(%s) })", value)
		} else if width == 2 {
			vExpr := fmt.Sprintf("(uint16_t)(uintptr_t)(%s)", value)
			if swapBE {
				vExpr = wrapBSwap("(uintptr_t)("+value+")", 2)
			}
			source = fmt.Sprintf("(const void *)&((uint16_t){ %s })", vExpr)
		} else if width == 4 {
			vExpr := fmt.Sprintf("(uint32_t)(uintptr_t)(%s)", value)
			if swapBE {
				vExpr = wrapBSwap("(uintptr_t)("+value+")", 4)
			}
			source = fmt.Sprintf("(const void *)&((uint32_t){ %s })", vExpr)
		} else if width <= 8 {
			vExpr := fmt.Sprintf("(uint64_t)(uintptr_t)(%s)", value)
			if swapBE && width == 8 {
				vExpr = wrapBSwap("(uintptr_t)("+value+")", 8)
			}
			source = fmt.Sprintf("(const void *)&((uint64_t){ %s })", vExpr)
		} else {
			words := (width + 7) / 8
			source = fmt.Sprintf("(const void *)&((uint64_t[%d]){ (uint64_t)(uintptr_t)(%s) })", words, value)
		}
		e.writeStatement(fmt.Sprintf("    memcpy((void *)&(%s), %s, %d);", target, source, width))
		return
	}
	if targetType == nil || targetType.Kind == TypeVoid {
		targetType = typ
	}
	if targetType != nil && targetType.Kind == TypePointer && e.p != nil && effect.Width > 0 && int(effect.Width)*8 < e.p.bits {
		targetType = unsignedType(int64(effect.Width))
	}
	valIsPtr := (srcTyp != nil && srcTyp.Kind == TypePointer) || e.isPointerOperand(effect.Value) || isRenderedStringLiteral(value) ||
		(e.readableC && targetType != nil && targetType.Kind != TypePointer && strings.Contains(value, "__reify_p32("))
	if valIsPtr && (targetType == nil || targetType.Kind == TypeVoid) && effect.Width > 0 && effect.Width <= 64 {
		targetType = unsignedType(int64(effect.Width / 8))
	}
	dstIsPtr := targetType != nil && targetType.Kind == TypePointer
	dstIsInt := targetType != nil && (targetType.Kind == TypeInt || targetType.Kind == TypeUInt || targetType.Kind == TypeBool || targetType.Kind == TypeChar)
	dstIs32StructPtr := e.p != nil && e.p.bits == 32 && dstIsPtr && (strings.Contains(target, "->") || strings.Contains(target, "."))
	if swapBE {
		if targetType != nil && targetType.Kind == TypeFloat && (width == 4 || width == 8) {
			uName := uintTypeName(int64(width))
			fmt.Fprintf(&e.out, "    { %s __reify_fv = (%s)(%s); %s __reify_fvi = 0; memcpy((void *)&__reify_fvi, (const void *)&__reify_fv, %d); __reify_fvi = %s; memcpy((void *)&(%s), (const void *)&__reify_fvi, %d); }\n",
				CTypeName(targetType), CTypeName(targetType), value, uName, width, wrapBSwap("__reify_fvi", int64(width)), target, width)
			return
		}
		swapped := wrapBSwap("(uintptr_t)("+value+")", int64(width))
		if dstIs32StructPtr {
			fmt.Fprintf(&e.out, "    %s = (__typeof__(%s))(uintptr_t)(%s);\n", target, target, swapped)
			return
		}
		if dstIsPtr {
			if e.p != nil && e.p.bits == 64 {
				fmt.Fprintf(&e.out, "    %s = %s;\n", target, e.pointerAddressCast(CTypeName(targetType), swapped))
			} else {
				fmt.Fprintf(&e.out, "    %s = (%s)(uintptr_t)(%s);\n", target, CTypeName(targetType), swapped)
			}
			return
		}
		fmt.Fprintf(&e.out, "    %s = (%s)(%s);\n", target, CTypeName(targetType), swapped)
		return
	}
	if dstIs32StructPtr {
		fmt.Fprintf(&e.out, "    %s = (__typeof__(%s))(uintptr_t)(%s);\n", target, target, value)
		return
	}
	if dstIsPtr && !valIsPtr {
		if e.p != nil && e.p.bits == 64 {
			fmt.Fprintf(&e.out, "    %s = %s;\n", target, assignText(targetType, e.exprCType(effect.Value), value))
		} else {
			fmt.Fprintf(&e.out, "    %s = (%s)%s;\n", target, CTypeName(targetType), e.wrapPtr32(value))
		}
		return
	}
	if dstIsInt && valIsPtr {
		if e.readableC {
			macro := "__reify_ptr_bits"
			if targetType.Bits <= 32 {
				macro = "__reify_ptr_bits32"
			}
			fmt.Fprintf(&e.out, "    %s = %s(%s);\n", target, macro, wrapMacroArg(strings.TrimSpace(value)))
		} else if e.p != nil && e.p.bits == 64 && targetType.Bits == 64 {
			fmt.Fprintf(&e.out, "    %s = (%s)(%s);\n", target, CTypeName(targetType), value)
		} else {
			fmt.Fprintf(&e.out, "    %s = (%s)(uintptr_t)(%s);\n", target, CTypeName(targetType), value)
		}
		return
	}
	if valIsPtr && !dstIsPtr && (targetType == nil || integerCType(targetType)) &&
		e.readableC && e.p != nil && e.p.bits == 64 && !e.isBigEndian() &&
		(width == 1 || width == 2 || width == 4) &&
		info.base == "frame" && info.index == "" && info.local == nil && !info.isAbsolute {
		fmt.Fprintf(&e.out, "    __reify_store_u%d(%s, %s);\n", width*8, offsetExpression("frame", info.disp), value)
		return
	}
	if info.local != nil {
		info.local.noteSpill(info, effect.Width, e.declNameTypes[rawValue], true)
	}
	src := e.exprCType(effect.Value)
	if targetType != nil && integerCType(targetType) && (e.isPointerValueText(value) || e.readablePointerText(value)) {
		src = &CType{Kind: TypePointer, Size: e.p.pointerSize}
	}
	if targetType != nil && pointerCType(targetType) && !e.isPointerValueText(value) && !e.readablePointerText(value) {
		src = &CType{Kind: TypeUInt, Bits: int64(e.p.pointerSize) * 8, Size: int64(e.p.pointerSize)}
	}
	e.writeStatement(fmt.Sprintf("    %s = %s;", target, assignText(targetType, src, value)))
}

func localRemainingBytes(info addressInfo) int64 {
	if info.local == nil || info.local.Local == nil {
		return 0
	}
	rel := info.disp - info.local.Offset
	if rel < 0 {
		return 0
	}
	if info.index != "" {
		typ := info.local.Local.Type
		if typ != nil && typ.Kind == TypeArray && typ.Elem != nil {
			elemSize := typ.Elem.SizeBytes()
			if elemSize > 0 && rel < elemSize {
				return elemSize - rel
			}
		}
		return 0
	}
	size := info.local.Local.Size
	if size <= 0 && info.local.Local.Type != nil {
		size = info.local.Local.Type.SizeBytes()
	}
	if size <= 0 || rel >= size {
		return 0
	}
	return size - rel
}

func (e *ssaEmitter) maybeUnalignedAccess(info addressInfo, width int64) bool {
	if unalignedRawAccess(info, width) {
		return true
	}
	if width < 2 || info.local != nil || info.failed || e == nil || e.noExterns || e.artifact == nil || e.artifact.Image == nil {
		return false
	}
	if info.isAbsolute || info.base == "frame" || (info.base == "" && info.raw == "") {
		return false
	}
	// A known pointer/array base type establishes the element type and natural
	// alignment. unalignedRawAccess above already rejected offsets or strides
	// that are not multiples of the access width. Scalar elements and resolved
	// members can therefore use a direct typed access instead of staging every
	// word through memcpy.
	if info.baseType != nil && (info.baseType.Kind == TypePointer || info.baseType.Kind == TypeArray) {
		elem := elemType(info.baseType)
		if elem == nil || (elem.Kind != TypeStruct && elem.Kind != TypeArray) {
			return false
		}
		if suffix, _, ok := e.resolveMember(elem, info.disp); ok && suffix != "" {
			return false
		}
	}
	base := info.base
	if base == "" {
		base = info.raw
	}
	if base != "" {
		if decl := e.declaredType(base); decl != nil && (decl.Kind == TypePointer || decl.Kind == TypeArray) {
			elem := elemType(decl)
			if elem == nil || (elem.Kind != TypeStruct && elem.Kind != TypeArray) {
				return false
			}
			if suffix, _, ok := e.resolveMember(elem, info.disp); ok && suffix != "" {
				return false
			}
		}
	}
	return true
}

func unalignedRawAccess(info addressInfo, width int64) bool {
	if width < 2 || info.local != nil || info.failed {
		return false
	}
	if info.disp%width != 0 {
		return true
	}
	if info.index != "" && info.stride > 0 && info.stride%width != 0 {
		return true
	}
	return false
}

func (e *ssaEmitter) rawAddressExpr(info addressInfo) (string, bool) {
	if info.local != nil || info.failed {
		return "", false
	}
	if info.isAbsolute {
		if e.data != nil {
			if blob, offset, ok := e.data.ensure(info.absolute); ok {
				return e.data.pointerExpr(blob, offset), true
			}
		}
		return fmt.Sprintf("0x%xULL", info.absolute), true
	}
	base := info.base
	if base == "" {
		base = info.raw
	}
	if base == "" {
		return "", false
	}
	e.noteRawAccess(base)
	baseExpr := fmt.Sprintf("((uintptr_t)(%s))", base)
	if e.p != nil && e.p.bits == 64 && (base == "frame" || strings.HasPrefix(base, "__reify_data_")) {
		// frame and data arrays are uint8_t pointers, so byte offsets can be
		// added directly without the integer bridge.
		baseExpr = base
	}
	if e.p != nil && e.p.bits == 32 && !e.noExterns && base != "frame" && !strings.HasPrefix(base, "__reify_data_") {
		baseExpr = fmt.Sprintf("__reify_p32((uintptr_t)(%s))", base)
	}
	if info.index != "" {
		scaled := e.indexText(info.index)
		if info.stride > 1 {
			scaled = fmt.Sprintf("((%s) * %d)", scaled, info.stride)
		}
		if addr, ok := e.dataBaseOffset(base, info.disp, fmt.Sprintf("((uint64_t)(uintptr_t)(%s) + (%s))", base, scaled)); ok {
			return addr, true
		}
		return offsetExpression(fmt.Sprintf("(%s + ((uintptr_t)(%s)))", baseExpr, scaled), info.disp), true
	}
	if addr, ok := e.dataBaseOffset(base, info.disp, base); ok {
		return addr, true
	}
	return offsetExpression(baseExpr, info.disp), true
}

// rawPointerAddressExpr returns a pointer-typed address expression when the
// 64-bit target permits direct pointer arithmetic. memcpy accepts any object
// pointer, so callers can skip a second cast around the address.
func (e *ssaEmitter) rawPointerAddressExpr(info addressInfo) (string, bool) {
	if info.local != nil || info.failed || e.p == nil || e.p.bits != 64 {
		return "", false
	}
	if info.isAbsolute {
		if e.data != nil {
			if blob, offset, ok := e.data.ensure(info.absolute); ok {
				return e.data.pointerExpr(blob, offset), true
			}
		}
		return "", false
	}
	base := info.base
	if base == "" {
		base = info.raw
	}
	if base == "" {
		return "", false
	}
	e.noteRawAccess(base)
	scaledIndex := func() string {
		scaled := e.indexText(info.index)
		if info.stride > 1 {
			scaled = fmt.Sprintf("((%s) * %d)", scaled, info.stride)
		}
		return scaled
	}
	// Preserve the absolute-data relocation branch in rawAddressExpr.
	if base != "frame" && info.disp > 0 && e.data != nil {
		if _, _, ok := e.data.ensure(uint64(info.disp)); ok {
			return "", false
		}
	}
	if base == "frame" || strings.HasPrefix(base, "__reify_data_") {
		expr := base
		if info.index != "" {
			expr = fmt.Sprintf("(%s + (%s))", expr, scaledIndex())
		}
		if info.disp != 0 {
			expr = offsetExpression(expr, info.disp)
		}
		return expr, true
	}
	// The emitted declaration is the authority for the C expression type.
	// An inferred pointer over an integer temporary still needs the address
	// cast in the fallback path.
	decl := e.declaredType(base)
	if decl == nil || (decl.Kind != TypePointer && decl.Kind != TypeArray) {
		return "", false
	}
	if info.index == "" && info.disp == 0 {
		return base, true
	}
	bytePointer := false
	if decl != nil && (decl.Kind == TypePointer || decl.Kind == TypeArray) && decl.Elem != nil {
		el := decl.Elem
		bytePointer = el.Kind == TypeChar || ((el.Kind == TypeUInt || el.Kind == TypeInt) && el.Bits <= 8)
	}
	expr := base
	if !bytePointer {
		expr = fmt.Sprintf("((uint8_t *)(%s))", base)
	}
	if info.index != "" {
		expr = fmt.Sprintf("(%s + (%s))", expr, scaledIndex())
	}
	if info.disp != 0 {
		expr = offsetExpression(expr, info.disp)
	}
	return expr, true
}

// readableCPointer reports whether the rendered operand is a declared C
// pointer expression. SSA pointer inference can mark integer loop counters as
// pointers, so only a pointer declaration or the frame array qualifies.
func (e *ssaEmitter) readableCPointer(v ssa.Value, text string) bool {
	_ = v
	if e == nil || text == "" {
		return false
	}
	return e.readablePointerText(text)
}

func (e *ssaEmitter) readablePointerText(text string) bool {
	s := strings.TrimSpace(text)
	if s == "" {
		return false
	}
	// Remove parentheses that enclose the whole expression.
	for strings.HasPrefix(s, "(") {
		if close := matchingParen(s, 0); close == len(s)-1 {
			s = strings.TrimSpace(s[1:close])
			continue
		}
		break
	}
	// A pointer cast yields a pointer expression.
	if strings.HasPrefix(s, "(") {
		if close := matchingParen(s, 0); close > 1 {
			inner := s[1:close]
			if strings.Contains(inner, "*") && !strings.ContainsAny(inner, "+-*/=;,&|") {
				return true
			}
		}
	}
	if strings.HasPrefix(s, "__reify_ptr_load(") {
		return true
	}
	// Split at the first top-level additive operator. A pointer base plus or
	// minus an integer keeps the pointer type; subtracting two pointers does
	// not.
	depth := 0
	firstOp := -1
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '+', '-':
			if depth != 0 || i == 0 {
				continue
			}
			prev := strings.TrimSpace(s[:i])
			if prev == "" {
				continue
			}
			last := prev[len(prev)-1]
			if strings.ContainsRune("+-*/%&|^<>!=(", rune(last)) {
				continue
			}
			firstOp = i
			i = len(s)
		}
	}
	if firstOp > 0 {
		left := strings.TrimSpace(s[:firstOp])
		right := strings.TrimSpace(s[firstOp+1:])
		if !e.readablePointerText(left) {
			return false
		}
		return !e.readablePointerText(right)
	}
	token := s
	if cut := strings.IndexAny(token, " \t([{"); cut >= 0 {
		token = token[:cut]
	}
	if token == "" || !validIdentifier(token) {
		return false
	}
	if token == "frame" || (e.frameStorage != "" && token == e.frameStorage) ||
		token == "__reify_tls" || token == "__reify_gs" || token == "__reify_stack32" ||
		strings.HasPrefix(token, "__reify_data_") {
		return true
	}
	if t := e.declNameTypes[token]; t != nil && pointerCType(t) {
		return true
	}
	return false
}

// readableBytePointerOperand casts a pointer arithmetic base to byte
// addressing only when its pointee is not already one byte wide.
func (e *ssaEmitter) readableBytePointerOperand(v ssa.Value, text string) string {
	token := strings.TrimSpace(text)
	for len(token) >= 2 && token[0] == '(' && matchingParen(token, 0) == len(token)-1 {
		token = strings.TrimSpace(token[1 : len(token)-1])
	}
	if info := e.declNameTypes[token]; info != nil && pointerCType(info) && info.Elem != nil {
		if info.Kind == TypePointer && info.Elem.Kind != TypeVoid && info.Elem.SizeBytes() > 1 {
			return "((uint8_t *)(" + text + "))"
		}
	}
	if t := e.exprCType(v); t != nil && pointerCType(t) {
		if t.Kind == TypePointer && t.Elem != nil && t.Elem.Kind == TypeVoid {
			return text
		}
		if t.Kind == TypePointer && t.Elem != nil && t.Elem.SizeBytes() == 1 {
			return text
		}
	}
	return "((uint8_t *)(" + text + "))"
}

// frameByteRef renders a direct uint8_t lvalue for a frame-relative byte
// access when readable mode can skip overlap-safe memcpy staging.
func (e *ssaEmitter) frameByteRef(info addressInfo) (string, bool) {
	if e == nil || !e.readableC || info.failed || info.base != "frame" || info.local != nil ||
		info.isAbsolute || info.index != "" || info.stride != 0 {
		return "", false
	}
	return fmt.Sprintf("frame[%d]", info.disp), true
}

// readableFrameScalarRef returns a direct naturally aligned scalar lvalue for
// a frame access in readable mode. It never applies to big-endian targets.
func (e *ssaEmitter) readableFrameScalarRef(info addressInfo, width int64) (string, *CType, bool) {
	if e == nil || !e.readableC || e.isBigEndian() || info.failed || info.base != "frame" ||
		info.local != nil || info.isAbsolute || info.index != "" || info.stride != 0 {
		return "", nil, false
	}
	switch width {
	case 1:
		return fmt.Sprintf("frame[%d]", info.disp), &CType{Kind: TypeUInt, Bits: 8, Size: 1}, true
	case 2, 4, 8:
	default:
		return "", nil, false
	}
	typ := &CType{Kind: TypeUInt, Bits: width * 8, Size: width}
	if ref, ok := e.frameElement(info, typ); ok {
		return ref, typ, true
	}
	return "", nil, false
}

// readableFramePointerRef returns a direct naturally aligned pointer lvalue
// for a frame access in readable mode.
func (e *ssaEmitter) readableFramePointerRef(info addressInfo, width int64) (string, bool) {
	if e == nil || !e.readableC || e.isBigEndian() || info.failed || info.base != "frame" ||
		info.local != nil || info.isAbsolute || info.index != "" || info.stride != 0 ||
		e.p == nil || e.p.bits != 64 || width != int64(e.p.pointerSize) {
		return "", false
	}
	return e.frameElement(info, &CType{Kind: TypePointer, Elem: &CType{Kind: TypeVoid}})
}

func (e *ssaEmitter) overlapAddressExpr(info addressInfo, targetType string) (string, bool) {
	if ptr, ok := e.rawPointerAddressExpr(info); ok {
		return ptr, true
	}
	raw, ok := e.rawAddressExpr(info)
	if !ok {
		return "", false
	}
	return e.pointerAddressCast(targetType, raw), true
}

func (e *ssaEmitter) effectType(effect *ssamachine.Effect) *CType {
	var val ssa.Value
	if effect.Kind == ssamachine.Load {
		val = effect.Result
	} else {
		val = effect.Value
	}
	if val != nil && val.GetType() != nil {
		name := val.GetType().String()
		if strings.HasPrefix(name, "f") {
			if typ := e.cType(val.GetType()); typ != nil && typ.Kind == TypeFloat {
				return typ
			}
		}
	}
	if effect.Width > 0 {
		// Effect widths are in bits; the type helpers take a byte size.
		bytes := int64((effect.Width + 7) / 8)
		if effect.Signed || e.savedInt(effect) != "" {
			return signedType(bytes)
		}
		return unsignedType(bytes)
	}
	return unsignedType(e.p.pointerSize)
}

// ----- types and constants --------------------------------------------------

func (e *ssaEmitter) cType(typ ssa.Type) *CType {
	if typ == nil {
		return unsignedType(e.p.pointerSize)
	}
	name := typ.String()
	switch typ.GetTypeKind() {
	case ssa.StringTypeKind:
		if e.p.pointerSize == 4 {
			return cTypeCharPtr4
		}
		if e.p.pointerSize == 8 {
			return cTypeCharPtr8
		}
		return &CType{Kind: TypePointer, Elem: cTypeChar, Size: e.p.pointerSize}
	case ssa.BooleanTypeKind:
		return cTypeBool
	case ssa.NumberTypeKind:
		if name == "size_t" {
			size := *unsignedType(e.p.pointerSize)
			size.Alias = name
			return &size
		}
		if strings.HasPrefix(name, "ptr") {
			return e.p.pointerType()
		}
		if name == "v128" {
			return cTypeVec128
		}
		if strings.HasPrefix(name, "f") {
			bits := typeBits(name, 64)
			if bits == 32 {
				return cTypeF32
			}
			if bits == 64 {
				return cTypeF64
			}
			return &CType{Kind: TypeFloat, Bits: int64(bits), Size: int64(bits / 8)}
		}
		bits := typeBits(name, 64)
		if isUnsignedSpelling(name) {
			// lowir2ssa spells an unsigned integer iN and a signed one intN.
			// Keeping the distinction here keeps the rendered C unsigned.
			return unsignedType(int64((bits + 7) / 8))
		}
		return signedType(int64((bits + 7) / 8))
	case ssa.AnyTypeKind, ssa.UndefinedTypeKind, ssa.NullTypeKind:
		return unsignedType(e.p.pointerSize)
	}
	return unsignedType(e.p.pointerSize)
}

// Unsigned values use iN in LowIR and uintN in symbol definitions.
func isUnsignedSpelling(name string) bool {
	width, ok := strings.CutPrefix(name, "uint")
	if !ok {
		width, ok = strings.CutPrefix(name, "i")
	}
	if !ok || width == "" {
		return false
	}
	for _, char := range width {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func typeBits(name string, fallback int) int {
	bits := 0
	for _, r := range name {
		if r >= '0' && r <= '9' {
			bits = bits*10 + int(r-'0')
		}
	}
	if bits == 0 {
		return fallback
	}
	return bits
}

func (e *ssaEmitter) constantExpression(constant *ssa.ConstInst) string {
	if constant == nil {
		return "0"
	}
	raw := constant.GetRawValue()
	switch value := raw.(type) {
	case nil:
		return "0"
	case bool:
		if value {
			return "1"
		}
		return "0"
	case string:
		if expr, ok := e.tlsBaseExpr(value); ok {
			return expr
		}
		if symName, ok := strings.CutPrefix(value, "x86.reloc."); ok && symName != "" {
			ident := sanitizeCIdentifier(symName)
			if e.usedRelocSymbols == nil {
				e.usedRelocSymbols = make(map[string]bool)
			}
			e.usedRelocSymbols[ident] = true
			return fmt.Sprintf("((uint64_t)(uintptr_t)&%s)", ident)
		}
		if strings.HasPrefix(value, "load:") {
			if effect := e.loadResultByMarker(constant.GetId()); effect != nil && effect.Result != nil {
				return e.valueName(effect.Result.GetId())
			}
			return "0"
		}
		return strconv.Quote(value)
	case int:
		return e.integerExpression(uint64(value), constant)
	case int8:
		return e.integerExpression(uint64(value), constant)
	case int16:
		return e.integerExpression(uint64(value), constant)
	case int32:
		return e.integerExpression(uint64(value), constant)
	case int64:
		return e.integerExpression(uint64(value), constant)
	case uint:
		return e.integerExpression(uint64(value), constant)
	case uint8:
		return e.integerExpression(uint64(value), constant)
	case uint16:
		return e.integerExpression(uint64(value), constant)
	case uint32:
		return e.integerExpression(uint64(value), constant)
	case uint64:
		return e.integerExpression(value, constant)
	case *big.Int:
		if value.IsUint64() {
			return e.integerExpression(value.Uint64(), constant)
		}
		return "0"
	case float32:
		return formatFloat32(value)
	case float64:
		return formatFloat64(value)
	}
	return "0"
}

func formatFloat32(value float32) string {
	bits := math.Float32bits(value)
	if bits == 0x80000000 {
		return "(-0.0f)"
	}
	f := float64(value)
	if math.IsNaN(f) {
		return "(0.0f / 0.0f)"
	}
	if math.IsInf(f, 1) {
		return "(1.0f / 0.0f)"
	}
	if math.IsInf(f, -1) {
		return "(-1.0f / 0.0f)"
	}
	text := strconv.FormatFloat(f, 'g', -1, 32)
	if !strings.ContainsAny(text, ".eE") {
		text += ".0"
	}
	return text + "f"
}

func formatFloat64(value float64) string {
	bits := math.Float64bits(value)
	if bits == 0x8000000000000000 {
		return "(-0.0)"
	}
	if math.IsNaN(value) {
		return "(0.0 / 0.0)"
	}
	if math.IsInf(value, 1) {
		return "(1.0 / 0.0)"
	}
	if math.IsInf(value, -1) {
		return "(-1.0 / 0.0)"
	}
	text := strconv.FormatFloat(value, 'g', -1, 64)
	if !strings.ContainsAny(text, ".eE") {
		text += ".0"
	}
	return text
}

// floatCastPointerOperand recognizes a numeric float cast whose operand is a
// pointer expression. The emitter sometimes types a raw pointer-bit transfer
// as a float conversion; reinterpreting pointer bits avoids invalid C casts.
func floatCastPointerOperand(rendered string, is32 bool) (string, bool) {
	prefix := "(double)("
	closer := ")"
	if is32 {
		prefix = "(float)("
	}
	if !strings.HasPrefix(rendered, prefix) || !strings.HasSuffix(rendered, closer) {
		return "", false
	}
	inner := strings.TrimSpace(rendered[len(prefix) : len(rendered)-1])
	if inner == "" {
		return "", false
	}
	inner = stripOuterTextParens(inner)
	if strings.HasSuffix(inner, "_ptr") || strings.HasPrefix(inner, "__reify_ptr") || strings.HasPrefix(inner, "&") ||
		strings.HasPrefix(inner, "__reify_data_") {
		return inner, true
	}
	return "", false
}

func fpArgBitsExpr(val ssa.Value, rendered string, is32 bool) string {
	if val != nil && val.GetType() != nil && val.GetType().String() == "v128" {
		if is32 {
			return fmt.Sprintf("((%s).u32[0])", rendered)
		}
		return fmt.Sprintf("((%s).u64[0])", rendered)
	}
	if constant, ok := ssa.ToConstInst(val); ok && constant != nil {
		var bits uint64
		hasBits := false
		switch raw := constant.GetRawValue().(type) {
		case float64:
			if is32 {
				bits = uint64(math.Float32bits(float32(raw)))
			} else {
				bits = math.Float64bits(raw)
			}
			hasBits = true
		case float32:
			if is32 {
				bits = uint64(math.Float32bits(raw))
			} else {
				bits = math.Float64bits(float64(raw))
			}
			hasBits = true
		case int64:
			bits, hasBits = uint64(raw), true
		case uint64:
			bits, hasBits = raw, true
		case int32:
			bits, hasBits = uint64(uint32(raw)), true
		case uint32:
			bits, hasBits = uint64(raw), true
		case int:
			bits, hasBits = uint64(raw), true
		case uint:
			bits, hasBits = uint64(raw), true
		}
		if hasBits {
			if is32 {
				return fmt.Sprintf("0x%xU", uint32(bits))
			}
			return fmt.Sprintf("0x%xULL", bits)
		}
	}
	pointerExpr := val != nil && isPointerSSA(val.GetType())
	pointerSource := rendered
	if !pointerExpr {
		trimmed := stripOuterTextParens(strings.TrimSpace(rendered))
		if strings.HasSuffix(trimmed, "_ptr") || strings.HasPrefix(trimmed, "__reify_ptr") || strings.HasPrefix(trimmed, "&") {
			pointerExpr = true
			pointerSource = trimmed
		} else if inner, ok := floatCastPointerOperand(trimmed, is32); ok {
			pointerExpr = true
			pointerSource = inner
		}
	}
	if pointerExpr {
		if is32 {
			return fmt.Sprintf("(uint32_t)(uintptr_t)(%s)", pointerSource)
		}
		return fmt.Sprintf("(uint64_t)(uintptr_t)(%s)", pointerSource)
	}
	if is32 {
		return fmt.Sprintf("((union { float f; uint32_t u; }){ .f = (float)(%s) }).u", rendered)
	}
	return fmt.Sprintf("((union { double d; uint64_t u; }){ .d = (double)(%s) }).u", rendered)
}

// tlsBaseExpr returns the C expression for a segment base intrinsic, shifting
// PPC64's thread pointer into the middle of __reify_tls so negative offsets
// such as -0x7010 stay in bounds when not eliminated by the canary pass.
func (e *ssaEmitter) tlsBaseExpr(name string) (string, bool) {
	if name == core.TLSBaseIntrinsic && e.artifact != nil && e.artifact.Target.Architecture == core.ArchPPC64 {
		return "(uint64_t)(uintptr_t)(__reify_tls + 32768)", true
	}
	// Keep the uintptr_t step for emitted code: main's wave4 regression pins the
	// pointer-width conversion. tlsBaseExpression keeps the simplified spelling
	// used by the cast-policy unit coverage; both compile identically.
	switch name {
	case core.TLSBaseIntrinsic, "x86.segment.fs":
		return "(uint64_t)(uintptr_t)__reify_tls", true
	case "x86.segment.gs":
		return "(uint64_t)(uintptr_t)__reify_gs", true
	default:
		return "", false
	}
}

// tlsBaseExpression names a segment base the lifter recorded. The generated
// program has no thread pointer of its own, so the base is a zeroed array and
// the lowir offset is the displacement into it.
func tlsBaseExpression(name string) (string, bool) {
	switch name {
	case core.TLSBaseIntrinsic, "x86.segment.fs":
		return "(uint64_t)__reify_tls", true
	case "x86.segment.gs":
		return "(uint64_t)__reify_gs", true
	default:
		return "", false
	}
}

func widenShiftLiteral(text string) (string, bool) {
	for {
		if inner, ok := strings.CutPrefix(text, "((uint32_t)("); ok && strings.HasSuffix(inner, "))") {
			text = inner[:len(inner)-2]
			continue
		}
		if inner, ok := strings.CutPrefix(text, "(uint32_t)("); ok && strings.HasSuffix(inner, ")") {
			text = inner[:len(inner)-1]
			continue
		}
		break
	}
	if strings.HasPrefix(text, "0x") && strings.HasSuffix(text, "U") {
		return strings.TrimSuffix(text, "U") + "ULL", true
	}
	return "", false
}

// uint64Cast avoids routing non-pointer 64-bit integers through (uintptr_t),
// which would truncate high 32 bits when compiled on a 32-bit target (-m32).
func uint64Cast(expr string, isPtr bool) string {
	if isPtr {
		return fmt.Sprintf("((uint64_t)(uintptr_t)(%s))", expr)
	}
	if strings.HasSuffix(expr, "ULL") {
		return expr
	}
	return fmt.Sprintf("((uint64_t)(%s))", expr)
}

// negativeConstantForWidth reports a constant representing a negative number.
// Signed values below zero always fold; unsigned 32-bit values in
// [0x80000000, 0xffffffff] only fold for <=32-bit operations so 64-bit
// constants (such as 0x9e3779b9ULL) are never corrupted.
func negativeConstantForWidth(value ssa.Value, opBits int) (uint64, bool) {
	if value == nil {
		return 0, false
	}
	constant, ok := ssa.ToConstInst(value)
	if !ok {
		return 0, false
	}
	allowU32Sign := opBits > 0 && opBits <= 32
	switch raw := constant.GetRawValue().(type) {
	case int:
		if raw < 0 {
			return uint64(-raw), true
		}
		if allowU32Sign && uint64(raw) >= 1<<31 && uint64(raw) < 1<<32 {
			return uint64(1<<32) - uint64(raw), true
		}
	case int8:
		if raw < 0 {
			return uint64(-int64(raw)), true
		}
	case int16:
		if raw < 0 {
			return uint64(-int64(raw)), true
		}
	case int32:
		if raw < 0 {
			return uint64(-int64(raw)), true
		}
	case int64:
		if raw < 0 {
			return uint64(-raw), true
		}
		if allowU32Sign && uint64(raw) >= 1<<31 && uint64(raw) < 1<<32 {
			return uint64(1<<32) - uint64(raw), true
		}
	case uint32:
		if allowU32Sign && raw >= 1<<31 {
			return uint64(1<<32) - uint64(raw), true
		}
	case uint:
		if allowU32Sign && uint64(raw) >= 1<<31 && uint64(raw) < 1<<32 {
			return uint64(1<<32) - uint64(raw), true
		}
	case uint64:
		if allowU32Sign && raw >= 1<<31 && raw < 1<<32 {
			return uint64(1<<32) - raw, true
		}
	}
	return 0, false
}

func negativeConstant(value ssa.Value, widths ...int64) (uint64, bool) {
	raw, ok := constInt(value)
	if !ok {
		return 0, false
	}
	bits := int64(32)
	if len(widths) > 0 {
		bits = widths[0]
	}
	n := signedConstant(uint64(raw), int(bits))
	if n >= 0 {
		return 0, false
	}
	return -uint64(n), true
}

func (e *ssaEmitter) literalAt(address uint64) (string, bool) {
	text, ok := e.artifact.StringAt(address, 256)
	return text, ok && len(text) >= 2
}

func charPointerType(t *CType) bool {
	return t != nil && t.Kind == TypePointer && t.Elem != nil && t.Elem.Kind == TypeChar && t.Alias == ""
}

func (e *ssaEmitter) declaredStringCall(value ssa.Value) bool {
	call, ok := ssa.ToCall(value)
	if !ok || len(e.typedExterns) == 0 {
		return false
	}
	callee, _ := e.fn.GetValueById(call.Method)
	f, ok := callee.(*ssa.Function)
	if !ok {
		return false
	}
	decl := e.typedExterns[e.emittedName(f.GetName())]
	return decl != nil && charPointerType(decl.Return)
}

// A merge of string addresses has the same C type as each input. Require
// every edge to resolve, including edges from blocks emitted later.
func (e *ssaEmitter) stringPhi(value ssa.Value) bool {
	phi, ok := ssa.ToPhi(value)
	if !ok || len(phi.Edge) < 2 {
		return false
	}
	for _, id := range phi.Edge {
		input, _ := e.fn.GetValueById(id)
		if e.declaredStringCall(input) {
			continue
		}
		constant, ok := ssa.ToConstInst(input)
		if !ok {
			return false
		}
		address, ok := constAddress(constant)
		if !ok {
			return false
		}
		if _, ok := e.literalAt(address); !ok {
			return false
		}
	}
	return true
}

// A recovered byte address can be a numeric offset viewed as a
// pointer. Its difference from a separately recovered base is a
// machine-word subtraction, not a distance within a single C array.
func (e *ssaEmitter) wordDifference(right ssa.Value, leftText, rightText string) bool {
	if addr, ok := differenceBase(right); ok && e.differenceBases[addr] {
		return true
	}
	if _, ok := ssa.ToBinOp(right); ok && right != nil && isPointerSSA(right.GetType()) {
		return true
	}
	const recovered = "((uint8_t *)("
	return strings.HasPrefix(leftText, recovered) || strings.HasPrefix(rightText, recovered)
}

func differenceBase(v ssa.Value) (uint64, bool) {
	// A loop-invariant register may reach the subtraction through a
	// trivial merge. Do not infer a common base for a choice of objects.
	if phi, ok := v.(*ssa.Phi); ok && len(phi.Edge) > 0 {
		for _, id := range phi.Edge[1:] {
			if id != phi.Edge[0] {
				return 0, false
			}
		}
		v, _ = phi.GetValueById(phi.Edge[0])
	}
	if cast, ok := v.(*ssa.TypeCast); ok && isPointerSSA(cast.GetType()) {
		v, _ = cast.GetValueById(cast.Value)
	}
	c, _ := v.(*ssa.ConstInst)
	return constAddress(c)
}

func (e *ssaEmitter) integerExpression(value uint64, constant *ssa.ConstInst) string {
	// A folded float constant whose raw payload remained an integer bit pattern
	// must render as its IEEE-754 floating-point value, never as raw integer bits.
	if constant != nil && constant.GetType() != nil && constant.GetType().GetTypeKind() == ssa.NumberTypeKind {
		switch constant.GetType().String() {
		case "f32":
			return formatFloat32(math.Float32frombits(uint32(value)))
		case "f64":
			return formatFloat64(math.Float64frombits(value))
		}
	}
	if e.differenceBases[value] {
		if blob, offset, ok := e.data.ensure(value); ok {
			return "(void *)" + e.data.pointerExpr(blob, offset)
		}
		return fmt.Sprintf("(void *)(0x%xULL)", value)
	}
	// A constant that points at a printable, NUL-terminated string is a string
	// reference in the source, not an opaque data offset. Render the literal so
	// a reader does not have to resolve __reify_data_N + offset by hand.
	if e.artifact != nil && e.canConstantBeAddress(value, constant) {
		if sec, ok := e.artifact.Image.SectionAt(value); ok && !e.data.inExecutable(value) && !isNonUserDataSection(sec.Name) {
			if text, ok := e.artifact.StringAt(value, 256); ok && len(text) >= 2 {
				// In explicit inline-data mode, a packed NUL-separated multi-string
				// table (e.g. PCRE2's "no error\0no match\0...") must keep its
				// contiguous __reify_data_N address so loops walking past the first
				// NUL terminator read subsequent entries instead of past a C literal.
				packedTable := false
				if !e.data.external && !e.data.codeOnly && e.inlineDataLimit == 0 {
					next1 := value + uint64(len(text)) + 1
					if t2, ok2 := e.artifact.StringAt(next1, 128); ok2 && len(t2) >= 2 {
						next2 := next1 + uint64(len(t2)) + 1
						if t3, ok3 := e.artifact.StringAt(next2, 128); ok3 && len(t3) >= 2 {
							packedTable = true
						}
					}
				}
				if !packedTable {
					return strconv.Quote(text)
				}
			}
		}
	}
	if e.canConstantBeAddress(value, constant) {
		if cname, ok := e.funcByAddr[value]; ok && !isPureArithmeticConst(constant, e.activeEffectUsedIDs()) {
			return fmt.Sprintf("(uint64_t)(uintptr_t)(&%s)", cname)
		}
		if blob, offset, ok := e.data.ensure(value); ok {
			return e.data.text(blob, offset)
		}
	}
	if value == 0 {
		return "0"
	}
	return fmt.Sprintf("0x%xULL", value)
}

func (e *ssaEmitter) canConstantBeAddress(value uint64, constant *ssa.ConstInst) bool {
	if value == 0 {
		return false
	}
	if constant != nil && constant.GetType() != nil {
		typ := constant.GetType()
		if typ.GetTypeKind() == ssa.BooleanTypeKind {
			return false
		}
		name := typ.String()
		if strings.HasPrefix(name, "f") || name == "v128" {
			return false
		}
		switch name {
		case "i1", "u1", "i8", "u8", "int8", "uint8", "byte",
			"i16", "u16", "int16", "uint16":
			return false
		case "i32", "u32", "int32", "uint32":
			if e.p.pointerSize == 8 {
				isExec := e.artifact != nil && e.artifact.Image != nil &&
					strings.EqualFold(e.artifact.Image.ObjectType, "ET_EXEC")
				if !isExec && value < 0x100000 {
					return false
				}
				if value < 0x10000 {
					return false
				}
			}
		case "i64", "u64", "int64", "uint64":
			if e.p.pointerSize == 8 && e.artifact != nil && e.artifact.Format == core.FormatELF &&
				e.artifact.Target.Architecture == core.ArchAMD64 && e.artifact.Image != nil &&
				strings.EqualFold(e.artifact.Image.ObjectType, "ET_DYN") && value < 0x100000 &&
				isPureArithmeticConst(constant, e.activeEffectUsedIDs()) {
				return false
			}
		}
	}
	if value < 0x400 {
		relocatable := e.artifact != nil && e.artifact.Image != nil &&
			(e.artifact.Format == core.FormatCOFF || strings.EqualFold(e.artifact.Image.ObjectType, "ET_REL") || strings.Contains(strings.ToLower(e.artifact.Image.ObjectType), "object"))
		isPtr := constant != nil && constant.GetType() != nil && (strings.Contains(constant.GetType().String(), "ptr") || strings.Contains(constant.GetType().String(), "*"))
		if !relocatable && !isPtr {
			return false
		}
	}
	return true
}

func isPureArithmeticConst(c *ssa.ConstInst, effectUsed map[int64]bool) bool {
	if c == nil || (effectUsed != nil && effectUsed[c.GetId()]) {
		return false
	}
	users := c.GetUsers()
	if len(users) == 0 {
		return false
	}
	var allUsersBinOp func(list ssa.Users, depth int) bool
	allUsersBinOp = func(list ssa.Users, depth int) bool {
		for _, u := range list {
			if u == nil {
				return false
			}
			switch tu := u.(type) {
			case *ssa.BinOp:
				if tu.Op == ssa.OpEq || tu.Op == ssa.OpNotEq {
					return false
				}
				if effectUsed != nil && effectUsed[tu.GetId()] {
					return false
				}
				if tu.Op == ssa.OpAdd || tu.Op == ssa.OpSub {
					for _, bu := range tu.GetUsers() {
						if bu == nil {
							continue
						}
						if effectUsed != nil && effectUsed[bu.GetId()] {
							return false
						}
						switch tbu := bu.(type) {
						case *ssa.Call:
							return false
						case *ssa.TypeCast:
							castTyp := tbu.GetType()
							if isPointerSSA(castTyp) || (castTyp != nil && typeBits(castTyp.String(), 0) == 64) {
								if effectUsed != nil && effectUsed[tbu.GetId()] {
									return false
								}
								for _, cu := range tbu.GetUsers() {
									if cu == nil {
										continue
									}
									if effectUsed != nil && effectUsed[cu.GetId()] {
										return false
									}
									if _, isCall := cu.(*ssa.Call); isCall {
										return false
									}
								}
							}
						}
					}
				}
			case *ssa.TypeCast:
				if depth >= 3 || (effectUsed != nil && effectUsed[tu.GetId()]) {
					return false
				}
				cu := tu.GetUsers()
				if len(cu) == 0 || !allUsersBinOp(cu, depth+1) {
					return false
				}
			default:
				return false
			}
		}
		return true
	}
	return allUsersBinOp(users, 0)
}

func (e *ssaEmitter) loadResultByMarker(id int64) *ssamachine.Effect {
	for _, effect := range e.loadResults {
		if effect == nil || effect.Result == nil {
			continue
		}
		if markerID(effect.Result) == id {
			return effect
		}
	}
	return nil
}

func markerID(value ssa.Value) int64 {
	if value == nil {
		return 0
	}
	if constant, ok := ssa.ToConstInst(value); ok {
		raw, _ := constant.GetRawValue().(string)
		if strings.HasPrefix(raw, "load:") {
			return value.GetId()
		}
	}
	if cast, ok := ssa.ToTypeCast(value); ok {
		_ = cast
	}
	return 0
}

func isLoadMarker(value ssa.Value) bool {
	if value == nil {
		return false
	}
	if constant, ok := ssa.ToConstInst(value); ok {
		raw, _ := constant.GetRawValue().(string)
		return strings.HasPrefix(raw, "load:")
	}
	// A reify conversion materializes a memory read as an undefined value plus
	// a memory fact. The fact alone is not enough: a folded read records its
	// fact at the reused value, so only an undefined value stands for a read
	// the renderer has to write back. A TypeCast of a load marker is its own
	// SSA cast instruction and must not be suppressed as a load marker.
	if _, ok := ssa.ToUndefined(value); !ok {
		return false
	}
	program := value.GetProgram()
	if program == nil {
		return false
	}
	for _, op := range program.MemFacts().OpsBySite(value.GetId()) {
		if op != nil && op.OpKind == int64(ssadb.MemOpLoad) && op.TargetID > 0 {
			return true
		}
	}
	return false
}

func constAddress(constant *ssa.ConstInst) (uint64, bool) {
	if constant == nil {
		return 0, false
	}
	switch value := constant.GetRawValue().(type) {
	case int64:
		return uint64(value), true
	case int32:
		return uint64(uint32(value)), true
	case int:
		return uint64(value), true
	case uint64:
		return value, true
	case uint32:
		return uint64(value), true
	case uint:
		return uint64(value), true
	case *big.Int:
		if value.IsUint64() {
			return value.Uint64(), true
		}
	}
	return 0, false
}

// ----- address analysis -----------------------------------------------------

type addressInfo struct {
	base       string
	baseType   *CType
	disp       int64
	index      string
	stride     int64
	absolute   uint64
	isAbsolute bool
	raw        string
	failed     bool
	local      *ssaLocal
	// id is the SSA value whose recovered type applies to this address.
	id int64
}

type recoveredLookup struct {
	id    int64
	depth int
}

type cachedAnalyze struct {
	info   addressInfo
	height int
}

type phiAnalyzeMemo struct {
	info         addressInfo
	cycleMask    uint64
	maskOverflow bool
	height       int
	depthHit     bool
}

type phiAnalyzeFrame struct {
	id   int64
	memo map[recoveredLookup]phiAnalyzeMemo
}

// foldedExpression replaces one over-long inline expression. The placeholder
// is a plain zero: it is a valid integer, pointer or float constant, so the
// statement still compiles while the report says the value was not resolved.
func (e *ssaEmitter) foldedExpression(value ssa.Value, reason string) string {
	if !e.exprFoldDiag {
		e.exprFoldDiag = true
		e.partial = true
		message := fmt.Sprintf("%s: nested expression folded at depth %d", e.fn.GetName(), maxInlineExprDepth)
		if reason == "width" {
			message = fmt.Sprintf("%s: nested expression folded at %d bytes", e.fn.GetName(), maxInlineExprBytes)
		}
		e.diags = append(e.diags, core.Diagnostic{Code: "expression-folded", Message: message})
	}
	return "0 /* reify: nested expression folded */"
}

func (e *ssaEmitter) clearAnalyzeCache() {
	if e.denseLen > 0 {
		e.analyzeGen++
		if e.analyzeGen == 0 {
			clear(e.analyzeMarks)
			e.analyzeGen = 1
		}
		clear(e.analyzeEntries)
		e.analyzeEntries = e.analyzeEntries[:0]
	}
	if e.analyzeCache != nil {
		if len(e.analyzeCache) <= 4096 {
			clear(e.analyzeCache)
		} else {
			e.analyzeCache = nil
		}
	}
	if e.analyzeDepthCache != nil {
		if len(e.analyzeDepthCache) <= 4096 {
			clear(e.analyzeDepthCache)
		} else {
			e.analyzeDepthCache = nil
		}
	}
}

func (e *ssaEmitter) invalidateAnalyzeIDs(ids ...int64) {
	if e.denseLen > 0 {
		for _, id := range ids {
			if off := id - e.denseBase; uint64(off) < uint64(e.denseLen) {
				e.analyzeMarks[off] = 0
			}
		}
	}
	if len(e.analyzeCache) > 0 {
		for _, id := range ids {
			delete(e.analyzeCache, id)
		}
	}
	if len(e.analyzeDepthCache) > 0 {
		for _, id := range ids {
			for depth := 0; depth <= 17; depth++ {
				delete(e.analyzeDepthCache, recoveredLookup{id: id, depth: depth})
			}
		}
	}
}

// recoveredID finds the value behind a cast or constant offset whose recovered
// type applies to the address. A call argument such as &head->name has no memory
// op of its own, but the load of head does.
// recoveredID finds the value behind a cast or constant offset whose recovered
// type applies to the address. A call argument such as &head->name has no memory
// op of its own, but the load of head does.
func (e *ssaEmitter) lookupPredIndex(to *ssa.BasicBlock, fromID int64) (int, bool) {
	if to == nil {
		return 0, false
	}
	if len(to.Preds) <= 8 {
		for i, p := range to.Preds {
			if p == fromID {
				return i, true
			}
		}
		return 0, false
	}
	idx, ok := e.predIndex[to.GetId()][fromID]
	return idx, ok
}

func (e *ssaEmitter) recoveredID(value ssa.Value, depth int) int64 {
	if value == nil || depth > 8 || e.model == nil || len(e.model.Recovered) == 0 || (e.ctx != nil && e.ctx.Err() != nil) {
		return 0
	}
	id := value.GetId()
	off := id - e.denseBase
	dense := uint64(off) < uint64(e.denseLen)
	if dense {
		prevVal := e.recoveredDense[off]
		if prevVal > 0 {
			return prevVal
		}
		if prevVal == -1 {
			return 0
		}
		if prevVal <= -2 && depth >= int(-prevVal-2) {
			return 0
		}
		if e.recoveredType(id) != nil {
			e.recoveredDense[off] = id
			return id
		}
		e.recoveredDense[off] = -1
	} else {
		if e.recoveredType(id) != nil {
			return id
		}
		prevVal, hadPrev := e.recoveredByID[id]
		if hadPrev {
			if prevVal > 0 {
				return prevVal
			}
			if prevVal == -1 {
				return 0
			}
			failedAt := int(-prevVal - 2)
			if depth >= failedAt {
				return 0
			}
		}
		if e.recoveredByID == nil {
			e.recoveredByID = make(map[int64]int64)
		}
		e.recoveredByID[id] = -1
	}
	found := int64(0)
	if cast, ok := ssa.ToTypeCast(value); ok {
		if inner, ok := e.getValue(cast.Value); ok {
			found = e.recoveredID(inner, depth+1)
		}
	} else if binop, ok := ssa.ToBinOp(value); ok {
		if inner, ok := e.getValue(binop.X); ok {
			found = e.recoveredID(inner, depth+1)
		}
		if found == 0 {
			if inner, ok := e.getValue(binop.Y); ok {
				found = e.recoveredID(inner, depth+1)
			}
		}
	} else if phi, ok := ssa.ToPhi(value); ok {
		var prev int64
		for i, edgeID := range phi.Edge {
			if i > 0 && edgeID == prev {
				continue
			}
			prev = edgeID
			if inner, ok := e.getValue(edgeID); ok {
				if f := e.recoveredID(inner, depth+1); f != 0 {
					found = f
					break
				}
			}
		}
	}
	if dense {
		if found != 0 {
			e.recoveredDense[off] = found
		} else {
			e.recoveredDense[off] = -int64(depth + 2)
		}
	} else {
		if found != 0 {
			e.recoveredByID[id] = found
		} else {
			e.recoveredByID[id] = -int64(depth + 2)
		}
	}
	return found
}

// withRecoveredType attaches the aggregate recovered for id, when one exists.
// Debug information wins: the model records recovered layouts only when it has
// no DWARF.
func (e *ssaEmitter) recoveredTypeAt(info addressInfo) *CType {
	base := info.base
	if base == "" {
		base = info.raw
	}
	if base != "" && e.derefPointees[base] != "" {
		return nil
	}
	if e.model == nil {
		return nil
	}
	return e.recoveredType(info.id)
}

func (e *ssaEmitter) withRecoveredType(info addressInfo, id int64) addressInfo {
	base := info.base
	if base == "" {
		base = info.raw
	}
	if base != "" && e.derefPointees[base] != "" {
		return info
	}
	if e.model == nil || e.model.Recovered == nil {
		return info
	}
	if typ := e.recoveredType(id); typ != nil {
		info.baseType = typ
	}
	return info
}

func (e *ssaEmitter) finishAnalyze(value ssa.Value, info addressInfo) addressInfo {
	if info.id == 0 && value != nil {
		info.id = e.recoveredID(value, 0)
	}
	if info.base == "frame" && !info.isAbsolute {
		if local := e.localAt(info.disp); local != nil {
			// Never bind an indexed frame address (e.g. frame + i*4 - 0x110)
			// to a scalar stack local, which would silently discard the index.
			if info.index == "" || (local.Local.Type != nil && local.Local.Type.Kind == TypeArray) {
				info.local = local
			}
		}
	}
	return info
}

func (e *ssaEmitter) analyze(value ssa.Value, depth int) addressInfo {
	return e.finishAnalyze(value, e.analyzeRaw(value, depth))
}

func (e *ssaEmitter) analyzeRaw(value ssa.Value, depth int) addressInfo {
	info, _, _, _, _ := e.analyzeRawTracked(value, depth)
	return info
}

func (e *ssaEmitter) analyzeRawTracked(value ssa.Value, depth int) (result addressInfo, cycleMask uint64, maskOverflow bool, height int, depthHit bool) {
	if value == nil || (e.ctx != nil && e.ctx.Err() != nil) {
		return addressInfo{failed: true}, 0, false, 0, false
	}
	// A named, truncated address already contains the low bits. Read its
	// declaration before consulting the cache used to expand its definition.
	if depth > 0 && e.readsComputedName(value) && e.activeExpr[value.GetId()] == 0 {
		if cast, ok := value.(*ssa.TypeCast); ok {
			if inner, ok := cast.GetValueById(cast.Value); ok && inner != nil && e.addressNeedsWidth(inner) {
				return addressInfo{base: e.valueName(value.GetId()), baseType: e.materializedType(value.GetId())}, 0, false, 0, false
			}
		}
	}
	if depth > 16 {
		return addressInfo{failed: true}, 0, false, 0, true
	}
	id := value.GetId()
	if idx, active := e.activePhi[id]; active {
		if idx < 64 {
			return addressInfo{failed: true}, uint64(1) << idx, false, 0, false
		}
		return addressInfo{failed: true}, 0, true, 0, false
	}
	cacheKey := recoveredLookup{id, depth}
	if e.fn != nil {
		if off := id - e.denseBase; uint64(off) < uint64(e.denseLen) {
			if e.analyzeMarks[off] == e.analyzeGen {
				idx := e.analyzeIdx[off]
				if idx < 0 {
					// Compact inline encoding for failed or trivial self-raw results.
					if idx >= -100 {
						h := int(-idx - 1)
						if depth+h <= 16 {
							return addressInfo{failed: true}, 0, false, h, false
						}
					} else {
						h := int(-idx - 1000)
						if depth+h <= 16 {
							return e.withRecoveredType(addressInfo{raw: e.valueName(id), baseType: e.lookupCachedType(id)}, id), 0, false, h, false
						}
					}
				} else {
					entry := e.analyzeEntries[idx]
					if depth+entry.height <= 16 {
						return entry.info, 0, false, entry.height, false
					}
				}
			}
		} else if entry, ok := e.analyzeCache[id]; ok && depth+entry.height <= 16 {
			return entry.info, 0, false, entry.height, false
		}
		if hit, ok := e.analyzeDepthCache[cacheKey]; ok {
			return hit, 0, false, 0, true
		}
		for i := len(e.phiStack) - 1; i >= 0; i-- {
			if m, ok := e.phiStack[i].memo[cacheKey]; ok {
				return m.info, m.cycleMask, m.maskOverflow, m.height, m.depthHit
			}
		}
	}
	result, cycleMask, maskOverflow, height, depthHit = e.analyzeRawCompute(value, id, depth)
	if result.isAbsolute && result.disp != 0 {
		result.absolute += uint64(result.disp)
		result.disp = 0
		if e.p != nil && e.p.pointerSize > 0 && e.p.pointerSize < 8 {
			result.absolute &= (uint64(1) << (8 * e.p.pointerSize)) - 1
		}
	}
	if e.fn != nil && e.exprDepth == 0 && (e.ctx == nil || e.ctx.Err() == nil) {
		if cycleMask == 0 && !maskOverflow {
			if !depthHit {
				if off := id - e.denseBase; uint64(off) < uint64(e.denseLen) {
					if result.failed && result.base == "" && result.raw == "" && result.index == "" && result.local == nil && result.baseType == nil && result.disp == 0 && !result.isAbsolute && result.id == 0 && height < 90 {
						e.analyzeIdx[off] = -1 - int32(height)
					} else if !result.failed && result.base == "" && result.index == "" && result.local == nil && result.disp == 0 && !result.isAbsolute && result.id == 0 && result.raw != "" && result.raw == e.valueName(id) && result.baseType == e.lookupCachedType(id) && height < 90 {
						e.analyzeIdx[off] = -1000 - int32(height)
					} else {
						e.analyzeIdx[off] = int32(len(e.analyzeEntries))
						e.analyzeEntries = append(e.analyzeEntries, cachedAnalyze{info: result, height: height})
					}
					e.analyzeMarks[off] = e.analyzeGen
				} else {
					if e.analyzeCache == nil {
						e.analyzeCache = make(map[int64]cachedAnalyze)
					}
					e.analyzeCache[id] = cachedAnalyze{info: result, height: height}
				}
			} else {
				if e.analyzeDepthCache == nil {
					e.analyzeDepthCache = make(map[recoveredLookup]addressInfo)
				}
				e.analyzeDepthCache[cacheKey] = result
			}
		} else {
			var targetIdx int
			if cycleMask != 0 {
				targetIdx = bits.Len64(cycleMask) - 1
			} else if len(e.phiStack) > 0 {
				targetIdx = len(e.phiStack) - 1
			} else {
				targetIdx = -1
			}
			if targetIdx >= 0 && targetIdx < len(e.phiStack) {
				if e.phiStack[targetIdx].memo == nil {
					e.phiStack[targetIdx].memo = make(map[recoveredLookup]phiAnalyzeMemo)
				}
				e.phiStack[targetIdx].memo[cacheKey] = phiAnalyzeMemo{
					info:         result,
					cycleMask:    cycleMask,
					maskOverflow: maskOverflow,
					height:       height,
					depthHit:     depthHit,
				}
			}
		}
	}
	return result, cycleMask, maskOverflow, height, depthHit
}

func (e *ssaEmitter) popPhiFrame(id int64, myIdx int, cycleMask uint64) uint64 {
	if myIdx < 64 {
		cycleMask &^= uint64(1) << myIdx
	}
	delete(e.activePhi, id)
	e.phiStack = e.phiStack[:myIdx]
	return cycleMask
}

func (e *ssaEmitter) analyzeRawCompute(value ssa.Value, id int64, depth int) (result addressInfo, cycleMask uint64, maskOverflow bool, height int, depthHit bool) {
	if e.addrWalks >= maxAddrWalks {
		if !e.addrBudgetDiag {
			e.addrBudgetDiag = true
			e.partial = true
			e.diags = append(e.diags, core.Diagnostic{
				Code:    "address-walk-budget",
				Message: fmt.Sprintf("%s: address walk stopped after %d steps; the rest of the body renders by name", e.fn.GetName(), maxAddrWalks),
			})
		}
		return addressInfo{failed: true}, 0, false, 0, false
	}
	e.addrWalks++
	if cast, ok := ssa.ToTypeCast(value); ok {
		inner, ok := e.getValue(cast.Value)
		if !ok || inner == nil {
			return addressInfo{failed: true}, 0, false, 0, false
		}
		// Carry the actual bit pattern into address arithmetic. Looking
		// through a narrowing cast would recover the pre-truncation base.
		if e.addressNeedsWidth(value) {
			text := e.valueOrExprText(value)
			if text == "" {
				return addressInfo{failed: true}, 0, false, 0, false
			}
			if folded, ok := e.zeroExtendedText(value, text); ok {
				return addressInfo{base: folded, baseType: unsignedType(8)}, 0, false, 0, false
			}
			if typ := e.exprCType(value); integerCType(typ) && typ.Bits < e.p.pointerSize*8 {
				text = "(uintptr_t)(" + text + ")"
			}
			return addressInfo{base: text, baseType: unsignedType(e.p.pointerSize)}, 0, false, 0, false
		}
		ptrBits := int64(e.p.bits)
		if ptrBits == 0 {
			ptrBits = 64
		}
		dstType := e.cType(value.GetType())
		innerType := e.cType(inner.GetType())
		if (dstType != nil && dstType.Kind != TypePointer && dstType.Bits > 0 && dstType.Bits < ptrBits) ||
			(innerType != nil && innerType.Kind != TypePointer && innerType.Bits > 0 && innerType.Bits < ptrBits) {
			return addressInfo{failed: true}, 0, false, 0, false
		}
		info, cm, ov, ch, dh := e.analyzeRawTracked(inner, depth+1)
		if info.baseType == nil {
			info.baseType = dstType
		}
		return info, cm, ov, ch + 1, dh
	}
	if constant, ok := ssa.ToConstInst(value); ok {
		if address, ok := constAddress(constant); ok {
			return addressInfo{absolute: address, isAbsolute: true}, 0, false, 0, false
		}
		return addressInfo{raw: e.constantExpression(constant)}, 0, false, 0, false
	}
	if local := e.pointerAlias[value.GetId()]; local != nil {
		return e.withRecoveredType(addressInfo{base: local.Name, baseType: local.Local.Type}, value.GetId()), 0, false, 0, false
	}
	if phi, ok := ssa.ToPhi(value); ok {
		// A loop can feed the same frame pointer back through a chain of
		// phis. Coalescing already proved the address invariant. Keep its
		// displacement so reads in the loop see the same local as stores
		// before the loop instead of dereferencing an unrelated raw slot.
		if e.deadPhis[id] && e.aliasIDs[id] != 0 && e.fn != nil {
			if anchor, ok := e.fn.GetValueById(e.resolveAlias(id)); ok && anchor != nil {
				info := e.analyzeRaw(anchor, depth+1)
				if !info.failed && info.base == "frame" && info.index == "" {
					return info, 0, false, 0, false
				}
			}
		}
		myIdx := len(e.phiStack)
		if e.activePhi == nil {
			e.activePhi = make(map[int64]int)
		}
		e.activePhi[id] = myIdx
		e.phiStack = append(e.phiStack, phiAnalyzeFrame{id: id})
		var first addressInfo
		var seenSmall [4]int64
		seenSmallN := 0
		var seenEdges map[int64]struct{}
		var prevEdgeID int64
		hasFirst := false
		for index, edgeID := range phi.Edge {
			if index > 0 && edgeID == prevEdgeID {
				continue
			}
			prevEdgeID = edgeID
			if seenEdges != nil {
				if _, dup := seenEdges[edgeID]; dup {
					continue
				}
				seenEdges[edgeID] = struct{}{}
			} else {
				dup := false
				for si := 0; si < seenSmallN; si++ {
					if seenSmall[si] == edgeID {
						dup = true
						break
					}
				}
				if dup {
					continue
				}
				if seenSmallN < len(seenSmall) {
					seenSmall[seenSmallN] = edgeID
					seenSmallN++
				} else {
					hint := len(phi.Edge)
					if hint > 64 {
						hint = 64
					}
					seenEdges = make(map[int64]struct{}, hint)
					for si := 0; si < seenSmallN; si++ {
						seenEdges[seenSmall[si]] = struct{}{}
					}
					seenEdges[edgeID] = struct{}{}
				}
			}
			edge, ok := e.getValue(edgeID)
			if !ok || edge == nil {
				cycleMask = e.popPhiFrame(id, myIdx, cycleMask)
				return e.phiFallbackInfo(value), cycleMask, maskOverflow, height, depthHit
			}
			info, cm, ov, ch, dh := e.analyzeRawTracked(edge, depth+1)
			cycleMask |= cm
			if ov {
				maskOverflow = true
			}
			if ch+1 > height {
				height = ch + 1
			}
			if dh {
				depthHit = true
			}
			if info.failed {
				cycleMask = e.popPhiFrame(id, myIdx, cycleMask)
				return e.phiFallbackInfo(value), cycleMask, maskOverflow, height, depthHit
			}
			if !hasFirst {
				first = info
				hasFirst = true
				continue
			}
			if info.base != first.base || info.raw != first.raw || info.disp != first.disp || info.index != first.index || info.stride != first.stride || info.isAbsolute != first.isAbsolute || info.absolute != first.absolute {
				cycleMask = e.popPhiFrame(id, myIdx, cycleMask)
				return e.phiFallbackInfo(value), cycleMask, maskOverflow, height, depthHit
			}
		}
		cycleMask = e.popPhiFrame(id, myIdx, cycleMask)
		return e.withRecoveredType(first, value.GetId()), cycleMask, maskOverflow, height, depthHit
	}
	if binop, ok := ssa.ToBinOp(value); ok {
		left, _ := e.getValue(binop.X)
		right, _ := e.getValue(binop.Y)
		switch binop.Op {
		case ssa.OpAdd, ssa.OpSub:
			if constant, ok := constInt(right); ok {
				info, cm, ov, ch, dh := e.analyzeRawTracked(left, depth+1)
				if !info.failed {
					if e.p.bits == 32 && info.base != "" {
						constant = int64(int32(uint32(constant)))
					}
					if info.isAbsolute {
						if binop.Op == ssa.OpSub {
							info.absolute -= uint64(constant)
						} else {
							info.absolute += uint64(constant)
						}
						if e.p.bits == 32 {
							info.absolute = uint64(uint32(info.absolute))
						}
					} else {
						if binop.Op == ssa.OpSub {
							info.disp -= constant
						} else {
							info.disp += constant
						}
						if e.p.bits == 32 && info.base != "" {
							info.disp = int64(int32(info.disp))
						}
					}
					return info, cm, ov, ch + 1, dh
				}
				return e.rawAddressText(value), cm, ov, ch + 1, dh
			}
			if binop.Op == ssa.OpAdd {
				if constant, ok := constInt(left); ok {
					info, cm, ov, ch, dh := e.analyzeRawTracked(right, depth+1)
					if !info.failed {
						if e.p.bits == 32 && info.base != "" {
							constant = int64(int32(uint32(constant)))
						}
						if info.isAbsolute {
							info.absolute += uint64(constant)
							if e.p.bits == 32 {
								info.absolute = uint64(uint32(info.absolute))
							}
						} else {
							info.disp += constant
							if e.p.bits == 32 && info.base != "" {
								info.disp = int64(int32(info.disp))
							}
						}
						return info, cm, ov, ch + 1, dh
					}
					return e.rawAddressText(value), cm, ov, ch + 1, dh
				}
				if index, stride, ok := e.indexInfo(right); ok {
					info, cm, ov, ch, dh := e.analyzeRawTracked(left, depth+1)
					if !info.failed && info.index == "" {
						info.index, info.stride = index, stride
						return info, cm, ov, ch + 1, dh
					}
					return e.rawAddressText(value), cm, ov, ch + 1, dh
				}
				if index, stride, ok := e.indexInfo(left); ok {
					info, cm, ov, ch, dh := e.analyzeRawTracked(right, depth+1)
					if !info.failed && info.index == "" {
						info.index, info.stride = index, stride
						return info, cm, ov, ch + 1, dh
					}
					return e.rawAddressText(value), cm, ov, ch + 1, dh
				}
			}
		case ssa.OpOr, ssa.OpXor:
			// Register-to-register moves on MIPS/PPC/RISC-V lower to `or dst, src, 0`,
			// `or dst, src, src` (PPC `mr`), or `xor dst, src, 0`. Unwrap identity
			// moves so frame-pointer aliases (`move $fp, $sp`) resolve to `frame`.
			if binop.Op == ssa.OpOr && binop.X == binop.Y {
				info, cm, ov, ch, dh := e.analyzeRawTracked(left, depth+1)
				return info, cm, ov, ch + 1, dh
			}
			if constant, ok := constInt(right); ok && constant == 0 {
				info, cm, ov, ch, dh := e.analyzeRawTracked(left, depth+1)
				return info, cm, ov, ch + 1, dh
			}
			if constant, ok := constInt(left); ok && constant == 0 {
				info, cm, ov, ch, dh := e.analyzeRawTracked(right, depth+1)
				return info, cm, ov, ch + 1, dh
			}
		case ssa.OpShl, ssa.OpMul:
			if index, stride, ok := e.indexInfo(value); ok {
				// Leave raw empty: value is already the scaled index term
				// (index * stride), not an independent base pointer. Setting
				// raw here caused lvalue() to fall back to base=raw and emit
				// (raw + (index * stride)), doubling the scaled index.
				return addressInfo{index: index, stride: stride}, 0, false, 0, false
			}
		}
		return e.rawAddressText(value), 0, false, 0, false
	}
	if parameter, ok := ssa.ToParameter(value); ok {
		if name, ok := e.paramNames[parameter.GetId()]; ok {
			if name == "frame" {
				return addressInfo{base: "frame", baseType: e.p.pointerType()}, 0, false, 0, false
			}
			if name == "0" {
				return addressInfo{raw: "0"}, 0, false, 0, false
			}
			if e.dfn != nil {
				for _, param := range e.dfn.Params {
					if param.Name == name {
						return addressInfo{base: name, baseType: param.Type}, 0, false, 0, false
					}
				}
			}
			return e.withRecoveredType(addressInfo{base: name, baseType: e.cType(value.GetType())}, value.GetId()), 0, false, 0, false
		}
	}
	if value.GetName() == "frame" || value.GetName() == "entry_rsp" {
		return addressInfo{base: "frame", baseType: e.p.pointerType()}, 0, false, 0, false
	}
	if _, ok := ssa.ToUndefined(value); ok {
		// A memory read is an undefined value too, but the load effect assigns
		// it, so its name is the address the C code holds.
		if e.loadResultIDs[value.GetId()] {
			info := addressInfo{raw: e.valueName(value.GetId())}
			// Keep the slot the value was loaded from. A cast such as
			// (int64_t)node then still resolves node->field by the slot type.
			// A load from a structure member takes the member type, so that a
			// char** field stays char** instead of becoming the owning object.
			if effect := e.loadResults[value.GetId()]; effect != nil && effect.Address != nil {
				rawSlot, cm, ov, ch, dh := e.analyzeRawTracked(effect.Address, depth+1)
				cycleMask = cm
				maskOverflow = ov
				height = ch + 1
				depthHit = dh
				slot := e.finishAnalyze(effect.Address, rawSlot)
				if e.inlineLoads[value.GetId()] && slot.local == nil {
					if text := e.valueOrExprText(value); text != "" {
						return addressInfo{raw: text}, cycleMask, maskOverflow, height, depthHit
					}
					return addressInfo{failed: true}, cycleMask, maskOverflow, height, depthHit
				}
				if e.savedFrameSlot && slot.local == nil && slot.base == "frame" && slot.disp == -e.p.pointerSize {
					// The saved frame pointer at the top slot is the frame
					// itself; keeping its -8 displacement shifts every local.
					info.base = "frame"
					info.baseType = e.p.pointerType()
					info.disp = 0
				} else if slot.local != nil && slot.local.Local.Type != nil {
					// A materialized load from an inferred integer slot must
					// use the loaded value. Only one incoming path may have
					// written that slot. Keep typed locals for field access.
					if !integerCType(slot.local.Local.Type) || e.inlineLoads[value.GetId()] {
						info.base = slot.local.Name
					}
					info.baseType = slot.local.Local.Type
				} else if slot.baseType != nil {
					if member, ok := e.resolveMemberType(elemType(slot.baseType), slot.disp); ok && member != nil && member.Kind != TypeVoid {
						info.baseType = member
					}
				}
			}
			return info, cycleMask, maskOverflow, height, depthHit
		}
		return addressInfo{raw: "0"}, 0, false, 0, false
	}
	if local := e.pointerAlias[value.GetId()]; local != nil {
		return e.withRecoveredType(addressInfo{base: local.Name, baseType: local.Local.Type}, value.GetId()), 0, false, 0, false
	}
	text := e.valueOrExprText(value)
	if text == "" {
		return addressInfo{failed: true}, 0, false, 0, false
	}
	return e.withRecoveredType(addressInfo{base: text, baseType: e.exprCType(value)}, value.GetId()), 0, false, 0, false
}

// phiFallbackInfo answers a phi whose incoming addresses disagree. A coalesced
// phi has no variable of its own, so its answer is the alias text.
func (e *ssaEmitter) phiFallbackInfo(value ssa.Value) addressInfo {
	if _, aliased := e.aliasIDs[value.GetId()]; aliased {
		if text, ok := e.aliasText(value); ok {
			return e.withRecoveredType(addressInfo{raw: text}, value.GetId())
		}
		return addressInfo{failed: true}
	}
	return e.rawAddressText(value)
}

func (e *ssaEmitter) rawAddressText(value ssa.Value) addressInfo {
	text := e.valueOrExprText(value)
	if text == "" {
		return addressInfo{failed: true}
	}
	return e.withRecoveredType(addressInfo{raw: text}, value.GetId())
}

func constInt(value ssa.Value) (int64, bool) {
	if value == nil {
		return 0, false
	}
	constant, ok := ssa.ToConstInst(value)
	if !ok {
		return 0, false
	}
	switch raw := constant.GetRawValue().(type) {
	case int64:
		return raw, true
	case int:
		return int64(raw), true
	case int32:
		return int64(raw), true
	case uint64:
		return int64(raw), true
	case uint32:
		return int64(raw), true
	case *big.Int:
		if raw.IsInt64() {
			return raw.Int64(), true
		}
	}
	return 0, false
}

// indexOperandText renders an address index operand as an integer. A pointer
// type cast around a loaded field describes what the register is later used
// as, not the stride arithmetic itself; emitting that cast inside a multiply
// or subscript makes the generated C invalid.
func (e *ssaEmitter) indexOperandText(value ssa.Value) string {
	for depth := 0; depth < 8 && value != nil; depth++ {
		cast, ok := ssa.ToTypeCast(value)
		if !ok {
			break
		}
		typ := e.cType(cast.GetType())
		if typ == nil || (typ.Kind != TypePointer && typ.Kind != TypeVoid) {
			break
		}
		inner, ok := e.getValue(cast.Value)
		if !ok || inner == nil {
			break
		}
		value = inner
	}
	return e.expression(value)
}

func (e *ssaEmitter) indexInfo(value ssa.Value) (string, int64, bool) {
	if value == nil {
		return "", 0, false
	}
	if cast, ok := ssa.ToTypeCast(value); ok {
		inner, ok := e.getValue(cast.Value)
		if !ok || inner == nil {
			return "", 0, false
		}
		if e.addressNeedsWidth(cast) {
			return "", 0, false
		}
		return e.indexInfo(inner)
	}
	binop, ok := ssa.ToBinOp(value)
	if !ok {
		return "", 0, false
	}
	left, _ := e.getValue(binop.X)
	right, _ := e.getValue(binop.Y)
	switch binop.Op {
	case ssa.OpShl:
		shift, ok := constInt(right)
		if !ok || shift < 0 || shift > 20 {
			return "", 0, false
		}
		return e.indexOperandText(left), int64(1) << uint(shift), true
	case ssa.OpMul:
		if stride, ok := constInt(right); ok {
			return e.indexOperandText(left), stride, true
		}
		if stride, ok := constInt(left); ok {
			return e.indexOperandText(right), stride, true
		}
	}
	return "", 0, false
}

func expressionText(value ssa.Value) string {
	if value == nil {
		return "0"
	}
	if constant, ok := ssa.ToConstInst(value); ok {
		switch raw := constant.GetRawValue().(type) {
		case int64:
			return strconv.FormatInt(raw, 10)
		case uint64:
			return strconv.FormatUint(raw, 10)
		}
	}
	return value.GetName()
}

// declaredType reports the C type a rendered name was declared with. A name
// that is not a parameter or a known local has no declaration.
func (e *ssaEmitter) declaredType(name string) *CType {
	if typ, ok := e.declNameTypes[name]; ok {
		// The declaration of this pass states one type per spelling.
		return typ
	}
	if _, temporary := parseValueName(name); temporary && e.declNameTypes != nil {
		return unsignedType(8)
	}
	for _, local := range e.locals {
		if local.Name == name || local.Local.Name == name {
			return local.Local.Type
		}
	}
	for _, param := range e.params {
		if param.Name == name {
			return param.Type
		}
	}
	// A compound expression has no declaration of its own. Let callers
	// inspect its operands without scanning every SSA name first.
	if !validIdentifier(name) {
		return nil
	}
	for id, written := range e.written {
		if written == name {
			return e.valueType(id)
		}
	}
	if id, ok := parseValueName(name); ok && e.named[id] && e.valueNames[id] == "" {
		// The default spelling names the value itself.
		return e.valueType(id)
	}
	for id, rendered := range e.valueNames {
		if rendered == name {
			return e.valueType(id)
		}
	}
	return nil
}

// indexText renders an array index. Type inference can mark a loop counter as
// a pointer when the same value is also compared with a pointer-like constant;
// a C array subscript still has to be an integer.
func (e *ssaEmitter) indexText(index string) string {
	if index == "" {
		return index
	}
	// Address recovery can put a byte-pointer cast around a masked
	// register. The index needs the masked integer, even if no operand
	// is declared as a pointer. Preserve any narrower pointer conversion.
	if inner, ok := maskedRegister(index); ok {
		if e.p != nil && e.p.pointerSize == 8 {
			return inner
		}
		return fmt.Sprintf("((uintptr_t)(%s))", index)
	}
	if strings.Contains(index, ".ptr[") {
		return fmt.Sprintf("((uint64_t)(%s))", index)
	}
	if typ := e.declaredType(index); typ != nil && (typ.Kind == TypePointer || typ.Kind == TypeArray || typ.Kind == TypeVoid) {
		return fmt.Sprintf("((uint64_t)(%s))", index)
	}
	if e.textReadsPointer(index) {
		// An index computed from a pointer is an address difference; C needs
		// the integer type spelled out.
		return fmt.Sprintf("((uint64_t)(%s))", index)
	}
	trimmed := strings.TrimSpace(index)
	for strings.HasPrefix(trimmed, "(") {
		if close := matchingParen(trimmed, 0); close == len(trimmed)-1 {
			trimmed = strings.TrimSpace(trimmed[1:close])
			continue
		}
		break
	}
	if isPointerExprText(strings.TrimSpace(index)) || isPointerExprText(trimmed) || e.readablePointerText(trimmed) {
		return fmt.Sprintf("((uint64_t)(%s))", index)
	}
	return index
}

// textReadsPointer reports that an identifier the text mentions is declared as
// a pointer. A compound expression has no single declaration, so the index
// conversion asks about its operands.
func (e *ssaEmitter) textReadsPointer(text string) bool {
	for cursor := 0; cursor < len(text); cursor++ {
		ch := text[cursor]
		if ch != '_' && !(ch >= 'a' && ch <= 'z') && !(ch >= 'A' && ch <= 'Z') {
			continue
		}
		start := cursor
		for cursor < len(text) {
			next := text[cursor]
			if next != '_' && !(next >= 'a' && next <= 'z') && !(next >= 'A' && next <= 'Z') && !(next >= '0' && next <= '9') {
				break
			}
			cursor++
		}
		if typ := e.declaredType(text[start:cursor]); typ != nil && (typ.Kind == TypePointer || typ.Kind == TypeArray || typ.Kind == TypeVoid) {
			return true
		}
	}
	return false
}

func (e *ssaEmitter) valueLocal(value ssa.Value) *ssaLocal {
	if value == nil {
		return nil
	}
	name := value.GetName()
	if name == "" {
		return nil
	}
	for _, local := range e.locals {
		if local.Name == name || local.Local.Name == name {
			return local
		}
	}
	for _, param := range e.params {
		if param.Name == name && param.Type != nil {
			return &ssaLocal{Name: name, Local: param}
		}
	}
	return nil
}

// lvalue renders the storage an effect addresses. A stack slot resolved to a
// DWARF local is the local itself. A pointer value addresses its pointee.
// noteLine records a fact about the statement being rendered. The comment is
// written after the statement, so a nested expression stays valid C.
func (e *ssaEmitter) noteLine(note string) {
	for _, existing := range e.lineNotes {
		if existing == note {
			return
		}
	}
	e.lineNotes = append(e.lineNotes, note)
}

func (e *ssaEmitter) flushLineNotes() {
	if len(e.lineNotes) == 0 {
		return
	}
	note := "/* " + strings.Join(e.lineNotes, "; ") + " */"
	if e.readableC {
		// Keep the note on the statement line, as zword does, so large
		// import-heavy functions do not double their line count.
		if b := e.out.Bytes(); len(b) > 0 && b[len(b)-1] == '\n' {
			e.out.Truncate(e.out.Len() - 1)
			e.out.WriteByte(' ')
			e.out.WriteString(note)
			e.out.WriteByte('\n')
		} else {
			e.out.WriteByte(' ')
			e.out.WriteString(note)
			e.out.WriteByte('\n')
		}
	} else {
		e.writeStatement("    " + note)
	}
	e.lineNotes = e.lineNotes[:0]
}

func (e *ssaEmitter) lvalue(info addressInfo, fallback *CType) string {
	if info.isAbsolute {
		absAddr := info.absolute + uint64(info.disp)
		if e.p != nil && e.p.bits == 32 {
			absAddr = uint64(uint32(absAddr))
		}
		if e.data != nil {
			if blob, offset, ok := e.data.ensure(absAddr); ok && e.data.codeOnly && offset < blob.size {
				if name, ok := e.absoluteElement(absAddr, blob.size-offset, fallback); ok {
					return name
				}
			}
			if blob, offset, ok := e.data.ensureReadable(absAddr); ok {
				address := e.data.pointerExpr(blob, offset)
				if info.index != "" {
					return fmt.Sprintf("(*(%s *)((uintptr_t)%s + (uintptr_t)((%s) * %d)))", CTypeName(fallback), address, e.indexText(info.index), info.stride)
				}
				return fmt.Sprintf("(*(%s *)(uintptr_t)%s)", CTypeName(fallback), address)
			}
		}
		if info.index != "" {
			return fmt.Sprintf("(*(%s *)((uintptr_t)0x%xULL + (uintptr_t)((%s) * %d)))", CTypeName(fallback), absAddr, e.indexText(info.index), info.stride)
		}
		return fmt.Sprintf("(*((%s *)(0x%xULL)))", CTypeName(fallback), absAddr)
	}
	if info.local != nil {
		local := info.local
		relative := info.disp - local.Offset
		typ := local.Local.Type
		if recovered := e.recoveredTypeAt(info); recovered != nil && typ != nil && typ.Kind == TypeInt {
			typ = recovered
			if typ.Kind == TypePointer && typ.Elem != nil && typ.Elem.Kind == TypeStruct {
				cast := fmt.Sprintf("((%s)(uintptr_t)(%s))", CTypeName(typ), local.Name)
				if suffix, _, ok := e.resolveMember(typ.Elem, relative); ok {
					return cast + "->" + strings.TrimPrefix(suffix, ".")
				}
			}
		}
		text := local.Name
		resultType := typ
		if typ != nil && typ.Kind == TypePointer {
			// The address is the stack slot that holds the pointer, so the
			// lvalue is the pointer variable itself. A pointee access is
			// rendered through the base-value path below.
		} else if typ != nil && typ.Kind == TypeArray {
			elemSize := typ.Elem.SizeBytes()
			if elemSize <= 0 {
				elemSize = 1
			}
			if info.index != "" {
				text = fmt.Sprintf("%s[%s]", text, e.indexText(info.index))
			} else {
				text = fmt.Sprintf("%s[%d]", text, relative/elemSize)
				relative %= elemSize
			}
			resultType = typ.Elem
			if suffix, resolved, ok := e.resolveMember(typ.Elem, relative); ok {
				text += suffix
				resultType = resolved
			}
		} else if typ != nil && typ.Kind == TypeStruct {
			if suffix, resolved, ok := e.resolveMember(typ, relative); ok {
				text += suffix
				resultType = resolved
			}
		} else if relative != 0 {
			return fmt.Sprintf("(*(%s *)(uintptr_t)%s)", CTypeName(fallback), offsetExpression("frame", info.disp))
		}
		_ = resultType
		return text
	}
	base := info.base
	typ := info.baseType
	baseType := info.baseType
	if recovered := e.recoveredTypeAt(info); recovered != nil {
		typ = recovered
	}
	if base == "" {
		base = info.raw
	}
	if base == "" {
		if info.index != "" {
			scaled := e.indexText(info.index)
			if info.stride > 1 {
				scaled = fmt.Sprintf("((%s) * %d)", e.indexText(info.index), info.stride)
				e.noteLine(fmt.Sprintf("stride 0x%x", info.stride))
			}
			var address string
			if info.disp > 0 && e.data != nil {
				if blob, offset, ok := e.data.ensure(uint64(info.disp)); ok {
					address = fmt.Sprintf("(%s + (%s))", e.data.pointerExpr(blob, offset), scaled)
				}
			}
			if address == "" {
				address = offsetExpression(scaled, info.disp)
			}
			return fmt.Sprintf("(*(%s *)(uintptr_t)%s)", CTypeName(fallback), address)
		}
		return fmt.Sprintf("(*(%s *)(uintptr_t)0)", CTypeName(fallback))
	}
	basePtrExpr := fmt.Sprintf("((uintptr_t)(%s))", base)
	if e.p != nil && e.p.bits == 32 && !e.noExterns && base != "frame" && !strings.HasPrefix(base, "__reify_data_") {
		basePtrExpr = fmt.Sprintf("__reify_p32((uintptr_t)(%s))", base)
	}
	if elem := elemType(typ); elem == nil || elem.Kind != TypeStruct && elem.Kind != TypeArray {
		if text, ok := e.elementAccess(info, base, fallback); ok {
			return text
		}
		// A byte fallback must also use the declared type. An inferred
		// void pointer can now be declared as a pointer to wider elements.
		if declared := e.declNameTypes[base]; declared != nil && declared.Kind == TypePointer {
			baseType = declared
		}
	}
	if info.index != "" {
		return e.indexedLvalue(info, base, typ, fallback)
	}
	if typ != nil && (typ.Kind == TypePointer || typ.Kind == TypeArray) {
		elem := elemType(typ)
		// A second pointer is the stored value, not an embedded
		// structure. Looking through it would invent another load.
		if elem != nil && elem.Kind == TypePointer {
			return e.displacedAccess(base, baseType, fallback, info.disp)
		}
		if suffix, _, ok := e.resolveMember(elem, info.disp); ok {
			originalBase := base
			if base == "frame" && typ.Kind == TypePointer && elem != nil && elem.Kind == TypeStruct {
				base = fmt.Sprintf("((%s)(uintptr_t)(%s))", CTypeName(typ), base)
			} else {
				base = e.castScalarPointer(base, typ)
			}
			if suffix == "" {
				if info.disp == 0 && e.namedPointer(base) {
					return e.derefAddress(fallback, base)
				}
				return fmt.Sprintf("(*(%s *)(uintptr_t)%s)", CTypeName(fallback), basePtrExpr)
			}
			if typ.Kind == TypePointer {
				if base != originalBase {
					return base + "->" + strings.TrimPrefix(suffix, ".")
				}
				// The declaration of the base may be less specific than the type
				// the member was resolved on, for example a parameter that the
				// signature declares void * while the layout is a recovered
				// struct. Cast only when the declaration differs, so named
				// pointers keep their readable form.
				if declared := e.declaredType(base); declared == nil || CTypeName(declared) != CTypeName(typ) {
					return fmt.Sprintf("%s->%s", castExpr(typ, base), strings.TrimPrefix(suffix, "."))
				}
				if e.p != nil && e.p.bits == 32 && !e.noExterns && base != "frame" && !e.namedPointer(base) {
					return fmt.Sprintf("((%s)%s)->%s", CTypeName(typ), basePtrExpr, strings.TrimPrefix(suffix, "."))
				}
				return base + "->" + strings.TrimPrefix(suffix, ".")
			}
			if strings.HasPrefix(suffix, "[") {
				return base + suffix
			}
			return fmt.Sprintf("%s[0]%s", base, suffix)
		}
		if address, ok := e.dataBaseOffset(base, info.disp, base); ok {
			return fmt.Sprintf("(*(%s *)(uintptr_t)(%s))", CTypeName(fallback), address)
		}
		return e.displacedAccess(base, baseType, fallback, info.disp)
	}
	if typ != nil && typ.Kind == TypeStruct {
		if suffix, _, ok := e.resolveMember(typ, info.disp); ok {
			return base + suffix
		}
	}
	if info.disp == 0 {
		return e.derefAddress(fallback, base)
	}
	if address, ok := e.dataBaseOffset(base, info.disp, base); ok {
		return fmt.Sprintf("(*(%s *)(uintptr_t)%s)", CTypeName(fallback), address)
	}
	return e.displacedAccess(base, baseType, fallback, info.disp)
}

// The byte cast already supplies the pointee of a byte access. Index
// that pointer directly. Keep subtraction for the one displacement
// whose magnitude does not fit a signed decimal literal.
func (e *ssaEmitter) displacedAccess(base string, baseType, access *CType, disp int64) string {
	pointer := e.bytePointerBase(base, baseType)
	if pointer != base && disp != -1<<63 && CTypeName(access) == "uint8_t" {
		return fmt.Sprintf("%s[%d]", pointer, disp)
	}
	return e.derefAddress(access, offsetExpression(pointer, disp))
}

// dataBaseOffset relocates a constant image displacement in base+disp accesses
// (such as bytecode[pc] where the compiler keeps table_vaddr as the displacement
// and pc as the base register) to the emitted __reify_data_N array.
func (e *ssaEmitter) dataBaseOffset(base string, disp int64, offsetExpr string) (string, bool) {
	if base == "frame" || disp <= 0 || e.data == nil {
		return "", false
	}
	blob, offset, ok := e.data.ensure(uint64(disp))
	if !ok {
		return "", false
	}
	return fmt.Sprintf("(((uint8_t *)(uintptr_t)(%s)) + ((uint64_t)(uintptr_t)(%s)))", e.data.pointerExpr(blob, offset), offsetExpr), true
}

func (e *ssaEmitter) isBERodataScalarLoad(info addressInfo, wantBytes int64, resType *CType) bool {
	if e.artifact == nil || e.artifact.Image == nil || e.artifact.Target.ByteOrder != core.BigEndian {
		return false
	}
	if wantBytes != 2 && wantBytes != 4 {
		return false
	}
	if resType == nil || (resType.Kind != TypeInt && resType.Kind != TypeUInt) {
		return false
	}
	if !info.isAbsolute {
		return false
	}
	absAddr := info.absolute + uint64(info.disp)
	if e.p.bits == 32 {
		absAddr = uint64(uint32(absAddr))
	}
	if info.index != "" {
		return false
	}
	sec, ok := e.artifact.Image.SectionAt(absAddr)
	if !ok || sec.Writable {
		return false
	}
	secLower := strings.ToLower(sec.Name)
	if strings.Contains(secLower, "got") || strings.Contains(secLower, "rel.ro") || secLower == ".opd" {
		return false
	}
	if len(e.artifact.Image.RelocationsInRange(absAddr, absAddr+uint64(wantBytes))) > 0 {
		return false
	}
	return true
}

func (e *ssaEmitter) wrapPtr32(expr string) string {
	if e.p != nil && e.p.bits == 32 && !e.noExterns {
		return fmt.Sprintf("__reify_p32((uintptr_t)(%s))", expr)
	}
	return fmt.Sprintf("(uintptr_t)(%s)", expr)
}

func (e *ssaEmitter) isBigEndian() bool {
	return e.artifact != nil && e.artifact.Target.ByteOrder == core.BigEndian
}

func uintTypeName(bytes int64) string {
	switch bytes {
	case 2:
		return "uint16_t"
	case 4:
		return "uint32_t"
	case 8:
		return "uint64_t"
	default:
		return "uint64_t"
	}
}

func wrapBSwap(expr string, wantBytes int64) string {
	switch wantBytes {
	case 2:
		return fmt.Sprintf("__builtin_bswap16((uint16_t)(%s))", expr)
	case 4:
		return fmt.Sprintf("__builtin_bswap32((uint32_t)(%s))", expr)
	case 8:
		return fmt.Sprintf("__builtin_bswap64((uint64_t)(%s))", expr)
	default:
		return expr
	}
}

// offsetExpression renders a signed displacement. A negative value becomes a
// subtraction, so the generated C does not show "+ -4096".
func offsetExpression(base string, displacement int64) string {
	switch {
	case displacement == 0:
		return base
	case displacement < 0:
		return fmt.Sprintf("(%s - 0x%x)", base, uint64(-displacement))
	default:
		return fmt.Sprintf("(%s + 0x%x)", base, uint64(displacement))
	}
}

// arrayStoreField reports the array field when a recovered direct member is
// written with a width other than its first element width.
func (e *ssaEmitter) arrayStoreField(info addressInfo, targetType *CType, effectWidth uint16) *CType {
	if targetType == nil || targetType.Kind == TypeArray || effectWidth == 0 {
		return nil
	}
	var base *CType
	if recovered := e.recoveredTypeAt(info); recovered != nil {
		base = recovered
	} else {
		base = info.baseType
	}
	for base != nil && (base.Kind == TypePointer || base.Kind == TypeArray) {
		base = base.Elem
	}
	if base == nil || base.Kind != TypeStruct || info.index != "" {
		return nil
	}
	rel := info.disp
	for _, field := range e.structFields(base) {
		if rel < field.Offset || rel >= field.Offset+field.Size {
			continue
		}
		if rel != field.Offset || field.Type == nil || field.Type.Kind != TypeArray || field.Type.Elem == nil {
			return nil
		}
		elem := field.Type.Elem
		if !integerCType(elem) || elem.Kind == TypeBool || targetType.SizeBytes() != elem.SizeBytes() {
			return nil
		}
		if elem.SizeBytes()*8 == int64(effectWidth) {
			return nil
		}
		return field.Type
	}
	return nil
}

func (e *ssaEmitter) lvalueType(info addressInfo, fallback *CType) *CType {
	// Absolute accesses dereference the requested type directly. No
	// recovered member is selected by the corresponding lvalue.
	if info.isAbsolute {
		return fallback
	}
	if info.local == nil && info.id != 0 {
		if recovered := e.recoveredTypeAt(info); recovered != nil {
			// The member text is resolved on the recovered type, so the store
			// has to convert to the type the same member access declares.
			info.baseType = recovered
		}
	}
	if info.local != nil {
		local := info.local
		relative := info.disp - local.Offset
		base := local.declarationType()
		if base != nil && base.Kind == TypePointer && relative == 0 && info.disp == local.Offset {
			// The address is the pointer variable itself, not its pointee.
			return base
		}
		if base != nil && base.Kind == TypePointer {
			if suffixType, ok := e.resolveMemberType(base.Elem, relative); ok && suffixType.Kind != TypeVoid {
				return suffixType
			}
			if base.Elem != nil && base.Elem.Kind != TypeVoid {
				return base.Elem
			}
			return fallback
		}
		if base != nil && base.Kind == TypeArray {
			elemSize := base.Elem.SizeBytes()
			if elemSize <= 0 {
				elemSize = 1
			}
			offset := relative % elemSize
			if suffixType, ok := e.resolveMemberType(base.Elem, offset); ok && suffixType.Kind != TypeVoid {
				return suffixType
			}
			if base.Elem != nil && base.Elem.Kind != TypeVoid {
				return base.Elem
			}
			return fallback
		}
		if base != nil && base.Kind == TypeStruct {
			if suffixType, ok := e.resolveMemberType(base, relative); ok && suffixType.Kind != TypeVoid {
				return suffixType
			}
		}
		if base != nil && base.Kind != TypeVoid {
			return base
		}
	}
	if info.index == "" && info.baseType != nil && (info.baseType.Kind == TypePointer || info.baseType.Kind == TypeArray) {
		if elem := info.baseType.Elem; elem == nil || elem.Kind != TypeStruct && elem.Kind != TypeArray {
			return fallback
		}
	}
	baseType := info.baseType
	if recovered := e.recoveredTypeAt(info); recovered != nil {
		baseType = recovered
	}
	if info.index != "" {
		if _, member, ok := e.indexedMember(info, baseType, fallback); ok {
			return member
		}
		return fallback
	}
	if baseType != nil {
		if info.index != "" {
			elem := elemType(baseType)
			elemSize := int64(0)
			if elem != nil {
				elemSize = elem.SizeBytes()
			}
			strideMismatch := info.stride > 0 && elemSize > 0 && elemSize != info.stride
			isVoidPtr := baseType.Kind == TypePointer && (baseType.Elem == nil || baseType.Elem.Kind == TypeVoid)
			if (baseType.Kind != TypePointer && baseType.Kind != TypeArray) ||
				(isVoidPtr && info.stride > 0 && fallback != nil && fallback.SizeBytes() != info.stride) ||
				strideMismatch {
				return fallback
			}
			if suffixType, ok := e.resolveMemberType(elem, info.disp); ok && suffixType.Kind != TypeVoid {
				return suffixType
			}
			// No member covers this displacement. lvalue dereferences
			// the byte address using the actual access type.
			return fallback
		}
		if baseType.Kind == TypePointer || baseType.Kind == TypeArray {
			elem := elemType(baseType)
			if suffix, _, ok := e.resolveMember(elem, info.disp); ok {
				if suffix == "" {
					return fallback
				}
				if suffixType, ok := e.resolveMemberType(elem, info.disp); ok && suffixType.Kind != TypeVoid {
					return suffixType
				}
				if elem != nil && elem.Kind != TypeVoid {
					return elem
				}
			}
			return fallback
		}
		if baseType.Kind == TypeStruct {
			if suffixType, ok := e.resolveMemberType(baseType, info.disp); ok {
				return suffixType
			}
		}
	}
	return fallback
}

func elemType(typ *CType) *CType {
	if typ == nil {
		return nil
	}
	switch typ.Kind {
	case TypePointer, TypeArray:
		return typ.Elem
	}
	return typ
}

// maxMemberDepth bounds a member chain. A recovered type graph can nest a
// pointer, an array and a structure arbitrarily, so the depth is capped next to
// the cycle check.
const maxMemberDepth = 32

const (
	// maxInlineExprDepth bounds how many levels of one expression the renderer
	// inlines. A cast chain that wraps a value at every level otherwise grows
	// exponentially: one 490-byte function rendered 4 MB on a 160 KB line.
	maxInlineExprDepth = 64
	// maxInlineExprBytes bounds the text of one inlined expression. Depth alone
	// does not bound a chain that reproduces the same sub-expression at every
	// level, so the rendered text is capped as well.
	maxInlineExprBytes = 1280
	// maxAddrWalks bounds the address walks of one function. Each walk is a
	// memoized graph search; the budget stops a pathological graph instead of
	// letting it run for minutes.
	maxAddrWalks = 200000
)

// memberStep is one (type, offset) pair on the member path. A repeat means the
// type graph closes into a cycle and the walk must stop.
type memberStep struct {
	typ      *CType
	relative int64
}

// resolveMember renders a struct field or an array element at a byte offset.
func (e *ssaEmitter) resolveMember(typ *CType, relative int64) (string, *CType, bool) {
	return e.resolveMemberFrom(typ, relative, nil)
}

func (e *ssaEmitter) resolveMemberFrom(typ *CType, relative int64, path []memberStep) (string, *CType, bool) {
	if typ == nil {
		return "", nil, false
	}
	for _, step := range path {
		if step.typ == typ && step.relative == relative {
			e.memberDiagnostic("member_cycle", typ, relative)
			return "", typ, true
		}
	}
	if len(path) >= maxMemberDepth {
		e.memberDiagnostic("member_depth", typ, relative)
		return "", typ, true
	}
	// Full slice expression: a sibling branch must not overwrite the path.
	path = append(path[:len(path):len(path)], memberStep{typ: typ, relative: relative})
	if typ.Kind == TypePointer || typ.Kind == TypeArray {
		return e.resolveMemberFrom(typ.Elem, relative, path)
	}
	if typ.Kind != TypeStruct {
		if relative == 0 {
			return "", typ, true
		}
		return "", nil, false
	}
	for _, field := range e.structFields(typ) {
		if relative < field.Offset || relative >= field.Offset+field.Size {
			continue
		}
		inside := relative - field.Offset
		name := field.Name
		if name == "" {
			name = fmt.Sprintf("field_0x%x_%s", field.Offset, fieldTypeSuffix(field.Type))
		}
		if field.Type != nil && field.Type.Kind == TypeArray {
			element := field.Type.Elem
			size := element.SizeBytes()
			if size > 0 {
				index := inside / size
				rest := inside % size
				suffix := fmt.Sprintf(".%s[%d]", name, index)
				if nested, resolved, ok := e.resolveMemberFrom(element, rest, path); ok {
					return suffix + nested, resolved, true
				}
				return suffix, element, true
			}
		}
		if inside == 0 {
			return "." + name, field.Type, true
		}
		// A byte inside a pointer field is not a member of its pointee. Do
		// not turn offset 2 of T ** into field->field; let the caller use
		// the byte-address path so the load stays within the pointer slot.
		if field.Type != nil && field.Type.Kind == TypePointer {
			return "", nil, false
		}
		if nested, resolved, ok := e.resolveMemberFrom(field.Type, inside, path); ok {
			return "." + name + nested, resolved, true
		}
		return "." + name, field.Type, true
	}
	return "", nil, false
}

// memberTypeLabel names a type for a diagnostic. The element walk stops at
// depth 2: a cyclic type must not make the message recurse.
func memberTypeLabel(typ *CType, depth int) string {
	if typ == nil {
		return "type"
	}
	if typ.Name != "" || depth >= 2 {
		if typ.Name != "" {
			return typ.Name
		}
		return "nested"
	}
	switch typ.Kind {
	case TypePointer:
		return "pointer(" + memberTypeLabel(typ.Elem, depth+1) + ")"
	case TypeArray:
		return "array(" + memberTypeLabel(typ.Elem, depth+1) + ")"
	case TypeStruct:
		return "struct"
	}
	return fmt.Sprintf("kind_%d", typ.Kind)
}

// memberDiagnostic records one unresolved member chain. The message is recorded
// once per (type, offset) so a repeated access cannot flood the report.
func (e *ssaEmitter) memberDiagnostic(code string, typ *CType, relative int64) {
	e.partial = true
	if e.memberDiags == nil {
		e.memberDiags = make(map[string]bool)
	}
	label := memberTypeLabel(typ, 0)
	reason := "the recovered type graph closes into a cycle"
	if code == "member_depth" {
		reason = fmt.Sprintf("the member chain exceeds %d steps", maxMemberDepth)
	}
	key := fmt.Sprintf("%s:%s:%x", code, label, relative)
	if e.memberDiags[key] {
		return
	}
	e.memberDiags[key] = true
	e.diags = append(e.diags, core.Diagnostic{
		Code:    code,
		Message: fmt.Sprintf("member chain stopped at %s offset %#x: %s", label, relative, reason),
	})
}

func (e *ssaEmitter) isParamName(name string) bool {
	for _, param := range e.params {
		if param.Name == name {
			return true
		}
	}
	return false
}

func (e *ssaEmitter) namedPointer(name string) bool {
	for _, param := range e.params {
		if param.Name == name && param.Type != nil && (param.Type.Kind == TypePointer || param.Type.Kind == TypeArray) {
			return true
		}
	}
	for _, local := range e.locals {
		if local.Name == name && local.Local.Type != nil && (local.Local.Type.Kind == TypePointer || local.Local.Type.Kind == TypeArray) {
			return true
		}
	}
	return false
}

func (e *ssaEmitter) resolveMemberType(typ *CType, relative int64) (*CType, bool) {
	_, resolved, ok := e.resolveMember(typ, relative)
	return resolved, ok
}

// ----- data blobs -----------------------------------------------------------

type ssaData struct {
	artifact *core.Artifact
	external bool
	// codeOnly keeps the symbol names but omits the initializer bytes. The
	// rendered unit documents the addresses without carrying the data.
	codeOnly bool
	readOnly bool
	missed   bool
	blobs    []*dataBlob
	index    map[uint64]int
	sorted   bool
}

func newSSAData(artifact *core.Artifact, external bool) *ssaData {
	return &ssaData{artifact: artifact, external: external, index: make(map[uint64]int)}
}

func (d *ssaData) ensure(address uint64) (*dataBlob, uint64, bool) {
	return d.ensureWithExec(address, false)
}

// ensureReadable resolves a data blob for a memory dereference, allowing
// read-only embedded data pools inside executable code sections (such as
// inline literal pools or PC-relative data tables in .text).
func (d *ssaData) ensureReadable(address uint64) (*dataBlob, uint64, bool) {
	return d.ensureWithExec(address, true)
}

func (d *ssaData) ensureWithExec(address uint64, allowExec bool) (*dataBlob, uint64, bool) {
	if d == nil || address == 0 || d.artifact == nil || d.artifact.Image == nil {
		return nil, 0, false
	}
	if blob, offset, ok := d.containing(address); ok {
		return blob, offset, true
	}
	if !allowExec && d.inExecutable(address) {
		return nil, 0, false
	}
	section, ok := d.artifact.Image.SectionAt(address)
	if !ok || section.VirtualAddress == 0 || isNonUserDataSection(section.Name) {
		return nil, 0, false
	}
	base := section.VirtualAddress
	size := section.MemorySize
	sized := false
	if symbol, ok := d.artifact.Image.SymbolAt(address); ok {
		if symbol.Kind == symbolKindObject && symbol.Size > 0 && symbol.Address != 0 {
			base = symbol.Address
			size = symbol.Size
			sized = true
		}
	}
	if size == 0 || address < base || address-base >= size {
		return nil, 0, false
	}
	// Embedded data in an executable section is always windowed around the
	// accessed address so we never serialize an entire .text section.
	if allowExec && d.inExecutable(address) && !sized && size > dataWindow {
		var okWin bool
		base, size, okWin = dataWindowRange(address, section.VirtualAddress, section.MemorySize)
		if !okWin {
			return nil, 0, false
		}
	}
	// A read-only section is a pool of unrelated objects. Recovering its
	// prefix would emit up to a megabyte for one string constant, so anchor the
	// blob at the reference instead.
	if !sized && !section.Writable && size > maxDataBlob {
		var ok bool
		base, size, ok = dataWindowRange(address, section.VirtualAddress, section.MemorySize)
		if !ok {
			return nil, 0, false
		}
	}
	if size > maxDataBlob {
		size = maxDataBlob
	}
	if address-base >= size {
		// A symbol-sized object or a writable section larger than the bound
		// still has a reference past the recovered prefix.
		var ok bool
		base, size, ok = dataWindowRange(address, section.VirtualAddress, section.MemorySize)
		if !ok {
			return nil, 0, false
		}
	}
	if existing, ok := d.index[base]; ok {
		return d.blobs[existing], address - base, true
	}
	if d.readOnly {
		d.missed = true
		return nil, 0, false
	}
	blob := &dataBlob{name: fmt.Sprintf("__reify_data_%d", len(d.blobs)), base: base, size: size, section: section.Name}
	if !d.codeOnly {
		blob.bytes = d.read(base, size)
	}
	d.index[base] = len(d.blobs)
	if len(d.blobs) > 0 && base < d.blobs[len(d.blobs)-1].base {
		d.sorted = false
	} else if len(d.blobs) == 0 {
		d.sorted = true
	}
	d.blobs = append(d.blobs, blob)
	return blob, address - base, true
}

// containing returns the blob whose recovered bytes cover address. After
// coalesce the covering blob can start before the aligned window of address, so
// a lookup by window base is not enough.
func (d *ssaData) containing(address uint64) (*dataBlob, uint64, bool) {
	if d.sorted && len(d.blobs) > 0 {
		pos := sort.Search(len(d.blobs), func(i int) bool {
			return d.blobs[i].base > address
		}) - 1
		if pos >= 0 {
			blob := d.blobs[pos]
			if address >= blob.base && address-blob.base < blob.size {
				return blob, address - blob.base, true
			}
		}
		return nil, 0, false
	}
	for _, blob := range d.blobs {
		if address >= blob.base && address-blob.base < blob.size {
			return blob, address - blob.base, true
		}
	}
	return nil, 0, false
}

// coalesce joins windows that cover adjacent or nearby addresses of one data
// section. Sparse references to a large table otherwise produce separate
// arrays, and a base-plus-index access crosses from the first array into
// memory that the C translation unit does not define.
func (d *ssaData) coalesce() {
	if len(d.blobs) < 2 {
		d.sorted = true
		d.reindex()
		return
	}
	sort.Slice(d.blobs, func(i, j int) bool { return d.blobs[i].base < d.blobs[j].base })
	d.sorted = true
	merged := make([]*dataBlob, 0, len(d.blobs))
	for _, blob := range d.blobs {
		if len(merged) > 0 {
			last := merged[len(merged)-1]
			lastEnd := last.base + last.size
			if d.sameSection(last, blob) && blob.base <= lastEnd+dataMergeGap {
				end := lastEnd
				if blob.base+blob.size > end {
					end = blob.base + blob.size
				}
				if end-last.base <= maxDataBlob {
					// Read the whole span so unreferenced entries in the gap
					// keep their image bytes. Without an artifact (unit tests)
					// the two windows are concatenated.
					var combined []byte
					if d.artifact != nil {
						combined = d.read(last.base, end-last.base)
					} else {
						combined = make([]byte, end-last.base)
						copy(combined, last.bytes)
						copy(combined[blob.base-last.base:], blob.bytes)
					}
					last.size = end - last.base
					last.bytes = combined
					continue
				}
			}
		}
		merged = append(merged, blob)
	}
	d.blobs = merged
	d.reindex()
}

// sameSection keeps a merge inside one section. The recovered bytes are read
// through one section, so joining two sections would zero the second half.
func (d *ssaData) sameSection(left, right *dataBlob) bool {
	if d.artifact == nil || d.artifact.Image == nil {
		return true
	}
	leftSection, leftOK := d.artifact.Image.SectionAt(left.base)
	rightSection, rightOK := d.artifact.Image.SectionAt(right.base)
	if !leftOK || !rightOK {
		return false
	}
	return leftSection.VirtualAddress == rightSection.VirtualAddress
}

func (d *ssaData) reindex() {
	d.index = make(map[uint64]int, len(d.blobs))
	for index, blob := range d.blobs {
		d.index[blob.base] = index
	}
}

func (d *ssaData) read(base, size uint64) []byte {
	data := make([]byte, size)
	if d.artifact == nil || d.artifact.Image == nil || d.artifact.Reader == nil {
		return data
	}
	section, ok := d.artifact.Image.SectionAt(base)
	if !ok {
		return data
	}
	delta := base - section.VirtualAddress
	if delta >= section.FileSize {
		return data
	}
	available := section.FileSize - delta
	if available > size {
		available = size
	}
	raw, err := d.artifact.Reader.Bytes(section.FileOffset+delta, available)
	if err != nil {
		return data
	}
	copy(data, raw)
	return data
}

func isExecutableArtifactAddress(artifact *core.Artifact, address uint64) bool {
	if artifact == nil || artifact.Hints == nil {
		return false
	}
	for _, region := range artifact.Hints.ExecSections {
		if address >= region.Address && address-region.Address < region.Size {
			return true
		}
	}
	return false
}

func (d *ssaData) inExecutable(address uint64) bool {
	if d == nil {
		return false
	}
	return isExecutableArtifactAddress(d.artifact, address)
}

func (d *ssaData) text(blob *dataBlob, offset uint64) string {
	if d.codeOnly {
		// No array is declared, so the address is the literal itself. A
		// literal is an integer; it needs no cast to be used as one.
		return fmt.Sprintf("0x%xULL", blob.base+offset)
	}
	if offset == 0 {
		return "(uint64_t)(uintptr_t)" + blob.name
	}
	return fmt.Sprintf("(uint64_t)(uintptr_t)(%s + %d)", blob.name, offset)
}

// pointerExpr renders a byte pointer into a blob for a cast or an address
// arithmetic. A code-only unit has no declaration, so it prints the address.
func (d *ssaData) pointerExpr(blob *dataBlob, offset uint64) string {
	if d.codeOnly {
		return fmt.Sprintf("0x%xULL", blob.base+offset)
	}
	if offset == 0 {
		return blob.name
	}
	return fmt.Sprintf("(%s + %d)", blob.name, offset)
}

func trimmedDataLen(data []byte) int {
	n := len(data)
	for n > 0 && data[n-1] == 0 {
		n--
	}
	if n == 0 {
		return 0
	}
	if len(data)-n < 256 {
		return len(data)
	}
	return n
}

func hasInitializer(blob *dataBlob) bool {
	return trimmedDataLen(blob.bytes) > 0
}

func (d *ssaData) initializerBytes() uint64 {
	var total uint64
	for _, blob := range d.blobs {
		total += uint64(trimmedDataLen(blob.bytes))
	}
	return total
}

func (d *ssaData) definition(out interface {
	Write([]byte) (int, error)
	WriteString(string) (int, error)
}, blob *dataBlob) {
	if d.external {
		fmt.Fprintf(out, "extern uint8_t %s[]; /* base 0x%x size 0x%x section %s */\n", blob.name, blob.base, blob.size, blob.section)
		return
	}
	if d.codeOnly {
		// Round-5 G8: a code-only unit carries no data symbol at all. The note
		// keeps the address and the size, and every reference prints the
		// address as a literal instead of the array name.
		fmt.Fprintf(out, "/* data omitted: 0x%x bytes at 0x%x in %s */\n", blob.size, blob.base, blob.section)
		return
	}
	nzLen := trimmedDataLen(blob.bytes)
	if nzLen == 0 {
		fmt.Fprintf(out, "static uint8_t %s[%d];\n", blob.name, blob.size)
		return
	}
	fmt.Fprintf(out, "static uint8_t %s[%d] = {\n", blob.name, blob.size)
	for index, value := range blob.bytes[:nzLen] {
		if index%16 == 0 {
			out.WriteString("    ")
		}
		fmt.Fprintf(out, "0x%02x,", value)
		if index%16 == 15 {
			out.WriteString("\n")
		} else {
			out.WriteString(" ")
		}
	}
	if nzLen%16 != 0 {
		out.WriteString("\n")
	}
	out.WriteString("};\n")
}

func binaryOperator(op ssa.BinaryOpcode) string {
	switch op {
	case ssa.OpAdd:
		return "+"
	case ssa.OpSub:
		return "-"
	case ssa.OpMul:
		return "*"
	case ssa.OpDiv:
		return "/"
	case ssa.OpMod:
		return "%"
	case ssa.OpAnd, ssa.OpAndNot:
		return "&"
	case ssa.OpOr:
		return "|"
	case ssa.OpXor:
		return "^"
	case ssa.OpShl:
		return "<<"
	case ssa.OpShr:
		return ">>"
	case ssa.OpEq:
		return "=="
	case ssa.OpNotEq:
		return "!="
	case ssa.OpLt:
		return "<"
	case ssa.OpLtEq:
		return "<="
	case ssa.OpGt:
		return ">"
	case ssa.OpGtEq:
		return ">="
	}
	return string(op)
}

func (e *ssaEmitter) structFields(typ *CType) []Field {
	if typ == nil || typ.Kind != TypeStruct {
		return nil
	}
	if def := e.model.Structs[typ.Name]; def != nil {
		return def.Fields
	}
	return nil
}

func isPointerSSA(typ ssa.Type) bool {
	if typ == nil {
		return false
	}
	return strings.HasPrefix(typ.String(), "ptr") || typ.GetTypeKind() == ssa.PointerKind
}

// isPointerUsed32 reports whether value id in a 32-bit target function is used
// as a pointer address (or pointer-carrying param/PHI/base). Promoting these
// values to void* avoids truncating 64-bit host pointers to uint32_t when
// recompiled C runs on a 64-bit host (X03/X04/X08/X09).
func (e *ssaEmitter) isPointerUsed32(function *ssa.Function, id int64) bool {
	if e == nil || e.p == nil || e.p.pointerSize >= 8 || function == nil || id == 0 {
		return false
	}
	if e.ptrUsed32Cache == nil {
		e.ptrUsed32Cache = make(map[int64]map[int64]bool, 8)
	}
	fnID := function.GetId()
	set, cached := e.ptrUsed32Cache[fnID]
	if !cached {
		set = e.computePointerUsed32(function)
		e.ptrUsed32Cache[fnID] = set
	}
	return set[id]
}

func (e *ssaEmitter) computePointerUsed32(function *ssa.Function) map[int64]bool {
	used := make(map[int64]bool, 16)
	memUsed := make(map[int64]bool, 16)
	var queue []int64
	markWith := func(v ssa.Value, fromMem bool) {
		if v == nil {
			return
		}
		if _, isConst := ssa.ToConstInst(v); isConst {
			return
		}
		// Never promote narrow 1/8/16-bit values or floats.
		if t := v.GetType(); t != nil {
			ts := t.String()
			if strings.HasPrefix(ts, "f") || ts == "i1" || ts == "bool" || ts == "v128" {
				return
			}
			if b := typeBits(ts, 0); b > 0 && b < 32 {
				return
			}
		}
		id := v.GetId()
		addedMem := fromMem && !memUsed[id]
		if addedMem {
			memUsed[id] = true
		}
		if !used[id] {
			used[id] = true
			queue = append(queue, id)
		} else if addedMem {
			queue = append(queue, id)
		}
	}
	mark := func(v ssa.Value) { markWith(v, false) }
	markMem := func(v ssa.Value) { markWith(v, true) }

	// Seed from machine memory effect addresses and ptr-typed values.
	if e.machine != nil {
		for _, eff := range e.machine.Effects[function] {
			if eff.Address != nil {
				markMem(eff.Address)
			}
		}
	}
	for _, blkID := range function.Blocks {
		blk, ok := function.GetBasicBlockByID(blkID)
		if !ok || blk == nil {
			continue
		}
		for _, pid := range blk.Phis {
			if v, ok := function.GetValueById(pid); ok && v != nil && isPointerSSA(v.GetType()) {
				mark(v)
			}
		}
		for _, iid := range blk.Insts {
			if v, ok := function.GetValueById(iid); ok && v != nil && isPointerSSA(v.GetType()) {
				mark(v)
			}
		}
	}

	isImageConstAddr := func(v ssa.Value) bool {
		if v == nil || e.artifact == nil || e.artifact.Image == nil {
			return false
		}
		c, ok := ssa.ToConstInst(v)
		if !ok || c == nil {
			return false
		}
		addr, ok := constAddress(c)
		if !ok || addr < 0x1000 {
			return false
		}
		sec, ok := e.artifact.Image.SectionAt(addr)
		return ok && sec.VirtualAddress != 0
	}
	isFrameDerived := func(v ssa.Value) bool {
		cur := v
		for depth := 0; cur != nil && depth < 16; depth++ {
			name := cur.GetName()
			if name == "frame" || name == "entry_rsp" {
				return true
			}
			if bin, ok := ssa.ToBinOp(cur); ok && (bin.Op == ssa.OpAdd || bin.Op == ssa.OpSub) {
				lx, _ := function.GetValueById(bin.X)
				ry, _ := function.GetValueById(bin.Y)
				if lx != nil && (lx.GetName() == "frame" || lx.GetName() == "entry_rsp") {
					return true
				}
				if bin.Op == ssa.OpSub {
					cur = lx
					continue
				}
				if _, rc := ssa.ToConstInst(ry); rc {
					cur = lx
					continue
				}
				if _, lc := ssa.ToConstInst(lx); lc {
					cur = ry
					continue
				}
			}
			if cast, ok := cur.(*ssa.TypeCast); ok {
				cur, _ = function.GetValueById(cast.Value)
				continue
			}
			return false
		}
		return false
	}
	hasScalarIntUser := func(v ssa.Value) bool {
		if v == nil {
			return false
		}
		vid := v.GetId()
		for _, u := range v.GetUsers() {
			if bin, ok := u.(*ssa.BinOp); ok && (bin.X == vid || bin.Y == vid) {
				switch bin.Op {
				case ssa.OpXor, ssa.OpShl, ssa.OpShr, ssa.OpMul, ssa.OpDiv, ssa.OpMod:
					return true
				}
			}
		}
		return false
	}

	isConstOrScaled := func(v ssa.Value) bool {
		if v == nil {
			return true
		}
		if _, ok := ssa.ToConstInst(v); ok {
			return true
		}
		if bin, ok := ssa.ToBinOp(v); ok && (bin.Op == ssa.OpMul || bin.Op == ssa.OpShl || bin.Op == ssa.OpShr) {
			return true
		}
		if phi, ok := ssa.ToPhi(v); ok && phi != nil {
			for _, eid := range phi.Edge {
				if ev, ok := function.GetValueById(eid); ok && ev != nil {
					if _, isC := ssa.ToConstInst(ev); isC {
						return true
					}
				}
			}
		}
		return false
	}

	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		fromMem := memUsed[id]
		propagate := func(v ssa.Value) { markWith(v, fromMem) }
		v, ok := function.GetValueById(id)
		if !ok || v == nil {
			continue
		}
		switch node := v.(type) {
		case *ssa.TypeCast:
			if inner, ok := function.GetValueById(node.Value); ok && inner != nil {
				propagate(inner)
			}
		case *ssa.Phi:
			for _, eid := range node.Edge {
				if ev, ok := function.GetValueById(eid); ok && ev != nil {
					if _, isParam := ev.(*ssa.Parameter); isParam {
						if !fromMem || hasScalarIntUser(ev) {
							continue
						}
					}
					propagate(ev)
				}
			}
		case *ssa.BinOp:
			if node.Op == ssa.OpAdd || node.Op == ssa.OpSub {
				lx, _ := function.GetValueById(node.X)
				ry, _ := function.GetValueById(node.Y)
				if node.Op == ssa.OpSub {
					propagate(lx)
				} else {
					lxKnownBase := lx != nil && (isImageConstAddr(lx) || isFrameDerived(lx) || used[lx.GetId()] || isPointerSSA(lx.GetType()))
					ryKnownBase := ry != nil && (isImageConstAddr(ry) || isFrameDerived(ry) || used[ry.GetId()] || isPointerSSA(ry.GetType()))
					if lxKnownBase && !ryKnownBase {
						propagate(lx)
					} else if ryKnownBase && !lxKnownBase {
						propagate(ry)
					} else if lxKnownBase && ryKnownBase {
						// Both sides already marked or constant bases; do not promote the other.
					} else {
						lxIdx := isConstOrScaled(lx)
						ryIdx := isConstOrScaled(ry)
						if ryIdx && !lxIdx {
							propagate(lx)
						} else if lxIdx && !ryIdx {
							propagate(ry)
						} else if !lxIdx && !ryIdx {
							// Prefer already-known pointer or parameter base.
							if _, okP := lx.(*ssa.Parameter); okP {
								propagate(lx)
							} else if _, okP := ry.(*ssa.Parameter); okP {
								propagate(ry)
							}
						}
					}
				}
			}
		}
		// Forward-propagate into PHIs that receive this pointer value.
		for _, u := range v.GetUsers() {
			if u == nil {
				continue
			}
			switch un := u.(type) {
			case *ssa.Phi:
				mark(un)
			case *ssa.BinOp:
				// pointer + index and pointer - constant stay pointers; a value
				// compared with a pointer (a loop end bound) is one too.
				ux, _ := function.GetValueById(un.X)
				uy, _ := function.GetValueById(un.Y)
				switch un.Op {
				case ssa.OpAdd:
					mark(un)
				case ssa.OpSub:
					if un.X == id && isConstOrScaled(uy) {
						mark(un)
					}
				case ssa.OpEq, ssa.OpNotEq, ssa.OpLt, ssa.OpLtEq, ssa.OpGt, ssa.OpGtEq:
					if un.X == id {
						mark(uy)
					} else {
						mark(ux)
					}
				}
			case *ssa.TypeCast:
				if t := un.GetType(); t != nil && (isPointerSSA(t) || typeBits(t.String(), 0) == 32) {
					mark(un)
				}
			}
		}
	}
	return used
}

func readableHasTopLevelAddSub(text string) bool {
	s := strings.TrimSpace(text)
	for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case '+', '-':
			if depth == 0 && i > 0 {
				prev := strings.TrimSpace(s[:i])
				if prev != "" && !strings.ContainsRune("+-*/%&|^<>!=(", rune(prev[len(prev)-1])) {
					return true
				}
			}
		}
	}
	return false
}

func isRenderedStringLiteral(text string) bool {
	s := stripOuterTextParens(strings.TrimSpace(text))
	return len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"'
}

// isPointerValueText checks a rendered operand against the emitted pointer
// declarations. An SSA alias can have no pointer type while its output name is
// declared as a pointer local, so a pointer store must still avoid assigning
// it directly to an integer byte lvalue.
func (e *ssaEmitter) isPointerValueText(text string) bool {
	name := stripOuterTextParens(strings.TrimSpace(text))
	if !isSimpleOperandToken(name) {
		return strings.HasPrefix(name, "__reify_ptr(") || strings.HasPrefix(name, "__reify_char_ptr(") ||
			strings.HasPrefix(name, "__reify_byte_ptr(") || strings.HasPrefix(name, "__reify_ptr_load(")
	}
	if name == "frame" {
		return true
	}
	if t := e.declNameTypes[name]; t != nil && (t.Kind == TypePointer || t.Kind == TypeArray) {
		return true
	}
	for _, p := range e.params {
		if p != nil && p.Name == name && p.Type != nil && (p.Type.Kind == TypePointer || p.Type.Kind == TypeArray) {
			return true
		}
	}
	return false
}

func (e *ssaEmitter) isPointerOperand(val ssa.Value) bool {
	if val == nil {
		return false
	}
	if e.integerViews[val.GetId()] {
		return false
	}
	if e.integerViewTypes[val.GetId()] != nil {
		return false
	}
	if name := e.valueName(val.GetId()); name != "" && e.integerNames[name] {
		return false
	}
	if canonical := e.aliasIDs[val.GetId()]; canonical != 0 && (e.integerViews[canonical] || e.integerViewTypes[canonical] != nil) {
		return false
	}
	if isPointerSSA(val.GetType()) {
		return true
	}
	if e.fn != nil {
		if t := e.declNameTypes[e.valueName(val.GetId())]; t != nil && (t.Kind == TypePointer || t.Kind == TypeArray) {
			return true
		}
		if pname, ok := e.paramNames[val.GetId()]; ok && pname != "" {
			for _, p := range e.params {
				if p != nil && p.Name == pname && p.Type != nil && (p.Type.Kind == TypePointer || p.Type.Kind == TypeArray) {
					return true
				}
			}
		}
		if typ := e.valueType(val.GetId()); typ != nil && (typ.Kind == TypePointer || typ.Kind == TypeArray) {
			return true
		}
	}
	return false
}

func (e *ssaEmitter) isSignedOperand(val ssa.Value) bool {
	if val == nil || val.GetType() == nil {
		return false
	}
	if val.GetType().GetTypeKind() != ssa.NumberTypeKind {
		return false
	}
	name := val.GetType().String()
	if strings.HasPrefix(name, "ptr") || strings.HasPrefix(name, "f") || isUnsignedSpelling(name) {
		return false
	}
	return true
}

func isBooleanValue(val ssa.Value) bool {
	if val == nil {
		return false
	}
	if typ := val.GetType(); typ != nil {
		if typ.GetTypeKind() == ssa.BooleanTypeKind {
			return true
		}
		name := typ.String()
		if name == "i1" || name == "int1" || name == "bool" {
			return true
		}
	}
	if binop, ok := ssa.ToBinOp(val); ok {
		switch binop.Op {
		case ssa.OpEq, ssa.OpNotEq, ssa.OpLt, ssa.OpLtEq, ssa.OpGt, ssa.OpGtEq:
			return true
		}
	}
	return false
}

func isPointerExprText(text string) bool {
	if text == "frame" || isStringLiteral(text) {
		return true
	}
	if strings.HasPrefix(text, "(&(") ||
		strings.HasPrefix(text, "((void *)") ||
		strings.HasPrefix(text, "(void *)") {
		return true
	}
	for _, prefix := range []string{
		"__reify_ptr(", "__reify_ptr_load(", "__reify_ptr_struct_",
		"__reify_byte_ptr(", "__reify_char_ptr(", "__reify_stack32(",
	} {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	// A dereference of a pointer-to-pointer lvalue has pointer type.
	if strings.HasPrefix(text, "(*(") {
		head := text
		if cut := strings.IndexByte(head, ')'); cut > 0 {
			head = head[:cut]
		}
		if strings.Contains(head, "* *") {
			return true
		}
	}
	return false
}

func (e *ssaEmitter) addressExpression(value ssa.Value, info addressInfo) (string, bool) {
	if info.failed {
		return "", false
	}
	if info.isAbsolute {
		// Integer constants are analyzed as absolute addresses; only data
		// pointers are addresses here. Scalar constants stay scalar.
		return "", false
	}
	// Only take &(...) on genuine stack locals or compute defined uintptr_t
	// offsets on the function's own frame buffer. Emitting &(((struct T *)p)->f)
	// or &(((T *)p)[i]) for arbitrary runtime registers triggers C11/UBSan
	// null-pointer member access and pointer-index overflow traps whenever p is
	// NULL or holds an integer hash/sentinel value.
	if info.local != nil {
		typ := e.valueType(value.GetId())
		lvalue := e.lvalue(info, typ)
		if address, ok := splitDerefText(lvalue); ok {
			// &(*(T *)(address)) is address itself: the dereference and the
			// address-of cancel, and the cast only named the pointee type.
			if typ != nil && typ.Kind == TypePointer && typ.Elem != nil && typ.Elem.Kind != TypeVoid {
				return "(" + CTypeName(typ) + ")(" + address + ")", true
			}
			if info.base == "frame" || pointerCType(info.baseType) || isVoidPointerCType(e.declaredType(address)) {
				return address, true
			}
			return "((uint8_t *)(" + address + "))", true
		}
		return "(&(" + lvalue + "))", true
	}
	if info.base == "frame" {
		if info.index != "" {
			scaled := e.indexText(info.index)
			if info.stride > 1 {
				scaled = fmt.Sprintf("((%s) * %d)", scaled, info.stride)
			}
			addr := offsetExpression(fmt.Sprintf("(((uintptr_t)(frame)) + ((uintptr_t)(%s)))", scaled), info.disp)
			return fmt.Sprintf("((void *)(uintptr_t)%s)", addr), true
		}
		addr := offsetExpression("frame", info.disp)
		return addr, true
	}
	return "", false
}

// markSource records the bytes one SSA instruction wrote. A line that renders
// several instructions keeps every origin, in emission order.
func (e *ssaEmitter) markSource(start, end int, id int64) {
	if e.skipSourceMap || end <= start || e.machine == nil {
		return
	}
	origin, ok := e.machine.InstructionSource[id]
	if !ok || origin.ID == 0 {
		for _, pending := range e.pendingSource {
			pendingOrigin, ok := e.machine.InstructionSource[pending]
			if !ok || pendingOrigin.ID == 0 {
				continue
			}
			e.sourceRanges = append(e.sourceRanges, sourceRange{start: start, end: end, origin: pendingOrigin})
		}
		e.pendingSource = nil
		return
	}
	e.sourceRanges = append(e.sourceRanges, sourceRange{start: start, end: end, origin: origin})
	for _, pending := range e.pendingSource {
		pendingOrigin, ok := e.machine.InstructionSource[pending]
		if !ok || pendingOrigin.ID == 0 {
			continue
		}
		e.sourceRanges = append(e.sourceRanges, sourceRange{start: start, end: end, origin: pendingOrigin})
	}
	e.pendingSource = nil
}

var (
	fourCCConstant = regexp.MustCompile(`0x([0-9a-fA-F]{8})(?:ULL)?`)
	dataBlobUse    = regexp.MustCompile(`__reify_data_(\d+)(?: \+ (\d+))?`)
	indexedUse     = regexp.MustCompile(`<<|\*|\[`)
)

// annotateIntegerSemantics appends two comments that a reader needs to decode
// the integer expression: a printable 4CC and the absolute address of a data
// table that is used with an index. Comments go at the end of the line, so the
// expression stays valid C.
func annotateIntegerSemantics(text string, sourceMap []core.SourceMapLine, blobs []*dataBlob, artifact *core.Artifact) (string, []core.SourceMapLine) {
	if len(sourceMap) == 0 {
		return text, sourceMap
	}
	byteOrder := core.LittleEndian
	if artifact != nil {
		byteOrder = artifact.Target.ByteOrder
	}
	blobByName := make(map[string]*dataBlob, len(blobs))
	for _, blob := range blobs {
		if blob != nil {
			blobByName[blob.name] = blob
		}
	}
	lines := make([]string, len(sourceMap))
	for index := range sourceMap {
		line := &sourceMap[index]
		lineText := line.Text
		var notes []string
		var seen map[string]bool

		if strings.Contains(lineText, "0x") {
			for _, match := range fourCCConstant.FindAllStringSubmatch(lineText, -1) {
				value, err := strconv.ParseUint(match[1], 16, 32)
				if err != nil {
					continue
				}
				raw := [4]byte{byte(value), byte(value >> 8), byte(value >> 16), byte(value >> 24)}
				if byteOrder == core.BigEndian {
					raw[0], raw[3] = raw[3], raw[0]
					raw[1], raw[2] = raw[2], raw[1]
				}
				printable := true
				for _, b := range raw {
					if b < 0x20 || b > 0x7e {
						printable = false
						break
					}
				}
				if !printable {
					continue
				}
				note := `4CC "` + string(raw[:]) + `"`
				if seen == nil {
					seen = make(map[string]bool, 2)
				}
				if !seen[note] {
					seen[note] = true
					notes = append(notes, note)
				}
			}
		}

		if strings.Contains(lineText, "__reify_data_") {
			trimmed := strings.TrimSpace(lineText)
			declaration := strings.HasPrefix(trimmed, "static ") || strings.HasPrefix(trimmed, "extern ")
			if !declaration && (strings.Contains(lineText, "<<") || strings.IndexByte(lineText, '*') >= 0 || strings.IndexByte(lineText, '[') >= 0) {
				for _, match := range dataBlobUse.FindAllStringSubmatch(lineText, -1) {
					blob := blobByName["__reify_data_"+match[1]]
					if blob == nil {
						continue
					}
					offset := uint64(0)
					if match[2] != "" {
						if parsed, err := strconv.ParseUint(match[2], 10, 64); err == nil {
							offset = parsed
						}
					}
					note := "table 0x" + strconv.FormatUint(blob.base+offset, 16) + " " + blob.section
					if seen == nil {
						seen = make(map[string]bool, 2)
					}
					if !seen[note] {
						seen[note] = true
						notes = append(notes, note)
					}
				}
			}
		}

		if len(notes) > 0 {
			suffix := "  /* " + strings.Join(notes, "; ") + " */"
			lineText += suffix
			line.Text += suffix
		}
		lines[index] = lineText
	}
	annotated := strings.Join(lines, "\n")
	if strings.HasSuffix(text, "\n") {
		annotated += "\n"
	}
	return annotated, sourceMap
}

// annotateIntegerSemanticsText performs the same 4CC and data-table comment
// annotation directly on rendered text without allocating a SourceMap.
func annotateIntegerSemanticsText(ctx context.Context, text string, blobs []*dataBlob, artifact *core.Artifact) string {
	if text == "" || (!strings.Contains(text, "0x") && !strings.Contains(text, "__reify_data_")) {
		return text
	}
	byteOrder := core.LittleEndian
	if artifact != nil {
		byteOrder = artifact.Target.ByteOrder
	}
	var blobByName map[string]*dataBlob
	if len(blobs) > 0 && strings.Contains(text, "__reify_data_") {
		blobByName = make(map[string]*dataBlob, len(blobs))
		for _, blob := range blobs {
			if blob != nil {
				blobByName[blob.name] = blob
			}
		}
	}
	var out strings.Builder
	anyChanged := false
	pos := 0
	lineCount := 0
	for pos < len(text) {
		if lineCount&1023 == 0 && ctx != nil && ctx.Err() != nil {
			return text
		}
		lineCount++
		nl := strings.IndexByte(text[pos:], '\n')
		var lineEnd, nextPos int
		if nl < 0 {
			lineEnd = len(text)
			nextPos = len(text)
		} else {
			lineEnd = pos + nl
			nextPos = lineEnd + 1
		}
		lineText := text[pos:lineEnd]
		var notes []string
		var seen map[string]bool
		if strings.Contains(lineText, "0x") {
			for _, match := range fourCCConstant.FindAllStringSubmatch(lineText, -1) {
				value, err := strconv.ParseUint(match[1], 16, 32)
				if err != nil {
					continue
				}
				raw := [4]byte{byte(value), byte(value >> 8), byte(value >> 16), byte(value >> 24)}
				if byteOrder == core.BigEndian {
					raw[0], raw[3] = raw[3], raw[0]
					raw[1], raw[2] = raw[2], raw[1]
				}
				printable := true
				for _, b := range raw {
					if b < 0x20 || b > 0x7e {
						printable = false
						break
					}
				}
				if !printable {
					continue
				}
				note := `4CC "` + string(raw[:]) + `"`
				if seen == nil {
					seen = make(map[string]bool, 2)
				}
				if !seen[note] {
					seen[note] = true
					notes = append(notes, note)
				}
			}
		}
		if len(blobByName) > 0 && strings.Contains(lineText, "__reify_data_") {
			trimmed := strings.TrimSpace(lineText)
			declaration := strings.HasPrefix(trimmed, "static ") || strings.HasPrefix(trimmed, "extern ")
			if !declaration && (strings.Contains(lineText, "<<") || strings.IndexByte(lineText, '*') >= 0 || strings.IndexByte(lineText, '[') >= 0) {
				for _, match := range dataBlobUse.FindAllStringSubmatch(lineText, -1) {
					blob := blobByName["__reify_data_"+match[1]]
					if blob == nil {
						continue
					}
					offset := uint64(0)
					if match[2] != "" {
						if parsed, err := strconv.ParseUint(match[2], 10, 64); err == nil {
							offset = parsed
						}
					}
					note := "table 0x" + strconv.FormatUint(blob.base+offset, 16) + " " + blob.section
					if seen == nil {
						seen = make(map[string]bool, 2)
					}
					if !seen[note] {
						seen[note] = true
						notes = append(notes, note)
					}
				}
			}
		}
		if len(notes) > 0 {
			if !anyChanged {
				out.Grow(len(text) + len(text)/8 + 1024)
				out.WriteString(text[:pos])
				anyChanged = true
			}
			out.WriteString(lineText)
			out.WriteString("  /* ")
			out.WriteString(strings.Join(notes, "; "))
			out.WriteString(" */")
			if nl >= 0 {
				out.WriteByte('\n')
			}
		} else if anyChanged {
			out.WriteString(text[pos:nextPos])
		}
		pos = nextPos
	}
	if !anyChanged {
		return text
	}
	return out.String()
}

// annotateSourceLineAddresses appends the first machine address of a rendered
// line as a C comment. Every line keeps its number, so the source map still
// answers trace --line.
func annotateSourceLineAddresses(text string, sourceMap []core.SourceMapLine) (string, []core.SourceMapLine) {
	if len(sourceMap) == 0 {
		return text, sourceMap
	}
	lines := make([]string, len(sourceMap))
	for index := range sourceMap {
		line := &sourceMap[index]
		lines[index] = line.Text
		if len(line.Instructions) == 0 {
			continue
		}
		address := line.Instructions[0].Address
		if address == 0 {
			continue
		}
		suffix := fmt.Sprintf("  // 0x%x", address)
		lines[index] += suffix
		line.Text += suffix
	}
	annotated := strings.Join(lines, "\n")
	if strings.HasSuffix(text, "\n") {
		annotated += "\n"
	}
	return annotated, sourceMap
}

// buildSourceMap resolves byte ranges to rendered line numbers. Every line is
// present, including syntax-only lines whose instruction set is empty.
func buildSourceMap(text string, ranges []sourceRange) []core.SourceMapLine {
	if len(ranges) == 0 {
		return nil
	}
	lineCount := strings.Count(text, "\n") + 1
	lineStarts := make([]int, 1, lineCount)
	lineStarts[0] = 0
	for index := 0; index < len(text); index++ {
		if text[index] == '\n' {
			lineStarts = append(lineStarts, index+1)
		}
	}
	if n := len(lineStarts); n > 0 && lineStarts[n-1] == len(text) {
		lineStarts = lineStarts[:n-1]
	}
	if len(lineStarts) == 0 {
		return nil
	}
	lines := make([]core.SourceMapLine, len(lineStarts))
	// Only allocate a per-line dedup map for lines that accumulate >8 distinct
	// origins; 99.9% of source lines carry 0-4 instructions and dedup inline
	// with zero heap map allocations.
	var largeSeen map[int]map[uint64]bool
	emptyLocs := []core.InstructionLocation{}
	trailingNewline := len(text) > 0 && text[len(text)-1] == '\n'
	for index, start := range lineStarts {
		end := len(text)
		if index+1 < len(lineStarts) {
			end = lineStarts[index+1] - 1
		} else if trailingNewline {
			end = len(text) - 1
		}
		lines[index] = core.SourceMapLine{
			Line:         index + 1,
			Text:         text[start:end],
			Instructions: emptyLocs,
		}
	}
	lineAt := func(offset int) int {
		return sort.Search(len(lineStarts), func(index int) bool { return lineStarts[index] > offset }) - 1
	}
	for _, item := range ranges {
		if item.end <= item.start || item.origin.ID == 0 {
			continue
		}
		first := lineAt(item.start)
		last := lineAt(item.end - 1)
		if first < 0 {
			first = 0
		}
		if last >= len(lines) {
			last = len(lines) - 1
		}
		originID := uint64(item.origin.ID)
		for index := first; index <= last; index++ {
			insts := lines[index].Instructions
			if len(insts) < 8 {
				dup := false
				for _, prev := range insts {
					if uint64(prev.ID) == originID {
						dup = true
						break
					}
				}
				if dup {
					continue
				}
				if len(insts) == 0 {
					lines[index].Instructions = []core.InstructionLocation{item.origin}
				} else {
					lines[index].Instructions = append(insts, item.origin)
				}
				continue
			}
			if largeSeen == nil {
				largeSeen = make(map[int]map[uint64]bool)
			}
			m := largeSeen[index]
			if m == nil {
				m = make(map[uint64]bool, len(insts)+4)
				for _, prev := range insts {
					m[uint64(prev.ID)] = true
				}
				largeSeen[index] = m
			}
			if m[originID] {
				continue
			}
			m[originID] = true
			lines[index].Instructions = append(insts, item.origin)
		}
	}
	return lines
}

// expressionTraps reports a value that must be evaluated even when nothing
// reads it: a division or a modulo can trap at run time.
func expressionTraps(value ssa.Value) bool {
	binop, ok := ssa.ToBinOp(value)
	if !ok {
		return false
	}
	return binop.Op == ssa.OpDiv || binop.Op == ssa.OpMod
}

// bytePointerBase renders base as a uint8_t pointer for a byte offset. A base
// whose declaration is already a byte pointer keeps its spelling; one cast is
// enough for any other pointer, and C builds a pointer from an integer with a
// single cast too.
func (e *ssaEmitter) bytePointerBase(base string, baseType *CType) string {
	if base == "frame" || strings.HasPrefix(base, "(frame ") {
		return base
	}
	if integerCType(baseType) {
		return base
	}
	if isVoidPointerCType(baseType) && baseType.Alias == "" {
		return base
	}
	if baseType != nil && (baseType.Kind == TypePointer || baseType.Kind == TypeArray) {
		if elem := baseType.Elem; elem != nil && (elem.Kind == TypeChar || (elem.Kind == TypeUInt && elem.Bits <= 8)) {
			return base
		}
	}
	return "((uint8_t *)(" + base + "))"
}

// sameAddress compares the address expressions before propagating one across
// a phi. Load results live in raw, so equal offsets alone would turn a linked
// list traversal into repeated reads of the first node.
func (a addressInfo) sameAddress(b addressInfo) bool {
	return a.base == b.base && a.raw == b.raw && a.disp == b.disp &&
		a.index == b.index && a.stride == b.stride &&
		a.isAbsolute == b.isAbsolute && a.absolute == b.absolute
}

// releaseSSA drops every reference from the emitter into the SSA program and
// its machine effects. It is called after header emission when ownership of
// the program has been transferred to the renderer, so the readable text
// passes run with a much smaller live heap.
func (e *ssaEmitter) releaseSSA() {
	if e == nil {
		return
	}
	e.program = nil
	e.functions = nil
	e.selected = nil
	e.functionByName = nil
	e.cNames = nil
	e.cNamesByFn = nil
	e.funcByAddr = nil
	e.funcValByAddr = nil
	e.pointerViews = nil
	e.paramViews = nil
	e.integerViews = nil
	e.integerViewTypes = nil
	e.integerNames = nil
	e.derefPointees = nil
	e.derefViews = nil
	e.elementUses = nil
	e.savedInts = nil
	e.initializedTemps = nil
	e.loopLocals = loopLocals{}
	e.differenceBases = nil
	e.absoluteUses = nil
	e.absoluteNames = nil
	e.recoveredCache = nil
	e.recoveredByID = nil
	e.byteCursors = nil
	e.analyzeCache = nil
	e.analyzeDepthCache = nil
	e.sigCache = nil
	e.ptrUsed32Cache = nil
	e.activePhi = nil
	e.phiStack = nil
	e.activeStorePlan = nil
	e.unfoldPureIDs = nil
	e.usedSyscallHelpers = nil
	e.usedMathHelpers = nil
	e.usedRelocSymbols = nil
	e.usedVecHelpers = nil
	e.usedSetjmp = false
	e.usedCppEH = false
	e.usedBranchExits = false
	e.cppEHDescCode = ""
	e.nameToID = nil
	e.names = nil
	e.fn = nil
	e.dfn = nil
	e.deadFrameStores = nil
	e.savedArgs = nil
	e.savedOrigins = nil
	e.params = nil
	e.paramNames = nil
	e.paramCType = nil
	e.inlineIDs = nil
	e.deadPhis = nil
	e.named = nil
	e.aliasIDs = nil
	e.hoistedIDs = nil
	e.hoisted = nil
	e.cseValues = nil
	e.dominators = nil
	e.activeExpr = nil
	e.resolving = nil
	e.referencedIDs = nil
	e.locals = nil
	e.valueNames = nil
	e.valCache = nil
	e.instCache = nil
	e.valueTypes = nil
	e.written = nil
	e.body.Reset()
	e.copySites = nil
	e.edgeTemps = nil
	e.phiEdgeNames = nil
	e.phiCallOrigins = nil
	e.live = liveUses{}
	e.deadLoads = nil
	e.pendingSource = nil
	e.placeholders = nil
	e.missingArgs = nil
	e.bareCalls = nil
	e.inlineLoads = nil
	e.denseBase = 0
	e.denseLen = 0
	e.valSlots = nil
	e.valSeen = nil
	e.instSlots = nil
	e.instSeen = nil
	e.typeSlots = nil
	e.recoveredDense = nil
	e.analyzeIdx = nil
	e.analyzeMarks = nil
	e.analyzeEntries = nil
	e.analyzeGen = 0
	e.constIntCache = nil
	e.constIntActive = nil
	e.collectedIDs = nil
	e.declared = nil
	e.stmtValues = nil
	e.phiValues = nil
	e.inlinedIDs = nil
	e.loadResults = nil
	e.loadResultIDs = nil
	e.effectUsedIDs = nil
	e.programEffectUsedIDs = nil
	e.effectsCollected = false
	e.pointerAlias = nil
	e.effects = nil
	e.blockStartEffects = nil
	e.overlappingFrameOps = nil
	e.byteNames = nil
	e.startEffect = nil
	e.blockStartEffects = nil
	e.blocks = nil
	e.predIndex = nil
	e.inReturn = false
	e.paramViews = nil
}

// parseRenderedFloatFunctions collects function names declared with a floating
// return type in the rendered header. Readable passes run after SSA values are
// released, so this keeps the return type available for safe cast lowering.
func parseRenderedFloatFunctions(text string) map[string]bool {
	var out map[string]bool
	eachLine(text, func(line string) {
		t := strings.TrimSpace(line)
		for _, prefix := range []string{"extern ", "static ", "inline "} {
			for strings.HasPrefix(t, prefix) {
				t = strings.TrimSpace(t[len(prefix):])
			}
		}
		if !strings.HasPrefix(t, "double ") && !strings.HasPrefix(t, "float ") {
			return
		}
		space := strings.IndexByte(t, ' ')
		if space <= 0 {
			return
		}
		rest := strings.TrimSpace(t[space+1:])
		open := strings.IndexByte(rest, '(')
		if open <= 0 {
			return
		}
		name := strings.TrimSpace(rest[:open])
		if !validCleanupIdent(name) {
			return
		}
		if out == nil {
			out = make(map[string]bool)
		}
		out[name] = true
	})
	return out
}

func eachLine(text string, visit func(string)) {
	for len(text) > 0 {
		idx := strings.IndexByte(text, '\n')
		if idx < 0 {
			visit(text)
			return
		}
		visit(text[:idx])
		text = text[idx+1:]
	}
}

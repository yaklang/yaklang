package ssa

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/samber/lo"
	"github.com/yaklang/yaklang/common/sca/dxtypes"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/diagnostics"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/utils/omap"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssa/ssautil"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	tl "github.com/yaklang/yaklang/common/yak/templateLanguage"
	"golang.org/x/sync/singleflight"
)

type ErrorLogger interface {
	NewError(ErrorKind, ErrorTag, string)
}

type GetIdIF interface {
	GetId() int64
}

type Instruction interface {
	ErrorLogger

	GetOpcode() Opcode

	// function
	GetFunc() *Function
	SetFunc(*Function)
	// block
	GetBlock() *BasicBlock
	SetBlock(*BasicBlock)
	// program
	GetProgram() *Program
	GetProgramName() string
	SetProgram(*Program)

	GetName() string
	SetName(variable string)
	GetVerboseName() string
	GetShortVerboseName() string
	SetVerboseName(string)
	SetIsAnnotation(bool)
	IsAnnotation() bool

	GetIdIF
	SetId(int64)

	// position
	GetRange() *memedit.Range
	SetRange(*memedit.Range)
	GetSourceCode() string
	GetSourceCodeContext(n int) string

	// extern
	IsExtern() bool
	SetExtern(bool)

	SelfDelete()
	IsBlock(string) bool

	IsCFGEnterBlock() ([]Instruction, bool)

	// Self means lazy instruction will check and return
	// real instruction will return itself
	Self() Instruction

	// IsLazy means this instruction is lazy, not loaded all from db
	IsLazy() bool
	// IsFromDB means this instruction is loaded from db
	IsFromDB() bool
	SetIsFromDB(bool)

	// use program cache
	GetInstructionById(id int64) (Instruction, bool)
	GetValueById(id int64) (Value, bool)
	GetUsersByID(id int64) (User, bool)
	GetValuesByIDs([]int64) Values
	GetUsersByIDs([]int64) Users

	// string
	String() string
	RefreshString() // for refrensh string/name/short-name in *anInstruction

	getAnInstruction() *anInstruction
}

type (
	Users  []User
	Values []Value
)

type MemberPair struct {
	Key    Value
	Member Value
}

type ObjectKeyPair struct {
	Object Value
	Key    Value
}

// data-flow
type Node interface {

	// for graph
	HasUsers() bool
	GetUsers() Users
	HasValues() bool
	GetValues() Values
	IsUndefined() bool
	IsParameter() bool
	IsSideEffect() bool
	IsPhi() bool
}

type Typed interface {
	// Node
	// type
	GetType() Type
	SetType(Type)
}

type MemberCall interface {
	// object member caller
	IsObject() bool
	AddMember(Value, Value)
	DeleteMember(Value)
	GetMemberPairs() []MemberPair
	GetMembersByExactKey(Value) []Value
	GetMembersByKeyString(string) []Value
	GetAllMember() map[Value]Value
	GetStringMember(string) (Value, bool)

	// member owner pairs
	IsMember() bool
	AddObjectKeyPair(Value, Value)
	GetObjectKeyPairs() []ObjectKeyPair
	GetObject() Value
	GetKey() Value
}

type AssignAble interface {
	GetVariable(string) *Variable
	GetLastVariable() *Variable
	GetAllVariables() map[string]*Variable
	AddVariable(*Variable)
}

// basic handle item (interface)
type Value interface {
	Node
	Instruction
	MemberCall
	Typed
	Maskable
	AssignAble
	PointerIF
	Occultation
	AddUser(User)
	RemoveUser(User)

	getAnValue() *anValue

	LazySaveType()
}

type Occultation interface {
	AddOccultation(Value)
	GetOccultation() []Value
	FlatOccultation() []Value
}

type PointerIF interface {
	// the value is pointed by this value
	GetReference() Value
	SetReference(Value)

	// the value that point to this value
	AddPointer(Value)
	GetPointer() Values
}

func Point(pointer Value, reference Value) {
	if pointer == nil || reference == nil {
		return
	}
	pointer.SetReference(reference)
	reference.AddPointer(pointer)
	RecordAliasAssign(pointer, reference, ssadb.AliasEdgeReference)
}

type Maskable interface {
	AddMask(Value)
	GetMask() []Value
	Masked() bool
}

type User interface {
	Node
	Instruction
	ReplaceValue(Value, Value)
}

type Build func(FrontAST, *memedit.MemEditor, *FunctionBuilder) error

const (
	Application = ssadb.Application
	Library     = ssadb.Library
)

type FunctionName string

const (
	MainFunctionName    FunctionName = "@main"
	InitFunctionName    FunctionName = "@init"
	VirtualFunctionName FunctionName = "@virtual"
)

type SideEffectType int64

const (
	NotSideEffect SideEffectType = iota
	SideEffectIn
	SideEffectOut
)

// ReExportInfo stores re-export information
type ReExportInfo struct {
	FilePath          string // source file path
	ExportName        string // exported name
	IsNameSpaceExport bool
	IsWildCardExport  bool
}

// both instruction and value
type Program struct {
	mapsOnce         sync.Once
	memFactOnce      sync.Once
	fallbackMemFacts *MemFactStore
	variableRanges   *utils.SafeMapWithKey[*memedit.MemEditor, *utils.SafeMapWithKey[variableRangePosition, *memedit.Range]]
	// keyConsts shares one detached constant per key text across every resident
	// ObjectType; see Program.DetachObjectTypeKeys.
	keyConsts            map[any]*ConstInst
	keyConstMu           sync.Mutex
	compileDiagnosticsMu sync.Mutex
	compileDiagnostics   CompileDiagnostics
	// project
	ProjectID uint64
	// package list
	Name            string
	Version         string
	ProgramKind     ssadb.ProgramKind // is library or application
	Language        ssaconfig.Language
	magicMethodName []string
	// from pom.xml file
	metaMu      sync.Mutex
	SCAPackages []*dxtypes.Package

	// filename and data,
	// if database exist, this is filename and hash, can use this hash to fetch source code
	// if no database, this is filename and file content
	ExtraFile map[string]string

	Application *Program // current Application
	// program relationship
	DownStream map[string]*Program
	// UpStream   map[string]*Program
	UpStream *omap.OrderedMap[string, *Program]

	DatabaseKind ProgramCacheKind // for compile, whether use database
	irProgram    *ssadb.IrProgram // from database program

	// incremental compilation information
	// BaseProgramName: if this is a diff program (incremental compilation), this is the name of the base (full) program
	// If BaseProgramName is empty, this is a full compilation program
	BaseProgramName string
	// FileHashMap: file path -> hash status (relative to base program)
	// -1: deleted (exists in base but not in this program)
	// 0: modified (exists in both base and this program, but content differs)
	// 1: new (only exists in this program, or for Layer1, all files are new)
	FileHashMap map[string]int

	// diagnostics recorder
	diagnosticsRecorder *diagnostics.Recorder

	// AnalysisCache stores per-Program analysis state (lifetime, dominator,
	// import-cycle guards, include ATN pools) so all caches are reclaimed
	// when the Program is garbage collected.
	AnalysisCache sync.Map

	// placeholderConstants interns range-less placeholder constants across all
	// builders of this program.  Builder-local pools lost the key constants
	// whenever a long-lived function's builder was recreated, which persisted
	// duplicate Const rows for the same imported export name.
	placeholderConstants atomic.Pointer[utils.SafeMapWithKey[placeholderConstantKey, placeholderConstant]]

	editorStackMu sync.RWMutex
	editorStack   []*memedit.MemEditor
	fileListMu    sync.Mutex
	// libraryCreateMu serializes publication of a named library.
	// Hold it only until UpStream is updated. Do not call Emit, fake import,
	// or GetAndCreateFunctionBuilder while holding it.
	// Lock order: libraryCreateMu -> fileListMu / editorStackMu.
	libraryCreateMu sync.Mutex
	// builderMu publishes a function's single FunctionBuilder.
	// The critical section stops at NewBuilder; it does not Emit.
	builderMu sync.Mutex
	// virtualImportGroup runs one materialization per type name.
	// The callback builds on a private function, so it does not share a
	// CurrentBlock and does not hold a mutex across Emit. Re-entering Do
	// with the same key on the same goroutine deadlocks; CreateBlueprint
	// must not call back into fake import for that same name.
	virtualImportGroup singleflight.Group
	// virtualEmitMu serializes Emit on this library's one @virtual builder.
	// It is not reentrant. GetMagicMethod does not take it. storeField takes
	// Function.emitMu instead. Do not call withVirtualBuilder or
	// GetAndCreateFunctionBuilder(VirtualFunctionName) while holding it.
	virtualEmitMu sync.Mutex
	// dirPkgSlots compiles one directory package at a time per name.
	// The goroutine that owns a slot must not wait on any slot: two owners
	// compiling packages that import each other would wait for each other.
	// dirPkgDepthMu only guards dirPkgDepth. Never hold it across compile,
	// Emit, or a receive on slot.done, and do not take it under another lock.
	dirPkgSlots    sync.Map
	dirPkgDepthMu  sync.Mutex
	dirPkgDepth    map[uint64]int
	FileList       map[string]string // file-name and file hash
	fileLineCounts *utils.SafeMapWithKey[string, int]
	LineCount      int

	libraryFileMu         sync.RWMutex
	LibraryFile           map[string][]string //library and file relation
	CurrentIncludingStack *utils.Stack[string]

	Cache *ProgramCache

	finished           bool
	deferredBuildsMu   sync.Mutex
	deferredBuilds     *deferredBuildQueue
	deferredBuildTotal int
	// compileUnitContexts maps the registering goroutine to its unit key.
	// Values are immutable strings; EndCompileUnit removes the worker's entry.
	// Load/Store/Delete finish before any deferred callback or Emit runs.
	compileUnitContexts sync.Map
	// dirPkgPrehandle maps a package name to the goroutine currently inside
	// that library's skeleton. It is not a compile lock and is never held
	// across Emit, a database call, or a directory-package wait.
	dirPkgPrehandle     sync.Map
	concurrentUnitBuild bool
	deferMethodBuild    bool
	CompileUnits        []*CompileUnit

	//consts
	Consts map[string]Value
	// function list
	Funcs          *omap.OrderedMap[string, *Function]
	Blueprint      *omap.OrderedMap[string, *Blueprint]
	BlueprintStack *utils.Stack[*Blueprint]
	ExportValue    *utils.SafeMapWithKey[string, Value]
	ExportType     *utils.SafeMapWithKey[string, Type]
	ReExportTable  *utils.SafeMapWithKey[string, *ReExportInfo] // re-export name/type --from--> filepath

	// GlobalVariablesBlueprint is a virtual Blueprint that wraps global variables,
	// enabling them to be lazily built through the LazyBuilder mechanism
	GlobalVariablesBlueprint *Blueprint

	//store import

	// if importCoverInner is true, it will cover the inner import declare
	// when multiple import declare with the same name value/type, the last one will be used
	importCoverInner bool
	// if importCoverOuter is true, it will cover current program value/type declare
	// will use import value/type first, then use current program value/type
	importCoverCurrent bool
	// import declare
	importDeclares *omap.OrderedMap[string, *importDeclareItem]

	// offset
	// offsetMu guards OffsetMap and OffsetSortedSlice, which are mutated at
	// compile time but can also be re-populated concurrently at scan time when
	// lazy instructions reload from the DB and re-assign their variable offsets.
	offsetMu          sync.RWMutex
	OffsetMap         map[int]*OffsetItem
	OffsetSortedSlice []int
	offsetsUnsorted   bool

	// package Loader
	Loader      *ssautil.PackageFileLoader
	Build       Build
	_preHandler bool

	errorsMu sync.Mutex
	errors   SSAErrors

	// process
	ProcessInfof func(string, ...any)

	// extern lib
	cacheExternInstance map[string]Value // lib and value
	// externTypeMu guards externType. Type creation is lazy and recursive, so
	// each map access takes the lock separately; never hold it across
	// handlerType.
	externTypeMu            sync.RWMutex
	externType              map[string]Type
	externMethodBuilder     MethodBuilder
	externBuildValueHandler map[string]func(b *FunctionBuilder, id string, v any) (value Value)
	ExternInstance          map[string]any
	ExternSideEffect        map[string][]uint
	ExternLib               map[string]map[string]any

	PkgName string
	// fixImportMu guards fixImportCallback. Import functions append from
	// prehandler goroutines while lazy builds run the callbacks. A repair
	// returns false when its export is not published yet and is then re-queued
	// for the next drain.
	fixImportMu       sync.RWMutex
	fixImportCallback []importRepair
	// lazyDrainMu serializes drainProgramLazy. Compile units share upstream
	// library Programs, so several goroutines can drain the same Program at
	// once; the drain both mutates lazy builders and runs import repairs.
	lazyDrainMu sync.Mutex
	// A nested include can re-enter this program through another file builder.
	lazyDrainOwner atomic.Uint64
	// importRepairMu serializes import repairs across the Application.
	// fakeImportValue caches the placeholder on the imported library, so
	// importers in different Programs can share one value and its users.
	importRepairMu sync.Mutex

	// Project Config
	ProjectConfig map[string]*ProjectConfig

	// Template Language
	templateMu sync.Mutex
	Template   map[string]tl.TemplateGeneratedInfo
	// templateByBase indexes Template by filepath.Base so TryGetTemplate does
	// not scan every template. templateMiss remembers basename lookups that
	// are absent or ambiguous until the next SetTemplate.
	templateByBase map[string][]templateIndexEntry
	templateMiss   map[string]struct{}

	config *LanguageConfig
	ctx    context.Context

	compileConfig *ssaconfig.Config

	NameCache *ssadb.NameCache
}

// implement Value
type Function struct {
	anValue
	*LazyBuilder

	// ExplicitReceiver tells a frontend to supply the receiver in the
	// first argument of a lazy function, even when it is imported before
	// the body runs. This is a declaration hint only. The emitted receiver
	// and parameter already survive persistence as ordinary operands.
	ExplicitReceiver bool
	// Constructible distinguishes ordinary functions usable with new
	// from arrows, generators and async functions during lowering.
	Constructible bool
	isMethod      bool
	methodName    string

	// Type
	typeMu sync.RWMutex
	Type   *FunctionType

	// emitMu covers this function's builder cursor. Same-goroutine reentry
	// (storeField -> GetMagicMethod -> storeField) does not lock again.
	// Do not call withVirtualBuilder or GetAndCreateFunctionBuilder of the
	// virtual function while holding it: those take virtualEmitMu first.
	emitMu    sync.Mutex
	emitOwner atomic.Uint64
	emitDepth int

	// just function parameter
	Params      []int64 // parameter
	ParamLength int
	// PackageInputs holds implicit, named inputs for mutable package
	// storage. They do not change the declared arity or closure captures.
	PackageInputs map[string]int64
	// for closure function
	FreeValues map[*Variable]int64 // parameter-freevalue  // store the captured variable form parent-function, just contain name, and type is Parameter
	// parameter member call
	// ParameterMembers []*ParameterMember
	ParameterMembers []int64 // parameter member
	// function side effects
	SideEffects       []*FunctionSideEffect
	SideEffectsReturn []map[*Variable]*FunctionSideEffect
	// allCandidateSideEffects retains every side-effect template written in
	// this function so early returns do not discard writes from dominating
	// blocks before later exits are recorded. Cleared by Finish.
	allCandidateSideEffects []*FunctionSideEffect
	// sideEffectReturnExits records per-exit side effects keyed by canonical
	// storage location (distinguishing fields on the same captured object) so
	// Finish can compute path-sensitive must-vs-may write summaries. Cleared by Finish.
	sideEffectReturnExits []map[sideEffectLocKey]*FunctionSideEffect
	// SideEffectReturnSites is the scope-free copy of SideEffectsReturn.
	// SetReturnSideEffects appends one entry per recorded side effect, and
	// Finish releases SideEffectsReturn because its Variable keys retain the
	// body scope for as long as the function lives. Backends that run after
	// Finish (the AOT compiler writing captured values back to their slots)
	// read this list instead of the maps.
	SideEffectReturnSites []FunctionSideEffectSite

	// throws clause
	Throws []int64

	// closure function double link. parentFunc <-> childFuncs
	parent     int64   // function     // parent function;  can be nil if there is no parent function
	ChildFuncs []int64 // function  // child function within this function

	Return []int64 // return

	// BasicBlock list
	Blocks []int64
	// First and End block
	EnterBlock int64
	ExitBlock  int64
	// For Defer  semantic
	// this block will always execute when the function exits,
	// regardless of whether the function returns normally or exits due to a panic.
	DeferBlock int64

	// ssa error
	errComment ErrorComment

	// ================  for build
	// scope id
	scopeId int
	// builder
	builder *FunctionBuilder
	// Active private lexical view during a unit-owned lazy build. Same-function
	// tasks are serialized by the unit scheduler, but may nest across files.
	executionBuilder *FunctionBuilder
	// this function is variadic parameter, for function type create
	hasEllipsis bool

	// generic
	isGeneric bool
	// runtime function return type
	currentReturnType Type

	//if blueprint method,we need record.
	currentBlueprint *Blueprint

	// Published before finished. A nested body can be complete before the
	// parent finishes folding the loop values it captured.
	captureOwner       *Function
	finished           atomic.Bool
	bodyScopesDetached bool

	// compileUnitKey is the compile unit that created this function. It is
	// recorded at creation time so a completed unit can release this function's
	// body without guessing the unit from a language-specific function name.
	compileUnitKey string
	recursiveCall  bool
	Initializer    bool // compile-time priority for package initialization
	// boundaryMeta carries binary-lifting boundary and frame metadata
	// (e.g. "boundary: plt;frame-cleanup") separately from VerboseName so
	// function display names stay intact in DisasmValue and ssadb queries.
	boundaryMeta string
}

func (f *Function) SetBoundaryMeta(meta string) {
	if utils.IsNil(f) {
		return
	}
	f.boundaryMeta = meta
	f.markPersistenceDirty()
}

func (f *Function) GetBoundaryMeta() string {
	if utils.IsNil(f) {
		return ""
	}
	if f.boundaryMeta != "" {
		return f.boundaryMeta
	}
	// Backwards compatibility for legacy ssadb records or callers that stored
	// lifting metadata in VerboseName before boundaryMeta was separated.
	if v := f.GetVerboseName(); strings.HasPrefix(v, "boundary:") || v == "frame-cleanup" || v == "frame-kept" {
		return v
	}
	return ""
}

func (f *Function) SetCurrentReturnType(t Type) {
	f.currentReturnType = t
}

func (f *Function) IsFinished() bool {
	if utils.IsNil(f) {
		return false
	}
	return f.finished.Load()
}
func (f *Function) GetCurrentReturnType() Type {
	return f.currentReturnType
}

func (f *Function) SetMethodName(name string) {
	defer f.markPersistenceDirty()
	f.isMethod = true
	f.methodName = name
}

func (f *Function) GetMethodName() string {
	return f.methodName
}

func (f *Function) FirstBlockInstruction() []Instruction {
	if len(f.Blocks) > 0 {
		firstBlockId := f.Blocks[0]
		firstBlockValue, ok := f.GetValueById(firstBlockId)
		if !ok || firstBlockValue == nil {
			return nil
		}
		if block, ok := ToBasicBlock(firstBlockValue); ok {
			return f.GetInstructionsByIDs(block.Insts)
		} else {
			log.Warnf("function %s first block is not a basic block", f.GetName())
		}
	}
	return nil
}

var (
	_ Node  = (*Function)(nil)
	_ Value = (*Function)(nil)
)

type BasicBlockReachableKind int

const (
	BasicBlockUnknown     BasicBlockReachableKind = 0
	BasicBlockReachable                           = 1
	BasicBlockUnReachable                         = -1
)

// implement Value
type BasicBlock struct {
	anValue `json:"-"`

	Index int
	// BasicBlock graph
	Preds, Succs []int64 // basic block

	// for CFG
	Parent int64   // parent block
	Child  []int64 // child block

	/*
		if Condition == true: this block reach
	*/
	canBeReached BasicBlockReachableKind
	Condition    int64 // value
	// ConditionInst stores the direct instruction id that contributes branch condition
	// semantics for this block (typically If/Switch/Loop terminator).
	ConditionInst int64
	// ConditionValues stores normalized condition value ids derived at build time.
	ConditionValues []int64
	// ConditionMeta stores lightweight metadata for condition extraction/versioning.
	ConditionMeta map[string]any

	// instruction list
	Insts []int64 // instruction
	Phis  []int64 // phi

	// error catch
	Handler int64

	// for build
	ScopeTable ScopeIF
	finish     bool // if emitJump finish!
	// conditionMu guards ConditionInst, ConditionValues and ConditionMeta. A
	// body enqueued twice (a lazy builder drained while the same declaration
	// is built inline) reaches SetConditionFromValue on the same block from
	// two goroutines, and the persistence marshal reads the same fields. The
	// mutex travels with the block, so parallel builds of different blocks
	// never contend.
	conditionMu sync.Mutex
	// scopeRestored marks a ScopeTable reconstructed from a DB reload. Such a
	// placeholder may be replaced by SetScope when the deferred build reaches
	// the block; without this flag SetScope would treat the placeholder as a
	// real scope and refuse to attach the CFG scope.
	scopeRestored bool
}

// BlockConditionSummary is a readonly condition projection for CFG/native-call usage.
type BlockConditionSummary struct {
	FuncID      int64
	BlockID     int64
	CondInstID  int64
	CondValueID []int64
	Meta        map[string]any
}

func (b *BasicBlock) SetReachable(boolean bool) {
	defer b.markPersistenceDirty()
	if boolean {
		b.canBeReached = BasicBlockReachable
	} else {
		b.canBeReached = BasicBlockUnReachable
	}
}

func (b *BasicBlock) IsCFGEnterBlock() ([]Instruction, bool) {
	if len(b.Insts) <= 0 {
		return nil, false
	}
	jmpId, err := lo.Last(b.Insts)
	if jmpId <= 0 || err != nil {
		return nil, false
	}
	jmp, ok := b.GetInstructionById(jmpId)
	if !ok || jmp == nil {
		return nil, false
	}

	_, ok = jmp.(*LazyInstruction)
	if ok {
		jmp = jmp.(*LazyInstruction).Self()
	}

	switch ret := jmp.(type) {
	case *Jump:
		if ret.To <= 0 {
			log.Warnf("Jump To is nil: %T", ret)
			return nil, false
		}
		to, ok := b.GetInstructionById(ret.To)
		if !ok || to == nil {
			return nil, false
		}

		toBlock, ok := ToBasicBlock(to)
		if !ok {
			log.Warnf("Jump To is not *BasicBlock: %T", ret.To)
			return nil, false
		}

		lastId, err := lo.Last(toBlock.Insts)
		if lastId <= 0 || err != nil {
			return nil, false
		}
		last, ok := b.GetInstructionById(lastId)
		if !ok || last == nil {
			return nil, false
		}
		// fetch essential instructions via jump
		// if else(elif) condition
		// for loop condition
		// switch condition (label)
		if last.IsLazy() {
			last = last.Self()
		}
		switch ret := last.(type) {
		case *If:
			var ifs []*If
			ifs = append(ifs, ret)
			results := ret.GetSiblings()
			if len(results) > 0 {
				ifs = append(ifs, results...)
			}
			return lo.Map(ifs, func(a *If, i int) Instruction {
				return a
			}), true
		case *Switch:
			log.Warn("Swtich Statement (Condition/Label value should contains jmp) WARNING")
			return lo.FilterMap(ret.Label, func(label SwitchLabel, i int) (Instruction, bool) {
				result, ok := b.GetValueById(label.Value)
				if !ok || result == nil {
					return nil, false
				}
				if inst, ok := result.(Instruction); ok {
					return inst, true
				}
				return nil, false
			}), true
		case *Loop:
			log.Warn("Loop Statement (Condition/Label value should contains jmp) WARNING")
			condValue, ok := b.GetValueById(ret.Cond)
			if !ok || condValue == nil {
				return nil, false
			}
			if condInst, ok := condValue.(Instruction); ok {
				return []Instruction{condInst}, true
			}
			return nil, false
		default:
			// log.Debugf("unsupoorted CFG Entry Instruction: %T", ret)
		}
		return nil, false
	default:
		return nil, false
	}
}

func (b *BasicBlock) GetType() Type {
	return nil
}

func (b *BasicBlock) SetType(ts Type) {
}

var (
	_ Node  = (*BasicBlock)(nil)
	_ Value = (*BasicBlock)(nil)
)

// =========================================  Value ===============================
// ================================= Spec Value

// ----------- Phi
type Phi struct {
	anValue

	// Only unsealed loop phis have pending lexical versions. Protected
	// by relationsMu and detached as soon as the loop inputs are known.
	pending *loopPhiBindings

	CFGEntryBasicBlock int64
	// SelectBranch identifies an ordered join. For If, true precedes
	// false. For a non-fallthrough Switch, cases are in source order,
	// with one edge per arm (including grouped labels), then default.
	SelectBranch int64

	Edge []int64 // value  // edge[i] from phi.Block.Preds[i]
	// LoopCarriedEdges lists Edge indexes that mean "unchanged in this
	// iteration". The loop spin handler folds such an edge to the loop's
	// pre-loop value so the merge stays a single phi, but the exact iteration
	// semantics are the phi's own previous value. Consumers that need exact
	// values (code generation) read the phi itself on those edges instead.
	LoopCarriedEdges []int64
	//	what instruction create this control-flow merge?
	// branch *Instruction // loop or if :
}

// MarkLoopCarriedEdge records that Edge[index] stands for the phi's previous
// iteration value, not for the pre-loop value stored in that slot.
func (p *Phi) MarkLoopCarriedEdge(index int) {
	if p == nil || index < 0 {
		return
	}
	for _, existing := range p.LoopCarriedEdges {
		if existing == int64(index) {
			return
		}
	}
	p.LoopCarriedEdges = append(p.LoopCarriedEdges, int64(index))
	p.markPersistenceDirty()
}

// IsLoopCarriedEdge reports whether Edge[index] is a folded "unchanged" edge.
func (p *Phi) IsLoopCarriedEdge(index int) bool {
	if p == nil || index < 0 {
		return false
	}
	for _, existing := range p.LoopCarriedEdges {
		if existing == int64(index) {
			return true
		}
	}
	return false
}

func (p *Phi) IsPhi() bool {
	return true
}

var (
	_ Node        = (*Phi)(nil)
	_ Value       = (*Phi)(nil)
	_ User        = (*Phi)(nil)
	_ Instruction = (*Phi)(nil)
)

// ----------- externLib
type ExternLib struct {
	anValue

	table   map[string]any
	builder *FunctionBuilder

	// LibraryName is the application library key for the imported package (e.g. "A"),
	// which may differ from the import local name (e.g. "alias").
	LibraryName string
}

var (
	_ Node  = (*ExternLib)(nil)
	_ Value = (*ExternLib)(nil)
	_ User  = (*ExternLib)(nil)
)

type ParameterMemberCallKind int

const (
	// NoMemberCall 表示不涉及成员调用，通常用于直接对变量的操作
	NoMemberCall ParameterMemberCallKind = iota

	// ParameterMemberCall 表示参数的成员访问，例如: param.field
	// 通过 MemberCallObjectIndex 指向参数索引
	ParameterMemberCall

	// FreeValueMemberCall 表示自由变量的成员访问（闭包场景）
	// 通过 MemberCallObjectName 指向自由变量名称
	FreeValueMemberCall

	// CallMemberCall 表示调用对象本身作为成员访问的对象
	// 用于函数调用返回值的成员访问场景
	CallMemberCall

	// SideEffectMemberCall 表示副作用变量的成员访问
	// 通过 MemberCallObjectName 指向副作用变量名称
	SideEffectMemberCall

	// ParameterCall 表示直接参数调用（非成员访问）
	// 通过 MemberCallObjectIndex 指向参数索引
	ParameterCall

	// MoreParameterMember 表示多层参数成员访问，例如: param.field.subfield
	// 通过 MemberCallObjectIndex 指向上一层 ParameterMember 的索引
	MoreParameterMember
)

type parameterMemberInner struct {
	// ObjectName 表示 ParameterMember 的名称
	// 通常是成员访问的完整路径，如 "param.field" 或 "this.field.subfield"
	ObjectName string

	// MemberCallKind 表示参数成员调用的类型
	// 决定了如何解析和定位成员访问的对象
	MemberCallKind ParameterMemberCallKind

	// depth counts the member hops behind this parameter member: 1 for
	// `param.field`, 2 for `param.field.subfield`, and so on. A self-recursive
	// callee used to synthesize one more hop per recursion from its own growing
	// ParameterMembers (common/javascript/walk.go:Walk reached 3.88M members and
	// 6.4GB before the OOM killer), so the build paths stop at
	// maxParameterMemberDepth. The field occupies the alignment hole after
	// MemberCallKind and costs no bytes.
	depth uint8

	// MemberCallObjectIndex 表示在产生 ParameterMember 时，用于标识由哪个 Object 产生。
	// 一般在 ParameterMemberCall，ParameterCall 和 MoreParameterMember 两种情况下会使用。
	//
	// 一般情况下，这个 Object 可能是一个Param，
	// 也可能本身就是一个 ParameterMember。
	//
	// 示例 1：MemberCallKind = ParameterMemberCall
	//   方法 foo(this, param) 中会产生 parameterMember：
	//       this.field1, param.field2
	//   则：
	//       this.field1 的 MemberCallObjectIndex = 0 （对应参数 this）
	//       param.field2 的 MemberCallObjectIndex = 1 （对应参数 param）
	//
	// 示例 2：MemberCallKind = MoreParameterMember
	//   方法 bar(this, param) 中会产生 parameterMember：
	//       this.field1, param.field2.subfield
	//   则：
	//       this.field1 的 MemberCallObjectIndex = 0 （对应参数 this）
	//       param.field2.subfield 的 MemberCallObjectIndex = 1
	//       （对应参数 param.field2 这个 ParameterMember）
	MemberCallObjectIndex int

	// MemberCallObjectName 表示成员调用对象的名称
	// 主要用于 FreeValueMemberCall 和 SideEffectMemberCall 场景
	// 存储自由变量或副作用变量的名称
	MemberCallObjectName string

	// MemberCallKey 表示成员访问的键值的 ID
	// 存储被访问成员（字段或方法）对应的 Value ID
	// 可通过 GetValueById 获取实际的 Value 对象
	MemberCallKey int64
}

// An explicit chain consumes one slot per field. Its length is also
// bounded by the on-IR depth representation. Recursive propagation is
// checked separately, before a call can grow its own signature.
const (
	maxParameterMemberDepth     = ^uint8(0)
	maxFunctionParameterMembers = 512
)

func newParameterMember(obj *Parameter, key Value) *parameterMemberInner {
	new := &parameterMemberInner{
		ObjectName:    obj.GetName(),
		MemberCallKey: key.GetId(),
		depth:         1,
	}

	if obj.IsFreeValue || obj.IsPackageInput() {
		new.MemberCallKind = FreeValueMemberCall
		new.MemberCallObjectName = obj.GetName()
	} else {
		new.MemberCallKind = ParameterMemberCall
		new.MemberCallObjectIndex = obj.FormalParameterIndex
	}
	return new
}

func newMoreParameterMember(member *ParameterMember, key Value) *parameterMemberInner {
	p := &parameterMemberInner{
		MemberCallKey:         key.GetId(), // Changed: Use key.GetId()
		MemberCallKind:        MoreParameterMember,
		MemberCallObjectName:  member.GetName(),
		MemberCallObjectIndex: member.FormalParameterIndex,
		depth:                 member.depth + 1,
	}
	return p
}

// GetFormalParam 从函数对象 Function 中获取 ParameterMember 对应的形参
//
// 该方法根据 MemberCallKind 的不同类型，从 Function 的不同字段中提取对应的形参：
//   - ParameterMemberCall: 从 fun.Params 中根据 MemberCallObjectIndex 获取参数
//   - MoreParameterMember: 递归找到最顶级的 ParameterMember，然后从其 MemberCallObjectIndex 获取形参
//     例如: param.field.subfield，需要递归找到 param.field，再找到 param
//   - FreeValueMemberCall: 从 fun.FreeValues 中根据 MemberCallObjectName 获取自由变量
//   - 其他类型: 返回 nil
//
// 参数:
//   - fun: 函数对象，包含参数、参数成员和自由变量等信息
//
// 返回值:
//   - para: 获取到的形参 Value 对象
//   - ok: 是否成功获取到形参
func (p *parameterMemberInner) GetFormalParam(fun *Function) (para Value, ok bool) {
	visited := make(map[int64]bool)
	return p.getParameterWithVisited(fun, visited)
}

// getParameterWithVisited 是 GetFormalParam 的内部实现，支持循环检测
func (p *parameterMemberInner) getParameterWithVisited(fun *Function, visited map[int64]bool) (para Value, ok bool) {
	if fun == nil {
		return nil, false
	}

	switch p.MemberCallKind {
	case ParameterMemberCall:
		// 从函数参数列表中获取对应索引的参数
		if p.MemberCallObjectIndex < 0 || p.MemberCallObjectIndex >= len(fun.Params) {
			return nil, false
		}
		para, ok = fun.GetValueById(fun.Params[p.MemberCallObjectIndex])
		return para, ok

	case MoreParameterMember:
		// MoreParameterMember 需要递归找到最顶级的 ParameterMember
		if p.MemberCallObjectIndex < 0 || p.MemberCallObjectIndex >= len(fun.ParameterMembers) {
			return nil, false
		}

		memberID := fun.ParameterMembers[p.MemberCallObjectIndex]
		// 保护编程，一般SSA构建正常不会递归
		if visited[memberID] {
			log.Errorf("Circular reference detected in ParameterMember chain at index %d (id=%d)",
				p.MemberCallObjectIndex, memberID)
			return nil, false
		}
		visited[memberID] = true

		parentMember, ok := fun.GetValueById(memberID)
		if !ok || parentMember == nil {
			return nil, false
		}

		paramMember, ok := ToParameterMember(parentMember)
		if !ok {
			return nil, false
		}

		// 递归调用，找到最顶级的形参
		return paramMember.getParameterWithVisited(fun, visited)
	case FreeValueMemberCall:
		if id := fun.PackageInputs[p.MemberCallObjectName]; id > 0 {
			return fun.GetValueById(id)
		}
		// Same-name captures may refer to distinct bindings. Keep the name-only
		// fallback deterministic for old rows without owner edges.
		var first int64
		for variable, id := range fun.FreeValues {
			if variable == nil || variable.GetName() != p.MemberCallObjectName || id <= 0 {
				continue
			}
			if first == 0 || id < first {
				first = id
			}
		}
		if first == 0 {
			return nil, false
		}
		return fun.GetValueById(first)

	default:
		// 其他类型不支持获取形参
		return nil, false
	}
}

// GetActualParam 从调用对象 Call 中获取 ParameterMember 对应的实际 Value
//
// 该方法根据 MemberCallKind 的不同类型，从 Call 的不同字段中提取对应的 Value：
//   - NoMemberCall: 不进行任何操作，直接返回
//   - ParameterMemberCall: 从 c.Args 中根据 MemberCallObjectIndex 获取参数
//   - MoreParameterMember: 从 c.ArgMember 中根据 MemberCallObjectIndex 获取嵌套参数成员
//   - FreeValueMemberCall: 从 c.Binding 中根据 MemberCallObjectName 获取自由变量
//   - CallMemberCall: 直接返回调用对象本身
//   - SideEffectMemberCall: 从 c.SideEffectValue 中根据 MemberCallObjectName 获取副作用值
//   - ParameterCall: 从 c.Args 中根据 MemberCallObjectIndex 获取参数（直接调用场景）
//
// 参数:
//   - c: 调用对象，包含参数、绑定和副作用等信息
//
// 返回值:
//   - obj: 获取到的 Value 对象
//   - ok: 是否成功获取到对象
func (p *parameterMemberInner) GetActualParam(c *Call) (Value, bool) {
	if p == nil || c == nil {
		return nil, false
	}
	var id int64
	switch p.MemberCallKind {
	case ParameterCall, ParameterMemberCall:
		if p.MemberCallObjectIndex < 0 || p.MemberCallObjectIndex >= len(c.Args) {
			return nil, false
		}
		id = c.Args[p.MemberCallObjectIndex]
	case MoreParameterMember:
		if p.MemberCallObjectIndex < 0 || p.MemberCallObjectIndex >= len(c.ArgMember) {
			return nil, false
		}
		id = c.ArgMember[p.MemberCallObjectIndex]
	case FreeValueMemberCall:
		id = c.Binding[p.MemberCallObjectName]
	case CallMemberCall:
		return c, true
	case SideEffectMemberCall:
		id = c.SideEffectValue[p.MemberCallObjectName]
	}
	// An omitted or unresolved argument can occupy a slot with no SSA value.
	// It cannot receive a member write even though the slot itself exists.
	if id <= 0 {
		return nil, false
	}
	value, ok := c.GetValueById(id)
	if !ok || utils.IsNil(value) {
		return nil, false
	}
	return value, true
}

type ParameterMember struct {
	anValue

	// FormalParameterIndex	用来标识当前ParameterMember的索引
	// 其和Call的ArgMemberIndex 对应
	FormalParameterIndex int

	*parameterMemberInner
}

// GetActualCallParam 从调用对象 Call 中获取 ParameterMember 对应的实际传入值
//
// 该方法使用 FormalParameterIndex 作为索引，从 Call.ArgMember 中获取实际传入的参数值。
// ArgMember 数组是在 Call.handleCalleeFunction() 中填充的，按照 ParameterMember 的定义顺序。
//
// 示例：
//   - 函数定义: func foo(obj) { return obj.field }
//   - 调用: foo(myObject)
//   - 则 obj.field 这个 ParameterMember 对应的 ActualCallParam 是 myObject.field 的值
//
// 参数:
//   - c: 调用对象，包含实际传入的参数和成员值
//
// 返回值:
//   - obj: 获取到的实际传入的 Value 对象
//   - ok: 是否成功获取到对象
func (pm *ParameterMember) GetActualCallParam(c *Call) (obj Value, ok bool) {
	if utils.IsNil(c) || pm == nil || pm.FormalParameterIndex < 0 {
		return nil, false
	}

	if pm.FormalParameterIndex >= len(c.ArgMember) {
		// A recursive/forward call can precede the definition of this member.
		// The explicit positional vector is already attached at that call site.
		if pm.MemberCallKind == ParameterMemberCall {
			if vec, ok := c.PackedVariadic(pm.MemberCallObjectIndex); ok {
				if key, ok := pm.GetValueById(pm.MemberCallKey); ok {
					if v, ok := vec.GetStringMember(key.String()); ok {
						return v, true
					}
					if _, concrete := ToMake(vec); concrete {
						return c.GetValueById(c.Binding[VariadicDefaultBinding])
					}
				}
			}
		}
		return nil, false
	}

	obj, ok = c.GetValueById(c.ArgMember[pm.FormalParameterIndex])
	return obj, ok
}

var (
	_ Node  = (*Parameter)(nil)
	_ Value = (*Parameter)(nil)
)

// ----------- Parameter
// A frontend can distinguish an explicit snapshot or reference from
// the language's usual lexical free-value lookup.
type captureBinding uint8

const (
	captureLexical captureBinding = iota
	captureSnapshot
	captureReference
)

type Parameter struct {
	anValue

	// for FreeValue
	IsFreeValue  bool
	capture      captureBinding
	defaultValue int64 // value

	// Parameter Index
	FormalParameterIndex int
}

func (p *Parameter) ReplaceValue(v Value, to Value) {
	defer p.markPersistenceDirty()
	if p.defaultValue == v.GetId() {
		p.defaultValue = to.GetId()
	}
}

// IsReferenceCapture reports whether the supplied value is resolved at
// invocation, with the declaration value as a fallback.
func (p *Parameter) IsReferenceCapture() bool {
	return p.IsFreeValue && p.capture == captureReference
}

func (p *Parameter) GetDefault() Value {
	val, _ := p.GetValueById(p.defaultValue)
	return val
}

func (p *Parameter) SetDefault(v Value) {
	if p == nil || utils.IsNil(v) {
		return
	}
	defer p.markPersistenceDirty()
	p.defaultValue = v.GetId()
	//增加一个ud关系绑定
	v.AddPointer(p)
	v.AddUser(p)
}

func (p *Parameter) IsParameter() bool {
	return true
}

var (
	_ Node  = (*Parameter)(nil)
	_ Value = (*Parameter)(nil)
)

// ================================= Normal Value

// ----------- Const
// ConstInst also have block pointer, which block set this const to variable
type ConstType string

const (
	ConstTypeNormal ConstType = "normal"

	// ConstTypePlaceholder stands for unValid const, like member call's key.
	// We don't consider it a normal constant, but just a placeholder
	ConstTypePlaceholder ConstType = "placeholder"
)

type ConstInst struct {
	anValue
	*Const
	Unary      int
	isIdentify bool  // field key
	Origin     int64 // user
	ConstType  ConstType
}

// ConstInst cont set Type
func (c *ConstInst) IsNormalConst() bool {
	if c == nil {
		return false
	}
	return c.ConstType == ConstTypeNormal
}

var (
	_ Node        = (*ConstInst)(nil)
	_ Value       = (*ConstInst)(nil)
	_ User        = (*ConstInst)(nil)
	_ Instruction = (*ConstInst)(nil)
)

// ----------- Undefined

// UndefinedKind : mark undefined value type
type UndefinedKind int

const (
	// UndefinedValueInValid normal undefined value
	UndefinedValueInValid UndefinedKind = iota
	// UndefinedValueValid is variable only declare
	UndefinedValueValid
	// UndefinedMemberInValid member call but not this key
	UndefinedMemberInValid
	// UndefinedMemberValid member call, has this key, but not this value, this shouldn't mark error
	UndefinedMemberValid

	// Return
	UndefinedValueReturn
	// UndefinedGlobalObject identifies the storage of a file-scope declaration.
	UndefinedGlobalObject
	// UndefinedDeletedMember marks a removed collection entry, distinct from an unresolved read.
	UndefinedDeletedMember
	// UndefinedAggregateCopy owns a snapshot, not a projection onto its source.
	UndefinedAggregateCopy
)

type Undefined struct {
	anValue
	Kind UndefinedKind
}

func (u *Undefined) IsUndefined() bool { return true }

// func (u *Undefined) ReplaceValue(v Value, to Value) {
// 	builder := u.GetFunc().builder
// 	if v.GetId() == -1 { // 用于处理spin中的empty phi
// 		index := u.GetKey()
// 		for _, user := range u.GetUsers() {
// 			value := builder.ReadMemberCallValue(to, index)
// 			user.ReplaceValue(u, value)
// 			to.AddUser(user)
// 		}
// 	}
// }

var (
	_ Node        = (*Undefined)(nil)
	_ Value       = (*Undefined)(nil)
	_ Instruction = (*Undefined)(nil)
)

// ----------- BinOp
type BinOp struct {
	anValue
	Op   BinaryOpcode
	X, Y int64
}

var (
	_ Value       = (*BinOp)(nil)
	_ User        = (*BinOp)(nil)
	_ Node        = (*BinOp)(nil)
	_ Instruction = (*BinOp)(nil)
)

type UnOp struct {
	anValue

	Op UnaryOpcode
	X  int64
	// Message is the matching send for a resolved channel receive.
	// X always names the original channel, including for unpaired reads.
	Message int64
}

var (
	_ Value       = (*UnOp)(nil)
	_ User        = (*UnOp)(nil)
	_ Node        = (*UnOp)(nil)
	_ Instruction = (*UnOp)(nil)
)

// ================================= Function Call

// ----------- Call
// call instruction call method function  with args as argument
type Call struct {
	// call is a value
	anValue

	// for call function
	Method    int64
	Args      []int64
	Binding   map[string]int64
	ArgMember []int64
	// Positions in the enclosing function's signature. The recursive
	// invocation retains these reads symbolically, rather than extending
	// the signature for each possible recursion depth.
	deferredMembers []int64

	// go function
	Async  bool
	Unpack bool
	// IsNonVirtual marks a call whose callee implementation was selected
	// explicitly by the frontend (for example C# `base.M()`). Data-flow analysis
	// must not expand override pointers from that selected function.
	IsNonVirtual bool
	// IsSequenceFactory distinguishes positional arguments installed as
	// members by IndexedCollections.Bind from writes to an opaque call.
	IsSequenceFactory bool

	// caller
	// caller Value
	// ~ drop error
	IsDropError     bool
	IsEllipsis      bool
	SideEffectValue map[string]int64
}

var (
	_ Node        = (*Call)(nil)
	_ Value       = (*Call)(nil)
	_ User        = (*Call)(nil)
	_ Instruction = (*Call)(nil)
)

// ----------- SideEffect
type SideEffect struct {
	anValue
	CallSite int64 // call instruction
	Value    int64 // modify to this value
}

func (p *SideEffect) IsSideEffect() bool {
	return true
}

var (
	_ Node        = (*SideEffect)(nil)
	_ Value       = (*SideEffect)(nil)
	_ User        = (*SideEffect)(nil)
	_ Instruction = (*SideEffect)(nil)
)

// ----------- Return
// The Return instruction returns values and control back to the calling
// function.
type Return struct {
	anValue
	Results []int64
}

var (
	_ Node        = (*Return)(nil)
	_ User        = (*Return)(nil)
	_ Value       = (*Return)(nil)
	_ Instruction = (*Return)(nil)
)

// ================================= Memory Value

// ----------- Make
type Make struct {
	anValue
	declarationContainer atomic.Bool

	// when slice
	low, high, step int64

	parentI int64 // parent interface

	// when slice or map
	Len, Cap int64

	// for temporary anonymous struct
	Anonymous bool
}

var (
	_ Node        = (*Make)(nil)
	_ Value       = (*Make)(nil)
	_ User        = (*Make)(nil)
	_ Instruction = (*Make)(nil)
)

// GetParent returns the parent value id for slice expressions (e.g. s[1:3]).
func (m *Make) GetParent() int64 {
	if m == nil {
		return 0
	}
	return m.parentI
}

// GetLow returns the lower-bound value id for slice expressions.
func (m *Make) GetLow() int64 {
	if m == nil {
		return 0
	}
	return m.low
}

// GetHigh returns the upper-bound value id for slice expressions.
func (m *Make) GetHigh() int64 {
	if m == nil {
		return 0
	}
	return m.high
}

// GetStep returns the step value id for slice expressions.
func (m *Make) GetStep() int64 {
	if m == nil {
		return 0
	}
	return m.step
}

// ------------- Next
type Next struct {
	anValue
	Iter   int64
	InNext bool // "in" grammar
}

var (
	_ Node        = (*Next)(nil)
	_ User        = (*Next)(nil)
	_ Value       = (*Next)(nil)
	_ Instruction = (*Next)(nil)
)

// ================================= Assert Value

// ----------- assert
type Assert struct {
	anInstruction

	Cond     int64
	Msg      string
	MsgValue int64
}

var (
	_ Node        = (*Assert)(nil)
	_ User        = (*Assert)(nil)
	_ Instruction = (*Assert)(nil)
)

// ----------- Type-cast
// cast value -> type
type TypeCast struct {
	anValue

	Value int64
}

var (
	_ Node        = (*TypeCast)(nil)
	_ Value       = (*TypeCast)(nil)
	_ User        = (*TypeCast)(nil)
	_ Instruction = (*TypeCast)(nil)
)

// ------------- type value
type TypeValue struct {
	anValue
}

var (
	_ Node        = (*TypeValue)(nil)
	_ Value       = (*TypeValue)(nil)
	_ Instruction = (*TypeValue)(nil)
)

// ================================= Error Handler

type ErrorCatch struct {
	anValue
	CatchBody int64
	Exception int64
}

var _ Instruction = (*ErrorCatch)(nil)
var _ User = (*ErrorCatch)(nil)
var _ Value = (*ErrorCatch)(nil)

// ------------- ErrorHandler
type ErrorHandler struct {
	anInstruction
	Try, Final, Done int64
	// catch and exception align
	Catch []int64 // error catch
}

var _ Instruction = (*ErrorHandler)(nil)
var _ User = (*ErrorHandler)(nil)
var _ Node = (*ErrorHandler)(nil)

// -------------- PANIC
type Panic struct {
	anValue
	Info int64
}

var (
	_ Node        = (*Panic)(nil)
	_ User        = (*Panic)(nil)
	_ Instruction = (*Panic)(nil)
)

// --------------- RECOVER
type Recover struct {
	anValue
}

var (
	_ Node        = (*Recover)(nil)
	_ Value       = (*Recover)(nil)
	_ Instruction = (*Recover)(nil)
)

// control-flow instructions  ----------------------------------------
// jump / if / return / call / switch

// ----------- Jump
// The Jump instruction transfers control to the sole successor of its
// owning block.
//
// the block containing Jump instruction only have one successor block
type Jump struct {
	anInstruction
	To int64 // value
}

var _ Instruction = (*Jump)(nil)
var _ User = (*Jump)(nil)
var _ Node = (*Loop)(nil)

// ----------- IF
// The If instruction transfers control to one of the two successors
// of its owning block, depending on the boolean Cond: the first if
// true, the second if false.
type If struct {
	anInstruction

	Cond  int64
	True  int64
	False int64
}

func (i *If) GetSiblings() []*If {
	return i.getSiblings(nil)
}

func (i *If) getSiblings(m map[int64]struct{}) []*If {
	if m == nil {
		m = make(map[int64]struct{})
	}
	_, visited := m[i.GetId()]
	if visited {
		return nil
	}

	var ifs []*If
	if i.False <= 0 {
		return nil
	}

	val, ok := i.GetValueById(i.False)
	if !ok {
		return nil
	}
	falseBlock, ok := ToBasicBlock(val)
	if !ok || len(falseBlock.Insts) == 0 {
		return nil
	}
	raw := falseBlock.LastInst()
	lastIf, ok := ToIfInstruction(raw)
	if ok {
		m[lastIf.GetId()] = struct{}{}
		ifs = append(ifs, lastIf)
		ifs = append(ifs, lastIf.getSiblings(m)...)
	}
	return ifs
}

var (
	_ Node        = (*If)(nil)
	_ User        = (*If)(nil)
	_ Instruction = (*If)(nil)
)

// ----------- For
// for loop
type Loop struct {
	anInstruction

	Body, Exit int64 // basic block

	Init, Cond, Step int64
	Key              int64
}

var (
	_ Node        = (*Loop)(nil)
	_ User        = (*Loop)(nil)
	_ Instruction = (*Loop)(nil)
)

// ----------- Switch
type SwitchLabel struct {
	Value int64
	Dest  int64
}

func NewSwitchLabel(v Value, dest *BasicBlock) SwitchLabel {
	return SwitchLabel{
		Value: v.GetId(),
		Dest:  dest.GetId(),
	}
}

type Switch struct {
	anInstruction

	Cond         int64
	DefaultBlock *BasicBlock

	Label []SwitchLabel
}

var (
	_ Node        = (*Switch)(nil)
	_ User        = (*Switch)(nil)
	_ Instruction = (*Switch)(nil)
)

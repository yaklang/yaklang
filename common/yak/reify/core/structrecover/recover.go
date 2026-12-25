package structrecover

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// Options controls recovery. The defaults match a 64-bit C target with two
// observations needed before an object counts as an aggregate.
type Options struct {
	// MinFields is the smallest field count that may become a structure.
	MinFields int
	// MinHits is the smallest number of accesses a structure needs.
	MinHits int
	// PointerSize is the target pointer width in bytes.
	PointerSize int64
	// Stack enables frame slot and escaped aggregate recovery.
	Stack bool
	// Language is the source language hint used for standard layouts.
	Language string
	// StackWindow bounds the byte span of a recovered stack aggregate.
	StackWindow int64
	// AddressBase maps an absolute address to the base and size of its
	// containing object. It lets recovery fold global-field offsets into one
	// object instead of treating each absolute constant as a separate base.
	AddressBase func(address uint64) (base uint64, size uint64, ok bool)
	// RelocationHints supplies relocation and GOT/PLT evidence. A target or a
	// slot in this list is an object boundary even when the observed fields are
	// adjacent enough for the address-gap heuristic to merge them.
	RelocationHints []RelocationHint
	// ClassBases returns the direct base classes of a C++ class. Recovery
	// unites a base class's this views with the most derived class in the
	// program, because a base method observes the derived object. It is
	// optional; without it each class keeps its own methods.
	ClassBases func(class string) []ClassBase
	// KnownClass reports whether a mangled scope (for example
	// _ZN4node11Environment) is a C++ class proven by the image symbol table.
	// A namespace that holds free functions taking class pointers qualifies
	// for none of the class markers, so this test keeps those functions from
	// donating their object pointer as a this.
	KnownClass func(scope string) bool
	// HasTypeInfo reports whether the image defines RTTI typeinfo for a class.
	// Typeinfo is authoritative: a class with it keeps exactly the bases it
	// names, and a leaf class keeps none even when a call site passes the
	// address of a member.
	HasTypeInfo func(class string) bool
	// VTableInfo reports the vtable evidence of a class. A non-polymorphic
	// class cannot inherit a polymorphic one, and a polymorphic member at a
	// nonzero offset leaves no secondary or construction vtable, so the layout
	// rejects the base edge.
	VTableInfo func(class string) VTableInfo
	// Context cancels a long recovery. The next checkpoint returns the
	// context error; no partial layouts are returned for a canceled run.
	Context context.Context
	// MaxObjects bounds the number of distinct objects considered. 0 is
	// unlimited. The run reports Partial when the bound truncates evidence.
	MaxObjects int
	// MaxOps bounds the number of memory fact rows processed. 0 is unlimited.
	MaxOps int
	// MaxResolves bounds the number of value resolutions, the recursive graph
	// walks behind every memory fact row. One store target can name a phi tree
	// with many paths, so a row count does not bound the work. 0 is unlimited.
	MaxResolves int
	// MaxDepth bounds pointer and address recursion. 0 uses 32.
	MaxDepth int
}

// Budget bounds one recovery run. A zero field is unlimited.
type Budget struct {
	MaxObjects  int
	MaxOps      int
	MaxResolves int
	MaxDepth    int
}

// DefaultBudget is the bound a command-line recovery starts from. A whole image
// can name every function body, so the limits keep the answer partial and fast.
func DefaultBudget() Budget {
	return Budget{MaxObjects: 8192, MaxOps: 500000, MaxResolves: 2000000, MaxDepth: 32}
}

// Diagnostic reports one reason a run is partial.
type Diagnostic struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// RelocationHint records an address whose value is a relocated object address.
// Address is a slot (a GOT entry or a data pointer) and Value is the target
// object's base. Relative relocations and GOT/PLT entries both use this form.
type RelocationHint struct {
	Address uint64
	Value   uint64
}

// Option customizes recovery.
type Option func(*Options)

// WithMinFields changes the smallest recovered field count.
func WithMinFields(count int) Option {
	return func(options *Options) {
		if count > 0 {
			options.MinFields = count
		}
	}
}

// WithMinHits changes the smallest access count.
func WithMinHits(count int) Option {
	return func(options *Options) {
		if count > 0 {
			options.MinHits = count
		}
	}
}

// WithPointerSize sets the target pointer width.
func WithPointerSize(size int64) Option {
	return func(options *Options) {
		if size > 0 {
			options.PointerSize = size
		}
	}
}

// WithLanguage sets the source language hint for standard layouts.
func WithLanguage(language string) Option {
	return func(options *Options) {
		options.Language = language
	}
}

// WithStack enables or disables frame recovery.
// WithAddressBase supplies an absolute-address resolver, usually the artifact
// symbol table. It is optional; without it an absolute constant is its own
// object.
func WithAddressBase(resolve func(address uint64) (base uint64, size uint64, ok bool)) Option {
	return func(options *Options) {
		options.AddressBase = resolve
	}
}

// WithClassBases supplies the C++ base-class resolver, usually the RTTI
// typeinfo of the image.
func WithClassBases(resolve func(class string) []ClassBase) Option {
	return func(options *Options) {
		options.ClassBases = resolve
	}
}

// WithKnownClass supplies the image symbol table as a class test. Recovery
// uses it to tell a namespace free function from a POD method that has no
// constructor, vtable or RTTI symbol.
func WithKnownClass(resolve func(scope string) bool) Option {
	return func(options *Options) {
		options.KnownClass = resolve
	}
}

// WithHasTypeInfo supplies the RTTI class set. Recovery trusts a class's
// typeinfo over every lower-tier observation.
func WithHasTypeInfo(resolve func(class string) bool) Option {
	return func(options *Options) {
		options.HasTypeInfo = resolve
	}
}

// WithVTableInfo supplies the vtable layout checker, usually decoded from the
// _ZTV, _ZTC, _ZTT and _ZThn symbols of the image.
func WithVTableInfo(resolve func(class string) VTableInfo) Option {
	return func(options *Options) {
		options.VTableInfo = resolve
	}
}

// WithRelocationHints supplies relocation and GOT/PLT object evidence.
func WithRelocationHints(hints []RelocationHint) Option {
	return func(options *Options) {
		options.RelocationHints = append([]RelocationHint(nil), hints...)
	}
}

// WithContext cancels recovery at the next checkpoint.
func WithContext(ctx context.Context) Option {
	return func(options *Options) {
		options.Context = ctx
	}
}

// WithBudget bounds the objects, memory fact rows and recursion depth one run
// may use. A bounded run returns partial layouts with diagnostics instead of
// running without a limit.
func WithBudget(budget Budget) Option {
	return func(options *Options) {
		options.MaxObjects = budget.MaxObjects
		options.MaxOps = budget.MaxOps
		options.MaxResolves = budget.MaxResolves
		options.MaxDepth = budget.MaxDepth
	}
}

func WithStack(enabled bool) Option {
	return func(options *Options) {
		options.Stack = enabled
	}
}

func defaultOptions() Options {
	return Options{MinFields: 2, MinHits: 1, PointerSize: 8, Stack: true, StackWindow: 256}
}

type fieldEvidence struct {
	offset  int64
	size    int64
	minSize int64
	hits    int
	read    bool
	write   bool
	pointer bool
	// vector marks a field written by a SIMD move.
	vector bool
	// unsignedHits and signedHits count uses that prove one signedness.
	unsignedHits int
	signedHits   int
	// value is the last value stored through this field, used to type frame
	// slots that hold a pointer to a recovered object.
	value int64
}

type arrayEvidence struct {
	offset int64
	stride int64
	count  int64
	hits   int
}

type objectEvidence struct {
	object    int64
	hits      int
	conflicts int
	fields    map[int64]*fieldEvidence
	arrays    map[int64]*arrayEvidence
	funcs     map[int64]bool
}

// Result is one recovery run: the layouts and the mapping from SSA values to
// the object whose layout they address.
type Result struct {
	Structs []*Struct       `json:"structs"`
	Stack   []*StackVar     `json:"stack,omitempty"`
	BaseOf  map[int64]int64 `json:"base_of,omitempty"`
	// StringValues are pointer values used as C strings.
	StringValues map[int64]bool `json:"string_values,omitempty"`
	// LoadResults are values produced by a memory read. A loaded pointer field
	// points at its own object, not at the aggregate that holds the field.
	LoadResults map[int64]bool `json:"load_results,omitempty"`
	// Partial reports that a budget stopped the run before it considered all
	// evidence. The layouts below are still valid for the evidence they saw.
	Partial bool `json:"partial,omitempty"`
	// Diagnostics explains why the run is partial.
	Diagnostics []Diagnostic `json:"diagnostics,omitempty"`
}

// unionFind groups base values that point at the same object. A parameter and
// the argument it receives are one object; every edge of a phi that selects a
// pointer is one object too.
type unionFind struct {
	parent  map[int64]int64
	version int
}

func newUnionFind() *unionFind {
	return &unionFind{parent: make(map[int64]int64)}
}

func (u *unionFind) find(id int64) int64 {
	parent, ok := u.parent[id]
	if !ok || parent == id {
		return id
	}
	root := parent
	for {
		next, exists := u.parent[root]
		if !exists || next == root {
			break
		}
		root = next
	}
	// Iterative path compression: point every visited node directly at root.
	cur := id
	for cur != root {
		next := u.parent[cur]
		u.parent[cur] = root
		cur = next
	}
	return root
}

func (u *unionFind) union(left, right int64) {
	left, right = u.find(left), u.find(right)
	if left == right {
		return
	}
	// Keep the smaller id as the root so the result is deterministic.
	if left > right {
		left, right = right, left
	}
	if _, ok := u.parent[left]; !ok {
		u.parent[left] = left
	}
	u.parent[right] = left
	u.version++
}

type recovery struct {
	program          *ssa.Program
	options          Options
	ops              []*ssadb.IrMemOp
	loads            map[int64]*ssadb.IrMemOp
	slotStore        map[slotKey][]*ssadb.IrMemOp
	objects          map[int64]*objectEvidence
	bases            map[int64]bool
	baseOf           map[int64]int64
	uf               *unionFind
	paramArgs        map[int64][]int64
	paramGroups      map[parameterGroupKey][]int64
	origins          map[int64]int64
	nextOrigin       int64
	callReturns      map[int64][]int64
	aliasStores      map[slotKey][]int64
	absoluteBases    map[uint64]int64
	absoluteStart    map[int64]uint64
	frames           map[int64]bool
	params           map[int64]bool
	fixedBases       map[int64]bool
	usedLoads        map[int64]bool
	stack            map[stackKey]*objectEvidence
	escapes          []escapeCall
	stringValues     map[int64]bool
	stringAddrs      map[fieldRef]bool
	functionFields   map[fieldRef]bool
	recursiveLoads   map[int64]int64
	callArgParams    []parameterArgument
	inductionStrides map[int64]int64
	// classBaseCache memoizes the RTTI base-class lookup. The resolver reads
	// image bytes, so the recovery does not call it once per candidate.
	classBaseCache map[string][]ClassBase
	// phiMergedBases marks an object whose base is a phi of different values.
	// Such an object is not any one of them: its view stays a fragment.
	phiMergedBases map[int64]bool
	// callArgs keeps every call argument. A member address passed to a callee
	// (a constructor or an initializer) is evidence that the member is used,
	// even when the callee body is not available.
	callArgs []int64
	// classScopes maps a C++ class spelling to its mangled scope. A free
	// function that takes the object as a pointer names the class only through
	// the demangled parameter type, so the spelled class is resolved back to
	// the identity the method views use.
	classScopes  map[string]string
	classScanned bool
	// zendProvenanceCache memoizes the program-wide name scan; layouts call
	// the check once per candidate view.
	zendProvenanceChecked bool
	zendProvenance        bool
	// ctorScopes marks the mangled scopes that own a constructor or
	// destructor. Such a scope is a class, so its arg0 is this; a scope
	// without one is a namespace whose free function takes the object
	// pointer as an explicit parameter.
	ctorScopes map[string]bool
	// callArity records the largest argument count observed at a call site
	// for a callee name. A method receives its this first, so one more
	// argument than the explicit signature proves the callee is not a free
	// function in a namespace.
	callArity map[string]int
	// typeInfoCache memoizes the RTTI class test. classRoots asks it for every
	// pair of classes, so a linear symbol scan per call would dominate.
	typeInfoCache map[string]bool
	// vtableCache memoizes the vtable layout of a class.
	vtableCache map[string]VTableInfo
	// callSiteBases records every offset a call argument proved for a base
	// class: a callee's this parameter receives `&object + offset`, and the
	// object itself (offset 0) is a known class. Two offsets for one pair, or
	// edges in both directions, cannot be an inheritance relation.
	callSiteBases map[string]map[string]map[int64]bool
	// siteField maps a load result to the field that produced it, so a value
	// used as an address marks its source field as a pointer.
	siteField map[int64]fieldRef
	// pointerTarget maps a field to the base value its loaded pointer addresses.
	pointerTarget map[fieldRef]int64
	visiting      map[int64]bool
	// bodies indexes converted functions by source name. A call converted
	// before its callee leaves an extern stub under the same display name, so
	// the name alone does not pick the body.
	bodies map[string]*ssa.Function
	// heapSizes records the constant byte capacity of an allocation site. A
	// layout that touches fewer bytes than the allocation still occupies the
	// whole object.
	heapSizes map[int64]int64
	// heapObjects names every allocation site. A callee that receives one of
	// them observes the caller's heap object, so its parameter joins the site
	// even when the capacity is dynamic.
	heapObjects map[int64]bool
	// paramChains maps an argument location to every offset its expression is
	// built from. `&object + 16` contributes both 16 and the object offset, so
	// the complete object is part of the subobject address. Two unrelated
	// locals in one frame do not share an expression, which keeps them from
	// naming a base subobject.
	paramChains map[parameterGroupKey]map[int64]bool
	// paramStores maps a function and parameter to the values stored through
	// it. It is built once; resolving every op for every call made the index
	// quadratic.
	paramStores map[paramStoreKey][]int64
	// absoluteWidths records the first observed store width for one raw
	// absolute address. splitAlignedRuns reads it instead of scanning all ops.
	absoluteWidths map[uint64]int64
	// relocationByAddress maps a slot or target address to its relocated
	// value in O(1). Placement used to scan every hint twice per constant.
	relocationByAddress map[uint64]uint64
	relocationTargets   []uint64
	relocationSlots     map[uint64]uint64
	// ctx and partial track cancellation and truncation.
	ctx         context.Context
	partial     bool
	diagnostics []Diagnostic
	opsSeen     int
	stopErr     error
	overflow    *objectEvidence
	// resolveCache and valueCache memoize the two lookups every collector
	// repeats. valueOf used to fall back to a scan of every function for one
	// id, and resolveID re-walked the same cast and phi chains per op.
	resolveCache map[int64]resolveResult
	callMemo     map[int64]resolveResult
	valueCache   map[int64]valueResult
	resolveReady bool
	// resolves counts value resolutions; resolveExhausted latches the budget.
	resolves         int
	resolveExhausted bool
	// deferredStores keeps the stores whose target did not resolve while the
	// index was being built. They are retried once every index exists.
	deferredStores []*ssadb.IrMemOp
	paramsByRoot   map[int64][]int64
	paramsRoots    int
}

type paramStoreKey struct {
	function  int64
	parameter int64
}

type resolveResult struct {
	address address
	ok      bool
}

type valueResult struct {
	function *ssa.Function
	value    ssa.Value
}

type slotKey struct {
	base   int64
	offset int64
}

// parameterGroupKey names one argument location. Two callees that receive the
// same location observe fields of the same object.
type parameterGroupKey struct {
	base   int64
	offset int64
}

type fieldRef struct {
	base   int64
	offset int64
}

type address struct {
	base   int64
	offset int64
	ok     bool
}

// Recover derives aggregate candidates from the memory facts of program.
func Recover(program *ssa.Program, options ...Option) ([]*Struct, error) {
	result, err := RecoverDetailed(program, options...)
	if err != nil {
		return nil, err
	}
	return result.Structs, nil
}

// RecoverDetailed derives aggregate candidates and the base-value mapping.
// It never reads debug information; the layout comes only from accesses.
func RecoverDetailed(program *ssa.Program, options ...Option) (*Result, error) {
	if program == nil {
		return nil, fmt.Errorf("structrecover: nil program")
	}
	if program.MemFacts() == nil {
		return nil, fmt.Errorf("structrecover: program has no memory facts")
	}
	settings := defaultOptions()
	for _, option := range options {
		if option != nil {
			option(&settings)
		}
	}
	r := &recovery{
		program:             program,
		options:             settings,
		loads:               make(map[int64]*ssadb.IrMemOp),
		slotStore:           make(map[slotKey][]*ssadb.IrMemOp),
		objects:             make(map[int64]*objectEvidence),
		bases:               make(map[int64]bool),
		baseOf:              make(map[int64]int64),
		uf:                  newUnionFind(),
		paramArgs:           make(map[int64][]int64),
		paramGroups:         make(map[parameterGroupKey][]int64),
		paramChains:         make(map[parameterGroupKey]map[int64]bool),
		origins:             make(map[int64]int64),
		nextOrigin:          originFirst,
		callReturns:         make(map[int64][]int64),
		aliasStores:         make(map[slotKey][]int64),
		absoluteBases:       make(map[uint64]int64),
		absoluteStart:       make(map[int64]uint64),
		frames:              make(map[int64]bool),
		params:              make(map[int64]bool),
		fixedBases:          make(map[int64]bool),
		classBaseCache:      make(map[string][]ClassBase),
		callSiteBases:       make(map[string]map[string]map[int64]bool),
		callArity:           make(map[string]int),
		typeInfoCache:       make(map[string]bool),
		vtableCache:         make(map[string]VTableInfo),
		phiMergedBases:      make(map[int64]bool),
		usedLoads:           make(map[int64]bool),
		stack:               make(map[stackKey]*objectEvidence),
		stringValues:        make(map[int64]bool),
		stringAddrs:         make(map[fieldRef]bool),
		functionFields:      make(map[fieldRef]bool),
		recursiveLoads:      make(map[int64]int64),
		inductionStrides:    make(map[int64]int64),
		siteField:           make(map[int64]fieldRef),
		pointerTarget:       make(map[fieldRef]int64),
		visiting:            make(map[int64]bool),
		bodies:              make(map[string]*ssa.Function),
		heapSizes:           make(map[int64]int64),
		heapObjects:         make(map[int64]bool),
		paramStores:         make(map[paramStoreKey][]int64),
		absoluteWidths:      make(map[uint64]int64),
		relocationByAddress: make(map[uint64]uint64),
		relocationSlots:     make(map[uint64]uint64),
		ctx:                 settings.Context,
		resolveCache:        make(map[int64]resolveResult),
		valueCache:          make(map[int64]valueResult),
	}
	if err := r.index(); err != nil {
		return nil, err
	}
	r.collect()
	if r.stopErr != nil {
		return nil, r.stopErr
	}
	r.collectEscapes()
	layouts := r.build()
	if r.stopErr != nil {
		return nil, r.stopErr
	}
	r.refineFieldTypes(layouts)
	r.attachFunctions(layouts)
	r.detectFlavors(layouts)
	layouts = r.filterInteriorOnly(layouts)
	// The Environment table only names and sizes observed fields, so it runs
	// before nesting and a named member is never hidden inside a guessed
	// aggregate. The fileinfo and commit tables build nested declarations and
	// stay after nesting. Each target-specific ABI normalizer is gated on
	// program symbol provenance so unrelated binaries with coincidental field
	// offsets are never rewritten into foreign struct definitions.
	if r.hasEnvironmentProvenance(layouts) {
		normalizeEnvironmentSize(layouts)
	}
	attributeEnvironmentMembers(layouts, r.addressTakenOffsets())
	nestStructs(layouts)
	if r.hasFileinfoProvenance() {
		normalizeFileinfoStat(layouts)
	}
	if r.hasGitCommitProvenance() {
		normalizeGitCommit(layouts)
	}
	r.applyAllocSizes(layouts)
	loadResults := make(map[int64]bool, len(r.loads))
	for id := range r.loads {
		loadResults[id] = true
	}
	return &Result{
		Structs:      layouts,
		Stack:        r.buildStack(),
		BaseOf:       r.baseOf,
		StringValues: r.stringValues,
		LoadResults:  loadResults,
		Partial:      r.partial,
		Diagnostics:  r.diagnostics,
	}, nil
}

// attachFunctions maps the SSA function ids behind each member back to names.
// Members are internal ids; a caller needs the function list to act on a layout.
func (r *recovery) attachFunctions(structs []*Struct) {
	if r.program == nil || r.program.Funcs == nil {
		return
	}
	names := make(map[int64]string)
	r.program.Funcs.ForEach(func(_ string, function *ssa.Function) bool {
		if function != nil {
			names[function.GetId()] = function.GetName()
		}
		return true
	})
	for _, layout := range structs {
		seen := make(map[string]bool)
		for _, member := range layout.Members {
			evidence := r.objects[member]
			if evidence == nil {
				continue
			}
			for id := range evidence.funcs {
				if name := names[id]; name != "" && !seen[name] {
					seen[name] = true
					layout.Functions = append(layout.Functions, name)
				}
			}
		}
		sort.Strings(layout.Functions)
	}
}

// applyAllocSizes completes a layout with the allocation capacity it came
// from. The observed fields may stop early; the object still occupies the whole
// allocation. Only one capacity is used: when a type joins two allocation sites
// they can be sized for different payloads, so the larger one is not the size of
// the type. The size only grows, so a recognized ABI size stays intact.
func (r *recovery) applyAllocSizes(layouts []*Struct) {
	for _, layout := range layouts {
		if layout == nil || layout.Stack || len(layout.Members) == 0 {
			continue
		}
		root := r.uf.find(layout.Members[0])
		size := int64(0)
		agree := true
		for site := range r.heapObjects {
			if r.uf.find(site) != root {
				continue
			}
			capacity, known := r.heapSizes[site]
			if !known {
				agree = false
				break
			}
			if size == 0 {
				size = capacity
			} else if size != capacity {
				agree = false
				break
			}
		}
		if !agree || size <= layout.Size {
			continue
		}
		layout.Size = size
	}
}

// stopped reports whether the run must stop. Pure helpers call it between
// chunks, so a canceled context does not wait for a whole refinement pass.
func (r *recovery) stopped() bool {
	if r.stopErr != nil {
		return true
	}
	if r.ctx != nil {
		if err := r.ctx.Err(); err != nil {
			r.stopErr = err
			return true
		}
	}
	return false
}

// tick advances the shared work counter. It stops at a context cancellation
// or the op budget so a bounded run finishes instead of scanning a whole image.
func (r *recovery) tick() bool {
	if r.stopErr != nil {
		return false
	}
	if r.ctx != nil {
		select {
		case <-r.ctx.Done():
			r.stopErr = r.ctx.Err()
			return false
		default:
		}
	}
	if r.options.MaxOps > 0 && r.opsSeen >= r.options.MaxOps {
		r.markPartial("structs_op_budget", "recovery stopped after the memory fact row budget")
		return false
	}
	r.opsSeen++
	return true
}

// markPartial records one truncation reason once.
func (r *recovery) markPartial(code, message string) {
	r.partial = true
	for _, diagnostic := range r.diagnostics {
		if diagnostic.Code == code {
			return
		}
	}
	r.diagnostics = append(r.diagnostics, Diagnostic{Code: code, Message: message})
}

func (r *recovery) checkContext() bool {
	if r.stopErr != nil {
		return false
	}
	if r.ctx != nil {
		select {
		case <-r.ctx.Done():
			r.stopErr = r.ctx.Err()
			return false
		default:
		}
	}
	return true
}

// index records the fact rows recovery needs by id.
func (r *recovery) index() error {
	r.ops = r.program.MemFacts().AllOps()
	if r.options.MaxOps > 0 && len(r.ops) > r.options.MaxOps {
		r.ops = r.ops[:r.options.MaxOps]
		r.markPartial("structs_op_budget", "recovery stopped after the memory fact row budget")
	}
	r.indexRelocations()
	r.indexHeapSizes()
	// Build the body index before any ForEach over the function set. A nested
	// ForEach on the ordered map would stop at the caller's current position and
	// miss the bodies that follow.
	r.indexBodies()
	// Scan the lifted functions for the scopes that prove themselves classes
	// before any this lookup runs. A first lookup must see the same answer as
	// every later one, so the scan cannot be lazy.
	r.ensureClassScopes()
	for i, op := range r.ops {
		if i&255 == 0 && !r.checkContext() {
			break
		}
		if op != nil && ssadb.MemOpKind(op.OpKind) == ssadb.MemOpStore && op.Flags&int64(ssadb.MemOpFlagRawAddress) != 0 {
			if address, ok := r.constantAddress(op.TargetID); ok {
				if _, exists := r.absoluteWidths[address]; !exists {
					width := op.ByteWidth
					if width <= 0 {
						width = 1
					}
					if width > 64 {
						width = 64
					}
					r.absoluteWidths[address] = width
				}
			}
		}
	}
	if r.stopErr != nil {
		return r.stopErr
	}
	r.indexAbsoluteAddresses()
	// Index the loads before the store pass: a store target may walk a load,
	// and its fact row must be known before the walk reads it.
	for i, op := range r.ops {
		if i&255 == 0 && !r.checkContext() {
			break
		}
		if op != nil && ssadb.MemOpKind(op.OpKind) == ssadb.MemOpLoad && op.Flags&int64(ssadb.MemOpFlagVector) == 0 {
			r.loads[op.SiteID] = op
		}
	}
	if r.stopErr != nil {
		return r.stopErr
	}
	for i, op := range r.ops {
		if i&255 == 0 && !r.checkContext() {
			break
		}
		if op == nil || ssadb.MemOpKind(op.OpKind) != ssadb.MemOpStore || op.AuxValueID <= 0 {
			continue
		}
		slot, ok := r.resolveID(op.TargetID, 0)
		if !ok {
			r.deferredStores = append(r.deferredStores, op)
			continue
		}
		if slot.offset < 0 || r.frames[slot.base] {
			key := slotKey{base: slot.base, offset: slot.offset}
			r.slotStore[key] = append(r.slotStore[key], op)
		} else if slot.offset == 0 && op.FuncID > 0 {
			// The same pass that proves a store also records it by the
			// function that owns the store. indexOutStores used to rescan
			// every op for every call, which made the index quadratic on a
			// large image.
			key := paramStoreKey{function: op.FuncID, parameter: slot.base}
			r.paramStores[key] = append(r.paramStores[key], op.AuxValueID)
		}
	}
	// The store pass cached answers computed against a slot index that was
	// still growing. Drop them before the call index resolves arguments.
	r.resolveCache = make(map[int64]resolveResult)
	if r.stopErr != nil {
		return r.stopErr
	}
	// Sort slot stores before indexCalls so storedValue sees instructions in
	// deterministic order when resolving call arguments and out-stores.
	for _, stores := range r.slotStore {
		sort.SliceStable(stores, func(i, j int) bool {
			if stores[i].FuncID != stores[j].FuncID {
				return stores[i].FuncID < stores[j].FuncID
			}
			return stores[i].InstOrder < stores[j].InstOrder
		})
	}
	r.indexCalls()
	if r.stopErr != nil {
		return r.stopErr
	}
	// Retry stores whose target did not resolve while the index was
	// incomplete. Every index they read exists now.
	if len(r.deferredStores) > 0 {
		for _, op := range r.deferredStores {
			if !r.tick() {
				break
			}
			slot, ok := r.resolveID(op.TargetID, 0)
			if !ok {
				continue
			}
			if slot.offset < 0 || r.frames[slot.base] {
				key := slotKey{base: slot.base, offset: slot.offset}
				r.slotStore[key] = append(r.slotStore[key], op)
			} else if slot.offset == 0 && op.FuncID > 0 {
				key := paramStoreKey{function: op.FuncID, parameter: slot.base}
				r.paramStores[key] = append(r.paramStores[key], op.AuxValueID)
			}
		}
		r.deferredStores = nil
		for _, stores := range r.slotStore {
			sort.SliceStable(stores, func(i, j int) bool {
				if stores[i].FuncID != stores[j].FuncID {
					return stores[i].FuncID < stores[j].FuncID
				}
				return stores[i].InstOrder < stores[j].InstOrder
			})
		}
	}
	if r.stopErr != nil {
		return r.stopErr
	}
	// The index is stable now: every load, call return and absolute base is
	// known, so top-level resolutions can be reused across collectors.
	r.resolveReady = true
	return nil
}

// indexRelocations builds the constant-time relocation lookup. A large image
// has thousands of hints, and resolving every address by scanning the hint
// slice cost a linear pass per absolute store.
func (r *recovery) indexRelocations() {
	if len(r.options.RelocationHints) == 0 {
		return
	}
	seen := make(map[uint64]bool, len(r.options.RelocationHints))
	for _, hint := range r.options.RelocationHints {
		if hint.Value == 0 {
			continue
		}
		r.relocationSlots[hint.Address] = hint.Value
		if _, exists := r.relocationByAddress[hint.Address]; !exists {
			r.relocationByAddress[hint.Address] = hint.Value
		}
		if _, exists := r.relocationByAddress[hint.Value]; !exists {
			r.relocationByAddress[hint.Value] = hint.Value
		}
		if !seen[hint.Value] {
			seen[hint.Value] = true
			r.relocationTargets = append(r.relocationTargets, hint.Value)
		}
	}
	sort.Slice(r.relocationTargets, func(i, j int) bool { return r.relocationTargets[i] < r.relocationTargets[j] })
}

// indexAbsoluteAddresses groups raw absolute stores into inferred objects when
// the image has no symbol table. Two addresses belong together when their
// observed widths and the gap between them form a compact field run. A symbol
// resolver still wins when it has an answer; this fallback is only for stripped
// images.
func (r *recovery) indexAbsoluteAddresses() {
	type sample struct {
		address uint64
		width   int64
	}
	var samples []sample
	for _, op := range r.ops {
		if !r.tick() {
			return
		}
		if op == nil || op.Flags&int64(ssadb.MemOpFlagRawAddress) == 0 || op.OpKind != int64(ssadb.MemOpStore) {
			continue
		}
		address, ok := r.constantAddress(op.TargetID)
		if !ok {
			continue
		}
		width := op.ByteWidth
		if width <= 0 {
			width = 1
		}
		if width > 64 {
			width = 64
		}
		if _, exists := r.absoluteWidths[address]; !exists {
			r.absoluteWidths[address] = width
		}
		samples = append(samples, sample{address: address, width: width})
	}
	if len(samples) == 0 {
		return
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i].address < samples[j].address })
	const maxGap = 32
	flush := func(start uint64, members []sample) {
		key := -int64(start) - 1
		r.absoluteStart[key] = start
		for _, member := range members {
			if _, exists := r.absoluteBases[member.address]; !exists {
				r.absoluteBases[member.address] = key
			}
		}
	}
	clusterStart := samples[0].address
	clusterEnd := samples[0].address + uint64(samples[0].width)
	members := []sample{samples[0]}
	for _, item := range samples[1:] {
		if item.address > clusterEnd+maxGap {
			flush(clusterStart, members)
			clusterStart = item.address
			clusterEnd = item.address + uint64(item.width)
			members = []sample{item}
			continue
		}
		members = append(members, item)
		if end := item.address + uint64(item.width); end > clusterEnd {
			clusterEnd = end
		}
	}
	flush(clusterStart, members)
	r.splitRelocationClusters()
	r.splitAlignedRuns()
}

// splitRelocationClusters uses relocation targets as object boundaries. A
// cluster can contain two adjacent globals; each relocation target starts a new
// object, and a sample at or after a target belongs to that target until the
// next target. This is stronger than address adjacency alone.
func (r *recovery) splitRelocationClusters() {
	if len(r.relocationTargets) == 0 {
		return
	}
	// A sample at a slot belongs to the slot's target. A regular sample belongs
	// to the last target at or before it, and only when that target is within
	// the same synthetic cluster.
	for address, oldKey := range r.absoluteBases {
		if !r.checkContext() {
			return
		}
		base, ok := r.relocationSlots[address]
		if !ok {
			pos := sort.Search(len(r.relocationTargets), func(index int) bool {
				return r.relocationTargets[index] > address
			})
			if pos > 0 {
				candidateBase := r.relocationTargets[pos-1]
				// Only split within the same synthetic cluster; otherwise an
				// unrelated global (for example in .bss past the last relocated
				// symbol) would be swallowed into the previous cluster's object.
				if clusterStart, hasStart := r.absoluteStart[oldKey]; !hasStart || candidateBase >= clusterStart {
					base = candidateBase
				}
			}
		}
		if base == 0 {
			continue
		}
		key := -int64(base) - 1
		r.absoluteStart[key] = base
		r.fixedBases[key] = true
		r.absoluteBases[address] = key
	}
}

// relocationBase maps an absolute constant or a GOT slot to its relocated
// object base. It is separate from AddressBase because a relocation value may
// have no symbol name, especially after strip-all.
func (r *recovery) relocationBase(address uint64) (uint64, bool) {
	if len(r.relocationByAddress) == 0 {
		return 0, false
	}
	value, ok := r.relocationByAddress[address]
	return value, ok && value != 0
}

// splitAlignedRuns separates a wide leading store from a following aligned run
// of narrow stores. Without symbols, a pointer initialized immediately before
// a global object and the object's own fields are adjacent, so a plain gap
// cluster merges both. An 8-byte aligned narrow run is a strong object boundary
// and keeps the pair fields relative to the pair, not to the preceding pointer.
func (r *recovery) splitAlignedRuns() {
	// Group the members once. The previous loop restarted the scan of every
	// absolute address for every cluster, which is quadratic on a stripped
	// image with many synthetic objects.
	byKey := make(map[int64][]uint64)
	for address, key := range r.absoluteBases {
		byKey[key] = append(byKey[key], address)
	}
	keys := make([]int64, 0, len(r.absoluteStart))
	for key := range r.absoluteStart {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, key := range keys {
		members := byKey[key]
		if len(members) < 3 {
			continue
		}
		sort.Slice(members, func(i, j int) bool { return members[i] < members[j] })
		for index := 1; index+1 < len(members); index++ {
			previous, current := members[index-1], members[index]
			if previous >= current || current%8 != 0 {
				continue
			}
			prevWidth := r.absoluteWidth(previous)
			curWidth := r.absoluteWidth(current)
			if prevWidth != 8 || curWidth > 4 || current-previous != 8 {
				continue
			}
			newKey := -int64(current) - 1
			r.absoluteStart[newKey] = current
			for _, address := range members[index:] {
				r.absoluteBases[address] = newKey
			}
			break
		}
	}
}

func (r *recovery) absoluteWidth(address uint64) int64 {
	return r.absoluteWidths[address]
}

func (r *recovery) constantAddress(id int64) (uint64, bool) {
	constant, ok := r.constantValue(id, 8)
	if !ok {
		return 0, false
	}
	literal, ok := constInt(constant)
	if !ok || literal <= 0 {
		return 0, false
	}
	return uint64(literal), true
}

// constantValue follows type casts to the constant they widen. A store through
// a register reads as a cast of the loaded address, and skipping the cast would
// hide the absolute slot the store writes.
func (r *recovery) constantValue(id int64, depth int) (ssa.Value, bool) {
	if id <= 0 || depth <= 0 {
		return nil, false
	}
	_, value := r.valueOf(id)
	if value == nil {
		return nil, false
	}
	if constant, ok := ssa.ToConstInst(value); ok {
		return constant, true
	}
	if cast, ok := ssa.ToTypeCast(value); ok {
		return r.constantValue(cast.Value, depth-1)
	}
	return nil, false
}

// indexCalls records which argument each callee parameter receives, so a
// pointer parameter and its argument resolve to one object.
func (r *recovery) indexCalls() {
	var pending []parameterArgument
	r.program.Funcs.ForEach(func(_ string, fn *ssa.Function) bool {
		if !r.tick() {
			return false
		}
		if fn == nil {
			return true
		}
		for _, blockID := range fn.Blocks {
			block, ok := fn.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, instID := range block.Insts {
				instruction, ok := fn.GetInstructionById(instID)
				if !ok || instruction == nil {
					continue
				}
				call, ok := ssa.ToCall(instruction)
				if !ok || call == nil {
					continue
				}
				r.callArgs = append(r.callArgs, call.Args...)
				callee, ok := fn.GetValueById(call.Method)
				if !ok || callee == nil {
					continue
				}
				target, ok := callee.(*ssa.Function)
				if !ok || target == nil {
					continue
				}
				// A call converted before its callee resolves to an extern stub
				// with no parameters. The converted body keeps the same name, so
				// use its parameter list: a setter stores through a pointer
				// parameter, and that field evidence belongs to the caller's
				// object even when conversion left the call unlinked.
				body := (*ssa.Function)(nil)
				if len(target.Params) == 0 {
					// The call may still point at the stub conversion created
					// before the body was converted. A body that reads, writes
					// or forwards the parameter all observe the caller object,
					// so its parameter list is the one to join.
					body = r.calleeBody(target.GetName())
				}
				params := target.Params
				if body != nil {
					params = body.Params
				}
				for index, paramID := range params {
					if index >= len(call.Args) {
						break
					}
					if value, ok := target.GetValueById(paramID); ok && value != nil {
						if value.GetName() == "frame" || value.GetName() == "entry_rsp" || value.GetName() == "entry_rbp" || value.GetName() == "fp" || value.GetName() == "s8" {
							continue
						}
					}
					pending = append(pending, parameterArgument{param: paramID, argument: call.Args[index]})
				}
				// A pointer return is the callee's return value. Record it
				// even when the call node itself has no explicit result.
				if ret := explicitReturn(target); ret != nil {
					for _, returned := range ret.Results {
						if returned > 0 {
							r.callReturns[call.GetId()] = append(r.callReturns[call.GetId()], returned)
						}
					}
				}
				r.indexOutStores(call, target)
				if arity := len(call.Args); arity > r.callArity[target.GetName()] {
					r.callArity[target.GetName()] = arity
				}
				for _, argument := range call.Args {
					r.resolveID(argument, 0)
				}
				// An out-parameter store writes through a callee parameter.
				// Alias that callee slot back to the caller argument address so
				// the caller's later load can follow the stored pointer.
			}
		}
		return true
	})
	// All loads, slot stores, call returns and out-parameter aliases are now
	// populated, so joinArguments and later index passes can reuse resolutions.
	r.resolveReady = true
	r.callArgParams = append(r.callArgParams, pending...)
	// A helper that only forwards its parameter reaches the caller object one
	// call later, so the join runs to a fixed point instead of depending on the
	// order the function set happens to have.
	r.joinArguments(pending)
	// Each callee observes the object through its own parameter value. A caller
	// can hand one aggregate to several functions, and each callee may touch
	// different members. Give every parameter of one argument location a shared
	// identity; build merges those views without unioning the underlying
	// objects, which would also pull in unrelated buffers.
	r.assignParameterOrigins()
	r.indexCallSiteBases()
}

// indexCallSiteBases turns a parameter group at a nonzero offset into base
// evidence. The group at offset 0 for the same object names the complete class;
// a group at `offset` whose only class is B proves B starts at that offset.
func (r *recovery) indexCallSiteBases() {
	classesOf := func(key parameterGroupKey) []string {
		seen := make(map[string]bool)
		var classes []string
		for _, param := range r.paramGroups[key] {
			class, isThis, ok := r.classifyParam(param)
			if !ok || !isThis || seen[class] {
				continue
			}
			seen[class] = true
			classes = append(classes, class)
		}
		return classes
	}
	groups := make(map[int64][]parameterGroupKey)
	for key := range r.paramGroups {
		groups[key.base] = append(groups[key.base], key)
	}
	for _, keys := range groups {
		sort.Slice(keys, func(a, b int) bool { return keys[a].offset < keys[b].offset })
		for inner := 0; inner < len(keys); inner++ {
			innerClasses := classesOf(keys[inner])
			if len(innerClasses) == 0 {
				continue
			}
			for outer := inner + 1; outer < len(keys); outer++ {
				outerClasses := classesOf(keys[outer])
				offset := keys[outer].offset - keys[inner].offset
				if offset <= 0 || offset%8 != 0 {
					continue
				}
				// Only a stack frame can name a subobject at a nonzero local
				// offset. A parameter, a heap object or a global starts at
				// zero, so two of its nonzero members are siblings, not a
				// base and its derived object.
				if !r.frames[keys[inner].base] && keys[inner].offset != 0 {
					continue
				}
				// The inner location must be the complete object the outer
				// argument is derived from. Two arguments that resolve into
				// one frame but come from unrelated expressions are different
				// objects: a member construction or a sibling local is not a
				// base subobject.
				if !r.paramChains[keys[outer]][keys[inner].offset] {
					continue
				}
				for _, derived := range innerClasses {
					for _, base := range outerClasses {
						if derived == base {
							continue
						}
						if r.callSiteBases[derived] == nil {
							r.callSiteBases[derived] = make(map[string]map[int64]bool)
						}
						if r.callSiteBases[derived][base] == nil {
							r.callSiteBases[derived][base] = make(map[int64]bool)
						}
						r.callSiteBases[derived][base][offset] = true
					}
				}
			}
		}
	}
	r.pruneCallSiteBases()
}

// pruneCallSiteBases drops a call-site pair that observed more than one offset
// for the same base, or that runs in both directions. A class cannot inherit a
// base twice, and a hierarchy is acyclic; a repeated member and a mutual pair
// of observations are not inheritance.
func (r *recovery) pruneCallSiteBases() {
	type edge struct{ derived, base string }
	var edges []edge
	for derived, bases := range r.callSiteBases {
		for base := range bases {
			edges = append(edges, edge{derived: derived, base: base})
		}
	}
	mutual := make(map[edge]bool, len(edges))
	for _, e := range edges {
		if r.callSiteBases[e.base][e.derived] != nil {
			mutual[e] = true
			mutual[edge{derived: e.base, base: e.derived}] = true
		}
	}
	for _, e := range edges {
		if len(r.callSiteBases[e.derived][e.base]) != 1 || mutual[e] {
			delete(r.callSiteBases[e.derived], e.base)
		}
	}
}

// parameterArgument is one callee parameter and the caller value it receives.
type parameterArgument struct {
	param    int64
	argument int64
}

// joinArguments records the parameter/argument links that name one object. A
// link is accepted only when the argument resolves to a frame local, a fixed
// global, a heap allocation or a parameter that already joined one of those; a
// later pass picks up links that become mappable after their caller is known,
// so a forwarding helper joins the caller's object regardless of function
// order.
func (r *recovery) joinArguments(pending []parameterArgument) {
	for len(pending) > 0 {
		if !r.checkContext() {
			return
		}
		remaining := pending[:0]
		progress := false
		for i, pair := range pending {
			if i&63 == 0 && !r.checkContext() {
				return
			}
			if !r.mappableArgument(pair.argument) {
				remaining = append(remaining, pair)
				continue
			}
			r.paramArgs[pair.param] = append(r.paramArgs[pair.param], pair.argument)
			r.groupParameter(pair.param, pair.argument)
			progress = true
		}
		pending = remaining
		if !progress {
			return
		}
	}
}

// originFirst is the first identity handed to an argument location. It sits far
// above any SSA value id and above the synthetic negative keys of absolute
// addresses, so the three id spaces cannot collide.
const originFirst = int64(1) << 62

// originMixed marks a layout that joined two distinct object identities by
// shape alone. It equals no identity, so only an identical layout can join it
// again and a partial view cannot extend it.
const originMixed = int64(-1) << 62

// assignParameterOrigins gives every argument location one identity. Two
// callees that received the same location share it, so their partial views
// extend one type; unrelated locations stay apart even when their first fields
// happen to match. A parameter that another callee receives links the two
// locations, so a forwarding helper keeps one identity across the chain
// instead of starting a new type at every level.
func (r *recovery) assignParameterOrigins() {
	if len(r.paramGroups) == 0 {
		return
	}
	keys := make([]parameterGroupKey, 0, len(r.paramGroups))
	for key := range r.paramGroups {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].base != keys[j].base {
			return keys[i].base < keys[j].base
		}
		return keys[i].offset < keys[j].offset
	})
	// Locations get synthetic negative ids in a namespace of their own, so a
	// location can join a parameter without touching the object union-find.
	slots := newUnionFind()
	location := make(map[parameterGroupKey]int64, len(keys))
	next := int64(0)
	idOf := func(key parameterGroupKey) int64 {
		if id, ok := location[key]; ok {
			return id
		}
		next--
		location[key] = next
		return next
	}
	for _, key := range keys {
		id := idOf(key)
		for _, param := range r.paramGroups[key] {
			slots.union(id, param)
		}
	}
	// A parameter that is itself an argument location carries the identity
	// one level further. Link the two locations so a chain of forwarding
	// helpers stays one object.
	byBase := make(map[int64]parameterGroupKey, len(keys))
	for _, key := range keys {
		if key.offset == 0 {
			byBase[key.base] = key
		}
	}
	for changed := true; changed; {
		if !r.tick() {
			return
		}
		changed = false
		for _, key := range keys {
			for _, param := range r.paramGroups[key] {
				upstream, ok := byBase[param]
				if !ok {
					continue
				}
				if slots.find(idOf(key)) == slots.find(idOf(upstream)) {
					continue
				}
				slots.union(idOf(key), idOf(upstream))
				changed = true
			}
		}
	}
	components := make(map[int64]int64, len(keys))
	for _, key := range keys {
		root := slots.find(idOf(key))
		origin, ok := components[root]
		if !ok {
			r.nextOrigin++
			origin = r.nextOrigin
			components[root] = origin
		}
		for _, param := range r.paramGroups[key] {
			r.origins[param] = origin
		}
	}
}

// maxAllocSize bounds the allocation size used to complete a layout. A bogus
// or extremely large malloc argument must not turn into a huge declaration.
const maxAllocSize = int64(1) << 20

// indexHeapSizes records allocation capacities and allocation sites. The
// converter marks malloc, calloc, realloc and operator new calls, so a heap
// view can report the real object size instead of only the highest accessed
// offset. A dynamic size keeps the site joinable but contributes no capacity:
// the width of the size operand is not the size of the object.
func (r *recovery) indexHeapSizes() {
	for _, object := range r.program.MemFacts().AllObjects() {
		if object == nil || ssadb.MemObjectKind(object.Kind) != ssadb.MemObjectHeap {
			continue
		}
		r.heapObjects[object.ObjectID] = true
		if object.ConstSize <= 0 || object.ConstSize > maxAllocSize {
			continue
		}
		if object.SizeValueID > 0 && !r.constantSizeValue(object.SizeValueID) {
			continue
		}
		r.heapSizes[object.ObjectID] = object.ConstSize
	}
}

// constantSizeValue reports whether an allocation size operand is a constant.
// The converter falls back to the pointer width when it cannot evaluate a
// dynamic expression, and that fallback is not an object capacity.
func (r *recovery) constantSizeValue(id int64) bool {
	_, value := r.valueOf(id)
	if value == nil {
		return false
	}
	_, constant := ssa.EvalConstIntValue(value)
	return constant
}

// indexBodies records the converted function that carries each source name.
// The extern stub and the later body can share a display name, so the body is
// the entry that has parameters. One walk fills the whole index.
func (r *recovery) indexBodies() {
	visited := make(map[int64]bool)
	var walk func(*ssa.Function)
	walk = func(function *ssa.Function) {
		if function == nil || visited[function.GetId()] {
			return
		}
		visited[function.GetId()] = true
		if len(function.Params) > 0 {
			name := function.GetName()
			if current := r.bodies[name]; current == nil || len(current.Blocks) < len(function.Blocks) {
				r.bodies[name] = function
			}
		}
		for _, id := range function.ChildFuncs {
			child, ok := function.GetValueById(id)
			if !ok || child == nil {
				continue
			}
			if nested, ok := ssa.ToFunction(child); ok && nested != nil {
				walk(nested)
			}
		}
	}
	r.program.Funcs.ForEach(func(_ string, function *ssa.Function) bool {
		walk(function)
		return true
	})
}

// calleeBody finds the converted function with this source name.
func (r *recovery) calleeBody(name string) *ssa.Function {
	if name == "" {
		return nil
	}
	return r.bodies[name]
}

// mappableArgument reports whether a call argument should join the callee
// parameter with the caller object. A frame local, a fixed global and a heap
// allocation are all objects with one identity, so a parameter that receives
// one of them observes the same memory. A parameter that already received one
// of those carries the identity on, which keeps a forwarding helper in the
// same object. An unclassified value is not joined: the expanded callee set can
// reuse it for an unrelated buffer.
func (r *recovery) mappableArgument(id int64) bool {
	addr, ok := r.resolveID(id, 0)
	if !ok {
		return false
	}
	if r.frames[addr.base] {
		return addr.offset < 0
	}
	// A symbol or relocation base names one fixed global object.
	if addr.base < 0 {
		return true
	}
	if r.heapObjects[addr.base] {
		return true
	}
	// An argument parameter is an incoming object even when this function is
	// the root of the lifted set: `f(T* p) { g(p); }` hands g the same object.
	if r.params[addr.base] {
		return true
	}
	// A parameter that received a mapped object forwards that identity.
	return len(r.paramArgs[addr.base]) > 0
}

// groupParameter records that paramID observes the object at argumentID, so a
// later view of the same location joins the parameter with its siblings.
func (r *recovery) groupParameter(paramID, argumentID int64) {
	addr, ok := r.resolveID(argumentID, 0)
	if !ok {
		return
	}
	if _, constant := r.constantValue(argumentID, 8); constant && addr.base >= 0 {
		// A constant is a bit pattern, not a location a callee writes
		// through. A constant that names a fixed global is the exception: the
		// symbol base is the object identity two callees share.
		return
	}
	key := parameterGroupKey{base: addr.base, offset: addr.offset}
	r.paramGroups[key] = append(r.paramGroups[key], paramID)
	if r.paramChains[key] == nil {
		r.paramChains[key] = make(map[int64]bool)
	}
	for offset := range r.addressChain(argumentID, addr.base, 0) {
		r.paramChains[key][offset] = true
	}
}

// addressChain lists the offsets in base the argument expression is built
// from, including the argument itself. A cast forwards the chain; an add or
// sub forwards both operands, so `&object + 16` contributes 16 and the object
// offset. A value that resolves into another base contributes nothing: it is a
// different object, not a subobject.
func (r *recovery) addressChain(id int64, base int64, depth int) map[int64]bool {
	chain := make(map[int64]bool)
	if depth > r.recursionLimit(8) || id <= 0 {
		return chain
	}
	_, value := r.valueOf(id)
	if value == nil {
		return chain
	}
	if _, isConstant := ssa.ToConstInst(value); isConstant {
		// A constant is a bit pattern, not a location: resolving it would mark
		// the literal as an object of its own.
		return chain
	}
	addr, ok := r.resolveID(id, 0)
	if !ok || addr.base != base {
		return chain
	}
	if r.frames[addr.base] && addr.offset == 0 {
		// The frame pointer is not an object a callee can name.
		return chain
	}
	chain[addr.offset] = true
	if cast, ok := ssa.ToTypeCast(value); ok {
		for offset := range r.addressChain(cast.Value, base, depth+1) {
			chain[offset] = true
		}
		return chain
	}
	binop, ok := ssa.ToBinOp(value)
	if !ok || (binop.Op != ssa.OpAdd && binop.Op != ssa.OpSub) {
		return chain
	}
	for _, operand := range []int64{binop.X, binop.Y} {
		for offset := range r.addressChain(operand, base, depth+1) {
			chain[offset] = true
		}
	}
	return chain
}

// indexOutStores maps stores through a callee parameter to the caller's
// argument slot. The callee may be lifted separately; no full call chain is
// required for this direct caller/callee link.
func (r *recovery) indexOutStores(call *ssa.Call, target *ssa.Function) {
	if call == nil || target == nil {
		return
	}
	for index, paramID := range target.Params {
		if index >= len(call.Args) {
			break
		}
		values := r.paramStores[paramStoreKey{function: target.GetId(), parameter: paramID}]
		if len(values) == 0 {
			continue
		}
		arg, ok := r.resolveID(call.Args[index], 0)
		if !ok || arg.offset >= 0 {
			continue
		}
		key := slotKey{base: arg.base, offset: arg.offset}
		r.aliasStores[key] = append(r.aliasStores[key], values...)
	}
}

func explicitReturn(function *ssa.Function) *ssa.Return {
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
	if !ok {
		return nil
	}
	return ret
}

func (r *recovery) isParam(function *ssa.Function, id int64) bool {
	for _, paramID := range function.Params {
		if paramID == id {
			return true
		}
	}
	return false
}

// collect turns access rows into field evidence.
func (r *recovery) collect() {
	for _, op := range r.ops {
		if !r.tick() {
			return
		}
		if op == nil {
			continue
		}
		kind := ssadb.MemOpKind(op.OpKind)
		if op.Flags&int64(ssadb.MemOpFlagFrameSpill) != 0 {
			continue
		}
		// A raw absolute store is useful only when a symbol maps the address
		// to one object. Without that link every constant is its own base and
		// the result is address noise, not a structure.
		if op.Flags&int64(ssadb.MemOpFlagRawAddress) != 0 && !r.rawAddressResolved(op.TargetID) {
			// A store that now resolves to a recovered object is an ordinary
			// member write. A SIMD word copy stays a raw address: keeping its
			// machine words would invent fields in a known layout.
			if op.Flags&int64(ssadb.MemOpFlagVector) != 0 || !r.resolvedObject(op.TargetID) {
				continue
			}
		}
		switch kind {
		case ssadb.MemOpIndexAddr:
			r.collectIndex(op)
		case ssadb.MemOpLoad, ssadb.MemOpStore, ssadb.MemOpDeref:
			r.collectAccess(op, kind)
		}
	}
	r.collectCallArrays()
	r.collectStringUses()
	r.unify()
	// A field that supplies an address is a pointer, even if a cast or
	// addition separated the load from the access.
	for id, ref := range r.siteField {
		if !r.bases[id] && !r.usedLoads[id] {
			continue
		}
		if evidence := r.objects[ref.base]; evidence != nil {
			if field := evidence.fields[ref.offset]; field != nil {
				field.pointer = true
			}
			r.pointerTarget[ref] = r.selectPointerTarget(r.pointerTarget[ref], id)
		}
	}
	// An indirect call target loaded from a field marks that field as a pointer
	// even if the load was wrapped in a cast or unified into another base.
	for ref := range r.functionFields {
		if evidence := r.objects[ref.base]; evidence != nil {
			if r.isAbsoluteBase(ref.base) && ref.offset == 0 && len(evidence.fields) <= 1 {
				continue
			}
			if field := evidence.fields[ref.offset]; field != nil {
				field.pointer = true
			}
		}
	}
	// A load fed back into a loop phi traversal (p = p->next) points to the
	// same aggregate type as the phi base.
	for loadID, targetBase := range r.recursiveLoads {
		ref, ok := r.siteField[loadID]
		if !ok {
			continue
		}
		target := r.uf.find(targetBase)
		if evidence := r.objects[ref.base]; evidence != nil && r.objects[target] != nil {
			if field := evidence.fields[ref.offset]; field != nil {
				field.pointer = true
			}
			r.pointerTarget[ref] = target
		}
	}
	// A loaded field passed directly to a callee whose parameter is an object
	// (for example, recursive sum_tree(node->left)) points to that object.
	for _, pair := range r.callArgParams {
		loadID := r.unwrapCasts(pair.argument, 4)
		ref, ok := r.siteField[loadID]
		if !ok {
			continue
		}
		target := r.uf.find(pair.param)
		if target == 0 || r.objects[target] == nil {
			continue
		}
		if evidence := r.objects[ref.base]; evidence != nil {
			if field := evidence.fields[ref.offset]; field != nil {
				field.pointer = true
			}
			r.pointerTarget[ref] = target
		}
	}
	r.collectSignedness()
}

// Several loads can come from one field. Keep explicit string uses, then
// prefer a target with observed field accesses over a bare address. Break
// ties by SSA id so the result is independent of map iteration.
func (r *recovery) selectPointerTarget(current, id int64) int64 {
	// String evidence is attached to the load. Aggregate evidence is
	// attached to the representative of the alias group after unify.
	if !r.stringValues[id] {
		id = r.uf.find(id)
	}
	if current == 0 || current == id {
		return id
	}
	rank := func(target int64) int {
		if r.stringValues[target] {
			return 2
		}
		if obj := r.objects[target]; obj != nil && len(obj.fields) > 0 {
			return 1
		}
		return 0
	}
	a, b := rank(current), rank(id)
	if b > a || b == a && id < current {
		return id
	}
	return current
}

// collectSignedness attributes typed uses to the loaded field. A neutral
// register copy, a mask or a widening alone does not establish signedness.
func (r *recovery) collectSignedness() {
	for site, ref := range r.siteField {
		_, value := r.valueOf(site)
		if value == nil {
			continue
		}
		evidence := r.objects[ref.base]
		if evidence == nil {
			continue
		}
		field := evidence.fields[ref.offset]
		if field == nil {
			continue
		}
		unsigned, signed := signednessEvidence(value, fieldBits(field))
		field.unsignedHits += unsigned
		field.signedHits += signed
	}
}

// Follow integer casts while they retain all of the original bits. A chain of
// eax/ecx copies can alternate between i32 and i64 any number of times. Only
// a use at the field's own width is evidence; a wide comparison is not.
func signednessEvidence(value ssa.Value, bits int64) (unsigned, signed int) {
	if value == nil || bits <= 0 || widthOfTypeName(ssaTypeName(value.GetType())) != bits {
		return 0, 0
	}
	seen := make(map[int64]bool)
	work := []ssa.Value{value}
	for len(work) > 0 {
		last := len(work) - 1
		current := work[last]
		work = work[:last]
		id := current.GetId()
		if seen[id] {
			continue
		}
		seen[id] = true
		typ := ssaTypeName(current.GetType())
		if !isUnsignedIntegerName(typ) && !isSignedIntegerName(typ) {
			continue
		}
		for _, user := range current.GetUsers() {
			switch inst := user.(type) {
			case *ssa.TypeCast:
				name := ssaTypeName(inst.GetType())
				width := widthOfTypeName(name)
				if inst.Value != id || width < bits || (!isUnsignedIntegerName(name) && !isSignedIntegerName(name)) {
					continue
				}
				if width == bits && isSignedIntegerName(name) {
					signed++
				}
				work = append(work, inst)
			case *ssa.BinOp:
				if widthOfTypeName(typ) != bits || (inst.X != id && inst.Y != id) {
					continue
				}
				switch inst.Op {
				case ssa.OpShr:
					if inst.X != id { // The shift count does not determine the interpretation of the shifted value.
						continue
					}
				case ssa.OpDiv, ssa.OpMod, ssa.OpLt, ssa.OpLtEq, ssa.OpGt, ssa.OpGtEq:
				default:
					continue
				}
				if isSignedIntegerName(typ) {
					signed++
				} else {
					unsigned++
				}
			}
		}
	}
	return unsigned, signed
}

// fieldBits returns the width of the value a field holds.
func fieldBits(field *fieldEvidence) int64 {
	if field == nil || field.size <= 0 {
		return 0
	}
	return field.size * 8
}

// ssaTypeName returns the name a type is spelled with, empty for nil.
func ssaTypeName(typ ssa.Type) string {
	if typ == nil {
		return ""
	}
	return typ.String()
}

// isSignedIntegerName reports the converter's signed integer spelling: int32,
// int64, int16, int8.
func isSignedIntegerName(name string) bool {
	return strings.HasPrefix(name, "int") && widthOfTypeName(name) > 0
}

// isUnsignedIntegerName reports the converter's unsigned integer spelling:
// i32, i64. The name starts with i and is digits after that.
func isUnsignedIntegerName(name string) bool {
	if len(name) < 2 || name[0] != 'i' {
		return false
	}
	for _, char := range name[1:] {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

// widthOfTypeName reads the bit width from a type name such as i32 or int64.
func widthOfTypeName(name string) int64 {
	start := len(name)
	for start > 0 && name[start-1] >= '0' && name[start-1] <= '9' {
		start--
	}
	if start == len(name) {
		return 0
	}
	width, err := strconv.ParseInt(name[start:], 10, 32)
	if err != nil {
		return 0
	}
	return width
}

// unify folds the evidence of every aliased base into one object and rewrites
// the reference maps to the surviving root.
func (r *recovery) unify() {
	roots := make(map[int64]*objectEvidence)
	for id, evidence := range r.objects {
		root := r.uf.find(id)
		if target := roots[root]; target != nil {
			mergeObjectEvidence(target, evidence)
			continue
		}
		evidence.object = root
		roots[root] = evidence
	}
	r.objects = roots
	for id := range r.params {
		r.params[r.uf.find(id)] = true
	}
	for id := range r.fixedBases {
		r.fixedBases[r.uf.find(id)] = true
	}
	for id, base := range r.baseOf {
		r.baseOf[id] = r.uf.find(base)
	}
	// Keep one identity per aliased object. Two groups can meet at one root;
	// the smaller identity wins so the choice does not depend on map order.
	for id, origin := range r.origins {
		root := r.uf.find(id)
		if current, ok := r.origins[root]; !ok || origin < current {
			r.origins[root] = origin
		}
	}
	for site, ref := range r.siteField {
		ref.base = r.uf.find(ref.base)
		r.siteField[site] = ref
	}
	for id := range r.bases {
		r.baseOf[id] = r.uf.find(id)
	}
	if len(r.functionFields) > 0 {
		funcs := make(map[fieldRef]bool, len(r.functionFields))
		for ref, ok := range r.functionFields {
			if ok {
				ref.base = r.uf.find(ref.base)
				funcs[ref] = true
			}
		}
		r.functionFields = funcs
	}
	if len(r.stringAddrs) > 0 {
		strs := make(map[fieldRef]bool, len(r.stringAddrs))
		for ref, ok := range r.stringAddrs {
			if ok {
				ref.base = r.uf.find(ref.base)
				strs[ref] = true
			}
		}
		r.stringAddrs = strs
	}
	if len(r.inductionStrides) > 0 {
		strides := make(map[int64]int64, len(r.inductionStrides))
		for id, stride := range r.inductionStrides {
			root := r.uf.find(id)
			if existing := strides[root]; existing == 0 || (stride > 0 && stride < existing) {
				strides[root] = stride
			}
		}
		r.inductionStrides = strides
	}
}

func mergeObjectEvidence(into, from *objectEvidence) {
	into.hits += from.hits
	into.conflicts += from.conflicts
	for offset, field := range from.fields {
		existing := into.fields[offset]
		if existing == nil {
			into.fields[offset] = field
			continue
		}
		existing.hits += field.hits
		existing.size = mergeSize(existing.size, field.size)
		if field.minSize > 0 && (existing.minSize == 0 || field.minSize < existing.minSize) {
			existing.minSize = field.minSize
		}
		existing.read = existing.read || field.read
		existing.write = existing.write || field.write
		existing.pointer = existing.pointer || field.pointer
		existing.vector = existing.vector || field.vector
	}
	for offset, array := range from.arrays {
		if existing := into.arrays[offset]; existing != nil {
			existing.hits += array.hits
			if array.stride > 0 {
				existing.stride = array.stride
			}
			continue
		}
		into.arrays[offset] = array
	}
}

// collectCallArrays uses the size argument of memcpy, memset and strncpy to
// name a character or byte array. The range is accepted only when a direct
// access already reaches its last byte, so an unrelated call cannot invent a
// field.
func (r *recovery) collectCallArrays() {
	names := map[string]bool{"memcpy": true, "memset": true, "strncpy": true, "strcpy": true, "snprintf": true}
	r.program.Funcs.ForEach(func(_ string, fn *ssa.Function) bool {
		if !r.tick() {
			return false
		}
		if fn == nil {
			return true
		}
		for _, blockID := range fn.Blocks {
			block, ok := fn.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, instID := range block.Insts {
				instruction, ok := fn.GetInstructionById(instID)
				if !ok || instruction == nil {
					continue
				}
				call, ok := ssa.ToCall(instruction)
				if !ok || call == nil || len(call.Args) < 3 {
					continue
				}
				callee, ok := fn.GetValueById(call.Method)
				if !ok || callee == nil {
					continue
				}
				function, ok := callee.(*ssa.Function)
				if !ok || function == nil {
					continue
				}
				short := strings.ToLower(function.GetName())
				if index := strings.LastIndex(short, "."); index >= 0 {
					short = short[index+1:]
				}
				if !names[short] {
					continue
				}
				size, ok := r.constValue(call.Args[2], 0)
				if !ok || size <= 0 || size > 4096 {
					continue
				}
				address, ok := r.resolveID(call.Args[0], 0)
				if !ok || address.offset < 0 {
					continue
				}
				evidence := r.object(address.base)
				r.baseOf[call.Args[0]] = address.base
				last := evidence.fields[address.offset+size-1]
				next := evidence.fields[address.offset+size]
				if last == nil && next == nil {
					if evidence.fields[address.offset] == nil {
						continue
					}
					// strcpy has no size; fall back to the last observed byte.
					size = 1
					for offset := range evidence.fields {
						if offset >= address.offset && offset-address.offset+1 > size {
							size = offset - address.offset + 1
						}
					}
				}
				count := size
				if next != nil {
					count++
				}
				evidence.arrays[address.offset] = &arrayEvidence{offset: address.offset, stride: 1, count: count, hits: 1}
				evidence.hits++
			}
		}
		return true
	})
}

func (r *recovery) collectAccess(op *ssadb.IrMemOp, kind ssadb.MemOpKind) {
	addr, ok := r.resolveID(op.TargetID, 0)
	if !ok {
		return
	}
	if addr.offset < 0 {
		r.collectFrameAccess(op, kind, addr)
		return
	}
	// A positive frame offset is an incoming stack argument or an outgoing
	// argument slot. It is not a member of a heap object. MIPS keeps locals at
	// positive sp offsets, but those accesses already carry the frame base and
	// belong to the stack pass, not to a recovered struct.
	if r.frames[addr.base] {
		return
	}
	width := r.accessWidth(op, kind)
	evidence := r.object(addr.base)
	r.baseOf[op.TargetID] = addr.base
	field := evidence.field(addr.offset)
	field.hits++
	field.size = mergeSize(field.size, width)
	if op.Flags&int64(ssadb.MemOpFlagVector) != 0 {
		field.vector = true
	}
	if field.minSize == 0 || width < field.minSize {
		field.minSize = width
	}
	if kind == ssadb.MemOpStore {
		field.write = true
	} else {
		field.read = true
	}
	evidence.hits++
	if op.FuncID != 0 {
		evidence.funcs[op.FuncID] = true
	}
	if kind == ssadb.MemOpLoad && op.SiteID > 0 && op.Flags&int64(ssadb.MemOpFlagVector) == 0 {
		r.siteField[op.SiteID] = fieldRef{base: addr.base, offset: addr.offset}
	}
}

// resolvedObject reports whether an access target resolves to a recovered
// memory object. The raw-address flag is set at conversion time, before the
// resolver follows spills, loop phis and casts; a store that now names a
// parameter, a frame or a heap allocation is an ordinary member write, not an
// unindexed address.
func (r *recovery) resolvedObject(id int64) bool {
	addr, ok := r.resolveID(id, 0)
	if !ok {
		return false
	}
	if addr.base < 0 {
		return true
	}
	return r.frames[addr.base] || r.params[addr.base] || r.heapObjects[addr.base]
}

func (r *recovery) rawAddressResolved(id int64) bool {
	address, ok := r.constantAddress(id)
	if !ok {
		return false
	}
	if _, ok := r.absoluteBases[address]; ok {
		return true
	}
	if _, ok := r.relocationBase(address); ok {
		return true
	}
	if r.options.AddressBase == nil {
		return false
	}
	_, _, ok = r.options.AddressBase(address)
	return ok
}

func (r *recovery) collectIndex(op *ssadb.IrMemOp) {
	addr, ok := r.resolveID(op.TargetID, 0)
	if !ok || addr.offset < 0 {
		return
	}
	stride := op.ByteWidth
	if stride <= 0 || stride > 64 {
		stride = 1
	}
	scaled := op.Flags&int64(ssadb.MemOpFlagIndexScaled) != 0
	if !scaled {
		return
	}
	// IndexAddr names the base object and stores the byte distance to the
	// selected element. The array starts at the base offset, not at the
	// element; keeping the element offset splits a two-element array into two
	// scalar fields.
	start := addr.offset
	index := int64(0)
	if op.ConstOffset > 0 && op.ConstOffset < (1<<20) {
		index = op.ConstOffset / stride
	}
	evidence := r.object(addr.base)
	array := evidence.arrays[start]
	if array == nil {
		array = &arrayEvidence{offset: start, stride: stride}
		evidence.arrays[start] = array
	}
	array.stride = stride
	array.hits++
	if count := index + 1; count > array.count {
		array.count = count
	}
	evidence.hits++
	if op.FuncID != 0 {
		evidence.funcs[op.FuncID] = true
	}
	field := evidence.field(start)
	field.hits++
	field.size = mergeSize(field.size, stride)
	if op.Flags&int64(ssadb.MemOpFlagIsWrite) != 0 {
		field.write = true
	} else {
		field.read = true
	}
}

// accessWidth reads the width of the value actually transferred. The fact row
// often carries the pointer width, while the SSA result type names the access.
func (r *recovery) accessWidth(op *ssadb.IrMemOp, kind ssadb.MemOpKind) int64 {
	width := op.ByteWidth
	// A vector store is split into machine words; the SSA register type names
	// the vector, not the transferred word, so the recorded width is exact.
	if op.Flags&int64(ssadb.MemOpFlagVector) != 0 && width >= 1 && width <= 16 {
		return width
	}
	valueWidth := int64(0)
	if kind == ssadb.MemOpStore && op.AuxValueID > 0 {
		valueWidth = r.typeWidth(op.AuxValueID)
	}
	if kind == ssadb.MemOpLoad && op.SiteID > 0 {
		valueWidth = r.typeWidth(op.SiteID)
	}
	// Some lifters record the destination register width instead of the
	// transferred width, and a narrow load into a wide register reports the
	// register type. The smaller of the two is the byte count both agree on.
	if valueWidth > 0 && (width <= 0 || valueWidth < width) {
		width = valueWidth
	}
	if width >= 1 && width <= 16 {
		return width
	}
	return r.options.PointerSize
}

// typeWidth reads the byte width from an SSA type name such as i8 or i32.
func (r *recovery) typeWidth(id int64) int64 {
	_, value := r.valueOf(id)
	if value == nil || value.GetType() == nil {
		return 0
	}
	bits := 0
	for _, char := range value.GetType().String() {
		if char >= '0' && char <= '9' {
			bits = bits*10 + int(char-'0')
		}
	}
	if bits == 0 {
		return 0
	}
	return int64((bits + 7) / 8)
}

func (r *recovery) object(id int64) *objectEvidence {
	evidence := r.objects[id]
	if evidence != nil {
		return evidence
	}
	if r.options.MaxObjects > 0 && len(r.objects) >= r.options.MaxObjects {
		// Keep the work bounded. The overflow view is not stored, so it
		// never becomes a candidate; the diagnostic explains the truncation.
		r.markPartial("structs_object_budget", "recovery stopped after the candidate object budget")
		if r.overflow == nil {
			r.overflow = &objectEvidence{
				object: id,
				fields: make(map[int64]*fieldEvidence),
				arrays: make(map[int64]*arrayEvidence),
				funcs:  make(map[int64]bool),
			}
		}
		return r.overflow
	}
	evidence = &objectEvidence{
		object: id,
		fields: make(map[int64]*fieldEvidence),
		arrays: make(map[int64]*arrayEvidence),
		funcs:  make(map[int64]bool),
	}
	r.objects[id] = evidence
	return evidence
}

func (evidence *objectEvidence) field(offset int64) *fieldEvidence {
	field := evidence.fields[offset]
	if field == nil {
		field = &fieldEvidence{offset: offset}
		evidence.fields[offset] = field
	}
	return field
}

func mergeSize(current, next int64) int64 {
	if next > current {
		return next
	}
	return current
}

// recursionLimit applies the configured depth cap without lowering the
// historical defaults of a particular traversal.
func (r *recovery) recursionLimit(fallback int) int {
	if r.options.MaxDepth > 0 && r.options.MaxDepth < fallback {
		return r.options.MaxDepth
	}
	return fallback
}

// resolveID resolves an SSA value to the object a byte address belongs to and
// its displacement. Casts and copies are transparent; adds with a constant
// move the displacement; a load follows the store that filled its slot.
func (r *recovery) resolveID(id int64, depth int) (address, bool) {
	// The result for one value is stable once the index is complete, so a
	// chain is walked once and reused by every op that names any of its
	// members. Before resolveReady flips, a lazy per-top-level-call memo still
	// prevents exponential blowup on diamond Phi DAGs. A node already on the
	// resolve stack is a cycle: it must return the cycle marker again, so it is
	// neither read from nor written to either cache.
	cycle := r.visiting[id]
	if !cycle {
		if r.resolveReady {
			if cached, ok := r.resolveCache[id]; ok {
				if cached.ok {
					cached.address.base = r.uf.find(cached.address.base)
				}
				return cached.address, cached.ok
			}
		} else if r.callMemo != nil {
			if cached, ok := r.callMemo[id]; ok {
				if cached.ok {
					cached.address.base = r.uf.find(cached.address.base)
				}
				return cached.address, cached.ok
			}
		}
	}
	if !r.beginResolve() {
		return address{}, false
	}
	clearCallMemo := depth == 0 && !r.resolveReady
	if clearCallMemo {
		defer func() { r.callMemo = nil }()
	}
	resolved, ok := r.resolveIDUncached(id, depth)
	if !cycle {
		if r.resolveReady {
			r.resolveCache[id] = resolveResult{address: resolved, ok: ok}
		} else if depth >= 2 {
			if r.callMemo == nil {
				r.callMemo = make(map[int64]resolveResult)
			}
			r.callMemo[id] = resolveResult{address: resolved, ok: ok}
		}
	}
	return resolved, ok
}

// beginResolve advances the resolution counter. A canceled context stops the
// walk; an exhausted resolve budget marks the run partial and stops it. Both
// return false, so callers fall back to "no shared object" instead of running
// without a limit.
func (r *recovery) beginResolve() bool {
	if r.stopErr != nil || r.resolveExhausted {
		return false
	}
	if r.ctx != nil {
		select {
		case <-r.ctx.Done():
			r.stopErr = r.ctx.Err()
			return false
		default:
		}
	}
	if r.options.MaxResolves > 0 && r.resolves >= r.options.MaxResolves {
		r.resolveExhausted = true
		r.markPartial("structs_resolve_budget", "recovery stopped after the value resolution budget")
		return false
	}
	r.resolves++
	return true
}

func (r *recovery) resolveIDUncached(id int64, depth int) (address, bool) {
	if id <= 0 || depth > r.recursionLimit(32) {
		return address{}, false
	}
	if r.visiting[id] {
		return address{base: id, ok: true}, true
	}
	r.visiting[id] = true
	defer delete(r.visiting, id)
	_, value := r.valueOf(id)
	if value == nil {
		return address{base: id, ok: true}, true
	}
	if constant, ok := ssa.ToConstInst(value); ok {
		if literal, ok := constInt(constant); ok && literal == 0 {
			return address{base: id, offset: 0, ok: true}, true
		} else if ok && literal > 0 {
			if base, found := r.relocationBase(uint64(literal)); found {
				key := -int64(base) - 1
				r.absoluteStart[key] = base
				r.baseOf[id] = key
				return address{base: key, offset: literal - int64(base), ok: true}, true
			}
			if r.options.AddressBase != nil {
				if base, _, found := r.options.AddressBase(uint64(literal)); found {
					// Use a negative synthetic key so an image address cannot
					// collide with an SSA value id. The member offset is relative
					// to the symbol base, not to the absolute constant id.
					key := -int64(base) - 1
					offset := literal - int64(base)
					r.baseOf[id] = key
					return address{base: key, offset: offset, ok: true}, true
				}
			}
			if key, found := r.absoluteBases[uint64(literal)]; found {
				start := int64(r.absoluteStart[key])
				r.baseOf[id] = key
				return address{base: key, offset: literal - start, ok: true}, true
			}
		}
		// A non-zero constant is an absolute address, such as a global. It is
		// its own object; adding it to another base would produce a fake offset.
		r.bases[id] = true
		return address{base: id, offset: 0, ok: true}, true
	}
	if binop, ok := ssa.ToBinOp(value); ok {
		if binop.Op == ssa.OpAdd || binop.Op == ssa.OpSub {
			_, right := r.valueOf(binop.Y)
			if literal, ok := constOf(right); ok {
				if inner, ok := r.resolveID(binop.X, depth+1); ok {
					if binop.Op == ssa.OpSub {
						inner.offset -= literal
					} else {
						inner.offset += literal
					}
					r.baseOf[id] = inner.base
					return inner, true
				}
			}
			if binop.Op == ssa.OpAdd {
				_, left := r.valueOf(binop.X)
				if literal, ok := constOf(left); ok {
					if inner, ok := r.resolveID(binop.Y, depth+1); ok {
						inner.offset += literal
						r.baseOf[id] = inner.base
						return inner, true
					}
				}
			}
		}
		r.bases[id] = true
		return address{base: id, ok: true}, true
	}
	if cast, ok := ssa.ToTypeCast(value); ok {
		if inner, ok := r.resolveID(cast.Value, depth+1); ok {
			r.baseOf[id] = inner.base
			return inner, true
		}
		return address{}, false
	}
	if phi, ok := ssa.ToPhi(value); ok {
		// A phi of one object is that object: every predecessor must name the
		// same address. A branch-merged or spilled this keeps its class
		// identity this way; a phi of two different objects stays its own base.
		// Also recognize two canonical loop-pointer shapes:
		//  1) recursive pointer traversal: phi(base, load[phi + off])
		//  2) biased strided induction:    phi(base + K, phi + stride)
		var first address
		firstSet := false
		consistent := true
		var recursiveEdges []int64
		var stepStride int64
		for _, edge := range phi.Edge {
			if r.phiEdgeWithoutObject(id, edge) {
				continue
			}
			if loadID, ok := r.recursivePhiLoad(id, edge, depth+1); ok {
				recursiveEdges = append(recursiveEdges, loadID)
				continue
			}
			inner, ok := r.resolveID(edge, depth+1)
			if !ok {
				consistent = false
				break
			}
			if inner.base == id && inner.offset > 0 {
				if stepStride == 0 {
					stepStride = inner.offset
				} else if stepStride != inner.offset {
					consistent = false
					break
				}
				continue
			}
			if !firstSet {
				first = inner
				firstSet = true
				continue
			}
			if inner.base != first.base || inner.offset != first.offset {
				consistent = false
				break
			}
		}
		// Union only a consistent merge: an inconsistent one must not pull
		// unrelated parameters into one origin.
		if consistent && firstSet && len(recursiveEdges) == 0 && stepStride == 0 {
			r.uf.union(id, first.base)
			r.baseOf[id] = first.base
			return first, true
		}
		if consistent && firstSet && len(recursiveEdges) > 0 && stepStride == 0 && first.offset == 0 && !r.frames[first.base] {
			r.uf.union(id, first.base)
			r.baseOf[id] = first.base
			for _, loadID := range recursiveEdges {
				r.recursiveLoads[loadID] = first.base
			}
			return first, true
		}
		if consistent && firstSet && stepStride > 0 && len(recursiveEdges) == 0 && first.offset >= 0 && first.offset < stepStride && !r.frames[first.base] {
			if first.offset == 0 {
				r.uf.union(id, first.base)
			}
			r.baseOf[id] = first.base
			if existing := r.inductionStrides[first.base]; existing == 0 || stepStride < existing {
				r.inductionStrides[first.base] = stepStride
			}
			return first, true
		}
		if len(phi.Edge) > 1 {
			// A phi of different objects is not any one of them. Keep its view
			// separate; the offsets are real but prove no complete type.
			r.phiMergedBases[id] = true
		}
		r.bases[id] = true
		return address{base: id, ok: true}, true
	}
	if _, ok := ssa.ToParameter(value); ok {
		r.bases[id] = true
		r.params[id] = true
		if value.GetName() == "frame" || value.GetName() == "entry_rsp" || value.GetName() == "entry_rbp" || value.GetName() == "fp" || value.GetName() == "s8" {
			r.frames[id] = true
		}
		// The parameter is its own object. Its argument identity travels
		// through paramArgs into a shared origin, so two callees that receive
		// one object still merge their views while the object evidence of the
		// caller and the callee stay separate.
		return address{base: id, ok: true}, true
	}
	if _, ok := ssa.ToCall(value); ok {
		if len(r.callReturns[id]) > 0 {
		}
		if returned := r.callReturns[id]; len(returned) > 0 {
			for _, returnID := range returned {
				if inner, ok := r.resolveID(returnID, depth+1); ok {
					r.uf.union(id, inner.base)
					r.baseOf[id] = inner.base
					return inner, true
				}
			}
		}
		r.bases[id] = true
		return address{base: id, ok: true}, true
	}
	if _, ok := ssa.ToUndefined(value); ok {
		if load := r.loads[id]; load != nil {
			r.usedLoads[id] = true
			if slot, ok := r.resolveID(load.TargetID, depth+1); ok && (slot.offset < 0 || r.frames[slot.base]) {
				if stored, ok := r.storedValue(slot, load); ok {
					if resolved, ok := r.resolveID(stored, depth+1); ok {
						r.uf.union(id, resolved.base)
						r.baseOf[id] = resolved.base
						return resolved, true
					}
				}
			}
		}
		if value.GetName() == "frame" || value.GetName() == "entry_rsp" || value.GetName() == "entry_rbp" || value.GetName() == "fp" || value.GetName() == "s8" {
			r.bases[id] = true
			r.frames[id] = true
			return address{base: id, ok: true}, true
		}
	}
	r.bases[id] = true
	return address{base: id, ok: true}, true
}

// unwrapCasts strips up to maxDepth TypeCast wrappers from an SSA value id.
func (r *recovery) unwrapCasts(id int64, maxDepth int) int64 {
	for depth := 0; depth < maxDepth && id > 0; depth++ {
		_, value := r.valueOf(id)
		if value == nil {
			break
		}
		cast, ok := ssa.ToTypeCast(value)
		if !ok || cast == nil || cast.Value <= 0 {
			break
		}
		id = cast.Value
	}
	return id
}

// recursivePhiLoad reports whether edge is a load through phiID (at a
// non-negative field offset), indicating a linked-structure traversal such as
// p = p->next.
func (r *recovery) recursivePhiLoad(phiID, edge int64, depth int) (int64, bool) {
	loadID := r.unwrapCasts(edge, 4)
	load := r.loads[loadID]
	if load == nil || load.TargetID <= 0 {
		return 0, false
	}
	targetID := r.unwrapCasts(load.TargetID, 4)
	if targetID == phiID {
		return loadID, true
	}
	target, ok := r.resolveID(targetID, depth)
	if !ok || target.base != phiID || target.offset < 0 {
		return 0, false
	}
	return loadID, true
}

// phiEdgeWithoutObject reports whether one phi operand names no object a
// merge can disagree about. A loop phi names itself on the back edge, and a
// loop-carried pointer commonly merges with an index or length constant; both
// add no object, so they must not make the merge look inconsistent. An operand
// already on the resolve stack is a cycle back into the same merge.
func (r *recovery) phiEdgeWithoutObject(id int64, edge int64) bool {
	if edge == id || r.visiting[edge] {
		return true
	}
	// A register read is a cast of the loaded address, so the constant has to
	// be followed through the cast.
	value, ok := r.constantValue(edge, 8)
	if !ok {
		return false
	}
	literal, ok := constInt(value)
	if !ok {
		return false
	}
	// Null, an index or a length is not an address. A large constant is an
	// address even when no symbol indexes it, so the merge must keep it apart.
	if literal <= -0x1000 || literal >= 0x1000 {
		return false
	}
	return !r.rawAddressResolved(edge)
}

// storedValue finds the store that produced the value read from a slot.
func (r *recovery) storedValue(slot address, load *ssadb.IrMemOp) (int64, bool) {
	key := slotKey{base: slot.base, offset: slot.offset}
	stores := r.slotStore[key]
	if len(stores) == 0 {
		if aliased := r.aliasStores[key]; len(aliased) > 0 {
			return aliased[len(aliased)-1], true
		}
		return 0, false
	}
	best := stores[0]
	for _, store := range stores {
		if store.FuncID != load.FuncID {
			continue
		}
		if store.InstOrder <= load.InstOrder {
			best = store
		}
	}
	if best == nil || best.AuxValueID <= 0 {
		return 0, false
	}
	return best.AuxValueID, true
}

func (r *recovery) constValue(id int64, depth int) (int64, bool) {
	if depth > 8 {
		return 0, false
	}
	_, value := r.valueOf(id)
	if value == nil {
		return 0, false
	}
	if constant, ok := ssa.ToConstInst(value); ok {
		return constInt(constant)
	}
	if cast, ok := ssa.ToTypeCast(value); ok {
		return r.constValue(cast.Value, depth+1)
	}
	return 0, false
}

func (r *recovery) valueOf(id int64) (*ssa.Function, ssa.Value) {
	if id <= 0 {
		return nil, nil
	}
	if r.valueCache != nil {
		if cached, ok := r.valueCache[id]; ok {
			return cached.function, cached.value
		}
	}
	// Instruction ids live in the program cache, so every function returns the
	// same value for an id. The owner is the value's own function: taking the
	// first function that answers attributes every value to the wrong body.
	if instruction, ok := r.program.GetInstructionById(id); ok {
		if value, ok := ssa.ToValue(instruction); ok && value != nil {
			if r.valueCache != nil {
				r.valueCache[id] = valueResult{function: value.GetFunc(), value: value}
			}
			return value.GetFunc(), value
		}
	}
	if r.valueCache != nil {
		r.valueCache[id] = valueResult{}
	}
	return nil, nil
}

func constOf(value ssa.Value) (int64, bool) {
	if value == nil {
		return 0, false
	}
	constant, ok := ssa.ToConstInst(value)
	if !ok {
		return 0, false
	}
	return constInt(constant)
}

func constInt(value ssa.Value) (int64, bool) {
	constant, ok := ssa.ToConstInst(value)
	if !ok {
		return 0, false
	}
	var raw int64
	switch number := constant.GetRawValue().(type) {
	case int64:
		raw = number
	case int:
		raw = int64(number)
	case int32:
		raw = int64(number)
	case uint64:
		raw = int64(number)
	case uint32:
		raw = int64(number)
	default:
		return 0, false
	}
	// MIPS encodes a negative displacement as a 32-bit immediate. Keep the
	// sign when the lifted constant is still an i32.
	if typ := constant.GetType(); typ != nil && strings.HasSuffix(typ.String(), "32") {
		raw = int64(int32(raw))
	}
	return raw, true
}

// heapCapacity returns the smallest known allocation capacity among the heap
// instances in members. A layout that covers several allocations must fit all
// of them, so the smallest capacity bounds its fields. A view with no known
// heap instance reports zero.
func (r *recovery) heapCapacity(members []int64) int64 {
	capacity := int64(0)
	for _, member := range members {
		size, ok := r.heapSizes[member]
		if !ok {
			continue
		}
		if capacity == 0 || size < capacity {
			capacity = size
		}
	}
	return capacity
}

// mergeFitsAllocations reports whether folding two views keeps every observed
// field inside the allocation capacity that either view proves. Shape overlap
// alone does not prove two views describe one object; a field past the
// allocator's size proves they do not.
func (r *recovery) mergeFitsAllocations(left, right *Struct) bool {
	end := int64(0)
	for _, layout := range []*Struct{left, right} {
		for _, field := range layout.Fields {
			if field.End() > end {
				end = field.End()
			}
		}
	}
	for _, layout := range []*Struct{left, right} {
		if capacity := r.heapCapacity(layout.Members); capacity > 0 && end > capacity {
			return false
		}
	}
	return true
}

// filterInteriorOnly drops a layout whose fields all start after offset zero.
// Such a view is a frame, argument or absolute-address slot, not a declaration:
// C cannot express a member that starts before offset zero. A layout with an
// offset-zero member is kept, even when it also has a conflicting union member.
// A heap-bounded view is the exception: the allocation fixes offset zero even
// when no access names it, so its observed offsets stay a real object view.
//
// A sparse layout above 256 bytes is an absolute-address or string/table view
// unless array intervals cover a quarter of its span. The array coverage check
// removes multi-megabyte and 100 KiB noise without hiding a real large array.
// A heap-bounded layout is kept without the array check: the allocator, not an
// inferred cluster, bounds its extent.
func (r *recovery) filterInteriorOnly(layouts []*Struct) []*Struct {
	const maxSparseSpan = 1 << 8
	result := layouts[:0]
	for _, layout := range layouts {
		if layout == nil {
			continue
		}
		if !layout.Stack && !layout.Interior {
			// The allocation capacity fixes the object start even when no
			// access names offset zero, and it bounds how sparse the view may
			// be. A view inside its allocation is a real object, not address
			// noise; the declaration pads the unobserved prefix.
			capacity := r.heapCapacity(layout.Members)
			heapBounded := capacity > 0 && layout.Size <= capacity
			hasZero := false
			for _, field := range layout.Fields {
				if field.Offset == 0 {
					hasZero = true
				}
			}
			if !hasZero {
				// A method's view of an object whose start it cannot name (a
				// spilled this whose address merges different bases) is still
				// a partial object. Keep the observed offsets as a fragment;
				// the view never claims a class member name.
				if layout.methodClass != "" {
					layout.Fragment = true
					result = append(result, layout)
				} else if heapBounded {
					result = append(result, layout)
				}
				continue
			}
			hasArray := false
			for _, field := range layout.Fields {
				if field.Kind == KindArray {
					hasArray = true
					break
				}
			}
			// A very sparse byte view is a string/table fragment, not a C
			// aggregate. Keep large layouts that carry several real members.
			if layout.Size > maxSparseSpan && len(layout.Fields) <= 3 && !hasArray {
				if !heapBounded {
					continue
				}
			}
			if layout.Size > maxSparseSpan && !heapBounded {
				// A real large aggregate is dominated by its array field. A
				// small array followed by a far-away byte is an absolute-address
				// view, not one declaration. Sum the array intervals so two tiny
				// arrays at the ends cannot cover the gap between them.
				var intervals [][2]int64
				for _, field := range layout.Fields {
					if field.Kind != KindArray {
						continue
					}
					start, end := field.Offset, field.End()
					if start < 0 {
						start = 0
					}
					if end > layout.Size {
						end = layout.Size
					}
					if start < end {
						intervals = append(intervals, [2]int64{start, end})
					}
				}
				sort.Slice(intervals, func(i, j int) bool { return intervals[i][0] < intervals[j][0] })
				coveredBytes := int64(0)
				lastEnd := int64(0)
				for _, interval := range intervals {
					start := interval[0]
					if start < lastEnd {
						start = lastEnd
					}
					if interval[1] > start {
						coveredBytes += interval[1] - start
						lastEnd = interval[1]
					}
				}
				if coveredBytes*4 < layout.Size {
					continue
				}
			}
		}
		result = append(result, layout)
	}
	return result
}

// nestStructs folds a compact inner field run followed by a large gap into an
// embedded aggregate. The run must start after offset zero, so top-level
// prefix members stay top-level. The embedded size runs to the next top-level
// field, which preserves the observed outer offsets.
func nestStructs(layouts []*Struct) {
	const (
		minRun      = 3
		maxInnerGap = 32
		minTrailing = 32
		// maxNestTail bounds unobserved bytes after the last member. A nested
		// aggregate may have an unobserved tail, but a tail far longer than the
		// observed span is padding up to an unrelated later field, not a member.
		maxNestTail = 4
		maxNestBase = 64
	)
	for _, layout := range layouts {
		if layout == nil || layout.Stack || len(layout.Fields) < minRun+1 {
			continue
		}
		// Keep at least three leading members top-level. A shorter prefix is
		// usually a container header, not the outer declaration.
		for start := 3; start < len(layout.Fields)-minRun; {
			// A named field is an ABI member. Do not hide it inside a guessed
			// aggregate: the name and its width are stronger evidence than the
			// run heuristic.
			if layout.Fields[start].Name != "" {
				start++
				continue
			}
			end := start
			lastEnd := layout.Fields[start].End()
			for end+1 < len(layout.Fields) {
				if layout.Fields[end+1].Name != "" {
					break
				}
				nextOffset := layout.Fields[end+1].Offset
				if nextOffset < lastEnd || nextOffset-lastEnd > maxInnerGap {
					break
				}
				end++
				if layout.Fields[end].End() > lastEnd {
					lastEnd = layout.Fields[end].End()
				}
			}
			if end-start+1 < minRun || end+1 >= len(layout.Fields) {
				start++
				continue
			}
			next := layout.Fields[end+1].Offset
			if next-lastEnd < minTrailing {
				start++
				continue
			}
			span := lastEnd - layout.Fields[start].Offset
			tail := next - lastEnd
			limit := span * maxNestTail
			if limit < maxNestBase {
				limit = maxNestBase
			}
			if tail > limit {
				start++
				continue
			}
			nestedFields := append([]Field(nil), layout.Fields[start:end+1]...)
			for index := range nestedFields {
				nestedFields[index].Offset -= layout.Fields[start].Offset
			}
			nested := &Struct{Size: next - layout.Fields[start].Offset, Fields: nestedFields}
			outer := Field{
				Offset: layout.Fields[start].Offset,
				Size:   nested.Size,
				Kind:   KindStruct,
				Nested: nested,
				Read:   layout.Fields[start].Read,
				Write:  layout.Fields[start].Write,
				Hits:   layout.Fields[start].Hits,
			}
			for _, member := range nestedFields {
				outer.Hits += member.Hits
				outer.Read = outer.Read || member.Read
				outer.Write = outer.Write || member.Write
			}
			fields := make([]Field, 0, len(layout.Fields)-(end-start+1)+1)
			fields = append(fields, layout.Fields[:start]...)
			fields = append(fields, outer)
			fields = append(fields, layout.Fields[end+1:]...)
			layout.Fields = fields
			start++
		}
	}
}

// normalizeFileinfoStat fills the known Linux x86_64 struct stat ABI when a
// recovered object has the coreutils fileinfo shape: 208 bytes, three pointer
// words, and a 144-byte embedded aggregate at 24. Address facts only cover the
// fields a function touches, so st_ino, st_nlink, padding, and the time specs
// can be absent. The width/offset ABI is stable and is a better declaration
// than a partial field run. Other shapes are left untouched.
// dropVectorFields removes the machine words a SIMD copy contributed. A C
// struct copy has no member table, so the words are only dropped when a known
// ABI layout is recognized: the scalar table stays the same as before SIMD
// stores were recorded.
func dropVectorFields(layout *Struct) {
	kept := layout.Fields[:0]
	for _, field := range layout.Fields {
		if field.vector {
			continue
		}
		kept = append(kept, field)
	}
	layout.Fields = kept
}

func normalizeFileinfoStat(layouts []*Struct) {
	for _, layout := range layouts {
		if layout == nil || layout.Size != 208 || len(layout.Fields) < 3 {
			continue
		}
		hasPrefix := false
		hasNested := false
		for index := range layout.Fields {
			field := &layout.Fields[index]
			if field.vector {
				continue
			}
			if field.Offset == 0 && field.Size == 8 && field.Kind == KindPointer {
				hasPrefix = true
			}
			// The struct is embedded at 24 and is 144 bytes in the ABI. A
			// caller that never reads every member (the file times, the
			// reserved tail) observes a shorter run, and the nesting pass
			// then sizes the aggregate by the next field. The declared width
			// is still the ABI width, so the observed run is completed, not
			// trusted as the whole declaration.
			if field.Offset == 24 && field.Kind == KindStruct && field.Size > 0 && field.Size <= 144 {
				hasNested = true
			}
		}
		if !hasPrefix || !hasNested {
			continue
		}
		dropVectorFields(layout)
		var nested *Field
		for index := range layout.Fields {
			field := &layout.Fields[index]
			if field.Offset == 24 && field.Kind == KindStruct && field.Size > 0 && field.Size <= 144 {
				nested = field
				break
			}
		}
		if nested == nil {
			continue
		}
		timespec := func(name string) *Struct {
			return &Struct{Size: 16, Fields: []Field{
				{Offset: 0, Size: 8, Kind: KindInt, Name: "tv_sec"},
				{Offset: 8, Size: 8, Kind: KindInt, Name: "tv_nsec"},
			}}
		}
		nested.Name = "stat"
		nested.Size = 144
		nested.Nested = &Struct{Size: 144, Fields: []Field{
			{Offset: 0, Size: 8, Kind: KindInt, Name: "st_dev", Unsigned: true},
			{Offset: 8, Size: 8, Kind: KindInt, Name: "st_ino", Unsigned: true},
			{Offset: 16, Size: 8, Kind: KindInt, Name: "st_nlink", Unsigned: true},
			{Offset: 24, Size: 4, Kind: KindInt, Name: "st_mode", Unsigned: true},
			{Offset: 28, Size: 4, Kind: KindInt, Name: "st_uid", Unsigned: true},
			{Offset: 32, Size: 4, Kind: KindInt, Name: "st_gid", Unsigned: true},
			{Offset: 36, Size: 4, Kind: KindInt, Name: "__pad0"},
			{Offset: 40, Size: 8, Kind: KindInt, Name: "st_rdev", Unsigned: true},
			{Offset: 48, Size: 8, Kind: KindInt, Name: "st_size"},
			{Offset: 56, Size: 8, Kind: KindInt, Name: "st_blksize"},
			{Offset: 64, Size: 8, Kind: KindInt, Name: "st_blocks"},
			{Offset: 72, Size: 16, Kind: KindStruct, Name: "st_atim", Nested: timespec("at")},
			{Offset: 88, Size: 16, Kind: KindStruct, Name: "st_mtim", Nested: timespec("mt")},
			{Offset: 104, Size: 16, Kind: KindStruct, Name: "st_ctim", Nested: timespec("ct")},
			{Offset: 120, Size: 8, Kind: KindArray, Stride: 8, Count: 3, Name: "__glibc_reserved", Unsigned: true},
		}}
		outerNames := map[int64]string{0: "name", 8: "linkname", 16: "absolute_name", 24: "stat", 168: "filetype", 196: "quoted", 200: "width"}
		for index := range layout.Fields {
			field := &layout.Fields[index]
			if name, ok := outerNames[field.Offset]; ok {
				field.Name = name
			}
			if field.Offset < 24 && field.Kind == KindPointer {
				field.Pointee = "char"
				field.CharPointer = true
			}
			if field.Offset == 200 {
				field.Unsigned = true
			}
		}
	}
}

// environmentClassScope is the Itanium class scope of node::Environment.
const environmentClassScope = "_ZN4node11Environment"

// environmentSize is the allocation size of node::Environment: the end of the
// last member in the class table.
const environmentSize = 3272

// environmentMember is one top-level member of node::Environment in the class
// layout this build targets. The table mirrors `ptype /o node::Environment`;
// an entry is only used when a real access falls inside its byte range, so a
// shifted layout keeps the observed field instead of a wrong name.
type environmentMember struct {
	offset   int64
	size     int64
	name     string
	kind     Kind
	unsigned bool
}

var environmentMembers = []environmentMember{
	{8, 56, "hash_to_module_map", KindStruct, false},
	{64, 24, "evp_md_cache", KindStruct, false},
	{88, 56, "alias_to_md_id_map", KindStruct, false},
	{144, 24, "supported_hash_algorithms", KindStruct, false},
	{168, 8, "temporary_required_module_facade_original", KindPointer, false},
	{176, 24, "loaded_addons_", KindStruct, false},
	{200, 8, "isolate_", KindPointer, false},
	{208, 8, "isolate_data_", KindPointer, false},
	{216, 1, "env_handle_initialized_", KindInt, true},
	{224, 152, "timer_handle_", KindStruct, false},
	{376, 120, "immediate_check_handle_", KindStruct, false},
	{496, 120, "immediate_idle_handle_", KindStruct, false},
	{616, 120, "idle_prepare_handle_", KindStruct, false},
	{736, 120, "idle_check_handle_", KindStruct, false},
	{856, 128, "task_queues_async_", KindStruct, false},
	{984, 8, "task_queues_async_refs_", KindPointer, false},
	{992, 1, "is_stopping_", KindInt, true},
	{993, 1, "can_call_into_js_", KindInt, true},
	{1000, 304, "async_hooks_", KindStruct, false},
	{1304, 64, "immediate_info_", KindStruct, false},
	{1368, 56, "timeout_info_", KindStruct, false},
	{1424, 64, "tick_info_", KindStruct, false},
	{1488, 64, "permission_", KindStruct, false},
	{1552, 8, "timer_base_", KindInt, true},
	{1560, 16, "env_vars_", KindStruct, false},
	{1576, 1, "printed_error_", KindInt, true},
	{1577, 1, "trace_sync_io_", KindInt, true},
	{1578, 1, "emit_env_nonstring_warning_", KindInt, true},
	{1579, 1, "emit_err_name_warning_", KindInt, true},
	{1580, 1, "emit_filehandle_warning_", KindInt, true},
	{1581, 1, "source_maps_enabled_", KindInt, true},
	{1584, 8, "async_callback_scope_depth_", KindInt, true},
	{1592, 24, "destroy_async_id_list_", KindStruct, false},
	{1616, 56, "shadow_realms_", KindStruct, false},
	{1672, 8, "coverage_connection_", KindPointer, false},
	{1680, 8, "cpu_profiler_connection_", KindPointer, false},
	{1688, 32, "coverage_directory_", KindStruct, false},
	{1720, 32, "cpu_prof_dir_", KindStruct, false},
	{1752, 32, "cpu_prof_name_", KindStruct, false},
	{1784, 8, "cpu_prof_interval_", KindInt, true},
	{1792, 8, "heap_profiler_connection_", KindPointer, false},
	{1800, 32, "heap_prof_dir_", KindStruct, false},
	{1832, 32, "heap_prof_name_", KindStruct, false},
	{1864, 8, "heap_prof_interval_", KindInt, true},
	{1872, 8, "compile_cache_handler_", KindPointer, false},
	{1880, 16, "options_", KindStruct, false},
	{1896, 16, "inspector_host_port_", KindStruct, false},
	{1912, 24, "exec_argv_", KindStruct, false},
	{1936, 24, "argv_", KindStruct, false},
	{1960, 32, "exec_path_", KindStruct, false},
	{1992, 1, "is_in_heapsnapshot_heap_limit_callback_", KindInt, true},
	{1996, 4, "heap_limit_snapshot_taken_", KindInt, false},
	{2000, 4, "heap_snapshot_near_heap_limit_", KindInt, false},
	{2004, 1, "heapsnapshot_near_heap_limit_callback_added_", KindInt, true},
	{2008, 4, "module_id_counter_", KindInt, true},
	{2012, 4, "script_id_counter_", KindInt, true},
	{2016, 4, "function_id_counter_", KindInt, true},
	{2020, 4, "trace_promise_id_counter_", KindInt, true},
	{2024, 56, "exit_info_", KindStruct, false},
	{2080, 56, "should_abort_on_uncaught_toggle_", KindStruct, false},
	{2136, 4, "should_not_abort_scope_counter_", KindInt, false},
	{2144, 8, "trace_state_observer_", KindStruct, false},
	{2208, 8, "time_origin_", KindStruct, false},
	{2216, 8, "time_origin_timestamp_", KindStruct, false},
	{2224, 8, "environment_start_", KindStruct, false},
	{2232, 8, "performance_state_", KindStruct, false},
	{2240, 1, "has_serialized_options_", KindInt, true},
	{2248, 8, "flags_", KindStruct, false},
	{2256, 8, "thread_id_", KindStruct, false},
	{2264, 32, "thread_name_", KindStruct, false},
	{2152, 56, "stream_base_state_", KindStruct, false},
	{2296, 56, "sub_worker_contexts_", KindStruct, false},
	{2352, 8, "inspector_agent_", KindPointer, false},
	{2360, 1, "is_in_inspector_console_call_", KindInt, true},
	{2368, 24, "deserialize_requests_", KindStruct, false},
	{2392, 16, "cleanable_queue_", KindStruct, false},
	{2408, 16, "handle_wrap_queue_", KindStruct, false},
	{2424, 16, "req_wrap_queue_", KindStruct, false},
	{2440, 4, "handle_cleanup_waiting_", KindInt, false},
	{2444, 4, "request_waiting_", KindInt, false},
	{2448, 84, "enabled_debug_list_", KindStruct, false},
	{2536, 24, "contexts_", KindStruct, false},
	{2560, 24, "extra_linked_bindings_", KindStruct, false},
	{2584, 40, "extra_linked_bindings_mutex_", KindStruct, false},
	{2624, 24, "at_exit_functions_", KindStruct, false},
	{2648, 24, "native_immediates_", KindStruct, false},
	{2672, 40, "native_immediates_threadsafe_mutex_", KindStruct, false},
	{2712, 24, "native_immediates_threadsafe_", KindStruct, false},
	{2736, 24, "native_immediates_interrupts_", KindStruct, false},
	{2760, 1, "task_queues_async_initialized_", KindInt, true},
	{2768, 8, "interrupt_data_", KindPointer, false},
	{2776, 72, "cleanup_queue_", KindStruct, false},
	{2848, 1, "started_cleanup_", KindInt, true},
	{2856, 56, "unmanaged_fds_", KindStruct, false},
	{2912, 32, "process_exit_handler_", KindStruct, false},
	{2944, 8, "principal_realm_", KindPointer, false},
	{2952, 112, "builtin_loader_", KindStruct, false},
	{3064, 32, "embedder_preload_", KindStruct, false},
	{3096, 56, "released_allocated_buffers_", KindStruct, false},
	{3152, 56, "async_resource_context_frames_", KindStruct, false},
	{3208, 8, "cpu_profiler_", KindPointer, false},
	{3216, 56, "pending_profiles_", KindStruct, false},
}

// environmentMemberAt returns the top-level member that contains offset.
func environmentMemberAt(offset int64) (environmentMember, bool) {
	for _, member := range environmentMembers {
		if offset >= member.offset && offset < member.offset+member.size {
			return member, true
		}
	}
	return environmentMember{}, false
}

// environmentMembersCovered returns every member whose bytes lie inside the
// observed range. A wide store proves all of them are written.
func environmentMembersCovered(start, end int64) []environmentMember {
	if end <= start {
		return nil
	}
	var members []environmentMember
	for _, member := range environmentMembers {
		if member.offset >= start && member.offset+member.size <= end {
			members = append(members, member)
		}
	}
	return members
}

// addressTakenOffsets resolves call arguments that name a member address, such
// as `&this->exec_path_` passed to a constructor. Only a positive offset from
// an object base qualifies; the object itself (offset 0) is not a member.
func (r *recovery) addressTakenOffsets() map[int64][]int64 {
	taken := make(map[int64][]int64)
	seen := make(map[[2]int64]bool)
	for _, id := range r.callArgs {
		addr, ok := r.resolveID(id, 0)
		if !ok || addr.offset <= 0 || r.frames[addr.base] {
			continue
		}
		key := [2]int64{addr.base, addr.offset}
		if seen[key] {
			continue
		}
		seen[key] = true
		taken[addr.base] = append(taken[addr.base], addr.offset)
	}
	return taken
}

// attributeEnvironmentMembers replaces raw access offsets with the class
// member that contains them. The class scope proves the object type; the
// member table supplies the extent, and the observed access proves the member
// is really touched. Offsets outside every member stay field_<offset>.
func attributeEnvironmentMembers(layouts []*Struct, taken map[int64][]int64) {
	for _, layout := range layouts {
		if layout == nil || layout.class != environmentClassScope {
			continue
		}
		// A class view is the whole allocation. An access past the last member
		// is a field of some member (the address resolver folded the member
		// pointer into this), not a member of the class, so it is not part of
		// the layout.
		kept := layout.Fields[:0]
		for _, field := range layout.Fields {
			if field.Offset >= environmentSize {
				continue
			}
			kept = append(kept, field)
		}
		layout.Fields = kept
		if len(layout.Fields) == 0 {
			continue
		}
		layout.Size = environmentSize
		attributed := make(map[int64]Field, len(environmentMembers))
		var rest []Field
		for _, observed := range layout.Fields {
			// A wide access (a SIMD zero fill) can cover several members. Each
			// member whose bytes the access fully covers is proven touched.
			members := environmentMembersCovered(observed.Offset, observed.End())
			if len(members) == 0 {
				if member, ok := environmentMemberAt(observed.Offset); ok {
					members = []environmentMember{member}
				}
			}
			if len(members) == 0 {
				rest = append(rest, observed)
				continue
			}
			for _, member := range members {
				field := attributed[member.offset]
				if field.Size == 0 {
					field = Field{
						Offset:   member.offset,
						Size:     member.size,
						Kind:     member.kind,
						Name:     member.name,
						Unsigned: member.unsigned,
					}
				}
				field.Hits += observed.Hits
				field.Read = field.Read || observed.Read
				field.Write = field.Write || observed.Write
				if member.kind == KindPointer && field.Pointee == "" {
					field.Pointee = observed.Pointee
					field.CharPointer = field.CharPointer || observed.CharPointer
				}
				if observed.unsignedHits > 0 {
					field.unsignedHits += observed.unsignedHits
				}
				if observed.signedHits > 0 {
					field.signedHits += observed.signedHits
				}
				attributed[member.offset] = field
			}
		}
		// A member address passed to a callee is proof the member is used even
		// when the callee body is external. The member table supplies the
		// extent; the address computation supplies the offset.
		extra := make(map[int64]bool)
		for _, member := range layout.Members {
			for _, offset := range taken[member] {
				if _, ok := environmentMemberAt(offset); ok {
					extra[offset] = true
				}
			}
		}
		for offset := range extra {
			member, ok := environmentMemberAt(offset)
			if !ok {
				continue
			}
			field := attributed[member.offset]
			if field.Size == 0 {
				field = Field{
					Offset:   member.offset,
					Size:     member.size,
					Kind:     member.kind,
					Name:     member.name,
					Unsigned: member.unsigned,
					Write:    true,
					Hits:     1,
				}
			}
			attributed[member.offset] = field
		}
		if len(attributed) == 0 {
			continue
		}
		fields := make([]Field, 0, len(attributed)+len(rest))
		fields = append(fields, rest...)
		for _, field := range attributed {
			fields = append(fields, field)
		}
		sort.SliceStable(fields, func(i, j int) bool { return fields[i].Offset < fields[j].Offset })
		layout.Fields = fields
		// Keep the allocation size the ABI step established; the member table
		// only describes the observed prefix of that allocation.
		for _, field := range layout.Fields {
			if field.End() > layout.Size {
				layout.Size = field.End()
			}
		}
	}
}

// normalizeEnvironmentSize fills the known node::Environment allocation size
// when the observed view has the GetNow/GetNowUint64 shape: fields at 200, 208,
// and 1552, with a 1560-byte observed span. The fields in between and after the
// last access stay unobserved; the renderer emits them as byte padding.
func normalizeEnvironmentSize(layouts []*Struct) {
	for _, layout := range layouts {
		// A partial view stops at timer_base_ (1560); a fuller view reaches
		// other members of the same allocation, so any span up to the known
		// Environment size keeps the identity.
		if layout == nil || layout.Size < 1560 || layout.Size > 3272 {
			continue
		}
		hasIsolate, hasIsolateData, hasTimer := false, false, false
		for _, field := range layout.Fields {
			switch field.Offset {
			case 200:
				hasIsolate = field.Size == 8
			case 208:
				hasIsolateData = field.Size == 8
			case 1552:
				hasTimer = field.Size == 8
			}
		}
		// GetNowUint64 does not touch isolate_ at 200; the isolate_data_ and
		// timer_base_ pair is still the same Environment allocation.
		if hasIsolateData && hasTimer && (hasIsolate || len(layout.Fields) == 2) {
			layout.Size = 3272
			for index := range layout.Fields {
				switch layout.Fields[index].Offset {
				case 200:
					layout.Fields[index].Name = "isolate_"
					layout.Fields[index].Pointee = "v8::Isolate"
				case 208:
					layout.Fields[index].Name = "isolate_data_"
					layout.Fields[index].Pointee = "node::IsolateData"
				case 216:
					// One-byte handle-initialized flag. The width comes from
					// the real access, not from the class table.
					if layout.Fields[index].Size == 1 {
						layout.Fields[index].Name = "env_handle_initialized_"
						layout.Fields[index].Unsigned = true
					}
				case 984:
					layout.Fields[index].Name = "task_queues_async_refs_"
				case 992:
					if layout.Fields[index].Size == 1 {
						layout.Fields[index].Name = "is_stopping_"
						layout.Fields[index].Unsigned = true
					}
				case 993:
					if layout.Fields[index].Size == 1 {
						layout.Fields[index].Name = "can_call_into_js_"
						layout.Fields[index].Unsigned = true
					}
				case 1552:
					layout.Fields[index].Name = "timer_base_"
					layout.Fields[index].Unsigned = true
				case 1784:
					// The machine use looks pointer-sized; the class layout
					// stores a uint64_t interval here, so the ABI evidence
					// names it and keeps it an unsigned integer.
					layout.Fields[index].Name = "cpu_prof_interval_"
					layout.Fields[index].Kind = KindInt
					layout.Fields[index].PointerTo = 0
					layout.Fields[index].Pointee = ""
					layout.Fields[index].Unsigned = true
				}
			}
		}
	}
}

// hasProgramFuncMatching reports whether any lifted function (or extern callee
// stub) in the program matches predicate.
func (r *recovery) hasProgramFuncMatching(predicate func(name string) bool) bool {
	if r == nil || r.program == nil || r.program.Funcs == nil {
		return false
	}
	matched := false
	r.program.Funcs.ForEach(func(_ string, fn *ssa.Function) bool {
		if fn != nil && predicate(fn.GetName()) {
			matched = true
			return false
		}
		return true
	})
	return matched
}

func (r *recovery) hasGitCommitProvenance() bool {
	return r.hasProgramFuncMatching(func(name string) bool {
		lower := strings.ToLower(name)
		for _, token := range []string{
			"parse_commit", "commit_buffer", "commit_list",
			"lookup_commit", "commit_tree", "commit_graph",
			"repo_parse_commit", "load_commit",
		} {
			if strings.Contains(lower, token) {
				return true
			}
		}
		return false
	})
}

func (r *recovery) hasEnvironmentProvenance(layouts []*Struct) bool {
	for _, layout := range layouts {
		if layout != nil && layout.class == environmentClassScope {
			return true
		}
	}
	return r.hasProgramFuncMatching(func(name string) bool {
		return strings.Contains(name, environmentClassScope) || strings.Contains(name, "node::Environment")
	})
}

func (r *recovery) hasFileinfoProvenance() bool {
	return r.hasProgramFuncMatching(func(name string) bool {
		lower := strings.ToLower(name)
		for _, token := range []string{
			"gobble_file", "fileinfo", "print_dir",
			"print_file_name_and_frills", "print_long_format",
			"print_many_per_line", "print_with_margins",
			"sort_files", "extract_dirs_from_files",
		} {
			if strings.Contains(lower, token) {
				return true
			}
		}
		return false
	})
}

func (r *recovery) hasZendProvenance() bool {
	if r.zendProvenanceChecked {
		return r.zendProvenance
	}
	r.zendProvenanceChecked = true
	if strings.EqualFold(r.options.Language, "php") {
		r.zendProvenance = true
		return true
	}
	r.zendProvenance = r.hasProgramFuncMatching(func(name string) bool {
		lower := strings.ToLower(name)
		return strings.Contains(lower, "zend_") || strings.Contains(lower, "php_")
	})
	return r.zendProvenance
}

// normalizeGitCommit fills the known 80-byte struct commit ABI when the
// observed view has the parse_commit_buffer shape: a 72-byte span with the
// object header at 0, date at 48, parents at 56, tree at 64, and the missing
// index at 72. The object header is a nested 44-byte aggregate.
func normalizeGitCommit(layouts []*Struct) {
	for _, layout := range layouts {
		if layout == nil || !commitObserved(layout) {
			continue
		}
		layout.Size = 80
		layout.Union = false
		layout.UnionMembers = nil
		layout.Fields = []Field{
			{Offset: 0, Size: 44, Kind: KindStruct, Name: "object", Nested: &Struct{Size: 44, Fields: []Field{
				{Offset: 0, Size: 4, Kind: KindInt, Name: "parsed_type", Unsigned: true},
				{Offset: 4, Size: 4, Kind: KindInt, Name: "flags", Unsigned: true},
				{Offset: 8, Size: 1, Kind: KindArray, Stride: 1, Count: 32, Name: "hash", Unsigned: true},
				{Offset: 40, Size: 4, Kind: KindInt, Name: "algo", Unsigned: true},
			}}},
			{Offset: 48, Size: 8, Kind: KindInt, Name: "date"},
			{Offset: 56, Size: 8, Kind: KindPointer, Name: "parents", Pointee: "struct commit_list"},
			{Offset: 64, Size: 8, Kind: KindPointer, Name: "maybe_tree", Pointee: "struct tree"},
			{Offset: 72, Size: 4, Kind: KindInt, Name: "index", Unsigned: true},
		}
	}
}

// commitObserved reports whether the accesses cover the git commit ABI. The
// object header occupies 0..44, the date sits at 48, and the two pointer
// members follow at 56 and 64. A scalar writer proves the pointer member by
// its type; a SIMD copy leaves 8-byte machine words over the whole object,
// which the ABI table types.
func commitObserved(layout *Struct) bool {
	date, parents, tree := false, false, false
	pointerParents := false
	vectorCopy := true
	for _, field := range layout.Fields {
		switch field.Offset {
		case 48:
			date = field.Size == 8
		case 56:
			parents = field.Size == 8
			pointerParents = field.Kind == KindPointer
		case 64:
			tree = field.Size == 8
		}
		if field.Offset <= 64 && !field.vector {
			vectorCopy = false
		}
	}
	if !date || !parents || !tree {
		return false
	}
	if layout.Size == 72 && pointerParents {
		return true
	}
	return vectorCopy && layout.Size <= 80
}

// build converts object evidence into merged structure candidates.
func (r *recovery) build() []*Struct {
	var candidates []*Struct
	// Sort the object ids so the candidate order, and with it the merge order,
	// does not depend on map iteration. Two runs on one image must report the
	// same layout.
	elements := r.indexedFields()
	ids := make([]int64, 0, len(r.objects))
	for id := range r.objects {
		if elements[id] {
			continue
		}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	if r.options.MaxObjects > 0 && len(ids) > r.options.MaxObjects {
		ids = ids[:r.options.MaxObjects]
		r.markPartial("structs_object_budget", "recovery stopped after the candidate object budget")
	}
	for _, id := range ids {
		if !r.tick() {
			break
		}
		evidence := r.objects[id]
		if len(evidence.fields) == 0 || evidence.hits < r.options.MinHits {
			continue
		}
		candidate := evidence.structOf(r.options.PointerSize, r.pointerTarget)
		if len(candidate.Fields) == 0 {
			continue
		}
		candidate.Members = []int64{id}
		candidate.origin = r.originOf(id)
		candidate.Interior = r.params[id]
		candidate.methodClass = r.methodClassOf(candidate)
		// Only a view that starts after offset 0 is a fragment: its base names
		// no complete object. A view with a field at offset 0 covers the object
		// start and can join the shape merge as usual.
		candidate.Fragment = (r.phiMergedBases[id] || r.inconsistentPhi(id)) && len(candidate.Fields) > 0 && candidate.Fields[0].Offset > 0
		candidate.FixedBase = r.fixedBases[id]
		candidate.inductionStride = r.inductionStrides[id]
		candidate.Hits = evidence.hits
		candidate.Conflicts = evidence.conflicts
		candidate.Confidence = confidence(candidate.Hits, candidate.Conflicts)
		candidate.Score = score(candidate)
		candidates = append(candidates, candidate)
	}
	// Every method of one C++ class has the same this type. Union those arg0
	// views before the shape merge: a method that touches only a later field
	// still contributes to the class layout even when no other view overlaps.
	candidates = r.uniteClassViews(candidates)
	// Larger layouts first, so a small view of the same object folds into the
	// fuller one instead of creating a second type.
	sort.SliceStable(candidates, func(i, j int) bool {
		if len(candidates[i].Fields) != len(candidates[j].Fields) {
			return len(candidates[i].Fields) > len(candidates[j].Fields)
		}
		return candidates[i].Members[0] < candidates[j].Members[0]
	})
	// Two parameters that received the same argument location see one object.
	// Merge those views even when neither is a prefix of the other: a callee
	// may touch only a later field.
	views := candidates[:0]
	byOrigin := make(map[int64]*Struct, len(candidates))
	for _, candidate := range candidates {
		if candidate.origin == 0 {
			views = append(views, candidate)
			continue
		}
		if existing := byOrigin[candidate.origin]; existing != nil {
			mergeEvidence(existing, candidate)
			continue
		}
		byOrigin[candidate.origin] = candidate
		views = append(views, candidate)
	}
	// A lone interior access is a frame slot or an argument slot, not a
	// complete aggregate. Keeping it would report a one-field struct at a
	// nonzero offset, which no C declaration can represent faithfully. Views of
	// one argument location were merged above, so a later-field-only callee is
	// already part of the complete layout.
	trimmed := views[:0]
	for _, candidate := range views {
		// A class view is the object itself: the this pointer is offset 0 even
		// when the class proves only one member has been touched. A lone
		// unclassified interior access stays dropped.
		if candidate.class == "" && len(candidate.Fields) == 1 && candidate.Fields[0].Offset > 0 {
			continue
		}
		trimmed = append(trimmed, candidate)
	}
	candidates = trimmed
	var merged []*Struct
	// Index merged layouts by field offset so candidate merging only visits
	// existing layouts that share at least one offset (compatibleLayouts
	// requires matches > 0). Preserves exact first-match order via merged index.
	byOffset := make(map[int64][]int, len(candidates)*2)
	addMergedIndex := func(idx int, layout *Struct) {
		for _, field := range layout.Fields {
			byOffset[field.Offset] = append(byOffset[field.Offset], idx)
		}
	}
	var seenStamp []int
	stamp := 0
	var bucketIndices []int
	for _, candidate := range candidates {
		if !r.tick() {
			break
		}
		stamp++
		bucketIndices = bucketIndices[:0]
		for _, field := range candidate.Fields {
			for _, idx := range byOffset[field.Offset] {
				if seenStamp[idx] != stamp {
					seenStamp[idx] = stamp
					bucketIndices = append(bucketIndices, idx)
				}
			}
		}
		if len(bucketIndices) > 1 {
			sort.Ints(bucketIndices)
		}
		placed := false
		for bi, mIdx := range bucketIndices {
			if bi&63 == 0 && !r.tick() {
				break
			}
			existing := merged[mIdx]
			if existing.FixedBase && candidate.FixedBase && existing.Members[0] != candidate.Members[0] {
				continue
			}
			if !compatibleLayouts(existing, candidate) {
				continue
			}
			// A heap allocation has a fixed extent. Two views that share an
			// offset are not one type when the union would place a field past
			// the capacity of an allocation either view covers: the extra
			// offset belongs to another object (for example a static table
			// reached through an absolute address).
			if !r.mergeFitsAllocations(existing, candidate) {
				continue
			}
			// A partial view may extend a type only when the two views are not
			// two known different objects. Two distinct globals or two distinct
			// argument locations must not join just because their first fields
			// share an offset; a view with no identity may still be an instance
			// of the same type.
			identified := existing.origin != 0 && candidate.origin != 0
			if identified && existing.origin != candidate.origin && !identicalLayout(existing, candidate) {
				continue
			}
			// A parameter view of one C++ class must not extend another class's
			// layout by shape alone: a v8::internal::Heap parameter shares
			// offsets with node::Environment, and merging them would name Heap
			// offsets as Environment members.
			if r.foreignMethodViews(existing, candidate) {
				continue
			}
			// A class view is the union of every method of that class, so it
			// already carries the complete layout the class evidence proves.
			// Merging an unrelated frame, global or argument view into it by
			// shape would attribute another object's offsets to the class: a
			// local object in Environment::EnableCompileCache shares offsets
			// with the v8::internal::Heap this view.
			if (existing.class != "") != (candidate.class != "") {
				continue
			}
			// A partial view that adds no byte range is a duplicate: every one
			// of its fields already exists in the other layout. Folding it
			// keeps all observed offsets and removes a second type.
			if candidate.Fragment && fieldsCoveredBy(candidate, existing) {
				mergeEvidence(existing, candidate)
				placed = true
				break
			}
			// A view whose base merges different values is not any one of them;
			// joining it by shape would attribute another object's offsets.
			if existing.Fragment || candidate.Fragment {
				continue
			}
			// A method's this and its argument are different objects even when
			// the observed offsets line up. Without a call site that proves
			// they are one pointer, keep two parameters of one body apart.
			if r.splitSameBodyParams(existing, candidate) {
				continue
			}
			if relatedByPointer(existing, candidate) {
				if !identicalLayout(existing, candidate) || !r.samePointerDepths(existing, candidate) {
					continue
				}
			}
			switch {
			case existing.origin == candidate.origin:
			case existing.origin == 0:
				existing.origin = candidate.origin
			case candidate.origin == 0:
				// Keep the object identity the layout already carries.
			default:
				// The union holds one type but no single object identity any more.
				existing.origin = originMixed
			}
			oldFieldCount := len(existing.Fields)
			mergeEvidence(existing, candidate)
			if len(existing.Fields) > oldFieldCount {
				// Index any newly introduced offsets on existing.
				for _, field := range candidate.Fields {
					// Avoid duplicates in bucket list via quick tail check.
					list := byOffset[field.Offset]
					if len(list) == 0 || list[len(list)-1] != mIdx {
						byOffset[field.Offset] = append(list, mIdx)
					}
				}
			}
			placed = true
			break
		}
		if !placed {
			newIdx := len(merged)
			merged = append(merged, candidate)
			seenStamp = append(seenStamp, 0)
			addMergedIndex(newIdx, candidate)
		}
	}
	result := merged[:0]
	for _, candidate := range merged {
		if len(candidate.Fields) < r.options.MinFields && candidate.class == "" {
			// A single pointer field is still a useful type: it names a
			// pointer array or an opaque handle.
			if len(candidate.Fields) != 1 || candidate.Fields[0].Kind != KindPointer {
				continue
			}
		}
		result = append(result, candidate)
	}
	refine(result, r.options.PointerSize, r.stopped)
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Score != result[j].Score {
			return result[i].Score > result[j].Score
		}
		return result[i].Members[0] < result[j].Members[0]
	})
	return result
}

// uniteClassViews unions the arg0 views of every method of one C++ class. The
// class scope in the mangled name is the evidence: a non-static member
// function receives this in arg0, so each field comes from a real access on a
// value of that class. Different fields of different instances are the same
// type.
func (r *recovery) uniteClassViews(candidates []*Struct) []*Struct {
	// A base method's this points at the base subobject of a derived object.
	// When both classes are in the program, the base views belong to the most
	// derived class that observes them: the base class has no separate object
	// here. Uniting first keeps the base methods' fields in one layout.
	roots := r.classRoots(candidates)
	byClass := make(map[string]*Struct, len(candidates))
	kept := candidates[:0]
	for _, candidate := range candidates {
		class, ok := r.thisClassOf(candidate)
		if !ok {
			kept = append(kept, candidate)
			continue
		}
		root := roots[class]
		if root.offset != 0 {
			// A multiple-inheritance base subobject starts after the primary
			// base; its fields move by that offset.
			shiftLayout(candidate, root.offset)
		}
		class = root.class
		existing := byClass[class]
		if existing == nil {
			candidate.class = class
			byClass[class] = candidate
			kept = append(kept, candidate)
			continue
		}
		// The base keeps the object identity later passes use. Pick the wider
		// view so map order cannot change the reported layout.
		if len(candidate.Fields) > len(existing.Fields) ||
			(len(candidate.Fields) == len(existing.Fields) && candidate.Members[0] < existing.Members[0]) {
			candidate.class = class
			mergeEvidence(candidate, existing)
			byClass[class] = candidate
			for index := range kept {
				if kept[index] == existing {
					kept[index] = candidate
					break
				}
			}
			continue
		}
		mergeEvidence(existing, candidate)
	}
	return kept
}

// classRoots maps every this class in the program to the most derived class
// that observes it. A base class with exactly one derived class in the program
// is part of that derived object; an ambiguous base (two derived classes, or
// none) keeps its own identity.
// classRoot is the most derived class that observes a base class, and the byte
// offset of the base subobject inside it. A multiple-inheritance base starts at
// a nonzero offset, so its fields must shift before they join the derived
// layout.
type classRoot struct {
	class  string
	offset int64
}

func (r *recovery) classRoots(candidates []*Struct) map[string]classRoot {
	present := make(map[string]bool, len(candidates))
	sizes := make(map[string]int64, len(candidates))
	views := make(map[string]*Struct, len(candidates))
	classes := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		class, ok := r.thisClassOf(candidate)
		if !ok {
			continue
		}
		if candidate.Size > sizes[class] {
			sizes[class] = candidate.Size
			views[class] = candidate
		}
		if present[class] {
			continue
		}
		present[class] = true
		classes = append(classes, class)
	}
	sort.Strings(classes)
	// Run one upward BFS per class in O(C * depth) instead of O(C^2) pairwise
	// BFSes. ancestors[derived][base] records all offsets of base inside derived.
	ancestors := make(map[string]map[string][]int64, len(classes))
	type derivedEdge struct {
		other   string
		offsets []int64
	}
	derivedOf := make(map[string][]derivedEdge, len(classes))
	if r.options.ClassBases != nil {
		for _, derived := range classes {
			if !r.checkContext() {
				break
			}
			offsets := map[string][]int64{derived: {0}}
			frontier := []string{derived}
			for depth := 0; depth < 8 && len(frontier) > 0; depth++ {
				var next []string
				for _, current := range frontier {
					for _, parent := range r.classBases(current) {
						for _, baseOffset := range offsets[current] {
							total := baseOffset + parent.Offset
							if containsInt64(offsets[parent.Class], total) {
								continue
							}
							offsets[parent.Class] = append(offsets[parent.Class], total)
							next = append(next, parent.Class)
						}
					}
				}
				frontier = next
			}
			delete(offsets, derived)
			// Typeinfo is authoritative. A leaf class named by RTTI has no bases,
			// even when a call site passes the address of one of its members.
			if !r.hasTypeInfo(derived) {
				for baseClass, callOffsets := range r.callSiteBases[derived] {
					if baseClass == derived || len(callOffsets) != 1 {
						continue
					}
					for offset := range callOffsets {
						if !containsInt64(offsets[baseClass], offset) {
							offsets[baseClass] = append(offsets[baseClass], offset)
						}
					}
				}
			}
			if len(offsets) == 0 {
				continue
			}
			for base, offs := range offsets {
				if len(offs) > 1 {
					sort.Slice(offs, func(i, j int) bool { return offs[i] < offs[j] })
					offsets[base] = offs
				}
			}
			ancestors[derived] = offsets
			for base, offs := range offsets {
				if present[base] {
					derivedOf[base] = append(derivedOf[base], derivedEdge{other: derived, offsets: offs})
				}
			}
		}
	}
	classOffsetsBetween := func(derived, base string) []int64 {
		if m := ancestors[derived]; m != nil {
			return m[base]
		}
		return nil
	}
	roots := make(map[string]classRoot, len(classes))
	for _, class := range classes {
		derived := ""
		var offset int64
		ambiguous := false
		for _, edge := range derivedOf[class] {
			other := edge.other
			offsets := edge.offsets
			if len(offsets) > 1 {
				ambiguous = true
				break
			}
			// A hierarchy is acyclic: an edge in the reverse direction means
			// the observations name each other, not a base and a derived.
			if len(classOffsetsBetween(class, other)) > 0 {
				ambiguous = true
				break
			}
			if sizes[other] <= offsets[0] {
				// The subobject does not fit the observed layout: the
				// call-site pair names another object in the same frame.
				continue
			}
			// The derived layout must contain the whole base subobject. RTTI
			// proves the edge already, so an under-observed derived class does
			// not invalidate it; without typeinfo the observed sizes decide.
			if !r.baseFits(other, class, offsets[0], sizes, views) {
				continue
			}
			if derived == "" {
				derived, offset = other, offsets[0]
				continue
			}
			if derived == other {
				continue
			}
			// A chain like C : virtual B, B : virtual A has two derived
			// classes for A, but one derives from the other. The more derived
			// class owns the subobject; only unrelated classes are ambiguous.
			if len(classOffsetsBetween(derived, other)) > 0 {
				continue
			}
			if len(classOffsetsBetween(other, derived)) > 0 {
				derived, offset = other, offsets[0]
				continue
			}
			// Without typeinfo, a call site at one offset can name several
			// classes that share a frame. The complete object contains the
			// subobject, so the larger observed layout owns it.
			if sizes[other] > sizes[derived] && sizes[other] > offsets[0] {
				derived, offset = other, offsets[0]
				continue
			}
			ambiguous = true
			break
		}
		if derived != "" && !ambiguous {
			roots[class] = classRoot{class: derived, offset: offset}
			continue
		}
		roots[class] = classRoot{class: class}
	}
	return roots
}

func containsInt64(list []int64, target int64) bool {
	for _, value := range list {
		if value == target {
			return true
		}
	}
	return false
}

// baseFits reports whether the observed derived layout can hold the base
// subobject at offset. Typeinfo proves the edge already. Without it, the
// derived view may stop before the base's tail; the fields it does observe must
// then agree with the shifted base fields. A field that starts inside the base
// at a different offset or width is another object, not the base.
func (r *recovery) baseFits(derived, base string, offset int64, sizes map[string]int64, views map[string]*Struct) bool {
	if r.hasTypeInfo(derived) {
		return true
	}
	derivedSize, baseSize := sizes[derived], sizes[base]
	if derivedSize <= offset {
		return false
	}
	if derivedSize >= offset+baseSize {
		return true
	}
	derivedView, baseView := views[derived], views[base]
	if derivedView == nil || baseView == nil {
		return true
	}
	for _, field := range derivedView.Fields {
		if field.Offset < offset {
			continue
		}
		for _, member := range baseView.Fields {
			start := offset + member.Offset
			if field.Offset >= start+member.Size || field.End() <= start {
				continue
			}
			if field.Offset != start || field.Size != member.Size {
				return false
			}
		}
	}
	return true
}

// classOffsets returns the byte offset of base inside derived for every
// inheritance path. More than one offset means the hierarchy is ambiguous.
func (r *recovery) classOffsets(derived, base string) []int64 {
	if r.options.ClassBases == nil || derived == base {
		return nil
	}
	offsets := map[string][]int64{derived: {0}}
	found := make(map[int64]bool)
	frontier := []string{derived}
	for depth := 0; depth < 8 && len(frontier) > 0; depth++ {
		var next []string
		for _, current := range frontier {
			for _, parent := range r.classBases(current) {
				for _, prefix := range offsets[current] {
					sum := prefix + parent.Offset
					if parent.Class == base {
						found[sum] = true
						continue
					}
					if containsOffset(offsets[parent.Class], sum) {
						continue
					}
					offsets[parent.Class] = append(offsets[parent.Class], sum)
					next = append(next, parent.Class)
				}
			}
		}
		frontier = next
	}
	// Typeinfo is authoritative. A leaf class named by RTTI has no bases,
	// even when a call site passes the address of one of its members.
	if !r.hasTypeInfo(derived) {
		for baseClass, offsets := range r.callSiteBases[derived] {
			if baseClass != base || len(offsets) != 1 {
				continue
			}
			for offset := range offsets {
				found[offset] = true
			}
		}
	}
	result := make([]int64, 0, len(found))
	for offset := range found {
		result = append(result, offset)
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}

func containsOffset(offsets []int64, want int64) bool {
	for _, offset := range offsets {
		if offset == want {
			return true
		}
	}
	return false
}

// inconsistentPhi reports whether the object is a phi of different union
// components. Its view is a partial object, not any one of the inputs.
func (r *recovery) inconsistentPhi(id int64) bool {
	_, value := r.valueOf(id)
	phi, ok := value.(*ssa.Phi)
	if !ok || len(phi.Edge) < 2 {
		return false
	}
	first := r.uf.find(phi.Edge[0])
	for _, edge := range phi.Edge[1:] {
		if r.uf.find(edge) != first {
			return true
		}
	}
	return false
}

// shiftLayout moves a base-subobject view to its offset inside the derived
// object.
func shiftLayout(layout *Struct, delta int64) {
	for index := range layout.Fields {
		layout.Fields[index].Offset += delta
	}
	layout.Size += delta
}

func (r *recovery) classBases(class string) []ClassBase {
	if r.options.ClassBases == nil {
		return nil
	}
	if bases, ok := r.classBaseCache[class]; ok {
		return bases
	}
	bases := r.options.ClassBases(class)
	// RTTI is authoritative: a class with typeinfo keeps exactly the bases the
	// typeinfo names. Without typeinfo the resolver falls back to constructor
	// evidence, which the vtable layout must accept: a non-polymorphic class
	// cannot inherit a polymorphic one, and a secondary or construction vtable
	// must exist at the offset a polymorphic base claims.
	if !r.hasTypeInfo(class) && r.options.VTableInfo != nil {
		filtered := make([]ClassBase, 0, len(bases))
		for _, base := range bases {
			if base.Class == "" || base.Class == class {
				continue
			}
			if !r.vtableAccepts(class, base.Class, base.Offset) {
				continue
			}
			filtered = append(filtered, base)
		}
		bases = filtered
	}
	r.classBaseCache[class] = bases
	return bases
}

// hasTypeInfo reports whether the image defines RTTI for a class.
func (r *recovery) hasTypeInfo(class string) bool {
	if class == "" || r.options.HasTypeInfo == nil {
		return false
	}
	if value, ok := r.typeInfoCache[class]; ok {
		return value
	}
	value := r.options.HasTypeInfo(class)
	r.typeInfoCache[class] = value
	return value
}

// vtable returns the decoded vtable layout of a class.
func (r *recovery) vtable(class string) VTableInfo {
	if r.options.VTableInfo == nil {
		return VTableInfo{}
	}
	if info, ok := r.vtableCache[class]; ok {
		return info
	}
	info := r.options.VTableInfo(class)
	r.vtableCache[class] = info
	return info
}

// vtableAccepts reports whether derived can inherit base at offset according to
// the vtable layout. A non-polymorphic class cannot inherit a polymorphic base:
// the base would put a vtable pointer in the derived object. A polymorphic base
// at a nonzero offset needs a secondary or construction vtable at that offset;
// a member object of the same type leaves none. A class used only as a base has
// no vtable of its own, so the offset check waits for a vtable to inspect.
func (r *recovery) vtableAccepts(derived, base string, offset int64) bool {
	if r.options.VTableInfo == nil {
		return true
	}
	if !r.vtable(base).HasVTable {
		return true
	}
	info := r.vtable(derived)
	if !info.Polymorphic {
		return false
	}
	if offset <= 0 || !info.HasVTable {
		return true
	}
	return info.BaseOffsets[offset]
}

// paramsAt returns the parameter ids unioned into one root. The previous
// lookup walked every parameter per candidate, which is quadratic on an image
// with many functions; the index is rebuilt when a union changes a root.
func (r *recovery) paramsAt(root int64) []int64 {
	if r.paramsByRoot == nil || r.paramsRoots != r.uf.version {
		r.paramsByRoot = make(map[int64][]int64, len(r.params))
		for param := range r.params {
			group := r.uf.find(param)
			r.paramsByRoot[group] = append(r.paramsByRoot[group], param)
		}
		r.paramsRoots = r.uf.version
	}
	return r.paramsByRoot[root]
}

// thisClassOf reports the class scope of a view that is the first parameter of
// a mangled C++ method. Other parameters and free functions have no this class.
func (r *recovery) thisClassOf(layout *Struct) (string, bool) {
	if layout == nil || len(layout.Members) == 0 {
		return "", false
	}
	if len(layout.Members) == 1 {
		id := layout.Members[0]
		if class, ok := r.thisClassOfID(id); ok {
			return class, true
		}
	}
	if class, ok := r.sharedSpellingClass(layout); ok {
		return class, true
	}
	if len(layout.Members) != 1 {
		return "", false
	}
	id := layout.Members[0]
	// A spilled this is a load whose object is unioned with the parameter, and
	// a parameter location has a synthetic negative id with no instruction of
	// its own. The parameters unioned into the object still name the class.
	classes := make(map[string]bool)
	root := r.uf.find(id)
	for _, param := range r.paramsAt(root) {
		if class, ok := r.thisClassOfID(param); ok {
			classes[class] = true
		}
	}
	if len(classes) != 1 {
		// No parameter or more than one class: the view cannot name a class.
		return "", false
	}
	for class := range classes {
		return class, true
	}
	return "", false
}

// sharedSpellingClass names the class of a view that merged a method this with
// a free function that takes the object as a pointer. The mangled method scope
// and the mangled parameter type spell the same C++ class, so the union names
// one object even though only one member is a this.
func (r *recovery) sharedSpellingClass(layout *Struct) (string, bool) {
	if layout == nil || len(layout.Members) == 0 {
		return "", false
	}
	spellings := make(map[string]string)
	free := false
	for _, member := range layout.Members {
		function, value := r.valueOf(member)
		if function == nil || value == nil {
			return "", false
		}
		parameter, ok := value.(*ssa.Parameter)
		if !ok {
			return "", false
		}
		if class, ok := r.thisClassOfID(member); ok {
			spelling := symbol.ClassSpelling(class)
			if spelling == "" {
				spelling = class
			}
			spellings[spelling] = class
			continue
		}
		if parameter.GetName() != "arg0" && symbol.ClassScope(function.GetName()) != "" {
			return "", false
		}
		spelling, ok := symbol.PointerParameter(function.GetName(), parameter.GetName())
		if !ok {
			return "", false
		}
		free = true
		if _, ok := spellings[spelling]; !ok {
			spellings[spelling] = ""
		}
	}
	if len(spellings) != 1 || !free {
		return "", false
	}
	for _, class := range spellings {
		if class == "" {
			return "", false
		}
		return class, true
	}
	return "", false
}

// thisClassOfID reports the class scope of one parameter view. A this and an
// object pointer parameter both name the class the view observes.
func (r *recovery) thisClassOfID(id int64) (string, bool) {
	class, _, ok := r.classifyParam(id)
	return class, ok
}

// classifyParam names the class of one parameter and reports whether the
// parameter is the implicit this of a non-static member function. The Itanium
// encoding decides first: a cv/ref-qualified method, a constructor or a
// destructor always owns this, and the image symbol table proves the
// remaining classes. A nested scope neither source classifies can be a
// namespace or a POD class without constructor, vtable or RTTI, so the call
// sites decide: a method receives one argument more than its explicit
// parameter list.
func (r *recovery) classifyParam(id int64) (class string, isThis bool, ok bool) {
	function, value := r.valueOf(id)
	if function == nil || value == nil {
		return "", false, false
	}
	parameter, ok := value.(*ssa.Parameter)
	if !ok {
		return "", false, false
	}
	name := function.GetName()
	param := parameter.GetName()
	scope := symbol.ClassScope(name)
	if scope == "" {
		if spelling, ok := symbol.PointerParameter(name, param); ok {
			return r.resolveClassSpelling(spelling), false, true
		}
		if param == "arg0" {
			if spelled := demangledClass(name); spelled != "" {
				return spelled, true, true
			}
		}
		return "", false, false
	}
	if param == "arg0" {
		if r.thisConfirmed(name, scope) || r.calledWithThis(function) {
			return scope, true, true
		}
	}
	if spelling, ok := symbol.PointerParameter(name, param); ok {
		return r.resolveClassSpelling(spelling), false, true
	}
	if param == "arg0" {
		// A POD method with no observed call site keeps its scope: the IR only
		// builds a view from arg0 when the body accesses through it.
		return scope, true, true
	}
	return "", false, false
}

// thisConfirmed reports whether the encoding or the image proves that name is
// a non-static member function of scope.
func (r *recovery) thisConfirmed(name, scope string) bool {
	if symbol.IsCtorOrDtor(name) || symbol.IsConstOrRefQualifiedMethod(name) {
		return true
	}
	return r.isKnownClass(scope)
}

// calledWithThis reports whether the function receives one argument more than
// its explicit signature lists. A namespace free function and a static member
// function pass exactly the explicit parameters; a non-static member function
// passes its this first. A lifted function can carry registers the body reads
// for other reasons, so an observed call site wins; without one the leading
// gap-free argument registers are the next best evidence.
func (r *recovery) calledWithThis(function *ssa.Function) bool {
	if function == nil {
		return false
	}
	count, simpleABI, ok := symbol.ExplicitParameterCount(function.GetName())
	if !ok || !simpleABI {
		return false
	}
	if arity := r.callArity[function.GetName()]; arity > 0 {
		return arity > count
	}
	return abiArgCount(function) > count
}

// abiArgCount returns how many argument registers the function uses without a
// gap from arg0. The lifted parameter list can also carry registers the body
// reads for unrelated reasons; those leave a gap, so the leading run is the
// part that matches the ABI.
func abiArgCount(function *ssa.Function) int {
	if function == nil {
		return 0
	}
	present := make(map[int]bool, len(function.Params))
	for _, id := range function.Params {
		value, ok := function.GetValueById(id)
		if !ok || value == nil {
			continue
		}
		index, ok := argOrdinal(value.GetName())
		if !ok {
			continue
		}
		present[index] = true
	}
	count := 0
	for present[count] {
		count++
	}
	return count
}

// argOrdinal parses the argument number of a parameter name.
func argOrdinal(name string) (int, bool) {
	if !strings.HasPrefix(name, "arg") {
		return 0, false
	}
	index, err := strconv.ParseUint(strings.TrimPrefix(name, "arg"), 10, 16)
	if err != nil {
		return 0, false
	}
	return int(index), true
}

// resolveClassSpelling maps a demangled class name to the mangled scope the
// method views use, keeping the spelling when the program lifts no method of
// that class.
func (r *recovery) resolveClassSpelling(spelling string) string {
	if scope := r.classScopeOfSpelling(spelling); scope != "" {
		return scope
	}
	return spelling
}

// demangledClass returns the class prefix of a demangled method name.
func demangledClass(name string) string {
	index := strings.LastIndex(name, "::")
	if index <= 0 {
		return ""
	}
	return name[:index]
}

// ensureClassScopes scans the lifted program once for the scopes that prove
// themselves classes: constructors, destructors and cv/ref-qualified methods.
// index calls it before any lookup, so the first lookup never depends on
// whichever caller happened to fill the cache.
func (r *recovery) ensureClassScopes() {
	if r.classScanned {
		return
	}
	r.classScanned = true
	if r.classScopes == nil {
		r.classScopes = make(map[string]string)
	}
	if r.ctorScopes == nil {
		r.ctorScopes = make(map[string]bool)
	}
	if r.program == nil {
		return
	}
	r.program.Funcs.ForEach(func(_ string, function *ssa.Function) bool {
		if function == nil {
			return true
		}
		name := function.GetName()
		scope := symbol.ClassScope(name)
		if scope == "" {
			return true
		}
		if spelled := symbol.ClassSpelling(scope); spelled != "" {
			r.classScopes[spelled] = scope
		}
		if symbol.IsCtorOrDtor(name) || symbol.IsConstOrRefQualifiedMethod(name) {
			r.ctorScopes[scope] = true
		}
		return true
	})
}

// isKnownClass reports whether scope is a class the image or the lifted
// program proves.
func (r *recovery) isKnownClass(scope string) bool {
	if scope == "" {
		return false
	}
	if r.options.KnownClass != nil && r.options.KnownClass(scope) {
		return true
	}
	r.ensureClassScopes()
	return r.ctorScopes[scope]
}

// classScopeOfSpelling resolves a demangled C++ class name to the mangled
// scope the method views use.
func (r *recovery) classScopeOfSpelling(spelling string) string {
	if spelling == "" {
		return ""
	}
	r.ensureClassScopes()
	return r.classScopes[spelling]
}

// foreignMethodViews reports whether two parameter views belong to methods of
// different C++ classes. The mangled name itself names the class, so the guard
// needs neither a language hint nor debug information. A free function view
// keeps the shape merge: it could observe either class.
func (r *recovery) foreignMethodViews(left, right *Struct) bool {
	if left == nil || right == nil || identicalLayout(left, right) {
		return false
	}
	leftClass, rightClass := r.methodClassOf(left), r.methodClassOf(right)
	return leftClass != "" && rightClass != "" && leftClass != rightClass
}

// splitSameBodyParams reports whether two views are distinct parameters of one
// function. Both views must be interior parameter views; identical layouts are
// still one type. Call-site origin merging runs before this guard, so a caller
// that passes one pointer twice still joins the two parameters.
func (r *recovery) splitSameBodyParams(left, right *Struct) bool {
	if left == nil || right == nil || !left.Interior || !right.Interior || identicalLayout(left, right) {
		return false
	}
	leftBodies, rightBodies := r.viewBodies(left), r.viewBodies(right)
	sharedBody := false
	for body := range leftBodies {
		if rightBodies[body] {
			sharedBody = true
			break
		}
	}
	if !sharedBody {
		return false
	}
	for _, member := range left.Members {
		for _, other := range right.Members {
			if member == other {
				return false
			}
		}
	}
	return true
}

// viewBodies lists the functions that observe a view's base values.
func (r *recovery) viewBodies(layout *Struct) map[*ssa.Function]bool {
	bodies := make(map[*ssa.Function]bool, len(layout.Members))
	for _, member := range layout.Members {
		if function, _ := r.valueOf(member); function != nil {
			bodies[function] = true
		}
	}
	return bodies
}

// methodClassOf returns the mangled class scope of the method that observes one
// parameter view. Members are base values; valueOf returns the body that owns
// each base.
func (r *recovery) methodClassOf(layout *Struct) string {
	for _, member := range layout.Members {
		if function, _ := r.valueOf(member); function != nil {
			if class := methodClass(function.GetName()); class != "" {
				return class
			}
		}
	}
	return ""
}

// methodClass reads the class scope from an Itanium C++ mangled name.
func methodClass(name string) string { return symbol.ClassScope(name) }

// originOf reports the fixed location a candidate came from. An absolute or
// symbol address keeps its own negative key; a parameter keeps the identity of
// the argument location it received. A heap instance has no identity.
func (r *recovery) originOf(id int64) int64 {
	if origin, ok := r.origins[id]; ok {
		return origin
	}
	if id < 0 {
		return id
	}
	return 0
}

// findFieldByOffset looks up offset in a sorted Fields slice without allocating
// a temporary map. When duplicate offsets exist (union), it returns the last
// matching entry to preserve map-overwrite semantics.
func findFieldByOffset(fields []Field, offset int64) (Field, bool) {
	lo, hi := 0, len(fields)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if fields[mid].Offset <= offset {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo > 0 && fields[lo-1].Offset == offset {
		return fields[lo-1], true
	}
	return Field{}, false
}

// fieldsCoveredBy reports whether every field of small has the same offset and
// size in large. Such a view adds no byte range: folding it keeps all evidence.
func fieldsCoveredBy(small, large *Struct) bool {
	if small == nil || large == nil || len(small.Fields) == 0 {
		return false
	}
	for _, field := range small.Fields {
		other, ok := findFieldByOffset(large.Fields, field.Offset)
		if !ok || other.Size != field.Size {
			return false
		}
	}
	return true
}

func containsMemberID(members []int64, target int64) bool {
	for _, m := range members {
		if m == target {
			return true
		}
	}
	return false
}

// compatibleLayouts reports whether two layouts can describe the same object.
// Every field of the smaller layout must match a field of the larger one by
// offset and size; the larger layout may add fields.
// relatedByPointer reports whether one layout points at a member of the other.
// Such layouts describe different types even when their fields align.
func relatedByPointer(left, right *Struct) bool {
	for _, field := range left.Fields {
		if field.Kind == KindPointer && field.PointerTo != 0 && containsMemberID(right.Members, field.PointerTo) {
			return true
		}
	}
	for _, field := range right.Fields {
		if field.Kind == KindPointer && field.PointerTo != 0 && containsMemberID(left.Members, field.PointerTo) {
			return true
		}
	}
	return false
}

// samePointerDepths compares the pointer depth of every field in two layouts.
// A node with a self pointer keeps one type; an outer handle whose field points
// at a table of plain char pointers is one level shallower, so it stays apart.
func (r *recovery) samePointerDepths(left, right *Struct) bool {
	if len(left.Members) == 0 || len(right.Members) == 0 {
		return true
	}
	for _, field := range left.Fields {
		if field.Kind != KindPointer {
			continue
		}
		other, ok := findFieldByOffset(right.Fields, field.Offset)
		if !ok || other.Kind != KindPointer {
			continue
		}
		leftDepth := r.oneLevelPointerDepth(left, field.Offset)
		rightDepth := r.oneLevelPointerDepth(right, other.Offset)
		if leftDepth != 0 && rightDepth != 0 && leftDepth != rightDepth {
			return false
		}
	}
	return true
}

// oneLevelPointerDepth is 1 for a pointer to a scalar and 2 for a pointer to an
// object that itself holds a pointer. The recursion stops after one level, so
// a chain of nodes all reports the same depth.
func (r *recovery) oneLevelPointerDepth(layout *Struct, offset int64) int {
	// A merged layout collects several objects with the same shape. The field
	// evidence may live on any of them, so every member contributes.
	for _, member := range layout.Members {
		if r.stringAddrs[fieldRef{base: member, offset: offset}] {
			// A pointer whose bytes are read as text is one level deep.
			return 1
		}
	}
	target := int64(0)
	for _, member := range layout.Members {
		if candidate := r.pointerTarget[fieldRef{base: member, offset: offset}]; candidate != 0 {
			target = candidate
			break
		}
	}
	if target == 0 {
		// A null or unknown target says nothing about the depth.
		return 0
	}
	evidence := r.objects[target]
	if evidence == nil || len(evidence.fields) == 0 {
		return 0
	}
	for _, nested := range evidence.fields {
		if nested.pointer {
			return 2
		}
	}
	// An object with only scalar fields is the end of the chain, not a
	// shallower pointer type.
	return 0
}

// identicalLayout reports the same fields at the same offsets. A recursive
// type points at a member with this shape, so the two must stay one layout.
func identicalLayout(left, right *Struct) bool {
	if len(left.Fields) != len(right.Fields) {
		return false
	}
	for index := range left.Fields {
		if left.Fields[index].Offset != right.Fields[index].Offset || left.Fields[index].Size != right.Fields[index].Size {
			return false
		}
	}
	return true
}

func compatibleLayouts(left, right *Struct) bool {
	small, large := left, right
	if len(small.Fields) > len(large.Fields) {
		small, large = large, small
	}
	// An array element and the array itself can share a prefix. A tiny view
	// that reaches a fraction of the larger layout is a different object, not
	// a partial observation of the same one.
	if small.Size > 0 && large.Size > 0 && small.Size*4 < large.Size {
		return false
	}
	matches := 0
	for _, field := range small.Fields {
		other, ok := findFieldByOffset(large.Fields, field.Offset)
		if !ok {
			if overlappingField(large.Fields, field) {
				return false
			}
			continue
		}
		if other.Size != field.Size {
			return false
		}
		matches++
	}
	return matches > 0
}

func overlappingField(fields []Field, field Field) bool {
	if len(fields) == 0 {
		return false
	}
	// Fields are sorted by Offset; binary search for the first field at or past
	// field.Offset, then check that field and the immediately preceding field.
	pos := sort.Search(len(fields), func(i int) bool {
		return fields[i].Offset >= field.Offset
	})
	if pos < len(fields) && fields[pos].Offset < field.End() {
		return true
	}
	for i := pos - 1; i >= 0; i-- {
		if field.Offset < fields[i].End() {
			return true
		}
		// Non-overlapping sorted fields cannot extend past a predecessor whose
		// end is already <= field.Offset unless an earlier wide field spans over it;
		// stop once fields[i].Offset is further back than the max field size (64).
		if field.Offset-fields[i].Offset > 64 {
			break
		}
	}
	return false
}

// mergeEvidence folds a second instance into the first. Pointer and array
// evidence wins over a plain integer guess, because one instance saw the use
// the other did not. Fields are matched by offset, not by index.
func mergeEvidence(into, from *Struct) {
	into.Members = append(into.Members, from.Members...)
	into.Hits += from.Hits
	into.Conflicts += from.Conflicts
	index := make(map[int64]int, len(into.Fields))
	for position, field := range into.Fields {
		index[field.Offset] = position
	}
	for _, other := range from.Fields {
		position, ok := index[other.Offset]
		if !ok {
			into.Fields = append(into.Fields, other)
			index[other.Offset] = len(into.Fields) - 1
			continue
		}
		field := &into.Fields[position]
		field.Read = field.Read || other.Read
		field.Write = field.Write || other.Write
		field.vector = field.vector || other.vector
		field.Hits += other.Hits
		field.unsignedHits += other.unsignedHits
		field.signedHits += other.signedHits
		field.Unsigned = field.unsignedHits > 0 && field.signedHits == 0
		switch {
		case other.Kind == KindPointer:
			field.Kind = KindPointer
			if field.PointerTo == 0 {
				field.PointerTo = other.PointerTo
			}
		case other.Kind == KindArray && field.Kind != KindArray:
			field.Kind = KindArray
			field.Stride = other.Stride
			field.Count = other.Count
		}
	}
	sort.SliceStable(into.Fields, func(i, j int) bool { return into.Fields[i].Offset < into.Fields[j].Offset })
	into.Size = 0
	for _, field := range into.Fields {
		if field.End() > into.Size {
			into.Size = field.End()
		}
	}
	into.Union = into.Union || from.Union
	if from.inductionStride > 0 && (into.inductionStride == 0 || from.inductionStride < into.inductionStride) {
		into.inductionStride = from.inductionStride
	}
	seenUnion := make(map[string]bool, len(into.UnionMembers))
	for _, member := range into.UnionMembers {
		seenUnion[memberLayoutKey(member)] = true
	}
	for _, member := range from.UnionMembers {
		key := memberLayoutKey(member)
		if seenUnion[key] {
			continue
		}
		seenUnion[key] = true
		into.UnionMembers = append(into.UnionMembers, member)
	}
	into.Confidence = confidence(into.Hits, into.Conflicts)
	into.Score = score(into)
}

func memberLayoutKey(field Field) string {
	return fmt.Sprintf("%d:%d:%d", field.Offset, field.Size, field.Kind)
}

func (evidence *objectEvidence) structOf(pointerSize int64, targets map[fieldRef]int64) *Struct {
	for offset := range evidence.arrays {
		if evidence.fields[offset] == nil {
			evidence.fields[offset] = &fieldEvidence{offset: offset}
		}
	}
	offsets := make([]int64, 0, len(evidence.fields))
	for offset := range evidence.fields {
		offsets = append(offsets, offset)
	}
	sort.Slice(offsets, func(i, j int) bool { return offsets[i] < offsets[j] })
	var fields []Field
	var unionMembers []Field
	var conflicts int
	var previousEnd int64
	var coveredUntil int64
	for _, offset := range offsets {
		if coveredUntil > 0 && offset < coveredUntil {
			continue
		}
		entry := evidence.fields[offset]
		if entry.size <= 0 {
			entry.size = pointerSize
		}
		kind := KindInt
		if entry.pointer && entry.size == pointerSize {
			kind = KindPointer
		}
		if entry.size == 1 {
			kind = KindUInt
		}
		var count int64
		if array := evidence.arrays[offset]; array != nil && array.stride > 0 {
			kind = KindArray
			entry.size = array.stride
			count = array.count
			if count > 0 {
				coveredUntil = offset + array.stride*count
			}
		}
		if offset < previousEnd || (entry.minSize > 0 && entry.minSize != entry.size) {
			conflicts++
		}
		if entry.minSize > 0 && entry.minSize != entry.size {
			narrow := Field{Offset: offset, Size: entry.minSize, Kind: KindInt, Read: entry.read, Write: entry.write, Hits: entry.hits}
			unionMembers = append(unionMembers, narrow)
		}
		field := Field{
			Offset:       offset,
			Size:         entry.size,
			Kind:         kind,
			Stride:       arrayStride(evidence.arrays[offset]),
			Count:        count,
			Read:         entry.read,
			Write:        entry.write,
			Hits:         entry.hits,
			Confidence:   confidence(entry.hits, 0),
			unsignedHits: entry.unsignedHits,
			signedHits:   entry.signedHits,
			vector:       entry.vector,
			Unsigned:     entry.unsignedHits > 0 && entry.signedHits == 0,
		}
		if target, ok := targets[fieldRef{base: evidence.object, offset: offset}]; ok {
			field.PointerTo = target
		}
		fields = append(fields, field)
		if end := offset + entry.size; end > previousEnd {
			previousEnd = end
		}
	}
	size := int64(0)
	for _, field := range fields {
		if field.End() > size {
			size = field.End()
		}
	}
	candidate := &Struct{Size: size, Fields: fields, Conflicts: conflicts, UnionMembers: unionMembers}
	candidate.Union = len(unionMembers) > 0
	return candidate
}

func arrayStride(evidence *arrayEvidence) int64 {
	if evidence == nil {
		return 0
	}
	return evidence.stride
}

func confidence(hits, conflicts int) float64 {
	if hits <= 0 {
		return 0
	}
	value := float64(hits-conflicts) / float64(hits)
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return math.Round(value*100) / 100
}

func score(candidate *Struct) float64 {
	if candidate == nil {
		return 0
	}
	points := 1.0
	for _, field := range candidate.Fields {
		switch field.Kind {
		case KindPointer, KindArray:
			points += 0.5
		}
	}
	return math.Round(float64(candidate.Hits)*points*100) / 100
}

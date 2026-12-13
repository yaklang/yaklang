package ssa

import (
	"fmt"
	"sort"
	"sync"

	"github.com/yaklang/yaklang/common/utils"
	"go.uber.org/atomic"
)

// lazyTask is one closure queued on a Function/Blueprint LazyBuilder.
type lazyTask func()

// LazyBuilder 是一个并发安全、内存安全的延迟执行器
type LazyBuilder struct {
	_lazybuild_name string
	// Bound before publication. A method can also be built directly from
	// a call site, outside the program's final lazy drain.
	owner *Program
	tasks []lazyTask
	mu    sync.RWMutex
	build atomic.Bool
}

// NewLazyBuilder 创建一个新的 LazyBuilder 实例
func NewLazyBuilder(name string) *LazyBuilder {
	// The name is diagnostic only. Deferred work is keyed by its task ID.
	return newProgramLazyBuilder(nil, name)
}

func newProgramLazyBuilder(p *Program, name string) *LazyBuilder {
	return &LazyBuilder{_lazybuild_name: name, owner: p}
}

// Add 添加一个延迟执行的任务。
// work 是要执行的函数，ctx 是要传递给该函数的上下文数据。
func (l *LazyBuilder) AddLazyBuilder(work func(), async ...bool) {
	if l == nil {
		log.Errorf("LazyBuilder is nil")
		return
	}
	// Always queue. NEVER execute immediately even if Build() has already
	// been called: AddGlobalVariable is invoked from buildGenDecl during
	// PreHandler, and executing valueFunc() there compiles large global
	// literals (gbk2utf8/gbk2unicode are 21000-entry maps) synchronously,
	// adding 11-17s per file. Instead Build() is non-idempotent and runs
	// queued tasks when called later (deferred build), when the resident
	// cache is small after batch flushes.
	l.mu.Lock()
	defer l.mu.Unlock()
	l.tasks = append(l.tasks, lazyTask(work))
}

// Build executes all tasks queued since the last Build call. Unlike the
// old idempotent Build (which ran only once), this allows AddGlobalVariable
// to register lazy builders across multiple compile batches: each batch's
// LoadGlobalVariable calls Build(), executing that batch's registrations.
// This also lets valueFunc() run during deferred build when the resident
// cache is small, instead of during PreHandler where it would compile
// large global literals (21000-entry maps) synchronously and stall.
func (l *LazyBuilder) Build() {
	if l == nil {
		return
	}

	// Mark as built so future AddLazyBuilder calls never try to execute
	// immediately (they still queue, and next Build runs them).
	l.build.Store(true)

	l.mu.Lock()
	tasksToRun := l.tasks
	l.tasks = nil
	l.mu.Unlock()

	defer func() {
		if r := recover(); r != nil {
			l.owner.RecordCompileDiagnostic("internal", "", fmt.Sprintf("lazy builder %s: %v", l._lazybuild_name, r))
			log.Errorf("lazy builder panic: name=%s panic=%v", l._lazybuild_name, r)
			utils.PrintCurrentGoroutineRuntimeStack()
		}
	}()

	for _, task := range tasksToRun {
		if task != nil {
			task()
		}
	}
}

func (l *LazyBuilder) hasPending() bool {
	if l == nil {
		return false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	return len(l.tasks) > 0
}

func (p *Program) drainLazyBuilders(checkpoint func()) {
	if p == nil {
		return
	}
	ownedOnly := p.deferMethodBuildOnLookup()
	for {
		progressed := false
		if p.Blueprint != nil {
			keys := p.Blueprint.Keys()
			sort.Strings(keys)
			for _, key := range keys {
				bp, ok := p.Blueprint.Get(key)
				if !ok || bp == nil || (ownedOnly && !bp.LazyBuilder.ownedBy(p)) || !bp.hasPending() {
					continue
				}
				p.runLazyBuilder(bp.LazyBuilder, bp.Range)
				progressed = true
			}
		}
		p.walkFunctions(ownedOnly, func(fun *Function) {
			if fun == nil || !fun.hasPending() {
				return
			}
			p.runLazyBuilder(fun.LazyBuilder, fun.GetRange())
			if checkpoint != nil {
				checkpoint()
			}
			progressed = true
		})
		if !progressed {
			break
		}
	}
	// The fixed-point walk above includes every magic, static and
	// instance method. Replaying methods on imported blueprints here
	// would execute foreign bodies outside their owning worker.
	if ownedOnly {
		return
	}
	if p.Blueprint != nil {
		keys := p.Blueprint.Keys()
		sort.Strings(keys)
		for _, key := range keys {
			bp, ok := p.Blueprint.Get(key)
			if !ok || bp == nil {
				continue
			}
			bp.BuildConstructorAndDestructor()
		}
	}
}

func (p *Program) LazyBuild() {
	drainProgramLazy(p)
	function := p.GetFunction(string(MainFunctionName), "")
	if function != nil {
		function.Finish()
	}
	// Missing imports each own a function named @virtual so they do not
	// share one CurrentBlock. Finish every one of them, not only the
	// canonical map entry.
	hasVirtual := false
	p.Funcs.ForEach(func(_ string, fun *Function) bool {
		if fun != nil && fun.GetName() == string(VirtualFunctionName) {
			hasVirtual = true
			fun.Finish()
		}
		return true
	})
	initFunction := p.GetFunction(string(InitFunctionName), "")
	if initFunction != nil {
		initFunction.Finish()
	}
	if function == nil && !hasVirtual && initFunction == nil {
		// Library/placeholder programs may legitimately contain no entry functions.
		// Treat this as "nothing to finish" instead of an error log which is noisy in
		// contexts like SyntaxFlow rule verification and language-server analysis.
		if p.ProgramKind != Application {
			return
		}
		log.Errorf("main function is not found and virtual function is not found")
		return
	}
}

// LazyBuildForUnits drains lazy closures on each unit's library Program
// (functions + blueprints) and then, for application-owned units, the upstream
// libraries the unit depends on. It is the single-pass path for frontends that
// share one application scope (no dependency DAG available); the DAG scheduler
// calls DrainUnscheduledApplicationUpstreams instead so it only picks up
// libraries it did not schedule itself.
//
// A compile unit is that library: it already owns the package's methods and
// classes, so there is no per-task unit tag.
func (prog *Program) LazyBuildForUnits(unitKeys []string) {
	if prog == nil || len(unitKeys) == 0 {
		return
	}
	seen := make(map[*Program]struct{})
	for _, key := range unitKeys {
		for _, lib := range prog.ProgramsForCompileUnit(key) {
			if lib == nil {
				continue
			}
			if _, ok := seen[lib]; ok {
				continue
			}
			seen[lib] = struct{}{}
			drainProgramLazy(lib)
			drainApplicationUpstreams(key, lib, seen)
		}
	}
}

// DrainUnscheduledApplicationUpstreams drains upstream libraries reachable from
// the given application-owned unit keys but not owned by this batch. The DAG
// scheduler builds every library it scheduled, so draining those again would be
// wasted work and could pull later batches early; the unscheduled remainder is
// what the single-pass path used to cover for application-owned units.
func (prog *Program) DrainUnscheduledApplicationUpstreams(unitKeys []string) {
	if prog == nil || len(unitKeys) == 0 {
		return
	}
	seen := make(map[*Program]struct{}, len(unitKeys))
	for _, key := range unitKeys {
		if lib := prog.ProgramForCompileUnit(key); lib != nil {
			seen[lib] = struct{}{}
		}
	}
	for _, key := range unitKeys {
		lib := prog.ProgramForCompileUnit(key)
		if lib == nil {
			continue
		}
		drainApplicationUpstreams(key, lib, seen)
	}
}

// drainApplicationUpstreams drains the upstream libraries of an
// application-owned compile unit. Library-owned units keep their dependencies
// behind the scheduler: expanding them here would defeat unit isolation.
func drainApplicationUpstreams(unitKey string, lib *Program, seen map[*Program]struct{}) {
	if lib == nil || lib.UpStream == nil || libraryNameFromCompileUnitKey(unitKey) != "" {
		return
	}
	lib.UpStream.ForEach(func(_ string, child *Program) bool {
		if child == nil {
			return true
		}
		if _, ok := seen[child]; ok {
			return true
		}
		seen[child] = struct{}{}
		drainProgramLazy(child)
		return true
	})
}

// LazyBuildCurrentProgram drains only this program's declarations. A scheduler
// that already owns the dependency graph must not implicitly build all upstream
// libraries when it schedules an application-owned unit.
func (p *Program) LazyBuildCurrentProgram() {
	drainProgramLazy(p)
}

func drainProgramLazy(p *Program) { p.LazyBuildWithCheckpoint(nil) }

// LazyBuildWithCheckpoint invokes checkpoint between completed top-level builds.
func (p *Program) LazyBuildWithCheckpoint(checkpoint func()) {
	if p == nil {
		return
	}
	// Compile units share upstream library Programs, so two goroutines can
	// drain the same Program concurrently. Serialize the whole drain: lazy
	// builders mutate function/blueprint state, and import repairs mutate the
	// same SSA instructions. Callbacks must not re-enter drainProgramLazy on
	// this Program; they only read imported values and replace instructions.
	p.lazyDrainMu.Lock()
	defer p.lazyDrainMu.Unlock()
	p.lazyDrainOwner.Store(currentGoroutineID())
	defer p.lazyDrainOwner.Store(0)
	p.drainLazyBuilders(checkpoint)
	p.drainImportRepairs()
}

// drainImportRepairs runs the pending import repairs and re-queues the ones
// whose export the imported library has not published yet. A repair that is
// not ready is not lost: the next drain retries it. The caller holds
// p.lazyDrainMu, so this Program never runs its own repairs twice at once.
func (p *Program) drainImportRepairs() {
	callbacks := p.takeFixImportCallbacks()
	if len(callbacks) == 0 {
		return
	}
	// fakeImportValue caches the placeholder on the imported library, so
	// importers in different Programs can share one fake value and its users.
	// Serialize repairs across the Application; otherwise two callbacks replace
	// the same value and mutate the same Call.Binding map at once.
	owner := p.GetApplication()
	if owner == nil {
		owner = p
	}
	pending := runImportRepairs(owner, callbacks)
	p.requeueFixImportCallbacks(pending)
}

// runImportRepairs executes callbacks under the Application repair lock and
// returns the ones that are not settled yet. The lock is released on panic so a
// broken repair cannot wedge every later drain.
func runImportRepairs(owner *Program, callbacks []importRepair) (pending []importRepair) {
	if owner == nil {
		return nil
	}
	owner.importRepairMu.Lock()
	defer owner.importRepairMu.Unlock()
	for _, f := range callbacks {
		if f != nil && !f() {
			pending = append(pending, f)
		}
	}
	return pending
}

// finalizeImportRepairs is the last chance for import repairs. It retries the
// repairs that were not ready during the compile, then drops the ones the
// dependency graph never satisfied: those imports genuinely have no export and
// must not keep retrying on every later drain.
func (p *Program) finalizeImportRepairs() {
	if p == nil {
		return
	}
	p.lazyDrainMu.Lock()
	defer p.lazyDrainMu.Unlock()
	p.drainImportRepairs()
	p.fixImportMu.Lock()
	unresolved := len(p.fixImportCallback)
	p.fixImportCallback = nil
	p.fixImportMu.Unlock()
	if unresolved > 0 {
		log.Debugf("program %s: %d imported values have no export after finish", p.GetProgramName(), unresolved)
	}
}

func (p *Program) forEachFunction(fn func(*Function)) {
	p.walkFunctions(false, fn)
}

// Unbound builders (e.g. synthetic instructions) belong to the local walk.
func (l *LazyBuilder) ownedBy(p *Program) bool { return l == nil || l.owner == nil || l.owner == p }

func (p *Program) walkFunctions(ownedOnly bool, fn func(*Function)) {
	if p == nil || fn == nil || p.Funcs == nil {
		return
	}
	visited := make(map[*Function]struct{})
	var stack []*Function
	// Imported blueprints refer to live functions in another library.
	// Never inspect their children or execute their builders on this worker.
	owned := func(f *Function) bool {
		return f != nil && (!ownedOnly || f.LazyBuilder.ownedBy(p))
	}
	for _, key := range p.Funcs.Keys() {
		fun, ok := p.Funcs.Get(key)
		if !ok || !owned(fun) {
			continue
		}
		stack = append(stack, fun)
	}
	if p.Blueprint != nil {
		for _, key := range p.Blueprint.Keys() {
			bp, ok := p.Blueprint.Get(key)
			if !ok || bp == nil || (ownedOnly && !bp.LazyBuilder.ownedBy(p)) {
				continue
			}
			if bp.MagicMethod != nil {
				bp.MagicMethod.ForEach(func(_ BlueprintMagicMethodKind, value Value) bool {
					if fun, ok := ToFunction(value); ok && owned(fun) {
						stack = append(stack, fun)
					}
					return true
				})
			}
			for _, fun := range bp.NormalMethod {
				if owned(fun) {
					stack = append(stack, fun)
				}
			}
			for _, fun := range bp.StaticMethod {
				if owned(fun) {
					stack = append(stack, fun)
				}
			}
		}
	}
	// Maps above only collect candidates. Drain by source declaration order,
	// not by their map iteration order; the stack pops the smallest key first.
	sortLazyFunctionStack(stack)
	for len(stack) > 0 {
		fun := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if fun == nil {
			continue
		}
		if _, ok := visited[fun]; ok {
			continue
		}
		visited[fun] = struct{}{}
		fn(fun)
		var children []*Function
		for _, childID := range fun.ChildFuncs {
			childValue, ok := fun.GetValueById(childID)
			if !ok || childValue == nil {
				continue
			}
			if childFunc, ok := ToFunction(childValue); ok && owned(childFunc) {
				children = append(children, childFunc)
			}
		}
		sortLazyFunctionStack(children)
		stack = append(stack, children...)
	}
}

// Source ranges distinguish anonymous functions without using their allocation
// counters. Names order synthetic/range-less declarations; IDs are never keys.
// Keys are computed once: the comparison used to reload every function range.
type lazyFunctionOrderKey struct {
	initialize bool
	path       string
	start, end int
	name       string
}

func lazyFunctionOrderKeyOf(f *Function) lazyFunctionOrderKey {
	if f == nil {
		return lazyFunctionOrderKey{}
	}
	key := lazyFunctionOrderKey{name: f.GetName(), initialize: f.Initializer}
	if r := f.GetRange(); r != nil {
		key.start, key.end = r.GetStartOffset(), r.GetEndOffset()
		if editor := r.GetEditor(); editor != nil {
			key.path = editor.GetUrl()
		}
	}
	return key
}

func sortLazyFunctionStack(functions []*Function) {
	ordered := make([]struct {
		function *Function
		key      lazyFunctionOrderKey
	}, len(functions))
	for i, function := range functions {
		ordered[i].function = function
		ordered[i].key = lazyFunctionOrderKeyOf(function)
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		a, b := ordered[i].key, ordered[j].key
		// This is a stack. Publish package initialization in source order
		// before ordinary bodies take their entry snapshots.
		if a.initialize != b.initialize {
			return !a.initialize
		}
		if a.path != b.path {
			return a.path > b.path
		}
		if a.start != b.start {
			return a.start > b.start
		}
		if a.end != b.end {
			return a.end > b.end
		}
		return a.name > b.name
	})
	for i := range ordered {
		functions[i] = ordered[i].function
	}
}

func lazyMethodNames(methods map[string]*Function) []string {
	names := make([]string, 0, len(methods))
	for name := range methods {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (c *Blueprint) BuildConstructorAndDestructor() {
	if c.MagicMethod != nil {
		keys := c.MagicMethod.Keys()
		sort.Slice(keys, func(i, j int) bool { return string(keys[i]) < string(keys[j]) })
		for _, key := range keys {
			if value, ok := c.MagicMethod.Get(key); ok {
				if function, ok := ToFunction(value); ok {
					function.Build()
				}
			}
		}
	}
	for _, name := range lazyMethodNames(c.NormalMethod) {
		c.NormalMethod[name].Build()
	}
	for _, name := range lazyMethodNames(c.StaticMethod) {
		c.StaticMethod[name].Build()
	}
}

package ssa

import (
	"slices"

	"github.com/yaklang/yaklang/common/utils/memedit"
)

type DeferredBuildKind string

const (
	DeferredBuildKindFunction  DeferredBuildKind = "function"
	DeferredBuildKindBlueprint DeferredBuildKind = "blueprint"
	DeferredBuildKindFile      DeferredBuildKind = "file"
	DeferredBuildKindHelper    DeferredBuildKind = "helper"
	// Binding runs after every skeleton and before hierarchy and bodies.
	// Frontends use it for import and name links that cannot be resolved
	// while another worker still owns a package.
	DeferredBuildKindBinding DeferredBuildKind = "binding"
	// Hierarchy runs after binding and before bodies, so type relations exist
	// no matter which library is built first.
	DeferredBuildKindHierarchy DeferredBuildKind = "hierarchy"
)

type deferredBuildTask struct {
	module  bool
	imports []string
	id      string
	kind    DeferredBuildKind
	unitKey string
	*LazyBuilder
}

func newDeferredBuildTask(prog *Program, kind DeferredBuildKind, name string, unitKey string, work func()) *deferredBuildTask {
	task := &deferredBuildTask{
		id:          string(kind) + ":" + name,
		kind:        kind,
		unitKey:     unitKey,
		LazyBuilder: newProgramLazyBuilder(prog, "deferred:"+string(kind)+":"+name),
	}
	if work != nil {
		task.AddLazyBuilder(work)
	}
	return task
}

// All queue state is protected by Program.deferredBuildsMu. Registrations
// append in order, including work registered by a running task. A drain can
// then discover new work by scanning just the suffix since its last cursor.
// Retiring a task drops its closure immediately and leaves the order stable
// until the last concurrent drain finishes.
type deferredBuildQueue struct {
	pending map[string]*deferredBuildTask
	order   []*deferredBuildTask
	drains  int
}

func (q *deferredBuildQueue) Get(id string) (*deferredBuildTask, bool) {
	task, ok := q.pending[id]
	return task, ok
}

func (app *Program) finishDeferredDrain(q *deferredBuildQueue) {
	app.deferredBuildsMu.Lock()
	defer app.deferredBuildsMu.Unlock()
	q.drains--
	if q.drains != 0 {
		return
	}
	if len(q.pending) == 0 {
		app.deferredBuilds = nil
		return
	}
	// Full drains keep completed IDs reserved until the pass ends. As in
	// the original queue, later tasks cannot re-register earlier work.
	q.order = slices.DeleteFunc(q.order, func(t *deferredBuildTask) bool {
		if t.LazyBuilder != nil {
			return false
		}
		if q.pending[t.id] == t {
			delete(q.pending, t.id)
		}
		return true
	})
	if len(q.pending) == 0 {
		app.deferredBuilds = nil
	}
}

func (prog *Program) registerDeferredBuildTask(task *deferredBuildTask) *deferredBuildTask {
	if prog == nil || task == nil {
		return nil
	}
	app := prog.GetApplication()
	if app == nil {
		app = prog
	}
	app.deferredBuildsMu.Lock()
	defer app.deferredBuildsMu.Unlock()
	if app.deferredBuilds == nil {
		app.deferredBuilds = &deferredBuildQueue{pending: make(map[string]*deferredBuildTask)}
	}
	if existing, ok := app.deferredBuilds.Get(task.id); ok {
		return existing
	}
	app.deferredBuilds.pending[task.id] = task
	app.deferredBuilds.order = append(app.deferredBuilds.order, task)
	app.deferredBuildTotal++
	return task
}

func (prog *Program) RegisterDeferredBuild(kind DeferredBuildKind, name string, work func()) {
	prog.registerDeferredBuildTask(newDeferredBuildTask(prog, kind, name, prog.CurrentCompileUnit(), work))
}

func (prog *Program) RegisterDeferredFunction(name string, fun *Function) {
	if fun == nil {
		return
	}
	prog.RegisterDeferredBuild(DeferredBuildKindFunction, name, func() {
		fun.Build()
	})
}

func (prog *Program) RegisterDeferredBlueprint(name string, blueprint *Blueprint) {
	if blueprint == nil {
		return
	}
	prog.RegisterDeferredBuild(DeferredBuildKindBlueprint, name, func() {
		blueprint.Build()
	})
}

func (prog *Program) RegisterFileBuild(name string, editor *memedit.MemEditor, builder *FunctionBuilder, work func(*FunctionBuilder)) {
	if prog == nil || builder == nil {
		return
	}
	prog.RegisterDeferredBuild(DeferredBuildKindFile, name, func() {
		buildWithEditor(prog, editor, builder, work)
	})
}

// RegisterModuleBuild orders module initialization by the scheduler's
// dependency order. Optional static imports order files inside a unit.
// Ordinary deferred tasks retain their registration order.
func (prog *Program) RegisterModuleBuild(name string, editor *memedit.MemEditor, builder *FunctionBuilder, imports []string, work func(*FunctionBuilder)) {
	if prog == nil || builder == nil {
		return
	}
	task := newDeferredBuildTask(prog, DeferredBuildKindFile, name, prog.CurrentCompileUnit(), func() { buildWithEditor(prog, editor, builder, work) })
	task.module = true
	task.imports = slices.Clone(imports)
	prog.registerDeferredBuildTask(task)
}

func (prog *Program) RunDeferredBuilds() {
	_ = prog.RunDeferredBuildsWithCallback(nil)
}

func (prog *Program) DeferredBuildCount() int {
	if prog == nil {
		return 0
	}
	app := prog.GetApplication()
	if app == nil {
		app = prog
	}
	app.deferredBuildsMu.Lock()
	defer app.deferredBuildsMu.Unlock()
	return app.deferredBuildTotal
}

func (prog *Program) RunDeferredBuildsWithCallback(afterEach func(index int, total int) bool) bool {
	return prog.drainDeferredBuilds(nil, afterEach, nil, nil)
}

// RunDeferredBuildsForUnits 只执行归属给定编译单元的延迟构建任务，执行后从队列移除。
// 用于编译单元粒度流式编译：每个单元编译完即释放其体 AST，内存上界与项目总规模解耦。
// RunDeferredBuildsForUnits executes all deferred-build tasks whose unitKey
// matches any of the given unitKeys. afterEach is called after every task
// with (completed, total). afterUnit is called after the LAST task of a
// given unitKey completes — this is the true per-unit completion point.
// Both callbacks may be nil. If either returns false, execution stops.
func (prog *Program) RunDeferredBuildsForUnits(unitKeys []string, afterEach func(index int, total int) bool) bool {
	return prog.RunDeferredBuildsForUnitsWithUnitCallback(unitKeys, afterEach, nil)
}

// RunDeferredBuildsForUnitsWithUnitCallback is like RunDeferredBuildsForUnits
// but adds afterUnit: called when ALL deferred tasks for a specific unitKey
// have completed. This enables per-unit FlushCompileUnit: the caller can
// flush instructions belonging to a completed unit without waiting for the
// entire batch to finish. Task execution order is unchanged (same as
// RunDeferredBuildsForUnits). If tasks from different units interleave,
// afterUnit fires only when that unit's remaining task count reaches zero.
func (prog *Program) RunDeferredBuildsForUnitsWithUnitCallback(
	unitKeys []string,
	afterEach func(index int, total int) bool,
	afterUnit func(unitKey string) bool,
) bool {
	return prog.runDeferredBuildsForUnits(unitKeys, afterEach, afterUnit, nil)
}

// RunDeferredBuildsForUnitsOfKind runs the tasks of one kind that belong to
// unitKeys. The kind is the frontend's phase, not a language name.
func (prog *Program) RunDeferredBuildsForUnitsOfKind(
	unitKeys []string,
	kind DeferredBuildKind,
	afterEach func(index int, total int) bool,
	afterUnit func(unitKey string) bool,
) bool {
	return prog.runDeferredBuildsForUnits(unitKeys, afterEach, afterUnit, func(task *deferredBuildTask) bool {
		return task != nil && task.kind == kind
	})
}

func (prog *Program) runDeferredBuildsForUnits(
	unitKeys []string,
	afterEach func(index int, total int) bool,
	afterUnit func(unitKey string) bool,
	match func(*deferredBuildTask) bool,
) bool {
	if prog == nil || len(unitKeys) == 0 {
		return true
	}
	units := make(map[string]int, len(unitKeys))
	for rank, unitKey := range unitKeys {
		if unitKey != "" {
			units[unitKey] = rank
		}
	}
	if len(units) == 0 {
		return true
	}

	return prog.drainDeferredBuilds(units, afterEach, afterUnit, match)
}

// A nil unit set drains the whole program, including tasks registered
// outside any compile unit. A filtered drain restores each task's unit.
func (prog *Program) drainDeferredBuilds(
	units map[string]int,
	afterEach func(index int, total int) bool,
	afterUnit func(unitKey string) bool,
	match func(*deferredBuildTask) bool,
) bool {
	if prog == nil {
		return true
	}
	app := prog.GetApplication()
	if app == nil {
		app = prog
	}
	app.deferredBuildsMu.Lock()
	q := app.deferredBuilds
	if q == nil {
		app.deferredBuildsMu.Unlock()
		return true
	}
	q.drains++
	defer app.finishDeferredDrain(q)

	unitRemaining := make(map[string]int, len(units))
	queued := make(map[string]struct{})
	var ready []*deferredBuildTask
	cursor := 0
	// Called with the queue lock held. A completed ID may be registered
	// again, but must not be run twice during the same drain.
	scan := func() {
		for _, task := range q.order[cursor:] {
			if task.LazyBuilder == nil || q.pending[task.id] != task {
				continue
			}
			if _, selected := units[task.unitKey]; units != nil && !selected {
				continue
			}
			if match != nil && !match(task) {
				continue
			}
			if units != nil {
				if _, seen := queued[task.id]; seen {
					continue
				}
				queued[task.id] = struct{}{}
			}
			ready = append(ready, task)
			if afterUnit != nil {
				unitRemaining[task.unitKey]++
			}
		}
		cursor = len(q.order)
	}
	scan()
	app.deferredBuildsMu.Unlock()
	orderUnitFiles(ready, units)
	orderModuleTasks(ready)

	// This drain and all its callbacks run synchronously on one goroutine.
	// Read its ID once, rather than walking its stack three times per task.
	var worker uint64
	if units != nil && len(ready) > 0 {
		worker = currentGoroutineID()
	}
	completed := 0
	for next := 0; next < len(ready); next++ {
		task := ready[next]
		app.deferredBuildsMu.Lock()
		// Claim under the lock, then allow nested registrations and
		// independent unit drains to proceed while the builder runs.
		builder := task.LazyBuilder
		task.LazyBuilder = nil
		app.deferredBuildsMu.Unlock()
		if builder == nil {
			continue
		}
		if units == nil {
			builder.Build()
		} else {
			func() {
				previous, found := app.compileUnitContexts.Swap(worker, task.unitKey)
				if found {
					defer app.compileUnitContexts.Store(worker, previous)
				} else {
					defer app.compileUnitContexts.Delete(worker)
				}
				builder.Build()
			}()
		}
		app.deferredBuildsMu.Lock()
		if units != nil {
			delete(q.pending, task.id)
		}
		scan()
		app.deferredBuildsMu.Unlock()
		completed++
		if afterEach != nil {
			if !afterEach(completed, len(ready)) {
				return false
			}
			// An unfiltered drain also accepts registrations made by the
			// progress callback after its last scheduled task.
			if units == nil && next+1 == len(ready) {
				app.deferredBuildsMu.Lock()
				scan()
				app.deferredBuildsMu.Unlock()
			}
		}
		// Per-unit completion: decrement this unit's remaining count.
		// When it reaches zero, all tasks for this unit are done.
		if afterUnit != nil {
			unitKey := task.unitKey
			unitRemaining[unitKey]--
			if unitRemaining[unitKey] == 0 && !afterUnit(unitKey) {
				return false
			}
		}
	}
	return true
}

func buildWithEditor(prog *Program, editor *memedit.MemEditor, builder *FunctionBuilder, work func(*FunctionBuilder)) {
	if prog == nil || builder == nil {
		return
	}

	app := prog.GetApplication()
	if app == nil {
		app = prog
	}

	originEditor := builder.GetEditor()
	builder.SetEditor(editor)
	if originEditor == nil && editor != nil {
		enter, ok := builder.GetBasicBlockByID(builder.EnterBlock)
		if ok && enter != nil && enter.GetRange() == nil {
			enter.SetRange(editor.GetFullRange())
		}
	}
	if originEditor != nil && editor != nil {
		originEditor.PushSourceCodeContext(editor.SourceCodeMd5())
	}
	if editor != nil {
		app.PushEditor(editor)
	}
	defer func() {
		builder.SetEditor(originEditor)
		if editor != nil {
			app.PopEditor(true)
		}
	}()

	if work != nil {
		work(builder)
	}
}

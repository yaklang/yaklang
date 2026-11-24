package ssa

import (
	"os"
	"runtime"
	"sync/atomic"

	stdlog "github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
)

// releaseHeapStep is how much the Go heap may grow between two mid-build
// releases. One release walks every function and offset, so it runs on growth,
// not on every file.
const releaseHeapStep = 1 << 30

// ReleaseFinishedChunk runs the barrier's release sequence at a point where no
// builder is writing: the deferred file-build loop is serial.
//
// A batch is often one package with hundreds of files, and its bodies are built
// file by file in the deferred loop. Without this, the whole package stays
// resident until the batch barrier, so one dense directory decides the peak of
// the run. Sealing the finished functions first is what lets the release walk
// treat a Go package function like a completed unit.
func (prog *Program) ReleaseFinishedChunk() (sealed, bodies, members int) {
	if prog == nil {
		return 0, 0, 0
	}
	prog.chunkReleases.Add(1)
	sealed = prog.SealFinishedFunctions()
	prog.DetachFinishedFunctionBodyScopes()
	if prog.Cache != nil {
		prog.Cache.FlushCompileUnit("deferred-file")
		prog.Cache.FlushInstructionSaver()
	}
	bodies = prog.ReleasePersistedOrdinaryValues()
	members = prog.ReleaseFinishedMemberTables()
	return sealed, bodies, members
}

// ChunkReleaseCount reports how many mid-build releases ran for this program.
func (prog *Program) ChunkReleaseCount() int64 {
	if prog == nil {
		return 0
	}
	return prog.chunkReleases.Load()
}

// MaybeReleaseFinishedChunk runs the release only once the heap grew by a step,
// so the per-file cost stays one ReadMemStats on the common path.
func (prog *Program) MaybeReleaseFinishedChunk() {
	if prog == nil || prog.Cache == nil || !prog.Cache.HaveDatabaseBackend() {
		return
	}
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	last := prog.lastChunkRelease.Load()
	if last != 0 && stats.HeapAlloc < uint64(last)+releaseHeapStep {
		return
	}
	// Serial deferred loop: only one builder can reach this, but a second one
	// must not run the release concurrently.
	if !prog.chunkReleaseGate.CompareAndSwap(false, true) {
		return
	}
	defer prog.chunkReleaseGate.Store(false)
	prog.ReleaseFinishedChunk()
	runtime.ReadMemStats(&stats)
	prog.lastChunkRelease.Store(int64(stats.HeapAlloc))
}

// batchReleaseDisabledForTest is set only from tests that compare persisted
// IR with the post-batch release turned off. Production leaves it false.
var batchReleaseDisabledForTest atomic.Bool

func SetBatchReleaseDisabledForTest(disabled bool) {
	batchReleaseDisabledForTest.Store(disabled)
}

// ReleasePersistedOrdinaryValues drops strong scope references to ordinary
// instructions that have already been saved. The variable keeps the id and
// GetValue loads it again. Externs, unfinished functions, closure-captured
// values, and boundary instructions stay as objects. A finished exported
// function keeps its own object and parameters, but its saved locals follow
// the same id-reload path: the capitalized name is the cross-unit callable,
// not a reason to retain every local.
//
// Callers must run this only after the batch workers have joined and the
// instruction saver barrier has returned. It does not guess compile-unit
// names and does not clear fn.Blocks.
func (prog *Program) ReleasePersistedOrdinaryValues() int {
	if batchReleaseDisabledForTest.Load() || prog == nil || prog.Cache == nil || prog.Cache.instructions == nil {
		return 0
	}
	if prog.Cache.instructions.mode != ProgramCacheDBWrite {
		return 0
	}
	app := prog.GetApplication()
	if app == nil {
		app = prog
	}
	released := 0
	bodyBlocks := map[*instructionStore][]int64{}
	bodyInstructions := map[*instructionStore][]int64{}
	seen := map[*Program]struct{}{}
	var visit func(*Program)
	visit = func(p *Program) {
		if p == nil {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		released += releaseProgramOrdinaryValues(p, bodyBlocks, bodyInstructions)
		released += releasePersistedOffsetValues(p)
		if p.UpStream == nil {
			return
		}
		p.UpStream.ForEach(func(_ string, child *Program) bool {
			visit(child)
			return true
		})
	}
	visit(app)
	for store, ids := range bodyBlocks {
		dropFinishedBodyBlocks(store, ids)
	}
	// The instruction rows are what a later unit would otherwise keep resident:
	// dropping a block removes its id from the CFG, not the values inside it.
	// Evict after the blocks are durable, so a reload still finds the CFG row.
	if unitBodyEvictEnabled && !batchReleaseDisabledForTest.Load() {
		evicted := 0
		for store, ids := range bodyInstructions {
			evicted += evictInstructionIDs(store, ids)
		}
		if evicted > 0 {
			stdlog.Infof("[ssa-release] evict instructions=%d", evicted)
		}
	}
	return released
}

// ReleasePersistedTypes drops resident type objects of every program after
// their rows are durable. Types stay reloadable by id, so this trades one
// database read for the memory the objects hold.
func (prog *Program) ReleasePersistedTypes() int {
	if prog == nil || os.Getenv("YAK_SSA_TYPE_RELEASE") != "1" {
		return 0
	}
	app := prog.GetApplication()
	if app == nil {
		app = prog
	}
	released := 0
	seen := map[*Program]struct{}{}
	var visit func(*Program)
	visit = func(p *Program) {
		if p == nil {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		if p.Cache != nil && p.Cache.types != nil {
			released += p.Cache.types.releaseResident()
		}
		if p.UpStream == nil {
			return
		}
		p.UpStream.ForEach(func(_ string, child *Program) bool {
			visit(child)
			return true
		})
	}
	visit(app)
	if released > 0 {
		stdlog.Infof("[ssa-type-release] types=%d", released)
	}
	return released
}

// PruneFinishedScopeVersions releases compile-time version history that no
// later batch can read. Finished functions and live package containers keep
// their names and the newest version; older versions become unreachable, and
// a persisted newest value keeps only its id. Capture-retaining scopes keep
// their values because a closure resolves them as objects.
func (prog *Program) PruneFinishedScopeVersions() (versions int, values int) {
	if prog == nil || os.Getenv("YAK_SSA_SCOPE_PRUNE") == "0" {
		return 0, 0
	}
	if prog.Cache == nil || prog.Cache.instructions == nil || prog.Cache.instructions.mode != ProgramCacheDBWrite {
		return 0, 0
	}
	app := prog.GetApplication()
	if app == nil {
		app = prog
	}
	seen := map[*Program]struct{}{}
	var visit func(*Program)
	visit = func(p *Program) {
		if p == nil {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		p.forEachFunction(func(fn *Function) {
			if fn == nil || fn.IsExtern() {
				return
			}
			if !fn.finished && !fn.IsCompileSealed() && !isLiveContainerFunction(fn) {
				return
			}
			keepValues := functionScopeRetainsCapture(p, fn)
			prune := func(scope ScopeIF) {
				current, ok := scope.(*ScopeInstance)
				if !ok || current == nil {
					return
				}
				v, val := pruneScopeHistory(p, current, keepValues)
				versions += v
				values += val
			}
			if fn.builder != nil && fn.builder.CurrentBlock != nil {
				prune(fn.builder.CurrentBlock.ScopeTable)
			}
			for _, id := range fn.Blocks {
				inst, ok := p.Cache.instructions.residentInstruction(id)
				if !ok || utils.IsNil(inst) {
					continue
				}
				if block, ok := ToBasicBlock(inst); ok && block != nil {
					prune(block.ScopeTable)
				}
			}
		})
		if p.UpStream == nil {
			return
		}
		p.UpStream.ForEach(func(_ string, child *Program) bool {
			visit(child)
			return true
		})
	}
	visit(app)
	if versions > 0 || values > 0 {
		stdlog.Infof("[ssa-scope-prune] versions=%d values=%d", versions, values)
	}
	return versions, values
}

// pruneScopeHistory keeps the newest version of each name in scope and, when
// keepValues is false, detaches persisted values so only their ids stay.
func pruneScopeHistory(prog *Program, scope *ScopeInstance, keepValues bool) (int, int) {
	if scope == nil {
		return 0, 0
	}
	versions := scope.PruneVersionHistory()
	if keepValues {
		return versions, 0
	}
	rows := 0
	for _, versioned := range scope.GetAllVariables() {
		if utils.IsNil(versioned) {
			continue
		}
		variable, ok := versioned.(*Variable)
		if !ok || variable == nil || utils.IsNil(variable.Value) {
			continue
		}
		if valueCapturedByClosure(variable.Value) {
			continue
		}
		id := variable.Value.GetId()
		if id <= 0 || !prog.Cache.instructions.isPersisted(id) {
			continue
		}
		variable.DetachRetained(id, func(id int64) (Value, bool) {
			inst := prog.Cache.instructions.reloadPersistedInstruction(id)
			if utils.IsNil(inst) {
				return nil, false
			}
			value, ok := ToValue(inst)
			return value, ok && !utils.IsNil(value)
		})
		rows++
	}
	return versions, rows
}

// releasePersistedOffsetValues drops offset pointers to ordinary values that
// have already been saved. The id stays, and GetValue reloads it. Exported
// parameters and closure captures remain objects for cross-unit binding.
func releasePersistedOffsetValues(prog *Program) int {
	if prog == nil || prog.Cache == nil || prog.Cache.instructions == nil {
		return 0
	}
	// Copy the items out before inspecting them. valueCapturedByClosure on a
	// LazyInstruction reloads the row, and that reload assigns the value back
	// through SetOffsetValue, which takes offsetMu. Holding the lock across
	// that call deadlocks the compile thread.
	prog.offsetMu.Lock()
	items := make([]*OffsetItem, 0, len(prog.OffsetMap))
	for _, item := range prog.OffsetMap {
		if item != nil && !utils.IsNil(item.value) {
			items = append(items, item)
		}
	}
	prog.offsetMu.Unlock()

	released := 0
	for _, item := range items {
		if valueCapturedByClosure(item.value) {
			continue
		}
		if shouldKeepCompileUnitBoundaryResident(item.value) && !canSpillFinishedPrivateBlock(item.value) && !canSpillFinishedFunctionMember(item.value) {
			continue
		}
		id := item.value.GetId()
		if id <= 0 || !prog.Cache.instructions.isPersisted(id) {
			continue
		}
		prog.offsetMu.Lock()
		if utils.IsNil(item.value) {
			prog.offsetMu.Unlock()
			continue
		}
		if item.valueID == 0 {
			item.valueID = id
		}
		if item.program == nil {
			item.program = prog
		}
		item.value = nil
		prog.offsetMu.Unlock()
		released++
	}
	return released
}

// DetachFinishedFunctionBodyScopes nils the scope tables of finished
// functions before the unit flush evicts their blocks. Capture scopes and
// the live blueprint container stay. The flag lets the flush spill the
// block objects afterwards, including exported functions.
func (prog *Program) DetachFinishedFunctionBodyScopes() {
	prog.detachFinishedBodyScopes()
}

func (prog *Program) detachFinishedBodyScopes() {
	if prog == nil {
		return
	}
	app := prog.GetApplication()
	if app == nil {
		app = prog
	}
	seen := map[*Program]struct{}{}
	var visit func(*Program)
	visit = func(p *Program) {
		if p == nil {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		p.forEachFunction(func(fn *Function) {
			if fn == nil || (!fn.finished && !fn.IsCompileSealed()) || fn.IsExtern() || fn.bodyScopesDetached {
				return
			}
			if functionScopeRetainsCapture(p, fn) {
				// A capture keeps the scope, but not every local in it. One
				// captured name used to pin all sibling versions of the unit
				// until compile end.
				dropUncapturedScopeNames(p, fn)
				return
			}
			if isLiveContainerFunction(fn) {
				return
			}
			clearFunctionBodyScopes(p, fn)
			fn.bodyScopesDetached = true
			fn.builder = nil
		})
		if p.UpStream == nil {
			return
		}
		p.UpStream.ForEach(func(_ string, child *Program) bool {
			visit(child)
			return true
		})
	}
	visit(app)
}

func releaseProgramOrdinaryValues(prog *Program, bodyBlocks map[*instructionStore][]int64, bodyInstructions map[*instructionStore][]int64) int {
	if prog == nil || prog.Cache == nil || prog.Cache.instructions == nil {
		return 0
	}
	reload := func(id int64) (Value, bool) {
		// Bounded reload cache, not Cache.Get. Cache.Get puts a miss back
		// into the unbounded resident map and would undo the release.
		inst := prog.Cache.instructions.reloadPersistedInstruction(id)
		if utils.IsNil(inst) {
			return nil, false
		}
		value, ok := ToValue(inst)
		return value, ok && !utils.IsNil(value)
	}
	released := 0
	visitedScopes := map[*ScopeInstance]struct{}{}
	prog.forEachFunction(func(fn *Function) {
		if fn == nil || fn.IsExtern() {
			return
		}
		// A Go package function stays unfinished until the program closes, because
		// a later batch may still emit into the same library. Once its compile
		// unit is sealed no later batch can emit into it, so it follows the
		// finished path: its version tables and builder scopes are the bulk of
		// the live heap on the yaklang self-scan.
		if !fn.finished && !fn.IsCompileSealed() {
			if isLongLivedPackageFunction(fn) || isLiveContainerFunction(fn) {
				released += releaseFunctionScopeOrdinaryValues(prog, fn, visitedScopes, reload)
				if fn.builder != nil {
					fn.builder.placeholderConstants = nil
				}
			}
			return
		}
		released += releaseFunctionScopeOrdinaryValues(prog, fn, visitedScopes, reload)
		// The id list has been walked. Dropping the builder of a private
		// function is not enough: its BasicBlocks stay in the resident cache,
		// and an exported function keeps both the builder and the blocks. The
		// scope tables on those blocks are the version maps that otherwise live
		// until compile end. A scope that still holds a closure capture stays,
		// and so does a blueprint container that later batches still emit into.
		retainsCapture := functionScopeRetainsCapture(prog, fn)
		if !retainsCapture && !isLiveContainerFunction(fn) {
			clearFunctionBodyScopes(prog, fn)
			fn.bodyScopesDetached = true
			fn.builder = nil
			// Flush keeps these blocks: a BasicBlock is a boundary instruction.
			// The scope is already detached, so the object itself is only weight.
			// Collect the ids and save-then-drop them once for the whole release.
			collectFinishedBodyBlocks(bodyBlocks, prog, fn)
			if unitBodyEvictEnabled && !batchReleaseDisabledForTest.Load() {
				store := prog.Cache.instructions
				// A duplicate id across functions is harmless: eviction of a missing
				// key is a no-op, so a per-function seen set keeps the call cheap.
				bodyInstructions[store] = collectFunctionInstructionIDs(store, fn, map[int64]struct{}{}, bodyInstructions[store])
			}
		} else if retainsCapture {
			// One captured name used to keep every local version in the function.
			dropUncapturedScopeNames(prog, fn)
		} else if !retainsCapture && !shouldKeepFunctionForCrossUnitReference(fn) {
			// A captured function must keep its builder: capturedNames is how the
			// next batch tells this function's closure apart from a shared value
			// that some other function captured.
			fn.builder = nil
		}
		// An exported function keeps its block ids for cross-unit lookup.
		// EnterBlock/ExitBlock stay set either way.
		if !shouldKeepFunctionForCrossUnitReference(fn) {
			fn.Blocks = nil
		}
	})
	return released
}

func functionScopeRetainsCapture(prog *Program, fn *Function) bool {
	if fn == nil {
		return false
	}
	found := false
	visit := func(scope ScopeIF) {
		if found || scope == nil {
			return
		}
		current, ok := scope.(*ScopeInstance)
		if !ok || current == nil {
			return
		}
		for _, latest := range current.GetAllVariables() {
			// GetAllVariables returns VersionedIF values: a typed-nil version
			// does not compare equal to nil, and GetName below would panic.
			if utils.IsNil(latest) {
				continue
			}
			for _, versioned := range current.GetAllVariablesByName(latest.GetName(), true) {
				variable, ok := versioned.(*Variable)
				if !ok || variable == nil || utils.IsNil(variable.Value) {
					continue
				}
				// capturedByClosure lives on the value. A package-level value is
				// shared, so one closure capturing it would otherwise pin every
				// function that loaded that global. Only this function's own
				// captured names keep its scope.
				if fn.builder == nil || fn.builder.capturedNames == nil || !fn.builder.capturedNames.Have(variable.GetName()) {
					continue
				}
				if valueCapturedByClosure(variable.Value) {
					found = true
					return
				}
			}
		}
	}
	if fn.builder != nil && fn.builder.CurrentBlock != nil {
		visit(fn.builder.CurrentBlock.ScopeTable)
	}
	if prog != nil && prog.Cache != nil && prog.Cache.instructions != nil {
		for _, id := range fn.Blocks {
			inst, ok := prog.Cache.instructions.residentInstruction(id)
			if !ok || utils.IsNil(inst) {
				continue
			}
			block, ok := ToBasicBlock(inst)
			if !ok || block == nil {
				continue
			}
			visit(block.ScopeTable)
		}
	}
	return found
}

// dropUncapturedScopeNames releases the sibling locals of a scope that a real
// closure capture keeps alive. It detaches their saved values first and only
// then drops the name, so every version stays reloadable by id.
func dropUncapturedScopeNames(prog *Program, fn *Function) {
	if fn == nil || fn.builder == nil || fn.builder.capturedNames == nil {
		return
	}
	if prog == nil || prog.Cache == nil || prog.Cache.instructions == nil {
		return
	}
	reload := func(id int64) (Value, bool) {
		inst := prog.Cache.instructions.reloadPersistedInstruction(id)
		if utils.IsNil(inst) {
			return nil, false
		}
		value, ok := ToValue(inst)
		return value, ok && !utils.IsNil(value)
	}
	visited := map[*ScopeInstance]struct{}{}
	// Only this function's own block scopes. Walking parents would release the
	// live package scope that later batches still emit into.
	visit := func(scope ScopeIF) {
		current, ok := scope.(*ScopeInstance)
		if !ok || current == nil {
			return
		}
		if _, seen := visited[current]; seen {
			return
		}
		visited[current] = struct{}{}
		releaseUncapturedScopeValues(prog, fn, current, reload)
	}
	if fn.builder.CurrentBlock != nil {
		visit(fn.builder.CurrentBlock.ScopeTable)
	}
	for _, id := range fn.Blocks {
		inst, ok := prog.Cache.instructions.residentInstruction(id)
		if !ok || utils.IsNil(inst) {
			continue
		}
		block, ok := ToBasicBlock(inst)
		if !ok || block == nil {
			continue
		}
		visit(block.ScopeTable)
	}
}

// releaseUncapturedScopeValues detaches every saved value of a non-captured
// name. The captured names keep their concrete value; a name that is not
// captured releases only the versions this function did not capture.
func releaseUncapturedScopeValues(prog *Program, fn *Function, scope *ScopeInstance, reload func(int64) (Value, bool)) int {
	if scope == nil || scope.ScopedVersionedTable == nil {
		return 0
	}
	captured := map[string]struct{}{}
	fn.builder.capturedNames.ForEach(func(name string, _ struct{}) bool {
		if name != "" {
			captured[name] = struct{}{}
		}
		return true
	})
	released := 0
	for _, latest := range scope.GetAllVariables() {
		if utils.IsNil(latest) {
			continue
		}
		name := latest.GetName()
		if name == "" {
			continue
		}
		if _, keep := captured[name]; keep {
			continue
		}
		versions := scope.GetAllVariablesByName(name, true)
		dropped := len(versions) > 0
		for _, versioned := range versions {
			variable, ok := versioned.(*Variable)
			if !ok || variable == nil || variable.Versioned == nil {
				continue
			}
			value := variable.Value
			if utils.IsNil(value) {
				continue
			}
			if functionCapturesVariable(fn, name, value) {
				dropped = false
				continue
			}
			if shouldKeepCompileUnitBoundaryResident(value) && !canSpillFinishedFunctionMember(value) && !canSpillFinishedPrivateBlock(value) {
				dropped = false
				continue
			}
			id := value.GetId()
			if id <= 0 || !prog.Cache.instructions.isPersisted(id) {
				dropped = false
				continue
			}
			scope.UnlinkValue(value)
			variable.DetachRetained(id, reload)
			switch {
			case prog.Cache.instructions.writer != nil:
				prog.Cache.instructions.writer.DeleteIfSettled(id)
			case prog.Cache.instructions.residentCache != nil:
				prog.Cache.instructions.residentCache.DeleteClean(id)
			}
			if versioned != latest {
				scope.TrimSettledVersion(versioned)
			}
			released++
		}
		// Every version was detached, so the lexical name is pure weight. A name
		// that still holds a kept value stays readable.
		if dropped {
			scope.DropName(name)
		}
	}
	return released
}

func isLiveContainerFunction(fn *Function) bool {
	if fn == nil {
		return false
	}
	prog := fn.GetProgram()
	if prog == nil || prog.GlobalVariablesBlueprint == nil {
		return false
	}
	container := prog.GlobalVariablesBlueprint.Container()
	return container != nil && container.GetFunc() == fn
}

func clearFunctionBodyScopes(prog *Program, fn *Function) {
	if fn == nil {
		return
	}
	// A kept parameter points at its variable, and that variable points at the
	// whole scope. Nil-ing the block field alone leaves the version maps
	// reachable for the rest of the compile. Detach the variables first.
	if fn.builder != nil && fn.builder.CurrentBlock != nil {
		detachScope(fn.builder.CurrentBlock.ScopeTable)
		fn.builder.CurrentBlock.ScopeTable = nil
	}
	// ParameterValue / ParameterMember keep every parameter object of every
	// finished function reachable from Program.Funcs. Call sites reload by id.
	fn.typeMu.Lock()
	if funType, ok := ToFunctionType(fn.Type); ok && funType != nil {
		funType.ParameterValue = nil
		funType.ParameterMember = nil
	}
	fn.typeMu.Unlock()
	if prog == nil || prog.Cache == nil || prog.Cache.instructions == nil {
		return
	}
	for _, id := range fn.Blocks {
		inst, ok := prog.Cache.instructions.residentInstruction(id)
		if !ok || utils.IsNil(inst) {
			continue
		}
		block, ok := ToBasicBlock(inst)
		if !ok || block == nil {
			continue
		}
		detachScope(block.ScopeTable)
		block.ScopeTable = nil
	}
}

func collectFinishedBodyBlocks(dst map[*instructionStore][]int64, prog *Program, fn *Function) {
	if dst == nil || prog == nil || fn == nil || prog.Cache == nil || prog.Cache.instructions == nil {
		return
	}
	store := prog.Cache.instructions
	add := func(id int64) {
		if id <= 0 {
			return
		}
		dst[store] = append(dst[store], id)
	}
	for _, id := range fn.Blocks {
		add(id)
	}
	add(fn.EnterBlock)
	add(fn.ExitBlock)
}

// dropFinishedBodyBlocks saves body blocks that are still only in memory,
// then removes them from the resident cache. Delete without a completed save
// would drop the CFG row. Already-persisted rows are removed immediately.
func dropFinishedBodyBlocks(store *instructionStore, ids []int64) {
	if store == nil || len(ids) == 0 {
		return
	}
	seen := map[int64]struct{}{}
	pending := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		if store.writer != nil {
			if _, resident := store.writer.GetResident(id); !resident {
				continue
			}
			if store.isPersisted(id) {
				store.writer.DeleteIfSettled(id)
				continue
			}
			store.reserveID(id)
			pending = append(pending, id)
			continue
		}
		if store.residentCache != nil && store.isPersisted(id) {
			store.residentCache.DeleteClean(id)
		}
	}
	if store.writer == nil || len(pending) == 0 {
		return
	}
	store.writer.MarkDirty(pending, utils.EvictionReasonCapacityReached)
	if err := store.writer.Barrier(); err != nil {
		return
	}
	for _, id := range pending {
		if store.isPersisted(id) {
			store.writer.Delete(id)
		}
	}
}

func isLongLivedPackageFunction(fn *Function) bool {
	if fn == nil {
		return false
	}
	switch fn.GetName() {
	case string(MainFunctionName), string(InitFunctionName), string(VirtualFunctionName):
		return true
	default:
		return false
	}
}

func releaseFunctionScopeOrdinaryValues(prog *Program, fn *Function, visited map[*ScopeInstance]struct{}, reload func(int64) (Value, bool)) int {
	released := 0
	if fn == nil {
		return 0
	}
	if fn.builder != nil && fn.builder.CurrentBlock != nil && fn.builder.CurrentBlock.ScopeTable != nil {
		released += releaseScopeOrdinaryValues(prog, fn, fn.builder.CurrentBlock.ScopeTable, visited, reload)
	}
	if prog == nil || prog.Cache == nil || prog.Cache.instructions == nil {
		return released
	}
	for _, id := range fn.Blocks {
		inst, ok := prog.Cache.instructions.residentInstruction(id)
		if !ok || utils.IsNil(inst) {
			continue
		}
		block, ok := ToBasicBlock(inst)
		if !ok || block == nil || block.ScopeTable == nil {
			continue
		}
		released += releaseScopeOrdinaryValues(prog, fn, block.ScopeTable, visited, reload)
	}
	return released
}

func detachScope(scope ScopeIF) {
	// Break this scope's own links only. Walking parents would clear the live
	// package scope, which later batches still emit into. A kept variable must
	// not follow captureVariable back to that parent, and this scope must not
	// keep the parent alive after the block field is cleared.
	current, ok := scope.(*ScopeInstance)
	if !ok || current == nil {
		return
	}
	for _, latest := range current.GetAllVariables() {
		if utils.IsNil(latest) {
			continue
		}
		for _, versioned := range current.GetAllVariablesByName(latest.GetName(), true) {
			if utils.IsNil(versioned) {
				continue
			}
			versioned.SetScope(nil)
			versioned.SetCaptured(versioned)
		}
	}
	current.SetParent(nil)
}

func functionCapturesVariable(fn *Function, name string, value Value) bool {
	if !valueCapturedByClosure(value) {
		return false
	}
	if fn == nil || fn.builder == nil || fn.builder.capturedNames == nil {
		return false
	}
	return fn.builder.capturedNames.Have(name)
}

func releaseScopeOrdinaryValues(prog *Program, fn *Function, scope ScopeIF, visited map[*ScopeInstance]struct{}, reload func(int64) (Value, bool)) int {
	released := 0
	for scope != nil {
		current, ok := scope.(*ScopeInstance)
		if !ok || current == nil {
			return released
		}
		if _, seen := visited[current]; seen {
			return released
		}
		visited[current] = struct{}{}
		for _, latest := range current.GetAllVariables() {
			// GetAllVariables returns one head per name. The version chain also
			// owns earlier variables, so detaching just the head leaves all of
			// their ordinary values reachable through linkValues.
			for _, versioned := range current.GetAllVariablesByName(latest.GetName(), true) {
				variable, ok := versioned.(*Variable)
				if !ok || variable == nil || variable.Versioned == nil {
					continue
				}
				value := variable.Value
				if utils.IsNil(value) || functionCapturesVariable(fn, variable.GetName(), value) {
					continue
				}
				if shouldKeepCompileUnitBoundaryResident(value) && !canSpillFinishedFunctionMember(value) && !canSpillFinishedPrivateBlock(value) {
					continue
				}
				id := value.GetId()
				if id <= 0 || !prog.Cache.instructions.isPersisted(id) {
					continue
				}
				current.UnlinkValue(value)
				variable.DetachRetained(id, reload)
				switch {
				case prog.Cache.instructions.writer != nil:
					prog.Cache.instructions.writer.DeleteIfSettled(id)
				case prog.Cache.instructions.residentCache != nil:
					prog.Cache.instructions.residentCache.DeleteClean(id)
				}
				// The head stays in linkValues. Older ordinary versions are not a
				// lexical lookup key once their saved id is on the variable itself.
				if versioned != latest {
					current.TrimSettledVersion(versioned)
				}
				released++
			}
		}
		scope = current.GetParent()
	}
	return released
}

package ssa

import (
	"os"
	"time"

	stdlog "github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const (
	defaultSaveSize              = 200
	maxSaveSize                  = 40000
	saveTime                     = time.Second
	fastPathProjectByteThreshold = 2 * 1024 * 1024
	largeProjectByteThreshold    = 16 * 1024 * 1024
	largeProjectCacheTTL         = 250 * time.Millisecond
	largeProjectCacheMax         = 1024
	// Instruction DB batches for repos >= largeProjectByteThreshold: larger batches
	// mean fewer SQLite transactions per million IR rows (bounded by maxSaveSize).
	// Bumped from 4096 to 16384 based on Hadoop pprof: compile-phase CPU was
	// 38% runtime.cgocall (SQLite writes). Larger batches amortize the SQLite
	// transaction + cgo overhead across more rows.
	largeProjectInstructionSave = 16384
	largeProjectPersistLimit    = 65536
	// Estimated persisted string bytes, not RSS. A 16384-row IrCode batch can
	// materialize a few hundred MiB, so a full row count is not a byte bound.
	largeProjectInstructionByteBudget = 32 << 20
	// Auxiliary (index/offset) and type stores share the same rationale: the
	// per-batch flush owns one SQLite transaction, so larger batches directly
	// cut transaction count. Bumped from 512/256 to 4096 after the run2 pprof
	// still showed ~38% CPU in runtime.cgocall during the type-store close.
	largeProjectAuxiliarySave = 4096
	largeProjectTypeSave      = 4096
	// Rows per CreateInBatches statement for IrCode inserts. The wide IrCode
	// model has ~50 columns, so 500 rows is the largest batch that stays under
	// the driver's 32766 host-parameter ceiling (500*50=25000). Type/index/
	// offset stores are narrower and use 1000-row chunks.
	saveIrCodeInsertBatchSize = 500
)

func instructionCacheDebugEnabled() bool {
	return log.Level >= stdlog.DebugLevel
}

func instructionCacheEventDebugEnabled() bool {
	return instructionCacheDebugEnabled() && os.Getenv("YAK_SSA_IR_CACHE_EVENT_DEBUG") != ""
}

func instructionReloadStackDebugEnabled() bool {
	return os.Getenv("YAK_SSA_IR_CACHE_RELOAD_STACK_DEBUG") != ""
}

func shouldKeepCompileUnitBoundaryResident(inst Instruction) bool {
	if utils.IsNil(inst) {
		return false
	}
	if keepUntilCompileEnd(inst) {
		return true
	}
	switch inst.GetOpcode() {
	case SSAOpcodeParameter,
		SSAOpcodeFreeValue,
		SSAOpcodeParameterMember,
		SSAOpcodeSideEffect,
		SSAOpcodeExternLib:
		return true
	case SSAOpcodeBasicBlock:
		// The cache eviction callback may run on a saver goroutine while a
		// function is being built. Only the compile-thread flush may decide to
		// spill a completed private block (see below).
		return true
	default:
		return false
	}
}

func keepUntilCompileEnd(inst Instruction) bool {
	switch inst.GetOpcode() {
	case SSAOpcodeFunction:
		return true
	case SSAOpcodeUndefined:
		// Several functions can refer to the same unresolved import. Its
		// first access can finish before the last one appends member and use
		// edges. Keep the owner, not every temporary field of that owner.
		return inst.IsExtern()
	}
	container, ok := inst.(*Make)
	return ok && container.declarationContainer.Load()
}

// The compile-thread flush runs after a function is finished, where its
// original CFG scopes are no longer needed for later lazy builds. Never use
// this from the async cache eviction callback: the compile thread owns
// scope detachment and a published finish does not freeze scope state.
func canSpillFinishedPrivateBlock(inst Instruction) bool {
	if utils.IsNil(inst) || inst.GetOpcode() != SSAOpcodeBasicBlock {
		return false
	}
	fn := cachedFinishedFunction(inst)
	if fn == nil || fn.IsExtern() || isLiveContainerFunction(fn) {
		return false
	}
	// A block whose scope was detached is pure weight: the function keeps the
	// block id and reloads the object by id.
	if fn.bodyScopesDetached {
		return true
	}
	// An empty scope pins nothing either, so a private block that still points
	// at one can leave the resident cache before the scope pass runs. A kept
	// cross-unit symbol is exempt: a later unit still enters its body, so its
	// block must stay resident until that unit detaches the scope.
	if shouldKeepFunctionForCrossUnitReference(fn) {
		return false
	}
	block, ok := ToBasicBlock(inst)
	if !ok || block == nil || block.ScopeTable == nil {
		return true
	}
	return blockScopeIsEmpty(block.ScopeTable)
}

// blockScopeIsEmpty reports whether every scope in the chain holds no
// variable. Reading it is a pure map inspection: the caller decides who owns
// the block, it does not build or mutate one.
func blockScopeIsEmpty(scope ScopeIF) bool {
	for scope != nil {
		current, ok := scope.(*ScopeInstance)
		if !ok || current == nil {
			return false
		}
		if current.HasVariables() {
			return false
		}
		scope = current.GetParent()
	}
	return true
}

// A finished function's parameters and parameter members are ID-addressed.
// Call binding reloads them. Keeping one object per parameter of every
// exported Go function retains the whole program. Externs and a blueprint
// container that later batches still emit into stay resident.
func canSpillFinishedFunctionMember(inst Instruction) bool {
	if utils.IsNil(inst) {
		return false
	}
	switch inst.GetOpcode() {
	case SSAOpcodeParameter, SSAOpcodeParameterMember, SSAOpcodeSideEffect:
	default:
		return false
	}
	fn := cachedFinishedFunction(inst)
	if fn == nil || fn.IsExtern() || fn.hasPending() || isLiveContainerFunction(fn) {
		return false
	}
	return true
}

// Called while holding the cache mutex. Follow only lexical owners that
// were published with the finished flag, never look up a function by ID.
func bodyCanSpill(fn *Function) bool {
	for ; fn != nil; fn = fn.captureOwner {
		if !fn.IsFinished() {
			return false
		}
	}
	return true
}

func cachedFinishedFunction(inst Instruction) *Function {
	cached, ok := inst.(interface{ GetCachedFunc() *Function })
	if !ok {
		return nil
	}
	fn := cached.GetCachedFunc()
	if fn == nil || !bodyCanSpill(fn) {
		return nil
	}
	return fn
}

// skipInstructionEviction reports values the capacity cache must not drop.
// Functions and basic blocks stay through TTL so a deferred build still has
// its scope; the unit flush spills finished private blocks itself.
// Const, undefined and make used to be pinned the same way, and that pin is
// what kept every unit's values resident until the final close.
func skipInstructionEviction(inst Instruction, compileUnitSplit bool) bool {
	if utils.IsNil(inst) || shouldDelayInstructionEviction(inst) {
		return true
	}
	if inst.GetOpcode() == SSAOpcodeBasicBlock || keepUntilCompileEnd(inst) {
		return true
	}
	if compileUnitSplit && shouldKeepCompileUnitBoundaryResident(inst) && !canSpillFinishedFunctionMember(inst) {
		return true
	}
	return false
}

func shouldDelayInstructionEviction(inst Instruction) bool {
	if utils.IsNil(inst) {
		return true
	}
	// Check if instruction has a cached function pointer (fast path, no cache access).
	// We MUST NOT call GetFunc() here because this runs inside the cache eviction callback
	// which holds the cache mutex. Calling GetFunc() -> resolveFunctionByID() -> GetInstruction()
	// would try to re-acquire the same mutex, causing a deadlock.
	type funGetter interface {
		GetCachedFunc() *Function
	}
	if fg, ok := inst.(funGetter); ok {
		if fn := fg.GetCachedFunc(); fn != nil {
			return !bodyCanSpill(fn)
		}
	}
	// No cached function pointer available without re-entering the cache mutex.
	// Evict rather than pin: instructions without a resolvable owning function
	// (e.g. reloaded lazy instructions whose owning function already finished)
	// should be eligible for eviction so dirty state writes back to the DB.
	return false
}

func useAdaptiveInstructionFastPath(cfg *ssaconfig.Config) bool {
	cfg = ensureProgramConfig(cfg)
	if cfg.GetCompileUnitSplit() {
		return false
	}
	ttl, maxEntries := resolveInstructionCacheSettings(cfg)
	return ttl == 0 &&
		maxEntries == 0 &&
		cfg.GetCompileProjectBytes() > 0 &&
		cfg.GetCompileProjectBytes() <= fastPathProjectByteThreshold
}

func isLargeProjectCompile(cfg *ssaconfig.Config) bool {
	cfg = ensureProgramConfig(cfg)
	return cfg.GetCompileProjectBytes() >= largeProjectByteThreshold
}

func resolveInstructionPersistenceTuning(cfg *ssaconfig.Config, saveSize int) (int, int) {
	if isLargeProjectCompile(cfg) {
		return largeProjectInstructionSave, largeProjectPersistLimit
	}
	return saveSize, 0
}

func resolveAuxiliarySaveSize(cfg *ssaconfig.Config, saveSize int) int {
	if isLargeProjectCompile(cfg) {
		return largeProjectAuxiliarySave
	}
	if saveSize < IndexSaveSize {
		return IndexSaveSize
	}
	return saveSize
}

func resolveTypeSaveSize(cfg *ssaconfig.Config, saveSize int) int {
	if isLargeProjectCompile(cfg) {
		return largeProjectTypeSave
	}
	return min(max(saveSize*10, 2000), maxSaveSize)
}

func resolveInstructionCacheSettings(cfg *ssaconfig.Config) (time.Duration, int) {
	cfg = ensureProgramConfig(cfg)
	ttl := cfg.GetCompileIrCacheTTL()
	maxEntries := cfg.GetCompileIrCacheMax()
	if ttl == time.Second && maxEntries == 5000 && !cfg.GetCompileUnitSplit() && cfg.GetCompileProjectBytes() > 0 && cfg.GetCompileProjectBytes() <= fastPathProjectByteThreshold {
		return 0, 0
	}
	if ttl == time.Second && maxEntries == 5000 && cfg.GetCompileProjectBytes() >= largeProjectByteThreshold {
		return largeProjectCacheTTL, largeProjectCacheMax
	}
	return ttl, maxEntries
}

// collectFinishedFunctionSkeletonIDs returns the declaration rows a Function
// row references by itself: the function, its parameters, free values,
// parameter members, side-effect keys and CFG blocks. Body instructions are
// left to the ordinary spill, so a boundary checkpoint never serializes a whole
// function body.
func collectFinishedFunctionSkeletonIDs(function *Function) []int64 {
	if function == nil {
		return nil
	}
	ids := make([]int64, 0, 8+len(function.Params)+len(function.FreeValues)+len(function.Blocks))
	seen := make(map[int64]struct{}, cap(ids))
	addID := func(id int64) {
		if id <= 0 {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}

	addID(function.GetId())
	for _, id := range function.Params {
		addID(id)
	}
	for _, id := range function.PackageInputs {
		addID(id)
	}
	for _, id := range function.FreeValues {
		addID(id)
	}
	for _, id := range function.ParameterMembers {
		addID(id)
	}
	addID(function.EnterBlock)
	addID(function.ExitBlock)
	addID(function.DeferBlock)
	for _, sideEffect := range function.SideEffects {
		if sideEffect == nil {
			continue
		}
		addID(sideEffect.Modify)
		addID(sideEffect.MemberCallKey)
	}
	for _, sideEffects := range function.SideEffectsReturn {
		for _, sideEffect := range sideEffects {
			if sideEffect == nil {
				continue
			}
			addID(sideEffect.Modify)
			addID(sideEffect.MemberCallKey)
		}
	}
	for _, id := range function.Blocks {
		addID(id)
	}
	return ids
}

func collectFinishedFunctionInstructionIDs(function *Function) []int64 {
	if function == nil {
		return nil
	}

	ids := make([]int64, 0, len(function.Blocks)*8)
	seen := make(map[int64]struct{})
	addID := func(id int64) {
		if id <= 0 {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}

	for _, id := range function.Params {
		addID(id)
	}
	for _, id := range function.PackageInputs {
		addID(id)
	}
	for _, id := range function.FreeValues {
		addID(id)
	}
	for _, id := range function.ParameterMembers {
		addID(id)
	}
	for _, id := range function.Throws {
		addID(id)
	}
	for _, id := range function.Return {
		addID(id)
	}
	for _, id := range function.ChildFuncs {
		addID(id)
	}
	addID(function.EnterBlock)
	addID(function.ExitBlock)
	addID(function.DeferBlock)

	for _, sideEffect := range function.SideEffects {
		if sideEffect == nil {
			continue
		}
		addID(sideEffect.Modify)
		addID(sideEffect.MemberCallKey)
	}
	for _, sideEffects := range function.SideEffectsReturn {
		for _, sideEffect := range sideEffects {
			if sideEffect == nil {
				continue
			}
			addID(sideEffect.Modify)
			addID(sideEffect.MemberCallKey)
		}
	}

	for _, blockID := range function.Blocks {
		blockValue, ok := function.GetInstructionById(blockID)
		if !ok || blockValue == nil {
			continue
		}
		block, ok := ToBasicBlock(blockValue)
		if !ok || block == nil {
			continue
		}
		addID(block.GetId())
		for _, instID := range block.Insts {
			addID(instID)
		}
		for _, phiID := range block.Phis {
			addID(phiID)
		}
	}

	return ids
}

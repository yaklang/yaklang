package ssa

import (
	"cmp"
	"crypto/sha256"
	"maps"
	"runtime"
	"slices"
	"strings"
	"sync"
	syncAtomic "sync/atomic"
	"time"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/dbcache"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"go.uber.org/atomic"
)

// irCodePool reuses IrCode structs to reduce GC pressure during instruction
// marshal+save. Each IrCode has ~50 fields; allocating 5M of them at close
// time produces 2.2GB of short-lived allocations. The pool returns a fully
// zeroed IrCode; callers MUST NOT return an IrCode that is still referenced
// by a pending DB save.
var irCodePool = sync.Pool{
	New: func() interface{} {
		return new(ssadb.IrCode)
	},
}

const maxInstructionFlushRows = 25000

// acquireIrCode gets a zeroed IrCode from the pool.
func acquireIrCode() *ssadb.IrCode {
	ic := irCodePool.Get().(*ssadb.IrCode)
	*ic = ssadb.IrCode{} // full zero — clears ALL fields
	return ic
}

// releaseIrCode returns an IrCode to the pool after it has been persisted.
// The caller MUST ensure the IrCode is no longer referenced by any DB
// transaction or save queue.
func releaseIrCode(ic *ssadb.IrCode) {
	if ic == nil {
		return
	}
	*ic = ssadb.IrCode{} // clear all fields before returning to pool
	irCodePool.Put(ic)
}

// instructionStore owns instruction residency for exactly one mode.
// Keeping the three concrete backends visible here is intentional: only one is
// active at a time, and a local interface layer would just mirror the same
// mode-specific operations without simplifying the control flow.
type instructionStore struct {
	// Built on the first opcode query. Memory-mode writes invalidate the snapshot.
	opcodeMu       sync.Mutex
	opcodeIndex    map[Opcode][]Instruction
	hasOpcodeIndex atomic.Bool
	readRowsMu     sync.Mutex
	mode           ProgramCacheKind

	program *Program
	db      *gorm.DB

	nextID *atomic.Int64

	// resident is used by the DB-write adaptive fast path that keeps items
	// resident until Close flushes the final snapshot.
	resident *utils.SafeMapWithKey[int64, Instruction]
	// memPages is used by pure-memory mode (ProgramCacheMemory) for lock-free
	// O(1) dense instruction lookups without SwissTable/RWMutex contention.
	memMu        sync.RWMutex
	memPages     *[memInstMaxPages]syncAtomic.Pointer[memInstPage]
	memSparse    map[int64]Instruction
	memHasSparse atomic.Bool
	memCount     int
	// reader is used by DB-read mode with lazy reload and bounded residency.
	reader *dbcache.ResidencyCacheWithKey[int64, Instruction]
	// writer is used by DB-write mode with async marshal + save.
	writer *dbcache.Cache[Instruction, *instructionPersistRecord]

	flushResidentOnClose bool
	saveSize             int
	flushRowLimit        int
	// residentCache drives the adaptive DB-write fast path: all instructions
	// stay resident until Close, with synchronous incremental batched flush.
	residentCache *dbcache.ResidentFlushCache[int64, Instruction, *instructionPersistRecord]
	// Clean reloads have bounded residency and never enter the dirty queue.
	residentReloads          *utils.CacheExWithKey[int64, Instruction]
	residentReloadsCloseOnce sync.Once

	persistedCount   atomic.Int64
	batchSaveCount   atomic.Int64
	flushRequests    atomic.Int64
	persistEnqueued  atomic.Int64
	persistCompleted atomic.Int64
	writeOperations  atomic.Int64
	unchangedSkipped atomic.Int64
	residentReleased atomic.Int64

	// Explicit deletion is different from eviction for reload. Wait until
	// all writers have settled before removing published rows, including
	// those that were in flight when a member was replaced.
	// Spilled values can have more than one in-memory handle. Capture
	// state is compile-time only and must survive a reload between units.
	capturedIDs          sync.Map
	changedAfterSnapshot instructionChanges[Instruction]
	removedIDs           instructionChanges[int64] // replacement ID, or zero for a deletion

	// persistedIDs tracks which instruction IDs have been successfully
	// persisted to the DB. This prevents duplicate INSERTs when the async
	// persist pipeline (MarkDirty+Barrier) or compile-unit split causes
	// the same instruction to be flushed multiple times.
	persistedIDsMu sync.RWMutex
	// persistedIDs is a bitmap instead of map[int64]struct{}: a yaklang scan
	// persists ~12M ids, and the map alone cost 280 MB. Ids are dense per
	// program, so id>>6 indexes a word and 16M ids need 2 MB.
	persistedIDs []uint64
	// The serialized saver owns this set. After a failed graph spill, committed
	// rows are eligible for upsert on retry and remain eligible for traversal.
	incompleteWriteIDs map[int64]struct{}
	// Only the resident fast path keeps snapshots for final change detection.
	// A fingerprint is published after its database transaction succeeds.
	residentFingerprints typeFingerprints

	// reservedIDs tracks IDs that have been enqueued for persistence
	// (MarkDirty called) but not yet saved. When Set is called for a
	// reserved ID, the existing pending item is updated in-place
	// (writer.Set replaces the value) instead of being skipped, so
	// legitimate content updates are not lost.
	reservedIDsMu sync.Mutex
	reservedIDs   map[int64]struct{}

	progressMu sync.RWMutex
	progressFn func(int)

	compileUnitSplit bool

	// finishedFunctions queues declarations that finished since the last
	// compile-unit boundary. A boundary checkpoint writes their rows right
	// away, so an interrupted compile still exposes the functions built so
	// far instead of losing every Function row to the final close.
	finishedFunctionsMu sync.Mutex
	finishedFunctions   map[int64]*Function
	// checkpointedFunctions remembers every declaration a boundary checkpoint
	// covered. The final close upserts them again: later units can still
	// attach callers and side effects after the first snapshot.
	checkpointedFunctionsMu sync.Mutex
	checkpointedFunctions   map[int64]struct{}
	// checkpointMu serializes boundary checkpoints. Two checkpoints must not
	// interleave their insert-or-skip scans with a saver or with each other.
	checkpointMu sync.Mutex
	// persistWriteMu serializes every instruction DB write. UpdateExisting is
	// fixed when a record is marshaled; between marshal and write a checkpoint
	// or another spill can publish the same row. Without this lock both writers
	// INSERT the row and the unique index rejects one batch.
	persistWriteMu sync.Mutex
	// duplicateInsertRetries counts the fallback upsert replays. It must stay 0
	// on a healthy compile; tests use it to prove stale inserts are prevented,
	// not just recovered.
	duplicateInsertRetries atomic.Int64

	// A finished callee's side effects remain inputs to callers in the same
	// batch. Both the TTL worker and explicit mid-build flushes consult this.
	holdUnitSideEffects atomic.Bool
}

const (
	memInstPageShift = 12 // 4096 slots per page
	memInstPageSize  = 1 << memInstPageShift
	memInstPageMask  = memInstPageSize - 1
	memInstMaxPages  = 4096 // dense IDs 1 .. 16,777,215
	memInstMaxDense  = int64(memInstMaxPages * memInstPageSize)
)

type memInstPage struct {
	slots   [memInstPageSize]syncAtomic.Pointer[Instruction]
	initial [memInstPageSize]Instruction
	used    [memInstPageSize / 64]uint64
}

// instructionPersistRecord is the persisted form of a single instruction save
// request, including the editor/source linkage needed by IrCode rows.
type instructionPersistRecord struct {
	IrCode         *ssadb.IrCode
	Opcode         Opcode
	Reason         utils.EvictionReason
	UpdateExisting bool
	CodeID         int64
	Fingerprint    [sha256.Size]byte
}

func newInstructionStore(
	cfg *ssaconfig.Config,
	prog *Program,
	mode ProgramCacheKind,
	db *gorm.DB,
	saveSize int,
) *instructionStore {
	cfg = ensureProgramConfig(cfg)
	saveSize = min(max(saveSize, defaultSaveSize), maxSaveSize)

	store := &instructionStore{
		mode:          mode,
		program:       prog,
		db:            db,
		nextID:        atomic.NewInt64(0),
		progressFn:    func(int) {},
		persistedIDs:  nil,
		reservedIDs:   make(map[int64]struct{}),
		flushRowLimit: maxInstructionFlushRows,

		compileUnitSplit: cfg.GetCompileUnitSplit(),
	}

	switch mode {
	case ProgramCacheMemory:
		store.memPages = new([memInstMaxPages]syncAtomic.Pointer[memInstPage])
	case ProgramCacheDBRead:
		cacheTTL, cacheMax := resolveInstructionCacheSettings(cfg)
		if db != nil && db.Dialect().GetName() == "sqlite3" && cacheTTL == time.Second && cacheMax == 5000 {
			// Concurrent rules revisit the same graph over several seconds.
			// Keep decoded nodes long enough to share that work while still
			// bounding the working set independently of database size.
			cacheTTL, cacheMax = 30*time.Second, 65536
		}
		compileUnitSplit := store.compileUnitSplit
		store.reader = dbcache.NewResidencyCacheWithKey[int64, Instruction](
			cacheTTL,
			cacheMax,
			nil,
			store.loadInstruction,
			func(inst Instruction) bool {
				return skipInstructionEviction(inst, compileUnitSplit)
			},
		)
	case ProgramCacheDBWrite:
		if useAdaptiveInstructionFastPath(cfg) {
			store.residentFingerprints = make(typeFingerprints)
			store.flushResidentOnClose = true
			store.saveSize = min(max(saveSize*20, 5000), maxInstructionFlushRows)
			store.residentCache = dbcache.NewResidentFlushCache[int64, Instruction, *instructionPersistRecord](
				store.saveSize,
				store.marshalResidentRecord,
				store.saveInstructionPersistRecords,
				// Batch adjacent identities together so SQLite can write
				// each code-id index leaf once as the flush advances.
				cmp.Compare[int64],
			)
			store.resident = store.residentCache.Map()
			store.residentReloads = utils.NewCacheExWithKey[int64, Instruction](
				utils.WithCacheCapacity(largeProjectCacheMax), utils.WithCacheTTL(time.Minute))
			store.residentCache.SetOnSaved(func(id int64, inst Instruction) {
				store.residentReloads.Delete(id)
				store.releaseSavedAnonymousInstruction(id, inst)
			})
			return store
		}

		cacheTTL, cacheMax := resolveInstructionCacheSettings(cfg)
		instructionSaveSize, persistLimit := resolveInstructionPersistenceTuning(cfg, saveSize)
		if db != nil && db.Dialect().GetName() == "sqlite3" && cfg.GetCompileProjectBytes() > 0 {
			instructionSaveSize = max(instructionSaveSize, largeProjectInstructionSave)
		}
		store.saveSize = min(instructionSaveSize, maxInstructionFlushRows)
		store.residentReloads = utils.NewCacheExWithKey[int64, Instruction](
			utils.WithCacheCapacity(largeProjectCacheMax), utils.WithCacheTTL(time.Minute))
		store.writer = dbcache.NewCache[Instruction, *instructionPersistRecord](
			cacheTTL,
			cacheMax,
			store.marshalInstructionRecord,
			store.saveInstructionPersistRecords,
			store.loadInstruction,
			dbcache.WithContext(cfg.GetContext()),
			dbcache.WithSaveSize(store.saveSize),
			dbcache.WithMarshalLimit(min(store.saveSize*2, maxInstructionFlushRows)),
			dbcache.WithPersistLimit(persistLimit),
			dbcache.WithSaveByteBudget(largeProjectInstructionByteBudget, instructionRecordBytes),
			dbcache.WithSaveTimeout(saveTime),
			dbcache.WithName("Instruction"),
			dbcache.WithSkipEviction(func(inst Instruction) bool {
				return store.keepsUnitSideEffect(inst) || skipInstructionEviction(inst, store.compileUnitSplit)
			}),
		)
		// Register settlement callback: unreserveID on ALL terminal paths
		// (success, failed, stale, rejected). On success, markPersisted
		// is also called (from saveInstructionPersistRecords), so the
		// settlement callback only needs to handle non-success unreserve.
		// On success, markPersisted already calls unreserveID.
		// On non-success, unreserveID must be called here to prevent
		// reserved IDs from leaking when items leave the pipeline
		// without going through saveFn (e.g. stale generation, marshal error).
		store.writer.SetSettlementCallback(func(key int64, generation uint64, outcome dbcache.PersistOutcome) {
			switch outcome {
			case dbcache.PersistSuccess:
				// markPersisted already called unreserveID in saveFn
			case dbcache.PersistFailed, dbcache.PersistStale, dbcache.PersistRejected, dbcache.PersistMarshalFailed:
				// Release reserved on non-success terminal paths
				store.unreserveID(key)
			}
		})
	}
	return store
}

func (s *instructionStore) Set(inst Instruction) {
	if s == nil || utils.IsNil(inst) {
		return
	}
	id := inst.GetId()
	if id <= 0 {
		id = s.nextID.Inc()
		inst.SetId(id)
	} else {
		setAtomicMaxIfGreater(s.nextID, id)
		s.removedIDs.Delete(id)
	}
	if s.mode == ProgramCacheMemory {
		if s.memPages != nil {
			s.memSet(id, inst)
			return
		}
		s.opcodeMu.Lock()
		s.resident.Set(id, inst)
		s.opcodeIndex = nil
		s.hasOpcodeIndex.Store(false)
		s.opcodeMu.Unlock()
		return
	}
	if s.residentCache != nil {
		bindInstructionPersistence(inst)
		s.residentCache.Set(id, inst)
		return
	}

	if s.writer != nil {
		bindInstructionPersistence(inst)
	}
	// If already persisted: skip — DB already has this row.
	if s.isPersisted(id) {
		return
	}
	// If reserved (in-flight save): update the resident item's value
	// WITHOUT clearing pending or incrementing generation. Regular
	// writer.Set would clear pending=false and generation++, causing
	// SnapshotForPersist to find a generation mismatch → FinishPersist(false)
	// → item not deleted → potential duplicate on re-flush.
	if s.isReserved(id) {
		switch {
		case s.writer != nil:
			s.writer.UpdateWhilePending(id, inst)
		case s.reader != nil:
			s.reader.UpdateWhilePending(id, inst)
		case s.resident != nil:
			s.resident.Set(id, inst) // memory mode: no pending concept
		}
		return
	}
	switch {
	case s.writer != nil:
		s.writer.Set(inst)
	case s.reader != nil:
		s.reader.Set(id, inst)
	case s.resident != nil:
		s.resident.Set(id, inst)
	}
}

// residentInstruction returns an instruction only when it is already in
// memory. A miss must not read the database: reloading a spilled BasicBlock
// builds a fresh scope and does not recover the compile-time ScopeTable.
func (s *instructionStore) residentInstruction(id int64) (Instruction, bool) {
	if s == nil || id <= 0 {
		return nil, false
	}

	if s.isRemoved(id) {
		return nil, false
	}
	if s.writer != nil || s.residentCache != nil {
		if v, ok := s.changedAfterSnapshot.Load(id); ok {
			return v, true
		}
	}
	switch {
	case s.memPages != nil:
		return s.memGet(id)
	case s.writer != nil:
		inst, ok := s.writer.GetResident(id)
		return inst, ok && !utils.IsNil(inst)
	case s.reader != nil:
		inst, ok := s.reader.GetResident(id)
		return inst, ok && !utils.IsNil(inst)
	case s.resident != nil:
		inst, ok := s.resident.Get(id)
		return inst, ok && !utils.IsNil(inst)
	default:
		return nil, false
	}
}

func (s *instructionStore) isRemoved(id int64) bool {
	if s.mode != ProgramCacheDBWrite {
		return false
	}
	_, removed := s.removedIDs.Load(id)
	return removed
}

func (s *instructionStore) Get(id int64) Instruction {
	if s == nil || id <= 0 {
		return nil
	}
	if s.isRemoved(id) {
		return nil
	}

	if s.writer != nil || s.residentCache != nil {
		if v, ok := s.changedAfterSnapshot.Load(id); ok {
			return v
		}
	}
	switch {
	case s.memPages != nil:
		if inst, ok := s.memGet(id); ok {
			return inst
		}
	case s.writer != nil:
		if inst, ok := s.writer.Get(id); ok {
			return inst
		}
	case s.reader != nil:
		if inst, ok := s.reader.Get(id); ok {
			return inst
		}
	case s.resident != nil:
		if inst, ok := s.resident.Get(id); ok {
			return inst
		}
		if s.residentCache != nil && s.isPersisted(id) {
			if inst, ok := s.residentReloads.Get(id); ok {
				return inst
			}
			if inst, err := s.loadInstruction(id); err == nil {
				// Loading a persisted row is a clean read, not a mutation.
				s.residentReloads.Set(id, inst)
				return inst
			}
		}
	}
	return nil
}

func (s *instructionStore) reloadPersistedInstruction(id int64) Instruction {
	if s == nil || id <= 0 || !s.isPersisted(id) {
		return nil
	}
	if s.isRemoved(id) {
		return nil
	}

	// A sibling scope may already have mutated a spilled value. Consult
	// the live owner before the bounded clean cache, without resurrecting
	// a clean database row in the writer.
	if inst, ok := s.residentInstruction(id); ok {
		return inst
	}
	if s.residentReloads != nil {
		if inst, ok := s.residentReloads.Get(id); ok && inst != nil {
			return inst
		}
	}
	inst, err := s.loadInstruction(id)
	if err != nil || utils.IsNil(inst) {
		return nil
	}
	if s.residentReloads != nil {
		s.residentReloads.Set(id, inst)
	}
	return inst
}

func (s *instructionStore) Delete(id int64) {
	if s == nil || id <= 0 {
		return
	}
	if s.mode == ProgramCacheMemory {
		if s.memPages != nil {
			s.memDelete(id)
			return
		}
		s.opcodeMu.Lock()
		defer s.opcodeMu.Unlock()
		s.opcodeIndex = nil
		s.hasOpcodeIndex.Store(false)
	}
	switch {
	case s.writer != nil:
		s.capturedIDs.Delete(id)
		s.changedAfterSnapshot.Delete(id)
		s.writer.Delete(id)
	case s.reader != nil:
		s.reader.Delete(id)
	case s.residentCache != nil:
		s.capturedIDs.Delete(id)
		s.changedAfterSnapshot.Delete(id)
		s.residentCache.Delete(id)
		s.residentReloads.Delete(id)
	case s.resident != nil:
		s.resident.Delete(id)
	}
}

func (s *instructionStore) Count() int {
	if s == nil {
		return 0
	}
	switch {
	case s.memPages != nil:
		return s.memCountVal()
	case s.writer != nil:
		return s.writer.Count()
	case s.reader != nil:
		return s.reader.Count()
	case s.resident != nil:
		return s.resident.Count()
	default:
		return 0
	}
}

func (s *instructionStore) CoolDown(ids []int64, ttl time.Duration) {
	if s == nil || len(ids) == 0 || ttl <= 0 {
		return
	}
	switch {
	case s.writer != nil:
		s.writer.CoolDown(ids, ttl)
	case s.reader != nil:
		s.reader.CoolDownKeys(ids, ttl)
	}
}

func (s *instructionStore) Track(ids []int64) {
	if s == nil || len(ids) == 0 {
		return
	}
	switch {
	case s.writer != nil:
		s.writer.Track(ids)
	case s.reader != nil:
		s.reader.TrackKeys(ids)
	}
}

func (s *instructionStore) TrackFunctionFinish(function *Function) {
	if s == nil || s.mode != ProgramCacheDBWrite ||
		(s.residentCache == nil && (s.writer == nil || s.writer.IsSaveDisabled())) {
		return
	}
	ids := collectFinishedFunctionInstructionIDs(function)
	if len(ids) == 0 {
		return
	}
	if s.residentCache != nil {
		// Visit this function once when its owner finishes, including clean
		// tails saved before Finish. Clean flushes still do no map traversal.
		for _, id := range ids {
			if inst, exists := s.resident.Get(id); exists {
				s.releaseSavedAnonymousInstruction(id, inst)
			}
		}
	} else {
		s.writer.Track(ids)
		s.queueFinishedFunction(function)
	}
}

// queueFinishedFunction records a declaration for the next compile-unit
// boundary checkpoint. The writer cache keeps the object resident, so the
// checkpoint can serialize its current state without a map copy.
func (s *instructionStore) queueFinishedFunction(function *Function) {
	if s == nil || function == nil || !function.IsFinished() {
		return
	}
	id := function.GetId()
	if id <= 0 {
		return
	}
	s.finishedFunctionsMu.Lock()
	if s.finishedFunctions == nil {
		s.finishedFunctions = make(map[int64]*Function)
	}
	s.finishedFunctions[id] = function
	s.finishedFunctionsMu.Unlock()
}

// checkpointFinishedFunctions writes the declaration skeleton of every function
// that finished since the previous boundary. Persisting a declaration and the
// rows it points at (parameters, free values, CFG blocks, side-effect keys)
// keeps a killed compile readable, and it deliberately leaves every object in
// the writer cache: a later unit still resolves calls through the live function.
//
// Only the final pass re-reads declarations that were checkpointed earlier,
// because later units can attach callers and side effects to them.
func (s *instructionStore) checkpointFinishedFunctions(final bool) error {
	if s == nil || s.writer == nil || s.residentCache != nil {
		return nil
	}
	// A save can commit a declaration row and only then publish its persisted
	// bit. A checkpoint that scans in that window re-inserts the same
	// (program_name, code_id), and the UNIQUE violation rolls back every row in
	// the checkpoint batch: that is how an interrupted compile kept 272,580
	// ir_codes rows and zero Function rows. Settle the pending saver first so
	// the scan observes the committed rows, then keep checkpoints serialized.
	s.checkpointMu.Lock()
	defer s.checkpointMu.Unlock()
	if err := s.writer.Barrier(); err != nil {
		return err
	}

	s.finishedFunctionsMu.Lock()
	pending := s.finishedFunctions
	s.finishedFunctions = nil
	s.finishedFunctionsMu.Unlock()
	if final {
		s.checkpointedFunctionsMu.Lock()
		checkpointed := make([]int64, 0, len(s.checkpointedFunctions))
		for id := range s.checkpointedFunctions {
			checkpointed = append(checkpointed, id)
		}
		s.checkpointedFunctionsMu.Unlock()
		for _, id := range checkpointed {
			inst, ok := s.writer.GetResident(id)
			if !ok || utils.IsNil(inst) {
				continue
			}
			if function := cachedFinishedFunction(inst); function != nil {
				if pending == nil {
					pending = make(map[int64]*Function)
				}
				pending[id] = function
			}
		}
	}
	if len(pending) == 0 {
		return nil
	}
	pendingIDs := make([]int64, 0, len(pending))
	for id := range pending {
		pendingIDs = append(pendingIDs, id)
	}

	started := time.Now()
	records := make([]*instructionPersistRecord, 0, len(pending)*6)
	// Register the declarations before marshaling: if one snapshot fails, the
	// compile continues and the final close still upserts every function.
	s.markFunctionsCheckpointed(pendingIDs)
	for _, function := range pending {
		for _, id := range collectFinishedFunctionSkeletonIDs(function) {
			// A non-final checkpoint only writes rows that are still new. The
			// final pass upserts the last state of everything it wrote before.
			if !final && s.isPersisted(id) {
				continue
			}
			inst, ok := s.writer.GetResident(id)
			if !ok || utils.IsNil(inst) {
				continue
			}
			record, err := s.marshalInstructionRecord(inst, utils.EvictionReasonCapacityReached)
			if err != nil {
				releaseInstructionRecords(records)
				return err
			}
			if record == nil {
				continue
			}
			records = append(records, record)
		}
	}
	if len(records) == 0 {
		return nil
	}
	// Relation expansion would serialize the whole function body: every body
	// instruction is still resident at this point. The skeleton roots are the
	// only rows a declaration references on its own.
	if err := s.saveInstructionPersistRecordsWithOptions(records, false); err != nil {
		return err
	}
	progName := ""
	if s.program != nil {
		progName = s.program.GetProgramName()
	}
	log.Infof("[ssa-instruction-checkpoint] program=%s functions=%d rows=%d final=%v cost=%v",
		progName, len(pending), len(records), final, time.Since(started))
	return nil
}

// markFunctionsCheckpointed records declarations whose last state the final
// close must upsert, including ones another saver already wrote as a relation.
func (s *instructionStore) markFunctionsCheckpointed(ids []int64) {
	if s == nil || len(ids) == 0 {
		return
	}
	s.checkpointedFunctionsMu.Lock()
	defer s.checkpointedFunctionsMu.Unlock()
	if s.checkpointedFunctions == nil {
		s.checkpointedFunctions = make(map[int64]struct{}, len(ids))
	}
	for _, id := range ids {
		s.checkpointedFunctions[id] = struct{}{}
	}
}

func (s *instructionStore) releaseSavedAnonymousInstruction(id int64, inst Instruction) {
	if shouldKeepCompileUnitBoundaryResident(inst) || shouldDelayInstructionEviction(inst) || !s.isPersisted(id) {
		return
	}
	// Scopes keep concrete named values during lazy and cross-unit builds.
	// Anonymous constants, undefineds and objects have ID-based relations;
	// they need no permanent residency once saved. Late setters requeue self.
	if value, ok := inst.(interface{ getAnValue() *anValue }); ok {
		if variables := value.getAnValue().getVariablesMap(); variables != nil && variables.Len() > 0 {
			return
		}
	}
	if s.residentCache.DeleteClean(id) {
		s.residentReleased.Inc()
	}
}

func (s *instructionStore) Flush(onComplete ...func()) {
	if s == nil || s.mode != ProgramCacheDBWrite {
		return
	}
	var callback func()
	if len(onComplete) > 0 {
		callback = onComplete[0]
	}
	s.flushRequests.Add(1)
	switch {
	case s.writer != nil:
		// Always keep boundary instructions (Function, Parameter, FreeValue,
		// BasicBlock, ParameterMember, SideEffect, ExternLib) resident for
		// cross-unit resolution, regardless of compileUnitSplit. The old
		// non-split path (writer.Flush) evicted these boundary instructions
		// mid-compile, breaking cross-unit resolution and dramatically
		// reducing total instruction count (e.g. Hadoop: 5.1M -> 1.94M).
		s.flushCompileUnitWriter(callback)
	case s.residentCache != nil:
		if err := s.residentCache.Flush(false); err != nil {
			log.Errorf("flush resident instructions failed: %v", err)
		} else if callback != nil {
			callback()
		}
	}
}

// FlushSaver drains the async save pipeline (marshal→saver) without
// evicting new items from the resident cache. This ensures all pending
// DB writes complete before another store (e.g. typeStore) starts writing,
// preventing concurrent SQLite writes that can cause index corruption
// with PRAGMA synchronous=OFF under memory pressure.
func (s *instructionStore) FlushSaver() {
	if s == nil || s.mode != ProgramCacheDBWrite {
		return
	}
	if s.writer != nil {
		// Barrier waits for all pending async writes to complete
		_ = s.writer.Barrier()
	}
}

func (s *instructionStore) keepsUnitSideEffect(inst Instruction) bool {
	return s.holdUnitSideEffects.Load() && inst != nil && inst.GetOpcode() == SSAOpcodeSideEffect
}

// During an automatic unit build a completed library can trigger a spill
// while other libraries still own mutable values. An explicit flush outside
// this interval keeps its usual checkpoint semantics.
func (s *instructionStore) pendingUnitBody(inst Instruction) bool {
	return s.holdUnitSideEffects.Load() && shouldDelayInstructionEviction(inst)
}

// A reloaded instruction can acquire new edges after its first write.
func (s *instructionStore) persistedUnchanged(id int64, inst Instruction) bool {
	if !s.isPersisted(id) {
		return false
	}
	lz, ok := ToLazyInstruction(inst)
	return !ok || lz == nil || !lz.ShouldSave()
}

func (s *instructionStore) flushCompileUnitWriter(onComplete func()) {
	if s == nil || s.writer == nil {
		return
	}
	// Declarations are the rows a killed compile must not lose. Write the ones
	// that finished during this unit before the ordinary spill touches the
	// cache; the objects stay resident for cross-unit resolution.
	if err := s.checkpointFinishedFunctions(false); err != nil {
		log.Errorf("checkpoint finished functions before unit flush: %v", err)
	}
	// Incremental iteration via ForEach — no full map copy (GetAll).
	// On Hadoop with 5M instructions, GetAll allocates a 5M-entry map;
	// ForEach iterates without copying the underlying map.
	ids := make([]int64, 0, 1024)
	persistedResident := make([]int64, 0)
	s.writer.ForEach(func(id int64, inst Instruction) bool {
		// Body blocks spill only after their scopes were detached. The
		// flag is set by DetachFinishedFunctionBodyScopes before this flush.
		// An idle wave can flush a partial batch while later libraries
		// still own unfinished functions and lexical scopes.
		if s.pendingUnitBody(inst) || s.keepsUnitSideEffect(inst) || (shouldKeepCompileUnitBoundaryResident(inst) && !canSpillFinishedPrivateBlock(inst) && !canSpillFinishedFunctionMember(inst)) {
			return true // continue
		}
		// A later unit may read a persisted instruction. A clean row needs no
		// further writes, but keeping it resident until Close defeats the unit
		// memory boundary. Delete it only after its current save has settled.
		if s.persistedUnchanged(id, inst) {
			persistedResident = append(persistedResident, id)
			return true // continue
		}
		ids = append(ids, id)
		return true
	})
	for _, id := range persistedResident {
		s.writer.DeleteIfSettled(id)
	}
	// Consecutive IDs usually belong to the same file and refer to one
	// another. Keep them in the same SQLite transactions and let the
	// database insert into its identity index in key order.
	slices.Sort(ids)
	// Keep admission bounded for a large package. MarkDirtyAsync guarantees
	// each admitted key is queued even if it exceeds the TTL spill limit.
	// Earlier waves settle before we admit more, so the saver can release
	// those instructions without competing with millions of queued requests.
	const maxSpillQueue = 4 * maxInstructionFlushRows
	for len(ids) != 0 {
		n := min(len(ids), maxSpillQueue)
		wave := ids[:n]
		ids = ids[n:]
		for _, id := range wave {
			s.reserveID(id)
		}
		s.writer.MarkDirtyAsync(wave, utils.EvictionReasonCapacityReached)
		if len(ids) == 0 {
			s.writer.AsyncDrainKeysAndShrink(wave, onComplete)
			return
		}
		if err := s.writer.Barrier(); err != nil {
			log.Errorf("flush instruction spill wave: %v", err)
			return
		}
	}
}

func (s *instructionStore) GetAllResident() map[int64]Instruction {
	if s == nil {
		return nil
	}
	switch {
	case s.memPages != nil:
		out := make(map[int64]Instruction, s.memCountVal())
		s.memForEach(func(id int64, inst Instruction) bool {
			out[id] = inst
			return true
		})
		return out
	case s.writer != nil:
		return s.writer.GetAll()
	case s.reader != nil:
		return s.reader.GetAll()
	case s.resident != nil:
		return s.resident.GetAll()
	default:
		return nil
	}
}

// snapshotResident copies references without allocating a second hash table.
// Inspect instructions after releasing the cache lock: resolving an instruction
// can itself access the cache.
func (s *instructionStore) snapshotResident() []Instruction {
	if s == nil {
		return nil
	}
	var out []Instruction
	appendInst := func(_ int64, inst Instruction) bool {
		out = append(out, inst)
		return true
	}
	switch {
	case s.memPages != nil:
		out = make([]Instruction, 0, s.memCountVal())
		s.memForEach(func(_ int64, inst Instruction) bool {
			out = append(out, inst)
			return true
		})
	case s.writer != nil:
		s.writer.ForEach(appendInst)
	case s.reader != nil:
		s.reader.ForEach(appendInst)
	default:
		for _, inst := range s.GetAllResident() {
			out = append(out, inst)
		}
	}
	return out
}

func (s *instructionStore) DisableSpill() {
	if s == nil || s.writer == nil {
		return
	}
	s.writer.DisableSave()
}

func (s *instructionStore) EnableSpill() {
	if s == nil || s.writer == nil {
		return
	}
	s.writer.EnableSave()
}

func (s *instructionStore) IsSpillDisabled() bool {
	if s == nil || s.writer == nil {
		return false
	}
	return s.writer.IsSaveDisabled()
}

func (s *instructionStore) IsClosed() bool {
	if s == nil {
		return false
	}
	switch {
	case s.writer != nil:
		return s.writer.IsClosed()
	case s.reader != nil:
		return s.reader.IsClosed()
	default:
		return false
	}
}

// CloseWithoutSave releases the instruction writer's resident cache and
// async pipeline without persisting to DB. Safe to call after
// SaveToDatabase completed successfully.
func (s *instructionStore) CloseWithoutSave() {
	if s == nil {
		return
	}
	if s.writer != nil {
		s.writer.CloseWithoutSave()
		s.clearChangedAfterSnapshot()
	}
	if s.reader != nil {
		s.reader.CloseWithoutSave()
	}
	if s.residentCache != nil {
		s.residentCache.Discard()
		s.clearChangedAfterSnapshot()
		s.persistedIDsMu.Lock()
		s.residentFingerprints = nil
		s.persistedIDsMu.Unlock()
	}
	if s.residentReloads != nil {
		s.residentReloadsCloseOnce.Do(s.residentReloads.Close)
		s.residentReloads.DeleteAll()
	}
}

func (s *instructionStore) Stats() dbcache.CacheStats {
	if s == nil {
		return dbcache.CacheStats{}
	}
	switch {
	case s.memPages != nil:
		return dbcache.CacheStats{ResidentCount: s.memCountVal()}
	case s.writer != nil:
		return s.writer.Stats()
	case s.reader != nil:
		return dbcache.CacheStats{ResidentCount: s.reader.Count()}
	case s.resident != nil:
		return dbcache.CacheStats{ResidentCount: s.resident.Count()}
	default:
		return dbcache.CacheStats{}
	}
}

func (s *instructionStore) ModeName() string {
	if s == nil {
		return "none"
	}
	switch {
	case s.memPages != nil:
		return "resident"
	case s.writer != nil:
		return "writer"
	case s.reader != nil:
		return "reader"
	case s.flushResidentOnClose:
		return "resident-fast-path"
	case s.resident != nil:
		return "resident"
	default:
		return "none"
	}
}

// reserveID marks an ID as enqueued for persistence (in-flight).
func (s *instructionStore) reserveID(id int64) {
	if s == nil || id <= 0 {
		return
	}
	s.reservedIDsMu.Lock()
	s.reservedIDs[id] = struct{}{}
	s.reservedIDsMu.Unlock()
}

// isReserved returns true if the ID is currently in-flight.
func (s *instructionStore) isReserved(id int64) bool {
	if s == nil || id <= 0 {
		return false
	}
	s.reservedIDsMu.Lock()
	_, ok := s.reservedIDs[id]
	s.reservedIDsMu.Unlock()
	return ok
}

// unreserveID removes an ID from the reserved set.
func (s *instructionStore) unreserveID(id int64) {
	if s == nil || id <= 0 {
		return
	}
	s.reservedIDsMu.Lock()
	delete(s.reservedIDs, id)
	s.reservedIDsMu.Unlock()
}

// markPersisted records that an instruction ID has been persisted to the DB.
// Thread-safe. Idempotent.
func (s *instructionStore) markPersisted(id int64) bool {
	if s == nil || id <= 0 {
		return false
	}
	s.persistedIDsMu.Lock()
	if s.persistedIDLocked(id) {
		s.persistedIDsMu.Unlock()
		s.unreserveID(id)
		return false
	}
	s.setPersistedIDLocked(id)
	s.persistedIDsMu.Unlock()
	s.unreserveID(id)
	return true
}

// persistedIDLocked reports whether the id's bit is set. The caller holds
// persistedIDsMu.
func (s *instructionStore) persistedIDLocked(id int64) bool {
	word := int(id >> 6)
	if id <= 0 || word >= len(s.persistedIDs) {
		return false
	}
	return s.persistedIDs[word]&(uint64(1)<<uint(id&63)) != 0
}

// setPersistedIDLocked sets the id's bit, growing the bitmap in chunks so a
// program that only ever uses low ids does not pay for the highest one.
func (s *instructionStore) setPersistedIDLocked(id int64) {
	if id <= 0 {
		return
	}
	word := int(id >> 6)
	if word >= len(s.persistedIDs) {
		growth := word/64 + 1
		s.persistedIDs = append(s.persistedIDs, make([]uint64, growth*64)...)
	}
	// persistedCount is maintained by the persist pipeline (unique rows per
	// batch), not here, so marking a bit must not touch it.
	s.persistedIDs[word] |= uint64(1) << uint(id&63)
}

// isPersisted returns true if the instruction ID has already been persisted.
func (s *instructionStore) isPersisted(id int64) bool {
	if s == nil || id <= 0 {
		return false
	}
	s.persistedIDsMu.RLock()
	ok := s.persistedIDLocked(id)
	s.persistedIDsMu.RUnlock()
	return ok
}

// flushAllUnpersisted flushes ALL remaining resident instructions,
// including boundary instructions (Function, Parameter, BasicBlock, etc.)
// that flushCompileUnitWriter intentionally keeps resident during compile.
// This is the final close path — every instruction must be persisted.
// Still checks isPersisted to prevent duplicate INSERTs.
func (s *instructionStore) flushAllUnpersisted() {
	if s == nil || s.writer == nil {
		return
	}
	ids := make([]int64, 0, 1024)
	persistedStillResident := make([]int64, 0)
	s.writer.ForEach(func(id int64, inst Instruction) bool {
		if s.persistedUnchanged(id, inst) {
			// Already persisted but still in writer cache (re-added by Set
			// after FinishPersist deleted it). Delete it — no need to re-save.
			persistedStillResident = append(persistedStillResident, id)
			return true
		}
		ids = append(ids, id)
		return true
	})
	// Delete already-persisted items from writer cache
	for _, id := range persistedStillResident {
		s.writer.Delete(id)
	}
	if len(ids) == 0 {
		return
	}
	slices.Sort(ids)
	for _, id := range ids {
		s.reserveID(id)
	}
	s.writer.MarkDirty(ids, utils.EvictionReasonCapacityReached)
}

func (s *instructionStore) Close(progress func(int)) error {
	if s == nil {
		return nil
	}
	s.setProgress(progress)

	progName := ""
	if s.program != nil {
		progName = s.program.GetProgramName()
	}

	switch {
	case s.writer != nil:
		// Enter final-draining mode: bypass persistLimit so all remaining
		// instructions are accepted into the persist pipeline without
		// PersistRejected. Compile-time MarkDirty before this point still
		// respected the limit; only the final drain is exempt.
		s.writer.BeginFinalDrain()

		// Declarations checkpointed at a boundary were written before their
		// last relations arrived. Upsert their final state before the drain
		// deletes the resident objects.
		if err := s.checkpointFinishedFunctions(true); err != nil {
			log.Errorf("[ssa-instruction-checkpoint] program=%s final checkpoint failed: %v", progName, err)
		}

		// Bounded loop: continue flushing until no dirty items remain,
		// a hard error occurs, or maxPasses is exhausted. This replaces
		// the old fixed-two-pass approach that could not handle large
		// resident counts (>persistLimit).
		const maxPasses = 16
		var lastRemaining int
		for pass := 0; pass < maxPasses; pass++ {
			s.flushRequests.Add(1)
			s.flushAllUnpersisted()
			if err := s.writer.Barrier(); err != nil {
				log.Errorf("[ssa-instruction-store] program=%s Close: Barrier failed on pass %d: %v", progName, pass+1, err)
				return err
			}
			remaining := s.writer.Count()
			log.Infof("[ssa-instruction-store] program=%s Close: writer mode, pass %d/%d, remaining=%d", progName, pass+1, maxPasses, remaining)
			if remaining == 0 {
				break
			}
			// Check for saver failure — no point retrying if saves are failing
			if s.writer.IsClosed() {
				break
			}
			// If remaining hasn't changed, items may be stuck (e.g. shouldKeepResident
			// preventing eviction). Delete already-persisted items manually.
			if remaining == lastRemaining {
				// No progress — try deleting persisted-but-still-resident items
				s.flushAllUnpersisted() // re-check and delete persisted items
				remaining = s.writer.Count()
				if remaining == lastRemaining {
					err := utils.Errorf("program=%s Close: %d instructions still resident after %d passes — no progress, data may be lost", progName, remaining, pass+1)
					log.Errorf("[ssa-instruction-store] %v", err)
					return err
				}
			}
			lastRemaining = remaining
		}
		remaining := s.writer.Count()
		if remaining > 0 {
			err := utils.Errorf("program=%s Close: %d instructions still resident after final drain — data may be lost", progName, remaining)
			log.Errorf("[ssa-instruction-store] %v", err)
			return err
		}
		if err := s.flushChangedAfterSnapshot(); err != nil {
			return err
		}
		// All instructions persisted — safe to close without save.
		s.writer.CloseWithoutSave()
		// The reload memo owns a cache with two background workers. It is only
		// needed while the store answers reads out of memory; once every row is
		// in the database a reload goes back to the table, so close it here.
		// CloseWithoutSave is not the only exit: a normal compile finishes
		// through this branch, and leaving the cache open leaked two goroutines
		// per compiled program.
		s.residentReloadsCloseOnce.Do(func() {
			if s.residentReloads != nil {
				s.residentReloads.Close()
			}
		})
		log.Infof("[ssa-instruction-store] program=%s Close: writer closed, persisted=%d", progName, s.persistedCount.Load())
	case s.residentCache != nil:
		log.Infof("[ssa-instruction-store] program=%s Close: residentCache mode, count=%d", progName, s.residentCache.Count())
		s.flushRequests.Add(1)
		// Flush(true) visits only dirty keys, saving new or changed IR,
		// and keeps the instructions resident
		// so the Program stays queryable for compile+scan reuse. Do NOT
		// call Close() — that would Clear() the resident map and break
		// query rules that depend on resident instructions (Risk=0 regression).
		if err := s.residentCache.Flush(true); err != nil {
			return err
		}
	}
	s.clearChangedAfterSnapshot()
	return s.removePublishedRows()
}

// A loop placeholder can fold to another placeholder. Resolve the chain
// once at the writer barrier, without keeping the IR resident or depending
// on map iteration order. A zero destination denotes an actual deletion.
func (s *instructionStore) finalReplacements() (map[int64]int64, error) {
	s.removedIDs.mu.RLock()
	links := maps.Clone(s.removedIDs.entries)
	s.removedIDs.mu.RUnlock()
	var path []int64
	for id, dest := range links {
		path = path[:0]
		for {
			next, ok := links[dest]
			if !ok {
				break
			}
			if dest == id || next == dest {
				return nil, utils.Errorf("cyclic SSA replacement at instruction %d", dest)
			}
			path = append(path, dest)
			links[dest] = dest // a second visit on this path is a cycle
			dest = next
		}
		links[id] = dest
		for _, step := range path {
			links[step] = dest
		}
	}
	return links, nil
}

// Called only after the final writer barrier. Auxiliary writers can
// publish references independently of the instruction saver.
func (s *instructionStore) removePublishedRows() error {
	if s.mode != ProgramCacheDBWrite {
		return nil
	}
	targets, err := s.finalReplacements()
	if err != nil || len(targets) == 0 {
		return err
	}
	var published []int64
	s.persistedIDsMu.RLock()
	for id := range targets {
		if s.persistedIDLocked(id) {
			published = append(published, id)
		}
	}
	s.persistedIDsMu.RUnlock()
	slices.Sort(published)
	if err := ssadb.RemapProgramInstructionRows(s.db, s.program.GetProgramName(), targets, published); err != nil {
		return err
	}
	s.persistedIDsMu.Lock()
	defer s.persistedIDsMu.Unlock()
	for _, id := range published {
		s.persistedIDs[id>>6] &^= uint64(1) << uint(id&63)
	}
	s.persistedCount.Sub(int64(len(published)))
	return nil
}

// marshalResidentRecord is the marshal callback for the adaptive fast-path
// residentCache. It turns an instruction into a persist record for the close
// flush (EvictionReasonDeleted). ok=false means the item has no DB row to
// write (e.g. an empty instruction) and is silently skipped; err is a marshal
// failure to accumulate and return. Only dirty keys reach this callback.
// Fingerprints filter no-op setter calls; new IDs INSERT and changed IDs UPSERT.
func (s *instructionStore) marshalResidentRecord(inst Instruction, _ bool) (*instructionPersistRecord, bool, error) {
	irCode, err := s.marshalIrCodeWithReason(inst, utils.EvictionReasonDeleted)
	if err != nil {
		log.Errorf("marshal ir code failed: %v", err)
		return nil, false, err
	}
	if irCode == nil {
		// marshalIrCodeWithReason already released the pool IrCode
		return nil, false, nil
	}
	fingerprint, err := irCodePersistenceFingerprint(irCode)
	if err != nil {
		releaseIrCode(irCode)
		return nil, false, err
	}
	s.persistedIDsMu.RLock()
	previous, saved := s.residentFingerprints.get(inst.GetId())
	s.persistedIDsMu.RUnlock()
	if saved && previous == fingerprint {
		releaseIrCode(irCode)
		s.unchangedSkipped.Inc()
		return nil, false, nil
	}
	return &instructionPersistRecord{
		IrCode:         irCode,
		Opcode:         inst.GetOpcode(),
		Reason:         utils.EvictionReasonDeleted,
		UpdateExisting: s.isPersisted(inst.GetId()),
		CodeID:         inst.GetId(),
		Fingerprint:    fingerprint,
	}, true, nil
}

func (s *instructionStore) PreloadByIDsFast(ids []int64) {
	if s == nil || s.mode != ProgramCacheDBRead || s.program == nil || s.reader == nil || len(ids) == 0 {
		return
	}
	var missing []int64
	for _, id := range ids {
		if id > 0 {
			if _, ok := s.reader.GetResident(id); !ok {
				missing = append(missing, id)
			}
		}
	}
	if len(missing) == 0 {
		return
	}
	db := s.db
	ssadb.PreloadIrCodesByIdsFast(db, s.program.Name, missing)
	// Read mode only reaches this function. Failure leaves per-variable fallback intact.
	_ = ssadb.PreloadOffsetsByValueIDsForRead(db, applicationProgramName(s.program), missing)
	cache := ssadb.GetIrCodeCacheForDB(db, s.program.Name)
	for _, id := range missing {
		if _, ok := s.reader.GetResident(id); ok {
			continue
		}
		if ir, ok := cache.Get(id); ok {
			if inst, err := NewLazyInstructionFromIrCode(ir, s.program); err == nil {
				s.Set(inst)
			}
		}
	}
}

func (s *instructionStore) preloadReadRows(ids []int64) {
	if s == nil || s.reader == nil || len(ids) < 8 {
		return
	}
	var missing []int64
	for _, id := range ids {
		if id > 0 {
			if _, resident := s.reader.PeekResident(id); !resident {
				missing = append(missing, id)
			}
		}
	}
	if len(missing) >= 2 {
		ssadb.PreloadIrCodesByIdsFast(s.db, s.program.Name, missing)
	}
}

func (s *instructionStore) readRow(ir *ssadb.IrCode, prog *Program) (Instruction, error) {
	if s.reader == nil {
		return NewLazyInstructionFromIrCode(ir, prog)
	}
	if inst, ok := s.reader.GetResident(ir.CodeID); ok {
		return inst, nil
	}
	s.readRowsMu.Lock()
	defer s.readRowsMu.Unlock()
	if inst, ok := s.reader.GetResident(ir.CodeID); ok {
		return inst, nil
	}
	inst, err := NewLazyInstructionFromIrCode(ir, prog)
	if err == nil {
		s.reader.Set(ir.CodeID, inst)
	}
	return inst, err
}

func (s *instructionStore) loadInstruction(id int64) (Instruction, error) {
	start := time.Now()
	var inst Instruction
	var err error
	if s.residentCache != nil {
		// This store owns a bounded reload cache. Avoid also retaining every
		// fetched row in the global 100,000-entry raw-IR cache.
		row := ssadb.GetIrCodeItemById(s.db, s.program.GetProgramName(), id)
		if row == nil {
			return nil, utils.Errorf("IR %d not found", id)
		}
		owner := s.program
		// Library instructions share the application's store. Their function
		// remains resident and retains the original package/build context.
		// Reconstructing every value on the application changes cross-unit
		// member resolution while compilation is still in progress.
		if function, exists := s.resident.Get(row.CurrentFunction); exists {
			if fn, ok := function.(*Function); ok && fn.GetProgram() != nil {
				owner = fn.GetProgram()
			}
		}
		inst, err = NewLazyInstructionFromIrCode(row, owner)
	} else {
		inst, err = NewLazyInstruction(s.program, id)
	}
	if err != nil {
		return nil, err
	}
	if instructionCacheEventDebugEnabled() {
		log.Debugf("[ssa-ir-cache] reload: program=%s id=%d opcode=%s cost=%s",
			s.program.GetProgramName(), id, inst.GetOpcode().String(), time.Since(start),
		)
	}
	if instructionReloadStackDebugEnabled() {
		log.Warnf("[ssa-ir-cache-reload] program=%s id=%d opcode=%s cost=%s",
			s.program.GetProgramName(), id, inst.GetOpcode().String(), time.Since(start),
		)
		utils.PrintCurrentGoroutineRuntimeStack()
	}
	return inst, nil
}

func (s *instructionStore) marshalInstructionRecord(inst Instruction, reason utils.EvictionReason) (*instructionPersistRecord, error) {
	irCode, err := s.marshalIrCodeWithReason(inst, reason)
	if err != nil {
		return nil, err
	}
	if irCode == nil {
		return nil, nil
	}

	updateExisting := false
	if lz, ok := ToLazyInstruction(inst); ok && lz != nil {
		// Dirty lazy instructions already have a DB row keyed by
		// (program_name, code_id), so eviction must update that row instead of
		// inserting a second copy.
		updateExisting = lz.ShouldSave()
	}
	updateExisting = updateExisting || s.isPersisted(inst.GetId())

	return &instructionPersistRecord{
		IrCode:         irCode,
		Opcode:         inst.GetOpcode(),
		Reason:         reason,
		UpdateExisting: updateExisting,
		CodeID:         inst.GetId(),
	}, nil
}

func errCloseFlushNotPersisted(inst Instruction) error {
	return utils.Errorf("close flush: instruction id=%d opcode=%s not marshaled and not found in database",
		inst.GetId(), inst.GetOpcode())
}

func (s *instructionStore) instructionExistsInDB(id int64) bool {
	if s == nil || s.db == nil || s.program == nil || id <= 0 {
		return false
	}
	return ssadb.ExistsIrCodeById(s.db, s.program.Name, id)
}

func (s *instructionStore) acknowledgeCloseFlushIfPersisted(inst Instruction) bool {
	if !s.instructionExistsInDB(inst.GetId()) {
		return false
	}
	s.notifyProgress(1)
	return true
}

// walkInstructionRecords writes bounded row batches. Only IDs and eviction
// reasons are queued while traversing relations, so a large object graph
// cannot accumulate serialized neighbors ahead of the writer.
func (s *instructionStore) walkInstructionRecords(
	roots []*instructionPersistRecord,
	write func([]*instructionPersistRecord) error,
) error {
	return s.walkInstructionRecordsWithOptions(roots, true, write)
}

func (s *instructionStore) walkInstructionRecordsWithOptions(
	roots []*instructionPersistRecord,
	expandRelations bool,
	write func([]*instructionPersistRecord) error,
) error {
	type relation struct {
		id     int64
		reason utils.EvictionReason
	}
	seen := make(map[int64]struct{}, len(roots))
	for _, record := range roots {
		seen[record.CodeID] = struct{}{}
	}

	var pending []relation
	limit := min(max(1, s.flushRowLimit), maxInstructionFlushRows)
	batch := make([]*instructionPersistRecord, 0, min(len(roots)+16, limit))
	var owned []*ssadb.IrCode
	bytes := 0
	releaseRelated := func() {
		for _, ir := range owned {
			releaseIrCode(ir)
		}
		clear(owned)
		owned = owned[:0]
	}
	defer releaseRelated()
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		err := write(batch)
		releaseRelated()
		clear(batch)
		batch = batch[:0]
		bytes = 0
		return err
	}
	appendRecord := func(record *instructionPersistRecord, related bool) error {
		size := instructionRecordBytes(record)
		if len(batch) != 0 && bytes+size > largeProjectInstructionByteBudget {
			if err := flush(); err != nil {
				if related {
					releaseIrCode(record.IrCode)
				}
				return err
			}
		}
		batch = append(batch, record)
		bytes += size
		if related {
			owned = append(owned, record.IrCode)
		}
		if s.writer != nil && expandRelations {
			for _, id := range relationInstructionIDs(record.IrCode) {
				// A queued neighbor will publish its own snapshot. Expanding
				// it here would serialize it twice while draining a compile unit.
				if _, known := seen[id]; known || s.isPersisted(id) || s.writer.HasPendingKey(id) {
					continue
				}
				seen[id] = struct{}{}
				pending = append(pending, relation{id, record.Reason})
			}
		}
		if len(batch) == limit || bytes >= largeProjectInstructionByteBudget {
			return flush()
		}
		return nil
	}
	for _, record := range roots {
		if err := appendRecord(record, false); err != nil {
			return err
		}
	}

	progName := applicationProgramName(s.program)
	for len(pending) != 0 {
		next := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		// Peek keeps an explicit in-flight save eligible to evict the item.
		linked, ok := s.writer.PeekResident(next.id)
		if !ok || utils.IsNil(linked) {
			continue
		}
		// Function and namespace declarations can acquire callers or members
		// from later packages. Save them with their final relations at close.
		// A user in an earlier unit may already be complete while the
		// linked value still belongs to a body under construction.
		if keepUntilCompileEnd(linked) || s.pendingUnitBody(linked) {
			continue
		}
		ir, err := marshalIrCode(linked)
		if err != nil {
			return err
		}
		if ir == nil {
			continue
		}
		if progName != "" && progName != ir.ProgramName {
			if kind, text, ok := irCodeConstText(linked); ok {
				ir.ConstID = ssadb.InternIrConst(progName, kind, text)
			}
			ir.ProgramName = progName
		}
		record := &instructionPersistRecord{IrCode: ir, Opcode: linked.GetOpcode(), Reason: next.reason, CodeID: next.id}
		if err := appendRecord(record, true); err != nil {
			return err
		}
	}
	return flush()
}

func instructionRecordBytes(rec *instructionPersistRecord) int {
	if rec == nil || rec.IrCode == nil {
		return 1
	}
	ir := rec.IrCode
	n := 512 + len(ir.ProgramName) + len(ir.OpcodeName) + len(ir.OpcodeOperator) +
		len(ir.Name) + len(ir.VerboseName) + len(ir.ShortVerboseName) +
		len(ir.String) + len(ir.ReadableName) + len(ir.ReadableNameShort) +
		len(ir.ExtraInformation)
	n += 8 * (len(ir.FormalArgs) + len(ir.FreeValues) + len(ir.MemberCallArgs) +
		len(ir.SideEffects) + len(ir.ReturnCodes) + len(ir.CodeBlocks) +
		len(ir.ChildrenFunction) + len(ir.PredBlock) + len(ir.SuccBlock) +
		len(ir.Phis) + len(ir.Users) + len(ir.Occulatation) + len(ir.MaskedCodes) + len(ir.Pointer))
	n += 16 * (len(ir.ObjectMemberPairs) + len(ir.ObjectMembers) + len(ir.ObjectOwnerPairs))
	for _, name := range ir.Variable {
		n += 16 + len(name)
	}
	return n
}

func (s *instructionStore) saveInstructionPersistRecords(records []*instructionPersistRecord) error {
	return s.saveInstructionPersistRecordsWithOptions(records, true)
}

// saveInstructionPersistRecordsWithOptions writes persist records.
// expandRelations snapshots resident neighbors through the relation graph; a
// boundary checkpoint disables it because every body instruction is still
// resident and must not be serialized with the declaration.
func (s *instructionStore) saveInstructionPersistRecordsWithOptions(records []*instructionPersistRecord, expandRelations bool) error {
	// Every writer (async saver, boundary checkpoint, close drain) goes through
	// this function. Holding the lock across the check/write/markPersisted
	// sequence makes a record's INSERT-or-upsert decision consistent with the
	// rows another writer already committed.
	s.persistWriteMu.Lock()
	defer s.persistWriteMu.Unlock()

	// Explicit roots win over relation-only snapshots. For duplicates within
	// the input, prefer the explicit update over the insert snapshot.
	roots := make([]*instructionPersistRecord, 0, len(records))
	rootIndex := make(map[int64]int, len(records))
	for _, record := range records {
		if record == nil || record.IrCode == nil || (!record.UpdateExisting && s.isPersisted(record.CodeID)) {
			continue
		}
		if i, ok := rootIndex[record.CodeID]; ok {
			if record.UpdateExisting && !roots[i].UpdateExisting {
				roots[i] = record
			}
			continue
		}
		rootIndex[record.CodeID] = len(roots)
		roots = append(roots, record)
	}
	if len(roots) == 0 {
		releaseInstructionRecords(records)
		return nil
	}

	committed := make([]int64, 0, len(roots))
	writeBatch := func(batch []*instructionPersistRecord, upsertAll bool) error {
		return ssadb.WithIrCodeTransaction(s.db, func(tx *gorm.DB) error {
			inserts := make([]*ssadb.IrCode, 0, len(batch))
			var updates []*ssadb.IrCode
			for _, record := range batch {
				if record == nil || record.IrCode == nil {
					continue
				}
				_, retry := s.incompleteWriteIDs[record.CodeID]
				if upsertAll || record.UpdateExisting || retry {
					updates = append(updates, record.IrCode)
				} else {
					inserts = append(inserts, record.IrCode)
				}
			}
			if err := ssadb.SaveIrCodeBatch(tx, updates); err != nil {
				return err
			}
			return ssadb.InsertIrCodes(tx, inserts, saveIrCodeInsertBatchSize)
		})
	}
	saveStep := func() error {
		return s.walkInstructionRecordsWithOptions(roots, expandRelations, func(batch []*instructionPersistRecord) error {
			start := time.Now()
			err := writeBatch(batch, false)
			if err != nil && isIrCodeDuplicateKeyError(err) {
				// Another writer published one of these rows between the
				// marshal-time existence check and the INSERT: a relation
				// expansion or a boundary checkpoint. INSERT cannot express
				// "already there", so replay the batch as upserts instead of
				// losing the whole compile to the UNIQUE index.
				s.duplicateInsertRetries.Inc()
				log.Warnf("[ssa-instruction-save] duplicate IR row for program=%s records=%d, retrying as upsert: %v",
					applicationProgramName(s.program), len(batch), err)
				err = writeBatch(batch, true)
			}
			if err != nil {
				return err
			}
			for _, record := range batch {
				// A compile-time reload can have cached the pre-update row.
				// Invalidate only after its transaction commits.
				if record.UpdateExisting {
					ssadb.GetIrCodeCacheForDB(s.db, record.IrCode.ProgramName).Delete(record.CodeID)
				}
				committed = append(committed, record.CodeID)
			}
			s.logInstructionBatch(batch, time.Since(start))
			return nil
		})
	}
	saveErr := s.program.DiagnosticsTrackErr("ssa.Database.SaveIrCodeBatch", saveStep)
	if saveErr != nil {
		if len(committed) != 0 && s.incompleteWriteIDs == nil {
			s.incompleteWriteIDs = make(map[int64]struct{}, len(committed))
		}
		for _, id := range committed {
			s.incompleteWriteIDs[id] = struct{}{}
		}
		for _, record := range roots {
			s.unreserveID(record.CodeID)
		}
		return saveErr
	}

	if s.residentFingerprints != nil {
		s.persistedIDsMu.Lock()
		for _, record := range roots {
			s.residentFingerprints.set(record.CodeID, record.Fingerprint)
		}
		s.persistedIDsMu.Unlock()
	}
	// Only settle the roots and their neighbors after every continuation
	// commits. Failed graphs are walked again so no edge is skipped on retry.
	uniquePersisted := int64(0)
	for _, id := range committed {
		delete(s.incompleteWriteIDs, id)
		if s.markPersisted(id) {
			uniquePersisted++
		}
	}
	recordCount := len(committed)
	s.persistEnqueued.Add(int64(recordCount))
	s.persistCompleted.Add(int64(recordCount))
	s.writeOperations.Add(int64(recordCount))
	s.persistedCount.Add(uniquePersisted)
	s.notifyProgress(recordCount)
	releaseInstructionRecords(records)
	return nil
}

func (s *instructionStore) logInstructionBatch(records []*instructionPersistRecord, cost time.Duration) {
	batchNum := s.batchSaveCount.Add(1)
	if batchNum%100 == 0 || len(records) > 1000 {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		progName := ""
		if s.program != nil {
			progName = s.program.GetProgramName()
		}
		log.Infof("[ssa-instruction-save] program=%s batch=%d records=%d persisted=%d cost=%v heapAlloc=%.1fMB heapObjects=%d",
			progName, batchNum, len(records), s.persistedCount.Load(), cost, float64(ms.Alloc)/1024/1024, ms.HeapObjects)
	}
	if instructionCacheEventDebugEnabled() {
		programName := ""
		if s.program != nil {
			programName = s.program.GetProgramName()
		}
		for _, record := range records {
			action := "save"
			if record.UpdateExisting {
				action = "upsert"
			}
			log.Debugf("[ssa-ir-cache] %s: program=%s id=%d opcode=%s reason=%s cost=%s",
				action, programName, record.CodeID, record.Opcode.String(), evictionReasonName(record.Reason), cost/time.Duration(len(records)))
		}
	}
}

// isIrCodeDuplicateKeyError reports a duplicate (program_name, code_id) write.
// The existence check happens when the record is marshaled; between that check
// and the INSERT, a relation expansion or a boundary checkpoint can publish the
// same row. The batch then has to be replayed as upserts.
func isIrCodeDuplicateKeyError(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "unique constraint failed") ||
		strings.Contains(text, "duplicate entry") ||
		strings.Contains(text, "duplicate key value violates unique constraint")
}

func releaseInstructionRecords(records []*instructionPersistRecord) {
	for _, record := range records {
		if record != nil && record.IrCode != nil {
			releaseIrCode(record.IrCode)
			record.IrCode = nil
		}
	}
}

func (s *instructionStore) setProgress(fn func(int)) {
	s.progressMu.Lock()
	defer s.progressMu.Unlock()
	if fn == nil {
		s.progressFn = func(int) {}
		return
	}
	s.progressFn = fn
}

func (s *instructionStore) notifyProgress(size int) {
	s.progressMu.RLock()
	fn := s.progressFn
	s.progressMu.RUnlock()
	if fn != nil {
		fn(size)
	}
}

func instructionLocationIDs(inst Instruction) (funcID, blockID int64) {
	if utils.IsNil(inst) {
		return 0, 0
	}
	if inst.GetOpcode() == SSAOpcodeBasicBlock && inst.GetId() > 0 {
		if lz, ok := ToLazyInstruction(inst); ok && lz != nil && lz.ir != nil {
			return lz.ir.CurrentFunction, inst.GetId()
		}
		if inner := inst.getAnInstruction(); inner != nil {
			funcID = inner.funcId
			if fun := inner.GetCachedFunc(); funcID <= 0 && fun != nil {
				funcID = fun.GetId()
			}
		}
		return funcID, inst.GetId()
	}
	if lz, ok := ToLazyInstruction(inst); ok && lz != nil && lz.ir != nil {
		return lz.ir.CurrentFunction, lz.ir.CurrentBlock
	}
	if inner := inst.getAnInstruction(); inner != nil {
		return inner.funcId, inner.blockId
	}
	return 0, 0
}

func marshalIrCode(inst Instruction) (*ssadb.IrCode, error) {
	ret := acquireIrCode()
	ret.ProgramName = inst.GetProgramName()
	ret.CodeID = inst.GetId()
	if !marshalInstruction(inst, ret, 0) {
		releaseIrCode(ret)
		return nil, nil
	}
	return ret, nil
}

func (s *instructionStore) marshalIrCodeWithReason(inst Instruction, reason utils.EvictionReason) (*ssadb.IrCode, error) {
	ret := acquireIrCode()
	ret.ProgramName = inst.GetProgramName()
	ret.CodeID = inst.GetId()
	if marshalInstruction(inst, ret, reason) {
		return ret, nil
	}
	releaseIrCode(ret)

	if reason == utils.EvictionReasonDeleted {
		if s.acknowledgeCloseFlushIfPersisted(inst) {
			return nil, nil
		}
		return nil, errCloseFlushNotPersisted(inst)
	}
	return nil, nil
}

func evictionReasonName(reason utils.EvictionReason) string {
	switch reason {
	case utils.EvictionReasonDeleted:
		return "deleted"
	case utils.EvictionReasonCapacityReached:
		return "capacity"
	case utils.EvictionReasonExpired:
		return "expired"
	default:
		return "unknown"
	}
}

func (s *instructionStore) PersistedCount() int64 {
	if s == nil {
		return 0
	}
	return s.persistedCount.Load()
}

type InstructionPersistStats struct {
	Requests         int64
	Enqueued         int64
	Completed        int64
	WriteOperations  int64
	UniquePersisted  int64
	Resident         int64
	RemainingDirty   int64
	Pending          int64
	BatchCount       int64
	UnchangedSkipped int64
	ResidentReleased int64
}

func (s *instructionStore) PersistenceStats() InstructionPersistStats {
	if s == nil {
		return InstructionPersistStats{}
	}
	stats := InstructionPersistStats{
		Requests:         s.flushRequests.Load(),
		Enqueued:         s.persistEnqueued.Load(),
		Completed:        s.persistCompleted.Load(),
		WriteOperations:  s.writeOperations.Load(),
		UniquePersisted:  s.persistedCount.Load(),
		BatchCount:       s.batchSaveCount.Load(),
		UnchangedSkipped: s.unchangedSkipped.Load(),
		ResidentReleased: s.residentReleased.Load(),
	}
	switch {
	case s.writer != nil:
		cacheStats := s.writer.Stats()
		stats.Pending = cacheStats.Saver.Pending
		s.writer.ForEach(func(id int64, _ Instruction) bool {
			stats.Resident++
			if !s.isPersisted(id) {
				stats.RemainingDirty++
			}
			return true
		})
	case s.residentCache != nil:
		stats.Resident = int64(s.residentCache.Count())
		stats.RemainingDirty = int64(s.residentCache.DirtyCount())
	case s.reader != nil:
		stats.Resident = int64(s.reader.Count())
	case s.memPages != nil:
		stats.Resident = int64(s.memCountVal())
		stats.RemainingDirty = stats.Resident
	case s.resident != nil:
		stats.Resident = int64(s.resident.Count())
		stats.RemainingDirty = stats.Resident
	}
	// Persisted IDs and resident IDs are not disjoint: a later unit can
	// reload an already-saved value. Subtracting their aggregate counts
	// double-counted clean entries and could hide genuinely dirty new ones.
	return stats
}

func (c *ProgramCache) InstructionPersistedCount() int {
	if c == nil {
		return 0
	}
	if c.instructions == nil {
		return int(c.cleanedPersistedCount)
	}
	return int(c.instructions.PersistedCount())
}

func (s *instructionStore) memSet(id int64, inst Instruction) {
	if utils.IsNil(inst) {
		return
	}
	if s.hasOpcodeIndex.Load() {
		s.opcodeMu.Lock()
		s.opcodeIndex = nil
		s.hasOpcodeIndex.Store(false)
		s.opcodeMu.Unlock()
	}
	s.memMu.Lock()
	defer s.memMu.Unlock()
	if id > 0 && id < memInstMaxDense {
		pIdx := id >> memInstPageShift
		off := id & memInstPageMask
		page := s.memPages[pIdx].Load()
		if page == nil {
			page = new(memInstPage)
			s.memPages[pIdx].Store(page)
		}
		if page.slots[off].Load() == nil {
			s.memCount++
		}
		bit := uint64(1) << uint(off&63)
		if page.used[off>>6]&bit == 0 {
			page.used[off>>6] |= bit
			page.initial[off] = inst
			page.slots[off].Store(&page.initial[off])
		} else {
			box := new(Instruction)
			*box = inst
			page.slots[off].Store(box)
		}
		return
	}
	if s.memSparse == nil {
		s.memSparse = make(map[int64]Instruction)
	}
	if _, exists := s.memSparse[id]; !exists {
		s.memCount++
	}
	s.memSparse[id] = inst
	s.memHasSparse.Store(true)
}

func (s *instructionStore) memGet(id int64) (Instruction, bool) {
	if id > 0 && id < memInstMaxDense {
		if page := s.memPages[id>>memInstPageShift].Load(); page != nil {
			if box := page.slots[id&memInstPageMask].Load(); box != nil {
				inst := *box
				return inst, inst != nil
			}
		}
		return nil, false
	}
	if s.memHasSparse.Load() {
		s.memMu.RLock()
		inst, ok := s.memSparse[id]
		s.memMu.RUnlock()
		return inst, ok && inst != nil
	}
	return nil, false
}

func (s *instructionStore) memDelete(id int64) {
	if s.hasOpcodeIndex.Load() {
		s.opcodeMu.Lock()
		s.opcodeIndex = nil
		s.hasOpcodeIndex.Store(false)
		s.opcodeMu.Unlock()
	}
	s.memMu.Lock()
	defer s.memMu.Unlock()
	if id > 0 && id < memInstMaxDense {
		if page := s.memPages[id>>memInstPageShift].Load(); page != nil {
			if page.slots[id&memInstPageMask].Swap(nil) != nil {
				s.memCount--
			}
		}
		return
	}
	if s.memSparse != nil {
		if _, ok := s.memSparse[id]; ok {
			delete(s.memSparse, id)
			s.memCount--
		}
	}
}

func (s *instructionStore) memCountVal() int {
	s.memMu.RLock()
	n := s.memCount
	s.memMu.RUnlock()
	return n
}

func (s *instructionStore) memForEach(fn func(int64, Instruction) bool) {
	for pIdx := 0; pIdx < memInstMaxPages; pIdx++ {
		page := s.memPages[pIdx].Load()
		if page == nil {
			continue
		}
		base := int64(pIdx) << memInstPageShift
		for off := 0; off < memInstPageSize; off++ {
			if box := page.slots[off].Load(); box != nil {
				inst := *box
				if !utils.IsNil(inst) {
					if !fn(base|int64(off), inst) {
						return
					}
				}
			}
		}
	}
	if s.memHasSparse.Load() {
		type sparseEntry struct {
			id   int64
			inst Instruction
		}
		s.memMu.RLock()
		entries := make([]sparseEntry, 0, len(s.memSparse))
		for id, inst := range s.memSparse {
			if !utils.IsNil(inst) {
				entries = append(entries, sparseEntry{id: id, inst: inst})
			}
		}
		s.memMu.RUnlock()
		for _, e := range entries {
			if !fn(e.id, e.inst) {
				return
			}
		}
	}
}

func (c *ProgramCache) InstructionCacheMode() string {
	if c == nil || c.instructions == nil {
		return "none"
	}
	return c.instructions.ModeName()
}

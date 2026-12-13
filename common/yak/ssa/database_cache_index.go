package ssa

import (
	"github.com/yaklang/gorm"

	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/utils"

	"github.com/yaklang/yaklang/common/utils/dbcache"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const (
	IndexSaveSize = 2000
)

type indexStore struct {
	mode    ProgramCacheKind
	program *Program
	db      *gorm.DB

	variable *utils.SafeMapWithKey[string, []int64]
	member   *utils.SafeMapWithKey[string, []int64]
	class    *utils.SafeMapWithKey[string, []int64]
	consts   *utils.SafeMapWithKey[string, []int64]
	// residentKeys is a plain map guarded by residentMu. It already shares that
	// lock with every index mutation, so a second locking wrapper only added
	// overhead — and it made "was this id ever indexed?" a two-step check.
	residentKeys map[residentIndexKey]struct{}
	residentMu   sync.Mutex
	indexSaved   *utils.SafeMapWithKey[indexRelationshipKey, struct{}]

	indexSaver  *dbcache.Save[*ssadb.IrIndex]
	offsetSaver *dbcache.Save[*ssadb.IrOffset]

	// offsetSaved deduplicates offset rows by composite key
	// (value_id + file_hash + start_offset + end_offset + variable_name). Without this,
	// compile-unit split cross-unit resolution visits the same instruction
	// from the same file editor multiple times, creating truly identical
	// offset rows. Different ranges for the same value_id (e.g. instruction
	// appearing in different files) are legitimate and are NOT deduped.
	offsetSaved *utils.SafeMapWithKey[offsetLocationKey, struct{}]
}

func newIndexStore(cfg *ssaconfig.Config, prog *Program, mode ProgramCacheKind, db *gorm.DB, saveSize int) *indexStore {
	saveSize = resolveAuxiliarySaveSize(cfg, saveSize)
	store := &indexStore{
		mode:         mode,
		program:      prog,
		db:           db,
		variable:     utils.NewSafeMapWithKey[string, []int64](),
		member:       utils.NewSafeMapWithKey[string, []int64](),
		class:        utils.NewSafeMapWithKey[string, []int64](),
		consts:       utils.NewSafeMapWithKey[string, []int64](),
		residentKeys: make(map[residentIndexKey]struct{}),
		indexSaved:   utils.NewSafeMapWithKey[indexRelationshipKey, struct{}](),
		offsetSaved:  utils.NewSafeMapWithKey[offsetLocationKey, struct{}](),
	}
	if mode != ProgramCacheDBWrite || db == nil {
		return store
	}

	saverOpts := []dbcache.Option{
		dbcache.WithSaveSize(saveSize),
		dbcache.WithSaveTimeout(saveTime),
		dbcache.WithMaxQueued(int64(max(saveSize*32, 65536))),
	}
	if cfg != nil && cfg.GetContext() != nil {
		saverOpts = append(saverOpts, dbcache.WithContext(cfg.GetContext()))
	}
	indexOpts := append(append([]dbcache.Option(nil), saverOpts...), dbcache.WithName("IrIndex"))
	offsetOpts := append(append([]dbcache.Option(nil), saverOpts...), dbcache.WithName("IrOffset"))

	store.indexSaver = dbcache.NewSave(func(indices []*ssadb.IrIndex) error {
		// Async index batches can commit before the compile barrier. The name
		// rows have to land first or the saved variable ids point at nothing.
		if store.program != nil && store.program.NameCache != nil {
			if err := store.program.NameCache.Flush(); err != nil {
				return err
			}
		}
		saveStep := func() error {
			return utils.GormTransaction(db, func(tx *gorm.DB) error {
				return ssadb.SaveIrIndexBatch(tx, indices)
			})
		}
		return store.diagnosticsTrackErr("ssa.Database.SaveIrIndexBatch", saveStep)
	}, indexOpts...)
	store.offsetSaver = dbcache.NewSave(func(offsets []*ssadb.IrOffset) error {
		saveStep := func() error {
			return utils.GormTransaction(db, func(tx *gorm.DB) error {
				return ssadb.SaveIrOffsetBatch(tx, offsets)
			})
		}
		return store.diagnosticsTrackErr("ssa.Database.SaveIrOffsetBatch", saveStep)
	}, offsetOpts...)
	return store
}

// CloseWithoutSave stops the index and offset background saver goroutines
// without persisting buffered entries and breaks retained references.
func (s *indexStore) CloseWithoutSave() {
	if s == nil {
		return
	}
	if s.indexSaver != nil {
		s.indexSaver.CloseWithoutSave()
	}
	if s.offsetSaver != nil {
		s.offsetSaver.CloseWithoutSave()
	}
	s.program = nil
	s.db = nil
}

func (s *indexStore) Close() error {
	if s == nil {
		return nil
	}
	var errs []error
	if s.indexSaver != nil {
		if err := s.indexSaver.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if s.offsetSaver != nil {
		if err := s.offsetSaver.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return utils.JoinErrors(errs...)
}

func (s *indexStore) Flush() error {
	if s == nil {
		return nil
	}
	var errs []error
	if s.indexSaver != nil {
		if err := s.indexSaver.Flush(); err != nil {
			errs = append(errs, err)
		}
	}
	if s.offsetSaver != nil {
		if err := s.offsetSaver.Flush(); err != nil {
			errs = append(errs, err)
		}
	}
	return utils.JoinErrors(errs...)
}

func (s *indexStore) AddInstructionOffsets(inst Instruction) {
	if s == nil || s.offsetSaver == nil || utils.IsNil(inst) {
		return
	}
	if offset := ConvertValue2Offset(inst); offset != nil {
		s.saveOffsetDedup(offset)
	}
}

func (s *indexStore) AddConst(inst Instruction) {
	if s == nil || utils.IsNil(inst) {
		return
	}
	s.appendIndex(s.consts, inst.String(), inst.GetId())
}

func (s *indexStore) AddVariable(name string, inst Instruction) {
	if s == nil || utils.IsNil(inst) {
		return
	}
	name, member := normalizeVariableName(name)
	if member != "" {
		s.appendIndex(s.member, member, inst.GetId())
		if s.indexSaver != nil {
			s.saveIndexDedup(CreateVariableIndexByMember(member, inst))
		}
		return
	}

	s.appendIndex(s.variable, name, inst.GetId())
	if s.indexSaver != nil {
		s.saveIndexDedup(CreateVariableIndexByName(name, inst))
	}
}

func (s *indexStore) RemoveVariable(name string, inst Instruction) {
	if s == nil || utils.IsNil(inst) {
		return
	}
	name, member := normalizeVariableName(name)
	s.residentMu.Lock()
	defer s.residentMu.Unlock()
	index, indexName := s.variable, name
	if member != "" {
		index, indexName = s.member, member
	}
	key := residentIndexKey{index, indexName, inst.GetId()}
	// An id that was never indexed cannot be in the list, and scanning the list
	// to remove nothing was the bulk of the allocation while members were being
	// replaced: every miss still copied the whole slice.
	if _, exists := s.residentKeys[key]; !exists {
		return
	}
	delete(s.residentKeys, key)
	removeResidentIndex(index, indexName, inst.GetId())
}

func (s *indexStore) AddClassInstance(name string, inst Instruction) {
	if s == nil || utils.IsNil(inst) {
		return
	}
	s.appendIndex(s.class, name, inst.GetId())
	if s.indexSaver != nil {
		s.saveIndexDedup(CreateClassIndex(name, inst))
	}
}

func (s *indexStore) saveIndexDedup(index *ssadb.IrIndex) {
	if s == nil || s.indexSaver == nil || index == nil {
		return
	}
	// An unversioned reload reports -1 while the resident value reports 0.
	// They describe the same member index; persist one canonical version.
	if index.VersionID < 0 {
		index.VersionID = 0
	}
	fresh := false
	s.indexSaved.Update(s.indexRelationship(index), func(_ struct{}, exists bool) (struct{}, bool) {
		fresh = !exists
		return struct{}{}, true
	})
	if fresh {
		s.indexSaver.Save(index)
	}
}

func (s *indexStore) programLabel() string {
	if s == nil || s.program == nil {
		return ""
	}
	if app := s.program.GetApplication(); app != nil && app.Name != "" {
		return app.Name
	}
	return s.program.Name
}

// ReleaseSettled drops the resident name/id membership of a finished batch.
// Only that membership is redundant: the lookup slices keep the id, and both
// finders dedupe by id, so forgetting it costs at most a duplicate slice entry.
//
// The index and offset dedup keys stay. They are the only record that a
// relationship reached the saver, and a watermark cannot replace them: it says
// that some row below an id was written, never that this particular name was.
// A forgotten key therefore turns a re-registration into a duplicate
// ir_indices_v1 row (the table has no UNIQUE key) or into a failed
// ir_offsets UNIQUE insert, and an old id really does gain new names: a Java
// pre-handler allocates a local first and registers its name while the AST is
// built, which can land after a mid-batch release.
func (s *indexStore) ReleaseSettled(programName string) int {
	if s == nil || programName == "" || programName != s.programLabel() {
		return 0
	}
	s.residentMu.Lock()
	defer s.residentMu.Unlock()
	if s.residentKeys == nil {
		return 0
	}
	released := len(s.residentKeys)
	// Clear drops every entry, not just the finished batch. A key above the
	// batch is only a guard against appending the same id twice, so losing it
	// costs one duplicate slice entry. Index rows are still deduped by
	// indexSaved, and scanning 7M keys per batch to keep the guard is worse.
	clear(s.residentKeys)
	return released
}

// ResetOffsetDedupSet drops the offset dedup entries for the batch that just
// finished. The set only has to catch repeats inside one batch; keeping it for
// the whole program let it hold one entry (about 100 bytes) per saved offset,
// which on a yaklang scan was 465 MB at 3.8M offsets. SQLite can afford the
// reset because SaveIrOffsetBatch inserts with OR IGNORE against
// ux_ir_offsets_program_value_file_range, so a cross-batch repeat is skipped by
// the database and the row count stays the same. Other dialects keep the
// full-lifetime set: their insert path has no duplicate-tolerant form.
func (prog *Program) ResetOffsetDedupSet() {
	if prog == nil || prog.Cache == nil || prog.Cache.indexes == nil {
		return
	}
	store := prog.Cache.indexes
	if store.mode != ProgramCacheDBWrite || store.db == nil || store.offsetSaved == nil {
		return
	}
	if !strings.EqualFold(store.db.Dialect().GetName(), "sqlite3") {
		return
	}
	store.offsetSaved.Clear()
}

// TrimIndexDedupSet drops the dedup keys of values whose instruction has
// already been evicted. ir_indices_v1 has no UNIQUE index, so the key set has to
// stay exact; but a value that is gone from the instruction store was persisted
// and finished, and no later batch can index it again. Keeping those keys cost
// 608 MB at 6.9M rows on a yaklang scan, for rows that were already written.
// Resident values keep their keys: a later unit re-resolving a cross-unit symbol
// would otherwise append a duplicate row.
func (prog *Program) TrimIndexDedupSet() int {
	if prog == nil || prog.Cache == nil || prog.Cache.indexes == nil || prog.Cache.instructions == nil {
		return 0
	}
	store := prog.Cache.indexes
	if store.mode != ProgramCacheDBWrite || store.indexSaved == nil {
		return 0
	}
	insts := prog.Cache.instructions
	var stale []indexRelationshipKey
	store.indexSaved.ForEach(func(key indexRelationshipKey, _ struct{}) bool {
		if _, ok := insts.residentInstruction(key.value); !ok {
			stale = append(stale, key)
		}
		return true
	})
	for _, key := range stale {
		store.indexSaved.Delete(key)
	}
	return len(stale)
}

// ReleaseSettledIndexes is the batch barrier hook. It releases the resident
// index membership of everything appended so far; the dedup keys stay.
func (prog *Program) ReleaseSettledIndexes() int {
	if batchReleaseDisabledForTest.Load() || prog == nil || prog.Cache == nil || prog.Cache.indexes == nil {
		return 0
	}
	app := prog.GetApplication()
	if app == nil {
		app = prog
	}
	return prog.Cache.indexes.ReleaseSettled(app.GetProgramName())
}

// A key owns scalar IDs, never pointers into the GORM row that the saver edits.
// The presence bits distinguish SQL NULL from an explicit zero in every ID.
// The store belongs to one program, so the key drops the program name and keeps
// the scope as an interned id: 88 bytes with two pointers became 56 bytes with
// none, which takes the whole dedup table out of the collector's pointer graph.
type indexRelationshipKey struct {
	scopeID                                       int64
	value, variable, class, field, owner, version int64
	present                                       uint8
}

// internNameID maps a scope name to its NameCache id. Scope names are one per
// function, so keeping them in the pool costs little; variables are the entries
// that must not go through it.
func (s *indexStore) internNameID(name string) int64 {
	if name == "" {
		return 0
	}
	if s != nil && s.program != nil && s.program.NameCache != nil {
		return s.program.NameCache.GetID(name)
	}
	return 0
}

func (s *indexStore) indexRelationship(row *ssadb.IrIndex) indexRelationshipKey {
	k := indexRelationshipKey{scopeID: s.internNameID(row.ScopeName), value: row.ValueID, version: row.VersionID}
	for i, id := range []*int64{row.VariableID, row.ClassID, row.FieldID, row.OwnerValueID} {
		if id != nil {
			k.present |= 1 << i
			switch i {
			case 0:
				k.variable = *id
			case 1:
				k.class = *id
			case 2:
				k.field = *id
			case 3:
				k.owner = *id
			}
		}
	}
	return k
}

type residentIndexKey struct {
	index *utils.SafeMapWithKey[string, []int64]
	name  string
	id    int64
}

func (s *indexStore) appendIndex(index *utils.SafeMapWithKey[string, []int64], name string, id int64) {
	if s == nil || id <= 0 {
		return
	}
	s.residentMu.Lock()
	defer s.residentMu.Unlock()
	// Appending and publishing membership share one lock, including removal.
	key := residentIndexKey{index, name, id}
	if _, exists := s.residentKeys[key]; exists {
		return
	}
	s.residentKeys[key] = struct{}{}
	appendResidentIndex(index, name, id)
}

// checkValue is a pure exact/glob/regexp predicate. Key filtering can run under
// an index read lock, but resolve (which may populate indexes) always runs after
// the matching snapshot has released that lock.
// FindByVariableName resolves one exact variable, member, or class name.
// Exact rules used to scan every index key. Hue's struct scan calls that
// path once per rule while the index grows to hundreds of thousands of names.
func (s *indexStore) FindByVariableName(mod ssadb.MatchMode, name string, resolve func(id int64) Instruction) []Instruction {
	if s == nil || resolve == nil {
		return nil
	}
	var ins []Instruction
	seen := make(map[int64]struct{})
	resolveOnce := func(id int64) Instruction {
		if id <= 0 {
			return nil
		}
		if _, exists := seen[id]; exists {
			return nil
		}
		seen[id] = struct{}{}
		return resolve(id)
	}
	appendIDs := func(ids []int64) {
		copied := append([]int64(nil), ids...)
		for _, id := range copied {
			if inst := resolveOnce(id); inst != nil {
				ins = append(ins, inst)
			}
		}
	}
	if mod&ssadb.ConstType != 0 {
		if ids, ok := s.consts.Get(name); ok {
			appendIDs(ids)
		}
		return ins
	}
	if name == "" {
		return nil
	}
	if mod&ssadb.KeyMatch != 0 && s.member != nil {
		if ids, ok := s.member.Get(name); ok {
			appendIDs(ids)
		}
	}
	if mod&ssadb.NameMatch != 0 {
		if s.variable != nil {
			if ids, ok := s.variable.Get(name); ok {
				appendIDs(ids)
			}
		}
		if s.class != nil {
			if ids, ok := s.class.Get(name); ok {
				appendIDs(ids)
			}
		}
	}
	return ins
}

func (s *indexStore) FindByVariableEx(mod ssadb.MatchMode, checkValue func(string) bool, resolve func(id int64) Instruction) []Instruction {
	if s == nil || resolve == nil {
		return nil
	}
	var ins []Instruction
	// A value may be indexed under several matching variable/member/class
	// names. Resolve it once, before potentially reloading spilled IR from DB.
	seen := make(map[int64]struct{})
	resolveOnce := func(id int64) Instruction {
		if id <= 0 {
			return nil
		}
		if _, exists := seen[id]; exists {
			return nil
		}
		seen[id] = struct{}{}
		return resolve(id)
	}
	appendResolved := func(ids []int64) {
		for _, id := range ids {
			inst := resolveOnce(id)
			if inst == nil {
				continue
			}
			ins = append(ins, inst)
		}
	}
	if mod&ssadb.ConstType != 0 {
		for _, ids := range s.consts.ValuesMatching(checkValue) {
			appendResolved(ids)
		}
		return ins
	}
	if mod&ssadb.KeyMatch != 0 {
		for _, instructions := range s.member.ValuesMatching(checkValue) {
			appendResolved(instructions)
		}
	}
	if mod&ssadb.NameMatch != 0 {
		for _, instructions := range s.variable.ValuesMatching(checkValue) {
			appendResolved(instructions)
		}
		for _, instructions := range s.class.ValuesMatching(checkValue) {
			appendResolved(instructions)
		}
	}
	return ins
}

func (s *indexStore) diagnosticsTrack(name string, steps ...func() error) {
	_ = s.diagnosticsTrackErr(name, steps...)
}

func (s *indexStore) diagnosticsTrackErr(name string, steps ...func() error) error {
	if s == nil || s.program == nil {
		for _, step := range steps {
			if step != nil {
				if err := step(); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return s.program.DiagnosticsTrackErr(name, steps...)
}

func (s *indexStore) SaveVariableOffset(variable *Variable, rng *memedit.Range) {
	if s == nil || s.offsetSaver == nil || utils.IsNil(variable) || utils.IsNil(rng) {
		return
	}
	if offset := CreateVariableOffset(variable, rng); offset != nil {
		s.saveOffsetDedup(offset)
	}
}

// saveOffsetDedup saves an offset only if an identical row
// (same value_id + file_hash + start_offset + end_offset + variable_name) has not already
// been saved. This prevents truly duplicate offset rows from compile-unit
// split cross-unit resolution visiting the same instruction from the same
// file editor multiple times. Different ranges for the same value_id are
// legitimate and are NOT deduped.
func (s *indexStore) saveOffsetDedup(offset *ssadb.IrOffset) {
	if s == nil || offset == nil {
		return
	}
	if s.program != nil && s.program.NameCache != nil {
		// Only the file hash is interned: there is one per source file. Variable
		// names were interned here too, which pushed 3.1M rows into
		// ir_name_pool_v1 for a single yaklang scan. The dedup key hashes the name
		// instead, so the pool now only holds names something resolves by id.
		offset.FileHash = s.program.NameCache.Intern(offset.FileHash)
	}
	fileHash, fileHash2 := nameHashPair(offset.FileHash)
	varHash, varHash2 := nameHashPair(offset.VariableName)
	key := offsetDedupKey(offset.ValueID, offset.StartOffset, offset.EndOffset,
		fileHash, fileHash2, varHash, varHash2)
	fresh := false
	s.offsetSaved.Update(key, func(_ struct{}, exists bool) (struct{}, bool) {
		fresh = !exists
		return struct{}{}, true
	})
	if fresh {
		s.offsetSaver.Save(offset)
	}
}

// offsetLocationKey mirrors the DB unique key with 128-bit hashes instead of
// names: 56 bytes and no pointers, so a table with millions of entries adds no
// pointer-scan work to the collector.
type offsetLocationKey struct {
	value, start, end   int64
	fileHash, fileHash2 uint64
	varHash, varHash2   uint64
}

func offsetDedupKey(valueID, start, end int64, fileHash, fileHash2, varHash, varHash2 uint64) offsetLocationKey {
	return offsetLocationKey{
		value: valueID, start: start, end: end,
		fileHash: fileHash, fileHash2: fileHash2,
		varHash: varHash, varHash2: varHash2,
	}
}

// nameHashPair hashes a name without allocating. Two independent FNV-1a passes
// give a 128-bit key: a 64-bit key alone would let two different variable names
// collide and silently skip a legitimate offset row, and the variable name is the
// part that collides most (it is a short, highly repetitive string).
func nameHashPair(name string) (uint64, uint64) {
	const prime = 1099511628211
	h1, h2 := uint64(14695981039346656037), uint64(1099511628211)
	for i := 0; i < len(name); i++ {
		c := uint64(name[i])
		h1 = (h1 ^ c) * prime
		h2 = (h2 ^ (c + 0x9e3779b97f4a7c15)) * prime
	}
	return h1, h2
}

func appendResidentIndex(index *utils.SafeMapWithKey[string, []int64], key string, id int64) {
	if index == nil || id <= 0 {
		return
	}
	index.Update(key, func(data []int64, _ bool) ([]int64, bool) {
		return append(data, id), true
	})
}

func removeResidentIndex(index *utils.SafeMapWithKey[string, []int64], key string, id int64) {
	if index == nil || id <= 0 {
		return
	}
	index.Update(key, func(data []int64, loaded bool) ([]int64, bool) {
		// Readers can retain the previous slice after releasing the map lock.
		// A real removal therefore publishes a new backing array. A miss keeps
		// the existing slice: copying it would only create allocation traffic.
		if !loaded || len(data) == 0 {
			return data, false
		}
		matches := 0
		for _, item := range data {
			if item == id {
				matches++
			}
		}
		if matches == 0 {
			return data, false
		}
		if matches == len(data) {
			return nil, true
		}
		result := make([]int64, 0, len(data)-matches)
		for _, item := range data {
			if item != id {
				result = append(result, item)
			}
		}
		return result, true
	})
}

func CreateVariableIndexByName(name string, inst Instruction) *ssadb.IrIndex {
	return CreateVariableIndex(inst, name, "")
}

func CreateVariableIndexByMember(member string, inst Instruction) *ssadb.IrIndex {
	return CreateVariableIndex(inst, "", member)
}

func CreateVariableIndex(inst Instruction, name, member string) *ssadb.IrIndex {
	if utils.IsNil(inst) {
		return nil
	}
	if inst.GetId() == -1 {
		return nil
	}
	prog := inst.GetProgram()
	if utils.IsNil(prog) || utils.IsNil(prog.GetApplication()) || utils.IsNil(prog.NameCache) {
		return nil
	}
	progName := prog.GetApplication().GetProgramName()

	index := ssadb.CreateIndex(progName)
	index.ProgramName = prog.GetApplication().Name
	index.ValueID = inst.GetId()
	id := prog.NameCache.GetID(name)
	index.VariableID = &id

	value, ok := inst.(Value)
	if !ok {
		return nil
	}
	variable := value.GetVariable(name)
	if variable != nil {
		index.VersionID = variable.GetVersion()
		if scope := variable.GetScope(); scope != nil {
			index.ScopeName = scope.GetScopeName()
		}
	}

	fieldID := prog.NameCache.GetID(member)
	index.FieldID = &fieldID
	return index
}

func CreateClassIndex(name string, inst Instruction) *ssadb.IrIndex {
	if inst.GetId() == -1 {
		return nil
	}
	prog := inst.GetProgram()
	progName := prog.GetApplication().GetProgramName()

	index := ssadb.CreateIndex(progName)
	index.ProgramName = prog.GetApplication().Name
	index.ValueID = inst.GetId()
	classID := prog.NameCache.GetID(name)
	index.ClassID = &classID
	return index
}

package ssa

import (
	"fmt"
	"sort"
	"sync"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

const (
	memReadObjCacheCap  = 4096
	memReadEdgeCacheCap = 4096
	memReadFuncCacheCap = 256
)

type memOpKey struct {
	siteID     int64
	opKind     int64
	argOrdinal int64
}

type memOpOrdinalKey struct {
	siteID int64
	opKind int64
}

type memStoreKey struct {
	objectID int64
	key      string
}

type aliasEdgeKey struct {
	dstID       int64
	srcID       int64
	edgeKind    int64
	constOffset int64
}

// MemFactStore stores and queries relational memory objects, operations, and
// supplementary alias edges across both in-memory and database-backed programs.
type MemFactStore struct {
	mu          sync.RWMutex
	mode        ProgramCacheKind
	programName string
	db          *gorm.DB

	// Resident rows in ProgramCacheMemory mode, or pending un-flushed rows in
	// ProgramCacheDBWrite mode.
	objects map[int64]*ssadb.IrMemObject
	ops     map[memOpKey]*ssadb.IrMemOp
	edges   map[aliasEdgeKey]*ssadb.IrAliasEdge

	// opOrdinals mirrors the next free ArgOrdinal per (site, kind). It lets
	// RecordMemoryRead/Write allocate an ordinal in O(1) without scanning
	// pending rows or querying SQLite.
	opOrdinals map[memOpOrdinalKey]int64

	// Resident indexes are built on first use. Conversion typically only
	// reads operations by site or function, not targets, kinds or aliases.
	// Once built, each group is kept current under mu.
	memIndexRebuilds int // number of full site/function index builds
	opsBySite        map[int64][]*ssadb.IrMemOp
	opsByTarget      map[int64][]*ssadb.IrMemOp
	opsByFunc        map[int64][]*ssadb.IrMemOp
	opsByKind        map[ssadb.MemOpKind][]*ssadb.IrMemOp
	edgesByDst       map[int64][]*ssadb.IrAliasEdge
	edgesBySrc       map[int64][]*ssadb.IrAliasEdge
	edgesByFunc      map[int64][]*ssadb.IrAliasEdge

	// Compile-local store log used by LowIR's memory folding and callee effect
	// replay. It is not persisted: ordinary member access is served by SSA /
	// Member-SSA, and the log only exists while a program is being converted.
	stores       map[int64][]MemStoreRecord
	storesByFunc map[int64][]MemStoreRecord
	storePos     map[int64]map[string]int
	storeFuncPos map[int64]map[memStoreKey]int
	storesDirty  bool

	// One analysis cache per fact store (application scoped), so lifetime
	// queries do not pin programs in a process-global map.
	analysisOnce  sync.Once
	analysisState any

	// Bounded read-through caches for ProgramCacheDBRead / post-flush reads.
	readMu         sync.RWMutex
	objReadCache   map[int64]*ssadb.IrMemObject
	dstEdgeCache   map[int64][]*ssadb.IrAliasEdge
	srcEdgeCache   map[int64][]*ssadb.IrAliasEdge
	funcOpsCache   map[int64][]*ssadb.IrMemOp
	funcEdgesCache map[int64][]*ssadb.IrAliasEdge
}

func newMemFactStore(mode ProgramCacheKind, programName string, db *gorm.DB) *MemFactStore {
	if mode == 0 {
		mode = ProgramCacheMemory
	}
	return &MemFactStore{
		mode:         mode,
		programName:  programName,
		db:           db,
		objects:      make(map[int64]*ssadb.IrMemObject),
		ops:          make(map[memOpKey]*ssadb.IrMemOp),
		edges:        make(map[aliasEdgeKey]*ssadb.IrAliasEdge),
		stores:       make(map[int64][]MemStoreRecord),
		storesByFunc: make(map[int64][]MemStoreRecord),
		storePos:     make(map[int64]map[string]int),
		storeFuncPos: make(map[int64]map[memStoreKey]int),
	}
}

// MemFacts returns the relational memory fact store for prog (shared with its
// owning Application when prog is a sub-package).
func (p *Program) MemFacts() *MemFactStore {
	if p == nil {
		return nil
	}
	if app := p.Application; app != nil && app != p {
		return app.MemFacts()
	}
	if p.Cache != nil && p.Cache.memFacts != nil {
		return p.Cache.memFacts
	}
	p.memFactOnce.Do(func() {
		p.fallbackMemFacts = newMemFactStore(ProgramCacheMemory, p.Name, nil)
	})
	return p.fallbackMemFacts
}

// MemoryFactsCoverage reports whether this program was compiled with the
// current relational memory-fact schema. Programs loaded from an older
// database have no fact rows and no version marker; callers must treat that
// as uncovered instead of as a normal empty result.
func (p *Program) MemoryFactsCoverage() (bool, string) {
	if p == nil {
		return false, "program is nil"
	}
	switch p.DatabaseKind {
	case ProgramCacheMemory, ProgramCacheDBWrite:
		// Facts are resident in the compiler process, even before the final
		// metadata update. The scan path uses DBRead after reload.
		return true, ""
	case ProgramCacheDBRead:
		ir := p.irProgram
		if ir == nil {
			return false, "program metadata is unavailable"
		}
		if ir.MemFactsVersion <= 0 {
			return false, fmt.Sprintf("program %q was compiled before memory-facts v%d; recompile it", p.Name, ssadb.MemFactsSchemaVersion)
		}
		if ir.MemFactsVersion < ssadb.MemFactsSchemaVersion {
			return false, fmt.Sprintf("program %q uses memory-facts v%d, current schema is v%d; recompile it", p.Name, ir.MemFactsVersion, ssadb.MemFactsSchemaVersion)
		}
		return true, ""
	default:
		return false, fmt.Sprintf("program %q has unsupported cache kind %d", p.Name, p.DatabaseKind)
	}
}

// GetAnalysisState lazily creates one analysis cache bound to this fact store.
// Consumers keep the cache alive only as long as the Program and its
// application cache live, so no process-global map pins programs after a scan.
func (s *MemFactStore) GetAnalysisState(create func() any) any {
	if s == nil || create == nil {
		return nil
	}
	s.analysisOnce.Do(func() {
		s.analysisState = create()
	})
	return s.analysisState
}

func (s *MemFactStore) rawDB() *gorm.DB {
	if s != nil && s.db != nil {
		return s.db
	}
	return ssadb.GetDB()
}

func (s *MemFactStore) invalidateReadCaches() {
	s.readMu.Lock()
	s.objReadCache = nil
	s.dstEdgeCache = nil
	s.srcEdgeCache = nil
	s.funcOpsCache = nil
	s.funcEdgesCache = nil
	s.readMu.Unlock()
}

// TransitionToDBRead drops resident write buffers while keeping DB query access.
func (s *MemFactStore) TransitionToDBRead() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.db != nil {
		s.mode = ProgramCacheDBRead
	}
	s.objects = nil
	s.ops = nil
	s.opOrdinals = nil
	s.edges = nil
	s.opsBySite = nil
	s.opsByTarget = nil
	s.opsByFunc = nil
	s.opsByKind = nil
	s.edgesByDst = nil
	s.edgesBySrc = nil
	s.edgesByFunc = nil
	// The compile-local store log references instruction IDs. It is not
	// persisted, so release it when the program leaves the compile phase.
	s.stores = nil
	s.storesByFunc = nil
	s.storePos = nil
	s.storeFuncPos = nil
	s.storesDirty = false
	s.mu.Unlock()
	s.invalidateReadCaches()
}

// RecordObject inserts or merges one memory object fact.
func (s *MemFactStore) RecordObject(row ssadb.IrMemObject) {
	if s == nil || row.ObjectID <= 0 {
		return
	}
	s.mu.Lock()
	row.ProgramName = s.programName
	if existing, ok := s.objects[row.ObjectID]; ok && existing != nil {
		existing.MergeFacts(row)
		s.mu.Unlock()
		return
	}
	if s.objects == nil {
		s.objects = make(map[int64]*ssadb.IrMemObject)
	}
	copied := row
	s.objects[row.ObjectID] = &copied
	s.mu.Unlock()
}

// AddObjectFlags merges flag bits onto an existing (or newly stubbed) object row.
func (s *MemFactStore) AddObjectFlags(objectID int64, flags ssadb.MemObjectFlags) {
	if s == nil || objectID <= 0 || flags == 0 {
		return
	}
	s.mu.Lock()
	if existing, ok := s.objects[objectID]; ok && existing != nil {
		existing.Flags |= int64(flags)
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()

	// In DBWrite mode an object created in an earlier flushed batch may live in DB.
	if s.mode != ProgramCacheMemory && s.programName != "" {
		// Reuse the read-through object cache before hitting the database.
		// Updates only touch this object's cache entry; clearing every read
		// cache would discard unrelated func/op/edge rows on each flag write.
		var persisted *ssadb.IrMemObject
		cached := false
		s.readMu.RLock()
		if s.objReadCache != nil {
			if row, ok := s.objReadCache[objectID]; ok {
				cached = true
				if row != nil {
					copied := *row
					persisted = &copied
				}
			}
		}
		s.readMu.RUnlock()
		if !cached {
			if row, ok := ssadb.QueryIrMemObjectByID(s.rawDB(), s.programName, objectID); ok && row != nil {
				persisted = row
			}
		}
		if persisted != nil {
			persisted.Flags |= int64(flags)
			s.RecordObject(*persisted)
			s.readMu.Lock()
			if s.objReadCache == nil {
				s.objReadCache = make(map[int64]*ssadb.IrMemObject, 64)
			}
			copied := *persisted
			s.objReadCache[objectID] = &copied
			s.readMu.Unlock()
			return
		}
	}
	s.RecordObject(ssadb.IrMemObject{
		ObjectID:  objectID,
		ConstSize: -1,
		Flags:     int64(flags),
	})
}

// NextOpOrdinal returns the next free ArgOrdinal for (siteID, kind). It only
// touches the in-memory counter, so callers never trigger a fact-index rebuild
// or a database query while recording an access.
func (s *MemFactStore) NextOpOrdinal(siteID int64, kind ssadb.MemOpKind) int64 {
	if s == nil || siteID <= 0 {
		return 0
	}
	key := memOpOrdinalKey{siteID: siteID, opKind: int64(kind)}
	s.mu.Lock()
	if s.opOrdinals == nil {
		s.opOrdinals = make(map[memOpOrdinalKey]int64, 32)
	}
	next := s.opOrdinals[key]
	s.opOrdinals[key] = next + 1
	s.mu.Unlock()
	return next
}

// RecordOp inserts or updates one memory operation fact.
func (s *MemFactStore) RecordOp(row ssadb.IrMemOp) {
	if s == nil || row.SiteID <= 0 || row.OpKind <= 0 {
		return
	}
	row.ProgramName = s.programName
	key := memOpKey{siteID: row.SiteID, opKind: row.OpKind, argOrdinal: row.ArgOrdinal}
	s.mu.Lock()
	if s.ops == nil {
		s.ops = make(map[memOpKey]*ssadb.IrMemOp)
	}
	if s.opOrdinals == nil {
		s.opOrdinals = make(map[memOpOrdinalKey]int64, 32)
	}
	ordinalKey := memOpOrdinalKey{siteID: row.SiteID, opKind: row.OpKind}
	if row.ArgOrdinal >= s.opOrdinals[ordinalKey] {
		s.opOrdinals[ordinalKey] = row.ArgOrdinal + 1
	}
	copied := row
	previous := s.ops[key]
	if previous != nil && *previous == copied {
		s.mu.Unlock()
		return
	}
	s.ops[key] = &copied
	if s.mode == ProgramCacheMemory && s.opsBySite != nil {
		if previous != nil {
			s.removeOpIndexLocked(previous)
		}
		s.insertOpIndexLocked(&copied)
	} else if s.mode == ProgramCacheDBWrite {
		if s.opsBySite == nil {
			s.opsBySite = make(map[int64][]*ssadb.IrMemOp)
			s.opsByTarget = make(map[int64][]*ssadb.IrMemOp)
		}
		if previous != nil {
			s.opsBySite[previous.SiteID] = removePtr(s.opsBySite[previous.SiteID], previous)
			if previous.TargetID > 0 {
				s.opsByTarget[previous.TargetID] = removePtr(s.opsByTarget[previous.TargetID], previous)
			}
		}
		s.opsBySite[copied.SiteID] = append(s.opsBySite[copied.SiteID], &copied)
		if copied.TargetID > 0 {
			s.opsByTarget[copied.TargetID] = append(s.opsByTarget[copied.TargetID], &copied)
		}
	}
	s.mu.Unlock()
	if s.mode == ProgramCacheDBWrite && row.FuncID > 0 {
		s.readMu.Lock()
		if s.funcOpsCache != nil {
			delete(s.funcOpsCache, row.FuncID)
		}
		s.readMu.Unlock()
	}
}

// RecordAliasEdge inserts or updates one supplementary alias edge.
func (s *MemFactStore) RecordAliasEdge(row ssadb.IrAliasEdge) {
	if s == nil || row.DstID <= 0 || row.SrcID <= 0 || row.DstID == row.SrcID || row.EdgeKind <= 0 {
		return
	}
	row.ProgramName = s.programName
	key := aliasEdgeKey{
		dstID:       row.DstID,
		srcID:       row.SrcID,
		edgeKind:    row.EdgeKind,
		constOffset: row.ConstOffset,
	}
	s.mu.Lock()
	if s.edges == nil {
		s.edges = make(map[aliasEdgeKey]*ssadb.IrAliasEdge)
	}
	copied := row
	previous := s.edges[key]
	if previous != nil && *previous == copied {
		s.mu.Unlock()
		return
	}
	s.edges[key] = &copied
	if s.mode == ProgramCacheMemory && s.edgesByDst != nil {
		if previous != nil {
			s.removeEdgeIndexLocked(previous)
		}
		s.insertEdgeIndexLocked(&copied)
	} else if s.mode == ProgramCacheDBWrite {
		if s.edgesByDst == nil {
			s.edgesByDst = make(map[int64][]*ssadb.IrAliasEdge)
			s.edgesBySrc = make(map[int64][]*ssadb.IrAliasEdge)
		}
		if previous != nil {
			s.edgesByDst[previous.DstID] = removePtr(s.edgesByDst[previous.DstID], previous)
			s.edgesBySrc[previous.SrcID] = removePtr(s.edgesBySrc[previous.SrcID], previous)
		}
		s.edgesByDst[copied.DstID] = append(s.edgesByDst[copied.DstID], &copied)
		s.edgesBySrc[copied.SrcID] = append(s.edgesBySrc[copied.SrcID], &copied)
	}
	s.mu.Unlock()
	if s.mode == ProgramCacheDBWrite {
		s.readMu.Lock()
		if s.dstEdgeCache != nil {
			delete(s.dstEdgeCache, row.DstID)
		}
		if s.srcEdgeCache != nil {
			delete(s.srcEdgeCache, row.SrcID)
		}
		if s.funcEdgesCache != nil && row.FuncID > 0 {
			delete(s.funcEdgesCache, row.FuncID)
		}
		s.readMu.Unlock()
	}
}

// Flush persists all buffered rows in ProgramCacheDBWrite mode and clears the
// in-memory write buffers so compile heap stays bounded.
func (s *MemFactStore) Flush() error {
	if s == nil || s.mode != ProgramCacheDBWrite || s.db == nil {
		return nil
	}
	s.mu.Lock()
	s.stores = make(map[int64][]MemStoreRecord)
	s.storesByFunc = make(map[int64][]MemStoreRecord)
	s.storePos = make(map[int64]map[string]int)
	s.storeFuncPos = make(map[int64]map[memStoreKey]int)
	s.storesDirty = false
	pendingObjs := s.objects
	pendingOps := s.ops
	pendingEdges := s.edges
	if len(pendingObjs) == 0 && len(pendingOps) == 0 && len(pendingEdges) == 0 {
		s.mu.Unlock()
		return nil
	}
	s.objects = make(map[int64]*ssadb.IrMemObject)
	s.ops = make(map[memOpKey]*ssadb.IrMemOp)
	s.edges = make(map[aliasEdgeKey]*ssadb.IrAliasEdge)
	s.opsBySite = nil
	s.opsByTarget = nil
	s.edgesByDst = nil
	s.edgesBySrc = nil
	s.mu.Unlock()

	objSlice := make([]*ssadb.IrMemObject, 0, len(pendingObjs))
	for _, row := range pendingObjs {
		objSlice = append(objSlice, row)
	}
	opSlice := make([]*ssadb.IrMemOp, 0, len(pendingOps))
	for _, row := range pendingOps {
		opSlice = append(opSlice, row)
	}
	edgeSlice := make([]*ssadb.IrAliasEdge, 0, len(pendingEdges))
	for _, row := range pendingEdges {
		edgeSlice = append(edgeSlice, row)
	}

	err := utils.GormTransaction(s.db, func(tx *gorm.DB) error {
		if err := ssadb.SaveIrMemObjectBatch(tx, objSlice); err != nil {
			return err
		}
		if err := ssadb.SaveIrMemOpBatch(tx, opSlice); err != nil {
			return err
		}
		if err := ssadb.SaveIrAliasEdgeBatch(tx, edgeSlice); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		// Restore rows so a subsequent retry does not drop facts.
		s.mu.Lock()
		for k, v := range pendingObjs {
			if _, exists := s.objects[k]; !exists {
				s.objects[k] = v
			}
		}
		for k, v := range pendingOps {
			if _, exists := s.ops[k]; !exists {
				s.ops[k] = v
				if s.opsBySite == nil {
					s.opsBySite = make(map[int64][]*ssadb.IrMemOp)
					s.opsByTarget = make(map[int64][]*ssadb.IrMemOp)
				}
				s.opsBySite[v.SiteID] = append(s.opsBySite[v.SiteID], v)
				if v.TargetID > 0 {
					s.opsByTarget[v.TargetID] = append(s.opsByTarget[v.TargetID], v)
				}
			}
		}
		for k, v := range pendingEdges {
			if _, exists := s.edges[k]; !exists {
				s.edges[k] = v
				if s.edgesByDst == nil {
					s.edgesByDst = make(map[int64][]*ssadb.IrAliasEdge)
					s.edgesBySrc = make(map[int64][]*ssadb.IrAliasEdge)
				}
				s.edgesByDst[v.DstID] = append(s.edgesByDst[v.DstID], v)
				s.edgesBySrc[v.SrcID] = append(s.edgesBySrc[v.SrcID], v)
			}
		}
		s.mu.Unlock()
		return err
	}
	s.invalidateReadCaches()
	return nil
}

// insertSorted keeps list ordered by less, appending in the common case where
// recording order already matches sort order.
func insertSorted[T any](list []T, item T, less func(a, b T) bool) []T {
	if n := len(list); n == 0 || less(list[n-1], item) {
		return append(list, item)
	}
	at := sort.Search(len(list), func(i int) bool { return !less(list[i], item) })
	list = append(list, item)
	copy(list[at+1:], list[at:])
	list[at] = item
	return list
}

func removePtr[T comparable](list []T, item T) []T {
	for i := range list {
		if list[i] == item {
			copy(list[i:], list[i+1:])
			return list[:len(list)-1]
		}
	}
	return list
}

// memOpSiteLess orders rows recorded at one site by kind, then ordinal.
func memOpSiteLess(a, b *ssadb.IrMemOp) bool {
	if a.OpKind != b.OpKind {
		return a.OpKind < b.OpKind
	}
	return a.ArgOrdinal < b.ArgOrdinal
}

// memOpBucketLess orders rows inside a target, function, or kind bucket by the
// key the full rebuild sorts on.
func memOpBucketLess(a, b *ssadb.IrMemOp) bool {
	if a.SiteID != b.SiteID {
		return a.SiteID < b.SiteID
	}
	return memOpSiteLess(a, b)
}

func aliasEdgeDstLess(a, b *ssadb.IrAliasEdge) bool {
	if a.SrcID != b.SrcID {
		return a.SrcID < b.SrcID
	}
	if a.ConstOffset != b.ConstOffset {
		return a.ConstOffset < b.ConstOffset
	}
	return a.EdgeKind < b.EdgeKind
}

func aliasEdgeSrcLess(a, b *ssadb.IrAliasEdge) bool {
	if a.DstID != b.DstID {
		return a.DstID < b.DstID
	}
	if a.ConstOffset != b.ConstOffset {
		return a.ConstOffset < b.ConstOffset
	}
	return a.EdgeKind < b.EdgeKind
}

func aliasEdgeFuncLess(a, b *ssadb.IrAliasEdge) bool {
	if a.DstID != b.DstID {
		return a.DstID < b.DstID
	}
	if a.SrcID != b.SrcID {
		return a.SrcID < b.SrcID
	}
	if a.ConstOffset != b.ConstOffset {
		return a.ConstOffset < b.ConstOffset
	}
	return a.EdgeKind < b.EdgeKind
}

// insertOpIndexLocked adds one row to the secondary indexes. The caller holds
// s.mu and the site/function indexes must already be built.
func (s *MemFactStore) insertOpIndexLocked(op *ssadb.IrMemOp) {
	s.opsBySite[op.SiteID] = insertSorted(s.opsBySite[op.SiteID], op, memOpSiteLess)
	if s.opsByTarget != nil && op.TargetID > 0 {
		s.opsByTarget[op.TargetID] = insertSorted(s.opsByTarget[op.TargetID], op, memOpBucketLess)
	}
	if op.FuncID > 0 {
		s.opsByFunc[op.FuncID] = insertSorted(s.opsByFunc[op.FuncID], op, memOpBucketLess)
	}
	if s.opsByKind == nil {
		return
	}
	kind := ssadb.MemOpKind(op.OpKind)
	s.opsByKind[kind] = insertSorted(s.opsByKind[kind], op, memOpBucketLess)
}

func (s *MemFactStore) removeOpIndexLocked(op *ssadb.IrMemOp) {
	s.opsBySite[op.SiteID] = removePtr(s.opsBySite[op.SiteID], op)
	if s.opsByTarget != nil && op.TargetID > 0 {
		s.opsByTarget[op.TargetID] = removePtr(s.opsByTarget[op.TargetID], op)
	}
	if op.FuncID > 0 {
		s.opsByFunc[op.FuncID] = removePtr(s.opsByFunc[op.FuncID], op)
	}
	if s.opsByKind == nil {
		return
	}
	kind := ssadb.MemOpKind(op.OpKind)
	s.opsByKind[kind] = removePtr(s.opsByKind[kind], op)
}

func (s *MemFactStore) insertEdgeIndexLocked(edge *ssadb.IrAliasEdge) {
	s.edgesByDst[edge.DstID] = insertSorted(s.edgesByDst[edge.DstID], edge, aliasEdgeDstLess)
	s.edgesBySrc[edge.SrcID] = insertSorted(s.edgesBySrc[edge.SrcID], edge, aliasEdgeSrcLess)
	if edge.FuncID > 0 {
		s.edgesByFunc[edge.FuncID] = insertSorted(s.edgesByFunc[edge.FuncID], edge, aliasEdgeFuncLess)
	}
}

func (s *MemFactStore) removeEdgeIndexLocked(edge *ssadb.IrAliasEdge) {
	s.edgesByDst[edge.DstID] = removePtr(s.edgesByDst[edge.DstID], edge)
	s.edgesBySrc[edge.SrcID] = removePtr(s.edgesBySrc[edge.SrcID], edge)
	if edge.FuncID > 0 {
		s.edgesByFunc[edge.FuncID] = removePtr(s.edgesByFunc[edge.FuncID], edge)
	}
}

// Invalidate lazy memory indexes after a bulk instruction remap. The next
// lookup rebuilds only the groups it needs.
func (s *MemFactStore) invalidateMemoryIndexesLocked() {
	s.opsBySite = nil
	s.opsByTarget = nil
	s.opsByFunc = nil
	s.opsByKind = nil
	s.edgesByDst = nil
	s.edgesBySrc = nil
	s.edgesByFunc = nil
}

// A target or kind lookup also needs the primary operation indexes
// for subsequent updates. Do one traversal if both groups are new.
func (s *MemFactStore) ensureOpIndexesLocked(needSecondary bool) {
	primary := s.opsBySite == nil
	secondary := needSecondary && s.opsByTarget == nil
	if len(s.ops) == 0 || (!primary && !secondary) {
		return
	}
	if primary {
		s.memIndexRebuilds++
		s.opsBySite = make(map[int64][]*ssadb.IrMemOp)
		s.opsByFunc = make(map[int64][]*ssadb.IrMemOp)
	}
	if secondary {
		s.opsByTarget = make(map[int64][]*ssadb.IrMemOp)
		s.opsByKind = make(map[ssadb.MemOpKind][]*ssadb.IrMemOp)
	}
	allOps := make([]*ssadb.IrMemOp, 0, len(s.ops))
	for _, op := range s.ops {
		allOps = append(allOps, op)
	}
	sort.Slice(allOps, func(i, j int) bool { return memOpBucketLess(allOps[i], allOps[j]) })
	for _, op := range allOps {
		if primary {
			s.opsBySite[op.SiteID] = append(s.opsBySite[op.SiteID], op)
			if op.FuncID > 0 {
				s.opsByFunc[op.FuncID] = append(s.opsByFunc[op.FuncID], op)
			}
		}
		if secondary {
			if op.TargetID > 0 {
				s.opsByTarget[op.TargetID] = append(s.opsByTarget[op.TargetID], op)
			}
			kind := ssadb.MemOpKind(op.OpKind)
			s.opsByKind[kind] = append(s.opsByKind[kind], op)
		}
	}
}

func (s *MemFactStore) ensureEdgeIndexesLocked() {
	if s.edgesByDst != nil || len(s.edges) == 0 {
		return
	}
	s.edgesByDst = make(map[int64][]*ssadb.IrAliasEdge)
	s.edgesBySrc = make(map[int64][]*ssadb.IrAliasEdge)
	s.edgesByFunc = make(map[int64][]*ssadb.IrAliasEdge)
	allEdges := make([]*ssadb.IrAliasEdge, 0, len(s.edges))
	for _, edge := range s.edges {
		allEdges = append(allEdges, edge)
	}
	sort.Slice(allEdges, func(i, j int) bool { return aliasEdgeFuncLess(allEdges[i], allEdges[j]) })
	for _, edge := range allEdges {
		s.edgesByDst[edge.DstID] = append(s.edgesByDst[edge.DstID], edge)
		s.edgesBySrc[edge.SrcID] = append(s.edgesBySrc[edge.SrcID], edge)
		if edge.FuncID > 0 {
			s.edgesByFunc[edge.FuncID] = append(s.edgesByFunc[edge.FuncID], edge)
		}
	}
}

// GetObject returns one memory object fact by objectID.
func (s *MemFactStore) GetObject(objectID int64) (*ssadb.IrMemObject, bool) {
	if s == nil || objectID <= 0 {
		return nil, false
	}
	s.mu.RLock()
	if row, ok := s.objects[objectID]; ok && row != nil {
		copied := *row
		s.mu.RUnlock()
		return &copied, true
	}
	mode := s.mode
	s.mu.RUnlock()

	if mode == ProgramCacheMemory || s.programName == "" {
		return nil, false
	}

	s.readMu.RLock()
	if s.objReadCache != nil {
		if cached, ok := s.objReadCache[objectID]; ok {
			s.readMu.RUnlock()
			if cached == nil {
				return nil, false
			}
			copied := *cached
			return &copied, true
		}
	}
	s.readMu.RUnlock()

	row, ok := ssadb.QueryIrMemObjectByID(s.rawDB(), s.programName, objectID)
	s.readMu.Lock()
	if s.objReadCache == nil || len(s.objReadCache) >= memReadObjCacheCap {
		s.objReadCache = make(map[int64]*ssadb.IrMemObject, 64)
	}
	s.objReadCache[objectID] = row
	s.readMu.Unlock()
	if !ok || row == nil {
		return nil, false
	}
	copied := *row
	return &copied, true
}

// ObjectsByKind returns all memory objects of kind, sorted by ObjectID.
func (s *MemFactStore) ObjectsByKind(kind ssadb.MemObjectKind) []*ssadb.IrMemObject {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	mode := s.mode
	var local []*ssadb.IrMemObject
	for _, obj := range s.objects {
		if obj != nil && ssadb.MemObjectKind(obj.Kind) == kind {
			copied := *obj
			local = append(local, &copied)
		}
	}
	s.mu.RUnlock()

	if mode == ProgramCacheMemory || s.programName == "" {
		sort.Slice(local, func(i, j int) bool { return local[i].ObjectID < local[j].ObjectID })
		return local
	}
	dbRows := ssadb.QueryIrMemObjectsByKind(s.rawDB(), s.programName, kind)
	if len(local) == 0 {
		return dbRows
	}
	merged := make(map[int64]*ssadb.IrMemObject, len(dbRows)+len(local))
	for _, r := range dbRows {
		merged[r.ObjectID] = r
	}
	for _, r := range local {
		merged[r.ObjectID] = r
	}
	out := make([]*ssadb.IrMemObject, 0, len(merged))
	for _, r := range merged {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ObjectID < out[j].ObjectID })
	return out
}

// ObjectsByFunc returns all memory objects belonging to funcID.
func (s *MemFactStore) ObjectsByFunc(funcID int64) []*ssadb.IrMemObject {
	if s == nil || funcID <= 0 {
		return nil
	}
	s.mu.RLock()
	mode := s.mode
	var local []*ssadb.IrMemObject
	for _, obj := range s.objects {
		if obj != nil && obj.FuncID == funcID {
			copied := *obj
			local = append(local, &copied)
		}
	}
	s.mu.RUnlock()

	if mode == ProgramCacheMemory || s.programName == "" {
		sort.Slice(local, func(i, j int) bool { return local[i].ObjectID < local[j].ObjectID })
		return local
	}
	dbRows := ssadb.QueryIrMemObjectsByFunc(s.rawDB(), s.programName, funcID)
	if len(local) == 0 {
		return dbRows
	}
	merged := make(map[int64]*ssadb.IrMemObject, len(dbRows)+len(local))
	for _, r := range dbRows {
		merged[r.ObjectID] = r
	}
	for _, r := range local {
		merged[r.ObjectID] = r
	}
	out := make([]*ssadb.IrMemObject, 0, len(merged))
	for _, r := range merged {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ObjectID < out[j].ObjectID })
	return out
}

// OpsByKinds returns all memory operations matching any of kinds.
func (s *MemFactStore) OpsByKinds(kinds ...ssadb.MemOpKind) []*ssadb.IrMemOp {
	if s == nil || len(kinds) == 0 {
		return nil
	}
	if s.mode == ProgramCacheMemory {
		s.mu.Lock()
		s.ensureOpIndexesLocked(true)
		var out []*ssadb.IrMemOp
		for _, kind := range kinds {
			for _, op := range s.opsByKind[kind] {
				copied := *op
				out = append(out, &copied)
			}
		}
		s.mu.Unlock()
		sort.Slice(out, func(i, j int) bool {
			if out[i].SiteID != out[j].SiteID {
				return out[i].SiteID < out[j].SiteID
			}
			return out[i].ArgOrdinal < out[j].ArgOrdinal
		})
		return out
	}

	kindSet := make(map[ssadb.MemOpKind]struct{}, len(kinds))
	for _, k := range kinds {
		kindSet[k] = struct{}{}
	}
	s.mu.RLock()
	var local []*ssadb.IrMemOp
	for _, op := range s.ops {
		if _, ok := kindSet[ssadb.MemOpKind(op.OpKind)]; ok {
			copied := *op
			local = append(local, &copied)
		}
	}
	s.mu.RUnlock()

	dbRows := ssadb.QueryIrMemOpsByKinds(s.rawDB(), s.programName, kinds...)
	if len(local) == 0 {
		return dbRows
	}
	merged := make(map[memOpKey]*ssadb.IrMemOp, len(dbRows)+len(local))
	for _, r := range dbRows {
		merged[memOpKey{r.SiteID, r.OpKind, r.ArgOrdinal}] = r
	}
	for _, r := range local {
		merged[memOpKey{r.SiteID, r.OpKind, r.ArgOrdinal}] = r
	}
	out := make([]*ssadb.IrMemOp, 0, len(merged))
	for _, r := range merged {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SiteID != out[j].SiteID {
			return out[i].SiteID < out[j].SiteID
		}
		return out[i].ArgOrdinal < out[j].ArgOrdinal
	})
	return out
}

// OpsByFunc returns all memory operations in funcID, ordered by block/inst_order.
func (s *MemFactStore) OpsByFunc(funcID int64) []*ssadb.IrMemOp {
	if s == nil || funcID <= 0 {
		return nil
	}
	if s.mode == ProgramCacheMemory {
		s.mu.Lock()
		s.ensureOpIndexesLocked(false)
		src := s.opsByFunc[funcID]
		out := make([]*ssadb.IrMemOp, len(src))
		for i, op := range src {
			copied := *op
			out[i] = &copied
		}
		s.mu.Unlock()
		return out
	}

	s.readMu.RLock()
	if s.funcOpsCache != nil {
		if cached, ok := s.funcOpsCache[funcID]; ok {
			s.readMu.RUnlock()
			return cached
		}
	}
	s.readMu.RUnlock()

	dbRows := ssadb.QueryIrMemOpsByFunc(s.rawDB(), s.programName, funcID)
	s.mu.RLock()
	for _, op := range s.ops {
		if op.FuncID == funcID {
			copied := *op
			dbRows = append(dbRows, &copied)
		}
	}
	s.mu.RUnlock()

	s.readMu.Lock()
	if s.funcOpsCache == nil || len(s.funcOpsCache) >= memReadFuncCacheCap {
		s.funcOpsCache = make(map[int64][]*ssadb.IrMemOp, 32)
	}
	s.funcOpsCache[funcID] = dbRows
	s.readMu.Unlock()
	return dbRows
}

// ForEachOpByFunc visits the memory operations recorded for funcID without
// copying the bucket. Returning false stops the walk. The callback must not
// call back into the store; a whole-image conversion calls this once per
// function and the copy otherwise dominates the run's allocations.
func (s *MemFactStore) ForEachOpByFunc(funcID int64, visit func(*ssadb.IrMemOp) bool) {
	if s == nil || funcID <= 0 || visit == nil {
		return
	}
	if s.mode == ProgramCacheMemory {
		s.mu.Lock()
		s.ensureOpIndexesLocked(false)
		for _, op := range s.opsByFunc[funcID] {
			if !visit(op) {
				break
			}
		}
		s.mu.Unlock()
		return
	}
	for _, op := range s.OpsByFunc(funcID) {
		if !visit(op) {
			break
		}
	}
}

// OpsByTarget returns all memory operations acting on targetID.
func (s *MemFactStore) OpsByTarget(targetID int64) []*ssadb.IrMemOp {
	if s == nil || targetID <= 0 {
		return nil
	}
	if s.mode == ProgramCacheMemory {
		s.mu.Lock()
		s.ensureOpIndexesLocked(true)
		src := s.opsByTarget[targetID]
		out := make([]*ssadb.IrMemOp, len(src))
		for i, op := range src {
			copied := *op
			out[i] = &copied
		}
		s.mu.Unlock()
		return out
	}
	dbRows := ssadb.QueryIrMemOpsByTarget(s.rawDB(), s.programName, targetID)
	s.mu.RLock()
	if s.opsByTarget != nil {
		for _, op := range s.opsByTarget[targetID] {
			copied := *op
			dbRows = append(dbRows, &copied)
		}
	} else {
		for _, op := range s.ops {
			if op.TargetID == targetID {
				copied := *op
				dbRows = append(dbRows, &copied)
			}
		}
	}
	s.mu.RUnlock()
	return dbRows
}

// OpsBySite returns all memory operations recorded at siteID.
func (s *MemFactStore) OpsBySite(siteID int64) []*ssadb.IrMemOp {
	if s == nil || siteID <= 0 {
		return nil
	}
	if s.mode == ProgramCacheMemory {
		s.mu.Lock()
		s.ensureOpIndexesLocked(false)
		src := s.opsBySite[siteID]
		out := make([]*ssadb.IrMemOp, len(src))
		for i, op := range src {
			copied := *op
			out[i] = &copied
		}
		s.mu.Unlock()
		return out
	}
	dbRows := ssadb.QueryIrMemOpsBySite(s.rawDB(), s.programName, siteID)
	s.mu.RLock()
	if s.opsBySite != nil {
		for _, op := range s.opsBySite[siteID] {
			copied := *op
			dbRows = append(dbRows, &copied)
		}
	} else {
		for _, op := range s.ops {
			if op.SiteID == siteID {
				copied := *op
				dbRows = append(dbRows, &copied)
			}
		}
	}
	s.mu.RUnlock()
	return dbRows
}

// AliasEdgesByDst returns supplementary alias edges defining dstID.
func (s *MemFactStore) AliasEdgesByDst(dstID int64) []*ssadb.IrAliasEdge {
	if s == nil || dstID <= 0 {
		return nil
	}
	if s.mode == ProgramCacheMemory {
		s.mu.Lock()
		s.ensureEdgeIndexesLocked()
		src := s.edgesByDst[dstID]
		out := make([]*ssadb.IrAliasEdge, len(src))
		for i, e := range src {
			copied := *e
			out[i] = &copied
		}
		s.mu.Unlock()
		return out
	}

	s.readMu.RLock()
	if s.dstEdgeCache != nil {
		if cached, ok := s.dstEdgeCache[dstID]; ok {
			s.readMu.RUnlock()
			return cached
		}
	}
	s.readMu.RUnlock()

	dbRows := ssadb.QueryIrAliasEdgesByDst(s.rawDB(), s.programName, dstID)
	s.mu.RLock()
	if s.edgesByDst != nil {
		for _, e := range s.edgesByDst[dstID] {
			copied := *e
			dbRows = append(dbRows, &copied)
		}
	} else {
		for _, e := range s.edges {
			if e.DstID == dstID {
				copied := *e
				dbRows = append(dbRows, &copied)
			}
		}
	}
	s.mu.RUnlock()

	s.readMu.Lock()
	if s.dstEdgeCache == nil || len(s.dstEdgeCache) >= memReadEdgeCacheCap {
		s.dstEdgeCache = make(map[int64][]*ssadb.IrAliasEdge, 64)
	}
	s.dstEdgeCache[dstID] = dbRows
	s.readMu.Unlock()
	return dbRows
}

// AliasEdgesBySrc returns supplementary alias edges derived from srcID.
func (s *MemFactStore) AliasEdgesBySrc(srcID int64) []*ssadb.IrAliasEdge {
	if s == nil || srcID <= 0 {
		return nil
	}
	if s.mode == ProgramCacheMemory {
		s.mu.Lock()
		s.ensureEdgeIndexesLocked()
		src := s.edgesBySrc[srcID]
		out := make([]*ssadb.IrAliasEdge, len(src))
		for i, e := range src {
			copied := *e
			out[i] = &copied
		}
		s.mu.Unlock()
		return out
	}

	s.readMu.RLock()
	if s.srcEdgeCache != nil {
		if cached, ok := s.srcEdgeCache[srcID]; ok {
			s.readMu.RUnlock()
			return cached
		}
	}
	s.readMu.RUnlock()

	dbRows := ssadb.QueryIrAliasEdgesBySrc(s.rawDB(), s.programName, srcID)
	s.mu.RLock()
	if s.edgesBySrc != nil {
		for _, e := range s.edgesBySrc[srcID] {
			copied := *e
			dbRows = append(dbRows, &copied)
		}
	} else {
		for _, e := range s.edges {
			if e.SrcID == srcID {
				copied := *e
				dbRows = append(dbRows, &copied)
			}
		}
	}
	s.mu.RUnlock()

	s.readMu.Lock()
	if s.srcEdgeCache == nil || len(s.srcEdgeCache) >= memReadEdgeCacheCap {
		s.srcEdgeCache = make(map[int64][]*ssadb.IrAliasEdge, 64)
	}
	s.srcEdgeCache[srcID] = dbRows
	s.readMu.Unlock()
	return dbRows
}

// AliasEdgesByFunc returns supplementary alias edges recorded in funcID.
func (s *MemFactStore) AliasEdgesByFunc(funcID int64) []*ssadb.IrAliasEdge {
	if s == nil || funcID <= 0 {
		return nil
	}
	if s.mode == ProgramCacheMemory {
		s.mu.Lock()
		s.ensureEdgeIndexesLocked()
		src := s.edgesByFunc[funcID]
		out := make([]*ssadb.IrAliasEdge, len(src))
		for i, e := range src {
			copied := *e
			out[i] = &copied
		}
		s.mu.Unlock()
		return out
	}

	s.readMu.RLock()
	if s.funcEdgesCache != nil {
		if cached, ok := s.funcEdgesCache[funcID]; ok {
			s.readMu.RUnlock()
			return cached
		}
	}
	s.readMu.RUnlock()

	dbRows := ssadb.QueryIrAliasEdgesByFunc(s.rawDB(), s.programName, funcID)
	s.mu.RLock()
	for _, e := range s.edges {
		if e.FuncID == funcID {
			copied := *e
			dbRows = append(dbRows, &copied)
		}
	}
	s.mu.RUnlock()

	s.readMu.Lock()
	if s.funcEdgesCache == nil || len(s.funcEdgesCache) >= memReadFuncCacheCap {
		s.funcEdgesCache = make(map[int64][]*ssadb.IrAliasEdge, 32)
	}
	s.funcEdgesCache[funcID] = dbRows
	s.readMu.Unlock()
	return dbRows
}

// MemStoreRecord is one compile-time store through an address. LowIR uses it
// to fold reloads and to replay a callee's writes at a call site.
type MemStoreRecord struct {
	ObjectID  int64
	Key       string
	ValueID   int64
	SiteID    int64
	FuncID    int64
	BlockID   int64
	InstOrder int64
}

// RecordStore logs a store through address into the transient compile-time
// store log. The record is not persisted; relational ops/edges remain the
// durable representation.
func (s *MemFactStore) RecordStore(record MemStoreRecord) {
	if s == nil || record.ObjectID <= 0 || record.ValueID <= 0 {
		return
	}
	s.mu.Lock()
	if s.stores == nil {
		s.stores = make(map[int64][]MemStoreRecord)
	}
	if s.storePos == nil {
		s.storePos = make(map[int64]map[string]int)
	}
	positions := s.storePos[record.ObjectID]
	if positions == nil {
		positions = make(map[string]int)
		s.storePos[record.ObjectID] = positions
	}
	if position, ok := positions[record.Key]; ok {
		s.stores[record.ObjectID][position] = record
	} else {
		positions[record.Key] = len(s.stores[record.ObjectID])
		s.stores[record.ObjectID] = append(s.stores[record.ObjectID], record)
	}
	if record.FuncID > 0 {
		if s.storesByFunc == nil {
			s.storesByFunc = make(map[int64][]MemStoreRecord)
		}
		if s.storeFuncPos == nil {
			s.storeFuncPos = make(map[int64]map[memStoreKey]int)
		}
		funcPositions := s.storeFuncPos[record.FuncID]
		if funcPositions == nil {
			funcPositions = make(map[memStoreKey]int)
			s.storeFuncPos[record.FuncID] = funcPositions
		}
		key := memStoreKey{objectID: record.ObjectID, key: record.Key}
		if position, ok := funcPositions[key]; ok {
			s.storesByFunc[record.FuncID][position] = record
		} else {
			funcPositions[key] = len(s.storesByFunc[record.FuncID])
			s.storesByFunc[record.FuncID] = append(s.storesByFunc[record.FuncID], record)
		}
	}
	s.storesDirty = true
	s.mu.Unlock()
}

// StoresOf returns the compile-time stores recorded for objectID.
func (s *MemFactStore) StoresOf(objectID int64) []MemStoreRecord {
	if s == nil || objectID <= 0 {
		return nil
	}
	s.mu.RLock()
	records := s.stores[objectID]
	out := make([]MemStoreRecord, len(records))
	copy(out, records)
	s.mu.RUnlock()
	return out
}

// StoresByFunc returns the compile-time stores recorded inside funcID.
func (s *MemFactStore) StoresByFunc(funcID int64) []MemStoreRecord {
	if s == nil || funcID <= 0 {
		return nil
	}
	s.mu.RLock()
	records := s.storesByFunc[funcID]
	out := make([]MemStoreRecord, len(records))
	copy(out, records)
	s.mu.RUnlock()
	return out
}

// LatestStore returns the newest compile-time store to objectID[key].
func (s *MemFactStore) LatestStore(objectID int64, key string) (MemStoreRecord, bool) {
	if s == nil || objectID <= 0 {
		return MemStoreRecord{}, false
	}
	s.mu.RLock()
	records := s.stores[objectID]
	var best MemStoreRecord
	found := false
	for _, record := range records {
		if record.Key != key {
			continue
		}
		if !found || record.InstOrder >= best.InstOrder || best.InstOrder == 0 {
			best = record
			found = true
		}
	}
	s.mu.RUnlock()
	return best, found
}

// AllObjects returns every memory object known to the store.
func (s *MemFactStore) AllObjects() []*ssadb.IrMemObject {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	var local []*ssadb.IrMemObject
	for _, obj := range s.objects {
		if obj == nil {
			continue
		}
		copied := *obj
		local = append(local, &copied)
	}
	mode := s.mode
	s.mu.RUnlock()

	if mode == ProgramCacheMemory || s.programName == "" {
		sort.Slice(local, func(i, j int) bool { return local[i].ObjectID < local[j].ObjectID })
		return local
	}
	dbRows := ssadb.QueryIrMemObjectsByProgram(s.rawDB(), s.programName)
	if len(local) == 0 {
		return dbRows
	}
	merged := make(map[int64]*ssadb.IrMemObject, len(dbRows)+len(local))
	for _, row := range dbRows {
		merged[row.ObjectID] = row
	}
	for _, row := range local {
		merged[row.ObjectID] = row
	}
	out := make([]*ssadb.IrMemObject, 0, len(merged))
	for _, row := range merged {
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ObjectID < out[j].ObjectID })
	return out
}

// AllOps returns every memory operation known to the store.
func (s *MemFactStore) AllOps() []*ssadb.IrMemOp {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	var local []*ssadb.IrMemOp
	for _, op := range s.ops {
		if op == nil {
			continue
		}
		copied := *op
		local = append(local, &copied)
	}
	mode := s.mode
	s.mu.RUnlock()

	if mode == ProgramCacheMemory || s.programName == "" {
		sort.Slice(local, func(i, j int) bool {
			if local[i].SiteID != local[j].SiteID {
				return local[i].SiteID < local[j].SiteID
			}
			return local[i].ArgOrdinal < local[j].ArgOrdinal
		})
		return local
	}
	dbRows := ssadb.QueryIrMemOpsByProgram(s.rawDB(), s.programName)
	if len(local) == 0 {
		return dbRows
	}
	merged := make(map[memOpKey]*ssadb.IrMemOp, len(dbRows)+len(local))
	for _, row := range dbRows {
		merged[memOpKey{row.SiteID, row.OpKind, row.ArgOrdinal}] = row
	}
	for _, row := range local {
		merged[memOpKey{row.SiteID, row.OpKind, row.ArgOrdinal}] = row
	}
	out := make([]*ssadb.IrMemOp, 0, len(merged))
	for _, row := range merged {
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SiteID != out[j].SiteID {
			return out[i].SiteID < out[j].SiteID
		}
		return out[i].ArgOrdinal < out[j].ArgOrdinal
	})
	return out
}

// AllAliasEdges returns every supplementary alias edge known to the store.
func (s *MemFactStore) AllAliasEdges() []*ssadb.IrAliasEdge {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	var local []*ssadb.IrAliasEdge
	for _, edge := range s.edges {
		if edge == nil {
			continue
		}
		copied := *edge
		local = append(local, &copied)
	}
	mode := s.mode
	s.mu.RUnlock()

	if mode == ProgramCacheMemory || s.programName == "" {
		sort.Slice(local, func(i, j int) bool {
			if local[i].DstID != local[j].DstID {
				return local[i].DstID < local[j].DstID
			}
			return local[i].SrcID < local[j].SrcID
		})
		return local
	}
	dbRows := ssadb.QueryIrAliasEdgesByProgram(s.rawDB(), s.programName)
	if len(local) == 0 {
		return dbRows
	}
	merged := make(map[aliasEdgeKey]*ssadb.IrAliasEdge, len(dbRows)+len(local))
	for _, row := range dbRows {
		merged[aliasEdgeKey{row.DstID, row.SrcID, row.EdgeKind, row.ConstOffset}] = row
	}
	for _, row := range local {
		merged[aliasEdgeKey{row.DstID, row.SrcID, row.EdgeKind, row.ConstOffset}] = row
	}
	out := make([]*ssadb.IrAliasEdge, 0, len(merged))
	for _, row := range merged {
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DstID != out[j].DstID {
			return out[i].DstID < out[j].DstID
		}
		return out[i].SrcID < out[j].SrcID
	})
	return out
}

// remapInstructions is the memory-mode counterpart of the final database
// pass. Readers can hold a row pointer, so replace changed rows by copies.
// Targets are already terminal IDs and never need a second rewrite.
func (s *MemFactStore) remapInstructions(targets map[int64]int64) error {
	if len(targets) == 0 {
		return nil
	}
	live := func(id int64) int64 {
		if dest, ok := targets[id]; ok {
			return dest
		}
		return id
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// A canonical row can itself have a folded size. Rewrite operands
	// first, then merge owners in the same order as the database pass.
	var owners []int64
	for id, object := range s.objects {
		dst, size := live(id), live(object.SizeValueID)
		if dst > 0 && object.SizeValueID > 0 && size == 0 {
			return fmt.Errorf("live memory object %d lost size operand %d", dst, object.SizeValueID)
		}
		if dst != id {
			owners = append(owners, id)
		}
		if size != object.SizeValueID {
			row := *object
			row.SizeValueID = size
			s.objects[id] = &row
		}
	}
	sort.Slice(owners, func(i, j int) bool { return owners[i] < owners[j] })
	for _, id := range owners {
		row := *s.objects[id]
		delete(s.objects, id)
		dst := live(id)
		if dst <= 0 {
			continue
		}
		row.ObjectID = dst
		if existing := s.objects[dst]; existing != nil {
			merged := *existing
			merged.MergeFacts(row)
			row = merged
		}
		s.objects[dst] = &row
	}
	// Resolve sources before destinations, just like instructionReferences.
	for _, source := range []bool{true, false} {
		var keys []aliasEdgeKey
		for key := range s.edges {
			if (source && live(key.srcID) != key.srcID) || (!source && live(key.dstID) != key.dstID) {
				keys = append(keys, key)
			}
		}
		sort.Slice(keys, func(i, j int) bool {
			if source {
				return keys[i].srcID < keys[j].srcID
			}
			return keys[i].dstID < keys[j].dstID
		})
		for _, key := range keys {
			row := *s.edges[key]
			delete(s.edges, key)
			s.invalidateMemoryIndexesLocked()
			if source {
				key.srcID = live(key.srcID)
			} else {
				key.dstID = live(key.dstID)
			}
			if key.srcID <= 0 || key.dstID <= 0 || key.srcID == key.dstID {
				continue
			}
			row.DstID, row.SrcID = key.dstID, key.srcID
			if existing := s.edges[key]; existing != nil {
				merged := *existing
				merged.MergeFacts(row)
				row = merged
			}
			s.edges[key] = &row
		}
	}
	var moved []ssadb.IrMemOp
	for key, op := range s.ops {
		site, target, aux := live(key.siteID), live(op.TargetID), live(op.AuxValueID)
		if site == key.siteID && target == op.TargetID && aux == op.AuxValueID {
			continue
		}
		if site > 0 && (op.TargetID > 0 && target == 0 || op.AuxValueID > 0 && aux == 0) {
			return fmt.Errorf("live memory operation %d lost its operand", site)
		}
		s.invalidateMemoryIndexesLocked()
		delete(s.ops, key)
		if site <= 0 {
			continue
		}
		row := *op
		row.TargetID, row.AuxValueID = target, aux
		if site == key.siteID {
			s.ops[key] = &row
			continue
		}
		moved = append(moved, row)
	}
	sort.Slice(moved, func(i, j int) bool { return memOpBucketLess(&moved[i], &moved[j]) })
	for i := range moved {
		op := &moved[i]
		op.SiteID = live(op.SiteID)
		ord := memOpOrdinalKey{op.SiteID, op.OpKind}
		key := memOpKey{op.SiteID, op.OpKind, op.ArgOrdinal}
		if s.ops[key] != nil {
			op.ArgOrdinal = s.opOrdinals[ord]
			key.argOrdinal = op.ArgOrdinal
		}
		s.opOrdinals[ord] = max(s.opOrdinals[ord], op.ArgOrdinal+1)
		s.ops[key] = op
	}
	return nil
}

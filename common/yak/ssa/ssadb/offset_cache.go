package ssadb

import (
	"strings"
	"sync"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils"
)

// offsetReadCacheCapacity bounds how many value-id snapshots stay cached. Each
// entry is an immutable copy of the rows for one (program, value) pair. The
// default preload stores only non-empty snapshots, so a miss during compilation
// cannot hide a later insert; the read-mode preload may additionally record a
// negative entry (see offsetNegativeCacheCapacity).
// 4096 slots cover ordinary dataflow reuse, but a single struct rule can
// touch tens of thousands of catch exceptions. Keep that one preload batch
// resident instead of evicting it immediately.
const offsetReadCacheCapacity = 65536

// offsetNegativeCacheCapacity bounds how many "this value has no offset rows"
// markers stay cached. A read scan asks for offsets once per value id and most
// values never got a binding, so without negative caching one scan re-issues
// the same empty lookup tens of thousands of times. Markers share the offset
// generation with positive snapshots, so any write retires them.
const offsetNegativeCacheCapacity = 131072

// offsetCacheKey binds a cached snapshot to one program and to one generation
// of that program's offsets. Instruction ids are only unique inside a program,
// so a key without the program would let two concurrent compile projects answer
// each other's lookups. The generation bumps on every offset write batch, so a
// stale snapshot becomes unreachable instead of having to be hunted down.
type offsetCacheKey struct {
	program    string
	generation int64
	valueID    int64
}

var (
	initOffsetCacheOnce sync.Once
	offsetCache         *utils.CacheExWithKey[offsetCacheKey, []*IrOffset]

	initOffsetNegativeCacheOnce sync.Once
	offsetNegativeCache         *utils.CacheExWithKey[offsetCacheKey, struct{}]

	offsetCacheGenerationMu sync.Mutex
	offsetCacheGenerations  = make(map[string]int64)
)

func offsetReadCache() *utils.CacheExWithKey[offsetCacheKey, []*IrOffset] {
	initOffsetCacheOnce.Do(func() {
		offsetCache = utils.NewCacheExWithKey[offsetCacheKey, []*IrOffset](
			utils.WithCacheCapacity(offsetReadCacheCapacity),
			utils.WithCacheTTL(irCacheTTL),
		)
	})
	return offsetCache
}

func offsetReadNegativeCache() *utils.CacheExWithKey[offsetCacheKey, struct{}] {
	initOffsetNegativeCacheOnce.Do(func() {
		offsetNegativeCache = utils.NewCacheExWithKey[offsetCacheKey, struct{}](
			utils.WithCacheCapacity(offsetNegativeCacheCapacity),
			utils.WithCacheTTL(irCacheTTL),
		)
	})
	return offsetNegativeCache
}

// offsetCacheGeneration returns the current offset generation of a program.
func offsetCacheGeneration(program string) int64 {
	offsetCacheGenerationMu.Lock()
	defer offsetCacheGenerationMu.Unlock()
	return offsetCacheGenerations[program]
}

// invalidateOffsetCache retires every snapshot of one program. Old keys stay
// unreadable and leave through the cache TTL or capacity, so no key has to be
// scanned. A program without a generation entry starts at zero.
func invalidateOffsetCache(programName string) {
	program := strings.TrimSpace(programName)
	if program == "" {
		return
	}
	offsetCacheGenerationMu.Lock()
	offsetCacheGenerations[program]++
	offsetCacheGenerationMu.Unlock()
}

// forgetOffsetCacheProgram drops the generation entry of a deleted program.
func forgetOffsetCacheProgram(programName string) {
	program := strings.TrimSpace(programName)
	if program == "" {
		return
	}
	invalidateOffsetCache(program)
	offsetCacheGenerationMu.Lock()
	delete(offsetCacheGenerations, program)
	offsetCacheGenerationMu.Unlock()
}

// PreloadOffsetsByValueIDs loads every current binding for the requested values
// in chunked native queries and retains non-empty snapshots for read-mode reuse.
// A value with no rows is left uncached. Legacy schemas return the native error
// so callers keep the per-variable GORM fallback.
func PreloadOffsetsByValueIDs(db *gorm.DB, programName string, valueIDs []int64) error {
	return preloadOffsetsByValueIDs(db, programName, valueIDs, false)
}

// PreloadOffsetsByValueIDsForRead is the scan read path. It additionally caches
// an empty snapshot for values without bindings, and skips values that already
// have a snapshot in the current generation. Both let one batch preload replace
// the per-variable lookups that analysis otherwise issues for every instruction.
// The caller must not rely on a later insert being visible without a write; any
// offset write batch bumps the generation and retires these entries.
func PreloadOffsetsByValueIDsForRead(db *gorm.DB, programName string, valueIDs []int64) error {
	return preloadOffsetsByValueIDs(db, programName, valueIDs, true)
}

func preloadOffsetsByValueIDs(db *gorm.DB, programName string, valueIDs []int64, cacheEmpty bool) error {
	if db == nil {
		db = GetDB()
	}
	program := strings.TrimSpace(programName)
	if program == "" {
		// Keep the historical cross-program lookup. It cannot be cached because
		// the snapshot is not bound to a program.
		_, err := nativeGetOffsetsByValueIDs(db, program, valueIDs)
		return err
	}

	generation := offsetCacheGeneration(program)
	positive := offsetReadCache()
	var negative *utils.CacheExWithKey[offsetCacheKey, struct{}]
	if cacheEmpty {
		negative = offsetReadNegativeCache()
	}
	pending := make([]int64, 0, len(valueIDs))
	for _, valueID := range compactPositiveIDs(valueIDs) {
		key := offsetCacheKey{program: program, generation: generation, valueID: valueID}
		if _, ok := positive.Get(key); ok {
			continue
		}
		if negative != nil {
			if _, ok := negative.Get(key); ok {
				continue
			}
		}
		pending = append(pending, valueID)
	}
	if len(pending) == 0 {
		return nil
	}

	rows, err := nativeGetOffsetsByValueIDs(db, program, pending)
	if err != nil {
		return err
	}
	grouped := make(map[int64][]*IrOffset, len(pending))
	for _, row := range rows {
		if row == nil || row.ProgramName != program {
			continue
		}
		grouped[row.ValueID] = append(grouped[row.ValueID], cloneOffset(row))
	}
	for valueID, bindings := range grouped {
		if len(bindings) == 0 {
			continue
		}
		positive.Set(offsetCacheKey{program: program, generation: generation, valueID: valueID}, bindings)
	}
	if negative != nil {
		for _, valueID := range pending {
			if _, ok := grouped[valueID]; ok {
				continue
			}
			negative.Set(offsetCacheKey{program: program, generation: generation, valueID: valueID}, struct{}{})
		}
	}
	return nil
}

func cachedOffsetsByVariable(programName, name string, valueID int64) ([]*IrOffset, bool) {
	program := strings.TrimSpace(programName)
	if program == "" || valueID <= 0 {
		return nil, false
	}
	key := offsetCacheKey{program: program, generation: offsetCacheGeneration(program), valueID: valueID}
	rows, ok := offsetReadCache().Get(key)
	if !ok {
		// A negative entry records that this value had no rows at this
		// generation; answer the lookup without another query.
		if _, negative := offsetReadNegativeCache().Get(key); negative {
			return nil, true
		}
		return nil, false
	}
	out := make([]*IrOffset, 0, len(rows))
	for _, row := range rows {
		if row != nil && row.VariableName == name {
			out = append(out, cloneOffset(row))
		}
	}
	return out, true
}

func cloneOffset(row *IrOffset) *IrOffset {
	if row == nil {
		return nil
	}
	copied := *row
	return &copied
}

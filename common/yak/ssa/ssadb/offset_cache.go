package ssadb

import (
	"strings"
	"sync"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils"
)

// offsetReadCacheCapacity bounds how many value-id snapshots stay cached. Each
// entry is an immutable copy of the rows for one (program, value) pair.
// Only read-mode batch preloads reuse an empty entry.
// 4096 slots cover ordinary dataflow reuse, but a single struct rule can
// touch tens of thousands of catch exceptions. Keep that one preload batch
// resident instead of evicting it immediately.
const offsetReadCacheCapacity = 65536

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

	offsetCacheGenerationMu sync.RWMutex
	offsetCacheGenerations  = make(map[string]int64)
	nextOffsetGeneration    int64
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

// offsetCacheGeneration returns the current offset generation of a program.
func offsetCacheGeneration(program string) int64 {
	offsetCacheGenerationMu.RLock()
	generation, ok := offsetCacheGenerations[program]
	offsetCacheGenerationMu.RUnlock()
	if ok {
		return generation
	}
	offsetCacheGenerationMu.Lock()
	defer offsetCacheGenerationMu.Unlock()
	generation, ok = offsetCacheGenerations[program]
	if !ok {
		nextOffsetGeneration++
		generation = nextOffsetGeneration
		offsetCacheGenerations[program] = generation
	}
	return generation
}

// invalidateOffsetCache retires every snapshot of one program. Old keys stay
// unreadable and leave through the cache TTL or capacity, so no key has to be
// scanned. The next read allocates a fresh process-wide generation number.
func invalidateOffsetCache(programName string) {
	program := strings.TrimSpace(programName)
	if program == "" {
		return
	}
	suffix := "\x00" + program
	offsetCacheGenerationMu.Lock()
	delete(offsetCacheGenerations, program)
	for key := range offsetCacheGenerations {
		if strings.HasSuffix(key, suffix) {
			delete(offsetCacheGenerations, key)
		}
	}
	offsetCacheGenerationMu.Unlock()
}

// forgetOffsetCacheProgram drops the generation entry of a deleted program.
func forgetOffsetCacheProgram(programName string) {
	invalidateOffsetCache(programName)
}

// PreloadOffsetsByValueIDs loads every current binding for the requested values
// in chunked native queries and retains non-empty snapshots for read-mode reuse.
// A value with no rows is left uncached. Legacy schemas return the native error
// so callers keep the per-variable GORM fallback.
func PreloadOffsetsByValueIDs(db *gorm.DB, programName string, valueIDs []int64) error {
	return preloadOffsets(db, programName, valueIDs, false)
}

// PreloadOffsetsByValueIDsForRead skips values already checked in this read
// generation, including relation keys with no variable bindings.
func PreloadOffsetsByValueIDsForRead(db *gorm.DB, programName string, valueIDs []int64) error {
	return preloadOffsets(db, programName, valueIDs, true)
}

func preloadOffsets(db *gorm.DB, programName string, valueIDs []int64, readOnly bool) error {
	if len(valueIDs) == 0 {
		return nil
	}
	if db == nil {
		db = GetDB()
	}
	db = programIRDB(db, programName)
	program := strings.TrimSpace(programName)
	if program == "" {
		_, err := nativeGetOffsetsByValueIDs(db, program, valueIDs)
		return err
	}
	// Capture the generation before the query. A write that races the read
	// must retire its result even if the read publishes last.
	key := shardCacheKey(db, program)
	generation := offsetCacheGeneration(key)
	cache := offsetReadCache()
	if readOnly {
		var missing []int64
		for _, id := range valueIDs {
			if id > 0 {
				if _, ok := cache.Get(offsetCacheKey{key, generation, id}); !ok {
					missing = append(missing, id)
				}
			}
		}
		if len(missing) == 0 {
			return nil
		}
		valueIDs = missing
	}
	rows, err := nativeGetOffsetsByValueIDs(db, program, valueIDs)
	if err != nil {
		return err
	}
	grouped := make(map[int64][]*IrOffset)
	if readOnly {
		for _, id := range valueIDs {
			grouped[id] = nil
		}
	}
	for _, row := range rows {
		if row == nil || row.ProgramName != program {
			continue
		}
		grouped[row.ValueID] = append(grouped[row.ValueID], cloneOffset(row))
	}
	for valueID, bindings := range grouped {
		cache.Set(offsetCacheKey{program: key, generation: generation, valueID: valueID}, bindings)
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
	// Empty entries are hints for read-mode batch preload only. Scalar
	// callers also serve writers, including single-row writes.
	if !ok || len(rows) == 0 {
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

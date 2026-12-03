package ssadb

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/samber/lo"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/bizhelper"
	"golang.org/x/sync/singleflight"
)

// irCacheCapacity is the per-program row cache size in entries. A rule scan
// re-reads the same IrCode rows while it walks relations, and every miss is a
// random index probe plus a heap fetch of a wide row (~1.2s per small batch on
// a cold PostgreSQL store). Deployment can size it for the scanned program.
var irCacheCapacity = ssaIRCacheCapacity()

func ssaIRCacheCapacity() uint64 {
	if raw := os.Getenv("YAK_SSA_IR_CACHE_ENTRIES"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			return uint64(n)
		}
	}
	return 100000
}

const ( // 10w
	irCacheTTL = 5 * time.Minute // 5 minute

	// ProgramCacheCapacity = 20 // 20 programs
	ProgramCacheTTL = 10 * time.Minute // 30 minute

	irRelationCount = 5
)

var irTypeSingleFlight singleflight.Group
var irTypeCaches = sync.OnceValue(newProgramRowCache[*IrType])

var irCodeSingleFlight singleflight.Group
var irCodeReadAhead singleflight.Group
var irCodeCaches = sync.OnceValue(newProgramRowCache[*IrCode])

var programRowCacheMu sync.Mutex

// programRowCacheCapacity bounds how many programs keep a child cache.
//
// Each child starts two background goroutines and retains that program's
// cached IrCode/IrType rows. A test binary compiles hundreds of short-lived
// programs, and ProgramCacheTTL (10 minutes) never expires them during a run,
// so the live heap and the goroutine count grew for the whole process. The
// expiry callback below closes the evicted child, so a bounded parent is what
// actually reclaims those workers.
const programRowCacheCapacity = 32

// A parent entry owns its child cache's two background workers. Dropping a
// pointer alone leaves those workers (and their cached rows) alive indefinitely.
func newProgramRowCache[T any]() *utils.CacheEx[*utils.CacheExWithKey[int64, T]] {
	parent := utils.NewCacheEx[*utils.CacheExWithKey[int64, T]](
		utils.WithCacheTTL(ProgramCacheTTL),
		utils.WithCacheCapacity(programRowCacheCapacity),
	)
	parent.SetExpirationCallback(func(_ string, child *utils.CacheExWithKey[int64, T], _ utils.EvictionReason) {
		if child != nil {
			child.Close()
		}
	})
	return parent
}

func getProgramRowCache[T any](parent *utils.CacheEx[*utils.CacheExWithKey[int64, T]], name string) *utils.CacheExWithKey[int64, T] {
	if child, ok := parent.Get(name); ok {
		return child
	}
	programRowCacheMu.Lock()
	defer programRowCacheMu.Unlock()
	if child, ok := parent.Get(name); ok {
		return child
	}
	child := utils.NewCacheExWithKey[int64, T](utils.WithCacheCapacity(irCacheCapacity), utils.WithCacheTTL(irCacheTTL))
	// GetOrLoad retains completed flight results separately from TTL entries;
	// using it here would resurrect a closed child after parent eviction.
	parent.Set(name, child)
	return child
}

func GetIrTypeCache(progName string) *utils.CacheExWithKey[int64, *IrType] {
	return getProgramRowCache(irTypeCaches(), progName)
}

// dropProgramRowCache removes one program's child cache and stops its workers.
//
// A child owns two background goroutines (the flight cleanup ticker and the
// ttlcache eviction loop). Dropping the parent's pointer alone left both
// running for the rest of the process: a syntaxflow package run created one
// child per compiled program and leaked 2,288 goroutines, which the GC then
// had to scan on every cycle.
func dropProgramRowCache[T any](parent *utils.CacheEx[*utils.CacheExWithKey[int64, T]], name string) {
	if parent == nil {
		return
	}
	suffix := "\x00" + name
	var keys []string
	parent.ForEach(func(key string, _ *utils.CacheExWithKey[int64, T]) {
		if key == name || strings.HasSuffix(key, suffix) {
			keys = append(keys, key)
		}
	})
	for _, key := range keys {
		if child, ok := parent.Get(key); ok && child != nil {
			child.Close()
		}
		parent.Delete(key)
	}
}

func deleteCache(progName string) {
	dropProgramRowCache(irCodeCaches(), progName)
	dropProgramRowCache(irTypeCaches(), progName)
	DropIrConstValueCache(progName)
	dropIrCodeWriteCounter(progName)
	invalidateOffsetCache(progName)
	forgetOffsetCacheProgram(progName)
}

func GetIrCodeCache(progName string) *utils.CacheExWithKey[int64, *IrCode] {
	return getProgramRowCache(irCodeCaches(), progName)
}

func GetIrCodeCacheForDB(db *gorm.DB, name string) *utils.CacheExWithKey[int64, *IrCode] {
	return GetIrCodeCache(shardCacheKey(db, name))
}

func dbKey(programName string, id int64) string {
	return fmt.Sprintf("%s_%d", programName, id)
}

func GetIrCodeById(db *gorm.DB, progName string, id int64) *IrCode {
	if id == -1 {
		return nil
	}

	db = programIRDB(db, progName)
	cache := GetIrCodeCacheForDB(db, progName)

	// 先检查缓存
	if ir, ok := cache.Get(id); ok {
		return ir
	}

	// 使用singleflight确保同时只有一个协程查询相同的key
	key := dbKey(shardCacheKey(db, progName), id)
	result, _, _ := irCodeSingleFlight.Do(key, func() (interface{}, error) {
		// 再次检查缓存，防止在等待期间其他协程已经加载了数据
		if ir, ok := cache.Get(id); ok {
			return ir, nil
		}

		ctx := context.Background()
		itemsToCache := make(map[int64]*IrCode)
		var ret *IrCode

		// These are reads only. The SSA SQLite connection uses
		// _txlock=immediate for write transactions, so wrapping this cache
		// prefetch in GormTransaction would reserve the sole SQLite writer
		// slot until all neighboring instructions had been loaded.
		idsToLoad := make(map[int64]struct{})
		addID := func(id int64) {
			if id < 0 {
				return
			}
			if _, ok := cache.Get(id); ok {
				return
			}
			if _, ok := idsToLoad[id]; ok {
				return
			}
			idsToLoad[id] = struct{}{}
		}

		// Load the requested instruction before prefetching its neighbors.
		ret = GetIrCodeItemById(db, progName, id)
		if ret == nil {
			return nil, nil
		}
		itemsToCache[ret.CodeID] = ret

		// Load users and enclosing function/block.
		for _, userId := range ret.Users {
			addID(userId)
		}
		addID(ret.CurrentFunction)
		addID(ret.CurrentBlock)

		// Prefetch nearby IDs.
		for i := int64(1); i < irRelationCount; i++ {
			addID(id + i)
			addID(id - i)
		}

		// Fetch outside a transaction so reads do not reserve the write slot.
		ids := lo.MapToSlice(idsToLoad, func(key int64, _ struct{}) int64 { return key })
		query := bizhelper.ExactQueryInt64ArrayOr(db, "code_id", ids).Where("program_name = ?", progName)
		for ir := range bizhelper.YieldModel[*IrCode](ctx, query, bizhelper.WithYieldModel_Fast()) {
			itemsToCache[ir.CodeID] = ir
		}

		// 更新缓存
		neighbors := lo.Values(itemsToCache)
		warmIrConstValues(db, progName, neighbors)
		for id, item := range itemsToCache {
			cache.Set(id, item)
		}

		return ret, nil
	})

	if result == nil {
		return nil
	}
	return result.(*IrCode)
}

// ExistsIrCodeById checks whether a row exists for (program_name, code_id) without loading the full payload.
func ExistsIrCodeById(db *gorm.DB, progName string, id int64) bool {
	if id <= 0 || db == nil || progName == "" {
		return false
	}
	db = programIRDB(db, progName)
	cache := GetIrCodeCacheForDB(db, progName)
	if cache != nil {
		if _, ok := cache.Get(id); ok {
			return true
		}
	}
	var count int64
	if err := db.Model(&IrCode{}).
		Where("program_name = ? AND code_id = ?", progName, id).
		Limit(1).
		Count(&count).Error; err != nil {
		return false
	}
	return count > 0
}

// GetIrCodeByIdFast loads ir code without neighbor prefetch, useful for hot paths that only need extra info.
func GetIrCodeByIdFast(db *gorm.DB, progName string, id int64) *IrCode {
	if id == -1 {
		return nil
	}

	db = programIRDB(db, progName)
	cache := GetIrCodeCacheForDB(db, progName)
	if ir, ok := cache.Get(id); ok {
		return ir
	}

	key := dbKey(shardCacheKey(db, progName), id)
	result, _, _ := irCodeSingleFlight.Do(key, func() (interface{}, error) {
		if ir, ok := cache.Get(id); ok {
			return ir, nil
		}
		ret := GetIrCodeItemById(db, progName, id)
		if ret == nil {
			return nil, nil
		}
		cache.Set(id, ret)
		return ret, nil
	})
	if result == nil {
		return nil
	}
	return result.(*IrCode)
}

// ReadIrCodeWithNeighbors uses the locality of instruction IDs in an immutable
// program. A function's operands and users commonly have nearby IDs. Fetching a
// short run once avoids preparing a new SQL statement for each edge.
func ReadIrCodeWithNeighbors(db *gorm.DB, program string, id int64) *IrCode {
	if id <= 0 || !schema.IsSQLite(db) {
		return GetIrCodeByIdFast(db, program, id)
	}
	db = programIRDB(db, program)
	cache := GetIrCodeCacheForDB(db, program)
	if row, ok := cache.Get(id); ok {
		return row
	}
	const width = 16
	base := (id - 1) / width * width
	_, _, _ = irCodeReadAhead.Do(dbKey(shardCacheKey(db, program), base), func() (any, error) {
		if _, ok := cache.Get(id); !ok {
			var ids [width]int64
			for i := range ids {
				ids[i] = base + int64(i) + 1
			}
			PreloadIrCodesByIdsFast(db, program, ids[:])
		}
		return nil, nil
	})
	return GetIrCodeByIdFast(db, program, id)
}

// PreloadIrCodesByIdsFast loads ir codes by ids without neighbor prefetch.
// It only fills the cache and returns nothing.
func PreloadIrCodesByIdsFast(db *gorm.DB, progName string, ids []int64) {
	if len(ids) == 0 {
		return
	}
	db = programIRDB(db, progName)
	cache := GetIrCodeCacheForDB(db, progName)
	if cache == nil {
		return
	}
	missing := make([]int64, 0, len(ids))
	seen := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		if _, ok := cache.Get(id); ok {
			continue
		}
		missing = append(missing, id)
	}
	if len(missing) == 0 {
		return
	}
	// O2: use the parameterized native-SQL batch read (skips GORM's heavy
	// Scope.Fields/DB.clone/search.clone/buildScanPlan chain — ~38GB cum on
	// hadoop). On any native error, fall back to the GORM Find path so a DB
	// error is never mistaken for an empty result.
	irs, err := nativeGetIrCodesByIds(db, progName, missing)
	if err != nil {
		irs = nil
		if gerr := db.Model(&IrCode{}).
			Where("program_name = ?", progName).
			Where("code_id in (?)", missing).
			Find(&irs).Error; gerr != nil {
			return
		}
	}
	for _, ir := range irs {
		cache.Set(ir.CodeID, ir)
	}
}

func GetIrTypeById(db *gorm.DB, progName string, id int64) *IrType {
	if id < 0 {
		return nil
	}

	db = programIRDB(db, progName)
	cache := GetIrTypeCache(shardCacheKey(db, progName))

	// 先检查缓存
	if ir, ok := cache.Get(id); ok {
		return ir
	}

	// 使用 singleflight 确保并发场景下同一个 type 只查询一次
	key := dbKey(shardCacheKey(db, progName), id)
	result, _, _ := irTypeSingleFlight.Do(key, func() (interface{}, error) {
		// 再次检查缓存，防止在等待期间其他协程已经加载了数据
		if ir, ok := cache.Get(id); ok {
			return ir, nil
		}

		// 只加载当前这个 type，而不再预取邻居，减少数据库压力
		ret := GetIrTypeItemById(db, progName, id)
		if ret == nil {
			return nil, nil
		}

		cache.Set(id, ret)
		return ret, nil
	})

	if result == nil {
		return nil
	}
	return result.(*IrType)
}

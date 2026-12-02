package ssadb

import (
	"context"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/bizhelper"
	"github.com/yaklang/yaklang/common/utils/chanx"
	"github.com/yaklang/yaklang/common/utils/diagnostics"
	"github.com/yaklang/yaklang/common/utils/glob"
)

func YieldIrCode(DB *gorm.DB, ctx context.Context, progName string) <-chan *IrCode {
	var ids []int64
	query := DB
	if query == nil {
		query = GetDB()
	}
	query = query.Model(&IrCode{}).Where(TableIrCodes+".program_name = ?", progName)
	if err := query.Pluck(TableIrCodes+".code_id", &ids).Error; err != nil {
		log.Errorf("failed to get ids: %v", err)
		return emptyIrCodeChan()
	}
	return yieldIrCodes(ctx, progName, ids)
}

func yieldFromIrIndex(DB *gorm.DB, ctx context.Context, progName string) <-chan *IrCode {
	var ids []int64
	if err := DB.Model(&IrIndex{}).Where(TableIrIndices+".program_name = ?", progName).Pluck("DISTINCT "+TableIrIndices+".value_id", &ids).Error; err != nil {
		log.Errorf("failed to get ids from index: %v", err)
		return emptyIrCodeChan()
	}
	return yieldIrCodes(ctx, progName, ids)
}

// yieldFromIrIndexWithFileFilter plucks matched value_ids then filters by file path in memory.
func yieldFromIrIndexWithFileFilter(DB *gorm.DB, ctx context.Context, progName string, files []string, mode FileFilterMode) <-chan *IrCode {
	var matchedIds []int64
	distinctIrIndicesValueID := "DISTINCT " + TableIrIndices + ".value_id"
	if err := DB.Pluck(distinctIrIndicesValueID, &matchedIds).Error; err != nil {
		log.Errorf("failed to get matched ids: %v", err)
		return emptyIrCodeChan()
	}
	if len(matchedIds) == 0 {
		return emptyIrCodeChan()
	}
	return FilterIrCodeChan(ctx, yieldIrCodes(ctx, progName, matchedIds), files, mode, progName)
}

func yieldFromIrIndexWithExcludeFiles(DB *gorm.DB, ctx context.Context, progName string, excludeFiles []string) <-chan *IrCode {
	return yieldFromIrIndexWithFileFilter(DB, ctx, progName, excludeFiles, FileFilterExclude)
}

func yieldFromIrIndexWithIncludeFiles(DB *gorm.DB, ctx context.Context, progName string, includeFiles []string) <-chan *IrCode {
	return yieldFromIrIndexWithFileFilter(DB, ctx, progName, includeFiles, FileFilterInclude)
}

func yieldIrCodes(ctx context.Context, progName string, ids []int64) <-chan *IrCode {
	outC := chanx.NewUnlimitedChan[*IrCode](ctx, 100)
	go func() {
		defer outC.Close()
		_ = diagnostics.TrackLow("ssadb.yieldIrCodes", func() error {
			idsToLoad := make([]int64, 0, len(ids))
			cache := GetIrCodeCache(progName)
			for _, id := range ids {
				if ir, ok := cache.Get(id); ok {
					outC.SafeFeed(ir)
				} else {
					idsToLoad = append(idsToLoad, id)
				}
			}
			if len(idsToLoad) == 0 {
				return nil
			}

			// A2: use the parameterized native-SQL batch read (same O2 fast path
			// as PreloadIrCodesByIdsFast) to skip GORM's heavy per-page chain
			// (FastPagination built Scope.Fields/search.clone/DB.clone per page).
			// On any native error, fall back to the old FastPagination path so a
			// DB error is never mistaken for an empty result.
			irs, err := nativeGetIrCodesByIds(GetDB(), progName, idsToLoad)
			if err != nil {
				db := GetDB().Model(&IrCode{}).Where("program_name = ?", progName)
				ch := bizhelper.FastPagination[*IrCode](ctx, db, nil,
					bizhelper.WithFastPaginator_IDs(idsToLoad), bizhelper.WithFastPaginator_IndexField("code_id"),
				)
				var fallback []*IrCode
				for ir := range ch {
					cache.Set(ir.CodeID, ir)
					fallback = append(fallback, ir)
				}
				warmIrConstValues(GetDB(), progName, fallback)
				feedIrCodeChunks(progName, cache, outC, fallback)
				return nil
			}
			feedIrCodeChunks(progName, cache, outC, irs)
			return nil
		})
	}()

	return outC.OutputChannel()
}

// relationPreloadThreshold keeps a batched dependency preload from adding a
// second query to reads that would only issue a handful of relation lookups
// anyway.
const relationPreloadThreshold = 16

// relationPreloadChunk bounds the transient id set of one preload batch. A
// full-program read can otherwise materialize every relation id at once.
const relationPreloadChunk = 4096

// feedIrCodeChunks preloads dependencies for a bounded chunk and then feeds it.
// Converting an IrCode resolves its relations through LazyInstruction.Self,
// which otherwise issues one 2-5 id IN query per instruction; on a large IR
// database those round trips dominate scan time. Preloading the relations and
// their offset bindings makes those per-instruction preloads cache hits.
func feedIrCodeChunks(progName string, cache *utils.CacheExWithKey[int64, *IrCode], outC *chanx.UnlimitedChan[*IrCode], irs []*IrCode) {
	for start := 0; start < len(irs); start += relationPreloadChunk {
		end := start + relationPreloadChunk
		if end > len(irs) {
			end = len(irs)
		}
		chunk := irs[start:end]
		// Cache the batch before the dependency preload so PreloadIrCodesByIdsFast
		// only has to fetch the relations, not the rows already read here.
		for _, ir := range chunk {
			if ir == nil {
				continue
			}
			cache.Set(ir.CodeID, ir)
		}
		preloadReadDependencies(progName, chunk)
		for _, ir := range chunk {
			if ir == nil {
				continue
			}
			outC.SafeFeed(ir)
		}
	}
}

func preloadReadDependencies(progName string, irs []*IrCode) {
	if len(irs) < relationPreloadThreshold {
		return
	}
	ids := make([]int64, 0, len(irs)*2)
	seen := make(map[int64]struct{}, len(irs)*2)
	add := func(id int64) {
		if id <= 0 {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for _, ir := range irs {
		if ir == nil {
			continue
		}
		add(ir.CodeID)
		ir.ObjectMemberPairs.ForEach(func(key, member int64) {
			add(key)
			add(member)
		})
		ir.ObjectMembers.ForEach(func(key, member int64) {
			add(key)
			add(member)
		})
		ir.ObjectOwnerPairs.ForEach(func(object, key int64) {
			add(object)
			add(key)
		})
		add(ir.ObjectParent)
		add(ir.ObjectKey)
	}
	if len(ids) == 0 {
		return
	}
	db := GetDB()
	PreloadIrCodesByIdsFast(db, progName, ids)
	if err := PreloadOffsetsByValueIDsForRead(db, progName, ids); err != nil {
		// A legacy schema keeps the per-variable GORM fallback.
		log.Debugf("preload offsets for %s failed: %v", progName, err)
	}
}

func SearchVariable(db *gorm.DB, ctx context.Context, progName string, cache *NameCache, compareMode CompareMode, matchMod MatchMode, value string) <-chan *IrCode {
	return SearchVariableWithExcludeFiles(db, ctx, progName, cache, compareMode, matchMod, value, nil)
}

// SearchVariableWithExcludeFiles searches variables, supports excluding specified files
func SearchVariableWithExcludeFiles(db *gorm.DB, ctx context.Context, progName string, cache *NameCache, compareMode CompareMode, matchMod MatchMode, value string, excludeFiles []string) <-chan *IrCode {
	var result <-chan *IrCode
	_ = diagnostics.TrackLow("ssadb.SearchVariableWithExcludeFiles", func() error {
		result = searchVariableWithFileFilter(db, ctx, progName, cache, compareMode, matchMod, value, excludeFiles, nil)
		return nil
	})
	return result
}

// SearchVariableWithIncludeFiles searches variables, keeping only results from includeFiles.
func SearchVariableWithIncludeFiles(db *gorm.DB, ctx context.Context, progName string, cache *NameCache, compareMode CompareMode, matchMod MatchMode, value string, includeFiles []string) <-chan *IrCode {
	var result <-chan *IrCode
	_ = diagnostics.TrackLow("ssadb.SearchVariableWithIncludeFiles", func() error {
		result = searchVariableWithFileFilter(db, ctx, progName, cache, compareMode, matchMod, value, nil, includeFiles)
		return nil
	})
	return result
}

func searchVariableWithFileFilter(db *gorm.DB, ctx context.Context, progName string, cache *NameCache, compareMode CompareMode, matchMod MatchMode, value string, excludeFiles, includeFiles []string) <-chan *IrCode {
	if compareMode == GlobCompare {
		value = glob.Glob2Regex(value)
		compareMode = RegexpCompare
	}

	filterLoaded := func(ch <-chan *IrCode) <-chan *IrCode {
		mode := FileFilterNone
		files := excludeFiles
		if len(includeFiles) > 0 {
			mode = FileFilterInclude
			files = includeFiles
		} else if len(excludeFiles) > 0 {
			mode = FileFilterExclude
		}
		return FilterIrCodeChan(ctx, ch, files, mode, progName)
	}

	if matchMod&ConstType != 0 {
		// This query is already the complete ConstType search. Retrying with
		// an unbounded GORM Pluck after timeout both repeats expensive work
		// and loses rule cancellation. Surface failures to the scan instead.
		ids, err := nativeGetIrCodeIDsByConstTypeContext(ctx, GetDB(), progName, compareMode, value)
		if err != nil {
			reportQueryError(ctx, err)
			return emptyIrCodeChan()
		}
		return filterLoaded(yieldIrCodes(ctx, progName, ids))
	}

	query, hasCandidates := applyMatchCondition(db.Model(&IrIndex{}), progName, cache, matchMod, compareMode, value)
	if !hasCandidates {
		// The name pool has already proved the result empty. Do not acquire a
		// database connection to execute SELECT ... WHERE 1 = 0 per rule.
		return emptyIrCodeChan()
	}

	if len(includeFiles) > 0 {
		return yieldFromIrIndexWithIncludeFiles(query, ctx, progName, includeFiles)
	}
	if len(excludeFiles) > 0 {
		return yieldFromIrIndexWithExcludeFiles(query, ctx, progName, excludeFiles)
	}
	return yieldFromIrIndex(query, ctx, progName)
}

func applyMatchCondition(db *gorm.DB, progName string, cache *NameCache, mod MatchMode, compareMode CompareMode, value string) (*gorm.DB, bool) {
	matchName := mod&NameMatch != 0
	matchField := mod&KeyMatch != 0
	if !matchName && !matchField {
		matchName = true
	}

	ids := cache.GetIDsByPattern(value, compareMode)
	if len(ids) == 0 {
		return db, false
	}

	fields := []string{}
	if matchName {
		fields = append(fields, "variable_id", "class_id")
	}
	if matchField {
		fields = append(fields, "field_id")
	}

	if len(fields) > 0 {
		uids := make([]uint64, len(ids))
		for i, id := range ids {
			uids[i] = uint64(id)
		}
		return bizhelper.ExactQueryMultipleUInt64ArrayOr(db, fields, uids), true
	}
	return db, true
}

func SearchIrCodeByOpcodes(db *gorm.DB, ctx context.Context, progName string, opcodes ...int) <-chan *IrCode {
	db = db.Model(&IrCode{}).Where("opcode in (?)", opcodes)
	return YieldIrCode(db, ctx, progName)
}

func emptyIrCodeChan() <-chan *IrCode {
	ch := make(chan *IrCode)
	close(ch)
	return ch
}

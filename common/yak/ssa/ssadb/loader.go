package ssadb

import (
	"context"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils/bizhelper"
	"github.com/yaklang/yaklang/common/utils/chanx"
	"github.com/yaklang/yaklang/common/utils/diagnostics"
	"github.com/yaklang/yaklang/common/utils/glob"
)

// Read just the projected IDs. GORM's Pluck builds a reflected value and
// grows a reflected slice for each row, including large opcode buckets.
func readInstructionIDs(ctx context.Context, db *gorm.DB, column string) ([]int64, error) {
	rows, err := db.Select(column).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	var id int64
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func YieldIrCode(db *gorm.DB, ctx context.Context, progName string) <-chan *IrCode {
	if db == nil {
		db = GetDB()
	}
	query := db.Model(&IrCode{}).Where(TableIrCodes+".program_name = ?", progName)
	ids, err := readInstructionIDs(ctx, query, TableIrCodes+".code_id")
	if err != nil {
		reportQueryError(ctx, err)
		log.Errorf("failed to get ids: %v", err)
		return emptyIrCodeChan()
	}
	return yieldIrCodes(ctx, progName, ids)
}

func yieldFromIrIndex(db *gorm.DB, ctx context.Context, progName string) <-chan *IrCode {
	db = db.Model(&IrIndex{}).Where(TableIrIndices+".program_name = ?", progName)
	return yieldFromIrIndexWithFileFilter(db, ctx, progName, nil, FileFilterNone)
}

func yieldFromIrIndexWithFileFilter(db *gorm.DB, ctx context.Context, progName string, files []string, mode FileFilterMode) <-chan *IrCode {
	ids, err := readInstructionIDs(ctx, db, "DISTINCT "+TableIrIndices+".value_id")
	if err != nil {
		reportQueryError(ctx, err)
		log.Errorf("failed to get matched ids: %v", err)
		return emptyIrCodeChan()
	}
	if len(ids) == 0 {
		return emptyIrCodeChan()
	}
	rows := yieldIrCodes(ctx, progName, ids)
	if mode == FileFilterNone {
		return rows
	}
	return FilterIrCodeChan(ctx, rows, files, mode, progName)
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
			var cached []*IrCode
			for _, id := range ids {
				if ir, ok := cache.Get(id); ok {
					cached = append(cached, ir)
				} else {
					idsToLoad = append(idsToLoad, id)
				}
			}
			feed := func(rows []*IrCode) {
				for len(rows) > 0 && ctx.Err() == nil {
					n := min(len(rows), 256)
					batch := rows[:n]
					if len(ids) >= 16 {
						preloadYieldRelations(progName, batch)
					}
					for _, ir := range batch {
						if ir != nil {
							outC.SafeFeed(ir)
						}
					}
					rows = rows[n:]
				}
			}
			feed(cached)
			if len(idsToLoad) == 0 || ctx.Err() != nil {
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
				irs = nil
				for ir := range ch {
					irs = append(irs, ir)
				}
				warmIrConstValues(GetDB(), progName, irs)
			}
			for _, ir := range irs {
				if ir == nil {
					continue
				}
				cache.Set(ir.CodeID, ir)
			}
			feed(irs)
			return nil
		})
	}()

	return outC.OutputChannel()
}

// Warm one hop before publishing the roots. Lazy instruction decoding can
// then resolve keys, members and owners from the same raw-row cache.
func preloadYieldRelations(program string, roots []*IrCode) {
	var related, offsets []int64
	addPair := func(a, b int64) {
		related = append(related, a, b)
	}
	for _, ir := range roots {
		if ir == nil {
			continue
		}
		if len(ir.Variable) > 0 {
			offsets = append(offsets, ir.CodeID)
		}
		ir.ObjectMemberPairs.ForEach(addPair)
		ir.ObjectMembers.ForEach(addPair)
		ir.ObjectOwnerPairs.ForEach(addPair)
		if ir.ObjectParent > 0 || ir.ObjectKey > 0 {
			addPair(ir.ObjectParent, ir.ObjectKey)
		}
	}
	db := GetDB()
	PreloadIrCodesByIdsFast(db, program, related)
	_ = PreloadOffsetsByValueIDsForRead(db, program, append(offsets, related...))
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

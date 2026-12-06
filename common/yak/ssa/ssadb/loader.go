package ssadb

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils/bizhelper"
	"github.com/yaklang/yaklang/common/utils/chanx"
	"github.com/yaklang/yaklang/common/utils/diagnostics"
	"github.com/yaklang/yaklang/common/utils/glob"
)

// Read just the projected IDs. GORM's Pluck builds a reflected value and
// grows a reflected slice for each row, including large opcode buckets.
func readInstructionIDsOn(ctx context.Context, db, target *gorm.DB, column string) ([]int64, error) {
	scope := db.NewScope(db.Value)
	scope.InstanceSet("skip_bindvar", true)
	query := "SELECT " + column + " FROM " + scope.QuotedTableName() + " " + scope.CombinedConditionSql()
	rows, err := nativeQueryContextDB(target, ctx, query, scope.SQLVars...)
	if err != nil {
		return nil, err
	}
	return scanInstructionIDs(ctx, rows)
}

func scanInstructionIDs(ctx context.Context, rows *sql.Rows) ([]int64, error) {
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
	if ctx == nil {
		ctx = context.Background()
	}
	if db == nil {
		db = GetDB()
	}
	query := db.Model(&IrCode{}).Where(TableIrCodes+".program_name = ?", progName)
	target := programIRDBContext(ctx, db, progName)
	ids, err := readInstructionIDsOn(ctx, query, target, TableIrCodes+".code_id")
	if err != nil {
		reportQueryError(ctx, err)
		log.Errorf("failed to get ids: %v", err)
		return emptyIrCodeChan()
	}
	return yieldIrCodesFromDB(target.New(), ctx, progName, ids)
}

type deferredOffsetsKey struct{}

// WithDeferredSearchOffsets is for readers that resolve variable ranges only
// when requested. The ordinary search path still preloads offsets.
func WithDeferredSearchOffsets(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, deferredOffsetsKey{}, true)
}

func yieldIrCodes(ctx context.Context, progName string, ids []int64) <-chan *IrCode {
	return yieldIrCodesFromDB(GetDB(), ctx, progName, ids)
}

func yieldIrCodesFromDB(db *gorm.DB, ctx context.Context, progName string, ids []int64) <-chan *IrCode {
	if ctx == nil {
		ctx = context.Background()
	}
	deferOffsets, _ := ctx.Value(deferredOffsetsKey{}).(bool)
	outC := chanx.NewUnlimitedChan[*IrCode](ctx, 100)
	go func() {
		defer outC.Close()
		_ = diagnostics.TrackLow("ssadb.yieldIrCodes", func() error {
			idsToLoad := make([]int64, 0, len(ids))
			cache := GetIrCodeCacheForDB(db, progName)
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
						preloadYieldRelations(db, progName, batch, deferOffsets)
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
			irs, err := nativeGetIrCodesByIdsContext(ctx, db, progName, idsToLoad)
			if nativeContextErr(err) {
				reportQueryError(ctx, err)
				return err
			}
			if err != nil {
				query := db.Model(&IrCode{}).Where("program_name = ?", progName)
				ch := bizhelper.FastPagination[*IrCode](ctx, query, nil,
					bizhelper.WithFastPaginator_IDs(idsToLoad), bizhelper.WithFastPaginator_IndexField("code_id"),
				)
				irs = nil
				for ir := range ch {
					irs = append(irs, ir)
				}
				warmIrConstValues(db, progName, irs)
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
func preloadYieldRelations(db *gorm.DB, program string, roots []*IrCode, deferOffsets bool) {
	var related []int64
	seen := make(map[int64]struct{}, len(roots))
	add := func(ids []int64, id int64) []int64 {
		if id <= 0 {
			return ids
		}
		if _, ok := seen[id]; ok {
			return ids
		}
		seen[id] = struct{}{}
		return append(ids, id)
	}
	addPair := func(a, b int64) {
		related = add(related, a)
		related = add(related, b)
	}
	for _, ir := range roots {
		if ir == nil {
			continue
		}
		ir.ObjectMemberPairs.ForEach(addPair)
		ir.ObjectMembers.ForEach(addPair)
		ir.ObjectOwnerPairs.ForEach(addPair)
		addPair(ir.ObjectParent, ir.ObjectKey)
	}
	PreloadIrCodesByIdsFast(db, program, related)
	if !deferOffsets {
		offsets := related
		for _, ir := range roots {
			if ir != nil && len(ir.Variable) > 0 {
				offsets = add(offsets, ir.CodeID)
			}
		}
		_ = PreloadOffsetsByValueIDsForRead(db, program, offsets)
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
		ids, err := nativeGetIrCodeIDsByConstTypeContext(ctx, programIRDBContext(ctx, db, progName), progName, compareMode, value)
		if err != nil {
			reportQueryError(ctx, err)
			return emptyIrCodeChan()
		}
		return filterLoaded(yieldIrCodesFromDB(programIRDBContext(ctx, db, progName).New(), ctx, progName, ids))
	}

	names := cache.GetIDsByPattern(value, compareMode)
	if len(names) == 0 {
		return emptyIrCodeChan()
	}
	ids, err := lookupSymbolIDs(ctx, db, progName, matchMod, names)
	if err != nil {
		reportQueryError(ctx, err)
		log.Errorf("failed to get matched ids: %v", err)
		return emptyIrCodeChan()
	}
	return filterLoaded(yieldIrCodesFromDB(programIRDBContext(ctx, db, progName).New(), ctx, progName, ids))
}

func symbolFields(mod MatchMode) []string {
	if mod&KeyMatch == 0 {
		return []string{"variable_id", "class_id"}
	}
	if mod&NameMatch == 0 {
		return []string{"field_id"}
	}
	return []string{"variable_id", "class_id", "field_id"}
}

// Keep caller-supplied filters and transaction ownership. For scopes with
// ordering, pagination or grouping, apply them once to the complete match.
func lookupSymbolIDs(ctx context.Context, db *gorm.DB, program string, mod MatchMode, names []int64) ([]int64, error) {
	fields := symbolFields(mod)
	base := db.Model(&IrIndex{}).Where(TableIrIndices+".program_name = ?", program)
	if base.Error != nil {
		return nil, base.Error
	}
	scope := base.NewScope(&IrIndex{})
	scope.InstanceSet("skip_bindvar", true)
	condition := strings.TrimSpace(scope.CombinedConditionSql())
	upper := strings.ToUpper(condition)
	for _, clause := range []string{" ORDER BY ", " LIMIT ", " OFFSET ", " GROUP BY ", " HAVING ", " JOIN "} {
		if strings.Contains(" "+upper+" ", clause) {
			predicates := make([]string, 0, len(fields))
			var args []any
			for _, field := range fields {
				predicates = append(predicates, field+" IN (?)")
				args = append(args, names)
			}
			return readInstructionIDsOn(ctx, base.Where(strings.Join(predicates, " OR "), args...), programIRDBContext(ctx, db, program), "DISTINCT "+TableIrIndices+".value_id")
		}
	}
	// Each UNION arm binds its own list. Keep individual IN lists below
	// backend limits and collapse duplicates across chunks.
	var result []int64
	const chunkSize = 256
	for start := 0; start < len(names); start += chunkSize {
		chunk := names[start:min(start+chunkSize, len(names))]
		query, args := symbolLookupSQL(scope.QuotedTableName(), condition, scope.SQLVars, fields, chunk)
		rows, err := nativeQueryContextDB(programIRDBContext(ctx, db, program), ctx, query, args...)
		if err != nil {
			return nil, err
		}
		ids, err := scanInstructionIDs(ctx, rows)
		if err != nil {
			return nil, err
		}
		result = append(result, ids...)
	}
	if len(names) > chunkSize {
		slices.Sort(result)
		result = slices.Compact(result)
	}
	return result, nil
}

func symbolLookupSQL(table, condition string, scopeArgs []any, fields []string, names []int64) (string, []any) {
	placeholders := strings.Repeat("?,", len(names)-1) + "?"
	// ID zero represents the empty name. A regex can match it, including
	// explicit zero foreign keys in legacy rows. Never discard those rows.
	hasZero := slices.Contains(names, int64(0))
	selectID := "SELECT value_id FROM "
	if len(fields) == 1 {
		selectID = "SELECT DISTINCT value_id FROM "
		if len(names) > 1 {
			// Across several field IDs the program/value index can supply
			// DISTINCT order only by visiting every row in the program.
			// Unary plus preserves the ID but prevents that ordering shortcut.
			selectID = "SELECT DISTINCT +value_id FROM "
		}
	}
	branches := make([]string, 0, len(fields))
	var args []any
	for _, column := range fields {
		q := selectID + table + " " + condition + " AND "
		if !hasZero {
			q += column + " IS NOT NULL AND " + column + " <> 0 AND "
		}
		branches = append(branches, q+column+" IN ("+placeholders+")")
		args = append(args, scopeArgs...)
		for _, name := range names {
			args = append(args, name)
		}
	}
	return strings.Join(branches, " UNION "), args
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

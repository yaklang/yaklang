package ssadb

import (
	"context"
	"database/sql"
	"slices"
	"sort"
	"strings"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils/bizhelper"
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

// YieldIrCode lists every instruction of a program.
func YieldIrCode(db *gorm.DB, ctx context.Context, progName string) <-chan *IrCode {
	return YieldIrCodeWithFileFilter(db, ctx, progName, nil, nil)
}

// YieldIrCodeWithFileFilter applies the include/exclude file filters while the
// code ids are plucked, so excluded files never produce rows or
// LazyInstructions. The id pluck keeps HEAD's streaming native query instead of
// GORM's reflected Pluck.
func YieldIrCodeWithFileFilter(db *gorm.DB, ctx context.Context, progName string, includeFiles, excludeFiles []string) <-chan *IrCode {
	if ctx == nil {
		ctx = context.Background()
	}
	if db == nil {
		db = GetDB()
	}
	query := db.Model(&IrCode{}).Where(TableIrCodes+".program_name = ?", progName)
	query = applyIrCodeFileFilter(query, progName, includeFiles, excludeFiles)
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

// applyIrCodeFileFilter narrows an ir_codes query to rows whose source file
// passes the include/exclude filter. It mirrors PathPassesFileFilter:
//
//   - a row without a source hash, or whose hash has no ir_sources row for
//     this program, has no file path and is kept by both modes;
//   - include keeps a row only when its file is listed;
//   - exclude drops a row whose file is listed.
//
// Both cases reduce to "keep when the hash is not in the hashes of the files
// that fail the filter", evaluated by the database. Filtering here keeps the
// excluded rows out of the id pluck and out of the row load.
func applyIrCodeFileFilter(query *gorm.DB, progName string, includeFiles, excludeFiles []string) *gorm.DB {
	if len(includeFiles) == 0 && len(excludeFiles) == 0 {
		return query
	}
	pathExpr := irSourcePathExpr(query)
	notInFiles := func(files []string, pathOp string) {
		paths := buildSQLPathSet(files, progName)
		if len(paths) == 0 {
			return
		}
		args := make([]any, 0, len(paths)+1)
		args = append(args, progName)
		for _, filePath := range paths {
			args = append(args, filePath)
		}
		subQuery := "SELECT " + TableIrSources + ".source_code_hash FROM " + TableIrSources +
			" WHERE " + TableIrSources + ".program_name = ?" +
			" AND " + TableIrSources + ".source_code_hash <> ''" +
			" AND " + pathExpr + " " + pathOp + " (" + sqlPlaceholders(len(paths)) + ")"
		query = query.Where("COALESCE("+TableIrCodes+".source_code_hash, '') NOT IN ("+subQuery+")", args...)
	}
	// Exclude removes rows from the excluded files; include removes rows from
	// every file it does not list. Both are the same "NOT IN" shape.
	notInFiles(excludeFiles, "IN")
	notInFiles(includeFiles, "NOT IN")
	return query
}

// buildSQLPathSet lists every stored form a requested file can take.
// ir_sources stores folder_path + file_name, with a leading and a trailing
// slash and, for rows written from a live editor, the program name in the
// folder path. Filters arrive as "/src/main.go" or as an editor URL.
func buildSQLPathSet(files []string, programName string) []string {
	set := BuildFilePathSet(files, programName)
	if len(set) == 0 {
		return nil
	}
	paths := make([]string, 0, len(set)*2)
	seen := make(map[string]struct{}, len(set)*2)
	add := func(filePath string) {
		if filePath == "" {
			return
		}
		if _, ok := seen[filePath]; ok {
			return
		}
		seen[filePath] = struct{}{}
		paths = append(paths, filePath)
	}
	for filePath := range set {
		add(filePath)
		if programName != "" {
			add("/" + programName + "/" + strings.TrimPrefix(filePath, "/"))
		}
	}
	// Stable SQL text keeps the dialect's prepared-statement cache useful.
	sort.Strings(paths)
	return paths
}

// irSourcePathExpr is folder_path || file_name for the current dialect.
// MySQL treats || as a logical OR unless PIPES_AS_CONCAT is set, so it needs
// CONCAT; SQLite, PostgreSQL and DM accept ||.
func irSourcePathExpr(db *gorm.DB) string {
	folder := "COALESCE(" + TableIrSources + ".folder_path, '')"
	name := "COALESCE(" + TableIrSources + ".file_name, '')"
	if db != nil && db.Dialect() != nil && strings.EqualFold(db.Dialect().GetName(), "mysql") {
		return "CONCAT(" + folder + ", " + name + ")"
	}
	return "(" + folder + " || " + name + ")"
}

func sqlPlaceholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func yieldFromIrIndex(DB *gorm.DB, ctx context.Context, progName string) <-chan *IrCode {
	var ids []int64
	if err := DB.Model(&IrIndex{}).Where(TableIrIndices+".program_name = ?", progName).Pluck("DISTINCT "+TableIrIndices+".value_id", &ids).Error; err != nil {
		log.Errorf("failed to get ids from index: %v", err)
		return emptyIrCodeChan()
	}
	return yieldIrCodes(ctx, progName, ids)
}

func yieldIrCodes(ctx context.Context, progName string, ids []int64) <-chan *IrCode {
	return yieldIrCodesFromDB(GetDB(), ctx, progName, ids)
}

// irCodeYieldPageSize bounds how many matched rows are decoded at once by
// yieldIrCodesFromDB. A program-wide search on a multi-million-instruction
// project can match hundreds of thousands of rows; loading the whole match set
// before the caller consumes the first instruction pinned ~0.8GB of IrCodes on
// moodle for the duration of one slow opcode walk. It is a var so tests can
// exercise page boundaries with a handful of rows.
var irCodeYieldPageSize = 4096

// irCodeYieldBuffer is the handoff depth between the row loader and the
// consumer. It must stay small: the consumer can spend minutes per instruction
// (e.g. a hook that runs an include per value), so anything larger turns into
// an unbounded queue of live rows.
const irCodeYieldBuffer = 256

func yieldIrCodesFromDB(db *gorm.DB, ctx context.Context, progName string, ids []int64) <-chan *IrCode {
	if ctx == nil {
		ctx = context.Background()
	}
	deferOffsets, _ := ctx.Value(deferredOffsetsKey{}).(bool)
	// A bounded channel is load-bearing: the previous UnlimitedChan let this
	// producer run ahead of the consumer without limit, so the entire match set
	// stayed reachable while the caller walked it one instruction at a time.
	//
	// The handoff must not drop rows: chanx.SafeFeed gave up after 3 seconds and
	// silently lost the item, while consumers here can spend minutes on one
	// instruction (e.g. a hook that runs an include per value). The producer
	// therefore parks on the send, but only on the channel: by this point the
	// page query has completed and released its connection, so a stopped
	// consumer cannot pin a DB connection or a lock. It also selects ctx.Done();
	// scan rules cancel their context when the rule finishes, bails or is
	// stopped, so the producer cannot stay parked for the process lifetime.
	outC := make(chan *IrCode, irCodeYieldBuffer)
	go func() {
		defer close(outC)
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
			feed := func(rows []*IrCode) bool {
				for len(rows) > 0 {
					if ctx.Err() != nil {
						return false
					}
					n := min(len(rows), 256)
					batch := rows[:n]
					if len(ids) >= 16 {
						preloadYieldRelations(db, progName, batch, deferOffsets)
					}
					for _, ir := range batch {
						if ir == nil {
							continue
						}
						select {
						case outC <- ir:
						case <-ctx.Done():
							return false
						}
					}
					rows = rows[n:]
				}
				return true
			}
			if !feed(cached) || len(idsToLoad) == 0 {
				return nil
			}

			// A2: use the parameterized native-SQL batch read (same O2 fast path
			// as PreloadIrCodesByIdsFast) to skip GORM's heavy per-page chain
			// (FastPagination built Scope.Fields/search.clone/DB.clone per page).
			// On any native error, fall back to the old FastPagination path so a
			// DB error is never mistaken for an empty result. Pages are fed and
			// released before the next page is read, so the live row set is one
			// page deep instead of the whole search result.
			for start := 0; start < len(idsToLoad); start += irCodeYieldPageSize {
				end := min(start+irCodeYieldPageSize, len(idsToLoad))
				page := idsToLoad[start:end]
				irs, err := nativeGetIrCodesByIdsContext(ctx, db, progName, page)
				if nativeContextErr(err) {
					reportQueryError(ctx, err)
					return err
				}
				if err != nil {
					query := db.Model(&IrCode{}).Where("program_name = ?", progName)
					ch := bizhelper.FastPagination[*IrCode](ctx, query, nil,
						bizhelper.WithFastPaginator_IDs(page), bizhelper.WithFastPaginator_IndexField("code_id"),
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
				if !feed(irs) {
					return nil
				}
			}
			return nil
		})
	}()

	return outC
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
	return SearchVariableWithExcludeFilesFilter(db, ctx, progName, cache, compareMode, matchMod, value, excludeFiles, nil)
}

// AcceptInstructionID decides whether one matched instruction id may be loaded.
// Returning false stops the search: the remaining ids are not queried and the
// caller receives the ids accepted so far. Program-wide name searches use it to
// charge their results to the rule work budget, so a broad regexp on a large
// project cannot enumerate hundreds of thousands of rows without bound.
type AcceptInstructionID func(id int64) bool

// SearchVariableWithExcludeFilesFilter is SearchVariableWithExcludeFiles with a
// per-id admission callback.
func SearchVariableWithExcludeFilesFilter(db *gorm.DB, ctx context.Context, progName string, cache *NameCache, compareMode CompareMode, matchMod MatchMode, value string, excludeFiles []string, accept AcceptInstructionID) <-chan *IrCode {
	var result <-chan *IrCode
	_ = diagnostics.TrackLow("ssadb.SearchVariableWithExcludeFiles", func() error {
		result = searchVariableWithFileFilter(db, ctx, progName, cache, compareMode, matchMod, value, excludeFiles, nil, accept)
		return nil
	})
	return result
}

// SearchVariableWithIncludeFiles searches variables, keeping only results from includeFiles.
func SearchVariableWithIncludeFiles(db *gorm.DB, ctx context.Context, progName string, cache *NameCache, compareMode CompareMode, matchMod MatchMode, value string, includeFiles []string) <-chan *IrCode {
	return SearchVariableWithIncludeFilesFilter(db, ctx, progName, cache, compareMode, matchMod, value, includeFiles, nil)
}

// SearchVariableWithIncludeFilesFilter is SearchVariableWithIncludeFiles with a
// per-id admission callback.
func SearchVariableWithIncludeFilesFilter(db *gorm.DB, ctx context.Context, progName string, cache *NameCache, compareMode CompareMode, matchMod MatchMode, value string, includeFiles []string, accept AcceptInstructionID) <-chan *IrCode {
	var result <-chan *IrCode
	_ = diagnostics.TrackLow("ssadb.SearchVariableWithIncludeFiles", func() error {
		result = searchVariableWithFileFilter(db, ctx, progName, cache, compareMode, matchMod, value, nil, includeFiles, accept)
		return nil
	})
	return result
}

func searchVariableWithFileFilter(db *gorm.DB, ctx context.Context, progName string, cache *NameCache, compareMode CompareMode, matchMod MatchMode, value string, excludeFiles, includeFiles []string, accept AcceptInstructionID) <-chan *IrCode {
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
		if accept != nil {
			ids, _ = acceptInstructionIDs(ids, accept)
		}
		return filterLoaded(yieldIrCodesFromDB(programIRDBContext(ctx, db, progName).New(), ctx, progName, ids))
	}

	names := cache.GetIDsByPattern(value, compareMode)
	if len(names) == 0 {
		return emptyIrCodeChan()
	}
	ids, err := lookupSymbolIDsFiltered(ctx, db, progName, matchMod, names, accept, nil)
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

// acceptInstructionIDs keeps the ids admitted by accept and reports whether the
// whole list was admitted.
func acceptInstructionIDs(ids []int64, accept AcceptInstructionID) ([]int64, bool) {
	out := ids[:0]
	for _, id := range ids {
		if !accept(id) {
			return out, false
		}
		out = append(out, id)
	}
	return out, true
}

// Keep caller-supplied filters and transaction ownership. For scopes with
// ordering, pagination or grouping, apply them once to the complete match.
func lookupSymbolIDs(ctx context.Context, db *gorm.DB, program string, mod MatchMode, names []int64) ([]int64, error) {
	return lookupSymbolIDsFiltered(ctx, db, program, mod, names, nil, nil)
}

// lookupSymbolIDsFiltered is lookupSymbolIDs with per-id admission. A rejected
// id stops the chunked IN-list scan immediately, so a search that already
// exhausted its budget does not keep issuing SQL queries for the remaining
// names. complete is set to false when admission stopped the scan.
func lookupSymbolIDsFiltered(ctx context.Context, db *gorm.DB, program string, mod MatchMode, names []int64, accept AcceptInstructionID, complete *bool) ([]int64, error) {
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
			ids, err := readInstructionIDsOn(ctx, base.Where(strings.Join(predicates, " OR "), args...), programIRDBContext(ctx, db, program), "DISTINCT "+TableIrIndices+".value_id")
			if err != nil || accept == nil {
				return ids, err
			}
			ids, ok := acceptInstructionIDs(ids, accept)
			if complete != nil {
				*complete = ok
			}
			return ids, nil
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
		if accept != nil {
			var ok bool
			ids, ok = acceptInstructionIDs(ids, accept)
			result = append(result, ids...)
			if !ok {
				if complete != nil {
					*complete = false
				}
				break
			}
		} else {
			result = append(result, ids...)
		}
	}
	if len(names) > chunkSize || accept != nil {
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
	return SearchIrCodeByOpcodesWithFileFilter(db, ctx, progName, nil, nil, opcodes...)
}

// SearchIrCodeByOpcodesWithFileFilter matches opcodes and applies the
// include/exclude file filter in SQL. Excluded files are not fetched.
func SearchIrCodeByOpcodesWithFileFilter(db *gorm.DB, ctx context.Context, progName string, includeFiles, excludeFiles []string, opcodes ...int) <-chan *IrCode {
	db = db.Model(&IrCode{}).Where("opcode in (?)", opcodes)
	return YieldIrCodeWithFileFilter(db, ctx, progName, includeFiles, excludeFiles)
}

func emptyIrCodeChan() <-chan *IrCode {
	ch := make(chan *IrCode)
	close(ch)
	return ch
}

package ssadb

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
)

// TestSSADialectConformance runs the SSA store's dialect-sensitive statements
// against every backend. SQLite runs locally; PostgreSQL and MySQL run when
// their DSN environment variable is set, which the ssa-sql-dialect workflow
// does with service containers. DM additionally needs -tags dameng and an
// isolated fixture, so its subtest skips unless YAK_SSA_CONFORMANCE_DM_DSN is
// supplied.
func TestSSADialectConformance(t *testing.T) {
	tests := []struct {
		backend string
		env     string
		dialect sqlDialect
	}{
		{backend: "sqlite", dialect: sqlDialectSQLite},
		{backend: "postgres", env: "YAK_SSA_CONFORMANCE_PG_DSN", dialect: sqlDialectPostgres},
		{backend: "mysql", env: "YAK_SSA_CONFORMANCE_MYSQL_DSN", dialect: sqlDialectMySQL},
		// DM needs the native driver (-tags dameng) and an isolated fixture; CI
		// leaves this env unset, so the subtest skips unless an operator supplies it.
		{backend: "dm", env: "YAK_SSA_CONFORMANCE_DM_DSN", dialect: sqlDialectDM},
	}
	for _, tt := range tests {
		t.Run(tt.backend, func(t *testing.T) {
			dsn := conformanceDSN(t, tt.backend, tt.env)
			db := openConformanceDB(t, dsn)
			require.Equal(t, tt.dialect, dialectOf(db))
			runSSAConformance(t, db, tt.backend)
		})
	}
}

func conformanceDSN(t *testing.T, backend, env string) string {
	t.Helper()
	if backend == "sqlite" {
		return "sqlite://" + filepath.ToSlash(filepath.Join(t.TempDir(), "conformance.db"))
	}
	dsn := ""
	if env != "" {
		dsn = os.Getenv(env)
	}
	if dsn == "" {
		t.Skipf("set %s to run the %s conformance test", env, backend)
	}
	return dsn
}

func openConformanceDB(t *testing.T, dsn string) *gorm.DB {
	t.Helper()
	db, err := consts.CreateSSAProjectDatabaseRaw(dsn)
	require.NoError(t, err)
	previous := GetDB()
	SetDB(db)
	t.Cleanup(func() {
		SetDB(previous)
		require.NoError(t, db.Close())
	})
	return db
}

func runSSAConformance(t *testing.T, db *gorm.DB, backend string) {
	t.Helper()
	program := "dialect-conformance-" + uuid.NewString()
	t.Cleanup(func() {
		if err := DeleteProgramChecked(db, program); err != nil {
			t.Logf("cleanup program %s: %v", program, err)
		}
	})

	// The schema patches run on open; call them again to prove index
	// maintenance is idempotent on every dialect.
	patchIrCodeIndex(db)
	require.NoError(t, patchIrTypeIndexes(db))
	require.NoError(t, db.Error)
	indexSpecs := []IndexSpec{
		{Name: "idx_ir_codes_program_opcode", Table: TableIrCodes},
		{Name: "idx_ir_indices_program_value", Table: TableIrIndices},
		{Name: "idx_ir_name_pool_program_name_name", Table: TableIrNamePool},
		{Name: "ux_ir_codes_program_code", Table: TableIrCodes},
		{Name: "ux_ir_offsets_program_value_file_range", Table: TableIrOffsets},
	}
	if backend != "dm" {
		// installDMIRIndexes deliberately does not manage the const-pool
		// indexes; DM keeps those tables unindexed until a dialect-specific
		// maintenance path exists.
		indexSpecs = append(indexSpecs,
			IndexSpec{Name: irConstPoolProgramIDIndex, Table: TableIrConstPool},
			IndexSpec{Name: irConstPoolSizeIndex, Table: TableIrConstPool},
			IndexSpec{Name: irCodeConstIDIndex, Table: TableIrCodes},
		)
	}
	for _, spec := range append(indexSpecs, irSearchIndexes()...) {
		require.True(t, hasNamedIndex(db, spec.Table, spec.Name),
			"%s: index %s on %s was not created", backend, spec.Name, spec.Table)
	}
	// The type key is checked by columns, not by name: on SQLite its name is
	// database-wide and a legacy ir_types index may already own it.
	if backend == "dm" {
		require.True(t, hasNamedIndex(db, TableIrTypes, irTypeUniqueIndex),
			"dm: index %s on %s was not created", irTypeUniqueIndex, TableIrTypes)
	} else {
		found, err := irTypeConflictTargetExists(db)
		require.NoError(t, err)
		require.True(t, found, "%s: %s has no usable unique key (program_name, type_id)", backend, TableIrTypes)
	}

	// Every dialect resolves column types through tableColumnType; a direct
	// information_schema query here would let the catalog helper drift.
	dataType, ok := tableColumnType(db, TableIrSources, "quoted_code")
	require.True(t, ok, "%s: tableColumnType could not find %s.quoted_code", backend, TableIrSources)
	require.NotEmpty(t, dataType)
	if backend == "mysql" {
		// patchIrSourceQuotedCode logs a warning instead of failing the open;
		// assert the column type so the ALTER TABLE is actually covered.
		require.Equal(t, "longtext", dataType)
		// Source-derived strings above MySQL's 64 KiB TEXT limit must not
		// abort instruction persistence. The migration widens every column
		// that can hold a long constant, a type body or call metadata.
		for _, column := range []struct{ table, name string }{
			{TableIrCodes, "string"},
			{TableIrCodes, "readable_name"},
			{TableIrCodes, "extra_information"},
			{TableIrConstPool, "string"},
			{TableIrTypes, "string"},
			{TableIrTypes, "extra_information"},
		} {
			columnType, ok := tableColumnType(db, column.table, column.name)
			require.True(t, ok, "%s: tableColumnType could not find %s.%s", backend, column.table, column.name)
			require.Equal(t, "longtext", columnType, "%s: %s.%s must hold source text larger than 64 KiB", backend, column.table, column.name)
		}
	}

	if backend == "sqlite" || backend == "postgres" {
		exerciseOffsetsIndexUpgrade(t, db)
		exerciseRedundantIndexPrune(t, db)
	}

	require.NoError(t, db.Create(&IrProgram{
		ProgramName: program,
		ProgramKind: Application,
	}).Error)

	// Const pool: intern a value longer than IrCodeInlineConstStringLimit so the
	// search cannot fall back to ir_codes.string, then verify the pool probe and
	// both read paths. A long value also misses the short-const preload cache, so
	// GetIrConstValue must execute its single-row query.
	const textPrefix = "conformance-const-"
	text := textPrefix + strings.Repeat("x", IrCodeInlineConstStringLimit)
	constID := InternIrConst(program, IrConstKindString, text)
	require.NotZero(t, constID)
	require.NoError(t, GetIrConstPool(program).Flush(db))
	require.True(t, irConstPoolHasProgram(context.Background(), db, program),
		"%s: const pool probe must use dialect placeholders", backend)
	value := GetIrConstValue(db, program, constID)
	require.NotNil(t, value)
	require.Equal(t, text, value.Text)

	// IR upsert: the second write must replace the row, not duplicate it.
	code := &IrCode{
		ProgramName: program,
		CodeID:      1,
		Opcode:      irCodeConstOpcode,
		ConstType:   irCodeConstTypeNormal,
		ConstID:     constID,
		Name:        "original",
		// Deliberately empty: the const search must find this row through
		// ir_const_pool_v1, not the legacy ir_codes.string fallback.
		String: "",
	}
	require.NoError(t, SaveIrCodeBatch(db, []*IrCode{code}))
	code.Name = "updated"
	require.NoError(t, SaveIrCodeBatch(db, []*IrCode{code}))

	var stored IrCode
	require.NoError(t, db.Where("program_name = ? AND code_id = ?", program, code.CodeID).First(&stored).Error)
	require.Equal(t, "updated", stored.Name)
	nativeStored := nativeGetIrCodeItemById(db, program, code.CodeID)
	require.NotNil(t, nativeStored)
	require.Equal(t, "updated", nativeStored.Name)
	var codeCount int64
	require.NoError(t, db.Model(&IrCode{}).Where("program_name = ?", program).Count(&codeCount).Error)
	require.Equal(t, int64(1), codeCount)

	batchCodes, err := nativeGetIrCodesByIds(db, program, []int64{code.CodeID})
	require.NoError(t, err)
	require.Len(t, batchCodes, 1)
	require.Equal(t, "updated", batchCodes[0].Name)

	// Const search: exact and regexp both go through the pool query.
	ids, err := nativeGetIrCodeIDsByConstType(db, program, ExactCompare, text)
	require.NoError(t, err)
	require.Equal(t, []int64{code.CodeID}, ids)
	ids, err = nativeGetIrCodeIDsByConstType(db, program, RegexpCompare, "^conformance-const-.*$")
	require.NoError(t, err)
	require.Equal(t, []int64{code.CodeID}, ids)

	exerciseLegacyConstPath(t, db, program)

	// Native multi-row INSERT for SQLite/PostgreSQL; MySQL keeps the GORM path.
	require.NoError(t, InsertIrCodes(db, []*IrCode{{
		ProgramName: program,
		CodeID:      2,
		Opcode:      1,
		Name:        "native-insert",
	}}, 10))
	nativeInserted := nativeGetIrCodeItemById(db, program, 2)
	require.NotNil(t, nativeInserted)
	require.Equal(t, "native-insert", nativeInserted.Name)

	exerciseAuditNativeReads(t, db, program)

	// Offsets: the COALESCE expression index must accept a NULL/empty name.
	require.NoError(t, SaveIrOffsetBatch(db, []*IrOffset{{
		ProgramName: program,
		ValueID:     1,
		FileHash:    "conformance-hash",
		StartOffset: 10,
		EndOffset:   20,
	}}))
	offsetName := "conformance-offset"
	otherProgram := program + "-offset-other"
	t.Cleanup(func() { _ = DeleteProgramChecked(db, otherProgram) })
	require.NoError(t, SaveIrOffsetBatch(db, []*IrOffset{
		{
			ProgramName:  program,
			ValueID:      2,
			FileHash:     "conformance-hash",
			StartOffset:  30,
			EndOffset:    40,
			VariableName: offsetName,
		},
		{
			ProgramName:  otherProgram,
			ValueID:      2,
			FileHash:     "conformance-hash-other",
			StartOffset:  50,
			EndOffset:    60,
			VariableName: offsetName,
		},
	}))
	deletedAt := time.Now()
	require.NoError(t, SaveIrOffsetBatch(db, []*IrOffset{{
		ProgramName:  program,
		ValueID:      3,
		FileHash:     "conformance-hash",
		StartOffset:  70,
		EndOffset:    80,
		VariableName: offsetName,
		Model:        Model{DeletedAt: &deletedAt},
	}}))
	var offsetCount int64
	require.NoError(t, db.Model(&IrOffset{}).Where("program_name = ?", program).Count(&offsetCount).Error)
	require.Equal(t, int64(2), offsetCount)

	// PostgreSQL rejects unary "+" on text. The native lookup must not use the
	// SQLite plan hint when a program name is present.
	nativeOffsets, err := nativeGetOffsetsByVariable(db, offsetName, 2, program)
	require.NoError(t, err, "%s: native offset lookup with a program name", backend)
	require.Len(t, nativeOffsets, 1)
	require.Equal(t, program, nativeOffsets[0].ProgramName)
	nativeOffsets, err = nativeGetOffsetsByVariable(db, offsetName, 2, otherProgram)
	require.NoError(t, err)
	require.Len(t, nativeOffsets, 1)
	require.Equal(t, otherProgram, nativeOffsets[0].ProgramName)
	nativeOffsets, err = nativeGetOffsetsByVariable(db, offsetName, 2, "")
	require.NoError(t, err)
	require.Len(t, nativeOffsets, 2)
	nativeOffsets, err = nativeGetOffsetsByVariable(db, offsetName, 3, program)
	require.NoError(t, err)
	require.Empty(t, nativeOffsets)
	nativeOffsets, err = nativeGetOffsetsByVariable(db, offsetName, 3, "")
	require.NoError(t, err)
	require.Empty(t, nativeOffsets)

	if backend == "mysql" {
		exerciseMySQLOffsetsIndexUpgrade(t, db)
	}

	// Types: upsert on (program_name, type_id).
	require.NoError(t, SaveIrTypeBatch(db, []*IrType{{ProgramName: program, TypeId: 1, String: "first"}}))
	require.NoError(t, SaveIrTypeBatch(db, []*IrType{{ProgramName: program, TypeId: 1, String: "second"}}))
	var storedType IrType
	require.NoError(t, db.Where("program_name = ? AND type_id = ?", program, 1).First(&storedType).Error)
	require.Equal(t, "second", storedType.String)
	nativeType := GetIrTypeItemById(db, program, 1)
	require.NotNil(t, nativeType)
	require.Equal(t, "second", nativeType.String)

	// MySQL TEXT stops at 64 KiB in strict mode and rejects the row with
	// `Data too long for column 'string'`. One string constant above that
	// limit must survive the const pool, the IR row and the type row.
	largeText := "conformance-large-" + strings.Repeat("y", 70*1024)
	largeConstID := InternIrConst(program, IrConstKindString, largeText)
	require.NotZero(t, largeConstID)
	require.NoError(t, GetIrConstPool(program).Flush(db))
	largeValue := GetIrConstValue(db, program, largeConstID)
	require.NotNil(t, largeValue)
	require.Equal(t, largeText, largeValue.Text)

	require.NoError(t, SaveIrCodeBatch(db, []*IrCode{{
		ProgramName: program,
		CodeID:      3,
		Opcode:      1,
		ConstID:     largeConstID,
		String:      largeText,
	}}))
	largeCode := nativeGetIrCodeItemById(db, program, 3)
	require.NotNil(t, largeCode)
	require.Equal(t, largeText, largeCode.String)

	require.NoError(t, SaveIrTypeBatch(db, []*IrType{{
		ProgramName:      program,
		TypeId:           2,
		String:           largeText,
		ExtraInformation: largeText,
	}}))
	largeType := GetIrTypeItemById(db, program, 2)
	require.NotNil(t, largeType)
	require.Equal(t, largeText, largeType.String)
	require.Equal(t, largeText, largeType.ExtraInformation)

	// Name pool: reserveNamePoolID issues the quoted MAX(name_id) query.
	cache := NewNameCache(program, true)
	nameID := cache.GetID("conformance_name")
	require.NotZero(t, nameID)
	require.NoError(t, SaveIrIndexBatch(db, []*IrIndex{{ProgramName: program, ValueID: 1, VariableID: &nameID, FieldID: &nameID}}))
	matches, err := lookupSymbolIDs(context.Background(), db, program, NameMatch|KeyMatch, []int64{nameID})
	require.NoError(t, err)
	require.Equal(t, []int64{1}, matches)
	require.NoError(t, cache.Flush())
	var nameCount int64
	require.NoError(t, db.Model(&IrNamePool{}).Where("program_name = ?", program).Count(&nameCount).Error)
	require.Equal(t, int64(1), nameCount)

	// Program lookup moved into ssadb so PostgreSQL can use "~" instead of
	// the unsupported REGEXP operator.
	found, err := LoadProgramsByRegexp(db, "^"+regexp.QuoteMeta(program)+"$")
	require.NoError(t, err)
	require.Len(t, found, 1)
	require.Equal(t, program, found[0].ProgramName)

	exercisePublicReadAPIs(t, db, program, code.CodeID)

	exerciseProgramReplacement(t, db)

	require.NoError(t, DeleteProgramChecked(db, program))
	var remaining int64
	require.NoError(t, db.Model(&IrCode{}).Where("program_name = ?", program).Count(&remaining).Error)
	require.Zero(t, remaining)
}

// exercisePublicReadAPIs runs the exported read surface, not only the native
// helpers, so a dialect regression in the API layer is caught as well.
func exercisePublicReadAPIs(t *testing.T, db *gorm.DB, program string, codeID int64) {
	t.Helper()

	code := GetIrCodeById(db, program, codeID)
	require.NotNil(t, code, "GetIrCodeById")
	require.Equal(t, "updated", code.Name)
	require.NotNil(t, GetIrCodeByIdFast(db, program, codeID), "GetIrCodeByIdFast")
	PreloadIrCodesByIdsFast(db, program, []int64{codeID})
	require.NotNil(t, GetIrCodeByIdFast(db, program, codeID), "PreloadIrCodesByIdsFast")
	require.True(t, ExistsIrCodeById(db, program, codeID), "ExistsIrCodeById hit")
	require.False(t, ExistsIrCodeById(db, program, 999999), "ExistsIrCodeById miss")

	require.NotNil(t, GetIrTypeById(db, program, 1), "GetIrTypeById")

	apps := GetApplicationPrograms([]string{program, "missing-" + program})
	require.Contains(t, apps, program)
	require.NotContains(t, apps, "missing-"+program)
	app, err := GetApplicationProgram(program)
	require.NoError(t, err)
	require.Equal(t, program, app.ProgramName)

	require.Contains(t, AllProgramNames(db), program)
	var found bool
	for _, item := range AllPrograms(db) {
		if item.ProgramName == program {
			found = true
			break
		}
	}
	require.True(t, found, "AllPrograms")

	require.NoError(t, PreloadOffsetsByValueIDs(db, program, []int64{1}))
	offsets := GetOffsetByVariable("", 1, program)
	require.Len(t, offsets, 1)
	require.Equal(t, int64(1), offsets[0].ValueID)

	var searched int
	for item := range SearchIrCodeByOpcodes(db, context.Background(), program, irCodeConstOpcode) {
		if item != nil && item.CodeID == codeID {
			searched++
		}
	}
	require.Equal(t, 1, searched, "SearchIrCodeByOpcodes")

	source := &IrSource{
		ProgramName:    program,
		SourceCodeHash: "conformance-source-hash",
		FolderPath:     "/conformance/",
		FileName:       "main.java",
		QuotedCode:     "class Main {}",
	}
	require.NoError(t, db.Create(source).Error)
	sources, err := GetIrSourceByPath("/conformance")
	require.NoError(t, err)
	require.Len(t, sources, 1)
	storedSource, err := GetIrSourceByPathAndName("/conformance", "main.java")
	require.NoError(t, err)
	require.Equal(t, source.SourceCodeHash, storedSource.SourceCodeHash)

	tree, err := GetIrSourceTreeByProgram(program)
	require.NoError(t, err)
	require.Len(t, tree, 1)
	require.Equal(t, "main.java", tree[0].FileName)
	require.False(t, tree[0].IsDir)

	require.NoError(t, db.Create(&AuditResult{ProgramName: program, TaskID: "conformance-task"}).Error)
	count, err := CountAuditResults(db)
	require.NoError(t, err)
	require.Positive(t, count)
}

// exerciseProgramReplacement covers the transaction-scoped DELETE/UPDATE
// statements in program_replace.go. They run through nativeExec, so PostgreSQL
// placeholders and identifier quoting are exercised on every backend.
func exerciseProgramReplacement(t *testing.T, db *gorm.DB) {
	t.Helper()
	suffix := uuid.NewString()
	target := "replacement-target-" + suffix
	staged := "replacement-staged-" + suffix
	t.Cleanup(func() {
		_ = DeleteProgramChecked(db, target)
		_ = DeleteProgramChecked(db, staged)
	})

	require.NoError(t, db.Create(&IrProgram{ProgramName: target, ProgramKind: Application}).Error)
	require.NoError(t, db.Create(&IrProgram{ProgramName: staged, ProgramKind: Application}).Error)

	tx := db.Begin()
	require.NoError(t, tx.Error)
	require.NoError(t, deleteProgramRowsForReplacement(tx, target))
	require.NoError(t, renameProgramRowsForReplacement(tx, staged, target))
	require.NoError(t, tx.Commit().Error)

	var count int64
	require.NoError(t, db.Model(&IrProgram{}).Where("program_name = ?", target).Count(&count).Error)
	require.Equal(t, int64(1), count)
	require.NoError(t, db.Model(&IrProgram{}).Where("program_name = ?", staged).Count(&count).Error)
	require.Zero(t, count)
}

type legacyIrConstRow struct {
	ID          int64 `gorm:"primary_key;auto_increment"`
	ProgramName string
	CodeID      int64
	ConstHash   int64
	String      string `gorm:"type:text"`
}

func (legacyIrConstRow) TableName() string { return TableIrConsts }

// exerciseLegacyConstPath creates the table an older build wrote and verifies
// both exact and regexp lookups resolve through ir_consts_v1. A new database
// does not migrate this table, so the test owns its lifecycle.
func exerciseLegacyConstPath(t *testing.T, db *gorm.DB, program string) {
	t.Helper()
	if db.HasTable(TableIrConsts) {
		require.NoError(t, db.DropTable(&legacyIrConstRow{}).Error)
	}
	require.NoError(t, db.CreateTable(&legacyIrConstRow{}).Error)
	t.Cleanup(func() { _ = db.DropTable(&legacyIrConstRow{}).Error })

	legacyProgram := program + "-legacy"
	const legacyText = "legacy-const-value"
	require.NoError(t, db.Create(&legacyIrConstRow{
		ProgramName: legacyProgram,
		CodeID:      77,
		ConstHash:   IrConstHash(legacyText),
		String:      legacyText,
	}).Error)

	ids, err := nativeGetIrCodeIDsByConstType(db, legacyProgram, ExactCompare, legacyText)
	require.NoError(t, err)
	require.Equal(t, []int64{77}, ids)
	ids, err = nativeGetIrCodeIDsByConstType(db, legacyProgram, RegexpCompare, "^legacy-const-.*$")
	require.NoError(t, err)
	require.Equal(t, []int64{77}, ids)
}

// exerciseOffsetsIndexUpgrade starts from the pre-COALESCE index definition,
// seeds the NULL/empty-name duplicates only a legacy index allowed, and proves
// SQLite and PostgreSQL merge them and replace the index in one transaction.
func exerciseOffsetsIndexUpgrade(t *testing.T, db *gorm.DB) {
	t.Helper()
	indexName := irOffsetsUniqueIndex
	require.NoError(t, db.Exec("DROP INDEX IF EXISTS "+QuoteIdent(db, indexName)).Error)
	require.NoError(t, EnsureIndex(db, IndexSpec{
		Name:    indexName,
		Table:   TableIrOffsets,
		Columns: []string{"program_name", "value_id", "file_hash", "start_offset", "end_offset", "variable_name"},
		Unique:  true,
	}))

	ddl, ok := namedIndexDefinition(db, TableIrOffsets, indexName)
	require.True(t, ok)
	require.NotContains(t, strings.ToUpper(ddl), "COALESCE")

	// The legacy unique index lets NULL and empty variable names coexist under
	// an otherwise identical key; the COALESCE key rejects both.
	program := "offset-upgrade-" + uuid.NewString()
	t.Cleanup(func() {
		_ = nativeExec(db, "DELETE FROM "+QuoteIdent(db, TableIrOffsets)+" WHERE program_name=?", program)
	})
	insert := func(name any, start int64) error {
		return nativeExec(db, "INSERT INTO "+QuoteIdent(db, TableIrOffsets)+
			" (created_at,updated_at,deleted_at,program_name,file_hash,start_offset,end_offset,variable_name,value_id)"+
			" VALUES (CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,NULL,?,?,?,?,?,?)", program, "hash", start, start+1, name, 1)
	}
	require.NoError(t, insert(nil, 1))
	require.NoError(t, insert(nil, 1))
	require.NoError(t, insert("", 1))
	require.NoError(t, insert(nil, 2))
	require.NoError(t, insert("named", 1))

	var keepID int64
	require.NoError(t, nativeQueryRowContext(db, nil,
		"SELECT COALESCE(MIN(id),0) FROM "+QuoteIdent(db, TableIrOffsets)+
			" WHERE program_name=? AND start_offset=1 AND (variable_name IS NULL OR variable_name='')", program).Scan(&keepID))

	require.NoError(t, ensureUniqueIrOffsetsIndex(db))
	ddl, ok = namedIndexDefinition(db, TableIrOffsets, indexName)
	require.True(t, ok)
	require.Contains(t, strings.ToUpper(ddl), "COALESCE")

	var count int64
	require.NoError(t, db.Model(&IrOffset{}).Where("program_name = ?", program).Count(&count).Error)
	require.Equal(t, int64(3), count, "two duplicate rows must be merged")
	var keptID int64
	require.NoError(t, nativeQueryRowContext(db, nil,
		"SELECT id FROM "+QuoteIdent(db, TableIrOffsets)+
			" WHERE program_name=? AND start_offset=1 AND (variable_name IS NULL OR variable_name='')", program).Scan(&keptID))
	require.Equal(t, keepID, keptID, "the smallest id of the duplicate group must survive")
	require.Error(t, insert(nil, 1), "the new index must reject a NULL duplicate")
	require.NoError(t, insert(nil, 3), "distinct offsets must still be accepted")
}

// exerciseRedundantIndexPrune installs one index the maintenance pass considers
// redundant and verifies it is actually dropped, not only skipped by HasIndex.
func exerciseRedundantIndexPrune(t *testing.T, db *gorm.DB) {
	t.Helper()
	const indexName = "idx_ir_codes_deleted_at"
	require.NoError(t, EnsureIndex(db, IndexSpec{
		Name:    indexName,
		Table:   TableIrCodes,
		Columns: []string{"deleted_at"},
	}))
	require.True(t, hasNamedIndex(db, TableIrCodes, indexName))

	patchIrCodeIndex(db)
	require.False(t, hasNamedIndex(db, TableIrCodes, indexName))
}

// exerciseAuditNativeReads covers the audit native queries that bypass GORM.
func exerciseAuditNativeReads(t *testing.T, db *gorm.DB, program string) {
	t.Helper()
	nodeID := NewULID()
	targetID := NewULID()
	require.NoError(t, db.Create(&AuditNode{
		AuditNodeStatus: AuditNodeStatus{ProgramName: program},
		NodeID:          nodeID,
	}).Error)
	// TmpValue is source-derived text. PostgreSQL rejects NUL at the wire
	// protocol level, so the BeforeSave hook must strip it before the row is
	// sent; a NUL here used to abort the whole audit-node batch.
	require.NoError(t, db.Create(&AuditNode{
		AuditNodeStatus: AuditNodeStatus{ProgramName: program},
		NodeID:          targetID,
		TmpValue:        "tmp\x00value",
		VerboseName:     "verbose\x00name",
	}).Error)
	require.NoError(t, db.Create(&AuditEdge{
		ProgramName:   program,
		FromNode:      nodeID,
		ToNode:        targetID,
		EdgeType:      EdgeType_Predecessor,
		AnalysisStep:  3,
		AnalysisLabel: "call\x00label",
	}).Error)

	targetNode, err := nativeGetAuditNodeById(db, targetID)
	require.NoError(t, err)
	require.NotNil(t, targetNode)
	require.Equal(t, "tmpvalue", targetNode.TmpValue)
	require.Equal(t, "verbosename", targetNode.VerboseName)

	node, err := nativeGetAuditNodeById(db, nodeID)
	require.NoError(t, err)
	require.NotNil(t, node)
	require.Equal(t, nodeID, node.NodeID)

	exportedNode, err := GetAuditNodeById(db, nodeID)
	require.NoError(t, err)
	require.NotNil(t, exportedNode)
	exportedNodes, err := GetAuditNodesByIds(db, []string{nodeID, targetID})
	require.NoError(t, err)
	require.Len(t, exportedNodes, 2)

	require.Equal(t, []string{targetID}, nativeAuditEdgeTargets(db, nodeID, EdgeType_Predecessor))
	edges := nativePredecessorEdges(db, nodeID)
	require.Len(t, edges, 1)
	require.Equal(t, targetID, edges[0].ToNode)
	require.Equal(t, int64(3), edges[0].AnalysisStep)
	require.Equal(t, "calllabel", edges[0].AnalysisLabel)
}

// exerciseMySQLOffsetsIndexUpgrade reproduces a database created before the
// COALESCE expression index. The legacy index is unique on the plain column,
// so MySQL allows repeated NULL variable_name values; the new key merges them.
// The failure path installs a trigger, which the shadow copy cannot preserve,
// and asserts that the legacy index and every row survive untouched.
func exerciseMySQLOffsetsIndexUpgrade(t *testing.T, db *gorm.DB) {
	t.Helper()
	indexName := irOffsetsUniqueIndex
	program := "mysql-index-upgrade-" + uuid.NewString()
	legacy := "CREATE UNIQUE INDEX " + QuoteIdent(db, indexName) + " ON " + QuoteIdent(db, TableIrOffsets) +
		" (program_name(191), value_id, file_hash(64), start_offset, end_offset, variable_name(191))"

	dropScratch := func() {
		for _, name := range []string{irOffsetsUpgradeStage, irOffsetsUpgradeBackup} {
			_, err := nativeExecContextDB(db, nil, "DROP TABLE IF EXISTS "+QuoteIdent(db, name))
			require.NoError(t, err)
		}
	}
	resetLegacy := func() {
		dropScratch()
		require.NoError(t, nativeExec(db, "DELETE FROM "+QuoteIdent(db, TableIrOffsets)+" WHERE program_name=?", program))
		if hasNamedIndex(db, TableIrOffsets, indexName) {
			require.NoError(t, dropIndex(db, TableIrOffsets, indexName))
		}
		require.NoError(t, nativeExec(db, legacy))
	}
	insert := func(name any, start int64) error {
		return nativeExec(db, "INSERT INTO "+QuoteIdent(db, TableIrOffsets)+
			" (created_at,updated_at,deleted_at,program_name,file_hash,start_offset,end_offset,variable_name,value_id)"+
			" VALUES (CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,NULL,?,?,?,?,?,?)", program, "hash", start, start+1, name, 9)
	}
	countProgram := func() int64 {
		var count int64
		require.NoError(t, db.Model(&IrOffset{}).Where("program_name = ?", program).Count(&count).Error)
		return count
	}
	countAll := func() int64 {
		var count int64
		require.NoError(t, db.Model(&IrOffset{}).Count(&count).Error)
		return count
	}

	t.Cleanup(func() {
		_ = nativeExec(db, "DROP TRIGGER IF EXISTS pr5647_offsets_guard")
		dropScratch()
		_ = nativeExec(db, "DELETE FROM "+QuoteIdent(db, TableIrOffsets)+" WHERE program_name=?", program)
	})

	// Upgrade with duplicates: 5 rows become 3, and the smallest id survives.
	resetLegacy()
	require.NoError(t, insert(nil, 1))
	require.NoError(t, insert(nil, 1))
	require.NoError(t, insert("", 1))
	require.NoError(t, insert(nil, 2))
	require.NoError(t, insert("named", 1))
	globalBefore := countAll()
	var keepID int64
	require.NoError(t, nativeQueryRowContext(db, nil,
		"SELECT COALESCE(MIN(id),0) FROM "+QuoteIdent(db, TableIrOffsets)+
			" WHERE program_name=? AND start_offset=1 AND (variable_name IS NULL OR variable_name='')", program).Scan(&keepID))
	require.NoError(t, nativeExec(db, "ALTER TABLE "+QuoteIdent(db, TableIrOffsets)+" AUTO_INCREMENT = 1000000"))

	require.NoError(t, ensureUniqueIrOffsetsIndex(db))
	definition, ok := namedIndexDefinition(db, TableIrOffsets, indexName)
	require.True(t, ok, "mysql: STATISTICS.EXPRESSION must expose the upgraded index")
	require.Contains(t, strings.ToUpper(definition), "COALESCE")
	require.Equal(t, int64(3), countProgram(), "two duplicate rows must be merged")
	require.Equal(t, globalBefore-2, countAll(), "no unrelated row may be lost by the swap")
	var keptID int64
	require.NoError(t, nativeQueryRowContext(db, nil,
		"SELECT id FROM "+QuoteIdent(db, TableIrOffsets)+
			" WHERE program_name=? AND start_offset=1 AND (variable_name IS NULL OR variable_name='')", program).Scan(&keptID))
	require.Equal(t, keepID, keptID, "the smallest id of the duplicate group must survive")
	require.Error(t, insert(nil, 1), "NULL variable_name must collide with its COALESCE form")
	require.Equal(t, int64(3), countProgram())
	require.NoError(t, insert(nil, 5), "distinct offsets must still be accepted")
	var newID int64
	require.NoError(t, nativeQueryRowContext(db, nil,
		"SELECT MAX(id) FROM "+QuoteIdent(db, TableIrOffsets)+" WHERE program_name=? AND start_offset=5", program).Scan(&newID))
	require.GreaterOrEqual(t, newID, int64(1000000), "the swap must preserve the auto_increment counter")

	// Failure path: a trigger would be lost by CREATE TABLE ... LIKE, so the
	// upgrade must refuse before changing rows or the index.
	resetLegacy()
	require.NoError(t, insert(nil, 1))
	require.NoError(t, insert(nil, 1))
	require.NoError(t, insert(nil, 2))
	require.NoError(t, nativeExec(db, "CREATE TRIGGER pr5647_offsets_guard BEFORE INSERT ON "+QuoteIdent(db, TableIrOffsets)+" FOR EACH ROW SET @pr5647_guard = 1"))
	beforeFailure := countAll()
	err := ensureUniqueIrOffsetsIndex(db)
	require.Error(t, err)
	require.Contains(t, err.Error(), "trigger")
	definition, ok = namedIndexDefinition(db, TableIrOffsets, indexName)
	require.True(t, ok)
	require.NotContains(t, strings.ToUpper(definition), "COALESCE", "a failed upgrade must keep the legacy index")
	require.Equal(t, beforeFailure, countAll(), "a failed upgrade must keep every row")
	require.NoError(t, nativeExec(db, "DROP TRIGGER IF EXISTS pr5647_offsets_guard"))

	// With the trigger gone the same rows upgrade cleanly.
	require.NoError(t, ensureUniqueIrOffsetsIndex(db))
	definition, ok = namedIndexDefinition(db, TableIrOffsets, indexName)
	require.True(t, ok)
	require.Contains(t, strings.ToUpper(definition), "COALESCE")
	require.Equal(t, beforeFailure-1, countAll())

	// Atomic single-ALTER path: a legacy index with no duplicates is replaced
	// without copying rows.
	resetLegacy()
	require.NoError(t, insert(nil, 1))
	require.NoError(t, insert(nil, 2))
	require.NoError(t, insert("named", 1))
	require.NoError(t, ensureUniqueIrOffsetsIndex(db))
	definition, ok = namedIndexDefinition(db, TableIrOffsets, indexName)
	require.True(t, ok)
	require.Contains(t, strings.ToUpper(definition), "COALESCE")
	require.Equal(t, int64(3), countProgram())

	for _, name := range []string{irOffsetsUpgradeStage, irOffsetsUpgradeBackup} {
		var exists int64
		require.NoError(t, nativeQueryRowContext(db, nil,
			"SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?", name).Scan(&exists))
		require.Zero(t, exists, "scratch table %s must not survive a successful upgrade", name)
	}

	// Post-publish boundary: RENAME makes the new table visible to writers. A
	// catalog failure here must keep the new table and the backup, never swap
	// the old table back over writes that already succeeded.
	resetLegacy()
	require.NoError(t, insert(nil, 1))
	require.NoError(t, insert(nil, 1))
	require.NoError(t, insert(nil, 2))
	originalCheck := irOffsetsPublishedIndexCheck
	irOffsetsPublishedIndexCheck = func(*gorm.DB, string, string) (string, bool, error) {
		return "", false, fmt.Errorf("simulated catalog outage after publish")
	}
	t.Cleanup(func() {
		irOffsetsPublishedIndexCheck = originalCheck
		dropScratch()
		_ = nativeExec(db, "DELETE FROM "+QuoteIdent(db, TableIrOffsets)+" WHERE program_name=?", program)
	})
	err = ensureUniqueIrOffsetsIndex(db)
	irOffsetsPublishedIndexCheck = originalCheck
	require.Error(t, err)
	require.Contains(t, err.Error(), "live")
	require.Contains(t, err.Error(), "could not be re-read")

	// The swap completed: the new table carries the COALESCE index and the
	// merged rows, and a new write is immediately readable from it.
	definition, ok = namedIndexDefinition(db, TableIrOffsets, indexName)
	require.True(t, ok)
	require.Contains(t, strings.ToUpper(definition), "COALESCE")
	require.Equal(t, int64(2), countProgram())
	require.NoError(t, insert(nil, 3))
	var liveRows int64
	require.NoError(t, nativeQueryRowContext(db, nil,
		"SELECT COUNT(*) FROM "+QuoteIdent(db, TableIrOffsets)+" WHERE program_name=? AND start_offset=3", program).Scan(&liveRows))
	require.Equal(t, int64(1), liveRows)

	// The old table stays as a backup for inspection; it is not swapped back
	// and not dropped.
	var backups int64
	require.NoError(t, nativeQueryRowContext(db, nil,
		"SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?", irOffsetsUpgradeBackup).Scan(&backups))
	require.Equal(t, int64(1), backups, "a post-publish check failure must retain the backup")
}

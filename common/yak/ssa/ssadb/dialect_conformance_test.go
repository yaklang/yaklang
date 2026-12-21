package ssadb

import (
	"context"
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
	"github.com/yaklang/yaklang/common/schema"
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
			if tt.backend == "postgres" {
				// The gate must hold on a real server: the version read needs
				// $1 placeholders there, and a second open must issue no DDL.
				t.Run("schema_version_reopen", func(t *testing.T) {
					exercisePostgresSchemaVersionGate(t, dsn)
				})
			}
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

// exercisePostgresSchemaVersionGate proves the gate against a real PostgreSQL
// server rather than a dialect stub: a fresh schema is migrated once and its
// version recorded, then a second open reads the row with $1 placeholders and
// runs no DDL. It works in its own schema, so the shared conformance database
// keeps its state, and drops the schema afterwards.
func exercisePostgresSchemaVersionGate(t *testing.T, dsn string) {
	t.Helper()
	admin, err := gorm.Open("postgres", dsn)
	require.NoError(t, err)
	schemaName := "ssa_reopen_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	quoted := QuoteIdent(admin, schemaName)
	require.NoError(t, admin.Exec("CREATE SCHEMA "+quoted).Error)
	t.Cleanup(func() {
		_ = admin.Exec("DROP SCHEMA IF EXISTS " + quoted + " CASCADE").Error
		_ = admin.Close()
	})
	scoped := dsn
	if strings.Contains(scoped, "?") {
		scoped += "&search_path=" + schemaName
	} else {
		scoped += "?search_path=" + schemaName
	}

	first, err := consts.CreateSSAProjectDatabaseRaw(scoped)
	require.NoError(t, err, "the first open must migrate a fresh PostgreSQL schema")
	satisfied, err := schema.SchemaVersionSatisfied(first, schema.KEY_SCHEMA_SSA_DATABASE)
	require.NoError(t, err, "the version read must use the PostgreSQL placeholder form")
	require.True(t, satisfied, "the first open must record the current version")
	// A table this build creates is the observable part of AutoMigrate. The
	// gate skips it, so a dropped table stays missing on the next open.
	require.NoError(t, first.Exec("DROP TABLE "+QuoteIdent(first, TableIrNamePool)).Error)
	require.NoError(t, first.Close())

	second, err := consts.CreateSSAProjectDatabaseRaw(scoped)
	require.NoError(t, err, "the second open must read the version row")
	t.Cleanup(func() { _ = second.Close() })
	require.False(t, second.HasTable(TableIrNamePool),
		"a store at the current version must not run AutoMigrate")
	satisfied, err = schema.SchemaVersionSatisfied(second, schema.KEY_SCHEMA_SSA_DATABASE)
	require.NoError(t, err)
	require.True(t, satisfied)
}

func runSSAConformance(t *testing.T, db *gorm.DB, backend string) {
	t.Helper()
	// The open migrated this store (or found it current) and had to record the
	// version. A store whose version write failed keeps migrating on every open,
	// so assert the row here instead of leaving that failure in a log line.
	satisfied, err := schema.SchemaVersionSatisfied(db, schema.KEY_SCHEMA_SSA_DATABASE)
	require.NoError(t, err, "%s: read the stored schema version", backend)
	require.True(t, satisfied, "%s: the open must record the current schema version", backend)

	program := "dialect-conformance-" + uuid.NewString()
	t.Cleanup(func() {
		if err := DeleteProgramChecked(db, program); err != nil {
			t.Logf("cleanup program %s: %v", program, err)
		}
	})

	// The schema patches run on open; call them again to prove index
	// maintenance is idempotent on every dialect.
	ensureIRIndexesForTest(t, db)
	require.NoError(t, db.Error)
	exerciseMemFactDedupeSQL(t, db, backend)
	indexSpecs := []IndexSpec{
		{Name: irCodesProgramOpcodeIndex, Table: TableIrCodes},
		{Name: irIndicesProgramValueIndex, Table: TableIrIndices},
		{Name: irNamePoolProgramNameIndex, Table: TableIrNamePool},
		{Name: irCodesUniqueIndex, Table: TableIrCodes},
		{Name: irOffsetsUniqueIndex, Table: TableIrOffsets},
	}
	if backend != "dm" {
		// installDMIRIndexes deliberately does not manage the const-pool
		// indexes; DM keeps those tables unindexed until a dialect-specific
		// maintenance path exists.
		indexSpecs = append(indexSpecs,
			IndexSpec{Name: "idx_ir_codes_program_opcode_code", Table: TableIrCodes},
			IndexSpec{Name: irConstPoolProgramIDIndex, Table: TableIrConstPool},
			IndexSpec{Name: irConstPoolSizeIndex, Table: TableIrConstPool},
		)
		// The legacy const lookup is a partial index. MySQL and DM reject that
		// DDL and ensureIrConstIndexes skips it there by design.
		if indexDialectFor(db).SupportsPartialIndex() {
			indexSpecs = append(indexSpecs, IndexSpec{Name: irCodeConstIDIndex, Table: TableIrCodes})
		}
	}
	for _, spec := range append(indexSpecs, irSearchIndexes()...) {
		require.True(t, hasNamedIndex(db, spec.Table, spec.Name),
			"%s: index %s on %s was not created", backend, spec.Name, spec.Table)
	}
	require.True(t, hasNamedIndex(db, TableIrTypes, irTypeUniqueIndex),
		"%s: index %s on %s was not created", backend, irTypeUniqueIndex, TableIrTypes)

	// Every dialect resolves column types through tableColumnType; a direct
	// information_schema query here would let the catalog helper drift.
	dataType, ok := tableColumnType(db, TableIrSources, "quoted_code")
	require.True(t, ok, "%s: tableColumnType could not find %s.quoted_code", backend, TableIrSources)
	require.NotEmpty(t, dataType)
	if backend == "mysql" {
		// patchIrSourceQuotedCode logs a warning instead of failing the open;
		// assert the column type so the ALTER TABLE is actually covered.
		require.Equal(t, "longtext", dataType)
		// Every bounded TEXT column can overflow: the columns whose content
		// grows with the program (serialized relations, extra_file, source
		// copies) are not a fixed set. Assert none survive rather than
		// checking a hand-maintained subset.
		remaining, err := boundedTextColumns(db, irLongTextTables)
		require.NoError(t, err)
		require.Empty(t, remaining, "%s: bounded TEXT columns must be widened to LONGTEXT: %v", backend, remaining)
	}

	if backend == "sqlite" || backend == "postgres" {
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

	// The bounded TEXT columns are not limited to source text: every serialized
	// relation grows with the program. 20k int64 values are far more than
	// 64 KiB of JSON and used to abort the flush on MySQL (Error 1406) for
	// Apache OFBiz. Program metadata carries the file index the same way.
	bigPointer := make(Int64Slice, 0, 20000)
	for i := 0; i < 20000; i++ {
		bigPointer = append(bigPointer, int64(i))
	}
	bigPairs := make(Int64Map, 0, 20000)
	for i := 0; i < 20000; i++ {
		bigPairs = append(bigPairs, item[int64]{int64(i), int64(i + 1)})
	}
	require.NoError(t, SaveIrCodeBatch(db, []*IrCode{{
		ProgramName:       program,
		CodeID:            4,
		Opcode:            1,
		Pointer:           bigPointer,
		ObjectMemberPairs: bigPairs,
	}}))
	relationCode := nativeGetIrCodeItemById(db, program, 4)
	require.NotNil(t, relationCode)
	require.Len(t, relationCode.Pointer, len(bigPointer))
	require.Len(t, relationCode.ObjectMemberPairs, len(bigPairs))

	var metadataProgram IrProgram
	require.NoError(t, db.Where("program_name = ?", program).First(&metadataProgram).Error)
	metadataProgram.ExtraFile = StringMap{"big": strings.Repeat("z", 70*1024)}
	require.NoError(t, db.Save(&metadataProgram).Error)
	require.NoError(t, db.Where("program_name = ?", program).First(&metadataProgram).Error)
	require.Len(t, metadataProgram.ExtraFile["big"], 70*1024)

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

type memFactDedupeConformanceProbe struct {
	ID          int64  `gorm:"primary_key;auto_increment"`
	ProgramName string `gorm:"not null"`
	ObjectID    int64  `gorm:"not null"`
	Marker      int64  `gorm:"not null"`
}

// exerciseMemFactDedupeSQL runs the generated dedupe statement on every
// backend. The migration's legacy NOT IN query degenerated to O(N^2) on
// PostgreSQL; each dialect must keep a set-based plan and keep only the
// highest-id row for every duplicate key.
func exerciseMemFactDedupeSQL(t *testing.T, db *gorm.DB, backend string) {
	t.Helper()
	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")
	table := "dedupe_probe_" + suffix[:12]
	t.Cleanup(func() {
		_ = db.Exec("DROP TABLE IF EXISTS " + QuoteIdent(db, table)).Error
	})
	require.NoError(t, db.Table(table).AutoMigrate(&memFactDedupeConformanceProbe{}).Error,
		"%s: migrate dedupe probe table", backend)
	for i := int64(1); i <= 3; i++ {
		require.NoError(t, db.Table(table).Create(&memFactDedupeConformanceProbe{
			ProgramName: "dedupe-probe",
			ObjectID:    7,
			Marker:      i,
		}).Error, "%s: insert dedupe probe row", backend)
	}
	require.NoError(t, db.Table(table).Create(&memFactDedupeConformanceProbe{
		ProgramName: "dedupe-probe",
		ObjectID:    8,
		Marker:      1,
	}).Error, "%s: insert clean dedupe probe row", backend)

	query, err := dedupeIRMemFactsDeleteSQL(db, table, []string{"program_name", "object_id"})
	require.NoError(t, err, "%s: build dedupe SQL", backend)
	_, err = nativeExecContextDB(db, context.Background(), query)
	require.NoError(t, err, "%s: execute dedupe SQL", backend)

	var rows []memFactDedupeConformanceProbe
	require.NoError(t, db.Table(table).Where("program_name = ? AND object_id = ?", "dedupe-probe", 7).
		Order("id").Find(&rows).Error, "%s: read deduplicated rows", backend)
	require.Len(t, rows, 1, "%s: duplicate key must keep one row", backend)
	require.Equal(t, int64(3), rows[0].Marker, "%s: highest-id row must survive", backend)

	var clean int64
	require.NoError(t, db.Table(table).Where("program_name = ? AND object_id = ?", "dedupe-probe", 8).
		Count(&clean).Error, "%s: read clean row", backend)
	require.Equal(t, int64(1), clean, "%s: a clean key must keep its row", backend)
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

	ensureIRIndexesForTest(t, db)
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

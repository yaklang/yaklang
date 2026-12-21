package ssadb

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	_ "github.com/yaklang/gorm/dialects/postgres"
)

// statementRecorder captures the statements gorm prints in detailed log mode,
// so a test can prove which maintenance statements were issued.
type statementRecorder struct {
	mu    sync.Mutex
	lines []string
}

func (r *statementRecorder) Print(values ...interface{}) {
	line := formatGormSQLLog(values...)
	if line == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lines = append(r.lines, line)
}

func (r *statementRecorder) statements() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.lines...)
}

func installRecorder(db *gorm.DB) *statementRecorder {
	recorder := &statementRecorder{}
	db.SetLogger(recorder)
	db.LogMode(true)
	return recorder
}

// TestPostgresUniqueIndexMaintenance is the real-database counterpart of the
// SQLite tests: the catalog a PostgreSQL store answers from is pg_indexes, not
// sqlite_master, and an expression key must be accepted there.
//
// It is opt-in because it creates and drops tables. Point it at a scratch
// database, never at a schema that holds real IR:
//
//	SSA_DB_TEST_POSTGRES_DSN='postgres://user:pass@host:5432/ssa_verify?sslmode=disable' \
//	  go test ./common/yak/ssa/ssadb -run TestPostgresUniqueIndexMaintenance -v
func TestPostgresUniqueIndexMaintenance(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SSA_DB_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("set SSA_DB_TEST_POSTGRES_DSN to a scratch PostgreSQL database to run this test")
	}

	db, err := gorm.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.Equal(t, "postgres", db.Dialect().GetName())

	resetPostgresIRTables(t, db)
	const rows = 200000
	insertPostgresIrCodes(t, db, rows)
	insertPostgresIrOffsets(t, db, rows)

	// 0. First pass installs the whole set on the scratch schema.
	require.NoError(t, db.Exec(
		`CREATE UNIQUE INDEX "ux_ir_codes_program_code" ON "ir_codes" ("program_name", "code_id")`,
	).Error)
	require.NoError(t, db.Exec(
		`CREATE UNIQUE INDEX "`+irOffsetsUniqueIndex+`" ON "`+TableIrOffsets+`"
			("program_name", "value_id", "file_hash", "start_offset", "end_offset", COALESCE("variable_name", ''))`,
	).Error)
	require.NoError(t, ensureIRIndexes(db))

	exercisePostgresIndexDefinitionChecks(t, db)

	// 1. Every index exists: a second pass must issue no DDL at all. A store at
	//    the current schema version never even reaches this code, so this pins
	//    the path that runs after the version row is gone.
	recorder := installRecorder(db)
	start := time.Now()
	require.NoError(t, ensureIRIndexes(db))
	elapsed := time.Since(start)
	for _, statement := range recorder.statements() {
		require.NotContains(t, strings.ToUpper(statement), "CREATE ", "an existing key must not be rebuilt")
	}
	t.Logf("index present: %d rows per table, %s, no DDL issued", rows, elapsed.Round(time.Millisecond))

	// 2. Index missing but the table is clean: build it.
	require.NoError(t, db.Exec(`DROP INDEX "ux_ir_codes_program_code"`).Error)
	require.NoError(t, db.Exec(`DROP INDEX "`+irOffsetsUniqueIndex+`"`).Error)

	recorder = installRecorder(db)
	start = time.Now()
	require.NoError(t, ensureIRIndexes(db))
	elapsed = time.Since(start)
	statements := recorder.statements()
	require.NotEmpty(t, statements, "the CREATE statements must be visible")
	for _, statement := range statements {
		require.NotContains(t, strings.ToUpper(statement), "DELETE FROM", "a clean table must never be repaired")
	}
	require.True(t, hasNamedIndex(db, TableIrCodes, irCodesUniqueIndex))
	require.True(t, hasNamedIndex(db, TableIrOffsets, irOffsetsUniqueIndex))
	t.Logf("index missing, clean table: %d rows per table, %s, no dedup", rows, elapsed.Round(time.Millisecond))

	// 3. Duplicate rows block the key. The install reports it and leaves every
	//    row in place: the duplicates are the operator's evidence, and no
	//    migration may delete them.
	require.NoError(t, db.Exec(`DROP INDEX "ux_ir_codes_program_code"`).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO ir_codes (program_name, code_id) VALUES ('duplicate-prog', 1), ('duplicate-prog', 1)`,
	).Error)

	recorder = installRecorder(db)
	err = ensureIRIndexes(db)
	for _, statement := range recorder.statements() {
		require.NotContains(t, strings.ToUpper(statement), "DELETE FROM", "the duplicate rows must survive")
	}
	require.Error(t, err)
	require.ErrorContains(t, err, "ux_ir_codes_program_code")
	require.False(t, hasNamedIndex(db, TableIrCodes, irCodesUniqueIndex))

	var duplicateRows int64
	require.NoError(t, db.Raw(
		`SELECT COUNT(*) FROM ir_codes WHERE program_name = 'duplicate-prog' AND code_id = 1`,
	).Row().Scan(&duplicateRows))
	require.Equal(t, int64(2), duplicateRows, "both duplicate rows must still be there")
	t.Logf("duplicate rows: reported, both rows kept, index not created")
}

// exercisePostgresIndexDefinitionChecks proves EnsureIndex verifies the
// catalog definition (columns, uniqueness, partial predicate and validity)
// instead of accepting a same-named index that enforces something else.
func exercisePostgresIndexDefinitionChecks(t *testing.T, db *gorm.DB) {
	t.Helper()
	const table = "ir_index_definition_probe"
	require.NoError(t, db.Exec(`DROP TABLE IF EXISTS "`+table+`"`).Error)
	t.Cleanup(func() { _ = db.Exec(`DROP TABLE IF EXISTS "` + table + `"`).Error })
	require.NoError(t, db.Exec(`CREATE TABLE "`+table+`" (
		id BIGSERIAL PRIMARY KEY,
		program_name TEXT NOT NULL,
		code_id BIGINT NOT NULL
	)`).Error)

	spec := IndexSpec{
		Name:     "ux_probe_definition",
		Table:    table,
		Columns:  []string{"program_name", "code_id"},
		Unique:   true,
		Required: true,
	}
	makeIndex := func(ddl string) {
		t.Helper()
		require.NoError(t, db.Exec(`DROP INDEX IF EXISTS "`+spec.Name+`"`).Error)
		require.NoError(t, db.Exec(ddl).Error)
	}

	makeIndex(`CREATE INDEX "` + spec.Name + `" ON "` + table + `" ("program_name", "code_id")`)
	err := EnsureIndex(db, spec)
	require.ErrorContains(t, err, "different definition")
	require.ErrorContains(t, err, "indisunique")

	makeIndex(`CREATE UNIQUE INDEX "` + spec.Name + `" ON "` + table + `" ("code_id", "program_name")`)
	err = EnsureIndex(db, spec)
	require.ErrorContains(t, err, "different definition")
	require.ErrorContains(t, err, "key 1")

	makeIndex(`CREATE UNIQUE INDEX "` + spec.Name + `" ON "` + table +
		`" ("program_name", "code_id") WHERE code_id > 0`)
	err = EnsureIndex(db, spec)
	require.ErrorContains(t, err, "different definition")
	require.ErrorContains(t, err, "partial predicate")

	require.NoError(t, db.Exec(`DROP INDEX IF EXISTS "`+spec.Name+`"`).Error)
	require.NoError(t, EnsureIndex(db, spec))
	require.NoError(t, EnsureIndex(db, spec), "a matching key is accepted without DDL")
}

func resetPostgresIRTables(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Exec(`DROP TABLE IF EXISTS "ir_codes"`).Error)
	require.NoError(t, db.Exec(`DROP TABLE IF EXISTS "`+TableIrOffsets+`"`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE "ir_codes" (
		id BIGSERIAL PRIMARY KEY,
		program_name TEXT NOT NULL,
		code_id BIGINT NOT NULL,
		opcode BIGINT NOT NULL DEFAULT 0,
		deleted_at TIMESTAMPTZ
	)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE "`+TableIrOffsets+`" (
		id BIGSERIAL PRIMARY KEY,
		program_name TEXT NOT NULL,
		value_id BIGINT NOT NULL,
		file_hash TEXT NOT NULL,
		start_offset BIGINT NOT NULL,
		end_offset BIGINT NOT NULL,
		variable_name TEXT
	)`).Error)
}

func insertPostgresIrCodes(t *testing.T, db *gorm.DB, rows int) {
	t.Helper()
	require.NoError(t, db.Exec(
		`INSERT INTO "ir_codes" ("program_name", "code_id")
		 SELECT 'prog-' || (g % 7), g FROM generate_series(1, ?) AS g`, rows,
	).Error)
}

func insertPostgresIrOffsets(t *testing.T, db *gorm.DB, rows int) {
	t.Helper()
	require.NoError(t, db.Exec(
		`INSERT INTO "`+TableIrOffsets+`" ("program_name", "value_id", "file_hash", "start_offset", "end_offset", "variable_name")
		 SELECT 'prog', g, 'hash-' || (g % 3), g * 10, g * 10 + 5, ''
		 FROM generate_series(1, ?) AS g`, rows,
	).Error)
}

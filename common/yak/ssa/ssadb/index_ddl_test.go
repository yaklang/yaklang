package ssadb

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	_ "github.com/yaklang/gorm/dialects/sqlite"
)

func specByName(t *testing.T, name string) IndexSpec {
	t.Helper()
	for _, spec := range irIndexSpecs() {
		if spec.Name == name {
			return spec
		}
	}
	t.Fatalf("index spec %s is not declared", name)
	return IndexSpec{}
}

// mysqlRenderForTest renders MySQL DDL with a fixed version capability. The
// adapter itself probes the live server, so offline tests pick the branch
// through the renderer instead of a struct field.
func mysqlRenderForTest(functional bool) func(IndexSpec) (string, bool) {
	return func(spec IndexSpec) (string, bool) { return mysqlCreateIndexSQL(functional, spec) }
}

// TestCreateIndexSQLDoesNotRelyOnIfNotExists pins the portability rule that
// made MySQL and DM unable to create any IR index: both reject
// "CREATE INDEX IF NOT EXISTS". Existence is answered by the catalog instead.
func TestCreateIndexSQLDoesNotRelyOnIfNotExists(t *testing.T) {
	renderers := []func(IndexSpec) (string, bool){
		func(spec IndexSpec) (string, bool) { return standardIndexDialect{}.CreateIndexSQL(nil, spec) },
		mysqlRenderForTest(true),
	}
	for _, render := range renderers {
		for _, spec := range irIndexSpecs() {
			ddl, ok := render(spec)
			require.True(t, ok, spec.Name)
			require.NotContains(t, ddl, "IF NOT EXISTS", spec.Name)
		}
	}
}

// TestCreateIndexSQLQuotesPerDialect keeps identifier quoting with the adapter.
// MySQL reads double quotes as string literals unless ANSI_QUOTES is set.
func TestCreateIndexSQLQuotesPerDialect(t *testing.T) {
	codes := specByName(t, irCodesUniqueIndex)

	ddl, ok := standardIndexDialect{}.CreateIndexSQL(nil, codes)
	require.True(t, ok)
	require.Equal(t,
		`CREATE UNIQUE INDEX "ux_ir_codes_program_code" ON "ir_codes" ("program_name", "code_id")`,
		ddl)

	ddl, ok = mysqlCreateIndexSQL(true, codes)
	require.True(t, ok)
	require.Equal(t,
		"CREATE UNIQUE INDEX `ux_ir_codes_program_code` ON `ir_codes` (`program_name`, `code_id`)",
		ddl)
}

// TestCreateIndexSQLWrapsMySQLExpressionKeys covers the one syntax difference
// left in the key itself: MySQL functional key parts need their own
// parentheses.
func TestCreateIndexSQLWrapsMySQLExpressionKeys(t *testing.T) {
	offsets := specByName(t, irOffsetsUniqueIndex)

	ddl, ok := standardIndexDialect{}.CreateIndexSQL(nil, offsets)
	require.True(t, ok)
	require.Contains(t, ddl, "COALESCE(variable_name, '')")
	require.NotContains(t, ddl, "(COALESCE(variable_name, ''))")

	ddl, ok = mysqlCreateIndexSQL(true, offsets)
	require.True(t, ok, "MySQL 8.0.13+ indexes the expression as a functional key part")
	require.Contains(t, ddl, "(COALESCE(variable_name, ''))")
	require.Contains(t, ddl, "(`program_name`(191)", "the prefix keeps the key inside InnoDB's limit")
}

// TestCreateIndexSQLSkipsUnsupportedExpressionKey proves an older MySQL server
// is skipped explicitly instead of receiving a statement it rejects on every
// open.
func TestCreateIndexSQLSkipsUnsupportedExpressionKey(t *testing.T) {
	offsets := specByName(t, irOffsetsUniqueIndex)
	_, ok := mysqlCreateIndexSQL(false, offsets)
	require.False(t, ok, "MySQL before 8.0.13 cannot index an expression")

	// A key made only of columns is still creatable on that server.
	codes := specByName(t, irCodesUniqueIndex)
	_, ok = mysqlCreateIndexSQL(false, codes)
	require.True(t, ok)
}

func TestCreateIndexSQLPartialPredicate(t *testing.T) {
	spec := IndexSpec{
		Name:    "idx_partial",
		Table:   TableIrCodes,
		Columns: []string{"program_name"},
		Where:   "const_id <> 0",
	}
	ddl, ok := standardIndexDialect{}.CreateIndexSQL(nil, spec)
	require.True(t, ok)
	require.True(t, strings.HasSuffix(ddl, "WHERE const_id <> 0"), ddl)
}

func TestDialectCapabilities(t *testing.T) {
	require.True(t, standardIndexDialect{}.SupportsPartialIndex())
	require.False(t, mysqlIndexDialect{}.SupportsPartialIndex())
	require.False(t, dmIndexDialect{}.SupportsPartialIndex())

	require.True(t, standardIndexDialect{}.SupportsIndexPruning())
	require.False(t, mysqlIndexDialect{}.SupportsIndexPruning())
	require.False(t, dmIndexDialect{}.SupportsIndexPruning())
}

func TestIndexDialectForSQLiteUsesStandardAdapter(t *testing.T) {
	db, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "dialect.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, ok := indexDialectFor(db).(standardIndexDialect)
	require.True(t, ok)
}

func TestMySQLVersionSupportsFunctionalIndex(t *testing.T) {
	require.True(t, mysqlVersionSupportsFunctionalIndex("8.0.13"))
	require.True(t, mysqlVersionSupportsFunctionalIndex("8.0.36-log"))
	require.True(t, mysqlVersionSupportsFunctionalIndex("8.4.0"))
	require.False(t, mysqlVersionSupportsFunctionalIndex("8.0.12"))
	require.False(t, mysqlVersionSupportsFunctionalIndex("5.7.44-log"))
	require.False(t, mysqlVersionSupportsFunctionalIndex("10.11.6-MariaDB"))
	require.False(t, mysqlVersionSupportsFunctionalIndex(""))
}

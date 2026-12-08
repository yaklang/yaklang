package ssadb

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
)

// migratorFixtureRow is a dialect-neutral table for the migration pipeline. It
// carries the same key shape as the offsets key (a nullable string part next to
// two plain columns) without touching a production table.
type migratorFixtureRow struct {
	ID           uint64 `gorm:"primary_key"`
	ProgramName  string
	ValueID      int64
	VariableName *string
}

func (migratorFixtureRow) TableName() string {
	return migratorFixtureTable
}

// migratorFixtureTable is set per subtest; GORM resolves TableName at call time.
var migratorFixtureTable string

func newMigratorFixture(t *testing.T, db *gorm.DB) string {
	t.Helper()
	migratorFixtureTable = "mig_fix_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:10]
	table := migratorFixtureTable
	require.NoError(t, db.AutoMigrate(&migratorFixtureRow{}).Error)
	t.Cleanup(func() {
		_ = nativeExec(db, "DROP TABLE IF EXISTS "+QuoteIdent(db, table))
	})
	return table
}

func insertMigratorRow(t *testing.T, db *gorm.DB, table, program string, valueID int64, variable *string) {
	t.Helper()
	var value any
	if variable != nil {
		value = *variable
	}
	require.NoError(t, nativeExec(db,
		"INSERT INTO "+QuoteIdent(db, table)+" (program_name, value_id, variable_name) VALUES (?, ?, ?)",
		program, valueID, value))
}

func countMigratorRows(t *testing.T, db *gorm.DB, table string) int64 {
	t.Helper()
	var count int64
	require.NoError(t, nativeQueryRowContext(db, nil,
		"SELECT COUNT(*) FROM "+QuoteIdent(db, table)).Scan(&count))
	return count
}

// migratorTestSpec builds a spec for the fixture: the key is
// (program_name, value_id, COALESCE(variable_name, ”)).
func migratorTestSpec(db *gorm.DB, table, index string, policy DuplicatePolicy) UniqueIndexSpec {
	return UniqueIndexSpec{
		IndexSpec: IndexSpec{
			Name:        index,
			Table:       table,
			Columns:     []string{"program_name", "value_id"},
			Expressions: []string{"COALESCE(" + QuoteIdent(db, "variable_name") + ", '')"},
			Unique:      true,
		},
		Expected: []KeyPart{
			{Column: "program_name"},
			{Column: "value_id"},
			{Contains: "coalesce("},
		},
		Duplicates:         policy,
		MergeWithoutLegacy: policy != DuplicatesManual,
		MergeFilter:        "variable_name IS NULL OR variable_name = ''",
	}
}

// TestUniqueIndexMigrator is the table-driven contract of the migration
// pipeline: every scenario runs against every backend whose DSN is set, exactly
// like TestSSADialectConformance.
func TestUniqueIndexMigrator(t *testing.T) {
	scenarios := []struct {
		name string
		run  func(t *testing.T, db *gorm.DB, backend string)
	}{
		{
			name: "creates_missing_key_and_is_idempotent",
			run: func(t *testing.T, db *gorm.DB, backend string) {
				table := newMigratorFixture(t, db)
				index := "ux_" + table
				insertMigratorRow(t, db, table, "p", 1, nil)

				merged, err := ensureUniqueIndex(db, migratorTestSpec(db, table, index, DuplicatesMergeOldest))
				require.NoError(t, err)
				require.Zero(t, merged)

				probe, ok := findIndexProbe(mustProbeIndexes(t, db, table), index)
				require.True(t, ok, "%s: the key was not created", backend)
				require.True(t, probe.Unique)
				require.False(t, probe.Partial)

				// A second call sees a qualifying index and changes nothing.
				merged, err = ensureUniqueIndex(db, migratorTestSpec(db, table, index, DuplicatesMergeOldest))
				require.NoError(t, err)
				require.Zero(t, merged)
				require.EqualValues(t, 1, countMigratorRows(t, db, table))
			},
		},
		{
			name: "replaces_non_unique_index_with_the_canonical_name",
			run: func(t *testing.T, db *gorm.DB, backend string) {
				table := newMigratorFixture(t, db)
				index := "ux_" + table
				require.NoError(t, nativeExec(db, "CREATE INDEX "+QuoteIdent(db, index)+
					" ON "+QuoteIdent(db, table)+" (program_name, value_id)"))

				merged, err := ensureUniqueIndex(db, migratorTestSpec(db, table, index, DuplicatesMergeOldest))
				require.NoError(t, err)
				require.Zero(t, merged)

				probe, ok := findIndexProbe(mustProbeIndexes(t, db, table), index)
				require.True(t, ok, "%s: the replacement key is missing", backend)
				require.True(t, probe.Unique, "%s: the non-unique index was kept", backend)
			},
		},
		{
			name: "merges_duplicates_and_keeps_the_oldest_row",
			run: func(t *testing.T, db *gorm.DB, backend string) {
				if backend == "mysql" {
					// MySQL commits DDL implicitly, so this policy never merges
					// there. The shadow-swap scenario covers its merge path.
					t.Skip("MySQL never merges outside a shadow copy")
				}
				table := newMigratorFixture(t, db)
				index := "ux_" + table
				insertMigratorRow(t, db, table, "p", 1, nil)
				insertMigratorRow(t, db, table, "p", 1, nil)
				insertMigratorRow(t, db, table, "p", 1, ptrString(""))
				insertMigratorRow(t, db, table, "p", 2, nil)

				var keepID int64
				require.NoError(t, nativeQueryRowContext(db, nil,
					"SELECT MIN(id) FROM "+QuoteIdent(db, table)+" WHERE value_id = 1").Scan(&keepID))

				merged, err := ensureUniqueIndex(db, migratorTestSpec(db, table, index, DuplicatesMergeOldest))
				require.NoError(t, err)
				require.EqualValues(t, 2, merged, "%s: two duplicate rows must be merged", backend)
				require.EqualValues(t, 2, countMigratorRows(t, db, table))

				var keptID int64
				require.NoError(t, nativeQueryRowContext(db, nil,
					"SELECT id FROM "+QuoteIdent(db, table)+" WHERE value_id = 1").Scan(&keptID))
				require.Equal(t, keepID, keptID, "the oldest row of a duplicate group must survive")
			},
		},
		{
			name: "keeps_duplicates_when_the_spec_forbids_merging",
			run: func(t *testing.T, db *gorm.DB, backend string) {
				table := newMigratorFixture(t, db)
				index := "ux_" + table
				insertMigratorRow(t, db, table, "p", 1, nil)
				insertMigratorRow(t, db, table, "p", 1, nil)

				spec := migratorTestSpec(db, table, index, DuplicatesMergeOldest)
				spec.MergeWithoutLegacy = false
				_, err := ensureUniqueIndex(db, spec)
				require.Error(t, err, "%s: duplicate rows must fail the create", backend)
				if backend == "mysql" {
					require.Contains(t, err.Error(), "no row and no index was removed")
				} else {
					require.Contains(t, err.Error(), "existing rows are kept")
				}
				require.EqualValues(t, 2, countMigratorRows(t, db, table))
				_, ok := findIndexProbe(mustProbeIndexes(t, db, table), index)
				require.False(t, ok, "%s: no key may be claimed after a failed create", backend)
			},
		},
		{
			name: "manual_policy_never_deletes_or_drops",
			run: func(t *testing.T, db *gorm.DB, backend string) {
				table := newMigratorFixture(t, db)
				index := "ux_" + table
				// A non-unique index owns the canonical name; a legacy reader can
				// still use it, so it must survive.
				require.NoError(t, nativeExec(db, "CREATE INDEX "+QuoteIdent(db, index)+
					" ON "+QuoteIdent(db, table)+" (program_name, value_id)"))
				insertMigratorRow(t, db, table, "p", 1, nil)
				insertMigratorRow(t, db, table, "p", 1, nil)

				spec := migratorTestSpec(db, table, index, DuplicatesManual)
				spec.ManualSentinel = ErrIrTypeUniqueKeyManualMigration
				_, err := ensureUniqueIndex(db, spec)
				require.Error(t, err)
				if backend == "mysql" {
					// MySQL adds the key under a free name, and the build fails on
					// the duplicate rows it refuses to delete.
					require.ErrorIs(t, err, ErrIrTypeUniqueKeyManualMigration)
					require.Contains(t, err.Error(), "no row and no index was removed")
					require.True(t, hasNamedIndex(db, table, index), "the legacy index must be kept")
				} else {
					require.Contains(t, err.Error(), "rolled back")
				}
				require.EqualValues(t, 2, countMigratorRows(t, db, table))
			},
		},
		{
			name: "shadow_swap_publishes_merged_rows",
			run: func(t *testing.T, db *gorm.DB, backend string) {
				if backend != "mysql" {
					t.Skip("the shadow copy is the MySQL-only strategy")
				}
				table := newMigratorFixture(t, db)
				index := "ux_" + table
				require.NoError(t, nativeExec(db, "CREATE INDEX "+QuoteIdent(db, index)+
					" ON "+QuoteIdent(db, table)+" (program_name, value_id)"))
				insertMigratorRow(t, db, table, "p", 1, nil)
				insertMigratorRow(t, db, table, "p", 1, nil)
				insertMigratorRow(t, db, table, "p", 2, nil)

				spec := migratorTestSpec(db, table, index, DuplicatesMergeOldest)
				spec.Stage = table + "_stage"
				spec.Backup = table + "_backup"
				t.Cleanup(func() {
					for _, name := range []string{spec.Stage, spec.Backup} {
						_ = nativeExec(db, "DROP TABLE IF EXISTS "+QuoteIdent(db, name))
					}
				})
				merged, err := ensureUniqueIndex(db, spec)
				require.NoError(t, err)
				require.EqualValues(t, 1, merged)
				require.EqualValues(t, 2, countMigratorRows(t, db, table))
				probe, ok := findIndexProbe(mustProbeIndexes(t, db, table), index)
				require.True(t, ok)
				require.True(t, probe.Unique)
				require.True(t, spec.satisfiedByProbe(probe))
				require.False(t, hasNamedIndex(db, table, spec.Backup), "a successful swap drops the backup")
			},
		},
	}

	for _, backend := range []struct {
		name string
		env  string
	}{
		{name: "sqlite"},
		{name: "postgres", env: "YAK_SSA_CONFORMANCE_PG_DSN"},
		{name: "mysql", env: "YAK_SSA_CONFORMANCE_MYSQL_DSN"},
	} {
		for _, scenario := range scenarios {
			t.Run(backend.name+"/"+scenario.name, func(t *testing.T) {
				dsn := conformanceDSN(t, backend.name, backend.env)
				db := openConformanceDB(t, dsn)
				scenario.run(t, db, backend.name)
			})
		}
	}
}

func mustProbeIndexes(t *testing.T, db *gorm.DB, table string) []indexProbe {
	t.Helper()
	probes, err := probeTableIndexes(db, table)
	require.NoError(t, err)
	return probes
}

func ptrString(value string) *string { return &value }

// TestUniqueIndexSpecRejectsForeignKeys guards the invariant that a stored index
// only qualifies when its key parts match exactly, in order and without extra
// columns.
func TestUniqueIndexSpecRejectsForeignKeys(t *testing.T) {
	spec := UniqueIndexSpec{
		IndexSpec: IndexSpec{
			Name:    "ux_key",
			Table:   "t",
			Columns: []string{"program_name", "type_id"},
			Unique:  true,
		},
	}
	tests := []struct {
		name  string
		probe indexProbe
		want  bool
	}{
		{"exact", indexProbe{Unique: true, Valid: true, Parts: []string{"program_name", "type_id"}}, true},
		{"mysql prefix", indexProbe{Unique: true, Valid: true, Parts: []string{"program_name(191)", "type_id"}}, true},
		{"reversed", indexProbe{Unique: true, Valid: true, Parts: []string{"type_id", "program_name"}}, false},
		{"extra column", indexProbe{Unique: true, Valid: true, Parts: []string{"program_name", "type_id", "kind"}}, false},
		{"non unique", indexProbe{Unique: false, Valid: true, Parts: []string{"program_name", "type_id"}}, false},
		{"partial", indexProbe{Unique: true, Partial: true, Valid: true, Parts: []string{"program_name", "type_id"}}, false},
		{"invalid", indexProbe{Unique: true, Valid: false, Parts: []string{"program_name", "type_id"}}, false},
		{"expression part", indexProbe{Unique: true, Valid: true, Parts: []string{"program_name", "coalesce(type_id,'')"}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, spec.satisfiedByProbe(tt.probe))
		})
	}
}

func TestSplitKeyListHandlesBothCatalogShapes(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{
			name: "sqlite statement",
			in:   `CREATE UNIQUE INDEX "ux" ON "t" (program_name, COALESCE("variable_name", ''))`,
			want: []string{"program_name", `COALESCE("variable_name", '')`},
		},
		{
			name: "postgres statement",
			in:   `CREATE UNIQUE INDEX ux ON public.t USING btree (program_name, COALESCE(variable_name, ''::text))`,
			want: []string{"program_name", `COALESCE(variable_name, ''::text)`},
		},
		{
			name: "mysql key list",
			in:   "program_name(191),value_id,coalesce(`variable_name`,_utf8mb4'')",
			want: []string{"program_name(191)", "value_id", "coalesce(`variable_name`,_utf8mb4'')"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, splitKeyList(tt.in))
		})
	}
}

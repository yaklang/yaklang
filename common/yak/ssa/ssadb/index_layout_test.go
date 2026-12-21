package ssadb

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
)

// ensureIRIndexesForTest installs the IR indexes on a bare test database.
func ensureIRIndexesForTest(tb testing.TB, db *gorm.DB) {
	tb.Helper()
	require.NoError(tb, ensureIRIndexes(db))
}

func TestNewIRSchemaUsesCanonicalLookupIndexes(t *testing.T) {
	db := setupA2LoaderDB(t)
	require.NoError(t, db.AutoMigrate(&IrType{}, &IrOffset{}).Error)
	ensureIRIndexesForTest(t, db)
	for _, tc := range []struct{ table, index string }{
		{TableIrCodes, "ux_ir_codes_program_code"},
		{TableIrTypes, irTypeUniqueIndex},
		{TableIrOffsets, irOffsetsUniqueIndex},
	} {
		t.Run(tc.table, func(t *testing.T) {
			require.True(t, hasNamedIndex(db, tc.table, tc.index))
		})
	}
	code := &IrCode{ProgramName: t.Name(), CodeID: 7, Name: "before"}
	require.NoError(t, SaveIrCodeBatch(db, []*IrCode{code}))
	var before IrCode
	require.NoError(t, db.Where("program_name=? AND code_id=?", t.Name(), 7).First(&before).Error)
	code.Name = "after"
	require.NoError(t, SaveIrCodeBatch(db, []*IrCode{code}))
	var after IrCode
	require.NoError(t, db.Where("program_name=? AND code_id=?", t.Name(), 7).First(&after).Error)
	require.Equal(t, before.ID, after.ID, "canonical upsert retains the persisted row ID")
	require.Equal(t, "after", after.Name)
}

// A database upgraded from the pre-v2 schema still owns the index name
// "ux_ir_types_program_type" on the legacy ir_types table. SQLite index names
// are database-wide, so asking for that name on ir_types_v2 fails and leaves
// the new table without the conflict target every type write upserts on. The
// table-specific name must not collide, and the legacy index must survive.
func TestTypeKeyNameDoesNotCollideWithLegacyTable(t *testing.T) {
	db := setupA2LoaderDB(t)
	require.NoError(t, db.AutoMigrate(&IrType{}, &IrOffset{}).Error)
	require.NoError(t, db.Exec(`CREATE TABLE ir_types (id INTEGER PRIMARY KEY)`).Error)
	require.NoError(t, db.Exec(`CREATE INDEX ux_ir_types_program_type ON ir_types (id)`).Error)

	ensureIRIndexesForTest(t, db)

	require.True(t, hasNamedIndex(db, TableIrTypes, irTypeUniqueIndex))
	require.True(t, hasNamedIndex(db, "ir_types", "ux_ir_types_program_type"),
		"the legacy table and its index must not be touched")
}

// A store that already holds duplicate rows cannot receive its required key.
// The install reports the table and the key by name and leaves every row in
// place: the duplicates are the operator's evidence, never a migration's to
// delete, and no shadow table is built to work around them.
func TestRequiredKeyFailsFastOnDuplicateRows(t *testing.T) {
	t.Run("ir_types_v2", func(t *testing.T) {
		db := setupA2LoaderDB(t)
		require.NoError(t, db.AutoMigrate(&IrType{}).Error)
		for i := 0; i < 2; i++ {
			require.NoError(t, db.Create(&IrType{ProgramName: "p", TypeId: 7, String: "dup"}).Error)
		}

		err := ensureIRIndexes(db)

		require.Error(t, err)
		require.True(t, errors.Is(err, schema.ErrRequiredSchemaPatch), "got %v", err)
		require.Contains(t, err.Error(), irTypeUniqueIndex, "the error must name the key")
		require.Contains(t, err.Error(), TableIrTypes, "the error must name the table")
		require.False(t, hasNamedIndex(db, TableIrTypes, irTypeUniqueIndex))
		var count int64
		require.NoError(t, db.Model(&IrType{}).Count(&count).Error)
		require.EqualValues(t, 2, count, "a blocked key must not delete a row")
	})

	t.Run("ir_offsets_v2", func(t *testing.T) {
		db := setupA2LoaderDB(t)
		require.NoError(t, db.AutoMigrate(&IrOffset{}).Error)
		for i := 0; i < 2; i++ {
			require.NoError(t, db.Create(&IrOffset{
				ProgramName: "p", ValueID: 1, FileHash: "h", StartOffset: 1, EndOffset: 2,
			}).Error)
		}

		err := ensureIRIndexes(db)

		require.Error(t, err)
		require.True(t, errors.Is(err, schema.ErrRequiredSchemaPatch), "got %v", err)
		require.Contains(t, err.Error(), irOffsetsUniqueIndex, "the error must name the key")
		require.Contains(t, err.Error(), TableIrOffsets, "the error must name the table")
		require.False(t, hasNamedIndex(db, TableIrOffsets, irOffsetsUniqueIndex))
		var count int64
		require.NoError(t, db.Model(&IrOffset{}).Count(&count).Error)
		require.EqualValues(t, 2, count, "a blocked key must not delete a row")
	})
}

// A store written by the previous engine can hold the same derived memory fact
// more than once, because the old write path had no conflict target. Those
// duplicates would block the required unique key and make the store unopenable;
// the migration collapses them first, keeping exactly one row per key.
func TestLegacyMemFactDuplicatesAreCollapsed(t *testing.T) {
	db := setupA2LoaderDB(t)
	require.NoError(t, db.AutoMigrate(&IrMemObject{}, &IrMemOp{}, &IrAliasEdge{}).Error)

	for i := 0; i < 3; i++ {
		require.NoError(t, db.Create(&IrMemObject{ProgramName: "p", ObjectID: 7, FuncID: int64(i)}).Error)
	}
	for i := 0; i < 2; i++ {
		require.NoError(t, db.Create(&IrMemOp{ProgramName: "p", SiteID: 9, OpKind: 1, ArgOrdinal: 1, FuncID: int64(i)}).Error)
	}
	for i := 0; i < 4; i++ {
		require.NoError(t, db.Create(&IrAliasEdge{ProgramName: "p", DstID: 1, SrcID: 2, EdgeKind: 1, FuncID: int64(i)}).Error)
	}

	require.NoError(t, dedupeIRMemFacts(db))
	ensureIRIndexesForTest(t, db)

	for _, tc := range []struct {
		model any
		index string
		rows  int64
	}{
		{&IrMemObject{}, uxIrMemObjectsProgObj, 1},
		{&IrMemOp{}, uxIrMemOpsProgSiteOrd, 1},
		{&IrAliasEdge{}, uxIrAliasEdgesProgEdge, 1},
	} {
		var count int64
		require.NoError(t, db.Model(tc.model).Count(&count).Error)
		require.EqualValues(t, tc.rows, count, "%s: one row per key must remain", tc.index)
	}
	require.True(t, hasNamedIndex(db, TableIrMemObjects, uxIrMemObjectsProgObj))
	require.True(t, hasNamedIndex(db, TableIrMemOps, uxIrMemOpsProgSiteOrd))
	require.True(t, hasNamedIndex(db, TableIrAliasEdges, uxIrAliasEdgesProgEdge))

	var object IrMemObject
	require.NoError(t, db.Where("program_name = ? AND object_id = ?", "p", 7).First(&object).Error)
	require.Equal(t, int64(2), object.FuncID, "the highest-id row must survive")
	var op IrMemOp
	require.NoError(t, db.Where("program_name = ? AND site_id = ? AND op_kind = ? AND arg_ordinal = ?", "p", 9, 1, 1).First(&op).Error)
	require.Equal(t, int64(1), op.FuncID, "the highest-id row must survive")
	var edge IrAliasEdge
	require.NoError(t, db.Where("program_name = ? AND dst_id = ? AND src_id = ? AND edge_kind = ? AND const_offset = ?", "p", 1, 2, 1, 0).First(&edge).Error)
	require.Equal(t, int64(3), edge.FuncID, "the highest-id row must survive")
}

// A store already carrying the required unique key cannot contain duplicate
// keys. Running the dedupe statement anyway is pure full-table work; the
// migration must recognize the key and skip the table.
func TestLegacyMemFactDedupeSkipsTablesWithRequiredUniqueIndex(t *testing.T) {
	recorder := &driverStatementRecorder{}
	db := openDedupeRecordingSQLiteDB(t, recorder)
	require.NoError(t, db.AutoMigrate(&IrMemObject{}, &IrMemOp{}, &IrAliasEdge{}).Error)
	ensureIRIndexesForTest(t, db)
	require.NoError(t, db.Create(&IrMemObject{ProgramName: "p", ObjectID: 7, FuncID: 1}).Error)

	recorder.reset()
	require.NoError(t, dedupeIRMemFacts(db))

	for _, statement := range recorder.snapshot() {
		require.NotContains(t, strings.ToUpper(statement), "DELETE FROM",
			"a table with its required unique key must not be deduplicated: %s", statement)
	}
	var count int64
	require.NoError(t, db.Model(&IrMemObject{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
}

package ssadb

import (
	"errors"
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
	require.NoError(t, db.AutoMigrate(
		&IrType{}, &IrOffset{},
		&IrMemObject{}, &IrMemOp{}, &IrAliasEdge{},
	).Error)
	ensureIRIndexesForTest(t, db)
	for _, tc := range []struct{ table, index string }{
		{TableIrCodes, "ux_ir_codes_program_code"},
		{TableIrTypes, irTypeUniqueIndex},
		{TableIrOffsets, irOffsetsUniqueIndex},
		{TableIrMemObjects, uxIrMemObjectsProgObj},
		{TableIrMemOps, uxIrMemOpsProgSiteOrd},
		{TableIrAliasEdges, uxIrAliasEdgesProgEdge},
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

// A legacy store still owns the v1 memory-fact tables and their unprefixed
// index names. SQLite index names are database-wide, so the v2 tables must use
// versioned index names and leave every legacy table and index untouched.
func TestMemFactV2TablesDoNotCollideWithLegacyV1(t *testing.T) {
	db := setupA2LoaderDB(t)
	require.NoError(t, db.AutoMigrate(&IrMemObject{}, &IrMemOp{}, &IrAliasEdge{}).Error)
	legacy := []struct{ table, index string }{
		{"ir_mem_objects_v1", "ux_ir_mem_objects_prog_obj"},
		{"ir_mem_ops_v1", "ux_ir_mem_ops_prog_site_ord"},
		{"ir_alias_edges_v1", "ux_ir_alias_edges_prog_edge"},
	}
	for _, item := range legacy {
		require.NoError(t, db.Exec("CREATE TABLE "+item.table+" (id INTEGER PRIMARY KEY)").Error)
		require.NoError(t, db.Exec("CREATE INDEX "+item.index+" ON "+item.table+" (id)").Error)
	}

	ensureIRIndexesForTest(t, db)

	for _, tc := range []struct{ table, index string }{
		{TableIrMemObjects, uxIrMemObjectsProgObj},
		{TableIrMemOps, uxIrMemOpsProgSiteOrd},
		{TableIrAliasEdges, uxIrAliasEdgesProgEdge},
	} {
		require.True(t, hasNamedIndex(db, tc.table, tc.index),
			"v2 table %s must get its own required key %s", tc.table, tc.index)
	}
	for _, item := range legacy {
		require.True(t, hasNamedIndex(db, item.table, item.index),
			"legacy table %s and index %s must not be touched", item.table, item.index)
	}
}

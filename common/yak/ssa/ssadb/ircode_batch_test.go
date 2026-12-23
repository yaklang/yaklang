package ssadb

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	_ "github.com/yaklang/gorm/dialects/sqlite"
	"github.com/yaklang/yaklang/common/utils"
)

func setupIrCodeTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open("sqlite3", ":memory:")
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&IrCode{}).Error)
	// Mirror production UNIQUE key so upsert overwrite is constrained.
	require.NoError(t, db.Exec(
		`CREATE UNIQUE INDEX IF NOT EXISTS ux_ir_codes_program_code ON ir_codes (program_name, code_id)`,
	).Error)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db
}

func TestSaveIrCodeBatch_RoundTrip(t *testing.T) {
	db := setupIrCodeTestDB(t)
	n := irCodeBatchChunk + 17
	items := make([]*IrCode, 0, n)
	for i := 0; i < n; i++ {
		items = append(items, &IrCode{
			CodeID:      int64(i + 1),
			ProgramName: "prog",
			Name:        "n",
			Opcode:      int64(i % 5),
		})
	}
	require.NoError(t, SaveIrCodeBatch(db, items))

	var count int
	require.NoError(t, db.Model(&IrCode{}).Where("program_name = ?", "prog").Count(&count).Error)
	assert.Equal(t, n, count)
}

func TestSaveIrCodeBatch_UpsertOverwritesExisting(t *testing.T) {
	db := setupIrCodeTestDB(t)
	first := []*IrCode{{CodeID: 7, ProgramName: "prog", Name: "old", Opcode: 1}}
	require.NoError(t, SaveIrCodeBatch(db, first))

	second := []*IrCode{{CodeID: 7, ProgramName: "prog", Name: "new", Opcode: 2}}
	require.NoError(t, SaveIrCodeBatch(db, second))

	var count int
	require.NoError(t, db.Model(&IrCode{}).Where("program_name = ? AND code_id = ?", "prog", 7).Count(&count).Error)
	assert.Equal(t, 1, count)

	var got IrCode
	require.NoError(t, db.Where("program_name = ? AND code_id = ?", "prog", 7).First(&got).Error)
	assert.Equal(t, "new", got.Name)
	assert.Equal(t, int64(2), got.Opcode)
}

func TestUpsertIrCode_UsesBatchPath(t *testing.T) {
	db := setupIrCodeTestDB(t)
	require.NoError(t, UpsertIrCode(db, &IrCode{CodeID: 1, ProgramName: "p", Name: "a"}))
	require.NoError(t, UpsertIrCode(db, &IrCode{CodeID: 1, ProgramName: "p", Name: "b"}))

	var got IrCode
	require.NoError(t, db.Where("program_name = ? AND code_id = ?", "p", 1).First(&got).Error)
	assert.Equal(t, "b", got.Name)
}

func TestSaveIrCodeBatch_UpsertFailurePreservesExisting(t *testing.T) {
	db := setupIrCodeTestDB(t)
	require.NoError(t, SaveIrCodeBatch(db, []*IrCode{{CodeID: 7, ProgramName: "prog", Name: "old"}}))
	// The upsert is INSERT ... ON CONFLICT DO UPDATE, so an existing row is
	// rejected by the UPDATE trigger, not by a BEFORE INSERT trigger.
	require.NoError(t, db.Exec(`CREATE TRIGGER reject_ir_update BEFORE UPDATE ON ir_codes
		WHEN NEW.name = 'reject' BEGIN SELECT RAISE(ABORT, 'rejected IR'); END`).Error)

	err := SaveIrCodeBatch(db, []*IrCode{{CodeID: 7, ProgramName: "prog", Name: "reject"}})
	require.ErrorContains(t, err, "rejected IR")

	var got IrCode
	require.NoError(t, db.Where("program_name = ? AND code_id = ?", "prog", 7).First(&got).Error,
		"a failed replacement must preserve the previously persisted IR")
	require.Equal(t, "old", got.Name)
}

func TestSaveIrCodeBatch_LateFailureRollsBackEveryChunk(t *testing.T) {
	db := setupIrCodeTestDB(t)
	require.NoError(t, SaveIrCodeBatch(db, []*IrCode{{CodeID: 1, ProgramName: "prog", Name: "original"}}))
	var before IrCode
	require.NoError(t, db.Where("program_name = ? AND code_id = ?", "prog", 1).First(&before).Error)
	require.NoError(t, db.Exec(`CREATE TRIGGER reject_late_ir_code BEFORE INSERT ON ir_codes
		WHEN NEW.name = 'reject' BEGIN SELECT RAISE(ABORT, 'rejected late IR code'); END`).Error)

	items := make([]*IrCode, 0, irCodeBatchChunk+2)
	for id := 1; id <= irCodeBatchChunk+1; id++ {
		items = append(items, &IrCode{CodeID: int64(id), ProgramName: "prog", Name: "replacement"})
	}
	items = append(items, &IrCode{CodeID: int64(irCodeBatchChunk + 2), ProgramName: "prog", Name: "reject"})
	require.ErrorContains(t, SaveIrCodeBatch(db, items), "rejected late IR code")

	var after IrCode
	require.NoError(t, db.Where("program_name = ? AND code_id = ?", "prog", 1).First(&after).Error)
	require.Equal(t, before.ID, after.ID)
	require.True(t, before.CreatedAt.Equal(after.CreatedAt))
	require.Equal(t, "original", after.Name)
	var count int
	require.NoError(t, db.Model(&IrCode{}).Where("program_name = ?", "prog").Count(&count).Error)
	require.Equal(t, 1, count, "successful earlier chunks must be rolled back with the rejected final row")
}

func TestSaveIrCodeBatch_CallerOwnsTransaction(t *testing.T) {
	db := setupIrCodeTestDB(t)
	tx := db.Begin()
	require.NoError(t, tx.Error)
	require.NoError(t, SaveIrCodeBatch(tx, []*IrCode{{CodeID: 1, ProgramName: "prog", Name: "rolled back"}}))
	require.NoError(t, tx.Rollback().Error, "the batch must leave a caller-owned transaction open")
	var count int
	require.NoError(t, db.Model(&IrCode{}).Count(&count).Error)
	require.Zero(t, count)

	tx = db.Begin()
	require.NoError(t, tx.Error)
	require.NoError(t, SaveIrCodeBatch(tx, []*IrCode{{CodeID: 1, ProgramName: "prog", Name: "committed first"}}))
	require.NoError(t, SaveIrCodeBatch(tx, []*IrCode{{CodeID: 2, ProgramName: "prog", Name: "committed second"}}))
	require.NoError(t, tx.Commit().Error)
	require.NoError(t, db.Model(&IrCode{}).Count(&count).Error)
	require.Equal(t, 2, count)
}

func TestSaveIrCodeBatch_UpsertRestoresDeletedRowInPlace(t *testing.T) {
	db := setupIrCodeTestDB(t)
	require.NoError(t, SaveIrCodeBatch(db, []*IrCode{
		{CodeID: 7, ProgramName: "prog", Name: "old", IsExternal: true, Users: Int64Slice{1, 2}},
		{CodeID: 7, ProgramName: "other", Name: "untouched"},
	}))
	var before IrCode
	require.NoError(t, db.Where("program_name = ? AND code_id = ?", "prog", 7).First(&before).Error)
	require.NoError(t, db.Delete(&before).Error)

	require.NoError(t, SaveIrCodeBatch(db, []*IrCode{{CodeID: 7, ProgramName: "prog", Name: "new"}}))
	var got IrCode
	require.NoError(t, db.Where("program_name = ? AND code_id = ?", "prog", 7).First(&got).Error)
	require.Equal(t, before.ID, got.ID, "updating an existing IR must not delete and reinsert its row")
	require.Equal(t, "new", got.Name)
	require.False(t, got.IsExternal, "zero-valued fields must overwrite the previous snapshot")
	require.Empty(t, got.Users)
	require.Nil(t, got.DeletedAt)

	var other IrCode
	require.NoError(t, db.Where("program_name = ? AND code_id = ?", "other", 7).First(&other).Error)
	require.Equal(t, "untouched", other.Name)
}

func TestSaveIrCodeBatch_ProductionScopedTransaction(t *testing.T) {
	program := uuid.NewString()
	db := GetDB().Where("program_name = ?", program)
	t.Cleanup(func() { DeleteProgram(GetDB(), program) })
	for _, name := range []string{"before", "after"} {
		require.NoError(t, utils.GormTransaction(db, func(tx *gorm.DB) error {
			return SaveIrCodeBatch(tx, []*IrCode{{CodeID: 1, ProgramName: program, Name: name}})
		}))
	}
	var got IrCode
	require.NoError(t, db.Where("program_name = ? AND code_id = ?", program, 1).First(&got).Error)
	require.Equal(t, "after", got.Name)
}

// The flush used to clear ID/CreatedAt/UpdatedAt/DeletedAt on every struct before
// saving. SaveInBatches keys on (program_name, code_id) and never writes the
// primary key, so a struct that still carries state from an earlier load or save
// lands on the right row and leaves the others alone.
func TestSaveIrCodeBatch_StructStateFromEarlierSaveIsHarmless(t *testing.T) {
	db := setupIrCodeTestDB(t)
	require.NoError(t, SaveIrCodeBatch(db, []*IrCode{
		{CodeID: 1, ProgramName: "prog", Name: "one"},
		{CodeID: 2, ProgramName: "prog", Name: "two"},
	}))
	var one, two IrCode
	require.NoError(t, db.Where("program_name = ? AND code_id = ?", "prog", 1).First(&one).Error)
	require.NoError(t, db.Where("program_name = ? AND code_id = ?", "prog", 2).First(&two).Error)

	// A loaded row for code 1 that was re-pointed at the primary key of code 2.
	reused := one
	reused.ID = two.ID
	reused.Name = "one-renewed"
	require.NoError(t, SaveIrCodeBatch(db, []*IrCode{&reused}))

	var got1, got2 IrCode
	require.NoError(t, db.Where("program_name = ? AND code_id = ?", "prog", 1).First(&got1).Error)
	require.NoError(t, db.Where("program_name = ? AND code_id = ?", "prog", 2).First(&got2).Error)
	require.Equal(t, one.ID, got1.ID, "the row keeps its id whatever id the struct carries")
	require.Equal(t, "one-renewed", got1.Name)
	require.Equal(t, two.ID, got2.ID)
	require.Equal(t, "two", got2.Name, "another row must not be touched")
	require.True(t, got1.CreatedAt.Equal(one.CreatedAt), "created_at is kept")
}

// A flush may be handed a sparse slice; nil entries are skipped on both paths.
func TestSaveIrCodeBatch_NilEntriesSkipped(t *testing.T) {
	db := setupIrCodeTestDB(t)
	require.NoError(t, SaveIrCodeBatch(db, []*IrCode{nil, {CodeID: 1, ProgramName: "p", Name: "a"}, nil, {CodeID: 2, ProgramName: "p", Name: "b"}}))
	var count int
	require.NoError(t, db.Model(&IrCode{}).Count(&count).Error)
	require.Equal(t, 2, count)
	require.NoError(t, SaveIrCodeBatch(db, []*IrCode{nil, nil}))
}

func TestRemovedInstructionRowsAreScopedAndAtomic(t *testing.T) {
	db := setupIrCodeTestDB(t)
	require.NoError(t, db.AutoMigrate(&IrIndex{}, &IrOffset{}, &IrMemObject{}, &IrMemOp{}, &IrAliasEdge{}).Error)
	const n = 910
	var ids []int64
	items := []*IrCode{
		{ProgramName: "other", CodeID: 31, Name: "other"},
		{ProgramName: "build", CodeID: 2000, Name: "kept"},
	}
	for id := int64(1); id <= n; id++ {
		ids = append(ids, id)
		items = append(items, &IrCode{ProgramName: "build", CodeID: id, Name: "temporary"})
	}
	require.NoError(t, SaveIrCodeBatch(db, items))
	require.NoError(t, db.Create(&IrIndex{ProgramName: "build", ValueID: 31}).Error)
	require.NotNil(t, GetIrCodeByIdFast(db, "build", 31))
	require.NoError(t, db.Exec(`CREATE TRIGGER reject_temporary BEFORE DELETE ON ir_codes WHEN OLD.code_id = 905 BEGIN SELECT RAISE(ABORT,'late failure'); END`).Error)
	require.Error(t, RemoveProgramInstructionRows(db, "build", ids))
	require.NotNil(t, GetIrCodeItemById(db, "build", 31))
	var nIndex int
	require.NoError(t, db.Model(&IrIndex{}).Count(&nIndex).Error)
	require.Equal(t, 1, nIndex)
	require.NoError(t, db.Exec("DROP TRIGGER reject_temporary").Error)
	require.NoError(t, RemoveProgramInstructionRows(db, "build", ids))
	require.Nil(t, GetIrCodeByIdFast(db, "build", 31))
	require.Nil(t, GetIrCodeByIdFast(db, "build", 905))
	require.NotNil(t, GetIrCodeItemById(db, "other", 31))
	require.NotNil(t, GetIrCodeItemById(db, "build", 2000))
	require.NoError(t, db.Model(&IrIndex{}).Count(&nIndex).Error)
	require.Zero(t, nIndex)
}

func TestFoldedInstructionAuxiliaryReferences(t *testing.T) {
	db := setupIrCodeTestDB(t)
	require.NoError(t, db.AutoMigrate(&IrIndex{}, &IrOffset{}, &IrMemObject{}, &IrMemOp{}, &IrAliasEdge{}).Error)
	ensureIRIndexesForTest(t, db)
	const program = "folded"
	// ID 1 was published, but ID 2 exists only in the auxiliary writers.
	for _, id := range []int64{1, 3, 4, 5, 6} {
		require.NoError(t, db.Create(&IrCode{ProgramName: program, CodeID: id}).Error)
	}
	variable, owner := int64(7), int64(2)
	for _, id := range []int64{1, 3} {
		require.NoError(t, db.Create(&IrIndex{ProgramName: program, ValueID: id, VariableID: &variable, OwnerValueID: &owner}).Error)
		require.NoError(t, db.Create(&IrOffset{ProgramName: program, ValueID: id, FileHash: "file", StartOffset: 8, EndOffset: 12, VariableName: "a"}).Error)
		require.NoError(t, db.Create(&IrAliasEdge{ProgramName: program, SrcID: id, DstID: 5, EdgeKind: 1}).Error)
		require.NoError(t, db.Create(&IrMemOp{ProgramName: program, SiteID: id, BlockID: id + 3, OpKind: 7, TargetID: 2, AuxValueID: 1}).Error)
	}
	for _, p := range []string{program, "other"} {
		require.NoError(t, db.Create(&IrOffset{ProgramName: p, ValueID: 2, FileHash: "file", StartOffset: 15, EndOffset: 19, VariableName: "b"}).Error)
	}
	require.NoError(t, db.Create(&IrIndex{ProgramName: program, ValueID: 2, VariableID: &variable, ScopeName: "distinct"}).Error)
	require.NoError(t, db.Create(&IrAliasEdge{ProgramName: program, SrcID: 1, DstID: 2, EdgeKind: 2, ConstOffset: 12}).Error)
	require.NoError(t, db.Create(&IrMemObject{ProgramName: program, ObjectID: 6, SizeValueID: 1}).Error)
	require.NoError(t, PreloadOffsetsByValueIDs(db, program, []int64{1, 2, 3, 4}))
	require.NotNil(t, GetIrCodeByIdFast(db, program, 1))
	apply := func() error { return RemapProgramInstructionRows(db, program, map[int64]int64{1: 3, 2: 4}, []int64{1}) }
	require.NoError(t, db.Exec("CREATE TRIGGER reject_rebind BEFORE UPDATE ON "+TableIrAliasEdges+" BEGIN SELECT RAISE(ABORT,'rollback'); END").Error)
	require.Error(t, apply())
	require.NotNil(t, GetIrCodeItemById(db, program, 1))
	var n int
	require.NoError(t, db.Model(&IrOffset{}).Where("program_name=? AND value_id=2", program).Count(&n).Error)
	require.Equal(t, 1, n)
	require.NoError(t, db.Exec("DROP TRIGGER reject_rebind").Error)
	require.NoError(t, apply())
	require.NoError(t, apply())
	require.Nil(t, GetIrCodeByIdFast(db, program, 1))
	old, err := GetOffsetByVariableInDB(db, "b", 2, program)
	require.NoError(t, err)
	require.Empty(t, old)
	moved, err := GetOffsetByVariableInDB(db, "b", 4, program)
	require.NoError(t, err)
	require.Len(t, moved, 1)
	require.EqualValues(t, 15, moved[0].StartOffset)
	require.EqualValues(t, 19, moved[0].EndOffset)
	for _, q := range []string{
		"SELECT 1 FROM " + TableIrOffsets + " WHERE program_name='other' AND value_id=2",
		"SELECT 1 FROM " + TableIrOffsets + " WHERE program_name='folded' AND value_id=3 AND start_offset=8",
		"SELECT 1 FROM ir_indices_v1 WHERE value_id=3 AND owner_value_id=4 AND variable_id=7",
		"SELECT 1 FROM ir_indices_v1 WHERE value_id=4 AND scope_name='distinct'",
		"SELECT 1 FROM " + TableIrAliasEdges + " WHERE src_id=3 AND dst_id=5",
		"SELECT 1 FROM " + TableIrAliasEdges + " WHERE src_id=3 AND dst_id=4 AND const_offset=12",
		"SELECT 1 FROM " + TableIrMemObjects + " WHERE object_id=6 AND size_value_id=3",
		"SELECT 1 FROM " + TableIrMemOps + " WHERE site_id=3 AND target_id=4 AND aux_value_id=3 AND block_id=6 AND arg_ordinal=0",
		"SELECT 1 FROM " + TableIrMemOps + " WHERE site_id=3 AND target_id=4 AND aux_value_id=3 AND block_id=4 AND arg_ordinal=1",
	} {
		require.NoError(t, db.Raw("SELECT COUNT(*) FROM ("+q+")").Row().Scan(&n))
		require.Equal(t, 1, n, q)
	}
	require.ErrorContains(t, RemapProgramInstructionRows(db, program, map[int64]int64{4: 0}, nil), "without replacement")
}

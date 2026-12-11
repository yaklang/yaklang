package ssadb

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	_ "github.com/yaklang/gorm/dialects/sqlite"
)

func setupIndexOffsetTestDB(t *testing.T) *gorm.DB {
	db, err := gorm.Open("sqlite3", ":memory:")
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&IrIndex{}, &IrOffset{}).Error)
	return db
}

// TestSaveIrIndexBatch_RoundTrip verifies the chunked multi-row INSERT writes
// every row (including across the chunk boundary) and that the application
// columns round-trip. Regression guard for the per-row db.Create -> bulk
// multi-row INSERT conversion.
func TestSaveIrIndexBatch_RoundTrip(t *testing.T) {
	db := setupIndexOffsetTestDB(t)
	// irIndexBatchChunk + a few extra to force a second chunk.
	n := irIndexBatchChunk + 37
	items := make([]*IrIndex, 0, n)
	for i := 0; i < n; i++ {
		v := int64(i + 1)
		items = append(items, &IrIndex{
			ProgramName:  "prog",
			ValueID:      v,
			VariableID:   &v,
			ClassID:      nil,
			FieldID:      &v,
			ScopeName:    "scope",
			OwnerValueID: nil,
			VersionID:    v * 2,
		})
	}

	SaveIrIndexBatch(db, items)

	var count int
	require.NoError(t, db.Model(&IrIndex{}).Where("program_name = ?", "prog").Count(&count).Error)
	assert.Equal(t, n, count, "every row must be persisted across chunks")

	// spot-check a row from the second chunk
	var got IrIndex
	require.NoError(t, db.Where("value_id = ?", int64(irIndexBatchChunk+1)).First(&got).Error)
	assert.Equal(t, "prog", got.ProgramName)
	assert.Equal(t, int64(irIndexBatchChunk+1), got.ValueID)
	assert.Equal(t, "scope", got.ScopeName)
	assert.Equal(t, int64(irIndexBatchChunk+1)*2, got.VersionID)
}

// TestSaveIrOffsetBatch_RoundTrip verifies the offset batched INSERT writes
// every row across chunks and round-trips the application columns.
func TestSaveIrOffsetBatch_RoundTrip(t *testing.T) {
	db := setupIndexOffsetTestDB(t)
	n := irOffsetBatchChunk + 13
	items := make([]*IrOffset, 0, n)
	for i := 0; i < n; i++ {
		items = append(items, &IrOffset{
			ProgramName:  "prog",
			FileHash:     "hash",
			StartOffset:  int64(i),
			EndOffset:    int64(i + 1),
			VariableName: "v",
			ValueID:      int64(i + 1),
		})
	}

	require.NoError(t, SaveIrOffsetBatch(db, items))

	var count int
	require.NoError(t, db.Model(&IrOffset{}).Where("program_name = ?", "prog").Count(&count).Error)
	assert.Equal(t, n, count, "every offset row must be persisted across chunks")

	var got IrOffset
	require.NoError(t, db.Where("value_id = ?", int64(irOffsetBatchChunk+1)).First(&got).Error)
	assert.Equal(t, "hash", got.FileHash)
	assert.Equal(t, int64(irOffsetBatchChunk), got.StartOffset)
	assert.Equal(t, "v", got.VariableName)
}

// TestSaveIrOffsetBatch_NilSkipped ensures nil entries are skipped, not stored.
func TestSaveIrOffsetBatch_NilSkipped(t *testing.T) {
	db := setupIndexOffsetTestDB(t)
	require.NoError(t, SaveIrOffsetBatch(db, []*IrOffset{nil, nil, nil}))
	var count int
	require.NoError(t, db.Model(&IrOffset{}).Count(&count).Error)
	assert.Equal(t, 0, count)
}

func TestSQLiteOffsetBatchMixedTimestampsAndIDs(t *testing.T) {
	db := setupIndexOffsetTestDB(t)
	defer db.Close()
	explicit := time.Date(2025, 3, 1, 12, 0, 0, 123456789, time.UTC)
	old := &IrOffset{Model: Model{CreatedAt: explicit}, ProgramName: "p", ValueID: 1}
	require.NoError(t, db.Create(old).Error)
	inserted := &IrOffset{ProgramName: "p", ValueID: 1}
	withTime := &IrOffset{Model: Model{UpdatedAt: explicit}, ProgramName: "p", ValueID: 1}
	require.NoError(t, SaveIrOffsetBatch(db, []*IrOffset{inserted, nil, withTime}))

	rows, err := nativeGetOffsetsByValueIDs(db, "p", []int64{1})
	require.NoError(t, err)
	require.Len(t, rows, 3)
	require.True(t, rows[0].CreatedAt.Equal(explicit))
	require.Equal(t, inserted.ID, rows[1].ID)
	require.Equal(t, withTime.ID, rows[2].ID)
	require.False(t, rows[1].CreatedAt.IsZero())
	require.True(t, rows[1].CreatedAt.Equal(inserted.CreatedAt))
	require.True(t, rows[2].UpdatedAt.Equal(explicit))
	var storage string
	require.NoError(t, db.Raw("SELECT typeof(created_at) FROM "+TableIrOffsets+" WHERE id = ?", inserted.ID).Row().Scan(&storage))
	require.Equal(t, "integer", storage)
}

func TestSQLiteIndexBatchRollsBackEarlierChunks(t *testing.T) {
	db := setupIndexOffsetTestDB(t)
	defer db.Close()
	require.NoError(t, db.Exec("CREATE UNIQUE INDEX unique_value ON ir_indices_v1(value_id)").Error)
	items := make([]*IrIndex, irIndexBatchChunk+1)
	for i := range items {
		items[i] = &IrIndex{ProgramName: "project", ValueID: int64(i)}
	}
	items[irIndexBatchChunk].ValueID = 0
	require.Error(t, SaveIrIndexBatch(db, items))
	var count int
	require.NoError(t, db.Model(&IrIndex{}).Count(&count).Error)
	require.Zero(t, count)
	require.Zero(t, items[0].ID)
	items[irIndexBatchChunk].ValueID = irIndexBatchChunk
	require.NoError(t, SaveIrIndexBatch(db, items))
}

func TestSQLiteAuxiliaryWriteRestoresConnectionCache(t *testing.T) {
	db := setupIndexOffsetTestDB(t)
	defer db.Close()
	db.DB().SetMaxOpenConns(1)
	require.NoError(t, db.Exec("PRAGMA cache_size=-262144").Error)
	// Check the actual writer connection, also on the rejected insert.
	require.NoError(t, db.Exec(`CREATE TRIGGER check_cache BEFORE INSERT ON ir_indices_v1
		WHEN (SELECT cache_size FROM pragma_cache_size) <> -32768
		BEGIN SELECT RAISE(ABORT, 'unexpected cache size'); END`).Error)
	require.NoError(t, db.Exec("CREATE UNIQUE INDEX unique_value ON ir_indices_v1(value_id)").Error)
	require.NoError(t, SaveIrIndexBatch(db, []*IrIndex{{ProgramName: "p", ValueID: 1}}))
	require.Equal(t, -262144, sqlitePragmaInt(t, db, "cache_size"))
	require.ErrorContains(t, SaveIrIndexBatch(db, []*IrIndex{{ProgramName: "p", ValueID: 1}}), "UNIQUE")
	require.Equal(t, -262144, sqlitePragmaInt(t, db, "cache_size"))
}

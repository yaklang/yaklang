package ssadb

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// The read path asks for offsets once per value id, and most values never got
// a binding. A read-mode preload must remember the empty snapshot so a scan
// does not re-issue the same lookup for every instruction. A write batch bumps
// the generation, which retires the snapshot and makes the new row visible.
func TestOffsetReadPreloadCachesEmptySnapshot(t *testing.T) {
	db := setupA2LoaderDB(t)
	require.NoError(t, db.AutoMigrate(&IrOffset{}).Error)
	prog := t.Name()
	invalidateOffsetCache(prog)
	t.Cleanup(func() { forgetOffsetCacheProgram(prog) })

	before := NativeOffsetQueries()
	require.NoError(t, PreloadOffsetsByValueIDsForRead(db, prog, []int64{7}))
	require.Equal(t, before+1, NativeOffsetQueries(), "one batch query should load the value")

	require.NoError(t, PreloadOffsetsByValueIDsForRead(db, prog, []int64{7}))
	require.Equal(t, before+1, NativeOffsetQueries(), "an empty snapshot must prevent another read-mode preload query")

	require.NoError(t, SaveIrOffsetBatch(db, []*IrOffset{{
		ProgramName: prog, ValueID: 7, VariableName: "x", FileHash: "a", EndOffset: 20,
	}}))
	require.NoError(t, PreloadOffsetsByValueIDsForRead(db, prog, []int64{7}))
	require.Equal(t, before+2, NativeOffsetQueries())
	got := GetOffsetByVariable("x", 7, prog)
	require.Len(t, got, 1)
	require.Equal(t, int64(20), got[0].EndOffset, "a write batch must retire the empty snapshot")
}

// A repeated read-mode preload must not re-read values that already have a
// snapshot in the current generation, whether the snapshot was positive or
// negative.
func TestOffsetReadPreloadSkipsCachedValues(t *testing.T) {
	db := setupA2LoaderDB(t)
	require.NoError(t, db.AutoMigrate(&IrOffset{}).Error)
	prog := t.Name()
	invalidateOffsetCache(prog)
	t.Cleanup(func() { forgetOffsetCacheProgram(prog) })
	require.NoError(t, db.Create(&IrOffset{ProgramName: prog, ValueID: 7, VariableName: "x", FileHash: "a", EndOffset: 20}).Error)

	before := NativeOffsetQueries()
	require.NoError(t, PreloadOffsetsByValueIDsForRead(db, prog, []int64{7, 8}))
	require.Equal(t, before+1, NativeOffsetQueries())

	require.NoError(t, PreloadOffsetsByValueIDsForRead(db, prog, []int64{7, 8}))
	require.Equal(t, before+1, NativeOffsetQueries(), "cached values must not be read again")

	require.Len(t, GetOffsetByVariable("x", 7, prog), 1)
	require.Empty(t, GetOffsetByVariable("x", 8, prog))
}

// The default preload is used by callers that must see a later insert without
// a generation bump, so it keeps querying and never records a negative entry.
// This is the complement of TestOffsetPreloadDoesNotCacheEmptyOrShareRows.
func TestOffsetDefaultPreloadKeepsQueryingEmptyValues(t *testing.T) {
	db := setupA2LoaderDB(t)
	require.NoError(t, db.AutoMigrate(&IrOffset{}).Error)
	prog := t.Name()
	invalidateOffsetCache(prog)
	t.Cleanup(func() { forgetOffsetCacheProgram(prog) })

	before := NativeOffsetQueries()
	require.NoError(t, PreloadOffsetsByValueIDs(db, prog, []int64{7}))
	require.Equal(t, before+1, NativeOffsetQueries())
	require.NoError(t, PreloadOffsetsByValueIDs(db, prog, []int64{7}))
	require.Equal(t, before+2, NativeOffsetQueries(), "the default preload must not negative-cache")
}

// yieldIrCodesFromDB preloads the object-relation instructions of a batch, so the
// per-instruction relation preloads issued while converting that batch become
// cache hits instead of one 2-5 id query each.
func TestPreloadReadDependenciesCachesRelationInstructions(t *testing.T) {
	db := setupA2LoaderDB(t)
	require.NoError(t, db.AutoMigrate(&IrOffset{}).Error)
	prog := t.Name()
	deleteCache(prog)
	t.Cleanup(func() { deleteCache(prog) })

	roots := make([]*IrCode, 0, 40)
	ids := make([]int64, 0, 40)
	relations := make([]*IrCode, 0, 80)
	for i := int64(1); i <= 40; i++ {
		root := &IrCode{CodeID: i, ProgramName: prog, Opcode: 1}
		root.ObjectMembers = Int64Map{{i + 100, i + 200}, {i + 100, 0}, {-1, i + 200}}
		roots = append(roots, root)
		ids = append(ids, i)
		relations = append(relations,
			&IrCode{CodeID: i + 100, ProgramName: prog, Opcode: 2},
			&IrCode{CodeID: i + 200, ProgramName: prog, Opcode: 3},
		)
	}
	require.NoError(t, db.CreateInBatches(append(roots, relations...), 100).Error)

	cache := GetIrCodeCacheForDB(db, prog)
	for _, ir := range roots {
		cache.Set(ir.CodeID, ir)
	}

	beforePreload := NativeIrCodeBatchReads()
	count := 0
	for range yieldIrCodesFromDB(db, context.Background(), prog, ids) {
		count++
	}
	require.Equal(t, len(roots), count)
	require.Greater(t, NativeIrCodeBatchReads(), beforePreload, "the batch preload must load the relations")

	// Every per-instruction relation preload is now a cache hit.
	beforePerInstruction := NativeIrCodeBatchReads()
	for _, ir := range roots {
		ir.ObjectMembers.ForEach(func(key, member int64) {
			PreloadIrCodesByIdsFast(db, prog, []int64{key, member})
		})
	}
	require.Equal(t, beforePerInstruction, NativeIrCodeBatchReads(),
		"relations preloaded by the batch must not be queried per instruction")
}

func TestReadOffsetPreloadRetiresMisses(t *testing.T) {
	db := setupA2LoaderDB(t)
	require.NoError(t, db.AutoMigrate(&IrOffset{}).Error)
	program := t.Name()
	t.Cleanup(func() { forgetOffsetCacheProgram(program) })
	before := NativeOffsetQueries()
	ids := []int64{7, 7, 8, -1}
	require.NoError(t, PreloadOffsetsByValueIDsForRead(db, program, ids))
	require.NoError(t, PreloadOffsetsByValueIDsForRead(db, program, ids))
	require.Equal(t, before+1, NativeOffsetQueries())
	// A write-mode scalar lookup still observes single-row writes.
	SaveIrOffset(db, &IrOffset{ProgramName: program, ValueID: 8, VariableName: "single"})
	require.Len(t, GetOffsetByVariable("single", 8, program), 1)
	require.NoError(t, SaveIrOffsetBatch(db, []*IrOffset{{ProgramName: program, ValueID: 7, VariableName: "new"}}))
	before = NativeOffsetQueries()
	require.NoError(t, PreloadOffsetsByValueIDsForRead(db, program, ids))
	require.Len(t, GetOffsetByVariable("new", 7, program), 1)
	require.Len(t, GetOffsetByVariable("single", 8, program), 1)
	require.Equal(t, before+1, NativeOffsetQueries())

	forgetOffsetCacheProgram(program)
	require.NoError(t, db.Unscoped().Where("program_name = ?", program).Delete(&IrOffset{}).Error)
	require.NoError(t, PreloadOffsetsByValueIDsForRead(db, program, ids))
	require.Empty(t, GetOffsetByVariable("new", 7, program))
}

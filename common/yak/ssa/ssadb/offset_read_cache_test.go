package ssadb

import (
	"testing"

	"github.com/stretchr/testify/require"
)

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

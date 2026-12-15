package ssadb

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestYieldIrCodesFromDBPagesAllRows pins completeness across the paged read.
// yieldIrCodesFromDB used to load the entire match set in one batch and queue
// it through an unbounded channel, so a slow consumer kept every matched row
// alive; it now reads one page at a time. A paging regression must not drop or
// duplicate a row at a page boundary.
func TestYieldIrCodesFromDBPagesAllRows(t *testing.T) {
	db := setupA3ConstDB(t)
	prog := "yield-pages"
	const total = 9
	rows := make([]*IrCode, 0, total)
	for i := 1; i <= total; i++ {
		rows = append(rows, &IrCode{CodeID: int64(i), ProgramName: prog, OpcodeName: "call"})
	}
	require.NoError(t, InsertIrCodes(db, rows, 0))

	oldPageSize := irCodeYieldPageSize
	irCodeYieldPageSize = 2
	t.Cleanup(func() { irCodeYieldPageSize = oldPageSize })

	ids := []int64{9, 3, 1, 7, 5, 2, 8, 4, 6}
	var got []int64
	for ir := range yieldIrCodesFromDB(db, context.Background(), prog, ids) {
		require.NotNil(t, ir)
		got = append(got, ir.CodeID)
	}
	require.ElementsMatch(t, ids, got)
	require.Len(t, got, len(ids), "a page boundary must not duplicate a row")
}

package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

var offsetKeyComparisonSink bool

func TestOffsetDedupKeyDoesNotAllocateStrings(t *testing.T) {
	f1, f2 := nameHashPair("source-content-hash")
	v1, v2 := nameHashPair("target")
	key := offsetDedupKey(123456, 12345, 54321, f1, f2, v1, v2)
	n := testing.AllocsPerRun(100, func() {
		offsetKeyComparisonSink = key == offsetDedupKey(123456, 12345, 54321, f1, f2, v1, v2)
	})
	require.Zero(t, n, "checking a saved offset should not allocate ID strings or a joined key")
	require.NotEqual(t, key, offsetDedupKey(123457, 12345, 54321, f1, f2, v1, v2))
	require.NotEqual(t, key, offsetDedupKey(123456, 12346, 54321, f1, f2, v1, v2))
	require.NotEqual(t, key, offsetDedupKey(123456, 12345, 54322, f1, f2, v1, v2))
	otherF1, otherF2 := nameHashPair("other-source")
	require.NotEqual(t, key, offsetDedupKey(123456, 12345, 54321, otherF1, otherF2, v1, v2))
	otherV1, otherV2 := nameHashPair("other-variable")
	require.NotEqual(t, key, offsetDedupKey(123456, 12345, 54321, f1, f2, otherV1, otherV2))
}

func TestOffsetDedupPreservesVariableAliases(t *testing.T) {
	p := newResidentDeltaProgram(t)
	defer closeUnsavedFlushFixture(t, p)()
	r := memedit.NewRangeFromOffsets(memedit.NewMemEditor("alias"), 0, 5)
	for i := 0; i < 3; i++ {
		for _, name := range []string{"left", "right"} {
			row := ssadb.CreateOffset(r, p.Name)
			row.ValueID, row.VariableName = 10, name
			p.Cache.indexes.saveOffsetDedup(row)
		}
	}
	err := p.Cache.indexes.Flush()
	require.NoError(t, err)
	var rows []ssadb.IrOffset
	require.NoError(t, ssadb.GetDB().Where("program_name = ? AND value_id = ?", p.Name, 10).Find(&rows).Error)
	require.Equal(t, 2, len(rows), "the same value and position may be referenced by different variable names")
}

// The offset dedup set is cleared at every compile-batch barrier so it cannot
// grow with the program. That lets a cross-batch repeat reach the UNIQUE index,
// and the SQLite insert path must skip it instead of failing the batch or
// writing a second row.
func TestOffsetDedupResetKeepsRowsUnique(t *testing.T) {
	p := newResidentDeltaProgram(t)
	defer closeUnsavedFlushFixture(t, p)()
	r := memedit.NewRangeFromOffsets(memedit.NewMemEditor("reset"), 0, 5)

	row := ssadb.CreateOffset(r, p.Name)
	row.ValueID, row.VariableName = 4242, "target"
	p.Cache.indexes.saveOffsetDedup(row)

	before := p.Cache.indexes.offsetSaved.Count()
	p.ResetOffsetDedupSet()
	after := p.Cache.indexes.offsetSaved.Count()
	require.Greater(t, before, 0, "the first save must populate the dedup set")
	require.Zero(t, after, "the barrier must drop the batch's dedup entries")

	repeat := ssadb.CreateOffset(r, p.Name)
	repeat.ValueID, repeat.VariableName = row.ValueID, row.VariableName
	p.Cache.indexes.saveOffsetDedup(repeat)
	require.NoError(t, p.Cache.indexes.Flush())

	var rows []ssadb.IrOffset
	require.NoError(t, ssadb.GetDB().Where("program_name = ? AND value_id = ?", p.Name, row.ValueID).Find(&rows).Error)
	require.Equal(t, 1, len(rows), "a repeat after the reset must be skipped by the UNIQUE index, not stored twice")
}

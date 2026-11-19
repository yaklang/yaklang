package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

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
	require.NoError(t, ssadb.GetDB().Where("program_id = ? AND value_id = ?",
		ssadb.ResolveProgramID(ssadb.GetDB(), p.Name), 10).Find(&rows).Error)
	require.Equal(t, 2, len(rows), "the same value and position may be referenced by different variable names")
}

package reify_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// TestCheckBoundariesReportsOverlapsAndGaps proves the evidence a reader needs
// before trusting a function list. A heuristic boundary can swallow the start
// of the next function; reporting the covering boundary lets a caller see that
// the range is derived, not measured.
func TestCheckBoundariesReportsOverlapsAndGaps(t *testing.T) {
	boundaries := []core.FunctionBoundary{
		{Address: 0x1000, Size: 0x100, Name: "outer", Source: core.BoundaryEHFrame},
		{Address: 0x1040, Size: 0x20, Name: "inner", Source: core.BoundaryCall},
		{Address: 0x1100, Size: 0, Name: "unsized", Source: core.BoundaryScan},
		{Address: 0x1100, Size: 0x10, Name: "duplicate", Source: core.BoundarySymbol},
	}
	issues := reify.CheckBoundaries(boundaries)
	require.Len(t, issues, 3, "%+v", issues)
	require.Equal(t, reify.BoundaryIssueOverlap, issues[0].Kind)
	require.Equal(t, uint64(0x1040), issues[0].Address)
	require.Equal(t, "inner", issues[0].Name)
	require.Equal(t, uint64(0x1000), issues[0].ConflictsWith)
	require.Equal(t, reify.BoundaryIssueZeroSize, issues[1].Kind)
	require.Equal(t, uint64(0x1100), issues[1].Address)
	require.Equal(t, "unsized", issues[1].Name)
	require.Equal(t, reify.BoundaryIssueDuplicate, issues[2].Kind)
	require.Equal(t, uint64(0x1100), issues[2].Address)
	require.Equal(t, "duplicate", issues[2].Name)
	require.Equal(t, uint64(0x1100), issues[2].ConflictsWith)

	clean := reify.CheckBoundaries([]core.FunctionBoundary{
		{Address: 0x1000, Size: 0x10, Name: "a", Source: core.BoundarySymbol},
		{Address: 0x1010, Size: 0x10, Name: "b", Source: core.BoundarySymbol},
	})
	require.Empty(t, clean, "adjacent sized boundaries are clean")
}

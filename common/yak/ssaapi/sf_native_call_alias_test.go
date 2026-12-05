package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestPlacesAliasUsesByteIntervals(t *testing.T) {
	siblingA := ssa.ResolvedPlace{ObjectID: 1, Start: 0, End: 4, Exact: true}
	siblingB := ssa.ResolvedPlace{ObjectID: 1, Start: 4, End: 8, Exact: true}
	require.False(t, placesAlias([]ssa.ResolvedPlace{siblingA}, []ssa.ResolvedPlace{siblingB}),
		"struct siblings must not alias")

	unionA := ssa.ResolvedPlace{ObjectID: 1, Start: 0, End: 4, Exact: true}
	unionB := ssa.ResolvedPlace{ObjectID: 1, Start: 0, End: 4, Exact: true}
	require.True(t, placesAlias([]ssa.ResolvedPlace{unionA}, []ssa.ResolvedPlace{unionB}),
		"union members at the same bytes must alias")

	partial := ssa.ResolvedPlace{ObjectID: 1, Start: 2, End: 6, Exact: true}
	require.True(t, placesAlias([]ssa.ResolvedPlace{siblingA}, []ssa.ResolvedPlace{partial}),
		"overlapping byte ranges must alias")

	inexact := ssa.ResolvedPlace{ObjectID: 1, Start: 4, End: 8, Exact: false}
	require.True(t, placesAlias([]ssa.ResolvedPlace{siblingA}, []ssa.ResolvedPlace{inexact}),
		"an unknown interval must stay conservative")

	otherObject := ssa.ResolvedPlace{ObjectID: 2, Start: 0, End: 4, Exact: true}
	require.False(t, placesAlias([]ssa.ResolvedPlace{siblingA}, []ssa.ResolvedPlace{otherObject}),
		"different objects must not alias")
}

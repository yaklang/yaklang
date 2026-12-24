package asm2lowir

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func budgetBoundaries(count int, size uint64) []core.FunctionBoundary {
	result := make([]core.FunctionBoundary, 0, count)
	for index := 0; index < count; index++ {
		result = append(result, core.FunctionBoundary{Address: uint64(index) * 0x1000, Size: size})
	}
	return result
}

func TestTruncateBoundariesSamplesAcrossTheImage(t *testing.T) {
	boundaries := budgetBoundaries(100, 64)
	kept, truncated := truncateBoundaries(boundaries, 10, 0)
	require.Len(t, kept, 10)
	require.Equal(t, 90, truncated)
	// The sample must not stop at the startup prefix.
	require.Equal(t, uint64(0), kept[0].Address)
	require.Greater(t, kept[len(kept)-1].Address, boundaries[50].Address)
}

func TestTruncateBoundariesSkipsStubsWithoutClaimingPartial(t *testing.T) {
	boundaries := budgetBoundaries(10, 8)
	boundaries = append(boundaries, budgetBoundaries(5, 64)...)
	kept, truncated := truncateBoundaries(boundaries, 5, 0)
	require.Len(t, kept, 5)
	require.Zero(t, truncated, "a size filter alone does not drop real functions")
}

func TestTruncateBoundariesScalesToTheByteBudget(t *testing.T) {
	boundaries := budgetBoundaries(100, 1000)
	kept, truncated := truncateBoundaries(boundaries, 100, 5000)
	require.LessOrEqual(t, len(kept), 5)
	require.Greater(t, truncated, 0)
	var total uint64
	for _, boundary := range kept {
		total += boundary.Size
	}
	require.LessOrEqual(t, total, uint64(5000))
}

func TestTruncateBoundariesUnlimitedKeepsAll(t *testing.T) {
	boundaries := budgetBoundaries(3, 1)
	kept, truncated := truncateBoundaries(boundaries, 0, 0)
	require.Equal(t, boundaries, kept)
	require.Zero(t, truncated)
}

func TestTruncateBoundariesKeepsPrimaryBeforeScanSample(t *testing.T) {
	boundaries := make([]core.FunctionBoundary, 0, 40)
	for i := 0; i < 10; i++ {
		boundaries = append(boundaries, core.FunctionBoundary{Address: uint64(0x1000 + i*0x80), Size: 0x40, Source: core.BoundaryFunctionStart})
	}
	// Interleave scan boundaries at the start so uniform sampling would drop
	// metadata functions if they were merged.
	for i := 0; i < 30; i++ {
		boundaries = append(boundaries, core.FunctionBoundary{Address: uint64(0x3000 + i*0x40), Size: 0x20, Source: core.BoundaryScan})
	}
	kept, truncated := truncateBoundaries(boundaries, 15, 0)
	require.Len(t, kept, 15)
	require.Equal(t, 25, truncated)
	primaryKept := 0
	for _, b := range kept {
		if b.Source == core.BoundaryFunctionStart {
			primaryKept++
		}
	}
	require.Equal(t, 10, primaryKept)
}

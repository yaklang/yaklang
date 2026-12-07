package ssaapi

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestConstForReachabilityTruthyHandlesLargeUnsigned(t *testing.T) {
	truthy, ok := constForReachabilityTruthy(ssa.NewConst(uint64(math.MaxUint64)))
	require.True(t, ok)
	require.True(t, truthy)

	truthy, ok = constForReachabilityTruthy(ssa.NewConst(uint64(0)))
	require.True(t, ok)
	require.False(t, truthy)

	_, ok = constForReachabilityTruthy(ssa.NewConst(float64(0.5)))
	require.False(t, ok)
}

func TestSameConstInstForReachHandlesLargeUnsigned(t *testing.T) {
	maxU64 := ssa.NewConst(uint64(math.MaxUint64))
	nativeMax := ssa.NewConst(^uint(0))

	require.True(t, sameConstInstForReach(maxU64, ssa.NewConst(uint64(math.MaxUint64))))
	require.Equal(t, uint64(^uint(0)) == math.MaxUint64, sameConstInstForReach(maxU64, nativeMax))
	require.False(t, sameConstInstForReach(maxU64, ssa.NewConst(int64(-1))))
}

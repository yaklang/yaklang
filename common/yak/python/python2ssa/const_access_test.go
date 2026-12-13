package python2ssa

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestDynamicTypeHelpersHandleMissingEmissions(t *testing.T) {
	b := &singleFileBuilder{}
	var call *ssa.Call
	var instance *ssa.Make
	require.True(t, b.ensureDynamicValueType(call) == nil)
	require.True(t, b.ensureDynamicObjectType(instance) == nil)
	value := ssa.NewConst("text")
	require.Same(t, value, b.ensureDynamicValueType(value))
	require.Same(t, value, b.ensureDynamicObjectType(value))
}

func TestStaticConstHelpersHandleLargeUnsigned(t *testing.T) {
	maxU64 := ssa.NewConst(uint64(math.MaxUint64))

	truthy, ok := staticConstTruthiness(maxU64)
	require.True(t, ok)
	require.True(t, truthy)

	truthy, ok = staticConstTruthiness(ssa.NewConst(0))
	require.True(t, ok)
	require.False(t, truthy)

	_, ok = staticConstTruthiness(ssa.NewConst(float64(0.5)))
	require.False(t, ok)

	require.Equal(t, "n:18446744073709551615", staticValueSortKey(maxU64))
}

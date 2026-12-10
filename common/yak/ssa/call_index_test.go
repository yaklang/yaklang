package ssa

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVariadicArgumentIndexChecksOffsetBeforeAdding(t *testing.T) {
	for _, value := range []any{uint64(1), "1", " 1 "} {
		index, ok := variadicArgumentIndex(NewConst(value), 2, 4)
		require.True(t, ok, "expected valid index for %T(%v)", value, value)
		require.Equal(t, 3, index)
	}

	for _, value := range []any{
		-1,
		2,
		uint64(math.MaxInt64),
		uint64(math.MaxUint64),
		float64(1.0),
		"-1",
		"2",
		"9223372036854775807",
		"18446744073709551615",
		"abc",
	} {
		_, ok := variadicArgumentIndex(NewConst(value), 2, 4)
		require.False(t, ok, "unexpected index for %T(%v)", value, value)
	}

	_, ok := variadicArgumentIndex(NewConst(0), -1, 4)
	require.False(t, ok)
	_, ok = variadicArgumentIndex(NewConst(0), 4, 4)
	require.False(t, ok)
}

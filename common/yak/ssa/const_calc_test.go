package ssa

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCalcConstBinaryComparesByValue(t *testing.T) {
	left := NewConst(6)
	right := NewConst(int64(6))

	eq := CalcConstBinary(left, right, OpEq)
	require.NotNil(t, eq)
	require.True(t, eq.Boolean())

	ne := CalcConstBinary(left, right, OpNotEq)
	require.NotNil(t, ne)
	require.False(t, ne.Boolean())

	different := CalcConstBinary(NewConst(6), NewConst(int64(7)), OpNotEq)
	require.NotNil(t, different)
	require.True(t, different.Boolean())

	sameText := CalcConstBinary(NewConst("a"), NewConst("a"), OpEq)
	require.NotNil(t, sameText)
	require.True(t, sameText.Boolean())
	differentText := CalcConstBinary(NewConst("a"), NewConst("b"), OpNotEq)
	require.NotNil(t, differentText)
	require.True(t, differentText.Boolean())
}

func TestCalcConstBinaryDoesNotWrapUnsignedOperands(t *testing.T) {
	for _, operand := range []any{uint64(math.MaxUint64), ^uint(0)} {
		if value, ok := operand.(uint); ok && uint64(value) <= math.MaxInt64 {
			continue
		}
		if result := CalcConstBinary(NewConst(operand), NewConst(int64(0)), OpGt); result != nil && result.GetRawValue() != true {
			t.Errorf("comparison with %T(%v) folded to %v, want true", operand, operand, result.GetRawValue())
		}
	}

	result := CalcConstBinary(NewConst(uint64(math.MaxInt64)), NewConst(int64(0)), OpGt)
	if result == nil || result.GetRawValue() != true {
		t.Fatalf("comparison within the signed range should still fold to true, got %v", result)
	}
}

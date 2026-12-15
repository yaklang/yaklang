package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDistinctMemberEffects(t *testing.T) {
	makeEffect := func(kind ParameterMemberCallKind, index int, key, def int64) *FunctionSideEffect {
		return &FunctionSideEffect{Kind: NormalSideEffect, Name: "part", Modify: def,
			parameterMemberInner: &parameterMemberInner{MemberCallKind: kind, MemberCallObjectIndex: index, MemberCallKey: key}}
	}
	for _, kind := range []ParameterMemberCallKind{ParameterMemberCall, MoreParameterMember} {
		a := makeEffect(kind, 1, 2, 3)
		duplicate := makeEffect(kind, 1, 2, 3)
		arg := makeEffect(kind, 2, 2, 3)
		field := makeEffect(kind, 1, 4, 3)
		val := makeEffect(kind, 1, 2, 5)
		captured := makeEffect(FreeValueMemberCall, 1, 2, 3)
		ptr := makeEffect(kind, 1, 2, 3)
		ptr.Kind = PointerSideEffect
		effects := []*FunctionSideEffect{a, duplicate, duplicate, arg, field, val, captured, captured, ptr, ptr}
		got := distinctMemberEffects(effects)
		require.Equal(t, []*FunctionSideEffect{a, arg, field, val, captured, captured, ptr, ptr}, got)
		require.Same(t, a, got[0])
		require.Same(t, duplicate, effects[1])
	}
}

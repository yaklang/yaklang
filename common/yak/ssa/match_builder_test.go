package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMatchCaseEvaluationOrder(t *testing.T) {
	for _, dynamic := range []bool{false, true} {
		_, b := newTestBuilder(t)
		var visits []string
		on := func(where string) func() Value {
			return func() Value {
				visits = append(visits, where)
				if where == "condition" && dynamic {
					return b.EmitUndefined("predicate")
				}
				return b.EmitConstInst(true)
			}
		}
		miss := b.NewPatternCase(b.EmitConstInst(0), func() (Value, []string) {
			visits = append(visits, "miss")
			return b.EmitConstInst(false), []string{"local"}
		}, on("missed guard"), on("missed body"))
		b.BuildMatchValue([]MatchCase{
			miss,
			{Condition: on("condition"), Body: on("body")},
			{Body: on("default")},
			{Condition: on("unreachable"), Body: on("unreachable")},
		}, on("otherwise"))
		expected := []string{"miss", "condition", "body"}
		if dynamic {
			expected = append(expected, "default")
		}
		require.Equal(t, expected, visits)
	}
}

func TestBindingCasePreservesProjections(t *testing.T) {
	for _, pass := range []bool{true, false} {
		_, b := newTestBuilder(t)
		outer, first, second := b.EmitConstInst(7), b.EmitConstInst(11), b.EmitConstInst(13)
		b.AssignVariable(b.CreateLocalVariable("x"), outer)
		count := 0
		branch := b.NewBindingCase(func() (Value, []PatternBinding) {
			count++
			return b.EmitConstInst(true), []PatternBinding{{"x", first}, {"y", second}}
		}, func() Value {
			require.True(t, SameValue(b.ReadValue("x"), first))
			require.True(t, SameValue(b.ReadValue("y"), second))
			return b.EmitConstInst(pass)
		}, func() Value { return b.ReadValue("y") })
		got := b.BuildMatchValue([]MatchCase{branch}, func() Value { return b.ReadValue("x") })
		require.Equal(t, 1, count)
		want := outer
		if pass {
			want = second
		}
		require.True(t, SameValue(got, want))
		require.True(t, SameValue(b.ReadValue("x"), outer))
	}
}

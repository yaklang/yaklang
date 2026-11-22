package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVariableTableOrderAndLookup(t *testing.T) {
	table := newVariableTable()
	require.Equal(t, 0, table.Len())

	a := &Variable{}
	b := &Variable{}
	c := &Variable{}

	table.Set("a", a)
	table.Set("b", b)
	require.Equal(t, []string{"a", "b"}, table.Keys())

	// Re-setting a known name keeps its position.
	table.Set("a", c)
	require.Equal(t, []string{"a", "b"}, table.Keys())
	got, ok := table.Get("a")
	require.True(t, ok)
	require.Same(t, c, got)

	// Last follows insertion order, not name order.
	_, last, ok := table.Last()
	require.True(t, ok)
	require.Same(t, b, last)

	table.BringKeyToLastOne("a")
	require.Equal(t, []string{"b", "a"}, table.Keys())
	_, last, ok = table.Last()
	require.True(t, ok)
	require.Same(t, c, last)

	// Moving an unknown name is a no-op, like the ordered map it replaced.
	table.BringKeyToLastOne("missing")
	require.Equal(t, []string{"b", "a"}, table.Keys())

	// GetMap is a copy: mutating it must not touch the table.
	snapshot := table.GetMap()
	require.Len(t, snapshot, 2)
	delete(snapshot, "b")
	require.Equal(t, 2, table.Len())

	var visited []string
	table.ForEach(func(name string, v *Variable) bool {
		visited = append(visited, name)
		return true
	})
	require.Equal(t, []string{"b", "a"}, visited)
}

func TestVariableTableNilAndEmpty(t *testing.T) {
	var table *variableTable
	require.Equal(t, 0, table.Len())
	_, ok := table.Get("x")
	require.False(t, ok)
	_, _, ok = table.Last()
	require.False(t, ok)
	require.Empty(t, table.Keys())
	require.Empty(t, table.GetMap())
	table.ForEach(func(string, *Variable) bool { return true })
	table.Set("x", &Variable{})
	table.BringKeyToLastOne("x")
}
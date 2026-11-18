package utils

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStackSliceSemanticsMatchNodeChain(t *testing.T) {
	stack := NewStack[int]()
	require.True(t, stack.IsEmpty())
	require.Equal(t, 0, stack.Len())
	require.Equal(t, 0, stack.Peek())
	require.Equal(t, 0, stack.Pop())

	stack.Push(1)
	stack.Push(2)
	stack.Push(3)
	require.Equal(t, 3, stack.Len())
	require.Equal(t, 3, stack.Peek())
	require.Equal(t, []int{3, 2, 1}, stack.Values())
	require.Equal(t, 3, stack.PeekN(0))
	require.Equal(t, 2, stack.PeekN(1))
	require.Equal(t, 1, stack.PeekN(2))
	require.Equal(t, 0, stack.PeekN(3))
	require.Equal(t, 0, stack.PeekN(-1))

	require.Equal(t, 3, stack.Pop())
	require.True(t, stack.HaveLastStackValue())
	require.Equal(t, 3, stack.LastStackValue())
	require.Equal(t, []int{2, 1}, stack.PopN(2))
	require.True(t, stack.IsEmpty())
	// LastStackValue keeps the most recently popped element, as the node-chain
	// implementation did.
	require.Equal(t, 1, stack.LastStackValue())
	require.Equal(t, []int{0}, stack.PopN(1))
	require.Equal(t, []int{0, 0}, stack.PopN(2))

	var visited []int
	stack.Push(7)
	stack.Push(8)
	stack.ForeachStack(func(value int) bool {
		visited = append(visited, value)
		return true
	})
	require.Equal(t, []int{8, 7}, visited)

	stack.Free()
	require.True(t, stack.IsEmpty())
}

// A shadow restore must return every element that was present when the shadow
// was created, including elements popped below the mark.
func TestStackShadowRestoreResurrectsPoppedItems(t *testing.T) {
	stack := NewStack[string]()
	stack.Push("a")
	stack.Push("b")
	restore := stack.CreateShadowStack()

	stack.Push("c")
	require.Equal(t, "c", stack.Pop())
	require.Equal(t, "b", stack.Pop())
	require.Equal(t, 1, stack.Len())

	restore()
	require.Equal(t, 2, stack.Len())
	require.Equal(t, []string{"b", "a"}, stack.Values())
	require.Equal(t, "b", stack.Pop())
	require.Equal(t, "a", stack.Pop())
}

func TestStackValuesHonoursRequestedSize(t *testing.T) {
	stack := NewStack[int]()
	for i := 1; i <= 4; i++ {
		stack.Push(i)
	}
	require.Equal(t, []int{4, 3}, stack.Values(2))
	require.Equal(t, []int{4, 3, 2, 1, 0, 0, 0, 0, 0, 0}, stack.Values(10))
	require.Empty(t, stack.Values(0))
}

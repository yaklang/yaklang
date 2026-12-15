package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReplaceValuePreservesLastAlias(t *testing.T) {
	for _, names := range [][]string{{"item", "alias", "current"}, {"current", "item", "alias"}, {"alias", "current", "item"}} {
		_, builder := newTestBuilder(t)
		old, next := builder.EmitUndefined("before"), builder.EmitUndefined("after")
		for _, name := range names {
			builder.AssignVariable(builder.CreateLocalVariable(name), old)
		}
		last := old.GetLastVariable()
		require.Equal(t, names[len(names)-1], last.GetName())
		ReplaceAllValue(old, next)
		require.Same(t, last, next.GetLastVariable())
		for _, name := range names {
			require.Same(t, next, builder.ReadValue(name))
		}
	}
}

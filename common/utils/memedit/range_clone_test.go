package memedit

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// CloneOffsets exists so publishing one range to many IR nodes does not copy
// the source text into each of them. Clone keeps the old contract.
func TestCloneOffsetsLeavesTextLazy(t *testing.T) {
	editor := NewMemEditor("alpha\nbeta\n")
	r := editor.GetRangeByPosition(NewPosition(1, 1), NewPosition(1, 6))

	clone := r.CloneOffsets()
	require.NotNil(t, clone)
	require.Zero(t, clone.text, "CloneOffsets must not read the editor")
	require.Same(t, editor, clone.editor)

	owned := r.Clone()
	require.Equal(t, "alpha", owned.text, "Clone still materializes the text")
	require.NotSame(t, clone.start, owned.start, "clones own their positions")
}

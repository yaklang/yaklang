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

func TestRangeOffsetsOwnMutableEndpoints(t *testing.T) {
	for _, text := range []string{"", "abc", "x\r\ny\n", "a\u4e2db"} {
		editor := NewMemEditor(text)
		n := editor.CodeLength()
		for _, pair := range [][2]int{{0, 0}, {0, n}, {n, 0}, {1, 2}, {-1, n + 1}} {
			r := NewRangeFromOffsets(editor, pair[0], pair[1])
			start, end := ClampOffsetPair(editor, pair[0], pair[1])
			require.Equal(t, editor.GetPositionByOffset(start), r.GetStart())
			require.Equal(t, editor.GetPositionByOffset(end), r.GetEnd())
			clone := r.CloneOffsets()
			require.NotSame(t, r.GetStart(), r.GetEnd())
			r.GetStart().SetLine(99)
			clone.GetEnd().SetColumn(99)
			require.Equal(t, editor.GetPositionByOffset(start), clone.GetStart())
			require.Equal(t, editor.GetPositionByOffset(end), r.GetEnd())
		}
	}
}

func BenchmarkRangeFromOffsetsAndClone(b *testing.B) {
	editor := NewMemEditor("first line\nsecond line")
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		r := NewRangeFromOffsets(editor, 2, 18)
		if r.CloneOffsets().GetEndOffset() != 18 {
			b.Fatal("unexpected offset")
		}
	}
}

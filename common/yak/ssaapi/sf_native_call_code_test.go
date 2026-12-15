package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/memedit"
)

// TestSourceWindowCacheComputesOncePerWindow guards the sourceCode() dedup that
// keeps program-wide `*?{opcode:const}<sourceCode>` from materializing one copy
// of the same source line per literal (25.9 GB -> 63 MB on moodle).
func TestSourceWindowCacheComputesOncePerWindow(t *testing.T) {
	editor := memedit.NewMemEditor("first line\nsecond line\n")
	cache := make(sourceWindowCache)
	calls := 0
	compute := func() string {
		calls++
		return "line text"
	}

	key := sourceWindowKey{editor: editor, startLine: 1, endLine: 1}
	first, computed := cache.getOrCompute(key, compute)
	require.True(t, computed)
	require.Equal(t, "line text", first)

	second, computedAgain := cache.getOrCompute(key, compute)
	require.False(t, computedAgain, "the same window must not be materialized twice")
	require.Equal(t, first, second)
	require.Equal(t, 1, calls)

	// A different window (even in the same editor) is a different text.
	other := sourceWindowKey{editor: editor, startLine: 2, endLine: 2}
	_, computedOther := cache.getOrCompute(other, compute)
	require.True(t, computedOther)
	require.Equal(t, 2, calls)

	// A different editor with the same line numbers is a different text.
	otherEditor := memedit.NewMemEditor("first line\nsecond line\n")
	_, computedEditor := cache.getOrCompute(sourceWindowKey{editor: otherEditor, startLine: 1, endLine: 1}, compute)
	require.True(t, computedEditor)
	require.Equal(t, 3, calls)
}

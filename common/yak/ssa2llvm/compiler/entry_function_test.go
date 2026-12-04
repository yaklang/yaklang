package compiler

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func indexOf(items []string, want string) int {
	for i, item := range items {
		if item == want {
			return i
		}
	}
	return len(items)
}

// An explicit empty --function means "run the script body". It must not fall
// back to check: a mustpass script may assign a closure named check and call it
// with arguments from the top level.
func TestEntryFunctionCandidates_EmptyRunsScriptBody(t *testing.T) {
	got := entryFunctionCandidates("")
	require.NotEmpty(t, got)
	require.Contains(t, got, "@main")
	require.Contains(t, got, "check")
	// The script body must win when both exist: a mustpass file may assign a
	// closure named check and call it from the top level.
	require.Less(t, indexOf(got, "@main"), indexOf(got, "check"))
}

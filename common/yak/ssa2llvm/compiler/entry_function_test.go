package compiler

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// An explicit empty --function means "run the script body". It must not fall
// back to check: a mustpass script may assign a closure named check and call it
// with arguments from the top level.
func TestEntryFunctionCandidates_EmptyRunsScriptBody(t *testing.T) {
	got := entryFunctionCandidates("")
	require.NotEmpty(t, got)
	require.NotContains(t, got, "check")
	require.Contains(t, got, "@main")
}

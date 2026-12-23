package compiler

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func requireIRContainsGlobalCString(t *testing.T, ir, literal string) {
	t.Helper()
	needle := "c\"" + literal + "\\00\""
	require.Contains(t, ir, needle, "expected global string literal %q in IR", literal)
}

func requireIRContainsSlotLowering(t *testing.T, ir string) {
	t.Helper()
	require.Contains(t, ir, "yak_slot_")
	require.Contains(t, ir, "yak_load_")
}

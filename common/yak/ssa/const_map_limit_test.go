package ssa

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// The process-wide constant table used to grow with every distinct folded
// literal and never released an entry: a yaklang scan held 1.5 GiB through it.
// Past the limit the table restarts, so the hot constants are interned again
// while the table stays bounded.
func TestConstMapStaysBoundedAndKeepsInterning(t *testing.T) {
	hot := NewConst("shared-field-name")
	require.Same(t, hot.Const, NewConst("shared-field-name").Const,
		"a literal must still be interned while the table has room")

	total := constMapLimit + 4*constMapLimit
	for i := 0; i < total; i++ {
		NewConst(fmt.Sprintf("literal-%d", i))
	}
	require.LessOrEqual(t, len(ConstMap), constMapLimit+1,
		"the table must not grow past its limit")

	// Interning still works after a reset, and the nil constant keeps its text.
	again := NewConst("shared-field-name")
	require.Same(t, again.Const, NewConst("shared-field-name").Const)
	require.Equal(t, "nil", NewConst(nil).String())
	require.Equal(t, "0", NewConst(0).String())
}

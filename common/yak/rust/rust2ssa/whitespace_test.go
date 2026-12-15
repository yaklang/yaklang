package rust2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRustLexicalWhitespace(t *testing.T) {
	for _, sep := range []string{"\t", "\v", "\f", "\u0085", "\u200e", "\u200f", "\u2028", "\u2029", "// text\r?\n", "//// text\r?\n"} {
		tree, err := Frontend("fn" + sep + "item() -> i32 {42}")
		require.NoError(t, err, "%q", sep)
		require.Contains(t, tree.GetText(), "item()")
	}
	for _, sep := range []string{"\u00a0", "\u200a", "\ufeff", "\u200b", "/// text\r?\n"} {
		_, err := Frontend("fn" + sep + "item() {}")
		require.Error(t, err, "%q", sep)
	}
}

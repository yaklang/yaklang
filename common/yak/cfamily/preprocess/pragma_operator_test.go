package preprocess

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStripPragmaOperatorPreservesLayoutAndLiterals(t *testing.T) {
	src := "const char *s = \"_Pragma(\\\"keep\\\")\";\n" +
		"/* _Pragma(\"comment\") */\n" +
		"_Pragma(\"GCC diagnostic push\")\n" +
		"int value = 1;\n" +
		"_Pragma( \"nested(1)\" ) int second = 2;\n"

	got := StripPragmaOperator(src)
	require.Equal(t, len(src), len(got), "replacement must preserve byte offsets")
	require.Equal(t, strings.Count(src, "\n"), strings.Count(got, "\n"), "replacement must preserve line breaks")
	require.Contains(t, got, "\"_Pragma(\\\"keep\\\")\"")
	require.Contains(t, got, "/* _Pragma(\"comment\") */")
	require.NotContains(t, got, "_Pragma(\"GCC diagnostic push\")")
	require.NotContains(t, got, "nested(1)")
	require.Contains(t, got, "int value = 1;")
	require.Contains(t, got, "int second = 2;")
}

func TestStripPragmaOperatorLeavesMalformedInvocationUntouched(t *testing.T) {
	src := "int x = 1;\n_Pragma(\"unterminated\"\nint y = 2;\n"
	require.Equal(t, src, StripPragmaOperator(src))
}

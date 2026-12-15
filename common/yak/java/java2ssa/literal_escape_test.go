package java2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestJavaLiteralEscapes(t *testing.T) {
	for _, tc := range []struct{ literal, want string }{
		{`'\0'`, "\x00"}, {`'\07'`, "\a"}, {`'\377'`, "ÿ"},
		{`"\400"`, " 0"}, {`"\777"`, "?7"},
		{`"\\0"`, `\0`}, {`'\s'`, " "}, {`'\n'`, "\n"},
		{`'\u0041'`, "A"}, {`'中'`, "中"},
	} {
		t.Run(tc.literal, func(t *testing.T) {
			got, err := unquoteJavaLiteral(tc.literal)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
	_, err := unquoteJavaLiteral(`'\8'`)
	require.Error(t, err)
}

func TestJavaTextBlock(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"\n  abc\n    def\n  ", "abc\n  def\n"},
		{"\r\n  abc  \r\n    def\r\n  ", "abc\n  def\n"},
		{"\n  abc  \n \n  def\n", "  abc\n\n  def\n"},
		{"\n    bad\\\n    ge\\s  \n    ", "badge \n"},
		{"\n    abc\\\\\n    def", "abc\\\ndef"},
		{"\n\t\"name\": \\\"\"\"\\101\\\"\"\"  ", "\"name\": \"\"\"A\"\"\""},
		{"\n   ", ""},
	} {
		got, err := unquoteJavaTextBlock("\"\"\"" + tc.input + "\"\"\"")
		require.NoError(t, err)
		require.Equal(t, tc.want, got, "%q", tc.input)
	}
	_, err := unquoteJavaTextBlock("\"\"\"no line break\"\"\"")
	require.Error(t, err)
}

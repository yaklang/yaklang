package preprocess

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMacroStateOnlyMatchesEmittingScan(t *testing.T) {
	var state, emitting macroScanState
	for _, line := range []string{
		"/* open",
		"*/ auto s = u8R\"tag( /*",
		"// still raw \" )wrong\"",
		")tag\"; /* tail",
		"*/ const char *s = \"/*\"; // done",
	} {
		advanceMacroScanState(line, &state)
		tokens := tokenizeMacroSourceWithState(line, &emitting)
		require.Equal(t, emitting, state)
		require.Equal(t, line, tokensToString(tokens))
	}
	require.Equal(t, macroScanState{}, state)
}

func TestLargeMacroScanPreservesOrderAndState(t *testing.T) {
	src := "*/ " + strings.Repeat("int a = 42; /* a */\n", 512) + "u8R\"tag(open"
	st := macroScanState{inBlockComment: true}
	tokens := tokenizeMacroSourceWithState(src, &st)
	require.Equal(t, src, tokensToString(tokens))
	require.Equal(t, macroScanState{rawEnd: ")tag\""}, st)
	require.Equal(t, len(tokens), cap(tokens))
	// A second line closes the raw literal opened after the dense prefix.
	require.Equal(t, ")tag\";", tokensToString(tokenizeMacroSourceWithState(")tag\";", &st)))
	require.Equal(t, macroScanState{}, st)
	require.Equal(t, macroTokComment, tokens[0].kind)

	comment := "/*" + strings.Repeat("x", 128<<10) + "*/"
	tokens = tokenizeMacroSource(comment)
	require.Len(t, tokens, 1)
	require.Equal(t, 1, cap(tokens))
	require.Equal(t, comment, tokens[0].text)
}

func TestMacroScanChunkBoundaries(t *testing.T) {
	for _, n := range []int{256, 340, 342, 600, 640, 682, 683, 1024, 1200, 4096, 16385} {
		src := strings.Repeat("a+", n/2)
		if n%2 != 0 {
			src += "a"
		}
		tokens := tokenizeMacroSource(src)
		require.Len(t, tokens, n)
		require.Equal(t, src, tokensToString(tokens))
	}
}

func BenchmarkMacroScanDensity(b *testing.B) {
	for name, src := range map[string]string{
		"comment": "/*" + strings.Repeat("x", 64<<10) + "*/",
		"code":    strings.Repeat("int foo(void) { return 41+1; }\n", 2048),
		"line":    "int foo(void) { return 41+1; }",
	} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(src)))
			for i := 0; i < b.N; i++ {
				if len(tokenizeMacroSource(src)) == 0 {
					b.Fatal("empty token stream")
				}
			}
		})
	}
}

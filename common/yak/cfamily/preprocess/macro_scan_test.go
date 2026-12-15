package preprocess

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestJoinLogicalLinesWithoutContinuation covers the fast path used by most
// translation units: with no backslash continuation each physical line is
// already a logical line and must be returned verbatim.
func TestJoinLogicalLinesWithoutContinuation(t *testing.T) {
	require.Equal(t, []string{"int a;", "int b;", ""}, JoinLogicalLines("int a;\nint b;\n"))
	require.Equal(t, []string{"a", "b"}, JoinLogicalLines("a\r\nb"))
	require.Equal(t, []string{""}, JoinLogicalLines(""))
	// A backslash in the middle of a line is not a continuation.
	require.Equal(t, []string{`const char* s = "a\\b";`}, JoinLogicalLines(`const char* s = "a\\b";`))
}

// TestJoinLogicalLinesWithContinuation keeps the splice behavior for the
// inputs that actually need joining, including a dangling backslash at EOF.
func TestJoinLogicalLinesWithContinuation(t *testing.T) {
	require.Equal(t, []string{"ab"}, JoinLogicalLines("a\\\nb"))
	require.Equal(t, []string{"a   b", "c"}, JoinLogicalLines("a \\\n  b\nc"))
	// Trailing spaces after the backslash still splice.
	require.Equal(t, []string{"ab"}, JoinLogicalLines("a\\   \nb"))
	// The joiner drops a dangling continuation at end of input.
	require.Equal(t, []string{"x"}, JoinLogicalLines("x\\"))
	// A line comment ending in a backslash splices, like the original joiner.
	require.Equal(t, []string{"// c int x;"}, JoinLogicalLines("// c \\\nint x;"))
}

// TestScanMacroTablesFromSourceAfterLineJoin checks that the fast path still
// feeds directives into the table scan unchanged.
func TestScanMacroTablesFromSourceAfterLineJoin(t *testing.T) {
	tables := ScanMacroTablesFromSource("// banner\n#define A 1\n#define F(x) ((x) + 1)\n#define G(a, b) \\\n  ((a) * (b))\n")
	require.Equal(t, "1", tables.Object["A"])
	fm, ok := tables.Function["F"]
	require.True(t, ok)
	require.Equal(t, "((x) + 1)", fm.Body)
	gm, ok := tables.Function["G"]
	require.True(t, ok)
	require.Equal(t, "((a) * (b))", gm.Body)
}

// TestTokenizeMacroSourceRoundTrips exercises the tokenizer capacity hint on a
// larger input: without line splices the token text concatenates back to src.
func TestTokenizeMacroSourceRoundTrips(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 2000; i++ {
		b.WriteString("static const char *name = \"v\" \"al\"; /* note */\n")
		b.WriteString("int value = 0x1p3 + 12ull; // tail\n")
	}
	src := b.String()
	tokens := tokenizeMacroSource(src)
	require.NotEmpty(t, tokens)
	require.Equal(t, src, tokensToString(tokens))
}

// TestConcatAdjacentStringLiteralsKeepsInputWithoutPairs asserts that phase 6
// returns the caller's token slice when nothing needs merging.
func TestConcatAdjacentStringLiteralsKeepsInputWithoutPairs(t *testing.T) {
	tokens := tokenizeMacroSource(`const char* s = "a"; int x = 'b'; // c`)
	require.NotEmpty(t, tokens)
	out := concatAdjacentStringLiterals(tokens)
	require.Len(t, out, len(tokens))
	require.True(t, &out[0] == &tokens[0])
	require.Equal(t, `const char* s = "a"; int x = 'b'; // c`, tokensToString(out))
}

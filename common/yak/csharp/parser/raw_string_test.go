package csharpparser

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/antlr/v4"
)

func TestRawStringLiteral(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{`"""a\nb"""`, `a\nb`},
		{`""""quote: """ here""""`, `quote: """ here`},
		{`"""space here"""u8`, "space here"},
		{"\"\"\"\n  line\n\n  \t末\n  \"\"\"", "line\n\n\t末"},
		{"\"\"\"  \r\n\ta\r\n\tb\r\n\t\"\"\"U8", "a\r\nb"},
		{"\"\"\"\u2028 α\u2029 β\u2028 \"\"\"", "α\u2029β"},
		{strings.Repeat("\"", 32) + "x" + strings.Repeat("\"", 32), "x"},
	} {
		t.Run(tc.src, func(t *testing.T) {
			lexer := predictionLexer(antlr.NewInputStream(tc.src + ";"))
			listener := &statementPredictionErrors{}
			lexer.RemoveErrorListeners()
			lexer.AddErrorListener(listener)
			tok := lexer.NextToken()
			require.Empty(t, listener.messages)
			require.Equal(t, CSharpLexerString_Literal, tok.GetTokenType())
			require.Equal(t, tc.src, tok.GetText())
			literal := strings.TrimSuffix(strings.TrimSuffix(tok.GetText(), "U8"), "u8")
			v, ok := RawStringValue(literal)
			require.True(t, ok)
			require.Equal(t, tc.want, v)
			next := lexer.NextToken()
			require.Equal(t, CSharpLexerTK_SEMI, next.GetTokenType())
			require.Equal(t, len([]rune(tc.src)), next.GetStart())
			require.Equal(t, 1+strings.Count(tc.src, "\n"), next.GetLine())
		})
	}
}

func TestRejectMalformedRawStrings(t *testing.T) {
	for _, src := range []string{`"""abc`, `"""abc""""`, `""""abc"""`,
		"\"\"\"a\nb\"\"\"", "\"\"\"\n\"\"\"", "\"\"\"\n a\n  \"\"\"", "\"\"\"\n\tb\n \"\"\"",
	} {
		lexer := predictionLexer(antlr.NewInputStream(src))
		listener := &statementPredictionErrors{}
		lexer.RemoveErrorListeners()
		lexer.AddErrorListener(listener)
		lexer.NextToken()
		require.NotEmpty(t, listener.messages, "%q", src)
	}
}

func TestArrayCastWithHomonymousField(t *testing.T) {
	for _, src := range []string{
		`class C { enum Code { First } Code Code; Code[] Read(object o) => (Code[])o; }`,
		`class C { struct Token {} Token Token; Token[,] Read(object o) => (Token[,])o; }`,
		`class C { enum Kind { One } Kind Kind; Kind?[] Read(object o) => (Kind?[])o; }`,
		`class C { int Read(){int n=2; return (n)+1;} }`,
		`class C { int Read(){int[] n={2}; return (n[0])+1;} }`,
	} {
		plain := parseStatementPredictionFixture(t, src, nil)
		fast := parseStatementPredictionFixture(t, src, &statementPredictionTestHook{})
		require.Equal(t, plain, fast, src)
	}
}

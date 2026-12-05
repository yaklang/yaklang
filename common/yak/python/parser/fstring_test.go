package pythonparser

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/antlr/v4"
)

func TestFStringTokenKeepsOriginalTextAndPosition(t *testing.T) {
	literal := "f\"Unicode © and {\r\n  d[\"key\"] # end }\r\n}\""
	source := "if active:\r\n    label = " + literal + " + after\r\n    second = label\r\n"
	lexer := NewPythonLexer(antlr.NewInputStream(source))
	stream := antlr.NewCommonTokenStream(lexer, antlr.TokenDefaultChannel)
	stream.Fill()
	var literalToken, following antlr.Token
	for _, tok := range stream.GetAllTokens() {
		if tok.GetTokenType() == PythonLexerSTRING {
			require.Nil(t, literalToken)
			literalToken = tok
		}
		if tok.GetText() == "after" {
			following = tok
		}
	}
	require.NotNil(t, literalToken)
	require.Equal(t, literal, literalToken.GetText())
	require.Equal(t, 2, literalToken.GetLine())
	require.Equal(t, 12, literalToken.GetColumn())
	start := utf8.RuneCountInString(source[:strings.Index(source, literal)])
	require.Equal(t, start, literalToken.GetStart())
	require.Equal(t, start+utf8.RuneCountInString(literal)-1, literalToken.GetStop())
	require.NotNil(t, following)
	require.Equal(t, 4, following.GetLine())
	require.Equal(t, 5, following.GetColumn())
}

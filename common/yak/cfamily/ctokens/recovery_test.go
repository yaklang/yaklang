package ctokens

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/antlr/v4"
	cparser "github.com/yaklang/yaklang/common/yak/antlr4c/parser"
)

func TestMacroRecovery(t *testing.T) {
	require.Nil(t, Recovery("int unrelated;"))
	const src = "alignas(8) int x; int table[] = { ZEND_FE(x, f(1)) ZEND_FE_END };"
	recoverTokens := Recovery(src)
	require.NotNil(t, recoverTokens)
	for range 2 {
		stream := recoverTokens(cparser.NewCLexer(antlr.NewInputStream(src)))
		first := stream.NextToken()
		require.Equal(t, cparser.CLexerAlignas, first.GetTokenType())
		require.Equal(t, "alignas", first.GetText())
		inserted := 0
		for token := stream.NextToken(); token.GetTokenType() != antlr.TokenEOF; token = stream.NextToken() {
			if token.GetStop() < token.GetStart() {
				inserted++
				require.Equal(t, cparser.CLexerComma, token.GetTokenType())
				require.Equal(t, " ZEND_FE_END };", src[token.GetStart():])
			}
		}
		require.Equal(t, 1, inserted)
	}
}

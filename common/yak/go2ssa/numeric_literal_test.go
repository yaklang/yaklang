package go2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/antlr/v4"
	gol "github.com/yaklang/yaklang/common/yak/antlr4go/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestGoOutOfRangeAndImaginaryNumbers(t *testing.T) {
	for _, source := range []string{"00089i", "0_9i", "3.5i", "0x_2Ai", "18446744073709551617", "1e500"} {
		t.Run(source, func(t *testing.T) {
			b := zeroValueTestBuilder(t)
			lex := gol.NewGoLexer(antlr.NewInputStream(source))
			p := gol.NewGoParser(antlr.NewCommonTokenStream(lex, antlr.TokenDefaultChannel))
			literal := p.BasicLit().(*gol.BasicLitContext)
			require.Equal(t, source, literal.GetText())
			value := b.buildBasicLit(literal)
			require.True(t, value.IsUndefined())
			require.Equal(t, ssa.NumberTypeKind, value.GetType().GetTypeKind())
		})
	}
}

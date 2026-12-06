package kotlin2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/utils/filesys"
	kotlinparser "github.com/yaklang/yaklang/common/yak/kotlin/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestKotlinPostfixCallOnFinishedBlock(t *testing.T) {
	lexer := kotlinparser.NewKotlinLexer(antlr.NewInputStream("factory().member()"))
	parser := kotlinparser.NewKotlinParser(antlr.NewCommonTokenStream(lexer, antlr.TokenDefaultChannel))
	expr := parser.PostfixUnaryExpression()
	require.Equal(t, 3, len(expr.(*kotlinparser.PostfixUnaryExpressionContext).AllPostfixUnarySuffix()))

	prog := ssa.NewProgram(nil, ssa.ProgramCacheMemory, ssa.Application, filesys.NewVirtualFs(), "", 0)
	b := &singleFileBuilder{FunctionBuilder: prog.GetAndCreateFunctionBuilder("", "test")}
	b.AssignVariable(b.CreateVariable("factory"), b.EmitUndefined("factory"))
	require.NotNil(t, b.EmitReturn(nil))
	require.Nil(t, b.EmitCall(b.NewCall(b.ReadValue("factory"), nil)))

	require.Nil(t, b.visitPostfixUnaryExpression(expr))
}

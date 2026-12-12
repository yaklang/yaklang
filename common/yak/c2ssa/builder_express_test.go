package c2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/antlr/v4"
	cparser "github.com/yaklang/yaklang/common/yak/antlr4c/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestCallSuffixWithUnresolvedTarget(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile)
	require.NoError(t, err)
	prog := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, nil, "", 1)
	b := &astbuilder{FunctionBuilder: prog.GetAndCreateFunctionBuilder("", string(ssa.MainFunctionName))}
	lexer := cparser.NewCLexer(antlr.NewInputStream("(1, 2)"))
	parser := cparser.NewCParser(antlr.NewCommonTokenStream(lexer, antlr.TokenDefaultChannel))
	suffix := parser.PostfixSuffix().(*cparser.PostfixSuffixContext)

	// A macro can expand to a member that could not be resolved.
	v, _ := b.buildPostfixSuffix(suffix, nil, nil, false)
	call, ok := ssa.ToCall(v)
	require.True(t, ok)
	require.Len(t, call.Args, 2)
	target, ok := call.GetValueById(call.Method)
	require.True(t, ok)
	require.IsType(t, (*ssa.Undefined)(nil), target)
}

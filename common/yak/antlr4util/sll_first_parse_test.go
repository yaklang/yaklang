package antlr4util_test

import (
	"testing"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	javaparser "github.com/yaklang/yaklang/common/yak/java/parser"
)

func TestSLLFirstLexerSetupPrecedesDecorationAndSurvivesRetry(t *testing.T) {
	if !antlr4util.SLLFirstEnabled() {
		t.Skip("SLL first is disabled")
	}
	var stream antlr.TokenStream
	lexerSetups, parserSetups := 0, 0
	tree, err := antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		"class A {}",
		javaparser.NewJavaLexer,
		javaparser.NewJavaParser,
		func(source antlr.TokenSource) antlr.TokenSource {
			if lexerSetups != 1 {
				t.Fatal("token decorator ran before lexer setup")
			}
			return source
		},
		func(*javaparser.JavaLexer) { lexerSetups++ },
		func(parser *javaparser.JavaParser) {
			parserSetups++
			if stream == nil {
				stream = parser.GetTokenStream()
			} else if parser.GetTokenStream() != stream || stream.Index() != 0 {
				t.Fatal("LL retry did not rewind and reuse the token stream")
			}
		},
		func(parser *javaparser.JavaParser) javaparser.ICompilationUnitContext {
			if parser.GetInterpreter().GetPredictionMode() == antlr.PredictionModeSLL {
				stream.LT(1)
				panic(antlr.NewParseCancellationException())
			}
			return parser.CompilationUnit()
		},
	)
	if err != nil || tree == nil || lexerSetups != 1 || parserSetups != 2 {
		t.Fatalf("expected one lexer setup and two parser setups: tree=%v err=%v lexer=%d parser=%d", tree, err, lexerSetups, parserSetups)
	}
}

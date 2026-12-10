package csharpparser

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	"github.com/yaklang/yaklang/common/yak/antlr4util/antlrdifftest"
)

func TestSerializedATNInitializationIsConcurrentSafe(t *testing.T) {
	start := make(chan struct{})
	var wg sync.WaitGroup
	for worker := 0; worker < 64; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if len(GetCSharpLexerSerializedATN()) == 0 || len(GetCSharpParserSerializedATN()) == 0 {
				t.Error("serialized ATN was empty after initialization")
			}
		}()
	}
	close(start)
	wg.Wait()
}

func TestStatementPredictionDecisionRules(t *testing.T) {
	require.Contains(t, predictionDispatch, predictBlock)
	require.Contains(t, predictionDispatch, predictStatementList)
}

type statementPredictionErrors struct {
	antlr.DefaultErrorListener
	messages []string
}

func (e *statementPredictionErrors) SyntaxError(_ antlr.Recognizer, _ interface{}, _, _ int, msg string, _ antlr.RecognitionException) {
	e.messages = append(e.messages, msg)
}

func parseStatementPredictionFixture(t *testing.T, src string, hook *statementPredictionTestHook) string {
	t.Helper()
	if hook != nil {
		tree, err := antlr4util.ParseASTWithSLLFirst(src, predictionLexer, predictionParser, nil,
			func(_ *CSharpLexer, p *CSharpParser) { p.statementPredictionTest = hook }, (*CSharpParser).Prog)
		require.NoError(t, err)
		p := tree.GetParser()
		return tree.ToStringTree(p.GetRuleNames(), p)
	}
	listener := &statementPredictionErrors{}
	lexer := NewCSharpLexer(antlr.NewInputStream(src))
	lexer.InitCSharpLexer()
	lexer.RemoveErrorListeners()
	lexer.AddErrorListener(listener)
	tokens := antlr.NewCommonTokenStream(lexer, antlr.TokenDefaultChannel)
	parser := NewCSharpParser(tokens)
	parser.RemoveErrorListeners()
	parser.AddErrorListener(listener)
	parser.GetSymTable().PreScan(tokens)
	parser.GetInterpreter().SetPredictionMode(antlr.PredictionModeLL)
	tree := parser.Prog()
	require.Empty(t, listener.messages)
	require.Equal(t, antlr.TokenEOF, tokens.LA(1))
	return tree.ToStringTree(parser.GetRuleNames(), parser)
}

func TestStatementPredictionAgreesWithATN(t *testing.T) {
	compare := func(t *testing.T, src string) statementPredictionTestHook {
		t.Helper()
		want := parseStatementPredictionFixture(t, src, nil)
		var fast statementPredictionTestHook
		got := parseStatementPredictionFixture(t, src, &fast)
		require.Equal(t, want, got)
		return fast
	}

	t.Run("modern method bodies", func(t *testing.T) {
		fast := compare(t, `class Example(int initial) {
		int Read(int n) {
			using var stream = Open();
			int[] values = [initial, n];
			switch (n) {
				case 1: n = default(int); break;
				default: { if (n > 1) n++; else n--; } break;
			}
			return n + values[0];
		}
		void Empty() {}
	}`)
		require.Positive(t, fast.blockFastPathHits)
		require.Positive(t, fast.stmtListFastPathHits)
	})

	count := 0
	root := filepath.Join("..", "tests")
	require.NoError(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".cs" {
			return err
		}
		count++
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		t.Run(filepath.ToSlash(name), func(t *testing.T) {
			src, err := os.ReadFile(path)
			require.NoError(t, err)
			compare(t, string(src))
		})
		return nil
	}))
	require.Positive(t, count)
	t.Logf("compared %d saved C# fixtures", count)
}

func predictionLexer(input antlr.CharStream) *CSharpLexer {
	lexer := NewCSharpLexer(input)
	lexer.InitCSharpLexer()
	return lexer
}

func predictionParser(tokens antlr.TokenStream) *CSharpParser {
	parser := NewCSharpParser(tokens)
	parser.GetSymTable().PreScan(tokens)
	return parser
}

func TestAdaptivePrediction(t *testing.T) {
	for _, source := range []string{
		"class C { void M() { if (a) if (b) A(); else B(); } }",
		"class C { void M() { if (a) if (b) A(); else B(); else C(); } }",
		"class C { void M() { try { A(); } finally { B(); } } }",
		"class C { void M() { try { A(); } catch { B(); } } }",
		"class C { void M() { try { A(); } catch (Exception e) when (Filter(e)) { B(); } catch { C(); } finally { D(); } } }",
		"class C { void M() { try { try { A(); } catch { B(); } finally { C(); } } catch { D(); } } }",
		"class C { void M() { using (var x = Open()) A(); using (obj) B(); using (IDisposable y = Open()) C(); } }",
		"class C { void M() { x += 1; y ??= M(); x = x << 2; y?.M(); x = y!.Value; x = x > 1 ? x % 2 : x ^ 3; } }",
	} {
		antlrdifftest.Check(t, source, true, predictionLexer, predictionParser, (*CSharpParser).Prog)
	}
}

func TestPredictionCorpus(t *testing.T) {
	antlrdifftest.CheckCorpus(t, "CSHARP", predictionLexer, predictionParser, (*CSharpParser).Prog)
}

func TestFastPredictionBinding(t *testing.T) {
	antlrdifftest.CheckFastPrediction(t, "class A { void F() {} }", predictionDispatch, predictBlock, predictionLexer, predictionParser, (*CSharpParser).Prog)
}

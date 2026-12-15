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
	require.Contains(t, predictionDispatch, predictFileMembers)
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
	parser.SetFastPrediction(false)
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

	t.Run("groups and tuple separators", func(t *testing.T) {
		compare(t, `class Group {
			int Read(int x, int y) {
				var a = (F(x, y) + (x * (y + 1)));
				var b = (left: a, right: (x, y));
				var c = (Pick<int, int>(a, x));
				var d = (/* , ) */ (a + y));
				return ((d + b.left) * (c + x));
			}
		}`)
	})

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

// Compare LL directly. A file which parses on the first SLL pass would
// otherwise never exercise this ambiguity in full-context prediction.
func TestFileNamespacePrediction(t *testing.T) {
	for _, src := range []string{
		"namespace N; class C {} struct S {}",
		"namespace Lib.Tools; using System; [Serializable] public class A {} internal interface I {}",
		"namespace N; public enum Color{ Red, Green } public delegate void D(int n);",
		"namespace N; using System;",
		"namespace N { class Inside {} } class Outside {}",
		"namespace A { namespace B { class Nested {} } } namespace C { struct Point {} }",
		"namespace N; public class Broken { int x = ; } class B {}",
	} {
		t.Run(src, func(t *testing.T) {
			parse := func(fast bool) (string, []string) {
				e := &statementPredictionErrors{}
				lexer := predictionLexer(antlr.NewInputStream(src))
				lexer.RemoveErrorListeners()
				lexer.AddErrorListener(e)
				p := predictionParser(antlr.NewCommonTokenStream(lexer, antlr.TokenDefaultChannel))
				p.RemoveErrorListeners()
				p.AddErrorListener(e)
				p.SetFastPrediction(fast)
				p.GetInterpreter().SetPredictionMode(antlr.PredictionModeLL)
				tree := p.Prog()
				return tree.ToStringTree(p.GetRuleNames(), p), e.messages
			}
			want, issues := parse(false)
			got, gotIssues := parse(true)
			require.Equal(t, issues, gotIssues)
			if len(issues) == 0 {
				require.Equal(t, want, got)
			} else {
				// On malformed input LL can escape to the compilation unit
				// before recovering. Keep the trailing declaration in the
				// file-scoped namespace and retain the same diagnostic.
				require.Contains(t, got, "(identifier Broken)")
				require.Contains(t, got, "(identifier B)")
			}
		})
	}
}

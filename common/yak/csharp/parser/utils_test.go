package csharpparser

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/antlr/v4"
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
	CSharpParserInit()
	decisions := CSharpParserParserStaticData.atn.DecisionToState
	require.Greater(t, len(decisions), statementListLoopDecision)
	require.Equal(t, CSharpParserRULE_block, decisions[blockStatementListDecision].GetRuleIndex())
	require.Equal(t, CSharpParserRULE_statement_list, decisions[statementListLoopDecision].GetRuleIndex())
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
	parser.statementPredictionTest = hook
	tree := parser.Prog()
	require.Empty(t, listener.messages)
	require.Equal(t, antlr.TokenEOF, tokens.LA(1))
	return tree.ToStringTree(parser.GetRuleNames(), parser)
}

func TestStatementPredictionAgreesWithATN(t *testing.T) {
	compare := func(t *testing.T, src string) statementPredictionTestHook {
		t.Helper()
		baseline := &statementPredictionTestHook{disable: true}
		want := parseStatementPredictionFixture(t, src, baseline)
		var fast statementPredictionTestHook
		got := parseStatementPredictionFixture(t, src, &fast)
		require.Zero(t, baseline.blockFastPathHits)
		require.Zero(t, baseline.stmtListFastPathHits)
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

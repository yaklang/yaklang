package antlrdifftest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
)

type corpusSource struct{ path, text string }

// A manifest lists one source path per line, relative to the manifest or
// absolute. Load it before timing and keep the corpus outside the repository.
func loadCorpus(t testing.TB, lang string) []corpusSource {
	t.Helper()
	key := "YAK_ANTLR_" + strings.ToUpper(lang) + "_CORPUS"
	manifest := os.Getenv(key)
	if manifest == "" {
		t.Skipf("set %s to a source file manifest", key)
	}
	data, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var files []corpusSource
	for _, line := range strings.Split(string(data), "\n") {
		path := strings.TrimSpace(line)
		if path == "" {
			continue
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(filepath.Dir(manifest), path)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, corpusSource{path, string(b)})
	}
	if len(files) == 0 {
		t.Fatal("empty corpus manifest")
	}
	return files
}

type treeWithParser interface {
	antlr.ParserRuleContext
	GetParser() antlr.Parser
}

func treeString(t treeWithParser) string {
	p := t.GetParser()
	return t.ToStringTree(p.GetRuleNames(), p)
}

// CheckCorpus exercises the frontend's actual token reuse and fallback.
// LL may report lexical diagnostics in a different order on a fresh stream.
func CheckCorpus[L antlr.Lexer, P parser, T treeWithParser](t *testing.T, lang string, newLexer func(antlr.CharStream) L, newParser func(antlr.TokenStream) P, entry func(P) T) {
	t.Helper()
	var llDFAs []*antlr.DFA
	llContexts := antlr.NewPredictionContextCache()
	for _, file := range loadCorpus(t, lang) {
		t.Run(filepath.Base(file.path), func(t *testing.T) {
			fast, _ := antlr4util.ParseASTWithSLLFirst(file.text, newLexer, newParser, nil, nil, entry)
			got := treeString(fast)
			lexer := newLexer(antlr.NewZeroCopyInputStream(file.text))
			lexer.RemoveErrorListeners()
			p := newParser(antlr.NewCommonTokenStream(lexer, antlr.TokenDefaultChannel))
			p.RemoveErrorListeners()
			atn := p.GetATN()
			if llDFAs == nil {
				llDFAs = make([]*antlr.DFA, len(atn.DecisionToState))
				for i, state := range atn.DecisionToState {
					llDFAs[i] = antlr.NewDFA(state, i)
				}
			}
			*p.GetInterpreter() = *antlr.NewParserATNSimulator(p, atn, llDFAs, llContexts)
			p.SetFastPrediction(false)
			p.GetInterpreter().SetPredictionMode(antlr.PredictionModeLL)
			ll := entry(p)
			p.GetInterpreter().DetachCaches()
			if want := treeString(ll); got != want {
				i := 0
				for i < min(len(got), len(want)) && got[i] == want[i] {
					i++
				}
				t.Fatalf("%s: SLL-first tree differs from LL at byte %d\nSLL: %s\n LL: %s", file.path, i,
					got[max(0, i-60):min(len(got), i+120)], want[max(0, i-60):min(len(want), i+120)])
			}
		})
	}
}

// BenchmarkCorpus measures one complete pass of the manifest per iteration.
func BenchmarkCorpus[L antlr.Lexer, P antlr.Parser, T antlr.ParserRuleContext](b *testing.B, lang string, newLexer func(antlr.CharStream) L, newParser func(antlr.TokenStream) P, entry func(P) T) {
	files := loadCorpus(b, lang)
	var bytes int64
	for _, file := range files {
		bytes += int64(len(file.text))
	}
	b.SetBytes(bytes)
	b.ReportAllocs()
	before := antlr4util.SLLFirstCountersSnapshot()
	errors := 0
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, file := range files {
			if _, err := antlr4util.ParseASTWithSLLFirst(file.text, newLexer, newParser, nil, nil, entry); err != nil {
				errors++
			}
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(errors)/float64(b.N), "errors/op")
	after := antlr4util.SLLFirstCountersSnapshot()
	if attempts := after.SLLAttempts - before.SLLAttempts; attempts > 0 {
		b.ReportMetric(100*float64(after.Fallbacks-before.Fallbacks)/float64(attempts), "fallback-%")
	}
}

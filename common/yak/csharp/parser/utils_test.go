package csharpparser

import (
	"sync"
	"testing"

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

func TestStatementPredictionAgreesWithATN(t *testing.T) {
	src := `class Example {
		int Read(int n) {
			using var stream = Open();
			switch (n) {
				case 1: n = default(int); break;
				default: { if (n > 1) n++; else n--; } break;
			}
			return n;
		}
		void Empty() {}
	}`
	parse := func(mode int) string {
		lexer := NewCSharpLexer(antlr.NewInputStream(src))
		lexer.InitCSharpLexer()
		tokens := antlr.NewCommonTokenStream(lexer, antlr.TokenDefaultChannel)
		parser := NewCSharpParser(tokens)
		parser.GetSymTable().PreScan(tokens)
		parser.GetInterpreter().SetPredictionMode(mode)
		tree := parser.Prog()
		if tokens.LA(1) != antlr.TokenEOF {
			t.Fatal("parser did not consume all tokens")
		}
		return tree.ToStringTree(parser.GetRuleNames(), parser)
	}
	want := parse(antlr.PredictionModeLLExactAmbigDetection)
	if got := parse(antlr.PredictionModeLL); got != want {
		t.Fatalf("different statement tree with lookahead\n got %s\nwant %s", got, want)
	}
}

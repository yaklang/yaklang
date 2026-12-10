package cppparser

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/antlr4util/antlrdifftest"
)

func TestAdaptivePrediction(t *testing.T) {
	for _, source := range []string{
		"int f() { const char *s = \"a\" \"b\"; return (true ? 1 : 2); }",
		"int f(int x) { if (x) return 3; else return 2; }",
		"template<class T> T f(T x) { return x; }",
		"void f(int n) { L: switch(n) { case 1: break; default: goto L; } }",
		"int f() { try { throw 1; } catch (int x) { return x; } }",
		"void f() { int x = 2; x += 1; }",
	} {
		antlrdifftest.Check(t, source, true, NewCPPLexer, NewCPPParser, (*CPPParser).TranslationUnit)
	}
	for _, source := range []string{
		"int f() { return (1 + ); }",
		"void f() { switch (x) { case : } }",
	} {
		antlrdifftest.Check(t, source, false, NewCPPLexer, NewCPPParser, (*CPPParser).TranslationUnit)
	}
}

func TestPredictionRuleEntry(t *testing.T) {
	for _, source := range []string{"(a + b)", "a = b"} {
		antlrdifftest.Check(t, source, true, NewCPPLexer, NewCPPParser, (*CPPParser).AssignmentExpression)
	}
}

func TestPredictionCorpus(t *testing.T) {
	antlrdifftest.CheckCorpus(t, "CPP", NewCPPLexer, NewCPPParser, (*CPPParser).TranslationUnit)
}

func BenchmarkPredictionCorpus(b *testing.B) {
	antlrdifftest.BenchmarkCorpus(b, "CPP", NewCPPLexer, NewCPPParser, (*CPPParser).TranslationUnit)
}

func TestFastPredictionBinding(t *testing.T) {
	antlrdifftest.CheckFastPrediction(t, "int f() { return 1; }", predictionDispatch, predictStatement, NewCPPLexer, NewCPPParser, (*CPPParser).TranslationUnit)
}

package c

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/antlr4util/antlrdifftest"
)

func TestAdaptivePrediction(t *testing.T) {
	for _, source := range []string{
		"void f(void) { unsigned char a; signed int b; unsigned long c; }",
		"int f(void) { int x = sizeof(int); { x++; } return x; }",
		"int f(int n) { if (n) { return 1; } return 0; }",
		"typedef struct T { int x; } T; int g(T *p) { return p->x; }",
		"static unsigned long f(const char *s) { while (*s) { ++s; } return 0; }",
		"int a[] = {1,2}; int f(void) { return (int)a[0]; }",
		"int f(int x){ switch(x){case 1: break; default: return 2;} return x; }",
	} {
		antlrdifftest.Check(t, source, true, NewCLexer, NewCParser, (*CParser).CompilationUnit)
	}
	for _, source := range []string{
		"int f(void) { if () return ; }",
		"int f( { return 1;",
	} {
		antlrdifftest.Check(t, source, false, NewCLexer, NewCParser, (*CParser).CompilationUnit)
	}
}

func TestPredictionRuleEntry(t *testing.T) {
	for _, source := range []string{"unsigned long", "const char"} {
		antlrdifftest.Check(t, source, true, NewCLexer, NewCParser, (*CParser).DeclarationSpecifier)
	}
}

func TestPredictionCorpus(t *testing.T) {
	antlrdifftest.CheckCorpus(t, "C", NewCLexer, NewCParser, (*CParser).CompilationUnit)
}

func BenchmarkPredictionCorpus(b *testing.B) {
	antlrdifftest.BenchmarkCorpus(b, "C", NewCLexer, NewCParser, (*CParser).CompilationUnit)
}

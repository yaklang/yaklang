package c

import (
	"testing"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	"github.com/yaklang/yaklang/common/yak/antlr4util/antlrdifftest"
)

func TestAsmBlockDoesNotConsumeIdentifiers(t *testing.T) {
	source := "asm\n{ instructions }\nint asm_foo(void) { return asm_bar; }"
	stream := antlr.NewCommonTokenStream(NewCLexer(antlr.NewInputStream(source)), antlr.TokenDefaultChannel)
	stream.Fill()
	var identifiers []string
	for _, token := range stream.BorrowTokens() {
		if token.GetTokenType() == CLexerIdentifier {
			identifiers = append(identifiers, token.GetText())
		}
	}
	if len(identifiers) != 2 || identifiers[0] != "asm_foo" || identifiers[1] != "asm_bar" {
		t.Fatalf("identifiers = %v", identifiers)
	}
}

func TestSwitchLabelDeclarations(t *testing.T) {
	for _, source := range []string{"case 1: int n = 2; return n;", "default: int n = 3; return n;"} {
		label, err := antlr4util.ParseASTWithSLLFirst(source, NewCLexer, NewCParser, nil, nil, (*CParser).LabeledStatement)
		if err != nil {
			t.Fatal(err)
		}
		if len(label.AllDeclaration()) != 1 || len(label.AllStatement()) != 1 {
			t.Fatalf("unexpected label body for %q: %s", source, label.GetText())
		}
	}
}

func TestAdaptivePrediction(t *testing.T) {
	for _, source := range []string{
		"void f(void) { unsigned char a; signed int b; unsigned long c; }",
		"int f(void) { int x = sizeof(int); { x++; } return x; }",
		"int f(int n) { if (n) { return 1; } return 0; }",
		"typedef struct T { int x; } T; int g(T *p) { return p->x; }",
		"static unsigned long f(const char *s) { while (*s) { ++s; } return 0; }",
		"int a[] = {1,2}; int f(void) { return (int)a[0]; }",
		"int f(int x){ switch(x){case 1: break; default: return 2;} return x; }",
		"void f(int x) { if (x) SWAP(int, a, b) else SWAP(char, a, b) }",
		"void f(void) { static _Atomic int i; while (i++, i < 3) {} }",
		"extern \"C\" { int f(int n) { return n; } }",
		"void f(void) { T *p = NULL; T *const q = NULL; T *r = {0}; }",
		"void f(const uint8_t *data, size_t size) {}",
		"CHECK(25)\nCHECK(125)\nvoid f(int n)\n{}",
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
	for _, source := range []string{"unsigned long", "const char", "static _Alignas(16) double", "double _Complex", "_Complex long double"} {
		antlrdifftest.Check(t, source, true, NewCLexer, NewCParser, (*CParser).DeclarationSpecifier)
	}
}

func TestPredictionCorpus(t *testing.T) {
	antlrdifftest.CheckCorpus(t, "C", NewCLexer, NewCParser, (*CParser).CompilationUnit)
}

func BenchmarkPredictionCorpus(b *testing.B) {
	antlrdifftest.BenchmarkCorpus(b, "C", NewCLexer, NewCParser, (*CParser).CompilationUnit)
}

func TestFastPredictionBinding(t *testing.T) {
	antlrdifftest.CheckFastPrediction(t, "int f(void) { return 1; }", predictionDispatch, predictStatement, NewCLexer, NewCParser, (*CParser).CompilationUnit)
}

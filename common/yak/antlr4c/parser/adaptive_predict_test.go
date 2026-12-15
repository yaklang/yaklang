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
		"typedef int (__stdcall __stdcall *Callback)(int);",
		"typedef int (__cdecl __cdecl *Visitor)(int);",
		"typedef unsigned _BitInt(37) word;",
		"int f(int x){return (unsigned _BitInt(13))x;}",
		"int g(){return (_BitInt(27))1;}",
		"struct Record {int a;} __attribute__((packed));",
		"union Data {int n;} __attribute__((unused));",
		"int n=sizeof(__attribute__((address_space(1))) int*);",
		"float _Complex f(){return (__extension__ 1.0iF);}",
	} {
		antlrdifftest.Check(t, source, true, NewCLexer, NewCParser, (*CParser).CompilationUnit)
	}
	for _, source := range []string{
		"int f(void) { if () return ; }",
		"int f( { return 1;",
		"typedef int (__cdecl __stdcall *Invalid)(int);",
		"_BitInt() invalid;",
		"struct S {int n;} __attribute__((packed);",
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

func TestCDeclarationGrammar(t *testing.T) {
	for _, src := range []string{
		"struct Empty {}; enum __attribute__((packed)) Mode { Start, Stop };",
		"typedef int __attribute__((aligned(8))) Slot; Slot value;",
		"int __attribute__((noinline)) f(int x){return x;}",
		"int (__stdcall *callback)(int); int (API ENTRY *other)(int);",
		"_Static_assert(sizeof(int) >= 2, \"int\");",
		"void save(struct Box *p, int n) {p->inner.x=n; p->other->x=n;}",
		"int check(void){ return __builtin_available(iOS 13, *); }",
		"void f(void){ if (__builtin_available(macOS 10.14.1, iOS 11.0, *)) g(); }",
	} {
		antlrdifftest.Check(t, src, true, NewCLexer, NewCParser, (*CParser).CompilationUnit)
	}
	for _, src := range []string{
		"int f(void){ return normal(Platform 1, *); }",
		"int f(void){return __builtin_available(iOS 13, );}",
		"void g(int n){n=;}",
		"struct Invalid { int ;",
	} {
		antlrdifftest.Check(t, src, false, NewCLexer, NewCParser, (*CParser).CompilationUnit)
	}
}

package cppparser

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/antlr4util/antlrdifftest"
)

func TestAdaptivePrediction(t *testing.T) {
	for _, source := range []string{
		"template<typename T> concept C = requires(T a){ typename T::type; {a+a} noexcept; requires (sizeof(T)>0); };",
		"template<class T> requires requires(T x){x+x;} T f(T x) requires true {return x;}",
		"template<class T> struct A { T value; T f() const requires (sizeof(T)>0) {return value;} };",
		"template<class... T> auto f(T... xs) { return (xs + ... + 0); }",
		"template<class... T> auto g(T... xs) { return (... + xs); }",
		"consteval int f(){return 7;} constinit int n = f();",
		"int f(int a,int b){return (a+b <=> b*2)==0;}",
		"void f(){ asm volatile(\"\" : : \"r\"(1) : \"memory\"); }",
		"int f(){co_yield 3; co_return co_await other();}",
		"export module values; export int f(){return 1;}",
		"int module = 1; int import = 2; int requires = 3; int concept = 4;",
		"int f() { const char *s = \"a\" \"b\"; return (true ? 1 : 2); }",
		"int f(int x) { if (x) return 3; else return 2; }",
		"template<class T> T f(T x) { return x; }",
		"void f(int n) { L: switch(n) { case 1: break; default: goto L; } }",
		"int f() { try { throw 1; } catch (int x) { return x; } }",
		"void f() { int x = 2; x += 1; }",
		"int f(...); auto g(...) -> bool;",
		"template<class... T> struct Visitor : T... { using T::operator()...; };",
		"namespace X { int a; int b; } using X::a, X::b;",
		"inline __attribute__((always_inline)) int f() { return 1; }",
		"static __attribute__((hot)) inline __attribute__((used)) int x;",
		"static_assert(1); static_assert(true, \"a\" \"b\");",
		"void f() { if constexpr (int n = 1; true) { ++n; } }",
		"int f(int n) { switch (n += 1; n) { default: return n; } }",
		"__pragma(warning(push)) int f(){__pragma(warning(disable: 1111)) return 1;} __pragma(warning(pop))",
	} {
		antlrdifftest.Check(t, source, true, NewCPPLexer, NewCPPParser, (*CPPParser).TranslationUnit)
	}
	for _, source := range []string{
		"template<class T> concept C = requires(T a){ a+; };",
		"int f(int a) {return a <=> ;}",
		"template<class T> T f(T x) requires { return x; }",
		"int f() { return (1 + ); }",
		"int f(..., int x);",
		"static_assert(1,);",
		"using X::a,;",
		"inline __attribute__((hot) int f();",
		"void f(){if (int n=3;) {}}",
		"void f(){switch (;){}}",
		"void f() { switch (x) { case : } }",
		"__pragma(warning(push) int f();",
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

func TestCppCallGrammar(t *testing.T) {
	for _, src := range []string{
		"template<class A, class B> class Box {}; Box<A, B> item;",
		"namespace ns { struct T {}; } void f(ns::T t){ use(t); }",
		"int f(){ return apply(x)(1)+run().value; }",
		"using Fn = int(*)(int); int f(Fn fn){return fn(0);}",
		"void f(){ Box<A, Box<B, C>> x; x.send(factory(1)); }",
	} {
		antlrdifftest.Check(t, src, true, NewCPPLexer, NewCPPParser, (*CPPParser).TranslationUnit)
	}
	for _, src := range []string{
		"void f(){ run(,); }",
		"int f(){ return fun(a,); }",
		"void f(){ Box<A,> x; }",
	} {
		antlrdifftest.Check(t, src, false, NewCPPLexer, NewCPPParser, (*CPPParser).TranslationUnit)
	}
}

func TestCppPackGrammar(t *testing.T) {
	for _, src := range []string{
		"template<class... T> int add(T... args) {return (...+args);}",
		"template<class... T> int add(T... args) {return (args+...+0);}",
		"template<class... T> int add(T... args) {return (1+...+args);}",
		"class C {public: virtual void override(); void f() override;};",
		"struct override; struct X { virtual override final(int override); };",
		"class final {}; final get(final override) {return override;}",
		"int final(int x){return -(int)x;}",
		"char *addr(int &value){return &(char&)value;}",
		"int f(int *p){*p=3; return *p;}",
	} {
		antlrdifftest.Check(t, src, true, NewCPPLexer, NewCPPParser, (*CPPParser).TranslationUnit)
	}
	for _, src := range []string{
		"int f(){return (... + );}",
		"int f(int x){return (x ... + x);}",
		"int f(){return &(int);}",
	} {
		antlrdifftest.Check(t, src, false, NewCPPLexer, NewCPPParser, (*CPPParser).TranslationUnit)
	}
}

package rustparser

import (
	"testing"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	"github.com/yaklang/yaklang/common/yak/antlr4util/antlrdifftest"
)

func TestAdaptivePrediction(t *testing.T) {
	for _, source := range []string{
		"fn f(){ assert!(x(1, 2)); assert!(v[0]); x!(1) }",
		"fn f() { let g = |x: i32| x + 1; g(3); true }",
		"fn f<T>(x: a::b::C<T>) -> Option<Vec<T>> { None }",
		"fn f(x: Vec<u8>) -> Vec<u8> { x }",
		"fn g() { use a::b; foo(); 1; }",
		"fn f() -> Option<i32> { let x = 1; Some(x) }",
		"fn f(x: i32) -> bool { (x as i64) < 4 }",
		"fn f() { struct T; let x = foo::<T>(); }",
		"fn f() { std::println!(\"{}\", 1); m![a => b]; m! { 1 }; m!(1) }",
		"fn f() { let x = vec![1, 2]; let Some(n) = x.pop() else { return; }; drop(n); }",
		"fn f() { if let Some(x) = a { f(x); }; match b { Foo::Bar(x) => x, Foo::Baz => 0 } }",
		"fn f() { let g = |x| A::B(x.y); let v = g(1); S { v: v } }",
		"fn f(x: Box<dyn A<B> + 'a>) -> impl Foo + Bar { x }",
		"fn f(x: Box<dyn Fn(i32) + Send>, y: Box<dyn for<'a> Fn(&'a T) + Sync>) {}",
		"fn f() { if c { 1 } else { 2 } } fn g() { f(); if c { 1 } else { 2 }; }",
		"fn f() { if c { 1 } else if d { 2 } else { 3 }.f() }",
		"fn f() { #[attr] let x = 1; #[attr] m!{} #[attr] x }",
		"fn f() { macro_rules! m { () => {} } m!{}.f() }",
		"fn f() { let x = match y { A => f::<B, C>(|d,e| d), B => {} _ => () }; x }",
		"fn f() { let x = Error::Line { line: n, err: Box::new(self) }; x }",
		"#!/usr/bin/env rust-script\r\nfn f() {\r\n\tlet b = b\"hi\\\r\nthere\";\r\n\tlet x = (0.5f32, 1e2, 3.);\r\n\tconsume(x.0);\r\n}",
	} {
		antlrdifftest.Check(t, source, true, NewRustLexer, NewRustParser, (*RustParser).Crate)
	}
	for _, source := range []string{
		"fn f(x: Vec<) {}",
		"fn f() { let x = ; }",
	} {
		antlrdifftest.Check(t, source, false, NewRustLexer, NewRustParser, (*RustParser).Crate)
	}
}

func TestPredictionDispatch(t *testing.T) {
	want := [len(predictionDispatch)]uint8{
		157: predictStatement,
		164: predictExpressionStatement,
		178: predictExpression,
		183: predictExpressionOperator,
		184: predictExpressionLoop,
		190: predictMoreStatements,
		192: predictStatements,
		239: predictMatchArms,
		246: predictPatternAlternation,
		248: predictPattern,
		281: predictType,
		282: predictTypeNoBounds,
		318: predictPathInExpression,
		319: predictPathExprSegment,
		339: predictTypePathLoop,
		342: predictTypePathSegment,
	}
	for decision, code := range predictionDispatch {
		if code != want[decision] {
			t.Errorf("decision %d bound to %d, want %d", decision, code, want[decision])
		}
	}
}

func TestPredictionRuleEntry(t *testing.T) {
	for _, source := range []string{"F(i32)", "T<U>"} {
		antlrdifftest.Check(t, source, true, NewRustLexer, NewRustParser, (*RustParser).TypePathSegment)
	}
}

func TestPredictionCorpus(t *testing.T) {
	antlrdifftest.CheckCorpus(t, "Rust", NewRustLexer, NewRustParser, (*RustParser).Crate)
}

func BenchmarkPredictionCorpus(b *testing.B) {
	antlrdifftest.BenchmarkCorpus(b, "Rust", NewRustLexer, NewRustParser, (*RustParser).Crate)
}

func TestStatementBoundary(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   int
	}{
		{"f([x; 2]); }", RustParserSEMI},
		{"f([x; 2]) } ;", RustParserRCURLYBRACE},
		{"if x { g(); } } ;", RustParserRCURLYBRACE},
		{"x!({ [1; 2] });", RustParserSEMI},
		{"f([x);", 0},
	} {
		stream := antlr.NewCommonTokenStream(NewRustLexer(antlr.NewInputStream(tc.source)), antlr.TokenDefaultChannel)
		first := stream.LT(1)
		pos := stream.Index()
		cursor := antlr4util.NewPredictionCursor(stream, first)
		token := cursor.Next()
		if got := statementBoundary(cursor, token); got != tc.want || stream.Index() != pos {
			t.Errorf("source %q: boundary %d, want %d, position %d (was %d)", tc.source, got, tc.want, stream.Index(), pos)
		}
	}
}

func TestFastPredictionBinding(t *testing.T) {
	antlrdifftest.CheckFastPrediction(t, "fn f() -> i32 { let x = 1; x }", predictionDispatch[:], predictStatement, NewRustLexer, NewRustParser, (*RustParser).Crate)
}

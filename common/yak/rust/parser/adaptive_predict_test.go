package rustparser

import (
	"strings"
	"testing"

	"github.com/yaklang/antlr/v4"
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

func TestStatementSemicolon(t *testing.T) {
	for _, tc := range []struct {
		source string
		found  bool
	}{
		{"f([x; 2]); }", true},
		{"f([x; 2]) } ;", false},
		{"if x { g(); } } ;", false},
		{"x!({ [1; 2] });", true},
		{"f([x);", false},
		{"f(" + strings.Repeat("(", 25) + "1" + strings.Repeat(")", 25) + ");", false},
		{"f(" + strings.Repeat("a,", 96) + "b);", false},
	} {
		stream := antlr.NewCommonTokenStream(NewRustLexer(antlr.NewInputStream(tc.source)), antlr.TokenDefaultChannel)
		stream.LA(1)
		if hasStatementSemicolon(stream) {
			t.Fatal("predicted across the end of the token buffer")
		}
		stream.Fill()
		pos := stream.Index()
		if got := hasStatementSemicolon(stream); got != tc.found || stream.Index() != pos {
			t.Errorf("source %q: found %t, position %d (was %d)", tc.source, got, stream.Index(), pos)
		}
	}
}

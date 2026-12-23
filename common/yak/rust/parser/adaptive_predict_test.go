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
		"fn f() { _ = check(); _ = async move |x| x; let p = &raw mut a[0]; }",
		"fn f() { let raw=3; let p=&raw; let q = &raw const raw; }",
		"fn f() { match 2 { ..0 => 1, 0..3 => 2, 3.. => 3 } }",
		"fn f() { let p = [const { 1 }; 3]; let q = async || p; }",
		"fn f<T: Iterator<Item: Clone>, const N: usize = 2>() {}",
		"#[doc = concat!(\"a\", \"b\")] #[unsafe(no_mangle)] pub fn sample() {}",
		"fn f() -> Option<i32> { let x = 1; Some(x) }",
		"fn f(x: i32) -> bool { (x as i64) < 4 }",
		"fn f() { struct T; let x = foo::<T>(); }",
		"fn f() { std::println!(\"{}\", 1); m![a => b]; m! { 1 }; m!(1) }",
		"fn f() { let ok = matches!(&cmd, Command::Close { .. }); }",
		"fn f() { let ok = std::matches!(mode, Some(Mode::Attach { .. })); }",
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
		"fn f() { _ = ; }",
		"fn f() { let p = &other const x; }",
		"fn f() { let p = &raw const ; }",
		"fn f() { let c = async |v|; }",
		"fn f() { match 1 { 0..= => true, _ => false }; }",
	} {
		antlrdifftest.Check(t, source, false, NewRustLexer, NewRustParser, (*RustParser).Crate)
	}
}

func TestPredictionDispatch(t *testing.T) {
	want := [len(predictionDispatch)]uint8{
		166: predictStatement,
		172: predictExpressionStatement,
		187: predictExpression,
		192: predictExpressionOperator,
		193: predictExpressionLoop,
		200: predictMoreStatements,
		202: predictStatements,
		254: predictMatchArms,
		261: predictPatternAlternation,
		263: predictPattern,
		296: predictType,
		297: predictTypeNoBounds,
		337: predictPathInExpression,
		338: predictPathExprSegment,
		360: predictTypePathLoop,
		363: predictTypePathSegment,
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

func TestRuleEntryContextReuse(t *testing.T) {
	const source = "fn f() { let x = a + b * c; let y = x + 4; y }"
	parse := func(reuse bool, listener antlr.ParseTreeListener) string {
		lexer := NewRustLexer(antlr.NewInputStream(source))
		parser := NewRustParser(antlr.NewCommonTokenStream(lexer, antlr.TokenDefaultChannel))
		if reuse {
			parser.EnableRuleEntryContextReuse()
		}
		if listener != nil {
			parser.AddParseListener(listener)
		}
		tree := parser.Crate()
		return tree.ToStringTree(parser.GetRuleNames(), parser)
	}
	want := parse(false, nil)
	if got := parse(true, nil); got != want {
		t.Fatalf("reused entry contexts changed the tree:\n%s\n%s", want, got)
	}
	listener := &expressionEntryListener{entries: make(map[*ExpressionContext]antlr.Token)}
	if got := parse(true, listener); got != want {
		t.Fatalf("parse listener changed the tree:\n%s\n%s", want, got)
	}
	if len(listener.entries) < 3 || listener.reused {
		t.Fatalf("listener observed %d distinct expression entries, recycled entry: %t", len(listener.entries), listener.reused)
	}
	for ctx, start := range listener.entries {
		if start == nil || ctx.GetStart() != start {
			t.Fatal("expression entry start token changed after the listener was called")
		}
	}
}

type expressionEntryListener struct {
	antlr.BaseParseTreeListener
	entries map[*ExpressionContext]antlr.Token
	reused  bool
}

func (l *expressionEntryListener) EnterEveryRule(ctx antlr.ParserRuleContext) {
	if entry, ok := ctx.(*ExpressionContext); ok {
		if _, seen := l.entries[entry]; seen {
			l.reused = true
		}
		l.entries[entry] = entry.GetStart()
	}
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

package gol

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/antlr4util/antlrdifftest"
)

func TestAdaptivePrediction(t *testing.T) {
	for _, source := range []string{
		"package p\nvar x = 00089i + 0_8_9i\n",
		"package p\nvar x = 0X_A_B + 1_234 + 0b_0_1 + 0o_7\n",
		"package p\nfunc f(a []int, n int) int { if len(a) > n { return a[len(a)-1] }; return n }\n",
		"package p\nfunc f(t pkg.T) (pkg.T, error) { return t, nil }\n",
		"package p\nfunc f(x *pkg.T) int { y := 2; y++; return y }\n",
		"package p\nfunc f(ch chan int) { ch <- 3 }\n",
		"package p\nfunc f(x interface{}) { switch x.(type) { case int: return } }\n",
		"package p\nfunc f[T any](x []T) T { return x[0] }\n",
		"package p\nvar x = (T).M\n",
		"package p\nfunc f(ok bool) { if ok { g() }; if x == y { return }; if pkg.ok { return } }\n",
		"package p\nfunc f() { if x := T{}; x.ok { return }; if T{}.ok { g() } }\n",
		"package p\nfunc f() { if T{} { g() }; for range T{} { g() }; switch T{} { default: g() } }\n",
		"package p\nfunc f() { for x := T{}; x.ok; x = T{} { g() } }\n",
		"package p\nfunc f() { switch x := T{}; x { default: g() }; if pkg.T{ok: true}.ok { g() } }\n",
		"package p\nfunc f() { Loop: for running { break Loop }; Empty: }\n",
		"package p\nfunc f() { g(h()); pkg.F(g()); channel() <- g(); x()[0] = y; if a<<b != c&^d { pkg.F() } }\n",
	} {
		antlrdifftest.Check(t, source, true, NewGoLexer, NewGoParser, (*GoParser).SourceFile)
	}
	for _, source := range []string{
		"package p\nvar x = 00089\n",
		"package p\nvar x = 0__89i\n",
		"package p\nfunc f(x *pkg.) {}\n",
		"package p\nfunc f() { x := ; y++ }\n",
	} {
		antlrdifftest.Check(t, source, false, NewGoLexer, NewGoParser, (*GoParser).SourceFile)
	}
}

func TestPredictionRuleEntry(t *testing.T) {
	for _, source := range []string{"pkg.T", "pkg . T"} {
		antlrdifftest.Check(t, source, true, NewGoLexer, NewGoParser, (*GoParser).TypeName)
	}
}

func TestPredictionCorpus(t *testing.T) {
	antlrdifftest.CheckCorpus(t, "Go", NewGoLexer, NewGoParser, (*GoParser).SourceFile)
}

func BenchmarkPredictionCorpus(b *testing.B) {
	antlrdifftest.BenchmarkCorpus(b, "Go", NewGoLexer, NewGoParser, (*GoParser).SourceFile)
}

func TestFastPredictionBinding(t *testing.T) {
	antlrdifftest.CheckFastPrediction(t, "package p\nfunc f() int { x := 1; return x }\n", predictionDispatch, predictStatement, NewGoLexer, NewGoParser, (*GoParser).SourceFile)
}

package gol

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/antlr4util/antlrdifftest"
)

func TestAdaptivePrediction(t *testing.T) {
	for _, source := range []string{
		"package p\nfunc f(a []int, n int) int { if len(a) > n { return a[len(a)-1] }; return n }\n",
		"package p\nfunc f(t pkg.T) (pkg.T, error) { return t, nil }\n",
		"package p\nfunc f(x *pkg.T) int { y := 2; y++; return y }\n",
		"package p\nfunc f(ch chan int) { ch <- 3 }\n",
		"package p\nfunc f(x interface{}) { switch x.(type) { case int: return } }\n",
		"package p\nfunc f[T any](x []T) T { return x[0] }\n",
		"package p\nvar x = (T).M\n",
	} {
		antlrdifftest.Check(t, source, true, NewGoLexer, NewGoParser, (*GoParser).SourceFile)
	}
	for _, source := range []string{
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

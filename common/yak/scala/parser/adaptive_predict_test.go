package scalaparser

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/antlr4util/antlrdifftest"
)

func TestAdaptivePrediction(t *testing.T) {
	for _, source := range []string{
		"object Test { class A; val f = (1, 2) }",
		"case class Pair(x: Int, y: Int)",
		"object A { def f(x: Int): Int = x }",
		"class C(val x: Int) { def g: Int = x }",
		"class B extends A\nobject X { val r = (2, 3) }",
		"object O:\n  def add(x: Int) = x + 1\n",
		"class Empty\nobject Empty",
	} {
		antlrdifftest.Check(t, source, true, NewScalaLexer, NewScalaParser, (*ScalaParser).CompilationUnit)
	}
	for _, source := range []string{
		"object A { def f( }",
		"class B extends { val x = ",
	} {
		antlrdifftest.Check(t, source, false, NewScalaLexer, NewScalaParser, (*ScalaParser).CompilationUnit)
	}
}

func TestPredictionRuleEntry(t *testing.T) {
	for _, source := range []string{"C(val x: Int) {}", "C extends A {}"} {
		antlrdifftest.Check(t, source, true, NewScalaLexer, NewScalaParser, (*ScalaParser).ClassDef)
	}
}

func TestPredictionCorpus(t *testing.T) {
	antlrdifftest.CheckCorpus(t, "Scala", NewScalaLexer, NewScalaParser, (*ScalaParser).CompilationUnit)
}

func BenchmarkPredictionCorpus(b *testing.B) {
	antlrdifftest.BenchmarkCorpus(b, "Scala", NewScalaLexer, NewScalaParser, (*ScalaParser).CompilationUnit)
}

func TestFastPredictionBinding(t *testing.T) {
	antlrdifftest.CheckFastPrediction(t, "object A { def f(x: Int): Int = x }", predictionDispatch, predictObjectDef, NewScalaLexer, NewScalaParser, (*ScalaParser).CompilationUnit)
}

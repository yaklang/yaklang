package kotlinparser

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/antlr4util/antlrdifftest"
)

func TestAdaptivePrediction(t *testing.T) {
	for _, source := range []string{
		"class A {\nfun f() = 3\n}\n",
		"object A {\n val x = object { val y = 1 }\n}\n",
		"package p\nclass A { private val x = 1\n fun f() = x\n}\n",
		"object Singleton { val x = 2 }\n",
		"enum class E { A, B; fun f() = 1 }\n",
		"class Empty {}\nfun f() { class Nested { val x = 1 } }\n",
		"class A\n{\n protected var x = 1\n}\n",
		"enum class E { fun Entry }\n",
	} {
		antlrdifftest.Check(t, source, true, NewKotlinLexer, NewKotlinParser, (*KotlinParser).KotlinFile)
	}
	for _, source := range []string{
		"class A { private val x = }\n",
		"object S { fun f( }\n",
	} {
		antlrdifftest.Check(t, source, false, NewKotlinLexer, NewKotlinParser, (*KotlinParser).KotlinFile)
	}
}

func TestPredictionRuleEntry(t *testing.T) {
	for _, source := range []string{"class A { val x = 1 }", "enum class E { A, B }"} {
		antlrdifftest.Check(t, source, true, NewKotlinLexer, NewKotlinParser, (*KotlinParser).ClassDeclaration)
	}
}

func TestPredictionCorpus(t *testing.T) {
	antlrdifftest.CheckCorpus(t, "Kotlin", NewKotlinLexer, NewKotlinParser, (*KotlinParser).KotlinFile)
}

func BenchmarkPredictionCorpus(b *testing.B) {
	antlrdifftest.BenchmarkCorpus(b, "Kotlin", NewKotlinLexer, NewKotlinParser, (*KotlinParser).KotlinFile)
}

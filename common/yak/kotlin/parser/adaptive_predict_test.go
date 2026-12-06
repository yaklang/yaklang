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
		"@file:OptIn(OkHttpInternalApi::class)\npackage p\nval ref = Foo::bar\n",
		"@pkg.Marker<List<String>>()\n@Flag\nclass Example",
		"fun f() { a.b[i] = c\na[i].b = c\na.b += c\na().b.c = d\n }",
		"fun f() { val x = a\n  ?.b\n  .c()\n\n  val y = (x + 1).toString()\n  print(y)\n }",
		"fun f() { if (a) { f() } else return\n for (x in f()) { g(x) }\n when (f()) { else -> g() }\n }",
		"fun f() { f<Int>(1) { x -> x }\n f() label@ { 1 }\n }",
		"val Foo.property: Int\n get() = 1\nvar value = 1\n private set\n",
		"fun f(x: A) = object : A by x { override fun run() {} }",
		"val ref = Foo.Bar::member\nval result = Foo::member().x\n",
		"fun f(x: @Marker () -> Unit) { x() }",
		"fun f() { val x = a\n  (b)\n  val y = a\n  [0]\n }",
		"fun f() { (if (c) a else b).prop = 1\n a\n ?.b[0] = value\n f(a = 1) }",
		"fun f() { if (c) x = 1 else x = 2\n fun String.() {}\n fun String.named() {} }",
		"fun f() { while (c) { f { x -> x } }\n while (c) { x -> x }\n if (c) { f() }.x() }",
		"fun f() { return()\n return call(1)\n return call(2)\n { value } }",
		"fun f() { @Mark\n var value = 1\n private set\n @Mark\n val next = 2\n f(\n \"${if (c) \"${x}\" else y}\"\n ) }",
		"fun f() { class A\n { x -> x }\n class B { ; }\n class C {} }",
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

func TestPredictionDispatch(t *testing.T) {
	want := [len(predictionDispatch)]uint8{
		32:  predictClassBody,
		106: predictFunctionBody,
		131: predictObjectBody,
		146: predictPropertyReceiver,
		157: predictPropertyAccessorNL,
		166: predictPropertyAccessors,
		196: predictSetter,
		271: predictStatement,
		307: predictPostfixLoop,
		308: predictPostfix,
		323: predictCallSuffix,
		352: predictPrimary,
		411: predictControlBody,
		493: predictModifiersLoop,
		498: predictAnnotationNL,
		507: predictUnescapedAnnotation,
	}
	for decision, code := range predictionDispatch {
		if code != want[decision] {
			t.Errorf("decision %d bound to %d, want %d", decision, code, want[decision])
		}
	}
}

func TestPredictionRuleEntry(t *testing.T) {
	for _, source := range []string{"class A { val x = 1 }", "enum class E { A, B }"} {
		antlrdifftest.Check(t, source, true, NewKotlinLexer, NewKotlinParser, (*KotlinParser).ClassDeclaration)
	}
	for _, source := range []string{"a.b", "a.b[i]", "a().b.c"} {
		antlrdifftest.Check(t, source, true, NewKotlinLexer, NewKotlinParser, (*KotlinParser).DirectlyAssignableExpression)
	}
}

func TestPredictionCorpus(t *testing.T) {
	antlrdifftest.CheckCorpus(t, "Kotlin", NewKotlinLexer, NewKotlinParser, (*KotlinParser).KotlinFile)
}

func TestPredictionScriptCorpus(t *testing.T) {
	antlrdifftest.CheckCorpus(t, "KotlinScript", NewKotlinLexer, NewKotlinParser, (*KotlinParser).Script)
}

func BenchmarkPredictionCorpus(b *testing.B) {
	antlrdifftest.BenchmarkCorpus(b, "Kotlin", NewKotlinLexer, NewKotlinParser, (*KotlinParser).KotlinFile)
}

func TestFastPredictionBinding(t *testing.T) {
	antlrdifftest.CheckFastPrediction(t, "class A {\nfun f() = 3\n}\n", predictionDispatch[:], predictFunctionBody, NewKotlinLexer, NewKotlinParser, (*KotlinParser).KotlinFile)
}

package kotlinparser

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/antlr4util/antlrdifftest"
)

func TestAdaptivePrediction(t *testing.T) {
	for _, source := range []string{
		"fun f(item:Pair<Int,Int>){val [first,_]=item; (val out=second)=item}",
		"fun f(p:Point){ [val k, var v] = p }",
		"fun run(items:List<Pair<Int,Int>>){for([_,v] in items) consume(v)}",
		"fun f()=context(C(1)){run { [a,b], c -> a+c }}",
		"context(a: A, b: B) fun use(x:Int)=a.value + x",
		"context(@First a:A) companion fun String.read()=a.value",
		"interface Writer{fun emit(r:Request)}",
		"class Local{companion { fun f()=1 }}",
		"fun g()=(context(c:Container) fun(n:Int)=c.x+n)(2)",
		"class Context{fun context(context:Int)=context}",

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
		"fun f(){val [x,y)=a}",
		"fun f(){(val x=)=a}",
		"context(x:) fun f(){}",
		"context(,) fun g(){}",

		"object S { fun f( }\n",
	} {
		antlrdifftest.Check(t, source, false, NewKotlinLexer, NewKotlinParser, (*KotlinParser).KotlinFile)
	}
}

func TestPredictionDispatch(t *testing.T) {
	want := [len(predictionDispatch)]uint8{
		32:  predictClassBody,
		119: predictFunctionBody,
		144: predictObjectBody,
		160: predictPropertyReceiver,
		171: predictPropertyAccessorNL,
		180: predictPropertyAccessors,
		253: predictSetter,
		347: predictStatement,
		383: predictPostfixLoop,
		384: predictPostfix,
		401: predictCallSuffix,
		430: predictPrimary,
		502: predictControlBody,
		587: predictModifiersLoop,
		592: predictAnnotationNL,
		601: predictUnescapedAnnotation,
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

func TestKotlinFunctionTypesAndGuards(t *testing.T) {
	for _, source := range []string{
		"class Foo private constructor()",
		"fun f(x:Int)=x as Any as Int",
		"fun f(x:Int)=x as? Any as? Int",
		"fun f(x: context(Unit) (Int) -> Int) = Unit",
		"class A : suspend () -> Unit {override suspend fun invoke() {}}",
		"fun interface C<T>: suspend (T) -> Unit",
		"fun foo(x: Any) = when(x) {is String if x.isNotEmpty() -> x; else -> \"\"}",
		"fun foo(x:Int) = when(val value = x) { 1 if true -> value; else -> 0 }",
		"fun foo(x:Int) = when(val value = x) { 1 if false -> value; else -> 0 }",
		"class C; companion fun C.value() = 1",
		"class C; companion val C.value: Int get() = 1",
		"val field: Int = 1\nval copy: Number\n    field = field",
		"fun f(): (Int)->Int = fun(n) = n+1",
		"fun f(): (Int, Int)->Int = fun(a: Int, b,) = b",
		"typealias Pick = (first: Int, second: Int,) -> Int",
		"fun f(xs:IntArray):Int=xs[0,]",
		"fun f() {try {throw Exception()} catch(ex:Exception,) {}}",
		"var p:Int=2\nset(value:Int,){field=value}",
		"fun f(x:Int):Int {val i: Int\n i=x\n return i}",
		"fun f(x:Int):Int {val field: Int\n field=x\n return field}",
		"fun f(x:Int):Int {val t:Int=x\n return when(val t=2){else->t}}",
		"fun f(x:Int):Int {val t:Int=x\n when(val t=2){else->t}\n return t}",
		"fun f(enabled:Boolean) = when(1) { 1 if enabled -> 4; else -> 2 }",
		"fun f(x:Int)=when(val value=x){else->value}",
		"fun f(x:Int)=when(1){1,2,->x;else->2}",
		"fun f(g: context(Unit, Int) String.(Int)->String) = Unit",
		"fun f(x:String)=x.length",
		"class C { companion object { fun f() = 1 } }",
		"typealias Id = (Int,) -> Int",
		"typealias F = (Int,)\n ->\n Int",
		"fun foo(x:Int) = when(x){ 1, -> 2; else -> 0 }",
		"fun foo() = fun(x: Int, y: Int) = x",
	} {
		antlrdifftest.Check(t, source, true, NewKotlinLexer, NewKotlinParser, (*KotlinParser).KotlinFile)
	}
	for _, source := range []string{
		"fun f(x:Int) = when(x) { 2 if -> 1; else -> 0 }",
		"fun f(x:Int) = when(x) { else if -> 1 }",
		"fun f(x:Int) = x as Any as",
		"fun f(xs:IntArray)=xs[,]",
		"typealias Pick = (Int,, Int) -> Int",
		"fun f()=fun(item:) = item",
		"fun f(item)=item",
		"fun f(g: context() ()->Unit)=Unit",
		"val x: Int\n  foo = 3",
		"val a: Number\nfield = ",
	} {
		antlrdifftest.Check(t, source, false, NewKotlinLexer, NewKotlinParser, (*KotlinParser).KotlinFile)
	}
}

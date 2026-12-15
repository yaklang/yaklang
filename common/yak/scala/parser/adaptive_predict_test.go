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
		"object Module { def f: Int = 3; };",
		"trait Box { type Item }; type IntBox = Box { type Item = Int }",
		"type Choice =\n  1 | 2 | 3\n",
		"object M { type Out[A] = Box { type Item = A }; val n = 3; }",
	} {
		antlrdifftest.Check(t, source, true, NewScalaLexer, NewScalaParser, (*ScalaParser).CompilationUnit)
	}
	for _, source := range []string{
		"object A { def f( }",
		"class B extends { val x = ",
		"type Box = Foo { type Item = }",
		"object Incomplete { val n = ; }",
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

// Exercise both prediction paths at the boundaries where an indent may
// introduce a block or merely continue a signature or expression.
func TestScalaLayoutAndIdentifiers(t *testing.T) {
	for _, source := range []string{
		`import scala.language.future
import p.{a as _, *}
object A { type Joined = Left & Right
type Items = List[?]
class Combined extends Left with Right }`,
		`import my.language.future
object A { type Joined = T with U }`,
		`object A { val mode="import scala.language.future"
type Items = List[_] }`,
		`import java.nio.file.{Path => _, _}
object A { type Joined = Left with Right }`,
		`object A { def read[T]: T = macro Impl.read[T] }`,
		`object A { val Seq(x, tail @ _*) = Seq(1,2,3) }`,
		`object A { val List(_, rest*) = List(1,2,3) }`,
		`object A { val f = {x:Int => {y:Int => x}} }`,
		`object A { val v = x match { case z: T with U
 if p(z) &&
 q(z) => z
 case _ => 0 } }`,
		`object A { val v = s"x=${call(
 a, b
 )}" }`,
		"object A {\n  def f(n: Int):\n    Int = n + 1\n}",
		"object A {\n  def f(n: Int):\n    Int =\n      n + 1\n  def g = f(2)\n}",
		"object A {\n  class B {\n    def n =\n      1\n  }\n}\ntrait End {}",
		"object A { def id[A](a: A)\n  (implicit n: Int) = a }",
		"object A { def add(a:Int)\n  (b:Int) = a+b }",
		"object A { def f(xs: List[Int]) = for { x <- xs }\n  println(x) }",
		"object A:\n  def f(xs: List[Int]) =\n    for { x <- xs; y <- List(x) }\n      println(y)\n",
		"object A { def f(n: Int) = n match\ncase 0 => false\ncase _ => true\n}",
		"object A:\n  def n =\n      5\n    + 2\n",
		"enum Colour\n{\n  case Red, Green\n}",
		"object A { def f(n: Int) = n match { case (x: Int): Int => x } }",
		"object A { def f(x: Any) = x match { case _ @ Some(y) => y; case _ => 0 } }",
		"object A { def f(x: Seq[Int]) = List(x: _*) }",
		"object A { def id[T](t: T) = t; val g = id[Int] _ }",
		"object A { val end = 5; val value = end }",
		"trait A { type E }; trait B extends A { type U = super.E }",
		"object A { val text = \"\"\"q\"\"\"\"; val more = \"\"\"\"quote\"\"\"\" }",
		"object A { val 𐐀 = 1; val 值 = 2 }",
		"object A { val 😈 = 1 }",
		"object A { def even_?(x: Int): Boolean = x % 2 == 0 }",
		"object A { val erased = 2; def id(erased: Int) = erased }",
		"object A { def f(n: Int):\n    Int = n + 1 }",
		"object A {\n  def g(x:Int) = {\n    val t =\n      x+1\n    t\n  }\n  def f(v: Int) = g(v)\n}",
		"import scala.language.experimental.erasedDefinitions\nobject A { def g(erased n: Int) = 0 }",
		"import scala.language.experimental.captureChecking\nobject A { type X = Reader^{io} }",
		"object Container {\n import scala.language.experimental.erasedDefinitions\n def f(erased x: Int) = 1\n}",
		"import scala.language.experimental.{erasedDefinitions, namedTypeArguments}\nobject O { def f(erased n: Int) = 1 }",
		"object A { val Ⅳ = 4 }",
		"object A { val a１ = 1 }",
		"object A { val é = 1 }",
		"object A { val ǅ = 1; val ʰa = 2 }",
		"object A { val xs = List(1,2); val 计算 = xs.sum }",
		"object A { val z = \"\"\"alpha\"\"\"\"\"; val b = \"\"\"a\nb\"\"\" }",
		"import language.experimental.namedTypeArguments\nobject A { def f[T](x:T) = x; val g = f[T = Int](2) }",
		"object A { def f[T](x:T) = x; val g = f[T = Int](2) }",
		"object A { val 首项 = 2; val 𐐀 = 1; val 变量 = 首项 * 𐐀 }",
		"object A { val α = 3; val ζ = α + 1 }",
		"object A { val 👌 = 3 }",
		"object A { val aá = 1 }",
	} {
		antlrdifftest.Check(t, source, true, NewScalaLexer, NewScalaParser, (*ScalaParser).CompilationUnit)
	}
	for _, source := range []string{
		"import scala.language.`future`\nobject A { type Joined = T with U }",
		"import scala.language.future\nimport p.{a => b}",
		"import language.{future}\nobject A { type Items = List[_] }",
		"object A { import scala.language.future }",
		"import language.future\nimport language.future",
		`object A { val Seq(x, tail @ _+) = Seq(1,2) }`,
		`object A { type Joined = T with }`,
		`object A { val a = s"text
without a splice" }`,
		"object A { def f(n: Int):\n  = n + 1 }",
		"object A { val y = \"\"\"unterminated\"\" }",
		"object A { def f(xs: List[Int]) = for { x <- xs }\n }",
		"object A { def f(xs: List[Int]) = List(xs: _+) }",
		"object A { def f(n: Int) = n match { case _ @ => 1 } }",
		"object A { def f(x: Int)\n (y:) = x }",
		"object A { def f(n: Int) = { n + 1 }",
		"object A { type T = List[Elem = ] }",
		"object A { val x = 12\n  def f() =\n  }",
		"object A { def g(erased n: Int) = 0 }",
		"object A { type X = Map[K = Int, V = Int] }",
		"object A { type X = Reader^{io} }",
		"object A { val msg = \"import language.experimental.erasedDefinitions\"; def f(erased x:Int) = 2 }",
		"object A { /* import language.experimental.erasedDefinitions */ def f(erased x: Int) = 1 }",
		"object A { def f(erased x: Int) = 1 }\nimport language.experimental.erasedDefinitions",
		"object A {\n import scala.language.experimental.erasedDefinitions\n def f(erased n: Int) = 1 \n}\nobject B { def g(erased n: Int) = 2 }",
		"object A { val 1数 = 1 }",
		"object A { type X = Reader^{this} }",
		"import language.experimental.namedTypeArguments\nobject A { type Foo = Either[Left = String, Right = Int] }",
		"object A { val ← = 1 }",
	} {
		antlrdifftest.Check(t, source, false, NewScalaLexer, NewScalaParser, (*ScalaParser).CompilationUnit)
	}
}

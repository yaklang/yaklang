package jvm_test

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestScalaPatternFlow(t *testing.T) {
	const helpers = `object Tools {
  case class Pair(left:Int,right:Int)
  def first(v:Pair)=v match {case Pair(x,_)=>x}
  def forward(v:List[Int]):List[Int]=v
  def pick(x:Int, y:Int):Int=x
  def tail(v:List[Int]):Seq[Int]={val List(x,rest*)=v;rest}
 }`
	for _, test := range []struct{ name, setup, expr string }{
		{"scala2 tail", "val Seq(x,rest @ _*)=Seq(b,a,b)", "rest(0)"},
		{"scala3 tail", "val List(_,xs*)=List(b,a,b)", "xs.head"},
		{"nested sequence", "val Vector((_,x),y)=Vector((b,a),(b,b))", "x"},
		{"updated array", "val items=Array(b,b);items(1)=a;val Array(_,rest*)=items;items(1)=b", "rest.head"},
		{"cons", "val _ :: x :: tail = b :: a :: b :: Nil", "x"},
		{"cons order", "val List(x,y)=a :: b :: Nil", "x"},
		{"return tail", "", "Tools.tail(List(b,a,b))(0)"},
		{"tail head", "val v=Tools.tail(List(b,a,b))", "v.head"},
		{"two calls", "val other=Tools.tail(List(a,b,a))", "Tools.tail(List(b,a,b))(0)"},
		{"identity", "", "Tools.forward(List(b,a))(1)"},
		{"alias", "val v=Tools.Pair(b,a)", "v match {case t @ Tools.Pair(_,_)=>t.right}"},
		{"record", "", "Tools.first(Tools.Pair(a,b))"},
		{"destructure", "val Tools.Pair(x,y)=Tools.Pair(b,a)", "y"},
		{"typed arm", "val v:Any=List(a,b)", "v match {case List(x:Long,_)=>b;case List(x:Int,_)=>x;case _=>b}"},
		{"list length", "val v=List(b,a)", "v match {case Nil=>b;case x :: Nil=>b;case _ :: y :: Nil=>y;case _=>b}"},
		{"empty", "val v=List.empty[Int]", "v match {case _ :: _=>b;case Nil=>a}"},
		{"distinct sequences", "val v:Any=Vector(b,a)", "v match {case List(_,_)=>b;case Vector(_,x:Int)=>x;case _=>b}"},
		{"qualified companion", "val v=scala.collection.immutable.List.apply(a,b)", "v.head"},
		{"tuple companion", "val v=(a,b)", "v match {case Tuple2(x,y)=>x}"},
		{"nested tuple", "", "(b,(a,b)) match { case (_, (x,y)) => x }"},
		{"sequence match", "", "List(b,a,b) match {case _ :: head :: xs => head;case _=>b}"},
		{"guard", "", "(1,a) match {case (tag,x)\n if tag==1 &&\n (tag<2) => x;case _=>b}"},
		{"guard scope", "", "(2,b) match {case (tag,a) if tag==1 => a;case _=>a}"},
		{"literal arm", "", "Array(2,a) match {case Array(1,_) => b;case Array(_,p)=>p;case _=>b}"},
		{"arity", "", "Vector(a,b) match {case Vector(_) => b;case Vector(x,_)=>x;case _=>b}"},
		{"typed closure", "val f = {x:Int => {y:Int => x}}", "f(a)(b)"},
		{"typed parameter", "val f = {x:Int => {y:Int => y}}", "f(b)(a)"},
		{"interpolate", "", `s"$$b=$a"`},
		{"unicode", "val 变量=a", `raw"β𝜋=$变量"`},
		{"nested", "", `s"m=${s"$a"}"`},
		{"unit", "", `s"${}-${a}-${  }"`},
		{"local", "val n=b", `s"${val n=a; n}"`},
		{"multiline", "", `s"result=${Tools.pick(
 a, b
 )}"`},
		{"import selector", "import Local.{ignore => _, first => select}", "select(a,b)"},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", test.name, want), func(t *testing.T) {
				init := "val a=origin();val b=7"
				if !want {
					init = "val a=7;val b=origin()"
				}
				code := `object Main {
 object Local {def first(x:Int,y:Int)=x;def ignore(x:Int)=x}
 def origin():Int=11
 def observe(x:Any):Any=x
 def run():Any={
 ` + init + "\n" + test.setup + "\nobserve(" + test.expr + ")\n}\n}\n"
				flow.CheckFiles(t, ssaconfig.SCALA, map[string]string{"Main.scala": code, "Tools.scala": helpers}, want, flow.Backward, flow.Forward)
			})
		}
	}
}

func TestScalaMacroIncomplete(t *testing.T) {
	// Expansion requires executing compiler plugins. Keep the declaration
	// and a visible call while reporting the missing semantics after reload.
	const src = `object A {
 def read[T]:T=macro Impl.read[T]
 def run():Int=read[Int]
 }`
	name := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), name)
	defer ssaapi.ProgramCache.Remove(name)
	check := func(p *ssaapi.Program) {
		d := p.Program.CompileDiagnostics()
		require.Positive(t, d.UnsupportedFeatures, "%+v", d)
		r, err := p.SyntaxFlowWithError("read as $decl")
		require.NoError(t, err)
		require.NotEmpty(t, r.GetValues("decl"))
		require.True(t, r.IsIncomplete())
	}
	for _, memory := range []bool{true, false} {
		p, err := ssaapi.Parse(src, ssaapi.WithLanguage(ssaconfig.SCALA), ssaapi.WithMemory(memory), ssaapi.WithEnableCache(false), ssaapi.WithProgramName(name), ssaapi.WithIgnoreSyntaxError(false))
		require.NoError(t, err)
		check(p)
		p.Close()
	}
	ssaapi.ProgramCache.Remove(name)
	p, err := ssaapi.FromDatabase(name)
	require.NoError(t, err)
	defer p.Close()
	check(p)
}

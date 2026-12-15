package ssaapi_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestScalaObjectFlow(t *testing.T) {
	// Put the entry in the first directory and force separate batches.
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MIN_FILES", "1")
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MIN_BYTES", "1")
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MAX_FILES", "1")
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MIN_UNITS", "1")
	t.Run("cyclic declarations", func(t *testing.T) {
		checkObservedFiles(t, ssaconfig.SCALA, map[string]string{
			"a/Main.scala": `package sample
object Main { def observe(x:Int):Unit=(); def run():Unit=observe(First.read()) }`,
			"b/First.scala": `package sample
object First { def read():Int=Last.read() }`,
			"c/Last.scala": `package sample
object Last { def read():Int=origin(); def origin():Int=8; def again():Unit=Main.run() }`,
		}, true, observedFlowQuery, forwardObservedQuery)
	})
	t.Run("default initializer across batches", func(t *testing.T) {
		checkObservedFiles(t, ssaconfig.SCALA, map[string]string{
			"a/Main.scala": `package sample
object Main { def observe(x:Int):Unit=(); def run():Unit=observe(Record().data) }`,
			"a/Input.scala": `package sample
object Input { def origin():Int=8; def value():Int=origin() }`,
			"b/Record.scala": `package sample
case class Record(data:Int=Input.value())`,
		}, true, observedFlowQuery, forwardObservedQuery)
	})
	const src = `package demo
object A {
 def origin():Int=7
 def value():Int=origin()
 def choose(first:Int,second:Int):Int=first
 def curried(first:Int)(second:Int):Int=first
 def pick(a:Int,b:Int):Int=b
 def pick(a:Int):Int=a
 private def hidden():Int=value()
}`
	const alt = `package demo
object B {def value():Int=0}`
	for _, tc := range []struct {
		name, imports, body string
		want                bool
	}{
		{"same package", "", "observe(A.value())", true},
		{"different object", "", "observe(B.value())", false},
		{"explicit root", "", "observe(_root_.demo.A.value())", true},
		{"qualified alias", "import demo.{A as Source,B as Other}", "observe(Source.value())", true},
		{"direct", "import demo.A.value", "observe(value())", true},
		{"local import", "import demo.B.value", "import demo.A.value;observe(value())", true},
		{"local shadow", "import demo.A.value", "def value():Int=9;observe(value())", false},
		{"wildcard", "import demo.A.*", "observe(value())", true},
		{"renamed", "import demo.A.{value as get, *}", "observe(get())", true},
		{"hidden by rename", "import demo.A.{value as get, *}", "observe(value())", false},
		{"ambiguous wildcard", "import demo.A.*\nimport demo.B.*", "observe(value())", false},
		{"private", "", "observe(A.hidden())", false},
		{"named", "", "observe(A.choose(second=1,first=A.value()))", true},
		{"unused named", "", "observe(A.choose(second=A.value(),first=1))", false},
		{"curried", "", "observe(A.curried(8)(A.value()))", false},
		{"arity", "", "observe(A.pick(A.value()))", true},
		{"overloaded", "", "observe(A.pick(A.value(),0))", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pkg := "demo"
			if tc.imports != "" {
				pkg = "client"
			}
			program := "package " + pkg + "\n" + tc.imports + "\nobject Use {def observe(x:Int):Unit=();def run():Unit={" + tc.body + "}}"
			checkObservedFiles(t, ssaconfig.SCALA, map[string]string{"a/Use.scala": program, "z/A.scala": src, "z/B.scala": alt}, tc.want, observedFlowQuery, forwardObservedQuery)
		})
	}
}

func TestScalaInstanceFlow(t *testing.T) {
	const decl = `package model
class Box(var a:Int,var b:Int=10)
case class Pair(a:Int,b:Int)
object Pair {def apply(x:Int):Pair=new Pair(0,x)}
class Curried(val a:Int)(val b:Int=a)`
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"construct", "observe(new Box(origin()).a)", true},
		{"default", "observe(new Box(origin()).b)", false},
		{"later default", "observe(new Curried(origin())().b)", true},
		{"named", "observe(new Box(b=origin(),a=1).b)", true},
		{"field selection", "observe(new Box(b=origin(),a=1).a)", false},
		{"alias", "val v=new Box(0);val w=v;w.a=origin();observe(v.a)", true},
		{"overwritten", "val v=new Box(origin());val w=v;w.a=10;observe(v.a)", false},
		{"different instances", "val v=new Box(origin());val w=new Box(0);observe(w.a)", false},
		{"swap", "val v=new Box(origin());val temp=v.a;v.a=v.b;v.b=temp;observe(v.b)", true},
		{"swap other", "val v=new Box(origin());val temp=v.a;v.a=v.b;v.b=temp;observe(v.a)", false},
		{"case class", "observe(Pair(origin(),7).a)", true},
		{"explicit apply", "observe(Pair(origin()).b)", true},
		{"other returned field", "observe(Pair(origin()).a)", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			program := strings.Replace(`package client
import model.*
object Main {
 def origin():Int=1
 def observe(v:Int):Unit=()
 def run():Unit={BODY}
}`, "BODY", tc.body, 1)
			checkObservedFiles(t, ssaconfig.SCALA, map[string]string{"model/Data.scala": decl, "client/Main.scala": program}, tc.want, observedFlowQuery, forwardObservedQuery)
		})
	}
}

func TestScalaLexicalFlow(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"block value", "val a=10; val b={val a=origin();a};observe(b)", true},
		{"block shadow", "val a=10; val b={val a=origin();a};observe(a)", false},
		{"captured", "val a=origin();val f=(b:Int)=>a+b;observe(f(1))", true},
		{"lambda argument", "val a=origin();val f=(a:Int)=>a+1;observe(f(2))", false},
		{"two arguments", "val f=(a:Int,b:Int)=>b;observe(f(origin(),0))", false},
		{"tuple", "val t=(1,origin());observe(t._2)", true},
		{"typed tuple", "val (a:Int,b:Int)=(1,origin());observe(a)", false},
		{"nested tuple", "val (_,(_,b))=(0,(1,origin()));observe(b)", true},
		{"yield", "val xs=for(v <- Option(origin())) yield v+1;observe(xs.getOrElse(0))", true},
		{"yield constant", "val xs=for(v <- List(origin())) yield 1;observe(xs.head)", false},
		{"multiple generators", "val xs=for(a <- List(1); b <- List(origin())) yield b;observe(xs.head)", true},
		{"previous generator", "val xs=for(a <- List(1); b <- List(origin())) yield a;observe(xs.head)", false},
		{"outer input", "val xs=for(a <- Vector(origin()); b <- Vector(1); c <- Vector(2)) yield a;observe(xs.head)", true},
		{"binding", "val xs=for(a <- Some(origin()); b=a+1) yield b;observe(xs.get)", true},
		{"yield tuple", "val xs=for(v <- List(origin())) yield (v,1);observe(xs.head._1)", true},
		{"other tuple slot", "val xs=for(v <- List(origin())) yield (v,1);observe(xs.head._2)", false},
		{"filtered", "val xs=for(v <- Some(origin()) if false) yield v;observe(xs.getOrElse(0))", false},
		{"empty", "val xs=for(v <- Option(null)) yield 1;observe(xs.getOrElse(origin()))", true},
		{"not empty", "val xs=for(a <- Some(1); b <- Some(2) if true) yield b;observe(xs.getOrElse(origin()))", false},
		{"unknown filter", "val xs=for(v <- Some(1) if flag) yield v;observe(xs.getOrElse(origin()))", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			program := strings.Replace(`object Main {
 def origin():Int=7
 def observe(v:Int):Unit=()
 def run(flag:Boolean):Unit={BODY}
}`, "BODY", tc.body, 1)
			checkObservedFiles(t, ssaconfig.SCALA, map[string]string{"Main.scala": program}, tc.want, observedFlowQuery, forwardObservedQuery)
		})
	}
}

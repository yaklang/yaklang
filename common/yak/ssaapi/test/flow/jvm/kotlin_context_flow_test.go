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

func TestKotlinProjectionFlow(t *testing.T) {
	const point = "data class Point(val x:Int, var y:Int)"
	const custom = "class Point(val x:Int,val y:Int){ operator fun component1()=y\noperator fun component2()=x }"
	const consume = "fun take(p:Pair<Int,Int>,v:Int,block:(Pair<Int,Int>,Int)->Int)=block(p,v)"
	const box = "class Box(val value:Int)"
	const types = box + "\nclass Other(val value:Int)"
	const lookup = types + "\ncontext(obj:Box) fun read(id:Int)=obj.value"
	const overloaded = types + "\ncontext(obj:Box) fun read()=obj.value\ncontext(d:Other) fun read()=d.value"
	const face = "interface Face {val value:Int}\ncontext(ctx:Face) fun read()=ctx.value"
	for _, tc := range []struct{ name, support, body, value string }{
		{"ignored component", "", "val [_,out]=b to a", "out"},
		{"named pair", "", "val (out,_)=Pair(second=b,first=a)", "out"},
		{"third component", "", "[val _, val _, val out]=Triple(b,3,a)", "out"},
		{"map key", "", "val entry=Pair(second=a,first=\"x\")", "mapOf(entry,\"y\" to b).getValue(\"x\")"},
		{"data order", point, "val [_,out]=Point(y=a,x=b)", "out"},
		{"property order", point, "(val out=y,var unused=x)=Point(b,a)", "out"},
		{"custom component", custom, "val (out,_)=Point(b,a)", "out"},
		{"explicit property", custom, "(val x)=Point(a,b)", "x"},
		{"typed projection", point + "\nfun pick(p:Point)=p.component2()", "", "pick(Point(b,a))"},
		{"copy defaults", point, "val p=Point(b,b); p.y=a", "p.copy(x=3).y"},
		{"copy isolation", point, "val p=Point(b,a); val copy=p.copy(y=b)", "p.y"},
		{"loop projections", point, "var out=b; for([_,v] in listOf(Point(b,a),Point(b,a))){out=v}", "out"},
		{"callback slots", consume, "", "take(b to a,b){[_,y],z->y}"},
		{"callback remaining argument", consume, "", "take(b to b,a){(_,y),z->z}"},
		{"default argument", "fun pick(x:Int,y:Int=x)=y", "", "pick(a)"},
		{"default before lambda", "fun pick(n:Int=3,fn:(Int)->Int)=fn(n)", "", "pick{a}"},
		{"implicit it", "fun runIt(n:Int,fn:(Int)->Int)=fn(n)", "val it=b", "runIt(a){it}"},
		{"closed it", "fun runIt(fn:()->Int)=fn()", "val it=a", "runIt({it})"},
		{"context parameter", lookup, "", "context(Box(a)){read(b)}"},
		{"explicit context", lookup, "", "context(Box(b)){read(id=b,obj=Box(a))}"},
		{"implicit context", lookup, "", "with(Box(a)){read(b)}"},
		{"context shadow", lookup, "", "context(Box(b)){context(Box(a)){read(b)}}"},
		{"scope exit", lookup, "", "context(Box(a)){context(Box(b)){read(b)};read(b)}"},
		{"overload by context", overloaded, "", "context(Other(a)){read()}"},
		{"overload by name", overloaded, "", "context(Other(b),Box(b)){read(obj=Box(a))}"},
		{"property getter", box + "\nclass View{context(obj:Box) val current:Int get()=obj.value}", "", "context(Box(a)){View().current}"},
		{"local receiver", face, "class Local(override val value:Int):Face", "with(Local(a)){read()}"},
		{"transitive receiver", face + "\ninterface Derived:Face\nclass Read(override val value:Int):Derived", "", "context(Read(a)){read()}"},
		{"anonymous context", box, "val fetch=context(ctx:Box) fun():Int=ctx.value", "context(Box(a)){fetch()}"},
		{"package shadow", "fun pick(n:Int)=n\nfun other(pick:Int)=pick", "", "pick(a)"},
		{"local callback shadow", "fun pick(n:Int)=n", "val pick:(Int)->Int={a}", "pick(b)"},
		{"receiver priority", "val value=12\n" + box, "", "with(Box(a)){value}"},
		{"local priority", box, "", "with(Box(b)){val value=a;value}"},
		{"explicit this", box, "", "with(Box(a)){val value=b;this.value}"},
		{"forward member", "class Box(var x:Int){ fun update(n:Int){put(n)}\nfun put(n:Int){this.x=n} }", "val obj=Box(b); obj.update(a)", "obj.x"},
		{"helper assignment", "class Box(var x:Int){ fun put(n:Int){x=n} }\nfun update(obj:Box,n:Int){obj.put(n)}", "val obj=Box(b); update(obj,a)", "obj.x"},
		{"overwrite twice", "class Box(var x:Int){ fun put(n:Int){x=n} }", "val obj=Box(a); obj.put(b); obj.put(a)", "obj.x"},
		{"member assignment", "class Box(var x:Int){ fun put(n:Int){this.x=n} }", "val obj=Box(b); obj.put(a)", "obj.x"},
		{"member update", "class Box(var x:Int){fun f(n:Int):Int{x=n;this.x+=1;return x}}", "", "Box(b).f(a)"},
		{"user scope", "fun with(v:Int,fn:(Int)->Int)=fn(v)", "", "with(a){v->v}"},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				bindings := "val a=origin(); val b=7"
				if !want {
					bindings = "val a=7; val b=origin()"
				}
				flow.CheckFiles(t, ssaconfig.KOTLIN, map[string]string{
					"model/Types.kt": "package sample\n" + tc.support + "\nfun origin()=11\nfun observe(n:Int){}",
					"client/Main.kt": "package sample\nfun run(){\n" + bindings + "\n" + tc.body + "\nobserve(" + tc.value + ")\n}",
				}, want, flow.Backward, flow.Forward)
			})
		}
	}
}

func TestKotlinIncompleteContext(t *testing.T) {
	const types = "class Box(val value:Int)\ncontext(obj:Box) fun read()=obj.value\n"
	for _, call := range []string{"read()", "context(Box(1),Box(2)){read()}"} {
		t.Run(call, func(t *testing.T) {
			name := uuid.NewString()
			defer ssadb.DeleteProgram(ssadb.GetDB(), name)
			defer ssaapi.ProgramCache.Remove(name)
			check := func(p *ssaapi.Program) {
				d := p.Program.CompileDiagnostics()
				require.Positive(t, d.UnsupportedFeatures, "%+v", d)
				result, err := p.SyntaxFlowWithError("read() as $calls")
				require.NoError(t, err)
				require.NotEmpty(t, result.GetValues("calls"))
				require.True(t, result.IsIncomplete())
			}
			for _, memory := range []bool{true, false} {
				p, err := ssaapi.Parse(types+"fun run()="+call, ssaapi.WithLanguage(ssaconfig.KOTLIN), ssaapi.WithMemory(memory), ssaapi.WithEnableCache(false), ssaapi.WithProgramName(name), ssaapi.WithIgnoreSyntaxError(false))
				require.NoError(t, err)
				check(p)
				p.Close()
				ssaapi.ProgramCache.Remove(name)
			}
			loaded, err := ssaapi.FromDatabase(name)
			require.NoError(t, err)
			defer loaded.Close()
			require.True(t, loaded.IsFromDatabase())
			check(loaded)
		})
	}
}

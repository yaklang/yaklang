package projection_test

import (
	"fmt"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestReturnedRecordProjection(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"generic", "const p = new Holder<Pair>(o);observe(p.read().first)"},
		{"indexed", "const p = new Holder(o);observe(p.read()['first'])"},
		{"other instance", "const x=new Holder(q);const y=new Holder(o);x.read();observe(y.read().first)"},
		{"two keys", "const p=new Holder(o);p.read().second;observe(p.read().first)"},
		{"identity", "function id<T>(arg:T){return arg}observe(id(o).first)"},
		{"wrapped", "function pass(x:Holder<Pair>){return x.read()} const p=new Holder(o);observe(pass(p).first)"},
		{"nested", "const p=new Holder({inner:o});observe(p.read().inner.first)"},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%v", tc.name, want), func(t *testing.T) {
				a, b := "origin()", "3"
				if !want {
					a, b = b, a
				}
				code := fmt.Sprintf(`function origin(){return 8}
function observe(v:number){}
class Holder<T>{constructor(public item:T){} read():T{return this.item}}
interface Pair {first:number;second:number}
const a=%s,b=%s;
const o={first:a,second:b},q={first:b,second:a};
%s`, a, b, tc.body)
				flow.CheckQueries(t, ssaconfig.TS, "main.ts", code, want, flow.Backward, flow.Forward)
			})
		}
	}
}

func TestJavaAllocatedReceiver(t *testing.T) {
	const api = "interface Task{int apply(int x);}"
	const left = "static class Left implements Task{public int apply(int x){return %s;}}"
	const simple = api + left + "static class Right implements Task{public int apply(int x){return %s;}}"
	const call = "Task t=new Left();observe(t.apply(1));"
	for _, tc := range []struct{ name, decl, body string }{
		{"interface", simple, call},
		{"alias", simple, "Task t=new Left();Task u=t;observe(u.apply(1));"},
		{"two implementations", simple, "Task l=new Left();Task r=new Right();r.apply(7);observe(l.apply(1));"},
		{"inherited", simple + "static class Further extends Left{}", "Task l=new Further();observe(l.apply(1));"},
		{"base class", `abstract static class Task{abstract int apply(int x);}
 static class Left extends Task{public int apply(int x){return %s;}}
 static class Right extends Task{public int apply(int x){return %s;}}`, call},
		{"further override", api + left + "static class Further extends Left{public int apply(int x){return %s;}}", call},
		{"overload", `interface Task{int apply(Object x);}
 static class Left implements Task{
   public int apply(Object x){return %s;}
   public int apply(String x){return %s;}
 }`, `Task l=new Left();observe(l.apply("on"));`},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%v", tc.name, want), func(t *testing.T) {
				a, b := "origin()", "3"
				if !want {
					a, b = b, a
				}
				code := `public class Program {
 static int origin(){return 5;}
 static void observe(int x){}
 ` + fmt.Sprintf(tc.decl, a, b) + `
 public static void main(String[] args){` + tc.body + `}
}`
				flow.CheckQueries(t, ssaconfig.JAVA, "Program.java", code, want, flow.Backward, flow.Forward)
			})
		}
	}
}

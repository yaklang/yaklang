package scripting_test

import (
	"fmt"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
	"testing"
)

func TestECMAScriptReadSites(t *testing.T) {
	const head = `function origin(){return 3}
function observe(value){}
`
	const constructor = `function Parcel(value){this.payload=value}
Parcel.prototype.read=function(){return this.payload};
`
	for _, want := range []bool{false, true} {
		x, y := "input", "2"
		if !want {
			x, y = y, x
		}
		for _, tc := range []struct{ name, body string }{
			{"short_circuit", `let n=%[1]s; 1 || (n=%[2]s); observe(n)`},
			{"property", `let n=%[2]s; let o={ok:false};o.ok ||= (n=%[1]s);observe(n)`},
			{"nullish", `let n=%[1]s;let a=[0];a[0] ??= (n=%[2]s);observe(n)`},
			{"unknown", `let n=0;flag && (n=%[1]s);observe(n)`},
			{"shadow", `let n=%[1]s;{let n=1;flag ||= (n=%[2]s)}observe(n)`},
			{"branch", `let n=0;if ("0"){n=%[1]s}else{n=%[2]s}observe(n)`},
			{"computed", `let o={x:2};o.x=0 ? %[2]s : %[1]s; observe(o.x)`},
			{"literal_entries", `const m=new Map([["v",%[1]s],["q",%[2]s]]);observe(m.get("v"))`},
			{"key_type", `const m=new Map();m.set(7,%[1]s).set("7",%[2]s);observe(m.get(7.0))`},
			{"null_key", `const m=new Map();m.set(null,%[1]s);m.set(undefined,%[2]s);observe(m.get(null))`},
			{"identity", `const m=new Map();const a={},b={};m.set(a,%[1]s);m.set(b,%[2]s);observe(m.get(a))`},
			{"alias", `const m=new Map();const t=m;t.set("x",%[2]s);m.set("x",%[1]s);observe(t["get"]("x"))`},
			{"delete", `const m=new Map();m.set(7,%[2]s);m.delete(7);observe(m.get(7) ?? %[1]s)`},
			{"clear", `const m=new Map();m.set("x",%[2]s);m.clear();m.set("x",%[1]s);observe(m.get("x"))`},
			{"helper", `const m=new Map();const read=(q,k)=>q.get(k);m.set(1,%[1]s);const old=read(m,1);m.set(1,%[2]s);observe(old)`},
			{"setter", `const m=new Map();const put=(q,k,v)=>q.set(k,v);put(m,"x",%[1]s);put(m,"y",%[2]s);observe(m.get("x"))`},
			{"instances", `const a=new Parcel(%[1]s);const b=new Parcel(%[2]s);observe(a.read())`},
			{"snapshot", `const a=new Parcel(%[1]s);const old=a["read"]();a.payload=%[2]s;observe(old)`},
			{"overwrite", `const a=new Parcel(%[2]s);a.payload=%[1]s;observe(a.read())`},
			{"replacement", `function Box(){} Box.prototype.read=function(){return %[1]s};const a=new Box();Box.prototype={read:function(){return %[2]s}};observe(a.read())`},
		} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				code := head + constructor + "function run(flag){const input=origin();" + fmt.Sprintf(tc.body, x, y) + "}\nrun(true)"
				flow.CheckQueries(t, ssaconfig.TS, "main.js", code, want, flow.Backward, flow.Forward)
			})
		}
		for _, ext := range []string{".ts", ".js"} {
			for _, imported := range []string{"a", "z"} {
				t.Run(fmt.Sprintf("module_%s%s/%t", imported, ext, want), func(t *testing.T) {
					files := map[string]string{
						imported + ext: "export " + constructor,
						"main" + ext:   "import {Parcel} from './" + imported + "';\n" + head + "function run(){const input=origin();const first=new Parcel(" + x + ");const second=new Parcel(" + y + ");observe(first.read())}\nrun();",
					}
					flow.CheckFiles(t, ssaconfig.TS, files, want, flow.Backward, flow.Forward)
				})
			}
		}
	}
}

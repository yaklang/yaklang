package scripting_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestObjectMethodAndProxyRead(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"method", "const p={pick(t){return t.left}}; observe(p.pick(t))"},
		{"method parameter", "const p={pick(x,y){return x}}; observe(p.pick(a,b))"},
		{"computed key", "const p={['pick'](x,y){return x}}; observe(p.pick(a,b))"},
		{"proxy method", "const p=new Proxy(t,{get(v,k){return k==='key'?v.left:v.right}});observe(p.key)"},
		{"indexed", "const p=new Proxy(t,{get(v,k){return k!=='key'?v.left:v.right}});observe(p['other'])"},
		{"alias", "const h={get(v,k){if(k==='key')return v.left;return v.right}};const p=new Proxy(t,h);const z=p;observe(z.key)"},
		{"proxy function", "const p=new Proxy(t,{get:function(v){return v.left}});observe(p.right)"},
		{"proxy arrow", "const p=new Proxy(t,{get:(v,k)=>v.left});observe(p.right)"},
		{"transparent", "const p=new Proxy(t,{});observe(p.left)"},
		{"multiple", "const h={get(v,k){return v.left}};const p=new Proxy(t,h);const z=new Proxy({left:b},h);observe(p.right)"},
		{"shadowed", "class Proxy{constructor(x,y){this.slot=x.left}}const p=new Proxy(t,{get(v,k){return v.right}});observe(p.slot)"},
		{"explicit types", "const p=new Proxy(t,{get(v:{left:number,right:number},k:string){return k==='x'?v.right:v.left}});observe(p.key)"},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				a, b := "origin()", "4"
				if !want {
					a, b = b, a
				}
				file := "main.js"
				if strings.Contains(tc.body, ":number") {
					file = "main.ts"
				}
				src := fmt.Sprintf(`function origin(){return 9}
function observe(x){}
function run(){const a=%s;const b=%s;const t={left:a,right:b};%s}
run()`, a, b, tc.body)
				flow.CheckQueries(t, ssaconfig.TS, file, src, want, flow.Backward, flow.Forward)
			})
		}
	}
}

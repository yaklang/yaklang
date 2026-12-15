package ts2ssa

import (
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/typescript/frontend/ast"
	"github.com/yaklang/yaklang/common/yak/typescript/frontend/core"
	"testing"
)

func TestJavaScriptEarlyErrors(t *testing.T) {
	for _, tc := range []struct{ name, good, bad string }{
		{"parameter", "function f(x,...r){}", "function f(...r,x){}"},
		{"array binding", "let [x,...[rest]]=list", "let [x,...r,]=list"},
		{"object binding", "let {x,...r}=obj", "let {...r = {}}=obj"},
		{"destructuring", "({x,...obj.rest}=v)", "({...r,x}=v)"},
		{"array assignment", "([x,...ys]=list)", "([...ys,x]=list)"},
		{"call spread", "foo(...xs,y)", "foo(...xs) ||= x"},
		{"assignment", "(obj?.item).name=1", "obj?.item.name=1"},
		{"update", "obj.value++", "obj?.value++"},
		{"coalescing", "x ?? (y || z)", "x ?? y || z"},
		{"import options", "import(name,opts)", "import(...names)"},
		{"import phase", "import.source(name)", "import.unknown(name)"},
		{"import defer", "import.defer(name)", "import.defer"},
		{"constant", "for(const x of list){}", "const x;"},
		{"initializer", "for(var k=0 in obj){}", "for(let k=0 in obj){}"},
		{"labels", "top:while(x){continue top}", "top:{continue top}"},
		{"jump boundary", "while(x){break}", "while(x){class A{static{break}}}"},
		{"private scope", "class C{f(){return this.#a} #a;}", "class C{f(){return this.#a}}"},
		{"private delete", "class C{#a;f(){delete this.a}}", "class C{#a;f(){delete this.#a}}"},
		{"accessor pair", "class A{get #p(){} set #p(x){}}", "class A{get #p(){} static set #p(x){}}"},
		{"computed key", "class A{static ['prototype']=5}", "class A{static prototype=5}"},
		{"method", "({ m(){return ()=>super.x} })", "({m(){return function(){return super.x}}})"},
		{"derived", "class A extends B{constructor(){super()}}", "class A{constructor(){super()}}"},
		{"arguments", "class C{p=function(){return arguments}}", "class C{p=()=>arguments}"},
		{"strict", "function f(x,x){}", "function f(x,x){'use strict'}"},
		{"directive", "function f(x=1){'use\\x20strict'}", "function f(x=1){'use strict'}"},
		{"legacy escapes", "var x='\\001'", "'use strict';var x='\\001'"},
		{"later directive", "'\\8';'other';", "'\\8';'use strict';"},
		{"reserved word", "class X{static(){return this.yield}}", "class X{m(){let yield=0}}"},
		{"function name", "function* g(){(function yield(){})}", "function* g(){var yield}"},
		{"async name", "async (x=function await(){})=>1", "async function g(){let await}"},
		{"yield parameter", "function* g(a=()=>1){yield a()}", "function* g(a=yield 1){}"},
		{"arrow", "x=>x", "x\n=>x"},
		{"throw", "throw x", "throw\nx"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, err := FrontendWithPath("example.js", tc.good)
			require.NoError(t, err)
			require.Empty(t, f.Diagnostics())
			f, err = FrontendWithPath("example.js", tc.bad)
			require.Error(t, err)
			require.NotNil(t, f)
			require.NotEmpty(t, f.Diagnostics())
			require.GreaterOrEqual(t, f.Diagnostics()[0].Pos(), 0)
			require.LessOrEqual(t, f.Diagnostics()[0].Pos(), len(tc.bad))
		})
	}
}

func TestScriptKindPerSource(t *testing.T) {
	b := &SSABuilder{}
	for _, tc := range []struct {
		path, src string
		kind      core.ScriptKind
		valid     bool
	}{
		{"main.js", "'\\8'", core.ScriptKindJS, true},
		{"main.mjs", "'\\8'", core.ScriptKindJS, false},
		{"main.cjs", "'\\8'", core.ScriptKindJS, true},
		{"main.ts", "'\\8'", core.ScriptKindTS, false},
		{"main.js", "let [x,...xs,] = y", core.ScriptKindJS, false},
		{"main.ts", "let [x,...xs,] = y", core.ScriptKindTS, true},
		{"main.js", "class C{stati\\u0063\n ['m']=1}", core.ScriptKindJS, true},
		{"main.js", "class C{static set\n *iter(){} }", core.ScriptKindJS, true},
		{"main.js", "class C{get\n *values(){} }", core.ScriptKindJS, true},
		{"main.js", "for (var k in obj) let\n{}", core.ScriptKindJS, true},
		{"main.jsx", "const v=<Box name={item?.name}/>", core.ScriptKindJSX, true},
		{"main.tsx", "const v=(p:Props)=><Box {...p}/>", core.ScriptKindTSX, true},
		{"main.js", "await // newline\n task()", core.ScriptKindJS, true},
		{"main.mjs", "export default await job()", core.ScriptKindJS, true},
		{"main.js", "var await=1;await++", core.ScriptKindJS, true},
		{"", "const v=<Box/>", core.ScriptKindTSX, true},
	} {
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()
			tree, err := ssa.ParseSourceFile(b, tc.path, tc.src, nil)
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
			require.Equal(t, tc.kind, tree.(*ast.SourceFile).ScriptKind)
		})
	}
}

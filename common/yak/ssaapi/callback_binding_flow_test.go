package ssaapi_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

// These calls share the same callback formal. A query that starts
// inside one callback must use the values supplied with that callback.
func TestCallbackSupplierFlow(t *testing.T) {
	for _, tc := range []struct {
		lang       ssaconfig.Language
		file, code string
	}{
		{ssaconfig.TS, "relay.js", `function origin(){return 2}
function observe(n){}
function route(value,cb){cb(value+1)}
function run(){
 route(OTHER, function(z){return z})
 route(INPUT, function(z){observe(z)})
}`},
		{ssaconfig.TS, "relay.ts", `function origin(){return 2}
function observe(n:number){}
function route(cb:(v:number)=>void, n:number){cb(2*n)}
route(v=>observe(v),INPUT)
route(v=>{},OTHER)`},
		{ssaconfig.GO, "entry.go", `package main
func origin()int{return 2}
func observe(n int){}
func route(v int, f func(int)){f(v+1)}
func main(){route(OTHER,func(n int){});route(INPUT,func(n int){observe(n)})}`},
		{ssaconfig.PYTHON, "example.py", `def origin(): return 5
def observe(n): pass
def route(v,cb): cb(v+1)
route(OTHER,lambda k: k)
route(INPUT,lambda k: observe(k))
`},
	} {
		for _, keep := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%v", tc.file, keep), func(t *testing.T) {
				input, other := "origin()", "7"
				if !keep {
					input, other = other, input
				}
				src := strings.NewReplacer("INPUT", input, "OTHER", other).Replace(tc.code)
				flow.CheckQueries(t, tc.lang, tc.file, src, keep, flow.Backward, flow.Forward)
			})
		}
	}
}
func TestNestedCallbackSupplierFlow(t *testing.T) {
	for _, n := range []int{3, 17, 96} {
		for _, keep := range []bool{true, false} {
			t.Run(fmt.Sprintf("stages_%d/%v", n, keep), func(t *testing.T) {
				var src strings.Builder
				src.WriteString(`function origin(){return 9}
function observe(v){}
function run(){function route(cb,n){cb(n+2)}
let v=origin()
`)
				for i := 0; i < n; i++ {
					src.WriteString("route(function(v){\n")
				}
				src.WriteString("observe(v)\n")
				for i := 0; i < n; i++ {
					next := "v"
					if i == n/2 && !keep {
						next = "5"
					}
					fmt.Fprintf(&src, "},%s)\n", next)
				}
				src.WriteString("}")
				flow.CheckQueries(t, ssaconfig.TS, "test.js", src.String(), keep, flow.Backward, flow.Forward)
			})
		}
	}
}

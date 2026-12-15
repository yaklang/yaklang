package projection_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestSelfReturnDependencies(t *testing.T) {
	for _, lang := range []struct {
		lang       ssaconfig.Language
		file, body string
	}{
		{ssaconfig.LUA, "demo.lua", `local function origin()return 5 end
local function observe(x)end
local function step(n,a,b)
 if n<=0 then return BASE end
 return step(n-1,NEXT)
end
local function demo(n) observe(step(n,ARGS)) end
demo(count())`},
		{ssaconfig.TS, "demo.js", `function origin(){return 5}
function observe(x){}
function step(n,a,b){return n<=0?BASE:step(n-1,NEXT)}
function demo(n){observe(step(n,ARGS))}`},
		{ssaconfig.TS, "demo.ts", `function origin(){return 5}
function observe(x:number){}
function step(n:number,a:number,b:number):number{if(n<=0)return BASE;return step(n-1,NEXT)}
function demo(n:number){observe(step(n,ARGS))}`},
		{ssaconfig.PYTHON, "demo.py", `def origin():return 5
def observe(x):pass
def step(n,a,b):
    return BASE if n<=0 else step(n-1,NEXT)
def demo(n):
    observe(step(n,ARGS))
`},
		{ssaconfig.GO, "demo.go", `package demo
func origin()int{return 5}
func observe(x int){}
func step(n,a,b int)int{if n<=0{return BASE};return step(n-1,NEXT)}
func demo(n int){observe(step(n,ARGS))}`},
	} {
		for _, sample := range []struct {
			name, base, next string
			first, second    bool
		}{
			{"constant", "0", "a,b", false, false},
			{"first", "a", "a,b", true, false},
			{"last", "b", "a,b", false, true},
			{"permuted", "b", "b,a", true, true},
			{"shift", "b", "4,a", true, true},
			{"arithmetic", "a", "a+2,b", true, false},
		} {
			for i, args := range []string{"origin(),3", "3,origin()"} {
				t.Run(lang.file+"/"+sample.name+"/"+args, func(t *testing.T) {
					code := strings.NewReplacer("BASE", sample.base, "NEXT", sample.next, "ARGS", args).Replace(lang.body)
					want := sample.first
					if i == 1 {
						want = sample.second
					}
					flow.CheckQueries(t, lang.lang, lang.file, code, want, flow.Backward, flow.Forward)
				})
			}
		}
	}
}

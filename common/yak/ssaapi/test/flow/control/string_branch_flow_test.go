package control_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestStringArgumentBranch(t *testing.T) {
	for _, tc := range []struct {
		lang       ssaconfig.Language
		file, code string
	}{
		{ssaconfig.LUA, "test.lua", `local function origin() return 3 end
local function observe(x) end
local function pick(k,a,b) if k=="on" then return a end return b end
observe(pick("KEY",LEFT,RIGHT))`},
		{ssaconfig.TS, "test.js", `function origin(){return 3} function observe(x){} function pick(k,a,b){if(k==="on"){return a}return b} observe(pick("KEY",LEFT,RIGHT))`},
		{ssaconfig.TS, "test.ts", `function origin(){return 3} function observe(x:number){} function pick(k:string,a:number,b:number){return "on"===k?a:b} observe(pick("KEY",LEFT,RIGHT))`},
		{ssaconfig.GO, "test.go", `package main
func origin() int{return 3}
func observe(x int){}
func pick(k string,a,b int)int{if k!="on"{return b};return a}
func main(){observe(pick("KEY",LEFT,RIGHT))}`},
		{ssaconfig.PYTHON, "test.py", `def origin(): return 3
def observe(x): pass
def pick(k,a,b):
    if k == "on": return a
    return b
observe(pick("KEY",LEFT,RIGHT))
`},
	} {
		for _, key := range []string{"on", "off"} {
			for _, source := range []string{"LEFT", "RIGHT"} {
				t.Run(tc.file+"/"+key+"/"+source, func(t *testing.T) {
					code := strings.ReplaceAll(tc.code, source, "origin()")
					code = strings.NewReplacer("KEY", key, "LEFT", "4", "RIGHT", "5").Replace(code)
					flow.CheckQueries(t, tc.lang, tc.file, code, (key == "on") == (source == "LEFT"), flow.Backward, flow.Forward)
				})
			}
		}
	}
}

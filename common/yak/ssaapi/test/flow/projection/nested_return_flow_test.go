package projection_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestNestedReturnSites(t *testing.T) {
	for _, tc := range []struct {
		lang ssaconfig.Language
		code string
	}{
		{ssaconfig.LUA, `local function origin() return 7 end
local function observe(v) end
local function inner(v) return v end
local function bridge(v) return inner(v) end
local function run()
 local left=bridge(origin())
 local right=bridge(5)
 observe(PICK)
end
run()`},
		{ssaconfig.PYTHON, `def origin(): return 7
def observe(v): pass
def inner(v): return v
def bridge(v): return inner(v)
left=bridge(origin())
right=bridge(5)
observe(PICK)`},
		{ssaconfig.RUST, `fn origin()->i32 { 7 }
fn observe(v:i32) {}
fn bridge(v:i32)->i32 { if v<2 {5} else {{v}} }
fn run(){
 let left=bridge(origin());
 let right=bridge(8);
 observe(PICK);
}`},
	} {
		for _, choice := range []string{"left", "right"} {
			t.Run(tc.lang.String()+"/"+choice, func(t *testing.T) {
				flow.CheckQueries(t, tc.lang, "demo"+tc.lang.GetFileExt(), strings.Replace(tc.code, "PICK", choice, 1),
					choice == "left", flow.Backward, flow.Forward)
			})
		}
	}
}

func TestReturnFromCapturedCall(t *testing.T) {
	const source = `function origin(){return 7}
function observe(v){}
function run(){
 const x=origin()
 const read=()=>x
 observe(read())
}
run()`
	flow.CheckQueries(t, ssaconfig.TS, "demo.ts", source, true, flow.Backward, flow.Forward)
}

package jvm_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestReturnedSequenceSlots(t *testing.T) {
	for _, tc := range []struct {
		lang ssaconfig.Language
		code string
	}{
		{ssaconfig.KOTLIN, `fun origin():Int = 2
fun observe(x:Int){}
fun make(a:Int,b:Int):IntArray {return intArrayOf(a,b)}
fun run(){
 val result=make(LEFT,RIGHT)
 observe(result[KEY])
}`},
		{ssaconfig.SCALA, `object Sample {
 def origin():Int = 2
 def observe(x:Int):Unit = {}
 def make(a:Int,b:Int):Array[Int] = {Array(a,b)}
 def run():Unit = {
  val result=make(LEFT,RIGHT)
  observe(result(KEY))
 }
}`},
	} {
		for _, source := range []string{"LEFT", "RIGHT"} {
			for _, key := range []string{"0", "1"} {
				t.Run(tc.lang.String()+"/"+source+"/"+key, func(t *testing.T) {
					code := strings.ReplaceAll(tc.code, source, "origin()")
					code = strings.NewReplacer("LEFT", "4", "RIGHT", "7", "KEY", key).Replace(code)
					flow.CheckQueries(t, tc.lang, "sample"+tc.lang.GetFileExt(), code, (source == "LEFT") == (key == "0"), flow.Backward, flow.Forward)
				})
			}
		}
	}
}
func TestLuaListAdjustment(t *testing.T) {
	const head = `local function origin() return 2 end
local function observe(x) end
local function both(a,b) return a,b end
local function relay(a,b) return both(a,b) end
local function sample()
`
	for _, tc := range []struct {
		body string
		want bool
	}{
		{"local a,b=both(1,origin()); observe(a)", false},
		{"local a,b=both(1,origin()); observe(b)", true},
		{"local a,b=both(origin(),1); observe(b)", false},
		{"local a,b; a,b=both(origin(),1); observe(a)", true},
		{"local a,b=(both(1,origin())); observe(b)", false},
		{"local a,b=both(1,origin()),7; observe(a)", false},
		{"local a,b,c=3,both(1,origin()); observe(c)", true},
		{"local a,b=relay(1,origin()); observe(a)", false},
		{"local a,b=relay(1,origin()); observe(b)", true},
	} {
		t.Run(tc.body, func(t *testing.T) {
			flow.CheckQueries(t, ssaconfig.LUA, "sample.lua", head+tc.body+"\nend", tc.want, flow.Backward, flow.Forward)
		})
	}
}

func TestSequenceFactoryReturnContexts(t *testing.T) {
	const prefix = `fun origin(): Int = 6
fun observe(v:Int) {}
fun values(a:Int,b:Int): IntArray { return intArrayOf(a,b) }
fun sample() {
`
	for _, tc := range []struct {
		body string
		want bool
	}{
		{"val x=values(0,origin()); val y=values(2,3); observe(y[1])", false},
		{"val x=values(0,origin()); val y=values(2,3); observe(x[1])", true},
		{"val x=values(0,origin()); x[1]=6; observe(x[1])", false},
		{"val x=values(0,origin()); val y=x[1]; x[1]=6; observe(y)", true},
		{"val x=values(0,origin()); val y=x; observe(y[0])", false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			flow.CheckQueries(t, ssaconfig.KOTLIN, "data.kt", prefix+tc.body+"\n}", tc.want, flow.Backward, flow.Forward)
		})
	}
}

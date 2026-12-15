package scripting_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestLuaIndexFlow(t *testing.T) {
	for _, tc := range []struct{ name, meta, body string }{
		{"table", "{__index={answer=a}}", "local obj=setmetatable({unused=b}, mt);observe(obj.answer)"},
		{"own field", "{__index={answer=b}}", "local obj=setmetatable({answer=a}, mt);observe(obj.answer)"},
		{"nil property", "{__index={answer=a}}", "local obj=setmetatable({answer=nil,other=b}, mt);observe(obj.answer)"},
		{"false property", "{__index={answer=b}}", "local obj=setmetatable({answer=a}, mt);observe(obj.answer)"},
		{"function", "{__index=function(t,k) return t.items end}", "local obj=setmetatable({items=a,other=b}, mt);observe(obj.answer)"},
		{"dynamic key", "{__index=function(t,k) if k=='first' then return t.items end return t.other end}", "local obj=setmetatable({items=a,other=b}, mt);observe(obj['first'])"},
		{"else key", "{__index=function(t,k) if k=='second' then return t.other end return t.items end}", "local obj=setmetatable({items=a,other=b}, mt);observe(obj.first)"},
		{"alias", "{__index={answer=a}}", "local obj={unused=b};setmetatable(obj, mt);local p=obj;observe(p.answer)"},
		{"overwritten", "{__index={answer=b}}", "local obj=setmetatable({},mt);obj.answer=a;observe(obj.answer)"},
		{"multiple", "{__index=function(t,k) return t.slot end}", "local u=setmetatable({slot=a},mt);local v=setmetatable({slot=b},mt);observe(u.answer)"},
		{"shadowed built-in", "{__index={answer=b}}", "local function setmetatable(t,m) return {answer=t.slot} end;local obj=setmetatable({slot=a},mt);observe(obj.answer)"},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				a, b := "origin()", "2"
				if !want {
					a, b = b, a
				}
				if tc.name == "false property" && !want {
					a = "false"
				}
				code := strings.Join([]string{"local function origin() return 5 end", "local function observe(x) end", "local function run()", "local a=" + a, "local b=" + b, "local mt=" + tc.meta, tc.body, "end", "run()"}, "\n")
				flow.CheckQueries(t, ssaconfig.LUA, "main.lua", code, want, flow.Backward, flow.Forward)
			})
		}
	}
}

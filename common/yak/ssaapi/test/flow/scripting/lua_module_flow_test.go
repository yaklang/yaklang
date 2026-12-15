package scripting_test

import (
	"fmt"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestLuaModuleExports(t *testing.T) {
	for _, tc := range []struct{ name, path, load string }{
		{"root", "worker.lua", "require('worker')"},
		{"dotted", "nested/worker.lua", `require "nested.worker"`},
		{"slash", "nested/worker.lua", `require("nested/worker")`},
		{"init", "nested/worker/init.lua", `require('nested.worker')`},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				result, other := "x", "42"
				if !want {
					result, other = other, result
				}
				module := func(ret string) string { return "local M={} function M.pass(x)return " + ret + " end return M" }
				files := map[string]string{
					"main.lua": `local function origin() return 4 end
local function observe(v)end
local service=require("service")
observe(service.run(origin()))`,
					"service.lua":          "local relay=" + tc.load + " local M={} function M.run(x)return relay.pass(x) end return M",
					tc.path:                module(result),
					"unrelated/worker.lua": module(other),
				}
				flow.CheckFiles(t, ssaconfig.LUA, files, want, flow.Backward, flow.Forward)
			})
		}
	}
}

func TestLuaShadowedLoader(t *testing.T) {
	for _, want := range []bool{true, false} {
		t.Run(fmt.Sprint(want), func(t *testing.T) {
			result, other := "x", "42"
			if !want {
				result, other = other, result
			}
			files := map[string]string{
				"main.lua": `local function origin() return 4 end
local function observe(v)end
local x=origin()
local function require(name) return ` + result + ` end
observe(require("relay"))`,
				"relay.lua": "return " + other,
			}
			flow.CheckFiles(t, ssaconfig.LUA, files, want, flow.Backward, flow.Forward)
		})
	}
}

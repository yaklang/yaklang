package scripting_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestLuaCallPositions(t *testing.T) {
	const prefix = `local function origin()return 4 end
local function observe(x)end
`
	for _, tc := range []struct {
		name, body string
		selected   int
	}{
		{"assignment", "local function f(...) local a,b=... return b end observe(f(X,Y))", 1},
		{"shifted", "local function f(x,...)local a,b,c=2,... return c end observe(f(2,X,Y))", 1},
		{"reassignment", "local function f(...) local a,b; a,b=... return a end observe(f(X,Y))", 0},
		{"parenthesized", "local function f(...) return (...) end observe(f(X,Y))", 0},
		{"nonfinal", "local function f(...)local a,b=...,6 return a end observe(f(X,Y))", 0},
		{"absent", "local function g(...)local a,b=... return b end local function f(...)return g((...))end observe(f(X,Y))", -1},
		{"return", "local function f(...) return ... end local a,b=f(X,Y) observe(b)", 1},
		{"return prefix", "local function f(...)return 4,... end local a,b,c=f(X,Y) observe(c)", 1},
		{"forward", "local function g(a,b)return b end local function f(...)return g(...) end observe(f(X,Y))", 1},
		{"forward offset", "local function g(x,...)local a,b=... return b end local function f(...)return g(2,...)end observe(f(X,Y))", 1},
		{"forward relay", "local function g(...)return ... end local function f(...)return g(...)end local a,b=f(X,Y) observe(b)", 1},
		{"select", "local function f(...) return select(2,...) end observe(f(X,Y))", 1},
		{"select range", "local function f(...) return select(2,...) end local a,b=f(1,X,Y) observe(b)", 1},
		{"shadowed select", "local function select(i,...)return (...)end local function f(...)return select(2,...)end observe(f(X,Y))", 0},
		{"colon", "local d={n=3} function d:set(x,y)self.n=y end d:set(X,Y) observe(d.n)", 1},
		{"explicit self", "local d={n=3} function d.set(t,x,y)t.n=x end d:set(X,Y) observe(d.n)", 0},
		{"dot", "local d={n=3} function d:set(x,y)self.n=x end d.set(d,X,Y) observe(d.n)", 0},
		{"method alias", "local a={n=X} local b={n=1} function a:set(v)self.n=v end b.set=a.set b:set(Y) observe(b.n)", 1},
		{"unmodified instance", "local a={n=X} local b={n=1} function a:set(v)self.n=v end b.set=a.set b:set(Y) observe(a.n)", 0},
		{"colon pack", "local a={n=0} function a:set(skip,...)self.n=(...) end a:set(X,Y) observe(a.n)", 1},
		{"capture", "local x=X local function get()return x end x=Y observe(get())", 1},
		{"before update", "local x=X local function get()return x end local y=get() x=Y observe(y)", 0},
		{"shadow", "local x=X local function get()return x end local x=Y observe(get())", 0},
		{"captured callback", "local function g(a,b)return a end local function f(a,b)return g(a,b)end g=function(a,b)return b end observe(f(X,Y))", 1},
		{"wider callback", "local function g(a)return a end local function f(...)return g(...)end g=function(a,b)return b end observe(f(X,Y))", 1},
	} {
		for i := 0; i < 2; i++ {
			t.Run(fmt.Sprintf("%s/%d", tc.name, i), func(t *testing.T) {
				x, y := "origin()", "3"
				if i == 1 {
					x, y = y, x
				}
				body := strings.NewReplacer("X", x, "Y", y).Replace(tc.body)
				flow.CheckQueries(t, ssaconfig.LUA, "sample.lua", prefix+body, i == tc.selected, flow.Backward, flow.Forward)
			})
		}
	}
}

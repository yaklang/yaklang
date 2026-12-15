package projection_test

import (
	"context"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"

	"fmt"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"strings"
	"testing"
)

// Both inputs are callables. Each selector has several call sites with
// opposite targets, so no declaration-wide target can answer the query.
func TestReturnedCallbackFlow(t *testing.T) {
	for _, tc := range []struct {
		lang       ssaconfig.Language
		file, code string
	}{
		{ssaconfig.GO, "main.go", `package main
func origin()int{return 8}
func observe(x int){}
func f(x,y int)int{return x}
func g(x,y int)int{return y}
func first(f,g func(int,int)int)func(int,int)int{return f}
func second(f,g func(int,int)int)func(int,int)int{return g}
func main(){other:=first(g,f);p:=SELECT;observe(p(LEFT,RIGHT));other(1,2)}`},
		{ssaconfig.TS, "entry.js", `function origin(){return 8}
function observe(x){}
function f(x,y){return x}
function g(x,y){return y}
function first(f,g){return f}
function second(f,g){return g}
function entry(){const other=first(g,f); const p=SELECT; observe(p(LEFT,RIGHT));other(1,2)}
entry()`},
		{ssaconfig.PYTHON, "entry.py", `def origin(): return 8
def observe(x): pass
def f(x,y): return x
def g(x,y): return y
def first(f,g): return f
def second(f,g): return g
def entry():
    other=first(g,f)
    p=SELECT
    observe(p(LEFT,RIGHT))
    other(1,2)
entry()`},
		{ssaconfig.LUA, "entry.lua", `local function origin() return 8 end
local function observe(x) end
local function f(x,y) return x end
local function g(x,y) return y end
local function first(f,g) return f end
local function second(f,g) return g end
local other=first(g,f)
local p=SELECT
observe(p(LEFT,RIGHT))
other(1,2)`},
		{ssaconfig.Yak, "entry.yak", `origin=func(){return 8}
observe=func(x){}
f=func(x,y){return x}
g=func(x,y){return y}
first=func(f,g){return f}
second=func(f,g){return g}
other=first(g,f)
p=SELECT
observe(p(LEFT,RIGHT))
other(1,2)`},
	} {
		for _, expr := range []string{"first(f,g)", "second(g,f)", "second(g,first(f,g))"} {
			for _, want := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/%v", tc.file, expr, want), func(t *testing.T) {
					a, b := "origin()", "4"
					if !want {
						a, b = b, a
					}
					code := strings.NewReplacer("SELECT", expr, "LEFT", a, "RIGHT", b).Replace(tc.code)
					flow.CheckQueries(t, tc.lang, tc.file, code, want, flow.Backward, flow.Forward)
				})
			}
		}
	}
}

func TestReturnedCallbackAlternatives(t *testing.T) {
	const pre = `package main
func origin()int{return 8}
func observe(x int){}
func f(x,y int)int{return x}
func g(x,y int)int{return y}
func selectFn(flag bool)func(int,int)int{BODY}
func run(flag bool){p:=selectFn(flag);observe(p(1,origin()))}`
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"first", "return f", false}, {"second", "return g", true},
		{"branch", "if flag{return f};return g", true},
		{"phi", "p:=f;if flag{p=g};return p", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.CheckQueries(t, ssaconfig.GO, "entry.go", strings.Replace(pre, "BODY", tc.body, 1), tc.want, flow.Backward, flow.Forward)
		})
	}
}

func TestReturnedCallbackThroughFormal(t *testing.T) {
	for _, body := range []string{"apply(first(f,g),ARGS)", "apply(first(first(f,g),g),ARGS)", "apply(first(f,first(g,f)),ARGS)"} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%v", body, want), func(t *testing.T) {
				args := "origin(),1"
				if !want {
					args = "1,origin()"
				}
				code := `function origin(){return 8}
function observe(x){}
function f(x,y){return x}
function g(x,y){return y}
function first(a,b){return a}
function apply(fn,x,y){return fn(x,y)}
observe(` + strings.Replace(body, "ARGS", args, 1) + `)`
				flow.CheckQueries(t, ssaconfig.TS, "main.js", code, want, flow.Backward, flow.Forward)
			})
		}
	}
}
func TestReturnedCallbackBudget(t *testing.T) {
	code := `function origin(){return 8}
function observe(x){}
function choose(f){return f}
function f(a,b){return a}
const p0=f;
`
	for i := 1; i <= 128; i++ {
		code += fmt.Sprintf("const p%d=choose(p%d);\n", i, i-1)
	}
	code += "observe(p128(0,origin()));"
	p, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.TS), ssaapi.WithMemory(true), ssaapi.WithEnableCache(false))
	require.NoError(t, err)
	defer p.Close()
	for _, query := range []string{flow.Backward, flow.Forward} {
		complete, err := p.SyntaxFlowWithError(query, ssaapi.QueryWithMemory())
		require.NoError(t, err)
		require.False(t, complete.IsIncomplete())
		require.Len(t, complete.GetValues("argument"), 1)
		require.Len(t, complete.GetValues("source"), 1)
		require.Empty(t, complete.GetValues("reached"))
		ctx, cancel := context.WithCancel(context.Background())
		budget := sfvm.NewRuleWorkBudget(64, cancel)
		partial, err := p.SyntaxFlowWithError(query, ssaapi.QueryWithContext(ctx), ssaapi.QueryWithWorkBudget(budget), ssaapi.QueryWithMemory())
		cancel()
		require.ErrorIs(t, err, sfvm.ErrRuleWorkLimitExceeded)
		require.True(t, budget.Exceeded())
		require.NotNil(t, partial)
		require.True(t, partial.IsIncomplete())
	}
}

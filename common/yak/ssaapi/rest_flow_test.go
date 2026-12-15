package ssaapi_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestVariadicPackFlow(t *testing.T) {
	for _, tc := range []struct {
		file string
		lang ssaconfig.Language
		code string
	}{
		{"entry.js", ssaconfig.TS, `function origin(){return 5}
function observe(v){}
function collect(skip, ...items){return OUT}
function entry(){const n=origin();observe(collect(ARGS))}
entry()`},
		{"entry.ts", ssaconfig.TS, `function origin():number{return 5}
function observe(v:unknown){}
function collect(skip:number,...items:number[]){return OUT}
function entry(){const n=origin();observe(collect(ARGS))}
entry()`},
		{"entry.yak", ssaconfig.Yak, `origin=func(){return 5}
observe=func(x){}
collect=func(skip,items...){return OUT}
n=origin()
observe(collect(ARGS))`},
		{"Entry.cs", ssaconfig.CSHARP, `class Entry{
 static int origin(){return 5;}
 static void observe(object v){}
 static object collect(int skip,params int[] items){return OUT;}
 static void Main(){int n=origin();observe(collect(ARGS));}
}`},
		{"entry.php", ssaconfig.PHP, `<?php
function origin(){return 5;}
function observe($v){}
function collect($skip,...$items){return $OUT;}
$n=origin();observe(collect(ARGS));`},
	} {
		for _, ret := range []string{"items", "items[1]", "skip"} {
			for _, args := range []string{"n,2,3,4", "1,n,3,4", "1,2,n,4", "1,2,3,n"} {
				t.Run(tc.file+"/"+ret+"/"+args, func(t *testing.T) {
					want := ret == "items" && !strings.HasPrefix(args, "n") || ret == "items[1]" && args == "1,2,n,4" || ret == "skip" && strings.HasPrefix(args, "n")
					if tc.lang == ssaconfig.PHP {
						args = strings.Replace(args, "n", "$n", 1)
					}
					code := strings.NewReplacer("OUT", ret, "ARGS", args).Replace(tc.code)
					flow.CheckQueries(t, tc.lang, tc.file, code, want, flow.Backward, flow.Forward)
				})
			}
		}
	}
}

func TestVariadicCallSites(t *testing.T) {
	const prelude = `function origin(){return 7}
function observe(n){}
function pick(pair,...items){return OUT}
`
	for _, tc := range []struct {
		name, ret, args string
		want            bool
	}{
		{"array", "pair[1]", "[1,n],2,3", true},
		{"array_not_first_extra", "pair[1]", "[1,2],n,3", false},
		{"lacking_index", "items[1]", "[1,2],n", false},
		{"repeated", "items[1]", "[1,2],n,n", true},
		{"fixed_and_selected", "items[1]", "[1,n],2,n", true},
		{"other_site", "items[1]", "[1,2],3,4", false},
	} {
		for _, mode := range []string{"direct", "captured"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				body := `const n=origin(); pick([5,6],0,n); observe(pick(ARGS));`
				if mode == "captured" {
					body = "function run(){" + body + "} run();"
				}
				code := strings.NewReplacer("OUT", tc.ret, "ARGS", tc.args).Replace(prelude + body)
				flow.CheckQueries(t, ssaconfig.TS, "demo.ts", code, tc.want, flow.Backward, flow.Forward)
			})
		}
	}
}

func TestVariadicFlowLimit(t *testing.T) {
	// Exceeding the ordinary fanout cap must be visible to the caller.
	code := `function origin(){return 7}
function observe(x){}
function all(...items){return items}
observe(all(` + strings.Repeat("1,", 128) + "origin()))"
	p, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.TS), ssaapi.WithMemory(true), ssaapi.WithEnableCache(false))
	require.NoError(t, err)
	defer p.Close()
	result, err := p.SyntaxFlowWithError(flow.Backward)
	require.NoError(t, err)
	require.Len(t, result.GetValues("source"), 1)
	require.Len(t, result.GetValues("argument"), 1)
	require.True(t, result.IsIncomplete())
}

func TestCSharpVariadicArray(t *testing.T) {
	const src = `class Entry{
 static int origin(){return 5;}
 static void observe(int v){}
 static int pick(int skip,params int[] items){return items[INDEX];}
 static void Main(){int n=origin(); observe(pick(2,ARGS));}
}`
	for _, args := range []string{"n,1", "new int[]{n,1}", "1,n", "new int[]{1,n}"} {
		for _, index := range []string{"0", "1"} {
			t.Run(args+"/"+index, func(t *testing.T) {
				code := strings.NewReplacer("INDEX", index, "ARGS", args).Replace(src)
				flow.CheckQueries(t, ssaconfig.CSHARP, "Entry.cs", code, strings.Contains(args, "n,1") == (index == "0"), flow.Backward, flow.Forward)
			})
		}
	}
}

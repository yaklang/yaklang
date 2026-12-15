package ssaapi_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

// The use chain crosses many call boundaries. One constant return in the
// middle must break it even when the argument originates in the first call.
func TestDataflowScalarWrappers(t *testing.T) {
	for _, tc := range []struct {
		lang                                 ssaconfig.Language
		file, prefix, step, argument, suffix string
	}{
		{ssaconfig.JAVA, "Example.java", "class Example { static int origin(){return 5;}static void observe(int x){}static int f0(int x){return x;}", "static int f%d(int x){return %s+1;}", "f%d(x)", "public static void main(String[] args){observe(f%d(origin()));}}"},
		{ssaconfig.GO, "chain.go", "package main\nfunc f0() int{return origin()}\n", "func f%d() int{return 1 + %s}\n", "f%d()", "func main(){observe(f%d())}\n"},
		{ssaconfig.PYTHON, "test.py", "def origin(): return 8\ndef observe(v): pass\ndef f0(v): return v\n", "def f%d(v): return %s+1\n", "f%d(v)", "observe(f%d(origin()))\n"},
		{ssaconfig.TS, "test.js", "function origin(){return 5}function observe(v){}const f0=v=>v;", "const f%d=v=>%s;", "f%d(v+1)", "observe(f%d(origin()));"},
	} {
		for _, keep := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%v", tc.file, keep), func(t *testing.T) {
				const n = 192
				var buf strings.Builder
				buf.WriteString(tc.prefix)
				for i := 1; i <= n; i++ {
					input := fmt.Sprintf(tc.argument, i-1)
					if !keep && i == n/2 {
						input = "5"
					}
					fmt.Fprintf(&buf, tc.step, i, input)
				}
				fmt.Fprintf(&buf, tc.suffix, n)
				files := map[string]string{tc.file: buf.String()}
				if tc.lang == ssaconfig.GO {
					files["entry.go"] = "package main\nfunc origin() int{return 8}\nfunc observe(x int){}\n"
				}
				flow.CheckFiles(t, tc.lang, files, keep, flow.Backward, flow.Forward)
			})
		}
	}
}

func TestDataflowScalarCaptureGrowth(t *testing.T) {
	for _, lang := range []ssaconfig.Language{ssaconfig.TS, ssaconfig.PYTHON} {
		t.Run(string(lang), func(t *testing.T) {
			const n = 64
			var code strings.Builder
			for i := 0; i <= n; i++ {
				rhs := "x"
				if i > 0 {
					rhs = fmt.Sprintf("step%d(x)", i-1)
				}
				if lang == ssaconfig.TS {
					fmt.Fprintf(&code, "const step%d = x => %s;\n", i, rhs)
				} else {
					fmt.Fprintf(&code, "def step%d(x): return %s\n", i, rhs)
				}
			}
			fmt.Fprintf(&code, "step%d(0)\n", n)
			p, err := ssaapi.Parse(code.String(), ssaapi.WithLanguage(lang), ssaapi.WithMemory(true), ssaapi.WithEnableCache(false))
			require.NoError(t, err)
			defer p.Close()
			count, captures := 0, 0
			p.Program.EachFunction(func(f *ssa.Function) {
				count++
				captures += len(f.FreeValues)
			})
			require.GreaterOrEqual(t, count, n+1)
			// Every wrapper refers to just one preceding function.
			require.LessOrEqual(t, captures, 2*n)
		})
	}
}

// Control instructions can be users but need not implement ssa.Value.
func TestDataflowScalarControlUse(t *testing.T) {
	for _, tc := range []struct {
		lang       ssaconfig.Language
		file, code string
	}{
		{ssaconfig.GO, "test.go", `package main
func origin()int{return 5}
func observe(n int){}
func main(){x:=origin();r:=2;if x>1{r=LEFT}else{r=4};observe(r)}`},
		{ssaconfig.TS, "test.ts", `function origin(){return 5} function observe(v){} const x=origin();let r=2;if(x>1){r=LEFT}else{r=4}observe(r)`},
		{ssaconfig.LUA, "test.lua", `local function origin() return 5 end
local function observe(v) end
local x=origin()
local r=2
if x>1 then r=LEFT else r=4 end
observe(r)`},
	} {
		for _, keep := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%v", tc.file, keep), func(t *testing.T) {
				val := "2"
				if keep {
					val = "x"
				}
				flow.CheckQueries(t, tc.lang, tc.file, strings.Replace(tc.code, "LEFT", val, 1), keep, flow.Backward, flow.Forward)
			})
		}
	}
}

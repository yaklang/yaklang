package ssaapi_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestScalarRegionFlow(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		lang                       ssaconfig.Language
		file, prefix, body, suffix string
		count                      int
	}{
		{"branches", ssaconfig.GO, "app.go", "package main\nfunc origin()int{return 4}\nfunc observe(x int){}\nfunc run(v int){ k:=origin();_=k;x:=START\n", "if v==%d {x=x+1} else {x=x+2}\n", "observe(x)}", 260},
		{"inverted", ssaconfig.TS, "entry.js", "function origin(){return 5}function observe(n){}function run(v){const k=origin();let x=START;\n", "if(v!==%d){x=7+x}else{x=x-2}\n", "observe(x)}", 64},
		{"exceptions", ssaconfig.TS, "entry.ts", "function origin(){return 4}function observe(n:number){}function run(v:number){const k=origin();let x=START;\n" + strings.Repeat("try {\n", 32) + "x+=1;\n", "}catch(e%d){x=x+2}\n", "observe(x)}", 32},
		{"loops", ssaconfig.GO, "app.go", "package main\nfunc origin()int{return 1}\nfunc observe(n int){}\nfunc run(v int){ k:=origin();_=k;x:=START\n", "for v>%d {\n", "x+=1\n" + strings.Repeat("break\n}\n", 32) + "observe(x)}", 32},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%v", tc.name, want), func(t *testing.T) {
				initial := "v"
				if want {
					initial = "k"
				}
				var code strings.Builder
				code.WriteString(strings.Replace(tc.prefix, "START", initial, 1))
				for i := 0; i < tc.count; i++ {
					fmt.Fprintf(&code, tc.body, i)
				}
				code.WriteString(tc.suffix)
				checkObservedQueries(t, tc.lang, tc.file, code.String(), want, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

// Each member of the cycle has a direct base case and a tail call.
// Reading the same argument through a longer prefix cannot add a
// new dependency, but a distinct call must get a fresh binding.
func TestRecursiveScalarBindings(t *testing.T) {
	for _, n := range []int{3, 96, 272} {
		for _, keep := range []bool{false, true} {
			t.Run(fmt.Sprintf("ring_%d/%v", n, keep), func(t *testing.T) {
				var code strings.Builder
				code.WriteString("package p\nfunc origin()int{return 1}\nfunc observe(x int){}\n")
				for i := 0; i < n; i++ {
					fmt.Fprintf(&code, "func visit%d(n,x int)int{ if n<=0{return x};return visit%d(n-1,x+3) }\n", i, (i+1)%n)
				}
				arg, other := "9", "origin()"
				if keep {
					arg, other = other, arg
				}
				fmt.Fprintf(&code, "func run(n int){_=visit0(n,%s);observe(visit0(n,%s))}", other, arg)
				checkObservedQueries(t, ssaconfig.GO, "ring.go", code.String(), keep, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

func TestNestedLiteralSlots(t *testing.T) {
	for _, tc := range []struct{ file, open, close, read, init, other string }{
		{"field.js", "{slot:", "}", ".slot", "{x:origin(),z:4}", ".z"},
		{"element.js", "[", "]", "[0]", "[origin(),7]", "[1]"},
	} {
		for _, keep := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%v", tc.file, keep), func(t *testing.T) {
				const n = 512
				read := tc.other
				if keep {
					if tc.open == "[" {
						read = "[0]"
					} else {
						read = ".x"
					}
				}
				code := "function origin(){return 1}function observe(x){}const value=" + strings.Repeat(tc.open, n) + tc.init + strings.Repeat(tc.close, n) + ";observe(value" + strings.Repeat(tc.read, n) + read + ");"
				checkObservedQueries(t, ssaconfig.TS, tc.file, code, keep, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

// A constant folded from a shared expression still has operands. Each
// addition below uses its predecessor twice. Expanding every path would
// exceed the symbol search budget with only fourteen additions.
func TestScalarRegionSharedFolds(t *testing.T) {
	for _, c := range []struct {
		lang                       ssaconfig.Language
		file, prefix, step, suffix string
	}{
		{ssaconfig.GO, "main.go", "package main\nfunc origin()int{return 2}\nfunc observe(n int){}\nfunc main(){seed:=origin();_=seed;v:=1\n", "v=v+v\n", "observe(%s)}"},
		{ssaconfig.CSHARP, "App.cs", "class App {static int origin(){return 2;}static void observe(int n){}static void Main(){int seed=origin();int v=1;", "v=v+v;", "observe(%s);}}"},
		{ssaconfig.PYTHON, "app.py", "def origin():return 2\ndef observe(n):pass\nseed=origin()\nv=1\n", "v=v+v\n", "observe(%s)\n"},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", c.file, want), func(t *testing.T) {
				result := "v"
				if want {
					result = "v+seed"
				}
				src := c.prefix + strings.Repeat(c.step, 14) + fmt.Sprintf(c.suffix, result)
				checkObservedQueries(t, c.lang, c.file, src, want, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

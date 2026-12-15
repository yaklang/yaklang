package golang_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

// A return expression is assigned to the named result before the deferred
// calls run. Deferred arguments are evaluated earlier, at registration.
func TestGoDeferredResults(t *testing.T) {
	for _, tc := range []struct {
		name, signature, body, entry string
		want                         bool
	}{
		{"explicit", "(r int)", "r=origin();defer func(){r=3}();return r", "observe(f())", false},
		{"bare", "(r int)", "r=origin();defer func(){r=3}();return", "observe(f())", false},
		{"return expression", "(r int)", "defer func(){r=4}();return origin()", "observe(f())", false},
		{"unrelated local", "int", "r:=origin();defer func(){r=7}();return r", "observe(f())", true},
		{"other result", "(r int,s int)", "r=origin();defer func(){s=4}();return r,2", "a,_:=f();observe(a)", true},
		{"second result", "(r int,s int)", "s=origin();defer func(){s=4}();return 2,s", "_,b:=f();observe(b)", false},
		{"late assignment", "(r int)", "defer func(){r=origin()}();return 4", "observe(f())", true},
		{"copy from capture", "(r int)", "x:=origin();defer func(){r=x}();return 4", "observe(f())", true},
		{"save argument", "(r int)", "x:=origin();defer func(n int){r=n}(x);x=3;return 4", "observe(f())", true},
		{"late capture", "(r int)", "x:=origin();defer func(){r=x}();x=3;return 4", "observe(f())", false},
		{"overwrite last", "(r int)", "defer func(){r=1}();defer func(){r=origin()}();return 4", "observe(f())", false},
		{"overwrite first", "(r int)", "defer func(){r=origin()}();defer func(){r=1}();return 4", "observe(f())", true},
		{"read result", "(r int)", "defer func(){r=r+1}();return origin()", "observe(f())", true},
		{"shadowed", "(r int)", "r=origin();{r:=1;defer func(){r=3}();_=r};return r", "observe(f())", true},
		{"read modified result", "(r int)", "defer func(){r=r*2+1}();return origin()", "observe(f())", true},
		{"copy between results", "(r int,s int)", "defer func(){r=s}();return 2,origin()", "a,_:=f();observe(a)", true},
		{"chained updates", "(r int,s int)", "defer func(){r=s}();defer func(){s=origin()}();return 2,3", "a,_:=f();observe(a)", true},
		{"deferred swap", "(r int,s int)", "defer func(){r,s=s,r}();return origin(),2", "_,b:=f();observe(b)", true},
		{"swapped out", "(r int,s int)", "defer func(){r,s=s,r}();return origin(),2", "a,_:=f();observe(a)", false},
		{"registration before assignment", "(r int)", "x:=3;defer func(){r=x}();x=origin();return", "observe(f())", true},
		{"deferred early argument", "(r int)", "x:=3;defer func(n int){r=n}(x);x=origin();return", "observe(f())", false},
		{"shadowed captured input", "(r int)", "x:=origin();defer func(){r=x}();{x:=3;_=x;return 4}", "observe(f())", true},
		{"shadowed captured input reversed", "(r int)", "x:=5;defer func(){r=x}();{x:=origin();_=x;return 4}", "observe(f())", false},
		{"defer variable", "(r int)", "set:=func(){r=7};defer set();return origin()", "observe(f())", false},
		{"conditional", "(r int)", "r=origin();if enabled{defer func(){r=2}()};return r", "observe(f())", true},
		{"conditional value", "(r int)", "if enabled{defer func(){r=origin()}()};return 4", "observe(f())", true},
		{"registration before branches", "(r int)", "x:=2;if enabled{x=3};defer func(){r=1}();if enabled{return origin()};return x", "observe(f())", false},
		{"unreachable registration", "(r int)", "if enabled{defer func(){r=origin()}();panic(1)};return 3", "observe(f())", false},
		{"constant guard", "(r int)", "x:=origin();if false{defer func(){r=x}()};return 3", "observe(f())", false},
		{"definite guard", "(r int)", "if true{defer func(){r=2}()};return origin()", "observe(f())", false},
		{"skipped on early return", "(r int)", "if enabled{return origin()};defer func(){r=4}();return 2", "observe(f())", true},
		{"inner assignment", "(r int)", "x:=origin();defer func(){r=x}();{x=4};return", "observe(f())", false},
		{"inner assignment inverse", "(r int)", "x:=5;defer func(){r=x}();{x=origin()};return", "observe(f())", true},
		{"only after return", "(r int)", "defer func(){r=origin()}();observe(r);return 4", "_=f()", false},
		{"before return", "(r int)", "r=origin();defer func(){r=4}();observe(r);return 2", "_=f()", true},
		{"mixed invocation", "(r int)", "update:=func(){r=origin()};defer update();update();observe(r);return 4", "_=f()", true},
		{"deferred closure alias", "(r int)", "update:=func(){r=origin()};defer update();observe(r);return 4", "_=f()", false},
		{"different branches", "(r int)", "if enabled{defer func(){r=2}();return origin()};return 4", "observe(f())", false},
		{"register and skip", "(r int)", "if enabled{defer func(){r=4}()};return origin()", "observe(f())", true},
		{"shadowed panic", "(r int)", "panic:=func(x int){};panic(1);return origin()", "observe(f())", true},
		{"panic in branch", "(r int)", "x:=origin();if enabled{r=x;panic(1)};return r", "observe(f())", false},
		{"concurrent panic", "(r int)", "go panic(1);return origin()", "observe(f())", true},
		{"recovered", "(r int)", "defer func(){if recover()!=nil{r=origin()}}();panic(1)", "observe(f())", true},
		{"recovered result", "(r int)", "defer func(){recover()}();r=origin();panic(2)", "observe(f())", true},
		{"normal return skips recovery", "(r int)", "defer func(){if recover()!=nil{r=origin()}}();return 4", "observe(f())", false},
		{"recover inverse", "(r int)", "defer func(){if nil==recover(){r=origin()}}();panic(1)", "observe(f())", false},
		{"recover inverse normal", "(r int)", "defer func(){if nil==recover(){r=origin()}}();return 2", "observe(f())", true},
		{"recovered overwrite", "(r int)", "defer func(){recover();r=4}();r=origin();panic(1)", "observe(f())", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := fmt.Sprintf(`package main
func origin() int{return 9}
func observe(x int){}
func f()%s{%s}
func main(){%s}
`, tc.signature, tc.body, tc.entry)
			if strings.Contains(tc.body, "enabled") {
				src = strings.NewReplacer("func f()", "func f(enabled bool)", "func main()", "func run(enabled bool)", "observe(f())", "observe(f(enabled))").Replace(src)
			}
			flow.CheckQueries(t, ssaconfig.GO, "main.go", src, tc.want, flow.Backward, flow.Forward)
		})
	}
}

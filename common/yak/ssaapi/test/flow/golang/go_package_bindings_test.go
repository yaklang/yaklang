package golang_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestGoDiscardedInitializers(t *testing.T) {
	const library = `package main
func origin() int { return 9 }
func observe(x int) {}
func pair(a,b int) (int,int) { return a,b }
`
	for _, tc := range []struct{ name, declarations, body string }{
		{"effect", "func publish(v int) int { observe(v); return v }\nvar _=publish(LEFT)", "_=RIGHT"},
		{"first", "var _,saved = pair(RIGHT,LEFT)", "observe(saved)"},
		{"last", "var saved,_ = pair(LEFT,RIGHT)", "observe(saved)"},
		{"local", "var _=3", "_,r:=pair(RIGHT,LEFT); observe(r)"},
		{"getter", "var saved=LEFT\nfunc read()int{return saved}", "saved:=RIGHT; _=saved; observe(read())"},
		{"shadow", "var saved=LEFT\nfunc read()int{return saved}\nfunc show(saved int){observe(read())}", "show(RIGHT)"},
		{"nested", "var saved=LEFT\nfunc read()int{return saved}", "saved:=0; { saved=RIGHT }; _=saved; observe(read())"},
		{"init", "var saved=LEFT\nfunc init(){saved:=RIGHT;_=saved}", "observe(saved)"},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				a, b := "origin()", "3"
				if !want {
					a, b = b, a
				}
				replace := strings.NewReplacer("LEFT", a, "RIGHT", b)
				flow.CheckFiles(t, ssaconfig.GO, map[string]string{
					"lib.go":  library + replace.Replace(tc.declarations),
					"main.go": "package main\nfunc main(){" + replace.Replace(tc.body) + "}",
				}, want, flow.Backward, flow.Forward)
			})
		}
	}
}

// Reading one field through a pointer must not snapshot the whole
// pointee when a comma-ok status is discarded. The former spurious
// package store exhausted the member budget even with one field read.
func TestGoReturnedPointerSelection(t *testing.T) {
	for _, tc := range []struct{ name, parameter, expr, setup, arg string }{
		{"address", "*Row", "q,1", "", "&row"},
		{"interface", "interface{}", "q.(*Row)", "", "&row"},
		{"boxed", "*Box", "(*q.item).(*Row)", "var x interface{}=&row;", "&Box{&x}"},
	} {
		fields := ""
		if tc.name == "boxed" {
			var extra strings.Builder
			for i := 0; i < 512; i++ {
				fmt.Fprintf(&extra, "f%d int\n", i)
			}
			fields = extra.String()
		}
		for _, field := range []string{"Name", "Size"} {
			t.Run(tc.name+"/"+field, func(t *testing.T) {
				files := map[string]string{
					"lib.go": fmt.Sprintf(`package main
var _=0
type Row struct{ Name,Size int
%s }
type Box struct{item *interface{}}
func origin()int{return 3}
func observe(x int){}
func unwrap(q %s)*Row{p,_:=%s;return p}
func pass(q %s)*Row{return unwrap(q)}
`, fields, tc.parameter, tc.expr, tc.parameter),
					"main.go": fmt.Sprintf(`package main
func main(){row:=Row{Name:origin()};%s p:=pass(%s);observe(p.%s)}
`, tc.setup, tc.arg, field),
				}
				flow.CheckFiles(t, ssaconfig.GO, files, field == "Name", flow.Backward, flow.Forward)
			})
		}
	}
}

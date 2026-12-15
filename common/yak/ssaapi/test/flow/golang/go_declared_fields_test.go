package golang_test

import (
	"fmt"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestGoSharedStructFlow(t *testing.T) {
	for _, tc := range []struct{ name, parameter, value string }{
		{"copy", "model.Pair", "v"},
		{"address", "*model.Pair", "&v"},
		{"literal", "model.Pair", "model.Pair{Data:origin(),Count:3}"},
	} {
		for _, field := range []string{"Data", "Count"} {
			t.Run(tc.name+"/"+field, func(t *testing.T) {
				setup := "v:=model.Pair{Data:origin(),Count:3};"
				if tc.name == "literal" {
					setup = ""
				}
				files := map[string]string{
					"go.mod":        "module sample.local/project\n\ngo 1.21\n",
					"model/pair.go": "package model\ntype Pair struct{Data int;Count int}\n",
					"view/read.go": fmt.Sprintf(`package view
import "sample.local/project/model"
func Read(v %s)int{return v.%s}
`, tc.parameter, field),
					"stats/reset.go": `package stats
import "sample.local/project/model"
func Reset(v *model.Pair){ v.Data=9; v.Count=0 }
`,
					"cmd/main.go": fmt.Sprintf(`package main
import "sample.local/project/model"
import "sample.local/project/view"
func origin()int{return 7}
func observe(n int){}
func main(){%sobserve(view.Read(%s))}
`, setup, tc.value),
				}
				flow.CheckFiles(t, ssaconfig.GO, files, field == "Data", flow.Backward, flow.Forward)
			})
		}
	}
}

func TestGoLiteralKeepsDeclaringMethod(t *testing.T) {
	for _, tc := range []struct{ name, expr string }{
		{"direct", "pair.Pair{A:x,B:y}.Pick()"},
		{"other-package", "other.Pair{A:y,B:x}.Pick()"},
		{"local", "Pair{A:x,B:y}.Pick()"},
	} {
		for _, first := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%v", tc.name, first), func(t *testing.T) {
				x, y := "origin()", "0"
				if !first {
					x, y = y, x
				}
				files := map[string]string{
					"go.mod": "module sample.local/p\n\ngo 1.21\n",
					"pair/pair.go": `package pair
type Pair struct{ A,B int }
func(p Pair) Pick()int{return p.A}`,
					"other/pair.go": `package other
type Pair struct{ A,B int }
func(p Pair) Pick()int{return p.B}`,
					"main.go": fmt.Sprintf(`package main
import("sample.local/p/pair";"sample.local/p/other")
type Pair struct{ A,B int }
func(p Pair) Pick()int{return p.A}
func origin()int{return 7}
func observe(n int){}
func main(){
 _=other.Pair{A:4,B:2}
 _=pair.Pair{A:1,B:3}
 x,y:=%s,%s
 observe(%s)
}`, x, y, tc.expr),
				}
				flow.CheckFiles(t, ssaconfig.GO, files, first, flow.Backward, flow.Forward)
			})
		}
	}
}

func TestGoRootLibraryWithoutModule(t *testing.T) {
	for _, stmt := range []string{`import "example.local/lib/pair"`, `import pair "example.local/pair"`} {
		for _, field := range []string{"First", "Second"} {
			t.Run(stmt+"/"+field, func(t *testing.T) {
				files := map[string]string{
					"pair.go": fmt.Sprintf(`package pair
type Pair struct{ First,Second int }
func Select(a,b int)int{p:=Pair{First:a,Second:b};return p.%s}`, field),
					"client/use.go": fmt.Sprintf(`package client
%s
func origin()int{return 9}
func observe(n int){}
func run(){observe(pair.Select(origin(),0))}`, stmt),
				}
				flow.CheckFiles(t, ssaconfig.GO, files, field == "First", flow.Backward, flow.Forward)
			})
		}
	}
}

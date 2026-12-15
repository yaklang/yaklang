package control_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestNestedLoopFieldBindings(t *testing.T) {
	for _, field := range []string{"Key", "Other"} {
		for _, read := range []string{"use(b.Item.Key);use(p.Other)", "use(p.Other);use(b.Item.Key)", "use(b.Item.Other);use(p.Key)"} {
			t.Run("go/"+read+"/"+field, func(t *testing.T) {
				files := map[string]string{
					"item.go": "package main\ntype Payload struct{ Key,Other int }\ntype Box struct{ Item Payload }\n",
					"main.go": `package main
func origin()int{return 7}
func observe(x int){}
func use(x int){}
func main(){
 p:=Payload{origin(),2}
 b:=Box{Item:p}
 for i:=0;i<2;i++{
  for j:=0;j<3;j++{` + read + `}
  use(b.Item.Key)
 }
 observe(b.Item.` + field + `)
}`,
				}
				flow.CheckFiles(t, ssaconfig.GO, files, field == "Key", flow.Backward, flow.Forward)
			})
		}
		t.Run("python/"+field, func(t *testing.T) {
			code := `def origin(): return 7
def observe(x): pass
def use(x): pass
def run(n):
 p={'Key':origin(),'Other':4}
 b={'Item':p}
 for a in range(n):
  for i in range(n):
   use(b['Item']['Key'])
   use(p['Other'])
  use(b['Item']['Key'])
 observe(b['Item']['FIELD'])
run(3)`
			flow.CheckQueries(t, ssaconfig.PYTHON, "main.py", strings.ReplaceAll(code, "FIELD", field), field == "Key", flow.Backward, flow.Forward)
		})
	}
}

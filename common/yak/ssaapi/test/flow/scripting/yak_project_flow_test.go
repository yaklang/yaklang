package scripting_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestYakProjectFunctionFlow(t *testing.T) {
	const lib = `origin = () => 7
readX = () => origin()
readY = () => 11`
	const entry = `observe = x => x
observe(view())`
	for _, tc := range []struct{ name, provider, service, caller string }{
		{"caller first", "z", "m", "a"},
		{"closure first", "m", "a", "z"},
		{"provider first", "a", "m", "z"},
	} {
		for _, name := range []string{"readX", "readY"} {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				files := map[string]string{
					tc.caller + ".yak":   entry,
					tc.service + ".yak":  "func view(){return " + name + "()}",
					tc.provider + ".yak": lib,
				}
				flow.CheckFiles(t, ssaconfig.Yak, files, name == "readX", flow.Backward, flow.Forward)
			})
		}
	}
	for _, tc := range []struct{ name, body, provider string }{
		{"alias", "f=pick\nobserve(f(FIRST,SECOND))", "pick=(a,b)=>a"},
		{"local definition", "pick=(a,b)=>a\nobserve(pick(FIRST,SECOND))", "pick=(a,b)=>b"},
		{"parameter", "run=(pick,a,b)=>pick(a,b)\nobserve(run((a,b)=>a,FIRST,SECOND))", "pick=(a,b)=>b"},
	} {
		for _, name := range []string{"FIRST", "SECOND"} {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				code := strings.ReplaceAll(tc.body, name, "origin()")
				code = strings.NewReplacer("FIRST", "2", "SECOND", "3").Replace(code)
				files := map[string]string{
					"a.yak": "origin=()=>3\nobserve=x=>x\n" + code,
					"z.yak": tc.provider,
				}
				flow.CheckFiles(t, ssaconfig.Yak, files, name == "FIRST", flow.Backward, flow.Forward)
			})
		}
	}
}

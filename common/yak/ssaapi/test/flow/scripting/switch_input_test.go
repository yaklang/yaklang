package scripting_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestYakSwitchInput(t *testing.T) {
	const pre = "origin=()=>13\nobserve=v=>v\n"
	for _, tc := range []struct{ name, key, body string }{
		{"group", "2", "case 1:\n out=y\ncase 3,2:\n out=x\ncase 6:\n out=y\ndefault:\n out=y"},
		{"default", "7", "case 1:\n out=y\ndefault:\n out=x"},
		{"first", "false", "case false:\n out=x\ncase false:\n out=y\ndefault:\n out=y"},
		{"text", `"b"`, "case \"a\",\"b\":\n out=x\ncase \"c\":\n out=y"},
		{"no default", "0", "case 1:\n out=y"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, want := range []bool{false, true} {
				args := "origin(),7"
				if !want {
					args = "7,origin()"
				}
				choose := "choose=(k,x,y)=>{\nout=x\nswitch k {\n" + tc.body + "\n}\nreturn out\n}\n"
				for _, name := range []string{"a.yak", "z.yak"} {
					files := map[string]string{"main.yak": pre + "observe(choose(" + tc.key + "," + args + "))\n", name: choose}
					flow.CheckFiles(t, ssaconfig.Yak, files, want, flow.Backward, flow.Forward)
				}
			}
		})
	}
	// Visiting the same branch from sibling calls must select
	// different inputs in one traversal.
	flow.CheckFiles(t, ssaconfig.Yak, map[string]string{"main.yak": pre + `choose=(key,x,y)=>{
 out=0
 switch key {
 case 1:
 out=x
 case 2:
 out=y
 default:
 out=1
 }
 return out
}
v=origin()
observe(choose(1,9,v)+choose(2,v,9))
`}, false, flow.Backward, flow.Forward)
	// An unknown label preceding a known match can still be taken.
	// Fallthrough also invalidates the source-order mapping.
	for _, body := range []string{
		"case unknown:\n out=origin()\ncase 1:\n out=7",
		"case 1:\n out=origin()\n fallthrough\ncase 2:\n out=out+1",
	} {
		src := pre + `pick=unknown=>{
 out=0
 switch 1 {
 BODY
 default:
 out=7
 }
 observe(out)
}
`
		flow.CheckFiles(t, ssaconfig.Yak, map[string]string{"main.yak": strings.Replace(src, "BODY", body, 1)}, true, flow.Backward, flow.Forward)
	}
}

package jvm_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

// Distinct Java marker types can be structurally indistinguishable.
// Overload applicability depends on their declarations and supertypes.
func TestJavaNominalArgumentFlow(t *testing.T) {
	const symbols = "class Left {} class Right {} class Child extends Right {}"
	const left = "static int pass(Left tag,int n){return 1;}"
	const right = "static int pass(Right tag,int n){return n;}"
	const prefix = "class App {static int origin(){return 3;}static void observe(int x){}"
	for _, tc := range []struct {
		name, definitions, body string
		split                   bool
	}{
		{"direct", left + right, "observe(pass(new %s(),origin()));", false},
		{"reversed", right + left, "%s tag=new %s();observe(pass(tag,origin()));", false},
		{"qualified", left + right, "observe(App.pass(new %s(),origin()));", true},
		{"subtype", left + right, "observe(pass(new %s(),origin()));", true},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%v", tc.name, want), func(t *testing.T) {
				tag := "Left"
				if want {
					tag = "Right"
					if tc.name == "subtype" {
						tag = "Child"
					}
				}
				body := strings.ReplaceAll(tc.body, "%s", tag)
				files := map[string]string{"App.java": prefix + tc.definitions + "static void run(){" + body + "}}"}
				if tc.split {
					files["Types.java"] = symbols
				} else {
					files["App.java"] = symbols + files["App.java"]
				}
				flow.CheckFiles(t, ssaconfig.JAVA, files, want, flow.Backward, flow.Forward)
			})
		}
	}
}

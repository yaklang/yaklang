package scripting_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

const pythonFlowPrelude = "def origin(): return 7\ndef observe(x): pass\n"

func TestPythonBoundedIterations(t *testing.T) {
	for _, tc := range []struct{ name, code string }{
		{"single", "last=FIRST\nfor i in range(1):\n    before=last\n    last=SECOND\nobserve(before)"},
		{"backwards", "last=FIRST\nfor i in range(6,5,-1):\n    before=last\n    last=SECOND\nobserve(before)"},
		{"shadow", "def range(n): return [1,2]\nlast=SECOND\nfor i in range(1):\n    before=last\n    last=FIRST\nobserve(before)"},
		{"factory", "def make(): return [4,6]\nlast=SECOND\nfor i in make():\n    before=last\n    last=FIRST\nobserve(before)"},
		{"empty", "groups=[[],[FIRST],[SECOND]]\nout=[*g for g in groups if g]\nobserve(out[0])"},
		{"large", "x=FIRST\nfor i in range(5000):\n    x=x+1\nobserve(x)"},
		{"while", "i=3\nlast=FIRST\nwhile i>1:\n    before=last\n    last=SECOND\n    i-=2\nobserve(before)"},
		{"else", "x=SECOND\nfor i in range(0):\n    x=9\nelse:\n    x=FIRST\nobserve(x)"},
		{"break", "i=0\nx=FIRST\nwhile i<3:\n    i+=1\n    if i==1:\n        break\nelse:\n    x=SECOND\nobserve(x)"},
		{"flatten", "groups=[[SECOND],[FIRST]]\nout=[*g for g in groups]\nobserve(out[1])"},
		{"guard", "groups=[[SECOND],[FIRST]]\nout=[*g for g in groups if g]\nobserve(out[1])"},
		{"repeated", "groups=[[SECOND,FIRST]]\nout=[*g for g in groups for i in range(2)]\nobserve(out[3])"},
	} {
		for _, want := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				a, b := "seed", "3"
				if !want {
					a, b = b, a
				}
				body := strings.NewReplacer("FIRST", a, "SECOND", b).Replace(tc.code)
				code := pythonFlowPrelude + "def run():\n    seed=origin()\n    " + strings.ReplaceAll(body, "\n", "\n    ") + "\nrun()\n"
				flow.CheckQueries(t, ssaconfig.PYTHON, "loop.py", code, want, flow.Backward, flow.Forward)
			})
		}
	}
}

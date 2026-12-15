package scripting_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestPythonModernExpressions(t *testing.T) {
	for _, tc := range []struct {
		name, def, code string
		want            bool
	}{
		{"as", "def run():", "match v:\n    case _ as saved:\n        observe(saved)", true},
		{"group-as", "def run():", "match [v, 1]:\n    case [_, _] as pair:\n        observe(pair[0])", true},
		{"as-sibling", "def run():", "match [v, 1]:\n    case [_, _] as pair:\n        observe(pair[1])", false},
		{"as-guard", "def run():", "match v:\n    case _ as saved if observe(saved):\n        pass", true},
		{"as-other", "def run():", "match 2:\n    case _ as saved:\n        observe(saved)", false},
		{"as-sequence", "def run():", "match [v,1]:\n    case _ as left, _ as right:\n        observe(right)", false},
		{"as-first", "def run():", "match [v,1]:\n    case _ as left, _ as right:\n        observe(left)", true},
		{"bits", "def run():", "observe(v if 0x_FF_FF == 65535 else 1)", true},
		{"octal", "def run():", "observe(v if 0o7_7 == 77 else 1)", false},
		{"binary", "def run():", "observe(v if 0b_10_01 == 9 else 1)", true},
		{"exponent", "def run():", "observe(v if 1_2.0_0e0_1 == 12.0 else 1)", false},
		{"alias", "def run[T: int](x: T):", "type Alias[*Ts] = tuple[*Ts]\nobserve(v)", true},
		{"spread-arg", "def run[*Ts](*args: *Ts):", "observe(2)", false},
		{"async", "async def run(xs):", "vals = [observe(v) async for x in xs]", true},
		{"async-value", "async def run(xs):", "vals = {x:observe(v) async for x in xs}", true},
		{"async-shadow", "async def run(xs):", "vals = [observe(v) async for v in xs]", false},
		{"handler", "def run():", "try: work()\nexcept* ValueError as e: observe(v)", true},
		{"other-handler", "def run():", "try: work()\nexcept* ValueError: pass\nexcept* TypeError: observe(v)", true},
		{"unrelated-handler", "def run():", "try: work()\nexcept* ValueError: observe(2)", false},
		{"annotated-yield", "def run():", "x: int = yield observe(v)", true},
		{"yield", "def run():", "x = yield observe(v)", true},
		{"yield-expression", "def run():", "x = (yield observe(v))", true},
		{"send", "def run():", "x: int = yield v\nobserve(x)", false},
		{"send-untyped", "def run():", "x = yield v\nobserve(x)", false},
		{"spread", "def run():", "xs = [5, v]\nout = [1, *xs, 3]\nobserve(out[2])", true},
		{"spread-sibling", "def run():", "xs = [5, v]\nout = [1, *xs, 3]\nobserve(out[1])", false},
		{"tuple", "def run():", "xs = [5, v]\nout = (*xs, 3)\nobserve(out[1])", true},
		{"tuple-tail", "def run():", "xs = [5, v]\nout = (4, *xs, 3)\nobserve(out[3])", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code := pythonFlowPrelude + tc.def + "\n    v=origin()\n    " + strings.ReplaceAll(tc.code, "\n", "\n    ") + "\n"
			flow.CheckQueries(t, ssaconfig.PYTHON, "sample.py", code, tc.want, flow.Backward, flow.Forward)
		})
	}
}

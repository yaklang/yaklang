//go:build !irify_exclude

package erlang_test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestErlangInterproceduralFlow(t *testing.T) {
	const module = `-module(demo).
-export([run/0]).
-record(pair, {item, other}).
origin() -> 13.
observe(_Value) -> ok.
leaf(X) -> X + 1.
relay(X) -> leaf(X).
choose(N, X, Y) -> if N > 0 -> X; true -> Y end.
route(K, X, Y) -> case K of 1 -> 3; 2 -> X; _ -> Y end.
item(Pair) -> Pair#pair.item.
accumulate(0, _X, Sum) -> Sum;
accumulate(N, X, Sum) -> accumulate(N-1, X, Sum+leaf(X)).
run() ->
    Input = origin(),
    Left = relay(Input),
    Right = relay(7),
`
	for _, tc := range []struct {
		name, expr string
		want       bool
	}{
		{"nested return", "Left", true},
		{"sibling call", "Right", false},
		{"if true", "choose(1, Input, 7)", true},
		{"if false", "choose(0, Input, 7)", false},
		{"if fallback", "choose(0, 7, Input)", true},
		{"recursive step", "accumulate(3, Input, 0)", true},
		{"base case", "accumulate(0, Input, 0)", false},
		{"comprehension", "[leaf(X) || X <- [Input]]", true},
		{"unused generator", "[leaf(7) || _ <- [Input]]", false},
		{"case first", "route(1, Input, 7)", false},
		{"case second", "route(2, Input, 7)", true},
		{"case wildcard", "route(9, 7, Input)", true},
		{"unselected wildcard", "route(2, 7, Input)", false},
		{"record field", "item(#pair{item = Input, other = 7})", true},
		{"unrelated field", "item(#pair{item = 7, other = Input})", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.CheckQueries(t, ssaconfig.ERLANG, "demo.erl", module+"    observe("+tc.expr+").\n", tc.want, flow.Backward, flow.Forward)
		})
	}
}

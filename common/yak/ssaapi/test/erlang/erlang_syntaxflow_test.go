//go:build !irify_exclude

package erlang_test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestErlangValueFlow(t *testing.T) {
	const module = `-module(demo).
-export([run/0]).
origin() -> 13.
observe(_Value) -> ok.
pick(X) -> X.
pick(_X, Y) -> Y.
run() ->
    Input = origin(),
`
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"unary function", `observe(pick(Input)).`, true},
		{"binary function", `observe(pick(Input, 7)).`, false},
		{"function reference", `F = fun pick/2, observe(F(7, Input)).`, true},
		{"map field", `M = #{item => Input, other => 7}, observe(maps:get(item, M)).`, true},
		{"unrelated map field", `M = #{item => Input, other => 7}, observe(maps:get(other, M)).`, false},
		{"list index", `observe(lists:nth(2, [7, Input])).`, true},
		{"different list index", `observe(lists:nth(1, [7, Input])).`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.CheckQueries(t, ssaconfig.ERLANG, "demo.erl", module+tc.body+"\n", tc.want, flow.Backward, flow.Forward)
		})
	}
}

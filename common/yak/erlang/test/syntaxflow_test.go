package test

import (
	"testing"

	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	ssatest "github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func TestErlangSyntaxFlow(t *testing.T) {
	t.Run("basic dataflow reaches literal", func(t *testing.T) {
		checkSyntaxFlow(t, `
-module(m).
main() ->
  A = 7,
  println(A),
  ok.
`, `println(* #-> * as $source)`, map[string][]string{"source": {"7"}})
	})
	t.Run("case and if flow", func(t *testing.T) {
		checkSyntaxFlowContain(t, `
-module(m).
main() ->
  A = 7,
  B = case A of
        7 -> 9;
        _ -> 0
      end,
  println(B),
  ok.
`, `println(* #-> * as $source)`, map[string][]string{"source": {"9"}})
	})
	t.Run("function definition and call", func(t *testing.T) {
		checkSyntaxFlowContain(t, `
-module(m).
id(X) -> X.
main() ->
  V = id(9),
  println(V),
  ok.
`, `println(* #-> * as $source)`, map[string][]string{"source": {"9"}})
	})
	t.Run("multi file project", func(t *testing.T) {
		vf := filesys.NewVirtualFs()
		vf.AddFile("display.erl", `-module(display).
-export([emit/1, emit/2]).
emit(Value) -> println(Value).
emit(_Unused, Value) -> println(Value).
`)
		vf.AddFile("app.erl", `-module(app).
emit(First, _Second) -> println(First).
main() ->
  display:emit(17),
  display:emit(7, 42),
  F = fun display:emit/2,
  F(8, 43),
  emit(19, 9).
`)
		ssatest.CheckSyntaxFlowWithFS(t, vf, `println(* #-> * as $source)`, map[string][]string{
			"source": {"17", "42", "43", "19"},
		}, false, ssaapi.WithLanguage(ssaconfig.ERLANG), ssaapi.WithStrictMode(true))
	})
}

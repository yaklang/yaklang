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
		vf.AddFile("main.erl", "-module(main).\nmain() ->\n  X = 42,\n  println(X),\n  ok.\n")
		ssatest.CheckSyntaxFlowWithFS(t, vf, `println(* #-> * as $source)`, map[string][]string{"source": {"42"}}, true, ssaapi.WithLanguage(ssaconfig.ERLANG))
	})
}

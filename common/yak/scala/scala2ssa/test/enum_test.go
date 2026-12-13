package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/scala/scala2ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func TestScalaEnumMembersAndCommas(t *testing.T) {
	code := `
enum State:
  case First, Second, Third
  case Extra(n: Int)
  case Final
  def select(n: Int): Int = n
def run(): Unit =
  beginning(State.First.ordinal)
  middle(State.Second.ordinal)
  last(State.Final.ordinal)
  result(State.Third.select(
    72,
  ))
`
	ssatest.CheckSyntaxFlow(t, code, `beginning(* #-> * as $first)
middle(* #-> * as $second)
last(* #-> * as $last)
result(* #-> * as $selected)`, map[string][]string{"first": {"0"}, "second": {"1"}, "last": {"4"}, "selected": {"72"}}, ssaapi.WithLanguage(ssaconfig.SCALA))
}

func TestScalaTrailingSeparators(t *testing.T) {
	for _, code := range []string{
		"def call(a: Int,\n b: Int,\n) = a+b",
		"def go = f(\n  1,\n  2,\n)",
		"def go = f(\n  1, // final item\n)",
		"def go = f[\n  Int,\n](1)",
		"enum Color:\n  case Black, White\n  def next = White",
	} {
		_, err := scala2ssa.Frontend(code)
		require.NoError(t, err, code)
	}
	for _, code := range []string{"def go = f(,)", "def go = f(,\n)", "def go = f(1,,\n)", "def go = f(1,)"} {
		_, err := scala2ssa.Frontend(code)
		require.Error(t, err, code)
	}
}

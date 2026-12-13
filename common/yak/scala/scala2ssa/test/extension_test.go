package test

import (
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
	"testing"
)

func TestScalaExtensionArguments(t *testing.T) {
	ssatest.CheckSyntaxFlow(t, `
object Example:
  def run(): Unit =
    val x = 21
    fromReceiver(x.select(72))
    fromArgument(x.second(71))
    fromProperty(x.identity)
  extension (value: Int)
    def select(next: Int): Int = value
    def second(next: Int): Int = next
    def identity: Int = value
`, `fromReceiver(* #-> * as $receiver)
fromArgument(* #-> * as $argument)
fromProperty(* #-> * as $property)`, map[string][]string{"receiver": {"21"}, "argument": {"71"}, "property": {"21"}}, ssaapi.WithLanguage(ssaconfig.SCALA))
}

func TestScalaExtensionScope(t *testing.T) {
	ssatest.CheckSyntaxFlow(t, `
object First:
  extension (v: Int) def pick(n: Int): Int = v
  def run(): Unit =
    val x = 2
    first(x.pick(8))
object Second:
  extension (v: Int) def pick(n: Int): Int = n
  def run(): Unit =
    val x = 3
    second(x.pick(9))
`, `first(* #-> * as $one)
second(* #-> * as $two)`, map[string][]string{"one": {"2"}, "two": {"9"}}, ssaapi.WithLanguage(ssaconfig.SCALA))
}

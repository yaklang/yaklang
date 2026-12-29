package test

import (
	"testing"

	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	ssatest "github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func TestRubySyntaxFlow(t *testing.T) {
	t.Run("basic dataflow reaches literal", func(t *testing.T) {
		checkSyntaxFlow(t, `
a = 7
puts a
`, `println(* #-> * as $source)`, map[string][]string{"source": {"7"}})
	})
	t.Run("if and while flow", func(t *testing.T) {
		checkSyntaxFlowContain(t, `
x = 1
if x < 3
  x = 7
end
while x < 10
  x = x + 1
end
puts x
`, `println(* #-> * as $source)`, map[string][]string{"source": {"7"}})
	})
	t.Run("method definition and call", func(t *testing.T) {
		checkSyntaxFlowContain(t, `
def id(a)
  return a
end
x = id(9)
puts x
`, `println(* #-> * as $source)`, map[string][]string{"source": {"9"}})
	})
	t.Run("array element dataflow", func(t *testing.T) {
		checkSyntaxFlowContain(t, `
arr = [42]
puts arr[0]
`, `println(* #-> * as $source)`, map[string][]string{"source": {"42"}})
	})
	t.Run("multi file project", func(t *testing.T) {
		vf := filesys.NewVirtualFs()
		vf.AddFile("display.rb", `class Display
  def emit(unused, value)
    puts value
  end
end
`)
		vf.AddFile("main.rb", "require_relative 'display'\nDisplay.new.emit(7, 42)\n")
		ssatest.CheckSyntaxFlowWithFS(t, vf, `println(* #-> * as $source)`, map[string][]string{"source": {"42"}}, false, ssaapi.WithLanguage(ssaconfig.RUBY), ssaapi.WithStrictMode(true))
	})
}

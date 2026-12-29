package test

import (
	"testing"

	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	ssatest "github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func TestRSyntaxFlow(t *testing.T) {
	t.Run("basic dataflow reaches literal", func(t *testing.T) {
		checkSyntaxFlow(t, `
a <- 7
print(a)
`, `println(* #-> * as $source)`, map[string][]string{"source": {"7"}})
	})
	t.Run("condition and loop retain assignments", func(t *testing.T) {
		checkSyntaxFlowContain(t, `
x <- 1
if (x < 3) {
  x <- 7
}
while (x < 10) {
  x <- x + 1
}
for (i in 1:3) {
  x <- x + i
}
print(x)
`, `println(* #-> * as $source)`, map[string][]string{"source": {"7"}})
	})
	t.Run("function definition and call", func(t *testing.T) {
		checkSyntaxFlowContain(t, `
f <- function(a, b) {
  return(a + b)
}
x <- f(1, 2)
print(x)
`, `f(* as $arg)`, map[string][]string{"arg": {"1"}})
	})
	t.Run("multi file project", func(t *testing.T) {
		vf := filesys.NewVirtualFs()
		vf.AddFile("display.R", "emit <- function(unused, value) print(value)\n")
		vf.AddFile("main.r", "source('display.R')\nemit(7, 42)\n")
		ssatest.CheckSyntaxFlowWithFS(t, vf, `println(* #-> * as $source)`, map[string][]string{"source": {"42"}}, false, ssaapi.WithLanguage(ssaconfig.R), ssaapi.WithStrictMode(true))
	})
}

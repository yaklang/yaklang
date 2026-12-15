package jvm_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestScalaMultilineValueFlow(t *testing.T) {
	for _, tc := range []struct{ name, method string }{
		{"result type", "def pick(n: Int):\n    Int = n + 1"},
		{"result and body", "def pick(n: Int):\n    Int =\n      n + 1"},
		{"nested body", "def pick(n: Int): Int = {\n    val 结果 =\n      n + 1\n    结果\n  }"},
		{"supplementary identifier", "def pick(𐐀: Int) = 𐐀 + 1"},
	} {
		for _, arg := range []string{"input", "4"} {
			t.Run(tc.name+"/"+arg, func(t *testing.T) {
				src := fmt.Sprintf(`package example
object Source {
  def origin(): Int = 7
  %s
  def read(): Int = {
    val input = origin()
    pick(%s)
  }
}`, tc.method, arg)
				flow.CheckFiles(t, ssaconfig.SCALA, map[string]string{
					"a/Use.scala": `package example
object Use { def observe(n: Int): Unit = (); def run(): Unit = observe(Source.read()) }`,
					"b/Source.scala": src,
				}, arg == "input", flow.Backward, flow.Forward)
			})
		}
	}
}

func TestScalaRawStringDelimiters(t *testing.T) {
	for _, tc := range []struct{ literal, body string }{
		{`"a"`, "a"},
		{`"""a"""`, "a"},
		{`"""a""""`, `a"`},
		{`""""a""""`, `"a"`},
		{`"""a"""""`, `a""`},
		{"\"\"\"a\nb\"\"\"", "a\nb"},
	} {
		t.Run(tc.literal, func(t *testing.T) {
			src := "object Use { def observe(x: String): Unit = (); def run(): Unit = observe(" + tc.literal + ") }"
			flow.WithProgram(t, ssaconfig.SCALA, func(t *testing.T, opts ...ssaconfig.Option) (*ssaapi.Program, error) {
				return ssaapi.Parse(src, opts...)
			}, func(t *testing.T, p *ssaapi.Program) {
				r, err := p.SyntaxFlowWithError(`observe(* as $value)`)
				require.NoError(t, err)
				require.Empty(t, r.GetErrors())
				require.False(t, r.IsIncomplete())
				values := r.GetValues("value")
				require.Len(t, values, 1)
				require.Equal(t, tc.body, values[0].GetConstValue())
			})
		})
	}
}

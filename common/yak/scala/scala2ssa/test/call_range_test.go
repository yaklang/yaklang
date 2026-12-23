package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func TestScalaCallRanges(t *testing.T) {
	const code = `object Sample {
  def probeMark(x: Int): Int = x
  def use(): Unit = {
    // probeMark(303)
    probeMark(101)
    probeMark(202)
    probeMark(probeMark(404))
  }
}`
	ssatest.CheckResult(t, code, "probeMark(* as $args) as $calls", func(res *ssaapi.SyntaxFlowResult) {
		var spans []string
		for _, call := range res.GetValues("calls") {
			r := call.GetRange()
			require.NotNil(t, r)
			spans = append(spans, r.GetText())
		}
		require.ElementsMatch(t, []string{
			"probeMark(101)", "probeMark(202)",
			"probeMark(404)", "probeMark(probeMark(404))",
		}, spans)
	}, nil, []ssaconfig.Option{ssaapi.WithLanguage(ssaconfig.SCALA)})
}

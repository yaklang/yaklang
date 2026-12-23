package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func TestKotlinCallRanges(t *testing.T) {
	const code = `fun probeMark(x: Int): Int = x
val first = probeMark(101)
fun second() = probeMark(202)
fun nested() {
    val result = probeMark(probeMark(303))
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
			"probeMark(303)", "probeMark(probeMark(303))",
		}, spans)
	}, nil, []ssaconfig.Option{ssaapi.WithLanguage(ssaconfig.KOTLIN)})
}

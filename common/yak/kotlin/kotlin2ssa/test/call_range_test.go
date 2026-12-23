package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func TestKotlinElvisControlFlow(t *testing.T) {
	const code = `fun probeMark(x: Int): Int = x
fun early(input: Int?) {
    val n = input ?: return
    probeMark(n)
}
fun fallback(input: Int?) {
    probeMark(input ?: 37)
}
fun required(input: Int?) {
    val required = input ?: throw IllegalArgumentException()
    probeMark(required)
}
fun fixed() {
    probeMark(12 ?: probeMark(99))
}`
	ssatest.CheckResult(t, code, "probeMark(* as $args) as $calls", func(res *ssaapi.SyntaxFlowResult) {
		args := res.GetValues("args")
		require.Len(t, args, 4)
		require.Len(t, res.GetValues("calls"), 4)
		for _, call := range res.GetValues("calls") {
			arg := call.GetOperand(1)
			require.NotNil(t, arg)
			switch call.GetRange().GetText() {
			case "probeMark(n)", "probeMark(required)":
				require.True(t, arg.IsParameter())
			case "probeMark(input ?: 37)":
				require.True(t, arg.IsPhi())
				require.Len(t, arg.GetOperands(), 2)
			case "probeMark(12 ?: probeMark(99))":
				require.EqualValues(t, 12, arg.GetConstValue())
			default:
				t.Fatalf("unexpected call %v", call)
			}
		}
	}, nil, []ssaconfig.Option{ssaapi.WithLanguage(ssaconfig.KOTLIN)})
}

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

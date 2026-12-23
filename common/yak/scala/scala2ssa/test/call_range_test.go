package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func TestScalaBlockReceiverInStatementBranch(t *testing.T) {
	const code = `object Sample {
  def use(enabled: Boolean, flag: Boolean): Unit = {
    if (enabled) {
      val name = { if (flag) "left" else "right" }.normalize()
      consume(name)
    }
    done()
  }
}`
	ssatest.CheckResult(t, code, "normalize() as $calls", func(res *ssaapi.SyntaxFlowResult) {
		calls := res.GetValues("calls")
		require.Len(t, calls, 1)
		receiver := calls[0].GetCallee().GetObject()
		require.NotNil(t, receiver)
		require.True(t, receiver.IsPhi())
		var inputs []any
		for _, v := range receiver.GetOperands() {
			inputs = append(inputs, v.GetConstValue())
		}
		require.ElementsMatch(t, []any{"left", "right"}, inputs)
	}, nil, []ssaconfig.Option{ssaapi.WithLanguage(ssaconfig.SCALA)})
}

func TestScalaTemplateLambdaParamRange(t *testing.T) {
	const code = `object Sample {
  val callback = (value: String) => consume(value)
}`
	ssatest.CheckResult(t, code, "consume(* as $args)", func(res *ssaapi.SyntaxFlowResult) {
		args := res.GetValues("args")
		require.Len(t, args, 1)
		require.True(t, args[0].IsParameter())
		r := args[0].GetRange()
		require.NotNil(t, r)
		require.Contains(t, r.GetText(), "value")
	}, nil, []ssaconfig.Option{ssaapi.WithLanguage(ssaconfig.SCALA)})
}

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

package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestConditionalClassMethods(t *testing.T) {
	const code = `def observe(x):
    return x
class Plugin:
    if version:
        def first(self):
            observe(101)
    elif other:
        @staticmethod
        def second():
            observe(202)
    else:
        if extra:
            def third(self):
                observe(303)
`
	flow.WithProgram(t, ssaconfig.PYTHON, func(t *testing.T, opts ...ssaconfig.Option) (*ssaapi.Program, error) {
		return ssaapi.Parse(code, opts...)
	}, func(t *testing.T, p *ssaapi.Program) {
		res, err := p.SyntaxFlowWithError("observe(* as $args) as $calls")
		require.NoError(t, err)
		var lines, methods []int
		for _, v := range res.GetValues("calls") {
			require.NotNil(t, v.GetRange())
			lines = append(lines, v.GetRange().GetStart().GetLine())
			fn := v.GetFunction()
			require.NotNil(t, fn)
			require.NotNil(t, fn.GetRange())
			methods = append(methods, fn.GetRange().GetStart().GetLine())
		}
		require.ElementsMatch(t, []int{6, 10, 14}, lines)
		require.ElementsMatch(t, []int{5, 9, 13}, methods)
	})
}

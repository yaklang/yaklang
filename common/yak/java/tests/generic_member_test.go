package tests

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestJavaGenericMemberBodies(t *testing.T) {
	const code = `class Box {
    static void probeMark(int i) {}
    <T> Box(T input) { probeMark(101); }
    static <T> T identity(T input) { probeMark(202); return input; }
    public <T extends Number> T read(T input) { probeMark(303); return input; }
}
interface Source {
    void probeMark(int i);
    default <T> T load(T input) { probeMark(404); return input; }
}`
	flow.WithProgram(t, ssaconfig.JAVA, func(t *testing.T, opts ...ssaconfig.Option) (*ssaapi.Program, error) {
		return ssaapi.Parse(code, opts...)
	}, func(t *testing.T, p *ssaapi.Program) {
		result, err := p.SyntaxFlowWithError("probeMark(* as $args) as $calls")
		require.NoError(t, err)
		require.Empty(t, result.GetErrors())
		var lines []int
		for _, call := range result.GetValues("calls") {
			r := call.GetRange()
			require.NotNil(t, r)
			lines = append(lines, r.GetStart().GetLine())
		}
		require.ElementsMatch(t, []int{3, 4, 5, 9}, lines)
	})
}

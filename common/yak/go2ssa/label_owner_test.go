package go2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// Two functions in one Go source file may both call a loop Outer. A label
// builder stores the CFG cursor, so it cannot be reused by name across them.
func TestGoLabelBelongsToFunction(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile)
	require.NoError(t, err)
	p := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, filesys.NewVirtualFs(), "", 0)
	a, b := p.NewFunction("first"), p.NewFunction("second")
	front := &astbuilder{FunctionBuilder: a.GetOrCreateBuilder()}
	first := front.GetLabelByName("Outer")
	front.FunctionBuilder = b.GetOrCreateBuilder()
	second := front.GetLabelByName("Outer")
	require.NotSame(t, first, second)
	require.Same(t, b, second.GetBlock().GetFunc())
	front.FunctionBuilder = a.GetOrCreateBuilder()
	require.Same(t, first, front.GetLabelByName("Outer"))
}

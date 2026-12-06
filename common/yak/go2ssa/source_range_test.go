package go2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestDeferredGoBuilderPreservesDeclarationRange(t *testing.T) {
	config, err := ssaconfig.New(ssaconfig.ModeSSACompile)
	require.NoError(t, err)
	prog := ssa.NewProgram(config, ssa.ProgramCacheMemory, ssa.Application, filesys.NewVirtualFs(), ".", 0)
	fb := prog.GetAndCreateFunctionBuilder("", string(ssa.MainFunctionName))
	b := &astbuilder{FunctionBuilder: fb}
	decl := prog.CreateEditor([]byte("package first"), "first.go").GetFullRange()
	other := prog.CreateEditor([]byte("package second"), "second.go").GetFullRange()
	b.CurrentRange = decl
	saved := b.StoreFunctionBuilder()
	b.CurrentRange = other
	restore := b.SwitchFunctionBuilder(saved)
	require.Same(t, decl, b.GetCurrentRange(nil))
	restore()
	require.Same(t, other, b.GetCurrentRange(nil))
}

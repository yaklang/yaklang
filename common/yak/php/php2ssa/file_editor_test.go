package php2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestPHPFileBuildAfterIncludeUsesDeclaredFile(t *testing.T) {
	const src = "<?php\nfunction loaded() { return 1; }"
	ast, err := Frontend(src, nil)
	require.NoError(t, err)

	prog := ssa.NewProgram(nil, ssa.ProgramCacheMemory, ssa.Application, nil, "test", 0)
	prog.SetPreHandler(true)
	editor := prog.CreateEditor([]byte(src), "loaded.php")
	// An earlier include created this subprogram in the caller's context.
	caller := prog.CreateEditor([]byte("<?php require 'loaded.php';"), "index.php")
	prog.PushEditor(caller)
	child := prog.GetSubProgram(editor.GetPureSourceHash())
	child.GetAndCreateFunctionBuilder("", string(ssa.MainFunctionName))
	prog.PopEditor(false)

	b := prog.GetAndCreateFunctionBuilder("", string(ssa.MainFunctionName))
	b.SetEditor(editor)
	prog.PushEditor(editor)
	defer prog.PopEditor(false)
	require.NoError(t, Builder.BuildFromAST(ast, b))
	fn := child.GetExportValue("loaded")
	require.NotNil(t, fn)
	r := fn.GetRange()
	require.NotNil(t, r)
	require.Equal(t, "loaded.php", r.GetEditor().GetFilename())
	require.Contains(t, r.GetText(), "function loaded()")
}

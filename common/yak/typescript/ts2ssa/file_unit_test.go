package ts2ssa

import (
	"path"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestFileModulesBuildInTheirDirectoryBatch(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("modules"))
	require.NoError(t, err)
	app := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, filesys.NewVirtualFs(), ".", 0)
	app.SetConcurrentUnitBuild(true)
	app.SetPreHandler(true)
	main := app.GetAndCreateFunctionBuilder("", string(ssa.MainFunctionName))
	frontend := CreateBuilder()
	frontend.InitHandler(main)
	defer frontend.Clearup()
	const code = "export function value() { return 1 }"
	built := make(map[string]int)
	for _, file := range []string{"a/one.ts", "a/two.ts", "b/three.ts"} {
		key := "dir:" + path.Dir(file)
		owner := app.EnsureLibraryForCompileUnit(key)
		owner.BeginCompileUnit(key)
		fb := app.GetOrCreateUnitBuilder(key, main)
		editor := app.CreateEditor([]byte(code), file)
		fb.SetEditor(editor)
		tree, err := Frontend(code)
		require.NoError(t, err)
		require.NoError(t, frontend.BuildFromAST(tree, fb))
		owner.EndCompileUnit()
		lib, _ := app.GetLibrary(path.Join(editor.GetGlobalFolderPath(), editor.GetFilename()))
		require.NotNil(t, lib)
		lib.NewFunction("marker").AddLazyBuilder(func() { built[file]++ })
	}
	app.SetPreHandler(false)
	for _, lib := range app.ProgramsForCompileUnit("dir:a") {
		lib.LazyBuildCurrentProgram()
	}
	require.Equal(t, map[string]int{"a/one.ts": 1, "a/two.ts": 1}, built)
}

package ts2ssa

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestPreHandlerProjectIndexesTSConfigJSONC(t *testing.T) {
	const config = `// file header
{
  "compilerOptions": {
    "baseUrl": "https://example.test/\\" /* keep the slash */,
    "label": "escaped \" and /* literal */ and ,]",
    "paths": { "@app/*": ["./src/*", /* trailing comment */], },
  }, // object trailing comma
}`
	fs := filesys.NewVirtualFs()
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile)
	require.NoError(t, err)
	prog := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, fs, ".", 0)
	fb := prog.GetAndCreateFunctionBuilder("", string(ssa.MainFunctionName))
	editor := prog.CreateEditor([]byte(config), "frontend/tsconfig.json")
	require.NoError(t, CreateBuilder().PreHandlerProject(fs, nil, fb, editor))
	require.Equal(t, "https://example.test/\\", prog.GetProjectConfigValue("compilerOptions.baseUrl"))
	require.Equal(t, `escaped " and /* literal */ and ,]`, prog.GetProjectConfigValue("compilerOptions.label"))
	require.Equal(t, editor.GetUrl(), prog.GetProjectConfig("compilerOptions.baseUrl").Filepath)
	require.Equal(t, config, editor.GetSourceCode())
}

func TestNormalizeTSConfigKeepsOtherSyntaxErrors(t *testing.T) {
	for _, src := range []string{`{"x": 1,,}`, `{"x": [,]}`, `{"x": 1/* comment */2}`} {
		normalized, err := normalizeTSConfig(src)
		require.NoError(t, err)
		require.False(t, json.Valid(normalized), src)
	}
	_, err := normalizeTSConfig(`{} /* unterminated`)
	require.Error(t, err)
}

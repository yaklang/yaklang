package test

import (
	"embed"
	"io/fs"
	"path"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/erlang/erlang2ssa"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

//go:embed all:code
var codeFS embed.FS

func validateErlangSyntaxFixture(t *testing.T, codePath string, raw []byte, cache *ssa.AntlrCache) {
	t.Helper()
	tree, err := erlang2ssa.Frontend(string(raw), cache)
	require.NoError(t, err, "parse AST FrontEnd error: %s", codePath)
	require.NotNil(t, tree)
	if parser, ok := tree.GetParser().(interface{ ReleaseParseState() }); ok {
		parser.ReleaseParseState()
	}

	require.NotPanics(t, func() {
		vf := filesys.NewVirtualFs()
		vf.AddFile(path.Base(codePath), string(raw))
		progs, err := ssaapi.ParseProjectWithFS(vf,
			ssaapi.WithLanguage(ssaconfig.ERLANG),
			ssaapi.WithMemory(),
		)
		require.NoError(t, err, "build project fixture: %s", codePath)
		require.NotEmpty(t, progs)
		for _, diagnostic := range progs[0].GetErrors() {
			require.NotEqual(t, ssa.Error, diagnostic.Kind, diagnostic.String())
		}
	}, "build %s panicked", codePath)
}

func TestAllSyntaxForErlang_G4(t *testing.T) {
	builder, ok := erlang2ssa.CreateBuilder().(*erlang2ssa.SSABuilder)
	require.True(t, ok)
	defer builder.Clearup()
	cache := builder.GetAntlrCache()
	count := 0
	err := fs.WalkDir(codeFS, "code", func(codePath string, entry fs.DirEntry, walkErr error) error {
		require.NoError(t, walkErr)
		if entry.IsDir() || path.Ext(codePath) != ".erl" && path.Ext(codePath) != ".hrl" {
			return nil
		}
		raw, err := codeFS.ReadFile(codePath)
		require.NoError(t, err)
		count++
		t.Run(codePath, func(t *testing.T) {
			validateErlangSyntaxFixture(t, codePath, raw, cache)
		})
		return nil
	})
	require.NoError(t, err)
	require.Positive(t, count, "no Erlang fixtures found in code/")
}

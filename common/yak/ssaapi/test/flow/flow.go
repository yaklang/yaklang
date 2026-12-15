// Package flow checks the same data-flow observations in memory and after
// reopening a persisted SSA program. Language suites run as separate Go test
// packages so each suite has its own compilation and database lifetime.
package flow

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const Forward = `origin() as $source
observe(* as $argument) as $end
$source -{until: "* & $end"}-> as $reached`

const Backward = `origin() as $source
observe(* as $argument)
observe(* #{until: "* & $source"}-> as $reached)`

func Check(t *testing.T, lang ssaconfig.Language, filename, code string, want bool) {
	t.Helper()
	CheckQueries(t, lang, filename, code, want, Backward)
}

func CheckQueries(t *testing.T, lang ssaconfig.Language, filename, code string, want bool, queries ...string) {
	t.Helper()
	CheckFiles(t, lang, map[string]string{filename: code}, want, queries...)
}

func CheckFiles(t *testing.T, lang ssaconfig.Language, files map[string]string, want bool, queries ...string) {
	t.Helper()
	CheckCompilation(t, lang, func(t *testing.T, opts ...ssaconfig.Option) (*ssaapi.Program, error) {
		fs := filesys.NewVirtualFs()
		for _, filename := range utils.GetSortedMapKeys(files) {
			fs.AddFile(filename, files[filename])
		}
		t.Cleanup(func() {
			if t.Failed() {
				t.Logf("input: %v", files)
			}
		})
		ps, err := ssaapi.ParseProjectWithFS(fs, opts...)
		require.NoError(t, err)
		require.Len(t, ps, 1)
		return ps[0], nil
	}, want, queries...)
}

func CheckCompilation(t *testing.T, lang ssaconfig.Language, compile func(*testing.T, ...ssaconfig.Option) (*ssaapi.Program, error), want bool, queries ...string) {
	t.Helper()
	require.NotEmpty(t, queries)
	WithProgram(t, lang, compile, func(t *testing.T, p *ssaapi.Program) {
		t.Helper()
		for _, query := range queries {
			result, err := p.SyntaxFlowWithError(query)
			require.NoError(t, err)
			require.NotNil(t, result)
			require.Empty(t, result.GetErrors())
			require.False(t, result.IsIncomplete())
			// Missing code or a broken selector must fail even negative cases.
			require.Len(t, result.GetValues("source"), 1)
			require.Len(t, result.GetValues("argument"), 1)
			require.Equal(t, want, len(result.GetValues("reached")) > 0, "%s", query)
		}
	})
}

func WithProgram(t *testing.T, lang ssaconfig.Language, compile func(*testing.T, ...ssaconfig.Option) (*ssaapi.Program, error), check func(*testing.T, *ssaapi.Program)) {
	t.Helper()
	for _, mode := range []string{"memory", "reload"} {
		t.Run(mode, func(t *testing.T) {
			name := ""
			if mode == "reload" {
				name = uuid.NewString()
				defer ssadb.DeleteProgram(ssadb.GetDB(), name)
			}
			p, err := compile(t, ssaapi.WithLanguage(lang),
				ssaapi.WithMemory(mode == "memory"), ssaapi.WithEnableCache(false), ssaapi.WithProgramName(name))
			require.NoError(t, err)
			defer p.Close()
			diag := p.Program.CompileDiagnostics()
			require.False(t, diag.Incomplete(), "%+v", diag)
			if mode == "reload" {
				ssaapi.ProgramCache.Remove(name)
				defer ssaapi.ProgramCache.Remove(name)
				p, err = ssaapi.FromDatabase(name)
				require.NoError(t, err)
				defer p.Close()
				require.True(t, p.IsFromDatabase())
			}
			check(t, p)
		})
	}
}

package ssaapi_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestCompileInputAccounting(t *testing.T) {
	for _, lang := range []struct {
		language                      ssaconfig.Language
		file, excluded, library, code string
	}{
		{ssaconfig.GO, "app.go", "pkg/worker_test.go", "dep.go", "package sample\n"},
		{ssaconfig.TS, "app.js", "worker.test.js", "dep.js", "let n = 7;"},
	} {
		for _, disable := range []bool{false, true} {
			for _, mem := range []bool{true, false} {
				name := lang.file
				if disable {
					name += "/all"
				} else {
					name += "/defaults"
				}
				if mem {
					name += "/memory"
				} else {
					name += "/reload"
				}
				t.Run(name, func(t *testing.T) {
					fs := filesys.NewVirtualFs()
					fs.AddFile(lang.file, lang.code)
					fs.AddFile(lang.excluded, lang.code)
					fs.AddFile("node_modules/sub/"+lang.library, lang.code)
					fs.AddFile("empty"+lang.file, "")
					fs.AddFile("notes.txt", "comment")
					project := uuid.NewString()
					if !mem {
						defer ssadb.DeleteProgram(ssadb.GetDB(), project)
					}
					defer ssaapi.ProgramCache.Remove(project)
					var payload string
					ps, err := ssaapi.ParseProjectWithFS(fs, ssaapi.WithProgramName(project), ssaapi.WithLanguage(lang.language), ssaapi.WithMemory(mem), ssaapi.WithEnableCache(false), ssaapi.WithDisableDefaultCompileExcludes(disable),
						ssaapi.WithProcess(func(msg string, _ float64) {
							if rest, ok := strings.CutPrefix(msg, "ssa-compile-scale:"); ok {
								payload = rest
							}
						}))
					require.NoError(t, err)
					require.Len(t, ps, 1)
					got := ps[0].Program.CompileDiagnostics()
					ps[0].Close()
					want := ssa.CompileInputs{SourceFiles: 1, PlannedFiles: 1, ExcludedDirs: 1, ExcludedFiles: 1, EmptyFiles: 1}
					if disable {
						want = ssa.CompileInputs{SourceFiles: 3, PlannedFiles: 3, EmptyFiles: 1}
					}
					require.Equal(t, want, got.Inputs)
					require.False(t, got.Incomplete())
					require.True(t, got.Inputs.Filtered())
					var progress ssa.CompileInputs
					require.NoError(t, json.Unmarshal([]byte(payload), &progress))
					require.Equal(t, want, progress)
					if !mem {
						ssaapi.ProgramCache.Remove(project)
						again, err := ssaapi.FromDatabase(project)
						require.NoError(t, err)
						defer again.Close()
						require.Equal(t, got, again.Program.CompileDiagnostics())
					}
				})
			}
		}
	}
	require.False(t, ssa.CompileInputs{SourceFiles: 2, PlannedFiles: 2}.Filtered())
	require.True(t, ssa.CompileInputs{SourceFiles: 2, PlannedFiles: 1}.Filtered())
}

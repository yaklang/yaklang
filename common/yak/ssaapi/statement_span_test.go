package ssaapi_test

import (
	"fmt"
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

func TestStatementSourceSpans(t *testing.T) {
	for _, lang := range []struct {
		lang         ssaconfig.Language
		path, prefix string
	}{
		{ssaconfig.GO, "go.go", "package demo\nfunc report(n string){}\nfunc check(){\n"},
		{ssaconfig.TS, "check.js", "function report(n){}\nfunction check(){\n"},
		{ssaconfig.TS, "check.ts", "function report(n:string){}\nfunction check(){\n"},
	} {
		for _, literal := range []string{`"ok"`, `"界"`, `"a🤔"`} {
			for _, mem := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%s/memory=%v", lang.path, literal, mem), func(t *testing.T) {
					code := lang.prefix + "report(" + literal + ");\nreport(\"end\");\n}\n"
					vfs := filesys.NewVirtualFs()
					vfs.AddFile(lang.path, code)
					name := uuid.NewString()
					if !mem {
						defer ssadb.DeleteProgram(ssadb.GetDB(), name)
					}
					defer ssaapi.ProgramCache.Remove(name)
					ps, err := ssaapi.ParseProjectWithFS(vfs, ssaapi.WithLanguage(lang.lang), ssaapi.WithProgramName(name), ssaapi.WithMemory(mem), ssaapi.WithEnableCache(false))
					require.NoError(t, err)
					require.Len(t, ps, 1)
					p := ps[0]
					if !mem {
						p.Close()
						ssaapi.ProgramCache.Remove(name)
						p, err = ssaapi.FromDatabase(name)
						require.NoError(t, err)
					}
					defer p.Close()
					require.False(t, p.Program.CompileDiagnostics().Incomplete())
					result, err := p.SyntaxFlowWithError("report(* as $arg)")
					require.NoError(t, err)
					require.False(t, result.IsIncomplete())
					var got []string
					for _, v := range result.GetValues("arg") {
						r := v.GetRange()
						require.NotNil(t, r)
						got = append(got, r.GetText())
					}
					require.ElementsMatch(t, []string{literal, `"end"`}, got)
					seen := false
					p.Program.EachFunction(func(fn *ssa.Function) {
						if fn.GetName() != "check" {
							return
						}
						for _, id := range fn.Blocks {
							inst, _ := fn.GetInstructionById(id)
							b, ok := ssa.ToBasicBlock(inst)
							if !ok || b.GetRange() == nil {
								continue
							}
							r := b.GetRange()
							if !strings.Contains(r.GetText(), "report(") {
								continue
							}
							seen = true
							require.Equal(t, r.GetEndOffset(), r.GetEditor().GetOffsetByPosition(r.GetEnd()))
							require.Contains(t, r.GetText(), `report("end")`)
							require.NotContains(t, r.GetText(), "check()")
						}
					})
					require.True(t, seen)
				})
			}
		}
	}
}

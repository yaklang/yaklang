package ssaapi_test

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestCompileDiagnosticsSurviveReload(t *testing.T) {
	name := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), name)
	defer ssaapi.ProgramCache.Remove(name)
	for _, sep := range []string{" ", ";"} {
		check := func(p *ssaapi.Program) {
			result, err := p.SyntaxFlowWithError("absent() as $calls")
			require.NoError(t, err)
			require.Empty(t, result.GetValues("calls"))
			require.Equal(t, sep == " ", result.IsIncomplete())
		}
		fs := filesys.NewVirtualFs()
		fs.AddFile("file.go", "package lib\nfunc work(){n:=1"+sep+"println(n)}")
		fs.AddFile("other.go", "package lib\nfunc ok(){}")
		ps, err := ssaapi.ParseProjectWithFS(fs, ssaapi.WithLanguage(ssaconfig.GO), ssaapi.WithEnableCache(false), ssaapi.WithProgramName(name), ssaapi.WithMemory(false), ssaapi.WithIgnoreSyntaxError(true))
		require.NoError(t, err)
		require.Len(t, ps, 1)
		check(ps[0])
		before := ps[0].Program.CompileDiagnostics()
		require.Equal(t, sep == " ", before.Incomplete())
		ps[0].Close()
		ssaapi.ProgramCache.Remove(name)
		reloaded, err := ssaapi.FromDatabase(name)
		require.NoError(t, err)
		require.True(t, reloaded.IsFromDatabase())
		check(reloaded)
		after := reloaded.Program.CompileDiagnostics()
		reloaded.Close()
		ssaapi.ProgramCache.Remove(name)
		require.Equal(t, before, after)
	}
}

func TestNamedExportBindings(t *testing.T) {
	for _, tc := range []struct{ name, decl string }{
		{"list", "export { first, chosen, last }"},
		{"alias", "export { first as a, chosen as item, last as c }"},
		{"type-only", "type Shape = number; export { type Shape, chosen as item, first }"},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				picked, other := "origin()", "1"
				if !want {
					picked, other = other, picked
				}
				sym := "item"
				if tc.name == "list" {
					sym = "chosen"
				}
				flow.CheckFiles(t, ssaconfig.TS, map[string]string{
					"constants.ts": fmt.Sprintf("function origin(){return 9} const first=%s; const chosen=%s; const last=3; %s", other, picked, tc.decl),
					"usage.ts":     fmt.Sprintf("import {%s} from './constants'; function observe(x:number){} observe(%s)", sym, sym),
				}, want, flow.Backward, flow.Forward)
			})
		}
	}
}

func TestLuaReturnsAreChunkLocal(t *testing.T) {
	for _, end := range []string{"return 1", "return {}", "return function() return 2 end"} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", end, want), func(t *testing.T) {
				arg := "value"
				if !want {
					arg = "3"
				}
				flow.CheckFiles(t, ssaconfig.LUA, map[string]string{
					"a.lua": "local value = 9; " + end,
					"b.lua": "local value = origin(); maker()(value); observe(" + arg + "); return value",
					"c.lua": "local t = {}; return t",
				}, want, flow.Backward, flow.Forward)
			})
		}
	}
}

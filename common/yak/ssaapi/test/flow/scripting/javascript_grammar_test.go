package scripting_test

import (
	"fmt"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
	"testing"
)

func TestNamedSourceGrammarCache(t *testing.T) {
	key := func(lang ssaconfig.Language, path string) string {
		e := memedit.NewMemEditor("work()")
		e.SetUrl(path)
		cfg, err := ssaapi.DefaultConfig(ssaapi.WithLanguage(lang), ssaapi.WithEditor(e))
		require.NoError(t, err)
		defer cfg.Cleanup()
		return cfg.CalcHash()
	}
	for _, p := range []struct {
		lang ssaconfig.Language
		a, b string
	}{
		{ssaconfig.TS, "mod.js", "mod.ts"},
		{ssaconfig.TS, "mod.cjs", "mod.mjs"},
		{ssaconfig.TS, "mod.ts", "mod.tsx"},
		{ssaconfig.KOTLIN, "task.kt", "task.kts"},
	} {
		a := key(p.lang, p.a)
		require.Equal(t, a, key(p.lang, p.a))
		require.NotEqual(t, a, key(p.lang, p.b))
	}
}

func TestJavaScriptGrammarReload(t *testing.T) {
	for _, src := range []string{"function f(...r,x){}", "const y=0,z;", "obj?.x=1", "class A{m(){return this.#x}}"} {
		t.Run(src, func(t *testing.T) {
			parse := func(name string, memory, recoverErrors bool) (*ssaapi.Program, error) {
				e := memedit.NewMemEditor(src)
				e.SetUrl("lib/input.js")
				return ssaapi.ParseFromReader(nil, ssaapi.WithLanguage(ssaconfig.TS), ssaapi.WithProgramName(name), ssaapi.WithEditor(e), ssaapi.WithMemory(memory), ssaapi.WithEnableCache(false), ssaapi.WithIgnoreSyntaxError(recoverErrors))
			}
			_, err := parse("", true, false)
			require.Error(t, err)
			p, err := parse("", true, true)
			require.NoError(t, err)
			before := p.Program.CompileDiagnostics()
			p.Close()
			require.True(t, before.Incomplete())
			require.EqualValues(t, 1, before.ASTErrors)
			require.Len(t, before.Examples, 1)
			require.Contains(t, before.Examples[0].File, "lib/input.js")
			name := uuid.NewString()
			defer ssadb.DeleteProgram(ssadb.GetDB(), name)
			defer ssaapi.ProgramCache.Remove(name)
			db, err := parse(name, false, true)
			require.NoError(t, err)
			d := db.Program.CompileDiagnostics()
			db.Close()
			require.Equal(t, before, d)
			ssaapi.ProgramCache.Remove(name)
			loaded, err := ssaapi.FromDatabase(name)
			require.NoError(t, err)
			defer loaded.Close()
			require.True(t, loaded.IsFromDatabase())
			require.Equal(t, d, loaded.Program.CompileDiagnostics())
		})
	}
}

func TestJavaScriptClassSyntaxAcrossFiles(t *testing.T) {
	for _, decl := range []string{"class C { get\n *entries(){} }", "class C { static set\n *pairs(){} }", "class C { stati\\u0063\n ['v']=1 }"} {
		for _, want := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%t", decl, want), func(t *testing.T) {
				arg := "input"
				if !want {
					arg = "1"
				}
				flow.CheckFiles(t, ssaconfig.TS, map[string]string{
					"provider.js": fmt.Sprintf("%s;function origin(){return 7} const input=origin(); export const value=%s;", decl, arg),
					"main.js":     "import {value} from './provider'; function observe(x){} observe(value);",
				}, want, flow.Backward, flow.Forward)
			})
		}
	}
}

package ssaapi_test

import (
	"context"
	"sort"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestDeclaredFunctionsSurviveReload(t *testing.T) {
	for _, sample := range []struct {
		lang                     ssaconfig.Language
		filename, code, external string
	}{
		{ssaconfig.C, "entry.c", `int measure(const char *text){return strlen(text);} int process(void){return measure("data");}`, "strlen"},
		{ssaconfig.Yak, "entry.yak", `process = func(n) { f = (x) => supplied(x); return f(n) }; process(7)`, "supplied"},
		{ssaconfig.TS, "entry.ts", `function process(n:number){const map=(x:number)=>supplied(x); return map(n);} process(7);`, "supplied"},
	} {
		t.Run(sample.filename, func(t *testing.T) {
			fs := filesys.NewVirtualFs()
			fs.AddFile(sample.filename, sample.code)
			name := uuid.NewString()
			defer ssadb.DeleteProgram(ssadb.GetDB(), name)
			defer ssaapi.ProgramCache.Remove(name)
			ps, err := ssaapi.ParseProjectWithFS(fs, ssaapi.WithLanguage(sample.lang),
				ssaapi.WithMemory(false), ssaapi.WithEnableCache(false), ssaapi.WithProgramName(name),
				ssaapi.WithExternValue(map[string]any{"supplied": func(n int) int { return n }}))
			require.NoError(t, err)
			require.Len(t, ps, 1)
			p := ps[0]
			defer p.Close()
			require.False(t, p.Program.CompileDiagnostics().Incomplete())
			inventory := func(p *ssaapi.Program) []int64 {
				var ids []int64
				p.Program.EachFunction(func(f *ssa.Function) {
					require.False(t, f.IsExtern(), f.GetName())
					ids = append(ids, f.GetId())
				})
				sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
				return ids
			}
			before := inventory(p)
			require.GreaterOrEqual(t, len(before), 2)
			ssaapi.ProgramCache.Remove(name)
			loaded, err := ssaapi.FromDatabase(name)
			require.NoError(t, err)
			defer loaded.Close()
			require.True(t, loaded.IsFromDatabase())
			require.Equal(t, before, inventory(loaded))
			// External signatures still exist as callable instructions.
			found := false
			for _, inst := range ssa.MatchInstructionByOpcodes(context.Background(), loaded.Program, ssa.SSAOpcodeFunction) {
				if f, ok := ssa.ToFunction(inst); ok && f.IsExtern() && f.GetName() == sample.external {
					found = true
				}
			}
			require.True(t, found)
		})
	}
}

func TestDeferredClosureMemberFlow(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"arrow", `const packet={payload:origin(),other:1}; enqueue(()=>observe(packet.payload));`, true},
		{"sibling", `const packet={payload:origin(),other:1}; enqueue(()=>observe(packet.other));`, false},
		{"function", `const record={data:origin()}; enqueue(function(){observe(record.data);});`, true},
		{"shadow", `const record={data:origin()}; enqueue(function(){const record={data:5}; observe(record.data);});`, false},
		{"nested", `const record={data:origin()}; enqueue(()=>enqueue(()=>observe(record.data)));`, true},
		{"deep", `const r={outer:{v:origin(),peer:42}}; enqueue(()=>observe(r.outer.v));`, true},
		{"deep-sibling", `const r={outer:{v:origin(),peer:42}}; enqueue(()=>observe(r.outer.peer));`, false},
		{"element", `const rows=[origin(),42]; enqueue(()=>observe(rows[0]));`, true},
		{"element-sibling", `const rows=[origin(),42]; enqueue(()=>observe(rows[1]));`, false},
		{"renamed", `const x={i:origin(),j:7}; const alias=x; enqueue(()=>observe(alias.i));`, true},
		{"renamed-sibling", `const x={i:origin(),j:7}; const alias=x; enqueue(()=>observe(alias.j));`, false},
		{"explicit", `const r={v:origin()}; const f=()=>observe(r.v); f();`, true},
		{"explicit-sibling", `const r={v:origin(),q:4}; const f=()=>observe(r.q); f();`, false},
		{"separate", `const a={v:origin()}; const b={v:0}; enqueue(()=>observe(b.v));`, false},
		{"inner", `const record={data:origin()}; enqueue(()=>enqueue((record)=>observe(record.data)));`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code := `function origin(){return 3;} function observe(v){return [v];}
                function run(){` + tc.body + `}`
			for _, file := range []string{"entry.js", "entry.ts"} {
				t.Run(file, func(t *testing.T) {
					flow.CheckQueries(t, ssaconfig.TS, file, code, tc.want, flow.Backward, flow.Forward)
				})
			}
		})
	}
}

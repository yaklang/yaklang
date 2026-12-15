package ssaapi_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func checkStoredInstructions(t *testing.T, lang ssaconfig.Language, files map[string]string, check func(*testing.T, *ssa.Program)) {
	t.Helper()
	for _, mode := range []string{"memory", "reload"} {
		t.Run(mode, func(t *testing.T) {
			name := uuid.NewString()
			if mode == "reload" {
				defer ssadb.DeleteProgram(ssadb.GetDB(), name)
			}
			fs := filesys.NewVirtualFs()
			for path, src := range files {
				fs.AddFile(path, src)
			}
			ps, err := ssaapi.ParseProjectWithFS(fs, ssaapi.WithLanguage(lang), ssaapi.WithMemory(mode == "memory"), ssaapi.WithEnableCache(false), ssaapi.WithProgramName(name))
			require.NoError(t, err)
			require.Len(t, ps, 1)
			p := ps[0]
			defer ssaapi.ProgramCache.Remove(name)
			defer p.Close()
			if mode == "reload" {
				ssaapi.ProgramCache.Remove(name)
				p, err = ssaapi.FromDatabase(name)
				require.NoError(t, err)
				defer p.Close()
				require.True(t, p.IsFromDatabase())
			}
			require.False(t, p.Program.CompileDiagnostics().Incomplete())
			check(t, p.Program)
		})
	}
}

func requireOperandEdge(t *testing.T, p *ssa.Program, id int64, consumer ssa.Instruction) {
	t.Helper()
	inst, ok := p.GetInstructionById(id)
	require.True(t, ok, "instruction %d lost operand %d", consumer.GetId(), id)
	v, ok := ssa.ToValue(inst)
	require.True(t, ok)
	require.True(t, ssa.HasUserID(v, consumer.GetId()))
	count := 0
	for _, u := range v.GetUsers() {
		if u.GetId() == consumer.GetId() {
			count++
		}
	}
	require.Equal(t, 1, count, "operand %d must refer back to instruction %d", id, consumer.GetId())
}

func TestFrontendSetterRetainsRead(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lang  ssaconfig.Language
		files map[string]string
		op    ssa.Opcode
	}{
		{"entries", ssaconfig.TS, map[string]string{"view.ts": `function render(props: object) {
  for(let [key,value] of Object.entries(props)) {key=normalize(key); display(key,value)}
 }`, "util.ts": `function normalize(s:string){return s.trim()} function display(s:string,v:unknown){}`}, ssa.SSAOpcodeCall},
		{"pairs", ssaconfig.TS, map[string]string{"pairs.js": `function format(pairs){for(let [a,b] of pairs){b=String(b); log(a,b)}}`}, ssa.SSAOpcodeCall},
		{"counter", ssaconfig.CPP, map[string]string{"counter.cpp": `struct Cell { int count; }; void update(Cell* cell){ ++cell->count; }`}, ssa.SSAOpcodeBinOp},
		{"size", ssaconfig.CPP, map[string]string{"buffer.cpp": `struct Box { int size; }; void add(Box* box, int n){ box->size += n; }`}, ssa.SSAOpcodeBinOp},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkStoredInstructions(t, tc.lang, tc.files, func(t *testing.T, p *ssa.Program) {
				n := 0
				for _, inst := range ssa.MatchInstructionByOpcodes(context.Background(), p, tc.op) {
					var inputs []int64
					if call, ok := ssa.ToCall(inst); ok {
						inputs = call.Args
					}
					if bin, ok := ssa.ToBinOp(inst); ok {
						inputs = []int64{bin.X, bin.Y}
					}
					for _, id := range inputs {
						n++
						requireOperandEdge(t, p, id, inst)
					}
				}
				require.Positive(t, n)
			})
		})
	}
}

func TestLateReceiverBindingIsReciprocal(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lang  ssaconfig.Language
		files map[string]string
		key   string
	}{
		{"constructor", ssaconfig.CSHARP, map[string]string{"Row.cs": `public class Row {public int N; public Row(int n){N=n;}}`,
			"Use.cs": `class Use { public static Row Make(int value){ return new Row(value); }}`}, ssa.ProjectedReceiverBinding},
		{"init", ssaconfig.PYTHON, map[string]string{"demo.py": `class Cell:
    def __init__(self, item):
        self.field = item
def sample(input):
    return Cell(input)
`}, ssa.ProjectedReceiverBinding},
		{"command", ssaconfig.BASH, map[string]string{"example.sh": "printf '%s' sample | command cat\n"}, "wrapped_by"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkStoredInstructions(t, tc.lang, tc.files, func(t *testing.T, p *ssa.Program) {
				seen := 0
				for _, inst := range ssa.MatchInstructionByOpcodes(context.Background(), p, ssa.SSAOpcodeCall) {
					call, ok := ssa.ToCall(inst)
					require.True(t, ok)
					if id := call.Binding[tc.key]; id > 0 {
						seen++
						requireOperandEdge(t, p, id, call)
					}
				}
				require.Positive(t, seen)
			})
		})
	}
}

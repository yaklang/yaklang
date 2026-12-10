package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa4analyze"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/yak2ssa"
)

// builtinCallCode exercises the builtin functions a standalone .yak file
// normally calls. Before the yak2ssa builtin symbol injection every one of
// them was reported as "Value undefined:<name>".
const builtinCallCode = `
print("hello")
println("hello")
printf("%s", "hello")
a = len("abc")
b = cap(a)
c = append([], 1)
m = make(map[string]int)
die("boom")
`

func TestBuiltinSymbols_ParseSingleFile(t *testing.T) {
	prog, err := ssaapi.Parse(builtinCallCode, ssaapi.WithLanguage(ssaconfig.Yak))
	require.NoError(t, err)
	require.Empty(t, prog.GetErrors(), "builtin calls must not report undefined values")

	for _, name := range []string{"print", "println", "printf", "len", "cap", "append", "die"} {
		values := prog.Ref(name)
		require.NotEmptyf(t, values, "builtin %q should be resolved", name)
		require.Truef(t, values[0].IsFunction(), "builtin %q should resolve to a function", name)
	}

	// len returns int, so the assignment keeps a numeric type.
	require.Equal(t, "number", prog.Ref("a")[0].GetType().String())
}

func TestBuiltinSymbols_CompileProject(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("demo.yak", builtinCallCode)

	progs, err := ssaapi.ParseProjectWithFS(vf,
		ssaapi.WithLanguage(ssaconfig.Yak),
		ssaapi.WithMemory(),
		ssaapi.WithProgramName("builtin-symbols-project"),
	)
	require.NoError(t, err)
	require.Len(t, progs, 1)
	require.Empty(t, progs[0].GetErrors(), "project compile must not report undefined builtins")
	require.NotEmpty(t, progs[0].Ref("print"))
}

// An explicitly configured extern symbol must win over the builtin default:
// the injected table only fills gaps.
func TestBuiltinSymbols_ExplicitExternWins(t *testing.T) {
	prog, err := ssaapi.Parse(
		`print()`,
		ssaapi.WithExternValue(map[string]any{"print": func(s string) {}}),
	)
	require.NoError(t, err)
	require.Len(t, prog.GetErrors(), 1)
	require.Equal(t, ssa4analyze.NotEnoughArgument("print", "", "string"), prog.GetErrors()[0].Message)
}

// The shared table must cover the builtin functions both compile chains rely
// on, so the static analyzer and yak2ssa cannot drift apart.
func TestBuiltinSymbols_Table(t *testing.T) {
	table := yak2ssa.BuiltinSymbols()
	for _, name := range []string{
		"print", "println", "printf", "sprint", "sprintf", "sprintln",
		"len", "cap", "append", "copy", "delete", "get", "make",
		"die", "fail", "panic", "panicf", "assert", "assertf",
		"dump", "sdump", "sleep", "typeof", "parseInt", "eval", "import",
	} {
		require.Containsf(t, table, name, "builtin symbol %q missing", name)
	}

	// Callers must own the returned map: mutating it cannot affect other
	// compilations.
	table["__custom__"] = func() {}
	require.NotContains(t, yak2ssa.BuiltinSymbols(), "__custom__")
}

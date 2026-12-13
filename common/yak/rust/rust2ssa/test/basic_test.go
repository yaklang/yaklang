package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func TestRustGlobalsOnDemand(t *testing.T) {
	const code = `
const UNUSED: i32 = 123;
const LIMIT: i32 = 10;
static BASE: i32 = 3;
fn run() -> i32 {
    let read = || BASE;
    LIMIT
}
`
	ssatest.CheckWithNameOnlyInMemory("", t, code, func(prog *ssaapi.Program) error {
		fn := prog.Program.GetFunction("run", "")
		require.NotNil(t, fn)
		require.Len(t, fn.ChildFuncs, 1)
		child, ok := fn.GetValueById(fn.ChildFuncs[0])
		require.True(t, ok)
		closure, ok := ssa.ToFunction(child)
		require.True(t, ok)
		checkGlobal := func(f *ssa.Function, name string) {
			t.Helper()
			block, ok := f.GetBasicBlockByID(f.EnterBlock)
			require.True(t, ok)
			require.NotNil(t, block.ScopeTable)
			require.Empty(t, ssa.GetAllVariablesFromScope(block.ScopeTable, "UNUSED"))
			require.Len(t, f.Return, 1)
			inst, ok := f.GetInstructionById(f.Return[0])
			require.True(t, ok)
			ret, ok := ssa.ToReturn(inst)
			require.True(t, ok)
			require.Equal(t, []int64{prog.Program.GetExportValue(name).GetId()}, ret.Results)
		}
		checkGlobal(fn, "LIMIT")
		checkGlobal(closure, "BASE")
		return nil
	}, ssaapi.WithLanguage(ssaconfig.RUST), ssaapi.WithMemory())
}

func TestRustVariables(t *testing.T) {
	t.Run("let binding", func(t *testing.T) {
		checkValues(t, `
fn main() {
    let a = 1;
    let b = "two";
    println(a);
    println(b);
}
`, "1", "\"two\"")
	})

	t.Run("mutable assignment", func(t *testing.T) {
		checkValues(t, `
fn main() {
    let mut a = 1;
    a = 2;
    println(a);
}
`, "2")
	})

	t.Run("shadowing", func(t *testing.T) {
		checkValues(t, `
fn main() {
    let a = 1;
    let a = 2;
    println(a);
}
`, "2")
	})
}

func TestRustBasicLiterals(t *testing.T) {
	t.Run("const and static", func(t *testing.T) {
		checkPrintlnValue(t, `
const MAX: i32 = 10;
static BASE: i32 = 3;
fn main() {
    println(MAX);
    println(BASE);
}
`, "10", "3")
	})

	t.Run("array index write", func(t *testing.T) {
		checkPrintlnValue(t, `
fn main() {
    let mut a = [1, 2, 3];
    a[1] = 9;
    println(a[1]);
}
`, "9")
	})

	t.Run("nested struct field", func(t *testing.T) {
		checkPrintlnValue(t, `
struct Inner { value: i32 }
struct Outer { inner: Inner }
fn main() {
    let o = Outer { inner: Inner { value: 4 } };
    println(o.inner.value);
}
`, "4")
	})
}

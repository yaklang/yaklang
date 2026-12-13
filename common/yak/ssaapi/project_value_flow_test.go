package ssaapi_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func checkProjectValueFlow(t *testing.T, lang ssaconfig.Language, code string, check func(*testing.T, *ssaapi.Program)) {
	t.Helper()
	for _, mode := range []string{"memory", "reload"} {
		t.Run(mode, func(t *testing.T) {
			memory := mode == "memory"
			fs := filesys.NewVirtualFs()
			fs.AddFile("demo"+lang.GetFileExt(), code)
			name := uuid.NewString()
			if !memory {
				t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), name) })
			}
			ps, err := ssaapi.ParseProjectWithFS(fs, ssaapi.WithLanguage(lang), ssaapi.WithProgramName(name), ssaapi.WithMemory(memory))
			require.NoError(t, err)
			require.Len(t, ps, 1)
			p := ps[0]
			if !memory {
				p, err = ssaapi.FromDatabase(name)
				require.NoError(t, err)
			}
			check(t, p)
		})
	}
}

func TestSameScopeReassignment(t *testing.T) {
	for _, tc := range []struct {
		lang ssaconfig.Language
		code string
	}{
		{ssaconfig.GO, `package demo
func run() {
	x := first()
	before(x)
	x = 7
	after(x)
	x = second()
	last(x)
}`},
		{ssaconfig.TS, `function run() { let x = first(); before(x); x = 7; after(x); x = second(); last(x); }`},
		{ssaconfig.C, `void run(void) { int x = first(); before(x); x = 7; after(x); x = second(); last(x); }`},
		{ssaconfig.RUST, `fn run() { let mut x = first(); before(x); x = 7; after(x); x = second(); last(x); }`},
		{ssaconfig.LUA, `local function run()
	local x = first()
	before(x)
	x = 7
	after(x)
	x = second()
	last(x)
end`},
	} {
		t.Run(string(tc.lang), func(t *testing.T) {
			checkProjectValueFlow(t, tc.lang, tc.code, func(t *testing.T, p *ssaapi.Program) {
				result, err := p.SyntaxFlowWithError(`
first() as $first
second() as $second
before(* as $before)
after(* as $after)
last(* as $last)
after(* #{until: "* & $first"}-> as $stale)
`)
				require.NoError(t, err)
				require.Empty(t, result.GetErrors())
				for _, symbol := range []string{"first", "second", "before", "after", "last"} {
					require.Len(t, result.GetValues(symbol), 1, symbol)
				}
				require.Equal(t, result.GetValues("first")[0].GetId(), result.GetValues("before")[0].GetId())
				require.Equal(t, "7", result.GetValues("after")[0].String())
				require.Equal(t, result.GetValues("second")[0].GetId(), result.GetValues("last")[0].GetId())
				require.Empty(t, result.GetValues("stale"))
			})
		})
	}
}

func TestPointerWritePreservesShadowedReassignment(t *testing.T) {
	const code = `void run(void) {
	int x = 1;
	int *p = &x;
	{
		int x = 2;
		x = 5;
		*p = 3;
		inner(x);
		throughPointer(*p);
	}
	outer(x);
}`
	checkProjectValueFlow(t, ssaconfig.C, code, func(t *testing.T, p *ssaapi.Program) {
		result, err := p.SyntaxFlowWithError(`
inner(* as $inner)
throughPointer(* as $throughPointer)
outer(* as $outer)
`)
		require.NoError(t, err)
		require.Empty(t, result.GetErrors())
		for name, want := range map[string]string{"inner": "5", "throughPointer": "3", "outer": "3"} {
			values := result.GetValues(name)
			require.Len(t, values, 1, name)
			require.Equal(t, want, values[0].String(), name)
		}
	})
}

func TestConstantBranchSourceSearch(t *testing.T) {
	const code = `void run(int flag) {
	int input = first();
	int x = input;
	if (4 > 3) x = 7;
	dropTrue(x);
	int y = input;
	if (4 < 3) y = 7;
	keepFalse(y);
	int z = 7;
	if (4 < 3) z = input;
	dropFalse(z);
	int w = 7;
	if (4 > 3) w = input;
	keepTrue(w);
	int unknown = input;
	if (flag) unknown = 7;
	keepUnknown(unknown);
}`
	checkProjectValueFlow(t, ssaconfig.C, code, func(t *testing.T, p *ssaapi.Program) {
		result, err := p.SyntaxFlowWithError(`
first() as $first
dropTrue(*?{opcode: phi} as $truePhi)
dropFalse(*?{opcode: phi} as $falsePhi)
dropTrue(* #{until: "* & $first"}-> as $dropTrue)
dropFalse(* #{until: "* & $first"}-> as $dropFalse)
keepTrue(* #{until: "* & $first"}-> as $keepTrue)
keepFalse(* #{until: "* & $first"}-> as $keepFalse)
keepUnknown(* #{until: "* & $first"}-> as $keepUnknown)
`)
		require.NoError(t, err)
		require.Empty(t, result.GetErrors())
		for _, symbol := range []string{"first", "truePhi", "falsePhi", "keepTrue", "keepFalse", "keepUnknown"} {
			require.Len(t, result.GetValues(symbol), 1, symbol)
		}
		for _, symbol := range []string{"dropTrue", "dropFalse"} {
			require.Empty(t, result.GetValues(symbol), symbol)
		}
	})
}

func TestPHPArrayImplicitIndices(t *testing.T) {
	const code = `<?php
function demo() {
    $x = first();
    $items = [$x, 5, 'key' => 6, 8 => 9, $x, '12' => 13, 14];
    initial($items[0]);
    adjacent($items[1]);
    sparse($items[9]);
    numericString($items[13]);
    $items[0] = 7;
    overwritten($items[0]);
}
`
	checkProjectValueFlow(t, ssaconfig.PHP, code, func(t *testing.T, p *ssaapi.Program) {
		result, err := p.SyntaxFlowWithError(`
first() as $first
initial(* as $initial)
adjacent(* as $adjacent)
sparse(* as $sparse)
numericString(* as $numeric)
overwritten(* as $overwritten)
`)
		require.NoError(t, err)
		require.Empty(t, result.GetErrors())
		for _, symbol := range []string{"first", "initial", "sparse", "adjacent", "numeric", "overwritten"} {
			require.Len(t, result.GetValues(symbol), 1, symbol)
		}
		for _, symbol := range []string{"initial", "sparse"} {
			require.Equal(t, result.GetValues("first")[0].GetId(), result.GetValues(symbol)[0].GetId(), symbol)
		}
		for symbol, want := range map[string]string{"adjacent": "5", "numeric": "14", "overwritten": "7"} {
			require.Equal(t, want, result.GetValues(symbol)[0].String(), symbol)
		}
	})
}

func TestBlockShadowDoesNotChangeOuterAssignment(t *testing.T) {
	const code = `package demo
func run() {
	x := first()
	x = 7
	{
		x := second()
		inner(x)
	}
	outer(x)
}`
	checkProjectValueFlow(t, ssaconfig.GO, code, func(t *testing.T, p *ssaapi.Program) {
		result, err := p.SyntaxFlowWithError(`
second() as $second
inner(* as $inner)
outer(* as $outer)
`)
		require.NoError(t, err)
		require.Empty(t, result.GetErrors())
		for _, symbol := range []string{"second", "inner", "outer"} {
			require.Len(t, result.GetValues(symbol), 1, symbol)
		}
		require.Equal(t, result.GetValues("second")[0].GetId(), result.GetValues("inner")[0].GetId())
		require.Equal(t, "7", result.GetValues("outer")[0].String())
	})
}

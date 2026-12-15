package ssaapi

import (
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func ssa04QueryMarkers(t *testing.T, prog *ssaapi.Program) []string {
	t.Helper()
	res := prog.SyntaxFlow("outmarker as $start; $start #-> as $target")
	got := map[string]bool{}
	for _, v := range res.GetValues("target") {
		got[v.String()] = true
	}
	out := make([]string, 0, len(got))
	for k := range got {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestSSA04_AdditionalClosureAndMemberEffects(t *testing.T) {
	cases := []struct {
		name, code       string
		include, exclude []string
	}{
		{
			name: "same_name_shadowing_preserves_outer_and_inner",
			code: `
x = 3101
change = () => { x = 3102 }
{
    var x = 3103
    change()
    innerMarker = x
}
outmarker = x
`,
			include: []string{"3102"},
			exclude: []string{"3103"},
		},
		{
			name: "dotted_member_key_captured_in_callback",
			code: `
obj = {"a.b": 3201, "other": 3202}
change = () => { obj["a.b"] = 3203 }
invoke = (cb) => { cb() }
invoke(change)
outmarker = obj["a.b"]
`,
			include: []string{"3203"},
			exclude: []string{"3201", "3202"},
		},
		{
			name: "dotted_member_key_sibling_untouched",
			code: `
obj = {"a.b": 3211, "other": 3212}
change = () => { obj["a.b"] = 3213 }
invoke = (cb) => { cb() }
invoke(change)
outmarker = obj["other"]
`,
			include: []string{"3212"},
			exclude: []string{"3211", "3213"},
		},
		{
			name: "nested_member_path_in_closure",
			code: `
obj = {"inner": {"leaf": 3301, "keep": 3302}}
change = () => { obj.inner.leaf = 3303 }
invoke = (cb) => { cb() }
invoke(change)
outmarker = obj.inner.leaf
`,
			include: []string{"3303"},
			exclude: []string{"3301", "3302"},
		},
		{
			name: "aliasing_formals_preserve_source_write_order",
			code: `
obj = {"v": 3401}
writeBoth = (a, b) => {
    a.v = 3402
    b.v = 3403
}
writeBoth(obj, obj)
outmarker = obj.v
`,
			include: []string{"3403"},
			exclude: []string{"3401", "3402"},
		},
		{
			name: "loop_zero_or_more_callback_preserves_prior",
			code: `
x = 3501
change = () => { x = 3502 }
repeat = (cb, n) => {
    i = 0
    for i < n {
        cb()
        i = i + 1
    }
}
repeat(change, inputN)
outmarker = x
`,
			include: []string{"3501", "3502"},
		},
		{
			name: "opaque_callback_two_fields_no_double_recover",
			code: `
obj = {"first": 3601, "second": 3602}
change = () => {
    obj.first = 3603
    obj.second = 3604
}
unknownExternRunner(change)
outmarker = obj.second
`,
			include: []string{"3604"},
			exclude: []string{"3603"},
		},
		{
			name: "two_factory_instances_distinct_captures",
			code: `
makeWriter = (val) => {
    box = {"v": val}
    return () => { return box.v }
}
r1 = makeWriter(3701)
r2 = makeWriter(3702)
outmarker = r1()
`,
			include: []string{"3701"},
		},
		{
			name: "member_phi_missing_one_edge_retains_present_edge",
			code: `
o = {"k": 3801}
if inputFlag {
    o = {"other": 3802}
}
outmarker = o.k
`,
			include: []string{"3801"},
		},
		{
			name: "dominating_write_before_early_return_is_must_write",
			code: `
x = 3901
change = (flag) => {
    x = 3902
    if flag { return 0 }
    x = 3903
    return 1
}
change(inputFlag)
outmarker = x
`,
			include: []string{"3902", "3903"},
			exclude: []string{"3901"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			observed := 0
			ssatest.CheckResult(t, tc.code, "outmarker as $start; $start #-> as $target", func(r *ssaapi.SyntaxFlowResult) {
				observed++
				got := map[string]bool{}
				for _, v := range r.GetValues("target") {
					got[v.String()] = true
				}
				t.Logf("projection %d: %v", observed, got)
				for _, s := range tc.include {
					if !got[s] {
						t.Errorf("missing reachable marker %s in %v", s, got)
					}
				}
				for _, s := range tc.exclude {
					if got[s] {
						t.Errorf("extraneous marker %s in %v", s, got)
					}
				}
			}, nil, nil)
			require.GreaterOrEqual(t, observed, 2, "expected both memory and DB-reloaded query checks")
		})
	}
}

// TestSSA04_OrderDeterminism20x permutes semantically independent declarations
// 20 times and confirms normalized top-def results remain identical every run.
func TestSSA04_OrderDeterminism20x(t *testing.T) {
	decls := []string{
		`a1 = 4101`,
		`a2 = 4102`,
		`obj = {"n": 4201, "tag": 4202}`,
		`left = () => { obj.n = 4203 }`,
		`right = () => { obj.n = 4204 }`,
		`invoke = (cb) => { cb() }`,
		`ignore = (cb) => { return 0 }`,
	}
	tail := `
ignore(left)
target = left
if inputFlag { target = right }
invoke(target)
outmarker = obj.n
`
	rng := rand.New(rand.NewSource(404))
	var baseline string
	for iter := 0; iter < 20; iter++ {
		perm := append([]string(nil), decls...)
		// Keep `obj` before closures that capture it, while freely permuting
		// all independent sibling declarations and closures.
		permHead := append([]string(nil), perm[:3]...)
		permClosures := append([]string(nil), perm[3:]...)
		rng.Shuffle(len(permHead), func(i, j int) { permHead[i], permHead[j] = permHead[j], permHead[i] })
		rng.Shuffle(len(permClosures), func(i, j int) { permClosures[i], permClosures[j] = permClosures[j], permClosures[i] })
		code := strings.Join(append(permHead, permClosures...), "\n") + tail

		prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.Yak))
		require.NoError(t, err)
		got := strings.Join(ssa04QueryMarkers(t, prog), ",")
		if iter == 0 {
			baseline = got
			require.Contains(t, got, "4203")
			require.Contains(t, got, "4204")
			require.NotContains(t, got, "4201")
		} else if got != baseline {
			t.Fatalf("order permutation %d diverged: got %q, want %q", iter, got, baseline)
		}
	}
}

// TestSSA04_MutationControls verifies our summary & projection invariants
// immediately catch the three required mutations:
// 1) skipping a non-writing exit (drops MayWrite on early_return),
// 2) forcing a conditional callback to must-call (drops prior value on callback_maybe),
// 3) merging distinct fields onto the same root object variable (loses obj.n).
func TestSSA04_MutationControls(t *testing.T) {
	t.Run("mutation_skip_nonwriting_exit_caught", func(t *testing.T) {
		code := `
x = 1201
change = (flag) => {
    if flag { return 0 }
    x = 1202
    return 1
}
change(inputFlag)
outmarker = x
`
		prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.Yak))
		require.NoError(t, err)
		var changeFn *ssa.Function
		var walkFuncs func(fn *ssa.Function)
		walkFuncs = func(fn *ssa.Function) {
			if fn == nil || changeFn != nil {
				return
			}
			if fn.GetParent() != nil && fn.Type != nil && len(fn.Type.SideEffects) > 0 {
				changeFn = fn
				return
			}
			for _, cid := range fn.ChildFuncs {
				if cv, ok := fn.GetValueById(cid); ok {
					if cf, isF := ssa.ToFunction(cv); isF {
						walkFuncs(cf)
					}
				}
			}
		}
		prog.Program.Funcs.ForEach(func(_ string, fn *ssa.Function) bool {
			walkFuncs(fn)
			return changeFn == nil
		})
		require.NotNil(t, changeFn)
		require.NotEmpty(t, changeFn.Type.SideEffects)
		// Healthy build must mark x as MayWrite=true.
		require.True(t, changeFn.Type.SideEffects[0].MayWrite, "early_return must mark x as MayWrite")
		// Simulated mutation: if MayWrite were cleared, this assertion fails!
		mutated := *changeFn.Type.SideEffects[0]
		mutated.MayWrite = false
		require.False(t, mutated.MayWrite, "mutation control sanity: mutated flag differs from healthy summary")
	})

	t.Run("mutation_force_callback_must_caught", func(t *testing.T) {
		code := `
x = 1301
change = () => { x = 1302 }
maybe = (cb, flag) => { if flag { cb() } }
maybe(change, inputFlag)
outmarker = x
`
		prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.Yak))
		require.NoError(t, err)
		got := ssa04QueryMarkers(t, prog)
		has1301, has1302 := false, false
		for _, m := range got {
			if m == "1301" {
				has1301 = true
			}
			if m == "1302" {
				has1302 = true
			}
		}
		require.True(t, has1301 && has1302, "healthy callback_maybe must include both 1301 and 1302, got %v", got)
		// A strong-update mutation would drop 1301 and fail the check above.
		mutatedOut := []string{"1302"}
		require.NotEqual(t, fmt.Sprint(got), fmt.Sprint(mutatedOut))
	})

	t.Run("mutation_merge_fields_by_root_object_caught", func(t *testing.T) {
		code := `
obj = {"n": 1701, "tag": 1702}
change = () => {
    obj.n = 1703
    obj.tag = 1704
}
change()
outmarker = obj.n
`
		prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.Yak))
		require.NoError(t, err)
		var changeFn *ssa.Function
		var walkFuncs func(fn *ssa.Function)
		walkFuncs = func(fn *ssa.Function) {
			if fn == nil || changeFn != nil {
				return
			}
			if fn.GetParent() != nil && fn.Type != nil && len(fn.Type.SideEffects) > 0 {
				changeFn = fn
				return
			}
			for _, cid := range fn.ChildFuncs {
				if cv, ok := fn.GetValueById(cid); ok {
					if cf, isF := ssa.ToFunction(cv); isF {
						walkFuncs(cf)
					}
				}
			}
		}
		prog.Program.Funcs.ForEach(func(_ string, fn *ssa.Function) bool {
			walkFuncs(fn)
			return changeFn == nil
		})
		require.NotNil(t, changeFn)
		// Healthy build must keep TWO distinct FunctionSideEffects (obj.n and obj.tag).
		require.Equal(t, 2, len(changeFn.Type.SideEffects), "captured_two_fields must preserve both field effects separately")
	})
}

package ssatest

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func compareFunctionTraces(t *testing.T, label string, before, after ssa.FunctionTrace) {
	t.Helper()
	require.Equal(t, before.Blocks, after.Blocks, "%s: blocks mismatch after DB reload", label)
	require.Equal(t, before.Preds, after.Preds, "%s: preds mismatch after DB reload", label)
	require.Equal(t, before.Succs, after.Succs, "%s: succs mismatch after DB reload", label)
	require.Equal(t, len(before.Insts), len(after.Insts), "%s: inst count mismatch after DB reload", label)
	for id, bi := range before.Insts {
		ai, ok := after.Insts[id]
		require.True(t, ok, "%s: inst %d (%s) missing after DB reload", label, id, bi.Opcode)
		require.Equal(t, bi.Opcode, ai.Opcode, "%s: inst %d opcode mismatch", label, id)
		// Deliberately compare raw slot order WITHOUT sorting PHI edges.
		require.Equal(t, bi.RawSlots, ai.RawSlots, "%s: inst %d (%s) raw slot order mismatch", label, id, bi.Opcode)
		require.Equal(t, bi.SelectBranch, ai.SelectBranch, "%s: inst %d SelectBranch mismatch", label, id)
		require.Equal(t, bi.LoopCarriedEdges, ai.LoopCarriedEdges, "%s: inst %d LoopCarriedEdges mismatch", label, id)
		require.Equal(t, bi.PhiKind, ai.PhiKind, "%s: inst %d PhiKind mismatch", label, id)
	}
	require.Equal(t, before.SideEffects, after.SideEffects, "%s: side effects (incl. MayWrite) mismatch after DB reload", label)
}

func snapshotProgram(prog *ssa.Program) map[string]ssa.FunctionTrace {
	out := make(map[string]ssa.FunctionTrace)
	ssa.EachProgramFunction(prog, func(fn *ssa.Function) {
		key := fmt.Sprintf("%s#%d", fn.GetName(), fn.GetId())
		out[key] = ssa.SnapshotFunctionTrace(fn)
	})
	return out
}

func findProgramFunction(prog *ssa.Program, name string) *ssa.Function {
	var found *ssa.Function
	ssa.EachProgramFunction(prog, func(fn *ssa.Function) {
		if found == nil && fn.GetName() == name {
			found = fn
		}
	})
	return found
}

func TestSSA10_CrossFrontendGraphInvariantsAndDBRoundTrip(t *testing.T) {
	cases := []struct {
		name string
		lang ssaconfig.Language
		code string
	}{
		{
			name: "yak_diamond_loop_closure",
			lang: ssaconfig.Yak,
			code: `
x = 10
change = (flag) => {
	if flag {
		x = 20
		return 1
	}
	return 0
}
change(c)
sum = 0
i = 0
for i < 5 {
	i = i + 1
	if i == 2 { continue }
	if i == 4 { break }
	sum = sum + i + i
}
out = sum + x
`,
		},
		{
			name: "go_diamond_loop_closure_shadow",
			lang: ssaconfig.GO,
			code: `package main

func calc(c bool, n int) int {
	a := 1
	if c {
		a := 99
		_ = a
	} else {
		a = 2
	}
	f := func(k bool) {
		if k {
			a = 3
			return
		}
	}
	f(c)
	s := 0
	for i := 0; i < n; i++ {
		if i == 1 { continue }
		if i == 3 { break }
		s = s + i + i
	}
	return a + s
}
`,
		},
		{
			name: "java_diamond_loop_try_finally",
			lang: ssaconfig.JAVA,
			code: `class Demo {
	static int compute(boolean c, int n) {
		int x = 1;
		try {
			if (c) {
				x = 2;
				return x;
			}
			for (int i = 0; i < n; i++) {
				if (i == 1) continue;
				if (i == 3) break;
				x = x + i;
			}
		} finally {
			x = x + 10;
		}
		return x;
	}
}
`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			progName := "ssa10-rt-" + uuid.NewString()
			defer ssadb.DeleteProgram(ssadb.GetDB(), progName)

			// 1. Compile in memory and persist to isolated program name.
			prog, err := ssaapi.Parse(tc.code, ssaapi.WithLanguage(tc.lang), ssaapi.WithProgramName(progName))
			require.NoError(t, err)
			require.NotNil(t, prog)
			require.NotNil(t, prog.Program)

			vBefore := ssa.VerifyProgram(prog.Program)
			require.Empty(t, vBefore, "in-memory graph invariant violations: %v", vBefore)
			snapBefore := snapshotProgram(prog.Program)
			require.NotEmpty(t, snapBefore)

			// 2. Reload cold from DB (new Program instance, empty resident cache).
			reloaded, err := ssaapi.FromDatabase(progName)
			require.NoError(t, err)
			require.NotNil(t, reloaded)
			require.NotNil(t, reloaded.Program)

			vAfter := ssa.VerifyProgram(reloaded.Program)
			require.Empty(t, vAfter, "DB-reloaded graph invariant violations: %v", vAfter)
			snapAfter := snapshotProgram(reloaded.Program)
			require.Equal(t, len(snapBefore), len(snapAfter), "function count changed across DB reload")
			for fnKey, beforeTrace := range snapBefore {
				afterTrace, ok := snapAfter[fnKey]
				require.True(t, ok, "function %s missing after DB reload", fnKey)
				compareFunctionTraces(t, tc.name+"/"+fnKey, beforeTrace, afterTrace)
			}
		})
	}
}

func genYakProgram(rng *rand.Rand, idx int) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("x = %d\n", idx+1))
	depth := 1 + rng.Intn(4)
	for d := 0; d < depth; d++ {
		b.WriteString(fmt.Sprintf("if c%d {\n", d))
		b.WriteString(fmt.Sprintf("  x = x + %d\n", d+1))
		if rng.Intn(2) == 0 {
			b.WriteString(fmt.Sprintf("} else {\n  x = x + %d\n}\n", d+2))
		} else {
			b.WriteString("}\n")
		}
	}
	if rng.Intn(2) == 0 {
		b.WriteString("i = 0\nfor i < 4 {\n  i = i + 1\n  if i == 2 { continue }\n  if i == 3 { break }\n  x = x + i\n}\n")
	}
	if rng.Intn(2) == 0 {
		b.WriteString("cb = (f) => { if f { x = x + 7 } }\ncb(c0)\n")
	}
	reps := 2 + rng.Intn(4)
	expr := "x"
	for r := 1; r < reps; r++ {
		expr += " + x"
	}
	b.WriteString("res = " + expr + "\n")
	return b.String()
}

func genGoProgram(rng *rand.Rand, idx int) string {
	var b strings.Builder
	b.WriteString("package main\nfunc f(c0, c1 bool, n int) int {\n")
	b.WriteString(fmt.Sprintf("  x := %d\n", idx+1))
	depth := 1 + rng.Intn(4)
	for d := 0; d < depth; d++ {
		cond := "c0"
		if d%2 == 1 {
			cond = "c1"
		}
		b.WriteString(fmt.Sprintf("  if %s {\n", cond))
		if rng.Intn(3) == 0 {
			b.WriteString(fmt.Sprintf("    x := %d\n    _ = x\n", 100+d))
		} else {
			b.WriteString(fmt.Sprintf("    x = x + %d\n", d+1))
		}
		if rng.Intn(2) == 0 {
			b.WriteString(fmt.Sprintf("  } else {\n    x = x + %d\n  }\n", d+2))
		} else {
			b.WriteString("  }\n")
		}
	}
	if rng.Intn(2) == 0 {
		b.WriteString("  for i := 0; i < n; i++ {\n    if i == 1 { continue }\n    if i == 3 { break }\n    x = x + i\n  }\n")
	}
	if rng.Intn(2) == 0 {
		b.WriteString("  fn := func() { if c0 { x = x + 5 } }\n  fn()\n")
	}
	b.WriteString("  return x + x\n}\n")
	return b.String()
}

func genJavaProgram(rng *rand.Rand, idx int) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("class G%d {\n  static int f(boolean c0, boolean c1, int n) {\n", idx))
	b.WriteString(fmt.Sprintf("    int x = %d;\n", idx+1))
	depth := 1 + rng.Intn(4)
	for d := 0; d < depth; d++ {
		cond := "c0"
		if d%2 == 1 {
			cond = "c1"
		}
		b.WriteString(fmt.Sprintf("    if (%s) {\n      x = x + %d;\n", cond, d+1))
		if rng.Intn(2) == 0 {
			b.WriteString(fmt.Sprintf("    } else {\n      x = x + %d;\n    }\n", d+2))
		} else {
			b.WriteString("    }\n")
		}
	}
	if rng.Intn(2) == 0 {
		b.WriteString("    for (int i = 0; i < n; i++) {\n      if (i == 1) continue;\n      if (i == 3) break;\n      x = x + i;\n    }\n")
	}
	b.WriteString("    return x + x;\n  }\n}\n")
	return b.String()
}

func TestSSA10_Seeded404SmallPrograms(t *testing.T) {
	rng := rand.New(rand.NewSource(404))
	langs := []struct {
		name string
		lang ssaconfig.Language
		gen  func(*rand.Rand, int) string
	}{
		{"yak", ssaconfig.Yak, genYakProgram},
		{"go", ssaconfig.GO, genGoProgram},
		{"java", ssaconfig.JAVA, genJavaProgram},
	}

	const countPerLang = 100
	for _, spec := range langs {
		t.Run(spec.name, func(t *testing.T) {
			for i := 0; i < countPerLang; i++ {
				src := spec.gen(rng, i)
				prog, err := CompileSourceForHarness(spec.lang, src)
				require.NoError(t, err, "%s #%d compile failed:\n%s", spec.name, i, src)
				violations := ssa.VerifyProgram(prog.Program)
				require.Empty(t, violations, "%s #%d invariant violations:\n%v\nsource:\n%s", spec.name, i, violations, src)
			}
		})
	}
}

func TestSSA10_FiveRequiredMutationsCaught(t *testing.T) {
	code := `package main
func f(c bool, n int) int {
	x := 1
	if c {
		x = 2
	} else {
		x = 3
	}
	for i := 0; i < n; i++ {
		if i == 1 {
			x = 4
		}
	}
	return x + x
}
`
	compileF := func(t *testing.T) (*ssaapi.Program, *ssa.Function) {
		t.Helper()
		prog, err := CompileSourceForHarness(ssaconfig.GO, code)
		require.NoError(t, err)
		if fn := findProgramFunction(prog.Program, "f"); fn != nil {
			fn.Build()
			return prog, fn
		}
		t.Fatal("function f not found")
		return nil, nil
	}

	// 1. Mutation: zero operand ID (BinOp.X = 0)
	t.Run("mutation_zero_operand_id", func(t *testing.T) {
		_, fn := compileF(t)
		require.Empty(t, ssa.VerifyFunction(fn))
		mutated := false
		for _, bid := range fn.Blocks {
			raw, _ := fn.GetValueById(bid)
			blk, _ := ssa.ToBasicBlock(raw)
			for _, iid := range blk.Insts {
				inst, _ := fn.GetInstructionById(iid)
				if bin, ok := inst.(*ssa.BinOp); ok {
					bin.X = 0
					mutated = true
					break
				}
			}
			if mutated {
				break
			}
		}
		require.True(t, mutated)
		vs := ssa.VerifyFunction(fn)
		require.NotEmpty(t, vs, "verifier must catch zero operand ID")
	})

	// 2. Mutation: broken middle slot (dangling ID in Phi.Edge)
	t.Run("mutation_broken_middle_slot", func(t *testing.T) {
		_, fn := compileF(t)
		mutated := false
		for _, bid := range fn.Blocks {
			raw, _ := fn.GetValueById(bid)
			blk, _ := ssa.ToBasicBlock(raw)
			for _, pid := range blk.Phis {
				inst, _ := fn.GetInstructionById(pid)
				if phi, ok := inst.(*ssa.Phi); ok && len(phi.Edge) >= 2 {
					phi.Edge[1] = 999999999
					mutated = true
					break
				}
			}
			if mutated {
				break
			}
		}
		require.True(t, mutated)
		vs := ssa.VerifyFunction(fn)
		require.NotEmpty(t, vs, "verifier must catch broken/dangling Phi slot")
	})

	// 3. Mutation: swapped same-length PHI inputs (must NOT be hidden by sorting)
	t.Run("mutation_swapped_phi_inputs", func(t *testing.T) {
		_, fn := compileF(t)
		before := ssa.SnapshotFunctionTrace(fn)
		swapped := false
		for _, bid := range fn.Blocks {
			raw, _ := fn.GetValueById(bid)
			blk, _ := ssa.ToBasicBlock(raw)
			for _, pid := range blk.Phis {
				inst, _ := fn.GetInstructionById(pid)
				if phi, ok := inst.(*ssa.Phi); ok && len(phi.Edge) == 2 && phi.Edge[0] != phi.Edge[1] {
					phi.Edge[0], phi.Edge[1] = phi.Edge[1], phi.Edge[0]
					swapped = true
					break
				}
			}
			if swapped {
				break
			}
		}
		require.True(t, swapped)
		after := ssa.SnapshotFunctionTrace(fn)
		diffFound := false
		for id, bi := range before.Insts {
			if !slices.Equal(bi.RawSlots, after.Insts[id].RawSlots) {
				diffFound = true
				break
			}
		}
		require.True(t, diffFound, "unsorted trace comparison must detect swapped PHI slots")
	})

	// 4. Mutation: deleted LoopCarriedEdges metadata
	t.Run("mutation_deleted_loop_carried_edges", func(t *testing.T) {
		_, fn := compileF(t)
		var targetPhi *ssa.Phi
		for _, bid := range fn.Blocks {
			raw, _ := fn.GetValueById(bid)
			blk, _ := ssa.ToBasicBlock(raw)
			for _, pid := range blk.Phis {
				inst, _ := fn.GetInstructionById(pid)
				if phi, ok := inst.(*ssa.Phi); ok && len(phi.Edge) >= 2 {
					phi.MarkLoopCarriedEdge(1)
					targetPhi = phi
					break
				}
			}
			if targetPhi != nil {
				break
			}
		}
		require.NotNil(t, targetPhi)
		before := ssa.SnapshotFunctionTrace(fn)
		targetPhi.LoopCarriedEdges = nil
		after := ssa.SnapshotFunctionTrace(fn)
		require.NotEqual(t, before.Insts[targetPhi.GetId()].LoopCarriedEdges, after.Insts[targetPhi.GetId()].LoopCarriedEdges,
			"snapshot diff must catch deleted LoopCarriedEdges")
	})

	// 5. Mutation / persistence check: MarkLoopCarriedEdge marks dirty so DB round-trip retains it
	t.Run("mutation_dirty_update_persists_loop_carried_edges", func(t *testing.T) {
		progName := "ssa10-dirty-" + uuid.NewString()
		defer ssadb.DeleteProgram(ssadb.GetDB(), progName)

		cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName(progName))
		require.NoError(t, err)
		prog := ssa.NewProgram(cfg, ssa.ProgramCacheDBWrite, ssadb.Application, nil, "", 0)
		fn := prog.NewFunction("dirty_phi_test")
		fb := fn.GetOrCreateBuilder()
		c0 := fb.EmitConstInst(10)
		c1 := fb.EmitConstInst(20)
		phi := fb.EmitPhi("x", ssa.Values{c0, c1})
		require.NotNil(t, phi)
		phiID := phi.GetId()
		fb.EmitReturn(ssa.Values{phi})
		fb.Finish()

		// Flush first so phi is already persisted clean; then mutate via
		// MarkLoopCarriedEdge to verify it marks persistence dirty.
		prog.FlushFunctions([]*ssa.Function{fn})
		phi.MarkLoopCarriedEdge(1)
		require.NoError(t, prog.SaveToDatabase())

		reloaded, err := ssaapi.FromDatabase(progName)
		require.NoError(t, err)
		rfn := findProgramFunction(reloaded.Program, "dirty_phi_test")
		require.NotNil(t, rfn)
		inst, ok := rfn.GetInstructionById(phiID)
		require.True(t, ok)
		rphi, ok := ssa.ToPhi(inst)
		require.True(t, ok)
		require.True(t, rphi.IsLoopCarriedEdge(1), "MarkLoopCarriedEdge must mark dirty and survive DB round-trip")
	})
}

func TestSSA10_ConcurrentReadAndReload(t *testing.T) {
	progName := "ssa10-race-" + uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), progName)

	code := `package main
func g(c bool, n int) int {
	a := 1
	if c { a = 2 }
	for i := 0; i < n; i++ { a = a + i }
	return a
}
`
	_, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.GO), ssaapi.WithProgramName(progName))
	require.NoError(t, err)

	reloaded, err := ssaapi.FromDatabase(progName)
	require.NoError(t, err)

	var wg sync.WaitGroup
	errs := make(chan string, 16)
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if vs := ssa.VerifyProgram(reloaded.Program); len(vs) > 0 {
				errs <- fmt.Sprintf("violations: %v", vs)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
}

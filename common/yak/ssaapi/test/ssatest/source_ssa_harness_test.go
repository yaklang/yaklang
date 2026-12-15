package ssatest

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func newMemorySSAProgram() *ssa.Program {
	return ssa.NewProgram(nil, ssa.ProgramCacheMemory, ssa.Application, nil, "ssa01-harness", 0)
}

// TestSSA01HarnessMutationControls validates the SSA-01 verification harness
// against all four required mutation controls plus minimal Yak/Go/Java smoke
// checks.
func TestSSA01HarnessMutationControls(t *testing.T) {
	buildBranchDiamond := func(t *testing.T, swapPhi bool) (*ssa.Function, *ssa.BasicBlock, *ssa.BasicBlock) {
		t.Helper()
		prog := newMemorySSAProgram()
		b := prog.GetAndCreateFunctionBuilder("", "diamond")
		fn := b.Function
		entry := b.CurrentBlock
		cond := b.EmitUndefined("flag")
		bTrue := b.NewBasicBlock("if.true")
		bFalse := b.NewBasicBlock("if.false")
		bJoin := b.NewBasicBlock("if.join")

		ifInst := b.EmitIf()
		ifInst.SetCondition(cond)
		ifInst.AddTrue(bTrue)
		ifInst.AddFalse(bFalse)

		b.CurrentBlock = bTrue
		v1 := b.EmitConstInst(int64(1))
		b.EmitJump(bJoin)

		b.CurrentBlock = bFalse
		v2 := b.EmitConstInst(int64(2))
		b.EmitJump(bJoin)

		b.CurrentBlock = bJoin
		var phi *ssa.Phi
		if swapPhi {
			phi = b.EmitPhi("x", []ssa.Value{v2, v1})
		} else {
			phi = b.EmitPhi("x", []ssa.Value{v1, v2})
		}
		phi.SelectBranch = ifInst.GetId()
		b.EmitReturn([]ssa.Value{phi})
		fn.Finish()
		return fn, entry, bJoin
	}

	// Control + Mutation 1: swapping PHI inputs while preserving set {1,2}.
	t.Run("mutation_phi_swap_detected", func(t *testing.T) {
		fnGood, _, _ := buildBranchDiamond(t, false)
		resT := EvalSSAFunction(fnGood, EvalOptions{Params: map[string]any{"flag": true}})
		resF := EvalSSAFunction(fnGood, EvalOptions{Params: map[string]any{"flag": false}})
		if resT.Status != EvalStatusOK || len(resT.Returns) != 1 || resT.Returns[0] != int64(1) {
			t.Fatalf("good true path got %+v, want 1", resT)
		}
		if resF.Status != EvalStatusOK || len(resF.Returns) != 1 || resF.Returns[0] != int64(2) {
			t.Fatalf("good false path got %+v, want 2", resF)
		}

		fnBad, _, _ := buildBranchDiamond(t, true)
		badT := EvalSSAFunction(fnBad, EvalOptions{Params: map[string]any{"flag": true}})
		if badT.Status != EvalStatusOK || badT.Returns[0] == int64(1) {
			t.Fatalf("mutation 1 (swapped PHI) was NOT caught: got %+v", badT)
		}
	})

	// Mutation 2: unconditionally invoking RHS before short-circuit branch.
	t.Run("mutation_unconditional_rhs_detected", func(t *testing.T) {
		buildShortCircuit := func(eagerRHS bool) *ssa.Function {
			prog := newMemorySSAProgram()
			b := prog.GetAndCreateFunctionBuilder("", "sc")
			fn := b.Function
			flag := b.EmitUndefined("flag")
			rhsFn := b.EmitUndefined("rhsMark")
			var rhsVal ssa.Value
			if eagerRHS {
				rhsVal = b.EmitCall(b.NewCall(rhsFn, nil))
			}
			bTrue := b.NewBasicBlock("sc.true")
			bFalse := b.NewBasicBlock("sc.false")
			bJoin := b.NewBasicBlock("sc.join")
			ifInst := b.EmitIf()
			ifInst.SetCondition(flag)
			ifInst.AddTrue(bTrue)
			ifInst.AddFalse(bFalse)

			b.CurrentBlock = bTrue
			if !eagerRHS {
				rhsVal = b.EmitCall(b.NewCall(rhsFn, nil))
			}
			b.EmitJump(bJoin)

			b.CurrentBlock = bFalse
			falseConst := b.EmitConstInst(false)
			b.EmitJump(bJoin)

			b.CurrentBlock = bJoin
			phi := b.EmitPhi("res", []ssa.Value{rhsVal, falseConst})
			phi.SelectBranch = ifInst.GetId()
			b.EmitReturn([]ssa.Value{phi})
			fn.Finish()
			return fn
		}

		stubs := map[string]func([]any) (any, bool){
			"rhsMark": func([]any) (any, bool) { return true, true },
		}
		goodFalse := EvalSSAFunction(buildShortCircuit(false), EvalOptions{
			Params:    map[string]any{"flag": false},
			CallStubs: stubs,
		})
		if goodFalse.Status != EvalStatusOK || len(goodFalse.Calls) != 0 {
			t.Fatalf("good short-circuit false path executed calls: %+v", goodFalse)
		}
		badFalse := EvalSSAFunction(buildShortCircuit(true), EvalOptions{
			Params:    map[string]any{"flag": false},
			CallStubs: stubs,
		})
		if len(badFalse.Calls) == 0 {
			t.Fatalf("mutation 2 (eager RHS) was NOT caught: %+v", badFalse)
		}
	})

	// Mutation 3: dropping a field/variable write breaks soundness check.
	t.Run("mutation_dropped_write_detected", func(t *testing.T) {
		feasible := []string{"1201", "1202"}
		okRep := CheckStaticMayFlow(feasible, []string{"1201", "1202"})
		if !okRep.Sound || !okRep.Exact {
			t.Fatalf("expected sound+exact report, got %+v", okRep)
		}
		badRep := CheckStaticMayFlow(feasible, []string{"1202"})
		if badRep.Sound || len(badRep.Missing) != 1 || badRep.Missing[0] != "1201" {
			t.Fatalf("mutation 3 (dropped write) was NOT caught: %+v", badRep)
		}
		topRep := CheckStaticMayFlow(feasible, []string{"1201", "1202", "TOP"})
		if !topRep.Sound || topRep.Exact || !topRep.HasTop {
			t.Fatalf("TOP must not count as exact: %+v", topRep)
		}
	})

	// Mutation 4: treating unknown placeholder as constant 0.
	t.Run("mutation_unknown_as_zero_detected", func(t *testing.T) {
		prog := newMemorySSAProgram()
		b := prog.GetAndCreateFunctionBuilder("", "unk")
		fn := b.Function
		unk := b.EmitConstInstPlaceholder(0)
		// Verify our harness rejects folding placeholder(0) as concrete 0.
		zero := b.EmitConstInst(0)
		bin := b.EmitBinOpWithConstantFold(ssa.OpEq, unk, zero, func(*ssa.ConstInst, *ssa.ConstInst, ssa.BinaryOpcode) *ssa.ConstInst {
			return nil
		})
		b.EmitReturn([]ssa.Value{bin})
		fn.Finish()
		res := EvalSSAFunction(fn, EvalOptions{})
		if res.Status != EvalStatusUnmodeled {
			t.Fatalf("mutation 4: placeholder must not evaluate as concrete 0, got %+v", res)
		}
	})

	// Minimal frontend smoke checks for Yak, Go, Java.
	t.Run("frontends_smoke", func(t *testing.T) {
		cases := []struct {
			name string
			lang ssaconfig.Language
			code string
		}{
			{
				name: "yak_basic",
				lang: ssaconfig.Yak,
				code: "x = 1\ny = x + 2\nprintln(y)\n",
			},
			{
				name: "go_basic",
				lang: ssaconfig.GO,
				code: "package main\nfunc f(a int) int { x := a + 1; return x }\n",
			},
			{
				name: "java_basic",
				lang: ssaconfig.JAVA,
				code: "class Main { public static void main(String[] args) { int x = 4; println(x); } }\n",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				prog, err := CompileSourceForHarness(tc.lang, tc.code, ssaapi.WithLanguage(tc.lang))
				if err != nil {
					t.Fatalf("compile %s failed: %v", tc.name, err)
				}
				if prog == nil || prog.Program == nil || prog.Program.Funcs == nil || len(prog.Program.Funcs.Values()) == 0 {
					t.Fatalf("compile %s produced empty program", tc.name)
				}
			})
		}
	})
}

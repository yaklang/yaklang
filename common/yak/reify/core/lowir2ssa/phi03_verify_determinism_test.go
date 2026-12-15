package lowir2ssa

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestPhi03DominanceFrontierDeterminism(t *testing.T) {
	// G10 diamond + multi-join graph: frontier ordering must be identical across 64 runs.
	preds := map[core.BlockID][]core.BlockID{
		2: {1},
		3: {1},
		4: {2, 3},
		5: {2, 3},
		6: {4, 5},
		7: {4, 5},
	}
	succs := map[core.BlockID][]core.BlockID{
		1: {2, 3},
		2: {4, 5},
		3: {4, 5},
		4: {6, 7},
		5: {6, 7},
	}
	idom := dominators(context.Background(), 1, preds, succs)
	first := dominanceFrontier(context.Background(), preds, idom)
	for run := 1; run < 64; run++ {
		got := dominanceFrontier(context.Background(), preds, idom)
		if !reflect.DeepEqual(got, first) {
			t.Fatalf("run %d frontier diverged: got=%v want=%v", run, got, first)
		}
	}
}

func TestPhi03VerifyFunctionInvariantsAndFaultInjection(t *testing.T) {
	buildValidDiamond := func(t *testing.T) (*ssa.Program, *ssa.Function) {
		t.Helper()
		fn := core.Function{
			Name:    "verify_diamond",
			Address: 0x1000,
			Blocks: []core.Block{
				{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rdi", 64)),
					{Kind: core.OpBranch, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64)}, Targets: []core.BlockID{2, 3}},
				}},
				{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
					dConst(2, 10, 64, 0x1010),
					dInst(core.OpWriteRegister, 0, 64, 0x1012, dOpReg("rax", 64), dOpVal(2, 64)),
					{Kind: core.OpJump, Address: 0x1014, Targets: []core.BlockID{4}},
				}},
				{ID: 3, Address: 0x1020, Instructions: []core.Instruction{
					dConst(3, 20, 64, 0x1020),
					dInst(core.OpWriteRegister, 0, 64, 0x1022, dOpReg("rax", 64), dOpVal(3, 64)),
					{Kind: core.OpJump, Address: 0x1024, Targets: []core.BlockID{4}},
				}},
				{ID: 4, Address: 0x1030, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 4, 64, 0x1030, dOpReg("rax", 64)),
					dConst(5, 1, 64, 0x1032),
					dInst(core.OpAdd, 6, 64, 0x1034, dOpVal(4, 64), dOpVal(5, 64)),
					dInst(core.OpReturn, 0, 64, 0x1038, dOpVal(6, 64)),
				}},
			},
		}
		res, err := Convert(context.Background(), amd64LowIR(fn),
			WithProgramCache(ssa.ProgramCacheMemory),
			WithLowIRPasses(pass.PassDropUnreachable, pass.PassReversePostorder),
		)
		if err != nil {
			t.Fatalf("Convert failed: %v", err)
		}
		var gotFn *ssa.Function
		res.Program.Funcs.ForEach(func(_ string, f *ssa.Function) bool {
			if f != nil && f.GetName() == "verify_diamond" {
				gotFn = f
				return false
			}
			return true
		})
		if gotFn == nil {
			t.Fatal("verify_diamond function not found in SSA program")
		}
		return res.Program, gotFn
	}

	hasCode := func(diags []core.Diagnostic, want string) bool {
		for _, d := range diags {
			if strings.Contains(d.Code, want) {
				return true
			}
		}
		return false
	}

	// Valid graph must pass with 0 diagnostics.
	t.Run("ValidDiamondClean", func(t *testing.T) {
		prog, fn := buildValidDiamond(t)
		defer prog.Close()
		if diags := VerifyFunction(fn, "after-finish"); len(diags) != 0 {
			t.Fatalf("valid diamond reported diagnostics: %+v", diags)
		}
	})

	// Fault 1: duplicate predecessor / non-reciprocal edge.
	t.Run("FaultDuplicatePred", func(t *testing.T) {
		prog, fn := buildValidDiamond(t)
		defer prog.Close()
		b4, _ := fn.GetBasicBlockByID(fn.Blocks[3])
		b4.Preds = append(b4.Preds, b4.Preds[0])
		if diags := VerifyFunction(fn, "mut"); !hasCode(diags, "ssa-verify-dup-pred") {
			t.Fatalf("expected ssa-verify-dup-pred, got %+v", diags)
		}
	})

	// Fault 2: PHI edge count mismatch.
	t.Run("FaultPhiArity", func(t *testing.T) {
		prog, fn := buildValidDiamond(t)
		defer prog.Close()
		b4, _ := fn.GetBasicBlockByID(fn.Blocks[3])
		v, _ := fn.GetValueById(b4.Phis[0])
		phi := v.(*ssa.Phi)
		phi.Edge = phi.Edge[:1]
		if diags := VerifyFunction(fn, "mut"); !hasCode(diags, "ssa-verify-phi-arity") {
			t.Fatalf("expected ssa-verify-phi-arity, got %+v", diags)
		}
	})

	// Fault 3: dangling edge value ID.
	t.Run("FaultPhiMissingValue", func(t *testing.T) {
		prog, fn := buildValidDiamond(t)
		defer prog.Close()
		b4, _ := fn.GetBasicBlockByID(fn.Blocks[3])
		v, _ := fn.GetValueById(b4.Phis[0])
		phi := v.(*ssa.Phi)
		phi.Edge[0] = 9999999
		if diags := VerifyFunction(fn, "mut"); !hasCode(diags, "ssa-verify-phi-value") {
			t.Fatalf("expected ssa-verify-phi-value, got %+v", diags)
		}
	})

	// Fault 4: missing reverse user link.
	t.Run("FaultPhiMissingReverseUser", func(t *testing.T) {
		prog, fn := buildValidDiamond(t)
		defer prog.Close()
		b4, _ := fn.GetBasicBlockByID(fn.Blocks[3])
		v, _ := fn.GetValueById(b4.Phis[0])
		phi := v.(*ssa.Phi)
		// Swap Edge[0] to a fresh const that does NOT have phi as a user.
		b0, _ := fn.GetBasicBlockByID(fn.Blocks[0])
		c := fn.GetOrCreateBuilder().EmitConstInst(int64(777))
		_ = b0
		phi.Edge[0] = c.GetId()
		if diags := VerifyFunction(fn, "mut"); !hasCode(diags, "ssa-verify-phi-user") {
			t.Fatalf("expected ssa-verify-phi-user, got %+v", diags)
		}
	})

	// Fault 5: wrong PHI owner block.
	t.Run("FaultPhiWrongOwner", func(t *testing.T) {
		prog, fn := buildValidDiamond(t)
		defer prog.Close()
		b1, _ := fn.GetBasicBlockByID(fn.Blocks[1])
		b4, _ := fn.GetBasicBlockByID(fn.Blocks[3])
		b1.Phis = append(b1.Phis, b4.Phis[0])
		if diags := VerifyFunction(fn, "mut"); !hasCode(diags, "ssa-verify-phi-owner") {
			t.Fatalf("expected ssa-verify-phi-owner, got %+v", diags)
		}
	})

	// Fault 6: same-block use-before-def.
	t.Run("FaultUseBeforeDef", func(t *testing.T) {
		prog, fn := buildValidDiamond(t)
		defer prog.Close()
		b4, _ := fn.GetBasicBlockByID(fn.Blocks[3])
		// Move Return (which uses add result) ahead of the add instruction in b4.Insts.
		if len(b4.Insts) >= 2 {
			last := len(b4.Insts) - 1
			b4.Insts[0], b4.Insts[last] = b4.Insts[last], b4.Insts[0]
		}
		if diags := VerifyFunction(fn, "mut"); !hasCode(diags, "ssa-verify-use-before-def") {
			t.Fatalf("expected ssa-verify-use-before-def, got %+v", diags)
		}
	})
}

package lowir2ssa

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestPhi02ExplicitPhiValidationAndBinding(t *testing.T) {
	makeTwoPred := func(phiInst core.Instruction, parallel bool) *core.LowIR {
		var blocks []core.Block
		if parallel {
			blocks = []core.Block{
				{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rdi", 64)),
					dConst(10, 1, 64, 0x1002),
					dConst(11, 2, 64, 0x1004),
					{Kind: core.OpBranch, Address: 0x1006, Operands: []core.Operand{dOpVal(1, 64)}, Targets: []core.BlockID{2, 2}},
				}},
				{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
					phiInst,
					dInst(core.OpReturn, 0, 64, 0x1014, dOpVal(99, 64)),
				}},
			}
		} else {
			blocks = []core.Block{
				{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rdi", 64)),
					{Kind: core.OpBranch, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64)}, Targets: []core.BlockID{2, 3}},
				}},
				{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
					dConst(10, 201, 64, 0x1010),
					{Kind: core.OpJump, Address: 0x1014, Targets: []core.BlockID{4}},
				}},
				{ID: 3, Address: 0x1020, Instructions: []core.Instruction{
					dConst(11, 202, 64, 0x1020),
					{Kind: core.OpJump, Address: 0x1024, Targets: []core.BlockID{4}},
				}},
				{ID: 4, Address: 0x1030, Instructions: []core.Instruction{
					phiInst,
					dInst(core.OpReturn, 0, 64, 0x1034, dOpVal(99, 64)),
				}},
			}
		}
		return amd64LowIR(core.Function{Name: "phi02_case", Address: 0x1000, Blocks: blocks})
	}

	phiOf := func(targets []core.BlockID, ops ...core.Operand) core.Instruction {
		return core.Instruction{
			Kind:     core.OpPhi,
			Address:  0x1030,
			Operands: ops,
			Targets:  targets,
			Results:  []core.Value{{ID: 99, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}},
		}
	}

	// Valid reversed labels (B01): targets [3,2], ops [202,201] -> SSA preds [2,3] must bind [201,202].
	t.Run("ReversedLabels_B01", func(t *testing.T) {
		var snap StageSnapshot
		res, err := Convert(context.Background(), makeTwoPred(phiOf([]core.BlockID{3, 2}, dOpVal(11, 64), dOpVal(10, 64)), false),
			WithProgramCache(ssa.ProgramCacheMemory),
			WithLowIRPasses(pass.PassDropUnreachable, pass.PassReversePostorder),
			WithStageObserver(func(s StageSnapshot) {
				if s.Stage == StageAfterFinish {
					snap = s
				}
			}),
		)
		if err != nil {
			t.Fatalf("Convert failed: %v", err)
		}
		defer res.Program.Close()
		for _, b := range snap.Blocks {
			if b.LowIRBlock == 4 {
				if len(b.Phis) != 1 || len(b.Phis[0].Edges) != 2 {
					t.Fatalf("unexpected phis in b4: %+v", b.Phis)
				}
				v0, _ := snap.SSAFunction.GetValueById(b.Phis[0].Edges[0])
				v1, _ := snap.SSAFunction.GetValueById(b.Phis[0].Edges[1])
				c0, _ := ssa.ToConstInst(v0)
				c1, _ := ssa.ToConstInst(v1)
				if c0 == nil || c1 == nil || c0.Number() != 201 || c1.Number() != 202 {
					t.Fatalf("got edges [%v, %v], want [201, 202]", v0, v1)
				}
			}
		}
	})

	// Error cases B06-B11 + length mismatch.
	errCases := []struct {
		name     string
		phi      core.Instruction
		parallel bool
		wantTag  string
	}{
		{"Missing_B06", phiOf([]core.BlockID{2}, dOpVal(10, 64)), false, "phi missing"},
		{"Duplicate_B07", phiOf([]core.BlockID{2, 2}, dOpVal(10, 64), dOpVal(11, 64)), false, "phi duplicate"},
		{"Foreign_B08", phiOf([]core.BlockID{2, 99}, dOpVal(10, 64), dOpVal(11, 64)), false, "phi foreign"},
		{"Unresolved_B09", phiOf([]core.BlockID{2, 3}, dOpVal(88888, 64), dOpVal(11, 64)), false, "phi unresolved"},
		{"Unlabeled_B10", phiOf(nil, dOpVal(10, 64), dOpVal(11, 64)), false, "phi unlabeled"},
		{"Ambiguous_B11", phiOf([]core.BlockID{1, 1}, dOpVal(10, 64), dOpVal(11, 64)), true, "phi ambiguous"},
		{"LengthMismatch", phiOf([]core.BlockID{2, 3}, dOpVal(10, 64)), false, "phi mismatch"},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Convert(context.Background(), makeTwoPred(tc.phi, tc.parallel),
				WithProgramCache(ssa.ProgramCacheMemory),
				WithLowIRPasses(pass.PassDropUnreachable, pass.PassReversePostorder),
			)
			if err == nil {
				res.Program.Close()
				t.Fatalf("expected error containing %q, got nil", tc.wantTag)
			}
			if !strings.Contains(strings.ToLower(err.Error()), tc.wantTag) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantTag)
			}
		})
	}
}

func TestPhi02MutuallyRecursiveExplicitPhisAndChainedSplitSelect(t *testing.T) {
	t.Run("IrreducibleMutualPhi_G04_B12", func(t *testing.T) {
		fn := core.Function{
			Name:    "mutual_phi",
			Address: 0x1000,
			Blocks: []core.Block{
				{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rdi", 64)),
					dConst(2, 1, 64, 0x1002),
					dConst(3, 2, 64, 0x1004),
					{Kind: core.OpBranch, Address: 0x1006, Operands: []core.Operand{dOpVal(1, 64)}, Targets: []core.BlockID{2, 3}},
				}},
				{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
					{Kind: core.OpPhi, Address: 0x1010, Operands: []core.Operand{dOpVal(2, 64), dOpVal(20, 64)}, Targets: []core.BlockID{1, 3}, Results: []core.Value{{ID: 10, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
					{Kind: core.OpJump, Address: 0x1014, Targets: []core.BlockID{3}},
				}},
				{ID: 3, Address: 0x1020, Instructions: []core.Instruction{
					{Kind: core.OpPhi, Address: 0x1020, Operands: []core.Operand{dOpVal(3, 64), dOpVal(10, 64)}, Targets: []core.BlockID{1, 2}, Results: []core.Value{{ID: 20, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
					dInst(core.OpReadRegister, 4, 64, 0x1024, dOpReg("rsi", 64)),
					{Kind: core.OpBranch, Address: 0x1028, Operands: []core.Operand{dOpVal(4, 64)}, Targets: []core.BlockID{2, 4}},
				}},
				{ID: 4, Address: 0x1030, Instructions: []core.Instruction{
					dInst(core.OpReturn, 0, 64, 0x1030, dOpVal(20, 64)),
				}},
			},
		}
		res, err := Convert(context.Background(), amd64LowIR(fn), WithProgramCache(ssa.ProgramCacheMemory))
		if err != nil {
			t.Fatalf("mutually recursive explicit PHIs failed: %v", err)
		}
		defer res.Program.Close()
	})

	t.Run("ChainedSplitSelectLabelsPreserved", func(t *testing.T) {
		fn := core.Function{
			Name:    "chained_select",
			Address: 0x1000,
			Blocks: []core.Block{{
				ID:      1,
				Address: 0x1000,
				Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rdi", 64)),
					dInst(core.OpReadRegister, 2, 64, 0x1002, dOpReg("rsi", 64)),
					dConst(3, 10, 64, 0x1004),
					dConst(4, 20, 64, 0x1006),
					dConst(5, 30, 64, 0x1008),
					{Kind: core.OpSelect, Address: 0x100a, Operands: []core.Operand{dOpVal(1, 64), dOpVal(3, 64), dOpVal(4, 64)}, Results: []core.Value{{ID: 6, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
					{Kind: core.OpSelect, Address: 0x100e, Operands: []core.Operand{dOpVal(2, 64), dOpVal(6, 64), dOpVal(5, 64)}, Results: []core.Value{{ID: 7, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
					dInst(core.OpReturn, 0, 64, 0x1012, dOpVal(7, 64)),
				},
			}},
		}
		res, err := Convert(context.Background(), amd64LowIR(fn),
			WithProgramCache(ssa.ProgramCacheMemory),
			WithLowIRPasses(pass.PassSplitSelect, pass.PassDropUnreachable, pass.PassReversePostorder),
		)
		if err != nil {
			t.Fatalf("chained SplitSelect failed: %v", err)
		}
		defer res.Program.Close()
	})
}

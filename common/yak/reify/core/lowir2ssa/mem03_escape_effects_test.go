package lowir2ssa

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestMem03EscapeCallAndEffects(t *testing.T) {
	ctx := context.Background()

	// 1. Escape through OpPhi into a call invalidates local frame slot.
	t.Run("EscapeThroughPhiInvalidatesFrame", func(t *testing.T) {
		fn := core.Function{
			Name:    "esc_phi",
			Address: 0x1000,
			Blocks: []core.Block{
				{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rsp", 64)),
					dConst(2, 32, 64, 0x1002),
					{Kind: core.OpSub, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64), dOpVal(2, 64)}, Results: []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
					dInst(core.OpReadRegister, 4, 64, 0x1006, dOpReg("rdi", 64)),
					{Kind: core.OpBranch, Address: 0x1008, Operands: []core.Operand{dOpVal(4, 64)}, Targets: []core.BlockID{2, 3}},
				}},
				{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
					{Kind: core.OpJump, Address: 0x1010, Targets: []core.BlockID{4}},
				}},
				{ID: 3, Address: 0x1020, Instructions: []core.Instruction{
					dConst(5, 0, 64, 0x1020),
					{Kind: core.OpJump, Address: 0x1022, Targets: []core.BlockID{4}},
				}},
				{ID: 4, Address: 0x1030, Instructions: []core.Instruction{
					{Kind: core.OpPhi, Address: 0x1030, Operands: []core.Operand{dOpVal(3, 64), dOpVal(5, 64)}, Targets: []core.BlockID{2, 3}, Results: []core.Value{{ID: 6, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
					dConst(7, 0, 64, 0x1032),
					{Kind: core.OpStore, Address: 0x1034, Operands: []core.Operand{dOpVal(3, 64), dOpVal(7, 64)}, Effects: core.EffectWriteMemory},
					{Kind: core.OpCall, Address: 0x1036, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "ext_mutate"}, dOpVal(6, 64)}, Effects: core.EffectCall | core.EffectUnknown},
					{Kind: core.OpLoad, Address: 0x1038, Operands: []core.Operand{dOpVal(3, 64)}, Results: []core.Value{{ID: 8, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory},
					dInst(core.OpReturn, 0, 64, 0x103a, dOpVal(8, 64)),
				}},
			},
		}
		res, err := Convert(ctx, amd64LowIR(fn),
			WithProgramCache(ssa.ProgramCacheMemory),
			WithMachineModel(),
			WithLowIRPasses(pass.PassDropUnreachable, pass.PassReversePostorder),
		)
		if err != nil {
			t.Fatalf("Convert failed: %v", err)
		}
		defer res.Program.Close()
		var ssaFn *ssa.Function
		res.Program.Funcs.ForEach(func(_ string, f *ssa.Function) bool {
			if f != nil && f.GetName() == "esc_phi" {
				ssaFn = f
				return false
			}
			return true
		})
		reloaded := false
		for _, eff := range res.Machine.Effects[ssaFn] {
			if eff.Kind == ssamachine.Load {
				if _, isConst := ssa.ToConstInst(eff.Result); isConst {
					t.Fatal("load after Phi-escaped call folded to stale constant 0")
				}
				reloaded = true
			}
		}
		if !reloaded {
			t.Fatal("missing reload after Phi-escaped call")
		}
	})

	// 2. Allocator matching must not use substring matching (e.g. my_malloc_writer).
	t.Run("AllocatorNameExactMatchOnly", func(t *testing.T) {
		if canonicalAllocatorName("my_malloc_writer") == "malloc" {
			t.Fatal("substring my_malloc_writer falsely matched malloc")
		}
		if canonicalAllocatorName("malloc@plt") != "malloc" || canonicalAllocatorName("__imp_malloc") != "malloc" {
			t.Fatal("expected exact malloc wrapper normalization to match malloc")
		}
	})

	// 3. Resultless side-effecting intrinsic is preserved as an SSA call and kills cached memory.
	t.Run("ResultlessEffectfulIntrinsicPreservedAndInvalidates", func(t *testing.T) {
		fn := core.Function{
			Name:    "effectful_intr",
			Address: 0x1000,
			Blocks: []core.Block{{
				ID:      1,
				Address: 0x1000,
				Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rsp", 64)),
					dConst(2, 32, 64, 0x1002),
					{Kind: core.OpSub, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64), dOpVal(2, 64)}, Results: []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
					dConst(4, 99, 64, 0x1006),
					{Kind: core.OpStore, Address: 0x1008, Operands: []core.Operand{dOpVal(3, 64), dOpVal(4, 64)}, Effects: core.EffectWriteMemory},
					{Kind: core.OpIntrinsic, Address: 0x100a, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "x86.mfence"}}, Effects: core.EffectWriteMemory | core.EffectVolatile},
					{Kind: core.OpLoad, Address: 0x100c, Operands: []core.Operand{dOpVal(3, 64)}, Results: []core.Value{{ID: 5, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory},
					dInst(core.OpReturn, 0, 64, 0x100e, dOpVal(5, 64)),
				},
			}},
		}
		res, err := Convert(ctx, amd64LowIR(fn),
			WithProgramCache(ssa.ProgramCacheMemory),
			WithMachineModel(),
			WithLowIRPasses(pass.PassDropUnreachable),
		)
		if err != nil {
			t.Fatalf("Convert failed: %v", err)
		}
		defer res.Program.Close()
		var ssaFn *ssa.Function
		res.Program.Funcs.ForEach(func(_ string, f *ssa.Function) bool {
			if f != nil && f.GetName() == "effectful_intr" {
				ssaFn = f
				return false
			}
			return true
		})
		foundFenceCall := false
		for _, bid := range ssaFn.Blocks {
			blk, _ := ssaFn.GetBasicBlockByID(bid)
			for _, iid := range blk.Insts {
				if inst, ok := ssaFn.GetInstructionById(iid); ok {
					if call, ok := inst.(*ssa.Call); ok {
						if m, ok := ssaFn.GetValueById(call.Method); ok && strings.Contains(m.GetName(), "x86_mfence") {
							foundFenceCall = true
						}
					}
				}
			}
		}
		if !foundFenceCall {
			t.Fatal("resultless effectful intrinsic x86.mfence was dropped")
		}
		for _, eff := range res.Machine.Effects[ssaFn] {
			if eff.Kind == ssamachine.Load {
				if _, isConst := ssa.ToConstInst(eff.Result); isConst {
					t.Fatal("load after memory-writing volatile fence folded to stale constant")
				}
			}
		}
	})
}

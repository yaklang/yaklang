package lowir2ssa

import (
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestMem02ReachableEdgeDataflowAndFixedPoint(t *testing.T) {
	ctx := context.Background()

	// B1: both arms write 8-byte constant 0 to A=rsp-32 -> join meets Known(0) with 2 distinct sources.
	t.Run("B1_EqualConstantMeetRetainsTwoSources", func(t *testing.T) {
		fn := core.Function{
			Name:    "mem02_b1",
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
					dConst(5, 0, 64, 0x1010),
					{Kind: core.OpStore, Address: 0x1012, Operands: []core.Operand{dOpVal(3, 64), dOpVal(5, 64)}, Effects: core.EffectWriteMemory},
					{Kind: core.OpJump, Address: 0x1014, Targets: []core.BlockID{4}},
				}},
				{ID: 3, Address: 0x1020, Instructions: []core.Instruction{
					dConst(6, 0, 64, 0x1020),
					{Kind: core.OpStore, Address: 0x1022, Operands: []core.Operand{dOpVal(3, 64), dOpVal(6, 64)}, Effects: core.EffectWriteMemory},
					{Kind: core.OpJump, Address: 0x1024, Targets: []core.BlockID{4}},
				}},
				{ID: 4, Address: 0x1030, Instructions: []core.Instruction{
					{Kind: core.OpLoad, Address: 0x1030, Operands: []core.Operand{dOpVal(3, 64)}, Results: []core.Value{{ID: 7, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory},
					dInst(core.OpReturn, 0, 64, 0x1034, dOpVal(7, 64)),
				}},
			},
		}
		conv := &converter{
			ctx:     ctx,
			pointer: 8,
			facts:   amd64LowIR(fn).Facts(),
			defs:    make(map[core.ValueID]*core.Instruction),
			values:  make(map[core.ValueID]ssa.Value),
		}
		for i := range fn.Blocks {
			for j := range fn.Blocks[i].Instructions {
				inst := &fn.Blocks[i].Instructions[j]
				for _, r := range inst.Results {
					conv.defs[r.ID] = inst
				}
			}
		}
		conv.cfg = buildFunctionCFG(ctx, fn)
		conv.predsOf = conv.cfg.Preds
		conv.idom = dominators(ctx, conv.cfg.Entry, conv.cfg.Preds, conv.cfg.Succs)
		df := conv.solveMemoryDataflow(conv.cfg.View, 128)
		if df.Aborted || len(df.Regions) != 1 {
			t.Fatalf("unexpected df state: aborted=%v regions=%d", df.Aborted, len(df.Regions))
		}
		st := df.IN[4][0]
		if st.Kind != memLatKnown || !st.HasConst || st.ConstVal != 0 || len(st.Sources) != 2 {
			t.Fatalf("B1 join state = %+v, want Known(const=0, 2 sources)", st)
		}
		// Budget=0 must abort cleanly with Top everywhere.
		dfZero := conv.solveMemoryDataflow(conv.cfg.View, 0)
		if !dfZero.Aborted || dfZero.IN[4][0].Kind != memLatTop {
			t.Fatalf("budget=0 did not fall back to Top: aborted=%v state=%+v", dfZero.Aborted, dfZero.IN[4][0])
		}
	})

	// B2: loop back-edge partial overwrite at A+4 forces IN[header][A] = Top (reload!).
	t.Run("B2_LoopBackEdgePartialOverwriteForcesTop", func(t *testing.T) {
		fn := core.Function{
			Name:    "mem02_b2",
			Address: 0x1000,
			Blocks: []core.Block{
				{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rsp", 64)),
					dConst(2, 32, 64, 0x1002),
					{Kind: core.OpSub, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64), dOpVal(2, 64)}, Results: []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
					dConst(4, 0, 64, 0x1006),
					{Kind: core.OpStore, Address: 0x1008, Operands: []core.Operand{dOpVal(3, 64), dOpVal(4, 64)}, Effects: core.EffectWriteMemory},
					{Kind: core.OpJump, Address: 0x100a, Targets: []core.BlockID{2}},
				}},
				{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
					{Kind: core.OpLoad, Address: 0x1010, Operands: []core.Operand{dOpVal(3, 64)}, Results: []core.Value{{ID: 5, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory},
					dInst(core.OpReadRegister, 6, 64, 0x1012, dOpReg("rdi", 64)),
					{Kind: core.OpBranch, Address: 0x1014, Operands: []core.Operand{dOpVal(6, 64)}, Targets: []core.BlockID{3, 4}},
				}},
				{ID: 3, Address: 0x1020, Instructions: []core.Instruction{
					dConst(7, 4, 64, 0x1020),
					{Kind: core.OpAdd, Address: 0x1022, Operands: []core.Operand{dOpVal(3, 64), dOpVal(7, 64)}, Results: []core.Value{{ID: 8, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
					dConst(9, 1, 32, 0x1024),
					{Kind: core.OpStore, Address: 0x1026, Operands: []core.Operand{dOpVal(8, 64), dOpVal(9, 32)}, Effects: core.EffectWriteMemory},
					{Kind: core.OpJump, Address: 0x1028, Targets: []core.BlockID{2}},
				}},
				{ID: 4, Address: 0x1030, Instructions: []core.Instruction{
					dInst(core.OpReturn, 0, 64, 0x1030, dOpVal(5, 64)),
				}},
			},
		}
		res, err := Convert(ctx, amd64LowIR(fn),
			WithProgramCache(ssa.ProgramCacheMemory),
			WithMachineModel(),
			WithLowIRPasses(pass.PassDropUnreachable, pass.PassReversePostorder),
		)
		if err != nil {
			t.Fatalf("Convert B2 failed: %v", err)
		}
		defer res.Program.Close()
		var ssaFn *ssa.Function
		res.Program.Funcs.ForEach(func(_ string, f *ssa.Function) bool {
			if f != nil && f.GetName() == "mem02_b2" {
				ssaFn = f
				return false
			}
			return true
		})
		for _, eff := range res.Machine.Effects[ssaFn] {
			if eff.Block != nil && eff.Block.GetName() == "b2" && eff.Result != nil {
				if _, isConst := ssa.ToConstInst(eff.Result); isConst {
					t.Fatal("B2 loop header folded load to stale constant across partial back-edge overwrite")
				}
			}
		}
	})

	// A4: disjoint right-adjacent arm write at A+8 preserves Known(0) at join!
	t.Run("A4_DisjointWritePreservesKnownAtJoin", func(t *testing.T) {
		fn := core.Function{
			Name:    "mem02_a4",
			Address: 0x1000,
			Blocks: []core.Block{
				{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rsp", 64)),
					dConst(2, 32, 64, 0x1002),
					{Kind: core.OpSub, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64), dOpVal(2, 64)}, Results: []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
					dConst(4, 0, 64, 0x1006),
					{Kind: core.OpStore, Address: 0x1008, Operands: []core.Operand{dOpVal(3, 64), dOpVal(4, 64)}, Effects: core.EffectWriteMemory},
					dInst(core.OpReadRegister, 5, 64, 0x100a, dOpReg("rdi", 64)),
					{Kind: core.OpBranch, Address: 0x100c, Operands: []core.Operand{dOpVal(5, 64)}, Targets: []core.BlockID{2, 3}},
				}},
				{ID: 2, Address: 0x1020, Instructions: []core.Instruction{
					dConst(6, 8, 64, 0x1020),
					{Kind: core.OpAdd, Address: 0x1022, Operands: []core.Operand{dOpVal(3, 64), dOpVal(6, 64)}, Results: []core.Value{{ID: 7, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
					dConst(8, 1, 32, 0x1024),
					{Kind: core.OpStore, Address: 0x1026, Operands: []core.Operand{dOpVal(7, 64), dOpVal(8, 32)}, Effects: core.EffectWriteMemory},
					{Kind: core.OpJump, Address: 0x1028, Targets: []core.BlockID{3}},
				}},
				{ID: 3, Address: 0x1030, Instructions: []core.Instruction{
					{Kind: core.OpLoad, Address: 0x1030, Operands: []core.Operand{dOpVal(3, 64)}, Results: []core.Value{{ID: 9, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory},
					dInst(core.OpReturn, 0, 64, 0x1034, dOpVal(9, 64)),
				}},
			},
		}
		conv := &converter{
			ctx:     ctx,
			pointer: 8,
			facts:   amd64LowIR(fn).Facts(),
			defs:    make(map[core.ValueID]*core.Instruction),
			values:  make(map[core.ValueID]ssa.Value),
		}
		for i := range fn.Blocks {
			for j := range fn.Blocks[i].Instructions {
				inst := &fn.Blocks[i].Instructions[j]
				for _, r := range inst.Results {
					conv.defs[r.ID] = inst
				}
			}
		}
		conv.cfg = buildFunctionCFG(ctx, fn)
		conv.predsOf = conv.cfg.Preds
		conv.idom = dominators(ctx, conv.cfg.Entry, conv.cfg.Preds, conv.cfg.Succs)
		df := conv.solveMemoryDataflow(conv.cfg.View, 128)
		st := df.IN[3][0]
		if st.Kind != memLatKnown || !st.HasSingle || st.StoreVer.BlockID != 1 {
			t.Fatalf("A4 join state = %+v, want Known(single dominating store from b1)", st)
		}
	})
}

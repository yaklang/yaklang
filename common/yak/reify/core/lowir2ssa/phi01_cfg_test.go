package lowir2ssa

import (
	"context"
	"math"
	"reflect"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestPhi01EntryNormalizationAndIdempotence(t *testing.T) {
	t.Run("SingleBlockSelfLoopAndMaxBlockID", func(t *testing.T) {
		const maxID = core.BlockID(math.MaxUint64)
		orig := core.Function{
			Name:    "max_self_loop",
			Address: 0x1000,
			Blocks: []core.Block{{
				ID:      maxID,
				Address: 0x1000,
				Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rdi", 64)),
					dConst(2, 1, 64, 0x1002),
					dInst(core.OpAdd, 3, 64, 0x1004, dOpVal(1, 64), dOpVal(2, 64)),
					dInst(core.OpWriteRegister, 0, 64, 0x1006, dOpReg("rdi", 64), dOpVal(3, 64)),
					{Kind: core.OpJump, Address: 0x1008, Targets: []core.BlockID{maxID}},
				},
			}},
		}
		origCopy := append([]core.Block(nil), orig.Blocks...)
		cfg := buildFunctionCFG(context.Background(), orig)
		if !cfg.SyntheticEntry || cfg.ExtraBlocks != 1 {
			t.Fatalf("expected synthetic entry preheader, got synth=%v extra=%d", cfg.SyntheticEntry, cfg.ExtraBlocks)
		}
		if cfg.Entry == 0 || cfg.Entry == maxID {
			t.Fatalf("fresh preheader ID invalid: %d", cfg.Entry)
		}
		if cfg.RealEntry != maxID {
			t.Fatalf("RealEntry = %d, want %d", cfg.RealEntry, maxID)
		}
		if len(cfg.Preds[cfg.Entry]) != 0 {
			t.Fatalf("synthetic entry preds = %v, want empty", cfg.Preds[cfg.Entry])
		}
		if !reflect.DeepEqual(cfg.Preds[maxID], []core.BlockID{cfg.Entry, maxID}) {
			t.Fatalf("header preds = %v, want [%d %d]", cfg.Preds[maxID], cfg.Entry, maxID)
		}
		if !reflect.DeepEqual(orig.Blocks, origCopy) {
			t.Fatal("buildFunctionCFG mutated original function blocks")
		}
		// Idempotence: normalizing View a second time produces identical blocks & edges.
		cfg2 := buildFunctionCFG(context.Background(), cfg.View)
		if cfg2.SyntheticEntry || cfg2.ExtraBlocks != 0 {
			t.Fatalf("second normalization added extra preheader: synth=%v extra=%d", cfg2.SyntheticEntry, cfg2.ExtraBlocks)
		}
		if !reflect.DeepEqual(cfg2.Blocks, cfg.Blocks) || !reflect.DeepEqual(cfg2.Preds, cfg.Preds) || !reflect.DeepEqual(cfg2.Succs, cfg.Succs) {
			t.Fatalf("second normalization diverged: blocks=%v vs %v", cfg2.Blocks, cfg.Blocks)
		}
	})

	t.Run("DeadBlockToEntryNoPreheader_G06", func(t *testing.T) {
		fn := core.Function{
			Name:    "dead_to_entry",
			Address: 0x1000,
			Blocks: []core.Block{
				{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					dConst(1, 7, 64, 0x1000),
					dInst(core.OpReturn, 0, 64, 0x1004, dOpVal(1, 64)),
				}},
				{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
					{Kind: core.OpJump, Address: 0x1010, Targets: []core.BlockID{1}},
				}},
			},
		}
		cfg := buildFunctionCFG(context.Background(), fn)
		if cfg.SyntheticEntry || cfg.Entry != 1 {
			t.Fatalf("dead predecessor triggered synthetic preheader: synth=%v entry=%d", cfg.SyntheticEntry, cfg.Entry)
		}
		if len(cfg.Blocks) != 1 || cfg.Blocks[0] != 1 {
			t.Fatalf("expected only reachable block [1], got %v", cfg.Blocks)
		}
	})

	t.Run("ParallelIdenticalEdgesSinglePred_G07", func(t *testing.T) {
		fn := core.Function{
			Name:    "parallel_same_target",
			Address: 0x1000,
			Blocks: []core.Block{
				{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rdi", 64)),
					{Kind: core.OpBranch, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64)}, Targets: []core.BlockID{2, 2}},
				}},
				{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
					dConst(2, 9, 64, 0x1010),
					dInst(core.OpReturn, 0, 64, 0x1014, dOpVal(2, 64)),
				}},
			},
		}
		ir := amd64LowIR(fn)
		for _, mode := range standardPipelineModes() {
			run := runStagedLowIR(context.Background(), ir, mode)
			defer run.close()
			if run.Err != nil {
				t.Fatalf("%s failed: %v", mode.Name, run.Err)
			}
			snap, _ := run.snapshot(StageAfterFinish, "")
			for _, b := range snap.Blocks {
				if b.LowIRBlock == 2 && !reflect.DeepEqual(b.Preds, []core.BlockID{1}) {
					t.Fatalf("%s: block b2 preds = %v, want [1]", mode.Name, b.Preds)
				}
			}
		}
	})

	t.Run("ExternalTakenLocalFallthroughAndSameAddrBlocks", func(t *testing.T) {
		br := core.Instruction{Kind: core.OpBranch, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64)}}
		br.SetBranchSlots(core.ExternalBranchSlot(0x4040, ""), core.LocalBranchSlot(2))
		fn := core.Function{
			Name:    "ext_and_same_addr",
			Address: 0x1000,
			Blocks: []core.Block{
				{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rdi", 64)),
					br,
				}},
				{ID: 2, Address: 0x1000, Instructions: []core.Instruction{
					dConst(2, 42, 64, 0x1000),
					dInst(core.OpReturn, 0, 64, 0x1004, dOpVal(2, 64)),
				}},
			},
		}
		cfg := buildFunctionCFG(context.Background(), fn)
		if cfg.SyntheticEntry {
			t.Fatal("unexpected synthetic entry")
		}
		if !reflect.DeepEqual(cfg.Succs[1], []core.BlockID{2}) {
			t.Fatalf("internal succs of b1 = %v, want [2] (no bogus internal block for external slot)", cfg.Succs[1])
		}
		res, err := Convert(context.Background(), amd64LowIR(fn), WithProgramCache(ssa.ProgramCacheMemory))
		if err != nil {
			t.Fatalf("Convert failed: %v", err)
		}
		defer res.Program.Close()
		for _, d := range res.Diagnostics {
			if d.Code == "lowir2ssa-cfg-mismatch" {
				t.Fatalf("unexpected cfg mismatch diagnostic: %+v", d)
			}
		}
	})

	t.Run("EntrySelfLoopProducesValidParamAndBackEdgePhi", func(t *testing.T) {
		fn := core.Function{
			Name:    "entry_loop_values",
			Address: 0x1000,
			Blocks: []core.Block{
				{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rdi", 64)),
					dConst(2, 1, 64, 0x1002),
					dInst(core.OpAdd, 3, 64, 0x1004, dOpVal(1, 64), dOpVal(2, 64)),
					dInst(core.OpWriteRegister, 0, 64, 0x1006, dOpReg("rdi", 64), dOpVal(3, 64)),
					dConst(4, 3, 64, 0x1008),
					dInst(core.OpULess, 5, 1, 0x100a, dOpVal(3, 64), dOpVal(4, 64)),
					{Kind: core.OpBranch, Address: 0x100c, Operands: []core.Operand{dOpVal(5, 1)}, Targets: []core.BlockID{1, 2}},
				}},
				{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 6, 64, 0x1010, dOpReg("rdi", 64)),
					dInst(core.OpReturn, 0, 64, 0x1014, dOpVal(6, 64)),
				}},
			},
		}
		for _, mode := range standardPipelineModes() {
			run := runStagedLowIR(context.Background(), amd64LowIR(fn), mode)
			defer run.close()
			if run.Err != nil {
				t.Fatalf("%s failed: %v", mode.Name, run.Err)
			}
			snap, _ := run.snapshot(StageAfterFinish, "")
			if len(snap.Blocks) != 3 {
				t.Fatalf("%s: expected 3 blocks (P, b1, b2), got %d", mode.Name, len(snap.Blocks))
			}
			if len(snap.Blocks[0].Preds) != 0 {
				t.Fatalf("%s: preheader preds=%v want empty", mode.Name, snap.Blocks[0].Preds)
			}
			h := snap.Blocks[1]
			if h.LowIRBlock != 1 || len(h.Preds) != 2 || h.Preds[1] != 1 {
				t.Fatalf("%s: header b1 preds=%v want [P, 1]", mode.Name, h.Preds)
			}
			var rdiPhi *PhiSnapshot
			for i := range h.Phis {
				if h.Phis[i].Name == "reg:rdi" {
					rdiPhi = &h.Phis[i]
					break
				}
			}
			if rdiPhi == nil || len(rdiPhi.Edges) != 2 {
				t.Fatalf("%s: missing 2-edge reg:rdi phi in header: %+v", mode.Name, h.Phis)
			}
			v0, _ := snap.SSAFunction.GetValueById(rdiPhi.Edges[0])
			v1, _ := snap.SSAFunction.GetValueById(rdiPhi.Edges[1])
			if _, ok := v0.(*ssa.Parameter); !ok {
				t.Fatalf("%s: preheader edge value = %T, want *ssa.Parameter", mode.Name, v0)
			}
			if _, ok := ssa.ToBinOp(v1); !ok {
				t.Fatalf("%s: back-edge value = %T, want BinOp(add)", mode.Name, v1)
			}
		}
	})
}

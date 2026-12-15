package pass

import (
	"fmt"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func cloneFunctionForDCE(fn *core.Function) *core.Function {
	out := &core.Function{
		ID:      fn.ID,
		Address: fn.Address,
		Blocks:  make([]core.Block, len(fn.Blocks)),
	}
	for i, b := range fn.Blocks {
		insts := make([]core.Instruction, len(b.Instructions))
		copy(insts, b.Instructions)
		out.Blocks[i] = core.Block{ID: b.ID, Address: b.Address, Instructions: insts}
	}
	return out
}

// buildFlagsChainFunction constructs a reverse-ordered multi-block CFG of length n
// containing a dead chained flags.* dependency sequence (including duplicate operands
// and shared base values) followed by a live flag consumer at the exit.
func buildFlagsChainFunction(n int, sparseIDs bool, withLoop bool) *core.Function {
	idOf := func(k int) core.ValueID {
		if sparseIDs {
			return core.ValueID(1<<26) + core.ValueID(k*17+1)
		}
		return core.ValueID(k + 1)
	}
	i64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	i1 := core.ValueType{Kind: core.TypeInteger, Bits: 1}

	// Build blocks in reverse order to stress backward liveness propagation:
	// execution order is block n -> block n-1 -> ... -> block 1 -> block n+1 (exit).
	blocks := make([]core.Block, 0, n+1)

	// Block 1..n stored in reverse execution order (block IDs 1..n where b_1 jumps to exit, b_k jumps to b_{k-1}).
	// Put a long chain of n dead flags.add instructions inside block n (the entry), where each flags.add
	// references the previous flags.add's result twice (duplicate operands) and writes rflags.
	entryInsts := make([]core.Instruction, 0, n*2+4)
	baseV := idOf(0)
	entryInsts = append(entryInsts, core.Instruction{
		Kind:     core.OpConstant,
		Operands: []core.Operand{{Kind: core.OperandConstant, Literal: []byte{1}, Type: i64}},
		Results:  []core.Value{{ID: baseV, Type: i64}},
	})
	prev := baseV
	for i := 1; i <= n; i++ {
		v := idOf(i)
		entryInsts = append(entryInsts,
			core.Instruction{
				Kind: core.OpIntrinsic,
				Operands: []core.Operand{
					{Kind: core.OperandSymbol, Name: "flags.add"},
					{Kind: core.OperandValue, Value: prev},
					{Kind: core.OperandValue, Value: prev}, // duplicate operand!
					{Kind: core.OperandValue, Value: baseV},
				},
				Results: []core.Value{{ID: v, Type: i64}},
				Effects: core.EffectWriteRegister,
			},
			core.Instruction{
				Kind: core.OpWriteRegister,
				Operands: []core.Operand{
					{Kind: core.OperandRegister, Name: "rflags"},
					{Kind: core.OperandValue, Value: v},
				},
				Effects: core.EffectWriteRegister,
			},
		)
		prev = v
	}
	// Overwrite all flags with a live flags.cmp at the end of entry block.
	liveCmp := idOf(n + 1)
	entryInsts = append(entryInsts,
		core.Instruction{
			Kind: core.OpIntrinsic,
			Operands: []core.Operand{
				{Kind: core.OperandSymbol, Name: "flags.cmp"},
				{Kind: core.OperandValue, Value: baseV},
				{Kind: core.OperandValue, Value: baseV},
			},
			Results: []core.Value{{ID: liveCmp, Type: i64}},
			Effects: core.EffectWriteRegister,
		},
		core.Instruction{
			Kind: core.OpWriteRegister,
			Operands: []core.Operand{
				{Kind: core.OperandRegister, Name: "rflags"},
				{Kind: core.OperandValue, Value: liveCmp},
			},
			Effects: core.EffectWriteRegister,
		},
		core.Instruction{Kind: core.OpJump, Targets: []core.BlockID{core.BlockID(n)}},
	)

	// Intermediate pass-through blocks in reverse order (IDs 2..n), with optional back-edge cycle.
	// Entry block gets ID n+1, followed by blocks n, n-1, ..., 2, 1 (exit) -> reverse topological!
	entryID := core.BlockID(n + 1)
	exitID := core.BlockID(1)
	// Place exit block FIRST in slice (index 0) and chain backwards so naive forward/reverse sweeps take O(B) passes.
	rdV := idOf(n + 2)
	condV := idOf(n + 3)
	blocks = append(blocks, core.Block{
		ID: exitID,
		Instructions: []core.Instruction{
			{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags"}}, Results: []core.Value{{ID: rdV, Type: i64}}, Effects: core.EffectReadRegister},
			{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "cond.b"}, {Kind: core.OperandValue, Value: rdV}}, Results: []core.Value{{ID: condV, Type: i1}}, Effects: core.EffectReadRegister},
			{Kind: core.OpReturn, Operands: []core.Operand{{Kind: core.OperandValue, Value: condV}}},
		},
	})
	for k := 2; k <= n; k++ {
		var term core.Instruction
		if withLoop && k == n/2 && k > 2 {
			term = core.Instruction{
				Kind:     core.OpBranch,
				Operands: []core.Operand{{Kind: core.OperandValue, Value: baseV}},
				Targets:  []core.BlockID{core.BlockID(k - 1), core.BlockID(k + 1)},
			}
		} else {
			term = core.Instruction{Kind: core.OpJump, Targets: []core.BlockID{core.BlockID(k - 1)}}
		}
		// Include an INC in block k that preserves CF!
		incV := idOf(n + 10 + k)
		blocks = append(blocks, core.Block{
			ID: core.BlockID(k),
			Instructions: []core.Instruction{
				{
					Kind: core.OpIntrinsic,
					Operands: []core.Operand{
						{Kind: core.OperandSymbol, Name: "flags.inc"},
						{Kind: core.OperandValue, Value: baseV},
						{Kind: core.OperandValue, Value: baseV},
						{Kind: core.OperandValue, Value: baseV},
					},
					Results: []core.Value{{ID: incV, Type: i64}},
					Effects: core.EffectWriteRegister,
				},
				{
					Kind:     core.OpWriteRegister,
					Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags"}, {Kind: core.OperandValue, Value: incV}},
					Effects:  core.EffectWriteRegister,
				},
				term,
			},
		})
	}
	blocks = append(blocks, core.Block{ID: entryID, Instructions: entryInsts})
	return &core.Function{ID: 1, Blocks: blocks}
}

func TestPERF04BWorklistDCEScalingEquivalenceAndSafety(t *testing.T) {
	defer SetUseWorklistDCE(SetUseWorklistDCE(true))
	facts := lift02X86Facts()

	// 1. Scaling 256 -> 512 -> 1024 -> 2048 -> 4096 -> 8192: deletion visits grow <= 2.2x per doubling.
	prevPops := 0
	for _, n := range []int{256, 512, 1024, 2048, 4096, 8192} {
		fn := buildFlagsChainFunction(n, n == 1024, true)
		fnLegacy := cloneFunctionForDCE(fn)

		var wlStats DCEStats
		prevHook := setDCEStatsHook(&wlStats)
		SetUseWorklistDCE(true)
		removedWL := DropDeadFlags(fn, facts)
		setDCEStatsHook(prevHook)

		if wlStats.DeleteQueuePops > 2*n {
			t.Fatalf("n=%d: each pure def deleted at most once, got DeleteQueuePops=%d", n, wlStats.DeleteQueuePops)
		}
		if prevPops > 0 {
			ratio := float64(wlStats.DeleteQueuePops) / float64(prevPops)
			if ratio > 2.2 {
				t.Fatalf("n=%d: delete visit growth ratio=%.2f > 2.2 (prev=%d cur=%d)", n, ratio, prevPops, wlStats.DeleteQueuePops)
			}
		}
		prevPops = wlStats.DeleteQueuePops

		// Exact bit-for-bit parity with legacy fixed point on n=256 and n=512 (including sparse IDs and loop).
		if n <= 512 {
			SetUseWorklistDCE(false)
			removedLegacy := DropDeadFlags(fnLegacy, facts)
			SetUseWorklistDCE(true)
			if removedWL != removedLegacy {
				t.Fatalf("n=%d: worklist removed=%d != legacy removed=%d", n, removedWL, removedLegacy)
			}
			for bi := range fn.Blocks {
				if len(fn.Blocks[bi].Instructions) != len(fnLegacy.Blocks[bi].Instructions) {
					t.Fatalf("n=%d block %d: inst count mismatch wl=%d legacy=%d",
						n, fn.Blocks[bi].ID, len(fn.Blocks[bi].Instructions), len(fnLegacy.Blocks[bi].Instructions))
				}
			}
		}
		// Live flags.cmp MUST survive across all n flags.inc blocks because cond.b reads CF!
		if !hasFlagIntrinsic(fn, "flags.cmp") {
			t.Fatalf("n=%d: live flags.cmp was dropped across INC chain", n)
		}
	}

	// 2. Preserve side-effecting / trapping / calling / resultless instructions.
	i64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	safeFn := &core.Function{
		ID: 99,
		Blocks: []core.Block{{
			ID: 1,
			Instructions: []core.Instruction{
				{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: []byte{1}}}, Results: []core.Value{{ID: 1, Type: i64}}},
				// Trapping flags intrinsic must NOT be dropped.
				{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "flags.add"}, {Kind: core.OperandValue, Value: 1}}, Results: []core.Value{{ID: 2, Type: i64}}, Effects: core.EffectWriteRegister | core.EffectMayTrap},
				{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags"}, {Kind: core.OperandValue, Value: 2}}, Effects: core.EffectWriteRegister},
				// Call + resultless observable effect must NOT be dropped.
				{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "side_effect"}}, Effects: core.EffectCall},
				{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "x86.pause"}}, Effects: core.EffectUnknown},
				{Kind: core.OpReturn, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1}}},
			},
		}},
	}
	SetUseWorklistDCE(true)
	if removed := DropDeadFlags(safeFn, facts); removed != 0 {
		t.Fatalf("expected 0 removed for trapping/calling/resultless ops, got %d", removed)
	}
}

func BenchmarkDropDeadFlagsWorklist(b *testing.B) {
	facts := lift02X86Facts()
	for _, n := range []int{256, 1024, 4096} {
		template := buildFlagsChainFunction(n, false, true)
		for _, wl := range []bool{false, true} {
			mode := "legacy"
			if wl {
				mode = "worklist"
			}
			b.Run(fmt.Sprintf("n=%d/%s", n, mode), func(b *testing.B) {
				prev := SetUseWorklistDCE(wl)
				defer SetUseWorklistDCE(prev)
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					fn := cloneFunctionForDCE(template)
					_ = DropDeadFlags(fn, facts)
				}
			})
		}
	}
}

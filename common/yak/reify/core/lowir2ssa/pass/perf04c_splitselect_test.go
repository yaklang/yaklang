package pass

import (
	"encoding/binary"
	"fmt"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func buildChainedSelectFunction(n int, sameArms bool) *core.Function {
	i64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	i1 := core.ValueType{Kind: core.TypeInteger, Bits: 1}

	insts := make([]core.Instruction, 0, n*3+4)
	nextVal := core.ValueID(1)
	lit64 := func(v uint64) []byte {
		b := make([]byte, 8)
		binary.LittleEndian.PutUint64(b, v)
		return b
	}

	acc := nextVal
	nextVal++
	insts = append(insts, core.Instruction{
		Kind:     core.OpConstant,
		Operands: []core.Operand{{Kind: core.OperandConstant, Literal: lit64(1), Type: i64}},
		Results:  []core.Value{{ID: acc, Type: i64}},
	})

	for i := 0; i < n; i++ {
		// Condition ValueIDs are external inputs 100000+i so interpreter can drive every bitmask.
		condID := core.ValueID(100000 + i)
		alt := nextVal
		nextVal++
		step := nextVal
		nextVal++
		insts = append(insts,
			core.Instruction{
				Kind:     core.OpConstant,
				Operands: []core.Operand{{Kind: core.OperandConstant, Literal: lit64(uint64(i + 3)), Type: i64}},
				Results:  []core.Value{{ID: step, Type: i64}},
			},
			core.Instruction{
				Kind:     core.OpAdd,
				Operands: []core.Operand{{Kind: core.OperandValue, Value: acc, Type: i64}, {Kind: core.OperandValue, Value: step, Type: i64}},
				Results:  []core.Value{{ID: alt, Type: i64}},
			},
		)
		res := nextVal
		nextVal++
		falseArm := acc
		if sameArms {
			falseArm = alt
		}
		insts = append(insts, core.Instruction{
			Kind: core.OpSelect,
			Operands: []core.Operand{
				{Kind: core.OperandValue, Value: condID, Type: i1},
				{Kind: core.OperandValue, Value: alt, Type: i64},
				{Kind: core.OperandValue, Value: falseArm, Type: i64},
			},
			Results: []core.Value{{ID: res, Type: i64}},
		})
		acc = res
	}
	insts = append(insts, core.Instruction{Kind: core.OpJump, Targets: []core.BlockID{2}})

	// Successor block with an existing OpPhi referencing block 1 -> validates tailMap relabeling!
	phiOut := nextVal
	return &core.Function{
		ID: 1,
		Blocks: []core.Block{
			{ID: 1, Address: 0x1000, Instructions: insts},
			{
				ID:      2,
				Address: 0x2000,
				Instructions: []core.Instruction{
					{
						Kind:     core.OpPhi,
						Operands: []core.Operand{{Kind: core.OperandValue, Value: acc, Type: i64}},
						Targets:  []core.BlockID{1},
						Results:  []core.Value{{ID: phiOut, Type: i64}},
					},
					{Kind: core.OpReturn, Operands: []core.Operand{{Kind: core.OperandValue, Value: phiOut, Type: i64}}},
				},
			},
		},
	}
}

func evalLowIR(t *testing.T, fn *core.Function, conds []bool) uint64 {
	t.Helper()
	blockByID := make(map[core.BlockID]core.Block, len(fn.Blocks))
	for _, b := range fn.Blocks {
		blockByID[b.ID] = b
	}
	vals := make(map[core.ValueID]uint64, len(conds)+64)
	for i, c := range conds {
		if c {
			vals[core.ValueID(100000+i)] = 1
		} else {
			vals[core.ValueID(100000+i)] = 0
		}
	}
	readOp := func(op core.Operand) uint64 {
		switch op.Kind {
		case core.OperandValue:
			return vals[op.Value]
		case core.OperandConstant:
			v, _ := core.ReadLiteral(op.Literal, op.Type.Bits)
			return v
		default:
			return 0
		}
	}

	cur := fn.Blocks[0].ID
	var prev core.BlockID
	for steps := 0; steps < len(fn.Blocks)*4+16; steps++ {
		blk := blockByID[cur]
		jumped := false
		for _, ins := range blk.Instructions {
			switch ins.Kind {
			case core.OpConstant:
				vals[ins.Results[0].ID] = readOp(ins.Operands[0])
			case core.OpCopy:
				vals[ins.Results[0].ID] = readOp(ins.Operands[0])
			case core.OpAdd:
				vals[ins.Results[0].ID] = readOp(ins.Operands[0]) + readOp(ins.Operands[1])
			case core.OpSelect:
				if readOp(ins.Operands[0]) != 0 {
					vals[ins.Results[0].ID] = readOp(ins.Operands[1])
				} else {
					vals[ins.Results[0].ID] = readOp(ins.Operands[2])
				}
			case core.OpPhi:
				matched := false
				for idx, tgt := range ins.Targets {
					if tgt == prev {
						vals[ins.Results[0].ID] = readOp(ins.Operands[idx])
						matched = true
						break
					}
				}
				if !matched {
					t.Fatalf("phi in block %d missing incoming edge from block %d (targets=%v)", cur, prev, ins.Targets)
				}
			case core.OpJump:
				prev = cur
				cur = ins.Targets[0]
				jumped = true
			case core.OpBranch:
				prev = cur
				if readOp(ins.Operands[0]) != 0 {
					cur = ins.Targets[0]
				} else {
					cur = ins.Targets[1]
				}
				jumped = true
			case core.OpReturn:
				return readOp(ins.Operands[0])
			}
			if jumped {
				break
			}
		}
	}
	t.Fatal("LowIR evaluation did not terminate")
	return 0
}

func TestPERF04CSplitSelectDeferralSafetyAnd256ExhaustiveEquivalence(t *testing.T) {
	// 1. Scaling 1, 32, 256, 1024 chained selects: pure deferral adds 0 blocks and 0 PHIs!
	for _, n := range []int{1, 32, 256, 1024} {
		fnSplit := buildChainedSelectFunction(n, false)
		fnDefer := buildChainedSelectFunction(n, false)

		stSplit := SplitSelectWithOptions(fnSplit, WithDeferPureSelect(false))
		stDefer := SplitSelectWithOptions(fnDefer, WithDeferPureSelect(true))

		if stSplit.AddedBlocks != 3*n || stSplit.AddedPHIs != n {
			t.Fatalf("n=%d split stats=%+v, want AddedBlocks=%d AddedPHIs=%d", n, stSplit, 3*n, n)
		}
		if stDefer.AddedBlocks != 0 || stDefer.AddedPHIs != 0 || stDefer.DeferredPure != n {
			t.Fatalf("n=%d defer stats=%+v, want 0 added blocks/PHIs and DeferredPure=%d", n, stDefer, n)
		}
		if len(fnDefer.Blocks) != 2 {
			t.Fatalf("n=%d deferred blocks=%d, want 2", n, len(fnDefer.Blocks))
		}
	}

	// 2. Identical arms always fold to OpCopy even with default DeferPureSelect=false!
	fnSame := buildChainedSelectFunction(32, true)
	stSame := SplitSelectWithOptions(fnSame, WithDeferPureSelect(false))
	if stSame.FoldedSameArm != 32 || stSame.AddedBlocks != 0 || stSame.AddedPHIs != 0 {
		t.Fatalf("same-arm fold stats=%+v, want 32 folded and 0 added blocks", stSame)
	}

	// 3. Unsafe selects (call, memory load, trapping div) MUST still split even when DeferPureSelect=true!
	i64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	i1 := core.ValueType{Kind: core.TypeInteger, Bits: 1}
	unsafeFn := &core.Function{
		ID: 7,
		Blocks: []core.Block{{
			ID: 1,
			Instructions: []core.Instruction{
				{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: []byte{1}}}, Results: []core.Value{{ID: 1, Type: i1}}},
				{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "foo"}}, Results: []core.Value{{ID: 2, Type: i64}}, Effects: core.EffectCall},
				{Kind: core.OpLoad, Operands: []core.Operand{{Kind: core.OperandValue, Value: 2}}, Results: []core.Value{{ID: 3, Type: i64}}, Effects: core.EffectReadMemory},
				{Kind: core.OpSDiv, Operands: []core.Operand{{Kind: core.OperandValue, Value: 2}, {Kind: core.OperandValue, Value: 3}}, Results: []core.Value{{ID: 4, Type: i64}}, Effects: core.EffectMayTrap},
				// 3 unsafe selects: call arm, memory-load arm, trapping-div arm.
				{Kind: core.OpSelect, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: i1}, {Kind: core.OperandValue, Value: 2, Type: i64}, {Kind: core.OperandValue, Value: 1, Type: i64}}, Results: []core.Value{{ID: 5, Type: i64}}},
				{Kind: core.OpSelect, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: i1}, {Kind: core.OperandValue, Value: 3, Type: i64}, {Kind: core.OperandValue, Value: 1, Type: i64}}, Results: []core.Value{{ID: 6, Type: i64}}},
				{Kind: core.OpSelect, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: i1}, {Kind: core.OperandValue, Value: 4, Type: i64}, {Kind: core.OperandValue, Value: 1, Type: i64}}, Results: []core.Value{{ID: 7, Type: i64}}},
				{Kind: core.OpReturn, Operands: []core.Operand{{Kind: core.OperandValue, Value: 7, Type: i64}}},
			},
		}},
	}
	stUnsafe := SplitSelectWithOptions(unsafeFn, WithDeferPureSelect(true))
	if stUnsafe.SplitCount != 3 || stUnsafe.DeferredPure != 0 {
		t.Fatalf("unsafe selects must split, got %+v", stUnsafe)
	}

	// 4. Exhaustive 256-case equivalence on 8 chained selects (2^8 combinations).
	fn8Split := buildChainedSelectFunction(8, false)
	fn8Defer := buildChainedSelectFunction(8, false)
	SplitSelectWithOptions(fn8Split, WithDeferPureSelect(false))
	SplitSelectWithOptions(fn8Defer, WithDeferPureSelect(true))
	for mask := 0; mask < 256; mask++ {
		conds := make([]bool, 8)
		for b := 0; b < 8; b++ {
			conds[b] = ((mask >> b) & 1) != 0
		}
		gotSplit := evalLowIR(t, fn8Split, conds)
		gotDefer := evalLowIR(t, fn8Defer, conds)
		if gotSplit != gotDefer {
			t.Fatalf("8-select mask=0x%02x mismatch: split=%d defer=%d", mask, gotSplit, gotDefer)
		}
	}

	// 5. Large 256-select graph: all-true, all-false, alternating, and 64 fixed seeds.
	fn256Split := buildChainedSelectFunction(256, false)
	fn256Defer := buildChainedSelectFunction(256, false)
	SplitSelectWithOptions(fn256Split, WithDeferPureSelect(false))
	SplitSelectWithOptions(fn256Defer, WithDeferPureSelect(true))
	checkVec := func(name string, conds []bool) {
		a := evalLowIR(t, fn256Split, conds)
		b := evalLowIR(t, fn256Defer, conds)
		if a != b {
			t.Fatalf("256-select %s mismatch: split=%d defer=%d", name, a, b)
		}
	}
	allTrue := make([]bool, 256)
	allFalse := make([]bool, 256)
	alt := make([]bool, 256)
	for i := 0; i < 256; i++ {
		allTrue[i] = true
		alt[i] = (i & 1) == 0
	}
	checkVec("all_true", allTrue)
	checkVec("all_false", allFalse)
	checkVec("alternating", alt)
	for seed := uint64(1); seed <= 64; seed++ {
		state := seed * 0x9e3779b97f4a7c15
		conds := make([]bool, 256)
		for i := 0; i < 256; i++ {
			state ^= state << 13
			state ^= state >> 7
			state ^= state << 17
			conds[i] = (state & 1) != 0
		}
		checkVec(fmt.Sprintf("seed_%d", seed), conds)
	}
}

func BenchmarkSplitSelect(b *testing.B) {
	for _, n := range []int{1, 32, 256, 1024} {
		for _, deferPure := range []bool{false, true} {
			mode := "split"
			if deferPure {
				mode = "defer_pure"
			}
			b.Run(fmt.Sprintf("n=%d/%s", n, mode), func(b *testing.B) {
				opts := WithDeferPureSelect(deferPure)
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					fn := buildChainedSelectFunction(n, false)
					_ = SplitSelectWithOptions(fn, opts)
				}
			})
		}
	}
}

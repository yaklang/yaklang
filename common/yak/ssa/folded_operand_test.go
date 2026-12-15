package ssa

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRepeatedOperandReplacement(t *testing.T) {
	from, to := NewConst(1), NewConst(9)
	from.SetId(1)
	to.SetId(9)
	sw := &Switch{Cond: 1, Label: []SwitchLabel{{Value: 1, Dest: 2}, {Value: 2, Dest: 1}, {Value: 1, Dest: 3}}}
	sw.ReplaceValue(from, to)
	require.Equal(t, int64(9), sw.Cond)
	require.Equal(t, []SwitchLabel{{Value: 9, Dest: 2}, {Value: 2, Dest: 1}, {Value: 9, Dest: 3}}, sw.Label)
	loop := &Loop{Init: 1, Cond: 1, Key: 2, Step: 1}
	loop.ReplaceValue(from, to)
	require.Equal(t, []int64{9, 9, 2, 9}, []int64{loop.Init, loop.Cond, loop.Key, loop.Step})
	alloc := &Make{Cap: 1, Len: 1, high: 1, low: 2, step: 1, parentI: 2}
	alloc.ReplaceValue(from, to)
	require.Equal(t, []int64{9, 9, 9, 2, 9, 2}, []int64{alloc.Cap, alloc.Len, alloc.high, alloc.low, alloc.step, alloc.parentI})
}

func TestRepeatedFoldedLoopEdges(t *testing.T) {
	for _, width := range []int{3, 5, 32} {
		for _, reload := range []bool{false, true} {
			t.Run(fmt.Sprintf("width=%d/reload=%t", width, reload), func(t *testing.T) {
				p := newSplitWriteProgram(t)
				b := p.NewFunction("choose").GetOrCreateBuilder()
				start, other := b.EmitUndefined("start"), b.EmitUndefined("other")
				phi := NewPhi(b.CurrentBlock, "value")
				b.CurrentBlock.Phis = append(b.CurrentBlock.Phis, phi.GetId())
				inputs := make(Values, width)
				for i := range inputs {
					inputs[i] = phi
				}
				middle := width / 2
				inputs[middle] = other
				join := b.EmitPhi("joined", inputs)
				SpinHandle("value", phi, start, join)
				require.Nil(t, p.Cache.GetInstruction(phi.GetId()))
				b.Finish()
				if reload {
					p.Cache.FlushCompileUnit("choose")
					p.Cache.FlushInstructionSaver()
					p.ReleasePersistedOrdinaryValues()
					row := p.Cache.GetInstruction(join.GetId())
					require.IsType(t, (*LazyInstruction)(nil), row)
					var ok bool
					join, ok = ToPhi(row)
					require.True(t, ok)
				}
				require.Len(t, join.Edge, width)
				require.Len(t, join.GetValues(), width)
				for i, id := range join.Edge {
					expect := start.GetId()
					if i == middle {
						expect = other.GetId()
					}
					require.Equal(t, expect, id)
					require.Equal(t, i != middle, join.IsLoopCarriedEdge(i))
				}
			})
		}
	}
}

func TestRepeatedLoopUseAndCondition(t *testing.T) {
	for _, op := range []string{"return", "if", "switch"} {
		for _, reload := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/reload=%t", op, reload), func(t *testing.T) {
				p := newSplitWriteProgram(t)
				b := p.NewFunction("reduce").GetOrCreateBuilder()
				start, other := b.EmitUndefined("start"), b.EmitUndefined("other")
				block := b.CurrentBlock
				phi := NewPhi(block, "state")
				block.Phis = append(block.Phis, phi.GetId())
				sum := b.EmitBinOp(OpAdd, phi, phi)
				var out Instruction
				switch op {
				case "return":
					out = b.EmitReturn(Values{phi, other, phi})
				case "if":
					branch := b.EmitIf()
					branch.SetCondition(phi)
					out = branch
				case "switch":
					out = b.EmitSwitch(phi, b.NewBasicBlock("default"), nil)
				}
				SpinHandle("state", phi, start, phi)
				require.Nil(t, p.Cache.GetInstruction(phi.GetId()))
				b.Finish()
				var ins Instruction = sum
				if reload {
					p.Cache.FlushCompileUnit("reduce")
					p.Cache.FlushInstructionSaver()
					p.ReleasePersistedOrdinaryValues()
					ins = p.Cache.GetInstruction(ins.GetId())
					require.IsType(t, (*LazyInstruction)(nil), ins)
					out = p.Cache.GetInstruction(out.GetId())
					var ok bool
					block, ok = ToBasicBlock(p.Cache.GetInstruction(block.GetId()))
					require.True(t, ok)
				}
				bin, ok := ToBinOp(ins)
				require.True(t, ok)
				require.Equal(t, start.GetId(), bin.X)
				require.Equal(t, start.GetId(), bin.Y)
				u, ok := ToUser(out)
				require.True(t, ok)
				if op == "return" {
					require.Equal(t, []int64{start.GetId(), other.GetId(), start.GetId()}, u.GetValues().GetIds())
				} else {
					require.Equal(t, []int64{start.GetId()}, block.GetConditionValues())
					require.Equal(t, []int64{start.GetId()}, u.GetValues().GetIds())
				}
			})
		}
	}
}

// A settled instruction may be presented through the original object,
// a reloaded row, or another wrapper for that row after an eviction.
func TestLoopInputIdentityAfterSpill(t *testing.T) {
	for _, tc := range []string{"held", "reload", "two reloads", "other"} {
		t.Run(tc, func(t *testing.T) {
			p := newSplitWriteProgram(t)
			first := p.NewFunction("before").GetOrCreateBuilder()
			original := first.EmitUndefined("record")
			other := first.EmitUndefined("record")
			first.Finish()
			p.Cache.FlushCompileUnit("before")
			p.Cache.FlushInstructionSaver()
			var header, latch Value = original, original
			if tc != "held" {
				latch = committedOperand(t, p, original.GetId())
			}
			if tc == "two reloads" {
				header = committedOperand(t, p, original.GetId())
			}
			if tc == "other" {
				latch = committedOperand(t, p, other.GetId())
			}
			b := p.NewFunction("after").GetOrCreateBuilder()
			phi := NewPhi(b.CurrentBlock, "cursor")
			b.CurrentBlock.Phis = append(b.CurrentBlock.Phis, phi.GetId())
			result := SpinHandle("cursor", phi, header, latch)["cursor"]
			require.NotNil(t, result)
			if tc == "other" {
				require.Equal(t, phi.GetId(), result.GetId())
				require.Equal(t, []int64{header.GetId(), latch.GetId()}, phi.Edge)
			} else {
				require.Equal(t, header.GetId(), result.GetId())
				require.Nil(t, p.Cache.GetInstruction(phi.GetId()))
			}
			b.EmitReturn(Values{result})
			b.Finish()
			require.NoError(t, p.Cache.SaveToDatabase())
			require.Equal(t, result.GetId(), committedOperand(t, p, result.GetId()).GetId())
		})
	}
}

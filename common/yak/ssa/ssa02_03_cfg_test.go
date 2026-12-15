package ssa

import (
	"fmt"
	"slices"
	"testing"
)

func collectSSAConstInts(v Value) []int64 {
	seen := map[int64]bool{}
	visited := map[int64]bool{}
	var walk func(Value)
	walk = func(cur Value) {
		if cur == nil {
			return
		}
		if id := cur.GetId(); id > 0 {
			if visited[id] {
				return
			}
			visited[id] = true
		}
		if phi, ok := ToPhi(cur); ok {
			for _, eid := range phi.Edge {
				if ev, ok := phi.GetValueById(eid); ok {
					walk(ev)
				}
			}
			return
		}
		if c, ok := ToConstInst(cur); ok {
			if n, ok := c.Int64(); ok {
				seen[n] = true
			}
		}
	}
	walk(v)
	out := make([]int64, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func TestSSA02IfBuilderReturnAndConditionPaths(t *testing.T) {
	t.Run("S2-A_second_condition_write_in_IfBuilder", func(t *testing.T) {
		_, b := newTestBuilder(t)
		p := b.EmitUndefined("p")
		q := b.EmitUndefined("q")
		b.AssignVariable(b.CreateVariable("x"), b.EmitConstInst(int64(0)))

		b.CreateIfBuilder().
			AppendItem(func() Value { return p }, func() {}).
			AppendItem(func() Value {
				b.AssignVariable(b.CreateVariable("x"), b.EmitConstInst(int64(2)))
				return q
			}, func() {}).
			Build()

		got := collectSSAConstInts(b.ReadValue("x"))
		if !slices.Equal(got, []int64{0, 2}) {
			t.Fatalf("S2-A IfBuilder got %v want [0 2]", got)
		}
	})

	t.Run("S2-D_true_arm_return_excluded_from_normal_exit", func(t *testing.T) {
		_, b := newTestBuilder(t)
		flag := b.EmitUndefined("flag")
		b.AssignVariable(b.CreateVariable("x"), b.EmitConstInst(int64(0)))

		b.CreateIfBuilder().
			AppendItem(func() Value { return flag }, func() {
				v7 := b.EmitConstInst(int64(7))
				b.AssignVariable(b.CreateVariable("x"), v7)
				b.EmitReturn([]Value{b.ReadValue("x")})
			}).
			SetElse(func() {
				b.AssignVariable(b.CreateVariable("x"), b.EmitConstInst(int64(2)))
			}).
			Build()

		got := collectSSAConstInts(b.ReadValue("x"))
		if !slices.Equal(got, []int64{2}) {
			t.Fatalf("S2-D returned true arm leaked into normal exit: got %v want [2]", got)
		}
	})

	t.Run("S2-D_both_arms_return_has_no_normal_exit", func(t *testing.T) {
		_, b := newTestBuilder(t)
		flag := b.EmitUndefined("flag")
		b.CreateIfBuilder().
			AppendItem(func() Value { return flag }, func() {
				b.EmitReturn([]Value{b.EmitConstInst(int64(7))})
			}).
			SetElse(func() {
				b.EmitReturn([]Value{b.EmitConstInst(int64(2))})
			}).
			Build()
		if !b.CurrentBlock.finish {
			t.Fatalf("both arms returned, expected current block finished")
		}
	})

	t.Run("S2-E_nested_condition_CFG_without_pruning", func(t *testing.T) {
		for _, prune := range []bool{false, true} {
			t.Run(fmt.Sprintf("prune=%t", prune), func(t *testing.T) {
				_, b := newTestBuilder(t)
				p := b.EmitUndefined("p")
				q := b.EmitUndefined("q")
				b.AssignVariable(b.CreateVariable("x"), b.EmitConstInst(int64(0)))

				ib := b.CreateIfBuilder()
				ib.PruneConstantBranches = prune
				ib.AppendItem(func() Value {
					inner := b.CreateIfBuilder()
					inner.PruneConstantBranches = prune
					inner.AppendItem(func() Value { return p }, func() {
						b.AssignVariable(b.CreateVariable("x"), b.EmitConstInst(int64(5)))
					}).Build()
					return q
				}, func() {}).Build()

				got := collectSSAConstInts(b.ReadValue("x"))
				if !slices.Equal(got, []int64{0, 5}) {
					t.Fatalf("prune=%t: nested condition CFG got %v want [0 5]", prune, got)
				}
			})
		}
	})

	for _, chainLen := range []int{8, 32, 128} {
		t.Run(fmt.Sprintf("chain_len_%d", chainLen), func(t *testing.T) {
			_, b := newTestBuilder(t)
			b.AssignVariable(b.CreateVariable("x"), b.EmitConstInst(int64(0)))
			ib := b.CreateIfBuilder()
			for idx := 0; idx < chainLen; idx++ {
				cond := b.EmitUndefined(fmt.Sprintf("c%d", idx))
				val := int64(idx + 1)
				if idx == chainLen-1 {
					ib.AppendItem(func() Value {
						b.AssignVariable(b.CreateVariable("x"), b.EmitConstInst(val))
						return cond
					}, func() {})
				} else {
					ib.AppendItem(func() Value { return cond }, func() {})
				}
			}
			ib.Build()
			got := collectSSAConstInts(b.ReadValue("x"))
			if !slices.Equal(got, []int64{0, int64(chainLen)}) {
				t.Fatalf("chain=%d got %v want [0 %d]", chainLen, got, chainLen)
			}
		})
	}
}

func TestSSA03LoopBuilderBreakContinueAndMultiSlotSpin(t *testing.T) {
	t.Run("S3-A_pretest_break_only_skips_third", func(t *testing.T) {
		_, b := newTestBuilder(t)
		p := b.EmitUndefined("p")
		b.AssignVariable(b.CreateVariable("x"), b.EmitConstInst(int64(0)))
		thirdCalls := 0
		lb := b.CreateLoopBuilder()
		lb.SetCondition(func() Value {
			_ = b.ReadValue("x")
			return p
		})
		lb.SetBody(func() {
			b.AssignVariable(b.CreateVariable("x"), b.EmitConstInst(int64(7)))
			b.Break()
		})
		lb.SetThird(func() []Value {
			thirdCalls++
			return nil
		})
		lb.Finish()
		if thirdCalls != 0 {
			t.Fatalf("thirdExpr ran %d times on break-only pre-test loop", thirdCalls)
		}
		got := collectSSAConstInts(b.ReadValue("x"))
		if !slices.Equal(got, []int64{0, 7}) {
			t.Fatalf("break-only pre-test loop exit got %v want [0 7]", got)
		}
	})

	t.Run("S3-B_continue_4_break_7_latch_sees_only_4", func(t *testing.T) {
		_, b := newTestBuilder(t)
		p := b.EmitUndefined("p")
		q := b.EmitUndefined("q")
		b.AssignVariable(b.CreateVariable("x"), b.EmitConstInst(int64(0)))

		var latchValues []int64
		lb := b.CreateLoopBuilder()
		lb.SetCondition(func() Value {
			_ = b.ReadValue("x")
			return p
		})
		lb.SetBody(func() {
			b.CreateIfBuilder().
				AppendItem(func() Value { return q }, func() {
					b.AssignVariable(b.CreateVariable("x"), b.EmitConstInst(int64(4)))
					b.Continue()
				}).
				SetElse(func() {
					b.AssignVariable(b.CreateVariable("x"), b.EmitConstInst(int64(7)))
					b.Break()
				}).
				Build()
		})
		lb.SetThird(func() []Value {
			latchValues = collectSSAConstInts(b.ReadValue("x"))
			return nil
		})
		lb.Finish()
		if !slices.Equal(latchValues, []int64{4}) {
			t.Fatalf("latch saw %v, want ONLY [4]", latchValues)
		}
	})

	t.Run("S3-D_spin_multi_slot_placeholder_trajectory", func(t *testing.T) {
		p, b := newTestBuilder(t)
		initVal := b.EmitConstInst(int64(1))
		nine := b.EmitConstInst(int64(9))
		placeholder := NewPhi(b.CurrentBlock, "x")
		b.CurrentBlock.Phis = append(b.CurrentBlock.Phis, placeholder.GetId())
		latchPhi := b.EmitPhi("x", []Value{placeholder, nine, placeholder})
		res := SpinHandle("x", placeholder, initVal, latchPhi)
		if res["x"] != latchPhi {
			t.Fatalf("expected latchPhi returned, got %v", res["x"])
		}
		if !latchPhi.IsLoopCarriedEdge(0) || latchPhi.IsLoopCarriedEdge(1) || !latchPhi.IsLoopCarriedEdge(2) {
			t.Fatalf("LoopCarriedEdges wrong: %v", latchPhi.LoopCarriedEdges)
		}
		if !slices.Equal(latchPhi.Edge, []int64{initVal.GetId(), nine.GetId(), initVal.GetId()}) {
			t.Fatalf("latchPhi.Edge got %v want [%d %d %d]", latchPhi.Edge, initVal.GetId(), nine.GetId(), initVal.GetId())
		}
		if p.Cache.GetInstruction(placeholder.GetId()) != nil {
			t.Fatalf("placeholder %d was not retired", placeholder.GetId())
		}
		// Simulate slot trajectory [1, 0, 2] starting from initial 1 -> [1, 9, 9, 9].
		cur := int64(1)
		traj := []int64{cur}
		for _, slot := range []int{1, 0, 2} {
			if latchPhi.IsLoopCarriedEdge(slot) {
				// Keep previous iteration value cur.
			} else {
				v, _ := latchPhi.GetValueById(latchPhi.Edge[slot])
				c, _ := ToConstInst(v)
				cur, _ = c.Int64()
			}
			traj = append(traj, cur)
		}
		if !slices.Equal(traj, []int64{1, 9, 9, 9}) {
			t.Fatalf("trajectory got %v want [1 9 9 9]", traj)
		}
	})
}

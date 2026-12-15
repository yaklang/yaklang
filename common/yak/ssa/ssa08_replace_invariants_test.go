package ssa

import (
	"fmt"
	"slices"
	"testing"
)

func TestSSA08ReplaceAllAndReverseUsers(t *testing.T) {
	t.Run("repeated_operand_slots_direct", func(t *testing.T) {
		v, to := NewConst(11), NewConst(22)
		v.SetId(101)
		to.SetId(102)
		a, b := v.GetId(), to.GetId()

		p := &Phi{Edge: []int64{a, 123, a}}
		p.ReplaceValue(v, to)
		if !slices.Equal(p.Edge, []int64{b, 123, b}) {
			t.Fatalf("phi got %v want [%d 123 %d]", p.Edge, b, b)
		}

		bin := &BinOp{X: a, Y: a}
		bin.ReplaceValue(v, to)
		if bin.X != b || bin.Y != b {
			t.Fatalf("binop got (%d,%d) want (%d,%d)", bin.X, bin.Y, b, b)
		}

		ret := &Return{Results: []int64{a, a}}
		ret.ReplaceValue(v, to)
		if !slices.Equal(ret.Results, []int64{b, b}) {
			t.Fatalf("return got %v want [%d %d]", ret.Results, b, b)
		}

		mk := &Make{Len: a, Cap: a, low: a, high: a, step: a, parentI: a}
		mk.ReplaceValue(v, to)
		if !slices.Equal([]int64{mk.Len, mk.Cap, mk.low, mk.high, mk.step, mk.parentI}, []int64{b, b, b, b, b, b}) {
			t.Fatalf("make got %+v", mk)
		}

		sw := &Switch{Cond: 123, Label: []SwitchLabel{{Value: a, Dest: 77}, {Value: a, Dest: 88}}}
		sw.ReplaceValue(v, to)
		if sw.Cond != 123 || sw.Label[0].Value != b || sw.Label[0].Dest != 77 || sw.Label[1].Value != b || sw.Label[1].Dest != 88 {
			t.Fatalf("switch got %+v", sw)
		}

		call := &Call{Method: 99, Args: []int64{a, 50, a}, ArgMember: []int64{a, a}, Binding: map[string]int64{"k1": a, "k2": a}}
		call.ReplaceValue(v, to)
		if !slices.Equal(call.Args, []int64{b, 50, b}) || !slices.Equal(call.ArgMember, []int64{b, b}) ||
			call.Binding["k1"] != b || call.Binding["k2"] != b || call.Method != 99 {
			t.Fatalf("call got %+v", call)
		}
	})

	t.Run("self_replace_is_noop", func(t *testing.T) {
		_, b := newTestBuilder(t)
		src := b.EmitUndefined("x")
		sum, ok := b.EmitBinOp(OpAdd, src, src).(*BinOp)
		if !ok {
			t.Fatal("expected BinOp")
		}
		ReplaceAllValue(src, src)
		if sum.X != src.GetId() || sum.Y != src.GetId() {
			t.Fatalf("self replace corrupted operands: %d,%d", sum.X, sum.Y)
		}
		if len(src.GetUsers()) != 1 || src.GetUsers()[0].GetId() != sum.GetId() {
			t.Fatalf("self replace corrupted users: %v", src.GetUsers())
		}
	})

	for _, count := range []int{1, 2, 31, 32, 33, 256} {
		t.Run(fmt.Sprintf("users_%d_partial_skip_and_chain", count), func(t *testing.T) {
			_, b := newTestBuilder(t)
			v0 := b.EmitUndefined("v0")
			v1 := b.EmitUndefined("v1")
			v2 := b.EmitUndefined("v2")

			ops := make([]*BinOp, count)
			for i := 0; i < count; i++ {
				op, ok := b.EmitBinOp(OpAdd, v0, v0).(*BinOp)
				if !ok {
					t.Fatal("expected BinOp")
				}
				ops[i] = op
			}

			// First pass: replace even-indexed users v0 -> v1, skip odd-indexed users.
			skipSet := make(map[int64]bool, count/2)
			for i, op := range ops {
				if i%2 == 1 {
					skipSet[op.GetId()] = true
				}
			}
			ReplaceValue(v0, v1, func(inst Instruction) bool {
				return skipSet[inst.GetId()]
			})

			// Verify forward fields and reverse user sets match 1:1.
			verifyDefUse := func(label string) {
				t.Helper()
				wantUsers := map[int64]map[int64]bool{
					v0.GetId(): {},
					v1.GetId(): {},
					v2.GetId(): {},
				}
				for _, op := range ops {
					if op.X != op.Y {
						t.Fatalf("%s: binop %d partial slot mismatch x=%d y=%d", label, op.GetId(), op.X, op.Y)
					}
					wantUsers[op.X][op.GetId()] = true
				}
				for _, val := range []Value{v0, v1, v2} {
					got := make(map[int64]bool)
					for _, u := range val.GetUsers() {
						got[u.GetId()] = true
					}
					want := wantUsers[val.GetId()]
					if len(got) != len(want) {
						t.Fatalf("%s: value %s user count got=%d want=%d", label, val.GetName(), len(got), len(want))
					}
					for id := range want {
						if !got[id] {
							t.Fatalf("%s: value %s missing user %d", label, val.GetName(), id)
						}
					}
				}
			}

			verifyDefUse("after_partial_v0_to_v1")

			// Second pass: replace all v1 -> v2, then remaining v0 -> v2.
			ReplaceAllValue(v1, v2)
			verifyDefUse("after_v1_to_v2")
			ReplaceAllValue(v0, v2)
			verifyDefUse("after_v0_to_v2")
			if v0.HasUsers() || v1.HasUsers() || len(v2.GetUsers()) != count {
				t.Fatalf("final user counts v0=%d v1=%d v2=%d want 0/0/%d",
					len(v0.GetUsers()), len(v1.GetUsers()), len(v2.GetUsers()), count)
			}
		})
	}
}

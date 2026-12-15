package ssa

import (
	"fmt"
	"slices"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssa/ssautil"
)

func TestPERF06_BatchRemoveUsersInvariants(t *testing.T) {
	counts := []int{1, 31, 32, 33, 128, 512, 2048}
	skipModes := []struct {
		name string
		fn   func(idx int) bool
	}{
		{"skip_0pct", func(int) bool { return false }},
		{"skip_50pct", func(idx int) bool { return idx%2 == 1 }},
		{"skip_100pct", func(int) bool { return true }},
	}

	for _, count := range counts {
		for _, sm := range skipModes {
			t.Run(fmt.Sprintf("U%d_%s", count, sm.name), func(t *testing.T) {
				_, b := newTestBuilder(t)
				v0 := b.EmitUndefined("v0")
				v1 := b.EmitUndefined("v1")
				ops := make([]*BinOp, count)
				for i := 0; i < count; i++ {
					ops[i] = b.EmitBinOp(OpAdd, v0, v0).(*BinOp)
				}
				// Capture published snapshot before replacement; must remain immutable!
				oldSnap := v0.getAnValue().snapshotUserIDs()
				oldCopy := append([]int64(nil), oldSnap...)

				skipSet := make(map[int64]bool)
				for i, op := range ops {
					if sm.fn(i) {
						skipSet[op.GetId()] = true
					}
				}
				ReplaceValue(v0, v1, func(inst Instruction) bool {
					return skipSet[inst.GetId()]
				})

				if !slices.Equal(oldSnap, oldCopy) {
					t.Fatalf("published user snapshot mutated in place")
				}

				wantV0 := 0
				wantV1 := 0
				for i, op := range ops {
					if sm.fn(i) {
						wantV0++
						if op.X != v0.GetId() || op.Y != v0.GetId() {
							t.Fatalf("skipped op %d mutated", i)
						}
					} else {
						wantV1++
						if op.X != v1.GetId() || op.Y != v1.GetId() {
							t.Fatalf("replaced op %d not fully updated: X=%d Y=%d", i, op.X, op.Y)
						}
					}
				}
				if got := UserCount(v0); got != wantV0 {
					t.Fatalf("v0 user count got=%d want=%d", got, wantV0)
				}
				if got := UserCount(v1); got != wantV1 {
					t.Fatalf("v1 user count got=%d want=%d", got, wantV1)
				}
			})
		}
	}
}

func BenchmarkPERF06_ReplaceValueUsers(b *testing.B) {
	for _, count := range []int{128, 1024, 4096} {
		for _, batch := range []bool{false, true} {
			mode := "legacy_loop"
			if batch {
				mode = "batch_remove"
			}
			b.Run(fmt.Sprintf("%s_U%d", mode, count), func(b *testing.B) {
				prev := BatchRemoveUsersEnabled
				BatchRemoveUsersEnabled = batch
				defer func() { BatchRemoveUsersEnabled = prev }()

				b.ReportAllocs()
				for n := 0; n < b.N; n++ {
					b.StopTimer()
					_, fb := newTestBuilder(&testing.T{})
					v0 := fb.EmitUndefined("v0")
					v1 := fb.EmitUndefined("v1")
					for i := 0; i < count; i++ {
						fb.EmitBinOp(OpAdd, v0, v0)
					}
					b.StartTimer()
					ReplaceAllValue(v0, v1)
				}
			})
		}
	}
}

func BenchmarkPERF06_DeepScopeMerge(b *testing.B) {
	for _, depth := range []int{8, 32, 128} {
		for _, branches := range []int{2, 8, 32} {
			b.Run(fmt.Sprintf("D%d_E%d", depth, branches), func(b *testing.B) {
				b.ReportAllocs()
				for n := 0; n < b.N; n++ {
					_, fb := newTestBuilder(&testing.T{})
					base := fb.CurrentBlock.ScopeTable
					v := base.CreateVariable("target", true)
					v.Assign(fb.EmitConstInst(0))
					cur := base
					for d := 0; d < depth; d++ {
						cur = cur.CreateSubScope()
					}
					subs := make([]ssautil.ScopedVersionedTableIF[Value], branches)
					for e := 0; e < branches; e++ {
						sub := cur.CreateSubScope()
						if e == 0 {
							sv := sub.CreateVariable("target", false)
							sv.Assign(fb.EmitConstInst(e + 1))
						}
						subs[e] = sub
					}
					cur.Merge(false, false, func(name string, vals []Value) Value {
						return vals[0]
					}, subs...)
				}
			})
		}
	}
}

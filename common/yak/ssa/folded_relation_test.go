package ssa

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// Check what was actually committed, independently of retained builders,
// lazy wrappers, and the in-process cache.
func committedOperand(t *testing.T, p *Program, id int64) Value {
	t.Helper()
	row := ssadb.GetIrCodeItemById(ssadb.GetDB(), p.Name, id)
	require.NotNil(t, row, "instruction %d", id)
	lazy, err := NewLazyInstructionFromIrCode(row, p, true)
	require.NoError(t, err)
	v, ok := ToValue(lazy)
	require.True(t, ok)
	return v
}

func TestLateUseOfSpilledInstruction(t *testing.T) {
	for _, width := range []int{1, 3, 40} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			p := newSplitWriteProgram(t)
			b := p.NewFunction("define").GetOrCreateBuilder()
			held := b.EmitBinOp(OpAdd, b.EmitUndefined("left"), b.EmitUndefined("right"))
			unmodified := b.EmitUndefined("noise")
			b.Finish()
			c := p.Cache
			c.FlushCompileUnit("define")
			c.FlushInstructionSaver()
			require.True(t, c.instructions.isPersisted(held.GetId()))
			var want []int64
			for i := 0; i < width; i++ {
				next := p.NewFunction(fmt.Sprintf("read%d", i)).GetOrCreateBuilder()
				key := next.EmitConstInst(fmt.Sprint(i))
				value := next.EmitConstInst(i + 2)
				held.AddMember(key, value)
				value.AddObjectKeyPair(held, key)
				loaded, ok := next.GetValueById(held.GetId())
				require.True(t, ok)
				v, ok := GetLatestMemberByKey(loaded, key)
				require.True(t, ok)
				require.Equal(t, value.GetId(), v.GetId())
				call := next.EmitCall(next.NewCall(next.EmitUndefined("consume"), Values{loaded, loaded}))
				want = append(want, call.GetId())
				next.Finish()
				if i == 1 {
					c.FlushCompileUnit("read")
					c.FlushInstructionSaver()
				}
			}
			require.NoError(t, c.SaveToDatabase())
			require.Equal(t, want, committedOperand(t, p, held.GetId()).getAnValue().snapshotUserIDs())
			require.Len(t, committedOperand(t, p, held.GetId()).getAnValue().snapshotMemberPairs(), width)
			require.Empty(t, committedOperand(t, p, unmodified.GetId()).getAnValue().snapshotUserIDs())
		})
	}
}

func TestFoldedProjectionRelations(t *testing.T) {
	for _, depth := range []int{1, 2, 4} {
		for _, reload := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/%t", depth, reload), func(t *testing.T) {
				p := newSplitWriteProgram(t)
				b := p.NewFunction("route").GetOrCreateBuilder()
				obj := b.NewParam("records")
				key := b.EmitUndefined("cursor")
				other := b.EmitConstInst("tag")
				item := b.EmitUndefined("item")
				masked := b.EmitUndefined("captured")
				var chain []*Phi
				for i := 0; i < depth; i++ {
					phi := NewPhi(b.CurrentBlock, "idx")
					b.CurrentBlock.Phis = append(b.CurrentBlock.Phis, phi.GetId())
					chain = append(chain, phi)
				}
				last := chain[len(chain)-1]
				a := b.NewParameterMember("slot", obj, last)
				a2 := b.NewMoreParameterMember("next", a, last)
				masked.AddMask(last)
				masked.AddMask(other)
				setMemberCallRelationship(obj, last, item)
				setMemberCallRelationship(obj, other, item)
				slot := b.CreateVariable("slot")
				slot.SetMemberCall(obj, last)
				for i := len(chain) - 1; i >= 0; i-- {
					var to Value = key
					if i != 0 {
						to = chain[i-1]
					}
					SpinHandle("idx", chain[i], to, chain[i])
				}
				owner, k := slot.GetMemberCall()
				require.Equal(t, obj.GetId(), owner.GetId())
				require.Equal(t, key.GetId(), k.GetId())
				// The use is first emitted after all of the defining loops closed.
				late := b.EmitIf()
				late.SetCondition(last)
				require.Equal(t, key.GetId(), late.Cond)
				b.Finish()
				if reload {
					require.NoError(t, p.Cache.SaveToDatabase())
				}
				check := func(v Value) *anValue {
					if reload {
						v = committedOperand(t, p, v.GetId())
					}
					return v.getAnValue()
				}
				require.Equal(t, []int64{key.GetId(), other.GetId()}, check(masked).getMaskMap().Values())
				require.Contains(t, check(obj).snapshotMemberPairs(), memberPairRecord{key: key.GetId(), member: item.GetId()})
				require.Contains(t, check(item).snapshotOwnerPairs(), ownerPairRecord{object: obj.GetId(), key: key.GetId()})
				require.Contains(t, check(item).snapshotOwnerPairs(), ownerPairRecord{object: obj.GetId(), key: other.GetId()})
				for _, pm := range []*ParameterMember{a, a2} {
					if reload {
						var ok bool
						pm, ok = ToParameterMember(committedOperand(t, p, pm.GetId()))
						require.True(t, ok)
					}
					require.Equal(t, key.GetId(), pm.MemberCallKey)
				}
			})
		}
	}
}

func TestClosureBodyStaysMutableUntilCaptureSettles(t *testing.T) {
	for _, depth := range []int{1, 2, 4} {
		t.Run(fmt.Sprint(depth), func(t *testing.T) {
			p := newSplitWriteProgram(t)
			outer := p.NewFunction("host").GetOrCreateBuilder()
			origin := outer.EmitUndefined("origin")
			phi := NewPhi(outer.CurrentBlock, "x")
			outer.CurrentBlock.Phis = append(outer.CurrentBlock.Phis, phi.GetId())
			chain := []*FunctionBuilder{outer}
			var calls []*Call
			for i := 0; i < depth; i++ {
				parent := chain[i]
				child := parent.PushFunction(parent.NewFunc(fmt.Sprintf("capture%d", i)))
				child.SupportClosure = true
				cap := child.BuildFreeValue("x")
				cap.SetDefault(phi)
				call := child.EmitCall(child.NewCall(child.EmitUndefined("consumer"), Values{phi, cap}))
				calls = append(calls, call)
				chain = append(chain, child)
			}
			for i := depth; i > 0; i-- {
				chain[i].Finish()
			}
			other := p.NewFunction("unrelated").GetOrCreateBuilder()
			plain := other.EmitUndefined("local")
			other.Finish()
			require.False(t, shouldDelayInstructionEviction(plain))
			for _, call := range calls {
				require.True(t, shouldDelayInstructionEviction(call))
			}
			SpinHandle("x", phi, origin, phi)
			outer.Finish()
			for _, call := range calls {
				require.False(t, shouldDelayInstructionEviction(call))
			}
			require.NoError(t, p.Cache.SaveToDatabase())
			for _, call := range calls {
				actual, ok := ToCall(committedOperand(t, p, call.GetId()))
				require.True(t, ok)
				require.Equal(t, origin.GetId(), actual.Args[0])
				captured, ok := ToParameter(committedOperand(t, p, actual.Args[1]))
				require.True(t, ok)
				require.Equal(t, origin.GetId(), captured.defaultValue)
			}
		})
	}
}

func TestClosureSideEffectReverseUses(t *testing.T) {
	for _, index := range []int{0, 1, 2} {
		t.Run(fmt.Sprint(index), func(t *testing.T) {
			p := newSplitWriteProgram(t)
			b := p.NewFunction("outer").GetOrCreateBuilder()
			origin := b.EmitUndefined("original")
			b.AssignVariable(b.CreateVariable("state"), origin)
			other := b.EmitUndefined("other")
			cap := NewParam("state", true, b)
			slots := Values{other, other, other}
			slots[index] = cap
			before := b.EmitPhi("bound", slots)
			c := b.NewCall(b.EmitUndefined("next"), nil)
			c.Binding = map[string]int64{"state": origin.GetId()}
			b.EmitCall(c)
			effect := b.EmitSideEffect("state", c, before)
			b.SwitchFreevalueInSideEffect("state", effect)
			b.Finish()
			require.NoError(t, p.Cache.SaveToDatabase())
			se, ok := ToSideEffect(committedOperand(t, p, effect.GetId()))
			require.True(t, ok)
			after, ok := ToPhi(committedOperand(t, p, se.Value))
			require.True(t, ok)
			require.NotEqual(t, before.GetId(), after.GetId())
			require.Contains(t, after.snapshotUserIDs(), se.GetId())
			require.NotContains(t, committedOperand(t, p, before.GetId()).getAnValue().snapshotUserIDs(), se.GetId())
			require.NotContains(t, committedOperand(t, p, before.GetId()).getAnValue().snapshotLinks().occultation, se.GetId())
			require.Contains(t, after.snapshotLinks().occultation, se.GetId())
			require.NotContains(t, committedOperand(t, p, cap.GetId()).getAnValue().snapshotLinks().occultation, after.GetId())
			require.NotContains(t, committedOperand(t, p, cap.GetId()).getAnValue().snapshotUserIDs(), after.GetId())
			arg, ok := ToParameter(committedOperand(t, p, after.Edge[index]))
			require.True(t, ok)
			require.Equal(t, origin.GetId(), arg.defaultValue)
			require.Contains(t, arg.snapshotUserIDs(), after.GetId())
			require.Contains(t, committedOperand(t, p, origin.GetId()).getAnValue().snapshotUserIDs(), arg.GetId())
		})
	}
}

// A long-lived builder may still hold the original register while another
// unit has reloaded the same row. Neither handle may overwrite the other's
// relations or reintroduce a use removed via the other handle.
func TestLateUseOfSpilledInstructionAliases(t *testing.T) {
	for _, split := range []bool{false, true} {
		for _, first := range []string{"builder", "reload", "reload-again"} {
			t.Run(fmt.Sprintf("split=%v/%s", split, first), func(t *testing.T) {
				name := uuid.NewString()
				t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), name) })
				cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName(name))
				require.NoError(t, err)
				cfg.SetCompileProjectBytes(fastPathProjectByteThreshold / 2)
				cfg.SetCompileUnitSplit(split)
				p := NewProgram(cfg, ProgramCacheDBWrite, Application, filesys.NewVirtualFs(), "", 1)
				b := p.NewFunction("define").GetOrCreateBuilder()
				held := b.EmitBinOp(OpAdd, b.EmitUndefined("a"), b.EmitUndefined("b"))
				b.Finish()
				c := p.Cache
				if split {
					c.FlushCompileUnit("define")
					c.FlushInstructionSaver()
				} else {
					require.NoError(t, c.instructions.residentCache.Flush(false))
				}
				id := held.GetId()
				views := Values{held, committedOperand(t, p, id), committedOperand(t, p, id)}
				if first == "reload" {
					views[0], views[1] = views[1], views[0]
				}
				if first == "reload-again" {
					views[0], views[2] = views[2], views[0]
				}
				next := p.NewFunction("use").GetOrCreateBuilder()
				var uses []*Call
				for i, v := range views {
					key := next.EmitConstInst(fmt.Sprint(i))
					value := next.EmitConstInst(i + 1)
					v.AddMember(key, value)
					value.AddObjectKeyPair(v, key)
					u := next.EmitCall(next.NewCall(next.EmitUndefined("record"), nil))
					u.Args = []int64{id}
					v.AddUser(u)
					uses = append(uses, u)
				}
				uses[1].Args = nil
				views[2].RemoveUser(uses[1])
				want := []int64{uses[0].GetId(), uses[2].GetId()}
				next.Finish()
				require.NoError(t, c.SaveToDatabase())
				row := committedOperand(t, p, id).getAnValue()
				require.Equal(t, want, row.snapshotUserIDs())
				require.Len(t, row.snapshotMemberPairs(), len(views))
			})
		}
	}
}

// Folding after a checkpoint must agree with folding the register that
// remained in scope, irrespective of which handle saw the capture.
func TestFoldedConditionAcrossSpills(t *testing.T) {
	for _, when := range []string{"before", "after", "reloaded"} {
		for _, literal := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%v", when, literal), func(t *testing.T) {
				p := newSplitWriteProgram(t)
				b := p.NewFunction("owner").GetOrCreateBuilder()
				x := b.EmitConstInst(literal)
				other := b.EmitConstInst(!literal)
				b.Finish()
				if when == "before" {
					markCapturedByClosure(x)
				}
				p.Cache.FlushCompileUnit("owner")
				p.Cache.FlushInstructionSaver()
				alias := committedOperand(t, p, x.GetId())
				if when == "after" {
					markCapturedByClosure(x)
				}
				if when == "reloaded" {
					markCapturedByClosure(alias)
				}
				for _, view := range (Values{x, alias, committedOperand(t, p, x.GetId())}) {
					_, known := ConstantBoolean(view)
					require.False(t, known)
				}
				value, known := ConstantBoolean(committedOperand(t, p, other.GetId()))
				require.True(t, known)
				require.Equal(t, !literal, value)
				require.NoError(t, p.Cache.SaveToDatabase())
			})
		}
	}
}

// A loop can close over the very lookup indexed by its induction variable.
// Formatting an operand must preserve the key edge without expanding a cycle.
func TestParameterMemberCyclicKey(t *testing.T) {
	for _, size := range []int{1, 2, 5} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			p := newSplitWriteProgram(t)
			b := p.NewFunction("walk").GetOrCreateBuilder()
			root := b.NewParam("table")
			field := b.EmitConstInst("edges")
			base := b.NewParameterMember("table.edges", root, field)
			var keys []*Phi
			var items []*ParameterMember
			for i := 0; i < size; i++ {
				k := NewPhi(b.CurrentBlock, fmt.Sprintf("key%d", i))
				b.CurrentBlock.Phis = append(b.CurrentBlock.Phis, k.GetId())
				keys = append(keys, k)
				items = append(items, b.NewMoreParameterMember(fmt.Sprintf("step%d", i), base, k))
			}
			for i, k := range keys {
				SpinHandle(k.GetName(), k, items[(i+1)%size], k)
			}
			b.Finish()
			for _, persisted := range []bool{false, true} {
				if persisted {
					require.NoError(t, p.Cache.SaveToDatabase())
				}
				read := func(v *ParameterMember) *ParameterMember {
					if !persisted {
						return v
					}
					pm, ok := ToParameterMember(committedOperand(t, p, v.GetId()))
					require.True(t, ok)
					return pm
				}
				require.Equal(t, "parameter[0]."+field.String(), read(base).String())
				for i, item := range items {
					ref := items[(i+1)%size].GetId()
					v := read(item)
					require.Equal(t, ref, v.MemberCallKey)
					require.Equal(t, fmt.Sprintf("parameterMember[%d].t%d", v.MemberCallObjectIndex, ref), v.String())
				}
			}
		})
	}
}

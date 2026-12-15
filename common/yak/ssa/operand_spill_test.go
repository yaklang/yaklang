package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func withBindingStorage(t *testing.T, prepare func(*testing.T, *FunctionBuilder) func(*testing.T, *Program)) {
	t.Helper()
	for _, mode := range []string{"memory", "spill"} {
		t.Run(mode, func(t *testing.T) {
			var p *Program
			var b *FunctionBuilder
			if mode == "spill" {
				p = newSplitWriteProgram(t)
				b = p.NewFunction("test").GetOrCreateBuilder()
			} else {
				p, b = newTestBuilder(t)
			}
			inspect := prepare(t, b)
			if mode == "spill" {
				b.Finish()
				p.Cache.FlushCompileUnit("test")
				p.Cache.FlushInstructionSaver()
				p.ReleasePersistedOrdinaryValues()
			}
			inspect(t, p)
		})
	}
}

func assertBindingUse(t *testing.T, p *Program, id, user int64, want bool) {
	t.Helper()
	inst, ok := p.GetInstructionById(id)
	require.True(t, ok, "operand %d", id)
	v, ok := ToValue(inst)
	require.True(t, ok)
	count := 0
	for _, u := range v.GetUsers() {
		if u.GetId() == user {
			count++
		}
	}
	if want {
		require.Equal(t, 1, count, "user %d of %d", user, id)
	} else {
		require.Zero(t, count)
	}
}

func TestDefinedSlotKeepsEarlierRead(t *testing.T) {
	for _, use := range []string{"call", "left", "right", "shared", "nested", "unused"} {
		t.Run(use, func(t *testing.T) {
			withBindingStorage(t, func(t *testing.T, b *FunctionBuilder) func(*testing.T, *Program) {
				base := emitObject(b, "row")
				key := b.EmitConstInst("n")
				variable := NewVariable(1, "row.n", true, nil).(*Variable)
				variable.SetMemberCall(base, key)
				old := b.EmitUndefined("row.n")
				require.NoError(t, variable.Assign(old))
				other := b.EmitConstInst(7)
				var user Value
				switch use {
				case "call":
					user = b.EmitCall(b.NewCall(b.EmitUndefined("read"), Values{old}))
				case "left":
					user = b.EmitBinOp(OpSub, old, other)
				case "right":
					user = b.EmitBinOp(OpSub, other, old)
				case "shared":
					setMemberCallRelationship(emitObject(b, "alias"), key, old)
				case "nested":
					setMemberCallRelationship(old, b.EmitConstInst("child"), other)
				}
				next := b.EmitConstInst(2)
				require.NoError(t, variable.Assign(next))
				got, ok := GetLatestMemberByKey(base, key)
				require.True(t, ok)
				require.Equal(t, next.GetId(), got.GetId())
				return func(t *testing.T, p *Program) {
					prior, ok := p.GetInstructionById(old.GetId())
					if use == "unused" {
						require.False(t, ok)
						return
					}
					require.True(t, ok)
					require.Equal(t, SSAOpcodeUndefined, prior.GetOpcode())
					if user != nil {
						assertBindingUse(t, p, old.GetId(), user.GetId(), true)
						assertBindingUse(t, p, next.GetId(), user.GetId(), false)
						raw, ok := p.GetInstructionById(user.GetId())
						require.True(t, ok)
						u, ok := ToUser(raw)
						require.True(t, ok)
						require.Contains(t, u.GetValues().GetIds(), old.GetId())
					}
				}
			})
		})
	}
}

func TestBindInputTracksSharedOperands(t *testing.T) {
	for _, other := range []string{"none", "argument", "binding", "method"} {
		t.Run(other, func(t *testing.T) {
			withBindingStorage(t, func(t *testing.T, b *FunctionBuilder) func(*testing.T, *Program) {
				old := b.EmitUndefined("original")
				next := b.EmitUndefined("replacement")
				method := b.EmitUndefined("compute")
				var args Values
				if other == "method" {
					method = old
				}
				if other == "argument" {
					args = Values{old}
				}
				c := b.NewCall(method, args)
				c.Binding = nil
				c.BindInput("input", old)
				if other == "binding" {
					c.BindInput("second", old)
				}
				require.Empty(t, old.GetUsers())
				b.EmitCall(c)
				c.BindInput("input", next)
				c.BindInput("input", next)
				return func(t *testing.T, p *Program) {
					raw, ok := p.GetInstructionById(c.GetId())
					require.True(t, ok)
					call, ok := ToCall(raw)
					require.True(t, ok)
					require.Equal(t, next.GetId(), call.Binding["input"])
					assertBindingUse(t, p, next.GetId(), call.GetId(), true)
					assertBindingUse(t, p, old.GetId(), call.GetId(), other != "none")
				}
			})
		})
	}
}

func TestDefaultMemberDoesNotQualifySharedAny(t *testing.T) {
	withBindingStorage(t, func(t *testing.T, b *FunctionBuilder) func(*testing.T, *Program) {
		shared := CreateAnyType()
		before := defaultAnyType.GetFullTypeNames()
		var ids []int64
		names := []string{"first.Item", "second.Row", ""}
		for i, name := range names {
			holder := emitObject(b, "holder")
			typ := NewObjectType()
			if name != "" {
				typ.AddFullTypeName(name)
			}
			holder.SetType(typ)
			fieldType := shared
			if i == 1 {
				fieldType = defaultAnyType
			}
			key := b.EmitConstInst("key")
			member := b.createDefaultMember(checkMemberResult{name: GetKeyString(key), typ: fieldType}, holder, key, false)
			ids = append(ids, member.GetId())
		}
		require.Empty(t, shared.GetFullTypeNames())
		require.Equal(t, before, defaultAnyType.GetFullTypeNames())
		return func(t *testing.T, p *Program) {
			for i, id := range ids {
				inst, ok := p.GetInstructionById(id)
				require.True(t, ok)
				v, ok := ToValue(inst)
				require.True(t, ok)
				if name := names[i]; name != "" {
					require.Equal(t, []string{name}, v.GetType().GetFullTypeNames())
				} else {
					require.Empty(t, v.GetType().GetFullTypeNames())
				}
			}
		}
	})
}

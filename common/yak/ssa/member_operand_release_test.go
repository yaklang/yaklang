package ssa

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestMemberOperandRelease(t *testing.T) {
	for _, name := range []string{"field", "索引", "0"} {
		t.Run(name, func(t *testing.T) {
			p := newSplitWriteProgram(t)
			fn := p.NewFunction("store")
			b := fn.GetOrCreateBuilder()
			object, key := b.EmitEmptyContainer(), b.EmitConstInst(name)
			dynamic, unknown := b.EmitUndefined("column"), b.EmitUndefined("object")
			variable := b.CreateMemberCallVariable(object, key)
			b.AssignVariable(variable, b.EmitUndefined("source"))
			want := ownerPairRecord{object: object.GetId(), key: key.GetId()}
			check := func() {
				require.Equal(t, want, variable.assignmentPair())
				o, k, ok := variable.MemberAssignment()
				require.True(t, ok)
				require.Equal(t, want.object, o.GetId())
				require.Equal(t, want.key, k.GetId())
				require.Equal(t, key.String(), k.String())
			}
			store := p.Cache.instructions
			variable.detachMemberOperands(store)
			require.Nil(t, variable.member.Load().stored)
			check()
			persistFinished(t, fn)
			variable.detachMemberOperands(store)
			require.NotNil(t, variable.member.Load().stored)
			variable.detachMemberOperands(store)
			check()
			for _, pair := range [][2]Value{{object, dynamic}, {unknown, key}, {object, NewConst(name)}} {
				variable.SetMemberCall(pair[0], pair[1])
				variable.detachMemberOperands(store)
				require.Nil(t, variable.member.Load().stored)
			}
			variable.SetMemberCall(nil, nil)
			require.False(t, variable.IsMemberCall())
			require.NoError(t, p.Cache.SaveToDatabase())
		})
	}
}
func TestNestedByteWidthPreservesFieldLayout(t *testing.T) {
	for _, union := range []bool{false, true} {
		inner := NewStructType()
		inner.IsUnion = union
		inner.AddField(NewConst("short"), NewBasicType(NumberTypeKind, "int32"))
		inner.AddField(NewConst("other"), NewPointerType())
		outer := NewStructType()
		outer.AddField(NewConst("left"), inner)
		outer.AddField(NewConst("right"), inner)
		outer.AddField(NewConst("end"), NewBasicType(ByteTypeKind, "byte"))
		width := int64(12)
		if union {
			width = 8
		}
		require.Equal(t, width*2+1, ComputeTypeByteWidth(outer))
		l := ComputeTypeByteLayout(outer)
		require.Len(t, l.Fields, 3)
		require.Equal(t, width, l.Fields[1].Offset)
		require.Equal(t, width*2, l.Fields[2].Offset)
		require.Len(t, ComputeTypeByteLayout(inner).Fields, 2)
		require.Equal(t, l.ByteSize, ComputeTypeByteWidth(outer))
	}
}

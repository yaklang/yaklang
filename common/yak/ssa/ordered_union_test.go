package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOrTypeSharedPaths(t *testing.T) {
	a, b, c := CreateStringType(), CreateNumberType(), CreateBooleanType()
	ab := NewOrType(a, b)
	for _, root := range []Type{
		NewOrType(a, a, b, c), NewOrType(ab, a, c), NewOrType(ab, NewOrType(a, c)), NewOrType(ab, ab, c),
	} {
		u := root.(*OrType)
		parts := u.GetTypes()
		require.Len(t, parts, 3)
		for i, want := range []Type{a, b, c} {
			require.Same(t, want, parts[i])
		}
		text := a.String() + "|" + b.String() + "|" + c.String()
		require.Equal(t, text, u.String())
		require.Equal(t, text, u.PkgPathString())
		require.Equal(t, text, u.RawString())
		require.Equal(t, text, snapshotTypePersistence(u).text)
		parts[0] = c
		require.Same(t, a, u.GetTypes()[0])
	}
}

func TestOrTypeRepeatedBranchAndDistinctRecords(t *testing.T) {
	left, right := NewStructType(), NewStructType()
	left.SetName("Entry")
	right.SetName("Entry")
	leaf := NewOrType(left, right)
	root := leaf
	// Shared parents create exponentially many paths through a small graph.
	for i := 0; i < 12; i++ {
		root = NewOrType(root, root)
	}
	alternatives := root.(*OrType).GetTypes()
	require.Len(t, alternatives, 2)
	require.Same(t, left, alternatives[0])
	require.Same(t, right, alternatives[1])
	require.Equal(t, "Entry|Entry", root.String())
	right.SetName("Edited")
	require.Equal(t, "Entry|Edited", root.String())
}

func TestOrTypeMemberAfterRepeatedBranch(t *testing.T) {
	_, b := newTestBuilder(t)
	key := b.EmitConstInst("last")
	x, y := NewStructType(), NewStructType()
	y.AddField(key, CreateNumberType())
	v := b.EmitEmptyContainer()
	v.SetType(NewOrType(x, x, y))
	require.True(t, checkCanMemberCallExist(v, key).exist)
	require.False(t, checkCanMemberCallExist(v, b.EmitConstInst("other")).exist)
}

func BenchmarkOrTypeSharedPaths(b *testing.B) {
	root := NewOrType(CreateStringType(), CreateNumberType())
	for i := 0; i < 12; i++ {
		root = NewOrType(root, root)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = root.String()
	}
}

// Each predecessor can construct its own instance of the same primitive.
// A cached type loaded from a different unit must give the same union.
func TestOrTypeIndependentPrimitives(t *testing.T) {
	for _, makeType := range []func() Type{CreateAnyType, CreateNumberType, CreateStringType} {
		a, b := makeType(), makeType()
		require.NotSame(t, a, b)
		for _, joined := range []Type{NewOrType(a, b), NewOrType(a, NewOrType(a, b)), NewOrType(NewOrType(a, b), b)} {
			opts := joined.(*OrType).GetTypes()
			require.Len(t, opts, 1)
			require.Same(t, a, opts[0])
			require.Equal(t, a.String(), joined.String())
		}
		b.AddFullTypeName("other.Item")
		require.Len(t, NewOrType(a, b).(*OrType).GetTypes(), 2)
		a.AddFullTypeName("same.Item")
		require.Len(t, NewOrType(a, b).(*OrType).GetTypes(), 2)
		c := makeType()
		c.AddFullTypeName("same.Item")
		require.Len(t, NewOrType(a, b, c).(*OrType).GetTypes(), 2)
	}
	require.Len(t, NewOrType(CreateNumberType(), CreateFloatType()).(*OrType).GetTypes(), 2)
}

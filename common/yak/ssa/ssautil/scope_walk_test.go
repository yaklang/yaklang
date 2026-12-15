package ssautil

import (
	"testing"

	"github.com/stretchr/testify/require"
)

type wrappedTestScope struct{ *ScopedVersionedTable[value] }

func TestDeepLexicalLookup(t *testing.T) {
	root := NewRootVersionedTable[value]("", NewVersioned[value])
	writeLocalVariable(root, "x", one)
	writeLocalVariable(root, "outer", two)
	first := root.ReadVariable("x")
	var cur ScopedVersionedTableIF[value] = root
	for i := 0; i < 2048; i++ {
		cur = cur.CreateSubScope()
		if i == 133 {
			wrapper := &wrappedTestScope{cur.(*ScopedVersionedTable[value])}
			cur.SetThis(wrapper)
			cur = wrapper
		}
		if i == 400 {
			writeLocalVariable(cur, "x", zero)
		}
	}
	require.Same(t, root, cur.GetHead())
	require.True(t, cur.IsSameOrSubScope(root))
	require.False(t, root.IsSameOrSubScope(cur))
	require.Nil(t, cur.ReadVariable("x", true))
	require.Nil(t, cur.ReadVariable("missing"))
	require.Equal(t, zero, cur.ReadValue("x"))
	require.Equal(t, two, cur.ReadValue("outer"))
	require.Len(t, cur.GetAllVariableNames(), 2)
	all := cur.GetAllVariablesByName("x")
	require.Len(t, all, 2)
	require.Same(t, first, all[1])
	require.Same(t, first, FindVariableByName(cur, "x", false, func(v VersionedIF[value]) bool { return v.GetValue() == one }))
	require.Nil(t, FindVariableByName(cur, "x", true, func(v VersionedIF[value]) bool { return true }))
}

func TestReattachedScopeParents(t *testing.T) {
	root := NewRootVersionedTable[value]("", NewVersioned[value])
	wrap := &wrappedTestScope{root}
	root.SetThis(wrap)
	next := wrap.CreateSubScope()
	leaf := next.CreateSubScope()
	writeLocalVariable(root, "x", one)
	other := NewRootVersionedTable[value]("", NewVersioned[value])
	// A non-decreasing edge need not be a cycle.
	root.SetParent(other)
	writeLocalVariable(other, "y", two)
	require.Same(t, other, leaf.GetHead())
	require.Equal(t, two, leaf.ReadValue("y"))
	for _, p := range []ScopedVersionedTableIF[value]{wrap, next, leaf} {
		root.SetParent(p)
		require.Same(t, wrap, leaf.GetHead())
		require.Equal(t, one, leaf.ReadValue("x"))
		require.Nil(t, leaf.ReadVariable("missing"))
		require.False(t, leaf.IsSameOrSubScope(other))
		require.Len(t, leaf.GetAllVariableNames(), 1)
		require.Len(t, leaf.GetAllVariablesByName("x"), 1)
		require.Nil(t, FindVariableByName(leaf, "x", false, func(v VersionedIF[value]) bool { return false }))
	}
}

func TestNestedLoopReadReplaysOuterPhiFirst(t *testing.T) {
	root := NewRootVersionedTable[value]("", NewVersioned[value])
	writeLocalVariable(root, "x", one)
	outer := root.CreateSubScope()
	inner := outer.CreateSubScope()
	body := inner.CreateSubScope()
	var calls []string
	outer.SetSpin(func(name string) value { calls = append(calls, "outer:"+name); return zero })
	inner.SetSpin(func(name string) value { calls = append(calls, "inner:"+name); return two })
	require.Nil(t, body.ReadVariable("missing"))
	require.Nil(t, body.ReadVariable("x", true))
	require.Empty(t, calls)
	require.Equal(t, two, body.ReadValue("x"))
	require.Equal(t, zero, outer.ReadValue("x"))
	require.Equal(t, one, root.ReadValue("x"))
	require.Same(t, inner.ReadVariable("x", true), body.ReadVariable("x"))
	require.Equal(t, []string{"outer:x", "inner:x"}, calls)
}

type countedParent struct {
	*ScopedVersionedTable[value]
	reads *int
}

func (s *countedParent) GetParent() ScopedVersionedTableIF[value] {
	*s.reads++
	return s.ScopedVersionedTable.GetParent()
}

func TestMergeAncestorLookup(t *testing.T) {
	const depth = 128
	for _, dense := range []bool{false, true} {
		root := NewRootVersionedTable[value]("", NewVersioned[value])
		writeVariable(root, "x", zero)
		base := root.CreateSubScope()
		reads := 0
		var cur ScopedVersionedTableIF[value] = base
		for i := 0; i < depth; i++ {
			scope := &countedParent{cur.CreateSubScope().(*ScopedVersionedTable[value]), &reads}
			scope.SetThis(scope)
			cur = scope
			if dense {
				writeVariable(cur, "x", one)
			}
		}
		arm := cur.CreateSubScope()
		writeVariable(arm, "x", two)
		other := base.CreateSubScope()
		writeVariable(other, "x", one)
		reads = 0
		var merged [][]value
		base.Merge(true, false, func(name string, edges []value) value {
			require.Equal(t, "x", name)
			merged = append(merged, edges)
			return NewPhi(edges...)
		}, arm, other)
		require.Equal(t, [][]value{{two, one, zero}}, merged)
		// Count parent reads, independent of machine speed. Even when every
		// ancestor has a write, merging one arm must not rescan each prefix.
		require.Positive(t, reads)
		require.Less(t, reads, depth*4)
	}
}

func TestVisitLocalVersionsAndUnlink(t *testing.T) {
	root := NewRootVersionedTable[value]("", NewVersioned[value])
	writeLocalVariable(root, "parent", zero)
	s := root.CreateSubScope().(*ScopedVersionedTable[value])
	writeLocalVariable(s, "x", one)
	writeLocalVariable(s, "y", zero)
	writeLocalVariable(s, "x", two)
	writeLocalVariable(s, "_", one)
	var names []string
	var flags []bool
	var values []value
	s.VisitLocalVersions(func(v VersionedIF[value], latest bool) {
		names = append(names, v.GetName())
		flags = append(flags, latest)
		values = append(values, v.GetValue())
	})
	require.Equal(t, []string{"x", "x", "y"}, names)
	require.Equal(t, []bool{true, false, true}, flags)
	require.Equal(t, []value{two, one, zero}, values)
	for _, v := range []value{one, two, zero} {
		s.UnlinkValue(v)
	}
	require.Nil(t, s.GetVariableFromValue(zero))
	writeLocalVariable(s, "z", zero)
	require.Same(t, s.ReadVariable("z"), s.GetVariableFromValue(zero))
	require.Same(t, root.ReadVariable("parent"), s.ReadVariable("parent"))
}

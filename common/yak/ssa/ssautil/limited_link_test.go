package ssautil

import (
	"github.com/stretchr/testify/require"
	"strconv"
	"testing"
)

type dummySSAValue struct{ id int64 }

func (d *dummySSAValue) IsUndefined() bool  { return false }
func (d *dummySSAValue) IsParameter() bool  { return false }
func (d *dummySSAValue) IsSideEffect() bool { return false }
func (d *dummySSAValue) IsPhi() bool        { return false }
func (d *dummySSAValue) SelfDelete()        {}
func (d *dummySSAValue) GetId() int64       { return d.id }

func TestLinkNodeAllOrderNewestFirst(t *testing.T) {
	var ln LinkNode[*dummySSAValue]

	a := NewVersioned[*dummySSAValue](0, "a", true, nil)
	b := NewVersioned[*dummySSAValue](0, "b", true, nil)
	c := NewVersioned[*dummySSAValue](0, "c", true, nil)

	ln.Append(a)
	ln.Append(b)
	ln.Append(c)

	all := ln.All()
	if len(all) != 3 {
		t.Fatalf("unexpected len(all)=%d", len(all))
	}

	// Expect newest -> oldest (versions: 2,1,0)
	if got := all[0].GetVersion(); got != 2 {
		t.Fatalf("all[0].GetVersion()=%d, want=2", got)
	}
	if got := all[1].GetVersion(); got != 1 {
		t.Fatalf("all[1].GetVersion()=%d, want=1", got)
	}
	if got := all[2].GetVersion(); got != 0 {
		t.Fatalf("all[2].GetVersion()=%d, want=0", got)
	}
}

func TestLinkNodeFindShortCircuitAndDetachedSnapshots(t *testing.T) {
	var ln LinkNode[*dummySSAValue]
	var empty *LinkNode[*dummySSAValue]
	visits := 0
	match := func(VersionedIF[*dummySSAValue]) bool { visits++; return true }
	if empty.Find(match) != nil || ln.Find(match) != nil || visits != 0 {
		t.Fatal("empty chains must not invoke the predicate")
	}
	a := NewVersioned[*dummySSAValue](0, "x", true, nil)
	b := NewVersioned[*dummySSAValue](1, "x", true, nil)
	ln.Append(a)
	ln.Append(b)
	if ln.Find(match) != b || visits != 1 {
		t.Fatal("matching the latest version must stop immediately")
	}
	snapshot := ln.All()
	snapshot[0] = nil
	if ln.All()[0] != b {
		t.Fatal("returned snapshots must be independent")
	}
	c := NewVersioned[*dummySSAValue](2, "x", true, nil)
	ln.Append(c)
	if len(snapshot) != 2 || snapshot[1] != a || ln.First() != a || ln.Last() != c {
		t.Fatal("append must preserve existing snapshots and first/last identities")
	}
	visits = 0
	if ln.Find(func(v VersionedIF[*dummySSAValue]) bool { visits++; return v == a }) != a || visits != 3 {
		t.Fatal("older matches must be visited newest first")
	}
}

func TestLinkNodeRemoveDropsOnlyTheTarget(t *testing.T) {
	var ln LinkNode[*dummySSAValue]
	a := NewVersioned[*dummySSAValue](0, "x", true, nil)
	b := NewVersioned[*dummySSAValue](1, "x", true, nil)
	c := NewVersioned[*dummySSAValue](2, "x", true, nil)
	ln.Append(a)
	ln.Append(b)
	ln.Append(c)

	if !ln.Remove(b) || len(ln.All()) != 2 || ln.Last() != c || ln.First() != a {
		t.Fatal("removing the middle version must keep newest and oldest")
	}
	if !ln.Remove(a) || len(ln.All()) != 1 || ln.Last() != c || ln.First() != c {
		t.Fatal("removing the oldest version must move the head forward")
	}
	if ln.Remove(b) {
		t.Fatal("a version already removed must not match again")
	}
	if !ln.Remove(c) || ln.All() != nil || ln.Last() != nil || ln.First() != nil {
		t.Fatal("removing the only version must clear the chain")
	}
}

func TestSettledScopeNames(t *testing.T) {
	for _, batch := range []bool{true, false} {
		t.Run(strconv.FormatBool(batch), func(t *testing.T) {
			parent := NewRootVersionedTable("root", NewVersioned[*dummySSAValue])
			outside := parent.CreateVariable("a", true)
			parent.AssignVariable(outside, &dummySSAValue{id: 90})
			child := parent.CreateSubScope().(*ScopedVersionedTable[*dummySSAValue])
			require.False(t, child.HasVariables())
			var versions []VersionedIF[*dummySSAValue]
			for i, key := range []string{"_", "", "a", "b", "c", "a", "d", "b"} {
				v := child.CreateVariable(key, true)
				child.AssignVariable(v, &dummySSAValue{id: int64(i + 1)})
				versions = append(versions, v)
				require.Equal(t, i >= 2, child.HasVariables())
			}
			before := child.GetAllVariables()
			current := child.GetAllVariablesByName("b", true)
			require.Len(t, current, 2)
			current[0] = nil
			require.Same(t, versions[7], child.GetAllVariablesByName("b", true)[0])
			discard := map[string]struct{}{"a": {}, "c": {}, "missing": {}, "": {}}
			for i := 0; i < 2; i++ {
				if batch {
					child.DropNames(discard)
				} else {
					for name := range discard {
						child.DropName(name)
					}
				}
			}
			require.Len(t, before, 4)
			require.Same(t, versions[5], before[0])
			require.False(t, child.linkValues.HasLocalWithIndex("a", versions[2].GetGlobalIndex()))
			require.True(t, child.linkValues.HasLocalWithIndex("b", versions[3].GetGlobalIndex()))
			require.Same(t, outside, child.ReadVariable("a"))
			require.Empty(t, child.GetAllVariablesByName("a", true))
			all := child.GetAllVariables()
			require.Len(t, all, 2)
			require.Same(t, versions[7], all[0])
			require.Same(t, versions[6], all[1])
			require.Len(t, child.GetAllVariablesByName("b", true), 2)
			require.Len(t, child.GetAllVariablesByName("", true), 1)
			child.DropNames(map[string]struct{}{"b": {}})
			require.True(t, child.HasVariables())
			child.DropNames(map[string]struct{}{"d": {}, "b": {}})
			require.False(t, child.HasVariables())
			require.Empty(t, child.GetAllVariables())
			require.Same(t, outside, parent.ReadVariable("a"))
		})
	}
}

func TestLinkNodeTrimmedSnapshot(t *testing.T) {
	var versions LinkNode[*dummySSAValue]
	var saved []VersionedIF[*dummySSAValue]
	for i := 0; i < 256; i++ {
		v := NewVersioned[*dummySSAValue](i, "v", true, nil)
		versions.Append(v)
		saved = append(saved, v)
	}
	for i, v := range saved[:255] {
		if i != 4 {
			require.True(t, versions.Remove(v))
		}
	}
	snapshot := versions.All()
	require.Len(t, snapshot, 2)
	require.Equal(t, len(snapshot), cap(snapshot))
	require.Same(t, saved[255], snapshot[0])
	require.Same(t, saved[4], snapshot[1])
	require.True(t, versions.Remove(saved[4]))
	require.Equal(t, 1, cap(versions.All()))
	require.Equal(t, int64(255), versions.Last().GetVersion())
}

func BenchmarkScopeRelease(b *testing.B) {
	names := make([]string, 4096)
	drop := map[string]struct{}{}
	for i := range names {
		names[i] = "field" + strconv.Itoa(i)
		if i%2 == 0 {
			drop[names[i]] = struct{}{}
		}
	}
	makeScope := func() *ScopedVersionedTable[*dummySSAValue] {
		s := NewRootVersionedTable("bench", NewVersioned[*dummySSAValue])
		for i, k := range names {
			v := s.CreateVariable(k, true)
			s.AssignVariable(v, &dummySSAValue{id: int64(i + 1)})
		}
		return s
	}
	s := makeScope()
	for _, tc := range []struct {
		name string
		test func() bool
	}{
		{"snapshot", func() bool { return len(s.GetAllVariables()) != 0 }},
		{"has", s.HasVariables},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if !tc.test() {
					b.Fatal("empty")
				}
			}
		})
	}
	for _, mode := range []string{"single", "batch"} {
		b.Run(mode, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				s := makeScope()
				b.StartTimer()
				if mode == "batch" {
					s.DropNames(drop)
				} else {
					for _, key := range names {
						if _, ok := drop[key]; ok {
							s.DropName(key)
						}
					}
				}
				b.StopTimer()
				if len(s.GetAllVariables()) != len(names)-len(drop) {
					b.Fatal("length")
				}
			}
		})
	}
}

func TestLocalIndexesFollowNameLifetime(t *testing.T) {
	m := newLinkNodeMap[*dummySSAValue]()
	for _, i := range []int{0, 1, 2, 1} {
		m.Append("x", NewVersioned[*dummySSAValue](i, "x", true, nil))
	}
	for _, i := range []int{0, 1, 2} {
		require.True(t, m.HasLocalWithIndex("x", i))
	}
	require.False(t, m.HasLocalWithIndex("x", 3))
	m.Delete("x")
	m.Append("x", NewVersioned[*dummySSAValue](4, "x", true, nil))
	require.False(t, m.HasLocalWithIndex("x", 0))
	require.False(t, m.HasLocalWithIndex("x", 1))
	require.True(t, m.HasLocalWithIndex("x", 4))
}

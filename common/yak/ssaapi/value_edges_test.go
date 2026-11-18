package ssaapi

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValueEdgeSetIdentityDeletionAndSnapshot(t *testing.T) {
	var nilValue *Value
	require.Zero(t, nilValue.GetDependOnCount())
	require.Zero(t, nilValue.EffectOnCount())
	s := &valueEdgeSet{}
	a, b, replacement := &Value{uid: 1}, &Value{uid: 2}, &Value{uid: 2}
	s.set(1, a)
	s.set(2, b)
	s.set(2, replacement)
	require.Equal(t, 2, s.count())
	got, ok := s.get(2)
	require.True(t, ok)
	require.Same(t, replacement, got)
	s.delete(1)
	require.Equal(t, Values{replacement}, s.values())
	require.Nil(t, s.edges[:cap(s.edges)][len(s.edges)].value, "deleted edges must not retain a graph in the slice tail")
	s.forEach(func(uid int64, v *Value) bool {
		s.delete(uid)
		return true
	})
	require.Zero(t, s.count(), "snapshot callbacks may modify the set")
}

func TestValueEdgeSetConcurrentAccess(t *testing.T) {
	s := &valueEdgeSet{}
	var wg sync.WaitGroup
	for i := int64(0); i < 16; i++ {
		wg.Add(1)
		go func(id int64) {
			defer wg.Done()
			v := &Value{uid: id}
			for j := 0; j < 20; j++ {
				s.set(id, v)
				s.get(id)
				s.count()
				s.values()
			}
		}(i)
	}
	wg.Wait()
	require.Equal(t, 16, s.count())
}

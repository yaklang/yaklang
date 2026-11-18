package ssaapi

import "sync"

// valueEdgeSet is an insertion-ordered set of *Value edges keyed by uid.
//
// A Value usually carries one or two depend/effect edges. A per-Value
// SafeMapWithKey spent roughly 300 bytes (map header plus one bucket) on every
// edge set; a core Java scan allocated ~49M of those maps, and they dominated
// both heap and GC work. A slice costs 16 bytes per edge and has no map header.
//
// The mutex keeps the previous thread-safety contract: edges are read and
// written from syntaxflow workers.
type valueEdgeSet struct {
	mu    sync.RWMutex
	edges []valueEdge
}

type valueEdge struct {
	uid   int64
	value *Value
}

func (s *valueEdgeSet) get(uid int64) (*Value, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i := range s.edges {
		if s.edges[i].uid == uid {
			return s.edges[i].value, true
		}
	}
	return nil, false
}

func (s *valueEdgeSet) set(uid int64, v *Value) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.edges {
		if s.edges[i].uid == uid {
			s.edges[i].value = v
			return
		}
	}
	s.edges = append(s.edges, valueEdge{uid: uid, value: v})
}

func (s *valueEdgeSet) delete(uid int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.edges {
		if s.edges[i].uid == uid {
			copy(s.edges[i:], s.edges[i+1:])
			last := len(s.edges) - 1
			s.edges[last] = valueEdge{}
			s.edges = s.edges[:last]
			return
		}
	}
}

func (s *valueEdgeSet) count() int {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.edges)
}

// forEach iterates over a snapshot. Callbacks are allowed to mutate this set,
// so the edges are copied instead of held under the read lock.
func (s *valueEdgeSet) forEach(f func(uid int64, v *Value) bool) {
	if s == nil {
		return
	}
	s.mu.RLock()
	edges := make([]valueEdge, len(s.edges))
	copy(edges, s.edges)
	s.mu.RUnlock()
	for _, e := range edges {
		if !f(e.uid, e.value) {
			return
		}
	}
}

func (s *valueEdgeSet) values() Values {
	if s == nil {
		return Values{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(Values, 0, len(s.edges))
	for _, e := range s.edges {
		out = append(out, e.value)
	}
	return out
}

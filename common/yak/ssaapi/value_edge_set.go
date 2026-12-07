package ssaapi

import "sync"

// valueEdgeInlineCap is the number of edges a valueEdgeSet keeps inline before
// it grows a map. Dataflow edges are tiny in practice: a value usually points at
// one or two values, so the inline array holds the whole set for almost every
// value and no bucket allocation happens at all.
const valueEdgeInlineCap = 8

// valueEdgeSet is the effect-on / depend-on edge set of one *Value.
//
// It replaces *utils.SafeMapWithKey[int64, *Value]: that wrapper cost a mutex,
// a map header and at least one bucket (about 260 bytes) even for a single edge,
// and the analysis allocates millions of them. The inline form pays 88 bytes and
// only reaches for a map past valueEdgeInlineCap edges, where a linear scan would
// start to hurt.
//
// The set keeps insertion order for ForEach, which the previous map-based type
// did not guarantee but every caller tolerates; the semantics of Get/Set/Delete
// are unchanged.
type valueEdgeSet struct {
	mu    sync.Mutex
	small [valueEdgeInlineCap]*Value
	n     int
	large map[int64]*Value
}

func newValueEdgeSet() *valueEdgeSet {
	return &valueEdgeSet{}
}

func (s *valueEdgeSet) Count() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.large != nil {
		return len(s.large)
	}
	return s.n
}

func (s *valueEdgeSet) Get(uid int64) (*Value, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.large != nil {
		v, ok := s.large[uid]
		return v, ok
	}
	for i := 0; i < s.n; i++ {
		if s.small[i].GetUID() == uid {
			return s.small[i], true
		}
	}
	return nil, false
}

func (s *valueEdgeSet) Set(uid int64, v *Value) {
	if s == nil || v == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.large != nil {
		s.large[uid] = v
		return
	}
	for i := 0; i < s.n; i++ {
		if s.small[i].GetUID() == uid {
			s.small[i] = v
			return
		}
	}
	if s.n < valueEdgeInlineCap {
		s.small[s.n] = v
		s.n++
		return
	}
	s.large = make(map[int64]*Value, 2*valueEdgeInlineCap)
	for i := 0; i < s.n; i++ {
		s.large[s.small[i].GetUID()] = s.small[i]
		s.small = [valueEdgeInlineCap]*Value{}
		s.n = 0
		s.large[uid] = v
	}
}

func (s *valueEdgeSet) Delete(uid int64) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.large != nil {
		delete(s.large, uid)
		return
	}
	for i := 0; i < s.n; i++ {
		if s.small[i].GetUID() == uid {
			copy(s.small[i:], s.small[i+1:s.n])
			s.n--
			s.small[s.n] = nil
			return
		}
	}
}

func (s *valueEdgeSet) ForEach(fn func(int64, *Value) bool) {
	if s == nil || fn == nil {
		return
	}
	s.mu.Lock()
	if s.large != nil {
		edges := make([]*Value, 0, len(s.large))
		for _, v := range s.large {
			edges = append(edges, v)
		}
		s.mu.Unlock()
		for _, v := range edges {
			if !fn(v.GetUID(), v) {
				return
			}
		}
		return
	}
	// Snapshot the inline array on the stack: ForEach runs inside the analysis
	// hot loops, so it must not allocate for the common small set.
	var buf [valueEdgeInlineCap]*Value
	n := copy(buf[:], s.small[:s.n])
	s.mu.Unlock()
	for i := 0; i < n; i++ {
		v := buf[i]
		if !fn(v.GetUID(), v) {
			return
		}
	}
}

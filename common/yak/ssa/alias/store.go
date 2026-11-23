// Package alias computes may-alias and points-to facts from memory edges.
//
// The package does not import ssa. The SSA builder records assignment, phi and
// member edges here; queries work on value IDs.
package alias

import (
	"sync"

	"github.com/yaklang/yaklang/common/yak/ssa/memory"
)

// Result is a conservative alias answer.
type Result uint8

const (
	NoAlias Result = iota
	MayAlias
	PartialAlias
	MustAlias
)

// MemberEdge records that a value is a field of a base value.
type MemberEdge struct {
	Base   int64
	Key    string
	Offset int64
	Size   int64
	Known  bool
}

// Store holds points-to edges maintained during SSA construction.
type Store struct {
	mu      sync.RWMutex
	assigns map[int64][]int64
	phis    map[int64][]int64
	members map[int64]MemberEdge
	objects map[int64]struct{}
}

// NewStore creates an empty alias store.
func NewStore() *Store {
	return &Store{
		assigns: make(map[int64][]int64),
		phis:    make(map[int64][]int64),
		members: make(map[int64]MemberEdge),
		objects: make(map[int64]struct{}),
	}
}

// Assign records dst = src.
func (s *Store) Assign(dst, src int64) {
	if s == nil || dst <= 0 || src <= 0 || dst == src {
		return
	}
	s.mu.Lock()
	s.assigns[dst] = appendUnique(s.assigns[dst], src)
	s.mu.Unlock()
}

// Phi records dst = phi(edges...).
func (s *Store) Phi(dst int64, edges []int64) {
	if s == nil || dst <= 0 {
		return
	}
	s.mu.Lock()
	for _, edge := range edges {
		if edge > 0 && edge != dst {
			s.phis[dst] = appendUnique(s.phis[dst], edge)
		}
	}
	s.mu.Unlock()
}

// Member records that dst is base.key.
func (s *Store) Member(dst, base int64, key string, offset, size int64, known bool) {
	if s == nil || dst <= 0 || base <= 0 || dst == base {
		return
	}
	s.mu.Lock()
	s.members[dst] = MemberEdge{Base: base, Key: key, Offset: offset, Size: size, Known: known}
	s.mu.Unlock()
}

// MarkObject records a value that directly denotes an object.
func (s *Store) MarkObject(valueID int64) {
	if s == nil || valueID <= 0 {
		return
	}
	s.mu.Lock()
	s.objects[valueID] = struct{}{}
	s.mu.Unlock()
}

// PointsTo returns the allocation/object IDs reachable from valueID.
func (s *Store) PointsTo(objects *memory.Store, valueID int64) map[int64]struct{} {
	out := make(map[int64]struct{})
	if s == nil || objects == nil || valueID <= 0 {
		return out
	}
	visited := make(map[int64]struct{})
	var walk func(int64)
	walk = func(id int64) {
		if id <= 0 {
			return
		}
		if _, ok := visited[id]; ok {
			return
		}
		visited[id] = struct{}{}
		if objectID, ok := objects.AllocObject(id); ok {
			out[objectID] = struct{}{}
			return
		}
		if _, ok := objects.Object(id); ok {
			out[id] = struct{}{}
			return
		}
		if ref, ok := objects.Reference(id); ok {
			walk(ref)
			return
		}
		s.mu.RLock()
		assigns := append([]int64(nil), s.assigns[id]...)
		phis := append([]int64(nil), s.phis[id]...)
		member, hasMember := s.members[id]
		_, direct := s.objects[id]
		s.mu.RUnlock()
		if direct {
			out[id] = struct{}{}
			return
		}
		for _, src := range assigns {
			walk(src)
		}
		for _, src := range phis {
			walk(src)
		}
		if hasMember {
			walk(member.Base)
		}
	}
	walk(valueID)
	return out
}

// PlaceOf returns the object and projection path of valueID when known.
func (s *Store) PlaceOf(objects *memory.Store, valueID int64) (memory.Place, bool) {
	if s == nil || objects == nil || valueID <= 0 {
		return memory.Place{}, false
	}
	var path []memory.Projection
	current := valueID
	for depth := 0; depth < 32; depth++ {
		if objectID, ok := objects.AllocObject(current); ok {
			reverse(path)
			return memory.Place{Object: objectID, Path: path}, true
		}
		if _, ok := objects.Object(current); ok {
			reverse(path)
			return memory.Place{Object: current, Path: path}, true
		}
		s.mu.RLock()
		member, ok := s.members[current]
		s.mu.RUnlock()
		if !ok {
			return memory.Place{}, false
		}
		path = append(path, memory.Projection{
			Kind:   memory.ProjectionField,
			Key:    member.Key,
			Offset: member.Offset,
			Size:   member.Size,
		})
		current = member.Base
	}
	return memory.Place{}, false
}

func reverse(path []memory.Projection) {
	for left, right := 0, len(path)-1; left < right; left, right = left+1, right-1 {
		path[left], path[right] = path[right], path[left]
	}
}

// Alias returns the alias relation between two values.
func (s *Store) Alias(objects *memory.Store, left, right int64) Result {
	if left <= 0 || right <= 0 {
		return MayAlias
	}
	if left == right {
		return MustAlias
	}
	if leftPlace, ok := s.PlaceOf(objects, left); ok {
		if rightPlace, ok := s.PlaceOf(objects, right); ok {
			if leftPlace.Object != rightPlace.Object {
				return NoAlias
			}
			if pathsDisjoint(leftPlace.Path, rightPlace.Path) {
				return NoAlias
			}
			return MayAlias
		}
	}
	leftObjects := s.PointsTo(objects, left)
	rightObjects := s.PointsTo(objects, right)
	if len(leftObjects) == 0 || len(rightObjects) == 0 {
		return MayAlias
	}
	for id := range leftObjects {
		if _, ok := rightObjects[id]; ok {
			return MayAlias
		}
	}
	return NoAlias
}

// MayAlias reports whether two values may refer to the same object.
func (s *Store) MayAlias(objects *memory.Store, left, right int64) bool {
	return s.Alias(objects, left, right) != NoAlias
}

func pathsDisjoint(left, right []memory.Projection) bool {
	for i := 0; i < len(left) && i < len(right); i++ {
		a, b := left[i], right[i]
		if a.Kind != b.Kind {
			return false
		}
		if a.Kind == memory.ProjectionField {
			if a.Key != "" && b.Key != "" {
				if a.Key == b.Key {
					continue
				}
				return true
			}
			if a.Size > 0 && b.Size > 0 && (a.Offset+a.Size <= b.Offset || b.Offset+b.Size <= a.Offset) {
				return true
			}
			return false
		}
		if a.Kind == memory.ProjectionIndex && a.IndexKnown && b.IndexKnown {
			if a.Index == b.Index {
				continue
			}
			return true
		}
		return false
	}
	return len(left) != len(right)
}

func appendUnique(values []int64, value int64) []int64 {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

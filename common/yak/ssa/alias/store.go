// Package alias computes may-alias and points-to facts from memory edges.
//
// The package does not import ssa. The SSA builder records assignment, phi,
// member and offset edges here; queries work on value IDs.
package alias

import (
	"strconv"
	"strings"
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

// OffsetEdge records pointer arithmetic: dst = base + delta.
type OffsetEdge struct {
	Base  int64
	Delta int64
}

// Store holds points-to edges maintained during SSA construction.
type Store struct {
	mu       sync.RWMutex
	assigns  map[int64][]int64
	phis     map[int64][]int64
	members  map[int64][]MemberEdge
	offsets  map[int64]OffsetEdge
	objects  map[int64]struct{}
	pointers map[int64]struct{}
}

// NewStore creates an empty alias store.
func NewStore() *Store {
	return &Store{
		assigns:  make(map[int64][]int64),
		phis:     make(map[int64][]int64),
		members:  make(map[int64][]MemberEdge),
		offsets:  make(map[int64]OffsetEdge),
		objects:  make(map[int64]struct{}),
		pointers: make(map[int64]struct{}),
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
	edge := MemberEdge{Base: base, Key: key, Offset: offset, Size: size, Known: known}
	for _, existing := range s.members[dst] {
		if existing == edge {
			s.mu.Unlock()
			return
		}
	}
	s.members[dst] = append(s.members[dst], edge)
	s.mu.Unlock()
}

// Offset records that dst = base + delta. Delta 0 keeps the same place.
func (s *Store) Offset(dst, base int64, delta int64) {
	if s == nil || dst <= 0 || base <= 0 || dst == base {
		return
	}
	s.mu.Lock()
	s.offsets[dst] = OffsetEdge{Base: base, Delta: delta}
	s.mu.Unlock()
}

// MarkPointerLike records a value that carries pointer identity even when its
// type is an aggregate. Go &T{} uses this until the frontend models pointer
// types precisely.
func (s *Store) MarkPointerLike(valueID int64) {
	if s == nil || valueID <= 0 {
		return
	}
	s.mu.Lock()
	s.pointers[valueID] = struct{}{}
	s.mu.Unlock()
}

// IsPointerLike reports whether valueID was marked as pointer-like.
func (s *Store) IsPointerLike(valueID int64) bool {
	if s == nil || valueID <= 0 {
		return false
	}
	s.mu.RLock()
	_, ok := s.pointers[valueID]
	s.mu.RUnlock()
	return ok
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
	for _, place := range s.Places(objects, valueID) {
		out[place.Object] = struct{}{}
	}
	return out
}

// PlaceOf returns the first known place of valueID.
func (s *Store) PlaceOf(objects *memory.Store, valueID int64) (memory.Place, bool) {
	places := s.Places(objects, valueID)
	if len(places) == 0 {
		return memory.Place{}, false
	}
	return places[0], true
}

// Places returns every known place of valueID, following assignments, phis,
// references, member edges and pointer offsets.
func (s *Store) Places(objects *memory.Store, valueID int64) []memory.Place {
	if s == nil || objects == nil || valueID <= 0 {
		return nil
	}
	var out []memory.Place
	seen := make(map[string]struct{})
	var walk func(int64, []memory.Projection, map[int64]bool, int)
	walk = func(id int64, path []memory.Projection, stack map[int64]bool, depth int) {
		if id <= 0 || depth > 48 || stack[id] {
			return
		}
		stack[id] = true
		defer delete(stack, id)

		if objectID, ok := objects.AllocObject(id); ok {
			addPlace(&out, seen, objectID, path)
			return
		}
		if _, ok := objects.Object(id); ok {
			addPlace(&out, seen, id, path)
			return
		}
		if _, ok := s.directObject(id); ok {
			addPlace(&out, seen, id, path)
			return
		}
		if ref, ok := objects.Reference(id); ok {
			walk(ref, path, stack, depth+1)
			return
		}
		assigns, phis, members, offset, hasOffset := s.edges(id)
		for _, member := range members {
			nextPath := appendProjection(path, memberProjection(member))
			walk(member.Base, nextPath, stack, depth+1)
		}
		if hasOffset {
			nextPath := path
			if offset.Delta != 0 {
				nextPath = appendProjection(path, memory.Projection{
					Kind:       memory.ProjectionIndex,
					Index:      offset.Delta,
					Offset:     offset.Delta,
					IndexKnown: true,
				})
			}
			walk(offset.Base, nextPath, stack, depth+1)
		}
		for _, src := range assigns {
			walk(src, path, stack, depth+1)
		}
		for _, src := range phis {
			walk(src, path, stack, depth+1)
		}
	}
	walk(valueID, nil, make(map[int64]bool), 0)
	return out
}

// Alias returns the alias relation between two values.
func (s *Store) Alias(objects *memory.Store, left, right int64) Result {
	if left <= 0 || right <= 0 {
		return MayAlias
	}
	if left == right {
		return MustAlias
	}
	leftPlaces := s.Places(objects, left)
	rightPlaces := s.Places(objects, right)
	if len(leftPlaces) == 0 || len(rightPlaces) == 0 {
		return MayAlias
	}
	result := NoAlias
	for _, lp := range leftPlaces {
		for _, rp := range rightPlaces {
			if lp.Object != rp.Object {
				continue
			}
			switch relation(lp.Path, rp.Path) {
			case placeSame:
				if result < MustAlias {
					result = MustAlias
				}
			case placePartial:
				if result < PartialAlias {
					result = PartialAlias
				}
			case placeOverlap:
				if result < MayAlias {
					result = MayAlias
				}
			}
		}
	}
	return result
}

// MayAlias reports whether two values may refer to the same place.
func (s *Store) MayAlias(objects *memory.Store, left, right int64) bool {
	return s.Alias(objects, left, right) != NoAlias
}

func (s *Store) directObject(valueID int64) (struct{}, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.objects[valueID]
	return struct{}{}, ok
}

func (s *Store) edges(id int64) ([]int64, []int64, []MemberEdge, OffsetEdge, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	assigns := append([]int64(nil), s.assigns[id]...)
	phis := append([]int64(nil), s.phis[id]...)
	members := append([]MemberEdge(nil), s.members[id]...)
	offset, hasOffset := s.offsets[id]
	return assigns, phis, members, offset, hasOffset
}

func addPlace(out *[]memory.Place, seen map[string]struct{}, objectID int64, path []memory.Projection) {
	reversed := make([]memory.Projection, len(path))
	for i := range path {
		reversed[len(path)-1-i] = path[i]
	}
	place := memory.Place{Object: objectID, Path: reversed}
	key := placeKey(place)
	if _, ok := seen[key]; ok {
		return
	}
	seen[key] = struct{}{}
	*out = append(*out, place)
}

func placeKey(place memory.Place) string {
	var b strings.Builder
	b.WriteString(strconv.FormatInt(place.Object, 10))
	for _, p := range place.Path {
		b.WriteByte('|')
		b.WriteString(strconv.Itoa(int(p.Kind)))
		b.WriteByte(':')
		b.WriteString(p.Key)
		b.WriteByte(':')
		b.WriteString(strconv.FormatInt(p.Offset, 10))
		b.WriteByte(':')
		b.WriteString(strconv.FormatInt(p.Index, 10))
		if p.IndexKnown {
			b.WriteByte('k')
		}
	}
	return b.String()
}

func appendProjection(path []memory.Projection, projection memory.Projection) []memory.Projection {
	next := make([]memory.Projection, len(path)+1)
	copy(next, path)
	next[len(path)] = projection
	return next
}

func memberProjection(member MemberEdge) memory.Projection {
	if index, ok := parseIndex(member.Key); ok {
		return memory.Projection{
			Kind:       memory.ProjectionIndex,
			Key:        member.Key,
			Offset:     member.Offset,
			Size:       member.Size,
			Index:      index,
			IndexKnown: true,
		}
	}
	if member.Key == "" {
		if member.Known && member.Size > 0 {
			return memory.Projection{
				Kind:       memory.ProjectionIndex,
				Offset:     member.Offset,
				Size:       member.Size,
				Index:      member.Offset,
				IndexKnown: true,
			}
		}
		return memory.Projection{Kind: memory.ProjectionUnknown}
	}
	return memory.Projection{
		Kind:   memory.ProjectionField,
		Key:    member.Key,
		Offset: member.Offset,
		Size:   member.Size,
	}
}

func parseIndex(key string) (int64, bool) {
	key = strings.TrimSpace(key)
	if key == "" {
		return 0, false
	}
	if value, err := strconv.ParseInt(key, 10, 64); err == nil {
		return value, true
	}
	if value, err := strconv.ParseInt(strings.TrimPrefix(key, "0x"), 16, 64); err == nil && strings.HasPrefix(key, "0x") {
		return value, true
	}
	return 0, false
}

type placeRelation uint8

const (
	placeDisjoint placeRelation = iota
	placeSame
	placePartial
	placeOverlap
)

func relation(left, right []memory.Projection) placeRelation {
	if len(left) == 0 && len(right) == 0 {
		return placeSame
	}
	limit := len(left)
	if len(right) < limit {
		limit = len(right)
	}
	for i := 0; i < limit; i++ {
		a, b := left[i], right[i]
		if a.Kind == memory.ProjectionUnknown || b.Kind == memory.ProjectionUnknown {
			return placeOverlap
		}
		switch a.Kind {
		case memory.ProjectionField:
			if b.Kind != memory.ProjectionField {
				return placeOverlap
			}
			if a.Key != "" && b.Key != "" && a.Key != b.Key {
				return placeDisjoint
			}
			if a.Key != "" && b.Key != "" && a.Key == b.Key {
				continue
			}
			if a.Size > 0 && b.Size > 0 {
				if a.Offset+a.Size <= b.Offset || b.Offset+b.Size <= a.Offset {
					return placeDisjoint
				}
				return placeOverlap
			}
			return placeOverlap
		case memory.ProjectionIndex:
			if b.Kind != memory.ProjectionIndex {
				return placeOverlap
			}
			if a.IndexKnown && b.IndexKnown {
				if a.Index == b.Index {
					continue
				}
				return placeDisjoint
			}
			return placeOverlap
		default:
			return placeOverlap
		}
	}
	if len(left) == len(right) {
		return placeSame
	}
	return placePartial
}

func appendUnique(values []int64, value int64) []int64 {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

// Snapshot is a serializable copy of alias edges. It is stored next to the IR
// so database reloads keep points-to and field/index alias behavior.
type Snapshot struct {
	Assigns  map[int64][]int64      `json:"assigns,omitempty"`
	Phis     map[int64][]int64      `json:"phis,omitempty"`
	Members  map[int64][]MemberEdge `json:"members,omitempty"`
	Offsets  map[int64]OffsetEdge   `json:"offsets,omitempty"`
	Objects  []int64                `json:"objects,omitempty"`
	Pointers []int64                `json:"pointers,omitempty"`
}

// Snapshot returns a copy of every alias edge.
func (s *Store) Snapshot() Snapshot {
	if s == nil {
		return Snapshot{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := Snapshot{
		Assigns: make(map[int64][]int64, len(s.assigns)),
		Phis:    make(map[int64][]int64, len(s.phis)),
		Members: make(map[int64][]MemberEdge, len(s.members)),
		Offsets: make(map[int64]OffsetEdge, len(s.offsets)),
	}
	for key, value := range s.assigns {
		out.Assigns[key] = append([]int64(nil), value...)
	}
	for key, value := range s.phis {
		out.Phis[key] = append([]int64(nil), value...)
	}
	for key, value := range s.members {
		out.Members[key] = append([]MemberEdge(nil), value...)
	}
	for key, value := range s.offsets {
		out.Offsets[key] = value
	}
	for value := range s.objects {
		out.Objects = append(out.Objects, value)
	}
	for value := range s.pointers {
		out.Pointers = append(out.Pointers, value)
	}
	return out
}

// Restore replaces the store contents with a snapshot.
func (s *Store) Restore(snapshot Snapshot) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.assigns = make(map[int64][]int64, len(snapshot.Assigns))
	s.phis = make(map[int64][]int64, len(snapshot.Phis))
	s.members = make(map[int64][]MemberEdge, len(snapshot.Members))
	s.offsets = make(map[int64]OffsetEdge, len(snapshot.Offsets))
	s.objects = make(map[int64]struct{}, len(snapshot.Objects))
	s.pointers = make(map[int64]struct{}, len(snapshot.Pointers))
	for key, value := range snapshot.Assigns {
		s.assigns[key] = append([]int64(nil), value...)
	}
	for key, value := range snapshot.Phis {
		s.phis[key] = append([]int64(nil), value...)
	}
	for key, value := range snapshot.Members {
		s.members[key] = append([]MemberEdge(nil), value...)
	}
	for key, value := range snapshot.Offsets {
		s.offsets[key] = value
	}
	for _, value := range snapshot.Objects {
		s.objects[value] = struct{}{}
	}
	for _, value := range snapshot.Pointers {
		s.pointers[value] = struct{}{}
	}
}

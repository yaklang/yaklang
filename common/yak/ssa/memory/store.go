// Package memory stores memory facts for an SSA program.
//
// It deliberately does not import the ssa package: the SSA builder writes
// facts here, and alias/lifetime consumers read them. Facts are keyed by
// value IDs so they survive the package boundary.
package memory

import (
	"sync"
)

// ObjectKind classifies where an object lives.
type ObjectKind uint8

const (
	ObjectUnknown ObjectKind = iota
	ObjectHeap
	ObjectStack
	ObjectGlobal
	ObjectAggregate
)

// EscapeLevel is the escape lattice for an object.
type EscapeLevel uint8

const (
	EscapeNone EscapeLevel = iota
	EscapeArg
	EscapeGlobal
)

// Field is one field in a recovered or declared layout.
type Field struct {
	Name     string
	Offset   int64
	Size     int64
	TypeName string
}

// Layout describes a recovered aggregate layout.
type Layout struct {
	Size   int64
	Fields []Field
}

// Object is one allocation site, stack slot, global or aggregate.
type Object struct {
	ID        int64
	Kind      ObjectKind
	Size      int64
	TypeName  string
	AllocSite int64
	Escape    EscapeLevel
	Layout    *Layout
}

// ProjectionKind is one step in a memory place.
type ProjectionKind uint8

const (
	ProjectionField ProjectionKind = iota
	ProjectionIndex
	ProjectionUnknown
)

// Projection is a field or index step.
type Projection struct {
	Kind       ProjectionKind
	Key        string
	Offset     int64
	Size       int64
	Index      int64
	IndexKnown bool
}

// Place is an object plus a projection path.
type Place struct {
	Object int64
	Path   []Projection
}

// AccessKind classifies a memory access.
type AccessKind uint8

const (
	AccessLoad AccessKind = iota
	AccessStore
	AccessFree
	AccessDeref
)

// Access is one recorded memory access.
type Access struct {
	Kind   AccessKind
	Site   int64
	Ptr    int64
	Place  Place
	Width  int64
	Known  bool
	Source string
}

// Store holds all memory facts for one program.
type Store struct {
	mu       sync.RWMutex
	objects  map[int64]*Object
	allocs   map[int64]int64
	frees    map[int64][]int64
	derefs   map[int64]int64
	refs     map[int64]int64
	pointers map[int64][]int64
	accesses []Access
}

// NewStore creates an empty fact store.
func NewStore() *Store {
	return &Store{
		objects:  make(map[int64]*Object),
		allocs:   make(map[int64]int64),
		frees:    make(map[int64][]int64),
		derefs:   make(map[int64]int64),
		refs:     make(map[int64]int64),
		pointers: make(map[int64][]int64),
	}
}

// NewObject records an object. An existing object is returned unchanged.
func (s *Store) NewObject(id int64, kind ObjectKind, size int64, typeName string) *Object {
	if s == nil || id <= 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing := s.objects[id]; existing != nil {
		if existing.Kind == ObjectUnknown {
			existing.Kind = kind
		}
		if existing.Size == 0 {
			existing.Size = size
		}
		if existing.TypeName == "" {
			existing.TypeName = typeName
		}
		return existing
	}
	object := &Object{ID: id, Kind: kind, Size: size, TypeName: typeName, AllocSite: id}
	s.objects[id] = object
	return object
}

// Object returns one object.
func (s *Store) Object(id int64) (*Object, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	object, ok := s.objects[id]
	return object, ok
}

// SetLayout records a layout on an object.
func (s *Store) SetLayout(id int64, layout *Layout) {
	if s == nil || layout == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if object := s.objects[id]; object != nil {
		object.Layout = layout
	}
}

// MarkAlloc records that valueID denotes an allocation of objectID.
func (s *Store) MarkAlloc(valueID, objectID int64) {
	if s == nil || valueID <= 0 || objectID <= 0 {
		return
	}
	s.mu.Lock()
	s.allocs[valueID] = objectID
	s.mu.Unlock()
}

// AllocObject returns the object allocated by valueID.
func (s *Store) AllocObject(valueID int64) (int64, bool) {
	if s == nil {
		return 0, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.allocs[valueID]
	return id, ok
}

// AllocIDs returns every allocation value ID.
func (s *Store) AllocIDs() []int64 {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]int64, 0, len(s.allocs))
	for id := range s.allocs {
		out = append(out, id)
	}
	return out
}

// MarkFree records that callID frees the given pointer values.
func (s *Store) MarkFree(callID int64, ptrIDs ...int64) {
	if s == nil || callID <= 0 || len(ptrIDs) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.frees[callID] = append(s.frees[callID], ptrIDs...)
}

// FreeArgs returns the pointer values freed by callID.
func (s *Store) FreeArgs(callID int64) []int64 {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]int64(nil), s.frees[callID]...)
}

// FreeCallIDs returns every recorded free call.
func (s *Store) FreeCallIDs() []int64 {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]int64, 0, len(s.frees))
	for id := range s.frees {
		out = append(out, id)
	}
	return out
}

// MarkDeref records an explicit dereference site.
func (s *Store) MarkDeref(siteID, ptrID int64) {
	if s == nil || siteID <= 0 || ptrID <= 0 {
		return
	}
	s.mu.Lock()
	s.derefs[siteID] = ptrID
	s.mu.Unlock()
}

// DerefPtr returns the pointer read by a dereference site.
func (s *Store) DerefPtr(siteID int64) (int64, bool) {
	if s == nil {
		return 0, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.derefs[siteID]
	return id, ok
}

// DerefSiteIDs returns every dereference site.
func (s *Store) DerefSiteIDs() []int64 {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]int64, 0, len(s.derefs))
	for id := range s.derefs {
		out = append(out, id)
	}
	return out
}

// SetReference records a direct pointer -> pointee edge.
func (s *Store) SetReference(pointerID, pointeeID int64) {
	if s == nil || pointerID <= 0 || pointeeID <= 0 || pointerID == pointeeID {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refs[pointerID] = pointeeID
	exists := false
	for _, id := range s.pointers[pointeeID] {
		if id == pointerID {
			exists = true
			break
		}
	}
	if !exists {
		s.pointers[pointeeID] = append(s.pointers[pointeeID], pointerID)
	}
}

// Reference returns the direct pointee of pointerID.
func (s *Store) Reference(pointerID int64) (int64, bool) {
	if s == nil {
		return 0, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.refs[pointerID]
	return id, ok
}

// Pointers returns values that directly point to pointeeID.
func (s *Store) Pointers(pointeeID int64) []int64 {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]int64(nil), s.pointers[pointeeID]...)
}

// RecordAccess appends one memory access fact.
func (s *Store) RecordAccess(access Access) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.accesses = append(s.accesses, access)
	s.mu.Unlock()
}

// Accesses returns a copy of all recorded accesses.
func (s *Store) Accesses() []Access {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]Access(nil), s.accesses...)
}

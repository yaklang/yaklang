// Package memory stores memory facts for an SSA program.
//
// It deliberately does not import the ssa package: the SSA builder writes
// facts here, and alias/lifetime consumers read them. Facts are keyed by
// value IDs so they survive the package boundary.
package memory

import (
	"sort"
	"sync"
)

// ObjectKind classifies where an object lives.
type ObjectKind uint8

const (
	ObjectUnknown ObjectKind = iota
	ObjectHeap
	ObjectStack
	ObjectGlobal
	ObjectParam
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
	members  map[int64]map[string]Member
	layouts  map[string]*Layout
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
		members:  make(map[int64]map[string]Member),
		layouts:  make(map[string]*Layout),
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

// Member is one object-member relation. It records the current value of a
// field, the declared field layout, and whether the field has been written.
type Member struct {
	Object      int64
	Key         string
	Value       int64
	Field       Field
	Initialized bool
	StoreSite   int64
}

// SetMember records or updates object.key. The caller supplies the declared
// field (offset, size, type) when known.
func (s *Store) SetMember(objectID int64, key string, valueID int64, field Field, initialized bool, storeSite int64) {
	if s == nil || objectID <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	members := s.members[objectID]
	if members == nil {
		members = make(map[string]Member)
		s.members[objectID] = members
	}
	current := members[key]
	current.Object = objectID
	current.Key = key
	current.Field = field
	if valueID > 0 {
		current.Value = valueID
	}
	if initialized {
		current.Initialized = true
		current.StoreSite = storeSite
	}
	members[key] = current
}

// GetMember returns object.key.
func (s *Store) GetMember(objectID int64, key string) (Member, bool) {
	if s == nil {
		return Member{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	member, ok := s.members[objectID][key]
	return member, ok
}

// Members returns object members sorted by key.
func (s *Store) Members(objectID int64) []Member {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Member, 0, len(s.members[objectID]))
	for _, member := range s.members[objectID] {
		out = append(out, member)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// SetObjectLayout records a declared layout for one object.
func (s *Store) SetObjectLayout(objectID int64, layout *Layout) {
	if s == nil || objectID <= 0 || layout == nil {
		return
	}
	s.mu.Lock()
	if object := s.objects[objectID]; object != nil {
		object.Layout = layout
	}
	s.mu.Unlock()
}

// SetTypeLayout records a layout by type name. Objects of that type can copy it.
func (s *Store) SetTypeLayout(typeName string, layout *Layout) {
	if s == nil || typeName == "" || layout == nil {
		return
	}
	s.mu.Lock()
	s.layouts[typeName] = layout
	s.mu.Unlock()
}

// TypeLayout returns a layout recorded by type name.
func (s *Store) TypeLayout(typeName string) (*Layout, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.RLock()
	layout, ok := s.layouts[typeName]
	s.mu.RUnlock()
	return layout, ok
}

// SetEscape raises an object's escape level.
func (s *Store) SetEscape(objectID int64, level EscapeLevel) {
	if s == nil || objectID <= 0 {
		return
	}
	s.mu.Lock()
	if object := s.objects[objectID]; object != nil && level > object.Escape {
		object.Escape = level
	}
	s.mu.Unlock()
}

// EscapeOf returns an object's escape level.
func (s *Store) EscapeOf(objectID int64) EscapeLevel {
	if s == nil || objectID <= 0 {
		return EscapeNone
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if object := s.objects[objectID]; object != nil {
		return object.Escape
	}
	return EscapeNone
}

// AccessesForObject returns accesses whose place belongs to objectID.
func (s *Store) AccessesForObject(objectID int64) []Access {
	if s == nil || objectID <= 0 {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Access
	for _, access := range s.accesses {
		if access.Place.Object == objectID {
			out = append(out, access)
		}
	}
	return out
}

// AccessesAtSite returns accesses recorded for one site.
func (s *Store) AccessesAtSite(siteID int64) []Access {
	if s == nil || siteID <= 0 {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Access
	for _, access := range s.accesses {
		if access.Site == siteID {
			out = append(out, access)
		}
	}
	return out
}

// ModRef summarizes whether an object is written or read by recorded accesses.
type ModRef struct {
	Modified   bool
	Referenced bool
}

// ModRef returns the aggregate Mod/Ref state for objectID.
func (s *Store) ModRef(objectID int64) ModRef {
	var result ModRef
	for _, access := range s.AccessesForObject(objectID) {
		switch access.Kind {
		case AccessStore, AccessFree:
			result.Modified = true
		case AccessLoad, AccessDeref:
			result.Referenced = true
		}
	}
	return result
}

// Snapshot is a serializable copy of the fact store. It is used to persist
// memory facts next to the IR so a database reload can answer the same
// points-to, member and lifetime questions as the compiling process.
type Snapshot struct {
	Objects    []Object           `json:"objects,omitempty"`
	Allocs     map[int64]int64    `json:"allocs,omitempty"`
	Frees      map[int64][]int64  `json:"frees,omitempty"`
	Derefs     map[int64]int64    `json:"derefs,omitempty"`
	References map[int64]int64    `json:"references,omitempty"`
	Pointers   map[int64][]int64  `json:"pointers,omitempty"`
	Accesses   []Access           `json:"accesses,omitempty"`
	Members    []Member           `json:"members,omitempty"`
	Layouts    map[string]*Layout `json:"layouts,omitempty"`
}

// Snapshot returns a copy of all facts. The copy is safe to marshal after the
// store lock is released.
func (s *Store) Snapshot() Snapshot {
	if s == nil {
		return Snapshot{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := Snapshot{
		Allocs:     make(map[int64]int64, len(s.allocs)),
		Frees:      make(map[int64][]int64, len(s.frees)),
		Derefs:     make(map[int64]int64, len(s.derefs)),
		References: make(map[int64]int64, len(s.refs)),
		Pointers:   make(map[int64][]int64, len(s.pointers)),
		Accesses:   append([]Access(nil), s.accesses...),
		Layouts:    make(map[string]*Layout, len(s.layouts)),
	}
	for _, object := range s.objects {
		if object == nil {
			continue
		}
		copied := *object
		if object.Layout != nil {
			layout := *object.Layout
			layout.Fields = append([]Field(nil), object.Layout.Fields...)
			copied.Layout = &layout
		}
		out.Objects = append(out.Objects, copied)
	}
	for key, value := range s.allocs {
		out.Allocs[key] = value
	}
	for key, value := range s.frees {
		out.Frees[key] = append([]int64(nil), value...)
	}
	for key, value := range s.derefs {
		out.Derefs[key] = value
	}
	for key, value := range s.refs {
		out.References[key] = value
	}
	for key, value := range s.pointers {
		out.Pointers[key] = append([]int64(nil), value...)
	}
	for objectID, members := range s.members {
		for key, member := range members {
			member.Object = objectID
			member.Key = key
			out.Members = append(out.Members, member)
		}
	}
	for name, layout := range s.layouts {
		if layout == nil {
			continue
		}
		copied := *layout
		copied.Fields = append([]Field(nil), layout.Fields...)
		out.Layouts[name] = &copied
	}
	return out
}

// Restore replaces the store contents with a snapshot. It is idempotent and
// is called when a program is loaded from the database.
func (s *Store) Restore(snapshot Snapshot) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objects = make(map[int64]*Object, len(snapshot.Objects))
	s.allocs = make(map[int64]int64, len(snapshot.Allocs))
	s.frees = make(map[int64][]int64, len(snapshot.Frees))
	s.derefs = make(map[int64]int64, len(snapshot.Derefs))
	s.refs = make(map[int64]int64, len(snapshot.References))
	s.pointers = make(map[int64][]int64, len(snapshot.Pointers))
	s.accesses = append([]Access(nil), snapshot.Accesses...)
	s.members = make(map[int64]map[string]Member)
	s.layouts = make(map[string]*Layout, len(snapshot.Layouts))
	for i := range snapshot.Objects {
		object := snapshot.Objects[i]
		if object.ID <= 0 {
			continue
		}
		objectCopy := object
		if object.Layout != nil {
			layout := *object.Layout
			layout.Fields = append([]Field(nil), object.Layout.Fields...)
			objectCopy.Layout = &layout
		}
		s.objects[object.ID] = &objectCopy
	}
	for key, value := range snapshot.Allocs {
		s.allocs[key] = value
	}
	for key, value := range snapshot.Frees {
		s.frees[key] = append([]int64(nil), value...)
	}
	for key, value := range snapshot.Derefs {
		s.derefs[key] = value
	}
	for key, value := range snapshot.References {
		s.refs[key] = value
	}
	for key, value := range snapshot.Pointers {
		s.pointers[key] = append([]int64(nil), value...)
	}
	for _, member := range snapshot.Members {
		if member.Object <= 0 {
			continue
		}
		if s.members[member.Object] == nil {
			s.members[member.Object] = make(map[string]Member)
		}
		s.members[member.Object][member.Key] = member
	}
	for name, layout := range snapshot.Layouts {
		if layout == nil {
			continue
		}
		copied := *layout
		copied.Fields = append([]Field(nil), layout.Fields...)
		s.layouts[name] = &copied
	}
}

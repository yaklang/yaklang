package ssautil

import (
	"reflect"
	"sync"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/omap"
)

// for builder
type GlobalIndexFetcher func() int
type VersionedBuilder[T versionedValue] func(globalIndex int, name string, local bool, scope ScopedVersionedTableIF[T]) VersionedIF[T]

// capture variable
type VariableHandler[T versionedValue] func(string, VersionedIF[T])

// phi

// SpinHandle for Loop Spin Phi
type SpinHandle[T comparable] func(string, T, T, T) map[string]T

// MergeHandle handler Merge Value generate Phi
type MergeHandle[T comparable] func(string, []T) T

// ScopedVersionedTableIF is the interface for scope versioned table
type ScopedVersionedTableIF[T versionedValue] interface {
	// Read Variable by name
	ReadVariable(name string, iscurrent ...bool) VersionedIF[T]
	// read value by name
	ReadValue(name string) T

	// Read Variable from linkSideEffect
	ReadVariableFromLinkSideEffect(name string) (VersionedIF[T], VersionedIF[T])

	GetAllVariables() []VersionedIF[T]
	GetAllVariablesByName(name string, iscurrent ...bool) []VersionedIF[T]

	// create variable, if isLocal is true, the variable is local
	CreateVariable(name string, isLocal bool) VersionedIF[T]

	// assign a value to the variable
	AssignVariable(VersionedIF[T], T, ...bool)

	GetVariableFromValue(T) VersionedIF[T]

	// this scope
	SetThis(ScopedVersionedTableIF[T])
	GetThis() ScopedVersionedTableIF[T]
	SetForceCapture(bool)
	GetForceCapture() bool

	// create sub scope
	CreateSubScope() ScopedVersionedTableIF[T]
	CreateShadowScope() ScopedVersionedTableIF[T]
	// get scope level, each scope has a level, the root scope is 0, the sub scope is {parent-scope.level + 1}
	GetScopeLevel() int
	GetParent() ScopedVersionedTableIF[T]
	SetParent(ScopedVersionedTableIF[T])
	GetHead() ScopedVersionedTableIF[T]

	IsSameOrSubScope(ScopedVersionedTableIF[T]) bool
	Compare(ScopedVersionedTableIF[T]) bool

	// use in ssautil, handle inner member
	ForEachCapturedVariable(VariableHandler[T])
	ForEachCapturedSideEffect(func(string, []VersionedIF[T]))
	SetCapturedVariable(string, VersionedIF[T])
	SetCapturedSideEffect(string, VersionedIF[T], VersionedIF[T])
	ChangeCapturedSideEffect(string, VersionedIF[T])
	// RegisterCapturedVariable records ver as a capture of its name.
	// The first assignment of an outer variable runs before the free-value
	// parameter exists, so the caller registers again once that parameter
	// is installed.
	RegisterCapturedVariable(VersionedIF[T])

	// use in phi
	CoverBy(ScopedVersionedTableIF[T])
	Merge(bool, bool, MergeHandle[T], ...ScopedVersionedTableIF[T])
	Spin(ScopedVersionedTableIF[T], ScopedVersionedTableIF[T], SpinHandle[T])
	SetSpin(func(string) T)

	// db
	// SaveToDatabase() error
	// SetCallback() error
	// GetPersistentId() int64
	// SetPersistentId(i int64)
	// SetPersistentNode(*ssadb.IrScopeNode)
	GetScopeName() string
	SetScopeName(string)

	// GetPersistentProgramName() string

	// for return phi
	GetAllVariableNames() map[string]struct{}

	SetExternInfo(string, any)
	GetExternInfo(string) any
}

func (s *ScopedVersionedTable[T]) GetScopeName() string {
	return s.ScopeName
}

func (s *ScopedVersionedTable[T]) SetScopeName(name string) {
	s.ScopeName = name
}

func (s *ScopedVersionedTable[T]) GetForceCapture() bool {
	return s.ForceCapture
}

func (s *ScopedVersionedTable[T]) GetScopeID() int64 {
	return s.ScopeId
}

func (s *ScopedVersionedTable[T]) SetScopeID(i int64) {
	s.ScopeId = i
}

// func (s *ScopedVersionedTable[T]) SetlinkIncomingPhi(name string, v VersionedIF[T]) {
// 	s.linkIncomingPhi[name] = v
// }

// // func (s *ScopedVersionedTable[T]) SetPersistentId(i int64) {
// // 	s.persistentId = i
// // }

// func (s *ScopedVersionedTable[T]) SetPersistentNode(i *ssadb.IrScopeNode) {
// 	s.persistentNode = i
// }

// func (s *ScopedVersionedTable[T]) GetPersistentProgramName() string {
// 	return s.persistentProgramName
// }

type ScopedVersionedTable[T versionedValue] struct {
	ProgramName  string
	ForceCapture bool
	ScopeName    string
	ScopeId      int64

	level         int
	offsetFetcher GlobalIndexFetcher // fetch the next global index
	// new versioned variable
	newVersioned VersionedBuilder[T]

	callback        func(VersionedIF[T])
	linkMu          sync.RWMutex
	linkValues      linkNodeMap[T]
	linkVariable    map[T]VersionedIF[T]
	linkCaptured    *omap.OrderedMap[string, VersionedIF[T]]
	linkIncomingPhi *omap.OrderedMap[string, VersionedIF[T]]
	linkSideEffect  *omap.OrderedMap[string, []VersionedIF[T]]

	//// record the lexical variable
	//values   *omap.OrderedMap[string, *omap.OrderedMap[string, VersionedIF[T]]] // from variable get value, assigned variable
	//variable *omap.OrderedMap[T, []VersionedIF[T]]                              // from value get variable
	//
	//// for closure function or block scope
	//captured *omap.OrderedMap[string, VersionedIF[T]]
	//
	//incomingPhi *omap.OrderedMap[string, VersionedIF[T]]

	// for loop
	spin              bool
	createEmptyPhi    func(string) T
	spinReplaceFilter func(T) bool

	// relations
	this     ScopedVersionedTableIF[T]
	parentId int64

	// do not use _parent direct access
	// use GetParent
	_parent ScopedVersionedTableIF[T]

	externInfo *utils.SafeMap[any]
}

// func (s *ScopedVersionedTable[T]) ShouldSaveToDatabase() bool {
// return s.persistentProgramName != "" && s.persistentId > 0
// }

func (s *ScopedVersionedTable[T]) SetCallback(f func(VersionedIF[T])) {
	s.callback = f
}

func (s *ScopedVersionedTable[T]) SetForceCapture(b bool) {
	s.ForceCapture = b
}

func NewScope[T versionedValue](
	programName string,
	fetcher func() int,
	newVersioned VersionedBuilder[T],
	parent ScopedVersionedTableIF[T],
) *ScopedVersionedTable[T] {
	// var treeNodeId int64
	// var treeNode *ssadb.IrScopeNode
	// if programName != "" {
	// 	treeNodeId, treeNode = ssadb.RequireScopeNode()
	// }
	s := &ScopedVersionedTable[T]{
		ProgramName:   programName,
		offsetFetcher: fetcher,
		newVersioned:  newVersioned,

		callback: func(vi VersionedIF[T]) {},
		// linkValues:      newLinkNodeMap[T](callback),
		linkVariable:    make(map[T]VersionedIF[T]),
		linkCaptured:    omap.NewEmptyOrderedMap[string, VersionedIF[T]](),
		linkSideEffect:  omap.NewEmptyOrderedMap[string, []VersionedIF[T]](),
		linkIncomingPhi: omap.NewEmptyOrderedMap[string, VersionedIF[T]](),
		externInfo:      utils.NewSafeMap[any](),
	}
	s.linkValues = newLinkNodeMap[T](func(i VersionedIF[T]) {
		// s.callback(i)
	})

	s.SetThis(s)
	if parent != nil {
		s.level = parent.GetScopeLevel() + 1
		s.SetParent(parent.GetThis())
		if parentScope, ok := parent.(*ScopedVersionedTable[T]); ok {
			s.spinReplaceFilter = parentScope.spinReplaceFilter
		}
	} else {
		s.level = 0
	}
	return s
}

func NewRootVersionedTable[T versionedValue](
	programName string,
	newVersioned VersionedBuilder[T],
	fetcher ...func() int,
) *ScopedVersionedTable[T] {
	var finalFetcher GlobalIndexFetcher
	for _, f := range fetcher {
		if f != nil {
			finalFetcher = f
			break
		}
	}

	if finalFetcher == nil {
		var id = 0
		var m = new(sync.Mutex)
		finalFetcher = func() int {
			m.Lock()
			defer m.Unlock()
			id++
			return id
		}
	}

	return NewScope[T](programName, finalFetcher, newVersioned, nil)
}

func (v *ScopedVersionedTable[T]) CreateSubScope() ScopedVersionedTableIF[T] {
	sub := NewScope[T](v.ProgramName, v.offsetFetcher, v.newVersioned, v)
	sub.SetForceCapture(v.GetForceCapture())
	sub.spinReplaceFilter = v.spinReplaceFilter
	v.ForEachCapturedSideEffect(func(s string, vi []VersionedIF[T]) {
		sub.SetCapturedSideEffect(s, vi[0], vi[1])
	})
	return sub
}

func (v *ScopedVersionedTable[T]) CreateShadowScope() ScopedVersionedTableIF[T] {
	sub := NewScope[T](v.ProgramName, v.offsetFetcher, v.newVersioned, v)
	sub.SetForceCapture(v.GetForceCapture())
	sub.spinReplaceFilter = v.spinReplaceFilter

	v.ForEachCapturedVariable(func(s string, vi VersionedIF[T]) {
		sub.SetCapturedVariable(s, vi)
	})
	v.ForEachCapturedSideEffect(func(s string, vi []VersionedIF[T]) {
		sub.SetCapturedSideEffect(s, vi[0], vi[1])
	})
	return sub
}

func (v *ScopedVersionedTable[T]) GetParent() ScopedVersionedTableIF[T] {
	if v._parent == nil {
		if v.parentId <= 0 {
			return nil
		}
		log.Errorf("UNFINISHED for loading parent from database")
		return nil
	}
	return v._parent
}

// A valid lexical chain descends strictly by level, even when scopes
// are wrapped. If a parent was reattached out of order, track identities
// from the start of this walk to stop at a cycle, never at an arbitrary
// depth in a well-formed program.
type scopeWalk[T versionedValue] struct {
	start ScopedVersionedTableIF[T]
	seen  map[ScopedVersionedTableIF[T]]struct{}
}

func (w *scopeWalk[T]) parent(cur ScopedVersionedTableIF[T]) ScopedVersionedTableIF[T] {
	parent := cur.GetParent()
	if parent == nil {
		return nil
	}
	if w.seen == nil {
		if parent.GetScopeLevel() < cur.GetScopeLevel() {
			return parent
		}
		w.seen = make(map[ScopedVersionedTableIF[T]]struct{})
		for s := w.start; s != nil; s = s.GetParent() {
			key := s.GetThis()
			if _, visited := w.seen[key]; visited {
				break
			}
			w.seen[key] = struct{}{}
			if key == cur.GetThis() {
				break
			}
		}
	}
	key := parent.GetThis()
	if _, cycle := w.seen[key]; cycle {
		log.Errorf("cyclic scope parent at %q", cur.GetScopeName())
		return nil
	}
	w.seen[key] = struct{}{}
	return parent
}

func (v *ScopedVersionedTable[T]) GetHead() ScopedVersionedTableIF[T] {
	walk := scopeWalk[T]{start: v}
	head := walk.start
	for {
		parent := walk.parent(head)
		if parent == nil {
			return head
		}
		head = parent
	}
}

func (v *ScopedVersionedTable[T]) SetParent(parent ScopedVersionedTableIF[T]) {
	v._parent = parent
	// v.parentId = parent.GetPersistentId()
}

func (v *ScopedVersionedTable[T]) IsRoot() bool {
	return v._parent == nil && v.parentId <= 0
}

func (v *ScopedVersionedTable[T]) SetThis(scope ScopedVersionedTableIF[T]) {
	v.this = scope
}

func (v *ScopedVersionedTable[T]) GetThis() ScopedVersionedTableIF[T] {
	return v.this
}

func isZeroValue(i any) bool {
	if i == nil {
		return true
	}

	rv := reflect.ValueOf(i)
	if !rv.IsValid() {
		return true
	}
	return reflect.ValueOf(i).IsZero()
}

// ---------------- read

func (v *ScopedVersionedTable[T]) getLatestVersionInCurrentLexicalScope(name string) VersionedIF[T] {
	if v == nil {
		return nil
	}
	// linkMu covers the chain pointers. The ordered-map lock only covers
	// lookup of the *LinkNode and is released before Last walks it.
	v.linkMu.RLock()
	defer v.linkMu.RUnlock()
	return v.linkValues.Get(name)
}

func (v *ScopedVersionedTable[T]) getHeadVersionInCurrentLexicalScope(name string) VersionedIF[T] {
	if v == nil {
		return nil
	}
	v.linkMu.RLock()
	defer v.linkMu.RUnlock()
	return v.linkValues.GetHead(name)
}

func (v *ScopedVersionedTable[T]) getAllVersionInCurrentLexicalScope(name string) []VersionedIF[T] {
	if v == nil {
		return nil
	}
	v.linkMu.RLock()
	defer v.linkMu.RUnlock()
	return v.linkValues.GetAll(name)
}

func (scope *ScopedVersionedTable[T]) ReadVariableFromLinkSideEffect(name string) (VersionedIF[T], VersionedIF[T]) {
	// This is an exact lookup. Iteration snapshots the whole ordered map for
	// every returned side effect, creating quadratic work and allocation.
	if pair, ok := scope.linkSideEffect.Get(name); ok {
		return pair[0], pair[1]
	}
	return nil, nil
}

// Embedded scopes (including ScopeInstance) share the iterative path.
// A foreign implementation retains its own lookup contract.
type lexicalScope[T versionedValue] interface {
	lexicalTable() *ScopedVersionedTable[T]
}

func (scope *ScopedVersionedTable[T]) lexicalTable() *ScopedVersionedTable[T] { return scope }

func (scope *ScopedVersionedTable[T]) ReadVariable(name string, current ...bool) VersionedIF[T] {
	walk := scopeWalk[T]{start: scope}
	var spins []*ScopedVersionedTable[T]
	var ret VersionedIF[T]
	for s := walk.start; s != nil; s = walk.parent(s) {
		local, ok := s.(lexicalScope[T])
		if !ok {
			ret = s.ReadVariable(name, current...)
			break
		}
		table := local.lexicalTable()
		if table.spin {
			spins = append(spins, table)
		}
		ret = table.getLatestVersionInCurrentLexicalScope(name)
		if ret != nil || len(current) > 0 && current[0] {
			break
		}
	}
	// Recursive lookup used to create loop phis while unwinding. Replay
	// just the active loop scopes in the same outer-to-inner order.
	for i := len(spins) - 1; ret != nil && i >= 0; i-- {
		table := spins[i]
		origin := ret.GetScope()
		if origin == nil || table.Compare(origin) {
			continue
		}
		local := table.GetParent() == origin && ret.GetLocal()
		phi := table.CreateVariable(name, local)
		table.AssignVariable(phi, table.createEmptyPhi(name))
		table.linkIncomingPhi.Set(name, phi)
		ret = phi
	}
	return ret
}

// VisitLocalVersions enumerates all current-scope bindings in declaration
// order and each chain newest first. The visitor holds a read lock and
// must not re-enter or mutate the scope. Record changes for a later pass.
func (scope *ScopedVersionedTable[T]) VisitLocalVersions(visit func(VersionedIF[T], bool)) {
	if scope == nil || visit == nil {
		return
	}
	scope.linkMu.RLock()
	defer scope.linkMu.RUnlock()
	for _, name := range scope.linkValues.val.Keys() {
		if name == "" || name == "_" {
			continue
		}
		chain, ok := scope.linkValues.val.Get(name)
		if !ok || chain == nil {
			continue
		}
		for item := chain.last; item != nil; item = item.previous {
			visit(item.value, item == chain.last)
		}
	}
}

func (scope *ScopedVersionedTable[T]) GetAllVariables() []VersionedIF[T] {
	var ret []VersionedIF[T]
	if scope == nil {
		return ret
	}
	scope.linkMu.RLock()
	defer scope.linkMu.RUnlock()
	// linkMu keeps both the name index and version chains stable.
	keys := scope.linkValues.val.Keys()
	for _, name := range keys {
		if name == "" || name == "_" {
			continue
		}
		if ret == nil {
			ret = make([]VersionedIF[T], 0, len(keys))
		}
		ret = append(ret, scope.linkValues.Get(name))
	}
	return ret
}

// HasVariables is the allocation-free equivalent of len(GetAllVariables())>0.
func (scope *ScopedVersionedTable[T]) HasVariables() bool {
	if scope == nil {
		return false
	}
	scope.linkMu.RLock()
	defer scope.linkMu.RUnlock()
	for _, k := range scope.linkValues.val.Keys() {
		if k != "" && k != "_" {
			return true
		}
	}
	return false
}

func (scope *ScopedVersionedTable[T]) GetAllVariablesByName(name string, current ...bool) []VersionedIF[T] {
	if len(current) > 0 && current[0] {
		return scope.getAllVersionInCurrentLexicalScope(name)
	}
	var ret []VersionedIF[T]
	walk := scopeWalk[T]{start: scope}
	for s := walk.start; s != nil; s = walk.parent(s) {
		local, ok := s.(lexicalScope[T])
		if !ok {
			return append(ret, s.GetAllVariablesByName(name, current...)...)
		}
		ret = append(ret, local.lexicalTable().getAllVersionInCurrentLexicalScope(name)...)
	}
	return ret
}

func (scope *ScopedVersionedTable[T]) GetCurrentVariables(name string) []VersionedIF[T] {
	var ret []VersionedIF[T]

	if result := scope.getAllVersionInCurrentLexicalScope(name); result != nil {
		ret = append(result, ret...)
	}
	return ret
}

func (v *ScopedVersionedTable[T]) ReadValue(name string) (t T) {
	if ret := v.ReadVariable(name); ret != nil {
		return ret.GetValue()
	}
	return
}

// FindVariableByName visits newest first, then parents if current is false.
// Existing scope implementations can keep the snapshot API; built-in scopes
// supply the allocation-free traversal. Predicates must not mutate version links.
func FindVariableByName[T versionedValue](scope ScopedVersionedTableIF[T], name string, current bool, match func(VersionedIF[T]) bool) VersionedIF[T] {
	if finder, ok := scope.(interface {
		FindVariableByName(string, bool, func(VersionedIF[T]) bool) VersionedIF[T]
	}); ok {
		return finder.FindVariableByName(name, current, match)
	}
	for _, variable := range scope.GetAllVariablesByName(name, current) {
		if match(variable) {
			return variable
		}
	}
	return nil
}

func (scope *ScopedVersionedTable[T]) FindVariableByName(name string, current bool, match func(VersionedIF[T]) bool) VersionedIF[T] {
	walk := scopeWalk[T]{start: scope}
	for s := walk.start; s != nil; s = walk.parent(s) {
		local, ok := s.(lexicalScope[T])
		if !ok {
			return FindVariableByName(s, name, current, match)
		}
		table := local.lexicalTable()
		table.linkMu.RLock()
		ret := table.linkValues.Find(name, match)
		table.linkMu.RUnlock()
		if ret != nil || current {
			return ret
		}
	}
	return nil
}

// ---------------- create
func (v *ScopedVersionedTable[T]) CreateVariable(name string, isLocal bool) VersionedIF[T] {
	return v.newVar(name, isLocal)
}

// ---------------- Assign
func (scope *ScopedVersionedTable[T]) AssignVariable(variable VersionedIF[T], value T, updateLinks ...bool) {
	// assign
	err := variable.Assign(value)
	if err != nil {
		log.Warnf("BUG: variable.Assign error: %v", err)
		return
	}

	updata := true
	if len(updateLinks) > 0 {
		updata = updateLinks[0]
	}

	if updata {
		scope.linkMu.Lock()
		scope.linkValues.Append(variable.GetName(), variable)
		if scope.linkVariable == nil {
			scope.linkVariable = make(map[T]VersionedIF[T])
		}
		scope.linkVariable[value] = variable
		scope.linkMu.Unlock()
	}

	// capture variable
	if !variable.GetLocal() && !scope.IsRoot() {
		// skip capture only when the captured target is itself a local
		// version of this name in the current scope
		if scope.linkValues.HasLocalWithIndex(variable.GetName(), variable.GetCaptured().GetGlobalIndex()) {
			return
		}
		scope.tryRegisterCapturedVariable(variable.GetName(), variable)
	}
}

// UnlinkValue drops the reverse index from a value to its variable. The
// versioned value itself stays in the scope; only the strong map key is removed.
func (scope *ScopedVersionedTable[T]) UnlinkValue(value T) {
	if scope == nil || isZeroValue(value) {
		return
	}
	scope.linkMu.Lock()
	delete(scope.linkVariable, value)
	if len(scope.linkVariable) == 0 {
		// delete does not release the map buckets. An exported package
		// scope can outlive millions of persisted member assignments.
		scope.linkVariable = nil
	}
	scope.linkMu.Unlock()
}

// DropName removes one lexical name and every version under it. The
// caller has already detached the values that must stay reloadable by id.
func (scope *ScopedVersionedTable[T]) DropName(name string) {
	if scope == nil || name == "" {
		return
	}
	scope.linkMu.Lock()
	scope.linkValues.Delete(name)
	scope.linkMu.Unlock()
}

// DropNames releases settled names together under the scope lock. Deleting
// them one by one would copy the ordered key list at every interior removal.
// Preserve live version chains, declaration order and local capture indices.
func (scope *ScopedVersionedTable[T]) DropNames(names map[string]struct{}) {
	if scope == nil || len(names) == 0 {
		return
	}
	if len(names) == 1 {
		for name := range names {
			scope.DropName(name)
		}
		return
	}
	scope.linkMu.Lock()
	defer scope.linkMu.Unlock()
	scope.linkValues.dropNames(names)
}

// TrimSettledVersion unlinks one persisted ordinary version. The lexical head
// stays, so ReadVariable order does not change; callers that already hold the
// removed version keep its id and reload path.
func (scope *ScopedVersionedTable[T]) TrimSettledVersion(variable VersionedIF[T]) bool {
	if scope == nil || variable == nil {
		return false
	}
	name := variable.GetName()
	scope.linkMu.Lock()
	defer scope.linkMu.Unlock()
	if head := scope.linkValues.Get(name); head == variable {
		return false
	}
	ln, ok := scope.linkValues.val.Get(name)
	if !ok || ln == nil {
		return false
	}
	return ln.Remove(variable)
}

func (scope *ScopedVersionedTable[T]) GetVariableFromValue(value T) VersionedIF[T] {
	scope.linkMu.RLock()
	defer scope.linkMu.RUnlock()
	if res, ok := scope.linkVariable[value]; ok {
		return res
	}
	return nil
}

func (ps *ScopedVersionedTable[T]) ForEachCapturedVariable(handler VariableHandler[T]) {
	ps.linkCaptured.ForEach(func(name string, ver VersionedIF[T]) bool {
		handler(name, ver)
		return true
	})
}

func (ps *ScopedVersionedTable[T]) ForEachCapturedSideEffect(handler func(string, []VersionedIF[T])) {
	ps.linkSideEffect.ForEach(func(name string, ver []VersionedIF[T]) bool {
		handler(name, ver)
		return true
	})
}

func (scope *ScopedVersionedTable[T]) SetCapturedVariable(name string, ver VersionedIF[T]) {
	scope.linkCaptured.Set(name, ver)
}

func (scope *ScopedVersionedTable[T]) SetCapturedSideEffect(name string, ver, bind VersionedIF[T]) {
	scope.linkSideEffect.Set(name, []VersionedIF[T]{ver, bind})
}

func (scope *ScopedVersionedTable[T]) ChangeCapturedSideEffect(name string, ver VersionedIF[T]) {
	if vers, ok := scope.linkSideEffect.Get(name); ok {
		vers[0] = ver
	}
}

// CreateSymbolicVariable create a non-lexical and no named variable
// for example:
// for f() { // }
// the f()'s return value is a symbolic variable
// we can't trace its lexical name
// the symbol is not traced by some version.
// func (v *ScopedVersionedTable[T]) CreateSymbolicVariable(value T) VersionedIF[T] {
// 	verVar := v.newVar("", false)
// 	key := fmt.Sprintf("$%d$", verVar.GetGlobalIndex())
// 	table := omap.NewOrderedMap[string, VersionedIF[T]](map[string]VersionedIF[T]{})
// 	table.Add(verVar)
// 	v.values.Set(key, table)
// 	if !isZeroValue(value) {
// 		err := verVar.Assign(value)
// 		if err != nil {
// 			log.Errorf("assign failed: %s", err)
// 		}
// 	}
// 	return verVar
// }

// try register captured variable
// RegisterCapturedVariable records ver as a capture of name in this scope.
// Call it again after the free-value parameter exists: the first assignment
// of an outer variable runs before that parameter is installed, and the
// initial registration sees no parent and drops the branch from the phi.
func (v *ScopedVersionedTable[T]) RegisterCapturedVariable(ver VersionedIF[T]) {
	if utils.IsNil(v) || utils.IsNil(ver) {
		return
	}
	v.tryRegisterCapturedVariable(ver.GetName(), ver)
}

func (v *ScopedVersionedTable[T]) tryRegisterCapturedVariable(name string, ver VersionedIF[T]) {
	if v.IsRoot() {
		return
	}
	// get variable from parent
	parentVariable := v.GetParent().ReadVariable(name)
	if parentVariable == nil && !v.ForceCapture {
		return
	}
	if parentVariable != nil && ver.GetCaptured().GetGlobalIndex() == ver.GetGlobalIndex() {
		ver.SetCaptured(parentVariable)
	} else {
		// variable := v.GetParent().CreateVariable(name, false)
		// v.GetParent().AssignVariable(variable, ver.GetValue())
	}
	// mark original captured variable
	v.linkCaptured.Set(name, ver)
	//v.captured.Set(name, ver)
}

func (v *ScopedVersionedTable[T]) newVar(lexName string, local bool) VersionedIF[T] {
	global := v.offsetFetcher()
	varIns := v.newVersioned(
		global,
		lexName, local, v.GetThis(),
	)
	return varIns
}

// // RenameAssociated rename the associated variable, helpful for tracing the object
// // for example:
// //
// //	x = {}
// //	a = x
// //	a.b = 1
// //
// // trace:
// // x = {}
// // // (a.b -> x.b) = 1
// // func (v *ScopedVersionedTable[T]) RenameAssociated(globalIdLeft int, globalIdRight int) error {
// // 	if _, ok := v.table[globalIdLeft]; !ok {
// // 		return fmt.Errorf("can't find variable %d", globalIdLeft)
// // 	}
// // 	if _, ok := v.table[globalIdRight]; !ok {
// // 		return fmt.Errorf("can't find variable %d", globalIdRight)
// // 	}

// // 	left, right := v.table[globalIdLeft], v.table[globalIdRight]
// // 	left.origin = right
// // 	return nil
// // }

// // CreateStaticMemberCallVariable will need a trackable obj, and a trackable member access
// func (v *ScopedVersionedTable[T]) CreateStaticMemberCallVariable(obj int, member any, val T) (VersionedIF[T], error) {
// 	name, err := v.ConvertStaticMemberCallToLexicalName(obj, member)
// 	if err != nil {
// 		return nil, err
// 	}
// 	return v.writeVariable(name, val), nil
// }

// // CreateDynamicMemberCallVariable will need a trackable obj, and a trackable member access
// // member should be a variable
// func (v *ScopedVersionedTable[T]) CreateDynamicMemberCallVariable(obj int, member int, val T) (VersionedIF[T], error) {
// 	name, err := v.ConvertDynamicMemberCallToLexicalName(obj, member)
// 	if err != nil {
// 		return nil, err
// 	}
// 	return v.writeVariable(name, val), nil
// }

// // InCurrentLexicalScope check if the variable is in current lexical scope
// func (v *ScopedVersionedTable[T]) InCurrentLexicalScope(name string) bool {
// 	if _, ok := v.values.Get(name); ok {
// 		return true
// 	}
// 	return false
// }

// GetLatestVersionInCurrentLexicalScope get the latest version of the variable
// in current scope, not trace to parent scope

// // GetVersions get all versions of the variable
// // trace to parent scope if not found
// func (v *ScopedVersionedTable[T]) GetVersions(name string) []VersionedIF[T] {
// 	var vers []VersionedIF[T]
// 	var parent = v
// 	for parent != nil {
// 		if ret, ok := parent.values.Get(name); ok {
// 			vers = append(vers, ret.Values()...)
// 		}
// 		parent = parent.parent
// 	}
// 	return vers
// }

// // IsCapturedByCurrentScope check if the variable is captured by current scope
// // note: closure function and if/for or block scope will capture the variable
// // it's useful for trace the phi or mask
// // func (v *ScopedVersionedTable[T]) IsCapturedByCurrentScope(name string) bool {
// // 	if v.IsRoot() {
// // 		log.Warn("root scope can't capture any variable")
// // 		return false
// // 	}
// // 	return v.parent.ReadVariable(name) != nil
// // }

// // GetAllCapturedVariableNames get the captured variable
// func (v *ScopedVersionedTable[T]) GetAllCapturedVariableNames() []string {
// 	return v.captured.Keys()
// }

// use for up lever
func (s *ScopedVersionedTable[T]) GetScopeLevel() int {
	return s.level
}

// ScopeNames returns the lexical path starting at the innermost scope.
// This snapshot keeps no variable tables or parent links alive.
func ScopeNames[T versionedValue](scope ScopedVersionedTableIF[T]) []string {
	var names []string
	walk := scopeWalk[T]{start: scope}
	for cur := scope; cur != nil; cur = walk.parent(cur) {
		if name := cur.GetScopeName(); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// IsSubScope check if the scope is sub scope of the other
func (s *ScopedVersionedTable[T]) IsSameOrSubScope(other ScopedVersionedTableIF[T]) bool {
	if other == nil {
		return false
	}
	level := other.GetScopeLevel()
	walk := scopeWalk[T]{start: s}
	for cur := walk.start; cur != nil && cur.GetScopeLevel() >= level; cur = walk.parent(cur) {
		if cur.Compare(other) {
			return true
		}
	}
	return false
}

func (s *ScopedVersionedTable[T]) Compare(other ScopedVersionedTableIF[T]) bool {
	return other != nil && s.GetThis() == other.GetThis()
}

func (s *ScopedVersionedTable[T]) GetAllVariableNames() map[string]struct{} {
	return s.bindingNames(false)
}

// AllBindingNames includes internal member projections. A jump can bypass
// a field assignment without changing the containing object's variable.
func (s *ScopedVersionedTable[T]) AllBindingNames() map[string]struct{} {
	return s.bindingNames(true)
}

func (s *ScopedVersionedTable[T]) bindingNames(includeMembers bool) map[string]struct{} {
	names := make(map[string]struct{})
	walk := scopeWalk[T]{start: s}
	for cur := walk.start; cur != nil; cur = walk.parent(cur) {
		local, ok := cur.(lexicalScope[T])
		if !ok {
			for name := range cur.GetAllVariableNames() {
				names[name] = struct{}{}
			}
			break
		}
		table := local.lexicalTable()
		table.linkMu.RLock()
		table.linkValues.ForEach(func(name string, _ VersionedIF[T]) {
			if name != "" && name != "_" && (includeMembers || name[0] != '#') {
				names[name] = struct{}{}
			}
		})
		table.linkMu.RUnlock()
	}
	return names
}

func (s *ScopedVersionedTable[T]) SetExternInfo(key string, value any) {
	if s == nil {
		return
	}
	s.externInfo.Set(key, value)
}

func (s *ScopedVersionedTable[T]) GetExternInfo(key string) any {
	if s == nil {
		return nil
	}
	if v, ok := s.externInfo.Get(key); ok {
		return v
	}
	return nil
}

func (s *ScopedVersionedTable[T]) SetSpinReplaceFilter(filter func(T) bool) {
	if s == nil {
		return
	}
	s.spinReplaceFilter = filter
}

// VersionBoundary reserves a position in the same sequence as later bindings.
// A delayed control-flow edge can then look up the state at its source without
// copying the entire lexical environment or freezing unrelated shared scopes.
func (s *ScopedVersionedTable[T]) VersionBoundary() int { return s.offsetFetcher() }

// ReleaseDetachedBindings drops this scope's lexical links, never its
// parent's. Call only at the barrier after a completed, uncaptured function
// has detached its variables. A retained scope handle stays readable.
func (scope *ScopedVersionedTable[T]) ReleaseDetachedBindings() {
	if scope == nil {
		return
	}
	scope.linkMu.Lock()
	defer scope.linkMu.Unlock()
	if len(scope.linkVariable) > 0 {
		scope.linkVariable = make(map[T]VersionedIF[T])
	}
	if scope.linkValues.val.Len() > 0 {
		scope.linkValues = newLinkNodeMap[T](scope.linkValues.callBack)
	}
	if scope.linkCaptured.Len() > 0 {
		scope.linkCaptured = omap.NewEmptyOrderedMap[string, VersionedIF[T]]()
	}
	if scope.linkSideEffect.Len() > 0 {
		scope.linkSideEffect = omap.NewEmptyOrderedMap[string, []VersionedIF[T]]()
	}
	if scope.linkIncomingPhi.Len() > 0 {
		scope.linkIncomingPhi = omap.NewEmptyOrderedMap[string, VersionedIF[T]]()
	}
	scope.createEmptyPhi = nil
	if scope.externInfo != nil {
		scope.externInfo.Clear()
	}
}

package ssa

import (
	"fmt"
	"strings"

	"sync"
	"sync/atomic"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
)

type anInstruction struct {
	// The concrete owner lets a mutation requeue an instruction even after its
	// clean cache entry was released. This self-cycle is collectible by GC.
	persistState any
	// Queries can resolve these pointers concurrently after the instruction is loaded.
	fun   atomic.Pointer[Function]
	prog  *Program
	block atomic.Pointer[BasicBlock]
	R     *memedit.Range
	// scope *Scope

	name        string
	verboseName atomic.Pointer[string] // May be updated by a caller during a spill.
	id          int64

	// funcId and blockId are stored separately for lazy loading
	// to avoid expensive DB queries during instruction reconstruction
	funcId  int64
	blockId int64

	isAnnotation bool
	isExtern     atomic.Bool
	isFromDB     bool
	removed      atomic.Bool
	observed     atomic.Bool

	// Set by EmitDefer. The AOT compiler arms a stack slot at this program
	// point and runs the deferred instruction only when the slot is set.
	// An SSA value cannot record that the surrounding block actually ran:
	// a constant is folded, and the defer block does not see a phi for it.
	guard atomic.Pointer[deferGuard]

	// str               string
	// readableName      string
	// readableNameShort string
}

type deferGuard struct {
	block, after int64
}

var _ Instruction = (*anInstruction)(nil)

func (v *anInstruction) RefreshString() {
	inst := v.Self()
	if utils.IsNil(inst) {
		return
	}
	if op := inst.GetOpcode(); op == SSAOpcodeFunction || op == SSAOpcodeBasicBlock {
		// v.str = "[" + inst.GetOpcode().String() + "]" + inst.GetName()
	} else {
		// v.str = inst.String()
		// v.readableName = LineDisASM(inst)
	}

	// v.readableNameShort = LineShortDisASM(inst)
}

func (v *anInstruction) GetSourceCode() string {
	r := v.GetRange()
	if r == nil {
		return ""
	}
	return r.GetText()
}

func (v *anInstruction) GetSourceCodeContext(n int) string {
	r := v.GetRange()
	if r == nil {
		return ""
	}
	return r.GetTextContext(n)
}

// MarkDeferGuard records the block that executed the defer statement and the
// instruction already in that block after which the defer becomes active.
// afterInst is 0 when the defer is the first instruction of the block.
func (i *anInstruction) MarkDeferGuard(blockID, afterInst int64) {
	if i == nil || blockID <= 0 {
		return
	}
	i.guard.Store(&deferGuard{block: blockID, after: afterInst})
}

// DeferGuard reports where a deferred instruction was registered.
func (i *anInstruction) DeferGuard() (blockID, afterInst int64, ok bool) {
	if i != nil {
		if g := i.guard.Load(); g != nil {
			return g.block, g.after, true
		}
	}
	return 0, 0, false
}

func (i *anInstruction) IsUndefined() bool {
	return false
}

func (i *anInstruction) IsParameter() bool {
	return false
}

func (i *anInstruction) IsSideEffect() bool {
	return false
}

func (i *anInstruction) IsPhi() bool {
	return false
}

//go:noinline
func (i *anInstruction) IsBlock(name string) bool {
	if i.GetOpcode() == SSAOpcodeBasicBlock {
		return strings.HasPrefix(i.GetName(), name)
	}
	return false
}

// SelfDelete retires an unused placeholder when its lexical slot is filled.
// An earlier read may still refer to this version, even after the slot points
// at a different value. Shared owners and nested members also outlive a slot.
func (u *Undefined) SelfDelete() {
	if u.HasUsers() || u.IsObject() || len(u.snapshotOwnerPairs()) > 1 || u.Masked() {
		return
	}
	links := u.snapshotLinks()
	if len(links.pointer) > 0 || len(links.metadata) > 0 || len(links.occultation) > 0 {
		return
	}
	DeleteInst(u)
}

func (i *anInstruction) SelfDelete() {
	DeleteInst(i)
}

func (i *anInstruction) IsCFGEnterBlock() ([]Instruction, bool) {
	return nil, false
}

func (i *anInstruction) IsLazy() bool { return false }

func (i *anInstruction) IsFromDB() bool { return i.isFromDB }

func (i *anInstruction) SetIsFromDB(b bool) { i.isFromDB = b }

func (i *anInstruction) Self() Instruction {
	inst, _ := i.GetProgram().GetInstructionById(i.GetId())
	if !utils.IsNil(inst) {
		if inst.IsLazy() {
			return inst.Self()
		}
	}
	return inst
}

func (i *anInstruction) ReplaceValue(Value, Value) {
}

func (i *anInstruction) GetVerboseName() string {
	if i == nil {
		return ""
	}
	if owner := i.snapshotOwner(false); owner != nil {
		i = owner.getAnInstruction()
	}
	if name := i.verboseName.Load(); name != nil {
		return *name
	}
	if i.name != "" {
		return i.name
	}
	return ""
}

func (i *anInstruction) GetShortVerboseName() string {
	if i == nil {
		return ""
	}
	if i.name != "" {
		return i.name
	}
	return "t" + fmt.Sprint(i.GetId())
}

func (i *anInstruction) SetVerboseName(verbose string) {
	var name *string
	if verbose != "" {
		name = &verbose
	}
	// The old handle can outlive the writer. Publish its local change as
	// well as the canonical value used by other handles and the final row.
	i.verboseName.Store(name)
	if owner := i.snapshotOwner(true); owner != nil {
		if shared := owner.getAnInstruction(); shared != i {
			shared.verboseName.Store(name)
			i = shared
		}
	}
	i.markPersistenceDirty()
}

func newAnInstruction() anInstruction {
	return anInstruction{id: -1}
}

func NewInstruction() *anInstruction {
	return &anInstruction{
		id: -1,
	}
}

// ssa function and block
func (a *anInstruction) SetFunc(f *Function) {
	a.fun.Store(f)
	if f != nil {
		a.prog = f.GetProgram()
		a.setLocationIDs(f.GetId(), a.blockId)
	} else {
		a.setLocationIDs(0, a.blockId)
	}
	a.markPersistenceDirty()
}

func (a *anInstruction) setLocationIDs(funcID, blockID int64) {
	a.funcId = funcID
	if f := a.fun.Load(); f != nil && f.GetId() != funcID {
		a.fun.Store(nil)
	}
	a.blockId = blockID
	if block := a.block.Load(); block != nil && block.GetId() != blockID {
		a.block.Store(nil)
	}
}

func (a *anInstruction) resolveFunctionByID() *Function {
	if a.funcId <= 0 || a.prog == nil || a.prog.Cache == nil {
		return nil
	}
	if loaded := a.prog.Cache.GetInstruction(a.funcId); loaded != nil {
		if f, ok := ToFunction(loaded); ok {
			return f
		}
	}
	return nil
}

func (a *anInstruction) GetFunc() *Function {
	if f := a.fun.Load(); f != nil {
		return f
	}
	if f := a.resolveFunctionByID(); f != nil {
		a.fun.CompareAndSwap(nil, f)
		return f
	}
	return nil
}

// GetCachedFunc returns the cached function pointer without accessing the instruction cache.
// Used by shouldDelayInstructionEviction to avoid deadlock (cache mutex reentrance).
//
//go:noinline
func (a *anInstruction) GetCachedFunc() *Function {
	return a.fun.Load()
}

func (a *anInstruction) GetProgram() *Program {
	return a.prog
}

func (a *anInstruction) GetProgramName() string {
	if a.prog == nil {
		return ""
	}
	return a.prog.GetApplication().GetProgramName()
}

func (a *anInstruction) SetProgram(prog *Program) {
	a.prog = prog
}

func (a *anInstruction) SetIsAnnotation(b bool) {
	a.isAnnotation = b
	a.markPersistenceDirty()
}

func (v *anInstruction) IsSupportConstMethod() bool {
	config := v.GetProgram().Application.config
	if config == nil {
		log.Errorf("[BUG]SupportConstMethod config is not init")
		return false
	}
	return v.prog.config.isSupportConstMethod
}
func (a *anInstruction) IsAnnotation() bool {
	return a.isAnnotation
}

func (a *anInstruction) SetBlock(block *BasicBlock) {
	a.block.Store(block)
	if block != nil {
		a.setLocationIDs(a.funcId, block.GetId())
	} else {
		a.setLocationIDs(a.funcId, 0)
	}
	a.markPersistenceDirty()
}

func (a *anInstruction) resolveBlockByID() *BasicBlock {
	if a.blockId <= 0 || a.prog == nil || a.prog.Cache == nil {
		return nil
	}
	if loaded := a.prog.Cache.GetInstruction(a.blockId); loaded != nil {
		if block, ok := ToBasicBlock(loaded); ok {
			return block
		}
	}
	return nil
}

func (a *anInstruction) GetBlock() *BasicBlock {
	if block := a.block.Load(); block != nil {
		return block
	}
	if block := a.resolveBlockByID(); block != nil {
		a.block.CompareAndSwap(nil, block)
		return block
	}
	return nil
}

// source code position
func (c *anInstruction) GetRange() *memedit.Range {
	if c.R != nil {
		return c.R
	}
	return nil
}

func (c *anInstruction) SetRange(pos *memedit.Range) {
	c.R = pos
	c.markPersistenceDirty()
}

// func (c *anInstruction) SetRangeInit(editor *memedit.MemEditor) {
// 	if c.R == nil {
// 		fullRange := editor.GetFullRange()
// 		c.R = NewRange(editor, fullRange.GetStart(), fullRange.GetEnd())
// 	}
// }

func (c *anInstruction) IsExtern() bool { return c.isExtern.Load() }
func (c *anInstruction) SetExtern(b bool) {
	c.isExtern.Store(b)
	c.markPersistenceDirty()
}

// error logger
//
//go:noinline
func (c *anInstruction) NewError(kind ErrorKind, tag ErrorTag, msg string) {
	c.GetFunc().NewErrorWithPos(kind, tag, c.GetRange(), msg)
}

// symbol-table
// func (a *anInstruction) GetScope() *Scope  { return a.scope }
// func (a *anInstruction) SetScope(s *Scope) { a.scope = s }

// variable
func (a *anInstruction) SetName(v string) {
	if a == nil {
		return
	}
	a.name = v
	a.markPersistenceDirty()
}
func (a *anInstruction) GetName() string {
	if a == nil {
		return ""
	}
	return a.name
}

// id
func (a *anInstruction) SetId(id int64) { a.id = id }

func (a *anInstruction) GetId() int64 {
	if a == nil {
		return -1
	}
	return a.id
}

func (a *anInstruction) LineDisasm() string { return "" }

// opcode
func (a *anInstruction) GetOpcode() Opcode { return SSAOpcodeUnKnow } // cover by instruction

//go:noinline
func (a *anInstruction) String() string {
	this, ok := a.GetValueById(a.GetId())
	if !ok {
		return ""
	}
	return fmt.Sprintf("Instruction: %s %s", SSAOpcode2Name[this.GetOpcode()], this.GetName())
}

var _ Instruction = (*anInstruction)(nil)

type memberPairRecord struct {
	key    int64
	member int64
}

type ownerPairRecord struct {
	object int64
	key    int64
}

type anValue struct {
	// Own the base state in the same allocation. Values must not be copied
	// after use (relationsMu and atomic fields prohibit copying).
	anInstruction

	typId       int64
	relationsMu sync.Mutex
	userList    []int64
	// userSet mirrors userList once it grows past relationIndexBuildThreshold.
	// Shared member symbols accumulate one user per call site, so the linear
	// duplicate check in AddUser degenerates to O(n^2) on project-sized inputs.
	userSet map[int64]struct{}

	members *memberRelations
	owners  *ownerRelations

	variables atomic.Pointer[valueVariableMap] // ordered, usually one or two entries
	mask      atomic.Pointer[valueMaskMap]     // values hidden by a closure or scope change
	links     *valueLinks                      // protected by relationsMu

	// capturedByClosure is set while compiling, when this value is the
	// current value of a variable a nested function captures. Const folding
	// reads it so a later callback can still update the variable. It is also
	// tracked by register in a DB writer while units are being compiled.
	capturedByClosure atomic.Bool

	lazySaveType func()
}

var defaultAnyType = CreateAnyType()

// initValue initializes an inline-embedded anValue in-place without an extra
// heap allocation or lock copy.
func (n *anValue) initValue() {
	n.anInstruction.id = -1
	n.anInstruction.persistState = defaultAnyType
	n.typId = defaultAnyType.GetId()
}

func NewValue() *anValue {
	ret := &anValue{}
	ret.initValue()
	return ret
}

func (n *anValue) String() string { return "" }

// for Value : type
func (n *anValue) GetType() Type {
	if n == nil {
		log.Errorf("BUG in *anValue.GetType(), the *anValue is nil!")
		return CreateAnyType()
	}
	if n.typId <= 0 {
		n.typId = defaultAnyType.GetId()
		return defaultAnyType
	}
	if typ := n.lookupTypeById(n.typId); !utils.IsNil(typ) {
		return typ
	}
	return defaultAnyType
}

func (n *anValue) SetLazySaveType(lazySaveType func()) {
	n.lazySaveType = lazySaveType
}

//go:noinline
func (n *anValue) LazySaveType() {
	if pendingType, ok := n.persistState.(Type); ok {
		if cache := n.getProgramCache(); cache != nil {
			cache.rememberType(pendingType)
			n.typId = pendingType.GetId()
			n.persistState = nil
		}
	}
	if n.lazySaveType != nil {
		work := n.lazySaveType
		// Construction-only closures must not keep old type graphs alive.
		n.lazySaveType = nil
		work()
	}
}

// SetTypeExact stores typ without instantiating a class. Blueprint.Apply builds
// an instance and can replace the type; a zero or unresolved value must keep
// the declaration identity it was given.
func (n *anValue) SetTypeExact(typ Type) {
	if n == nil || typ == nil {
		return
	}
	n.typId = n.cacheType(typ)
	n.markPersistenceDirty()
}

//go:noinline
func (n *anValue) SetType(typ Type) {
	defer n.markPersistenceDirty()
	if typ == nil {
		return
	}

	if n.IsFromDB() {
		n.typId = n.cacheType(typ)
		return
	}

	value, ok := n.GetValueById(n.GetId())
	if !ok {
		n.typId = n.cacheType(typ)
		return
	}
	saveTypeWithValue(value, typ)

	switch t := typ.(type) {
	case *Blueprint:
		typ = t.Apply(value)
	case *FunctionType:
		// keep typ
		this := value
		if this == nil {
			return
		}
		if fun := t.This; fun != nil {
			Point(this, fun)
		}
		for _, f := range t.AnnotationFunc {
			f(this)
		}

	default:
	}
	n.typId = n.cacheType(typ)
}

func (n *anValue) cacheType(typ Type) int64 {
	if typ == nil {
		return 0
	}
	if cache := n.getProgramCache(); cache != nil {
		cache.rememberType(typ)
		if _, pending := n.persistState.(Type); pending {
			n.persistState = nil
		}
	} else {
		// Defer the type itself without allocating a closure per SSA value.
		n.persistState = typ
	}
	return typ.GetId()
}

func (n *anValue) lookupTypeById(id int64) Type {
	cache := n.getProgramCache()
	if cache != nil {
		if typ, ok := cache.getType(id); ok && !utils.IsNil(typ) {
			return typ
		}
	}
	return nil
}

func (n *anValue) getProgramCache() *ProgramCache {
	if n == nil {
		return nil
	}
	if prog := n.GetProgram(); prog != nil {
		return prog.Cache
	}
	return nil
}

// loadOrInit publishes a zero-value store once. The pointer is never cleared.
// Read-only queries need only Load, including during concurrent first writes.
func loadOrInit[T any](slot *atomic.Pointer[T]) *T {
	if current := slot.Load(); current != nil {
		return current
	}
	store := new(T)
	if slot.CompareAndSwap(nil, store) {
		return store
	}
	return slot.Load()
}

func (a *anValue) getVariablesMap(create ...bool) *valueVariableMap {
	if len(create) > 0 && create[0] {
		return loadOrInit(&a.variables)
	}
	return a.variables.Load()
}

//go:noinline
func (a *anValue) GetVariable(name string) *Variable {
	variablesMap := a.getVariablesMap()
	if variablesMap != nil {
		if ret, ok := variablesMap.Get(name); ok {
			return ret
		}
	}
	if a.IsFromDB() {
		programName := ""
		prog := a.GetProgram()
		if prog != nil {
			programName = prog.GetProgramName()
		}
		v := newDatabaseVariable(a.getProgramCache(), a.GetId(), name, programName)
		RestoreVariableFinish(v)
		a.AddVariable(v)
		return v
	}
	return nil
}

func (a *anValue) GetLastVariable() *Variable {
	variablesMap := a.getVariablesMap()
	if variablesMap == nil {
		return nil
	}
	return variablesMap.Last()
}

func (a *anValue) GetAllVariables() map[string]*Variable {
	variablesMap := a.getVariablesMap()
	if variablesMap == nil {
		return make(map[string]*Variable)
	}
	return variablesMap.AsMap()
}

//go:noinline
func (a *anValue) AddVariable(v *Variable) {
	if v != nil {
		a.attachVariable(v.GetName(), v, nil)
	}
	a.markPersistenceDirty()
}

// Variable snapshots can outlive the lock during serialization and query.
// An append touches only the unpublished tail. Rebinding an existing name
// also moves it to the end, so clone both published prefixes first.
func (a *anValue) attachVariable(name string, v *Variable, phi *Phi) {
	a.relationsMu.Lock()
	defer a.relationsMu.Unlock()
	prev := a.variables.Load()
	next := &valueVariableMap{}
	if old, ok := prev.Get(name); ok {
		if old == v {
			return
		}
		if phi != nil && phi.pending != nil && old != nil {
			phi.pending.earlier = append(phi.pending.earlier, old)
		}
		next.keys = append([]string(nil), prev.keys...)
		next.vars = append([]*Variable(nil), prev.vars...)
		next.Set(name, v)
		next.BringToLast(name)
	} else {
		if prev != nil {
			*next = *prev
		}
		next.keys = append(next.keys, name)
		next.vars = append(next.vars, v)
	}
	a.variables.Store(next)
}

func (i *anValue) getMaskMap(create ...bool) *valueMaskMap {
	i = i.relationOwner(false)
	if len(create) > 0 && create[0] {
		return loadOrInit(&i.mask)
	}
	return i.mask.Load()
}

func (i *anValue) AddMask(v Value) {
	i = i.relationOwner(true)
	v = liveOperand(v)
	i.attachMask(v.GetId())
	rememberFoldMetadata(v, i.GetId())
	i.markPersistenceDirty()
}

// As with variables, readers keep a stable prefix after publication.
// Masks are insertion ordered and each ID is its own value.
func (i *anValue) attachMask(id int64) {
	i.relationsMu.Lock()
	defer i.relationsMu.Unlock()
	next := &valueMaskMap{}
	if m := i.mask.Load(); m != nil {
		for _, key := range m.keys {
			if key == id {
				return
			}
		}
		*next = *m
	}
	next.keys = append(next.keys, id)
	next.vals = append(next.vals, id)
	i.mask.Store(next)
}

func (i *anValue) GetMask() []Value {
	maskMap := i.getMaskMap()
	if maskMap == nil {
		return nil
	}
	return i.GetValuesByIDs(maskMap.Values())
}

func (i *anValue) Masked() bool {
	maskMap := i.getMaskMap()
	if maskMap == nil {
		return false
	}
	return maskMap.Len() != 0
}

// Most values have none of these edges. Keep the slice headers and
// reference together on the first edge, outside the common value layout.
type valueLinks struct {
	metadata    []int64
	folded      Value
	pointer     []int64
	reference   int64
	occultation []int64
}

func (i *anValue) linksLocked() *valueLinks {
	if i.links == nil {
		i.links = new(valueLinks)
	}
	return i.links
}

// Published slice prefixes are immutable. Writers append under relationsMu,
// so readers can resolve IDs after releasing the lock.
func (i *anValue) snapshotLinks() valueLinks {
	i = i.relationOwner(false)
	i.relationsMu.Lock()
	defer i.relationsMu.Unlock()
	if i.links == nil {
		return valueLinks{}
	}
	return *i.links
}

func (i *anValue) SetReference(v Value) {
	i = i.relationOwner(true)
	id := v.GetId()
	i.relationsMu.Lock()
	i.linksLocked().reference = id
	i.relationsMu.Unlock()
	i.markPersistenceDirty()
}

func (i *anValue) GetReference() Value {
	ref, _ := i.GetValueById(i.snapshotLinks().reference)
	return ref
}

func (i *anValue) AddPointer(v Value) {
	i = i.relationOwner(true)
	id := v.GetId()
	i.relationsMu.Lock()
	links := i.linksLocked()
	links.pointer = append(links.pointer, id)
	i.relationsMu.Unlock()
	i.markPersistenceDirty()
}

func (i *anValue) GetPointer() Values {
	return i.GetValuesByIDs(i.snapshotLinks().pointer)
}

func (i *anValue) AddOccultation(p Value) {
	i = i.relationOwner(true)
	id := p.GetId()
	i.relationsMu.Lock()
	links := i.linksLocked()
	links.occultation = append(links.occultation, id)
	i.relationsMu.Unlock()
	i.markPersistenceDirty()
}

func (i *anValue) GetOccultation() []Value {
	return i.GetValuesByIDs(i.snapshotLinks().occultation)
}

// flatOccultationMaxValues bounds one FlatOccultation walk. The walk follows
// phi members transitively, so a cycle of phis (a loop variable that points
// back at itself) used to recurse until the heap ran out: on the php-src
// program (4.6M instructions) the KeyMatch search path spent 2.1 GB in the
// walk and was OOM-killed at 21 GB. The bound is per call and counts visited
// values, not returned ones, so repeated traversal of one phi still costs one
// slot.
const flatOccultationMaxValues = 4096

//go:noinline
func (i *anValue) FlatOccultation() []Value {
	var ret []Value
	var handler func(i *anValue)
	// visited stops the walk from following a phi cycle; budget stops shapes
	// that only add new phis, where the transitive closure would be huge.
	visited := make(map[int64]struct{}, 8)
	handler = func(i *anValue) {
		for _, id := range i.snapshotLinks().occultation {
			if _, ok := visited[id]; ok {
				continue
			}
			if len(visited) >= flatOccultationMaxValues {
				return
			}
			visited[id] = struct{}{}
			v, ok := i.GetValueById(id)
			if !ok {
				continue
			}
			ret = append(ret, v)
			if p, ok := ToPhi(v); ok {
				handler(&p.anValue)
			}
		}
	}
	handler(i)

	return ret
}

func (i *anValue) getAnValue() *anValue {
	return i
}

func (i *anInstruction) getAnInstruction() *anInstruction {
	return i
}

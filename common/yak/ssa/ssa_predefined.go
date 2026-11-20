package ssa

import (
	"fmt"
	"strings"

	"sync"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/utils/omap"
)

type anInstruction struct {
	// The concrete owner lets a mutation requeue an instruction even after its
	// clean cache entry was released. This self-cycle is collectible by GC.
	persistState any
	fun          *Function
	prog         *Program
	block        *BasicBlock
	R            *memedit.Range
	// scope *Scope

	name        string
	verboseName string // verbose name for output or debug or tag
	id          int64

	// funcId and blockId are stored separately for lazy loading
	// to avoid expensive DB queries during instruction reconstruction
	funcId  int64
	blockId int64

	isAnnotation bool
	isExtern     bool
	isFromDB     bool

	// Set by EmitDefer. The AOT compiler arms a stack slot at this program
	// point and runs the deferred instruction only when the slot is set.
	// An SSA value cannot record that the surrounding block actually ran:
	// a constant is folded, and the defer block does not see a phi for it.
	deferGuarded    bool
	deferGuardBlock int64
	deferGuardAfter int64

	// str               string
	// readableName      string
	// readableNameShort string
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

//go:noinline
func (v *anInstruction) GetSourceCode() string {
	r := v.GetRange()
	if r == nil {
		return ""
	}
	return r.GetText()
}

//go:noinline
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
	i.deferGuarded = true
	i.deferGuardBlock = blockID
	i.deferGuardAfter = afterInst
}

// DeferGuard reports where a deferred instruction was registered.
func (i *anInstruction) DeferGuard() (blockID, afterInst int64, ok bool) {
	if i == nil || !i.deferGuarded || i.deferGuardBlock <= 0 {
		return 0, 0, false
	}
	return i.deferGuardBlock, i.deferGuardAfter, true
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

//go:noinline
func (i *anInstruction) SelfDelete() {
	DeleteInst(i)
}

func (i *anInstruction) IsCFGEnterBlock() ([]Instruction, bool) {
	return nil, false
}

func (i *anInstruction) IsLazy() bool { return false }

func (i *anInstruction) IsFromDB() bool { return i.isFromDB }

func (i *anInstruction) SetIsFromDB(b bool) { i.isFromDB = b }

//go:noinline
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

//go:noinline
func (i *anInstruction) GetVerboseName() string {
	if i == nil {
		return ""
	}
	if i.verboseName != "" {
		return i.verboseName
	}
	if i.name != "" {
		return i.name
	}
	return ""
}

//go:noinline
func (i *anInstruction) GetShortVerboseName() string {
	if i == nil {
		return ""
	}
	if i.name != "" {
		return i.name
	}
	return "t" + fmt.Sprint(i.GetId())
}

//go:noinline
func (i *anInstruction) SetVerboseName(verbose string) {
	i.verboseName = verbose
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
//
//go:noinline
func (a *anInstruction) SetFunc(f *Function) {
	a.fun = f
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
	if a.fun != nil && a.fun.GetId() != funcID {
		a.fun = nil
	}
	a.blockId = blockID
	if a.block != nil && a.block.GetId() != blockID {
		a.block = nil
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
	// Fast path: if we already have the function pointer, return it
	if a.fun != nil {
		f, ok := ToFunction(a.fun)
		if ok {
			return f
		}
	}
	if f := a.resolveFunctionByID(); f != nil {
		a.fun = f
		return f
	}
	return nil
}

// GetCachedFunc returns the cached function pointer without accessing the instruction cache.
// Used by shouldDelayInstructionEviction to avoid deadlock (cache mutex reentrance).
//
//go:noinline
func (a *anInstruction) GetCachedFunc() *Function {
	if a.fun == nil {
		return nil
	}
	f, _ := ToFunction(a.fun)
	return f
}

func (a *anInstruction) GetProgram() *Program {
	return a.prog
}

//go:noinline
func (a *anInstruction) GetProgramName() string {
	if a.prog == nil {
		return ""
	}
	return a.prog.GetApplication().GetProgramName()
}

func (a *anInstruction) SetProgram(prog *Program) {
	a.prog = prog
}

//go:noinline
func (a *anInstruction) SetIsAnnotation(b bool) {
	a.isAnnotation = b
	a.markPersistenceDirty()
}

//go:noinline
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

//go:noinline
func (a *anInstruction) SetBlock(block *BasicBlock) {
	a.block = block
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
	// Fast path: if we already have the block pointer, return it
	if a.block != nil {
		if block, ok := ToBasicBlock(a.block); ok {
			return block
		}
		log.Warnf("GetBlock: block is not a BasicBlock but: %v", a.block)
		return nil
	}
	if block := a.resolveBlockByID(); block != nil {
		a.block = block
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

//go:noinline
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

func (c *anInstruction) IsExtern() bool { return c.isExtern }
func (c *anInstruction) SetExtern(b bool) {
	c.isExtern = b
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
//
//go:noinline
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
	// after use (relationsMu and sync.Once fields already prohibit copying).
	anInstruction

	typId       int64
	relationsMu sync.Mutex
	userList    []int64

	memberPairs []memberPairRecord
	ownerPairs  []ownerPairRecord

	variables     *omap.OrderedMap[string, *Variable] // map[string]*Variable
	variablesOnce sync.Once

	// mask is a map, key is variable name, value is variable value
	// it record the variable is masked by closure function or some scope changed
	mask     *omap.OrderedMap[int64, int64]
	maskOnce sync.Once

	pointer   []int64 // the pointer is point to this value
	reference int64   // the value is pointed by this value

	occultation []int64

	// capturedByClosure is set while compiling, when this value is the
	// current value of a variable a nested function captures. Const folding
	// reads it so a later callback can still update the variable. It is not
	// stored: folding happens before the instruction is saved.
	capturedByClosure bool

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

//go:noinline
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
//
//go:noinline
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

func (a *anValue) getVariablesMap(create ...bool) *omap.OrderedMap[string, *Variable] {
	shouldCreate := false
	if len(create) > 0 {
		shouldCreate = create[0]
	}
	if a.variables == nil && shouldCreate {
		a.variablesOnce.Do(func() {
			a.variables = omap.NewOrderedMap(map[string]*Variable{})
		})
	}
	return a.variables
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
		if prog := a.GetProgram(); prog != nil {
			programName = prog.GetProgramName()
		}
		v := GetVariableFromDB(a.GetId(), name, programName)
		RestoreVariableFinish(v)
		a.AddVariable(v)
		return v
	}
	return nil
}

//go:noinline
func (a *anValue) GetLastVariable() *Variable {
	variablesMap := a.getVariablesMap()
	if variablesMap == nil {
		return nil
	}
	_, v, _ := omap.Last(variablesMap)
	return v
}

//go:noinline
func (a *anValue) GetAllVariables() map[string]*Variable {
	variablesMap := a.getVariablesMap()
	if variablesMap == nil {
		return make(map[string]*Variable)
	}
	return omap.GetMap(variablesMap)
}

//go:noinline
func (a *anValue) AddVariable(v *Variable) {
	if v == nil {
		a.markPersistenceDirty()
		return
	}
	name := v.GetName()
	m := a.getVariablesMap(true)
	if existing, ok := m.Get(name); ok {
		if existing == v {
			a.markPersistenceDirty()
			return
		}
		m.Set(name, v)
		omap.BringKeyToLastOne(m, name)
		a.markPersistenceDirty()
		return
	}
	m.Set(name, v)
	a.markPersistenceDirty()
}

func (i *anValue) getMaskMap(create ...bool) *omap.OrderedMap[int64, int64] {
	shouldCreate := false
	if len(create) > 0 {
		shouldCreate = create[0]
	}
	if i.mask == nil && shouldCreate {
		i.maskOnce.Do(func() {
			i.mask = omap.NewOrderedMap(map[int64]int64{})
		})
	}
	return i.mask
}

//go:noinline
func (i *anValue) AddMask(v Value) {
	id := v.GetId()
	i.getMaskMap(true).Set(id, id)
	i.markPersistenceDirty()
}

//go:noinline
func (i *anValue) GetMask() []Value {
	maskMap := i.getMaskMap()
	if maskMap == nil {
		return nil
	}
	return i.GetValuesByIDs(maskMap.Values())
}

//go:noinline
func (i *anValue) Masked() bool {
	maskMap := i.getMaskMap()
	if maskMap == nil {
		return false
	}
	return maskMap.Len() != 0
}

//go:noinline
func (i *anValue) SetReference(v Value) {
	i.reference = v.GetId()
	i.markPersistenceDirty()
}

//go:noinline
func (i *anValue) GetReference() Value {
	ref, _ := i.GetValueById(i.reference)
	return ref
}

//go:noinline
func (i *anValue) AddPointer(v Value) {
	i.pointer = append(i.pointer, v.GetId())
	i.markPersistenceDirty()
}

//go:noinline
func (i *anValue) GetPointer() Values {
	return i.GetValuesByIDs(i.pointer)
}

//go:noinline
func (i *anValue) AddOccultation(p Value) {
	i.occultation = append(i.occultation, p.GetId())
	i.markPersistenceDirty()
}

//go:noinline
func (i *anValue) GetOccultation() []Value {
	return i.GetValuesByIDs(i.occultation)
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
		for _, id := range i.occultation {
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
				handler(p.anValue)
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

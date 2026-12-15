package php2ssa

import (
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type phpArrayKey int64

type slotKey struct {
	owner int64
	key   string
}
type phpSlot struct{ owner, key ssa.Value }
type referenceCell struct {
	name    string
	aliases map[string]struct{}
	members []phpSlot
}
type arrayReferences struct {
	slots    map[slotKey]*referenceCell
	position map[slotKey]int
	names    map[string]*referenceCell
}

// References belong to a lexical function. Keep cells on the
// frontend builder so their SSA values can be released after building.
func (y *builder) refs(create bool) *arrayReferences {
	if y == nil || y.FunctionBuilder == nil || y.Function == nil {
		return nil
	}
	if r := y.arrayRefs[y.Function]; r != nil || !create {
		return r
	}
	if y.arrayRefs == nil {
		y.arrayRefs = make(map[*ssa.Function]*arrayReferences)
	}
	r := &arrayReferences{position: make(map[slotKey]int), slots: make(map[slotKey]*referenceCell), names: make(map[string]*referenceCell)}
	y.arrayRefs[y.Function] = r
	return r
}

func phpSlotKey(owner, key ssa.Value) (slotKey, bool) {
	if utils.IsNil(owner) || utils.IsNil(key) {
		return slotKey{}, false
	}
	if _, ok := ssa.ToConstInst(key); !ok {
		return slotKey{}, false
	}
	return slotKey{owner.GetId(), ssa.GetKeyString(key)}, true
}

func (y *builder) sharedCell(owner, key ssa.Value) *referenceCell {
	r := y.refs(false)
	if r == nil {
		return nil
	}
	k, ok := phpSlotKey(owner, key)
	if !ok {
		return nil
	}
	return r.slots[k]
}

// Every local spelling points directly to a cell. One spelling owns the SSA
// variable. Rebinding or unsetting that spelling must preserve the old value
// for the remaining locals and any aliased array elements or properties.
func (y *builder) localCell(name string) *referenceCell {
	r := y.refs(true)
	if r == nil || name == "" {
		return nil
	}
	if c := r.names[name]; c != nil {
		return c
	}
	cell := &referenceCell{name: name}
	r.names[name] = cell
	return cell
}

func (y *builder) resolveReferenceAlias(name string) string {
	if r := y.refs(false); r != nil {
		if c := r.names[name]; c != nil && c.name != "" {
			return c.name
		}
	}
	return name
}

func (y *builder) detachName(name string) {
	r := y.refs(false)
	if r == nil {
		return
	}
	cell := r.names[name]
	if cell == nil {
		return
	}
	delete(r.names, name)
	if cell.name != name {
		delete(cell.aliases, name)
		return
	}
	cell.name = ""
	for alias := range cell.aliases {
		if cell.name == "" || alias < cell.name {
			cell.name = alias
		}
	}
	if cell.name != "" {
		delete(cell.aliases, cell.name)
		if v := y.ReadValue(name); !utils.IsNil(v) {
			y.AssignVariable(y.CreateVariable(cell.name), v)
		}
	}
}

func (y *builder) bindName(name string, cell *referenceCell) {
	r := y.refs(true)
	if r == nil || name == "" || r.names[name] == cell {
		return
	}
	y.detachName(name)
	if cell == nil {
		return
	}
	r.names[name] = cell
	if cell.name == "" {
		cell.name = name
		return
	}
	if cell.aliases == nil {
		cell.aliases = make(map[string]struct{})
	}
	cell.aliases[name] = struct{}{}
}

func (y *builder) shareSlot(owner, key ssa.Value, name string) {
	if k, ok := phpSlotKey(owner, key); ok && name != "" {
		y.attachCell(owner, key, k, y.localCell(name))
	}
}

func (r *arrayReferences) detachSlot(k slotKey) {
	cell := r.slots[k]
	if cell == nil {
		return
	}
	i := r.position[k]
	last := len(cell.members) - 1
	if i != last {
		member := cell.members[last]
		cell.members[i] = member
		moved, _ := phpSlotKey(member.owner, member.key)
		r.position[moved] = i
	}
	cell.members[last] = phpSlot{}
	cell.members = cell.members[:last]
	delete(r.slots, k)
	delete(r.position, k)
}

func (y *builder) attachCell(owner, key ssa.Value, k slotKey, cell *referenceCell) {
	r := y.refs(cell != nil)
	if r == nil || r.slots[k] == cell {
		return
	}
	r.detachSlot(k)
	if cell == nil {
		return
	}
	r.slots[k] = cell
	r.position[k] = len(cell.members)
	cell.members = append(cell.members, phpSlot{owner, key})
}

func (y *builder) assignPHPValue(left *ssa.Variable, value ssa.Value) {
	if left == nil || utils.IsNil(value) {
		return
	}
	y.AssignVariable(left, value)
	r := y.refs(false)
	if r == nil {
		return
	}
	var cell *referenceCell
	var old slotKey
	if left.IsMemberCall() {
		obj, key := left.GetMemberCall()
		old, _ = phpSlotKey(obj, key)
		cell = r.slots[old]
	} else {
		cell = r.names[left.GetName()]
	}
	y.updateSharedCell(cell, old, value)
}

func (y *builder) updateSharedCell(cell *referenceCell, old slotKey, value ssa.Value) {
	r := y.refs(false)
	if cell == nil || r == nil {
		return
	}
	if old.owner > 0 && cell.name != "" {
		y.AssignVariable(y.CreateVariable(cell.name), value)
	}
	var budget ssa.AggregateCopyBudget
	if !budget.Reserve(y.FunctionBuilder, len(cell.members)) {
		return
	}
	for _, member := range cell.members {
		k, _ := phpSlotKey(member.owner, member.key)
		if k == old || r.slots[k] != cell {
			continue
		}
		y.AssignVariable(y.CreateMemberCallVariable(member.owner, member.key), value)
	}
}

func (y *builder) freshArray() *ssa.Make {
	arr := y.EmitEmptyContainer()
	if arr != nil {
		// PHP arrays are ordered maps, even when the current keys are consecutive.
		arr.SetTypeExact(ssa.NewMapType(ssa.CreateAnyType(), ssa.CreateAnyType()))
		y.GetProgram().AnalysisCache.Store(phpArrayKey(arr.GetId()), struct{}{})
	}
	return arr
}

func (y *builder) copyArray(v ssa.Value) ssa.Value {
	if !y.isArray(v) {
		return v
	}
	dst := y.freshArray()
	if dst == nil {
		return v
	}
	y.copyCloneFields(dst, v)
	return dst
}

// PHP copies arrays, but a referenced element still denotes the same
// cell after the copy. Publish writes to that cell at this call only.
func (y *builder) applyArrayCall(c *ssa.Call, fn *ssa.Function, args []ssa.Value) {
	if c == nil || fn == nil || !fn.IsFinished() {
		return
	}
	if y.refs(false) != nil {
		var budget ssa.AggregateCopyBudget
		for _, a := range args {
			if !y.isArray(a) {
				continue
			}
			fields := ssa.GetLastWinsMemberPairs(a)
			if !budget.Reserve(y.FunctionBuilder, len(fields)) {
				return
			}
			for _, p := range fields {
				se, ok := ssa.ToSideEffect(p.Member)
				if !ok || se.CallSite != c.GetId() {
					continue
				}
				key, ok := phpSlotKey(a, p.Key)
				if !ok {
					continue
				}
				if cell := y.sharedCell(a, p.Key); cell != nil {
					y.updateSharedCell(cell, key, p.Member)
				}
			}
		}
	}
	// A returned formal observes its state after the callee's writes.
	// Snapshot the value, preserving references but isolating later stores.
	if len(fn.Return) != 1 {
		return
	}
	p, ok := ssa.ToParameter(fn.CommonReturnValue())
	if !ok || p.GetFunc() != fn || p.IsFreeValue {
		return
	}
	i := p.FormalParameterIndex
	if i < 0 || i >= len(args) || !y.isArray(args[i]) {
		return
	}
	a := args[i]
	c.BindInput(ssa.ProjectedReceiverBinding, a)
	c.SetTypeExact(a.GetType())
	y.GetProgram().AnalysisCache.Store(phpArrayKey(c.GetId()), struct{}{})
	y.copyCloneFields(c, a)
}

func (y *builder) isArray(v ssa.Value) bool {
	if utils.IsNil(v) || (v.GetOpcode() != ssa.SSAOpcodeMake && v.GetOpcode() != ssa.SSAOpcodeCall) || v.GetProgram() == nil {
		return false
	}
	_, ok := v.GetProgram().AnalysisCache.Load(phpArrayKey(v.GetId()))
	return ok
}

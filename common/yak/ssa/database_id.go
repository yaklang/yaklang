package ssa

import (
	"strings"
)

func (p *Program) DeleteInstruction(inst Instruction) {
	if p == nil || p.Cache == nil || inst == nil {
		return
	}
	// An index, source range or memory fact can reach storage even if the
	// placeholder itself never does. Remember IDs, not instruction handles.
	if store := p.Cache.instructions; store != nil && inst.GetId() > 0 && store.mode != ProgramCacheDBRead {
		var target int64
		if v, ok := inst.(Value); ok {
			if a := v.getAnValue(); a != nil && a.removed.Load() {
				if dest := a.snapshotLinks().folded; dest != nil {
					target = dest.GetId()
				}
			}
		}
		store.removedIDs.remember(inst.GetId(), target)
	}
	p.Cache.DeleteInstruction(inst)

	if assignable, ok := inst.(AssignAble); ok {
		for name := range assignable.GetAllVariables() {
			p.Cache.RemoveVariable(name, inst)
		}
	}
}

// set virtual register, and this virtual-register will be instruction-id and set to the instruction
func (p *Program) SetVirtualRegister(i Instruction) {
	if p == nil {
		return
	}
	if v, ok := ToValue(i); ok {
		v.LazySaveType()
	}
	p.Cache.SetInstruction(i)
	i.RefreshString()
}

func (p *Program) GetInstructionById(id int64) (Instruction, bool) {
	if p == nil {
		return nil, false
	}
	inst := p.Cache.GetInstruction(id)
	return inst, inst != nil
}

func (p *Program) AddConstInstruction(instruction Instruction) {
	if p == nil {
		return
	}
	p.Cache.AddConst(instruction)
}
func (p *Program) SetInstructionWithName(name string, i Instruction) {
	if p == nil {
		return
	}
	p.Cache.AddVariable(name, i)
	if !strings.Contains(name, ".") {
		i.SetVerboseName(name)
	}
}

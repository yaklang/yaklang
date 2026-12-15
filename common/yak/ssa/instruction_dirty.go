package ssa

// Mutations publish the concrete instruction, rather than looking it up by ID:
// a completed unit may already have released its clean resident cache entry.
//
//go:noinline
func (a *anInstruction) bindPersistenceInstruction(inst Instruction) {
	// Reuse the construction-only pending-type slot for the concrete owner.
	// Binding happens before publishing the instruction in the cache.
	if _, bound := a.persistState.(Instruction); !bound {
		a.persistState = inst
	} else {
		// Only an explicit registration can make a deleted node live again.
		a.removed.Store(false)
	}
}

// A reference left over from member replacement can still be mutated.
// A dirty notification must never publish a deleted placeholder again.
func (a *anInstruction) removePersistenceInstruction() {
	a.removed.Store(true)
}

func (a *anInstruction) markPersistenceDirty() {
	if a == nil || a.prog == nil || a.prog.Cache == nil {
		return
	}
	self, bound := a.persistState.(Instruction)
	if !bound {
		return
	}
	store := a.prog.Cache.instructions
	if store != nil && store.writer != nil && a.observed.Load() && !a.removed.Load() {
		store.changedAfterSnapshot.remember(a.id, self)
		return
	}
	if store != nil && store.residentCache != nil && !a.removed.Load() {
		if a.observed.Load() {
			self = store.lateOwner(a.id, self)
		}
		store.residentCache.Set(a.id, self)
		if a.removed.Load() {
			store.residentCache.Delete(a.id)
		}
	}
}

func bindInstructionPersistence(inst Instruction) {
	if owner, ok := inst.(interface{ bindPersistenceInstruction(Instruction) }); ok {
		owner.bindPersistenceInstruction(inst)
	}
}

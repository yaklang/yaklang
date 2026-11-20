package ssa

// SealCompileUnits marks every function of the given compile units as sealed:
// the batch that owns those units has finished building, so no later batch can
// emit into them again. Sealing is what lets the instruction store evict the
// boundary values (parameters, parameter members, free values, side effects)
// that it otherwise pins until the program closes.
//
// It returns the number of functions that became sealed by this call.
func (prog *Program) SealCompileUnits(unitKeys []string) int {
	if prog == nil || len(unitKeys) == 0 {
		return 0
	}
	app := prog.GetApplication()
	if app == nil {
		app = prog
	}
	targets := make(map[*Program]struct{}, len(unitKeys))
	// lookup adds every program known under one of the unit's library names.
	lookup := func(names []string) bool {
		found := false
		for _, name := range names {
			if name == "" {
				continue
			}
			if lib, _ := app.GetLibrary(name); lib != nil {
				targets[lib] = struct{}{}
				found = true
				continue
			}
			if lib, ok := app.UpStream.Get(name); ok && lib != nil {
				targets[lib] = struct{}{}
				found = true
			}
		}
		return found
	}
	for _, key := range unitKeys {
		if key == "" {
			continue
		}
		// The builder records the program that actually owns each unit while it
		// creates the libraries. That record is exact; name matching below is
		// only a fallback for units that never built a file in this process.
		if owner, ok := app.unitOwner(key); ok && owner != nil {
			targets[owner] = struct{}{}
			continue
		}
		// A unit usually owns a named library: Go declares one package per
		// directory, Java one per source root. Resolve those first; only fall
		// back to the application when the unit has no library of its own.
		if unit := prog.compileUnitByKey(key); unit != nil {
			names := make([]string, 0, len(unit.LibraryNames)+1)
			names = append(names, unit.LibraryNames...)
			names = append(names, unit.LibraryName)
			if len(names) > 0 {
				if lookup(names) {
					continue
				}
			}
			targets[app] = struct{}{}
			continue
		}
		name := prog.libraryNameForCompileUnit(key)
		if name == "" {
			targets[app] = struct{}{}
			continue
		}
		if !lookup([]string{name}) {
			targets[app] = struct{}{}
		}
	}
	sealed := 0
	for p := range targets {
		p.forEachFunction(func(fn *Function) {
			if fn == nil || fn.IsExtern() {
				return
			}
			if fn.markCompileSealed() {
				sealed++
			}
		})
	}
	return sealed
}

// markCompileSealed records that the owning unit has finished building. It
// reports whether this call changed the state.
func (f *Function) markCompileSealed() bool {
	if f == nil {
		return false
	}
	return f.compileSealed.CompareAndSwap(false, true)
}

// IsCompileSealed reports whether the function's unit has been sealed by the
// batch barrier. A sealed function must be treated like a finished one by the
// instruction cache: its body values may be reloaded from the database.
func (f *Function) IsCompileSealed() bool {
	return f != nil && f.compileSealed.Load()
}

// recordUnitOwner stores which program owns a compile unit. The value is
// written before the unit's files are pre-handled, so the batch barrier always
// sees the same program the builder emitted into.
func (p *Program) recordUnitOwner(unitKey string, owner *Program) {
	if p == nil || unitKey == "" || owner == nil {
		return
	}
	p.unitOwnersMu.Lock()
	if p.unitOwners == nil {
		p.unitOwners = make(map[string]*Program)
	}
	p.unitOwners[unitKey] = owner
	p.unitOwnersMu.Unlock()
}

func (p *Program) unitOwner(unitKey string) (*Program, bool) {
	if p == nil {
		return nil, false
	}
	p.unitOwnersMu.RLock()
	owner, ok := p.unitOwners[unitKey]
	p.unitOwnersMu.RUnlock()
	return owner, ok
}

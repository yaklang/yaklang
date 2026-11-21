package ssa

import "sync/atomic"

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
		// A unit owns the libraries its package declares. Use the same mapping
		// the build pipeline uses to drain a unit; a recorded owner is only a
		// fallback, because a pre-handler also creates libraries for imported
		// packages and the last one created is not the unit's own.
		if libs := app.ProgramsForCompileUnit(key); len(libs) > 0 {
			added := false
			for _, lib := range libs {
				if lib == nil {
					continue
				}
				targets[lib] = struct{}{}
				added = true
			}
			if added {
				continue
			}
		}
		if unit := prog.compileUnitByKey(key); unit != nil {
			names := make([]string, 0, len(unit.LibraryNames)+1)
			names = append(names, unit.LibraryNames...)
			names = append(names, unit.LibraryName)
			if len(names) > 0 && lookup(names) {
				continue
			}
			if owner, ok := app.unitOwner(key); ok && owner != nil {
				targets[owner] = struct{}{}
				continue
			}
			targets[app] = struct{}{}
			continue
		}
		if owner, ok := app.unitOwner(key); ok && owner != nil {
			targets[owner] = struct{}{}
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

// SealFinishedFunctions marks every finished function as sealed.
//
// The batch barrier is the only place that used to seal, and a batch can be one
// package with hundreds of files. At a chunk boundary no builder runs, so a
// finished function cannot receive another emission: sealing it lets the
// release walk drop its body, member tables and scopes right away instead of
// holding the whole package until the barrier. Cross-file references then pay
// one reload, which restores only names and the version table.
func (prog *Program) SealFinishedFunctions() int {
	if prog == nil {
		return 0
	}
	app := prog.GetApplication()
	if app == nil {
		app = prog
	}
	sealed := 0
	seen := map[*Program]struct{}{}
	var visit func(*Program)
	visit = func(p *Program) {
		if p == nil {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		p.forEachFunction(func(fn *Function) {
			if !canSealFinishedFunction(fn) {
				return
			}
			if fn.markCompileSealed() {
				sealed++
			}
		})
		if p.UpStream == nil {
			return
		}
		p.UpStream.ForEach(func(_ string, child *Program) bool {
			visit(child)
			return true
		})
	}
	visit(app)
	return sealed
}

// canSealFinishedFunction keeps the cases that can still receive an emission
// after their body finished: a function with a pending lazy builder, a live
// container, and the package entry points that several files append to.
func canSealFinishedFunction(fn *Function) bool {
	if fn == nil || fn.IsExtern() || fn.IsCompileSealed() || !fn.IsFinished() {
		return false
	}
	if fn.hasPending() || isLiveContainerFunction(fn) {
		return false
	}
	switch fn.GetName() {
	case "init", "main", string(MainFunctionName), "func_main":
		return false
	}
	return true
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
	if f == nil {
		return false
	}
	if f.compileSealed.Load() {
		return true
	}
	// A program whose every compile unit has finished needs no further emit
	// either: imports are resolved unit by unit, so once the last unit of a
	// library is sealed the library's remaining functions are final.
	if prog := f.GetProgram(); prog != nil {
		return prog.IsCompileSealed()
	}
	return false
}

// MarkCompileUnitBuilt records the barrier epoch in which this program last
// emitted IR. A library whose epoch is older than the current barrier and that
// has no unit in the current batch cannot be emitted into again.
func (prog *Program) MarkCompileUnitBuilt(epoch int64) {
	if prog != nil {
		prog.buildEpoch.Store(epoch)
	}
}

// compileBarrierEpoch is the batch index the pipeline is currently building.
// The build entry cannot see the Config, so it reads this package value.
var compileBarrierEpoch atomic.Int64

// SetCompileBarrierEpoch publishes the running batch index for build owners.
func SetCompileBarrierEpoch(epoch int64) { compileBarrierEpoch.Store(epoch) }

// CompileBarrierEpoch returns the published batch index.
func CompileBarrierEpoch() int64 { return compileBarrierEpoch.Load() }

// CompileUnitBuildEpoch returns the last barrier epoch with build activity.
func (prog *Program) CompileUnitBuildEpoch() int64 {
	if prog == nil {
		return -1
	}
	return prog.buildEpoch.Load()
}

// MarkCompileSealed closes a whole program: every function it owns is treated
// as sealed, including the ones no unit ever reported.
func (prog *Program) MarkCompileSealed() {
	if prog != nil {
		prog.programSealed.Store(true)
	}
}

// IsCompileSealed reports whether the program finished all its compile units.
func (prog *Program) IsCompileSealed() bool {
	return prog != nil && prog.programSealed.Load()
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

// UnitOwnerForKey reports which program the build pipeline recorded for a unit.
// Unlike ProgramsForCompileUnit it does not depend on declared library names,
// so it also resolves Java/other frontends that create their libraries while
// pre-handling the unit.
func (p *Program) UnitOwnerForKey(unitKey string) (*Program, bool) {
	return p.unitOwner(unitKey)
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

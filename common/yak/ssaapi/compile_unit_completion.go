package ssaapi

import (
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Program-completion sealing. Sealing one compile unit closes only the
// functions that unit built, while a library keeps emitting IR until its last
// unit finishes. A library, not a unit, is also the real eviction boundary:
// once a program is sealed, every function it owns treats its persisted values
// as reloadable, including package functions that never reach Finish().
//
// The tracker counts compile units, never execution batches. A batch packs many
// strongly connected components, so a batch index is not an index into the
// plan: on the javacms core target 943 components collapse into 35 batches, and
// indexing the plan by the batch overran it every time. Counting by unit key
// also seals a library as soon as its last unit is built, whatever layout the
// batching thresholds produce.
type compileUnitCompletion struct {
	app *ssa.Program
	// sealed counts the programs closed so far, for the batch telemetry.
	sealed int
	// pending maps a library name to the number of open units that own it.
	// The empty name is the application, which owns resource and root units.
	pending map[string]int
	// keys maps a unit key to the libraries it seals when it finishes.
	keys map[string][]string
	// units keeps the plan entry so a declared owner is never mistaken for a
	// real emit target: EnsureLibraryForCompileUnit registers the application
	// as a placeholder for declared-library units.
	units map[string]*ssa.CompileUnit
	// done makes a repeated barrier for the same unit a no-op.
	done map[string]struct{}
}

func newCompileUnitCompletion(prog *ssa.Program, order [][]*ssa.CompileUnit) *compileUnitCompletion {
	if prog == nil {
		return nil
	}
	app := prog.GetApplication()
	if app == nil {
		app = prog
	}
	c := &compileUnitCompletion{
		app:     app,
		pending: make(map[string]int),
		keys:    make(map[string][]string),
		units:   make(map[string]*ssa.CompileUnit),
		done:    make(map[string]struct{}),
	}
	for _, group := range order {
		for _, unit := range group {
			if unit == nil || unit.Key == "" {
				continue
			}
			if _, ok := c.keys[unit.Key]; ok {
				continue
			}
			keys := app.CompileUnitSealKeys(unit)
			if len(keys) == 0 {
				keys = []string{""}
			}
			c.keys[unit.Key] = keys
			c.units[unit.Key] = unit
			for _, name := range keys {
				c.pending[name]++
			}
		}
	}
	return c
}

// complete seals every library whose last compile unit finished in this
// barrier and returns how many programs became sealed.
func (c *compileUnitCompletion) complete(unitKeys []string) int {
	if c == nil {
		return 0
	}
	sealed := 0
	for _, key := range unitKeys {
		if key == "" {
			continue
		}
		if _, ok := c.done[key]; ok {
			continue
		}
		keys, ok := c.keys[key]
		if !ok {
			// A unit the plan never listed, for example the synthetic
			// "unit:all" fallback, still owns the application.
			keys = []string{""}
		}
		c.done[key] = struct{}{}
		for _, name := range keys {
			if c.pending[name] > 0 {
				c.pending[name]--
			}
			if c.pending[name] > 0 {
				continue
			}
			if c.seal(name) {
				sealed++
			}
		}
		// The recorded owner is the program the pipeline actually emitted
		// into. It can differ from the declared library when a frontend
		// creates its library while pre-handling the unit. A declared-library
		// unit is excluded: its owner record is the registration placeholder,
		// not an emit target.
		if unit := c.units[key]; unit != nil && !unit.DeclaredLibrary {
			if owner, ok := c.app.UnitOwnerForKey(key); ok && owner != nil {
				if markCompileSealed(owner) {
					sealed++
				}
			}
		}
	}
	c.sealed += sealed
	return sealed
}

// seal closes the library with this name. An unknown name is not an error: a
// unit may declare a library the frontend never instantiates because its files
// were filtered out, and then there is nothing to seal.
func (c *compileUnitCompletion) seal(name string) bool {
	if name == "" {
		return markCompileSealed(c.app)
	}
	if lib, _ := c.app.GetLibrary(name); lib != nil {
		return markCompileSealed(lib)
	}
	if lib, ok := c.app.UpStream.Get(name); ok && lib != nil {
		return markCompileSealed(lib)
	}
	return false
}

func markCompileSealed(prog *ssa.Program) bool {
	if prog == nil || prog.IsCompileSealed() {
		return false
	}
	prog.MarkCompileSealed()
	return true
}

package ssaapi

import (
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Program-completion sealing. Sealing one unit only closes the functions that
// unit built. A library built from several units keeps emitting until its last
// unit finishes, and every function it owns keeps its scopes and boundary
// values resident until then. On a large project imports add hundreds of
// libraries, so the barrier has to close a library, not only a unit.
type compileUnitCompletion struct {
	app *ssa.Program
	// sealed counts the libraries closed so far, for the batch telemetry.
	sealed int
	// batches keeps the remaining unit keys so a library is sealed only when
	// no later batch can emit into it.
	batches [][](*ssa.CompileUnit)
}

func newCompileUnitCompletion(prog *ssa.Program, order [][]*ssa.CompileUnit) *compileUnitCompletion {
	if prog == nil {
		return nil
	}
	app := prog.GetApplication()
	if app == nil {
		app = prog
	}
	return &compileUnitCompletion{app: app, batches: order}
}

func (c *compileUnitCompletion) targets(units []*ssa.CompileUnit) (map[*ssa.Program]struct{}, bool) {
	out := make(map[*ssa.Program]struct{})
	resolved := 0
	for _, unit := range units {
		if unit == nil || unit.Key == "" {
			continue
		}
		// The recorded owner is the program the pipeline actually emitted into.
		if owner, ok := c.app.UnitOwnerForKey(unit.Key); ok && owner != nil {
			out[owner] = struct{}{}
			resolved++
			continue
		}
		libs := c.app.ProgramsForCompileUnit(unit.Key)
		if len(libs) == 0 {
			continue
		}
		resolved++
		for _, lib := range libs {
			if lib != nil {
				out[lib] = struct{}{}
			}
		}
	}
	return out, resolved == len(units)
}

// complete seals every library that this batch finished and no later batch can
// emit into. It returns the number of libraries sealed.
func (c *compileUnitCompletion) complete(batchIndex int, unitKeys []string) int {
	if c == nil || batchIndex < 0 || batchIndex >= len(c.batches) {
		return 0
	}
	current, ok := c.targets(c.batches[batchIndex])
	if !ok || len(current) == 0 {
		return 0
	}
	var future []*ssa.CompileUnit
	for i := batchIndex + 1; i < len(c.batches); i++ {
		future = append(future, c.batches[i]...)
	}
	if len(future) > 0 {
		futureTargets, futureOK := c.targets(future)
		if !futureOK {
			// Cannot prove the library is finished; keep it open.
			return 0
		}
		for lib := range current {
			if _, busy := futureTargets[lib]; busy {
				delete(current, lib)
			}
		}
	}
	sealed := 0
	// Backward-looking criterion: a library that emitted nothing in this batch
	// and whose last activity is older is finished, whatever frontend built it.
	idle := func(lib *ssa.Program) bool {
		if lib == nil || lib.IsCompileSealed() {
			return false
		}
		if _, busy := current[lib]; busy {
			return false
		}
		return lib.CompileUnitBuildEpoch() < int64(batchIndex)
	}
	for lib := range current {
		if lib.IsCompileSealed() {
			continue
		}
		lib.MarkCompileSealed()
		sealed++
	}
	if len(current) == 0 {
		current = map[*ssa.Program]struct{}{}
	}
	c.app.UpStream.ForEach(func(_ string, child *ssa.Program) bool {
		if idle(child) {
			child.MarkCompileSealed()
			sealed++
		}
		return true
	})
	if idle(c.app) {
		c.app.MarkCompileSealed()
		sealed++
	}
	c.sealed += sealed
	return sealed
}

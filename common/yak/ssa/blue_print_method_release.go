package ssa

import (
	"os"

	"github.com/yaklang/yaklang/common/utils"
)

// blueprintMethodReleaseEnabled reports whether sealed units may drop their
// blueprint method tables. The table holds *Function pointers, so clearing it
// frees the method bodies; GetNormalMethod/GetStaticMethod reload the skeleton
// by id from ir_codes, exactly like a sealed function name.
func blueprintMethodReleaseEnabled() bool {
	return os.Getenv("YAK_SSA_BLUEPRINT_METHOD_RELEASE") == "1"
}

// rememberMethodID records the persisted id of one method slot. The id is what
// survives the release: it reloads the skeleton without rebuilding the body.
func (c *Blueprint) rememberMethodID(name string, id int64, static bool) {
	if c == nil || name == "" || id <= 0 {
		return
	}
	if static {
		if c.staticMethodIDs == nil {
			c.staticMethodIDs = make(map[string]int64)
		}
		c.staticMethodIDs[name] = id
		return
	}
	if c.normalMethodIDs == nil {
		c.normalMethodIDs = make(map[string]int64)
	}
	c.normalMethodIDs[name] = id
}

// reloadMethod resolves a released method slot by its persisted id and
// publishes the skeleton back into the table.
func (c *Blueprint) reloadMethod(name string, static bool) *Function {
	if c == nil {
		return nil
	}
	ids := c.normalMethodIDs
	if static {
		ids = c.staticMethodIDs
	}
	if len(ids) == 0 {
		return nil
	}
	id, ok := ids[name]
	if !ok || id <= 0 {
		return nil
	}
	prog := c.prog
	if prog == nil && !utils.IsNil(c._container) {
		prog = c._container.GetProgram()
		c.prog = prog
	}
	if prog == nil {
		return nil
	}
	fn := prog.reloadSealedFunction(id)
	if fn == nil {
		return nil
	}
	if static {
		if c.StaticMethod == nil {
			c.StaticMethod = make(map[string]*Function)
		}
		c.StaticMethod[name] = fn
	} else {
		if c.NormalMethod == nil {
			c.NormalMethod = make(map[string]*Function)
		}
		c.NormalMethod[name] = fn
	}
	return fn
}

// ReleaseMethodTables drops every method slot and keeps only its id. A later
// lookup reloads a skeleton, so dispatch still resolves without the body.
func (c *Blueprint) ReleaseMethodTables() int {
	if c == nil {
		return 0
	}
	released := 0
	for name, fn := range c.NormalMethod {
		if !utils.IsNil(fn) {
			c.rememberMethodID(name, fn.GetId(), false)
		}
	}
	for name, fn := range c.StaticMethod {
		if !utils.IsNil(fn) {
			c.rememberMethodID(name, fn.GetId(), true)
		}
	}
	if len(c.NormalMethod) > 0 {
		released += len(c.NormalMethod)
		c.NormalMethod = make(map[string]*Function)
	}
	if len(c.StaticMethod) > 0 {
		released += len(c.StaticMethod)
		c.StaticMethod = make(map[string]*Function)
	}
	return released
}

// ReleaseSealedMethodTables releases the method tables of every sealed
// blueprint reachable from this program and its upstream libraries. It returns
// the number of method slots that now reload on demand.
func (prog *Program) ReleaseSealedMethodTables() int {
	if prog == nil || !blueprintMethodReleaseEnabled() {
		return 0
	}
	app := prog.GetApplication()
	if app == nil {
		app = prog
	}
	released := 0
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
		if p.Blueprint != nil {
			p.Blueprint.ForEach(func(_ string, blueprint *Blueprint) bool {
				if blueprint == nil || blueprint.GetId() <= 0 {
					return true
				}
				released += blueprint.ReleaseMethodTables()
				return true
			})
		}
		if p.UpStream != nil {
			p.UpStream.ForEach(func(_ string, child *Program) bool {
				visit(child)
				return true
			})
		}
	}
	visit(app)
	return released
}

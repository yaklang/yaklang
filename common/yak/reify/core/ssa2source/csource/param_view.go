package csource

import (
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A register used in base + index can inherit the base's pointer type.
// Decide on its integer view before emitting any caller or prototype.
func (e *ssaEmitter) planParamViews() {
	if e.model.HasDWARF || e.p.pointerSize != 8 {
		return
	}
	e.paramViews = make(map[int64]bool)
	for _, fn := range e.functions {
		if fn.IsExtern() || functionIsVariadic(fn) {
			continue
		}
		var addresses map[int64]bool
		for _, id := range fn.Params {
			if e.model.Recovered[id] != nil {
				continue
			}
			param, _ := fn.GetValueById(id)
			if param == nil || param.GetName() == "frame" || param.GetName() == "entry_rsp" || !isPointerSSA(param.GetType()) {
				continue
			}
			if !isVoidPointerCType(e.cType(param.GetType())) {
				continue
			}
			// Machine addresses need not appear in the SSA user lists.
			// Functions without an eligible pointer need no such index.
			if addresses == nil {
				addresses = make(map[int64]bool)
				for _, eff := range e.machine.Effects[fn] {
					if eff.Address != nil {
						addresses[eff.Address.GetId()] = true
					}
				}
			}
			if e.parameterIsOffset(param, addresses) {
				e.paramViews[id] = true
			}
		}
	}
}

// Type inference must preserve a pointer if any non-phi instruction reads
// the merge, even when that instruction masks off the entry bits.
func hasNonPhiUse(phi *ssa.Phi, seen map[int64]bool, depth int) bool {
	if depth > 64 {
		return true
	}
	id := phi.GetId()
	if seen[id] {
		return false
	}
	seen[id] = true
	for _, user := range phi.GetUsers() {
		if next, ok := user.(*ssa.Phi); !ok || hasNonPhiUse(next, seen, depth+1) {
			return true
		}
	}
	return false
}

// A size argument or a byte displacement into a known buffer supplies
// evidence. Unknown calls, direct dereferences and other uses that can
// require the original pointer type take precedence over that evidence.
func (e *ssaEmitter) parameterIsOffset(param ssa.Value, addresses map[int64]bool) bool {
	found := false
	seen := map[int64]bool{}
	work := []ssa.Value{param}
	for len(work) > 0 {
		v := work[0]
		work = work[1:]
		id := v.GetId()
		if addresses[id] {
			return false
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		for _, user := range v.GetUsers() {
			switch u := user.(type) {
			case *ssa.Phi:
				// Dead register merges retain incoming values after the
				// last use. Check their addresses but don't infer from them.
				if hasNonPhiUse(u, map[int64]bool{}, 0) {
					return false
				}
				work = append(work, u)
			case *ssa.TypeCast:
				if !isPointerSSA(u.GetType()) {
					return false
				}
				work = append(work, u)
			case *ssa.Call:
				callee, _ := u.GetValueById(u.Method)
				fn, isFn := callee.(*ssa.Function)
				if !isFn || e.selected[fn.GetName()] && !e.knownExtern(fn.GetName()) {
					for _, arg := range u.Args {
						if arg == id {
							return false
						}
					}
					continue
				}
				def, known := symbol.Lookup(fn.GetName())
				declared := false
				for i, arg := range u.Args {
					if arg != id {
						continue
					}
					if !known {
						return false
					}
					if i >= len(def.Params) {
						continue
					}
					if def.Params[i].Type.Kind != symbol.Size {
						return false
					}
					declared = true
				}
				if declared {
					found = found || id == param.GetId()
				}
			case *ssa.BinOp:
				other := u.X
				if other == id {
					other = u.Y
				}
				base, _ := u.GetValueById(other)
				if u.Op == ssa.OpEq || u.Op == ssa.OpNotEq {
					if n, ok := constInt(base); !ok || n != 0 {
						return false
					}
					continue
				}
				if u.Op == ssa.OpAnd && u.X == u.Y {
					work = append(work, u)
					continue
				}
				if u.Op != ssa.OpAdd {
					return false
				}
				if !e.offsetBase(base) {
					work = append(work, u)
					continue
				}
				for _, use := range u.GetUsers() {
					if call, ok := use.(*ssa.Call); ok && e.argumentKind(call, u.GetId(), symbol.Pointer) {
						found = true
					}
				}
			default:
				return false
			}
		}
	}
	return found
}

func (e *ssaEmitter) argumentKind(call *ssa.Call, id int64, kind symbol.Kind) bool {
	callee, _ := call.GetValueById(call.Method)
	if _, ok := callee.(*ssa.Function); !ok || e.selected[callee.GetName()] && !e.knownExtern(callee.GetName()) {
		return false
	}
	def, ok := symbol.Lookup(callee.GetName())
	if !ok {
		return false
	}
	used := false
	for i, arg := range call.Args {
		if i >= len(def.Params) {
			break
		}
		if arg == id {
			if def.Params[i].Type.Kind != kind {
				return false
			}
			used = true
		}
	}
	return used
}

// Require a pointer returned by a declared function, or a pointer merge
// with an input anchored in the image. The sum's SSA type alone gives
// no information about which operand is the base.
func (e *ssaEmitter) offsetBase(value ssa.Value) bool {
	if value == nil || !isPointerSSA(value.GetType()) {
		return false
	}
	if cast, ok := value.(*ssa.TypeCast); ok {
		value, _ = cast.GetValueById(cast.Value)
	}
	switch v := value.(type) {
	case *ssa.Call:
		f, _ := v.GetValueById(v.Method)
		if _, ok := f.(*ssa.Function); !ok || e.selected[f.GetName()] && !e.knownExtern(f.GetName()) {
			return false
		}
		def, ok := symbol.Lookup(f.GetName())
		return ok && def.Return.IsPointer()
	case *ssa.Phi:
		if e.artifact == nil || e.artifact.Image == nil {
			return false
		}
		data := false
		for _, id := range v.Edge {
			edge, _ := v.GetValueById(id)
			if edge == nil || !isPointerSSA(edge.GetType()) {
				return false
			}
			if c, ok := edge.(*ssa.ConstInst); ok {
				address, ok := constAddress(c)
				if !ok || address == 0 {
					return false
				}
				if section, ok := e.artifact.Image.SectionAt(address); !ok || !section.Alloc {
					return false
				}
				data = true
			}
		}
		return data
	}
	return false
}

package go2ssa

import "github.com/yaklang/yaklang/common/yak/ssa"

// A named result is a cell. A return first assigns it, then the active
// deferred calls execute in reverse registration order. Do not feed the
// deferred value to statements running before the return.
type deferredCall struct {
	call        *ssa.Call
	block       int64
	captures    map[string]*ssa.Variable
	writes      []resultWrite
	recoverCall int64
}
type resultWrite struct {
	index  int
	effect *ssa.SideEffect
}

// A new SSA version from an assignment within the same lexical
// scope can have a distinct capture ID. A nested declaration cannot
// rebind the original cell merely by having the same name.
func sameResultCell(decl, v *ssa.Variable) bool {
	return decl != nil && v != nil && decl.GetName() == v.GetName() && (decl.GetCaptured() == v.GetCaptured() || decl.GetScope() == v.GetScope() && !v.GetLocal())
}

func (b *astbuilder) recordResultWrites(call *ssa.Call) {
	results := b.result[b.Function]
	if len(results) == 0 || call == nil || b.CurrentBlock == nil {
		return
	}
	d := deferredCall{call: call, block: b.CurrentBlock.GetId(), captures: make(map[string]*ssa.Variable, len(call.Binding))}
	for name := range call.Binding {
		d.captures[name] = ssa.ReadVariableFromScopeAndParent(b.CurrentBlock.ScopeTable, name)
	}
	for _, user := range call.GetUsers() {
		effect, ok := ssa.ToSideEffect(user)
		if !ok || effect.CallSite != call.GetId() {
			continue
		}
		name := effect.GetName()
		local := d.captures[name]
		if local == nil {
			continue
		}
		for i, r := range results {
			if r.GetName() == name && sameResultCell(r, local) {
				d.writes = append(d.writes, resultWrite{i, effect})
			}
		}
	}
	d.recoverCall = directRecover(call)
	if len(d.writes) > 0 || d.recoverCall > 0 {
		b.deferred[b.Function] = append(b.deferred[b.Function], d)
	}
}

func (b *astbuilder) applyResultWrites(values []ssa.Value, panicValue ssa.Value) []ssa.Value {
	calls := b.deferred[b.Function]
	if len(calls) == 0 || len(values) != len(b.result[b.Function]) {
		return values
	}
	for i := len(calls) - 1; i >= 0; i-- {
		d := calls[i]
		possible, definite := b.reachesDefer(d.block)
		if !possible {
			continue
		}
		// Side effects of a single invocation describe its final state.
		// Resolve every right hand side before committing any result slot.
		next := make([]ssa.Value, len(d.writes))
		for j, w := range d.writes {
			next[j] = b.deferredValue(d, w.effect, values, panicValue)
		}
		if d.recoverCall > 0 && definite {
			panicValue = nil
		}
		for j, w := range d.writes {
			before, value := values[w.index], next[j]
			if before == nil || value == nil || value.GetId() == before.GetId() {
				continue
			}
			if !definite {
				value = b.EmitPhi(w.effect.GetName(), ssa.Values{before, value})
			}
			values[w.index] = value
		}
	}
	return values
}

func (b *astbuilder) deferredInput(d deferredCall, p *ssa.Parameter, results []ssa.Value) ssa.Value {
	if !p.IsFreeValue {
		if i := p.FormalParameterIndex; i >= 0 && i < len(d.call.Args) {
			v, _ := d.call.GetValueById(d.call.Args[i])
			return v
		}
		return nil
	}
	name := p.GetName()
	cell := d.captures[name]
	if cell == nil {
		return nil
	}
	for j, r := range b.result[b.Function] {
		if sameResultCell(r, cell) {
			return results[j]
		}
	}
	// An inner declaration in scope at a return must not hide the
	// binding that was captured where the defer was registered.
	scope := b.CurrentBlock.ScopeTable
	if v := ssa.ReadVariableFromScopeAndParent(scope, name); sameResultCell(cell, v) {
		return v.GetValue()
	}
	for _, v := range ssa.GetAllVariablesFromScopeAndParent(scope, name) {
		if sameResultCell(cell, v) && v.GetGlobalIndex() > cell.GetGlobalIndex() {
			cell = v
		}
	}
	return cell.GetValue()
}

// Rebind only pure scalar expressions. Calls and other effects are never
// re-executed. Use a work list so deep expressions cannot exhaust the stack.
func (b *astbuilder) deferredValue(d deferredCall, effect *ssa.SideEffect, results []ssa.Value, panicValue ssa.Value) ssa.Value {
	root, ok := effect.GetValueById(effect.Value)
	if !ok || root == nil {
		return effect
	}
	if d.recoverCall > 0 {
		if root.GetId() == d.recoverCall {
			if panicValue != nil {
				return panicValue
			}
			return b.EmitConstInstNil()
		}
		if phi, ok := ssa.ToPhi(root); ok {
			if v := recoverBranch(phi, d.recoverCall, panicValue != nil); v != nil {
				root = v
				if _, parameter := ssa.ToParameter(root); !parameter {
					return b.EmitSideEffect(effect.GetName(), d.call, root)
				}
			}
		}
	}
	if p, ok := ssa.ToParameter(root); ok {
		if v := b.deferredInput(d, p, results); v != nil {
			return v
		}
		return effect
	}
	if _, ok := ssa.ToBinOp(root); !ok {
		if _, ok := ssa.ToUnOp(root); !ok {
			return effect
		}
	}
	resolved := map[int64]ssa.Value{}
	todo := []int64{effect.Value}
	for len(todo) > 0 {
		id := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if resolved[id] != nil {
			continue
		}
		v, _ := effect.GetValueById(id)
		if v == nil {
			return effect
		}
		if p, ok := ssa.ToParameter(v); ok {
			resolved[id] = b.deferredInput(d, p, results)
		} else if ssa.IsConstInst(v) {
			resolved[id] = v
		} else if op, ok := ssa.ToBinOp(v); ok {
			if op.X >= id || op.Y >= id {
				return effect
			}
			x, y := resolved[op.X], resolved[op.Y]
			if x == nil || y == nil {
				todo = append(todo, id, op.X, op.Y)
				continue
			}
			resolved[id] = b.EmitBinOp(op.Op, x, y)
		} else if op, ok := ssa.ToUnOp(v); ok {
			if op.X >= id {
				return effect
			}
			if resolved[op.X] == nil {
				todo = append(todo, id, op.X)
				continue
			}
			resolved[id] = b.EmitUnOp(op.Op, resolved[op.X])
		}
		if resolved[id] == nil {
			return effect
		}
	}
	return resolved[effect.Value]
}

// Can a path to this return pass through the registration? Is there
// any path that skips it? Stop at the registration and visit each block
// at most once. If a surrounding branch has not yet been linked, retain
// both possibilities unless the registration encloses the current scope.
func (b *astbuilder) reachesDefer(reg int64) (possible, definite bool) {
	current := b.CurrentBlock
	if current.GetId() == reg || b.Function.EnterBlock == reg {
		return true, true
	}
	start, ok := b.Function.GetBasicBlockByID(reg)
	if !ok || start == nil {
		return true, false
	}
	if current.ScopeTable != nil && current.ScopeTable.IsSameOrSubScope(start.ScopeTable) {
		return true, true
	}
	todo := []*ssa.BasicBlock{current}
	seen := make(map[int64]bool)
	skip := false
	for len(todo) > 0 {
		cur := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if seen[cur.GetId()] {
			continue
		}
		seen[cur.GetId()] = true
		if cur.GetId() == reg {
			possible = true
		} else if cur.GetId() == b.Function.EnterBlock {
			skip = true
		} else {
			if len(cur.Preds) == 0 {
				return true, false
			}
			for _, id := range cur.Preds {
				pred, ok := b.Function.GetBasicBlockByID(id)
				if !ok || pred == nil {
					return true, false
				}
				todo = append(todo, pred)
			}
		}
		if possible && skip {
			return true, false
		}
	}
	return possible, !skip
}

// A helper called by a deferred function cannot recover for it. Look
// only for a direct use of the predeclared function in the deferred body.
func directRecover(call *ssa.Call) int64 {
	m, _ := call.GetValueById(call.Method)
	fn, ok := ssa.ToFunction(m)
	if !ok {
		return 0
	}
	for variable, id := range fn.FreeValues {
		if variable == nil || variable.GetName() != "recover" {
			continue
		}
		v, _ := fn.GetValueById(id)
		p, ok := ssa.ToParameter(v)
		if !ok || p.GetDefault() != nil {
			continue
		}
		for _, u := range p.GetUsers() {
			if c, ok := ssa.ToCall(u); ok && c.Method == id && len(c.Args) == 0 && c.GetBlock() != nil && c.GetBlock().GetId() != fn.DeferBlock {
				return c.GetId()
			}
		}
	}
	return 0
}

func recoverBranch(phi *ssa.Phi, call int64, panicking bool) ssa.Value {
	if phi.SelectBranch <= 0 || len(phi.Edge) != 2 {
		return nil
	}
	inst, _ := phi.GetInstructionById(phi.SelectBranch)
	branch, ok := ssa.ToIfInstruction(inst)
	if !ok {
		return nil
	}
	v, _ := phi.GetValueById(branch.Cond)
	cmp, ok := ssa.ToBinOp(v)
	if !ok || cmp.Op != ssa.OpNotEq && cmp.Op != ssa.OpEq {
		return nil
	}
	x, y := cmp.X, cmp.Y
	if x != call {
		x, y = y, x
	}
	if x != call {
		return nil
	}
	v, _ = phi.GetValueById(y)
	c, ok := ssa.ToConstInst(v)
	if !ok || c.Const == nil || c.GetRawValue() != nil {
		return nil
	}
	edge := 0
	if (cmp.Op == ssa.OpNotEq) != panicking {
		edge = 1
	}
	r, _ := phi.GetValueById(phi.Edge[edge])
	return r
}

func (b *astbuilder) panicExit(value ssa.Value) {
	for _, d := range b.deferred[b.Function] {
		if d.recoverCall == 0 {
			continue
		}
		if possible, _ := b.reachesDefer(d.block); !possible {
			continue
		}
		// A recovered function returns its current named results after
		// running the remaining deferred calls. It does not fall through.
		b.EmitPanic(value)
		results := b.result[b.Function]
		slots := make([]ssa.Value, len(results))
		for i, r := range results {
			slots[i] = b.PeekValue(r.GetName())
		}
		b.EmitReturn(b.applyResultWrites(slots, value))
		return
	}
	b.EmitTerminatingPanic(value)
}

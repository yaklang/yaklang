package csource

// A fragment has one entry and at most two open exits. An exit of zero
// means that the path ends here (return, loop transfer, or explicit goto).
// Closing an exit only affects grouping. The emitter still uses the original
// target and phi inputs, including on edges between different regions.
type fragment struct {
	blocks []*flowBlock
	out    []int64
}

// A flowBlock is either a loop or a single SSA block with optional nested
// arms. The false arm precedes the true arm.
type flowBlock struct {
	id     int64
	arms   [2][]*flowBlock
	loop   []*flowBlock
	follow int64
}

// Reduce sequences and diamonds from the leaves up. A pass either removes a
// fragment, closes a fork, or leaves one edge as an explicit jump. No block
// is cloned, even for a graph with several entries into a cycle.
func (e *ssaEmitter) reduceRegion(order []int64, units map[int64]*fragment) []*flowBlock {
	// A region's entry cannot be absorbed by a predecessor inside it.
	for _, u := range units {
		for i, t := range u.out {
			if units[t] == nil || t == order[0] {
				u.out[i] = 0
			}
		}
	}
	for e.ctx.Err() == nil {
		refs := make(map[int64]int, len(units))
		for _, u := range units {
			for _, t := range u.out {
				refs[t]++
			}
		}
		changed := false
		for i := len(order) - 1; i >= 0; i-- {
			id := order[i]
			u := units[id]
			if u == nil {
				continue
			}
			switch len(u.out) {
			case 1:
				t := u.out[0]
				if t != 0 && t != id && refs[t] == 1 {
					u.blocks = append(u.blocks, units[t].blocks...)
					u.out = units[t].out
					delete(units, t)
					changed = true
				}
			case 2:
				if foldFork(id, units, refs) {
					changed = true
				}
			}
		}
		if !changed && !closeTransfer(order, units, refs) {
			break
		}
	}
	var result []*flowBlock
	for _, id := range order {
		if u := units[id]; u != nil {
			result = append(result, u.blocks...)
		}
	}
	return result
}

// armExit looks through a single-entry arm but never through a shared block.
func armExit(id, t int64, units map[int64]*fragment, refs map[int64]int) int64 {
	if t != 0 && t != id && refs[t] == 1 {
		switch out := units[t].out; len(out) {
		case 0:
			return 0
		case 1:
			return out[0]
		}
	}
	return t
}

func foldFork(id int64, units map[int64]*fragment, refs map[int64]int) bool {
	u := units[id]
	a, b := u.out[0], u.out[1]
	if a == b || a == 0 || b == 0 {
		if a == 0 {
			a = b
		}
		u.out = []int64{a}
		return true
	}
	left, right := armExit(id, a, units, refs), armExit(id, b, units, refs)
	if left != 0 && right != 0 && left != right {
		return false
	}
	// An arm which does not return to the join becomes a guard. Leave
	// the running arm in the surrounding sequence.
	last := u.blocks[len(u.blocks)-1]
	var next int64
	for j, t := range u.out {
		stop := [2]int64{left, right}[j]
		if stop != t && (stop == 0 || left == right) {
			last.arms[j] = units[t].blocks
			delete(units, t)
			t = stop
		}
		if t != 0 {
			next = t
		}
	}
	u.out = []int64{next}
	return true
}

// When two paths reach different shared continuations, prefer a transfer
// that lets the other arm rejoin the enclosing branch. Break ties by the
// number of incoming edges, then by reverse layout order.
func closeTransfer(order []int64, units map[int64]*fragment, refs map[int64]int) bool {
	var cut *fragment
	var index int
	// Index forks once per pass, so testing for an enclosing join does
	// not require walking the entire graph at each candidate.
	sibling := make(map[[2]int64]bool)
	for _, u := range units {
		if len(u.out) == 2 {
			a, b := u.out[0], u.out[1]
			sibling[[2]int64{a, b}] = true
			sibling[[2]int64{b, a}] = true
		}
	}
	best := -1
	for i := len(order) - 1; i >= 0; i-- {
		id := order[i]
		u := units[id]
		if u == nil || len(u.out) != 2 {
			continue
		}
		for j, t := range u.out {
			dest := armExit(id, t, units, refs)
			other := u.out[1-j]
			join := armExit(id, other, units, refs)
			if dest == t && refs[t] == 1 && t != id {
				continue
			}
			// Prefer resolving an enclosing diamond, then a fork with
			// shared exits. Within either class, cut the busier edge.
			priority := refs[dest]
			if dest != t {
				priority++
			}
			class := 2*len(units) + 2
			if join != other || refs[join] > 1 {
				priority += class
			} else {
				priority = 0
			}
			if n := units[join]; n != nil && len(n.out) == 1 && n.out[0] == dest {
				priority = 0
			}
			if sibling[[2]int64{id, join}] {
				priority += 2 * class
			}
			if priority > best {
				best = priority
				cut, index = u, j
				if dest != t {
					cut, index = units[t], 0
				}
			}
		}
	}
	if cut == nil {
		return false
	}
	cut.out[index] = 0
	return true
}

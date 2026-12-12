package csource

// predecessorsOf lists the blocks that transfer control to id. The full map is
// built once: a structured branch asks for every block of its arms.
func (e *ssaEmitter) predecessorsOf(id int64) []int64 {
	if e.preds == nil {
		e.preds = make(map[int64][]int64, len(e.fn.Blocks))
		for _, blockID := range e.fn.Blocks {
			block, ok := e.blocks[blockID]
			if !ok || block == nil {
				continue
			}
			for _, succ := range e.successorsInEmission(block) {
				e.preds[succ] = append(e.preds[succ], blockID)
			}
		}
	}
	return e.preds[id]
}

// latchesOf lists the blocks with a back edge to header.
func (e *ssaEmitter) latchesOf(header int64) []int64 {
	var latches []int64
	for _, id := range e.predecessorsOf(header) {
		if e.blockDominates(header, id) {
			latches = append(latches, id)
		}
	}
	return latches
}

// All latches of a header share a loop. Walk their predecessors up to the
// header, including the single-block case where the latch is the header.
func (e *ssaEmitter) naturalLoop(header int64, latches []int64) map[int64]bool {
	body := map[int64]bool{header: true}
	stack := latches
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if id == header || body[id] {
			continue
		}
		body[id] = true
		for _, pred := range e.predecessorsOf(id) {
			if !body[pred] {
				stack = append(stack, pred)
			}
		}
	}
	return body
}

// A fragment has one entry and at most two open exits. An exit of zero
// means that the path ends here (return, loop transfer, or explicit goto).
// Closing an exit only affects grouping. The emitter still uses the original
// target and phi inputs, including on edges between different regions.
type fragment struct {
	blocks []*flowBlock
	out    []int64
}

// A flowBlock is either a loop or a single SSA block with optional nested
// arms. Arm order follows successorsInEmission (false, true).
type flowBlock struct {
	id     int64
	arms   [2][]*flowBlock
	loop   []*flowBlock
	follow int64
}

func (e *ssaEmitter) planRegion(order []int64, header int64) []*flowBlock {
	available := make(map[int64]bool, len(order))
	for _, id := range order {
		available[id] = e.blocks[id] != nil && !e.tailReturn[id]
	}
	units := make(map[int64]*fragment, len(order))
	for _, id := range order {
		if e.ctx.Err() != nil {
			return nil
		}
		if !available[id] {
			continue
		}
		b := &flowBlock{id: id}
		out := e.successorsInEmission(e.blocks[id])
		if id != header {
			if body, follow := e.loopRegion(id, order, available); len(body) > 0 {
				b.loop = e.planRegion(body, id)
				b.follow = follow
				out = []int64{follow}
			}
		}
		available[id] = false
		units[id] = &fragment{blocks: []*flowBlock{b}, out: out}
	}
	return e.reduceRegion(order, units)
}

// Extract only complete natural loops. Prefer an exit reached principally
// from inside the loop. A shared destination with many external entries can
// otherwise force an extra jump straight after the closing brace.
func (e *ssaEmitter) loopRegion(id int64, order []int64, available map[int64]bool) ([]int64, int64) {
	latches := e.latchesOf(id)
	if len(latches) == 0 {
		return nil, 0
	}
	body := e.naturalLoop(id, latches)
	for b := range body {
		if !available[b] {
			return nil, 0
		}
	}
	preferred := e.includePrivateExits(body, available, order)
	seq := []int64{id}
	follow := preferred
	hits := map[int64]int{}
	for _, b := range order {
		if !body[b] {
			continue
		}
		if b != id {
			seq = append(seq, b)
		}
		available[b] = false
		if preferred != 0 {
			continue
		}
		for _, t := range e.successorsInEmission(e.blocks[b]) {
			if body[t] || e.tailReturn[t] {
				continue
			}
			hits[t]++
			if follow == 0 || hits[t]*len(e.predecessorsOf(follow)) > hits[follow]*len(e.predecessorsOf(t)) {
				follow = t
			}
		}
	}
	return seq, follow
}

// includePrivateExits keeps the last assignments on a loop's exit paths
// before their shared break. A block is private when every incoming edge
// starts inside the loop.
func (e *ssaEmitter) includePrivateExits(body, available map[int64]bool, order []int64) int64 {
	incoming := make(map[int64]int)
	for b := range body {
		for _, t := range e.successorsInEmission(e.blocks[b]) {
			if !body[t] {
				incoming[t]++
			}
		}
	}
	var queue []int64
	paths := make(map[int64]int)
	for t, n := range incoming {
		if !available[t] || n != len(e.predecessorsOf(t)) {
			continue
		}
		queue = append(queue, t)
		if out := e.successorsInEmission(e.blocks[t]); len(out) == 1 {
			paths[out[0]]++
			if n == 1 && incoming[out[0]] != 0 {
				// Another edge can already break directly to this continuation.
				body[t] = true
			}
		}
	}
	// Prefer the largest group of private paths converging at one block.
	// An outside entry disqualifies the join. Break ties in layout order.
	var follow int64
	for _, t := range order {
		if paths[t] > 1 && paths[t] > paths[follow] && available[t] && !body[t] && paths[t] == len(e.predecessorsOf(t)) {
			follow = t
		}
	}
	if follow == 0 {
		return 0
	}
	// Keep the common continuation after the loop. Grow through the other
	// exits only after counting every predecessor, so neither a cycle nor
	// a path reachable from outside the loop is taken into the body.
	for i := 0; i < len(queue); i++ {
		b := queue[i]
		body[b] = true
		for _, t := range e.successorsInEmission(e.blocks[b]) {
			if t == follow || body[t] || !available[t] {
				continue
			}
			incoming[t]++
			if incoming[t] == len(e.predecessorsOf(t)) {
				queue = append(queue, t)
			}
		}
	}
	return follow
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

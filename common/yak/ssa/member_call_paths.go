package ssa

// A phi read cuts an edge when its target is already on the current
// recursion stack. Reuse a subtree only if every node it reached, including
// those cut edges, would make the same decision on the new path. Stack
// entries outside the subtree cannot affect the result.
//
// Assign dense slots within this one read. The existing expansion budget
// bounds both the number of entries and the width of their bit sets.
type memberReadPaths struct {
	slots   map[memberCallReadVisitKey]int
	active  []uint64
	entries map[int][]memberReadPathResult
	frame   []memberReadFootprint
}

type memberReadFootprint struct {
	reached uint64
	blocked uint64
}

type memberReadPathResult struct {
	words []memberReadFootprint
	value Value
}

func (s *memberCallReadVisitSet) startPaths() {
	p := &memberReadPaths{
		slots:   make(map[memberCallReadVisitKey]int),
		entries: make(map[int][]memberReadPathResult),
	}
	// Older frames still have to pop, but their partially recorded
	// results cannot enter this cache.
	for _, k := range s.keys[:s.length] {
		p.activate(k)
	}
	for k := range s.overflow {
		p.activate(k)
	}
	s.paths = p
	s.cycle = nil
}

func (p *memberReadPaths) slot(k memberCallReadVisitKey) int {
	if id, ok := p.slots[k]; ok {
		return id
	}
	id := len(p.slots)
	p.slots[k] = id
	if id%64 == 0 {
		p.active = append(p.active, 0)
	}
	return id
}

func (p *memberReadPaths) activate(k memberCallReadVisitKey) {
	id := p.slot(k)
	p.active[id/64] |= 1 << (id % 64)
}

func (p *memberReadPaths) grow(n int) {
	if len(p.frame) < n {
		p.frame = append(p.frame, make([]memberReadFootprint, n-len(p.frame))...)
	}
}

func (p *memberReadPaths) visit(k memberCallReadVisitKey) int {
	id := p.slot(k)
	p.grow(id/64 + 1)
	p.frame[id/64].reached |= 1 << (id % 64)
	return id
}

// Cached children contribute their dependencies just as expanded ones do.
func (p *memberReadPaths) merge(words []memberReadFootprint) {
	p.grow(len(words))
	for i, w := range words {
		p.frame[i].reached |= w.reached
	}
}

func (p *memberReadPaths) lookup(id int) (Value, bool) {
next:
	for _, r := range p.entries[id] {
		for i, w := range r.words {
			if p.active[i]&w.reached != w.blocked {
				continue next
			}
		}
		p.merge(r.words)
		return r.value, true
	}
	return nil, false
}

// The caller has popped this node. Only cuts to its ancestors are
// external dependencies, even when the subtree contains a cycle of its own.
func (p *memberReadPaths) complete(id int, parent []memberReadFootprint, value Value) {
	words := p.frame
	p.frame = parent
	for i := range words {
		words[i].blocked = words[i].reached & p.active[i]
	}
	p.entries[id] = append(p.entries[id], memberReadPathResult{words: words, value: value})
	p.merge(words)
}

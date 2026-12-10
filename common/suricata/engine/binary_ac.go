package engine

// acFold maps raw bytes to case-folded lookup bytes ('A'..'Z' -> 'a'..'z').
// Folding ASCII case in the prefilter automaton merges exact and nocase
// states while remaining a sound superset because exact rule verification
// checks case sensitivity per ContentRule.
var acFold = func() [256]uint8 {
	var t [256]uint8
	for i := 0; i < 256; i++ {
		if i >= 'A' && i <= 'Z' {
			t[i] = uint8(i + ('a' - 'A'))
		} else {
			t[i] = uint8(i)
		}
	}
	return t
}()

const (
	// maxDenseACStates bounds total memory of dense 256-entry transition rows
	// (256 * 1 KiB = 256 KiB max per group) while accelerating root and the
	// hottest shallow/high-fanout states to O(1) array lookups.
	maxDenseACStates = 256
	denseFanoutMin   = 12
)

// rawByteAC is an immutable, GC-free, memory-compact Aho-Corasick automaton
// operating directly over raw bytes (0x00..0xFF). Root and high-fanout/shallow
// states use flat 256-entry rows for O(1) transitions; deep low-fanout states
// use a compact CSR sorted edge list (~25 bytes per state total, zero pointers
// inside the runtime tables).
type rawByteAC struct {
	rootNext [256]int32

	denseID []int32
	dense   []int32

	fail     []int32
	dictFail []int32

	edgeOff  []uint32
	edgeSym  []uint8
	edgeNext []int32

	termID   []int32
	outOff   []uint32
	planPool []int32
	numTerms int

	maxWidth int
}

type rawACBuildEdge struct {
	sym   uint8
	child int32
}

type rawACBuildNode struct {
	edges    []rawACBuildEdge
	outPlans []int
}

func (n *rawACBuildNode) findChild(sym uint8) int32 {
	for _, e := range n.edges {
		if e.sym == sym {
			return e.child
		}
	}
	return 0
}

func (n *rawACBuildNode) findSorted(sym uint8) int32 {
	lo, hi := 0, len(n.edges)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		s := n.edges[mid].sym
		if s < sym {
			lo = mid + 1
		} else if s > sym {
			hi = mid
		} else {
			return n.edges[mid].child
		}
	}
	return 0
}

type rawByteACBuilder struct {
	nodes    []rawACBuildNode
	dedup    map[string]int32
	maxWidth int
	hasData  bool
}

func newRawByteACBuilder() *rawByteACBuilder {
	return &rawByteACBuilder{
		nodes: make([]rawACBuildNode, 1, 64),
		dedup: make(map[string]int32, 64),
	}
}

func (b *rawByteACBuilder) add(lit []byte, _ bool, planIdx int) {
	if b == nil || len(lit) < 2 {
		return
	}
	norm := make([]byte, len(lit))
	for i, ch := range lit {
		norm[i] = acFold[ch]
	}
	if termState, exists := b.dedup[string(norm)]; exists {
		plans := b.nodes[termState].outPlans
		if len(plans) == 0 || plans[len(plans)-1] != planIdx {
			b.nodes[termState].outPlans = append(plans, planIdx)
		}
		b.hasData = true
		return
	}

	b.hasData = true
	if len(norm) > b.maxWidth {
		b.maxWidth = len(norm)
	}
	state := int32(0)
	for _, sym := range norm {
		nxt := b.nodes[state].findChild(sym)
		if nxt == 0 {
			nxt = int32(len(b.nodes))
			b.nodes = append(b.nodes, rawACBuildNode{})
			b.nodes[state].edges = append(b.nodes[state].edges, rawACBuildEdge{sym: sym, child: nxt})
		}
		state = nxt
	}
	b.nodes[state].outPlans = append(b.nodes[state].outPlans, planIdx)
	b.dedup[string(norm)] = state
}

func sortEdges(edges []rawACBuildEdge) {
	for i := 1; i < len(edges); i++ {
		cur := edges[i]
		j := i - 1
		for j >= 0 && edges[j].sym > cur.sym {
			edges[j+1] = edges[j]
			j--
		}
		edges[j+1] = cur
	}
}

func (b *rawByteACBuilder) build() *rawByteAC {
	if b == nil || !b.hasData || len(b.nodes) <= 1 {
		return nil
	}
	// Release temporary dedup map before computing BFS & CSR arrays.
	b.dedup = nil
	nStates := len(b.nodes)
	totalEdges := 0
	for i := range b.nodes {
		if len(b.nodes[i].edges) > 1 {
			sortEdges(b.nodes[i].edges)
		}
		totalEdges += len(b.nodes[i].edges)
	}

	ac := &rawByteAC{
		fail:     make([]int32, nStates),
		dictFail: make([]int32, nStates),
		denseID:  make([]int32, nStates),
		edgeOff:  make([]uint32, nStates+1),
		edgeSym:  make([]uint8, 0, totalEdges),
		edgeNext: make([]int32, 0, totalEdges),
		termID:   make([]int32, nStates),
		maxWidth: b.maxWidth,
	}
	for i := range ac.denseID {
		ac.denseID[i] = -1
		ac.termID[i] = -1
	}

	// Flatten root transitions directly by unfolded byte 0..255.
	for _, e := range b.nodes[0].edges {
		ac.rootNext[e.sym] = e.child
	}
	for ch := byte('A'); ch <= 'Z'; ch++ {
		ac.rootNext[ch] = ac.rootNext[acFold[ch]]
	}

	// Flatten CSR edges and per-state direct plan outputs.
	totalOutPlans := 0
	numTerms := 0
	for s := 0; s < nStates; s++ {
		ac.edgeOff[s] = uint32(len(ac.edgeSym))
		for _, e := range b.nodes[s].edges {
			ac.edgeSym = append(ac.edgeSym, e.sym)
			ac.edgeNext = append(ac.edgeNext, e.child)
		}
		if len(b.nodes[s].outPlans) > 0 {
			ac.termID[s] = int32(numTerms)
			numTerms++
			totalOutPlans += len(b.nodes[s].outPlans)
		}
	}
	ac.edgeOff[nStates] = uint32(len(ac.edgeSym))
	ac.numTerms = numTerms

	ac.outOff = make([]uint32, numTerms+1)
	ac.planPool = make([]int32, 0, totalOutPlans)
	curTerm := 0
	for s := 0; s < nStates; s++ {
		if ac.termID[s] >= 0 {
			ac.outOff[curTerm] = uint32(len(ac.planPool))
			for _, pid := range b.nodes[s].outPlans {
				ac.planPool = append(ac.planPool, int32(pid))
			}
			curTerm++
		}
	}
	ac.outOff[curTerm] = uint32(len(ac.planPool))

	// Compute BFS failure links and dictionary-output suffix links.
	queue := make([]int32, 0, nStates)
	depth := make([]uint8, nStates)
	for _, e := range b.nodes[0].edges {
		ac.fail[e.child] = 0
		ac.dictFail[e.child] = 0
		depth[e.child] = 1
		queue = append(queue, e.child)
	}
	for head := 0; head < len(queue); head++ {
		u := queue[head]
		uDepth := depth[u]
		if ac.termID[ac.fail[u]] >= 0 {
			ac.dictFail[u] = ac.fail[u]
		} else {
			ac.dictFail[u] = ac.dictFail[ac.fail[u]]
		}
		for _, e := range b.nodes[u].edges {
			v := e.child
			if uDepth < 255 {
				depth[v] = uDepth + 1
			} else {
				depth[v] = 255
			}
			f := ac.fail[u]
			for f != 0 {
				if nxt := b.nodes[f].findSorted(e.sym); nxt != 0 {
					f = nxt
					goto foundFail
				}
				f = ac.fail[f]
			}
			f = ac.rootNext[e.sym]
		foundFail:
			ac.fail[v] = f
			queue = append(queue, v)
		}
	}

	// Promote shallow/high-fanout states (BFS order) to dense 256-entry rows.
	var denseCount int32
	for _, s := range queue {
		if int(denseCount) >= maxDenseACStates {
			break
		}
		if (depth[s] == 1 && nStates >= 512) || len(b.nodes[s].edges) >= denseFanoutMin {
			ac.denseID[s] = denseCount
			denseCount++
		}
	}
	if denseCount > 0 {
		ac.dense = make([]int32, int(denseCount)*256)
		for _, s := range queue {
			did := ac.denseID[s]
			if did < 0 {
				continue
			}
			base := int(did) * 256
			row := ac.dense[base : base+256]
			for _, e := range b.nodes[s].edges {
				row[e.sym] = e.child
			}
			for ch := byte('A'); ch <= 'Z'; ch++ {
				row[ch] = row[acFold[ch]]
			}
		}
	}

	b.nodes = nil
	return ac
}

func (ac *rawByteAC) stepSlow(state int32, rawB byte) int32 {
	fb := acFold[rawB]
	for state != 0 {
		if did := ac.denseID[state]; did >= 0 {
			if nxt := ac.dense[uint32(did)*256+uint32(rawB)]; nxt != 0 {
				return nxt
			}
			state = ac.fail[state]
			continue
		}
		off := ac.edgeOff[state]
		end := ac.edgeOff[state+1]
		n := end - off
		if n == 1 {
			if ac.edgeSym[off] == fb {
				return ac.edgeNext[off]
			}
		} else if n > 1 {
			if n <= 6 {
				for i := off; i < end; i++ {
					s := ac.edgeSym[i]
					if s == fb {
						return ac.edgeNext[i]
					}
					if s > fb {
						break
					}
				}
			} else {
				lo, hi := off, end
				for lo < hi {
					mid := lo + (hi-lo)>>1
					s := ac.edgeSym[mid]
					if s < fb {
						lo = mid + 1
					} else if s > fb {
						hi = mid
					} else {
						return ac.edgeNext[mid]
					}
				}
			}
		}
		state = ac.fail[state]
	}
	return ac.rootNext[rawB]
}

func (ac *rawByteAC) emitState(state int32, collector *candidateCollector, began *bool) {
	if !*began {
		collector.beginTermScan(ac.numTerms)
		*began = true
	}
	u := state
	if ac.termID[u] < 0 {
		u = ac.dictFail[u]
	}
	for u != 0 {
		tid := ac.termID[u]
		if !collector.markTerm(tid) {
			// All dictFail ancestors of u were already emitted during this scan.
			return
		}
		start := ac.outOff[tid]
		end := ac.outOff[tid+1]
		for _, planIdx := range ac.planPool[start:end] {
			collector.add(int(planIdx))
		}
		u = ac.dictFail[u]
	}
}

func (ac *rawByteAC) scan(data []byte, collector *candidateCollector) {
	if ac == nil || len(data) == 0 || len(ac.fail) <= 1 {
		return
	}
	state := int32(0)
	began := false
	for _, rawB := range data {
		if state == 0 {
			state = ac.rootNext[rawB]
		} else if did := ac.denseID[state]; did >= 0 {
			if nxt := ac.dense[uint32(did)*256+uint32(rawB)]; nxt != 0 {
				state = nxt
			} else {
				state = ac.stepSlow(state, rawB)
			}
		} else {
			off := ac.edgeOff[state]
			end := ac.edgeOff[state+1]
			fb := acFold[rawB]
			if end-off == 1 && ac.edgeSym[off] == fb {
				state = ac.edgeNext[off]
			} else {
				state = ac.stepSlow(state, rawB)
			}
		}
		if state == 0 {
			continue
		}
		if ac.termID[state] >= 0 || ac.dictFail[state] != 0 {
			ac.emitState(state, collector, &began)
		}
	}
}

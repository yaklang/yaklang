package csource

import (
	"bytes"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type phiCopy struct {
	lhs   string
	typ   string
	expr  string
	isVec bool
}

func isScalarIntType(t *CType) bool {
	return integerCType(t)
}

func (e *ssaEmitter) needsUintptrBridge(to, from *CType) bool {
	return to != nil && from != nil && ((to.Kind == TypePointer && isScalarIntType(from)) ||
		(isScalarIntType(to) && from.Kind == TypePointer))
}

// loopBody holds the sorted RPO indices already needed for emission.
// Contiguous loops need only a bounds check.
type loopBody []int

func (b loopBody) contains(i int) bool {
	if len(b) == 0 || i < b[0] || i > b[len(b)-1] {
		return false
	}
	if b[len(b)-1]-b[0]+1 == len(b) {
		return true
	}
	_, ok := slices.BinarySearch(b, i)
	return ok
}

type cLoopInfo struct {
	headerID    int64
	headerIdx   int
	latches     []int
	blocks      loopBody
	followID    int64
	exitTargets map[int64]int
}

type cLoopScope struct {
	headerID       int64
	followID       int64
	body           loopBody
	switchDepth    int
	switchFollowID int64
}

type labelSlot struct {
	blockID    int64
	byteOffset int
	indent     string
}

type cStructurer struct {
	e              *ssaEmitter
	fn             *ssa.Function
	n              int
	rpo            []*ssa.BasicBlock
	rpoIdx         map[int64]int
	succsIdx       [][]int
	predsIdx       [][]int
	idom           []int
	domIn          []int
	domOut         []int
	pdomIn         []int
	pdomOut        []int
	ipdomID        map[int64]int64
	loops          map[int64]*cLoopInfo
	loopList       []*cLoopInfo
	emitted        []bool
	inProgress     []bool
	usedLabels     map[int64]bool
	labelSlots     []labelSlot
	stmtTmp        bytes.Buffer
	rangeStart     int
	tailCopy       map[int64]bool
	tailCopyBudget int
	cloneBudget    int
}

// Type refinement can change the emitted text and labels, but it cannot
// change the function's edges, dominator trees or natural loops.
func (s *cStructurer) resetEmission() {
	clear(s.emitted)
	clear(s.inProgress)
	clear(s.usedLabels)
	s.labelSlots = s.labelSlots[:0]
	s.cloneBudget = 1024
	s.tailCopyBudget = 128
}

func (s *cStructurer) emitFunction() {
	if s.n == 0 {
		return
	}
	e := s.e
	terminated := s.emitRegion(s.rpo[0], 0, nil, "")
	for i := 0; i < s.n; i++ {
		if !s.emitted[i] {
			if s.tailCopy[s.rpo[i].GetId()] && !s.usedLabels[s.rpo[i].GetId()] {
				s.emitted[i] = true
				continue
			}
			if !terminated {
				if e.signatureReturnVoid() {
					e.out.WriteString("    return;\n")
				} else {
					e.out.WriteString("    return " + e.implicitReturnValue() + ";\n")
				}
			}
			terminated = s.emitRegion(s.rpo[i], 0, nil, "")
		}
	}
	if !terminated {
		if e.signatureReturnVoid() {
			e.out.WriteString("    return;\n")
		} else {
			e.out.WriteString("    return " + e.implicitReturnValue() + ";\n")
		}
	}
	s.applyUsedLabels()
}

func newCStructurer(e *ssaEmitter, fn *ssa.Function, rangeStart int) *cStructurer {
	s := &cStructurer{
		e:           e,
		fn:          fn,
		rpoIdx:      make(map[int64]int, len(fn.Blocks)),
		ipdomID:     make(map[int64]int64, len(fn.Blocks)),
		loops:       make(map[int64]*cLoopInfo),
		usedLabels:  make(map[int64]bool),
		tailCopy:    make(map[int64]bool),
		cloneBudget: 1024,
		rangeStart:  rangeStart,
	}
	if len(fn.Blocks) == 0 {
		return s
	}
	reachable := e.computeReachableBlocks(fn)
	rawSuccs := make(map[int64][]int64, len(reachable))
	for _, bid := range fn.Blocks {
		if len(reachable) > 0 && !reachable[bid] {
			continue
		}
		blk, ok := e.getBlock(bid)
		if !ok || blk == nil {
			continue
		}
		rawSuccs[bid] = s.blockSuccs(blk, reachable)
	}
	var postorder []*ssa.BasicBlock
	visited := make(map[int64]bool, len(reachable))
	type dfsFrame struct {
		blk   *ssa.BasicBlock
		succs []int64
		next  int
	}
	entryBlk, ok := e.getBlock(fn.Blocks[0])
	if ok && entryBlk != nil {
		visited[entryBlk.GetId()] = true
		stack := []dfsFrame{{blk: entryBlk, succs: rawSuccs[entryBlk.GetId()]}}
		for len(stack) > 0 {
			top := &stack[len(stack)-1]
			if top.next < len(top.succs) {
				tid := top.succs[top.next]
				top.next++
				if !visited[tid] {
					if tb, ok := e.getBlock(tid); ok && tb != nil {
						visited[tid] = true
						stack = append(stack, dfsFrame{blk: tb, succs: rawSuccs[tid]})
					}
				}
				continue
			}
			postorder = append(postorder, top.blk)
			stack = stack[:len(stack)-1]
		}
	}
	s.n = len(postorder)
	if s.n == 0 {
		return s
	}
	s.rpo = make([]*ssa.BasicBlock, s.n)
	for i := 0; i < s.n; i++ {
		blk := postorder[s.n-1-i]
		s.rpo[i] = blk
		s.rpoIdx[blk.GetId()] = i
	}
	s.succsIdx = make([][]int, s.n)
	s.predsIdx = make([][]int, s.n)
	for i, blk := range s.rpo {
		for _, tid := range rawSuccs[blk.GetId()] {
			if ti, ok := s.rpoIdx[tid]; ok {
				s.succsIdx[i] = append(s.succsIdx[i], ti)
				s.predsIdx[ti] = append(s.predsIdx[ti], i)
			}
		}
	}
	s.emitted = make([]bool, s.n)
	s.inProgress = make([]bool, s.n)
	s.idom = lengauerTarjanDom(s.n, func(i int) []int { return s.succsIdx[i] })
	s.domIn, s.domOut = buildTreeEuler(s.n, 0, func(i int) int { return s.idom[i] })
	s.computePostDom()
	s.findNaturalLoops()
	s.findTailCopyBlocks()
	return s
}

// findTailCopyBlocks marks small pure return blocks that multiple paths share.
// Cloning such terminals avoids leaving a goto and label on every branch while
// the instruction budget keeps code growth bounded.
func (s *cStructurer) findTailCopyBlocks() {
	const maxTailInsts = 4
	for i, blk := range s.rpo {
		if i == 0 || blk == nil || s.loops[blk.GetId()] != nil || len(blk.Phis) > 0 ||
			len(s.predsIdx[i]) < 2 || len(blk.Insts) == 0 || len(blk.Insts) > maxTailInsts {
			continue
		}
		if len(s.e.blockStartEffects[blk.GetId()]) > 0 || len(s.e.effects[blk.GetId()]) > 0 {
			continue
		}
		last, ok := s.e.getInst(blk.Insts[len(blk.Insts)-1])
		if !ok {
			continue
		}
		if _, isReturn := last.(*ssa.Return); !isReturn {
			continue
		}
		pure := true
		for _, id := range blk.Insts[:len(blk.Insts)-1] {
			inst, ok := s.e.getInst(id)
			if !ok || inst == nil {
				pure = false
				break
			}
			val, ok := inst.(ssa.Value)
			if !ok {
				pure = false
				break
			}
			switch val.(type) {
			case *ssa.ConstInst, *ssa.TypeCast, *ssa.BinOp, *ssa.UnOp:
			default:
				pure = false
			}
			if !pure {
				break
			}
		}
		if pure {
			s.tailCopy[blk.GetId()] = true
			s.tailCopyBudget = 128
		}
	}
}

// emitTailCopy emits a marked tiny return block directly at an edge instead of
// jumping to a shared label. It returns true when the caller's path terminates.
func (s *cStructurer) emitTailCopy(block *ssa.BasicBlock, indent string) bool {
	if block == nil || s.tailCopyBudget <= 0 || !s.tailCopy[block.GetId()] {
		return false
	}
	cost := len(block.Insts)
	if cost == 0 || cost > s.tailCopyBudget {
		return false
	}
	ti, ok := s.rpoIdx[block.GetId()]
	if !ok || s.inProgress[ti] {
		return false
	}
	s.tailCopyBudget -= cost
	term, branchExit := s.emitBlockBodyStmts(block, indent)
	if branchExit {
		return true
	}
	ret, ok := term.(*ssa.Return)
	if !ok {
		return false
	}
	s.emitReturnStmt(indent, ret)
	return true
}

func (s *cStructurer) blockSuccs(block *ssa.BasicBlock, reachable map[int64]bool) []int64 {
	var out []int64
	var seen map[int64]struct{}
	var switchSize int
	add := func(tid int64) {
		if tid == 0 || (len(reachable) > 0 && !reachable[tid]) {
			return
		}
		if seen != nil {
			if _, ok := seen[tid]; ok {
				return
			}
			seen[tid] = struct{}{}
		} else if slices.Contains(out, tid) {
			return
		} else if len(out) == 64 {
			// Count distinct targets before allocating. A large switch can
			// have thousands of labels sharing a handful of destinations.
			seen = make(map[int64]struct{}, switchSize)
			for _, id := range out {
				seen[id] = struct{}{}
			}
			seen[tid] = struct{}{}
			out = slices.Grow(out, switchSize-len(out))
		}
		out = append(out, tid)
	}
	for _, id := range block.Insts {
		inst, ok := s.e.getInst(id)
		if !ok || inst == nil {
			continue
		}
		if call, okCall := inst.(*ssa.Call); okCall {
			if callee, okCallee := s.e.getValue(call.Method); okCallee && callee != nil {
				cn := callee.GetName()
				if cn == "__reify_external_branch" || cn == "__reify_unresolved_branch" {
					return nil
				}
			}
		}
		switch t := inst.(type) {
		case *ssa.Return:
			return nil
		case *ssa.Jump:
			add(t.To)
			return out
		case *ssa.If:
			if t.True == t.False {
				add(t.True)
				return out
			}
			if cond, okC := s.e.getValue(t.Cond); okC && cond != nil {
				if bv, okB := s.e.evalConstBool(cond, 0); okB {
					if bv {
						add(t.True)
					} else {
						add(t.False)
					}
					return out
				}
			}
			add(t.True)
			add(t.False)
			return out
		case *ssa.Switch:
			switchSize = min(len(t.Label)+1, 4096)
			for _, lbl := range t.Label {
				add(lbl.Dest)
			}
			if t.DefaultBlock != nil {
				add(t.DefaultBlock.GetId())
			}
			return out
		}
	}
	return out
}

// lengauerTarjanDom computes immediate dominators on a reachable CFG using
// the Lengauer-Tarjan semidominator algorithm. The returned idom is indexed
// by the caller's node numbers; the root has idom 0 and unreachable nodes -1.
func lengauerTarjanDom(n int, succs func(int) []int) []int {
	idom := make([]int, n)
	for i := range idom {
		idom[i] = -1
	}
	if n == 0 {
		return idom
	}
	// Iterative DFS numbering (1-based for the LT arrays).
	dfn := make([]int, n)
	vertex := make([]int, n+1)
	parent := make([]int, n+1)
	count := 0
	type dfsFrame struct {
		node int
		next int
	}
	count = 1
	dfn[0] = 1
	vertex[1] = 0
	stack := []dfsFrame{{node: 0}}
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		ns := succs(top.node)
		if top.next < len(ns) {
			v := ns[top.next]
			top.next++
			if v < 0 || v >= n || dfn[v] != 0 {
				continue
			}
			count++
			dfn[v] = count
			vertex[count] = v
			parent[count] = dfn[top.node]
			stack = append(stack, dfsFrame{node: v})
			continue
		}
		stack = stack[:len(stack)-1]
	}
	if count == 1 {
		idom[0] = 0
		return idom
	}
	preds := make([][]int, count+1)
	for u := 0; u < n; u++ {
		du := dfn[u]
		if du == 0 {
			continue
		}
		for _, v := range succs(u) {
			if v < 0 || v >= n || dfn[v] == 0 {
				continue
			}
			preds[dfn[v]] = append(preds[dfn[v]], du)
		}
	}
	semi := make([]int, count+1)
	label := make([]int, count+1)
	ancestor := make([]int, count+1)
	dom := make([]int, count+1)
	bucket := make([][]int, count+1)
	for i := 1; i <= count; i++ {
		semi[i] = i
		label[i] = i
	}
	var compress func(int)
	compress = func(v int) {
		if ancestor[ancestor[v]] == 0 {
			return
		}
		compress(ancestor[v])
		if semi[label[ancestor[v]]] < semi[label[v]] {
			label[v] = label[ancestor[v]]
		}
		ancestor[v] = ancestor[ancestor[v]]
	}
	eval := func(v int) int {
		if ancestor[v] == 0 {
			return label[v]
		}
		compress(v)
		return label[v]
	}
	for w := count; w >= 2; w-- {
		for _, v := range preds[w] {
			u := eval(v)
			if semi[u] < semi[w] {
				semi[w] = semi[u]
			}
		}
		bucket[semi[w]] = append(bucket[semi[w]], w)
		p := parent[w]
		ancestor[w] = p
		for _, v := range bucket[p] {
			u := eval(v)
			if semi[u] < semi[v] {
				dom[v] = u
			} else {
				dom[v] = p
			}
		}
		bucket[p] = nil
	}
	for w := 2; w <= count; w++ {
		if dom[w] != semi[w] {
			dom[w] = dom[dom[w]]
		}
	}
	for i := 1; i <= count; i++ {
		node := vertex[i]
		if i == 1 {
			idom[node] = 0
		} else {
			idom[node] = vertex[dom[i]]
		}
	}
	return idom
}

func computeCHKDom(n int, predsFn func(int) []int) []int {
	idom := make([]int, n)
	for i := range idom {
		idom[i] = -1
	}
	if n == 0 {
		return idom
	}
	idom[0] = 0
	intersect := func(b1, b2 int) int {
		f1, f2 := b1, b2
		steps := 0
		maxSteps := n*2 + 8
		for f1 != f2 {
			for f1 > f2 {
				next := idom[f1]
				if next < 0 || next >= f1 {
					return 0
				}
				f1 = next
				steps++
				if steps > maxSteps {
					return 0
				}
			}
			for f2 > f1 {
				next := idom[f2]
				if next < 0 || next >= f2 {
					return 0
				}
				f2 = next
				steps++
				if steps > maxSteps {
					return 0
				}
			}
		}
		return f1
	}
	maxIters := n*2 + 16
	for iter, changed := 0, true; changed && iter < maxIters; iter++ {
		changed = false
		for i := 1; i < n; i++ {
			newIdom := -1
			for _, p := range predsFn(i) {
				if p < 0 || idom[p] < 0 {
					continue
				}
				if newIdom < 0 {
					newIdom = p
				} else {
					newIdom = intersect(p, newIdom)
				}
			}
			if newIdom >= 0 && idom[i] != newIdom {
				idom[i] = newIdom
				changed = true
			}
		}
	}
	return idom
}

func (s *cStructurer) computePostDom() {
	vExit := s.n
	total := s.n + 1
	revSuccs := make([][]int, total)
	for u := 0; u < s.n; u++ {
		if len(s.succsIdx[u]) == 0 {
			revSuccs[vExit] = append(revSuccs[vExit], u)
			continue
		}
		for _, v := range s.succsIdx[u] {
			revSuccs[v] = append(revSuccs[v], u)
		}
	}
	// Ensure exitless loops connect into virtual exit so reverse postorder reaches every block.
	revReached := make([]bool, total)
	markReach := func(start int) {
		queue := []int{start}
		revReached[start] = true
		for head := 0; head < len(queue); head++ {
			cur := queue[head]
			for _, prev := range revSuccs[cur] {
				if !revReached[prev] {
					revReached[prev] = true
					queue = append(queue, prev)
				}
			}
		}
	}
	markReach(vExit)
	for u := s.n - 1; u >= 0; u-- {
		if !revReached[u] {
			revSuccs[vExit] = append(revSuccs[vExit], u)
			markReach(u)
		}
	}
	// Build reverse RPO from vExit along revSuccs.
	type frame struct {
		node int
		next int
	}
	vis := make([]bool, total)
	vis[vExit] = true
	var po []int
	stack := []frame{{node: vExit}}
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		succs := revSuccs[top.node]
		if top.next < len(succs) {
			nx := succs[top.next]
			top.next++
			if !vis[nx] {
				vis[nx] = true
				stack = append(stack, frame{node: nx})
			}
			continue
		}
		po = append(po, top.node)
		stack = stack[:len(stack)-1]
	}
	m := len(po)
	rRPO := make([]int, m)
	nodeToRRPO := make([]int, total)
	for i := range nodeToRRPO {
		nodeToRRPO[i] = -1
	}
	for i := 0; i < m; i++ {
		node := po[m-1-i]
		rRPO[i] = node
		nodeToRRPO[node] = i
	}
	// Reverse-CFG predecessors of node X are original forward successors of X (plus vExit if exit/connected).
	exitConn := make([]bool, total)
	for _, u := range revSuccs[vExit] {
		exitConn[u] = true
	}
	revPreds := make([][]int, m)
	for rr := 1; rr < m; rr++ {
		node := rRPO[rr]
		for _, nxt := range s.succsIdx[node] {
			if pi := nodeToRRPO[nxt]; pi >= 0 {
				revPreds[rr] = append(revPreds[rr], pi)
			}
		}
		if exitConn[node] {
			revPreds[rr] = append(revPreds[rr], 0)
		}
	}
	pdomSuccs := make([][]int, m)
	for rr := 1; rr < m; rr++ {
		for _, p := range revPreds[rr] {
			pdomSuccs[p] = append(pdomSuccs[p], rr)
		}
	}
	pdom := lengauerTarjanDom(m, func(i int) []int { return pdomSuccs[i] })
	rIn, rOut := buildTreeEuler(m, 0, func(i int) int { return pdom[i] })
	s.pdomIn = make([]int, s.n)
	s.pdomOut = make([]int, s.n)
	for i := range s.pdomIn {
		s.pdomIn[i] = -1
	}
	for rr := 1; rr < m; rr++ {
		node := rRPO[rr]
		s.pdomIn[node] = rIn[rr]
		s.pdomOut[node] = rOut[rr]
		pd := pdom[rr]
		if pd <= 0 || pd >= m {
			s.ipdomID[s.rpo[node].GetId()] = 0
		} else {
			pdNode := rRPO[pd]
			s.ipdomID[s.rpo[node].GetId()] = s.rpo[pdNode].GetId()
		}
	}
}

func buildTreeEuler(n, root int, parentFn func(int) int) (in, out []int) {
	in = make([]int, n)
	out = make([]int, n)
	for i := 0; i < n; i++ {
		in[i] = -1
	}
	if n == 0 || root < 0 || root >= n {
		return in, out
	}
	children := make([][]int, n)
	for i := 0; i < n; i++ {
		if i == root {
			continue
		}
		p := parentFn(i)
		if p >= 0 && p < n && p != i {
			children[p] = append(children[p], i)
		}
	}
	type frame struct {
		node int
		next int
	}
	timer := 0
	stack := []frame{{node: root}}
	in[root] = timer
	timer++
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		ch := children[top.node]
		if top.next < len(ch) {
			c := ch[top.next]
			top.next++
			in[c] = timer
			timer++
			stack = append(stack, frame{node: c})
			continue
		}
		out[top.node] = timer
		timer++
		stack = stack[:len(stack)-1]
	}
	return in, out
}

func (s *cStructurer) dominates(aIdx, bIdx int) bool {
	if aIdx < 0 || bIdx < 0 || aIdx >= s.n || bIdx >= s.n {
		return false
	}
	if aIdx == bIdx {
		return true
	}
	return s.domIn[aIdx] >= 0 && s.domIn[bIdx] >= 0 &&
		s.domIn[aIdx] <= s.domIn[bIdx] && s.domOut[bIdx] <= s.domOut[aIdx]
}

func (s *cStructurer) postDominates(pdID, nodeID int64) bool {
	if pdID == 0 || nodeID == 0 {
		return false
	}
	if pdID == nodeID {
		return true
	}
	aIdx, okA := s.rpoIdx[pdID]
	bIdx, okB := s.rpoIdx[nodeID]
	if !okA || !okB || len(s.pdomIn) != s.n {
		return false
	}
	return s.pdomIn[aIdx] >= 0 && s.pdomIn[bIdx] >= 0 &&
		s.pdomIn[aIdx] <= s.pdomIn[bIdx] && s.pdomOut[bIdx] <= s.pdomOut[aIdx]
}

func (s *cStructurer) findNaturalLoops() {
	for u := 0; u < s.n; u++ {
		for _, hIdx := range s.succsIdx[u] {
			if !s.dominates(hIdx, u) {
				continue
			}
			hid := s.rpo[hIdx].GetId()
			loop := s.loops[hid]
			if loop == nil {
				loop = &cLoopInfo{
					headerID:    hid,
					headerIdx:   hIdx,
					blocks:      []int{hIdx},
					exitTargets: make(map[int64]int),
				}
				s.loops[hid] = loop
				s.loopList = append(s.loopList, loop)
			}
			loop.latches = append(loop.latches, u)
		}
	}
	if len(s.loopList) == 0 {
		return
	}
	// All latches are known. Reuse one membership table for every loop,
	// with a fresh stamp so nested loops can share blocks independently.
	marks := make([]int, s.n)
	for i, loop := range s.loopList {
		stamp := i + 1
		marks[loop.headerIdx] = stamp
		for _, latch := range loop.latches {
			if marks[latch] != stamp {
				marks[latch] = stamp
				loop.blocks = append(loop.blocks, latch)
			}
		}
		// The block list doubles as a work queue. Do not walk backwards
		// through the header into its preheader.
		for head := 1; head < len(loop.blocks); head++ {
			for _, p := range s.predsIdx[loop.blocks[head]] {
				if marks[p] != stamp && s.dominates(loop.headerIdx, p) {
					marks[p] = stamp
					loop.blocks = append(loop.blocks, p)
				}
			}
		}
		// Keep private exit paths (every incoming edge starts inside the loop)
		// together with their shared continuation so multi-way exits can break
		// from one loop instead of leaking labels and duplicated continuations.
		incoming := make(map[int]int)
		for _, bi := range loop.blocks {
			for _, ti := range s.succsIdx[bi] {
				if marks[ti] != stamp {
					incoming[ti]++
				}
			}
		}
		var queue []int
		paths := make(map[int]int)
		for ti, n := range incoming {
			if n != len(s.predsIdx[ti]) {
				continue
			}
			queue = append(queue, ti)
			if outs := s.succsIdx[ti]; len(outs) == 1 {
				paths[outs[0]]++
				if n == 1 && incoming[outs[0]] != 0 && marks[ti] != stamp {
					marks[ti] = stamp
					loop.blocks = append(loop.blocks, ti)
				}
			}
		}
		follow := 0
		bestPaths := 1
		// Only joins reached by multiple private exits can be a follow.
		// Resolve ties by reverse postorder, independent of map iteration.
		for ti, count := range paths {
			if count < 2 || marks[ti] == stamp || count != len(s.predsIdx[ti]) {
				continue
			}
			if count > bestPaths || count == bestPaths && ti < follow {
				follow, bestPaths = ti, count
			}
		}
		if follow != 0 {
			for i := 0; i < len(queue); i++ {
				bi := queue[i]
				if marks[bi] != stamp {
					marks[bi] = stamp
					loop.blocks = append(loop.blocks, bi)
				}
				for _, ti := range s.succsIdx[bi] {
					if ti == follow || marks[ti] == stamp {
						continue
					}
					incoming[ti]++
					// The count only increases, so it reaches the full
					// predecessor count once, including the initial queue.
					if incoming[ti] == len(s.predsIdx[ti]) {
						queue = append(queue, ti)
					}
				}
			}
		}
		sort.Ints(loop.latches)
		sort.Ints(loop.blocks)
		for _, bi := range loop.blocks {
			for _, si := range s.succsIdx[bi] {
				if marks[si] != stamp {
					tid := s.rpo[si].GetId()
					loop.exitTargets[tid]++
				}
			}
		}
		if len(loop.exitTargets) == 1 {
			for tid := range loop.exitTargets {
				loop.followID = tid
			}
		} else if len(loop.exitTargets) > 1 {
			if pd := s.ipdomID[loop.headerID]; pd != 0 && loop.exitTargets[pd] > 0 {
				loop.followID = pd
			}
			if loop.followID == 0 {
				bestID := int64(0)
				bestCount := -1
				bestRPO := s.n
				for tid, cnt := range loop.exitTargets {
					ti := s.rpoIdx[tid]
					if cnt > bestCount || (cnt == bestCount && ti < bestRPO) {
						bestID = tid
						bestCount = cnt
						bestRPO = ti
					}
				}
				loop.followID = bestID
			}
		}
	}
}

func (s *cStructurer) collectEdgeCopies(from, to *ssa.BasicBlock) ([]phiCopy, bool) {
	if from == nil || to == nil || len(to.Phis) == 0 {
		return nil, false
	}
	var copies []phiCopy
	index, ok := s.e.lookupPredIndex(to, from.GetId())
	if !ok && len(to.Phis) > 0 {
		s.e.partial = true
		s.e.diags = append(s.e.diags, core.Diagnostic{
			Code:    "csource-phi-missing-pred",
			Message: fmt.Sprintf("function %s edge %s -> %s not found in target Preds", s.fn.GetName(), from.GetName(), to.GetName()),
		})
		return nil, true
	}
	if ok {
		for _, phiID := range to.Phis {
			value, ok := s.e.getValue(phiID)
			if !ok || value == nil {
				s.e.partial = true
				s.e.diags = append(s.e.diags, core.Diagnostic{
					Code:    "csource-phi-missing-value",
					Message: fmt.Sprintf("function %s block %s missing phi value %d", s.fn.GetName(), to.GetName(), phiID),
				})
				return nil, true
			}
			phi, ok := value.(*ssa.Phi)
			if !ok {
				continue
			}
			if index < 0 || index >= len(phi.Edge) {
				s.e.partial = true
				s.e.diags = append(s.e.diags, core.Diagnostic{
					Code:    "csource-phi-edge-mismatch",
					Message: fmt.Sprintf("function %s block %s phi %s(%d) has %d edges for pred %s (slot %d)", s.fn.GetName(), to.GetName(), phi.GetName(), phiID, len(phi.Edge), from.GetName(), index),
				})
				return nil, true
			}
			incoming, ok := s.e.getValue(phi.Edge[index])
			if !ok || incoming == nil {
				s.e.partial = true
				s.e.diags = append(s.e.diags, core.Diagnostic{
					Code:    "csource-phi-missing-value",
					Message: fmt.Sprintf("function %s block %s phi %s(%d) edge[%d] value %d missing", s.fn.GetName(), to.GetName(), phi.GetName(), phiID, index, phi.Edge[index]),
				})
				return nil, true
			}
			if s.e.deadPhis[phiID] {
				continue
			}
			lhs := s.e.valueName(phiID)
			phiType := s.e.valueType(phiID)
			isVec := phiType != nil && phiType.Kind == TypeVec128
			expr := s.e.expression(incoming)
			if isVec {
				s.e.hasVec128 = true
				expr = s.e.coerceExprToVec128(incoming, expr)
			} else if s.e.isVec128Value(incoming) {
				expr = fmt.Sprintf("((%s).u64[0])", expr)
			} else {
				expr = s.e.edgeCopyText(phiID, incoming)
				if cached, ok := s.e.cachedExpression(expr, phiType); ok {
					expr = cached
				}
			}
			if lhs == expr {
				continue
			}
			copies = append(copies, phiCopy{
				lhs:   s.e.assignmentName(phiID),
				typ:   CTypeName(phiType),
				expr:  expr,
				isVec: isVec,
			})
		}
	}
	return copies, false
}

func (s *cStructurer) writePhiCopies(indent string, copies []phiCopy) {
	if len(copies) == 0 {
		return
	}
	baseIndent := "    " + indent
	if len(copies) == 1 {
		c := copies[0]
		fmt.Fprintf(&s.e.out, "%s%s = %s;\n", baseIndent, c.lhs, c.expr)
		return
	}
	simple := true
	for _, c := range copies {
		if c.isVec {
			simple = false
			break
		}
	}
	if simple {
		moves := make([]edgeMove, 0, len(copies))
		for _, c := range copies {
			moves = append(moves, edgeMove{dst: c.lhs, rhs: c.expr})
		}
		for _, line := range s.e.parallelCopies(moves) {
			fmt.Fprintf(&s.e.out, "%s%s\n", baseIndent, line)
		}
		return
	}
	s.e.out.WriteString(baseIndent + "{\n")
	for i, c := range copies {
		if c.isVec {
			fmt.Fprintf(&s.e.out, "%s    %s __phi_%d = %s;\n", baseIndent, c.typ, i, c.expr)
		} else {
			fmt.Fprintf(&s.e.out, "%s    %s __phi_%d = (%s)(%s);\n", baseIndent, c.typ, i, c.typ, c.expr)
		}
	}
	for i, c := range copies {
		fmt.Fprintf(&s.e.out, "%s    %s = __phi_%d;\n", baseIndent, c.lhs, i)
	}
	s.e.out.WriteString(baseIndent + "}\n")
}

func (s *cStructurer) hasEdgeCopies(from, to *ssa.BasicBlock) bool {
	if from == nil || to == nil || len(to.Phis) == 0 {
		return false
	}
	index, ok := s.e.lookupPredIndex(to, from.GetId())
	if !ok {
		return true
	}
	for _, phiID := range to.Phis {
		if s.e.deadPhis[phiID] {
			continue
		}
		value, okV := s.e.getValue(phiID)
		if !okV || value == nil {
			return true
		}
		phi, okP := value.(*ssa.Phi)
		if !okP {
			continue
		}
		if index < 0 || index >= len(phi.Edge) {
			return true
		}
		inID := phi.Edge[index]
		incoming, okI := s.e.getValue(inID)
		if !okI || incoming == nil {
			return true
		}
		if inID == phiID {
			continue
		}
		if s.e.valueName(phiID) != s.e.expression(incoming) {
			return true
		}
	}
	return false
}

func (s *cStructurer) emitIndentedInst(indent string, fn func()) {
	if indent == "" {
		fn()
		return
	}
	s.stmtTmp.Reset()
	savedOut := s.e.out
	s.e.out = s.stmtTmp
	rangeStart := len(s.e.sourceRanges)
	fn()
	s.stmtTmp = s.e.out
	s.e.out = savedOut
	written := s.stmtTmp.Bytes()
	if len(written) == 0 {
		return
	}
	// Source ranges recorded by fn are offsets into the temporary buffer.
	// Each line is copied into the output with an indent prefix, so every
	// offset is moved by the output base plus the indents written before it.
	trackRanges := !s.e.skipSourceMap && len(s.e.sourceRanges) > rangeStart
	var lineTmp, lineOut []int
	pos := 0
	for pos < len(written) {
		nl := bytes.IndexByte(written[pos:], '\n')
		end := len(written)
		if nl >= 0 {
			end = pos + nl + 1
		}
		line := written[pos:end]
		if nl < 0 || len(line) > 1 {
			s.e.out.WriteString(indent)
		}
		if trackRanges {
			lineTmp = append(lineTmp, pos)
			lineOut = append(lineOut, s.e.out.Len())
		}
		s.e.out.Write(line)
		pos = end
	}
	if !trackRanges {
		return
	}
	translate := func(offset int) int {
		index := sort.Search(len(lineTmp), func(k int) bool { return lineTmp[k] > offset }) - 1
		if index < 0 {
			index = 0
		}
		return lineOut[index] + (offset - lineTmp[index])
	}
	for i := rangeStart; i < len(s.e.sourceRanges); i++ {
		r := &s.e.sourceRanges[i]
		r.start = translate(r.start)
		r.end = translate(r.end)
	}
}

func (s *cStructurer) emitBlockBodyStmts(block *ssa.BasicBlock, indent string) (term ssa.Instruction, terminatedByBranchExit bool) {
	s.e.curBlock = block.GetId()
	s.e.activeStorePlan = s.e.buildBlockStoreCoalescePlan(block)
	defer func() { s.e.activeStorePlan = nil }()

	emitEff := func(eff *ssamachine.Effect) {
		s.emitIndentedInst(indent, func() {
			s.e.effect(eff)
		})
	}
	if !s.e.startEmitted {
		for _, effect := range s.e.startEffect {
			emitEff(effect)
		}
		s.e.startEmitted = true
	}
	for _, effect := range s.e.blockStartEffects[block.GetId()] {
		emitEff(effect)
	}
	var copiedStore int64
	var foldedRemainder int64
	if len(s.e.effects[block.GetId()]) != 0 {
		s.emitIndentedInst(indent, func() {
			copiedStore = s.e.emitEffects(block.GetId(), block.Insts)
		})
	}
	for i, id := range block.Insts {
		if s.e.ctx != nil && s.e.ctx.Err() != nil {
			return nil, terminatedByBranchExit
		}
		instruction, ok := s.e.getInst(id)
		if !ok || instruction == nil {
			continue
		}
		switch inst := instruction.(type) {
		case *ssa.Panic:
			if info, okInfo := s.e.fn.GetValueById(inst.Info); okInfo {
				if c, okConst := info.(*ssa.ConstInst); okConst && c.GetRawValue() == "noreturn" {
					s.emitIndentedInst(indent, func() {
						s.e.flushHoisted(block)
						s.e.writeStatement("__builtin_unreachable();")
					})
					return nil, true
				}
			}
		case *ssa.If, *ssa.Jump, *ssa.Switch, *ssa.Return:
			s.emitIndentedInst(indent, func() { s.e.flushHoisted(block) })
			return inst, terminatedByBranchExit
		case ssa.Value:
			if id == foldedRemainder {
				continue
			}
			s.e.lineNotes = s.e.lineNotes[:0]
			start := s.e.out.Len()
			s.emitIndentedInst(indent, func() {
				if s.e.emitValue(inst) && i+1 < len(block.Insts) {
					if quot, ok := inst.(*ssa.BinOp); ok && quot.Op == ssa.OpDiv && s.e.pairedDeadRemainder(quot, block.Insts[i+1]) {
						foldedRemainder = block.Insts[i+1]
						s.e.pendingSource = append(s.e.pendingSource, foldedRemainder)
					}
				}
				if id == copiedStore {
					copiedStore = 0
				} else if len(s.e.effects[id]) != 0 {
					copiedStore = s.e.emitEffects(id, block.Insts[i+1:])
				}
				s.e.flushLineNotes()
			})
			s.e.markSource(start, s.e.out.Len(), id)
			if call, okCall := inst.(*ssa.Call); okCall {
				if callee, okCallee := s.e.getValue(call.Method); okCallee && callee != nil {
					cn := callee.GetName()
					if cn == "__reify_external_branch" || cn == "__reify_unresolved_branch" {
						terminatedByBranchExit = true
					}
				}
			}
		default:
			s.e.lineNotes = s.e.lineNotes[:0]
			start := s.e.out.Len()
			s.emitIndentedInst(indent, func() {
				if id == copiedStore {
					copiedStore = 0
				} else if len(s.e.effects[id]) != 0 {
					copiedStore = s.e.emitEffects(id, block.Insts[i+1:])
				}
				s.e.flushLineNotes()
			})
			s.e.markSource(start, s.e.out.Len(), id)
		}
	}
	s.emitIndentedInst(indent, func() { s.e.flushHoisted(block) })
	return nil, terminatedByBranchExit
}

func (s *cStructurer) emitEdgeJumpOrContinue(from, to *ssa.BasicBlock, indent string, stop int64, loopCtx *cLoopScope, suppressEndContinue bool) bool {
	if to == nil {
		reason := "missing-target"
		if from != nil {
			reason = fmt.Sprintf("missing-target-from-%s", from.GetName())
		}
		s.e.emitUnresolvedBranch("    "+indent, reason)
		return true
	}
	copies, bad := s.collectEdgeCopies(from, to)
	if bad {
		s.e.emitUnresolvedBranch("    "+indent, fmt.Sprintf("phi-edge-%s-to-%s", from.GetName(), to.GetName()))
		return true
	}
	s.writePhiCopies(indent, copies)
	tid := to.GetId()
	if loopCtx != nil {
		if tid == loopCtx.headerID {
			if !suppressEndContinue {
				fmt.Fprintf(&s.e.out, "    %scontinue;\n", indent)
			}
			return true
		}
		if loopCtx.followID != 0 && tid == loopCtx.followID && loopCtx.switchDepth == 0 {
			fmt.Fprintf(&s.e.out, "    %sbreak;\n", indent)
			return true
		}
	}
	if stop != 0 && tid == stop {
		if loopCtx != nil && loopCtx.switchDepth > 0 && loopCtx.switchFollowID != 0 && tid == loopCtx.switchFollowID {
			fmt.Fprintf(&s.e.out, "    %sbreak;\n", indent)
			return true
		}
		return false
	}
	ti, ok := s.rpoIdx[tid]
	if ok && !s.emitted[ti] && !s.inProgress[ti] {
		canInline := len(s.predsIdx[ti]) == 1
		if !canInline {
			if lp := s.loops[tid]; lp != nil && s.isLoopHeaderSingleExternalEntry(lp, from.GetId()) {
				canInline = true
			}
		}
		if canInline && s.checkStopPostDom(stop, tid, loopCtx) && inLoopScope(loopCtx, ti) {
			return s.emitRegion(to, stop, loopCtx, indent)
		}
	}
	if s.emitTailCopy(to, indent) {
		return true
	}
	if handled, term := s.emitClonedTail(from, to, indent, stop, loopCtx); handled {
		return term
	}
	s.usedLabels[tid] = true
	fmt.Fprintf(&s.e.out, "    %sgoto L_%s;\n", indent, sanitize(to.GetName()))
	return true
}

type cloneTailEntry struct {
	blk    *ssa.BasicBlock
	copies []phiCopy
}

func (s *cStructurer) blockInAnyLoop(idx int) bool {
	for _, lp := range s.loopList {
		if lp.blocks.contains(idx) {
			return true
		}
	}
	return false
}

// planCloneTail builds a short forward linear chain starting at to that ends
// at a return, the current loop header/follow block, or stop. Cloning such a
// chain at an edge removes the goto and the intermediate jumps; the caller's
// cloneBudget keeps code growth bounded.
func (s *cStructurer) planCloneTail(from, to *ssa.BasicBlock, stop int64, loopCtx *cLoopScope) ([]cloneTailEntry, int, bool) {
	if from == nil || to == nil || s.cloneBudget <= 0 {
		return nil, 0, false
	}
	if _, okF := s.rpoIdx[from.GetId()]; !okF {
		return nil, 0, false
	}
	const maxCloneSteps = 10
	var entries []cloneTailEntry
	seen := map[int64]bool{from.GetId(): true}
	cost := 0
	cur := to
	prevID := from.GetId()
	pending := []phiCopy(nil)
	escaped := false
	for step := 0; step < maxCloneSteps; step++ {
		if cur == nil {
			return nil, 0, false
		}
		cid := cur.GetId()
		if cid == 0 || seen[cid] {
			return nil, 0, false
		}
		ci, ok := s.rpoIdx[cid]
		if !ok || s.inProgress[ci] || s.loops[cid] != nil {
			return nil, 0, false
		}
		inside := inLoopScope(loopCtx, ci)
		if !inside {
			escaped = true
		}
		// The entry tail may have several predecessors. Keep the original
		// scope checks when it stays in the current loop. An out-of-scope
		// chain is only cloned when it ends in return, so no shared loop
		// exit is moved across the loop boundary.
		preds := s.predsIdx[ci]
		if escaped {
			for _, pi := range preds {
				if pi == s.rpoIdx[from.GetId()] {
					continue
				}
				if loopCtx == nil || !inLoopScope(loopCtx, pi) {
					return nil, 0, false
				}
			}
		}
		if step == 0 {
			if len(preds) == 0 {
				return nil, 0, false
			}
			if !escaped {
				for _, pi := range preds {
					if pi == s.rpoIdx[from.GetId()] {
						continue
					}
					if loopCtx == nil {
						if s.blockInAnyLoop(ci) || s.blockInAnyLoop(pi) {
							return nil, 0, false
						}
						continue
					}
					if !inLoopScope(loopCtx, pi) || s.inProgress[pi] {
						return nil, 0, false
					}
				}
			}
		} else if len(preds) != 1 || preds[0] != s.rpoIdx[prevID] {
			return nil, 0, false
		}
		cost += len(cur.Insts) + 1
		if cost > 256 || cost > s.cloneBudget {
			return nil, 0, false
		}
		last := s.lastBlockInst(cur)
		if last == nil {
			return nil, 0, false
		}
		entries = append(entries, cloneTailEntry{blk: cur, copies: pending})
		seen[cid] = true
		switch t := last.(type) {
		case *ssa.Return:
			return entries, cost, true
		case *ssa.Jump:
			nextID := t.To
			if nextID == 0 {
				return nil, 0, false
			}
			if !escaped {
				if stop != 0 && nextID == stop {
					return entries, cost, true
				}
				if loopCtx != nil {
					if nextID == loopCtx.headerID || (loopCtx.followID != 0 && nextID == loopCtx.followID && loopCtx.switchDepth == 0) {
						return entries, cost, true
					}
				}
			}
			nextBlk, _ := s.e.getBlock(nextID)
			if nextBlk == nil {
				return nil, 0, false
			}
			copies, bad := s.collectEdgeCopies(cur, nextBlk)
			if bad {
				return nil, 0, false
			}
			prevID = cid
			cur = nextBlk
			pending = copies
		default:
			return nil, 0, false
		}
	}
	return nil, 0, false
}

func (s *cStructurer) lastBlockInst(blk *ssa.BasicBlock) ssa.Instruction {
	if blk == nil || len(blk.Insts) == 0 {
		return nil
	}
	inst, ok := s.e.getInst(blk.Insts[len(blk.Insts)-1])
	if !ok {
		return nil
	}
	return inst
}

func (s *cStructurer) emitClonedTail(from, to *ssa.BasicBlock, indent string, stop int64, loopCtx *cLoopScope) (bool, bool) {
	entries, cost, ok := s.planCloneTail(from, to, stop, loopCtx)
	if !ok || len(entries) == 0 {
		return false, false
	}
	savedBlock := s.e.curBlock
	defer func() { s.e.curBlock = savedBlock }()
	for i, entry := range entries {
		if i > 0 && len(entry.copies) > 0 {
			s.writePhiCopies(indent, entry.copies)
		}
		term, branchExit := s.emitBlockBodyStmts(entry.blk, indent)
		if branchExit {
			s.cloneBudget -= cost
			return true, true
		}
		if i < len(entries)-1 {
			continue
		}
		switch t := term.(type) {
		case *ssa.Return:
			s.emitReturnStmt(indent, t)
			s.cloneBudget -= cost
			return true, true
		case *ssa.Jump:
			nextID := t.To
			if stop != 0 && nextID == stop {
				s.cloneBudget -= cost
				return true, false
			}
			if loopCtx != nil && nextID == loopCtx.headerID {
				fmt.Fprintf(&s.e.out, "    %scontinue;\n", indent)
				s.cloneBudget -= cost
				return true, true
			}
			if loopCtx != nil && loopCtx.followID != 0 && nextID == loopCtx.followID && loopCtx.switchDepth == 0 {
				fmt.Fprintf(&s.e.out, "    %sbreak;\n", indent)
				s.cloneBudget -= cost
				return true, true
			}
		}
	}
	return false, false
}

func inLoopScope(loopCtx *cLoopScope, idx int) bool {
	if loopCtx == nil || len(loopCtx.body) == 0 {
		return true
	}
	return loopCtx.body.contains(idx)
}

func (s *cStructurer) checkStopPostDom(stop, tid int64, loopCtx *cLoopScope) bool {
	if stop == 0 {
		return true
	}
	if loopCtx != nil && loopCtx.headerID != 0 && stop == loopCtx.headerID {
		return true
	}
	return s.postDominates(stop, tid)
}

func (s *cStructurer) canContinueAtMerge(ownerID, mergeID, stop int64, loopCtx *cLoopScope) bool {
	if mergeID == 0 || (stop != 0 && mergeID == stop) {
		return false
	}
	mi, ok := s.rpoIdx[mergeID]
	if !ok || s.emitted[mi] || s.inProgress[mi] {
		return false
	}
	if !inLoopScope(loopCtx, mi) {
		return false
	}
	oi, okO := s.rpoIdx[ownerID]
	if !okO {
		return false
	}
	return s.idom[mi] == oi || s.dominates(oi, mi) || (loopCtx != nil && loopCtx.body.contains(mi))
}

func (s *cStructurer) isLoopHeaderSingleExternalEntry(lp *cLoopInfo, fromID int64) bool {
	if lp == nil {
		return false
	}
	extCount := 0
	sawFrom := false
	for _, pi := range s.predsIdx[lp.headerIdx] {
		if lp.blocks.contains(pi) {
			continue
		}
		extCount++
		if s.rpo[pi].GetId() == fromID {
			sawFrom = true
		}
	}
	return extCount == 1 && sawFrom
}

func (s *cStructurer) emitEdgeOnly(from, to *ssa.BasicBlock, indent string, stop int64, loopCtx *cLoopScope, suppressEndContinue bool) bool {
	return s.emitEdgeJumpOrContinue(from, to, indent, stop, loopCtx, suppressEndContinue)
}

func (s *cStructurer) emitRegion(block *ssa.BasicBlock, stop int64, loopCtx *cLoopScope, indent string) bool {
	cur := block
	terminated := false
	for cur != nil {
		if s.e.ctx != nil && s.e.ctx.Err() != nil {
			return true
		}
		cid := cur.GetId()
		if stop != 0 && cid == stop {
			return false
		}
		ci, ok := s.rpoIdx[cid]
		if !ok {
			return true
		}
		if s.emitted[ci] || s.inProgress[ci] {
			if s.emitTailCopy(cur, indent) {
				return true
			}
			s.usedLabels[cid] = true
			fmt.Fprintf(&s.e.out, "    %sgoto L_%s;\n", indent, sanitize(cur.GetName()))
			return true
		}
		if lp := s.loops[cid]; lp != nil && (loopCtx == nil || loopCtx.headerID != cid) {
			next, loopTerm := s.emitLoop(lp, stop, loopCtx, indent)
			if loopTerm || next == nil {
				return loopTerm
			}
			cur = next
			continue
		}
		s.emitted[ci] = true
		s.labelSlots = append(s.labelSlots, labelSlot{
			blockID:    cid,
			byteOffset: s.e.out.Len(),
			indent:     indent,
		})
		term, branchExit := s.emitBlockBodyStmts(cur, indent)
		if branchExit {
			return true
		}
		switch inst := term.(type) {
		case *ssa.Return:
			s.emitReturnStmt(indent, inst)
			return true
		case *ssa.Jump:
			to, _ := s.e.getBlock(inst.To)
			if to == nil {
				s.e.emitUnresolvedBranch("    "+indent, fmt.Sprintf("missing-target-from-%s", cur.GetName()))
				return true
			}
			copies, bad := s.collectEdgeCopies(cur, to)
			if bad {
				s.e.emitUnresolvedBranch("    "+indent, fmt.Sprintf("phi-edge-%s-to-%s", cur.GetName(), to.GetName()))
				return true
			}
			s.writePhiCopies(indent, copies)
			tid := to.GetId()
			if loopCtx != nil {
				if tid == loopCtx.headerID {
					fmt.Fprintf(&s.e.out, "    %scontinue;\n", indent)
					return true
				}
				if loopCtx.followID != 0 && tid == loopCtx.followID && loopCtx.switchDepth == 0 {
					fmt.Fprintf(&s.e.out, "    %sbreak;\n", indent)
					return true
				}
			}
			if stop != 0 && tid == stop {
				if loopCtx != nil && loopCtx.switchDepth > 0 && loopCtx.switchFollowID != 0 && tid == loopCtx.switchFollowID {
					fmt.Fprintf(&s.e.out, "    %sbreak;\n", indent)
					return true
				}
				return false
			}
			ti, okT := s.rpoIdx[tid]
			if okT && !s.emitted[ti] && !s.inProgress[ti] {
				if inLoopScope(loopCtx, ti) {
					canFollow := len(s.predsIdx[ti]) == 1
					if !canFollow {
						if nextLp := s.loops[tid]; nextLp != nil && s.isLoopHeaderSingleExternalEntry(nextLp, cid) {
							canFollow = true
						}
					}
					if canFollow && s.checkStopPostDom(stop, tid, loopCtx) {
						cur = to
						continue
					}
				}
			}
			if s.emitTailCopy(to, indent) {
				return true
			}
			s.usedLabels[tid] = true
			fmt.Fprintf(&s.e.out, "    %sgoto L_%s;\n", indent, sanitize(to.GetName()))
			return true
		case *ssa.If:
			next, ifTerm := s.emitIfStructured(cur, inst, stop, loopCtx, indent)
			if ifTerm || next == nil {
				return ifTerm
			}
			cur = next
			continue
		case *ssa.Switch:
			next, swTerm := s.emitSwitchStructured(cur, inst, stop, loopCtx, indent)
			if swTerm || next == nil {
				return swTerm
			}
			cur = next
			continue
		default:
			if len(s.succsIdx[ci]) == 0 {
				if s.e.signatureReturnVoid() {
					fmt.Fprintf(&s.e.out, "    %sreturn;\n", indent)
				} else {
					fmt.Fprintf(&s.e.out, "    %sreturn %s;\n", indent, s.e.implicitReturnValue())
				}
				return true
			}
			return terminated
		}
	}
	return terminated
}

func (e *ssaEmitter) effectsAreInlinedReads(effects []*ssamachine.Effect) bool {
	for _, effect := range effects {
		if effect == nil || effect.Kind != ssamachine.Load || effect.Result == nil || !e.inlineLoads[effect.Result.GetId()] {
			return false
		}
	}
	return true
}

func (s *cStructurer) isCleanHeaderBlock(block *ssa.BasicBlock) (*ssa.If, string, bool) {
	if block == nil || len(block.Insts) == 0 || len(block.Insts) > 9 {
		return nil, "", false
	}
	if !s.e.startEmitted && len(s.e.startEffect) > 0 {
		return nil, "", false
	}
	if !s.e.effectsAreInlinedReads(s.e.effects[block.GetId()]) || !s.e.effectsAreInlinedReads(s.e.blockStartEffects[block.GetId()]) {
		return nil, "", false
	}
	if len(block.Phis) > 0 && len(s.predsIdx[s.rpoIdx[block.GetId()]]) == 1 {
		return nil, "", false
	}
	lastInst, ok := s.e.getInst(block.Insts[len(block.Insts)-1])
	if !ok {
		return nil, "", false
	}
	ifInst, ok := lastInst.(*ssa.If)
	if !ok || ifInst == nil || ifInst.True == ifInst.False {
		return nil, "", false
	}
	condVal, ok := s.e.getValue(ifInst.Cond)
	if !ok || condVal == nil {
		return nil, "", false
	}
	if _, okConst := s.e.evalConstBool(condVal, 0); okConst {
		return nil, "", false
	}
	var pureBuf [12]int64
	pureLen := 0
	for _, id := range block.Insts[:len(block.Insts)-1] {
		if !s.e.effectsAreInlinedReads(s.e.effects[id]) {
			return nil, "", false
		}
		if s.e.loadResultIDs[id] && !s.e.inlineLoads[id] {
			return nil, "", false
		}
		inst, ok := s.e.getInst(id)
		if !ok || inst == nil {
			continue
		}
		val, okVal := inst.(ssa.Value)
		if !okVal {
			return nil, "", false
		}
		if vt := s.e.valueType(id); vt != nil && vt.Kind == TypeVec128 {
			return nil, "", false
		}
		switch val.(type) {
		case *ssa.ConstInst, *ssa.TypeCast, *ssa.BinOp, *ssa.UnOp:
		case *ssa.Undefined:
			if !s.e.loadResultIDs[id] || !s.e.inlineLoads[id] {
				return nil, "", false
			}
		default:
			return nil, "", false
		}
		users := val.GetUsers()
		if len(users) > 2 {
			return nil, "", false
		}
		for _, u := range users {
			if u == nil || !containsInt64(block.Insts, u.GetId()) {
				return nil, "", false
			}
		}
		pureBuf[pureLen] = id
		pureLen++
	}
	expr := s.e.expressionWithUnfold(condVal, pureBuf[:pureLen])
	if expr == "" || len(expr) > 200 || strings.ContainsAny(expr, "/%") {
		return nil, "", false
	}
	return ifInst, expr, true
}

func (s *cStructurer) emitLoop(lp *cLoopInfo, stop int64, outerCtx *cLoopScope, indent string) (*ssa.BasicBlock, bool) {
	hid := lp.headerID
	hi := lp.headerIdx
	header := s.rpo[hi]
	s.inProgress[hi] = true
	s.emitted[hi] = true
	innerCtx := &cLoopScope{
		headerID: hid,
		followID: lp.followID,
		body:     lp.blocks,
	}

	var followBlk *ssa.BasicBlock
	if lp.followID != 0 {
		followBlk, _ = s.e.getBlock(lp.followID)
	}

	// Check clean top-tested while (cond) loop when header has no side effects,
	// one branch stays in the loop, the other exits to follow, and neither header
	// edge has PHI copies.
	innerExitsFollow := false
	for _, bi := range lp.blocks {
		if bi == hi {
			continue
		}
		for _, si := range s.succsIdx[bi] {
			if !lp.blocks.contains(si) && (lp.followID == 0 || s.rpo[si].GetId() == lp.followID) {
				innerExitsFollow = true
			}
		}
	}
	if ifInst, condExpr, clean := s.isCleanHeaderBlock(header); clean && condExpr != "0" && len(lp.blocks) > 1 && !innerExitsFollow {
		tBlk, _ := s.e.getBlock(ifInst.True)
		fBlk, _ := s.e.getBlock(ifInst.False)
		tIn := false
		if tBlk != nil {
			if ti, okT := s.rpoIdx[tBlk.GetId()]; okT && ti >= 0 && ti < s.n {
				tIn = lp.blocks.contains(ti)
			}
		}
		fIn := false
		if fBlk != nil {
			if fi, okF := s.rpoIdx[fBlk.GetId()]; okF && fi >= 0 && fi < s.n {
				fIn = lp.blocks.contains(fi)
			}
		}
		if tIn != fIn {
			var bodyStart, exitTarget *ssa.BasicBlock
			loopCond := condExpr
			if tIn {
				bodyStart = tBlk
				exitTarget = fBlk
			} else {
				bodyStart = fBlk
				exitTarget = tBlk
				loopCond = negateConditionExpr(condExpr)
				if cv, ok := s.e.getValue(ifInst.Cond); ok && cv != nil {
					loopCond = s.e.branchCondition(cv, true)
				}
			}
			if (lp.followID == 0 || (exitTarget != nil && exitTarget.GetId() == lp.followID)) &&
				!s.hasEdgeCopies(header, bodyStart) &&
				!s.hasEdgeCopies(header, exitTarget) {
				s.labelSlots = append(s.labelSlots, labelSlot{
					blockID:    hid,
					byteOffset: s.e.out.Len(),
					indent:     indent,
				})
				fmt.Fprintf(&s.e.out, "    %swhile (%s) {\n", indent, conditionTextForParens(loopCond))
				bodyIndent := indent + "    "
				bodyTerm := s.emitRegion(bodyStart, hid, innerCtx, bodyIndent)
				for _, bi := range lp.blocks {
					if !s.emitted[bi] {
						if !bodyTerm {
							fmt.Fprintf(&s.e.out, "    %scontinue;\n", bodyIndent)
						}
						bodyTerm = s.emitRegion(s.rpo[bi], hid, innerCtx, bodyIndent)
					}
				}
				s.inProgress[hi] = false
				fmt.Fprintf(&s.e.out, "    %s}\n", indent)
				return s.afterLoop(lp, exitTarget, followBlk, stop, outerCtx, indent)
			}
		}
	}

	// Check bottom-tested do { ... } while (cond); for single-latch self-loops (or latch == body end).
	if len(lp.latches) == 1 {
		li := lp.latches[0]
		latch := s.rpo[li]
		if latch.GetId() == hid {
			// Single-block loop H -> {H, exit}
			if ifInst, condExpr, okIf := s.findBlockEndIf(header); okIf {
				tID, fID := ifInst.True, ifInst.False
				if (tID == hid && fID != hid) || (fID == hid && tID != hid) {
					exitID := fID
					loopCond := condExpr
					if fID == hid {
						exitID = tID
						loopCond = negateConditionExpr(condExpr)
						if cv, ok := s.e.getValue(ifInst.Cond); ok && cv != nil {
							loopCond = s.e.branchCondition(cv, true)
						}
					}
					exitBlk, _ := s.e.getBlock(exitID)
					if (len(header.Insts) > 1 || len(header.Phis) > 0) && loopCond != "0" && !s.hasEdgeCopies(header, exitBlk) && s.canEmitDoWhileBackCopiesSafely(header, lp, condExpr) {
						copies, bad := s.collectEdgeCopies(header, header)
						if !bad {
							s.labelSlots = append(s.labelSlots, labelSlot{
								blockID:    hid,
								byteOffset: s.e.out.Len(),
								indent:     indent,
							})
							fmt.Fprintf(&s.e.out, "    %sdo {\n", indent)
							bodyIndent := indent + "    "
							s.e.stmtValues[ifInst.Cond] = true
							_, _ = s.emitBlockBodyStmts(header, bodyIndent)
							s.writePhiCopies(bodyIndent, copies)
							s.inProgress[hi] = false
							fmt.Fprintf(&s.e.out, "    %s} while (%s);\n", indent, conditionTextForParens(loopCond))
							return s.afterLoop(lp, exitBlk, followBlk, stop, outerCtx, indent)
						}
					}
				}
			}
		}
	}

	// Multi-block bottom-tested loop: when every path in the body reaches one
	// latch whose branch selects between the header and the follow block, emit
	// do { ... } while (cond). Backedge copies are placed after the condition
	// operands are read; reject when they would change a condition variable.
	if len(lp.latches) == 1 && lp.followID != 0 && len(lp.exitTargets) == 1 {
		li := lp.latches[0]
		latch := s.rpo[li]
		if ifInst, condExpr, okIf := s.findBlockEndIf(latch); latch.GetId() != hid && len(latch.Phis) == 0 && okIf && condExpr != "" && len(condExpr) <= 200 {
			loopOK := true
			for _, bi := range lp.blocks {
				if bi == li {
					continue
				}
				for _, si := range s.succsIdx[bi] {
					if !lp.blocks.contains(si) {
						loopOK = false
						break
					}
				}
				if !loopOK {
					break
				}
			}
			exitID := int64(0)
			loopCond := condExpr
			if ifInst.True == hid && ifInst.False != hid {
				exitID = ifInst.False
			} else if ifInst.False == hid && ifInst.True != hid {
				exitID = ifInst.True
				loopCond = negateConditionExpr(condExpr)
				if cv, ok := s.e.getValue(ifInst.Cond); ok && cv != nil {
					loopCond = s.e.branchCondition(cv, true)
				}
			} else {
				loopOK = false
			}
			if loopOK && exitID == lp.followID && loopCond != "0" {
				copies, bad := s.collectEdgeCopies(latch, header)
				used := collectUsedIdentifiers(loopCond)
				if !bad {
					for _, cp := range copies {
						if used[cp.lhs] {
							bad = true
							break
						}
					}
				}
				if !bad {
					s.labelSlots = append(s.labelSlots, labelSlot{
						blockID:    hid,
						byteOffset: s.e.out.Len(),
						indent:     indent,
					})
					fmt.Fprintf(&s.e.out, "    %sdo {\n", indent)
					bodyIndent := indent + "    "
					s.emitted[hi] = false
					s.inProgress[hi] = false
					slotStart := len(s.labelSlots)
					bodyTerm := s.emitRegion(header, latch.GetId(), innerCtx, bodyIndent)
					for si := slotStart; si < len(s.labelSlots); si++ {
						if s.labelSlots[si].blockID == hid {
							s.labelSlots = append(s.labelSlots[:si], s.labelSlots[si+1:]...)
							break
						}
					}
					s.emitted[hi] = true
					s.inProgress[hi] = true
					if !bodyTerm {
						s.emitted[li] = true
						s.labelSlots = append(s.labelSlots, labelSlot{
							blockID:    latch.GetId(),
							byteOffset: s.e.out.Len(),
							indent:     bodyIndent,
						})
						term, branchExit := s.emitBlockBodyStmts(latch, bodyIndent)
						if !branchExit && term == ifInst {
							s.writePhiCopies(bodyIndent, copies)
							s.inProgress[hi] = false
							fmt.Fprintf(&s.e.out, "    %s} while (%s);\n", indent, conditionTextForParens(loopCond))
							exitBlk, _ := s.e.getBlock(exitID)
							return s.afterLoop(lp, exitBlk, followBlk, stop, outerCtx, indent)
						}
					}
					s.inProgress[hi] = false
				}
			}
		}
	}

	// General natural loop: while (1) { ... }
	s.labelSlots = append(s.labelSlots, labelSlot{
		blockID:    hid,
		byteOffset: s.e.out.Len(),
		indent:     indent,
	})
	fmt.Fprintf(&s.e.out, "    %swhile (1) {\n", indent)
	bodyIndent := indent + "    "
	term, branchExit := s.emitBlockBodyStmts(header, bodyIndent)
	bodyTerm := branchExit
	if !branchExit {
		switch inst := term.(type) {
		case *ssa.Return:
			s.emitReturnStmt(bodyIndent, inst)
			bodyTerm = true
		case *ssa.Jump:
			to, _ := s.e.getBlock(inst.To)
			bodyTerm = s.emitEdgeJumpOrContinue(header, to, bodyIndent, hid, innerCtx, true)
		case *ssa.If:
			next, ifTerm := s.emitIfStructured(header, inst, hid, innerCtx, bodyIndent)
			if ifTerm {
				bodyTerm = true
			} else if next != nil && next.GetId() != hid {
				bodyTerm = s.emitRegion(next, hid, innerCtx, bodyIndent)
			}
		case *ssa.Switch:
			next, swTerm := s.emitSwitchStructured(header, inst, hid, innerCtx, bodyIndent)
			if swTerm {
				bodyTerm = true
			} else if next != nil && next.GetId() != hid {
				bodyTerm = s.emitRegion(next, hid, innerCtx, bodyIndent)
			}
		}
	}
	// Emit any loop-body blocks not yet reached by header's inlined paths.
	for _, bi := range lp.blocks {
		if !s.emitted[bi] {
			if !bodyTerm {
				fmt.Fprintf(&s.e.out, "    %scontinue;\n", bodyIndent)
			}
			bodyTerm = s.emitRegion(s.rpo[bi], hid, innerCtx, bodyIndent)
		}
	}
	s.inProgress[hi] = false
	fmt.Fprintf(&s.e.out, "    %s}\n", indent)
	return s.afterLoop(lp, followBlk, followBlk, stop, outerCtx, indent)
}

func (s *cStructurer) canEmitDoWhileBackCopiesSafely(header *ssa.BasicBlock, lp *cLoopInfo, condExpr string) bool {
	if len(header.Phis) == 0 {
		return true
	}
	index, ok := s.e.lookupPredIndex(header, header.GetId())
	if !ok {
		return false
	}
	usedIdents := collectUsedIdentifiers(condExpr)
	for _, phiID := range header.Phis {
		if s.e.deadPhis[phiID] {
			continue
		}
		val, ok := s.e.getValue(phiID)
		if !ok || val == nil {
			continue
		}
		phi, ok := val.(*ssa.Phi)
		if !ok || index < 0 || index >= len(phi.Edge) {
			continue
		}
		if phi.Edge[index] == phiID {
			continue
		}
		lhs := s.e.valueName(phiID)
		if s.e.effectUsedIDs[phiID] || usedIdents[lhs] {
			return false
		}
		for _, u := range phi.GetUsers() {
			if u == nil {
				continue
			}
			ub := u.GetBlock()
			if ub == nil {
				return false
			}
			if _, isPhi := u.(*ssa.Phi); isPhi {
				if ui, okU := s.rpoIdx[ub.GetId()]; !okU || !lp.blocks.contains(ui) {
					return false
				}
				continue
			}
			if ui, okU := s.rpoIdx[ub.GetId()]; !okU || !lp.blocks.contains(ui) {
				return false
			}
		}
	}
	return true
}

func (s *cStructurer) afterLoop(lp *cLoopInfo, exitBlk, followBlk *ssa.BasicBlock, stop int64, outerCtx *cLoopScope, indent string) (*ssa.BasicBlock, bool) {
	if len(lp.exitTargets) == 0 {
		return nil, true
	}
	next := followBlk
	if next == nil {
		next = exitBlk
	}
	if next == nil || (stop != 0 && next.GetId() == stop) {
		return nil, false
	}
	if outerCtx != nil && outerCtx.headerID != 0 && next.GetId() == outerCtx.headerID {
		fmt.Fprintf(&s.e.out, "    %scontinue;\n", indent)
		return nil, true
	}
	ni, ok := s.rpoIdx[next.GetId()]
	if ok && !s.emitted[ni] && !s.inProgress[ni] && inLoopScope(outerCtx, ni) {
		allPredsInLoop := true
		for _, pi := range s.predsIdx[ni] {
			if !s.emitted[pi] && !lp.blocks.contains(pi) {
				allPredsInLoop = false
				break
			}
		}
		if (len(s.predsIdx[ni]) == 1 || allPredsInLoop || s.dominates(lp.headerIdx, ni)) && s.checkStopPostDom(stop, next.GetId(), outerCtx) {
			return next, false
		}
	}
	if outerCtx != nil && next.GetId() == outerCtx.followID && outerCtx.switchDepth == 0 {
		fmt.Fprintf(&s.e.out, "    %sbreak;\n", indent)
		return nil, true
	}
	if s.emitTailCopy(next, indent) {
		return nil, true
	}
	s.usedLabels[next.GetId()] = true
	fmt.Fprintf(&s.e.out, "    %sgoto L_%s;\n", indent, sanitize(next.GetName()))
	return nil, true
}

func (s *cStructurer) findBlockEndIf(block *ssa.BasicBlock) (*ssa.If, string, bool) {
	if block == nil || len(block.Insts) == 0 {
		return nil, "", false
	}
	last, ok := s.e.getInst(block.Insts[len(block.Insts)-1])
	if !ok {
		return nil, "", false
	}
	ifInst, ok := last.(*ssa.If)
	if !ok || ifInst == nil || ifInst.True == ifInst.False {
		return nil, "", false
	}
	cond, ok := s.e.getValue(ifInst.Cond)
	if !ok || cond == nil {
		return nil, "", false
	}
	if _, okC := s.e.evalConstBool(cond, 0); okC {
		return nil, "", false
	}
	s.e.pendingSource = append(s.e.pendingSource, ifInst.GetId())
	return ifInst, s.e.expression(cond), true
}

func (s *cStructurer) emitIfStructured(block *ssa.BasicBlock, instruction *ssa.If, stop int64, loopCtx *cLoopScope, indent string) (*ssa.BasicBlock, bool) {
	s.e.pendingSource = append(s.e.pendingSource, instruction.GetId())
	condition, ok := s.e.getValue(instruction.Cond)
	if !ok || condition == nil {
		s.e.emitUnresolvedBranch("    "+indent, "missing-condition")
		return nil, true
	}
	trueBlock, _ := s.e.getBlock(instruction.True)
	falseBlock, _ := s.e.getBlock(instruction.False)
	if instruction.True == instruction.False {
		term := s.emitEdgeJumpOrContinue(block, trueBlock, indent, stop, loopCtx, false)
		return nil, term
	}
	if bv, okConst := s.e.evalConstBool(condition, 0); okConst {
		target := falseBlock
		if bv {
			target = trueBlock
		}
		term := s.emitEdgeJumpOrContinue(block, target, indent, stop, loopCtx, false)
		return nil, term
	}

	// 1. Fold >= 4-arm equality cascade into a C switch.
	if swNext, swTerm, okCascade := s.tryEmitEqualityCascadeSwitch(block, instruction, stop, loopCtx, indent); okCascade {
		return swNext, swTerm
	}

	// 2. Fold short-circuit && / || chains cleanly when RHS block is single-pred & pure.
	condText := s.e.branchCondition(condition, false)
	curBlock := block
	curIf := instruction
	for steps := 0; steps < 8; steps++ {
		tb, _ := s.e.getBlock(curIf.True)
		fb, _ := s.e.getBlock(curIf.False)
		folded := false
		if tb != nil && fb != nil {
			tbi, okT := s.rpoIdx[tb.GetId()]
			fbi, okF := s.rpoIdx[fb.GetId()]
			if okT && !s.emitted[tbi] && !s.inProgress[tbi] && inLoopScope(loopCtx, tbi) &&
				(stop == 0 || tb.GetId() != stop) &&
				(loopCtx == nil || (tb.GetId() != loopCtx.followID && tb.GetId() != loopCtx.headerID)) &&
				!s.usedLabels[tb.GetId()] && len(s.predsIdx[tbi]) == 1 &&
				s.loops[tb.GetId()] == nil && !s.hasEdgeCopies(curBlock, tb) {
				if rhsIf, rhsExpr, clean := s.isCleanHeaderBlock(tb); clean {
					if rhsIf.False == fb.GetId() && !s.hasEdgeCopies(curBlock, fb) && !s.hasEdgeCopies(tb, fb) {
						condText = fmt.Sprintf("(%s && %s)", condText, rhsExpr)
						s.emitted[tbi] = true
						curBlock = tb
						curIf = rhsIf
						folded = true
					} else if rhsIf.True == fb.GetId() && !s.hasEdgeCopies(curBlock, fb) && !s.hasEdgeCopies(tb, fb) {
						condText = fmt.Sprintf("(%s && !(%s))", condText, rhsExpr)
						s.emitted[tbi] = true
						curBlock = tb
						curIf = &ssa.If{Cond: rhsIf.Cond, True: rhsIf.False, False: rhsIf.True}
						folded = true
					}
				}
			}
			// A || B: cur.False -> B (clean single-pred), cur.True == B.True (or B.False), no phi copies to shared True
			if !folded && okF && !s.emitted[fbi] && !s.inProgress[fbi] && inLoopScope(loopCtx, fbi) &&
				(stop == 0 || fb.GetId() != stop) &&
				(loopCtx == nil || (fb.GetId() != loopCtx.followID && fb.GetId() != loopCtx.headerID)) &&
				!s.usedLabels[fb.GetId()] && len(s.predsIdx[fbi]) == 1 &&
				s.loops[fb.GetId()] == nil && !s.hasEdgeCopies(curBlock, fb) {
				if rhsIf, rhsExpr, clean := s.isCleanHeaderBlock(fb); clean {
					if rhsIf.True == tb.GetId() && !s.hasEdgeCopies(curBlock, tb) && !s.hasEdgeCopies(fb, tb) {
						condText = fmt.Sprintf("(%s || %s)", condText, rhsExpr)
						s.emitted[fbi] = true
						curBlock = fb
						curIf = rhsIf
						folded = true
					} else if rhsIf.False == tb.GetId() && !s.hasEdgeCopies(curBlock, tb) && !s.hasEdgeCopies(fb, tb) {
						condText = fmt.Sprintf("(%s || !(%s))", condText, rhsExpr)
						s.emitted[fbi] = true
						curBlock = fb
						curIf = &ssa.If{Cond: rhsIf.Cond, True: rhsIf.False, False: rhsIf.True}
						folded = true
					}
				}
			}
		}
		if !folded {
			break
		}
	}
	// If curBlock changed because of short-circuit folding, note curBlock's True/False may differ from block's.
	trueBlock, _ = s.e.getBlock(curIf.True)
	falseBlock, _ = s.e.getBlock(curIf.False)

	// Guarded early return / loop break / loop continue on one side -> flatten continuation without else!
	tIsExit := s.isLoopEarlyExitTarget(trueBlock, loopCtx)
	fIsExit := s.isLoopEarlyExitTarget(falseBlock, loopCtx)
	if loopCtx == nil {
		if !fIsExit && s.blockJumpsTo(trueBlock, falseBlock) && s.isDirectExitTarget(falseBlock) {
			fIsExit = true
		}
		if !tIsExit && s.blockJumpsTo(falseBlock, trueBlock) && s.isDirectExitTarget(trueBlock) {
			tIsExit = true
		}
	}
	if tIsExit && fIsExit && loopCtx != nil {
		if trueBlock != nil && trueBlock.GetId() == loopCtx.headerID {
			fmt.Fprintf(&s.e.out, "    %sif (%s) {\n", indent, conditionTextForParens(condText))
			s.emitEdgeJumpOrContinue(curBlock, trueBlock, indent+"    ", stop, loopCtx, false)
			fmt.Fprintf(&s.e.out, "    %s}\n", indent)
			term := s.emitEdgeJumpOrContinue(curBlock, falseBlock, indent, stop, loopCtx, false)
			return nil, term
		}
		if falseBlock != nil && falseBlock.GetId() == loopCtx.headerID {
			negCond := negateConditionExpr(condText)
			if curIf == instruction {
				negCond = s.e.branchCondition(condition, true)
			}
			fmt.Fprintf(&s.e.out, "    %sif (%s) {\n", indent, conditionTextForParens(negCond))
			s.emitEdgeJumpOrContinue(curBlock, falseBlock, indent+"    ", stop, loopCtx, false)
			fmt.Fprintf(&s.e.out, "    %s}\n", indent)
			term := s.emitEdgeJumpOrContinue(curBlock, trueBlock, indent, stop, loopCtx, false)
			return nil, term
		}
	}
	if tIsExit != fIsExit {
		if tIsExit {
			guardCond := condText
			if loopCtx == nil && curIf == instruction {
				guardCond = s.e.branchCondition(condition, false)
			}
			fmt.Fprintf(&s.e.out, "    %sif (%s) {\n", indent, conditionTextForParens(guardCond))
			s.emitEdgeJumpOrContinue(curBlock, trueBlock, indent+"    ", stop, loopCtx, false)
			fmt.Fprintf(&s.e.out, "    %s}\n", indent)
			term := s.emitEdgeJumpOrContinue(curBlock, falseBlock, indent, stop, loopCtx, false)
			return nil, term
		}
		guardCond := negateConditionExpr(condText)
		if loopCtx == nil && curIf == instruction {
			guardCond = s.e.branchCondition(condition, true)
		}
		fmt.Fprintf(&s.e.out, "    %sif (%s) {\n", indent, conditionTextForParens(guardCond))
		s.emitEdgeJumpOrContinue(curBlock, falseBlock, indent+"    ", stop, loopCtx, false)
		fmt.Fprintf(&s.e.out, "    %s}\n", indent)
		term := s.emitEdgeJumpOrContinue(curBlock, trueBlock, indent, stop, loopCtx, false)
		return nil, term
	}

	// Compute structured merge block via ipdom of block.
	mergeID := s.ipdomID[block.GetId()]
	if stop != 0 && mergeID != 0 && !(loopCtx != nil && loopCtx.headerID != 0 && stop == loopCtx.headerID) && !s.postDominates(stop, mergeID) && mergeID != stop {
		mergeID = stop
	}
	if loopCtx != nil && len(loopCtx.body) > 0 && mergeID != 0 {
		if mi, okM := s.rpoIdx[mergeID]; !okM || !loopCtx.body.contains(mi) {
			if mergeID != loopCtx.followID && mergeID != loopCtx.headerID {
				mergeID = stop
			}
		}
	}
	armStop := stop
	if s.canContinueAtMerge(block.GetId(), mergeID, stop, loopCtx) {
		armStop = mergeID
	} else {
		mergeID = 0
	}

	// Avoid empty if { } else { F } when True arm falls straight into armStop without copies.
	if trueBlock != nil && armStop != 0 && trueBlock.GetId() == armStop && !s.hasEdgeCopies(curBlock, trueBlock) &&
		falseBlock != nil && (falseBlock.GetId() != armStop || s.hasEdgeCopies(curBlock, falseBlock)) {
		negCond := negateConditionExpr(condText)
		if curIf == instruction {
			negCond = s.e.branchCondition(condition, true)
		}
		fmt.Fprintf(&s.e.out, "    %sif (%s) {\n", indent, conditionTextForParens(negCond))
		_ = s.emitEdgeJumpOrContinue(curBlock, falseBlock, indent+"    ", armStop, loopCtx, false)
		fmt.Fprintf(&s.e.out, "    %s}\n", indent)
		return s.continueAtMerge(block.GetId(), mergeID, stop, loopCtx, indent)
	}

	// Build flat if / else if / else chain whenever else branch is a clean single-pred branch sharing armStop.
	fmt.Fprintf(&s.e.out, "    %sif (%s) {\n", indent, conditionTextForParens(condText))
	tTerm := s.emitEdgeJumpOrContinue(curBlock, trueBlock, indent+"    ", armStop, loopCtx, false)
	elsePred := curBlock
	elseBlk := falseBlock
	elseChainCount := 0
	for elseBlk != nil && elseChainCount < 64 &&
		(armStop == 0 || elseBlk.GetId() != armStop) {
		ebi, okE := s.rpoIdx[elseBlk.GetId()]
		if !okE || s.emitted[ebi] || s.inProgress[ebi] || !inLoopScope(loopCtx, ebi) ||
			(stop != 0 && elseBlk.GetId() == stop) ||
			(loopCtx != nil && (elseBlk.GetId() == loopCtx.followID || elseBlk.GetId() == loopCtx.headerID)) ||
			s.usedLabels[elseBlk.GetId()] ||
			len(s.predsIdx[ebi]) != 1 || s.loops[elseBlk.GetId()] != nil || s.hasEdgeCopies(elsePred, elseBlk) {
			break
		}
		if nextIf, nextCond, clean := s.isCleanHeaderBlock(elseBlk); clean {
			nextMerge := s.ipdomID[elseBlk.GetId()]
			if armStop == 0 || nextMerge == armStop || nextMerge == 0 || s.postDominates(armStop, nextMerge) {
				s.emitted[ebi] = true
				fmt.Fprintf(&s.e.out, "    %s} else if (%s) {\n", indent, conditionTextForParens(nextCond))
				ntBlk, _ := s.e.getBlock(nextIf.True)
				_ = s.emitEdgeJumpOrContinue(elseBlk, ntBlk, indent+"    ", armStop, loopCtx, false)
				elsePred = elseBlk
				elseBlk, _ = s.e.getBlock(nextIf.False)
				elseChainCount++
				continue
			}
		}
		break
	}
	omitElse := elseBlk != nil && armStop != 0 && elseBlk.GetId() == armStop && !s.hasEdgeCopies(elsePred, elseBlk)
	if !omitElse {
		if tTerm && mergeID == 0 && stop == 0 && loopCtx == nil && elseChainCount == 0 {
			fmt.Fprintf(&s.e.out, "    %s}\n", indent)
			term := s.emitEdgeJumpOrContinue(elsePred, elseBlk, indent, stop, loopCtx, false)
			return nil, term
		}
		fmt.Fprintf(&s.e.out, "    %s} else {\n", indent)
		_ = s.emitEdgeJumpOrContinue(elsePred, elseBlk, indent+"    ", armStop, loopCtx, false)
		fmt.Fprintf(&s.e.out, "    %s}\n", indent)
	} else {
		fmt.Fprintf(&s.e.out, "    %s}\n", indent)
	}
	return s.continueAtMerge(block.GetId(), mergeID, stop, loopCtx, indent)
}

func (s *cStructurer) continueAtMerge(ownerID, mergeID, stop int64, loopCtx *cLoopScope, indent string) (*ssa.BasicBlock, bool) {
	if mergeID == 0 || (stop != 0 && mergeID == stop) {
		return nil, false
	}
	mi, ok := s.rpoIdx[mergeID]
	if !ok {
		return nil, false
	}
	if s.emitted[mi] || s.inProgress[mi] {
		blk, _ := s.e.getBlock(mergeID)
		if blk != nil && s.emitTailCopy(blk, indent) {
			return nil, true
		}
		s.usedLabels[mergeID] = true
		if blk != nil {
			fmt.Fprintf(&s.e.out, "    %sgoto L_%s;\n", indent, sanitize(blk.GetName()))
			return nil, true
		}
		return nil, false
	}
	if !inLoopScope(loopCtx, mi) {
		if loopCtx.followID != 0 && mergeID == loopCtx.followID && loopCtx.switchDepth == 0 {
			fmt.Fprintf(&s.e.out, "    %sbreak;\n", indent)
			return nil, true
		}
		blk, _ := s.e.getBlock(mergeID)
		if blk != nil && s.emitTailCopy(blk, indent) {
			return nil, true
		}
		s.usedLabels[mergeID] = true
		if blk != nil {
			fmt.Fprintf(&s.e.out, "    %sgoto L_%s;\n", indent, sanitize(blk.GetName()))
			return nil, true
		}
		return nil, false
	}
	oi := s.rpoIdx[ownerID]
	if s.idom[mi] == oi {
		blk, _ := s.e.getBlock(mergeID)
		return blk, false
	}
	blk, _ := s.e.getBlock(mergeID)
	if blk != nil && s.emitTailCopy(blk, indent) {
		return nil, true
	}
	s.usedLabels[mergeID] = true
	if blk != nil {
		fmt.Fprintf(&s.e.out, "    %sgoto L_%s;\n", indent, sanitize(blk.GetName()))
		return nil, true
	}
	return nil, false
}

func (s *cStructurer) blockJumpsTo(block, target *ssa.BasicBlock) bool {
	if block == nil || target == nil || len(block.Insts) == 0 {
		return false
	}
	last, ok := s.e.getInst(block.Insts[len(block.Insts)-1])
	if !ok || last == nil {
		return false
	}
	jump, ok := last.(*ssa.Jump)
	return ok && jump.To == target.GetId()
}

func (s *cStructurer) isDirectExitTarget(target *ssa.BasicBlock) bool {
	if target == nil || len(target.Insts) == 0 {
		return false
	}
	if ti, ok := s.rpoIdx[target.GetId()]; ok && (s.emitted[ti] || s.inProgress[ti]) {
		return false
	}
	last, ok := s.e.getInst(target.Insts[len(target.Insts)-1])
	if !ok || last == nil {
		return false
	}
	_, isReturn := last.(*ssa.Return)
	return isReturn
}

func (s *cStructurer) isLoopEarlyExitTarget(target *ssa.BasicBlock, loopCtx *cLoopScope) bool {
	if loopCtx == nil || len(loopCtx.body) == 0 || target == nil {
		return false
	}
	cur := target
	for depth := 0; depth < 8 && cur != nil; depth++ {
		ci, ok := s.rpoIdx[cur.GetId()]
		if !ok {
			return false
		}
		if cur.GetId() == loopCtx.headerID || !loopCtx.body.contains(ci) {
			return true
		}
		if len(cur.Insts) == 0 {
			return false
		}
		last, ok := s.e.getInst(cur.Insts[len(cur.Insts)-1])
		if !ok || last == nil {
			return false
		}
		switch inst := last.(type) {
		case *ssa.Return:
			return true
		case *ssa.Jump:
			next, _ := s.e.getBlock(inst.To)
			cur = next
		default:
			return false
		}
	}
	return false
}

func (s *cStructurer) emitSwitchStructured(block *ssa.BasicBlock, instruction *ssa.Switch, stop int64, loopCtx *cLoopScope, indent string) (*ssa.BasicBlock, bool) {
	cond, ok := s.e.getValue(instruction.Cond)
	if !ok || cond == nil {
		fmt.Fprintf(&s.e.out, "    %sreturn %s;\n", indent, s.e.implicitReturnValue())
		return nil, true
	}
	type switchGroup struct {
		destID int64
		cases  []uint64
	}
	groups := make([]switchGroup, 0, len(instruction.Label))
	groupIdx := make(map[int64]int, len(instruction.Label))
	for _, lbl := range instruction.Label {
		val, ok := s.e.getValue(lbl.Value)
		if !ok || val == nil {
			continue
		}
		cval, ok := constInt(val)
		if !ok {
			continue
		}
		if idx, exists := groupIdx[lbl.Dest]; exists {
			groups[idx].cases = append(groups[idx].cases, uint64(cval))
		} else {
			groupIdx[lbl.Dest] = len(groups)
			groups = append(groups, switchGroup{destID: lbl.Dest, cases: []uint64{uint64(cval)}})
		}
	}

	mergeID := s.ipdomID[block.GetId()]
	if stop != 0 && mergeID != 0 && !(loopCtx != nil && loopCtx.headerID != 0 && stop == loopCtx.headerID) && !s.postDominates(stop, mergeID) && mergeID != stop {
		mergeID = stop
	}
	if loopCtx != nil && len(loopCtx.body) > 0 && mergeID != 0 {
		if mi, okM := s.rpoIdx[mergeID]; !okM || !loopCtx.body.contains(mi) {
			if mergeID != loopCtx.followID && mergeID != loopCtx.headerID {
				mergeID = stop
			}
		}
	}
	armStop := stop
	if s.canContinueAtMerge(block.GetId(), mergeID, stop, loopCtx) {
		armStop = mergeID
	} else {
		mergeID = 0
	}

	fmt.Fprintf(&s.e.out, "    %sswitch ((uint64_t)(%s)) {\n", indent, s.e.expression(cond))
	var innerCtx *cLoopScope
	if loopCtx != nil {
		c := *loopCtx
		c.switchDepth++
		c.switchFollowID = armStop
		innerCtx = &c
	} else {
		innerCtx = &cLoopScope{switchDepth: 1, switchFollowID: armStop}
	}
	var numBuf [24]byte
	for _, g := range groups {
		for _, cv := range g.cases {
			s.e.out.WriteString("    " + indent + "case ")
			s.e.out.Write(strconv.AppendUint(numBuf[:0], cv, 10))
			s.e.out.WriteString("ULL:\n")
		}
		destBlk, _ := s.e.getBlock(g.destID)
		term := s.emitEdgeJumpOrContinue(block, destBlk, indent+"    ", armStop, innerCtx, false)
		if !term {
			fmt.Fprintf(&s.e.out, "    %s    break;\n", indent)
		}
	}
	fmt.Fprintf(&s.e.out, "    %sdefault:\n", indent)
	term := s.emitEdgeJumpOrContinue(block, instruction.DefaultBlock, indent+"    ", armStop, innerCtx, false)
	if !term {
		fmt.Fprintf(&s.e.out, "    %s    break;\n", indent)
	}
	fmt.Fprintf(&s.e.out, "    %s}\n", indent)
	return s.continueAtMerge(block.GetId(), mergeID, stop, loopCtx, indent)
}

func (s *cStructurer) tryEmitEqualityCascadeSwitch(block *ssa.BasicBlock, firstIf *ssa.If, stop int64, loopCtx *cLoopScope, indent string) (*ssa.BasicBlock, bool, bool) {
	scrutinee, firstConst, caseBlk, fallBlk, ok := s.extractEqCondition(firstIf)
	if !ok || fallBlk == nil {
		return nil, false, false
	}
	// Fast pre-check on the immediate fallthrough arm before allocating any maps or slices.
	fIdx, okFIdx := s.rpoIdx[fallBlk.GetId()]
	if !okFIdx || s.emitted[fIdx] || s.loops[fallBlk.GetId()] != nil || len(s.predsIdx[fIdx]) != 1 || len(fallBlk.Insts) == 0 || len(fallBlk.Insts) > 12 {
		return nil, false, false
	}
	lastF, okLF := s.e.getInst(fallBlk.Insts[len(fallBlk.Insts)-1])
	nextFIf, okNF := lastF.(*ssa.If)
	if !okLF || !okNF || nextFIf == nil {
		return nil, false, false
	}
	if _, kvF, _, _, ok2 := s.extractEqCondition(nextFIf); !ok2 || kvF == firstConst {
		return nil, false, false
	}

	var firstBuf [16]int64
	firstPure := firstBuf[:0]
	for _, id := range block.Insts {
		if len(s.e.effects[id]) > 0 || s.e.loadResultIDs[id] || s.e.effectUsedIDs[id] {
			continue
		}
		if inst, okI := s.e.getInst(id); okI && inst != nil {
			switch inst.(type) {
			case *ssa.ConstInst, *ssa.TypeCast, *ssa.BinOp, *ssa.UnOp:
				firstPure = append(firstPure, id)
			}
		}
	}
	// If scrutinee itself is a pure in-block op whose operand is already available, match its unfolded C form across blocks.
	scrutineeExpr := s.e.expression(scrutinee)
	if containsInt64(firstPure, scrutinee.GetId()) {
		scrutineeExpr = s.e.expressionWithUnfold(scrutinee, firstPure)
	}
	if scrutineeExpr == "" {
		return nil, false, false
	}
	type cascadeArm struct {
		val  uint64
		pred *ssa.BasicBlock
		dest *ssa.BasicBlock
	}
	var arms []cascadeArm
	var seenVals map[uint64]bool
	var foldedNodes []int
	curPred := block
	cur := fallBlk
	for armCount := 1; armCount < 256 && cur != nil; armCount++ {
		ci, okIdx := s.rpoIdx[cur.GetId()]
		if !okIdx || s.emitted[ci] || s.inProgress[ci] || !inLoopScope(loopCtx, ci) ||
			(stop != 0 && cur.GetId() == stop) ||
			(loopCtx != nil && (cur.GetId() == loopCtx.followID || cur.GetId() == loopCtx.headerID)) ||
			s.usedLabels[cur.GetId()] ||
			s.loops[cur.GetId()] != nil || len(s.predsIdx[ci]) != 1 || s.hasEdgeCopies(curPred, cur) {
			break
		}
		if len(cur.Insts) == 0 || len(cur.Insts) > 12 {
			break
		}
		// Require zero side effects and zero non-local escaping values in cur.
		clean := len(s.e.blockStartEffects[cur.GetId()]) == 0 && len(s.e.effects[cur.GetId()]) == 0 && (s.e.startEmitted || len(s.e.startEffect) == 0)
		var nextIf *ssa.If
		if clean {
			for _, id := range cur.Insts[:len(cur.Insts)-1] {
				if len(s.e.effects[id]) > 0 || s.e.loadResultIDs[id] || s.e.effectUsedIDs[id] {
					clean = false
					break
				}
				inst, okI := s.e.getInst(id)
				if !okI || inst == nil {
					clean = false
					break
				}
				val, okV := inst.(ssa.Value)
				if !okV {
					clean = false
					break
				}
				switch val.(type) {
				case *ssa.ConstInst, *ssa.TypeCast, *ssa.BinOp, *ssa.UnOp:
				default:
					clean = false
				}
				if !clean {
					break
				}
				for _, u := range val.GetUsers() {
					if u == nil || !containsInt64(cur.Insts, u.GetId()) {
						clean = false
						break
					}
				}
				if !clean {
					break
				}
			}
			if last, okL := s.e.getInst(cur.Insts[len(cur.Insts)-1]); okL {
				nextIf, _ = last.(*ssa.If)
			}
		}
		if !clean || nextIf == nil {
			break
		}
		sc2, kv2, cBlk2, fBlk2, ok2 := s.extractEqCondition(nextIf)
		if !ok2 || kv2 == firstConst || (seenVals != nil && seenVals[kv2]) {
			break
		}
		if sc2.GetId() != scrutinee.GetId() && s.e.expressionWithUnfold(sc2, cur.Insts[:len(cur.Insts)-1]) != scrutineeExpr {
			break
		}
		if seenVals == nil {
			seenVals = make(map[uint64]bool, 16)
			seenVals[firstConst] = true
			arms = make([]cascadeArm, 0, 16)
			arms = append(arms, cascadeArm{val: firstConst, pred: block, dest: caseBlk})
			foldedNodes = make([]int, 0, 15)
		}
		seenVals[kv2] = true
		foldedNodes = append(foldedNodes, ci)
		arms = append(arms, cascadeArm{val: kv2, pred: cur, dest: cBlk2})
		curPred = cur
		cur = fBlk2
	}
	if len(arms) < 4 {
		return nil, false, false
	}
	for _, ci := range foldedNodes {
		s.emitted[ci] = true
	}

	mergeID := s.ipdomID[block.GetId()]
	if stop != 0 && mergeID != 0 && !(loopCtx != nil && loopCtx.headerID != 0 && stop == loopCtx.headerID) && !s.postDominates(stop, mergeID) && mergeID != stop {
		mergeID = stop
	}
	if loopCtx != nil && len(loopCtx.body) > 0 && mergeID != 0 {
		if mi, okM := s.rpoIdx[mergeID]; !okM || !loopCtx.body.contains(mi) {
			if mergeID != loopCtx.followID && mergeID != loopCtx.headerID {
				mergeID = stop
			}
		}
	}
	armStop := stop
	if s.canContinueAtMerge(block.GetId(), mergeID, stop, loopCtx) {
		armStop = mergeID
	} else {
		mergeID = 0
	}

	var innerCtx *cLoopScope
	if loopCtx != nil {
		c := *loopCtx
		c.switchDepth++
		c.switchFollowID = armStop
		innerCtx = &c
	} else {
		innerCtx = &cLoopScope{switchDepth: 1, switchFollowID: armStop}
	}
	fmt.Fprintf(&s.e.out, "    %sswitch ((uint64_t)(%s)) {\n", indent, scrutineeExpr)
	var numBuf [24]byte
	for _, arm := range arms {
		s.e.out.WriteString("    " + indent + "case ")
		s.e.out.Write(strconv.AppendUint(numBuf[:0], arm.val, 10))
		s.e.out.WriteString("ULL:\n")
		term := s.emitEdgeJumpOrContinue(arm.pred, arm.dest, indent+"    ", armStop, innerCtx, false)
		if !term {
			fmt.Fprintf(&s.e.out, "    %s    break;\n", indent)
		}
	}
	fmt.Fprintf(&s.e.out, "    %sdefault:\n", indent)
	term := s.emitEdgeJumpOrContinue(curPred, cur, indent+"    ", armStop, innerCtx, false)
	if !term {
		fmt.Fprintf(&s.e.out, "    %s    break;\n", indent)
	}
	fmt.Fprintf(&s.e.out, "    %s}\n", indent)
	next, swTerm := s.continueAtMerge(block.GetId(), mergeID, stop, loopCtx, indent)
	return next, swTerm, true
}

func (s *cStructurer) extractEqCondition(ifInst *ssa.If) (scrutinee ssa.Value, val uint64, eqBlk, neqBlk *ssa.BasicBlock, ok bool) {
	if ifInst == nil {
		return nil, 0, nil, nil, false
	}
	condVal, okC := s.e.getValue(ifInst.Cond)
	if !okC || condVal == nil {
		return nil, 0, nil, nil, false
	}
	binop, okB := ssa.ToBinOp(condVal)
	if !okB || binop == nil || (binop.Op != ssa.OpEq && binop.Op != ssa.OpNotEq) {
		return nil, 0, nil, nil, false
	}
	left, _ := s.e.getValue(binop.X)
	right, _ := s.e.getValue(binop.Y)
	if left == nil || right == nil {
		return nil, 0, nil, nil, false
	}
	var cval int64
	if cv, okK := s.e.evalConstInt(right, 0); okK {
		scrutinee = left
		cval = cv
	} else if cv, okK := s.e.evalConstInt(left, 0); okK {
		scrutinee = right
		cval = cv
	} else {
		return nil, 0, nil, nil, false
	}
	// Strip outer widening casts so x == 1ULL and (uint32_t)x == 2ULL keep same scrutinee if widths match.
	if s.e.isPointerOperand(scrutinee) || s.e.isFloatSSAValue(scrutinee) {
		return nil, 0, nil, nil, false
	}
	tb, _ := s.e.getBlock(ifInst.True)
	fb, _ := s.e.getBlock(ifInst.False)
	if binop.Op == ssa.OpEq {
		return scrutinee, uint64(cval), tb, fb, true
	}
	return scrutinee, uint64(cval), fb, tb, true
}

func (s *cStructurer) applyUsedLabels() {
	if len(s.labelSlots) == 0 || len(s.usedLabels) == 0 {
		return
	}
	var active []labelSlot
	for _, slot := range s.labelSlots {
		if s.usedLabels[slot.blockID] {
			active = append(active, slot)
		}
	}
	if len(active) == 0 {
		return
	}
	sort.Slice(active, func(i, j int) bool {
		return active[i].byteOffset < active[j].byteOffset
	})
	raw := s.e.out.String()
	var rebuilt strings.Builder
	rebuilt.Grow(len(raw) + len(active)*24)
	lastPos := 0
	type shiftEntry struct {
		origPos int
		delta   int
	}
	shifts := make([]shiftEntry, 0, len(active))
	cumShift := 0
	for _, slot := range active {
		pos := slot.byteOffset
		if pos < lastPos {
			pos = lastPos
		}
		if pos > len(raw) {
			pos = len(raw)
		}
		rebuilt.WriteString(raw[lastPos:pos])
		blk, _ := s.e.getBlock(slot.blockID)
		bname := "block"
		if blk != nil {
			bname = sanitize(blk.GetName())
		}
		lbl := slot.indent + "L_" + bname + ": ;\n"
		rebuilt.WriteString(lbl)
		cumShift += len(lbl)
		shifts = append(shifts, shiftEntry{origPos: pos, delta: cumShift})
		lastPos = pos
	}
	rebuilt.WriteString(raw[lastPos:])
	s.e.out.Reset()
	s.e.out.WriteString(rebuilt.String())
	if !s.e.skipSourceMap && len(shifts) > 0 {
		ranges := s.e.sourceRanges[s.rangeStart:]
		for i := range ranges {
			r := &ranges[i]
			// Binary search total label bytes inserted at or before r.start / r.end.
			sShift := 0
			si := sort.Search(len(shifts), func(k int) bool { return shifts[k].origPos > r.start })
			if si > 0 {
				sShift = shifts[si-1].delta
			}
			eShift := 0
			ei := sort.Search(len(shifts), func(k int) bool { return shifts[k].origPos >= r.end })
			if ei > 0 {
				eShift = shifts[ei-1].delta
			}
			r.start += sShift
			r.end += eShift
		}
	}
}

func conditionTextForParens(expr string) string {
	text := strings.TrimSpace(expr)
	for text != "" && wholeOuterParens(text) {
		inner := strings.TrimSpace(text[1 : len(text)-1])
		if inner == "" {
			break
		}
		text = inner
	}
	return text
}

func negateConditionExpr(expr string) string {
	trimmed := strings.TrimSpace(expr)
	for {
		if strings.HasPrefix(trimmed, "!(") && wholeOuterParens(trimmed[1:]) {
			trimmed = strings.TrimSpace(trimmed[2 : len(trimmed)-1])
			continue
		}
		break
	}
	inner := trimmed
	for wholeOuterParens(inner) {
		inner = strings.TrimSpace(inner[1 : len(inner)-1])
	}
	if inner == "" {
		return "!(" + expr + ")"
	}
	if parts, ok := splitTopLevelLogical(inner, "||"); ok {
		for i := range parts {
			parts[i] = negateConditionExpr(parts[i])
		}
		return "(" + strings.Join(parts, " && ") + ")"
	}
	if parts, ok := splitTopLevelLogical(inner, "&&"); ok {
		for i := range parts {
			parts[i] = negateConditionExpr(parts[i])
		}
		return "(" + strings.Join(parts, " || ") + ")"
	}
	if flipped, ok := flipSimpleComparison(inner); ok {
		return flipped
	}
	return "!(" + expr + ")"
}

// splitTopLevelLogical splits on && or || that is not nested in parentheses,
// brackets, strings, or a ternary/assignment expression.
func splitTopLevelLogical(expr, operator string) ([]string, bool) {
	depth := 0
	inString := byte(0)
	var parts []string
	start := 0
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		if inString != 0 {
			if c == '\\' {
				i++
				continue
			}
			if c == inString {
				inString = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			inString = c
			continue
		}
		switch c {
		case '(', '[', '{':
			depth++
			continue
		case ')', ']', '}':
			depth--
			if depth < 0 {
				return nil, false
			}
			continue
		}
		if depth != 0 {
			continue
		}
		if c == '?' || c == ':' || c == ';' || c == ',' {
			return nil, false
		}
		if c == '=' && (i == 0 || expr[i-1] != '=' && expr[i-1] != '!' && expr[i-1] != '<' && expr[i-1] != '>') &&
			(i+1 >= len(expr) || expr[i+1] != '=') {
			return nil, false
		}
		if i+1 < len(expr) && expr[i] == operator[0] && expr[i+1] == operator[1] {
			part := strings.TrimSpace(expr[start:i])
			if part == "" {
				return nil, false
			}
			parts = append(parts, part)
			start = i + 2
			i++
		}
	}
	if len(parts) == 0 {
		return nil, false
	}
	last := strings.TrimSpace(expr[start:])
	if last == "" {
		return nil, false
	}
	parts = append(parts, last)
	return parts, true
}

// flipEqualityOperatorInPlace negates a standalone equality test without
// changing its length, so source ranges inside the condition stay aligned.
func flipEqualityOperatorInPlace(expr string) (string, bool) {
	depth := 0
	inString := byte(0)
	pos := -1
	op := ""
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		if inString != 0 {
			if c == '\\' {
				i++
				continue
			}
			if c == inString {
				inString = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			inString = c
			continue
		}
		switch c {
		case '(', '[', '{':
			depth++
			continue
		case ')', ']', '}':
			depth--
			if depth < 0 {
				return "", false
			}
			continue
		}
		if depth != 0 {
			continue
		}
		if c == '&' || c == '|' || c == '?' || c == ':' || c == ',' || c == ';' {
			if (c == '&' || c == '|') && i+1 < len(expr) && expr[i+1] == c {
				return "", false
			}
			if c == '?' || c == ':' || c == ',' || c == ';' {
				return "", false
			}
			continue
		}
		if c == '=' {
			if i+1 < len(expr) && expr[i+1] == '=' {
				if pos >= 0 {
					return "", false
				}
				pos, op = i, "=="
				i++
				continue
			}
			return "", false
		}
		if c == '!' {
			if i+1 < len(expr) && expr[i+1] == '=' {
				if pos >= 0 {
					return "", false
				}
				pos, op = i, "!="
				i++
				continue
			}
			return "", false
		}
		if c == '<' || c == '>' {
			return "", false
		}
	}
	if pos < 0 || depth != 0 || inString != 0 {
		return "", false
	}
	replacement := "!="
	if op == "!=" {
		replacement = "=="
	}
	return expr[:pos] + replacement + expr[pos+2:], true
}

func wholeOuterParens(expr string) bool {
	if len(expr) < 2 || expr[0] != '(' || expr[len(expr)-1] != ')' {
		return false
	}
	depth := 0
	inString := byte(0)
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		if inString != 0 {
			if c == '\\' {
				i++
				continue
			}
			if c == inString {
				inString = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			inString = c
			continue
		}
		switch c {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 && i != len(expr)-1 {
				return false
			}
			if depth < 0 {
				return false
			}
		}
	}
	return depth == 0 && inString == 0
}

func flipSimpleComparison(expr string) (string, bool) {
	if expr == "" {
		return "", false
	}
	depth := 0
	inString := byte(0)
	opPos := -1
	opLen := 0
	opText := ""
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		if inString != 0 {
			if c == '\\' {
				i++
				continue
			}
			if c == inString {
				inString = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			inString = c
			continue
		}
		switch c {
		case '(', '[', '{':
			depth++
			continue
		case ')', ']', '}':
			depth--
			if depth < 0 {
				return "", false
			}
			continue
		}
		if depth != 0 {
			continue
		}
		if c == '?' || c == ':' || c == ',' || c == ';' {
			return "", false
		}
		if (c == '&' || c == '|') && i+1 < len(expr) && expr[i+1] == c {
			return "", false
		}
		if c == '=' {
			if i+1 < len(expr) && expr[i+1] == '=' {
				if opPos >= 0 {
					return "", false
				}
				opPos, opLen, opText = i, 2, "=="
				i++
				continue
			}
			return "", false
		}
		if c == '!' {
			if i+1 < len(expr) && expr[i+1] == '=' {
				if opPos >= 0 {
					return "", false
				}
				opPos, opLen, opText = i, 2, "!="
				i++
				continue
			}
			return "", false
		}
		if c == '<' || c == '>' {
			if i+1 < len(expr) && expr[i+1] == c {
				i++
				continue
			}
			if i+1 < len(expr) && expr[i+1] == '=' {
				if opPos >= 0 {
					return "", false
				}
				opPos, opLen = i, 2
				opText = expr[i : i+2]
				i++
				continue
			}
			if i > 0 && expr[i-1] == c {
				return "", false
			}
			if opPos >= 0 {
				return "", false
			}
			opPos, opLen, opText = i, 1, string(c)
		}
	}
	if opPos < 0 || depth != 0 || inString != 0 {
		return "", false
	}
	lhs := strings.TrimSpace(expr[:opPos])
	rhs := strings.TrimSpace(expr[opPos+opLen:])
	if lhs == "" || rhs == "" {
		return "", false
	}
	switch opText {
	case "==":
		opText = "!="
	case "!=":
		opText = "=="
	case "<":
		if !integerishComparisonOperand(lhs) || !integerishComparisonOperand(rhs) {
			return "", false
		}
		opText = ">="
	case "<=":
		if !integerishComparisonOperand(lhs) || !integerishComparisonOperand(rhs) {
			return "", false
		}
		opText = ">"
	case ">":
		if !integerishComparisonOperand(lhs) || !integerishComparisonOperand(rhs) {
			return "", false
		}
		opText = "<="
	case ">=":
		if !integerishComparisonOperand(lhs) || !integerishComparisonOperand(rhs) {
			return "", false
		}
		opText = "<"
	default:
		return "", false
	}
	return lhs + " " + opText + " " + rhs, true
}

func integerishComparisonOperand(s string) bool {
	if s == "" || strings.Contains(s, "float") || strings.Contains(s, "double") ||
		strings.Contains(s, "__reify_fp") || strings.Contains(s, ".f32") || strings.Contains(s, ".f64") ||
		strings.Contains(s, "fabs") || strings.Contains(s, "sqrt") {
		return false
	}
	if strings.Contains(s, "__reify_load_u") || strings.Contains(s, "__reify_load_i") ||
		strings.Contains(s, "__reify_ptr_bits") || strings.Contains(s, "__reify_bits") ||
		strings.Contains(s, ">>") || strings.Contains(s, "<<") || strings.Contains(s, "&") || strings.Contains(s, "%") {
		return true
	}
	for _, cast := range []string{"(int8_t)", "(int16_t)", "(int32_t)", "(int64_t)", "(uint8_t)", "(uint16_t)", "(uint32_t)", "(uint64_t)", "(uintptr_t)", "(intptr_t)", "(size_t)", "(unsigned", "(signed"} {
		if strings.Contains(s, cast) {
			return true
		}
	}
	trimmed := strings.TrimSpace(s)
	if strings.HasPrefix(trimmed, "0x") || (trimmed != "" && trimmed[0] >= '0' && trimmed[0] <= '9') {
		return !strings.ContainsAny(trimmed, "eEpP.")
	}
	if len(trimmed) >= 2 && trimmed[0] == 'p' && trimmed[1] >= '0' && trimmed[1] <= '9' {
		return true
	}
	if strings.Contains(trimmed, "_u") || strings.Contains(trimmed, "_i") {
		return true
	}
	return false
}

func isAllASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func collectUsedIdentifiersFast(src string, denseBase, denseLen int64, customNames map[string]bool) ([]bool, map[string]bool) {
	var usedDense []bool
	if denseLen > 0 {
		usedDense = make([]bool, denseLen)
	}
	used := make(map[string]bool, 32)
	n := len(src)
	i := 0
	for i < n {
		c := src[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' {
			start := i
			i++
			for i < n {
				ch := src[i]
				if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' {
					i++
				} else {
					break
				}
			}
			tok := src[start:i]
			if tok[0] == 'v' && len(tok) >= 2 && tok[1] >= '0' && tok[1] <= '9' && denseLen > 0 {
				var val int64
				allDigits := true
				for j := 1; j < len(tok); j++ {
					d := tok[j]
					if d < '0' || d > '9' {
						allDigits = false
						break
					}
					val = val*10 + int64(d-'0')
				}
				if allDigits {
					if off := val - denseBase; uint64(off) < uint64(denseLen) {
						usedDense[off] = true
						continue
					}
					used[tok] = true
					continue
				}
			}
			if tok == "frame" || strings.HasPrefix(tok, "__reify_frame_") || (customNames != nil && customNames[tok]) {
				used[tok] = true
			}
			continue
		}
		if c == '"' {
			i++
			for i < n {
				if src[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if src[i] == '"' {
					i++
					break
				}
				i++
			}
			continue
		}
		i++
	}
	return usedDense, used
}

func collectUsedIdentifiers(src string) map[string]bool {
	used := make(map[string]bool, 64)
	n := len(src)
	i := 0
	for i < n {
		c := src[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' {
			start := i
			i++
			for i < n {
				ch := src[i]
				if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' {
					i++
				} else {
					break
				}
			}
			used[src[start:i]] = true
			continue
		}
		// Skip string literals so identifier tokens inside quoted strings don't pin dead locals?
		// Keep simple: checking raw identifier bytes inside string literals wouldn't matter unless variable named same word; skip strings safely.
		if c == '"' {
			i++
			for i < n {
				if src[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if src[i] == '"' {
					i++
					break
				}
				i++
			}
			continue
		}
		i++
	}
	return used
}

// emitReturnStmt renders one return and records its source range. A return
// whose value folded into the statement (return "text";) is the only line
// left for that machine instruction, so without the range the source map of
// a one-statement function would be empty.
func (s *cStructurer) emitReturnStmt(indent string, inst *ssa.Return) {
	start := s.e.out.Len()
	s.emitIndentedInst(indent, func() {
		s.e.returnValue(inst)
		s.e.flushLineNotes()
	})
	end := s.e.out.Len()
	s.e.markSource(start, end, inst.GetId())
	if len(s.e.sourceRanges) == 0 || s.e.sourceRanges[len(s.e.sourceRanges)-1].start != start {
		// The return itself has no machine origin; fall back to the values it
		// returns.
		for _, id := range inst.Results {
			before := len(s.e.sourceRanges)
			s.e.markSource(start, end, id)
			if len(s.e.sourceRanges) > before {
				break
			}
		}
	}
}

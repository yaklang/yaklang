package ssa2source

import (
	"fmt"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

type loopInfo struct {
	header  int64
	body    map[int64]bool
	latches []int64
	exit    int64
}

type structurer struct {
	function          *ssa.Function
	rc                *renderCtx
	blocks            map[int64]*ssa.BasicBlock
	order             []int64
	succs             map[int64][]int64
	preds             map[int64][]int64
	domIndex          map[int64]int
	domEntry          []int
	domExit           []int
	ipdom             map[int64]int64
	loops             map[int64]*loopInfo
	loopHeaders       map[int64]bool
	loopExit          int64
	activeLoop        *loopInfo
	loopBodyIndent    string
	needContinueLabel bool
	emittedLatch      map[int64]bool
	emitted           map[int64]bool
	rendered          map[int64]int
	visitMarks        map[int64]uint32
	visitGen          uint32
	// printedMergePhi marks a phi already written by the arm that supplies it.
	printedMergePhi    map[int64]bool
	printedMergePred   map[[2]int64]bool
	irreducibleTargets map[int64]bool
	text               *strings.Builder
}

func newStructurer(function *ssa.Function) *structurer {
	return newStructurerWithCtx(function, nil)
}

func newStructurerWithCtx(function *ssa.Function, rc *renderCtx) *structurer {
	s := &structurer{
		function:           function,
		rc:                 rc,
		blocks:             make(map[int64]*ssa.BasicBlock, len(function.Blocks)),
		order:              make([]int64, 0, len(function.Blocks)),
		succs:              make(map[int64][]int64, len(function.Blocks)),
		preds:              make(map[int64][]int64, len(function.Blocks)),
		ipdom:              make(map[int64]int64, len(function.Blocks)),
		loops:              make(map[int64]*loopInfo),
		loopHeaders:        make(map[int64]bool),
		printedMergePhi:    make(map[int64]bool),
		printedMergePred:   make(map[[2]int64]bool),
		irreducibleTargets: make(map[int64]bool),
		emitted:            make(map[int64]bool, len(function.Blocks)),
		rendered:           make(map[int64]int, len(function.Blocks)),
		visitMarks:         make(map[int64]uint32, len(function.Blocks)),
	}
	for _, id := range function.Blocks {
		block, ok := function.GetBasicBlockByID(id)
		if !ok || block == nil {
			continue
		}
		s.blocks[id] = block
		s.order = append(s.order, id)
	}
	for id, block := range s.blocks {
		s.succs[id] = blockSuccessors(block)
	}
	for _, id := range s.order {
		for _, target := range s.succs[id] {
			s.preds[target] = append(s.preds[target], id)
		}
	}
	s.computeDominators()
	s.computePostDominators()
	s.findLoops()
	return s
}

func blockSuccessors(block *ssa.BasicBlock) []int64 {
	if block == nil {
		return nil
	}
	if len(block.Succs) > 0 {
		return append([]int64(nil), block.Succs...)
	}
	if len(block.Insts) == 0 {
		return nil
	}
	instruction, ok := block.GetInstructionById(block.Insts[len(block.Insts)-1])
	if !ok || instruction == nil {
		return nil
	}
	switch value := instruction.(type) {
	case *ssa.If:
		return []int64{value.True, value.False}
	case *ssa.Jump:
		return []int64{value.To}
	case *ssa.Switch:
		out := make([]int64, 0, len(value.Label)+1)
		seen := make(map[int64]bool, len(value.Label)+1)
		if value.DefaultBlock != nil {
			id := value.DefaultBlock.GetId()
			seen[id] = true
			out = append(out, id)
		}
		for _, lbl := range value.Label {
			if !seen[lbl.Dest] {
				seen[lbl.Dest] = true
				out = append(out, lbl.Dest)
			}
		}
		return out
	default:
		return nil
	}
}

// computeIterativeDominators runs Cooper-Harvey-Kennedy on nodes[0..n-1] in
// reverse postorder (where node 0 is the root), reading predecessors via preds(rpoIdx).
func computeIterativeDominators(n int, preds func(rpoIdx int) []int) []int {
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
			for _, p := range preds(i) {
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

func reversePostorderIDs(entry int64, blocks map[int64]*ssa.BasicBlock, adj func(int64) []int64) []int64 {
	type frame struct {
		id  int64
		pos int
	}
	visited := make(map[int64]bool, len(blocks))
	post := make([]int64, 0, len(blocks))
	visited[entry] = true
	stack := []frame{{id: entry}}
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		nbrs := adj(top.id)
		if top.pos < len(nbrs) {
			next := nbrs[top.pos]
			top.pos++
			if !visited[next] {
				if _, ok := blocks[next]; ok {
					visited[next] = true
					stack = append(stack, frame{id: next})
				}
			}
			continue
		}
		post = append(post, top.id)
		stack = stack[:len(stack)-1]
	}
	for i, j := 0, len(post)-1; i < j; i, j = i+1, j-1 {
		post[i], post[j] = post[j], post[i]
	}
	return post
}

func (s *structurer) computeDominators() {
	if len(s.order) == 0 {
		return
	}
	rpo := reversePostorderIDs(s.order[0], s.blocks, func(id int64) []int64 { return s.succs[id] })
	n := len(rpo)
	s.domIndex = make(map[int64]int, n)
	for i, id := range rpo {
		s.domIndex[id] = i
	}
	idom := computeIterativeDominators(n, func(i int) []int {
		ps := s.preds[rpo[i]]
		out := make([]int, 0, len(ps))
		for _, p := range ps {
			if idx, ok := s.domIndex[p]; ok {
				out = append(out, idx)
			}
		}
		return out
	})
	children := make([][]int, n)
	for i := 1; i < n; i++ {
		if p := idom[i]; p >= 0 && p != i {
			children[p] = append(children[p], i)
		}
	}
	s.domEntry = make([]int, n)
	s.domExit = make([]int, n)
	type eulerFrame struct {
		node int
		pos  int
	}
	clock := 0
	stack := []eulerFrame{{node: 0}}
	clock++
	s.domEntry[0] = clock
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		if top.pos < len(children[top.node]) {
			child := children[top.node][top.pos]
			top.pos++
			clock++
			s.domEntry[child] = clock
			stack = append(stack, eulerFrame{node: child})
			continue
		}
		clock++
		s.domExit[top.node] = clock
		stack = stack[:len(stack)-1]
	}
}

func (s *structurer) computePostDominators() {
	if len(s.order) == 0 {
		return
	}
	const virtualExit = int64(0)
	revBlocks := make(map[int64]*ssa.BasicBlock, len(s.blocks)+1)
	for k, v := range s.blocks {
		revBlocks[k] = v
	}
	revBlocks[virtualExit] = nil
	var exitSuccs []int64
	for _, id := range s.order {
		hasMappedSucc := false
		for _, succ := range s.succs[id] {
			if _, ok := s.blocks[succ]; ok && succ != virtualExit {
				hasMappedSucc = true
				break
			}
		}
		if !hasMappedSucc {
			exitSuccs = append(exitSuccs, id)
		}
	}
	rpo := reversePostorderIDs(virtualExit, revBlocks, func(id int64) []int64 {
		if id == virtualExit {
			return exitSuccs
		}
		return s.preds[id]
	})
	n := len(rpo)
	rpoIdx := make(map[int64]int, n)
	for i, id := range rpo {
		rpoIdx[id] = i
	}
	ipdomIdx := computeIterativeDominators(n, func(i int) []int {
		id := rpo[i]
		succs := s.succs[id]
		out := make([]int, 0, len(succs)+1)
		hasMapped := false
		for _, succ := range succs {
			if idx, ok := rpoIdx[succ]; ok {
				out = append(out, idx)
				hasMapped = true
			}
		}
		if !hasMapped && id != virtualExit {
			out = append(out, 0)
		}
		return out
	})
	for i := 1; i < n; i++ {
		if p := ipdomIdx[i]; p > 0 {
			s.ipdom[rpo[i]] = rpo[p]
		} else {
			s.ipdom[rpo[i]] = 0
		}
	}
}

func (s *structurer) dominates(header, node int64) bool {
	hi, okH := s.domIndex[header]
	ni, okN := s.domIndex[node]
	if !okH || !okN {
		return false
	}
	return s.domEntry[hi] <= s.domEntry[ni] && s.domExit[ni] <= s.domExit[hi]
}

func (s *structurer) findLoops() {
	for _, tail := range s.order {
		for _, header := range s.succs[tail] {
			if !s.dominates(header, tail) {
				continue
			}
			loop := s.loops[header]
			if loop == nil {
				loop = &loopInfo{header: header, body: map[int64]bool{header: true}}
				s.loops[header] = loop
				s.loopHeaders[header] = true
			}
			loop.latches = append(loop.latches, tail)
			s.collectLoopBody(loop, tail)
		}
	}
	// Detect irreducible loops (strongly connected components whose cycle
	// targets do not dominate their back-edge sources). Without explicit labels
	// and gotos, emitRegionInternal would silently stop at s.emitted[id] and
	// turn an irreducible loop into straight-line code.
	s.findIrreducibleTargets()
	if len(s.loops) == 0 {
		return
	}
	position := make(map[int64]int, len(s.order))
	for index, node := range s.order {
		position[node] = index
	}
	for _, loop := range s.loops {
		first := len(s.order)
		for node := range loop.body {
			index, known := position[node]
			if !known || index >= first {
				continue
			}
			for _, succ := range s.succs[node] {
				if succ != 0 && !loop.body[succ] {
					first = index
					loop.exit = succ
					break
				}
			}
		}
	}
}

func (s *structurer) collectLoopBody(loop *loopInfo, tail int64) {
	stack := []int64{tail}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if loop.body[node] {
			continue
		}
		loop.body[node] = true
		for _, pred := range s.preds[node] {
			if !loop.body[pred] {
				stack = append(stack, pred)
			}
		}
	}
}

func (s *structurer) render(text *strings.Builder) {
	if len(s.order) == 0 {
		return
	}
	s.text = text
	s.emitRegion(s.order[0], "    ", map[int64]bool{})
}

func (s *structurer) findIrreducibleTargets() {
	n := len(s.order)
	if n == 0 {
		return
	}
	// Iterative Tarjan SCC to find all non-trivial cycles in O(V+E).
	indexOf := make(map[int64]int, n)
	lowlink := make(map[int64]int, n)
	onStack := make(map[int64]bool, n)
	sccID := make(map[int64]int, n)
	sccSize := make(map[int]int)
	var tarjanStack []int64
	nextIdx := 1
	nextSCC := 1
	type frame struct {
		node    int64
		succIdx int
	}
	for _, start := range s.order {
		if indexOf[start] != 0 {
			continue
		}
		callStack := []frame{{node: start, succIdx: 0}}
		indexOf[start] = nextIdx
		lowlink[start] = nextIdx
		nextIdx++
		tarjanStack = append(tarjanStack, start)
		onStack[start] = true
		for len(callStack) > 0 {
			top := &callStack[len(callStack)-1]
			u := top.node
			succs := s.succs[u]
			if top.succIdx < len(succs) {
				v := succs[top.succIdx]
				top.succIdx++
				if _, ok := s.blocks[v]; !ok {
					continue
				}
				if indexOf[v] == 0 {
					indexOf[v] = nextIdx
					lowlink[v] = nextIdx
					nextIdx++
					tarjanStack = append(tarjanStack, v)
					onStack[v] = true
					callStack = append(callStack, frame{node: v, succIdx: 0})
				} else if onStack[v] {
					if indexOf[v] < lowlink[u] {
						lowlink[u] = indexOf[v]
					}
				}
				continue
			}
			callStack = callStack[:len(callStack)-1]
			if len(callStack) > 0 {
				parent := callStack[len(callStack)-1].node
				if lowlink[u] < lowlink[parent] {
					lowlink[parent] = lowlink[u]
				}
			}
			if lowlink[u] == indexOf[u] {
				cid := nextSCC
				nextSCC++
				for {
					w := tarjanStack[len(tarjanStack)-1]
					tarjanStack = tarjanStack[:len(tarjanStack)-1]
					onStack[w] = false
					sccID[w] = cid
					sccSize[cid]++
					if w == u {
						break
					}
				}
			}
		}
	}
	// Any edge u -> v inside a multi-node SCC where v is not a natural loop
	// header dominating u (and not already covered by a natural loop containing
	// both u and v with v as header) is an irreducible cycle edge.
	for _, u := range s.order {
		cid := sccID[u]
		if sccSize[cid] <= 1 {
			continue
		}
		for _, v := range s.succs[u] {
			if sccID[v] != cid || s.dominates(v, u) {
				continue
			}
			if s.loops[v] != nil {
				continue
			}
			// Check whether this edge is purely inside a single natural loop
			// whose header already owns the cycle.
			covered := false
			for _, loop := range s.loops {
				if loop.body[u] && loop.body[v] {
					covered = true
					break
				}
			}
			if !covered {
				s.irreducibleTargets[v] = true
			}
		}
	}
}

func (s *structurer) emitRegion(id int64, indent string, stop map[int64]bool) {
	s.emitRegionInternal(id, indent, stop, false)
}

func (s *structurer) emitRegionInternal(id int64, indent string, stop map[int64]bool, force bool) {
	for id != 0 && !stop[id] {
		if s.emitted[id] && (!force || s.rendered[id] >= 2) {
			if s.irreducibleTargets[id] {
				fmt.Fprintf(s.text, "%sgoto L_b%d;\n", indent, id)
			}
			return
		}
		block := s.blocks[id]
		if block == nil {
			return
		}
		if loop := s.loops[id]; loop != nil {
			if !s.emitted[id] {
				s.emitLoop(loop, indent, stop)
			}
			return
		}
		if s.irreducibleTargets[id] && !s.emitted[id] {
			fmt.Fprintf(s.text, "L_b%d:\n", id)
		}
		s.emitted[id] = true
		s.rendered[id]++
		force = false
		if ifInstruction := blockIf(block); ifInstruction != nil {
			s.renderBlockInstructions(block, indent, ifInstruction.Cond)
			s.emitIf(block, ifInstruction, indent, stop)
			return
		}
		s.renderBlockInstructions(block, indent, 0)
		if jump := blockJump(block); jump != nil {
			if jump.To == s.loopExit {
				fmt.Fprintf(s.text, "%sbreak;\n", indent)
				return
			}
			if s.activeLoop != nil && jump.To == s.activeLoop.header {
				s.emitLoopBackEdge(id, indent, indent != s.loopBodyIndent)
				return
			}
			if stop[jump.To] && s.loops[jump.To] == nil {
				if targetBlock := s.blocks[jump.To]; targetBlock != nil && len(targetBlock.Phis) > 0 {
					s.printMergeEdges(targetBlock, id, indent)
				}
				return
			}
			id = jump.To
			continue
		}
		if len(s.succs[id]) > 0 {
			succ := s.succs[id][0]
			if succ == s.loopExit {
				fmt.Fprintf(s.text, "%sbreak;\n", indent)
				return
			}
			if s.activeLoop != nil && succ == s.activeLoop.header {
				s.emitLoopBackEdge(id, indent, indent != s.loopBodyIndent)
				return
			}
			if stop[succ] && s.loops[succ] == nil {
				if targetBlock := s.blocks[succ]; targetBlock != nil && len(targetBlock.Phis) > 0 {
					s.printMergeEdges(targetBlock, id, indent)
				}
				return
			}
			id = succ
			continue
		}
		return
	}
}

// A branch can take the place of a pure computation only if it is
// the sole reader. Calls, memory operations and loop-carried values
// need their own definition before the branch.
func (s *structurer) inlineCondition(id int64) bool {
	v, ok := s.function.GetValueById(id)
	if !ok || v == nil {
		return false
	}
	switch v.(type) {
	case *ssa.BinOp, *ssa.UnOp:
		return len(v.GetUsers()) == 1 && (s.rc == nil || (s.rc.phiRefs[id] == 0 && len(s.rc.memOpsBySite[id]) == 0))
	}
	return false
}

func (s *structurer) condExpr(inst ssa.Instruction, id int64) string {
	if !s.inlineCondition(id) {
		if v, ok := inst.GetValueById(id); ok && v != nil {
			return s.valName(v)
		}
	}
	if s.rc != nil {
		return s.rc.conditionExpr(inst, id)
	}
	return conditionExpression(inst, id)
}

func (s *structurer) negCond(inst ssa.Instruction, id int64) string {
	if !s.inlineCondition(id) {
		return "!(" + s.condExpr(inst, id) + ")"
	}
	if s.rc != nil {
		return s.rc.negatedCond(inst, id)
	}
	return negatedCondition(inst, id)
}

func (s *structurer) valName(value ssa.Value) string {
	if s.rc != nil {
		return s.rc.exprForValue(value)
	}
	return valueName(value)
}

func (s *structurer) valUsed(value ssa.Value) bool {
	if s.rc != nil {
		return s.rc.isValueUsed(value)
	}
	return valueUsed(value)
}

func (s *structurer) emitIf(block *ssa.BasicBlock, instruction *ssa.If, indent string, stop map[int64]bool) {
	condition := s.condExpr(instruction, instruction.Cond)
	negCondition := s.negCond(instruction, instruction.Cond)
	join := s.ipdom[block.GetId()]
	if join != 0 && join != block.GetId() && (stop[join] || s.emitted[join] || !s.reachesJoin(instruction.True, join, stop) || !s.reachesJoin(instruction.False, join, stop)) {
		join = 0
	}
	if join == 0 {
		thenGuard := s.isGuardExitArm(instruction.True, stop)
		elseGuard := s.isGuardExitArm(instruction.False, stop)
		if thenGuard && !elseGuard {
			s.emitGuardedEarlyExit(condition, indent, block.GetId(), instruction.True, instruction.False, stop)
			return
		}
		if elseGuard && !thenGuard {
			s.emitGuardedEarlyExit(negCondition, indent, block.GetId(), instruction.False, instruction.True, stop)
			return
		}
		s.emitIfChain(block, instruction, indent, stop, 0)
		return
	}
	branchStop := copyStop(stop)
	branchStop[join] = true
	switch {
	case instruction.True == join:
		var arm strings.Builder
		s.captureBranchFrom(&arm, block.GetId(), instruction.False, indent+"  ", branchStop)
		if arm.Len() > 0 {
			fmt.Fprintf(s.text, "%sif (%s) {\n", indent, negCondition)
			s.text.WriteString(arm.String())
			fmt.Fprintf(s.text, "%s}\n", indent)
		}
	case instruction.False == join:
		var arm strings.Builder
		s.captureBranchFrom(&arm, block.GetId(), instruction.True, indent+"  ", branchStop)
		if arm.Len() > 0 {
			fmt.Fprintf(s.text, "%sif (%s) {\n", indent, condition)
			s.text.WriteString(arm.String())
			fmt.Fprintf(s.text, "%s}\n", indent)
		}
	default:
		if s.armEndsAt(instruction.True, join) && s.armEndsAt(instruction.False, join) {
			// One merge value and nothing else in the arms: the diamond is the
			// conditional expression it came from.
			if s.armsAreEmpty(instruction.True, join) && s.armsAreEmpty(instruction.False, join) &&
				s.emitMergeTernary(join, instruction.True, instruction.False, condition, indent) {
				s.emitRegion(join, indent, stop)
				return
			}
			// Both arms merge directly. The values they supply are the phi edges, so
			// print them at the end of each arm and let the merge continue.
			s.emitBalancedBranches(condition, negCondition, indent,
				func(buf *strings.Builder) {
					s.captureBranchFrom(buf, block.GetId(), instruction.True, indent+"  ", branchStop)
					saved := s.text
					s.text = buf
					s.printMergeEdges(s.blocks[join], instruction.True, indent+"  ")
					s.text = saved
				},
				func(buf *strings.Builder) {
					s.captureBranchFrom(buf, block.GetId(), instruction.False, indent+"  ", branchStop)
					saved := s.text
					s.text = buf
					s.printMergeEdges(s.blocks[join], instruction.False, indent+"  ")
					s.text = saved
				},
			)
			s.emitRegion(join, indent, stop)
			return
		}
		s.emitIfChain(block, instruction, indent, branchStop, join)
	}
	s.emitRegion(join, indent, stop)
}

// emitIfChain emits `if (...) { ... } else if (...) { ... } else { ... }`
// iteratively at a flat indent so deep sparse-switch chains run in O(D) time
// and O(1) recursion depth without O(D^3) post-hoc string dedenting.
func (s *structurer) emitIfChain(firstBlock *ssa.BasicBlock, firstIf *ssa.If, indent string, branchStop map[int64]bool, outerJoin int64) {
	type chainArm struct {
		cond     string
		negCond  string
		thenBody string
	}
	var arms []chainArm
	curBlockID := firstBlock.GetId()
	curIf := firstIf
	var finalElseID int64
	finalElsePredID := curBlockID
	for {
		cond := s.condExpr(curIf, curIf.Cond)
		negCond := s.negCond(curIf, curIf.Cond)
		var thenBuf strings.Builder
		s.captureBranchFrom(&thenBuf, curBlockID, curIf.True, indent+"  ", branchStop)
		arms = append(arms, chainArm{cond: cond, negCond: negCond, thenBody: thenBuf.String()})

		nextID := curIf.False
		if nextID == 0 || branchStop[nextID] || s.emitted[nextID] || s.loops[nextID] != nil {
			finalElseID = nextID
			finalElsePredID = curBlockID
			break
		}
		nextBlock := s.blocks[nextID]
		nextIf := blockIf(nextBlock)
		if nextIf == nil || nextIf.True == nextID || nextIf.False == nextID {
			finalElseID = nextID
			finalElsePredID = curBlockID
			break
		}
		// Only flatten into `} else if (...) {` when the next block renders no
		// statements before its condition AND either shares the same outer join
		// or has no inner join inside branchStop.
		var prefixBuf strings.Builder
		saved := s.text
		s.text = &prefixBuf
		s.renderBlockInstructions(nextBlock, indent+"  ", nextIf.Cond)
		s.text = saved
		if prefixBuf.Len() > 0 {
			finalElseID = nextID
			finalElsePredID = curBlockID
			break
		}
		nextJoin := s.ipdom[nextID]
		if nextJoin != 0 && nextJoin != nextID && nextJoin != outerJoin && !branchStop[nextJoin] && !s.emitted[nextJoin] &&
			s.reachesJoin(nextIf.True, nextJoin, branchStop) && s.reachesJoin(nextIf.False, nextJoin, branchStop) {
			finalElseID = nextID
			finalElsePredID = curBlockID
			break
		}
		s.emitted[nextID] = true
		s.rendered[nextID]++
		curBlockID = nextID
		curIf = nextIf
	}

	var elseBuf strings.Builder
	if finalElseID != 0 {
		s.captureBranchFrom(&elseBuf, finalElsePredID, finalElseID, indent+"  ", branchStop)
	}

	// Single-if fast path preserves exact emitBalancedBranches formatting.
	if len(arms) == 1 {
		thenEmpty := len(arms[0].thenBody) == 0
		elseEmpty := elseBuf.Len() == 0
		switch {
		case thenEmpty && elseEmpty:
			return
		case thenEmpty:
			fmt.Fprintf(s.text, "%sif (%s) {\n", indent, arms[0].negCond)
			s.text.WriteString(elseBuf.String())
			fmt.Fprintf(s.text, "%s}\n", indent)
		case elseEmpty:
			fmt.Fprintf(s.text, "%sif (%s) {\n", indent, arms[0].cond)
			s.text.WriteString(arms[0].thenBody)
			fmt.Fprintf(s.text, "%s}\n", indent)
		default:
			if elseBuf.Len() <= 4096 {
				if dedented, ok := dedentSingleIfBlock(elseBuf.String(), indent); ok {
					fmt.Fprintf(s.text, "%sif (%s) {\n", indent, arms[0].cond)
					s.text.WriteString(arms[0].thenBody)
					fmt.Fprintf(s.text, "%s} else %s", indent, dedented)
					return
				}
			}
			fmt.Fprintf(s.text, "%sif (%s) {\n", indent, arms[0].cond)
			s.text.WriteString(arms[0].thenBody)
			fmt.Fprintf(s.text, "%s} else {\n", indent)
			s.text.WriteString(elseBuf.String())
			fmt.Fprintf(s.text, "%s}\n", indent)
		}
		return
	}

	// Multi-arm chain: emit flat `if ... } else if ... } else { ... }`.
	for i, arm := range arms {
		if i == 0 {
			fmt.Fprintf(s.text, "%sif (%s) {\n", indent, arm.cond)
		} else {
			fmt.Fprintf(s.text, "%s} else if (%s) {\n", indent, arm.cond)
		}
		s.text.WriteString(arm.thenBody)
	}
	if elseBuf.Len() > 0 {
		fmt.Fprintf(s.text, "%s} else {\n", indent)
		s.text.WriteString(elseBuf.String())
	}
	fmt.Fprintf(s.text, "%s}\n", indent)
}

func (s *structurer) captureBranchFrom(buf *strings.Builder, predID, id int64, indent string, stop map[int64]bool) {
	saved := s.text
	s.text = buf
	s.emitBranchFrom(predID, id, indent, stop)
	s.text = saved
}

func (s *structurer) isGuardExitArm(id int64, stop map[int64]bool) bool {
	if id == 0 || stop[id] || s.emitted[id] || s.loops[id] != nil {
		return false
	}
	block := s.blocks[id]
	if block == nil || len(s.preds[id]) != 1 || len(s.succs[id]) != 0 {
		return false
	}
	return blockReturn(block) || blockPanic(block)
}

func (s *structurer) emitGuardedEarlyExit(condition, indent string, predID, guardID, contID int64, stop map[int64]bool) {
	var guardBuf strings.Builder
	s.captureBranchFrom(&guardBuf, predID, guardID, indent+"  ", stop)
	if guardBuf.Len() > 0 {
		fmt.Fprintf(s.text, "%sif (%s) {\n", indent, condition)
		s.text.WriteString(guardBuf.String())
		fmt.Fprintf(s.text, "%s}\n", indent)
	}
	s.emitBranchFrom(predID, contID, indent, stop)
}

func (s *structurer) emitBalancedBranches(condition, negCondition, indent string, buildThen, buildElse func(*strings.Builder)) {
	var thenBuf, elseBuf strings.Builder
	buildThen(&thenBuf)
	buildElse(&elseBuf)

	thenEmpty := thenBuf.Len() == 0
	elseEmpty := elseBuf.Len() == 0
	switch {
	case thenEmpty && elseEmpty:
		return
	case thenEmpty:
		fmt.Fprintf(s.text, "%sif (%s) {\n", indent, negCondition)
		s.text.WriteString(elseBuf.String())
		fmt.Fprintf(s.text, "%s}\n", indent)
	case elseEmpty:
		fmt.Fprintf(s.text, "%sif (%s) {\n", indent, condition)
		s.text.WriteString(thenBuf.String())
		fmt.Fprintf(s.text, "%s}\n", indent)
	default:
		if elseBuf.Len() <= 4096 {
			if dedented, ok := dedentSingleIfBlock(elseBuf.String(), indent); ok {
				fmt.Fprintf(s.text, "%sif (%s) {\n", indent, condition)
				s.text.WriteString(thenBuf.String())
				fmt.Fprintf(s.text, "%s} else %s", indent, dedented)
				return
			}
		}
		fmt.Fprintf(s.text, "%sif (%s) {\n", indent, condition)
		s.text.WriteString(thenBuf.String())
		fmt.Fprintf(s.text, "%s} else {\n", indent)
		s.text.WriteString(elseBuf.String())
		fmt.Fprintf(s.text, "%s}\n", indent)
	}
}

// dedentSingleIfBlock checks whether text holds solely one `if (...) { ... } [else ...]`
// statement indented one level deeper than indent, and returns it shifted left by
// 2 spaces without the leading outer indent so callers can emit `} else if (...) {`.
func dedentSingleIfBlock(text, outerIndent string) (string, bool) {
	innerIndent := outerIndent + "  "
	if !strings.HasPrefix(text, innerIndent+"if (") || !strings.HasSuffix(text, innerIndent+"}\n") {
		return "", false
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) < 2 {
		return "", false
	}
	depth := 0
	for i, line := range lines {
		if !strings.HasPrefix(line, innerIndent) {
			return "", false
		}
		if i > 0 && depth == 0 {
			rest := line[len(innerIndent):]
			if !strings.HasPrefix(rest, "} else") {
				return "", false
			}
		}
		depth += braceDeltaOutsideQuotes(line)
		if depth < 0 {
			return "", false
		}
	}
	if depth != 0 {
		return "", false
	}
	var out strings.Builder
	out.Grow(len(text))
	for i, line := range lines {
		trimmed := line[2:]
		if i == 0 {
			trimmed = strings.TrimPrefix(trimmed, outerIndent)
		}
		out.WriteString(trimmed)
		out.WriteByte('\n')
	}
	return out.String(), true
}

func braceDeltaOutsideQuotes(line string) int {
	delta := 0
	inString := false
	inChar := false
	escaped := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if escaped {
			escaped = false
			continue
		}
		if inString || inChar {
			if c == '\\' {
				escaped = true
			} else if inString && c == '"' {
				inString = false
			} else if inChar && c == '\'' {
				inChar = false
			}
			continue
		}
		if c == '/' && i+1 < len(line) && line[i+1] == '/' {
			break
		}
		if c == '/' && i+1 < len(line) && line[i+1] == '*' {
			end := strings.Index(line[i+2:], "*/")
			if end < 0 {
				break
			}
			i += end + 3
			continue
		}
		switch c {
		case '"':
			inString = true
		case '\'':
			inChar = true
		case '{':
			delta++
		case '}':
			delta--
		}
	}
	return delta
}

func (s *structurer) emitBranchFrom(predID, id int64, indent string, stop map[int64]bool) {
	if id == 0 {
		return
	}
	// Inside a loop body a branch to the exit is a break. The exit block is
	// emitted once after the loop, so the arm stays a single statement.
	if id == s.loopExit {
		fmt.Fprintf(s.text, "%sbreak;\n", indent)
		return
	}
	if s.activeLoop != nil && id == s.activeLoop.header && predID != 0 {
		s.emitLoopBackEdge(predID, indent, true)
		return
	}
	if stop[id] {
		return
	}
	s.emitRegionInternal(id, indent, stop, s.emitted[id])
}

func (s *structurer) reachesJoin(start, join int64, stop map[int64]bool) bool {
	if start == 0 {
		return false
	}
	s.visitGen++
	gen := s.visitGen
	stack := []int64{start}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if node == join {
			return true
		}
		if node == 0 || s.visitMarks[node] == gen || stop[node] || s.loopHeaders[node] {
			continue
		}
		s.visitMarks[node] = gen
		block := s.blocks[node]
		if block == nil || blockReturn(block) || blockPanic(block) {
			continue
		}
		for _, succ := range s.succs[node] {
			stack = append(stack, succ)
		}
	}
	return false
}

func blockReturn(block *ssa.BasicBlock) bool {
	if block == nil || len(block.Insts) == 0 {
		return false
	}
	instruction, ok := block.GetInstructionById(block.Insts[len(block.Insts)-1])
	if !ok || instruction == nil {
		return false
	}
	_, ok = instruction.(*ssa.Return)
	return ok
}

func blockPanic(block *ssa.BasicBlock) bool {
	if block == nil || len(block.Insts) == 0 {
		return false
	}
	instruction, ok := block.GetInstructionById(block.Insts[len(block.Insts)-1])
	if !ok || instruction == nil {
		return false
	}
	_, ok = instruction.(*ssa.Panic)
	return ok
}

func (s *structurer) emitLoop(loop *loopInfo, indent string, stop map[int64]bool) {
	header := s.blocks[loop.header]
	if header == nil {
		return
	}
	s.emitted[loop.header] = true
	ifInstruction := blockIf(header)
	condition := "true"
	bodyStart := int64(0)
	exit := loop.exit
	if ifInstruction != nil {
		condition = s.condExpr(ifInstruction, ifInstruction.Cond)
		switch {
		case loop.body[ifInstruction.True] && !loop.body[ifInstruction.False]:
			bodyStart = ifInstruction.True
			exit = ifInstruction.False
		case loop.body[ifInstruction.False] && !loop.body[ifInstruction.True]:
			condition = s.negCond(ifInstruction, ifInstruction.Cond)
			bodyStart = ifInstruction.False
			exit = ifInstruction.True
		case loop.body[ifInstruction.True] && loop.body[ifInstruction.False]:
			// Both arms stay inside the loop, so the header branch does not leave
			// it: it only selects which path computes the loop test. Clang -O0
			// emits that path as "exit when the test is true", so the continuation
			// condition is the negation and the false arm reaches the body. The
			// test itself is re-rendered at the back edge.
			condition = s.negCond(ifInstruction, ifInstruction.Cond)
			bodyStart = ifInstruction.False
		default:
			bodyStart = ifInstruction.True
		}
	} else {
		for _, succ := range s.succs[loop.header] {
			if loop.body[succ] {
				bodyStart = succ
				break
			}
		}
	}
	conditionID := int64(0)
	if ifInstruction != nil {
		conditionID = ifInstruction.Cond
	}
	if len(loop.body) == 1 && bodyStart == loop.header {
		s.emitLoopPhis(loop, header, indent, false)
		fmt.Fprintf(s.text, "%swhile (true) {\n", indent)
		s.renderBlockInstructions(header, indent+"  ", conditionID)
		if ifInstruction != nil && exit != 0 {
			exitCond := s.negCond(ifInstruction, ifInstruction.Cond)
			if condition != "true" {
				// Negate the loop-stay condition so break triggers on the exit edge.
				exitCond = s.condExpr(ifInstruction, ifInstruction.Cond)
				if condition == exitCond {
					exitCond = s.negCond(ifInstruction, ifInstruction.Cond)
				}
			}
			fmt.Fprintf(s.text, "%s  if (%s) {\n", indent, exitCond)
			fmt.Fprintf(s.text, "%s    break;\n", indent)
			fmt.Fprintf(s.text, "%s  }\n", indent)
		}
		s.emitLoopPhis(loop, header, indent+"  ", true)
		fmt.Fprintf(s.text, "%s}\n", indent)
		if exit != 0 {
			s.emitRegion(exit, indent, stop)
		}
		return
	}
	s.emitLoopPhis(loop, header, indent, false)
	s.renderBlockInstructions(header, indent, conditionID)
	if bodyStart == 0 {
		fmt.Fprintf(s.text, "%swhile (true) {\n", indent)
	} else {
		fmt.Fprintf(s.text, "%swhile (%s) {\n", indent, condition)
	}
	prevLoop := s.activeLoop
	prevBodyIndent := s.loopBodyIndent
	prevNeedLabel := s.needContinueLabel
	prevEmittedLatch := s.emittedLatch
	s.activeLoop = loop
	s.loopBodyIndent = indent + "  "
	s.needContinueLabel = false
	s.emittedLatch = make(map[int64]bool)
	if bodyStart != 0 {
		bodyStop := copyStop(stop)
		bodyStop[loop.header] = true
		// A branch to the exit from inside the body is a break. The exit block
		// itself is emitted after the loop, so the arm does not inline it.
		previousExit := s.loopExit
		s.loopExit = exit
		s.emitRegion(bodyStart, indent+"  ", bodyStop)
		s.loopExit = previousExit
	}
	if s.needContinueLabel {
		fmt.Fprintf(s.text, "%s  __reify_continue_b%d: ;\n", indent, loop.header)
	}
	if len(s.emittedLatch) == 0 {
		s.emitLoopPhis(loop, header, indent+"  ", true)
	}
	s.activeLoop = prevLoop
	s.loopBodyIndent = prevBodyIndent
	s.needContinueLabel = prevNeedLabel
	s.emittedLatch = prevEmittedLatch
	// The header's own instructions compute the next iteration's condition from the
	// values the back edge just wrote. They ran once before the loop; repeating
	// them here is what makes the while condition depend on the current index
	// instead of the value it had at entry.
	s.renderBlockInstructions(header, indent+"  ", conditionID)
	fmt.Fprintf(s.text, "%s}\n", indent)
	if exit != 0 {
		s.emitRegion(exit, indent, stop)
	}
}

type phiAssign struct {
	lhs string
	rhs string
}

// emitParallelPhiAssigns lowers a parallel set of phi assignments into C-like
// statements. When no later assignment reads an earlier assignment's target,
// assignments print directly; when a swap or write-after-read cycle exists
// (e.g. `v1 = v2; v2 = v1;`), temporaries preserve parallel Phi semantics.
func (s *structurer) emitParallelPhiAssigns(assigns []phiAssign, indent string) {
	if len(assigns) == 0 {
		return
	}
	hasConflict := false
	written := make(map[string]bool, len(assigns))
	for _, a := range assigns {
		if written[a.rhs] {
			hasConflict = true
			break
		}
		written[a.lhs] = true
	}
	if !hasConflict {
		for _, a := range assigns {
			fmt.Fprintf(s.text, "%s%s = %s;\n", indent, a.lhs, a.rhs)
		}
		return
	}
	for i, a := range assigns {
		fmt.Fprintf(s.text, "%s_phi_tmp_%d = %s;\n", indent, i, a.rhs)
	}
	for i, a := range assigns {
		fmt.Fprintf(s.text, "%s%s = _phi_tmp_%d;\n", indent, a.lhs, i)
	}
}

func (s *structurer) emitLoopBackEdge(predID int64, indent string, needJump bool) {
	if s.activeLoop == nil {
		return
	}
	header := s.blocks[s.activeLoop.header]
	if header != nil {
		s.emitLoopLatchPhis(s.activeLoop, header, predID, indent)
	}
	if s.emittedLatch == nil {
		s.emittedLatch = make(map[int64]bool)
	}
	s.emittedLatch[predID] = true
	if needJump {
		fmt.Fprintf(s.text, "%sgoto __reify_continue_b%d;\n", indent, s.activeLoop.header)
		s.needContinueLabel = true
	}
}

func (s *structurer) emitLoopLatchPhis(loop *loopInfo, header *ssa.BasicBlock, predID int64, indent string) {
	phis := make([]*ssa.Phi, 0, len(header.Phis))
	for _, phiID := range header.Phis {
		instruction, ok := s.function.GetInstructionById(phiID)
		if !ok || instruction == nil {
			continue
		}
		phi, ok := ssa.ToPhi(instruction)
		if !ok || phi == nil || !s.valUsed(phi) {
			continue
		}
		phis = append(phis, phi)
	}
	sort.SliceStable(phis, func(i, j int) bool {
		return len(phis[i].GetValues()) > len(phis[j].GetValues())
	})
	predIdx := -1
	for idx, pred := range header.Preds {
		if pred == predID {
			predIdx = idx
			break
		}
	}
	var assigns []phiAssign
	for _, phi := range phis {
		values := phi.GetValues()
		if len(values) <= 1 {
			continue
		}
		lhs := assignName(phi)
		var value ssa.Value
		if len(values) == len(header.Preds) && predIdx >= 0 && predIdx < len(values) {
			value = values[predIdx]
		} else {
			value = values[len(values)-1]
		}
		if value == nil {
			continue
		}
		rhs := s.valName(value)
		if lhs != rhs {
			assigns = append(assigns, phiAssign{lhs: lhs, rhs: rhs})
		}
	}
	s.emitParallelPhiAssigns(assigns, indent)
}

func (s *structurer) emitLoopPhis(loop *loopInfo, header *ssa.BasicBlock, indent string, backEdge bool) {
	phis := make([]*ssa.Phi, 0, len(header.Phis))
	for _, phiID := range header.Phis {
		instruction, ok := s.function.GetInstructionById(phiID)
		if !ok || instruction == nil {
			continue
		}
		phi, ok := ssa.ToPhi(instruction)
		if !ok || phi == nil || !s.valUsed(phi) {
			continue
		}
		phis = append(phis, phi)
	}
	// Emit loop-carried values before one-edge aliases that may mention them.
	sort.SliceStable(phis, func(i, j int) bool {
		return len(phis[i].GetValues()) > len(phis[j].GetValues())
	})
	// Identify entry vs back-edge predecessor indices when Preds align with phi edges.
	entryIdx := -1
	backIdx := -1
	for idx, pred := range header.Preds {
		if loop.body[pred] {
			backIdx = idx
		} else if entryIdx < 0 {
			entryIdx = idx
		}
	}
	var assigns []phiAssign
	for _, phi := range phis {
		values := phi.GetValues()
		if len(values) == 0 {
			continue
		}
		lhs := assignName(phi)
		if len(values) == 1 {
			if !backEdge {
				name := s.valName(values[0])
				if lhs != name {
					assigns = append(assigns, phiAssign{lhs: lhs, rhs: name})
				}
			}
			continue
		}
		var value ssa.Value
		if len(values) == len(header.Preds) {
			if backEdge && backIdx >= 0 && backIdx < len(values) {
				value = values[backIdx]
			} else if !backEdge && entryIdx >= 0 && entryIdx < len(values) {
				value = values[entryIdx]
			}
		}
		if value == nil {
			value = values[0]
			if backEdge {
				value = values[len(values)-1]
			}
		}
		rhs := s.valName(value)
		if lhs != rhs {
			assigns = append(assigns, phiAssign{lhs: lhs, rhs: rhs})
		}
	}
	s.emitParallelPhiAssigns(assigns, indent)
}

func isZeroFoldedValue(v ssa.Value) bool {
	if v == nil {
		return false
	}
	if bin, ok := v.(*ssa.BinOp); ok && binaryFoldsAway(bin) {
		return true
	}
	if cast, ok := ssa.ToTypeCast(v); ok && cast != nil {
		if inner, ok := cast.GetValueById(cast.Value); ok {
			return isZeroFoldedValue(inner)
		}
	}
	return false
}

func isNoreturnCallInst(instruction ssa.Instruction) bool {
	call, ok := ssa.ToCall(instruction)
	if !ok || call == nil {
		return false
	}
	val, ok := call.GetValueById(call.Method)
	if !ok || val == nil {
		return false
	}
	name := val.GetName()
	if fn, ok := ssa.ToFunction(val); ok && fn != nil {
		name = fn.GetName()
	}
	norm := strings.TrimSpace(name)
	norm = strings.TrimSuffix(norm, "@plt")
	norm = strings.TrimSuffix(norm, ".abi0")
	norm = strings.TrimSuffix(norm, ".abiinternal")
	switch norm {
	case "os.Exit", "syscall.Exit",
		"runtime.gopanic", "runtime.throw", "runtime.fatalthrow",
		"exit", "_exit", "_Exit", "quick_exit", "abort", "_abort",
		"ExitProcess", "ExitThread", "FatalAppExitA", "FatalAppExitW",
		"_amsg_exit", "__fastfail", "__report_gsfailure",
		"__assert_fail", "__assert_rtn", "__assert_perror_fail", "_assert", "_wassert",
		"__stack_chk_fail", "__stack_chk_fail_local",
		"__chk_fail", "__fortify_fail", "__cxa_throw", "__cxa_rethrow",
		"_Unwind_Resume", "rust_begin_unwind", "std::process::exit",
		"thrd_exit", "pthread_exit":
		return true
	}
	return strings.HasPrefix(norm, "runtime.panic") ||
		strings.HasPrefix(norm, "runtime.fatal") ||
		strings.HasPrefix(norm, "core::panicking::panic") ||
		strings.HasPrefix(norm, "std::rt::begin_panic")
}

func (s *structurer) renderBlockInstructions(block *ssa.BasicBlock, indent string, skipCondition int64) {
	if s.loops[block.GetId()] == nil {
		s.renderMergePhis(block, indent)
	}
	lastWasNoreturn := false
	for _, instructionID := range block.Insts {
		instruction, ok := s.function.GetInstructionById(instructionID)
		if !ok || instruction == nil {
			continue
		}
		switch instruction.(type) {
		case *ssa.Jump, *ssa.If:
			continue
		}
		if skipCondition != 0 && instruction.GetId() == skipCondition && s.inlineCondition(skipCondition) {
			continue
		}
		if ret, isRet := instruction.(*ssa.Return); isRet && ret != nil && len(ret.GetValues()) == 0 && lastWasNoreturn {
			continue
		}
		renderInstructionAt(s.text, instruction, indent, s.rc)
		lastWasNoreturn = isNoreturnCallInst(instruction)
	}
}

func blockIf(block *ssa.BasicBlock) *ssa.If {
	if block == nil || len(block.Insts) == 0 {
		return nil
	}
	instruction, ok := block.GetInstructionById(block.Insts[len(block.Insts)-1])
	if !ok || instruction == nil {
		return nil
	}
	value, _ := instruction.(*ssa.If)
	return value
}

func blockJump(block *ssa.BasicBlock) *ssa.Jump {
	if block == nil || len(block.Insts) == 0 {
		return nil
	}
	instruction, ok := block.GetInstructionById(block.Insts[len(block.Insts)-1])
	if !ok || instruction == nil {
		return nil
	}
	value, _ := instruction.(*ssa.Jump)
	return value
}

func copyStop(stop map[int64]bool) map[int64]bool {
	result := make(map[int64]bool, len(stop)+1)
	for id := range stop {
		result[id] = true
	}
	return result
}

// renderMergePhis prints the phis of a join block. A loop header prints its own
// phis while the loop is emitted, so this skips it.
//
// A merge phi stands for one variable on every incoming edge, and the statements
// that follow read it as a single value, so the first edge names it.
func (s *structurer) renderMergePhis(block *ssa.BasicBlock, indent string) {
	for _, phiID := range block.Phis {
		if s.printedMergePhi[phiID] {
			continue
		}
		instruction, ok := s.function.GetInstructionById(phiID)
		if !ok || instruction == nil {
			continue
		}
		phi, ok := ssa.ToPhi(instruction)
		if !ok || phi == nil || !s.valUsed(phi) {
			continue
		}
		values := phi.GetValues()
		if len(values) == 0 {
			continue
		}
		name := assignName(representativePhiValue(values))
		if _, isConst := ssa.ToConstInst(values[0]); isConst || isZeroFoldedValue(values[0]) {
			// A constant has no assignment line of its own, so it is written here.
			name = s.valName(values[0])
		}
		lhs := assignName(phi)
		if lhs != name {
			fmt.Fprintf(s.text, "%s%s = %s;\n", indent, lhs, name)
		}
	}
}

// representativePhiValue picks the value a join is printed with. An entry
// parameter is the last choice: a register nobody wrote before the branch only
// happens to hold it, and naming it would pull a parameter into the signature.
func representativePhiValue(values []ssa.Value) ssa.Value {
	for _, value := range values {
		if value == nil {
			continue
		}
		if _, isParameter := value.(*ssa.Parameter); isParameter {
			continue
		}
		return value
	}
	return values[0]
}

// singleJumpTarget reports whether a block holds one unconditional jump and
// nothing else.
func singleJumpTarget(block *ssa.BasicBlock) (int64, bool) {
	if block == nil || len(block.Insts) != 1 || len(block.Phis) != 0 {
		return 0, false
	}
	instruction, ok := block.GetInstructionById(block.Insts[0])
	if !ok || instruction == nil {
		return 0, false
	}
	jump, ok := instruction.(*ssa.Jump)
	if !ok || jump == nil {
		return 0, false
	}
	return jump.To, true
}

// emitMergeArms prints a diamond whose arms only carry the values a join phi
// selects. Each arm assigns its own edge, which is the conditional expression the
// original instruction stood for.
func (s *structurer) emitMergeArms(join, thenBlock, elseBlock int64, condition, indent string) {
	joinBlock := s.blocks[join]
	if joinBlock == nil {
		return
	}
	fmt.Fprintf(s.text, "%sif (%s) {\n", indent, condition)
	s.printMergeEdges(joinBlock, thenBlock, indent+"  ")
	fmt.Fprintf(s.text, "%s} else {\n", indent)
	s.printMergeEdges(joinBlock, elseBlock, indent+"  ")
	fmt.Fprintf(s.text, "%s}\n", indent)
}

func (s *structurer) printMergeEdges(joinBlock *ssa.BasicBlock, pred int64, indent string) {
	if joinBlock == nil {
		return
	}
	key := [2]int64{joinBlock.GetId(), pred}
	if s.printedMergePred[key] {
		return
	}
	index := -1
	for at, candidate := range joinBlock.Preds {
		if candidate == pred {
			index = at
			break
		}
	}
	if index < 0 {
		return
	}
	s.printedMergePred[key] = true
	var assigns []phiAssign
	for _, phiID := range joinBlock.Phis {
		instruction, ok := s.function.GetInstructionById(phiID)
		if !ok || instruction == nil {
			continue
		}
		phi, ok := ssa.ToPhi(instruction)
		if !ok || phi == nil || index >= len(phi.Edge) {
			continue
		}
		value, ok := phi.GetValueById(phi.Edge[index])
		if !ok || value == nil {
			continue
		}
		lhs := assignName(phi)
		rhs := s.valName(value)
		if lhs != rhs {
			assigns = append(assigns, phiAssign{lhs: lhs, rhs: rhs})
		}
		s.printedMergePhi[phi.GetId()] = true
	}
	s.emitParallelPhiAssigns(assigns, indent)
}

// emitMergeTernary prints a diamond that selects one value as a conditional
// expression. It reports false when the merge carries anything else, because then
// the branches do more than choose a value.
func (s *structurer) emitMergeTernary(join, thenBlock, elseBlock int64, condition, indent string) bool {
	joinBlock := s.blocks[join]
	if joinBlock == nil || len(joinBlock.Phis) != 1 {
		return false
	}
	phiID := joinBlock.Phis[0]
	instruction, ok := s.function.GetInstructionById(phiID)
	if !ok || instruction == nil {
		return false
	}
	phi, ok := ssa.ToPhi(instruction)
	if !ok || phi == nil || len(phi.Edge) != len(joinBlock.Preds) {
		return false
	}
	whenTrue, ok := mergeEdgeValue(phi, joinBlock, thenBlock)
	if !ok {
		return false
	}
	whenFalse, ok := mergeEdgeValue(phi, joinBlock, elseBlock)
	if !ok {
		return false
	}
	fmt.Fprintf(s.text, "%s%s = (%s ? %s : %s);\n", indent, assignName(phi), condition, s.valName(whenTrue), s.valName(whenFalse))
	s.printedMergePhi[phiID] = true
	return true
}

// mergeEdgeValue returns the value a phi takes on the edge from one predecessor.
func mergeEdgeValue(phi *ssa.Phi, joinBlock *ssa.BasicBlock, pred int64) (ssa.Value, bool) {
	for at, candidate := range joinBlock.Preds {
		if candidate != pred || at >= len(phi.Edge) {
			continue
		}
		value, ok := phi.GetValueById(phi.Edge[at])
		if !ok || value == nil {
			return nil, false
		}
		return value, true
	}
	return nil, false
}

// armEndsAt reports whether a block ends with a jump to the merge block. The arm
// may hold other instructions; only its exit matters.
func (s *structurer) armEndsAt(id, join int64) bool {
	block := s.blocks[id]
	if block == nil || len(block.Insts) == 0 {
		return false
	}
	instruction, ok := block.GetInstructionById(block.Insts[len(block.Insts)-1])
	if !ok || instruction == nil {
		return false
	}
	jump, ok := instruction.(*ssa.Jump)
	if !ok || jump == nil {
		return false
	}
	return jump.To == join
}

// armsAreEmpty reports whether a block does nothing but jump to the merge.
func (s *structurer) armsAreEmpty(id, join int64) bool {
	target, ok := singleJumpTarget(s.blocks[id])
	return ok && target == join
}

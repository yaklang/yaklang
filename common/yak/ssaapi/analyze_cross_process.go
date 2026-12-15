package ssaapi

import (
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Only transitions between different functions get a frame, so the zero
// edge uniquely identifies the root caller. Keep call sites in the key:
// separate calls to the same function must get distinct visited sets.
type crossProcessEdge struct {
	fromFunc, toFunc int64
	fromID, toID     int64
}

type objectVisit struct {
	object, member, key int64
}

type intraProcess struct {
	// Scalar actuals already searched through their formal in this invocation.
	tracedFormals map[int64]bool
	tracedResult  bool
	valueVisited  map[int64]struct{}
	objectVisited map[objectVisit]struct{}
	// Symbolic fields already resolved in this invocation, independent
	// of which projections are still on the active traversal stack.
	resolvedReads map[resolvedInstKey]struct{}
}

type processAnalysisManager struct {
	// A descent owns its stacks and visited sets. Only membership is
	// queried, ordering of the active frames comes from the stack.
	crossProcessStack *utils.Stack[crossProcessEdge]
	crossProcessMap   map[crossProcessEdge]*intraProcess
	// Each time the value of top-def or bottom-use is called, it is a node.
	nodeStack *utils.Stack[*Value]
	// The value that leads to cross process occurrence
	causeStack *utils.Stack[*Value]
	// needRollBack is a flag that indicates whether the current analysis needs to be rolled back.
	needRollBack bool
}

func newAnalysisManager() *processAnalysisManager {
	c := &processAnalysisManager{
		crossProcessStack: utils.NewStack[crossProcessEdge](),
		crossProcessMap:   make(map[crossProcessEdge]*intraProcess),
		nodeStack:         utils.NewStack[*Value](),
		causeStack:        utils.NewStack[*Value](),
	}
	// init cross process stack status
	c.crossProcessStack.Push(crossProcessEdge{})
	c.crossProcessMap[crossProcessEdge{}] = newIntraProcess()
	return c
}

func newIntraProcess() *intraProcess {
	return &intraProcess{}
}

func (p *processAnalysisManager) setRollBack() {
	p.needRollBack = true
}

// tryCrossProcess determines if a cross-process action is needed.
// Returns:
//   - shouldExit: true if a cross-process is required, false otherwise.
//   - recoverCrossProcess: A function to recover the cross-process state if needed.
func (c *processAnalysisManager) tryCrossProcess(v *Value) (shouldExit bool, recoverCrossProcess func()) {
	edge, crosses := processTransition(c.peekNode(), v)
	if !crosses {
		return false, func() {}
	}
	if _, active := c.crossProcessMap[edge]; active {
		return true, func() {}
	}
	if c.needRollBack {
		return false, c.rollbackCrossProcess()
	}
	c.crossProcessStack.Push(edge)
	c.crossProcessMap[edge] = newIntraProcess()
	c.pushCause(c.peekNode())
	return false, func() {
		c.causeStack.Pop()
		delete(c.crossProcessMap, c.crossProcessStack.Pop())
	}
}

func (c *processAnalysisManager) rollbackCrossProcess() func() {
	// The sentinel represents analysis in the root caller, not a cross-call
	// frame. There is no outer context to roll back to. Removing it makes
	// every visit during the rollback window fail getCurrentIntraProcess.
	if c.crossProcessStack.Len() == 1 && c.crossProcessStack.Peek() == (crossProcessEdge{}) {
		return func() {}
	}
	node := c.popNode()
	restore := c.suspendCallFrame()
	return func() {
		c.pushNode(node)
		restore()
	}
}

// suspendCallFrame restores the caller's visited set and cause without
// changing the node path. A return still needs its input for projections.
func (c *processAnalysisManager) suspendCallFrame() func() {
	cause := c.popCause()
	if c.crossProcessStack.Len() == 0 {
		// TODO(scan-log): cross-process stack underflow before rollback; dataflow may abort early.
		log.Warnf("cross-process rollback skipped: stack already empty")
		return func() {
			c.pushCause(cause)
		}
	}
	edge := c.crossProcessStack.Pop()
	intra := c.crossProcessMap[edge]
	delete(c.crossProcessMap, edge)
	return func() {
		c.pushCause(cause)
		c.crossProcessStack.Push(edge)
		if intra != nil {
			c.crossProcessMap[edge] = intra
		}
	}
}

func (c *processAnalysisManager) getCurrentIntraProcess() (*intraProcess, bool) {
	if c.crossProcessStack.Len() == 0 {
		// TODO(scan-log): still possible if cross-process stack is corrupted; was common on
		// Grav scan before rollbackCrossProcess restored the root frame.
		log.Errorf("BUG:The cross process table is empty")
		return nil, false
	}
	intra, ok := c.crossProcessMap[c.crossProcessStack.Peek()]
	return intra, ok
}

// valueShould determines if a value should be processed.
// It checks the current intra-process state to see if the value has already been visited.
// Returns:
//   - bool: true if the value should be processed (not visited before), false otherwise.
//   - func(): A cleanup function to mark the value as unvisited if it was processed.
func (c *processAnalysisManager) valueShould(v *Value) (bool, func()) {
	intra, ok := c.getCurrentIntraProcess()
	if !ok {
		return false, func() {}
	}
	id := v.GetId()
	if _, seen := intra.valueVisited[id]; !seen {
		if intra.valueVisited == nil {
			intra.valueVisited = make(map[int64]struct{})
		}
		c.pushNode(v)
		intra.valueVisited[id] = struct{}{}
		return true, func() {
			c.popNode()
			delete(intra.valueVisited, id)
		}
	}
	return false, func() {}
}

func (c *processAnalysisManager) objectShould(object, key, member *Value) (bool, func()) {
	intra, ok := c.getCurrentIntraProcess()
	if !ok {
		return false, func() {}
	}
	if utils.IsNil(object) || utils.IsNil(member) || utils.IsNil(key) {
		return false, func() {}
	}
	visit := objectVisit{object.GetId(), member.GetId(), key.GetId()}
	if _, seen := intra.objectVisited[visit]; !seen {
		if intra.objectVisited == nil {
			intra.objectVisited = make(map[objectVisit]struct{})
		}
		intra.objectVisited[visit] = struct{}{}
		return true, func() {
			delete(intra.objectVisited, visit)
		}
	}
	return false, func() {}
}

func (c *processAnalysisManager) getLastCauseCall(typ AnalysisType) (result *Value) {
	value := c.peekCause()
	if value == nil {
		return nil
	}
	switch ret := value.getValue().(type) {
	case *ssa.Call:
		result = value
	case *ssa.SideEffect:
		callSide, ok := ret.GetValueById(ret.CallSite)
		if !ok {
			// TODO(scan-log): CallSite id missing after split-compile DB reload → instruction is nil downstream.
			return nil
		}
		result = value.NewValue(callSide)
	}
	return result
}

func (c *processAnalysisManager) getLastRecursiveNode() *Value {
	return c.peekNNode(1)
}

// Read the same enclosing function as GetFunction without allocating a new
// analysis node or changing its UID. A missing function has ID -1.
func enclosingFunctionID(v ssa.Value) int64 {
	if fn := v.GetFunc(); fn != nil {
		return fn.GetId()
	}
	return -1
}

func processTransition(from, to *Value) (crossProcessEdge, bool) {
	if from == nil || to == nil {
		return crossProcessEdge{}, false
	}
	a, b := from.getValue(), to.getValue()
	if utils.IsNil(a) || utils.IsNil(b) {
		return crossProcessEdge{}, false
	}
	caller, callee := enclosingFunctionID(a), enclosingFunctionID(b)
	if caller == callee {
		return crossProcessEdge{}, false
	}
	return crossProcessEdge{caller, callee, from.GetId(), to.GetId()}, true
}

func (c *processAnalysisManager) Path() []*Value {
	return c.nodeStack.Values()
}

func (c *processAnalysisManager) pushNode(value *Value) {
	c.nodeStack.Push(value)
}

func (c *processAnalysisManager) popNode() *Value {
	return c.nodeStack.Pop()
}

func (c *processAnalysisManager) popCause() *Value {
	return c.causeStack.Pop()
}

func (c *processAnalysisManager) peekNode() *Value {
	return c.nodeStack.Peek()
}

func (c *processAnalysisManager) peekNNode(n int) *Value {
	return c.nodeStack.PeekN(n)
}

func (c *processAnalysisManager) peekCause() *Value {
	return c.causeStack.Peek()
}

func (c *processAnalysisManager) pushCause(v *Value) {
	c.causeStack.Push(v)
}

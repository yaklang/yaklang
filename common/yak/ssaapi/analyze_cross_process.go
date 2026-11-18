package ssaapi

import (
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// crossProcessKey identifies one cross-call frame: the (from -> to) value pair
// plus the functions that own them. It replaces a SHA1 hex string key. The hash
// cost about 19M hashes and 18GB of string garbage per full-core run, all of it
// to key a set that only ever compares four integers.
type crossProcessKey struct {
	fromFunc, toFunc int64
	from, to         int64
	// tag separates the two sentinels from a real key. The former string form
	// had three distinct states too: the root frame, "no key available" (empty
	// string) and a real SHA1. Collapsing them changes how many cross-call
	// frames the descent opens, so they stay separate.
	tag uint8
}

const (
	crossProcessKeyReal uint8 = iota
	crossProcessKeyRoot
	crossProcessKeyMissing
)

// crossProcessRootKey is the root caller frame, pushed once at construction.
var crossProcessRootKey = crossProcessKey{tag: crossProcessKeyRoot}

// crossProcessMissingKey is the value calcCrossProcessKey reports when no node
// is on the stack, matching the former empty-string key.
var crossProcessMissingKey = crossProcessKey{tag: crossProcessKeyMissing}

// objectVisitKey identifies one (object, member, key) triple visited inside a
// frame. The previous key was a SHA1 hex string.
type objectVisitKey struct {
	object, member, key int64
}

type intraProcess struct {
	valueVisited  map[int64]struct{}
	objectVisited map[objectVisitKey]struct{}
}

type processAnalysisManager struct {
	// Use For Cross Process
	// each process stack have an intra process
	crossProcessStack *utils.Stack[crossProcessKey]
	crossProcessMap   map[crossProcessKey]*intraProcess
	// Each time the value of top-def or bottom-use is called, it is a node.
	nodeStack *utils.Stack[*Value]
	// The value that leads to cross process occurrence
	causeStack *utils.Stack[*Value]
	// needRollBack is a flag that indicates whether the current analysis needs to be rolled back.
	needRollBack bool
}

func newAnalysisManager() *processAnalysisManager {
	c := &processAnalysisManager{
		crossProcessStack: utils.NewStack[crossProcessKey](),
		crossProcessMap:   make(map[crossProcessKey]*intraProcess),
		nodeStack:         utils.NewStack[*Value](),
		causeStack:        utils.NewStack[*Value](),
	}
	// init cross process stack status
	c.crossProcessStack.Push(crossProcessRootKey)
	c.crossProcessMap[crossProcessRootKey] = newIntraProcess()
	return c
}

func newIntraProcess() *intraProcess {
	return &intraProcess{
		valueVisited:  make(map[int64]struct{}),
		objectVisited: make(map[objectVisitKey]struct{}),
	}
}

func (p *processAnalysisManager) setRollBack() {
	p.needRollBack = true
}

// tryCrossProcess determines if a cross-process action is needed.
// Returns:
//   - shouldExit: true if a cross-process is required, false otherwise.
//   - recoverCrossProcess: A function to recover the cross-process state if needed.
func (c *processAnalysisManager) tryCrossProcess(v *Value) (shouldExit bool, recoverCrossProcess func()) {
	if !c.needCrossProcess(v) {
		return false, func() {}
	}
	if c.existCrossProcess(v) {
		return true, func() {}
	}
	if c.needRollBack {
		return false, c.rollbackCrossProcess()
	}
	intra := newIntraProcess()
	key := c.calcCrossProcessKey(v)
	c.crossProcessStack.Push(key)
	c.crossProcessMap[key] = intra
	//log.Infof("----> cross process")
	c.pushCause(c.peekNode())
	return false, func() {
		// Recover Cross Process
		c.causeStack.Pop()
		key = c.crossProcessStack.Pop()
		delete(c.crossProcessMap, key)
		//log.Infof("<----- recover cross process")
	}
}

func (c *processAnalysisManager) rollbackCrossProcess() func() {
	// The sentinel represents analysis in the root caller, not a cross-call
	// frame. There is no outer context to roll back to. Removing it makes
	// every visit during the rollback window fail getCurrentIntraProcess.
	if c.crossProcessStack.Len() == 1 && c.crossProcessStack.Peek() == crossProcessRootKey {
		return func() {}
	}
	cause := c.popCause()
	node := c.popNode()
	if c.crossProcessStack.Len() == 0 {
		// TODO(scan-log): cross-process stack underflow before rollback; dataflow may abort early.
		log.Warnf("cross-process rollback skipped: stack already empty")
		return func() {
			c.pushNode(node)
			c.pushCause(cause)
		}
	}
	key := c.crossProcessStack.Pop()
	// TODO(scan-log): crossProcessRootKey is the sentinel frame; it must always be restored on recover
	// or getCurrentIntraProcess logs "cross process table is empty" during large-project scan.
	var intra *intraProcess
	if key != crossProcessMissingKey {
		intra = c.crossProcessMap[key]
		if key != crossProcessRootKey {
			delete(c.crossProcessMap, key)
		}
	}
	return func() {
		c.pushNode(node)
		c.pushCause(cause)
		if key != crossProcessMissingKey {
			c.crossProcessStack.Push(key)
			if intra != nil {
				c.crossProcessMap[key] = intra
			}
		}
	}
}

func (c *processAnalysisManager) needCrossProcess(v *Value) bool {
	last := c.nodeStack.Peek()
	if utils.IsNil(last) {
		return false
	}
	return needCrossProcess(last, v)
}

func (c *processAnalysisManager) existCrossProcess(current *Value) bool {
	if c.nodeStack.Len() == 0 || utils.IsNil(current) || utils.IsNil(current.getValue()) {
		return false
	}
	key := c.calcCrossProcessKey(current)
	_, ok := c.crossProcessMap[key]
	return ok
}

func (c *processAnalysisManager) getCurrentIntraProcess() (*intraProcess, bool) {
	if c.crossProcessStack.Len() == 0 {
		// TODO(scan-log): still possible if cross-process stack is corrupted; was common on
		// Grav scan before rollbackCrossProcess restored crossProcessRootKey.
		log.Errorf("BUG:The cross process table is empty")
		return nil, false
	}
	key := c.crossProcessStack.Peek()
	intra, ok := c.crossProcessMap[key]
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
	if _, ok = intra.valueVisited[id]; !ok {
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
	visitKey := objectVisitKey{object: object.GetId(), member: member.GetId(), key: key.GetId()}
	if _, ok = intra.objectVisited[visitKey]; !ok {
		intra.objectVisited[visitKey] = struct{}{}
		return true, func() {
			delete(intra.objectVisited, visitKey)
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

func (c *processAnalysisManager) calcCrossProcessKey(v *Value) crossProcessKey {
	if c == nil || c.nodeStack == nil {
		return crossProcessMissingKey
	}
	if c.nodeStack.Len() < 1 {
		return crossProcessMissingKey
	}
	last := c.nodeStack.Peek()
	return calcCrossProcessKey(last, v)
}

// needCrossProcess determines whether a cross-process transition is required by comparing
// the functions of two values (from and to). If either value or its associated node is nil,
// it returns false. Otherwise, it checks if the IDs of the functions associated with the
// two values are different, indicating a need for a cross-process transition.
func needCrossProcess(from *Value, to *Value) bool {
	if utils.IsNil(from) || utils.IsNil(from.getValue()) || utils.IsNil(to) || utils.IsNil(to.getValue()) {
		return false
	}
	return from.GetFunction().GetId() != to.GetFunction().GetId()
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

func calcCrossProcessKey(from *Value, to *Value) crossProcessKey {
	var key crossProcessKey
	if from == nil || from.getValue() == nil {
		key.fromFunc = -1
		key.from = -1
	} else {
		key.from = from.GetId()
		key.fromFunc = from.GetFunction().GetId()
	}
	if to == nil || to.getValue() == nil {
		key.toFunc = -1
		key.to = -1
	} else {
		key.toFunc = to.GetFunction().GetId()
		key.to = to.GetId()
	}
	return key
}

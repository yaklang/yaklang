package compiler

import (
	"github.com/yaklang/go-llvm"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// capturedCellSlot is the entry alloca holding a shared capture pointer.
// blockID is the block that stores the malloc'd pointer into that alloca.
type capturedCellSlot struct {
	alloca  llvm.Value
	blockID int64
}

// redirectedSlotSource records where an SSA value's storage was redirected:
// the free-value binding index whose heap slot now holds the value, plus an
// entry-block alloca that holds the materialized closure object. The closure
// is stored into the alloca at the redirecting side-effect and reloaded at
// each use site, so the closure word dominates every redirected load/store
// even when the side-effect lives in a different block (loop-carried phis).
type redirectedSlotSource struct {
	closureSlot llvm.Value
	index       int64
}

// materializedClosureArg is a closure object built for a call argument, paired
// with the SSA function it was materialized from.
type materializedClosureArg struct {
	value llvm.Value
	fnID  int64
}

type functionCompileContext struct {
	current *ssa.Function

	// ownerValueIDs is the set of SSA value ids that belong to current. It is
	// used to reject cross-function references (front-end artifacts where a
	// value from another function leaks into this function's instruction
	// graph) before they are lazily compiled.
	ownerValueIDs map[int64]struct{}

	invokeCtx   llvm.Value
	returnBlock llvm.BasicBlock
	// entryBlock is the function's real entry block. compileAssert rebinds
	// c.Blocks[fn.EnterBlock] to the assert continuation, so slot allocation
	// and def anchoring must use this stable reference instead of looking up
	// the (possibly rebound) entry id.
	entryBlock     llvm.BasicBlock
	llvmFn         llvm.Value
	activeBlockID  int64
	compiledBlocks map[int64]struct{}
	valueSlots     map[int64]llvm.Value
	storedValues   map[int64]struct{}
	// weakPhiAliases maps a sequential weak-update Phi (prior value plus a
	// side effect in the same block) to the edge that carries the value after
	// the call. Such a Phi is not a CFG merge and has no predecessor edges to
	// store, so reads resolve the aliased side effect at the use site.
	weakPhiAliases map[int64]int64
	// freeValuePointers maps a closure free-value parameter id to the slot
	// pointer captured at closure creation. Reads/writes of by-reference free
	// values go through this pointer so mutable captures persist across calls
	// and shared loop variables see the final value.
	freeValuePointers map[int64]llvm.Value
	// capturedCells maps a variable name to an entry-block alloca that holds
	// the heap slot shared with closures. The slot pointer itself is created
	// at the capture site, which may not dominate later reads; uses load the
	// pointer from this alloca. blockID is the block that stores the real
	// pointer. A use that block does not dominate must ignore the cell: the
	// alloca is still null there, and another loop variable of the same name
	// is a different binding. Per-iteration loop variables are not entered
	// here: each closure gets a private slot.
	capturedCells map[string]capturedCellSlot
	// transitiveCapturePointers maps an ancestor value id to a heap slot this
	// function received for a nested closure. The function may never mention
	// the variable; the slot still has to be shared downward.
	transitiveCapturePointers map[int64]llvm.Value
	// materializedClosures maps a closure call instruction id to the closure
	// object invoked there (freshly materialized, or an existing value such
	// as a returned function). SideEffect instructions after the call read
	// captured variables through these slots.
	materializedClosures map[int64]llvm.Value
	// materializedClosureArgs maps a call instruction id to closure objects
	// passed as call arguments (extern/yaklib callbacks). SideEffects after
	// the call read captured variables from these slots as well. Each entry
	// remembers the SSA function it was built from, because one call can pass
	// several callbacks and a side effect must read the slot of the callback
	// that performed the write.
	materializedClosureArgs map[int64][]materializedClosureArg
	// redirectedSlots maps an SSA value id whose storage was redirected to a
	// closure's heap free-value slot. Reads/writes of that id resolve the slot
	// pointer lazily at each use site (calling yak_runtime_get_closure_free_slot),
	// so closures invoked indirectly (filesys/zip callbacks) propagate scalar
	// mutations to the caller without a direct call-site side-effect readback.
	redirectedSlots map[int64]redirectedSlotSource
	// redirectedClosureAllocas holds the entry-block alloca that parks the
	// closure object word for each redirected SSA value, so the closure stays
	// dominant over every redirected load/store.
	redirectedClosureAllocas map[int64]llvm.Value

	exceptionValueIDs map[int64]struct{}
	// exceptionIDsByCatchBody lists the catch-variable ids bound by each catch
	// body block. Those variables are a snapshot of the panic word taken on
	// entry, not a live alias of it.
	exceptionIDsByCatchBody map[int64][]int64
	// exceptionSlots holds the entry-block alloca for each catch variable.
	exceptionSlots       map[int64]llvm.Value
	activeHandlerByBlock map[int64]int64
	catchBodyByHandler   map[int64]int64
	catchTargetByBlock   map[int64]int64
	switchHandlers       map[int64]*switchHandlerInfo
	pendingMemberSets    map[string]pendingMemberSet
	pendingMemberSetKeys []string
	// foldedMemberWrites maps an SSA block id to member writes whose value
	// was folded into a placeholder parked in another block by #5720. The
	// member-call variable's scope identifies the block where the assignment
	// actually executes (loop body, if branch, ...).
	foldedMemberWrites     map[int64][]foldedMemberWrite
	foldedMemberWritesDone bool

	// deferGuardSlots maps a deferred instruction id to an entry-block slot.
	// The slot is 0 until the block that contained the defer statement stores 1.
	deferGuardSlots map[int64]llvm.Value
	// deferArmAtStart lists deferred instruction ids armed on entry to a block
	// (the defer was the first instruction there).
	deferArmAtStart map[int64][]int64
	// deferArmAfter lists deferred instruction ids armed after an instruction
	// in the block that contained the defer statement.
	deferArmAfter map[int64][]int64
}

type switchHandlerInfo struct {
	condID       int64
	labelIDs     []int64
	trueBlockID  int64
	falseBlockID int64
}

type pendingMemberSet struct {
	source   ssa.Value
	resultID int64
	obj      ssa.Value
	key      ssa.Value
	direct   bool
}

type foldedMemberWrite struct {
	value    ssa.Value
	resultID int64
	variable *ssa.Variable
}

func newFunctionCompileContext(fn *ssa.Function) *functionCompileContext {
	return &functionCompileContext{
		current:           fn,
		compiledBlocks:    make(map[int64]struct{}),
		pendingMemberSets: make(map[string]pendingMemberSet),
	}
}

func (c *Compiler) currentFunction() *ssa.Function {
	if c == nil || c.function == nil {
		return nil
	}
	return c.function.current
}

// entryBlockFor returns the function's real entry block. compileAssert
// rebinds c.Blocks[fn.EnterBlock] to an assert continuation, so callers that
// must anchor allocas/defs at the true entry use this stable reference.
func (c *Compiler) entryBlockFor(fn *ssa.Function) llvm.BasicBlock {
	if c == nil || fn == nil {
		return llvm.BasicBlock{}
	}
	if c.function != nil && c.function.current == fn && !c.function.entryBlock.IsNil() {
		return c.function.entryBlock
	}
	if bb, ok := c.Blocks[fn.EnterBlock]; ok && !bb.IsNil() {
		return bb
	}
	return llvm.BasicBlock{}
}

func (c *Compiler) ensureOwnerValueIDs(fn *ssa.Function) {
	if c == nil || c.function == nil || fn == nil || c.function.ownerValueIDs != nil {
		return
	}
	ids := make(map[int64]struct{})
	for _, pid := range fn.Params {
		ids[pid] = struct{}{}
	}
	for _, pid := range fn.ParameterMembers {
		ids[pid] = struct{}{}
	}
	for _, vid := range fn.FreeValues {
		ids[vid] = struct{}{}
	}
	for _, blockID := range fn.Blocks {
		blockVal, ok := fn.GetValueById(blockID)
		if !ok {
			continue
		}
		bb, ok := ssa.ToBasicBlock(blockVal)
		if !ok || bb == nil {
			continue
		}
		for _, iid := range bb.Insts {
			ids[iid] = struct{}{}
		}
		for _, pid := range bb.Phis {
			ids[pid] = struct{}{}
		}
	}
	c.function.ownerValueIDs = ids
}

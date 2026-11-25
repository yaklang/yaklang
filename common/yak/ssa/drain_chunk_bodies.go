package ssa

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/utils"
)

// DrainChunkSize controls the optional serial, disk-backed Go body pass.
func DrainChunkSize() int {
	raw := strings.TrimSpace(os.Getenv("YAK_SSA_DRAIN_CHUNK"))
	if strings.EqualFold(raw, "true") || strings.EqualFold(raw, "on") {
		return 256
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 0
	}
	return n
}

// The scheduler joins other owners of the store before entering this drain.
// Never use the end-of-program flush here: a pending function already owns an
// entry block, but the writer cannot update that row once it has been saved.
type drainBodyChunk struct {
	prog  *Program
	size  int
	built int
	batch []*Function
	stats *os.File
	// Reject counters: which guard keeps resident rows alive. Read them from
	// the checkpoint trace before widening any locality rule.
	scanned, accepted            int
	rLazy, rKind, rCold, rMember int
	rUsers, rVars, rFunc, rEvict int
	// members counts the selected values that are members of an object. Their
	// offsets live in the auxiliary stores, so a checkpoint that evicts one
	// must drain those stores after the rows are durable.
	members int
}

// drainOpenEligibility lets the checkpoint treat a function whose lazy
// builders are all drained as complete even before Function.finished is set.
// Go package functions rarely reach finished during the compile, so the old
// IsFinished gate scanned only a small fraction of a unit's instructions
// (phpparser: 162,286 of 973,504 scanned). YAK_SSA_DRAIN_OPEN=1 enables it.
var drainOpenEligibility = func() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("YAK_SSA_DRAIN_OPEN"))) {
	case "1", "true", "on":
		return true
	}
	return false
}()

// drainMemberRelease lets a checkpoint evict a completed function's member
// values (param.member, object.field) after the object's offset rows are
// durable. The owner object itself stays resident until the batch barrier.
// Measured on utils (chunk=64): peak 2.95 GiB with members versus 2.83
// without, and only a handful of members are selected per checkpoint, so it
// stays opt-in until a run shows a gain. YAK_SSA_DRAIN_MEMBERS=1 enables it.
var drainMemberRelease = func() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("YAK_SSA_DRAIN_MEMBERS"))) {
	case "1", "true", "on":
		return true
	}
	return false
}()

func (c *drainBodyChunk) trace(phase, name string, rows, locals int) {
	if c.stats != nil {
		fmt.Fprintf(c.stats, "%d %s program=%q fn=%q built=%d selected=%d locals=%d resident=%d\n",
			time.Now().UnixMilli(), phase, c.prog.GetProgramName(), name, c.built, rows, locals, c.prog.Cache.CountInstruction())
	}
}

// MarkBodyClosed records that no later builder can append to this body.
func (f *Function) MarkBodyClosed() { f.bodyClosed.Store(true) }

// IsBodyClosed reports whether the body is immutable and reloadable by id.
func (f *Function) IsBodyClosed() bool { return f != nil && f.bodyClosed.Load() }

func (c *drainBodyChunk) addFinished(fn *Function) error {
	c.built++
	drained := fn.IsFinished()
	if drainOpenEligibility {
		drained = !fn.hasPending()
	}
	if drained && !fn.hasPending() && !fn.IsExtern() && !isLongLivedPackageFunction(fn) && fn.GetName() != "init" && fn.GetName() != "main" && !isLiveContainerFunction(fn) {
		// This is the closure proof the two-pass body release needs: nothing can
		// emit into this body any more, so it may be dropped and reloaded by id.
		fn.bodyClosed.Store(true)
		c.batch = append(c.batch, fn)
	}
	if c.built%c.size == 0 {
		return c.flush()
	}
	return nil
}

// peek does not reload a row or cancel an in-flight save.
func (c *drainBodyChunk) peek(id int64) Instruction {
	s := c.prog.Cache.instructions
	if s.writer != nil {
		x, _ := s.writer.PeekResident(id)
		return x
	}
	x, _ := s.resident.Get(id)
	return x
}

// A value with a member/owner, closure, pointer, or nonlocal alias can still
// be changed by another body. Unknown or nonresident users are not evidence
// of locality. Keep such values for the existing program barrier.
// drainEvictAll lets a checkpoint evict every instruction row of an admitted
// function, not only the private ones. A later reader reloads a row by id, so
// the CFG and the values survive in the database; what leaves memory is the
// object graph of a body no later build can emit into. YAK_SSA_DRAIN_EVICT_ALL
// keeps it off until a target shows a gain.
var drainEvictAll = func() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("YAK_SSA_DRAIN_EVICT_ALL"))) {
	case "1", "true", "on":
		return true
	}
	return false
}()

func (c *drainBodyChunk) privateInstruction(fn *Function, inst Instruction) bool {
	c.scanned++
	if inst == nil || inst.IsLazy() || inst.IsExtern() {
		c.rLazy++
		return false
	}
	if inst.getAnInstruction().GetCachedFunc() != fn {
		c.rFunc++
		return false
	}
	switch inst.GetOpcode() {
	case SSAOpcodeParameterMember:
		// A member is no longer part of the function's own signature once the
		// body is finished; its owner reloads it by id. Without the flag the
		// old rule keeps it for the batch barrier.
		if !drainMemberRelease {
			c.rKind++
			return false
		}
	case SSAOpcodeFunction, SSAOpcodeParameter, SSAOpcodeFreeValue, SSAOpcodeBasicBlock:
		// Child bodies, parameters and free values are the function's public
		// surface. They belong to other bodies and the ordinary barrier.
		c.rKind++
		return false
	}
	// CFG terminators are Instruction, not Value; they belong to the block.
	v, ok := inst.(Value)
	if !ok {
		c.accepted++
		return true
	}
	a := v.getAnValue()
	if a == nil || a.capturedByClosure || a.coldOrNil() != nil {
		c.rCold++
		return false
	}
	if a.IsObject() {
		c.rMember++
		return false
	}
	if a.IsMember() && !drainMemberRelease {
		c.rMember++
		return false
	}
	for _, id := range a.snapshotUserIDs() {
		u := c.peek(id)
		if u == nil || u.IsLazy() || u.getAnInstruction().GetCachedFunc() != fn {
			c.rUsers++
			return false
		}
	}
	private := true
	a.getVariablesMap().ForEach(func(_ string, v *Variable) bool {
		private = localDrainVariable(fn, v)
		return private
	})
	if !private {
		c.rVars++
		return false
	}
	if a.IsMember() {
		c.members++
	}
	c.accepted++
	return true
}

func localDrainVariable(fn *Function, v *Variable) bool {
	if v == nil || v.Versioned == nil || !v.GetLocal() || v.GetCross() || v.IsMemberCall() || v.IsPointer() {
		return false
	}
	scope, ok := v.GetScope().(*ScopeInstance)
	return ok && scope != nil && scope.fun == fn && (fn.builder == nil || fn.builder.capturedNames == nil || !fn.builder.capturedNames.Have(v.GetName()))
}

type drainScopeName struct {
	scope *ScopeInstance
	name  string
	vars  []*Variable
}

// flush selects from these functions' blocks, not from the program's store.
// In particular Params, FreeValues, ChildFuncs, and SideEffects are interfaces
// to other bodies, not inventories of instructions this function may evict.
func (c *drainBodyChunk) flush() error {
	if len(c.batch) == 0 {
		return nil
	}
	store := c.prog.Cache.instructions
	selected := make(map[int64]bool)
	var ids []int64
	selectID := func(id int64) {
		if id > 0 && !selected[id] {
			selected[id] = true
			ids = append(ids, id)
		}
	}
	var names []drainScopeName
	var blocks []*BasicBlock
	for _, fn := range c.batch {
		if fn.hasPending() || fn.GetProgram() != c.prog {
			continue
		}
		if !drainOpenEligibility && !fn.IsFinished() {
			continue
		}
		var ownBlocks []*BasicBlock
		for _, bid := range fn.Blocks {
			block, ok := c.peek(bid).(*BasicBlock)
			if !ok || block.GetCachedFunc() != fn {
				continue
			}
			ownBlocks = append(ownBlocks, block)
			for _, list := range [][]int64{block.Phis, block.Insts} {
				for _, id := range list {
					// The private-value rule decides what may be *unlinked*
					// from a scope. Eviction only removes a resident row, and
					// every row reloads by id, so a finished function may
					// hand back all of its instructions.
					if drainEvictAll || c.privateInstruction(fn, c.peek(id)) {
						selectID(id)
					}
				}
			}
		}
		// Child builders share enclosing scopes by pointer, not just by id.
		// Keep those scopes and the public call signature, including the CFG
		// id list on Function, until the normal barrier.
		if fn.parent != 0 || len(fn.ChildFuncs) != 0 || len(fn.FreeValues) != 0 || len(fn.SideEffects) != 0 || (fn.Type != nil && len(fn.Type.SideEffects) != 0) {
			continue
		}
		localScopes := make(map[*ScopeInstance]bool)
		for _, block := range ownBlocks {
			s, ok := block.ScopeTable.(*ScopeInstance)
			if block.IsObject() || block.IsMember() {
				continue
			}
			if block.ScopeTable == nil {
				selectID(block.GetId())
				continue
			}
			if !ok || s == nil || s.fun != fn {
				continue
			}
			allLocal, seen := localScopes[s]
			if !seen {
				allLocal = true
				for _, head := range s.GetAllVariables() {
					if utils.IsNil(head) {
						allLocal = false
						continue
					}
					name := drainScopeName{scope: s, name: head.GetName()}
					for _, version := range s.GetCurrentVariables(name.name) {
						v, ok := version.(*Variable)
						if !ok || !localDrainVariable(fn, v) || utils.IsNil(v.Value) || !selected[v.Value.GetId()] {
							name.vars = nil
							break
						}
						name.vars = append(name.vars, v)
					}
					if len(name.vars) > 0 {
						names = append(names, name)
					} else {
						allLocal = false
					}
				}
				localScopes[s] = allLocal
			}
			if allLocal {
				selectID(block.GetId())
				blocks = append(blocks, block)
			}
		}
	}
	if store.writer != nil {
		pending := make([]int64, 0, len(ids))
		for _, id := range ids {
			if !store.isPersisted(id) {
				store.reserveID(id)
				pending = append(pending, id)
			}
		}
		store.writer.MarkDirtyAsync(pending, utils.EvictionReasonCapacityReached)
		// Mark every selected key for eviction. DeleteIfSettled alone never
		// fires here: the resident cache's TTL flush marks entries pending,
		// so a clean delete loses the race and the object stays resident.
		// The write pipeline deletes each key from FinishPersist once its
		// (possibly fingerprint-skipped) save settles, and Barrier waits for
		// that, so the checkpoint really shrinks the resident map.
		store.writer.Evict(ids, utils.EvictionReasonCapacityReached)
		if err := store.BarrierErr(); err != nil {
			return err
		}
	} else if err := store.residentCache.FlushKeys(ids); err != nil {
		return err
	}
	// A member value is reached through its owner's offset row, not only
	// through its own instruction row. Drain the auxiliary stores now, while
	// the rows are durable and before any selected id leaves the resident map.
	if c.members > 0 {
		c.prog.Cache.FlushAuxSavers()
		c.prog.Cache.FlushInstructionSaver()
	}
	// A rejected save need not be a database error. Keep the strong scope
	// links unless every selected id is known to have a durable row.
	for _, id := range ids {
		if !store.isPersisted(id) {
			return fmt.Errorf("drain checkpoint: %s instruction %d was not persisted", c.prog.GetProgramName(), id)
		}
	}
	for _, block := range blocks {
		block.ScopeTable = nil
	}
	reload := func(id int64) (Value, bool) {
		inst := store.reloadPersistedInstruction(id)
		if inst == nil {
			return nil, false
		}
		return ToValue(inst)
	}
	locals := 0
	for _, n := range names {
		for _, v := range n.vars {
			if utils.IsNil(v.Value) {
				continue
			} // same version in two scope views
			vID := v.Value.GetId()
			n.scope.UnlinkValue(v.Value)
			v.DetachRetained(vID, reload)
			locals++
		}
		n.scope.DropName(n.name)
	}
	for _, id := range ids {
		if store.writer != nil {
			if _, ok := store.writer.PeekResident(id); !ok {
				c.rEvict++
			}
		} else if store.residentCache.DeleteClean(id) {
			c.rEvict++
		}
	}
	closedBodies := c.releaseClosedBodyScopes()
	if closedBodies > 0 {
		c.trace("body-closed", "", closedBodies, 0)
	}
	if c.stats != nil {
		fmt.Fprintf(c.stats, "%d reject program=%q scanned=%d ok=%d lazy=%d kind=%d cold=%d member=%d members=%d users=%d vars=%d func=%d evicted=%d/%d\n",
			time.Now().UnixMilli(), c.prog.GetProgramName(), c.scanned, c.accepted,
			c.rLazy, c.rKind, c.rCold, c.rMember, c.members, c.rUsers, c.rVars, c.rFunc, c.rEvict, len(ids))
	}
	c.trace("flush", "", len(ids), locals)
	c.members = 0
	clear(c.batch)
	c.batch = c.batch[:0]
	return nil
}

// LazyBuildCurrentProgramChunked requires exclusive compile-thread access to
// the instruction store. The ordinary, possibly nested build path never
// takes a process-global lock or invokes this mid-build checkpoint.
func (p *Program) LazyBuildCurrentProgramChunked(size int) error {
	if p == nil || size <= 0 || p.Cache == nil || p.Cache.instructions == nil || p.Cache.instructions.mode != ProgramCacheDBWrite || p.Cache.IsInstructionSpillDisabled() {
		drainProgramLazy(p)
		return nil
	}
	c := drainBodyChunk{prog: p, size: size}
	if path := os.Getenv("YAK_SSA_DRAIN_CHUNK_STATS"); path != "" {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
		if err != nil {
			return err
		}
		defer f.Close()
		c.stats = f
	}
	c.trace("chunk-start", "", 0, 0)
	if err := p.drainBodies(&c); err != nil {
		return err
	}
	c.trace("chunk-done", "", 0, 0)
	for _, f := range p.snapshotFixImportCallbacks() {
		f()
	}
	return nil
}

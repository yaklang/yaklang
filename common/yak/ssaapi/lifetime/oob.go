package lifetime

import (
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// FindOOB reports out-of-bounds accesses whose byte offset and object capacity
// are both known at compile time.
//
// The checker is anchor-driven: it reads allocation objects and access events
// from the relational memory store, then resolves each address to a normalized
// place. It performs no whole-program fixed-point iteration.
func FindOOB(prog *ssa.Program) []*Finding {
	if prog == nil {
		return nil
	}
	store := prog.MemFacts()
	if store == nil {
		return nil
	}
	ops := store.OpsByKinds(
		ssadb.MemOpIndexAddr,
		ssadb.MemOpPtrOffset,
		ssadb.MemOpLoad,
		ssadb.MemOpStore,
		ssadb.MemOpDeref,
	)
	// Compute each op's places once. Address computations are the anchors;
	// dependent loads and stores are only resolved when their target is one of
	// those address sites, so ordinary field traffic never enters the walk.
	accesses := make([][]oobAccess, len(ops))
	unreachable := make([]bool, len(ops))
	blockReachMemo := make(map[int64]bool)
	addressSites := make(map[int64]struct{})
	for i, op := range ops {
		if op == nil {
			continue
		}
		if oobOpUnreachable(prog, op, blockReachMemo) {
			unreachable[i] = true
			continue
		}
		accesses[i] = oobAccesses(prog, op)
		switch ssadb.MemOpKind(op.OpKind) {
		case ssadb.MemOpIndexAddr, ssadb.MemOpPtrOffset:
			if op.SiteID > 0 {
				addressSites[op.SiteID] = struct{}{}
			}
		}
	}

	seen := make(map[int64]struct{})
	var findings []*Finding
	for i, op := range ops {
		if op == nil || op.SiteID <= 0 || op.TargetID <= 0 || unreachable[i] {
			continue
		}
		switch ssadb.MemOpKind(op.OpKind) {
		case ssadb.MemOpLoad, ssadb.MemOpStore, ssadb.MemOpDeref:
			// The address computation is the canonical access. Its width is
			// the access width; a dependent store may carry a register width
			// (for example a one-byte char store recorded as eight bytes).
			if _, ok := addressSites[op.TargetID]; ok {
				continue
			}
		}
		use := resolveInstructionValue(prog, op.SiteID)
		if use == nil {
			continue
		}
		for _, access := range accesses[i] {
			if !accessViolates(access) {
				continue
			}
			if _, ok := seen[op.SiteID]; ok {
				continue
			}
			seen[op.SiteID] = struct{}{}
			findings = append(findings, &Finding{
				Use:      use,
				FreedObj: access.objectID,
				Kind:     KindOOB,
			})
		}
	}
	return findings
}

// oobOpUnreachable skips accesses on a branch guarded by a constant
// condition, such as `i = 5; if (i < 4) { a[i] = 1; }`.
func oobOpUnreachable(prog *ssa.Program, op *ssadb.IrMemOp, memo map[int64]bool) bool {
	if prog == nil || op == nil || op.FuncID <= 0 || op.BlockID <= 0 {
		return false
	}
	inst, ok := prog.GetInstructionById(op.FuncID)
	if !ok || inst == nil {
		return false
	}
	fn, ok := ssa.ToFunction(inst)
	if !ok || fn == nil {
		return false
	}
	block, ok := fn.GetBasicBlockByID(op.BlockID)
	if !ok || block == nil {
		return false
	}
	return !oobBlockReachable(fn, block.GetId(), memo, make(map[int64]struct{}))
}

// oobBlockReachable follows predecessor edges and treats an edge guarded by a
// constant-false condition as infeasible. A block is unreachable only when all
// incoming edges are infeasible. Cycles are treated as reachable to stay
// conservative.
func oobBlockReachable(fn *ssa.Function, blockID int64, memo map[int64]bool, visiting map[int64]struct{}) bool {
	if fn == nil || blockID <= 0 {
		return true
	}
	if reachable, ok := memo[blockID]; ok {
		return reachable
	}
	block, ok := fn.GetBasicBlockByID(blockID)
	if !ok || block == nil {
		return true
	}
	if block.Reachable() == ssa.BasicBlockUnReachable {
		memo[blockID] = false
		return false
	}
	if _, ok := visiting[blockID]; ok {
		return true
	}
	visiting[blockID] = struct{}{}
	defer delete(visiting, blockID)

	if len(block.Preds) == 0 {
		memo[blockID] = true
		return true
	}
	reachable := false
	for _, predID := range block.Preds {
		pred, ok := fn.GetBasicBlockByID(predID)
		if !ok || pred == nil {
			continue
		}
		if ifInst := lastIfInstruction(pred); ifInst != nil {
			if cond, ok := ifInst.GetValueById(ifInst.Cond); ok && cond != nil {
				if value, ok := evalConstBool(cond); ok {
					if ifInst.True == blockID && !value {
						continue
					}
					if ifInst.False == blockID && value {
						continue
					}
				}
			}
		}
		if oobBlockReachable(fn, predID, memo, visiting) {
			reachable = true
			break
		}
	}
	memo[blockID] = reachable
	return reachable
}

func lastIfInstruction(block *ssa.BasicBlock) *ssa.If {
	if block == nil {
		return nil
	}
	inst := block.LastInst()
	if inst == nil {
		return nil
	}
	if ifInst, ok := ssa.ToIfInstruction(inst); ok {
		return ifInst
	}
	return nil
}

func evalConstBool(v ssa.Value) (bool, bool) {
	if v == nil {
		return false, false
	}
	if c, ok := ssa.ToConstInst(v); ok && c != nil {
		if raw := c.GetRawValue(); raw != nil {
			switch value := raw.(type) {
			case bool:
				return value, true
			case int:
				return value != 0, true
			case int32:
				return value != 0, true
			case int64:
				return value != 0, true
			case uint32:
				return value != 0, true
			case uint64:
				return value != 0, true
			}
		}
		text := strings.ToLower(strings.TrimSpace(c.String()))
		switch text {
		case "true":
			return true, true
		case "false":
			return false, true
		}
		if n, err := strconv.ParseInt(text, 0, 64); err == nil {
			return n != 0, true
		}
	}
	return false, false
}

func accessViolates(access oobAccess) bool {
	if access.capacity < 0 {
		return false
	}
	return access.offset < 0 || access.offset+access.width > access.capacity
}

type oobAccess struct {
	objectID int64
	offset   int64
	width    int64
	capacity int64
}

func oobAccesses(prog *ssa.Program, op *ssadb.IrMemOp) []oobAccess {
	kind := ssadb.MemOpKind(op.OpKind)
	baseID := op.TargetID
	extra := int64(0)
	switch kind {
	case ssadb.MemOpIndexAddr, ssadb.MemOpPtrOffset:
		if ssadb.MemOpFlags(op.Flags)&ssadb.MemOpFlagOffsetKnown == 0 {
			if op.AuxValueID <= 0 {
				return nil
			}
			var index int64
			var ok bool
			if st := getState(prog); st != nil {
				index, ok = st.resolveIndexValue(prog, op.AuxValueID)
			} else {
				index, ok = ssa.EvalConstIntValue(resolveInstructionValue(prog, op.AuxValueID))
			}
			if !ok {
				return nil
			}
			stride := op.ByteWidth
			if stride <= 0 {
				stride = 1
			}
			extra = index * stride
		}
		extra += op.ConstOffset
	}
	places := prog.ResolvePlaces(baseID)
	if len(places) == 0 {
		return nil
	}
	out := make([]oobAccess, 0, len(places))
	for _, place := range places {
		obj, ok := prog.MemFacts().GetObject(place.ObjectID)
		if !ok || obj == nil {
			continue
		}
		// Scalar objects (a single int, a pointer slot) have no meaningful
		// element extent; reporting their byte width would produce noise.
		if ssadb.MemObjectKind(obj.Kind) != ssadb.MemObjectHeap && obj.ElemSize <= 0 {
			continue
		}
		capacity := memObjectCapacity(prog, obj)
		if capacity < 0 {
			continue
		}
		offset := place.Start + extra
		width := op.ByteWidth
		if width <= 0 {
			width = place.End - place.Start
		}
		if width <= 0 {
			width = 1
		}
		out = append(out, oobAccess{
			objectID: place.ObjectID,
			offset:   offset,
			width:    width,
			capacity: capacity,
		})
	}
	return out
}

// memObjectCapacity resolves the byte capacity of one allocation object.
func memObjectCapacity(prog *ssa.Program, obj *ssadb.IrMemObject) int64 {
	if obj == nil {
		return -1
	}
	if obj.ConstSize >= 0 {
		return obj.ConstSize
	}
	if obj.SizeValueID > 0 {
		var (
			n  int64
			ok bool
		)
		if st := getState(prog); st != nil {
			n, ok = st.resolveSizeValue(prog, obj.SizeValueID)
		} else if value := resolveInstructionValue(prog, obj.SizeValueID); value != nil {
			n, ok = ssa.EvalConstIntValue(value)
		}
		if ok && n >= 0 {
			stride := obj.ElemSize
			if stride <= 0 {
				stride = 1
			}
			return n * stride
		}
	}
	return -1
}

// FindOOBRelated filters OOB findings to objects reachable from the seeds.
func FindOOBRelated(prog *ssa.Program, seeds []ssa.Value) []*Finding {
	if len(seeds) == 0 {
		return nil
	}
	objects := make(map[int64]struct{})
	for _, seed := range seeds {
		if seed == nil || seed.GetId() <= 0 {
			continue
		}
		for _, place := range prog.ResolvePlaces(seed.GetId()) {
			objects[place.ObjectID] = struct{}{}
		}
		if pid := paramObjectID(seed); pid > 0 {
			objects[pid] = struct{}{}
		}
	}
	if len(objects) == 0 {
		return nil
	}
	var out []*Finding
	for _, finding := range FindOOB(prog) {
		if finding == nil {
			continue
		}
		if _, ok := objects[finding.FreedObj]; ok {
			out = append(out, finding)
			continue
		}
		if finding.Use != nil {
			for _, place := range prog.ResolvePlaces(finding.Use.GetId()) {
				if _, ok := objects[place.ObjectID]; ok {
					out = append(out, finding)
					break
				}
			}
		}
	}
	return out
}

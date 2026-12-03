package lifetime

import (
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
	addressKeys := make(map[oobAccessKey]struct{})
	addressSites := make(map[int64]struct{})
	for i, op := range ops {
		if op == nil {
			continue
		}
		accesses[i] = oobAccesses(prog, op)
		switch ssadb.MemOpKind(op.OpKind) {
		case ssadb.MemOpIndexAddr, ssadb.MemOpPtrOffset:
			if op.SiteID > 0 {
				addressSites[op.SiteID] = struct{}{}
			}
			for _, access := range accesses[i] {
				if accessViolates(access) {
					addressKeys[oobAccessKey{access.objectID, access.offset, access.width}] = struct{}{}
				}
			}
		}
	}

	seen := make(map[int64]struct{})
	var findings []*Finding
	for i, op := range ops {
		if op == nil || op.SiteID <= 0 || op.TargetID <= 0 {
			continue
		}
		switch ssadb.MemOpKind(op.OpKind) {
		case ssadb.MemOpLoad, ssadb.MemOpStore, ssadb.MemOpDeref:
			if _, ok := addressSites[op.TargetID]; !ok {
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
			if _, ok := addressKeys[oobAccessKey{access.objectID, access.offset, access.width}]; ok {
				switch ssadb.MemOpKind(op.OpKind) {
				case ssadb.MemOpLoad, ssadb.MemOpStore, ssadb.MemOpDeref:
					continue
				}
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

type oobAccessKey struct {
	objectID int64
	offset   int64
	width    int64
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
			index, ok := ssa.EvalConstIntValue(resolveInstructionValue(prog, op.AuxValueID))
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
		if n, ok := ssa.EvalConstIntValue(resolveInstructionValue(prog, obj.SizeValueID)); ok && n >= 0 {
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

package ssa

import (
	"slices"

	"github.com/yaklang/yaklang/common/utils"
)

// A lexical variable may still hold a concrete definition after its row has
// been queued or evicted. Drain newer mutations once all earlier writes are
// settled, preserving the same object on subsequent compiler lookups.
func (s *instructionStore) flushChangedAfterSnapshot() error {
	ids := s.changedAfterSnapshot.ids()
	ids = slices.DeleteFunc(ids, s.isRemoved)
	slices.Sort(ids)
	for len(ids) > 0 {
		n := min(min(max(1, s.flushRowLimit), maxInstructionFlushRows), len(ids))
		bytes := 0
		batch := make([]*instructionPersistRecord, 0, n)
		for i, id := range ids[:n] {
			raw, ok := s.changedAfterSnapshot.Load(id)
			if !ok || s.isRemoved(id) {
				continue
			}
			row, err := s.marshalInstructionRecord(raw, utils.EvictionReasonDeleted)
			if err != nil {
				releaseInstructionRecords(batch)
				return err
			}
			if row != nil {
				row.UpdateExisting = true
				batch = append(batch, row)
				bytes += instructionRecordBytes(row)
				if bytes >= largeProjectInstructionByteBudget {
					n = i + 1
					break
				}
			}
		}
		if len(batch) != 0 {
			if err := s.saveInstructionPersistRecordsWithOptions(batch, false); err != nil {
				return err
			}
		}
		ids = ids[n:]
	}
	s.clearChangedAfterSnapshot()
	return nil
}
func (s *instructionStore) clearChangedAfterSnapshot() {
	s.changedAfterSnapshot.clear()
}

// A builder can retain the old register while a different unit holds a
// reloaded copy. Update names, use lists and projections on a single owner.
// Reads of clean rows do not pin them, and hydration is not a mutation.
func (n *anInstruction) snapshotOwner(write bool) Instruction {
	if n == nil || !n.observed.Load() || n.prog == nil || n.prog.Cache == nil || n.removed.Load() {
		return nil
	}
	s := n.prog.Cache.instructions
	if s == nil || (s.writer == nil && s.residentCache == nil) {
		return nil
	}
	var raw Instruction
	if write {
		self, ok := n.persistState.(Instruction)
		if !ok || s.isRemoved(n.id) {
			return nil
		}
		raw = s.changedAfterSnapshot.remember(n.id, self)
	} else {
		raw, _ = s.changedAfterSnapshot.Load(n.id)
	}
	return raw
}

func (n *anValue) relationOwner(write bool) *anValue {
	if n == nil {
		return nil
	}
	if value, ok := n.snapshotOwner(write).(Value); ok {
		return value.getAnValue()
	}
	return n
}

func (s *instructionStore) lateOwner(id int64, inst Instruction) Instruction {
	if v, found := s.changedAfterSnapshot.Load(id); found {
		return v
	}
	if owner := inst.getAnInstruction(); owner != nil && owner.observed.Load() && !s.isRemoved(id) {
		return s.changedAfterSnapshot.remember(id, inst)
	}
	return inst
}

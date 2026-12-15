package ssa

import (
	"errors"
	"sync"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// GetVariableFromDB restores a binding. Its persisted use ranges are resolved
// on first use, not while rebuilding dataflow. Call RestoreVariableFinish
// after Assign so new compile-time ranges will be persisted normally.
func GetVariableFromDB(id int64, name string, programName string) *Variable {
	return newDatabaseVariable(nil, id, name, programName)
}

func newDatabaseVariable(cache *ProgramCache, id int64, name, programName string) *Variable {
	d := &variableDatabaseOffsets{id: id, program: programName, db: cache.DB()}
	if d.db == nil {
		d.db = ssadb.GetDB()
	}
	if cache != nil {
		d.sources = cache.sources
	}
	v := NewVariable(0, name, false, nil).(*Variable)
	v.skipPersistOffsets = true
	v.dbOffsets = d
	return v
}

type variableDatabaseOffsets struct {
	db         *gorm.DB
	sources    *sourceStore
	mu         sync.Mutex
	hydrated   bool
	id         int64
	assignment *ownerPairRecord
	program    string
}

func (d *variableDatabaseOffsets) walkDatabaseOffsets(name string, add func(*memedit.Range)) bool {
	offsets, err := ssadb.GetOffsetByVariableInDB(d.db, name, d.id, d.program)
	if err != nil {
		return false
	}
	complete := true
	for _, o := range offsets {
		if o == nil {
			continue
		}
		editor, start, end, err := o.ResolvePositions(d.db, d.sources.residentEditor(o.FileHash))
		if err != nil {
			if !errors.Is(err, ssadb.ErrSourceRangeAbsent) {
				complete = false
			}
			continue
		}
		add(editor.GetRangeByPosition(start, end))
	}
	return complete
}

// RestoreVariableFinish clears the skipPersistOffsets flag on a variable
// restored by GetVariableFromDB. Safe to call multiple times and on nil variables.
func RestoreVariableFinish(v *Variable) {
	if v != nil {
		v.skipPersistOffsets = false
	}
}

// MemberAssignment resolves a member write, including one loaded from a
// previous unit. A read or alias alone does not establish an assignment.
// Resolve database IDs only when needed, outside instruction hydration.
func (v *Variable) MemberAssignment() (Value, Value, bool) {
	if v == nil {
		return nil, nil, false
	}
	if v.IsMemberCall() {
		object, key := v.GetMemberCall()
		return object, key, object != nil && key != nil
	}
	d := v.dbOffsets
	if d == nil || d.assignment == nil {
		return nil, nil, false
	}
	value := v.GetValue()
	if value == nil || value.GetId() != d.id {
		return nil, nil, false
	}
	object, ok := value.GetValueById(d.assignment.object)
	if !ok || object == nil {
		return nil, nil, false
	}
	key, ok := value.GetValueById(d.assignment.key)
	if !ok || key == nil {
		return nil, nil, false
	}
	return object, key, true
}

func (v *Variable) assignmentPair() ownerPairRecord {
	if m := v.member.Load(); m != nil {
		if m.stored != nil {
			return m.stored.ids
		}
		return ownerPairRecord{object: storedOperandID(m.object), key: storedOperandID(m.key)}
	}
	if d := v.dbOffsets; d != nil && d.assignment != nil {
		return *d.assignment
	}
	return ownerPairRecord{}
}

// Follow folded placeholders without hydrating an untouched lazy row
// inside the cache writer.
func storedOperandID(value Value) int64 {
	for value != nil {
		if row, ok := value.(*LazyInstruction); ok && !row.materialized.Load() {
			return row.GetId()
		}
		raw := value.getAnValue()
		if raw == nil || !raw.removed.Load() {
			return value.GetId()
		}
		value = raw.snapshotLinks().folded
	}
	return 0
}

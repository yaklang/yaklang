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
	db       *gorm.DB
	sources  *sourceStore
	mu       sync.Mutex
	hydrated bool
	id       int64
	program  string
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

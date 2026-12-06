package ssa

import (
	"errors"
	"github.com/yaklang/gorm"

	"sync"

	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// GetVariableFromDB restores a Variable's use-range offsets from the
// ir_offsets table. The returned variable has skipPersistOffsets=true to
// prevent AddRange/persistOffset from re-persisting offsets that already
// exist in the DB.
//
// Callers MUST call RestoreVariableFinish(v) — ideally via defer — to clear
// the flag so subsequent compile-time AddRange/Assign calls persist offsets
// normally. For callers that also call Assign, the recommended pattern is:
//
//	v := GetVariableFromDB(id, name, progName)
//	defer RestoreVariableFinish(v)
//	v.Assign(value)
//
// This ensures skipPersistOffsets is true during the Assign call (so
// persistAllOffsets is suppressed) and cleared afterward regardless of
// whether Assign succeeded or returned an error.
//
// For callers that do not call Assign, simply:
//
//	v := GetVariableFromDB(id, name, progName)
//	defer RestoreVariableFinish(v)
//	// use v ...
func GetVariableFromDB(id int64, name string, programName string) *Variable {
	return getVariableFromDBIn(ssadb.GetDB(), id, name, programName)
}
func getVariableFromDBIn(db *gorm.DB, id int64, name, programName string) *Variable {
	v := NewVariable(0, name, false, nil).(*Variable)
	v.skipPersistOffsets = true
	v.walkDatabaseOffsets(db, id, programName, func(r *memedit.Range) { v.AddRange(r, true) })
	return v
}

type variableDatabaseOffsets struct {
	db       *gorm.DB
	mu       sync.Mutex
	hydrated bool
	id       int64
	program  string
}

func (v *Variable) walkDatabaseOffsets(db *gorm.DB, id int64, programName string, add func(*memedit.Range)) bool {
	if db == nil {
		db = ssadb.GetDB()
	}
	name := v.GetName()
	offset, err := ssadb.GetOffsetByVariableInDB(db, name, id, programName)
	if err != nil {
		return false
	}
	complete := true
	for _, o := range offset {
		editor, start, end, err := o.GetStartAndEndPositionsInDB(db)
		if err != nil {
			if errors.Is(err, ssadb.ErrSourceRangeAbsent) {
				continue
			}
			complete = false
			continue
		}
		if editor == nil || start == nil || end == nil {
			complete = false
			continue
		}
		rng := editor.GetRangeByPosition(start, end)
		add(rng)
	}
	return complete
}

// RestoreVariableFinish clears the skipPersistOffsets flag on a variable
// restored by GetVariableFromDB. This MUST be called after the restore
// sequence to ensure subsequent AddRange/Assign calls persist offsets
// normally. Safe to call multiple times and on nil variables.
func RestoreVariableFinish(v *Variable) {
	if v == nil {
		return
	}
	v.skipPersistOffsets = false
}

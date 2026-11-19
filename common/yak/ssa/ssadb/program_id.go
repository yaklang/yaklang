package ssadb

import (
	"hash/fnv"
	"strings"
	"sync"

	"github.com/yaklang/gorm"
)

// ProgramID is the stable surrogate key of one program.
//
// It is not the gorm primary key: a re-import creates a new row id, while
// ProgramID is assigned once and kept. IR rows reference it instead of the
// 33-character program name, and a rename updates one ir_programs row instead
// of every IR row and every index entry.
type programIDTable struct{}

const irProgramIDColumn = "program_id"

var programIDsByName sync.Map // name -> int64
var programNamesByID sync.Map // int64 -> name
var programIDsLoaded sync.Map // *gorm.DB -> struct{}

// ProgramIDHash derives the default id of a program name. It is the fallback
// when a program row predates the column; collisions are resolved by
// nextFreeProgramID.
func ProgramIDHash(name string) int64 {
	h := fnv.New64a()
	h.Write([]byte(name))
	id := int64(h.Sum64())
	if id <= 0 {
		id = -id
	}
	if id == 0 {
		id = 1
	}
	return id
}

// ResolveProgramID returns the stable id for a program name from the process
// cache. It never queries: callers include gorm BeforeSave hooks that run
// inside a transaction, and a nested query deadlocks on a single-connection
// pool. The cache is filled by LoadProgramIDs and by every program write; a
// miss falls back to the name hash, which is the id CreateProgram assigns
// unless a collision forced the next free value.
func ResolveProgramID(db *gorm.DB, name string) int64 {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0
	}
	if cached, ok := programIDsByName.Load(name); ok {
		return cached.(int64)
	}
	id := ProgramIDHash(name)
	cacheProgramID(name, id)
	return id
}

// LoadProgramIDs fills the name/id cache from ir_programs. One read on a small
// table replaces a lookup per IR row and keeps rename away from the IR tables.
func LoadProgramIDs(db *gorm.DB) {
	if db == nil {
		db = GetDB()
	}
	if db == nil || !db.HasTable(TableIrPrograms) {
		return
	}
	if _, done := programIDsLoaded.LoadOrStore(db, struct{}{}); done {
		return
	}
	var rows []struct {
		ProgramName string
		ProgramID   int64
	}
	if err := db.Model(&IrProgram{}).Select("program_name, " + irProgramIDColumn).Scan(&rows).Error; err != nil {
		return
	}
	for _, row := range rows {
		cacheProgramID(row.ProgramName, row.ProgramID)
	}
}

func cacheProgramID(name string, id int64) {
	if name == "" || id == 0 {
		return
	}
	programIDsByName.Store(name, id)
	programNamesByID.Store(id, name)
}

// ProgramNameByID resolves the reverse direction for tests and reports.
func ProgramNameByID(id int64) string {
	if v, ok := programNamesByID.Load(id); ok {
		return v.(string)
	}
	return ""
}

// EnsureProgramID assigns the stable id to a program row when it has none.
// The id is the name hash unless another program already owns it; then the
// next free value is used, so a rename keeps the id.
func EnsureProgramID(db *gorm.DB, prog *IrProgram) error {
	if prog == nil || prog.ProgramName == "" {
		return nil
	}
	if prog.ProgramID != 0 {
		cacheProgramID(prog.ProgramName, prog.ProgramID)
		return nil
	}
	if existing := ResolveProgramID(db, prog.ProgramName); existing != 0 {
		prog.ProgramID = existing
		return nil
	}
	id := ProgramIDHash(prog.ProgramName)
	for {
		var count int64
		if err := db.Model(&IrProgram{}).Where(irProgramIDColumn+" = ?", id).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			break
		}
		id++
	}
	prog.ProgramID = id
	cacheProgramID(prog.ProgramName, id)
	return nil
}

// RenameProgram changes the name of one program without touching its IR rows:
// they reference ProgramID, so only this row moves.
func RenameProgram(db *gorm.DB, oldName, newName string) error {
	oldName = strings.TrimSpace(oldName)
	newName = strings.TrimSpace(newName)
	if oldName == "" || newName == "" {
		return nil
	}
	if db == nil {
		db = GetDB()
	}
	if err := db.Model(&IrProgram{}).Where("program_name = ?", oldName).
		Update("program_name", newName).Error; err != nil {
		return err
	}
	id := ResolveProgramID(db, oldName)
	programIDsByName.Delete(oldName)
	if id != 0 {
		cacheProgramID(newName, id)
	}
	return nil
}

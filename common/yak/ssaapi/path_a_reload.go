package ssaapi

import (
	"fmt"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
)

// pathAEnabled returns true when YAK_SSA_PATH_A_RELOAD is set to a
// positive value. When enabled, after compile + SaveToDatabase, the
// DBWrite Program's cache is closed and a DBRead Program is loaded
// from the database for scanning. This reduces scan-phase RSS by
// releasing compile-time SSA objects (~14GB on Hadoop) and using
// lazy-loaded instructions instead.
//
// Default: disabled (empty or non-positive → false).
// This is a function (not a global var) to avoid test pollution.
func PathAEnabled() bool {
	raw := os.Getenv("YAK_SSA_PATH_A_RELOAD")
	if raw == "" {
		return false
	}
	v, err := strconv.Atoi(raw)
	return err == nil && v > 0
}

// ReloadProgramFromDatabase retains the live compile program on reload failure.
func ReloadProgramFromDatabase(prog *Program) *Program {
	loaded, err := ReloadProgramFromDatabaseChecked(prog)
	if err != nil {
		log.Errorf("[path-a] %v", err)
		return prog
	}
	return loaded
}

// ReloadProgramFromDatabaseChecked opens the persisted program before releasing
// the caller's compile state. Bypass the cache, which can still hold prog.
func ReloadProgramFromDatabaseChecked(prog *Program) (*Program, error) {
	if prog == nil || prog.Program == nil || prog.GetProgramName() == "" {
		return prog, fmt.Errorf("reload requires a named SSA program")
	}
	loaded, err := fromDatabase(prog.GetProgramName())
	if err != nil {
		return prog, fmt.Errorf("reload program %q: %w", prog.GetProgramName(), err)
	}
	db := ssadb.GetDBInProgram(prog.GetProgramName())
	if db.Error != nil {
		return prog, db.Error
	}
	rows, err := db.Model(&ssadb.IrCode{}).Select("code_id").Limit(1).Rows()
	if err != nil {
		return prog, fmt.Errorf("open IR for program %q: %w", prog.GetProgramName(), err)
	}
	if err = rows.Close(); err != nil {
		return prog, err
	}
	SetProgramCache(loaded)
	if prog.Program.Cache != nil && !prog.Program.Cache.IsCleaned() {
		prog.Program.Cache.CleanBaseline()
		runtime.GC()
		debug.FreeOSMemory()
	}
	return loaded, nil
}

package ssa

import (
	"fmt"
	"sync"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func GetLibrary(program, version string) (*Program, error) {
	if p, err := ssadb.GetLibrary(program, version); err == nil {
		return NewProgramFromDB(p), nil
	} else {
		return nil, utils.Errorf("program %s have err: %v", program, err)
	}
}
func GetProgram(program string, kind ssadb.ProgramKind) (*Program, error) {
	row, err := ssadb.GetProgram(program, kind)
	if err != nil {
		return nil, utils.Errorf("program %s have err: %v", program, err)
	}
	for {
		prog := NewProgramFromDB(row)
		db := prog.Cache.DB()
		if db == nil || db.Error == nil {
			return prog, nil
		}
		_ = prog.Close()
		// The catalog read may have raced retirement. Retry only when the
		// catalog now points at another generation.
		next, err := ssadb.GetProgram(program, kind)
		if err != nil || next.IrDBPath == row.IrDBPath {
			return nil, db.Error
		}
		row = next
	}
}

func NewProgramFromDB(p *ssadb.IrProgram) *Program {
	cfg, _ := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName(p.ProgramName))
	prog := newProgram(cfg, ProgramCacheDBRead, p.ProgramKind, nil, "", 0, p)
	prog.irProgram = p
	prog.Language = ssaconfig.Language(p.Language)
	prog.FileList = p.FileList
	prog.LineCount = p.LineCount
	prog.ExtraFile = p.ExtraFile
	// 恢复增量编译信息（如果存在）
	if p.BaseProgramName != "" {
		prog.BaseProgramName = p.BaseProgramName
	}
	if len(p.FileHashMap) > 0 {
		// 将 StringMap 转换为 map[string]int
		prog.FileHashMap = make(map[string]int)
		for filePath, hashStr := range p.FileHashMap {
			var hash int
			if _, err := fmt.Sscanf(hashStr, "%d", &hash); err == nil {
				prog.FileHashMap[filePath] = hash
			}
		}
	}
	if err := prog.RestoreMemoryFacts([]byte(p.MemoryFacts), []byte(p.AliasFacts)); err != nil {
		log.Errorf("program memory facts restore failed: name=%s err=%v", p.ProgramName, err)
	}
	// TODO: handler up and down stream
	return prog
}

func (prog *Program) UpdateToDatabase() func() {
	wg := &sync.WaitGroup{}
	prog.UpdateToDatabaseWithWG(wg)
	return wg.Wait
}

func (prog *Program) UpdateToDatabaseWithWG(wg *sync.WaitGroup) {
	wg.Add(1)
	defer wg.Done()

	// Keep program metadata persistence synchronous. Concurrently updating
	// ir_programs while ir_codes batches are writing can leave SQLite waiting on
	// the same write lock, which stalls finalization and leaves the database in a
	// partially persisted state.
	ir := prog.irProgram
	var build *ssadb.ProgramShard
	if prog.compileConfig != nil && prog.ProgramKind == Application {
		build = ssadb.ProgramShardFromContext(prog.compileConfig.GetContext(), prog.Name)
	}
	if build != nil && ir == nil {
		ir = &ssadb.IrProgram{}
		prog.irProgram = ir
	}
	if ir == nil {
		existingIr, err := ssadb.GetProgram(prog.Name, prog.ProgramKind)
		if err == nil && existingIr != nil {
			ir = existingIr
			prog.irProgram = ir
		} else {
			ir, err = ssadb.CreateProgramWithError(prog.Name, prog.Version, prog.ProgramKind)
			if err != nil {
				log.Errorf("program metadata create failed: name=%s kind=%s err=%v", prog.Name, prog.ProgramKind, err)
				return
			}
			prog.irProgram = ir
		}
	}
	ir.Language = prog.Language
	ir.ProgramKind = prog.ProgramKind
	ir.ProgramName = prog.Name
	ir.Version = prog.Version
	ir.ProjectID = prog.ProjectID
	ir.FileList = prog.FileList
	ir.LineCount = prog.LineCount
	ir.ExtraFile = prog.ExtraFile
	// 同步增量编译信息（如果存在）
	if prog.BaseProgramName != "" {
		ir.BaseProgramName = prog.BaseProgramName
	}
	if len(prog.FileHashMap) > 0 {
		// 将 fileHashMap 转换为 StringMap 格式（int -> string）
		fileHashMapStr := make(ssadb.StringMap)
		for filePath, hash := range prog.FileHashMap {
			fileHashMapStr[filePath] = fmt.Sprintf("%d", hash)
		}
		ir.FileHashMap = fileHashMapStr
	}
	// 如果启用了增量编译（有 BaseProgramName 或 FileHashMap 不为 nil），设置 IsOverlay = true
	// FileHashMap 不为 nil 表示启用了增量编译（即使为空 map，也表示这是增量编译流程的一部分）
	if prog.BaseProgramName != "" || prog.FileHashMap != nil {
		ir.IsOverlay = true
	}
	if build != nil && ir.ID == 0 {
		return
	}
	// Facts are application-scoped. Subprograms share the application store,
	// so only the application (or a standalone library) writes the snapshot.
	if prog.Application == nil || prog.Application == prog {
		if memoryJSON, aliasJSON, err := prog.ExportMemoryFacts(); err == nil {
			ir.MemoryFacts = string(memoryJSON)
			ir.AliasFacts = string(aliasJSON)
		} else {
			log.Errorf("program memory facts export failed: name=%s err=%v", prog.Name, err)
		}
	}
	if err := ssadb.UpdateProgramWithError(ir); err != nil {
		log.Errorf("program metadata update failed: id=%d name=%s kind=%s err=%v", ir.ID, ir.ProgramName, ir.ProgramKind, err)
	}
}

func (p *Program) GetIrProgram() *ssadb.IrProgram {
	if p == nil || p.irProgram == nil {
		return nil
	}
	return p.irProgram
}

package ssadb

import (
	"context"
	"errors"
	"strings"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type ProgramKind string

const (
	Application ProgramKind = "application"
	Library                 = "library"
)

// CompileState describes whether a program row belongs to a build that
// finished. A compile creates the row as compiling before any IR is written
// and flips it to finished only after the IR and its metadata are durable, so
// a reader that finds compiling holds a partial program: the rows written so
// far are usable, but the declaration set may be incomplete.
type CompileState string

const (
	CompileStateCompiling CompileState = "compiling"
	CompileStateFinished  CompileState = "finished"
)

type IrProgram struct {
	gorm.Model

	IrDBPath    string `json:"ir_db_path,omitempty" gorm:"column:ir_db_path;type:text"`
	ProgramName string `json:"program_name" gorm:"unique_index"`
	// ProjectName string `json:"project_name" gorm:"index"`
	ProjectID uint64 `json:"project_id" gorm:"index,not null,default:0"`

	Description string `json:"description" gorm:"type:text"`

	Version       string `json:"package_version" gorm:"index"`
	EngineVersion string `json:"engine_version" gorm:"type:varchar(255)"`

	// Language: yak, java, php, js, etc
	// if the program contains many language,
	// use comma to separate them.
	// e.g. "yak,java,php"
	Language ssaconfig.Language `json:"language" gorm:"index"`

	// FrontendKind records which broad frontend produced this program: source
	// (a language frontend) or binary (native lift or Java archive decompile).
	FrontendKind ssaconfig.FrontendKind `json:"frontend_kind" gorm:"type:varchar(32)"`

	// application / library
	ProgramKind ProgramKind `json:"program_kind" gorm:"index"`

	// up-stream program is the program that this program depends on
	UpStream StringSlice `json:"up_stream_programs" gorm:"type:text"`
	// down-stream program is the program that depends on this program
	DownStream StringSlice `json:"down_stream_programs" gorm:"type:text"`

	// CompileState is "compiling" while a build is running and "finished"
	// after the IR and metadata are durable. Rows written before the column
	// existed are empty; EffectiveCompileState reads those as finished.
	CompileState string `json:"compile_state" gorm:"column:compile_state;type:varchar(32);not null;default:'';index"`

	// Bounded compiler diagnostics. Empty on catalog rows written before
	// compilers recorded them. CompileState describes storage durability only.
	CompileDiagnostics string `json:"-" gorm:"type:text"`

	// this  program  contain this file
	FileList  StringMap `json:"file_list" gorm:"type:text"`
	LineCount int       `json:"line_count" gorm:"default:0"`

	// program extra file: *.properties, *.xml, *.json, etc
	ExtraFile StringMap `json:"extra_file" gorm:"type:text"`

	// compile argument
	ConfigInput  string `json:"config_input" gorm:"type:text"`
	PeepholeSize int    `json:"peephole_size"`

	// incremental compilation information
	// BaseProgramName: if this is a diff program (incremental compilation), this is the name of the base (full) program
	// If BaseProgramName is empty but IsOverlay is true, this is the first program in an incremental compilation series
	BaseProgramName string `json:"base_program_name" gorm:"index"`
	// FileHashMap: file path -> hash status (relative to base program)
	// -1: deleted (exists in base but not in this program)
	// 0: modified (exists in both base and this program, but content differs)
	// 1: new (only exists in this program, or for Layer1, all files are new)
	FileHashMap StringMap `json:"file_hash_map" gorm:"type:text"`

	// MemFactsVersion is the memory-fact schema version written by the SSA
	// compiler. It stays 0 for programs compiled before the relational fact
	// tables existed; those programs must be recompiled before lifetime
	// analyses can run.
	MemFactsVersion int `json:"mem_facts_version" gorm:"not null,default:0"`

	// overlay information
	// IsOverlay: if this is an overlay program (contains multiple layers)
	IsOverlay bool `json:"is_overlay" gorm:"index"`
	// OverlayLayers: program names of all layers in order (from bottom to top)
	// e.g., ["base-program", "diff-program-1", "diff-program-2"]
	OverlayLayers StringSlice `json:"overlay_layers" gorm:"type:text"`
}

func (*IrProgram) TableName() string {
	return TableIrPrograms
}

// EffectiveCompileState normalizes legacy rows. A database written before the
// compile_state column existed only contains programs whose compile finished,
// so an empty value reads as finished.
func (i *IrProgram) EffectiveCompileState() CompileState {
	if i == nil {
		return ""
	}
	switch state := CompileState(i.CompileState); state {
	case CompileStateCompiling, CompileStateFinished:
		return state
	default:
		return CompileStateFinished
	}
}

// IsCompileComplete reports whether every declaration and IR row of the
// program was written. A partial program still answers queries but may miss
// functions that had not finished when the compile stopped.
func (i *IrProgram) IsCompileComplete() bool {
	return i.EffectiveCompileState() == CompileStateFinished
}

// EnsureProgramCompiling creates the program row as compiling when no row with
// this name exists. An existing row keeps its state: the previous generation of
// a recompile stays readable as finished until ResetProgramForCompile commits
// the boundary that replaces it.
func EnsureProgramCompiling(name string, kind ProgramKind) error {
	if strings.TrimSpace(name) == "" {
		return utils.Errorf("program name is empty")
	}
	db := GetDB()
	if db == nil {
		return utils.Errorf("SSA IR database is not configured")
	}
	row := &IrProgram{
		ProgramName:  name,
		ProgramKind:  kind,
		CompileState: string(CompileStateCompiling),
	}
	return db.OnConflictDoNothing("program_name").Create(row).Error
}

// ResetProgramForCompile removes what the previous generation of name wrote
// and marks the row compiling in one transaction. A full rebuild under an
// existing name must cross this boundary atomically: a reader either sees the
// old IR with its finished state, or no IR with the row already compiling.
// Splitting the two writes leaves a window where the IR is gone but the row
// still claims a complete program, and a crash in that window is permanent.
//
// A shard generation is detached in the same transaction and its file is
// retired after the commit.
func ResetProgramForCompile(ctx context.Context, db *gorm.DB, name string, kind ProgramKind) error {
	if err := validateProgramDeletion(db, name); err != nil {
		return err
	}
	ref, err := programShardReference(db, name)
	if err != nil {
		return err
	}
	if ref != "" {
		return resetShardedProgramForCompile(db, name, ref)
	}
	if !schema.IsSQLite(db) {
		return db.Transaction(func(tx *gorm.DB) error {
			return resetCatalogProgram(tx, name, kind)
		})
	}
	return WithSQLiteBulkDelete(ctx, db, func(tx *gorm.DB) error {
		return resetCatalogProgram(tx, name, kind)
	})
}

func resetCatalogProgram(tx *gorm.DB, name string, kind ProgramKind) error {
	return errors.Join(
		deleteProgramCodeOnly(tx, name),
		deleteProgramAuditResult(tx, name),
		markProgramCompiling(tx, name, kind),
	)
}

// markProgramCompiling creates the row when the name is new and otherwise
// flips its state. Both run in the caller's transaction.
func markProgramCompiling(tx *gorm.DB, name string, kind ProgramKind) error {
	result := tx.Model(&IrProgram{}).
		Where("program_name = ?", name).
		UpdateColumn("compile_state", string(CompileStateCompiling))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected > 0 {
		return nil
	}
	return tx.Create(&IrProgram{
		ProgramName:  name,
		ProgramKind:  kind,
		CompileState: string(CompileStateCompiling),
	}).Error
}

// UpdateProgramCompileState records the compile state of an existing program.
// A missing row is not an error: memory-mode compiles and tests own no row.
func UpdateProgramCompileState(name string, state CompileState) error {
	if strings.TrimSpace(name) == "" {
		return utils.Errorf("program name is empty")
	}
	db := GetDB()
	if db == nil {
		return utils.Errorf("SSA IR database is not configured")
	}
	return db.Model(&IrProgram{}).
		Where("program_name = ?", name).
		UpdateColumn("compile_state", string(state)).Error
}

// IsIncrementalKind reports whether this row belongs to an incremental
// compilation series (overlay chain head, diff layer, or base layer).
func (i *IrProgram) IsIncrementalKind() bool {
	return i.IsOverlay || i.BaseProgramName != "" || len(i.FileHashMap) > 0
}

// IsBaseProgramKind reports whether this row is the first (base) layer of an
// incremental series: incremental, but built on no earlier program.
func (i *IrProgram) IsBaseProgramKind() bool {
	return i.IsIncrementalKind() && i.BaseProgramName == ""
}

// HasSavedOverlayLayers reports whether this row carries a complete overlay
// recipe: the chain-head flag plus enough layer names (>= 2) to reassemble
// the merged view. The base layer of a series records only its own name —
// a one-layer chain needs no assembly.
func (i *IrProgram) HasSavedOverlayLayers() bool {
	return i.IsOverlay && len(i.OverlayLayers) >= 2
}

func CreateProgramWithError(name, version string, kind ProgramKind) (*IrProgram, error) {
	db := GetDB().Model(&IrProgram{})
	out := &IrProgram{
		ProgramName:  name,
		Version:      version,
		ProgramKind:  kind,
		CompileState: string(CompileStateCompiling),
	}
	if err := db.Save(out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func CreateProgram(name, version string, kind ProgramKind) *IrProgram {
	out, err := CreateProgramWithError(name, version, kind)
	if err != nil {
		log.Errorf("create program failed: name=%s kind=%s version=%s err=%v", name, kind, version, err)
		return nil
	}
	return out
}

// MarkProgramMemoryFactsVersion records that the program was compiled with the
// current relational memory-fact schema. It is written only after the fact
// store has been flushed successfully.
func MarkProgramMemoryFactsVersion(db *gorm.DB, programName string) error {
	if db == nil || programName == "" {
		return nil
	}
	if !db.HasTable(&IrProgram{}) {
		// Program shards contain only IR tables. The catalog row is written
		// by ProgramShard.Publish from the in-memory IrProgram snapshot.
		return nil
	}
	return db.Model(&IrProgram{}).
		Where("program_name = ?", programName).
		Update("mem_facts_version", MemFactsSchemaVersion).Error
}

func GetLibrary(name, version string) (*IrProgram, error) {
	var p IrProgram
	db := GetDB().Model(&IrProgram{})
	if name == "" {
		return nil, utils.Errorf("program name is empty")
	}
	db = db.Where("program_name = ?", name)
	db = db.Where("program_kind = ?", "library")
	db = db.Where("version = ?", version)
	if err := db.First(&p).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

func GetApplicationProgram(name string) (*IrProgram, error) {
	return GetProgram(name, Application)
}

// GetApplicationPrograms fetches the Application rows for names in a single
// query; missing names are simply absent from the result (callers treat
// absent layers as skippable, same as a per-name GetProgram error).
func GetApplicationPrograms(names []string) map[string]*IrProgram {
	ret := make(map[string]*IrProgram, len(names))
	clean := make([]string, 0, len(names))
	for _, name := range names {
		if name != "" {
			clean = append(clean, name)
		}
	}
	if len(clean) == 0 {
		return ret
	}
	var progs []*IrProgram
	err := GetDB().Model(&IrProgram{}).
		Where("program_name IN (?)", clean).
		Where("program_kind = ?", Application).
		Find(&progs).Error
	if err != nil {
		log.Errorf("get application programs failed: %v", err)
		return ret
	}
	for _, p := range progs {
		ret[p.ProgramName] = p
	}
	return ret
}

func GetProgram(name string, kind ProgramKind) (*IrProgram, error) {
	var p IrProgram
	db := GetDB().Model(&IrProgram{})
	if name == "" {
		return nil, utils.Errorf("program name is empty")
	}
	db = db.Where("program_name = ?", name)
	if kind != "" {
		db = db.Where("program_kind = ?", kind)
	}
	if err := db.First(&p).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

func UpdateProgramWithError(prog *IrProgram) error {
	if prog == nil {
		return utils.Errorf("update program failed: program is nil")
	}
	db := GetDB()
	return db.Model(&IrProgram{}).
		Omit("id").
		Where("id = ?", prog.ID).
		Where("program_name = ?", prog.ProgramName).
		Where("program_kind = ?", prog.ProgramKind).
		Update(prog).Error
}

func UpdateProgram(prog *IrProgram) {
	if err := UpdateProgramWithError(prog); err != nil {
		if prog == nil {
			log.Errorf("update program failed: %v", err)
			return
		}
		log.Errorf("update program failed: id=%d name=%s kind=%s err=%v", prog.ID, prog.ProgramName, prog.ProgramKind, err)
	}
}

func GetDBInProgram(program string) *gorm.DB {
	catalog := GetDB()
	db := programIRDB(catalog, program)
	if db == catalog {
		db = db.Set("ssa:catalog:legacy", true)
	}
	return db.Where("program_name = ?", program)
}

func AllProgramNames(db *gorm.DB) []string {
	var programs []string
	db.Model(&IrProgram{}).Select("DISTINCT(program_name)").Pluck("program_name", &programs)
	return programs
}

func AllPrograms(db *gorm.DB) []*IrProgram {
	var prorams []*IrProgram
	db.Model(&IrProgram{}).Order("created_at DESC").Find(&prorams)
	return prorams
}

// LoadProgramsByRegexp returns application programs whose name matches the
// pattern. The regexp operator differs between PostgreSQL ("~") and the other
// supported dialects ("REGEXP"), so the SQL stays in ssadb where the dialect
// helpers live.
func LoadProgramsByRegexp(db *gorm.DB, match string) ([]*IrProgram, error) {
	if db == nil {
		return nil, errors.New("SSA IR database is not configured")
	}
	column := QuoteIdent(db, "program_name")
	var programs []*IrProgram
	err := db.Model(&IrProgram{}).
		Where(RegexpPredicate(db, column)+" OR "+column+" = ?", match, match).
		Where("program_kind = ?", Application).
		Find(&programs).Error
	if err != nil {
		return nil, err
	}
	return programs, nil
}

func GetProgramByProjectID(projectID uint64) (*IrProgram, error) {
	var p IrProgram
	db := GetDB().Model(&IrProgram{})
	if err := db.Where("project_id = ?", projectID).First(&p).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

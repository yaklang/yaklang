package ssadb

import (
	"errors"
	"strings"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
)

// irOffsetBatchChunk bounds the number of rows and bindings per INSERT.
const irOffsetBatchChunk = 1000

// ErrSourceRangeAbsent means the instruction or offset has no source file.
var ErrSourceRangeAbsent = errors.New("source range is absent")

type IrOffset struct {
	Model

	ProgramName string `json:"program_name"`
	// offset
	FileHash    string `json:"file_hash" gorm:"index"`
	StartOffset int64  `json:"start_offset"`
	EndOffset   int64  `json:"end_offset"`
	//variable
	VariableName string `json:"variable_name"` // this id set when have variable
	// value
	ValueID int64 `json:"value_id"` // this id will set
}

func (*IrOffset) TableName() string {
	return TableIrOffsets
}

func CreateOffset(rng *memedit.Range, projectName string) *IrOffset {
	ret := &IrOffset{}
	ret.FileHash = rng.GetEditor().GetIrSourceHash()
	ret.ProgramName = projectName
	ret.StartOffset = int64(rng.GetStartOffset())
	ret.EndOffset = int64(rng.GetEndOffset())
	ret.VariableName = ""
	ret.ValueID = -1
	return ret
}
func SaveIrOffset(db *gorm.DB, idx *IrOffset) {
	// db.Save(idx)
	_ = db.Save(idx).Error
}

// SaveIrOffsetBatch issues chunked batched INSERTs for a batch of offsets.
// A UNIQUE INDEX (ux_ir_offsets_v2_program_value_file_range) prevents duplicate
// rows. The in-memory offsetSaved dedup set covers the current compile batch;
// clearing it per batch keeps that set bounded instead of letting it grow with
// every saved instruction. Because the set no longer spans the whole program, a
// cross-batch repeat can reach the UNIQUE index, so the SQLite path inserts with
// OR IGNORE and the row is skipped by the database. The resulting row count is
// the same as a full-lifetime dedup set produces, and the UNIQUE index still
// rejects anything the skip logic misses.
// Recompile deletes the program's rows first (ssadb.DeleteProgramIrCode).
func SaveIrOffsetBatch(db *gorm.DB, items []*IrOffset) error {
	if db == nil || len(items) == 0 {
		return nil
	}
	err := insertSQLiteAuxRows(db, items, irOffsetBatchChunk,
		"INSERT INTO "+TableIrOffsets+" (created_at,updated_at,deleted_at,program_name,file_hash,start_offset,end_offset,variable_name,value_id)",
		9, func(item *IrOffset) *Model { return &item.Model }, func(args []any, item *IrOffset) []any {
			item.ProgramName = sanitizePersistedString(item.ProgramName)
			item.FileHash = sanitizePersistedString(item.FileHash)
			item.VariableName = sanitizePersistedString(item.VariableName)
			return append(args, item.ProgramName, item.FileHash, item.StartOffset, item.EndOffset, item.VariableName, item.ValueID)
		}, true)
	if err != nil {
		return err
	}
	seen := make(map[string]struct{})
	for _, item := range items {
		if item == nil {
			continue
		}
		program := strings.TrimSpace(item.ProgramName)
		if program == "" {
			continue
		}
		if _, ok := seen[program]; ok {
			continue
		}
		seen[program] = struct{}{}
		invalidateOffsetCache(shardCacheKey(db, program))
	}
	return nil
}

func GetOffsetByVariable(name string, valueID int64, programName string) []*IrOffset {
	rows, _ := GetOffsetByVariableChecked(name, valueID, programName)
	return rows
}

func GetOffsetByVariableChecked(name string, valueID int64, programName string) ([]*IrOffset, error) {
	return GetOffsetByVariableInDB(GetDB(), name, valueID, programName)
}
func GetOffsetByVariableInDB(db *gorm.DB, name string, valueID int64, programName string) ([]*IrOffset, error) {
	db = programIRDB(db, programName)
	if rows, ok := cachedOffsetsByVariable(shardCacheKey(db, programName), name, valueID); ok {
		return rows, nil
	}
	offsets, err := nativeGetOffsetsByVariable(db, name, valueID, programName)
	if err == nil {
		return offsets, nil
	}
	if nativeContextErr(err) {
		// A timed-out read must not restart as an unbounded GORM query.
		return nil, err
	}
	// Native queries use a fixed column list. Retain the former reader for
	// legacy schemas/drivers that cannot satisfy it, as with native IR reads.
	var ir []*IrOffset
	query := db.Model(&IrOffset{}).Where("variable_name = ? and value_id = ?", name, valueID)
	if p := strings.TrimSpace(programName); p != "" {
		query = query.Where("program_name = ?", p)
	}
	if err := query.Find(&ir).Error; err != nil {
		return nil, err
	}
	return ir, nil
}

func GetValueBeforeEndOffset(DB *gorm.DB, rng *memedit.Range) (int64, error) {
	// get the last ir code before the end offset, and the source code hash must be the same
	hash := rng.GetEditor().GetIrSourceHash()
	if program := rng.GetEditor().GetProgramName(); program != "" {
		DB = programIRDB(DB, program)
	}
	db := DB.Model(&IrOffset{})
	db = db.Where("end_offset <= ? and  file_hash = ?", rng.GetEndOffset(), hash)
	var ir IrOffset
	if err := db.Order("end_offset desc").First(&ir).Error; err != nil {
		if !gorm.IsRecordNotFoundError(err) {
			return -1, err
		}
		shard, findErr := shardForSource(DB, hash, "")
		if findErr != nil {
			return -1, err
		}
		// A staged rename preserves persisted hashes. Resolve the immutable
		// file identity when the editor hashes its new public program name.
		var stored IrSource
		ed := rng.GetEditor()
		if err := shard.Where("folder_path=? AND file_name=?", ed.GetGlobalFolderPath(), ed.GetFilename()).First(&stored).Error; err == nil {
			hash = stored.SourceCodeHash
		}
		if err = shard.Where("end_offset<=? AND file_hash=?", rng.GetEndOffset(), hash).Order("end_offset desc").First(&ir).Error; err != nil {
			return -1, err
		}
	}
	return int64(ir.ValueID), nil
}

func (r *IrOffset) GetStartAndEndPositions() (*memedit.MemEditor, *memedit.Position, *memedit.Position, error) {
	return r.GetStartAndEndPositionsInDB(GetDB())
}
func (r *IrOffset) GetStartAndEndPositionsInDB(db *gorm.DB) (*memedit.MemEditor, *memedit.Position, *memedit.Position, error) {
	return r.ResolvePositions(db, nil)
}

// ResolvePositions uses the supplied editor for FileHash even if the batch
// has not written its source row yet. Both paths validate offsets identically.
func (r *IrOffset) ResolvePositions(db *gorm.DB, editor *memedit.MemEditor) (*memedit.MemEditor, *memedit.Position, *memedit.Position, error) {
	if r == nil || strings.TrimSpace(r.FileHash) == "" {
		return nil, nil, nil, ErrSourceRangeAbsent
	}
	if editor == nil {
		var err error
		editor, err = GetEditorByHashInDB(db.New(), r.FileHash)
		if err != nil {
			return nil, nil, nil, utils.Errorf("GetStartAndEndPositions failed: %v", err)
		}
	}
	start, startErr := editor.GetSourceBoundaryPosition(int(r.StartOffset))
	if startErr != nil {
		return nil, nil, nil, utils.Errorf("GetStartAndEndPositions start: %v", startErr)
	}
	end, endErr := editor.GetSourceBoundaryPosition(int(r.EndOffset))
	if endErr != nil {
		return nil, nil, nil, utils.Errorf("GetStartAndEndPositions end: %v", endErr)
	}
	if start == nil || end == nil {
		return nil, nil, nil, ErrSourceRangeAbsent
	}
	return editor, start, end, nil
}

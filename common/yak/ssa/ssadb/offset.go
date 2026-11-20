package ssadb

import (
	"encoding/binary"
	"errors"
	"hash/fnv"
	"strings"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
)

// irOffsetBatchChunk bounds rows per CreateInBatches call under SQLite's
// MAX_VARIABLE_NUMBER=250000 ceiling; 1000 rows is safe for the IrOffset model
// and reduces the number of INSERT statements per flush.
const irOffsetBatchChunk = 1000

// irOffsetKeyIndex is the unique identity of one offset row. It replaces the
// six-column expression index, which repeated program_name, file_hash and
// variable_name in every key entry.
const irOffsetKeyIndex = "ux_ir_offsets_program_offset_key"

// ErrSourceRangeAbsent means the instruction or offset has no source file.
var ErrSourceRangeAbsent = errors.New("source range is absent")

type IrOffset struct {
	Model

	// ProgramName is the caller-facing name. It is not stored: the row keeps
	// ProgramID, so a rename touches ir_programs only.
	ProgramName string `json:"program_name" gorm:"-"`
	ProgramID   int64  `json:"program_id" gorm:"not null;default:0"`
	// offset
	FileHash    string `json:"file_hash" gorm:"index"`
	StartOffset int64  `json:"start_offset"`
	EndOffset   int64  `json:"end_offset"`
	//variable
	VariableName string `json:"variable_name"` // this id set when have variable
	// value
	ValueID int64 `json:"value_id"` // this id will set
	// OffsetKey is the 16-byte identity of one offset row. The unique index
	// used to repeat program_name (33 chars), file_hash (32 chars) and
	// variable_name (16 chars on average) for every row: 1,016MB on the
	// yaklang project. The same equality fits in program_name + 16 bytes.
	OffsetKey []byte `json:"offset_key" gorm:"type:blob"`
}

// ensureOffsetKey fills OffsetKey when the caller did not (the batch saver and
// the single-row saver both call it).
func (o *IrOffset) ensureOffsetKey() {
	if o == nil || len(o.OffsetKey) == 16 {
		return
	}
	h := fnv.New128a()
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], uint64(o.ProgramID))
	h.Write(buf[:])
	binary.LittleEndian.PutUint64(buf[:], uint64(o.ValueID))
	h.Write(buf[:])
	h.Write([]byte(o.FileHash))
	binary.LittleEndian.PutUint64(buf[:], uint64(o.StartOffset))
	h.Write(buf[:])
	binary.LittleEndian.PutUint64(buf[:], uint64(o.EndOffset))
	h.Write(buf[:])
	h.Write([]byte(o.VariableName))
	o.OffsetKey = h.Sum(nil)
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
	if idx != nil && idx.ProgramID == 0 {
		idx.ProgramID = ResolveProgramID(db, idx.ProgramName)
	}
	idx.ensureOffsetKey()
	_ = db.Save(idx).Error
}

// SaveIrOffsetBatch issues chunked batched INSERTs for a batch of offsets.
// A UNIQUE INDEX (ux_ir_offsets_program_value_file_range) prevents duplicate
// rows. The in-memory offsetSaved dedup map should prevent duplicates from
// reaching this point; if one slips through, the DB UNIQUE constraint returns
// an error that propagates to Barrier/SaveToDatabase. We do NOT use
// INSERT OR IGNORE — silent swallowing of duplicates masks bugs.
// Recompile deletes the program's rows first (ssadb.DeleteProgramIrCode).
// prepareOffsetProgramIDs fills ProgramID from the caller-facing name. One
// lookup per distinct program per batch, cached for the process.
func prepareOffsetProgramIDs(db *gorm.DB, items []*IrOffset) {
	// One read per database, not per batch: LoadProgramIDs is idempotent and
	// every program write fills the cache first.
	LoadProgramIDs(db)
	for _, item := range items {
		if item == nil || item.ProgramID != 0 {
			continue
		}
		item.ProgramID = ResolveProgramID(db, item.ProgramName)
	}
}

func SaveIrOffsetBatch(db *gorm.DB, items []*IrOffset) error {
	if db == nil || len(items) == 0 {
		return nil
	}
	items = dedupeOffsetBatch(items)
	prepareOffsetProgramIDs(db, items)
	for _, item := range items {
		item.ensureOffsetKey()
	}
	// A duplicate that survives the batch-level filter is not an error: the
	// UNIQUE index (ux_ir_offsets_program_value_file_range) is the authority.
	// ON CONFLICT DO NOTHING keeps it out of the table without an in-memory set
	// that used to hold ~9M keys (~1.1GB on the yaklang project). Rows that are
	// actually dropped are counted so a logic bug stays visible.
	// No conflict target: the unique index keys on COALESCE(variable_name, ''),
	// which a plain column list cannot name. SQLite accepts the bare form.
	res := db.Set("gorm:insert_option", "ON CONFLICT DO NOTHING").CreateInBatches(items, irOffsetBatchChunk)
	if res.Error != nil {
		return res.Error
	}
	if dropped := int64(len(items)) - res.RowsAffected; dropped > 0 {
		log.Debugf("SaveIrOffsetBatch: %d/%d rows already present, skipped by the unique index", dropped, len(items))
	}
	seen := make(map[string]struct{}, len(items))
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
		invalidateOffsetCache(program)
	}
	return nil
}

// GetOffsetVariableNames lists the member names a value persisted. It is the
// rebuild source for a released member table: the names live in ir_offsets, so
// nothing has to stay resident to answer GetAllVariables later.
func GetOffsetVariableNames(valueID int64, programName string) []string {
	if valueID <= 0 {
		return nil
	}
	db := GetDB()
	if db == nil {
		return nil
	}
	pid := ResolveProgramID(db, programName)
	query := bindSQLPlaceholdersDB(db,
		`SELECT DISTINCT variable_name FROM `+TableIrOffsets+
			` WHERE program_id = ? AND value_id = ? AND deleted_at IS NULL AND variable_name <> ''`)
	rows, err := db.Raw(query, pid, valueID).Rows()
	if err != nil {
		return nil
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			continue
		}
		names = append(names, name)
	}
	return names
}

func GetOffsetByVariable(name string, valueID int64, programName string) []*IrOffset {
	if rows, ok := cachedOffsetsByVariable(programName, name, valueID); ok {
		return rows
	}
	db := GetDB()
	offsets, err := nativeGetOffsetsByVariable(db, name, valueID, programName)
	if err == nil {
		return offsets
	}
	if nativeContextErr(err) {
		// A timed-out read must not restart as an unbounded GORM query.
		return nil
	}
	// Native queries use a fixed column list. Retain the former reader for
	// legacy schemas/drivers that cannot satisfy it, as with native IR reads.
	var ir []*IrOffset
	query := db.Model(&IrOffset{}).Where("variable_name = ? and value_id = ?", name, valueID)
	if p := strings.TrimSpace(programName); p != "" {
		query = query.Where("program_id = ?", ResolveProgramID(db, p))
	}
	if err := query.Find(&ir).Error; err != nil {
		return nil
	}
	return ir
}

func GetValueBeforeEndOffset(DB *gorm.DB, rng *memedit.Range) (int64, error) {
	// get the last ir code before the end offset, and the source code hash must be the same
	hash := rng.GetEditor().GetIrSourceHash()
	db := DB.Model(&IrOffset{})
	db = db.Where("end_offset <= ? and  file_hash = ?", rng.GetEndOffset(), hash)
	var ir IrOffset
	if err := db.Order("end_offset desc").First(&ir).Error; err != nil {
		return -1, err
	}
	return int64(ir.ValueID), nil
}

func (r *IrOffset) GetStartAndEndPositions() (*memedit.MemEditor, *memedit.Position, *memedit.Position, error) {
	if r == nil || strings.TrimSpace(r.FileHash) == "" {
		return nil, nil, nil, ErrSourceRangeAbsent
	}

	editor, err := GetEditorByHash(r.FileHash)
	if err != nil {
		return nil, nil, nil, utils.Errorf("GetStartAndEndPositions failed: %v", err)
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

// dedupeOffsetBatch removes keys repeated inside one batch. The compile unit
// split resolves the same instruction through the same editor more than once,
// so a batch can contain the identical row twice. The map lives only for the
// batch: it is bounded by the saver's batch size instead of the program size.
func dedupeOffsetBatch(items []*IrOffset) []*IrOffset {
	if len(items) < 2 {
		return items
	}
	seen := make(map[offsetBatchKey]struct{}, len(items))
	out := items[:0]
	for _, item := range items {
		if item == nil {
			continue
		}
		item.ensureOffsetKey()
		key := offsetBatchKey{
			value:    item.ValueID,
			start:    item.StartOffset,
			end:      item.EndOffset,
			file:     item.FileHash,
			variable: item.VariableName,
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, item)
	}
	return out
}

type offsetBatchKey struct {
	value, start, end int64
	file, variable    string
}

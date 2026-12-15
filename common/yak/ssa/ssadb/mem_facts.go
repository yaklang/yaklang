package ssadb

import (
	"fmt"

	"github.com/yaklang/gorm"
)

const (
	irMemBatchChunk = 500

	// MemFactsSchemaVersion is bumped when the relational memory-fact tables
	// change in a way that requires recompilation. Programs without this
	// version (or with an older one) are reported as uncovered instead of
	// silently returning empty analysis results.
	MemFactsSchemaVersion = 1

	uxIrMemObjectsProgObj  = "ux_ir_mem_objects_prog_obj"
	idxIrMemObjectsKind    = "idx_ir_mem_objects_prog_kind"
	idxIrMemObjectsFunc    = "idx_ir_mem_objects_prog_func"
	uxIrMemOpsProgSiteOrd  = "ux_ir_mem_ops_prog_site_ord"
	idxIrMemOpsKind        = "idx_ir_mem_ops_prog_kind"
	idxIrMemOpsTarget      = "idx_ir_mem_ops_prog_target"
	idxIrMemOpsFunc        = "idx_ir_mem_ops_prog_func"
	uxIrAliasEdgesProgEdge = "ux_ir_alias_edges_prog_edge"
	idxIrAliasEdgesDst     = "idx_ir_alias_edges_prog_dst"
	idxIrAliasEdgesSrc     = "idx_ir_alias_edges_prog_src"
	idxIrAliasEdgesFunc    = "idx_ir_alias_edges_prog_func"
)

// MemObjectKind classifies where an abstract memory object lives.
type MemObjectKind uint8

const (
	MemObjectUnknown MemObjectKind = iota
	MemObjectHeap
	MemObjectStack
	MemObjectGlobal
	MemObjectParam
	MemObjectAggregate
)

// MemObjectFlags encodes boolean attributes of an IrMemObject row.
type MemObjectFlags uint32

const (
	MemObjFlagZeroInit MemObjectFlags = 1 << iota
	MemObjFlagExplicitUninit
	MemObjFlagPointerLike
	MemObjFlagEscapedArg
	MemObjFlagEscapedGlobal
)

// MemOpKind classifies an explicit memory lifecycle or access operation.
type MemOpKind uint8

const (
	MemOpUnknown MemOpKind = iota
	MemOpFree
	MemOpRealloc
	MemOpMove
	MemOpLoad
	MemOpStore
	MemOpDeref
	MemOpIndexAddr
	MemOpPtrOffset
	MemOpDerefBase
)

// MemOpFlags encodes boolean attributes of an IrMemOp row.
type MemOpFlags uint32

const (
	MemOpFlagOffsetKnown MemOpFlags = 1 << iota
	MemOpFlagIndexScaled
	MemOpFlagIsWrite
	// MemOpFlagFrameSpill marks an uninitialized stack-frame read.
	MemOpFlagFrameSpill
	// MemOpFlagRawAddress marks a store whose absolute address has no
	// ResolvePlaces entry. The operation is kept for aggregate recovery, but
	// source rendering must not turn it into a memory effect.
	MemOpFlagRawAddress
	// MemOpFlagVector marks a store produced by a SIMD move. The converter
	// splits the vector into machine words, and a C struct copy has no member
	// table: the recovery drops these fields only when a known layout (struct
	// stat) is normalized, so a plain copy still reports its bytes.
	MemOpFlagVector
)

// AliasEdgeKind classifies a supplementary memory/pointer edge not already
// captured by plain SSA scalar/member def-use chains.
type AliasEdgeKind uint8

const (
	AliasEdgeUnknown AliasEdgeKind = iota
	AliasEdgeAddrOf
	AliasEdgeFieldAddr
	AliasEdgePtrOffset
	AliasEdgeIndirectStore
	AliasEdgeReference
)

// AliasEdgeFlags encodes boolean attributes of an IrAliasEdge row.
type AliasEdgeFlags uint32

const (
	AliasEdgeFlagOffsetKnown AliasEdgeFlags = 1 << iota
)

// IrMemObject stores one allocation site, stack/global object, or aggregate per row.
type IrMemObject struct {
	ID          int64  `gorm:"primary_key" json:"id"`
	ProgramName string `json:"program_name" gorm:"not null"`
	ObjectID    int64  `json:"object_id" gorm:"not null"`
	FuncID      int64  `json:"func_id" gorm:"not null"`
	Kind        int64  `json:"kind" gorm:"not null"`
	ConstSize   int64  `json:"const_size" gorm:"not null"`
	ElemSize    int64  `json:"elem_size" gorm:"not null"`
	SizeValueID int64  `json:"size_value_id" gorm:"not null"`
	TypeID      int64  `json:"type_id" gorm:"not null"`
	Flags       int64  `json:"flags" gorm:"not null"`
}

func (*IrMemObject) TableName() string {
	return TableIrMemObjects
}

// MergeFacts combines facts recorded for the same canonical object. The
// destination owns the identity and layout. A folded placeholder can carry
// additional flags, a size operand or layout information the survivor lacks.
func (existing *IrMemObject) MergeFacts(row IrMemObject) {
	if existing.FuncID <= 0 && row.FuncID > 0 {
		existing.FuncID = row.FuncID
	}
	if existing.Kind == int64(MemObjectUnknown) && row.Kind != 0 {
		existing.Kind = row.Kind
	}
	if MemObjectKind(row.Kind) == MemObjectHeap {
		existing.Kind = row.Kind
	}
	if existing.ConstSize <= 0 && row.ConstSize > 0 {
		existing.ConstSize = row.ConstSize
	}
	if existing.ElemSize <= 0 && row.ElemSize > 0 {
		existing.ElemSize = row.ElemSize
	}
	if existing.SizeValueID <= 0 && row.SizeValueID > 0 {
		existing.SizeValueID = row.SizeValueID
	}
	if existing.TypeID <= 0 && row.TypeID > 0 {
		existing.TypeID = row.TypeID
	}
	existing.Flags |= row.Flags
}

// IrMemOp stores one explicit memory lifecycle or indexed/offset access event per row.
type IrMemOp struct {
	ID          int64  `gorm:"primary_key" json:"id"`
	ProgramName string `json:"program_name" gorm:"not null"`
	SiteID      int64  `json:"site_id" gorm:"not null"`
	FuncID      int64  `json:"func_id" gorm:"not null"`
	BlockID     int64  `json:"block_id" gorm:"not null"`
	InstOrder   int64  `json:"inst_order" gorm:"not null"`
	OpKind      int64  `json:"op_kind" gorm:"not null"`
	ArgOrdinal  int64  `json:"arg_ordinal" gorm:"not null"`
	TargetID    int64  `json:"target_id" gorm:"not null"`
	AuxValueID  int64  `json:"aux_value_id" gorm:"not null"`
	ConstOffset int64  `json:"const_offset" gorm:"not null"`
	ByteWidth   int64  `json:"byte_width" gorm:"not null"`
	TypeID      int64  `json:"type_id" gorm:"not null"`
	Flags       int64  `json:"flags" gorm:"not null"`
}

func (*IrMemOp) TableName() string {
	return TableIrMemOps
}

// IrAliasEdge stores one supplementary pointer/offset/indirect-store edge per row.
type IrAliasEdge struct {
	ID          int64  `gorm:"primary_key" json:"id"`
	ProgramName string `json:"program_name" gorm:"not null"`
	FuncID      int64  `json:"func_id" gorm:"not null"`
	DstID       int64  `json:"dst_id" gorm:"not null"`
	SrcID       int64  `json:"src_id" gorm:"not null"`
	EdgeKind    int64  `json:"edge_kind" gorm:"not null"`
	FieldKey    string `json:"field_key"`
	ConstOffset int64  `json:"const_offset" gorm:"not null"`
	ByteWidth   int64  `json:"byte_width" gorm:"not null"`
	Flags       int64  `json:"flags" gorm:"not null"`
}

func (*IrAliasEdge) TableName() string {
	return TableIrAliasEdges
}

// MergeFacts preserves annotations when both endpoints canonicalize to an
// existing alias key. The edge identity and any known location stay intact.
func (existing *IrAliasEdge) MergeFacts(row IrAliasEdge) {
	if existing.FuncID <= 0 {
		existing.FuncID = row.FuncID
	}
	if existing.FieldKey == "" {
		existing.FieldKey = row.FieldKey
	}
	if existing.ByteWidth <= 0 {
		existing.ByteWidth = row.ByteWidth
	}
	existing.Flags |= row.Flags
}

// ensureIrMemIndexes installs the unique and lookup indexes for the relational
// memory analysis tables.
func ensureIrMemIndexes(db *gorm.DB) {
	if db == nil || db.Dialect() == nil {
		return
	}
	type idxSpec struct {
		table string
		name  string
		query string
	}
	specs := []idxSpec{
		{
			TableIrMemObjects, uxIrMemObjectsProgObj,
			`CREATE UNIQUE INDEX IF NOT EXISTS "` + uxIrMemObjectsProgObj + `" ON "` + TableIrMemObjects + `" ("program_name", "object_id");`,
		},
		{
			TableIrMemObjects, idxIrMemObjectsKind,
			`CREATE INDEX IF NOT EXISTS "` + idxIrMemObjectsKind + `" ON "` + TableIrMemObjects + `" ("program_name", "kind");`,
		},
		{
			TableIrMemObjects, idxIrMemObjectsFunc,
			`CREATE INDEX IF NOT EXISTS "` + idxIrMemObjectsFunc + `" ON "` + TableIrMemObjects + `" ("program_name", "func_id");`,
		},
		{
			TableIrMemOps, uxIrMemOpsProgSiteOrd,
			`CREATE UNIQUE INDEX IF NOT EXISTS "` + uxIrMemOpsProgSiteOrd + `" ON "` + TableIrMemOps + `" ("program_name", "site_id", "op_kind", "arg_ordinal");`,
		},
		{
			TableIrMemOps, idxIrMemOpsKind,
			`CREATE INDEX IF NOT EXISTS "` + idxIrMemOpsKind + `" ON "` + TableIrMemOps + `" ("program_name", "op_kind");`,
		},
		{
			TableIrMemOps, idxIrMemOpsTarget,
			`CREATE INDEX IF NOT EXISTS "` + idxIrMemOpsTarget + `" ON "` + TableIrMemOps + `" ("program_name", "target_id");`,
		},
		{
			TableIrMemOps, idxIrMemOpsFunc,
			`CREATE INDEX IF NOT EXISTS "` + idxIrMemOpsFunc + `" ON "` + TableIrMemOps + `" ("program_name", "func_id");`,
		},
		{
			TableIrAliasEdges, uxIrAliasEdgesProgEdge,
			`CREATE UNIQUE INDEX IF NOT EXISTS "` + uxIrAliasEdgesProgEdge + `" ON "` + TableIrAliasEdges + `" ("program_name", "dst_id", "src_id", "edge_kind", "const_offset");`,
		},
		{
			TableIrAliasEdges, idxIrAliasEdgesDst,
			`CREATE INDEX IF NOT EXISTS "` + idxIrAliasEdgesDst + `" ON "` + TableIrAliasEdges + `" ("program_name", "dst_id");`,
		},
		{
			TableIrAliasEdges, idxIrAliasEdgesSrc,
			`CREATE INDEX IF NOT EXISTS "` + idxIrAliasEdgesSrc + `" ON "` + TableIrAliasEdges + `" ("program_name", "src_id");`,
		},
		{
			TableIrAliasEdges, idxIrAliasEdgesFunc,
			`CREATE INDEX IF NOT EXISTS "` + idxIrAliasEdgesFunc + `" ON "` + TableIrAliasEdges + `" ("program_name", "func_id");`,
		},
	}
	for _, spec := range specs {
		if !db.HasTable(spec.table) {
			continue
		}
		if hasNamedIndex(db, spec.table, spec.name) {
			continue
		}
		if err := db.Exec(spec.query).Error; err != nil {
			log.Warnf("failed to add memory index %s: %v", spec.name, err)
		}
	}
}

// SaveIrMemObjectBatch upserts memory object rows in bounded chunks.
func SaveIrMemObjectBatch(db *gorm.DB, items []*IrMemObject) error {
	if db == nil || len(items) == 0 {
		return nil
	}
	if err := db.New().SaveInBatches(items, irMemBatchChunk, "program_name", "object_id").Error; err != nil {
		return fmt.Errorf("upsert IR mem objects: %w", err)
	}
	return nil
}

// SaveIrMemOpBatch upserts memory operation rows in bounded chunks.
func SaveIrMemOpBatch(db *gorm.DB, items []*IrMemOp) error {
	if db == nil || len(items) == 0 {
		return nil
	}
	if err := db.New().SaveInBatches(items, irMemBatchChunk, "program_name", "site_id", "op_kind", "arg_ordinal").Error; err != nil {
		return fmt.Errorf("upsert IR mem ops: %w", err)
	}
	return nil
}

// SaveIrAliasEdgeBatch upserts supplementary alias edge rows in bounded chunks.
func SaveIrAliasEdgeBatch(db *gorm.DB, items []*IrAliasEdge) error {
	if db == nil || len(items) == 0 {
		return nil
	}
	if err := db.New().SaveInBatches(items, irMemBatchChunk, "program_name", "dst_id", "src_id", "edge_kind", "const_offset").Error; err != nil {
		return fmt.Errorf("upsert IR alias edges: %w", err)
	}
	return nil
}

// QueryIrMemObjectByID fetches one memory object row by (program_name, object_id).
func QueryIrMemObjectByID(db *gorm.DB, programName string, objectID int64) (*IrMemObject, bool) {
	if db == nil || programName == "" || objectID <= 0 {
		return nil, false
	}
	var row IrMemObject
	err := db.New().Model(&IrMemObject{}).
		Where("program_name = ? AND object_id = ?", programName, objectID).
		First(&row).Error
	if err != nil {
		return nil, false
	}
	return &row, true
}

// QueryIrMemObjectsByKind fetches all memory object rows of a given kind for a program.
func QueryIrMemObjectsByKind(db *gorm.DB, programName string, kind MemObjectKind) []*IrMemObject {
	if db == nil || programName == "" {
		return nil
	}
	var rows []*IrMemObject
	if err := db.New().Model(&IrMemObject{}).
		Where("program_name = ? AND kind = ?", programName, int64(kind)).
		Order("object_id ASC").
		Find(&rows).Error; err != nil {
		return nil
	}
	return rows
}

// QueryIrMemObjectsByFunc fetches all memory object rows in one function.
func QueryIrMemObjectsByFunc(db *gorm.DB, programName string, funcID int64) []*IrMemObject {
	if db == nil || programName == "" || funcID <= 0 {
		return nil
	}
	var rows []*IrMemObject
	if err := db.New().Model(&IrMemObject{}).
		Where("program_name = ? AND func_id = ?", programName, funcID).
		Order("object_id ASC").
		Find(&rows).Error; err != nil {
		return nil
	}
	return rows
}

// QueryIrMemOpsByKinds fetches all memory operation rows matching any of kinds.
func QueryIrMemOpsByKinds(db *gorm.DB, programName string, kinds ...MemOpKind) []*IrMemOp {
	if db == nil || programName == "" || len(kinds) == 0 {
		return nil
	}
	rawKinds := make([]int64, len(kinds))
	for i, k := range kinds {
		rawKinds[i] = int64(k)
	}
	var rows []*IrMemOp
	query := db.New().Model(&IrMemOp{})
	if len(rawKinds) == 1 {
		query = query.Where("program_name = ? AND op_kind = ?", programName, rawKinds[0])
	} else {
		query = query.Where("program_name = ? AND op_kind IN (?)", programName, rawKinds)
	}
	if err := query.Order("site_id ASC, arg_ordinal ASC").Find(&rows).Error; err != nil {
		return nil
	}
	return rows
}

// QueryIrMemOpsByFunc fetches all memory operation rows belonging to one function.
func QueryIrMemOpsByFunc(db *gorm.DB, programName string, funcID int64) []*IrMemOp {
	if db == nil || programName == "" || funcID <= 0 {
		return nil
	}
	var rows []*IrMemOp
	if err := db.New().Model(&IrMemOp{}).
		Where("program_name = ? AND func_id = ?", programName, funcID).
		Order("block_id ASC, inst_order ASC, site_id ASC").
		Find(&rows).Error; err != nil {
		return nil
	}
	return rows
}

// QueryIrMemOpsByTarget fetches all memory operation rows acting on targetID.
func QueryIrMemOpsByTarget(db *gorm.DB, programName string, targetID int64) []*IrMemOp {
	if db == nil || programName == "" || targetID <= 0 {
		return nil
	}
	var rows []*IrMemOp
	if err := db.New().Model(&IrMemOp{}).
		Where("program_name = ? AND target_id = ?", programName, targetID).
		Order("site_id ASC, arg_ordinal ASC").
		Find(&rows).Error; err != nil {
		return nil
	}
	return rows
}

// QueryIrMemOpsBySite fetches all memory operation rows recorded at siteID.
func QueryIrMemOpsBySite(db *gorm.DB, programName string, siteID int64) []*IrMemOp {
	if db == nil || programName == "" || siteID <= 0 {
		return nil
	}
	var rows []*IrMemOp
	if err := db.New().Model(&IrMemOp{}).
		Where("program_name = ? AND site_id = ?", programName, siteID).
		Order("arg_ordinal ASC").
		Find(&rows).Error; err != nil {
		return nil
	}
	return rows
}

// QueryIrAliasEdgesByDst fetches supplementary alias edges defining dstID.
func QueryIrAliasEdgesByDst(db *gorm.DB, programName string, dstID int64) []*IrAliasEdge {
	if db == nil || programName == "" || dstID <= 0 {
		return nil
	}
	var rows []*IrAliasEdge
	if err := db.New().Model(&IrAliasEdge{}).
		Where("program_name = ? AND dst_id = ?", programName, dstID).
		Order("id ASC").
		Find(&rows).Error; err != nil {
		return nil
	}
	return rows
}

// QueryIrAliasEdgesBySrc fetches supplementary alias edges derived from srcID.
func QueryIrAliasEdgesBySrc(db *gorm.DB, programName string, srcID int64) []*IrAliasEdge {
	if db == nil || programName == "" || srcID <= 0 {
		return nil
	}
	var rows []*IrAliasEdge
	if err := db.New().Model(&IrAliasEdge{}).
		Where("program_name = ? AND src_id = ?", programName, srcID).
		Order("id ASC").
		Find(&rows).Error; err != nil {
		return nil
	}
	return rows
}

// QueryIrAliasEdgesByFunc fetches supplementary alias edges inside funcID.
func QueryIrAliasEdgesByFunc(db *gorm.DB, programName string, funcID int64) []*IrAliasEdge {
	if db == nil || programName == "" || funcID <= 0 {
		return nil
	}
	var rows []*IrAliasEdge
	if err := db.New().Model(&IrAliasEdge{}).
		Where("program_name = ? AND func_id = ?", programName, funcID).
		Order("id ASC").
		Find(&rows).Error; err != nil {
		return nil
	}
	return rows
}

// QueryIrMemObjectsByProgram fetches every memory object of a program.
func QueryIrMemObjectsByProgram(db *gorm.DB, programName string) []*IrMemObject {
	if db == nil || programName == "" {
		return nil
	}
	var rows []*IrMemObject
	if err := db.New().Model(&IrMemObject{}).
		Where("program_name = ?", programName).
		Order("object_id ASC").
		Find(&rows).Error; err != nil {
		return nil
	}
	return rows
}

// QueryIrMemOpsByProgram fetches every memory operation of a program.
func QueryIrMemOpsByProgram(db *gorm.DB, programName string) []*IrMemOp {
	if db == nil || programName == "" {
		return nil
	}
	var rows []*IrMemOp
	if err := db.New().Model(&IrMemOp{}).
		Where("program_name = ?", programName).
		Order("site_id ASC").
		Find(&rows).Error; err != nil {
		return nil
	}
	return rows
}

// QueryIrAliasEdgesByProgram fetches every supplementary alias edge of a program.
func QueryIrAliasEdgesByProgram(db *gorm.DB, programName string) []*IrAliasEdge {
	if db == nil || programName == "" {
		return nil
	}
	var rows []*IrAliasEdge
	if err := db.New().Model(&IrAliasEdge{}).
		Where("program_name = ?", programName).
		Order("dst_id ASC").
		Find(&rows).Error; err != nil {
		return nil
	}
	return rows
}

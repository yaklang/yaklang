package ssadb

const (
	TableIrCodes = "ir_codes"
	// TableIrConsts is the legacy const table: one row per const instruction,
	// keyed by code_id. It is read but never written by this build, so a
	// database written before the const pool keeps working.
	TableIrConsts = "ir_consts_v1"
	// TableIrConstPool is one row per distinct constant value per program.
	// ir_codes.const_id points at it, so the text is stored once.
	TableIrConstPool = "ir_const_pool_v1"
	TableIrIndices   = "ir_indices_v1"
	TableIrNamePool  = "ir_name_pool_v1"
	TableIrSources   = "ir_sources"
	TableIrPrograms  = "ir_programs"
	// TableIrOffsets is the v2 table: versioned table names let a new key shape
	// ship without an in-place upgrade of an existing store.
	TableIrOffsets = "ir_offsets_v2"
	TableIrTypes   = "ir_types_v2"

	// TableIrMemObjects, TableIrMemOps and TableIrAliasEdges are the v2 tables:
	// like TableIrTypes and TableIrOffsets, the versioned names let the new
	// required unique keys ship without touching legacy stores.
	TableIrMemObjects = "ir_mem_objects_v2"
	TableIrMemOps     = "ir_mem_ops_v2"
	TableIrAliasEdges = "ir_alias_edges_v2"

	// Legacy v1 memory-fact tables. Startup migration leaves them untouched,
	// but explicit program deletion still clears their rows for that program so
	// an upgraded store does not keep stale facts or their disk space forever.
	TableIrMemObjectsV1 = "ir_mem_objects_v1"
	TableIrMemOpsV1     = "ir_mem_ops_v1"
	TableIrAliasEdgesV1 = "ir_alias_edges_v1"

	TableAuditResults = "audit_results"
	TableAuditNodes   = "audit_nodes"
	TableAuditEdges   = "audit_edges"
)

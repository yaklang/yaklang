// Package irschema observes the physical catalogs of an explicitly selected SSA
// namespace. It delegates catalog queries to common/schema/dbcatalog while
// keeping the fixed SSA IR capture scope and zero GORM/global-DB side effects.
package irschema

import (
	"context"
	"database/sql"

	"github.com/yaklang/yaklang/common/schema/dbcatalog"
)

type (
	Dialect     = dbcatalog.Dialect
	Snapshot    = dbcatalog.Snapshot
	Namespace   = dbcatalog.Namespace
	Store       = dbcatalog.Store
	Table       = dbcatalog.Table
	Column      = dbcatalog.Column
	Index       = dbcatalog.Index
	IndexPart   = dbcatalog.IndexPart
	Constraint  = dbcatalog.Constraint
	KeyColumn   = dbcatalog.KeyColumn
	ErrorCode   = dbcatalog.ErrorCode
	Error       = dbcatalog.Error
)

const (
	Postgres Dialect = dbcatalog.Postgres
	DM       Dialect = dbcatalog.DM

	InvalidInput         ErrorCode = dbcatalog.InvalidInput
	UnsupportedDialect   ErrorCode = dbcatalog.UnsupportedDialect
	UnsupportedVersion   ErrorCode = dbcatalog.UnsupportedVersion
	NamespaceNotObserved ErrorCode = dbcatalog.NamespaceNotObserved
	NamespaceMismatch    ErrorCode = dbcatalog.NamespaceMismatch
	PermissionDenied     ErrorCode = dbcatalog.PermissionDenied
	DatabaseError        ErrorCode = dbcatalog.DatabaseError
	InvalidCatalog       ErrorCode = dbcatalog.InvalidCatalog
	LimitExceeded        ErrorCode = dbcatalog.LimitExceeded
	Canceled             ErrorCode = dbcatalog.Canceled
	DeadlineExceeded     ErrorCode = dbcatalog.DeadlineExceeded

	optionalLegacyTable = "ir_consts_v1"
)

// These are the 19 models registered by SSAProjectTables at engine 87f9, plus
// the optional, read-compatible historical const table. This is a capture
// scope, not a claim that the observed tables satisfy those models.
var registeredTables = [...]string{
	"audit_edges", "audit_nodes", "audit_results", "ir_codes", "ir_const_pool_v1",
	"ir_indices_v1", "ir_name_pool_v1", "ir_offsets", "ir_programs", "ir_sources",
	"ir_types_v2", "project_general_storages", "report_records", "ssa_diff_results",
	"ssa_report_record_files", "ssa_report_records", "ssa_risk_disposals", "ssa_risks",
	"syntax_flow_scan_tasks",
}

// RegisteredTables returns a defensive copy of the 19 registered SSA IR table names.
func RegisteredTables() []string {
	out := make([]string, len(registeredTables))
	copy(out, registeredTables[:])
	return out
}

// Inspect uses one pinned connection from the caller-owned pool to capture the
// physical catalog of the 19 registered SSA IR tables plus the optional
// historical ir_consts_v1 table.
func Inspect(ctx context.Context, db *sql.DB, dialect Dialect, namespace string) (*Snapshot, error) {
	specs := make([]dbcatalog.TableSpec, 0, len(registeredTables)+1)
	for _, name := range registeredTables {
		specs = append(specs, dbcatalog.TableSpec{Name: name, Registered: true})
	}
	specs = append(specs, dbcatalog.TableSpec{Name: optionalLegacyTable, Registered: false})
	return dbcatalog.Inspect(ctx, db, dialect, namespace, specs)
}

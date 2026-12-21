package ssadb

import (
	"fmt"

	"github.com/yaklang/gorm"
)

// The index-maintenance template. Everything here is backend-neutral: it asks
// the catalog whether an index exists and, when it does not, renders it through
// indexDialect (index_dialect.go).

// hasNamedIndex is the catalog half of the adapter: each backend answers from
// its own catalog through Dialect().HasIndex. SQLite reads sqlite_master,
// PostgreSQL reads pg_indexes filtered by CURRENT_SCHEMA(), MySQL reads SHOW
// INDEXES and DM reads ALL_INDEXES, so an index that exists is always reported
// as existing. db.New() clears a program_name row scope while keeping the
// connection.
func hasNamedIndex(db *gorm.DB, table, index string) bool {
	if db == nil || db.Dialect() == nil {
		return false
	}
	return db.New().Dialect().HasIndex(table, index)
}

// EnsureIndex installs one index from its spec. An existing index is verified
// against the catalog definition rather than trusted by name; only a missing
// one is built. A failure after a concurrent process won the race is reported
// as success only when the resulting index matches the requested definition.
//
// Duplicate rows that block a unique key are returned to the caller, never
// deleted here: the rows are the write bug's evidence, and a migration that
// removes them hides it.
func EnsureIndex(db *gorm.DB, spec IndexSpec) error {
	if db == nil || db.Dialect() == nil || !db.HasTable(spec.Table) {
		return nil
	}
	dialect := indexDialectFor(db)
	if spec.Where != "" && !dialect.SupportsPartialIndex() {
		// The predicate is an optimisation, not part of the contract: a backend
		// without partial indexes still gets the key, just not the space saving.
		spec.Where = ""
	}
	// A name is not a definition. Before treating an existing index as the one
	// this write path depends on, prove it is unique, covers the expected key
	// and has no predicate or invalid state that changes what it enforces.
	state, detail, err := checkIndexDefinition(db, spec)
	if err != nil {
		return fmt.Errorf("inspect index %s on %s: %w", spec.Name, spec.Table, err)
	}
	switch state {
	case indexMatches:
		return nil
	case indexMismatch:
		return fmt.Errorf("index %s on %s exists with a different definition (%s)", spec.Name, spec.Table, detail)
	}
	ddl, ok := dialect.CreateIndexSQL(db, spec)
	if !ok {
		return fmt.Errorf("%s cannot express index %s with its key", db.Dialect().GetName(), spec.Name)
	}
	if err := db.Exec(ddl).Error; err != nil {
		// A concurrent process may have installed the expected index between
		// the catalog read and CREATE. Only a matching definition qualifies.
		state, detail, checkErr := checkIndexDefinition(db, spec)
		if checkErr == nil && state == indexMatches {
			return nil
		}
		if checkErr == nil && state == indexMismatch {
			return fmt.Errorf("create index %s on %s: index already exists with a different definition (%s)", spec.Name, spec.Table, detail)
		}
		return fmt.Errorf("create index %s on %s: %w", spec.Name, spec.Table, err)
	}
	return nil
}

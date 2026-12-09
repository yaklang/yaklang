package ssadb

import (
	"strconv"
	"strings"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils/damenggorm"
)

// indexDialect is the adapter between the shared index template and one SQL
// backend. Every backend-specific decision lives in an implementation:
// identifier quoting, how an expression key is written, and whether the
// backend can express a partial index or drop a legacy one. The template never
// inspects a dialect name.
type indexDialect interface {
	// CreateIndexSQL renders CREATE [UNIQUE] INDEX for spec. ok is false when
	// this backend cannot express the key. db is passed so an implementation
	// can ask its own server a question the render depends on.
	CreateIndexSQL(db *gorm.DB, spec IndexSpec) (string, bool)
	SupportsPartialIndex() bool
	SupportsIndexPruning() bool
}

// indexSetInstaller is implemented by a backend that owns the whole index set
// instead of accepting one spec at a time. DM needs it: it reuses an existing
// index on the same columns rather than adding a second one, and it refuses to
// delete duplicate rows.
type indexSetInstaller interface {
	InstallIndexSet(db *gorm.DB) error
}

// indexDialectFor is the single dispatch point of index maintenance; every
// function below it works through the returned adapter. Only the backends that
// need a differently shaped statement get their own adapter: SQLite and
// PostgreSQL emit identical index DDL, so they share the standard one instead
// of two copies that would drift apart.
func indexDialectFor(db *gorm.DB) indexDialect {
	if db == nil || db.Dialect() == nil {
		return standardIndexDialect{}
	}
	if damenggorm.IsDM(db) {
		return dmIndexDialect{}
	}
	if strings.EqualFold(db.Dialect().GetName(), "mysql") {
		return mysqlIndexDialect{}
	}
	return standardIndexDialect{}
}

// standardIndexDialect is the index shape SQLite and PostgreSQL share:
// double-quoted identifiers, expression key parts as written, and partial
// indexes. They are not merged by accident: the two backends really produce the
// same statements here.
type standardIndexDialect struct{}

func (standardIndexDialect) CreateIndexSQL(_ *gorm.DB, spec IndexSpec) (string, bool) {
	return createIndexSQL(doubleQuote, asWrittenKeyPart, spec)
}

func (standardIndexDialect) SupportsPartialIndex() bool { return true }

func (standardIndexDialect) SupportsIndexPruning() bool { return true }

// mysqlIndexDialect uses backtick identifiers. A functional key part needs its
// own parentheses and only exists from MySQL 8.0.13; a server without it makes
// the adapter refuse the key instead of emitting a statement the server rejects
// on every open. The server version is a property of the connection, not of the
// dialect name, so the adapter asks its own server here.
type mysqlIndexDialect struct{}

func (mysqlIndexDialect) CreateIndexSQL(db *gorm.DB, spec IndexSpec) (string, bool) {
	return mysqlCreateIndexSQL(mysqlFunctionalIndexSupported(db), spec)
}

func (mysqlIndexDialect) SupportsPartialIndex() bool { return false }

// SupportsIndexPruning stays false until a MySQL-specific drop path exists;
// the legacy indexes are harmless there, only unused.
func (mysqlIndexDialect) SupportsIndexPruning() bool { return false }

// dmIndexDialect hands the whole set to installDMIRIndexes, which reads
// ALL_INDEXES and refuses duplicate rows. The rendering methods still produce
// DM-compatible SQL, so an accidental per-spec call does not emit garbage.
type dmIndexDialect struct {
	standardIndexDialect
}

func (dmIndexDialect) SupportsPartialIndex() bool { return false }

func (dmIndexDialect) SupportsIndexPruning() bool { return false }

func (dmIndexDialect) InstallIndexSet(db *gorm.DB) error { return installDMIRIndexes(db) }

// mysqlCreateIndexSQL renders the MySQL statement for a known capability; the
// version probe is the caller's, which keeps the renderer testable offline.
// Prefix lengths are MySQL-only, so this renderer owns the column loop.
func mysqlCreateIndexSQL(functionalIndex bool, spec IndexSpec) (string, bool) {
	parts := make([]string, 0, len(spec.Columns)+len(spec.Expressions))
	for _, column := range spec.Columns {
		part := backtick(column)
		if prefix := spec.Prefixes[column]; prefix > 0 {
			part += "(" + strconv.Itoa(prefix) + ")"
		}
		parts = append(parts, part)
	}
	for _, expression := range spec.Expressions {
		if !functionalIndex {
			return "", false
		}
		// A functional key part carries one extra pair of parentheses.
		parts = append(parts, "("+expression+")")
	}
	return renderCreateIndex(backtick, spec, parts), true
}

// createIndexSQL renders the statement from the backend's quoting and
// expression rules; it contains no dialect name.
func createIndexSQL(quote func(string) string, keyPart func(string) (string, bool), spec IndexSpec) (string, bool) {
	parts := make([]string, 0, len(spec.Columns)+len(spec.Expressions))
	for _, column := range spec.Columns {
		parts = append(parts, quote(column))
	}
	for _, expression := range spec.Expressions {
		rendered, ok := keyPart(expression)
		if !ok {
			return "", false
		}
		parts = append(parts, rendered)
	}
	return renderCreateIndex(quote, spec, parts), true
}

func renderCreateIndex(quote func(string) string, spec IndexSpec, parts []string) string {
	kind := "INDEX"
	if spec.Unique {
		kind = "UNIQUE INDEX"
	}
	ddl := "CREATE " + kind + " " + quote(spec.Name) + " ON " + quote(spec.Table) + " (" + strings.Join(parts, ", ") + ")"
	if spec.Where != "" {
		ddl += " WHERE " + spec.Where
	}
	return ddl
}

func doubleQuote(name string) string { return `"` + name + `"` }

func backtick(name string) string { return "`" + name + "`" }

func asWrittenKeyPart(expression string) (string, bool) { return expression, true }

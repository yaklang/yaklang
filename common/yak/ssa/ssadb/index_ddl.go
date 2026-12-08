package ssadb

import (
	"errors"
	"fmt"
	"strings"

	"github.com/yaklang/gorm"
)

// IndexSpec describes one index in dialect-neutral terms.
type IndexSpec struct {
	Name        string
	Table       string
	Columns     []string
	Expressions []string
	Unique      bool
	Where       string
	// Prefixes bounds a key part on MySQL (InnoDB caps a key at 3072 bytes).
	Prefixes map[string]int
}

// DDL renders CREATE INDEX, or one ALTER TABLE that drops oldIndex and adds the
// index atomically.
func (s IndexSpec) DDL(db *gorm.DB, oldIndex string) (string, error) {
	if s.Name == "" || s.Table == "" {
		return "", fmt.Errorf("index needs a name and a table")
	}
	kind := dialectOf(db)
	var key []string
	for _, column := range s.Columns {
		part := QuoteIdent(db, column)
		if kind == sqlDialectMySQL && s.Prefixes[column] > 0 {
			part += fmt.Sprintf("(%d)", s.Prefixes[column])
		}
		key = append(key, part)
	}
	for _, expression := range s.Expressions {
		if !supportsExpressionIndex(kind) {
			return "", fmt.Errorf("dialect %s does not support expression index %s", kind, s.Name)
		}
		if kind == sqlDialectMySQL {
			// MySQL functional key parts carry one extra pair of parentheses.
			expression = "(" + expression + ")"
		}
		key = append(key, expression)
	}
	if len(key) == 0 {
		return "", fmt.Errorf("index %s has no columns", s.Name)
	}
	unique, keys := "", strings.Join(key, ", ")
	if s.Unique {
		unique = "UNIQUE "
	}
	if oldIndex != "" {
		if kind != sqlDialectMySQL {
			return "", fmt.Errorf("atomic index replacement needs MySQL, got %s", kind)
		}
		return "ALTER TABLE " + QuoteIdent(db, s.Table) + " DROP INDEX " + QuoteIdent(db, oldIndex) +
			", ADD " + unique + "INDEX " + QuoteIdent(db, s.Name) + " (" + keys + ")", nil
	}
	ddl := "CREATE " + unique + "INDEX "
	if supportsIfNotExists(kind) {
		ddl += "IF NOT EXISTS "
	}
	ddl += QuoteIdent(db, s.Name) + " ON " + QuoteIdent(db, s.Table) + " (" + keys + ")"
	if s.Where != "" && supportsPartialIndex(kind) {
		ddl += " WHERE " + s.Where
	}
	return ddl, nil
}

// EnsureIndex creates spec when no index of that name exists.
func EnsureIndex(db *gorm.DB, spec IndexSpec) error {
	if db == nil {
		return fmt.Errorf("nil database")
	}
	if !db.HasTable(spec.Table) || hasNamedIndex(db, spec.Table, spec.Name) {
		return nil
	}
	ddl, err := spec.DDL(db, "")
	if err != nil {
		return err
	}
	if err := nativeExec(db, ddl); err != nil {
		return fmt.Errorf("create index %s on %s: %w", spec.Name, spec.Table, err)
	}
	return nil
}

// DuplicatePolicy states what a migration may do with rejected rows.
type DuplicatePolicy int

const (
	// DuplicatesMergeNewest keeps MAX(id): a repeated flush appended a newer body.
	DuplicatesMergeNewest DuplicatePolicy = iota
	// DuplicatesMergeOldest keeps MIN(id), the row earlier readers referenced.
	DuplicatesMergeOldest
	// DuplicatesManual never deletes; MySQL reports the rows to an operator.
	DuplicatesManual
)

// KeyPart is a plain column, or an expression matched by substring.
type KeyPart struct {
	Column   string
	Contains string
}

// UniqueIndexSpec is one uniqueness invariant plus the policy for reaching it.
type UniqueIndexSpec struct {
	IndexSpec
	Duplicates DuplicatePolicy
	// MergeWithoutLegacy merges before creating a key on a table with no index
	// of this name; it stays off when duplicates may come from a write bug.
	MergeWithoutLegacy bool
	// MergeFilter limits duplicate detection to the rows the key can newly reject.
	MergeFilter string
	// Stage and Backup name the MySQL shadow-copy tables.
	Stage, Backup string
	// ManualSentinel wraps every error that needs an operator decision.
	ManualSentinel error
	// BeforeCreate fails the build on purpose. Tests use it.
	BeforeCreate func() error
}

// ensureUniqueIndex qualifies the stored index, picks a strategy and verifies
// the published key.
func ensureUniqueIndex(db *gorm.DB, spec UniqueIndexSpec) (int64, error) {
	if db == nil || db.Dialect() == nil {
		return 0, fmt.Errorf("ensure %s: no dialect", spec.Name)
	}
	if spec.Name == "" || spec.Table == "" {
		return 0, fmt.Errorf("ensure unique index: name and table are required")
	}
	if !db.HasTable(spec.Table) {
		return 0, nil
	}
	probes, err := probeTableIndexes(db, spec.Table)
	if errors.Is(err, errIndexDefinitionUnsupported) {
		// The dialect keeps its own installer; only a name check is available.
		if hasNamedIndex(db, spec.Table, spec.Name) {
			return 0, nil
		}
		return spec.createIndex(db)
	}
	if err != nil {
		return 0, fmt.Errorf("ensure unique key %s: read index catalog: %w", spec.Name, err)
	}
	if probe, ok := probes[spec.Name]; ok {
		if spec.satisfiedByProbe(probe) {
			spec.cleanupUpgradeTables(db)
			return 0, nil
		}
		return spec.replaceIndex(db)
	}
	return spec.createIndex(db)
}

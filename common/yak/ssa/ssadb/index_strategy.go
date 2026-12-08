package ssadb

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/yaklang/gorm"
)

// createIndex installs the key on a table that has no index of this name.
func (s UniqueIndexSpec) createIndex(db *gorm.DB) (int64, error) {
	if dialectOf(db) == sqlDialectMySQL {
		// MySQL commits DDL implicitly: add the key and report blocking rows.
		return s.addMySQLIndex(db)
	}
	if s.MergeWithoutLegacy {
		// No legacy index to drop; the transaction still merges first.
		return s.rebuildInTransaction(db)
	}
	if err := EnsureIndex(db, s.IndexSpec); err != nil {
		return 0, fmt.Errorf("create %s: %w (existing rows are kept)", s.Name, err)
	}
	return 0, nil
}

// replaceIndex replaces an existing index that does not satisfy the spec.
func (s UniqueIndexSpec) replaceIndex(db *gorm.DB) (int64, error) {
	if dialectOf(db) != sqlDialectMySQL {
		return s.rebuildInTransaction(db)
	}
	if s.Duplicates == DuplicatesManual {
		// A committed merge cannot be undone: keep the rows and the old index.
		return s.addMySQLIndex(db)
	}
	_, duplicates, err := s.duplicateStats(db)
	if err != nil {
		return 0, fmt.Errorf("upgrade %s: probe duplicate rows: %w", s.Name, err)
	}
	if duplicates == 0 {
		return 0, s.replaceMySQLIndexAtomically(db)
	}
	if s.Stage == "" || s.Backup == "" {
		return 0, fmt.Errorf("upgrade %s: %d duplicate rows need a merge, but this key has no shadow-copy strategy", s.Name, duplicates)
	}
	return s.swapMySQLShadowTable(db, duplicates)
}

// rebuildInTransaction merges rejected rows and replaces the index atomically.
func (s UniqueIndexSpec) rebuildInTransaction(db *gorm.DB) (int64, error) {
	var merged int64
	err := db.Transaction(func(tx *gorm.DB) error {
		// Another opener may have installed the key since the probe.
		probes, err := probeTableIndexes(tx, s.Table)
		if err != nil {
			return fmt.Errorf("read index catalog: %w", err)
		}
		if probe, ok := probes[s.Name]; ok && s.satisfiedByProbe(probe) {
			return nil
		}
		if hasNamedIndex(tx, s.Table, s.Name) {
			// The name is taken but does not qualify; IF NOT EXISTS would keep it.
			if err := dropIndex(tx, s.Table, s.Name); err != nil {
				return fmt.Errorf("drop unqualified index %s: %w", s.Name, err)
			}
		}
		if merged, err = s.mergeDuplicates(tx); err != nil {
			return err
		}
		if s.BeforeCreate != nil {
			if err := s.BeforeCreate(); err != nil {
				return err
			}
		}
		ddl, err := s.DDL(tx, "")
		if err != nil {
			return err
		}
		if err := nativeExec(tx, ddl); err != nil {
			return fmt.Errorf("create unique index %s on %s: %w", s.Name, s.Table, err)
		}
		probes, err = probeTableIndexes(tx, s.Table)
		if err != nil {
			return fmt.Errorf("re-read index catalog: %w", err)
		}
		if probe, ok := probes[s.Name]; !ok || !s.satisfiedByProbe(probe) {
			return fmt.Errorf("index %s is absent after CREATE INDEX", s.Name)
		}
		return nil
	})
	if err == nil {
		s.logMerged(merged)
		return merged, nil
	}
	// Trust the committed catalog, not the statement.
	if _, ok, checkErr := s.findSatisfyingIndex(db); checkErr == nil && ok {
		return merged, nil
	}
	return merged, fmt.Errorf("upgrade %s: %w (rolled back: legacy index and every row are kept)", s.Name, err)
}

// addMySQLIndex adds the key without touching an existing index or any row.
func (s UniqueIndexSpec) addMySQLIndex(db *gorm.DB) (int64, error) {
	if s.BeforeCreate != nil {
		if err := s.BeforeCreate(); err != nil {
			return 0, s.manualError(db, fmt.Errorf("index build failed: %w", err))
		}
	}
	name, err := mysqlFreeIndexName(db, s.Table, s.Name, 8)
	if err != nil {
		return 0, err
	}
	spec := s.IndexSpec
	spec.Name, spec.Unique = name, true
	ddl, err := spec.DDL(db, "")
	if err != nil {
		return 0, err
	}
	if err := nativeExec(db, ddl); err != nil {
		if _, ok, checkErr := s.findSatisfyingIndex(db); checkErr == nil && ok {
			return 0, nil
		}
		return 0, s.manualError(db, fmt.Errorf("create the unique key on %s failed: %w", s.Table, err))
	}
	return 0, s.verifyKey(db, s.Table, name, "index "+name+" was created", "the migration status is uncertain")
}

// mergeDuplicates deletes every row the policy keeps out of a duplicate group.
func (s UniqueIndexSpec) mergeDuplicates(db *gorm.DB) (int64, error) {
	if s.Duplicates == DuplicatesManual {
		return 0, nil
	}
	_, merged, err := s.duplicateStats(db)
	if err != nil || merged == 0 {
		return merged, err
	}
	if dialectOf(db) == sqlDialectMySQL {
		return 0, fmt.Errorf("merge duplicate rows: MySQL DDL cannot roll back")
	}
	keeper := "MIN(id)"
	if s.Duplicates == DuplicatesMergeNewest {
		keeper = "MAX(id)"
	}
	table := QuoteIdent(db, s.Table)
	predicate := "id NOT IN (SELECT keep_id FROM (SELECT " + keeper + " AS keep_id FROM " + table + " " + s.filter() +
		" GROUP BY " + s.columns(db, "") + ") AS keepers)"
	if f := strings.TrimSpace(s.MergeFilter); f != "" {
		predicate = "(" + f + ") AND " + predicate
	}
	if err := nativeExec(db, "DELETE FROM "+table+" WHERE "+predicate); err != nil {
		return 0, fmt.Errorf("merge duplicate rows: %w", err)
	}
	return merged, nil
}

// duplicateStats reports the duplicate groups and the rows beyond one per group.
func (s UniqueIndexSpec) duplicateStats(db *gorm.DB) (groups, redundant int64, err error) {
	row := nativeQueryRowContext(db, nil, "SELECT COUNT(*), COALESCE(SUM(c - 1), 0) FROM (SELECT COUNT(*) AS c FROM "+
		s.table(db)+" "+s.filter()+" GROUP BY "+s.columns(db, "")+" HAVING COUNT(*) > 1) AS dup")
	if row == nil {
		return 0, 0, sql.ErrConnDone
	}
	err = row.Scan(&groups, &redundant)
	return groups, redundant, err
}

// table quotes the table for db; a connection handle needs MySQL-safe quotes.
func (s UniqueIndexSpec) table(db *gorm.DB) string {
	if db == nil {
		return s.Table
	}
	return QuoteIdent(db, s.Table)
}

// columns renders the key columns with an optional alias prefix.
func (s UniqueIndexSpec) columns(db *gorm.DB, prefix string) string {
	parts := make([]string, 0, len(s.Columns))
	for _, column := range s.Columns {
		if db == nil {
			parts = append(parts, prefix+column)
			continue
		}
		parts = append(parts, prefix+QuoteIdent(db, column))
	}
	return strings.Join(parts, ", ")
}

// filter renders the row filter the normalized key applies, or "".
func (s UniqueIndexSpec) filter() string {
	if f := strings.TrimSpace(s.MergeFilter); f != "" {
		return "WHERE (" + f + ")"
	}
	return ""
}

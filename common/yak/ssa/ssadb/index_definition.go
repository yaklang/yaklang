package ssadb

import (
	"database/sql"
	"fmt"
	"regexp"
	"strings"

	"github.com/yaklang/gorm"
)

// indexDefinitionState is the catalog answer for one IndexSpec: the named
// index is absent, exists with the requested definition, or exists under the
// same name with a different definition.
type indexDefinitionState int

const (
	indexAbsent indexDefinitionState = iota
	indexMatches
	indexMismatch
)

// checkIndexDefinition verifies the named index against the catalog rather
// than trusting its name. A same-named index that is not unique, covers other
// columns, is partial when it must not be, or (on PostgreSQL) is not valid and
// ready must never be accepted as the key a write path depends on.
//
// detail is populated for indexMismatch and explains what differed.
func checkIndexDefinition(db *gorm.DB, spec IndexSpec) (state indexDefinitionState, detail string, err error) {
	if db == nil || db.Dialect() == nil {
		return indexAbsent, "", fmt.Errorf("check index %s: no database", spec.Name)
	}
	switch dialectOf(db) {
	case sqlDialectSQLite:
		return checkSQLiteIndexDefinition(db, spec)
	case sqlDialectPostgres:
		return checkPostgresIndexDefinition(db, spec)
	case sqlDialectMySQL:
		return checkMySQLIndexDefinition(db, spec)
	case sqlDialectDM:
		return checkDMIndexDefinition(db, spec)
	default:
		return indexAbsent, "", fmt.Errorf("check index %s: unsupported dialect %q", spec.Name, db.Dialect().GetName())
	}
}

// normalizeIndexSQL removes formatting, quoting and IF NOT EXISTS differences
// from a CREATE INDEX statement so two equivalent definitions compare equal.
func normalizeIndexSQL(statement string) string {
	normalized := strings.ToLower(strings.TrimSpace(statement))
	normalized = strings.ReplaceAll(normalized, `"`, "")
	normalized = strings.ReplaceAll(normalized, "`", "")
	normalized = strings.Join(strings.Fields(normalized), "")
	normalized = strings.ReplaceAll(normalized, "ifnotexists", "")
	normalized = strings.TrimSuffix(normalized, ";")
	return normalized
}

func checkSQLiteIndexDefinition(db *gorm.DB, spec IndexSpec) (indexDefinitionState, string, error) {
	row := nativeQueryRowContext(db, nil,
		`SELECT sql FROM sqlite_master WHERE type = 'index' AND tbl_name = ? AND name = ?`,
		spec.Table, spec.Name)
	if row == nil {
		return indexAbsent, "", fmt.Errorf("check index %s on %s: catalog unavailable", spec.Name, spec.Table)
	}
	var statement sql.NullString
	if err := row.Scan(&statement); err != nil {
		if err == sql.ErrNoRows {
			return indexAbsent, "", nil
		}
		return indexAbsent, "", fmt.Errorf("read SQLite index %s on %s: %w", spec.Name, spec.Table, err)
	}
	if !statement.Valid || strings.TrimSpace(statement.String) == "" {
		return indexMismatch, "index SQL is missing from sqlite_master", nil
	}
	ddl, ok := indexDialectFor(db).CreateIndexSQL(db, spec)
	if !ok {
		return indexMismatch, "the backend cannot express the requested definition", nil
	}
	if normalizeIndexSQL(statement.String) != normalizeIndexSQL(ddl) {
		return indexMismatch, fmt.Sprintf("catalog definition %q does not match required %q", statement.String, ddl), nil
	}
	return indexMatches, "", nil
}

var pgTypeCastPattern = regexp.MustCompile(`::[a-z_][a-z0-9_]*(\([0-9,]+\))?`)

// normalizeCatalogExpression canonicalizes the way each catalog deparses a
// column or predicate: quotes, whitespace, extra parentheses and PostgreSQL
// type casts are formatting, not part of the definition we asked for.
func normalizeCatalogExpression(expression string) string {
	normalized := strings.ToLower(strings.TrimSpace(expression))
	normalized = strings.ReplaceAll(normalized, `"`, "")
	normalized = strings.ReplaceAll(normalized, "`", "")
	normalized = strings.ReplaceAll(normalized, "pg_catalog.", "")
	normalized = strings.Join(strings.Fields(normalized), "")
	normalized = pgTypeCastPattern.ReplaceAllString(normalized, "")
	normalized = strings.ReplaceAll(normalized, "(", "")
	normalized = strings.ReplaceAll(normalized, ")", "")
	return normalized
}

func specIndexKeyParts(spec IndexSpec) []string {
	parts := make([]string, 0, len(spec.Columns)+len(spec.Expressions))
	parts = append(parts, spec.Columns...)
	parts = append(parts, spec.Expressions...)
	return parts
}

func checkPostgresIndexDefinition(db *gorm.DB, spec IndexSpec) (indexDefinitionState, string, error) {
	row := nativeQueryRowContext(db, nil,
		`SELECT i.indexrelid::text::bigint, i.indisunique, i.indisvalid, i.indisready,
		        i.indnatts, i.indnkeyatts,
		        COALESCE(pg_get_expr(i.indpred, i.indrelid), ''),
		        COALESCE(am.amname, '')
		 FROM pg_class t
		 JOIN pg_namespace n ON n.oid = t.relnamespace
		 JOIN pg_index i ON i.indrelid = t.oid
		 JOIN pg_class ix ON ix.oid = i.indexrelid
		 LEFT JOIN pg_am am ON am.oid = ix.relam
		 WHERE n.nspname = current_schema() AND t.relname = ? AND ix.relname = ?`,
		spec.Table, spec.Name)
	if row == nil {
		return indexAbsent, "", fmt.Errorf("check PostgreSQL index %s on %s: catalog unavailable", spec.Name, spec.Table)
	}
	var (
		oid                int64
		unique, valid, rdy bool
		attrs, keyAttrs    int
		predicate, method  string
	)
	if err := row.Scan(&oid, &unique, &valid, &rdy, &attrs, &keyAttrs, &predicate, &method); err != nil {
		if err == sql.ErrNoRows {
			return indexAbsent, "", nil
		}
		return indexAbsent, "", fmt.Errorf("read PostgreSQL index %s on %s: %w", spec.Name, spec.Table, err)
	}
	var differences []string
	if unique != spec.Unique {
		differences = append(differences, fmt.Sprintf("indisunique=%t, want %t", unique, spec.Unique))
	}
	if !valid {
		differences = append(differences, "indisvalid=false")
	}
	if !rdy {
		differences = append(differences, "indisready=false")
	}
	if attrs != keyAttrs {
		differences = append(differences, fmt.Sprintf("index carries %d INCLUDE columns", attrs-keyAttrs))
	}
	if !strings.EqualFold(method, "btree") {
		differences = append(differences, fmt.Sprintf("access method %q, want btree", method))
	}
	if spec.Where == "" {
		if strings.TrimSpace(predicate) != "" {
			differences = append(differences, fmt.Sprintf("partial predicate %q, want a full index", predicate))
		}
	} else if strings.TrimSpace(predicate) == "" ||
		normalizeCatalogExpression(predicate) != normalizeCatalogExpression(spec.Where) {
		differences = append(differences, fmt.Sprintf("partial predicate %q, want %q", predicate, spec.Where))
	}

	expected := specIndexKeyParts(spec)
	if keyAttrs != len(expected) {
		differences = append(differences, fmt.Sprintf("%d key parts, want %d", keyAttrs, len(expected)))
	} else {
		for pos, want := range expected {
			partRow := nativeQueryRowContext(db, nil,
				fmt.Sprintf(`SELECT pg_get_indexdef(%d::oid, %d, true)`, oid, pos+1))
			if partRow == nil {
				return indexAbsent, "", fmt.Errorf("check PostgreSQL index %s key %d: catalog unavailable", spec.Name, pos+1)
			}
			var got string
			if err := partRow.Scan(&got); err != nil {
				return indexAbsent, "", fmt.Errorf("read PostgreSQL index %s key %d: %w", spec.Name, pos+1, err)
			}
			if normalizeCatalogExpression(got) != normalizeCatalogExpression(want) {
				differences = append(differences, fmt.Sprintf("key %d is %q, want %q", pos+1, got, want))
			}
		}
	}
	if len(differences) > 0 {
		return indexMismatch, strings.Join(differences, "; "), nil
	}
	return indexMatches, "", nil
}

func checkMySQLIndexDefinition(db *gorm.DB, spec IndexSpec) (indexDefinitionState, string, error) {
	const base = `SELECT NON_UNIQUE, SEQ_IN_INDEX, COLUMN_NAME, SUB_PART, `
	query := base + `EXPRESSION
		FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND INDEX_NAME = ?
		ORDER BY SEQ_IN_INDEX`
	rows, err := nativeQueryContextDB(db, nil, query, spec.Table, spec.Name)
	hasExpressionColumn := true
	if err != nil {
		// MySQL before 8.0.13 has no EXPRESSION column and cannot create
		// functional keys; its catalog still carries the plain-column keys.
		hasExpressionColumn = false
		query = base + `NULL
			FROM information_schema.STATISTICS
			WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND INDEX_NAME = ?
			ORDER BY SEQ_IN_INDEX`
		rows, err = nativeQueryContextDB(db, nil, query, spec.Table, spec.Name)
	}
	if err != nil {
		return indexAbsent, "", fmt.Errorf("read MySQL index %s on %s: %w", spec.Name, spec.Table, err)
	}
	defer rows.Close()
	type keyPart struct {
		nonUnique int
		seq       int
		column    sql.NullString
		subPart   sql.NullInt64
		expr      sql.NullString
	}
	var parts []keyPart
	for rows.Next() {
		var part keyPart
		if err := rows.Scan(&part.nonUnique, &part.seq, &part.column, &part.subPart, &part.expr); err != nil {
			return indexAbsent, "", fmt.Errorf("scan MySQL index %s on %s: %w", spec.Name, spec.Table, err)
		}
		parts = append(parts, part)
	}
	if err := rows.Err(); err != nil {
		return indexAbsent, "", fmt.Errorf("read MySQL index %s on %s: %w", spec.Name, spec.Table, err)
	}
	if len(parts) == 0 {
		return indexAbsent, "", nil
	}

	var differences []string
	expected := specIndexKeyParts(spec)
	if len(parts) != len(expected) {
		differences = append(differences, fmt.Sprintf("%d key parts, want %d", len(parts), len(expected)))
	}
	for _, part := range parts {
		wantUnique := part.nonUnique == 0
		if wantUnique != spec.Unique {
			differences = append(differences, fmt.Sprintf("unique=%t, want %t", wantUnique, spec.Unique))
			break
		}
	}
	for i, part := range parts {
		if part.seq != i+1 {
			differences = append(differences, fmt.Sprintf("key position %d has SEQ_IN_INDEX=%d", i+1, part.seq))
		}
		if i >= len(expected) {
			continue
		}
		if i < len(spec.Columns) {
			column := spec.Columns[i]
			if !part.column.Valid || !strings.EqualFold(part.column.String, column) {
				differences = append(differences, fmt.Sprintf("key %d column=%q, want %q", i+1, part.column.String, column))
			}
			wantPrefix := 0
			if spec.Prefixes != nil {
				wantPrefix = spec.Prefixes[column]
			}
			if wantPrefix > 0 {
				if !part.subPart.Valid || part.subPart.Int64 != int64(wantPrefix) {
					differences = append(differences, fmt.Sprintf("key %d prefix=%v, want %d", i+1, part.subPart.Int64, wantPrefix))
				}
			} else if part.subPart.Valid && part.subPart.Int64 != 0 {
				differences = append(differences, fmt.Sprintf("key %d has prefix %d, want none", i+1, part.subPart.Int64))
			}
			if hasExpressionColumn && part.expr.Valid && strings.TrimSpace(part.expr.String) != "" {
				differences = append(differences, fmt.Sprintf("key %d is an expression, want column %q", i+1, column))
			}
		} else {
			// A functional key part is reported with COLUMN_NAME NULL and its
			// expression in EXPRESSION on servers that expose the column.
			if !hasExpressionColumn {
				continue
			}
			if !part.expr.Valid || strings.TrimSpace(part.expr.String) == "" {
				differences = append(differences, fmt.Sprintf("key %d expression is missing", i+1))
			}
		}
	}
	if len(differences) > 0 {
		return indexMismatch, strings.Join(differences, "; "), nil
	}
	return indexMatches, "", nil
}

func checkDMIndexDefinition(db *gorm.DB, spec IndexSpec) (indexDefinitionState, string, error) {
	rows, err := nativeQueryContextDB(db, nil,
		`SELECT I.UNIQUENESS, C.COLUMN_POSITION, C.COLUMN_NAME
		 FROM ALL_INDEXES I JOIN ALL_IND_COLUMNS C
		   ON C.INDEX_OWNER = I.OWNER AND C.INDEX_NAME = I.INDEX_NAME
		 WHERE I.OWNER = SYS_CONTEXT('USERENV','CURRENT_SCHEMA')
		   AND I.TABLE_NAME = ? AND I.INDEX_NAME = ?
		 ORDER BY C.COLUMN_POSITION`,
		strings.ToUpper(spec.Table), strings.ToUpper(spec.Name))
	if err != nil {
		return indexAbsent, "", fmt.Errorf("read DM index %s on %s: %w", spec.Name, spec.Table, err)
	}
	defer rows.Close()
	var (
		uniqueness []string
		columns    []string
	)
	for rows.Next() {
		var kind string
		var position int
		var column sql.NullString
		if err := rows.Scan(&kind, &position, &column); err != nil {
			return indexAbsent, "", fmt.Errorf("scan DM index %s on %s: %w", spec.Name, spec.Table, err)
		}
		uniqueness = append(uniqueness, strings.ToUpper(strings.TrimSpace(kind)))
		columns = append(columns, strings.ToLower(column.String))
	}
	if err := rows.Err(); err != nil {
		return indexAbsent, "", fmt.Errorf("read DM index %s on %s: %w", spec.Name, spec.Table, err)
	}
	if len(uniqueness) == 0 {
		return indexAbsent, "", nil
	}
	var differences []string
	for _, kind := range uniqueness {
		if (kind == "UNIQUE") != spec.Unique {
			differences = append(differences, fmt.Sprintf("uniqueness=%s, want unique=%t", kind, spec.Unique))
			break
		}
	}
	// ALL_IND_COLUMNS does not carry an expression key text. Plain columns are
	// still compared exactly; expression-bearing keys verify their leading
	// columns and uniqueness here, and the named index is not accepted as a
	// different plain index.
	if len(columns) < len(spec.Columns) {
		differences = append(differences, fmt.Sprintf("%d key columns, want at least %d", len(columns), len(spec.Columns)))
	} else if len(spec.Expressions) == 0 && len(columns) != len(spec.Columns) {
		differences = append(differences, fmt.Sprintf("%d key columns, want %d", len(columns), len(spec.Columns)))
	}
	for i := 0; i < len(spec.Columns) && i < len(columns); i++ {
		if columns[i] != strings.ToLower(spec.Columns[i]) {
			differences = append(differences, fmt.Sprintf("key %d column=%q, want %q", i+1, columns[i], spec.Columns[i]))
		}
	}
	if len(differences) > 0 {
		return indexMismatch, strings.Join(differences, "; "), nil
	}
	return indexMatches, "", nil
}

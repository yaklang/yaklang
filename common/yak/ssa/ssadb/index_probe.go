package ssadb

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/yaklang/gorm"
)

// indexProbe is one stored index: normalized key parts and two flags.
type indexProbe struct {
	Unique bool
	Usable bool
	Parts  []string
}

// errIndexDefinitionUnsupported marks a catalog that cannot report a definition.
var errIndexDefinitionUnsupported = errors.New("index definition is not exposed by this dialect")

// probeTableIndexes reads every index on table for the current dialect.
func probeTableIndexes(db *gorm.DB, table string) (map[string]indexProbe, error) {
	if db == nil || db.Dialect() == nil {
		return nil, fmt.Errorf("read %s indexes: nil database", table)
	}
	switch dialectOf(db) {
	case sqlDialectSQLite:
		return probeSQLiteIndexes(db, table)
	case sqlDialectPostgres:
		return probePostgresIndexes(db, table)
	case sqlDialectMySQL:
		return probeMySQLIndexes(db, table)
	default:
		return nil, errIndexDefinitionUnsupported
	}
}

// probeSQLiteIndexes joins each index with its statement: pragma_index_info
// reports an expression part as NULL.
func probeSQLiteIndexes(db *gorm.DB, table string) (map[string]indexProbe, error) {
	rows, err := nativeQueryContextDB(db, nil,
		`SELECT l.name, l."unique", l.partial, COALESCE(m.sql, '')
		 FROM pragma_index_list(`+sqlString(table)+`) AS l
		 LEFT JOIN sqlite_master AS m ON m.type = 'index' AND m.name = l.name`)
	if err != nil {
		return nil, fmt.Errorf("read %s indexes: %w", table, err)
	}
	defer rows.Close()
	probes := map[string]indexProbe{}
	for rows.Next() {
		var name, definition string
		var unique, partial int
		if err := rows.Scan(&name, &unique, &partial, &definition); err != nil {
			return nil, fmt.Errorf("read %s indexes: %w", table, err)
		}
		if definition == "" {
			// An implicit index has no statement and no name this store asks for.
			continue
		}
		probes[name] = indexProbe{
			Unique: unique != 0, Usable: partial == 0,
			Parts: normalizeKeyParts(parseIndexKeyList(definition)),
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read %s indexes: %w", table, err)
	}
	return probes, nil
}

// probePostgresIndexes compares the statement pg_get_indexdef returns.
func probePostgresIndexes(db *gorm.DB, table string) (map[string]indexProbe, error) {
	rows, err := nativeQueryContextDB(db, nil, `
SELECT i.relname, x.indisunique, x.indpred IS NOT NULL,
       x.indisvalid AND x.indisready AND x.indnatts = x.indnkeyatts,
       COALESCE(pg_get_indexdef(x.indexrelid), '')
FROM pg_index x
JOIN pg_class i ON i.oid = x.indexrelid
JOIN pg_class t ON t.oid = x.indrelid
WHERE t.oid = to_regclass(?)`, table)
	if err != nil {
		return nil, fmt.Errorf("read %s indexes: %w", table, err)
	}
	defer rows.Close()
	probes := map[string]indexProbe{}
	for rows.Next() {
		var name, definition string
		var unique, partial, valid bool
		if err := rows.Scan(&name, &unique, &partial, &valid, &definition); err != nil {
			return nil, fmt.Errorf("read %s indexes: %w", table, err)
		}
		probes[name] = indexProbe{
			Unique: unique, Usable: valid && !partial,
			Parts: normalizeKeyParts(parseIndexKeyList(definition)),
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read %s indexes: %w", table, err)
	}
	return probes, nil
}

// probeMySQLIndexes reads parts, prefix lengths and expressions from STATISTICS.
func probeMySQLIndexes(db *gorm.DB, table string) (map[string]indexProbe, error) {
	const columns = `SELECT INDEX_NAME, NON_UNIQUE, COLUMN_NAME, %s, SUB_PART
FROM information_schema.STATISTICS
WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?
ORDER BY INDEX_NAME, SEQ_IN_INDEX`
	rows, err := nativeQueryContextDB(db, nil, fmt.Sprintf(columns, "EXPRESSION"), table)
	if err != nil {
		// MySQL 5.7 has no EXPRESSION column; every part there is a plain column.
		if !mysqlUnknownColumnError(err) {
			return nil, fmt.Errorf("read %s indexes: %w", table, err)
		}
		if rows, err = nativeQueryContextDB(db, nil, fmt.Sprintf(columns, "NULL"), table); err != nil {
			return nil, fmt.Errorf("read %s indexes: %w", table, err)
		}
	}
	defer rows.Close()
	probes := map[string]indexProbe{}
	for rows.Next() {
		var name string
		var nonUnique int
		var column, expression sql.NullString
		var subPart sql.NullInt64
		if err := rows.Scan(&name, &nonUnique, &column, &expression, &subPart); err != nil {
			return nil, fmt.Errorf("read %s indexes: %w", table, err)
		}
		probe := probes[name]
		probe.Unique, probe.Usable = nonUnique == 0, true
		part := column.String
		if expression.Valid && expression.String != "" {
			part = expression.String
		} else if subPart.Valid && subPart.Int64 > 0 {
			part = fmt.Sprintf("%s(%d)", part, subPart.Int64)
		}
		probe.Parts = append(probe.Parts, normalizeKeyPart(part))
		probes[name] = probe
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read %s indexes: %w", table, err)
	}
	return probes, nil
}

func mysqlUnknownColumnError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "unknown column") || strings.Contains(message, "1054")
}

// hasNamedIndex asks the dialect whether an index exists.
func hasNamedIndex(db *gorm.DB, table, index string) bool {
	if db == nil || db.Dialect() == nil {
		return false
	}
	return db.New().Dialect().HasIndex(table, index)
}

// parseIndexKeyList returns the top-level key parts of a CREATE INDEX statement.
func parseIndexKeyList(definition string) []string {
	start := strings.Index(definition, "(")
	if start < 0 {
		return nil
	}
	var parts []string
	depth, last := 0, start+1
	quote := byte(0)
	for i := start; i < len(definition); i++ {
		ch := definition[i]
		switch {
		case quote != 0:
			if ch == quote {
				quote = 0
			}
		case ch == '\'' || ch == '"' || ch == '`':
			quote = ch
		case ch == '(':
			depth++
		case ch == ')':
			if depth--; depth == 0 {
				return append(parts, strings.TrimSpace(definition[last:i]))
			}
		case ch == ',' && depth == 1:
			parts = append(parts, strings.TrimSpace(definition[last:i]))
			last = i + 1
		}
	}
	return parts
}

// pgCastPattern removes a PostgreSQL cast suffix such as `::text`, and
// mysqlCharsetPattern a MySQL charset introducer such as `_utf8mb4'`.
var (
	pgCastPattern       = regexp.MustCompile(`::[a-z_]+(\([0-9,]+\))?(\s+[a-z_]+)*`)
	mysqlCharsetPattern = regexp.MustCompile(`_[a-z0-9]+'`)
)

// normalizeKeyPart folds the dialect spelling of one part into a comparable
// form: COALESCE("v", ”), COALESCE(v, ”::text) and coalesce(`v`,”) all
// become coalesce(v,”).
func normalizeKeyPart(part string) string {
	lowered := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\n', '\r', '"', '`', '[', ']':
			return -1
		}
		return r
	}, strings.ToLower(part))
	return pgCastPattern.ReplaceAllString(mysqlCharsetPattern.ReplaceAllString(lowered, "'"), "")
}

func normalizeKeyParts(parts []string) []string {
	normalized := make([]string, 0, len(parts))
	for _, part := range parts {
		normalized = append(normalized, normalizeKeyPart(part))
	}
	return normalized
}

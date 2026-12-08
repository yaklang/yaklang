package ssadb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/yaklang/gorm"
)

// IndexSpec describes one index in dialect-neutral terms. Callers describe
// intent (columns, optional expression, uniqueness, predicate) and EnsureIndex
// renders the SQL the active database accepts.
type IndexSpec struct {
	Name        string
	Table       string
	Columns     []string
	Expressions []string
	Unique      bool
	Where       string
	// Prefixes bounds a column's key length on MySQL. GORM maps an untagged
	// string to VARCHAR(255) on MySQL, and three of them plus the COALESCE
	// expression in the offsets index exceed the 3072-byte InnoDB key limit.
	Prefixes map[string]int
}

// BuildIndexDDL renders the CREATE INDEX statement for db.
func (s IndexSpec) BuildIndexDDL(db *gorm.DB) (string, error) {
	if s.Name == "" {
		return "", fmt.Errorf("index name is required")
	}
	if s.Table == "" {
		return "", fmt.Errorf("index table is required")
	}

	kind := dialectOf(db)
	parts, err := s.buildIndexKeyParts(db)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	b.WriteString("CREATE ")
	if s.Unique {
		b.WriteString("UNIQUE ")
	}
	b.WriteString("INDEX ")
	if supportsIfNotExists(kind) {
		b.WriteString("IF NOT EXISTS ")
	}
	b.WriteString(QuoteIdent(db, s.Name))
	b.WriteString(" ON ")
	b.WriteString(QuoteIdent(db, s.Table))
	b.WriteString(" (")
	b.WriteString(strings.Join(parts, ", "))
	b.WriteString(")")

	if s.Where != "" && supportsPartialIndex(kind) {
		b.WriteString(" WHERE ")
		b.WriteString(s.Where)
	}
	return b.String(), nil
}

// BuildMySQLReplaceIndexDDL renders a single ALTER TABLE that drops oldIndex and
// adds this index under the same statement. MySQL applies an ALTER TABLE
// atomically: if the new index cannot be built, the old one stays in place.
// Callers must not split this into a separate DROP followed by a CREATE.
func (s IndexSpec) BuildMySQLReplaceIndexDDL(db *gorm.DB, oldIndex string) (string, error) {
	if dialectOf(db) != sqlDialectMySQL {
		return "", fmt.Errorf("atomic index replacement needs MySQL, got %s", dialectOf(db))
	}
	if s.Name == "" || s.Table == "" || oldIndex == "" {
		return "", fmt.Errorf("index replacement needs a table, an index name and the old index name")
	}
	parts, err := s.buildIndexKeyParts(db)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("ALTER TABLE ")
	b.WriteString(QuoteIdent(db, s.Table))
	b.WriteString(" DROP INDEX ")
	b.WriteString(QuoteIdent(db, oldIndex))
	b.WriteString(", ADD ")
	if s.Unique {
		b.WriteString("UNIQUE ")
	}
	b.WriteString("INDEX ")
	b.WriteString(QuoteIdent(db, s.Name))
	b.WriteString(" (")
	b.WriteString(strings.Join(parts, ", "))
	b.WriteString(")")
	return b.String(), nil
}

// buildIndexKeyParts renders the key list shared by CREATE INDEX and the MySQL
// ALTER TABLE ... ADD INDEX form.
func (s IndexSpec) buildIndexKeyParts(db *gorm.DB) ([]string, error) {
	kind := dialectOf(db)
	var parts []string
	for _, column := range s.Columns {
		if column == "" {
			return nil, fmt.Errorf("index %s has an empty column", s.Name)
		}
		part := QuoteIdent(db, column)
		if kind == sqlDialectMySQL {
			if prefix := s.Prefixes[column]; prefix > 0 {
				part += fmt.Sprintf("(%d)", prefix)
			}
		}
		parts = append(parts, part)
	}
	for _, expression := range s.Expressions {
		if expression == "" {
			return nil, fmt.Errorf("index %s has an empty expression", s.Name)
		}
		if !supportsExpressionIndex(kind) {
			return nil, fmt.Errorf("dialect %s does not support expression index %s", kind, s.Name)
		}
		if kind == sqlDialectMySQL {
			// MySQL functional key parts need one pair of parentheses around
			// the expression; the caller adds the outer key-list pair.
			parts = append(parts, "("+expression+")")
			continue
		}
		parts = append(parts, expression)
	}
	if len(parts) == 0 {
		return nil, fmt.Errorf("index %s has no columns", s.Name)
	}
	return parts, nil
}

// EnsureIndex creates spec when an index of that name does not exist. It
// intentionally leaves duplicate-key failures to the caller: SSA index
// maintenance logs the failure instead of deleting rows.
func EnsureIndex(db *gorm.DB, spec IndexSpec) error {
	if db == nil {
		return fmt.Errorf("nil database")
	}
	if !db.HasTable(spec.Table) {
		// A partially migrated or legacy database may not carry every IR
		// table. There is nothing to index yet, and HasIndex would log a
		// missing-table error for a condition the caller already tolerates.
		return nil
	}
	if hasNamedIndex(db, spec.Table, spec.Name) {
		return nil
	}
	ddl, err := spec.BuildIndexDDL(db)
	if err != nil {
		return err
	}
	if err := nativeExec(db, ddl); err != nil {
		return fmt.Errorf("create index %s on %s: %w", spec.Name, spec.Table, err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Index catalog probe
//
// Every dialect publishes a different catalog shape. probeTableIndexes is the
// only place that reads them; the migration pipeline above it compares the
// uniform indexProbe values and never issues a catalog query itself.
// ---------------------------------------------------------------------------

// indexProbe is one stored index, read back in a shape every dialect can
// produce. Parts are normalized key parts in key order; for a plain column the
// part is the column name, for an expression it is the rendered expression.
type indexProbe struct {
	Name       string
	Definition string
	Unique     bool
	// Partial marks a filtered index. ON CONFLICT and MySQL's unique key both
	// need the whole table, so a partial index never satisfies a spec.
	Partial bool
	// Valid is false for an index that cannot serve as a conflict target:
	// invalid or not-ready on PostgreSQL, or carrying INCLUDE columns.
	Valid bool
	Parts []string
}

// errIndexDefinitionUnsupported marks dialects whose catalog cannot report an
// index definition here. It is distinct from a catalog read failure: callers
// may fall back to a name-existence check only for this sentinel.
var errIndexDefinitionUnsupported = errors.New("index definition is not exposed by this dialect")

// probeTableIndexes reads every index on table.
func probeTableIndexes(db *gorm.DB, table string) ([]indexProbe, error) {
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
		// DM keeps its own installer and cannot report a portable definition.
		return nil, errIndexDefinitionUnsupported
	}
}

func probeSQLiteIndexes(db *gorm.DB, table string) ([]indexProbe, error) {
	rows, err := nativeQueryContextDB(db, nil,
		`SELECT name, "unique", partial FROM pragma_index_list(`+sqlString(table)+`)`)
	if err != nil {
		return nil, fmt.Errorf("read %s indexes: %w", table, err)
	}
	type sqliteIndex struct {
		name    string
		unique  bool
		partial bool
	}
	var indexes []sqliteIndex
	for rows.Next() {
		var name string
		var unique, partial int
		if err := rows.Scan(&name, &unique, &partial); err != nil {
			rows.Close()
			return nil, fmt.Errorf("read %s indexes: %w", table, err)
		}
		indexes = append(indexes, sqliteIndex{name: name, unique: unique != 0, partial: partial != 0})
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, fmt.Errorf("read %s indexes: %w", table, err)
	}

	// sqlite_master keeps the statement that created the index, which is the
	// only place an expression key part survives: pragma_index_info returns a
	// NULL name for it.
	definitions := map[string]string{}
	definitionRows, err := nativeQueryContextDB(db, nil,
		`SELECT name, COALESCE(sql, '') FROM sqlite_master WHERE type = 'index' AND tbl_name = ?`, table)
	if err != nil {
		return nil, fmt.Errorf("read %s index definitions: %w", table, err)
	}
	for definitionRows.Next() {
		var name, definition string
		if err := definitionRows.Scan(&name, &definition); err != nil {
			definitionRows.Close()
			return nil, fmt.Errorf("read %s index definitions: %w", table, err)
		}
		definitions[name] = definition
	}
	err = definitionRows.Err()
	definitionRows.Close()
	if err != nil {
		return nil, fmt.Errorf("read %s index definitions: %w", table, err)
	}

	probes := make([]indexProbe, 0, len(indexes))
	for _, index := range indexes {
		probe := indexProbe{
			Name:    index.name,
			Unique:  index.unique,
			Partial: index.partial,
			Valid:   true,
		}
		if definition := definitions[index.name]; definition != "" {
			probe.Definition = definition
			probe.Parts = normalizeKeyParts(parseIndexKeyList(definition))
		} else {
			// An implicit index (UNIQUE or PRIMARY KEY on the table) has no
			// statement of its own; its key parts still come from the catalog.
			parts, err := sqliteIndexInfoParts(db, index.name)
			if err != nil {
				return nil, err
			}
			probe.Definition = strings.Join(parts, ",")
			probe.Parts = normalizeKeyParts(parts)
		}
		probes = append(probes, probe)
	}
	return probes, nil
}

func sqliteIndexInfoParts(db *gorm.DB, index string) ([]string, error) {
	rows, err := nativeQueryContextDB(db, nil,
		`SELECT name FROM pragma_index_info(`+sqlString(index)+`) ORDER BY seqno`)
	if err != nil {
		return nil, fmt.Errorf("read index %s key parts: %w", index, err)
	}
	defer rows.Close()
	var parts []string
	for rows.Next() {
		var name sql.NullString
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("read index %s key parts: %w", index, err)
		}
		if !name.Valid {
			// An expression key part is invisible here; only an index without
			// a stored statement can hit this, and such an index cannot have
			// one.
			return nil, fmt.Errorf("read index %s key parts: expression key part without a stored definition", index)
		}
		parts = append(parts, name.String)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read index %s key parts: %w", index, err)
	}
	return parts, nil
}

func probePostgresIndexes(db *gorm.DB, table string) ([]indexProbe, error) {
	// pg_get_indexdef(oid, n, true) renders one key part, so an expression part
	// is compared as the database stores it instead of being re-parsed here.
	// string_agg keeps the key order without a second query per index.
	rows, err := nativeQueryContextDB(db, nil, `
SELECT i.relname,
       x.indisunique,
       x.indpred IS NOT NULL,
       x.indisvalid AND x.indisready AND x.indnatts = x.indnkeyatts,
       COALESCE((SELECT string_agg(pg_get_indexdef(x.indexrelid, k, true), E'\x01' ORDER BY k)
                 FROM generate_series(1, x.indnkeyatts) AS k), '')
FROM pg_index x
JOIN pg_class i ON i.oid = x.indexrelid
JOIN pg_class t ON t.oid = x.indrelid
WHERE t.oid = to_regclass(?)`, table)
	if err != nil {
		return nil, fmt.Errorf("read %s indexes: %w", table, err)
	}
	defer rows.Close()
	var probes []indexProbe
	for rows.Next() {
		var name, parts string
		var unique, partial, valid bool
		if err := rows.Scan(&name, &unique, &partial, &valid, &parts); err != nil {
			return nil, fmt.Errorf("read %s indexes: %w", table, err)
		}
		raw := []string{}
		if parts != "" {
			raw = strings.Split(parts, "\x01")
		}
		probes = append(probes, indexProbe{
			Name:       name,
			Definition: strings.Join(raw, ","),
			Unique:     unique,
			Partial:    partial,
			Valid:      valid,
			Parts:      normalizeKeyParts(raw),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read %s indexes: %w", table, err)
	}
	return probes, nil
}

func probeMySQLIndexes(db *gorm.DB, table string) ([]indexProbe, error) {
	const withExpression = `SELECT INDEX_NAME, NON_UNIQUE, COLUMN_NAME, EXPRESSION, SUB_PART
FROM information_schema.STATISTICS
WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?
ORDER BY INDEX_NAME, SEQ_IN_INDEX`
	const withoutExpression = `SELECT INDEX_NAME, NON_UNIQUE, COLUMN_NAME, NULL, SUB_PART
FROM information_schema.STATISTICS
WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?
ORDER BY INDEX_NAME, SEQ_IN_INDEX`
	rows, err := nativeQueryContextDB(db, nil, withExpression, table)
	if err != nil {
		// MySQL 5.7 has no functional key parts and therefore no EXPRESSION
		// column. Every part there is a plain column, so the older shape still
		// describes the index completely.
		if !mysqlUnknownColumnError(err) {
			return nil, fmt.Errorf("read %s indexes: %w", table, err)
		}
		rows, err = nativeQueryContextDB(db, nil, withoutExpression, table)
		if err != nil {
			return nil, fmt.Errorf("read %s indexes: %w", table, err)
		}
	}
	defer rows.Close()
	var order []string
	byName := map[string]*indexProbe{}
	for rows.Next() {
		var name string
		var nonUnique int
		var column, expression sql.NullString
		var subPart sql.NullInt64
		if err := rows.Scan(&name, &nonUnique, &column, &expression, &subPart); err != nil {
			return nil, fmt.Errorf("read %s indexes: %w", table, err)
		}
		probe := byName[name]
		if probe == nil {
			probe = &indexProbe{Name: name, Unique: nonUnique == 0, Valid: true}
			byName[name] = probe
			order = append(order, name)
		}
		part := column.String
		if expression.Valid && expression.String != "" {
			part = expression.String
		} else if subPart.Valid && subPart.Int64 > 0 {
			part = fmt.Sprintf("%s(%d)", part, subPart.Int64)
		}
		probe.Parts = append(probe.Parts, normalizeKeyPart(part))
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read %s indexes: %w", table, err)
	}
	probes := make([]indexProbe, 0, len(order))
	for _, name := range order {
		probe := byName[name]
		probe.Definition = strings.Join(probe.Parts, ",")
		probes = append(probes, *probe)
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

func findIndexProbe(probes []indexProbe, name string) (indexProbe, bool) {
	for _, probe := range probes {
		if probe.Name == name {
			return probe, true
		}
	}
	return indexProbe{}, false
}

// hasNamedIndex asks the dialect whether an index exists. db.New() clears a
// program_name row scope while keeping the current connection.
func hasNamedIndex(db *gorm.DB, table, index string) bool {
	if db == nil || db.Dialect() == nil {
		return false
	}
	return db.New().Dialect().HasIndex(table, index)
}

// lookupNamedIndexDefinition returns the stored key list of one index. A
// confirmed absence (found=false, err=nil) is distinct from a catalog read
// failure (err!=nil): a restore or recreate decision based on an unknown state
// can overwrite data.
func lookupNamedIndexDefinition(db *gorm.DB, table, index string) (string, bool, error) {
	probes, err := probeTableIndexes(db, table)
	if err != nil {
		return "", false, err
	}
	probe, ok := findIndexProbe(probes, index)
	if !ok {
		return "", false, nil
	}
	return probe.Definition, true, nil
}

// namedIndexDefinition keeps the historical (definition, found) shape for
// callers that only inspect an existing index.
func namedIndexDefinition(db *gorm.DB, table, index string) (string, bool) {
	definition, found, _ := lookupNamedIndexDefinition(db, table, index)
	return definition, found
}

// parseIndexKeyList returns the top-level key parts of a CREATE INDEX
// statement. Quoted identifiers, string literals and nested function calls are
// kept intact; the first parenthesized group is the key list.
func parseIndexKeyList(definition string) []string {
	open := strings.Index(definition, "(")
	if open < 0 {
		return nil
	}
	var parts []string
	var current strings.Builder
	quote := byte(0)
	depth := 0
	for i := open; i < len(definition); i++ {
		ch := definition[i]
		if quote != 0 {
			current.WriteByte(ch)
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"', '`':
			quote = ch
			current.WriteByte(ch)
		case '(':
			depth++
			if depth > 1 {
				current.WriteByte(ch)
			}
		case ')':
			depth--
			if depth == 0 {
				if part := strings.TrimSpace(current.String()); part != "" {
					parts = append(parts, part)
				}
				return parts
			}
			current.WriteByte(ch)
		case ',':
			if depth == 1 {
				parts = append(parts, strings.TrimSpace(current.String()))
				current.Reset()
				continue
			}
			current.WriteByte(ch)
		default:
			current.WriteByte(ch)
		}
	}
	return parts
}

func normalizeKeyParts(parts []string) []string {
	normalized := make([]string, 0, len(parts))
	for _, part := range parts {
		normalized = append(normalized, normalizeKeyPart(part))
	}
	return normalized
}

// normalizeKeyPart folds the dialect-specific spelling of one key part into a
// comparable form: case, quoting, whitespace, PostgreSQL casts and MySQL prefix
// lengths are removed. `COALESCE("variable_name", ”)` on SQLite,
// `COALESCE(variable_name, ”::text)` on PostgreSQL and
// `coalesce(`variable_name`,_utf8mb4”)` on MySQL all normalize to
// `coalesce(variable_name,”)`.
func normalizeKeyPart(part string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(part) {
		switch r {
		case ' ', '\t', '\n', '\r', '"', '`', '[', ']':
			continue
		default:
			b.WriteRune(r)
		}
	}
	return stripCasts(b.String())
}

func stripCasts(part string) string {
	for {
		index := strings.Index(part, "::")
		if index < 0 {
			return part
		}
		end := index + 2
		for end < len(part) && isCastRune(part[end]) {
			end++
		}
		if end < len(part) && part[end] == '(' {
			depth := 0
			for ; end < len(part); end++ {
				if part[end] == '(' {
					depth++
				} else if part[end] == ')' {
					depth--
					if depth == 0 {
						end++
						break
					}
				}
			}
		}
		for end < len(part) && part[end] == ' ' {
			next := end + 1
			for next < len(part) && isCastRune(part[next]) {
				next++
			}
			if next == end+1 {
				break
			}
			end = next
		}
		part = part[:index] + part[end:]
	}
}

func isCastRune(ch byte) bool {
	return ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '_'
}

// ---------------------------------------------------------------------------
// Unique index migration
//
// One pipeline serves every uniqueness invariant this store owns: probe the
// catalog, decide whether the stored index already qualifies, choose the
// dialect-appropriate strategy, verify before publishing and after publishing,
// and report the failure with an accurate data-state description.
// ---------------------------------------------------------------------------

// DuplicatePolicy states what a migration may do with rows the new key rejects.
type DuplicatePolicy int

const (
	// DuplicatesMergeNewest merges inside the transaction that installs the
	// key: the newest row (MAX(id)) of a duplicate group survives. A type table
	// needs this shape, because a repeated flush appended a newer body instead
	// of updating the existing row.
	DuplicatesMergeNewest DuplicatePolicy = iota
	// DuplicatesMergeOldest merges inside the same transaction but keeps the
	// smallest id. An offset lookup returns every kept column, and the first
	// row of a duplicate group is the one earlier readers already referenced.
	DuplicatesMergeOldest
	// DuplicatesManual never deletes a row. On MySQL the key is added next to
	// the old index under a free name; a build that fails on duplicates reports
	// a manual-migration error and changes nothing.
	DuplicatesManual
)

// KeyPart is one expected key part of a uniqueness invariant.
type KeyPart struct {
	// Column matches a plain column part after normalization.
	Column string
	// Contains matches an expression part by substring. The dialects render the
	// same expression differently (`''::text`, `_utf8mb4''`), so an expression
	// is matched by its function call rather than by its full text.
	Contains string
}

// UniqueIndexSpec is one uniqueness invariant plus the policy for reaching it.
// The probe, the strategy selection, the MySQL shadow-copy bookkeeping and the
// error semantics live in this file; a caller only supplies the difference.
type UniqueIndexSpec struct {
	IndexSpec
	// Expected lists the key parts that make a stored index satisfy the
	// invariant, in order. It defaults to one plain part per Column.
	Expected []KeyPart
	// Duplicates chooses the merge policy.
	Duplicates DuplicatePolicy
	// MergeWithoutLegacy merges before creating a key on a table that carries
	// no index of this name at all. It stays off for a table whose duplicate
	// rows may come from a write bug rather than from a legacy key: such rows
	// are kept and the CREATE INDEX error is reported.
	MergeWithoutLegacy bool
	// MergeFilter limits duplicate detection to the rows the normalized key can
	// newly reject, e.g. `variable_name IS NULL OR variable_name = ''`.
	MergeFilter string
	// Stage and Backup name the MySQL shadow-copy tables. The shadow strategy
	// is available only when both are set.
	Stage, Backup string
	// Label names the invariant in log lines.
	Label string
	// ManualSentinel wraps every error that needs an operator decision.
	ManualSentinel error
	// BeforeCreate fails the build on purpose. Tests use it; production leaves
	// it nil.
	BeforeCreate func() error
	// VerifyPublished re-reads the published index. Tests replace it to
	// simulate a catalog outage at the publish boundary.
	VerifyPublished func(*gorm.DB, string, string) (string, bool, error)
}

// ensureUniqueIndex runs the migration for spec and reports how many duplicate
// rows it merged. Behavior and error semantics:
//
//   - A qualifying index is a no-op, including the cleanup of a shadow copy
//     left behind by an interrupted MySQL swap.
//   - SQLite and PostgreSQL merge and rebuild inside one transaction; a
//     failure rolls rows and index back together.
//   - MySQL never merges outside a swap it can verify: an index with no
//     duplicate rows is replaced by one atomic ALTER TABLE, a legacy table with
//     duplicates is copied into a shadow table and swapped in by RENAME TABLE,
//     and a spec that forbids merging adds the key next to the old index.
//   - A failure always reports which of those data states the caller is in.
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
		// The dialect cannot report a definition. Its own installer owns the
		// key and has already validated it, so only a name check is available.
		if hasNamedIndex(db, spec.Table, spec.Name) {
			return 0, nil
		}
		return spec.createIndex(db)
	}
	if err != nil {
		return 0, fmt.Errorf("ensure unique key %s(%s): read index catalog: %w", spec.Table, spec.keyColumns(), err)
	}
	if probe, ok := findIndexProbe(probes, spec.Name); ok {
		if spec.satisfiedByProbe(probe) {
			spec.cleanupUpgradeTables(db)
			return 0, nil
		}
		return spec.replaceIndex(db, probe)
	}
	return spec.createIndex(db)
}

// createIndex installs the key on a table that has no index of this name.
func (s UniqueIndexSpec) createIndex(db *gorm.DB) (int64, error) {
	if dialectOf(db) == sqlDialectMySQL {
		// MySQL commits DDL implicitly, so a create never merges: it adds the
		// key and reports the rows that block it.
		return s.addMySQLIndex(db)
	}
	if s.MergeWithoutLegacy {
		// No legacy index to drop; the transaction still merges the rows the
		// new key would reject before it creates the index.
		return s.rebuildInTransaction(db)
	}
	if err := EnsureIndex(db, s.IndexSpec); err != nil {
		return 0, fmt.Errorf("create %s: %w (existing rows are kept)", s.Name, err)
	}
	return 0, nil
}

// replaceIndex replaces an existing index that does not satisfy the invariant.
func (s UniqueIndexSpec) replaceIndex(db *gorm.DB, legacy indexProbe) (int64, error) {
	switch dialectOf(db) {
	case sqlDialectMySQL:
		if s.Duplicates == DuplicatesManual {
			// MySQL commits DDL implicitly, so a merge committed before the
			// key is built cannot be undone. Keep every row and the old index.
			return s.addMySQLIndex(db)
		}
		duplicates, err := s.countDuplicates(db)
		if err != nil {
			return 0, fmt.Errorf("upgrade %s: probe duplicate rows: %w", s.Name, err)
		}
		if duplicates == 0 {
			return 0, s.replaceMySQLIndexAtomically(db, legacy)
		}
		if s.Stage == "" || s.Backup == "" {
			return 0, s.manualError(db, fmt.Errorf("upgrade %s: %d duplicate rows need a merge, but this key has no shadow-copy strategy", s.Name, duplicates))
		}
		return s.swapMySQLShadowTable(db, duplicates)
	case sqlDialectSQLite, sqlDialectPostgres:
		return s.rebuildInTransaction(db)
	default:
		return 0, nil
	}
}

// rebuildInTransaction merges the rows the new key would reject and replaces
// the index inside one transaction, so a failure restores rows and index
// together. SQLite and PostgreSQL both roll DDL back with the transaction.
func (s UniqueIndexSpec) rebuildInTransaction(db *gorm.DB) (int64, error) {
	var before, merged int64
	err := db.Transaction(func(tx *gorm.DB) error {
		// Another opener may have installed the key between the caller's probe
		// and this transaction. Re-check under the transaction before deleting
		// anything.
		probes, err := probeTableIndexes(tx, s.Table)
		if err != nil {
			return fmt.Errorf("read index catalog: %w", err)
		}
		if probe, ok := findIndexProbe(probes, s.Name); ok && s.satisfiedByProbe(probe) {
			return nil
		}
		if hasNamedIndex(tx, s.Table, s.Name) {
			// The name is taken on this table but the key does not qualify
			// (non-unique, partial, extra columns). CREATE INDEX IF NOT EXISTS
			// would silently keep it.
			if err := dropIndex(tx, s.Table, s.Name); err != nil {
				return fmt.Errorf("drop unqualified index %s: %w", s.Name, err)
			}
		}
		if before, err = s.countRows(tx); err != nil {
			return err
		}
		if merged, err = s.mergeDuplicates(tx); err != nil {
			return err
		}
		if s.BeforeCreate != nil {
			if err := s.BeforeCreate(); err != nil {
				return err
			}
		}
		ddl, err := s.IndexSpec.BuildIndexDDL(tx)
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
		probe, ok := findIndexProbe(probes, s.Name)
		if !ok || !s.satisfiedByProbe(probe) {
			return fmt.Errorf("index %s is absent after CREATE INDEX", s.Name)
		}
		return nil
	})
	if err != nil {
		// Another process may have installed the key between our probe and
		// CREATE INDEX. Trust the committed catalog, not the statement.
		if _, ok, checkErr := s.findSatisfyingIndex(db); checkErr == nil && ok {
			return merged, nil
		}
		return merged, fmt.Errorf("upgrade %s: %w (rolled back: legacy index and every row are kept)", s.Name, err)
	}
	s.logMerged(merged, before, before-merged)
	return merged, nil
}

// addMySQLIndex adds the key without touching an existing index or any row.
// MySQL commits DDL implicitly, so this is the only safe strategy when the spec
// forbids merging.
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
	spec.Name = name
	spec.Unique = true
	ddl, err := spec.BuildIndexDDL(db)
	if err != nil {
		return 0, err
	}
	if err := nativeExec(db, ddl); err != nil {
		if _, ok, checkErr := s.findSatisfyingIndex(db); checkErr == nil && ok {
			// A concurrent opener won the race between our probe and CREATE
			// INDEX. The statement removed nothing.
			return 0, nil
		}
		return 0, s.manualError(db, fmt.Errorf("create the unique key on %s (%s) failed: %w", s.Table, s.keyColumns(), err))
	}
	if err := s.verifyPublished(db, "index "+name+" was created"); err != nil {
		return 0, err
	}
	return 0, nil
}

// replaceMySQLIndexAtomically replaces a legacy index when no row would be
// rejected: one ALTER TABLE drops the old index and adds the new one, and MySQL
// keeps the old index when the new one cannot be built.
func (s UniqueIndexSpec) replaceMySQLIndexAtomically(db *gorm.DB, legacy indexProbe) error {
	log.Infof("[unique-constraint] upgrading %s with one atomic ALTER TABLE", s.Name)
	ddl, err := s.IndexSpec.BuildMySQLReplaceIndexDDL(db, legacy.Name)
	if err != nil {
		return fmt.Errorf("upgrade %s: render replacement: %w", s.Name, err)
	}
	if err := nativeExec(db, ddl); err != nil {
		return fmt.Errorf("upgrade %s atomically: %w (legacy index and every row are kept)", s.Name, err)
	}
	return s.verifyPublished(db, "the index was replaced")
}

// swapMySQLShadowTable upgrades a legacy table that holds rows the new key
// rejects. The original table is never modified: the kept rows are copied into
// a shadow table that already carries the new index, verified, and swapped in
// by one atomic RENAME TABLE. The original table stays as a backup until the
// published index is re-read from the catalog.
func (s UniqueIndexSpec) swapMySQLShadowTable(db *gorm.DB, probed int64) (merged int64, err error) {
	common, ok := db.CommonDB().(*sql.DB)
	if !ok || common == nil {
		return 0, fmt.Errorf("upgrade %s: MySQL needs a *sql.DB handle", s.Name)
	}
	ctx := context.Background()
	conn, err := common.Conn(ctx)
	if err != nil {
		return 0, fmt.Errorf("upgrade %s: acquire connection: %w", s.Name, err)
	}
	defer conn.Close()

	table := QuoteIdent(db, s.Table)
	stage := QuoteIdent(db, s.Stage)
	backup := QuoteIdent(db, s.Backup)

	for _, name := range []string{s.Stage, s.Backup} {
		exists, err := mysqlTableExists(ctx, conn, name)
		if err != nil {
			return 0, fmt.Errorf("upgrade %s: inspect leftover tables: %w", s.Name, err)
		}
		if exists {
			return 0, fmt.Errorf("upgrade %s: leftover table %s must be inspected and dropped first", s.Name, name)
		}
	}

	// CREATE TABLE ... LIKE copies indexes, not triggers or foreign keys. This
	// store creates neither, but refusing beats losing one silently.
	var dependent, triggers int64
	if err := conn.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM information_schema.REFERENTIAL_CONSTRAINTS WHERE CONSTRAINT_SCHEMA = DATABASE() AND (TABLE_NAME = ? OR REFERENCED_TABLE_NAME = ?)",
		s.Table, s.Table).Scan(&dependent); err != nil {
		return 0, fmt.Errorf("upgrade %s: inspect foreign keys: %w", s.Name, err)
	}
	if err := conn.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA = DATABASE() AND EVENT_OBJECT_TABLE = ?",
		s.Table).Scan(&triggers); err != nil {
		return 0, fmt.Errorf("upgrade %s: inspect triggers: %w", s.Name, err)
	}
	if dependent > 0 || triggers > 0 {
		return 0, fmt.Errorf("upgrade %s: %s has %d foreign key(s) and %d trigger(s); the shadow copy cannot preserve them, so the index was left unchanged", s.Name, s.Table, dependent, triggers)
	}

	if _, err := conn.ExecContext(ctx, "CREATE TABLE "+stage+" LIKE "+table); err != nil {
		return 0, fmt.Errorf("upgrade %s: create shadow table: %w", s.Name, err)
	}
	defer func() {
		if err != nil {
			// After a successful RENAME this name no longer exists and the drop
			// is a no-op; the backup is kept for the post-publish failure path.
			_, _ = conn.ExecContext(context.Background(), "DROP TABLE IF EXISTS "+stage)
		}
	}()

	stageSpec := s.IndexSpec
	stageSpec.Table = s.Stage
	indexDDL, err := stageSpec.BuildMySQLReplaceIndexDDL(db, s.Name)
	if err != nil {
		return 0, fmt.Errorf("upgrade %s: render shadow index: %w", s.Name, err)
	}
	if _, err := conn.ExecContext(ctx, indexDDL); err != nil {
		return 0, fmt.Errorf("upgrade %s: build key on shadow table: %w", s.Name, err)
	}

	// Verify the shadow index before publishing it. After RENAME the table is
	// visible to writers, and a verification failure must not swap it back over
	// writes that may already have landed in the new table.
	if err := s.verifyShadow(db, s.Stage); err != nil {
		return 0, err
	}

	// The copy runs under a write lock so rows inserted after CREATE TABLE LIKE
	// cannot be missed. The source is also locked under an alias because the
	// duplicate filter references it twice in one statement.
	if _, err := conn.ExecContext(ctx, "LOCK TABLES "+table+" WRITE, "+stage+" WRITE, "+table+" AS source READ"); err != nil {
		return 0, fmt.Errorf("upgrade %s: lock tables: %w", s.Name, err)
	}
	locked := true
	defer func() {
		if locked {
			_, _ = conn.ExecContext(context.Background(), "UNLOCK TABLES")
		}
	}()

	var before, currentMerged int64
	if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&before); err != nil {
		return 0, fmt.Errorf("upgrade %s: count rows under lock: %w", s.Name, err)
	}
	if currentMerged, err = s.countDuplicatesConn(ctx, conn); err != nil {
		return 0, fmt.Errorf("upgrade %s: re-probe duplicates under lock: %w", s.Name, err)
	}
	if currentMerged != probed {
		return 0, fmt.Errorf("upgrade %s: duplicate rows changed from %d to %d while upgrading; retry the migration", s.Name, probed, currentMerged)
	}

	var autoIncrement sql.NullInt64
	// MySQL 8 caches table statistics for information_schema. Without this
	// session switch the AUTO_INCREMENT read can return a stale value, and the
	// swap would rewind the counter below ids already used.
	_, _ = conn.ExecContext(ctx, "SET SESSION information_schema_stats_expiry = 0")
	if err := conn.QueryRowContext(ctx,
		"SELECT AUTO_INCREMENT FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?",
		s.Table).Scan(&autoIncrement); err != nil {
		return 0, fmt.Errorf("upgrade %s: read auto_increment: %w", s.Name, err)
	}

	if _, err := conn.ExecContext(ctx, s.copyKeptRowsSQL(db, stage)); err != nil {
		return 0, fmt.Errorf("upgrade %s: copy kept rows into shadow table: %w", s.Name, err)
	}
	var staged int64
	if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+stage).Scan(&staged); err != nil {
		return 0, fmt.Errorf("upgrade %s: count shadow rows: %w", s.Name, err)
	}
	if expected := before - currentMerged; staged != expected {
		return 0, fmt.Errorf("upgrade %s: shadow table holds %d rows, expected %d", s.Name, staged, expected)
	}
	if autoIncrement.Valid && autoIncrement.Int64 > 0 {
		log.Infof("[unique-constraint] preserving %s auto_increment=%d across the swap", s.Table, autoIncrement.Int64)
		if _, err := conn.ExecContext(ctx, fmt.Sprintf("ALTER TABLE %s AUTO_INCREMENT = %d", stage, autoIncrement.Int64)); err != nil {
			return 0, fmt.Errorf("upgrade %s: preserve auto_increment: %w", s.Name, err)
		}
	} else {
		log.Infof("[unique-constraint] %s reports no auto_increment (%v) during the swap", s.Table, autoIncrement)
	}

	if _, err := conn.ExecContext(ctx, "RENAME TABLE "+table+" TO "+backup+", "+stage+" TO "+table); err != nil {
		return 0, fmt.Errorf("upgrade %s: swap shadow table: %w (original table and legacy index are kept)", s.Name, err)
	}
	if _, err := conn.ExecContext(ctx, "UNLOCK TABLES"); err != nil {
		return 0, fmt.Errorf("upgrade %s: unlock after swap: %w", s.Name, err)
	}
	locked = false
	s.logMerged(currentMerged, before, before-currentMerged)

	// The new table is live: writers can insert before this read finishes. A
	// catalog error here says the state is unverified, not that the migration
	// failed. Never restore the old table or drop the new one; keep the backup
	// and report the uncertain state so an operator can inspect it.
	if err := s.verifyPublished(db, "the new table is live but the index could not be re-read"); err != nil {
		return 0, err
	}

	if _, err := conn.ExecContext(ctx, "DROP TABLE "+backup); err != nil {
		// The migration succeeded. Keeping the backup is safer than failing the
		// open; the next run retries the cleanup.
		log.Warnf("keep %s as a backup after a successful upgrade: %v", s.Backup, err)
	}
	return currentMerged, nil
}

// verifyShadow checks the index built on the not-yet-published shadow table.
func (s UniqueIndexSpec) verifyShadow(db *gorm.DB, stage string) error {
	probes, err := probeTableIndexes(db, stage)
	if err != nil {
		return fmt.Errorf("upgrade %s: verify the shadow index before publishing: %w (the original table is unchanged)", s.Name, err)
	}
	probe, ok := findIndexProbe(probes, s.Name)
	if !ok || !s.satisfiedByProbe(probe) {
		return fmt.Errorf("upgrade %s: shadow index is missing before publishing (definition %q); the original table is unchanged", s.Name, probe.Definition)
	}
	return nil
}

// verifyPublished re-reads the live index. state describes what just happened
// so a failure can say whether the data was already published.
func (s UniqueIndexSpec) verifyPublished(db *gorm.DB, state string) error {
	lookup := s.VerifyPublished
	if lookup == nil {
		lookup = lookupNamedIndexDefinition
	}
	definition, found, err := lookup(db, s.Table, s.Name)
	if err != nil {
		return fmt.Errorf("upgrade %s: %s but the index could not be re-read: %w (verify the index before the next migration)", s.Name, state, err)
	}
	if !found || !s.satisfiedByDefinition(definition) {
		return fmt.Errorf("upgrade %s: %s but the catalog does not report the expected key (definition %q); the migration status is uncertain", s.Name, state, definition)
	}
	return nil
}

// copyKeptRowsSQL copies every row of the legacy table except the duplicates
// the merge policy removes.
func (s UniqueIndexSpec) copyKeptRowsSQL(db *gorm.DB, stage string) string {
	table := QuoteIdent(db, s.Table)
	return "INSERT INTO " + stage + " SELECT " + table + ".* FROM " + table +
		" WHERE " + table + ".id NOT IN (" +
		"SELECT id FROM (SELECT source.id AS id, ROW_NUMBER() OVER (PARTITION BY " +
		s.prefixedGroupBySQL(db, "source.") + " ORDER BY source.id) AS rn FROM " + table +
		" AS source" + s.sourceWhereClause() + ") AS ranked WHERE ranked.rn > 1)"
}

// countDuplicates reports how many rows the new key would reject.
func (s UniqueIndexSpec) countDuplicates(db *gorm.DB) (int64, error) {
	row := nativeQueryRowContext(db, nil, s.duplicateSQL(db))
	if row == nil {
		return 0, fmt.Errorf("count duplicate %s rows: no database handle", s.Table)
	}
	var duplicates int64
	return duplicates, row.Scan(&duplicates)
}

func (s UniqueIndexSpec) countDuplicatesConn(ctx context.Context, conn *sql.Conn) (int64, error) {
	var duplicates int64
	return duplicates, conn.QueryRowContext(ctx, s.duplicateSQL(nil)).Scan(&duplicates)
}

func (s UniqueIndexSpec) duplicateSQL(db *gorm.DB) string {
	return "SELECT COALESCE(SUM(n - 1), 0) FROM (SELECT COUNT(*) AS n FROM " +
		s.quoteTable(db) + s.whereClause() + " GROUP BY " + s.groupBySQL(db) +
		" HAVING COUNT(*) > 1) AS duplicate_groups"
}

// mergeDuplicates deletes every row the merge policy keeps out of a duplicate
// group and returns the number of removed rows. The caller runs it inside the
// transaction that also replaces the index.
func (s UniqueIndexSpec) mergeDuplicates(db *gorm.DB) (int64, error) {
	if s.Duplicates == DuplicatesManual {
		// This policy never deletes a row, not even inside a transaction.
		return 0, nil
	}
	merged, err := s.countDuplicates(db)
	if err != nil || merged == 0 {
		return merged, err
	}
	if dialectOf(db) == sqlDialectMySQL {
		return 0, fmt.Errorf("merge duplicate rows: MySQL DDL cannot roll back; never called on this dialect")
	}
	keeper := "MIN(id)"
	if s.Duplicates == DuplicatesMergeNewest {
		keeper = "MAX(id)"
	}
	table := QuoteIdent(db, s.Table)
	predicate := "id NOT IN (SELECT keep_id FROM (SELECT " + keeper + " AS keep_id FROM " + table +
		s.whereClause() + " GROUP BY " + s.groupBySQL(db) + ") AS keepers)"
	if err := nativeExec(db, "DELETE FROM "+table+" WHERE "+s.andFilter(predicate)); err != nil {
		return 0, fmt.Errorf("merge duplicate rows: %w", err)
	}
	return merged, nil
}

// manualError reports a build failure without claiming that any data changed.
// Duplicate counts are read best-effort: when they are zero the same error is a
// transient build failure a retry can clear; when they are not, an operator has
// to decide which row to keep.
func (s UniqueIndexSpec) manualError(db *gorm.DB, cause error) error {
	groups, redundant, statErr := s.duplicateStats(db)
	if statErr != nil {
		return fmt.Errorf("%w; no row and no index was removed (duplicate count unavailable: %v)", cause, statErr)
	}
	if redundant == 0 || s.ManualSentinel == nil {
		return fmt.Errorf("%w; no row and no index was removed", cause)
	}
	return fmt.Errorf("%w: duplicate_groups=%d redundant_rows=%d on %s: %w; no row and no index was removed",
		s.ManualSentinel, groups, redundant, s.Table, cause)
}

func (s UniqueIndexSpec) duplicateStats(db *gorm.DB) (groups, redundant int64, err error) {
	row := nativeQueryRowContext(db, nil,
		"SELECT COUNT(*), COALESCE(SUM(c - 1), 0) FROM (SELECT COUNT(*) AS c FROM "+
			QuoteIdent(db, s.Table)+s.whereClause()+" GROUP BY "+s.groupBySQL(db)+" HAVING COUNT(*) > 1) dup")
	if row == nil {
		return 0, 0, sql.ErrConnDone
	}
	err = row.Scan(&groups, &redundant)
	return groups, redundant, err
}

func (s UniqueIndexSpec) countRows(db *gorm.DB) (int64, error) {
	row := nativeQueryRowContext(db, nil, "SELECT COUNT(*) FROM "+QuoteIdent(db, s.Table))
	if row == nil {
		return 0, fmt.Errorf("count %s: no database handle", s.Table)
	}
	var count int64
	return count, row.Scan(&count)
}

// findSatisfyingIndex reports the index that satisfies the invariant, if any.
func (s UniqueIndexSpec) findSatisfyingIndex(db *gorm.DB) (string, bool, error) {
	probes, err := probeTableIndexes(db, s.Table)
	if err != nil {
		return "", false, err
	}
	for _, probe := range probes {
		if s.satisfiedByProbe(probe) {
			return probe.Name, true, nil
		}
	}
	return "", false, nil
}

func (s UniqueIndexSpec) satisfiedByProbe(probe indexProbe) bool {
	if !probe.Unique || probe.Partial || !probe.Valid {
		return false
	}
	return s.keyPartsMatch(probe.Parts)
}

func (s UniqueIndexSpec) satisfiedByDefinition(definition string) bool {
	parts := splitKeyList(definition)
	if len(parts) == 0 {
		return false
	}
	return s.keyPartsMatch(normalizeKeyParts(parts))
}

// splitKeyList reduces a stored definition to its key parts. Dialects report
// either a full CREATE INDEX statement (SQLite, PostgreSQL) or a bare key list
// (MySQL), so both shapes are accepted.
func splitKeyList(definition string) []string {
	definition = strings.TrimSpace(definition)
	if definition == "" {
		return nil
	}
	upper := strings.ToUpper(definition)
	if strings.HasPrefix(upper, "CREATE ") || strings.HasPrefix(upper, "ALTER ") || strings.Contains(upper, " INDEX ") {
		return parseIndexKeyList(definition)
	}
	return parseIndexKeyList("(" + definition + ")")
}

// keyPartsMatch compares the stored key parts with the invariant. A stored part
// is already normalized; a plain column tolerates a MySQL prefix length, and an
// expression is matched by the function call it must contain.
func (s UniqueIndexSpec) keyPartsMatch(parts []string) bool {
	expected := s.expectedParts()
	if len(parts) != len(expected) {
		return false
	}
	for i, want := range expected {
		got := parts[i]
		if want.Column != "" {
			if got == want.Column {
				continue
			}
			if strings.HasPrefix(got, want.Column+"(") {
				continue
			}
			return false
		}
		if !strings.Contains(got, want.Contains) {
			return false
		}
	}
	return true
}

func (s UniqueIndexSpec) expectedParts() []KeyPart {
	if len(s.Expected) > 0 {
		return s.Expected
	}
	parts := make([]KeyPart, 0, len(s.Columns))
	for _, column := range s.Columns {
		parts = append(parts, KeyPart{Column: normalizeKeyPart(column)})
	}
	return parts
}

func (s UniqueIndexSpec) keyColumns() string {
	columns := make([]string, 0, len(s.Columns))
	for _, column := range s.Columns {
		columns = append(columns, column)
	}
	for _, expression := range s.Expressions {
		columns = append(columns, expression)
	}
	return strings.Join(columns, ", ")
}

func (s UniqueIndexSpec) quoteTable(db *gorm.DB) string {
	if db == nil {
		return s.Table
	}
	return QuoteIdent(db, s.Table)
}

// whereClause limits the rows the normalized key can newly reject.
func (s UniqueIndexSpec) whereClause() string {
	if filter := strings.TrimSpace(s.MergeFilter); filter != "" {
		return " WHERE (" + filter + ")"
	}
	return ""
}

// sourceWhereClause applies the same filter to the shadow-copy subquery, where
// the source table is aliased.
func (s UniqueIndexSpec) sourceWhereClause() string {
	if filter := strings.TrimSpace(s.MergeFilter); filter != "" {
		return " WHERE (" + filter + ")"
	}
	return ""
}

func (s UniqueIndexSpec) andFilter(predicate string) string {
	if filter := strings.TrimSpace(s.MergeFilter); filter != "" {
		return "(" + filter + ") AND " + predicate
	}
	return predicate
}

func (s UniqueIndexSpec) groupBySQL(db *gorm.DB) string {
	columns := make([]string, 0, len(s.Columns))
	for _, column := range s.Columns {
		if db == nil {
			columns = append(columns, column)
			continue
		}
		columns = append(columns, QuoteIdent(db, column))
	}
	return strings.Join(columns, ", ")
}

func (s UniqueIndexSpec) prefixedGroupBySQL(db *gorm.DB, prefix string) string {
	columns := make([]string, 0, len(s.Columns))
	for _, column := range s.Columns {
		columns = append(columns, prefix+QuoteIdent(db, column))
	}
	return strings.Join(columns, ", ")
}

func (s UniqueIndexSpec) logMerged(merged, before, after int64) {
	if merged <= 0 {
		return
	}
	kept := "smallest id"
	if s.Duplicates == DuplicatesMergeNewest {
		kept = "newest row"
	}
	log.Warnf("[unique-constraint] merged %d duplicate %s rows before installing %s (kept the %s of each group); rows %d -> %d",
		merged, s.Table, s.Name, kept, before, after)
}

// cleanupUpgradeTables removes scratch tables an interrupted MySQL swap left
// behind. It runs only after the target index qualified, so a pending upgrade
// can never lose its source rows to it.
func (s UniqueIndexSpec) cleanupUpgradeTables(db *gorm.DB) {
	if dialectOf(db) != sqlDialectMySQL || s.Stage == "" || s.Backup == "" {
		return
	}
	for _, name := range []string{s.Stage, s.Backup} {
		var exists int64
		row := nativeQueryRowContext(db, nil,
			"SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?", name)
		if row == nil || row.Scan(&exists) != nil || exists == 0 {
			continue
		}
		if err := nativeExec(db, "DROP TABLE "+QuoteIdent(db, name)); err != nil {
			log.Warnf("drop leftover upgrade table %s: %v", name, err)
		}
	}
}

// mysqlFreeIndexName returns the first name not taken on table. MySQL index
// names are scoped to the table, and an older build may have left a non-unique
// index under the canonical name; legacy readers can still use it, so it is
// kept and the key is added under a deterministic suffix.
func mysqlFreeIndexName(db *gorm.DB, table, base string, attempts int) (string, error) {
	for i := 1; i <= attempts; i++ {
		candidate := base
		if i > 1 {
			candidate = fmt.Sprintf("%s_%d", base, i)
		}
		if !hasNamedIndex(db, table, candidate) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("every candidate index name on %s is taken", table)
}

func mysqlTableExists(ctx context.Context, conn *sql.Conn, table string) (bool, error) {
	var count int64
	err := conn.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?",
		table).Scan(&count)
	return count > 0, err
}

// installDMIRIndexes installs the IR index set on DM. DM rejects a second index
// on the same ordered columns, so equivalent indexes are reused, and an
// equivalent non-unique index is replaced only when installing the IR
// uniqueness invariant. Existing duplicate data fails before index removal.
func installDMIRIndexes(db *gorm.DB) error {
	type dmIndex struct {
		name, table, columns string
		unique               bool
	}
	specs := []dmIndex{
		{"ux_ir_codes_program_code", TableIrCodes, "program_name,code_id", true},
		{"ux_ir_offsets_program_value_file_range", TableIrOffsets, "program_name,value_id,file_hash,start_offset,end_offset,COALESCE(variable_name,'')", true},
		{"idx_ir_codes_program_opcode", TableIrCodes, "program_name,opcode", false},
		{irTypeUniqueIndex, TableIrTypes, "program_name,type_id", true},
		{"idx_ir_indices_program_value", TableIrIndices, "program_name,value_id", false},
		{"idx_ir_name_pool_program_name_name", TableIrNamePool, "program_name,name", false},
		{uxIrMemObjectsProgObj, TableIrMemObjects, "program_name,object_id", true},
		{idxIrMemObjectsKind, TableIrMemObjects, "program_name,kind", false},
		{idxIrMemObjectsFunc, TableIrMemObjects, "program_name,func_id", false},
		{uxIrMemOpsProgSiteOrd, TableIrMemOps, "program_name,site_id,op_kind,arg_ordinal", true},
		{idxIrMemOpsKind, TableIrMemOps, "program_name,op_kind", false},
		{idxIrMemOpsTarget, TableIrMemOps, "program_name,target_id", false},
		{idxIrMemOpsFunc, TableIrMemOps, "program_name,func_id", false},
		{uxIrAliasEdgesProgEdge, TableIrAliasEdges, "program_name,dst_id,src_id,edge_kind,const_offset", true},
		{idxIrAliasEdgesDst, TableIrAliasEdges, "program_name,dst_id", false},
		{idxIrAliasEdgesSrc, TableIrAliasEdges, "program_name,src_id", false},
		{idxIrAliasEdgesFunc, TableIrAliasEdges, "program_name,func_id", false},
	}
	for _, spec := range irSearchIndexes() {
		specs = append(specs, dmIndex{spec.Name, spec.Table, strings.Join(spec.Columns, ","), false})
	}
	for _, spec := range specs {
		if db.Dialect().HasIndex(spec.table, spec.name) {
			continue
		}
		rows, err := nativeQueryContextDB(db, nil, `SELECT I.INDEX_NAME,I.UNIQUENESS,C.COLUMN_NAME FROM ALL_INDEXES I JOIN ALL_IND_COLUMNS C ON C.INDEX_OWNER=I.OWNER AND C.INDEX_NAME=I.INDEX_NAME WHERE I.OWNER=SYS_CONTEXT('USERENV','CURRENT_SCHEMA') AND I.TABLE_NAME=? ORDER BY I.INDEX_NAME,C.COLUMN_POSITION`, strings.ToUpper(spec.table))
		if err != nil {
			return err
		}
		type definition struct {
			unique  bool
			columns []string
		}
		indexes := map[string]*definition{}
		for rows.Next() {
			var name, unique string
			var column sql.NullString
			if err = rows.Scan(&name, &unique, &column); err != nil {
				rows.Close()
				return err
			}
			idx := indexes[name]
			if idx == nil {
				idx = &definition{unique: unique == "UNIQUE"}
				indexes[name] = idx
			}
			idx.columns = append(idx.columns, strings.ToLower(column.String))
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		matched := []string{}
		reused := false
		for name, index := range indexes {
			if strings.Join(index.columns, ",") != spec.columns {
				continue
			}
			if !spec.unique || index.unique {
				reused = true
				break
			}
			matched = append(matched, name)
		}
		if reused {
			continue
		}
		if spec.unique {
			var duplicates int64
			row := nativeQueryRowContext(db, nil, "SELECT COUNT(*) FROM (SELECT "+spec.columns+" FROM "+QuoteIdent(db, spec.table)+" GROUP BY "+spec.columns+" HAVING COUNT(*)>1)")
			if row == nil {
				return sql.ErrConnDone
			}
			if err = row.Scan(&duplicates); err != nil {
				return err
			}
			if duplicates > 0 {
				return fmt.Errorf("DM IR index %s requires explicit duplicate repair", spec.name)
			}
		}
		for _, name := range matched {
			if err = nativeExec(db, "DROP INDEX "+QuoteIdent(db, name)); err != nil {
				return err
			}
		}
		indexName := spec.name
		if len(matched) > 0 {
			indexName = matched[0]
		}
		kind := ""
		if spec.unique {
			kind = "UNIQUE "
		}
		if err = nativeExec(db, "CREATE "+kind+"INDEX "+QuoteIdent(db, indexName)+" ON "+QuoteIdent(db, spec.table)+" ("+spec.columns+")"); err != nil {
			return err
		}
	}
	return nil
}

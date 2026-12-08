package ssadb

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/yaklang/gorm"
)

// mysqlFreeIndexName returns the first name not taken: an older build owns one.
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

// replaceMySQLIndexAtomically replaces a legacy index when no row is rejected.
func (s UniqueIndexSpec) replaceMySQLIndexAtomically(db *gorm.DB) error {
	log.Infof("[unique-constraint] upgrading %s with one atomic ALTER TABLE", s.Name)
	ddl, err := s.DDL(db, s.Name)
	if err != nil {
		return fmt.Errorf("upgrade %s: render replacement: %w", s.Name, err)
	}
	if err := nativeExec(db, ddl); err != nil {
		return fmt.Errorf("upgrade %s atomically: %w (legacy index and every row are kept)", s.Name, err)
	}
	return s.verifyKey(db, s.Table, s.Name, "the index was replaced", "the migration status is uncertain")
}

// swapMySQLShadowTable copies the kept rows into a shadow table that already
// carries the key, verifies it and swaps it in by one atomic RENAME TABLE.
func (s UniqueIndexSpec) swapMySQLShadowTable(db *gorm.DB, probed int64) (int64, error) {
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
	table, stage, backup := QuoteIdent(db, s.Table), QuoteIdent(db, s.Stage), QuoteIdent(db, s.Backup)

	for _, name := range []string{s.Stage, s.Backup} {
		var exists int64
		if err := conn.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?",
			name).Scan(&exists); err != nil {
			return 0, fmt.Errorf("upgrade %s: inspect leftover tables: %w", s.Name, err)
		}
		if exists > 0 {
			return 0, fmt.Errorf("upgrade %s: leftover table %s must be inspected and dropped first", s.Name, name)
		}
	}
	// CREATE TABLE ... LIKE copies indexes, not triggers or foreign keys.
	var dependent int64
	if err := conn.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM information_schema.REFERENTIAL_CONSTRAINTS
		 WHERE CONSTRAINT_SCHEMA = DATABASE() AND (TABLE_NAME = ? OR REFERENCED_TABLE_NAME = ?)) +
		(SELECT COUNT(*) FROM information_schema.TRIGGERS
		 WHERE TRIGGER_SCHEMA = DATABASE() AND EVENT_OBJECT_TABLE = ?)`,
		s.Table, s.Table, s.Table).Scan(&dependent); err != nil {
		return 0, fmt.Errorf("upgrade %s: inspect foreign keys and triggers: %w", s.Name, err)
	}
	if dependent > 0 {
		return 0, fmt.Errorf("upgrade %s: %s has %d foreign key(s) or trigger(s); the shadow copy cannot preserve them, so the index was left unchanged", s.Name, s.Table, dependent)
	}
	if _, err := conn.ExecContext(ctx, "CREATE TABLE "+stage+" LIKE "+table); err != nil {
		return 0, fmt.Errorf("upgrade %s: create shadow table: %w", s.Name, err)
	}
	defer func() {
		if err != nil {
			_, _ = conn.ExecContext(context.Background(), "DROP TABLE IF EXISTS "+stage)
		}
	}()
	stageSpec := s.IndexSpec
	stageSpec.Table = s.Stage
	indexDDL, err := stageSpec.DDL(db, s.Name)
	if err != nil {
		return 0, fmt.Errorf("upgrade %s: render shadow index: %w", s.Name, err)
	}
	if _, err := conn.ExecContext(ctx, indexDDL); err != nil {
		return 0, fmt.Errorf("upgrade %s: build key on shadow table: %w", s.Name, err)
	}
	// After RENAME the table is visible to writers: verify before publishing.
	if err := s.verifyKey(db, s.Stage, s.Name, "the shadow key exists", "the original table is unchanged"); err != nil {
		return 0, err
	}
	// The copy runs under a write lock: rows inserted since CREATE TABLE LIKE
	// must not be missed.
	if _, err := conn.ExecContext(ctx, "LOCK TABLES "+table+" WRITE, "+stage+" WRITE, "+table+" AS source READ"); err != nil {
		return 0, fmt.Errorf("upgrade %s: lock tables: %w", s.Name, err)
	}
	locked := true
	defer func() {
		if locked {
			_, _ = conn.ExecContext(context.Background(), "UNLOCK TABLES")
		}
	}()

	var before int64
	if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&before); err != nil {
		return 0, fmt.Errorf("upgrade %s: count rows under lock: %w", s.Name, err)
	}
	var autoIncrement sql.NullInt64
	// MySQL 8 caches information_schema statistics; without this session switch
	// the AUTO_INCREMENT read can be stale and the swap would rewind the counter.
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
	merged := before - staged
	if merged != probed {
		return 0, fmt.Errorf("upgrade %s: duplicate rows changed from %d to %d while upgrading; retry the migration", s.Name, probed, merged)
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
	s.logMerged(merged)

	// A catalog error means unverified, not failed: keep the old table and backup.
	if err := s.verifyKey(db, s.Table, s.Name, "the new table is live", "the migration status is uncertain"); err != nil {
		return 0, err
	}
	if _, err := conn.ExecContext(ctx, "DROP TABLE "+backup); err != nil {
		log.Warnf("keep %s as a backup after a successful upgrade: %v", s.Backup, err)
	}
	return merged, nil
}

// copyKeptRowsSQL copies every row except the duplicates the policy removes.
func (s UniqueIndexSpec) copyKeptRowsSQL(db *gorm.DB, stage string) string {
	table := QuoteIdent(db, s.Table)
	return "INSERT INTO " + stage + " SELECT " + table + ".* FROM " + table +
		" WHERE " + table + ".id NOT IN (" +
		"SELECT id FROM (SELECT source.id AS id, ROW_NUMBER() OVER (PARTITION BY " +
		s.columns(db, "source.") + " ORDER BY source.id) AS rn FROM " + table +
		" AS source " + s.filter() + ") AS ranked WHERE ranked.rn > 1)"
}

// cleanupUpgradeTables removes scratch tables left behind by an interrupted swap.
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

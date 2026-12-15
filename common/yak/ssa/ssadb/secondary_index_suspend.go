package ssadb

import (
	"context"
	"fmt"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"time"

	"github.com/yaklang/gorm"
)

// secondaryIndexTables are the IR tables a compile writes. Non-unique indexes
// on them turn sequential inserts into random B-tree maintenance. UNIQUE
// indexes are left in place because the insert path depends on them.
var secondaryIndexTables = []string{
	TableIrCodes,
	TableIrConsts,
	TableIrConstPool,
	TableIrTypes,
	TableIrOffsets,
	TableIrIndices,
	TableIrNamePool,
	TableIrSources,
}

func isSQLiteDB(db *gorm.DB) bool {
	if db == nil || db.Dialect() == nil {
		return false
	}
	switch strings.ToLower(db.Dialect().GetName()) {
	case "sqlite", "sqlite3":
		return true
	default:
		return false
	}
}

func quoteSQLIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// SuspendSecondaryIndexes drops non-unique indexes on the IR tables and
// returns the CREATE statements needed to put them back. SQLite only; other
// dialects are a no-op. Unique indexes are not dropped.
func SuspendSecondaryIndexes(db *gorm.DB) ([]string, error) {
	if !isSQLiteDB(db) || db.DB() == nil {
		return nil, nil
	}
	ctx := context.Background()
	conn, err := db.DB().Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	placeholders := make([]string, len(secondaryIndexTables))
	args := make([]any, len(secondaryIndexTables))
	for i, table := range secondaryIndexTables {
		placeholders[i] = "?"
		args[i] = table
	}
	query := `SELECT name, sql FROM sqlite_master WHERE type='index' AND sql IS NOT NULL AND tbl_name IN (` + strings.Join(placeholders, ",") + `)`
	rows, err := conn.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	type indexDDL struct{ name, sql string }
	var indexes []indexDDL
	for rows.Next() {
		var item indexDDL
		if err := rows.Scan(&item.name, &item.sql); err != nil {
			rows.Close()
			return nil, err
		}
		if item.name == "" || item.sql == "" {
			continue
		}
		if strings.Contains(strings.ToUpper(item.sql), "UNIQUE") {
			continue
		}
		// Source hashes are read back while the batch is still being written
		// (variable frames and lazy body reloads). Without this index each
		// unresolved hash scans ir_sources, so keep the one lookup index.
		if item.name == "idx_ir_sources_source_code_hash" ||
			(strings.Contains(strings.ToLower(item.sql), "ir_sources") &&
				strings.Contains(strings.ToLower(item.sql), "source_code_hash")) {
			continue
		}
		indexes = append(indexes, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	ddls := make([]string, 0, len(indexes))
	for _, item := range indexes {
		if _, err := conn.ExecContext(ctx, "DROP INDEX IF EXISTS "+quoteSQLIdent(item.name)); err != nil {
			return ddls, fmt.Errorf("drop index %s: %w", item.name, err)
		}
		ddls = append(ddls, item.sql)
	}
	if len(ddls) > 0 {
		invalidateConstLookupIndexHint()
		log.Infof("suspended %d secondary IR indexes for the compile write", len(ddls))
	}
	return ddls, nil
}

// limitSQLiteWriteCache temporarily bounds the SSA writer profile on the
// same physical connection. Positive (page-count) settings belong to other
// callers, so only lower a larger, explicitly KiB-sized cache.
func limitSQLiteWriteCache(conn gorm.SQLCommon) (func(), error) {
	var previous int
	if err := conn.QueryRow("PRAGMA cache_size").Scan(&previous); err != nil {
		return nil, err
	}
	const limitKiB = 32768
	if previous >= -limitKiB {
		return func() {}, nil
	}
	if _, err := conn.Exec(fmt.Sprintf("PRAGMA cache_size=%d", -limitKiB)); err != nil {
		return nil, err
	}
	return func() {
		if _, err := conn.Exec(fmt.Sprintf("PRAGMA cache_size=%d", previous)); err != nil {
			log.Warnf("restore SQLite page cache: %v", err)
		}
	}, nil
}

// RestoreSecondaryIndexes replays the captured definitions on one connection.
func RestoreSecondaryIndexes(db *gorm.DB, ddls []string) error {
	if len(ddls) == 0 || !isSQLiteDB(db) || db.DB() == nil {
		return nil
	}
	ctx := context.Background()
	conn, err := db.DB().Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	// A large compile leaves idle Go spans just before SQLite needs memory
	// for its first sorter. Return them to the OS at this phase boundary.
	samples := []metrics.Sample{{Name: "/memory/classes/heap/free:bytes"}}
	metrics.Read(samples)
	if samples[0].Value.Uint64() >= 128<<20 || constrainedWriter() {
		debug.FreeOSMemory()
	}
	// Sorting an index build is small next to the database it indexes: the
	// widest single index here is a few hundred megabytes. Spilling it to a
	// temp file costs minutes of extra I/O. Keep it in memory when the host
	// has room, and fall back to the file sorter when it does not.
	tempStore := "FILE"
	if memoryHeadroomForIndexSort() {
		tempStore = "MEMORY"
	}
	var previousTempStore int
	if err := conn.QueryRowContext(ctx, "PRAGMA temp_store").Scan(&previousTempStore); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA temp_store="+tempStore); err != nil {
		return err
	}
	defer conn.ExecContext(ctx, fmt.Sprintf("PRAGMA temp_store=%d", previousTempStore))
	log.Infof("restoring %d secondary IR indexes with temp_store=%s", len(ddls), tempStore)

	started := time.Now()
	for _, ddl := range ddls {
		if strings.TrimSpace(ddl) == "" {
			continue
		}
		if _, err := conn.ExecContext(ctx, ddl); err != nil {
			// Two compiles share this database and both replay the index set they
			// suspended. The index already being present is the state this call
			// asks for, so it is success, not an error.
			if strings.Contains(strings.ToLower(err.Error()), "already exists") {
				continue
			}
			return fmt.Errorf("restore index %q: %w", ddl, err)
		}
	}
	log.Infof("restored %d secondary IR indexes in %s", len(ddls), time.Since(started))
	// Bound sampling on SQLite versions predating the automatic limit in
	// PRAGMA optimize. Keep this advisory step on the DDL connection.
	started = time.Now()
	var previousLimit int
	if err := conn.QueryRowContext(ctx, "PRAGMA analysis_limit").Scan(&previousLimit); err == nil {
		if _, err := conn.ExecContext(ctx, "PRAGMA analysis_limit=400"); err == nil {
			statsCtx, cancel := context.WithTimeout(ctx, 450*time.Millisecond)
			_, err = conn.ExecContext(statsCtx, "PRAGMA optimize")
			cancel()
			if err != nil {
				log.Warnf("optimize SQLite indexes: %v", err)
			}
			if _, err = conn.ExecContext(ctx, fmt.Sprintf("PRAGMA analysis_limit=%d", previousLimit)); err != nil {
				log.Warnf("restore SQLite analysis limit: %v", err)
			}
			log.Infof("SQLite index statistics in %s", time.Since(started))
		}
	}
	invalidateConstLookupIndexHint()
	return nil
}

// CheckpointSQLiteWAL folds any frames left after automatic checkpoints
// into the main database and releases the write-phase WAL before queries.
func CheckpointSQLiteWAL(db *gorm.DB) error {
	if !isSQLiteDB(db) || db.DB() == nil {
		return nil
	}
	started := time.Now()
	var busy, frames, checkpointed int
	if err := db.DB().QueryRow("PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &frames, &checkpointed); err != nil {
		return err
	}
	if busy != 0 {
		log.Infof("sqlite wal checkpoint busy after %s (%d/%d frames checkpointed)", time.Since(started), checkpointed, frames)
		return nil
	}
	log.Infof("sqlite wal checkpoint in %s", time.Since(started))
	return nil
}

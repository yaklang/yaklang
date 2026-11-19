package consts

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
)

// sqliteLargeDBTuneLevel is the PRAGMA cache_size tier (KiB, negated when applied).
// Each level maps to a fixed mmap / wal_autocheckpoint profile.
type sqliteLargeDBTuneLevel int64

const (
	sqliteLargeDBTuneNone sqliteLargeDBTuneLevel = 0
	sqliteLargeDBTune32M  sqliteLargeDBTuneLevel = 32768
	sqliteLargeDBTune64M  sqliteLargeDBTuneLevel = 65536
	sqliteLargeDBTune128M sqliteLargeDBTuneLevel = 131072
	sqliteLargeDBTune256M sqliteLargeDBTuneLevel = 262144
)

var sqliteLargeDBTuneLast sync.Map // abs db path -> sqliteLargeDBTuneLevel

func sqliteTunePathKey(pureDBPath string) string {
	abs, err := filepath.Abs(pureDBPath)
	if err != nil {
		return filepath.Clean(pureDBPath)
	}
	return abs
}

func sqliteDatabaseOnDiskBytes(pureDBPath string) int64 {
	if pureDBPath == "" {
		return 0
	}
	fi, err := os.Stat(pureDBPath)
	if err != nil {
		return 0
	}
	size := fi.Size()
	if wal, err := os.Stat(pureDBPath + "-wal"); err == nil {
		size += wal.Size()
	}
	return size
}

func sqliteLargeDBTuneLevelForSize(size int64) sqliteLargeDBTuneLevel {
	switch {
	case size >= 2*1024*1024*1024:
		return sqliteLargeDBTune256M
	case size >= 1024*1024*1024:
		return sqliteLargeDBTune128M
	case size >= 512*1024*1024:
		return sqliteLargeDBTune64M
	case size >= 128*1024*1024:
		return sqliteLargeDBTune32M
	default:
		return sqliteLargeDBTuneNone
	}
}

func (level sqliteLargeDBTuneLevel) mmapAndWAL() (mmapSize int64, walCheckpoint int) {
	switch level {
	case sqliteLargeDBTune256M:
		return 512 * 1024 * 1024, 20000
	case sqliteLargeDBTune128M:
		return 256 * 1024 * 1024, 15000
	case sqliteLargeDBTune64M:
		return 128 * 1024 * 1024, 10000
	case sqliteLargeDBTune32M:
		return 64 * 1024 * 1024, 8000
	default:
		return 0, 0
	}
}

// isSQLiteDatabase reports whether db talks to a SQLite file. The tuning
// below is PRAGMA-only, so it must never be sent to a server database.
func isSQLiteDatabase(db *gorm.DB) bool {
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

func applySQLiteLargeDBTune(db *gorm.DB, level sqliteLargeDBTuneLevel) {
	mmapSize, walCheckpoint := level.mmapAndWAL()
	db.Exec(fmt.Sprintf("PRAGMA cache_size = %d;", -int64(level)))
	db.Exec(fmt.Sprintf("PRAGMA mmap_size = %d;", mmapSize))
	db.Exec(fmt.Sprintf("PRAGMA wal_autocheckpoint = %d;", walCheckpoint))
	db.Exec("PRAGMA journal_size_limit = 67108864;")
}

// TuneSQLiteBulkWrite raises the page cache and WAL profile before a compile
// streams millions of IR rows into a fresh database.
//
// TuneSQLiteByDatabaseFileSize only looks at the file size that exists now, so
// a brand new ssadb.db (0 bytes) keeps the default 32MB cache while the compile
// writes several gigabytes into it. Every dirty page then has to leave the
// cache, which turns the per-batch flush into random writes.
func TuneSQLiteBulkWrite(db *gorm.DB) bool {
	if !isSQLiteDatabase(db) {
		return false
	}
	applySQLiteLargeDBTune(db, sqliteLargeDBTune256M)
	mmapSize, walCheckpoint := sqliteLargeDBTune256M.mmapAndWAL()
	log.Infof(
		"sqlite tuned for bulk IR write: cache=%s mmap=%s wal_autocheckpoint=%d",
		utils.ByteSize(uint64(int64(sqliteLargeDBTune256M)*1024)),
		utils.ByteSize(uint64(mmapSize)),
		walCheckpoint,
	)
	return true
}

// TuneSQLiteByDatabaseFileSize raises cache/mmap for large project databases to reduce slow inserts.
// Returns true when PRAGMAs were applied and logged; false when skipped (below threshold or same tier as last time).
func TuneSQLiteByDatabaseFileSize(db *gorm.DB, pureDBPath string) bool {
	if !isSQLiteDatabase(db) || pureDBPath == "" {
		return false
	}
	size := sqliteDatabaseOnDiskBytes(pureDBPath)
	level := sqliteLargeDBTuneLevelForSize(size)
	if level == sqliteLargeDBTuneNone {
		return false
	}

	pathKey := sqliteTunePathKey(pureDBPath)
	if prev, ok := sqliteLargeDBTuneLast.Load(pathKey); ok && prev.(sqliteLargeDBTuneLevel) == level {
		return false
	}

	applySQLiteLargeDBTune(db, level)
	sqliteLargeDBTuneLast.Store(pathKey, level)
	mmapSize, walCheckpoint := level.mmapAndWAL()
	log.Debugf(
		"sqlite tuned for large project db (%s): cache=%s mmap=%s wal_autocheckpoint=%d",
		utils.ByteSize(uint64(size)),
		utils.ByteSize(uint64(int64(level)*1024)),
		utils.ByteSize(uint64(mmapSize)),
		walCheckpoint,
	)
	return true
}

package consts

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	stdlog "log"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	_ "github.com/go-sql-driver/mysql"
	"github.com/mattn/go-sqlite3"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/damenggorm"
	"github.com/yaklang/yaklang/common/utils/permutil"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
)

const (
	SQLiteExtend = "sqlite3_extended"
	MySQL        = "mysql"
	Postgres     = "postgres"
	SQLite       = "sqlite3"

	DEFAULT_DRIVER = SQLite
)

var RegisterDriverOnce = new(sync.Once)

type databaseOpenOptions struct {
	sqliteMaxOpenConns int
	sqlitePrivateCache bool
	sqliteTempInMemory bool
	sqliteDriver       string
	sqlitePageSize     int
	// sqliteSynchronous is the SQLite PRAGMA/DSN synchronous mode.
	// Empty keeps the generic default (OFF).
	sqliteSynchronous string
	// sqliteTxLock is the SQLite DSN _txlock value.
	// Empty omits _txlock from the DSN.
	sqliteTxLock string
	// sqliteBusyTimeoutMS is PRAGMA busy_timeout. Zero keeps the 10s default.
	sqliteBusyTimeoutMS int
	// sqliteJournalSizeLimitBytes caps the WAL file after a checkpoint
	// (PRAGMA journal_size_limit). Zero keeps SQLite's default of no limit,
	// which lets the WAL file grow to its high-water mark and stay there.
	sqliteJournalSizeLimitBytes int64
	// sqliteCacheKiB is PRAGMA cache_size in KiB (applied as a negative value).
	// Zero keeps the generic 8000-page cache.
	sqliteCacheKiB int64
	// sqliteMmapBytes is PRAGMA mmap_size. Zero leaves SQLite's default.
	sqliteMmapBytes int64
	// sqliteWALAutocheckpoint is PRAGMA wal_autocheckpoint in pages.
	// Applied only when sqliteWALAutocheckpointSet is true, because zero is a
	// real setting: it turns automatic checkpoints off.
	sqliteWALAutocheckpoint    int
	sqliteWALAutocheckpointSet bool
}

func defaultDatabaseOpenOptions() databaseOpenOptions {
	return databaseOpenOptions{sqliteMaxOpenConns: 1}
}

func sqliteBusyTimeout(options databaseOpenOptions) int {
	if options.sqliteBusyTimeoutMS > 0 {
		return options.sqliteBusyTimeoutMS
	}
	return 10000
}

// applySQLiteConnectionPragmas runs on every new pooled connection.
// database/sql checks a connection out, runs one statement, and returns it,
// so a PRAGMA executed through *gorm.DB only ever reaches whichever
// connection happens to be checked out — and a replacement connection opened
// later never sees it. The driver hook is the only place that covers the
// whole pool. (mattn/go-sqlite3 has no generic _pragma DSN parameter; the
// upstream change is still an unmerged pull request.)
func applySQLiteConnectionPragmas(conn *sqlite3.SQLiteConn, options databaseOpenOptions) error {
	if options.sqliteTempInMemory {
		if _, err := conn.Exec("PRAGMA temp_store=MEMORY", nil); err != nil {
			return err
		}
	}
	if options.sqliteJournalSizeLimitBytes > 0 {
		_, err := conn.Exec(fmt.Sprintf("PRAGMA journal_size_limit = %d;", options.sqliteJournalSizeLimitBytes), nil)
		if err != nil {
			return err
		}
	}
	if options.sqliteCacheKiB > 0 {
		_, err := conn.Exec(fmt.Sprintf("PRAGMA cache_size = %d;", -options.sqliteCacheKiB), nil)
		if err != nil {
			return err
		}
	}
	if options.sqliteMmapBytes > 0 {
		_, err := conn.Exec(fmt.Sprintf("PRAGMA mmap_size = %d;", options.sqliteMmapBytes), nil)
		if err != nil {
			return err
		}
	}
	if options.sqliteWALAutocheckpointSet {
		// The SSA profile was sized in 4 KiB pages. Preserve its byte budget
		// across pooled connections to databases with different page sizes.
		rows, err := conn.Query("PRAGMA page_size", nil)
		if err != nil {
			return err
		}
		var value [1]driver.Value
		err = rows.Next(value[:])
		rows.Close()
		if err != nil {
			return err
		}
		pageSize, ok := value[0].(int64)
		if !ok || pageSize <= 0 {
			return fmt.Errorf("unexpected SQLite page size %v", value[0])
		}
		_, err = conn.Exec(fmt.Sprintf("PRAGMA wal_autocheckpoint = %d;", checkpointPages(options.sqliteWALAutocheckpoint, int(pageSize))), nil)
		if err != nil {
			return err
		}
	}
	return nil
}

func checkpointPages(pages, pageSize int) int {
	if pages <= 0 {
		return pages
	}
	return max(1, int(int64(pages)*4096/int64(pageSize)))
}

func DeleteDatabaseFile(path string) error {
	err := os.RemoveAll(path)
	if err != nil {
		return err
	}
	// delete wal log and shm file
	os.RemoveAll(path + "-wal")
	os.RemoveAll(path + "-shm")
	return nil
}

func registerDriver() {
	{
		sqlDialect, _ := gorm.GetDialect(SQLite)
		gorm.RegisterDialect(SQLiteExtend, sqlDialect)
	}

	regex := func(re, s string) (bool, error) {
		return regexp.MatchString(re, s)
	}
	sleep := func(s int) bool {
		time.Sleep(time.Duration(s) * time.Second)
		return true
	}
	registerSQLite := func(name string, options databaseOpenOptions) {
		sql.Register(name, &sqlite3.SQLiteDriver{
			ConnectHook: func(conn *sqlite3.SQLiteConn) error {
				err := conn.RegisterFunc("md5", func(s any) any {
					return codec.Md5(s)
				}, true)
				if err != nil {
					return err
				}

				match := regex
				if name == ssaSQLiteDriver {
					match = newSSARegexp()
				}
				err = conn.RegisterFunc("regexp", match, true)
				if err != nil {
					return err
				}
				err = conn.RegisterFunc("sleep", sleep, true)
				if err != nil {
					return err
				}
				return applySQLiteConnectionPragmas(conn, options)
			},
		})
	}
	registerSQLite(SQLiteExtend, defaultDatabaseOpenOptions())
	registerSQLite(ssaSQLiteDriver, ssaDatabaseOpenOptions())
}

func GetTempTestDatabase() (string, *gorm.DB, error) {
	dbPath := filepath.Join(GetDefaultYakitBaseTempDir(), fmt.Sprintf("temp-yaktest-%s.db", uuid.NewString()))
	db, err := createAndConfigDatabase(dbPath, SQLiteExtend)
	if err != nil {
		return "", nil, err
	}
	return dbPath, db, nil
}

func createAndConfigDatabase(path string, drivers ...string) (*gorm.DB, error) {
	return createAndConfigDatabaseWithOptions(path, defaultDatabaseOpenOptions(), drivers...)
}

// withDSNParams adds the parameters this package requires without replacing
// the ones the caller already provided.
//
// Both mysql:// and sqlite:// values can carry a query string. Appending
// "?charset=..." to such a DSN produced a second "?", and the driver then read
// the whole parameter list as one broken value. Parameters already present win,
// so a caller can override mode/parseTime/loc through the DSN.
func withDSNParams(dsn string, required url.Values) string {
	return mergeDSNParams(dsn, required, false)
}

// withMySQLDSNParams is withDSNParams for go-sql-driver/mysql DSNs. That
// driver looks for the parameter '?' only after the final '/', because the
// password part may itself contain '?'. Splitting at the first '?' in the
// whole DSN would move part of "user:pa?ss@host/db" into the query and break
// the connection.
func withMySQLDSNParams(dsn string, required url.Values) string {
	return mergeDSNParams(dsn, required, true)
}

func mergeDSNParams(dsn string, required url.Values, queryAfterLastSlash bool) string {
	sep := strings.Index(dsn, "?")
	if queryAfterLastSlash {
		sep = -1
		if slash := strings.LastIndex(dsn, "/"); slash >= 0 {
			if i := strings.Index(dsn[slash:], "?"); i >= 0 {
				sep = slash + i
			}
		}
	}

	base, query := dsn, ""
	if sep >= 0 {
		base, query = dsn[:sep], dsn[sep+1:]
	}

	merged, err := url.ParseQuery(query)
	if err != nil {
		// Leave an unparsable query string for the driver to report.
		return dsn
	}

	changed := false
	for key, values := range required {
		if _, ok := merged[key]; ok {
			continue
		}
		merged[key] = values
		changed = true
	}
	if !changed {
		return dsn
	}
	return base + "?" + merged.Encode()
}

func createAndConfigDatabaseWithOptions(path string, options databaseOpenOptions, drivers ...string) (*gorm.DB, error) {
	if path == "" {
		return nil, utils.Errorf("database path is empty")
	}
	// register sql-extend driver
	RegisterDriverOnce.Do(registerDriver)

	driver := DEFAULT_DRIVER
	if len(drivers) > 0 {
		driver = drivers[0]
	} else {
	}

	purePath := path
	switch driver {
	case SQLiteExtend, SQLite:
		cacheMode := "shared"
		if options.sqlitePrivateCache {
			cacheMode = "private"
		}
		syncMode := "OFF"
		if options.sqliteSynchronous != "" {
			syncMode = options.sqliteSynchronous
		}
		params := url.Values{
			"mode":          []string{"rwc"},
			"cache":         []string{cacheMode},
			"_busy_timeout": []string{strconv.Itoa(sqliteBusyTimeout(options))},
			"_synchronous":  []string{syncMode},
			"_cache_size":   []string{"8000"},
		}
		if options.sqliteTxLock != "" {
			params.Set("_txlock", options.sqliteTxLock)
		}
		path = withDSNParams(path, params)
	case MySQL:
		path = withMySQLDSNParams(path, url.Values{
			"charset":   {"utf8mb4"},
			"parseTime": {"True"},
			"loc":       {"Local"},
		})
	default:
	}

	var db *gorm.DB
	var err error
	if driver == damenggorm.Dialect {
		sqlDB, openErr := openDMSQLDatabase(path, damenggorm.OpenDB)
		if openErr != nil {
			return nil, openErr
		}
		db, err = gorm.Open(damenggorm.ORMName, sqlDB)
		if err != nil {
			_ = sqlDB.Close()
		}
	} else {
		db, err = openDatabase(driver, path, options)
	}
	if err != nil && (driver == SQLite || driver == SQLiteExtend) {
		log.Warnf("open database[%s] with driver[%s] failed: %s, try to check and fix it", purePath, driver, err)
		err = checkAndTryFixDatabase(purePath)
		if err != nil {
			return nil, err
		}
		db, err = openDatabase(driver, path, options)
	}
	if err != nil {
		return nil, err
	}
	configureMCPStdioDatabaseLogger(db)
	configureAndOptimizeDBWithOptions(driver, db, options)
	return db, nil
}

func openDatabase(driver, path string, options databaseOpenOptions) (*gorm.DB, error) {
	if (driver != SQLite && driver != SQLiteExtend) || options.sqliteDriver == "" {
		return gorm.Open(driver, path)
	}
	pool, err := sql.Open(options.sqliteDriver, path)
	if err != nil {
		return nil, err
	}
	db, err := gorm.Open(driver, pool)
	if err != nil {
		_ = pool.Close()
	}
	return db, err
}

func createSQLiteReadOnlyDatabase(path string, maxOpenConns int) (*gorm.DB, error) {
	if path == "" {
		return nil, utils.Errorf("database path is empty")
	}
	if maxOpenConns < 1 {
		return nil, utils.Errorf("read-only SQLite max open connections must be positive")
	}
	RegisterDriverOnce.Do(registerDriver)
	params := url.Values{
		"mode":          []string{"ro"},
		"cache":         []string{"private"},
		"_query_only":   []string{"1"},
		"_busy_timeout": []string{"10000"},
		"_cache_size":   []string{"8000"},
	}
	db, err := gorm.Open(SQLite, fmt.Sprintf("%s?%s", path, params.Encode()))
	if err != nil {
		return nil, err
	}
	configureMCPStdioDatabaseLogger(db)
	db.DB().SetConnMaxLifetime(time.Hour)
	db.DB().SetMaxOpenConns(maxOpenConns)
	db.DB().SetMaxIdleConns(maxOpenConns)
	if err := db.DB().Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// configureMCPStdioDatabaseLogger must run immediately after gorm.Open and
// before callers register callbacks. This GORM fork owns a logger independent
// from common/log and otherwise writes colored messages to stdout.
func configureMCPStdioDatabaseLogger(db *gorm.DB) {
	if db == nil || !log.IsMCPStdioLogging() {
		return
	}
	db.SetLogger(gorm.Logger{LogWriter: stdlog.New(os.Stderr, "\r\n", 0)})
}

func configureAndOptimizeDB(drive string, db *gorm.DB) {
	configureAndOptimizeDBWithOptions(drive, db, defaultDatabaseOpenOptions())
}

func configureAndOptimizeDBWithOptions(drive string, db *gorm.DB, options databaseOpenOptions) {
	if damenggorm.IsDialect(drive) {
		// The DM factory configures its pool before handing it to GORM. SSA
		// configures again after migration; preserve that caller-selected pool.
		if db.DB().Stats().MaxOpenConnections == 0 {
			defaultDMDatabasePool().apply(db.DB())
		}
		return
	}
	// reference: https://stackoverflow.com/questions/35804884/sqlite-concurrent-writing-performance
	db.DB().SetConnMaxLifetime(time.Hour)
	// SQLite must keep a single writer connection to avoid "database is locked" under concurrent writes.
	// For server databases (MySQL/Postgres), allow a small pool for throughput.
	switch drive {
	case SQLiteExtend, SQLite:
		maxOpenConns := options.sqliteMaxOpenConns
		if maxOpenConns < 1 {
			maxOpenConns = 1
		}
		db.DB().SetMaxOpenConns(maxOpenConns)
		db.DB().SetMaxIdleConns(maxOpenConns)
	default:
		db.DB().SetMaxOpenConns(20)
		db.DB().SetMaxIdleConns(10)
	}

	if drive == SQLiteExtend || drive == SQLite {
		syncMode := "OFF"
		if options.sqliteSynchronous != "" {
			syncMode = options.sqliteSynchronous
		}
		db.Exec("PRAGMA synchronous = " + syncMode + ";")
		// db.Exec("PRAGMA locking_mode = EXCLUSIVE;")
		// SQLite fixes the page size when it initializes the WAL database.
		// Both pragmas must reach the same physical connection.
		ctx := context.Background()
		if conn, err := db.DB().Conn(ctx); err == nil {
			var pages int
			if err := conn.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pages); err == nil && pages == 0 {
				pageSize := options.sqlitePageSize
				if pageSize == 0 {
					pageSize = 16384
				}
				if _, err := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA page_size=%d", pageSize)); err != nil {
					log.Warnf("set initial SQLite page size: %v", err)
				}
			}
			if _, err := conn.ExecContext(ctx, "PRAGMA journal_mode = WAL"); err != nil {
				log.Warnf("set SQLite journal mode: %v", err)
			}
			if options.sqliteWALAutocheckpointSet {
				var pageSize int
				if err := conn.QueryRowContext(ctx, "PRAGMA page_size").Scan(&pageSize); err == nil && pageSize > 0 {
					_, err = conn.ExecContext(ctx, fmt.Sprintf("PRAGMA wal_autocheckpoint=%d", checkpointPages(options.sqliteWALAutocheckpoint, pageSize)))
					if err != nil {
						log.Warnf("set SQLite checkpoint interval: %v", err)
					}
				}
			}
			conn.Close()
		}
		db.Exec("PRAGMA temp_store = MEMORY;")
		if options.sqliteCacheKiB > 0 {
			db.Exec(fmt.Sprintf("PRAGMA cache_size = %d;", -options.sqliteCacheKiB))
		} else {
			db.Exec("PRAGMA cache_size = 8000;")
		}
		db.Exec(fmt.Sprintf("PRAGMA busy_timeout = %d;", sqliteBusyTimeout(options)))
	}
}

func checkAndTryFixDatabase(path string) error {
	baseDir := filepath.Dir(path)
	if exist, err := utils.PathExists(baseDir); err != nil {
		log.Errorf("check dir[%v] if exist failed: %s", baseDir, err)
	} else if !exist {
		err = os.MkdirAll(baseDir, 0o777)
		if err != nil {
			log.Errorf("make dir[%v] failed: %s", baseDir, err)
		}
	}

	if runtime.GOOS == "darwin" {
		if permutil.IsFileUnreadAndUnWritable(path) {
			log.Infof("打开数据库[%s]遇到权限问题，尝试自主修复数据库权限错误", path)
			if err := permutil.DarwinSudo(
				"chmod +rw "+strconv.Quote(path),
				permutil.WithVerbose(fmt.Sprintf("修复 Yakit 数据库[%s]权限", path)),
			); err != nil {
				log.Errorf("sudo chmod +rw %v failed: %v", strconv.Quote(path), err)
			}
			if permutil.IsFileUnreadAndUnWritable(path) {
				log.Errorf("No Permission for %v", path)
			}
		}
	}
	{
		if utils.IsDir(path) {
			if utils.IsSubPath(path, GetDefaultYakitBaseDir()) {
				os.RemoveAll(path)
			} else {
				path = fmt.Sprintf("%s-%s.db", path, utils.RandNumberStringBytes(5))
			}
		}
	}
	err := os.Chmod(path, 0o666)
	if err != nil {
		log.Errorf("chmod +rw failed: %s", err)
	}
	return nil
}

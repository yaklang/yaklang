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
	"github.com/yaklang/yaklang/common/utils/yakitenv"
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

// ResolveLocalSQLiteDatabasePath extracts the local filesystem path from a
// SQLite path or URI (e.g. sqlite:///path, file:/path?mode=rw). It returns an
// empty string for empty inputs, in-memory databases, or non-SQLite DSNs
// (mysql://, postgres://, dm://, etc.).
func ResolveLocalSQLiteDatabasePath(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(raw), "file:") {
		pathPart, query, _ := strings.Cut(raw[len("file:"):], "?")
		if q, err := url.ParseQuery(query); err == nil && strings.EqualFold(q.Get("mode"), "memory") {
			return ""
		}
		if strings.HasPrefix(pathPart, "//") {
			rest := pathPart[2:]
			slash := strings.IndexByte(rest, '/')
			if slash < 0 {
				return ""
			}
			if host := rest[:slash]; host != "" && !strings.EqualFold(host, "localhost") {
				return ""
			}
			pathPart = rest[slash:]
		}
		if unescaped, err := url.PathUnescape(pathPart); err == nil {
			pathPart = unescaped
		}
		if runtime.GOOS == "windows" && len(pathPart) >= 3 && pathPart[0] == '/' && pathPart[2] == ':' {
			pathPart = pathPart[1:]
		}
		if pathPart == "" || strings.EqualFold(pathPart, ":memory:") {
			return ""
		}
		return filepath.Clean(filepath.FromSlash(pathPart))
	}
	if scheme, rest, hasScheme := strings.Cut(raw, "://"); hasScheme {
		if !strings.EqualFold(scheme, "sqlite") && !strings.EqualFold(scheme, "sqlite3") {
			return ""
		}
		raw = rest
	}
	raw, _, _ = strings.Cut(raw, "?")
	raw = strings.TrimSpace(raw)
	if runtime.GOOS == "windows" && len(raw) >= 3 && raw[0] == '/' && raw[2] == ':' {
		raw = raw[1:]
	}
	if raw == "" || strings.EqualFold(raw, ":memory:") {
		return ""
	}
	return filepath.Clean(raw)
}

// IsRemoteDatabaseDSN reports whether raw is a non-SQLite database URL
// (mysql://, postgres://, dm://, etc.) rather than a local SQLite file path.
func IsRemoteDatabaseDSN(raw string) bool {
	raw = strings.TrimSpace(raw)
	return strings.Contains(raw, "://") && ResolveLocalSQLiteDatabasePath(raw) == ""
}

// LocalSQLitePathKey returns a canonical map key for a local SQLite database
// path/URI, or "" for empty, in-memory, or remote DSNs.
func LocalSQLitePathKey(raw string) string {
	p := ResolveLocalSQLiteDatabasePath(raw)
	if p == "" {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.ToLower(p)
	}
	return p
}

// SameLocalSQLiteDatabasePath reports whether two SQLite paths/URIs refer to
// the same local database file.
func SameLocalSQLiteDatabasePath(a, b string) bool {
	return yakitenv.SamePath(ResolveLocalSQLiteDatabasePath(a), ResolveLocalSQLiteDatabasePath(b))
}

type sqliteHandleEntry struct {
	readers map[*gorm.DB]struct{}
	writers map[*gorm.DB]struct{}
}

type sqliteHandleRegistry struct {
	mu      sync.Mutex
	current string
	byPath  map[string]*sqliteHandleEntry
}

func (r *sqliteHandleRegistry) track(rawPath string, writer, reader *gorm.DB) {
	key := LocalSQLitePathKey(rawPath)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.current = key
	if key == "" || (writer == nil && reader == nil) {
		return
	}
	if r.byPath == nil {
		r.byPath = make(map[string]*sqliteHandleEntry)
	}
	entry := r.byPath[key]
	if entry == nil {
		entry = &sqliteHandleEntry{
			readers: make(map[*gorm.DB]struct{}),
			writers: make(map[*gorm.DB]struct{}),
		}
		r.byPath[key] = entry
	}
	if writer != nil {
		entry.writers[writer] = struct{}{}
	}
	if reader != nil && reader != writer {
		entry.readers[reader] = struct{}{}
	}
}

func (r *sqliteHandleRegistry) clearCurrent() {
	r.mu.Lock()
	r.current = ""
	r.mu.Unlock()
}

func (r *sqliteHandleRegistry) currentKey() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.current
}

func (r *sqliteHandleRegistry) closeByPath(rawPath string) error {
	key := LocalSQLitePathKey(rawPath)
	if key == "" {
		return nil
	}
	var readers, writers []*gorm.DB
	r.mu.Lock()
	if entry := r.byPath[key]; entry != nil {
		for db := range entry.readers {
			readers = append(readers, db)
		}
		for db := range entry.writers {
			writers = append(writers, db)
		}
		delete(r.byPath, key)
	}
	if r.current == key {
		r.current = ""
	}
	r.mu.Unlock()
	return closeGormHandles(readers, writers)
}

func (r *sqliteHandleRegistry) resetForTest() {
	r.mu.Lock()
	entries := r.byPath
	r.byPath = nil
	r.current = ""
	r.mu.Unlock()
	for _, entry := range entries {
		for db := range entry.readers {
			_ = db.Close()
		}
		for db := range entry.writers {
			_ = db.Close()
		}
	}
}

func closeGormHandles(readers, writers []*gorm.DB) error {
	var errs []error
	// Close read-only pools before writers so WAL/SHM mappings release cleanly.
	for _, db := range readers {
		if db != nil {
			errs = append(errs, db.Close())
		}
	}
	for _, db := range writers {
		if db != nil {
			errs = append(errs, db.Close())
		}
	}
	return utils.JoinErrors(errs...)
}

// DatabaseDeleteStage describes how far local SQLite file cleanup progressed.
type DatabaseDeleteStage int

const (
	// DatabaseDeleteStageNone indicates the main database file still exists on
	// disk; sidecar recovery files (-wal/-shm/-journal) were left untouched so
	// committed data in WAL/journal remains intact and the database can reopen.
	DatabaseDeleteStageNone DatabaseDeleteStage = iota
	// DatabaseDeleteStageMainDeletedSidecarPending indicates the main database
	// file has been removed (so the database is no longer reopenable), while one
	// or more sidecar files (-wal/-shm/-journal) could not be removed yet and
	// remain pending cleanup.
	DatabaseDeleteStageMainDeletedSidecarPending
	// DatabaseDeleteStageComplete indicates the main database file and all
	// sidecar files are absent from disk.
	DatabaseDeleteStageComplete
)

func removeSQLiteFile(target string, removeFn func(string) error) error {
	if removeFn != nil {
		err := removeFn(target)
		if err == nil || os.IsNotExist(err) {
			return nil
		}
		if _, statErr := os.Stat(target); os.IsNotExist(statErr) {
			return nil
		}
		return err
	}
	return utils.RetryWithExpBackOffEx(5, 20, func() error {
		if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	})
}

// DeleteDatabaseFileStagedWithRemover deletes a local SQLite database in two
// strict phases:
//  1. Remove the main database file first. If it cannot be removed and still
//     exists on disk, stop immediately without touching -wal/-shm/-journal so
//     uncheckpointed WAL commits or hot rollback journals are preserved.
//  2. Only after the main database file is absent, remove -wal, -shm, and
//     -journal sidecars, reporting DatabaseDeleteStageMainDeletedSidecarPending
//     if any sidecar remains.
func DeleteDatabaseFileStagedWithRemover(path string, removeFn func(string) error) (DatabaseDeleteStage, error) {
	path = ResolveLocalSQLiteDatabasePath(path)
	if path == "" {
		return DatabaseDeleteStageComplete, nil
	}
	if err := removeSQLiteFile(path, removeFn); err != nil {
		if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
			return DatabaseDeleteStageNone, err
		}
	}

	var sidecarErrs []error
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if err := removeSQLiteFile(path+suffix, removeFn); err != nil {
			sidecarErrs = append(sidecarErrs, err)
		}
	}
	if len(sidecarErrs) > 0 {
		return DatabaseDeleteStageMainDeletedSidecarPending, utils.JoinErrors(sidecarErrs...)
	}
	return DatabaseDeleteStageComplete, nil
}

func DeleteDatabaseFileStaged(path string) (DatabaseDeleteStage, error) {
	return DeleteDatabaseFileStagedWithRemover(path, nil)
}

func DeleteDatabaseFile(path string) error {
	_, err := DeleteDatabaseFileStaged(path)
	return err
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

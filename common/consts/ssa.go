package consts

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"sync/atomic"

	"github.com/google/uuid"

	_ "github.com/yaklang/gorm/dialects/mysql"
	_ "github.com/yaklang/gorm/dialects/postgres"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/damenggorm"

	"github.com/yaklang/gorm"
)

const EmbedSfBuildInRuleKey = "e18179b8cbbea727589cd210c8204306"

const (
	ENV_SSA_DATABASE_RAW = "SSA_DATABASE_RAW"
	// ENV_SSA_DB_SKIP_MIGRATE disables SSA DB AutoMigrate/patches for this process.
	// This is useful when using a read-only SSA-IR DB DSN on scan-only nodes.
	ENV_SSA_DB_SKIP_MIGRATE = "SSA_DB_SKIP_MIGRATE"
)

const (
	ssaSQLiteDriver       = "yak_ssa_sqlite3"
	ssaSQLiteMaxOpenConns = 4
	ssaSQLiteSynchronous  = "NORMAL"
	ssaSQLiteTxLock       = "immediate"
	// Smaller pages limit the WAL bytes touched by a sparse update. Existing
	// databases keep the page size they were created with.
	ssaSQLitePageSize = 4096
	// Instruction batches can hold the write lock for well over the generic
	// 10s busy_timeout. SSA waits 60s so the other store retries inside SQLite
	// instead of failing with "database is locked".
	ssaSQLiteBusyTimeoutMS = 60000
	// Without a journal_size_limit the WAL file keeps its high-water size
	// forever. A checkpoint then has to walk that whole file on every pass,
	// which is what pinned scans when the disk was already busy. 64MiB matches
	// the cap the project-database tuner uses.
	ssaSQLiteJournalSizeLimitBytes int64 = 64 * 1024 * 1024
	// SQLite gives each connection its own page cache. Size it for a write
	// batch while leaving headroom for concurrent compile and scan readers.
	ssaSQLiteCacheKiB  int64 = 16 * 1024
	ssaSQLiteMmapBytes int64 = 64 * 1024 * 1024
	// 100000 pages is about 400MB. hue-cache-01 checkpointed every ~80MB and
	// rewrote the growing file (2127s). Turning the checkpoint off entirely
	// (hue-wal-01) let the WAL reach 13GB and made compile reads slower, so the
	// run was already behind at review 100%. 400MB is the middle: fewer copies
	// than 80MB, without a multi-gigabyte WAL for readers to scan.
	ssaSQLiteWALAutocheckpoint = 100000
)

var (
	SSA_PROJECT_DB_RAW     = "default-yakssa.db"
	SSA_PROJECT_DB_DIALECT = SQLiteExtend
	ssaDatabase            atomic.Pointer[gorm.DB]
	ssaDBHandles           sqliteHandleRegistry
)

const (
	SSA_PROJECT_YAKIT_DB_RAW       = "default-yakitssa.db" // 前端是yakit使用这个名字
	SSA_PROJECT_Default_DB_DEFAULT = "default-yakssa.db"   // yakit和命令行使用这个名字
)

func GetSSADatabaseInfoFromEnv() string {
	raw := os.Getenv(ENV_SSA_DATABASE_RAW)
	return raw
}

// ssaDatabasePathPolicy decides what string the driver receives for
// SSA_PROJECT_DB_RAW. SQLite opens a file, so a relative path has to be
// resolved against the Yakit base dir; every other dialect receives a
// connection string, which must reach the driver verbatim.
type ssaDatabasePathPolicy interface {
	ResolvePath(baseDir, raw string) string
}

// sqlitePathPolicy resolves the only dialect whose DSN is a filesystem path.
type sqlitePathPolicy struct{}

func (sqlitePathPolicy) ResolvePath(baseDir, raw string) string {
	// A file: URI is not a path. Joining it would turn the scheme into a
	// directory name and drop the query, so the driver would open the file
	// read-write even though the URI says mode=ro.
	if isFileURI(raw) || filepath.IsAbs(raw) {
		return raw
	}
	return filepath.Join(baseDir, raw)
}

// dsnPathPolicy leaves connection strings untouched.
type dsnPathPolicy struct{}

func (dsnPathPolicy) ResolvePath(_, raw string) string { return raw }

// ssaDatabasePathPolicyFor is the single place that maps a dialect name to its
// path semantics.
func ssaDatabasePathPolicyFor(dialect string) ssaDatabasePathPolicy {
	switch dialect {
	case SQLiteExtend, SQLite:
		return sqlitePathPolicy{}
	default:
		return dsnPathPolicy{}
	}
}

func GetSSADataBaseInfo() (string, string) {
	SSA_PROJECT_DB_RAW = ssaDatabasePathPolicyFor(SSA_PROJECT_DB_DIALECT).
		ResolvePath(GetDefaultYakitBaseDir(), SSA_PROJECT_DB_RAW)
	return SSA_PROJECT_DB_DIALECT, SSA_PROJECT_DB_RAW
}

// isFileURI reports whether raw is a file: URI. The prefix has to reach the
// driver: SQLite parses parameters such as mode=ro itself, while the driver
// strips everything after '?' from a plain path.
func isFileURI(raw string) bool {
	const prefix = "file:"
	return len(raw) >= len(prefix) && strings.EqualFold(raw[:len(prefix)], prefix)
}

// parseDatabaseURL maps SSA_DATABASE_RAW to the gorm driver and the DSN that
// driver receives. A value without a scheme is a SQLite file path; a value
// with "://" must name a driver this build supports.
//
// An unknown scheme is an error. It used to fall back to SQLite with the whole
// string as a path, so a mistyped DSN silently created a local database and
// the process looked healthy while writing IR somewhere nobody expected.
func parseDatabaseURL(raw string) (string, string, error) {
	raw = strings.TrimSpace(raw)
	// A SQLite URI is passed through unchanged (with a lowercased scheme,
	// because the driver matches "file:" case-sensitively). SQLite understands
	// the query itself: rewriting file:///tmp/ssa.db?mode=ro as a path would
	// make the driver drop the query and open the database read-write.
	if isFileURI(raw) {
		return SQLiteExtend, "file:" + raw[len("file:"):], nil
	}

	parts := strings.SplitN(raw, "://", 2)
	if len(parts) != 2 {
		// No scheme: a SQLite database file.
		return SQLiteExtend, raw, nil
	}

	scheme := strings.ToLower(strings.TrimSpace(parts[0]))
	connectionDetails := parts[1]
	switch scheme {
	case "sqlite", "sqlite3":
		return SQLiteExtend, connectionDetails, nil
	case "mysql":
		return MySQL, connectionDetails, nil
	case "postgres", "postgresql":
		// Keep the full raw string to preserve the URL scheme. lib/pq and gorm
		// both accept URL DSNs like postgres://user:pass@host:5432/db?sslmode=disable
		return Postgres, raw, nil
	case "dm":
		return damenggorm.Dialect, raw, nil
	default:
		return "", "", fmt.Errorf(
			"unsupported SSA database URL scheme %q: use a file path or file:, sqlite://, mysql://, postgres://, dm://",
			scheme,
		)
	}
}

// SetSSADatabaseInfo points this process at raw as its SSA database. On error
// the previous configuration is left untouched, so a bad value cannot quietly
// redirect IR to a default local file.
//
// Callers that ignore the returned error still compile; the error is what
// distyak and the CLI surface instead of failing later with an unrelated
// "failed to open" message.
func SetSSADatabaseInfo(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}

	dialect, connectionDetails, err := parseDatabaseURL(raw)
	if err != nil {
		// The DSN can carry a password, so only the error (scheme only) is logged.
		log.Errorf("invalid SSA database configuration: %v", err)
		return err
	}
	SSA_PROJECT_DB_DIALECT = dialect
	SSA_PROJECT_DB_RAW = connectionDetails
	return nil
}

func SetGormSSAProjectDatabaseByInfo(raw string) error {
	if err := SetSSADatabaseInfo(raw); err != nil {
		return err
	}
	db, err := CreateSSAProjectDatabaseRaw(raw)
	if err != nil {
		return err
	}
	// Debug telemetry profiles this explicitly redirected file directly.
	if strings.EqualFold(filepath.Base(raw), "ssadb.db") {
		db = db.Set("ssa:standalone-debug", true)
	}
	SetGormSSAProjectDatabase(db)
	return nil
}

func CreateSSAProjectDatabaseRaw(raw string) (*gorm.DB, error) {
	dialect, path, err := parseDatabaseURL(raw)
	if err != nil {
		return nil, err
	}
	return CreateSSAProjectDatabase(dialect, path)
}

func CreateSSAProjectDatabase(dialect, path string) (*gorm.DB, error) {
	options := ssaDatabaseOpenOptions()
	db, err := createAndConfigDatabaseWithOptions(path, options, dialect)
	if err != nil {
		return nil, err
	}
	// SSA-IR DB may be accessed with a read-only credential (scan-only nodes).
	// In that case, AutoMigrate would fail even if the schema already exists.
	if !utils.InterfaceToBoolean(os.Getenv(ENV_SSA_DB_SKIP_MIGRATE)) {
		// A store already at the current schema version needs no migration at
		// all: one version read and the handle is ready. Every DDL step below
		// (AutoMigrate, index checks, column-type probes) is a catalog round
		// trip, and a remote database pays it on every open.
		satisfied, versionErr := schema.SchemaVersionSatisfied(db, schema.KEY_SCHEMA_SSA_DATABASE)
		if versionErr != nil {
			// Only "no version row yet" means migrate. A failed read is not a
			// fresh store: running AutoMigrate and the patches would repeat the
			// DDL the gate exists to skip and hide the real failure, so refuse
			// the handle instead of guessing.
			if closeErr := db.Close(); closeErr != nil {
				log.Warnf("close SSA database %q after its version read failed: %v", path, closeErr)
			}
			return nil, fmt.Errorf("read SSA schema version of %q: %w", path, versionErr)
		}
		if !satisfied {
			fatal, clean := migrateSSADatabase(db, path)
			if fatal != nil {
				if closeErr := db.Close(); closeErr != nil {
					log.Warnf("close SSA database %q after a required patch failed: %v", path, closeErr)
				}
				return nil, fatal
			}
			// Only a clean run records the version. A logged-and-skipped failure
			// must be retried on the next open instead of being frozen in place.
			if clean {
				if err := schema.MarkSchemaVersion(db, schema.KEY_SCHEMA_SSA_DATABASE); err != nil {
					log.Warnf("record SSA schema version of %q failed: %v", path, err)
				}
			}
		}
	}
	configureAndOptimizeDBWithOptions(dialect, db, options)
	return db, nil
}

// migrateSSADatabase creates the registered tables and runs the patches. It
// returns fatal when the store cannot serve writes, and clean when every step
// succeeded and the schema version may be recorded.
func migrateSSADatabase(db *gorm.DB, path string) (fatal error, clean bool) {
	// A failed table creation must not be silent: a database opened without
	// ir_codes or the const pool used to report success and then fail inside
	// unrelated queries. It must not stop the process either -- a read-only or
	// partially migrated database is still usable for the tables that do exist.
	if err := schema.AutoMigrateChecked(db, schema.KEY_SCHEMA_SSA_DATABASE); err != nil {
		log.Errorf("migrate SSA database %q failed, continuing with the tables that exist: %v", path, err)
		return nil, false
	}
	// Patch failures are reported, not swallowed. A failed optional index
	// upgrade keeps its previous index and rows, so the database stays open for
	// reads. A required patch (the type upsert conflict target) is different:
	// without it every type write fails, so refuse to hand out the handle
	// instead of letting a compile fail late.
	if err := schema.ApplyPatchesChecked(db, schema.KEY_SCHEMA_SSA_DATABASE); err != nil {
		log.Errorf("patch SSA database %q incomplete: %v", path, err)
		if errors.Is(err, schema.ErrRequiredSchemaPatch) {
			return fmt.Errorf("SSA database %q cannot serve writes: %w (set %s=1 only for read-only access)", path, err, ENV_SSA_DB_SKIP_MIGRATE), false
		}
		return nil, false
	}
	if db.Error != nil {
		log.Errorf("patch SSA database %q failed, continuing: %v", path, db.Error)
		return nil, false
	}
	return nil, true
}

func ssaDatabaseOpenOptions() databaseOpenOptions {
	// SSA-only SQLite open settings. Project/general DBs keep
	// defaultDatabaseOpenOptions() (single connection, synchronous=OFF,
	// no _txlock). Injected via databaseOpenOptions so database.go stays generic.
	return databaseOpenOptions{
		sqliteMaxOpenConns: ssaSQLiteMaxOpenConns,
		sqlitePrivateCache: true,
		// Batched upserts journal page preimages so a failed statement can
		// roll back within its transaction. Keep these short-lived pages in memory.
		sqliteTempInMemory:          true,
		sqliteDriver:                ssaSQLiteDriver,
		sqlitePageSize:              ssaSQLitePageSize,
		sqliteSynchronous:           ssaSQLiteSynchronous,
		sqliteTxLock:                ssaSQLiteTxLock,
		sqliteBusyTimeoutMS:         ssaSQLiteBusyTimeoutMS,
		sqliteJournalSizeLimitBytes: ssaSQLiteJournalSizeLimitBytes,
		sqliteCacheKiB:              ssaSQLiteCacheKiB,
		sqliteMmapBytes:             ssaSQLiteMmapBytes,
		sqliteWALAutocheckpoint:     ssaSQLiteWALAutocheckpoint,
		sqliteWALAutocheckpointSet:  true,
	}
}

func GetTempSSADataBase() (*gorm.DB, error) {
	path := filepath.Join(GetDefaultYakitBaseTempDir(), fmt.Sprintf("temp-yakssa-%s.db", uuid.NewString()))
	return CreateSSAProjectDatabase(SQLiteExtend, path)
}

func SetGormSSAProjectDatabase(db *gorm.DB) {
	// schema 里的句柄只是这里的镜像，一起赋值。
	schema.SetDefaultSSADatabase(db)
	ssaDatabase.Store(db)
	if SSA_PROJECT_DB_DIALECT == SQLiteExtend || SSA_PROJECT_DB_DIALECT == SQLite {
		ssaDBHandles.track(SSA_PROJECT_DB_RAW, db, nil)
	} else {
		ssaDBHandles.clearCurrent()
	}
}

// IsCurrentSSAProjectDatabasePath reports whether raw matches the currently
// bound SSA SQLite database path without triggering lazy initialization.
func IsCurrentSSAProjectDatabasePath(raw string) bool {
	if currentKey := ssaDBHandles.currentKey(); currentKey != "" {
		return currentKey == LocalSQLitePathKey(raw)
	}
	if ssaDatabase.Load() != nil && (SSA_PROJECT_DB_DIALECT == SQLiteExtend || SSA_PROJECT_DB_DIALECT == SQLite) {
		return SameLocalSQLiteDatabasePath(SSA_PROJECT_DB_RAW, raw)
	}
	return false
}

// CloseCurrentSSAProjectDatabase closes the currently bound SSA database handle.
func CloseCurrentSSAProjectDatabase() error {
	db := ssaDatabase.Load()
	if db == nil {
		return nil
	}
	var trackErr error
	if cur := ssaDBHandles.currentKey(); cur != "" {
		trackErr = ssaDBHandles.closeByPath(cur)
	}
	return utils.JoinErrors(trackErr, db.Close())
}

// CloseSSAProjectDatabaseByPath closes all tracked SSA SQLite handles (current
// and previous generations) referencing the given path.
func CloseSSAProjectDatabaseByPath(raw string) error {
	return ssaDBHandles.closeByPath(raw)
}

func GetGormSSAProjectDataBase() *gorm.DB {
	if db := ssaDatabase.Load(); db != nil {
		return db
	}
	initYakitDatabase()
	return ssaDatabase.Load()
}

type shardConnector struct {
	profile atomic.Pointer[shardConnectionProfile]
}
type shardConnectionProfile struct {
	initSQL []string
	driver  driver.Driver
	dsn     string
}

func (c *shardConnector) Driver() driver.Driver { return c.profile.Load().driver }
func (c *shardConnector) Connect(ctx context.Context) (driver.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p := c.profile.Load()
	conn, err := p.driver.Open(p.dsn)
	if err != nil {
		return nil, err
	}
	for _, q := range p.initSQL {
		if _, err := conn.(driver.Execer).Exec(q, nil); err != nil {
			conn.Close()
			return nil, err
		}
	}
	return conn, nil
}

// ConstrainedSSAShardMemory reports whether readers and writers need to
// limit native memory in addition to the Go heap. Recheck on each open
// because a process can change its soft limit between compilations.
func ConstrainedSSAShardMemory() bool { return debug.SetMemoryLimit(-1) <= 4<<30 }

func shardProfile(path string, building bool) (*shardConnectionProfile, error) {
	RegisterDriverOnce.Do(registerDriver)
	filePath := filepath.ToSlash(path)
	if filepath.VolumeName(path) != "" {
		filePath = "/" + filePath
	}
	uri := url.URL{Scheme: "file", Path: filePath}
	opts := url.Values{"mode": {"ro"}, "cache": {"private"}, "_busy_timeout": {"30000"}, "_synchronous": {"NORMAL"}}
	cacheSizeKiB := 32768
	mmapBytes := 256 << 20
	if building {
		cacheSizeKiB = 65536
		opts.Set("mode", "rw")
		opts.Set("_journal_mode", "MEMORY")
		opts.Set("_locking_mode", "EXCLUSIVE")
		opts.Set("_synchronous", "OFF")
	} else if ConstrainedSSAShardMemory() {
		// A sealed shard can open four independent SQLite readers. Their
		// mapped pages and page caches are outside the Go memory budget.
		// Apply the same limits both at seal and on a fresh process reopen.
		cacheSizeKiB = 8192
		mmapBytes = 0
	}
	uri.RawQuery = opts.Encode()
	source, err := sql.Open(SQLiteExtend, uri.String())
	if err != nil {
		return nil, err
	}
	defer source.Close()
	return &shardConnectionProfile{
		initSQL: []string{
			"PRAGMA temp_store=MEMORY;",
			fmt.Sprintf("PRAGMA cache_size=-%d;", cacheSizeKiB),
			fmt.Sprintf("PRAGMA mmap_size=%d;", mmapBytes),
		},
		driver: source.Driver(),
		dsn:    uri.String(),
	}, nil
}

// OpenSSAProgramShard keeps GORM scopes valid after a generation is sealed.
// Closing idle connections at the save barrier releases SQLite's exclusive lock.
func OpenSSAProgramShard(path string, building bool, extraInitSQL ...string) (*gorm.DB, error) {
	profile, err := shardProfile(path, building)
	if err != nil {
		return nil, err
	}
	profile.initSQL = append(profile.initSQL, extraInitSQL...)
	connector := &shardConnector{}
	connector.profile.Store(profile)
	pool := sql.OpenDB(connector)
	connections := 4
	if building {
		connections = 1
	}
	pool.SetMaxOpenConns(connections)
	pool.SetMaxIdleConns(connections)
	db, err := gorm.Open(SQLite, pool)
	if err != nil {
		pool.Close()
		return nil, err
	}
	return db.Set("ssa:shard:connector", connector), nil
}

func SealSSAProgramShard(db *gorm.DB, path string) error {
	value, ok := db.Get("ssa:shard:connector")
	if !ok {
		return fmt.Errorf("missing shard connector")
	}
	profile, err := shardProfile(path, false)
	if err != nil {
		return err
	}
	pool := db.DB()
	pool.SetMaxIdleConns(0)
	if pool.Stats().InUse != 0 {
		return fmt.Errorf("shard writer still in use")
	}
	value.(*shardConnector).profile.Store(profile)
	pool.SetMaxOpenConns(4)
	pool.SetMaxIdleConns(4)
	return nil
}

// newSSARegexp keeps one compiled expression per SSA SQLite connection.
// SQLite invokes REGEXP once per row with the same pattern during a pool
// scan. An unbounded cache keyed by user input would live past the query.
func newSSARegexp() func(string, string) (bool, error) {
	var last atomic.Pointer[regexp.Regexp]
	return func(pattern, text string) (bool, error) {
		re := last.Load()
		if re == nil || re.String() != pattern {
			var err error
			re, err = regexp.Compile(pattern)
			if err != nil {
				return false, err
			}
			// Do not pin large expressions on an idle database connection.
			if len(pattern) <= 1024 {
				last.Store(re)
			}
		}
		return re.MatchString(text), nil
	}
}

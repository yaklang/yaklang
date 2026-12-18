package ssadb

import (
	"container/list"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
)

const maxOpenShards = 8
const shardGenerationKey = "ssa:shard:generation"
const shardLifetimeKey = "ssa:shard:lifetime"

type ProgramShard struct {
	catalog, writer      *gorm.DB
	name, path, relative string
	indexes              []string
	published            bool
}
type shardBuildContext struct{}
type buildIdentity struct {
	catalog *sql.DB
	program string
}

var buildingPrograms sync.Map

func (s *ProgramShard) Context(ctx context.Context) context.Context {
	return context.WithValue(ctx, shardBuildContext{}, s)
}

func ProgramShardFromContext(ctx context.Context, name string) *ProgramShard {
	if ctx == nil {
		return nil
	}
	s, _ := ctx.Value(shardBuildContext{}).(*ProgramShard)
	if s != nil && s.name == name {
		return s
	}
	return nil
}

func (s *ProgramShard) Writer() *gorm.DB { return s.writer }

func catalogDirectory(db *gorm.DB) (string, error) {
	var file string
	if err := db.CommonDB().QueryRow("SELECT file FROM pragma_database_list WHERE name='main'").Scan(&file); err != nil {
		return "", err
	}
	if file == "" {
		return "", nil
	}
	return filepath.Dir(file), nil
}

// SQLiteStorageBytes counts the catalog and its published SQLite shard files.
func SQLiteStorageBytes(ctx context.Context, db *gorm.DB) (int64, bool) {
	if !schema.IsSQLite(db) {
		return 0, false
	}
	pool, ok := db.CommonDB().(*sql.DB)
	if !ok || pool == nil {
		return 0, false
	}
	var path string
	if err := pool.QueryRowContext(ctx, "SELECT file FROM pragma_database_list WHERE name='main'").Scan(&path); err != nil {
		return 0, false
	}
	path = filepath.Clean(path)
	if !filepath.IsAbs(path) {
		return 0, false
	}
	catalog, err := os.Stat(path)
	if err != nil || !catalog.Mode().IsRegular() {
		return 0, false
	}
	total := catalog.Size()
	dir := filepath.Dir(path)
	shards := filepath.Clean(filepath.Join(dir, "programs"))
	if rel, err := filepath.Rel(dir, shards); err != nil || rel != "programs" {
		return total, true
	}
	info, err := os.Lstat(shards)
	if err != nil || !info.IsDir() {
		return total, true
	}
	entries, _ := os.ReadDir(shards)
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) == ".ssadb" && entry.Type().IsRegular() {
			if info, err := entry.Info(); err == nil && info.Mode().IsRegular() {
				total += info.Size()
			}
		}
	}
	return total, true
}

// Paths stored in the catalog are portable and cannot select files outside
// its managed programs directory during garbage collection.
func managedShardPath(catalog *gorm.DB, rel string) (string, error) {
	dir, err := catalogDirectory(catalog)
	if err != nil {
		return "", err
	}
	return managedShardPathInDirectory(dir, rel)
}

func managedShardPathInDirectory(dir, rel string) (string, error) {
	p := filepath.FromSlash(rel)
	if !filepath.IsLocal(p) || filepath.Dir(p) != "programs" || filepath.Ext(p) != ".ssadb" {
		return "", fmt.Errorf("invalid IR shard path %q", rel)
	}
	if dir == "" {
		return "", fmt.Errorf("shard requires a file-backed catalog")
	}
	managed := filepath.Join(dir, "programs")
	info, err := os.Lstat(managed)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("invalid shard directory %q", managed)
	}
	return filepath.Join(dir, p), nil
}

// BeginProgramShard returns nil for catalogs that use the monolithic format.
func BeginProgramShard(db *gorm.DB, name string) (*ProgramShard, error) {
	if name == "" || !schema.IsSQLite(db) || os.Getenv("YAK_SSA_SINGLE_DB") == "1" {
		return nil, nil
	}
	if _, debug := db.Get("ssa:standalone-debug"); debug {
		return nil, nil
	}
	dir, err := catalogDirectory(db)
	if err != nil || dir == "" {
		return nil, err
	}
	if !db.Dialect().HasColumn(TableIrPrograms, "ir_db_path") {
		return nil, nil
	}
	programs := filepath.Clean(filepath.Join(dir, "programs"))
	if err = os.MkdirAll(programs, 0700); err != nil {
		return nil, err
	}
	rel := fmt.Sprintf("programs/%x_%s.ssadb", sha256.Sum256([]byte(name)), uuid.NewString())
	path, err := managedShardPath(db, rel)
	if err != nil {
		return nil, err
	}
	s := &ProgramShard{catalog: db, path: path, name: name, relative: rel}
	if _, busy := buildingPrograms.LoadOrStore(buildIdentity{db.DB(), name}, s); busy {
		return nil, fmt.Errorf("program %q already compiling", name)
	}
	ready := false
	defer func() {
		if !ready {
			s.Close()
		}
	}()
	file, err := os.OpenFile(path+".building", os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = file.Close(); err != nil {
		return nil, err
	}
	var settings []string
	// The private writer performs random writes. Pages mapped by SQLite
	// bypass the Go heap budget and duplicate the file cache. Sealing
	// replaces the private writer settings with read-only connections.
	if constrainedWriter() {
		settings = []string{
			"PRAGMA mmap_size=0;",
			"PRAGMA cache_size=-8192;",
			"PRAGMA temp_store=FILE;",
			"PRAGMA journal_mode=TRUNCATE;",
		}
	}
	db, err = consts.OpenSSAProgramShard(path+".building", true, settings...)
	if err != nil {
		return nil, err
	}
	shardReaders.Lock()
	s.writer = trackShardLifetimeLocked(db, path+".building", name).Set(shardGenerationKey, path)
	shardReaders.Unlock()
	if err = db.Exec("PRAGMA page_size=4096").Error; err != nil {
		return nil, err
	}
	// A shard is a fresh SQLite file, so the gate normally misses; it keeps a
	// reopened shard from re-running DDL it already has.
	if version, versionErr := readShardSchemaVersion(db); versionErr != nil {
		return nil, versionErr
	} else if version != currentIRSchemaVersion {
		if err = db.AutoMigrate(&IrCode{}, &IrType{}, &IrConst{}, &IrNamePool{}, &IrSource{}, &IrIndex{}, &IrOffset{},
			&IrMemObject{}, &IrMemOp{}, &IrAliasEdge{}).Error; err != nil {
			return nil, err
		}
		if err = writeShardSchemaVersion(db, currentIRSchemaVersion); err != nil {
			return nil, err
		}
	}
	if err = db.Exec("CREATE VIEW ssa_shard_identity AS SELECT " + sqlString(name) + " AS program_name").Error; err != nil {
		return nil, err
	}
	if err := ensureIRIndexes(db); err != nil {
		return nil, err
	}
	if db.Error != nil {
		return nil, db.Error
	}
	s.indexes, err = SuspendSecondaryIndexes(db)
	if err != nil {
		return nil, err
	}
	DropIrConstPool(name)
	ready = true
	return s, nil
}

func (s *ProgramShard) Close() {
	if s == nil {
		return
	}
	if !s.published {
		if err := discardShard(s.path + ".building"); err != nil {
			log.Errorf("remove incomplete generation: %v", err)
		}
	}
	buildingPrograms.CompareAndDelete(buildIdentity{s.catalog.DB(), s.name}, s)
}

func removeShardFiles(path string) error {
	var errs []error
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if err := os.Remove(path + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *ProgramShard) Publish(ctx context.Context, row *IrProgram) error {
	if row == nil || row.ProgramName != s.name {
		return fmt.Errorf("missing metadata for shard %q", s.name)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := RestoreSecondaryIndexes(s.writer, s.indexes); err != nil {
		return err
	}
	for _, statement := range []string{"PRAGMA optimize", "PRAGMA locking_mode=NORMAL", "PRAGMA journal_mode=WAL", "PRAGMA synchronous=NORMAL"} {
		if err := s.writer.Exec(statement).Error; err != nil {
			return err
		}
	}
	if err := consts.SealSSAProgramShard(s.writer, s.path); err != nil {
		return err
	}
	if err := os.Rename(s.path+".building", s.path); err != nil {
		return err
	}
	// Install the sealed writer before the catalog can expose the new path.
	shardReaders.Lock()
	lifetimes := shardLifetimes[s.path+".building"]
	delete(shardLifetimes, s.path+".building")
	lifetimes[s.name].path = s.path
	shardLifetimes[s.path] = lifetimes
	registerShardReaderLocked(s.path, s.writer)
	shardReaders.Unlock()
	var retired string
	err := s.catalog.Transaction(func(tx *gorm.DB) error {
		var old IrProgram
		err := tx.Where("program_name=?", s.name).First(&old).Error
		if err != nil && !gorm.IsRecordNotFoundError(err) {
			return err
		}
		if err == nil {
			if old.IrDBPath == "" {
				if err := deleteProgramCodeOnly(tx, s.name); err != nil {
					return err
				}
			} else {
				retired, err = managedShardPath(tx, old.IrDBPath)
				if err != nil {
					return err
				}
			}
			if err := deleteProgramAuditResult(tx, s.name); err != nil {
				return err
			}
			row.Model = old.Model
		}
		row.IrDBPath = s.relative
		// The new generation replaces the old one in the same transaction.
		// Only after the shard file is sealed and linked may a reader treat
		// the program as complete.
		row.CompileState = string(CompileStateFinished)
		if err := ctx.Err(); err != nil {
			return err
		}
		return tx.Save(row).Error
	})
	if err != nil {
		_ = discardShard(s.path)
		return err
	}
	// The catalog now points at a shard this process can read.
	invalidateSourceDirectory()
	s.published = true
	if retired != "" {
		if err := retireShard(retired); err != nil {
			log.Errorf("retire replaced shard: %v", err)
		}
	}
	forgetProgramCaches(s.name)
	return nil
}

// Eviction drains the physical SQLite connections. Existing GORM scopes can
// finish or reconnect without ever being handed a closed database/sql pool.
type shardPoolEntry struct {
	path string
	db   *gorm.DB
}

var shardReaders = struct {
	sync.Mutex
	recent list.List
	byPath map[string]*list.Element
}{byPath: make(map[string]*list.Element)}

// A staged rename may need a second pool with connection-local alias views.
// Both names belong to the same file and must drain before it is removed.
var shardLifetimes = make(map[string]map[string]*shardLifetime)
var retiringShards = make(map[string]bool)

type shardLifetime struct {
	path, name      string
	pool            *sql.DB
	refs, owners    int
	retired, closed bool
}

// GORM scopes keep an owner alive even after leaving the LRU. The lifetime
// holds only the pool, so neither this owner nor a program lease is rooted
// by the registry.
type shardPoolOwner struct{ lifetime *shardLifetime }

func bindShardLifetimeLocked(db *gorm.DB, lifetime *shardLifetime) *gorm.DB {
	lifetime.owners++
	owner := &shardPoolOwner{lifetime}
	runtime.SetFinalizer(owner, (*shardPoolOwner).release)
	return db.Set(shardGenerationKey, lifetime.path).
		Set(shardLifetimeKey, lifetime).Set("ssa:shard:owner", owner)
}

func trackShardLifetimeLocked(db *gorm.DB, path, name string) *gorm.DB {
	lifetime := &shardLifetime{path: path, name: name, pool: db.DB()}
	if shardLifetimes[path] == nil {
		shardLifetimes[path] = make(map[string]*shardLifetime)
	}
	shardLifetimes[path][name] = lifetime
	return bindShardLifetimeLocked(db, lifetime)
}

func (owner *shardPoolOwner) release() {
	shardReaders.Lock()
	defer shardReaders.Unlock()
	lifetime := owner.lifetime
	lifetime.owners--
	releaseIdleShardPoolLocked(lifetime)
}

func releaseIdleShardPoolLocked(lifetime *shardLifetime) {
	if lifetime.owners != 0 || lifetime.refs != 0 || lifetime.retired || lifetime.closed {
		return
	}
	lifetime.closed = true
	names := shardLifetimes[lifetime.path]
	delete(names, lifetime.name)
	if len(names) == 0 {
		delete(shardLifetimes, lifetime.path)
	}
	_ = closeShardPool(lifetime)
}

type shardLease struct{ lifetime *shardLifetime }

// RetainShard keeps the generation behind db alive until the returned
// function is called or becomes unreachable. Catalog handles require no lease.
func RetainShard(db *gorm.DB) func() {
	shardReaders.Lock()
	defer shardReaders.Unlock()
	return retainShardLocked(db)
}

func retainShardLocked(db *gorm.DB) func() {
	if db != nil {
		if value, ok := db.Get(shardLifetimeKey); ok {
			lifetime := value.(*shardLifetime)
			if !lifetime.closed {
				lifetime.refs++
				lease := &shardLease{lifetime}
				runtime.SetFinalizer(lease, (*shardLease).Release)
				return lease.Release
			}
		}
	}
	return func() {}
}

func (lease *shardLease) Release() {
	shardReaders.Lock()
	lifetime := lease.lifetime
	if lifetime == nil {
		shardReaders.Unlock()
		return
	}
	lease.lifetime = nil
	runtime.SetFinalizer(lease, nil)
	lifetime.refs--
	if lifetime.closed || !lifetime.retired || lifetime.refs != 0 {
		releaseIdleShardPoolLocked(lifetime)
		shardReaders.Unlock()
		return
	}
	pools, ready := detachRetiredShardLocked(lifetime.path, false)
	path := lifetime.path
	shardReaders.Unlock()
	if ready {
		if err := finishShardRetirement(path, pools); err != nil {
			log.Errorf("retire shard %q: %v", path, err)
		}
	}
}

func registerShardReaderLocked(path string, db *gorm.DB) *gorm.DB {
	evictShardReaderLocked(path)
	shardReaders.byPath[path] = shardReaders.recent.PushFront(shardPoolEntry{path, db})
	if shardReaders.recent.Len() > maxOpenShards {
		evictShardReaderLocked(shardReaders.recent.Back().Value.(shardPoolEntry).path)
	}
	return db
}

func evictShardReaderLocked(path string) {
	if entry := shardReaders.byPath[path]; entry != nil {
		shardReaders.recent.Remove(entry)
		delete(shardReaders.byPath, path)
		entry.Value.(shardPoolEntry).db.DB().SetMaxIdleConns(0)
	}
}

func openShardReader(path, name string) (*gorm.DB, error) {
	shardReaders.Lock()
	defer shardReaders.Unlock()
	return openShardReaderLocked(path, name)
}

func openShardReaderLocked(path, name string) (*gorm.DB, error) {
	if _, retired := retiringShards[path]; retired {
		return nil, fmt.Errorf("shard %q is retired", path)
	}
	lifetimes := shardLifetimes[path]
	for _, lifetime := range lifetimes {
		if lifetime.retired {
			return nil, fmt.Errorf("shard %q is retired", path)
		}
	}
	if entry := shardReaders.byPath[path]; entry != nil {
		db := entry.Value.(shardPoolEntry).db
		if lifetime, _ := db.Get(shardLifetimeKey); lifetime.(*shardLifetime).name == name {
			shardReaders.recent.MoveToFront(entry)
			return db, nil
		}
	}
	if lifetime := lifetimes[name]; lifetime != nil {
		db, err := gorm.Open(consts.SQLite, lifetime.pool)
		if err != nil {
			return nil, err
		}
		db = bindShardLifetimeLocked(db, lifetime)
		registerShardReaderLocked(path, db)
		lifetime.pool.SetMaxIdleConns(4)
		return db, nil
	}
	var initSQL []string
	if !strings.HasPrefix(filepath.Base(path), fmt.Sprintf("%x_", sha256.Sum256([]byte(name)))) {
		var err error
		initSQL, err = shardAliasViews(path, name)
		if err != nil {
			return nil, err
		}
	}
	db, err := consts.OpenSSAProgramShard(path, false, initSQL...)
	if err != nil {
		return nil, err
	}
	return registerShardReaderLocked(path, trackShardLifetimeLocked(db, path, name)), nil
}

func retireShard(path string) error {
	invalidateSourceDirectory()
	return removeRetiredShard(path, false)
}

func discardShard(path string) error {
	return removeRetiredShard(path, true)
}

func removeRetiredShard(path string, discard bool) error {
	shardReaders.Lock()
	if element := shardReaders.byPath[path]; element != nil {
		delete(shardReaders.byPath, path)
		shardReaders.recent.Remove(element)
	}
	pools, ready := detachRetiredShardLocked(path, discard)
	shardReaders.Unlock()
	if !ready {
		return nil
	}
	return finishShardRetirement(path, pools)
}

func detachRetiredShardLocked(path string, discard bool) ([]*shardLifetime, bool) {
	if retiringShards[path] {
		return nil, false
	}
	var pools []*shardLifetime
	var refs int
	for _, lifetime := range shardLifetimes[path] {
		lifetime.retired = true
		pools = append(pools, lifetime)
		refs += lifetime.refs
	}
	if refs != 0 && !discard {
		return nil, false
	}
	for _, lifetime := range pools {
		lifetime.closed = true
	}
	delete(shardLifetimes, path)
	retiringShards[path] = true
	return pools, true
}

func closeShardPool(lifetime *shardLifetime) error {
	generation := strings.TrimSuffix(lifetime.path, ".building")
	forgetProgramCaches(generation + "\x00" + lifetime.name)
	nativeSQLiteIrCodeProjections.Delete(lifetime.pool)
	constLookupHintCache.Delete(lifetime.pool)
	return lifetime.pool.Close()
}

func finishShardRetirement(path string, pools []*shardLifetime) error {
	var errs []error
	for _, lifetime := range pools {
		errs = append(errs, closeShardPool(lifetime))
	}
	err := removeShardFiles(path)
	shardReaders.Lock()
	if err == nil {
		delete(retiringShards, path)
	} else {
		retiringShards[path] = false
	}
	shardReaders.Unlock()
	return errors.Join(append(errs, err)...)
}

// OpenProgramDBWithLease resolves the current program and leases its shard
// under the same lock used for retirement.
func OpenProgramDBWithLease(name string) (*gorm.DB, func()) {
	catalog := GetDB()
	if name != "" && schema.IsSQLite(catalog) {
		ref, err := activeProgramShardReference(context.Background(), catalog, name)
		for err == nil && ref != "" {
			db, release := openProgramShardWithLease(catalog, name, ref)
			if db.Error == nil {
				return db, release
			}
			// A replacement may have retired the file after the catalog read.
			next, err := activeProgramShardReference(context.Background(), catalog, name)
			if err != nil || next == ref {
				return db, release
			}
			ref = next
		}
	}
	return legacyProgramDB(catalog, name), func() {}
}

// OpenProgramRowDBWithLease opens the generation described by row, so its
// metadata and lazy reads always refer to the same compilation.
func OpenProgramRowDBWithLease(row *IrProgram) (*gorm.DB, func()) {
	catalog := GetDB()
	if row.IrDBPath == "" {
		return legacyProgramDB(catalog, row.ProgramName), func() {}
	}
	return openProgramShardWithLease(catalog, row.ProgramName, row.IrDBPath)
}

func legacyProgramDB(catalog *gorm.DB, name string) *gorm.DB {
	if catalog == nil {
		return nil
	}
	return catalog.Set("ssa:catalog:legacy", true).Where("program_name = ?", name)
}

func openProgramShardWithLease(catalog *gorm.DB, name, ref string) (*gorm.DB, func()) {
	path, err := managedShardPath(catalog, ref)
	if err == nil {
		shardReaders.Lock()
		db, openErr := openShardReaderLocked(path, name)
		if openErr == nil {
			release := retainShardLocked(db)
			shardReaders.Unlock()
			return db.Where("program_name = ?", name), release
		}
		shardReaders.Unlock()
		err = openErr
	}
	failed := catalog.New()
	failed.AddError(err)
	return failed, func() {}
}

// Scanning SELECT * also reads catalogs from before ir_db_path was introduced.
func programIRDB(db *gorm.DB, name string) *gorm.DB {
	return programIRDBContext(context.Background(), db, name)
}

func programIRDBContext(ctx context.Context, db *gorm.DB, name string) *gorm.DB {
	if db == nil || name == "" || !schema.IsSQLite(db) {
		return db
	}
	if _, alreadyShard := db.Get(shardGenerationKey); alreadyShard {
		return db
	}
	if _, ok := db.CommonDB().(*sql.DB); !ok {
		return db
	}
	if _, ok := db.Get("ssa:catalog:legacy"); ok {
		return db
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ref, err := activeProgramShardReference(ctx, db, name)
	if err != nil || ref == "" {
		return db
	}
	return shardForRow(db, ref, name)
}

func activeProgramShardReference(ctx context.Context, db *gorm.DB, name string) (string, error) {
	pool, ok := db.CommonDB().(*sql.DB)
	if !ok || pool == nil {
		return "", nil
	}
	var ref sql.NullString
	err := pool.QueryRowContext(ctx, "SELECT ir_db_path FROM ir_programs WHERE program_name=? AND deleted_at IS NULL", name).Scan(&ref)
	if errors.Is(err, sql.ErrNoRows) || missingShardCatalogSchema(err) {
		return "", nil
	}
	return ref.String, err
}

func shardForRow(db *gorm.DB, rel, name string) *gorm.DB {
	path, err := managedShardPath(db, rel)
	if err == nil {
		var reader *gorm.DB
		reader, err = openShardReader(path, name)
		if err == nil {
			return reader
		}
	}
	failed := db.New()
	failed.AddError(err)
	return failed
}

func shardCacheKey(db *gorm.DB, name string) string {
	if db != nil {
		if generation, ok := db.Get(shardGenerationKey); ok {
			return generation.(string) + "\x00" + name
		}
	}
	return name
}

func invalidateSourceDirectory() {
	sourceDirectories.Lock()
	sourceDirectories.catalogs = make(map[string]*sourceDirectory)
	sourceDirectoryEpoch.Add(1)
	sourceDirectories.Unlock()
}

func sqlString(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// A staged rename changes only the catalog. Connection-local views expose the
// new public name and directory while the immutable generation retains the
// original hashes, instruction IDs, rows and indexes.
func shardAliasViews(file, name string) ([]string, error) {
	db, err := consts.OpenSSAProgramShard(file, false)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var old string
	if err = db.DB().QueryRow("SELECT program_name FROM ssa_shard_identity").Scan(&old); err != nil {
		return nil, err
	}
	if old == name {
		return nil, nil
	}
	oldName, publicName := sqlString(old), sqlString(name)
	const legacyRoot = `"program_name" = '/' AND "folder_path" = '/' AND "file_name" = `
	var hasLegacyRoot bool
	if old != "/" {
		err = db.DB().QueryRow(`SELECT EXISTS(SELECT 1 FROM main.ir_sources WHERE `+legacyRoot+`?)`, old).Scan(&hasLegacyRoot)
		if err != nil {
			return nil, err
		}
	}
	// Store one mapping per folder so predicates on the public path can seek
	// both the mapping and the physical source index. The recursive query
	// advances to the next distinct folder using the folder_path index.
	prefix := sqlString("/" + old + "/")
	statements := []string{
		`CREATE TEMP TABLE ssa_shard_source_paths (physical_path TEXT PRIMARY KEY, public_path TEXT NOT NULL) WITHOUT ROWID`,
		`CREATE INDEX idx_ssa_shard_source_public_path ON ssa_shard_source_paths(public_path)`,
		`WITH RECURSIVE paths(folder_path) AS (
			SELECT min(folder_path) FROM main.ir_sources
			UNION ALL
			SELECT (SELECT min(src.folder_path) FROM main.ir_sources AS src WHERE src.folder_path > paths.folder_path)
			FROM paths WHERE folder_path IS NOT NULL
		)
		INSERT INTO ssa_shard_source_paths
		SELECT folder_path, CASE WHEN substr(folder_path, 1, length(` + prefix + `)) = ` + prefix + `
			THEN ` + sqlString("/"+name+"/") + ` || substr(folder_path, length(` + prefix + `)+1)
			ELSE folder_path END
		FROM paths WHERE folder_path IS NOT NULL`,
	}
	for _, table := range []string{TableIrCodes, TableIrTypes, TableIrConstPool, TableIrNamePool, TableIrIndices, TableIrOffsets, TableIrSources} {
		rows, err := db.DB().Query("SELECT name FROM pragma_table_info(?) ORDER BY cid", table)
		if err != nil {
			return nil, err
		}
		var columns []string
		for rows.Next() {
			var c string
			if err = rows.Scan(&c); err != nil {
				rows.Close()
				return nil, err
			}
			expr := quoteSQLIdent(c)
			switch c {
			case "program_name":
				expr = publicName + ` AS "program_name"`
			case "folder_path":
				expr = `dirs.public_path AS "folder_path"`
			case "file_name":
				if table == TableIrSources {
					expr = "CASE WHEN folder_path='/' AND file_name=" + oldName + " THEN " + publicName + " ELSE file_name END AS file_name"
				}
			}
			columns = append(columns, expr)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		// The physical program predicate can use the leading column of the
		// composite indexes after SQLite flattens queries against the view.
		from := " FROM main." + quoteSQLIdent(table)
		if table == TableIrSources {
			from += ` JOIN temp.ssa_shard_source_paths AS dirs ON dirs.physical_path = ir_sources.folder_path`
		}
		query := "SELECT " + strings.Join(columns, ",") + from + " WHERE "
		ddl := "CREATE TEMP VIEW " + quoteSQLIdent(table) + " AS " + query + `"program_name" = ` + oldName
		if table == TableIrSources && hasLegacyRoot {
			// Keep preexisting root rows in a separate indexed branch.
			ddl += " UNION ALL " + query + legacyRoot + oldName
		}
		statements = append(statements, ddl)
	}
	return statements, nil
}

func programShardReference(db *gorm.DB, name string) (string, error) {
	if !schema.IsSQLite(db) {
		return "", nil
	}
	var rel sql.NullString
	err := db.CommonDB().QueryRow("SELECT ir_db_path FROM ir_programs WHERE program_name=?", name).Scan(&rel)
	if errors.Is(err, sql.ErrNoRows) || missingShardCatalogSchema(err) {
		return "", nil
	}
	return rel.String, err
}

func missingShardCatalogSchema(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "no such column: ir_db_path") || strings.Contains(err.Error(), "no such table: ir_programs"))
}

func deleteShardedProgram(db *gorm.DB, name string, removeRow bool) (bool, error) {
	ref, err := programShardReference(db, name)
	if ref == "" || err != nil {
		return false, err
	}
	path, err := managedShardPath(db, ref)
	if err != nil {
		return true, err
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := deleteProgramAuditResult(tx, name); err != nil {
			return err
		}
		var result *gorm.DB
		row := tx.Unscoped().Where("program_name=? AND ir_db_path=?", name, ref)
		if removeRow {
			if err := deleteProgramRiskAndScanTask(tx, name); err != nil {
				return err
			}
			result = row.Delete(&IrProgram{})
		} else {
			result = row.Model(&IrProgram{}).UpdateColumn("ir_db_path", "")
		}
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("shard generation changed while deleting %q", name)
		}
		return nil
	})
	if err != nil {
		return true, err
	}
	forgetProgramCaches(name)
	return true, retireShard(path)
}

// resetShardedProgramForCompile detaches the shard generation and marks the
// row compiling in one transaction, then retires the file. The catalog row is
// the only generation marker a reader can see, so it must never advertise a
// finished program after the IR file was detached.
func resetShardedProgramForCompile(db *gorm.DB, name, ref string) error {
	path, err := managedShardPath(db, ref)
	if err != nil {
		return err
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := deleteProgramAuditResult(tx, name); err != nil {
			return err
		}
		result := tx.Model(&IrProgram{}).
			Where("program_name=? AND ir_db_path=?", name, ref).
			UpdateColumns(map[string]any{
				"ir_db_path":    "",
				"compile_state": string(CompileStateCompiling),
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("shard generation changed while resetting %q", name)
		}
		return nil
	})
	if err != nil {
		return err
	}
	forgetProgramCaches(name)
	return retireShard(path)
}

type shardSourceLocation struct{ program, ref string }
type sourceDirectory struct {
	byHash, byName map[string]shardSourceLocation
	loaded         map[shardSourceLocation]bool
	// shardlessUntil bounds a negative shard answer. A compile publishes its
	// shard through this process and invalidates directly; the TTL covers a
	// catalog another process can publish into.
	shardlessUntil time.Time
}

const sourceDirectoryShardlessTTL = 2 * time.Second

func newSourceDirectory() *sourceDirectory {
	return &sourceDirectory{
		byHash: make(map[string]shardSourceLocation),
		byName: make(map[string]shardSourceLocation),
		loaded: make(map[shardSourceLocation]bool),
	}
}

var sourceDirectories = struct {
	sync.Mutex
	catalogs map[string]*sourceDirectory
}{catalogs: make(map[string]*sourceDirectory)}

// Load only path/hash columns once per catalog generation. File bodies stay on disk.
func shardForSource(catalog *gorm.DB, hash, file string) (*gorm.DB, error) {
	if !schema.IsSQLite(catalog) {
		return nil, gorm.ErrRecordNotFound
	}
	if _, ok := catalog.Get(shardGenerationKey); ok {
		return catalog, nil
	}
	var key string
	err := catalog.CommonDB().QueryRow("SELECT file FROM pragma_database_list WHERE name='main'").Scan(&key)
	if key == "" && err == nil {
		return nil, gorm.ErrRecordNotFound
	}
	if err != nil {
		return nil, err
	}
	// A catalog with no shard is the common case for single-database
	// compiles. Remember it per catalog file so an unresolved hash does not
	// repeat the ir_programs scan. Publishing or deleting a shard clears the
	// directory (invalidateSourceDirectory).
	sourceDirectories.Lock()
	shardless := sourceDirectories.catalogs[key] != nil && time.Now().Before(sourceDirectories.catalogs[key].shardlessUntil)
	sourceDirectories.Unlock()
	if shardless {
		return nil, gorm.ErrRecordNotFound
	}
	find := func(index *sourceDirectory) (shardSourceLocation, bool) {
		if index == nil {
			return shardSourceLocation{}, false
		}
		loc, ok := index.byHash[hash]
		if file != "" {
			loc, ok = index.byName[file]
		}
		return loc, ok
	}
	// Catalog queries can wait for a caller's write transaction. Run them
	// outside the directory lock so that transaction can also resolve sources.
	sourceDirectories.Lock()
	loc, ok := find(sourceDirectories.catalogs[key])
	sourceDirectories.Unlock()
	if ok {
		ref, err := programShardReference(catalog, loc.program)
		if err != nil {
			return nil, err
		}
		if ref == loc.ref {
			return shardForRow(catalog, ref, loc.program), nil
		}
	}
	var programs []IrProgram
	if err := catalog.New().Select("program_name,ir_db_path").Where("ir_db_path <> ''").Find(&programs).Error; err != nil {
		if missingShardCatalogSchema(err) {
			return nil, gorm.ErrRecordNotFound
		}
		return nil, err
	}
	if len(programs) == 0 {
		sourceDirectories.Lock()
		index := sourceDirectories.catalogs[key]
		if index == nil {
			index = newSourceDirectory()
			sourceDirectories.catalogs[key] = index
		}
		index.shardlessUntil = time.Now().Add(sourceDirectoryShardlessTTL)
		sourceDirectories.Unlock()
		return nil, gorm.ErrRecordNotFound
	}
	sourceDirectories.Lock()
	defer sourceDirectories.Unlock()
	index := sourceDirectories.catalogs[key]
	if index == nil {
		index = newSourceDirectory()
		sourceDirectories.catalogs[key] = index
	}
	for _, p := range programs {
		loc := shardSourceLocation{p.ProgramName, p.IrDBPath}
		path, err := managedShardPathInDirectory(filepath.Dir(key), loc.ref)
		if err != nil {
			return nil, err
		}
		if index.loaded[loc] {
			if found, ok := find(index); ok && found == loc {
				return openShardReader(path, loc.program)
			}
			continue
		}
		db, err := openShardReader(path, loc.program)
		if err != nil {
			return nil, err
		}
		rows, err := db.DB().Query("SELECT source_code_hash,folder_path,file_name FROM ir_sources")
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var hash, dir, name string
			if err := rows.Scan(&hash, &dir, &name); err != nil {
				rows.Close()
				return nil, err
			}
			if hash != "" {
				index.byHash[hash] = loc
			}
			index.byName[dir+name] = loc
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		index.loaded[loc] = true
		if found, ok := find(index); ok && found == loc {
			return db, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

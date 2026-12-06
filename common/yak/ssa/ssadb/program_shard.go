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

	"github.com/google/uuid"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
)

const maxOpenShards = 8
const shardGenerationKey = "ssa:shard:generation"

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
	if name == "" || !isSQLiteDB(db) || os.Getenv("YAK_SSA_SINGLE_DB") == "1" {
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
	if err = os.MkdirAll(filepath.Join(dir, "programs"), 0700); err != nil {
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
	db, err = consts.OpenSSAProgramShard(path+".building", true)
	if err != nil {
		return nil, err
	}
	s.writer = trackShardLifetime(db.Set(shardGenerationKey, path).Set("ssa:shard:name", name))
	if err = db.Exec("PRAGMA page_size=4096").Error; err != nil {
		return nil, err
	}
	if err = db.AutoMigrate(&IrCode{}, &IrType{}, &IrConst{}, &IrNamePool{}, &IrSource{}, &IrIndex{}, &IrOffset{}).Error; err != nil {
		return nil, err
	}
	if err = db.Exec("CREATE VIEW ssa_shard_identity AS SELECT " + sqlString(name) + " AS program_name").Error; err != nil {
		return nil, err
	}
	patchIrCodeIndex(db)
	patchIrTypeIndexes(db)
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
		if s.writer != nil {
			s.writer.Close()
		}
		if err := removeShardFiles(s.path + ".building"); err != nil {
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
		if err := ctx.Err(); err != nil {
			return err
		}
		return tx.Save(row).Error
	})
	if err != nil {
		_ = removeShardFiles(s.path)
		return err
	}
	s.published = true
	registerShardReader(s.path, s.writer)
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

type shardLifetime struct{ pool *sql.DB }

func trackShardLifetime(db *gorm.DB) *gorm.DB {
	lifetime := &shardLifetime{db.DB()}
	runtime.SetFinalizer(lifetime, func(owner *shardLifetime) {
		nativeSQLiteIrCodeProjections.Delete(owner.pool)
		constLookupHintCache.Delete(owner.pool)
		owner.pool.Close()
	})
	return db.Set("ssa:shard:lifetime", lifetime)
}

func registerShardReader(path string, db *gorm.DB) *gorm.DB {
	shardReaders.Lock()
	defer shardReaders.Unlock()
	return registerShardReaderLocked(path, db)
}
func registerShardReaderLocked(path string, db *gorm.DB) *gorm.DB {
	if elem := shardReaders.byPath[path]; elem != nil {
		shardReaders.recent.Remove(elem)
		elem.Value.(shardPoolEntry).db.DB().SetMaxIdleConns(0)
	}
	shardReaders.byPath[path] = shardReaders.recent.PushFront(shardPoolEntry{path, db})
	if shardReaders.recent.Len() > maxOpenShards {
		tail := shardReaders.recent.Back()
		old := tail.Value.(shardPoolEntry)
		shardReaders.recent.Remove(tail)
		delete(shardReaders.byPath, old.path)
		old.db.DB().SetMaxIdleConns(0)
	}
	return db
}
func openShardReader(path, name string) (*gorm.DB, error) {
	shardReaders.Lock()
	defer shardReaders.Unlock()
	if entry := shardReaders.byPath[path]; entry != nil {
		db := entry.Value.(shardPoolEntry).db
		if current, _ := db.Get("ssa:shard:name"); current == name {
			shardReaders.recent.MoveToFront(entry)
			return db, nil
		}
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
	return registerShardReaderLocked(path, trackShardLifetime(db.Set(shardGenerationKey, path).Set("ssa:shard:name", name))), nil
}
func retireShard(path string) error {
	invalidateSourceDirectory()
	shardReaders.Lock()
	defer shardReaders.Unlock()
	if element := shardReaders.byPath[path]; element != nil {
		delete(shardReaders.byPath, path)
		shardReaders.recent.Remove(element)
		if err := element.Value.(shardPoolEntry).db.Close(); err != nil {
			return err
		}
	}
	return removeShardFiles(path)
}

// Scanning SELECT * also reads catalogs from before ir_db_path was introduced.
func programIRDB(db *gorm.DB, name string) *gorm.DB {
	return programIRDBContext(context.Background(), db, name)
}
func programIRDBContext(ctx context.Context, db *gorm.DB, name string) *gorm.DB {
	if db == nil || name == "" || !isSQLiteDB(db) {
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
	var ref sql.NullString
	err := db.CommonDB().(*sql.DB).QueryRowContext(ctx, "SELECT ir_db_path FROM ir_programs WHERE program_name=? AND deleted_at IS NULL", name).Scan(&ref)
	if err != nil || ref.String == "" {
		return db
	}
	return shardForRow(db, ref.String, name)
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
	if !isSQLiteDB(db) {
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

type shardSourceLocation struct{ program, ref string }
type sourceDirectory struct {
	byHash, byName map[string]shardSourceLocation
	loaded         map[shardSourceLocation]bool
}

var sourceDirectories = struct {
	sync.Mutex
	catalogs map[string]*sourceDirectory
}{catalogs: make(map[string]*sourceDirectory)}

// Load only path/hash columns once per catalog generation. File bodies stay on disk.
func shardForSource(catalog *gorm.DB, hash, file string) (*gorm.DB, error) {
	if !isSQLiteDB(catalog) {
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
	sourceDirectories.Lock()
	defer sourceDirectories.Unlock()
	index := sourceDirectories.catalogs[key]
	if index == nil {
		index = &sourceDirectory{make(map[string]shardSourceLocation), make(map[string]shardSourceLocation), make(map[shardSourceLocation]bool)}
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

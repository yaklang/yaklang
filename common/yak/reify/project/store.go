package project

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader"
)

// Store is a directory of project databases, one file per binary sha256.
type Store struct {
	dir string
}

// OpenStore opens (or prepares) a project directory. The directory itself is
// created on the first import, so a read-only listing works on a missing dir.
func OpenStore(dir string) (*Store, error) {
	if strings.TrimSpace(dir) == "" {
		dir = DefaultStoreDir()
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("reify project: resolve store directory: %w", err)
	}
	store := &Store{dir: abs}
	store.removeStaleTemps()
	return store, nil
}

// DefaultStoreDir is $YAKIT_HOME/reify-projects, falling back to
// ~/yakit-projects/reify-projects like the rest of Yakit user data.
func DefaultStoreDir() string {
	if home := strings.TrimSpace(os.Getenv("YAKIT_HOME")); home != "" {
		return filepath.Join(home, "reify-projects")
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "yakit-projects", "reify-projects")
	}
	return filepath.Join(os.TempDir(), "reify-projects")
}

// Dir reports the store directory.
func (s *Store) Dir() string { return s.dir }

// HashFile streams the file through sha256 and returns the digest and size.
func HashFile(path string) (string, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", 0, fmt.Errorf("reify project: open binary: %w", err)
	}
	defer file.Close()
	hasher := sha256.New()
	size, err := io.Copy(hasher, file)
	if err != nil {
		return "", 0, fmt.Errorf("reify project: hash binary: %w", err)
	}
	return hex.EncodeToString(hasher.Sum(nil)), size, nil
}

var projectIDPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Import hashes the binary, writes base metadata on first sight, and returns an
// open project. It never disassembles or lifts a function.
func (s *Store) Import(ctx context.Context, binaryPath string, opts ...Option) (*Project, error) {
	cfg := newOptions(opts...)
	abs, err := filepath.Abs(binaryPath)
	if err != nil {
		return nil, fmt.Errorf("reify project: resolve binary path: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("reify project: stat binary: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("reify project: %s is not a regular file", abs)
	}
	digest, size, err := HashFile(abs)
	if err != nil {
		return nil, err
	}
	if err := ensureDir(s.dir); err != nil {
		return nil, err
	}
	dbPath := databasePath(s.dir, digest)

	// An existing project is updated in place. A new project is built in a
	// staging file and published only after the base transaction is complete,
	// so an interrupted import never leaves a half-populated .sqlite behind.
	if _, err := os.Stat(dbPath); err == nil {
		writer, err := openWriter(dbPath, cfg.syncFull)
		if err != nil {
			return nil, err
		}
		if err := s.importWithWriter(ctx, writer, abs, digest, size, cfg, false); err != nil {
			writer.Close()
			return nil, err
		}
		return s.openProjectWithWriter(ctx, writer, dbPath, digest, cfg)
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("reify project: stat project: %w", err)
	}

	s.removeStaleStaging(dbPath)
	staging := stagingPath(dbPath)
	liveStaging.Store(staging, struct{}{})
	defer liveStaging.Delete(staging)
	// The staging lock lets a later import distinguish an active writer from
	// an abandoned .building file left by SIGKILL. The kernel releases flock
	// automatically when that process dies.
	stagingLock, err := lockStaging(staging)
	if err != nil {
		return nil, err
	}
	cleanupStaging := func() {
		removeDatabaseFiles(staging)
		_ = os.Remove(staging + ".lock")
	}
	writer, err := createDatabase(staging, cfg.syncFull)
	if err != nil {
		unlockFile(stagingLock)
		_ = stagingLock.Close()
		cleanupStaging()
		return nil, err
	}
	if err := s.importWithWriter(ctx, writer, abs, digest, size, cfg, false); err != nil {
		writer.Close()
		unlockFile(stagingLock)
		_ = stagingLock.Close()
		cleanupStaging()
		return nil, err
	}
	if err := checkpointAndClose(writer); err != nil {
		unlockFile(stagingLock)
		_ = stagingLock.Close()
		cleanupStaging()
		return nil, err
	}
	if err := publishStaging(staging, dbPath); err != nil {
		unlockFile(stagingLock)
		_ = stagingLock.Close()
		cleanupStaging()
		return nil, err
	}
	unlockFile(stagingLock)
	_ = stagingLock.Close()
	cleanupStaging()
	writer, err = openWriter(dbPath, cfg.syncFull)
	if err != nil {
		return nil, err
	}
	return s.openProjectWithWriter(ctx, writer, dbPath, digest, cfg)
}

// stagingPath returns a unique sibling of the final database. The suffix is
// never a valid project path, so a crash leaves no file that OpenID can pick
// up as a usable project.
var (
	stagingSeq  atomic.Uint64
	liveStaging sync.Map // map[string]struct{} of in-process active staging DB paths
)

func stagingPath(dbPath string) string {
	return fmt.Sprintf("%s.building.%d.%d.%d", dbPath, os.Getpid(), time.Now().UnixNano(), stagingSeq.Add(1))
}

// isStagingPrimaryPath reports whether match is a primary staging database path
// (<dbPath>.building.<pid>.<ts>[.<seq>]) rather than a lock file or SQLite
// sidecar (-journal, -wal, -shm).
func isStagingPrimaryPath(match, dbPath string) bool {
	prefix := dbPath + ".building."
	if !strings.HasPrefix(match, prefix) {
		return false
	}
	suffix := match[len(prefix):]
	if suffix == "" {
		return false
	}
	for i := 0; i < len(suffix); i++ {
		c := suffix[i]
		if (c < '0' || c > '9') && c != '.' {
			return false
		}
	}
	return true
}

// publishStaging atomically publishes a complete database. Link fails when a
// concurrent import already published the same sha256; that is success, not an
// error, and the caller can open the winner.
func publishStaging(staging, final string) error {
	if err := os.Link(staging, final); err != nil {
		if _, statErr := os.Stat(final); statErr == nil {
			return nil
		}
		return fmt.Errorf("reify project: publish imported database: %w", err)
	}
	return nil
}

func checkpointAndClose(db *sql.DB) error {
	if _, err := db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		db.Close()
		return fmt.Errorf("reify project: checkpoint staged database: %w", err)
	}
	if err := db.Close(); err != nil {
		return fmt.Errorf("reify project: close staged database: %w", err)
	}
	return nil
}

func removeDatabaseFiles(path string) {
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		_ = os.Remove(path + suffix)
	}
}

func lockStaging(staging string) (*os.File, error) {
	file, err := os.OpenFile(staging+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("reify project: create staging lock: %w", err)
	}
	if err := lockFile(file); err != nil {
		file.Close()
		_ = os.Remove(staging + ".lock")
		return nil, err
	}
	return file, nil
}

// removeStaleStaging removes abandoned staging files. A concurrent import
// holds the sibling .lock; if the lock is still held the file is live and is
// left alone. A SIGKILL releases the kernel lock, so the next import cleans it.
func (s *Store) removeStaleStaging(dbPath string) {
	matches, err := filepath.Glob(dbPath + ".building.*")
	if err != nil {
		return
	}
	for _, match := range matches {
		if !isStagingPrimaryPath(match, dbPath) {
			continue
		}
		if _, active := liveStaging.Load(match); active {
			continue
		}
		lockPath := match + ".lock"
		lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			continue
		}
		if err := lockFile(lock); err != nil {
			lock.Close()
			continue
		}
		removeDatabaseFiles(match)
		unlockFile(lock)
		_ = lock.Close()
		_ = os.Remove(lockPath)
	}
}

func (s *Store) importWithWriter(ctx context.Context, writer *sql.DB, path, digest string, size int64, cfg options, force bool) error {
	stored, err := readProjectInfo(ctx, writer)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = readBinary(ctx, writer, digest)
	hasBase := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	started := time.Now()
	needBase := force || !hasBase || stored.LoaderVersion != cfg.loaderVersion
	if needBase {
		meta, err := extractMetadata(ctx, path)
		if err != nil {
			return err
		}
		meta.binary.SHA256 = digest
		if err := writeBaseMetadata(ctx, writer, meta, path, size); err != nil {
			return err
		}
		if err := clearDerived(ctx, writer); err != nil {
			return err
		}
		if _, err := writer.ExecContext(ctx, `UPDATE binaries SET import_millis = ? WHERE sha256 = ?`,
			time.Since(started).Milliseconds(), digest); err != nil {
			return fmt.Errorf("reify project: record import time: %w", err)
		}
	} else if stored.AnalyzerVersion != cfg.analyzerVersion {
		if err := clearDerived(ctx, writer); err != nil {
			return err
		}
	}

	// Refresh the stored source path even when the content is unchanged: the
	// user may have moved the binary.
	if needBase {
		if _, err := writer.ExecContext(ctx, `UPDATE binaries SET source_path = ?, filename = ? WHERE sha256 = ?`,
			path, filepath.Base(path), digest); err != nil {
			return fmt.Errorf("reify project: update binary path: %w", err)
		}
	}
	return upsertProjectInfo(ctx, writer, digest, cfg)
}

// Open opens an existing project for a binary without importing it. The binary
// is hashed to find the project; a missing project returns ErrProjectNotFound.
func (s *Store) Open(ctx context.Context, binaryPath string, opts ...Option) (*Project, error) {
	abs, err := filepath.Abs(binaryPath)
	if err != nil {
		return nil, fmt.Errorf("reify project: resolve binary path: %w", err)
	}
	digest, _, err := HashFile(abs)
	if err != nil {
		return nil, err
	}
	return s.OpenID(ctx, digest, opts...)
}

// OpenID opens a project by binary sha256.
func (s *Store) OpenID(ctx context.Context, projectID string, opts ...Option) (*Project, error) {
	matched, err := validateProjectID(projectID)
	if err != nil {
		return nil, err
	}
	dbPath := databasePath(s.dir, matched)
	if _, err := os.Stat(dbPath); err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%w: %s (import the binary first)", ErrProjectNotFound, matched)
		}
		return nil, fmt.Errorf("reify project: stat project: %w", err)
	}
	cfg := newOptions(opts...)
	if cfg.readOnly {
		// A read-only screen must not take the writer lock. Upgrade an old
		// database once, then reopen without a writer.
		if err := ensureSchema(dbPath); err != nil {
			return nil, err
		}
	}
	return s.openProject(ctx, dbPath, matched, cfg)
}

// Reimport refreshes base metadata from the stored source path or the given
// replacement path. Derived layers are rebuilt on demand afterwards.
func (s *Store) Reimport(ctx context.Context, projectID string, opts ...Option) (*Project, error) {
	cfg := newOptions(opts...)
	matched, err := validateProjectID(projectID)
	if err != nil {
		return nil, err
	}
	dbPath := databasePath(s.dir, matched)
	writer, err := openWriter(dbPath, cfg.syncFull)
	if err != nil {
		return nil, err
	}
	defer writer.Close()
	if err := migrate(writer); err != nil {
		return nil, err
	}
	binary, err := readBinary(ctx, writer, matched)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: %s", ErrProjectNotFound, matched)
		}
		return nil, err
	}
	path := cfg.sourcePath
	if path == "" {
		path = binary.SourcePath
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrSourceUnavailable, path)
	}
	if err := s.importWithWriter(ctx, writer, path, matched, info.Size(), cfg, true); err != nil {
		return nil, err
	}
	return s.openProject(ctx, dbPath, matched, cfg)
}

// List returns one summary per project database in the store.
func (s *Store) List(ctx context.Context) ([]ProjectSummary, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("reify project: list store: %w", err)
	}
	var summaries []ProjectSummary
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sqlite") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".sqlite")
		if _, err := validateProjectID(id); err != nil {
			continue
		}
		dbPath := filepath.Join(s.dir, entry.Name())
		db, err := openReader(dbPath, true)
		if err != nil {
			return nil, err
		}
		info, infoErr := readProjectInfo(ctx, db)
		binary, binErr := readBinary(ctx, db, id)
		db.Close()
		if infoErr != nil {
			return nil, infoErr
		}
		if binErr != nil {
			return nil, binErr
		}
		summaries = append(summaries, ProjectSummary{
			ProjectID:     id,
			Binary:        binary,
			DatabasePath:  dbPath,
			DatabaseBytes: databaseBytes(dbPath),
			CreatedAt:     info.CreatedAt,
		})
	}
	sort.Slice(summaries, func(i, j int) bool {
		return summaries[i].Binary.ImportedAt.After(summaries[j].Binary.ImportedAt)
	})
	return summaries, nil
}

func validateProjectID(id string) (string, error) {
	lower := strings.ToLower(strings.TrimSpace(id))
	if !projectIDPattern.MatchString(lower) {
		return "", fmt.Errorf("%w: %q (want 64 hex characters)", ErrInvalidProjectID, id)
	}
	return lower, nil
}

func (s *Store) openProject(ctx context.Context, dbPath, projectID string, cfg options) (*Project, error) {
	if cfg.readOnly {
		return s.openProjectReadOnly(ctx, dbPath, projectID, cfg)
	}
	writer, err := openWriter(dbPath, cfg.syncFull)
	if err != nil {
		return nil, err
	}
	if err := migrate(writer); err != nil {
		writer.Close()
		return nil, err
	}
	return s.openProjectWithWriter(ctx, writer, dbPath, projectID, cfg)
}

// ensureSchema upgrades an old database before a read-only open. A v2 database
// costs one reader open plus a PRAGMA read; only an old database takes the
// writer lock for the migration.
func ensureSchema(dbPath string) error {
	reader, err := openReader(dbPath, true)
	if err != nil {
		return err
	}
	version, versionErr := userVersion(reader)
	reader.Close()
	if versionErr != nil {
		return versionErr
	}
	if version == SchemaVersion {
		return nil
	}
	writer, err := openWriter(dbPath, false)
	if err != nil {
		return err
	}
	defer writer.Close()
	return migrate(writer)
}

func (s *Store) openProjectReadOnly(ctx context.Context, dbPath, projectID string, cfg options) (*Project, error) {
	reader, err := openReader(dbPath, true)
	if err != nil {
		return nil, err
	}
	p := &Project{
		store:     s,
		dbPath:    dbPath,
		projectID: projectID,
		read:      reader,
		options:   cfg,
		flights:   make(map[flightKey]*flight),
		readOnly:  true,
	}
	if err := p.load(ctx); err != nil {
		p.Close()
		return nil, err
	}
	if err := p.alignVersions(ctx); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

func (s *Store) openProjectWithWriter(ctx context.Context, writer *sql.DB, dbPath, projectID string, cfg options) (*Project, error) {
	reader, err := openReader(dbPath, false)
	if err != nil {
		writer.Close()
		return nil, err
	}
	p := &Project{
		store:     s,
		dbPath:    dbPath,
		projectID: projectID,
		write:     writer,
		read:      reader,
		options:   cfg,
		flights:   make(map[flightKey]*flight),
	}
	if err := p.load(ctx); err != nil {
		p.Close()
		return nil, err
	}
	if err := p.alignVersions(ctx); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

func readProjectInfo(ctx context.Context, db *sql.DB) (ProjectInfo, error) {
	var (
		info      ProjectInfo
		createdAt int64
		updatedAt int64
	)
	err := db.QueryRowContext(ctx, `SELECT project_id, schema_version, analyzer_version, loader_version, created_at, updated_at FROM project_info WHERE id = 1`).
		Scan(&info.ProjectID, &info.SchemaVersion, &info.AnalyzerVersion, &info.LoaderVersion, &createdAt, &updatedAt)
	if err != nil {
		return ProjectInfo{}, err
	}
	info.CreatedAt = millisToTime(createdAt)
	info.UpdatedAt = millisToTime(updatedAt)
	return info, nil
}

func readBinary(ctx context.Context, db *sql.DB, digest string) (BinaryInfo, error) {
	var (
		info       BinaryInfo
		entry      sql.NullInt64
		importedAt int64
	)
	err := db.QueryRowContext(ctx, `SELECT id, sha256, filename, source_path, source_size, source_mtime_ns, source_sample_sha256,
		format, kind, architecture, os, bits, byte_order, object_type, image_base, entry_address, imported_at, import_millis,
		section_count, symbol_count, function_count, relocation_count
		FROM binaries WHERE sha256 = ?`, digest).
		Scan(&info.ID, &info.SHA256, &info.Filename, &info.SourcePath, &info.SourceSize, &info.SourceMTimeNS, &info.SourceSample,
			&info.Format, &info.Kind, &info.Architecture, &info.OS, &info.Bits, &info.ByteOrder, &info.ObjectType, (*sqliteUint64)(&info.ImageBase),
			&entry, &importedAt, &info.ImportMillis, &info.SectionCount, &info.SymbolCount, &info.FunctionCount, &info.RelocationCount)
	if err != nil && strings.Contains(err.Error(), "no such column") {
		// Store.List opens old v1/v2 projects read-only. Keep the listing
		// readable before an explicit OpenID/Stats migration adds v3 columns.
		err = db.QueryRowContext(ctx, `SELECT id, sha256, filename, source_path, source_size,
			format, kind, architecture, os, bits, byte_order, object_type, image_base, entry_address, imported_at,
			import_millis, section_count, symbol_count, function_count, relocation_count
			FROM binaries WHERE sha256 = ?`, digest).
			Scan(&info.ID, &info.SHA256, &info.Filename, &info.SourcePath, &info.SourceSize,
				&info.Format, &info.Kind, &info.Architecture, &info.OS, &info.Bits, &info.ByteOrder, &info.ObjectType,
				(*sqliteUint64)(&info.ImageBase), &entry, &importedAt, &info.ImportMillis, &info.SectionCount, &info.SymbolCount,
				&info.FunctionCount, &info.RelocationCount)
	}
	if err != nil {
		return BinaryInfo{}, err
	}
	if entry.Valid {
		info.EntryAddress = uint64(entry.Int64)
		info.HasEntry = true
	}
	info.ImportedAt = millisToTime(importedAt)
	return info, nil
}

func upsertProjectInfo(ctx context.Context, db *sql.DB, digest string, cfg options) error {
	now := nowMillis()
	_, err := db.ExecContext(ctx, `INSERT INTO project_info (id, project_id, schema_version, analyzer_version, loader_version, created_at, updated_at)
		VALUES (1, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET schema_version = excluded.schema_version,
			analyzer_version = excluded.analyzer_version, loader_version = excluded.loader_version, updated_at = excluded.updated_at`,
		digest, SchemaVersion, cfg.analyzerVersion, cfg.loaderVersion, now, now)
	if err != nil {
		return fmt.Errorf("reify project: write project info: %w", err)
	}
	return nil
}

// alignVersions reconciles the stored cache version with the requested one.
// Analyzer upgrades no longer delete every derived row: reads carry the current
// analyzer version, so only the functions touched after the upgrade rebuild.
// A loader upgrade changes the base metadata itself and requires Reimport.
func (p *Project) alignVersions(ctx context.Context) error {
	if p.info.LoaderVersion != p.options.loaderVersion {
		if p.readOnly {
			p.cacheStale = true
			return nil
		}
		return fmt.Errorf("%w: base metadata was built by loader %s, this build uses %s; call Reimport",
			ErrSourceUnavailable, p.info.LoaderVersion, p.options.loaderVersion)
	}
	if p.info.AnalyzerVersion == p.options.analyzerVersion {
		return nil
	}
	if p.readOnly {
		p.cacheStale = true
		return nil
	}
	if err := upsertProjectInfo(ctx, p.write, p.projectID, p.options); err != nil {
		return err
	}
	info, err := readProjectInfo(ctx, p.write)
	if err != nil {
		return err
	}
	p.info = info
	p.cacheStale = true
	return nil
}

func clearDerived(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("reify project: begin invalidation: %w", err)
	}
	defer tx.Rollback()
	statements := []string{
		`DELETE FROM derived_views`,
		`DELETE FROM lowir_artifacts`,
		`DELETE FROM asm_artifacts`,
		`DELETE FROM parse_claims`,
		`DELETE FROM parse_jobs`,
		`DELETE FROM payload_blobs`,
		`DELETE FROM payload_chunks`,
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("reify project: invalidate derived layer: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("reify project: commit invalidation: %w", err)
	}
	return nil
}

func (p *Project) metadataDB() *sql.DB {
	if p.write != nil {
		return p.write
	}
	return p.read
}

func (p *Project) load(ctx context.Context) error {
	db := p.metadataDB()
	version, err := userVersion(db)
	if err != nil {
		return err
	}
	if version != SchemaVersion {
		return fmt.Errorf("%w: database has v%d, this build reads v%d", ErrUnsupportedSchema, version, SchemaVersion)
	}
	info, err := readProjectInfo(ctx, db)
	if err != nil {
		return fmt.Errorf("reify project: read project info: %w", err)
	}
	if info.SchemaVersion != SchemaVersion {
		return fmt.Errorf("%w: database has v%d, this build reads v%d", ErrUnsupportedSchema, info.SchemaVersion, SchemaVersion)
	}
	if info.ProjectID != p.projectID {
		return fmt.Errorf("reify project: database %s identifies project %s, want %s", p.dbPath, info.ProjectID, p.projectID)
	}
	binary, err := readBinary(ctx, db, p.projectID)
	if err != nil {
		return fmt.Errorf("reify project: read binary metadata: %w", err)
	}
	p.info = info
	p.binary = binary
	return nil
}

type flightKey struct {
	functionID int64
	group      string
}

// flight is one in-progress analysis. Joiners wait on done and read err after
// the channel closes, which orders the write before the read.
type flight struct {
	done   chan struct{}
	target Layer
	err    error
}

var errProjectClosed = errors.New("reify project: project is closed")

// Project is an open project database. It is safe for concurrent use; lazy
// parses of one function are coalesced.
type Project struct {
	store     *Store
	dbPath    string
	projectID string
	write     *sql.DB
	read      *sql.DB

	options    options
	info       ProjectInfo
	binary     BinaryInfo
	readOnly   bool
	cacheStale bool

	writeMu sync.Mutex
	mu      sync.Mutex
	flights map[flightKey]*flight
	closed  bool

	artifactUse   sync.Mutex
	artifact      *core.Artifact
	artifactStamp sourceStamp

	parseCache   *projectParseCache
	parseCalls   atomic.Int64
	convertCalls atomic.Int64

	temp     bool
	tempDir  string
	tempLock *os.File
}

type sourceStamp struct {
	size    int64
	modTime int64
	sample  string
}

// ID reports the project id, the binary sha256.
func (p *Project) ID() string { return p.projectID }

// Info reports project-level metadata.
func (p *Project) Info() ProjectInfo { return p.info }

// Binary reports the imported binary metadata.
func (p *Project) Binary() BinaryInfo { return p.binary }

// CacheStale reports whether the stored analyzer version differs from this
// handle. Reads still miss per layer; the flag lets a caller show why.
func (p *Project) CacheStale() bool { return p.cacheStale }

// ReadOnly reports whether this handle has a writer.
func (p *Project) ReadOnly() bool { return p.readOnly }

// DatabasePath reports the project database file path.
func (p *Project) DatabasePath() string { return p.dbPath }

// AnalyzerVersion reports the analyzer version that keys derived layers.
func (p *Project) AnalyzerVersion() string { return p.options.analyzerVersion }

// Close releases both connection pools. It is safe to call twice.
func (p *Project) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	pc := p.parseCache
	p.mu.Unlock()
	if pc != nil {
		pc.clear()
	}
	var first error
	p.artifactUse.Lock()
	artifact := p.artifact
	p.artifact = nil
	p.artifactUse.Unlock()
	if artifact != nil {
		if err := artifact.Close(); err != nil {
			first = err
		}
	}
	if p.read != nil {
		if err := p.read.Close(); err != nil && first == nil {
			first = err
		}
	}
	if p.write != nil {
		if err := p.write.Close(); err != nil && first == nil {
			first = err
		}
	}
	if p.tempLock != nil {
		unlockFile(p.tempLock)
		_ = p.tempLock.Close()
		p.tempLock = nil
	}
	return first
}

// acquireArtifact locks artifactUse, checks that the project is open and the
// backing binary unchanged, and returns the cached artifact paired with a
// release function that unlocks artifactUse.
func (p *Project) acquireArtifact(ctx context.Context) (*core.Artifact, func(), error) {
	p.artifactUse.Lock()
	p.mu.Lock()
	closed := p.closed
	p.mu.Unlock()
	if closed {
		p.artifactUse.Unlock()
		return nil, nil, errProjectClosed
	}
	artifact, err := p.sourceArtifactLocked(ctx)
	if err != nil {
		p.artifactUse.Unlock()
		return nil, nil, err
	}
	return artifact, p.artifactUse.Unlock, nil
}

// sourceArtifact returns one immutable image for this project. The artifact is
// reused across function parses; the stamp check rejects a replaced source
// instead of silently decoding different bytes.
func (p *Project) sourceArtifact(ctx context.Context) (*core.Artifact, error) {
	p.artifactUse.Lock()
	defer p.artifactUse.Unlock()
	return p.sourceArtifactLocked(ctx)
}

func (p *Project) sourceArtifactLocked(ctx context.Context) (*core.Artifact, error) {
	info, err := os.Stat(p.binary.SourcePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%w: %s", ErrSourceUnavailable, p.binary.SourcePath)
		}
		return nil, fmt.Errorf("reify project: stat source: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s is not a regular file", ErrSourceUnavailable, p.binary.SourcePath)
	}
	if p.binary.SourceSize > 0 && info.Size() != p.binary.SourceSize {
		return nil, fmt.Errorf("%w: %w: %s changed size (%d != %d); call Reimport",
			ErrSourceUnavailable, ErrInputChanged, p.binary.SourcePath, info.Size(), p.binary.SourceSize)
	}
	sample, err := sourceSampleSHA256(p.binary.SourcePath, info.Size())
	if err != nil {
		return nil, err
	}
	if p.binary.SourceSample != "" && sample != p.binary.SourceSample {
		return nil, fmt.Errorf("%w: %w: %s sample changed; call Reimport",
			ErrSourceUnavailable, ErrInputChanged, p.binary.SourcePath)
	}
	stamp := sourceStamp{size: info.Size(), modTime: info.ModTime().UnixNano(), sample: sample}
	if p.artifact != nil && p.artifactStamp == stamp {
		return p.artifact, nil
	}
	if p.artifact != nil {
		_ = p.artifact.Close()
		p.artifact = nil
	}
	artifact, err := loader.Default.OpenFile(ctx, p.binary.SourcePath)
	if err != nil {
		return nil, fmt.Errorf("reify project: open binary for parse: %w", err)
	}
	p.artifact = artifact
	p.artifactStamp = stamp
	return artifact, nil
}

type sqlExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func pruneOrphanPayloadBlobs(ctx context.Context, execer sqlExecer) error {
	if _, err := execer.ExecContext(ctx, `DELETE FROM payload_blobs
		WHERE sha256 NOT IN (SELECT text_sha256 FROM asm_artifacts WHERE text_sha256 != '')
		  AND sha256 NOT IN (SELECT payload_sha256 FROM lowir_artifacts WHERE payload_sha256 != '')
		  AND sha256 NOT IN (SELECT content_sha256 FROM derived_views WHERE content_sha256 != '')
		  AND sha256 NOT IN (SELECT result_digest FROM parse_jobs WHERE result_digest != '')`); err != nil {
		return fmt.Errorf("reify project: prune orphan payload blobs: %w", err)
	}
	if _, err := execer.ExecContext(ctx, `DELETE FROM payload_chunks
		WHERE sha256 NOT IN (SELECT sha256 FROM payload_blobs)`); err != nil {
		return fmt.Errorf("reify project: prune orphan payload chunks: %w", err)
	}
	return nil
}

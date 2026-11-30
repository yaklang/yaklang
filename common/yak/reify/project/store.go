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
	"time"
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
	return &Store{dir: abs}, nil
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

	writer, err := createDatabase(dbPath)
	if err != nil {
		return nil, err
	}
	if err := s.importWithWriter(ctx, writer, abs, digest, size, cfg, false); err != nil {
		writer.Close()
		return nil, err
	}
	// Reuse the writer that just committed the import. Closing and reopening
	// here would force a WAL checkpoint for no benefit.
	return s.openProjectWithWriter(ctx, writer, dbPath, digest, cfg)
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
	return s.openProject(ctx, dbPath, matched, newOptions(opts...))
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
	writer, err := openWriter(dbPath)
	if err != nil {
		return nil, err
	}
	defer writer.Close()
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
		db, err := openReader(dbPath)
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
	writer, err := openWriter(dbPath)
	if err != nil {
		return nil, err
	}
	return s.openProjectWithWriter(ctx, writer, dbPath, projectID, cfg)
}

func (s *Store) openProjectWithWriter(ctx context.Context, writer *sql.DB, dbPath, projectID string, cfg options) (*Project, error) {
	reader, err := openReader(dbPath)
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
	err := db.QueryRowContext(ctx, `SELECT id, sha256, filename, source_path, source_size, format, kind, architecture, os, bits, byte_order,
		object_type, image_base, entry_address, imported_at, import_millis, section_count, symbol_count, function_count, relocation_count
		FROM binaries WHERE sha256 = ?`, digest).
		Scan(&info.ID, &info.SHA256, &info.Filename, &info.SourcePath, &info.SourceSize, &info.Format, &info.Kind, &info.Architecture,
			&info.OS, &info.Bits, &info.ByteOrder, &info.ObjectType, &info.ImageBase, &entry, &importedAt, &info.ImportMillis,
			&info.SectionCount, &info.SymbolCount, &info.FunctionCount, &info.RelocationCount)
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

// alignVersions invalidates every derived layer when the analyzer or loader
// version recorded in the database differs from the requested one.
func (p *Project) alignVersions(ctx context.Context) error {
	if p.info.AnalyzerVersion == p.options.analyzerVersion && p.info.LoaderVersion == p.options.loaderVersion {
		return nil
	}
	if err := clearDerived(ctx, p.write); err != nil {
		return err
	}
	if err := upsertProjectInfo(ctx, p.write, p.projectID, p.options); err != nil {
		return err
	}
	info, err := readProjectInfo(ctx, p.write)
	if err != nil {
		return err
	}
	p.info = info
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
		`DELETE FROM payload_blobs`,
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

func (p *Project) load(ctx context.Context) error {
	version, err := userVersion(p.write)
	if err != nil {
		return err
	}
	if version != SchemaVersion {
		return fmt.Errorf("%w: database has v%d, this build reads v%d", ErrUnsupportedSchema, version, SchemaVersion)
	}
	info, err := readProjectInfo(ctx, p.write)
	if err != nil {
		return fmt.Errorf("reify project: read project info: %w", err)
	}
	if info.SchemaVersion != SchemaVersion {
		return fmt.Errorf("%w: database has v%d, this build reads v%d", ErrUnsupportedSchema, info.SchemaVersion, SchemaVersion)
	}
	if info.ProjectID != p.projectID {
		return fmt.Errorf("reify project: database %s identifies project %s, want %s", p.dbPath, info.ProjectID, p.projectID)
	}
	binary, err := readBinary(ctx, p.write, p.projectID)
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

	options options
	info    ProjectInfo
	binary  BinaryInfo

	writeMu sync.Mutex
	mu      sync.Mutex
	flights map[flightKey]*flight
	closed  bool
}

// ID reports the project id, the binary sha256.
func (p *Project) ID() string { return p.projectID }

// Info reports project-level metadata.
func (p *Project) Info() ProjectInfo { return p.info }

// Binary reports the imported binary metadata.
func (p *Project) Binary() BinaryInfo { return p.binary }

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
	p.mu.Unlock()
	var first error
	if p.read != nil {
		if err := p.read.Close(); err != nil {
			first = err
		}
	}
	if p.write != nil {
		if err := p.write.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

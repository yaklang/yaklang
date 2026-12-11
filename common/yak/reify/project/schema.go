package project

import (
	"database/sql"
	"fmt"
)

// SchemaVersion is the on-disk schema of a project database. A reader rejects
// a database with a newer version instead of guessing at its layout.
const SchemaVersion = 5

// AnalyzerVersion keys derived layers (assembly, LowIR, rendered source). A
// project invalidates those layers whenever this value or LoaderVersion
// changes; the base metadata stays readable.
const AnalyzerVersion = "reify-project-analyzer-3"

// LoaderVersion keys the base metadata extracted from the binary. It is
// recorded next to AnalyzerVersion so a derived-layer invalidation can also
// tell whether base metadata came from an older loader.
const LoaderVersion = "reify-project-loader-2"

const schemaV1 = `
CREATE TABLE IF NOT EXISTS project_info (
    id               INTEGER PRIMARY KEY CHECK (id = 1),
    project_id       TEXT    NOT NULL UNIQUE,
    schema_version   INTEGER NOT NULL,
    analyzer_version TEXT    NOT NULL,
    loader_version   TEXT    NOT NULL,
    created_at       INTEGER    NOT NULL,
    updated_at       INTEGER    NOT NULL
);

CREATE TABLE IF NOT EXISTS binaries (
    id               INTEGER PRIMARY KEY,
    sha256           TEXT    NOT NULL UNIQUE,
    filename         TEXT    NOT NULL,
    source_path      TEXT    NOT NULL,
    source_size      INTEGER NOT NULL,
    format           TEXT    NOT NULL,
    kind             TEXT    NOT NULL,
    architecture     TEXT    NOT NULL,
    os               TEXT    NOT NULL,
    bits             INTEGER NOT NULL,
    byte_order       TEXT    NOT NULL,
    object_type      TEXT    NOT NULL DEFAULT '',
    image_base       INTEGER NOT NULL DEFAULT 0,
    entry_address    INTEGER,
    imported_at      INTEGER    NOT NULL,
    import_millis    INTEGER NOT NULL DEFAULT 0,
    section_count    INTEGER NOT NULL DEFAULT 0,
    symbol_count     INTEGER NOT NULL DEFAULT 0,
    function_count   INTEGER NOT NULL DEFAULT 0,
    relocation_count INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS sections (
    id              INTEGER PRIMARY KEY,
    binary_id       INTEGER NOT NULL REFERENCES binaries(id) ON DELETE CASCADE,
    name            TEXT    NOT NULL,
    file_offset     INTEGER NOT NULL,
    file_size       INTEGER NOT NULL,
    virtual_address INTEGER NOT NULL,
    memory_size     INTEGER NOT NULL,
    flags           INTEGER NOT NULL,
    writable        INTEGER NOT NULL,
    executable      INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sections_binary  ON sections(binary_id, id);
CREATE INDEX IF NOT EXISTS idx_sections_address ON sections(binary_id, virtual_address);

CREATE TABLE IF NOT EXISTS symbols (
    id          INTEGER PRIMARY KEY,
    binary_id   INTEGER NOT NULL REFERENCES binaries(id) ON DELETE CASCADE,
    name        TEXT    NOT NULL,
    mangled     TEXT    NOT NULL DEFAULT '',
    address     INTEGER NOT NULL DEFAULT 0,
    size        INTEGER NOT NULL DEFAULT 0,
    kind        TEXT    NOT NULL,
    imported    INTEGER NOT NULL DEFAULT 0,
    library     TEXT    NOT NULL DEFAULT '',
    source      TEXT    NOT NULL DEFAULT '',
    convention  TEXT    NOT NULL DEFAULT '',
    identity    TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_symbols_name    ON symbols(binary_id, name);
CREATE INDEX IF NOT EXISTS idx_symbols_mangled ON symbols(binary_id, mangled);
CREATE INDEX IF NOT EXISTS idx_symbols_address ON symbols(binary_id, address);
CREATE INDEX IF NOT EXISTS idx_symbols_kind    ON symbols(binary_id, kind, imported);

CREATE TABLE IF NOT EXISTS functions (
    id            INTEGER PRIMARY KEY,
    binary_id     INTEGER NOT NULL REFERENCES binaries(id) ON DELETE CASCADE,
    name          TEXT    NOT NULL,
    mangled       TEXT    NOT NULL DEFAULT '',
    address       INTEGER NOT NULL,
    size          INTEGER NOT NULL,
    boundary      TEXT    NOT NULL DEFAULT '',
    symbol_source TEXT    NOT NULL DEFAULT '',
    selected_by   TEXT    NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_functions_address ON functions(binary_id, address);
CREATE INDEX IF NOT EXISTS idx_functions_name    ON functions(binary_id, name);

CREATE TABLE IF NOT EXISTS relocations (
    id        INTEGER PRIMARY KEY,
    binary_id INTEGER NOT NULL REFERENCES binaries(id) ON DELETE CASCADE,
    address   INTEGER NOT NULL,
    value     INTEGER NOT NULL,
    symbol    TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_relocations_address ON relocations(binary_id, address);

-- Content-addressed payload store. Large derived text (disassembly, rendered
-- source) is split into fixed-size chunks and zlib-compressed per chunk, so a
-- ranged read decompresses only the chunks it needs and identical bodies share
-- one copy.
CREATE TABLE IF NOT EXISTS payload_blobs (
    sha256      TEXT    PRIMARY KEY,
    size        INTEGER NOT NULL,
    chunk_size  INTEGER NOT NULL,
    chunk_count INTEGER NOT NULL,
    created_at  INTEGER    NOT NULL
);

CREATE TABLE IF NOT EXISTS payload_chunks (
    sha256      TEXT    NOT NULL REFERENCES payload_blobs(sha256) ON DELETE CASCADE,
    chunk_index INTEGER NOT NULL,
    raw_offset  INTEGER NOT NULL,
    raw_size    INTEGER NOT NULL,
    data        BLOB    NOT NULL,
    PRIMARY KEY (sha256, chunk_index)
);

CREATE TABLE IF NOT EXISTS asm_artifacts (
    id                INTEGER PRIMARY KEY,
    function_id       INTEGER NOT NULL UNIQUE REFERENCES functions(id) ON DELETE CASCADE,
    binary_id         INTEGER NOT NULL,
    analyzer_version  TEXT    NOT NULL,
    loader_version    TEXT    NOT NULL,
    instruction_count INTEGER NOT NULL,
    byte_count        INTEGER NOT NULL,
    text_size         INTEGER NOT NULL,
    text_sha256       TEXT    NOT NULL REFERENCES payload_blobs(sha256),
    parse_millis      INTEGER NOT NULL DEFAULT 0,
    diagnostics       TEXT    NOT NULL DEFAULT '[]',
    created_at        INTEGER    NOT NULL
);

CREATE TABLE IF NOT EXISTS asm_lines (
    id          INTEGER PRIMARY KEY,
    artifact_id INTEGER NOT NULL REFERENCES asm_artifacts(id) ON DELETE CASCADE,
    address     INTEGER NOT NULL,
    byte_length INTEGER NOT NULL,
    line_offset INTEGER NOT NULL,
    line_length INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_asm_lines_address ON asm_lines(artifact_id, address);

CREATE TABLE IF NOT EXISTS lowir_artifacts (
    id                   INTEGER PRIMARY KEY,
    function_id          INTEGER NOT NULL UNIQUE REFERENCES functions(id) ON DELETE CASCADE,
    binary_id            INTEGER NOT NULL,
    analyzer_version     TEXT    NOT NULL,
    loader_version       TEXT    NOT NULL,
    function_name        TEXT    NOT NULL,
    function_address     INTEGER NOT NULL,
    function_size        INTEGER NOT NULL,
    block_count          INTEGER NOT NULL,
    instruction_count    INTEGER NOT NULL,
    value_count          INTEGER NOT NULL,
    memory_access_count  INTEGER NOT NULL DEFAULT 0,
    call_count           INTEGER NOT NULL DEFAULT 0,
    parse_millis         INTEGER NOT NULL DEFAULT 0,
    diagnostics          TEXT    NOT NULL DEFAULT '[]',
    created_at           INTEGER    NOT NULL
);

CREATE TABLE IF NOT EXISTS lowir_blocks (
    id                  INTEGER PRIMARY KEY,
    artifact_id         INTEGER NOT NULL REFERENCES lowir_artifacts(id) ON DELETE CASCADE,
    sequence            INTEGER NOT NULL,
    block_id            INTEGER NOT NULL,
    address             INTEGER NOT NULL,
    instruction_count   INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_lowir_blocks ON lowir_blocks(artifact_id, sequence);

CREATE TABLE IF NOT EXISTS lowir_instructions (
    id          INTEGER PRIMARY KEY,
    artifact_id INTEGER NOT NULL REFERENCES lowir_artifacts(id) ON DELETE CASCADE,
    block_id    INTEGER NOT NULL REFERENCES lowir_blocks(id) ON DELETE CASCADE,
    sequence    INTEGER NOT NULL,
    address     INTEGER NOT NULL,
    kind        TEXT    NOT NULL,
    text        TEXT    NOT NULL,
    effects     INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_lowir_instructions_block   ON lowir_instructions(block_id, sequence);
CREATE INDEX IF NOT EXISTS idx_lowir_instructions_address ON lowir_instructions(artifact_id, address);
CREATE INDEX IF NOT EXISTS idx_lowir_instructions_kind    ON lowir_instructions(artifact_id, kind);

CREATE TABLE IF NOT EXISTS lowir_memory_accesses (
    id             INTEGER PRIMARY KEY,
    artifact_id    INTEGER NOT NULL REFERENCES lowir_artifacts(id) ON DELETE CASCADE,
    instruction_id INTEGER NOT NULL REFERENCES lowir_instructions(id) ON DELETE CASCADE,
    access         TEXT    NOT NULL,
    width          INTEGER NOT NULL DEFAULT 0,
    address_expr   TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_lowir_memory_artifact ON lowir_memory_accesses(artifact_id, access);

CREATE TABLE IF NOT EXISTS lowir_calls (
    id             INTEGER PRIMARY KEY,
    artifact_id    INTEGER NOT NULL REFERENCES lowir_artifacts(id) ON DELETE CASCADE,
    instruction_id INTEGER NOT NULL REFERENCES lowir_instructions(id) ON DELETE CASCADE,
    target         TEXT    NOT NULL DEFAULT '',
    target_address INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_lowir_calls_artifact ON lowir_calls(artifact_id, target);

-- Optional rendered views (source today). This is the v1 extension point for
-- other derived text such as SSAIR; see common/yak/reify/docs/binary-project-store.md.
CREATE TABLE IF NOT EXISTS derived_views (
    id               INTEGER PRIMARY KEY,
    function_id      INTEGER NOT NULL REFERENCES functions(id) ON DELETE CASCADE,
    binary_id        INTEGER NOT NULL,
    view             TEXT    NOT NULL,
    analyzer_version TEXT    NOT NULL,
    loader_version   TEXT    NOT NULL,
    options_key      TEXT    NOT NULL DEFAULT 'default',
    content_sha256   TEXT    NOT NULL REFERENCES payload_blobs(sha256),
    content_size     INTEGER NOT NULL,
    parse_millis     INTEGER NOT NULL DEFAULT 0,
    diagnostics      TEXT    NOT NULL DEFAULT '[]',
    created_at       INTEGER    NOT NULL,
    UNIQUE(function_id, view, options_key)
);
CREATE INDEX IF NOT EXISTS idx_derived_views_function ON derived_views(function_id, view);
`

// schemaV2 adds lazily checked cache lookup indexes and the background parse
// job tables. It is additive: v1 databases keep their rows.
const schemaV2 = `
CREATE INDEX IF NOT EXISTS idx_symbols_name_order    ON symbols(binary_id, name, imported, id);
CREATE INDEX IF NOT EXISTS idx_symbols_mangled_order ON symbols(binary_id, mangled, imported, id);
CREATE INDEX IF NOT EXISTS idx_functions_mangled     ON functions(binary_id, mangled);

CREATE TABLE IF NOT EXISTS parse_jobs (
    id               INTEGER PRIMARY KEY,
    job_id           TEXT    NOT NULL UNIQUE,
    project_id       TEXT    NOT NULL,
    function_id      INTEGER NOT NULL,
    unit_id          TEXT    NOT NULL DEFAULT '',
    mode             TEXT    NOT NULL,
    mode_group       TEXT    NOT NULL DEFAULT 'code',
    options_key      TEXT    NOT NULL DEFAULT 'default',
    analyzer_version TEXT    NOT NULL,
    loader_version   TEXT    NOT NULL,
    state            TEXT    NOT NULL,
    phase            TEXT    NOT NULL DEFAULT 'queue',
    progress_done    INTEGER NOT NULL DEFAULT 0,
    progress_total   INTEGER NOT NULL DEFAULT 0,
    indeterminate    INTEGER NOT NULL DEFAULT 0,
    message          TEXT    NOT NULL DEFAULT '',
    attempt          INTEGER NOT NULL DEFAULT 1,
    cache_hit        INTEGER NOT NULL DEFAULT 0,
    result_digest    TEXT    NOT NULL DEFAULT '',
    result_size      INTEGER NOT NULL DEFAULT 0,
    parse_millis     INTEGER NOT NULL DEFAULT 0,
    persist_millis   INTEGER NOT NULL DEFAULT 0,
    result_json      TEXT    NOT NULL DEFAULT '{}',
    error_code       TEXT    NOT NULL DEFAULT '',
    error_message    TEXT    NOT NULL DEFAULT '',
    retryable        INTEGER NOT NULL DEFAULT 0,
    worker_pid       INTEGER NOT NULL DEFAULT 0,
    worker_host      TEXT    NOT NULL DEFAULT '',
    heartbeat_at     INTEGER NOT NULL DEFAULT 0,
    deadline_at      INTEGER NOT NULL DEFAULT 0,
    cancel_requested INTEGER NOT NULL DEFAULT 0,
    created_at       INTEGER NOT NULL,
    started_at       INTEGER NOT NULL DEFAULT 0,
    finished_at      INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_parse_jobs_state    ON parse_jobs(state, id);
CREATE INDEX IF NOT EXISTS idx_parse_jobs_function ON parse_jobs(function_id, id);

CREATE TABLE IF NOT EXISTS parse_claims (
    function_id      INTEGER NOT NULL,
    mode_group       TEXT    NOT NULL,
    options_key      TEXT    NOT NULL,
    analyzer_version TEXT    NOT NULL,
    loader_version   TEXT    NOT NULL,
    job_id           TEXT    NOT NULL,
    lease_expires_at INTEGER NOT NULL,
    PRIMARY KEY (function_id, mode_group, options_key, analyzer_version, loader_version)
);
CREATE INDEX IF NOT EXISTS idx_parse_claims_lease ON parse_claims(lease_expires_at);
`

// schemaV3 moves LowIR from row-per-instruction storage to a content-addressed
// chunked payload. Legacy rows are kept and read through the old path; new
// writes store one JSON payload plus a sparse lowir_calls index.
const schemaV3 = `
ALTER TABLE binaries ADD COLUMN source_mtime_ns INTEGER NOT NULL DEFAULT 0;
ALTER TABLE binaries ADD COLUMN source_sample_sha256 TEXT NOT NULL DEFAULT '';
ALTER TABLE lowir_artifacts ADD COLUMN payload_sha256 TEXT NOT NULL DEFAULT '';
ALTER TABLE lowir_artifacts ADD COLUMN payload_size INTEGER NOT NULL DEFAULT 0;
ALTER TABLE lowir_artifacts ADD COLUMN payload_encoding TEXT NOT NULL DEFAULT '';
ALTER TABLE lowir_artifacts ADD COLUMN legacy_rows INTEGER NOT NULL DEFAULT 1;
CREATE TABLE lowir_calls_v3 (
    id                   INTEGER PRIMARY KEY,
    artifact_id          INTEGER NOT NULL REFERENCES lowir_artifacts(id) ON DELETE CASCADE,
    instruction_id       INTEGER,
    instruction_sequence INTEGER NOT NULL DEFAULT -1,
    target               TEXT    NOT NULL DEFAULT '',
    target_address       INTEGER NOT NULL DEFAULT 0
);
INSERT INTO lowir_calls_v3 (id, artifact_id, instruction_id, instruction_sequence, target, target_address)
    SELECT id, artifact_id, instruction_id, -1, target, target_address FROM lowir_calls;
DROP TABLE lowir_calls;
ALTER TABLE lowir_calls_v3 RENAME TO lowir_calls;
CREATE INDEX IF NOT EXISTS idx_lowir_calls_artifact ON lowir_calls(artifact_id, target);
CREATE INDEX IF NOT EXISTS idx_lowir_calls_sequence ON lowir_calls(artifact_id, instruction_sequence);
`

// schemaV4 records the bridge from a project unit to the SSAIR program stored
// in ssadb. SSAIR itself is never duplicated in the project database.

// schemaV5 records the encoded bytes of a LowIR instruction and the source map
// of a rendered source view. Rows written by v4 or earlier keep zero/NULL
// values: the bytes are unavailable, not an empty instruction.
const schemaV5 = `
ALTER TABLE lowir_instructions ADD COLUMN size        INTEGER NOT NULL DEFAULT 0;
ALTER TABLE lowir_instructions ADD COLUMN file_offset INTEGER NOT NULL DEFAULT 0;
ALTER TABLE lowir_instructions ADD COLUMN bytes       BLOB;
ALTER TABLE derived_views      ADD COLUMN sourcemap   BLOB;
`

const schemaV4 = `
CREATE TABLE IF NOT EXISTS ssadb_links (
    id           INTEGER PRIMARY KEY,
    target_id    TEXT    NOT NULL,
    unit_id      TEXT    NOT NULL,
    function_id  INTEGER REFERENCES functions(id) ON DELETE CASCADE,
    program_name TEXT    NOT NULL,
    mode         TEXT    NOT NULL DEFAULT '',
    created_at   INTEGER NOT NULL,
    UNIQUE(unit_id, program_name)
);
CREATE INDEX IF NOT EXISTS idx_ssadb_links_program ON ssadb_links(program_name);
`

// migrate creates the schema on an empty database and upgrades v1/v2/v3
// databases in place. It runs on the writer pool, so a concurrent import cannot
// observe a half-created schema.
func migrate(db *sql.DB) error {
	version, err := userVersion(db)
	if err != nil {
		return err
	}
	if version == SchemaVersion {
		return nil
	}
	if version > SchemaVersion {
		return fmt.Errorf("%w: database has v%d, this build reads v%d", ErrUnsupportedSchema, version, SchemaVersion)
	}
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("reify project: begin migration: %w", err)
	}
	defer tx.Rollback()
	if version == 0 {
		if _, err := tx.Exec(schemaV1); err != nil {
			return fmt.Errorf("reify project: create schema: %w", err)
		}
		version = 1
	}
	if version == 1 {
		if _, err := tx.Exec(schemaV2); err != nil {
			return fmt.Errorf("reify project: migrate schema v2: %w", err)
		}
		version = 2
	}
	if version == 2 {
		if _, err := tx.Exec(schemaV3); err != nil {
			return fmt.Errorf("reify project: migrate schema v3: %w", err)
		}
		version = 3
	}
	if version == 3 {
		if _, err := tx.Exec(schemaV4); err != nil {
			return fmt.Errorf("reify project: migrate schema v4: %w", err)
		}
		version = 4
	}
	if version == 4 {
		if _, err := tx.Exec(schemaV5); err != nil {
			return fmt.Errorf("reify project: migrate schema v5: %w", err)
		}
	}
	if _, err := tx.Exec(`UPDATE project_info SET schema_version = ? WHERE schema_version < ?`, SchemaVersion, SchemaVersion); err != nil {
		return fmt.Errorf("reify project: migrate project info: %w", err)
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", SchemaVersion)); err != nil {
		return fmt.Errorf("reify project: set schema version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("reify project: commit migration: %w", err)
	}
	return nil
}

func userVersion(db *sql.DB) (int, error) {
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return 0, fmt.Errorf("reify project: read schema version: %w", err)
	}
	return version, nil
}

package project

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

func TestSchemaV3MigratesLegacyLowIRRows(t *testing.T) {
	for _, from := range []int{1, 2} {
		t.Run(fmt.Sprintf("v%d", from), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "legacy.sqlite")
			db, err := openWriter(path, false)
			if err != nil {
				t.Fatalf("open writer: %v", err)
			}
			tx, err := db.Begin()
			if err != nil {
				t.Fatalf("begin: %v", err)
			}
			for _, schema := range []string{schemaV1, schemaV2} {
				if _, err := tx.Exec(schema); err != nil {
					t.Fatalf("create schema: %v", err)
				}
			}
			if from == 1 {
				// A v1 database has no job tables; recreate the v1 shape by
				// dropping the additive v2 tables after applying both schemas.
				for _, table := range []string{"parse_jobs", "parse_claims"} {
					if _, err := tx.Exec("DROP TABLE " + table); err != nil {
						t.Fatalf("drop %s: %v", table, err)
					}
				}
			}
			insertLegacyLowIR(t, tx)
			if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", from)); err != nil {
				t.Fatalf("set user version: %v", err)
			}
			if err := tx.Commit(); err != nil {
				t.Fatalf("commit legacy schema: %v", err)
			}
			if err := migrate(db); err != nil {
				t.Fatalf("migrate: %v", err)
			}
			var version int
			if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
				t.Fatalf("read version: %v", err)
			}
			if version != SchemaVersion {
				t.Fatalf("version = %d, want %d", version, SchemaVersion)
			}
			var linkTable string
			if err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'ssadb_links'`).Scan(&linkTable); err != nil {
				t.Fatalf("ssadb_links table missing: %v", err)
			}
			view, err := readLowIR(context.Background(), db, Function{ID: 1}, "a", "l")
			if err != nil {
				t.Fatalf("read legacy lowir: %v", err)
			}
			if len(view.Blocks) != 1 || len(view.Instructions) != 1 || len(view.Calls) != 1 {
				t.Fatalf("legacy view = %+v", view)
			}
			if view.Calls[0].Target != "callee" || view.Calls[0].TargetAddress != 0x2000 {
				t.Fatalf("legacy call = %+v", view.Calls[0])
			}
			if view.Instructions[0].HasBytes() {
				t.Fatalf("legacy instruction must report its bytes as unavailable: %+v", view.Instructions[0])
			}
			_ = db.Close()
		})
	}
}

func insertLegacyLowIR(t *testing.T, tx *sql.Tx) {
	t.Helper()
	statements := []string{
		`INSERT INTO project_info (id, project_id, schema_version, analyzer_version, loader_version, created_at, updated_at)
		 VALUES (1, 'legacy', 2, 'a', 'l', 1, 1)`,
		`INSERT INTO binaries (id, sha256, filename, source_path, source_size, format, kind, architecture, os, bits, byte_order, imported_at)
		 VALUES (1, 'legacy', 'legacy.bin', 'legacy.bin', 4096, 'ELF', 'executable', 'x86_64', 'linux', 64, 'little', 1)`,
		`INSERT INTO functions (id, binary_id, name, mangled, address, size, boundary, symbol_source, selected_by)
		 VALUES (1, 1, 'legacy_fn', '', 4096, 64, 'symbol', 'test', 'symbol')`,
		`INSERT INTO lowir_artifacts (id, function_id, binary_id, analyzer_version, loader_version, function_name,
		 function_address, function_size, block_count, instruction_count, value_count, memory_access_count, call_count,
		 parse_millis, diagnostics, created_at)
		 VALUES (1, 1, 1, 'a', 'l', 'legacy_fn', 4096, 64, 1, 1, 1, 0, 1, 7, '[]', 1)`,
		`INSERT INTO lowir_blocks (id, artifact_id, sequence, block_id, address, instruction_count)
		 VALUES (1, 1, 0, 11, 4096, 1)`,
		`INSERT INTO lowir_instructions (id, artifact_id, block_id, sequence, address, kind, text, effects)
		 VALUES (1, 1, 1, 0, 4096, 'call', 'call callee', 0)`,
		`INSERT INTO lowir_calls (id, artifact_id, instruction_id, target, target_address)
		 VALUES (1, 1, 1, 'callee', 8192)`,
	}
	for _, statement := range statements {
		if _, err := tx.Exec(statement); err != nil {
			t.Fatalf("legacy insert: %v\n%s", err, statement)
		}
	}
}

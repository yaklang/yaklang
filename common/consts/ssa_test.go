package consts

import (
	"path/filepath"
	"testing"
)

func TestGetSSADataBaseInfo(t *testing.T) {
	oldDialect := SSA_PROJECT_DB_DIALECT
	oldRaw := SSA_PROJECT_DB_RAW
	t.Cleanup(func() {
		SSA_PROJECT_DB_DIALECT = oldDialect
		SSA_PROJECT_DB_RAW = oldRaw
	})

	path := filepath.Join(t.TempDir(), "test-ssa.db")
	SetSSADatabaseInfo("sqlite://" + path)
	if dialect, raw := GetSSADataBaseInfo(); dialect != SQLiteExtend || raw != path {
		t.Fatalf("sqlite db info = (%q, %q)", dialect, raw)
	}

	SetSSADatabaseInfo("postgres://user:pass@db.example.com:5432/yak?sslmode=disable")
	if dialect, raw := GetSSADataBaseInfo(); dialect != Postgres || raw != "postgres://user:pass@db.example.com:5432/yak?sslmode=disable" {
		t.Fatalf("postgres db info = (%q, %q)", dialect, raw)
	}
}

// TestSSADatabasePathPolicy pins the per-dialect decision: only SQLite stores a
// filesystem path, so only its relative paths are resolved against the base
// dir. Connection strings reach the driver verbatim.
func TestSSADatabasePathPolicy(t *testing.T) {
	base := t.TempDir()
	abs := filepath.Join(base, "abs.db")
	tests := []struct {
		name    string
		dialect string
		raw     string
		want    string
	}{
		{"relative sqlite path", SQLiteExtend, "rel.db", filepath.Join(base, "rel.db")},
		{"relative sqlite3 path", SQLite, "rel.db", filepath.Join(base, "rel.db")},
		{"absolute sqlite path", SQLiteExtend, abs, abs},
		{"file uri with query", SQLiteExtend, "file:/tmp/x.db?mode=ro", "file:/tmp/x.db?mode=ro"},
		{"mysql dsn", MySQL, "root:pass@tcp(db:3306)/ir?timeout=5s", "root:pass@tcp(db:3306)/ir?timeout=5s"},
		{"postgres dsn", Postgres, "postgres://u:p@h:5432/db?sslmode=disable", "postgres://u:p@h:5432/db?sslmode=disable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ssaDatabasePathPolicyFor(tt.dialect).ResolvePath(base, tt.raw)
			if got != tt.want {
				t.Fatalf("ResolvePath(%q, %q) = %q, want %q", tt.dialect, tt.raw, got, tt.want)
			}
		})
	}
}

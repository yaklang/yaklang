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

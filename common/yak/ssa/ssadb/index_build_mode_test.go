package ssadb

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
)

// newIndexBuildTestDB opens a WAL database with one table whose index can be
// suspended and restored.
func newIndexBuildTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "indexbuild.db")
	db, err := gorm.Open("sqlite3", path+"?_journal_mode=WAL&_busy_timeout=5000")
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&IrCode{}, &IrOffset{}, &IrIndex{}, &IrNamePool{}, &IrType{}, &IrConst{}).Error)
	require.NoError(t, db.Exec(`CREATE INDEX idx_ir_codes_program_opcode ON "`+TableIrCodes+`" (program_name, opcode)`).Error)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// The build must run without journaling and fsync, then leave the connection
// profile exactly as it found it: a database left with synchronous=OFF and
// journal_mode=OFF would silently give up durability for every later write.
func TestIndexBuildModeRestoresConnectionProfile(t *testing.T) {
	db := newIndexBuildTestDB(t)
	sqlDB := db.DB()
	sqlDB.SetMaxOpenConns(1)
	conn, err := sqlDB.Conn(context.Background())
	require.NoError(t, err)
	defer conn.Close()

	ctx := context.Background()
	journalBefore := sqliteConnPragmaString(ctx, conn, "PRAGMA journal_mode")
	syncBefore, _ := sqliteConnPragmaInt(ctx, conn, "PRAGMA synchronous")
	autocheckpointBefore, _ := sqliteConnPragmaInt(ctx, conn, "PRAGMA wal_autocheckpoint")

	restore := beginIndexBuildOnConn(ctx, conn)
	require.Equal(t, "off", sqliteConnPragmaString(ctx, conn, "PRAGMA journal_mode"))
	syncDuring, _ := sqliteConnPragmaInt(ctx, conn, "PRAGMA synchronous")
	require.Zero(t, syncDuring)

	restore()
	require.Equal(t, journalBefore, sqliteConnPragmaString(ctx, conn, "PRAGMA journal_mode"))
	syncAfter, _ := sqliteConnPragmaInt(ctx, conn, "PRAGMA synchronous")
	require.Equal(t, syncBefore, syncAfter)
	autocheckpointAfter, _ := sqliteConnPragmaInt(ctx, conn, "PRAGMA wal_autocheckpoint")
	require.Equal(t, autocheckpointBefore, autocheckpointAfter)
}

// An operator can keep the journaled profile.
func TestIndexBuildModeKeepsJournalWhenDisabled(t *testing.T) {
	t.Setenv(indexJournalModeEnv, "wal")
	db := newIndexBuildTestDB(t)
	sqlDB := db.DB()
	sqlDB.SetMaxOpenConns(1)
	conn, err := sqlDB.Conn(context.Background())
	require.NoError(t, err)
	defer conn.Close()

	ctx := context.Background()
	restore := beginIndexBuildOnConn(ctx, conn)
	require.Equal(t, "wal", sqliteConnPragmaString(ctx, conn, "PRAGMA journal_mode"))
	restore()
}

// Restoring the secondary indexes is the real caller: it suspends, writes a
// batch through the saver, rebuilds the indexes inside the build profile, and
// must come back with a consistent database and the original journal mode.
func TestRestoreSecondaryIndexesUsesBuildMode(t *testing.T) {
	db := newIndexBuildTestDB(t)
	previous := GetDB()
	SetDB(db)
	t.Cleanup(func() { SetDB(previous) })
	patchIrCodeIndex(db)
	require.True(t, hasNamedIndex(db, TableIrCodes, "idx_ir_codes_program_opcode"))

	ddls, err := SuspendSecondaryIndexes(db)
	require.NoError(t, err)
	require.NotEmpty(t, ddls)
	require.False(t, hasNamedIndex(db, TableIrCodes, "idx_ir_codes_program_opcode"))

	rows := make([]*IrCode, 0, 500)
	for i := 0; i < 500; i++ {
		rows = append(rows, &IrCode{ProgramName: "build", CodeID: int64(i), Opcode: 1, Name: "x"})
	}
	require.NoError(t, SaveIrCodeBatch(db, rows))

	require.NoError(t, RestoreSecondaryIndexes(db, ddls))
	require.True(t, hasNamedIndex(db, TableIrCodes, "idx_ir_codes_program_opcode"))

	var mode string
	require.NoError(t, db.Raw("PRAGMA journal_mode").Row().Scan(&mode))
	require.Equal(t, "wal", mode, "the journal mode must be restored after the build")

	var integrity string
	require.NoError(t, db.Raw("PRAGMA integrity_check").Row().Scan(&integrity))
	require.Equal(t, "ok", integrity)
}

// ir_indices now carries the uniqueness that used to live in a per-compile
// Go map. Two identical relationships must collapse to one row.
func TestUniqueIrIndexRelationshipDeduplicates(t *testing.T) {
	db := newIndexBuildTestDB(t)
	require.NoError(t, db.AutoMigrate(&IrIndex{}).Error)
	variableID := int64(7)
	newRow := func() *IrIndex {
		return &IrIndex{ProgramName: "p", ScopeName: "main", ValueID: 1, VariableID: &variableID, VersionID: 2}
	}
	row := newRow()
	require.NoError(t, db.Create(row).Error)
	require.NoError(t, db.Create(newRow()).Error)
	ensureUniqueIrIndexRelationship(db)

	var count int64
	require.NoError(t, db.Model(&IrIndex{}).Where("program_name = ? AND value_id = ?", "p", 1).Count(&count).Error)
	require.Equal(t, int64(1), count)

	// The saver path must not fail on the duplicate either.
	require.NoError(t, SaveIrIndexBatch(db, []*IrIndex{newRow(), newRow()}))
	require.NoError(t, db.Model(&IrIndex{}).Where("program_name = ? AND value_id = ?", "p", 1).Count(&count).Error)
	require.Equal(t, int64(1), count)
}

package ssadb

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
)

func newCompileStateTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open("sqlite3", ":memory:")
	require.NoError(t, err)
	db.DB().SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&IrProgram{}).Error)
	previous := GetDB()
	SetDB(db)
	t.Cleanup(func() {
		SetDB(previous)
		db.Close()
	})
	return db
}

// A row written before compile_state existed belongs to a finished compile.
func TestEffectiveCompileStateTreatsLegacyRowAsFinished(t *testing.T) {
	newCompileStateTestDB(t)
	require.NoError(t, GetDB().Create(&IrProgram{
		ProgramName: "legacy-program",
		ProgramKind: Application,
	}).Error)

	irProg, err := GetProgram("legacy-program", Application)
	require.NoError(t, err)
	require.Empty(t, irProg.CompileState)
	require.True(t, irProg.IsCompileComplete())
}

func TestEnsureProgramCompilingCreatesAndPreservesState(t *testing.T) {
	newCompileStateTestDB(t)

	require.NoError(t, EnsureProgramCompiling("new-program", Application))
	irProg, err := GetProgram("new-program", Application)
	require.NoError(t, err)
	require.Equal(t, string(CompileStateCompiling), irProg.CompileState)
	require.False(t, irProg.IsCompileComplete())

	// A recompile must keep the previous generation's state readable.
	require.NoError(t, UpdateProgramCompileState("new-program", CompileStateFinished))
	require.NoError(t, EnsureProgramCompiling("new-program", Application))
	irProg, err = GetProgram("new-program", Application)
	require.NoError(t, err)
	require.Equal(t, string(CompileStateFinished), irProg.CompileState)

	// A missing row is not an error: memory-mode compiles and unit tests own
	// no program row.
	require.NoError(t, UpdateProgramCompileState("absent-program", CompileStateFinished))
	require.Error(t, EnsureProgramCompiling(" ", Application))
}

// The delete of the previous generation and the compiling mark are one
// transaction: a failed state write must leave both the IR rows and the
// finished state in place. A partial commit here would leave a row that
// claims a complete program whose IR is gone.
func TestResetProgramForCompileRollsBackWhenStateWriteFails(t *testing.T) {
	db := newProgramDeleteTestDB(t, "")
	program := "reset-program"
	require.NoError(t, db.Create(&IrProgram{
		ProgramName:  program,
		ProgramKind:  Application,
		CompileState: string(CompileStateFinished),
	}).Error)
	seedProgramDeleteRow(t, db, TableIrCodes, "program_name", program)
	seedProgramDeleteRow(t, db, TableIrOffsets, "program_name", program)
	require.NoError(t, db.Exec(`CREATE TRIGGER deny_compile_state BEFORE UPDATE OF compile_state ON "`+TableIrPrograms+`" BEGIN SELECT RAISE(ABORT, 'state write denied'); END;`).Error)

	err := ResetProgramForCompile(context.Background(), db, program, Application)
	require.ErrorContains(t, err, "state write denied")
	require.Equal(t, 1, countProgramDeleteRows(t, db, TableIrCodes, "program_name", program))
	require.Equal(t, 1, countProgramDeleteRows(t, db, TableIrOffsets, "program_name", program))
	var kept IrProgram
	require.NoError(t, db.Where("program_name = ?", program).First(&kept).Error)
	require.Equal(t, string(CompileStateFinished), kept.CompileState)
	require.True(t, kept.IsCompileComplete())

	// Past the boundary the old IR is gone and the row says compiling, so a
	// reader cannot mistake the half-built program for a complete one.
	require.NoError(t, db.Exec(`DROP TRIGGER deny_compile_state`).Error)
	require.NoError(t, ResetProgramForCompile(context.Background(), db, program, Application))
	require.Zero(t, countProgramDeleteRows(t, db, TableIrCodes, "program_name", program))
	require.Zero(t, countProgramDeleteRows(t, db, TableIrOffsets, "program_name", program))
	var reset IrProgram
	require.NoError(t, db.Where("program_name = ?", program).First(&reset).Error)
	require.Equal(t, string(CompileStateCompiling), reset.CompileState)
	require.False(t, reset.IsCompileComplete())
	require.Equal(t, Application, reset.ProgramKind)
}

// A first compile of a name owns no previous row; the reset creates it
// compiling so an interrupted build is still visible as partial.
func TestResetProgramForCompileCreatesCompilingRow(t *testing.T) {
	db := newProgramDeleteTestDB(t, "")
	require.NoError(t, ResetProgramForCompile(context.Background(), db, "reset-new", Application))
	var row IrProgram
	require.NoError(t, db.Where("program_name = ?", "reset-new").First(&row).Error)
	require.Equal(t, string(CompileStateCompiling), row.CompileState)
	require.Equal(t, Application, row.ProgramKind)
	require.Error(t, ResetProgramForCompile(context.Background(), db, " ", Application))
}

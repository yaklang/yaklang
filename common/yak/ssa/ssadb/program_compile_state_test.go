package ssadb

import (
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

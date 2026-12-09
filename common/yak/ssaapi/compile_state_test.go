package ssaapi

import (
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// A completed compile must publish a finished program whose Function rows are
// all present. The state is the marker a reader uses to tell a partial database
// from a complete one, and a missing Function row means the declaration was
// never written.
func TestCompileProjectPublishesFinishedCompileState(t *testing.T) {
	for _, shard := range []struct {
		name        string
		singleDBEnv string
	}{
		{name: "sharded", singleDBEnv: ""},
		{name: "catalog", singleDBEnv: "1"},
	} {
		t.Run(shard.name, func(t *testing.T) {
			t.Setenv("YAK_SSA_SINGLE_DB", shard.singleDBEnv)
			requireCompiledProgramFinished(t)
		})
	}
}

func requireCompiledProgramFinished(t *testing.T) {
	t.Helper()
	programName := uuid.NewString()
	t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), programName) })

	vfs := filesys.NewVirtualFs()
	vfs.AddFile("main.go", `package main

func Twice(n int) int { return n * 2 }

func main() { println(Twice(21)) }
`)

	programs, err := ParseProjectWithFS(vfs,
		WithLanguage(ssaconfig.GO),
		WithProgramName(programName),
	)
	require.NoError(t, err)
	require.Len(t, programs, 1)

	irProg, err := ssadb.GetProgram(programName, ssadb.Application)
	require.NoError(t, err)
	require.Equal(t, string(ssadb.CompileStateFinished), irProg.CompileState)
	require.True(t, irProg.IsCompileComplete())

	db, release := ssadb.OpenProgramDBWithLease(programName)
	defer release()
	var functions int64
	require.NoError(t, db.Model(&ssadb.IrCode{}).
		Where("program_name = ? AND opcode = ?", programName, int64(ssa.SSAOpcodeFunction)).
		Count(&functions).Error)
	require.Greater(t, functions, int64(0), "every finished declaration must be durable")
}

// A recompile records the replacement boundary before it writes new IR. When
// that transaction fails, the previous generation must survive intact: the
// failure path may only delete a program this build actually replaced.
func TestRecompileStateWriteFailureKeepsPreviousGeneration(t *testing.T) {
	t.Setenv("YAK_SSA_SINGLE_DB", "1")
	db, err := consts.CreateSSAProjectDatabaseRaw(filepath.Join(t.TempDir(), "catalog.db"))
	require.NoError(t, err)
	previous := ssadb.GetDB()
	ssadb.SetDB(db)
	t.Cleanup(func() {
		ssadb.SetDB(previous)
		require.NoError(t, db.Close())
	})

	const programName = "state-write-failure"
	t.Cleanup(func() { ProgramCache.Remove(programName) })

	compile := func(source string) error {
		vfs := filesys.NewVirtualFs()
		vfs.AddFile("main.go", source)
		_, err := ParseProjectWithFS(vfs, WithLanguage(ssaconfig.GO), WithProgramName(programName))
		return err
	}
	require.NoError(t, compile("package main\n\nfunc Old() { println(\"old\") }\n"))
	oldFunctions := countProgramFunctionRows(t, programName)
	require.Greater(t, oldFunctions, int64(0))

	require.NoError(t, db.Exec(`CREATE TRIGGER deny_compile_state BEFORE UPDATE OF compile_state ON "`+ssadb.TableIrPrograms+`" BEGIN SELECT RAISE(ABORT, 'state write denied'); END;`).Error)
	err = compile("package main\n\nfunc New() { println(\"new\") }\n")
	require.ErrorContains(t, err, "state write denied")

	row, err := ssadb.GetProgram(programName, ssadb.Application)
	require.NoError(t, err)
	require.Equal(t, string(ssadb.CompileStateFinished), row.CompileState)
	require.Equal(t, oldFunctions, countProgramFunctionRows(t, programName),
		"a failed boundary must keep every IR row of the previous generation")

	require.NoError(t, db.Exec(`DROP TRIGGER deny_compile_state`).Error)
	require.NoError(t, compile("package main\n\nfunc New() { println(\"new\") }\n"))
	row, err = ssadb.GetProgram(programName, ssadb.Application)
	require.NoError(t, err)
	require.Equal(t, string(ssadb.CompileStateFinished), row.CompileState)
	require.Equal(t, int64(1), countProgramFunctionsNamed(t, programName, "New"))
	require.Zero(t, countProgramFunctionsNamed(t, programName, "Old"))
}

func countProgramFunctionRows(t *testing.T, programName string) int64 {
	t.Helper()
	db, release := ssadb.OpenProgramDBWithLease(programName)
	defer release()
	var count int64
	require.NoError(t, db.Model(&ssadb.IrCode{}).
		Where("program_name = ? AND opcode = ?", programName, int64(ssa.SSAOpcodeFunction)).
		Count(&count).Error)
	return count
}

func countProgramFunctionsNamed(t *testing.T, programName, name string) int64 {
	t.Helper()
	db, release := ssadb.OpenProgramDBWithLease(programName)
	defer release()
	var count int64
	require.NoError(t, db.Model(&ssadb.IrCode{}).
		Where("program_name = ? AND opcode = ? AND name = ?", programName, int64(ssa.SSAOpcodeFunction), name).
		Count(&count).Error)
	return count
}

// A shard generation is detached in the same transaction that marks the row
// compiling. Recompiling a sharded program in single-database mode must not
// leave the catalog pointing at the old generation while claiming finished.
func TestCatalogRecompileDetachesPreviousShardGeneration(t *testing.T) {
	dir := t.TempDir()
	db, err := consts.CreateSSAProjectDatabaseRaw(filepath.Join(dir, "catalog.db"))
	require.NoError(t, err)
	previous := ssadb.GetDB()
	ssadb.SetDB(db)
	t.Cleanup(func() {
		ssadb.SetDB(previous)
		require.NoError(t, db.Close())
	})

	const programName = "shard-to-catalog"
	t.Cleanup(func() { ProgramCache.Remove(programName) })

	compile := func(source string) error {
		vfs := filesys.NewVirtualFs()
		vfs.AddFile("main.go", source)
		_, err := ParseProjectWithFS(vfs, WithLanguage(ssaconfig.GO), WithProgramName(programName))
		return err
	}

	t.Setenv("YAK_SSA_SINGLE_DB", "")
	require.NoError(t, compile("package main\n\nfunc Sharded() { println(\"shard\") }\n"))
	row, err := ssadb.GetProgram(programName, ssadb.Application)
	require.NoError(t, err)
	require.NotEmpty(t, row.IrDBPath)

	t.Setenv("YAK_SSA_SINGLE_DB", "1")
	require.NoError(t, compile("package main\n\nfunc Catalog() { println(\"catalog\") }\n"))
	row, err = ssadb.GetProgram(programName, ssadb.Application)
	require.NoError(t, err)
	require.Empty(t, row.IrDBPath, "the detached generation must not stay referenced")
	require.Equal(t, string(ssadb.CompileStateFinished), row.CompileState)
	require.Equal(t, int64(1), countProgramFunctionsNamed(t, programName, "Catalog"))
	require.Zero(t, countProgramFunctionsNamed(t, programName, "Sharded"))
}

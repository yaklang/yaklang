package ssa_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
)

func TestProjectCompilePublishesIndependentShard(t *testing.T) {
	t.Setenv("YAK_SSA_SINGLE_DB", "")
	dir := t.TempDir()
	db, err := consts.CreateSSAProjectDatabaseRaw(filepath.Join(dir, "catalog.db"))
	require.NoError(t, err)
	old := ssadb.GetDB()
	ssadb.SetDB(db)
	defer func() { ssadb.SetDB(old); db.Close() }()
	const name = "shard-project-lifecycle"
	defer ssaapi.ProgramCache.Remove(name)
	fs := filesys.NewVirtualFs()
	fs.AddFile("main.yak", "variable = 12345\nprintln(variable)")
	compile := func() {
		programs, err := ssaapi.ParseProjectWithFS(fs, ssaapi.WithLanguage("yak"), ssaapi.WithProgramName(name))
		require.NoError(t, err)
		require.Len(t, programs, 1)
		require.NoError(t, programs[0].Close())
	}
	compile()
	row, err := ssadb.GetApplicationProgram(name)
	require.NoError(t, err)
	require.NotEmpty(t, row.IrDBPath)
	reference := row.IrDBPath
	live, err := ssaapi.FromDatabase(name)
	require.NoError(t, err)
	defer live.Close()
	require.NoError(t, db.Model(row).UpdateColumn("ir_db_path", "programs/missing.ssadb").Error)
	fallback, err := ssaapi.ReloadProgramFromDatabaseChecked(live)
	require.Error(t, err)
	require.Same(t, live, fallback)
	require.False(t, live.Program.Cache.IsCleaned())
	require.NoError(t, db.Model(row).UpdateColumn("ir_db_path", reference).Error)
	require.NoError(t, live.Close())
	first := filepath.Join(dir, reference)
	require.FileExists(t, first)
	scan := func() {
		ssaapi.ProgramCache.Remove(name)
		prog, err := ssaapi.FromDatabase(name)
		require.NoError(t, err)
		defer prog.Close()
		result, err := prog.SyntaxFlowWithError("println(* #-> as $a)")
		require.NoError(t, err)
		require.NotEmpty(t, result.GetValues("a"))
	}
	scan()
	compile()
	require.NoFileExists(t, first)
	scan()
	require.NoError(t, ssadb.DeleteProgramChecked(db, name))
}

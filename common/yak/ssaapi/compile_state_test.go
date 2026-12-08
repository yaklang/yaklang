package ssaapi

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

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

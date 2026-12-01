package ssaapi_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestMemoryFactsSurviveDatabaseReload(t *testing.T) {
	programName := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), programName)

	fs := filesys.NewVirtualFs()
	fs.AddFile("/proj/main.c", `#include <stdlib.h>

int main(void) {
    int *p = (int *)malloc(sizeof(int));
    if (!p) return 1;
    *p = 7;
    return 0;
}`)

	compiled, err := ssaapi.ParseProjectWithFS(fs,
		ssaapi.WithLanguage(ssaconfig.C),
		ssaapi.WithProgramName(programName),
		ssaconfig.WithCompileConcurrency(1),
	)
	require.NoError(t, err)
	require.NotEmpty(t, compiled, "compile result")
	ir, err := ssadb.GetProgram(programName, ssadb.Application)
	require.NoError(t, err)
	require.NotEmpty(t, ir.MemoryFacts, "memory facts must be stored in ir_programs")
	require.NotEmpty(t, ir.AliasFacts, "alias facts must be stored in ir_programs")

	loaded, err := ssaapi.FromDatabase(programName)
	require.NoError(t, err)
	require.NotNil(t, loaded)
	require.NotEmpty(t, loaded.Program.Memory().AllocIDs(), "heap allocation facts must survive reload")
	require.NotEmpty(t, loaded.Program.Alias().Snapshot().Assigns, "alias edges must survive reload")

	result, err := loaded.SyntaxFlowWithError(`*<heapAlloc()> as $hit`)
	require.NoError(t, err)
	require.Positive(t, result.GetValues("hit").Len(), "heapAlloc must work after database reload")

	result, err = loaded.SyntaxFlowWithError(`p<pointsTo()> as $hit`)
	require.NoError(t, err)
	require.Positive(t, result.GetValues("hit").Len(), "pointsTo must work after database reload")
}

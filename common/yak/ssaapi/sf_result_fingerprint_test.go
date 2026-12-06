package ssaapi_test

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestRiskFingerprintModeParity(t *testing.T) {
	scan := func(memory bool, prefix, expression string) string {
		t.Helper()
		name := uuid.NewString()
		code := fmt.Sprintf(`class Example {
    void run(boolean choice) {
        String text = "first";
        if (choice) text = "second";
        %s;
    }
}`, expression)
		prog, err := ssaapi.Parse(prefix+code, ssaapi.WithLanguage(ssaconfig.JAVA),
			ssaapi.WithProgramName(name), ssaconfig.WithCompileMemoryCompile(memory))
		require.NoError(t, err)
		if !memory {
			t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), name) })
			ssaapi.ProgramCache.Remove(name)
			prog, err = ssaapi.FromDatabase(name)
			require.NoError(t, err)
			require.Equal(t, ssa.ProgramCacheDBRead, prog.Program.DatabaseKind)
		}
		result, err := prog.SyntaxFlowWithError(".println() as $hit\nalert $hit", ssaapi.QueryWithMemory())
		require.NoError(t, err)
		risks := result.GetRisks()
		require.Len(t, risks, 1)
		require.NotEmpty(t, risks[0].RiskFeatureHash)
		return risks[0].RiskFeatureHash
	}
	const expression = "System.out.println(text)"
	baseline := scan(true, "", expression)
	require.Equal(t, baseline, scan(false, "\n\n", expression))
	require.NotEqual(t, baseline, scan(true, "", `System.out.println("different")`))
}

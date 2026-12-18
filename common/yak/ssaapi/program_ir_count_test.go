package ssaapi_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func TestProgramIRCount(t *testing.T) {
	prog, err := ssaapi.Parse(`
int add(int a, int b) { return a + b; }
int main() { int x = add(1, 2); return x; }
`, ssaapi.WithLanguage(ssaconfig.C))
	require.NoError(t, err)
	require.NotNil(t, prog)
	require.Greater(t, prog.IRCount(), 0, "a compiled program must report resident or persisted IR")
}

func TestProgramIRCountNilSafe(t *testing.T) {
	var prog *ssaapi.Program
	require.Zero(t, prog.IRCount())
	require.Zero(t, (&ssaapi.Program{}).IRCount())
}

func TestProgramOverLayIRCount(t *testing.T) {
	ssatest.CheckIncrementalProgram(t,
		ssatest.IncrementalStep{
			Files: map[string]string{
				"A.java": `public class A { public int value() { return 1; } }`,
			},
			Check: func(overlay *ssaapi.ProgramOverLay, stage ssatest.IncrementalCheckStage) {
				if stage != ssatest.IncrementalCheckStageCompile {
					return
				}
				require.NotNil(t, overlay)
				require.NotNil(t, overlay.Base)
				require.GreaterOrEqual(t, overlay.Base.IRCount(), 0)
				require.GreaterOrEqual(t, overlay.IRCount(), overlay.Base.IRCount())
			},
		},
		ssatest.IncrementalStep{
			Files: map[string]string{
				"A.java": `public class A { public int value() { return 2; } }`,
				"B.java": `public class B { public int other() { return 3; } }`,
			},
			Check: func(overlay *ssaapi.ProgramOverLay, stage ssatest.IncrementalCheckStage) {
				if stage != ssatest.IncrementalCheckStageCompile {
					return
				}
				require.NotNil(t, overlay)
				total := 0
				if overlay.Base != nil {
					total += overlay.Base.IRCount()
				}
				for _, layer := range overlay.Diff {
					if layer != nil && layer.Program != nil {
						total += layer.Program.IRCount()
					}
				}
				require.Equal(t, total, overlay.IRCount())
				require.GreaterOrEqual(t, overlay.IRCount(), 0)
			},
		},
	)
}

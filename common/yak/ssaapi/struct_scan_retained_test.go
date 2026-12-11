package ssaapi

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// A scan's result callback reads variables, not only their counts. Registering
// the risk callback must not change what that callback can read: a rule that
// produces an alert variable and a non-alert variable has to return the same
// values in both cases.
func TestStructScanRetainsNonAlertValuesForResultCallback(t *testing.T) {
	vfs := filesys.NewVirtualFs()
	vfs.AddFile("Main.java", `class Main {
    static void a() { println("a"); }
    static void b() { println("b"); }
}`)
	progs, err := ParseProjectWithFS(vfs,
		WithLanguage(ssaconfig.JAVA),
		WithProgramName(uuid.NewString()),
		WithMemory(),
	)
	require.NoError(t, err)
	require.Len(t, progs, 1)
	prog := progs[0]
	unit := &ssa.CompileUnit{Key: "java:main", Files: []string{"Main.java"}}

	rule, err := compileStructRuleContent("desc(mode: struct)\n" +
		"*?{opcode:call} as $hit\n" +
		"*?{opcode:function} as $other\n" +
		"alert $hit")
	require.NoError(t, err)

	run := func(retainResults, withRiskCallback bool) *SyntaxFlowResult {
		t.Helper()
		state := &structScanState{
			ruleLoader:    &sfvm.RuleLoader{},
			rules:         []*schema.SyntaxFlowRule{rule},
			retainResults: retainResults,
		}
		if withRiskCallback {
			state.onRisk = append(state.onRisk, func(*schema.SSARisk, ...func(*gorm.DB) error) {})
		}
		state.scanStructWithOpcodeIndex(prog, unit, nil)
		require.Empty(t, state.errs)
		require.Len(t, state.results, 1)
		return state.results[0]
	}

	// Baseline: no risk callback, so nothing is detached.
	base := run(false, false)
	require.NotEmpty(t, base.GetValues("hit"))
	require.NotEmpty(t, base.GetValues("other"))
	require.Equal(t, len(base.GetValues("other")), base.GetValueCount("other"))

	// Retained results: the scan's result callback reads them after compile,
	// so registering the risk callback must not drop any variable.
	retained := run(true, true)
	require.Equal(t, base.GetValues("hit").String(), retained.GetValues("hit").String())
	require.Equal(t, base.GetValues("other").String(), retained.GetValues("other").String())
	require.Equal(t, base.GetValueCount("other"), retained.GetValueCount("other"))

	// Summary-only results: values are dropped per unit, and the counts are
	// trimmed to the alert names so a count never lacks its values.
	summary := run(false, true)
	require.NotEmpty(t, summary.GetValues("hit"))
	require.Empty(t, summary.GetValues("other"))
	require.Zero(t, summary.GetValueCount("other"))
}

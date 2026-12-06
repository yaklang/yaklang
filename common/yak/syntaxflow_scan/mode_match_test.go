package syntaxflow_scan

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestRuleMatchesQueryTarget(t *testing.T) {
	sourceTarget := ssaapi.NewSourceQueryTarget("src", map[string]string{"a.env": "x"})
	prog, err := ssaapi.Parse("a = 1")
	require.NoError(t, err)

	sourceRule := &schema.SyntaxFlowRule{Mode: schema.SFR_MODE_SOURCE}
	structRule := &schema.SyntaxFlowRule{Mode: schema.SFR_MODE_STRUCT}
	ssaRule := &schema.SyntaxFlowRule{Mode: schema.SFR_MODE_SSA}

	require.True(t, ruleMatchesQueryTarget(sourceRule, sourceTarget))
	require.False(t, ruleMatchesQueryTarget(structRule, sourceTarget))
	require.False(t, ruleMatchesQueryTarget(ssaRule, sourceTarget))
	// A Program is a multi-mode target: Program.Query dispatches a rule by the
	// mode it declares, so every mode is accepted there.
	require.True(t, ruleMatchesQueryTarget(sourceRule, prog))
	require.True(t, ruleMatchesQueryTarget(structRule, prog))
	require.True(t, ruleMatchesQueryTarget(ssaRule, prog))
}

func TestStartScan_SkipsSourceRuleOnSSAProgram(t *testing.T) {
	prog, err := ssaapi.Parse("a = 1")
	require.NoError(t, err)

	failed := false
	err = StartScan(context.Background(),
		WithPrograms(prog),
		ssaconfig.WithRuleInput(&ypb.SyntaxFlowRuleInput{
			Content: `desc(mode: "source", language: general, title: "skip source on ssa")
${*}.pattern_regex(/AKIA[0-9A-Z]{16}/) as $hit
alert $hit`,
			Language: string(ssaconfig.General),
		}),
		WithErrorCallback(func(taskid, status, format string, args ...any) {
			failed = true
		}),
		ssaconfig.WithScanIgnoreLanguage(true),
	)
	require.NoError(t, err)
	require.False(t, failed, "source rule on SSA program must be skipped, not failed")
}

func TestDeterministicRuleSkip(t *testing.T) {
	sourceTarget := ssaapi.NewSourceQueryTarget("src", map[string]string{"a.env": "x"})
	prog, err := ssaapi.Parse("a = 1")
	require.NoError(t, err)

	structRule := &schema.SyntaxFlowRule{Mode: schema.SFR_MODE_STRUCT, RuleName: "struct"}
	reason, skip := deterministicRuleSkip(false, "", nil, structRule, sourceTarget)
	require.True(t, skip)
	require.Equal(t, "skipped: target-mode mismatch", reason)

	javaRule := &schema.SyntaxFlowRule{Mode: schema.SFR_MODE_SSA, Language: ssaconfig.JAVA, RuleName: "java"}
	reason, skip = deterministicRuleSkip(false, "", nil, javaRule, prog)
	require.True(t, skip)
	require.Equal(t, "skipped: language mismatch", reason)
	_, skip = deterministicRuleSkip(true, "", nil, javaRule, prog)
	require.False(t, skip, "ignore-language keeps a cross-language SSA rule runnable")

	sourceRule := &schema.SyntaxFlowRule{Mode: schema.SFR_MODE_SOURCE, Language: ssaconfig.JAVA, RuleName: "source"}
	_, skip = deterministicRuleSkip(false, "", nil, sourceRule, sourceTarget)
	require.False(t, skip, "source rules stay language-agnostic and are not pre-skipped")
	_, skip = deterministicRuleSkip(false, "", nil, nil, prog)
	require.False(t, skip)
}

func TestSourceRulesFollowExplicitScanLanguage(t *testing.T) {
	target := ssaapi.NewSourceQueryTarget("mixed-project", nil)
	for _, tc := range []struct {
		requested ssaconfig.Language
		rule      ssaconfig.Language
		ignore    bool
		skip      bool
	}{
		{ssaconfig.GO, ssaconfig.TS, false, true},
		{ssaconfig.CPP, ssaconfig.C, false, true},
		{ssaconfig.PHP, ssaconfig.TS, false, true},
		{ssaconfig.CSHARP, ssaconfig.TS, false, true},
		{ssaconfig.GO, "go", false, false},
		{ssaconfig.CPP, ssaconfig.General, false, false},
		{ssaconfig.GO, "dockerfile", false, true},
		{ssaconfig.GO, "", false, false},
		{"", ssaconfig.TS, false, false},
		{ssaconfig.GO, ssaconfig.TS, true, false},
	} {
		t.Run(string(tc.requested)+"/"+string(tc.rule), func(t *testing.T) {
			rule := &schema.SyntaxFlowRule{Mode: schema.SFR_MODE_SOURCE, Language: tc.rule}
			reason, skip := deterministicRuleSkip(tc.ignore, tc.requested, nil, rule, target)
			require.Equal(t, tc.skip, skip)
			if skip {
				require.Equal(t, "skipped: language mismatch", reason)
			}
		})
	}

	cfg, err := NewConfig(ssaconfig.WithProjectRawLanguage("go"), ssaconfig.WithSyntaxFlowMemory(true))
	require.NoError(t, err)
	nested, err := NewConfig(inspectLiveSourceOptions(cfg, func(ProductStage, float64, *RuleProcessInfoList) {})...)
	require.NoError(t, err)
	require.Equal(t, ssaconfig.GO, nested.GetLanguage())
	require.True(t, nested.GetSyntaxFlowMemory())
}

// TestDeterministicRuleSkipWithSelectedLanguages covers the configuration-driven
// language selection: the language named by the rule filter runs even when it
// differs from the compiled program's language.
func TestDeterministicRuleSkipWithSelectedLanguages(t *testing.T) {
	prog, err := ssaapi.Parse("a = 1")
	require.NoError(t, err)
	require.False(t, ssaconfig.SameLanguage(prog.GetLanguage(), ssaconfig.JAVA))

	javaRule := &schema.SyntaxFlowRule{Mode: schema.SFR_MODE_SSA, Language: ssaconfig.JAVA, RuleName: "java"}

	reason, skip := deterministicRuleSkip(false, "", nil, javaRule, prog)
	require.True(t, skip)
	require.Equal(t, "skipped: language mismatch", reason)

	reason, skip = deterministicRuleSkip(false, "",
		map[ssaconfig.Language]struct{}{ssaconfig.CPP: {}}, javaRule, prog)
	require.True(t, skip, "an unrelated selected language does not admit the rule")
	require.Equal(t, "skipped: language mismatch", reason)

	_, skip = deterministicRuleSkip(false, "",
		map[ssaconfig.Language]struct{}{ssaconfig.JAVA: {}}, javaRule, prog)
	require.False(t, skip, "an explicitly selected language admits its rules")
}

func TestScanManagerSelectedRuleLanguages(t *testing.T) {
	cfg, err := NewConfig(ssaconfig.WithRuleFilter(&ypb.SyntaxFlowRuleFilter{
		GroupNames: []string{"c", "cpp", "general"},
	}))
	require.NoError(t, err)
	m := &scanManager{Config: cfg}
	require.Equal(t, map[ssaconfig.Language]struct{}{ssaconfig.C: {}, ssaconfig.CPP: {}},
		m.selectedRuleLanguages())
}

// TestDeterministicRuleSkipUsesFrontendRuleLanguages covers the no-filter
// default: a C++ program runs C rules because the C++ frontend declares them,
// while an unrelated language is still skipped.
func TestDeterministicRuleSkipUsesFrontendRuleLanguages(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("main.cpp", `int main() { return 0; }`)
	progs, err := ssaapi.ParseProjectWithFS(vf, ssaapi.WithLanguage(ssaconfig.CPP), ssaapi.WithMemory())
	require.NoError(t, err)
	require.Len(t, progs, 1)
	cppProg := progs[0]

	cRule := &schema.SyntaxFlowRule{Mode: schema.SFR_MODE_SSA, Language: ssaconfig.C, RuleName: "c"}
	_, skip := deterministicRuleSkip(false, "", nil, cRule, cppProg)
	require.False(t, skip, "a C++ program runs the C rules its frontend declares")

	cppRule := &schema.SyntaxFlowRule{Mode: schema.SFR_MODE_SSA, Language: ssaconfig.CPP, RuleName: "cpp"}
	_, skip = deterministicRuleSkip(false, "", nil, cppRule, cppProg)
	require.False(t, skip)

	javaRule := &schema.SyntaxFlowRule{Mode: schema.SFR_MODE_SSA, Language: ssaconfig.JAVA, RuleName: "java"}
	reason, skip := deterministicRuleSkip(false, "", nil, javaRule, cppProg)
	require.True(t, skip)
	require.Equal(t, "skipped: language mismatch", reason)

	// General rules are independent of the frontend declaration: every language
	// runs them.
	generalRule := &schema.SyntaxFlowRule{Mode: schema.SFR_MODE_SSA, Language: ssaconfig.General, RuleName: "general"}
	_, skip = deterministicRuleSkip(false, "", nil, generalRule, cppProg)
	require.False(t, skip, "general rules run on a C++ program")
	yakProg, err := ssaapi.Parse("a = 1")
	require.NoError(t, err)
	_, skip = deterministicRuleSkip(false, "", nil, generalRule, yakProg)
	require.False(t, skip, "general rules run on a Yak program")
}

func TestRuleFilterModesInfersFromTargets(t *testing.T) {
	cfg, err := NewConfig(WithSourceFiles("src", map[string]string{"a.txt": "x"}))
	require.NoError(t, err)
	require.Equal(t, []string{string(schema.SFR_MODE_SOURCE)}, ruleFilterModes(cfg))

	prog, err := ssaapi.Parse("a = 1")
	require.NoError(t, err)
	cfg, err = NewConfig(WithPrograms(prog))
	require.NoError(t, err)
	require.Equal(t, []string{string(schema.SFR_MODE_STRUCT), string(schema.SFR_MODE_SSA)}, ruleFilterModes(cfg))
}

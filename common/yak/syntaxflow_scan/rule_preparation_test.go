package syntaxflow_scan

import (
	"fmt"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestRulePreparationSharedAcrossProductStages(t *testing.T) {
	var options []ssaconfig.Option
	for _, mode := range []string{"source", "struct", "ssa"} {
		options = append(options, ssaconfig.WithRuleInput(&ypb.SyntaxFlowRuleInput{
			RuleName: "prepared-" + mode, Language: "general",
			Content: fmt.Sprintf("desc(mode: %q, title: %q) * as $hit", mode, mode),
		}))
	}
	cfg, err := NewConfig(options...)
	require.NoError(t, err)
	rules := cfg.customRules()
	require.Len(t, rules, 3)
	for _, stage := range []string{"source", "struct", "ssa"} {
		t.Run(stage, func(t *testing.T) {
			child, err := NewConfig(sharedScanCallbackOptions(cfg)...)
			require.NoError(t, err)
			prepared, _, err := child.preparedRuleInputs()
			require.NoError(t, err)
			require.Len(t, prepared, 3)
			for i := range rules {
				require.Same(t, rules[i], prepared[i], "do not reparse or discard compiled opcodes at stage boundaries")
				require.NotEmpty(t, prepared[i].OpCodes)
			}
			require.Same(t, cfg.rulePreparationState(), child.rulePreparationState())
		})
	}
	independent, err := NewConfig(options...)
	require.NoError(t, err)
	require.NotSame(t, rules[0], independent.customRules()[0], "different scans must not share mutable rule metadata")
}

func TestRulePreparationInvalidInputDoesNotPoisonOthers(t *testing.T) {
	cfg, err := NewConfig(
		ssaconfig.WithRuleInputRaw(""),
		ssaconfig.WithRuleInputRaw(`desc(mode: "source", title: "valid") ${*}.regexp(/key/) as $hit`),
	)
	require.NoError(t, err)
	rules := cfg.customRules()
	require.Len(t, rules, 1)
	require.Equal(t, "valid", rules[0].Title)
}

func TestRulePreparationRequiredTargets(t *testing.T) {
	for _, tc := range []struct{ text, call string }{
		{`*?{opcode:undefined}?{have:/s/} as $source
model(* as $arg)
$arg?{<self> #{include: ` + "`* & $source`" + `}->} as $hit
alert $hit`, "model"},
		{`*?{opcode:undefined}?{have:/s/} as $source
model(* as $arg)
$arg?{opcode:const} as $hit
alert $source`, ""},
		{`*?{opcode:undefined}?{have:/s/} as $source
model(* as $source)
$source?{opcode:const} as $hit
alert $hit`, ""},
		{`*?{opcode:undefined}?{have:/s/} as $source
model(* as $arg)
$arg?{opcode:const} as $hit
alert $hit
alert $source`, ""},
	} {
		f, err := sfvm.CompileRule(tc.text)
		require.NoError(t, err)
		require.Equal(t, tc.call, requiredCallName(statementOps(f.Codes)))
	}
	body, err := os.ReadFile("../../syntaxflow/sfbuildin/buildin/java/cwe-89-sql-injection/java-mybatis-to-springframework-param.sf")
	require.NoError(t, err)
	for _, tc := range []struct {
		tail     string
		expected bool
	}{{"", true}, {"\nalert $source", false}, {"\nother() as $other\nalert $other", false}} {
		f, err := sfvm.CompileRule(string(body) + tc.tail)
		require.NoError(t, err)
		require.Equal(t, tc.expected, alertsRequireMapper(f.Codes))
	}
}

func TestProductSourcePreparationUsesActualExtensions(t *testing.T) {
	db := consts.GetGormProfileDatabase()
	var ids []uint64
	for _, selector := range []string{"*.cshtml", "*.xml", "*"} {
		f, err := sfvm.CompileRule(fmt.Sprintf("desc(mode: source, language: general)\n${%s}.pattern_regex(/key/) as $hit\nalert $hit", selector))
		require.NoError(t, err)
		r := newStructRuleFilterTestRule(t.Name()+selector, schema.SFR_MODE_SOURCE, f.GetRule().Content)
		r.Language = ssaconfig.General
		r.OpCodes = f.GetRule().OpCodes
		require.NoError(t, db.Create(r).Error)
		t.Cleanup(func() { db.Unscoped().Delete(r) })
		ids = append(ids, uint64(r.ID))
	}
	cfg, err := ssaconfig.New(ssaconfig.ModeAll, ssaconfig.WithCodeSourceKind(ssaconfig.CodeSourceLocal), ssaconfig.WithCodeSourceLocalFile(t.TempDir()), ssaconfig.WithProjectLanguage(ssaconfig.TS))
	require.NoError(t, err)
	for _, tc := range []struct {
		files map[string]string
		want  []uint64
	}{
		{map[string]string{"app.ts": "key", "config.xml": "key"}, ids[1:]},
		{map[string]string{"app.ts": "key", "view.cshtml": "key", "config.xml": "key"}, ids},
	} {
		project := &Config{Config: cfg, ScanTaskCallback: &ScanTaskCallback{QueryTargets: []ssaapi.SyntaxFlowQueryInstance{ssaapi.NewSourceQueryTarget(t.Name(), tc.files)}}}
		child, err := NewConfig(ssaconfig.WithRuleFilterMode("source"), ssaconfig.WithProjectLanguage(ssaconfig.TS))
		require.NoError(t, err)
		child.SetRuleFilter(&ypb.SyntaxFlowRuleFilter{Ids: append([]uint64(nil), ids...)})
		project.rulePreparationState().selectStageRules(child)
		require.ElementsMatch(t, tc.want, child.GetRuleFilter().GetIds())
	}
}

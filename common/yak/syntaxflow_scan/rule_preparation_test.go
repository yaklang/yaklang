package syntaxflow_scan

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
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

func TestTaskLocalPreparationPrunesStageRulesAndKeepsLibraries(t *testing.T) {
	projectConfig, err := ssaconfig.New(ssaconfig.ModeAll,
		ssaconfig.WithCodeSourceKind(ssaconfig.CodeSourceLocal), ssaconfig.WithCodeSourceLocalFile(t.TempDir()),
		ssaconfig.WithProjectLanguage(ssaconfig.JAVA))
	require.NoError(t, err)
	prog, err := ssaapi.Parse(`class Fixture { void run() { present("value"); } }`,
		ssaapi.WithLanguage(ssaconfig.JAVA), ssaapi.WithMemory())
	require.NoError(t, err)
	inputs := []*ypb.SyntaxFlowRuleInput{
		{RuleName: "xml", Content: `desc(mode: source, language: general)
${*.xml}.pattern_regex(/marker/) as $hit
alert $hit`},
		{RuleName: "json", Content: `desc(mode: source, language: general)
${*.json}.pattern_regex(/marker/) as $hit
alert $hit`},
		{RuleName: "other-language", Content: `desc(language: python)
* as $hit
alert $hit`},
		{RuleName: "library", Content: `desc(lib: "fixture-library")
* as $hit
alert $hit`},
		{RuleName: "keep", Content: `desc(language: java)
* as $hit
alert $hit`},
	}
	for _, symbol := range []string{"present", "absent"} {
		inputs = append(inputs, &ypb.SyntaxFlowRuleInput{RuleName: symbol, Content: fmt.Sprintf(`desc(language: java)
*?{opcode:undefined}?{have:/s/} as $source
%s(* as $arg)
$arg?{opcode:const} as $hit
alert $hit`, symbol)})
	}
	mapper, err := os.ReadFile("../../syntaxflow/sfbuildin/buildin/java/cwe-89-sql-injection/java-mybatis-to-springframework-param.sf")
	require.NoError(t, err)
	inputs = append(inputs, &ypb.SyntaxFlowRuleInput{RuleName: "mapper", Content: string(mapper)})
	rules, libraries, err := parseTaskLocalSyntaxFlowRules(inputs)
	require.NoError(t, err)
	for _, tc := range []struct {
		mode   string
		target *ScanTaskCallback
		want   []string
	}{
		{SourceMode, &ScanTaskCallback{QueryTargets: []ssaapi.SyntaxFlowQueryInstance{
			ssaapi.NewSourceQueryTarget(t.Name(), map[string]string{"config.xml": "<root>marker</root>"}),
		}}, []string{"xml"}},
		{SourceMode, &ScanTaskCallback{QueryTargets: []ssaapi.SyntaxFlowQueryInstance{
			ssaapi.NewSourceQueryTarget(t.Name(), map[string]string{"app.java": "class Fixture {}"}),
		}}, nil},
		{SSAMode, &ScanTaskCallback{Programs: []*ssaapi.Program{prog}}, []string{"keep", "present"}},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			project := &Config{Config: projectConfig, ScanTaskCallback: tc.target}
			preparation := project.rulePreparationState()
			preparation.once.Do(func() { preparation.rules, preparation.libraries = rules, libraries })
			child, err := NewConfig(ssaconfig.WithRuleFilterMode(tc.mode), ssaconfig.WithProjectLanguage(ssaconfig.JAVA))
			require.NoError(t, err)
			child.SyntaxFlowRule.TaskLocal = true
			child.SetRuleFilter(&ypb.SyntaxFlowRuleFilter{RuleNames: []string{"xml", "json", "other-language", "keep", "present", "absent", "mapper"}})
			child.rulePreparation = preparation
			preparation.selectStageRules(child)
			selected, inherited, err := child.preparedRuleInputs()
			require.NoError(t, err)
			var names []string
			for _, rule := range selected {
				names = append(names, rule.RuleName)
			}
			require.ElementsMatch(t, tc.want, names)
			require.Same(t, libraries["fixture-library"], inherited["fixture-library"])
			require.Len(t, preparation.rules, len(inputs))
		})
	}
}

func TestRulePreparationDefersPruningUntilOptionsApplied(t *testing.T) {
	// Rule selection reads the rule filter, the language and the targets. The
	// extra-option map installs those in an unspecified order, so pruning inside
	// the withRulePreparation callback could read a half-built config.
	prog, err := ssaapi.Parse(`class Fixture { void run() { present("value"); } }`,
		ssaapi.WithLanguage(ssaconfig.JAVA), ssaapi.WithMemory())
	require.NoError(t, err)
	projectConfig, err := ssaconfig.New(ssaconfig.ModeAll, ssaconfig.WithProjectLanguage(ssaconfig.JAVA))
	require.NoError(t, err)
	project := &Config{Config: projectConfig, ScanTaskCallback: &ScanTaskCallback{Programs: []*ssaapi.Program{prog}}}
	preparation := project.rulePreparationState()

	// The program does not define this plain call name, so the stage prune drops it.
	content := `desc(language: java)
*?{opcode:undefined}?{have:/s/} as $source
absent(* as $arg)
$arg?{opcode:const} as $hit
alert $hit`
	compiled, err := sfvm.CompileRule(content)
	require.NoError(t, err)
	profile := consts.GetGormProfileDatabase()
	rule := newStructRuleFilterTestRule(t.Name(), schema.SFR_MODE_SSA, content)
	rule.Language = ssaconfig.JAVA
	rule.OpCodes = compiled.GetRule().OpCodes
	require.NoError(t, profile.Create(rule).Error)
	t.Cleanup(func() { profile.Unscoped().Delete(rule) })

	childConfig, err := ssaconfig.New(ssaconfig.ModeAll)
	require.NoError(t, err)
	child := &Config{Config: childConfig, ScanTaskCallback: &ScanTaskCallback{}}
	child.SetRuleFilter(&ypb.SyntaxFlowRuleFilter{Ids: []uint64{uint64(rule.ID)}})
	require.NoError(t, withRulePreparation(preparation)(child.Config))
	require.NoError(t, ssaconfig.WithRuleFilterMode(SSAMode)(child.Config))
	ssaconfig.ApplyExtraOptions(child, child.Config)
	require.Equal(t, []uint64{uint64(rule.ID)}, child.GetRuleFilter().GetIds(),
		"withRulePreparation must not prune before every option is applied")

	child.finalizeRulePreparation()
	require.NotEqual(t, []uint64{uint64(rule.ID)}, child.GetRuleFilter().GetIds(),
		"the stage selection is fixed after the options are applied")
}

// A loaded program must be pruned against its own generation. After a same-name
// recompile publishes a newer generation, resolving names through the catalog
// answers for the new program; a call that exists only in the loaded one then
// reads as absent. ScanProject must keep the rule and report the same finding.
func TestScanProjectPrunesAgainstPinnedGeneration(t *testing.T) {
	t.Setenv("YAK_SSA_SINGLE_DB", "")
	dir := t.TempDir()
	catalog, err := consts.CreateSSAProjectDatabaseRaw(filepath.Join(dir, "catalog.db"))
	require.NoError(t, err)
	previous := ssadb.GetDB()
	ssadb.SetDB(catalog)
	t.Cleanup(func() {
		ssadb.SetDB(previous)
		require.NoError(t, catalog.Close())
	})

	const programName = "pinned-generation"
	t.Cleanup(func() {
		ssaapi.ProgramCache.Remove(programName)
		require.NoError(t, ssadb.DeleteProgramChecked(catalog, programName))
	})
	compile := func(call string) {
		t.Helper()
		fs := filesys.NewVirtualFs()
		fs.AddFile("/src/Fixture.java", fmt.Sprintf(`class Fixture { void run() { %s("value"); } }`, call))
		programs, err := ssaapi.ParseProjectWithFS(fs, ssaapi.WithLanguage(ssaconfig.JAVA), ssaapi.WithSetProgramName(programName))
		require.NoError(t, err)
		require.Len(t, programs, 1)
		require.NoError(t, programs[0].Close())
		ssaapi.ProgramCache.Remove(programName)
	}

	compile("onlyInA")
	loaded, err := ssaapi.FromDatabase(programName)
	require.NoError(t, err)
	defer loaded.Close()
	require.Equal(t, ssa.ProgramCacheDBRead, loaded.Program.DatabaseKind)
	// Keep A cached as it would be after another process published B.
	ssaapi.SetProgramCache(loaded)
	compile("onlyInB")

	content := `desc(language: java)
*?{opcode:undefined}?{have:/s/} as $source
onlyInA(* as $arg)
$arg?{opcode:const} as $hit
alert $hit`
	compiled, err := sfvm.CompileRule(content)
	require.NoError(t, err)
	profile := consts.GetGormProfileDatabase()
	rule := newStructRuleFilterTestRule(t.Name(), schema.SFR_MODE_SSA, content)
	rule.Language = ssaconfig.JAVA
	rule.OpCodes = compiled.GetRule().OpCodes
	require.NoError(t, profile.Create(rule).Error)
	t.Cleanup(func() { profile.Unscoped().Delete(rule) })

	var alerts int
	result, err := ScanProject(context.Background(),
		WithPrograms(loaded),
		WithMode(SSAMode),
		ssaconfig.WithRuleFilter(&ypb.SyntaxFlowRuleFilter{Ids: []uint64{uint64(rule.ID)}}),
		WithScanResultCallback(func(scan *ScanResult) {
			if scan != nil && scan.Result != nil {
				alerts += len(scan.Result.GetAlertVariables())
			}
		}),
	)
	require.NoError(t, err)
	require.True(t, result.Succeeded)
	require.Greater(t, alerts, 0, "a name from the pinned generation must not prune the rule")
}

func TestScanProjectSkipsKotlinOnlyWithoutApplicableRules(t *testing.T) {
	db := consts.GetGormProfileDatabase()
	newRule := func(name string, mode schema.SyntaxFlowRuleModeType, language ssaconfig.Language) uint64 {
		rule := newStructRuleFilterTestRule(t.Name()+"-"+name, mode, "desc(title: fixture) * as $hit")
		rule.Language = language
		require.NoError(t, db.Create(rule).Error)
		t.Cleanup(func() { db.Unscoped().Delete(rule) })
		return uint64(rule.ID)
	}
	java := newRule("java", schema.SFR_MODE_STRUCT, ssaconfig.JAVA)
	generalSource := newRule("general-source", schema.SFR_MODE_SOURCE, ssaconfig.General)
	generalStruct := newRule("general-struct", schema.SFR_MODE_STRUCT, ssaconfig.General)
	generalSSA := newRule("general-ssa", schema.SFR_MODE_SSA, ssaconfig.General)
	original := CompileProject
	t.Cleanup(func() { CompileProject = original })
	dir := t.TempDir()
	for _, tc := range []struct {
		name string
		mode string
		ids  []uint64
		want bool
	}{
		{"unmatched", StructMode, []uint64{java, generalSource}, false},
		{"general struct", StructMode, []uint64{java, generalStruct}, true},
		{"general ssa", SSAMode, []uint64{generalSSA}, true},
		{"unselected ssa mode", StructMode, []uint64{generalSSA}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			compiles := 0
			stop := errors.New("compile was invoked")
			CompileProject = func(_ context.Context, cfg *ssaconfig.Config, _ ...ssaconfig.Option) (*ssaapi.Program, error) {
				require.Equal(t, ssaconfig.KOTLIN, cfg.GetLanguage())
				compiles++
				return nil, stop
			}
			_, err := ScanProject(context.Background(), WithMode(tc.mode),
				ssaconfig.WithProjectLanguage(ssaconfig.KOTLIN),
				ssaconfig.WithCodeSourceKind(ssaconfig.CodeSourceLocal), ssaconfig.WithCodeSourceLocalFile(dir),
				ssaconfig.WithRuleFilter(&ypb.SyntaxFlowRuleFilter{Ids: tc.ids}))
			if tc.want {
				require.ErrorIs(t, err, stop)
				require.Equal(t, 1, compiles)
			} else {
				require.NoError(t, err)
				require.Zero(t, compiles)
			}
		})
	}
}

func TestScanProjectUsesFrontendRuleLanguages(t *testing.T) {
	db := consts.GetGormProfileDatabase()
	addRule := func(mode schema.SyntaxFlowRuleModeType, language ssaconfig.Language) uint64 {
		t.Helper()
		content := fmt.Sprintf("desc(mode: %s, language: %s, title: fixture)\nprobe(* as $arg) as $hit\nalert $hit", mode, language)
		frame, err := sfvm.CompileRule(content)
		require.NoError(t, err)
		rule := newStructRuleFilterTestRule(fmt.Sprintf("%s-%s-%s", t.Name(), mode, language), mode, content)
		rule.Language = language
		rule.OpCodes = frame.GetRule().OpCodes
		require.NoError(t, db.Create(rule).Error)
		t.Cleanup(func() { db.Unscoped().Delete(rule) })
		return uint64(rule.ID)
	}
	structID := addRule(schema.SFR_MODE_STRUCT, ssaconfig.C)
	ssaID := addRule(schema.SFR_MODE_SSA, ssaconfig.C)
	javaID := addRule(schema.SFR_MODE_SSA, ssaconfig.JAVA)
	original := CompileProject
	t.Cleanup(func() { CompileProject = original })

	for _, tc := range []struct {
		name     string
		filename string
		code     string
		language ssaconfig.Language
		filter   *ypb.SyntaxFlowRuleFilter
		want     []schema.SyntaxFlowRuleModeType
	}{
		{
			name: "C++ uses C rules by default", filename: "main.cpp", language: ssaconfig.CPP,
			code:   `void probe(int x) {} int main() { probe(134); return 0; }`,
			filter: &ypb.SyntaxFlowRuleFilter{Ids: []uint64{structID, ssaID, javaID}},
			want:   []schema.SyntaxFlowRuleModeType{schema.SFR_MODE_STRUCT, schema.SFR_MODE_SSA},
		},
		{
			name: "Kotlin skips an unrelated C rule", filename: "main.kt", language: ssaconfig.KOTLIN,
			code:   "fun probe(x: Int) {}\nfun main() { probe(134) }",
			filter: &ypb.SyntaxFlowRuleFilter{Ids: []uint64{ssaID}},
		},
		{
			name: "Kotlin uses an explicitly selected C rule", filename: "main.kt", language: ssaconfig.KOTLIN,
			code:   "fun probe(x: Int) {}\nfun main() { probe(134) }",
			filter: &ypb.SyntaxFlowRuleFilter{Ids: []uint64{ssaID}, Language: []string{"c"}},
			want:   []schema.SyntaxFlowRuleModeType{schema.SFR_MODE_SSA},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, tc.filename), []byte(tc.code), 0o644))
			var compiled []ssaconfig.Language
			CompileProject = func(ctx context.Context, cfg *ssaconfig.Config, extra ...ssaconfig.Option) (*ssaapi.Program, error) {
				compiled = append(compiled, cfg.GetLanguage())
				return CompileProjectDefault(ctx, cfg, extra...)
			}
			var mu sync.Mutex
			var hits []schema.SyntaxFlowRuleModeType
			result, err := ScanProject(context.Background(), WithMode(StructMode, SSAMode),
				ssaconfig.WithProjectLanguage(tc.language), ssaconfig.WithSetProgramName(uuid.NewString()),
				ssaconfig.WithCodeSourceKind(ssaconfig.CodeSourceLocal), ssaconfig.WithCodeSourceLocalFile(dir),
				ssaconfig.WithRuleFilter(tc.filter),
				WithScanResultCallback(func(r *ScanResult) {
					if r != nil && r.Result != nil && len(r.Result.GetValues("hit")) > 0 {
						mu.Lock()
						hits = append(hits, r.Result.GetRule().Mode)
						mu.Unlock()
					}
				}),
			)
			require.NoError(t, err)
			if len(tc.want) == 0 {
				require.Empty(t, compiled)
			} else {
				require.True(t, result.Succeeded)
				require.Equal(t, []ssaconfig.Language{tc.language}, compiled)
			}
			require.ElementsMatch(t, tc.want, hits)
		})
	}
}

func TestProjectCompileRulePruningByInputSource(t *testing.T) {
	db := consts.GetGormProfileDatabase()
	const javaRule = `desc(mode: ssa, language: java, title: "java fixture")
* as $hit
alert $hit`
	rule := newStructRuleFilterTestRule(t.Name(), schema.SFR_MODE_SSA, javaRule)
	rule.Language = ssaconfig.JAVA
	require.NoError(t, db.Create(rule).Error)
	t.Cleanup(func() { db.Unscoped().Delete(rule) })
	original := CompileProject
	t.Cleanup(func() { CompileProject = original })
	dir := t.TempDir()
	for _, tc := range []struct {
		name         string
		allLanguages ssaapi.LanguageKind
		custom       bool
		want         []ssaconfig.Language
	}{
		{name: "builtin single language"},
		{name: "custom single language", custom: true},
		{name: "builtin all languages", allLanguages: ssaapi.LanguageKindSource, want: []ssaconfig.Language{ssaconfig.JAVA}},
		{name: "custom all languages", allLanguages: ssaapi.LanguageKindSource, custom: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var compiled []ssaconfig.Language
			CompileProject = func(_ context.Context, cfg *ssaconfig.Config, _ ...ssaconfig.Option) (*ssaapi.Program, error) {
				compiled = append(compiled, cfg.GetLanguage())
				return nil, ssaapi.ErrNoFoundCompiledFile
			}
			opts := []ssaconfig.Option{
				WithMode(SSAMode), WithAllLanguages(tc.allLanguages),
				ssaconfig.WithCodeSourceKind(ssaconfig.CodeSourceLocal), ssaconfig.WithCodeSourceLocalFile(dir),
			}
			if tc.allLanguages == "" {
				opts = append(opts, ssaconfig.WithProjectLanguage(ssaconfig.KOTLIN))
			}
			if tc.custom {
				opts = append(opts, ssaconfig.WithRuleInputRaw(javaRule))
			} else {
				opts = append(opts, ssaconfig.WithRuleFilter(&ypb.SyntaxFlowRuleFilter{Ids: []uint64{uint64(rule.ID)}}))
			}
			want := tc.want
			if tc.allLanguages != "" && tc.custom {
				for _, frontend := range ssaapi.LanguageFrontends(ssaapi.LanguageKindSource) {
					want = append(want, frontend.Language)
				}
			}
			_, err := ScanProject(context.Background(), opts...)
			if len(want) == 0 {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "no frontend compiled successfully")
			}
			require.ElementsMatch(t, want, compiled)
		})
	}
}

func TestProjectCompileRuleReturnsDatabaseReloadError(t *testing.T) {
	name := "missing-" + uuid.NewString()
	original := CompileProject
	t.Cleanup(func() { CompileProject = original })
	CompileProject = func(_ context.Context, _ *ssaconfig.Config, _ ...ssaconfig.Option) (*ssaapi.Program, error) {
		return &ssaapi.Program{Program: &ssa.Program{Name: name, DatabaseKind: ssa.ProgramCacheDBWrite}}, nil
	}
	result, err := ScanProject(context.Background(), WithMode(SSAMode),
		ssaconfig.WithProjectLanguage(ssaconfig.JAVA),
		ssaconfig.WithCodeSourceKind(ssaconfig.CodeSourceLocal), ssaconfig.WithCodeSourceLocalFile(t.TempDir()),
		ssaconfig.WithRuleInputRaw(`desc(mode: ssa, language: java) * as $hit`))
	require.ErrorContains(t, err, fmt.Sprintf("reload program %q", name))
	require.Equal(t, err.Error(), result.Error)
	require.False(t, result.Succeeded)
}

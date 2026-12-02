package ssaapi

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestStructOpcodeIndexPreservesUnitBoundary(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("a/A.java", `package a; class A { void f() { println("a"); } }`)
	vf.AddFile("b/B.java", `package b; class B { void f() { println("b"); } }`)
	progs, err := ParseProjectWithFS(vf, WithLanguage(ssaconfig.JAVA), WithMemory())
	require.NoError(t, err)
	require.Len(t, progs, 1)
	prog := progs[0]
	index := &structResidentOpcodeIndex{prog: prog.Program}
	checked := 0
	seen := map[int64]string{}
	for _, unit := range prog.Program.CompileUnits {
		if unit == nil || (unit.Key != "java:a" && unit.Key != "java:b") {
			continue
		}
		target := NewStructQueryTarget(prog, unit, nil)
		cmp := sfvm.NewOpcodeComparator(context.Background())
		cmp.AddOpcode(ssa.SSAOpcodeCall)
		values, _ := target.CompareOpcode(cmp)
		require.NotEmpty(t, values)
		for _, value := range values {
			v, ok := value.(*Value)
			require.True(t, ok)
			id := v.GetId()
			if previous, ok := seen[id]; ok {
				require.Equal(t, previous, unit.Key, "a call must not leak into another compile unit")
			}
			seen[id] = unit.Key
		}
		var want []int64
		for _, inst := range target.matchOpcodes(ssa.SSAOpcodeCall) {
			if target.bound.Allow(inst) {
				want = append(want, inst.GetId())
			}
		}
		require.NotEmpty(t, want)
		target.opcodeIndex = make(map[ssa.Opcode][]ssa.Instruction)
		target.residentIndex = index
		for i := 0; i < 3; i++ {
			var got []int64
			for _, inst := range target.matchOpcodes(ssa.SSAOpcodeCall, ssa.SSAOpcodeCall) {
				got = append(got, inst.GetId())
			}
			require.ElementsMatch(t, want, got, "reused index must preserve unit filtering and duplicate-opcode semantics")
		}
		checked++
	}
	require.Equal(t, 2, checked)
}

func TestStructScanKeepsCompletedUnitsUntilBatchBarrier(t *testing.T) {
	for _, memory := range []bool{true, false} {
		name := "database"
		if memory {
			name = "memory"
		}
		t.Run(name, func(t *testing.T) {
			fs := filesys.NewVirtualFs()
			fs.AddFile("first/First.java", `package first; class First { void run() { record(42); } }`)
			fs.AddFile("second/Second.java", `package second; class Second { void run() { record(42); } }`)
			progName := uuid.NewString()
			if !memory {
				t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), progName) })
			}
			files := make(map[string][]string)
			_, err := ParseProjectWithFS(fs,
				WithLanguage(ssaconfig.JAVA),
				WithProgramName(progName),
				ssaconfig.WithCompileMemoryCompile(memory),
				ssaconfig.WithCompileConcurrency(1),
				WithStructRuleRaw(`
desc(mode: "struct", language: "java", title: "record calls")
record() as $hit
alert $hit
`),
				WithStructRuleRaw(`
desc(mode: "struct", language: "java", title: "record call text")
*?{have: /record.*42/} as $hit
alert $hit
`),
				WithStructRuleCallback(func(risk *schema.SSARisk) {
					parts := strings.Split(risk.CodeSourceUrl, "/")
					files[risk.Title] = append(files[risk.Title], parts[len(parts)-1])
				}),
			)
			require.NoError(t, err)
			for _, title := range []string{"record calls", "record call text"} {
				require.ElementsMatch(t, []string{"First.java", "Second.java"}, files[title], title)
			}
		})
	}
}

func TestValidRuleModeStructIsNotSSA(t *testing.T) {
	require.Equal(t, schema.SFR_MODE_STRUCT, schema.ValidRuleMode("struct"))
	require.Equal(t, schema.SFR_MODE_SSA, schema.ValidRuleMode("unknown"))
}

// TestStructRuleRunsOnProgramUnits covers Program.SyntaxFlowRule dispatching a
// struct rule to the program's own application/library units. A program with
// no unit is still an error, but it is no longer a mode rejection.
func TestStructRuleRunsOnProgramUnits(t *testing.T) {
	prog, err := Parse("a = 1")
	require.NoError(t, err)
	rule := &schema.SyntaxFlowRule{
		RuleName: "struct-rule",
		Mode:     schema.SFR_MODE_STRUCT,
		Language: ssaconfig.General,
		Content: `desc(mode: "struct", language: "yak")
a as $hit
alert $hit
`,
	}
	res, err := prog.SyntaxFlowRule(rule)
	require.NoError(t, err)
	require.NotNil(t, res)
	require.GreaterOrEqual(t, len(res.GetValues("hit")), 1)
}

// TestStructRuleContentDispatchesToProgramUnits covers the content entry: the
// rule text is compiled first and then dispatched by the compiled frame's mode,
// so a struct rule runs over the program's units just like the rule-object
// entry does.
func TestStructRuleContentDispatchesToProgramUnits(t *testing.T) {
	prog, err := Parse("a = 1")
	require.NoError(t, err)
	res, err := prog.SyntaxFlowWithError(`
desc(mode: "struct")
a as $hit
alert $hit
`)
	require.NoError(t, err)
	require.NotNil(t, res)
	require.GreaterOrEqual(t, len(res.GetValues("hit")), 1)
}

func TestUnknownRuleModeExecutedAsSSA(t *testing.T) {
	prog, err := Parse("a = 1")
	require.NoError(t, err)
	res, err := prog.SyntaxFlowWithError(`
desc(mode: "not-a-real-mode")
a as $hit
alert $hit
`)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(res.GetValues("hit")), 1)
}

func TestFrameIsStructModeFromDesc(t *testing.T) {
	frame, err := sfvm.NewSyntaxFlowVirtualMachine().Compile(`
desc(mode: "struct", language: "java")
Runtime.getRuntime().exec(* as $cmd) as $call
alert $call
`)
	require.NoError(t, err)
	require.True(t, sfvm.FrameIsStructMode(frame))
	require.False(t, sfvm.FrameIsSourceMode(frame))
}

// TestStructScanFindsCallAndDoesNotCrossPackage compiles two Java packages
// with struct rules. Scan runs after each SCC's LazyBuildForUnits (method
// bodies resident) and before FlushCompileUnit — not after Application.Finish.
func TestStructScanFindsCallAndDoesNotCrossPackage(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("a/Sink.java", `package a;
class Sink {
  void f(String cmd) throws Exception {
    Runtime.getRuntime().exec(cmd);
  }
}
`)
	vf.AddFile("b/Src.java", `package b;
class Src {
  static String taint() { return "x"; }
  void g(String cmd) throws Exception {
    Runtime.getRuntime().exec(b.Src.taint());
  }
}
`)
	progName := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), progName)

	callRule := `
desc(
    mode: "struct"
    language: "java"
    title: "Runtime.exec"
    level: medium
    risk: "command-injection"
)
Runtime.getRuntime().exec(* as $cmd) as $call
alert $call for {
    title: "Runtime.exec"
}
`
	taintRule := `
desc(
    mode: "struct"
    language: "java"
    title: "cross-package taint should not fire"
)
Runtime.getRuntime().exec(* as $cmd) as $call
$cmd #-> * as $src
alert $src
`

	var risks []*schema.SSARisk
	progs, err := ParseProjectWithFS(vf,
		WithLanguage(ssaconfig.JAVA),
		WithProgramName(progName),
		WithStructRuleRaw(callRule),
		WithStructRuleRaw(taintRule),
		WithStructRuleCallback(func(risk *schema.SSARisk) {
			risks = append(risks, risk)
		}),
	)
	require.NoError(t, err)
	require.NotEmpty(t, progs)

	var callHits int
	for _, risk := range risks {
		if risk.Title == "Runtime.exec" {
			callHits++
			require.True(t, strings.Contains(risk.CodeSourceUrl, "Sink.java") || strings.Contains(risk.CodeSourceUrl, "Src.java"))
		}
	}
	require.GreaterOrEqual(t, callHits, 2, "should hit Runtime.exec in both packages")

	var unitA *CompileUnit
	for _, unit := range progs[0].Program.CompileUnits {
		if unit != nil && unit.Key == "java:a" {
			unitA = unit
			break
		}
	}
	require.NotNil(t, unitA)
	res, err := QuerySyntaxflow(
		QueryWithValue(NewStructQueryTarget(progs[0], unitA, nil)),
		QueryWithResultProgram(progs[0]),
		QueryWithStruct(unitA),
		QueryWithRuleContent(taintRule),
	)
	require.NoError(t, err)
	for _, name := range res.GetAlertVariables() {
		for _, val := range res.GetValues(name) {
			if val == nil || val.GetRange() == nil || val.GetRange().GetEditor() == nil {
				continue
			}
			require.NotContains(t, val.GetRange().GetEditor().GetUrl(), "Src.java",
				"scanning package a must not follow taint into package b")
		}
	}
}

func TestQueryWithStructRejectsSSARule(t *testing.T) {
	prog, err := Parse("a = 1")
	require.NoError(t, err)
	unit := &CompileUnit{Key: "unit:test"}
	_, err = QuerySyntaxflow(
		QueryWithValue(NewStructQueryTarget(prog, unit, nil)),
		QueryWithResultProgram(prog),
		QueryWithStruct(unit),
		QueryWithRuleContent(`
desc(mode: "ssa")
a as $hit
alert $hit
`),
	)
	require.Error(t, err)
	require.Contains(t, err.Error(), "QueryWithStruct only accepts struct rules")
}

func TestScanProgramStructFromDatabase(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("a/app.py", "def f(x):\n    eval(x)\n")
	progName := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), progName)

	progs, err := ParseProjectWithFS(vf,
		WithLanguage(ssaconfig.PYTHON),
		WithProgramName(progName),
	)
	require.NoError(t, err)
	require.NotEmpty(t, progs)

	loaded, err := FromDatabase(progName)
	require.NoError(t, err)
	require.NoError(t, loaded.ScanProgramStruct(WithStructRuleRaw(`
desc(
	mode: "struct"
	language: "python"
	title: "db struct eval"
)
eval(* as $arg) as $call
alert $call for {
	title: "eval"
}
`)))
	require.GreaterOrEqual(t, len(loaded.StructScanResults()), 1)
	found := false
	for _, res := range loaded.StructScanResults() {
		if res == nil {
			continue
		}
		for _, name := range res.GetAlertVariables() {
			if len(res.GetValues(name)) > 0 {
				found = true
			}
		}
	}
	require.True(t, found, "struct scan on a DB-loaded program must hit eval")
}

func TestStructScanPythonEval(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("a/app.py", "def f(x):\n    eval(x)\n")
	vf.AddFile("b/ok.py", "def g():\n    return 1\n")

	progName := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), progName)

	var risks []*schema.SSARisk
	progs, err := ParseProjectWithFS(vf,
		WithLanguage(ssaconfig.PYTHON),
		WithProgramName(progName),
		WithStructRuleRaw(`
desc(
    mode: "struct"
    language: "python"
    title: "eval"
)
eval(* as $arg) as $call
alert $call for {
    title: "eval"
}
`),
		WithStructRuleCallback(func(risk *schema.SSARisk) {
			risks = append(risks, risk)
		}),
	)
	require.NoError(t, err)
	require.NotEmpty(t, progs)
	require.GreaterOrEqual(t, len(risks), 1)
	for _, risk := range risks {
		require.Contains(t, risk.CodeSourceUrl, "app.py")
		require.NotContains(t, risk.CodeSourceUrl, "ok.py")
	}
}

func TestStructScanBuiltinSnippets(t *testing.T) {
	cases := []struct {
		name     string
		lang     ssaconfig.Language
		file     string
		code     string
		rule     string
		ssaQuery string
	}{
		{
			name: "python-eval",
			lang: ssaconfig.PYTHON,
			file: "dyn.py",
			code: "def run(user_input):\n    return eval(user_input)\n",
			rule: `desc(mode: "struct", language: "python")
eval(* as $arg) as $call
alert $call`,
			ssaQuery: `eval(* as $arg) as $call
alert $call`,
		},
		{
			name: "python-os-system",
			lang: ssaconfig.PYTHON,
			file: "sh.py",
			code: "import os\ndef run(user):\n    os.system(\"ls \" + user)\n",
			rule: `desc(mode: "struct", language: "python")
os.system as $call
os.system(* as $arg) as $call
alert $call`,
			ssaQuery: `os.system as $call
alert $call`,
		},
		{
			name: "python-pickle",
			lang: ssaconfig.PYTHON,
			file: "ser.py",
			code: "import pickle\ndef load(data):\n    return pickle.loads(data)\n",
			rule: `desc(mode: "struct", language: "python")
pickle.loads as $call
alert $call`,
			ssaQuery: `pickle.loads as $call
alert $call`,
		},
		{
			name: "java-md5",
			lang: ssaconfig.JAVA,
			file: "Hash.java",
			code: `import java.security.MessageDigest;
class Hash {
  void bad() throws Exception {
    MessageDigest.getInstance("MD5");
  }
}
`,
			rule: `desc(mode: "struct", language: "java")
MessageDigest.getInstance(*?{have: "MD5"}) as $call
alert $call`,
			ssaQuery: `MessageDigest.getInstance(*?{have: "MD5"}) as $call
alert $call`,
		},
		{
			name: "js-eval",
			lang: ssaconfig.TS,
			file: "app.js",
			code: "function run(code) { return eval(code); }\n",
			rule: `desc(mode: "struct", language: "javascript")
eval(* as $arg) as $call
alert $call`,
			ssaQuery: `eval(* as $arg) as $call
alert $call`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vf := filesys.NewVirtualFs()
			vf.AddFile(tc.file, tc.code)
			progName := uuid.NewString()
			defer ssadb.DeleteProgram(ssadb.GetDB(), progName)
			progs, err := ParseProjectWithFS(vf,
				WithLanguage(tc.lang),
				WithProgramName(progName),
				WithMemory(),
				WithStructRuleRaw(tc.rule),
			)
			require.NoError(t, err)
			require.NotEmpty(t, progs)
			t.Logf("struct results=%d errs=%v", len(progs[0].StructScanResults()), progs[0].StructScanErrors())
			for _, res := range progs[0].StructScanResults() {
				t.Logf("struct alerts=%v", res.GetAlertVariables())
			}
			ssaRes, err := progs[0].SyntaxFlowWithError(tc.ssaQuery)
			require.NoError(t, err)
			t.Logf("ssa alerts=%v count=%d", ssaRes.GetAlertVariables(), len(ssaRes.GetAlertVariables()))
			for _, name := range ssaRes.GetAlertVariables() {
				for _, val := range ssaRes.GetValues(name) {
					if val == nil {
						continue
					}
					fp := ""
					if val.GetRange() != nil && val.GetRange().GetEditor() != nil {
						fp = val.GetRange().GetEditor().GetUrl()
					}
					t.Logf("ssa hit opcode=%s name=%s file=%s", val.GetOpcode(), val.GetName(), fp)
				}
			}
			structHits := 0
			for _, res := range progs[0].StructScanResults() {
				for _, name := range res.GetAlertVariables() {
					structHits += len(res.GetValues(name))
				}
			}
			require.Greater(t, structHits, 0, "struct scan should hit")
		})
	}
}

func TestStructScanRequiresProgramName(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("a/A.java", `package a; class A { void f() {} }`)
	_, err := ParseProjectWithFS(vf,
		WithLanguage(ssaconfig.JAVA),
		WithStructRuleRaw(`
desc(mode: "struct", language: "java")
A as $hit
alert $hit
`),
	)
	require.Error(t, err)
	require.Contains(t, err.Error(), "withProgramName")
}

// TestStructRulesForUnitFiltersByUnitLanguage covers the compile-time struct
// scan: a project can mix languages, and the scan config language is empty for
// an auto-detected project, so the unit language decides which rules run.
func TestStructRulesForUnitFiltersByUnitLanguage(t *testing.T) {
	javaRule := &schema.SyntaxFlowRule{RuleName: "java-rule", Language: ssaconfig.JAVA}
	phpRule := &schema.SyntaxFlowRule{RuleName: "php-rule", Language: ssaconfig.PHP}
	generalRule := &schema.SyntaxFlowRule{RuleName: "general-rule", Language: ssaconfig.General}
	unknownRule := &schema.SyntaxFlowRule{RuleName: "unknown-rule"}
	s := &structScanState{rules: []*schema.SyntaxFlowRule{javaRule, phpRule, generalRule, unknownRule}}

	javaUnit := &ssa.CompileUnit{Key: "java:a", Language: ssaconfig.JAVA}
	require.ElementsMatch(t, []*schema.SyntaxFlowRule{javaRule, generalRule, unknownRule},
		s.rulesForUnit(javaUnit, "", false))
	s.language = ssaconfig.PHP
	require.ElementsMatch(t, []*schema.SyntaxFlowRule{phpRule, generalRule, unknownRule},
		s.rulesForUnit(&ssa.CompileUnit{Key: "dir:."}, "", false),
		"a unit and program without a language fall back to the compile language")
	s.language = ""
	require.ElementsMatch(t, []*schema.SyntaxFlowRule{javaRule, generalRule, unknownRule},
		s.rulesForUnit(javaUnit, ssaconfig.PHP, false), "the unit language wins over the config language")

	unitWithoutLanguage := &ssa.CompileUnit{Key: "library:x"}
	require.ElementsMatch(t, []*schema.SyntaxFlowRule{phpRule, generalRule, unknownRule},
		s.rulesForUnit(unitWithoutLanguage, ssaconfig.PHP, false), "a unit without a language falls back to the program language")
	require.Len(t, s.rulesForUnit(unitWithoutLanguage, "", false), 4,
		"an unknown program language keeps every rule")

	require.Len(t, s.rulesForUnit(javaUnit, "", true), 4, "ignore-language keeps every rule")
}

func TestStructLanguageGroupsPreserveMixedUnits(t *testing.T) {
	js := &schema.SyntaxFlowRule{Language: "js"}
	cs := &schema.SyntaxFlowRule{Language: ssaconfig.CSHARP}
	general := &schema.SyntaxFlowRule{Language: ssaconfig.General}
	s := &structScanState{language: ssaconfig.TS, rules: []*schema.SyntaxFlowRule{js, general, cs}}
	tsUnit := &ssa.CompileUnit{Language: ssaconfig.TS}
	csUnit := &ssa.CompileUnit{Language: ssaconfig.CSHARP}
	s.filterUnitLanguages([]*ssa.CompileUnit{tsUnit, csUnit}, false)
	require.Equal(t, []*schema.SyntaxFlowRule{js, general}, s.rulesForUnit(tsUnit, "", false))
	require.Equal(t, []*schema.SyntaxFlowRule{general, cs}, s.rulesForUnit(csUnit, "", false))
	require.Len(t, s.rulesForUnit(tsUnit, "", true), 3)
}

// TestStructScanCountsReportsRisksNotResultObjects guards the stage metrics:
// StructScanCounts must return the alert count, not len(results). One rule
// execution always produces a result object, so an empty target used to report
// risks=1 while the report had no risks. Two calls in one unit must report 2,
// which len(results)==1 would undercount.
func TestStructScanCountsReportsRisksNotResultObjects(t *testing.T) {
	const rule = `
desc(
    mode: "struct"
    language: "java"
    title: "count Runtime.exec"
    level: medium
)
Runtime.getRuntime().exec(* as $cmd) as $call
alert $call
`
	cases := []struct {
		name  string
		code  string
		risks int
	}{
		{
			name: "no alert",
			code: "class Empty {}\n",
		},
		{
			name: "two alerts",
			code: `class Hit {
  void a() throws Exception { Runtime.getRuntime().exec("a"); }
  void b() throws Exception { Runtime.getRuntime().exec("b"); }
}
`,
			risks: 2,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vf := filesys.NewVirtualFs()
			vf.AddFile("a/Target.java", tc.code)
			progName := uuid.NewString()
			defer ssadb.DeleteProgram(ssadb.GetDB(), progName)

			callbackRisks := 0
			progs, err := ParseProjectWithFS(vf,
				WithLanguage(ssaconfig.JAVA),
				WithProgramName(progName),
				WithStructRuleRaw(rule),
				WithStructRuleCallback(func(risk *schema.SSARisk) {
					if risk != nil {
						callbackRisks++
					}
				}),
			)
			require.NoError(t, err)
			require.NotEmpty(t, progs)

			rules, risks := progs[0].StructScanCounts()
			require.Equal(t, 1, rules, "one struct rule was loaded")
			require.Equal(t, tc.risks, callbackRisks)
			require.Equal(t, callbackRisks, risks, "the stage must report alerts, not result objects")
			require.Equal(t, tc.risks, risks)

			results := progs[0].StructScanResults()
			require.NotEmpty(t, results, "a rule execution produces a result even when it matches nothing")
			total := 0
			for _, res := range results {
				if res != nil {
					total += res.RiskCount()
				}
			}
			require.Equal(t, risks, total, "the stage count must equal the sum of the result risk counts")
		})
	}
}

// TestStructRulesForUnitSelectedLanguages covers the configuration-driven
// struct selection: a C++ project that selects the c and cpp groups runs C
// rules on its units, while a C project that selects only c does not inherit
// the C++ rules.
func TestStructRulesForUnitSelectedLanguages(t *testing.T) {
	cRule := &schema.SyntaxFlowRule{RuleName: "c-rule", Language: ssaconfig.C}
	cppRule := &schema.SyntaxFlowRule{RuleName: "cpp-rule", Language: ssaconfig.CPP}
	javaRule := &schema.SyntaxFlowRule{RuleName: "java-rule", Language: ssaconfig.JAVA}
	generalRule := &schema.SyntaxFlowRule{RuleName: "general-rule", Language: ssaconfig.General}
	all := []*schema.SyntaxFlowRule{cRule, cppRule, javaRule, generalRule}

	cppUnit := &ssa.CompileUnit{Key: "cpp:main", Language: ssaconfig.CPP}
	cUnit := &ssa.CompileUnit{Key: "c:main", Language: ssaconfig.C}

	cppScan := &structScanState{
		rules:         append([]*schema.SyntaxFlowRule(nil), all...),
		ruleLanguages: map[ssaconfig.Language]struct{}{ssaconfig.C: {}, ssaconfig.CPP: {}},
	}
	require.ElementsMatch(t, []*schema.SyntaxFlowRule{cRule, cppRule, generalRule},
		cppScan.rulesForUnit(cppUnit, ssaconfig.CPP, false))

	cScan := &structScanState{
		rules:         append([]*schema.SyntaxFlowRule(nil), all...),
		ruleLanguages: map[ssaconfig.Language]struct{}{ssaconfig.C: {}},
	}
	require.ElementsMatch(t, []*schema.SyntaxFlowRule{cRule, generalRule},
		cScan.rulesForUnit(cUnit, ssaconfig.C, false),
		"a C project must not inherit the C++ rules")

	// The pre-scan filter uses the same allowlist as the per-unit filter.
	cppScan.filterLanguage(ssaconfig.CPP, false)
	require.ElementsMatch(t, []*schema.SyntaxFlowRule{cRule, cppRule, generalRule}, cppScan.rules)
}

// TestStructRulesForUnitUsesFrontendRuleLanguages covers the default selection
// with no rule filter: the frontend's declarations decide. C++ must pick up C
// rules, C must not pick up C++ rules.
func TestStructRulesForUnitUsesFrontendRuleLanguages(t *testing.T) {
	cRule := &schema.SyntaxFlowRule{RuleName: "c-rule", Language: ssaconfig.C}
	cppRule := &schema.SyntaxFlowRule{RuleName: "cpp-rule", Language: ssaconfig.CPP}
	javaRule := &schema.SyntaxFlowRule{RuleName: "java-rule", Language: ssaconfig.JAVA}
	generalRule := &schema.SyntaxFlowRule{RuleName: "general-rule", Language: ssaconfig.General}
	all := []*schema.SyntaxFlowRule{cRule, cppRule, javaRule, generalRule}

	cppUnit := &ssa.CompileUnit{Key: "cpp:main", Language: ssaconfig.CPP}
	cUnit := &ssa.CompileUnit{Key: "c:main", Language: ssaconfig.C}

	cppScan := &structScanState{rules: append([]*schema.SyntaxFlowRule(nil), all...)}
	require.ElementsMatch(t, []*schema.SyntaxFlowRule{cRule, cppRule, generalRule},
		cppScan.rulesForUnit(cppUnit, ssaconfig.CPP, false),
		"a C++ unit runs C and C++ rules without an explicit filter")
	cppScan.filterLanguage(ssaconfig.CPP, false)
	require.ElementsMatch(t, []*schema.SyntaxFlowRule{cRule, cppRule, generalRule}, cppScan.rules)

	cScan := &structScanState{rules: append([]*schema.SyntaxFlowRule(nil), all...)}
	require.ElementsMatch(t, []*schema.SyntaxFlowRule{cRule, generalRule},
		cScan.rulesForUnit(cUnit, ssaconfig.C, false),
		"a C unit must not inherit the C++ rules")
}

// TestStructScanLanguageFallsBackToBuilder covers an auto-detected project:
// BaseInfo.Language stays empty and only the chosen frontend knows the language.
func TestStructScanLanguageFallsBackToBuilder(t *testing.T) {
	cfg := &Config{}
	sc, err := ssaconfig.New(ssaconfig.ModeSSACompile)
	require.NoError(t, err)
	cfg.Config = sc
	require.Empty(t, cfg.structScanLanguage(), "no language and no builder means unknown")

	createPHP, ok := BuilderCreatorFor(ssaconfig.PHP)
	require.True(t, ok)
	cfg.LanguageBuilder = createPHP()
	require.Equal(t, ssaconfig.PHP, cfg.structScanLanguage(),
		"the frontend chosen by auto-detection decides the struct rule language")

	require.NoError(t, ssaconfig.WithProjectLanguage(ssaconfig.JAVA)(cfg.Config))
	require.Equal(t, ssaconfig.JAVA, cfg.structScanLanguage(),
		"an explicit project language wins over the builder")
}

func TestStructResidentOpcodeIndexSkipsEmptyResourceUnit(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/App.java", `
package demo;
public class App {
    void run() {
        System.out.println("ok");
    }
}
`)
	progName := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), progName)

	progs, err := ParseProjectWithFS(vf,
		WithLanguage(ssaconfig.JAVA),
		WithProgramName(progName),
		WithMemory(),
	)
	require.NoError(t, err)
	require.NotEmpty(t, progs)

	idx := &structResidentOpcodeIndex{prog: progs[0].Program}
	javaUnit := &CompileUnit{Key: "java:demo", Files: []string{"src/App.java"}}
	emptyUnit := &CompileUnit{Key: "resources:meta", Files: []string{"resources/meta.xml"}}

	require.True(t, idx.hasResidentForBound(progs[0].getStructBound(javaUnit)),
		"compiled Java unit must have resident IR")
	require.False(t, idx.hasResidentForBound(progs[0].getStructBound(emptyUnit)),
		"non-IR resource unit must be skipped by resident struct index")
	frame, err := sfvm.CompileRule("desc(mode: struct)\n*?{opcode:call} as $hit\nalert $hit")
	require.NoError(t, err)
	require.True(t, idx.canSkipResidentRule(frame.Codes), "an opcode-only rule can skip the empty unit")

	for _, bound := range []*structBound{
		nil,
		progs[0].getStructBound(javaUnit),
		progs[0].getStructBound(emptyUnit),
		{programName: progName, files: map[string]struct{}{"src/App.java": {}}},
		{programName: progName},
	} {
		for opcode, instructions := range idx.index {
			var want, got []int64
			for _, inst := range instructions {
				if bound.Allow(inst) {
					want = append(want, inst.GetId())
				}
			}
			for _, inst := range idx.get(opcode, bound) {
				got = append(got, inst.GetId())
			}
			require.ElementsMatch(t, want, got, "opcode %v, bound %+v", opcode, bound)
		}
	}
}

func TestStructResidentPruningPreservesResourcesAndExterns(t *testing.T) {
	for _, tc := range []struct {
		name, file, expression string
		language               ssaconfig.Language
		files                  map[string]string
	}{
		{
			name: "xml marker", file: "resources/meta.xml", language: ssaconfig.JAVA,
			expression: `${*.xml}.regexp(/fixture-marker/) as $hit`,
			files:      map[string]string{"Main.java": "class Main {}", "resources/meta.xml": "<root>fixture-marker</root>"},
		},
		{
			name: "extern root", file: "extern/only.yak", language: ssaconfig.Yak,
			expression: `*?{opcode:externlib} as $hit`,
			files:      map[string]string{"main.yak": "external.identity(1)"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vfs := filesys.NewVirtualFs()
			for file, content := range tc.files {
				vfs.AddFile(file, content)
			}
			name := strings.ReplaceAll(t.Name(), "/", "-")
			programs, err := ParseProjectWithFS(vfs, WithLanguage(tc.language), WithProgramName(name), WithMemory(),
				WithExternLib("external", map[string]any{"identity": func(n int) int { return n }}))
			require.NoError(t, err)
			require.Len(t, programs, 1)
			prog := programs[0]
			unit := &ssa.CompileUnit{Key: tc.name, Files: []string{tc.file}}
			rule, err := compileStructRuleContent("desc(mode: struct)\n" + tc.expression + "\nalert $hit")
			require.NoError(t, err)
			index := &structResidentOpcodeIndex{prog: prog.Program}
			require.False(t, index.hasResidentForBound(prog.getStructBound(unit)))
			run := func(index *structResidentOpcodeIndex) Values {
				t.Helper()
				state := &structScanState{ruleLoader: &sfvm.RuleLoader{}, rules: []*schema.SyntaxFlowRule{rule}}
				state.scanStructWithOpcodeIndex(prog, unit, index)
				require.Empty(t, state.errs)
				require.Len(t, state.results, 1)
				return state.results[0].GetValues("hit")
			}
			want := run(nil)
			require.NotEmpty(t, want)
			if tc.language == ssaconfig.JAVA {
				require.Len(t, want, 1)
				require.Equal(t, "fixture-marker", want[0].GetRange().GetText())
			}
			require.Equal(t, want.String(), run(index).String())
		})
	}
}

func TestStructRuleWorkBudgetContinuesAcrossUnits(t *testing.T) {
	vfs := filesys.NewVirtualFs()
	vfs.AddFile("a/A.java", `package a; class A { void run() { first("a"); } }`)
	vfs.AddFile("b/B.java", `package b; class B { void run() { second("b"); } }`)
	programs, err := ParseProjectWithFS(vfs, WithLanguage(ssaconfig.JAVA), WithProgramName(t.Name()), WithMemory(),
		WithStructRuleWorkLimit(1), WithStructIncludeWorkLimit(91))
	require.NoError(t, err)
	require.Len(t, programs, 1)
	prog := programs[0]
	rule, err := compileStructRuleContent(`
desc(mode: struct, title: "budget continuity")
first(* as $argOne)
second(* as $argTwo)
$argOne<typeName> as $one
$argTwo<typeName> as $two
alert $one
alert $two
`)
	require.NoError(t, err)
	state := prog.config.structScan
	require.NotNil(t, state)
	state.rules = []*schema.SyntaxFlowRule{rule}
	var a, b *ssa.CompileUnit
	for _, unit := range prog.Program.CompileUnits {
		switch unit.Key {
		case "java:a":
			a = unit
		case "java:b":
			b = unit
		}
	}
	require.NotNil(t, a)
	require.NotNil(t, b)
	state.ScanStruct(prog, a)
	budget := state.budgets[rule].work
	require.EqualValues(t, 1, budget.Visited())
	require.EqualValues(t, 91, budget.IncludeWorkLimit())
	require.False(t, budget.Exceeded())
	state.ScanStruct(prog, b)
	require.Same(t, budget, state.budgets[rule].work)
	require.True(t, budget.Exceeded())
}

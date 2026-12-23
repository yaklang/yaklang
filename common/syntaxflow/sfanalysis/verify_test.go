package sfanalysis

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
)

func TestEvaluateVerifyFilesystemWithRule_BlankIsNoop(t *testing.T) {
	rule := &schema.SyntaxFlowRule{Content: " \n\t "}
	require.NoError(t, EvaluateVerifyFilesystemWithRule(rule))
	require.NoError(t, EvaluateVerifyFilesystemWithRule(rule, WithStrictEmbeddedVerify()))
}

func TestEvaluateVerifyFilesystemWithRule_DefaultSkipsNegativeFilesystem(t *testing.T) {
	rule := &schema.SyntaxFlowRule{Content: `
desc(
	language: yaklang,
	'file://unsafe.yak': <<<EOF
a = 1;
EOF
	'safe://safe.yak': <<<EOF
a = 1;
EOF
)

a as $output;
alert $output;
`}

	require.NoError(t, EvaluateVerifyFilesystemWithRule(rule))
	require.ErrorContains(t, EvaluateVerifyFilesystemWithRule(rule, WithStrictEmbeddedVerify()), "alert symbol table not empty")
}

func TestLibraryVerifyExports(t *testing.T) {
	const fixtures = `desc(
	mode: "ssa"
	lib: "test-library"
	language: yaklang
	'file://example.yak': <<<POS
a = 1
POS
	'safefile://other.yak': <<<NEG
b = 2
NEG
)
`
	rule := &schema.SyntaxFlowRule{Content: fixtures + `a as $output; alert $output`}
	require.NoError(t, EvaluateVerifyFilesystemWithRule(rule, WithStrictEmbeddedVerify()))

	rule.Content = fixtures + `a as $output; b as $output; alert $output`
	require.ErrorContains(t, EvaluateVerifyFilesystemWithRule(rule, WithStrictEmbeddedVerify()), "alert symbol table not empty")
	require.ErrorContains(t, EvaluateVerifyFilesystemWithRule(rule, WithVerifyNegative(true)), "alert symbol table not empty")
}

func TestEvaluateVerifyFilesystemWithRule_HighSeverityEnforcesAlertHigh(t *testing.T) {
	rule := &schema.SyntaxFlowRule{Content: `
desc(
	language: yaklang,
	alert_high: 1,
	'file://unsafe.yak': <<<EOF
a = 1;
EOF
	'safefile://safe.yak': <<<EOF
b = 1;
EOF
)

a as $first;
a as $second;
alert $first for {level: "high"};
alert $second for {level: "high"};
`}

	// A rule that can emit high is strict even without WithStrictEmbeddedVerify:
	// two high alerts contradict the declared alert_high budget.
	require.ErrorContains(t, EvaluateVerifyFilesystemWithRule(rule), "alert symbol table is less than alert_high config")
	require.ErrorContains(t, EvaluateVerifyFilesystemWithRule(rule, WithStrictEmbeddedVerify()), "alert symbol table is less than alert_high config")
}

func TestEvaluateVerifyFilesystemWithRule_StructModeCompilesWithStructRule(t *testing.T) {
	rule := &schema.SyntaxFlowRule{Content: `
desc(
	mode: "struct"
	language: "java"
	alert_min: 1
	"file://Run.java": <<<POS
class Run {
  void bad(String cmd) throws Exception {
    Runtime.getRuntime().exec(cmd);
  }
}
POS
	"safefile://RunSafe.java": <<<NEG
class RunSafe {
  void ok() { System.out.println("no exec"); }
}
NEG
)
Runtime.getRuntime().exec(* as $cmd) as $call
alert $call for { title: "Runtime.exec" }
`}
	require.NoError(t, EvaluateVerifyFilesystemWithRule(rule, WithStrictEmbeddedVerify()))
}

func TestEvaluateVerifyFilesystemWithRule_SourceModeUsesFileSystem(t *testing.T) {
	rule := &schema.SyntaxFlowRule{Content: `
desc(
	mode: "source"
	language: "python"
	alert_min: 1
	"file://dyn.py": <<<POS
eval(user)
POS
	"safefile://dyn-safe.py": <<<NEG
print(user)
NEG
)
${*.py}.pattern_regex(/eval\s*\(/) as $call
alert $call
`}
	require.NoError(t, EvaluateVerifyFilesystemWithRule(rule, WithStrictEmbeddedVerify()))
}

func TestEvaluateVerifyFilesystemWithRule_SourceModeAlwaysChecksNegative(t *testing.T) {
	rule := &schema.SyntaxFlowRule{Content: `
desc(
	mode: "source"
	language: "python"
	alert_min: 1
	"file://dyn.py": <<<POS
eval(user)
POS
	"safefile://dyn-safe.py": <<<NEG
eval(user)
NEG
)
${*.py}.pattern_regex(/eval\s*\(/) as $call
alert $call
`}
	require.ErrorContains(t, EvaluateVerifyFilesystemWithRule(rule), "unexpected alert")
}

func TestEvaluateVerifyFilesystemWithRule_StructModeAlwaysChecksNegative(t *testing.T) {
	rule := &schema.SyntaxFlowRule{Content: `
desc(
	mode: "struct"
	language: "java"
	alert_min: 1
	"file://Run.java": <<<POS
class Run {
  void bad(String cmd) throws Exception {
    Runtime.getRuntime().exec(cmd);
  }
}
POS
	"safefile://RunSafe.java": <<<NEG
class RunSafe {
  void ok(String cmd) throws Exception {
    Runtime.getRuntime().exec(cmd);
  }
}
NEG
)
Runtime.getRuntime().exec(* as $cmd) as $call
alert $call for { title: "Runtime.exec" }
`}
	require.ErrorContains(t, EvaluateVerifyFilesystemWithRule(rule), "alert symbol table not empty")
}

func TestBuiltinStructRules_VerifyFilesystem(t *testing.T) {
	RunBuiltinRuleVerify(t, BuiltinVerifyFilter{Struct: true})
}

func TestVerifySeverityMinimums(t *testing.T) {
	for _, tc := range []struct{ key, level string }{
		{"alert_critical", "critical"},
		{"alert_medium", "middle"},
		{"alertMid", "middle"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			for _, n := range []int{1, 2} {
				rule := &schema.SyntaxFlowRule{Content: fmt.Sprintf(`desc(
language: yaklang, %s: %d,
'file://test.yak': <<<POS
a=1
POS
'safefile://safe.yak': <<<NEG
b=1
NEG
)
a as $hit; alert $hit for { level: "%s" }
`, tc.key, n, tc.level)}
				err := EvaluateVerifyFilesystemWithRule(rule, WithStrictEmbeddedVerify())
				if n == 1 {
					require.NoError(t, err)
				} else {
					require.Error(t, err)
				}
			}
		})
	}
}

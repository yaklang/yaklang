package ssaapi

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/syntaxflow/sfbuildin"
	"github.com/yaklang/yaklang/common/syntaxflow/sfbuildin/standards"
	"github.com/yaklang/yaklang/common/syntaxflow/sfdb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

// BUG-38 regression: the builtin C rules are not empty shells. Textbook sinks
// must still alert, and the dataflow rules must fire when the value comes from
// a source the C source library actually models (main argv / getenv / input
// functions). Helper-function parameters are deliberately not data sources
// today; that gap is recorded in TestC_BuiltinRules_HelperParamDataflowGap.
const (
	cRuleBufferOverflow = "数据流：检测C语言缓冲区溢出漏洞通用检查"
	cRuleDangerousInput = "结构匹配：审计C语言中的危险输入函数"
	cRuleFormatString   = "数据流：审计C语言中的格式化字符串漏洞"
	cRuleSystemPopen    = "结构匹配：C system/popen 命令执行"
	cRuleCommandInject  = "数据流：检测C语言命令注入漏洞"

	cRuleInsecureTempFile = "源码匹配：C 不安全临时文件"
	cRuleTOCTOU           = "源码匹配：C TOCTOU 竞态"
	cRuleIntegerOverflow  = "源码匹配：C 整数溢出导致分配不足"
	cRuleAllocaOverflow   = "源码匹配：C alloca 可变栈分配"
)

// cTextbookVulnMain feeds user input through main(argv) and getenv so every
// builtin rule has a source it can trace.
const cTextbookVulnMain = `
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

int main(int argc, char **argv) {
    char buf[64];
    char *env = getenv("USER_INPUT");
    strcpy(buf, argv[1]);
    gets(buf);
    sprintf(buf, "%s", argv[1]);
    snprintf(buf, sizeof(buf), "%s", env);
    system(argv[1]);
    printf(argv[1]);
    return 0;
}
`

// cTextbookVulnHelper is the shape from BUG-38: user input arrives as a
// function parameter instead of main(argv).
const cTextbookVulnHelper = `
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

void copy_unsafe(char *user_input) {
    char buf[64];
    strcpy(buf, user_input);
    gets(buf);
    sprintf(buf, "%s", user_input);
}

void cmd_inject(char *user) {
    char cmd[256];
    sprintf(cmd, "ls %s", user);
    system(cmd);
}

void fmt_string(char *user) {
    printf(user);
}
`

const cMemorySafetyVuln = `
#include <alloca.h>
#include <fcntl.h>
#include <stdlib.h>
#include <unistd.h>

void temp_file(void) {
    char *p = mktemp("/tmp/XXXXXX");
    char *q = tmpnam(NULL);
    char *r = tempnam("/tmp", "demo");
}

void toctou(const char *path) {
    if (access(path, F_OK) == 0) {
        int fd = open(path, O_RDONLY);
    }
}

void alloc_overflow(size_t n) {
    char *p = malloc(n * 2);
    char *q = realloc(p, n + 1);
}

void stack_alloc(size_t n) {
    char *p = alloca(n);
}
`

const cMemorySafetySafe = `
#include <alloca.h>
#include <fcntl.h>
#include <stdlib.h>
#include <unistd.h>

void temp_file(void) {
    char tmpl[] = "/tmp/XXXXXX";
    int fd = mkstemp(tmpl);
}

void no_toctou(const char *path) {
    int fd = open(path, O_RDONLY | O_NOFOLLOW);
}

void alloc_ok(size_t n) {
    char *p = malloc(n);
    char *q = calloc(n, 1);
}

void stack_ok(void) {
    char *p = alloca(64);
}
`

var cBuiltinRulesOnce struct {
	once sync.Once
	err  error
}

// loadCBuiltinRules imports the embedded corpus once so include() can resolve
// libraries such as c-user-input and c-file-path.
func loadCBuiltinRules(t *testing.T) {
	t.Helper()
	cBuiltinRulesOnce.once.Do(func() {
		yakit.InitialDatabase()
		cBuiltinRulesOnce.err = sfbuildin.SyncEmbedRule()
	})
	require.NoError(t, cBuiltinRulesOnce.err)
}

func runCBuiltinRule(t *testing.T, title, code string) *ssaapi.SyntaxFlowResult {
	t.Helper()
	loadCBuiltinRules(t)

	rule, err := sfdb.GetRulePure(title)
	require.NoErrorf(t, err, "builtin rule %q not found", title)
	require.NotEmptyf(t, rule.Content, "builtin rule %q has empty content", title)
	require.Truef(t,
		strings.Contains(rule.Content, "as $") || strings.Contains(rule.Content, "alert $"),
		"builtin rule %q has no executable match statement", title)

	if strings.Contains(rule.Content, `mode: "source"`) {
		target := ssaapi.NewSourceQueryTarget(t.Name(), map[string]string{"bad.c": code})
		result, err := target.SyntaxFlowWithError(rule.Content)
		require.NoErrorf(t, err, "run builtin source rule %q", title)
		return result
	}

	prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.C))
	require.NoError(t, err)
	result, err := prog.SyntaxFlowWithError(rule.Content)
	require.NoErrorf(t, err, "run builtin rule %q", title)
	return result
}

func requireCBuiltinAlert(t *testing.T, title, code, alertVar string) {
	t.Helper()
	result := runCBuiltinRule(t, title, code)
	values := result.GetValues(alertVar)
	require.Greaterf(t, values.Len(), 0,
		"builtin rule %q should alert $%s, got 0", title, alertVar)
	t.Logf("%s -> $%s = %s", title, alertVar, values.String())
}

func requireCBuiltinNoAlert(t *testing.T, title, code, alertVar string) {
	t.Helper()
	result := runCBuiltinRule(t, title, code)
	require.Zerof(t, result.GetValues(alertVar).Len(),
		"builtin rule %q should not alert $%s on the safe sample", title, alertVar)
}

// TestC_BuiltinRules_TextbookVulnsDetected proves each textbook CWE in the
// BUG-38 sample is covered once the input reaches main(argv)/getenv.
func TestC_BuiltinRules_TextbookVulnsDetected(t *testing.T) {
	cases := []struct {
		name     string
		title    string
		alertVar string
	}{
		{"strcpy/sprintf buffer overflow", cRuleBufferOverflow, "high"},
		{"gets dangerous input", cRuleDangerousInput, "high"},
		{"printf format string", cRuleFormatString, "high"},
		{"system command execution", cRuleSystemPopen, "hit"},
		{"system command injection", cRuleCommandInject, "high"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requireCBuiltinAlert(t, tc.title, cTextbookVulnMain, tc.alertVar)
		})
	}
}

// TestC_BuiltinRules_StructuralSinksDetectedFromHelperParams proves the
// structural C rules still fire on the BUG-38 helper-parameter sample, so a
// zero-result scan cannot be explained by these rules being desc-only shells.
func TestC_BuiltinRules_StructuralSinksDetectedFromHelperParams(t *testing.T) {
	cases := []struct {
		name     string
		title    string
		alertVar string
	}{
		{"gets", cRuleDangerousInput, "high"},
		{"printf(user)", cRuleFormatString, "high"},
		{"system(cmd)", cRuleSystemPopen, "hit"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requireCBuiltinAlert(t, tc.title, cTextbookVulnHelper, tc.alertVar)
		})
	}
}

// TestC_BuiltinRules_HelperParamDataflowGap records the real reason the exact
// BUG-38 helper sample only partially alerts: the dataflow rules use
// c-user-input, whose sources are main(argv), getenv, fgets/gets/scanf/read and
// recv*, not arbitrary function parameters. Add the parameter sources and
// these two cases should start alerting; until then the test only logs.
func TestC_BuiltinRules_HelperParamDataflowGap(t *testing.T) {
	cases := []struct {
		name     string
		title    string
		alertVar string
	}{
		{"strcpy/sprintf dataflow", cRuleBufferOverflow, "high"},
		{"system dataflow", cRuleCommandInject, "high"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := runCBuiltinRule(t, tc.title, cTextbookVulnHelper)
			if got := result.GetValues(tc.alertVar).Len(); got == 0 {
				t.Logf("known gap [BUG-38]: %q does not treat helper params as sources, $%s=0",
					tc.title, tc.alertVar)
			}
		})
	}
}

// TestC_BuiltinRules_NewMemorySafetyCoverage covers the common C memory-safety
// gaps added in this change: insecure temp files, TOCTOU, integer overflow in
// allocation size, and variable-size alloca.
func TestC_BuiltinRules_NewMemorySafetyCoverage(t *testing.T) {
	cases := []struct {
		name  string
		title string
	}{
		{"insecure temp file", cRuleInsecureTempFile},
		{"TOCTOU", cRuleTOCTOU},
		{"integer overflow allocation", cRuleIntegerOverflow},
		{"alloca variable size", cRuleAllocaOverflow},
	}
	for _, tc := range cases {
		t.Run(tc.name+"_unsafe", func(t *testing.T) {
			requireCBuiltinAlert(t, tc.title, cMemorySafetyVuln, "hit")
		})
		t.Run(tc.name+"_safe", func(t *testing.T) {
			requireCBuiltinNoAlert(t, tc.title, cMemorySafetySafe, "hit")
		})
	}
}

// TestC_BuiltinRules_MetadataAndOWASPClassification documents which C rules
// belong to OWASP Top 10 and which are memory-safety rules outside OWASP.
// It also prevents a future rule from silently shipping without a CWE/level.
func TestC_BuiltinRules_MetadataAndOWASPClassification(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", "..", "..", "..", ".."))
	cDir := filepath.Join(root, "common", "syntaxflow", "sfbuildin", "buildin", "c")
	require.DirExists(t, cDir, "C builtin rule directory not found")

	enricher, err := standards.GetGlobalEnricher()
	require.NoError(t, err)

	// OWASP Top 10 2021 has no memory-safety category. These CWEs must stay
	// out of the OWASP groups so `owasp-web` does not pretend to cover them.
	memorySafetyCWEs := map[string]bool{
		"CWE-119": true, "CWE-120": true, "CWE-121": true, "CWE-134": true,
		"CWE-190": true, "CWE-367": true, "CWE-401": true, "CWE-415": true,
		"CWE-416": true, "CWE-457": true, "CWE-476": true, "CWE-787": true,
	}
	// These CWE families are represented by OWASP Top 10 categories.
	owaspCWEs := map[string]bool{
		"CWE-22": true, "CWE-77": true, "CWE-78": true, "CWE-79": true,
		"CWE-89": true, "CWE-90": true, "CWE-94": true, "CWE-113": true,
		"CWE-200": true, "CWE-259": true, "CWE-287": true, "CWE-295": true,
		"CWE-319": true, "CWE-327": true, "CWE-338": true, "CWE-352": true,
		"CWE-377": true, "CWE-434": true, "CWE-489": true, "CWE-601": true,
		"CWE-611": true, "CWE-798": true, "CWE-918": true, "CWE-942": true,
	}

	seen := 0
	err = filepath.WalkDir(cDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".sf") {
			return nil
		}
		rel, err := filepath.Rel(cDir, path)
		require.NoError(t, err)
		if strings.HasPrefix(filepath.ToSlash(rel), "lib/") {
			return nil
		}
		seen++

		block := readTopLevelDesc(t, path)
		title := descStringField(block, "title_zh")
		cwe := descStringField(block, "cwe")
		level := descStringField(block, "level")
		require.NotEmptyf(t, title, "%s: empty title_zh", rel)
		require.NotEmptyf(t, cwe, "%s: empty cwe", rel)
		require.NotEmptyf(t, level, "%s: empty level", rel)

		groups := enricher.EnrichGroupNames(title, path, []string{cwe})
		hasOWASP := false
		hasCWETop25 := false
		for _, group := range groups {
			if strings.HasPrefix(group, "OWASP ") {
				hasOWASP = true
			}
			if group == "CWE Top 25 (2023)" {
				hasCWETop25 = true
			}
		}

		require.Falsef(t, memorySafetyCWEs[cwe] && hasOWASP,
			"%s (%s): memory-safety CWE must not be tagged as OWASP Top 10", rel, cwe)
		require.Truef(t, memorySafetyCWEs[cwe] || owaspCWEs[cwe],
			"%s (%s): CWE is not classified as OWASP or memory-safety", rel, cwe)
		if owaspCWEs[cwe] {
			require.Truef(t, hasOWASP, "%s (%s): expected an OWASP group, got %v", rel, cwe, groups)
		}
		switch cwe {
		case "CWE-119", "CWE-190", "CWE-416", "CWE-476", "CWE-918":
			require.Truef(t, hasCWETop25, "%s (%s): expected CWE Top 25 group, got %v", rel, cwe, groups)
		}
		return nil
	})
	require.NoError(t, err)
	require.Greater(t, seen, 30, "expected the full C rule corpus, got %d non-lib rules", seen)

	// The BUG-38 example: format string is high, not info.
	formatPath := filepath.Join(cDir, "cwe-134-format-string-vulnerability", "c-format-string.sf")
	formatBlock := readTopLevelDesc(t, formatPath)
	require.Equal(t, "high", descStringField(formatBlock, "level"))
	require.Equal(t, "CWE-134", descStringField(formatBlock, "cwe"))
}

func readTopLevelDesc(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	s := string(content)
	start := strings.Index(s, "desc(")
	require.GreaterOrEqual(t, start, 0, "%s: no desc()", path)
	rest := s[start:]
	if end := strings.Index(rest, "\n)\n"); end >= 0 {
		return rest[:end+2]
	}
	return rest
}

func descStringField(block, name string) string {
	re := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(name) + `\s*:\s*"([^"]*)"`)
	match := re.FindStringSubmatch(block)
	if len(match) == 2 {
		return match[1]
	}
	return ""
}

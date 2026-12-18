package test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/consts"
	_ "github.com/yaklang/yaklang/common/yak"
)

// createTempFileWithContent creates a temp file with the given content and returns the file path.
func createTempFileWithContent(t *testing.T, prefix, content string) string {
	t.Helper()
	tmp, err := consts.TempFile(prefix)
	if err != nil {
		t.Fatalf("failed to create temp file: %v", err)
	}
	if _, err := tmp.WriteString(content); err != nil {
		tmp.Close()
		t.Fatalf("failed to write temp file: %v", err)
	}
	tmp.Close()
	return tmp.Name()
}

// runGrepWithErr executes the grep tool and returns stdout, stderr, and any execution error.
func runGrepWithErr(t *testing.T, params aitool.InvokeParams) (string, string, error) {
	t.Helper()
	grepTool := getGrepToolFromEmbed(t)
	stdout := bytes.NewBuffer(nil)
	stderr := bytes.NewBuffer(nil)
	_, err := grepTool.Callback(context.Background(), params, nil, stdout, stderr)
	return stdout.String(), stderr.String(), err
}

// runGrep executes the grep tool with given params and returns stdout string.
func runGrep(t *testing.T, params aitool.InvokeParams) string {
	t.Helper()
	stdoutStr, _, err := runGrepWithErr(t, params)
	if err != nil {
		t.Fatalf("grep tool execution failed: %v", err)
	}
	return stdoutStr
}

// TestGrepTool_DefaultModeIsRegexp verifies that when pattern-mode is NOT provided,
// grep defaults to regexp matching (not substr).
// This is the critical fix: previously the default was "substr", causing AI-generated
// regex patterns like `db\.Exec\(` to be treated as literals (with backslashes).
func TestGrepTool_DefaultModeIsRegexp(t *testing.T) {
	content := `line1: db.Exec("SELECT 1")
line2: db.Query("SELECT 2")
line3: some other text
line4: db.Exec("DELETE FROM users")
`
	tmpPath := createTempFileWithContent(t, "grep_default_regexp_*.go", content)

	// Do NOT pass pattern-mode — should default to regexp
	stdoutStr := runGrep(t, aitool.InvokeParams{
		"path":    tmpPath,
		"pattern": `db\.Exec\(`,
	})
	t.Logf("stdout:\n%s", stdoutStr)

	if strings.Contains(stdoutStr, "matched 0 results") || strings.Contains(stdoutStr, "No matches found") {
		t.Fatalf("BUG: default pattern-mode should be regexp, but pattern `db\\.Exec\\(` matched 0 results.\n"+
			"This means the default is still substr (treating backslashes as literals).\nstdout:\n%s", stdoutStr)
	}
	if !strings.Contains(stdoutStr, "2 matches") {
		t.Fatalf("expected 2 matches for `db\\.Exec\\(` in regexp mode, got:\n%s", stdoutStr)
	}
	if !strings.Contains(stdoutStr, "db.Exec") {
		t.Fatalf("expected output to contain 'db.Exec', got:\n%s", stdoutStr)
	}
	t.Log("OK: default pattern-mode is regexp, regex patterns work without explicit mode")
}

// TestGrepTool_InvalidRegexpFailsExplicitly verifies that invalid regex patterns
// (including unsupported PCRE lookahead like (?!...) and unbalanced parens like "exec(")
// fail loudly with a non-nil error in ALL regexp modes (default, regexp, re, regex)
// instead of silently falling back to literal substring or returning "No matches found".
func TestGrepTool_InvalidRegexpFailsExplicitly(t *testing.T) {
	content := `Req(legacy): bad label
Rsp(legacy): bad label
exec("ls")
`
	tmpPath := createTempFileWithContent(t, "grep_invalid_regexp_*.txt", content)

	cases := []struct {
		name    string
		pattern string
	}{
		{name: "pcre_negative_lookahead", pattern: `Req(?!：)|Rsp(?!：)`},
		{name: "unbalanced_paren", pattern: `exec(`},
	}
	modes := []string{"", "regexp", "re", "regex"}

	for _, tc := range cases {
		for _, mode := range modes {
			label := mode
			if label == "" {
				label = "default"
			}
			t.Run(tc.name+"/mode="+label, func(t *testing.T) {
				params := aitool.InvokeParams{
					"path":    tmpPath,
					"pattern": tc.pattern,
				}
				if mode != "" {
					params["pattern-mode"] = mode
				}
				stdoutStr, _, err := runGrepWithErr(t, params)
				if err == nil {
					t.Fatalf("expected compile error for invalid regexp %q in mode %q, but succeeded.\nstdout:\n%s", tc.pattern, label, stdoutStr)
				}
				if !strings.Contains(err.Error(), "invalid regexp pattern") {
					t.Fatalf("expected error to mention 'invalid regexp pattern', got: %v", err)
				}
				if !strings.Contains(err.Error(), "RE2") || !strings.Contains(err.Error(), "substr") {
					t.Fatalf("expected error to mention RE2 and substr hint, got: %v", err)
				}
				if strings.Contains(stdoutStr, "No matches found") || strings.Contains(stdoutStr, "matched 0") {
					t.Fatalf("invalid regexp must NOT emit misleading 0-match output.\nstdout:\n%s", stdoutStr)
				}
			})
		}
	}
}

// TestGrepTool_FilesWithMatchesMode_InvalidRegexpFailsExplicitly verifies that
// files_with_matches mode also fails explicitly on invalid regexp instead of returning 0 files.
func TestGrepTool_FilesWithMatchesMode_InvalidRegexpFailsExplicitly(t *testing.T) {
	content := `eval("code")
safe_function()
`
	tmpPath := createTempFileWithContent(t, "grep_fwm_invalid_*.go", content)

	stdoutStr, _, err := runGrepWithErr(t, aitool.InvokeParams{
		"path":        tmpPath,
		"pattern":     "eval(",
		"output-mode": "files_with_matches",
	})
	if err == nil {
		t.Fatalf("expected compile error for invalid regexp 'eval(' in files_with_matches mode, got stdout:\n%s", stdoutStr)
	}
	if strings.Contains(stdoutStr, "No files matched") || strings.Contains(stdoutStr, "matched 0") {
		t.Fatalf("invalid regexp must NOT emit misleading 0-file output.\nstdout:\n%s", stdoutStr)
	}
}

// TestGrepTool_SubstrModeUnaffectedByRegexpDefault verifies that explicitly setting
// pattern-mode to "substr" still performs literal substring matching (no regex).
// The regex metacharacters in the pattern should have no special meaning.
func TestGrepTool_SubstrModeUnaffectedByRegexpDefault(t *testing.T) {
	content := `the pattern is db\.Exec\( literally
this has db.Exec( which is different
`
	tmpPath := createTempFileWithContent(t, "grep_substr_explicit_*.txt", content)

	stdoutStr := runGrep(t, aitool.InvokeParams{
		"path":         tmpPath,
		"pattern":      `db\.Exec\(`,
		"pattern-mode": "substr",
	})
	t.Logf("stdout:\n%s", stdoutStr)

	// In substr mode, `db\.Exec\(` is searched as a literal string (with backslashes).
	// Only line 1 contains the literal "db\.Exec\(" (with actual backslash characters).
	if !strings.Contains(stdoutStr, "1 matches") {
		t.Fatalf("expected exactly 1 match for literal 'db\\.Exec\\(' in substr mode.\n"+
			"substr mode should NOT interpret backslashes as regex escapes.\nstdout:\n%s", stdoutStr)
	}
	if !strings.Contains(stdoutStr, `db\.Exec\(`) {
		t.Fatalf("expected the matched line to contain the literal pattern, got:\n%s", stdoutStr)
	}
	t.Log("OK: substr mode treats pattern as literal, unaffected by regexp default")
}

// TestGrepTool_IsubstrModeStillCaseInsensitive verifies that isubstr mode remains
// case-insensitive matching and is not affected by the regexp default change.
func TestGrepTool_IsubstrModeStillCaseInsensitive(t *testing.T) {
	content := `DatabaseConnection.Execute("query1")
databaseconnection.execute("query2")
DATABASECONNECTION.EXECUTE("query3")
unrelated line here
`
	tmpPath := createTempFileWithContent(t, "grep_isubstr_*.txt", content)

	stdoutStr := runGrep(t, aitool.InvokeParams{
		"path":         tmpPath,
		"pattern":      "DatabaseConnection.Execute",
		"pattern-mode": "isubstr",
	})
	t.Logf("stdout:\n%s", stdoutStr)

	if !strings.Contains(stdoutStr, "3 matches") {
		t.Fatalf("expected 3 matches for case-insensitive 'DatabaseConnection.Execute', got:\n%s", stdoutStr)
	}
	t.Log("OK: isubstr mode is case-insensitive and unaffected by regexp default change")
}

// TestGrepTool_DefaultModeValidRegexp_NoFallback verifies that when pattern-mode is
// default (regexp) and the pattern IS a valid regex, it uses regexp matching (no fallback).
func TestGrepTool_DefaultModeValidRegexp_NoFallback(t *testing.T) {
	content := `func handleRequest(w http.ResponseWriter, r *http.Request) {}
func handleResponse(w http.ResponseWriter) {}
func handle() {}
func notAHandler(x int) {}
`
	tmpPath := createTempFileWithContent(t, "grep_valid_regexp_*.go", content)

	stdoutStr := runGrep(t, aitool.InvokeParams{
		"path":    tmpPath,
		"pattern": `func handle\w+\(`,
	})
	t.Logf("stdout:\n%s", stdoutStr)

	if strings.Contains(stdoutStr, "No matches found") {
		t.Fatalf("BUG: valid regex 'func handle\\w+\\(' should match, got no matches.\nstdout:\n%s", stdoutStr)
	}
	// Should match handleRequest and handleResponse (handle() doesn't match \w+ which needs 1+ chars after "handle")
	if !strings.Contains(stdoutStr, "2 matches") {
		t.Fatalf("expected 2 matches for 'func handle\\w+\\(' (handleRequest, handleResponse), got:\n%s", stdoutStr)
	}
	if strings.Contains(stdoutStr, "auto-fallback") {
		t.Fatalf("BUG: valid regex should NOT trigger auto-fallback.\nstdout:\n%s", stdoutStr)
	}
	t.Log("OK: valid regex in default mode works correctly without fallback")
}

// TestGrepTool_MultiplePatterns_CommaSeparatedAndQuantifiers verifies:
// 1. Multiple valid comma-separated regex patterns each match.
// 2. If any subpattern is invalid regex, the whole call fails loudly instead of silent fallback.
// 3. Commas inside regex quantifiers {m,n} or character classes [a,b] are NOT split.
func TestGrepTool_MultiplePatterns_CommaSeparatedAndQuantifiers(t *testing.T) {
	content := `os.Exec("cmd")
os.exec("cmd")
system("cmd")
ip=10.20.30.40
pair=a,b
`
	tmpPath := createTempFileWithContent(t, "grep_multi_pattern_*.go", content)

	// 1. Multiple valid comma-separated regex patterns
	stdoutStr := runGrep(t, aitool.InvokeParams{
		"path":    tmpPath,
		"pattern": `os\.Exec,system\(`,
	})
	if !strings.Contains(stdoutStr, "2 matches") || !strings.Contains(stdoutStr, "os.Exec") || !strings.Contains(stdoutStr, "system(") {
		t.Fatalf("expected 2 matches for 'os\\.Exec,system\\(', got:\n%s", stdoutStr)
	}

	// 2. Mixed valid + invalid comma-separated regex fails explicitly
	_, _, err := runGrepWithErr(t, aitool.InvokeParams{
		"path":    tmpPath,
		"pattern": `os\.Exec,system(`,
	})
	if err == nil {
		t.Fatalf("expected error when one of comma-separated regex patterns is invalid")
	}

	// 3. Quantifier {1,3} must NOT be split on comma
	stdoutQuant := runGrep(t, aitool.InvokeParams{
		"path":    tmpPath,
		"pattern": `\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}`,
	})
	if !strings.Contains(stdoutQuant, "10.20.30.40") {
		t.Fatalf("expected quantifier regex with comma to match IP address, got:\n%s", stdoutQuant)
	}

	// 4. Character class [a,b] must NOT be split on comma
	stdoutClass := runGrep(t, aitool.InvokeParams{
		"path":    tmpPath,
		"pattern": `pair=[a,b]{3}`,
	})
	if !strings.Contains(stdoutClass, "pair=a,b") {
		t.Fatalf("expected character class regex with comma to match 'pair=a,b', got:\n%s", stdoutClass)
	}
}

// TestGrepTool_InvalidParamsFailExplicitly verifies invalid pattern-mode, limit, offset,
// and missing paths fail loudly instead of silently returning 0 matches.
func TestGrepTool_InvalidParamsFailExplicitly(t *testing.T) {
	tmpPath := createTempFileWithContent(t, "grep_invalid_params_*.txt", "hello world\n")

	invalidCases := []struct {
		name   string
		params aitool.InvokeParams
	}{
		{
			name:   "unknown_pattern_mode",
			params: aitool.InvokeParams{"path": tmpPath, "pattern": "hello", "pattern-mode": "pcre"},
		},
		{
			name:   "zero_limit",
			params: aitool.InvokeParams{"path": tmpPath, "pattern": "hello", "limit": 0},
		},
		{
			name:   "negative_limit",
			params: aitool.InvokeParams{"path": tmpPath, "pattern": "hello", "limit": -5},
		},
		{
			name:   "negative_offset",
			params: aitool.InvokeParams{"path": tmpPath, "pattern": "hello", "offset": -1},
		},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			stdoutStr, _, err := runGrepWithErr(t, tc.params)
			if err == nil {
				t.Fatalf("expected invocation error for case %s, but succeeded.\nstdout:\n%s", tc.name, stdoutStr)
			}
		})
	}

	t.Run("nonexistent_path_is_execution_failure", func(t *testing.T) {
		grepTool := getGrepToolFromEmbed(t)
		res, err := grepTool.InvokeWithParams(aitool.InvokeParams{
			"path":    tmpPath + "_does_not_exist",
			"pattern": "hello",
		})
		if err != nil {
			t.Fatalf("expected execution failure (protocol completed) for nonexistent path, got invocation err: %v", err)
		}
		if res == nil || !res.Success {
			t.Fatalf("expected protocol completion for nonexistent path, got: %+v", res)
		}
		status, detail := res.GetExecutionStatus()
		if status != aitool.ToolExecutionStatusFailed {
			t.Fatalf("expected execution_status=failed for nonexistent path, got %q (detail=%q)", status, detail)
		}
		timeline := res.String()
		if strings.Contains(timeline, "No matches found") || strings.Contains(timeline, "matched 0") {
			t.Fatalf("nonexistent path must NOT emit misleading 0-match output:\n%s", timeline)
		}
	})
}

// TestGrepTool_TruncationNotice verifies that hitting limit emits an explicit [TRUNCATED]
// notice so callers do not confuse a capped scan with complete results.
func TestGrepTool_TruncationNotice(t *testing.T) {
	content := "hit 1\nhit 2\nhit 3\nhit 4\nhit 5\n"
	tmpPath := createTempFileWithContent(t, "grep_trunc_*.txt", content)

	truncatedOut := runGrep(t, aitool.InvokeParams{
		"path":    tmpPath,
		"pattern": `hit \d`,
		"limit":   3,
	})
	if !strings.Contains(truncatedOut, "[TRUNCATED]") {
		t.Fatalf("expected [TRUNCATED] notice when limit is hit, got:\n%s", truncatedOut)
	}

	completeOut := runGrep(t, aitool.InvokeParams{
		"path":    tmpPath,
		"pattern": `hit \d`,
		"limit":   10,
	})
	if strings.Contains(completeOut, "[TRUNCATED]") {
		t.Fatalf("did not expect [TRUNCATED] notice when all matches fit within limit, got:\n%s", completeOut)
	}
}

// TestGrepTool_DefaultMode_SimplePattern_WorksLikeBashGrep verifies that simple
// literal patterns (and valid regex patterns) work in default regexp mode.
func TestGrepTool_DefaultMode_SimplePattern_WorksLikeBashGrep(t *testing.T) {
	var sb strings.Builder
	for i := 1; i <= 100; i++ {
		sb.WriteString(fmt.Sprintf("line %d: some content\n", i))
	}
	sb.WriteString("line 101: func main() {\n")
	sb.WriteString("line 102: }\n")
	for i := 103; i <= 200; i++ {
		sb.WriteString(fmt.Sprintf("line %d: more content\n", i))
	}

	tmpPath := createTempFileWithContent(t, "grep_simple_pattern_*.go", sb.String())

	stdoutStr := runGrep(t, aitool.InvokeParams{
		"path":    tmpPath,
		"pattern": "func main",
	})
	t.Logf("stdout:\n%s", stdoutStr)

	if strings.Contains(stdoutStr, "No matches found") || strings.Contains(stdoutStr, "matched 0") {
		t.Fatalf("BUG: simple pattern 'func main' should match in default mode.\nstdout:\n%s", stdoutStr)
	}
	if !strings.Contains(stdoutStr, "1 matches") {
		t.Fatalf("expected exactly 1 match for 'func main', got:\n%s", stdoutStr)
	}
}

// grepCleanZeroMessage returns the clean-scan zero-hit message for an output mode.
func grepCleanZeroMessage(mode string) string {
	if mode == "files_with_matches" {
		return "No files matched"
	}
	return "No matches found"
}

// requireNoMisleadingZero fails when the tool output claims a verified zero-match
// result even though part of the scan target could not be read.
func requireNoMisleadingZero(t *testing.T, output string) {
	t.Helper()
	for _, forbidden := range []string{"No matches found", "No files matched", "matched 0"} {
		require.NotContains(t, output, forbidden,
			"output must not claim a verified zero-match result when part of the scan target was unreadable")
	}
}

// TestGrepTool_DirectoryReadErrorsAndCompleteness verifies that grep never reports
// a false clean "No matches found" when in-scope files/directories cannot be read:
//   - 0 hits + unreadable path          -> execution_status=failed (never "No matches found")
//   - >0 hits + unreadable path         -> hits preserved + factual [WARN] notice
//   - 0 hits + excluded unreadable dir  -> clean verified zero (directory pruning)
//   - 0 hits + all paths readable       -> clean verified zero (control group)
func TestGrepTool_DirectoryReadErrorsAndCompleteness(t *testing.T) {
	canChmod := runtime.GOOS != "windows" && os.Geteuid() != 0

	invoke := func(t *testing.T, params aitool.InvokeParams) *aitool.ToolResult {
		t.Helper()
		res, err := getGrepToolFromEmbed(t).InvokeWithParams(params)
		require.NoError(t, err)
		require.NotNil(t, res)
		require.True(t, res.Success, "invocation protocol must complete:\n%s", res.String())
		return res
	}

	for _, mode := range []string{"content", "files_with_matches"} {
		mode := mode
		t.Run("mode="+mode, func(t *testing.T) {
			cleanZero := grepCleanZeroMessage(mode)

			t.Run("unreadable_target_file_is_unverifiable_zero", func(t *testing.T) {
				if !canChmod {
					t.Skip("chmod 0o000 does not block reads on Windows or when running as root")
				}
				dir := t.TempDir()
				target := filepath.Join(dir, "secret.txt")
				require.NoError(t, os.WriteFile(target, []byte("SECRET_TOKEN_ALPHA\n"), 0o644))
				require.NoError(t, os.Chmod(target, 0o000))
				t.Cleanup(func() { _ = os.Chmod(target, 0o644) })

				res := invoke(t, aitool.InvokeParams{
					"path":        dir,
					"pattern":     "SECRET_TOKEN_ALPHA",
					"output-mode": mode,
				})
				status, detail := res.GetExecutionStatus()
				require.Equal(t, aitool.ToolExecutionStatusFailed, status, "detail=%s", detail)
				require.Contains(t, detail, "could not be read")
				require.Contains(t, res.String(), "secret.txt")
				requireNoMisleadingZero(t, res.String())
			})

			t.Run("broken_symlink_is_unverifiable_zero", func(t *testing.T) {
				if runtime.GOOS == "windows" {
					t.Skip("symlink creation requires extra privileges on Windows")
				}
				dir := t.TempDir()
				require.NoError(t, os.Symlink(filepath.Join(dir, "missing-target"), filepath.Join(dir, "broken_link.txt")))

				res := invoke(t, aitool.InvokeParams{
					"path":        dir,
					"pattern":     "SECRET_TOKEN_ALPHA",
					"output-mode": mode,
				})
				status, detail := res.GetExecutionStatus()
				require.Equal(t, aitool.ToolExecutionStatusFailed, status, "detail=%s", detail)
				require.Contains(t, res.String(), "broken_link.txt")
				requireNoMisleadingZero(t, res.String())
			})

			t.Run("unreadable_subdirectory_is_unverifiable_zero", func(t *testing.T) {
				if !canChmod {
					t.Skip("chmod 0o000 does not block reads on Windows or when running as root")
				}
				dir := t.TempDir()
				locked := filepath.Join(dir, "locked_dir")
				require.NoError(t, os.MkdirAll(locked, 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(locked, "inside.txt"), []byte("SECRET_TOKEN_ALPHA\n"), 0o644))
				require.NoError(t, os.Chmod(locked, 0o000))
				t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

				res := invoke(t, aitool.InvokeParams{
					"path":        dir,
					"pattern":     "SECRET_TOKEN_ALPHA",
					"output-mode": mode,
				})
				status, detail := res.GetExecutionStatus()
				require.Equal(t, aitool.ToolExecutionStatusFailed, status, "detail=%s", detail)
				require.Contains(t, res.String(), "locked_dir")
				requireNoMisleadingZero(t, res.String())
			})

			assertWarnWithHits := func(t *testing.T, res *aitool.ToolResult) {
				t.Helper()
				status, detail := res.GetExecutionStatus()
				require.NotEqual(t, aitool.ToolExecutionStatusFailed, status, "hits with skipped unreadable path should preserve hits without failing: detail=%s", detail)
				timeline := res.String()
				require.Contains(t, timeline, "readable.txt")
				require.Contains(t, timeline, "[WARN] Skipped unreadable path(s):")
			}

			t.Run("hits_plus_unreadable_sibling_preserves_hits_with_warn", func(t *testing.T) {
				if !canChmod {
					t.Skip("chmod 0o000 does not block reads on Windows or when running as root")
				}
				dir := t.TempDir()
				readable := filepath.Join(dir, "readable.txt")
				locked := filepath.Join(dir, "locked.txt")
				require.NoError(t, os.WriteFile(readable, []byte("HIT_TOKEN_ALPHA\n"), 0o644))
				require.NoError(t, os.WriteFile(locked, []byte("HIT_TOKEN_ALPHA\n"), 0o644))
				require.NoError(t, os.Chmod(locked, 0o000))
				t.Cleanup(func() { _ = os.Chmod(locked, 0o644) })

				res := invoke(t, aitool.InvokeParams{
					"path":        dir,
					"pattern":     "HIT_TOKEN_ALPHA",
					"output-mode": mode,
				})
				assertWarnWithHits(t, res)
			})

			t.Run("hits_plus_broken_symlink_preserves_hits_with_warn", func(t *testing.T) {
				if runtime.GOOS == "windows" {
					t.Skip("symlink creation requires extra privileges on Windows")
				}
				dir := t.TempDir()
				require.NoError(t, os.WriteFile(filepath.Join(dir, "readable.txt"), []byte("HIT_TOKEN_ALPHA\n"), 0o644))
				require.NoError(t, os.Symlink(filepath.Join(dir, "missing-target"), filepath.Join(dir, "broken.txt")))

				res := invoke(t, aitool.InvokeParams{
					"path":        dir,
					"pattern":     "HIT_TOKEN_ALPHA",
					"output-mode": mode,
				})
				assertWarnWithHits(t, res)
			})

			t.Run("excluded_unreadable_directory_is_pruned_cleanly", func(t *testing.T) {
				if !canChmod {
					t.Skip("chmod 0o000 does not block reads on Windows or when running as root")
				}
				dir := t.TempDir()
				secretDir := filepath.Join(dir, "secret_dir")
				require.NoError(t, os.MkdirAll(secretDir, 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(secretDir, "hidden.txt"), []byte("NONEXISTENT_TOKEN_ALPHA\n"), 0o644))
				require.NoError(t, os.WriteFile(filepath.Join(dir, "ok.txt"), []byte("clean content\n"), 0o644))
				require.NoError(t, os.Chmod(secretDir, 0o000))
				t.Cleanup(func() { _ = os.Chmod(secretDir, 0o755) })

				res := invoke(t, aitool.InvokeParams{
					"path":        dir,
					"pattern":     "NONEXISTENT_TOKEN_ALPHA",
					"output-mode": mode,
					"exclude":     "secret_dir",
				})
				status, detail := res.GetExecutionStatus()
				require.NotEqual(t, aitool.ToolExecutionStatusFailed, status, "excluded unreadable dirs must not fail the scan: %s", detail)
				require.Contains(t, res.String(), cleanZero)
				require.NotContains(t, res.String(), "[WARN] Skipped unreadable")
			})

			t.Run("multi_path_missing_reports_failed_when_zero_hits", func(t *testing.T) {
				root := t.TempDir()
				nomatchDir := filepath.Join(root, "nomatch")
				require.NoError(t, os.MkdirAll(nomatchDir, 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(nomatchDir, "plain.txt"), []byte("nothing to see\n"), 0o644))
				missing := filepath.Join(root, "missing_path")

				res := invoke(t, aitool.InvokeParams{
					"path":        nomatchDir + "," + missing,
					"pattern":     "MULTI_TOKEN_ALPHA",
					"output-mode": mode,
				})
				status, detail := res.GetExecutionStatus()
				require.Equal(t, aitool.ToolExecutionStatusFailed, status, "detail=%s", detail)
				require.Contains(t, detail, "could not be read")
				require.Contains(t, res.String(), "missing_path")
				requireNoMisleadingZero(t, res.String())
			})

			t.Run("multi_path_missing_preserves_hits_with_warn", func(t *testing.T) {
				root := t.TempDir()
				hitsDir := filepath.Join(root, "hits")
				require.NoError(t, os.MkdirAll(hitsDir, 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(hitsDir, "match.txt"), []byte("MULTI_TOKEN_ALPHA\n"), 0o644))
				missing := filepath.Join(root, "missing_path")

				res := invoke(t, aitool.InvokeParams{
					"path":        hitsDir + "," + missing,
					"pattern":     "MULTI_TOKEN_ALPHA",
					"output-mode": mode,
				})
				status, detail := res.GetExecutionStatus()
				require.NotEqual(t, aitool.ToolExecutionStatusFailed, status, "detail=%s", detail)
				timeline := res.String()
				require.Contains(t, timeline, "match.txt")
				require.Contains(t, timeline, "[WARN] Skipped unreadable path(s):")
			})

			t.Run("readable_clean_scan_reports_verified_zero", func(t *testing.T) {
				dir := t.TempDir()
				require.NoError(t, os.WriteFile(filepath.Join(dir, "clean.txt"), []byte("clean content\n"), 0o644))

				res := invoke(t, aitool.InvokeParams{
					"path":        dir,
					"pattern":     "NONEXISTENT_TOKEN_ALPHA",
					"output-mode": mode,
				})
				status, detail := res.GetExecutionStatus()
				require.Equal(t, aitool.ToolExecutionStatusUnknown, status, "detail=%s", detail)
				timeline := res.String()
				require.Contains(t, timeline, cleanZero)
				require.NotContains(t, timeline, "[WARN] Skipped unreadable")
			})
		})
	}
}

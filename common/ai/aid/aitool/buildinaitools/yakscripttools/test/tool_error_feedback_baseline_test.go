package test

import (
	"context"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools/ssatools"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools/yakscripttools"
	"github.com/yaklang/yaklang/common/schema"
	_ "github.com/yaklang/yaklang/common/yak"
)

var (
	bareDeferRecoverRe         = regexp.MustCompile(`defer\s+(?:recover\s*\(\s*\)|func\s*(?:\(\s*\))?\s*\{\s*recover\s*\(\s*\)\s*;?\s*\})`)
	silentAutoFallbackRe       = regexp.MustCompile(`\[auto-fallback\]|isAutoFallbackRegexp`)
	dynamicMatchAllOfRegexpRe  = regexp.MustCompile(`Match(?:All|Any)OfRegexp\s*\([^,]+,\s*([^"'` + "`" + `\s)][^)]*)\)`)
	infoFailureReturnLineRe    = regexp.MustCompile(`(?i)yakit\.(?:Info|Warn)\s*\(.*(failed to |failed[,:]|cannot |invalid |does not exist|not existed)`)
	returnKeywordRe            = regexp.MustCompile(`\breturn\b`)
)

// TestBuiltinYakTools_ErrorFeedbackStaticBaseline enforces permanent anti-silent-failure
// guardrails across EVERY embedded builtin Yak AI tool. Any new or edited tool that
// silently swallows panics, falls back on invalid regex, or logs failure only via
// yakit.Info before returning will fail CI here.
func TestBuiltinYakTools_ErrorFeedbackStaticBaseline(t *testing.T) {
	embedded := yakscripttools.GetEmbedFS()
	checked := 0
	err := fs.WalkDir(embedded, "yakscriptforai", func(filename string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || path.Ext(filename) != ".yak" {
			return nil
		}
		checked++
		rel := strings.TrimPrefix(filename, "yakscriptforai/")
		t.Run(rel, func(t *testing.T) {
			raw, err := embedded.ReadFile(filename)
			require.NoError(t, err)
			content := string(raw)
			lines := strings.Split(content, "\n")

			for i, line := range lines {
				lineNo := i + 1
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "//") {
					continue
				}

				// Rule 1: No silent regex auto-fallback.
				if silentAutoFallbackRe.MatchString(line) {
					t.Errorf("%s:%d: forbidden silent regex auto-fallback (%s); fail loudly with die(...) instead", rel, lineNo, trimmed)
				}

				// Rule 2: No bare defer recover() that swallows panics silently.
				if bareDeferRecoverRe.MatchString(line) {
					t.Errorf("%s:%d: forbidden bare defer recover() (%s); capture recovered value and report via yakit.Error/yakit.Warn or handle error explicitly", rel, lineNo, trimmed)
				}

				// Rule 3: No unvalidated dynamic regexp passed to MatchAllOfRegexp/MatchAnyOfRegexp.
				if dynamicMatchAllOfRegexpRe.MatchString(line) {
					t.Errorf("%s:%d: dynamic pattern passed to MatchAllOfRegexp/MatchAnyOfRegexp (%s); pre-compile with re.Compile and die(...) on error to avoid silent false negatives", rel, lineNo, trimmed)
				}

				// Rule 4: No yakit.Info-only failure followed immediately by return.
				if infoFailureReturnLineRe.MatchString(line) {
					end := i + 3
					if end > len(lines) {
						end = len(lines)
					}
					window := strings.Join(lines[i:end], "\n")
					if returnKeywordRe.MatchString(window) && !strings.Contains(window, "yakit.Error") && !strings.Contains(window, "die(") {
						t.Errorf("%s:%d: error-like yakit.Info followed by return without yakit.Error/die (%s); use yakit.Error or die so the AI framework receives execution_status=failed", rel, lineNo, trimmed)
					}
				}
			}
		})
		return nil
	})
	require.NoError(t, err)
	require.Greater(t, checked, 50, "expected to scan all embedded builtin .yak tools")
}

// TestToolErrorFeedback_YakitErrorBridgedToExecutionFailed verifies the runtime contract:
// 1. A Yak tool emitting yakit.Error and returning without RESULT surfaces ToolExecutionStatusFailed.
// 2. A Yak tool using yakit.AIOutput (onlyAIOutput mode) still delivers yakit.Error to AI stdout and surfaces ToolExecutionStatusFailed.
func TestToolErrorFeedback_YakitErrorBridgedToExecutionFailed(t *testing.T) {
	t.Run("plain_yakit_error_without_result", func(t *testing.T) {
		script := `
__DESC__ = "test tool"
yakit.AutoInitYakit()
cli.check()
yakit.Error("simulated failure: invalid target")
return
`
		meta := yakscripttools.LoadYakScriptToAiTools("test_yakit_err", script)
		require.NotNil(t, meta)
		tool := yakscripttools.ConvertTools([]*schema.AIYakTool{meta})[0]

		res, err := tool.InvokeWithParams(aitool.InvokeParams{})
		require.NoError(t, err)
		require.NotNil(t, res)
		status, detail := res.GetExecutionStatus()
		require.Equal(t, aitool.ToolExecutionStatusFailed, status)
		require.Contains(t, detail, "simulated failure: invalid target")
		timeline := res.String()
		require.Contains(t, timeline, "execution_status: failed")
		require.Contains(t, timeline, "simulated failure: invalid target")
	})

	t.Run("aioutput_tool_preserves_yakit_error", func(t *testing.T) {
		script := `
__DESC__ = "test aioutput tool"
yakit.AutoInitYakit()
cli.check()
yakit.AIOutput("starting search")
yakit.Error("upstream search backend failed")
return
`
		meta := yakscripttools.LoadYakScriptToAiTools("test_aioutput_err", script)
		require.NotNil(t, meta)
		require.Equal(t, 2, meta.EnableAIOutputLog, "script calling yakit.AIOutput should use EnableAIOutputLog=2")
		tool := yakscripttools.ConvertTools([]*schema.AIYakTool{meta})[0]

		res, err := tool.InvokeWithParams(aitool.InvokeParams{})
		require.NoError(t, err)
		require.NotNil(t, res)
		status, detail := res.GetExecutionStatus()
		require.Equal(t, aitool.ToolExecutionStatusFailed, status)
		require.Contains(t, detail, "upstream search backend failed")
		timeline := res.String()
		require.Contains(t, timeline, "[error] upstream search backend failed")
		require.Contains(t, timeline, "execution_status: failed")
	})
}

// TestToolErrorFeedback_BuiltinFSToolsReportFailureStatus verifies key filesystem tools
// surface explicit failure semantics rather than silent success / unknown status.
func TestToolErrorFeedback_BuiltinFSToolsReportFailureStatus(t *testing.T) {
	t.Run("write_file_refusal_reports_failed", func(t *testing.T) {
		tool := getWriteFileTool(t)
		existing := filepath.Join(t.TempDir(), "exists.txt")
		require.NoError(t, os.WriteFile(existing, []byte("old"), 0o644))

		res, err := tool.InvokeWithParams(aitool.InvokeParams{
			"file":    existing,
			"content": "new",
			"force":   false,
		})
		require.NoError(t, err)
		status, detail := res.GetExecutionStatus()
		require.Equal(t, aitool.ToolExecutionStatusFailed, status)
		require.Contains(t, detail, "force=false")
	})

	t.Run("find_file_missing_dir_reports_failed", func(t *testing.T) {
		tool := getFindFileTool(t)
		res, err := tool.InvokeWithParams(aitool.InvokeParams{
			"dir":     filepath.Join(t.TempDir(), "does_not_exist"),
			"pattern": "*.go",
		})
		require.NoError(t, err)
		status, detail := res.GetExecutionStatus()
		require.Equal(t, aitool.ToolExecutionStatusFailed, status)
		require.Contains(t, detail, "operation_status=error")
		require.Contains(t, strings.ToLower(res.String()), "does not exist")
	})

	t.Run("read_file_missing_file_reports_failed", func(t *testing.T) {
		raw, err := yakscripttools.GetEmbedFS().ReadFile("yakscriptforai/fs/read_file.yak")
		require.NoError(t, err)
		meta := yakscripttools.LoadYakScriptToAiTools("read_file", string(raw))
		require.NotNil(t, meta)
		tool := yakscripttools.ConvertTools([]*schema.AIYakTool{meta})[0]

		res, err := tool.InvokeWithParams(aitool.InvokeParams{
			"file": filepath.Join(t.TempDir(), "missing.txt"),
		})
		require.NoError(t, err)
		status, detail := res.GetExecutionStatus()
		require.Equal(t, aitool.ToolExecutionStatusFailed, status)
		require.Contains(t, detail, "operation_status=error")
		require.Contains(t, strings.ToLower(res.String()), "not existed")
	})

	t.Run("modify_file_missing_file_reports_failed", func(t *testing.T) {
		raw, err := yakscripttools.GetEmbedFS().ReadFile("yakscriptforai/fs/modify_file.yak")
		require.NoError(t, err)
		meta := yakscripttools.LoadYakScriptToAiTools("modify_file", string(raw))
		require.NotNil(t, meta)
		tool := yakscripttools.ConvertTools([]*schema.AIYakTool{meta})[0]

		res, err := tool.InvokeWithParams(aitool.InvokeParams{
			"file":        filepath.Join(t.TempDir(), "missing.txt"),
			"line-number": 1,
			"mode":        "replace",
			"content":     "abc",
		})
		require.NoError(t, err)
		status, detail := res.GetExecutionStatus()
		require.Equal(t, aitool.ToolExecutionStatusFailed, status)
		require.Contains(t, detail, "operation_status=error")
		require.Contains(t, strings.ToLower(res.String()), "does not exist")
	})
}

// TestToolErrorFeedback_AllSearchToolsRejectUnsupportedRegex ensures every search tool
// (grep, find_file, ssa_grep) rejects unsupported PCRE lookahead and unknown pattern modes
// instead of silently returning 0 matches.
func TestToolErrorFeedback_AllSearchToolsRejectUnsupportedRegex(t *testing.T) {
	dir := t.TempDir()
	sample := filepath.Join(dir, "sample.txt")
	require.NoError(t, os.WriteFile(sample, []byte("Req(legacy)\nRsp(legacy)\n"), 0o644))

	t.Run("grep_rejects_lookahead", func(t *testing.T) {
		tool := getGrepToolFromEmbed(t)
		res, err := tool.InvokeWithParams(aitool.InvokeParams{
			"path":         sample,
			"pattern":      `Req(?!：)|Rsp(?!：)`,
			"pattern-mode": "regexp",
		})
		failed := err != nil || (res != nil && (!res.Success || res.Error != ""))
		if !failed && res != nil {
			status, _ := res.GetExecutionStatus()
			failed = status == aitool.ToolExecutionStatusFailed
		}
		require.True(t, failed, "grep must fail explicitly on unsupported PCRE lookahead")
	})

	t.Run("find_file_rejects_lookahead", func(t *testing.T) {
		tool := getFindFileTool(t)
		res, err := tool.InvokeWithParams(aitool.InvokeParams{
			"dir":          dir,
			"pattern":      `sample(?!\.md)`,
			"pattern-type": "regexp",
		})
		failed := err != nil || (res != nil && (!res.Success || res.Error != ""))
		if !failed && res != nil {
			status, _ := res.GetExecutionStatus()
			failed = status == aitool.ToolExecutionStatusFailed
		}
		require.True(t, failed, "find_file must fail explicitly on unsupported PCRE lookahead")
	})

	t.Run("ssa_grep_rejects_lookahead_and_unknown_mode", func(t *testing.T) {
		tools, err := ssatools.CreateSSATools()
		require.NoError(t, err)
		var ssaGrep *aitool.Tool
		for _, item := range tools {
			if item.GetName() == "ssa-grep" {
				ssaGrep = item
				break
			}
		}
		require.NotNil(t, ssaGrep, "ssa-grep tool must be registered")

		// Invalid regex / unknown pattern_mode are invocation failures (protocol_error / err != nil),
		// consistent with grep and find_file.
		res, err := ssaGrep.InvokeWithParams(aitool.InvokeParams{
			"program_name": "nonexistent_program",
			"pattern":      `Req(?!：)`,
			"pattern_mode": "regexp",
		}, aitool.WithContext(context.Background()))
		failedInvocation := err != nil || (res != nil && (!res.Success || res.Error != ""))
		require.True(t, failedInvocation, "ssa-grep must report invocation failure for unsupported PCRE lookahead")
		if res != nil && res.Error != "" {
			require.Contains(t, res.Error, "RE2")
		} else if err != nil {
			require.Contains(t, err.Error(), "RE2")
		}

		for _, tc := range []struct {
			name    string
			pattern string
			mode    string
			wantErr string
		}{
			{name: "lookahead_re_alias", pattern: `Req(?!：)`, mode: "re", wantErr: "RE2"},
			{name: "unknown_mode", pattern: `Req`, mode: "pcre", wantErr: "pattern_mode"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, cbErr := ssaGrep.Callback(context.Background(), aitool.InvokeParams{
					"program_name": "nonexistent_program",
					"pattern":      tc.pattern,
					"pattern_mode": tc.mode,
				}, nil, &strings.Builder{}, &strings.Builder{})
				require.Error(t, cbErr, "ssa-grep must report invocation error for %s", tc.name)
				require.Contains(t, cbErr.Error(), tc.wantErr)
			})
		}

		// Valid params against a missing program is an execution failure (protocol completed + execution_status=failed).
		resMissing, missingErr := ssaGrep.InvokeWithParams(aitool.InvokeParams{
			"program_name": "definitely_missing_ssa_program_xyz",
			"pattern":      `Req`,
			"pattern_mode": "substr",
		}, aitool.WithContext(context.Background()))
		require.NoError(t, missingErr)
		require.NotNil(t, resMissing)
		require.True(t, resMissing.Success)
		status, detail := resMissing.GetExecutionStatus()
		require.Equal(t, aitool.ToolExecutionStatusFailed, status)
		require.NotEmpty(t, detail)
	})
}

package test

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools/ssatools"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools/yakscripttools"
	"github.com/yaklang/yaklang/common/schema"
	_ "github.com/yaklang/yaklang/common/yak"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/static_analyzer"
)

// checkYakToolErrorFeedbackSSA runs deterministic SSA IR baseline checks on a
// Yak tool script. Using Yaklang's own ssaapi IR avoids fragile line-based
// source regexes and works regardless of formatting, comments, or newlines:
//
//  1. No bare recover(): any call to recover() whose return value is never
//     consumed (e.g. `defer recover()` or multiline `defer func { recover() }`)
//     silently swallows panics and can fall through to a false "0 matches".
//  2. No unvalidated dynamic regex passed to str.MatchAllOfRegexp /
//     str.MatchAnyOfRegexp: those helpers swallow compile errors and return
//     false. Only valid compile-time constant patterns are allowed; dynamic
//     patterns must use re.Compile and handle the error explicitly.
//  3. No ignored error from re.Compile: callers must handle the error (either
//     via Yak's `~` error handler or by binding and using the error value).
func checkYakToolErrorFeedbackSSA(rel, code string) ([]string, error) {
	prog, err := static_analyzer.SSAParse(code, "yak")
	if err != nil {
		return nil, fmt.Errorf("ssa parse %s: %w", rel, err)
	}

	var violations []string

	// Rule 1: No bare recover() whose result is completely unused.
	// Yak lowers recover() directly to SSAOpcodeRecover (not a symbol ref).
	for _, inst := range ssa.MatchInstructionByOpcodesWithFileFilter(context.Background(), prog.Program, nil, nil, ssa.SSAOpcodeRecover) {
		v, valErr := prog.NewValue(inst)
		if valErr != nil || v.IsNil() || v.IsReachable() == -1 {
			continue
		}
		if len(v.GetUsers()) == 0 {
			violations = append(violations, fmt.Sprintf(
				"%s: bare recover() swallows panic silently (%s); capture recovered value and report via yakit.Error/yakit.Warn",
				rel, strings.TrimSpace(v.StringWithRange()),
			))
		}
	}

	// Rule 2: No dynamic or invalid regex passed to str.MatchAllOfRegexp / str.MatchAnyOfRegexp.
	for _, fn := range []string{"str.MatchAllOfRegexp", "str.MatchAnyOfRegexp"} {
		prog.Ref(fn).GetUsers().Filter(func(v *ssaapi.Value) bool {
			return v.IsCall() && v.IsReachable() != -1
		}).ForEach(func(v *ssaapi.Value) {
			ops := v.GetOperands()
			// ops[0] = callee, ops[1] = target string, ops[2..] = regex pattern(s)
			for i := 2; i < len(ops); i++ {
				pat := ops[i]
				if !pat.IsConstInst() {
					violations = append(violations, fmt.Sprintf(
						"%s: dynamic pattern passed to %s (%s); pre-compile with re.Compile and fail explicitly on error",
						rel, fn, strings.TrimSpace(v.StringWithRange()),
					))
					continue
				}
				raw := strings.TrimSpace(pat.String())
				if unquoted, unqErr := strconv.Unquote(raw); unqErr == nil {
					if _, compileErr := regexp.Compile(unquoted); compileErr != nil {
						violations = append(violations, fmt.Sprintf(
							"%s: invalid constant regex %q passed to %s (%v)",
							rel, unquoted, fn, compileErr,
						))
					}
				}
			}
		})
	}

	// Rule 3: re.Compile error return must not be ignored.
	prog.Ref("re.Compile").GetUsers().Filter(func(v *ssaapi.Value) bool {
		return v.IsCall() && v.IsReachable() != -1
	}).ForEach(func(v *ssaapi.Value) {
		errHandled := false
		// Case A: Yak `~` error handler or direct error check on the call result.
		v.GetUsers().ForEach(func(u *ssaapi.Value) {
			if u.IsErrorHandler() {
				errHandled = true
			}
		})
		// Case B: Multi-return destructuring `r, err = re.Compile(...)` binds tuple
		// member key "1" (the error); verify that member actually has users.
		if !errHandled {
			for _, pair := range v.GetMembers() {
				if len(pair) < 2 || pair[0].IsNil() || pair[1].IsNil() {
					continue
				}
				key := strings.TrimSpace(pair[0].String())
				if key == "1" && len(pair[1].GetUsers()) > 0 {
					errHandled = true
					break
				}
			}
		}
		if !errHandled {
			violations = append(violations, fmt.Sprintf(
				"%s: re.Compile error return is ignored (%s); check err and die(...) or handle explicitly",
				rel, strings.TrimSpace(v.StringWithRange()),
			))
		}
	})

	return violations, nil
}

// TestBuiltinYakTools_SSAErrorFeedbackRules_SelfTest verifies that each SSA IR
// baseline rule accurately flags real violations and allows valid patterns.
func TestBuiltinYakTools_SSAErrorFeedbackRules_SelfTest(t *testing.T) {
	t.Run("catches_single_and_multiline_bare_recover", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			code string
		}{
			{name: "single_line_defer_recover", code: "defer recover()\nprintln(1)\n"},
			{name: "multiline_defer_func_recover", code: "defer func {\n    recover()\n}\nprintln(1)\n"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				v, err := checkYakToolErrorFeedbackSSA(tc.name+".yak", tc.code)
				require.NoError(t, err)
				require.NotEmpty(t, v, "expected bare recover violation for %s", tc.name)
			})
		}
	})

	t.Run("allows_handled_recover", func(t *testing.T) {
		code := `
defer func {
    if r := recover(); r != nil {
        yakit.Warn("recovered: %v", r)
    }
}
println(1)
`
		v, err := checkYakToolErrorFeedbackSSA("ok_recover.yak", code)
		require.NoError(t, err)
		require.Empty(t, v)
	})

	t.Run("catches_dynamic_and_invalid_const_MatchAllOfRegexp", func(t *testing.T) {
		vDyn, err := checkYakToolErrorFeedbackSSA("dyn.yak", "p = cli.String(\"p\")\n_ = str.MatchAllOfRegexp(\"abc\", p)\n")
		require.NoError(t, err)
		require.NotEmpty(t, vDyn)

		vBadConst, err := checkYakToolErrorFeedbackSSA("badconst.yak", "_ = str.MatchAllOfRegexp(\"abc\", \"foo(\")\n")
		require.NoError(t, err)
		require.NotEmpty(t, vBadConst)

		vGoodConst, err := checkYakToolErrorFeedbackSSA("goodconst.yak", "_ = str.MatchAllOfRegexp(\"abc\", \"^a.*c$\")\n")
		require.NoError(t, err)
		require.Empty(t, vGoodConst)
	})

	t.Run("catches_ignored_re_Compile_error_and_allows_checked", func(t *testing.T) {
		vIgnored, err := checkYakToolErrorFeedbackSSA("ignored_re.yak", "r, _ = re.Compile(\"abc\")\nprintln(r)\n")
		require.NoError(t, err)
		require.NotEmpty(t, vIgnored)

		vSingle, err := checkYakToolErrorFeedbackSSA("single_re.yak", "r = re.Compile(\"abc\")\nprintln(r)\n")
		require.NoError(t, err)
		require.NotEmpty(t, vSingle)

		vChecked, err := checkYakToolErrorFeedbackSSA("checked_re.yak", "r, err = re.Compile(\"abc\")\nif err != nil { die(err) }\nprintln(r)\n")
		require.NoError(t, err)
		require.Empty(t, vChecked)

		// Yak's `~` operator drops the trailing error return (IsDropError), so it must also be rejected.
		vTilde, err := checkYakToolErrorFeedbackSSA("tilde_re.yak", "r = re.Compile(\"abc\")~\nprintln(r)\n")
		require.NoError(t, err)
		require.NotEmpty(t, vTilde)
	})
}

// TestBuiltinYakTools_ErrorFeedbackStaticBaseline enforces SSA IR anti-silent-failure
// guardrails across EVERY embedded builtin Yak AI tool.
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
			raw, readErr := embedded.ReadFile(filename)
			require.NoError(t, readErr)
			violations, checkErr := checkYakToolErrorFeedbackSSA(rel, string(raw))
			require.NoError(t, checkErr)
			for _, v := range violations {
				t.Error(v)
			}
		})
		return nil
	})
	require.NoError(t, err)
	require.Greater(t, checked, 50, "expected to scan all embedded builtin .yak tools")
}

// TestToolErrorFeedback_ErrorLogAndExplicitResultFreeze verifies the runtime contract:
// 1. A Yak tool using yakit.AIOutput (onlyAIOutput mode) still delivers [error] logs to AI stdout.
// 2. A Yak tool returning explicit RESULT={"operation_status":"error",...} surfaces
//    ToolExecutionStatusFailed and keeps that verdict across FreezeExecutionStatus + canonical packaging.
func TestToolErrorFeedback_ErrorLogAndExplicitResultFreeze(t *testing.T) {
	t.Run("aioutput_tool_preserves_error_log", func(t *testing.T) {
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
		require.Contains(t, res.String(), "[error] upstream search backend failed")
	})

	t.Run("explicit_error_result_survives_freeze", func(t *testing.T) {
		script := `
__DESC__ = "test explicit result tool"
yakit.AutoInitYakit()
cli.check()
RESULT = {"operation_status": "error", "error": "simulated failure: invalid target"}
yakit.Error("simulated failure: invalid target")
return
`
		meta := yakscripttools.LoadYakScriptToAiTools("test_explicit_err", script)
		require.NotNil(t, meta)
		tool := yakscripttools.ConvertTools([]*schema.AIYakTool{meta})[0]

		res, err := tool.InvokeWithParams(aitool.InvokeParams{})
		require.NoError(t, err)
		require.NotNil(t, res)
		res.FreezeExecutionStatus()
		res.Data = "OBSERVATIONS:\n(truncated preview)"
		status, detail := res.GetExecutionStatus()
		require.Equal(t, aitool.ToolExecutionStatusFailed, status)
		require.Contains(t, detail, "simulated failure: invalid target")
		require.Contains(t, res.String(), "execution_status: failed")
	})
}

// TestToolErrorFeedback_NoFalseCleanOnFailures verifies the black-box bottom line:
// invalid input or unreadable/missing targets must fail explicitly and never
// masquerade as "No matches found" or silent success.
func TestToolErrorFeedback_NoFalseCleanOnFailures(t *testing.T) {
	dir := t.TempDir()
	sample := filepath.Join(dir, "sample.txt")
	require.NoError(t, os.WriteFile(sample, []byte("Req(legacy)\nRsp(legacy)\n"), 0o644))

	t.Run("search_tools_reject_unsupported_regex", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			invoke func() (*aitool.ToolResult, error)
		}{
			{
				name: "grep_lookahead",
				invoke: func() (*aitool.ToolResult, error) {
					return getGrepToolFromEmbed(t).InvokeWithParams(aitool.InvokeParams{
						"path":         sample,
						"pattern":      `Req(?!：)|Rsp(?!：)`,
						"pattern-mode": "regexp",
					})
				},
			},
			{
				name: "find_file_lookahead",
				invoke: func() (*aitool.ToolResult, error) {
					return getFindFileTool(t).InvokeWithParams(aitool.InvokeParams{
						"dir":          dir,
						"pattern":      `sample(?!\.md)`,
						"pattern-type": "regexp",
					})
				},
			},
			{
				name: "ssa_grep_lookahead",
				invoke: func() (*aitool.ToolResult, error) {
					tools, err := ssatools.CreateSSATools()
					require.NoError(t, err)
					for _, item := range tools {
						if item.GetName() == "ssa-grep" {
							return item.InvokeWithParams(aitool.InvokeParams{
								"program_name": "nonexistent_program",
								"pattern":      `Req(?!：)`,
								"pattern_mode": "regexp",
							}, aitool.WithContext(context.Background()))
						}
					}
					t.Fatal("ssa-grep not registered")
					return nil, nil
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				res, err := tc.invoke()
				failedInvocation := err != nil || (res != nil && (!res.Success || res.Error != ""))
				require.True(t, failedInvocation, "%s must fail explicitly on unsupported regex", tc.name)
				if res != nil {
					require.NotContains(t, res.String(), "No matches found")
					require.NotContains(t, res.String(), "No files matched")
				}
			})
		}
	})

	t.Run("grep_unreadable_target_zero_hits_reports_failed", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("broken symlink unreadable paths are not portable to Windows")
		}
		brokenDir := t.TempDir()
		require.NoError(t, os.Symlink(filepath.Join(brokenDir, "missing-target"), filepath.Join(brokenDir, "broken.txt")))

		res, err := getGrepToolFromEmbed(t).InvokeWithParams(aitool.InvokeParams{
			"path":    brokenDir,
			"pattern": "CONTRACT_TOKEN_ALPHA",
		})
		require.NoError(t, err)
		require.NotNil(t, res)
		status, detail := res.GetExecutionStatus()
		require.Equal(t, aitool.ToolExecutionStatusFailed, status, "detail=%s", detail)
		require.NotContains(t, res.String(), "No matches found")
	})

	t.Run("core_fs_tools_report_execution_failed", func(t *testing.T) {
		loadEmbedTool := func(rel, name string) *aitool.Tool {
			raw, err := yakscripttools.GetEmbedFS().ReadFile(rel)
			require.NoError(t, err)
			meta := yakscripttools.LoadYakScriptToAiTools(name, string(raw))
			require.NotNil(t, meta)
			return yakscripttools.ConvertTools([]*schema.AIYakTool{meta})[0]
		}

		existing := filepath.Join(t.TempDir(), "exists.txt")
		require.NoError(t, os.WriteFile(existing, []byte("old"), 0o644))
		missing := filepath.Join(t.TempDir(), "does_not_exist.txt")

		for _, tc := range []struct {
			name   string
			tool   *aitool.Tool
			params aitool.InvokeParams
		}{
			{
				name:   "write_file_force_false",
				tool:   getWriteFileTool(t),
				params: aitool.InvokeParams{"file": existing, "content": "new", "force": false},
			},
			{
				name:   "find_file_missing_dir",
				tool:   getFindFileTool(t),
				params: aitool.InvokeParams{"dir": missing, "pattern": "*.go"},
			},
			{
				name:   "modify_file_missing_file",
				tool:   loadEmbedTool("yakscriptforai/fs/modify_file.yak", "modify_file"),
				params: aitool.InvokeParams{"file": missing, "line-number": 1, "mode": "replace", "content": "abc"},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				res, err := tc.tool.InvokeWithParams(tc.params)
				require.NoError(t, err)
				status, detail := res.GetExecutionStatus()
				require.Equal(t, aitool.ToolExecutionStatusFailed, status, "%s detail=%s", tc.name, detail)
			})
		}

		t.Run("read_file_missing_file_emits_error_log", func(t *testing.T) {
			readTool := loadEmbedTool("yakscriptforai/fs/read_file.yak", "read_file")
			res, err := readTool.InvokeWithParams(aitool.InvokeParams{"file": missing})
			require.NoError(t, err)
			require.NotNil(t, res)
			out := res.String()
			require.Contains(t, out, "[error]")
			require.Contains(t, strings.ToLower(out), "not existed")
		})
	})
}

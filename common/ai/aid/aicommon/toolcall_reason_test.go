package aicommon

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
)

func TestBuildToolCallReasonPrompt_ContainsContext(t *testing.T) {
	tool := aitool.NewWithoutCallback(
		"port_scan",
		aitool.WithDescription("Scan a target for open ports."),
		aitool.WithStringParam("target"),
	)

	task := NewStatefulTaskBase("task-1", "scan 10.0.0.1 for open ports", context.Background(), nil, true)
	task.name = "recon"

	prompt := buildToolCallReasonPrompt(tool, aitool.InvokeParams{"target": "10.0.0.1"}, task, "", "")

	require.Contains(t, prompt, "Tool: port_scan")
	require.Contains(t, prompt, "Tool description: Scan a target for open ports.")
	require.Contains(t, prompt, "User input: scan 10.0.0.1 for open ports")
	require.Contains(t, prompt, "Params:")
	require.Contains(t, prompt, "target")
	require.Contains(t, prompt, "Output only the reason in the `reason` field.")
	require.Contains(t, prompt, "Match the language of the user input")
	require.Contains(t, prompt, "at most 30 characters, including spaces")
	require.Contains(t, prompt, "WHAT this tool call does right now")
	require.Contains(t, prompt, "not on prior steps")
}

func TestBuildToolCallReasonPrompt_NilTaskAndEmptyParams(t *testing.T) {
	tool := aitool.NewWithoutCallback("noop_tool")

	prompt := buildToolCallReasonPrompt(tool, nil, nil, "", "")

	require.Contains(t, prompt, "Tool: noop_tool")
	require.NotContains(t, prompt, "User input:")
	require.NotContains(t, prompt, "Params:")
	require.NotContains(t, prompt, "Recent steps")
}

func TestBuildToolCallReasonPrompt_DistinguishesBatchCallIntents(t *testing.T) {
	tool := aitool.NewWithoutCallback("do_http_request")
	register := buildToolCallReasonPrompt(tool, nil, nil, "guest_register", "")
	health := buildToolCallReasonPrompt(tool, nil, nil, "portal_health", "")

	require.Contains(t, register, "This call's intent identifier: guest_register")
	require.NotContains(t, register, "portal_health")
	require.Contains(t, health, "This call's intent identifier: portal_health")
	require.NotContains(t, health, "guest_register")
	require.Contains(t, register, "express it naturally rather than copying snake_case")
}

func TestToolCallReasonFallbackWhenAuxiliaryIsSkipped(t *testing.T) {
	config := NewTestConfig(context.Background(), WithSingleAIModelMode(true))
	tool := aitool.NewWithoutCallback("do_http_request")
	tc, err := NewToolCaller(context.Background(),
		WithToolCaller_AICallerConfig(config),

		WithToolCaller_DestinationIdentifier("portal_health"),
	)
	require.NoError(t, err)
	require.False(t, config.ResolveAuxiliaryTask(CallerLabelToolCallReason).ShouldRun())
	tc.generateReasonIfNeeded(tool, nil)
	require.Equal(t, "portal health", tc.reason)

}

func TestBuildToolCallReasonPrompt_IncludesRecentSteps(t *testing.T) {
	tool := aitool.NewWithoutCallback(
		"do_http_request",
		aitool.WithDescription("Send an HTTP request."),
	)

	task := NewStatefulTaskBase("task-1", "test SQLi on login page", context.Background(), nil, true)
	task.name = "pentest"

	task.PushToolCallResult(&aitool.ToolResult{ID: 1, Name: "bash", Success: true})
	task.PushToolCallResult(&aitool.ToolResult{ID: 2, Name: "do_http_request", Success: true})
	task.PushToolCallResult(&aitool.ToolResult{ID: 3, Name: "grep", Success: false, Error: "no matches found"})

	prompt := buildToolCallReasonPrompt(tool, nil, task, "", "")

	require.Contains(t, prompt, "Recent steps")
	require.Contains(t, prompt, "- bash: completed")
	require.Contains(t, prompt, "- do_http_request: completed")
	require.Contains(t, prompt, "- grep: protocol-error (no matches found)")
}

func TestBuildRecentToolCallSummary_MaxItems(t *testing.T) {
	task := NewStatefulTaskBase("task-1", "test", context.Background(), nil, true)
	for i := 0; i < 8; i++ {
		task.PushToolCallResult(&aitool.ToolResult{ID: int64(i + 1), Name: "tool_" + string(rune('a'+i)), Success: true})
	}

	summary := buildRecentToolCallSummary(task, 3)
	require.NotContains(t, summary, "tool_a")
	require.NotContains(t, summary, "tool_e")
	require.Contains(t, summary, "tool_f")
	require.Contains(t, summary, "tool_g")
	require.Contains(t, summary, "tool_h")
}

func TestBuildRecentToolCallSummary_NilTask(t *testing.T) {
	require.Empty(t, buildRecentToolCallSummary(nil, 5))
}

func TestBuildRecentToolCallSummary_NoResults(t *testing.T) {
	task := NewStatefulTaskBase("task-1", "test", context.Background(), nil, true)
	require.Empty(t, buildRecentToolCallSummary(task, 5))
}

func TestBuildRecentToolCallSummary_TruncatesLongError(t *testing.T) {
	task := NewStatefulTaskBase("task-1", "test", context.Background(), nil, true)
	longErr := ""
	for i := 0; i < 100; i++ {
		longErr += "error_text"
	}
	task.PushToolCallResult(&aitool.ToolResult{ID: 1, Name: "fail_tool", Success: false, Error: longErr})

	summary := buildRecentToolCallSummary(task, 5)
	require.Contains(t, summary, "fail_tool: protocol-error")
	require.Contains(t, summary, "...")
	require.Less(t, len(summary), 200)
}

func TestWithToolCaller_InvokeRuntime_SetsRuntime(t *testing.T) {
	rt := &reasonTestRuntime{}
	tc := newToolCallerWithReasonRuntime(t, rt)
	require.NotNil(t, tc.invokeRuntime)
	require.Same(t, rt, tc.invokeRuntime)
}

func newToolCallerWithReasonRuntime(t *testing.T, rt AIInvokeRuntime) *ToolCaller {
	t.Helper()
	task := NewStatefulTaskBase("task-1", "user input here", context.Background(), nil, true)
	task.name = "test-task"
	tc, err := NewToolCaller(
		context.Background(),
		WithToolCaller_AICallerConfig(NewTestConfig(context.Background())),
		WithToolCaller_Task(task),
		WithToolCaller_InvokeRuntime(rt),
	)
	require.NoError(t, err)
	return tc
}

type captureToolReasonConfig struct {
	*Config
	prompt string
}

func (c *captureToolReasonConfig) ResolveAuxiliaryTask(string) AuxiliaryTaskDecision {
	return AuxiliaryTaskDecision{Action: SingleModelRun}
}

func (c *captureToolReasonConfig) ScheduleAuxiliaryTask(_ context.Context, name string, builder func() string, _ func(*Action), _ ...AuxiliaryTaskOption) {
	if name == CallerLabelToolCallReason {
		c.prompt = builder()
	}
}

func TestReviewToolCallReasonUsesIdentifierAndRealParams(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg := &captureToolReasonConfig{Config: NewTestConfig(ctx, WithAgreeYOLO())}
	cfg.Language = ""
	caller, err := NewToolCaller(ctx, WithToolCaller_AICallerConfig(cfg),
		WithToolCaller_Task(cfg.DefaultTask), WithToolCaller_Emitter(cfg.Emitter))
	require.NoError(t, err)
	tool := aitool.NewWithoutCallback("store_text", aitool.WithStringParam("path"),
		aitool.WithStringParam("content"), aitool.WithDangerousNoNeedUserReview(true))
	long := strings.Repeat("字", 86)
	review, err := caller.ReviewToolCall(tool, aitool.InvokeParams{
		ReservedKeyIdentifier: "write_summary", "path": "notes.md", "content": long,
	})
	require.NoError(t, err)
	require.Equal(t, "write_summary", review.DestinationIdentifier)
	require.Equal(t, long, review.Params["content"])
	require.NotContains(t, review.Params, ReservedKeyIdentifier)
	require.Contains(t, cfg.prompt, "intent identifier: write_summary")
	require.Contains(t, cfg.prompt, "notes.md")
	require.Contains(t, cfg.prompt, "text omitted, 258 bytes")
	require.NotContains(t, cfg.prompt, long)
	require.Contains(t, cfg.prompt, "Match the language of the user input")

	boundary := strings.Repeat("a", 256)
	prompt := buildToolCallReasonPrompt(tool, aitool.InvokeParams{"content": boundary}, nil, "", "English")
	require.Contains(t, prompt, boundary)
	require.Contains(t, prompt, "Write the reason in English")
}

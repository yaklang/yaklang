package aireact

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	aicommon_testutil "github.com/yaklang/yaklang/common/ai/aid/aicommon/testutil"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/jsonpath"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func mockedDirectlyCallTool(i aicommon.AICallerConfigIf, req *aicommon.AIRequest, toolName string) (*aicommon.AIResponse, error) {
	prompt := req.GetPrompt()

	if isPrimaryDecisionPrompt(prompt) {
		// verification 收缩为纯观测角色后, satisfied=true 不再自动退出. 直接
		// 工具执行后 timeline 会出现该工具的 DIRECT_CALL_PARAMS 参数快照
		// ("ToolName <tool> Parameter:"), 检测到它说明已调过工具, 此时主动
		// finish 收口, 模拟 "AI 判断任务完成后主动调 finish".
		// 注意: 不能匹配 "[DIRECT_CALL_PARAMS]" 字面量, 静态 prompt 散文
		// (high_static_section.txt 的 timeline 条目说明) 已包含该字样.
		if strings.Contains(prompt, "ToolName "+toolName+" Parameter:") {
			rsp := i.NewAIResponse()
			rsp.EmitOutputStream(bytes.NewBufferString(`{"@action": "finish", "human_readable_thought": "mocked: task done after tool call"}`))
			rsp.Close()
			return rsp, nil
		}
		rsp := i.NewAIResponse()
		rsp.EmitOutputStream(bytes.NewBufferString(`
{"@action": "object", "next_action": { "type": "directly_call_tool", "directly_call_tool_name": "` + toolName + `", "directly_call_identifier": "sleep_briefly", "directly_call_expectations": "~0.1s, instant", "directly_call_tool_params": {"seconds": 0.1} },
"human_readable_thought": "directly calling cached tool", "cumulative_summary": "..directly-call-summary.."}
`))
		rsp.Close()
		return rsp, nil
	}

	if isVerifySatisfactionPrompt(prompt) {
		rsp := i.NewAIResponse()
		rsp.EmitOutputStream(bytes.NewBufferString(`{"@action": "verify-satisfaction", "user_satisfied": true, "reasoning": "directly-call-satisfied"}`))
		rsp.Close()
		return rsp, nil
	}

	// verification 收缩为纯观测角色后, satisfied=true 不再自动退出. 工具调用过
	// 一次后主循环再次决策时主动 finish 收口 (模拟 "AI 判断任务完成后主动调
	// finish" 的新正确行为).
	rsp := i.NewAIResponse()
	rsp.EmitOutputStream(bytes.NewBufferString(`{"@action": "finish", "human_readable_thought": "mocked: task done after tool call"}`))
	rsp.Close()
	return rsp, nil
}

func mockedDirectlyCallToolLegacyWrapped(i aicommon.AICallerConfigIf, req *aicommon.AIRequest, toolName string) (*aicommon.AIResponse, error) {
	prompt := req.GetPrompt()

	if isPrimaryDecisionPrompt(prompt) {
		// 同 mockedDirectlyCallTool: 检测到该工具的 DIRECT_CALL_PARAMS 参数
		// 快照 ("ToolName <tool> Parameter:") 说明已调过工具, 主动 finish 收口
		// (verification 不再自动退出). 不能匹配 "[DIRECT_CALL_PARAMS]" 字面量,
		// 静态 prompt 散文已包含该字样.
		if strings.Contains(prompt, "ToolName "+toolName+" Parameter:") {
			rsp := i.NewAIResponse()
			rsp.EmitOutputStream(bytes.NewBufferString(`{"@action": "finish", "human_readable_thought": "mocked: task done after tool call"}`))
			rsp.Close()
			return rsp, nil
		}
		rsp := i.NewAIResponse()
		rsp.EmitOutputStream(bytes.NewBufferString(`
{"@action": "object", "next_action": { "type": "directly_call_tool", "directly_call_tool_name": "` + toolName + `", "directly_call_identifier": "sleep_briefly", "directly_call_expectations": "~0.1s, instant", "directly_call_tool_params": {"@action": "call-tool", "tool": "` + toolName + `", "params": {"seconds": 0.1}} },
"human_readable_thought": "directly calling cached tool with wrapped params", "cumulative_summary": "..directly-call-summary.."}
`))
		rsp.Close()
		return rsp, nil
	}

	if isVerifySatisfactionPrompt(prompt) {
		rsp := i.NewAIResponse()
		rsp.EmitOutputStream(bytes.NewBufferString(`{"@action": "verify-satisfaction", "user_satisfied": true, "reasoning": "directly-call-satisfied"}`))
		rsp.Close()
		return rsp, nil
	}

	// verification 收缩为纯观测角色后, satisfied=true 不再自动退出. 工具调用过
	// 一次后主循环再次决策时主动 finish 收口 (模拟 "AI 判断任务完成后主动调
	// finish" 的新正确行为).
	rsp := i.NewAIResponse()
	rsp.EmitOutputStream(bytes.NewBufferString(`{"@action": "finish", "human_readable_thought": "mocked: task done after tool call"}`))
	rsp.Close()
	return rsp, nil
}

func mockedDirectlyCallToolWithAITag(i aicommon.AICallerConfigIf, req *aicommon.AIRequest, toolName string) (*aicommon.AIResponse, error) {
	prompt := req.GetPrompt()

	if isPrimaryDecisionPrompt(prompt) {
		// 同 mockedDirectlyCallTool: 检测到该工具的 DIRECT_CALL_PARAMS 参数
		// 快照 ("ToolName <tool> Parameter:") 说明已调过工具, 主动 finish 收口
		// (verification 不再自动退出). 不能匹配 "[DIRECT_CALL_PARAMS]" 字面量,
		// 静态 prompt 散文已包含该字样.
		if strings.Contains(prompt, "ToolName "+toolName+" Parameter:") {
			rsp := i.NewAIResponse()
			rsp.EmitOutputStream(bytes.NewBufferString(`{"@action": "finish", "human_readable_thought": "mocked: task done after tool call"}`))
			rsp.Close()
			return rsp, nil
		}
		nonce := aicommon_testutil.ExtractPromptNonce(prompt, "CACHE_TOOL_CALL")
		rsp := i.NewAIResponse()
		rsp.EmitOutputStream(bytes.NewBufferString(`
{"@action": "object", "next_action": { "type": "directly_call_tool", "directly_call_tool_name": "` + toolName + `", "directly_call_identifier": "run_script", "directly_call_expectations": "~0.1s, instant", "directly_call_tool_params": {"timeout": 20} },
"human_readable_thought": "directly calling cached tool with block params", "cumulative_summary": "..directly-call-summary.."}
<|TOOL_PARAM_command_` + nonce + `|>
#!/bin/bash
echo hello direct call
<|TOOL_PARAM_command_END_` + nonce + `|>
`))
		rsp.Close()
		return rsp, nil
	}

	if isVerifySatisfactionPrompt(prompt) {
		rsp := i.NewAIResponse()
		rsp.EmitOutputStream(bytes.NewBufferString(`{"@action": "verify-satisfaction", "user_satisfied": true, "reasoning": "directly-call-satisfied"}`))
		rsp.Close()
		return rsp, nil
	}

	// verification 收缩为纯观测角色后, satisfied=true 不再自动退出. 工具调用过
	// 一次后主循环再次决策时主动 finish 收口 (模拟 "AI 判断任务完成后主动调
	// finish" 的新正确行为).
	rsp := i.NewAIResponse()
	rsp.EmitOutputStream(bytes.NewBufferString(`{"@action": "finish", "human_readable_thought": "mocked: task done after tool call"}`))
	rsp.Close()
	return rsp, nil
}

// TestReAct_DirectlyCallTool_Basic verifies that directly_call_tool
// executes the tool without an extra param-generation AI call.
func TestReAct_DirectlyCallTool_Basic(t *testing.T) {
	in := make(chan *ypb.AIInputEvent, 10)
	out := make(chan *ypb.AIOutputEvent, 200)

	var toolCallCount int32
	sleepTool, err := aitool.New(
		"sleep_test",
		aitool.WithNumberParam("seconds"),
		aitool.WithSimpleCallback(func(params aitool.InvokeParams, stdout io.Writer, stderr io.Writer) (any, error) {
			atomic.AddInt32(&toolCallCount, 1)
			return "done", nil
		}),
	)
	require.NoError(t, err)

	react, err := NewTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			if isPrimaryDecisionPrompt(r.GetPrompt()) {
				require.Contains(t, r.GetPrompt(), "directly_call_tool")
			}
			return mockedDirectlyCallTool(i, r, "sleep_test")
		}),
		aicommon.WithEventInputChan(in),
		aicommon.WithEventHandler(func(e *schema.AiOutputEvent) {
			out <- e.ToGRPC()
		}),
		aicommon.WithTools(sleepTool),
	)
	require.NoError(t, err)

	// pre-populate the cache so directly_call_tool is available
	react.config.RecordRecentlyUsedTool(sleepTool)

	go func() {
		in <- &ypb.AIInputEvent{
			IsFreeInput: true,
			FreeInput:   "test directly call tool",
		}
	}()

	timeout := time.After(10 * time.Second)
	taskCompleted := false

LOOP:
	for {
		select {
		case e := <-out:
			if e.Type == string(schema.EVENT_TYPE_TOOL_USE_REVIEW_REQUIRE) {
				iid := utils.InterfaceToString(jsonpath.FindFirst(string(e.Content), "$.id"))
				in <- &ypb.AIInputEvent{
					IsInteractiveMessage: true,
					InteractiveId:        iid,
					InteractiveJSONInput: `{"suggestion": "continue"}`,
				}
			}
			if e.NodeId == "react_task_status_changed" {
				result := jsonpath.FindFirst(string(e.Content), "$..react_task_now_status")
				if utils.InterfaceToString(result) == "completed" {
					taskCompleted = true
					break LOOP
				}
			}
		case <-timeout:
			break LOOP
		}
	}

	require.True(t, taskCompleted, "task should complete")
	require.Equal(t, int32(1), atomic.LoadInt32(&toolCallCount), "tool should be called exactly once")
	timeline := react.config.Timeline.String()
	require.Contains(t, timeline, "[DIRECT_CALL_PARAMS]")
	require.Contains(t, timeline, "seconds: 0.1")
	require.NotContains(t, timeline, "param:", "direct-call result must not duplicate the params")
	require.NotContains(t, timeline, "[user/review]", "fast no-op continue must not enter the timeline")
}

func TestReAct_DirectlyCallTool_LegacyWrappedParams(t *testing.T) {
	in := make(chan *ypb.AIInputEvent, 10)
	out := make(chan *ypb.AIOutputEvent, 200)

	var toolCallCount int32
	var sawParamProgress bool
	sleepTool, err := aitool.New(
		"sleep_test",
		aitool.WithNumberParam("seconds"),
		aitool.WithSimpleCallback(func(params aitool.InvokeParams, stdout io.Writer, stderr io.Writer) (any, error) {
			atomic.AddInt32(&toolCallCount, 1)
			return "done", nil
		}),
	)
	require.NoError(t, err)

	react, err := NewTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			return mockedDirectlyCallToolLegacyWrapped(i, r, "sleep_test")
		}),
		aicommon.WithEventInputChan(in),
		aicommon.WithEventHandler(func(e *schema.AiOutputEvent) {
			out <- e.ToGRPC()
		}),
		aicommon.WithTools(sleepTool),
	)
	require.NoError(t, err)

	react.config.RecordRecentlyUsedTool(sleepTool)

	go func() {
		in <- &ypb.AIInputEvent{
			IsFreeInput: true,
			FreeInput:   "test directly call tool with legacy wrapped params",
		}
	}()

	timeout := time.After(10 * time.Second)
	taskCompleted := false

LOOP:
	for {
		select {
		case e := <-out:
			if e.NodeId == "directly_call_tool_params" {
				sawParamProgress = true
			}
			if e.Type == string(schema.EVENT_TYPE_TOOL_USE_REVIEW_REQUIRE) {
				iid := utils.InterfaceToString(jsonpath.FindFirst(string(e.Content), "$.id"))
				in <- &ypb.AIInputEvent{
					IsInteractiveMessage: true,
					InteractiveId:        iid,
					InteractiveJSONInput: `{"suggestion": "continue"}`,
				}
			}
			if e.NodeId == "react_task_status_changed" {
				result := jsonpath.FindFirst(string(e.Content), "$..react_task_now_status")
				if utils.InterfaceToString(result) == "completed" {
					taskCompleted = true
					break LOOP
				}
			}
		case <-timeout:
			break LOOP
		}
	}

	require.True(t, taskCompleted, "task should complete")
	require.Equal(t, int32(1), atomic.LoadInt32(&toolCallCount), "tool should be called exactly once")
	require.True(t, sawParamProgress, "should emit directly_call_tool params progress event")
}

func TestReAct_DirectlyCallTool_AITagBlockParams(t *testing.T) {
	in := make(chan *ypb.AIInputEvent, 10)
	out := make(chan *ypb.AIOutputEvent, 200)

	var toolCallCount int32
	var capturedCommand atomic.Value
	var directCallParamStreamID string
	bashTool, err := aitool.New(
		"bash_test",
		aitool.WithStringParam("command"),
		aitool.WithNumberParam("timeout"),
		aitool.WithSimpleCallback(func(params aitool.InvokeParams, stdout io.Writer, stderr io.Writer) (any, error) {
			atomic.AddInt32(&toolCallCount, 1)
			capturedCommand.Store(params.GetString("command"))
			return "done", nil
		}),
	)
	require.NoError(t, err)

	react, err := NewTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			return mockedDirectlyCallToolWithAITag(i, r, "bash_test")
		}),
		aicommon.WithEventInputChan(in),
		aicommon.WithEventHandler(func(e *schema.AiOutputEvent) {
			out <- e.ToGRPC()
		}),
		aicommon.WithTools(bashTool),
	)
	require.NoError(t, err)

	react.config.RecordRecentlyUsedTool(bashTool)

	go func() {
		in <- &ypb.AIInputEvent{
			IsFreeInput: true,
			FreeInput:   "test directly call tool with aitag block params",
		}
	}()

	timeout := time.After(10 * time.Second)
	taskCompleted := false
	assertNoModelExchangeReference := func(e *ypb.AIOutputEvent) {
		require.NotEqual(t, string(schema.EVENT_TYPE_REFERENCE_MATERIAL), e.Type,
			"direct tool call prompts and raw responses are not reference materials")
	}

LOOP:
	for {
		select {
		case e := <-out:
			if e.Type == string(schema.EVENT_TYPE_STREAM_START) && e.NodeId == "directly_call_tool_params" {
				directCallParamStreamID = utils.InterfaceToString(jsonpath.FindFirst(string(e.Content), "$.event_writer_id"))
			}
			assertNoModelExchangeReference(e)
			if e.Type == string(schema.EVENT_TYPE_TOOL_USE_REVIEW_REQUIRE) {
				iid := utils.InterfaceToString(jsonpath.FindFirst(string(e.Content), "$.id"))
				in <- &ypb.AIInputEvent{
					IsInteractiveMessage: true,
					InteractiveId:        iid,
					InteractiveJSONInput: `{"suggestion": "continue"}`,
				}
			}
			if e.NodeId == "react_task_status_changed" {
				result := jsonpath.FindFirst(string(e.Content), "$..react_task_now_status")
				if utils.InterfaceToString(result) == "completed" {
					taskCompleted = true
					break LOOP
				}
			}
		case <-timeout:
			break LOOP
		}
	}

	react.WaitForStream()
	for {
		select {
		case e := <-out:
			assertNoModelExchangeReference(e)
		default:
			goto ASSERT
		}
	}

ASSERT:
	require.True(t, taskCompleted, "task should complete")
	require.Equal(t, int32(1), atomic.LoadInt32(&toolCallCount), "tool should be called exactly once")
	require.Equal(t, "#!/bin/bash\necho hello direct call", capturedCommand.Load())
	require.NotEmpty(t, directCallParamStreamID, "should emit directly_call_tool params stream id")
}

// TestReAct_DirectlyCallTool_RequireThenDirect uses require_tool first, then directly_call_tool.
func TestReAct_DirectlyCallTool_RequireThenDirect(t *testing.T) {
	in := make(chan *ypb.AIInputEvent, 10)
	out := make(chan *ypb.AIOutputEvent, 400)

	var toolCallCount int32
	var aiCallCount int32

	sleepTool, err := aitool.New(
		"sleep_test",
		aitool.WithNumberParam("seconds"),
		aitool.WithSimpleCallback(func(params aitool.InvokeParams, stdout io.Writer, stderr io.Writer) (any, error) {
			atomic.AddInt32(&toolCallCount, 1)
			return "done", nil
		}),
	)
	require.NoError(t, err)

	var verifyCount int32
	var schemasLoaded bool

	_, err = NewTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			atomic.AddInt32(&aiCallCount, 1)
			prompt := r.GetPrompt()

			if isPrimaryDecisionPrompt(prompt) {
				// verification 收缩为纯观测角色后, satisfied=true 不再自动退出. 工具
				// 调用过 require+direct 两轮 (toolCallCount >= 2) 后, 下一轮主决策
				// 主动 finish 收口 (模拟 "AI 判断任务完成后主动调 finish" 的新行为).
				if atomic.LoadInt32(&toolCallCount) >= 2 {
					rsp := i.NewAIResponse()
					rsp.EmitOutputStream(bytes.NewBufferString(`{"@action": "finish", "human_readable_thought": "mocked: task done after require+direct"}`))
					rsp.Close()
					return rsp, nil
				}
				rsp := i.NewAIResponse()
				if !schemasLoaded {
					schemasLoaded = true
					rsp.EmitOutputStream(bytes.NewBufferString(`
{"@action": "object", "next_action": { "type": "require_tool", "tool_require_payload": "sleep_test" },
"human_readable_thought": "first call via require", "cumulative_summary": "..phase1.."}
`))
				} else {
					require.Contains(t, prompt, "CACHE_TOOL_CALL")
					require.Contains(t, prompt, "seconds")
					rsp.EmitOutputStream(bytes.NewBufferString(`
{"@action": "object", "next_action": { "type": "directly_call_tool", "directly_call_tool_name": "sleep_test", "directly_call_identifier": "sleep_again", "directly_call_expectations": "~0.1s", "directly_call_tool_params": {"seconds": 0.1} },
"human_readable_thought": "second call via directly", "cumulative_summary": "..phase2.."}
`))
				}
				rsp.Close()
				return rsp, nil
			}

			if isToolParamGenerationPrompt(prompt, "sleep_test") {
				return nil, fmt.Errorf("unexpected retired tool parameter-generation request")
			}

			if isVerifySatisfactionPrompt(prompt) {
				count := atomic.AddInt32(&verifyCount, 1)
				rsp := i.NewAIResponse()
				if count <= 1 {
					rsp.EmitOutputStream(bytes.NewBufferString(`{"@action": "verify-satisfaction", "user_satisfied": false, "reasoning": "need one more call"}`))
				} else {
					rsp.EmitOutputStream(bytes.NewBufferString(`{"@action": "verify-satisfaction", "user_satisfied": true, "reasoning": "all done"}`))
				}
				rsp.Close()
				return rsp, nil
			}

			// A finish decision triggers a separate final-synthesis transaction.
			// That transaction is not another ReAct decision: its parser requires a
			// directly_answer payload. Returning finish here makes the finalizer retry
			// until this test's deadline, especially under the race detector.
			if isDirectAnswerPrompt(prompt) {
				rsp := i.NewAIResponse()
				rsp.EmitOutputStream(bytes.NewBufferString(`{"@action":"directly_answer","answer_payload":"mocked summary after require and direct calls"}`))
				rsp.Close()
				return rsp, nil
			}

			// verification 收缩为纯观测角色后, satisfied=true 不再自动退出. 兜底
			// 分支也返回 finish 收口 (模拟 "AI 判断任务完成后主动调 finish" 的新行为).
			rsp := i.NewAIResponse()
			rsp.EmitOutputStream(bytes.NewBufferString(`{"@action": "finish", "human_readable_thought": "mocked: task done"}`))
			rsp.Close()
			return rsp, nil
		}),
		aicommon.WithEventInputChan(in),
		aicommon.WithEventHandler(func(e *schema.AiOutputEvent) {
			out <- e.ToGRPC()
		}),
		aicommon.WithTools(sleepTool),
	)
	require.NoError(t, err)

	go func() {
		in <- &ypb.AIInputEvent{
			IsFreeInput: true,
			FreeInput:   "test require then direct",
		}
	}()

	// The loop deliberately exercises require -> direct -> finish -> soft-TODO
	// confirmation -> final synthesis. Race instrumentation can make those
	// production stages exceed the old 15s wall-clock deadline even though none
	// is blocked, so leave enough room for the full protocol to settle.
	timeout := time.After(30 * time.Second)
	taskCompleted := false

LOOP:
	for {
		select {
		case e := <-out:
			if e.Type == string(schema.EVENT_TYPE_TOOL_USE_REVIEW_REQUIRE) {
				iid := utils.InterfaceToString(jsonpath.FindFirst(string(e.Content), "$.id"))
				in <- &ypb.AIInputEvent{
					IsInteractiveMessage: true,
					InteractiveId:        iid,
					InteractiveJSONInput: `{"suggestion": "continue"}`,
				}
			}
			if e.NodeId == "react_task_status_changed" {
				result := jsonpath.FindFirst(string(e.Content), "$..react_task_now_status")
				if utils.InterfaceToString(result) == "completed" {
					taskCompleted = true
					break LOOP
				}
			}
		case <-timeout:
			break LOOP
		}
	}

	require.True(t, taskCompleted, "task should complete")
	require.Equal(t, int32(2), atomic.LoadInt32(&toolCallCount), "tool should be called twice (require + direct)")
}

// TestReAct_DirectlyCallTool_PersistentSession verifies that the recently-used tool cache
// is persisted across conversations sharing the same PersistentSessionId.
// Conversation 1: require_tool -> tool is cached and persisted to DB.
// Conversation 2: new ReAct instance restores the cache, then uses directly_call_tool.
func TestReAct_DirectlyCallTool_PersistentSession(t *testing.T) {
	yakit.RequireIsolatedYakitHome(t)
	pid := "test-persistent-session-" + utils.RandStringBytes(8)
	t.Cleanup(func() {
		if projectDB := consts.GetGormProjectDatabase(); projectDB != nil {
			_, _, _ = yakit.DeleteAISession(projectDB, pid)
		}
		profileDB := consts.GetGormProfileDatabase()
		if profileDB == nil {
			return
		}
		if profileDB.HasTable(&schema.AIUserDailyStats{}) {
			_ = profileDB.Unscoped().Where("user_key = ?", pid).Delete(&schema.AIUserDailyStats{}).Error
		}
		if profileDB.HasTable(&schema.AIStatsEntityHit{}) {
			_ = profileDB.Unscoped().Where("entity_name = ?", "sleep_test").Delete(&schema.AIStatsEntityHit{}).Error
		}
	})

	var toolCallCount int32
	sleepTool, err := aitool.New(
		"sleep_test",
		aitool.WithNumberParam("seconds"),
		aitool.WithSimpleCallback(func(params aitool.InvokeParams, stdout io.Writer, stderr io.Writer) (any, error) {
			atomic.AddInt32(&toolCallCount, 1)
			return "done", nil
		}),
	)
	require.NoError(t, err)

	// === Conversation 1: require_tool ===
	in1 := make(chan *ypb.AIInputEvent, 10)
	out1 := make(chan *ypb.AIOutputEvent, 400)

	react1, err := newImmediatePersistenceTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			prompt := r.GetPrompt()
			// verification 收缩为纯观测角色后, satisfied=true 不再自动退出. mockedToolCalling
			// 在 isPrimaryDecisionPrompt 总是返回 require_tool, 工具执行一轮后会无限循环.
			// 这里在 isPrimaryDecisionPrompt 分支检测到工具语义结果 (RESULT) 已
			// 存在于 prompt (作为 timeline-open 段内容), 说明工具已执行过, 主动 finish 收口
			// (模拟 "AI 判断任务完成后主动调 finish" 的新行为).
			if isPrimaryDecisionPrompt(prompt) && strings.Contains(prompt, "RESULT:") {
				rsp := i.NewAIResponse()
				rsp.EmitOutputStream(bytes.NewBufferString(`{"@action": "finish", "human_readable_thought": "mocked: task done after tool call"}`))
				rsp.Close()
				return rsp, nil
			}
			return mockedToolCalling(i, r, "sleep_test")
		}),
		aicommon.WithEventInputChan(in1),
		aicommon.WithEventHandler(func(e *schema.AiOutputEvent) {
			select {
			case out1 <- e.ToGRPC():
			default:
			}
		}),
		aicommon.WithTools(sleepTool),
		aicommon.WithPersistentSessionId(pid),
	)
	require.NoError(t, err)
	require.NotNil(t, react1)

	go func() {
		in1 <- &ypb.AIInputEvent{
			IsFreeInput: true,
			FreeInput:   "test require tool for persistence",
		}
	}()

	timeout1 := time.After(15 * time.Second)
	task1Completed := false
LOOP1:
	for {
		select {
		case e := <-out1:
			if e.Type == string(schema.EVENT_TYPE_TOOL_USE_REVIEW_REQUIRE) {
				iid := utils.InterfaceToString(jsonpath.FindFirst(string(e.Content), "$.id"))
				in1 <- &ypb.AIInputEvent{
					IsInteractiveMessage: true,
					InteractiveId:        iid,
					InteractiveJSONInput: `{"suggestion": "continue"}`,
				}
			}
			if e.NodeId == "react_task_status_changed" {
				result := jsonpath.FindFirst(string(e.Content), "$..react_task_now_status")
				if utils.InterfaceToString(result) == "completed" {
					task1Completed = true
					break LOOP1
				}
			}
		case <-timeout1:
			break LOOP1
		}
	}
	require.True(t, task1Completed, "conversation 1 task should complete")
	require.True(t, atomic.LoadInt32(&toolCallCount) >= 1, "tool should have been called in conversation 1")

	// Verify tool is in cache after conversation 1
	require.True(t, react1.config.GetAiToolManager().HasRecentlyUsedTools(),
		"conversation 1 should have cached the tool")
	require.True(t, react1.config.GetAiToolManager().IsRecentlyUsedTool("sleep_test"),
		"sleep_test should be in the cache")

	// Wait for real task writes before constructing the restoring instance.
	react1.Wait()
	close(in1)

	// === Conversation 2: directly_call_tool via restored cache ===
	in2 := make(chan *ypb.AIInputEvent, 10)
	out2 := make(chan *ypb.AIOutputEvent, 400)

	var conv2ToolCallCount int32
	var conv2DecisionCount int32
	react2, err := newImmediatePersistenceTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			if isPrimaryDecisionPrompt(r.GetPrompt()) {
				// Restored history already contains old results; count this task's decisions.
				rsp := i.NewAIResponse()
				if atomic.AddInt32(&conv2DecisionCount, 1) == 1 {
					rsp.EmitOutputStream(strings.NewReader(`{"@action":"directly_call_tool","directly_call_tool_name":"sleep_test","directly_call_tool_params":{"seconds":0.1}}`))
				} else {
					rsp.EmitOutputStream(strings.NewReader(`{"@action":"finish"}`))
				}
				rsp.Close()
				return rsp, nil
			}
			return mockedDirectlyCallTool(i, r, "sleep_test")
		}),
		aicommon.WithEventInputChan(in2),
		aicommon.WithEventHandler(func(e *schema.AiOutputEvent) {
			select {
			case out2 <- e.ToGRPC():
			default:
			}
		}),
		aicommon.WithTools(sleepTool),
		aicommon.WithPersistentSessionId(pid),
	)
	require.NoError(t, err)
	require.NotNil(t, react2)

	// Key assertion: the cache should be restored from the persistent session
	require.True(t, react2.config.GetAiToolManager().HasRecentlyUsedTools(),
		"conversation 2 should have restored the tool cache from persistent session")
	require.True(t, react2.config.GetAiToolManager().IsRecentlyUsedTool("sleep_test"),
		"sleep_test should be available in conversation 2's cache")

	go func() {
		in2 <- &ypb.AIInputEvent{
			IsFreeInput: true,
			FreeInput:   "test directly call tool from restored cache",
		}
	}()

	timeout2 := time.After(10 * time.Second)
	task2Completed := false
LOOP2:
	for {
		select {
		case e := <-out2:
			if e.Type == string(schema.EVENT_TYPE_TOOL_USE_REVIEW_REQUIRE) {
				iid := utils.InterfaceToString(jsonpath.FindFirst(string(e.Content), "$.id"))
				in2 <- &ypb.AIInputEvent{
					IsInteractiveMessage: true,
					InteractiveId:        iid,
					InteractiveJSONInput: `{"suggestion": "continue"}`,
				}
			}
			if e.NodeId == "react_task_status_changed" {
				result := jsonpath.FindFirst(string(e.Content), "$..react_task_now_status")
				if utils.InterfaceToString(result) == "completed" {
					task2Completed = true
					break LOOP2
				}
			}
			if e.Type == string(schema.EVENT_TOOL_CALL_DONE) {
				atomic.AddInt32(&conv2ToolCallCount, 1)
			}
		case <-timeout2:
			break LOOP2
		}
	}
	close(in2)

	require.True(t, task2Completed, "conversation 2 task should complete")
	require.True(t, atomic.LoadInt32(&conv2ToolCallCount) >= 1,
		"tool should have been called via directly_call_tool in conversation 2")
}

func TestReviewedToolSuppressesVerificationWhileWaiting(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var depth, running atomic.Int32
	tool, err := aitool.New("wait_for_input", aitool.WithSimpleCallback(func(aitool.InvokeParams, io.Writer, io.Writer) (any, error) {
		running.Store(depth.Load())
		return "done", nil
	}))
	require.NoError(t, err)
	r, err := NewTestReAct(aicommon.WithContext(ctx), aicommon.WithWorkdir(t.TempDir()), aicommon.WithTools(tool),
		aicommon.WithAgreeYOLO(), aicommon.WithDisableToolCallerIntervalReview(true))
	require.NoError(t, err)
	r.config.SetVerificationWatchdogToolBlockingHooks(func() { depth.Add(1) }, func() { depth.Add(-1) })
	action, err := aicommon.ExtractAction(`{"@action":"directly_call_tool","directly_call_tool_name":"wait_for_input","directly_call_tool_params":{}}`, schema.AI_REACT_LOOP_ACTION_DIRECTLY_CALL_TOOL)
	require.NoError(t, err)
	review, err := r.ReviewDirectToolCall(ctx, tool.Name, action, func(*aicommon.Action, string) (aitool.InvokeParams, bool, *aitool.Tool, error) {
		return aitool.InvokeParams{}, false, tool, nil
	})
	require.NoError(t, err)
	require.Zero(t, depth.Load())
	result, _, err := r.ExecuteReviewedToolCall(ctx, review)
	require.NoError(t, err)
	require.True(t, result.Success)
	require.Equal(t, int32(1), running.Load())
	require.Zero(t, depth.Load())
}

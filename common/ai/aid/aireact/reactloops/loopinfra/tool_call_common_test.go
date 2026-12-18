package loopinfra

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

func TestHandleToolCallResult_RetryPreservesNamedStatusWithoutExecution(t *testing.T) {
	for _, err := range []error{
		&aicommon.ToolReviewReconsiderError{Feedback: "correct the request"},
		&aicommon.ToolCallRetryError{ToolName: "read_file", Reason: "invalid explicit arguments"},
	} {
		t.Run(err.Error(), func(t *testing.T) {
			var statuses []aicommon.StatusPayload
			emitter := aicommon.NewEmitter("retry-status", func(event *schema.AiOutputEvent) (*schema.AiOutputEvent, error) {
				if event.NodeId == "status" {
					var status aicommon.StatusPayload
					require.NoError(t, json.Unmarshal(event.Content, &status))
					statuses = append(statuses, status)
				}
				return event, nil
			})
			loop, invoker := newToolBatchTestLoop(t, emitter)
			op := reactloops.NewActionHandlerOperator(newTestTask(context.Background()))
			handleToolCallResult(loop, context.Background(), invoker, "read_file", nil, false, err, op)
			require.True(t, op.IsContinued())
			require.Zero(t, op.GetExecutedToolCallCount())
			require.Len(t, statuses, 1)
			require.Equal(t, "tool.retrying", statuses[0].Code)
			require.Equal(t, aicommon.StatusStateRecovering, statuses[0].State)
			require.NotContains(t, statuses[0].Value, "read_file")
			require.Contains(t, statuses[0].Value, "工具")
			require.Equal(t, "read_file", statuses[0].Tools[0].Name)
		})
	}
}

func TestHandleToolCallResult_MCPInitializing_ErrorPath(t *testing.T) {
	ctx := context.Background()
	invoker := newTestInvoker(ctx)
	task := newTestTask(ctx)
	invoker.currentTask = task

	loop := reactloops.NewMinimalReActLoop(invoker.GetConfig(), invoker)
	loop.SetCurrentTask(task)
	op := reactloops.NewActionHandlerOperator(task)

	toolName := "mcp_test_srv_echo"
	err := utils.Errorf("%s remote server not ready", buildinaitools.MCPToolInitializingErrPrefix)
	handleToolCallResult(loop, ctx, invoker, toolName, nil, false, err, op)

	feedback := op.GetFeedback().String()
	assert.Contains(t, feedback, "still connecting")
	assert.Contains(t, feedback, "same tool")
	assert.Contains(t, feedback, "directly_call_tool")
	assert.Contains(t, feedback, "reason:")
	assert.Contains(t, feedback, "retry:")
	assert.NotContains(t, feedback, "with require_tool")
	assert.True(t, op.IsContinued())
	assert.Zero(t, op.GetExecutedToolCallCount(), "pre-invoke error has no settled ToolResult")
}

func TestHandleToolCallResult_MCPInitializing_ResultErrorPath(t *testing.T) {
	ctx := context.Background()
	invoker := newTestInvoker(ctx)
	task := newTestTask(ctx)
	invoker.currentTask = task

	loop := reactloops.NewMinimalReActLoop(invoker.GetConfig(), invoker)
	// Leave loop task unset so verification gate does not Exit early.
	op := reactloops.NewActionHandlerOperator(task)

	toolName := "mcp_test_srv_echo"
	result := &aitool.ToolResult{
		Success: false,
		Error:   buildinaitools.MCPToolInitializingErrPrefix + " waiting for connection",
	}
	handleToolCallResult(loop, ctx, invoker, toolName, result, false, nil, op)

	feedback := op.GetFeedback().String()
	assert.Contains(t, feedback, "still initializing")
	assert.Contains(t, feedback, "same tool")
	assert.Contains(t, feedback, "directly_call_tool")
	assert.Contains(t, feedback, "reason:")
	assert.Contains(t, feedback, "retry:")
	assert.NotContains(t, feedback, "with require_tool")
	assert.True(t, op.IsContinued())
	assert.Equal(t, 1, op.GetExecutedToolCallCount(), "failed ToolResult still proves callback execution")
}

func TestHandleToolCallResult_DirectAnswerDoesNotMarkExecution(t *testing.T) {
	ctx := context.Background()
	invoker := newTestInvoker(ctx)
	task := newTestTask(ctx)
	invoker.currentTask = task

	loop := reactloops.NewMinimalReActLoop(invoker.GetConfig(), invoker)
	loop.SetCurrentTask(task)
	op := reactloops.NewActionHandlerOperator(task)

	handleToolCallResult(
		loop,
		ctx,
		invoker,
		"reviewed_tool",
		&aitool.ToolResult{Name: "reviewed_tool", Success: true},
		true,
		nil,
		op,
	)

	assert.Zero(t, op.GetExecutedToolCallCount(), "review direct_answer is user intent, not plugin execution")
	assert.True(t, op.IsContinued())
	assert.True(t, invoker.AsyncDirectAnswerRequested(), "the normal primary loop must deliver the answer")
}

func TestResolveToolCallReason(t *testing.T) {
	// reason field wins over human_readable_thought
	action, err := aicommon.ExtractAction(
		`{"@action":"require_tool","tool_call_reason":"scan port 443","human_readable_thought":"thinking..."}`,
		"require_tool",
	)
	require.NoError(t, err)
	assert.Equal(t, "scan port 443", resolveToolCallReason(action, "tool_call_reason"))

	// fallback to human_readable_thought when reason field is omitted
	action2, err := aicommon.ExtractAction(
		`{"@action":"require_tool","human_readable_thought":"read the file first"}`,
		"require_tool",
	)
	require.NoError(t, err)
	assert.Equal(t, "read the file first", resolveToolCallReason(action2, "tool_call_reason"))

	// empty when neither is present
	action3, err := aicommon.ExtractAction(
		`{"@action":"require_tool","tool_require_payload":"foo"}`,
		"require_tool",
	)
	require.NoError(t, err)
	assert.Empty(t, resolveToolCallReason(action3, "tool_call_reason"))

	// directly_call_reason key path
	action4, err := aicommon.ExtractAction(
		`{"@action":"directly_call_tool","directly_call_reason":"retry with cached params"}`,
		"directly_call_tool",
	)
	require.NoError(t, err)
	assert.Equal(t, "retry with cached params", resolveToolCallReason(action4, "directly_call_reason"))

	// nil action is safe
	assert.Empty(t, resolveToolCallReason(nil, "tool_call_reason"))
}

func TestHandleToolCallResult_DistinguishesInvocationFailureFromExecutionFailure(t *testing.T) {
	t.Run("invocation_protocol_failure_requests_schema_retry", func(t *testing.T) {
		ctx := context.Background()
		invoker := newTestInvoker(ctx)
		task := newTestTask(ctx)
		loop := reactloops.NewMinimalReActLoop(invoker.GetConfig(), invoker)
		op := reactloops.NewActionHandlerOperator(task)

		result := &aitool.ToolResult{
			Name:    "grep",
			Success: false,
			Error:   "invalid regexp pattern: unsupported Perl syntax",
		}
		handleToolCallResult(loop, ctx, invoker, "grep", result, false, nil, op)

		feedback := op.GetFeedback().String()
		require.Contains(t, feedback, "调用失败")
		require.Contains(t, feedback, "invalid regexp pattern")
		require.NotContains(t, feedback, "execution_status=failed")
	})

	t.Run("execution_failure_does_not_claim_invocation_or_schema_failure", func(t *testing.T) {
		ctx := context.Background()
		invoker := newTestInvoker(ctx)
		task := newTestTask(ctx)
		loop := reactloops.NewMinimalReActLoop(invoker.GetConfig(), invoker)
		op := reactloops.NewActionHandlerOperator(task)

		result := &aitool.ToolResult{
			Name:    "modify_file",
			Success: true,
			Data: &aitool.ToolExecutionResult{Result: map[string]any{
				"operation_status": "error",
				"error":            "File /tmp/missing.txt does not exist",
			}},
		}
		handleToolCallResult(loop, ctx, invoker, "modify_file", result, false, nil, op)

		feedback := op.GetFeedback().String()
		require.Contains(t, feedback, "execution_status=failed")
		require.Contains(t, feedback, "不是调用协议或 Schema 错误")
		require.NotContains(t, feedback, "调用失败")
		require.NotContains(t, feedback, "按定义修正完整参数")
	})
}

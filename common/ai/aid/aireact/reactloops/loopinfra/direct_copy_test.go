package loopinfra

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
)

const copyArtifact = "\n\nARTIFACT:\n- combined: /tmp/c\n- result: /tmp/r"

func newDirectCopyLoop(t *testing.T) (*reactloops.ReActLoop, *directlyCallTestInvoker) {
	t.Helper()
	ctx := context.Background()
	tool := mustNewTool("target",
		aitool.WithStringParam("text", aitool.WithParam_Required(true)),
		aitool.WithStringParam("key"),
		aitool.WithStringArrayParam("keys"),
		aitool.WithNumberParam("count"),
		aitool.WithNumberArrayParam("counts"),
		aitool.WithSimpleCallback(func(aitool.InvokeParams, io.Writer, io.Writer) (any, error) { return "ok", nil }))
	cfg := &aicommon.Config{AiToolManager: newToolManagerWithTool(tool)}
	cfg.GetAiToolManager().AddRecentlyUsedTool(tool)
	invoker := &directlyCallTestInvoker{testInvoker: newTestInvoker(ctx), tool: tool}
	invoker.toolCallResult = &aitool.ToolResult{Success: true, Data: "ok"}
	invoker.verifySatisfactionResult = aicommon.NewVerifySatisfactionResult(true, "done", "")
	task := newTestTask(ctx)
	invoker.currentTask = task
	loop := reactloops.NewMinimalReActLoop(cfg, invoker)
	loop.SetCurrentTask(task)

	for id, text := range map[int64]string{1: "  single", 2: strings.Repeat("x\n", 297) + "  中\r\n\r\n\tlast\n"} {
		task.PushToolCallResult(&aitool.ToolResult{ID: id, Name: "other", Success: true, VerbatimText: text, Data: "OBSERVATIONS:\n" + text + copyArtifact})
	}
	// Only the canonical RESULT survives serialization. No transient field,
	// server, or local artifact file is required for literal path lookup.
	raw, err := json.Marshal(&aitool.ToolResult{ID: 3, Success: true,
		Data: "RESULT:\n" + `{"items":[{"k":"  exact\n值","n":9007199254740993}],"empty":""}` + copyArtifact})
	require.NoError(t, err)
	var restored aitool.ToolResult
	require.NoError(t, json.Unmarshal(raw, &restored))
	task.PushToolCallResult(&restored)
	for _, r := range []*aitool.ToolResult{
		{ID: 4, Success: false, Data: restored.Data},
		{ID: 5, Success: true, Data: restored.Data, ShrinkSimilarResult: "hidden"},
		{ID: 6, Success: true, Data: "RESULT:\n{\"k\":\"x\"} junk" + copyArtifact},
		{ID: 7, Success: true, Data: "OBSERVATIONS:\n{\"k\":\"x\"}" + copyArtifact},
		{ID: 8, Success: true, Data: restored.Data, ExecutionStatus: aitool.ToolExecutionStatusFailed},
	} {
		task.PushToolCallResult(r)
	}
	return loop, invoker
}

func TestDirectCopyBothProtocolsAfterRestore(t *testing.T) {
	for _, entry := range []*reactloops.LoopAction{nativeDirectToolAction, loopAction_directlyCallTool} {
		_, ok := newPromptActionSchemaTool(t, entry).InputSchema.Properties.Get(directCopyField)
		require.True(t, ok)
		loop, invoker := newDirectCopyLoop(t)
		action := buildDirectlyCallAction(`{"@action":"directly_call_tool","directly_call_tool_name":"target",
			"directly_call_copy":"\ntext=2:298-300\r\n\nkey=3:$.items.0.k\nkeys[]=3:$.items.0.k\n"}`)
		require.NoError(t, entry.ActionVerifier(loop, action))
		entry.ActionHandler(loop, action, reactloops.NewActionHandlerOperator(loop.GetCurrentTask()))
		params := invoker.withoutRequiredParams
		require.Equal(t, "  中\r\n\r\n\tlast\n", params["text"])
		require.Equal(t, "  exact\n值", params["key"])
		require.Equal(t, []any{"  exact\n值"}, params["keys"])
	}
}

func TestDirectCopyOptionalAndSingleLine(t *testing.T) {
	loop, _ := newDirectCopyLoop(t)
	for _, spec := range []string{`""`, `null`, `" \n\t\r\n"`} {
		action := buildDirectlyCallAction(`{"@action":"directly_call_tool","directly_call_tool_name":"target",
			"directly_call_tool_params":{"text":"literal=1:1-1"},"directly_call_copy":` + spec + `}`)
		require.NoError(t, verifyNativeDirectTool(loop, action))
		require.Equal(t, "literal=1:1-1", loop.GetActionExecutionValue(action, actionStateNativeDirectParams).(aitool.InvokeParams)["text"])
	}
	action := buildDirectlyCallAction(`{"@action":"directly_call_tool","directly_call_tool_name":"target",
		"directly_call_tool_params":null,"directly_call_copy":"text=1:1-1\nkey=3:$.empty\n"}`)
	require.NoError(t, verifyNativeDirectTool(loop, action))
	params := loop.GetActionExecutionValue(action, actionStateNativeDirectParams).(aitool.InvokeParams)
	require.Equal(t, "  single", params["text"])
	require.Equal(t, "", params["key"])
}

func TestDirectCopyRejectsInvalidReferencesAtomically(t *testing.T) {
	loop, invoker := newDirectCopyLoop(t)
	for _, spec := range []string{
		"text=1:1-1\ntext=1:1-1", "text=1:0-1", "text=1:1-2", "text=2:301-301",
		"text=2:3-2", "text=99:1-1", "text=3:1-1", "text=1:$.k", "text=3:$.items.1.k",
		"text=3:$.items.0.n", "text=3:$.items.0", "text=3:$.items.*.k", "text=3:$.items.#.k",
		"text=3:$.items.0.K", "text=3:$.items.0.k|@reverse", "text=4:$.items.0.k", "text=5:$.items.0.k",
		"text=6:$.k", "text=7:$.k", "text=8:$.items.0.k", "keys[]=1:1-1",
		"keys=3:$.items.0.k", "text[]=3:$.items.0.k", "counts[]=3:$.items.0.k", "count=1:1-1", "unknown=1:1-1",
	} {
		params := aitool.InvokeParams{}
		require.Error(t, resolveDirectCopy(loop, "key=1:1-1\n"+spec, invoker.tool, params), spec)
		require.Empty(t, params)
	}
	for _, raw := range []string{
		`"directly_call_copy":123`,
		`"directly_call_copy":"text=1:1-1","directly_call_tool_params":{"text":"explicit"}`,
		`"directly_call_copy":"text=1:1-1","directly_call_tool_params":{"text":null}`,
		`"directly_call_copy":"text=1:1-1","directly_call_tool_params":[]`,
		`"directly_call_copy":"text=2:301-301"`,
	} {
		action := buildDirectlyCallAction(`{"@action":"directly_call_tool","directly_call_tool_name":"target",` + raw + `}`)
		require.Error(t, verifyNativeDirectTool(loop, action), raw)
		require.Nil(t, loop.GetActionExecutionValue(action, actionStateNativeDirectParams))
	}
	batch := buildDirectlyCallAction(`{"@action":"directly_call_tool","directly_call_copy":"text=1:1-1",
		"directly_call_tool_params_group":[{"tool_name":"target","params":{"text":"a"}},{"tool_name":"target","params":{"text":"b"}}]}`)
	require.ErrorContains(t, verifyNativeDirectTool(loop, batch), directCopyField)
	require.ErrorContains(t, loopAction_directlyCallTool.ActionVerifier(loop, batch), directCopyField)
}

func TestDirectCopyRequiresCurrentVisibleResult(t *testing.T) {
	loop, invoker := newDirectCopyLoop(t)
	timeline := aicommon.NewTimeline(nil, nil)
	loop.GetConfig().(*aicommon.Config).Timeline = timeline
	for _, result := range loop.GetCurrentTask().GetAllToolCallResults() {
		timeline.PushToolResult(result)
	}
	const spec = "text=1:1-1"
	require.NoError(t, resolveDirectCopy(loop, spec, invoker.tool, aitool.InvokeParams{}))
	timeline.SoftDelete(1)
	require.Error(t, resolveDirectCopy(loop, spec, invoker.tool, aitool.InvokeParams{}))
	loop.SetCurrentTask(newTestTask(context.Background()))
	require.Error(t, resolveDirectCopy(loop, "text=3:$.items.0.k", invoker.tool, aitool.InvokeParams{}))
}

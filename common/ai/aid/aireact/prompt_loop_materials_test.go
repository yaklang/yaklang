package aireact

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aiprojection"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/ai/ytoken"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils/filesys"
)

func freezePromptTestSkill(t *testing.T, react *ReAct, body string) {
	t.Helper()
	require.True(t, react.config.GetTimeline().PushSkillFileContent(react.config.AcquireId(), "prompt-test-skill", "SKILL.md", body, aicommon.SkillContentSourceManual, 1, 1, 1))
	react.config.GetTimeline().FreezeAll()
}

func TestPromptManager_ModelReasoningReplayOnlyEntersMainDecisionPrompt(t *testing.T) {
	react, err := NewTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			rsp := i.NewAIResponse()
			rsp.EmitOutputStream(bytes.NewBufferString(`{"@action":"object"}`))
			rsp.Close()
			return rsp, nil
		}),
	)
	require.NoError(t, err)

	const replayMarker = `<|TIMELINE_MODEL_THINKING_V1_scope1|>
{"v":1,"reasoning_content":"previous reasoning","content":"{\"@action\":\"object\"}"}
<|TIMELINE_MODEL_THINKING_V1_END_scope1|>`
	react.AddToTimelineWithPromptProjection("model_thinking", "previous reasoning", replayMarker)

	baseInput := &reactloops.LoopPromptAssemblyInput{
		Nonce:           "scope-main",
		TaskInstruction: "decide the next action",
		Schema:          `{"type":"object"}`,
	}
	helpResult, err := react.promptManager.AssembleLoopPrompt(nil, baseInput)
	require.NoError(t, err)
	require.NotContains(t, helpResult.Prompt, "TIMELINE_MODEL_THINKING_V1_scope1")

	mainInput := *baseInput
	mainInput.IncludeLatestModelReplay = true
	mainResult, err := react.promptManager.AssembleLoopPrompt(nil, &mainInput)
	require.NoError(t, err)
	require.Contains(t, mainResult.Prompt, "TIMELINE_MODEL_THINKING_V1_scope1")

	lightInput := mainInput
	lightInput.Nonce = "scope-light"
	lightInput.Lightweight = true
	lightResult, err := react.promptManager.AssembleLoopPrompt(nil, &lightInput)
	require.NoError(t, err)
	require.Contains(t, lightResult.Prompt, "TIMELINE_MODEL_THINKING_V1_scope1")
}

func TestPromptManager_ModelReasoningReplayInterleavesTimelineFactsInFinalMessages(t *testing.T) {
	react, err := NewTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			rsp := i.NewAIResponse()
			rsp.EmitOutputStream(bytes.NewBufferString(`{"@action":"object"}`))
			rsp.Close()
			return rsp, nil
		}),
	)
	require.NoError(t, err)

	firstReplay := aiprojection.CreateTemplate(`<|TIMELINE_MODEL_THINKING_V1_interleave1|>
{"v":1,"reasoning_content":"reason-one","content":"{\"@action\":\"require_tool\"}"}
<|TIMELINE_MODEL_THINKING_V1_END_interleave1|>`)
	secondReplay := aiprojection.CreateTemplate(`<|TIMELINE_MODEL_THINKING_V1_interleave2|>
{"v":1,"reasoning_content":"reason-two","content":"{\"@action\":\"directly_call_tool\"}"}
<|TIMELINE_MODEL_THINKING_V1_END_interleave2|>`)

	timeline := aicommon.NewTimeline(nil, nil)
	timeline.PushTextWithPromptProjection(1, "[model_thinking]:\nreason-one", "[model_thinking]:\n"+firstReplay)
	timeline.PushToolResult(&aitool.ToolResult{ID: 2, Name: "read-first", Success: true, Data: "OBSERVATION_ONE"})
	timeline.PushTextWithPromptProjection(3, "[model_thinking]:\nreason-two", "[model_thinking]:\n"+secondReplay)
	timeline.PushToolResult(&aitool.ToolResult{ID: 4, Name: "read-second", Success: true, Data: "OBSERVATION_TWO"})

	// Move the first reasoning/tool pair into an earlier interval so the real
	// prompt path exercises both Timeline frozen and open sections.
	serialized, err := aicommon.MarshalTimeline(timeline)
	require.NoError(t, err)
	var document map[string]any
	require.NoError(t, json.Unmarshal([]byte(serialized), &document))
	idItems := document["id_to_timeline_item"].(map[string]any)
	idToTs := make(map[string]any, len(idItems))
	tsToItem := make(map[string]any, len(idItems))
	base := time.Date(2026, 8, 16, 9, 0, 0, 0, time.UTC)
	itemTimes := map[string]time.Time{
		"1": base,
		"2": base.Add(time.Second),
		"3": base.Add(4 * time.Minute),
		"4": base.Add(4*time.Minute + time.Second),
	}
	for id, createdAt := range itemTimes {
		item := idItems[id].(map[string]any)
		item["created_at"] = createdAt.Format(time.RFC3339Nano)
		ts := strconv.FormatInt(createdAt.UnixMilli(), 10)
		idToTs[id] = createdAt.UnixMilli()
		tsToItem[ts] = item
	}
	document["id_to_ts"] = idToTs
	document["ts_to_timeline_item"] = tsToItem
	rewritten, err := json.Marshal(document)
	require.NoError(t, err)
	react.config.Timeline, err = aicommon.UnmarshalTimeline(string(rewritten))
	require.NoError(t, err)

	assembled, err := react.promptManager.AssembleLoopPrompt(nil, &reactloops.LoopPromptAssemblyInput{
		Nonce:                    "interleave-main",
		TaskInstruction:          "decide the next action",
		Schema:                   `{"type":"object"}`,
		IncludeLatestModelReplay: true,
	})
	require.NoError(t, err)
	require.Contains(t, assembled.Prompt, "TIMELINE_MODEL_THINKING_V1_interleave1")
	require.Contains(t, assembled.Prompt, "TIMELINE_MODEL_THINKING_V1_interleave2")

	restoreThreshold := aiprojection.SetMinCachableUserSegmentBytesForTest(0)
	defer restoreThreshold()
	hijacked := aiprojection.ProjectAndObserve("memfit-standard-thinking-free", assembled.Prompt)
	require.NotNil(t, hijacked)
	require.True(t, hijacked.IsHijacked)

	messageText := func(message aispec.ChatDetail) string {
		switch content := message.Content.(type) {
		case string:
			return content
		case []*aispec.ChatContent:
			var text strings.Builder
			for _, part := range content {
				if part != nil {
					text.WriteString(part.Text)
				}
			}
			return text.String()
		default:
			return ""
		}
	}
	firstReasoningIndex, secondReasoningIndex := -1, -1
	for index, message := range hijacked.Messages {
		require.NotContains(t, messageText(message), "TIMELINE_MODEL_THINKING")
		switch message.ReasoningContent {
		case "reason-one":
			firstReasoningIndex = index
			require.Contains(t, messageText(message), `"@action":"require_tool"`)
		case "reason-two":
			secondReasoningIndex = index
			require.Contains(t, messageText(message), `"@action":"directly_call_tool"`)
		}
	}
	require.Positive(t, firstReasoningIndex)
	require.Greater(t, secondReasoningIndex, firstReasoningIndex)

	betweenReasoning := ""
	for _, message := range hijacked.Messages[firstReasoningIndex+1 : secondReasoningIndex] {
		betweenReasoning += messageText(message)
	}
	require.Contains(t, betweenReasoning, "OBSERVATION_ONE")
	require.NotContains(t, betweenReasoning, "OBSERVATION_TWO")

	afterSecondReasoning := ""
	for _, message := range hijacked.Messages[secondReasoningIndex+1:] {
		afterSecondReasoning += messageText(message)
	}
	require.Contains(t, afterSecondReasoning, "OBSERVATION_TWO")

	requestBody, err := json.Marshal(aispec.NewChatMessage("memfit-standard-thinking-free", hijacked.Messages))
	require.NoError(t, err)
	require.Equal(t, 2, bytes.Count(requestBody, []byte(`"reasoning_content"`)))
	require.Less(t, bytes.Index(requestBody, []byte(`"reasoning_content":"reason-one"`)), bytes.Index(requestBody, []byte("OBSERVATION_ONE")))
	require.Less(t, bytes.Index(requestBody, []byte("OBSERVATION_ONE")), bytes.Index(requestBody, []byte(`"reasoning_content":"reason-two"`)))
	require.Less(t, bytes.Index(requestBody, []byte(`"reasoning_content":"reason-two"`)), bytes.Index(requestBody, []byte("OBSERVATION_TWO")))
}

func TestPromptManager_AssembleLoopPrompt_LightweightUsesBoundedRecentTimeline(t *testing.T) {
	react, err := NewTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			rsp := i.NewAIResponse()
			rsp.EmitOutputStream(bytes.NewBufferString(`{"@action":"object"}`))
			rsp.Close()
			return rsp, nil
		}),
	)
	require.NoError(t, err)
	skillBody := strings.TrimSpace(strings.Repeat("skill ", 5000))
	freezePromptTestSkill(t, react, skillBody)
	react.AddToTimeline("note", "ANCIENT_LIGHTWEIGHT_CONTEXT "+strings.Repeat("old ", 20000))
	react.AddToTimeline("note", "RECENT_LIGHTWEIGHT_FACT")
	_, err = react.config.AppendUserInputHistory(strings.Repeat("query ", 5000), time.Now())
	require.NoError(t, err)

	result, err := react.promptManager.AssembleLoopPrompt(nil, &reactloops.LoopPromptAssemblyInput{
		Nonce:             "light-1",
		Lightweight:       true,
		TaskInstruction:   "keep the task protocol",
		Schema:            `{"type":"object","properties":{"@action":{"type":"string"}}}`,
		TodoSnapshot:      strings.Repeat("todo ", 5000),
		ReactiveData:      strings.Repeat("reactive ", 5000),
		InjectedMemory:    strings.Repeat("memory ", 5000),
		TodoCheckpoint:    "[CURRENT TODO CHECKPOINT]\nkeep this dynamic tail",
		FrozenUserContext: strings.Repeat("plan ", 5000),
	})
	require.NoError(t, err)
	require.Contains(t, result.Prompt, "RECENT_LIGHTWEIGHT_FACT")
	require.Contains(t, result.Prompt, skillBody, "frozen skills must not be omitted by a separate lightweight budget")
	require.NotContains(t, result.Prompt, "ANCIENT_LIGHTWEIGHT_CONTEXT")
	require.NotContains(t, result.Prompt, "evidence evidence evidence")
	require.NotContains(t, result.Prompt, "Timeline Memory (Frozen)")
	require.Contains(t, result.Prompt, "[CURRENT TODO CHECKPOINT]\nkeep this dynamic tail")
	require.Contains(t, loopPromptSection(t, result.Prompt, "timeline-open"), strings.Repeat("query ", 5000))
	require.NotContains(t, result.Prompt, "USER_QUERY")
	require.Contains(t, result.Prompt, strings.Repeat("todo ", 100))
	require.NotContains(t, result.Prompt, "TODO snapshot omitted from lightweight prompt")
	require.Less(t, strings.Index(result.Prompt, "[CURRENT TODO CHECKPOINT]"), strings.Index(result.Prompt, aiprojection.CreateTemplate("<|PROMPT_SECTION_dynamic_END_light-1|>")))
	promptTokens := ytoken.CalcTokenCount(result.Prompt)
	t.Logf("bounded lightweight loop prompt tokens: %d", promptTokens)
	// Retained skill originals are controlled by Timeline compression, not the
	// lightweight execution-history budget.
	require.LessOrEqual(t, promptTokens-ytoken.CalcTokenCount(skillBody), 30000)
}

// TestPromptManager_AssembleLoopPrompt_SectionOrder 验证"按稳定性分层"路径
// 下 6 段顺序: high_static -> frozen_block -> semi_dynamic_1 (Skills)
// -> semi_dynamic_2 (ExecutionPolicy + TaskInstruction + OutputExample + Schema) -> timeline_open ->
// dynamic; 以及 frozen_block 段被 AI_CACHE_FROZEN_semi-dynamic 标签包裹,
// semi_dynamic_1 / semi_dynamic_2 段分别被 AI_CACHE_SEMI / AI_CACHE_SEMI2 包裹.
//
// 关键词: AssembleLoopPrompt section order, 6 段顺序, frozen-block, AI_CACHE_FROZEN,
//
//	AI_CACHE_SEMI, AI_CACHE_SEMI2, P1.1 拆 semi
func TestPromptManager_AssembleLoopPrompt_SectionOrder(t *testing.T) {
	react, err := NewTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			rsp := i.NewAIResponse()
			rsp.EmitOutputStream(bytes.NewBufferString(`{"@action":"object","next_action":{"type":"directly_answer","answer_payload":"ok"},"cumulative_summary":"ok","human_readable_thought":"ok"}`))
			rsp.Close()
			return rsp, nil
		}),
	)
	require.NoError(t, err)
	freezePromptTestSkill(t, react, "loaded skill")

	tool := aitool.NewWithoutCallback("tool-a", aitool.WithDescription("tool a desc"))
	react.promptManager.cpm.Register("provider-one", func(config aicommon.AICallerConfigIf, emitter *aicommon.Emitter, key string) (string, error) {
		return "auto ctx body", nil
	})
	react.config.SetUserInputHistory([]schema.AIAgentUserInputRecord{
		{Round: 1, Timestamp: time.Date(2026, 4, 29, 10, 0, 0, 0, time.Local), UserInput: "previous input"},
	})
	react.config.PreferDispatchSubReactAgents = true
	react.AddToTimeline("test", "timeline content")
	_, err = react.config.AppendUserInputHistory("current user query", time.Now())
	require.NoError(t, err)

	result, err := react.promptManager.AssembleLoopPrompt([]*aitool.Tool{tool}, &reactloops.LoopPromptAssemblyInput{
		Nonce:           "n123",
		TaskInstruction: "follow task rules",
		AutoContext:     "loop-owned async execution snapshot",
		OutputExample:   "example output",
		Schema:          `{"type":"object","properties":{"@action":{"type":"string"}}}`,
		ReactiveData:    "reactive state",
		InjectedMemory:  "memory content",
		TodoCheckpoint:  "[CURRENT TODO CHECKPOINT]\ncheckpoint tail",
	})
	require.NoError(t, err)
	require.NotNil(t, result)
	sections := result.Sections
	require.Len(t, sections, 6)

	require.Equal(t, "section.high_static", sections[0].Key)
	require.Equal(t, "section.frozen_block", sections[1].Key)
	require.Equal(t, "section.semi_dynamic_1", sections[2].Key)
	require.Equal(t, "section.semi_dynamic_2", sections[3].Key)
	require.Equal(t, "section.timeline_open", sections[4].Key)
	require.Equal(t, "section.dynamic", sections[5].Key)
	require.Equal(t, aicommon.PromptSectionRoleHighStatic, sections[0].Role)
	require.Equal(t, aicommon.PromptSectionRoleZHHighStatic, sections[0].RoleZh)
	require.Equal(t, aicommon.PromptSectionRoleFrozenBlock, sections[1].Role)
	require.Equal(t, aicommon.PromptSectionRoleSemiDynamic1, sections[2].Role)
	require.Equal(t, aicommon.PromptSectionRoleZHSemiDynamic1, sections[2].RoleZh)
	require.Equal(t, aicommon.PromptSectionRoleSemiDynamic2, sections[3].Role)
	require.Equal(t, aicommon.PromptSectionRoleZHSemiDynamic2, sections[3].RoleZh)
	require.Equal(t, aicommon.PromptSectionRoleTimelineOpen, sections[4].Role)
	require.Equal(t, aicommon.PromptSectionRoleDynamic, sections[5].Role)

	prompt := result.Prompt
	traitsIdx := strings.Index(prompt, "<|TRAITS|>")
	timelineIdx := strings.Index(prompt, "# Timeline Memory")
	currentTimeIdx := strings.Index(prompt, "# Current Time")
	toolInventoryIdx := strings.Index(prompt, "# Tool Inventory")
	skillsIdx := strings.Index(prompt, "<|SKILLS_CONTEXT_")
	persistentIdx := strings.Index(prompt, "<|PERSISTENT|>")
	executionPolicyIdx := strings.Index(prompt, "<|EXECUTION_POLICY|>")
	schemaIdx := strings.Index(prompt, "<|SCHEMA|>")
	frozenStartIdx := strings.Index(prompt, aiprojection.CreateTemplate("<|AI_CACHE_FROZEN_semi-dynamic|>"))
	frozenEndIdx := strings.Index(prompt, aiprojection.CreateTemplate("<|AI_CACHE_FROZEN_END_semi-dynamic|>"))
	semiSection1Idx := strings.Index(prompt, aiprojection.CreateTemplate("<|PROMPT_SECTION_semi-dynamic-1|>"))
	semiSection2Idx := strings.Index(prompt, aiprojection.CreateTemplate("<|PROMPT_SECTION_semi-dynamic-2|>"))
	timelineOpenSectionIdx := strings.Index(prompt, aiprojection.CreateTemplate("<|PROMPT_SECTION_timeline-open|>"))
	userQueryIdx := strings.Index(prompt, "current user query")
	autoCtxIdx := strings.Index(prompt, "<|AUTO_PROVIDE_CTX_[n123_provider_one]_START key=provider-one|>")
	prevUserInputIdx := strings.Index(prompt, "User Input: previous input")
	reactiveDataIdx := strings.Index(prompt, "<|REACTIVE_DATA_n123|>")
	injectedMemoryIdx := strings.Index(prompt, "<|INJECTED_MEMORY_n123|>")
	checkpointIdx := strings.Index(prompt, "[CURRENT TODO CHECKPOINT]")
	dynamicEndIdx := strings.Index(prompt, aiprojection.CreateTemplate("<|PROMPT_SECTION_dynamic_END_n123|>"))

	require.NotEqual(t, -1, traitsIdx)
	require.NotContains(t, prompt, "# Workspace Context")
	require.NotEqual(t, -1, timelineIdx)
	require.NotEqual(t, -1, currentTimeIdx)
	require.NotEqual(t, -1, toolInventoryIdx)
	require.NotEqual(t, -1, skillsIdx)
	require.NotEqual(t, -1, persistentIdx)
	require.NotEqual(t, -1, executionPolicyIdx)
	require.NotEqual(t, -1, schemaIdx)
	require.NotEqual(t, -1, frozenStartIdx)
	require.NotEqual(t, -1, frozenEndIdx)
	require.NotEqual(t, -1, semiSection1Idx)
	require.NotEqual(t, -1, semiSection2Idx)
	require.NotEqual(t, -1, timelineOpenSectionIdx)
	require.NotEqual(t, -1, userQueryIdx)
	require.NotContains(t, prompt, "CURRENT_TASK_INPUT")
	require.NotContains(t, prompt, "USER_QUERY")
	require.NotEqual(t, -1, autoCtxIdx)
	require.NotEqual(t, -1, prevUserInputIdx)
	require.NotEqual(t, -1, reactiveDataIdx)
	require.NotEqual(t, -1, injectedMemoryIdx)
	require.NotEqual(t, -1, checkpointIdx)
	require.NotEqual(t, -1, dynamicEndIdx)

	// The static workspace block is retired; workspace state comes only from
	// Timeline Open / AI_WORKSPACE_CONTEXT.
	require.Less(t, traitsIdx, frozenStartIdx)
	require.Less(t, frozenStartIdx, toolInventoryIdx)
	require.Less(t, toolInventoryIdx, frozenEndIdx)
	require.Less(t, frozenEndIdx, semiSection1Idx)
	require.Less(t, semiSection1Idx, skillsIdx)
	require.Less(t, skillsIdx, semiSection2Idx)
	require.Less(t, semiSection2Idx, persistentIdx)
	require.Less(t, executionPolicyIdx, persistentIdx)
	require.Less(t, executionPolicyIdx, schemaIdx)
	require.Less(t, persistentIdx, schemaIdx)
	require.Less(t, schemaIdx, timelineOpenSectionIdx)
	// timelineIdx 是首次出现的 "# Timeline Memory", 此用例下 frozen 段无 timeline
	// 内容 (单 timeline 事件全部落在最末桶), 因此首次出现位置必在 timeline_open 段。
	require.Less(t, timelineOpenSectionIdx, timelineIdx)
	// Pending user input is rendered at its journal position inside Open.
	require.Less(t, timelineIdx, prevUserInputIdx)
	require.Less(t, prevUserInputIdx, userQueryIdx)
	require.Less(t, userQueryIdx, currentTimeIdx)
	require.Less(t, currentTimeIdx, autoCtxIdx)
	require.Less(t, autoCtxIdx, reactiveDataIdx)
	require.Less(t, reactiveDataIdx, injectedMemoryIdx)
	require.Less(t, injectedMemoryIdx, checkpointIdx)
	require.Less(t, checkpointIdx, dynamicEndIdx)
	require.NotContains(t, prompt[:timelineOpenSectionIdx], "[CURRENT TODO CHECKPOINT]")
	require.Contains(t, prompt, "<|PERSISTENT|>")
	require.Contains(t, prompt, "<|OUTPUT_EXAMPLE|>")
	require.Contains(t, prompt, "<|SCHEMA|>")
	require.NotContains(t, prompt, "<|SCHEMA_n123|>")
	require.Equal(t, "section.dynamic.todo_checkpoint", sections[5].Children[len(sections[5].Children)-1].Key)
	require.False(t, sections[5].Children[len(sections[5].Children)-1].Compressible)

	// OUTPUT_EXAMPLE 必须出现在 semi-dynamic 段 (schema 之前, timeline-open 之前),
	// schema 移到 semi-2 末尾后, example 在 schema 之前. 不允许回到 high-static 段.
	// 关键词: OUTPUT_EXAMPLE 段位置断言, high-static 反污染验证
	outputExampleIdx := strings.Index(prompt, "<|OUTPUT_EXAMPLE|>")
	require.NotEqual(t, -1, outputExampleIdx)
	require.Greater(t, schemaIdx, outputExampleIdx)
	require.Less(t, outputExampleIdx, timelineOpenSectionIdx)

	// frozen_block 段子结构: tool_inventory + forge_inventory (本用例 forge 关闭) +
	// timeline_frozen (本用例为空)。filterIncludedPromptSections 会过滤空段,
	// 故实际只剩 tool_inventory 一个 child。
	// 关键词: frozen_block children Name 去前缀
	require.NotEmpty(t, sections[1].Children)
	require.Equal(t, "section.frozen_block.tool_inventory", sections[1].Children[0].Key)
	require.Equal(t, "Tool Inventory", sections[1].Children[0].Label)
	require.Equal(t, aicommon.PromptSectionRoleFrozenBlock, sections[1].Children[0].Role)

	// semi_dynamic_1 段子结构: Environment + skills_context。
	// 关键词: semi_dynamic_1 children, environment, skills_context, Name 去前缀
	require.Len(t, sections[2].Children, 2)
	require.Equal(t, "section.semi_dynamic_1.environment", sections[2].Children[0].Key)
	require.Equal(t, "section.semi_dynamic_1.skills_context", sections[2].Children[1].Key)
	require.Equal(t, aicommon.PromptSectionRoleSemiDynamic1, sections[2].Children[0].Role)

	// semi_dynamic_2 段子结构: execution_policy(inline) + task_instruction + schema + output_example
	// (ExecutionPolicy / TaskInstruction / OutputExample 从 high_static 迁入 semi-dynamic-2,
	// 渲染顺序见 semi_dynamic_section_2.txt)。
	// 关键词: semi_dynamic_2 children, output_example/task_instruction 迁入断言, Name 去前缀
	require.Len(t, sections[3].Children, 3)
	require.Equal(t, "section.semi_dynamic_2.task_instruction", sections[3].Children[0].Key)
	require.Equal(t, "Task Instruction", sections[3].Children[0].Label)
	require.Equal(t, "section.semi_dynamic_2.schema", sections[3].Children[1].Key)
	require.Equal(t, "Schema", sections[3].Children[1].Label)
	require.Equal(t, "section.semi_dynamic_2.output_example", sections[3].Children[2].Key)
	require.Equal(t, "Output Example", sections[3].Children[2].Label)
	require.Equal(t, aicommon.PromptSectionRoleSemiDynamic2, sections[3].Children[0].Role)
	require.Equal(t, aicommon.PromptSectionRoleSemiDynamic2, sections[3].Children[2].Role)

	// timeline_open 段子结构 (P1-C3 段内重排后):
	// User history is part of the Open journal until promotion; there is no
	// separate history child in the volatile section.
	require.Len(t, sections[2].Children, 2)
	require.Equal(t, "section.semi_dynamic_1.environment", sections[2].Children[0].Key)
	require.Equal(t, "section.semi_dynamic_1.skills_context", sections[2].Children[1].Key)
	require.Len(t, sections[4].Children, 1)
	require.Equal(t, "section.timeline_open.timeline_open", sections[4].Children[0].Key)
	require.Equal(t, "Timeline (Open Tail)", sections[4].Children[0].Label)

	require.GreaterOrEqual(t, len(sections[5].Children), 3)
	require.Equal(t, "section.dynamic.current_time", sections[5].Children[0].Key)
	require.Equal(t, "section.dynamic.auto_context", sections[5].Children[1].Key)
	require.Equal(t, "Auto Context", sections[5].Children[1].Label)
	require.Contains(t, sections[5].Children[1].Content, "auto ctx body")
	require.Contains(t, sections[5].Children[1].Content, "loop-owned async execution snapshot")
	require.Contains(t, prompt[currentTimeIdx:dynamicEndIdx], "loop-owned async execution snapshot")
	require.NotContains(t, sections[5].Content, "current user query")
	require.Equal(t, aicommon.PromptSectionRoleDynamic, sections[5].Children[0].Role)

}

// TestPromptManager_RenderLoopSemiDynamic1Section_Order 验证 SEMI-1 段包含
// SkillsContext 与分别展示的工具、用户输入历史、Evidence，
// 也不包含 Schema / Persistent / OutputExample / Tool / Forge。
//
// 关键词: renderLoopSemiDynamic1Section, semi_dynamic_section_1 内容范围, P1.1
func TestPromptManager_RenderLoopSemiDynamic1Section_Order(t *testing.T) {
	react, err := NewTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			rsp := i.NewAIResponse()
			rsp.EmitOutputStream(bytes.NewBufferString(`{"@action":"object","next_action":{"type":"directly_answer","answer_payload":"ok"},"cumulative_summary":"ok","human_readable_thought":"ok"}`))
			rsp.Close()
			return rsp, nil
		}),
	)
	require.NoError(t, err)

	materials := &reactloops.PromptPrefixMaterials{
		ToolInventory:              true,
		ToolsCount:                 2,
		TopToolsCount:              1,
		TopTools:                   []*aitool.Tool{aitool.NewWithoutCallback("tool-a", aitool.WithDescription("tool a desc"))},
		HasMoreTools:               true,
		ForgeInventory:             true,
		AIForgeList:                "* `forge-a`: forge a desc",
		SkillsContext:              "<|SKILLS_CONTEXT_demo|>\nskill body\n<|SKILLS_CONTEXT_END_demo|>",
		PromotedRecentTools:        "<|CACHE_TOOL_CALL_[current-nonce]|>\npromoted cache body\n<|CACHE_TOOL_CALL_END_[current-nonce]|>",
		PromotedUserInputHistory:   "# Session User Input History\nexact user input body",
		SessionEvidenceSemiDynamic: "# Session Evidence\nverified evidence body",
		PromotedReportedRisks:      "## 已上报风险（Reported Risks）\n\nreported finding",
		Schema:                     `{"type":"object","properties":{"@action":{"type":"string"}}}`,
		TaskInstruction:            "follow task rules",
		OutputExample:              "example output",
	}
	rendered, err := react.promptManager.renderLoopSemiDynamic1Section(materials)
	require.NoError(t, err)

	skillsIdx := strings.Index(rendered, "<|SKILLS_CONTEXT_demo|>")
	require.NotEqual(t, -1, skillsIdx)
	promotedIdx := strings.Index(rendered, "<|CACHE_TOOL_CALL_[current-nonce]|>")
	require.NotEqual(t, -1, promotedIdx)
	require.Less(t, skillsIdx, promotedIdx)
	require.Contains(t, rendered, "promoted cache body")
	userInputIdx := strings.Index(rendered, "exact user input body")
	evidenceIdx := strings.Index(rendered, "verified evidence body")
	require.Greater(t, userInputIdx, promotedIdx)
	require.Greater(t, evidenceIdx, userInputIdx)
	require.Greater(t, strings.Index(rendered, "reported finding"), evidenceIdx)
	observation := react.promptManager.buildSemiDynamic1Observation(materials, rendered)
	children := map[string]*aicommon.PromptSectionObservation{}
	for _, child := range observation.Children {
		children[child.Key] = child
	}
	for key, content := range map[string]string{
		"section.semi_dynamic_1.recent_tools":   materials.PromotedRecentTools,
		"section.semi_dynamic_1.user_history":   materials.PromotedUserInputHistory,
		"section.semi_dynamic_1.evidence":       materials.SessionEvidenceSemiDynamic,
		"section.semi_dynamic_1.reported_risks": materials.PromotedReportedRisks,
	} {
		require.Contains(t, children, key)
		require.Equal(t, content, children[key].Content)
	}
	// SEMI-1 段绝对不能含 Schema / Persistent / OutputExample / Tool / Forge.
	require.NotContains(t, rendered, "<|SCHEMA|>")
	require.NotContains(t, rendered, "<|PERSISTENT|>")
	require.NotContains(t, rendered, "<|OUTPUT_EXAMPLE|>")
	require.NotContains(t, rendered, "# Tool Inventory")
	require.NotContains(t, rendered, "# AI Blueprint Inventory")
}

// TestPromptManager_RenderLoopSemiDynamic2Section_Order 验证 SEMI-2 段
// (semi_dynamic_section_2.txt) 渲染顺序为 Persistent -> OutputExample -> Schema,
// 且不含 SkillsContext / CacheToolCall / Tool / Forge.
//
// 关键词: renderLoopSemiDynamic2Section, semi_dynamic_section_2 顺序, P1.1
func TestPromptManager_RenderLoopSemiDynamic2Section_Order(t *testing.T) {
	react, err := NewTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			rsp := i.NewAIResponse()
			rsp.EmitOutputStream(bytes.NewBufferString(`{"@action":"object","next_action":{"type":"directly_answer","answer_payload":"ok"},"cumulative_summary":"ok","human_readable_thought":"ok"}`))
			rsp.Close()
			return rsp, nil
		}),
	)
	require.NoError(t, err)

	rendered, err := react.promptManager.renderLoopSemiDynamic2Section(&reactloops.PromptPrefixMaterials{
		SkillsContext:   "<|SKILLS_CONTEXT_demo|>\nskill body\n<|SKILLS_CONTEXT_END_demo|>",
		Schema:          `{"type":"object","properties":{"@action":{"type":"string"}}}`,
		TaskInstruction: "follow task rules",
		OutputExample:   "example output",
	})
	require.NoError(t, err)

	persistentIdx := strings.Index(rendered, "<|PERSISTENT|>")
	schemaIdx := strings.Index(rendered, "<|SCHEMA|>")
	outputExampleIdx := strings.Index(rendered, "<|OUTPUT_EXAMPLE|>")
	require.NotEqual(t, -1, persistentIdx)
	require.NotEqual(t, -1, schemaIdx)
	require.NotEqual(t, -1, outputExampleIdx)
	require.Less(t, persistentIdx, schemaIdx)
	require.Greater(t, schemaIdx, outputExampleIdx)
	// SEMI-2 段绝对不能含 SkillsContext / CacheToolCall / Tool / Forge.
	require.NotContains(t, rendered, "<|SKILLS_CONTEXT_demo|>")
	require.NotContains(t, rendered, "<|CACHE_TOOL_CALL_[current-nonce]|>")
	require.NotContains(t, rendered, "# Tool Inventory")
	require.NotContains(t, rendered, "# AI Blueprint Inventory")
}

// TestPromptManager_RenderLoopFrozenBlockSection_Order 验证 FrozenBlock 段
// (frozen_block_section.txt) 渲染顺序为 Tool -> Skill -> Forge Inventory ->
// Timeline (Frozen Prefix), 且不包含技能正文/Schema。
//
// 关键词: renderLoopFrozenBlockSection, Tool/Forge/Timeline-frozen 顺序
func TestPromptManager_RenderLoopFrozenBlockSection_Order(t *testing.T) {
	react, err := NewTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			rsp := i.NewAIResponse()
			rsp.EmitOutputStream(bytes.NewBufferString(`{"@action":"object","next_action":{"type":"directly_answer","answer_payload":"ok"},"cumulative_summary":"ok","human_readable_thought":"ok"}`))
			rsp.Close()
			return rsp, nil
		}),
	)
	require.NoError(t, err)

	rendered, err := react.promptManager.renderLoopFrozenBlockSection(&reactloops.PromptPrefixMaterials{
		ToolInventory:  true,
		ToolsCount:     2,
		TopToolsCount:  1,
		TopTools:       []*aitool.Tool{aitool.NewWithoutCallback("tool-a", aitool.WithDescription("tool a desc"))},
		HasMoreTools:   true,
		SkillInventory: "# Skill Inventory\n  - skill-a: skill a desc",
		ForgeInventory: true,
		AIForgeList:    "* `forge-a`: forge a desc",
		TimelineFrozen: "<|TIMELINE_r1t100|>\nfrozen reducer body\n<|TIMELINE_END_r1t100|>",
	})
	require.NoError(t, err)

	toolIdx := strings.Index(rendered, "# Tool Inventory")
	skillIdx := strings.Index(rendered, "# Skill Inventory")
	forgeIdx := strings.Index(rendered, "# AI Blueprint Inventory")
	timelineFrozenIdx := strings.Index(rendered, "# Timeline Memory (Frozen Prefix)")
	require.NotEqual(t, -1, toolIdx)
	require.NotEqual(t, -1, skillIdx)
	require.NotEqual(t, -1, forgeIdx)
	require.NotEqual(t, -1, timelineFrozenIdx)
	require.Less(t, toolIdx, skillIdx)
	require.Less(t, skillIdx, forgeIdx)
	require.Less(t, forgeIdx, timelineFrozenIdx)
	require.NotContains(t, rendered, "<|SKILLS_CONTEXT_")
	require.NotContains(t, rendered, "<|SCHEMA|>")
}

func TestPromptManagerSkillInventorySnapshot(t *testing.T) {
	for _, native := range []bool{false, true} {
		t.Run(strconv.FormatBool(native), func(t *testing.T) {
			vfs := filesys.NewVirtualFs()
			vfs.AddFile("inventory-skill/SKILL.md", "---\nname: inventory-skill\ndescription: Static guide\n---\nSKILL_BODY_ONLY_AFTER_LOAD\nsecond line\n")
			react, err := NewTestReAct(aicommon.WithSkillsFS(vfs))
			require.NoError(t, err)
			loop, err := reactloops.NewReActLoop("skill-inventory-test", react, reactloops.WithFunctionCallMode(native))
			require.NoError(t, err)
			defer loop.Release()
			mgr := loop.GetSkillsContextManager()
			require.NotNil(t, mgr)
			tools := []*aitool.Tool{aitool.NewWithoutCallback("inventory-tool", aitool.WithDescription("tool guide"))}
			input := &reactloops.LoopPromptAssemblyInput{Nonce: "inventory", FunctionCallMode: native}
			base, err := react.promptManager.GetLoopPromptBaseMaterialsForLoop(tools, input.Nonce, loop)
			require.NoError(t, err)
			require.Equal(t, mgr.SkillInventory(), base.SkillInventory)
			before, err := react.promptManager.AssemblePromptPrefix(react.promptManager.NewPromptMaterials(base, input))
			require.NoError(t, err)
			require.Contains(t, before.FrozenBlock, mgr.SkillInventory())
			require.Less(t, strings.Index(before.FrozenBlock, "# Tool Inventory"), strings.Index(before.FrozenBlock, "# Skill Inventory"))
			require.NotContains(t, before.Prompt, "SKILL_BODY_ONLY_AFTER_LOAD")
			require.NotContains(t, before.SemiDynamic1, "SKILLS_CONTEXT")

			var observation *aicommon.PromptSectionObservation
			for _, child := range before.Sections[1].Children {
				if child.Key == "section.frozen_block.skill_inventory" {
					observation = child
				}
			}
			require.NotNil(t, observation)
			require.Equal(t, mgr.SkillInventory(), observation.Content)
			require.Equal(t, aicommon.PromptSectionRoleFrozenBlock, observation.Role)

			added, err := mgr.LoadForcedSkill("inventory-skill")
			require.NoError(t, err)
			require.True(t, added)
			require.NoError(t, mgr.ChangeViewOffset("inventory-skill", "SKILL.md", 2))
			later := filesys.NewVirtualFs()
			later.AddFile("later-skill/SKILL.md", "---\nname: later-skill\ndescription: Added later\n---\nLATER_BODY")
			require.NoError(t, aicommon.WithSkillsFS(later)(react.config))

			afterBase, err := react.promptManager.GetLoopPromptBaseMaterialsForLoop(tools, input.Nonce, loop)
			require.NoError(t, err)
			after, err := react.promptManager.AssemblePromptPrefix(react.promptManager.NewPromptMaterials(afterBase, input))
			require.NoError(t, err)
			require.Equal(t, before.FrozenBlock, after.FrozenBlock)
			require.Contains(t, after.TimelineOpen, "SKILL_BODY_ONLY_AFTER_LOAD")
			require.NotContains(t, after.FrozenBlock, "later-skill")
			require.NotContains(t, after.SemiDynamic1, "SKILLS_CONTEXT", "loading must not bypass the freeze boundary")

			lightInput := *input
			lightInput.Lightweight = true
			lightBase, _ := react.promptManager.projectLightweightLoopMaterials(afterBase, &lightInput)
			require.Equal(t, afterBase.SkillInventory, lightBase.SkillInventory)
		})
	}
}

func TestPromptManagerSkillInventoryAbsentWithoutManager(t *testing.T) {
	react, err := NewTestReAct()
	require.NoError(t, err)
	loop, err := reactloops.NewReActLoop("no-skill-inventory-test", react)
	require.NoError(t, err)
	defer loop.Release()
	require.Nil(t, loop.GetSkillsContextManager())
	for _, candidate := range []*reactloops.ReActLoop{nil, loop} {
		base, err := react.promptManager.GetLoopPromptBaseMaterialsForLoop(nil, "no-inventory", candidate)
		require.NoError(t, err)
		require.Empty(t, base.SkillInventory)
		prefix, err := react.promptManager.AssemblePromptPrefix(react.promptManager.NewPromptMaterials(base, nil))
		require.NoError(t, err)
		require.NotContains(t, prefix.Prompt, "# Skill Inventory")
		for _, child := range prefix.Sections[1].Children {
			require.NotEqual(t, "section.frozen_block.skill_inventory", child.Key)
		}
	}
}

// TestPromptManager_AssemblePromptPrefix 验证 5 段 prefix 输出 (high_static +
// frozen_block + semi_dynamic_1 + semi_dynamic_2 + timeline_open), 且 Prompt
// 字段拼接顺序正确。
//
// 关键词: AssemblePromptPrefix, 5 段, 按稳定性分层, P1.1
func TestPromptManager_AssemblePromptPrefix(t *testing.T) {
	react, err := NewTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			rsp := i.NewAIResponse()
			rsp.EmitOutputStream(bytes.NewBufferString(`{"@action":"object","next_action":{"type":"directly_answer","answer_payload":"ok"},"cumulative_summary":"ok","human_readable_thought":"ok"}`))
			rsp.Close()
			return rsp, nil
		}),
	)
	require.NoError(t, err)

	tool := aitool.NewWithoutCallback("tool-a", aitool.WithDescription("tool a desc"))
	base, err := react.promptManager.GetLoopPromptBaseMaterials([]*aitool.Tool{tool}, "pfx123")
	require.NoError(t, err)

	prefix, err := react.promptManager.AssemblePromptPrefix(
		react.promptManager.NewPromptMaterials(base, &reactloops.LoopPromptAssemblyInput{
			Nonce:           "pfx123",
			TaskInstruction: "follow task rules",
			OutputExample:   "example output",
			Schema:          `{"type":"object","properties":{"@action":{"type":"string"}}}`,
		}),
	)
	require.NoError(t, err)
	require.NotNil(t, prefix)
	require.Len(t, prefix.Sections, 5)
	require.Contains(t, prefix.Prompt, "<|TRAITS|>")
	require.Contains(t, prefix.Prompt, "<|SCHEMA|>")
	require.NotContains(t, prefix.Prompt, "Test Static Context")
	require.NotContains(t, prefix.Prompt, "Test Static Guidance")
	require.Equal(t, "section.high_static", prefix.Sections[0].Key)
	require.Equal(t, "section.frozen_block", prefix.Sections[1].Key)
	require.Equal(t, "section.semi_dynamic_1", prefix.Sections[2].Key)
	require.Equal(t, "section.semi_dynamic_2", prefix.Sections[3].Key)
	require.Equal(t, "section.timeline_open", prefix.Sections[4].Key)
}

func TestMCPPromptPrefixIsRequestLocal(t *testing.T) {
	pm := &PromptManager{}
	m := &aicommon.PromptMaterials{FunctionCallMode: true, TaskInstruction: "task-specific instruction", ExecutionPolicy: "session policy"}
	before, err := pm.AssemblePromptPrefix(m)
	require.NoError(t, err)
	short, err := pm.assemblePromptPrefix(m, true)
	require.NoError(t, err)
	require.Less(t, len(short.HighStatic), len(before.HighStatic))
	require.Contains(t, short.HighStatic, "MCP")
	require.Contains(t, short.Prompt, m.TaskInstruction)
	require.Contains(t, short.Prompt, m.ExecutionPolicy)
	require.Equal(t, strings.TrimSpace(short.HighStatic), short.Sections[0].Children[0].Content)
	after, err := pm.AssemblePromptPrefix(m)
	require.NoError(t, err)
	require.Equal(t, before.Prompt, after.Prompt)
}

func TestPromptManager_AssemblePromptPrefix_FrozenPartitionsInFrozenBlock(t *testing.T) {
	react, err := NewTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			rsp := i.NewAIResponse()
			rsp.EmitOutputStream(bytes.NewBufferString(`{"@action":"object","next_action":{"type":"directly_answer","answer_payload":"ok"},"cumulative_summary":"ok","human_readable_thought":"ok"}`))
			rsp.Close()
			return rsp, nil
		}),
	)
	require.NoError(t, err)

	context, ok := aicommon.NewFrozenBlockPartition("test_static_context", "Test Static Context", "## Context\n- stable", 100)
	require.True(t, ok)
	guidance, ok := aicommon.NewFrozenBlockPartition("test_static_guidance", "Test Static Guidance", "## Guidance\n- stable", 110)
	require.True(t, ok)

	prefix, err := react.promptManager.AssemblePromptPrefix(&aicommon.PromptMaterials{
		FrozenPartitions: []aicommon.FrozenBlockPartition{guidance, context},
	})
	require.NoError(t, err)
	require.Contains(t, prefix.FrozenBlock, "# Test Static Context")
	require.Contains(t, prefix.FrozenBlock, "# Test Static Guidance")
	require.Less(t, strings.Index(prefix.FrozenBlock, "# Test Static Context"), strings.Index(prefix.FrozenBlock, "# Test Static Guidance"))
	require.Contains(t, prefix.FrozenBlock, "<|FROZEN_PARTITION_test_static_context_"+context.Nonce+"|>")
	require.Contains(t, prefix.FrozenBlock, "<|FROZEN_PARTITION_END_test_static_guidance_"+guidance.Nonce+"|>")

	frozen := prefix.Sections[1]
	require.Equal(t, "section.frozen_block", frozen.Key)
	var keys []string
	for _, child := range frozen.Children {
		keys = append(keys, child.Key)
	}
	require.Contains(t, keys, "section.frozen_block.partition.test_static_context")
	require.Contains(t, keys, "section.frozen_block.partition.test_static_guidance")
}

func TestPromptManager_NewPromptMaterials_ConfigFrozenPartitionProducer(t *testing.T) {
	produced, ok := aicommon.NewFrozenBlockPartition("test_static_context", "Test Static Context", "## Context\n- from config", 100)
	require.True(t, ok)
	producer := aicommon.NewFrozenBlockPartitionProducer(produced)
	react, err := NewTestReAct(
		aicommon.WithFrozenBlockPartitionProducer(producer),
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			rsp := i.NewAIResponse()
			rsp.Close()
			return rsp, nil
		}),
	)
	require.NoError(t, err)

	materials := react.promptManager.NewPromptMaterials(&reactloops.LoopPromptBaseMaterials{
		PromptFrozenOpenMaterials: aicommon.BuildPromptFrozenOpenMaterials(react.config),
	}, nil)
	require.Len(t, materials.FrozenPartitions, 1)
	require.Equal(t, "test_static_context", materials.FrozenPartitions[0].ID)
	require.Equal(t, produced.Content, materials.FrozenPartitions[0].Content)
}

// TestPromptManager_AssembleLoopPrompt_HijackFiveSegment 验证 aireact 主路径
// 产出的 prompt (SYSTEM + FROZEN + SEMI-1 + SEMI-2 + OPEN + DYNAMIC, 三 cache
// 边界齐全) 经 aiprojection.ProjectAndObserve 后被 hijacker 切成 5 段:
//   - system: 含 AI_CACHE_SYSTEM_high-static 包装, 主动 cc
//   - user1: 含 AI_CACHE_FROZEN_semi-dynamic 完整闭合块 (Tool/Forge/Timeline-frozen),
//     字节边界稳定, 主动 cc
//   - user2: 含 AI_CACHE_SEMI_semi 完整闭合块 (PROMPT_SECTION_semi-dynamic-1 +
//     Skills + CacheToolCall), 字节边界稳定, *不* 打 cc (string content)
//   - user3: 含 AI_CACHE_SEMI2_semi 完整闭合块 (PROMPT_SECTION_semi-dynamic-2 +
//     ExecutionPolicy + TaskInstruction + OutputExample + Schema), 字节边界稳定, 主动 cc
//   - user4: 含 PROMPT_SECTION_timeline-open + Dynamic 段, 不打 cc
//
// 这是 P1.1 三 cache 边界的核心收益: dashscope 同时命中 system 短前缀、
// system+frozen 长前缀、system+frozen+semi-1+semi-2 最长前缀三档候选, semi-1
// 不打 cc 但前缀仍跨过其字节序列直达 semi-2 cc 锚点 (合并 prefix cache).
//
// 关键词: aicache hijack 5 段, AI_CACHE_FROZEN + AI_CACHE_SEMI + AI_CACHE_SEMI2
//
//	三边界, 三 cc 主路径, P1.1 拆 semi
func TestPromptManager_AssembleLoopPrompt_HijackFiveSegment(t *testing.T) {
	// P2.1 阈值合并默认 1024 byte 会把本测试的短 fixture (Tool Inventory 仅
	// 一个 tool, 总字节数 << 1KB) 合并降级到 2 段, 与本测试断言的 5 段 happy
	// path 不符. 显式关闭阈值合并以验证字节边界结构.
	// 关键词: P2.1 阈值合并跨包关闭, aicache test helper, 5 段结构验证
	restore := aiprojection.SetMinCachableUserSegmentBytesForTest(0)
	defer restore()

	react, err := NewTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			rsp := i.NewAIResponse()
			rsp.EmitOutputStream(bytes.NewBufferString(`{"@action":"object","next_action":{"type":"directly_answer","answer_payload":"ok"},"cumulative_summary":"ok","human_readable_thought":"ok"}`))
			rsp.Close()
			return rsp, nil
		}),
	)
	require.NoError(t, err)
	freezePromptTestSkill(t, react, "loaded skill")

	tool := aitool.NewWithoutCallback("tool-a", aitool.WithDescription("tool a desc"))
	react.AddToTimeline("test", "timeline content")
	_, err = react.config.AppendUserInputHistory("user query body", time.Now())
	require.NoError(t, err)

	result, err := react.promptManager.AssembleLoopPrompt([]*aitool.Tool{tool}, &reactloops.LoopPromptAssemblyInput{
		Nonce:           "hj01",
		TaskInstruction: "follow task rules",
		OutputExample:   "example output",
		Schema:          `{"type":"object","properties":{"@action":{"type":"string"}}}`,
	})
	require.NoError(t, err)

	hijack := aiprojection.ProjectAndObserve("test-model", result.Prompt)
	require.NotNil(t, hijack, "loop prompt with high-static + frozen + semi-1 + semi-2 blocks should be hijacked")
	require.True(t, hijack.IsHijacked)
	require.Len(t, hijack.Messages, 5, "expect 5-segment hijack (system + user1 + user2 + user3 + user4)")

	systemMsg := hijack.Messages[0]
	require.Equal(t, "system", systemMsg.Role)
	systemContent := chatDetailContentString(systemMsg)
	require.Contains(t, systemContent, "<|AI_CACHE_SYSTEM_high-static|>")
	require.Contains(t, systemContent, "<|AI_CACHE_SYSTEM_END_high-static|>")
	// system 主动打 ephemeral cc -> Content 类型为 []*ChatContent.
	requireMessageHasNoCacheControl(t, systemMsg, "system")

	user1 := hijack.Messages[1]
	require.Equal(t, "user", user1.Role)
	user1Content := chatDetailContentString(user1)
	require.Contains(t, user1Content, "<|AI_CACHE_FROZEN_semi-dynamic|>")
	require.Contains(t, user1Content, "<|AI_CACHE_FROZEN_END_semi-dynamic|>")
	require.Contains(t, user1Content, "# Tool Inventory")
	require.True(t, strings.HasSuffix(strings.TrimSpace(user1Content), "<|AI_CACHE_FROZEN_END_semi-dynamic|>"),
		"user1 should end at frozen boundary END tag, got: %q", user1Content)
	requireMessageHasNoCacheControl(t, user1, "user1 frozen")

	user2 := hijack.Messages[2]
	require.Equal(t, "user", user2.Role)
	user2Content := chatDetailContentString(user2)
	require.Contains(t, user2Content, "<|AI_CACHE_SEMI_semi|>",
		"user2 must contain AI_CACHE_SEMI START tag")
	require.Contains(t, user2Content, "<|AI_CACHE_SEMI_END_semi|>",
		"user2 must contain AI_CACHE_SEMI END tag")
	require.Contains(t, user2Content, "<|PROMPT_SECTION_semi-dynamic-1|>",
		"user2 must contain inner PROMPT_SECTION_semi-dynamic-1 wrapper")
	require.Contains(t, user2Content, "<|SKILLS_CONTEXT_",
		"user2 must contain SkillsContext")
	require.True(t, strings.HasSuffix(strings.TrimSpace(user2Content), "<|AI_CACHE_SEMI_END_semi|>"),
		"user2 should end at semi-1 boundary END tag, got: %q", user2Content)
	require.NotContains(t, user2Content, "<|SCHEMA|>",
		"user2 (semi-1) must NOT contain Schema (belongs to semi-2)")
	require.NotContains(t, user2Content, "<|PERSISTENT|>",
		"user2 (semi-1) must NOT contain Persistent (belongs to semi-2)")
	require.NotContains(t, user2Content, "<|PROMPT_SECTION_timeline-open|>",
		"user2 must NOT contain timeline-open section (belongs to user4)")
	// user2 (semi-1) 物理上不打 cc, Content 类型应为 string.
	requireMessageHasNoCacheControl(t, user2, "user2 semi-1")

	user3 := hijack.Messages[3]
	require.Equal(t, "user", user3.Role)
	user3Content := chatDetailContentString(user3)
	require.Contains(t, user3Content, "<|AI_CACHE_SEMI2_semi|>",
		"user3 must contain AI_CACHE_SEMI2 START tag")
	require.Contains(t, user3Content, "<|AI_CACHE_SEMI2_END_semi|>",
		"user3 must contain AI_CACHE_SEMI2 END tag")
	require.Contains(t, user3Content, "<|PROMPT_SECTION_semi-dynamic-2|>",
		"user3 must contain inner PROMPT_SECTION_semi-dynamic-2 wrapper")
	require.Contains(t, user3Content, "<|SCHEMA|>",
		"user3 must contain Schema")
	require.True(t, strings.HasSuffix(strings.TrimSpace(user3Content), "<|AI_CACHE_SEMI2_END_semi|>"),
		"user3 should end at semi-2 boundary END tag, got: %q", user3Content)
	require.NotContains(t, user3Content, "<|PROMPT_SECTION_timeline-open|>",
		"user3 must NOT contain timeline-open section (belongs to user4)")
	require.NotContains(t, user3Content, "user query body")
	requireMessageHasNoCacheControl(t, user3, "user3 semi-2")

	user4 := hijack.Messages[4]
	require.Equal(t, "user", user4.Role)
	user4Content := chatDetailContentString(user4)
	require.Contains(t, user4Content, "<|PROMPT_SECTION_timeline-open|>")
	require.Contains(t, user4Content, "user query body")
	require.NotContains(t, user4Content, "USER_QUERY")
	require.NotContains(t, user4Content, "<|AI_CACHE_FROZEN_semi-dynamic|>",
		"user4 must NOT contain frozen START tag")
	require.NotContains(t, user4Content, "<|AI_CACHE_SEMI_semi|>",
		"user4 must NOT contain semi-1 START tag")
	require.NotContains(t, user4Content, "<|AI_CACHE_SEMI2_semi|>",
		"user4 must NOT contain semi-2 START tag")
	requireMessageHasNoCacheControl(t, user4, "user4 open+dynamic")
}

func TestPromptManager_AssembleLoopPrompt_DoesNotRenderSessionArtifacts(t *testing.T) {
	restore := aiprojection.SetMinCachableUserSegmentBytesForTest(0)
	defer restore()

	workDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(workDir, "task_1-1_done"), 0755))
	donePath := filepath.Join(workDir, "task_1-1_done", "result.txt")
	require.NoError(t, os.WriteFile(donePath, []byte("done"), 0644))
	oldArtifactTime := time.Unix(946684800, 0)
	require.NoError(t, os.Chtimes(donePath, oldArtifactTime, oldArtifactTime))
	require.NoError(t, os.MkdirAll(filepath.Join(workDir, "task_1-2_open"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(workDir, "task_1-2_open", "result.txt"), []byte("open"), 0644))

	react, err := NewTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			rsp := i.NewAIResponse()
			rsp.EmitOutputStream(bytes.NewBufferString(`{"@action":"object","next_action":{"type":"directly_answer","answer_payload":"ok"},"cumulative_summary":"ok","human_readable_thought":"ok"}`))
			rsp.Close()
			return rsp, nil
		}),
	)
	require.NoError(t, err)
	react.config.Workdir = workDir
	react.config.GetTimeline().PushText(1, "timeline anchor")

	tool := aitool.NewWithoutCallback("tool-a", aitool.WithDescription("tool a desc"))
	result, err := react.promptManager.AssembleLoopPrompt([]*aitool.Tool{tool}, &reactloops.LoopPromptAssemblyInput{
		Nonce:           "artifacts01",
		TaskInstruction: "follow task rules",
		OutputExample:   "example output",
		Schema:          `{"type":"object","properties":{"@action":{"type":"string"}}}`,
	})
	require.NoError(t, err)

	hijack := aiprojection.ProjectAndObserve("test-model", result.Prompt)
	require.NotNil(t, hijack)
	require.True(t, hijack.IsHijacked)
	require.Len(t, hijack.Messages, 5)

	user1Content := chatDetailContentString(hijack.Messages[1])
	require.Contains(t, user1Content, "<|AI_CACHE_FROZEN_semi-dynamic|>")
	require.NotContains(t, user1Content, "# Session Artifacts")
	require.NotContains(t, user1Content, "task_1-1_done")
	require.NotContains(t, user1Content, "task_1-2_open")

	user4Content := chatDetailContentString(hijack.Messages[4])
	require.Contains(t, user4Content, "<|PROMPT_SECTION_timeline-open|>")
	require.NotContains(t, user4Content, "# Session Artifacts")
	require.NotContains(t, user4Content, "task_1-2_open")
	require.NotContains(t, user4Content, "task_1-1_done")
}

func TestPromptManager_AssembleLoopPrompt_EmptySemiDynamic1StillKeepsWrapper(t *testing.T) {
	restore := aiprojection.SetMinCachableUserSegmentBytesForTest(0)
	defer restore()

	react, err := NewTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			rsp := i.NewAIResponse()
			rsp.EmitOutputStream(bytes.NewBufferString(`{"@action":"object","next_action":{"type":"directly_answer","answer_payload":"ok"},"cumulative_summary":"ok","human_readable_thought":"ok"}`))
			rsp.Close()
			return rsp, nil
		}),
	)
	require.NoError(t, err)

	result, err := react.promptManager.AssembleLoopPrompt(nil, &reactloops.LoopPromptAssemblyInput{
		Nonce:           "emptysemi1",
		TaskInstruction: "follow task rules",
		OutputExample:   "example output",
		Schema:          `{"type":"object","properties":{"@action":{"type":"string"}}}`,
	})
	require.NoError(t, err)

	require.Contains(t, result.Prompt, aiprojection.CreateTemplate("<|AI_CACHE_SEMI_semi|>"))
	require.Contains(t, result.Prompt, aiprojection.CreateTemplate("<|AI_CACHE_SEMI_END_semi|>"))
	require.Contains(t, result.Prompt, aiprojection.CreateTemplate("<|PROMPT_SECTION_semi-dynamic-1|>"))
	require.Contains(t, result.Prompt, aiprojection.CreateTemplate("<|PROMPT_SECTION_END_semi-dynamic-1|>"))

	split := aiprojection.Split(result.Prompt)
	require.NotNil(t, split)
	sectionsBySection := make(map[string]int)
	for _, c := range split.Chunks {
		sectionsBySection[c.Section]++
	}
	require.Equal(t, 1, sectionsBySection[aiprojection.SectionSemiDynamic1])
	require.Zero(t, sectionsBySection[aiprojection.SectionRaw])
}

// requireMessageHasCacheControl 断言 ChatDetail 主动打了 ephemeral cc:
// hijacker 用 wrapTextWithEphemeralCC 把 cc 段挂在 []*ChatContent 上, 字段
// CacheControl 形如 map[string]any{"type": "ephemeral"}; 没有 cc 的消息 Content
// 是 string. 测试通过类型判别校验路由结果.
//
// 关键词: hijack 测试 helper, ephemeral cache_control 类型断言
func requireMessageHasCacheControl(t *testing.T, detail aispec.ChatDetail, label string) {
	t.Helper()
	parts, ok := detail.Content.([]*aispec.ChatContent)
	require.True(t, ok, "%s should have []*ChatContent (cc-wrapped) Content, got %T", label, detail.Content)
	require.NotEmpty(t, parts, "%s ChatContent slice should not be empty", label)
	hasCC := false
	for _, p := range parts {
		if p == nil {
			continue
		}
		if p.CacheControl == nil {
			continue
		}
		ccMap, ok := p.CacheControl.(map[string]any)
		if !ok {
			continue
		}
		if ccMap["type"] == "ephemeral" {
			hasCC = true
			break
		}
	}
	require.True(t, hasCC, "%s should have at least one ChatContent part with ephemeral cache_control", label)
}

// requireMessageHasNoCacheControl 断言 ChatDetail 没有打 cc:
// hijacker 用 aispec.NewUserChatDetail 直接给 string Content, 不带 cc.
// 测试通过类型判别校验路由结果.
//
// 关键词: hijack 测试 helper, no cache_control 类型断言
func requireMessageHasNoCacheControl(t *testing.T, detail aispec.ChatDetail, label string) {
	t.Helper()
	switch v := detail.Content.(type) {
	case string:
		// 裸 string content, 物理上不可能携带 cc, 通过.
	case []*aispec.ChatContent:
		for _, p := range v {
			if p == nil {
				continue
			}
			require.Nil(t, p.CacheControl, "%s ChatContent must not carry CacheControl", label)
		}
	default:
		require.Failf(t, "unexpected ChatDetail.Content type", "%s: got %T", label, detail.Content)
	}
}

// TestPromptManager_AssembleLoopPrompt_SemiSegmentByteStableAcrossTurns 验证
// 在 turn nonce 不同的两次 AssembleLoopPrompt 调用中, semi-dynamic-1 与
// semi-dynamic-2 段都跨 turn 字节稳定。Schema / Persistent /
// OutputExample 也不依赖 turn nonce.
//
// 这是 P1.1 三 cache 边界生效的前提: hijacker 切到 user2 (semi-1) 与 user3
// (semi-2) 的字节流必须跨 turn 一致, 才能命中 dashscope prefix cache.
//
// 关键词: TestPromptManager, semi-dynamic-1/2 字节稳定, 跨 turn 一致, P1.1 cache 命中
func TestPromptManager_AssembleLoopPrompt_SemiSegmentByteStableAcrossTurns(t *testing.T) {
	react, err := NewTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			rsp := i.NewAIResponse()
			rsp.EmitOutputStream(bytes.NewBufferString(`{"@action":"object","next_action":{"type":"directly_answer","answer_payload":"ok"},"cumulative_summary":"ok","human_readable_thought":"ok"}`))
			rsp.Close()
			return rsp, nil
		}),
	)
	require.NoError(t, err)
	freezePromptTestSkill(t, react, "skill")

	tool := aitool.NewWithoutCallback("tool-a", aitool.WithDescription("tool a desc"))

	mk := func(turnNonce string, userQuery string) string {
		_, err := react.config.AppendUserInputHistory(userQuery, time.Now())
		require.NoError(t, err)
		result, err := react.promptManager.AssembleLoopPrompt([]*aitool.Tool{tool}, &reactloops.LoopPromptAssemblyInput{
			Nonce:           turnNonce,
			TaskInstruction: "task rules",
			Schema:          `{"type":"object"}`,
		})
		require.NoError(t, err)
		return result.Prompt
	}

	prompt1 := mk("nonce_round1", "first query")
	prompt2 := mk("nonce_round2_completely_different", "second very different query")

	extractSegment := func(t *testing.T, p, startTag, endTag string) string {
		t.Helper()
		startIdx := strings.Index(p, startTag)
		require.NotEqual(t, -1, startIdx, "must contain %s", startTag)
		endIdx := strings.Index(p, endTag)
		require.NotEqual(t, -1, endIdx, "must contain %s", endTag)
		return p[startIdx : endIdx+len(endTag)]
	}

	// SEMI-1 段跨 turn 字节稳定, 且不再包含随最近工具集合变化的 CacheToolCall.
	semi1Round1 := extractSegment(t, prompt1, aiprojection.CreateTemplate("<|AI_CACHE_SEMI_semi|>"), aiprojection.CreateTemplate("<|AI_CACHE_SEMI_END_semi|>"))
	semi1Round2 := extractSegment(t, prompt2, aiprojection.CreateTemplate("<|AI_CACHE_SEMI_semi|>"), aiprojection.CreateTemplate("<|AI_CACHE_SEMI_END_semi|>"))
	require.Equal(t, semi1Round1, semi1Round2,
		"semi-dynamic-1 segment must be byte-stable across different turn nonces (P1.1 cache prerequisite)")
	require.NotContains(t, semi1Round1, "nonce_round1",
		"semi-1 segment must NOT contain turn nonce (would break byte stability)")
	require.NotContains(t, semi1Round1, "nonce_round2_completely_different")
	require.NotContains(t, semi1Round1, "CACHE_TOOL_CALL",
		"recent tool routing must stay after the final cache boundary")

	// SEMI-2 段跨 turn 字节稳定 (ExecutionPolicy + Persistent + OutputExample + Schema, 无 turn nonce).
	semi2Round1 := extractSegment(t, prompt1, aiprojection.CreateTemplate("<|AI_CACHE_SEMI2_semi|>"), aiprojection.CreateTemplate("<|AI_CACHE_SEMI2_END_semi|>"))
	semi2Round2 := extractSegment(t, prompt2, aiprojection.CreateTemplate("<|AI_CACHE_SEMI2_semi|>"), aiprojection.CreateTemplate("<|AI_CACHE_SEMI2_END_semi|>"))
	require.Equal(t, semi2Round1, semi2Round2,
		"semi-dynamic-2 segment must be byte-stable across different turn nonces (P1.1 cache prerequisite)")
	require.NotContains(t, semi2Round1, "nonce_round1",
		"semi-2 segment must NOT contain turn nonce (would break byte stability)")
	require.NotContains(t, semi2Round1, "nonce_round2_completely_different")
}

// chatDetailContentString 把 ChatDetail.Content (string 或 []*ChatContent)
// 拼成纯文本, 仅供测试断言使用。
//
// 关键词: ChatDetail content 兼容, hijack 测试 helper
func chatDetailContentString(detail aispec.ChatDetail) string {
	switch v := detail.Content.(type) {
	case string:
		return v
	case []*aispec.ChatContent:
		var sb strings.Builder
		for _, c := range v {
			if c == nil {
				continue
			}
			sb.WriteString(c.Text)
		}
		return sb.String()
	default:
		return ""
	}
}

// TestPromptManager_AssembleLoopPrompt_AicacheSplitClassification 验证 aireact
// 新"按稳定性分层"路径产出的 prompt 经 aiprojection.Split 后:
//   - high-static / semi-dynamic-1 / semi-dynamic-2 / timeline-open / dynamic
//     各自被识别 (P1.1 拆 semi)
//   - 老 SectionSemiDynamic 不再出现 (新路径已拆成 semi-dynamic-1 + semi-dynamic-2)
//   - timeline-open 段独立计入 SectionTimelineOpen, 不与老 SectionTimeline 混淆
//
// 关键词: AssembleLoopPrompt aicache split, 6 段切片, SectionSemiDynamic1/2 识别,
//
//	SectionTimelineOpen 识别, P1.1
func TestPromptManager_AssembleLoopPrompt_AicacheSplitClassification(t *testing.T) {
	react, err := NewTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			rsp := i.NewAIResponse()
			rsp.EmitOutputStream(bytes.NewBufferString(`{"@action":"object","next_action":{"type":"directly_answer","answer_payload":"ok"},"cumulative_summary":"ok","human_readable_thought":"ok"}`))
			rsp.Close()
			return rsp, nil
		}),
	)
	require.NoError(t, err)
	freezePromptTestSkill(t, react, "loaded skill")

	tool := aitool.NewWithoutCallback("tool-a", aitool.WithDescription("tool a desc"))
	react.AddToTimeline("test", "timeline content")

	result, err := react.promptManager.AssembleLoopPrompt([]*aitool.Tool{tool}, &reactloops.LoopPromptAssemblyInput{
		Nonce:           "cls01",
		TaskInstruction: "follow task rules",
		OutputExample:   "example output",
		Schema:          `{"type":"object","properties":{"@action":{"type":"string"}}}`,
	})
	require.NoError(t, err)
	require.NotEmpty(t, result.Prompt)

	split := aiprojection.Split(result.Prompt)
	require.NotNil(t, split)
	require.NotEmpty(t, split.Chunks)

	sectionsBySection := make(map[string]int)
	for _, c := range split.Chunks {
		sectionsBySection[c.Section]++
	}
	require.Equal(t, 1, sectionsBySection[aiprojection.SectionHighStatic],
		"expect exactly one high-static chunk, got: %v", sectionsBySection)
	require.Equal(t, 1, sectionsBySection[aiprojection.SectionSemiDynamic1],
		"expect exactly one semi-dynamic-1 chunk (P1.1 split), got: %v", sectionsBySection)
	require.Equal(t, 1, sectionsBySection[aiprojection.SectionSemiDynamic2],
		"expect exactly one semi-dynamic-2 chunk (P1.1 split), got: %v", sectionsBySection)
	require.Equal(t, 1, sectionsBySection[aiprojection.SectionTimelineOpen],
		"expect exactly one timeline-open chunk, got: %v", sectionsBySection)
	require.Equal(t, 1, sectionsBySection[aiprojection.SectionDynamic],
		"expect exactly one dynamic chunk, got: %v", sectionsBySection)
	// P1.1 后老 SectionSemiDynamic / SectionTimeline 段名都不应再出现.
	require.Zero(t, sectionsBySection[aiprojection.SectionSemiDynamic],
		"new path should not emit legacy semi-dynamic section after P1.1 split, got: %v", sectionsBySection)
	require.Zero(t, sectionsBySection[aiprojection.SectionTimeline],
		"new path should not emit legacy timeline section, got: %v", sectionsBySection)
}

// TestPromptManager_HighStaticSection_TokenBudget 校验 high-static 段渲染后
// token 数 >= 1500. 该阈值来自 dashscope / qwen 系列实测的"显式 prefix cache
// 创建最小窗口", 高静态段 < 1500 token 容易被上游直接放弃缓存, 让 high-static
// 这一对 chunk hash 即便稳定也无法转化为真实计费节省。
//
// 高静态段的最小尺寸必须达到缓存窗口，不依赖当前任务材料。
//
// 关键词: high-static token budget, dashscope cache 最小窗口, 1500 阈值,
//
//	TestPromptManager_HighStaticSection_TokenBudget
func TestPromptManager_HighStaticSection_TokenBudget(t *testing.T) {
	react, err := NewTestReAct(
		aicommon.WithAICallback(func(i aicommon.AICallerConfigIf, r *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			rsp := i.NewAIResponse()
			rsp.EmitOutputStream(bytes.NewBufferString(`{"@action":"object","next_action":{"type":"directly_answer","answer_payload":"ok"},"cumulative_summary":"ok","human_readable_thought":"ok"}`))
			rsp.Close()
			return rsp, nil
		}),
	)
	require.NoError(t, err)

	rendered := react.promptManager.renderHighStaticPreamble(&reactloops.PromptPrefixMaterials{})
	require.NotEmpty(t, rendered)

	tokenCount := ytoken.CalcTokenCount(rendered)
	require.GreaterOrEqual(t, tokenCount, 1500,
		"high-static section must keep >= 1500 tokens to survive dashscope prefix cache window; got %d tokens (%d bytes)",
		tokenCount, len(rendered))
}

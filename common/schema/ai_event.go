package schema

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/samber/lo"

	"github.com/yaklang/yaklang/common/jsonextractor"
	"github.com/yaklang/yaklang/common/jsonpath"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

const (
	AI_CONTEN_MAIN_TEXT  = "text"
	AI_CONTENT_MAIN_CODE = "code"
	AI_CONTENT_LOG       = "log"
)

const (
	AI_CONTEN_SUB_PLAIN     = "plain"
	AI_CONTENT_SUB_MARKDOWN = "markdown"
)

type EventType string

var eventTypeNotSaveBlackList = []EventType{
	EVENT_TYPE_CONSUMPTION,
	EVENT_TYPE_PONG,
	EVENT_TYPE_PRESSURE,
	EVENT_TYPE_AI_FIRST_BYTE_COST_MS,
	EVENT_TYPE_AI_TOTAL_COST_MS,
	EVENT_TYPE_AI_CALL_SUMMARY,
	EVENT_TYPE_MEMORY_SEARCH_QUICKLY,
	EVENT_TYPE_MEMORY_SEARCH_SPECIFIC,
	EVENT_TYPE_MEMORY_BUILD,
	EVENT_TYPE_MEMORY_SAVE,
	EVENT_TYPE_MEMORY_ADD_CONTEXT,
	EVENT_TYPE_MEMORY_REMOVE_CONTEXT,
	EVENT_TYPE_MEMORY_CONTEXT,
	EVENT_TYPE_AGENT_POLICY_SNAPSHOT,
	// file edit events are live sidebar signals; the bounded stats are persisted
	// in the session snapshot document instead of the event table.
	EVENT_TYPE_FILE_EDIT,
	// 价值评估结果只回吐前端展示, 不落本地数据库
	EVENT_TYPE_VALUE_FEEDBACK,
}

var structuredNodeIDNotSaveBlackList = []string{
	"status",
	// 关键词: structured system 不保存默认行为, pop_task / push_task 特例保存
	// 之前 commit 把 "system" 从黑名单中移除并新增了 pop_task / push_task
	// 特例分支, 但忘了恢复"默认不保存"语义, 导致所有 NodeId == "system" 的
	// STRUCTURED 事件全部被持久化, 与 TestAiOutputEvent_ShouldSave 中
	// "structured_system_should_not_save" 的期望相悖. 把 "system" 加回黑名单
	// 后, saveAllowedByNodeID 中 pop_task / push_task 早返路径仍然保留特例
	// 保存; 其余 system 节点回归默认不保存.
	"system",
	"react_task_cancelled",
	"react_task_enqueue",
	"react_task_cleared",
	"react_task_status_changed",
	"react_task_created",
	"session_title",
}

const (
	AI_REACT_LOOP_ACTION_REQUIRE_TOOL              = "require_tool"
	AI_REACT_LOOP_ACTION_SEARCH_CAPABILITIES       = "search_capabilities"
	AI_REACT_LOOP_ACTION_ASK_FOR_CLARIFICATION     = "ask_for_clarification"
	AI_REACT_LOOP_ACTION_DIRECTLY_ANSWER           = "directly_answer"
	AI_REACT_LOOP_ACTION_KNOWLEDGE_ENHANCE         = "knowledge_enhance_answer"
	AI_REACT_LOOP_ACTION_REQUIRE_AI_BLUEPRINT      = "require_ai_blueprint"
	AI_REACT_LOOP_ACTION_REQUEST_PLAN              = "request_plan"
	AI_REACT_LOOP_ACTION_REQUEST_PLAN_EXECUTION    = "request_plan_and_execution"
	AI_REACT_LOOP_ACTION_HTTP_FLOW_ANALYZE         = "http_flow_analyze"
	AI_REACT_LOOP_ACTION_LOADING_SKILLS            = "loading_skills"
	AI_REACT_LOOP_ACTION_CHANGE_SKILL_VIEW_OFFSET  = "change_skill_view_offset"
	AI_REACT_LOOP_ACTION_LOAD_SKILL_RESOURCES      = "load_skill_resources"
	AI_REACT_LOOP_ACTION_LOAD_CAPABILITY           = "load_capability"
	AI_REACT_LOOP_ACTION_DIRECTLY_CALL_TOOL        = "directly_call_tool"
	AI_REACT_LOOP_ACTION_SAVE_EVIDENCE             = "save_evidence"
	AI_REACT_LOOP_ACTION_QUERY_MCP_SERVERS         = "query_mcp_servers"
	AI_REACT_LOOP_ACTION_QUERY_MCP_TOOLS           = "query_mcp_tools"
	AI_REACT_LOOP_ACTION_LIST_ASYNC_TASKS          = "list_async_tasks"
	AI_REACT_LOOP_ACTION_DISPATCH_SUB_REACT_AGENTS = "dispatch_sub_react_agents"
)

const AI_TIMELINE_ITEM_TYPE_SUB_REACT_AGENT_RESULT = "sub_react_agent_result"

const AI_REACT_LOOP_ACTION_MANAGE_ASYNC_EXECUTION_RUNTIME = "manage_async_execution_runtime"

const (
	AI_REACT_LOOP_NAME_WRITE_PYTHON_SCRIPT = "write_python_script"
	AI_REACT_LOOP_NAME_DEFAULT             = "default"
	AI_REACT_LOOP_NAME_WRITE_YAKLANG       = "write_yaklang_code"
	AI_REACT_LOOP_NAME_WRITE_SYNTAXFLOW    = "write_syntaxflow_rule"
	AI_REACT_LOOP_NAME_JAVA_DECOMPILER     = "java_decompiler"
	AI_REACT_LOOP_NAME_HTTP_FUZZTEST       = "http_fuzztest"
	AI_REACT_LOOP_NAME_PE_TASK             = "pe_task"
	AI_REACT_LOOP_NAME_PLAN                = "plan"
	AI_REACT_LOOP_NAME_KNOWLEDGE_ENHANCE   = "knowledge_enhance"
	AI_REACT_LOOP_NAME_REPORT_GENERATING   = "report_generating"
	AI_REACT_LOOP_NAME_CODE_SECURITY_AUDIT = "code_security_audit"
	AI_REACT_LOOP_NAME_INTENT              = "intent"
	AI_REACT_LOOP_NAME_INTERNET_RESEARCH   = "internet_research"
	AI_REACT_LOOP_NAME_DIR_EXPLORE         = "dir_explore"
	AI_REACT_LOOP_NAME_INFOSEC_RECON       = "infosec_recon"
	AI_REACT_LOOP_NAME_AI_SKILL_AUDIT      = "ai_skill_audit"
	AI_REACT_LOOP_NAME_FAST_CONTEXT        = "fast_context"
)

const (
	EVENT_TYPE_STREAM              EventType = "stream"
	EVENT_TYPE_STREAM_START        EventType = "stream_start"
	EVENT_TYPE_STRUCTURED          EventType = "structured"
	EVENT_TYPE_AI_REVIEW_START     EventType = "ai_review_start"
	EVENT_TYPE_AI_REVIEW_COUNTDOWN EventType = "ai_review_countdown"
	EVENT_TYPE_AI_REVIEW_END       EventType = "ai_review_end"

	// Token 开销情况
	EVENT_TYPE_CONSUMPTION EventType = "consumption" // token consumption include `{"input_"}`

	// 探活
	EVENT_TYPE_PONG EventType = "pong" // ping response ping-pong is a check for alive item

	// 压力值
	EVENT_TYPE_PRESSURE      EventType = "pressure"      // pressure for ai context percent
	EVENT_TYPE_MODEL_CONTEXT EventType = "model_context" // main-model usage and compression threshold, in tokens

	EVENT_TYPE_AI_FIRST_BYTE_COST_MS EventType = "ai_first_byte_cost_ms" // first byte cost
	EVENT_TYPE_AI_TOTAL_COST_MS      EventType = "ai_total_cost_ms"      // total cost
	EVENT_TYPE_AI_CALL_SUMMARY       EventType = "ai_call_summary"       // per-call summary with model, token rate, latency, etc.

	// AI 请求用户交互
	EVENT_TYPE_REQUIRE_USER_INTERACTIVE = "require_user_interactive"

	// risk control prompt is the prompt for risk control
	// contains score, reason, and other information to help uesr interactivation
	EVENT_TYPE_RISK_CONTROL_PROMPT = "risk_control_prompt"

	EVENT_TOOL_CALL_START           = "tool_call_start"           // tool call start event, used to emit the tool call start information
	EVENT_TOOL_CALL_STATUS          = "tool_call_status"          // tool call status event, used to emit the tool call status information
	EVENT_TOOL_CALL_USER_CANCEL     = "tool_call_user_cancel"     // tool call user cancel event, used to emit the tool call user cancel information
	EVENT_TOOL_CALL_DONE            = "tool_call_done"            // tool-call protocol lifecycle completion; execution outcome is carried by tool_call_result
	EVENT_TOOL_CALL_ERROR           = "tool_call_error"           // tool call error event, used to emit the tool call error information
	EVENT_TOOL_CALL_SUMMARY         = "tool_call_summary"         // tool call summary event, used to emit the tool call summary information
	EVENT_TOOL_CALL_DECISION        = "tool_call_decision"        // tool call decision event, used to emit the tool call decision information
	EVENT_TOOL_CALL_RESULT          = "tool_call_result"          // tool call result event, used to emit the tool call result information
	EVENT_TOOL_CALL_PARAM           = "tool_call_param"           // tool call param event, used to emit the final invoke params bound to call tool id
	EVENT_TOOL_CALL_LOG_DIR         = "tool_call_log_dir"         // tool call log dir event, used to emit the tool call log dir information
	EVENT_TOOL_CALL_REASON          = "tool_call_reason"          // tool call reason event, used to emit the human-readable reason of this tool call
	EVENT_TOOL_CALL_PROGRESS_REVIEW = "tool_call_progress_review" // periodic AI progress review lifecycle for long-running tools
)

const (
	TOOL_CALL_PROGRESS_REVIEW_PHASE_SCHEDULED = "scheduled"
	TOOL_CALL_PROGRESS_REVIEW_PHASE_STARTED   = "started"
	TOOL_CALL_PROGRESS_REVIEW_PHASE_COMPLETED = "completed"
	TOOL_CALL_PROGRESS_REVIEW_PHASE_FAILED    = "failed"
)

// ToolCallStatus is the in-progress status carried by EVENT_TOOL_CALL_STATUS (json field "status").
// Terminal or special outcomes use dedicated event types (done / error / user_cancel) instead.

const (
	// TOOL_CALL_STATUS_RUNNING is the default in-progress state for a normal tool execution flow.
	TOOL_CALL_STATUS_RUNNING string = "running"
	// TOOL_CALL_STATUS_PROCESSING_PARAMS indicates invoke parameters are being generated or resolved.
	TOOL_CALL_STATUS_PROCESSING_PARAMS string = "processing_params"
	// TOOL_CALL_STATUS_DONE marks protocol lifecycle completion (also emitted via
	// EVENT_TOOL_CALL_DONE). It does not classify the tool's execution outcome.
	TOOL_CALL_STATUS_DONE string = "done"
	// TOOL_CALL_STATUS_CANCELLED marks a user-initiated cancellation (also emitted via EVENT_TOOL_CALL_USER_CANCEL).
	TOOL_CALL_STATUS_CANCELLED string = "cancelled"
)

const (
	EVENT_TYPE_START_PLAN_AND_EXECUTION    EventType = "start_plan_and_execution"
	EVENT_TYPE_FAIL_PLAN_AND_EXECUTION     EventType = "fail_plan_and_execution"
	EVENT_TYPE_FAIL_REACT                  EventType = "fail_react_task"
	EVENT_TYPE_SUCCESS_REACT               EventType = "success_react_task"
	EVENT_TYPE_END_PLAN_AND_EXECUTION      EventType = "end_plan_and_execution"
	EVENT_TYPE_PLAN                        EventType = "plan"
	EVENT_TYPE_SUB_FORGE_TASK_TREE         EventType = "sub_forge_task_tree"
	EVENT_TYPE_PERMISSION_REQUIRE          EventType = "permission_require"
	EVENT_TYPE_TASK_REVIEW_REQUIRE         EventType = "task_review_require"
	EVENT_TYPE_PLAN_REVIEW_REQUIRE         EventType = "plan_review_require"
	EVENT_TYPE_DETACHED_PLAN_REQUIRE       EventType = "detached_plan_require"
	EVENT_TYPE_TOOL_USE_REVIEW_REQUIRE     EventType = "tool_use_review_require"
	EVENT_TYPE_EXEC_AIFORGE_REVIEW_REQUIRE EventType = "exec_aiforge_review_require"

	EVENT_PLAN_TASK_ANALYSIS EventType = "plan_task_analysis" // plan task analysis event, used to emit the plan task analysis information

	EVENT_TYPE_TOOL_CALL_WATCHER EventType = "tool_call_watcher" // tool call watcher event, used to emit the tool call watcher information. user can cancel this tool call

	EVENT_TYPE_REVIEW_RELEASE EventType = "review_release"

	EVENT_TYPE_INPUT EventType = "input"

	EVENT_TYPE_AID_CONFIG = "aid_config" // aid config event, used to emit the current config information

	EVENT_TYPE_YAKIT_EXEC_RESULT                  = "yak_exec_result" // yakit exec result event, used to emit the yakit exec result information
	EVENT_TYPE_YAKIT_RISK                         = "yak_risk"        // yakit risk event, used to emit the yakit risk information
	EVENT_TYPE_YAKIT_RISK_COUNT                   = "yak_risk_count"
	EVENT_TYPE_YAKIT_HTTPFLOW                     = "yak_httpflow" // yakit httpflow event, used to emit saved httpflow identity information
	EVENT_TYPE_YAKIT_HTTPFLOW_COUNT               = "yak_httpflow_count"
	EVENT_TYPE_FILE_EDIT                EventType = "file_edit" // live file path +/- stats for the sidebar
	EVENT_TYPE_HTTP_FUZZ_REQUEST_CHANGE EventType = "http_fuzz_request_change"
	EVENT_TYPE_YAKLANG_CODE_CHANGE      EventType = "yaklang_code_change"
	// SyntaxFlow 规则编写交付（payload 结构与 yaklang_code_change 对齐，独立事件类型便于前端分流）
	EVENT_TYPE_SYNTAXFLOW_RULE_CHANGE EventType = "syntaxflow_rule_change"

	EVENT_TYPE_HTTP_FLOW_FUZZ_STATUS = "http_flow_fuzz_status"
	// report_generating 子 loop 写完报告后的终稿标记（不重复流正文，不表示会话结束）
	EVENT_TYPE_REPORT_FINISH EventType = "report_finish"
	// Browser handoff events contain local presentation metadata only. Media is fetched by Yakit.
	EVENT_TYPE_BROWSER_HANDOFF EventType = "browser_handoff"

	// AI 推理过程通用事件类型
	EVENT_TYPE_THOUGHT     EventType = "thought"     // AI 思考过程（适用于 ReAct、CoT 等推理模式）
	EVENT_TYPE_ACTION      EventType = "action"      // AI 行动执行（工具调用、函数执行等）
	EVENT_TYPE_OBSERVATION EventType = "observation" // AI 观察结果（工具执行结果、环境反馈等）
	EVENT_TYPE_ITERATION   EventType = "iteration"   // AI 迭代信息（循环推理、多轮对话等）
	EVENT_TYPE_RESULT      EventType = "result"      // AI 最终结果（推理结论、任务完成等）

	EVENT_TYPE_KNOWLEDGE            EventType = "knowledge"      // AI 知识增强（外部知识、上下文信息等）
	EVENT_TYPE_TASK_ABOUT_KNOWLEDGE EventType = "task_knowledge" // 同步任务相关的已查询到的知识
	// YakLang 代码编辑器事件
	EVENT_TYPE_YAKLANG_CODE_EDITOR EventType = "yaklang_code_editor"

	EVENT_TYPE_FILESYSTEM_PIN_DIRECTORY EventType = "filesystem_pin_directory" // pin_directory means pin a directory in the filesystem
	EVENT_TYPE_FILESYSTEM_PIN_FILENAME  EventType = "filesystem_pin_filename"  // pin_filename means pin a filename in the filesystem

	EVENT_TYPE_FOCUS_ON_LOOP   EventType = "focus_on"
	EVENT_TYPE_LOSE_FOCUS_LOOP EventType = "lose_focus"

	// AI Memory Operation
	EVENT_TYPE_MEMORY_SEARCH_QUICKLY  EventType = "memory_search_quickly"  // quickly memory search event, used to emit the quickly memory search information
	EVENT_TYPE_MEMORY_SEARCH_SPECIFIC EventType = "memory_search_specific" // specific memory search event, used to emit the specific memory search information
	EVENT_TYPE_MEMORY_BUILD           EventType = "memory_build"           // memory build event, used to emit the memory build information
	EVENT_TYPE_MEMORY_SAVE            EventType = "memory_save"            // memory build event, used to emit the memory saving into database
	EVENT_TYPE_MEMORY_ADD_CONTEXT     EventType = "memory_add_context"
	EVENT_TYPE_MEMORY_REMOVE_CONTEXT  EventType = "memory_remove_context"
	EVENT_TYPE_MEMORY_CONTEXT         EventType = "memory_context" // memory context sync event, used to emit all memory context information
	EVENT_TYPE_AGENT_POLICY_SNAPSHOT  EventType = "agent_policy_snapshot"

	// AI Task Execution Mode Switch
	EVENT_TYPE_AI_TASK_SWITCHED_TO_ASYNC EventType = "ai_task_switched_to_async" // AI task switched to async execution event

	EVENT_TYPE_REFERENCE_MATERIAL EventType = "reference_material" // 引用材料

	EVENT_TYPE_PROMPT_PROFILE EventType = "prompt_profile" // prompt profile event, used to emit the prompt profile information

	EVENT_TYPE_INTENT_RECOGNITION    EventType = "intent_recognition"
	EVENT_TYPE_PERCEPTION            EventType = "perception"
	EVENT_TYPE_PERCEPTION_CAPABILITY EventType = "perception_capabilities"
	EVENT_TYPE_PERCEPTION_KNOWLEDGE  EventType = "perception_knowledge"

	// EVENT_TYPE_NOTIFY emits structured user-facing warning notifications.
	// Payload includes the notification type, content, and display duration.
	EVENT_TYPE_NOTIFY             EventType = "notify"
	EVENT_TYPE_API_REQUEST_FAILED EventType = "api_request_failed"

	// EVENT_TYPE_TODO_LIST_UPDATE emits the full structured TODO list snapshot
	// after one normal ReAct action commits its todo_delta to the shared
	// SessionPromptState. The frontend uses this to render a persistent TODO
	// panel that stays visible across loop iterations (not only during Verify
	// markdown streaming).
	//
	// Payload schema:
	//   {
	//     "items": [
	//       {"id":"...","content":"...","status":"PENDING|DOING|DONE|DELETED|SKIPPED",
	//        "reason":"...","refs":["tool-call-..."],"created_at":<int>,"updated_at":<int>}
	//     ],
	//     "stats": {"pending":N,"doing":N,"done":N,"deleted":N,"skipped":N},
	//     "applied_ops": [
	//       {"op":"add","id":"...","content":"..."},
	//       {"op":"done","id":"..."}
	//     ],
	//     "satisfied": <bool>,
	//     "iteration_index": <int>,
	//     "task_id": "...",
	//     "open_todos": [...],
	//     "current_todo_id": "...",
	//     "closed_todos": [...],
	//     "applied_delta": {"add":[...],"update":[...],"close":[...],"current":"..."}
	//   }
	//
	// 关键词: EVENT_TYPE_TODO_LIST_UPDATE, 全局 TODO 事件, 结构化前端通道
	EVENT_TYPE_TODO_LIST_UPDATE EventType = "todo_list_update"

	// EVENT_TYPE_CURRENT_TASK_TODO_LIST_UPDATE emits a structured TODO snapshot
	// scoped to the current task only (items/stats filtered by task scope).
	// Payload schema matches EVENT_TYPE_TODO_LIST_UPDATE (TodoListUpdatePayload).
	//
	// 关键词: EVENT_TYPE_CURRENT_TASK_TODO_LIST_UPDATE, 当前任务 TODO 事件
	EVENT_TYPE_CURRENT_TASK_TODO_LIST_UPDATE EventType = "current_task_todo_list_update"

	// Legacy value-feedback event, retained for stored-event/protocol compatibility.
	// New trajectory evaluations are persisted on AITrajectory instead.
	EVENT_TYPE_VALUE_FEEDBACK EventType = "value_feedback"
)

type AiOutputEvent struct {
	gorm.Model
	CoordinatorId string `gorm:"index"`
	Type          EventType

	NodeId      string `gorm:"index"`
	IsSystem    bool
	IsStream    bool
	IsReason    bool
	IsSync      bool
	StreamDelta []byte
	IsJson      bool
	Content     []byte

	SyncID    string
	EventUUID string `gorm:"index"` // SaveStreamAIEvent uses this for query

	Timestamp int64

	// task index
	TaskIndex string `gorm:"index"`

	// task id (AIStatefulTask.GetId)
	TaskId string `gorm:"index"`

	// task uuid
	TaskUUID string `gorm:"index"`
	// disable markdown render
	DisableMarkdown bool
	CallToolID      string `gorm:"index"`

	ProcessesId []string `gorm:"-"`

	ContentType        string
	VizSource          string // 流来源标签（如 reason_content / human_readable_thought），仅供 viz 区分流字段，不影响前端渲染
	AIService          string
	AIModelName        string
	AIModelVerboseName string
	SessionId          string `gorm:"index"`

	// semantic label for the task associated with this event
	TaskSemanticLabel string `json:"task_semantic_label"`

	// Recovery block metadata is used to rebuild UI blocks from persisted events.
	// Single renderable events are anchors themselves, while multi-event blocks
	// (tool calls, streams) share a RecoveryIndexID and only the anchor/start
	// event is marked as IsRecoveryBlock.
	IsRecoveryBlock bool   `gorm:"index"`
	RecoveryIndexID string `gorm:"index"`
}

// NormalizeRecoveryBlock derives recovery-block metadata for persisted events.
// Priority is:
//  1. Tool-call related events belong to the tool-call block keyed by CallToolID,
//     and only tool_call_start is the recovery anchor.
//  2. Stream related events belong to the stream block keyed by event_writer_id
//     (stream_start / stream-finished) or EventUUID (stream delta rows), and only
//     stream_start is the recovery anchor.
//  3. All other events are treated as standalone renderable blocks and therefore
//     act as their own recovery anchor.
func (e *AiOutputEvent) NormalizeRecoveryBlock() {
	if e == nil {
		return
	}

	if e.CallToolID != "" {
		e.RecoveryIndexID = e.CallToolID
		e.IsRecoveryBlock = e.Type == EVENT_TOOL_CALL_START
		return
	}

	if e.Type == EVENT_TYPE_STREAM_START {
		if writerID := e.GetStreamEventWriterId(); writerID != "" {
			e.RecoveryIndexID = writerID
			e.IsRecoveryBlock = true
			return
		}
	}

	if e.Type == EVENT_TYPE_REFERENCE_MATERIAL ||
		(e.Type == EVENT_TYPE_STRUCTURED && e.NodeId == "stream-finished") {
		if writerID := e.GetStreamEventWriterId(); writerID != "" {
			e.RecoveryIndexID = writerID
			e.IsRecoveryBlock = false
			return
		}
	}

	if e.RecoveryIndexID == "" { // standalone event, use EventUUID as RecoveryIndexID to allow idempotent recovery
		e.IsRecoveryBlock = true
	}
}

func (e *AiOutputEvent) GetContentJSONPath(p string) string {
	var result any
	jsonextractor.ExtractStructuredJSON(string(e.Content), jsonextractor.WithObjectCallback(func(data map[string]any) {
		result = jsonpath.FindFirst(data, p)
	}))
	return utils.InterfaceToString(result)
}

func (e *AiOutputEvent) GetStreamEventWriterId() string {
	return e.GetContentJSONPath(`$.event_writer_id`)
}

func (e *AiOutputEvent) ShouldSave() bool {
	return e != nil &&
		e.saveAllowedByFlags() &&
		e.saveAllowedByType() &&
		e.saveAllowedByNodeID()
}

func (e *AiOutputEvent) saveAllowedByFlags() bool {
	return !e.IsSystem && !e.IsSync
}

// saveAllowedByType uses a blacklist instead of a whitelist because most event
// types are useful for persistence, timeline reconstruction, or UI recovery.
// New event types should default to "save", and only high-frequency transient
// telemetry should be added to the blacklist.
func (e *AiOutputEvent) saveAllowedByType() bool {
	return !lo.Contains(eventTypeNotSaveBlackList, e.Type)
}

func (e *AiOutputEvent) saveAllowedByNodeID() bool {
	if e.Type != EVENT_TYPE_STRUCTURED {
		return true
	}
	if e.NodeId == "system" {
		// 关键词: json.Unmarshal pointer 修复, pop_task / push_task 特例保存
		// 之前传的是 map 值而非 map 指针, 导致 json.Unmarshal 直接返回
		// InvalidUnmarshalError, pop_task / push_task 特例永远走不到, system
		// 节点的 push_task / pop_task 实际上不会被保存. 改为传 &data 让
		// Unmarshal 能正确解析; 同时容忍 nil / 空 Content (不是 JSON 时直接
		// 跳过特例, 走默认黑名单 not-save 路径).
		var data map[string]any
		if len(e.Content) > 0 {
			if err := json.Unmarshal(e.Content, &data); err == nil {
				if data["type"] == "pop_task" || data["type"] == "push_task" {
					return true
				}
			}
		}
	}
	return !lo.Contains(structuredNodeIDNotSaveBlackList, e.NodeId)
}

func (e *AiOutputEvent) IsInteractive() bool {
	if e.IsJson {
		var i map[string]any
		if err := json.Unmarshal(e.Content, &i); err == nil {
			// 检查事件类型是否为需要交互的类型
			switch e.Type {
			case EVENT_TYPE_PLAN_REVIEW_REQUIRE,
				EVENT_TYPE_TASK_REVIEW_REQUIRE,
				EVENT_TYPE_TOOL_USE_REVIEW_REQUIRE,
				EVENT_TYPE_PERMISSION_REQUIRE,
				EVENT_TYPE_REQUIRE_USER_INTERACTIVE,
				EVENT_TYPE_TOOL_CALL_WATCHER,
				EVENT_TYPE_REVIEW_RELEASE:
				return true
			}
		}
	}
	return false
}

func (e *AiOutputEvent) GetInteractiveId() string {
	if e.IsJson {
		var i map[string]any
		if err := json.Unmarshal(e.Content, &i); err == nil {
			// 检查事件类型是否为需要交互的类型
			switch e.Type {
			case EVENT_TYPE_PLAN_REVIEW_REQUIRE,
				EVENT_TYPE_TASK_REVIEW_REQUIRE,
				EVENT_TYPE_TOOL_USE_REVIEW_REQUIRE,
				EVENT_TYPE_PERMISSION_REQUIRE,
				EVENT_TYPE_REQUIRE_USER_INTERACTIVE,
				EVENT_TYPE_TOOL_CALL_WATCHER,
				EVENT_TYPE_REVIEW_RELEASE:
				if id, ok := i["id"].(string); ok {
					return id
				}
			}
		}
	}
	return ""
}

func (e *AiOutputEvent) String() string {
	var parts []string

	if e.CoordinatorId != "" {
		parts = append(parts, fmt.Sprintf("id: %s", utils.ShrinkString(e.CoordinatorId, 4096)))
	}
	if e.Type != "" {
		// 为不同事件类型添加特殊展示
		typeStr := string(e.Type)
		switch e.Type {
		case EVENT_TYPE_THOUGHT:
			typeStr = "[thought]"
		case EVENT_TYPE_ACTION:
			typeStr = "[action]"
		case EVENT_TYPE_OBSERVATION:
			typeStr = "[observation]"
		case EVENT_TYPE_ITERATION:
			typeStr = "[iteration]"
		case EVENT_TYPE_RESULT:
			typeStr = "[result]"
		case EVENT_TYPE_STREAM:
			typeStr = "[stream]"
		case EVENT_TYPE_STRUCTURED:
			typeStr = "[structured]"
		case EVENT_TYPE_INTENT_RECOGNITION:
			typeStr = "[intent_recognition]"
		case EVENT_TYPE_PERCEPTION:
			typeStr = "[perception]"
		case EVENT_TYPE_PERCEPTION_CAPABILITY:
			typeStr = "[perception_capabilities]"
		case EVENT_TYPE_PERCEPTION_KNOWLEDGE:
			typeStr = "[perception_knowledge]"
		}
		parts = append(parts, fmt.Sprintf("[type:%s]", typeStr))
	}
	if e.NodeId != "" {
		parts = append(parts, fmt.Sprintf("[node:%v]", e.NodeId))
	}
	if e.TaskIndex != "" {
		parts = append(parts, fmt.Sprintf("[task:%s]", e.TaskIndex))
	}
	if e.IsSystem {
		parts = append(parts, "system:true")
	}
	if e.IsStream {
		parts = append(parts, "stream:true")
	}
	if e.IsReason {
		parts = append(parts, "reason:true")
	}
	if len(e.StreamDelta) > 0 {
		parts = append(parts, fmt.Sprintf("delta:%v", string(e.StreamDelta)))
	}
	if e.IsJson {
		parts = append(parts, "json:true")
	}
	if len(e.Content) > 0 {
		contentStr := utils.ShrinkString(string(e.Content), 4096)
		// 对特定事件类型的内容进行解析和美化
		if e.IsJson && (e.Type == EVENT_TYPE_THOUGHT || e.Type == EVENT_TYPE_ACTION ||
			e.Type == EVENT_TYPE_OBSERVATION || e.Type == EVENT_TYPE_ITERATION || e.Type == EVENT_TYPE_RESULT) {
			var data map[string]interface{}
			if err := json.Unmarshal(e.Content, &data); err == nil {
				switch e.Type {
				case EVENT_TYPE_THOUGHT:
					if thought, ok := data["thought"].(string); ok {
						contentStr = fmt.Sprintf("thought: %s", utils.ShrinkString(thought, 4096))
					}
				case EVENT_TYPE_ACTION:
					if action, ok := data["action"].(string); ok {
						actionType := data["action_type"]
						contentStr = fmt.Sprintf("action[%v]: %s", actionType, utils.ShrinkString(action, 4096))
					}
				case EVENT_TYPE_OBSERVATION:
					if obs, ok := data["observation"].(string); ok {
						source := data["source"]
						contentStr = fmt.Sprintf("observe[%v]: %s", source, utils.ShrinkString(obs, 4096))
					}
				case EVENT_TYPE_ITERATION:
					if current, ok := data["current"].(float64); ok {
						if max, ok := data["max"].(float64); ok {
							contentStr = fmt.Sprintf("iter: %v/%v", int(current), int(max))
						}
					}
				case EVENT_TYPE_RESULT:
					if success, ok := data["success"].(bool); ok {
						status := "[failed]"
						if success {
							status = "[success]"
						}
						contentStr = fmt.Sprintf("result: %s", status)
					}
				}
			}
		} else {
			contentStr = fmt.Sprintf("data:%s", contentStr)
		}
		parts = append(parts, contentStr)
	}

	return fmt.Sprintf("event: %s", strings.Join(parts, ", "))
}

func (e *AiOutputEvent) ToExecResult() *ypb.ExecResult {
	return &ypb.ExecResult{
		IsMessage: true,
		Message:   e.Content,
	}
}

// ExtractAIOutputDisplayMessage decodes AiOutputEvent.Content for UI/IM display.
// EmitJSON often stores plain strings as JSON string values; consumers that treat
// Content as raw text will see \u003c-style escapes instead of "<". This helper
// unwraps JSON objects (message/content/...) and JSON string literals.
func ExtractAIOutputDisplayMessage(content []byte, isJson bool) string {
	raw := strings.TrimSpace(string(content))
	if raw == "" {
		return ""
	}
	if !isJson {
		return raw
	}

	var obj map[string]any
	if err := json.Unmarshal(content, &obj); err == nil {
		for _, key := range []string{"message", "content", "value", "title", "reason", "error", "path", "filename", "payload"} {
			if v, ok := obj[key]; ok {
				if str := strings.TrimSpace(utils.InterfaceToString(v)); str != "" {
					return str
				}
			}
		}
		return ""
	}

	var str string
	if err := json.Unmarshal(content, &str); err == nil {
		return strings.TrimSpace(str)
	}
	return raw
}

// DisplayMessage returns a human-readable message decoded from this event's Content.
func (e *AiOutputEvent) DisplayMessage() string {
	if e == nil {
		return ""
	}
	return ExtractAIOutputDisplayMessage(e.Content, e.IsJson)
}

func (e *AiOutputEvent) ToGRPC() *ypb.AIOutputEvent {
	return &ypb.AIOutputEvent{
		ID:                 int64(e.ID),
		CoordinatorId:      e.CoordinatorId,
		Type:               string(e.Type),
		NodeId:             utils.EscapeInvalidUTF8Byte([]byte(e.NodeId)),
		IsSystem:           e.IsSystem,
		IsStream:           e.IsStream,
		IsReason:           e.IsReason,
		IsSync:             e.IsSync,
		StreamDelta:        e.StreamDelta,
		IsJson:             e.IsJson,
		Content:            e.Content,
		Timestamp:          e.Timestamp,
		TaskIndex:          e.TaskIndex,
		TaskId:             e.TaskId,
		DisableMarkdown:    e.DisableMarkdown,
		SyncID:             e.SyncID,
		EventUUID:          e.EventUUID,
		CallToolID:         e.CallToolID,
		NodeIdVerbose:      NodeIdAndTypeToI18n(e.NodeId, e.Type, e.IsStream).I18nToYPB_I18n(),
		ContentType:        e.ContentType,
		AIService:          e.AIService,
		TaskUUID:           e.TaskUUID,
		AIModelName:        e.AIModelName,
		AIModelVerboseName: e.AIModelVerboseName,
		SessionId:          e.SessionId,
	}
}

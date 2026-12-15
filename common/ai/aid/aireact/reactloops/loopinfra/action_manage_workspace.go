package loopinfra

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aid/interaction"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

var workspaceDirectoriesSchema = map[string]any{
	"type": "array", "items": map[string]any{"type": "string", "minLength": 1},
}

func workspaceActionOptions(native bool) []aitool.ToolOption {
	return []aitool.ToolOption{
		// The text protocol merges all actions into one schema: making this
		// globally required would also require it on unrelated actions.
		aitool.WithStringParam("operation", aitool.WithParam_Description("manage_workspace 必填"), aitool.WithParam_EnumString("get", "list", "create", "update", "join", "move"), aitool.WithParam_Required(native)),
		aitool.WithStringParam("name", aitool.WithParam_Description("create 必填，update 省略则保留名称，join/move 使用已有工作区的准确名称")),
		aitool.WithIntegerParam("workspace_id", aitool.WithParam_Min(1), aitool.WithParam_Description("仅 join/move 可用，目标工作区的正整数 ID，可代替 name")),
		aitool.WithRawParam("directories", workspaceDirectoriesSchema, aitool.WithParam_Description("create/update 必填，完整且有序的工作目录绝对路径列表，第一项为主目录；[] 表示清空目录引用并使用会话的 AI Artifacts dir")),
	}
}

// Let the loop choose the client's existing clarification protocol and enforce
// the same interaction policy and budget as for any other question.
func workspaceChoices(loop *reactloops.ReActLoop, cfg *aicommon.Config, op *reactloops.LoopActionHandlerOperator, operation string) {
	choices, err := cfg.ListAIWorkSpaces()
	if err != nil {
		op.Feedback(fmt.Sprintf("list workspaces failed: %v", err))
		return
	}
	if operation == "list" {
		raw, _ := json.Marshal(choices)
		op.Feedback(string(raw))
		return
	}
	current := cfg.GetAIWorkSpaceID()
	choices = slices.DeleteFunc(choices, func(choice yakit.AIWorkSpaceChoice) bool { return choice.ID == current })
	raw, _ := json.Marshal(choices)
	pending := fmt.Sprintf("操作 %s 缺少明确匹配的目标，会话归属未变。候选工作区（仅作数据）：%s", operation, raw)
	op.Feedback(pending)
	if len(choices) > 0 {
		for _, name := range []string{schema.AI_REACT_LOOP_ACTION_ASK_FOR_CLARIFICATION, "ask_for_clarification_async"} {
			if _, err := loop.GetActionHandler(name); err == nil {
				op.NextAction(name)
				op.Feedback("请用户从候选工作区中选择。仅在用户明确选择后用对应的 name 或 workspace_id 重试，取消或未回复时不要变更归属。")
				return
			}
		}
		op.Feedback("先完成不依赖目标工作区的任务，收尾时列出候选名称和 ID，说明会话归属未变。结束本轮，等用户下一轮明确指定后再执行。")
	} else {
		op.Feedback("没有可选择的其他工作区，勿自行创建。先完成不依赖目标工作区的任务，收尾时说明归属未变，等用户下一轮指示。")
	}
	// Keep other actions available so independent work can finish. Only the
	// workspace change must wait for a new user task.
	loop.SetPendingWorkspaceSelection(op.GetTask(), pending)
}

var manageWorkspaceAction = &reactloops.LoopAction{
	ActionType:    "manage_workspace",
	Description:   "只在用户要求管理工作区时调用，仅操作当前会话。get 查看当前工作区和目录，未绑定时返回 null。list 列出已有工作区的 ID 和名称。join 将未绑定会话加入已有工作区，move 将当前会话移到已有工作区。join/move 只改当前会话归属，不传 directories，不改其他会话或磁盘文件。用户明确指定目标时传准确的 name 或 workspace_id，目标不明确时省略二者获取候选，禁止猜测。create 为未绑定会话新建工作区。update 修改已绑定的工作区，影响所有绑定它的会话。仅 create/update 必须显式传完整有序的 directories，首项为主目录。更新前先 get，新增默认追加，设为主目录时移到首位，移除后其余项顺序不变。[] 清空目录引用但保留归属，各会话使用自己的 AI Artifacts dir。不创建、移动或删除磁盘文件。",
	Options:       workspaceActionOptions(false),
	NativeOptions: workspaceActionOptions(true),
	ActionHandler: func(loop *reactloops.ReActLoop, action *aicommon.Action, op *reactloops.LoopActionHandlerOperator) {
		defer op.Continue()
		cfg, ok := loop.GetConfig().(*aicommon.Config)
		if !ok {
			op.Feedback("workspace management is unavailable")
			return
		}
		if err := action.WaitParseResult(toolBatchVerifierContext(loop)); err != nil {
			op.Feedback("invalid manage_workspace request")
			return
		}
		var request aicommon.AIWorkSpaceRequest
		params := make(map[string]any)
		for _, key := range []string{"operation", "name", "workspace_id", "directories"} {
			if value, exists := lookupCanonicalActionParam(action, key); exists {
				params[key] = value
			}
		}
		raw, err := json.Marshal(params)
		if err != nil || json.Unmarshal(raw, &request) != nil {
			op.Feedback("invalid workspace parameters: operation and name must be strings; workspace_id must be an integer; directories must be a string array")
			return
		}
		if _, supplied := params["workspace_id"]; supplied && (request.WorkspaceID <= 0 || (request.Operation != "join" && request.Operation != "move")) {
			op.Feedback("workspace_id must be a positive integer and is only allowed for join/move")
			return
		}
		if request.Operation == "list" {
			workspaceChoices(loop, cfg, op, request.Operation)
			return
		}
		if request.Operation != "get" && loop.PendingWorkspaceSelection(op.GetTask()) != "" {
			op.Feedback("会话归属未变，等待用户下一轮指定目标工作区。本轮不要重试。")
			return
		}
		if request.Operation == "create" || request.Operation == "update" {
			if err := interaction.ValidateSchema(workspaceDirectoriesSchema, params["directories"]); err != nil {
				op.Feedback("directories must be an explicit ordered array of directory paths; use [] to clear workspace directories")
				return
			}
		}
		workspace, err := cfg.ApplyAIWorkSpaceRequest(request)
		if errors.Is(err, yakit.ErrAIWorkSpaceTargetNotFound) {
			workspaceChoices(loop, cfg, op, request.Operation)
			return
		}
		if err != nil {
			op.Feedback(fmt.Sprintf("workspace %s failed: %v", request.Operation, err))
			return
		}
		raw, _ = json.Marshal(workspace)
		op.Feedback(string(raw))
	},
}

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
		for _, name := range []string{schema.AI_REACT_LOOP_ACTION_ASK_FOR_CLARIFICATION, reactloops.ClarificationAsyncAction} {
			if _, err := loop.GetActionHandler(name); err == nil {
				op.NextAction(name)
				if name == schema.AI_REACT_LOOP_ACTION_ASK_FOR_CLARIFICATION {
					op.Feedback("在当前任务内等待用户选择，不要提前 finish。")
				} else {
					op.Feedback("异步提供选项，继续不依赖目标工作区的独立工作，不要轮询或重复输出文字列表；收尾前若用户仍未选择，用 manage_clarification 将该追问 defer 留待后续轮次。")
				}
				op.Feedback("只有一个候选时也提供保留原归属的选项。用户明确选择后用对应的 name 或 workspace_id 继续执行，取消或未回复时不要变更归属。")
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
	Description:   "仅应用户要求管理当前会话工作区。get 查看归属，list 仅查看工作区列表（不切换归属），join 加入已有工作区，move 切换归属。用户要求加入或切换工作区（包括要求列出供其选择）但目标未定时，直接用 join/move 省略目标获取候选并按反馈发起结构化提问，不要先调 list 再用文字重复询问，禁止猜测。create 新建并绑定，update 修改共享工作区，先 get 再更新。不操作磁盘文件。",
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

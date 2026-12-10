package loopinfra

import (
	"encoding/json"
	"fmt"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aid/interaction"
)

var workspaceDirectoriesSchema = map[string]any{
	"type": "array", "items": map[string]any{"type": "string", "minLength": 1},
}

func workspaceActionOptions(native bool) []aitool.ToolOption {
	return []aitool.ToolOption{
		// The text protocol merges all actions into one schema: making this
		// globally required would also require it on unrelated actions.
		aitool.WithStringParam("operation", aitool.WithParam_Description("manage_workspace 必填：get/create/update"), aitool.WithParam_EnumString("get", "create", "update"), aitool.WithParam_Required(native)),
		aitool.WithStringParam("name", aitool.WithParam_Description("Workspace 名称；create 必填，update 省略则保留名称")),
		aitool.WithRawParam("directories", workspaceDirectoriesSchema, aitool.WithParam_Description("create/update 必填，完整且有序的工作目录绝对路径列表，第一项为主目录；[] 表示清空目录引用并使用会话的 AI Artifacts dir")),
	}
}

var manageWorkspaceAction = &reactloops.LoopAction{
	ActionType:    "manage_workspace",
	Description:   "管理当前会话的 Workspace。get 查看最新目录，未绑定时返回 null；create 为未绑定会话创建并绑定 Workspace，name 必填；update 修改已绑定的 Workspace，影响所有绑定该工作区的会话，name 可省略。create/update 必须显式指定 directories，传完整且有序的目录列表：第一项为主目录；新增默认追加到末尾；设为主目录时将所选项移到首位，其余项保持顺序；移除目录后后续目录自动顺延。[] 清空目录引用但保留 Workspace 和会话归属，各会话使用 Environment 中自己的 AI Artifacts dir 作为默认工作目录。先 get 获取最新目录，保留用户未要求移除的目录。只在用户要求管理工作区时调用；不创建、移动或删除磁盘文件。",
	Options:       workspaceActionOptions(false),
	NativeOptions: workspaceActionOptions(true),
	ActionHandler: func(loop *reactloops.ReActLoop, action *aicommon.Action, op *reactloops.LoopActionHandlerOperator) {
		defer op.Continue()
		if loop.IsSubAgent() {
			op.Feedback("workspace management is only available to the top-level agent")
			return
		}
		cfg, ok := loop.GetConfig().(*aicommon.Config)
		if !ok {
			op.Feedback("workspace management is unavailable")
			return
		}
		if err := action.WaitParseResult(toolBatchVerifierContext(loop)); err != nil {
			op.Feedback("invalid manage_workspace request")
			return
		}
		var request struct {
			Operation   string   `json:"operation"`
			Name        string   `json:"name"`
			Directories []string `json:"directories"`
		}
		params := make(map[string]any)
		for _, key := range []string{"operation", "name", "directories"} {
			if value, exists := lookupCanonicalActionParam(action, key); exists {
				params[key] = value
			}
		}
		raw, err := json.Marshal(params)
		if err != nil || json.Unmarshal(raw, &request) != nil {
			op.Feedback("invalid workspace parameters: operation and name must be strings; directories must be a string array")
			return
		}
		if request.Operation == "create" || request.Operation == "update" {
			if err := interaction.ValidateSchema(workspaceDirectoriesSchema, params["directories"]); err != nil {
				op.Feedback("directories must be an explicit ordered array of directory paths; use [] to clear workspace directories")
				return
			}
		}
		workspace, err := cfg.ManageAIWorkSpace(request.Operation, request.Name, request.Directories)
		if err != nil {
			op.Feedback(fmt.Sprintf("workspace %s failed: %v", request.Operation, err))
			return
		}
		raw, _ = json.Marshal(workspace)
		op.Feedback(string(raw))
	},
}

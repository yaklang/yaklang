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
		aitool.WithStringParam("primary_directory", aitool.WithParam_Description("create/update 必填的主目录绝对路径，始终作为 Directories 的第一项")),
		aitool.WithRawParam("directories", workspaceDirectoriesSchema, aitool.WithParam_Description("create/update 必填，完整的其他工作目录绝对路径列表；不包含 primary_directory；[] 表示仅保留主目录")),
	}
}

var manageWorkspaceAction = &reactloops.LoopAction{
	ActionType:    "manage_workspace",
	Description:   "管理当前会话的 Workspace。get 查看最新目录；create 为 default/未绑定会话创建并绑定专属 Workspace，name 必填；update 修改已绑定的专属 Workspace，影响所有绑定该工作区的会话，name 可省略。create/update 必须显式指定 primary_directory 和 directories（完整的其他目录列表，仅保留主目录时传 []），可添加、修改或移除目录引用，不能清空 primary。更换 primary 必须指定替代目录。先 get 确认当前目录并保留用户未要求移除的目录。只在用户要求管理工作区时调用；不操作磁盘文件。",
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
		var request struct {
			Operation   string   `json:"operation"`
			Name        string   `json:"name"`
			Primary     string   `json:"primary_directory"`
			Directories []string `json:"directories"`
		}
		params := make(map[string]any)
		for _, key := range []string{"operation", "name", "primary_directory", "directories"} {
			if value, exists := lookupCanonicalActionParam(action, key); exists {
				params[key] = value
			}
		}
		raw, err := json.Marshal(params)
		if err != nil || json.Unmarshal(raw, &request) != nil {
			op.Feedback("invalid workspace parameters: operation, name and primary_directory must be strings; directories must be a string array")
			return
		}
		if request.Operation == "create" || request.Operation == "update" {
			if err := interaction.ValidateSchema(workspaceDirectoriesSchema, params["directories"]); err != nil {
				op.Feedback("directories must be an explicit array of directory paths; use [] to keep only primary_directory")
				return
			}
		}
		workspace, err := cfg.ManageAIWorkSpace(request.Operation, request.Name, request.Primary, request.Directories)
		if err != nil {
			op.Feedback(fmt.Sprintf("workspace %s failed: %v", request.Operation, err))
			return
		}
		raw, _ = json.Marshal(workspace)
		op.Feedback(string(raw))
	},
}

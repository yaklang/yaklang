package buildinaitools

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/mcp/mcpclient"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

const mcpManagementName = "manage_mcp_server"

//go:embed manage_mcp_server_usage.txt
var mcpManagementUsage string

// The catalogue and session share the same schema. Only a session-bound
// callback can access the registry, including for read-only operations.
func newMCPManagementTool(s *MCPServerSession) *aitool.Tool {
	stringMap := map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}}
	tool, err := aitool.New(mcpManagementName,
		aitool.WithDescription("Manage the MCP server registry shared with Yakit. op=add saves and connects a new enabled server and lists its mounted tools, op=delete disconnects and removes an exact server and its cached tools, op=list shows enabled and disabled servers with pagination."),
		aitool.WithVerboseName("Manage MCP Servers"), aitool.WithVerboseNameZh("管理 MCP 服务器"),
		aitool.WithKeywords([]string{"mcp", "server", "add", "delete", "list", "registry", "服务器", "添加", "删除", "管理"}),
		aitool.WithUsage(mcpManagementUsage),
		aitool.WithStringParam("op", aitool.WithParam_Required(true), aitool.WithParam_EnumString("add", "delete", "list"), aitool.WithParam_Description("add / delete / list")),
		aitool.WithStringParam("name", aitool.WithParam_Description("add/delete 的精确服务器名称")),
		aitool.WithStringParam("type", aitool.WithParam_Description("add 时必填：stdio / sse / streamable_http")),
		aitool.WithStringParam("endpoint", aitool.WithParam_Description("add 时必填：stdio 完整命令行，或 HTTP/SSE URL")),
		aitool.WithRawParam("env", stringMap, aitool.WithParam_Description("stdio 环境变量对象，值为字符串")),
		aitool.WithRawParam("headers", stringMap, aitool.WithParam_Description("HTTP 请求头对象，值为字符串")),
		aitool.WithBoolParam("disabled", aitool.WithParam_Default(false), aitool.WithParam_Description("true 只保存禁用配置，默认 false（启用）")),
		aitool.WithStringParam("keyword", aitool.WithParam_Description("list 的名称/类型关键词")),
		aitool.WithIntegerParam("limit", aitool.WithParam_Default(20), aitool.WithParam_Description("list 每页条数，1..100")),
		aitool.WithIntegerParam("offset", aitool.WithParam_Default(0), aitool.WithParam_Description("list 偏移，使用 next_offset 续查")),
		aitool.WithNoRuntimeCallback(s.manageServer),
	)
	if err != nil {
		panic(err)
	}
	return tool
}

func (s *MCPServerSession) manageServer(ctx context.Context, params aitool.InvokeParams, stdout, _ io.Writer) (any, error) {
	if s == nil || s.manager == nil || s.db == nil || s.ctx == nil || s.ctx.Err() != nil || s.manager.DisallowMCPServers() {
		return nil, errors.New("MCP server management requires an MCP-enabled agent session")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var result any
	op, name := params.GetString("op"), strings.TrimSpace(params.GetString("name"))
	switch op {
	case "list":
		limit := 20
		if _, set := params["limit"]; set {
			limit = params.GetInteger("limit")
		}
		page, err := mcpclient.ListServers(params.GetString("keyword"), mcpclient.WithDatabase(s.db),
			mcpclient.WithLimit(limit), mcpclient.WithOffset(params.GetInteger("offset")))
		if err != nil {
			return nil, err
		}
		result = page
	case "add", "delete":
		if name == "" {
			return nil, errors.New("MCP server name is required")
		}
		b := s.binding(name)
		b.Lock()
		defer b.Unlock()
		if op == "delete" {
			s.unmountLocked(b, name)
			if err := mcpclient.DeleteServer(name, mcpclient.WithDatabase(s.db)); err != nil {
				return nil, err
			}
			result = map[string]any{"op": op, "name": name, "deleted": true}
		} else {
			added, err := s.addServerLocked(b, name, params)
			if err != nil {
				return nil, err
			}
			result = added
		}
	default:
		return nil, errors.New("unsupported op; use add, delete or list")
	}
	return nil, json.NewEncoder(stdout).Encode(result)
}

// Preserve errors.Is/As for diagnostics without exposing credentials in
// transport URLs, stdio commands or database error messages to the model.
type mcpManagementError struct {
	message string
	cause   error
}

func (e *mcpManagementError) Error() string { return e.message }
func (e *mcpManagementError) Unwrap() error { return e.cause }

func (s *MCPServerSession) addServerLocked(b *mcpBinding, name string, params aitool.InvokeParams) (map[string]any, error) {
	for _, key := range []string{"env", "headers"} {
		if v, ok := params[key]; ok {
			switch v.(type) {
			case map[string]any, aitool.InvokeParams, map[string]string:
				continue // mcpclient validates keys and values.
			}
			return nil, fmt.Errorf("%s must be a JSON object with string values", key)
		}
	}
	disabled := params.GetBool("disabled")
	added, err := mcpclient.AddServer(name, params.GetString("type"), params.GetString("endpoint"),
		mcpclient.WithDatabase(s.db), mcpclient.WithEnabled(!disabled),
		mcpclient.WithEnv(params.GetObject("env")), mcpclient.WithHeaders(params.GetObject("headers")))
	if err != nil {
		return nil, err
	}
	result := map[string]any{"op": "add", "server": added}
	if disabled {
		return result, nil
	}
	tools, err := s.mountLocked(b, name)
	if err != nil {
		// Other sessions share the registry. A replacement with this name
		// must never be removed as compensation for our failed add.
		mountErr := &mcpManagementError{"MCP connection or tool discovery failed", err}
		if rollbackErr := yakit.DeleteMCPServer(s.db, int64(added.ID)); rollbackErr != nil {
			return nil, errors.Join(mountErr, &mcpManagementError{"MCP registration rollback failed", rollbackErr})
		}
		return nil, mountErr
	}
	if s.recordDocumentation != nil && len(tools) > 0 {
		if _, text := tools[0].MCPDocumentation(); text != "" {
			s.recordDocumentation(name, text)
		}
	}
	items := make([]map[string]string, 0, len(tools))
	for _, t := range tools {
		items = append(items, map[string]string{"name": t.Name, "description": aitool.LimitMCPDisplayText(t.Description, 512)})
	}
	result["tools"] = items
	result["next"] = "Load a listed name with require_tool, then call it with directly_call_tool."
	return result, nil
}

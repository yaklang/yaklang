package aicommon

import (
	"context"
	"fmt"
	"io"
	"math"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools"
)

// Review the actual tool and its arguments. A new registry connection would
// lose server-side session state and the calling task's elicitation handler.
func bindMCPSessionTool(mgr *buildinaitools.AiToolManager, wrapper *aitool.Tool, params aitool.InvokeParams) (*aitool.Tool, aitool.InvokeParams, error) {
	remote, _ := params["remote_tool"].(string)
	server := params.GetString("server_name")
	if mgr == nil || mgr.DisallowMCPServers() || remote == "" || server == "" {
		return wrapper, params, nil
	}
	enabled, err := mgr.GetEnableTools()
	if err != nil {
		return nil, nil, err
	}
	for _, tool := range enabled {
		if !tool.MatchesMCPSession(server, remote) || tool.Callback == nil {
			continue
		}
		var args aitool.InvokeParams
		switch v := params["arguments"].(type) {
		case nil:
			args = aitool.InvokeParams{}
		case map[string]any:
			args = v
		case aitool.InvokeParams:
			args = v
		default:
			return nil, nil, fmt.Errorf("MCP arguments must be a JSON object")
		}
		seconds := 30.0
		if _, ok := params["timeout"]; ok {
			seconds = params.GetFloat("timeout")
		}
		timeout := time.Duration(seconds * float64(time.Second))
		if math.IsNaN(seconds) || timeout <= 0 || seconds > 3600 {
			return nil, nil, fmt.Errorf("MCP timeout must be greater than 0 and at most 3600 seconds")
		}
		if valid, problems := tool.ValidateParams(args); !valid {
			return nil, nil, fmt.Errorf("%s: %s", tool.Name, strings.Join(problems, "; "))
		}
		// Keep invocation limits local. Other calls may share the same tool.
		bound := *tool
		bound.Callback = func(ctx context.Context, args aitool.InvokeParams, runtime *aitool.ToolRuntimeConfig, stdout, stderr io.Writer) (any, error) {
			return tool.Callback(aitool.WithMCPCallTimeout(ctx, timeout), args, runtime, stdout, stderr)
		}
		return &bound, args, nil
	}
	return wrapper, params, nil
}

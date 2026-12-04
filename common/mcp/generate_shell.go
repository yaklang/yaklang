package mcp

import (
	"context"

	"github.com/go-viper/mapstructure/v2"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/shellmeta"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

var shellToolMeta *shellmeta.Meta

func init() {
	meta, err := shellmeta.Load()
	if err != nil {
		log.Errorf("load shell tool metadata failed: %v", err)
		return
	}
	shellToolMeta = meta

	programs, err := shellmeta.Programs()
	if err != nil {
		log.Warnf("load shell program list failed: %v", err)
	}
	shells, err := shellmeta.Shells()
	if err != nil {
		log.Warnf("load shell type list failed: %v", err)
	}

	programOptions := []mcp.PropertyOption{
		mcp.Description(meta.ProgramDescription),
		mcp.Required(),
	}
	if len(programs) > 0 {
		programOptions = append(programOptions, mcp.EnumString(programs...))
	}
	shellOptions := []mcp.PropertyOption{
		mcp.Description(meta.ShellDescription),
		mcp.Required(),
	}
	if len(shells) > 0 {
		shellOptions = append(shellOptions, mcp.EnumString(shells...))
	}

	// The static i18n table cannot hold this entry because both the tool name
	// and its descriptions must stay out of the binary as plaintext. Register
	// the equivalent entry at runtime from the embedded metadata instead.
	builtinToolDescriptionI18n[meta.Tool] = schema.NewI18n(meta.I18nZh, meta.I18nEn)

	AddGlobalToolSet(meta.Toolset,
		WithTool(mcp.NewTool(meta.Tool,
			mcp.WithDescription(meta.Description),
			mcp.WithString("program", programOptions...),
			mcp.WithString("shellType", shellOptions...),
			mcp.WithString("ip",
				mcp.Description(meta.IPDescription),
				mcp.Required(),
			),
			mcp.WithNumber("port",
				mcp.Description(meta.PortDescription),
				mcp.Required(),
				mcp.Min(1),
				mcp.Max(65535),
			),
		), handleGenerateShellCommand),
	)
}

func handleGenerateShellCommand(s *MCPServer) server.ToolHandlerFunc {
	return func(
		ctx context.Context,
		request mcp.CallToolRequest,
	) (*mcp.CallToolResult, error) {
		var req ypb.GenerateReverseShellCommandRequest
		err := mapstructure.Decode(request.Params.Arguments, &req)
		if err != nil {
			return nil, utils.Wrap(err, "invalid argument")
		}
		req.CmdType = "All"
		req.System = "All"
		rsp, err := s.grpcClient.GenerateReverseShellCommand(ctx, &req)
		if err != nil {
			message := "failed to generate command"
			if shellToolMeta != nil && shellToolMeta.Error != "" {
				message = shellToolMeta.Error
			}
			return nil, utils.Wrap(err, message)
		}
		return NewCommonCallToolResult(rsp.Result)
	}
}

package mcp

import (
	"context"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

func handleQueryWebFuzzerExecutionResult(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if err := s.ensureLocalClient(); err != nil {
			return nil, err
		}
		var args struct {
			TaskID int64 `mapstructure:"taskId"`
			Limit  int64 `mapstructure:"limit"`
		}
		if err := decodeWebFuzzerArguments(request.Params.Arguments, &args); err != nil {
			return nil, err
		}
		if args.TaskID < 1 {
			return nil, utils.Error("taskId must be positive")
		}
		if args.Limit == 0 {
			args.Limit = 10
		}
		if args.Limit < 1 || args.Limit > 100 {
			return nil, utils.Error("limit must be between 1 and 100")
		}
		db := s.getProjectDatabase()
		if db == nil {
			return nil, utils.Error("project database is unavailable")
		}
		task, err := yakit.GetWebFuzzerTaskById(db, int(args.TaskID))
		if err != nil {
			if gorm.IsRecordNotFoundError(err) {
				return nil, utils.Errorf("Web Fuzzer task %d was not found", args.TaskID)
			}
			return nil, utils.Wrap(err, "query Web Fuzzer task")
		}
		responses, err := yakit.QueryWebFuzzerResponsesByTaskId(db, int64(task.ID), int(args.Limit))
		if err != nil {
			return nil, utils.Wrap(err, "query Web Fuzzer responses")
		}
		summaries := make([]map[string]any, 0, len(responses))
		for _, response := range responses {
			summaries = append(summaries, map[string]any{
				"responseId":  response.ID,
				"ok":          response.OK,
				"statusCode":  response.StatusCode,
				"durationMs":  response.DurationMs,
				"url":         response.Url,
				"storedBytes": len(response.Content),
			})
		}
		return NewCommonCallToolResult(map[string]any{
			"taskId":            task.ID,
			"ok":                task.Ok,
			"reason":            task.Reason,
			"totalResponses":    task.HTTPFlowTotal,
			"successResponses":  task.HTTPFlowSuccessCount,
			"failedResponses":   task.HTTPFlowFailedCount,
			"returnedResponses": len(summaries),
			"responses":         summaries,
		})
	}
}

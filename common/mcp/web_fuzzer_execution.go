package mcp

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

func handleEngineWebFuzzerExecution(mode ServerMode, sequence bool) ToolHandlerWrapperFunc {
	return func(s *MCPServer) server.ToolHandlerFunc {
		return func(ctx context.Context, call mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			plan := &webFuzzerEnginePlan{ExecutionID: uuid.NewString()}
			// Hold the writer only while flushing and capturing one immutable snapshot.
			// Network execution must not hold the editor's UI lock or the 20s handoff deadline.
			prepare := withWebFuzzerWrite(mode, func(s *MCPServer) server.ToolHandlerFunc {
				return func(ctx context.Context, call mcp.CallToolRequest) (*mcp.CallToolResult, error) {
					if err := plan.prepare(ctx, s, call, sequence); err != nil {
						return nil, err
					}
					op := ctx.Value(workspaceWriteKey{}).(*workspaceWrite)
					if op.handoff != nil {
						sync := op.handoff.Finish(plan.Revision, "")
						if sync != "synced" {
							return webFuzzerRejection(map[string]any{"code": "WORKSPACE_SYNC_FAILED", "uiSync": sync, "executed": false})
						}
					}
					return NewCommonCallToolResult(map[string]any{"workspaceRevision": plan.Revision})
				}
			})
			result, err := prepare(s)(ctx, call)
			if err != nil || result.IsError {
				return result, err
			}
			if err := s.ensureLocalClient(); err != nil {
				return nil, err
			}
			if db := s.getProjectDatabase(); db == nil || yakit.WebFuzzerProjectID(db) != plan.ProjectID {
				return nil, fmt.Errorf("project changed before execution")
			}
			return plan.execute(ctx, s.grpcClient, sequence)
		}
	}
}

func handleWebFuzzerEditorRequired(_ *MCPServer) server.ToolHandlerFunc {
	return func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return webFuzzerRejection(map[string]any{
			"code": "INTERACTIVE_MODE_REQUIRED", "message": "This tool requires interactive mode and a connected Yakit editor.",
			"retryable": false,
		})
	}
}

func handleExecuteWebFuzzerTab(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if err := s.ensureLocalClient(); err != nil {
			return nil, err
		}
		var args struct {
			TabID           string   `mapstructure:"tabId"`
			TimeoutSeconds  int64    `mapstructure:"timeoutSeconds"`
			MinDelaySeconds *float64 `mapstructure:"minDelaySeconds"`
			MaxDelaySeconds *float64 `mapstructure:"maxDelaySeconds"`
		}
		if err := decodeWebFuzzerArguments(request.Params.Arguments, &args); err != nil {
			return nil, err
		}
		if (args.MinDelaySeconds == nil) != (args.MaxDelaySeconds == nil) {
			return nil, utils.Error("minDelaySeconds and maxDelaySeconds must be supplied together for execution overrides")
		}
		if args.MinDelaySeconds != nil {
			if err := validateWebFuzzerDelay(*args.MinDelaySeconds, *args.MaxDelaySeconds); err != nil {
				return nil, err
			}
		}
		if !yakit.WebFuzzerEditorConnected() {
			return editorUnavailable()
		}
		state, err := loadWebFuzzerState(ctx, s)
		if err != nil {
			return nil, err
		}
		item, err := state.requireTab(args.TabID)
		if err != nil {
			return nil, err
		}
		pageID := item.Config.GetPageId()
		timeout := args.TimeoutSeconds
		if timeout == 0 {
			timeout = 60
		}
		if timeout < 1 || timeout > 300 {
			return nil, utils.Error("timeoutSeconds must be between 1 and 300")
		}
		db := s.getProjectDatabase()
		if db == nil {
			return nil, utils.Error("project database is unavailable")
		}
		if state.snapshot.ProjectID != yakit.WebFuzzerProjectID(db) {
			return nil, utils.Error("project changed before execution")
		}
		executionID := uuid.NewString()
		startedAt := time.Now()
		if !yakit.SendWebFuzzerExecution(yakit.WebFuzzerExecutionPush{
			ProjectID: state.snapshot.ProjectID, ExecutionID: executionID, PageID: pageID,
			ExpiresAt:       startedAt.Add(time.Duration(timeout) * time.Second).UnixMilli(),
			MinDelaySeconds: args.MinDelaySeconds, MaxDelaySeconds: args.MaxDelaySeconds,
		}) {
			return editorUnavailable()
		}
		task, err := waitForWebFuzzerExecution(ctx, db, pageID, executionID, time.Duration(timeout)*time.Second)
		if err != nil {
			return nil, err
		}
		result := map[string]any{
			"operation":        "completed",
			"executionId":      executionID,
			"tabId":            pageID,
			"taskId":           task.ID,
			"elapsedMs":        time.Since(startedAt).Milliseconds(),
			"ok":               task.Ok,
			"reason":           task.Reason,
			"totalResponses":   task.HTTPFlowTotal,
			"successResponses": task.HTTPFlowSuccessCount,
			"failedResponses":  task.HTTPFlowFailedCount,
		}
		if state.snapshot.ProjectID != yakit.WebFuzzerProjectID(db) {
			result["projectChanged"] = true
		}
		return NewCommonCallToolResult(result)
	}
}

func waitForWebFuzzerExecution(ctx context.Context, db *gorm.DB, pageID, executionID string, timeout time.Duration) (*schema.WebFuzzerTask, error) {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		task, err := yakit.GetLatestWebFuzzerTaskByFuzzerIndex(db, executionID, pageID)
		if err == nil {
			return task, nil
		}
		if !gorm.IsRecordNotFoundError(err) {
			return nil, utils.Wrap(err, "query Web Fuzzer execution")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return nil, utils.Errorf("Web Fuzzer execution %s did not finish within %s; ensure a compatible Yakit UI is connected", executionID, timeout)
		case <-ticker.C:
		}
	}
}

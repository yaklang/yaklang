package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/grpc/metadata"
)

type webFuzzerEngineArgs struct {
	TabID           string
	GroupID         string
	TimeoutSeconds  int64
	MinDelaySeconds *float64
	MaxDelaySeconds *float64
}

type webFuzzerEngineStep struct {
	ID      string
	TabID   string
	Request *ypb.FuzzerRequest
}

type webFuzzerEnginePlan struct {
	DB          *gorm.DB
	ProjectID   string
	Revision    string
	ExecutionID string
	GroupID     string
	Timeout     time.Duration
	Steps       []webFuzzerEngineStep
}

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

func (plan *webFuzzerEnginePlan) prepare(ctx context.Context, s *MCPServer, call mcp.CallToolRequest, sequence bool) error {
	var args webFuzzerEngineArgs
	if err := decodeWebFuzzerArguments(call.Params.Arguments, &args); err != nil {
		return err
	}
	if args.TimeoutSeconds == 0 {
		args.TimeoutSeconds = 60
	}
	if args.TimeoutSeconds < 1 || args.TimeoutSeconds > 300 {
		return fmt.Errorf("timeoutSeconds must be between 1 and 300")
	}
	if (args.MinDelaySeconds == nil) != (args.MaxDelaySeconds == nil) {
		return fmt.Errorf("minDelaySeconds and maxDelaySeconds must be supplied together")
	}
	if args.MinDelaySeconds != nil {
		if err := validateWebFuzzerDelay(*args.MinDelaySeconds, *args.MaxDelaySeconds); err != nil {
			return err
		}
	}
	state, err := loadWebFuzzerSnapshot(ctx, s, sequence)
	if err != nil {
		return err
	}
	plan.DB, plan.Revision = state.write.db, state.snapshot.Revision
	plan.ProjectID = state.snapshot.ProjectID
	plan.Timeout = time.Duration(args.TimeoutSeconds) * time.Second
	if sequence {
		if args.TabID != "" {
			return fmt.Errorf("use groupId for a sequence")
		}
		if _, err := state.requireGroup(args.GroupID); err != nil {
			return err
		}
		plan.GroupID = args.GroupID
		sequences, err := savedSequences(state.snapshot.Sequence)
		if err != nil {
			return err
		}
		for _, saved := range sequences {
			if saved.groupID != args.GroupID {
				continue
			}
			seen := make(map[string]bool)
			for _, fields := range saved.steps {
				id, tab := sequenceString(fields, "id"), sequenceString(fields, "pageId")
				if id == "" || seen[id] || tab == "" {
					return fmt.Errorf("sequence contains an unbound draft or missing/duplicate stepId")
				}
				seen[id] = true
				var inheritance struct {
					InheritCookies   bool
					InheritVariables bool
				}
				raw, _ := json.Marshal(fields)
				if err := json.Unmarshal(raw, &inheritance); err != nil {
					return err
				}
				if err := plan.addStep(s, state, args, id, tab, inheritance.InheritCookies, inheritance.InheritVariables); err != nil {
					return err
				}
			}
		}
		if len(plan.Steps) == 0 {
			return fmt.Errorf("no saved sequence for groupId %q", args.GroupID)
		}
		return nil
	}
	if args.GroupID != "" {
		return fmt.Errorf("use tabId for a tab")
	}
	return plan.addStep(s, state, args, "", args.TabID, false, false)
}

func (plan *webFuzzerEnginePlan) addStep(s *MCPServer, state *webFuzzerState, args webFuzzerEngineArgs, stepID, tabID string, cookies, variables bool) error {
	item, err := state.requireTab(tabID)
	if err != nil {
		return err
	}
	if plan.GroupID != "" && item.Item.GroupID != plan.GroupID {
		return fmt.Errorf("step %q references a tab outside its group", stepID)
	}
	request, err := savedWebFuzzerRequest(s, item)
	if err != nil {
		return err
	}
	if plan.GroupID != "" && request.BrowserExtensionDeviceId != "" {
		return fmt.Errorf("step %q uses a browser transformation, which is unsupported for Sequence execution", stepID)
	}
	request.FuzzerIndex = plan.ExecutionID
	if stepID != "" {
		request.FuzzerIndex += "/" + stepID
	}
	request.InheritCookies, request.InheritVariables = cookies, variables
	if args.MinDelaySeconds != nil {
		request.DelayMinSeconds, request.DelayMaxSeconds = *args.MinDelaySeconds, *args.MaxDelaySeconds
	}
	plan.Steps = append(plan.Steps, webFuzzerEngineStep{ID: stepID, TabID: tabID, Request: request})
	return nil
}

func (plan *webFuzzerEnginePlan) execute(ctx context.Context, client ypb.YakClient, sequence bool) (*mcp.CallToolResult, error) {
	run, cancel := context.WithTimeout(ctx, plan.Timeout)
	defer cancel()
	if plan.ProjectID != "" {
		run = metadata.AppendToOutgoingContext(run, yakit.WebFuzzerProjectHeader, plan.ProjectID)
	}
	started := time.Now()
	total, success, failed := 0, 0, 0
	responses := make([]map[string]any, 0, 10)
	taskIDs := make(map[string]map[int64]bool)
	for _, step := range plan.Steps {
		taskIDs[step.Request.FuzzerIndex] = make(map[int64]bool)
	}
	record := func(response *ypb.FuzzerResponse, index string) {
		if ids := taskIDs[index]; ids != nil && response.TaskId > 0 {
			ids[response.TaskId] = true
		}
		total++
		if response.Ok {
			success++
		} else {
			failed++
		}
		if len(responses) < 10 {
			responses = append(responses, map[string]any{
				"taskId": response.TaskId, "ok": response.Ok, "statusCode": response.StatusCode,
				"reason": response.Reason, "url": response.Url, "durationMs": response.TotalDurationMs,
			})
		}
	}
	var executionErr error
	if sequence {
		requests := make([]*ypb.FuzzerRequest, len(plan.Steps))
		for i, step := range plan.Steps {
			requests[i] = step.Request
		}
		stream, err := client.HTTPFuzzerSequence(run, &ypb.FuzzerRequests{Requests: requests})
		executionErr = err
		if err == nil {
			for {
				response, err := stream.Recv()
				if err != nil {
					executionErr = err
					break
				}
				if response.Response != nil {
					record(response.Response, response.GetRequest().GetFuzzerIndex())
				}
			}
		}
	} else {
		stream, err := client.HTTPFuzzer(run, plan.Steps[0].Request)
		executionErr = err
		if err == nil {
			for {
				response, err := stream.Recv()
				if err != nil {
					executionErr = err
					break
				}
				record(response, plan.Steps[0].Request.FuzzerIndex)
			}
		}
	}
	if errors.Is(executionErr, io.EOF) {
		executionErr = nil
	}
	result := map[string]any{
		"operation": "completed", "executionId": plan.ExecutionID, "workspaceRevision": plan.Revision,
		"elapsedMs": time.Since(started).Milliseconds(), "ok": executionErr == nil && failed == 0,
		"totalResponses": total, "successResponses": success, "failedResponses": failed, "responses": responses, "reason": "",
	}
	reports := make([]map[string]any, 0, len(plan.Steps))
	for _, step := range plan.Steps {
		var tasks []*schema.WebFuzzerTask
		err := plan.DB.Where("fuzzer_index = ? AND fuzzer_tab_index = ?", step.Request.FuzzerIndex, step.TabID).Order("id ASC").Find(&tasks).Error
		if err != nil && executionErr == nil {
			executionErr = err
		}
		ids := taskIDs[step.Request.FuzzerIndex]
		for _, task := range tasks {
			ids[int64(task.ID)] = true
			if !task.Ok {
				result["ok"] = false
				result["reason"] = task.Reason
			}
		}
		ordered := make([]int64, 0, len(ids))
		for id := range ids {
			ordered = append(ordered, id)
		}
		slices.Sort(ordered)
		reports = append(reports, map[string]any{"stepId": step.ID, "tabId": step.TabID, "taskIds": ordered})
		if !sequence {
			result["tabId"] = step.TabID
			if len(ordered) > 0 {
				result["taskId"] = ordered[0]
			}
		}
	}
	if sequence {
		result["groupId"], result["steps"] = plan.GroupID, reports
	}
	// Task IDs are local to the project that created them.
	if plan.ProjectID != "" && yakit.WebFuzzerProjectID(plan.DB) != plan.ProjectID {
		result["projectChanged"] = true
	}
	if executionErr != nil {
		result["operation"], result["ok"], result["reason"] = "failed", false, executionErr.Error()
		if run.Err() != nil {
			result["operation"] = "cancelled"
		}
		return webFuzzerRejection(result)
	}
	return NewCommonCallToolResult(result)
}

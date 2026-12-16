package mcp

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// Keep stream counters separate from step outcomes. The history lookup
// also covers tasks that did not emit any responses.
type webFuzzerRunResult struct {
	plan            *webFuzzerEnginePlan
	sequence        bool
	started         time.Time
	steps           map[string]*webFuzzerStepResult
	success, failed int
	responses       []map[string]any
}

const webFuzzerResponseSampleSize = 10

func newWebFuzzerRunResult(plan *webFuzzerEnginePlan, sequence bool) *webFuzzerRunResult {
	report := &webFuzzerRunResult{
		plan:      plan,
		sequence:  sequence,
		started:   time.Now(),
		steps:     make(map[string]*webFuzzerStepResult, len(plan.Steps)),
		responses: make([]map[string]any, 0, webFuzzerResponseSampleSize),
	}
	for _, step := range plan.Steps {
		report.steps[step.Request.FuzzerIndex] = &webFuzzerStepResult{taskIDs: make(map[int64]bool)}
	}
	return report
}

func (report *webFuzzerRunResult) record(response *ypb.FuzzerResponse, step *webFuzzerStepResult) {
	step.responded = true
	if response.TaskId > 0 {
		step.taskIDs[response.TaskId] = true
	}
	if response.Ok {
		report.success++
	} else {
		step.fail(response.Reason)
		report.failed++
	}
	if len(report.responses) < webFuzzerResponseSampleSize {
		report.responses = append(report.responses, map[string]any{
			"taskId": response.TaskId, "ok": response.Ok, "statusCode": response.StatusCode,
			"reason": response.Reason, "url": response.Url, "durationMs": response.TotalDurationMs,
		})
	}
}

func (report *webFuzzerRunResult) finish(run context.Context, executionErr error) (*mcp.CallToolResult, error) {
	// A cancelled stream may close with a clean EOF, including after an
	// error response. Do not report completion when the caller has cancelled.
	if executionErr == nil {
		executionErr = run.Err()
	}
	plan := report.plan
	result := map[string]any{
		"operation":         "completed",
		"executionId":       plan.ExecutionID,
		"workspaceRevision": plan.Revision,
		"elapsedMs":         time.Since(report.started).Milliseconds(),
		"ok":                executionErr == nil && report.failed == 0,
		"totalResponses":    report.success + report.failed,
		"successResponses":  report.success,
		"failedResponses":   report.failed,
		"responses":         report.responses,
		"reason":            "",
	}
	executionErr = report.addStepResults(result, executionErr)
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
	if report.sequence && result["ok"] == false {
		return webFuzzerRejection(result)
	}
	return NewCommonCallToolResult(result)
}

func (report *webFuzzerRunResult) addStepResults(result map[string]any, executionErr error) error {
	plan := report.plan
	var incomplete, stepFailure string
	var skipped bool
	reports := make([]map[string]any, 0, len(plan.Steps))
	for _, step := range plan.Steps {
		outcome := report.steps[step.Request.FuzzerIndex]
		ordered, err := outcome.mergeHistory(plan.DB, step)
		if err != nil && executionErr == nil {
			executionErr = err
		}
		status, reason := outcome.outcome(executionErr != nil)
		if !report.sequence {
			result["tabId"] = step.TabID
			if len(ordered) > 0 {
				result["taskId"] = ordered[0]
			}
			if status == "failed" {
				result["ok"], result["reason"] = false, reason
			}
			continue
		}
		reports = append(reports, map[string]any{
			"stepId": step.ID, "tabId": step.TabID, "taskIds": ordered, "status": status, "reason": reason,
		})
		switch status {
		case "failed":
			if stepFailure == "" {
				stepFailure = fmt.Sprintf("step %s failed: %s", step.ID, reason)
			}
		case "not_executed":
			if incomplete == "" {
				incomplete = fmt.Sprintf("step %s was not executed: %s", step.ID, reason)
			}
		case "skipped":
			skipped = true
		}
	}
	if report.sequence {
		result["groupId"], result["steps"] = plan.GroupID, reports
		switch {
		case stepFailure != "":
			result["operation"], result["ok"], result["reason"] = "failed", false, stepFailure
		case incomplete != "":
			result["operation"], result["ok"], result["reason"] = "incomplete", false, incomplete
		case skipped:
			result["operation"] = "completed_with_skips"
		}
	}
	return executionErr
}

// A terminal frame describes all invocations of a step. A single successful
// response cannot clear another invocation's failure.
type webFuzzerStepResult struct {
	taskIDs        map[int64]bool
	responded      bool
	status, reason string
}

func (step *webFuzzerStepResult) fail(reason string) {
	if step.status != "failed" || step.reason == "" {
		step.status, step.reason = "failed", reason
	}
}

func (step *webFuzzerStepResult) terminal(status, reason string) {
	switch status {
	case "failed":
		step.fail(reason)
	case "completed", "skipped", "not_executed":
		if step.status == "" {
			step.status, step.reason = status, reason
		} else if step.status != "failed" && step.status != status {
			step.fail("conflicting step statuses")
		}
	default:
		step.fail("unrecognized step status")
	}
}

// History also contains filtered tasks that emitted no stream responses.
func (state *webFuzzerStepResult) mergeHistory(db *gorm.DB, step webFuzzerEngineStep) ([]int64, error) {
	var tasks []*schema.WebFuzzerTask
	err := db.Where("fuzzer_index = ? AND fuzzer_tab_index = ?", step.Request.FuzzerIndex, step.TabID).Order("id ASC").Find(&tasks).Error
	if err != nil {
		state.fail(err.Error())
	}
	ids := state.taskIDs
	for _, task := range tasks {
		ids[int64(task.ID)] = true
		if !task.Ok || task.HTTPFlowFailedCount > 0 {
			reason := task.Reason
			if task.Ok {
				reason = "one or more task responses failed"
			}
			state.fail(reason)
		}
	}
	ordered := make([]int64, 0, len(ids))
	for id := range ids {
		ordered = append(ordered, id)
	}
	slices.Sort(ordered)
	return ordered, err
}

func (step *webFuzzerStepResult) outcome(interrupted bool) (string, string) {
	switch step.status {
	case "":
		// Older streams have no terminal frames. EOF alone is never a skip.
		if step.responded || len(step.taskIDs) > 0 {
			if interrupted {
				return "failed", "stream ended before step completion was confirmed"
			}
			return "completed", ""
		}
		return "not_executed", "no step result or task was recorded"
	case "skipped", "not_executed":
		if step.responded || len(step.taskIDs) > 0 {
			return "failed", "step status conflicts with recorded execution"
		}
	case "failed":
		if step.reason == "" {
			return "failed", "step execution failed"
		}
	}
	return step.status, step.reason
}

func handleQueryWebFuzzerExecutionResult(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if err := s.ensureLocalClient(); err != nil {
			return nil, err
		}
		var args struct {
			TaskID          int64 `mapstructure:"taskId"`
			Limit           *int  `mapstructure:"limit"`
			AfterResponseID int64 `mapstructure:"afterResponseId"`
		}
		if err := decodeWebFuzzerArguments(request.Params.Arguments, &args); err != nil {
			return nil, err
		}
		if args.TaskID < 1 {
			return nil, utils.Error("taskId must be positive")
		}
		limit := 10
		if args.Limit != nil {
			limit = *args.Limit
		}
		if limit < 1 || limit > 100 {
			return nil, utils.Error("limit must be between 1 and 100")
		}
		if args.AfterResponseID < 0 {
			return nil, utils.Error("afterResponseId must be nonnegative")
		}
		db := s.getProjectDatabase()
		if db == nil {
			return nil, utils.Error("project database is unavailable")
		}
		task, err := yakit.GetWebFuzzerTaskSummary(db, int(args.TaskID))
		if err != nil {
			if gorm.IsRecordNotFoundError(err) {
				return nil, utils.Errorf("Web Fuzzer task %d was not found", args.TaskID)
			}
			return nil, utils.Wrap(err, "query Web Fuzzer task")
		}
		summaries, more, err := yakit.QueryWebFuzzerResponseSummaries(db, task.ID, args.AfterResponseID, limit)
		if err != nil {
			return nil, utils.Wrap(err, "query Web Fuzzer responses")
		}
		result := map[string]any{
			"taskId":            task.ID,
			"ok":                task.Ok,
			"reason":            task.Reason,
			"totalResponses":    task.HTTPFlowTotal,
			"successResponses":  task.HTTPFlowSuccessCount,
			"failedResponses":   task.HTTPFlowFailedCount,
			"returnedResponses": len(summaries),
			"responses":         summaries,
		}
		if more {
			result["nextAfterResponseId"] = summaries[len(summaries)-1].ID
		}
		return NewCommonCallToolResult(result)
	}
}

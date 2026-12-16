package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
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
	report := newWebFuzzerRunResult(plan, sequence)
	var executionErr error
	if sequence {
		requests := make([]*ypb.FuzzerRequest, len(plan.Steps))
		for i, step := range plan.Steps {
			requests[i] = step.Request
		}
		stream, err := client.HTTPFuzzerSequence(run, &ypb.FuzzerRequests{Requests: requests, ReportStepStatus: true})
		executionErr = err
		if err == nil {
			for {
				response, err := stream.Recv()
				if err != nil {
					executionErr = err
					break
				}
				step := report.steps[response.GetRequest().GetFuzzerIndex()]
				if step == nil {
					executionErr = fmt.Errorf("unrecognized sequence step")
					break
				}
				if response.StepStatus != "" {
					step.terminal(response.StepStatus, response.StepReason)
				}
				if response.Response != nil {
					report.record(response.Response, step)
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
				report.record(response, report.steps[plan.Steps[0].Request.FuzzerIndex])
			}
		}
	}
	if errors.Is(executionErr, io.EOF) {
		executionErr = nil
	}
	return report.finish(run, executionErr)
}

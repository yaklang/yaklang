package mcp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
)

func handleSetWebFuzzerSequence(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args struct {
			GroupID string
			Steps   []struct {
				StepID           string
				TabID            string
				Name             string
				InheritCookies   *bool
				InheritVariables *bool
			}
		}
		if err := decodeWebFuzzerArguments(request.Params.Arguments, &args); err != nil {
			return nil, err
		}
		if len(args.Steps) == 0 {
			return nil, fmt.Errorf("steps must be nonempty; use clear_web_fuzzer_sequence to clear")
		}
		state, sequences, index, err := readSequenceGroup(ctx, s, args.GroupID)
		if err != nil {
			return nil, err
		}
		existing := make(map[string]sequenceFields)
		if index >= 0 {
			for _, fields := range sequences[index].steps {
				id := sequenceString(fields, "id")
				if existing[id] != nil {
					return nil, fmt.Errorf("ambiguous sequence stepId %q", id)
				}
				existing[id] = fields
			}
		}
		rows := make([]sequenceFields, 0, len(args.Steps))
		seen := make(map[string]bool)
		for i, step := range args.Steps {
			tab, err := state.requireTab(step.TabID)
			if err != nil {
				return nil, err
			}
			if tab.Item.GroupID != args.GroupID {
				return nil, fmt.Errorf("tab %q is outside group %q", step.TabID, args.GroupID)
			}
			fields := sequenceFields{}
			if step.StepID != "" {
				fields = existing[step.StepID]
				if fields == nil {
					return nil, fmt.Errorf("stepId %q was not found in this sequence", step.StepID)
				}
			} else {
				step.StepID = uuid.NewString()
			}
			if seen[step.StepID] {
				return nil, fmt.Errorf("duplicate stepId %q", step.StepID)
			}
			seen[step.StepID] = true
			name := step.Name
			if name == "" {
				name = sequenceString(fields, "name")
			}
			if name == "" {
				name = fmt.Sprintf("Step %d", i+1)
			}
			label, err := sequenceLabel(name)
			if err != nil {
				return nil, err
			}
			fields["name"] = label
			for key, value := range map[string]string{"id": step.StepID, "pageId": step.TabID, "pageGroupId": args.GroupID, "pageName": tab.Item.Verbose} {
				fields[key], _ = json.Marshal(value)
			}
			delete(fields, "draft")
			for key, value := range map[string]*bool{"inheritCookies": step.InheritCookies, "inheritVariables": step.InheritVariables} {
				if value != nil {
					fields[key], _ = json.Marshal(*value)
				} else if _, ok := fields[key]; !ok {
					fields[key] = json.RawMessage("true")
				}
			}
			rows = append(rows, fields)
		}
		create := index < 0 || len(sequences[index].steps) == 0
		return editSequenceMetadata(ctx, s, args.GroupID, create, func(sequence *savedSequence) (string, error) {
			sequence.steps = rows
			return "", nil
		})
	}
}

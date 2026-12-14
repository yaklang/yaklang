package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf16"

	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

// Only display metadata crosses the MCP boundary. Retain the editor's original
// fields when changing a label, including fields a newer Yakit may have added.
type sequenceFields map[string]json.RawMessage

type savedSequence struct {
	groupID string
	fields  sequenceFields
	steps   []sequenceFields
}

func sequenceString(fields sequenceFields, key string) string {
	var value string
	_ = json.Unmarshal(fields[key], &value)
	return value
}

func savedSequences(raw string) ([]savedSequence, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var rows []sequenceFields
	if err := json.Unmarshal([]byte(raw), &rows); err != nil || rows == nil {
		return nil, fmt.Errorf("invalid Web Fuzzer sequence cache")
	}
	sequences := make([]savedSequence, len(rows))
	seen := make(map[string]bool)
	for i, row := range rows {
		id := sequenceString(row, "groupId")
		if id == "" || seen[id] {
			return nil, fmt.Errorf("missing or duplicate sequence groupId at index %d", i)
		}
		seen[id] = true
		var steps []sequenceFields
		if err := json.Unmarshal(row["cacheData"], &steps); err != nil || steps == nil {
			return nil, fmt.Errorf("invalid sequence steps in group %q", id)
		}
		sequences[i] = savedSequence{groupID: id, fields: row, steps: steps}
	}
	return sequences, nil
}

func (seq *savedSequence) rename(stepID, label string) error {
	if strings.TrimSpace(stepID) == "" {
		return fmt.Errorf("stepId is required")
	}
	label = strings.TrimSpace(label)
	if label == "" || len(utf16.Encode([]rune(label))) > 20 || strings.ContainsAny(label, "\r\n") {
		return fmt.Errorf("name must be a single line of 1 to 20 UTF-16 code units")
	}
	var target sequenceFields
	for _, step := range seq.steps {
		if sequenceString(step, "id") != stepID {
			continue
		}
		if target != nil {
			return fmt.Errorf("ambiguous sequence stepId %q", stepID)
		}
		target = step
	}
	if target == nil {
		return fmt.Errorf("sequence stepId %q not found", stepID)
	}
	target["name"], _ = json.Marshal(label)
	data, err := json.Marshal(seq.steps)
	if err != nil {
		return err
	}
	seq.fields["cacheData"] = data
	return nil
}

type sequencePage struct {
	Offset int
	Limit  *int
}

func (page sequencePage) bounds(total int) (int, int, error) {
	limit := 50
	if page.Limit != nil {
		limit = *page.Limit
	}
	if page.Offset < 0 || limit < 1 || limit > 500 {
		return 0, 0, fmt.Errorf("offset must be nonnegative and limit must be 1 to 500")
	}
	start := min(page.Offset, total)
	return start, min(start+limit, total), nil
}

func handleReadWebFuzzerSequences(single bool) ToolHandlerWrapperFunc {
	return func(s *MCPServer) server.ToolHandlerFunc {
		return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var page sequencePage
			groupID := ""
			if single {
				var args struct {
					GroupID string
					Page    sequencePage `mapstructure:",squash"`
				}
				if err := decodeWebFuzzerArguments(req.Params.Arguments, &args); err != nil {
					return nil, err
				}
				groupID, page = strings.TrimSpace(args.GroupID), args.Page
				if groupID == "" {
					return nil, fmt.Errorf("groupId is required")
				}
			} else if err := decodeWebFuzzerArguments(req.Params.Arguments, &page); err != nil {
				return nil, err
			}
			state, err := loadWebFuzzerSnapshot(ctx, s, true)
			if err != nil {
				return nil, err
			}
			sequences, err := savedSequences(state.snapshot.Sequence)
			if err != nil {
				return nil, err
			}
			result := map[string]any{"workspaceRevision": state.snapshot.Revision, "changedBy": state.snapshot.ChangedBy}
			if !single {
				items := []map[string]any{}
				for _, seq := range sequences {
					group, err := state.requireGroup(seq.groupID)
					if err != nil || len(seq.steps) == 0 {
						continue
					}
					items = append(items, map[string]any{"groupId": seq.groupID, "groupName": group.Item.Verbose, "stepCount": len(seq.steps)})
				}
				start, end, err := page.bounds(len(items))
				if err != nil {
					return nil, err
				}
				result["items"], result["total"] = items[start:end], len(items)
				return NewCommonCallToolResult(result)
			}
			group, err := state.requireGroup(groupID)
			if err != nil {
				return nil, err
			}
			var steps []sequenceFields
			for _, seq := range sequences {
				if seq.groupID == groupID {
					steps = seq.steps
					break
				}
			}
			start, end, err := page.bounds(len(steps))
			if err != nil {
				return nil, err
			}
			items := make([]map[string]any, 0, end-start)
			for _, step := range steps[start:end] {
				items = append(items, map[string]any{"stepId": sequenceString(step, "id"), "name": sequenceString(step, "name"), "tabId": sequenceString(step, "pageId")})
			}
			result["groupId"], result["groupName"] = groupID, group.Item.Verbose
			result["steps"], result["stepCount"] = items, len(steps)
			return NewCommonCallToolResult(result)
		}
	}
}

func handleRenameWebFuzzerSequenceStep(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args struct{ GroupID, StepID, Name string }
		if err := decodeWebFuzzerArguments(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		return editSequenceMetadata(ctx, s, args.GroupID, func(seq *savedSequence) error {
			return seq.rename(args.StepID, args.Name)
		})
	}
}

func handleClearWebFuzzerSequence(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args struct {
			GroupID string
			Confirm bool
		}
		if err := decodeWebFuzzerArguments(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		if !args.Confirm {
			return nil, fmt.Errorf("confirm must be true to clear a saved sequence")
		}
		return editSequenceMetadata(ctx, s, args.GroupID, func(seq *savedSequence) error {
			seq.fields = nil
			return nil
		})
	}
}

func editSequenceMetadata(ctx context.Context, s *MCPServer, groupID string, edit func(*savedSequence) error) (*mcp.CallToolResult, error) {
	groupID = strings.TrimSpace(groupID)
	if groupID == "" {
		return nil, fmt.Errorf("groupId is required")
	}
	state, err := loadWebFuzzerSnapshot(ctx, s, true)
	if err != nil {
		return nil, err
	}
	if _, err = state.requireGroup(groupID); err != nil {
		return nil, err
	}
	sequences, err := savedSequences(state.snapshot.Sequence)
	if err != nil {
		return nil, err
	}
	rows := make([]sequenceFields, 0, len(sequences))
	var found bool
	for _, seq := range sequences {
		if seq.groupID == groupID && len(seq.steps) > 0 {
			found = true
			if err := edit(&seq); err != nil {
				return nil, err
			}
		}
		if seq.fields != nil {
			rows = append(rows, seq.fields)
		}
	}
	if !found {
		return nil, fmt.Errorf("no saved sequence for groupId %q", groupID)
	}
	encoded, err := json.Marshal(rows)
	if err != nil {
		return nil, err
	}
	if err = state.write.checkProject(s); err != nil {
		return nil, err
	}
	state.revision, err = yakit.SaveWebFuzzerSequence(ctx, state.write.db, &state.snapshot, string(encoded), 0)
	if err != nil {
		return nil, err
	}
	return state.mutationResult(map[string]any{"persisted": true, "groupId": groupID})
}

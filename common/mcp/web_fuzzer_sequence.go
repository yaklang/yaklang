package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/google/uuid"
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

func (seq *savedSequence) index(stepID string) (int, error) {
	if strings.TrimSpace(stepID) == "" {
		return -1, fmt.Errorf("stepId is required")
	}
	index := -1
	for i, step := range seq.steps {
		if sequenceString(step, "id") != stepID {
			continue
		}
		if index >= 0 {
			return -1, fmt.Errorf("ambiguous sequence stepId %q", stepID)
		}
		index = i
	}
	if index < 0 {
		return -1, fmt.Errorf("sequence stepId %q not found", stepID)
	}
	return index, nil
}

func sequenceLabel(label string) (json.RawMessage, error) {
	label = strings.TrimSpace(label)
	if label == "" || len(utf16.Encode([]rune(label))) > 20 || strings.ContainsAny(label, "\r\n") {
		return nil, fmt.Errorf("name must be a single line of 1 to 20 UTF-16 code units")
	}
	return json.Marshal(label)
}

func (seq *savedSequence) rename(stepID, label string) error {
	i, err := seq.index(stepID)
	if err != nil {
		return err
	}
	name, err := sequenceLabel(label)
	if err != nil {
		return err
	}
	seq.steps[i]["name"] = name
	return nil
}

// A named, unbound row survives reload. Yakit's automatic empty row does not.
// Never accept raw configuration, references or client-supplied IDs for a draft.
func (seq *savedSequence) addDraft(label string) (string, error) {
	name, err := sequenceLabel(label)
	if err != nil {
		return "", err
	}
	id := uuid.NewString()
	rawID, _ := json.Marshal(id)
	group, _ := json.Marshal(seq.groupID)
	seq.steps = append(seq.steps, sequenceFields{
		"id": rawID, "name": name, "pageGroupId": group,
		"pageId": json.RawMessage("\"\""), "pageName": json.RawMessage("\"\""),
		"draft":          json.RawMessage("true"),
		"inheritCookies": json.RawMessage("false"), "inheritVariables": json.RawMessage("false"),
	})
	return id, nil
}

func isSequenceDraft(step sequenceFields) bool {
	return string(step["draft"]) == "true" && string(step["pageId"]) == "\"\""
}

func (seq *savedSequence) moveDraft(stepID, beforeID string) error {
	from, err := seq.index(stepID)
	if err != nil {
		return err
	}
	if !isSequenceDraft(seq.steps[from]) {
		return fmt.Errorf("only unbound drafts can be moved")
	}
	to := len(seq.steps)
	if beforeID != "" {
		to, err = seq.index(beforeID)
		if err != nil {
			return err
		}
	}
	if from == to || from+1 == to {
		return nil
	}
	step := seq.steps[from]
	if from < to {
		to--
	}
	seq.steps = slices.Delete(seq.steps, from, from+1)
	seq.steps = slices.Insert(seq.steps, to, step)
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
				item := map[string]any{"stepId": sequenceString(step, "id"), "name": sequenceString(step, "name"), "tabId": sequenceString(step, "pageId")}
				for _, key := range []string{"inheritCookies", "inheritVariables"} {
					if raw, exists := step[key]; exists {
						var enabled bool
						if err := json.Unmarshal(raw, &enabled); err != nil {
							return nil, fmt.Errorf("invalid %s for step %q", key, sequenceString(step, "id"))
						}
						item[key] = enabled
					}
				}
				if isSequenceDraft(step) {
					item["draft"] = true
				}
				items = append(items, item)
			}
			result["groupId"], result["groupName"] = groupID, group.Item.Verbose
			result["steps"], result["stepCount"] = items, len(steps)
			return NewCommonCallToolResult(result)
		}
	}
}

func handleNewSequenceDraft(create bool) ToolHandlerWrapperFunc {
	return func(s *MCPServer) server.ToolHandlerFunc {
		return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var args struct{ GroupID, Name string }
			if err := decodeWebFuzzerArguments(req.Params.Arguments, &args); err != nil {
				return nil, err
			}
			return editSequenceMetadata(ctx, s, args.GroupID, create, func(seq *savedSequence) (string, error) {
				return seq.addDraft(args.Name)
			})
		}
	}
}

func handleMoveSequenceDraft(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args struct{ GroupID, StepID, BeforeStepID string }
		if err := decodeWebFuzzerArguments(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		return editSequenceMetadata(ctx, s, args.GroupID, false, func(seq *savedSequence) (string, error) {
			return args.StepID, seq.moveDraft(args.StepID, args.BeforeStepID)
		})
	}
}

func handleRemoveSequenceStep(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args struct {
			GroupID, StepID string
			Confirm         bool
		}
		if err := decodeWebFuzzerArguments(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		if !args.Confirm {
			return nil, fmt.Errorf("confirm must be true to remove a saved step")
		}
		return editSequenceMetadata(ctx, s, args.GroupID, false, func(seq *savedSequence) (string, error) {
			i, err := seq.index(args.StepID)
			if err != nil {
				return "", err
			}
			seq.steps = slices.Delete(seq.steps, i, i+1)
			return args.StepID, nil
		})
	}
}

func handleRenameWebFuzzerSequenceStep(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args struct{ GroupID, StepID, Name string }
		if err := decodeWebFuzzerArguments(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		return editSequenceMetadata(ctx, s, args.GroupID, false, func(seq *savedSequence) (string, error) {
			return args.StepID, seq.rename(args.StepID, args.Name)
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
		return editSequenceMetadata(ctx, s, args.GroupID, false, func(seq *savedSequence) (string, error) {
			seq.steps = nil
			return "", nil
		})
	}
}

func readSequenceGroup(ctx context.Context, s *MCPServer, groupID string) (*webFuzzerState, []savedSequence, int, error) {
	if groupID == "" {
		return nil, nil, -1, fmt.Errorf("groupId is required")
	}
	state, err := loadWebFuzzerSnapshot(ctx, s, true)
	if err != nil {
		return nil, nil, -1, err
	}
	if _, err = state.requireGroup(groupID); err != nil {
		return nil, nil, -1, err
	}
	sequences, err := savedSequences(state.snapshot.Sequence)
	if err != nil {
		return nil, nil, -1, err
	}
	index := slices.IndexFunc(sequences, func(seq savedSequence) bool { return seq.groupID == groupID })
	return state, sequences, index, nil
}

// Serialize only the edited group's steps. Preserve unknown fields in both the
// group and its steps and leave the tab cache and all other groups untouched.
func editSequenceMetadata(ctx context.Context, s *MCPServer, groupID string, create bool, edit func(*savedSequence) (string, error)) (*mcp.CallToolResult, error) {
	groupID = strings.TrimSpace(groupID)
	state, sequences, index, err := readSequenceGroup(ctx, s, groupID)
	if err != nil {
		return nil, err
	}
	exists := index >= 0 && len(sequences[index].steps) > 0
	if create && exists {
		return nil, fmt.Errorf("group %q already has a saved sequence", groupID)
	}
	if !create && !exists {
		return nil, fmt.Errorf("no saved sequence for groupId %q", groupID)
	}
	if index < 0 {
		rawID, _ := json.Marshal(groupID)
		index = len(sequences)
		sequences = append(sequences, savedSequence{groupID: groupID, fields: sequenceFields{"groupId": rawID}})
	}
	seq := &sequences[index]
	stepID, err := edit(seq)
	if err != nil {
		return nil, err
	}
	if len(seq.steps) > 0 {
		seq.fields["cacheData"], err = json.Marshal(seq.steps)
		if err != nil {
			return nil, err
		}
	}
	rows := make([]sequenceFields, 0, len(sequences))
	for i, item := range sequences {
		if i != index || len(seq.steps) > 0 {
			rows = append(rows, item.fields)
		}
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
	result := map[string]any{"persisted": true, "groupId": groupID, "stepCount": len(seq.steps)}
	if stepID != "" {
		result["stepId"] = stepID
	}
	return state.mutationResult(result)
}

// Focusing a view synchronizes pending editor state but never saves a mutation.
func handleFocusWebFuzzerSequence(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args struct{ GroupID, StepID string }
		if err := decodeWebFuzzerArguments(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		groupID := strings.TrimSpace(args.GroupID)
		state, sequences, index, err := readSequenceGroup(ctx, s, groupID)
		if err != nil {
			return nil, err
		}
		if index < 0 || len(sequences[index].steps) == 0 {
			return nil, fmt.Errorf("no saved sequence for groupId %q", groupID)
		}
		seq := &sequences[index]
		if args.StepID == "" {
			args.StepID = sequenceString(seq.steps[0], "id")
		}
		if _, err = seq.index(args.StepID); err != nil {
			return nil, err
		}
		if state.write == nil || state.write.handoff == nil {
			return editorUnavailable()
		}
		if err := state.write.checkProject(s); err != nil {
			return nil, err
		}
		sync := state.write.handoff.FocusSequence(state.snapshot.Revision, groupID, args.StepID)
		result := map[string]any{"groupId": groupID, "stepId": args.StepID, "workspaceRevision": state.snapshot.Revision, "uiSync": sync}
		if sync != "synced" {
			result["code"] = "SEQUENCE_FOCUS_FAILED"
			result["message"] = "Yakit did not confirm the selected Sequence step."
			return webFuzzerRejection(result)
		}
		return NewCommonCallToolResult(result)
	}
}

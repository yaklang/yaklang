package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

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

// Inspect all saved rows, even when a page hides a draft or a broken reference.
// "bound" says nothing about the validity of a request or previous results.
func (state *webFuzzerState) sequenceSummary(seq savedSequence, groupName string) map[string]any {
	drafts, unresolved, invalidIDs := 0, 0, 0
	seen := make(map[string]int, len(seq.steps))
	for _, step := range seq.steps {
		seen[sequenceString(step, "id")]++
		if isSequenceDraft(step) {
			drafts++
		} else if state.sequenceTab(seq.groupID, sequenceString(step, "pageId")) == nil {
			unresolved++
		}
	}
	for id, occurrences := range seen {
		if strings.TrimSpace(id) == "" || occurrences > 1 {
			invalidIDs += occurrences
		}
	}
	status := "bound"
	switch {
	case len(seq.steps) == 0:
		status = "empty"
	case unresolved > 0 || invalidIDs > 0:
		status = "invalid"
	case drafts > 0:
		status = "draft"
	}
	return map[string]any{
		"groupId": seq.groupID, "groupName": groupName,
		"stepCount": len(seq.steps), "draftCount": drafts, "structureStatus": status,
		"unresolvedTabCount": unresolved, "invalidStepIdCount": invalidIDs,
	}
}

func (state *webFuzzerState) sequenceTab(groupID, tabID string) *webFuzzerStoredItem {
	tab := state.ByID[tabID]
	if tab == nil || tab.ParseErr != nil || tab.IsGroup || tab.Item.GroupID != groupID {
		return nil
	}
	return tab
}

// Resolve the tab against the same snapshot as the step. The editor's cached
// pageName can be stale. Never expose request contents or rule values here.
func (state *webFuzzerState) sequenceTabSummary(groupID, tabID string) map[string]any {
	tab := state.sequenceTab(groupID, tabID)
	if tab == nil {
		return map[string]any{"unresolvedTab": true}
	}
	item := map[string]any{"tabName": tab.Item.Verbose}
	tab.addRuleCounts(item)
	tab.addConfigFlags(item)
	return item
}

// Keep read-only tab metadata outside steps. Repeated occurrences share one
// summary, and bound step objects retain the existing edit schema.
func (state *webFuzzerState) describeSequencePage(seq savedSequence, page sequencePage, result map[string]any) error {
	start, end, err := page.bounds(len(seq.steps))
	if err != nil {
		return err
	}
	items := make([]map[string]any, 0, end-start)
	tabs := make(map[string]map[string]any)
	for _, step := range seq.steps[start:end] {
		id, tabID := sequenceString(step, "id"), sequenceString(step, "pageId")
		item := map[string]any{"stepId": id, "name": sequenceString(step, "name"), "tabId": tabID}
		for _, key := range []string{"inheritCookies", "inheritVariables"} {
			if raw, exists := step[key]; exists {
				var enabled bool
				if err := json.Unmarshal(raw, &enabled); err != nil {
					return fmt.Errorf("invalid %s for step %q", key, id)
				}
				item[key] = enabled
			}
		}
		if isSequenceDraft(step) {
			item["draft"] = true
		} else if tabs[tabID] == nil {
			tabs[tabID] = state.sequenceTabSummary(seq.groupID, tabID)
		}
		items = append(items, item)
	}
	result["steps"], result["tabsById"] = items, tabs
	if end < len(seq.steps) {
		result["nextOffset"] = end
	}
	return nil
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
					items = append(items, state.sequenceSummary(seq, group.Item.Verbose))
				}
				start, end, err := page.bounds(len(items))
				if err != nil {
					return nil, err
				}
				result["items"], result["total"] = items[start:end], len(items)
				if end < len(items) {
					result["nextOffset"] = end
				}
				return NewCommonCallToolResult(result)
			}
			group, err := state.requireGroup(groupID)
			if err != nil {
				return nil, err
			}
			seq := savedSequence{groupID: groupID}
			for _, saved := range sequences {
				if saved.groupID == groupID {
					seq = saved
					break
				}
			}
			for key, value := range state.sequenceSummary(seq, group.Item.Verbose) {
				result[key] = value
			}
			if err := state.describeSequencePage(seq, page, result); err != nil {
				return nil, err
			}
			return NewCommonCallToolResult(result)
		}
	}
}

func handleEditSequenceDraft(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args struct {
			GroupID, Action, BeforeStepID string
			Name, StepID                  *string
		}
		if err := decodeWebFuzzerArguments(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		switch args.Action {
		case "add":
			if args.Name == nil || args.StepID != nil {
				return nil, fmt.Errorf("add requires name and does not accept stepId")
			}
			return editSequenceMetadata(ctx, s, args.GroupID, true, func(seq *savedSequence) (string, error) {
				return seq.addDraft(*args.Name, args.BeforeStepID)
			})
		case "move":
			if args.StepID == nil || args.Name != nil {
				return nil, fmt.Errorf("move requires stepId and does not accept name")
			}
			return editSequenceMetadata(ctx, s, args.GroupID, false, func(seq *savedSequence) (string, error) {
				return *args.StepID, seq.moveDraft(*args.StepID, args.BeforeStepID)
			})
		default:
			return nil, fmt.Errorf("action must be add or move")
		}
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

func editSequenceMetadata(ctx context.Context, s *MCPServer, groupID string, allowCreate bool, edit func(*savedSequence) (string, error)) (*mcp.CallToolResult, error) {
	groupID = strings.TrimSpace(groupID)
	state, sequences, index, err := readSequenceGroup(ctx, s, groupID)
	if err != nil {
		return nil, err
	}
	exists := index >= 0 && len(sequences[index].steps) > 0
	if !allowCreate && !exists {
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
	encoded, err := marshalSequenceEdit(sequences, index)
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

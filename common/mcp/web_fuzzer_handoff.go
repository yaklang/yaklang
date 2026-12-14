package mcp

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

// One active Yakit project per engine. Multiple MCP servers can share it.
// Waiting here is cancellable and never blocks a renderer flush or a read tool.
var workspaceWriter = make(chan struct{}, 1)

type workspaceWriteKey struct{}
type workspaceWrite struct {
	db          *gorm.DB
	project     string
	expected    string
	handoff     *yakit.WorkspaceHandoff
	interactive bool
}

func webFuzzerRejection(reason map[string]any) (*mcp.CallToolResult, error) {
	result, err := NewCommonCallToolResult(reason)
	if err == nil {
		result.IsError = true
	}
	return result, err
}

func editorUnavailable() (*mcp.CallToolResult, error) {
	return webFuzzerRejection(map[string]any{
		"code": "WORKSPACE_EDITOR_UNAVAILABLE", "message": "The Yakit editor is unavailable for this operation.",
		"persisted": false, "retryable": true,
	})
}

func withWebFuzzerWrite(mode ServerMode, handler ToolHandlerWrapperFunc) ToolHandlerWrapperFunc {
	return func(s *MCPServer) server.ToolHandlerFunc {
		next := handler(s)
		return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			db := s.getProjectDatabase()
			if db == nil {
				return nil, fmt.Errorf("project database unavailable")
			}
			op := workspaceWrite{db: db, project: yakit.WebFuzzerProjectID(db), interactive: mode == ModeInteractive}
			if v, ok := req.Params.Arguments["expectedRevision"]; ok {
				if op.expected, _ = v.(string); op.expected == "" {
					return nil, fmt.Errorf("expectedRevision must be a nonempty workspaceRevision")
				}
				req.Params.Arguments = maps.Clone(req.Params.Arguments)
				delete(req.Params.Arguments, "expectedRevision")
			}
			select {
			case workspaceWriter <- struct{}{}:
				defer func() { <-workspaceWriter }()
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			if err := op.checkProject(s); err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			handoff, err := yakit.PrepareWebFuzzerWorkspace(ctx, op.project)
			if errors.Is(err, yakit.ErrWorkspaceEditorUnavailable) {
				return editorUnavailable()
			}
			if err != nil {
				return nil, err
			}
			if handoff == nil && op.interactive {
				return editorUnavailable()
			}
			defer handoff.Close()
			op.handoff = handoff
			result, err := next(context.WithValue(ctx, workspaceWriteKey{}, &op), req)
			if errors.Is(err, yakit.ErrWorkspaceEditorUnavailable) {
				return editorUnavailable()
			}
			var conflict *yakit.WebFuzzerConflict
			if errors.As(err, &conflict) {
				return webFuzzerRejection(map[string]any{
					"code": "WORKSPACE_CHANGED", "message": conflict.Error(),
					"requiresRefresh": true, "persisted": false, "expectedRevision": op.expected,
					"currentRevision": conflict.Current.Revision, "changedBy": conflict.Current.ChangedBy,
				})
			}
			return result, err
		}
	}
}

func (op *workspaceWrite) checkProject(s *MCPServer) error {
	if db := s.getProjectDatabase(); db == nil || yakit.WebFuzzerProjectID(db) != op.project {
		return fmt.Errorf("project changed during workspace edit")
	}
	return nil
}

// Reads and writes share this snapshot, taken after Ready flushed the editor.
func workspaceSnapshot(ctx context.Context, s *MCPServer, includeSequence bool) (yakit.WebFuzzerSnapshot, *workspaceWrite, error) {
	op, _ := ctx.Value(workspaceWriteKey{}).(*workspaceWrite)
	db := s.getProjectDatabase()
	if op != nil {
		if err := op.checkProject(s); err != nil {
			return yakit.WebFuzzerSnapshot{}, nil, err
		}
		db = op.db
	}
	snapshot, err := yakit.ReadWebFuzzerSnapshot(db, includeSequence)
	if err != nil {
		return snapshot, nil, err
	}
	// Legacy headless callers may omit the token. An attached editor always requires it.
	if op != nil && (op.handoff != nil || op.expected != "") && op.expected != snapshot.Revision {
		return snapshot, nil, &yakit.WebFuzzerConflict{Current: snapshot}
	}
	return snapshot, op, nil
}

func (state *webFuzzerState) mutationResult(result map[string]any) (*mcp.CallToolResult, error) {
	result["workspaceRevision"] = state.revision
	result["uiSync"] = "not_attached"
	// A shared editor must still synchronize a headless edit, without stealing focus.
	if _, ok := result["openFlag"]; ok && (state.write == nil || !state.write.interactive) {
		result["openFlag"] = false
	}
	if state.write != nil && state.write.handoff != nil {
		focus := ""
		if result["openFlag"] == true {
			// Membership replacement also changes evicted tabs. Focus the first
			// requested member, not the first ID in the sorted change set.
			for _, field := range []string{"tabIds", "changedTabIds", "changedGroupIds"} {
				if ids, ok := result[field].([]string); ok && len(ids) > 0 {
					focus = ids[0]
					break
				}
			}
		}
		result["uiSync"] = state.write.handoff.Finish(state.revision, focus)
	}
	return NewCommonCallToolResult(result)
}

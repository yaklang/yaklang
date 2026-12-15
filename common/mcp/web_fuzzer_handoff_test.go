package mcp

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	rawmcp "github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

type workspaceRenderer struct {
	ypb.Yak_DuplexConnectionServer
	ctx    context.Context
	events chan map[string]any
}

func (w *workspaceRenderer) Context() context.Context { return w.ctx }
func (w *workspaceRenderer) Send(r *ypb.DuplexConnectionResponse) error {
	if r.MessageType != yakit.WorkspaceEvent {
		return nil
	}
	var event map[string]any
	if err := json.Unmarshal(r.Data, &event); err != nil {
		return err
	}
	select {
	case w.events <- event:
	case <-w.ctx.Done():
	}
	return nil
}

func TestWebFuzzerWorkspaceHandoff(t *testing.T) {
	s, ctx := newWebFuzzerToolTestServer(t, WithMode(ModeInteractive))
	peer := uuid.NewString()
	renderer := &workspaceRenderer{ctx: ctx, events: make(chan map[string]any, 8)}
	yakit.RegisterServerPushCallback(peer, renderer)
	defer yakit.UnRegisterServerPushCallback(peer)
	require.True(t, yakit.SetServerPushSubscription(peer, yakit.WorkspaceEvent, true))
	receive := func(phase string) map[string]any {
		t.Helper()
		select {
		case frame := <-renderer.events:
			require.Equal(t, phase, frame["phase"])
			return frame
		case <-time.After(3 * time.Second):
			t.Fatal("missing " + phase)
			return nil
		}
	}
	ack := func(client string, event map[string]any, phase string) {
		t.Helper()
		event["phase"] = phase
		data, err := json.Marshal(event)
		require.NoError(t, err)
		require.NoError(t, yakit.AcknowledgeWorkspace(client, data))
	}
	revision := func() string {
		return invokeWebFuzzerTool(t, ctx, s, "get_web_fuzzer_workspace", nil)["workspaceRevision"].(string)
	}
	type outcome struct {
		result *rawmcp.CallToolResult
		err    error
	}
	done := make(chan outcome, 1)
	edit := func(srv *MCPServer, token string) {
		go func() {
			res, err := InvokeBuiltinTool(ctx, srv, "update_web_fuzzer_tab", map[string]any{"expectedRevision": token, "tabId": "a", "tabName": "renamed", "openFlag": true})
			done <- outcome{res, err}
		}()
	}
	readResult := func(wantError bool) map[string]any {
		t.Helper()
		select {
		case got := <-done:
			require.NoError(t, got.err)
			require.NotNil(t, got.result)
			require.Equal(t, wantError, got.result.IsError)
			return decodeWebFuzzerToolResult(t, got.result)
		case <-time.After(3 * time.Second):
			t.Fatal("missing tool result")
			return nil
		}
	}

	edit(s, revision())
	start := receive("prepare")
	// Manual edits finish after Prepare, before the engine reads the workspace.
	require.NoError(t, yakit.SaveWebFuzzerLiveCache(s.getProjectDatabase(), `[{"id":"a","groupId":"0","verbose":"manual","pageParams":{}}]`))
	ack(peer, start, "ready")
	require.Equal(t, start["operationId"], receive("abort")["operationId"])
	rejected := readResult(true)
	require.Equal(t, "WORKSPACE_CHANGED", rejected["code"])
	require.Equal(t, "user", rejected["changedBy"])
	require.Equal(t, false, rejected["persisted"])

	refreshed := revision()
	edit(s, refreshed)
	current := receive("prepare")
	ack(peer, start, "ready")
	ack("other-peer", current, "ready")
	select {
	case event := <-renderer.events:
		t.Fatalf("unexpected event %v", event)
	case <-time.After(25 * time.Millisecond):
	}
	ack(peer, current, "ready")
	finish := receive("finish")
	require.Equal(t, current["operationId"], finish["operationId"])
	require.Equal(t, "a", finish["focusPageId"])
	require.Equal(t, revision(), finish["workspaceRevision"])
	require.NotEqual(t, refreshed, finish["workspaceRevision"])
	ack(peer, finish, "synced")
	ok := readResult(false)
	require.Equal(t, "synced", ok["uiSync"])
	require.Equal(t, finish["workspaceRevision"], ok["workspaceRevision"])

	edit(s, revision())
	start = receive("prepare")
	ack(peer, start, "ready")
	finish = receive("finish")
	finish["error"] = "reload failed"
	ack(peer, finish, "synced")
	committed := readResult(false)
	require.Equal(t, true, committed["persisted"])
	require.Equal(t, "failed", committed["uiSync"])

	// A second server shares the same editor. It must synchronize without a focus request.
	headless, err := NewMCPServer(WithMode(ModeHeadless), WithDatabaseProvider(nil, s.getProjectDatabase))
	require.NoError(t, err)
	edit(headless, revision())
	ack(peer, receive("prepare"), "ready")
	background := receive("finish")
	require.Empty(t, background["focusPageId"])
	ack(peer, background, "synced")
	saved := readResult(false)
	require.Equal(t, "synced", saved["uiSync"])
	require.Equal(t, false, saved["openFlag"])

	// Confirm an actual step selection, not merely delivery of the snapshot.
	require.NoError(t, yakit.SaveWebFuzzerLiveCache(s.getProjectDatabase(), `[{"id":"g-group","groupId":"0"},{"id":"a","groupId":"g-group"}]`))
	rev, err := yakit.SaveWebFuzzerSequence(ctx, s.getProjectDatabase(), nil, `[{"groupId":"g-group","cacheData":[{"id":"one","pageId":"a"},{"id":"two","pageId":"a"}]}]`, 0)
	require.NoError(t, err)
	for _, legacy := range []bool{true, false} {
		go func() {
			res, err := InvokeBuiltinTool(ctx, s, "focus_web_fuzzer_sequence", map[string]any{"expectedRevision": rev, "groupId": "g-group", "stepId": "two"})
			done <- outcome{res, err}
		}()
		ack(peer, receive("prepare"), "ready")
		frame := receive("finish")
		require.Empty(t, frame["focusPageId"])
		require.Equal(t, map[string]any{"groupId": "g-group", "stepId": "two"}, frame["focusSequence"])
		if legacy {
			delete(frame, "focusSequence")
		}
		ack(peer, frame, "synced")
		response := readResult(legacy)
		if legacy {
			require.Equal(t, "SEQUENCE_FOCUS_FAILED", response["code"])
		} else {
			require.Equal(t, "synced", response["uiSync"])
			require.Equal(t, "two", response["stepId"])
		}
		require.Equal(t, rev, revision())
	}

	// A disconnect before Ready cannot silently downgrade this server to headless.
	beforeDisconnect := revision()
	edit(s, beforeDisconnect)
	receive("prepare")
	yakit.UnRegisterServerPushCallback(peer)
	checkDisconnected := func() {
		t.Helper()
		unavailable := readResult(true)
		require.Equal(t, "WORKSPACE_EDITOR_UNAVAILABLE", unavailable["code"])
		require.Equal(t, false, unavailable["persisted"])
		require.Equal(t, beforeDisconnect, revision())
	}
	checkDisconnected()
	edit(s, beforeDisconnect)
	checkDisconnected()
}

func TestWebFuzzerServerModes(t *testing.T) {
	_, err := NewMCPServer(WithMode("typo"))
	require.ErrorContains(t, err, "invalid MCP mode")
	headless, ctx := newWebFuzzerToolTestServer(t)
	interactive, err := NewMCPServer(WithMode(ModeInteractive), WithDatabaseProvider(nil, headless.getProjectDatabase))
	require.NoError(t, err)
	require.Equal(t, ModeHeadless, headless.mode)
	revision := func(s *MCPServer) string {
		return invokeWebFuzzerTool(t, ctx, s, "get_web_fuzzer_workspace", nil)["workspaceRevision"].(string)
	}
	before := revision(interactive)
	rejected := func(s *MCPServer, name, code string) {
		t.Helper()
		args := map[string]any{"tabId": "offline"}
		if name == "update_web_fuzzer_tab" {
			args["expectedRevision"] = before
		}
		result, err := InvokeBuiltinTool(ctx, s, name, args)
		require.NoError(t, err)
		require.True(t, result.IsError)
		payload := decodeWebFuzzerToolResult(t, result)
		require.Equal(t, code, payload["code"])
		require.Equal(t, before, revision(s))
	}
	rejected(interactive, "update_web_fuzzer_tab", "WORKSPACE_EDITOR_UNAVAILABLE")
	rejected(interactive, "execute_web_fuzzer_tab", "WORKSPACE_EDITOR_UNAVAILABLE")
	_, execErr := InvokeBuiltinTool(ctx, headless, "execute_web_fuzzer_tab", map[string]any{"tabId": "missing"})
	require.ErrorContains(t, execErr, "does not exist")
	rejected(headless, "focus_web_fuzzer_sequence", "INTERACTIVE_MODE_REQUIRED")
	rejected(interactive, "focus_web_fuzzer_sequence", "WORKSPACE_EDITOR_UNAVAILABLE")
	input := map[string]any{"tabs": []any{map[string]any{
		"tabId": "offline", "request": "GET / HTTP/1.1\\r\\nHost: example.test\\r\\n\\r\\n", "isHttps": false,
	}}}
	func() {
		release := yakit.RequireWebFuzzerEditor()
		defer release()
		result, err := InvokeBuiltinTool(ctx, headless, "create_web_fuzzer_tabs", input)
		require.NoError(t, err)
		require.True(t, result.IsError)
		require.Equal(t, "WORKSPACE_EDITOR_UNAVAILABLE", decodeWebFuzzerToolResult(t, result)["code"])
		require.Equal(t, before, revision(headless))
	}()
	saved := invokeWebFuzzerTool(t, ctx, headless, "create_web_fuzzer_tabs", input)
	require.Equal(t, "not_attached", saved["uiSync"])
	require.Equal(t, false, saved["openFlag"])
	require.Equal(t, true, saved["persisted"])
	require.NotEqual(t, before, revision(headless))
	require.Equal(t, revision(headless), revision(interactive))
}

func TestWebFuzzerCancelledWriterDoesNotMutate(t *testing.T) {
	s, ctx := newWebFuzzerToolTestServer(t)
	workspaceWriter <- struct{}{}
	defer func() { <-workspaceWriter }()
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err := InvokeBuiltinTool(cancelled, s, "close_web_fuzzer_tabs", map[string]any{"tabIds": []string{"missing"}})
	require.ErrorIs(t, err, context.Canceled)
	_, err = InvokeBuiltinTool(ctx, s, "list_web_fuzzer_tabs", nil)
	require.NoError(t, err)
}

func TestWebFuzzerConcurrentWorkspaceWriters(t *testing.T) {
	s, ctx := newWebFuzzerToolTestServer(t)
	before := invokeWebFuzzerTool(t, ctx, s, "get_web_fuzzer_workspace", nil)["workspaceRevision"]
	start := make(chan struct{})
	failures := make(chan error, 2)
	for _, id := range []string{"first", "second"} {
		go func(id string) {
			<-start
			_, err := InvokeBuiltinTool(ctx, s, "create_web_fuzzer_tabs", map[string]any{"tabs": []any{map[string]any{
				"tabId": id, "request": "GET / HTTP/1.1\r\nHost: example.test\r\n\r\n", "isHttps": false,
			}}})
			failures <- err
		}(id)
	}
	close(start)
	for i := 0; i < 2; i++ {
		require.NoError(t, <-failures)
	}
	res, err := InvokeBuiltinTool(ctx, s, "close_web_fuzzer_tabs", map[string]any{"expectedRevision": before, "tabIds": []string{"first"}})
	require.NoError(t, err)
	require.True(t, res.IsError)
	state, err := loadWebFuzzerState(ctx, s)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"first", "second"}, webFuzzerRecordIDs(state.Items))
}

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
)

type FormElicitationHandler func(context.Context, mcp.FormElicitationRequest) (mcp.FormElicitationResult, error)

type formElicitationKey struct{}

type formElicitation struct {
	handler FormElicitationHandler
	timeout time.Duration
}

// CallToolWithElicitation bounds the active portions of the request. Waiting
// for a user answer follows the originating task's context.
func (c *StreamableHTTPMCPClient) CallToolWithElicitation(ctx context.Context, request mcp.CallToolRequest, timeout time.Duration, handler FormElicitationHandler) (*mcp.CallToolResult, error) {
	if !c.SupportsFormElicitation() || handler == nil {
		callCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		return c.CallTool(callCtx, request)
	}
	return c.CallTool(context.WithValue(ctx, formElicitationKey{}, formElicitation{handler: handler, timeout: timeout}), request)
}

func (c *StreamableHTTPMCPClient) SupportsFormElicitation() bool {
	state := c.snapshotState()
	return state.initialized && state.formElicitation
}

type toolCallTimeout struct {
	mu       sync.Mutex
	timer    *time.Timer
	duration time.Duration
	cancel   context.CancelCauseFunc
	waiting  int
	closed   bool
}

func newToolCallTimeout(duration time.Duration, cancel context.CancelCauseFunc) *toolCallTimeout {
	t := &toolCallTimeout{duration: duration, cancel: cancel}
	t.mu.Lock()
	t.start()
	t.mu.Unlock()
	return t
}

func (t *toolCallTimeout) start() {
	var timer *time.Timer
	timer = time.AfterFunc(t.duration, func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.timer == timer {
			t.cancel(context.DeadlineExceeded)
		}
	})
	t.timer = timer
}

func (t *toolCallTimeout) pause() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.waiting++
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
}

func (t *toolCallTimeout) resume() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.waiting--
	if t.waiting == 0 && !t.closed {
		t.start()
	}
}

func (t *toolCallTimeout) stop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = true
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
}

func validServerRequestID(id json.RawMessage) bool {
	var number int64
	if len(id) == 0 || bytes.Equal(id, []byte("null")) {
		return false
	}
	if id[0] != '"' {
		return json.Unmarshal(id, &number) == nil
	}
	var text string
	return json.Unmarshal(id, &text) == nil
}

func (c *StreamableHTTPMCPClient) replyToForm(ctx context.Context, id, params json.RawMessage) error {
	response := map[string]any{"jsonrpc": mcp.JSONRPC_VERSION, "id": id}
	var request mcp.FormElicitationRequest
	elicitation, _ := ctx.Value(formElicitationKey{}).(formElicitation)
	switch {
	case json.Unmarshal(params, &request) != nil || strings.TrimSpace(request.Message) == "" ||
		(request.Mode != "" && request.Mode != "form") || request.RequestedSchema["type"] != "object":
		response["error"] = map[string]any{"code": -32602, "message": "Invalid form elicitation"}
	case elicitation.handler == nil:
		response["result"] = mcp.FormElicitationResult{Action: "cancel"}
	default:
		result, err := elicitation.handler(ctx, request)
		if err != nil || (result.Action != "accept" && result.Action != "decline" && result.Action != "cancel") {
			result = mcp.FormElicitationResult{Action: "cancel"}
		}
		response["result"] = result
	}
	body, err := json.Marshal(response)
	if err != nil {
		return err
	}
	replyCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(replyCtx, http.MethodPost, c.endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	c.applyHeaders(req)
	reply, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer reply.Body.Close()
	if reply.StatusCode != http.StatusAccepted && reply.StatusCode != http.StatusOK && reply.StatusCode != http.StatusNoContent {
		return fmt.Errorf("MCP elicitation response rejected with HTTP %d", reply.StatusCode)
	}
	return nil
}

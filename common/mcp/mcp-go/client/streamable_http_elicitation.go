package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	timeout *toolCallTimeout
}

// CallToolWithElicitation bounds the active portions of the request. Waiting
// for a user answer follows the originating task's context.
func (c *StreamableHTTPMCPClient) CallToolWithElicitation(ctx context.Context, request mcp.CallToolRequest, timeout time.Duration, handler FormElicitationHandler) (*mcp.CallToolResult, error) {
	callCtx, cancel := c.ToolInvocationContext(ctx, timeout, handler)
	defer cancel()
	return c.CallTool(callCtx, request)
}

// ToolInvocationContext covers the tool call and any resource reads needed to
// deliver its result. All active phases share the same budget.
func (c *StreamableHTTPMCPClient) ToolInvocationContext(ctx context.Context, timeout time.Duration, handler FormElicitationHandler) (context.Context, context.CancelFunc) {
	if !c.SupportsFormElicitation() || handler == nil {
		return context.WithTimeout(ctx, timeout)
	}
	callCtx, cancel := context.WithCancelCause(ctx)
	timer := newToolCallTimeout(timeout, cancel)
	return context.WithValue(callCtx, formElicitationKey{}, formElicitation{handler: handler, timeout: timer}), func() {
		timer.stop()
		cancel(nil)
	}
}

func (c *StreamableHTTPMCPClient) SupportsFormElicitation() bool {
	state := c.snapshotState()
	return state.formElicitation
}

type toolCallTimeout struct {
	mu        sync.Mutex
	timer     *time.Timer
	remaining time.Duration
	started   time.Time
	cancel    context.CancelCauseFunc
	waiting   int
	closed    bool
}

func newToolCallTimeout(duration time.Duration, cancel context.CancelCauseFunc) *toolCallTimeout {
	t := &toolCallTimeout{remaining: duration, cancel: cancel}
	t.mu.Lock()
	t.start()
	t.mu.Unlock()
	return t
}

func (t *toolCallTimeout) start() {
	var timer *time.Timer
	t.started = time.Now()
	timer = time.AfterFunc(t.remaining, func() {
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
		t.remaining -= time.Since(t.started)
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

// Compare decoded IDs: JSON escapes can differ, but "7" and 7 are distinct.
func serverRequestKey(id json.RawMessage) (any, bool) {
	if len(id) == 0 || string(id) == "null" {
		return nil, false
	}
	if id[0] == '"' {
		var key string
		err := json.Unmarshal(id, &key)
		return key, err == nil
	}
	var key int64
	err := json.Unmarshal(id, &key)
	return key, err == nil
}

func (c *StreamableHTTPMCPClient) replyToForm(ctx context.Context, id, params json.RawMessage, state streamableHTTPClientState) error {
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
		if ctx.Err() != nil {
			return ctx.Err()
		}
		elicitation.timeout.pause()
		result, err := elicitation.handler(ctx, request)
		elicitation.timeout.resume()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		switch {
		case errors.Is(err, mcp.ErrElicitationLimit):
			response["error"] = map[string]any{"code": -32603, "message": "Tool question limit reached", "data": map[string]string{"reason": "elicitation_limit"}}
		case errors.Is(err, mcp.ErrInvalidElicitationSchema):
			response["error"] = map[string]any{"code": -32602, "message": "Unsupported or invalid form schema"}
		case err != nil || (result.Action != "accept" && result.Action != "decline" && result.Action != "cancel"):
			response["error"] = map[string]any{"code": -32603, "message": "Could not process the form"}
		default:
			response["result"] = result
		}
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
	c.applySessionHeaders(req, state)
	reply, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer reply.Body.Close()
	if reply.StatusCode == http.StatusNotFound && state.sessionID != "" {
		return c.expiredSession(replyCtx, state.sessionID)
	}
	if reply.StatusCode != http.StatusAccepted && reply.StatusCode != http.StatusOK && reply.StatusCode != http.StatusNoContent {
		return fmt.Errorf("MCP elicitation response rejected with HTTP %d", reply.StatusCode)
	}
	return nil
}

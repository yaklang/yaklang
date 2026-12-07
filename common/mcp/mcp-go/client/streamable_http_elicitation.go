package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
)

type FormElicitationHandler func(context.Context, mcp.FormElicitationRequest) (mcp.FormElicitationResult, error)

type formElicitationKey struct{}

// WithFormElicitation binds a handler to the originating tool call.
func WithFormElicitation(ctx context.Context, handler FormElicitationHandler) context.Context {
	return context.WithValue(ctx, formElicitationKey{}, handler)
}

func HasFormElicitation(ctx context.Context) bool {
	handler, _ := ctx.Value(formElicitationKey{}).(FormElicitationHandler)
	return handler != nil
}

func (c *StreamableHTTPMCPClient) SupportsFormElicitation() bool {
	state := c.snapshotState()
	return state.initialized && state.formElicitation && state.sessionID != ""
}

// CallToolWithDeferredYTrayHandoff lets a supported browser tool return its
// form metadata before the caller waits for the user.
func (c *StreamableHTTPMCPClient) CallToolWithDeferredYTrayHandoff(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	params := map[string]any{
		"name":      request.Params.Name,
		"arguments": request.Params.Arguments,
		"_meta":     map[string]any{mcp.YTrayDeferredHandoffMetadata: true},
	}
	return c.requestToolResult(ctx, "tools/call", params)
}

func (c *StreamableHTTPMCPClient) CompleteYTrayHandoff(ctx context.Context, promptID string, answer mcp.FormElicitationResult) (*mcp.CallToolResult, error) {
	return c.requestToolResult(ctx, mcp.MethodYTrayHandoffComplete, map[string]any{
		"prompt_id": promptID,
		"answer":    answer,
	})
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
	handler, _ := ctx.Value(formElicitationKey{}).(FormElicitationHandler)
	switch {
	case json.Unmarshal(params, &request) != nil || strings.TrimSpace(request.Message) == "" ||
		(request.Mode != "" && request.Mode != "form") || request.RequestedSchema["type"] != "object":
		response["error"] = map[string]any{"code": -32602, "message": "Invalid form elicitation"}
	case handler == nil:
		response["result"] = mcp.FormElicitationResult{Action: "cancel"}
	default:
		result, err := handler(ctx, request)
		if err != nil || (result.Action != "accept" && result.Action != "decline" && result.Action != "cancel") {
			result = mcp.FormElicitationResult{Action: "cancel"}
		}
		response["result"] = result
	}
	body, err := json.Marshal(response)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint.String(), bytes.NewReader(body))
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

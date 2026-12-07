package aitool

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/ai/aid/interaction"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/client"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/schema"
)

var ytrayPromptReference = regexp.MustCompile(`^[0-9a-f]{32}$`)

const legacyYTrayHandoffTimeout = 5*time.Minute + 15*time.Second

func (runtime *ToolRuntimeConfig) requestMCPForm(ctx context.Context, serverName string, request mcp.FormElicitationRequest) (mcp.FormElicitationResult, error) {
	message := strings.TrimSpace(request.Message)
	title := []rune(serverName + " · " + message)
	question := interaction.QuestionRequest{}
	if serverName == "ytray-browser" {
		details, _ := request.Meta[mcp.YTrayBrowserHandoffMetadata].(map[string]any)
		if id, ok := details["id"].(string); ok && ytrayPromptReference.MatchString(id) {
			question.YTrayHandoffID = id
			title = []rune(message)
		}
	}
	if len(title) > 256 {
		title = title[:256]
	}
	question.Form = &interaction.QuestionForm{Title: string(title), Schema: request.RequestedSchema}
	answer, err := runtime.RequestQuestion(ctx, question)
	if err != nil || answer == nil {
		return mcp.FormElicitationResult{Action: "cancel"}, err
	}
	return mcp.FormElicitationResult{Action: "accept", Content: answer.Values}, nil
}

func (runtime *ToolRuntimeConfig) callWithDeferredYTrayHandoff(
	ctx context.Context, transport *client.StreamableHTTPMCPClient, request mcp.CallToolRequest, serverName string,
) (*mcp.CallToolResult, error) {
	callCtx, cancel := context.WithTimeout(ctx, 75*time.Second)
	result, err := transport.CallToolWithDeferredYTrayHandoff(callCtx, request)
	cancel()
	if err != nil || result == nil {
		return result, err
	}
	metadata, pending := result.Meta[mcp.YTrayDeferredHandoffMetadata]
	if !pending {
		return result, nil
	}
	delete(result.Meta, mcp.YTrayDeferredHandoffMetadata)
	var question struct {
		PromptID string                     `json:"prompt_id"`
		Form     mcp.FormElicitationRequest `json:"form"`
	}
	var handoff struct {
		ID                 string `json:"handoff_id"`
		RequiresUserAction bool   `json:"requires_user_action"`
	}
	raw, err := json.Marshal(metadata)
	if err != nil || json.Unmarshal(raw, &question) != nil || !ytrayPromptReference.MatchString(question.PromptID) ||
		question.Form.Message == "" || question.Form.RequestedSchema["type"] != "object" {
		return result, fmt.Errorf("invalid YTray handoff form")
	}
	info, _ := question.Form.Meta[mcp.YTrayBrowserHandoffMetadata].(map[string]any)
	formHandoffID, _ := info["id"].(string)
	if json.Unmarshal(result.StructuredContent, &handoff) != nil || !handoff.RequiresUserAction ||
		!ytrayPromptReference.MatchString(handoff.ID) || formHandoffID != handoff.ID {
		return result, fmt.Errorf("YTray form does not match the paused browser task")
	}

	// The browser request is finished. The question now follows the task's
	// lifetime so cancelling the task still dismisses the pending question.
	answer, askErr := runtime.requestMCPForm(ctx, serverName, question.Form)
	if askErr != nil || ctx.Err() != nil || answer.Action != "accept" {
		// Release the prompt even if the task context has been cancelled.
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, _ = transport.CompleteYTrayHandoff(cleanupCtx, question.PromptID, mcp.FormElicitationResult{Action: "cancel"})
		return result, askErr
	}
	replyCtx, cancelReply := context.WithTimeout(ctx, 15*time.Second)
	defer cancelReply()
	reply, err := transport.CompleteYTrayHandoff(replyCtx, question.PromptID, answer)
	if err != nil {
		return result, err
	}
	return reply, nil
}

func isLocalYTrayBrowser(server *schema.MCPServer) bool {
	if server.Name != "ytray-browser" || server.Type != "streamable_http" {
		return false
	}
	endpoint, err := url.Parse(server.URL)
	return err == nil && endpoint.Scheme == "http" && endpoint.Hostname() == "127.0.0.1" &&
		endpoint.User == nil && endpoint.EscapedPath() == "/browser/mcp" && endpoint.RawQuery == "" && endpoint.Fragment == ""
}

func acceptsLocalYTrayHandoff(server *schema.MCPServer, tool *mcp.Tool, transport client.MCPClient) bool {
	if !isLocalYTrayBrowser(server) {
		return false
	}
	switch tool.Name {
	case "browser_request_handoff", "browser_open", "browser_observe", "browser_observe_selection",
		"browser_click", "browser_type", "browser_scroll", "browser_drag":
	default:
		return false
	}
	prompts, _ := tool.Meta[mcp.YTrayBrowserHandoffMetadata].(bool)
	httpClient := streamableHTTPTransport(transport)
	return prompts && httpClient != nil && httpClient.SupportsFormElicitation()
}

func (runtime *ToolRuntimeConfig) ytrayFormContext(ctx context.Context, serverName string) context.Context {
	if runtime == nil || !runtime.YTrayHandoff || runtime.RequestQuestion == nil || serverName != "ytray-browser" {
		return ctx
	}
	return client.WithFormElicitation(ctx, func(ctx context.Context, request mcp.FormElicitationRequest) (mcp.FormElicitationResult, error) {
		return runtime.requestMCPForm(ctx, serverName, request)
	})
}

// stopIfBrowserIsPaused prevents another agent step after the user leaves a
// YTray handoff pending. The MCP response has already reached the browser.
func (runtime *ToolRuntimeConfig) stopIfBrowserIsPaused(serverName string, result *mcp.CallToolResult) {
	if runtime == nil || !runtime.YTrayHandoff || runtime.StopForBrowserHandoff == nil || serverName != "ytray-browser" || result == nil {
		return
	}
	var handoff struct {
		ID                 string `json:"handoff_id"`
		RequiresUserAction bool   `json:"requires_user_action"`
	}
	if json.Unmarshal(result.StructuredContent, &handoff) == nil && handoff.ID != "" && handoff.RequiresUserAction {
		runtime.StopForBrowserHandoff()
	}
}

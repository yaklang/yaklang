package aicommon

import (
	"context"
	"regexp"
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/interaction"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
)

var ytrayHandoffIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

func (c *Config) requestMCPForm(ctx context.Context, taskID, serverName string, request mcp.FormElicitationRequest) (mcp.FormElicitationResult, error) {
	message := strings.TrimSpace(request.Message)
	title := []rune(serverName + " · " + message)
	handoffID := ""
	if serverName == "ytray-browser" {
		details, _ := request.Meta[mcp.YTrayBrowserHandoffMetadata].(map[string]any)
		if id, ok := details["id"].(string); ok && ytrayHandoffIDPattern.MatchString(id) {
			handoffID = id
			title = []rune(message)
		}
	}
	if len(title) > 256 {
		title = title[:256]
	}
	form := &interaction.QuestionForm{Title: string(title), Schema: request.RequestedSchema}
	answer, err := c.requestClarification(ctx, taskID, nil, form, true, 0, true, handoffID)
	if err != nil {
		return mcp.FormElicitationResult{Action: "cancel"}, err
	}
	state, _ := answer.(map[string]any)
	if fields, ok := state["values"].(map[string]any); ok && state["status"] == "submitted" {
		return mcp.FormElicitationResult{Action: "accept", Content: fields}, nil
	}
	return mcp.FormElicitationResult{Action: "cancel"}, nil
}

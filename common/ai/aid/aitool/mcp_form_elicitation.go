package aitool

import (
	"context"
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/interaction"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
)

func (runtime *ToolRuntimeConfig) requestMCPForm(ctx context.Context, request mcp.FormElicitationRequest) (mcp.FormElicitationResult, error) {
	title := []rune(strings.TrimSpace(request.Message))
	if len(title) > 256 {
		title = title[:256]
	}
	question := interaction.QuestionRequest{
		Form: &interaction.QuestionForm{Title: string(title), Schema: request.RequestedSchema},
		Meta: request.Meta,
	}
	answer, err := runtime.RequestQuestion(ctx, question)
	if err != nil || answer == nil {
		return mcp.FormElicitationResult{Action: "cancel"}, err
	}
	return mcp.FormElicitationResult{Action: "accept", Content: answer.Values}, nil
}

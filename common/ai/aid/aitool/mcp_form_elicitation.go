package aitool

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/interaction"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
)

var ErrFormSkipped = errors.New("user skipped the form")

func (runtime *ToolRuntimeConfig) requestMCPForm(ctx context.Context, request mcp.FormElicitationRequest, recipient interaction.QuestionRecipient) (mcp.FormElicitationResult, error) {
	title := []rune(strings.TrimSpace(request.Message))
	if len(title) > 256 {
		title = title[:256]
	}
	fields := request.RequestedSchema
	if dialect, ok := fields["$schema"]; ok {
		uri, _ := dialect.(string)
		switch strings.TrimSuffix(uri, "#") {
		case "https://json-schema.org/draft/2020-12/schema", "https://json-schema.org/draft/2019-09/schema", "http://json-schema.org/draft-07/schema":
			// The supported flat fields have the same meaning across these dialects.
			fields = maps.Clone(fields)
			delete(fields, "$schema")
		default:
			return mcp.FormElicitationResult{}, fmt.Errorf("%w: unsupported JSON Schema dialect", mcp.ErrInvalidElicitationSchema)
		}
	}
	question := interaction.QuestionRequest{
		Form:    &interaction.QuestionForm{Title: string(title), Schema: fields},
		Meta:    request.Meta,
		ReplyTo: recipient,
	}
	if err := question.Validate(); err != nil {
		return mcp.FormElicitationResult{}, fmt.Errorf("%w: %v", mcp.ErrInvalidElicitationSchema, err)
	}
	answer, err := runtime.RequestQuestion(ctx, question)
	if errors.Is(err, ErrFormSkipped) {
		return mcp.FormElicitationResult{Action: "decline"}, nil
	}
	if err != nil || answer == nil {
		return mcp.FormElicitationResult{Action: "cancel"}, err
	}
	return mcp.FormElicitationResult{Action: "accept", Content: answer.Values}, nil
}

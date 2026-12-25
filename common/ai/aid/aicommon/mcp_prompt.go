package aicommon

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
)

// Only the open projection owns its Items slice. Clone individual results
// before changing their display. Persistence, replay and artifacts stay intact.
func projectMCPResults(projected TimelineRenderableBlocks, tools []*aitool.Tool) {
	names := make(map[string]bool, len(tools))
	for _, tool := range tools {
		if tool != nil {
			names[tool.Name] = true
		}
	}
	for _, block := range projected {
		b, ok := block.(*TimelineIntervalBlock)
		if !ok || !b.Open {
			continue
		}
		for i, item := range b.Items {
			if item == nil {
				continue
			}
			result, ok := item.value.(*aitool.ToolResult)
			if !ok || result == nil || !names[result.Name] || !result.Success || result.Error != "" || len(result.Images) != 0 {
				continue
			}
			data, ok := result.Data.(string)
			if !ok {
				continue
			}
			if compact := compactMCPResult(data); compact != "" {
				view, value := *item, *result
				value.Data = compact
				view.value = &value
				b.Items[i] = &view
			}
		}
	}
}

// A successful MCP result may carry the same JSON as text, structuredContent
// and stdout. Keep a single exact copy only when all three agree. Preserve
// additional log lines, metadata, mixed content and truncated previews as-is.
func compactMCPResult(data string) string {
	body, ok := strings.CutPrefix(data, "RESULT:\n")
	if !ok || !isCanonicalToolResultData(data) {
		return ""
	}
	header, output, ok := strings.Cut(body, "\n\nOBSERVATIONS:\n")
	if !ok || !json.Valid([]byte(header)) {
		return ""
	}
	var envelope struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Structured json.RawMessage `json:"structuredContent"`
	}
	decoder := json.NewDecoder(strings.NewReader(header))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&envelope) != nil || len(envelope.Content) != 1 || envelope.Content[0].Type != "text" {
		return ""
	}
	text := envelope.Content[0].Text
	var compact bytes.Buffer
	if json.Compact(&compact, envelope.Structured) != nil || compact.String() != text || !strings.HasPrefix(output, text+"\n\nARTIFACT:\n") {
		return ""
	}
	return "RESULT:\n" + output
}

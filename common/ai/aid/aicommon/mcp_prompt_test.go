package aicommon

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
)

func TestMCPResultProjection(t *testing.T) {
	const body = `{"value":7,"label":"a  b"}`
	const envelope = `{"content":[{"type":"text","text":"{\"value\":7,\"label\":\"a  b\"}"}],"structuredContent":{"value": 7, "label": "a  b"}}`
	const artifact = "\n\nARTIFACT:\n- combined: /tmp/combined\n- result: /tmp/result"
	const raw = "RESULT:\n" + envelope + "\n\nOBSERVATIONS:\n" + body + artifact
	const want = "RESULT:\n" + body + artifact
	require.Equal(t, want, compactMCPResult(raw))
	for _, original := range []string{
		strings.Replace(raw, `"value": 7`, `"value": 8`, 1),
		strings.Replace(raw, body, body+"\nwarning", 1),
		strings.Replace(raw, `"content":`, `"isError":true,"content":`, 1),
		strings.Replace(raw, `"type":`, `"annotations":{},"type":`, 1),
		strings.Replace(raw, `"content":[`, `"content":[{"type":"image"},`, 1),
		strings.TrimSuffix(raw, artifact),
	} {
		require.Empty(t, compactMCPResult(original))
	}
	tool := aitool.NewWithoutCallback("mcp_example_summary")
	item := &TimelineItem{value: &aitool.ToolResult{Name: tool.Name, Success: true, Data: raw}}
	other := &TimelineItem{value: &aitool.ToolResult{Name: "other", Success: true, Data: raw}}
	failed := &TimelineItem{value: &aitool.ToolResult{Name: tool.Name, Error: "failed", Data: raw}}
	open := &TimelineIntervalBlock{Open: true, Items: []*TimelineItem{item, other, failed}}
	frozen := &TimelineIntervalBlock{Items: []*TimelineItem{item}}
	projected := projectTimelineRenderableBlocksForPrompt(TimelineRenderableBlocks{open, frozen})
	projectMCPResults(projected, []*aitool.Tool{tool})
	items := projected[0].(*TimelineIntervalBlock).Items
	require.Equal(t, want, items[0].value.(*aitool.ToolResult).Data)
	require.Same(t, other, items[1])
	require.Same(t, failed, items[2])
	require.Same(t, item, projected[1].(*TimelineIntervalBlock).Items[0])
	require.Same(t, item, open.Items[0])
	require.Equal(t, raw, item.value.(*aitool.ToolResult).Data)
}

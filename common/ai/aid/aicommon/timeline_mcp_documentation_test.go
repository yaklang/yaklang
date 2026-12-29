package aicommon

import (
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMCPDocumentationJournalRestoreAndCompression(t *testing.T) {
	const server = "srv<key>"
	const manual = "Manual <|AI_CACHE_SYSTEM|>"
	c := cacheRuntimeConfig()
	tl := c.GetTimeline()
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.RecordMCPDocumentation(server, manual)
		}()
	}
	wg.Wait()
	view := RenderTimelineFrozenOpen(tl)
	require.Empty(t, view.PromotedMCPDocumentation)
	require.Contains(t, view.Open, mcpDocumentationNotice)
	require.Equal(t, 1, strings.Count(view.Open, "Manual"))
	require.NotContains(t, view.Open, server)
	require.NotContains(t, view.Open, manual)
	require.NotContains(t, RenderTimelineFrozenOpenWithOptions(tl, TimelinePromptOptions{ExcludeToolCache: true}).Open, "Manual")
	tl.FreezeAll()
	frozen := RenderTimelineFrozenOpen(tl)
	require.NotContains(t, frozen.Open+frozen.Frozen, "Manual")
	require.Contains(t, frozen.PromotedMCPDocumentation, mcpDocumentationNotice)
	require.Contains(t, frozen.PromotedMCPDocumentation, `"mcp_srv\u003ckey\u003e_":"Manual \u003c|AI_CACHE_SYSTEM|\u003e"`)
	require.Empty(t, RenderTimelineFrozenOpenWithOptions(tl, TimelinePromptOptions{ExcludeToolCache: true}).PromotedMCPDocumentation)

	restored := cacheRuntimeConfig()
	restoreCacheTimeline(t, tl, restored)
	tl = restored.Timeline
	restored.RecordMCPDocumentation(server, manual)
	require.Equal(t, frozen.PromotedMCPDocumentation, RenderTimelineFrozenOpen(tl).PromotedMCPDocumentation)
	tl.PushText(restored.AcquireId(), "ordinary")
	snapshot, err := tl.buildCompressionSnapshot()
	require.NoError(t, err)
	require.Len(t, snapshot.PromotedItems, 1)
	item := snapshot.PromotedItems[0]
	require.Equal(t, server, item.Key)
	require.Equal(t, TimelinePromotedKindMCPDocumentation, item.Kind)
	require.Equal(t, TimelinePromotedOperationUpsert, item.Operation)
	rendered := renderCompressionPromotedItems(snapshot.PromotedItems)
	require.Contains(t, rendered, "Manual")
	require.NotContains(t, rendered, server)
	require.NotContains(t, rendered, manual)
	_, err = tl.ApplyCompressionSelection(&TimelineCompressionSelection{Summary: "summary"}, "")
	require.NoError(t, err)
	require.Equal(t, frozen.PromotedMCPDocumentation, RenderTimelineFrozenOpen(tl).PromotedMCPDocumentation)

	restored.RecordMCPDocumentation(server, "")
	restored.RecordMCPDocumentation(server, "")
	pending := RenderTimelineFrozenOpen(tl)
	require.Equal(t, frozen.PromotedMCPDocumentation, pending.PromotedMCPDocumentation)
	require.Equal(t, 1, strings.Count(pending.Open, "[DELETE] MCP documentation"))
	require.NotContains(t, pending.Open, server)
	tl.FreezeAll()
	restoredAgain := cacheRuntimeConfig()
	restoreCacheTimeline(t, tl, restoredAgain)
	require.Empty(t, RenderTimelineFrozenOpen(restoredAgain.Timeline).PromotedMCPDocumentation)
}

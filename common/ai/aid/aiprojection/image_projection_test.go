package aiprojection

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aispec"
)

func imageProjectionPrompt(marker string) string {
	return strings.Join([]string{
		"<|AI_CACHE_SYSTEM_high-static|>\nA-system\n<|AI_CACHE_SYSTEM_END_high-static|>",
		"<|AI_CACHE_FROZEN_semi-dynamic|>\nfrozen text\n" + marker + "\n<|AI_CACHE_FROZEN_END_semi-dynamic|>",
		"<|AI_CACHE_SEMI_semi|>\n<|PROMPT_SECTION_semi-dynamic-1|>\nskills-context\n<|PROMPT_SECTION_END_semi-dynamic-1|>\n<|AI_CACHE_SEMI_END_semi|>",
		"<|AI_CACHE_SEMI2_semi|>\n<|PROMPT_SECTION_semi-dynamic-2|>\ninstructions\n<|PROMPT_SECTION_END_semi-dynamic-2|>\n<|AI_CACHE_SEMI2_END_semi|>",
		"<|PROMPT_SECTION_timeline-open|>\nbefore image\n" + marker + "\nafter image\n<|PROMPT_SECTION_END_timeline-open|>",
		"<|PROMPT_SECTION_dynamic_dyn|>\ndynamic\n<|PROMPT_SECTION_dynamic_END_dyn|>",
	}, "\n\n")
}

func TestImageMarkersExpandIntoPositionPreservingContentParts(t *testing.T) {
	imageID := "image-abc"
	marker := ImageMarker(imageID)
	images := map[string]WireImage{
		imageID: {MIME: "image/png", DataURI: "data:image/png;base64,AAAA"},
	}
	prompt := imageProjectionPrompt(marker)
	parsed := Parse(prompt).Sections()
	t.Logf("static=%d other=%v items=%d frozen=%d semi=%d semi2=%d timeline=%d", len(parsed.cache.staticParts), parsed.cache.hasOther, len(parsed.Items), len(parsed.cache.frozen), len(parsed.cache.semi), len(parsed.cache.semi2), len(parsed.cache.timeline))
	for _, ch := range Split(prompt).Chunks {
		t.Logf("chunk %s %q", ch.Section, ch.Nonce)
	}
	res := projectCache(parsed, images)
	require.NotNil(t, res)
	require.True(t, res.IsHijacked)
	require.Len(t, res.Messages, 5)

	parts, ok := res.Messages[4].Content.([]*aispec.ChatContent)
	require.True(t, ok, "open message must become content parts, got %T", res.Messages[4].Content)
	require.GreaterOrEqual(t, len(parts), 3)

	var types []string
	for _, part := range parts {
		require.NotNil(t, part)
		types = append(types, part.Type)
		if part.Type == "text" {
			require.NotContains(t, part.Text, marker)
		}
	}
	require.Equal(t, "text", types[0])
	require.Equal(t, "image_url", types[1])
	require.Equal(t, "text", types[2])
	require.Equal(t, "data:image/png;base64,AAAA", parts[1].ImageUrl.(map[string]any)["url"])
	require.Contains(t, parts[0].Text, "before image")
	require.Contains(t, parts[2].Text, "after image")

	// Frozen marker must expand into the frozen message, not the open tail.
	frozenParts, ok := res.Messages[1].Content.([]*aispec.ChatContent)
	require.True(t, ok)
	require.Equal(t, "image_url", frozenParts[1].Type)
}

func TestImageMarkersWithoutRegistrationBecomeTextNotes(t *testing.T) {
	marker := ImageMarker("image-missing")
	res := projectCache(Parse(imageProjectionPrompt(marker)).Sections(), nil)
	require.NotNil(t, res)
	parts, ok := res.Messages[4].Content.([]*aispec.ChatContent)
	require.True(t, ok)
	joined := ""
	for _, part := range parts {
		joined += part.Text
	}
	require.Contains(t, joined, "[image not attached: image-missing]")
	require.NotContains(t, joined, marker)
}

func TestNoImageMarkersKeepsStringContent(t *testing.T) {
	res := projectCache(Parse(imageProjectionPrompt("")).Sections(), nil)
	require.NotNil(t, res)
	_, isString := res.Messages[4].Content.(string)
	require.True(t, isString, "no-image sections must stay byte-compatible strings")
}

func TestProjectPrunesUnselectedMarkers(t *testing.T) {
	keepID := "image-keep"
	dropID := "image-drop"
	prompt := imageProjectionPrompt(ImageMarker(keepID) + "\n" + ImageMarker(dropID))
	pruned := PruneImageMarkers(prompt, map[string]bool{keepID: true})
	require.Contains(t, pruned, ImageMarker(keepID))
	require.NotContains(t, pruned, ImageMarker(dropID))
	require.Contains(t, pruned, "[image not attached: "+dropID+"]")

	res := Project(ProjectionInput{
		Prompt: pruned,
		Images: map[string]WireImage{
			keepID: {DataURI: "data:image/png;base64,KEEP"},
			dropID: {DataURI: "data:image/png;base64,DROP"},
		},
	})
	require.True(t, res.Metadata.ImagesPlaced)
	require.Equal(t, 2, res.Metadata.ImageCount)
	joined := ""
	imageParts := 0
	for _, msg := range res.Messages {
		if parts, ok := msg.Content.([]*aispec.ChatContent); ok {
			for _, part := range parts {
				if part.Type == "image_url" {
					imageParts++
				}
				joined += part.Text
			}
		}
	}
	require.Equal(t, 2, imageParts)
	require.Contains(t, joined, "image-drop")
	require.NotContains(t, joined, ImageMarker(dropID))
}

func TestImagePartsStayBeforeAppendedTimelineText(t *testing.T) {
	imageID := "image-stable"
	dataURI := "data:image/png;base64,STABLE"
	images := map[string]WireImage{imageID: {MIME: "image/png", DataURI: dataURI}}
	p1 := imageProjectionPrompt(ImageMarker(imageID))
	p2 := strings.Replace(p1, "after image", "after image\n\nnew turn text", 1)

	r1 := projectCache(Parse(p1).Sections(), images)
	r2 := projectCache(Parse(p2).Sections(), images)
	require.NotNil(t, r1)
	require.NotNil(t, r2)

	b1, err := json.Marshal(r1.Messages)
	require.NoError(t, err)
	b2, err := json.Marshal(r2.Messages)
	require.NoError(t, err)

	common := 0
	for common < len(b1) && common < len(b2) && b1[common] == b2[common] {
		common++
	}
	for _, body := range [][]byte{b1, b2} {
		idx := strings.Index(string(body), dataURI)
		require.GreaterOrEqual(t, idx, 0)
		require.Less(t, idx, common, "image bytes must be inside the stable prefix before the appended timeline text")
	}
}

func TestDedupeImageMarkersKeepsOneWireImagePerID(t *testing.T) {
	imageID := "image-duplicate"
	marker := ImageMarker(imageID)
	prompt := strings.Replace(imageProjectionPrompt(""), "before image\n", "before image\n"+marker+"\n", 1)
	prompt = strings.Replace(prompt, "after image", marker+"\nafter image", 1)
	require.Equal(t, 2, strings.Count(prompt, marker))

	deduped := DedupeImageMarkers(prompt)
	require.Equal(t, 1, strings.Count(deduped, marker), "only the first marker may survive")
	require.Contains(t, deduped, "[image already attached earlier: "+imageID+"]")

	res := Project(ProjectionInput{
		Prompt: deduped,
		Images: map[string]WireImage{
			imageID: {MIME: "image/png", DataURI: "data:image/png;base64,DUPLICATE"},
		},
	})
	require.True(t, res.Metadata.ImagesPlaced)
	imageParts := 0
	for _, msg := range res.Messages {
		parts, ok := msg.Content.([]*aispec.ChatContent)
		if !ok {
			continue
		}
		for _, part := range parts {
			if part.Type == "image_url" {
				imageParts++
			}
		}
	}
	require.Equal(t, 1, imageParts, "duplicate Timeline references must not emit duplicate image bytes")
}

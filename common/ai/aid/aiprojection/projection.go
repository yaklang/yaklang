package aiprojection

import (
	"strings"

	"github.com/yaklang/yaklang/common/ai/aispec"
)

// ProjectionSectionKind identifies the presentation concern of a section.
// Only cache projection has a policy in this phase. The other kinds reserve a
// stable vocabulary for later request projections.
type ProjectionSectionKind string

const (
	ProjectionSectionCache    ProjectionSectionKind = "cache"
	ProjectionSectionTool     ProjectionSectionKind = "tool"
	ProjectionSectionSkill    ProjectionSectionKind = "skill"
	ProjectionSectionTimeline ProjectionSectionKind = "timeline"
	ProjectionSectionRaw      ProjectionSectionKind = "raw"
)

// ProjectionSection carries exact source bytes. Parse sets Kind and the private
// cache metadata; callers can also provide Kind and Raw as input fragments.
// Kind describes presentation, never tool or skill authorization.
type ProjectionSection struct {
	Kind    ProjectionSectionKind
	Raw     string
	content string
}

// ProjectionSections is the parser-to-projection representation. Items retain
// source order; cache contains typed, byte-exact candidates for cache policy.
// Manually constructed Items pass the nonce gate before projection. Legacy
// parser output is suitable for offline analysis, not live boundary authority.
type ProjectionSections struct {
	Original string
	Items    []ProjectionSection
	cache    cacheProjectionSections
	parsed   bool
	escaped  bool
	legacy   bool // Unsigned offline analysis; must pass the nonce gate before projection.
}

// cacheProjectionSections contains the cache-related views of Items. Parse
// prepares candidate user boundaries; the projection policy chooses a layout.
type cacheProjectionSections struct {
	staticParts []ProjectionSection
	hasOther    bool
	userRaw     string
	frozen      []ProjectionSection
	semi        []ProjectionSection
	semi2       []ProjectionSection
	timeline    []ProjectionSection
}

// ProjectionInput describes material already selected by the caller. Sections
// take precedence over Prompt; explicit RawMessages take precedence over both.
type ProjectionInput struct {
	Prompt      string
	RawMessages []aispec.ChatDetail
	ActionTools []aispec.Tool
	Sections    *ProjectionSections
	// Images resolves position-preserving image markers. When nil, the
	// process-local content-addressed registry is used.
	Images map[string]WireImage
}

type ProjectionMetadata struct {
	CacheProjected       bool
	RawMessagesPreserved bool
	ImagesPlaced         bool
	ImageCount           int
}

type ProjectionResult struct {
	Messages []aispec.ChatDetail
	Tools    []aispec.Tool
	Metadata ProjectionMetadata
}

// Project determines the provider-visible message layout without recording
// cache statistics or changing action/tool availability. Unknown section kinds
// remain ordinary prompt text; they are never dropped. Prompt strings and
// caller-built sections require the same nonce as the pre-send hook.
func Project(input ProjectionInput) (result ProjectionResult) {
	result = ProjectionResult{Tools: append([]aispec.Tool(nil), input.ActionTools...)}
	if len(input.RawMessages) > 0 {
		result.Messages = append([]aispec.ChatDetail(nil), input.RawMessages...)
		result.Metadata.RawMessagesPreserved = true
		return result
	}

	sections := input.Sections
	if sections == nil {
		sections = parseForProjection(input.Prompt).Sections()
	} else if !sections.parsed {
		prompt := sections.Original
		if len(sections.Items) > 0 {
			var builder strings.Builder
			for _, section := range sections.Items {
				builder.WriteString(section.Raw)
			}
			prompt = builder.String()
		}
		sections = parseForProjection(prompt).Sections()
	} else if sections.legacy {
		sections = parseForProjection(sections.Original).Sections()
	}
	if sections.Original == "" {
		return result
	}
	if sections.escaped {
		defer func() {
			restored := &aispec.ChatBaseHijackResult{Messages: result.Messages, Tools: result.Tools}
			restoreProjectionResult(restored)
		}()
	}

	if projected := projectCache(sections, input.Images); projected != nil && projected.IsHijacked {
		result.Messages = projected.Messages
		result.Metadata.CacheProjected = true
		result.Metadata.ImagesPlaced, result.Metadata.ImageCount = countProjectedImages(result.Messages)
		return result
	}
	result.Messages = []aispec.ChatDetail{{
		Role:    "user",
		Content: ExpandImageMarkers(sections.Original, wireImageResolver(input.Images)),
	}}
	result.Metadata.ImagesPlaced, result.Metadata.ImageCount = countProjectedImages(result.Messages)
	return result
}

func wireImageResolver(images map[string]WireImage) func(string) (WireImage, bool) {
	return func(id string) (WireImage, bool) {
		if images != nil {
			if img, ok := images[id]; ok {
				return img, true
			}
		}
		return LookupWireImage(id)
	}
}

func countProjectedImages(messages []aispec.ChatDetail) (bool, int) {
	placed, count := false, 0
	for _, message := range messages {
		parts, ok := message.Content.([]*aispec.ChatContent)
		if !ok {
			continue
		}
		for _, part := range parts {
			if part != nil && part.Type == "image_url" {
				placed = true
				count++
			}
		}
	}
	return placed, count
}

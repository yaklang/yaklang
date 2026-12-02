package aicommon

import (
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
)

// Attached resource types exposed by session_snapshot.attached_resources.
// The list is deliberately flat and typed so the sidebar can render each
// category without inspecting free-form text.
const (
	SessionSnapshotAttachedTypeBrowser       = "browser"
	SessionSnapshotAttachedTypeFile          = "file"
	SessionSnapshotAttachedTypeKnowledgeBase = "knowledge_base"

	// Knowledge base selection modes carried by Type=knowledge_base resources.
	SessionSnapshotKnowledgeBaseSelectionName  = "name"
	SessionSnapshotKnowledgeBaseSelectionAll   = "all"
	SessionSnapshotKnowledgeBaseSelectionAuto  = "auto"
	sessionSnapshotAttachedKnowledgeBaseShrink = 200
)

// SessionSnapshotAttachedResources is the session-scoped attachment inventory.
// Each task projection records the resources attached while that task ran, and
// the session projection merges them, so a file pinned in an earlier round
// stays visible for the whole session instead of disappearing with its task.
type SessionSnapshotAttachedResources struct {
	Browsers       []SessionSnapshotAttachedBrowser       `json:"browsers"`
	Files          []SessionSnapshotAttachedFile          `json:"files"`
	KnowledgeBases []SessionSnapshotAttachedKnowledgeBase `json:"knowledge_bases"`
}

// SessionSnapshotAttachedBrowser is a browser device the user linked to the
// session through the browser bridge. Its single source is the runtime-owned
// attachment state (aireact BrowserAttachmentProvider), not the parsed
// AttachedBrowserResourceData. Agent-started Rod browsers are reported
// separately in background_processes.
type SessionSnapshotAttachedBrowser struct {
	DeviceID string `json:"device_id"`
	Name     string `json:"name,omitempty"`
	// Reference is the runtime browser_ref used by browser bridge tool calls.
	Reference string `json:"browser_ref,omitempty"`
}

// SessionSnapshotAttachedFile is a user-pinned file or directory reference
// (Type=file). Literal file_content payloads and writable code slots are not
// reported here because they are not filesystem references.
type SessionSnapshotAttachedFile struct {
	Path string `json:"path"`
	// Kind mirrors AttachedFileKind* (text|image|directory|binary|missing).
	Kind string `json:"kind,omitempty"`
	Size int64  `json:"size,omitempty"`
}

// SessionSnapshotAttachedKnowledgeBase is the knowledge base scope the user
// attached for this session. Selection is name|all|auto; Note keeps the extra
// instructions a client may append to the auto-selection flag.
type SessionSnapshotAttachedKnowledgeBase struct {
	Name      string `json:"name,omitempty"`
	Selection string `json:"selection,omitempty"`
	Note      string `json:"note,omitempty"`
}

// EmptySessionSnapshotAttachedResources returns a normalized empty inventory so
// every emit replaces the whole payload without null handling on the client.
func EmptySessionSnapshotAttachedResources() *SessionSnapshotAttachedResources {
	return &SessionSnapshotAttachedResources{
		Browsers:       []SessionSnapshotAttachedBrowser{},
		Files:          []SessionSnapshotAttachedFile{},
		KnowledgeBases: []SessionSnapshotAttachedKnowledgeBase{},
	}
}

// NormalizeSessionSnapshotAttachedResources drops empty identities, removes
// duplicates and sorts every category deterministically. It always returns a
// non-nil inventory with non-nil slices.
func NormalizeSessionSnapshotAttachedResources(in *SessionSnapshotAttachedResources) *SessionSnapshotAttachedResources {
	result := EmptySessionSnapshotAttachedResources()
	if in == nil {
		return result
	}

	seenBrowsers := make(map[string]struct{}, len(in.Browsers))
	for _, browser := range in.Browsers {
		browser.DeviceID = strings.TrimSpace(browser.DeviceID)
		browser.Name = strings.TrimSpace(browser.Name)
		browser.Reference = strings.TrimSpace(browser.Reference)
		if browser.DeviceID == "" {
			continue
		}
		if _, exists := seenBrowsers[browser.DeviceID]; exists {
			continue
		}
		seenBrowsers[browser.DeviceID] = struct{}{}
		result.Browsers = append(result.Browsers, browser)
	}

	seenFiles := make(map[string]struct{}, len(in.Files))
	for _, file := range in.Files {
		file.Path = strings.TrimSpace(file.Path)
		file.Kind = strings.TrimSpace(file.Kind)
		if file.Path == "" {
			continue
		}
		if _, exists := seenFiles[file.Path]; exists {
			continue
		}
		seenFiles[file.Path] = struct{}{}
		result.Files = append(result.Files, file)
	}

	seenKnowledgeBases := make(map[string]struct{}, len(in.KnowledgeBases))
	for _, knowledgeBase := range in.KnowledgeBases {
		knowledgeBase.Name = strings.TrimSpace(knowledgeBase.Name)
		knowledgeBase.Selection = strings.TrimSpace(knowledgeBase.Selection)
		knowledgeBase.Note = strings.TrimSpace(knowledgeBase.Note)
		if knowledgeBase.Selection == "" && knowledgeBase.Name == "" && knowledgeBase.Note == "" {
			continue
		}
		identity := knowledgeBase.Selection + "\x00" + knowledgeBase.Name + "\x00" + knowledgeBase.Note
		if _, exists := seenKnowledgeBases[identity]; exists {
			continue
		}
		seenKnowledgeBases[identity] = struct{}{}
		result.KnowledgeBases = append(result.KnowledgeBases, knowledgeBase)
	}

	sort.SliceStable(result.Browsers, func(i, j int) bool {
		if result.Browsers[i].DeviceID == result.Browsers[j].DeviceID {
			return result.Browsers[i].Reference < result.Browsers[j].Reference
		}
		return result.Browsers[i].DeviceID < result.Browsers[j].DeviceID
	})
	sort.SliceStable(result.Files, func(i, j int) bool {
		return result.Files[i].Path < result.Files[j].Path
	})
	sort.SliceStable(result.KnowledgeBases, func(i, j int) bool {
		if result.KnowledgeBases[i].Selection == result.KnowledgeBases[j].Selection {
			return result.KnowledgeBases[i].Name < result.KnowledgeBases[j].Name
		}
		return result.KnowledgeBases[i].Selection < result.KnowledgeBases[j].Selection
	})
	return result
}

// MergeSessionSnapshotAttachedResources unions two inventories. It is used when
// the session projection accumulates attachments across task projections and
// retried attempts.
func MergeSessionSnapshotAttachedResources(base, next *SessionSnapshotAttachedResources) *SessionSnapshotAttachedResources {
	merged := EmptySessionSnapshotAttachedResources()
	if base != nil {
		merged.Browsers = append(merged.Browsers, base.Browsers...)
		merged.Files = append(merged.Files, base.Files...)
		merged.KnowledgeBases = append(merged.KnowledgeBases, base.KnowledgeBases...)
	}
	if next != nil {
		merged.Browsers = append(merged.Browsers, next.Browsers...)
		merged.Files = append(merged.Files, next.Files...)
		merged.KnowledgeBases = append(merged.KnowledgeBases, next.KnowledgeBases...)
	}
	return NormalizeSessionSnapshotAttachedResources(merged)
}

// BuildSessionSnapshotAttachedResources converts the parsed attached resources
// of one task plus the session browser bindings into the snapshot inventory.
// Only resources that already materialized into the task/timeline are counted,
// so an invalid attachment can never appear as if it were consumed.
// Browsers are taken from the runtime-owned bindings only; the parsed
// AttachedBrowserResourceData records are the ingestion path for those bindings
// and deliberately not counted twice (or reported when binding failed).
func BuildSessionSnapshotAttachedResources(
	resources []AttachedResourceData,
	browsers []AttachedBrowserBinding,
) *SessionSnapshotAttachedResources {
	result := EmptySessionSnapshotAttachedResources()
	for _, binding := range browsers {
		result.Browsers = append(result.Browsers, SessionSnapshotAttachedBrowser{
			DeviceID:  binding.DeviceID,
			Name:      binding.Name,
			Reference: binding.Reference,
		})
	}
	for _, resource := range resources {
		switch value := resource.(type) {
		case *AttachedFileResourceData:
			if value == nil {
				continue
			}
			result.Files = append(result.Files, SessionSnapshotAttachedFile{
				Path: value.Path,
				Kind: value.Kind,
				Size: value.Size,
			})
		case *AttachedKnowledgeBaseResourceData:
			if item, ok := sessionSnapshotKnowledgeBaseFromResource(value); ok {
				result.KnowledgeBases = append(result.KnowledgeBases, item)
			}
		}
	}
	return NormalizeSessionSnapshotAttachedResources(result)
}

func sessionSnapshotKnowledgeBaseFromResource(
	resource *AttachedKnowledgeBaseResourceData,
) (SessionSnapshotAttachedKnowledgeBase, bool) {
	if resource == nil {
		return SessionSnapshotAttachedKnowledgeBase{}, false
	}
	key := strings.TrimSpace(resource.Key)
	value := strings.TrimSpace(resource.Value)
	if value == "" {
		return SessionSnapshotAttachedKnowledgeBase{}, false
	}
	if key == CONTEXT_PROVIDER_KEY_SYSTEM_FLAG {
		switch {
		case value == CONTEXT_PROVIDER_VALUE_ALL_KNOWLEDGE_BASE:
			return SessionSnapshotAttachedKnowledgeBase{
				Selection: SessionSnapshotKnowledgeBaseSelectionAll,
			}, true
		case strings.HasPrefix(value, CONTEXT_PROVIDER_VALUE_AUTO_SELECT_KNOWLEDGE_BASE):
			note := strings.TrimSpace(strings.TrimPrefix(value, CONTEXT_PROVIDER_VALUE_AUTO_SELECT_KNOWLEDGE_BASE))
			note = strings.TrimSpace(strings.TrimLeft(note, ":-—,，"))
			return SessionSnapshotAttachedKnowledgeBase{
				Selection: SessionSnapshotKnowledgeBaseSelectionAuto,
				Note:      utils.ShrinkString(note, sessionSnapshotAttachedKnowledgeBaseShrink),
			}, true
		}
	}
	return SessionSnapshotAttachedKnowledgeBase{
		Name:      utils.ShrinkString(value, sessionSnapshotAttachedKnowledgeBaseShrink),
		Selection: SessionSnapshotKnowledgeBaseSelectionName,
	}, true
}

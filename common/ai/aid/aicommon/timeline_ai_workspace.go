package aicommon

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// TimelinePromotedKindAIWorkSpace is the Timeline control kind for the
// session-bound AI workspace. It deliberately differs from the environment
// "workspace" block (OS/arch/working dir) so the two concepts cannot be
// confused in prompts or observations.
//
// 关键词: ai workspace, session workspace, Timeline promoted kind
const TimelinePromotedKindAIWorkSpace = "ai-workspace"

// AIWorkSpaceSnapshot is the immutable workspace state carried into Timeline.
// The snapshot is self-contained: the newest upsert always contains the full
// directory set, so freeze compaction never needs to replay older deltas.
type AIWorkSpaceSnapshot struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Directories []string `json:"directories"`
}

// NormalizeAIWorkSpaceSnapshot trims and de-duplicates a snapshot and returns
// directories in caller order: the first directory is the primary directory.
// The workspace itself is only a prompt hint, so
// paths are not required to exist.
func NormalizeAIWorkSpaceSnapshot(in *AIWorkSpaceSnapshot) *AIWorkSpaceSnapshot {
	if in == nil || in.ID <= 0 {
		return nil
	}
	name := strings.NewReplacer("\r", " ", "\n", " ").Replace(strings.TrimSpace(in.Name))
	out := &AIWorkSpaceSnapshot{
		ID:          in.ID,
		Name:        strings.Join(strings.Fields(name), " "),
		Directories: make([]string, 0, len(in.Directories)),
	}
	seen := make(map[string]struct{}, len(in.Directories))
	for _, directory := range in.Directories {
		directory = strings.TrimSpace(directory)
		if directory == "" {
			continue
		}
		if _, ok := seen[directory]; ok {
			continue
		}
		seen[directory] = struct{}{}
		out.Directories = append(out.Directories, directory)
	}
	if out.Name == "" {
		return nil
	}
	return out
}

func cloneAIWorkSpaceSnapshot(in *AIWorkSpaceSnapshot) *AIWorkSpaceSnapshot {
	if in == nil {
		return nil
	}
	out := *in
	out.Directories = append([]string{}, in.Directories...)
	return &out
}

func aiWorkSpaceSnapshotEqual(left, right *AIWorkSpaceSnapshot) bool {
	if left == nil || right == nil {
		return left == right
	}
	if left.ID != right.ID || left.Name != right.Name || len(left.Directories) != len(right.Directories) {
		return false
	}
	for i := range left.Directories {
		if left.Directories[i] != right.Directories[i] {
			return false
		}
	}
	return true
}

func aiWorkSpaceKey(workspaceID int64) string {
	return fmt.Sprintf("ai-workspace:%d", workspaceID)
}

// aiWorkSpaceTimelinePayload is the Open/freeze journal payload. Every upsert
// contains the complete post-change state plus the delta relative to the
// previous state. The delta is for immediate model feedback; the full state is
// the authoritative clean snapshot.
type aiWorkSpaceTimelinePayload struct {
	WorkspaceID int64    `json:"workspace_id"`
	Name        string   `json:"name"`
	Directories []string `json:"directories"`

	Initial     bool     `json:"initial,omitempty"`
	Added       []string `json:"added,omitempty"`
	Removed     []string `json:"removed,omitempty"`
	RenamedFrom string   `json:"renamed_from,omitempty"`
}

func decodeAIWorkSpaceTimelinePayload(op *PromotableTimelineItem) (*aiWorkSpaceTimelinePayload, bool) {
	if op == nil || op.Kind != TimelinePromotedKindAIWorkSpace {
		return nil, false
	}
	var payload aiWorkSpaceTimelinePayload
	if err := json.Unmarshal([]byte(op.Payload), &payload); err != nil {
		return nil, false
	}
	if payload.WorkspaceID <= 0 || strings.TrimSpace(payload.Name) == "" {
		return nil, false
	}
	return &payload, true
}

// CurrentAIWorkSpaceSnapshot returns the latest active workspace state,
// including Open mutations. A tombstone clears the state. This is a read-only
// view used for diffing and tests; it never freezes or rewrites Timeline.
func (m *Timeline) CurrentAIWorkSpaceSnapshot() *AIWorkSpaceSnapshot {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.idToTimelineItem == nil {
		return nil
	}
	ids := append([]int64(nil), m.idToTimelineItem.Keys()...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	var current *AIWorkSpaceSnapshot
	for _, id := range ids {
		item, ok := m.idToTimelineItem.Get(id)
		if !ok || item == nil || item.deleted {
			continue
		}
		op, ok := item.value.(*PromotableTimelineItem)
		if !ok || op == nil || op.Kind != TimelinePromotedKindAIWorkSpace {
			continue
		}
		switch op.Operation {
		case TimelinePromotedOperationUpsert:
			payload, ok := decodeAIWorkSpaceTimelinePayload(op)
			if !ok {
				continue
			}
			current = &AIWorkSpaceSnapshot{
				ID:          payload.WorkspaceID,
				Name:        payload.Name,
				Directories: append([]string(nil), payload.Directories...),
			}
		case TimelinePromotedOperationDelete:
			current = nil
		}
	}
	return cloneAIWorkSpaceSnapshot(current)
}

// ApplyAIWorkSpaceSnapshot appends a workspace mutation when the snapshot
// differs from the current active state. The newest item is self-contained and
// becomes the clean state at the next freeze. Re-applying an identical snapshot
// is a no-op, including after a session restore.
func (m *Timeline) ApplyAIWorkSpaceSnapshot(timelineID int64, snapshot *AIWorkSpaceSnapshot) bool {
	if m == nil || timelineID <= 0 {
		return false
	}
	snapshot = NormalizeAIWorkSpaceSnapshot(snapshot)
	if snapshot == nil {
		return false
	}

	m.aiWorkSpaceMu.Lock()
	defer m.aiWorkSpaceMu.Unlock()

	current := m.CurrentAIWorkSpaceSnapshot()
	if current != nil && current.ID != snapshot.ID {
		// Never silently switch identity through an update notification.
		// Explicit creation clears the stale workspace state before applying this.
		return false
	}
	if aiWorkSpaceSnapshotEqual(current, snapshot) {
		return false
	}

	payload := aiWorkSpaceTimelinePayload{
		WorkspaceID: snapshot.ID,
		Name:        snapshot.Name,
		Directories: append([]string(nil), snapshot.Directories...),
		Initial:     current == nil,
	}
	if current != nil {
		payload.Added, payload.Removed = diffAIWorkSpaceDirectories(current.Directories, snapshot.Directories)
		if current.Name != snapshot.Name {
			payload.RenamedFrom = current.Name
		}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return false
	}
	return m.PushPromotable(timelineID, TimelinePromotedKindAIWorkSpace,
		TimelinePromotedTargetSemiDynamic1, aiWorkSpaceKey(snapshot.ID),
		TimelinePromotedOperationUpsert, string(raw))
}

// ClearAIWorkSpace writes a tombstone for the bound workspace. It never deletes
// disk content and never switches to another workspace.
func (m *Timeline) ClearAIWorkSpace(timelineID int64, workspaceID int64) bool {
	if m == nil || timelineID <= 0 || workspaceID <= 0 {
		return false
	}
	m.aiWorkSpaceMu.Lock()
	defer m.aiWorkSpaceMu.Unlock()

	current := m.CurrentAIWorkSpaceSnapshot()
	if current == nil || current.ID != workspaceID {
		return false
	}
	return m.PushPromotable(timelineID, TimelinePromotedKindAIWorkSpace,
		TimelinePromotedTargetSemiDynamic1, aiWorkSpaceKey(workspaceID),
		TimelinePromotedOperationDelete, "")
}

func diffAIWorkSpaceDirectories(previous, next []string) (added, removed []string) {
	previousSet := make(map[string]struct{}, len(previous))
	nextSet := make(map[string]struct{}, len(next))
	for _, directory := range previous {
		previousSet[directory] = struct{}{}
	}
	for _, directory := range next {
		nextSet[directory] = struct{}{}
		if _, ok := previousSet[directory]; !ok {
			added = append(added, directory)
		}
	}
	for _, directory := range previous {
		if _, ok := nextSet[directory]; !ok {
			removed = append(removed, directory)
		}
	}
	sort.Strings(added)
	sort.Strings(removed)
	return added, removed
}

// timelineAIWorkSpaceOpenPrompt renders the unfrozen mutation. It intentionally
// shows only the delta; the complete state is rendered after freeze by
// renderPromotedAIWorkSpaceContent.
func timelineAIWorkSpaceOpenPrompt(op *PromotableTimelineItem) string {
	if op == nil || op.Kind != TimelinePromotedKindAIWorkSpace {
		return ""
	}
	nonce := StablePromptNonce("ai-workspace-open", fmt.Sprint(op.ID))
	if op.Operation == TimelinePromotedOperationDelete {
		return fmt.Sprintf("<|AI_WORKSPACE_DELTA_%s|>\n[workspace_delta]\nworkspace: %s\n[TOMBSTONE] 该工作区已从本会话上下文移除；本会话不会切换到其他工作区，除非显式创建并绑定新工作区。\n<|AI_WORKSPACE_DELTA_END_%s|>",
			nonce, op.Key, nonce)
	}
	payload, ok := decodeAIWorkSpaceTimelinePayload(op)
	if !ok {
		return fmt.Sprintf("<|AI_WORKSPACE_DELTA_%s|>\n[workspace_delta]\n[INVALID] 无效工作区载荷。\n<|AI_WORKSPACE_DELTA_END_%s|>", nonce, nonce)
	}

	var buf strings.Builder
	if payload.Initial {
		fmt.Fprintf(&buf, "<|AI_WORKSPACE_INITIAL_%s|>\n", nonce)
		buf.WriteString("[workspace_initial]\n")
	} else {
		fmt.Fprintf(&buf, "<|AI_WORKSPACE_DELTA_%s|>\n", nonce)
		buf.WriteString("[workspace_delta]\n")
		buf.WriteString("This snapshot replaces earlier workspace directory state, including the frozen base; use the latest snapshot.\n")
	}
	fmt.Fprintf(&buf, "workspace: %s (id: %d)\n", payload.Name, payload.WorkspaceID)
	if len(payload.Directories) > 0 {
		fmt.Fprintf(&buf, "primary directory: %s\n", payload.Directories[0])
	} else {
		buf.WriteString("primary directory: none\ndirectories: []\nWorkspace remains bound. Use the Session working dir from Environment as the default working path, not AI Artifacts dir; previous workspace paths no longer apply.\n")
	}
	if payload.RenamedFrom != "" {
		fmt.Fprintf(&buf, "renamed_from: %s\n", payload.RenamedFrom)
	}
	if len(payload.Directories) > 0 {
		buf.WriteString("directories:\n")
		for _, directory := range payload.Directories {
			fmt.Fprintf(&buf, "- %s\n", directory)
		}
	}
	if !payload.Initial {
		if len(payload.Added) > 0 {
			buf.WriteString("added directories:\n")
			for _, directory := range payload.Added {
				fmt.Fprintf(&buf, "- %s\n", directory)
			}
		}
		if len(payload.Removed) > 0 {
			buf.WriteString("removed directories:\n")
			for _, directory := range payload.Removed {
				fmt.Fprintf(&buf, "- %s\n", directory)
			}
		}
		if len(payload.Directories) > 0 && len(payload.Added) == 0 && len(payload.Removed) == 0 && payload.RenamedFrom == "" {
			buf.WriteString("directory order updated.\n")
		}
	}
	if payload.Initial {
		buf.WriteString("<|AI_WORKSPACE_INITIAL_END_")
		buf.WriteString(nonce)
		buf.WriteString("|>")
	} else {
		buf.WriteString("<|AI_WORKSPACE_DELTA_END_")
		buf.WriteString(nonce)
		buf.WriteString("|>")
	}
	return buf.String()
}

func renderAIWorkSpaceCleanStatePayload(payload *aiWorkSpaceTimelinePayload, nonce string) string {
	if payload == nil || payload.WorkspaceID <= 0 || strings.TrimSpace(payload.Name) == "" {
		return ""
	}
	var buf strings.Builder
	fmt.Fprintf(&buf, "<|AI_WORKSPACE_CONTEXT_%s|>\n", nonce)
	buf.WriteString("== Frozen AI Workspace State (from Timeline) ==\n")
	buf.WriteString("If Timeline Open contains a newer workspace_delta, use its complete directory state instead of this base state.\n")
	fmt.Fprintf(&buf, "workspace: %s (id: %d)\n", payload.Name, payload.WorkspaceID)
	if len(payload.Directories) > 0 {
		fmt.Fprintf(&buf, "primary directory: %s\n", payload.Directories[0])
		buf.WriteString("directories:\n")
	} else {
		buf.WriteString("primary directory: none\ndirectories: []\nWorkspace remains bound. Use the Session working dir from Environment as the default working path, not AI Artifacts dir; previous workspace paths no longer apply.\n")
	}
	for _, directory := range payload.Directories {
		fmt.Fprintf(&buf, "- %s\n", directory)
	}
	fmt.Fprintf(&buf, "<|AI_WORKSPACE_CONTEXT_END_%s|>", nonce)
	return buf.String()
}

// aiWorkSpaceCompressionText supplies compression with the current clean state,
// not the Open change history. A workspace change is state replacement, so old
// deltas must never be concatenated into compression input.
func aiWorkSpaceCompressionText(op *PromotableTimelineItem) string {
	payload, ok := decodeAIWorkSpaceTimelinePayload(op)
	if !ok {
		return ""
	}
	return renderAIWorkSpaceCleanStatePayload(payload, StablePromptNonce("compression-ai-workspace", op.Key))
}

// renderPromotedAIWorkSpaceContent renders the clean state after freeze. Only
// the newest self-contained snapshot is visible; compaction retires older
// deltas during the same freeze transaction.
func renderPromotedAIWorkSpaceContent(state *TimelinePromotedState) string {
	if state == nil {
		return ""
	}
	entries := state.Entries[TimelinePromotedTargetSemiDynamic1][TimelinePromotedKindAIWorkSpace]
	if len(entries) == 0 {
		return ""
	}
	ordered := make([]*PromotedTimelineEntry, 0, len(entries))
	for _, entry := range entries {
		if entry != nil && strings.TrimSpace(entry.Payload) != "" {
			ordered = append(ordered, entry)
		}
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].SourceItemID == ordered[j].SourceItemID {
			return ordered[i].Key < ordered[j].Key
		}
		return ordered[i].SourceItemID < ordered[j].SourceItemID
	})

	var blocks []string
	for _, entry := range ordered {
		var payload aiWorkSpaceTimelinePayload
		if json.Unmarshal([]byte(entry.Payload), &payload) != nil {
			continue
		}
		rendered := renderAIWorkSpaceCleanStatePayload(&payload, StablePromptNonce("session-ai-workspace", entry.Key))
		if rendered != "" {
			blocks = append(blocks, rendered)
		}
	}
	return strings.Join(blocks, "\n\n")
}

// compactAIWorkSpaceItemsLocked keeps only the newest journal item per
// workspace key at a freeze boundary. The freeze itself already invalidates the
// prefix cache, so rewriting the clean state and retiring old deltas here does
// not add another cache miss. The newest item is self-contained.
func (m *Timeline) compactAIWorkSpaceItemsLocked(throughID int64) int {
	if m == nil || m.idToTimelineItem == nil || throughID <= 0 {
		return 0
	}
	latest := make(map[string]int64)
	ids := append([]int64(nil), m.idToTimelineItem.Keys()...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		if id > throughID {
			break
		}
		item, ok := m.idToTimelineItem.Get(id)
		if !ok || item == nil || item.deleted {
			continue
		}
		op, ok := item.value.(*PromotableTimelineItem)
		if !ok || op == nil || op.Kind != TimelinePromotedKindAIWorkSpace {
			continue
		}
		latest[op.Key] = id
	}
	retired := 0
	for _, id := range ids {
		if id > throughID {
			break
		}
		item, ok := m.idToTimelineItem.Get(id)
		if !ok || item == nil || item.deleted {
			continue
		}
		op, ok := item.value.(*PromotableTimelineItem)
		if !ok || op == nil || op.Kind != TimelinePromotedKindAIWorkSpace {
			continue
		}
		if latest[op.Key] != id {
			m.retireTimelineItemLocked(id)
			retired++
		}
	}
	return retired
}

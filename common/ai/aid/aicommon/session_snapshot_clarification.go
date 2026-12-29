package aicommon

import (
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/ai/aid/interaction"
)

const maxSessionTaskClarificationItems = 50

// SessionSnapshotClarificationStats partitions all tracked questions into
// mutually exclusive status buckets so Total equals the sum of every bucket.
type SessionSnapshotClarificationStats struct {
	Total     int `json:"total"`
	Pending   int `json:"pending"`
	Submitted int `json:"submitted"`
	Skipped   int `json:"skipped"`
	Expired   int `json:"expired"`
	Cancelled int `json:"cancelled"`
	Resolved  int `json:"resolved"`
	Deferred  int `json:"deferred"`
}

// SessionSnapshotClarificationItem is a durable, task-scoped projection of a
// blocking or async question/form interaction and its latest answer state.
type SessionSnapshotClarificationItem struct {
	ID            string `json:"id"`
	TaskID        string `json:"task_id,omitempty"`
	Mode          string `json:"mode"`
	Kind          string `json:"kind"`
	RecipientKind string `json:"recipient_kind,omitempty"`
	ServerName    string `json:"server_name,omitempty"`
	Title         string `json:"title,omitempty"`
	Summary       string `json:"summary"`
	State         string `json:"state"`
	Resolution    string `json:"resolution,omitempty"`
	ResolveReason string `json:"resolve_reason,omitempty"`
	Answer        string `json:"answer,omitempty"`
	Touched       bool   `json:"touched,omitempty"`
	CreatedAt     int64  `json:"created_at,omitempty"`
	UpdatedAt     int64  `json:"updated_at,omitempty"`
}

// SessionTaskClarificationSnapshot is the full per-task clarification view
// embedded on task_snapshot and task projections.
type SessionTaskClarificationSnapshot struct {
	Items []SessionSnapshotClarificationItem `json:"items"`
	Stats SessionSnapshotClarificationStats  `json:"stats"`
}

type SessionSnapshotClarificationTaskSummary struct {
	TaskID string                             `json:"task_id"`
	Stats  SessionSnapshotClarificationStats  `json:"stats"`
	Items  []SessionSnapshotClarificationItem `json:"items"`
}

// SessionSnapshotClarificationSummary carries cumulative session counts and
// per-task breakdowns inside session_snapshot.
type SessionSnapshotClarificationSummary struct {
	Stats  SessionSnapshotClarificationStats         `json:"stats"`
	ByTask []SessionSnapshotClarificationTaskSummary `json:"by_task"`
}

type sessionSnapshotClarificationScope struct {
	Items []SessionSnapshotClarificationItem `json:"items"`
}

// ClassifyClarificationStatus maps (state, resolution) to one canonical bucket.
func ClassifyClarificationStatus(state, resolution string) string {
	state = strings.TrimSpace(state)
	resolution = strings.TrimSpace(resolution)
	switch state {
	case "submitted":
		return "submitted"
	case "skipped":
		return "skipped"
	case "cancelled":
		if resolution == ClarificationResolutionResolved {
			return "resolved"
		}
		return "cancelled"
	case "expired":
		if resolution == ClarificationResolutionResolved {
			return "resolved"
		}
		return "expired"
	default:
		if resolution == ClarificationResolutionDeferred {
			return "deferred"
		}
		if resolution == ClarificationResolutionResolved {
			return "resolved"
		}
		return "pending"
	}
}

func computeClarificationStats(items []SessionSnapshotClarificationItem) SessionSnapshotClarificationStats {
	var stats SessionSnapshotClarificationStats
	for _, item := range items {
		stats.Total++
		switch ClassifyClarificationStatus(item.State, item.Resolution) {
		case "submitted":
			stats.Submitted++
		case "skipped":
			stats.Skipped++
		case "expired":
			stats.Expired++
		case "cancelled":
			stats.Cancelled++
		case "resolved":
			stats.Resolved++
		case "deferred":
			stats.Deferred++
		default:
			stats.Pending++
		}
	}
	return stats
}

func buildSessionTaskClarifications(scope *sessionSnapshotClarificationScope) *SessionTaskClarificationSnapshot {
	if scope == nil || len(scope.Items) == 0 {
		return &SessionTaskClarificationSnapshot{
			Items: []SessionSnapshotClarificationItem{},
		}
	}
	copied := make([]SessionSnapshotClarificationItem, len(scope.Items))
	copy(copied, scope.Items)
	return &SessionTaskClarificationSnapshot{
		Items: copied,
		Stats: computeClarificationStats(copied),
	}
}

func cloneSessionTaskClarifications(src *SessionTaskClarificationSnapshot) *SessionTaskClarificationSnapshot {
	if src == nil {
		return nil
	}
	raw, err := json.Marshal(src)
	if err != nil {
		return nil
	}
	var copied SessionTaskClarificationSnapshot
	if json.Unmarshal(raw, &copied) != nil {
		return nil
	}
	if copied.Items == nil {
		copied.Items = []SessionSnapshotClarificationItem{}
	}
	copied.Stats = computeClarificationStats(copied.Items)
	return &copied
}

func titleFromQuestionRequest(req interaction.QuestionRequest) string {
	if req.Form != nil {
		return strings.TrimSpace(req.Form.Title)
	}
	titles := make([]string, 0, len(req.Questions))
	for _, q := range req.Questions {
		if title := strings.TrimSpace(q.Title); title != "" {
			titles = append(titles, title)
		}
	}
	return strings.Join(titles, " / ")
}

func formatClarificationAnswerForSnapshot(answer string) string {
	trimmed := strings.TrimSpace(answer)
	if trimmed == "" {
		return ""
	}
	trimmed = strings.TrimPrefix(trimmed, "对追问的回答：\n")
	trimmed = strings.TrimPrefix(trimmed, "对追问的回答：")
	return strings.TrimSpace(trimmed)
}

func buildClarificationSnapshotItemFromQuestion(q *uiQuestion) SessionSnapshotClarificationItem {
	if q == nil {
		return SessionSnapshotClarificationItem{}
	}
	req := q.Request
	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		mode = "blocking"
	}
	kind := "choice"
	if req.Form != nil {
		kind = "form"
	}
	return SessionSnapshotClarificationItem{
		ID:            strings.TrimSpace(req.ID),
		TaskID:        strings.TrimSpace(req.TaskID),
		Mode:          mode,
		Kind:          kind,
		RecipientKind: strings.TrimSpace(req.ReplyTo.Kind),
		ServerName:    strings.TrimSpace(req.ReplyTo.ServerName),
		Title:         titleFromQuestionRequest(req),
		Summary:       summarizeQuestionRequest(req),
		State:         strings.TrimSpace(req.State),
		Resolution:    strings.TrimSpace(req.Resolution),
		ResolveReason: strings.TrimSpace(req.ResolveReason),
		Answer:        formatClarificationAnswerForSnapshot(q.answer),
		Touched:       req.Touched,
		CreatedAt:     q.createdAt,
		UpdatedAt:     q.updatedAt,
	}
}

func normalizeClarificationSnapshotItem(item SessionSnapshotClarificationItem) SessionSnapshotClarificationItem {
	item.ID = strings.TrimSpace(item.ID)
	item.TaskID = strings.TrimSpace(item.TaskID)
	item.Mode = strings.TrimSpace(item.Mode)
	if item.Mode == "" {
		item.Mode = "blocking"
	}
	item.Kind = strings.TrimSpace(item.Kind)
	if item.Kind == "" {
		item.Kind = "choice"
	}
	item.State = strings.TrimSpace(item.State)
	if item.State == "" {
		item.State = "pending"
	}
	item.Resolution = strings.TrimSpace(item.Resolution)
	item.ResolveReason = strings.TrimSpace(item.ResolveReason)
	item.Title = strings.TrimSpace(item.Title)
	item.Summary = strings.TrimSpace(item.Summary)
	item.Answer = strings.TrimSpace(item.Answer)
	return item
}

func upsertClarificationScopeItem(scope *sessionSnapshotClarificationScope, incoming SessionSnapshotClarificationItem, preserveExisting bool) bool {
	if scope == nil || incoming.ID == "" {
		return false
	}
	incoming = normalizeClarificationSnapshotItem(incoming)
	now := time.Now().Unix()
	for i := range scope.Items {
		existing := &scope.Items[i]
		if existing.ID != incoming.ID {
			continue
		}
		if preserveExisting {
			// During DB event journal recovery, preserve timestamps and any
			// already-persisted answer/resolution details when incoming lacks them.
			if incoming.CreatedAt <= 0 {
				incoming.CreatedAt = existing.CreatedAt
			}
			if incoming.UpdatedAt <= 0 {
				incoming.UpdatedAt = existing.UpdatedAt
			}
			if incoming.Answer == "" && existing.Answer != "" && incoming.State == existing.State {
				incoming.Answer = existing.Answer
			}
		} else {
			if incoming.CreatedAt <= 0 {
				if existing.CreatedAt > 0 {
					incoming.CreatedAt = existing.CreatedAt
				} else {
					incoming.CreatedAt = now
				}
			}
			if incoming.UpdatedAt <= 0 {
				incoming.UpdatedAt = now
			}
			if incoming.Answer == "" && existing.Answer != "" && incoming.State == "submitted" {
				incoming.Answer = existing.Answer
			}
		}
		if *existing == incoming {
			return false
		}
		*existing = incoming
		return true
	}
	if incoming.CreatedAt <= 0 && !preserveExisting {
		incoming.CreatedAt = now
	}
	if incoming.UpdatedAt <= 0 && !preserveExisting {
		incoming.UpdatedAt = incoming.CreatedAt
	}
	if len(scope.Items) >= maxSessionTaskClarificationItems {
		scope.Items = append(scope.Items[1:], incoming)
		return true
	}
	scope.Items = append(scope.Items, incoming)
	return true
}

func (s *sessionSnapshotDocumentStore) taskClarificationsLocked(taskID string) *SessionTaskClarificationSnapshot {
	if scope := s.document.ClarificationScopes[taskID]; scope != nil {
		return buildSessionTaskClarifications(scope)
	}
	return buildSessionTaskClarifications(nil)
}

func (s *sessionSnapshotDocumentStore) clarificationSummaryLocked() *SessionSnapshotClarificationSummary {
	result := &SessionSnapshotClarificationSummary{
		ByTask: make([]SessionSnapshotClarificationTaskSummary, 0, len(s.document.ClarificationScopes)),
	}
	for taskID, scope := range s.document.ClarificationScopes {
		if scope == nil || len(scope.Items) == 0 {
			continue
		}
		taskSnap := buildSessionTaskClarifications(scope)
		result.ByTask = append(result.ByTask, SessionSnapshotClarificationTaskSummary{
			TaskID: taskID,
			Stats:  taskSnap.Stats,
			Items:  taskSnap.Items,
		})
		result.Stats.Total += taskSnap.Stats.Total
		result.Stats.Pending += taskSnap.Stats.Pending
		result.Stats.Submitted += taskSnap.Stats.Submitted
		result.Stats.Skipped += taskSnap.Stats.Skipped
		result.Stats.Expired += taskSnap.Stats.Expired
		result.Stats.Cancelled += taskSnap.Stats.Cancelled
		result.Stats.Resolved += taskSnap.Stats.Resolved
		result.Stats.Deferred += taskSnap.Stats.Deferred
	}
	sort.Slice(result.ByTask, func(i, j int) bool { return result.ByTask[i].TaskID < result.ByTask[j].TaskID })
	return result
}

func (c *Config) recordSessionSnapshotClarificationsInternal(preserveExisting bool, items ...SessionSnapshotClarificationItem) bool {
	if c == nil || len(items) == 0 {
		return false
	}
	store := c.getSessionSnapshotDocumentStore()
	store.mu.Lock()
	defer store.mu.Unlock()
	store.ensureLoadedLocked(c)
	if store.document.ClarificationScopes == nil {
		store.document.ClarificationScopes = make(map[string]*sessionSnapshotClarificationScope)
	}

	changedTasks := make(map[string]struct{})
	for _, item := range items {
		item = normalizeClarificationSnapshotItem(item)
		if item.ID == "" {
			continue
		}
		taskID := item.TaskID
		if taskID == "" {
			taskID = strings.TrimSpace(c.resolveHotpatchCurrentTaskId())
			item.TaskID = taskID
		}
		if taskID == "" {
			continue
		}
		scope := store.document.ClarificationScopes[taskID]
		if scope == nil {
			scope = &sessionSnapshotClarificationScope{}
			store.document.ClarificationScopes[taskID] = scope
		}
		if upsertClarificationScopeItem(scope, item, preserveExisting) {
			changedTasks[taskID] = struct{}{}
		}
	}
	if len(changedTasks) == 0 {
		return false
	}

	now := time.Now().Unix()
	for taskID := range changedTasks {
		// Update even terminal tasks so deferred async questions answered or
		// skipped after the originating task finished reflect in task_snapshot.
		if entry := store.document.Tasks[taskID]; entry != nil {
			taskClar := store.taskClarificationsLocked(taskID)
			entry.Clarifications = taskClar
			if entry.Snapshot != nil {
				entry.Snapshot.Clarifications = cloneSessionTaskClarifications(taskClar)
			}
			entry.Revision++
			entry.UpdatedAt = now
		}
	}
	store.document.Revision++
	store.document.UpdatedAt = now
	if store.document.Session != nil {
		store.document.Session.Clarifications = store.clarificationSummaryLocked()
		store.document.Session.Revision = store.document.Revision
		store.document.Session.UpdatedAt = store.document.UpdatedAt
	}
	store.persistLocked(c)
	return true
}

// RecordSessionSnapshotClarifications persists blocking or async question state
// transitions into the durable session snapshot document and schedules an emit.
func (c *Config) RecordSessionSnapshotClarifications(items ...SessionSnapshotClarificationItem) {
	if c.recordSessionSnapshotClarificationsInternal(false, items...) {
		c.NotifySessionSnapshotEmit()
	}
}

func (c *Config) syncRestoredSessionSnapshotClarifications(items ...SessionSnapshotClarificationItem) {
	c.recordSessionSnapshotClarificationsInternal(true, items...)
}

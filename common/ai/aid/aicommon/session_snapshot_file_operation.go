package aicommon

import (
	"sort"
	"strings"
	"time"
)

const (
	SessionSnapshotFileOperationRead  = "read"
	SessionSnapshotFileOperationWrite = "write"

	// SessionSnapshotFileOperationLimit keeps the snapshot payload bounded.
	// Once the limit is reached new paths are dropped and
	// FileOperationsTruncated is set; known paths still keep counting.
	SessionSnapshotFileOperationLimit = 100

	// SessionSnapshotFileEditNodeID is the frontend event node for live file
	// add/remove summaries.
	SessionSnapshotFileEditNodeID = "file_edit"
)

// SessionSnapshotFileOperation is the bounded per-file read/write summary.
// AddedLines and RemovedLines are cumulative for this path.
type SessionSnapshotFileOperation struct {
	Path            string `json:"path"`
	ReadCount       int    `json:"read_count"`
	WriteCount      int    `json:"write_count"`
	AddedLines      int    `json:"added_lines"`
	RemovedLines    int    `json:"removed_lines"`
	LastAction      string `json:"last_action,omitempty"`
	LastAt          int64  `json:"last_at,omitempty"`
	DiffUnavailable bool   `json:"diff_unavailable,omitempty"`
	Binary          bool   `json:"binary,omitempty"`
}

// FileEditEventPayload is emitted once per successful write file action.
// AddedLines/RemovedLines describe this single operation only; cumulative
// per-path totals live in the bounded session snapshot instead.
type FileEditEventPayload struct {
	RuntimeID       string `json:"runtime_id,omitempty"`
	Path            string `json:"path"`
	Action          string `json:"action"`
	AddedLines      int    `json:"added_lines"`
	RemovedLines    int    `json:"removed_lines"`
	DiffUnavailable bool   `json:"diff_unavailable,omitempty"`
	Binary          bool   `json:"binary,omitempty"`
}

// sessionSnapshotFileAction is the normalized file-action telemetry produced by
// yakit.File / YakitFileAction. It is the single source of truth for file
// operation stats: callers do not need to know which tool emitted it.
type sessionSnapshotFileAction struct {
	Path            string
	Action          string
	IsDir           bool
	AddedLines      int
	RemovedLines    int
	DiffUnavailable bool
	Binary          bool
	HasLineStats    bool
}

func normalizeSessionSnapshotFileOperationAction(action string) string {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case SessionSnapshotFileOperationRead:
		return SessionSnapshotFileOperationRead
	case SessionSnapshotFileOperationWrite:
		return SessionSnapshotFileOperationWrite
	default:
		return ""
	}
}

func mergeSessionSnapshotFileOperation(base, next SessionSnapshotFileOperation) SessionSnapshotFileOperation {
	base.ReadCount += next.ReadCount
	base.WriteCount += next.WriteCount
	base.AddedLines += next.AddedLines
	base.RemovedLines += next.RemovedLines
	base.DiffUnavailable = base.DiffUnavailable || next.DiffUnavailable
	base.Binary = base.Binary || next.Binary
	if next.LastAt >= base.LastAt {
		if next.LastAction != "" {
			base.LastAction = next.LastAction
		}
		base.LastAt = next.LastAt
	}
	return base
}

// NormalizeSessionSnapshotFileOperations deduplicates by path, sorts and
// bounds the per-file summary. It returns the normalized list, the number of
// distinct paths and whether any paths were dropped because of the limit.
func NormalizeSessionSnapshotFileOperations(in []SessionSnapshotFileOperation) ([]SessionSnapshotFileOperation, int, bool) {
	capacity := len(in)
	if capacity > SessionSnapshotFileOperationLimit {
		capacity = SessionSnapshotFileOperationLimit
	}
	result := make([]SessionSnapshotFileOperation, 0, capacity)
	indexes := make(map[string]int, capacity)
	truncated := false
	for _, op := range in {
		op.Path = strings.TrimSpace(op.Path)
		if op.Path == "" {
			continue
		}
		op.LastAction = normalizeSessionSnapshotFileOperationAction(op.LastAction)
		if index, exists := indexes[op.Path]; exists {
			result[index] = mergeSessionSnapshotFileOperation(result[index], op)
			continue
		}
		if len(result) >= SessionSnapshotFileOperationLimit {
			truncated = true
			continue
		}
		indexes[op.Path] = len(result)
		result = append(result, op)
	}
	sortSessionSnapshotFileOperations(result)
	return result, len(result), truncated
}

// sortSessionSnapshotFileOperations keeps the most recently touched files first
// so the sidebar can render live activity without a separate event log.
func sortSessionSnapshotFileOperations(operations []SessionSnapshotFileOperation) {
	sort.SliceStable(operations, func(i, j int) bool {
		if operations[i].LastAt != operations[j].LastAt {
			return operations[i].LastAt > operations[j].LastAt
		}
		return operations[i].Path < operations[j].Path
	})
}

func countSessionSnapshotFileOperationPaths(operations []SessionSnapshotFileOperation) int {
	return len(operations)
}

// MergeSessionSnapshotFileOperations unions task-scoped file summaries for the
// cumulative session view.
func MergeSessionSnapshotFileOperations(base, next []SessionSnapshotFileOperation) ([]SessionSnapshotFileOperation, int, bool) {
	if len(base) == 0 {
		return NormalizeSessionSnapshotFileOperations(next)
	}
	if len(next) == 0 {
		return NormalizeSessionSnapshotFileOperations(base)
	}
	combined := make([]SessionSnapshotFileOperation, 0, len(base)+len(next))
	combined = append(combined, base...)
	combined = append(combined, next...)
	return NormalizeSessionSnapshotFileOperations(combined)
}

func normalizeSessionSnapshotExecutionFileOperations(execution *SessionSnapshotExecution) {
	if execution == nil {
		return
	}
	operations, count, truncated := NormalizeSessionSnapshotFileOperations(execution.FileOperations)
	execution.FileOperations = operations
	execution.FileOperationCount = count
	execution.FileOperationsTruncated = execution.FileOperationsTruncated || truncated
}

func (c *Config) recordSessionSnapshotFileOperation(update SessionSnapshotFileOperation) (*SessionSnapshotFileOperation, bool) {
	update.Path = strings.TrimSpace(update.Path)
	if c == nil || update.Path == "" {
		return nil, false
	}
	state := c.ensureSessionSnapshotState()
	if state == nil {
		return nil, false
	}

	state.execution.mu.Lock()
	defer state.execution.mu.Unlock()
	operations := state.execution.stats.FileOperations
	index := -1
	for i := range operations {
		if operations[i].Path == update.Path {
			index = i
			break
		}
	}
	if index >= 0 {
		operations[index] = mergeSessionSnapshotFileOperation(operations[index], update)
	} else {
		if len(operations) >= SessionSnapshotFileOperationLimit {
			state.execution.stats.FileOperationsTruncated = true
			// Reads must not starve edits out of the sidebar: evict the least
			// recently touched read-only path (or the oldest path if every entry
			// is a write) so the newest edit is always visible.
			if update.WriteCount == 0 {
				return nil, false
			}
			victim := -1
			for i := range operations {
				if operations[i].WriteCount > 0 {
					continue
				}
				if victim == -1 || operations[i].LastAt < operations[victim].LastAt {
					victim = i
				}
			}
			if victim == -1 {
				for i := range operations {
					if victim == -1 || operations[i].LastAt < operations[victim].LastAt {
						victim = i
					}
				}
			}
			operations = append(operations[:victim], operations[victim+1:]...)
		}
		operations = append(operations, update)
	}
	sortSessionSnapshotFileOperations(operations)
	state.execution.stats.FileOperations = operations
	state.execution.stats.FileOperationCount = len(operations)
	for i := range operations {
		if operations[i].Path == update.Path {
			stat := operations[i]
			return &stat, true
		}
	}
	return nil, false
}

// RecordSessionSnapshotFileRead records a successful file read action.
func (c *Config) RecordSessionSnapshotFileRead(path string) bool {
	_, ok := c.recordSessionSnapshotFileOperation(SessionSnapshotFileOperation{
		Path:       path,
		ReadCount:  1,
		LastAction: SessionSnapshotFileOperationRead,
		LastAt:     time.Now().Unix(),
	})
	return ok
}

// RecordSessionSnapshotFileEdit records a successful write with cumulative
// line stats for the path.
func (c *Config) RecordSessionSnapshotFileEdit(path string, addedLines, removedLines int, diffUnavailable, binary bool) (*SessionSnapshotFileOperation, bool) {
	if addedLines < 0 {
		addedLines = 0
	}
	if removedLines < 0 {
		removedLines = 0
	}
	return c.recordSessionSnapshotFileOperation(SessionSnapshotFileOperation{
		Path:            path,
		WriteCount:      1,
		AddedLines:      addedLines,
		RemovedLines:    removedLines,
		LastAction:      SessionSnapshotFileOperationWrite,
		LastAt:          time.Now().Unix(),
		DiffUnavailable: diffUnavailable,
		Binary:          binary,
	})
}

// NotifySessionSnapshotFileAction consumes normalized yakit.File telemetry.
// It does not inspect tool names or tool params; the action itself carries the
// path and, for writes, the single-operation line stats.
func NotifySessionSnapshotFileAction(cfg AICallerConfigIf, runtimeID string, action *sessionSnapshotFileAction) {
	if action == nil || action.IsDir {
		return
	}
	c := ConfigFromAICaller(cfg)
	if c == nil {
		return
	}
	switch normalizeSessionSnapshotFileOperationAction(action.Action) {
	case SessionSnapshotFileOperationRead:
		if c.RecordSessionSnapshotFileRead(action.Path) {
			c.NotifySessionSnapshotEmit()
		}
	case SessionSnapshotFileOperationWrite:
		diffUnavailable := action.DiffUnavailable || !action.HasLineStats
		if action.HasLineStats && !diffUnavailable &&
			action.AddedLines == 0 && action.RemovedLines == 0 {
			return
		}
		if _, ok := c.RecordSessionSnapshotFileEdit(
			action.Path,
			action.AddedLines,
			action.RemovedLines,
			diffUnavailable,
			action.Binary,
		); !ok {
			return
		}
		c.emitSessionSnapshotFileEdit(
			action.Path,
			action.AddedLines,
			action.RemovedLines,
			diffUnavailable,
			action.Binary,
			runtimeID,
		)
		c.NotifySessionSnapshotEmit()
	}
}

func (c *Config) emitSessionSnapshotFileEdit(path string, added, removed int, diffUnavailable, binary bool, runtimeID string) {
	if c == nil {
		return
	}
	emitter := c.GetEmitter()
	if emitter == nil {
		return
	}
	_, _ = emitter.EmitFileEdit(FileEditEventPayload{
		RuntimeID:       runtimeID,
		Path:            path,
		Action:          SessionSnapshotFileOperationWrite,
		AddedLines:      added,
		RemovedLines:    removed,
		DiffUnavailable: diffUnavailable,
		Binary:          binary,
	})
}

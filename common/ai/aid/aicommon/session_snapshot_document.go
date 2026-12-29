package aicommon

import (
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

const SessionSnapshotDocumentSchemaVersion = 5

// SessionSnapshotTaskSummary is the lightweight task index embedded in the
// cumulative session snapshot. TaskIndex is display-only; TaskID is the stable
// lookup key.
type SessionSnapshotTaskSummary struct {
	TaskID    string                `json:"task_id"`
	TaskIndex string                `json:"task_index,omitempty"`
	TaskName  string                `json:"task_name,omitempty"`
	Attempt   int                   `json:"attempt"`
	Status    string                `json:"status"`
	IsFinal   bool                  `json:"is_final"`
	UpdatedAt int64                 `json:"updated_at"`
	TodoStats VerificationTodoStats `json:"todo_stats"`
}

type SessionTaskSnapshotAttempt struct {
	Attempt        int                               `json:"attempt"`
	Status         string                            `json:"status"`
	Revision       int64                             `json:"revision"`
	UpdatedAt      int64                             `json:"updated_at"`
	Snapshot       *SessionSnapshotTaskProjection    `json:"snapshot"`
	Todo           *SessionTaskTodoSnapshot          `json:"todo"`
	Clarifications *SessionTaskClarificationSnapshot `json:"clarifications,omitempty"`
}

// SessionTaskSnapshot is the latest materialized projection for one logical
// task. A terminal projection is frozen and remains available after the live
// task object has been pruned.
type SessionTaskSnapshot struct {
	TaskID     string `json:"task_id"`
	TaskIndex  string `json:"task_index,omitempty"`
	TaskName   string `json:"task_name,omitempty"`
	IsSubAgent bool   `json:"is_sub_agent,omitempty"`
	Attempt    int    `json:"attempt"`
	Status     string `json:"status"`
	IsFinal    bool   `json:"is_final"`
	// StartedAt is the Unix timestamp in seconds at which this task started
	// running, taken from the execution stats reset by
	// BeginSessionSnapshotExecutionForTask. The current session round starts
	// from this value.
	StartedAt        int64                             `json:"started_at,omitempty"`
	Revision         int64                             `json:"revision"`
	UpdatedAt        int64                             `json:"updated_at"`
	Snapshot         *SessionSnapshotTaskProjection    `json:"snapshot"`
	Todo             *SessionTaskTodoSnapshot          `json:"todo"`
	Clarifications   *SessionTaskClarificationSnapshot `json:"clarifications"`
	PreviousAttempts []SessionTaskSnapshotAttempt      `json:"previous_attempts,omitempty"`
}

type sessionSnapshotToolAccounting struct {
	TaskID  string `json:"task_id,omitempty"`
	Success bool   `json:"success"`
}

type sessionSnapshotFileAccounting struct {
	WriteCount int      `json:"write_count"`
	TaskIDs    []string `json:"task_ids,omitempty"`
}

// SessionSnapshotAccounting contains compact identities required to make
// cumulative counters idempotent across duplicate callbacks and restoration.
type SessionSnapshotAccounting struct {
	ToolCalls           map[string]sessionSnapshotToolAccounting    `json:"tool_calls,omitempty"`
	RuntimeTasks        map[string]string                           `json:"runtime_tasks,omitempty"`
	ModifiedFiles       map[string]sessionSnapshotFileAccounting    `json:"modified_files,omitempty"`
	BackgroundProcesses map[string]SessionSnapshotBackgroundProcess `json:"background_processes,omitempty"`
	FileWrites          int                                         `json:"file_writes"`
}

// SessionSnapshotDocument is stored as one JSON value on ai_sessions_v1. It is
// deliberately a materialized projection rather than a serialized task graph.
type SessionSnapshotDocument struct {
	SchemaVersion int   `json:"schema_version"`
	Revision      int64 `json:"revision"`
	UpdatedAt     int64 `json:"updated_at"`
	// CurrentRoundTaskID is the task that opened the current round. Its
	// StartedAt is the value exposed as session.current_round_start_at.
	CurrentRoundTaskID  string                                        `json:"current_round_task_id,omitempty"`
	Session             *SessionSnapshot                              `json:"session"`
	Tasks               map[string]*SessionTaskSnapshot               `json:"tasks"`
	TodoScopes          map[string]*sessionSnapshotTodoScope          `json:"todo_scopes,omitempty"`
	ClarificationScopes map[string]*sessionSnapshotClarificationScope `json:"clarification_scopes,omitempty"`
	Accounting          SessionSnapshotAccounting                     `json:"accounting"`
}

type sessionSnapshotDocumentStore struct {
	mu               sync.Mutex
	loaded           bool
	sessionID        string
	document         SessionSnapshotDocument
	lastPersistedRev int64
}

func newSessionSnapshotDocument() SessionSnapshotDocument {
	return SessionSnapshotDocument{
		SchemaVersion:       SessionSnapshotDocumentSchemaVersion,
		Tasks:               make(map[string]*SessionTaskSnapshot),
		TodoScopes:          make(map[string]*sessionSnapshotTodoScope),
		ClarificationScopes: make(map[string]*sessionSnapshotClarificationScope),
		Accounting: SessionSnapshotAccounting{
			ToolCalls:           make(map[string]sessionSnapshotToolAccounting),
			RuntimeTasks:        make(map[string]string),
			ModifiedFiles:       make(map[string]sessionSnapshotFileAccounting),
			BackgroundProcesses: make(map[string]SessionSnapshotBackgroundProcess),
		},
	}
}

func normalizeSessionSnapshotDocument(doc *SessionSnapshotDocument) {
	if doc.SchemaVersion < SessionSnapshotDocumentSchemaVersion {
		doc.SchemaVersion = SessionSnapshotDocumentSchemaVersion
	}
	if doc.Tasks == nil {
		doc.Tasks = make(map[string]*SessionTaskSnapshot)
	}
	if doc.TodoScopes == nil {
		doc.TodoScopes = make(map[string]*sessionSnapshotTodoScope)
	}
	if doc.ClarificationScopes == nil {
		doc.ClarificationScopes = make(map[string]*sessionSnapshotClarificationScope)
	}
	for taskID, task := range doc.Tasks {
		if task != nil {
			if scope := doc.TodoScopes[taskID]; scope != nil && scope.IsSubAgent {
				task.IsSubAgent = true
			}
		}
		if task != nil && task.Attempt <= 0 {
			task.Attempt = 1
		}
		if task != nil && task.Todo == nil {
			if scope := doc.TodoScopes[taskID]; scope != nil {
				task.Todo = buildSessionTaskTodo(scope.State)
			} else {
				task.Todo = buildSessionTaskTodo(nil)
			}
		}
		if task != nil && task.Clarifications == nil {
			task.Clarifications = buildSessionTaskClarifications(doc.ClarificationScopes[taskID])
		}
		if task != nil {
			if task.Snapshot != nil {
				normalizeSessionSnapshotExecutionFileOperations(task.Snapshot.Execution)
			}
			for _, attempt := range task.PreviousAttempts {
				if attempt.Snapshot != nil {
					normalizeSessionSnapshotExecutionFileOperations(attempt.Snapshot.Execution)
				}
			}
		}
	}
	normalizeSessionSnapshotDocumentRounds(doc)
	if doc.Accounting.ToolCalls == nil {
		doc.Accounting.ToolCalls = make(map[string]sessionSnapshotToolAccounting)
	}
	if doc.Accounting.RuntimeTasks == nil {
		doc.Accounting.RuntimeTasks = make(map[string]string)
	}
	if doc.Accounting.ModifiedFiles == nil {
		doc.Accounting.ModifiedFiles = make(map[string]sessionSnapshotFileAccounting)
	}
	if doc.Accounting.BackgroundProcesses == nil {
		doc.Accounting.BackgroundProcesses = make(map[string]SessionSnapshotBackgroundProcess)
	}
	if doc.Session != nil {
		NormalizeSessionSnapshot(doc.Session)
	}
	normalizeSessionSnapshotDocumentExecutionSeconds(doc)
}

func normalizeSessionSnapshotDocumentRounds(doc *SessionSnapshotDocument) {
	if doc == nil || doc.Session == nil {
		return
	}
	totalRounds := 0
	for _, task := range doc.Tasks {
		if task != nil && !task.IsSubAgent {
			totalRounds++
		}
	}
	doc.Session.TotalRounds = totalRounds
	if totalRounds == 0 {
		doc.Session.CurrentRound = 0
		doc.Session.CurrentRoundStartAt = 0
		doc.CurrentRoundTaskID = ""
		return
	}
	if _, ok := doc.Tasks[doc.CurrentRoundTaskID]; !ok {
		doc.CurrentRoundTaskID = ""
	}
	if doc.Session.CurrentRound <= 0 || doc.Session.CurrentRound > totalRounds {
		doc.Session.CurrentRound = totalRounds
	}
}

func normalizeSessionSnapshotDocumentExecutionSeconds(doc *SessionSnapshotDocument) {
	if doc == nil {
		return
	}
	for _, task := range doc.Tasks {
		if task == nil {
			continue
		}
		normalizeSessionTaskExecutionSeconds(task.Snapshot)
		for _, attempt := range task.PreviousAttempts {
			normalizeSessionTaskExecutionSeconds(attempt.Snapshot)
		}
	}
	if doc.Session == nil || doc.Session.Execution == nil {
		return
	}

	execution := doc.Session.Execution
	if intervals := sessionSnapshotDocumentExecutionIntervals(doc); len(intervals) > 0 {
		// Task intervals are authoritative. Repair the cached aggregate while
		// loading instead of waiting for the session to execute again.
		setSessionSnapshotExecutionSeconds(
			execution,
			cumulativeSessionSnapshotExecutionSeconds(intervals),
		)
		return
	}
	if execution.ExecutionSeconds != 0 {
		setSessionSnapshotExecutionSeconds(execution, execution.ExecutionSeconds)
		return
	}
	if execution.ExecutionMinutes > 0 {
		setSessionSnapshotExecutionSeconds(
			execution,
			int64(execution.ExecutionMinutes)*int64(time.Minute/time.Second),
		)
	}
}

func normalizeSessionTaskExecutionSeconds(snapshot *SessionSnapshotTaskProjection) {
	if snapshot == nil || snapshot.Execution == nil {
		return
	}
	execution := snapshot.Execution
	if execution.StartedAt > 0 && execution.EndedAt >= execution.StartedAt {
		setSessionSnapshotExecutionSeconds(execution, execution.EndedAt-execution.StartedAt)
		return
	}
	if execution.ExecutionSeconds != 0 {
		setSessionSnapshotExecutionSeconds(execution, execution.ExecutionSeconds)
		return
	}
	if execution.ExecutionMinutes > 0 {
		setSessionSnapshotExecutionSeconds(
			execution,
			int64(execution.ExecutionMinutes)*int64(time.Minute/time.Second),
		)
	}
}

func (c *Config) getSessionSnapshotDocumentStore() *sessionSnapshotDocumentStore {
	if c == nil {
		return nil
	}
	if c.m == nil {
		c.m = new(sync.Mutex)
	}
	c.m.Lock()
	defer c.m.Unlock()
	if c.sessionSnapshotDocument == nil {
		c.sessionSnapshotDocument = &sessionSnapshotDocumentStore{document: newSessionSnapshotDocument()}
	}
	return c.sessionSnapshotDocument
}

func (s *sessionSnapshotDocumentStore) ensureLoadedLocked(c *Config) {
	requestedSessionID := ""
	if c != nil {
		requestedSessionID = strings.TrimSpace(c.PersistentSessionId)
	}
	if s.loaded && (s.sessionID != "" || requestedSessionID == "") {
		return
	}
	s.loaded = true
	if s.document.SchemaVersion == 0 {
		s.document = newSessionSnapshotDocument()
	}
	if c == nil {
		return
	}
	s.sessionID = requestedSessionID
	if s.sessionID == "" || c.GetDB() == nil {
		return
	}
	raw, err := yakit.GetAISessionMetaSnapshot(c.GetDB(), s.sessionID)
	if err != nil {
		log.Warnf("load session snapshot document failed: %v", err)
		return
	}
	if strings.TrimSpace(raw) == "" {
		return
	}
	var restored SessionSnapshotDocument
	if err := json.Unmarshal([]byte(raw), &restored); err != nil {
		log.Warnf("decode session snapshot document failed: %v", err)
		return
	}
	normalizeSessionSnapshotDocument(&restored)
	s.document = restored
	s.lastPersistedRev = restored.Revision
}

func (c *Config) recordSessionSnapshotToolAccounting(result *aitool.ToolResult) {
	if c == nil || result == nil {
		return
	}
	id := strings.TrimSpace(result.ToolCallID)
	if id == "" {
		return
	}
	store := c.getSessionSnapshotDocumentStore()
	store.mu.Lock()
	defer store.mu.Unlock()
	store.ensureLoadedLocked(c)
	if _, exists := store.document.Accounting.ToolCalls[id]; exists {
		return
	}
	taskID := c.resolveHotpatchCurrentTaskId()
	store.document.Accounting.ToolCalls[id] = sessionSnapshotToolAccounting{
		TaskID: taskID, Success: result.Success,
	}
	store.document.Accounting.RuntimeTasks[id] = taskID
}

func (c *Config) recordSessionSnapshotRuntimeAccounting(runtimeID string) {
	runtimeID = strings.TrimSpace(runtimeID)
	if c == nil || runtimeID == "" {
		return
	}
	store := c.getSessionSnapshotDocumentStore()
	store.mu.Lock()
	defer store.mu.Unlock()
	store.ensureLoadedLocked(c)
	store.document.Accounting.RuntimeTasks[runtimeID] = c.resolveHotpatchCurrentTaskId()
}

func appendUniqueString(values []string, value string) []string {
	for _, current := range values {
		if current == value {
			return values
		}
	}
	return append(values, value)
}

func (c *Config) recordSessionSnapshotFileAccounting(path string) {
	path = strings.TrimSpace(path)
	if c == nil || path == "" {
		return
	}
	store := c.getSessionSnapshotDocumentStore()
	store.mu.Lock()
	defer store.mu.Unlock()
	store.ensureLoadedLocked(c)
	entry := store.document.Accounting.ModifiedFiles[path]
	entry.WriteCount++
	if taskID := c.resolveHotpatchCurrentTaskId(); taskID != "" {
		entry.TaskIDs = appendUniqueString(entry.TaskIDs, taskID)
	}
	store.document.Accounting.ModifiedFiles[path] = entry
	store.document.Accounting.FileWrites++
}

func (c *Config) recordSessionSnapshotBackgroundProcess(process SessionSnapshotBackgroundProcess, remove bool) {
	if c == nil || strings.TrimSpace(process.ProcessID) == "" {
		return
	}
	store := c.getSessionSnapshotDocumentStore()
	store.mu.Lock()
	defer store.mu.Unlock()
	store.ensureLoadedLocked(c)
	if remove {
		delete(store.document.Accounting.BackgroundProcesses, process.ProcessID)
		return
	}
	store.document.Accounting.BackgroundProcesses[process.ProcessID] = process
}

func (s *sessionSnapshotDocumentStore) backgroundProcessesLocked() []SessionSnapshotBackgroundProcess {
	result := make([]SessionSnapshotBackgroundProcess, 0, len(s.document.Accounting.BackgroundProcesses))
	for _, process := range s.document.Accounting.BackgroundProcesses {
		result = append(result, process)
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].StartedAt == result[j].StartedAt {
			return result[i].ProcessID < result[j].ProcessID
		}
		return result[i].StartedAt < result[j].StartedAt
	})
	return result
}

// attachedResourcesLocked merges the attachment inventory of every task
// projection (including retried attempts) so a resource attached in an earlier
// round remains visible for the whole session. The latest emit contributes
// bindings that have no owning task, such as a browser linked before any task.
func (s *sessionSnapshotDocumentStore) attachedResourcesLocked(
	latest *SessionSnapshotAttachedResources,
) *SessionSnapshotAttachedResources {
	result := NormalizeSessionSnapshotAttachedResources(latest)
	for _, task := range s.document.Tasks {
		if task == nil || task.Snapshot == nil {
			continue
		}
		result = MergeSessionSnapshotAttachedResources(result, task.Snapshot.AttachedResources)
		for _, attempt := range task.PreviousAttempts {
			if attempt.Snapshot == nil {
				continue
			}
			result = MergeSessionSnapshotAttachedResources(result, attempt.Snapshot.AttachedResources)
		}
	}
	return result
}

func cloneSessionSnapshot(snapshot *SessionSnapshot) *SessionSnapshot {
	if snapshot == nil {
		return nil
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return nil
	}
	var copied SessionSnapshot
	if err := json.Unmarshal(raw, &copied); err != nil {
		return nil
	}
	NormalizeSessionSnapshot(&copied)
	return &copied
}

func cloneSessionSnapshotTaskProjection(snapshot *SessionSnapshotTaskProjection) *SessionSnapshotTaskProjection {
	if snapshot == nil {
		return nil
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return nil
	}
	var copied SessionSnapshotTaskProjection
	if err := json.Unmarshal(raw, &copied); err != nil {
		return nil
	}
	NormalizeSessionSnapshotTaskProjection(&copied)
	return &copied
}

func cloneSessionSnapshotForTask(snapshot *SessionSnapshot) *SessionSnapshotTaskProjection {
	if snapshot == nil {
		return nil
	}
	return cloneSessionSnapshotTaskProjection(&SessionSnapshotTaskProjection{
		Revision:            snapshot.Revision,
		UpdatedAt:           snapshot.UpdatedAt,
		Execution:           snapshot.Execution,
		Perception:          snapshot.Perception,
		Capabilities:        snapshot.Capabilities,
		BackgroundProcesses: snapshot.BackgroundProcesses,
		AttachedResources:   snapshot.AttachedResources,
		Tasks:               snapshot.Tasks,
		Todo:                snapshot.Todo,
	})
}

func taskSnapshotIdentity(task AIStatefulTask) (id, index, name string) {
	if task == nil {
		return "", "", ""
	}
	return strings.TrimSpace(task.GetId()), strings.TrimSpace(task.GetIndex()), strings.TrimSpace(task.GetName())
}

// BeginSessionSnapshotTask starts a new attempt when a terminal logical task is
// executed again. Previous attempts stay embedded in the same session field.
func (c *Config) BeginSessionSnapshotTask(task AIStatefulTask) {
	if c == nil || task == nil {
		return
	}
	taskID, taskIndex, taskName := taskSnapshotIdentity(task)
	if taskID == "" {
		return
	}
	store := c.getSessionSnapshotDocumentStore()
	store.mu.Lock()
	defer store.mu.Unlock()
	store.ensureLoadedLocked(c)
	existing := store.document.Tasks[taskID]
	if existing == nil || !existing.IsFinal {
		return
	}
	attempt := existing.Attempt
	if attempt <= 0 {
		attempt = 1
	}
	history := append([]SessionTaskSnapshotAttempt(nil), existing.PreviousAttempts...)
	history = append(history, SessionTaskSnapshotAttempt{
		Attempt: attempt, Status: existing.Status, Revision: existing.Revision,
		UpdatedAt: existing.UpdatedAt, Snapshot: cloneSessionSnapshotTaskProjection(existing.Snapshot),
		Todo:           cloneSessionTaskTodo(existing.Todo),
		Clarifications: cloneSessionTaskClarifications(existing.Clarifications),
	})
	store.document.Tasks[taskID] = &SessionTaskSnapshot{
		TaskID: taskID, TaskIndex: taskIndex, TaskName: taskName, IsSubAgent: existing.IsSubAgent,
		Attempt: attempt + 1, Status: "processing", Revision: existing.Revision + 1,
		StartedAt: existing.StartedAt, UpdatedAt: time.Now().Unix(), PreviousAttempts: history,
	}
}

func (s *sessionSnapshotDocumentStore) buildCumulativeExecutionLocked(c *Config, latest *SessionSnapshot) *SessionSnapshotExecution {
	result := &SessionSnapshotExecution{Status: "completed"}
	if latest != nil && latest.Execution != nil {
		result.TaskName = latest.Execution.TaskName
	}
	fileOperations := make([]SessionSnapshotFileOperation, 0)
	fileOperationsTruncated := false
	mergeFileOperations := func(execution *SessionSnapshotExecution) {
		if execution == nil {
			return
		}
		merged, _, truncated := MergeSessionSnapshotFileOperations(fileOperations, execution.FileOperations)
		fileOperations = merged
		fileOperationsTruncated = fileOperationsTruncated || execution.FileOperationsTruncated || truncated
	}
	terminalTasks := 0
	for _, task := range s.document.Tasks {
		if task == nil || task.Snapshot == nil || task.Snapshot.Execution == nil {
			continue
		}
		exec := task.Snapshot.Execution
		result.ExecutionRounds += exec.ExecutionRounds
		updateSessionSnapshotExecutionTimeRange(result, exec)
		mergeFileOperations(exec)
		for _, attempt := range task.PreviousAttempts {
			if attempt.Snapshot != nil && attempt.Snapshot.Execution != nil {
				result.ExecutionRounds += attempt.Snapshot.Execution.ExecutionRounds
				updateSessionSnapshotExecutionTimeRange(result, attempt.Snapshot.Execution)
				mergeFileOperations(attempt.Snapshot.Execution)
			}
		}
		if !task.IsFinal {
			result.Status = "processing"
		} else {
			terminalTasks++
			if task.Status == "aborted" && result.Status != "processing" {
				result.Status = "aborted"
			}
		}
	}
	if len(s.document.Tasks) == 0 || terminalTasks == 0 && result.Status != "processing" {
		result.Status = "processing"
	}
	for _, call := range s.document.Accounting.ToolCalls {
		if call.Success {
			result.ToolCallSuccess++
		} else {
			result.ToolCallFailed++
		}
	}
	result.ToolCallTotal = result.ToolCallSuccess + result.ToolCallFailed
	result.ModifiedFileCount = len(s.document.Accounting.ModifiedFiles)
	result.FileOperations = fileOperations
	result.FileOperationCount = len(fileOperations)
	result.FileOperationsTruncated = fileOperationsTruncated
	if db := c.GetDB(); db != nil {
		runtimeIDs := make([]string, 0, len(s.document.Accounting.RuntimeTasks))
		for runtimeID := range s.document.Accounting.RuntimeTasks {
			runtimeIDs = append(runtimeIDs, runtimeID)
			result.HTTPFlowCount += yakit.CountHTTPFlowByRuntimeID(db, runtimeID)
		}
		if len(runtimeIDs) > 0 {
			if levels, err := yakit.CountRiskByRuntimeIds(db, runtimeIDs...); err != nil {
				log.Warnf("refresh cumulative session risk count failed: %v", err)
			} else if levels != nil {
				result.RiskLevelCount = *levels
				result.RiskCount = int(levels.Total)
			}
		}
	}
	setSessionSnapshotExecutionSeconds(
		result,
		cumulativeSessionSnapshotExecutionSeconds(sessionSnapshotDocumentExecutionIntervals(&s.document)),
	)
	return result
}

func updateSessionSnapshotExecutionTimeRange(result, execution *SessionSnapshotExecution) {
	if result == nil || execution == nil {
		return
	}
	if execution.StartedAt > 0 && (result.StartedAt == 0 || execution.StartedAt < result.StartedAt) {
		result.StartedAt = execution.StartedAt
	}
	if execution.EndedAt > result.EndedAt {
		result.EndedAt = execution.EndedAt
	}
}

type sessionSnapshotExecutionInterval struct {
	startedAt int64
	endedAt   int64
}

func sessionSnapshotDocumentExecutionIntervals(doc *SessionSnapshotDocument) []sessionSnapshotExecutionInterval {
	if doc == nil {
		return nil
	}
	intervals := make([]sessionSnapshotExecutionInterval, 0, len(doc.Tasks))
	appendExecutionInterval := func(exec *SessionSnapshotExecution) {
		if exec == nil || exec.StartedAt <= 0 || exec.EndedAt < exec.StartedAt {
			return
		}
		intervals = append(intervals, sessionSnapshotExecutionInterval{
			startedAt: exec.StartedAt,
			endedAt:   exec.EndedAt,
		})
	}
	for _, task := range doc.Tasks {
		if task == nil || task.Snapshot == nil {
			continue
		}
		appendExecutionInterval(task.Snapshot.Execution)
		for _, attempt := range task.PreviousAttempts {
			if attempt.Snapshot != nil {
				appendExecutionInterval(attempt.Snapshot.Execution)
			}
		}
	}
	return intervals
}

// cumulativeSessionSnapshotExecutionSeconds counts merged task execution
// intervals, excluding idle gaps between tasks and overlapping concurrent work.
func cumulativeSessionSnapshotExecutionSeconds(intervals []sessionSnapshotExecutionInterval) int64 {
	if len(intervals) == 0 {
		return 0
	}
	sort.SliceStable(intervals, func(i, j int) bool {
		if intervals[i].startedAt == intervals[j].startedAt {
			return intervals[i].endedAt < intervals[j].endedAt
		}
		return intervals[i].startedAt < intervals[j].startedAt
	})

	var activeSeconds int64
	merged := intervals[0]
	for _, interval := range intervals[1:] {
		if interval.startedAt <= merged.endedAt {
			if interval.endedAt > merged.endedAt {
				merged.endedAt = interval.endedAt
			}
			continue
		}
		activeSeconds += merged.endedAt - merged.startedAt
		merged = interval
	}
	activeSeconds += merged.endedAt - merged.startedAt
	return activeSeconds
}

func (s *sessionSnapshotDocumentStore) taskSummariesLocked() []SessionSnapshotTaskSummary {
	result := make([]SessionSnapshotTaskSummary, 0, len(s.document.Tasks))
	for _, task := range s.document.Tasks {
		if task == nil {
			continue
		}
		result = append(result, SessionSnapshotTaskSummary{
			TaskID: task.TaskID, TaskIndex: task.TaskIndex, TaskName: task.TaskName,
			Attempt: task.Attempt, Status: task.Status, IsFinal: task.IsFinal, UpdatedAt: task.UpdatedAt,
			TodoStats: todoStatsForTask(task),
		})
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].UpdatedAt == result[j].UpdatedAt {
			return result[i].TaskID < result[j].TaskID
		}
		return result[i].UpdatedAt < result[j].UpdatedAt
	})
	return result
}

func (s *sessionSnapshotDocumentStore) sessionRoundsLocked(newSessionTask bool) (current, total int) {
	if s == nil {
		return 0, 0
	}
	for _, task := range s.document.Tasks {
		if task != nil && !task.IsSubAgent {
			total++
		}
	}
	if s.document.Session != nil && s.document.Session.CurrentRound > 0 {
		current = s.document.Session.CurrentRound
	}
	if newSessionTask || current <= 0 || current > total {
		current = total
	}
	return current, total
}

// currentRoundStartAtLocked mirrors how CurrentRound advances: the round start
// is the StartedAt of the task that opened the round, so retries, later emits
// and sub-agent tasks never move it.
func (s *sessionSnapshotDocumentStore) currentRoundStartAtLocked(taskID string) int64 {
	if s == nil {
		return 0
	}
	owner := s.document.CurrentRoundTaskID
	if owner == "" {
		owner = taskID
	}
	if task := s.document.Tasks[owner]; task != nil {
		return task.StartedAt
	}
	if s.document.Session != nil {
		return s.document.Session.CurrentRoundStartAt
	}
	return 0
}

func sessionSnapshotExecutionStartAt(latest *SessionSnapshot) int64 {
	if latest == nil || latest.Execution == nil {
		return 0
	}
	return latest.Execution.StartedAt
}

// MaterializeSessionSnapshot records the latest task projection, rebuilds the
// cumulative session view, and persists the complete document on AISession.
func (c *Config) MaterializeSessionSnapshot(task AIStatefulTask, latest *SessionSnapshot) *SessionSnapshot {
	if c == nil || latest == nil {
		return latest
	}
	store := c.getSessionSnapshotDocumentStore()
	store.mu.Lock()
	defer store.mu.Unlock()
	store.ensureLoadedLocked(c)

	now := time.Now().Unix()
	taskID, taskIndex, taskName := taskSnapshotIdentity(task)
	existingTask := store.document.Tasks[taskID]
	isSubAgent := task != nil && task.IsSubAgent()
	newSessionRound := taskID != "" && existingTask == nil && !isSubAgent
	if newSessionRound {
		store.document.CurrentRoundTaskID = taskID
	}
	if taskID != "" {
		if existing := existingTask; existing == nil || !existing.IsFinal {
			revision := int64(1)
			attempt := 1
			var previousAttempts []SessionTaskSnapshotAttempt
			if existing != nil {
				revision = existing.Revision + 1
				attempt = existing.Attempt
				if attempt <= 0 {
					attempt = 1
				}
				previousAttempts = existing.PreviousAttempts
			}
			status := "processing"
			if latest.Execution != nil && strings.TrimSpace(latest.Execution.Status) != "" {
				status = strings.TrimSpace(latest.Execution.Status)
			}
			taskSnapshot := cloneSessionSnapshotForTask(latest)
			taskClarifications := store.taskClarificationsLocked(taskID)
			if taskSnapshot != nil {
				taskSnapshot.Clarifications = cloneSessionTaskClarifications(taskClarifications)
				normalizeSessionTaskExecutionSeconds(taskSnapshot)
			}
			startedAt := sessionSnapshotExecutionStartAt(latest)
			if existing != nil && existing.StartedAt > 0 && (existing.Attempt > 1 || existing.IsFinal) {
				// A retry stays in the same logical round, so it keeps the start
				// recorded by the first attempt.
				startedAt = existing.StartedAt
			}
			store.document.Tasks[taskID] = &SessionTaskSnapshot{
				TaskID: taskID, TaskIndex: taskIndex, TaskName: taskName, IsSubAgent: isSubAgent,
				Attempt: attempt, Status: status, IsFinal: isSessionSnapshotExecutionTerminal(status),
				StartedAt: startedAt,
				Revision:  revision, UpdatedAt: now, Snapshot: taskSnapshot,
				PreviousAttempts: previousAttempts,
				Todo:             store.taskTodoLocked(taskID),
				Clarifications:   taskClarifications,
			}
		}
	}

	store.document.Revision++
	store.document.UpdatedAt = now
	session := cloneSessionSnapshot(latest)
	if session == nil {
		session = &SessionSnapshot{}
	}
	session.Revision = store.document.Revision
	session.UpdatedAt = now
	session.Execution = store.buildCumulativeExecutionLocked(c, latest)
	session.Tasks = store.taskSummariesLocked()
	session.CurrentRound, session.TotalRounds = store.sessionRoundsLocked(newSessionRound)
	if session.CurrentRound <= 0 {
		session.CurrentRoundStartAt = 0
	} else {
		session.CurrentRoundStartAt = store.currentRoundStartAtLocked(taskID)
	}
	session.BackgroundProcesses = store.backgroundProcessesLocked()
	session.AttachedResources = store.attachedResourcesLocked(session.AttachedResources)
	session.Todo = store.todoSummaryLocked()
	session.Clarifications = store.clarificationSummaryLocked()
	NormalizeSessionSnapshot(session)
	store.document.Session = cloneSessionSnapshot(session)

	store.persistLocked(c)
	return session
}

func (c *Config) GetSessionTaskSnapshot(taskID string) *SessionTaskSnapshot {
	taskID = strings.TrimSpace(taskID)
	if c == nil || taskID == "" {
		return nil
	}
	store := c.getSessionSnapshotDocumentStore()
	store.mu.Lock()
	defer store.mu.Unlock()
	store.ensureLoadedLocked(c)
	task := store.document.Tasks[taskID]
	if task == nil {
		return nil
	}
	raw, err := json.Marshal(task)
	if err != nil {
		return nil
	}
	var copied SessionTaskSnapshot
	if err := json.Unmarshal(raw, &copied); err != nil {
		return nil
	}
	if copied.Todo == nil {
		copied.Todo = buildSessionTaskTodo(nil)
	}
	if copied.Clarifications == nil {
		copied.Clarifications = buildSessionTaskClarifications(nil)
	} else if copied.Clarifications.Items == nil {
		copied.Clarifications.Items = []SessionSnapshotClarificationItem{}
	}
	return &copied
}

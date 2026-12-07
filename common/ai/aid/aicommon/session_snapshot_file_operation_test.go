package aicommon

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
)

func TestSessionSnapshotFileOperation_AggregatesReadAndWrite(t *testing.T) {
	cfg := NewConfig(context.Background(), WithDisableAutoSkills(true))

	require.True(t, cfg.RecordSessionSnapshotFileRead("/tmp/a.txt"))
	require.True(t, cfg.RecordSessionSnapshotFileRead("/tmp/a.txt"))
	ok := cfg.RecordSessionSnapshotFileEdit("/tmp/a.txt", 1111, 333, false, false)
	require.True(t, ok)
	ok = cfg.RecordSessionSnapshotFileEdit("/tmp/a.txt", 20, 5, false, false)
	require.True(t, ok)

	execution := cfg.BuildSessionSnapshotExecution(nil)
	require.Equal(t, 1, execution.FileOperationCount)
	require.False(t, execution.FileOperationsTruncated)
	require.Len(t, execution.FileOperations, 1)
	operation := execution.FileOperations[0]
	require.Equal(t, "/tmp/a.txt", operation.Path)
	require.Equal(t, 2, operation.ReadCount)
	require.Equal(t, 2, operation.WriteCount)
	require.Equal(t, 1131, operation.AddedLines)
	require.Equal(t, 338, operation.RemovedLines)
	require.Equal(t, SessionSnapshotFileOperationWrite, operation.LastAction)
}

func TestSessionSnapshotFileOperation_IsBounded(t *testing.T) {
	cfg := NewConfig(context.Background(), WithDisableAutoSkills(true))

	for index := 0; index < SessionSnapshotFileOperationLimit+20; index++ {
		cfg.RecordSessionSnapshotFileRead(fmt.Sprintf("/tmp/file-%d.txt", index))
	}

	execution := cfg.BuildSessionSnapshotExecution(nil)
	require.Len(t, execution.FileOperations, SessionSnapshotFileOperationLimit)
	require.Equal(t, SessionSnapshotFileOperationLimit, execution.FileOperationCount)
	require.True(t, execution.FileOperationsTruncated)

	// Existing paths keep accumulating even after the payload is full.
	existingPath := execution.FileOperations[0].Path
	before := execution.FileOperations[0].ReadCount
	require.True(t, cfg.RecordSessionSnapshotFileRead(existingPath))
	execution = cfg.BuildSessionSnapshotExecution(nil)
	require.Len(t, execution.FileOperations, SessionSnapshotFileOperationLimit)
	require.Equal(t, before+1, execution.FileOperations[0].ReadCount)
}

func TestSessionSnapshotFileOperation_WriteSurvivesReadFlood(t *testing.T) {
	cfg := NewConfig(context.Background(), WithDisableAutoSkills(true))
	for index := 0; index < SessionSnapshotFileOperationLimit; index++ {
		cfg.RecordSessionSnapshotFileRead(fmt.Sprintf("/tmp/read-%03d.txt", index))
	}

	ok := cfg.RecordSessionSnapshotFileEdit("/tmp/edit.txt", 7, 2, false, false)
	require.True(t, ok)

	execution := cfg.BuildSessionSnapshotExecution(nil)
	require.True(t, execution.FileOperationsTruncated)
	require.Len(t, execution.FileOperations, SessionSnapshotFileOperationLimit)
	byPath := make(map[string]SessionSnapshotFileOperation, len(execution.FileOperations))
	for _, operation := range execution.FileOperations {
		byPath[operation.Path] = operation
	}
	require.Equal(t, 1, byPath["/tmp/edit.txt"].WriteCount)
	require.Equal(t, 7, byPath["/tmp/edit.txt"].AddedLines)
	require.NotContains(t, byPath, "/tmp/read-000.txt", "the least recently touched read path is evicted")
}

func TestSessionSnapshotFileAction_NotifyRecordsFiles(t *testing.T) {
	cfg := NewConfig(context.Background(), WithDisableAutoSkills(true))

	notifySessionSnapshotFileAction(cfg, "task-1", &sessionSnapshotFileAction{
		Path:   "/tmp/read.txt",
		Action: SessionSnapshotFileOperationRead,
	})
	execution := cfg.BuildSessionSnapshotExecution(nil)
	require.Equal(t, 1, execution.FileOperationCount)
	require.Equal(t, 1, execution.FileOperations[0].ReadCount)

	notifySessionSnapshotFileAction(cfg, "task-1", &sessionSnapshotFileAction{
		Path:         "/tmp/write.txt",
		Action:       SessionSnapshotFileOperationWrite,
		AddedLines:   7,
		RemovedLines: 2,
		HasLineStats: true,
	})
	execution = cfg.BuildSessionSnapshotExecution(nil)
	require.Equal(t, 2, execution.FileOperationCount)
	byPath := make(map[string]SessionSnapshotFileOperation, len(execution.FileOperations))
	for _, operation := range execution.FileOperations {
		byPath[operation.Path] = operation
	}
	require.Equal(t, 1, byPath["/tmp/write.txt"].WriteCount)
	require.Equal(t, 7, byPath["/tmp/write.txt"].AddedLines)
	require.Equal(t, 2, byPath["/tmp/write.txt"].RemovedLines)

	// Directory events are ignored by the notifier.
	notifySessionSnapshotFileAction(cfg, "task-1", &sessionSnapshotFileAction{
		Path:   "/tmp",
		Action: SessionSnapshotFileOperationWrite,
		IsDir:  true,
	})
	execution = cfg.BuildSessionSnapshotExecution(nil)
	require.Equal(t, 2, execution.FileOperationCount)

	// No-op writes with line stats are skipped.
	notifySessionSnapshotFileAction(cfg, "task-1", &sessionSnapshotFileAction{
		Path:         "/tmp/write.txt",
		Action:       SessionSnapshotFileOperationWrite,
		HasLineStats: true,
	})
	execution = cfg.BuildSessionSnapshotExecution(nil)
	byPath = make(map[string]SessionSnapshotFileOperation, len(execution.FileOperations))
	for _, operation := range execution.FileOperations {
		byPath[operation.Path] = operation
	}
	require.Equal(t, 1, byPath["/tmp/write.txt"].WriteCount)

	// Legacy write actions without line stats still count the write.
	notifySessionSnapshotFileAction(cfg, "task-1", &sessionSnapshotFileAction{
		Path:   "/tmp/legacy.txt",
		Action: SessionSnapshotFileOperationWrite,
	})
	execution = cfg.BuildSessionSnapshotExecution(nil)
	require.Equal(t, 3, execution.FileOperationCount)
	byPath = make(map[string]SessionSnapshotFileOperation, len(execution.FileOperations))
	for _, operation := range execution.FileOperations {
		byPath[operation.Path] = operation
	}
	require.Equal(t, 1, byPath["/tmp/legacy.txt"].WriteCount)
	require.True(t, byPath["/tmp/legacy.txt"].DiffUnavailable)
}

func TestSessionSnapshotFileOperation_SortsByRecentActivity(t *testing.T) {
	operations, count, truncated := NormalizeSessionSnapshotFileOperations([]SessionSnapshotFileOperation{
		{Path: "/tmp/old.txt", LastAt: 100},
		{Path: "/tmp/new.txt", LastAt: 200},
	})
	require.Equal(t, 2, count)
	require.False(t, truncated)
	require.Equal(t, "/tmp/new.txt", operations[0].Path)
	require.Equal(t, "/tmp/old.txt", operations[1].Path)
}

func TestSessionSnapshotFileOperation_NormalizeAlwaysPresent(t *testing.T) {
	snapshot := &SessionSnapshot{Execution: &SessionSnapshotExecution{}}
	NormalizeSessionSnapshot(snapshot)
	require.NotNil(t, snapshot.Execution.FileOperations)
	require.Empty(t, snapshot.Execution.FileOperations)
	require.Zero(t, snapshot.Execution.FileOperationCount)
	require.False(t, snapshot.Execution.FileOperationsTruncated)
}

func TestSessionSnapshotFileOperation_DocumentRoundTrip(t *testing.T) {
	cfg := NewConfig(context.Background(), WithDisableAutoSkills(true))
	document := SessionSnapshotDocument{
		SchemaVersion: SessionSnapshotDocumentSchemaVersion,
		Session: &SessionSnapshot{Execution: &SessionSnapshotExecution{
			FileOperations: []SessionSnapshotFileOperation{
				{Path: "/tmp/session.txt", ReadCount: 2},
			},
		}},
		Tasks: map[string]*SessionTaskSnapshot{
			"task-1": {
				TaskID: "task-1",
				Snapshot: &SessionSnapshotTaskProjection{Execution: &SessionSnapshotExecution{
					FileOperations: []SessionSnapshotFileOperation{
						{Path: "/tmp/task.txt", WriteCount: 1, AddedLines: 10, RemovedLines: 2},
					},
				}},
			},
		},
	}

	raw, err := json.Marshal(document)
	require.NoError(t, err)
	var restored SessionSnapshotDocument
	require.NoError(t, json.Unmarshal(raw, &restored))
	normalizeSessionSnapshotDocument(&restored)

	execution := restored.Session.Execution
	require.Equal(t, 1, execution.FileOperationCount)
	require.Len(t, execution.FileOperations, 1)
	require.NotNil(t, restored.Tasks["task-1"].Snapshot.Execution.FileOperations)
	require.Equal(t, 1, restored.Tasks["task-1"].Snapshot.Execution.FileOperationCount)

	store := &sessionSnapshotDocumentStore{document: restored}
	cumulative := store.buildCumulativeExecutionLocked(cfg, nil)
	require.Equal(t, 1, cumulative.FileOperationCount)
	require.Len(t, cumulative.FileOperations, 1)
	require.Equal(t, "/tmp/task.txt", cumulative.FileOperations[0].Path)
}

func TestSessionSnapshotFileOperation_CumulativeAcrossTasksAndAttempts(t *testing.T) {
	cfg := NewConfig(context.Background(), WithDisableAutoSkills(true))
	store := cfg.getSessionSnapshotDocumentStore()
	store.document.Tasks = map[string]*SessionTaskSnapshot{
		"task-1": {
			TaskID:  "task-1",
			Status:  "completed",
			IsFinal: true,
			Snapshot: &SessionSnapshotTaskProjection{Execution: &SessionSnapshotExecution{
				FileOperations: []SessionSnapshotFileOperation{
					{Path: "/tmp/a.txt", ReadCount: 1},
					{Path: "/tmp/b.txt", WriteCount: 1, AddedLines: 20, RemovedLines: 5},
				},
			}},
			PreviousAttempts: []SessionTaskSnapshotAttempt{
				{
					Snapshot: &SessionSnapshotTaskProjection{Execution: &SessionSnapshotExecution{
						FileOperations: []SessionSnapshotFileOperation{
							{Path: "/tmp/c.txt", ReadCount: 1},
						},
					}},
				},
			},
		},
		"task-2": {
			TaskID:  "task-2",
			Status:  "completed",
			IsFinal: true,
			Snapshot: &SessionSnapshotTaskProjection{Execution: &SessionSnapshotExecution{
				FileOperations: []SessionSnapshotFileOperation{
					{Path: "/tmp/a.txt", ReadCount: 2},
					{Path: "/tmp/d.txt", WriteCount: 1, AddedLines: 100, RemovedLines: 0},
				},
			}},
		},
	}

	execution := store.buildCumulativeExecutionLocked(cfg, nil)
	require.Equal(t, 4, execution.FileOperationCount)
	require.Len(t, execution.FileOperations, 4)

	byPath := make(map[string]SessionSnapshotFileOperation, len(execution.FileOperations))
	for _, operation := range execution.FileOperations {
		byPath[operation.Path] = operation
	}
	require.Equal(t, 3, byPath["/tmp/a.txt"].ReadCount)
	require.Equal(t, 1, byPath["/tmp/b.txt"].WriteCount)
	require.Equal(t, 20, byPath["/tmp/b.txt"].AddedLines)
	require.Equal(t, 5, byPath["/tmp/b.txt"].RemovedLines)
	require.Equal(t, 1, byPath["/tmp/c.txt"].ReadCount)
	require.Equal(t, 100, byPath["/tmp/d.txt"].AddedLines)
}

func TestSessionSnapshotFileOperation_CumulativePropagatesTruncated(t *testing.T) {
	cfg := NewConfig(context.Background(), WithDisableAutoSkills(true))
	store := cfg.getSessionSnapshotDocumentStore()
	store.document.Tasks = map[string]*SessionTaskSnapshot{
		"task-1": {
			TaskID:  "task-1",
			Status:  "completed",
			IsFinal: true,
			Snapshot: &SessionSnapshotTaskProjection{Execution: &SessionSnapshotExecution{
				FileOperationsTruncated: true,
				FileOperations: []SessionSnapshotFileOperation{
					{Path: "/tmp/a.txt", ReadCount: 1},
				},
			}},
		},
	}

	execution := store.buildCumulativeExecutionLocked(cfg, nil)
	require.True(t, execution.FileOperationsTruncated)
}

func TestSessionSnapshotFileOperation_MaterializesPerTaskAndSession(t *testing.T) {
	cfg := NewConfig(context.Background(), WithDisableAutoSkills(true))
	startedAt := time.Unix(1_700_000_000, 0)

	task1 := NewStatefulTaskBase("file-op-task-1", "first", context.Background(), nil, true)
	BeginSessionSnapshotExecutionForTask(cfg, task1, startedAt)
	cfg.RecordSessionSnapshotFileRead("/tmp/a.txt")
	ok := cfg.RecordSessionSnapshotFileEdit("/tmp/a.txt", 20, 5, false, false)
	require.True(t, ok)
	first := cfg.MaterializeSessionSnapshot(task1, &SessionSnapshot{
		Execution: cfg.BuildSessionSnapshotExecution(task1),
	})
	require.Equal(t, 1, first.Execution.FileOperationCount)
	require.Len(t, first.Execution.FileOperations, 1)
	require.Equal(t, 1, first.Execution.FileOperations[0].ReadCount)
	require.Equal(t, 1, first.Execution.FileOperations[0].WriteCount)

	task2 := NewStatefulTaskBase("file-op-task-2", "second", context.Background(), nil, true)
	BeginSessionSnapshotExecutionForTask(cfg, task2, startedAt.Add(time.Minute))
	ok = cfg.RecordSessionSnapshotFileEdit("/tmp/b.txt", 100, 0, false, false)
	require.True(t, ok)
	second := cfg.MaterializeSessionSnapshot(task2, &SessionSnapshot{
		Execution: cfg.BuildSessionSnapshotExecution(task2),
	})
	require.Equal(t, 2, second.Execution.FileOperationCount)
	require.Len(t, second.Execution.FileOperations, 2)

	taskSnapshot := cfg.GetSessionTaskSnapshot("file-op-task-1")
	require.NotNil(t, taskSnapshot)
	require.NotNil(t, taskSnapshot.Snapshot)
	require.NotNil(t, taskSnapshot.Snapshot.Execution)
	require.Equal(t, 1, taskSnapshot.Snapshot.Execution.FileOperationCount)
	require.Len(t, taskSnapshot.Snapshot.Execution.FileOperations, 1)
}

func TestSessionSnapshotFileAction_WriteEmitsStreamSummaries(t *testing.T) {
	var (
		eventsMu sync.Mutex
		events   []*schema.AiOutputEvent
	)
	emitter := NewEmitter("file-edit-test", func(event *schema.AiOutputEvent) (*schema.AiOutputEvent, error) {
		eventsMu.Lock()
		events = append(events, event)
		eventsMu.Unlock()
		return event, nil
	})
	cfg := NewConfig(context.Background(), WithDisableAutoSkills(true), WithEmitter(emitter))

	notifySessionSnapshotFileAction(cfg, "task-1", &sessionSnapshotFileAction{
		Path:         "/tmp/demo.txt",
		Action:       SessionSnapshotFileOperationWrite,
		AddedLines:   2,
		RemovedLines: 1,
		HasLineStats: true,
	})
	notifySessionSnapshotFileAction(cfg, "task-1", &sessionSnapshotFileAction{
		Path:         "/tmp/demo.txt",
		Action:       SessionSnapshotFileOperationWrite,
		AddedLines:   1,
		RemovedLines: 0,
		HasLineStats: true,
	})
	emitter.WaitForStream()

	execution := cfg.BuildSessionSnapshotExecution(nil)
	require.Len(t, execution.FileOperations, 1)
	operation := execution.FileOperations[0]
	require.Equal(t, 2, operation.WriteCount)
	require.Equal(t, 3, operation.AddedLines)
	require.Equal(t, 1, operation.RemovedLines)

	eventsMu.Lock()
	snapshotEvents := append([]*schema.AiOutputEvent(nil), events...)
	eventsMu.Unlock()

	var (
		streamStarts int
		streamText   strings.Builder
	)
	for _, event := range snapshotEvents {
		if event.NodeId != SessionSnapshotFileEditNodeID {
			continue
		}
		switch event.Type {
		case schema.EVENT_TYPE_STREAM_START:
			streamStarts++
			require.False(t, event.IsSystem, "file edit stream must be visible to the chat UI")
		case schema.EVENT_TYPE_STREAM:
			streamText.Write(event.StreamDelta)
		}
	}
	require.Equal(t, 2, streamStarts)
	require.Contains(t, streamText.String(), "/tmp/demo.txt +2 -1")
	require.Contains(t, streamText.String(), "/tmp/demo.txt +1 -0")
}

package yakit

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestDeleteAISessionTransactionRollback(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.AutoMigrate(&schema.AISession{}, &schema.AIAgentRuntime{}, &schema.AiCheckpoint{}, &schema.AiOutputEvent{}, &schema.AiProcessAndAiEvent{}, &schema.AITimelineHistory{}).Error)
	_, err = CreateOrUpdateAISessionMeta(db, "rollback-session", "preserve on failure")
	require.NoError(t, err)
	require.NoError(t, db.Create(&schema.AiOutputEvent{EventUUID: "rollback-event", SessionId: "rollback-session"}).Error)
	require.NoError(t, db.Create(&schema.AiProcessAndAiEvent{ProcessesId: "process", EventId: "rollback-event"}).Error)
	require.NoError(t, db.Create(&schema.AITimelineHistory{SessionID: "rollback-session", HistoryID: "history"}).Error)
	tx := db.Begin()
	require.NoError(t, tx.Error)
	defer tx.Rollback()
	_, events, err := DeleteAISession(tx, "rollback-session")
	require.NoError(t, err)
	require.EqualValues(t, 1, events)
	var historyCount int
	require.NoError(t, tx.Unscoped().Model(&schema.AITimelineHistory{}).Count(&historyCount).Error)
	require.Zero(t, historyCount)
	require.NoError(t, tx.Rollback().Error)
	require.NoError(t, db.Model(&schema.AITimelineHistory{}).Count(&historyCount).Error)
	require.Equal(t, 1, historyCount)
	_, err = GetAISessionMetaBySessionID(db, "rollback-session")
	require.NoError(t, err)
	var count int
	require.NoError(t, db.Model(&schema.AiOutputEvent{}).Where("session_id = ?", "rollback-session").Count(&count).Error)
	require.Equal(t, 1, count)
	require.NoError(t, db.Model(&schema.AiProcessAndAiEvent{}).Where("event_id = ?", "rollback-event").Count(&count).Error)
	require.Equal(t, 1, count)
}

func TestDeleteAISession_DeletesRuntimeAndEvents(t *testing.T) {
	projectDB, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, projectDB.AutoMigrate(&schema.AISession{}, &schema.AISessionTaskInput{}, &schema.AIAgentRuntime{}, &schema.AiCheckpoint{}, &schema.AiOutputEvent{}, &schema.AiProcessAndAiEvent{}, &schema.AITimelineHistory{}).Error)
	require.NoError(t, EnsureAITimelineHistory(projectDB, true))

	sessionA := "sess-" + uuid.NewString()
	sessionB := "sess-" + uuid.NewString()
	require.NoError(t, SaveAISessionTaskInput(projectDB, &SaveAISessionTaskInputParams{
		SessionID: sessionA, TaskID: "task-a", TaskUUID: uuid.NewString(), UserInput: "session a",
	}))
	require.NoError(t, SaveAISessionTaskInput(projectDB, &SaveAISessionTaskInputParams{
		SessionID: sessionB, TaskID: "task-b", TaskUUID: uuid.NewString(), UserInput: "session b",
	}))

	// runtimes (project DB)
	runtimeA1 := uuid.NewString()
	runtimeA2 := uuid.NewString()
	runtimeB1 := uuid.NewString()
	require.NoError(t, projectDB.Create(&schema.AIAgentRuntime{Uuid: runtimeA1, PersistentSession: sessionA, Name: "a1"}).Error)
	require.NoError(t, projectDB.Create(&schema.AIAgentRuntime{Uuid: runtimeA2, PersistentSession: sessionA, Name: "a2"}).Error)
	require.NoError(t, projectDB.Create(&schema.AIAgentRuntime{Uuid: runtimeB1, PersistentSession: sessionB, Name: "b1"}).Error)

	require.NoError(t, projectDB.Create(&schema.AiCheckpoint{
		CoordinatorUuid: runtimeA1,
		Seq:             1,
		Type:            schema.AiCheckpointType_AIInteractive,
	}).Error)
	require.NoError(t, projectDB.Create(&schema.AiCheckpoint{
		CoordinatorUuid: runtimeA2,
		Seq:             1,
		Type:            schema.AiCheckpointType_ToolCall,
	}).Error)
	require.NoError(t, projectDB.Create(&schema.AiCheckpoint{
		CoordinatorUuid: runtimeB1,
		Seq:             1,
		Type:            schema.AiCheckpointType_Review,
	}).Error)

	// events + associations (project DB)
	e1 := uuid.NewString()
	e2 := uuid.NewString()
	e3 := uuid.NewString()
	require.NoError(t, projectDB.Create(&schema.AiOutputEvent{EventUUID: e1, SessionId: sessionA}).Error)
	require.NoError(t, projectDB.Create(&schema.AiOutputEvent{EventUUID: e2, SessionId: sessionA}).Error)
	require.NoError(t, projectDB.Create(&schema.AiOutputEvent{EventUUID: e3, SessionId: sessionB}).Error)
	require.NoError(t, projectDB.Create(&schema.AiProcessAndAiEvent{ProcessesId: "p1", EventId: e1}).Error)
	require.NoError(t, projectDB.Create(&schema.AiProcessAndAiEvent{ProcessesId: "p2", EventId: e2}).Error)
	require.NoError(t, projectDB.Create(&schema.AiProcessAndAiEvent{ProcessesId: "p3", EventId: e3}).Error)

	// archived timeline originals remain session-scoped data
	require.NoError(t, ArchiveAITimelineItems(projectDB, sessionA, []schema.AITimelineHistory{
		{HistoryID: "a-1", ItemID: 1, Type: "text", Content: sessionATimelineMarker, ValueJSON: `"` + sessionATimelineMarker + `"`, ContentHash: "hash-a-1"},
		{HistoryID: "a-2", ItemID: 2, Type: "text", Content: sessionATimelineMarker, ValueJSON: `"` + sessionATimelineMarker + `"`, ContentHash: "hash-a-2"},
	}))
	require.NoError(t, ArchiveAITimelineItems(projectDB, sessionB, []schema.AITimelineHistory{
		{HistoryID: "b-1", ItemID: 1, Type: "text", Content: sessionBTimelineMarker, ValueJSON: `"` + sessionBTimelineMarker + `"`, ContentHash: "hash-b-1"},
	}))
	require.Equal(t, int64(2), countAITimelineHistoryFTSHits(t, projectDB, sessionATimelineMarker))
	require.Equal(t, int64(1), countAITimelineHistoryFTSHits(t, projectDB, sessionBTimelineMarker))

	deletedRuntimes, deletedEvents, err := DeleteAISession(projectDB, sessionA)
	require.NoError(t, err)
	require.Equal(t, int64(2), deletedRuntimes)
	require.Equal(t, int64(2), deletedEvents)

	var runtimeCount int64
	require.NoError(t, projectDB.Model(&schema.AIAgentRuntime{}).Where("persistent_session = ?", sessionA).Count(&runtimeCount).Error)
	require.Equal(t, int64(0), runtimeCount)
	require.NoError(t, projectDB.Model(&schema.AIAgentRuntime{}).Where("persistent_session = ?", sessionB).Count(&runtimeCount).Error)
	require.Equal(t, int64(1), runtimeCount)

	var eventCount int64
	require.NoError(t, projectDB.Model(&schema.AiOutputEvent{}).Where("session_id = ?", sessionA).Count(&eventCount).Error)
	require.Equal(t, int64(0), eventCount)
	require.NoError(t, projectDB.Model(&schema.AiOutputEvent{}).Where("session_id = ?", sessionB).Count(&eventCount).Error)
	require.Equal(t, int64(1), eventCount)

	var assocCount int64
	require.NoError(t, projectDB.Model(&schema.AiProcessAndAiEvent{}).Where("event_id IN (?)", []string{e1, e2}).Count(&assocCount).Error)
	require.Equal(t, int64(0), assocCount)
	require.NoError(t, projectDB.Model(&schema.AiProcessAndAiEvent{}).Where("event_id = ?", e3).Count(&assocCount).Error)
	require.Equal(t, int64(1), assocCount)

	var checkpointCount int64
	require.NoError(t, projectDB.Model(&schema.AiCheckpoint{}).Where("coordinator_uuid IN (?)", []string{runtimeA1, runtimeA2}).Count(&checkpointCount).Error)
	require.Equal(t, int64(0), checkpointCount)
	require.NoError(t, projectDB.Model(&schema.AiCheckpoint{}).Where("coordinator_uuid = ?", runtimeB1).Count(&checkpointCount).Error)
	require.Equal(t, int64(1), checkpointCount)

	var taskInputCount int64
	require.NoError(t, projectDB.Model(&schema.AISessionTaskInput{}).Where("session_id = ?", sessionA).Count(&taskInputCount).Error)
	require.Zero(t, taskInputCount)
	require.NoError(t, projectDB.Model(&schema.AISessionTaskInput{}).Where("session_id = ?", sessionB).Count(&taskInputCount).Error)
	require.EqualValues(t, 1, taskInputCount)

	var timelineCount int64
	require.NoError(t, projectDB.Model(&schema.AITimelineHistory{}).Where("session_id = ?", sessionA).Count(&timelineCount).Error)
	require.Zero(t, timelineCount, "timeline history must not outlive its session")
	require.NoError(t, projectDB.Model(&schema.AITimelineHistory{}).Where("session_id = ?", sessionB).Count(&timelineCount).Error)
	require.EqualValues(t, 1, timelineCount)
	require.Zero(t, countAITimelineHistoryFTSHits(t, projectDB, sessionATimelineMarker), "deleted timeline history must not stay in the FTS index")
	require.Equal(t, int64(1), countAITimelineHistoryFTSHits(t, projectDB, sessionBTimelineMarker))
}

func TestDeleteAllAISessionData(t *testing.T) {
	projectDB, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)

	require.NoError(t, projectDB.AutoMigrate(
		&schema.AISession{},
		&schema.AISessionTaskInput{},
		&schema.AIAgentRuntime{},
		&schema.AiCheckpoint{},
		&schema.AiOutputEvent{},
		&schema.AiProcessAndAiEvent{},
		&schema.AISessionPlanAndExec{},
		&schema.AITimelineHistory{},
	).Error)
	require.NoError(t, EnsureAITimelineHistory(projectDB, true))

	sessionA := "sess-" + uuid.NewString()
	sessionB := "sess-" + uuid.NewString()
	require.NoError(t, SaveAISessionTaskInput(projectDB, &SaveAISessionTaskInputParams{
		SessionID: sessionA, TaskID: "task-a", TaskUUID: uuid.NewString(), UserInput: "session a",
	}))
	require.NoError(t, SaveAISessionTaskInput(projectDB, &SaveAISessionTaskInputParams{
		SessionID: sessionB, TaskID: "task-b", TaskUUID: uuid.NewString(), UserInput: "session b",
	}))

	_, err = CreateOrUpdateAISessionMeta(projectDB, sessionA, "title-a")
	require.NoError(t, err)
	_, err = CreateOrUpdateAISessionMeta(projectDB, sessionB, "title-b")
	require.NoError(t, err)

	require.NoError(t, projectDB.Create(&schema.AISessionPlanAndExec{
		SessionID:     sessionA,
		CoordinatorID: "coord-a",
		TaskTree:      "{}",
		TaskProgress:  "{}",
	}).Error)
	require.NoError(t, projectDB.Create(&schema.AISessionPlanAndExec{
		SessionID:     sessionB,
		CoordinatorID: "coord-b",
		TaskTree:      "{}",
		TaskProgress:  "{}",
	}).Error)

	runtimeA1 := uuid.NewString()
	runtimeA2 := uuid.NewString()
	runtimeB1 := uuid.NewString()
	require.NoError(t, projectDB.Create(&schema.AIAgentRuntime{Uuid: runtimeA1, PersistentSession: sessionA, Name: "a1"}).Error)
	require.NoError(t, projectDB.Create(&schema.AIAgentRuntime{Uuid: runtimeA2, PersistentSession: sessionA, Name: "a2"}).Error)
	require.NoError(t, projectDB.Create(&schema.AIAgentRuntime{Uuid: runtimeB1, PersistentSession: sessionB, Name: "b1"}).Error)

	require.NoError(t, projectDB.Create(&schema.AiCheckpoint{
		CoordinatorUuid: runtimeA1,
		Seq:             1,
		Type:            schema.AiCheckpointType_AIInteractive,
	}).Error)
	require.NoError(t, projectDB.Create(&schema.AiCheckpoint{
		CoordinatorUuid: runtimeA2,
		Seq:             1,
		Type:            schema.AiCheckpointType_ToolCall,
	}).Error)
	require.NoError(t, projectDB.Create(&schema.AiCheckpoint{
		CoordinatorUuid: runtimeB1,
		Seq:             1,
		Type:            schema.AiCheckpointType_Review,
	}).Error)

	e1 := uuid.NewString()
	e2 := uuid.NewString()
	e3 := uuid.NewString()
	require.NoError(t, projectDB.Create(&schema.AiOutputEvent{EventUUID: e1, SessionId: sessionA}).Error)
	require.NoError(t, projectDB.Create(&schema.AiOutputEvent{EventUUID: e2, SessionId: sessionA}).Error)
	require.NoError(t, projectDB.Create(&schema.AiOutputEvent{EventUUID: e3, SessionId: sessionB}).Error)
	require.NoError(t, projectDB.Create(&schema.AiProcessAndAiEvent{ProcessesId: "p1", EventId: e1}).Error)
	require.NoError(t, projectDB.Create(&schema.AiProcessAndAiEvent{ProcessesId: "p2", EventId: e2}).Error)
	require.NoError(t, projectDB.Create(&schema.AiProcessAndAiEvent{ProcessesId: "p3", EventId: e3}).Error)

	// archived timeline originals must be removed by the delete-all flow too,
	// including rows whose session already disappeared before this run.
	orphanSession := "sess-orphan-" + uuid.NewString()
	archiveTimelineMarker(t, projectDB, sessionA, "all-a-1", sessionATimelineMarker)
	archiveTimelineMarker(t, projectDB, sessionB, "all-b-1", sessionBTimelineMarker)
	archiveTimelineMarker(t, projectDB, orphanSession, "all-orphan-1", sessionCTimelineMarker)
	require.EqualValues(t, 1, countAITimelineHistories(t, projectDB, orphanSession))
	require.Equal(t, int64(1), countAITimelineHistoryFTSHits(t, projectDB, sessionATimelineMarker))
	require.Equal(t, int64(1), countAITimelineHistoryFTSHits(t, projectDB, sessionBTimelineMarker))
	require.Equal(t, int64(1), countAITimelineHistoryFTSHits(t, projectDB, sessionCTimelineMarker))

	deletedSessions, deletedRuntimes, deletedEvents, deletedPlanExec, err := DeleteAllAISessionData(projectDB)
	require.NoError(t, err)
	require.Equal(t, int64(2), deletedSessions)
	require.Equal(t, int64(3), deletedRuntimes)
	require.Equal(t, int64(3), deletedEvents)
	require.Equal(t, int64(2), deletedPlanExec)

	var count int64
	require.NoError(t, projectDB.Model(&schema.AIAgentRuntime{}).Count(&count).Error)
	require.Equal(t, int64(0), count)
	require.NoError(t, projectDB.Model(&schema.AiOutputEvent{}).Count(&count).Error)
	require.Equal(t, int64(0), count)
	require.NoError(t, projectDB.Model(&schema.AiProcessAndAiEvent{}).Count(&count).Error)
	require.Equal(t, int64(0), count)
	require.NoError(t, projectDB.Model(&schema.AiCheckpoint{}).Count(&count).Error)
	require.Equal(t, int64(0), count)
	require.NoError(t, projectDB.Model(&schema.AISession{}).Count(&count).Error)
	require.Equal(t, int64(0), count)
	require.NoError(t, projectDB.Model(&schema.AISessionPlanAndExec{}).Count(&count).Error)
	require.Equal(t, int64(0), count)
	require.NoError(t, projectDB.Model(&schema.AISessionTaskInput{}).Count(&count).Error)
	require.Equal(t, int64(0), count)

	var timelineCount int64
	require.NoError(t, projectDB.Model(&schema.AITimelineHistory{}).Count(&timelineCount).Error)
	require.Zero(t, timelineCount)
	require.Zero(t, countAITimelineHistories(t, projectDB, orphanSession))
	require.Zero(t, countAITimelineHistoryFTSHits(t, projectDB, sessionATimelineMarker))
	require.Zero(t, countAITimelineHistoryFTSHits(t, projectDB, sessionBTimelineMarker))
	require.Zero(t, countAITimelineHistoryFTSHits(t, projectDB, sessionCTimelineMarker))
}

func TestQueryAISessionIDsForDelete_ByAfterTimestamp(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	sessionOld := "sess-old-" + uuid.NewString()
	sessionNew := "sess-new-" + uuid.NewString()

	_, err = CreateOrUpdateAISessionMeta(db, sessionOld, "old")
	require.NoError(t, err)
	_, err = CreateOrUpdateAISessionMeta(db, sessionNew, "new")
	require.NoError(t, err)

	oldTime := time.Unix(1000, 0)
	newTime := time.Unix(2000, 0)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", sessionOld).UpdateColumn("updated_at", oldTime).Error)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", sessionNew).UpdateColumn("updated_at", newTime).Error)

	sessionIDs, err := QueryAISessionIDsForDelete(db, &ypb.DeleteAISessionFilter{
		AfterTimestamp: 1500,
	}, false)
	require.NoError(t, err)
	require.Equal(t, []string{sessionNew}, sessionIDs)
}

func TestQueryAISessionIDsForDelete_ByBeforeTimestamp(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	sessionOld := "sess-before-old-" + uuid.NewString()
	sessionNew := "sess-before-new-" + uuid.NewString()

	_, err = CreateOrUpdateAISessionMeta(db, sessionOld, "old")
	require.NoError(t, err)
	_, err = CreateOrUpdateAISessionMeta(db, sessionNew, "new")
	require.NoError(t, err)

	oldTime := time.Unix(1000, 0)
	newTime := time.Unix(2000, 0)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", sessionOld).UpdateColumn("updated_at", oldTime).Error)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", sessionNew).UpdateColumn("updated_at", newTime).Error)

	sessionIDs, err := QueryAISessionIDsForDelete(db, &ypb.DeleteAISessionFilter{
		BeforeTimestamp: 1500,
	}, false)
	require.NoError(t, err)
	require.Equal(t, []string{sessionOld}, sessionIDs)
}

func TestQueryAISessionIDsForDelete_ByTimestampRange(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	sessionOld := "sess-range-old-" + uuid.NewString()
	sessionMid := "sess-range-mid-" + uuid.NewString()
	sessionNew := "sess-range-new-" + uuid.NewString()

	_, err = CreateOrUpdateAISessionMeta(db, sessionOld, "old")
	require.NoError(t, err)
	_, err = CreateOrUpdateAISessionMeta(db, sessionMid, "mid")
	require.NoError(t, err)
	_, err = CreateOrUpdateAISessionMeta(db, sessionNew, "new")
	require.NoError(t, err)

	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", sessionOld).UpdateColumn("updated_at", time.Unix(1000, 0)).Error)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", sessionMid).UpdateColumn("updated_at", time.Unix(2000, 0)).Error)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", sessionNew).UpdateColumn("updated_at", time.Unix(3000, 0)).Error)

	sessionIDs, err := QueryAISessionIDsForDelete(db, &ypb.DeleteAISessionFilter{
		AfterTimestamp:  1500,
		BeforeTimestamp: 2500,
	}, false)
	require.NoError(t, err)
	require.Equal(t, []string{sessionMid}, sessionIDs)
}

func TestQueryAISessionIDsForDelete_DeleteAll(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	sessionA := "sess-a-" + uuid.NewString()
	sessionB := "sess-b-" + uuid.NewString()
	_, err = CreateOrUpdateAISessionMeta(db, sessionA, "a")
	require.NoError(t, err)
	_, err = CreateOrUpdateAISessionMeta(db, sessionB, "b")
	require.NoError(t, err)

	sessionIDs, err := QueryAISessionIDsForDelete(db, nil, true)
	require.NoError(t, err)
	require.Len(t, sessionIDs, 2)
	require.Contains(t, sessionIDs, sessionA)
	require.Contains(t, sessionIDs, sessionB)
}

func TestQueryAISessionIDsForDelete_BySource(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	sIde := "sess-ide-" + uuid.NewString()
	sCli := "sess-cli-" + uuid.NewString()
	sOther := "sess-other-" + uuid.NewString()

	_, err = CreateOrUpdateAISessionMeta(db, sIde, "a")
	require.NoError(t, err)
	_, err = CreateOrUpdateAISessionMeta(db, sCli, "b")
	require.NoError(t, err)
	_, err = CreateOrUpdateAISessionMeta(db, sOther, "c")
	require.NoError(t, err)

	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", sIde).UpdateColumn("source", "ide").Error)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", sCli).UpdateColumn("source", "cli").Error)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", sOther).UpdateColumn("source", "ide").Error)

	sessionIDs, err := QueryAISessionIDsForDelete(db, &ypb.DeleteAISessionFilter{
		Source: []string{"ide"},
	}, false)
	require.NoError(t, err)
	require.Len(t, sessionIDs, 2)
	require.Contains(t, sessionIDs, sIde)
	require.Contains(t, sessionIDs, sOther)

	sessionIDs, err = QueryAISessionIDsForDelete(db, &ypb.DeleteAISessionFilter{
		SessionID: []string{sIde, sCli},
		Source:    []string{"cli"},
	}, false)
	require.NoError(t, err)
	require.Equal(t, []string{sCli}, sessionIDs)
}

func TestQueryAISessionMetaPaging_ByEmptySource(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	sEmpty := "sess-empty-" + uuid.NewString()
	sAi := "sess-ai-" + uuid.NewString()
	sCli := "sess-cli-" + uuid.NewString()

	_, err = CreateOrUpdateAISessionMeta(db, sEmpty, "empty")
	require.NoError(t, err)
	_, err = CreateOrUpdateAISessionMeta(db, sAi, "ai")
	require.NoError(t, err)
	_, err = CreateOrUpdateAISessionMeta(db, sCli, "cli")
	require.NoError(t, err)

	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", sAi).UpdateColumn("source", "ai").Error)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", sCli).UpdateColumn("source", "cli").Error)

	_, records, err := QueryAISessionMetaPaging(db, &ypb.AISessionFilter{
		Source: []string{""},
	}, &ypb.Paging{Page: 1, Limit: 30})
	require.NoError(t, err)
	require.Len(t, records, 1)
	require.Equal(t, sEmpty, records[0].SessionID)

	_, records, err = QueryAISessionMetaPaging(db, &ypb.AISessionFilter{
		Source: []string{"ai", ""},
	}, &ypb.Paging{Page: 1, Limit: 30})
	require.NoError(t, err)
	require.Len(t, records, 2)
	gotIDs := []string{records[0].SessionID, records[1].SessionID}
	require.Contains(t, gotIDs, sEmpty)
	require.Contains(t, gotIDs, sAi)

	sessionIDs, err := QueryAISessionIDsForDelete(db, &ypb.DeleteAISessionFilter{
		Source: []string{""},
	}, false)
	require.NoError(t, err)
	require.Equal(t, []string{sEmpty}, sessionIDs)
}

func TestQueryAISessionMetaPaging_ByNullSource(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	sNull := "sess-null-" + uuid.NewString()
	sAi := "sess-ai-" + uuid.NewString()

	require.NoError(t, db.Exec(
		`INSERT INTO ai_sessions_v1 (session_id, title, source, created_at, updated_at) VALUES (?, ?, NULL, datetime('now'), datetime('now'))`,
		sNull, "legacy",
	).Error)
	_, err = CreateOrUpdateAISessionMeta(db, sAi, "ai")
	require.NoError(t, err)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", sAi).UpdateColumn("source", "ai").Error)

	_, records, err := QueryAISessionMetaPaging(db, &ypb.AISessionFilter{
		Source: []string{""},
	}, &ypb.Paging{Page: 1, Limit: 30})
	require.NoError(t, err)
	require.Len(t, records, 1)
	require.Equal(t, sNull, records[0].SessionID)

	_, records, err = QueryAISessionMetaPaging(db, &ypb.AISessionFilter{
		Source: []string{"ai", ""},
	}, &ypb.Paging{Page: 1, Limit: 30})
	require.NoError(t, err)
	require.Len(t, records, 2)
	gotIDs := []string{records[0].SessionID, records[1].SessionID}
	require.Contains(t, gotIDs, sNull)
	require.Contains(t, gotIDs, sAi)

	sessionIDs, err := QueryAISessionIDsForDelete(db, &ypb.DeleteAISessionFilter{
		Source: []string{""},
	}, false)
	require.NoError(t, err)
	require.Equal(t, []string{sNull}, sessionIDs)
}

func TestQueryAllAISessionMetaOrderByUpdated(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	sessionOld := "sess-order-old-" + uuid.NewString()
	sessionNew := "sess-order-new-" + uuid.NewString()
	_, err = CreateOrUpdateAISessionMeta(db, sessionOld, "old")
	require.NoError(t, err)
	_, err = CreateOrUpdateAISessionMeta(db, sessionNew, "new")
	require.NoError(t, err)

	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", sessionOld).UpdateColumn("updated_at", time.Unix(1000, 0)).Error)
	require.NoError(t, db.Model(&schema.AISession{}).Where("session_id = ?", sessionNew).UpdateColumn("updated_at", time.Unix(2000, 0)).Error)

	records, err := QueryAllAISessionMetaOrderByUpdated(db)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(records), 2)
	require.Equal(t, sessionNew, records[0].SessionID)
	require.Equal(t, sessionOld, records[1].SessionID)
}

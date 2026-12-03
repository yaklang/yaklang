package yakit

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

// newAISessionCleanupTestDB builds a throw-away project database with every
// session-scoped table DeleteAISession touches.
func newAISessionCleanupTestDB() (*gorm.DB, error) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	if err != nil {
		return nil, err
	}
	if err := db.AutoMigrate(
		&schema.AISession{},
		&schema.AISessionTaskInput{},
		&schema.AIAgentRuntime{},
		&schema.AiCheckpoint{},
		&schema.AiOutputEvent{},
		&schema.AiProcessAndAiEvent{},
		&schema.AISessionPlanAndExec{},
		&schema.AITrajectory{},
		&schema.AITimelineHistory{},
	).Error; err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func countAITimelineHistories(t *testing.T, db *gorm.DB, sessionID string) int64 {
	t.Helper()
	var count int64
	require.NoError(t, db.Model(&schema.AITimelineHistory{}).Where("session_id = ?", sessionID).Count(&count).Error)
	return count
}

// TestCleanupOrphanAITimelineHistories_RemovesOnlyOrphans covers the historical
// damage: sessions were deleted while their archived timeline originals were
// left behind. Live sessions must never be touched.
func TestCleanupOrphanAITimelineHistories_RemovesOnlyOrphans(t *testing.T) {
	db, err := newTimelineHistoryTestDB(t)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	liveSession := "sess-live"
	legacyOrphan := "sess-legacy-orphan"
	eventBackedSession := "sess-event-only"

	// A completely live session: meta + runtime row.
	_, err = CreateOrUpdateAISessionMeta(db, liveSession, "live")
	require.NoError(t, err)
	require.NoError(t, db.Create(&schema.AIAgentRuntime{Uuid: "runtime-live", PersistentSession: liveSession}).Error)
	archiveTimelineMarker(t, db, liveSession, "live-1", sessionBTimelineMarker)

	// Legacy damage: only timeline history rows survive.
	archiveTimelineMarker(t, db, legacyOrphan, "orphan-1", sessionATimelineMarker)

	// A session that only kept output events still counts as alive.
	require.NoError(t, db.Create(&schema.AiOutputEvent{EventUUID: "evt-only", SessionId: eventBackedSession}).Error)
	archiveTimelineMarker(t, db, eventBackedSession, "event-1", sessionCTimelineMarker)

	dryRun, err := CleanupOrphanAITimelineHistories(db, AITimelineOrphanCleanupOptions{DryRun: true})
	require.NoError(t, err)
	require.True(t, dryRun.DryRun)
	require.EqualValues(t, 1, dryRun.Matched)
	require.Equal(t, []string{legacyOrphan}, dryRun.Sessions)
	require.Zero(t, dryRun.Deleted)
	require.EqualValues(t, 1, countAITimelineHistories(t, db, legacyOrphan), "dry run must not delete")

	result, err := CleanupOrphanAITimelineHistories(db, AITimelineOrphanCleanupOptions{})
	require.NoError(t, err)
	require.EqualValues(t, 1, result.Deleted)
	require.Zero(t, countAITimelineHistories(t, db, legacyOrphan))
	require.EqualValues(t, 1, countAITimelineHistories(t, db, liveSession))
	require.EqualValues(t, 1, countAITimelineHistories(t, db, eventBackedSession))

	// The FTS index must follow the base-table deletion.
	require.Zero(t, countAITimelineHistoryFTSHits(t, db, sessionATimelineMarker))
	require.EqualValues(t, 1, countAITimelineHistoryFTSHits(t, db, sessionBTimelineMarker))
	require.EqualValues(t, 1, countAITimelineHistoryFTSHits(t, db, sessionCTimelineMarker))

	// Idempotent: nothing left to remove.
	second, err := CleanupOrphanAITimelineHistories(db, AITimelineOrphanCleanupOptions{})
	require.NoError(t, err)
	require.Zero(t, second.Deleted)
}

// TestCleanupOrphanAITimelineHistories_KeepsSessionWithOnlyTaskInput proves the
// liveness check is conservative: any surviving session-scoped row keeps the
// archive, even when the session meta row is already gone.
func TestCleanupOrphanAITimelineHistories_KeepsSessionWithOnlyTaskInput(t *testing.T) {
	db, err := newTimelineHistoryTestDB(t)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	sessionID := "sess-task-input-only"
	require.NoError(t, SaveAISessionTaskInput(db, &SaveAISessionTaskInputParams{
		SessionID: sessionID, TaskID: "task-1", TaskUUID: "uuid-1", UserInput: "hello",
	}))
	archiveTimelineMarker(t, db, sessionID, "task-1", sessionATimelineMarker)

	result, err := CleanupOrphanAITimelineHistories(db, AITimelineOrphanCleanupOptions{})
	require.NoError(t, err)
	require.Zero(t, result.Deleted)
	require.EqualValues(t, 1, countAITimelineHistories(t, db, sessionID))
}

func TestCleanupOrphanAITimelineHistories_NoTimelineTable(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	result, err := CleanupOrphanAITimelineHistories(db, AITimelineOrphanCleanupOptions{})
	require.NoError(t, err)
	require.Zero(t, result.Deleted)

	_, err = CleanupOrphanAITimelineHistories(nil, AITimelineOrphanCleanupOptions{})
	require.Error(t, err)
}

// TestCleanupOrphanAITimelineHistories_StartupMarkerRunsOnce verifies the
// bootstrap repair stores its completion marker in the project database and
// becomes a single project KV read on the next start.
func TestCleanupOrphanAITimelineHistories_StartupMarkerRunsOnce(t *testing.T) {
	projectDB, err := newTimelineHistoryTestDB(t)
	require.NoError(t, err)
	require.NoError(t, projectDB.AutoMigrate(&schema.ProjectGeneralStorage{}).Error)
	t.Cleanup(func() { _ = projectDB.Close() })
	profileDB, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { _ = profileDB.Close() })
	require.NoError(t, profileDB.AutoMigrate(&schema.GeneralStorage{}).Error)

	// A marker left by the old profile-wide implementation must not suppress
	// the repair of the project that is actually open.
	require.NoError(t, SetKey(profileDB, aiTimelineOrphanCleanupKey, "done:deleted=0"))

	archiveTimelineMarker(t, projectDB, "sess-startup-orphan", "startup-1", sessionATimelineMarker)

	require.NoError(t, cleanupOrphanAITimelineHistoriesOnStartup(profileDB, projectDB))
	require.Equal(t, "done:deleted=1", GetProjectKey(projectDB, aiTimelineOrphanCleanupKey))
	require.Zero(t, countAITimelineHistories(t, projectDB, "sess-startup-orphan"))

	// A later orphan is not scavenged by the one-shot startup repair.
	archiveTimelineMarker(t, projectDB, "sess-startup-orphan-2", "startup-2", sessionBTimelineMarker)
	require.NoError(t, cleanupOrphanAITimelineHistoriesOnStartup(profileDB, projectDB))
	require.EqualValues(t, 1, countAITimelineHistories(t, projectDB, "sess-startup-orphan-2"))
}

// TestCleanupOrphanAITimelineHistories_ProjectOpenWithoutTimelineTable proves
// the project-open repair marks a project with no timeline table as skipped
// without failing, and that the marker is scoped to that project database.
func TestCleanupOrphanAITimelineHistories_ProjectOpenWithoutTimelineTable(t *testing.T) {
	withoutTimeline, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { _ = withoutTimeline.Close() })
	require.NoError(t, withoutTimeline.AutoMigrate(&schema.ProjectGeneralStorage{}).Error)

	require.NoError(t, CleanupOrphanAITimelineHistoriesOnProjectOpen(withoutTimeline))
	require.Equal(t, "skipped:no-timeline-table", GetProjectKey(withoutTimeline, aiTimelineOrphanCleanupKey))

	withTimeline, err := newTimelineHistoryTestDB(t)
	require.NoError(t, err)
	require.NoError(t, withTimeline.AutoMigrate(&schema.ProjectGeneralStorage{}).Error)
	t.Cleanup(func() { _ = withTimeline.Close() })
	archiveTimelineMarker(t, withTimeline, "sess-other-project-orphan", "other-1", sessionCTimelineMarker)

	require.NoError(t, CleanupOrphanAITimelineHistoriesOnProjectOpen(withTimeline))
	require.Equal(t, "done:deleted=1", GetProjectKey(withTimeline, aiTimelineOrphanCleanupKey))
	require.Equal(t, "skipped:no-timeline-table", GetProjectKey(withoutTimeline, aiTimelineOrphanCleanupKey),
		"cleaning one project must not rewrite another project's marker")
}

// TestCleanupOrphanAITimelineHistories_ProjectOpenWithoutMarkerTable proves a
// legacy database without project_general_storages is repaired without panicking
// even though completion cannot be recorded there.
func TestCleanupOrphanAITimelineHistories_ProjectOpenWithoutMarkerTable(t *testing.T) {
	db, err := newTimelineHistoryTestDB(t)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.False(t, db.HasTable(&schema.ProjectGeneralStorage{}))

	archiveTimelineMarker(t, db, "sess-no-marker-table", "no-marker-1", sessionATimelineMarker)
	require.NoError(t, CleanupOrphanAITimelineHistoriesOnProjectOpen(db))
	require.Zero(t, countAITimelineHistories(t, db, "sess-no-marker-table"))
}

package yakgrpc

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

const (
	aiTimelineOrphanCleanupMarkerKey = "yakit.ai_timeline_history.orphan_cleanup.v1"
	projectBOrphanMarker             = "zzqprojectborphanmarker"
	projectBValidMarker              = "zzqprojectbvalidmarker"
	projectBLateOrphanMarker         = "zzqprojectblateorphanmarker"
)

func countProjectTimelineHistories(t *testing.T, db *gorm.DB, sessionID string) int64 {
	t.Helper()
	var count int64
	require.NoError(t, db.Model(&schema.AITimelineHistory{}).Where("session_id = ?", sessionID).Count(&count).Error)
	return count
}

func countProjectTimelineFTSHits(t *testing.T, db *gorm.DB, token string) int64 {
	t.Helper()
	var count int64
	require.NoError(t, db.Table("ai_timeline_histories_fts").
		Where("ai_timeline_histories_fts MATCH ?", token).
		Count(&count).Error)
	return count
}

func archiveProjectTimelineMarker(t *testing.T, db *gorm.DB, sessionID, historyID, marker string) {
	t.Helper()
	require.NoError(t, yakit.ArchiveAITimelineItems(db, sessionID, []schema.AITimelineHistory{{
		HistoryID:   historyID,
		ItemID:      1,
		Type:        "text",
		Content:     marker,
		ValueJSON:   `"` + marker + `"`,
		ContentHash: "hash-" + historyID,
	}}))
}

// TestServer_SetCurrentProject_OrphanAITimelineHistoryPerProject is the
// regression for the profile-wide marker: project A is opened first and marks
// itself clean, then project B must still be repaired when the same profile
// opens it through the production SetCurrentProject entry point.
func TestServer_SetCurrentProject_OrphanAITimelineHistoryPerProject(t *testing.T) {
	client, server, err := NewLocalClientAndServerWithTempDatabase(t)
	require.NoError(t, err)

	previousBinding := consts.CaptureProjectDatabaseBinding()
	previousProjectDatabaseName := consts.YAK_PROJECT_DATA_DB_NAME
	t.Cleanup(func() {
		current := consts.CaptureProjectDatabaseBinding()
		if current.Database != nil && current.Database != previousBinding.Database {
			if current.ReadDatabase != nil && current.ReadDatabase != current.Database {
				_ = current.ReadDatabase.Close()
			}
			_ = current.Database.Close()
		}
		consts.SetDefaultYakitProjectDatabaseName(previousProjectDatabaseName)
		consts.BindProjectDatabaseWithReader(previousBinding.Database, previousBinding.ReadDatabase, previousBinding.Path)
	})

	root := t.TempDir()
	projectAPath := filepath.Join(root, "project-a.db")
	projectBPath := filepath.Join(root, "project-b.db")

	// Project A is clean: its timeline table exists (CreateProjectDatabase
	// migrates the project schema) but contains no archived rows.
	projectA, err := consts.CreateProjectDatabase(projectAPath)
	require.NoError(t, err)
	require.NoError(t, projectA.Close())

	liveSession := "sess-project-b-live"
	orphanSession := "sess-project-b-orphan"
	lateOrphanSession := "sess-project-b-late-orphan"

	// Project B has exactly one orphan and one archived row that is still live.
	projectB, err := consts.CreateProjectDatabase(projectBPath)
	require.NoError(t, err)
	require.NoError(t, yakit.EnsureAITimelineHistory(projectB, true))
	_, err = yakit.CreateOrUpdateAISessionMeta(projectB, liveSession, "live")
	require.NoError(t, err)
	archiveProjectTimelineMarker(t, projectB, orphanSession, "orphan-1", projectBOrphanMarker)
	archiveProjectTimelineMarker(t, projectB, liveSession, "live-1", projectBValidMarker)
	require.EqualValues(t, 1, countProjectTimelineHistories(t, projectB, orphanSession))
	require.EqualValues(t, 1, countProjectTimelineHistories(t, projectB, liveSession))
	require.NoError(t, projectB.Close())

	profileDB := server.GetProfileDatabase()
	projectARecord := &schema.Project{
		ProjectName:  "timeline-cleanup-a-" + uuid.NewString(),
		Description:  "clean project opened first",
		DatabasePath: projectAPath,
		Type:         yakit.TypeProject,
	}
	require.NoError(t, profileDB.Create(projectARecord).Error)
	projectBRecord := &schema.Project{
		ProjectName:  "timeline-cleanup-b-" + uuid.NewString(),
		Description:  "project with orphaned timeline history",
		DatabasePath: projectBPath,
		Type:         yakit.TypeProject,
	}
	require.NoError(t, profileDB.Create(projectBRecord).Error)

	_, err = client.SetCurrentProject(context.Background(), &ypb.SetCurrentProjectRequest{
		Id: int64(projectARecord.ID), Type: yakit.TypeProject,
	})
	require.NoError(t, err)
	projectADB := consts.GetGormProjectDatabase()
	require.Equal(t, "done:deleted=0", yakit.GetProjectKey(projectADB, aiTimelineOrphanCleanupMarkerKey),
		"the first clean project must get its own completion marker")
	projectABinding := consts.CaptureProjectDatabaseBinding()
	t.Cleanup(func() {
		if projectABinding.ReadDatabase != nil && projectABinding.ReadDatabase != projectABinding.Database {
			_ = projectABinding.ReadDatabase.Close()
		}
		if projectABinding.Database != nil && projectABinding.Database != previousBinding.Database {
			_ = projectABinding.Database.Close()
		}
	})

	_, err = client.SetCurrentProject(context.Background(), &ypb.SetCurrentProjectRequest{
		Id: int64(projectBRecord.ID), Type: yakit.TypeProject,
	})
	require.NoError(t, err)
	projectBDB := consts.GetGormProjectDatabase()
	require.Equal(t, "done:deleted=1", yakit.GetProjectKey(projectBDB, aiTimelineOrphanCleanupMarkerKey),
		"project B must be repaired despite project A's marker")
	require.Zero(t, countProjectTimelineHistories(t, projectBDB, orphanSession))
	require.EqualValues(t, 1, countProjectTimelineHistories(t, projectBDB, liveSession))
	require.Zero(t, countProjectTimelineFTSHits(t, projectBDB, projectBOrphanMarker),
		"the FTS index must not return the deleted orphan")
	require.EqualValues(t, 1, countProjectTimelineFTSHits(t, projectBDB, projectBValidMarker))

	markerAfterFirstOpen := yakit.GetProjectKey(projectBDB, aiTimelineOrphanCleanupMarkerKey)
	orphanCountAfterFirstOpen := countProjectTimelineHistories(t, projectBDB, orphanSession)
	validCountAfterFirstOpen := countProjectTimelineHistories(t, projectBDB, liveSession)

	// Reopening B is one marker read: no second scan and no extra deletion.
	_, err = client.SetCurrentProject(context.Background(), &ypb.SetCurrentProjectRequest{
		Id: int64(projectBRecord.ID), Type: yakit.TypeProject,
	})
	require.NoError(t, err)
	require.Equal(t, markerAfterFirstOpen, yakit.GetProjectKey(consts.GetGormProjectDatabase(), aiTimelineOrphanCleanupMarkerKey))
	require.Equal(t, orphanCountAfterFirstOpen, countProjectTimelineHistories(t, consts.GetGormProjectDatabase(), orphanSession))
	require.Equal(t, validCountAfterFirstOpen, countProjectTimelineHistories(t, consts.GetGormProjectDatabase(), liveSession))

	// A row added after the marker was written proves the repair really is
	// skipped, not merely idempotent by luck.
	archiveProjectTimelineMarker(t, consts.GetGormProjectDatabase(), lateOrphanSession, "late-orphan-1", projectBLateOrphanMarker)
	_, err = client.SetCurrentProject(context.Background(), &ypb.SetCurrentProjectRequest{
		Id: int64(projectBRecord.ID), Type: yakit.TypeProject,
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, countProjectTimelineHistories(t, consts.GetGormProjectDatabase(), lateOrphanSession),
		"a completed project marker must suppress later scans")
	require.Equal(t, markerAfterFirstOpen, yakit.GetProjectKey(consts.GetGormProjectDatabase(), aiTimelineOrphanCleanupMarkerKey))
}
